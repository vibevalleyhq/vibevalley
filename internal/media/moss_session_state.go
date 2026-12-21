package media

import (
	"fmt"
	"log/slog"
	"time"
)

type queuedChunk struct {
	chunk chunkRef
	start time.Duration
	end   time.Duration
}

type playbackState struct {
	pending     *audioContextData
	discardNext bool
	last        *chunkRef
	queue       []queuedChunk
	queuedEnd   time.Duration
	played      time.Duration
	finished    []turnRef
	ended       remembered
	seen        remembered
}

func newPlaybackState() playbackState {
	return playbackState{ended: newRemembered(), seen: newRemembered()}
}

func (p *playbackState) context(ctx audioContextData) error {
	if !mossIDOK(ctx.runID) || !mossIDOK(ctx.chunkID) || len(ctx.turnID) > IDBytes {
		return protocolErr("audio context ids are empty or too long")
	}
	if p.pending != nil {
		return protocolErr("two audio contexts arrived without audio between them")
	}
	p.discardNext = false
	if p.ended.contains(ctx.runID) || !p.seen.insert(ctx.runID+"\n"+ctx.chunkID) {
		p.discardNext = true
		return nil
	}
	cp := ctx
	p.pending = &cp
	return nil
}

func (p *playbackState) enqueue(chunk chunkRef, length time.Duration) {
	start := max(p.played, p.queuedEnd)
	p.queuedEnd = start + length
	cp := chunk
	p.last = &cp
	p.queue = append(p.queue, queuedChunk{chunk: chunk, start: start, end: p.queuedEnd})
}

func (p *playbackState) drain(receipts bool) []LiveFrame {
	var out []LiveFrame
	for len(p.queue) > 0 && p.queue[0].end <= p.played {
		done := p.queue[0]
		p.queue = p.queue[1:]
		if receipts {
			ch := done.chunk
			out = append(out, LiveFrame{event: clientEvent{action: "playback.chunk.completed", chunkPlayed: &ch}})
		}
	}
	busy := func(run string) bool {
		for _, q := range p.queue {
			if q.chunk.RunID == run {
				return true
			}
		}
		return p.pending != nil && p.pending.runID == run
	}
	waiting := make([]turnRef, 0, len(p.finished))
	for _, turn := range p.finished {
		if busy(turn.RunID) {
			waiting = append(waiting, turn)
			continue
		}
		p.ended.insert(turn.RunID)
		if receipts {
			t := turn
			out = append(out, LiveFrame{event: clientEvent{action: "playback.completed", playbackDone: &t}})
		}
	}
	p.finished = waiting
	return out
}

func (p *playbackState) cut(run string, receipts bool) []Effect {
	drained := p.drain(receipts)
	out := make([]Effect, 0, len(drained)+4)
	for _, f := range drained {
		out = append(out, Effect{Kind: EffectSend, Frame: f})
	}
	hits := func(r string) bool { return run == "" || r == run }
	queued := false
	for _, q := range p.queue {
		if hits(q.chunk.RunID) {
			queued = true
			break
		}
	}
	pending := p.pending != nil && hits(p.pending.runID)
	finished := false
	for _, t := range p.finished {
		if hits(t.RunID) {
			finished = true
			break
		}
	}
	if !queued && !pending && !finished {
		if run != "" {
			p.ended.insert(run)
		}
		return out
	}

	type stoppedTurn struct {
		turn  turnRef
		heard time.Duration
	}
	var stopped []stoppedTurn
	hasStopped := func(runID string) bool {
		for _, st := range stopped {
			if st.turn.RunID == runID {
				return true
			}
		}
		return false
	}

	if queued {
		out = append([]Effect{{Kind: EffectFlush}}, out...)
		oldQueue := p.queue
		p.queue = nil
		for i, q := range oldQueue {
			if hasStopped(q.chunk.RunID) {
				continue
			}
			var heard time.Duration
			if i == 0 && p.played > q.start {
				heard = min(p.played-q.start, q.end-q.start)
			}
			stopped = append(stopped, stoppedTurn{
				turn:  turnRef{RunID: q.chunk.RunID, TurnID: q.chunk.TurnID},
				heard: heard,
			})
		}
		p.queuedEnd = p.played
		p.last = nil
	}

	if pending && p.pending != nil {
		pend := p.pending
		p.pending = nil
		p.discardNext = true
		if !hasStopped(pend.runID) {
			stopped = append(stopped, stoppedTurn{turn: pend.turn(), heard: 0})
		}
	}

	cutSet := make(map[string]struct{}, len(stopped))
	for _, st := range stopped {
		cutSet[st.turn.RunID] = struct{}{}
	}
	keptFinished := p.finished[:0]
	for _, t := range p.finished {
		if _, wasCut := cutSet[t.RunID]; !wasCut && !hits(t.RunID) {
			keptFinished = append(keptFinished, t)
		}
	}
	p.finished = keptFinished

	if run != "" {
		p.ended.insert(run)
	}
	for _, st := range stopped {
		p.ended.insert(st.turn.RunID)
		if receipts {
			runID := st.turn.RunID
			turnID := st.turn.TurnID
			playedMs := uint64(st.heard / time.Millisecond)
			out = append(out, Effect{
				Kind: EffectSend,
				Frame: LiveFrame{event: clientEvent{
					action: "playback.stopped",
					playbackStopped: &struct {
						runID         string
						turnID        string
						playedAudioMs uint64
					}{runID: runID, turnID: turnID, playedAudioMs: playedMs},
				}},
			})
		}
	}
	return out
}

