// SPDX-License-Identifier: MPL-2.0

package project_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

const address = "rustrak_project.test"

func expectAttribute(path string, value knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(address, tfjsonpath.New(path), value)
}

func TestAccProjectResource(t *testing.T) {
	name := acctest.RandomName()
	renamed := name + "-renamed"

	resource.ParallelTest(t, acctest.TestCase(t,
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
				expectAttribute("scrub_ip_addresses", knownvalue.Bool(false)),
				expectAttribute("scrub_data", knownvalue.Bool(true)),
				expectAttribute("scrub_defaults", knownvalue.Bool(true)),
				expectAttribute("sensitive_fields", knownvalue.SetSizeExact(0)),
				expectAttribute("safe_fields", knownvalue.SetSizeExact(0)),
				expectAttribute("relay_pii_config", knownvalue.Null()),
				expectAttribute("replay_rage_click_issues", knownvalue.Bool(true)),
				expectAttribute("replay_hydration_error_issues", knownvalue.Bool(true)),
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
  resolve_age_hours     = 72
  disabled_products     = ["logs", "agents", "metrics", "replays"]
  scrub_ip_addresses    = true

  replay_rage_click_issues      = false
  replay_hydration_error_issues = false
  deletion_protection           = false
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
				expectAttribute("resolve_age_hours", knownvalue.Int64Exact(72)),
				expectAttribute("disabled_products", knownvalue.SetExact([]knownvalue.Check{
					knownvalue.StringExact("agents"),
					knownvalue.StringExact("logs"),
					knownvalue.StringExact("metrics"),
					knownvalue.StringExact("replays"),
				})),
				expectAttribute("scrub_ip_addresses", knownvalue.Bool(true)),
				expectAttribute("replay_rage_click_issues", knownvalue.Bool(false)),
				expectAttribute("replay_hydration_error_issues", knownvalue.Bool(false)),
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
				expectAttribute("resolve_age_hours", knownvalue.Null()),
				expectAttribute("disabled_products", knownvalue.SetSizeExact(0)),
				expectAttribute("scrub_ip_addresses", knownvalue.Bool(false)),
				expectAttribute("replay_rage_click_issues", knownvalue.Bool(true)),
				expectAttribute("replay_hydration_error_issues", knownvalue.Bool(true)),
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

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: fmt.Sprintf(`
resource "rustrak_project" "test" {
  name                  = %q
  slug                  = %q
  rate_limit_per_minute = 50
  resolve_age_hours     = 24
  disabled_products     = ["releases"]
  scrub_ip_addresses    = true

  replay_hydration_error_issues = false
  deletion_protection           = false
}
`, name, name),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("rate_limit_per_minute", knownvalue.Int64Exact(50)),
				expectAttribute("resolve_age_hours", knownvalue.Int64Exact(24)),
				expectAttribute("disabled_products", knownvalue.SetExact([]knownvalue.Check{
					knownvalue.StringExact("releases"),
				})),
				expectAttribute("scrub_ip_addresses", knownvalue.Bool(true)),
				expectAttribute("replay_rage_click_issues", knownvalue.Bool(true)),
				expectAttribute("replay_hydration_error_issues", knownvalue.Bool(false)),
			},
		},
	))
}

