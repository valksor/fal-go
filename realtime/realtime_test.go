package realtime

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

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

func wsServer(t *testing.T, errorFrame bool) *httptest.Server {
	t.Helper()

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		conn.SetReadLimit(-1) // accept large frames, mirroring the client
		defer func() { _ = conn.Close(websocket.StatusInternalError, "") }()
		ctx := r.Context()
		for {
			typ, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			if errorFrame {
				_ = conn.Write(ctx, websocket.MessageText,
					[]byte(`{"type":"x-fal-error","error":"boom","reason":"bad"}`))

				return
			}
			_ = conn.Write(ctx, typ, data) // echo
		}
	}))
}

func TestRealtimeEcho(t *testing.T) {
	srv := wsServer(t, false)
	defer srv.Close()
	core := testCore(srv)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, err := Realtime(ctx, core, "fal-ai/fast-sdxl", option.ResolveRealtime(option.WithJWT(false)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()

	if err := conn.Send(ctx, map[string]any{"hello": "world"}); err != nil {
		t.Fatal(err)
	}
	got, err := conn.Recv(ctx)
	if err != nil {
		t.Fatal(err)
	}
	m, ok := got.(map[string]any)
	if !ok || m["hello"] != "world" {
		t.Errorf("echo = %#v", got)
	}
}

func TestRealtimeLargeMessage(t *testing.T) {
	// A payload well beyond the 32 KiB coder/websocket default must round-trip,
	// matching the Python client's max_size=None.
	srv := wsServer(t, false)
	defer srv.Close()
	core := testCore(srv)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, err := Realtime(ctx, core, "fal-ai/fast-sdxl", option.ResolveRealtime(option.WithJWT(false)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()

	big := strings.Repeat("x", 200*1024) // 200 KiB
	if err := conn.Send(ctx, map[string]any{"data": big}); err != nil {
		t.Fatal(err)
	}
	got, err := conn.Recv(ctx)
	if err != nil {
		t.Fatalf("large message recv failed (read limit not lifted?): %v", err)
	}
	if m, ok := got.(map[string]any); !ok || m["data"] != big {
		t.Errorf("large message did not round-trip")
	}
}

func TestRealtimeMaxBufferingValidation(t *testing.T) {
	// Out-of-range max_buffering is rejected in dialWS before any dial/auth, so no
	// server is needed.
	core := transport.NewCore(transport.Config{Auth: stubAuth{}})
	if _, err := WSConnect(context.Background(), core, "fal-ai/fast-sdxl",
		option.ResolveRealtime(option.WithJWT(false), option.WithMaxBuffering(99))); err == nil {
		t.Error("expected error for max_buffering=99 (must be 1..60)")
	}
}

func TestRealtimeErrorFrame(t *testing.T) {
	srv := wsServer(t, true)
	defer srv.Close()
	core := testCore(srv)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, err := Realtime(ctx, core, "fal-ai/fast-sdxl", option.ResolveRealtime(option.WithJWT(false)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()

	if err := conn.Send(ctx, map[string]any{"x": 1}); err != nil {
		t.Fatal(err)
	}
	_, err = conn.Recv(ctx)
	var re *Error
	if !errors.As(err, &re) {
		t.Fatalf("expected *RealtimeError, got %T: %v", err, err)
	}
	if re.Message != "boom" || re.Reason != "bad" {
		t.Errorf("realtime error = %+v", re)
	}
}
