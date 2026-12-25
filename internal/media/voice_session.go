package media

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/pkg/core"
)

// VoiceSessionErrorKind classifies voice call, dictation ASR, and streamed TTS errors.
type voiceSessionErrorKind uint8

const (
	errKindInvalidOwner voiceSessionErrorKind = iota
	errKindAlreadyActive
	errKindAudio
	errKindHost
	errKindTaskCancelled
	errKindAborted
	errKindWire
	errKindSpeechStreamEnded
	errKindInvalidSpeechFormat
	errKindAudioBeforeFormat
	errKindInvalidSpeechAudio
	errKindIncompleteSampleFrame
	errKindSpeechDoneWithoutFormat
	errKindSpeechGenerationFailed
)

// VoiceSessionError is the typed domain error for live voice, ASR, and speech runtimes.
type voiceSessionError struct {
	Kind    voiceSessionErrorKind
	Message string
	Cause   error
}

func (e *voiceSessionError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	switch e.Kind {
	case errKindAborted:
		return "dictation aborted"
	case errKindSpeechStreamEnded:
		return "speech stream ended without completion"
	case errKindInvalidSpeechFormat:
		return "invalid speech PCM format"
	case errKindAudioBeforeFormat:
		return "speech audio arrived before its format"
	case errKindInvalidSpeechAudio:
		return "invalid or out-of-order speech audio"
	case errKindIncompleteSampleFrame:
		return "speech chunk contains an incomplete sample frame"
	case errKindSpeechDoneWithoutFormat:
		return "speech completed without a format"
	case errKindSpeechGenerationFailed:
		return "speech generation failed"
	default:
		return "voice session error"
	}
}

