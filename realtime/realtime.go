// Package realtime implements bidirectional WebSocket connections to fal apps. It
// is surfaced through fal.Client (Realtime, WSConnect) and the matching
// package-level functions; Connection and Error are re-exported as
// fal.RealtimeConnection and fal.RealtimeError.
package realtime

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/coder/websocket"
	"github.com/vmihailenco/msgpack/v5"

	"github.com/valksor/fal-go/appid"
	"github.com/valksor/fal-go/errs"
	"github.com/valksor/fal-go/option"
	"github.com/valksor/fal-go/transport"
)

// Error is a structured error frame received over a realtime connection. It
// mirrors fal_client.RealtimeError and is re-exported as fal.RealtimeError.
type Error struct {
	Message string
	Reason  string
	Payload map[string]any
}

func (e *Error) Error() string {
	if e.Reason != "" {
		return "fal: realtime error: " + e.Message + ": " + e.Reason
	}

	return "fal: realtime error: " + e.Message
}

// Connection is a bidirectional realtime connection to a fal app. Send is
// serialized by a write mutex, so it is safe to Send from one goroutine while
// Recv runs in another. It is re-exported as fal.RealtimeConnection.
type Connection struct {
	conn    *websocket.Conn
	encode  func(any) ([]byte, error)
	decode  func([]byte) (any, error)
	writeMu sync.Mutex
}

func defaultEncodeMessage(v any) ([]byte, error) { return msgpack.Marshal(v) }

func defaultDecodeMessage(b []byte) (any, error) {
	var v any
	if err := msgpack.Unmarshal(b, &v); err != nil {
		return nil, err
	}

	return v, nil
}

// Send encodes and sends a message.
func (rc *Connection) Send(ctx context.Context, message any) error {
	b, err := rc.encode(message)
	if err != nil {
		return &errs.Error{Message: "fal: encoding realtime message: " + err.Error()}
	}
	rc.writeMu.Lock()
	defer rc.writeMu.Unlock()
	if err := rc.conn.Write(ctx, websocket.MessageBinary, b); err != nil {
		return &errs.Error{Message: "fal: writing realtime message: " + err.Error()}
	}

	return nil
}

// Recv reads and decodes the next message. A server error frame is returned as a
// *Error.
//
// Error frames are sent as text (JSON); application messages are binary (the
// configured codec, msgpack by default). The error-frame check is therefore
// gated on the WebSocket message type, so a binary payload that merely happens to
// be valid JSON is never misclassified as an error.
func (rc *Connection) Recv(ctx context.Context) (any, error) {
	for {
		msgType, data, err := rc.conn.Read(ctx)
		if err != nil {
			return nil, &errs.Error{Message: "fal: reading realtime message: " + err.Error()}
		}
		if msgType == websocket.MessageText {
			if rerr, ok := parseRealtimeError(data); ok {
				return nil, rerr
			}
			// Meta messages (x-fal-message) are skipped silently, mirroring the
			// Python client's _decode_realtime_message.
			if isMetaFrame(data) {
				continue
			}
		}
		v, err := rc.decode(data)
		if err != nil {
			return nil, &errs.Error{Message: "fal: decoding realtime message: " + err.Error()}
		}

		return v, nil
	}
}

// Close closes the connection with a normal closure.
func (rc *Connection) Close() error {
	return rc.conn.Close(websocket.StatusNormalClosure, "")
}

func parseRealtimeError(data []byte) (*Error, bool) {
	var env struct {
		Type   string `json:"type"`
		Error  string `json:"error"`
		Reason string `json:"reason"`
	}
	if json.Unmarshal(data, &env) != nil || env.Type != "x-fal-error" {
		return nil, false //nolint:nilerr // (*Error, false) signals 'not an error frame', not a failure to propagate
	}
	var payload map[string]any
	_ = json.Unmarshal(data, &payload)

	return &Error{Message: env.Error, Reason: env.Reason, Payload: payload}, true
}

// isMetaFrame reports whether a text frame is an x-fal-message control frame,
// which the Python client skips silently.
func isMetaFrame(data []byte) bool {
	var env struct {
		Type string `json:"type"`
	}

	return json.Unmarshal(data, &env) == nil && env.Type == "x-fal-message"
}

// realtimeBase returns the WebSocket base derived from the run host.
func realtimeBase(runBase string) string {
	if rest, ok := strings.CutPrefix(runBase, "https://"); ok {
		return "wss://" + rest
	}
	if rest, ok := strings.CutPrefix(runBase, "http://"); ok {
		return "ws://" + rest
	}

	return runBase
}

