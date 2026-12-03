// SPDX-License-Identifier: MPL-2.0

// Package invitation implements the rustrak_invitation resource.
package invitation

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

var (
	_ resource.Resource                = (*invitationResource)(nil)
	_ resource.ResourceWithConfigure   = (*invitationResource)(nil)
	_ resource.ResourceWithImportState = (*invitationResource)(nil)
)

// errorSummary names the object in diagnostic summaries.
const errorSummary = "Rustrak invitation"

// emailAddress is a loose check; Rustrak validates the address itself.
var emailAddress = regexp.MustCompile(`^[^@\s]+@[^@\s]+$`)

// lowerCase matches text without ASCII capitals. Rustrak lower-cases the
// ASCII letters of an address before storing it (User::normalize_email), so
// any other spelling would come back different from the configuration.
var lowerCase = regexp.MustCompile(`^[^A-Z]*$`)

// statusRevoked is the status of an invitation revoked before it was accepted.
const statusRevoked = "revoked"

type model struct {
	ID        types.String `tfsdk:"id"`
	Email     types.String `tfsdk:"email"`
	Role      types.String `tfsdk:"role"`
	RoleID    types.Int64  `tfsdk:"role_id"`
	ProjectID types.Int64  `tfsdk:"project_id"`
	SendEmail types.Bool   `tfsdk:"send_email"`
	Status    types.String `tfsdk:"status"`
	ExpiresAt types.String `tfsdk:"expires_at"`
	Token     types.String `tfsdk:"token"`
}

// NewResource returns the rustrak_invitation resource.
func NewResource() resource.Resource {
	return &invitationResource{}
}

type invitationResource struct {
	client *client.Client
}

func (r *invitationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_invitation"
}

