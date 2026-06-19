package option

import (
	"errors"
	"testing"
	"time"

	"github.com/valksor/fal-go/errs"
)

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
