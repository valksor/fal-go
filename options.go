package fal

import "time"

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

// callOptions is the shared, internal accumulator that every per-method option
// writes into. Each public option type implements only the apply* methods for
// the methods it is valid on, so passing an option to the wrong method is a
// compile error rather than a silent no-op.
type callOptions struct {
	path          string
	hint          string
	withLogs      bool
	interval      time.Duration
	priority      string
	webhookURL    string
	headers       map[string]string
	startTimeout  time.Duration
	clientTimeout time.Duration
	timeout       time.Duration
	onEnqueue     func(string)
	onQueueUpdate func(Status)

	// upload
	repository         string
	fallbackRepository []string
	fallbackSet        bool // distinguishes an explicit (possibly empty) fallback from the default
	lifecycle          *StorageSettings

	// realtime
	useJWT          bool
	useJWTSet       bool
	maxBuffering    int
	tokenExpiration int
	encodeMessage   func(any) ([]byte, error)
	decodeMessage   func([]byte) (any, error)
}

func newCallOptions() *callOptions {
	return &callOptions{
		interval:        DefaultPollInterval,
		useJWT:          true,
		tokenExpiration: DefaultRealtimeTokenExpiration,
	}
}

// Per-method option interfaces.
type (
	// RunOption configures Run.
	RunOption interface{ applyRun(*callOptions) }
	// SubmitOption configures Submit.
	SubmitOption interface{ applySubmit(*callOptions) }
	// SubscribeOption configures Subscribe.
	SubscribeOption interface{ applySubscribe(*callOptions) }
	// StreamOption configures Stream.
	StreamOption interface{ applyStream(*callOptions) }
	// UploadOption configures Upload, UploadFile and UploadImage.
	UploadOption interface{ applyUpload(*callOptions) }
	// RealtimeOption configures Realtime and WSConnect.
	RealtimeOption interface{ applyRealtime(*callOptions) }
)

// --- WithPath: Run, Submit, Subscribe, Stream, Realtime ---

type pathOption struct{ v string }

func (o pathOption) applyRun(c *callOptions)       { c.path = o.v }
func (o pathOption) applySubmit(c *callOptions)    { c.path = o.v }
func (o pathOption) applySubscribe(c *callOptions) { c.path = o.v }
func (o pathOption) applyStream(c *callOptions)    { c.path = o.v }
func (o pathOption) applyRealtime(c *callOptions)  { c.path = o.v }

// WithPath sets the sub-path appended to the application endpoint.
func WithPath(path string) pathOption { return pathOption{path} }

// --- WithHint: Run, Submit, Subscribe ---

type hintOption struct{ v string }

func (o hintOption) applyRun(c *callOptions)       { c.hint = o.v }
func (o hintOption) applySubmit(c *callOptions)    { c.hint = o.v }
func (o hintOption) applySubscribe(c *callOptions) { c.hint = o.v }

// WithHint sets the X-Fal-Runner-Hint header.
func WithHint(hint string) hintOption { return hintOption{hint} }

// --- WithHeaders: Run, Submit, Subscribe ---

type headersOption struct{ v map[string]string }

func (o headersOption) applyRun(c *callOptions)       { c.headers = o.v }
func (o headersOption) applySubmit(c *callOptions)    { c.headers = o.v }
func (o headersOption) applySubscribe(c *callOptions) { c.headers = o.v }

// WithHeaders sets extra request headers.
func WithHeaders(headers map[string]string) headersOption { return headersOption{headers} }

// --- WithStartTimeout: Run, Submit, Subscribe ---

type startTimeoutOption struct{ v time.Duration }

func (o startTimeoutOption) applyRun(c *callOptions)       { c.startTimeout = o.v }
func (o startTimeoutOption) applySubmit(c *callOptions)    { c.startTimeout = o.v }
func (o startTimeoutOption) applySubscribe(c *callOptions) { c.startTimeout = o.v }

// WithStartTimeout sets the server-side queue wait limit (X-Fal-Request-Timeout).
func WithStartTimeout(d time.Duration) startTimeoutOption { return startTimeoutOption{d} }

// --- WithTimeout: Run, Stream ---

type timeoutOption struct{ v time.Duration }

func (o timeoutOption) applyRun(c *callOptions)    { c.timeout = o.v }
func (o timeoutOption) applyStream(c *callOptions) { c.timeout = o.v }

// WithTimeout sets the client-side HTTP timeout for a single call.
func WithTimeout(d time.Duration) timeoutOption { return timeoutOption{d} }

// --- WithPriority: Submit, Subscribe ---

type priorityOption struct{ v string }

func (o priorityOption) applySubmit(c *callOptions)    { c.priority = o.v }
func (o priorityOption) applySubscribe(c *callOptions) { c.priority = o.v }

// WithPriority sets the X-Fal-Queue-Priority header. Use PriorityNormal or
// PriorityLow.
func WithPriority(priority string) priorityOption { return priorityOption{priority} }

// --- WithWebhookURL: Submit ---

type webhookOption struct{ v string }

func (o webhookOption) applySubmit(c *callOptions) { c.webhookURL = o.v }

