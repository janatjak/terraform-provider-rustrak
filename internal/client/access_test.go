// SPDX-License-Identifier: MPL-2.0

package client

import (
	"strings"
	"testing"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

func TestLowerASCII(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"Alice.Smith@Example.COM": "alice.smith@example.com",
		"bob@example.com":         "bob@example.com",
		"Žofie@Example.cz":        "Žofie@example.cz",
	}

	for text, want := range tests {
		if got := LowerASCII(text); got != want {
			t.Errorf("LowerASCII(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestMemberByEmail(t *testing.T) {
	t.Parallel()

	member := func(id int32, email string) rustrakapi.TeamMemberResponse {
		return rustrakapi.TeamMemberResponse{Id: id, Email: email}
	}

	tests := map[string]struct {
		members  []rustrakapi.TeamMemberResponse
		email    string
		wantID   int32
		notFound bool
		error    string
	}{
		"exact": {
			members: []rustrakapi.TeamMemberResponse{member(1, "bob@example.com"), member(2, "ada@example.com")},
			email:   "ada@example.com",
			wantID:  2,
		},
		"capitals in the lookup": {
			members: []rustrakapi.TeamMemberResponse{member(3, "ada@example.com")},
			email:   "ADA@example.com",
			wantID:  3,
		},
		"legacy capitals": {
			members: []rustrakapi.TeamMemberResponse{member(4, "Ada@Example.com")},
			email:   "ada@example.com",
			wantID:  4,
		},
		"ambiguous even with an exact spelling": {
			members: []rustrakapi.TeamMemberResponse{member(5, "Ada@example.com"), member(6, "ada@example.com")},
			email:   "ada@example.com",
			error:   "2 users have the email address",
		},
		"non-ASCII capitals are another address": {
			members: []rustrakapi.TeamMemberResponse{member(7, "Žofie@example.cz"), member(8, "žofie@example.cz")},
			email:   "žofie@example.cz",
			wantID:  8,
		},
		"missing": {
			members:  []rustrakapi.TeamMemberResponse{member(9, "bob@example.com")},
			email:    "ada@example.com",
			notFound: true,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			found, err := memberByEmail(tc.members, tc.email)

			switch {
			case tc.notFound:
				if !IsNotFound(err) {
					t.Fatalf("memberByEmail() error = %v, want a 404", err)
				}
			case tc.error != "":
				if err == nil || !strings.Contains(err.Error(), tc.error) {
					t.Fatalf("memberByEmail() error = %v, want one containing %q", err, tc.error)
				}
			case err != nil:
				t.Fatalf("memberByEmail() error = %v", err)
			case found.Id != tc.wantID:
				t.Errorf("memberByEmail() picked user %d, want %d", found.Id, tc.wantID)
			}
		})
	}
}
