// SPDX-License-Identifier: MPL-2.0

package alertrule_test

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
)

const address = "rustrak_alert_rule.test"

// fixtures returns a project and one alert channel of each routing kind.
func fixtures(name string) string {
	return fmt.Sprintf(`
resource "rustrak_project" "test" {
  name                = %[1]q
  deletion_protection = false
}

resource "rustrak_alert_channel" "mail" {
  name  = "%[1]s-mail"
  email = { smtp_host = "smtp.example.com" }
}

resource "rustrak_alert_channel" "slack" {
  name      = "%[1]s-slack"
  slack_bot = { token_wo = "xoxb-test" }
}

resource "rustrak_alert_channel" "hook" {
  name    = "%[1]s-hook"
  webhook = { url = "https://hooks.example.com/rustrak" }
}
`, name)
}

func expectAttribute(attribute string, value knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(address, tfjsonpath.New(attribute), value)
}

// ruleWithFilters is a rule with every filter and every kind of routing.
func ruleWithFilters(name, issueType string) string {
	return fixtures(name) + fmt.Sprintf(`
resource "rustrak_alert_rule" "test" {
  project_id       = rustrak_project.test.id
  name             = "New errors"
  alert_types      = ["new_issue"]
  min_level        = "error"
  environments     = ["production", "staging"]
  min_events       = 3
  cooldown_minutes = 30
  issue_type       = %s

  channels = [
    {
      channel_id = rustrak_alert_channel.mail.id
      email      = { recipients = ["ops@example.com", "dev@example.com"] }
    },
    {
      channel_id = rustrak_alert_channel.slack.id
      slack      = { channel = "#api", icon_emoji = ":fire:" }
    },
    {
      channel_id = rustrak_alert_channel.hook.id
      webhook    = { extra_headers = { "X-Team" = "api" } }
    },
  ]
}
`, issueType)
}

func TestAccAlertRuleResource(t *testing.T) {
	name := acctest.RandomName()

	resource.ParallelTest(t, acctest.TestCase(t,
		// A rule with filters and every kind of routing.
		resource.TestStep{
			Config: ruleWithFilters(name, `{ value = "error" }`),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("enabled", knownvalue.Bool(true)),
				expectAttribute("min_level", knownvalue.StringExact("error")),
				expectAttribute("min_events", knownvalue.Int64Exact(3)),
				expectAttribute("environments", knownvalue.SetSizeExact(2)),
				expectAttribute("channels", knownvalue.SetSizeExact(3)),
				expectAttribute("issue_type", knownvalue.ObjectExact(map[string]knownvalue.Check{
					"value":   knownvalue.StringExact("error"),
					"include": knownvalue.Bool(true),
				})),
				statecheck.ExpectIdentityValueMatchesState(address, tfjsonpath.New("id")),
				statecheck.ExpectIdentityValueMatchesState(address, tfjsonpath.New("project_id")),
			},
		},
		// Every type but uptime issues.
		resource.TestStep{
			Config: ruleWithFilters(name, `{ value = "uptime_domain_failure", include = false }`),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("issue_type", knownvalue.ObjectExact(map[string]knownvalue.Check{
					"value":   knownvalue.StringExact("uptime_domain_failure"),
					"include": knownvalue.Bool(false),
				})),
			},
		},
		// Clearing the filters and most channels, and disabling the rule, is
		// an in-place update.
		resource.TestStep{
			Config: fixtures(name) + `
resource "rustrak_alert_rule" "test" {
  project_id = rustrak_project.test.id
  name        = "Regressions"
  alert_types = ["regression"]
  enabled     = false

  channels = [
    { channel_id = rustrak_alert_channel.hook.id },
  ]
}
`,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("alert_types", knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact("regression")})),
				expectAttribute("enabled", knownvalue.Bool(false)),
				expectAttribute("min_level", knownvalue.Null()),
				expectAttribute("min_events", knownvalue.Null()),
				expectAttribute("issue_type", knownvalue.Null()),
				expectAttribute("environments", knownvalue.SetSizeExact(0)),
				expectAttribute("cooldown_minutes", knownvalue.Int64Exact(0)),
				expectAttribute("channels", knownvalue.SetSizeExact(1)),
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

func TestAccAlertRuleResource_createDisabled(t *testing.T) {
	name := acctest.RandomName()

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: fixtures(name) + `
resource "rustrak_alert_rule" "test" {
  project_id = rustrak_project.test.id
  name        = "Feedback"
  alert_types = ["new_feedback"]
  enabled     = false
}
`,
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("enabled", knownvalue.Bool(false)),
				expectAttribute("channels", knownvalue.SetSizeExact(0)),
			},
		},
	))
}

