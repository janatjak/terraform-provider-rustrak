// SPDX-License-Identifier: MPL-2.0

package projectmember_test

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

const address = "rustrak_project_member.test"

// fixtures returns a project, two roles and a lookup of the user.
func fixtures(name string, user acctest.User) string {
	return fmt.Sprintf(`
resource "rustrak_project" "test" {
  name                = %[1]q
  deletion_protection = false
}

resource "rustrak_role" "viewer" {
  name        = "%[1]s-viewer"
  permissions = [{ resource = "issues", action = "read" }]
}

resource "rustrak_role" "triage" {
  name        = "%[1]s-triage"
  permissions = [{ resource = "issues", action = "update" }]
}

data "rustrak_team_member" "test" {
  email = %[2]q
}
`, name, user.Email)
}

func member(roles string) string {
	return fmt.Sprintf(`
resource "rustrak_project_member" "test" {
  project_id = rustrak_project.test.id
  user_id    = data.rustrak_team_member.test.id
  role_ids   = %s
}
`, roles)
}

func TestAccProjectMemberResource_lifecycle(t *testing.T) {
	name := acctest.RandomName()
	user := acctest.CreateUser(t)

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: fixtures(name, user) + member("[rustrak_role.viewer.id]"),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(address, tfjsonpath.New("email"), knownvalue.StringExact(user.Email)),
				statecheck.ExpectKnownValue(address, tfjsonpath.New("role_ids"), knownvalue.SetSizeExact(1)),
				statecheck.CompareValuePairs(address, tfjsonpath.New("user_id"),
					"data.rustrak_team_member.test", tfjsonpath.New("id"), compare.ValuesSame()),
				statecheck.ExpectIdentityValueMatchesState(address, tfjsonpath.New("user_id")),
			},
		},
		resource.TestStep{
			Config: fixtures(name, user) + member("[rustrak_role.viewer.id, rustrak_role.triage.id]"),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(address, tfjsonpath.New("role_ids"), knownvalue.SetSizeExact(2)),
			},
		},
		resource.TestStep{
			ResourceName:      address,
			ImportState:       true,
			ImportStateIdFunc: importID,
			ImportStateVerify: true,
			// The import ID is not an attribute of the resource.
			ImportStateVerifyIdentifierAttribute: "user_id",
		},
		resource.TestStep{
			ResourceName:    address,
			ImportState:     true,
			ImportStateKind: resource.ImportBlockWithResourceIdentity,
		},
	))
}

// A role held on every project shows up among the project's members as
// inherited; the resource must neither take it into state nor remove it.
func TestAccProjectMemberResource_inheritedRolesStay(t *testing.T) {
	name := acctest.RandomName()
	user := acctest.CreateUser(t)
	everywhere := createRole(t, name+"-everywhere")

	acctest.AssignRoleEverywhere(t, user.ID, everywhere)

	testCase := acctest.TestCase(t,
		resource.TestStep{
			Config: fixtures(name, user) + member("[rustrak_role.viewer.id]"),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(address, tfjsonpath.New("role_ids"), knownvalue.SetSizeExact(1)),
				statecheck.CompareValueCollection(address, []tfjsonpath.Path{tfjsonpath.New("role_ids")},
					"rustrak_role.viewer", tfjsonpath.New("id"), compare.ValuesSame()),
			},
		},
	)
	testCase.CheckDestroy = expectRoleEverywhere(t, user.ID, everywhere)

	resource.ParallelTest(t, testCase)
}

func TestAccProjectMemberResource_disappears(t *testing.T) {
	name := acctest.RandomName()
	user := acctest.CreateUser(t)
	config := fixtures(name, user) + member("[rustrak_role.viewer.id]")

	var projectID int32

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: config,
			Check:  storeProjectID(&projectID),
		},
		resource.TestStep{
			PreConfig: func() {
				if err := acctest.Client(t).RemoveProjectMember(context.Background(), projectID, user.ID); err != nil {
					t.Fatalf("removing the member out of band: %s", err)
				}
			},
			Config: config,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionCreate)},
			},
		},
	))
}

func createRole(t *testing.T, name string) int32 {
	t.Helper()

	role, err := acctest.Client(t).CreateRole(context.Background(), rustrakapi.RoleInput{
		Name:        name,
		Permissions: []rustrakapi.Permission{{Resource: rustrakapi.ResourceLogs, Action: rustrakapi.ActionRead}},
	})
	if err != nil {
		t.Fatalf("creating role %s: %s", name, err)
	}

	return role.Id
}

// expectRoleEverywhere checks that the user still holds roleID on every
// project after the member resource was destroyed.
func expectRoleEverywhere(t *testing.T, userID, roleID int32) resource.TestCheckFunc {
	t.Helper()

	return func(*terraform.State) error {
		role, err := acctest.Client(t).GetRole(context.Background(), roleID)
		if err != nil {
			return err
		}

		if role.AssignmentCount != 1 {
			return fmt.Errorf("role %d held %d times after destroy, want the assignment of user %d kept",
				roleID, role.AssignmentCount, userID)
		}

		return nil
	}
}

func importID(state *terraform.State) (string, error) {
	res, ok := state.RootModule().Resources[address]
	if !ok {
		return "", fmt.Errorf("%s not found in state", address)
	}

	return res.Primary.Attributes["project_id"] + "/" + res.Primary.Attributes["user_id"], nil
}

func storeProjectID(projectID *int32) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		res, ok := state.RootModule().Resources[address]
		if !ok {
			return fmt.Errorf("%s not found in state", address)
		}

		id, err := strconv.ParseInt(res.Primary.Attributes["project_id"], 10, 32)
		*projectID = int32(id)

		return err
	}
}
