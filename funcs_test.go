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

// newStubClient builds a *Client backed by a stub RoundTripper that handles
// both CDN token requests and regular API calls.
func newStubClient(t *testing.T) *Client {
	t.Helper()
	rt, _ := uploadHandler(`{"access_url":"https://cdn.example/file.bin"}`)
	submit, status, result := makeQueueBodies("req-pkg")
	combined := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		// CDN token path takes priority
		if containsSubstring([]string{r.URL.Path}, "/storage/auth/token") {
			resp, err := rt.RoundTrip(r)

			return resp, err
		}

		return queueHandler(submit, status, result)(r)
	})

	return New(
		WithHTTPClient(&http.Client{Transport: combined, Timeout: 10 * time.Second}),
		WithKey("test"),
	)
}

// TestDefaultSamePointer verifies that Default() returns the same *Client on
// repeated calls (sync.OnceValue semantics).
func TestDefaultSamePointer(t *testing.T) {
	// Do NOT install SetDefaultClientForTest here — we want the real once-value.
	// Set FAL_KEY so New() doesn't fail to build the auth manager.
	t.Setenv("FAL_KEY", "test")
	a := Default()
	b := Default()
	if a != b {
		t.Errorf("Default() returned different pointers: %p vs %p", a, b)
	}
}

// The package-level function tests below must NOT call t.Parallel(): they swap
// the shared package var defaultClient via SetDefaultClientForTest, so running
// them concurrently would race on that var (and on each other's swaps).
func TestPkgRun(t *testing.T) {
	t.Setenv("FAL_KEY", "test")
	c := newStubClient(t)
	restore := SetDefaultClientForTest(c)
	defer restore()

	_, err := Run(context.Background(), "fal-ai/fast-sdxl", map[string]any{"prompt": "x"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestPkgSubmit(t *testing.T) {
	t.Setenv("FAL_KEY", "test")
	c := newStubClient(t)
	restore := SetDefaultClientForTest(c)
	defer restore()

	h, err := Submit(context.Background(), "fal-ai/fast-sdxl", map[string]any{})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if h == nil {
		t.Fatal("Submit returned nil handle")
	}
}

func TestPkgSubscribe(t *testing.T) {
	t.Setenv("FAL_KEY", "test")
	c := newStubClient(t)
	restore := SetDefaultClientForTest(c)
	defer restore()

	_, err := Subscribe(context.Background(), "fal-ai/fast-sdxl", map[string]any{},
		WithInterval(time.Millisecond))
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
}

func TestPkgStream(t *testing.T) {
	t.Setenv("FAL_KEY", "test")
	sseBody := "data: {\"chunk\":\"hello\"}\n\ndata: [DONE]\n\n"
	c := New(
		WithHTTPClient(&http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"text/event-stream"}},
					Body:       nopRC(sseBody),
				}, nil
			}),
			Timeout: 10 * time.Second,
		}),
		WithKey("test"),
	)
	restore := SetDefaultClientForTest(c)
	defer restore()

	seq := Stream(context.Background(), "fal-ai/fast-sdxl", map[string]any{})
	for event, err := range seq {
		if err != nil {
			break
		}
		_ = event

		break
	}
}

func TestPkgStatusOf(t *testing.T) {
	t.Setenv("FAL_KEY", "test")
	c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
		return jsonResp(`{"status":"IN_QUEUE","queue_position":1}`), nil
	})
	restore := SetDefaultClientForTest(c)
	defer restore()

	_, err := StatusOf(context.Background(), "fal-ai/fast-sdxl", "req-s", false)
	if err != nil {
		t.Fatalf("StatusOf: %v", err)
	}
}

func TestPkgResult(t *testing.T) {
	t.Setenv("FAL_KEY", "test")
	c := newStubClient(t)
	restore := SetDefaultClientForTest(c)
	defer restore()

	_, err := Result(context.Background(), "fal-ai/fast-sdxl", "req-pkg")
	if err != nil {
		t.Fatalf("Result: %v", err)
	}
}

