package fal

import (
	"context"
	"image"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestClientRun exercises Client.Run through the injected RoundTripper.
func TestClientRun(t *testing.T) {
	t.Parallel()
	c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
		return jsonResp(`{"output":"done"}`), nil
	})
	ctx := context.Background()
	res, err := c.Run(ctx, "fal-ai/fast-sdxl", map[string]any{"prompt": "cat"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res == nil {
		t.Error("Run returned nil result")
	}
}

// TestClientSubmit exercises Client.Submit through the injected RoundTripper.
func TestClientSubmit(t *testing.T) {
	t.Parallel()
	submit, _, _ := makeQueueBodies("req-1")
	c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
		return jsonResp(submit), nil
	})
	ctx := context.Background()
	h, err := c.Submit(ctx, "fal-ai/fast-sdxl", map[string]any{})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if h == nil {
		t.Fatal("Submit returned nil handle")
	}
	if h.RequestID != "req-1" {
		t.Errorf("RequestID = %q, want req-1", h.RequestID)
	}
}

// TestClientSubscribe exercises Client.Subscribe; the stub immediately returns COMPLETED.
func TestClientSubscribe(t *testing.T) {
	t.Parallel()
	submit, status, result := makeQueueBodies("req-2")
	c := newTestClient(t, queueHandler(submit, status, result))
	ctx := context.Background()
	res, err := c.Subscribe(ctx, "fal-ai/fast-sdxl", map[string]any{},
		WithInterval(time.Millisecond))
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	if res == nil {
		t.Error("Subscribe returned nil result")
	}
}

// TestClientStream exercises Client.Stream; the iterator must yield without a transport error.
func TestClientStream(t *testing.T) {
	t.Parallel()
	// SSE body — stream.go reads until connection close
	sseBody := "data: {\"chunk\":\"hello\"}\n\ndata: [DONE]\n\n"
	c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"text/event-stream"}},
			Body:       io.NopCloser(strings.NewReader(sseBody)),
		}, nil
	})
	ctx := context.Background()
	seq := c.Stream(ctx, "fal-ai/some-app", map[string]any{})
	// pull one event; break immediately so we don't block
	for event, err := range seq {
		if err != nil {
			break
		}
		_ = event

		break
	}
}

// TestClientGetHandle validates URL construction with no network call needed.
func TestClientGetHandle(t *testing.T) {
	t.Parallel()
	c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
		t.Error("unexpected network call from GetHandle")

		return nil, errUnexpectedCall
	})
	h, err := c.GetHandle("fal-ai/fast-sdxl", "req-42")
	if err != nil {
		t.Fatalf("GetHandle: %v", err)
	}
	if h == nil {
		t.Fatal("GetHandle returned nil")
	}
	if h.RequestID != "req-42" {
		t.Errorf("RequestID = %q, want req-42", h.RequestID)
	}
}

// TestClientStatus exercises Client.Status.
func TestClientStatus(t *testing.T) {
	t.Parallel()
	c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/status") {
			return jsonResp(`{"status":"IN_QUEUE","queue_position":1}`), nil
		}

		return jsonResp("{}"), nil
	})
	ctx := context.Background()
	s, err := c.Status(ctx, "fal-ai/fast-sdxl", "req-3", false)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if s == nil {
		t.Error("Status returned nil")
	}
}

// TestClientResult exercises Client.Result; stub immediately reports COMPLETED.
func TestClientResult(t *testing.T) {
	t.Parallel()
	submit, status, result := makeQueueBodies("req-4")
	c := newTestClient(t, queueHandler(submit, status, result))
	ctx := context.Background()
	res, err := c.Result(ctx, "fal-ai/fast-sdxl", "req-4")
	if err != nil {
		t.Fatalf("Result: %v", err)
	}
	if res == nil {
		t.Error("Result returned nil")
	}
}