// WithWebhookURL registers a fal_webhook callback URL on Submit.
func WithWebhookURL(url string) webhookOption { return webhookOption{url} }

// --- WithLogs: Subscribe ---

type logsOption struct{ v bool }

func (o logsOption) applySubscribe(c *callOptions) { c.withLogs = o.v }

// WithLogs requests logs in status updates during Subscribe.
func WithLogs(enabled bool) logsOption { return logsOption{enabled} }

// --- WithInterval: Subscribe ---

type intervalOption struct{ v time.Duration }

func (o intervalOption) applySubscribe(c *callOptions) { c.interval = o.v }

// WithInterval sets the queue poll interval for Subscribe.
func WithInterval(d time.Duration) intervalOption { return intervalOption{d} }

// --- WithClientTimeout: Subscribe ---

type clientTimeoutOption struct{ v time.Duration }

func (o clientTimeoutOption) applySubscribe(c *callOptions) { c.clientTimeout = o.v }

// WithClientTimeout bounds the total Subscribe operation; exceeding it cancels
// the request and returns a *TimeoutError.
func WithClientTimeout(d time.Duration) clientTimeoutOption { return clientTimeoutOption{d} }

// --- OnEnqueue / OnQueueUpdate: Subscribe ---

type onEnqueueOption struct{ fn func(string) }

func (o onEnqueueOption) applySubscribe(c *callOptions) { c.onEnqueue = o.fn }

// OnEnqueue registers a callback invoked once with the request id after submission.
func OnEnqueue(fn func(requestID string)) onEnqueueOption { return onEnqueueOption{fn} }

type onQueueUpdateOption struct{ fn func(Status) }

func (o onQueueUpdateOption) applySubscribe(c *callOptions) { c.onQueueUpdate = o.fn }

// OnQueueUpdate registers a callback invoked on every status poll during Subscribe.
func OnQueueUpdate(fn func(Status)) onQueueUpdateOption { return onQueueUpdateOption{fn} }

// --- Upload options ---

type repositoryOption struct{ v string }

func (o repositoryOption) applyUpload(c *callOptions) { c.repository = o.v }

// WithRepository selects the primary upload backend ("fal_v3" or "fal").
func WithRepository(repo string) repositoryOption { return repositoryOption{repo} }

type fallbackRepoOption struct{ v []string }

func (o fallbackRepoOption) applyUpload(c *callOptions) {
	c.fallbackRepository = o.v
	c.fallbackSet = true
}

// WithFallbackRepository sets the ordered fallback backends tried when the primary
// upload fails. Calling it with no arguments disables the default "fal" fallback.
// When this option is not used, the chain defaults to ["fal_v3", "fal"], matching
// the Python client.
func WithFallbackRepository(repos ...string) fallbackRepoOption { return fallbackRepoOption{repos} }

type lifecycleOption struct{ v *StorageSettings }

func (o lifecycleOption) applyUpload(c *callOptions) { c.lifecycle = o.v }

// WithLifecycle sets the storage lifecycle/ACL of the uploaded object.
func WithLifecycle(s *StorageSettings) lifecycleOption { return lifecycleOption{s} }

// --- Realtime options ---

type jwtOption struct{ v bool }

func (o jwtOption) applyRealtime(c *callOptions) { c.useJWT = o.v; c.useJWTSet = true }

// WithJWT toggles JWT-in-URL auth for realtime connections (default true).
//
// Security note: with JWT enabled the token is placed in the WebSocket URL query
// string, which intermediaries may log. Prefer WithJWT(false) (Authorization
// header) for sensitive environments.
func WithJWT(enabled bool) jwtOption { return jwtOption{enabled} }

type maxBufferingOption struct{ v int }

func (o maxBufferingOption) applyRealtime(c *callOptions) { c.maxBuffering = o.v }

// WithMaxBuffering sets the server-side buffering window (1-60) for realtime.
func WithMaxBuffering(n int) maxBufferingOption { return maxBufferingOption{n} }

type tokenExpirationOption struct{ v int }

func (o tokenExpirationOption) applyRealtime(c *callOptions) { c.tokenExpiration = o.v }

// WithTokenExpiration sets the realtime JWT expiration in seconds.
func WithTokenExpiration(seconds int) tokenExpirationOption { return tokenExpirationOption{seconds} }

type encodeMessageOption struct{ fn func(any) ([]byte, error) }

func (o encodeMessageOption) applyRealtime(c *callOptions) { c.encodeMessage = o.fn }

// WithEncodeMessage overrides the realtime outbound message encoder (default msgpack).
func WithEncodeMessage(fn func(any) ([]byte, error)) encodeMessageOption {
	return encodeMessageOption{fn}
}

type decodeMessageOption struct{ fn func([]byte) (any, error) }

func (o decodeMessageOption) applyRealtime(c *callOptions) { c.decodeMessage = o.fn }

// WithDecodeMessage overrides the realtime inbound message decoder (default msgpack).
func WithDecodeMessage(fn func([]byte) (any, error)) decodeMessageOption {
	return decodeMessageOption{fn}
}
