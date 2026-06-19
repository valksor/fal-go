package fal

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func cdnTokenHandler(calls *atomic.Int32) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		exp := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
		fmt.Fprintf(w, `{"token":"cdntok","token_type":"Bearer","base_url":%q,"expires_at":%q}`,
			"http://"+r.Host, exp)
	}
}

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
	c := testClient(t, srv)

	url, err := c.Upload(context.Background(), []byte("hello"), "text/plain", "h.txt")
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
	c := testClient(t, srv)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.Upload(context.Background(), []byte("x"), "text/plain", ""); err != nil {
				t.Error(err)
			}
		}()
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
	c := testClient(t, srv)

	url, err := c.Upload(context.Background(), []byte("x"), "text/plain", "f", WithFallbackRepository("fal"))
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
	c := testClient(t, srv)

	url, err := c.Upload(context.Background(), []byte("x"), "text/plain", "f", WithFallbackRepository("fal"))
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
	c := testClient(t, srv)

	url, err := c.Upload(context.Background(), []byte("x"), "text/plain", "f")
	if err != nil {
		t.Fatal(err)
	}
	if url == "" || gcsInitiated.Load() != 1 {
		t.Errorf("expected default GCS fallback, url=%q gcsInitiated=%d", url, gcsInitiated.Load())
	}
}

func TestLargeUploadDoesNotFallBackToGCS(t *testing.T) {
	// A >threshold upload whose primary repo is fal_v3 is multipart and returned
	// directly; a multipart failure must NOT fall through to GCS, matching Python.
	origThreshold := multipartThreshold
	multipartThreshold = 8
	defer func() { multipartThreshold = origThreshold }()

	var gcsInitiated atomic.Int32
	var tokenCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /storage/auth/token", cdnTokenHandler(&tokenCalls))
	mux.HandleFunc("POST /files/upload/multipart", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError) // multipart init fails
	})
	mux.HandleFunc("POST /storage/upload/initiate", func(w http.ResponseWriter, r *http.Request) {
		gcsInitiated.Add(1)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := testClient(t, srv)

	// Default chain (["fal_v3","fal"]) but the large+fal_v3 path must not fall back.
	_, err := c.Upload(context.Background(), []byte("0123456789"), "application/octet-stream", "big.bin")
	if err == nil {
		t.Fatal("expected multipart failure to surface")
	}
	if gcsInitiated.Load() != 0 {
		t.Error("large fal_v3 multipart failure must not fall back to GCS")
	}
}

func TestMultipartUploadOutOfOrder(t *testing.T) {
	origThreshold, origChunk := multipartThreshold, multipartChunkSize
	multipartThreshold, multipartChunkSize = 8, 4
	defer func() { multipartThreshold, multipartChunkSize = origThreshold, origChunk }()

	var tokenCalls atomic.Int32
	var completeParts []int
	// Barrier: part 1 blocks until parts 2 and 3 have been served, deterministically
	// forcing out-of-order completion (not relying on scheduler timing).
	var others atomic.Int32
	gate := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("POST /storage/auth/token", cdnTokenHandler(&tokenCalls))
	mux.HandleFunc("POST /files/upload/multipart", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"access_url":"http://%s/files/mp","uploadId":"up1"}`, r.Host)
	})
	mux.HandleFunc("PUT /files/mp/multipart/up1/{part}", func(w http.ResponseWriter, r *http.Request) {
		part := r.PathValue("part")
		if part == "1" {
			select {
			case <-gate:
			case <-time.After(2 * time.Second):
				t.Error("timed out waiting for parts 2 and 3")
			}
		} else if others.Add(1) == 2 {
			close(gate)
		}
		w.Header().Set("ETag", "etag-"+part)
	})
	mux.HandleFunc("POST /files/mp/multipart/up1/complete", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload struct {
			Parts []struct {
				PartNumber int    `json:"partNumber"`
				ETag       string `json:"etag"`
			} `json:"parts"`
		}
		json.Unmarshal(body, &payload)
		for _, p := range payload.Parts {
			completeParts = append(completeParts, p.PartNumber)
			if p.ETag != fmt.Sprintf("etag-%d", p.PartNumber) {
				t.Errorf("part %d has wrong etag %q", p.PartNumber, p.ETag)
			}
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := testClient(t, srv)

	// 10 bytes, chunk 4 -> 3 parts.
	url, err := c.Upload(context.Background(), []byte("0123456789"), "application/octet-stream", "big.bin")
	if err != nil {
		t.Fatal(err)
	}
	if url == "" {
		t.Error("empty access url")
	}
	want := []int{1, 2, 3}
	if fmt.Sprint(completeParts) != fmt.Sprint(want) {
		t.Errorf("complete parts = %v, want ascending %v", completeParts, want)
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
	c := testClient(t, srv)

	if _, err := c.UploadImage(context.Background(), testImage(), ""); err != nil {
		t.Fatal(err)
	}
	if gotContentType != "image/jpeg" {
		t.Errorf("Content-Type = %q, want image/jpeg", gotContentType)
	}
}
