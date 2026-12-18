// SPDX-License-Identifier: MPL-2.0

package retention_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
)

// fakeRetention serves the retention settings of a Rustrak newer than the
// provider: they hold a window the provider does not know (profiles_days).
// Every PUT replaces them whole, as Rustrak does.
type fakeRetention struct {
	mu       sync.Mutex
	settings map[string]any
}

func (f *fakeRetention) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")

	switch {
	case r.URL.Path == "/health/version":
		_, _ = w.Write([]byte(`{"version":"0.40.0"}`))

	case r.URL.Path == "/api/storage/retention" && r.Method == http.MethodPut:
		var settings map[string]any
		if err := json.NewDecoder(r.Body).Decode(&settings); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		f.settings = settings
		_ = json.NewEncoder(w).Encode(map[string]any{"settings": f.settings, "last_run": nil, "next_run_at": nil})

	case r.URL.Path == "/api/storage/retention":
		_ = json.NewEncoder(w).Encode(map[string]any{"settings": f.settings, "last_run": nil, "next_run_at": nil})

	default:
		http.NotFound(w, r)
	}
}

// window returns a window of the stored settings: of the defaults, or of
// the override of a project.
func (f *fakeRetention) window(projectID float64, key string) any {
	f.mu.Lock()
	defer f.mu.Unlock()

	if projectID == 0 {
		defaults, _ := f.settings["defaults"].(map[string]any)
		return defaults[key]
	}

	overrides, _ := f.settings["overrides"].([]any)
	for _, item := range overrides {
		if override, _ := item.(map[string]any); override["project_id"] == projectID {
			return override[key]
		}
	}

	return nil
}

func (f *fakeRetention) expectWindow(projectID float64, key string, want any) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if got := f.window(projectID, key); got != want {
			return fmt.Errorf("%s of project %v is %v, want %v", key, projectID, got, want)
		}

		return nil
	}
}

// TestRetentionKeepsWindowsItDoesNotKnow covers what the tested Rustrak
// cannot show: settings with a window added by a newer Rustrak keep it
// through an apply and a destroy, in the defaults and in an override.
func TestRetentionKeepsWindowsItDoesNotKnow(t *testing.T) {
	fake := &fakeRetention{settings: map[string]any{
		"defaults": map[string]any{
			"events_days": nil, "transactions_days": nil, "logs_days": nil, "uptime_days": nil, "crons_days": nil,
			"metrics_days": nil, "replays_days": nil, "debug_files_days": nil, "profiles_days": float64(60),
		},
		"overrides": []any{map[string]any{
			"project_id": float64(4), "events_days": nil, "transactions_days": nil, "logs_days": nil,
			"uptime_days": nil, "crons_days": nil, "metrics_days": nil, "replays_days": nil, "debug_files_days": nil,
			"profiles_days": float64(10),
		}},
		"frequency": "daily", "hour": float64(3), "weekday": float64(0),
		"plugins": map[string]any{"uptime": float64(30)},
	}}
	srv := httptest.NewServer(fake)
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

resource "rustrak_retention" "test" {
  events_days = 90

  project_overrides = [{
    project_id  = 4
    events_days = 7
  }]
}
`, srv.URL),
				Check: resource.ComposeTestCheckFunc(
					fake.expectWindow(0, "events_days", float64(90)),
					fake.expectWindow(0, "profiles_days", float64(60)),
					fake.expectWindow(4, "events_days", float64(7)),
					fake.expectWindow(4, "profiles_days", float64(10)),
				),
			},
		},
		CheckDestroy: resource.ComposeTestCheckFunc(
			fake.expectWindow(0, "events_days", nil),
			fake.expectWindow(0, "profiles_days", float64(60)),
		),
	})
}
