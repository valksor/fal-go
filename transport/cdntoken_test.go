package transport

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// tokenResponse writes a JSON token response to w.
func tokenResponse(w http.ResponseWriter, token, tokenType, baseURL, expiresAt string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"token":      token,
		"token_type": tokenType,
		"base_url":   baseURL,
		"expires_at": expiresAt,
	})
}

func TestTokenAuthHeader(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		tokenType string
		token     string
		want      string
	}{
		{"bearer", "Bearer", "abc123", "Bearer abc123"},
		{"key", "Key", "secret", "Key secret"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tok := Token{token: tt.token, tokenType: tt.tokenType}
			if got := tok.AuthHeader(); got != tt.want {
				t.Errorf("AuthHeader() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestCDNTokenFetch_FullJSON verifies fetch populates all fields from a complete
// JSON response.
func TestCDNTokenFetch_FullJSON(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(2, time.Millisecond))

	expiry := time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenResponse(w, "tok1", "Key", "https://cdn.example.com", expiry)
	}))
	defer srv.Close()

	c := testCore(srv)
	tok, err := c.CDNToken(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tok.token != "tok1" {
		t.Errorf("token = %q, want tok1", tok.token)
	}
	if tok.tokenType != "Key" {
		t.Errorf("tokenType = %q, want Key", tok.tokenType)
	}
	if tok.BaseURL != "https://cdn.example.com" {
		t.Errorf("BaseURL = %q, want https://cdn.example.com", tok.BaseURL)
	}
}

// TestCDNTokenFetch_MissingFields verifies that missing token_type defaults to
// "Bearer" and missing base_url defaults to CDNBase.
func TestCDNTokenFetch_MissingFields(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(2, time.Millisecond))

	expiry := time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// token_type and base_url are empty.
		tokenResponse(w, "tok2", "", "", expiry)
	}))
	defer srv.Close()

	c := testCore(srv)
	tok, err := c.CDNToken(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tok.tokenType != "Bearer" {
		t.Errorf("tokenType = %q, want Bearer", tok.tokenType)
	}
	if tok.BaseURL != srv.URL {
		t.Errorf("BaseURL = %q, want %q", tok.BaseURL, srv.URL)
	}
}

// TestCDNTokenFetch_BadExpiryDefaultsTo5Min verifies that an unparseable
// expires_at results in a 5-minute expiry from now.
func TestCDNTokenFetch_BadExpiryDefaultsTo5Min(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(2, time.Millisecond))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenResponse(w, "tok3", "Bearer", "", "NOT_A_DATE")
	}))
	defer srv.Close()

	c := testCore(srv)
	before := time.Now()
	tok, err := c.CDNToken(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// expiresAt should be ~5 minutes from now.
	wantMin := before.Add(4 * time.Minute)
	wantMax := before.Add(6 * time.Minute)
	if tok.expiresAt.Before(wantMin) || tok.expiresAt.After(wantMax) {
		t.Errorf("expiresAt = %v, want in [%v, %v]", tok.expiresAt, wantMin, wantMax)
	}
}

// TestCDNTokenFetch_HTTP401 verifies an auth error from the server propagates.
func TestCDNTokenFetch_HTTP401(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(2, time.Millisecond))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = fmt.Fprint(w, `{"detail":"unauthorized"}`)
	}))
	defer srv.Close()

	c := testCore(srv)
	_, err := c.CDNToken(context.Background())
	if err == nil {
		t.Fatal("expected error for 401")
	}
}

// TestCDNTokenFetch_HTTP500 verifies a server error propagates.
func TestCDNTokenFetch_HTTP500(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(2, time.Millisecond))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := testCore(srv)
	_, err := c.CDNToken(context.Background())
	if err == nil {
		t.Fatal("expected error for 500")
	}
}