type callTracker struct {
	seen      remembered
	cancelled remembered
	open      map[string]struct{}
	answered  map[string]struct{}
}

func newCallTracker() callTracker {
	return callTracker{
		seen:      newRemembered(),
		cancelled: newRemembered(),
		open:      make(map[string]struct{}),
		answered:  make(map[string]struct{}),
	}
}

func (c *callTracker) offer(call ToolCall) (ToolCall, bool) {
	if !mossIDOK(call.CallID) {
		slog.Warn("MOSS tool call id is empty or too long; ignored", "len", len(call.CallID))
		return ToolCall{}, false
	}
	if !c.seen.insert(call.CallID) {
		return ToolCall{}, false
	}
	c.open[call.CallID] = struct{}{}
	return call, true
}

func (c *callTracker) cancel(callID string) bool {
	fresh := c.cancelled.insert(callID)
	_, wasOpen := c.open[callID]
	delete(c.open, callID)
	_, wasAnswered := c.answered[callID]
	delete(c.answered, callID)
	return fresh && (wasOpen || wasAnswered || c.seen.contains(callID))
}

func (c *callTracker) answer(callID string) (bool, error) {
	if c.cancelled.contains(callID) {
		return false, nil
	}
	if _, ok := c.open[callID]; !ok {
		return false, &SessionError{Kind: SessionErrUnknownCall, Detail: callID}
	}
	delete(c.open, callID)
	c.answered[callID] = struct{}{}
	return true, nil
}

func (c *callTracker) acknowledged(callID string) bool {
	if _, ok := c.answered[callID]; !ok {
		return false
	}
	delete(c.answered, callID)
	return true
}

// Session is the Sans-IO MOSS Live call/audio state machine.
type Session struct {
	setup     Setup
	phase     sessionPhase
	sessionID string
	resumed   bool
	paused    bool
	media     mediaConfiguredData
	mic       bool
	playback  playbackState
	calls     callTracker
	micBuf    []byte
	usage     *SessionUsage
}

// NewSession validates setup against MOSS limits and returns the Session along with its
// initial attach_session LiveFrame.
func NewSession(setup Setup) (*Session, LiveFrame, error) {
	setup = setup.clone()
	if setup.attach.MemoryScope == MemoryScopeUser && setup.endpoint.user == "" {
		lim := newLimit("memory_scope", "user", "a stable Endpoint user")
		return nil, LiveFrame{}, &SessionError{Kind: SessionErrLimit, Detail: lim.Error(), Cause: lim}
	}
	su := clientEvent{action: "session.update", session: &setup.session}
	if err := su.check(); err != nil {
		return nil, LiveFrame{}, &SessionError{Kind: SessionErrLimit, Detail: err.Error(), Cause: err}
	}
	mc := clientEvent{action: "media.configure", media: &setup.media}
	if err := mc.check(); err != nil {
		return nil, LiveFrame{}, &SessionError{Kind: SessionErrLimit, Detail: err.Error(), Cause: err}
	}
	if setup.voice != "" {
		cv := clientEvent{action: "change_voice", voiceName: setup.voice}
		if err := cv.check(); err != nil {
			return nil, LiveFrame{}, &SessionError{Kind: SessionErrLimit, Detail: err.Error(), Cause: err}
		}
	}
	if setup.context != nil {
		cc := clientEvent{action: "client_context.update", context: setup.context}
		if err := cc.check(); err != nil {
			return nil, LiveFrame{}, &SessionError{Kind: SessionErrLimit, Detail: err.Error(), Cause: err}
		}
	}

	attachCopy := setup.attach
	first := LiveFrame{event: clientEvent{action: "attach_session", attach: &attachCopy}}
	return &Session{
		setup:    setup,
		phase:    phaseAttaching,
		playback: newPlaybackState(),
		calls:    newCallTracker(),
	}, first, nil
}

// Resume returns the same Setup aimed at this session's session_id.
func (s *Session) Resume() Setup {
	cp := s.setup.clone()
	if s.sessionID != "" {
		cp.attach.SessionID = s.sessionID
	}
	return cp
}

// URL returns the WebSocket URL for this Session.
func (s *Session) URL() string { return s.setup.endpoint.url() }

