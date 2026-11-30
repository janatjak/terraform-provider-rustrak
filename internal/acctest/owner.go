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

// createOwnerToken signs in with a session, the way the dashboard does, and
// creates an API token with it.
func createOwnerToken(ctx context.Context) (string, error) {
	email, password, found := strings.Cut(os.Getenv(EnvOwner), ":")
	if !found {
		return "", fmt.Errorf("%s must be set to <email>:<password>", EnvOwner)
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		return "", err
	}

	api, err := rustrakapi.NewClientWithResponses(os.Getenv(provider.EnvEndpoint),
		rustrakapi.WithHTTPClient(&http.Client{Jar: jar, Timeout: 30 * time.Second}))
	if err != nil {
		return "", err
	}

	login, err := api.AuthLoginWithResponse(ctx, rustrakapi.LoginRequest{Email: email, Password: password})
	if err != nil {
		return "", err
	}

	if err := client.Check(login.HTTPResponse, login.Body, http.StatusOK); err != nil {
		return "", fmt.Errorf("signing in as %s: %w", email, err)
	}

	created, err := api.TokensCreateWithResponse(ctx, rustrakapi.CreateAuthToken{
		Description: nullable.NewNullableWithValue("terraform-provider-rustrak acceptance tests"),
	})
	if err != nil {
		return "", err
	}

	if err := client.Check(created.HTTPResponse, created.Body, http.StatusCreated); err != nil {
		return "", fmt.Errorf("creating a token as %s: %w", email, err)
	}

	if created.JSON201 == nil || created.JSON201.Token == "" {
		return "", errors.New("the new token came back without its value")
	}

	return created.JSON201.Token, nil
}
