// SPDX-License-Identifier: MPL-2.0

package teammember

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

var (
	_ resource.Resource                = (*memberResource)(nil)
	_ resource.ResourceWithConfigure   = (*memberResource)(nil)
	_ resource.ResourceWithImportState = (*memberResource)(nil)
	_ resource.ResourceWithIdentity    = (*memberResource)(nil)
)

// errorSummary names the object in diagnostic summaries.
const errorSummary = "Rustrak user"

// emailAddress is a loose check; Rustrak validates the address itself.
var emailAddress = regexp.MustCompile(`^[^@\s]+@[^@\s]+$`)

// lowerCase matches text without ASCII capitals. Rustrak lower-cases the
// ASCII letters of an address before storing it (User::normalize_email), so
// any other spelling would come back different from the configuration.
var lowerCase = regexp.MustCompile(`^[^A-Z]*$`)

// NewResource returns the rustrak_team_member resource.
func NewResource() resource.Resource {
	return &memberResource{}
}

type memberResource struct {
	client *client.Client
}

func (r *memberResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team_member"
}

func (r *memberResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	known := []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}

	resp.Schema = schema.Schema{
		MarkdownDescription: "The account of someone who signs in through single sign-on, created before their " +
			"first sign-in, so `rustrak_project_member` can give them roles right away. Their first SSO sign-in " +
			"with this verified email links the account to their identity, whatever `OIDC_LINK_EXISTING_ACCOUNTS` " +
			"says. The account has no password, so SSO is its only way in. Rustrak creates such accounts only " +
			"when SSO is configured.\n\n" +
			"Destroying the resource deletes the account, and with it the API tokens the person created. " +
			"The token needs `users:create`, `users:read`, `users:update` to change the role and `users:delete` " +
			"to destroy. An account that already exists, for example one created at a first sign-in, is " +
			"imported instead (by its ID or email).",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "Numeric user ID.",
				Computed:            true,
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"email": schema.StringAttribute{
				MarkdownDescription: "Email address the identity provider signs them in with, in lower case as " +
					"Rustrak stores it. Changing it creates a new account.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(emailAddress, "must be an email address"),
					stringvalidator.RegexMatches(lowerCase, "must be in lower case, as Rustrak stores addresses"),
				},
			},
			"role": schema.StringAttribute{
				MarkdownDescription: "Instance role: `member` (the default) holds what roles give; `admin` holds " +
					"everything and needs a token with every permission on the whole instance. An imported account " +
					"gets this role too, so leaving it out demotes an imported owner. With `OIDC_ADMIN_GROUPS` " +
					"set, Rustrak sets the role from the person's groups at every sign-in, so leave it to the " +
					"groups or to this attribute, not both.",
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString(string(rustrakapi.UserRoleMember)),
				Validators: []validator.String{
					stringvalidator.OneOf(string(rustrakapi.UserRoleMember), string(rustrakapi.UserRoleAdmin)),
				},
			},
			"active": schema.BoolAttribute{
				MarkdownDescription: "Whether the user can sign in.",
				Computed:            true,
				PlanModifiers:       known,
			},
			"primary": schema.BoolAttribute{
				MarkdownDescription: "Whether the user is the instance's first owner, which cannot be deleted.",
				Computed:            true,
				PlanModifiers:       known,
			},
			"two_factor_enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the user signs in with a code from an authenticator app.",
				Computed:            true,
				PlanModifiers:       known,
			},
		},
	}
}

func (r *memberResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = common.IDIdentitySchema("Numeric user ID.")
}

func (r *memberResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = common.ClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (r *memberResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var plan model
	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
		return
	}

	created, err := r.client.CreateTeamMember(ctx, createRequest(plan))
	if err != nil {
		resp.Diagnostics.AddError("Unable to create "+errorSummary, describeCreate(err))
		return
	}

	member := stateFrom(created)
	resp.Diagnostics.Append(resp.State.Set(ctx, member)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, common.IDIdentity{ID: member.ID})...)
}

