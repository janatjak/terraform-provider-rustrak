// SPDX-License-Identifier: MPL-2.0

package apitoken_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/oapi-codegen/nullable"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/provider"
)

const address = "rustrak_api_token.test"

var tokenValue = regexp.MustCompile(`^[0-9a-f]{40}$`)

func expectAttribute(attribute string, value knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(address, tfjsonpath.New(attribute), value)
}

func permission(resource, action string) knownvalue.Check {
	return knownvalue.ObjectExact(map[string]knownvalue.Check{
		"resource": knownvalue.StringExact(resource),
		"action":   knownvalue.StringExact(action),
	})
}

func TestAccAPITokenResource(t *testing.T) {
	project := createProject(t)
	expiresAt := time.Now().Add(30 * 24 * time.Hour).UTC().Truncate(time.Second).Format(time.RFC3339)

	config := func(description string) string {
		return fmt.Sprintf(`
resource "rustrak_api_token" "test" {
  description = %q
  permissions = [{ resource = "issues", action = "read" }]
  project_ids = [%d]
  expires_at  = %q
}
`, description, project.Id, expiresAt)
	}

	sameToken := statecheck.CompareValue(compare.ValuesSame())
	newToken := statecheck.CompareValue(compare.ValuesDiffer())

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: config("CI uploads"),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("description", knownvalue.StringExact("CI uploads")),
				expectAttribute("permissions", knownvalue.SetExact([]knownvalue.Check{permission("issues", "read")})),
				expectAttribute("project_ids", knownvalue.SetExact([]knownvalue.Check{knownvalue.Int64Exact(int64(project.Id))})),
				expectAttribute("expires_at", knownvalue.StringExact(expiresAt)),
				expectAttribute("token", knownvalue.StringRegexp(tokenValue)),
				expectAttribute("token_prefix", knownvalue.StringRegexp(regexp.MustCompile(`^[0-9a-f]{8}`))),
				// The tests' provider token is the bootstrap token, which belongs to nobody.
				expectAttribute("user_id", knownvalue.Null()),
				expectAttribute("parent_token_id", knownvalue.NotNull()),
				sameToken.AddStateValue(address, tfjsonpath.New("token")),
			},
			Check: expectTokenWorks(t, project.Id),
		},
		// A refresh keeps the value the API never returns again.
		resource.TestStep{
			Config: config("CI uploads"),
			ConfigStateChecks: []statecheck.StateCheck{
				sameToken.AddStateValue(address, tfjsonpath.New("token")),
				newToken.AddStateValue(address, tfjsonpath.New("token")),
			},
		},
		// Rustrak cannot change a token: a new description is a new token.
		resource.TestStep{
			Config: config("CI source maps"),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionReplace)},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				newToken.AddStateValue(address, tfjsonpath.New("token")),
			},
			Check: expectTokenWorks(t, project.Id),
		},
		// Removing what the token was created with keeps it as it is.
		resource.TestStep{
			Config: fmt.Sprintf(`
resource "rustrak_api_token" "test" {
  description = "CI source maps"
  expires_at  = %q
}
`, expiresAt),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
		},
		resource.TestStep{
			ResourceName:            address,
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateVerifyIgnore: []string{"token"},
		},
		resource.TestStep{
			ResourceName:    address,
			ImportState:     true,
			ImportStateKind: resource.ImportBlockWithResourceIdentity,
		},
	))
}

// Rustrak answers in UTC; an expiry written with another offset must not
// show a difference.
func TestAccAPITokenResource_expiryWithOffset(t *testing.T) {
	zone := time.FixedZone("", 2*60*60)
	expiresAt := time.Now().Add(7 * 24 * time.Hour).In(zone).Truncate(time.Second)

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: fmt.Sprintf(`
resource "rustrak_api_token" "test" {
  description = "expires"
  expires_at  = %q
}
`, expiresAt.Format(time.RFC3339)),
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("expires_at", knownvalue.StringExact(expiresAt.Format(time.RFC3339))),
			},
			Check: expectStoredExpiry(t, expiresAt),
		},
	))
}

