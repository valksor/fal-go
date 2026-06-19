// Package fal is a Go client for fal.ai, a 1:1 behavioral port of the official
// Python client (fal-client / fal_client).
//
// The primary type is Client. Package-level functions (Run, Submit, Subscribe,
// Stream, Upload, ...) delegate to a lazily-initialized default Client and mirror
// the module-level functions of the Python SDK. Every I/O method takes a
// context.Context as its first argument.
//
// Client is a thin facade: it holds a shared *transport.Core (HTTP engine, retry,
// CDN tokens) and an *auth.Manager (credentials), and the feature areas live in
// sub-packages (run, queue, stream, upload, realtime). The public surface here is
// flat, matching the Python client.
package fal

import (
	"net/http"
	"os"
	"time"

	"github.com/valksor/fal-go/auth"
	"github.com/valksor/fal-go/transport"
)

// Version is the module version, reported in the User-Agent header.
const Version = "0.1.0"

const userAgent = "fal-go/" + Version

// DefaultTimeout is the per-request HTTP timeout used when none is configured.
const DefaultTimeout = 120 * time.Second

// config accumulates the values set by ClientOption before New builds the
// transport core and auth manager from them.
type config struct {
	key            string
	httpClient     *http.Client
	defaultTimeout time.Duration

	// Base URLs (scheme+host, no trailing slash). Defaults come from the
	// environment.
	runBase   string
	queueBase string
	restBase  string
	cdnBase   string
	authBase  string
}

// Client is a fal.ai API client. The zero value is not usable; construct one
// with New. A Client is safe for concurrent use by multiple goroutines.
type Client struct {
	core *transport.Core
	auth *auth.Manager
}

// ClientOption configures a Client.
type ClientOption func(*config)

// WithKey sets an explicit fal key, overriding environment resolution.
func WithKey(key string) ClientOption { return func(c *config) { c.key = key } }

// WithHTTPClient sets the underlying *http.Client.
func WithHTTPClient(h *http.Client) ClientOption { return func(c *config) { c.httpClient = h } }

// WithDefaultTimeout sets the default per-request HTTP timeout.
func WithDefaultTimeout(d time.Duration) ClientOption {
	return func(c *config) { c.defaultTimeout = d }
}

// New creates a Client. With no options it resolves credentials and endpoints
// from the environment.
func New(opts ...ClientOption) *Client {
	cfg := &config{
		defaultTimeout: DefaultTimeout,
		runBase:        "https://" + envOr("FAL_RUN_HOST", "fal.run"),
		queueBase:      "https://" + envOr("FAL_QUEUE_RUN_HOST", "queue.fal.run"),
		restBase:       "https://" + envOr("FAL_REST_HOST", "rest.fal.ai"),
		cdnBase:        "https://" + envOr("FAL_CDN_HOST", "v3.fal.media"),
		authBase:       "https://" + envOr("FAL_AUTH_HOST", "auth.fal.ai"),
	}
	for _, o := range opts {
		o(cfg)
	}
	if cfg.httpClient == nil {
		cfg.httpClient = &http.Client{Timeout: cfg.defaultTimeout}
	}
	authMgr := auth.NewManager(cfg.key, cfg.authBase, "", userAgent, cfg.httpClient)
	core := transport.NewCore(transport.Config{
		HTTPClient:     cfg.httpClient,
		DefaultTimeout: cfg.defaultTimeout,
		RunBase:        cfg.runBase,
		QueueBase:      cfg.queueBase,
		RestBase:       cfg.restBase,
		CDNBase:        cfg.cdnBase,
		UserAgent:      userAgent,
		Auth:           authMgr,
	})

	return &Client{core: core, auth: authMgr}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}

	return fallback
}
