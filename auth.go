package fal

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
	"time"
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

// authHeader returns the Authorization header value, refreshing a file-based
// bearer token if it is missing or near expiry.
func (c *Client) authHeader(ctx context.Context) (string, error) {
	c.credOnce.Do(func() { c.creds, c.credErr = c.resolveCredentials() })
	if c.credErr != nil {
		return "", c.credErr
	}
	if !c.creds.fromFile {
		return c.creds.scheme + " " + c.creds.token, nil
	}

	c.credMu.Lock()
	defer c.credMu.Unlock()
	if c.creds.token == "" || time.Now().After(c.creds.expiresAt.Add(-refreshLeeway)) {
		if err := c.refreshBearer(ctx); err != nil {
			return "", err
		}
	}
	return "Bearer " + c.creds.token, nil
}

// resolveCredentials picks a credential source by precedence, mirroring the
// Python fetch_auth_credentials: explicit key, then (unless FAL_FORCE_AUTH_BY_USER
// is set) FAL_KEY and FAL_KEY_ID+FAL_KEY_SECRET, then the login-token file.
func (c *Client) resolveCredentials() (credentials, error) {
	// An explicit WithKey bypasses environment resolution entirely, matching the
	// Python client (SyncClient(key=...) never calls fetch_auth_credentials).
	if c.key != "" {
		return credentials{scheme: "Key", token: c.key}, nil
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

	refresh, access, err := readTokenFile(c.tokenFile())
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
	return credentials{}, &MissingCredentialsError{}
}

// tokenFile returns the configured token-file path or, honoring FAL_HOME_DIR, the
// default {home}/auth0_token.
func (c *Client) tokenFile() string {
	if c.tokenFilePath != "" {
		return c.tokenFilePath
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
func readTokenFile(path string) (refresh, access string, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	var lines []string
	for _, l := range strings.Split(string(data), "\n") {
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
// client's _decode_jwt_exp. The bool is false when the token is unreadable.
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
// so a short per-request timeout cannot abort the refresh. The request body is
// form-encoded to match the Python client / Auth0 token endpoint.
func (c *Client) refreshBearer(ctx context.Context) error {
	reqCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()

	form := url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {auth0ClientID},
		"refresh_token": {c.creds.refreshToken},
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, c.authBase+"/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return &Error{Message: "fal: refreshing token: " + err.Error()}
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return c.httpError(resp)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return &Error{Message: "fal: reading token response: " + err.Error()}
	}
	var tok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
	}
	if err := json.Unmarshal(data, &tok); err != nil {
		return &Error{Message: "fal: decoding token response: " + err.Error()}
	}
	if tok.AccessToken == "" {
		return &Error{Message: "fal: token refresh returned no access_token"}
	}
	c.creds.token = tok.AccessToken
	// Persist a rotated refresh token if Auth0 returned one (mirrors Python's
	// token_data.get("refresh_token", refresh_token)).
	if tok.RefreshToken != "" {
		c.creds.refreshToken = tok.RefreshToken
	}
	// Prefer the new access token's own JWT exp (as the Python client does on the
	// next check), falling back to expires_in, then a conservative hour.
	if exp, ok := decodeJWTExp(tok.AccessToken); ok {
		c.creds.expiresAt = exp
	} else if tok.ExpiresIn > 0 {
		c.creds.expiresAt = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	} else {
		c.creds.expiresAt = time.Now().Add(time.Hour)
	}
	c.writeTokenFile()
	return nil
}

// writeTokenFile persists the refresh+access tokens with owner-only permissions.
// Failures are non-fatal (the in-memory token is already updated).
func (c *Client) writeTokenFile() {
	path := c.tokenFile()
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	content := c.creds.refreshToken + "\n" + c.creds.token + "\n"
	_ = os.WriteFile(path, []byte(content), 0o600)
}
