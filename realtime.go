package fal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"sync"

	"github.com/coder/websocket"
	"github.com/vmihailenco/msgpack/v5"
)

// RealtimeError is a structured error frame received over a realtime connection.
// It mirrors fal_client.RealtimeError.
type RealtimeError struct {
	Message string
	Reason  string
	Payload map[string]any
}

func (e *RealtimeError) Error() string {
	if e.Reason != "" {
		return "fal: realtime error: " + e.Message + ": " + e.Reason
	}
	return "fal: realtime error: " + e.Message
}

// RealtimeConnection is a bidirectional realtime connection to a fal app. Send
// is serialized by a write mutex, so it is safe to Send from one goroutine while
// Recv runs in another.
type RealtimeConnection struct {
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
func (rc *RealtimeConnection) Send(ctx context.Context, message any) error {
	b, err := rc.encode(message)
	if err != nil {
		return &Error{Message: "fal: encoding realtime message: " + err.Error()}
	}
	rc.writeMu.Lock()
	defer rc.writeMu.Unlock()
	if err := rc.conn.Write(ctx, websocket.MessageBinary, b); err != nil {
		return &Error{Message: "fal: writing realtime message: " + err.Error()}
	}
	return nil
}

// Recv reads and decodes the next message. A server error frame is returned as a
// *RealtimeError.
//
// Error frames are sent as text (JSON); application messages are binary (the
// configured codec, msgpack by default). The error-frame check is therefore
// gated on the WebSocket message type, so a binary payload that merely happens to
// be valid JSON is never misclassified as an error.
func (rc *RealtimeConnection) Recv(ctx context.Context) (any, error) {
	for {
		msgType, data, err := rc.conn.Read(ctx)
		if err != nil {
			return nil, &Error{Message: "fal: reading realtime message: " + err.Error()}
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
			return nil, &Error{Message: "fal: decoding realtime message: " + err.Error()}
		}
		return v, nil
	}
}

// Close closes the connection with a normal closure.
func (rc *RealtimeConnection) Close() error {
	return rc.conn.Close(websocket.StatusNormalClosure, "")
}

func parseRealtimeError(data []byte) (*RealtimeError, bool) {
	var env struct {
		Type   string `json:"type"`
		Error  string `json:"error"`
		Reason string `json:"reason"`
	}
	if json.Unmarshal(data, &env) != nil || env.Type != "x-fal-error" {
		return nil, false
	}
	var payload map[string]any
	_ = json.Unmarshal(data, &payload)
	return &RealtimeError{Message: env.Error, Reason: env.Reason, Payload: payload}, true
}

// isMetaFrame reports whether a text frame is an x-fal-message control frame,
// which the Python client skips silently.
func isMetaFrame(data []byte) bool {
	var env struct {
		Type string `json:"type"`
	}
	return json.Unmarshal(data, &env) == nil && env.Type == "x-fal-message"
}

// Realtime opens a realtime connection to an application. It mirrors
// fal_client.realtime / SyncClient.realtime. The default sub-path is "/realtime".
func (c *Client) Realtime(ctx context.Context, application string, opts ...RealtimeOption) (*RealtimeConnection, error) {
	o := newCallOptions()
	o.path = "/realtime"
	for _, opt := range opts {
		opt.applyRealtime(o)
	}
	conn, err := c.dialWS(ctx, application, o)
	if err != nil {
		return nil, err
	}
	enc := o.encodeMessage
	if enc == nil {
		enc = defaultEncodeMessage
	}
	dec := o.decodeMessage
	if dec == nil {
		dec = defaultDecodeMessage
	}
	return &RealtimeConnection{conn: conn, encode: enc, decode: dec}, nil
}

// WSConnect opens a raw WebSocket connection to an application. It mirrors
// fal_client.ws_connect and is the lower-level escape hatch behind Realtime; the
// default sub-path is empty.
func (c *Client) WSConnect(ctx context.Context, application string, opts ...RealtimeOption) (*websocket.Conn, error) {
	o := newCallOptions()
	for _, opt := range opts {
		opt.applyRealtime(o)
	}
	return c.dialWS(ctx, application, o)
}

func (c *Client) dialWS(ctx context.Context, application string, o *callOptions) (*websocket.Conn, error) {
	app, err := ParseAppID(application)
	if err != nil {
		return nil, err
	}
	wsURL := c.realtimeBase() + "/" + joinPath(app.pathSegments(), o.path)

	// max_buffering is validated and added to the query regardless of the auth
	// mode, mirroring the Python _build_runner_ws_url.
	q := url.Values{}
	if o.maxBuffering > 0 {
		if o.maxBuffering < 1 || o.maxBuffering > 60 {
			return nil, &Error{Message: "fal: max_buffering must be between 1 and 60 (inclusive)"}
		}
		q.Set("max_buffering", strconv.Itoa(o.maxBuffering))
	}

	dialOpts := &websocket.DialOptions{}
	useJWT := o.useJWT
	if !o.useJWTSet {
		useJWT = true
	}
	if useJWT {
		token, err := c.realtimeToken(ctx, app, o.tokenExpiration)
		if err != nil {
			return nil, err
		}
		q.Set("fal_jwt_token", token)
	} else {
		auth, err := c.authHeader(ctx)
		if err != nil {
			return nil, err
		}
		dialOpts.HTTPHeader = http.Header{"Authorization": {auth}}
	}
	if len(q) > 0 {
		wsURL += "?" + q.Encode()
	}

	conn, _, err := websocket.Dial(ctx, wsURL, dialOpts)
	if err != nil {
		return nil, &Error{Message: "fal: dialing realtime: " + err.Error()}
	}
	// Match the Python client's max_size=None: no limit on inbound message size
	// (realtime payloads such as images routinely exceed the 32 KiB default).
	conn.SetReadLimit(-1)
	return conn, nil
}

// realtimeToken fetches a short-lived JWT scoped to the application.
func (c *Client) realtimeToken(ctx context.Context, app AppID, expiration int) (string, error) {
	if expiration <= 0 {
		expiration = DefaultRealtimeTokenExpiration
	}
	body, _ := json.Marshal(map[string]any{
		"allowed_apps":     []string{app.Alias},
		"token_expiration": expiration,
	})
	req, err := c.newRequest(ctx, http.MethodPost, c.restBase+"/tokens/", body, nil)
	if err != nil {
		return "", err
	}
	resp, err := c.do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := readAll(resp)
	if err != nil {
		return "", err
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
	return "", &Error{Message: "fal: realtime token response had no token"}
}
