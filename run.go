package fal

import (
	"context"
	"encoding/json"
	"net/http"
)

// Run executes an application synchronously and returns its result. It mirrors
// fal_client.run / SyncClient.run.
func (c *Client) Run(ctx context.Context, application string, arguments any, opts ...RunOption) (any, error) {
	o := newCallOptions()
	for _, opt := range opts {
		opt.applyRun(o)
	}
	app, err := ParseAppID(application)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(arguments)
	if err != nil {
		return nil, &Error{Message: "fal: encoding arguments: " + err.Error()}
	}

	reqCtx, cancel := withTimeout(ctx, o.timeout)
	defer cancel()

	headers, err := requestHeaders(o)
	if err != nil {
		return nil, err
	}
	req, err := c.newRequest(reqCtx, http.MethodPost, c.runURL(app, o.path), body, headers)
	if err != nil {
		return nil, err
	}
	var out any
	if err := c.doJSON(req, &out); err != nil {
		return nil, err
	}
	return out, nil
}
