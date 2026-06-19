// Package auth resolves fal credentials and produces the Authorization header.
// It is consumed by the transport layer through the Manager type. Credential
// material (keys, tokens, refresh tokens) is held in unexported fields and is
// never exposed: the only surface is NewManager and the AuthHeader method.
package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/valksor/fal-go/errs"
)

// auth0ClientID is the public client id used for refresh-token exchange, matching
// the Python client.
const auth0ClientID = "TwXR51Vz8JbY8GUUMy6EyuVR0fTO7N4N"

// refreshLeeway refreshes a bearer token this long before its stated expiry. It
// matches the Python client's 300s _is_access_token_expired leeway.
const refreshLeeway = 5 * time.Minute

// credentials is a resolved authorization. For env/key sources the token is
// static; for the login-token file it is a bearer token refreshed on expiry.
type credentials struct {
	scheme       string // "Key" or "Bearer"
	token        string
	fromFile     bool
	refreshToken string
	expiresAt    time.Time // zero == unknown/expired
}

// Manager resolves credentials once and serves the Authorization header,
// refreshing a file-based bearer token on expiry. It is safe for concurrent use.
type Manager struct {
	key           string
	httpClient    *http.Client
	authBase      string
	tokenFilePath string
	userAgent     string

	credOnce sync.Once
	creds    credentials
	credErr  error
	credMu   sync.Mutex // guards refresh of file/bearer credentials
}

// NewManager builds a Manager. key is an explicit fal key (overriding environment
// resolution) or ""; authBase is the Auth0 token host; tokenFilePath overrides the
// default login-token path (mainly for tests) or ""; userAgent is sent on the
// refresh request; httpClient performs the (un-retried) refresh call.
func NewManager(key, authBase, tokenFilePath, userAgent string, httpClient *http.Client) *Manager {
	return &Manager{
		key:           key,
		httpClient:    httpClient,
		authBase:      authBase,
		tokenFilePath: tokenFilePath,
		userAgent:     userAgent,
	}
}

// AuthHeader returns the Authorization header value, refreshing a file-based
// bearer token if it is missing or near expiry.
func (m *Manager) AuthHeader(ctx context.Context) (string, error) {
	m.credOnce.Do(func() { m.creds, m.credErr = m.resolveCredentials() })
	if m.credErr != nil {
		return "", m.credErr
	}
	if !m.creds.fromFile {
		return m.creds.scheme + " " + m.creds.token, nil
	}

	m.credMu.Lock()
	defer m.credMu.Unlock()
	if m.creds.token == "" || time.Now().After(m.creds.expiresAt.Add(-refreshLeeway)) {
		if err := m.refreshBearer(ctx); err != nil {
			return "", err
		}
	}

	return "Bearer " + m.creds.token, nil
}

// resolveCredentials picks a credential source by precedence, mirroring the
// Python fetch_auth_credentials: explicit key, then (unless FAL_FORCE_AUTH_BY_USER
// is set) FAL_KEY and FAL_KEY_ID+FAL_KEY_SECRET, then the login-token file.
func (m *Manager) resolveCredentials() (credentials, error) {
	// An explicit key bypasses environment resolution entirely, matching the
	// Python client (SyncClient(key=...) never calls fetch_auth_credentials).
	if m.key != "" {
		return credentials{scheme: "Key", token: m.key}, nil
	}

	if os.Getenv("FAL_FORCE_AUTH_BY_USER") != "1" {
		if k := os.Getenv("FAL_KEY"); k != "" {
			return credentials{scheme: "Key", token: k}, nil
		}
		// Key id + secret are used only when BOTH are present; otherwise fall
		// through to the login-token file (matching the Python `and` guard).
		if id := os.Getenv("FAL_KEY_ID"); id != "" {
			if secret := os.Getenv("FAL_KEY_SECRET"); secret != "" {
				return credentials{scheme: "Key", token: id + ":" + secret}, nil
			}
		}
	}

	refresh, access, err := readTokenFile(m.tokenFile())
	if err == nil && refresh != "" {
		creds := credentials{scheme: "Bearer", token: access, fromFile: true, refreshToken: refresh}
		// Reuse a still-valid cached access token without a refresh, mirroring
		// the Python client's JWT-exp check. An unparseable/expired token leaves
		// expiresAt zero, which forces a refresh on first use.
		if access != "" {
			if exp, ok := decodeJWTExp(access); ok {
				creds.expiresAt = exp
			}
		}

		return creds, nil
	}

	return credentials{}, &errs.MissingCredentialsError{}
}

