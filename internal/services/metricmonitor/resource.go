// SPDX-License-Identifier: MPL-2.0

package metricmonitor

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

var (
	_ resource.Resource                   = (*monitorResource)(nil)
	_ resource.ResourceWithConfigure      = (*monitorResource)(nil)
	_ resource.ResourceWithValidateConfig = (*monitorResource)(nil)
	_ resource.ResourceWithImportState    = (*monitorResource)(nil)
	_ resource.ResourceWithIdentity       = (*monitorResource)(nil)
)

// Limits Rustrak applies to metric monitors (models/metric_monitor.rs).
const (
	maxUnitLength        = 32
	maxEnvironmentLength = 64
)

var (
	// metricName matches the names Rustrak stores samples under: Relay's
	// normalized form.
	metricName = regexp.MustCompile(`^[A-Za-z0-9_.]+$`)
	// notBlank matches text with something other than whitespace; Rustrak
	// stores a blank query as none.
	notBlank    = regexp.MustCompile(`\S`)
	metricTypes = []string{"counter", "gauge", "distribution"}
	aggregates  = aggregatesOf["distribution"]
	windows     = []int64{5, 10, 15, 30, 60, 120, 180, 240, 360, 720, 1440}
	comparisons = []string{"above", "below"}
)

// errorSummary names the object in diagnostic summaries.
const errorSummary = "Rustrak metric monitor"

// NewResource returns the rustrak_metric_monitor resource.
func NewResource() resource.Resource {
	return &monitorResource{}
}

type monitorResource struct {
	client *client.Client
}

func (r *monitorResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_metric_monitor"
}

func (r *monitorResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A metric monitor watches one application metric of a project, read over a window, " +
			"and opens an error issue when it crosses a threshold; the issue resolves when the metric comes back. " +
			"Changing anything but the name starts the monitor over and resolves its open issue. Needs the " +
			"`monitors` permissions and `metrics:read` on the project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Monitor UUID.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.Int64Attribute{
				MarkdownDescription: "ID of the project. Changing it replaces the monitor.",
				Required:            true,
				Validators:          []validator.Int64{common.IDValidator()},
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the monitor, shown on the issue it opens.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1), common.TrimmedValidator()},
			},
			"metric_name": schema.StringAttribute{
				MarkdownDescription: "Name of the metric the SDK sends, such as `checkout.duration`: letters, digits, " +
					"`_` and `.`.",
				Required: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(metricName, "must hold only letters, digits, _ and ."),
				},
			},
			"metric_type": schema.StringAttribute{
				MarkdownDescription: "`counter`, `gauge` or `distribution`, as the SDK sends the metric.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.OneOf(metricTypes...)},
			},
			"metric_unit": schema.StringAttribute{
				MarkdownDescription: "Unit the samples carry, such as `millisecond`; `none` for samples sent without " +
					"one. Not set reads samples of any unit.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.UTF8LengthBetween(1, maxUnitLength),
				},
			},
			"aggregate": schema.StringAttribute{
				MarkdownDescription: "How the samples in the window fold into one value: `sum`, `per_second` and " +
					"`per_minute` for any metric; `min`, `max`, `avg` and `count` for gauges and distributions; " +
					"`p50`, `p75`, `p90`, `p95` and `p99` for distributions.",
				Required:   true,
				Validators: []validator.String{stringvalidator.OneOf(aggregates...)},
			},
			"query": schema.StringAttribute{
				MarkdownDescription: "Filter on the samples' attributes, as space-separated `key:value` pairs " +
					"(quote values with spaces). Not set reads every sample.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(notBlank, "must not be blank; leave it out to read every sample"),
				},
			},
			"environment": schema.StringAttribute{
				MarkdownDescription: "Environment the samples come from. Not set reads every environment.",
				Optional:            true,
				Validators:          []validator.String{stringvalidator.UTF8LengthBetween(1, maxEnvironmentLength)},
			},
			"window_minutes": schema.Int64Attribute{
				MarkdownDescription: "Minutes the value is read over: 5, 10, 15, 30, 60, 120, 180, 240, 360, 720 or " +
					"1440. Longer windows are read less often, up to every 15 minutes.",
				Required:   true,
				Validators: []validator.Int64{int64validator.OneOf(windows...)},
			},
			"comparison": schema.StringAttribute{
				MarkdownDescription: "`above`: a value over `threshold` is the problem; `below`: one under it.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.OneOf(comparisons...)},
			},
			"threshold": schema.Float64Attribute{
				MarkdownDescription: "Value the metric must not cross. Equal to it is still healthy.",
				Required:            true,
			},
		},
	}
}

// ValidateConfig refuses an aggregate the metric type does not have, as
// Rustrak would.
func (r *monitorResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config resourceModel
	if !common.Append(&resp.Diagnostics, req.Config.Get(ctx, &config)) {
		return
	}

	if config.MetricType.IsUnknown() || config.MetricType.IsNull() || config.Aggregate.IsUnknown() || config.Aggregate.IsNull() {
		return
	}

	allowed, known := aggregatesOf[config.MetricType.ValueString()]
	if !known || slices.Contains(allowed, config.Aggregate.ValueString()) {
		return
	}

	resp.Diagnostics.AddAttributeError(path.Root("aggregate"), "Aggregate not available for this metric type",
		fmt.Sprintf("A %s takes %s.", config.MetricType.ValueString(), strings.Join(allowed, ", ")))
}

