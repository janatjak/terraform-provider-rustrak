// SPDX-License-Identifier: MPL-2.0

package provider_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
	"github.com/janatjak/terraform-provider-rustrak/internal/provider"
)

func TestProviderSchemaIsValid(t *testing.T) {
	t.Parallel()

	resp := &fwprovider.SchemaResponse{}
	provider.New("test")().Schema(context.Background(), fwprovider.SchemaRequest{}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("schema diagnostics: %v", resp.Diagnostics)
	}

	if diags := resp.Schema.ValidateImplementation(context.Background()); diags.HasError() {
		t.Fatalf("schema validation: %v", diags)
	}
}

// fakeRustrak answers /health/version with 0.38.1 for the token "good".
func fakeRustrak(t *testing.T) *httptest.Server {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"type":"unauthorized","message":"Invalid token"}}`))

			return
		}

		if r.URL.Path != "/health/version" {
			http.NotFound(w, r)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":"0.38.1"}`))
	}))
	t.Cleanup(srv.Close)

	return srv
}

func providerConfig(endpoint, token string) string {
	return fmt.Sprintf(`
provider "rustrak" {
  endpoint = %q
  token    = %q
}

data "rustrak_server" "this" {}
`, endpoint, token)
}

// The configure tests use t.Setenv to clear the provider's environment
// variables, so they cannot run in parallel.
func clearEnv(t *testing.T) {
	t.Setenv(provider.EnvEndpoint, "")
	t.Setenv(provider.EnvToken, "")
}

func TestProviderConfigure(t *testing.T) {
	clearEnv(t)

	srv := fakeRustrak(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: providerConfig(srv.URL+"/", "good"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.rustrak_server.this", tfjsonpath.New("version"), knownvalue.StringExact("0.38.1")),
					statecheck.ExpectKnownValue("data.rustrak_server.this", tfjsonpath.New("endpoint"), knownvalue.StringExact(srv.URL)),
				},
			},
		},
	})
}

func TestProviderConfigureFromEnvironment(t *testing.T) {
	srv := fakeRustrak(t)

	t.Setenv(provider.EnvEndpoint, srv.URL)
	t.Setenv(provider.EnvToken, "good")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `data "rustrak_server" "this" {}`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.rustrak_server.this", tfjsonpath.New("version"), knownvalue.StringExact("0.38.1")),
				},
			},
		},
	})
}

func TestProviderConfigureErrors(t *testing.T) {
	clearEnv(t)

	srv := fakeRustrak(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "rustrak_server" "this" {}`,
				ExpectError: regexp.MustCompile(`Missing Rustrak endpoint`),
			},
			{
				Config:      providerConfig("rustrak.example.com", "good"),
				ExpectError: regexp.MustCompile(`must start with http`),
			},
			{
				Config:      providerConfig(srv.URL, "bad"),
				ExpectError: regexp.MustCompile(`HTTP 401: Invalid token`),
			},
		},
	})
}

// An endpoint that is only known after apply leaves the provider
// unconfigured during planning; anything that needs the API then reports it
// instead of failing inside Configure.
func TestProviderWithUnknownConfiguration(t *testing.T) {
	clearEnv(t)

	srv := fakeRustrak(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "terraform_data" "endpoint" {
  input = %q
}

provider "rustrak" {
  endpoint = terraform_data.endpoint.output
  token    = "good"
}

data "rustrak_server" "this" {}
`, srv.URL),
				ExpectError: acctest.ErrorPattern("Provider not configured"),
			},
		},
	})
}
