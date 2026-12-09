// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

// ListRoles returns every role of the instance. Rustrak has no endpoint for
// a single role.
func (c *Client) ListRoles(ctx context.Context) ([]rustrakapi.Role, error) {
	resp, err := c.API.RolesListWithResponse(ctx)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	return decodedList(resp.JSON200, "GET /api/roles")
}

// GetRole returns the role with id, or an *APIError with status 404.
func (c *Client) GetRole(ctx context.Context, id int32) (*rustrakapi.Role, error) {
	roles, err := c.ListRoles(ctx)
	if err != nil {
		return nil, err
	}

	for i := range roles {
		if roles[i].Id == id {
			return &roles[i], nil
		}
	}

	return nil, notFound("/api/roles", fmt.Sprintf("no role with id %d", id))
}

// FindRoleByName returns the role called name (names are unique), or an
// *APIError with status 404.
func (c *Client) FindRoleByName(ctx context.Context, name string) (*rustrakapi.Role, error) {
	roles, err := c.ListRoles(ctx)
	if err != nil {
		return nil, err
	}

	for i := range roles {
		if roles[i].Name == name {
			return &roles[i], nil
		}
	}

	return nil, notFound("/api/roles", fmt.Sprintf("no role named %q", name))
}

// CreateRole creates a role.
func (c *Client) CreateRole(ctx context.Context, body rustrakapi.RoleInput) (*rustrakapi.Role, error) {
	resp, err := c.API.RolesCreateWithResponse(ctx, body)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusCreated); err != nil {
		return nil, err
	}

	return decoded(resp.JSON201, "POST /api/roles")
}

// UpdateRole replaces a role's name, description and permissions. Plugin
// permissions left out of body keep their current value.
func (c *Client) UpdateRole(ctx context.Context, id int32, body rustrakapi.RoleInput) (*rustrakapi.Role, error) {
	resp, err := c.API.RolesUpdateWithResponse(ctx, id, body)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	return decoded(resp.JSON200, "PUT /api/roles/{id}")
}

// DeleteRole deletes a role nobody holds.
func (c *Client) DeleteRole(ctx context.Context, id int32) error {
	resp, err := c.API.RolesDeleteWithResponse(ctx, id)
	if err != nil {
		return err
	}

	return Check(resp.HTTPResponse, resp.Body, http.StatusNoContent)
}

// GetUserAccess returns every role the user holds, on every project and on
// each one, and their personal permissions. An unknown user holds nothing.
func (c *Client) GetUserAccess(ctx context.Context, userID int32) (*rustrakapi.UserAccess, error) {
	resp, err := c.API.UsersAssignmentsWithResponse(ctx, userID)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	return decoded(resp.JSON200, "GET /api/users/{id}/assignments")
}

// SetProjectMember sets the roles the user holds on the project; an empty
// list removes them. The response is not returned: it is the project's
// members list, which does not tell a role given on the project from the
// same role held on every project.
func (c *Client) SetProjectMember(ctx context.Context, projectID, userID int32, roleIDs []int32) error {
	resp, err := c.API.MembersUpsertWithResponse(ctx, projectID, rustrakapi.SetProjectMember{
		UserId:  userID,
		RoleIds: roleIDs,
	})
	if err != nil {
		return err
	}

	return Check(resp.HTTPResponse, resp.Body, http.StatusOK)
}

// RemoveProjectMember removes the roles the user holds on the project.
// Roles held on every project and personal permissions stay.
func (c *Client) RemoveProjectMember(ctx context.Context, projectID, userID int32) error {
	resp, err := c.API.MembersRemoveWithResponse(ctx, projectID, userID)
	if err != nil {
		return err
	}

	return Check(resp.HTTPResponse, resp.Body, http.StatusNoContent)
}

// GetTeamMember returns the user with id, or an *APIError with status 404.
// Rustrak has no endpoint for a single user.
func (c *Client) GetTeamMember(ctx context.Context, id int32) (*rustrakapi.TeamMemberResponse, error) {
	members, err := c.ListTeamMembers(ctx)
	if err != nil {
		return nil, err
	}

	for i := range members {
		if members[i].Id == id {
			return &members[i], nil
		}
	}

	return nil, notFound("/api/team", fmt.Sprintf("no user with id %d", id))
}

// FindTeamMemberByEmail returns the user an email address names, or an
// *APIError with status 404. See memberByEmail for how addresses compare.
func (c *Client) FindTeamMemberByEmail(ctx context.Context, email string) (*rustrakapi.TeamMemberResponse, error) {
	members, err := c.ListTeamMembers(ctx)
	if err != nil {
		return nil, err
	}

	return memberByEmail(members, email)
}

