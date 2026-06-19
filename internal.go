package fal

import (
	"context"
	"strconv"
	"time"
)

// runURL builds the direct-execution URL for an app and optional sub-path.
func (c *Client) runURL(app AppID, path string) string {
	return c.runBase + "/" + joinPath(app.pathSegments(), path)
}

// queueURL builds the queue endpoint URL for an app and optional sub-path.
func (c *Client) queueURL(app AppID, path string) string {
	return c.queueBase + "/" + joinPath(app.pathSegments(), path)
}

// requestHeaders assembles the optional per-request headers shared by run,
// submit and subscribe.
func requestHeaders(o *callOptions) (map[string]string, error) {
	h := map[string]string{}
	for k, v := range o.headers {
		h[k] = v
	}
	if o.hint != "" {
		h["X-Fal-Runner-Hint"] = o.hint
	}
	if o.startTimeout > 0 {
		// Mirror the Python add_timeout_header guard (MIN_REQUEST_TIMEOUT_SECONDS).
		if o.startTimeout <= time.Second {
			return nil, &Error{Message: "fal: start timeout must be greater than 1 second"}
		}
		h["X-Fal-Request-Timeout"] = strconv.FormatFloat(o.startTimeout.Seconds(), 'f', -1, 64)
	}
	if o.priority != "" {
		// Mirror the Python add_priority_header validation.
		if o.priority != "normal" && o.priority != "low" {
			return nil, &Error{Message: `fal: priority must be "normal" or "low"`}
		}
		h["X-Fal-Queue-Priority"] = o.priority
	}
	return h, nil
}

// withTimeout derives a context bounded by d; if d <= 0 the parent is returned
// with a no-op cancel.
func withTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, d)
}

// sleepCtx sleeps for d unless the context is cancelled first.
func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			return nil
		}
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
