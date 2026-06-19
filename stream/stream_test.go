package stream

import (
	"context"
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
