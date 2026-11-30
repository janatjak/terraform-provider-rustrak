// SPDX-License-Identifier: MPL-2.0

package role

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

var (
	_ resource.Resource                = (*roleResource)(nil)
	_ resource.ResourceWithConfigure   = (*roleResource)(nil)
	_ resource.ResourceWithImportState = (*roleResource)(nil)
	_ resource.ResourceWithIdentity    = (*roleResource)(nil)
)

// maxNameLength is the longest role name Rustrak accepts.
const maxNameLength = 100

// errorSummary names the object in diagnostic summaries.
const errorSummary = "Rustrak role"

// NewResource returns the rustrak_role resource.
func NewResource() resource.Resource {
	return &roleResource{}
}

type roleResource struct {
	client *client.Client
}

func (r *roleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_role"
}

func (r *roleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A role: a named set of permissions that people hold on one project or on all of them " +
			"(see `rustrak_project_member`). The token must hold every permission it gives or takes away. " +
			"Plugin permissions are not managed here and stay as they are. A role can only be deleted once " +
			"nobody holds it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "Numeric role ID.",
				Computed:            true,
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Unique name, up to 100 characters.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthBetween(1, maxNameLength)},
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Description shown in the dashboard. Defaults to empty.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
			},
			"permissions": schema.SetNestedAttribute{
				MarkdownDescription: "The permissions the role gives.",
				Required:            true,
				NestedObject:        permissionObject(),
			},
		},
	}
}

func permissionObject() schema.NestedAttributeObject {
	return schema.NestedAttributeObject{
		Validators: []validator.Object{common.PermissionValidator()},
		Attributes: map[string]schema.Attribute{
			"resource": schema.StringAttribute{
				MarkdownDescription: "What the permission is for, such as `issues`, `alert-rules` or `project-members`.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.OneOf(common.PermissionResources...)},
			},
			"action": schema.StringAttribute{
				MarkdownDescription: "`read`, `create`, `update` or `delete`, as far as the resource supports it. " +
					"Seeing a project needs no permission, so `project` supports only `update` and `delete`.",
				Required:   true,
				Validators: []validator.String{stringvalidator.OneOf(common.PermissionActions...)},
			},
		},
	}
}

func (r *roleResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = common.IDIdentitySchema("Numeric role ID.")
}

func (r *roleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = common.ClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (r *roleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var plan model
	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
		return
	}

	role, err := r.client.CreateRole(ctx, request(plan))
	if err != nil {
		resp.Diagnostics.AddError("Unable to create "+errorSummary, describe(err))
		return
	}

	plan.readFrom(role)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, common.IDIdentity{ID: plan.ID})...)
}

func (r *roleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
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

	role, err := r.client.GetRole(ctx, id)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}

	if err != nil {
		resp.Diagnostics.AddError("Unable to read "+errorSummary, err.Error())
		return
	}

	state.readFrom(role)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, common.IDIdentity{ID: state.ID})...)
}

func (r *roleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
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

	role, err := r.client.UpdateRole(ctx, id, request(plan))
	if err != nil {
		resp.Diagnostics.AddError("Unable to update "+errorSummary, describe(err))
		return
	}

	plan.readFrom(role)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, common.IDIdentity{ID: plan.ID})...)
}

func (r *roleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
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

	if err := r.client.DeleteRole(ctx, id); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete "+errorSummary, describe(err))
	}
}

// ImportState accepts the numeric role ID, either as the import ID or
// through the resource identity.
func (r *roleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	common.ImportByID(ctx, "a role", req, resp)
}

// describe turns an API error into a diagnostic detail, with a hint for the
// errors users can fix themselves.
func describe(err error) string {
	if client.IsConflict(err) {
		return err.Error() + "\n\nRole names are unique, and a role can only be deleted once nobody holds it."
	}

	return err.Error()
}
