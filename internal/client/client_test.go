// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

func TestNormalizeEndpoint(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		in      string
		want    string
		wantErr string
	}{
		"plain":            {in: "https://rustrak.example.com", want: "https://rustrak.example.com"},
		"trailing slash":   {in: "https://rustrak.example.com/", want: "https://rustrak.example.com"},
		"with path prefix": {in: "http://localhost:8080/rustrak/", want: "http://localhost:8080/rustrak"},
		"empty":            {in: "", wantErr: "must not be empty"},
		"no scheme":        {in: "rustrak.example.com", wantErr: "must start with http"},
		"other scheme":     {in: "ftp://rustrak.example.com", wantErr: "must start with http"},
		"query":            {in: "https://rustrak.example.com/?a=b", wantErr: "query or fragment"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := NormalizeEndpoint(tc.in)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("NormalizeEndpoint(%q) error = %v, want one containing %q", tc.in, err, tc.wantErr)
				}

				return
			}

			if err != nil || got != tc.want {
				t.Fatalf("NormalizeEndpoint(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
			}
		})
	}
}

func TestVersionSupported(t *testing.T) {
	t.Parallel()

	tests := map[string]bool{
		MinServerVersion: true,
		"0.42.1":         true,
		"1.0.0":          true,
		"v0.42.0":        true,
		"0.41.0":         false,
		"0.40.2":         false,
		"0.40.1":         false,
		"0.40.0":         false,
		"0.39.1":         false,
		"0.39.0":         false,
		"0.38.2":         false,
		"0.38.1":         false,
		"0.38.0":         false,
		"0.37.0":         false,
		"0.36.1":         false,
		"0.35.9":         false,
		"0.19.1":         false,
		"dev":            true,
	}
	for version, want := range tests {
		if got := VersionSupported(version); got != want {
			t.Errorf("VersionSupported(%q) = %v, want %v", version, got, want)
		}
	}
}

func TestServerVersionSendsTokenAndUserAgent(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health/version" {
			http.NotFound(w, r)
			return
		}

		if got := r.Header.Get("Authorization"); got != "Bearer secret-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"type":"unauthorized","message":"bad token"}}`))

			return
		}

		if got := r.Header.Get("User-Agent"); got != "test-agent" {
			t.Errorf("User-Agent = %q, want test-agent", got)
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":"0.42.0"}`))
	}))
	defer srv.Close()

	c, err := New(Config{Endpoint: srv.URL + "/", Token: "secret-token", UserAgent: "test-agent"})
	if err != nil {
		t.Fatal(err)
	}

	got, err := c.ServerVersion(context.Background())
	if err != nil || got != "0.42.0" {
		t.Fatalf("ServerVersion() = %q, %v; want 0.42.0", got, err)
	}

	bad, err := New(Config{Endpoint: srv.URL, Token: "wrong"})
	if err != nil {
		t.Fatal(err)
	}

	_, err = bad.ServerVersion(context.Background())
	if err == nil || !strings.Contains(err.Error(), "HTTP 401: bad token") {
		t.Fatalf("ServerVersion() with a wrong token error = %v, want HTTP 401: bad token", err)
	}
}

func TestCheckParsesFieldErrors(t *testing.T) {
	t.Parallel()

	req := httptest.NewRequest(http.MethodPost, "/api/projects", nil)
	resp := &http.Response{StatusCode: http.StatusBadRequest, Request: req}
	body := []byte(`{"error":{"type":"validation","message":"Invalid input","fields":[{"field":"slug","code":"invalid","message":"too long"},{"field":"name","code":"required"}]}}`)

	err := Check(resp, body, http.StatusCreated)

	want := "POST /api/projects: HTTP 400: Invalid input (slug: too long; name: required)"
	if err == nil || err.Error() != want {
		t.Fatalf("Check() = %v, want %q", err, want)
	}

	if IsNotFound(err) || IsConflict(err) {
		t.Fatal("a 400 must not count as not found or conflict")
	}

	if Check(&http.Response{StatusCode: http.StatusCreated}, nil, http.StatusCreated) != nil {
		t.Fatal("an expected status must not be an error")
	}
}

func TestConflictOn(t *testing.T) {
	t.Parallel()

	req := httptest.NewRequest(http.MethodPost, "/api/projects", nil)
	nameTaken := []byte(`{"error":{"type":"conflict","message":"Project with name 'api' already exists","fields":[{"field":"name","code":"already_exists"}]}}`)

	conflict := Check(&http.Response{StatusCode: http.StatusConflict, Request: req}, nameTaken, http.StatusCreated)
	if !ConflictOn(conflict, "name") || ConflictOn(conflict, "slug") {
		t.Errorf("ConflictOn(%v) must name only the field in the body", conflict)
	}

	invalid := Check(&http.Response{StatusCode: http.StatusBadRequest, Request: req}, nameTaken, http.StatusCreated)
	if ConflictOn(invalid, "name") {
		t.Error("a 400 must not count as a conflict")
	}
}

// The default client limits each attempt, not the request as a whole: an
// http.Client.Timeout would also cover the waits between attempts.
func TestNewLimitsEachAttempt(t *testing.T) {
	t.Parallel()

	c, err := New(Config{Endpoint: "http://rustrak.invalid", Token: "token"})
	if err != nil {
		t.Fatal(err)
	}

	generated, ok := c.API.ClientInterface.(*rustrakapi.Client)
	if !ok {
		t.Fatalf("API wraps %T, want *rustrakapi.Client", c.API.ClientInterface)
	}

	httpClient, ok := generated.Client.(*http.Client)
	if !ok {
		t.Fatalf("the generated client uses %T, want *http.Client", generated.Client)
	}

	if httpClient.Timeout != 0 {
		t.Errorf("http.Client.Timeout = %s, want none", httpClient.Timeout)
	}

	transport, ok := httpClient.Transport.(*retryTransport)
	if !ok {
		t.Fatalf("transport = %T, want *retryTransport", httpClient.Transport)
	}

	if transport.attemptTimeout <= 0 {
		t.Error("attempts have no deadline")
	}
}
