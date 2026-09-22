// Package queue implements the asynchronous queue lifecycle: submit, poll, fetch
// result, cancel and subscribe. It is surfaced through fal.Client (Submit,
// Subscribe, Status, Result, Cancel, GetHandle) and the matching package-level
// functions; the Handle type is re-exported as fal.RequestHandle.
package queue

import (
	"context"
	"encoding/json"
	"io"
	"iter"
	"net/http"
	"net/url"
	"time"

	"github.com/valksor/fal-go/appid"
	"github.com/valksor/fal-go/errs"
	"github.com/valksor/fal-go/option"
	"github.com/valksor/fal-go/status"
	"github.com/valksor/fal-go/transport"
)

// Handle references a submitted queue request. It mirrors
// fal_client.SyncRequestHandle and is re-exported as fal.RequestHandle.
type Handle struct {
	RequestID   string
	ResponseURL string
	StatusURL   string
	CancelURL   string

	core *transport.Core
}

func queueURL(core *transport.Core, app appid.AppID, path string) string {
	return core.QueueBase + "/" + appid.JoinPath(app.PathSegments(), path)
}

// Submit enqueues a request and returns a handle to poll it. It mirrors
// fal_client.submit / SyncClient.submit.
func Submit(ctx context.Context, core *transport.Core, application string, arguments any, o *option.CallOptions) (*Handle, error) {
	app, err := appid.Parse(application)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(arguments)
	if err != nil {
		return nil, &errs.Error{Message: "fal: encoding arguments: " + err.Error()}
	}
	u := queueURL(core, app, o.Path)
	if o.WebhookURL != "" {
		u += "?fal_webhook=" + url.QueryEscape(o.WebhookURL)
	}
	headers, err := option.RequestHeaders(o)
	if err != nil {
		return nil, err
	}
	req, err := core.NewRequest(ctx, http.MethodPost, u, body, headers)
	if err != nil {
		return nil, err
	}
	var r struct {
		RequestID   string `json:"request_id"`
		ResponseURL string `json:"response_url"`
		StatusURL   string `json:"status_url"`
		CancelURL   string `json:"cancel_url"`
	}
	if err := core.DoJSON(req, &r); err != nil {
		return nil, err
	}

	return &Handle{
		RequestID:   r.RequestID,
		ResponseURL: r.ResponseURL,
		StatusURL:   r.StatusURL,
		CancelURL:   r.CancelURL,
		core:        core,
	}, nil
}

// GetHandle reconstructs a handle from an application id and request id. It
// mirrors SyncClient.get_handle / SyncRequestHandle.from_request_id.
func GetHandle(core *transport.Core, application, requestID string) (*Handle, error) {
	app, err := appid.Parse(application)
	if err != nil {
		return nil, err
	}
	// Mirror the Python from_request_id: the queue base is namespace/owner/alias
	// only; any trailing app path is dropped.
	app.Path = ""
	base := queueURL(core, app, "") + "/requests/" + url.PathEscape(requestID)

	return &Handle{
		RequestID:   requestID,
		ResponseURL: base,
		StatusURL:   base + "/status",
		CancelURL:   base + "/cancel",
		core:        core,
	}, nil
}

// Status fetches the current status of the request.
func (h *Handle) Status(ctx context.Context, withLogs bool) (status.Status, error) {
	u := h.StatusURL + "?logs=" + boolParam(withLogs)
	req, err := h.core.NewRequest(ctx, http.MethodGet, u, nil, nil)
	if err != nil {
		return nil, err
	}
	resp, err := h.core.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, &errs.Error{Message: "fal: reading response: " + err.Error()}
	}

	return status.Parse(data)
}

// IterEvents polls the request at the given interval, yielding each status until
// (and including) the Completed status. A non-nil error is yielded once and ends
// iteration; breaking early stops polling. It mirrors
// SyncRequestHandle.iter_events.
func (h *Handle) IterEvents(ctx context.Context, withLogs bool, interval time.Duration) iter.Seq2[status.Status, error] {
	if interval <= 0 {
		interval = option.DefaultPollInterval
	}

	return func(yield func(status.Status, error) bool) {
		for {
			st, err := h.Status(ctx, withLogs)
			if err != nil {
				yield(nil, err)

				return
			}
			if !yield(st, nil) {
				return
			}
			if _, done := st.(status.Completed); done {
				return
			}
			if err := transport.SleepCtx(ctx, interval); err != nil {
				yield(nil, err)

				return
			}
		}
	}
}

