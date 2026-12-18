// SPDX-License-Identifier: MPL-2.0

package retention

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

var (
	_ resource.Resource                = (*retentionResource)(nil)
	_ resource.ResourceWithConfigure   = (*retentionResource)(nil)
	_ resource.ResourceWithImportState = (*retentionResource)(nil)
)

// Limits Rustrak enforces on retention settings.
const (
	minDays    = 1
	maxDays    = 36_500
	maxHour    = 23
	maxWeekday = 6
)

// errorSummary names the object in diagnostic summaries.
const errorSummary = "Rustrak retention settings"

// NewResource returns the rustrak_retention resource.
func NewResource() resource.Resource {
	return &retentionResource{}
}

type retentionResource struct {
	client *client.Client
}

func (r *retentionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_retention"
}

func (r *retentionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "How long the instance keeps each kind of data, by default and per project, and when " +
			"the cleanup that enforces it runs. An instance has exactly one set of retention settings: declare " +
			"this resource once. Creating it overwrites the current settings; destroying it restores Rustrak's " +
			"default of keeping everything forever. Plugin retention is left as it is, and so are windows of kinds " +
			"of data a newer Rustrak added: they keep their values through every apply and destroy, but a new " +
			"override keeps those kinds forever. Needs the `storage` permissions.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Always `" + resourceID + "`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"events_days":       daysAttribute("Days to keep error events and the issues they leave empty."),
			"transactions_days": daysAttribute("Days to keep transactions with their spans."),
			"logs_days":         daysAttribute("Days to keep logs."),
			"uptime_days":       daysAttribute("Days to keep the results of uptime checks."),
			"crons_days": daysAttribute("Days to keep cron monitor check-ins. The newest 720 of each monitor and " +
				"environment are kept regardless, so a failure threshold can still count them."),
			"metrics_days": daysAttribute("Days to keep application metrics."),
			"replays_days": daysAttribute("Days to keep session replays, counted from their last segment."),
			"debug_files_days": daysAttribute("Days to keep source maps, native debug files and ProGuard mappings, " +
				"counted from their last upload or use, so one that still symbolicates events stays."),
			"project_overrides": schema.SetNestedAttribute{
				MarkdownDescription: "Projects that keep their data for other windows. An override replaces the " +
					"defaults whole: a window it leaves out keeps that kind forever. Defaults to none.",
				Optional: true,
				Computed: true,
				Default:  setdefault.StaticValue(types.SetValueMust(overrideObjectType(), []attr.Value{})),
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"project_id": schema.Int64Attribute{
							MarkdownDescription: "ID of the project.",
							Required:            true,
							Validators:          []validator.Int64{common.IDValidator()},
						},
						"events_days":       daysAttribute("Days the project keeps error events."),
						"transactions_days": daysAttribute("Days the project keeps transactions."),
						"logs_days":         daysAttribute("Days the project keeps logs."),
						"uptime_days":       daysAttribute("Days the project keeps the results of uptime checks."),
						"crons_days":        daysAttribute("Days the project keeps cron monitor check-ins."),
						"metrics_days":      daysAttribute("Days the project keeps application metrics."),
						"replays_days":      daysAttribute("Days the project keeps session replays."),
						"debug_files_days": daysAttribute("Days the project keeps source maps, native debug files " +
							"and ProGuard mappings after their last upload or use."),
					},
				},
			},
			"frequency": schema.StringAttribute{
				MarkdownDescription: "How often the cleanup runs: `daily` (the default) or `weekly`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(string(defaultFrequency)),
				Validators:          []validator.String{stringvalidator.OneOf("daily", "weekly")},
			},
			"hour": schema.Int64Attribute{
				MarkdownDescription: "Hour of the day the cleanup runs, in UTC (0 to 23). Defaults to `3`.",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(defaultHour),
				Validators:          []validator.Int64{int64validator.Between(0, maxHour)},
			},
			"weekday": schema.Int64Attribute{
				MarkdownDescription: "Day a weekly cleanup runs, 0 for Sunday to 6 for Saturday. Defaults to `0`.",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(defaultWeekday),
				Validators:          []validator.Int64{int64validator.Between(0, maxWeekday)},
			},
		},
	}
}

func daysAttribute(description string) schema.Int64Attribute {
	return schema.Int64Attribute{
		MarkdownDescription: description + " 1 to 36500; not set keeps them forever.",
		Optional:            true,
		Validators:          []validator.Int64{int64validator.Between(minDays, maxDays)},
	}
}

func overrideObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"project_id":        types.Int64Type,
		"events_days":       types.Int64Type,
		"transactions_days": types.Int64Type,
		"logs_days":         types.Int64Type,
		"uptime_days":       types.Int64Type,
		"crons_days":        types.Int64Type,
		"metrics_days":      types.Int64Type,
		"replays_days":      types.Int64Type,
		"debug_files_days":  types.Int64Type,
	}}
}

func (r *retentionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = common.ClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (r *retentionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan resourceModel
	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
		return
	}

	r.apply(ctx, plan, &resp.State, &resp.Diagnostics)
}

func (r *retentionResource) Read(ctx context.Context, _ resource.ReadRequest, resp *resource.ReadResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	stored, err := r.client.GetRetention(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read "+errorSummary, err.Error())
		return
	}

	var state resourceModel

	state.readFrom(stored)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *retentionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan resourceModel
	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
		return
	}

	r.apply(ctx, plan, &resp.State, &resp.Diagnostics)
}

// Delete restores Rustrak's defaults: everything kept forever.
func (r *retentionResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	if _, err := r.store(ctx, defaults()); err != nil {
		resp.Diagnostics.AddError("Unable to restore the default "+errorSummary, err.Error())
	}
}

// ImportState takes the instance's settings under any import ID.
func (r *retentionResource) ImportState(ctx context.Context, _ resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), resourceID)...)
}

// apply stores the planned settings.
func (r *retentionResource) apply(ctx context.Context, plan resourceModel, state *tfsdk.State, diags *diag.Diagnostics) {
	if !common.RequireClient(r.client, diags) {
		return
	}

	stored, err := r.store(ctx, settings(plan))
	if err != nil {
		diags.AddError("Unable to update "+errorSummary, err.Error())
		return
	}

	plan.readFrom(stored)
	diags.Append(state.Set(ctx, plan)...)
}

// store replaces the settings with planned laid over the stored ones, a
// read-modify-write: Rustrak replaces the settings whole, and what this
// resource does not manage must survive.
func (r *retentionResource) store(ctx context.Context, planned rustrakapi.RetentionSettings) (*rustrakapi.RetentionSettings, error) {
	current, err := r.client.GetRetentionObject(ctx)
	if err != nil {
		return nil, err
	}

	body, err := merged(current, planned)
	if err != nil {
		return nil, err
	}

	return r.client.ReplaceRetention(ctx, body)
}
