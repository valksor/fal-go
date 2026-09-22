package stream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/valksor/fal-go/option"
)

func TestStreamSendsHeaders(t *testing.T) {
	t.Parallel()
	var gotHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get("X-Custom")
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"n\":1}\n\n"))
	}))
	defer srv.Close()
	core := testCore(srv)

	opts := option.ResolveStream(option.WithHeaders(map[string]string{"X-Custom": "v"}))
	for _, err := range Stream(context.Background(), core, "fal-ai/x", map[string]any{}, opts) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if gotHeader != "v" {
		t.Errorf("X-Custom = %q, want v", gotHeader)
	}
}
