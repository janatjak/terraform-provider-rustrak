// SPDX-License-Identifier: MPL-2.0

// Package client connects to the Rustrak API: it wraps the generated client
// in package rustrakapi with authentication, retries and error handling.
//
// The generated client is built from Rustrak's OpenAPI document, which is
// referenced by URL (api/openapi.url) and never committed; run
// `make api-generate` after changing the pinned version.
package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

// MinServerVersion is the oldest Rustrak release this provider is tested against.
const MinServerVersion = "0.38.2"

// Config holds what is needed to reach a Rustrak instance.
type Config struct {
	// Endpoint is the instance's base URL, e.g. https://rustrak.example.com.
	Endpoint string
	// Token is an API token (40 lowercase hex characters).
	Token string
	// UserAgent is sent with every request.
	UserAgent string
	// HTTPClient replaces the default transport; meant for tests.
	HTTPClient *http.Client
}

// Client is a configured connection to one Rustrak instance.
type Client struct {
	API      *rustrakapi.ClientWithResponses
	Endpoint string
}

// New validates cfg and builds a client. It does not contact the server.
func New(cfg Config) (*Client, error) {
	endpoint, err := NormalizeEndpoint(cfg.Endpoint)
	if err != nil {
		return nil, err
	}

	if cfg.Token == "" {
		return nil, errors.New("token must not be empty")
	}

	httpClient := cfg.HTTPClient
	if httpClient == nil {
		// No http.Client.Timeout: it would cover every attempt and the waits
		// between them, so a rate-limited request could run out of time
		// while waiting to retry.
		httpClient = &http.Client{
			Transport: &retryTransport{
				next:           http.DefaultTransport,
				maxAttempts:    5,
				attemptTimeout: 60 * time.Second,
				minBackoff:     500 * time.Millisecond,
				maxBackoff:     15 * time.Second,
			},
		}
	}

	api, err := rustrakapi.NewClientWithResponses(endpoint,
		rustrakapi.WithHTTPClient(httpClient),
		rustrakapi.WithRequestEditorFn(func(_ context.Context, req *http.Request) error {
			req.Header.Set("Authorization", "Bearer "+cfg.Token)

			if cfg.UserAgent != "" {
				req.Header.Set("User-Agent", cfg.UserAgent)
			}

			return nil
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("creating API client: %w", err)
	}

	return &Client{API: api, Endpoint: endpoint}, nil
}

// NormalizeEndpoint checks that endpoint is an absolute http(s) URL and
// strips a trailing slash.
func NormalizeEndpoint(endpoint string) (string, error) {
	if endpoint == "" {
		return "", errors.New("endpoint must not be empty")
	}

	u, err := url.Parse(endpoint)
	if err != nil {
		return "", fmt.Errorf("endpoint %q is not a valid URL: %w", endpoint, err)
	}

	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("endpoint %q must start with http:// or https://", endpoint)
	}

	if u.Host == "" {
		return "", fmt.Errorf("endpoint %q has no host", endpoint)
	}

	if u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("endpoint %q must not contain a query or fragment", endpoint)
	}

	return strings.TrimRight(u.String(), "/"), nil
}

// ServerVersion returns the version reported by GET /health/version.
func (c *Client) ServerVersion(ctx context.Context) (string, error) {
	resp, err := c.API.HealthVersionWithResponse(ctx)
	if err != nil {
		return "", err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return "", err
	}

	if resp.JSON200 == nil || resp.JSON200.Version == "" {
		return "", errors.New("GET /health/version returned no version")
	}

	return resp.JSON200.Version, nil
}

// VersionSupported reports whether version is at least MinServerVersion.
// A version that cannot be parsed counts as supported, so a development
// build of Rustrak does not produce a misleading warning.
func VersionSupported(version string) bool {
	v := "v" + strings.TrimPrefix(version, "v")
	if !semver.IsValid(v) {
		return true
	}

	return semver.Compare(v, "v"+MinServerVersion) >= 0
}