// Get polls until completion and returns the result. It mirrors
// SyncRequestHandle.get. An optional poll interval overrides DefaultPollInterval,
// mirroring the Python get(interval=...) argument; only the first value is used.
func (h *Handle) Get(ctx context.Context, interval ...time.Duration) (any, error) {
	poll := option.DefaultPollInterval
	if len(interval) > 0 && interval[0] > 0 {
		poll = interval[0]
	}
	for st, err := range h.IterEvents(ctx, false, poll) {
		if err != nil {
			return nil, err
		}
		if c, done := st.(status.Completed); done {
			if c.Error != "" {
				return nil, &errs.Error{Message: "fal: request failed: " + c.Error}
			}

			return h.fetchResult(ctx)
		}
	}

	return nil, &errs.Error{Message: "fal: iteration ended before completion"}
}

// Cancel requests cancellation of the queued request.
func (h *Handle) Cancel(ctx context.Context) error {
	req, err := h.core.NewRequest(ctx, http.MethodPut, h.CancelURL, nil, nil)
	if err != nil {
		return err
	}

	return h.core.DoJSON(req, nil)
}

// fetchResult GETs the final result payload.
func (h *Handle) fetchResult(ctx context.Context) (any, error) {
	req, err := h.core.NewRequest(ctx, http.MethodGet, h.ResponseURL, nil, nil)
	if err != nil {
		return nil, err
	}
	var out any
	if err := h.core.DoJSON(req, &out); err != nil {
		return nil, err
	}

	return out, nil
}

// Status fetches the status of a request by id. It mirrors fal_client.status.
func Status(ctx context.Context, core *transport.Core, application, requestID string, withLogs bool) (status.Status, error) {
	h, err := GetHandle(core, application, requestID)
	if err != nil {
		return nil, err
	}

	return h.Status(ctx, withLogs)
}

// Result polls a request by id until completion and returns its result. It
// mirrors fal_client.result.
func Result(ctx context.Context, core *transport.Core, application, requestID string) (any, error) {
	h, err := GetHandle(core, application, requestID)
	if err != nil {
		return nil, err
	}

	return h.Get(ctx)
}

// Cancel cancels a request by id. It mirrors fal_client.cancel.
func Cancel(ctx context.Context, core *transport.Core, application, requestID string) error {
	h, err := GetHandle(core, application, requestID)
	if err != nil {
		return err
	}

	return h.Cancel(ctx)
}

// Subscribe submits a request and polls until completion, returning the result.
// It mirrors fal_client.subscribe / SyncClient.subscribe.
func Subscribe(ctx context.Context, core *transport.Core, application string, arguments any, o *option.CallOptions) (any, error) {
	// Work on a copy so the caller's resolved options are never mutated (CallOptions
	// is an exported type a caller could construct and reuse).
	oc := *o
	o = &oc
	// Mirror the Python client: when only a client timeout is given, also bound the
	// server-side queue wait (X-Fal-Request-Timeout) to the same value. The
	// server-side header requires > 1s, so a sub-second client timeout is left to
	// act purely client-side rather than producing an invalid header.
	if o.ClientTimeout > time.Second && o.StartTimeout == 0 {
		o.StartTimeout = o.ClientTimeout
	}

	pollCtx, cancel := transport.WithTimeout(ctx, o.ClientTimeout)
	defer cancel()

	handle, err := Submit(pollCtx, core, application, arguments, o)
	if err != nil {
		if o.ClientTimeout > 0 && transport.IsCanceled(err) {
			return nil, &errs.TimeoutError{Timeout: o.ClientTimeout}
		}

		return nil, err
	}
	if o.OnEnqueue != nil {
		o.OnEnqueue(handle.RequestID)
	}

	timedOut := func(err error) bool { return o.ClientTimeout > 0 && transport.IsCanceled(err) }

	for {
		st, err := handle.Status(pollCtx, o.Logs)
		if err != nil {
			if timedOut(err) {
				cancelQuietly(ctx, handle)

				return nil, &errs.TimeoutError{Timeout: o.ClientTimeout, RequestID: handle.RequestID}
			}

			return nil, err
		}
		if o.OnQueueUpdate != nil {
			o.OnQueueUpdate(st)
		}
		if comp, done := st.(status.Completed); done {
			if comp.Error != "" {
				return nil, &errs.Error{Message: "fal: request failed: " + comp.Error}
			}

			break
		}
		if err := transport.SleepCtx(pollCtx, o.Interval); err != nil {
			if timedOut(err) {
				cancelQuietly(ctx, handle)

				return nil, &errs.TimeoutError{Timeout: o.ClientTimeout, RequestID: handle.RequestID}
			}

			return nil, err
		}
	}

	// The request is Completed: fetch the result on a context detached from the
	// client timeout, so a deadline landing in the poll->result window does not
	// fail an already-finished job. No cancel is issued for a completed request.
	resultCtx, rcancel := context.WithTimeout(context.WithoutCancel(ctx), core.DefaultTimeout)
	defer rcancel()

	return handle.fetchResult(resultCtx)
}

// cancelQuietly issues a best-effort cancel on a detached context.
func cancelQuietly(ctx context.Context, h *Handle) {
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
