// SPDX-License-Identifier: MPL-2.0

package cronmonitor

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

var (
	_ resource.Resource                     = (*monitorResource)(nil)
	_ resource.ResourceWithConfigure        = (*monitorResource)(nil)
	_ resource.ResourceWithConfigValidators = (*monitorResource)(nil)
	_ resource.ResourceWithImportState      = (*monitorResource)(nil)
	_ resource.ResourceWithIdentity         = (*monitorResource)(nil)
)

// slugPattern matches the slugs Rustrak stores unchanged (slugify_monitor_slug
// returns them as they are): lowercase letters, digits, underscores and
// hyphens, never two hyphens in a row, starting and ending with a letter or
// digit.
var slugPattern = regexp.MustCompile(`^[a-z0-9](?:(?:-?[a-z0-9_])*-?[a-z0-9])?$`)

var intervalUnits = []string{"minute", "hour", "day", "week", "month", "year"}

// Limits and defaults Rustrak applies to monitor configuration.
const (
	maxNameLength        = 128
	maxSlugLength        = 50
	defaultCheckinMargin = 1
	maxCheckinMargin     = 40_320
	defaultMaxRuntime    = 30
	maxMaxRuntime        = 10_080
	defaultThreshold     = 1
	maxThreshold         = 720
)

// errorSummary names the object in diagnostic summaries.
const errorSummary = "Rustrak cron monitor"

// NewResource returns the rustrak_cron_monitor resource.
func NewResource() resource.Resource {
	return &monitorResource{}
}

type monitorResource struct {
	client *client.Client
}

func (r *monitorResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cron_monitor"
}

func (r *monitorResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A cron monitor that scheduled jobs check in to, through a Sentry SDK or " +
			"`/api/<project_id>/cron/<slug>/`. Missed, failed and timed-out runs open an issue, which alert " +
			"rules then pick up.\n\n" +
			"A check-in that carries `monitor_config` (a Sentry SDK sends one when the job's code gives it a " +
			"monitor config) creates the monitor if it does not exist, and otherwise overwrites the settings it " +
			"names: the schedule (`crontab` or `interval`), `timezone`, `checkin_margin_minutes`, " +
			"`max_runtime_minutes`, `failure_issue_threshold` and `recovery_threshold`. Configure a monitor " +
			"either here or in the job's code, not both, or each undoes the other's changes. A monitor that a " +
			"check-in created can be imported.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Monitor UUID.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.Int64Attribute{
				MarkdownDescription: "ID of the project the monitor belongs to. Changing it replaces the monitor.",
				Required:            true,
				Validators:          []validator.Int64{common.IDValidator()},
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"slug": schema.StringAttribute{
				MarkdownDescription: "Identifier jobs check in with: lowercase letters, digits, hyphens and " +
					"underscores, up to 50 characters. Derived from the name when not set. Changing it replaces " +
					"the monitor and its check-in history.",
				Optional: true,
				Computed: true,
				Validators: []validator.String{
					stringvalidator.LengthAtMost(maxSlugLength),
					stringvalidator.RegexMatches(slugPattern, "must contain only lowercase letters, digits, hyphens and "+
						"underscores, with no two hyphens in a row, and start and end with a letter or digit"),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplaceIfConfigured(),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Display name, up to 128 characters.",
				Required:            true,
				Validators: []validator.String{
					stringvalidator.UTF8LengthBetween(1, maxNameLength),
					common.TrimmedValidator(),
				},
			},
			"crontab": schema.StringAttribute{
				MarkdownDescription: "Schedule as a five-field crontab or an alias such as `@daily`, read in " +
					"`timezone`. Set exactly one of `crontab` and `interval`.",
				Optional:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"interval": schema.SingleNestedAttribute{
				MarkdownDescription: "Schedule as a fixed interval, counted from the previous run. Set exactly one " +
					"of `crontab` and `interval`.",
				Optional: true,
				Attributes: map[string]schema.Attribute{
					"value": schema.Int64Attribute{
						MarkdownDescription: "Number of units between runs.",
						Required:            true,
						Validators:          []validator.Int64{int64validator.Between(1, common.MaxInt32)},
					},
					"unit": schema.StringAttribute{
						MarkdownDescription: "`minute`, `hour`, `day`, `week`, `month` or `year`.",
						Required:            true,
						Validators:          []validator.String{stringvalidator.OneOf(intervalUnits...)},
					},
				},
			},
			"timezone": schema.StringAttribute{
				MarkdownDescription: "IANA time zone the crontab is read in, such as `Europe/Prague`. Defaults to `UTC`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("UTC"),
			},
			"checkin_margin_minutes": boundedAttribute(
				"Minutes a check-in may be late before the run counts as missed (1 to 40320).",
				defaultCheckinMargin, maxCheckinMargin),
			"max_runtime_minutes": boundedAttribute(
				"Minutes a run may stay in progress before it times out (1 to 10080).",
				defaultMaxRuntime, maxMaxRuntime),
			"failure_issue_threshold": boundedAttribute(
				"Consecutive failed runs before an issue opens (1 to 720).",
				defaultThreshold, maxThreshold),
			"recovery_threshold": boundedAttribute(
				"Consecutive successful runs before the issue resolves (1 to 720).",
				defaultThreshold, maxThreshold),
			"muted": schema.BoolAttribute{
				MarkdownDescription: "Keep recording check-ins without opening issues. Defaults to `false`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
		},
	}
}

// boundedAttribute is an optional number between 1 and maximum, with a
// default.
func boundedAttribute(description string, defaultValue, maximum int64) schema.Int64Attribute {
	return schema.Int64Attribute{
		MarkdownDescription: fmt.Sprintf("%s Defaults to `%d`.", description, defaultValue),
		Optional:            true,
		Computed:            true,
		Default:             int64default.StaticInt64(defaultValue),
		Validators:          []validator.Int64{int64validator.Between(1, maximum)},
	}
}

func (r *monitorResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("crontab"), path.MatchRoot("interval")),
	}
}

