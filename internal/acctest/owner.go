// SPDX-License-Identifier: MPL-2.0

package acctest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/oapi-codegen/nullable"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/provider"
)

// EnvOwner holds "<email>:<password>" of the instance's owner
// (CREATE_SUPERUSER in docker-compose.test.yml).
const EnvOwner = "RUSTRAK_ACC_OWNER"

var (
	ownerTokenOnce  sync.Once
	ownerTokenValue string
	errOwnerToken   error
)

// OwnerToken returns an API token that belongs to the instance's owner.
// Some actions, such as inviting people, need a token of a user; the
// bootstrap token belongs to nobody. The token is created once per test
// binary by signing in as the owner.
func OwnerToken(t *testing.T) string {
	t.Helper()
	requireInstance(t)

	ownerTokenOnce.Do(func() {
		ownerTokenValue, errOwnerToken = createOwnerToken(context.Background())
	})

	if errOwnerToken != nil {
		t.Fatalf("getting a token of the instance's owner: %s", errOwnerToken)
	}

	return ownerTokenValue
}

// OwnerClient returns an API client that acts as the instance's owner.
func OwnerClient(t *testing.T) *client.Client {
	t.Helper()

	c, err := client.New(client.Config{
		Endpoint: os.Getenv(provider.EnvEndpoint),
		Token:    OwnerToken(t),
	})
	if err != nil {
		t.Fatalf("creating API client: %s", err)
	}

	return c
}

// RestrictedToken returns a token of the instance's owner that holds only
// permissions, on projectIDs, for tests of what the provider does with less
// access. Every permission must be one its resource supports: Rustrak
// refuses any other.
func RestrictedToken(t *testing.T, permissions []rustrakapi.Permission, projectIDs []int32) string {
	t.Helper()
	requireInstance(t)

	email, password, found := strings.Cut(os.Getenv(EnvOwner), ":")
	if !found {
		t.Fatalf("%s must be set to <email>:<password>", EnvOwner)
	}

	ctx := context.Background()

	api, err := signIn(ctx, email, password)
	if err != nil {
		t.Fatal(err)
	}

	token, err := createToken(ctx, api, rustrakapi.CreateAuthToken{
		Description: nullable.NewNullableWithValue("terraform-provider-rustrak acceptance tests, restricted"),
		Permissions: nullable.NewNullableWithValue(permissions),
		ProjectIds:  nullable.NewNullableWithValue(projectIDs),
	})
	if err != nil {
		t.Fatalf("creating the restricted token: %s", err)
	}

	return token
}

// createOwnerToken creates a token with everything the owner may do.
func createOwnerToken(ctx context.Context) (string, error) {
	email, password, found := strings.Cut(os.Getenv(EnvOwner), ":")
	if !found {
		return "", fmt.Errorf("%s must be set to <email>:<password>", EnvOwner)
	}

	api, err := signIn(ctx, email, password)
	if err != nil {
		return "", err
	}

	return createToken(ctx, api, rustrakapi.CreateAuthToken{
		Description: nullable.NewNullableWithValue("terraform-provider-rustrak acceptance tests"),
	})
}

// signIn starts a session the way the dashboard does. A token created there
// belongs to the owner; one the bootstrap token created would belong to
// nobody, like the bootstrap token itself.
func signIn(ctx context.Context, email, password string) (*rustrakapi.ClientWithResponses, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}

	api, err := rustrakapi.NewClientWithResponses(os.Getenv(provider.EnvEndpoint),
		rustrakapi.WithHTTPClient(&http.Client{Jar: jar, Timeout: 30 * time.Second}))
	if err != nil {
		return nil, err
	}

	login, err := api.AuthLoginWithResponse(ctx, rustrakapi.LoginRequest{Email: email, Password: password})
	if err != nil {
		return nil, err
	}

	if err := client.Check(login.HTTPResponse, login.Body, http.StatusOK); err != nil {
		return nil, fmt.Errorf("signing in as %s: %w", email, err)
	}

	return api, nil
}

func createToken(ctx context.Context, api *rustrakapi.ClientWithResponses, body rustrakapi.CreateAuthToken) (string, error) {
	created, err := api.TokensCreateWithResponse(ctx, body)
	if err != nil {
		return "", err
	}

	if err := client.Check(created.HTTPResponse, created.Body, http.StatusCreated); err != nil {
		return "", fmt.Errorf("creating a token: %w", err)
	}

	if created.JSON201 == nil || created.JSON201.Token == "" {
		return "", errors.New("the new token came back without its value")
	}

	return created.JSON201.Token, nil
}