func (e *voiceSessionError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// CancelPair implements two-stage cancellation:
//   - Stop requests graceful stop (draining in-flight work);
//   - Abort cancels both Abort and its child Stop immediately.
type cancelPair struct {
	StopCtx     context.Context
	CancelStop  context.CancelFunc
	AbortCtx    context.Context
	CancelAbort context.CancelFunc
}

func newCancelPair(parent context.Context) cancelPair {
	abortCtx, cancelAbort := context.WithCancel(parent)
	stopCtx, cancelStop := context.WithCancel(abortCtx)
	return cancelPair{
		StopCtx:     stopCtx,
		CancelStop:  cancelStop,
		AbortCtx:    abortCtx,
		CancelAbort: cancelAbort,
	}
}

// OwnerSlot manages a single-owner voice/audio session with structured TaskGroup execution
// and idle notifications for preemption.
type ownerSlot[S any] struct {
	mu          sync.Mutex
	state       S
	defaultFn   func() S
	cloneFn     func(S) S
	owner       string
	running     bool
	cancelStop  context.CancelFunc
	cancelAbort context.CancelFunc
	tasks       *core.TaskGroup
	idleCond    *sync.Cond
}

// NewOwnerSlot creates a single-owner session slot.
func newOwnerSlot[S any](defaultFn func() S, cloneFn func(S) S) *ownerSlot[S] {
	s := &ownerSlot[S]{
		state:     defaultFn(),
		defaultFn: defaultFn,
		cloneFn:   cloneFn,
		tasks:     core.NewTaskGroup(context.Background()),
	}
	s.idleCond = sync.NewCond(&s.mu)
	return s
}

func (s *ownerSlot[S]) State(owner string) S {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.owner == owner {
		return s.cloneFn(s.state)
	}
	return s.defaultFn()
}

func (s *ownerSlot[S]) IsIdle(pred func(*S) bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return pred(&s.state)
}

func (s *ownerSlot[S]) WithState(fn func(*S)) {
	s.mu.Lock()
	fn(&s.state)
	s.mu.Unlock()
}

func (s *ownerSlot[S]) ReadState(fn func(*S) S) S {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fn(&s.state)
}

func (s *ownerSlot[S]) UpdateOwned(owner string, fn func(*S)) S {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.owner != owner {
		return s.defaultFn()
	}
	fn(&s.state)
	return s.cloneFn(s.state)
}

// TryStart starts a single-owner session on the slot's TaskGroup.
func (s *ownerSlot[S]) TryStart(
	taskName string,
	owner string,
	conflictMsg string,
	initState func() S,
	run func(pair cancelPair) error,
	finish func(*S, error),
) (S, error) {
	s.mu.Lock()
	if s.running {
		if s.owner == owner {
			cur := s.cloneFn(s.state)
			s.mu.Unlock()
			return cur, nil
		}
		s.mu.Unlock()
		return s.defaultFn(), &voiceSessionError{Kind: errKindAlreadyActive, Message: conflictMsg}
	}
	pair := newCancelPair(s.tasks.Context())
	s.state = initState()
	s.owner = owner
	s.running = true
	s.cancelStop = pair.CancelStop
	s.cancelAbort = pair.CancelAbort
	initial := s.cloneFn(s.state)
	s.mu.Unlock()

	s.tasks.Go(taskName, func(_ context.Context) {
		err := run(pair)
		pair.CancelAbort()
		s.mu.Lock()
		finish(&s.state, err)
		s.running = false
		s.cancelStop = nil
		s.cancelAbort = nil
		s.idleCond.Broadcast()
		s.mu.Unlock()
	})
	return initial, nil
}

// Stop triggers immediate abort cancellation.
func (s *ownerSlot[S]) Stop(owner string, hasOwner bool, onStop func(*S)) S {
	s.mu.Lock()
	defer s.mu.Unlock()
	if hasOwner && owner != s.owner {
		return s.defaultFn()
	}
	s.cancelStop = nil
	if s.cancelAbort != nil {
		cancel := s.cancelAbort
		s.cancelAbort = nil
		onStop(&s.state)
		cancel()
	}
	return s.cloneFn(s.state)
}

// StopStaged triggers graceful stop on first owner call and escalates to abort on second or forced stop.
func (s *ownerSlot[S]) StopStaged(owner string, hasOwner bool, isIdle func(*S) bool, onGraceful, onForce func(*S)) S {
	s.mu.Lock()
	defer s.mu.Unlock()
	if hasOwner && owner != s.owner {
		return s.defaultFn()
	}
	if !hasOwner {
		s.cancelStop = nil
		if s.cancelAbort != nil {
			cancel := s.cancelAbort
			s.cancelAbort = nil
			cancel()
		}
		if !isIdle(&s.state) {
			onForce(&s.state)
		}
		return s.cloneFn(s.state)
	}
	if s.cancelStop != nil {
		cancel := s.cancelStop
		s.cancelStop = nil
		onGraceful(&s.state)
		cancel()
	} else if s.cancelAbort != nil {
		cancel := s.cancelAbort
		s.cancelAbort = nil
		cancel()
	}
	return s.cloneFn(s.state)
}

// WaitIdle waits up to timeout until the slot is not running, pred(&state) is true, and extraCheck() is true.
func (s *ownerSlot[S]) WaitIdle(ctx context.Context, timeout time.Duration, pred func(*S) bool, extraCheck func() bool) {
	check := func() bool {
		s.mu.Lock()
		done := !s.running && pred(&s.state) && (extraCheck == nil || extraCheck())
		s.mu.Unlock()
		return done
	}
	if check() || timeout <= 0 || ctx.Err() != nil {
		return
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			return
		case <-ticker.C:
			if check() {
				return
			}
		}
	}
}

// WireError represents a transport/protocol failure or cancellation inside RunMossSession.
type wireError struct {
	Cancelled bool
	Message   string
}

func (e *wireError) Error() string {
	if e.Cancelled {
		return "cancelled"
	}
	return e.Message
}

func wireCancelled() *wireError        { return &wireError{Cancelled: true} }
func wireFailed(msg string) *wireError { return &wireError{Message: msg} }

// LiveSink is the narrow WebSocket writer interface used by RunMossSession.
type liveSink interface {
	SendEvent(ctx context.Context, frame liveFrame) error
	SendBinary(ctx context.Context, frame []byte) error
	Close()
}

// LiveSource is the narrow WebSocket reader interface used by RunMossSession.
type liveSource interface {
	Recv(ctx context.Context) (incoming, error)
}

type mossWriterSink struct{ w *liveWriter }

func (s mossWriterSink) SendEvent(ctx context.Context, frame liveFrame) error {
	return s.w.Send(ctx, frame)
}
func (s mossWriterSink) SendBinary(ctx context.Context, frame []byte) error {
	return s.w.SendBinary(ctx, frame)
}
func (s mossWriterSink) Close() { s.w.Close() }

