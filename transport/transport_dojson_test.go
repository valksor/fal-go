package transport

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/valksor/fal-go/errs"
)

// TestDoJSON_NilOutDrainsBody verifies that out==nil causes DoJSON to drain the
// body and return nil.
func TestDoJSON_NilOutDrainsBody(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(2, time.Millisecond))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"some":"data"}`))
	}))
	defer srv.Close()

	c := testCore(srv)
	req, _ := c.NewRequest(context.Background(), http.MethodGet, srv.URL, nil, nil)
	if err := c.DoJSON(req, nil); err != nil {
		t.Errorf("DoJSON with nil out returned error: %v", err)
	}
}

// TestDoJSON_SuccessUnmarshal verifies a 2xx response body is decoded into out.
func TestDoJSON_SuccessUnmarshal(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(2, time.Millisecond))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"value":42}`))
	}))
	defer srv.Close()

	c := testCore(srv)
	req, _ := c.NewRequest(context.Background(), http.MethodGet, srv.URL, nil, nil)
	var out struct {
		Value int `json:"value"`
	}
	if err := c.DoJSON(req, &out); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Value != 42 {
		t.Errorf("Value = %d, want 42", out.Value)
	}
}

// TestDoJSON_EmptyBodyReturnsNil verifies that an empty 2xx body returns nil.
func TestDoJSON_EmptyBodyReturnsNil(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(2, time.Millisecond))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		// write nothing
	}))
	defer srv.Close()

	c := testCore(srv)
	req, _ := c.NewRequest(context.Background(), http.MethodGet, srv.URL, nil, nil)
	var out struct{ V int }
	if err := c.DoJSON(req, &out); err != nil {
		t.Errorf("expected nil for empty body, got %v", err)
	}
}

// TestDoJSON_MalformedJSON verifies malformed JSON is wrapped in an *errs.Error.
func TestDoJSON_MalformedJSON(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(2, time.Millisecond))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{NOT JSON`))
	}))
	defer srv.Close()

	c := testCore(srv)
	req, _ := c.NewRequest(context.Background(), http.MethodGet, srv.URL, nil, nil)
	var out struct{ V int }
	err := c.DoJSON(req, &out)
	if err == nil {
		t.Fatal("expected error for malformed JSON")
	}
	var ferr *errs.Error
	if !errors.As(err, &ferr) {
		t.Errorf("expected *errs.Error, got %T: %v", err, err)
	}
}

// TestDoJSON_HTTPErrorPropagates verifies that a non-2xx response from Do is
// returned as an *errs.HTTPError.
func TestDoJSON_HTTPErrorPropagates(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(2, time.Millisecond))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"detail":"not found"}`))
	}))
	defer srv.Close()

	c := testCore(srv)
	req, _ := c.NewRequest(context.Background(), http.MethodGet, srv.URL, nil, nil)
	err := c.DoJSON(req, nil)
	if err == nil {
		t.Fatal("expected HTTPError for 404")
	}
	var he *errs.HTTPError
	if !errors.As(err, &he) {
		t.Fatalf("expected *HTTPError, got %T: %v", err, err)
	}
	if he.StatusCode != http.StatusNotFound {
		t.Errorf("StatusCode = %d, want 404", he.StatusCode)
	}
}
