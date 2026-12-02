// SPDX-License-Identifier: MPL-2.0

package common

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// PermissionNestedObject is the schema of one permission a role or an API
// token gives.
func PermissionNestedObject() schema.NestedAttributeObject {
	return schema.NestedAttributeObject{
		Validators: []validator.Object{PermissionValidator()},
		Attributes: map[string]schema.Attribute{
			"resource": schema.StringAttribute{
				MarkdownDescription: "What the permission is for, such as `issues`, `alert-rules` or `project-members`.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.OneOf(PermissionResources...)},
			},
			"action": schema.StringAttribute{
				MarkdownDescription: "`read`, `create`, `update` or `delete`, as far as the resource supports it. " +
					"Seeing a project needs no permission, so `project` supports only `update` and `delete`.",
				Required:   true,
				Validators: []validator.String{stringvalidator.OneOf(PermissionActions...)},
			},
		},
	}
}
