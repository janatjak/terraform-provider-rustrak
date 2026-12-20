// SPDX-License-Identifier: MPL-2.0

package uptimemonitor_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/oapi-codegen/nullable"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

const address = "rustrak_uptime_monitor.test"

// The monitors check the test server itself, as it sees itself from inside
// its container: the tests never send requests to anyone else. The two URLs
// are different origins.
const (
	checkURL      = "http://localhost:8080/health/ready"
	otherCheckURL = "http://127.0.0.1:8080/health/ready"
)

func monitorConfig(name, body string) string {
	return fmt.Sprintf(`
resource "rustrak_project" "test" {
  name                = %q
  deletion_protection = false
}

resource "rustrak_uptime_monitor" "test" {
  project_id = rustrak_project.test.id
  %s
}
`, name, body)
}

func expectAttribute(attributePath string, value knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(address, tfjsonpath.New(attributePath), value)
}

func expectAction(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, action)},
	}
}

func TestAccUptimeMonitorResource(t *testing.T) {
	name := acctest.RandomName()

	resource.ParallelTest(t, acctest.TestCase(t,
		// Every default.
		resource.TestStep{
			Config: monitorConfig(name, fmt.Sprintf(`
  name             = "API"
  url              = %q
  interval_seconds = 3600
  timeout_ms       = 5000`, checkURL)),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("environment", knownvalue.StringExact("production")),
				expectAttribute("method", knownvalue.StringExact("GET")),
				expectAttribute("body", knownvalue.Null()),
				expectAttribute("downtime_threshold", knownvalue.Int64Exact(3)),
				expectAttribute("recovery_threshold", knownvalue.Int64Exact(1)),
				expectAttribute("trace_sampling", knownvalue.Bool(false)),
				expectAttribute("enabled", knownvalue.Bool(true)),
				statecheck.ExpectIdentityValueMatchesState(address, tfjsonpath.New("id")),
			},
			Check: expectStoredHeaders(t),
		},
		// Changing every setting and adding headers is in place.
		resource.TestStep{
			Config: monitorConfig(name, fmt.Sprintf(`
  name               = "Public API"
  environment        = "staging"
  url                = %q
  method             = "POST"
  body               = "ping"
  interval_seconds   = 300
  timeout_ms         = 2000
  downtime_threshold = 2
  recovery_threshold = 4
  trace_sampling     = true
  enabled            = false
  headers_wo         = { "X-Token" = "secret", "Accept" = "text/plain" }
  headers_wo_version = 1`, checkURL)),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("name", knownvalue.StringExact("Public API")),
				expectAttribute("environment", knownvalue.StringExact("staging")),
				expectAttribute("method", knownvalue.StringExact("POST")),
				expectAttribute("body", knownvalue.StringExact("ping")),
				expectAttribute("interval_seconds", knownvalue.Int64Exact(300)),
				expectAttribute("timeout_ms", knownvalue.Int64Exact(2000)),
				expectAttribute("downtime_threshold", knownvalue.Int64Exact(2)),
				expectAttribute("recovery_threshold", knownvalue.Int64Exact(4)),
				expectAttribute("trace_sampling", knownvalue.Bool(true)),
				expectAttribute("enabled", knownvalue.Bool(false)),
				expectAttribute("headers_wo", knownvalue.Null()),
			},
			Check: expectStoredHeaders(t, "Accept", "X-Token"),
		},
		// Moving to another origin sends the headers again, as Rustrak
		// requires, without a new version. Removing the body and the method
		// restores the defaults.
		resource.TestStep{
			Config: monitorConfig(name, fmt.Sprintf(`
  name               = "Public API"
  environment        = "staging"
  url                = %q
  interval_seconds   = 300
  timeout_ms         = 2000
  enabled            = false
  headers_wo         = { "X-Token" = "secret", "Accept" = "text/plain" }
  headers_wo_version = 1`, otherCheckURL)),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("url", knownvalue.StringExact(otherCheckURL)),
				expectAttribute("method", knownvalue.StringExact("GET")),
				expectAttribute("body", knownvalue.Null()),
				expectAttribute("downtime_threshold", knownvalue.Int64Exact(3)),
				expectAttribute("trace_sampling", knownvalue.Bool(false)),
			},
			Check: expectStoredHeaders(t, "Accept", "X-Token"),
		},
		// Headers deleted from the configuration stay until the version
		// changes.
		resource.TestStep{
			Config: monitorConfig(name, fmt.Sprintf(`
  name               = "Public API"
  environment        = "staging"
  url                = %q
  interval_seconds   = 300
  timeout_ms         = 2000
  headers_wo_version = 1`, otherCheckURL)),
			Check: expectStoredHeaders(t, "Accept", "X-Token"),
		},
		resource.TestStep{
			Config: monitorConfig(name, fmt.Sprintf(`
  name               = "Public API"
  environment        = "staging"
  url                = %q
  interval_seconds   = 300
  timeout_ms         = 2000
  headers_wo_version = 2`, otherCheckURL)),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("enabled", knownvalue.Bool(true)),
			},
			Check: expectStoredHeaders(t),
		},
		// An imported monitor has no headers_wo_version, so an import block
		// plans no change only for a configuration without one.
		resource.TestStep{
			Config: monitorConfig(name, fmt.Sprintf(`
  name             = "Public API"
  environment      = "staging"
  url              = %q
  interval_seconds = 300
  timeout_ms       = 2000`, otherCheckURL)),
			Check: expectStoredHeaders(t),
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

func TestAccUptimeMonitorResource_createDisabled(t *testing.T) {
	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: monitorConfig(acctest.RandomName(), fmt.Sprintf(`
  name             = "Paused"
  url              = %q
  interval_seconds = 3600
  timeout_ms       = 5000
  enabled          = false
  headers_wo       = { "Authorization" = "Bearer secret" }`, checkURL)),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("enabled", knownvalue.Bool(false)),
			},
			Check: expectStoredHeaders(t, "Authorization"),
		},
	))
}

