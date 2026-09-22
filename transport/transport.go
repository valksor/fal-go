// Package transport is the SDK's HTTP engine: request building (with auth and
// User-Agent), the retry loop, JSON decoding, and the CDN token cache. The
// feature packages (run, queue, stream, upload, realtime) are built on a *Core,
// which the top-level fal package constructs and shares among them.
package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/valksor/fal-go/errs"
)

// AuthProvider supplies the Authorization header value for a request. It is
// implemented by *auth.Manager and injected into Core, so transport never imports
// the auth package.
type AuthProvider interface {
	AuthHeader(ctx context.Context) (string, error)
}

// Config carries the values Core needs at construction.
type Config struct {
	HTTPClient *http.Client
	// RunClient executes Run without a client-level timeout so long generations
	// are unbounded (mirrors the Python run(timeout=None) default). When nil it
	// falls back to HTTPClient.
	RunClient      *http.Client
	DefaultTimeout time.Duration

	// Base URLs (scheme+host, no trailing slash).
	RunBase   string
	QueueBase string
	RestBase  string
	CDNBase   string

	UserAgent string
	Auth      AuthProvider
}

// Core is the shared HTTP engine. Its fields are exported so the facade can build
// it and tests can override base URLs; they must be set once before first use and
// not mutated afterward. With that contract, Core is safe for concurrent use by
// multiple goroutines (the only post-construction writers are tests, before any
// request is issued).
type Core struct {
	HTTPClient     *http.Client
	RunClient      *http.Client
	DefaultTimeout time.Duration

	RunBase   string
	QueueBase string
	RestBase  string
	CDNBase   string

	UserAgent string
	Auth      AuthProvider

	cdn *cdnTokenManager
}

// NewCore builds a Core and wires its CDN token manager.
func NewCore(cfg Config) *Core {
	runClient := cfg.RunClient
	if runClient == nil {
		runClient = cfg.HTTPClient
	}
	c := &Core{
		HTTPClient:     cfg.HTTPClient,
		RunClient:      runClient,
		DefaultTimeout: cfg.DefaultTimeout,
		RunBase:        cfg.RunBase,
		QueueBase:      cfg.QueueBase,
		RestBase:       cfg.RestBase,
		CDNBase:        cfg.CDNBase,
		UserAgent:      cfg.UserAgent,
		Auth:           cfg.Auth,
	}
	c.cdn = newCDNTokenManager(c)

	return c
}

// NewRequest builds a request with the auth and User-Agent headers applied.
// Bodies passed as []byte are rewindable so the retry loop can resend them.
func (c *Core) NewRequest(ctx context.Context, method, url string, body []byte, headers map[string]string) (*http.Request, error) {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rdr)
	if err != nil {
		return nil, err
	}
	authHdr, err := c.Auth.AuthHeader(ctx)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// Caller headers are applied first so they can override Content-Type, but
	// never the SDK-managed credential or User-Agent, which are set afterward.
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Authorization", authHdr)
	req.Header.Set("User-Agent", c.UserAgent)

	return req, nil
}

// DoJSON executes req on the default HTTP client. See DoJSONWith.
func (c *Core) DoJSON(req *http.Request, out any) error {
	return c.DoJSONWith(c.HTTPClient, req, out)
}

// DoJSONWith executes req on hc with retries and unmarshals a 2xx JSON body into
// out (which may be nil to discard the body).
func (c *Core) DoJSONWith(hc *http.Client, req *http.Request, out any) error {
	resp, err := c.DoWith(hc, req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)

		return nil
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return &errs.Error{Message: "fal: reading response: " + err.Error()}
	}
	if len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return &errs.Error{Message: "fal: decoding response: " + err.Error()}
	}

	return nil
}
