// Package fal is a Go client for fal.ai, a 1:1 behavioral port of the official
// Python client (fal-client / fal_client).
//
// The primary type is Client. Package-level functions (Run, Submit, Subscribe,
// Stream, Upload, ...) delegate to a lazily-initialized default Client and mirror
// the module-level functions of the Python SDK. Every I/O method takes a
// context.Context as its first argument.
package fal

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// Version is the module version, reported in the User-Agent header.
const Version = "0.1.0"

const userAgent = "fal-go/" + Version

// DefaultTimeout is the per-request HTTP timeout used when none is configured.
const DefaultTimeout = 120 * time.Second

// Client is a fal.ai API client. The zero value is not usable; construct one
// with New. A Client is safe for concurrent use by multiple goroutines.
type Client struct {
	key            string
	httpClient     *http.Client
	defaultTimeout time.Duration

	// Base URLs (scheme+host, no trailing slash). Defaults come from the
	// environment; tests override them.
	runBase   string
	queueBase string
	restBase  string
	cdnBase   string
	authBase  string

	tokenFilePath string

	credOnce sync.Once
	creds    credentials
	credErr  error
	credMu   sync.Mutex // guards refresh of file/bearer credentials

	cdn *cdnTokenManager
}

// ClientOption configures a Client.
type ClientOption func(*Client)

// WithKey sets an explicit fal key, overriding environment resolution.
func WithKey(key string) ClientOption { return func(c *Client) { c.key = key } }

// WithHTTPClient sets the underlying *http.Client.
func WithHTTPClient(h *http.Client) ClientOption { return func(c *Client) { c.httpClient = h } }

// WithDefaultTimeout sets the default per-request HTTP timeout.
func WithDefaultTimeout(d time.Duration) ClientOption {
	return func(c *Client) { c.defaultTimeout = d }
}

// New creates a Client. With no options it resolves credentials and endpoints
// from the environment.
func New(opts ...ClientOption) *Client {
	c := &Client{
		defaultTimeout: DefaultTimeout,
		runBase:        "https://" + envOr("FAL_RUN_HOST", "fal.run"),
		queueBase:      "https://" + envOr("FAL_QUEUE_RUN_HOST", "queue.fal.run"),
		restBase:       "https://" + envOr("FAL_REST_HOST", "rest.fal.ai"),
		cdnBase:        "https://" + envOr("FAL_CDN_HOST", "v3.fal.media"),
		authBase:       "https://" + envOr("FAL_AUTH_HOST", "auth.fal.ai"),
	}
	for _, o := range opts {
		o(c)
	}
	if c.httpClient == nil {
		c.httpClient = &http.Client{Timeout: c.defaultTimeout}
	}
	c.cdn = newCDNTokenManager(c)
	return c
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// realtimeBase returns the WebSocket base derived from the run host.
func (c *Client) realtimeBase() string {
	if rest, ok := strings.CutPrefix(c.runBase, "https://"); ok {
		return "wss://" + rest
	}
	if rest, ok := strings.CutPrefix(c.runBase, "http://"); ok {
		return "ws://" + rest
	}
	return c.runBase
}

// newRequest builds a request with the auth and User-Agent headers applied.
// Bodies passed as []byte are rewindable so the retry loop can resend them.
func (c *Client) newRequest(ctx context.Context, method, url string, body []byte, headers map[string]string) (*http.Request, error) {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rdr)
	if err != nil {
		return nil, err
	}
	auth, err := c.authHeader(ctx)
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
	req.Header.Set("Authorization", auth)
	req.Header.Set("User-Agent", userAgent)
	return req, nil
}

// doJSON executes req with retries and unmarshals a 2xx JSON body into out
// (which may be nil to discard the body).
func (c *Client) doJSON(req *http.Request, out any) error {
	resp, err := c.do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return &Error{Message: "fal: reading response: " + err.Error()}
	}
	if len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return &Error{Message: "fal: decoding response: " + err.Error()}
	}
	return nil
}

// httpError reads a non-2xx response and builds a redacted *HTTPError.
func (c *Client) httpError(resp *http.Response) error {
	data, _ := io.ReadAll(resp.Body)
	return c.httpErrorData(resp, data)
}

// httpErrorData builds a redacted *HTTPError from an already-read response body,
// so the retry loop can both sniff the body (ingress detection) and report it
// without reading twice.
func (c *Client) httpErrorData(resp *http.Response, data []byte) error {
	msg := string(data)
	errType := resp.Header.Get("X-Fal-Error-Type")
	var body struct {
		Detail    json.RawMessage `json:"detail"`
		ErrorType string          `json:"error_type"`
	}
	if json.Unmarshal(data, &body) == nil {
		if body.ErrorType != "" {
			errType = body.ErrorType
		}
		if len(body.Detail) > 0 {
			var s string
			if json.Unmarshal(body.Detail, &s) == nil {
				msg = s
			} else {
				msg = string(body.Detail)
			}
		}
	}
	return &HTTPError{
		Message:    msg,
		StatusCode: resp.StatusCode,
		Headers:    redactHeaders(resp.Header),
		ErrorType:  errType,
	}
}
