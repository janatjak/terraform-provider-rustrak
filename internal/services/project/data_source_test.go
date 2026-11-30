// SPDX-License-Identifier: MPL-2.0

package project_test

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
  resolve_age         = 48
  deletion_protection = false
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
				statecheck.ExpectKnownValue("data.rustrak_project.by_slug", tfjsonpath.New("resolve_age"),
					knownvalue.Int64Exact(48)),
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
