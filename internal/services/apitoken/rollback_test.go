// SPDX-License-Identifier: MPL-2.0

package apitoken_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
)

// TestAPITokenCreateRevokesWhenReadFails covers the create path a real
// server cannot be made to fail on demand: the token is created, reading it
// back fails, and the provider must revoke it instead of leaving behind a
// token the state does not know about.
func TestAPITokenCreateRevokesWhenReadFails(t *testing.T) {
	var revoked atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.URL.Path == "/health/version":
			_, _ = w.Write([]byte(`{"version":"0.38.1"}`))

		case r.Method == http.MethodPost && r.URL.Path == "/api/tokens":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":9,"token":"0123456789abcdef0123456789abcdef01234567","description":null,` +
				`"created_at":"2026-12-02T00:00:00Z","permissions":null,"plugin_permissions":[],` +
				`"project_ids":null,"expires_at":null}`))

		case r.Method == http.MethodGet && r.URL.Path == "/api/tokens/9":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":{"type":"Forbidden","message":"Missing permission api-tokens:read"}}`))

		case r.Method == http.MethodDelete && r.URL.Path == "/api/tokens/9":
			revoked.Store(true)
			w.WriteHeader(http.StatusNoContent)

		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
provider "rustrak" {
  endpoint = %q
  token    = "test"
}

resource "rustrak_api_token" "test" {}
`, srv.URL),
				ExpectError: acctest.ErrorPattern("The token was revoked again"),
			},
		},
	})

	if !revoked.Load() {
		t.Error("the token that could not be read back was not revoked")
	}
}
