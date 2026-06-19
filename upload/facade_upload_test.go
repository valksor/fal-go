package upload

import (
	"context"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/valksor/fal-go/option"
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
