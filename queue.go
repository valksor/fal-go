package fal

import (
	"context"
	"encoding/json"
	"iter"
	"net/http"
	"net/url"
	"time"
)

// RequestHandle references a submitted queue request. It mirrors
// fal_client.SyncRequestHandle.
type RequestHandle struct {
	RequestID   string
	ResponseURL string
	StatusURL   string
	CancelURL   string

	client *Client
}

// Submit enqueues a request and returns a handle to poll it. It mirrors
// fal_client.submit / SyncClient.submit.
func (c *Client) Submit(ctx context.Context, application string, arguments any, opts ...SubmitOption) (*RequestHandle, error) {
	o := newCallOptions()
	for _, opt := range opts {
		opt.applySubmit(o)
	}
	return c.submit(ctx, application, arguments, o)
}

func (c *Client) submit(ctx context.Context, application string, arguments any, o *callOptions) (*RequestHandle, error) {
	app, err := ParseAppID(application)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(arguments)
	if err != nil {
		return nil, &Error{Message: "fal: encoding arguments: " + err.Error()}
	}
	u := c.queueURL(app, o.path)
	if o.webhookURL != "" {
		u += "?fal_webhook=" + url.QueryEscape(o.webhookURL)
	}
	headers, err := requestHeaders(o)
	if err != nil {
		return nil, err
	}
	req, err := c.newRequest(ctx, http.MethodPost, u, body, headers)
	if err != nil {
		return nil, err
	}
	var r struct {
		RequestID   string `json:"request_id"`
		ResponseURL string `json:"response_url"`
		StatusURL   string `json:"status_url"`
		CancelURL   string `json:"cancel_url"`
	}
	if err := c.doJSON(req, &r); err != nil {
		return nil, err
	}
	return &RequestHandle{
		RequestID:   r.RequestID,
		ResponseURL: r.ResponseURL,
		StatusURL:   r.StatusURL,
		CancelURL:   r.CancelURL,
		client:      c,
	}, nil
}

// GetHandle reconstructs a handle from an application id and request id. It
// mirrors SyncClient.get_handle / SyncRequestHandle.from_request_id.
func (c *Client) GetHandle(application, requestID string) (*RequestHandle, error) {
	app, err := ParseAppID(application)
	if err != nil {
		return nil, err
	}
	// Mirror the Python from_request_id: the queue base is namespace/owner/alias
	// only; any trailing app path is dropped.
	app.Path = ""
	base := c.queueURL(app, "") + "/requests/" + url.PathEscape(requestID)
	return &RequestHandle{
		RequestID:   requestID,
		ResponseURL: base,
		StatusURL:   base + "/status",
		CancelURL:   base + "/cancel",
		client:      c,
	}, nil
}

// Status fetches the current status of the request.
func (h *RequestHandle) Status(ctx context.Context, withLogs bool) (Status, error) {
	u := h.StatusURL + "?logs=" + boolParam(withLogs)
	req, err := h.client.newRequest(ctx, http.MethodGet, u, nil, nil)
	if err != nil {
		return nil, err
	}
	resp, err := h.client.do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := readAll(resp)
	if err != nil {
		return nil, err
	}
	return parseStatus(data)
}

// IterEvents polls the request at the given interval, yielding each status until
// (and including) the Completed status. A non-nil error is yielded once and ends
// iteration; breaking early stops polling. It mirrors
// SyncRequestHandle.iter_events.
func (h *RequestHandle) IterEvents(ctx context.Context, withLogs bool, interval time.Duration) iter.Seq2[Status, error] {
	if interval <= 0 {
		interval = DefaultPollInterval
	}
	return func(yield func(Status, error) bool) {
		for {
			st, err := h.Status(ctx, withLogs)
			if err != nil {
				yield(nil, err)
				return
			}
			if !yield(st, nil) {
				return
			}
			if _, done := st.(Completed); done {
				return
			}
			if err := sleepCtx(ctx, interval); err != nil {
				yield(nil, err)
				return
			}
		}
	}
}

// Get polls until completion and returns the result. It mirrors
// SyncRequestHandle.get.
func (h *RequestHandle) Get(ctx context.Context) (any, error) {
	for st, err := range h.IterEvents(ctx, false, DefaultPollInterval) {
		if err != nil {
			return nil, err
		}
		if c, done := st.(Completed); done {
			if c.Error != "" {
				return nil, &Error{Message: "fal: request failed: " + c.Error}
			}
			return h.fetchResult(ctx)
		}
	}
	return nil, &Error{Message: "fal: iteration ended before completion"}
}

