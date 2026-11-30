// SPDX-License-Identifier: MPL-2.0

package common

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// PermissionValidator checks that a permission object grants an action its
// resource supports. Rustrak stores any combination but ignores the ones it
// does not support, so `project` with `read` would silently give nothing.
func PermissionValidator() validator.Object {
	return permissionValidator{}
}

type permissionValidator struct{}

func (v permissionValidator) Description(_ context.Context) string {
	return "action must be one the resource supports"
}

func (v permissionValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v permissionValidator) ValidateObject(ctx context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	var permission PermissionModel
	if !Append(&resp.Diagnostics, req.ConfigValue.As(ctx, &permission, basetypes.ObjectAsOptions{})) {
		return
	}

	if permission.Resource.IsUnknown() || permission.Action.IsUnknown() {
		return
	}

	resource, action := permission.Resource.ValueString(), permission.Action.ValueString()

	// An unknown resource is reported by the resource attribute's own validator.
	allowed := AllowedActions(resource)
	if len(allowed) == 0 || PermissionAllowed(resource, action) {
		return
	}

	resp.Diagnostics.AddAttributeError(req.Path, "Unsupported permission", fmt.Sprintf(
		"Rustrak does not support %q on %q; it supports %s.", action, resource, strings.Join(allowed, ", ")))
}
