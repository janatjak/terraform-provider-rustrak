// SPDX-License-Identifier: MPL-2.0

package cronmonitor_test

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
)

const address = "rustrak_cron_monitor.test"

func projectConfig(name string) string {
	return fmt.Sprintf(`
resource "rustrak_project" "test" {
  name                = %q
  deletion_protection = false
}
`, name)
}

func monitorConfig(name, body string) string {
	return projectConfig(name) + fmt.Sprintf(`
resource "rustrak_cron_monitor" "test" {
  project_id = rustrak_project.test.id
  %s
}
`, body)
}

func expectAttribute(attributePath tfjsonpath.Path, value knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(address, attributePath, value)
}

func expectAction(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, action)},
	}
}

func TestAccMonitorResource(t *testing.T) {
	name := acctest.RandomName()

	resource.ParallelTest(t, acctest.TestCase(t,
		// A crontab monitor with every default; the slug comes from the name.
		resource.TestStep{
			Config: monitorConfig(name, `
  name    = "Nightly backup"
  crontab = "0 3 * * *"`),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute(tfjsonpath.New("slug"), knownvalue.StringExact("nightly-backup")),
				expectAttribute(tfjsonpath.New("timezone"), knownvalue.StringExact("UTC")),
				expectAttribute(tfjsonpath.New("checkin_margin_minutes"), knownvalue.Int64Exact(1)),
				expectAttribute(tfjsonpath.New("max_runtime_minutes"), knownvalue.Int64Exact(30)),
				expectAttribute(tfjsonpath.New("failure_issue_threshold"), knownvalue.Int64Exact(1)),
				expectAttribute(tfjsonpath.New("muted"), knownvalue.Bool(false)),
				statecheck.ExpectIdentityValueMatchesState(address, tfjsonpath.New("slug")),
			},
		},
		// Switching to an interval and changing every setting is in place.
		resource.TestStep{
			Config: monitorConfig(name, `
  name                    = "Backup"
  interval                = { value = 6, unit = "hour" }
  timezone                = "Europe/Prague"
  checkin_margin_minutes  = 5
  max_runtime_minutes     = 120
  failure_issue_threshold = 2
  recovery_threshold      = 3
  muted                   = true`),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute(tfjsonpath.New("slug"), knownvalue.StringExact("nightly-backup")),
				expectAttribute(tfjsonpath.New("crontab"), knownvalue.Null()),
				expectAttribute(tfjsonpath.New("interval").AtMapKey("unit"), knownvalue.StringExact("hour")),
				expectAttribute(tfjsonpath.New("timezone"), knownvalue.StringExact("Europe/Prague")),
				expectAttribute(tfjsonpath.New("max_runtime_minutes"), knownvalue.Int64Exact(120)),
				expectAttribute(tfjsonpath.New("recovery_threshold"), knownvalue.Int64Exact(3)),
				expectAttribute(tfjsonpath.New("muted"), knownvalue.Bool(true)),
			},
		},
		// Removing the settings restores the defaults.
		resource.TestStep{
			Config: monitorConfig(name, `
  name    = "Backup"
  crontab = "@daily"`),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute(tfjsonpath.New("interval"), knownvalue.Null()),
				expectAttribute(tfjsonpath.New("timezone"), knownvalue.StringExact("UTC")),
				expectAttribute(tfjsonpath.New("checkin_margin_minutes"), knownvalue.Int64Exact(1)),
				expectAttribute(tfjsonpath.New("max_runtime_minutes"), knownvalue.Int64Exact(30)),
				expectAttribute(tfjsonpath.New("recovery_threshold"), knownvalue.Int64Exact(1)),
				expectAttribute(tfjsonpath.New("muted"), knownvalue.Bool(false)),
			},
		},
		resource.TestStep{
			ResourceName:      address,
			ImportState:       true,
			ImportStateIdFunc: importID,
			ImportStateVerify: true,
			// The import ID is not the id attribute.
			ImportStateVerifyIdentifierAttribute: "slug",
		},
		resource.TestStep{
			ResourceName:    address,
			ImportState:     true,
			ImportStateKind: resource.ImportBlockWithResourceIdentity,
		},
		// A new slug replaces the monitor.
		resource.TestStep{
			Config: monitorConfig(name, `
  name    = "Backup"
  slug    = "backup_v2"
  crontab = "@daily"`),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionReplace),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute(tfjsonpath.New("slug"), knownvalue.StringExact("backup_v2")),
			},
		},
	))
}

func TestAccMonitorResource_createMuted(t *testing.T) {
	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: monitorConfig(acctest.RandomName(), `
  name     = "Report"
  interval = { value = 1, unit = "day" }
  muted    = true`),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute(tfjsonpath.New("muted"), knownvalue.Bool(true)),
			},
		},
	))
}

