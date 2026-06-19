package fal

import (
	"context"
	"image"
	"iter"

	"github.com/coder/websocket"

	"github.com/valksor/fal-go/option"
	"github.com/valksor/fal-go/queue"
	"github.com/valksor/fal-go/realtime"
	"github.com/valksor/fal-go/run"
	"github.com/valksor/fal-go/stream"
	"github.com/valksor/fal-go/upload"
)

// The Client methods are thin delegations: each resolves its options into a
// *option.CallOptions and calls the feature package with the shared transport
// core. The method surface is flat, matching the Python client.

// Run executes an application synchronously and returns its result. It mirrors
// fal_client.run / SyncClient.run.
func (c *Client) Run(ctx context.Context, application string, arguments any, opts ...RunOption) (any, error) {
	return run.Run(ctx, c.core, application, arguments, option.ResolveRun(opts...))
}

// Submit enqueues a request and returns a handle to poll it. It mirrors
// fal_client.submit / SyncClient.submit.
func (c *Client) Submit(ctx context.Context, application string, arguments any, opts ...SubmitOption) (*RequestHandle, error) {
	return queue.Submit(ctx, c.core, application, arguments, option.ResolveSubmit(opts...))
}

// Subscribe submits a request and polls until completion, returning the result.
// It mirrors fal_client.subscribe / SyncClient.subscribe.
func (c *Client) Subscribe(ctx context.Context, application string, arguments any, opts ...SubscribeOption) (any, error) {
	return queue.Subscribe(ctx, c.core, application, arguments, option.ResolveSubscribe(opts...))
}

// Stream opens a Server-Sent Events stream and yields each decoded JSON event.
// It mirrors fal_client.stream / SyncClient.stream.
func (c *Client) Stream(ctx context.Context, application string, arguments any, opts ...StreamOption) iter.Seq2[map[string]any, error] {
	return stream.Stream(ctx, c.core, application, arguments, option.ResolveStream(opts...))
}

// GetHandle reconstructs a handle from an application id and request id. It
// mirrors SyncClient.get_handle.
func (c *Client) GetHandle(application, requestID string) (*RequestHandle, error) {
	return queue.GetHandle(c.core, application, requestID)
}

// Status fetches the status of a request by id. It mirrors fal_client.status.
func (c *Client) Status(ctx context.Context, application, requestID string, withLogs bool) (Status, error) {
	return queue.Status(ctx, c.core, application, requestID, withLogs)
}

// Result polls a request by id until completion and returns its result. It
// mirrors fal_client.result.
func (c *Client) Result(ctx context.Context, application, requestID string) (any, error) {
	return queue.Result(ctx, c.core, application, requestID)
}

// Cancel cancels a request by id. It mirrors fal_client.cancel.
func (c *Client) Cancel(ctx context.Context, application, requestID string) error {
	return queue.Cancel(ctx, c.core, application, requestID)
}

// Upload uploads raw data and returns its public URL. It mirrors
// fal_client.upload / SyncClient.upload.
func (c *Client) Upload(ctx context.Context, data []byte, contentType, fileName string, opts ...UploadOption) (string, error) {
	return upload.Upload(ctx, c.core, data, contentType, fileName, option.ResolveUpload(opts...))
}

// UploadFile uploads a local file and returns its public URL. It mirrors
// fal_client.upload_file.
func (c *Client) UploadFile(ctx context.Context, path string, opts ...UploadOption) (string, error) {
	return upload.UploadFile(ctx, c.core, path, option.ResolveUpload(opts...))
}

// UploadImage encodes an image and uploads it. It mirrors fal_client.upload_image.
func (c *Client) UploadImage(ctx context.Context, img image.Image, format ImageFormat, opts ...UploadOption) (string, error) {
	return upload.UploadImage(ctx, c.core, img, format, option.ResolveUpload(opts...))
}

// Realtime opens a realtime connection to an application. It mirrors
// fal_client.realtime / SyncClient.realtime.
func (c *Client) Realtime(ctx context.Context, application string, opts ...RealtimeOption) (*RealtimeConnection, error) {
	return realtime.Realtime(ctx, c.core, application, option.ResolveRealtime(opts...))
}

// WSConnect opens a raw WebSocket connection to an application. It mirrors
// fal_client.ws_connect.
func (c *Client) WSConnect(ctx context.Context, application string, opts ...RealtimeOption) (*websocket.Conn, error) {
	return realtime.WSConnect(ctx, c.core, application, option.ResolveRealtime(opts...))
}
