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
	testCase.CheckDestroy = expectHeld(t, everywhere, 1)

	resource.ParallelTest(t, testCase)
}

// The same role can be held on every project and given on one. The members
// list then shows it only as inherited, but the resource owns the
// assignment on the project, and destroying it keeps the other one.
func TestAccProjectMemberResource_roleAlsoHeldEverywhere(t *testing.T) {
	name := acctest.RandomName()
	user := acctest.CreateUser(t)
	role := createRole(t, name+"-everywhere")

	acctest.AssignRoleEverywhere(t, user.ID, role)

	testCase := acctest.TestCase(t,
		resource.TestStep{
			Config: fixtures(name, user) + member(fmt.Sprintf("[%d]", role)),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(address, tfjsonpath.New("role_ids"),
					knownvalue.SetExact([]knownvalue.Check{knownvalue.Int64Exact(int64(role))})),
			},
			Check: expectHeld(t, role, 2),
		},
		resource.TestStep{
			ResourceName:                         address,
			ImportState:                          true,
			ImportStateIdFunc:                    importID,
			ImportStateVerify:                    true,
			ImportStateVerifyIdentifierAttribute: "user_id",
		},
	)
	testCase.CheckDestroy = expectHeld(t, role, 1)

	resource.ParallelTest(t, testCase)
}

// A role without any permission on a project can still be given on one.
// The members list leaves it out; the resource must not.
func TestAccProjectMemberResource_roleWithoutProjectPermissions(t *testing.T) {
	name := acctest.RandomName()
	user := acctest.CreateUser(t)

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: fixtures(name, user) + fmt.Sprintf(`
resource "rustrak_role" "workspace" {
  name        = "%s-workspace"
  permissions = [{ resource = "roles", action = "read" }]
}
`, name) + member("[rustrak_role.workspace.id]"),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.CompareValueCollection(address, []tfjsonpath.Path{tfjsonpath.New("role_ids")},
					"rustrak_role.workspace", tfjsonpath.New("id"), compare.ValuesSame()),
			},
		},
		resource.TestStep{
			ResourceName:                         address,
			ImportState:                          true,
			ImportStateIdFunc:                    importID,
			ImportStateVerify:                    true,
			ImportStateVerifyIdentifierAttribute: "user_id",
		},
	))
}

// The permissions the resource documents are enough: users:read, and on the
// project project-members:update plus those of the role it gives.
func TestAccProjectMemberResource_restrictedToken(t *testing.T) {
	name := acctest.RandomName()
	user := acctest.CreateUser(t)
	role := createRole(t, name+"-logs")

	project, err := acctest.Client(t).CreateProject(context.Background(), rustrakapi.CreateProject{Name: name})
	if err != nil {
		t.Fatalf("creating the project: %s", err)
	}

	t.Cleanup(func() { _ = acctest.Client(t).DeleteProject(context.Background(), project.Id) })

	restricted := acctest.RestrictedToken(t, []rustrakapi.Permission{
		{Resource: rustrakapi.ResourceUsers, Action: rustrakapi.ActionRead},
		{Resource: rustrakapi.ResourceProjectMembers, Action: rustrakapi.ActionUpdate},
		{Resource: rustrakapi.ResourceLogs, Action: rustrakapi.ActionRead},
	}, []int32{project.Id})

	testCase := acctest.TestCase(t,
		resource.TestStep{
			Config: fmt.Sprintf(`
provider "rustrak" {
  token = %q
}

resource "rustrak_project_member" "test" {
  project_id = %d
  user_id    = %d
  role_ids   = [%d]
}
`, restricted, project.Id, user.ID, role),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(address, tfjsonpath.New("email"), knownvalue.StringExact(user.Email)),
			},
			Check: expectHeld(t, role, 1),
		},
		resource.TestStep{
			ResourceName:                         address,
			ImportState:                          true,
			ImportStateIdFunc:                    importID,
			ImportStateVerify:                    true,
			ImportStateVerifyIdentifierAttribute: "user_id",
		},
	)
	testCase.CheckDestroy = expectHeld(t, role, 0)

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

// expectHeld checks that roleID is assigned exactly times, on every project
// and on single ones together.
func expectHeld(t *testing.T, roleID int32, times int64) resource.TestCheckFunc {
	t.Helper()

	return func(*terraform.State) error {
		role, err := acctest.Client(t).GetRole(context.Background(), roleID)
		if err != nil {
			return err
		}

		if role.AssignmentCount != times {
			return fmt.Errorf("role %d is assigned %d times, want %d", roleID, role.AssignmentCount, times)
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
