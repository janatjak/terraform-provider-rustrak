// SPDX-License-Identifier: MPL-2.0

package common

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// IDIdentity is the resource identity of objects identified by a numeric ID
// alone, such as projects and alert channels.
type IDIdentity struct {
	ID types.Int64 `tfsdk:"id"`
}

// IDIdentitySchema returns the identity schema matching IDIdentity.
func IDIdentitySchema(description string) identityschema.Schema {
	return identityschema.Schema{
		Attributes: map[string]identityschema.Attribute{
			"id": identityschema.Int64Attribute{
				Description:       description,
				RequiredForImport: true,
			},
		},
	}
}

// SetIdentity stores identity when the client supports resource identity
// (OpenTofu and Terraform 1.12 and later).
func SetIdentity(ctx context.Context, target *tfsdk.ResourceIdentity, identity any) diag.Diagnostics {
	if target == nil {
		return nil
	}

	return target.Set(ctx, identity)
}

// ImportByID imports an object identified by a numeric ID, given either as
// the import ID (`tofu import <address> 42`) or through its IDIdentity.
func ImportByID(ctx context.Context, object string, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, diags := importedID(ctx, object, req)
	if !Append(&resp.Diagnostics, diags) {
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	resp.Diagnostics.Append(SetIdentity(ctx, resp.Identity, IDIdentity{ID: types.Int64Value(id)})...)
}

func importedID(ctx context.Context, object string, req resource.ImportStateRequest) (int64, diag.Diagnostics) {
	var diags diag.Diagnostics

	if req.ID != "" {
		id, err := ParseID32(req.ID)
		if err != nil {
			diags.AddError("Invalid import ID", "Import "+object+" by its numeric ID: "+err.Error())
		}

		return int64(id), diags
	}

	if req.Identity == nil {
		diags.AddError("Missing import ID", "Import "+object+" by its numeric ID.")
		return 0, diags
	}

	var identity IDIdentity

	diags.Append(req.Identity.Get(ctx, &identity)...)

	return identity.ID.ValueInt64(), diags
}

// StateID converts a numeric ID from plan or state, reporting a diagnostic
// on the id attribute when it is not a valid Rustrak ID.
func StateID(value types.Int64, diags *diag.Diagnostics) (int32, bool) {
	id, err := ID32(value)
	if err != nil {
		diags.AddAttributeError(path.Root("id"), "Invalid ID", err.Error())
		return 0, false
	}

	return id, true
}