// A rule with several triggers, among them those Rustrak 0.39 and 0.40
// added, changes them in place.
func TestAccAlertRuleResource_triggers(t *testing.T) {
	name := acctest.RandomName()

	config := func(alertTypes string) string {
		return fixtures(name) + fmt.Sprintf(`
resource "rustrak_alert_rule" "test" {
  project_id       = rustrak_project.test.id
  name             = "Every event"
  alert_types      = %s
  cooldown_minutes = 30
}
`, alertTypes)
	}

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: config(`["new_event"]`),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("alert_types", knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact("new_event")})),
				expectAttribute("cooldown_minutes", knownvalue.Int64Exact(30)),
			},
		},
		resource.TestStep{
			Config: config(`["resolved", "escalating", "new_event"]`),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("alert_types", knownvalue.SetExact([]knownvalue.Check{
					knownvalue.StringExact("escalating"),
					knownvalue.StringExact("new_event"),
					knownvalue.StringExact("resolved"),
				})),
			},
		},
		resource.TestStep{
			ResourceName:      address,
			ImportState:       true,
			ImportStateIdFunc: importID,
			ImportStateVerify: true,
		},
	))
}

func TestAccAlertRuleResource_disappears(t *testing.T) {
	config := fixtures(acctest.RandomName()) + `
resource "rustrak_alert_rule" "test" {
  project_id = rustrak_project.test.id
  name        = "New errors"
  alert_types = ["new_issue"]
}
`

	var projectID, ruleID int32

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: config,
			Check:  storeIDs(&projectID, &ruleID),
		},
		resource.TestStep{
			PreConfig: func() {
				if err := acctest.Client(t).DeleteAlertRule(context.Background(), projectID, ruleID); err != nil {
					t.Fatalf("deleting the rule out of band: %s", err)
				}
			},
			Config: config,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionCreate)},
			},
		},
	))
}

func TestAccAlertRuleResource_validation(t *testing.T) {
	tests := map[string]struct {
		body  string
		error string
	}{
		"unknown alert type": {
			body:  `alert_types = ["unmute"]`,
			error: "value must be one of",
		},
		"no alert type": {
			body:  `alert_types = []`,
			error: "set must contain at least 1 elements",
		},
		// Provider 0.2.0 and earlier took a single trigger.
		"alert_type": {
			body:  `alert_type = "new_issue"`,
			error: "Unsupported argument",
		},
		"two routings in one channel": {
			body:  `alert_types = ["new_issue"]` + "\n" + `channels = [{ channel_id = 1, email = { recipients = ["a@example.com"] }, webhook = { url = "https://example.com" } }]`,
			error: "Invalid Attribute Combination",
		},
		"empty slack routing": {
			body:  `alert_types = ["new_issue"]` + "\n" + `channels = [{ channel_id = 1, slack = {} }]`,
			error: "Invalid Attribute Combination",
		},
		"channel id beyond int32": {
			body:  `alert_types = ["new_issue"]` + "\n" + `channels = [{ channel_id = 4294967297 }]`,
			error: "must be between 1 and 2147483647",
		},
		"recipient without at sign": {
			body:  `alert_types = ["new_issue"]` + "\n" + `channels = [{ channel_id = 1, email = { recipients = ["ops"] } }]`,
			error: "must be an email address",
		},
		// Rustrak keeps only the first entry of a channel and drops the rest.
		"channel listed twice": {
			body: `alert_types = ["new_issue"]` + "\n" + `channels = [` +
				`{ channel_id = 1, webhook = { url = "https://a.example.com" } }, ` +
				`{ channel_id = 1, webhook = { url = "https://b.example.com" } }]`,
			error: "Channel 1 is listed more than once",
		},
		// An empty map would be sent as no routing at all.
		"empty extra headers": {
			body:  `alert_types = ["new_issue"]` + "\n" + `channels = [{ channel_id = 1, webhook = { extra_headers = {} } }]`,
			error: "map must contain at least 1 elements",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			resource.ParallelTest(t, acctest.TestCase(t,
				resource.TestStep{
					Config: fmt.Sprintf(
						"resource \"rustrak_alert_rule\" \"test\" {\n  project_id = 1\n  name = \"x\"\n  %s\n}\n", tc.body),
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

// storeIDs saves the rule's project and rule IDs from state.
func storeIDs(projectID, ruleID *int32) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		res, ok := state.RootModule().Resources[address]
		if !ok {
			return fmt.Errorf("%s not found in state", address)
		}

		project, err := strconv.ParseInt(res.Primary.Attributes["project_id"], 10, 32)
		if err != nil {
			return err
		}

		rule, err := strconv.ParseInt(res.Primary.Attributes["id"], 10, 32)
		if err != nil {
			return err
		}

		*projectID, *ruleID = int32(project), int32(rule)

		return nil
	}
}
