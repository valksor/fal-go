package stream

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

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

func sseServer(t *testing.T) *httptest.Server {
	t.Helper()

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl, ok := w.(http.Flusher)
		if !ok {
			t.Fatal("ResponseWriter is not a Flusher")
		}
		// Event 1, delivered as a partial frame across two writes.
		w.Write([]byte("data: {\"n\":1"))
		fl.Flush()
		time.Sleep(5 * time.Millisecond)
		w.Write([]byte("}\n\n"))
		fl.Flush()
		// Event 2, delivered as a multi-line data field.
		w.Write([]byte("data: {\"n\":\n"))
		w.Write([]byte("data: 2}\n\n"))
		fl.Flush()
	}))
}

func TestStreamPartialAndMultiline(t *testing.T) {
	srv := sseServer(t)
	defer srv.Close()
	core := testCore(srv)

	var got []float64
	for ev, err := range Stream(context.Background(), core, "fal-ai/fast-sdxl", map[string]any{}, option.ResolveStream()) {
		if err != nil {
			t.Fatal(err)
		}
		n, ok := ev["n"].(float64)
		if !ok {
			t.Fatalf("event %v: field \"n\" is not a float64", ev)
		}
		got = append(got, n)
	}
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Errorf("events = %v, want [1 2]", got)
	}
}

func TestStreamEarlyBreak(t *testing.T) {
	srv := sseServer(t)
	defer srv.Close()
	core := testCore(srv)

	count := 0
	for ev, err := range Stream(context.Background(), core, "fal-ai/fast-sdxl", map[string]any{}, option.ResolveStream()) {
		if err != nil {
			t.Fatal(err)
		}
		count++
		_ = ev

		break // must not hang or panic; body is drained/closed by the iterator
	}
	if count != 1 {
		t.Errorf("expected to consume exactly 1 event before break, got %d", count)
	}
}

// TestStreamNon2xxResponse exercises the branch where the server returns a
// non-2xx status. The iterator must yield a single error and stop.
func TestStreamNon2xxResponse(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "internal error", http.StatusInternalServerError)
	}))
	defer srv.Close()
	core := testCore(srv)

	var errCount int
	for _, err := range Stream(context.Background(), core, "fal-ai/fast-sdxl", map[string]any{}, option.ResolveStream()) {
		if err != nil {
			errCount++
		}
	}
	if errCount == 0 {
		t.Error("expected at least one error for non-2xx response")
	}
}

// TestStreamSSEComment exercises the comment-line skip branch (lines starting
// with ":"). Comments must be silently ignored; only real data events are yielded.
func TestStreamSSEComment(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl, ok := w.(http.Flusher)
		if !ok {
			t.Error("ResponseWriter is not a Flusher")

			return
		}
		// A comment line followed by a real event.
		fmt.Fprintf(w, ": this is a comment\n")
		fl.Flush()
		fmt.Fprintf(w, "data: {\"n\":42}\n\n")
		fl.Flush()
	}))
	defer srv.Close()
	core := testCore(srv)

	var got []float64
	for ev, err := range Stream(context.Background(), core, "fal-ai/fast-sdxl", map[string]any{}, option.ResolveStream()) {
		if err != nil {
			t.Fatal(err)
		}
		if n, ok := ev["n"].(float64); ok {
			got = append(got, n)
		}
	}
	if len(got) != 1 || got[0] != 42 {
		t.Errorf("events = %v, want [42]", got)
	}
}

// TestStreamMalformedJSON exercises the json.Unmarshal error branch inside the
// flush closure. The iterator must yield an error rather than panic.
func TestStreamMalformedJSON(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl, ok := w.(http.Flusher)
		if !ok {
			t.Error("ResponseWriter is not a Flusher")

			return
		}
		// Send a data line that is not valid JSON.
		fmt.Fprintf(w, "data: {not valid json}\n\n")
		fl.Flush()
	}))
	defer srv.Close()
	core := testCore(srv)

	var gotErr error
	for _, err := range Stream(context.Background(), core, "fal-ai/fast-sdxl", map[string]any{}, option.ResolveStream()) {
		if err != nil {
			gotErr = err

			break
		}
	}
	if gotErr == nil {
		t.Error("expected error for malformed JSON in SSE event")
	}
}

// TestStreamInvalidApplication exercises the appid.Parse error path (bad app id).
func TestStreamInvalidApplication(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	core := testCore(srv)

	var gotErr error
	// "@@bad@@" deterministically fails appid.Parse, so the iterator must yield
	// an error and no events.
	for _, err := range Stream(context.Background(), core, "@@bad@@", map[string]any{}, option.ResolveStream()) {
		if err != nil {
			gotErr = err
		}
	}
	if gotErr == nil {
		t.Fatal("expected an error for an invalid application id, got nil")
	}
}

// TestStreamContextCancelled cancels the context before the request completes to
// exercise the ctx.Done() error path.
func TestStreamContextCancelled(t *testing.T) {
	t.Parallel()

	// Server that blocks until the client disconnects.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl, ok := w.(http.Flusher)
		if !ok {
			return
		}
		fl.Flush()
		// Hold the connection open.
		<-r.Context().Done()
	}))
	defer srv.Close()
	core := testCore(srv)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	var gotErr error
	for _, err := range Stream(ctx, core, "fal-ai/fast-sdxl", map[string]any{}, option.ResolveStream()) {
		if err != nil {
			gotErr = err
		}
	}
	if gotErr == nil {
		t.Error("expected context cancellation error from stream")
	}
}
