// SPDX-License-Identifier: MPL-2.0

package apitoken

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

var (
	_ resource.Resource                = (*tokenResource)(nil)
	_ resource.ResourceWithConfigure   = (*tokenResource)(nil)
	_ resource.ResourceWithImportState = (*tokenResource)(nil)
	_ resource.ResourceWithIdentity    = (*tokenResource)(nil)
)

// errorSummary names the object in diagnostic summaries.
const errorSummary = "Rustrak API token"

// NewResource returns the rustrak_api_token resource.
func NewResource() resource.Resource {
	return &tokenResource{}
}

type tokenResource struct {
	client *client.Client
}

func (r *tokenResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_api_token"
}

func (r *tokenResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An API token, created by the token the provider uses. It never holds more than that " +
			"token: permissions, projects and expiry it leaves out are taken from it, and revoking or rotating " +
			"that token revokes this one too (the next apply then creates a new one with a new value). " +
			"Rustrak cannot change a token, so any change replaces it. The token's value is stored in the state " +
			"as a sensitive value. Needs `api-tokens:create`, `api-tokens:read` and `api-tokens:delete`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "Numeric token ID.",
				Computed:            true,
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Description shown in the dashboard.",
				Optional:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"permissions": schema.SetNestedAttribute{
				MarkdownDescription: "What the token may do. Left out, it gets the permissions of the token the " +
					"provider uses; `[]` gives none. Removing the attribute later keeps the token as it is.",
				Optional:     true,
				Computed:     true,
				NestedObject: common.PermissionNestedObject(),
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.UseStateForUnknown(),
					setplanmodifier.RequiresReplace(),
				},
			},
			"project_ids": schema.SetAttribute{
				MarkdownDescription: "Projects the token may reach. Left out, it gets the projects of the token the " +
					"provider uses; `[]` gives none. Removing the attribute later keeps the token as it is.",
				ElementType: types.Int64Type,
				Optional:    true,
				Computed:    true,
				Validators:  []validator.Set{setvalidator.ValueInt64sAre(common.IDValidator())},
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.UseStateForUnknown(),
					setplanmodifier.RequiresReplace(),
				},
			},
			"expires_at": schema.StringAttribute{
				MarkdownDescription: "When the token stops working, as an RFC 3339 timestamp in the future. Left " +
					"out, it never expires, unless the token the provider uses does: then it expires with it. An " +
					"expired token stays in the state; to rotate one on a schedule, derive this from a `time_rotating` " +
					"resource (see the getting-started guide).",
				CustomType: timetypes.RFC3339Type{},
				Optional:   true,
				Computed:   true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"token": schema.StringAttribute{
				MarkdownDescription: "The token's value. Rustrak shows it only when the token is created, so an " +
					"imported token has none.",
				Computed:      true,
				Sensitive:     true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"token_prefix": schema.StringAttribute{
				MarkdownDescription: "The start of the token's value, as the dashboard shows it.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"user_id": schema.Int64Attribute{
				MarkdownDescription: "The user the token belongs to: the owner of the token the provider uses. " +
					"`null` when that is the instance's bootstrap token, which belongs to nobody.",
				Computed:      true,
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"parent_token_id": schema.Int64Attribute{
				MarkdownDescription: "ID of the token that created this one, the token the provider used then. " +
					"Revoking it revokes this one.",
				Computed:      true,
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *tokenResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = common.IDIdentitySchema("Numeric token ID.")
}

func (r *tokenResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = common.ClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

// Create creates the token, then reads it back for what only a read returns
// (prefix, owner, parent). If the read fails, the token is revoked again so
// no token exists that the state does not know about.
func (r *tokenResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !common.RequireClient(r.client, &resp.Diagnostics) {
		return
	}

	var plan model
	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
		return
	}

	body, diags := request(ctx, plan)
	if !common.Append(&resp.Diagnostics, diags) {
		return
	}

	created, err := r.client.CreateToken(ctx, body)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create "+errorSummary, describe(err))
		return
	}

	token, err := r.client.GetToken(ctx, created.Id)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read the new "+errorSummary, r.rollback(ctx, created.Id, err))
		return
	}

	plan.Token = types.StringValue(created.Token)
	if !common.Append(&resp.Diagnostics, plan.readFrom(ctx, token)) {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, common.IDIdentity{ID: plan.ID})...)
}

// rollback revokes a token Create could not finish and describes what
// happened.
func (r *tokenResource) rollback(ctx context.Context, id int32, cause error) string {
	detail := describe(cause)

	if err := r.client.DeleteToken(ctx, id); err != nil {
		return fmt.Sprintf("%s\n\nThe token was created with ID %d and could not be revoked again (%s); "+
			"revoke it in the dashboard.", detail, id, err)
	}

	return detail + "\n\nThe token was revoked again."
}

func (r *tokenResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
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

	// Revoked, for example with the token that created it: the next apply
	// creates a new one.
	token, err := r.client.GetToken(ctx, id)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}

	if err != nil {
		resp.Diagnostics.AddError("Unable to read "+errorSummary, describe(err))
		return
	}

	if !common.Append(&resp.Diagnostics, state.readFrom(ctx, token)) {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	resp.Diagnostics.Append(common.SetIdentity(ctx, resp.Identity, common.IDIdentity{ID: state.ID})...)
}

// Update has nothing to send: every attribute a configuration sets replaces
// the token. It only stores the plan.
func (r *tokenResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan model
	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *tokenResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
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

	if err := r.client.DeleteToken(ctx, id); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to revoke "+errorSummary, describe(err))
	}
}

// ImportState accepts the numeric token ID, either as the import ID or
// through the resource identity. The token's value cannot be imported.
func (r *tokenResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	common.ImportByID(ctx, "an API token", req, resp)
}

// describe turns an API error into a diagnostic detail, with a hint for the
// errors users can fix themselves.
func describe(err error) string {
	if client.IsForbidden(err) {
		return err.Error() + "\n\nThe token the provider uses needs api-tokens:create, api-tokens:read and " +
			"api-tokens:delete, and can only give a token permissions and projects it holds itself."
	}

	return err.Error()
}