// Rustrak counts the characters of a name and an environment, not their
// bytes.
func TestAccUptimeMonitorResource_multibyteNames(t *testing.T) {
	name := strings.Repeat("č", 128)
	environment := strings.Repeat("ř", 64)

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: monitorConfig(acctest.RandomName(), fmt.Sprintf(`
  name             = %q
  environment      = %q
  url              = %q
  interval_seconds = 3600
  timeout_ms       = 5000
  enabled          = false`, name, environment, checkURL)),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("name", knownvalue.StringExact(name)),
				expectAttribute("environment", knownvalue.StringExact(environment)),
			},
		},
	))
}

// An assertion is stored as Rustrak parses it, with its keys in another
// order and the defaults of a json_path check filled in: neither the next
// plan nor an import may see that as a change. Leaving it out of the
// configuration removes it.
func TestAccUptimeMonitorResource_assertion(t *testing.T) {
	name := acctest.RandomName()
	config := func(assertion string) string {
		return monitorConfig(name, fmt.Sprintf(`
  name             = "API"
  url              = %q
  interval_seconds = 3600
  timeout_ms       = 5000
  enabled          = false
  %s`, checkURL, assertion))
	}
	assertion := func(status int) string {
		return fmt.Sprintf(`assertion = jsonencode({
    root = {
      op = "and"
      children = [
        { op = "status_code_check", value = %d, operator = { cmp = "equals" } },
        { op = "json_path", value = "$.status" },
      ]
    }
  })`, status)
	}

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: config(assertion(200)),
			Check:  expectStoredAssertion(t, `"value":200`),
		},
		resource.TestStep{
			ResourceName:    address,
			ImportState:     true,
			ImportStateKind: resource.ImportBlockWithResourceIdentity,
		},
		resource.TestStep{
			Config: config(assertion(204)),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
			},
			Check: expectStoredAssertion(t, `"value":204`),
		},
		resource.TestStep{
			Config: config(""),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("assertion", knownvalue.Null()),
			},
			Check: expectStoredAssertion(t, ""),
		},
	))
}

func TestAccUptimeMonitorResource_disappears(t *testing.T) {
	config := monitorConfig(acctest.RandomName(), fmt.Sprintf(`
  name             = "Gone"
  url              = %q
  interval_seconds = 3600
  timeout_ms       = 5000`, checkURL))

	var projectID int32

	var id uuid.UUID

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: config,
			Check:  storeIDs(&projectID, &id),
		},
		resource.TestStep{
			PreConfig: func() {
				if err := acctest.Client(t).DeleteUptimeMonitor(context.Background(), projectID, id); err != nil {
					t.Fatalf("deleting the monitor out of band: %s", err)
				}
			},
			Config:           config,
			ConfigPlanChecks: expectAction(plancheck.ResourceActionCreate),
		},
	))
}