// A token created by a restricted token takes what it leaves out from it,
// cannot ask for more, and is revoked with it.
func TestAccAPITokenResource_restrictedCreator(t *testing.T) {
	project := createProject(t)
	creator := createCreatorToken(t, project.Id)

	withCreator := fmt.Sprintf(`
provider "rustrak" {
  token = %q
}
`, creator.Token)

	resource.ParallelTest(t, acctest.TestCase(t,
		resource.TestStep{
			Config: withCreator + `
resource "rustrak_api_token" "test" {
  permissions = [{ resource = "projects", action = "create" }]
}
`,
			ExpectError: acctest.ErrorPattern(`You cannot grant permissions you do not hold`),
		},
		resource.TestStep{
			Config: withCreator + `
resource "rustrak_api_token" "test" {
  description = "inherits"
}
`,
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("permissions", knownvalue.SetExact([]knownvalue.Check{
					permission("api-tokens", "create"),
					permission("api-tokens", "read"),
					permission("api-tokens", "delete"),
					permission("issues", "read"),
				})),
				expectAttribute("project_ids", knownvalue.SetExact([]knownvalue.Check{knownvalue.Int64Exact(int64(project.Id))})),
				expectAttribute("parent_token_id", knownvalue.Int64Exact(int64(creator.Id))),
			},
		},
		// Revoking the creator revokes the token; the next apply, through
		// another provider token, creates a new one.
		resource.TestStep{
			PreConfig: func() { revokeToken(t, creator.Id) },
			Config: `
resource "rustrak_api_token" "test" {
  description = "inherits"
}
`,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionCreate)},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				expectAttribute("permissions", knownvalue.Null()),
				expectAttribute("project_ids", knownvalue.Null()),
			},
		},
	))
}

func createProject(t *testing.T) *rustrakapi.ProjectResponse {
	t.Helper()

	project, err := acctest.Client(t).CreateProject(context.Background(), rustrakapi.CreateProject{Name: acctest.RandomName()})
	if err != nil {
		t.Fatalf("creating the project: %s", err)
	}

	t.Cleanup(func() { _ = acctest.Client(t).DeleteProject(context.Background(), project.Id) })

	return project
}

// createCreatorToken creates a token that may create, read and revoke
// tokens and read issues, on one project only.
func createCreatorToken(t *testing.T, projectID int32) *rustrakapi.AuthTokenCreatedResponse {
	t.Helper()

	creator, err := acctest.Client(t).CreateToken(context.Background(), rustrakapi.CreateAuthToken{
		Description: nullable.NewNullableWithValue("terraform-provider-rustrak acceptance tests, creator"),
		Permissions: nullable.NewNullableWithValue([]rustrakapi.Permission{
			{Resource: rustrakapi.ResourceApiTokens, Action: rustrakapi.ActionCreate},
			{Resource: rustrakapi.ResourceApiTokens, Action: rustrakapi.ActionRead},
			{Resource: rustrakapi.ResourceApiTokens, Action: rustrakapi.ActionDelete},
			{Resource: rustrakapi.ResourceIssues, Action: rustrakapi.ActionRead},
		}),
		ProjectIds: nullable.NewNullableWithValue([]int32{projectID}),
	})
	if err != nil {
		t.Fatalf("creating the creator token: %s", err)
	}

	t.Cleanup(func() { revokeToken(t, creator.Id) })

	return creator
}

func revokeToken(t *testing.T, id int32) {
	t.Helper()

	if err := acctest.Client(t).DeleteToken(context.Background(), id); err != nil && !client.IsNotFound(err) {
		t.Fatalf("revoking token %d: %s", id, err)
	}
}

// expectTokenWorks checks that the token in the state reaches the project.
func expectTokenWorks(t *testing.T, projectID int32) resource.TestCheckFunc {
	t.Helper()

	return func(state *terraform.State) error {
		token := state.RootModule().Resources[address].Primary.Attributes["token"]

		api, err := client.New(client.Config{Endpoint: os.Getenv(provider.EnvEndpoint), Token: token})
		if err != nil {
			return err
		}

		if _, err := api.GetProject(context.Background(), projectID); err != nil {
			return fmt.Errorf("the new token cannot read its project: %w", err)
		}

		return nil
	}
}

// expectStoredExpiry checks that Rustrak stored the same instant.
func expectStoredExpiry(t *testing.T, want time.Time) resource.TestCheckFunc {
	t.Helper()

	return func(state *terraform.State) error {
		id, err := strconv.ParseInt(state.RootModule().Resources[address].Primary.Attributes["id"], 10, 32)
		if err != nil {
			return err
		}

		token, err := acctest.Client(t).GetToken(context.Background(), int32(id))
		if err != nil {
			return err
		}

		if stored, err := token.ExpiresAt.Get(); err != nil || !stored.Equal(want) {
			return fmt.Errorf("stored expiry = %v, want %v", token.ExpiresAt, want)
		}

		return nil
	}
}