// Realtime opens a realtime connection to an application. It mirrors
// fal_client.realtime / SyncClient.realtime. The default sub-path is "/realtime".
func Realtime(ctx context.Context, core *transport.Core, application string, o *option.CallOptions) (*Connection, error) {
	if o.Path == "" {
		// Copy before defaulting so the caller's resolved options are not mutated.
		oc := *o
		oc.Path = "/realtime"
		o = &oc
	}
	conn, err := dialWS(ctx, core, application, o)
	if err != nil {
		return nil, err
	}
	enc := o.EncodeMessage
	if enc == nil {
		enc = defaultEncodeMessage
	}
	dec := o.DecodeMessage
	if dec == nil {
		dec = defaultDecodeMessage
	}

	return &Connection{conn: conn, encode: enc, decode: dec}, nil
}

// WSConnect opens a raw WebSocket connection to an application. It mirrors
// fal_client.ws_connect and is the lower-level escape hatch behind Realtime; the
// default sub-path is empty.
func WSConnect(ctx context.Context, core *transport.Core, application string, o *option.CallOptions) (*websocket.Conn, error) {
	return dialWS(ctx, core, application, o)
}

func dialWS(ctx context.Context, core *transport.Core, application string, o *option.CallOptions) (*websocket.Conn, error) {
	app, err := appid.Parse(application)
	if err != nil {
		return nil, err
	}
	wsURL := realtimeBase(core.RunBase) + "/" + appid.JoinPath(app.PathSegments(), o.Path)

	// max_buffering is validated and added to the query regardless of the auth
	// mode, mirroring the Python _build_runner_ws_url.
	q := url.Values{}
	if o.MaxBuffering > 0 {
		if o.MaxBuffering < 1 || o.MaxBuffering > 60 {
			return nil, &errs.Error{Message: "fal: max_buffering must be between 1 and 60 (inclusive)"}
		}
		q.Set("max_buffering", strconv.Itoa(o.MaxBuffering))
	}

	dialOpts := &websocket.DialOptions{}
	useJWT := o.UseJWT
	if !o.UseJWTSet {
		useJWT = true
	}
	if useJWT {
		token, err := realtimeToken(ctx, core, app, o.TokenExpiration)
		if err != nil {
			return nil, err
		}
		q.Set("fal_jwt_token", token)
	} else {
		authHdr, err := core.Auth.AuthHeader(ctx)
		if err != nil {
			return nil, err
		}
		dialOpts.HTTPHeader = http.Header{"Authorization": {authHdr}}
	}
	if len(q) > 0 {
		wsURL += "?" + q.Encode()
	}

	conn, _, err := websocket.Dial(ctx, wsURL, dialOpts) //nolint:bodyclose // websocket.Dial handshake response has no separately-closable body
	if err != nil {
		return nil, &errs.Error{Message: "fal: dialing realtime: " + err.Error()}
	}
	// Match the Python client's max_size=None: no limit on inbound message size
	// (realtime payloads such as images routinely exceed the 32 KiB default).
	conn.SetReadLimit(-1)

	return conn, nil
}

// realtimeToken fetches a short-lived JWT scoped to the application.
func realtimeToken(ctx context.Context, core *transport.Core, app appid.AppID, expiration int) (string, error) {
	if expiration <= 0 {
		expiration = option.DefaultRealtimeTokenExpiration
	}
	body, err := json.Marshal(map[string]any{
		"allowed_apps":     []string{app.Alias},
		"token_expiration": expiration,
	})
	if err != nil {
		return "", err
	}
	req, err := core.NewRequest(ctx, http.MethodPost, core.RestBase+"/tokens/", body, nil)
	if err != nil {
		return "", err
	}
	resp, err := core.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", &errs.Error{Message: "fal: reading response: " + err.Error()}
	}
	// Response may be a bare JSON string or an object with a "token" (or, as a
	// fallback, "detail") field, mirroring the Python _parse_token_response.
	var s string
	if json.Unmarshal(data, &s) == nil && s != "" {
		return s, nil
	}
	var obj struct {
		Token  string `json:"token"`
		Detail string `json:"detail"`
	}
	if json.Unmarshal(data, &obj) == nil {
		if obj.Token != "" {
			return obj.Token, nil
		}
		if obj.Detail != "" {
			return obj.Detail, nil
		}
	}

	return "", &errs.Error{Message: "fal: realtime token response had no token"}
}