type mossReaderSource struct{ r *liveReader }

func (s mossReaderSource) Recv(ctx context.Context) (incoming, error) {
	return s.r.Recv(ctx)
}

func connectMoss(ctx context.Context, rawURL, bearerToken, label string) (liveSink, liveSource, error) {
	w, r, err := connect(ctx, rawURL, bearerToken)
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return nil, nil, wireCancelled()
		}
		slog.Warn("moss connection failed", "label", label, "url", rawURL, "error", err)
		return nil, nil, wireFailed(err.Error())
	}
	return mossWriterSink{w: w}, mossReaderSource{r: r}, nil
}

// MossTick holds frames and captured mic bytes produced on a 20 ms tick.
type mossTick struct {
	PreEvent   *liveFrame
	MicBytes   []byte
	PostEvents []liveFrame
}

// MossHandler plugs call-specific or ASR-specific behavior into RunMossSession.
type mossHandler interface {
	Label() string
	StopAudio()
	OnReady(sessionID string, outputPCMRate *uint32) error
	AfterReady()
	OnEffect(effect intEffect) error
	OnTick(session *intSession) (mossTick, error)
	BeforeText(session *intSession) []liveFrame
	OnAudio(session *intSession, audio []byte) ([]liveFrame, error)
	OnOutbound(session *intSession, msg LiveVoiceOutbound) []liveFrame
}

// RolloverChecker may be implemented by a MossHandler to allow proactive WebSocket rollover
// before MOSS-Live-1.1's 60-minute connection duration limit.
type rolloverChecker interface {
	CanRollover() bool
}

// ProactiveRolloverAge is the 55-minute threshold after which an idle call proactively rolls over.
const proactiveRolloverAge = 55 * time.Minute

// SessionEndKind distinguishes clean termination from reconnectable leg termination.
type sessionEndKind uint8

const (
	sessionEndClean sessionEndKind = iota
	sessionEndReconnect
)

// SessionEnd is the outcome of one WebSocket leg in RunMossSession.
type sessionEnd struct {
	Kind        sessionEndKind
	ResumeSetup *Setup
	Reason      string
	Proactive   bool
}

type recvResult struct {
	msg incoming
	err error
}

