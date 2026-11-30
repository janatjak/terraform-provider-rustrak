// SPDX-License-Identifier: MPL-2.0

package common

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

// PermissionResources are the resources a Rustrak permission can name.
var PermissionResources = []string{
	"projects", "users", "invitations", "roles", "api-tokens", "integrations", "github-app", "storage", "mcp",
	"telemetry", "issues", "performance", "logs", "sessions", "releases", "source-maps", "alert-rules", "monitors",
	"project", "client-keys", "project-members", "project-github",
}

// PermissionActions are the actions a Rustrak permission can grant.
var PermissionActions = []string{"read", "create", "update", "delete"}

// PermissionModel is one (resource, action) grant.
type PermissionModel struct {
	Resource types.String `tfsdk:"resource"`
	Action   types.String `tfsdk:"action"`
}

// PermissionObjectType is the type of one PermissionModel.
func PermissionObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"resource": types.StringType,
		"action":   types.StringType,
	}}
}

// PermissionsToAPI converts grants from state into the API's form.
func PermissionsToAPI(permissions []PermissionModel) []rustrakapi.Permission {
	result := make([]rustrakapi.Permission, 0, len(permissions))
	for _, permission := range permissions {
		result = append(result, rustrakapi.Permission{
			Resource: rustrakapi.Resource(permission.Resource.ValueString()),
			Action:   rustrakapi.Action(permission.Action.ValueString()),
		})
	}

	return result
}

// PermissionsFromAPI converts grants returned by the API.
func PermissionsFromAPI(permissions []rustrakapi.Permission) []PermissionModel {
	result := make([]PermissionModel, 0, len(permissions))
	for _, permission := range permissions {
		result = append(result, PermissionModel{
			Resource: types.StringValue(string(permission.Resource)),
			Action:   types.StringValue(string(permission.Action)),
		})
	}

	return result
}
