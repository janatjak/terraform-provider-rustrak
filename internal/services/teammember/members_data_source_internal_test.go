// SPDX-License-Identifier: MPL-2.0

package teammember

import (
	"testing"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

func TestMembersFromOrdersByEmail(t *testing.T) {
	t.Parallel()

	members := membersFrom([]rustrakapi.TeamMemberResponse{
		{Id: 2, Email: "zoe@example.com", Role: rustrakapi.UserRoleMember},
		{Id: 1, Email: "adam@example.com", Role: rustrakapi.UserRoleAdmin},
	})

	if len(members.Members) != 2 {
		t.Fatalf("got %d members, want 2", len(members.Members))
	}

	if got := members.Members[0].Email.ValueString(); got != "adam@example.com" {
		t.Errorf("first member is %s, want adam@example.com", got)
	}

	if got := members.Members[1].ID.ValueInt64(); got != 2 {
		t.Errorf("second member has ID %d, want 2", got)
	}
}

func TestModelFromTwoFactor(t *testing.T) {
	t.Parallel()

	member := modelFrom(&rustrakapi.TeamMemberResponse{Id: 3, Email: "jane@example.com", TwoFactorEnabled: true})

	if !member.TwoFactor.ValueBool() {
		t.Error("two_factor_enabled must follow the API")
	}
}