func (r *memberResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var state model
	if !common.Append(&resp.Diagnostics, req.State.Get(ctx, &state)) {
		return
	}

	id, ok := common.StateID(state.ID, &resp.Diagnostics)
	if !ok {
		return
	}

	found, err := r.client.GetTeamMember(ctx, id)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}

	if err != nil {
		resp.Diagnostics.AddError("Unable to read "+errorSummary, err.Error())
		return
	}

	member := stateFrom(found)
	resp.Diagnostics.Append(resp.State.Set(ctx, member)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, common.IDIdentity{ID: member.ID})...)
}

// Update changes the role, the only attribute that is not replaced.
func (r *memberResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var plan model
	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
		return
	}

	id, ok := common.StateID(plan.ID, &resp.Diagnostics)
	if !ok {
		return
	}

	err := r.client.UpdateTeamMemberRole(ctx, id, rustrakapi.UserRole(plan.Role.ValueString()))
	if err != nil {
		resp.Diagnostics.AddError("Unable to update "+errorSummary, err.Error())
		return
	}

	updated, err := r.client.GetTeamMember(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read "+errorSummary+" after updating it", err.Error())
		return
	}

	member := stateFrom(updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, member)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, common.IDIdentity{ID: member.ID})...)
}

func (r *memberResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var state model
	if !common.Append(&resp.Diagnostics, req.State.Get(ctx, &state)) {
		return
	}

	id, ok := common.StateID(state.ID, &resp.Diagnostics)
	if !ok {
		return
	}

	if err := r.client.DeleteTeamMember(ctx, id); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete "+errorSummary, err.Error())
	}
}

// ImportState accepts the numeric user ID, as the import ID or through the
// resource identity, or the user's email address.
func (r *memberResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !strings.Contains(req.ID, "@") {
		common.ImportByID(ctx, "a user", req, resp)
		return
	}

	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	found, err := r.client.FindTeamMemberByEmail(ctx, req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Unable to import "+errorSummary, err.Error())
		return
	}

	id := types.Int64Value(int64(found.Id))
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, common.IDIdentity{ID: id})...)
}

// stateFrom copies a user returned by the API into the resource's state.
// The email is kept in lower case: an account created before Rustrak
// normalised addresses may still hold capitals, Rustrak compares addresses
// without regard to case, and the configuration must spell the address in
// lower case, so any other spelling would replace, and delete, the account.
func stateFrom(member *rustrakapi.TeamMemberResponse) model {
	state := modelFrom(member)
	state.Email = types.StringValue(lowerASCII(member.Email))

	return state
}

// lowerASCII lower-cases the ASCII letters of text, as Rustrak's
// User::normalize_email does, and leaves every other character alone.
func lowerASCII(text string) string {
	return strings.Map(func(char rune) rune {
		if 'A' <= char && char <= 'Z' {
			return char + ('a' - 'A')
		}

		return char
	}, text)
}

// createRequest holds what Rustrak needs to create the account.
func createRequest(plan model) rustrakapi.CreateTeamUser {
	return rustrakapi.CreateTeamUser{
		Email: plan.Email.ValueString(),
		Role:  rustrakapi.UserRole(plan.Role.ValueString()),
	}
}

// describeCreate turns an error of the create call into a diagnostic
// detail, with a hint for the errors users can fix themselves.
func describeCreate(err error) string {
	if client.ConflictOn(err, "email") {
		return err.Error() + "\n\nThis address already has an account, for example one created at a first " +
			"sign-in, or a pending invitation. Import the account (the import ID is the user ID or the email " +
			"address), or revoke the invitation in the dashboard."
	}

	if ssoNotConfigured(err) {
		return err.Error() + "\n\nRustrak creates accounts ahead only when single sign-on is configured " +
			"(OIDC_ISSUER_URL and the settings that go with it). Without it, people join through an " +
			"invitation from the dashboard."
	}

	return err.Error()
}

// ssoNotConfigured reports the 400 Rustrak returns when SSO is off: the
// only 400 of the create call that blames no field of the request.
func ssoNotConfigured(err error) bool {
	var apiErr *client.APIError

	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusBadRequest && len(apiErr.Fields) == 0
}
