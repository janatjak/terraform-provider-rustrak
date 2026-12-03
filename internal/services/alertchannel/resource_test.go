// SPDX-License-Identifier: MPL-2.0

package alertchannel_test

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
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

const address = "rustrak_alert_channel.test"

// secretMask is what Rustrak returns in place of every stored secret.
const secretMask = "****"

func expectAttribute(attributePath tfjsonpath.Path, value knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(address, attributePath, value)
}

func expectAction(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, action)},
	}
}

func webhookConfig(name, url, extra string) string {
	return fmt.Sprintf(`
resource "rustrak_alert_channel" "test" {
  name = %q

  webhook = {
    url = %q
    %s
  }
}
`, name, url, extra)
}

func TestAccAlertChannelResource_webhook(t *testing.T) {
	name := acctest.RandomName()

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: webhookConfig(name, "https://hooks.example.com/rustrak", `
    secret_wo  = "first-secret"
    headers_wo = { Authorization = "Bearer first" }`),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute(tfjsonpath.New("enabled"), knownvalue.Bool(true)),
				expectAttribute(tfjsonpath.New("webhook").AtMapKey("url"), knownvalue.StringExact("https://hooks.example.com/rustrak")),
				expectAttribute(tfjsonpath.New("webhook").AtMapKey("secret_wo"), knownvalue.Null()),
				expectAttribute(tfjsonpath.New("webhook").AtMapKey("headers_wo"), knownvalue.Null()),
				statecheck.ExpectIdentityValueMatchesState(address, tfjsonpath.New("id")),
			},
			Check: storedSecret(t, "secret", "first-secret"),
		},
		// Rotating the secret needs a new secrets_wo_version.
		resource.TestStep{
			Config: fmt.Sprintf(`
resource "rustrak_alert_channel" "test" {
  name               = "%s-renamed"
  enabled            = false
  secrets_wo_version = 2

  webhook = {
    url        = "https://hooks.example.com/other"
    secret_wo  = "second-secret"
    headers_wo = { Authorization = "Bearer second" }
  }
}
`, name),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute(tfjsonpath.New("name"), knownvalue.StringExact(name+"-renamed")),
				expectAttribute(tfjsonpath.New("enabled"), knownvalue.Bool(false)),
				expectAttribute(tfjsonpath.New("webhook").AtMapKey("url"), knownvalue.StringExact("https://hooks.example.com/other")),
			},
			Check: storedSecret(t, "secret", "second-secret"),
		},
		// Without a new secrets_wo_version, an update leaves the stored
		// secrets alone, even when the configuration no longer has them
		// (as after importing a channel).
		resource.TestStep{
			Config: fmt.Sprintf(`
resource "rustrak_alert_channel" "test" {
  name               = "%s-again"
  enabled            = false
  secrets_wo_version = 2

  webhook = {
    url = "https://hooks.example.com/other"
  }
}
`, name),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionUpdate),
			Check: resource.ComposeAggregateTestCheckFunc(
				storedSecret(t, "secret", "second-secret"),
				storedSecret(t, "headers", "Bearer second"),
			),
		},
		// A new secrets_wo_version sends the configuration's secrets: none,
		// so the stored ones are removed.
		resource.TestStep{
			Config: fmt.Sprintf(`
resource "rustrak_alert_channel" "test" {
  name               = "%s-again"
  enabled            = false
  secrets_wo_version = 3

  webhook = {
    url = "https://hooks.example.com/other"
  }
}
`, name),
			Check: resource.ComposeAggregateTestCheckFunc(
				storedSecret(t, "secret", ""),
				storedSecret(t, "headers", ""),
			),
		},
		resource.TestStep{
			ResourceName:            address,
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateVerifyIgnore: []string{"secrets_wo_version"},
		},
	))
}

func TestAccAlertChannelResource_kinds(t *testing.T) {
	name := acctest.RandomName()
	channel := func(body string) string {
		return fmt.Sprintf("resource \"rustrak_alert_channel\" \"test\" {\n  name = %q\n%s\n}\n", name, body)
	}

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: channel(`
  custom_webhook = {
    url      = "https://hooks.example.com/custom"
    template = "{\"alert\": \"{{ alert_id }}\"}"
  }`),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute(tfjsonpath.New("custom_webhook").AtMapKey("template"), knownvalue.StringExact(`{"alert": "{{ alert_id }}"}`)),
			},
		},
		// Another provider type replaces the channel.
		resource.TestStep{
			Config: channel(`
  email = {
    smtp_host        = "smtp.example.com"
    smtp_port        = 587
    smtp_username    = "rustrak"
    smtp_password_wo = "pw"
    from_address     = "alerts@example.com"
  }`),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionReplace),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute(tfjsonpath.New("email").AtMapKey("smtp_port"), knownvalue.Int64Exact(587)),
				expectAttribute(tfjsonpath.New("custom_webhook"), knownvalue.Null()),
			},
			Check: storedSecret(t, "smtp_password", "pw"),
		},
		resource.TestStep{
			Config: channel(`
  slack_webhook = {
    webhook_url = "https://hooks.slack.com/services/T000/B000/XXXX"
  }`),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionReplace),
		},
		// Both Slack methods are the same provider type: an in-place update.
		resource.TestStep{
			Config: channel(`
  slack_bot = {
    token_wo   = "xoxb-test"
    channel    = "#alerts"
    icon_emoji = ":rotating_light:"
  }`),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionUpdate),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute(tfjsonpath.New("slack_bot").AtMapKey("channel"), knownvalue.StringExact("#alerts")),
				expectAttribute(tfjsonpath.New("slack_webhook"), knownvalue.Null()),
			},
			Check: storedSecret(t, "token", "xoxb-test"),
		},
	))
}

