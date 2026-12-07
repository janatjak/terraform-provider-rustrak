// SPDX-License-Identifier: MPL-2.0

package metricmonitor_test

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
)

const address = "rustrak_metric_monitor.test"

func monitorConfig(name, body string) string {
	return fmt.Sprintf(`
resource "rustrak_project" "test" {
  name                = %q
  deletion_protection = false
}

resource "rustrak_metric_monitor" "test" {
  project_id = rustrak_project.test.id
  %s
}
`, name, body)
}

func expectAttribute(attribute string, value knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(address, tfjsonpath.New(attribute), value)
}

func TestAccMetricMonitorResource(t *testing.T) {
	name := acctest.RandomName()

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: monitorConfig(name, `
  name           = "Slow checkout"
  metric_name    = "checkout.duration"
  metric_type    = "distribution"
  metric_unit    = "millisecond"
  aggregate      = "p95"
  query          = "route:/checkout"
  environment    = "production"
  window_minutes = 5
  comparison     = "above"
  threshold      = 500.5`),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("metric_unit", knownvalue.StringExact("millisecond")),
				expectAttribute("query", knownvalue.StringExact("route:/checkout")),
				expectAttribute("threshold", knownvalue.Float64Exact(500.5)),
				statecheck.ExpectIdentityValueMatchesState(address, tfjsonpath.New("id")),
				statecheck.ExpectIdentityValueMatchesState(address, tfjsonpath.New("project_id")),
			},
		},
		// Rustrak replaces a monitor whole: settings left out are cleared.
		resource.TestStep{
			Config: monitorConfig(name, `
  name           = "Few signups"
  metric_name    = "signups"
  metric_type    = "counter"
  aggregate      = "sum"
  window_minutes = 60
  comparison     = "below"
  threshold      = 1`),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("metric_unit", knownvalue.Null()),
				expectAttribute("query", knownvalue.Null()),
				expectAttribute("environment", knownvalue.Null()),
				expectAttribute("comparison", knownvalue.StringExact("below")),
			},
		},
		resource.TestStep{
			ResourceName:      address,
			ImportState:       true,
			ImportStateIdFunc: importID,
			ImportStateVerify: true,
		},
		resource.TestStep{
			ResourceName:    address,
			ImportState:     true,
			ImportStateKind: resource.ImportBlockWithResourceIdentity,
		},
	))
}

func TestAccMetricMonitorResource_disappears(t *testing.T) {
	name := acctest.RandomName()
	config := monitorConfig(name, `
  name           = "Errors"
  metric_name    = "errors"
  metric_type    = "counter"
  aggregate      = "per_minute"
  window_minutes = 10
  comparison     = "above"
  threshold      = 5`)

	var (
		projectID int32
		id        uuid.UUID
	)

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: config,
			Check:  storeIDs(&projectID, &id),
		},
		resource.TestStep{
			PreConfig: func() {
				if err := acctest.Client(t).DeleteMetricMonitor(context.Background(), projectID, id); err != nil {
					t.Fatalf("deleting the monitor out of band: %s", err)
				}
			},
			Config: config,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionCreate)},
			},
		},
	))
}

func TestAccMetricMonitorResource_validation(t *testing.T) {
	required := `
  name           = "x"
  window_minutes = 5
  comparison     = "above"
  threshold      = 1`

	tests := map[string]struct {
		body  string
		error string
	}{
		"percentile of a gauge": {
			body:  `metric_name = "queue.depth"` + "\n" + `metric_type = "gauge"` + "\n" + `aggregate = "p99"` + required,
			error: "A gauge takes sum, per_second, per_minute, min, max, avg, count",
		},
		"metric name with a colon": {
			body:  `metric_name = "http:requests"` + "\n" + `metric_type = "counter"` + "\n" + `aggregate = "sum"` + required,
			error: "must hold only letters, digits, _ and .",
		},
		"window Rustrak does not read": {
			body: `metric_name = "errors"` + "\n" + `metric_type = "counter"` + "\n" + `aggregate = "sum"` + `
  name           = "x"
  window_minutes = 7
  comparison     = "above"
  threshold      = 1`,
			error: "value must be one of",
		},
		"blank query": {
			body:  `metric_name = "errors"` + "\n" + `metric_type = "counter"` + "\n" + `aggregate = "sum"` + "\n" + `query = " "` + required,
			error: "must not be blank",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			resource.ParallelTest(t, acctest.TestCase(t,
				resource.TestStep{
					Config:      fmt.Sprintf("resource \"rustrak_metric_monitor\" \"test\" {\n  project_id = 1\n  %s\n}\n", tc.body),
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

	return res.Primary.Attributes["project_id"] + "/" + res.Primary.Attributes["id"], nil
}

// storeIDs saves the IDs the monitor is addressed by from state.
func storeIDs(projectID *int32, id *uuid.UUID) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		res, ok := state.RootModule().Resources[address]
		if !ok {
			return fmt.Errorf("%s not found in state", address)
		}

		project, err := strconv.ParseInt(res.Primary.Attributes["project_id"], 10, 32)
		if err != nil {
			return err
		}

		parsed, err := uuid.Parse(res.Primary.Attributes["id"])
		if err != nil {
			return err
		}

		*projectID, *id = int32(project), parsed

		return nil
	}
}
