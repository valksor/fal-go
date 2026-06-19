package upload

import (
	"context"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/valksor/fal-go/encode"
	"github.com/valksor/fal-go/option"
	"github.com/valksor/fal-go/storage"
)

func TestUploadSinglePart(t *testing.T) {
	var tokenCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /storage/auth/token", cdnTokenHandler(&tokenCalls))
	mux.HandleFunc("POST /files/upload", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer cdntok" {
			t.Errorf("upload auth = %q, want Bearer cdntok", got)
		}
		fmt.Fprintf(w, `{"access_url":"http://%s/files/abc"}`, r.Host)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	core := testCore(srv)

	url, err := Upload(context.Background(), core, []byte("hello"), "text/plain", "h.txt", option.ResolveUpload())
	if err != nil {
		t.Fatal(err)
	}
	if url == "" {
		t.Error("empty access url")
	}
}

func TestUploadConcurrentTokenFetchedOnce(t *testing.T) {
	var tokenCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /storage/auth/token", cdnTokenHandler(&tokenCalls))
	mux.HandleFunc("POST /files/upload", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"access_url":"http://%s/files/abc"}`, r.Host)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	core := testCore(srv)

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := Upload(context.Background(), core, []byte("x"), "text/plain", "", option.ResolveUpload()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := tokenCalls.Load(); got != 1 {
		t.Errorf("CDN token endpoint hit %d times, want 1", got)
	}
}

func TestUploadFallbackOnNonAuthError(t *testing.T) {
	var gcsInitiated atomic.Int32
	var tokenCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /storage/auth/token", cdnTokenHandler(&tokenCalls))
	mux.HandleFunc("POST /files/upload", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError) // non-auth -> should fall through
	})
	mux.HandleFunc("POST /storage/upload/initiate", func(w http.ResponseWriter, r *http.Request) {
		gcsInitiated.Add(1)
		fmt.Fprintf(w, `{"upload_url":"http://%s/gcs-put","file_url":"http://%s/files/gcs"}`, r.Host, r.Host)
	})
	mux.HandleFunc("PUT /gcs-put", func(w http.ResponseWriter, r *http.Request) {})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	core := testCore(srv)

	url, err := Upload(context.Background(), core, []byte("x"), "text/plain", "f", option.ResolveUpload(option.WithFallbackRepository("fal")))
	if err != nil {
		t.Fatal(err)
	}
	if url == "" || gcsInitiated.Load() != 1 {
		t.Errorf("expected GCS fallback, url=%q gcsInitiated=%d", url, gcsInitiated.Load())
	}
}

func TestUploadFallsBackOnAuthError(t *testing.T) {
	// The Python client falls back on ANY exception, including auth errors, so a
	// 403 from fal_v3 must still try the next repository in the chain.
	var gcsInitiated atomic.Int32
	var tokenCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /storage/auth/token", cdnTokenHandler(&tokenCalls))
	mux.HandleFunc("POST /files/upload", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden) // auth error -> still falls through
	})
	mux.HandleFunc("POST /storage/upload/initiate", func(w http.ResponseWriter, r *http.Request) {
		gcsInitiated.Add(1)
		fmt.Fprintf(w, `{"upload_url":"http://%s/gcs-put","file_url":"http://%s/files/gcs"}`, r.Host, r.Host)
	})
	mux.HandleFunc("PUT /gcs-put", func(w http.ResponseWriter, r *http.Request) {})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	core := testCore(srv)

	url, err := Upload(context.Background(), core, []byte("x"), "text/plain", "f", option.ResolveUpload(option.WithFallbackRepository("fal")))
	if err != nil {
		t.Fatal(err)
	}
	if url == "" || gcsInitiated.Load() != 1 {
		t.Errorf("expected GCS fallback after auth error, url=%q gcsInitiated=%d", url, gcsInitiated.Load())
	}
}

func TestUploadDefaultChainFallsBackToFal(t *testing.T) {
	// With no WithFallbackRepository the chain defaults to ["fal_v3", "fal"], so a
	// fal_v3 failure must fall back to GCS without the caller opting in.
	var gcsInitiated atomic.Int32
	var tokenCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /storage/auth/token", cdnTokenHandler(&tokenCalls))
	mux.HandleFunc("POST /files/upload", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	mux.HandleFunc("POST /storage/upload/initiate", func(w http.ResponseWriter, r *http.Request) {
		gcsInitiated.Add(1)
		fmt.Fprintf(w, `{"upload_url":"http://%s/gcs-put","file_url":"http://%s/files/gcs"}`, r.Host, r.Host)
	})
	mux.HandleFunc("PUT /gcs-put", func(w http.ResponseWriter, r *http.Request) {})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	core := testCore(srv)

	url, err := Upload(context.Background(), core, []byte("x"), "text/plain", "f", option.ResolveUpload())
	if err != nil {
		t.Fatal(err)
	}
	if url == "" || gcsInitiated.Load() != 1 {
		t.Errorf("expected default GCS fallback, url=%q gcsInitiated=%d", url, gcsInitiated.Load())
	}
}

// TestUploadFile uploads a real temp file through the fake CDN server and
// asserts the returned URL is non-empty.
func TestUploadFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "hello.txt")
	if err := os.WriteFile(path, []byte("hello upload"), 0o600); err != nil {
		t.Fatal(err)
	}

	var tokenCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /storage/auth/token", cdnTokenHandler(&tokenCalls))
	mux.HandleFunc("POST /files/upload", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"access_url":"http://%s/files/hello"}`, r.Host)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	core := testCore(srv)

	url, err := UploadFile(context.Background(), core, path, option.ResolveUpload())
	if err != nil {
		t.Fatal(err)
	}
	if url == "" {
		t.Error("expected non-empty access URL from UploadFile")
	}
}

