package transport

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/valksor/fal-go/errs"
)

type stubAuth struct{}

func (stubAuth) AuthHeader(ctx context.Context) (string, error) { return "Key test", nil }

func testCore(srv *httptest.Server) *Core {
	return NewCore(Config{
		HTTPClient: srv.Client(),
		RunBase:    srv.URL,
		QueueBase:  srv.URL,
		RestBase:   srv.URL,
		CDNBase:    srv.URL,
		UserAgent:  "fal-go-test",
		Auth:       stubAuth{},
	})
}

func TestShouldRetry(t *testing.T) {
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://x", nil)
	// 408/409/429 are always retried (body/headers irrelevant).
	for _, code := range []int{408, 409, 429} {
		if !shouldRetry(req, &http.Response{StatusCode: code, Header: http.Header{}}, nil) {
			t.Errorf("expected retry for %d", code)
		}
	}
	// Bare 502/503/504 (no ingress markers) and other 4xx/5xx are NOT retried.
	for _, code := range []int{400, 401, 403, 404, 422, 500, 502, 503, 504} {
		if shouldRetry(req, &http.Response{StatusCode: code, Header: http.Header{}}, nil) {
			t.Errorf("did not expect retry for %d", code)
		}
	}
}

func TestShouldRetryIngress5xx(t *testing.T) {
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://x", nil)
	body := []byte("<html><body><center>nginx</center></body></html>")
	// An ingress 502/503/504 (no x-fal-request-id, "nginx" in body) IS retried.
	for _, code := range []int{502, 503, 504} {
		if !shouldRetry(req, &http.Response{StatusCode: code, Header: http.Header{}}, body) {
			t.Errorf("expected retry for ingress %d", code)
		}
	}
	// A server-originated 503 (carries x-fal-request-id) is NOT retried.
	h := http.Header{}
	h.Set("X-Fal-Request-Id", "abc123")
	if shouldRetry(req, &http.Response{StatusCode: http.StatusServiceUnavailable, Header: h}, body) {
		t.Error("503 with x-fal-request-id must not be retried")
	}
}

func TestShouldRetry504TimeoutType(t *testing.T) {
	// A 504 is NOT retried when the response carries X-Fal-Request-Timeout-Type
	// (the user's configured start_timeout expiring), even if it looks like nginx.
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://x", nil)
	h := http.Header{}
	h.Set("X-Fal-Request-Timeout-Type", "start")
	if shouldRetry(req, &http.Response{StatusCode: http.StatusGatewayTimeout, Header: h}, []byte("nginx")) {
		t.Error("504 with X-Fal-Request-Timeout-Type must not be retried")
	}
}

func TestDoRetriesThenSucceeds(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusTooManyRequests)

			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := testCore(srv)
	req, _ := c.NewRequest(context.Background(), http.MethodGet, srv.URL, nil, nil)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if got := calls.Load(); got != 3 {
		t.Errorf("expected 3 attempts, got %d", got)
	}
}

func TestDoReturnsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Fal-Error-Type", "validation")
		w.WriteHeader(http.StatusUnprocessableEntity)
		w.Write([]byte(`{"detail":"bad input"}`))
	}))
	defer srv.Close()

	c := testCore(srv)
	req, _ := c.NewRequest(context.Background(), http.MethodGet, srv.URL, nil, nil)
	_, err := c.Do(req) //nolint:bodyclose // error path: Do returns a nil response alongside the error
	var he *errs.HTTPError
	if !errors.As(err, &he) {
		t.Fatalf("expected *HTTPError, got %T: %v", err, err)
	}
	if he.StatusCode != http.StatusUnprocessableEntity || he.Message != "bad input" || he.ErrorType != "validation" {
		t.Errorf("unexpected HTTPError: %+v", he)
	}
}

func TestNewRequestSetsHeaders(t *testing.T) {
	c := NewCore(Config{HTTPClient: http.DefaultClient, UserAgent: "fal-go-test", Auth: stubAuth{}})
	req, err := c.NewRequest(context.Background(), http.MethodPost, "https://x/y", []byte(`{}`), map[string]string{"X-Custom": "v"})
	if err != nil {
		t.Fatal(err)
	}
	if got := req.Header.Get("Authorization"); got != "Key test" {
		t.Errorf("Authorization = %q", got)
	}
	if got := req.Header.Get("User-Agent"); got != "fal-go-test" {
		t.Errorf("User-Agent = %q", got)
	}
	if got := req.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := req.Header.Get("X-Custom"); got != "v" {
		t.Errorf("X-Custom = %q", got)
	}
}
