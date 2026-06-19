package option

import (
	"errors"
	"testing"
	"time"

	"github.com/valksor/fal-go/errs"
	"github.com/valksor/fal-go/status"
	"github.com/valksor/fal-go/storage"
)

// ---------------------------------------------------------------------------
// ResolveRun
// ---------------------------------------------------------------------------

func TestResolveRun(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		opts  []RunOption
		check func(t *testing.T, o *CallOptions)
	}{
		{
			name: "WithPath",
			opts: []RunOption{WithPath("/run/model")},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.Path != "/run/model" {
					t.Errorf("Path = %q, want /run/model", o.Path)
				}
			},
		},
		{
			name: "WithHint",
			opts: []RunOption{WithHint("fast")},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.Hint != "fast" {
					t.Errorf("Hint = %q, want fast", o.Hint)
				}
			},
		},
		{
			name: "WithHeaders",
			opts: []RunOption{WithHeaders(map[string]string{"X-A": "1"})},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.Headers["X-A"] != "1" {
					t.Errorf("Headers[X-A] = %q, want 1", o.Headers["X-A"])
				}
			},
		},
		{
			name: "WithStartTimeout",
			opts: []RunOption{WithStartTimeout(10 * time.Second)},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.StartTimeout != 10*time.Second {
					t.Errorf("StartTimeout = %v, want 10s", o.StartTimeout)
				}
			},
		},
		{
			name: "WithTimeout",
			opts: []RunOption{WithTimeout(30 * time.Second)},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.Timeout != 30*time.Second {
					t.Errorf("Timeout = %v, want 30s", o.Timeout)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.check(t, ResolveRun(tt.opts...))
		})
	}
}

// ---------------------------------------------------------------------------
// ResolveSubmit
// ---------------------------------------------------------------------------

func TestResolveSubmit(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		opts  []SubmitOption
		check func(t *testing.T, o *CallOptions)
	}{
		{
			name: "WithPath",
			opts: []SubmitOption{WithPath("/submit/model")},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.Path != "/submit/model" {
					t.Errorf("Path = %q, want /submit/model", o.Path)
				}
			},
		},
		{
			name: "WithHint",
			opts: []SubmitOption{WithHint("gpu-large")},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.Hint != "gpu-large" {
					t.Errorf("Hint = %q, want gpu-large", o.Hint)
				}
			},
		},
		{
			name: "WithHeaders",
			opts: []SubmitOption{WithHeaders(map[string]string{"X-B": "2"})},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.Headers["X-B"] != "2" {
					t.Errorf("Headers[X-B] = %q, want 2", o.Headers["X-B"])
				}
			},
		},
		{
			name: "WithStartTimeout",
			opts: []SubmitOption{WithStartTimeout(15 * time.Second)},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.StartTimeout != 15*time.Second {
					t.Errorf("StartTimeout = %v, want 15s", o.StartTimeout)
				}
			},
		},
		{
			name: "WithPriority",
			opts: []SubmitOption{WithPriority(PriorityNormal)},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.Priority != PriorityNormal {
					t.Errorf("Priority = %q, want %q", o.Priority, PriorityNormal)
				}
			},
		},
		{
			name: "WithWebhookURL",
			opts: []SubmitOption{WithWebhookURL("https://example.com/hook")},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.WebhookURL != "https://example.com/hook" {
					t.Errorf("WebhookURL = %q, want https://example.com/hook", o.WebhookURL)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.check(t, ResolveSubmit(tt.opts...))
		})
	}
}

// ---------------------------------------------------------------------------
// ResolveSubscribe
// ---------------------------------------------------------------------------

func TestResolveSubscribe(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		opts  []SubscribeOption
		check func(t *testing.T, o *CallOptions)
	}{
		{
			name: "WithPath",
			opts: []SubscribeOption{WithPath("/sub/model")},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.Path != "/sub/model" {
					t.Errorf("Path = %q, want /sub/model", o.Path)
				}
			},
		},
		{
			name: "WithHint",
			opts: []SubscribeOption{WithHint("premium")},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.Hint != "premium" {
					t.Errorf("Hint = %q, want premium", o.Hint)
				}
			},
		},
		{
			name: "WithHeaders",
			opts: []SubscribeOption{WithHeaders(map[string]string{"X-C": "3"})},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.Headers["X-C"] != "3" {
					t.Errorf("Headers[X-C] = %q, want 3", o.Headers["X-C"])
				}
			},
		},
		{
			name: "WithStartTimeout",
			opts: []SubscribeOption{WithStartTimeout(20 * time.Second)},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.StartTimeout != 20*time.Second {
					t.Errorf("StartTimeout = %v, want 20s", o.StartTimeout)
				}
			},
		},
		{
			name: "WithPriority",
			opts: []SubscribeOption{WithPriority(PriorityLow)},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.Priority != PriorityLow {
					t.Errorf("Priority = %q, want %q", o.Priority, PriorityLow)
				}
			},
		},
		{
			name: "WithLogs",
			opts: []SubscribeOption{WithLogs(true)},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if !o.Logs {
					t.Error("Logs = false, want true")
				}
			},
		},
		{
			name: "WithInterval",
			opts: []SubscribeOption{WithInterval(500 * time.Millisecond)},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.Interval != 500*time.Millisecond {
					t.Errorf("Interval = %v, want 500ms", o.Interval)
				}
			},
		},
		{
			name: "WithClientTimeout",
			opts: []SubscribeOption{WithClientTimeout(2 * time.Minute)},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.ClientTimeout != 2*time.Minute {
					t.Errorf("ClientTimeout = %v, want 2m", o.ClientTimeout)
				}
			},
		},
		{
			name: "OnEnqueue",
			opts: []SubscribeOption{OnEnqueue(func(string) {})},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.OnEnqueue == nil {
					t.Error("OnEnqueue = nil, want non-nil")
				}
			},
		},
		{
			name: "OnQueueUpdate",
			opts: []SubscribeOption{OnQueueUpdate(func(status.Status) {})},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.OnQueueUpdate == nil {
					t.Error("OnQueueUpdate = nil, want non-nil")
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.check(t, ResolveSubscribe(tt.opts...))
		})
	}
}

