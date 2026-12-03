// SPDX-License-Identifier: MPL-2.0

package invitation_test

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
)

const address = "rustrak_invitation.test"

// ownerProvider configures the provider with a token of the instance's
// owner: inviting needs a token that belongs to a user.
func ownerProvider(t *testing.T) string {
	t.Helper()

	return fmt.Sprintf("provider \"rustrak\" {\n  token = %q\n}\n", acctest.OwnerToken(t))
}

func invitationConfig(t *testing.T, name, email string) string {
	t.Helper()

	return ownerProvider(t) + fmt.Sprintf(`
resource "rustrak_project" "test" {
  name                = %[1]q
  deletion_protection = false
}

resource "rustrak_role" "test" {
  name        = %[1]q
  permissions = [{ resource = "issues", action = "read" }]
}

resource "rustrak_invitation" "test" {
  email      = %[2]q
  role_id    = rustrak_role.test.id
  project_id = rustrak_project.test.id
  send_email = false
}
`, name, email)
}

func expectAttribute(attribute string, value knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(address, tfjsonpath.New(attribute), value)
}

// An accepted invitation stays in state, so the person is never invited
// again, and destroying it leaves the account alone. The invitation gives no
// role: a role the new account holds could not be destroyed afterwards.
func TestAccInvitationResource_accepted(t *testing.T) {
	email := acctest.RandomName() + "@example.com"
	config := ownerProvider(t) + fmt.Sprintf(`
resource "rustrak_invitation" "test" {
  email      = %q
  send_email = false
}
`, email)

	var token string

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: config,
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("status", knownvalue.StringExact("pending")),
				expectAttribute("role", knownvalue.StringExact("member")),
				expectAttribute("expires_at", knownvalue.StringRegexp(regexp.MustCompile(`^\d{4}-\d\d-\d\dT`))),
			},
			Check: storeToken(&token),
		},
		resource.TestStep{
			PreConfig: func() {
				if _, err := acctest.OwnerClient(t).AcceptInvitation(context.Background(), token, "acceptance-test-password"); err != nil {
					t.Fatalf("accepting the invitation: %s", err)
				}
			},
			Config: config,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("status", knownvalue.StringExact("accepted")),
			},
		},
	))

	if _, err := acctest.OwnerClient(t).FindTeamMemberByEmail(context.Background(), email); err != nil {
		t.Errorf("the account created by the invitation must survive its destroy: %s", err)
	}
}

// An invitation revoked in the dashboard is sent again.
func TestAccInvitationResource_revokedElsewhere(t *testing.T) {
	name := acctest.RandomName()
	config := invitationConfig(t, name, name+"@example.com")

	var id string

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: config,
			Check:  storeID(&id),
		},
		resource.TestStep{
			PreConfig: func() {
				if err := acctest.OwnerClient(t).RevokeInvitation(context.Background(), id); err != nil {
					t.Fatalf("revoking the invitation out of band: %s", err)
				}
			},
			Config: config,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionCreate)},
			},
		},
	))
}

func TestAccInvitationResource_existingUser(t *testing.T) {
	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: ownerProvider(t) + `
resource "rustrak_invitation" "test" {
  email      = "owner@example.com"
  send_email = false
}
`,
			ExpectError: acctest.ErrorPattern("The address already belongs to a user"),
		},
	))
}

// Rustrak stores an address in lower case, so another spelling would come
// back different from the configuration and be invited again on every apply.
func TestAccInvitationResource_upperCaseEmail(t *testing.T) {
	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: ownerProvider(t) + `
resource "rustrak_invitation" "test" {
  email      = "Alice@example.com"
  send_email = false
}
`,
			PlanOnly:    true,
			ExpectError: acctest.ErrorPattern("must be in lower case"),
		},
	))
}

func TestAccInvitationResource_needsUserToken(t *testing.T) {
	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			// The provider uses the bootstrap token from the environment.
			Config: fmt.Sprintf(`
resource "rustrak_invitation" "test" {
  email      = "%s@example.com"
  send_email = false
}
`, acctest.RandomName()),
			ExpectError: acctest.ErrorPattern("Inviting needs a token that belongs to a user"),
		},
	))
}

func storeToken(token *string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		return storeAttribute(state, "token", token)
	}
}

func storeID(id *string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		return storeAttribute(state, "id", id)
	}
}

func storeAttribute(state *terraform.State, attribute string, target *string) error {
	res, ok := state.RootModule().Resources[address]
	if !ok {
		return fmt.Errorf("%s not found in state", address)
	}

	*target = res.Primary.Attributes[attribute]
	if *target == "" {
		return fmt.Errorf("%s.%s is empty", address, attribute)
	}

	return nil
}
