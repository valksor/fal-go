// Package run implements direct (non-queued) application execution. It is
// surfaced through fal.Client.Run and the package-level fal.Run.
package run

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/valksor/fal-go/appid"
	"github.com/valksor/fal-go/errs"
	"github.com/valksor/fal-go/option"
	"github.com/valksor/fal-go/transport"
)

// Run executes an application synchronously and returns its result. It mirrors
// fal_client.run / SyncClient.run.
func Run(ctx context.Context, core *transport.Core, application string, arguments any, o *option.CallOptions) (any, error) {
	app, err := appid.Parse(application)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(arguments)
	if err != nil {
		return nil, &errs.Error{Message: "fal: encoding arguments: " + err.Error()}
	}

	reqCtx, cancel := transport.WithTimeout(ctx, o.Timeout)
	defer cancel()

	headers, err := option.RequestHeaders(o)
	if err != nil {
		return nil, err
	}
	u := core.RunBase + "/" + appid.JoinPath(app.PathSegments(), o.Path)
	req, err := core.NewRequest(reqCtx, http.MethodPost, u, body, headers)
	if err != nil {
		return nil, err
	}
	var out any
	if err := core.DoJSON(req, &out); err != nil {
		return nil, err
	}

	return out, nil
}