func TestAccMonitorResource_disappears(t *testing.T) {
	config := monitorConfig(acctest.RandomName(), `
  name    = "Cleanup"
  crontab = "*/5 * * * *"`)

	var projectID int32

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: config,
			Check:  storeProjectID(&projectID),
		},
		resource.TestStep{
			PreConfig: func() {
				if err := acctest.Client(t).DeleteMonitor(context.Background(), projectID, "cleanup"); err != nil {
					t.Fatalf("deleting the monitor out of band: %s", err)
				}
			},
			Config:           config,
			ConfigPlanChecks: expectAction(plancheck.ResourceActionCreate),
		},
	))
}

func TestAccMonitorResource_serverValidation(t *testing.T) {
	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: monitorConfig(acctest.RandomName(), `
  name    = "Broken"
  crontab = "every night"`),
			ExpectError: acctest.ErrorPattern("Invalid monitor config"),
		},
	))
}

// The slug may already be taken by a monitor that a job's check-in with
// monitor_config created, so the error suggests importing it.
func TestAccMonitorResource_slugConflict(t *testing.T) {
	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: projectConfig(acctest.RandomName()) + `
resource "rustrak_cron_monitor" "first" {
  project_id = rustrak_project.test.id
  name       = "Nightly backup"
  slug       = "nightly-backup"
  crontab    = "@daily"
}

resource "rustrak_cron_monitor" "test" {
  project_id = rustrak_project.test.id
  name       = "Nightly backup again"
  slug       = "nightly-backup"
  crontab    = "@daily"

  depends_on = [rustrak_cron_monitor.first]
}
`,
			ExpectError: acctest.ErrorPattern("to manage that monitor, import it"),
		},
	))
}

// Rustrak counts the characters of a name, not its bytes, and stores a
// slug with repeated underscores as it is, as SDK check-ins create them.
func TestAccMonitorResource_multibyteNameAndSlug(t *testing.T) {
	name := strings.Repeat("č", 128)

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: monitorConfig(acctest.RandomName(), fmt.Sprintf(`
  name    = %q
  slug    = "nightly__backup"
  crontab = "@daily"`, name)),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute(tfjsonpath.New("name"), knownvalue.StringExact(name)),
				expectAttribute(tfjsonpath.New("slug"), knownvalue.StringExact("nightly__backup")),
			},
		},
	))
}

func TestAccMonitorResource_validation(t *testing.T) {
	tests := map[string]struct {
		body  string
		error string
	}{
		"no schedule": {
			body:  `name = "x"`,
			error: "Missing Attribute Configuration",
		},
		"two schedules": {
			body:  `name = "x"` + "\n" + `crontab = "@daily"` + "\n" + `interval = { value = 1, unit = "day" }`,
			error: "Invalid Attribute Combination",
		},
		"slug with uppercase": {
			body:  `name = "x"` + "\n" + `slug = "Backup"` + "\n" + `crontab = "@daily"`,
			error: "must contain only lowercase letters, digits, hyphens and underscores",
		},
		"name with surrounding whitespace": {
			body:  `name = " x"` + "\n" + `crontab = "@daily"`,
			error: "must not start or end with whitespace",
		},
		"slug with two hyphens in a row": {
			body:  `name = "x"` + "\n" + `slug = "nightly--backup"` + "\n" + `crontab = "@daily"`,
			error: "with no two hyphens in a row",
		},
		"slug ending with an underscore": {
			body:  `name = "x"` + "\n" + `slug = "backup_"` + "\n" + `crontab = "@daily"`,
			error: "start and end with a letter or digit",
		},
		"unknown interval unit": {
			body:  `name = "x"` + "\n" + `interval = { value = 1, unit = "second" }`,
			error: "value must be one of",
		},
		"zero threshold": {
			body:  `name = "x"` + "\n" + `crontab = "@daily"` + "\n" + `failure_issue_threshold = 0`,
			error: "must be between 1 and 720",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			resource.ParallelTest(t, acctest.TestCase(t,
				resource.TestStep{
					Config:      fmt.Sprintf("resource \"rustrak_cron_monitor\" \"test\" {\n  project_id = 1\n  %s\n}\n", tc.body),
					PlanOnly:    true,
					ExpectError: acctest.ErrorPattern(tc.error),
				},
			))
		})
	}
}

func importID(state *terraform.State) (string, error) {
	res, ok := state.RootModule().Resources[address]
	if !ok {
		return "", fmt.Errorf("%s not found in state", address)
	}

	return res.Primary.Attributes["project_id"] + "/" + res.Primary.Attributes["slug"], nil
}

// storeProjectID saves the monitor's project ID from state.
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