// memberByEmail picks the user an email address names. Rustrak lower-cases
// the ASCII letters of an address before storing it, and accounts stored
// before it did may still hold capitals, so addresses compare without
// regard to the case of ASCII letters only: with SQLite, Rustrak keeps
// "Žofie@…" and "žofie@…" as two accounts. Several accounts that differ only
// in ASCII case are ambiguous even when one is spelled exactly so: Rustrak's
// SSO sign-in picks among them by the spelling the identity provider sends,
// which nobody here knows.
func memberByEmail(members []rustrakapi.TeamMemberResponse, email string) (*rustrakapi.TeamMemberResponse, error) {
	var matches []*rustrakapi.TeamMemberResponse

	for i := range members {
		if LowerASCII(members[i].Email) == LowerASCII(email) {
			matches = append(matches, &members[i])
		}
	}

	switch len(matches) {
	case 0:
		return nil, notFound("/api/team", fmt.Sprintf("no user with email %q", email))
	case 1:
		return matches[0], nil
	default:
		return nil, fmt.Errorf("%d users have the email address %q in letter cases that differ: tell them apart "+
			"by their numeric IDs", len(matches), email)
	}
}

// LowerASCII lower-cases the ASCII letters of text, as Rustrak's
// User::normalize_email does, and leaves every other character alone.
func LowerASCII(text string) string {
	return strings.Map(func(char rune) rune {
		if 'A' <= char && char <= 'Z' {
			return char + ('a' - 'A')
		}

		return char
	}, text)
}

// ListTeamMembers returns every user of the instance.
func (c *Client) ListTeamMembers(ctx context.Context) ([]rustrakapi.TeamMemberResponse, error) {
	resp, err := c.API.TeamListWithResponse(ctx)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	return decodedList(resp.JSON200, "GET /api/team")
}

// CreateTeamMember creates the account of someone who will sign in through
// SSO, before their first sign-in. Rustrak refuses it with a 400 when SSO is
// not configured, and with a 409 when the email already has an account or a
// pending invitation.
func (c *Client) CreateTeamMember(ctx context.Context, body rustrakapi.CreateTeamUser) (*rustrakapi.TeamMemberResponse, error) {
	resp, err := c.API.TeamCreateUserWithResponse(ctx, body)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusCreated); err != nil {
		return nil, err
	}

	return decoded(resp.JSON201, "POST /api/team")
}

// UpdateTeamMemberRole changes a user's instance role.
func (c *Client) UpdateTeamMemberRole(ctx context.Context, id int32, role rustrakapi.UserRole) error {
	resp, err := c.API.TeamUpdateRoleWithResponse(ctx, id, rustrakapi.UpdateUserRole{Role: role})
	if err != nil {
		return err
	}

	return Check(resp.HTTPResponse, resp.Body, http.StatusNoContent)
}

// DeleteTeamMember deletes a user's account, and with it their API tokens.
func (c *Client) DeleteTeamMember(ctx context.Context, id int32) error {
	resp, err := c.API.TeamDeleteUserWithResponse(ctx, id)
	if err != nil {
		return err
	}

	return Check(resp.HTTPResponse, resp.Body, http.StatusNoContent)
}

// CreateToken creates an API token. The response is the only one that holds
// the token's value.
func (c *Client) CreateToken(ctx context.Context, body rustrakapi.CreateAuthToken) (*rustrakapi.AuthTokenCreatedResponse, error) {
	resp, err := c.API.TokensCreateWithResponse(ctx, body)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusCreated); err != nil {
		return nil, err
	}

	return decoded(resp.JSON201, "POST /api/tokens")
}

// GetToken returns an API token without its value.
func (c *Client) GetToken(ctx context.Context, id int32) (*rustrakapi.AuthTokenResponse, error) {
	resp, err := c.API.TokensGetWithResponse(ctx, id)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	return decoded(resp.JSON200, "GET /api/tokens/{id}")
}

// DeleteToken revokes an API token.
func (c *Client) DeleteToken(ctx context.Context, id int32) error {
	resp, err := c.API.TokensDeleteWithResponse(ctx, id)
	if err != nil {
		return err
	}

	return Check(resp.HTTPResponse, resp.Body, http.StatusNoContent)
}

// CreateInvitation invites someone to the instance.
func (c *Client) CreateInvitation(ctx context.Context, body rustrakapi.CreateInvitation) (*rustrakapi.InvitationResponse, error) {
	resp, err := c.API.InvitationsCreateWithResponse(ctx, body)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusCreated); err != nil {
		return nil, err
	}

	return decoded(resp.JSON201, "POST /api/invitations")
}

// AcceptInvitation creates the invited user with password. It needs no API
// token; acceptance tests use it to get users into a fresh instance.
func (c *Client) AcceptInvitation(ctx context.Context, token, password string) (*rustrakapi.AcceptInvitationResponse, error) {
	resp, err := c.API.AuthAcceptInvitationWithResponse(ctx, rustrakapi.AcceptInvitation{
		Token:    token,
		Password: password,
	})
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusCreated); err != nil {
		return nil, err
	}

	return decoded(resp.JSON201, "POST /auth/accept-invitation")
}

// decodedList returns the list the generated client decoded.
func decodedList[T any](value *[]T, operation string) ([]T, error) {
	list, err := decoded(value, operation)
	if err != nil {
		return nil, err
	}

	return *list, nil
}

// notFound is the error of a lookup that found nothing, shaped like a 404
// from the API so IsNotFound recognises it.
func notFound(path, message string) *APIError {
	return &APIError{
		Method:     http.MethodGet,
		Path:       path,
		StatusCode: http.StatusNotFound,
		Message:    message,
	}
}
