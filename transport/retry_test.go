package transport

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/valksor/fal-go/errs"
)

// fakeNetError satisfies net.Error for unit-testing isTimeoutErr.
type fakeNetError struct{ timeout bool }

func (e *fakeNetError) Error() string   { return "fake net error" }
func (e *fakeNetError) Timeout() bool   { return e.timeout }
func (e *fakeNetError) Temporary() bool { return false }

func TestIsTimeoutErr(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"deadline_exceeded", context.DeadlineExceeded, true},
		{"net_timeout", &fakeNetError{timeout: true}, true},
		{"net_no_timeout", &fakeNetError{timeout: false}, false},
		{"plain_error", errors.New("plain"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := isTimeoutErr(tt.err); got != tt.want {
				t.Errorf("isTimeoutErr(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

func TestShouldRetryErr(t *testing.T) {
	t.Parallel()

	t.Run("timeout_with_fal_request_timeout_header_not_retried", func(t *testing.T) {
		t.Parallel()
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://x", nil)
		req.Header.Set("X-Fal-Request-Timeout", "30")
		if shouldRetryErr(req, context.DeadlineExceeded) {
			t.Error("timeout with X-Fal-Request-Timeout should not be retried")
		}
	})

	t.Run("timeout_without_header_is_retried", func(t *testing.T) {
		t.Parallel()
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://x", nil)
		if !shouldRetryErr(req, context.DeadlineExceeded) {
			t.Error("timeout without X-Fal-Request-Timeout should be retried")
		}
	})

	t.Run("plain_error_is_retried", func(t *testing.T) {
		t.Parallel()
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://x", nil)
		if !shouldRetryErr(req, errors.New("transport glitch")) {
			t.Error("plain error should be retried")
		}
	})
}

func TestIsCanceled(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"canceled", context.Canceled, true},
		{"deadline_exceeded", context.DeadlineExceeded, true},
		{"plain_error", errors.New("other"), false},
		{"nil", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := IsCanceled(tt.err); got != tt.want {
				t.Errorf("IsCanceled(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

func TestDrainAndClose(t *testing.T) {
	t.Parallel()

	t.Run("nil_response_no_panic", func(t *testing.T) {
		t.Parallel()
		DrainAndClose(nil) // must not panic
	})

	t.Run("nil_body_no_panic", func(t *testing.T) {
		t.Parallel()
		DrainAndClose(&http.Response{Body: nil}) // must not panic
	})

	t.Run("real_body_drained_and_closed", func(t *testing.T) {
		t.Parallel()
		body := io.NopCloser(bytes.NewBufferString("hello"))
		resp := &http.Response{Body: body}
		DrainAndClose(resp)
		// After DrainAndClose the body is closed; reading returns io.EOF or
		// "read on closed" — either way no panic.
	})
}

// TestDoRetriesIngress5xxThenSucceeds verifies that 502/503/504 with an
// nginx ingress body are retried until success.
func TestDoRetriesIngress5xxThenSucceeds(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(5, time.Millisecond))

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n <= 2 {
			// Simulate ingress 502 — no X-Fal-Request-Id, nginx body.
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("<html>nginx</html>"))

			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := testCore(srv)
	req, _ := c.NewRequest(context.Background(), http.MethodGet, srv.URL, nil, nil)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_ = resp.Body.Close()
	if got := calls.Load(); got != 3 {
		t.Errorf("expected 3 calls, got %d", got)
	}
}

// TestDoBare502NotRetried verifies that a 502 without ingress markers
// (carries X-Fal-Request-Id) is not retried.
func TestDoBare502NotRetried(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(5, time.Millisecond))

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		// Server-originated 502 — has X-Fal-Request-Id, so not retried.
		w.Header().Set("X-Fal-Request-Id", "abc")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"detail":"server error"}`))
	}))
	defer srv.Close()

	c := testCore(srv)
	req, _ := c.NewRequest(context.Background(), http.MethodGet, srv.URL, nil, nil)
	_, err := c.Do(req) //nolint:bodyclose // error path
	if err == nil {
		t.Fatal("expected error")
	}
	var he *errs.HTTPError
	if !errors.As(err, &he) {
		t.Fatalf("expected *HTTPError, got %T: %v", err, err)
	}
	if he.StatusCode != http.StatusBadGateway {
		t.Errorf("expected 502, got %d", he.StatusCode)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("expected 1 call (no retry), got %d", got)
	}
}

// TestDoContextCancelMidSleep cancels the context during the backoff sleep and
// expects Do to return the context error.
func TestDoContextCancelMidSleep(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(10, 50*time.Millisecond))

	ctx, cancel := context.WithCancel(context.Background())

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			// Cancel the context right before we would start sleeping.
			cancel()
		}
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	c := testCore(srv)
	req, _ := c.NewRequest(ctx, http.MethodGet, srv.URL, nil, nil)
	_, err := c.Do(req) //nolint:bodyclose // error path
	if !IsCanceled(err) {
		t.Errorf("expected canceled error, got %v", err)
	}
}

// TestDoExhaustsRetries verifies the loop exits after maxAttempts with a wrapping error.
func TestDoExhaustsRetries(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(3, time.Millisecond))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests) // always retried
	}))
	defer srv.Close()

	c := testCore(srv)
	req, _ := c.NewRequest(context.Background(), http.MethodGet, srv.URL, nil, nil)
	_, err := c.Do(req) //nolint:bodyclose // error path
	if err == nil {
		t.Fatal("expected error after exhausting retries")
	}
	var he *errs.HTTPError
	if !errors.As(err, &he) {
		t.Fatalf("expected *HTTPError, got %T: %v", err, err)
	}
	if he.StatusCode != http.StatusTooManyRequests {
		t.Errorf("expected 429, got %d", he.StatusCode)
	}
}

// TestDoTransportErrExhausted verifies that a transport-level error (connection
// refused) triggers the shouldRetryErr path and exhausts retries.
func TestDoTransportErrExhausted(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(3, time.Millisecond))

	// Use httptest server then close it immediately to get a URL we know won't serve.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close() // immediately close

	c := testCore(srv)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Key test")
	req.Header.Set("User-Agent", "fal-go-test")

	_, err = c.Do(req) //nolint:bodyclose // error path
	if err == nil {
		t.Fatal("expected error for refused connection")
	}
	// Should be a wrapped fal error, not a context error.
	var ferr *errs.Error
	if !errors.As(err, &ferr) {
		t.Fatalf("expected *errs.Error, got %T: %v", err, err)
	}
}

// TestDoWithBodyRewind verifies that a request body is rewound between attempts.
func TestDoWithBodyRewind(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(5, time.Millisecond))

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusTooManyRequests)

			return
		}
		if string(data) != `{"k":1}` {
			w.WriteHeader(http.StatusBadRequest)

			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := testCore(srv)
	req, _ := c.NewRequest(context.Background(), http.MethodPost, srv.URL, []byte(`{"k":1}`), nil)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_ = resp.Body.Close()
	if got := calls.Load(); got != 3 {
		t.Errorf("expected 3 calls, got %d", got)
	}
}

// TestSleepBackoffContextCancel verifies sleepBackoff returns ctx.Err() on cancel.
func TestSleepBackoffContextCancel(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(2, time.Millisecond))
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // already cancelled
	err := sleepBackoff(ctx, 1)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got %v", err)
	}
}

// TestSleepBackoffCompletes verifies sleepBackoff with tiny delay returns nil.
func TestSleepBackoffCompletes(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(2, time.Millisecond))
	ctx := context.Background()
	err := sleepBackoff(ctx, 1)
	if err != nil {
		t.Errorf("expected nil, got %v", err)
	}
}

// TestDoTransportNetworkErrTimeout verifies timeout transport error + no
// X-Fal-Request-Timeout header is retried.
func TestDoTransportNetworkErrTimeout(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(2, time.Millisecond))

	var calls atomic.Int32

	// Use a server that closes the connection abruptly to simulate a net error.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		// Hijack and close the connection to provoke a transport error.
		hj, ok := w.(http.Hijacker)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)

			return
		}
		conn, _, _ := hj.Hijack()
		conn.Close()
	}))
	defer srv.Close()

	c := testCore(srv)

	// Without the timeout header: should retry (calls == maxAttempts=2).
	calls.Store(0)
	req, _ := c.NewRequest(context.Background(), http.MethodGet, srv.URL, nil, nil)
	_, err := c.Do(req) //nolint:bodyclose
	if err == nil {
		t.Fatal("expected error")
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("expected 2 calls (1 retry), got %d", got)
	}
}