func (r *monitorResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = identityschema.Schema{
		Attributes: map[string]identityschema.Attribute{
			"project_id": identityschema.Int64Attribute{
				Description:       "ID of the project the monitor belongs to.",
				RequiredForImport: true,
			},
			"slug": identityschema.StringAttribute{
				Description:       "Monitor slug.",
				RequiredForImport: true,
			},
		},
	}
}

func (r *monitorResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = common.ClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (r *monitorResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var plan resourceModel
	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
		return
	}

	projectID, ok := projectIDOf(plan, &resp.Diagnostics)
	if !ok {
		return
	}

	body, err := createRequest(plan)
	if err != nil {
		resp.Diagnostics.AddError("Unable to encode the "+errorSummary, err.Error())
		return
	}

	monitor, err := r.client.CreateMonitor(ctx, projectID, body)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create "+errorSummary, describe(err))
		return
	}

	// Rustrak creates every monitor unmuted.
	if plan.Muted.ValueBool() {
		muted, err := r.client.UpdateMonitor(ctx, projectID, monitor.Slug, rustrakapi.UpdateMonitor{
			IsMuted: nullable.NewNullableWithValue(true),
		})
		if err != nil {
			r.rollbackCreate(ctx, projectID, monitor.Slug, &resp.Diagnostics)
			resp.Diagnostics.AddError("Unable to mute the new "+errorSummary, err.Error())

			return
		}

		monitor = muted
	}

	r.save(ctx, plan, monitor, &resp.State, resp.Identity, &resp.Diagnostics)
}

// rollbackCreate deletes a monitor that could not be muted, so a failed
// apply does not leave an unmuted monitor behind.
func (r *monitorResource) rollbackCreate(ctx context.Context, projectID int32, slug string, diags *diag.Diagnostics) {
	if err := r.client.DeleteMonitor(ctx, projectID, slug); err != nil && !client.IsNotFound(err) {
		diags.AddWarning("Unable to roll back the new "+errorSummary,
			fmt.Sprintf("Monitor %q of project %d was created unmuted and could not be deleted again; delete it manually: %s",
				slug, projectID, err))
	}
}

