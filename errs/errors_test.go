package errs

import (
	"errors"
	"net/http"
	"testing"
)

func TestNewHTTPErrorRedactsCredentialHeaders(t *testing.T) {
	h := http.Header{
		"Authorization":   {"Key secret-key"},
		"X-Fal-Cdn-Token": {"cdn-secret"},
		"Content-Type":    {"application/json"},
	}
	e := NewHTTPError(403, []byte(`{"detail":"nope","error_type":"forbidden"}`), h)
	if e.StatusCode != http.StatusForbidden {
		t.Errorf("StatusCode = %d, want 403", e.StatusCode)
	}
	if e.Message != "nope" {
		t.Errorf("Message = %q, want %q", e.Message, "nope")
	}
	if e.ErrorType != "forbidden" {
		t.Errorf("ErrorType = %q, want %q", e.ErrorType, "forbidden")
	}
	if got := e.Headers.Get("Authorization"); got != "[REDACTED]" {
		t.Errorf("Authorization = %q, want [REDACTED]", got)
	}
	if got := e.Headers.Get("X-Fal-Cdn-Token"); got != "[REDACTED]" {
		t.Errorf("X-Fal-Cdn-Token = %q, want [REDACTED]", got)
	}
	if got := e.Headers.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want it preserved", got)
	}
}

func TestNewHTTPErrorAsMatches(t *testing.T) {
	var err error = NewHTTPError(500, []byte("boom"), nil)
	var he *HTTPError
	if !errors.As(err, &he) {
		t.Fatal("errors.As did not match *HTTPError")
	}
	if he.Message != "boom" {
		t.Errorf("Message = %q, want boom", he.Message)
	}
}