func TestPkgCancel(t *testing.T) {
	t.Setenv("FAL_KEY", "test")
	c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
		return jsonResp("{}"), nil
	})
	restore := SetDefaultClientForTest(c)
	defer restore()

	if err := Cancel(context.Background(), "fal-ai/fast-sdxl", "req-c"); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
}

func TestPkgGetHandle(t *testing.T) {
	t.Setenv("FAL_KEY", "test")
	c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
		t.Error("unexpected network call from GetHandle")

		return nil, errUnexpectedCall
	})
	restore := SetDefaultClientForTest(c)
	defer restore()

	h, err := GetHandle("fal-ai/fast-sdxl", "req-gh")
	if err != nil {
		t.Fatalf("GetHandle: %v", err)
	}
	if h.RequestID != "req-gh" {
		t.Errorf("RequestID = %q, want req-gh", h.RequestID)
	}
}

func TestPkgUpload(t *testing.T) {
	t.Setenv("FAL_KEY", "test")
	rt, _ := uploadHandler(`{"access_url":"https://cdn.example/upload.bin"}`)
	c := New(
		WithHTTPClient(&http.Client{Transport: rt, Timeout: 10 * time.Second}),
		WithKey("test"),
	)
	restore := SetDefaultClientForTest(c)
	defer restore()

	url, err := Upload(context.Background(), []byte("data"), "application/octet-stream", "f.bin")
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if url == "" {
		t.Error("Upload returned empty URL")
	}
}

func TestPkgUploadFile(t *testing.T) {
	t.Setenv("FAL_KEY", "test")
	rt, _ := uploadHandler(`{"access_url":"https://cdn.example/upload.txt"}`)
	c := New(
		WithHTTPClient(&http.Client{Transport: rt, Timeout: 10 * time.Second}),
		WithKey("test"),
	)
	restore := SetDefaultClientForTest(c)
	defer restore()

	dir := t.TempDir()
	path := filepath.Join(dir, "up.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	url, err := UploadFile(context.Background(), path)
	if err != nil {
		t.Fatalf("UploadFile: %v", err)
	}
	if url == "" {
		t.Error("UploadFile returned empty URL")
	}
}

func TestPkgUploadImage(t *testing.T) {
	t.Setenv("FAL_KEY", "test")
	rt, _ := uploadHandler(`{"access_url":"https://cdn.example/img.jpg"}`)
	c := New(
		WithHTTPClient(&http.Client{Transport: rt, Timeout: 10 * time.Second}),
		WithKey("test"),
	)
	restore := SetDefaultClientForTest(c)
	defer restore()

	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	url, err := UploadImage(context.Background(), img, FormatJPEG)
	if err != nil {
		t.Fatalf("UploadImage: %v", err)
	}
	if url == "" {
		t.Error("UploadImage returned empty URL")
	}
}

// TestPkgRealtime asserts that the package-level Realtime returns an error for an
// invalid application id ("@@bad@@" fails appid.Parse before any network dial, so
// the error is deterministic). The realtime happy path is covered in package
// realtime, since websocket.Dial bypasses the injected RoundTripper.
func TestPkgRealtime(t *testing.T) {
	t.Setenv("FAL_KEY", "test")
	c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
		return jsonResp("{}"), nil
	})
	restore := SetDefaultClientForTest(c)
	defer restore()

	_, err := Realtime(context.Background(), "@@bad@@")
	if err == nil {
		t.Error("Realtime: expected error for invalid application id, got nil")
	}
}

// TestPkgWSConnect asserts that the package-level WSConnect returns an error for
// the same reason as TestPkgRealtime.
func TestPkgWSConnect(t *testing.T) {
	t.Setenv("FAL_KEY", "test")
	c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
		return jsonResp("{}"), nil
	})
	restore := SetDefaultClientForTest(c)
	defer restore()

	_, err := WSConnect(context.Background(), "@@bad@@")
	if err == nil {
		t.Error("WSConnect: expected error for invalid application id, got nil")
	}
}

// nopRC returns an io.ReadCloser backed by a string.
func nopRC(s string) io.ReadCloser {
	return io.NopCloser(strings.NewReader(s))
}
