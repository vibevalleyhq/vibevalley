package net

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/coder/websocket"
)

// WSMessageType mirrors websocket.MessageType (Text or Binary).
type WSMessageType = websocket.MessageType

const (
	WSMessageText   = websocket.MessageText
	WSMessageBinary = websocket.MessageBinary
)

// WSDialOptions configures outbound WebSocket dialing.
type WSDialOptions struct {
	Headers      http.Header
	Subprotocols []string
	HTTPClient   *http.Client
	ReadLimit    int64
}

// WSAcceptOptions configures inbound server WebSocket upgrades.
type WSAcceptOptions struct {
	Subprotocols       []string
	InsecureSkipVerify bool
	OriginPatterns     []string
	ReadLimit          int64
}

// WSConn wraps *websocket.Conn with context-aware typed helpers and clean close semantics.
type WSConn struct {
	raw *websocket.Conn
}

// DialWS opens an outbound WebSocket connection using github.com/coder/websocket.
func DialWS(ctx context.Context, rawURL string, opts *WSDialOptions) (*WSConn, *http.Response, error) {
	var cOpts *websocket.DialOptions
	var readLimit int64
	if opts != nil {
		cOpts = &websocket.DialOptions{
			HTTPHeader:   opts.Headers,
			Subprotocols: opts.Subprotocols,
			HTTPClient:   opts.HTTPClient,
		}
		readLimit = opts.ReadLimit
	}
	conn, resp, err := websocket.Dial(ctx, rawURL, cOpts)
	if err != nil {
		return nil, resp, err
	}
	if readLimit > 0 {
		conn.SetReadLimit(readLimit)
	}
	return &WSConn{raw: conn}, resp, nil
}

// AcceptWS upgrades an inbound HTTP request to a WebSocket connection.
func AcceptWS(w http.ResponseWriter, r *http.Request, opts *WSAcceptOptions) (*WSConn, error) {
	var cOpts *websocket.AcceptOptions
	var readLimit int64
	if opts != nil {
		cOpts = &websocket.AcceptOptions{
			Subprotocols:       opts.Subprotocols,
			InsecureSkipVerify: opts.InsecureSkipVerify,
			OriginPatterns:     opts.OriginPatterns,
		}
		readLimit = opts.ReadLimit
	}
	conn, err := websocket.Accept(w, r, cOpts)
	if err != nil {
		return nil, err
	}
	if readLimit > 0 {
		conn.SetReadLimit(readLimit)
	}
	return &WSConn{raw: conn}, nil
}

// Raw exposes the underlying *websocket.Conn for advanced control.
func (c *WSConn) Raw() *websocket.Conn { return c.raw }

// SetReadLimit sets the maximum message size in bytes.
func (c *WSConn) SetReadLimit(limit int64) { c.raw.SetReadLimit(limit) }

// Read reads one WebSocket frame (text or binary).
func (c *WSConn) Read(ctx context.Context) (WSMessageType, []byte, error) {
	return c.raw.Read(ctx)
}

// Write writes one WebSocket frame.
func (c *WSConn) Write(ctx context.Context, msgType WSMessageType, payload []byte) error {
	return c.raw.Write(ctx, msgType, payload)
}

// WriteText sends a UTF-8 text frame.
func (c *WSConn) WriteText(ctx context.Context, text string) error {
	return c.raw.Write(ctx, WSMessageText, []byte(text))
}

// WriteBinary sends a binary frame.
func (c *WSConn) WriteBinary(ctx context.Context, payload []byte) error {
	return c.raw.Write(ctx, WSMessageBinary, payload)
}

// WriteJSON marshals v and sends it as a text frame.
func (c *WSConn) WriteJSON(ctx context.Context, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.raw.Write(ctx, WSMessageText, data)
}

// ReadJSON reads the next frame and unmarshals it into v.
func (c *WSConn) ReadJSON(ctx context.Context, v any) error {
	_, data, err := c.raw.Read(ctx)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// Ping sends a ping frame and waits for pong within ctx.
func (c *WSConn) Ping(ctx context.Context) error {
	return c.raw.Ping(ctx)
}

// Close closes the WebSocket with the given status code and reason.
func (c *WSConn) Close(code websocket.StatusCode, reason string) error {
	return c.raw.Close(code, reason)
}

// CloseNormal performs a normal closure handshake (status 1000).
func (c *WSConn) CloseNormal(reason string) error {
	return c.raw.Close(websocket.StatusNormalClosure, reason)
}

// CloseNow forcefully terminates the connection without waiting for a close handshake.
func (c *WSConn) CloseNow() error {
	return c.raw.CloseNow()
}

// WSCloseStatus extracts the WebSocket close status code from err, or -1 if none.
func WSCloseStatus(err error) websocket.StatusCode {
	return websocket.CloseStatus(err)
}
