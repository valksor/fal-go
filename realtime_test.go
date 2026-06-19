package fal

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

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
	c := testClient(t, srv)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, err := c.Realtime(ctx, "fal-ai/fast-sdxl", WithJWT(false))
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
	c := testClient(t, srv)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, err := c.Realtime(ctx, "fal-ai/fast-sdxl", WithJWT(false))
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
	c := New(WithKey("k"))
	// Out-of-range max_buffering is rejected before any dial/auth.
	if _, err := c.WSConnect(context.Background(), "fal-ai/fast-sdxl", WithJWT(false), WithMaxBuffering(99)); err == nil {
		t.Error("expected error for max_buffering=99 (must be 1..60)")
	}
}

func TestRealtimeErrorFrame(t *testing.T) {
	srv := wsServer(t, true)
	defer srv.Close()
	c := testClient(t, srv)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, err := c.Realtime(ctx, "fal-ai/fast-sdxl", WithJWT(false))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()

	if err := conn.Send(ctx, map[string]any{"x": 1}); err != nil {
		t.Fatal(err)
	}
	_, err = conn.Recv(ctx)
	var re *RealtimeError
	if !errors.As(err, &re) {
		t.Fatalf("expected *RealtimeError, got %T: %v", err, err)
	}
	if re.Message != "boom" || re.Reason != "bad" {
		t.Errorf("realtime error = %+v", re)
	}
}
