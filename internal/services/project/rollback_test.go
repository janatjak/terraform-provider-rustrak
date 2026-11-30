// SPDX-License-Identifier: MPL-2.0

package project_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
)

// TestProjectCreateRollsBackWhenConfigurationFails covers the create path
// that a real server cannot be made to fail on demand: the project is
// created, the follow-up PATCH with its settings fails, and the provider must
// delete the new project instead of leaving it behind.
func TestProjectCreateRollsBackWhenConfigurationFails(t *testing.T) {
	var deleted atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.URL.Path == "/health/version":
			_, _ = w.Write([]byte(`{"version":"0.36.1"}`))

		case r.Method == http.MethodPost && r.URL.Path == "/api/projects":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":7,"name":"api","slug":"api","disabled_products":[],"product_order":[],` +
				`"created_at":"2026-11-30T00:00:00Z","updated_at":"2026-11-30T00:00:00Z"}`))

		case r.Method == http.MethodPatch && r.URL.Path == "/api/projects/7":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"type":"validation","message":"rate limit rejected"}}`))

		case r.Method == http.MethodDelete && r.URL.Path == "/api/projects/7":
			deleted.Store(true)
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

resource "rustrak_project" "test" {
  name                  = "api"
  rate_limit_per_minute = 10
}
`, srv.URL),
				ExpectError: acctest.ErrorPattern("Unable to configure the new Rustrak project"),
			},
		},
	})

	if !deleted.Load() {
		t.Error("the project whose configuration failed was not deleted")
	}
}
