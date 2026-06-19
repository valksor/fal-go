package fal

import (
	"context"
	"net/http"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

const cdnTokenLeeway = 60 * time.Second

// cdnToken is a short-lived credential for the fal CDN.
type cdnToken struct {
	token     string
	tokenType string
	baseURL   string
	expiresAt time.Time
}

func (t cdnToken) authHeader() string { return t.tokenType + " " + t.token }

// cdnTokenManager caches a CDN token and refreshes it on expiry. The cache field
// is guarded by a short-lived mutex; the network refresh itself runs outside any
// lock and is coalesced via singleflight, so concurrent uploads neither block on
// the lock for the duration of the HTTP round-trip nor trigger duplicate
// refreshes.
type cdnTokenManager struct {
	client *Client
	mu     sync.Mutex
	tok    cdnToken
	sf     singleflight.Group
}

func newCDNTokenManager(c *Client) *cdnTokenManager {
	return &cdnTokenManager{client: c}
}

func (m *cdnTokenManager) cached() (cdnToken, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tok.token != "" && time.Now().Before(m.tok.expiresAt.Add(-cdnTokenLeeway)) {
		return m.tok, true
	}
	return cdnToken{}, false
}

func (m *cdnTokenManager) get(ctx context.Context) (cdnToken, error) {
	if tok, ok := m.cached(); ok {
		return tok, nil
	}

	v, err, _ := m.sf.Do("token", func() (any, error) {
		// A second caller may have refreshed while we waited for the flight.
		if tok, ok := m.cached(); ok {
			return tok, nil
		}
		// Detach from the caller's deadline and bound the fetch so a pathological
		// retry/backoff cannot block all uploads indefinitely.
		fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 60*time.Second)
		defer cancel()
		return m.fetch(fctx)
	})
	if err != nil {
		return cdnToken{}, err
	}
	return v.(cdnToken), nil
}

func (m *cdnTokenManager) fetch(ctx context.Context) (cdnToken, error) {
	u := m.client.restBase + "/storage/auth/token?storage_type=fal-cdn-v3"
	req, err := m.client.newRequest(ctx, http.MethodPost, u, []byte("{}"), nil)
	if err != nil {
		return cdnToken{}, err
	}
	req.Header.Set("Accept", "application/json")

	var r struct {
		Token     string `json:"token"`
		TokenType string `json:"token_type"`
		BaseURL   string `json:"base_url"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := m.client.doJSON(req, &r); err != nil {
		return cdnToken{}, err
	}

	tok := cdnToken{token: r.Token, tokenType: r.TokenType, baseURL: r.BaseURL}
	if tok.tokenType == "" {
		tok.tokenType = "Bearer"
	}
	if tok.baseURL == "" {
		tok.baseURL = m.client.cdnBase
	}
	if t, err := time.Parse(time.RFC3339, r.ExpiresAt); err == nil {
		tok.expiresAt = t
	} else {
		tok.expiresAt = time.Now().Add(5 * time.Minute)
	}

	m.mu.Lock()
	m.tok = tok
	m.mu.Unlock()
	return tok, nil
}
