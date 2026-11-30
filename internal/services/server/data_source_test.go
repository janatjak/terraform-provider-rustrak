// SPDX-License-Identifier: MPL-2.0

package server_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
)

func TestAccServerDataSource(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{acctest.MinimumCoreVersion()},
		Steps: []resource.TestStep{
			{
				Config: `data "rustrak_server" "this" {}`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.rustrak_server.this", tfjsonpath.New("version"),
						knownvalue.StringRegexp(regexp.MustCompile(`^\d+\.\d+\.\d+`))),
					statecheck.ExpectKnownValue("data.rustrak_server.this", tfjsonpath.New("endpoint"),
						knownvalue.StringRegexp(regexp.MustCompile(`^https?://`))),
				},
			},
		},
	})
}
