// SPDX-License-Identifier: MPL-2.0

// Package projectmember implements the rustrak_project_member resource.
package projectmember

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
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
	_ resource.Resource                = (*memberResource)(nil)
	_ resource.ResourceWithConfigure   = (*memberResource)(nil)
	_ resource.ResourceWithImportState = (*memberResource)(nil)
	_ resource.ResourceWithIdentity    = (*memberResource)(nil)
)

// errorSummary names the object in diagnostic summaries.
const errorSummary = "Rustrak project member"

// model is the state of a rustrak_project_member resource. It holds only the
// roles given on this project; roles held on every project are not part of
// it.
type model struct {
	ProjectID types.Int64  `tfsdk:"project_id"`
	UserID    types.Int64  `tfsdk:"user_id"`
	RoleIDs   types.Set    `tfsdk:"role_ids"`
	Email     types.String `tfsdk:"email"`
}

type identityModel struct {
	ProjectID types.Int64 `tfsdk:"project_id"`
	UserID    types.Int64 `tfsdk:"user_id"`
}

// NewResource returns the rustrak_project_member resource.
func NewResource() resource.Resource {
	return &memberResource{}
}

type memberResource struct {
	client *client.Client
}

func (r *memberResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project_member"
}

func (r *memberResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The roles one person holds on one project. The resource owns all of that person's " +
			"roles on the project: roles held on every project and personal permissions are left alone, even " +
			"when the same role is held on every project too. Create the accounts of people who sign in through " +
			"single sign-on with the `rustrak_team_member` resource, or look up existing users with the data source " +
			"of that name. The token needs `users:read`, " +
			"`project-members:update` on the project and every permission of the roles it gives or takes away.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.Int64Attribute{
				MarkdownDescription: "ID of the project. Changing it replaces the membership.",
				Required:            true,
				Validators:          []validator.Int64{common.IDValidator()},
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"user_id": schema.Int64Attribute{
				MarkdownDescription: "ID of the user. Changing it replaces the membership.",
				Required:            true,
				Validators:          []validator.Int64{common.IDValidator()},
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"role_ids": schema.SetAttribute{
				MarkdownDescription: "IDs of the roles the user holds on the project; at least one. Destroy the " +
					"resource to take them all away.",
				ElementType: types.Int64Type,
				Required:    true,
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueInt64sAre(common.IDValidator()),
				},
			},
			"email": schema.StringAttribute{
				MarkdownDescription: "Email address of the user.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *memberResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = identityschema.Schema{
		Attributes: map[string]identityschema.Attribute{
			"project_id": identityschema.Int64Attribute{Description: "ID of the project.", RequiredForImport: true},
			"user_id":    identityschema.Int64Attribute{Description: "ID of the user.", RequiredForImport: true},
		},
	}
}

func (r *memberResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = common.ClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (r *memberResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan model
	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
		return
	}

	r.set(ctx, plan, &resp.State, resp.Identity, &resp.Diagnostics)
}

func (r *memberResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var state model
	if !common.Append(&resp.Diagnostics, req.State.Get(ctx, &state)) {
		return
	}

	projectID, userID, ok := ids(state, &resp.Diagnostics)
	if !ok {
		return
	}

	user, err := r.client.GetTeamMember(ctx, userID)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}

	if err != nil {
		resp.Diagnostics.AddError("Unable to read "+errorSummary, err.Error())
		return
	}

	access, err := r.client.GetUserAccess(ctx, userID)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read "+errorSummary, err.Error())
		return
	}

	// The roles were all taken away elsewhere, or the project was deleted.
	if !state.readFrom(user, access, projectID) {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, identityOf(state))...)
}

func (r *memberResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan model
	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
		return
	}

	r.set(ctx, plan, &resp.State, resp.Identity, &resp.Diagnostics)
}

func (r *memberResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var state model
	if !common.Append(&resp.Diagnostics, req.State.Get(ctx, &state)) {
		return
	}

	projectID, userID, ok := ids(state, &resp.Diagnostics)
	if !ok {
		return
	}

	err := r.client.RemoveProjectMember(ctx, projectID, userID)
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete "+errorSummary, err.Error())
	}
}

