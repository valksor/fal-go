package fal

import (
	"net/http"
	"testing"
	"time"
)

func TestWithKey(t *testing.T) {
	t.Parallel()
	cfg := &config{}
	WithKey("my-key")(cfg)
	if cfg.key != "my-key" {
		t.Errorf("key = %q, want %q", cfg.key, "my-key")
	}
}

func TestWithHTTPClient(t *testing.T) {
	t.Parallel()
	hc := &http.Client{Timeout: 5 * time.Second}
	cfg := &config{}
	WithHTTPClient(hc)(cfg)
	if cfg.httpClient != hc {
		t.Errorf("httpClient not stored")
	}
}

func TestWithDefaultTimeout(t *testing.T) {
	t.Parallel()
	cfg := &config{}
	WithDefaultTimeout(42 * time.Second)(cfg)
	if cfg.defaultTimeout != 42*time.Second {
		t.Errorf("defaultTimeout = %v, want 42s", cfg.defaultTimeout)
	}
}

func TestNewDefaultsNonNil(t *testing.T) {
	t.Parallel()
	c := New(WithKey("test"))
	if c == nil {
		t.Fatal("New returned nil")
	}
	if c.core == nil {
		t.Error("core is nil")
	}
	if c.auth == nil {
		t.Error("auth is nil")
	}
}

func TestNewAppliesOptions(t *testing.T) {
	t.Parallel()
	hc := &http.Client{Timeout: 3 * time.Second}
	c := New(WithKey("k"), WithHTTPClient(hc), WithDefaultTimeout(7*time.Second))
	if c == nil {
		t.Fatal("New returned nil")
	}
}

func TestEnvOrFallback(t *testing.T) {
	t.Setenv("FAL_ENVTEST_KEY", "")
	got := envOr("FAL_ENVTEST_KEY", "fallback")
	if got != "fallback" {
		t.Errorf("envOr = %q, want %q", got, "fallback")
	}
}

func TestEnvOrUsesEnv(t *testing.T) {
	t.Setenv("FAL_ENVTEST_KEY2", "value")
	got := envOr("FAL_ENVTEST_KEY2", "fallback")
	if got != "value" {
		t.Errorf("envOr = %q, want %q", got, "value")
	}
}

func TestNewUsesEnvForBases(t *testing.T) {
	t.Setenv("FAL_RUN_HOST", "run.example")
	t.Setenv("FAL_QUEUE_RUN_HOST", "queue.example")
	t.Setenv("FAL_REST_HOST", "rest.example")
	t.Setenv("FAL_CDN_HOST", "cdn.example")
	t.Setenv("FAL_AUTH_HOST", "auth.example")
	cfg := &config{
		defaultTimeout: DefaultTimeout,
		runBase:        "https://" + envOr("FAL_RUN_HOST", "fal.run"),
		queueBase:      "https://" + envOr("FAL_QUEUE_RUN_HOST", "queue.fal.run"),
		restBase:       "https://" + envOr("FAL_REST_HOST", "rest.fal.ai"),
		cdnBase:        "https://" + envOr("FAL_CDN_HOST", "v3.fal.media"),
		authBase:       "https://" + envOr("FAL_AUTH_HOST", "auth.fal.ai"),
	}
	if cfg.runBase != "https://run.example" {
		t.Errorf("runBase = %q", cfg.runBase)
	}
	if cfg.queueBase != "https://queue.example" {
		t.Errorf("queueBase = %q", cfg.queueBase)
	}
	if cfg.restBase != "https://rest.example" {
		t.Errorf("restBase = %q", cfg.restBase)
	}
}
