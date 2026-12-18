package voice

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/media/moss"
	"vibevalley.dev/vibevalley/pkg/core"
)

// VoiceSessionErrorKind classifies voice call, dictation ASR, and streamed TTS errors.
type VoiceSessionErrorKind uint8

const (
	ErrKindInvalidOwner VoiceSessionErrorKind = iota
	ErrKindAlreadyActive
	ErrKindAudio
	ErrKindHost
	ErrKindTaskCancelled
	ErrKindAborted
	ErrKindWire
	ErrKindSpeechStreamEnded
	ErrKindInvalidSpeechFormat
	ErrKindAudioBeforeFormat
	ErrKindInvalidSpeechAudio
	ErrKindIncompleteSampleFrame
	ErrKindSpeechDoneWithoutFormat
	ErrKindSpeechGenerationFailed
)

// VoiceSessionError is the typed domain error for live voice, ASR, and speech runtimes.
type VoiceSessionError struct {
	Kind    VoiceSessionErrorKind
	Message string
	Cause   error
}

func (e *VoiceSessionError) Error() string {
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
	case ErrKindAborted:
		return "dictation aborted"
	case ErrKindSpeechStreamEnded:
		return "speech stream ended without completion"
	case ErrKindInvalidSpeechFormat:
		return "invalid speech PCM format"
	case ErrKindAudioBeforeFormat:
		return "speech audio arrived before its format"
	case ErrKindInvalidSpeechAudio:
		return "invalid or out-of-order speech audio"
	case ErrKindIncompleteSampleFrame:
		return "speech chunk contains an incomplete sample frame"
	case ErrKindSpeechDoneWithoutFormat:
		return "speech completed without a format"
	case ErrKindSpeechGenerationFailed:
		return "speech generation failed"
	default:
		return "voice session error"
	}
}

