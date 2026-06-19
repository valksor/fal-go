// Package errs holds the SDK's error types. They are re-exported from the
// top-level fal package (fal.Error, fal.HTTPError, ...) via type aliases, so most
// callers never import this package directly; it exists so that the transport,
// auth and feature packages can construct and match the same error values without
// a dependency on the facade.
package errs

import (
	"encoding/json"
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
// For security, HTTPError never carries request headers, and credential-bearing
// response headers are redacted before being stored in Headers. Construct it only
// via NewHTTPError, which applies that redaction; never build it directly, and do
// not mutate Headers after construction (doing so could reintroduce a credential
// that redaction removed).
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

// NewHTTPError builds a redacted *HTTPError from a non-2xx response's status,
// body and headers. It is the only constructor: redaction of the credential
// headers happens here, so an HTTPError can never escape with a live token.
//
// The error type is taken from the X-Fal-Error-Type header, then overridden by an
// "error_type" field in the JSON body if present. The message is the body's
// "detail" field (string or raw JSON) when present, otherwise the raw body.
func NewHTTPError(statusCode int, data []byte, header http.Header) *HTTPError {
	msg := string(data)
	errType := header.Get("X-Fal-Error-Type")
	var body struct {
		Detail    json.RawMessage `json:"detail"`
		ErrorType string          `json:"error_type"`
	}
	if json.Unmarshal(data, &body) == nil {
		if body.ErrorType != "" {
			errType = body.ErrorType
		}
		if len(body.Detail) > 0 {
			var s string
			if json.Unmarshal(body.Detail, &s) == nil {
				msg = s
			} else {
				msg = string(body.Detail)
			}
		}
	}

	return &HTTPError{
		Message:    msg,
		StatusCode: statusCode,
		Headers:    redactHeaders(header),
		ErrorType:  errType,
	}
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