// ---------------------------------------------------------------------------
// ResolveStream
// ---------------------------------------------------------------------------

func TestResolveStream(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		opts  []StreamOption
		check func(t *testing.T, o *CallOptions)
	}{
		{
			name: "WithPath",
			opts: []StreamOption{WithPath("/stream/model")},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.Path != "/stream/model" {
					t.Errorf("Path = %q, want /stream/model", o.Path)
				}
			},
		},
		{
			name: "WithTimeout",
			opts: []StreamOption{WithTimeout(45 * time.Second)},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.Timeout != 45*time.Second {
					t.Errorf("Timeout = %v, want 45s", o.Timeout)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.check(t, ResolveStream(tt.opts...))
		})
	}
}

// ---------------------------------------------------------------------------
// ResolveRealtime
// ---------------------------------------------------------------------------

func TestResolveRealtime(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		opts  []RealtimeOption
		check func(t *testing.T, o *CallOptions)
	}{
		{
			name: "WithPath",
			opts: []RealtimeOption{WithPath("/rt/model")},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.Path != "/rt/model" {
					t.Errorf("Path = %q, want /rt/model", o.Path)
				}
			},
		},
		{
			name: "WithJWT_false",
			opts: []RealtimeOption{WithJWT(false)},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.UseJWT {
					t.Error("UseJWT = true, want false")
				}
				if !o.UseJWTSet {
					t.Error("UseJWTSet = false, want true")
				}
			},
		},
		{
			name: "WithJWT_true",
			opts: []RealtimeOption{WithJWT(true)},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if !o.UseJWT {
					t.Error("UseJWT = false, want true")
				}
				if !o.UseJWTSet {
					t.Error("UseJWTSet = false, want true")
				}
			},
		},
		{
			name: "WithMaxBuffering",
			opts: []RealtimeOption{WithMaxBuffering(10)},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.MaxBuffering != 10 {
					t.Errorf("MaxBuffering = %d, want 10", o.MaxBuffering)
				}
			},
		},
		{
			name: "WithTokenExpiration",
			opts: []RealtimeOption{WithTokenExpiration(300)},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.TokenExpiration != 300 {
					t.Errorf("TokenExpiration = %d, want 300", o.TokenExpiration)
				}
			},
		},
		{
			name: "WithEncodeMessage",
			opts: []RealtimeOption{WithEncodeMessage(func(v any) ([]byte, error) {
				return []byte("encoded"), nil
			})},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.EncodeMessage == nil {
					t.Fatal("EncodeMessage = nil, want non-nil")
				}
				b, err := o.EncodeMessage("x")
				if err != nil {
					t.Fatalf("EncodeMessage returned error: %v", err)
				}
				if string(b) != "encoded" {
					t.Errorf("EncodeMessage result = %q, want encoded", string(b))
				}
			},
		},
		{
			name: "WithDecodeMessage",
			opts: []RealtimeOption{WithDecodeMessage(func(b []byte) (any, error) {
				return string(b), nil
			})},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.DecodeMessage == nil {
					t.Fatal("DecodeMessage = nil, want non-nil")
				}
				v, err := o.DecodeMessage([]byte("hello"))
				if err != nil {
					t.Fatalf("DecodeMessage returned error: %v", err)
				}
				if v != "hello" {
					t.Errorf("DecodeMessage result = %v, want hello", v)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.check(t, ResolveRealtime(tt.opts...))
		})
	}
}

// ---------------------------------------------------------------------------
// ResolveUpload
// ---------------------------------------------------------------------------

