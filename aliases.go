package fal

import (
	"image"

	"github.com/valksor/fal-go/appid"
	"github.com/valksor/fal-go/encode"
	"github.com/valksor/fal-go/errs"
	"github.com/valksor/fal-go/option"
	"github.com/valksor/fal-go/queue"
	"github.com/valksor/fal-go/realtime"
	"github.com/valksor/fal-go/status"
	"github.com/valksor/fal-go/storage"
)

// This file holds the type aliases, constant re-exports, and functional-option
// bindings that keep the flat fal.* surface (and the import path
// github.com/valksor/fal-go) unchanged after the move to sub-packages. Type
// aliases preserve identity, so errors.As / type switches against fal.HTTPError,
// fal.Queued, etc. still match values produced inside the subpackages.
//
// Note: the package-level delegating *functions* (Run, Submit, Subscribe, ...)
// live in funcs.go, and As lives in decode.go — this file is not the complete
// list of the public surface.

// Error types (see package errs).
type (
	Error                   = errs.Error
	HTTPError               = errs.HTTPError
	TimeoutError            = errs.TimeoutError
	MissingCredentialsError = errs.MissingCredentialsError
)

// Application identifier (see package appid).
type AppID = appid.AppID

// ParseAppID parses an endpoint id such as "fal-ai/fast-sdxl". See appid.Parse.
func ParseAppID(endpoint string) (AppID, error) { return appid.Parse(endpoint) }

// Status types (see package status).
type (
	Status     = status.Status
	Queued     = status.Queued
	InProgress = status.InProgress
	Completed  = status.Completed
)

// Storage configuration (see package storage).
type (
	ObjectExpiration   = storage.ObjectExpiration
	StorageACLDecision = storage.ACLDecision
	StorageACLRule     = storage.ACLRule
	StorageACL         = storage.ACL
	StorageSettings    = storage.Settings
)

const (
	ExpireNever     = storage.ExpireNever
	ExpireImmediate = storage.ExpireImmediate
	Expire1h        = storage.Expire1h
	Expire1d        = storage.Expire1d
	Expire7d        = storage.Expire7d
	Expire30d       = storage.Expire30d
	Expire1y        = storage.Expire1y

	ACLHide   = storage.ACLHide
	ACLForbid = storage.ACLForbid
	ACLAllow  = storage.ACLAllow
)

// Image encoding (see package encode). ImageFormat lives in encode because both
// EncodeImage and UploadImage take it.
type ImageFormat = encode.ImageFormat

const (
	FormatJPEG = encode.FormatJPEG
	FormatPNG  = encode.FormatPNG
)

// Encode returns a base64 data URI for the given bytes. See encode.Encode.
func Encode(data []byte, contentType string) string { return encode.Encode(data, contentType) }

// EncodeFile reads a file and returns a base64 data URI. See encode.EncodeFile.
func EncodeFile(path string) (string, error) { return encode.EncodeFile(path) }

// EncodeImage encodes an image and returns a base64 data URI. See encode.EncodeImage.
func EncodeImage(img image.Image, format ImageFormat) (string, error) {
	return encode.EncodeImage(img, format)
}

// Queue and realtime types (see packages queue and realtime).
type (
	RequestHandle      = queue.Handle
	RealtimeConnection = realtime.Connection
	RealtimeError      = realtime.Error
)

// Per-method option interfaces (see package option).
type (
	RunOption       = option.RunOption
	SubmitOption    = option.SubmitOption
	SubscribeOption = option.SubscribeOption
	StreamOption    = option.StreamOption
	UploadOption    = option.UploadOption
	RealtimeOption  = option.RealtimeOption
)

// Defaults and priority values (see package option).
const (
	DefaultPollInterval            = option.DefaultPollInterval
	DefaultRealtimeTokenExpiration = option.DefaultRealtimeTokenExpiration
	PriorityNormal                 = option.PriorityNormal
	PriorityLow                    = option.PriorityLow
)

// Functional options, re-exported from package option so callers use them as
// fal.WithPath, fal.WithLogs, etc. They are var bindings (not wrapper functions)
// because several options satisfy more than one per-method interface, which a
// single wrapper return type could not preserve. Each carries its own doc
// comment so it documents under fal.* on pkg.go.dev; see package option for the
// canonical definitions.
var (
	// WithPath sets the sub-path appended to the application endpoint
	// (Run/Submit/Subscribe/Stream/Realtime).
	WithPath = option.WithPath
	// WithHint sets the X-Fal-Runner-Hint header (Run/Submit/Subscribe).
	WithHint = option.WithHint
	// WithHeaders sets extra request headers (Run/Submit/Subscribe/Stream).
	WithHeaders = option.WithHeaders
	// WithMethod sets the HTTP method for Run (default POST; GET sends no body).
	WithMethod = option.WithMethod
	// WithStartTimeout sets the server-side queue wait limit (Run/Submit/Subscribe).
	WithStartTimeout = option.WithStartTimeout
	// WithTimeout sets the client-side HTTP timeout for a single call (Run/Stream).
	WithTimeout = option.WithTimeout
	// WithPriority sets the X-Fal-Queue-Priority header (Submit/Subscribe).
	WithPriority = option.WithPriority
	// WithWebhookURL registers a fal_webhook callback URL on Submit.
	WithWebhookURL = option.WithWebhookURL
	// WithLogs requests logs in status updates during Subscribe.
	WithLogs = option.WithLogs
	// WithInterval sets the queue poll interval for Subscribe.
	WithInterval = option.WithInterval
	// WithClientTimeout bounds the total Subscribe operation (returns *TimeoutError).
	WithClientTimeout = option.WithClientTimeout
	// OnEnqueue registers a callback invoked once with the request id (Subscribe).
	OnEnqueue = option.OnEnqueue
	// OnQueueUpdate registers a callback invoked on every status poll (Subscribe).
	OnQueueUpdate = option.OnQueueUpdate
	// WithRepository selects the primary upload backend ("fal_v3" or "fal").
	WithRepository = option.WithRepository
	// WithFallbackRepository sets the ordered upload fallback backends; no args disables the default.
	WithFallbackRepository = option.WithFallbackRepository
	// WithLifecycle sets the storage lifecycle/ACL of the uploaded object.
	WithLifecycle = option.WithLifecycle
	// WithJWT toggles JWT-in-URL auth for realtime connections (default true).
	WithJWT = option.WithJWT
	// WithMaxBuffering sets the server-side realtime buffering window (1-60).
	WithMaxBuffering = option.WithMaxBuffering
	// WithTokenExpiration sets the realtime JWT expiration in seconds.
	WithTokenExpiration = option.WithTokenExpiration
	// WithEncodeMessage overrides the realtime outbound message encoder (default msgpack).
	WithEncodeMessage = option.WithEncodeMessage
	// WithDecodeMessage overrides the realtime inbound message decoder (default msgpack).
	WithDecodeMessage = option.WithDecodeMessage
)
