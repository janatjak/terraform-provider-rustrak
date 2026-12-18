// SPDX-License-Identifier: MPL-2.0

package retention_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/oapi-codegen/nullable"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

const address = "rustrak_retention.test"

// pluginID is a plugin retention window set outside OpenTofu; the resource
// must leave it alone.
const pluginID = "tf-acc-plugin"

func expectAttribute(attributePath tfjsonpath.Path, value knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(address, attributePath, value)
}

// The retention settings belong to the whole instance, so these tests do not
// run in parallel with each other.
func TestAccRetentionResource(t *testing.T) {
	name := acctest.RandomName()
	project := fmt.Sprintf(`
resource "rustrak_project" "test" {
  name                = %q
  deletion_protection = false
}
`, name)

	testCase := acctest.TestCase(t,
		resource.TestStep{
			PreConfig: func() { setPluginWindow(t, 30) },
			Config: project + `
resource "rustrak_retention" "test" {
  events_days       = 90
  transactions_days = 30
  logs_days         = 14
  uptime_days       = 21
  crons_days        = 60
  metrics_days      = 45
  replays_days      = 30
  debug_files_days  = 180
  frequency         = "weekly"
  hour              = 4
  weekday           = 6

  project_overrides = [
    {
      project_id       = rustrak_project.test.id
      events_days      = 365
      crons_days       = 7
      metrics_days     = 3
      replays_days     = 2
      debug_files_days = 400
    },
  ]
}
`,
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute(tfjsonpath.New("id"), knownvalue.StringExact("retention")),
				expectAttribute(tfjsonpath.New("events_days"), knownvalue.Int64Exact(90)),
				expectAttribute(tfjsonpath.New("uptime_days"), knownvalue.Int64Exact(21)),
				expectAttribute(tfjsonpath.New("crons_days"), knownvalue.Int64Exact(60)),
				expectAttribute(tfjsonpath.New("metrics_days"), knownvalue.Int64Exact(45)),
				expectAttribute(tfjsonpath.New("replays_days"), knownvalue.Int64Exact(30)),
				expectAttribute(tfjsonpath.New("debug_files_days"), knownvalue.Int64Exact(180)),
				expectAttribute(tfjsonpath.New("frequency"), knownvalue.StringExact("weekly")),
				expectAttribute(tfjsonpath.New("weekday"), knownvalue.Int64Exact(6)),
				expectAttribute(tfjsonpath.New("project_overrides"), knownvalue.SetExact([]knownvalue.Check{
					knownvalue.ObjectPartial(map[string]knownvalue.Check{
						"events_days":      knownvalue.Int64Exact(365),
						"uptime_days":      knownvalue.Null(),
						"crons_days":       knownvalue.Int64Exact(7),
						"metrics_days":     knownvalue.Int64Exact(3),
						"replays_days":     knownvalue.Int64Exact(2),
						"debug_files_days": knownvalue.Int64Exact(400),
					}),
				})),
			},
			Check: expectPluginWindow(t, 30),
		},
		// Removing the windows and overrides keeps everything forever again.
		resource.TestStep{
			Config: project + `
resource "rustrak_retention" "test" {}
`,
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute(tfjsonpath.New("events_days"), knownvalue.Null()),
				expectAttribute(tfjsonpath.New("logs_days"), knownvalue.Null()),
				expectAttribute(tfjsonpath.New("uptime_days"), knownvalue.Null()),
				expectAttribute(tfjsonpath.New("crons_days"), knownvalue.Null()),
				expectAttribute(tfjsonpath.New("metrics_days"), knownvalue.Null()),
				expectAttribute(tfjsonpath.New("replays_days"), knownvalue.Null()),
				expectAttribute(tfjsonpath.New("debug_files_days"), knownvalue.Null()),
				expectAttribute(tfjsonpath.New("frequency"), knownvalue.StringExact("daily")),
				expectAttribute(tfjsonpath.New("hour"), knownvalue.Int64Exact(3)),
				expectAttribute(tfjsonpath.New("project_overrides"), knownvalue.SetSizeExact(0)),
			},
			Check: expectPluginWindow(t, 30),
		},
		resource.TestStep{
			Config: project + `
resource "rustrak_retention" "test" {
  logs_days = 7
}
`,
		},
		resource.TestStep{
			ResourceName:      address,
			ImportState:       true,
			ImportStateId:     "retention",
			ImportStateVerify: true,
		},
	)
	testCase.CheckDestroy = expectDefaultsRestored(t)

	resource.Test(t, testCase)
}

func setPluginWindow(t *testing.T, days int32) {
	t.Helper()

	client := acctest.Client(t)

	current, err := client.GetRetention(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	current.Plugins = map[string]int32{pluginID: days}

	if _, err := client.UpdateRetention(context.Background(), *current); err != nil {
		t.Fatalf("setting a plugin retention window: %s", err)
	}
}

func expectPluginWindow(t *testing.T, days int32) resource.TestCheckFunc {
	t.Helper()

	return func(*terraform.State) error {
		stored, err := acctest.Client(t).GetRetention(context.Background())
		if err != nil {
			return err
		}

		if stored.Plugins[pluginID] != days {
			return fmt.Errorf("plugin window = %v, want %s kept at %d days", stored.Plugins, pluginID, days)
		}

		return nil
	}
}

// expectDefaultsRestored checks that destroying the resource restored
// Rustrak's defaults and kept the plugin window.
func expectDefaultsRestored(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return func(state *terraform.State) error {
		stored, err := acctest.Client(t).GetRetention(context.Background())
		if err != nil {
			return err
		}

		if forever(stored.Defaults) && len(stored.Overrides) == 0 && stored.Frequency == rustrakapi.CleanupFrequencyDaily {
			return expectPluginWindow(t, 30)(state)
		}

		return fmt.Errorf("retention after destroy = %+v, want Rustrak's defaults", stored)
	}
}

// forever reports whether no window deletes anything.
func forever(windows rustrakapi.RetentionWindows) bool {
	for _, days := range []nullable.Nullable[int64]{
		windows.EventsDays, windows.TransactionsDays, windows.LogsDays, windows.UptimeDays, windows.CronsDays,
	} {
		if days.IsSpecified() && !days.IsNull() {
			return false
		}
	}

	return true
}
