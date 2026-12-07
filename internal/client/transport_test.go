// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testClient() *http.Client {
	return &http.Client{Transport: &retryTransport{
		next:        http.DefaultTransport,
		maxAttempts: 3,
		minBackoff:  time.Millisecond,
		maxBackoff:  5 * time.Millisecond,
	}}
}

// flakyServer answers failStatus to the first failures requests, then 200
// echoing the request body.
func flakyServer(t *testing.T, failStatus, failures int) (*httptest.Server, *atomic.Int32) {
	t.Helper()

	var calls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		body, _ := io.ReadAll(r.Body)

		if int(n) <= failures {
			w.WriteHeader(failStatus)
			return
		}

		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)

	return srv, &calls
}

func do(t *testing.T, method, url, body string) *http.Response {
	t.Helper()

	req, err := http.NewRequestWithContext(context.Background(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	resp, err := testClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = resp.Body.Close() })

	return resp
}

func TestRetryTransport(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		method     string
		failStatus int
		failures   int
		wantStatus int
		wantCalls  int32
	}{
		"429 is retried for POST":            {http.MethodPost, http.StatusTooManyRequests, 1, http.StatusOK, 2},
		"502 is retried for PATCH":           {http.MethodPatch, http.StatusBadGateway, 2, http.StatusOK, 3},
		"502 is not retried for POST":        {http.MethodPost, http.StatusBadGateway, 1, http.StatusBadGateway, 1},
		"500 is never retried":               {http.MethodGet, http.StatusInternalServerError, 1, http.StatusInternalServerError, 1},
		"gives up after maxAttempts":         {http.MethodGet, http.StatusServiceUnavailable, 5, http.StatusServiceUnavailable, 3},
		"404 is returned without retrying":   {http.MethodGet, http.StatusNotFound, 1, http.StatusNotFound, 1},
		"success needs no retry":             {http.MethodPut, http.StatusOK, 0, http.StatusOK, 1},
		"504 is retried for DELETE":          {http.MethodDelete, http.StatusGatewayTimeout, 1, http.StatusOK, 2},
		"429 followed by success keeps body": {http.MethodPut, http.StatusTooManyRequests, 2, http.StatusOK, 3},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			srv, calls := flakyServer(t, tc.failStatus, tc.failures)

			resp := do(t, tc.method, srv.URL, `{"name":"x"}`)
			if resp.StatusCode != tc.wantStatus {
				t.Errorf("status = %d, want %d", resp.StatusCode, tc.wantStatus)
			}

			if got := calls.Load(); got != tc.wantCalls {
				t.Errorf("calls = %d, want %d", got, tc.wantCalls)
			}

			if tc.wantStatus == http.StatusOK {
				body, _ := io.ReadAll(resp.Body)
				if string(body) != `{"name":"x"}` {
					t.Errorf("body after retries = %q, want the original request body", body)
				}
			}
		})
	}
}

func TestRetryTransportHonoursRetryAfter(t *testing.T) {
	t.Parallel()

	rt := &retryTransport{minBackoff: time.Millisecond, maxBackoff: 10 * time.Second}

	resp := &http.Response{Header: http.Header{"Retry-After": []string{"3"}}}
	if got := rt.backoff(1, resp); got != 3*time.Second {
		t.Errorf("backoff with Retry-After: 3 = %v, want 3s", got)
	}

	resp.Header.Set("Retry-After", "60")

	if got := rt.backoff(1, resp); got != 10*time.Second {
		t.Errorf("backoff is capped at maxBackoff, got %v", got)
	}

	if got := rt.backoff(3, nil); got != 4*time.Millisecond {
		t.Errorf("exponential backoff for attempt 3 = %v, want 4ms", got)
	}
}

// A cancelled context stops the wait before the next attempt. Cancelling can
// also land after the first answer arrived but before the transport chose to
// retry; the transport then returns that answer. Either way it stops at once
// and makes no second attempt.
func TestRetryTransportStopsOnCancel(t *testing.T) {
	t.Parallel()

	srv, calls := flakyServer(t, http.StatusServiceUnavailable, 10)

	client := &http.Client{Transport: &retryTransport{
		next:        http.DefaultTransport,
		maxAttempts: 10,
		minBackoff:  time.Hour,
		maxBackoff:  time.Hour,
	}}

	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)

	type result struct {
		status int
		err    error
	}

	done := make(chan result, 1)

	go func() {
		resp, err := client.Do(req)
		if resp == nil {
			done <- result{err: err}
			return
		}

		_ = resp.Body.Close()
		done <- result{status: resp.StatusCode, err: err}
	}()

	for calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}

	// Give the transport time to reach its wait, so the test usually covers
	// cancelling it.
	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case got := <-done:
		if got.err == nil && got.status != http.StatusServiceUnavailable {
			t.Fatalf("got status %d and no error, want an error or the first answer", got.status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("request did not stop after the context was cancelled")
	}

	if n := calls.Load(); n != 1 {
		t.Errorf("made %d attempts, want 1", n)
	}
}
