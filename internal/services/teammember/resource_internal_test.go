// SPDX-License-Identifier: MPL-2.0

package teammember

import (
	"testing"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

// An account stored before Rustrak normalised addresses keeps its capitals;
// state holds the lower-case spelling the configuration must use, so an
// import does not plan a replacement, which would delete the account.
func TestStateFromLowersLegacyEmail(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"Alice.Smith@Example.COM": "alice.smith@example.com",
		"bob@example.com":         "bob@example.com",
		"Žofie@Example.cz":        "Žofie@example.cz",
	}

	for stored, want := range tests {
		state := stateFrom(&rustrakapi.TeamMemberResponse{Id: 4, Email: stored})

		if got := state.Email.ValueString(); got != want {
			t.Errorf("stateFrom(%q).Email = %q, want %q", stored, got, want)
		}
	}
}
