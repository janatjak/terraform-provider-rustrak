// SPDX-License-Identifier: MPL-2.0

package project_test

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

func TestAccProjectDataSource(t *testing.T) {
	// Unrelated name and slug, so the lookup by slug cannot match the name.
	name := acctest.RandomName()
	slug := acctest.RandomName()

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: fmt.Sprintf(`
resource "rustrak_project" "test" {
  name                = %q
  slug                = %q
  resolve_age_hours   = 48
  scrub_ip_addresses  = true
  deletion_protection = false

  replay_rage_click_issues = false

  scrub_defaults   = false
  sensitive_fields = ["pin"]
  safe_fields      = ["plan"]
  relay_pii_config = jsonencode({ applications = { "$string" = ["@ip"] } })
}

data "rustrak_project" "by_id" {
  id = rustrak_project.test.id
}

data "rustrak_project" "by_slug" {
  slug = rustrak_project.test.slug
}
`, name, slug),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.CompareValuePairs(address, tfjsonpath.New("dsn"),
					"data.rustrak_project.by_id", tfjsonpath.New("dsn"), compare.ValuesSame()),
				statecheck.CompareValuePairs(address, tfjsonpath.New("id"),
					"data.rustrak_project.by_slug", tfjsonpath.New("id"), compare.ValuesSame()),
				statecheck.ExpectKnownValue("data.rustrak_project.by_slug", tfjsonpath.New("resolve_age_hours"),
					knownvalue.Int64Exact(48)),
				statecheck.ExpectKnownValue("data.rustrak_project.by_slug", tfjsonpath.New("scrub_ip_addresses"),
					knownvalue.Bool(true)),
				statecheck.ExpectKnownValue("data.rustrak_project.by_slug", tfjsonpath.New("scrub_data"),
					knownvalue.Bool(true)),
				statecheck.ExpectKnownValue("data.rustrak_project.by_slug", tfjsonpath.New("scrub_defaults"),
					knownvalue.Bool(false)),
				statecheck.ExpectKnownValue("data.rustrak_project.by_slug", tfjsonpath.New("sensitive_fields"),
					knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact("pin")})),
				statecheck.ExpectKnownValue("data.rustrak_project.by_slug", tfjsonpath.New("safe_fields"),
					knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact("plan")})),
				statecheck.ExpectKnownValue("data.rustrak_project.by_slug", tfjsonpath.New("relay_pii_config"),
					knownvalue.StringExact(`{"applications":{"$string":["@ip"]}}`)),
				statecheck.ExpectKnownValue("data.rustrak_project.by_slug", tfjsonpath.New("replay_rage_click_issues"),
					knownvalue.Bool(false)),
				statecheck.ExpectKnownValue("data.rustrak_project.by_slug",
					tfjsonpath.New("replay_hydration_error_issues"), knownvalue.Bool(true)),
				statecheck.ExpectKnownValue("data.rustrak_project.by_slug", tfjsonpath.New("name"),
					knownvalue.StringExact(name)),
			},
		},
	))
}

func TestAccProjectDataSource_errors(t *testing.T) {
	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config:      `data "rustrak_project" "test" {}`,
			ExpectError: acctest.ErrorPattern(`Missing Attribute Configuration`),
		},
		resource.TestStep{
			Config:      fmt.Sprintf(`data "rustrak_project" "test" { slug = %q }`, acctest.RandomName()),
			ExpectError: acctest.ErrorPattern(`no project with slug`),
		},
	))
}

// A token without client-keys:read sees the project but not its DSN.
func TestAccProjectDataSource_withoutClientKeys(t *testing.T) {
	name := acctest.RandomName()

	project, err := acctest.Client(t).CreateProject(context.Background(), rustrakapi.CreateProject{Name: name})
	if err != nil {
		t.Fatalf("creating the project: %s", err)
	}

	t.Cleanup(func() { _ = acctest.Client(t).DeleteProject(context.Background(), project.Id) })

	restricted := acctest.RestrictedToken(t,
		[]rustrakapi.Permission{{Resource: rustrakapi.ResourceIssues, Action: rustrakapi.ActionRead}},
		[]int32{project.Id})

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: fmt.Sprintf(`
provider "rustrak" {
  token = %q
}

data "rustrak_project" "test" {
  id = %d
}
`, restricted, project.Id),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.rustrak_project.test", tfjsonpath.New("name"), knownvalue.StringExact(name)),
				statecheck.ExpectKnownValue("data.rustrak_project.test", tfjsonpath.New("dsn"), knownvalue.Null()),
				statecheck.ExpectKnownValue("data.rustrak_project.test", tfjsonpath.New("sentry_key"), knownvalue.Null()),
			},
		},
	))
}
