// SPDX-License-Identifier: MPL-2.0

package teammember_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

const address = "rustrak_team_member.test"

func expectAttribute(attribute string, value knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(address, tfjsonpath.New(attribute), value)
}

func memberConfig(email, role string) string {
	if role == "" {
		return fmt.Sprintf("resource \"rustrak_team_member\" \"test\" {\n  email = %q\n}\n", email)
	}

	return fmt.Sprintf("resource \"rustrak_team_member\" \"test\" {\n  email = %q\n  role  = %q\n}\n", email, role)
}

func TestAccTeamMemberResource(t *testing.T) {
	email := strings.ToLower(acctest.RandomName()) + "@example.com"

	testCase := acctest.TestCase(t,
		resource.TestStep{
			Config: memberConfig(email, ""),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("email", knownvalue.StringExact(email)),
				expectAttribute("role", knownvalue.StringExact("member")),
				expectAttribute("active", knownvalue.Bool(true)),
				expectAttribute("primary", knownvalue.Bool(false)),
				expectAttribute("two_factor_enabled", knownvalue.Bool(false)),
				statecheck.ExpectIdentityValueMatchesState(address, tfjsonpath.New("id")),
			},
		},
		resource.TestStep{
			Config: memberConfig(email, "admin"),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("role", knownvalue.StringExact("admin")),
			},
		},
		resource.TestStep{
			ResourceName:      address,
			ImportState:       true,
			ImportStateVerify: true,
		},
		resource.TestStep{
			ResourceName:      address,
			ImportState:       true,
			ImportStateId:     email,
			ImportStateVerify: true,
		},
		resource.TestStep{
			ResourceName:    address,
			ImportState:     true,
			ImportStateKind: resource.ImportBlockWithResourceIdentity,
		},
		resource.TestStep{
			ResourceName:  address,
			ImportState:   true,
			ImportStateId: "ada",
			ExpectError:   acctest.ErrorPattern("Import a user by its numeric ID or its email address"),
		},
	)
	testCase.CheckDestroy = expectDeleted(t, email)

	resource.ParallelTest(t, testCase)
}

// The point of the resource: a role on a project for someone who has never
// signed in.
func TestAccTeamMemberResource_rolesBeforeFirstSignIn(t *testing.T) {
	name := acctest.RandomName()
	email := strings.ToLower(name) + "@example.com"

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: fmt.Sprintf(`
resource "rustrak_project" "test" {
  name                = %[1]q
  deletion_protection = false
}

resource "rustrak_role" "test" {
  name        = %[1]q
  permissions = [{ resource = "issues", action = "read" }]
}

resource "rustrak_team_member" "test" {
  email = %[2]q
}

resource "rustrak_project_member" "test" {
  project_id = rustrak_project.test.id
  user_id    = rustrak_team_member.test.id
  role_ids   = [rustrak_role.test.id]
}
`, name, email),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.CompareValuePairs(address, tfjsonpath.New("id"),
					"rustrak_project_member.test", tfjsonpath.New("user_id"), compare.ValuesSame()),
				statecheck.ExpectKnownValue("rustrak_project_member.test", tfjsonpath.New("email"),
					knownvalue.StringExact(email)),
			},
		},
	))
}

// role defaults to member for an imported account too: an owner imported
// without a role is demoted, which the guide and the attribute warn about.
func TestAccTeamMemberResource_importedOwner(t *testing.T) {
	email := strings.ToLower(acctest.RandomName()) + "@example.com"

	api := acctest.Client(t)

	owner, err := api.CreateTeamMember(context.Background(), rustrakapi.CreateTeamUser{
		Email: email,
		Role:  rustrakapi.UserRoleAdmin,
	})
	if err != nil {
		t.Fatalf("creating the owner %s: %s", email, err)
	}

	// The resource's destroy deletes the account only once the import
	// worked; an extra owner left behind would skew later tests.
	t.Cleanup(func() {
		err := api.DeleteTeamMember(context.Background(), owner.Id)
		if err != nil && !client.IsNotFound(err) {
			t.Errorf("deleting the owner %s: %s", email, err)
		}
	})

	testCase := acctest.TestCase(t,
		resource.TestStep{
			Config: fmt.Sprintf("import {\n  to = %s\n  id = %q\n}\n\n", address, email) + memberConfig(email, ""),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("role", knownvalue.StringExact("member")),
			},
		},
	)
	testCase.CheckDestroy = expectDeleted(t, email)

	resource.ParallelTest(t, testCase)
}

// Rustrak lower-cases only ASCII letters, so it stores "Ž…" as written. A
// configuration that then spells it "ž…" is refused at plan time instead of
// replacing, and so deleting, the account.
func TestAccTeamMemberResource_caseOnlyChange(t *testing.T) {
	local := strings.ToLower(acctest.RandomName()) + "@example.com"
	email := "Ž" + local

	testCase := acctest.TestCase(t,
		resource.TestStep{
			Config: memberConfig(email, ""),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("email", knownvalue.StringExact(email)),
			},
		},
		resource.TestStep{
			Config:      memberConfig("ž"+local, ""),
			PlanOnly:    true,
			ExpectError: acctest.ErrorPattern("Address differs only in letter case"),
		},
	)
	testCase.CheckDestroy = expectDeleted(t, email)

	resource.ParallelTest(t, testCase)
}

// An address that already has an account is imported, not created again.
func TestAccTeamMemberResource_existingAccount(t *testing.T) {
	user := acctest.CreateUser(t)

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config:      memberConfig(strings.ToLower(user.Email), ""),
			ExpectError: acctest.ErrorPattern("This address already has an account"),
		},
	))
}

func TestAccTeamMemberResource_validation(t *testing.T) {
	tests := map[string]struct {
		email string
		role  string
		error string
	}{
		"upper case":     {email: "Alice@example.com", error: "must be in lower case"},
		"not an email":   {email: "alice", error: "must be an email address"},
		"unknown role":   {email: "alice@example.com", role: "owner", error: "value must be one of"},
		"empty address":  {email: "", error: "must be an email address"},
		"no-break space": {email: "alice@example.com\u00a0", error: "must not start or end with whitespace"},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			resource.ParallelTest(t, acctest.TestCase(t,
				resource.TestStep{
					Config:      memberConfig(tc.email, tc.role),
					PlanOnly:    true,
					ExpectError: acctest.ErrorPattern(tc.error),
				},
			))
		})
	}
}

// expectDeleted checks that destroying the resource deleted the account.
func expectDeleted(t *testing.T, email string) resource.TestCheckFunc {
	t.Helper()

	return func(*terraform.State) error {
		_, err := acctest.Client(t).FindTeamMemberByEmail(context.Background(), email)
		if client.IsNotFound(err) {
			return nil
		}

		if err != nil {
			return err
		}

		return errors.New(email + " still has an account after destroy")
	}
}
