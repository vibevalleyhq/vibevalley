package moss

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"vibevalley.dev/vibevalley/pkg/core"
)

const (
	connectTimeout                  = 20 * time.Second
	defaultDelegationConnectTimeout = 15 * time.Second
	sendTimeout                     = 5 * time.Second
	wsReadLimitBytes                = 4 * 1024 * 1024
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
	hdr.Set("Authorization", "Bearer "+apiKey)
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

// SendBinary writes one tagged uplink binary frame (e.g. from Session.PushMic or EncodeVideoFrame).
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

// Close sends a normal close frame (best-effort within 500ms) and closes the socket.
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

// ConnectOptions configures ConnectLive for client delegation over MOSS Live.
type ConnectOptions struct {
	URL            string
	APIKey         string
	Model          string
	User           string
	SessionID      string
	MemoryScope    *MemoryScope
	ConnectTimeout time.Duration
	Runner         RunnerOptions
}

// NewConnectOptions constructs ConnectOptions with documented defaults.
func NewConnectOptions(rawURL, apiKey string, runner RunnerOptions) ConnectOptions {
	return ConnectOptions{
		URL:            rawURL,
		APIKey:         apiKey,
		ConnectTimeout: defaultDelegationConnectTimeout,
		Runner:         runner,
	}
}

func (o ConnectOptions) WithModel(model string) ConnectOptions {
	o.Model = model
	return o
}

func (o ConnectOptions) WithUser(user string) ConnectOptions {
	o.User = user
	return o
}

func (o ConnectOptions) WithSessionID(sessionID string) ConnectOptions {
	o.SessionID = sessionID
	return o
}

func (o ConnectOptions) WithMemoryScope(scope MemoryScope) ConnectOptions {
	s := scope
	o.MemoryScope = &s
	return o
}

func (o ConnectOptions) WithConnectTimeout(d time.Duration) ConnectOptions {
	o.ConnectTimeout = d
	return o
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

func validateAPIKey(key string) error {
	if key == "" || strings.ContainsAny(key, "\r\n") {
		return NewLiveError(LiveErrAPIKeyRequired)
	}
	return nil
}

type socketWriteKind int

const (
	socketWriteText socketWriteKind = iota
	socketWriteBinary
	socketWriteClose
)

type socketWrite struct {
	kind   socketWriteKind
	text   string
	binary []byte
	reply  chan error
}

// SocketSender is a thread-safe handle for sending voice, media, or control frames
// over a shared MOSS Live WebSocket.
type SocketSender struct {
	mu     sync.Mutex
	queue  []socketWrite
	notify chan struct{}
	closed bool
}

func newSocketSender() *SocketSender {
	return &SocketSender{
		notify: make(chan struct{}, 1),
	}
}

func (s *SocketSender) enqueue(w socketWrite) bool {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return false
	}
	s.queue = append(s.queue, w)
	s.mu.Unlock()
	select {
	case s.notify <- struct{}{}:
	default:
	}
	return true
}

func (s *SocketSender) markClosed() {
	s.mu.Lock()
	s.closed = true
	pending := s.queue
	s.queue = nil
	s.mu.Unlock()
	for _, w := range pending {
		if w.reply != nil {
			w.reply <- NewLiveError(LiveErrConnectionClosed)
		}
	}
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

// SendText sends a JSON text frame over the shared socket.
func (s *SocketSender) SendText(ctx context.Context, payload string) error {
	reply := make(chan error, 1)
	if !s.enqueue(socketWrite{kind: socketWriteText, text: payload, reply: reply}) {
		return NewLiveError(LiveErrConnectionClosed)
	}
	select {
	case err := <-reply:
		return err
	case <-ctx.Done():
		return NewLiveErrorWithDetail(LiveErrSendFailed, ctx.Err().Error())
	}
}

// SendBinary sends a binary frame over the shared socket.
func (s *SocketSender) SendBinary(ctx context.Context, payload []byte) error {
	reply := make(chan error, 1)
	cp := append([]byte(nil), payload...)
	if !s.enqueue(socketWrite{kind: socketWriteBinary, binary: cp, reply: reply}) {
		return NewLiveError(LiveErrConnectionClosed)
	}
	select {
	case err := <-reply:
		return err
	case <-ctx.Done():
		return NewLiveErrorWithDetail(LiveErrSendFailed, ctx.Err().Error())
	}
}

// SendFrame serializes and sends a typed OutboundFrame.
func (s *SocketSender) SendFrame(ctx context.Context, frame OutboundFrame) error {
	return s.SendText(ctx, frame.ToJSON())
}

// CloseSocket requests an orderly WebSocket close through the writer loop.
func (s *SocketSender) CloseSocket(ctx context.Context) {
	reply := make(chan error, 1)
	if !s.enqueue(socketWrite{kind: socketWriteClose, reply: reply}) {
		return
	}
	select {
	case err := <-reply:
		if err != nil {
			slog.Debug("moss socket writer reported error on close", "error", err)
		}
	case <-ctx.Done():
	}
}

// PassthroughKind identifies the kind of a non-delegation PassthroughFrame.
type PassthroughKind int

const (
	PassthroughText PassthroughKind = iota
	PassthroughBinary
	PassthroughClosed
)

// PassthroughFrame carries non-delegation frames (audio, video, transcripts, foreground tools)
// sharing the same MOSS Live WebSocket.
type PassthroughFrame struct {
	Kind   PassthroughKind
	Text   string
	Binary []byte
	Closed *Closed
}

// AttachedDelegation holds a live WebSocket attached to a DelegationBridge,
// exposing shared send and passthrough receive channels.
type AttachedDelegation struct {
	Bridge      *DelegationBridge
	Sender      *SocketSender
	Passthrough <-chan PassthroughFrame

	conn       *websocket.Conn
	pumpCtx    context.Context
	pumpCancel context.CancelFunc
	tg         *core.TaskGroup
	wg         sync.WaitGroup
}

// CloseBridge stops the reader pump and closes the DelegationBridge.
func (a *AttachedDelegation) CloseBridge(ctx context.Context) error {
	a.pumpCancel()
	return a.Bridge.Close(ctx)
}

// CloseAll closes the socket, stops reader/writer goroutines, and closes the DelegationBridge.
func (a *AttachedDelegation) CloseAll(ctx context.Context) error {
	a.pumpCancel()
	a.Sender.CloseSocket(ctx)
	_ = a.conn.CloseNow()
	err := a.Bridge.Close(ctx)
	a.Sender.markClosed()
	a.wg.Wait()
	a.tg.Shutdown(time.Second)
	return err
}

// AttachDelegation attaches a DelegationBridge onto an already-open *websocket.Conn.
func AttachDelegation(conn *websocket.Conn, opts RunnerOptions, sessionID string) (*AttachedDelegation, error) {
	return attachDelegationWithBacklog(conn, opts, sessionID, nil)
}

func attachDelegationWithBacklog(
	conn *websocket.Conn,
	opts RunnerOptions,
	sessionID string,
	backlog []PassthroughFrame,
) (*AttachedDelegation, error) {
	onError := opts.OnError
	sender := newSocketSender()
	bridgeSender := EventSender(func(ctx context.Context, frame OutboundFrame) error {
		return sender.SendFrame(ctx, frame)
	})
	bridge, err := NewDelegationBridge(opts, sessionID, bridgeSender)
	if err != nil {
		return nil, err
	}

	bufCap := len(backlog) + 256
	passthroughCh := make(chan PassthroughFrame, bufCap)
	for _, item := range backlog {
		passthroughCh <- item
	}

	pumpCtx, pumpCancel := context.WithCancel(context.Background())
	ad := &AttachedDelegation{
		Bridge:      bridge,
		Sender:      sender,
		Passthrough: passthroughCh,
		conn:        conn,
		pumpCtx:     pumpCtx,
		pumpCancel:  pumpCancel,
		tg:          core.NewTaskGroup(pumpCtx),
	}

	// Writer goroutine.
	ad.wg.Add(1)
	ad.tg.Go("moss-ws-writer", func(_ context.Context) {
		defer ad.wg.Done()
		defer sender.markClosed()
		for {
			sender.mu.Lock()
			if len(sender.queue) == 0 {
				closed := sender.closed
				sender.mu.Unlock()
				if closed {
					return
				}
				select {
				case <-sender.notify:
					continue
				case <-pumpCtx.Done():
					return
				}
			}
			cmd := sender.queue[0]
			sender.queue = sender.queue[1:]
			sender.mu.Unlock()

			switch cmd.kind {
			case socketWriteText:
				wCtx, cancel := context.WithTimeout(context.Background(), sendTimeout)
				err := conn.Write(wCtx, websocket.MessageText, []byte(cmd.text))
				cancel()
				if err != nil {
					cmd.reply <- NewLiveErrorWithDetail(LiveErrSendFailed, err.Error())
				} else {
					cmd.reply <- nil
				}
			case socketWriteBinary:
				wCtx, cancel := context.WithTimeout(context.Background(), sendTimeout)
				err := conn.Write(wCtx, websocket.MessageBinary, cmd.binary)
				cancel()
				if err != nil {
					cmd.reply <- NewLiveErrorWithDetail(LiveErrSendFailed, err.Error())
				} else {
					cmd.reply <- nil
				}
			case socketWriteClose:
				if err := conn.Close(websocket.StatusNormalClosure, ""); err != nil {
					slog.Warn("moss websocket close failed", "error", err)
				}
				cmd.reply <- nil
				return
			}
		}
	})

	// Reader goroutine.
	ad.wg.Add(1)
	ad.tg.Go("moss-ws-reader", func(_ context.Context) {
		defer ad.wg.Done()
		defer close(passthroughCh)
		sendPassthrough := func(pf PassthroughFrame) {
			select {
			case passthroughCh <- pf:
			case <-pumpCtx.Done():
			}
		}
		closeBridgeLogged := func(reason string) {
			if err := bridge.Close(context.Background()); err != nil {
				slog.Warn("failed to close moss delegation bridge", "reason", reason, "error", err)
			}
		}

		for {
			if pumpCtx.Err() != nil {
				return
			}
			msgType, data, err := conn.Read(pumpCtx)
			if err != nil {
				if pumpCtx.Err() != nil {
					return
				}
				if closed, ok := closedFromWSError(err); ok {
					cp := closed
					sendPassthrough(PassthroughFrame{Kind: PassthroughClosed, Closed: &cp})
					closeBridgeLogged("ws_close")
					return
				}
				if onError != nil {
					onError(NewLiveError(LiveErrConnectionFailed))
				}
				closeBridgeLogged("ws_read_error")
				return
			}

			switch msgType {
			case websocket.MessageText:
				raw := string(data)
				handled, hErr := bridge.HandleText(raw)
				if hErr != nil {
					if onError != nil {
						onError(NewLiveError(LiveErrInvalidPublicEvent))
					}
					closeBridgeLogged("invalid_public_event")
					return
				}
				if !handled {
					sendPassthrough(PassthroughFrame{Kind: PassthroughText, Text: raw})
				}
			case websocket.MessageBinary:
				sendPassthrough(PassthroughFrame{Kind: PassthroughBinary, Binary: data})
			}
		}
	})

	return ad, nil
}

// LiveConnection is an active MOSS Live connection created by ConnectLive with client delegation.
type LiveConnection struct {
	SessionID string
	Attached  *AttachedDelegation
}

func (c *LiveConnection) Bridge() *DelegationBridge {
	return c.Attached.Bridge
}

func (c *LiveConnection) Sender() *SocketSender {
	return c.Attached.Sender
}

func (c *LiveConnection) Passthrough() <-chan PassthroughFrame {
	return c.Attached.Passthrough
}

func (c *LiveConnection) Close(ctx context.Context) error {
	return c.Attached.CloseAll(ctx)
}

// ConnectLive opens a single MOSS Live WebSocket with delegation: {"type":"client"},
// waits for session_attached confirmation, and returns the attached LiveConnection.
func ConnectLive(ctx context.Context, opts ConnectOptions) (*LiveConnection, error) {
	fullURL, err := BuildConnectURL(opts.URL, opts.Model, opts.User)
	if err != nil {
		return nil, err
	}
	if err := validateAPIKey(opts.APIKey); err != nil {
		return nil, err
	}
	if opts.ConnectTimeout <= 0 {
		return nil, NewLiveError(LiveErrInvalidConnectTimeout)
	}
	if err := opts.Runner.validate(); err != nil {
		return nil, err
	}

	dialCtx, cancelDial := context.WithTimeout(ctx, opts.ConnectTimeout)
	defer cancelDial()

	hdr := make(http.Header)
	hdr.Set("Authorization", "Bearer "+opts.APIKey)
	conn, resp, err := websocket.Dial(dialCtx, fullURL, &websocket.DialOptions{
		HTTPHeader: hdr,
	})
	if err != nil {
		if resp != nil && resp.StatusCode != 0 && resp.StatusCode != http.StatusSwitchingProtocols {
			if resp.Body != nil {
				_ = resp.Body.Close()
			}
			return nil, NewLiveErrorWithDetail(LiveErrConnectionFailed, fmt.Sprintf("HTTP %d", resp.StatusCode))
		}
		if errors.Is(err, context.DeadlineExceeded) || dialCtx.Err() == context.DeadlineExceeded {
			return nil, NewLiveError(LiveErrAttachTimeout)
		}
		return nil, NewLiveErrorWithDetail(LiveErrConnectionFailed, err.Error())
	}
	conn.SetReadLimit(wsReadLimitBytes)

	var reqSessionID *string
	if opts.SessionID != "" {
		s := opts.SessionID
		reqSessionID = &s
	}
	attachFrame := NewAttachSessionFrame(reqSessionID, opts.MemoryScope)
	if err := conn.Write(dialCtx, websocket.MessageText, []byte(attachFrame.ToJSON())); err != nil {
		_ = conn.CloseNow()
		return nil, NewLiveErrorWithDetail(LiveErrSendFailed, err.Error())
	}

	attachCtx, cancelAttach := context.WithTimeout(ctx, opts.ConnectTimeout)
	defer cancelAttach()

	var backlog []PassthroughFrame
	var attachedSessionID string
	for {
		msgType, data, err := conn.Read(attachCtx)
		if err != nil {
			_ = conn.CloseNow()
			if errors.Is(err, context.DeadlineExceeded) || attachCtx.Err() == context.DeadlineExceeded {
				return nil, NewLiveError(LiveErrAttachTimeout)
			}
			if _, ok := closedFromWSError(err); ok {
				return nil, NewLiveError(LiveErrConnectionClosed)
			}
			return nil, NewLiveErrorWithDetail(LiveErrConnectionFailed, err.Error())
		}

		if msgType == websocket.MessageBinary {
			backlog = append(backlog, PassthroughFrame{Kind: PassthroughBinary, Binary: data})
			continue
		}
		raw := string(data)
		ev, decErr := DecodeInbound(raw)
		if decErr != nil {
			_ = conn.CloseNow()
			return nil, NewLiveError(LiveErrInvalidPublicEvent)
		}
		switch ev.Kind {
		case InboundSessionAttached:
			if ev.SessionID == "" || ev.Delegation != "client" {
				_ = conn.CloseNow()
				return nil, NewLiveError(LiveErrClientDelegationRequired)
			}
			if opts.SessionID != "" && opts.SessionID != ev.SessionID {
				_ = conn.CloseNow()
				return nil, NewLiveError(LiveErrSessionChanged)
			}
			attachedSessionID = ev.SessionID
		case InboundError:
			_ = conn.CloseNow()
			detail := formatInboundErrorDetail(ev.Code, ev.Message)
			if detail == "" {
				return nil, NewLiveError(LiveErrAttachRejected)
			}
			return nil, NewLiveErrorWithDetail(LiveErrAttachRejected, detail)
		case InboundOther:
			backlog = append(backlog, PassthroughFrame{Kind: PassthroughText, Text: raw})
			continue
		default:
			_ = conn.CloseNow()
			return nil, NewLiveError(LiveErrSessionNotAttached)
		}
		break
	}

	attached, err := attachDelegationWithBacklog(conn, opts.Runner, attachedSessionID, backlog)
	if err != nil {
		_ = conn.CloseNow()
		return nil, err
	}
	return &LiveConnection{
		SessionID: attachedSessionID,
		Attached:  attached,
	}, nil
}

func formatInboundErrorDetail(code, msg *string) string {
	c := ""
	if code != nil {
		c = *code
	}
	m := ""
	if msg != nil {
		m = *msg
	}
	switch {
	case c != "" && m != "":
		return fmt.Sprintf("%s: %s", c, m)
	case c != "":
		return c
	default:
		return m
	}
}
