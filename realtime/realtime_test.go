package realtime

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/valksor/fal-go/appid"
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

// --- isMetaFrame pure table ---

func TestIsMetaFrame(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		want  bool
	}{
		{"meta frame", `{"type":"x-fal-message","payload":{}}`, true},
		{"meta frame bare", `{"type":"x-fal-message"}`, true},
		{"error frame", `{"type":"x-fal-error","error":"boom"}`, false},
		{"data frame json", `{"type":"data","value":1}`, false},
		{"empty object", `{}`, false},
		{"empty type", `{"type":""}`, false},
		{"invalid json", `not json`, false},
		{"empty bytes", ``, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := isMetaFrame([]byte(tt.input))
			if got != tt.want {
				t.Errorf("isMetaFrame(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

// --- Error.Error() ---

func TestRealtimeErrorString(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		err     *Error
		contain string
	}{
		{"with reason", &Error{Message: "something", Reason: "why"}, "why"},
		{"without reason", &Error{Message: "something"}, "something"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := tt.err.Error()
			if !strings.Contains(s, tt.contain) {
				t.Errorf("Error() = %q, want to contain %q", s, tt.contain)
			}
		})
	}
}

// --- realtimeToken ---
//
// NOTE: we test the exact behavior of the Python-parity quirk in realtime.go:274.
// When the response body contains only {"detail":"..."} (without a "token" field),
// realtimeToken returns the detail value AS the token. This matches the Python
// _parse_token_response fallback; we assert the actual behavior and document the
// parity quirk with a comment rather than changing the code.

func tokenServer(t *testing.T, responseBody string) (*httptest.Server, *transport.Core) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/tokens/" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		_, _ = fmt.Fprint(w, responseBody)
	}))
	core := transport.NewCore(transport.Config{
		HTTPClient: srv.Client(),
		RestBase:   srv.URL,
		Auth:       stubAuth{},
	})

	return srv, core
}

func TestRealtimeTokenBareString(t *testing.T) {
	t.Parallel()
	srv, core := tokenServer(t, `"jwt-bare-token"`)
	defer srv.Close()

	app, _ := appid.Parse("fal-ai/fast-sdxl")
	tok, err := realtimeToken(context.Background(), core, app, 120)
	if err != nil {
		t.Fatal(err)
	}
	if tok != "jwt-bare-token" {
		t.Errorf("token = %q, want jwt-bare-token", tok)
	}
}

func TestRealtimeTokenObjectToken(t *testing.T) {
	t.Parallel()
	srv, core := tokenServer(t, `{"token":"jwt-object-token"}`)
	defer srv.Close()

	app, _ := appid.Parse("fal-ai/fast-sdxl")
	tok, err := realtimeToken(context.Background(), core, app, 120)
	if err != nil {
		t.Fatal(err)
	}
	if tok != "jwt-object-token" {
		t.Errorf("token = %q, want jwt-object-token", tok)
	}
}

func TestRealtimeTokenDetailFallback(t *testing.T) {
	// Python parity quirk: when response has {"detail":"..."} but no "token" field,
	// realtimeToken returns the detail value as the token (realtime.go:274).
	// This is faithful to _parse_token_response; the test asserts the actual behavior
	// rather than correcting it, so that a future change breaking parity is caught.
	t.Parallel()
	srv, core := tokenServer(t, `{"detail":"detail-as-token"}`)
	defer srv.Close()

	app, _ := appid.Parse("fal-ai/fast-sdxl")
	tok, err := realtimeToken(context.Background(), core, app, 120)
	if err != nil {
		t.Fatal(err)
	}
	// The detail value is returned AS the token — parity quirk, not a bug in the test.
	if tok != "detail-as-token" {
		t.Errorf("token = %q, want detail-as-token (Python parity: detail returned as token)", tok)
	}
}

func TestRealtimeTokenNoTokenField(t *testing.T) {
	t.Parallel()
	srv, core := tokenServer(t, `{"other":"field"}`)
	defer srv.Close()

	app, _ := appid.Parse("fal-ai/fast-sdxl")
	_, err := realtimeToken(context.Background(), core, app, 120)
	if err == nil {
		t.Fatal("expected error when response has no token")
	}
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Errorf("expected *errs.Error, got %T: %v", err, err)
	}
}

// --- dialWS JWT branch ---
//
// TestDialWSJWTBranch serves both the /tokens/ POST (for realtimeToken) and the
// WebSocket upgrade at all other paths, driving the JWT-in-URL code path.
func TestDialWSJWTBranch(t *testing.T) {
	var tokenRequested bool
	var wsConnected bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tokens/" {
			tokenRequested = true
			_, _ = fmt.Fprint(w, `"test-jwt-token"`)

			return
		}
		// WebSocket upgrade for all other paths. Verify the JWT appears in the URL.
		if r.URL.Query().Get("fal_jwt_token") != "test-jwt-token" {
			t.Errorf("fal_jwt_token not found in URL: %s", r.URL.RawQuery)
		}
		wsConnected = true
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		_ = conn.Close(websocket.StatusNormalClosure, "")
	}))
	defer srv.Close()

	core := transport.NewCore(transport.Config{
		HTTPClient: srv.Client(),
		RunBase:    srv.URL,
		RestBase:   srv.URL,
		Auth:       stubAuth{},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, err := Realtime(ctx, core, "fal-ai/fast-sdxl",
		option.ResolveRealtime(option.WithJWT(true)))
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()

	if !tokenRequested {
		t.Error("expected token endpoint to be called")
	}
	if !wsConnected {
		t.Error("expected WebSocket connection to be established")
	}
}
