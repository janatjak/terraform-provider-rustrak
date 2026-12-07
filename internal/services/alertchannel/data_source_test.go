// SPDX-License-Identifier: MPL-2.0

package alertchannel_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

func TestAccAlertChannelDataSource(t *testing.T) {
	name := acctest.RandomName()

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: webhookConfig(name, "https://hooks.example.com/rustrak", "") + `
data "rustrak_alert_channel" "by_name" {
  name = rustrak_alert_channel.test.name
}

data "rustrak_alert_channel" "by_id" {
  id = rustrak_alert_channel.test.id
}
`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.CompareValuePairs(address, tfjsonpath.New("id"),
					"data.rustrak_alert_channel.by_name", tfjsonpath.New("id"), compare.ValuesSame()),
				statecheck.ExpectKnownValue("data.rustrak_alert_channel.by_id", tfjsonpath.New("name"),
					knownvalue.StringExact(name)),
				statecheck.ExpectKnownValue("data.rustrak_alert_channel.by_id", tfjsonpath.New("type"),
					knownvalue.StringExact("webhook")),
				statecheck.ExpectKnownValue("data.rustrak_alert_channel.by_id", tfjsonpath.New("enabled"),
					knownvalue.Bool(true)),
			},
		},
	))
}

// Choosing where a rule notifies needs only an alert-rules permission:
// Rustrak lists the channels, without their settings, to anyone holding
// one. A lookup by ID must need no more than a lookup by name.
//
// The channel is created outside the provider: a second provider
// configuration in the same test would share the provider instance, and
// with it whichever token was configured last.
func TestAccAlertChannelDataSource_alertRulesPermissionOnly(t *testing.T) {
	ctx := context.Background()
	name := acctest.RandomName()

	project, err := acctest.Client(t).CreateProject(ctx, rustrakapi.CreateProject{Name: name})
	if err != nil {
		t.Fatalf("creating the project: %s", err)
	}

	t.Cleanup(func() { _ = acctest.Client(t).DeleteProject(ctx, project.Id) })

	channel, err := acctest.Client(t).CreateAlertChannel(ctx, rustrakapi.CreateAlertIntegration{
		Name:         name,
		ProviderType: rustrakapi.ProviderTypeWebhook,
		Credentials:  map[string]any{"url": "https://hooks.example.com/rules"},
	})
	if err != nil {
		t.Fatalf("creating the channel: %s", err)
	}

	t.Cleanup(func() { _ = acctest.Client(t).DeleteAlertChannel(ctx, channel.Id) })

	rulesOnly := acctest.RestrictedToken(t, []rustrakapi.Permission{
		{Resource: rustrakapi.ResourceAlertRules, Action: rustrakapi.ActionRead},
	}, []int32{project.Id})

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: fmt.Sprintf(`
provider "rustrak" {
  token = %q
}

data "rustrak_alert_channel" "by_name" {
  name = %q
}

data "rustrak_alert_channel" "by_id" {
  id = %d
}
`, rulesOnly, name, channel.Id),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.rustrak_alert_channel.by_name", tfjsonpath.New("id"),
					knownvalue.Int64Exact(int64(channel.Id))),
				statecheck.ExpectKnownValue("data.rustrak_alert_channel.by_id", tfjsonpath.New("name"),
					knownvalue.StringExact(name)),
				statecheck.ExpectKnownValue("data.rustrak_alert_channel.by_id", tfjsonpath.New("type"),
					knownvalue.StringExact("webhook")),
				statecheck.ExpectKnownValue("data.rustrak_alert_channel.by_id", tfjsonpath.New("enabled"),
					knownvalue.Bool(true)),
			},
		},
	))
}

func TestAccAlertChannelDataSource_notFound(t *testing.T) {
	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config:      fmt.Sprintf(`data "rustrak_alert_channel" "test" { name = %q }`, acctest.RandomName()),
			ExpectError: acctest.ErrorPattern("no alert channel named"),
		},
	))
}
