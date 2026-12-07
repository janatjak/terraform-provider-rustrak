// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"errors"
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

// roundTripFunc lets a test stand in for the transport the retries wrap.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// closeHook is a response body that runs onClose when it is closed. The retry
// transport closes a response only once it has chosen to retry, right before
// it waits for the next attempt.
type closeHook struct {
	io.Reader
	onClose func()
}

func (b closeHook) Close() error {
	b.onClose()

	return nil
}

// unavailableTransport answers every attempt with a 503, counting the
// attempts in calls. onAnswer runs before the answer is returned and onClose
// when the transport closes it.
func unavailableTransport(calls *atomic.Int32, onAnswer, onClose func()) *retryTransport {
	return &retryTransport{
		next: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls.Add(1)
			onAnswer()

			return &http.Response{
				StatusCode: http.StatusServiceUnavailable,
				Header:     http.Header{},
				Body:       closeHook{Reader: strings.NewReader(""), onClose: onClose},
				Request:    req,
			}, nil
		}),
		maxAttempts: 10,
		minBackoff:  time.Hour,
		maxBackoff:  time.Hour,
	}
}

// A context cancelled after the transport chose to retry ends the wait for
// the next attempt with the context's error.
func TestRetryTransportStopsWaitingOnCancel(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	var calls atomic.Int32

	transport := unavailableTransport(&calls, func() {}, cancel)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://rustrak.invalid", nil)

	// The wait lasts an hour, so run the request aside and fail the test
	// instead of hanging it when cancelling does not end the wait.
	done := make(chan error, 1)

	go func() {
		resp, err := transport.RoundTrip(req)
		if resp != nil {
			_ = resp.Body.Close()
		}

		done <- err
	}()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the wait did not stop after the context was cancelled")
	}

	if n := calls.Load(); n != 1 {
		t.Errorf("made %d attempts, want 1", n)
	}
}

// A context cancelled while an attempt is in flight makes the transport
// return that attempt's answer instead of retrying.
func TestRetryTransportDoesNotRetryAfterCancel(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	var calls atomic.Int32

	transport := unavailableTransport(&calls, cancel, func() {})
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://rustrak.invalid", nil)

	resp, err := transport.RoundTrip(req)
	if err != nil {
		t.Fatalf("err = %v, want the first answer", err)
	}

	_ = resp.Body.Close()

	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusServiceUnavailable)
	}

	if n := calls.Load(); n != 1 {
		t.Errorf("made %d attempts, want 1", n)
	}
}