// Rustrak takes the data scrubbing settings only on update, so creating a
// project with them needs the follow-up request. Removing them restores the
// defaults: a null would leave them as they are.
func TestAccProjectResource_dataScrubbing(t *testing.T) {
	name := acctest.RandomName()
	config := func(scrubbing string) string {
		return fmt.Sprintf(`
resource "rustrak_project" "test" {
  name                = %q
  deletion_protection = false
  %s
}
`, name, scrubbing)
	}

	const (
		settings = `
  scrub_data       = false
  scrub_defaults   = false
  sensitive_fields = ["pin", "iban"]
  safe_fields      = ["extra.order.**", "plan"]
`
		rules = `{"applications":{"$message":["order"],"$string":["@ip","@email:mask"]},` +
			`"rules":{"order":{"pattern":"ORD-\\d+","redaction":{"method":"replace","text":"<order>"},"type":"pattern"}}}`
	)

	encoded := settings + `
  relay_pii_config = jsonencode({
    rules = {
      order = {
        type      = "pattern"
        pattern   = "ORD-\\d+"
        redaction = { method = "replace", text = "<order>" }
      }
    }
    applications = {
      "$message" = ["order"]
      "$string"  = ["@ip", "@email:mask"]
    }
  })
`
	// The same rules as a file would hold them.
	written := settings + `
  relay_pii_config = <<-EOT
    {
      "rules": {
        "order": {
          "type": "pattern",
          "pattern": "ORD-\\d+",
          "redaction": { "method": "replace", "text": "<order>" }
        }
      },
      "applications": { "$string": ["@ip", "@email:mask"], "$message": ["order"] }
    }
  EOT
`

	configured := []statecheck.StateCheck{
		expectAttribute("scrub_data", knownvalue.Bool(false)),
		expectAttribute("scrub_defaults", knownvalue.Bool(false)),
		expectAttribute("sensitive_fields", knownvalue.SetExact([]knownvalue.Check{
			knownvalue.StringExact("iban"),
			knownvalue.StringExact("pin"),
		})),
		expectAttribute("safe_fields", knownvalue.SetExact([]knownvalue.Check{
			knownvalue.StringExact("extra.order.**"),
			knownvalue.StringExact("plan"),
		})),
		expectAttribute("relay_pii_config", knownvalue.StringFunc(func(got string) error {
			return sameJSON(got, rules)
		})),
	}

	resource.ParallelTest(t, acctest.TestCase(t,
		// Written by hand: applying it must leave no change planned.
		resource.TestStep{
			Config:            config(written),
			ConfigStateChecks: configured,
		},
		resource.TestStep{
			Config:            config(encoded),
			ConfigStateChecks: configured,
		},
		// Imported rules have the form jsonencode gives them.
		resource.TestStep{
			ResourceName:            address,
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateVerifyIgnore: []string{"deletion_protection"},
		},
		resource.TestStep{
			Config: config(""),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("scrub_data", knownvalue.Bool(true)),
				expectAttribute("scrub_defaults", knownvalue.Bool(true)),
				expectAttribute("sensitive_fields", knownvalue.SetSizeExact(0)),
				expectAttribute("safe_fields", knownvalue.SetSizeExact(0)),
				expectAttribute("relay_pii_config", knownvalue.Null()),
			},
		},
		// Rustrak checks the selectors; its message reaches the user.
		resource.TestStep{
			Config:      config(`relay_pii_config = jsonencode({ applications = { "*" = ["@ip"] } })`),
			ExpectError: acctest.ErrorPattern("wildcard must be part of a path"),
		},
	))
}

// sameJSON reports how two JSON documents differ, if they do.
func sameJSON(got, want string) error {
	var gotValue, wantValue any

	if err := json.Unmarshal([]byte(got), &gotValue); err != nil {
		return err
	}

	if err := json.Unmarshal([]byte(want), &wantValue); err != nil {
		return err
	}

	if !reflect.DeepEqual(gotValue, wantValue) {
		return fmt.Errorf("got %s, want %s", got, want)
	}

	return nil
}

// Rustrak takes the Sentry forwarding settings only on update, so creating a
// project with them needs the follow-up request; removing them stops
// forwarding and switches it back on for a later DSN.
func TestAccProjectResource_forwarding(t *testing.T) {
	name := acctest.RandomName()
	config := func(forwarding string) string {
		return fmt.Sprintf(`
resource "rustrak_project" "test" {
  name                = %q
  deletion_protection = false
  %s
}
`, name, forwarding)
	}

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: config(`
  forward_dsn     = "https://abc123@sentry.example.com/42"
  forward_enabled = false`),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("forward_dsn", knownvalue.StringExact("https://abc123@sentry.example.com/42")),
				expectAttribute("forward_enabled", knownvalue.Bool(false)),
			},
		},
		resource.TestStep{
			Config: config(""),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("forward_dsn", knownvalue.Null()),
				expectAttribute("forward_enabled", knownvalue.Bool(true)),
			},
		},
		resource.TestStep{
			ResourceName:            address,
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateVerifyIgnore: []string{"deletion_protection"},
		},
	))
}

