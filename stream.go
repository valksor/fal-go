package fal

import (
	"bufio"
	"context"
	"encoding/json"
	"iter"
	"net/http"
	"strings"
)

// Stream opens a Server-Sent Events stream and yields each decoded JSON event.
// It mirrors fal_client.stream / SyncClient.stream. The default sub-path is
// "/stream"; override it with WithPath. A non-nil error is yielded once and ends
// iteration; breaking the range early closes the connection.
func (c *Client) Stream(ctx context.Context, application string, arguments any, opts ...StreamOption) iter.Seq2[map[string]any, error] {
	return func(yield func(map[string]any, error) bool) {
		o := newCallOptions()
		o.path = "/stream"
		for _, opt := range opts {
			opt.applyStream(o)
		}

		app, err := ParseAppID(application)
		if err != nil {
			yield(nil, err)
			return
		}
		body, err := json.Marshal(arguments)
		if err != nil {
			yield(nil, &Error{Message: "fal: encoding arguments: " + err.Error()})
			return
		}

		reqCtx, cancel := withTimeout(ctx, o.timeout)
		defer cancel()

		req, err := c.newRequest(reqCtx, http.MethodPost, c.runURL(app, o.path), body, nil)
		if err != nil {
			yield(nil, err)
			return
		}
		req.Header.Set("Accept", "text/event-stream")

		resp, err := c.do(req)
		if err != nil {
			yield(nil, err)
			return
		}
		defer drainAndClose(resp) // closes the body on early break or completion

		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)

		var data strings.Builder
		flush := func() bool {
			if data.Len() == 0 {
				return true
			}
			raw := data.String()
			data.Reset()
			var ev map[string]any
			if err := json.Unmarshal([]byte(raw), &ev); err != nil {
				return yield(nil, &Error{Message: "fal: decoding stream event: " + err.Error()})
			}
			return yield(ev, nil)
		}

		for scanner.Scan() {
			line := scanner.Text()
			if line == "" { // event boundary
				if !flush() {
					return
				}
				continue
			}
			if strings.HasPrefix(line, ":") { // comment
				continue
			}
			field, value, _ := strings.Cut(line, ":")
			value = strings.TrimPrefix(value, " ")
			if field == "data" {
				if data.Len() > 0 {
					data.WriteByte('\n')
				}
				data.WriteString(value)
			}
			// event:, id:, retry: are ignored
		}
		if err := scanner.Err(); err != nil {
			if reqCtx.Err() != nil {
				yield(nil, reqCtx.Err())
				return
			}
			yield(nil, &Error{Message: "fal: reading stream: " + err.Error()})
			return
		}
		flush() // trailing event not terminated by a blank line
	}
}
