// Package option holds the functional options for the fal client and the
// resolved CallOptions struct the feature packages consume. The per-method option
// interfaces keep an unexported apply method, so they remain sealed to this
// package (callers cannot invent their own option types) — the facade and feature
// packages dispatch options through the exported Resolve* functions instead.
//
// The fal package re-exports every WithX/OnX constructor (fal.WithPath, ...), so
// callers normally do not import this package directly.
package option

import (
	"maps"
	"strconv"
	"time"

	"github.com/valksor/fal-go/errs"
	"github.com/valksor/fal-go/status"
	"github.com/valksor/fal-go/storage"
)

// DefaultPollInterval is the queue poll interval used by Subscribe when none is
// given. It mirrors DEFAULT_QUEUE_POLL_INTERVAL in the Python client.
const DefaultPollInterval = 100 * time.Millisecond

// DefaultRealtimeTokenExpiration mirrors REALTIME_TOKEN_EXPIRATION_SECONDS.
const DefaultRealtimeTokenExpiration = 120

// Queue priority values for WithPriority.
const (
	PriorityNormal = "normal"
	PriorityLow    = "low"
)

// CallOptions is the resolved, shared set of per-call settings every option
// writes into. Fields are exported so the feature packages can read them; callers
// configure them only through the WithX/OnX options and the Resolve* functions.
type CallOptions struct {
	Path          string
	Method        string
	Hint          string
	Logs          bool
	Interval      time.Duration
	Priority      string
	WebhookURL    string
	Headers       map[string]string
	StartTimeout  time.Duration
	ClientTimeout time.Duration
	Timeout       time.Duration
	OnEnqueue     func(string)
	OnQueueUpdate func(status.Status)

	// upload
	Repository         string
	FallbackRepository []string
	FallbackSet        bool // distinguishes an explicit (possibly empty) fallback from the default
	Lifecycle          *storage.Settings

	// realtime
	UseJWT          bool
	UseJWTSet       bool
	MaxBuffering    int
	TokenExpiration int
	EncodeMessage   func(any) ([]byte, error)
	DecodeMessage   func([]byte) (any, error)
}

func newCallOptions() *CallOptions {
	return &CallOptions{
		Interval:        DefaultPollInterval,
		UseJWT:          true,
		TokenExpiration: DefaultRealtimeTokenExpiration,
	}
}

// Per-method option interfaces. The unexported apply method seals each interface
// to this package.
type (
	// RunOption configures Run.
	RunOption interface{ applyRun(o *CallOptions) }
	// SubmitOption configures Submit.
	SubmitOption interface{ applySubmit(o *CallOptions) }
	// SubscribeOption configures Subscribe.
	SubscribeOption interface{ applySubscribe(o *CallOptions) }
	// StreamOption configures Stream.
	StreamOption interface{ applyStream(o *CallOptions) }
	// UploadOption configures Upload, UploadFile and UploadImage.
	UploadOption interface{ applyUpload(o *CallOptions) }
	// RealtimeOption configures Realtime and WSConnect.
	RealtimeOption interface{ applyRealtime(o *CallOptions) }
)

// ResolveRun applies opts onto a fresh CallOptions for Run.
func ResolveRun(opts ...RunOption) *CallOptions {
	o := newCallOptions()
	for _, opt := range opts {
		opt.applyRun(o)
	}

	return o
}

// ResolveSubmit applies opts onto a fresh CallOptions for Submit.
func ResolveSubmit(opts ...SubmitOption) *CallOptions {
	o := newCallOptions()
	for _, opt := range opts {
		opt.applySubmit(o)
	}

	return o
}

// ResolveSubscribe applies opts onto a fresh CallOptions for Subscribe.
func ResolveSubscribe(opts ...SubscribeOption) *CallOptions {
	o := newCallOptions()
	for _, opt := range opts {
		opt.applySubscribe(o)
	}

	return o
}

// ResolveStream applies opts onto a fresh CallOptions for Stream.
func ResolveStream(opts ...StreamOption) *CallOptions {
	o := newCallOptions()
	for _, opt := range opts {
		opt.applyStream(o)
	}

	return o
}

// ResolveUpload applies opts onto a fresh CallOptions for the upload methods.
func ResolveUpload(opts ...UploadOption) *CallOptions {
	o := newCallOptions()
	for _, opt := range opts {
		opt.applyUpload(o)
	}

	return o
}

// ResolveRealtime applies opts onto a fresh CallOptions for the realtime methods.
func ResolveRealtime(opts ...RealtimeOption) *CallOptions {
	o := newCallOptions()
	for _, opt := range opts {
		opt.applyRealtime(o)
	}

	return o
}

