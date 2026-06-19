package upload

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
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

func cdnTokenHandler(calls *atomic.Int32) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		exp := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
		fmt.Fprintf(w, `{"token":"cdntok","token_type":"Bearer","base_url":%q,"expires_at":%q}`,
			"http://"+r.Host, exp)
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
	core := testCore(srv)

	// Default chain (["fal_v3","fal"]) but the large+fal_v3 path must not fall back.
	_, err := Upload(context.Background(), core, []byte("0123456789"), "application/octet-stream", "big.bin", option.ResolveUpload())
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
	core := testCore(srv)

	// 10 bytes, chunk 4 -> 3 parts.
	url, err := Upload(context.Background(), core, []byte("0123456789"), "application/octet-stream", "big.bin", option.ResolveUpload())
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
