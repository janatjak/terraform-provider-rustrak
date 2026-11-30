// SPDX-License-Identifier: MPL-2.0

// Package role implements the rustrak_role resource and data source.
package role

import (
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

// model is the state of a rustrak_role resource and data source. Plugin
// permissions are not managed: Rustrak keeps them when an update leaves them
// out, and refuses grants of plugins that are not installed.
type model struct {
	ID          types.Int64              `tfsdk:"id"`
	Name        types.String             `tfsdk:"name"`
	Description types.String             `tfsdk:"description"`
	Permissions []common.PermissionModel `tfsdk:"permissions"`
}

// request holds what Rustrak accepts when creating or updating a role.
func request(plan model) rustrakapi.RoleInput {
	description := plan.Description.ValueString()

	return rustrakapi.RoleInput{
		Name:        plan.Name.ValueString(),
		Description: &description,
		Permissions: common.PermissionsToAPI(plan.Permissions),
	}
}

// readFrom copies a role returned by the API into m.
func (m *model) readFrom(role *rustrakapi.Role) {
	m.ID = types.Int64Value(int64(role.Id))
	m.Name = types.StringValue(role.Name)
	m.Description = types.StringValue(role.Description)
	m.Permissions = common.PermissionsFromAPI(role.Permissions)
}
