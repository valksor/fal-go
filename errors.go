package fal

import (
	"fmt"
	"net/http"
	"time"
)

// Error is the base error type for the SDK. It mirrors fal_client.FalClientError.
//
// HTTPError, TimeoutError and MissingCredentialsError are distinct concrete types
// rather than wrappers of Error; use errors.As to inspect them.
type Error struct {
	Message string
}

func (e *Error) Error() string { return e.Message }

// HTTPError is returned when the API responds with a non-2xx status. It mirrors
// fal_client.FalClientHTTPError.
//
// For security, HTTPError never carries request headers, and any Authorization
// header present on the response is redacted before being stored in Headers.
type HTTPError struct {
	Message    string
	StatusCode int
	Headers    http.Header
	ErrorType  string
}

func (e *HTTPError) Error() string {
	if e.ErrorType != "" {
		return fmt.Sprintf("fal: http %d (%s): %s", e.StatusCode, e.ErrorType, e.Message)
	}
	return fmt.Sprintf("fal: http %d: %s", e.StatusCode, e.Message)
}

// TimeoutError is returned when subscribe exceeds its client timeout. It mirrors
// fal_client.FalClientTimeoutError.
type TimeoutError struct {
	Timeout   time.Duration
	RequestID string
}

func (e *TimeoutError) Error() string {
	if e.RequestID != "" {
		return fmt.Sprintf("fal: request %s timed out after %s", e.RequestID, e.Timeout)
	}
	return fmt.Sprintf("fal: timed out after %s", e.Timeout)
}

// MissingCredentialsError is returned when no fal credentials can be resolved.
type MissingCredentialsError struct {
	Message string
}

func (e *MissingCredentialsError) Error() string {
	if e.Message != "" {
		return "fal: missing credentials: " + e.Message
	}
	return "fal: missing credentials: set FAL_KEY (or FAL_KEY_ID + FAL_KEY_SECRET), or run `fal auth login`"
}

// redactHeaders returns a copy of h with credential-bearing headers masked, so a
// header set is never leaked through a logged error value.
func redactHeaders(h http.Header) http.Header {
	if h == nil {
		return nil
	}
	out := make(http.Header, len(h))
	for k, v := range h {
		ck := http.CanonicalHeaderKey(k)
		switch ck {
		case "Authorization", "X-Fal-Cdn-Token":
			out[ck] = []string{"[REDACTED]"}
		default:
			out[ck] = append([]string(nil), v...)
		}
	}
	return out
}
