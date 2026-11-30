// SPDX-License-Identifier: MPL-2.0

package project_test

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
)

const address = "rustrak_project.test"

func testCase(t *testing.T, steps ...resource.TestStep) resource.TestCase {
	t.Helper()

	return resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{acctest.MinimumCoreVersion()},
		Steps:                    steps,
	}
}

func expectAttribute(path string, value knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(address, tfjsonpath.New(path), value)
}

func TestAccProjectResource(t *testing.T) {
	name := acctest.RandomName()
	renamed := name + "-renamed"

	resource.ParallelTest(t, testCase(t,
		// Create with only a name: the slug is derived from it.
		resource.TestStep{
			Config: fmt.Sprintf(`
resource "rustrak_project" "test" {
  name                = %q
  deletion_protection = false
}
`, name),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("slug", knownvalue.StringExact(name)),
				expectAttribute("platform", knownvalue.Null()),
				expectAttribute("rate_limit_per_minute", knownvalue.Null()),
				expectAttribute("disabled_products", knownvalue.SetSizeExact(0)),
				expectAttribute("dsn", knownvalue.StringRegexp(regexp.MustCompile(`^https?://[0-9a-f]{32}@.+/\d+$`))),
				expectAttribute("sentry_key", knownvalue.StringRegexp(
					regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`))),
				statecheck.ExpectIdentityValueMatchesState(address, tfjsonpath.New("id")),
			},
		},
		// Every setting changes in place.
		resource.TestStep{
			Config: fmt.Sprintf(`
resource "rustrak_project" "test" {
  name                  = "Renamed project"
  slug                  = %q
  platform              = "python-django"
  rate_limit_per_minute = 100
  rate_limit_per_hour   = 2000
  resolve_age           = 72
  disabled_products     = ["logs", "agents"]
  deletion_protection   = false
}
`, renamed),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate),
				},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("name", knownvalue.StringExact("Renamed project")),
				expectAttribute("slug", knownvalue.StringExact(renamed)),
				expectAttribute("platform", knownvalue.StringExact("python-django")),
				expectAttribute("rate_limit_per_minute", knownvalue.Int64Exact(100)),
				expectAttribute("rate_limit_per_hour", knownvalue.Int64Exact(2000)),
				expectAttribute("resolve_age", knownvalue.Int64Exact(72)),
				expectAttribute("disabled_products", knownvalue.SetExact([]knownvalue.Check{
					knownvalue.StringExact("agents"),
					knownvalue.StringExact("logs"),
				})),
			},
		},
		// Removing optional settings clears them; slug and platform stay.
		resource.TestStep{
			Config: `
resource "rustrak_project" "test" {
  name                = "Renamed project"
  deletion_protection = false
}
`,
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("slug", knownvalue.StringExact(renamed)),
				expectAttribute("platform", knownvalue.StringExact("python-django")),
				expectAttribute("rate_limit_per_minute", knownvalue.Null()),
				expectAttribute("rate_limit_per_hour", knownvalue.Null()),
				expectAttribute("resolve_age", knownvalue.Null()),
				expectAttribute("disabled_products", knownvalue.SetSizeExact(0)),
			},
		},
		// Import by ID with the import command.
		resource.TestStep{
			ResourceName:      address,
			ImportState:       true,
			ImportStateVerify: true,
			// Not stored in Rustrak: an imported project is protected.
			ImportStateVerifyIgnore: []string{"deletion_protection"},
		},
		// Import with an import block that uses the resource identity. An
		// imported project starts protected, so turning the protection off
		// is the only planned change.
		resource.TestStep{
			ResourceName:       address,
			ImportState:        true,
			ImportStateKind:    resource.ImportBlockWithResourceIdentity,
			ExpectNonEmptyPlan: true,
			ImportPlanChecks: resource.ImportPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(address, tfjsonpath.New("deletion_protection"), knownvalue.Bool(false)),
				},
			},
		},
	))
}

func TestAccProjectResource_createWithSettings(t *testing.T) {
	name := acctest.RandomName()

	resource.ParallelTest(t, testCase(t,
		resource.TestStep{
			Config: fmt.Sprintf(`
resource "rustrak_project" "test" {
  name                  = %q
  slug                  = %q
  rate_limit_per_minute = 50
  resolve_age           = 24
  disabled_products     = ["releases"]
  deletion_protection   = false
}
`, name, name),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("rate_limit_per_minute", knownvalue.Int64Exact(50)),
				expectAttribute("resolve_age", knownvalue.Int64Exact(24)),
				expectAttribute("disabled_products", knownvalue.SetExact([]knownvalue.Check{
					knownvalue.StringExact("releases"),
				})),
			},
		},
	))
}

func TestAccProjectResource_deletionProtection(t *testing.T) {
	name := acctest.RandomName()
	protected := fmt.Sprintf(`
resource "rustrak_project" "test" {
  name = %q
}
`, name)

	resource.ParallelTest(t, testCase(t,
		resource.TestStep{
			Config:            protected,
			ConfigStateChecks: []statecheck.StateCheck{expectAttribute("deletion_protection", knownvalue.Bool(true))},
		},
		// Removing the resource from the configuration must fail.
		resource.TestStep{
			Config:      `# no resources`,
			ExpectError: acctest.ErrorPattern(`Project is protected from deletion`),
		},
		// Turning the protection off allows the final destroy.
		resource.TestStep{
			Config: fmt.Sprintf(`
resource "rustrak_project" "test" {
  name                = %q
  deletion_protection = false
}
`, name),
		},
	))
}

func TestAccProjectResource_disappears(t *testing.T) {
	name := acctest.RandomName()
	config := fmt.Sprintf(`
resource "rustrak_project" "test" {
  name                = %q
  deletion_protection = false
}
`, name)

	var id int32

	resource.ParallelTest(t, testCase(t,
		resource.TestStep{
			Config: config,
			Check:  storeID(&id),
		},
		// A project deleted outside OpenTofu is planned for creation again.
		resource.TestStep{
			PreConfig: func() {
				if err := acctest.Client(t).DeleteProject(context.Background(), id); err != nil {
					t.Fatalf("deleting project %d out of band: %s", id, err)
				}
			},
			Config: config,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(address, plancheck.ResourceActionCreate),
				},
			},
		},
	))
}