func TestResolveUpload(t *testing.T) {
	t.Parallel()
	lc := &storage.Settings{}
	tests := []struct {
		name  string
		opts  []UploadOption
		check func(t *testing.T, o *CallOptions)
	}{
		{
			name: "WithRepository",
			opts: []UploadOption{WithRepository("fal_v3")},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.Repository != "fal_v3" {
					t.Errorf("Repository = %q, want fal_v3", o.Repository)
				}
			},
		},
		{
			name: "WithFallbackRepository_set",
			opts: []UploadOption{WithFallbackRepository("fal", "fal_v3")},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if !o.FallbackSet {
					t.Error("FallbackSet = false, want true")
				}
				if len(o.FallbackRepository) != 2 {
					t.Errorf("FallbackRepository len = %d, want 2", len(o.FallbackRepository))
				}
			},
		},
		{
			name: "WithFallbackRepository_empty_disables_default",
			opts: []UploadOption{WithFallbackRepository()},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if !o.FallbackSet {
					t.Error("FallbackSet = false, want true")
				}
				if len(o.FallbackRepository) != 0 {
					t.Errorf("FallbackRepository = %v, want empty", o.FallbackRepository)
				}
			},
		},
		{
			name: "WithLifecycle",
			opts: []UploadOption{WithLifecycle(lc)},
			check: func(t *testing.T, o *CallOptions) {
				t.Helper()
				if o.Lifecycle != lc {
					t.Errorf("Lifecycle = %v, want %v", o.Lifecycle, lc)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.check(t, ResolveUpload(tt.opts...))
		})
	}
}

// ---------------------------------------------------------------------------
// OnEnqueue and OnQueueUpdate wiring (callback invocation)
// ---------------------------------------------------------------------------

func TestOnEnqueueCallbackInvoked(t *testing.T) {
	t.Parallel()
	var got string
	o := ResolveSubscribe(OnEnqueue(func(requestID string) { got = requestID }))
	if o.OnEnqueue == nil {
		t.Fatal("OnEnqueue = nil")
	}
	o.OnEnqueue("req-123")
	if got != "req-123" {
		t.Errorf("OnEnqueue callback got %q, want req-123", got)
	}
}

func TestOnQueueUpdateCallbackInvoked(t *testing.T) {
	t.Parallel()
	var called bool
	o := ResolveSubscribe(OnQueueUpdate(func(status.Status) { called = true }))
	if o.OnQueueUpdate == nil {
		t.Fatal("OnQueueUpdate = nil")
	}
	o.OnQueueUpdate(nil)
	if !called {
		t.Error("OnQueueUpdate callback was not called")
	}
}

func TestRequestHeaders(t *testing.T) {
	o := ResolveSubmit(
		WithHint("runner-x"),
		WithHeaders(map[string]string{"X-Custom": "v"}),
		WithStartTimeout(5*time.Second),
		WithPriority(PriorityLow),
	)
	h, err := RequestHeaders(o)
	if err != nil {
		t.Fatal(err)
	}
	if h["X-Fal-Runner-Hint"] != "runner-x" {
		t.Errorf("hint header = %q", h["X-Fal-Runner-Hint"])
	}
	if h["X-Custom"] != "v" {
		t.Errorf("custom header = %q", h["X-Custom"])
	}
	if h["X-Fal-Request-Timeout"] != "5" {
		t.Errorf("timeout header = %q, want 5", h["X-Fal-Request-Timeout"])
	}
	if h["X-Fal-Queue-Priority"] != "low" {
		t.Errorf("priority header = %q", h["X-Fal-Queue-Priority"])
	}
}

func TestRequestHeadersStartTimeoutMustExceedOneSecond(t *testing.T) {
	o := ResolveSubmit(WithStartTimeout(time.Second))
	_, err := RequestHeaders(o)
	if err == nil {
		t.Error("expected error for start timeout <= 1s")
	} else if e := (*errs.Error)(nil); !errors.As(err, &e) {
		t.Errorf("error type = %T, want *errs.Error", err)
	}
}

func TestRequestHeadersInvalidPriority(t *testing.T) {
	o := ResolveSubmit(WithPriority("urgent"))
	if _, err := RequestHeaders(o); err == nil {
		t.Error("expected error for invalid priority")
	}
}

func TestResolveDefaults(t *testing.T) {
	o := ResolveSubscribe()
	if o.Interval != DefaultPollInterval {
		t.Errorf("Interval = %v, want %v", o.Interval, DefaultPollInterval)
	}
	if !o.UseJWT {
		t.Error("UseJWT default = false, want true")
	}
	if o.TokenExpiration != DefaultRealtimeTokenExpiration {
		t.Errorf("TokenExpiration = %d, want %d", o.TokenExpiration, DefaultRealtimeTokenExpiration)
	}
}

func TestFallbackRepositoryEmptyDisablesDefault(t *testing.T) {
	// Calling WithFallbackRepository() with no args must record an explicit empty
	// fallback (FallbackSet true, empty slice), distinct from never calling it.
	o := ResolveUpload(WithFallbackRepository())
	if !o.FallbackSet {
		t.Error("FallbackSet = false, want true after explicit WithFallbackRepository()")
	}
	if len(o.FallbackRepository) != 0 {
		t.Errorf("FallbackRepository = %v, want empty", o.FallbackRepository)
	}

	d := ResolveUpload()
	if d.FallbackSet {
		t.Error("FallbackSet = true without WithFallbackRepository, want false")
	}
}
