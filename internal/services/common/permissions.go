// SPDX-License-Identifier: MPL-2.0

package common

import (
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

// permissionActions lists, per resource, the actions Rustrak lets a
// permission grant (models/rbac.rs). Seeing a project needs no permission,
// so `project` has no `read`. TestAccPermissionCatalogMatchesRustrak
// compares it with GET /api/access/catalog of the tested Rustrak.
var permissionActions = map[string][]string{
	"projects":        {"create"},
	"users":           {"read", "create", "update", "delete"},
	"invitations":     {"read", "create", "delete"},
	"roles":           {"read", "create", "update", "delete"},
	"api-tokens":      {"read", "create", "delete"},
	"integrations":    {"read", "create", "update", "delete"},
	"gitlab":          {"read", "update"},
	"github-app":      {"read", "update"},
	"storage":         {"read", "update", "delete"},
	"mcp":             {"update"},
	"telemetry":       {"read"},
	"issues":          {"read", "update", "delete"},
	"performance":     {"read"},
	"logs":            {"read"},
	"metrics":         {"read"},
	"sessions":        {"read"},
	"replays":         {"read", "delete"},
	"releases":        {"read", "create", "update", "delete"},
	"source-maps":     {"read", "create"},
	"alert-rules":     {"read", "create", "update", "delete"},
	"monitors":        {"read", "create", "update", "delete"},
	"uptime":          {"read", "create", "update", "delete"},
	"project":         {"update", "delete"},
	"client-keys":     {"read"},
	"project-members": {"read", "update"},
	"project-gitlab":  {"read", "update"},
	"project-github":  {"read", "update"},
}

// PermissionResources are the resources a Rustrak permission can name.
var PermissionResources = func() []string {
	resources := make([]string, 0, len(permissionActions))
	for resource := range permissionActions {
		resources = append(resources, resource)
	}

	slices.Sort(resources)

	return resources
}()

// PermissionActions are the actions a Rustrak permission can grant.
var PermissionActions = []string{"read", "create", "update", "delete"}

// PermissionAllowed reports whether Rustrak lets a permission grant action
// on resource.
func PermissionAllowed(resource, action string) bool {
	return slices.Contains(permissionActions[resource], action)
}

// AllowedActions lists the actions Rustrak lets a permission on resource
// grant.
func AllowedActions(resource string) []string {
	return permissionActions[resource]
}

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
