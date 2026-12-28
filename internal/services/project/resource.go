// SPDX-License-Identifier: MPL-2.0

package project

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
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

// disableableProducts are the products a project can stop storing; issues
// cannot be disabled.
var disableableProducts = []string{"agents", "crons", "feedback", "logs", "metrics", "performance", "releases", "replays"}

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
					common.TrimmedValidator(),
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
			"resolve_age_hours": schema.Int64Attribute{
				MarkdownDescription: "Resolve an unresolved issue after this many hours without a new event (1 to 720). " +
					"A later event reopens it as a regression. Not set turns automatic resolving off.",
				Optional:   true,
				Validators: []validator.Int64{int64validator.Between(minResolveAge, maxResolveAge)},
			},
			"disabled_products": schema.SetAttribute{
				MarkdownDescription: "Products the project stops storing: `agents`, `crons`, `feedback`, `logs`, " +
					"`metrics`, `performance`, `releases` or `replays` (session replays). Data already stored is " +
					"kept. Defaults to none.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Default:     setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})),
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(stringvalidator.OneOf(disableableProducts...)),
				},
			},
			"scrub_ip_addresses": schema.BoolAttribute{
				MarkdownDescription: "Do not store the client's IP address: the address an event came from and the " +
					"IP fields of what it carries. It applies to what arrives from then on; data already stored keeps " +
					"its addresses. Defaults to `false`. A server started with `RUSTRAK_SCRUB_IP_ADDRESSES` stores no " +
					"address for any project, whatever this says.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
			},
			"scrub_data": schema.BoolAttribute{
				MarkdownDescription: "Filter personal data out of what the project receives before it is stored " +
					"(Sentry's *Data Scrubber*), with the default scrubbers and `sensitive_fields`. It applies to what " +
					"arrives from then on. Defaults to `true`. `relay_pii_config` and `scrub_ip_addresses` work " +
					"without it, and a server started with `RUSTRAK_SCRUB_DATA` scrubs every project, whatever this says.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
			},
			"scrub_defaults": schema.BoolAttribute{
				MarkdownDescription: "Use the default scrubbers: passwords, tokens, card numbers and the like become " +
					"`[Filtered]` or a placeholder such as `[creditcard]`. Defaults to `true`; without `scrub_data` it has " +
					"no effect. A server started with `RUSTRAK_SCRUB_DEFAULTS` uses them, whatever this says, in every project " +
					"that `scrub_data` or `RUSTRAK_SCRUB_DATA` scrubs.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
			},
			"sensitive_fields": fieldsAttribute("Names of keys whose values `scrub_data` filters as well, matched in any case and " +
				"anywhere in a key: `card_number` also filters `old_card_number`. A text value that contains a name is " +
				"filtered whole too, and what is filtered cannot be recovered, so avoid short names: `pin` would also " +
				"filter the value `shipping`. Up to 4000 characters all together. Defaults to none."),
			"safe_fields": fieldsAttribute("Keys, or selectors such as `extra.order.**`, that `scrub_data` never filters. " +
				"`scrub_ip_addresses` skips them too, so an IP address in one is stored, except in the fields made for " +
				"it, such as `user.ip_address`. The rules in `relay_pii_config` still apply to them. Defaults to none."),
			"relay_pii_config": schema.StringAttribute{
				MarkdownDescription: "Advanced data scrubbing: rules, and the selectors each applies to, as JSON in the " +
					"format of Sentry's `relayPiiConfig`; write it with `jsonencode`. The rules run before the data " +
					"scrubber, and also with `scrub_data` off. Rustrak checks the selectors and patterns when it is " +
					"applied, but skips a rule that does not exist, so the plan warns about a name that is neither in " +
					"`rules` nor starts with `@`; the names of built-in rules are not checked. Not set means no rules. See [Data scrubbing](https://rustrak.dev/usage/data-scrubbing/).",
				CustomType: jsontypes.NormalizedType{},
				Optional:   true,
				Validators: []validator.String{piiConfigValidator{}},
			},
			"replay_rage_click_issues": schema.BoolAttribute{
				MarkdownDescription: "Open an issue for a rage click in a session replay: someone clicked the same " +
					"link, button or input five times or more and the page did not change. Defaults to `true`.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
			},
			"replay_hydration_error_issues": schema.BoolAttribute{
				MarkdownDescription: "Open an issue for a React hydration error in a session replay: the HTML the " +
					"server rendered does not match the page. Defaults to `true`.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
			},
			"deletion_protection": schema.BoolAttribute{
				MarkdownDescription: "Refuse to delete the project. Deleting a project deletes all its data, so this " +
					"defaults to `true`: set it to `false` and apply before destroying the project.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
			},
			"forward_dsn": schema.StringAttribute{
				MarkdownDescription: "Sentry DSN the project sends every event it receives on to, as it arrived, so " +
					"Rustrak can run beside Sentry. Best effort: failures are only logged, and a Sentry on a private " +
					"network is skipped unless the server sets `RUSTRAK_ALERTS_ALLOW_PRIVATE_NETWORKS`. Setting or " +
					"changing it needs the `client-keys:read` permission; without it Rustrak does not return it, and " +
					"the provider keeps the configured value.",
				Optional:   true,
				Sensitive:  true,
				Validators: []validator.String{sentryDSNValidator{}, common.TrimmedValidator()},
			},
			"forward_enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether events go on to `forward_dsn`. Defaults to `true`; changing it needs the " +
					"`client-keys:read` permission.",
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

