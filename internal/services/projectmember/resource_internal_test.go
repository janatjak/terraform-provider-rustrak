// SPDX-License-Identifier: MPL-2.0

package projectmember

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

func TestReadFromKeepsOnlyRolesOnTheProject(t *testing.T) {
	const projectID = 7

	onProject := func(roleID, projectID int32) rustrakapi.RoleAssignment {
		return rustrakapi.RoleAssignment{RoleId: roleID, ProjectId: nullable.NewNullableWithValue(projectID)}
	}
	everywhere := func(roleID int32) rustrakapi.RoleAssignment {
		return rustrakapi.RoleAssignment{RoleId: roleID, ProjectId: nullable.NewNullNullable[int32]()}
	}

	access := &rustrakapi.UserAccess{Assignments: []rustrakapi.RoleAssignment{
		everywhere(1),
		onProject(1, projectID),
		onProject(2, projectID),
		onProject(3, projectID+1),
		{RoleId: 4, ProjectId: nullable.NewNullableWithValue[int32](projectID), IsPersonal: true},
	}}

	var m model

	if !m.readFrom(&rustrakapi.TeamMemberResponse{Email: "member@example.com"}, access, projectID) {
		t.Fatal("readFrom found no role on the project")
	}

	want := types.SetValueMust(types.Int64Type, []attr.Value{types.Int64Value(1), types.Int64Value(2)})
	if !m.RoleIDs.Equal(want) {
		t.Errorf("role_ids = %s, want %s", m.RoleIDs, want)
	}

	if m.Email.ValueString() != "member@example.com" {
		t.Errorf("email = %s, want member@example.com", m.Email)
	}
}

func TestReadFromWithoutRolesOnTheProject(t *testing.T) {
	access := &rustrakapi.UserAccess{Assignments: []rustrakapi.RoleAssignment{
		{RoleId: 1, ProjectId: nullable.NewNullNullable[int32]()},
		{RoleId: 2, ProjectId: nullable.NewNullableWithValue[int32](8)},
	}}

	var m model

	if m.readFrom(&rustrakapi.TeamMemberResponse{}, access, 7) {
		t.Errorf("readFrom found roles on the project: %s", m.RoleIDs)
	}
}