// A token that may create and delete channels but not update them gets
// every setting back as the mask. The resource keeps the configured settings
// instead of storing the mask (a masked Slack method would turn a webhook
// into a bot), and an import needs a token that sees them.
func TestAccAlertChannelResource_withoutUpdatePermission(t *testing.T) {
	name := acctest.RandomName()
	restricted := acctest.RestrictedToken(t, []rustrakapi.Permission{
		{Resource: rustrakapi.ResourceIntegrations, Action: rustrakapi.ActionRead},
		{Resource: rustrakapi.ResourceIntegrations, Action: rustrakapi.ActionCreate},
		{Resource: rustrakapi.ResourceIntegrations, Action: rustrakapi.ActionDelete},
	}, nil)
	channel := func(body string) string {
		return fmt.Sprintf(`
provider "rustrak" {
  token = %q
}

resource "rustrak_alert_channel" "test" {
  name = %q
%s
}
`, restricted, name, body)
	}

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: channel(`
  webhook = {
    url = "https://hooks.example.com/rustrak"
  }`),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute(tfjsonpath.New("webhook").AtMapKey("url"), knownvalue.StringExact("https://hooks.example.com/rustrak")),
			},
		},
		resource.TestStep{
			Config: channel(`
  slack_webhook = {
    webhook_url = "https://hooks.slack.com/services/T000/B000/XXXX"
  }`),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute(tfjsonpath.New("slack_webhook").AtMapKey("webhook_url"),
					knownvalue.StringExact("https://hooks.slack.com/services/T000/B000/XXXX")),
				expectAttribute(tfjsonpath.New("slack_bot"), knownvalue.Null()),
			},
		},
		resource.TestStep{
			ResourceName: address,
			ImportState:  true,
			ExpectError:  acctest.ErrorPattern("integrations:update"),
		},
	))
}

func TestAccAlertChannelResource_disappears(t *testing.T) {
	name := acctest.RandomName()
	config := webhookConfig(name, "https://hooks.example.com/rustrak", "")

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: config,
		},
		resource.TestStep{
			PreConfig: func() {
				client := acctest.Client(t)

				channel, err := client.FindAlertChannelByName(context.Background(), name)
				if err != nil {
					t.Fatal(err)
				}

				if err := client.DeleteAlertChannel(context.Background(), channel.Id); err != nil {
					t.Fatalf("deleting the channel out of band: %s", err)
				}
			},
			Config:           config,
			ConfigPlanChecks: expectAction(plancheck.ResourceActionCreate),
		},
	))
}

func TestAccAlertChannelResource_nameConflict(t *testing.T) {
	name := acctest.RandomName()

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: fmt.Sprintf(`
resource "rustrak_alert_channel" "first" {
  name    = %[1]q
  webhook = {}
}

resource "rustrak_alert_channel" "test" {
  name    = %[1]q
  webhook = {}

  depends_on = [rustrak_alert_channel.first]
}
`, name),
			ExpectError: acctest.ErrorPattern("Another alert channel already uses this"),
		},
	))
}

func TestAccAlertChannelResource_validation(t *testing.T) {
	tests := map[string]struct {
		body  string
		error string
	}{
		"no kind": {
			body:  ``,
			error: "Missing Attribute Configuration",
		},
		"two kinds": {
			body:  `webhook = {}` + "\n" + `email = {}`,
			error: "Invalid Attribute Combination",
		},
		"slack webhook outside slack": {
			body:  `slack_webhook = { webhook_url = "https://example.com/hook" }`,
			error: "must be an https://hooks.slack.com/ URL",
		},
		"slack bot token of another kind": {
			body:  `slack_bot = { token_wo = "xoxp-user-token", channel = "#alerts" }`,
			error: "must start with xoxb-",
		},
		"webhook url without scheme": {
			body:  `webhook = { url = "example.com" }`,
			error: "must be an http:// or https:// URL",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			resource.ParallelTest(t, acctest.TestCase(t,
				resource.TestStep{
					Config:      fmt.Sprintf("resource \"rustrak_alert_channel\" \"test\" {\n  name = \"x\"\n  %s\n}\n", tc.body),
					PlanOnly:    true,
					ExpectError: acctest.ErrorPattern(tc.error),
				},
			))
		})
	}
}

// storedSecret checks through the API whether the channel holds a secret
// under key. Rustrak never returns a secret, only the mask, so the value
// itself cannot be compared. An empty want means the secret must be cleared.
func storedSecret(t *testing.T, key, want string) resource.TestCheckFunc {
	t.Helper()

	return func(state *terraform.State) error {
		id, err := channelID(state)
		if err != nil {
			return err
		}

		channel, err := acctest.Client(t).GetAlertChannel(context.Background(), id)
		if err != nil {
			return err
		}

		stored := isStored(channel.Credentials[key])

		switch {
		case want == "" && stored:
			return fmt.Errorf("credentials.%s = %v, want it cleared", key, channel.Credentials[key])

		case want != "" && !stored:
			return fmt.Errorf("credentials.%s = %v, want the mask of a stored secret", key, channel.Credentials[key])
		}

		return nil
	}
}

// isStored reports whether a credential holds a masked secret: a string
// secret, or headers whose values are masked.
func isStored(value any) bool {
	switch typed := value.(type) {
	case string:
		return typed == secretMask

	case map[string]any:
		return len(typed) > 0
	}

	return false
}

func channelID(state *terraform.State) (int32, error) {
	res, ok := state.RootModule().Resources[address]
	if !ok {
		return 0, fmt.Errorf("%s not found in state", address)
	}

	id, err := strconv.ParseInt(res.Primary.Attributes["id"], 10, 32)

	return int32(id), err
}
