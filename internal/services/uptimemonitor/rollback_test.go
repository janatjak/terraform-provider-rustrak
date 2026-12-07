// SPDX-License-Identifier: MPL-2.0

package uptimemonitor_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
)

// TestUptimeMonitorCreateDeletesWhenDisableFails covers the create path a
// real server cannot be made to fail on demand: the monitor is created
// active, disabling it fails, and the provider must delete it instead of
// leaving behind a monitor that runs although the configuration wants it off.
func TestUptimeMonitorCreateDeletesWhenDisableFails(t *testing.T) {
	const monitorPath = "/api/projects/1/uptime/6f1c2e8a-3b4d-4e5f-8a9b-0c1d2e3f4a5b"

	var deleted atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.URL.Path == "/health/version":
			_, _ = w.Write([]byte(`{"version":"0.38.1"}`))

		case r.Method == http.MethodPost && r.URL.Path == "/api/projects/1/uptime":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"6f1c2e8a-3b4d-4e5f-8a9b-0c1d2e3f4a5b","name":"API",` +
				`"environment":"production","status":"active","uptime_status":"ok",` +
				`"config":{"url":"https://api.example.com/health","method":"GET","headers":[],"body":null,` +
				`"interval_seconds":60,"timeout_ms":5000,"downtime_threshold":3,"recovery_threshold":1,` +
				`"trace_sampling":false},"next_check_at":null,"last_checked_at":null,` +
				`"created_at":"2026-12-02T00:00:00Z"}`))

		case r.Method == http.MethodPut && r.URL.Path == monitorPath:
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":{"type":"Forbidden","message":"Missing permission uptime:update"}}`))

		case r.Method == http.MethodDelete && r.URL.Path == monitorPath:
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

resource "rustrak_uptime_monitor" "test" {
  project_id       = 1
  name             = "API"
  url              = "https://api.example.com/health"
  interval_seconds = 60
  timeout_ms       = 5000
  enabled          = false
}
`, srv.URL),
				ExpectError: acctest.ErrorPattern("Unable to disable the new Rustrak uptime monitor"),
			},
		},
	})

	if !deleted.Load() {
		t.Error("the monitor that could not be disabled was not deleted")
	}
}