func TestAccProjectResource_slugConflict(t *testing.T) {
	name := acctest.RandomName()

	resource.ParallelTest(t, testCase(t,
		resource.TestStep{
			Config: fmt.Sprintf(`
resource "rustrak_project" "first" {
  name                = %[1]q
  slug                = %[1]q
  deletion_protection = false
}

resource "rustrak_project" "test" {
  name                = "%[1]s second"
  slug                = %[1]q
  deletion_protection = false

  depends_on = [rustrak_project.first]
}
`, name),
			ExpectError: acctest.ErrorPattern(`Another project already uses this slug`),
		},
	))
}

func TestAccProjectResource_validation(t *testing.T) {
	tests := map[string]struct {
		body  string
		error string
	}{
		"slug with uppercase": {
			body:  `name = "valid"` + "\n" + `slug = "Api"`,
			error: "must contain only lowercase letters, digits and single hyphens",
		},
		"name with whitespace": {
			body:  `name = " api"`,
			error: "must not start or end with whitespace",
		},
		"issues cannot be disabled": {
			body:  `name = "valid"` + "\n" + `disabled_products = ["issues"]`,
			error: "value must be one of",
		},
		"resolve age too high": {
			body:  `name = "valid"` + "\n" + `resolve_age = 721`,
			error: "must be between 1 and 720",
		},
		"zero rate limit": {
			body:  `name = "valid"` + "\n" + `rate_limit_per_hour = 0`,
			error: "must be at least 1",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			resource.ParallelTest(t, testCase(t,
				resource.TestStep{
					Config:      fmt.Sprintf("resource \"rustrak_project\" \"test\" {\n%s\n}\n", tc.body),
					PlanOnly:    true,
					ExpectError: acctest.ErrorPattern(tc.error),
				},
			))
		})
	}
}

// storeID saves the project's ID from state into id.
func storeID(id *int32) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		res, ok := state.RootModule().Resources[address]
		if !ok {
			return fmt.Errorf("%s not found in state", address)
		}

		parsed, err := strconv.ParseInt(res.Primary.Attributes["id"], 10, 32)
		if err != nil {
			return err
		}

		*id = int32(parsed)

		return nil
	}
}