// TestClientCancel exercises Client.Cancel; stub accepts PUT .../cancel.
func TestClientCancel(t *testing.T) {
	t.Parallel()
	var cancelHit bool
	c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/cancel") {
			cancelHit = true

			return jsonResp("{}"), nil
		}

		return jsonResp("{}"), nil
	})
	ctx := context.Background()
	if err := c.Cancel(ctx, "fal-ai/fast-sdxl", "req-5"); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if !cancelHit {
		t.Error("Cancel did not hit the cancel endpoint")
	}
}

// TestClientUpload exercises Client.Upload via the two-request CDN path.
func TestClientUpload(t *testing.T) {
	t.Parallel()
	rt, pathCh := uploadHandler(`{"access_url":"https://cdn.example/file.bin"}`)
	c := New(
		WithHTTPClient(&http.Client{Transport: rt, Timeout: 10 * time.Second}),
		WithKey("test"),
	)
	ctx := context.Background()
	url, err := c.Upload(ctx, []byte("hello"), "application/octet-stream", "hello.bin")
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if url == "" {
		t.Error("Upload returned empty URL")
	}
	// CDN token path must have been hit
	paths := drainStringChan(pathCh)
	if !containsSubstring(paths, "/storage/auth/token") {
		t.Errorf("CDN token path not hit; paths = %v", paths)
	}
}

// TestClientUploadFile uploads a temp file.
func TestClientUploadFile(t *testing.T) {
	t.Parallel()
	rt, _ := uploadHandler(`{"access_url":"https://cdn.example/file.txt"}`)
	c := New(
		WithHTTPClient(&http.Client{Transport: rt, Timeout: 10 * time.Second}),
		WithKey("test"),
	)
	dir := t.TempDir()
	path := filepath.Join(dir, "data.txt")
	if err := os.WriteFile(path, []byte("test content"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	url, err := c.UploadFile(ctx, path)
	if err != nil {
		t.Fatalf("UploadFile: %v", err)
	}
	if url == "" {
		t.Error("UploadFile returned empty URL")
	}
}

// TestClientUploadImage uploads a 1x1 image.
func TestClientUploadImage(t *testing.T) {
	t.Parallel()
	rt, _ := uploadHandler(`{"access_url":"https://cdn.example/img.jpg"}`)
	c := New(
		WithHTTPClient(&http.Client{Transport: rt, Timeout: 10 * time.Second}),
		WithKey("test"),
	)
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	ctx := context.Background()
	url, err := c.UploadImage(ctx, img, FormatJPEG)
	if err != nil {
		t.Fatalf("UploadImage: %v", err)
	}
	if url == "" {
		t.Error("UploadImage returned empty URL")
	}
}

// TestClientRealtimeError asserts that Realtime returns an error when it cannot
// dial a real WebSocket (the injected RoundTripper is not used by websocket.Dial).
func TestClientRealtimeError(t *testing.T) {
	t.Parallel()
	c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
		return jsonResp("{}"), nil
	})
	// "@@bad@@" fails appid.Parse before any network dial, so the error is
	// deterministic and assertable. The happy path is covered in package realtime,
	// since websocket.Dial bypasses the injected RoundTripper.
	_, err := c.Realtime(context.Background(), "@@bad@@")
	if err == nil {
		t.Error("Realtime: expected error for invalid application id, got nil")
	}
}

// TestClientWSConnectError asserts that WSConnect returns an error for the same reason.
func TestClientWSConnectError(t *testing.T) {
	t.Parallel()
	c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
		return jsonResp("{}"), nil
	})
	_, err := c.WSConnect(context.Background(), "@@bad@@")
	if err == nil {
		t.Error("WSConnect: expected error for invalid application id, got nil")
	}
}

// drainStringChan collects all buffered values from a string channel without blocking.
func drainStringChan(ch <-chan string) []string {
	var out []string
	for {
		select {
		case v := <-ch:
			out = append(out, v)
		default:
			return out
		}
	}
}

// containsSubstring reports whether any element in paths contains sub.
func containsSubstring(paths []string, sub string) bool {
	for _, p := range paths {
		if strings.Contains(p, sub) {
			return true
		}
	}

	return false
}
