// SPDX-License-Identifier: MPL-2.0

package uptimemonitor

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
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

// Limits and defaults Rustrak applies to uptime monitors (models/uptime.rs).
const (
	maxNameLength            = 128
	maxEnvironmentLength     = 64
	defaultEnvironment       = "production"
	maxURLLength             = 255
	defaultMethod            = "GET"
	minTimeoutMS             = 1_000
	maxTimeoutMS             = 60_000
	defaultDowntimeThreshold = 3
	defaultRecoveryThreshold = 1
	maxThreshold             = 720
	maxRequestSize           = 1_000
)

var (
	intervals = []int64{60, 300, 600, 1200, 1800, 3600}
	methods   = []string{"GET", "POST", "HEAD", "PUT", "DELETE", "PATCH", "OPTIONS"}

	// reservedHeaders are refused in a monitor: Rustrak sets the first four
	// itself, and since 0.40.1 refuses Connection, which could name headers a
	// proxy on the way must drop.
	reservedHeaders = []string{"host", "content-length", "transfer-encoding", "sentry-trace", "connection"}

	// headerName is an HTTP token; headerValue refuses control characters.
	headerName  = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")
	headerValue = regexp.MustCompile(`^[^\x00-\x08\x0a-\x1f\x7f]*$`)
)

// errorSummary names the object in diagnostic summaries.
const errorSummary = "Rustrak uptime monitor"

// NewResource returns the rustrak_uptime_monitor resource.
func NewResource() resource.Resource {
	return &monitorResource{}
}

type monitorResource struct {
	client *client.Client
}

func (r *monitorResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_uptime_monitor"
}