// fieldsAttribute is a set of field names for the data scrubber, empty by
// default. Rustrak trims the names and drops blank ones.
func fieldsAttribute(description string) schema.SetAttribute {
	return schema.SetAttribute{
		MarkdownDescription: description,
		ElementType:         types.StringType,
		Optional:            true,
		Computed:            true,
		Default:             setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})),
		Validators: []validator.Set{
			setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1), common.TrimmedValidator()),
		},
	}
}

func (r *projectResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = common.IDIdentitySchema("Numeric project ID.")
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

	if addForwarding(&settings, plan, newProjectForwarding) {
		needsSettings = true
	}

	created, err := r.client.CreateProject(ctx, createRequest(plan))
	if err != nil {
		resp.Diagnostics.AddError("Unable to create "+errorSummary, describe(err))
		return
	}

	project, err := r.followUp(ctx, created.Id, settings, needsSettings)
	if client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to reach the new "+errorSummary, outOfReach(created))
		return
	}

	if err != nil {
		r.rollbackCreate(ctx, created.Id, &resp.Diagnostics)
		resp.Diagnostics.AddError("Unable to set up the new "+errorSummary, describe(err))

		return
	}

	resp.Diagnostics.Append(plan.readFrom(ctx, project)...)
	plan.readForwarding(project)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, identity(plan.ID))...)
}

// followUp makes the first request to a project just created: the PATCH
// with the settings the POST cannot carry, or else a GET. Either one shows
// whether the token can reach the project at all (see outOfReach).
func (r *projectResource) followUp(ctx context.Context, id int32, settings rustrakapi.UpdateProject, needsSettings bool) (*rustrakapi.ProjectResponse, error) {
	if needsSettings {
		return r.client.UpdateProject(ctx, id, settings)
	}

	return r.client.GetProject(ctx, id)
}

// outOfReach explains a 404 right after the provider's token created a
// project. Rustrak lets a token limited to chosen projects create one, but
// does not add the new project to the token's list, so the token can
// neither manage nor delete it, and a rollback would only get another 404.
func outOfReach(project *rustrakapi.ProjectResponse) string {
	return fmt.Sprintf("Rustrak created project %d (%q), but the provider's token cannot reach it. A token limited "+
		"to chosen projects may create a project, and Rustrak does not add the new one to the token's list, so the "+
		"provider can neither manage nor delete it. The project stays in Rustrak and is not saved in state: delete it "+
		"with another token or in Rustrak's dashboard, and create projects with a token that is not limited to "+
		"projects.", project.Id, project.Name)
}

// rollbackCreate deletes a project whose follow-up request failed, so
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

	id, ok := common.StateID(state.ID, &resp.Diagnostics)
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
	state.readForwarding(project)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, identity(state.ID))...)
}

func (r *projectResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var plan resourceModel
	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
		return
	}

	var state resourceModel
	if !common.Append(&resp.Diagnostics, req.State.Get(ctx, &state)) {
		return
	}

	id, ok := common.StateID(plan.ID, &resp.Diagnostics)
	if !ok {
		return
	}

	body, diags := updateRequest(ctx, plan, state)
	if !common.Append(&resp.Diagnostics, diags) {
		return
	}

	project, err := r.client.UpdateProject(ctx, id, body)
	if err != nil {
		resp.Diagnostics.AddError("Unable to update "+errorSummary, describe(err))
		return
	}

	resp.Diagnostics.Append(plan.readFrom(ctx, project)...)
	plan.readForwarding(project)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, identity(plan.ID))...)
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

	id, ok := common.StateID(state.ID, &resp.Diagnostics)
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
	common.ImportByID(ctx, "a project", req, resp)
}

// identity returns the resource identity of the project with id.
func identity(id types.Int64) common.IDIdentity {
	return common.IDIdentity{ID: id}
}

// describe turns an API error into a diagnostic detail, with a hint for the
// errors users can fix themselves.
func describe(err error) string {
	switch {
	case client.ConflictOn(err, "name"):
		return err.Error() + "\n\nProject names are unique. Another project already uses this `name`."
	case client.ConflictOn(err, "slug"):
		return err.Error() + "\n\nAnother project already uses this slug. Choose a different `slug`."
	case client.IsConflict(err):
		return err.Error() + "\n\nProject names and slugs are unique. Another project already uses this `name` or `slug`."
	}

	return err.Error()
}