// tokenFile returns the configured token-file path or, honoring FAL_HOME_DIR, the
// default {home}/auth0_token.
func (m *Manager) tokenFile() string {
	if m.tokenFilePath != "" {
		return m.tokenFilePath
	}

	return filepath.Join(falHomeDir(), "auth0_token")
}

// falHomeDir returns FAL_HOME_DIR if set, else ~/.fal. It mirrors the Python
// client's _get_fal_home_dir.
func falHomeDir() string {
	if h := os.Getenv("FAL_HOME_DIR"); h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".fal"
	}

	return filepath.Join(home, ".fal")
}

// readTokenFile reads the refresh token (first non-empty line) and optional access
// token (second non-empty line) from the login-token file.
func readTokenFile(path string) (refresh, access string, err error) { //nolint:nonamedreturns // named returns document the (refresh, access) result pair
	data, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	var lines []string
	for l := range strings.SplitSeq(string(data), "\n") {
		if s := strings.TrimSpace(l); s != "" {
			lines = append(lines, s)
		}
	}
	if len(lines) == 0 {
		return "", "", nil
	}
	refresh = lines[0]
	if len(lines) > 1 {
		access = lines[1]
	}

	return refresh, access, nil
}

// decodeJWTExp returns the exp claim of a JWT as a time, mirroring the Python
// client's _decode_jwt_exp. The bool is false when the token is unreadable. It
// reads the exp claim only; it does not verify the token signature.
func decodeJWTExp(token string) (time.Time, bool) {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return time.Time{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Time{}, false
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Exp == 0 {
		return time.Time{}, false
	}

	return time.Unix(claims.Exp, 0), true
}

// refreshBearer exchanges the refresh token for a new access token. It must be
// called with credMu held. It uses a context detached from the caller's deadline
// so a short per-request timeout cannot abort the refresh, and the un-retried
// httpClient directly. The request body is form-encoded to match the Python
// client / Auth0 token endpoint.
func (m *Manager) refreshBearer(ctx context.Context) error {
	reqCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()

	form := url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {auth0ClientID},
		"refresh_token": {m.creds.refreshToken},
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, m.authBase+"/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", m.userAgent)

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return &errs.Error{Message: "fal: refreshing token: " + err.Error()}
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return &errs.Error{Message: "fal: reading token response: " + err.Error()}
	}
	if resp.StatusCode/100 != 2 {
		return errs.NewHTTPError(resp.StatusCode, data, resp.Header)
	}
	var tok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
	}
	if err := json.Unmarshal(data, &tok); err != nil {
		return &errs.Error{Message: "fal: decoding token response: " + err.Error()}
	}
	if tok.AccessToken == "" {
		return &errs.Error{Message: "fal: token refresh returned no access_token"}
	}
	m.creds.token = tok.AccessToken
	// Persist a rotated refresh token if Auth0 returned one (mirrors Python's
	// token_data.get("refresh_token", refresh_token)).
	if tok.RefreshToken != "" {
		m.creds.refreshToken = tok.RefreshToken
	}
	// Prefer the new access token's own JWT exp (as the Python client does on the
	// next check), falling back to expires_in, then a conservative hour.
	if exp, ok := decodeJWTExp(tok.AccessToken); ok {
		m.creds.expiresAt = exp
	} else if tok.ExpiresIn > 0 {
		m.creds.expiresAt = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	} else {
		m.creds.expiresAt = time.Now().Add(time.Hour)
	}
	m.writeTokenFile()

	return nil
}

// writeTokenFile persists the refresh+access tokens with owner-only permissions.
// Failures are non-fatal (the in-memory token is already updated).
func (m *Manager) writeTokenFile() {
	path := m.tokenFile()
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	content := m.creds.refreshToken + "\n" + m.creds.token + "\n"
	_ = os.WriteFile(path, []byte(content), 0o600)
}
