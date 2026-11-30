// SPDX-License-Identifier: MPL-2.0

package project

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

var (
	_ resource.Resource                = (*projectResource)(nil)
	_ resource.ResourceWithConfigure   = (*projectResource)(nil)
	_ resource.ResourceWithImportState = (*projectResource)(nil)
	_ resource.ResourceWithIdentity    = (*projectResource)(nil)
)

// slugPattern matches slugs Rustrak stores unchanged. Rustrak slugifies
// whatever it gets, so anything else would come back different and leave a
// permanent diff.
var slugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// namePattern rejects leading and trailing whitespace, which Rustrak trims.
var namePattern = regexp.MustCompile(`^\S(.*\S)?$`)

// disableableProducts are the products a project can stop storing; issues
// cannot be disabled.
var disableableProducts = []string{"agents", "crons", "feedback", "logs", "performance", "releases"}

// Limits Rustrak enforces on project settings.
const (
	maxNameLength = 255
	maxSlugLength = 100
	minRateLimit  = 1
	minResolveAge = 1
	maxResolveAge = 720
)

// errorSummary names the object in diagnostic summaries.
const errorSummary = "Rustrak project"

// NewResource returns the rustrak_project resource.
func NewResource() resource.Resource {
	return &projectResource{}
}

type projectResource struct {
	client *client.Client
}

func (r *projectResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project"
}

func (r *projectResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A Rustrak project: the target that SDKs send errors, transactions and logs to, " +
			"through the project's DSN.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "Numeric project ID. It is part of the DSN and of the API paths of the project.",
				Computed:            true,
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Display name, up to 255 characters, without leading or trailing whitespace.",
				Required:            true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, maxNameLength),
					stringvalidator.RegexMatches(namePattern, "must not start or end with whitespace"),
				},
			},
			"slug": schema.StringAttribute{
				MarkdownDescription: "URL-friendly identifier: lowercase letters, digits and single hyphens, up to 100 characters. " +
					"Derived from the name when not set (Rustrak then appends a number if it is taken). " +
					"Can be changed later, but not cleared.",
				Optional: true,
				Computed: true,
				Validators: []validator.String{
					stringvalidator.LengthAtMost(maxSlugLength),
					stringvalidator.RegexMatches(slugPattern, "must contain only lowercase letters, digits and single hyphens"),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"platform": schema.StringAttribute{
				MarkdownDescription: "Platform of the project, such as `python-django` or `javascript-nextjs`. " +
					"When not set, Rustrak assigns one from the first event the project receives. " +
					"Can be changed later, but not cleared.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"rate_limit_per_minute": schema.Int64Attribute{
				MarkdownDescription: "Maximum events per minute the project accepts. It can only tighten the instance-wide " +
					"limit, never raise it. Not set means no project limit.",
				Optional:   true,
				Validators: []validator.Int64{int64validator.AtLeast(minRateLimit)},
			},
			"rate_limit_per_hour": schema.Int64Attribute{
				MarkdownDescription: "Maximum events per hour the project accepts, like `rate_limit_per_minute`.",
				Optional:            true,
				Validators:          []validator.Int64{int64validator.AtLeast(minRateLimit)},
			},
			"resolve_age": schema.Int64Attribute{
				MarkdownDescription: "Resolve an unresolved issue after this many hours without a new event (1 to 720). " +
					"A later event reopens it as a regression. Not set turns automatic resolving off.",
				Optional:   true,
				Validators: []validator.Int64{int64validator.Between(minResolveAge, maxResolveAge)},
			},
			"disabled_products": schema.SetAttribute{
				MarkdownDescription: "Products the project stops storing: `agents`, `crons`, `feedback`, `logs`, " +
					"`performance` or `releases`. Data already stored is kept. Defaults to none.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Default:     setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})),
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(stringvalidator.OneOf(disableableProducts...)),
				},
			},
			"deletion_protection": schema.BoolAttribute{
				MarkdownDescription: "Refuse to delete the project. Deleting a project deletes all its data, so this " +
					"defaults to `true`: set it to `false` and apply before destroying the project.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
			},
			"dsn": schema.StringAttribute{
				MarkdownDescription: "DSN to configure SDKs with. Null when the token lacks the `client-keys:read` permission.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"sentry_key": schema.StringAttribute{
				MarkdownDescription: "Public key of the DSN. Null when the token lacks the `client-keys:read` permission.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *projectResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = identityschema.Schema{
		Attributes: map[string]identityschema.Attribute{
			"id": identityschema.Int64Attribute{
				Description:       "Numeric project ID.",
				RequiredForImport: true,
			},
		},
	}
}