// ImportState accepts "<project_id>/<user_id>" as the import ID, or the
// resource identity.
func (r *memberResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	identity, diags := importedIdentity(ctx, req)
	if !common.Append(&resp.Diagnostics, diags) {
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), identity.ProjectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("user_id"), identity.UserID)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, identity)...)
}

// set gives the user exactly the planned roles on the project. The user is
// looked up first: that needs users:read, as reading the roles back does,
// so a token without it fails before anything is written.
func (r *memberResource) set(ctx context.Context, plan model, state *tfsdk.State, identity *tfsdk.ResourceIdentity, diags *diag.Diagnostics) {
	if !common.RequireClient(r.client, diags) {
		return
	}

	projectID, userID, ok := ids(plan, diags)
	if !ok {
		return
	}

	var roleIDs []int32
	if !common.Append(diags, plan.RoleIDs.ElementsAs(ctx, &roleIDs, false)) {
		return
	}

	user, err := r.client.GetTeamMember(ctx, userID)
	if err != nil {
		diags.AddError("Unable to look up the user of the "+errorSummary, err.Error())
		return
	}

	if err := r.client.SetProjectMember(ctx, projectID, userID, roleIDs); err != nil {
		diags.AddError("Unable to set the roles of the "+errorSummary, err.Error())
		return
	}

	access, err := r.client.GetUserAccess(ctx, userID)
	if err != nil {
		diags.AddError("Unable to read the roles of the "+errorSummary, err.Error())
		return
	}

	plan.readFrom(user, access, projectID)
	diags.Append(state.Set(ctx, plan)...)
	diags.Append(common.SetIdentity(ctx, identity, identityOf(plan))...)
}

// readFrom copies the roles the user holds on this project into m and
// reports whether there are any. The project's members list cannot be used
// for this: it shows a role held both here and on every project only as
// inherited, and leaves out roles without a permission on a project.
func (m *model) readFrom(user *rustrakapi.TeamMemberResponse, access *rustrakapi.UserAccess, projectID int32) bool {
	var roleIDs []attr.Value

	for _, assignment := range access.Assignments {
		if heldOn(assignment, projectID) {
			roleIDs = append(roleIDs, types.Int64Value(int64(assignment.RoleId)))
		}
	}

	m.Email = types.StringValue(user.Email)
	m.RoleIDs = types.SetValueMust(types.Int64Type, roleIDs)

	return len(roleIDs) > 0
}

// heldOn reports whether assignment gives a role on this one project.
// Assignments on every project and those of the user's personal role belong
// to other resources.
func heldOn(assignment rustrakapi.RoleAssignment, projectID int32) bool {
	if assignment.IsPersonal {
		return false
	}

	assigned, err := assignment.ProjectId.Get()

	return err == nil && assigned == projectID
}

func importedIdentity(ctx context.Context, req resource.ImportStateRequest) (identityModel, diag.Diagnostics) {
	var (
		identity identityModel
		diags    diag.Diagnostics
	)

	if req.ID == "" {
		if req.Identity == nil {
			diags.AddError("Missing import ID", `Import a project member as "<project_id>/<user_id>".`)
			return identity, diags
		}

		diags.Append(req.Identity.Get(ctx, &identity)...)

		return identity, diags
	}

	projectPart, userPart, found := strings.Cut(req.ID, "/")
	projectID, projectErr := common.ParseID32(projectPart)
	userID, userErr := common.ParseID32(userPart)

	if !found || projectErr != nil || userErr != nil {
		diags.AddError("Invalid import ID", fmt.Sprintf(`Import a project member as "<project_id>/<user_id>", got %q.`, req.ID))
		return identity, diags
	}

	identity.ProjectID = types.Int64Value(int64(projectID))
	identity.UserID = types.Int64Value(int64(userID))

	return identity, diags
}

func identityOf(m model) identityModel {
	return identityModel{ProjectID: m.ProjectID, UserID: m.UserID}
}

// ids returns the project and user IDs from plan or state.
func ids(m model, diags *diag.Diagnostics) (int32, int32, bool) {
	projectID, projectErr := common.ID32(m.ProjectID)
	userID, userErr := common.ID32(m.UserID)

	if projectErr != nil || userErr != nil {
		diags.AddError("Invalid "+errorSummary+" IDs", fmt.Sprintf("project_id %s, user_id %s", m.ProjectID, m.UserID))
		return 0, 0, false
	}

	return projectID, userID, true
}