// RunMossSession executes one MOSS realtime WebSocket leg:
// setup handshake + SETUP_TIMEOUT, 20ms periodic tick, cancel-safe frame dispatch,
// and reconnect detection (ignoring WS close code 1008).
func runMossSession(
	ctx context.Context,
	sink liveSink,
	source liveSource,
	setup Setup,
	outgoing <-chan LiveVoiceOutbound,
	handler mossHandler,
) (sessionEnd, error) {
	sess, first, err := newSession(setup)
	if err != nil {
		return sessionEnd{}, wireFailed(err.Error())
	}

	// Decouple legCtx from ctx so coder/websocket Read(rctx) does not auto-close the socket
	// before gracefulHangup sends session.close and drains session.closed.
	legCtx, legCancel := context.WithCancel(context.Background())
	defer legCancel()

	// Dedicated reader goroutine managed by TaskGroup so Recv interleaves cleanly with 20ms ticks & outbound channel.
	tg := core.NewTaskGroup(legCtx)
	recvCh := make(chan recvResult, 16)
	tg.Go("voice.recv", func(rctx context.Context) {
		for {
			msg, rerr := source.Recv(rctx)
			select {
			case recvCh <- recvResult{msg: msg, err: rerr}:
			case <-rctx.Done():
				return
			}
			if rerr != nil || msg.Kind == incomingClosed {
				return
			}
		}
	})

	var hangupOnce sync.Once
	gracefulHangup := func() {
		hangupOnce.Do(func() {
			if sess.SessionID() == "" {
				return
			}
			closeCtx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
			defer cancel()
			if err := sink.SendEvent(closeCtx, sess.CloseSession()); err != nil {
				return
			}
			for {
				select {
				case <-closeCtx.Done():
					return
				case rr := <-recvCh:
					if rr.err != nil || rr.msg.Kind == incomingClosed {
						return
					}
					if rr.msg.Kind == incomingText {
						effs, _ := sess.OnText(rr.msg.Text)
						for _, eff := range effs {
							if eff.Kind == effectClosed {
								return
							}
						}
					}
				}
			}
		})
	}

	finish := func(end sessionEnd, ferr error) (sessionEnd, error) {
		if (end.Kind == sessionEndClean && ctx.Err() != nil) || (ferr != nil && isWireCancelled(ferr)) {
			handler.StopAudio()
			gracefulHangup()
		}
		legCancel()
		sink.Close()
		tg.Shutdown(500 * time.Millisecond)
		return end, ferr
	}

	sendFrame := func(frame liveFrame) error {
		if ctx.Err() != nil {
			return wireCancelled()
		}
		wctx, cancel := context.WithTimeout(legCtx, 5*time.Second)
		defer cancel()
		if err := sink.SendEvent(wctx, frame); err != nil {
			if ctx.Err() != nil {
				return wireCancelled()
			}
			return wireFailed(err.Error())
		}
		if ctx.Err() != nil {
			return wireCancelled()
		}
		return nil
	}
	sendBinary := func(payload []byte) error {
		if ctx.Err() != nil {
			return wireCancelled()
		}
		wctx, cancel := context.WithTimeout(legCtx, 5*time.Second)
		defer cancel()
		if err := sink.SendBinary(wctx, payload); err != nil {
			if ctx.Err() != nil {
				return wireCancelled()
			}
			return wireFailed(err.Error())
		}
		if ctx.Err() != nil {
			return wireCancelled()
		}
		return nil
	}

	if err := sendFrame(first); err != nil {
		return finish(sessionEnd{}, err)
	}

	setupTimer := time.NewTimer(setup_timeout)
	defer setupTimer.Stop()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()

	loop := mossSessionLoop{
		ctx:          ctx,
		sess:         sess,
		handler:      handler,
		sendFrame:    sendFrame,
		sendBinary:   sendBinary,
		gracefulStop: gracefulHangup,
	}

	for {
		var (
			setupC <-chan time.Time
			outC   <-chan LiveVoiceOutbound
			tickC  <-chan time.Time
		)
		if !sess.IsLive() {
			setupC = setupTimer.C
		} else {
			outC = outgoing
			tickC = ticker.C
		}

		select {
		case <-ctx.Done():
			return finish(sessionEnd{Kind: sessionEndClean}, nil)
		case <-setupC:
			return finish(sessionEnd{}, wireFailed("MOSS session setup timed out"))
		case rr := <-recvCh:
			if end, err, done := loop.onRecv(rr); done {
				return finish(end, err)
			}
		case msg, ok := <-outC:
			if !ok {
				outgoing = nil
				continue
			}
			if end, err, done := loop.onOutbound(msg); done {
				return finish(end, err)
			}
		case <-tickC:
			if end, err, done := loop.onTick(); done {
				return finish(end, err)
			}
		}
	}
}

type mossSessionLoop struct {
	ctx          context.Context
	sess         *intSession
	handler      mossHandler
	sendFrame    func(liveFrame) error
	sendBinary   func([]byte) error
	gracefulStop func()
	liveSince    time.Time
}

func (l *mossSessionLoop) reconnectEnd(reason string, proactive bool) (sessionEnd, error, bool) {
	resume := l.sess.Resume()
	return sessionEnd{Kind: sessionEndReconnect, ResumeSetup: &resume, Reason: reason, Proactive: proactive}, nil, true
}

func (l *mossSessionLoop) reconnectOrErr(err error) (sessionEnd, error, bool) {
	if !isWireCancelled(err) && l.sess.SessionID() != "" {
		return l.reconnectEnd(err.Error(), false)
	}
	return sessionEnd{}, err, true
}

func (l *mossSessionLoop) onRecv(rr recvResult) (sessionEnd, error, bool) {
	if rr.err != nil {
		if l.ctx.Err() != nil {
			return sessionEnd{Kind: sessionEndClean}, nil, true
		}
		if l.sess.IsLive() && l.sess.SessionID() != "" {
			return l.reconnectEnd(rr.err.Error(), false)
		}
		return sessionEnd{}, wireFailed(rr.err.Error()), true
	}
	switch rr.msg.Kind {
	case incomingText:
		return l.onText(rr.msg.Text)
	case incomingAudio:
		frames, err := l.handler.OnAudio(l.sess, rr.msg.Audio)
		if err != nil {
			return sessionEnd{}, err, true
		}
		for _, ev := range frames {
			if err := l.sendFrame(ev); err != nil {
				return sessionEnd{}, err, true
			}
		}
	case incomingClosed:
		wasLive := l.sess.IsLive()
		// Ignore WS close code 1008 (policy violation / Rejected): never auto-resume on 1008.
		if wasLive && l.sess.SessionID() != "" &&
			(rr.msg.Closed.Kind == closedDropped || rr.msg.Closed.Kind == closedRetryLater) &&
			rr.msg.Closed.Code != 1008 {
			return l.reconnectEnd(fmt.Sprintf("closed(%d): %s", rr.msg.Closed.Code, rr.msg.Closed.Reason), false)
		}
		if msg, isErr := rr.msg.Closed.IntoError(wasLive); isErr {
			return sessionEnd{}, wireFailed(msg), true
		}
		return sessionEnd{Kind: sessionEndClean}, nil, true
	}
	return sessionEnd{}, nil, false
}

