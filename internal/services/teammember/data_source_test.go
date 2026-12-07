// SPDX-License-Identifier: MPL-2.0

package teammember_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
)

func TestAccTeamMembersDataSource(t *testing.T) {
	user := acctest.CreateUser(t)

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: `data "rustrak_team_members" "all" {}`,
			Check:  expectListed("data.rustrak_team_members.all", user),
		},
	))
}

// The lookup ignores case, and the address stays as configured.
func TestAccTeamMemberDataSource(t *testing.T) {
	user := acctest.CreateUser(t)
	email := strings.ToUpper(user.Email)
	address := "data.rustrak_team_member.test"

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: fmt.Sprintf("data \"rustrak_team_member\" \"test\" {\n  email = %q\n}\n", email),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(address, tfjsonpath.New("email"), knownvalue.StringExact(email)),
				statecheck.ExpectKnownValue(address, tfjsonpath.New("id"), knownvalue.Int64Exact(int64(user.ID))),
				statecheck.ExpectKnownValue(address, tfjsonpath.New("role"), knownvalue.StringExact("member")),
				statecheck.ExpectKnownValue(address, tfjsonpath.New("two_factor_enabled"), knownvalue.Bool(false)),
				statecheck.ExpectKnownValue(address, tfjsonpath.New("active"), knownvalue.Bool(true)),
				statecheck.ExpectKnownValue(address, tfjsonpath.New("primary"), knownvalue.Bool(false)),
			},
		},
	))
}

// expectListed checks that the user is among the members, with their ID.
func expectListed(address string, user acctest.User) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		res, ok := state.RootModule().Resources[address]
		if !ok {
			return fmt.Errorf("%s not found in state", address)
		}

		attributes := res.Primary.Attributes

		count, err := strconv.Atoi(attributes["members.#"])
		if err != nil {
			return fmt.Errorf("members.#: %w", err)
		}

		for i := range count {
			if attributes[fmt.Sprintf("members.%d.email", i)] != user.Email {
				continue
			}

			if id := attributes[fmt.Sprintf("members.%d.id", i)]; id != strconv.Itoa(int(user.ID)) {
				return fmt.Errorf("%s is listed with ID %s, want %d", user.Email, id, user.ID)
			}

			return nil
		}

		return fmt.Errorf("%s is not among the %d members", user.Email, count)
	}
}