// Cancel requests cancellation of the queued request.
func (h *RequestHandle) Cancel(ctx context.Context) error {
	req, err := h.client.newRequest(ctx, http.MethodPut, h.CancelURL, nil, nil)
	if err != nil {
		return err
	}
	return h.client.doJSON(req, nil)
}

// fetchResult GETs the final result payload.
func (h *RequestHandle) fetchResult(ctx context.Context) (any, error) {
	req, err := h.client.newRequest(ctx, http.MethodGet, h.ResponseURL, nil, nil)
	if err != nil {
		return nil, err
	}
	var out any
	if err := h.client.doJSON(req, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Status fetches the status of a request by id. It mirrors fal_client.status.
func (c *Client) Status(ctx context.Context, application, requestID string, withLogs bool) (Status, error) {
	h, err := c.GetHandle(application, requestID)
	if err != nil {
		return nil, err
	}
	return h.Status(ctx, withLogs)
}

// Result polls a request by id until completion and returns its result. It
// mirrors fal_client.result.
func (c *Client) Result(ctx context.Context, application, requestID string) (any, error) {
	h, err := c.GetHandle(application, requestID)
	if err != nil {
		return nil, err
	}
	return h.Get(ctx)
}

// Cancel cancels a request by id. It mirrors fal_client.cancel.
func (c *Client) Cancel(ctx context.Context, application, requestID string) error {
	h, err := c.GetHandle(application, requestID)
	if err != nil {
		return err
	}
	return h.Cancel(ctx)
}

// Subscribe submits a request and polls until completion, returning the result.
// It mirrors fal_client.subscribe / SyncClient.subscribe.
func (c *Client) Subscribe(ctx context.Context, application string, arguments any, opts ...SubscribeOption) (any, error) {
	o := newCallOptions()
	for _, opt := range opts {
		opt.applySubscribe(o)
	}
	// Mirror the Python client: when only a client timeout is given, also bound the
	// server-side queue wait (X-Fal-Request-Timeout) to the same value. The
	// server-side header requires > 1s, so a sub-second client timeout is left to
	// act purely client-side rather than producing an invalid header.
	if o.clientTimeout > time.Second && o.startTimeout == 0 {
		o.startTimeout = o.clientTimeout
	}

	pollCtx, cancel := withTimeout(ctx, o.clientTimeout)
	defer cancel()

	handle, err := c.submit(pollCtx, application, arguments, o)
	if err != nil {
		if o.clientTimeout > 0 && isCanceled(err) {
			return nil, &TimeoutError{Timeout: o.clientTimeout}
		}
		return nil, err
	}
	if o.onEnqueue != nil {
		o.onEnqueue(handle.RequestID)
	}

	timedOut := func(err error) bool { return o.clientTimeout > 0 && isCanceled(err) }

	for {
		st, err := handle.Status(pollCtx, o.withLogs)
		if err != nil {
			if timedOut(err) {
				c.cancelQuietly(ctx, handle)
				return nil, &TimeoutError{Timeout: o.clientTimeout, RequestID: handle.RequestID}
			}
			return nil, err
		}
		if o.onQueueUpdate != nil {
			o.onQueueUpdate(st)
		}
		if comp, done := st.(Completed); done {
			if comp.Error != "" {
				return nil, &Error{Message: "fal: request failed: " + comp.Error}
			}
			break
		}
		if err := sleepCtx(pollCtx, o.interval); err != nil {
			if timedOut(err) {
				c.cancelQuietly(ctx, handle)
				return nil, &TimeoutError{Timeout: o.clientTimeout, RequestID: handle.RequestID}
			}
			return nil, err
		}
	}

	// The request is Completed: fetch the result on a context detached from the
	// client timeout, so a deadline landing in the poll->result window does not
	// fail an already-finished job. No cancel is issued for a completed request.
	resultCtx, rcancel := context.WithTimeout(context.WithoutCancel(ctx), c.defaultTimeout)
	defer rcancel()
	return handle.fetchResult(resultCtx)
}

// cancelQuietly issues a best-effort cancel on a detached context.
func (c *Client) cancelQuietly(ctx context.Context, h *RequestHandle) {
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_ = h.Cancel(cctx)
}

func boolParam(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
