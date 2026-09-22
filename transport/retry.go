package transport

import (
	"context"
	"errors"
	"io"
	"math/rand"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/valksor/fal-go/errs"
)

// maxAttempts and baseDelay are var (not const) only so SetRetryParamsForTest in
// export_test.go can shrink them for fast, deterministic retry tests. Nothing in
// non-test code mutates them; do not add a production setter.
var (
	maxAttempts = 10
	baseDelay   = 100 * time.Millisecond
)

const (
	// maxRetryWait caps a single backoff before jitter. It mirrors the Python
	// fal-client *sync* client's cap (the async client uses 10s, but this Go
	// client exposes a single context-driven, sync-shaped API and has no async
	// twin, so the sync value is the correct mirror). sleepBackoff then scales
	// by jitter in [0.5, 1.5), so the effective per-attempt ceiling is ~45s.
	maxRetryWait = 30 * time.Second
)

// retryCodes are always retried (transient client/queue statuses), mirroring the
// Python RETRY_CODES.
var retryCodes = map[int]bool{
	http.StatusRequestTimeout:  true, // 408
	http.StatusConflict:        true, // 409
	http.StatusTooManyRequests: true, // 429
}

// ingressErrorCodes are retried only when the response looks like an ingress
// (proxy) error rather than one originating from the fal server, mirroring the
// Python INGRESS_ERROR_CODES + _is_ingress_error heuristic.
var ingressErrorCodes = map[int]bool{
	http.StatusBadGateway:         true, // 502
	http.StatusServiceUnavailable: true, // 503
	http.StatusGatewayTimeout:     true, // 504
}

// Do executes req on the default HTTP client. See DoWith.
func (c *Core) Do(req *http.Request) (*http.Response, error) {
	return c.DoWith(c.HTTPClient, req)
}

// DoWith executes req on hc with exponential backoff + jitter. On a 2xx it returns
// the response with the body still open (the caller must close it). On a terminal
// non-2xx it returns a *errs.HTTPError. The request body, if any, is rewound
// between attempts via GetBody.
func (c *Core) DoWith(hc *http.Client, req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	var lastErr error

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				return nil, &errs.Error{Message: "fal: rewinding request body: " + err.Error()}
			}
			req.Body = body
		}

		resp, err := hc.Do(req)
		if err != nil {
			// Never retry a context cancellation/deadline.
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = err
			if attempt < maxAttempts && shouldRetryErr(req, err) {
				if waitErr := sleepBackoff(ctx, attempt); waitErr != nil {
					return nil, waitErr
				}

				continue
			}

			return nil, &errs.Error{Message: "fal: request failed: " + err.Error()}
		}

		if resp.StatusCode/100 == 2 {
			return resp, nil
		}

		// Read the non-2xx body once: it is needed both for the ingress retry
		// heuristic and to build the eventual *errs.HTTPError.
		data, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()

		if attempt < maxAttempts && shouldRetry(req, resp, data) {
			if waitErr := sleepBackoff(ctx, attempt); waitErr != nil {
				return nil, waitErr
			}

			continue
		}

		return nil, errs.NewHTTPError(resp.StatusCode, data, resp.Header)
	}
	if lastErr != nil {
		return nil, &errs.Error{Message: "fal: request failed after retries: " + lastErr.Error()}
	}

	return nil, &errs.Error{Message: "fal: request failed after retries"}
}

// shouldRetry decides whether a non-2xx response is retryable, mirroring the
// Python _should_retry_response:
//   - 408/409/429 are always retried;
//   - 502/503/504 are retried only when they look like an ingress error (no
//     x-fal-request-id response header and "nginx" in the body), so a genuine
//     server-originated 5xx is surfaced immediately;
//   - a 504 carrying the X-Fal-Request-Timeout-Type response header is the user's
//     configured start_timeout expiring and is never retried.
func shouldRetry(req *http.Request, resp *http.Response, body []byte) bool { //nolint:unparam // req kept for signature symmetry with shouldRetryErr (mirrors the Python client)
	if resp.StatusCode == http.StatusGatewayTimeout && resp.Header.Get("X-Fal-Request-Timeout-Type") != "" {
		return false
	}
	if isIngressError(resp, body) {
		return true
	}

	return retryCodes[resp.StatusCode]
}

// isIngressError reports whether a 502/503/504 originated at the ingress proxy
// rather than the fal server, mirroring the Python _is_ingress_error.
func isIngressError(resp *http.Response, body []byte) bool {
	if !ingressErrorCodes[resp.StatusCode] {
		return false
	}
	if resp.Header.Get("X-Fal-Request-Id") != "" {
		// Clearly returned from our server.
		return false
	}

	return strings.Contains(string(body), "nginx")
}

// shouldRetryErr decides whether a transport-level error is retryable, mirroring
// the Python _should_retry: transport errors retry, and timeouts retry unless the
// caller set their own X-Fal-Request-Timeout (start_timeout) on the request.
func shouldRetryErr(req *http.Request, err error) bool {
	if isTimeoutErr(err) && req.Header.Get("X-Fal-Request-Timeout") != "" {
		return false
	}

	return true
}

func isTimeoutErr(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var nerr net.Error

	return errors.As(err, &nerr) && nerr.Timeout()
}

// sleepBackoff waits base*2^(attempt-1) (capped) scaled by jitter in [0.5,1.5),
// returning early if the context is cancelled.
func sleepBackoff(ctx context.Context, attempt int) error {
	delay := baseDelay << (attempt - 1)
	if delay > maxRetryWait || delay <= 0 {
		delay = maxRetryWait
	}
	jittered := time.Duration(float64(delay) * (0.5 + rand.Float64())) //nolint:gosec // G404: backoff jitter does not require a cryptographic RNG
	t := time.NewTimer(jittered)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// DrainAndClose consumes and closes a response body so the connection can be
// reused.
func DrainAndClose(resp *http.Response) {
	if resp == nil || resp.Body == nil {
		return
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
}

// IsCanceled reports whether err is a context cancellation/deadline.
func IsCanceled(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