func (r *monitorResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var state resourceModel
	if !common.Append(&resp.Diagnostics, req.State.Get(ctx, &state)) {
		return
	}

	projectID, ok := projectIDOf(state, &resp.Diagnostics)
	if !ok {
		return
	}

	monitor, err := r.client.GetMonitor(ctx, projectID, state.Slug.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}

	if err != nil {
		resp.Diagnostics.AddError("Unable to read "+errorSummary, err.Error())
		return
	}

	r.save(ctx, state, monitor, &resp.State, resp.Identity, &resp.Diagnostics)
}

func (r *monitorResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var plan resourceModel
	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
		return
	}

	projectID, ok := projectIDOf(plan, &resp.Diagnostics)
	if !ok {
		return
	}

	body, err := updateRequest(plan)
	if err != nil {
		resp.Diagnostics.AddError("Unable to encode the "+errorSummary, err.Error())
		return
	}

	monitor, err := r.client.UpdateMonitor(ctx, projectID, plan.Slug.ValueString(), body)
	if err != nil {
		resp.Diagnostics.AddError("Unable to update "+errorSummary, describe(err))
		return
	}

	r.save(ctx, plan, monitor, &resp.State, resp.Identity, &resp.Diagnostics)
}

func (r *monitorResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var state resourceModel
	if !common.Append(&resp.Diagnostics, req.State.Get(ctx, &state)) {
		return
	}

	projectID, ok := projectIDOf(state, &resp.Diagnostics)
	if !ok {
		return
	}

	err := r.client.DeleteMonitor(ctx, projectID, state.Slug.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete "+errorSummary, err.Error())
	}
}

// ImportState accepts "<project_id>/<slug>" as the import ID, or the
// resource identity.
func (r *monitorResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	identity, diags := importedIdentity(ctx, req)
	if !common.Append(&resp.Diagnostics, diags) {
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), identity.ProjectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("slug"), identity.Slug)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, identity)...)
}

// save stores a monitor returned by the API, keeping the attributes of
// model that the API does not return.
func (r *monitorResource) save(ctx context.Context, model resourceModel, monitor *rustrakapi.MonitorResponse,
	state *tfsdk.State, identity *tfsdk.ResourceIdentity, diags *diag.Diagnostics,
) {
	if err := model.readFrom(monitor); err != nil {
		diags.AddError("Unable to read the "+errorSummary, err.Error())
		return
	}

	diags.Append(state.Set(ctx, model)...)
	diags.Append(common.SetIdentity(ctx, identity, identityModel{ProjectID: model.ProjectID, Slug: model.Slug})...)
}

func importedIdentity(ctx context.Context, req resource.ImportStateRequest) (identityModel, diag.Diagnostics) {
	var (
		identity identityModel
		diags    diag.Diagnostics
	)

	if req.ID == "" {
		if req.Identity == nil {
			diags.AddError("Missing import ID", `Import a monitor as "<project_id>/<slug>".`)
			return identity, diags
		}

		diags.Append(req.Identity.Get(ctx, &identity)...)

		return identity, diags
	}

	projectPart, slug, found := strings.Cut(req.ID, "/")
	projectID, err := common.ParseID32(projectPart)

	if !found || err != nil || slug == "" {
		diags.AddError("Invalid import ID", fmt.Sprintf(`Import a monitor as "<project_id>/<slug>", got %q.`, req.ID))
		return identity, diags
	}

	identity.ProjectID = types.Int64Value(int64(projectID))
	identity.Slug = types.StringValue(slug)

	return identity, diags
}

func projectIDOf(model resourceModel, diags *diag.Diagnostics) (int32, bool) {
	id, err := common.ID32(model.ProjectID)
	if err != nil {
		diags.AddAttributeError(path.Root("project_id"), "Invalid project ID", err.Error())
		return 0, false
	}

	return id, true
}

// describe turns an API error into a diagnostic detail, with a hint for the
// errors users can fix themselves.
func describe(err error) string {
	if client.IsConflict(err) {
		return err.Error() + "\n\nAnother monitor of this project already uses this slug. A job that checks in " +
			"with `monitor_config` creates its monitor itself: to manage that monitor, import it " +
			"(ID `<project_id>/<slug>`); otherwise set a different `slug`."
	}

	return err.Error()
}