func (l *mossSessionLoop) onText(text string) (sessionEnd, error, bool) {
	for _, ev := range l.handler.BeforeText(l.sess) {
		if err := l.sendFrame(ev); err != nil {
			return sessionEnd{}, err, true
		}
	}
	effects, err := l.sess.OnText(text)
	if err != nil {
		return sessionEnd{}, wireFailed(err.Error()), true
	}
	for _, eff := range effects {
		if end, ferr, done := l.onEffect(eff); done {
			return end, ferr, true
		}
	}
	return sessionEnd{}, nil, false
}

func (l *mossSessionLoop) onEffect(eff intEffect) (sessionEnd, error, bool) {
	switch eff.Kind {
	case effectSend:
		if err := l.sendFrame(eff.Frame); err != nil {
			return sessionEnd{}, err, true
		}
	case effectReady:
		if err := l.handler.OnReady(eff.SessionID, eff.OutputPCMRate); err != nil {
			return sessionEnd{}, err, true
		}
		if l.ctx.Err() != nil {
			return sessionEnd{Kind: sessionEndClean}, nil, true
		}
		l.liveSince = time.Now()
		l.handler.AfterReady()
	case effectWarning:
		slog.Warn("moss error event", "label", l.handler.Label(), "code", eff.Code, "message", eff.Message)
	case effectClosed:
		return sessionEnd{Kind: sessionEndClean}, nil, true
	case effectClosing:
		if eff.Reconnect != nil && *eff.Reconnect && l.sess.SessionID() != "" {
			reason := eff.Message
			if reason == "" {
				reason = "server requested reconnect"
			}
			return l.reconnectEnd(reason, false)
		}
		return sessionEnd{Kind: sessionEndClean}, nil, true
	default:
		if err := l.handler.OnEffect(eff); err != nil {
			return sessionEnd{}, err, true
		}
	}
	return sessionEnd{}, nil, false
}

func (l *mossSessionLoop) onOutbound(msg LiveVoiceOutbound) (sessionEnd, error, bool) {
	for _, ev := range l.handler.OnOutbound(l.sess, msg) {
		if err := l.sendFrame(ev); err != nil {
			return l.reconnectOrErr(err)
		}
	}
	return sessionEnd{}, nil, false
}

func (l *mossSessionLoop) onTick() (sessionEnd, error, bool) {
	if !l.liveSince.IsZero() && time.Since(l.liveSince) >= proactiveRolloverAge && l.sess.SessionID() != "" {
		if rc, ok := l.handler.(rolloverChecker); ok && rc.CanRollover() {
			l.gracefulStop()
			return l.reconnectEnd("proactive 55m rollover", true)
		}
	}
	tickRes, err := l.handler.OnTick(l.sess)
	if err != nil {
		return sessionEnd{}, err, true
	}
	if tickRes.PreEvent != nil {
		if err := l.sendFrame(*tickRes.PreEvent); err != nil {
			return l.reconnectOrErr(err)
		}
	}
	for _, tagged := range l.sess.PushMic(tickRes.MicBytes) {
		if err := l.sendBinary(tagged); err != nil {
			return l.reconnectOrErr(err)
		}
	}
	for _, ev := range tickRes.PostEvents {
		if err := l.sendFrame(ev); err != nil {
			return l.reconnectOrErr(err)
		}
	}
	return sessionEnd{}, nil, false
}

func isWireCancelled(err error) bool {
	var we *wireError
	return errors.As(err, &we) && we.Cancelled
}
