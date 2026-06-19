package fal

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// clearAuthEnv removes ambient fal credentials so a test starts from a clean slate.
func clearAuthEnv(t *testing.T) {
	t.Helper()
	t.Setenv("FAL_KEY", "")
	t.Setenv("FAL_KEY_ID", "")
	t.Setenv("FAL_KEY_SECRET", "")
	t.Setenv("FAL_FORCE_AUTH_BY_USER", "")
	t.Setenv("FAL_HOME_DIR", "")
}

func TestAuthPrecedence(t *testing.T) {
	t.Run("explicit key", func(t *testing.T) {
		clearAuthEnv(t)
		c := New(WithKey("explicit"))
		h, err := c.authHeader(context.Background())
		if err != nil || h != "Key explicit" {
			t.Fatalf("got %q, %v", h, err)
		}
	})

	t.Run("FAL_KEY env", func(t *testing.T) {
		clearAuthEnv(t)
		t.Setenv("FAL_KEY", "envkey")
		c := New()
		h, err := c.authHeader(context.Background())
		if err != nil || h != "Key envkey" {
			t.Fatalf("got %q, %v", h, err)
		}
	})

	t.Run("key id and secret", func(t *testing.T) {
		clearAuthEnv(t)
		t.Setenv("FAL_KEY_ID", "id")
		t.Setenv("FAL_KEY_SECRET", "secret")
		c := New()
		h, err := c.authHeader(context.Background())
		if err != nil || h != "Key id:secret" {
			t.Fatalf("got %q, %v", h, err)
		}
	})

	t.Run("key id with colon accepted", func(t *testing.T) {
		// Python applies no validation: FAL_KEY_ID + FAL_KEY_SECRET are simply
		// joined with ':' (here yielding a token that itself contains a colon).
		clearAuthEnv(t)
		t.Setenv("FAL_KEY_ID", "bad:id")
		t.Setenv("FAL_KEY_SECRET", "secret")
		c := New()
		h, err := c.authHeader(context.Background())
		if err != nil || h != "Key bad:id:secret" {
			t.Fatalf("got %q, %v", h, err)
		}
	})

	t.Run("key id without secret falls through", func(t *testing.T) {
		// Python uses key-id+secret only when BOTH are present; a lone FAL_KEY_ID
		// falls through to the login-token file (here absent → missing creds).
		clearAuthEnv(t)
		t.Setenv("FAL_KEY_ID", "id")
		c := New()
		c.tokenFilePath = filepath.Join(t.TempDir(), "does-not-exist")
		_, err := c.authHeader(context.Background())
		if _, ok := err.(*MissingCredentialsError); !ok {
			t.Fatalf("expected *MissingCredentialsError, got %T", err)
		}
	})

	t.Run("missing credentials", func(t *testing.T) {
		clearAuthEnv(t)
		c := New()
		c.tokenFilePath = filepath.Join(t.TempDir(), "does-not-exist")
		_, err := c.authHeader(context.Background())
		if _, ok := err.(*MissingCredentialsError); !ok {
			t.Fatalf("expected *MissingCredentialsError, got %T", err)
		}
	})
}

func TestBearerTokenRefresh(t *testing.T) {
	clearAuthEnv(t)

	tokenFile := filepath.Join(t.TempDir(), "auth0_token")
	if err := os.WriteFile(tokenFile, []byte("refreshtok\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/oauth/token" {
			t.Errorf("unexpected refresh path %q", r.URL.Path)
		}
		w.Write([]byte(`{"access_token":"newaccess","expires_in":3600}`))
	}))
	defer srv.Close()

	c := New()
	c.tokenFilePath = tokenFile
	c.authBase = srv.URL

	h, err := c.authHeader(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if h != "Bearer newaccess" {
		t.Fatalf("got %q, want Bearer newaccess", h)
	}

	// The token file must be rewritten owner-only.
	if runtime.GOOS != "windows" {
		info, err := os.Stat(tokenFile)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf("token file perm = %o, want 600", perm)
		}
	}
}

func TestBearerRefreshConcurrent(t *testing.T) {
	clearAuthEnv(t)

	tokenFile := filepath.Join(t.TempDir(), "auth0_token")
	if err := os.WriteFile(tokenFile, []byte("refreshtok\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var refreshCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refreshCalls.Add(1)
		w.Write([]byte(`{"access_token":"newaccess","expires_in":3600}`))
	}))
	defer srv.Close()

	c := New()
	c.tokenFilePath = tokenFile
	c.authBase = srv.URL

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h, err := c.authHeader(context.Background())
			if err != nil || h != "Bearer newaccess" {
				t.Errorf("got %q, %v", h, err)
			}
		}()
	}
	wg.Wait()
	if got := refreshCalls.Load(); got != 1 {
		t.Errorf("OAuth refresh endpoint hit %d times, want 1", got)
	}
}