func (r *projectResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = common.ClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (r *projectResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var plan resourceModel
	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
		return
	}

	settings, needsSettings, diags := settingsRequest(ctx, plan)
	if !common.Append(&resp.Diagnostics, diags) {
		return
	}

	project, err := r.client.CreateProject(ctx, createRequest(plan))
	if err != nil {
		resp.Diagnostics.AddError("Unable to create "+errorSummary, describe(err))
		return
	}

	if needsSettings {
		configured, err := r.client.UpdateProject(ctx, project.Id, settings)
		if err != nil {
			r.rollbackCreate(ctx, project.Id, &resp.Diagnostics)
			resp.Diagnostics.AddError("Unable to configure the new "+errorSummary, describe(err))

			return
		}

		project = configured
	}

	resp.Diagnostics.Append(plan.readFrom(ctx, project)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(setIdentity(ctx, resp.Identity, plan.ID)...)
}

// rollbackCreate deletes a project whose follow-up configuration failed, so
// a failed apply leaves nothing behind. Saving the half-configured project
// instead would taint it, and deletion_protection would then block the
// replacement.
func (r *projectResource) rollbackCreate(ctx context.Context, id int32, diags *diag.Diagnostics) {
	if err := r.client.DeleteProject(ctx, id); err != nil && !client.IsNotFound(err) {
		diags.AddWarning("Unable to roll back the new "+errorSummary,
			fmt.Sprintf("Project %d was created but could not be configured or deleted again; delete it manually: %s", id, err))
	}
}

func (r *projectResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var state resourceModel
	if !common.Append(&resp.Diagnostics, req.State.Get(ctx, &state)) {
		return
	}

	id, ok := projectID(state.ID, &resp.Diagnostics)
	if !ok {
		return
	}

	project, err := r.client.GetProject(ctx, id)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}

	if err != nil {
		resp.Diagnostics.AddError("Unable to read "+errorSummary, describe(err))
		return
	}

	// Imported projects have no deletion_protection in state yet.
	if state.DeletionProtection.IsNull() {
		state.DeletionProtection = types.BoolValue(true)
	}

	resp.Diagnostics.Append(state.readFrom(ctx, project)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	resp.Diagnostics.Append(setIdentity(ctx, resp.Identity, state.ID)...)
}

func (r *projectResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var plan resourceModel
	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
		return
	}

	id, ok := projectID(plan.ID, &resp.Diagnostics)
	if !ok {
		return
	}

	body, diags := updateRequest(ctx, plan)
	if !common.Append(&resp.Diagnostics, diags) {
		return
	}

	project, err := r.client.UpdateProject(ctx, id, body)
	if err != nil {
		resp.Diagnostics.AddError("Unable to update "+errorSummary, describe(err))
		return
	}

	resp.Diagnostics.Append(plan.readFrom(ctx, project)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(setIdentity(ctx, resp.Identity, plan.ID)...)
}

func (r *projectResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var state resourceModel
	if !common.Append(&resp.Diagnostics, req.State.Get(ctx, &state)) {
		return
	}

	if state.DeletionProtection.ValueBool() {
		resp.Diagnostics.AddError("Project is protected from deletion", fmt.Sprintf(
			"Project %q has deletion_protection enabled. Deleting it would delete all its data. "+
				"Set deletion_protection = false, apply, and then destroy it.", state.Slug.ValueString()))

		return
	}

	id, ok := projectID(state.ID, &resp.Diagnostics)
	if !ok {
		return
	}

	if err := r.client.DeleteProject(ctx, id); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete "+errorSummary, describe(err))
	}
}

// ImportState accepts the numeric project ID, either as the import ID
// (`tofu import rustrak_project.api 42`) or through the resource identity.
func (r *projectResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, diags := importedID(ctx, req)
	if !common.Append(&resp.Diagnostics, diags) {
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	resp.Diagnostics.Append(setIdentity(ctx, resp.Identity, types.Int64Value(id))...)
}

func importedID(ctx context.Context, req resource.ImportStateRequest) (int64, diag.Diagnostics) {
	var diags diag.Diagnostics

	if req.ID != "" {
		id, err := common.ParseID32(req.ID)
		if err != nil {
			diags.AddError("Invalid import ID", "Import a project by its numeric ID: "+err.Error())
		}

		return int64(id), diags
	}

	if req.Identity == nil {
		diags.AddError("Missing import ID", "Import a project by its numeric ID.")
		return 0, diags
	}

	var identity identityModel

	diags.Append(req.Identity.Get(ctx, &identity)...)

	return identity.ID.ValueInt64(), diags
}

// projectID converts the ID from state or plan, reporting a diagnostic when
// it is not a valid Rustrak ID.
func projectID(value types.Int64, diags *diag.Diagnostics) (int32, bool) {
	id, err := common.ID32(value)
	if err != nil {
		diags.AddAttributeError(path.Root("id"), "Invalid "+errorSummary+" ID", err.Error())
		return 0, false
	}

	return id, true
}

// setIdentity stores the project's identity when the client supports
// resource identity (OpenTofu and Terraform 1.12 and later).
func setIdentity(ctx context.Context, identity *tfsdk.ResourceIdentity, id types.Int64) diag.Diagnostics {
	if identity == nil {
		return nil
	}

	return identity.Set(ctx, identityModel{ID: id})
}

// describe turns an API error into a diagnostic detail, with a hint for the
// errors users can fix themselves.
func describe(err error) string {
	if client.IsConflict(err) {
		return err.Error() + "\n\nAnother project already uses this slug. Choose a different `slug`."
	}

	return err.Error()
}