// RequestHeaders assembles the optional per-request headers shared by run, submit
// and subscribe, validating the start-timeout and priority values.
func RequestHeaders(o *CallOptions) (map[string]string, error) {
	h := map[string]string{}
	maps.Copy(h, o.Headers)
	if o.Hint != "" {
		h["X-Fal-Runner-Hint"] = o.Hint
	}
	if o.StartTimeout > 0 {
		// Mirror the Python add_timeout_header guard (MIN_REQUEST_TIMEOUT_SECONDS).
		if o.StartTimeout <= time.Second {
			return nil, &errs.Error{Message: "fal: start timeout must be greater than 1 second"}
		}
		h["X-Fal-Request-Timeout"] = strconv.FormatFloat(o.StartTimeout.Seconds(), 'f', -1, 64)
	}
	if o.Priority != "" {
		// Mirror the Python add_priority_header validation.
		if o.Priority != PriorityNormal && o.Priority != PriorityLow {
			return nil, &errs.Error{Message: `fal: priority must be "normal" or "low"`}
		}
		h["X-Fal-Queue-Priority"] = o.Priority
	}

	return h, nil
}

// --- WithPath: Run, Submit, Subscribe, Stream, Realtime ---

type pathOption struct{ v string }

func (o pathOption) applyRun(c *CallOptions)       { c.Path = o.v }
func (o pathOption) applySubmit(c *CallOptions)    { c.Path = o.v }
func (o pathOption) applySubscribe(c *CallOptions) { c.Path = o.v }
func (o pathOption) applyStream(c *CallOptions)    { c.Path = o.v }
func (o pathOption) applyRealtime(c *CallOptions)  { c.Path = o.v }

// WithPath sets the sub-path appended to the application endpoint.
func WithPath(path string) pathOption { return pathOption{path} }

// --- WithHint: Run, Submit, Subscribe ---

type hintOption struct{ v string }

func (o hintOption) applyRun(c *CallOptions)       { c.Hint = o.v }
func (o hintOption) applySubmit(c *CallOptions)    { c.Hint = o.v }
func (o hintOption) applySubscribe(c *CallOptions) { c.Hint = o.v }

// WithHint sets the X-Fal-Runner-Hint header.
func WithHint(hint string) hintOption { return hintOption{hint} }

// --- WithHeaders: Run, Submit, Subscribe, Stream ---

type headersOption struct{ v map[string]string }

func (o headersOption) applyRun(c *CallOptions)       { c.Headers = o.v }
func (o headersOption) applySubmit(c *CallOptions)    { c.Headers = o.v }
func (o headersOption) applySubscribe(c *CallOptions) { c.Headers = o.v }
func (o headersOption) applyStream(c *CallOptions)    { c.Headers = o.v }

// WithHeaders sets extra request headers. It applies to Run, Submit, Subscribe and
// Stream. It takes ownership of the map and does not copy it, so do not mutate the
// map after passing it in. These headers are applied before the SDK-managed
// Authorization and User-Agent headers, which they cannot override.
func WithHeaders(headers map[string]string) headersOption { return headersOption{headers} }

// --- WithMethod: Run ---

type methodOption struct{ v string }

func (o methodOption) applyRun(c *CallOptions) { c.Method = o.v }

// WithMethod sets the HTTP method for Run (default POST). The meaningful values
// are http.MethodPost and http.MethodGet; a GET request sends no JSON body. It
// mirrors the Python run(method=...) argument. The value is used verbatim, so an
// unsupported method is passed through and surfaces as the server's error.
func WithMethod(method string) methodOption { return methodOption{method} }

// --- WithStartTimeout: Run, Submit, Subscribe ---

type startTimeoutOption struct{ v time.Duration }

func (o startTimeoutOption) applyRun(c *CallOptions)       { c.StartTimeout = o.v }
func (o startTimeoutOption) applySubmit(c *CallOptions)    { c.StartTimeout = o.v }
func (o startTimeoutOption) applySubscribe(c *CallOptions) { c.StartTimeout = o.v }

// WithStartTimeout sets the server-side queue wait limit (X-Fal-Request-Timeout).
func WithStartTimeout(d time.Duration) startTimeoutOption { return startTimeoutOption{d} }

// --- WithTimeout: Run, Stream ---

type timeoutOption struct{ v time.Duration }

func (o timeoutOption) applyRun(c *CallOptions)    { c.Timeout = o.v }
func (o timeoutOption) applyStream(c *CallOptions) { c.Timeout = o.v }

// WithTimeout sets the client-side HTTP timeout for a single call.
func WithTimeout(d time.Duration) timeoutOption { return timeoutOption{d} }

// --- WithPriority: Submit, Subscribe ---

type priorityOption struct{ v string }

func (o priorityOption) applySubmit(c *CallOptions)    { c.Priority = o.v }
func (o priorityOption) applySubscribe(c *CallOptions) { c.Priority = o.v }

// WithPriority sets the X-Fal-Queue-Priority header. Use PriorityNormal or
// PriorityLow.
func WithPriority(priority string) priorityOption { return priorityOption{priority} }

// --- WithWebhookURL: Submit ---

type webhookOption struct{ v string }

func (o webhookOption) applySubmit(c *CallOptions) { c.WebhookURL = o.v }

// WithWebhookURL registers a fal_webhook callback URL on Submit.
func WithWebhookURL(url string) webhookOption { return webhookOption{url} }

