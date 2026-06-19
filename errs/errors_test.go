package errs

import (
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestNewHTTPErrorDetailNonStringJSON(t *testing.T) {
	t.Parallel()
	// detail is a JSON object, not a plain string — exercises the else branch on line 71.
	e := NewHTTPError(422, []byte(`{"detail":{"loc":["body"],"msg":"bad input"}}`), nil)
	if e.Message != `{"loc":["body"],"msg":"bad input"}` {
		t.Errorf("Message = %q, want raw JSON object", e.Message)
	}
}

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

// ---------------------------------------------------------------------------
// HTTPError.Error()
// ---------------------------------------------------------------------------

func TestHTTPErrorError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		statusCode int
		message    string
		errorType  string
		want       string
	}{
		{
			name:       "with_error_type",
			statusCode: 403,
			message:    "forbidden",
			errorType:  "access_denied",
			want:       "fal: http 403 (access_denied): forbidden",
		},
		{
			name:       "without_error_type",
			statusCode: 500,
			message:    "internal server error",
			errorType:  "",
			want:       "fal: http 500: internal server error",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := &HTTPError{
				StatusCode: tt.statusCode,
				Message:    tt.message,
				ErrorType:  tt.errorType,
			}
			if got := e.Error(); got != tt.want {
				t.Errorf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Error.Error()
// ---------------------------------------------------------------------------

func TestErrorError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		message string
		want    string
	}{
		{name: "non_empty", message: "something went wrong", want: "something went wrong"},
		{name: "empty", message: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := &Error{Message: tt.message}
			if got := e.Error(); got != tt.want {
				t.Errorf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// TimeoutError.Error()
// ---------------------------------------------------------------------------

func TestTimeoutErrorError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		requestID string
		timeout   time.Duration
		want      string
	}{
		{
			name:      "with_request_id",
			requestID: "abc-123",
			timeout:   30 * time.Second,
			want:      "fal: request abc-123 timed out after 30s",
		},
		{
			name:      "without_request_id",
			requestID: "",
			timeout:   5 * time.Minute,
			want:      "fal: timed out after 5m0s",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := &TimeoutError{Timeout: tt.timeout, RequestID: tt.requestID}
			if got := e.Error(); got != tt.want {
				t.Errorf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// MissingCredentialsError.Error()
// ---------------------------------------------------------------------------

func TestMissingCredentialsErrorError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		message string
		want    string
	}{
		{
			name:    "with_message",
			message: "no key provided",
			want:    "fal: missing credentials: no key provided",
		},
		{
			name:    "without_message",
			message: "",
			want:    "fal: missing credentials: set FAL_KEY (or FAL_KEY_ID + FAL_KEY_SECRET), or run `fal auth login`",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := &MissingCredentialsError{Message: tt.message}
			if got := e.Error(); got != tt.want {
				t.Errorf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
}
