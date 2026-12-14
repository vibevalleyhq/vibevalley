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

// LiveSink is the narrow WebSocket writer interface used by RunMossSession.
type LiveSink interface {
	SendEvent(ctx context.Context, frame moss.LiveFrame) error
	SendBinary(ctx context.Context, frame []byte) error
	Close()
}

// LiveSource is the narrow WebSocket reader interface used by RunMossSession.
type LiveSource interface {
	Recv(ctx context.Context) (moss.Incoming, error)
}

type mossWriterSink struct{ w *moss.LiveWriter }

func (s mossWriterSink) SendEvent(ctx context.Context, frame moss.LiveFrame) error {
	return s.w.Send(ctx, frame)
}
func (s mossWriterSink) SendBinary(ctx context.Context, frame []byte) error {
	return s.w.SendBinary(ctx, frame)
}
func (s mossWriterSink) Close() { s.w.Close() }

type mossReaderSource struct{ r *moss.LiveReader }

func (s mossReaderSource) Recv(ctx context.Context) (moss.Incoming, error) {
	return s.r.Recv(ctx)
}

func connectMoss(ctx context.Context, rawURL, bearerToken, label string) (LiveSink, LiveSource, error) {
	w, r, err := moss.Connect(ctx, rawURL, bearerToken)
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
	sink LiveSink,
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

	// Dedicated reader goroutine managed by TaskGroup so Recv interleaves cleanly with 20ms ticks & outbound channel.
	tg := core.NewTaskGroup(legCtx)
	recvCh := make(chan recvResult, 16)
	tg.Go("voice.moss.recv", func(rctx context.Context) {
		for {
			msg, rerr := source.Recv(rctx)
			select {
			case recvCh <- recvResult{msg: msg, err: rerr}:
			case <-rctx.Done():
				return
			}
			if rerr != nil || msg.Kind == moss.IncomingClosed {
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
					if rr.err != nil || rr.msg.Kind == moss.IncomingClosed {
						return
					}
					if rr.msg.Kind == moss.IncomingText {
						effs, _ := sess.OnText(rr.msg.Text)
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

	finish := func(end SessionEnd, ferr error) (SessionEnd, error) {
		if (end.Kind == SessionEndClean && ctx.Err() != nil) || (ferr != nil && isWireCancelled(ferr)) {
			handler.StopAudio()
			gracefulHangup()
		}
		legCancel()
		sink.Close()
		tg.Shutdown(500 * time.Millisecond)
		return end, ferr
	}

	sendFrame := func(frame moss.LiveFrame) error {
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
		return finish(SessionEnd{}, err)
	}

	setupTimer := time.NewTimer(moss.SETUP_TIMEOUT)
	defer setupTimer.Stop()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()

	var liveSince time.Time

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
			return finish(SessionEnd{Kind: SessionEndClean}, nil)

		case <-setupC:
			return finish(SessionEnd{}, wireFailed("MOSS session setup timed out"))

		case rr := <-recvCh:
			if rr.err != nil {
				if ctx.Err() != nil {
					return finish(SessionEnd{Kind: SessionEndClean}, nil)
				}
				if sess.IsLive() && sess.SessionID() != "" {
					resume := sess.Resume()
					return finish(SessionEnd{Kind: SessionEndReconnect, ResumeSetup: &resume, Reason: rr.err.Error()}, nil)
				}
				return finish(SessionEnd{}, wireFailed(rr.err.Error()))
			}
			switch rr.msg.Kind {
			case moss.IncomingText:
				for _, ev := range handler.BeforeText(sess) {
					if err := sendFrame(ev); err != nil {
						return finish(SessionEnd{}, err)
					}
				}
				effects, err := sess.OnText(rr.msg.Text)
				if err != nil {
					return finish(SessionEnd{}, wireFailed(err.Error()))
				}
				for _, eff := range effects {
					switch eff.Kind {
					case moss.EffectSend:
						if err := sendFrame(eff.Frame); err != nil {
							return finish(SessionEnd{}, err)
						}
					case moss.EffectReady:
						if err := handler.OnReady(eff.SessionID, eff.OutputPCMRate); err != nil {
							return finish(SessionEnd{}, err)
						}
						if ctx.Err() != nil {
							return finish(SessionEnd{Kind: SessionEndClean}, nil)
						}
						liveSince = time.Now()
						handler.AfterReady()
					case moss.EffectWarning:
						slog.Warn("moss error event", "label", handler.Label(), "code", eff.Code, "message", eff.Message)
					case moss.EffectClosed:
						return finish(SessionEnd{Kind: SessionEndClean}, nil)
					case moss.EffectClosing:
						if eff.Reconnect != nil && *eff.Reconnect && sess.SessionID() != "" {
							resume := sess.Resume()
							reason := eff.Message
							if reason == "" {
								reason = "server requested reconnect"
							}
							return finish(SessionEnd{Kind: SessionEndReconnect, ResumeSetup: &resume, Reason: reason}, nil)
						}
						return finish(SessionEnd{Kind: SessionEndClean}, nil)
					default:
						if err := handler.OnEffect(eff); err != nil {
							return finish(SessionEnd{}, err)
						}
					}
				}

			case moss.IncomingAudio:
				frames, err := handler.OnAudio(sess, rr.msg.Audio)
				if err != nil {
					return finish(SessionEnd{}, err)
				}
				for _, ev := range frames {
					if err := sendFrame(ev); err != nil {
						return finish(SessionEnd{}, err)
					}
				}

			case moss.IncomingClosed:
				wasLive := sess.IsLive()
				// Ignore WS close code 1008 (policy violation / Rejected): never auto-resume on 1008.
				if wasLive && sess.SessionID() != "" &&
					(rr.msg.Closed.Kind == moss.ClosedDropped || rr.msg.Closed.Kind == moss.ClosedRetryLater) &&
					rr.msg.Closed.Code != 1008 {
					resume := sess.Resume()
					return finish(SessionEnd{Kind: SessionEndReconnect, ResumeSetup: &resume, Reason: fmt.Sprintf("closed(%d): %s", rr.msg.Closed.Code, rr.msg.Closed.Reason)}, nil)
				}
				if msg, isErr := rr.msg.Closed.IntoError(wasLive); isErr {
					return finish(SessionEnd{}, wireFailed(msg))
				}
				return finish(SessionEnd{Kind: SessionEndClean}, nil)
			}

		case msg, ok := <-outC:
			if !ok {
				outgoing = nil
				continue
			}
			for _, ev := range handler.OnOutbound(sess, msg) {
				if err := sendFrame(ev); err != nil {
					if !isWireCancelled(err) && sess.SessionID() != "" {
						resume := sess.Resume()
						return finish(SessionEnd{Kind: SessionEndReconnect, ResumeSetup: &resume, Reason: err.Error()}, nil)
					}
					return finish(SessionEnd{}, err)
				}
			}

		case <-tickC:
			if !liveSince.IsZero() && time.Since(liveSince) >= ProactiveRolloverAge && sess.SessionID() != "" {
				if rc, ok := handler.(RolloverChecker); ok && rc.CanRollover() {
					gracefulHangup()
					resume := sess.Resume()
					return finish(SessionEnd{Kind: SessionEndReconnect, ResumeSetup: &resume, Reason: "proactive 55m rollover", Proactive: true}, nil)
				}
			}
			tickRes, err := handler.OnTick(sess)
			if err != nil {
				return finish(SessionEnd{}, err)
			}
			if tickRes.PreEvent != nil {
				if err := sendFrame(*tickRes.PreEvent); err != nil {
					if !isWireCancelled(err) && sess.SessionID() != "" {
						resume := sess.Resume()
						return finish(SessionEnd{Kind: SessionEndReconnect, ResumeSetup: &resume, Reason: err.Error()}, nil)
					}
					return finish(SessionEnd{}, err)
				}
			}
			for _, tagged := range sess.PushMic(tickRes.MicBytes) {
				if err := sendBinary(tagged); err != nil {
					if !isWireCancelled(err) && sess.SessionID() != "" {
						resume := sess.Resume()
						return finish(SessionEnd{Kind: SessionEndReconnect, ResumeSetup: &resume, Reason: err.Error()}, nil)
					}
					return finish(SessionEnd{}, err)
				}
			}
			for _, ev := range tickRes.PostEvents {
				if err := sendFrame(ev); err != nil {
					if !isWireCancelled(err) && sess.SessionID() != "" {
						resume := sess.Resume()
						return finish(SessionEnd{Kind: SessionEndReconnect, ResumeSetup: &resume, Reason: err.Error()}, nil)
					}
					return finish(SessionEnd{}, err)
				}
			}
		}
	}
}

func isWireCancelled(err error) bool {
	var we *WireError
	return errors.As(err, &we) && we.Cancelled
}
