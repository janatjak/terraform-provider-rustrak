// SPDX-License-Identifier: MPL-2.0

// Package teammember implements the rustrak_team_member resource and data source
// and the rustrak_team_members data source.
package teammember

import (
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

// model is the state of the rustrak_team_member resource and data source.
type model struct {
	Email     types.String `tfsdk:"email"`
	ID        types.Int64  `tfsdk:"id"`
	Role      types.String `tfsdk:"role"`
	Active    types.Bool   `tfsdk:"active"`
	Primary   types.Bool   `tfsdk:"primary"`
	TwoFactor types.Bool   `tfsdk:"two_factor_enabled"`
}

// modelFrom copies a user returned by the API into a model. The email is
// the stored one, which Rustrak keeps in lower case.
func modelFrom(member *rustrakapi.TeamMemberResponse) model {
	return model{
		Email:     types.StringValue(member.Email),
		ID:        types.Int64Value(int64(member.Id)),
		Role:      types.StringValue(string(member.Role)),
		Active:    types.BoolValue(member.IsActive),
		Primary:   types.BoolValue(member.IsPrimary),
		TwoFactor: types.BoolValue(member.TwoFactorEnabled),
	}
}

// stateFrom copies a user returned by the API into the resource's state.
// The email is kept in lower case: an account created before Rustrak
// normalised addresses may still hold capitals, Rustrak compares addresses
// without regard to case, and the configuration must spell the address in
// lower case, so any other spelling would replace, and delete, the account.
func stateFrom(member *rustrakapi.TeamMemberResponse) model {
	state := modelFrom(member)
	state.Email = types.StringValue(lowerASCII(member.Email))

	return state
}

// lowerASCII lower-cases the ASCII letters of text, as Rustrak's
// User::normalize_email does, and leaves every other character alone.
func lowerASCII(text string) string {
	return strings.Map(func(char rune) rune {
		if 'A' <= char && char <= 'Z' {
			return char + ('a' - 'A')
		}

		return char
	}, text)
}

// createRequest holds what Rustrak needs to create the account.
func createRequest(plan model) rustrakapi.CreateTeamUser {
	return rustrakapi.CreateTeamUser{
		Email: plan.Email.ValueString(),
		Role:  rustrakapi.UserRole(plan.Role.ValueString()),
	}
}

// accountFor picks the account an email address names, the way Rustrak's
// SSO sign-in does: the address spelled exactly so, otherwise the only one
// that differs from it in the case of ASCII letters. Several of those
// without an exact one are ambiguous, and picking one could give roles to an
// account the person never signs in to.
func accountFor(members []rustrakapi.TeamMemberResponse, email string) (*rustrakapi.TeamMemberResponse, error) {
	var matches []*rustrakapi.TeamMemberResponse

	for i := range members {
		if members[i].Email == email {
			return &members[i], nil
		}

		if lowerASCII(members[i].Email) == lowerASCII(email) {
			matches = append(matches, &members[i])
		}
	}

	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("no user has the email address %q", email)
	case 1:
		return matches[0], nil
	default:
		return nil, fmt.Errorf("%d users have the email address %q in different letter case, and none spells it "+
			"exactly so: import the one the person signs in to by its numeric ID", len(matches), email)
	}
}
