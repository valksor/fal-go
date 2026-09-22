package queue

import (
	"context"
	"testing"
	"time"

	"github.com/valksor/fal-go/option"
)

// Get honors a caller-supplied poll interval: with one IN_PROGRESS poll before
// COMPLETED, the elapsed time must include at least one wait of that interval.
func TestGetHonorsCustomInterval(t *testing.T) {
	t.Parallel()
	srv := queueServer(t, []string{"IN_PROGRESS", "COMPLETED"}, 0)
	defer srv.Close()
	core := testCore(srv)

	h, err := Submit(context.Background(), core, "fal-ai/fast-sdxl", map[string]any{}, option.ResolveSubmit())
	if err != nil {
		t.Fatal(err)
	}
	const interval = 60 * time.Millisecond
	start := time.Now()
	out, err := h.Get(context.Background(), interval)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < interval {
		t.Errorf("Get returned after %v, expected at least one %v poll interval", elapsed, interval)
	}
	if m, ok := out.(map[string]any); !ok || m["image"] != "ok" {
		t.Errorf("result = %v, want {image:ok}", out)
	}
}
