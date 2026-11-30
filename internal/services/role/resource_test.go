// SPDX-License-Identifier: MPL-2.0

package role_test

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
)

const address = "rustrak_role.test"

func expectAttribute(attribute string, value knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(address, tfjsonpath.New(attribute), value)
}

func permission(resource, action string) knownvalue.Check {
	return knownvalue.ObjectExact(map[string]knownvalue.Check{
		"resource": knownvalue.StringExact(resource),
		"action":   knownvalue.StringExact(action),
	})
}

func TestAccRoleResource(t *testing.T) {
	name := acctest.RandomName()

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: fmt.Sprintf(`
resource "rustrak_role" "test" {
  name = %q

  permissions = [
    { resource = "issues", action = "read" },
    { resource = "issues", action = "update" },
  ]
}
`, name),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("description", knownvalue.StringExact("")),
				expectAttribute("permissions", knownvalue.SetExact([]knownvalue.Check{
					permission("issues", "read"),
					permission("issues", "update"),
				})),
				statecheck.ExpectIdentityValueMatchesState(address, tfjsonpath.New("id")),
			},
		},
		resource.TestStep{
			Config: fmt.Sprintf(`
resource "rustrak_role" "test" {
  name        = "%s-triage"
  description = "Triages issues and manages alert rules"

  permissions = [
    { resource = "issues", action = "read" },
    { resource = "alert-rules", action = "update" },
  ]
}
`, name),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("name", knownvalue.StringExact(name+"-triage")),
				expectAttribute("permissions", knownvalue.SetExact([]knownvalue.Check{
					permission("issues", "read"),
					permission("alert-rules", "update"),
				})),
			},
		},
		resource.TestStep{
			ResourceName:      address,
			ImportState:       true,
			ImportStateVerify: true,
		},
		resource.TestStep{
			ResourceName:    address,
			ImportState:     true,
			ImportStateKind: resource.ImportBlockWithResourceIdentity,
		},
	))
}

func TestAccRoleResource_nameConflict(t *testing.T) {
	name := acctest.RandomName()

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: fmt.Sprintf(`
resource "rustrak_role" "first" {
  name        = %[1]q
  permissions = [{ resource = "issues", action = "read" }]
}

resource "rustrak_role" "test" {
  name        = %[1]q
  permissions = [{ resource = "issues", action = "read" }]

  depends_on = [rustrak_role.first]
}
`, name),
			ExpectError: acctest.ErrorPattern("Role names are unique"),
		},
	))
}

func TestAccRoleDataSource(t *testing.T) {
	name := acctest.RandomName()

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: fmt.Sprintf(`
resource "rustrak_role" "test" {
  name        = %q
  permissions = [{ resource = "logs", action = "read" }]
}

data "rustrak_role" "by_name" {
  name = rustrak_role.test.name
}
`, name),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.CompareValuePairs(address, tfjsonpath.New("id"),
					"data.rustrak_role.by_name", tfjsonpath.New("id"), compare.ValuesSame()),
				statecheck.ExpectKnownValue("data.rustrak_role.by_name", tfjsonpath.New("permissions"),
					knownvalue.SetExact([]knownvalue.Check{permission("logs", "read")})),
			},
		},
	))
}

func TestAccRoleResource_validation(t *testing.T) {
	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: `
resource "rustrak_role" "test" {
  name        = "x"
  permissions = [{ resource = "everything", action = "read" }]
}
`,
			PlanOnly:    true,
			ExpectError: acctest.ErrorPattern("value must be one of"),
		},
	))
}