func (e *VoiceSessionError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// CancelPair implements two-stage cancellation:
//   - Stop requests graceful stop (draining in-flight work);
//   - Abort cancels both Abort and its child Stop immediately.
type CancelPair struct {
	StopCtx     context.Context
	CancelStop  context.CancelFunc
	AbortCtx    context.Context
	CancelAbort context.CancelFunc
}

func newCancelPair(parent context.Context) CancelPair {
	abortCtx, cancelAbort := context.WithCancel(parent)
	stopCtx, cancelStop := context.WithCancel(abortCtx)
	return CancelPair{
		StopCtx:     stopCtx,
		CancelStop:  cancelStop,
		AbortCtx:    abortCtx,
		CancelAbort: cancelAbort,
	}
}

// OwnerSlot manages a single-owner voice/audio session with structured TaskGroup execution
// and idle notifications for preemption.
type OwnerSlot[S any] struct {
	mu          sync.Mutex
	state       S
	defaultFn   func() S
	cloneFn     func(S) S
	owner       string
	cancelStop  context.CancelFunc
	cancelAbort context.CancelFunc
	tasks       *core.TaskGroup
	idleCond    *sync.Cond
}

// NewOwnerSlot creates a single-owner session slot.
func NewOwnerSlot[S any](defaultFn func() S, cloneFn func(S) S) *OwnerSlot[S] {
	s := &OwnerSlot[S]{
		state:     defaultFn(),
		defaultFn: defaultFn,
		cloneFn:   cloneFn,
		tasks:     core.NewTaskGroup(context.Background()),
	}
	s.idleCond = sync.NewCond(&s.mu)
	return s
}

func (s *OwnerSlot[S]) State(owner string) S {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.owner == owner {
		return s.cloneFn(s.state)
	}
	return s.defaultFn()
}

func (s *OwnerSlot[S]) IsIdle(pred func(*S) bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return pred(&s.state)
}

func (s *OwnerSlot[S]) WithState(fn func(*S)) {
	s.mu.Lock()
	fn(&s.state)
	s.mu.Unlock()
}

func (s *OwnerSlot[S]) ReadState(fn func(*S) S) S {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fn(&s.state)
}

func (s *OwnerSlot[S]) UpdateOwned(owner string, fn func(*S)) S {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.owner != owner {
		return s.defaultFn()
	}
	fn(&s.state)
	return s.cloneFn(s.state)
}

// TryStart starts a single-owner session on the slot's TaskGroup.
func (s *OwnerSlot[S]) TryStart(
	taskName string,
	owner string,
	conflictMsg string,
	isIdle func(*S) bool,
	initState func() S,
	run func(pair CancelPair) error,
	finish func(*S, error),
) (S, error) {
	s.mu.Lock()
	if !isIdle(&s.state) {
		if s.owner == owner {
			cur := s.cloneFn(s.state)
			s.mu.Unlock()
			return cur, nil
		}
		s.mu.Unlock()
		return s.defaultFn(), &VoiceSessionError{Kind: ErrKindAlreadyActive, Message: conflictMsg}
	}
	pair := newCancelPair(s.tasks.Context())
	s.state = initState()
	s.owner = owner
	s.cancelStop = pair.CancelStop
	s.cancelAbort = pair.CancelAbort
	initial := s.cloneFn(s.state)
	s.mu.Unlock()

	s.tasks.Go(taskName, func(_ context.Context) {
		err := run(pair)
		pair.CancelAbort()
		s.mu.Lock()
		finish(&s.state, err)
		s.cancelStop = nil
		s.cancelAbort = nil
		s.idleCond.Broadcast()
		s.mu.Unlock()
	})
	return initial, nil
}

// Stop triggers immediate abort cancellation.
func (s *OwnerSlot[S]) Stop(owner string, hasOwner bool, onStop func(*S)) S {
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
func (s *OwnerSlot[S]) StopStaged(owner string, hasOwner bool, isIdle func(*S) bool, onGraceful, onForce func(*S)) S {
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

// WaitIdle waits up to timeout until pred(&state) and extraCheck() are both true.
func (s *OwnerSlot[S]) WaitIdle(ctx context.Context, timeout time.Duration, pred func(*S) bool, extraCheck func() bool) {
	check := func() bool {
		s.mu.Lock()
		done := pred(&s.state) && (extraCheck == nil || extraCheck())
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
type WireError struct {
	Cancelled bool
	Message   string
}

func (e *WireError) Error() string {
	if e.Cancelled {
		return "cancelled"
	}
	return e.Message
}

func wireCancelled() *WireError        { return &WireError{Cancelled: true} }
func wireFailed(msg string) *WireError { return &WireError{Message: msg} }

// LiveSink is the narrow WebSocket writer used by RunMossSession.
type LiveSink struct {
	SendEventFn  func(ctx context.Context, frame moss.LiveFrame) error
	SendBinaryFn func(ctx context.Context, frame []byte) error
	CloseFn      func()
}

func newMossLiveSink(w *moss.LiveWriter) *LiveSink {
	return &LiveSink{
		SendEventFn:  w.Send,
		SendBinaryFn: w.SendBinary,
		CloseFn:      w.Close,
	}
}

func (s *LiveSink) SendEvent(ctx context.Context, frame moss.LiveFrame) error {
	if s == nil || s.SendEventFn == nil {
		return nil
	}
	return s.SendEventFn(ctx, frame)
}

func (s *LiveSink) SendBinary(ctx context.Context, frame []byte) error {
	if s == nil || s.SendBinaryFn == nil {
		return nil
	}
	return s.SendBinaryFn(ctx, frame)
}

func (s *LiveSink) Close() {
	if s != nil && s.CloseFn != nil {
		s.CloseFn()
	}
}

// LiveSource is the narrow WebSocket reader interface used by RunMossSession.
type LiveSource interface {
	Recv(ctx context.Context) (moss.Incoming, error)
}

type mossReaderSource struct{ r *moss.LiveReader }

func (s mossReaderSource) Recv(ctx context.Context) (moss.Incoming, error) {
	return s.r.Recv(ctx)
}

func connectMoss(ctx context.Context, rawURL, bearerToken, label string) (*LiveSink, LiveSource, error) {
	w, r, err := moss.Connect(ctx, rawURL, bearerToken)
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return nil, nil, wireCancelled()
		}
		slog.Warn("moss connection failed", "label", label, "url", rawURL, "error", err)
		return nil, nil, wireFailed(err.Error())
	}
	return newMossLiveSink(w), mossReaderSource{r: r}, nil
}

// MossTick holds frames and captured mic bytes produced on a 20 ms tick.
type MossTick struct {
	PreEvent   *moss.LiveFrame
	MicBytes   []byte
	PostEvents []moss.LiveFrame
}

// MossHandler plugs call-specific or ASR-specific behavior into RunMossSession.
type MossHandler interface {
	Label() string
	StopAudio()
	OnReady(sessionID string, outputPCMRate *uint32) error
	AfterReady()
	OnEffect(effect moss.Effect) error
	OnTick(session *moss.Session) (MossTick, error)
	BeforeText(session *moss.Session) []moss.LiveFrame
	OnAudio(session *moss.Session, audio []byte) ([]moss.LiveFrame, error)
	OnOutbound(session *moss.Session, msg LiveVoiceOutbound) []moss.LiveFrame
}

// RolloverChecker may be implemented by a MossHandler to allow proactive WebSocket rollover
// before MOSS-Live-1.1's 60-minute connection duration limit.
type RolloverChecker interface {
	CanRollover() bool
}

// ProactiveRolloverAge is the 55-minute threshold after which an idle call proactively rolls over.
const ProactiveRolloverAge = 55 * time.Minute

// SessionEndKind distinguishes clean termination from reconnectable leg termination.
type SessionEndKind uint8

const (
	SessionEndClean SessionEndKind = iota
	SessionEndReconnect
)

// SessionEnd is the outcome of one WebSocket leg in RunMossSession.
type SessionEnd struct {
	Kind        SessionEndKind
	ResumeSetup *moss.Setup
	Reason      string
	Proactive   bool
}

type recvResult struct {
	msg moss.Incoming
	err error
}

// RunMossSession executes one MOSS realtime WebSocket leg:
// setup handshake + SETUP_TIMEOUT, 20ms periodic tick, cancel-safe frame dispatch,
// and reconnect detection (ignoring WS close code 1008).
func RunMossSession(
	ctx context.Context,
	sink *LiveSink,
	source LiveSource,
	setup moss.Setup,
	outgoing <-chan LiveVoiceOutbound,
	handler MossHandler,
) (SessionEnd, error) {
	sess, first, err := moss.NewSession(setup)
	if err != nil {
		return SessionEnd{}, wireFailed(err.Error())
	}

	// Decouple legCtx from ctx so coder/websocket Read(rctx) does not auto-close the socket
	// before gracefulHangup sends session.close and drains session.closed.
	legCtx, legCancel := context.WithCancel(context.Background())
	defer legCancel()

	leg := &mossSessionLeg{
		ctx:       ctx,
		legCtx:    legCtx,
		legCancel: legCancel,
		sink:      sink,
		sess:      sess,
		handler:   handler,
		tg:        core.NewTaskGroup(legCtx),
		recvCh:    make(chan recvResult, 16),
	}
	leg.startReader(source)

	if err := leg.sendFrame(first); err != nil {
		return leg.finish(SessionEnd{}, err)
	}

	setupTimer := time.NewTimer(moss.SETUP_TIMEOUT)
	defer setupTimer.Stop()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()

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
			return leg.finish(SessionEnd{Kind: SessionEndClean}, nil)
		case <-setupC:
			return leg.finish(SessionEnd{}, wireFailed("MOSS session setup timed out"))
		case rr := <-leg.recvCh:
			if end, err, done := leg.handleRecv(rr); done {
				return leg.finish(end, err)
			}
		case msg, ok := <-outC:
			if !ok {
				outgoing = nil
				continue
			}
			if end, err, done := leg.handleOutbound(msg); done {
				return leg.finish(end, err)
			}
		case <-tickC:
			if end, err, done := leg.handleTick(); done {
				return leg.finish(end, err)
			}
		}
	}
}

type mossSessionLeg struct {
	ctx        context.Context
	legCtx     context.Context
	legCancel  context.CancelFunc
	sink       *LiveSink
	sess       *moss.Session
	handler    MossHandler
	tg         *core.TaskGroup
	recvCh     chan recvResult
	hangupOnce sync.Once
	liveSince  time.Time
}

func (l *mossSessionLeg) startReader(source LiveSource) {
	l.tg.Go("voice.moss.recv", func(rctx context.Context) {
		for {
			msg, rerr := source.Recv(rctx)
			select {
			case l.recvCh <- recvResult{msg: msg, err: rerr}:
			case <-rctx.Done():
				return
			}
			if rerr != nil || msg.Kind == moss.IncomingClosed {
				return
			}
		}
	})
}

func (l *mossSessionLeg) gracefulHangup() {
	l.hangupOnce.Do(func() {
		if l.sess.SessionID() == "" {
			return
		}
		closeCtx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
		defer cancel()
		if err := l.sink.SendEvent(closeCtx, l.sess.CloseSession()); err != nil {
			return
		}
		for {
			select {
			case <-closeCtx.Done():
				return
			case rr := <-l.recvCh:
				if rr.err != nil || rr.msg.Kind == moss.IncomingClosed {
					return
				}
				if rr.msg.Kind == moss.IncomingText {
					effs, _ := l.sess.OnText(rr.msg.Text)
					for _, eff := range effs {
						if eff.Kind == moss.EffectClosed {
							return
						}
					}
				}
			}
		}
	})
}

func (l *mossSessionLeg) finish(end SessionEnd, ferr error) (SessionEnd, error) {
	if (end.Kind == SessionEndClean && l.ctx.Err() != nil) || (ferr != nil && isWireCancelled(ferr)) {
		l.handler.StopAudio()
		l.gracefulHangup()
	}
	l.legCancel()
	l.sink.Close()
	l.tg.Shutdown(500 * time.Millisecond)
	return end, ferr
}

func (l *mossSessionLeg) sendFrame(frame moss.LiveFrame) error {
	return l.sendWithCancelCheck(func(wctx context.Context) error {
		return l.sink.SendEvent(wctx, frame)
	})
}

func (l *mossSessionLeg) sendBinary(payload []byte) error {
	return l.sendWithCancelCheck(func(wctx context.Context) error {
		return l.sink.SendBinary(wctx, payload)
	})
}

func (l *mossSessionLeg) sendWithCancelCheck(writeFn func(context.Context) error) error {
	if l.ctx.Err() != nil {
		return wireCancelled()
	}
	wctx, cancel := context.WithTimeout(l.legCtx, 5*time.Second)
	defer cancel()
	if err := writeFn(wctx); err != nil {
		if l.ctx.Err() != nil {
			return wireCancelled()
		}
		return wireFailed(err.Error())
	}
	if l.ctx.Err() != nil {
		return wireCancelled()
	}
	return nil
}

func (l *mossSessionLeg) reconnectEnd(reason string, proactive bool) SessionEnd {
	resume := l.sess.Resume()
	return SessionEnd{
		Kind:        SessionEndReconnect,
		ResumeSetup: &resume,
		Reason:      reason,
		Proactive:   proactive,
	}
}

func (l *mossSessionLeg) sendErrOutcome(err error) (SessionEnd, error, bool) {
	if !isWireCancelled(err) && l.sess.SessionID() != "" {
		return l.reconnectEnd(err.Error(), false), nil, true
	}
	return SessionEnd{}, err, true
}

func (l *mossSessionLeg) handleRecv(rr recvResult) (SessionEnd, error, bool) {
	if rr.err != nil {
		if l.ctx.Err() != nil {
			return SessionEnd{Kind: SessionEndClean}, nil, true
		}
		if l.sess.IsLive() && l.sess.SessionID() != "" {
			return l.reconnectEnd(rr.err.Error(), false), nil, true
		}
		return SessionEnd{}, wireFailed(rr.err.Error()), true
	}
	switch rr.msg.Kind {
	case moss.IncomingText:
		return l.handleIncomingText(rr.msg.Text)
	case moss.IncomingAudio:
		return l.handleIncomingAudio(rr.msg.Audio)
	case moss.IncomingClosed:
		return l.handleIncomingClosed(rr.msg.Closed)
	}
	return SessionEnd{}, nil, false
}

func (l *mossSessionLeg) handleIncomingText(text string) (SessionEnd, error, bool) {
	for _, ev := range l.handler.BeforeText(l.sess) {
		if err := l.sendFrame(ev); err != nil {
			return SessionEnd{}, err, true
		}
	}
	effects, err := l.sess.OnText(text)
	if err != nil {
		return SessionEnd{}, wireFailed(err.Error()), true
	}
	for _, eff := range effects {
		if end, effErr, done := l.applyEffect(eff); done {
			return end, effErr, true
		}
	}
	return SessionEnd{}, nil, false
}

func (l *mossSessionLeg) applyEffect(eff moss.Effect) (SessionEnd, error, bool) {
	switch eff.Kind {
	case moss.EffectSend:
		if err := l.sendFrame(eff.Frame); err != nil {
			return SessionEnd{}, err, true
		}
	case moss.EffectReady:
		if err := l.handler.OnReady(eff.SessionID, eff.OutputPCMRate); err != nil {
			return SessionEnd{}, err, true
		}
		if l.ctx.Err() != nil {
			return SessionEnd{Kind: SessionEndClean}, nil, true
		}
		l.liveSince = time.Now()
		l.handler.AfterReady()
	case moss.EffectWarning:
		slog.Warn("moss error event", "label", l.handler.Label(), "code", eff.Code, "message", eff.Message)
	case moss.EffectClosed:
		return SessionEnd{Kind: SessionEndClean}, nil, true
	case moss.EffectClosing:
		if eff.Reconnect != nil && *eff.Reconnect && l.sess.SessionID() != "" {
			reason := eff.Message
			if reason == "" {
				reason = "server requested reconnect"
			}
			return l.reconnectEnd(reason, false), nil, true
		}
		return SessionEnd{Kind: SessionEndClean}, nil, true
	default:
		if err := l.handler.OnEffect(eff); err != nil {
			return SessionEnd{}, err, true
		}
	}
	return SessionEnd{}, nil, false
}

func (l *mossSessionLeg) handleIncomingAudio(audio []byte) (SessionEnd, error, bool) {
	frames, err := l.handler.OnAudio(l.sess, audio)
	if err != nil {
		return SessionEnd{}, err, true
	}
	for _, ev := range frames {
		if err := l.sendFrame(ev); err != nil {
			return SessionEnd{}, err, true
		}
	}
	return SessionEnd{}, nil, false
}

func (l *mossSessionLeg) handleIncomingClosed(closed moss.Closed) (SessionEnd, error, bool) {
	wasLive := l.sess.IsLive()
	// Ignore WS close code 1008 (policy violation / Rejected): never auto-resume on 1008.
	if wasLive && l.sess.SessionID() != "" &&
		(closed.Kind == moss.ClosedDropped || closed.Kind == moss.ClosedRetryLater) &&
		closed.Code != 1008 {
		return l.reconnectEnd(fmt.Sprintf("closed(%d): %s", closed.Code, closed.Reason), false), nil, true
	}
	if msg, isErr := closed.IntoError(wasLive); isErr {
		return SessionEnd{}, wireFailed(msg), true
	}
	return SessionEnd{Kind: SessionEndClean}, nil, true
}

func (l *mossSessionLeg) handleOutbound(msg LiveVoiceOutbound) (SessionEnd, error, bool) {
	for _, ev := range l.handler.OnOutbound(l.sess, msg) {
		if err := l.sendFrame(ev); err != nil {
			return l.sendErrOutcome(err)
		}
	}
	return SessionEnd{}, nil, false
}

func (l *mossSessionLeg) handleTick() (SessionEnd, error, bool) {
	if !l.liveSince.IsZero() && time.Since(l.liveSince) >= ProactiveRolloverAge && l.sess.SessionID() != "" {
		if rc, ok := l.handler.(RolloverChecker); ok && rc.CanRollover() {
			l.gracefulHangup()
			return l.reconnectEnd("proactive 55m rollover", true), nil, true
		}
	}
	tickRes, err := l.handler.OnTick(l.sess)
	if err != nil {
		return SessionEnd{}, err, true
	}
	if tickRes.PreEvent != nil {
		if err := l.sendFrame(*tickRes.PreEvent); err != nil {
			return l.sendErrOutcome(err)
		}
	}
	for _, tagged := range l.sess.PushMic(tickRes.MicBytes) {
		if err := l.sendBinary(tagged); err != nil {
			return l.sendErrOutcome(err)
		}
	}
	for _, ev := range tickRes.PostEvents {
		if err := l.sendFrame(ev); err != nil {
			return l.sendErrOutcome(err)
		}
	}
	return SessionEnd{}, nil, false
}

func isWireCancelled(err error) bool {
	we, ok := errors.AsType[*WireError](err)
	return ok && we.Cancelled
}
