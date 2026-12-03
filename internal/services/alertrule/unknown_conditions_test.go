// SPDX-License-Identifier: MPL-2.0

package alertrule_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
)

const rulePath = "/api/projects/1/alert-rules/7"

// fakeRule serves one alert rule the way Rustrak does: an update replaces
// the conditions whole and changes only the fields it sends.
type fakeRule struct {
	mu   sync.Mutex
	rule map[string]any
}

func (f *fakeRule) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")

	switch {
	case r.URL.Path == "/health/version":
		_, _ = w.Write([]byte(`{"version":"0.37.0"}`))

	case r.Method == http.MethodPost && r.URL.Path == "/api/projects/1/alert-rules":
		f.rule = map[string]any{
			"id": 7, "project_id": 1, "is_enabled": true, "channels": []any{}, "integration_ids": []any{},
			"last_triggered_at": nil, "created_at": "2026-12-03T00:00:00Z", "updated_at": "2026-12-03T00:00:00Z",
		}
		f.write(w, r, http.StatusCreated)

	case r.Method == http.MethodPatch && r.URL.Path == rulePath:
		f.write(w, r, http.StatusOK)

	case r.Method == http.MethodGet && r.URL.Path == rulePath && f.rule != nil:
		_ = json.NewEncoder(w).Encode(f.rule)

	case r.Method == http.MethodDelete && r.URL.Path == rulePath:
		f.rule = nil

		w.WriteHeader(http.StatusNoContent)

	default:
		http.NotFound(w, r)
	}
}

// write applies the fields of the request body to the rule and returns it.
func (f *fakeRule) write(w http.ResponseWriter, r *http.Request, status int) {
	var fields map[string]any
	if err := json.NewDecoder(r.Body).Decode(&fields); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	maps.Copy(f.rule, fields)

	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(f.rule)
}

// setCondition stores a condition the way the dashboard of a newer Rustrak
// would.
func (f *fakeRule) setCondition(key string, value any) {
	f.mu.Lock()
	defer f.mu.Unlock()

	conditions, _ := f.rule["conditions"].(map[string]any)
	conditions[key] = value
}

func (f *fakeRule) expectConditions(want map[string]any) resource.TestCheckFunc {
	return func(*terraform.State) error {
		f.mu.Lock()
		defer f.mu.Unlock()

		if got := f.rule["conditions"]; !reflect.DeepEqual(got, want) {
			return fmt.Errorf("conditions are %v, want %v", got, want)
		}

		return nil
	}
}

// TestAlertRuleKeepsConditionsItDoesNotKnow covers what a real 0.37.0 server
// cannot show: a condition added by a newer Rustrak survives an update of
// the rule, while a managed condition left out of the plan is removed.
func TestAlertRuleKeepsConditionsItDoesNotKnow(t *testing.T) {
	fake := &fakeRule{}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)

	config := func(name, conditions string) string {
		return fmt.Sprintf(`
provider "rustrak" {
  endpoint = %q
  token    = "test"
}

resource "rustrak_alert_rule" "test" {
  project_id = 1
  name       = %q
  alert_type = "new_issue"
  %s
}
`, srv.URL, name, conditions)
	}

	issueType := map[string]any{"include": true, "value": "regression"}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config("New errors", `min_events = 5`),
			},
			{
				PreConfig: func() { fake.setCondition("issue_type", issueType) },
				Config:    config("New regressions", `min_level = "error"`),
				Check: fake.expectConditions(map[string]any{
					"environments": []any{},
					"min_level":    "error",
					"issue_type":   issueType,
				}),
			},
		},
	})
}
