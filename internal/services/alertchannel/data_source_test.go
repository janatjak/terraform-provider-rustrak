// SPDX-License-Identifier: MPL-2.0

package alertchannel_test

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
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

func TestAccAlertChannelDataSource_notFound(t *testing.T) {
	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config:      fmt.Sprintf(`data "rustrak_alert_channel" "test" { name = %q }`, acctest.RandomName()),
			ExpectError: acctest.ErrorPattern("no alert channel named"),
		},
	))
}
