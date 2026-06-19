package run

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/valksor/fal-go/errs"
	"github.com/valksor/fal-go/option"
	"github.com/valksor/fal-go/transport"
)

type stubAuth struct{}

func (stubAuth) AuthHeader(ctx context.Context) (string, error) { return "Key test", nil }

func testCore(srv *httptest.Server) *transport.Core {
	return transport.NewCore(transport.Config{
		HTTPClient: srv.Client(),
		RunBase:    srv.URL,
		QueueBase:  srv.URL,
		RestBase:   srv.URL,
		CDNBase:    srv.URL,
		UserAgent:  "fal-go-test",
		Auth:       stubAuth{},
	})
}

func TestRunHappyPath(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %q, want POST", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"image":"ok","seed":42}`))
	}))
	defer srv.Close()
	core := testCore(srv)

	res, err := Run(context.Background(), core, "fal-ai/fast-sdxl", map[string]any{"prompt": "cat"}, option.ResolveRun())
	if err != nil {
		t.Fatal(err)
	}
	m, ok := res.(map[string]any)
	if !ok {
		t.Fatalf("result type = %T, want map[string]any", res)
	}
	if m["image"] != "ok" {
		t.Errorf("result = %v", res)
	}
}

func TestRunInvalidAppID(t *testing.T) {
	t.Parallel()
	// An empty string has no slash and no numeric-owner prefix — Parse rejects it.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	core := testCore(srv)

	_, err := Run(context.Background(), core, "", map[string]any{}, option.ResolveRun())
	if err == nil {
		t.Fatal("expected error for empty application id")
	}
}

func TestRunMarshalError(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	core := testCore(srv)

	// channels cannot be marshalled to JSON
	_, err := Run(context.Background(), core, "fal-ai/fast-sdxl", make(chan int), option.ResolveRun())
	if err == nil {
		t.Fatal("expected error for un-marshallable arguments")
	}
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Errorf("expected *errs.Error, got %T: %v", err, err)
	}
}

func TestRunStartTimeoutTooShort(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	core := testCore(srv)

	// StartTimeout of exactly 1s is rejected (must be > 1s).
	_, err := Run(context.Background(), core, "fal-ai/fast-sdxl", map[string]any{},
		option.ResolveRun(option.WithStartTimeout(time.Second)))
	if err == nil {
		t.Fatal("expected error for start timeout <= 1s")
	}
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Errorf("expected *errs.Error, got %T: %v", err, err)
	}
}

func TestRunInvalidPriority(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	core := testCore(srv)

	// Run does not accept a WithPriority option (it's Submit/Subscribe only), so
	// we construct a *CallOptions directly with an invalid priority to exercise the
	// RequestHeaders validation path in Run.
	o := option.ResolveRun() // fresh options
	o.Priority = "urgent"    // invalid value, not "normal" or "low"
	_, err := Run(context.Background(), core, "fal-ai/fast-sdxl", map[string]any{}, o)
	if err == nil {
		t.Fatal("expected error for invalid priority")
	}
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Errorf("expected *errs.Error, got %T: %v", err, err)
	}
}

func TestRunServer4xx(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"detail":"invalid input"}`))
	}))
	defer srv.Close()
	core := testCore(srv)

	_, err := Run(context.Background(), core, "fal-ai/fast-sdxl", map[string]any{}, option.ResolveRun())
	if err == nil {
		t.Fatal("expected error for 422 response")
	}
	var he *errs.HTTPError
	if !errors.As(err, &he) {
		t.Fatalf("expected *errs.HTTPError, got %T: %v", err, err)
	}
	if he.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status code = %d, want 422", he.StatusCode)
	}
}

func TestRunServer500(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"detail":"internal error"}`))
	}))
	defer srv.Close()
	core := testCore(srv)

	_, err := Run(context.Background(), core, "fal-ai/fast-sdxl", map[string]any{}, option.ResolveRun())
	if err == nil {
		t.Fatal("expected error for 500 response")
	}
	var he *errs.HTTPError
	if !errors.As(err, &he) {
		t.Fatalf("expected *errs.HTTPError, got %T: %v", err, err)
	}
	if he.StatusCode != http.StatusInternalServerError {
		t.Errorf("status code = %d, want 500", he.StatusCode)
	}
}

func TestRunWithPath(t *testing.T) {
	t.Parallel()
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	core := testCore(srv)

	_, err := Run(context.Background(), core, "fal-ai/fast-sdxl", map[string]any{},
		option.ResolveRun(option.WithPath("stream")))
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/fal-ai/fast-sdxl/stream" {
		t.Errorf("path = %q, want /fal-ai/fast-sdxl/stream", gotPath)
	}
}

func TestRunWithHint(t *testing.T) {
	t.Parallel()
	var gotHint string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHint = r.Header.Get("X-Fal-Runner-Hint")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	core := testCore(srv)

	_, err := Run(context.Background(), core, "fal-ai/fast-sdxl", map[string]any{},
		option.ResolveRun(option.WithHint("my-runner")))
	if err != nil {
		t.Fatal(err)
	}
	if gotHint != "my-runner" {
		t.Errorf("X-Fal-Runner-Hint = %q, want my-runner", gotHint)
	}
}

func TestRunWithStartTimeout(t *testing.T) {
	t.Parallel()
	var gotHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get("X-Fal-Request-Timeout")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	core := testCore(srv)

	_, err := Run(context.Background(), core, "fal-ai/fast-sdxl", map[string]any{},
		option.ResolveRun(option.WithStartTimeout(30*time.Second)))
	if err != nil {
		t.Fatal(err)
	}
	if gotHeader != "30" {
		t.Errorf("X-Fal-Request-Timeout = %q, want 30", gotHeader)
	}
}