// A token without client-keys:read may still manage a project that does not
// forward: no request may name the forwarding settings, or Rustrak answers
// 403.
func TestAccProjectResource_withoutClientKeys(t *testing.T) {
	name := acctest.RandomName()
	restricted := acctest.RestrictedToken(t, []rustrakapi.Permission{
		{Resource: rustrakapi.ResourceProjects, Action: rustrakapi.ActionCreate},
		{Resource: rustrakapi.ResourceProject, Action: rustrakapi.ActionUpdate},
		{Resource: rustrakapi.ResourceProject, Action: rustrakapi.ActionDelete},
	}, nil)
	config := func(projectName string) string {
		return fmt.Sprintf(`
provider "rustrak" {
  token = %q
}

resource "rustrak_project" "test" {
  name                  = %q
  rate_limit_per_minute = 100
  deletion_protection   = false
}
`, restricted, projectName)
	}

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: config(name),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("dsn", knownvalue.Null()),
				expectAttribute("forward_enabled", knownvalue.Bool(true)),
			},
		},
		resource.TestStep{
			Config: config(name + "-renamed"),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("name", knownvalue.StringExact(name+"-renamed")),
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

	resource.ParallelTest(t, acctest.TestCase(t,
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

	resource.ParallelTest(t, acctest.TestCase(t,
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

	resource.ParallelTest(t, acctest.TestCase(t,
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

// Names are unique too, and Rustrak says which field collided.
func TestAccProjectResource_nameConflict(t *testing.T) {
	name := acctest.RandomName()

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: fmt.Sprintf(`
resource "rustrak_project" "first" {
  name                = %[1]q
  deletion_protection = false
}

resource "rustrak_project" "test" {
  name                = %[1]q
  slug                = "%[1]s-second"
  deletion_protection = false

  depends_on = [rustrak_project.first]
}
`, name),
			ExpectError: acctest.ErrorPattern("Project names are unique"),
		},
	))
}

// A token limited to chosen projects may create a project, but Rustrak does
// not add the new one to the token's list, so the token can never reach it.
// The provider must say so and save nothing, both when the new project needs
// a PATCH for its settings and when it does not.
func TestAccProjectResource_tokenLimitedToProjects(t *testing.T) {
	tests := map[string]string{
		"without settings": "",
		"with settings":    "rate_limit_per_minute = 100",
	}

	for name, settings := range tests {
		t.Run(name, func(t *testing.T) {
			projectName := acctest.RandomName()
			limited := acctest.RestrictedToken(t, []rustrakapi.Permission{
				{Resource: rustrakapi.ResourceProjects, Action: rustrakapi.ActionCreate},
				{Resource: rustrakapi.ResourceProject, Action: rustrakapi.ActionUpdate},
				{Resource: rustrakapi.ResourceProject, Action: rustrakapi.ActionDelete},
			}, []int32{createProject(t, projectName+"-reachable")})

			t.Cleanup(func() { deleteLeftBehind(t, projectName) })

			resource.ParallelTest(t, acctest.TestCase(t,
				resource.TestStep{
					Config: fmt.Sprintf(`
provider "rustrak" {
  token = %q
}

resource "rustrak_project" "test" {
  name                = %[2]q
  slug                = %[2]q
  deletion_protection = false
  %[3]s
}
`, limited, projectName, settings),
					ExpectError: acctest.ErrorPattern(`Unable to reach the new Rustrak project`),
				},
			))
		})
	}
}

// createProject creates a project outside the provider, deleted when the
// test ends, and returns its ID.
func createProject(t *testing.T, name string) int32 {
	t.Helper()

	project, err := acctest.Client(t).CreateProject(context.Background(), rustrakapi.CreateProject{Name: name})
	if err != nil {
		t.Fatalf("creating project %s: %s", name, err)
	}

	t.Cleanup(func() { _ = acctest.Client(t).DeleteProject(context.Background(), project.Id) })

	return project.Id
}

// deleteLeftBehind deletes the project with slug that the provider created
// but could not reach, and fails the test when there is none.
func deleteLeftBehind(t *testing.T, slug string) {
	t.Helper()

	ctx := context.Background()

	project, err := acctest.Client(t).FindProjectBySlug(ctx, slug)
	if err != nil {
		t.Errorf("looking up the project left behind: %s", err)
		return
	}

	if err := acctest.Client(t).DeleteProject(ctx, project.Id); err != nil {
		t.Errorf("deleting the project left behind: %s", err)
	}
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
			body:  `name = "valid"` + "\n" + `resolve_age_hours = 721`,
			error: "must be between 1 and 720",
		},
		"zero rate limit": {
			body:  `name = "valid"` + "\n" + `rate_limit_per_hour = 0`,
			error: "must be at least 1",
		},
		"blank sensitive field": {
			body:  `name = "valid"` + "\n" + `sensitive_fields = [""]`,
			error: "string length must be at least 1",
		},
		"safe field with whitespace": {
			body:  `name = "valid"` + "\n" + `safe_fields = [" plan"]`,
			error: "must not start or end with whitespace",
		},
		"scrubbing rules that are not JSON": {
			body:  `name = "valid"` + "\n" + `relay_pii_config = "{"`,
			error: "Invalid JSON String Value",
		},
		"scrubbing rules with a misspelled key": {
			body:  `name = "valid"` + "\n" + `relay_pii_config = jsonencode({ application = { "$string" = ["@email"] } })`,
			error: "must have no top-level keys other than applications, rules, vars",
		},
		"forward dsn without a project id": {
			body:  `name = "valid"` + "\n" + `forward_dsn = "https://key@sentry.example.com/"`,
			error: "must be a Sentry DSN",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			resource.ParallelTest(t, acctest.TestCase(t,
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
