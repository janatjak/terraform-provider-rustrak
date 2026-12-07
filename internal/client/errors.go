// SPDX-License-Identifier: MPL-2.0

package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

// APIError is a response from Rustrak with an unexpected status code.
type APIError struct {
	Method     string
	Path       string
	StatusCode int
	// Type and Message come from Rustrak's error body when it has one.
	Type    string
	Message string
	// Fields lists the fields Rustrak refused, when it names them.
	Fields []FieldError
}

// FieldError is one field Rustrak refused, and why.
type FieldError struct {
	Field  string
	Reason string
}

func (e *APIError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s: HTTP %d", e.Method, e.Path, e.StatusCode)

	if e.Message != "" {
		fmt.Fprintf(&b, ": %s", e.Message)
	}

	if len(e.Fields) > 0 {
		reasons := make([]string, len(e.Fields))
		for i, field := range e.Fields {
			reasons[i] = field.Field + ": " + field.Reason
		}

		fmt.Fprintf(&b, " (%s)", strings.Join(reasons, "; "))
	}

	return b.String()
}

// IsNotFound reports whether err is a 404 from Rustrak.
func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}

// IsForbidden reports whether err is a 403 from Rustrak.
func IsForbidden(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden
}

// IsConflict reports whether err is a 409 from Rustrak.
func IsConflict(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict
}

// ConflictOn reports whether err is a 409 from Rustrak that names field as
// the one already taken.
func ConflictOn(err error, field string) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusConflict {
		return false
	}

	return slices.ContainsFunc(apiErr.Fields, func(refused FieldError) bool { return refused.Field == field })
}

// Check returns an *APIError unless the response has one of the expected
// status codes. The body is parsed as Rustrak's ErrorResponse when possible.
func Check(resp *http.Response, body []byte, expected ...int) error {
	if resp == nil {
		return errors.New("rustrak: no response")
	}

	if slices.Contains(expected, resp.StatusCode) {
		return nil
	}

	apiErr := &APIError{StatusCode: resp.StatusCode}

	if resp.Request != nil {
		apiErr.Method = resp.Request.Method
		apiErr.Path = resp.Request.URL.Path
	}

	if !apiErr.readErrorResponse(body) {
		apiErr.Message = truncate(strings.TrimSpace(string(body)), maxBodyInError)
	}

	return apiErr
}

// maxBodyInError limits how much of a non-JSON error body ends up in an error.
const maxBodyInError = 512

// readErrorResponse fills e from Rustrak's ErrorResponse JSON and reports
// whether body was one.
func (e *APIError) readErrorResponse(body []byte) bool {
	var parsed rustrakapi.ErrorResponse

	if err := json.Unmarshal(body, &parsed); err != nil || parsed.Error.Message == "" {
		return false
	}

	e.Type = parsed.Error.Type
	e.Message = parsed.Error.Message

	if parsed.Error.Fields == nil {
		return true
	}

	for _, field := range *parsed.Error.Fields {
		reason := string(field.Code)
		if field.Message != nil && *field.Message != "" {
			reason = *field.Message
		}

		e.Fields = append(e.Fields, FieldError{Field: field.Field, Reason: reason})
	}

	return true
}

// truncate shortens s to at most limit bytes without splitting a character.
func truncate(s string, limit int) string {
	if len(s) <= limit {
		return s
	}

	return strings.ToValidUTF8(s[:limit], "") + "…"
}

// decoded returns the JSON body the generated client decoded, or an error
// when a response with the expected status had none (for example because a
// proxy answered with HTML).
func decoded[T any](value *T, operation string) (*T, error) {
	if value == nil {
		return nil, fmt.Errorf("%s: the response has no JSON body", operation)
	}

	return value, nil
}
