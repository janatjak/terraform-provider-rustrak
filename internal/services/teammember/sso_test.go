// SPDX-License-Identifier: MPL-2.0

package teammember_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
)

// TestTeamMemberCreateWithoutSSO covers the answer of an instance without
// single sign-on, which the test container, configured for SSO, cannot give.
// The body is the one Rustrak 0.38.2 returns.
func TestTeamMemberCreateWithoutSSO(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.URL.Path == "/health/version":
			_, _ = w.Write([]byte(`{"version":"0.38.2"}`))

		case r.Method == http.MethodPost && r.URL.Path == "/api/team":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"type":"ValidationError","message":"Validation error: Accounts are ` +
				`created ahead only for SSO, which is not configured"}}`))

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

resource "rustrak_team_member" "test" {
  email = "alice@example.com"
}
`, srv.URL),
				ExpectError: acctest.ErrorPattern("Rustrak creates accounts ahead only when single sign-on is configured"),
			},
		},
	})
}
