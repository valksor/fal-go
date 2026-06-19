package fal

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// roundTripFunc is a function adapter for http.RoundTripper.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// errUnexpectedCall is returned by stubs that should never be invoked.
var errUnexpectedCall = errors.New("unexpected network call")

// jsonResp builds a minimal *http.Response with status 200 and a JSON body.
func jsonResp(body string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

// newTestClient returns a *Client backed by the given RoundTripper.
// The client never hits the real network.
func newTestClient(t *testing.T, handler func(*http.Request) (*http.Response, error)) *Client {
	t.Helper()

	return New(
		WithHTTPClient(&http.Client{
			Transport: roundTripFunc(handler),
			Timeout:   10 * time.Second,
		}),
		WithKey("test"),
	)
}

// cdnTokenJSON is a valid CDN token response body for the /storage/auth/token path.
const cdnTokenJSON = `{"token":"tok","token_type":"Bearer","base_url":"https://cdn.example","expires_at":"` +
	// far future so the token is always valid
	`2099-01-01T00:00:00Z"}`

// uploadHandler returns a RoundTripper that:
//   - serves cdnTokenJSON for POST /storage/auth/token
//   - serves the given uploadBody JSON for any other POST (the actual upload)
//
// It records the paths hit into pathsCh so tests can assert which paths were called.
func uploadHandler(uploadBody string) (http.RoundTripper, <-chan string) {
	ch := make(chan string, 8)
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		ch <- r.URL.Path
		if strings.Contains(r.URL.Path, "/storage/auth/token") {
			return jsonResp(cdnTokenJSON), nil
		}

		return jsonResp(uploadBody), nil
	})

	return rt, ch
}

// queueHandler is a simple fake for the queue submit/status/result/cancel paths.
// statusBody is served for GET .../status; resultBody for GET .../requests/{id}.
func queueHandler(submitBody, statusBody, resultBody string) roundTripFunc {
	return func(r *http.Request) (*http.Response, error) {
		switch {
		case r.Method == http.MethodPost && !strings.Contains(r.URL.Path, "/requests"):
			return jsonResp(submitBody), nil
		case strings.HasSuffix(r.URL.Path, "/status"):
			return jsonResp(statusBody), nil
		case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/cancel"):
			return jsonResp("{}"), nil
		default:
			return jsonResp(resultBody), nil
		}
	}
}

// makeQueueBodies builds the standard queue JSON trio for a fictitious request
// using the canonical test app "fal-ai/fast-sdxl".
func makeQueueBodies(reqID string) (string, string, string) {
	const app = "fal-ai/fast-sdxl"
	base := fmt.Sprintf("https://queue.fal.run/%s/requests/%s", app, reqID)
	submit := fmt.Sprintf(
		`{"request_id":%q,"response_url":%q,"status_url":%q,"cancel_url":%q}`,
		reqID, base, base+"/status", base+"/cancel",
	)
	status := `{"status":"COMPLETED","metrics":{}}`
	result := `{"output":"ok"}`

	return submit, status, result
}
