package transport

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestWithTimeout(t *testing.T) {
	t.Parallel()
	t.Run("zero_returns_noop_cancel", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		ctx2, cancel := WithTimeout(ctx, 0)
		cancel() // must not panic
		if ctx2 != ctx {
			t.Error("expected same context when d<=0")
		}
	})

	t.Run("negative_returns_noop_cancel", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		ctx2, cancel := WithTimeout(ctx, -time.Second)
		cancel()
		if ctx2 != ctx {
			t.Error("expected same context when d<0")
		}
	})

	t.Run("positive_sets_deadline", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		ctx2, cancel := WithTimeout(ctx, 5*time.Second)
		defer cancel()
		dl, ok := ctx2.Deadline()
		if !ok {
			t.Fatal("expected deadline to be set")
		}
		if time.Until(dl) > 5*time.Second || time.Until(dl) <= 0 {
			t.Errorf("deadline out of range: %v", dl)
		}
	})
}

func TestSleepCtx(t *testing.T) {
	t.Parallel()
	t.Run("zero_returns_nil_immediately", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		err := SleepCtx(ctx, 0)
		if err != nil {
			t.Errorf("expected nil, got %v", err)
		}
	})

	t.Run("negative_returns_nil_immediately", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		err := SleepCtx(ctx, -time.Second)
		if err != nil {
			t.Errorf("expected nil, got %v", err)
		}
	})

	t.Run("zero_cancelled_ctx_returns_err", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := SleepCtx(ctx, 0)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("expected context.Canceled, got %v", err)
		}
	})

	t.Run("positive_completes", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		err := SleepCtx(ctx, 5*time.Millisecond)
		if err != nil {
			t.Errorf("expected nil, got %v", err)
		}
	})

	t.Run("cancel_mid_sleep", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			time.Sleep(2 * time.Millisecond)
			cancel()
		}()
		err := SleepCtx(ctx, 10*time.Second)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("expected context.Canceled, got %v", err)
		}
	})
}