func (r *monitorResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An uptime monitor: Rustrak requests a URL on an interval and opens an issue when it " +
			"stops answering with a 2xx status, which alert rules then pick up. Needs the `uptime` permissions on " +
			"the project.\n\n" +
			"Request headers are a [write-only attribute](https://opentofu.org/docs/language/ephemerality/write-only-attributes/): " +
			"they are never stored in state and Rustrak never returns their values. They are sent when the monitor " +
			"is created, whenever `headers_wo_version` changes and when the URL moves to another scheme, host or " +
			"port, where Rustrak does not keep the stored ones. Any other update leaves the stored headers as they are.",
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
			"name": schema.StringAttribute{
				MarkdownDescription: "Display name, up to 128 characters.",
				Required:            true,
				Validators: []validator.String{
					stringvalidator.UTF8LengthBetween(1, maxNameLength),
					common.TrimmedValidator(),
				},
			},
			"environment": schema.StringAttribute{
				MarkdownDescription: "Environment of the issues an outage opens, up to 64 characters. Defaults to " +
					"`production`.",
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString(defaultEnvironment),
				Validators: []validator.String{
					stringvalidator.UTF8LengthBetween(1, maxEnvironmentLength),
					common.TrimmedValidator(),
				},
			},
			"url": schema.StringAttribute{
				MarkdownDescription: "The http:// or https:// URL to request, up to 255 characters. It must not " +
					"contain credentials: Rustrak shows the URL on the outage issue and its alerts, so send them " +
					"in `headers_wo`. Redirects are followed, but not to another origin when the monitor has headers.",
				Required:   true,
				Validators: []validator.String{checkURLValidator{}},
			},
			"method": schema.StringAttribute{
				MarkdownDescription: "HTTP method: `GET`, `POST`, `HEAD`, `PUT`, `DELETE`, `PATCH` or `OPTIONS`. " +
					"Defaults to `GET`.",
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString(defaultMethod),
				Validators: []validator.String{stringvalidator.OneOf(methods...)},
			},
			"body": schema.StringAttribute{
				MarkdownDescription: "Request body.",
				Optional:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"interval_seconds": schema.Int64Attribute{
				MarkdownDescription: "Seconds between checks: `60`, `300`, `600`, `1200`, `1800` or `3600`.",
				Required:            true,
				Validators:          []validator.Int64{int64validator.OneOf(intervals...)},
			},
			"timeout_ms": schema.Int64Attribute{
				MarkdownDescription: "Milliseconds the URL has to answer, 1000 to 60000.",
				Required:            true,
				Validators:          []validator.Int64{int64validator.Between(minTimeoutMS, maxTimeoutMS)},
			},
			"downtime_threshold": thresholdAttribute(
				"Consecutive failed checks before the monitor is down and opens an issue (1 to 720).",
				defaultDowntimeThreshold),
			"recovery_threshold": thresholdAttribute(
				"Consecutive successful checks before the monitor is up again (1 to 720).",
				defaultRecoveryThreshold),
			"assertion": schema.StringAttribute{
				CustomType: assertionType{},
				MarkdownDescription: "What a healthy answer looks like, as JSON in Sentry's uptime assertion format " +
					"(`{\"root\": …}`), most easily written with `jsonencode`: a status code, a header, a value in " +
					"the JSON body, or several combined with `and`, `or` and `not`. With an assertion only the " +
					"assertion decides, so include a `status_code_check`; without one, any 2xx answer is healthy. " +
					"See [Assert on the response](https://rustrak.dev/usage/uptime/#assert-on-the-response).",
				Optional:   true,
				Validators: []validator.String{assertionValidator{}},
			},
			"trace_sampling": schema.BoolAttribute{
				MarkdownDescription: "Mark the `sentry-trace` header Rustrak sends with each request as sampled, so " +
					"a Sentry SDK on the checked service records the trace. Defaults to `false`.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether Rustrak runs the checks. Defaults to `true`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
			},
			"headers_wo": schema.MapAttribute{
				MarkdownDescription: "Write-only. Extra request headers, usually carrying credentials. Not stored in " +
					"state; see above for when they are sent. `Host`, `Content-Length`, `Transfer-Encoding` and " +
					"`sentry-trace` are set by Rustrak, and `Connection` is refused. The request line, headers and " +
					"body together may take at most 1000 bytes.",
				ElementType: types.StringType,
				Optional:    true,
				WriteOnly:   true,
				Validators: []validator.Map{
					mapvalidator.KeysAre(
						stringvalidator.RegexMatches(headerName, "must be a valid HTTP header name"),
						stringvalidator.NoneOfCaseInsensitive(reservedHeaders...),
					),
					mapvalidator.ValueStringsAre(
						stringvalidator.RegexMatches(headerValue, "must not contain control characters"),
					),
				},
			},
			"headers_wo_version": schema.Int64Attribute{
				MarkdownDescription: "Change this number to send `headers_wo`: after changing a header, or to remove " +
					"headers deleted from the configuration. Other updates leave the stored headers as they are. " +
					"Rustrak refuses to move the URL to another origin while it stores headers that `headers_wo` " +
					"does not set; changing this number then removes them.",
				Optional: true,
			},
		},
	}
}

// thresholdAttribute is an optional number of checks between 1 and
// maxThreshold, with a default.
func thresholdAttribute(description string, defaultValue int64) schema.Int64Attribute {
	return schema.Int64Attribute{
		MarkdownDescription: fmt.Sprintf("%s Defaults to `%d`.", description, defaultValue),
		Optional:            true,
		Computed:            true,
		Default:             int64default.StaticInt64(defaultValue),
		Validators:          []validator.Int64{int64validator.Between(1, maxThreshold)},
	}
}

