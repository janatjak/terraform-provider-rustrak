// SPDX-License-Identifier: MPL-2.0

package teammember

import (
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

func TestModelFromTwoFactor(t *testing.T) {
	t.Parallel()

	member := modelFrom(&rustrakapi.TeamMemberResponse{Id: 3, Email: "jane@example.com", TwoFactorEnabled: true})

	if !member.TwoFactor.ValueBool() {
		t.Error("two_factor_enabled must follow the API")
	}
}

// An account stored before Rustrak normalised addresses keeps its capitals;
// state holds the lower-case spelling the configuration must use, so an
// import does not plan a replacement, which would delete the account.
func TestStateFromLowersLegacyEmail(t *testing.T) {
	t.Parallel()

	state := stateFrom(&rustrakapi.TeamMemberResponse{Id: 4, Email: "Alice.Smith@Example.COM"})

	if got := state.Email.ValueString(); got != "alice.smith@example.com" {
		t.Errorf("stateFrom().Email = %q, want alice.smith@example.com", got)
	}
}

// The request names the email and the role and leaves sso_subject out.
func TestCreateRequest(t *testing.T) {
	t.Parallel()

	request := createRequest(model{
		Email: types.StringValue("ada@example.com"),
		Role:  types.StringValue("admin"),
	})

	if request.Email != "ada@example.com" || request.Role != rustrakapi.UserRoleAdmin {
		t.Errorf("createRequest() = %+v, want ada@example.com as admin", request)
	}

	if request.SsoSubject.IsSpecified() {
		t.Error("createRequest() must leave sso_subject out")
	}
}

// Only Rustrak's own answer gets the SSO hint: a proxy in front of it may
// answer 400 too.
func TestSSONotConfigured(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		err  error
		want bool
	}{
		"Rustrak without SSO": {
			err: &client.APIError{StatusCode: http.StatusBadRequest, Message: "Validation error: Accounts are " +
				"created ahead only for SSO, which is not configured"},
			want: true,
		},
		"proxy": {
			err:  &client.APIError{StatusCode: http.StatusBadRequest, Message: "400 Bad Request"},
			want: false,
		},
		"other status": {
			err:  &client.APIError{StatusCode: http.StatusForbidden, Message: "created ahead only for SSO"},
			want: false,
		},
	}

	for name, tc := range tests {
		if got := ssoNotConfigured(tc.err); got != tc.want {
			t.Errorf("%s: ssoNotConfigured() = %v, want %v", name, got, tc.want)
		}
	}
}