func TestAccUptimeMonitorResource_validation(t *testing.T) {
	required := `name = "x"` + "\n" + `interval_seconds = 60` + "\n" + `timeout_ms = 5000` + "\n"

	tests := map[string]struct {
		body  string
		error string
	}{
		"ftp URL": {
			body:  required + `url = "ftp://example.com/"`,
			error: "The URL must be an http:// or https:// URL",
		},
		"credentials in the URL": {
			body:  required + `url = "https://user:pass@example.com/"`,
			error: "The URL must not contain credentials",
		},
		"interval Sentry does not offer": {
			body:  `name = "x"` + "\n" + `url = "https://example.com/"` + "\n" + `interval_seconds = 90` + "\n" + `timeout_ms = 5000`,
			error: "value must be one of",
		},
		"timeout too short": {
			body:  `name = "x"` + "\n" + `url = "https://example.com/"` + "\n" + `interval_seconds = 60` + "\n" + `timeout_ms = 500`,
			error: "must be between 1000 and 60000",
		},
		"name with surrounding whitespace": {
			body:  `url = "https://example.com/"` + "\n" + `interval_seconds = 60` + "\n" + `timeout_ms = 5000` + "\n" + `name = " API"`,
			error: "must not start or end with whitespace",
		},
		"reserved header": {
			body:  required + `url = "https://example.com/"` + "\n" + `headers_wo = { "Host" = "example.org" }`,
			error: "value must be none of",
		},
		"connection header": {
			body:  required + `url = "https://example.com/"` + "\n" + `headers_wo = { "Connection" = "close" }`,
			error: "value must be none of",
		},
		"invalid header name": {
			body:  required + `url = "https://example.com/"` + "\n" + `headers_wo = { "X Token" = "secret" }`,
			error: "must be a valid HTTP header name",
		},
		"empty body": {
			body:  required + `url = "https://example.com/"` + "\n" + `body = ""`,
			error: "string length must be at least 1",
		},
		"request too large": {
			body:  required + `url = "https://example.com/"` + "\n" + `body = "` + strings.Repeat("a", 1000) + `"`,
			error: "Rustrak accepts at most 1000",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			resource.ParallelTest(t, acctest.TestCase(t,
				resource.TestStep{
					Config:      fmt.Sprintf("resource \"rustrak_uptime_monitor\" \"test\" {\n  project_id = 1\n  %s\n}\n", tc.body),
					PlanOnly:    true,
					ExpectError: acctest.ErrorPattern(tc.error),
				},
			))
		})
	}
}

// expectStoredHeaders checks the names of the headers Rustrak stores; it
// never returns their values.
func expectStoredHeaders(t *testing.T, names ...string) resource.TestCheckFunc {
	t.Helper()

	return func(state *terraform.State) error {
		var (
			projectID int32
			id        uuid.UUID
		)

		if err := storeIDs(&projectID, &id)(state); err != nil {
			return err
		}

		monitor, err := acctest.Client(t).GetUptimeMonitor(context.Background(), projectID, id)
		if err != nil {
			return err
		}

		stored := make([]string, 0, len(monitor.Config.Headers))
		for _, header := range monitor.Config.Headers {
			stored = append(stored, fmt.Sprint(header[0]))
		}

		slices.Sort(stored)

		if !slices.Equal(stored, names) {
			return fmt.Errorf("stored headers = %v, want %v", stored, names)
		}

		return nil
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

		*projectID = int32(project)
		*id, err = uuid.Parse(res.Primary.Attributes["id"])

		return err
	}
}

// expectStoredAssertion checks the assertion Rustrak stored: one whose JSON
// contains want, or none when want is empty.
func expectStoredAssertion(t *testing.T, want string) resource.TestCheckFunc {
	t.Helper()

	return func(state *terraform.State) error {
		var (
			projectID int32
			id        uuid.UUID
		)

		if err := storeIDs(&projectID, &id)(state); err != nil {
			return err
		}

		monitor, err := acctest.Client(t).GetUptimeMonitor(context.Background(), projectID, id)
		if err != nil {
			return err
		}

		stored, err := assertionText(monitor.Config.Assertion)
		if err != nil {
			return err
		}

		switch {
		case want == "" && stored != "":
			return fmt.Errorf("stored assertion = %s, want none", stored)
		case want != "" && !strings.Contains(stored, want):
			return fmt.Errorf("stored assertion = %q, want one containing %s", stored, want)
		}

		return nil
	}
}

func assertionText(stored nullable.Nullable[rustrakapi.Assertion]) (string, error) {
	assertion, err := stored.Get()
	if err != nil {
		return "", nil //nolint:nilerr // Null or left out: no assertion.
	}

	text, err := json.Marshal(assertion)

	return string(text), err
}
