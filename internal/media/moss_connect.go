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
type closedKind int

const (
	// ClosedRefused (1008): first frame was not attach_session or a session option was invalid.
	closedRefused closedKind = iota
	// ClosedRetryLater (1013): sessions are full or server is draining; reconnect with backoff.
	closedRetryLater
	// ClosedOther carries any other RFC 6455 close code and reason.
	closedOther
	// ClosedDropped indicates the connection ended without a close frame.
	closedDropped
)

// Closed describes how a MOSS Live WebSocket closed.
type intClosed struct {
	Kind   closedKind
	Code   uint16
	Reason string
}

// IntoError returns a user-facing error message if the close was abnormal, or ("", false) for a clean close.
func (c intClosed) IntoError(isLive bool) (string, bool) {
	switch c.Kind {
	case closedRefused:
		return fmt.Sprintf("MOSS refused the session: %s", c.Reason), true
	case closedRetryLater:
		return fmt.Sprintf("MOSS Live is busy, try again later: %s", c.Reason), true
	case closedOther:
		if c.Code != 1000 && c.Code != 1001 {
			return fmt.Sprintf("MOSS Live closed (%d): %s", c.Code, c.Reason), true
		}
		return "", false
	case closedDropped:
		if !isLive {
			return "MOSS closed the connection during setup", true
		}
		return "", false
	default:
		return "", false
	}
}

func closedFromWSError(err error) (intClosed, bool) {
	if ce, ok := errors.AsType[websocket.CloseError](err); ok {
		switch uint16(ce.Code) {
		case 1008:
			return intClosed{Kind: closedRefused, Code: 1008, Reason: ce.Reason}, true
		case 1013:
			return intClosed{Kind: closedRetryLater, Code: 1013, Reason: ce.Reason}, true
		default:
			return intClosed{Kind: closedOther, Code: uint16(ce.Code), Reason: ce.Reason}, true
		}
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) {
		return intClosed{Kind: closedDropped}, true
	}
	return intClosed{}, false
}

// IncomingKind classifies frames read from LiveReader.
type incomingKind int

const (
	incomingText incomingKind = iota
	incomingAudio
	incomingClosed
)

// Incoming is a decoded frame or close notification from LiveReader.Recv.
type incoming struct {
	Kind   incomingKind
	Text   string
	Audio  []byte
	Closed intClosed
}

// LiveWriter sends text and binary frames over a MOSS Live WebSocket.
type liveWriter struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

// LiveReader receives text, audio, and close notifications from a MOSS Live WebSocket.
type liveReader struct {
	conn *websocket.Conn
}

// Connect opens rawURL with apiKey in the Authorization Bearer header (never in the query).
func connect(ctx context.Context, rawURL string, apiKey string) (*liveWriter, *liveReader, error) {
	if _, err := url.ParseRequestURI(rawURL); err != nil {
		return nil, nil, newNetworkError(fmt.Sprintf("invalid MOSS Live address: %v", err), err)
	}
	if strings.ContainsAny(apiKey, "\r\n") {
		return nil, nil, newNetworkError("the MOSS key is not a valid header value", nil)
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
			return nil, nil, newAPIError(mossApiErrorFromResponse(resp.StatusCode, body))
		}
		if ctx.Err() == context.Canceled {
			return nil, nil, newCancelledError()
		}
		if errors.Is(err, context.DeadlineExceeded) || dialCtx.Err() == context.DeadlineExceeded {
			return nil, nil, newTimeoutError()
		}
		return nil, nil, newNetworkError(fmt.Sprintf("MOSS Live connection failed: %v", err), err)
	}
	conn.SetReadLimit(wsReadLimitBytes)
	return &liveWriter{conn: conn}, &liveReader{conn: conn}, nil
}

// Send writes one LiveFrame JSON text payload with a bounded send timeout.
func (w *liveWriter) Send(ctx context.Context, frame liveFrame) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	sendCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	if err := w.conn.Write(sendCtx, websocket.MessageText, []byte(frame.ToJSON())); err != nil {
		if errors.Is(err, context.DeadlineExceeded) || sendCtx.Err() == context.DeadlineExceeded {
			return newTimeoutError()
		}
		return newNetworkError(fmt.Sprintf("MOSS Live send failed: %v", err), err)
	}
	return nil
}

// SendBinary writes one tagged uplink binary frame (e.g. from Session.PushMic).
func (w *liveWriter) SendBinary(ctx context.Context, payload []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	sendCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	if err := w.conn.Write(sendCtx, websocket.MessageBinary, payload); err != nil {
		if errors.Is(err, context.DeadlineExceeded) || sendCtx.Err() == context.DeadlineExceeded {
			return newTimeoutError()
		}
		return newNetworkError(fmt.Sprintf("MOSS Live send failed: %v", err), err)
	}
	return nil
}

// Close sends a normal close frame and closes the socket.
func (w *liveWriter) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = w.conn.Close(websocket.StatusNormalClosure, "")
}

// Recv waits for the next text, binary audio, or close notification.
func (r *liveReader) Recv(ctx context.Context) (incoming, error) {
	msgType, data, err := r.conn.Read(ctx)
	if err != nil {
		if closed, ok := closedFromWSError(err); ok {
			return incoming{Kind: incomingClosed, Closed: closed}, nil
		}
		if ctx.Err() == context.Canceled {
			return incoming{}, newCancelledError()
		}
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() == context.DeadlineExceeded {
			return incoming{}, newTimeoutError()
		}
		return incoming{}, newNetworkError(fmt.Sprintf("MOSS Live connection failed: %v", err), err)
	}
	switch msgType {
	case websocket.MessageText:
		return incoming{Kind: incomingText, Text: string(data)}, nil
	case websocket.MessageBinary:
		return incoming{Kind: incomingAudio, Audio: data}, nil
	default:
		return incoming{Kind: incomingAudio, Audio: data}, nil
	}
}

// BuildConnectURL validates and assembles a MOSS Live WebSocket URL
// (`wss://` or loopback `ws://`, no credentials/query/fragment).
func buildConnectURL(rawURL, model, user string) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" {
		return "", newLiveError(liveErrPublicWssURLRequired)
	}
	host := strings.ToLower(parsed.Hostname())
	isLoopbackWS := parsed.Scheme == "ws" && (host == "localhost" || host == "127.0.0.1" || host == "::1")
	if (parsed.Scheme != "wss" && !isLoopbackWS) ||
		parsed.User != nil ||
		parsed.RawQuery != "" ||
		parsed.ForceQuery ||
		parsed.Fragment != "" ||
		strings.Contains(rawURL, "#") {
		return "", newLiveError(liveErrPublicWssURLRequired)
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