// ValidateConfig reports a request Rustrak would refuse as too large, once
// everything it is made of is known.
func (r *monitorResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config resourceModel
	if !common.Append(&resp.Diagnostics, req.Config.Get(ctx, &config)) {
		return
	}

	size, known := requestSize(ctx, config)
	if !known || size <= maxRequestSize {
		return
	}

	resp.Diagnostics.AddError("Request too large", fmt.Sprintf(
		"The check's request line, headers and body take %d bytes; Rustrak accepts at most %d.", size, maxRequestSize))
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

	plan, config, ok := common.PlanAndConfig[resourceModel](ctx, req.Plan, req.Config, &resp.Diagnostics)
	if !ok {
		return
	}

	projectID, ok := projectIDOf(plan, &resp.Diagnostics)
	if !ok {
		return
	}

	body, diags := createRequest(ctx, plan, config)
	if !common.Append(&resp.Diagnostics, diags) {
		return
	}

	monitor, err := r.client.CreateUptimeMonitor(ctx, projectID, body)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create "+errorSummary, err.Error())
		return
	}

	// Rustrak creates every monitor active.
	if !plan.Enabled.ValueBool() {
		disabled, err := r.client.UpdateUptimeMonitor(ctx, projectID, monitor.Id, disableRequest())
		if err != nil {
			r.rollbackCreate(ctx, projectID, monitor.Id, &resp.Diagnostics)
			resp.Diagnostics.AddError("Unable to disable the new "+errorSummary, err.Error())

			return
		}

		monitor = disabled
	}

	save(ctx, plan, monitor, &resp.State, resp.Identity, &resp.Diagnostics)
}

// rollbackCreate deletes a monitor that could not be disabled, so a failed
// apply does not leave a monitor running that the configuration wants off.
func (r *monitorResource) rollbackCreate(ctx context.Context, projectID int32, id uuid.UUID, diags *diag.Diagnostics) {
	if err := r.client.DeleteUptimeMonitor(ctx, projectID, id); err != nil && !client.IsNotFound(err) {
		diags.AddWarning("Unable to roll back the new "+errorSummary,
			fmt.Sprintf("Uptime monitor %s of project %d was created active and could not be deleted again; "+
				"delete it manually: %s", id, projectID, err))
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

	projectID, id, ok := idsOf(state, &resp.Diagnostics)
	if !ok {
		return
	}

	monitor, err := r.client.GetUptimeMonitor(ctx, projectID, id)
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

	plan, config, ok := common.PlanAndConfig[resourceModel](ctx, req.Plan, req.Config, &resp.Diagnostics)
	if !ok {
		return
	}

	var state resourceModel
	if !common.Append(&resp.Diagnostics, req.State.Get(ctx, &state)) {
		return
	}

	projectID, id, ok := idsOf(plan, &resp.Diagnostics)
	if !ok {
		return
	}

	body, diags := updateRequest(ctx, plan, config, sendHeaders(plan, state, config))
	if !common.Append(&resp.Diagnostics, diags) {
		return
	}

	monitor, err := r.client.UpdateUptimeMonitor(ctx, projectID, id, body)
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

	err := r.client.DeleteUptimeMonitor(ctx, projectID, id)
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete "+errorSummary, err.Error())
	}
}

// ImportState accepts "<project_id>/<id>" as the import ID, or the resource
// identity. Headers cannot be imported.
func (r *monitorResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	identity, diags := importedIdentity(ctx, req)
	if !common.Append(&resp.Diagnostics, diags) {
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), identity.ProjectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), identity.ID)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, identity)...)
}

// save stores a monitor returned by the API, keeping the attributes of
// model that the API does not return.
func save(ctx context.Context, model resourceModel, monitor *rustrakapi.UptimeMonitorResponse,
	state *tfsdk.State, identity *tfsdk.ResourceIdentity, diags *diag.Diagnostics,
) {
	diags.Append(model.readFrom(monitor)...)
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
		diags.AddError("Missing import ID", `Import an uptime monitor as "<project_id>/<id>".`)
		return identity, diags
	}

	if !common.Append(&diags, req.Identity.Get(ctx, &identity)) {
		return identity, diags
	}

	id, err := uuid.Parse(identity.ID.ValueString())
	if err != nil {
		diags.AddAttributeError(path.Root("id"), "Invalid uptime monitor ID", err.Error())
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
			`Import an uptime monitor as "<project_id>/<id>", with the monitor's UUID; got %q.`, importID))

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
		diags.AddAttributeError(path.Root("id"), "Invalid uptime monitor ID", err.Error())
		return 0, uuid.Nil, false
	}

	return projectID, id, true
}