// TestCDNTokenFetch_MalformedJSON verifies that DoJSON wraps malformed JSON
// into an error (non-nil), meaning CDNToken fails.
func TestCDNTokenFetch_MalformedJSON(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(2, time.Millisecond))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{NOT VALID JSON`)
	}))
	defer srv.Close()

	c := testCore(srv)
	_, err := c.CDNToken(context.Background())
	if err == nil {
		t.Fatal("expected error for malformed JSON")
	}
}

// TestCDNTokenCached_FreshHit verifies that a fresh cached token is returned
// without a network call.
func TestCDNTokenCached_FreshHit(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		expiry := time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339)
		tokenResponse(w, "cached_tok", "Bearer", "", expiry)
	}))
	defer srv.Close()

	c := testCore(srv)

	// First call — fetches.
	tok1, err := c.CDNToken(context.Background())
	if err != nil {
		t.Fatalf("first CDNToken: %v", err)
	}

	// Second call — should hit cache.
	tok2, err := c.CDNToken(context.Background())
	if err != nil {
		t.Fatalf("second CDNToken: %v", err)
	}

	if tok1.token != tok2.token {
		t.Errorf("token mismatch: %q vs %q", tok1.token, tok2.token)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("expected 1 fetch, got %d", got)
	}
}

// TestCDNTokenCached_EmptyMiss verifies that an empty stored token results in a
// cache miss (fetch is triggered).
func TestCDNTokenCached_EmptyMiss(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(2, time.Millisecond))

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		expiry := time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339)
		tokenResponse(w, "new_tok", "Bearer", "", expiry)
	}))
	defer srv.Close()

	c := testCore(srv)

	// Manually set an empty token to simulate an empty cache.
	c.cdn.mu.Lock()
	c.cdn.tok = Token{} // empty token string
	c.cdn.mu.Unlock()

	_, err := c.CDNToken(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := calls.Load(); got < 1 {
		t.Errorf("expected at least 1 fetch, got %d", got)
	}
}

// TestCDNTokenCached_ExpiredMiss verifies that an expired token causes a cache
// miss.
func TestCDNTokenCached_ExpiredMiss(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(2, time.Millisecond))

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		expiry := time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339)
		tokenResponse(w, "refreshed_tok", "Bearer", "", expiry)
	}))
	defer srv.Close()

	c := testCore(srv)

	// Manually inject an expired token.
	c.cdn.mu.Lock()
	c.cdn.tok = Token{
		token:     "old_tok",
		tokenType: "Bearer",
		expiresAt: time.Now().Add(-time.Minute), // expired
	}
	c.cdn.mu.Unlock()

	tok, err := c.CDNToken(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tok.token != "refreshed_tok" {
		t.Errorf("expected refreshed token, got %q", tok.token)
	}
	if got := calls.Load(); got < 1 {
		t.Errorf("expected at least 1 fetch, got %d", got)
	}
}

// TestCDNTokenCached_LeewayMiss verifies that a token expiring within the 60s
// leeway is treated as a cache miss.
func TestCDNTokenCached_LeewayMiss(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(2, time.Millisecond))

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		expiry := time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339)
		tokenResponse(w, "leeway_tok", "Bearer", "", expiry)
	}))
	defer srv.Close()

	c := testCore(srv)

	// Token expires in 30s — within the 60s leeway, so cached() should return false.
	c.cdn.mu.Lock()
	c.cdn.tok = Token{
		token:     "expiring_tok",
		tokenType: "Bearer",
		expiresAt: time.Now().Add(30 * time.Second),
	}
	c.cdn.mu.Unlock()

	tok, err := c.CDNToken(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tok.token != "leeway_tok" {
		t.Errorf("expected leeway_tok, got %q", tok.token)
	}
}

// TestCDNTokenGet_CacheHitSkipsFetch verifies get() returns cached token without
// calling fetch.
func TestCDNTokenGet_CacheHitSkipsFetch(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		expiry := time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339)
		tokenResponse(w, "fetched", "Bearer", "", expiry)
	}))
	defer srv.Close()

	c := testCore(srv)

	// Pre-populate a valid token.
	c.cdn.mu.Lock()
	c.cdn.tok = Token{
		token:     "cached",
		tokenType: "Bearer",
		expiresAt: time.Now().Add(10 * time.Minute),
	}
	c.cdn.mu.Unlock()

	tok, err := c.cdn.get(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tok.token != "cached" {
		t.Errorf("expected cached token, got %q", tok.token)
	}
	if got := calls.Load(); got != 0 {
		t.Errorf("expected 0 fetches, got %d", got)
	}
}

// TestCDNTokenSingleflightCoalescing verifies that N concurrent calls to get()
// when the cache is empty result in exactly 1 fetch.
// This test is serial (no t.Parallel) and blocks the handler on a channel to
// keep the in-flight window open while all goroutines arrive.
func TestCDNTokenSingleflightCoalescing(t *testing.T) {
	t.Cleanup(SetRetryParamsForTest(2, time.Millisecond))

	// gate is released after all goroutines have issued their get() call.
	gate := make(chan struct{})
	var fetchCount atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetchCount.Add(1)
		// Block until the test releases the gate so the singleflight window
		// stays open while the other goroutines arrive.
		<-gate
		expiry := time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339)
		tokenResponse(w, "sf_tok", "Bearer", "", expiry)
	}))
	defer srv.Close()

	c := testCore(srv)
	// Ensure cache is empty.
	c.cdn.mu.Lock()
	c.cdn.tok = Token{}
	c.cdn.mu.Unlock()

	const n = 5
	results := make(chan error, n)
	started := make(chan struct{}, n)
	var wg sync.WaitGroup

	for range n {
		wg.Go(func() {
			started <- struct{}{}
			_, err := c.cdn.get(context.Background())
			results <- err
		})
	}

	// Barrier: wait until all goroutines are running and about to call get(),
	// removing any dependence on goroutine-scheduling latency.
	for range n {
		<-started
	}
	// Confirm the single leader has entered the handler and is blocked on gate,
	// i.e. the singleflight has an in-flight call for the followers to coalesce
	// onto. The leader cannot complete (and cache) until we close the gate, so the
	// followers reaching get() find the key in-flight rather than racing a cache
	// fill. A short settle covers the tiny cached()->singleflight.Do window.
	for fetchCount.Load() == 0 {
		runtime.Gosched()
	}
	time.Sleep(10 * time.Millisecond)
	// Release the handler.
	close(gate)

	// Wait for all goroutines.
	wg.Wait()
	close(results)

	for err := range results {
		if err != nil {
			t.Errorf("unexpected error from concurrent get: %v", err)
		}
	}

	if got := fetchCount.Load(); got != 1 {
		t.Errorf("expected exactly 1 fetch, got %d", got)
	}
}