// --- WithLogs: Subscribe ---

type logsOption struct{ v bool }

func (o logsOption) applySubscribe(c *CallOptions) { c.Logs = o.v }

// WithLogs requests logs in status updates during Subscribe.
func WithLogs(enabled bool) logsOption { return logsOption{enabled} }

// --- WithInterval: Subscribe ---

type intervalOption struct{ v time.Duration }

func (o intervalOption) applySubscribe(c *CallOptions) { c.Interval = o.v }

// WithInterval sets the queue poll interval for Subscribe.
func WithInterval(d time.Duration) intervalOption { return intervalOption{d} }

// --- WithClientTimeout: Subscribe ---

type clientTimeoutOption struct{ v time.Duration }

func (o clientTimeoutOption) applySubscribe(c *CallOptions) { c.ClientTimeout = o.v }

// WithClientTimeout bounds the total Subscribe operation; exceeding it cancels
// the request and returns a *TimeoutError.
func WithClientTimeout(d time.Duration) clientTimeoutOption { return clientTimeoutOption{d} }

// --- OnEnqueue / OnQueueUpdate: Subscribe ---

type onEnqueueOption struct{ fn func(string) }

func (o onEnqueueOption) applySubscribe(c *CallOptions) { c.OnEnqueue = o.fn }

// OnEnqueue registers a callback invoked once with the request id after submission.
func OnEnqueue(fn func(requestID string)) onEnqueueOption { return onEnqueueOption{fn} }

type onQueueUpdateOption struct{ fn func(status.Status) }

func (o onQueueUpdateOption) applySubscribe(c *CallOptions) { c.OnQueueUpdate = o.fn }

// OnQueueUpdate registers a callback invoked on every status poll during Subscribe.
func OnQueueUpdate(fn func(status.Status)) onQueueUpdateOption { return onQueueUpdateOption{fn} }

// --- Upload options ---

type repositoryOption struct{ v string }

func (o repositoryOption) applyUpload(c *CallOptions) { c.Repository = o.v }

// WithRepository selects the primary upload backend ("fal_v3" or "fal").
func WithRepository(repo string) repositoryOption { return repositoryOption{repo} }

type fallbackRepoOption struct{ v []string }

func (o fallbackRepoOption) applyUpload(c *CallOptions) {
	c.FallbackRepository = o.v
	c.FallbackSet = true
}

// WithFallbackRepository sets the ordered fallback backends tried when the primary
// upload fails. Calling it with no arguments disables the default "fal" fallback.
// When this option is not used, the chain defaults to ["fal_v3", "fal"], matching
// the Python client.
func WithFallbackRepository(repos ...string) fallbackRepoOption { return fallbackRepoOption{repos} }

type lifecycleOption struct{ v *storage.Settings }

func (o lifecycleOption) applyUpload(c *CallOptions) { c.Lifecycle = o.v }

// WithLifecycle sets the storage lifecycle/ACL of the uploaded object.
func WithLifecycle(s *storage.Settings) lifecycleOption { return lifecycleOption{s} }

// --- Realtime options ---

type jwtOption struct{ v bool }

func (o jwtOption) applyRealtime(c *CallOptions) { c.UseJWT = o.v; c.UseJWTSet = true }

// WithJWT toggles JWT-in-URL auth for realtime connections (default true).
//
// Security note: with JWT enabled the token is placed in the WebSocket URL query
// string, which intermediaries may log. Prefer WithJWT(false) (Authorization
// header) for sensitive environments.
func WithJWT(enabled bool) jwtOption { return jwtOption{enabled} }

type maxBufferingOption struct{ v int }

func (o maxBufferingOption) applyRealtime(c *CallOptions) { c.MaxBuffering = o.v }

// WithMaxBuffering sets the server-side buffering window (1-60) for realtime.
func WithMaxBuffering(n int) maxBufferingOption { return maxBufferingOption{n} }

type tokenExpirationOption struct{ v int }

func (o tokenExpirationOption) applyRealtime(c *CallOptions) { c.TokenExpiration = o.v }

// WithTokenExpiration sets the realtime JWT expiration in seconds.
func WithTokenExpiration(seconds int) tokenExpirationOption { return tokenExpirationOption{seconds} }

type encodeMessageOption struct{ fn func(any) ([]byte, error) }

func (o encodeMessageOption) applyRealtime(c *CallOptions) { c.EncodeMessage = o.fn }

// WithEncodeMessage overrides the realtime outbound message encoder (default msgpack).
func WithEncodeMessage(fn func(any) ([]byte, error)) encodeMessageOption {
	return encodeMessageOption{fn}
}

type decodeMessageOption struct{ fn func([]byte) (any, error) }

func (o decodeMessageOption) applyRealtime(c *CallOptions) { c.DecodeMessage = o.fn }

// WithDecodeMessage overrides the realtime inbound message decoder (default msgpack).
func WithDecodeMessage(fn func([]byte) (any, error)) decodeMessageOption {
	return decodeMessageOption{fn}
}
