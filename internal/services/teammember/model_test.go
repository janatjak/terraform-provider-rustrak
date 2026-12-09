// SPDX-License-Identifier: MPL-2.0

package teammember

import (
	"net/http"
	"strings"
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
// import does not plan a replacement, which would delete the account. Only
// ASCII letters are lowered, as Rustrak lowers them.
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

func TestAccountFor(t *testing.T) {
	t.Parallel()

	member := func(id int32, email string) rustrakapi.TeamMemberResponse {
		return rustrakapi.TeamMemberResponse{Id: id, Email: email}
	}

	tests := map[string]struct {
		members []rustrakapi.TeamMemberResponse
		email   string
		wantID  int32
		error   string
	}{
		"exact": {
			members: []rustrakapi.TeamMemberResponse{member(1, "bob@example.com"), member(2, "ada@example.com")},
			email:   "ada@example.com",
			wantID:  2,
		},
		"legacy capitals": {
			members: []rustrakapi.TeamMemberResponse{member(3, "Ada@Example.com")},
			email:   "ada@example.com",
			wantID:  3,
		},
		"exact before legacy capitals": {
			members: []rustrakapi.TeamMemberResponse{member(4, "Ada@example.com"), member(5, "ada@example.com")},
			email:   "ada@example.com",
			wantID:  5,
		},
		"ambiguous": {
			members: []rustrakapi.TeamMemberResponse{member(6, "Ada@example.com"), member(7, "ADA@example.com")},
			email:   "ada@example.com",
			error:   "2 users have the email address",
		},
		"non-ASCII capitals are another address": {
			members: []rustrakapi.TeamMemberResponse{member(8, "Žofie@example.cz")},
			email:   "žofie@example.cz",
			error:   "no user has the email address",
		},
		"missing": {
			members: []rustrakapi.TeamMemberResponse{member(9, "bob@example.com")},
			email:   "ada@example.com",
			error:   "no user has the email address",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			found, err := accountFor(tc.members, tc.email)
			if tc.error != "" {
				if err == nil || !strings.Contains(err.Error(), tc.error) {
					t.Fatalf("accountFor() error = %v, want one containing %q", err, tc.error)
				}

				return
			}

			if err != nil {
				t.Fatalf("accountFor() error = %v", err)
			}

			if found.Id != tc.wantID {
				t.Errorf("accountFor() picked user %d, want %d", found.Id, tc.wantID)
			}
		})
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