// jwtWithExp builds a minimal unsigned JWT whose payload carries the given exp.
func jwtWithExp(t *testing.T, exp int64) string {
	t.Helper()
	enc := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return base64.RawURLEncoding.EncodeToString(b)
	}
	return enc(map[string]string{"alg": "none"}) + "." + enc(map[string]int64{"exp": exp}) + ".sig"
}

func TestBearerRefreshFormEncodedAndRotation(t *testing.T) {
	clearAuthEnv(t)

	tokenFile := filepath.Join(t.TempDir(), "auth0_token")
	if err := os.WriteFile(tokenFile, []byte("oldrefresh\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var gotForm url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ct := r.Header.Get("Content-Type"); ct != "application/x-www-form-urlencoded" {
			t.Errorf("Content-Type = %q, want form-encoded", ct)
		}
		_ = r.ParseForm()
		gotForm = r.PostForm
		// Return a rotated refresh token.
		w.Write([]byte(`{"access_token":"acc1","refresh_token":"rotated","expires_in":3600}`))
	}))
	defer srv.Close()

	c := New()
	c.tokenFilePath = tokenFile
	c.authBase = srv.URL

	if _, err := c.authHeader(context.Background()); err != nil {
		t.Fatal(err)
	}
	if gotForm.Get("grant_type") != "refresh_token" || gotForm.Get("client_id") != auth0ClientID || gotForm.Get("refresh_token") != "oldrefresh" {
		t.Errorf("unexpected form payload: %v", gotForm)
	}
	// The rotated refresh token must be persisted to the file.
	refresh, access, err := readTokenFile(tokenFile)
	if err != nil {
		t.Fatal(err)
	}
	if refresh != "rotated" || access != "acc1" {
		t.Errorf("token file = (%q, %q), want (rotated, acc1)", refresh, access)
	}
}

func TestCachedAccessTokenReusedWithoutRefresh(t *testing.T) {
	clearAuthEnv(t)

	// A cached access token valid for well beyond the refresh leeway.
	access := jwtWithExp(t, time.Now().Add(time.Hour).Unix())
	tokenFile := filepath.Join(t.TempDir(), "auth0_token")
	if err := os.WriteFile(tokenFile, []byte("refreshtok\n"+access+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var refreshCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refreshCalls.Add(1)
		w.Write([]byte(`{"access_token":"shouldnotbeused","expires_in":3600}`))
	}))
	defer srv.Close()

	c := New()
	c.tokenFilePath = tokenFile
	c.authBase = srv.URL

	h, err := c.authHeader(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if h != "Bearer "+access {
		t.Fatalf("got %q, want the cached access token", h)
	}
	if got := refreshCalls.Load(); got != 0 {
		t.Errorf("refresh endpoint hit %d times, want 0 (cached token still valid)", got)
	}
}

func TestForceAuthByUserSkipsEnvKey(t *testing.T) {
	clearAuthEnv(t)
	t.Setenv("FAL_KEY", "envkey")
	t.Setenv("FAL_FORCE_AUTH_BY_USER", "1")

	c := New()
	c.tokenFilePath = filepath.Join(t.TempDir(), "does-not-exist")
	_, err := c.authHeader(context.Background())
	if _, ok := err.(*MissingCredentialsError); !ok {
		t.Fatalf("expected FAL_KEY to be skipped and creds to be missing, got %T %v", err, err)
	}
}

func TestFalHomeDirTokenFile(t *testing.T) {
	clearAuthEnv(t)
	home := t.TempDir()
	t.Setenv("FAL_HOME_DIR", home)
	if err := os.WriteFile(filepath.Join(home, "auth0_token"), []byte("refreshtok\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"access_token":"fromhome","expires_in":3600}`))
	}))
	defer srv.Close()

	c := New()
	c.authBase = srv.URL // no tokenFilePath override → must resolve via FAL_HOME_DIR
	h, err := c.authHeader(context.Background())
	if err != nil || h != "Bearer fromhome" {
		t.Fatalf("got %q, %v", h, err)
	}
}
