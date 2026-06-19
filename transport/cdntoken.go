package transport

import (
	"context"
	"net/http"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

const cdnTokenLeeway = 60 * time.Second

// Token is a short-lived credential for the fal CDN. BaseURL is exported because
// upload targets it; the token material itself stays unexported and is only
// emitted through AuthHeader.
type Token struct {
	token     string
	tokenType string
	BaseURL   string
	expiresAt time.Time
}

// AuthHeader returns the Authorization header value for a CDN request.
func (t Token) AuthHeader() string { return t.tokenType + " " + t.token }

// cdnTokenManager caches a CDN token and refreshes it on expiry. The cache field
// is guarded by a short-lived mutex; the network refresh itself runs outside any
// lock and is coalesced via singleflight, so concurrent uploads neither block on
// the lock for the duration of the HTTP round-trip nor trigger duplicate
// refreshes.
type cdnTokenManager struct {
	core *Core
	mu   sync.Mutex
	tok  Token
	sf   singleflight.Group
}

func newCDNTokenManager(c *Core) *cdnTokenManager {
	return &cdnTokenManager{core: c}
}

// CDNToken returns a valid CDN token, fetching or refreshing one if needed.
func (c *Core) CDNToken(ctx context.Context) (Token, error) {
	return c.cdn.get(ctx)
}

func (m *cdnTokenManager) cached() (Token, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tok.token != "" && time.Now().Before(m.tok.expiresAt.Add(-cdnTokenLeeway)) {
		return m.tok, true
	}

	return Token{}, false
}

func (m *cdnTokenManager) get(ctx context.Context) (Token, error) {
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
		return Token{}, err
	}

	return v.(Token), nil //nolint:forcetypeassert // singleflight value is always a Token set by fetch
}

func (m *cdnTokenManager) fetch(ctx context.Context) (Token, error) {
	u := m.core.RestBase + "/storage/auth/token?storage_type=fal-cdn-v3"
	req, err := m.core.NewRequest(ctx, http.MethodPost, u, []byte("{}"), nil)
	if err != nil {
		return Token{}, err
	}
	req.Header.Set("Accept", "application/json")

	var r struct {
		Token     string `json:"token"`
		TokenType string `json:"token_type"`
		BaseURL   string `json:"base_url"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := m.core.DoJSON(req, &r); err != nil {
		return Token{}, err
	}

	tok := Token{token: r.Token, tokenType: r.TokenType, BaseURL: r.BaseURL}
	if tok.tokenType == "" {
		tok.tokenType = "Bearer"
	}
	if tok.BaseURL == "" {
		tok.BaseURL = m.core.CDNBase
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