func (r *invitationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}

	resp.Schema = schema.Schema{
		MarkdownDescription: "Invites someone to the instance, the only way to add a person to Rustrak. " +
			"An invitation is valid for 48 hours. Once accepted it stays in state for good, so the person is never " +
			"invited again; an expired one stays too, and `tofu apply -replace` sends a new one. An invitation " +
			"revoked in the dashboard is sent again. Destroying the resource revokes a pending invitation and " +
			"leaves an accepted person's account alone.\n\n" +
			"Inviting needs a token that belongs to a user (created in the dashboard); the instance's bootstrap " +
			"token belongs to nobody and is refused.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Invitation ID.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"email": schema.StringAttribute{
				MarkdownDescription: "Address of the person to invite, in lower case as Rustrak stores it. It must " +
					"not belong to a user yet.",
				Required:      true,
				PlanModifiers: replace,
				Validators: []validator.String{
					stringvalidator.RegexMatches(emailAddress, "must be an email address"),
					stringvalidator.RegexMatches(lowerCase, "must be in lower case, as Rustrak stores addresses"),
				},
			},
			"role": schema.StringAttribute{
				MarkdownDescription: "Instance role: `member` (the default) holds what roles give; `admin` holds everything.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(string(rustrakapi.UserRoleMember)),
				PlanModifiers:       replace,
				Validators:          []validator.String{stringvalidator.OneOf("member", "admin")},
			},
			"role_id": schema.Int64Attribute{
				MarkdownDescription: "ID of a role to give on acceptance: on `project_id`, or on every project when " +
					"that is not set.",
				Optional:      true,
				Validators:    []validator.Int64{common.IDValidator()},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"project_id": schema.Int64Attribute{
				MarkdownDescription: "ID of the project `role_id` is given on.",
				Optional:            true,
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
				Validators: []validator.Int64{
					common.IDValidator(),
					int64validator.AlsoRequires(path.MatchRoot("role_id")),
				},
			},
			"send_email": schema.BoolAttribute{
				MarkdownDescription: "Email the invitation link when the invitation is created (defaults to `true`; " +
					"needs SMTP on the instance). Otherwise share `token` yourself. Changing it later has no effect.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "`pending` or `accepted`. A pending invitation past `expires_at` can no longer be accepted.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"expires_at": schema.StringAttribute{
				MarkdownDescription: "When a pending invitation stops working, in RFC 3339.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"token": schema.StringAttribute{
				MarkdownDescription: "Token of the invitation link, `<dashboard>/invite/<token>`. It lets anyone " +
					"holding it create the account, so it is sensitive.",
				Computed:      true,
				Sensitive:     true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *invitationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = common.ClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (r *invitationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var plan model
	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
		return
	}

	invitation, err := r.client.CreateInvitation(ctx, createRequest(plan))
	if err != nil {
		resp.Diagnostics.AddError("Unable to create "+errorSummary, describe(err))
		return
	}

	plan.readFrom(invitation)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *invitationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var state model
	if !common.Append(&resp.Diagnostics, req.State.Get(ctx, &state)) {
		return
	}

	invitation, err := r.client.GetInvitation(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}

	if err != nil {
		resp.Diagnostics.AddError("Unable to read "+errorSummary, err.Error())
		return
	}

	// Revoked elsewhere: the configuration still wants the person invited.
	if invitation.Status == statusRevoked {
		resp.State.RemoveResource(ctx)
		return
	}

	state.readFrom(invitation)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update only stores the new send_email: every other attribute replaces the
// invitation, and send_email matters only when it is created.
func (r *invitationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan model
	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete revokes a pending invitation. An accepted or already revoked one
// is gone from Rustrak's point of view; the account it created stays.
func (r *invitationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var state model
	if !common.Append(&resp.Diagnostics, req.State.Get(ctx, &state)) {
		return
	}

	err := r.client.RevokeInvitation(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to revoke "+errorSummary, describe(err))
	}
}

// ImportState accepts the invitation ID.
func (r *invitationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func createRequest(plan model) rustrakapi.CreateInvitation {
	sendEmail := plan.SendEmail.ValueBool()

	return rustrakapi.CreateInvitation{
		Email:     plan.Email.ValueString(),
		Role:      rustrakapi.UserRole(plan.Role.ValueString()),
		RoleId:    nullableID(plan.RoleID),
		ProjectId: nullableID(plan.ProjectID),
		SendEmail: &sendEmail,
	}
}

// readFrom copies an invitation returned by the API into m. The token is
// kept when a response leaves it out, as Rustrak does for callers that may
// not hold it.
func (m *model) readFrom(invitation *rustrakapi.InvitationResponse) {
	m.ID = types.StringValue(invitation.Id)
	m.Email = types.StringValue(invitation.Email)
	m.Role = types.StringValue(string(invitation.Role))
	m.RoleID = int64FromNullable(invitation.RoleId)
	m.ProjectID = int64FromNullable(invitation.ProjectId)
	m.Status = types.StringValue(invitation.Status)
	m.ExpiresAt = types.StringValue(invitation.ExpiresAt.UTC().Format(time.RFC3339))

	if token, err := invitation.Token.Get(); err == nil && token != "" {
		m.Token = types.StringValue(token)
	}

	if m.Token.IsUnknown() {
		m.Token = types.StringNull()
	}
}

// describe turns an API error into a diagnostic detail, with a hint for the
// errors users can fix themselves.
func describe(err error) string {
	message := err.Error()

	switch {
	case client.IsConflict(err):
		return message + "\n\nThe address already belongs to a user or has a pending invitation."

	case strings.Contains(message, "requires a user account"):
		return message + "\n\nInviting needs a token that belongs to a user; create one in the dashboard. " +
			"The instance's bootstrap token belongs to nobody."
	}

	return message
}

func nullableID(value types.Int64) nullable.Nullable[int32] {
	if value.IsNull() || value.IsUnknown() {
		return nullable.Nullable[int32]{}
	}

	return nullable.NewNullableWithValue(int32(value.ValueInt64()))
}

func int64FromNullable(value nullable.Nullable[int32]) types.Int64 {
	id, err := value.Get()
	if err != nil {
		return types.Int64Null()
	}

	return types.Int64Value(int64(id))
}