func (r *monitorResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = identityschema.Schema{
		Attributes: map[string]identityschema.Attribute{
			"project_id": identityschema.Int64Attribute{
				Description:       "ID of the project the monitor belongs to.",
				RequiredForImport: true,
			},
			"id": identityschema.StringAttribute{
				Description:       "Monitor UUID.",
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

	monitor, err := r.client.CreateMetricMonitor(ctx, projectID, request(plan))
	if err != nil {
		resp.Diagnostics.AddError("Unable to create "+errorSummary, err.Error())
		return
	}

	save(ctx, plan, monitor, &resp.State, resp.Identity, &resp.Diagnostics)
}

func (r *monitorResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var state resourceModel
	if !common.Append(&resp.Diagnostics, req.State.Get(ctx, &state)) {
		return
	}

	projectID, id, ok := idsOf(state, &resp.Diagnostics)
	if !ok {
		return
	}

	monitor, err := r.client.GetMetricMonitor(ctx, projectID, id)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}

	if err != nil {
		resp.Diagnostics.AddError("Unable to read "+errorSummary, err.Error())
		return
	}

	save(ctx, state, monitor, &resp.State, resp.Identity, &resp.Diagnostics)
}

func (r *monitorResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var plan resourceModel
	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
		return
	}

	projectID, id, ok := idsOf(plan, &resp.Diagnostics)
	if !ok {
		return
	}

	monitor, err := r.client.UpdateMetricMonitor(ctx, projectID, id, request(plan))
	if err != nil {
		resp.Diagnostics.AddError("Unable to update "+errorSummary, err.Error())
		return
	}

	save(ctx, plan, monitor, &resp.State, resp.Identity, &resp.Diagnostics)
}

func (r *monitorResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var state resourceModel
	if !common.Append(&resp.Diagnostics, req.State.Get(ctx, &state)) {
		return
	}

	projectID, id, ok := idsOf(state, &resp.Diagnostics)
	if !ok {
		return
	}

	err := r.client.DeleteMetricMonitor(ctx, projectID, id)
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete "+errorSummary, err.Error())
	}
}

// ImportState accepts "<project_id>/<id>" as the import ID, or the resource
// identity.
func (r *monitorResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	identity, diags := importedIdentity(ctx, req)
	if !common.Append(&resp.Diagnostics, diags) {
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), identity.ProjectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), identity.ID)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, identity)...)
}

// save stores a monitor returned by the API.
func save(ctx context.Context, model resourceModel, monitor *rustrakapi.MetricMonitor,
	state *tfsdk.State, identity *tfsdk.ResourceIdentity, diags *diag.Diagnostics,
) {
	model.readFrom(monitor)
	diags.Append(state.Set(ctx, model)...)
	diags.Append(common.SetIdentity(ctx, identity, identityModel{ProjectID: model.ProjectID, ID: model.ID})...)
}

// importedIdentity reads the monitor to import from the import ID or the
// resource identity, with the UUID in Rustrak's form so the identity does
// not change on the first read.
func importedIdentity(ctx context.Context, req resource.ImportStateRequest) (identityModel, diag.Diagnostics) {
	var (
		identity identityModel
		diags    diag.Diagnostics
	)

	if req.ID != "" {
		return identityFromImportID(req.ID)
	}

	if req.Identity == nil {
		diags.AddError("Missing import ID", `Import a metric monitor as "<project_id>/<id>".`)
		return identity, diags
	}

	if !common.Append(&diags, req.Identity.Get(ctx, &identity)) {
		return identity, diags
	}

	id, err := uuid.Parse(identity.ID.ValueString())
	if err != nil {
		diags.AddAttributeError(path.Root("id"), "Invalid metric monitor ID", err.Error())
		return identity, diags
	}

	identity.ID = types.StringValue(id.String())

	return identity, diags
}

// identityFromImportID parses "<project_id>/<id>".
func identityFromImportID(importID string) (identityModel, diag.Diagnostics) {
	var (
		identity identityModel
		diags    diag.Diagnostics
	)

	projectPart, idPart, _ := strings.Cut(importID, "/")
	projectID, projectErr := common.ParseID32(projectPart)
	id, idErr := uuid.Parse(idPart)

	if projectErr != nil || idErr != nil {
		diags.AddError("Invalid import ID", fmt.Sprintf(
			`Import a metric monitor as "<project_id>/<id>", with the monitor's UUID; got %q.`, importID))

		return identity, diags
	}

	identity.ProjectID = types.Int64Value(int64(projectID))
	identity.ID = types.StringValue(id.String())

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

// idsOf returns the project ID and the monitor UUID an existing monitor is
// addressed by.
func idsOf(model resourceModel, diags *diag.Diagnostics) (int32, uuid.UUID, bool) {
	projectID, ok := projectIDOf(model, diags)
	if !ok {
		return 0, uuid.Nil, false
	}

	id, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		diags.AddAttributeError(path.Root("id"), "Invalid metric monitor ID", err.Error())
		return 0, uuid.Nil, false
	}

	return projectID, id, true
}
