// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// retryTransport retries requests that failed for reasons worth another try.
//
// A 429 is retried for every method: the server rejected the request before
// doing anything. Network errors and 502, 503 and 504 are retried only for
// methods this provider uses idempotently (everything except POST), because
// a POST that timed out at a proxy may already have created the object.
//
// Each attempt has a deadline of its own, so waiting for a rate limit never
// uses up the time of the attempt after it. An attempt that misses its
// deadline counts as a network error; a server that never answers therefore
// fails a request after maxAttempts deadlines and the waits between them.
type retryTransport struct {
	next        http.RoundTripper
	maxAttempts int
	// attemptTimeout limits one attempt, from sending the request until its
	// response body is closed; zero means no limit.
	attemptTimeout time.Duration
	minBackoff     time.Duration
	maxBackoff     time.Duration
}

func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	for attempt := 1; ; attempt++ {
		resp, err := t.send(req)
		if attempt >= t.maxAttempts || !t.shouldRetry(req, resp, err) {
			return resp, err
		}

		wait := t.backoff(attempt, resp)
		discard(resp)

		if err := sleep(req.Context(), wait); err != nil {
			return nil, err
		}

		req, err = rewind(req)
		if err != nil {
			return nil, err
		}
	}
}

// send makes one attempt. Its deadline lasts until the response body is
// closed, so reading the body counts towards it. req itself keeps the
// caller's context for the decision to retry and for the next attempt.
func (t *retryTransport) send(req *http.Request) (*http.Response, error) {
	if t.attemptTimeout <= 0 {
		return t.next.RoundTrip(req)
	}

	ctx, cancel := context.WithTimeout(req.Context(), t.attemptTimeout)

	resp, err := t.next.RoundTrip(req.WithContext(ctx))
	if err != nil {
		cancel()

		if errors.Is(ctx.Err(), context.DeadlineExceeded) && req.Context().Err() == nil {
			return nil, fmt.Errorf("no response within %s: %w", t.attemptTimeout, err)
		}

		return nil, err
	}

	resp.Body = &cancelOnClose{ReadCloser: resp.Body, cancel: cancel}

	return resp, nil
}

// cancelOnClose ends an attempt's deadline when its response body is closed.
type cancelOnClose struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *cancelOnClose) Close() error {
	err := b.ReadCloser.Close()
	b.cancel()

	return err
}

func (t *retryTransport) shouldRetry(req *http.Request, resp *http.Response, err error) bool {
	if req.Context().Err() != nil {
		return false
	}

	if err != nil {
		return req.Method != http.MethodPost && !errors.Is(err, context.Canceled)
	}

	switch resp.StatusCode {
	case http.StatusTooManyRequests:
		return true
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return req.Method != http.MethodPost
	}

	return false
}

// backoff doubles from minBackoff up to maxBackoff and honours a Retry-After
// header given in seconds.
func (t *retryTransport) backoff(attempt int, resp *http.Response) time.Duration {
	if resp != nil {
		if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && seconds >= 0 {
			return min(time.Duration(seconds)*time.Second, t.maxBackoff)
		}
	}

	wait := t.minBackoff << (attempt - 1)
	if wait <= 0 || wait > t.maxBackoff {
		return t.maxBackoff
	}

	return wait
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// maxDrainBytes limits how much of a discarded response body is read so its
// connection can be reused.
const maxDrainBytes = 64 << 10

// discard drains and closes a response that is about to be retried.
func discard(resp *http.Response) {
	if resp == nil {
		return
	}

	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrainBytes))
	_ = resp.Body.Close()
}

// rewind returns req with a fresh body for another attempt.
func rewind(req *http.Request) (*http.Request, error) {
	if req.Body == nil || req.Body == http.NoBody {
		return req, nil
	}

	if req.GetBody == nil {
		return nil, fmt.Errorf("cannot retry %s %s: request body is not rewindable", req.Method, req.URL.Redacted())
	}

	body, err := req.GetBody()
	if err != nil {
		return nil, fmt.Errorf("rewinding request body: %w", err)
	}

	clone := req.Clone(req.Context())
	clone.Body = body

	return clone, nil
}