// IsLive reports whether setup handshake completed and the session is live.
func (s *Session) IsLive() bool { return s.phase == phaseLive }

// IsPaused reports whether the session is currently in MOSS-Live-1.1 server-side standby.
func (s *Session) IsPaused() bool { return s.paused }

// SessionID returns the server-assigned session_id once attached, or empty string before attach.
func (s *Session) SessionID() string { return s.sessionID }

// Resumed reports whether MOSS continued the session requested in attach.SessionID.
func (s *Session) Resumed() bool { return s.resumed }

// Usage returns the final SessionUsage once session.closed arrives, or nil beforehand.
func (s *Session) Usage() *SessionUsage { return s.usage }

// VideoStreamNegotiated reports whether media.configured confirmed a realtime video stream codec.
func (s *Session) VideoStreamNegotiated() bool { return s.media.hasNegotiatedVideoStream() }

// OnText processes one inbound WebSocket JSON text frame and returns resulting Effects.
func (s *Session) OnText(raw string) ([]Effect, error) {
	ev, err := decodeServerEvent(raw)
	if err != nil {
		return nil, &SessionError{Kind: SessionErrDecode, Detail: err.Error(), Cause: err}
	}
	if ev.kind == serverEventUnknown {
		if s.setup.attach.Delegation == delegationClient && s.phase != phaseClosed {
			inbound, decErr := DecodeInbound(raw)
			if decErr != nil {
				return nil, protocolErr(decErr.Error())
			}
			if inbound.Kind != InboundOther {
				return []Effect{{Kind: EffectDelegationEvent, DelegationEvent: &inbound}}, nil
			}
		}
		act := actionOf(raw)
		if act == "" {
			act = "?"
		}
		slog.Debug("MOSS frame this client does not know; ignored", "action", act)
		return nil, nil
	}

	forwardLiveError := s.setup.attach.Delegation == delegationClient && s.phase == phaseLive && ev.kind == serverEventError
	effects, err := s.onEvent(ev)
	if err != nil {
		return nil, err
	}
	if forwardLiveError {
		if inbound, decErr := DecodeInbound(raw); decErr == nil && inbound.Kind == InboundError {
			effects = append(effects, Effect{Kind: EffectDelegationEvent, DelegationEvent: &inbound})
		}
	}
	return effects, nil
}

func (s *Session) onEvent(ev serverEvent) ([]Effect, error) {
	if s.phase == phaseClosed || ev.kind == serverEventUnknown {
		return nil, nil
	}
	var out []Effect
	if ev.kind == serverEventClosed {
		s.phase = phaseClosed
		u := ev.closed.usage
		s.usage = &u
		sid := ev.closed.sessionID
		if sid == "" {
			sid = s.sessionID
		}
		out = append(out, Effect{Kind: EffectClosed, SessionID: sid, Usage: &u})
		return out, nil
	}
	if ev.kind == serverEventClosing {
		s.phase = phaseClosing
		out = append(out, Effect{
			Kind:      EffectClosing,
			CodeOpt:   ev.closing.code,
			Reason:    ev.closing.reason,
			Reconnect: ev.closing.reconnect,
		})
		return out, nil
	}
	if s.phase == phaseClosing {
		return nil, nil
	}

	switch s.phase {
	case phaseAttaching:
		if ev.kind == serverEventAttached {
			if err := s.handleAttached(ev.attached, &out); err != nil {
				return nil, err
			}
			return out, nil
		}
	case phaseVoicing:
		if ev.kind == serverEventVoiceChanged {
			s.sendConfigure(&out)
			return out, nil
		}
	case phaseConfiguring:
		if ev.kind == serverEventSessionUpdated {
			if ev.acknowledged.errMsg != nil {
				return nil, &SessionError{Kind: SessionErrRefused, Detail: *ev.acknowledged.errMsg}
			}
			s.phase = phaseNegotiating
			mc := s.setup.media.clone()
			out = append(out, Effect{
				Kind:  EffectSend,
				Frame: LiveFrame{event: clientEvent{action: "media.configure", media: &mc}},
			})
			return out, nil
		}
	case phaseNegotiating:
		if ev.kind == serverEventMediaConfigured {
			if err := s.handleNegotiated(ev.mediaConfigured, &out); err != nil {
				return nil, err
			}
			return out, nil
		}
	case phaseLive:
		if err := s.handleLive(ev, &out); err != nil {
			return nil, err
		}
		return out, nil
	}

	switch ev.kind {
	case serverEventError:
		return nil, &SessionError{
			Kind:   SessionErrRefused,
			Detail: fmt.Sprintf("%s: %s", ev.errFrame.code, ev.errFrame.message),
		}
	case serverEventAudioContext, serverEventToolCall, serverEventResponseDone,
		serverEventAttached, serverEventSessionUpdated, serverEventMediaConfigured:
		return nil, protocolErr("a frame arrived out of setup order")
	default:
		return out, nil
	}
}
