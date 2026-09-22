// Package stream implements Server-Sent Events streaming. It is surfaced through
// fal.Client.Stream and the package-level fal.Stream.
package stream

import (
	"bufio"
	"context"
	"encoding/json"
	"iter"
	"net/http"
	"strings"

	"github.com/valksor/fal-go/appid"
	"github.com/valksor/fal-go/errs"
	"github.com/valksor/fal-go/option"
	"github.com/valksor/fal-go/transport"
)

// Stream opens a Server-Sent Events stream and yields each decoded JSON event.
// It mirrors fal_client.stream / SyncClient.stream. The default sub-path is
// "/stream"; override it with WithPath. A non-nil error is yielded once and ends
// iteration; breaking the range early closes the connection.
func Stream(ctx context.Context, core *transport.Core, application string, arguments any, o *option.CallOptions) iter.Seq2[map[string]any, error] {
	return func(yield func(map[string]any, error) bool) {
		path := o.Path
		if path == "" {
			path = "/stream"
		}

		app, err := appid.Parse(application)
		if err != nil {
			yield(nil, err)

			return
		}
		body, err := json.Marshal(arguments)
		if err != nil {
			yield(nil, &errs.Error{Message: "fal: encoding arguments: " + err.Error()})

			return
		}

		reqCtx, cancel := transport.WithTimeout(ctx, o.Timeout)
		defer cancel()

		u := core.RunBase + "/" + appid.JoinPath(app.PathSegments(), path)
		req, err := core.NewRequest(reqCtx, http.MethodPost, u, body, o.Headers)
		if err != nil {
			yield(nil, err)

			return
		}
		req.Header.Set("Accept", "text/event-stream")

		resp, err := core.Do(req) //nolint:bodyclose // body closed via transport.DrainAndClose (deferred below)
		if err != nil {
			yield(nil, err)

			return
		}
		defer transport.DrainAndClose(resp) // closes the body on early break or completion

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
				return yield(nil, &errs.Error{Message: "fal: decoding stream event: " + err.Error()})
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
			yield(nil, &errs.Error{Message: "fal: reading stream: " + err.Error()})

			return
		}
		flush() // trailing event not terminated by a blank line
	}
}