// TestUploadFileMissing asserts that UploadFile returns an error when the path
// does not exist.
func TestUploadFileMissing(t *testing.T) {
	t.Parallel()

	// No server needed — the error is returned before any network call.
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	core := testCore(srv)

	_, err := UploadFile(context.Background(), core, "/nonexistent/path/no.bin", option.ResolveUpload())
	if err == nil {
		t.Error("expected error for missing file")
	}
}

// TestUploadImageJPEGExplicit drives the FormatJPEG branch of UploadImage.
func TestUploadImageJPEGExplicit(t *testing.T) {
	t.Parallel()

	var gotContentType string
	var tokenCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /storage/auth/token", cdnTokenHandler(&tokenCalls))
	mux.HandleFunc("POST /files/upload", func(w http.ResponseWriter, r *http.Request) {
		gotContentType = r.Header.Get("Content-Type")
		fmt.Fprintf(w, `{"access_url":"http://%s/files/img"}`, r.Host)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	core := testCore(srv)

	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	if _, err := UploadImage(context.Background(), core, img, encode.FormatJPEG, option.ResolveUpload()); err != nil {
		t.Fatal(err)
	}
	if gotContentType != "image/jpeg" {
		t.Errorf("Content-Type = %q, want image/jpeg", gotContentType)
	}
}

// TestUploadImagePNG drives the FormatPNG branch of UploadImage.
func TestUploadImagePNG(t *testing.T) {
	t.Parallel()

	var gotContentType string
	var tokenCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /storage/auth/token", cdnTokenHandler(&tokenCalls))
	mux.HandleFunc("POST /files/upload", func(w http.ResponseWriter, r *http.Request) {
		gotContentType = r.Header.Get("Content-Type")
		fmt.Fprintf(w, `{"access_url":"http://%s/files/img.png"}`, r.Host)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	core := testCore(srv)

	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	if _, err := UploadImage(context.Background(), core, img, encode.FormatPNG, option.ResolveUpload()); err != nil {
		t.Fatal(err)
	}
	if gotContentType != "image/png" {
		t.Errorf("Content-Type = %q, want image/png", gotContentType)
	}
}

// TestUploadImageUnsupportedFormat exercises the default/error branch.
func TestUploadImageUnsupportedFormat(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	core := testCore(srv)

	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	_, err := UploadImage(context.Background(), core, img, encode.ImageFormat("webp"), option.ResolveUpload())
	if err == nil {
		t.Error("expected error for unsupported image format")
	}
}

// TestUploadWithLifecycle exercises applyLifecycleHeaders via a CDN upload with
// WithLifecycle set. The test asserts the lifecycle header is present.
func TestUploadWithLifecycle(t *testing.T) {
	t.Parallel()

	var gotLifecycle string
	var tokenCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /storage/auth/token", cdnTokenHandler(&tokenCalls))
	mux.HandleFunc("POST /files/upload", func(w http.ResponseWriter, r *http.Request) {
		gotLifecycle = r.Header.Get("X-Fal-Object-Lifecycle")
		fmt.Fprintf(w, `{"access_url":"http://%s/files/lc"}`, r.Host)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	core := testCore(srv)

	lc := &storage.Settings{ExpiresIn: storage.Expire1h}
	url, err := Upload(context.Background(), core, []byte("hi"), "text/plain", "f.txt",
		option.ResolveUpload(option.WithLifecycle(lc)))
	if err != nil {
		t.Fatal(err)
	}
	if url == "" {
		t.Error("expected non-empty URL with lifecycle option")
	}
	if !strings.Contains(gotLifecycle, "expiration_duration_seconds") {
		t.Errorf("X-Fal-Object-Lifecycle = %q, want expiration_duration_seconds", gotLifecycle)
	}
}

// TestUploadGCSPrimaryRepository exercises gcsUpload directly by setting the
// primary repository to "fal" (skipping the CDN path entirely).
func TestUploadGCSPrimaryRepository(t *testing.T) {
	t.Parallel()

	var gcsInitiated atomic.Int32
	mux := http.NewServeMux()
	// No CDN token endpoint needed — gcs does not use the CDN token.
	mux.HandleFunc("POST /storage/upload/initiate", func(w http.ResponseWriter, r *http.Request) {
		gcsInitiated.Add(1)
		fmt.Fprintf(w, `{"upload_url":"http://%s/gcs-put","file_url":"http://%s/files/gcs-primary"}`, r.Host, r.Host)
	})
	mux.HandleFunc("PUT /gcs-put", func(w http.ResponseWriter, r *http.Request) {})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	core := testCore(srv)

	url, err := Upload(context.Background(), core, []byte("data"), "application/octet-stream", "d.bin",
		option.ResolveUpload(
			option.WithRepository("fal"),
			option.WithFallbackRepository(), // no fallback needed
		))
	if err != nil {
		t.Fatal(err)
	}
	if url == "" || gcsInitiated.Load() != 1 {
		t.Errorf("expected GCS primary upload, url=%q gcsInitiated=%d", url, gcsInitiated.Load())
	}
}

// TestUploadWithLifecycleGCS exercises applyLifecycleHeaders on the GCS initiate
// request path.
func TestUploadWithLifecycleGCS(t *testing.T) {
	t.Parallel()

	var gotLifecycle string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /storage/upload/initiate", func(w http.ResponseWriter, r *http.Request) {
		gotLifecycle = r.Header.Get("X-Fal-Object-Lifecycle")
		fmt.Fprintf(w, `{"upload_url":"http://%s/gcs-put","file_url":"http://%s/files/lc-gcs"}`, r.Host, r.Host)
	})
	mux.HandleFunc("PUT /gcs-put", func(w http.ResponseWriter, r *http.Request) {})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	core := testCore(srv)

	lc := &storage.Settings{ExpiresIn: storage.Expire1d}
	url, err := Upload(context.Background(), core, []byte("x"), "text/plain", "",
		option.ResolveUpload(
			option.WithRepository("fal"),
			option.WithFallbackRepository(),
			option.WithLifecycle(lc),
		))
	if err != nil {
		t.Fatal(err)
	}
	if url == "" {
		t.Error("expected non-empty URL with lifecycle + GCS")
	}
	if !strings.Contains(gotLifecycle, "expiration_duration_seconds") {
		t.Errorf("X-Fal-Object-Lifecycle on GCS = %q, want expiration_duration_seconds", gotLifecycle)
	}
}

// TestNormalizeRepositoriesCDNAlias ensures "cdn" is silently aliased to "fal_v3".
func TestNormalizeRepositoriesCDNAlias(t *testing.T) {
	t.Parallel()

	o := option.ResolveUpload(option.WithRepository("cdn"), option.WithFallbackRepository())
	repos, err := normalizeRepositories(o)
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 1 || repos[0] != "fal_v3" {
		t.Errorf("normalizeRepositories with cdn = %v, want [fal_v3]", repos)
	}
}

// TestNormalizeRepositoriesInvalidRepo asserts an error for unknown repos.
func TestNormalizeRepositoriesInvalidRepo(t *testing.T) {
	t.Parallel()

	o := option.ResolveUpload(option.WithRepository("s3"), option.WithFallbackRepository())
	if _, err := normalizeRepositories(o); err == nil {
		t.Error("expected error for unknown repository")
	}
}

// An empty ImageFormat must default to JPEG, so the upload carries
// Content-Type: image/jpeg (mirroring fal_client.upload_image's format="jpeg").
func TestUploadImageEmptyFormatDefaultsJPEG(t *testing.T) {
	var tokenCalls atomic.Int32
	var gotContentType string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /storage/auth/token", cdnTokenHandler(&tokenCalls))
	mux.HandleFunc("POST /files/upload", func(w http.ResponseWriter, r *http.Request) {
		gotContentType = r.Header.Get("Content-Type")
		fmt.Fprintf(w, `{"access_url":"http://%s/files/abc"}`, r.Host)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	core := testCore(srv)

	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	if _, err := UploadImage(context.Background(), core, img, "", option.ResolveUpload()); err != nil {
		t.Fatal(err)
	}
	if gotContentType != "image/jpeg" {
		t.Errorf("Content-Type = %q, want image/jpeg", gotContentType)
	}
}

// TestUploadFileNoExtension exercises the contentType == "" branch in UploadFile:
// a file with no extension gets "application/octet-stream".
func TestUploadFileNoExtension(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "noext")
	if err := os.WriteFile(path, []byte("bytes"), 0o600); err != nil {
		t.Fatal(err)
	}

	var gotContentType string
	var tokenCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /storage/auth/token", cdnTokenHandler(&tokenCalls))
	mux.HandleFunc("POST /files/upload", func(w http.ResponseWriter, r *http.Request) {
		gotContentType = r.Header.Get("Content-Type")
		fmt.Fprintf(w, `{"access_url":"http://%s/files/noext"}`, r.Host)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	core := testCore(srv)

	if _, err := UploadFile(context.Background(), core, path, option.ResolveUpload()); err != nil {
		t.Fatal(err)
	}
	if gotContentType != "application/octet-stream" {
		t.Errorf("Content-Type = %q, want application/octet-stream for extensionless file", gotContentType)
	}
}

// TestUploadInvalidLifecycleRejectedEarly exercises the o.Lifecycle.LifecycleJSON()
// error path inside upload(), which rejects a bad lifecycle before any network call.
func TestUploadInvalidLifecycleRejectedEarly(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	core := testCore(srv)

	// ExpiresInSeconds <= 0 is invalid per storage.Settings.
	lc := &storage.Settings{ExpiresInSeconds: -1}
	_, err := Upload(context.Background(), core, []byte("x"), "text/plain", "f.txt",
		option.ResolveUpload(option.WithLifecycle(lc)))
	if err == nil {
		t.Error("expected error for invalid lifecycle (ExpiresInSeconds <= 0)")
	}
}

// TestUploadLargeEmptyFileName exercises the multipart path's `fn = "upload.bin"`
// fallback when fileName is empty and data exceeds the threshold.
// This test mutates the package-level multipartThreshold, so it must not run in
// parallel with other tests that perform CDN uploads.
func TestUploadLargeEmptyFileName(t *testing.T) {
	origThreshold := multipartThreshold
	multipartThreshold = 4
	defer func() { multipartThreshold = origThreshold }()

	var tokenCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /storage/auth/token", cdnTokenHandler(&tokenCalls))
	mux.HandleFunc("POST /files/upload/multipart", func(w http.ResponseWriter, r *http.Request) {
		// Return a valid initiate response so the upload proceeds.
		fmt.Fprintf(w, `{"access_url":"http://%s/files/mp","uploadId":"up1"}`, r.Host)
	})
	mux.HandleFunc("PUT /files/mp/multipart/up1/1", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", "etag-1")
	})
	mux.HandleFunc("POST /files/mp/multipart/up1/complete", func(w http.ResponseWriter, r *http.Request) {})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	core := testCore(srv)

	// fileName is empty — exercises the `fn = "upload.bin"` branch.
	url, err := Upload(context.Background(), core, []byte("12345"), "application/octet-stream", "",
		option.ResolveUpload())
	if err != nil {
		t.Fatal(err)
	}
	if url == "" {
		t.Error("expected non-empty URL for large upload with empty fileName")
	}
}
