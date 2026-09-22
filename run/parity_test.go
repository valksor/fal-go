package run

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/valksor/fal-go/option"
	"github.com/valksor/fal-go/transport"
)

func TestRunWithMethodGETSendsNoBody(t *testing.T) {
	t.Parallel()
	var (
		gotMethod  string
		gotBodyLen int
		gotCT      string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		b, _ := io.ReadAll(r.Body)
		gotBodyLen = len(b)
		gotCT = r.Header.Get("Content-Type")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	core := testCore(srv)

	if _, err := Run(context.Background(), core, "fal-ai/x", map[string]any{"p": 1}, option.ResolveRun(option.WithMethod("get"))); err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodGet {
		t.Errorf("method = %s, want GET", gotMethod)
	}
	if gotBodyLen != 0 {
		t.Errorf("GET sent a %d-byte body, want none", gotBodyLen)
	}
	if gotCT != "" {
		t.Errorf("GET set Content-Type %q, want none", gotCT)
	}
}

// TestRunNotBoundedByHTTPClientTimeout proves Run executes on RunClient: a response
// slower than the default client's timeout still succeeds when RunClient is unbounded.
func TestRunNotBoundedByHTTPClientTimeout(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(120 * time.Millisecond)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	core := transport.NewCore(transport.Config{
		HTTPClient: &http.Client{Timeout: 20 * time.Millisecond, Transport: srv.Client().Transport},
		RunClient:  &http.Client{Transport: srv.Client().Transport}, // no timeout
		RunBase:    srv.URL,
		UserAgent:  "fal-go-test",
		Auth:       stubAuth{},
	})

	if _, err := Run(context.Background(), core, "fal-ai/x", map[string]any{}, option.ResolveRun()); err != nil {
		t.Fatalf("Run should not be bounded by HTTPClient.Timeout: %v", err)
	}
}

// TestRunWithTimeoutStillBounds confirms WithTimeout continues to bound Run.
func TestRunWithTimeoutStillBounds(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(150 * time.Millisecond)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	core := testCore(srv)

	if _, err := Run(context.Background(), core, "fal-ai/x", map[string]any{}, option.ResolveRun(option.WithTimeout(20*time.Millisecond))); err == nil {
		t.Fatal("expected Run to time out under WithTimeout")
	}
}
