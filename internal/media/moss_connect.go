package media

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	connectTimeout   = 20 * time.Second
	sendTimeout      = 5 * time.Second
	wsReadLimitBytes = 4 * 1024 * 1024
)

// ClosedKind classifies MOSS Live WebSocket close conditions.
type ClosedKind int

const (
	// ClosedRefused (1008): first frame was not attach_session or a session option was invalid.
	ClosedRefused ClosedKind = iota
	// ClosedRetryLater (1013): sessions are full or server is draining; reconnect with backoff.
	ClosedRetryLater
	// ClosedOther carries any other RFC 6455 close code and reason.
	ClosedOther
	// ClosedDropped indicates the connection ended without a close frame.
	ClosedDropped
)

// Closed describes how a MOSS Live WebSocket closed.
type Closed struct {
	Kind   ClosedKind
	Code   uint16
	Reason string
}

// IntoError returns a user-facing error message if the close was abnormal, or ("", false) for a clean close.
func (c Closed) IntoError(isLive bool) (string, bool) {
	switch c.Kind {
	case ClosedRefused:
		return fmt.Sprintf("MOSS refused the session: %s", c.Reason), true
	case ClosedRetryLater:
		return fmt.Sprintf("MOSS Live is busy, try again later: %s", c.Reason), true
	case ClosedOther:
		if c.Code != 1000 && c.Code != 1001 {
			return fmt.Sprintf("MOSS Live closed (%d): %s", c.Code, c.Reason), true
		}
		return "", false
	case ClosedDropped:
		if !isLive {
			return "MOSS closed the connection during setup", true
		}
		return "", false
	default:
		return "", false
	}
}

func closedFromWSError(err error) (Closed, bool) {
	if ce, ok := errors.AsType[websocket.CloseError](err); ok {
		switch uint16(ce.Code) {
		case 1008:
			return Closed{Kind: ClosedRefused, Code: 1008, Reason: ce.Reason}, true
		case 1013:
			return Closed{Kind: ClosedRetryLater, Code: 1013, Reason: ce.Reason}, true
		default:
			return Closed{Kind: ClosedOther, Code: uint16(ce.Code), Reason: ce.Reason}, true
		}
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) {
		return Closed{Kind: ClosedDropped}, true
	}
	return Closed{}, false
}

// IncomingKind classifies frames read from LiveReader.
type IncomingKind int

const (
	IncomingText IncomingKind = iota
	IncomingAudio
	IncomingClosed
)

// Incoming is a decoded frame or close notification from LiveReader.Recv.
type Incoming struct {
	Kind   IncomingKind
	Text   string
	Audio  []byte
	Closed Closed
}

// LiveWriter sends text and binary frames over a MOSS Live WebSocket.
type LiveWriter struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

// LiveReader receives text, audio, and close notifications from a MOSS Live WebSocket.
type LiveReader struct {
	conn *websocket.Conn
}

// Connect opens rawURL with apiKey in the Authorization Bearer header (never in the query).
func Connect(ctx context.Context, rawURL string, apiKey string) (*LiveWriter, *LiveReader, error) {
	if _, err := url.ParseRequestURI(rawURL); err != nil {
		return nil, nil, NewNetworkError(fmt.Sprintf("invalid MOSS Live address: %v", err), err)
	}
	if strings.ContainsAny(apiKey, "\r\n") {
		return nil, nil, NewNetworkError("the MOSS key is not a valid header value", nil)
	}
	dialCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()

	hdr := make(http.Header)
	hdr.Set("Authorization", mossBearerAuth(apiKey))
	conn, resp, err := websocket.Dial(dialCtx, rawURL, &websocket.DialOptions{
		HTTPHeader: hdr,
	})
	if err != nil {
		if resp != nil && resp.StatusCode != 0 && resp.StatusCode != http.StatusSwitchingProtocols {
			var body []byte
			if resp.Body != nil {
				body, _ = io.ReadAll(io.LimitReader(resp.Body, 64*1024))
				_ = resp.Body.Close()
			}
			return nil, nil, NewAPIError(MossApiErrorFromResponse(resp.StatusCode, body))
		}
		if ctx.Err() == context.Canceled {
			return nil, nil, NewCancelledError()
		}
		if errors.Is(err, context.DeadlineExceeded) || dialCtx.Err() == context.DeadlineExceeded {
			return nil, nil, NewTimeoutError()
		}
		return nil, nil, NewNetworkError(fmt.Sprintf("MOSS Live connection failed: %v", err), err)
	}
	conn.SetReadLimit(wsReadLimitBytes)
	return &LiveWriter{conn: conn}, &LiveReader{conn: conn}, nil
}

