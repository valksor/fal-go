package fal

import (
	"context"
	"image"
	"iter"
	"sync"

	"github.com/coder/websocket"
)

// defaultClient is the lazily-initialized client backing the package-level
// functions. sync.OnceValue makes initialization race-free.
var defaultClient = sync.OnceValue(func() *Client { return New() })

// Default returns the shared package-level client used by the top-level
// functions (Run, Submit, Subscribe, ...).
func Default() *Client { return defaultClient() }

// Run calls Default().Run. It mirrors fal_client.run.
func Run(ctx context.Context, application string, arguments any, opts ...RunOption) (any, error) {
	return Default().Run(ctx, application, arguments, opts...)
}

// Submit calls Default().Submit. It mirrors fal_client.submit.
func Submit(ctx context.Context, application string, arguments any, opts ...SubmitOption) (*RequestHandle, error) {
	return Default().Submit(ctx, application, arguments, opts...)
}

// Subscribe calls Default().Subscribe. It mirrors fal_client.subscribe.
func Subscribe(ctx context.Context, application string, arguments any, opts ...SubscribeOption) (any, error) {
	return Default().Subscribe(ctx, application, arguments, opts...)
}

// Stream calls Default().Stream. It mirrors fal_client.stream.
func Stream(ctx context.Context, application string, arguments any, opts ...StreamOption) iter.Seq2[map[string]any, error] {
	return Default().Stream(ctx, application, arguments, opts...)
}

// StatusOf calls Default().Status. It mirrors fal_client.status (renamed to avoid
// colliding with the Status type).
func StatusOf(ctx context.Context, application, requestID string, withLogs bool) (Status, error) {
	return Default().Status(ctx, application, requestID, withLogs)
}

// Result calls Default().Result. It mirrors fal_client.result.
func Result(ctx context.Context, application, requestID string) (any, error) {
	return Default().Result(ctx, application, requestID)
}

// Cancel calls Default().Cancel. It mirrors fal_client.cancel.
func Cancel(ctx context.Context, application, requestID string) error {
	return Default().Cancel(ctx, application, requestID)
}

// GetHandle calls Default().GetHandle. It mirrors fal_client.get_handle.
//
// It takes no context because it performs no I/O — it only parses the
// application id and constructs the request URLs. The returned handle's methods
// take a context.
func GetHandle(application, requestID string) (*RequestHandle, error) {
	return Default().GetHandle(application, requestID)
}

// Upload calls Default().Upload. It mirrors fal_client.upload.
func Upload(ctx context.Context, data []byte, contentType, fileName string, opts ...UploadOption) (string, error) {
	return Default().Upload(ctx, data, contentType, fileName, opts...)
}

// UploadFile calls Default().UploadFile. It mirrors fal_client.upload_file.
func UploadFile(ctx context.Context, path string, opts ...UploadOption) (string, error) {
	return Default().UploadFile(ctx, path, opts...)
}

// UploadImage calls Default().UploadImage. It mirrors fal_client.upload_image.
//
// Pass FormatJPEG or FormatPNG for an explicit call; the zero value (empty
// ImageFormat) defaults to JPEG.
func UploadImage(ctx context.Context, img image.Image, format ImageFormat, opts ...UploadOption) (string, error) {
	return Default().UploadImage(ctx, img, format, opts...)
}

// Realtime calls Default().Realtime. It mirrors fal_client.realtime.
func Realtime(ctx context.Context, application string, opts ...RealtimeOption) (*RealtimeConnection, error) {
	return Default().Realtime(ctx, application, opts...)
}

// WSConnect calls Default().WSConnect. It mirrors fal_client.ws_connect.
func WSConnect(ctx context.Context, application string, opts ...RealtimeOption) (*websocket.Conn, error) {
	return Default().WSConnect(ctx, application, opts...)
}