// Send writes one LiveFrame JSON text payload with a bounded send timeout.
func (w *LiveWriter) Send(ctx context.Context, frame LiveFrame) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	sendCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	if err := w.conn.Write(sendCtx, websocket.MessageText, []byte(frame.ToJSON())); err != nil {
		if errors.Is(err, context.DeadlineExceeded) || sendCtx.Err() == context.DeadlineExceeded {
			return NewTimeoutError()
		}
		return NewNetworkError(fmt.Sprintf("MOSS Live send failed: %v", err), err)
	}
	return nil
}

// SendBinary writes one tagged uplink binary frame (e.g. from Session.PushMic).
func (w *LiveWriter) SendBinary(ctx context.Context, payload []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	sendCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	if err := w.conn.Write(sendCtx, websocket.MessageBinary, payload); err != nil {
		if errors.Is(err, context.DeadlineExceeded) || sendCtx.Err() == context.DeadlineExceeded {
			return NewTimeoutError()
		}
		return NewNetworkError(fmt.Sprintf("MOSS Live send failed: %v", err), err)
	}
	return nil
}

// Close sends a normal close frame and closes the socket.
func (w *LiveWriter) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = w.conn.Close(websocket.StatusNormalClosure, "")
}

// Recv waits for the next text, binary audio, or close notification.
func (r *LiveReader) Recv(ctx context.Context) (Incoming, error) {
	msgType, data, err := r.conn.Read(ctx)
	if err != nil {
		if closed, ok := closedFromWSError(err); ok {
			return Incoming{Kind: IncomingClosed, Closed: closed}, nil
		}
		if ctx.Err() == context.Canceled {
			return Incoming{}, NewCancelledError()
		}
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() == context.DeadlineExceeded {
			return Incoming{}, NewTimeoutError()
		}
		return Incoming{}, NewNetworkError(fmt.Sprintf("MOSS Live connection failed: %v", err), err)
	}
	switch msgType {
	case websocket.MessageText:
		return Incoming{Kind: IncomingText, Text: string(data)}, nil
	case websocket.MessageBinary:
		return Incoming{Kind: IncomingAudio, Audio: data}, nil
	default:
		return Incoming{Kind: IncomingAudio, Audio: data}, nil
	}
}

// BuildConnectURL validates and assembles a MOSS Live WebSocket URL
// (`wss://` or loopback `ws://`, no credentials/query/fragment).
func BuildConnectURL(rawURL, model, user string) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" {
		return "", NewLiveError(LiveErrPublicWssURLRequired)
	}
	host := strings.ToLower(parsed.Hostname())
	isLoopbackWS := parsed.Scheme == "ws" && (host == "localhost" || host == "127.0.0.1" || host == "::1")
	if (parsed.Scheme != "wss" && !isLoopbackWS) ||
		parsed.User != nil ||
		parsed.RawQuery != "" ||
		parsed.ForceQuery ||
		parsed.Fragment != "" ||
		strings.Contains(rawURL, "#") {
		return "", NewLiveError(LiveErrPublicWssURLRequired)
	}
	var pairs []string
	if model != "" {
		pairs = append(pairs, "model="+url.QueryEscape(model))
	}
	if user != "" {
		pairs = append(pairs, "user="+url.QueryEscape(user))
	}
	if len(pairs) > 0 {
		parsed.RawQuery = strings.Join(pairs, "&")
	}
	return parsed.String(), nil
}
