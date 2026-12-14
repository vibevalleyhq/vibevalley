package moss

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

const (
	// SETUP_TIMEOUT is how long session setup may take before the caller gives up.
	SETUP_TIMEOUT = 20 * time.Second
	// CloseDrainTimeout is the MOSS-Live-1.1 5-second window to wait for session.closed after session.close.
	CloseDrainTimeout  = 5 * time.Second
	rememberedCapacity = 512
)

// Setup configures everything a MOSS Live Session asks for.
// Session.Resume returns a cloned Setup with attach.SessionID filled in.
type Setup struct {
	endpoint endpoint
	attach   attachPayload
	voice    string
	session  sessionPatch
	media    mediaConfig
	context  *clientContext
	mic      bool
}

func newBaseSetup(ep endpoint) Setup {
	return Setup{
		endpoint: ep,
		attach:   defaultAttachPayload(),
		mic:      true,
	}
}

// CallSetup configures a two-way MOSS Live voice call
// (16 kHz PCM16 uplink, 48 kHz PCM16 downlink, client playback receipts).
func CallSetup(model LiveModel) Setup {
	s := newBaseSetup(newEndpoint(model))
	outRate := uint32(48_000)
	pb := playbackModeClient
	s.media = mediaConfig{
		OutputAudio: &outputAudio{Format: outputFormatPCM16, SampleRate: &outRate},
		InputAudio:  &inputAudio{Format: inputFormatPCM16},
		Playback:    &pb,
	}
	return s
}

// DictationSetup configures a dictation-only MOSS Live ASR session
// (16 kHz PCM16 uplink, server playback, empty tool list).
func DictationSetup(model LiveModel) Setup {
	s := newBaseSetup(newEndpoint(model))
	emptyTools := []toolSpec{}
	s.session.tools = &emptyTools
	pb := playbackModeServer
	s.media = mediaConfig{
		InputAudio: &inputAudio{Format: inputFormatPCM16},
		Playback:   &pb,
	}
	return s
}

func (s Setup) clone() Setup {
	cp := s
	cp.session = s.session.clone()
	cp.media = s.media.clone()
	if s.context != nil {
		c := *s.context
		cp.context = &c
	}
	return cp
}

// WithPersona configures the persona name and prompt (truncated to PersonaPromptChars runes).
func (s Setup) WithPersona(name, prompt string) Setup {
	s = s.clone()
	s.session.persona = personaPatch{
		state: patchSet,
		value: persona{Name: name, Prompt: takeRunes(prompt, PersonaPromptChars)},
	}
	return s
}

// WithInstructions sets the initial session instructions (truncated to InstructionsChars runes).
func (s Setup) WithInstructions(text string) Setup {
	s = s.clone()
	clipped := takeRunes(text, InstructionsChars)
	s.session.instructions = &clipped
	return s
}

// WithReplyLanguage sets session.reply_language (e.g. "zh", "en", or "auto"; rejects "zh-CN").
func (s Setup) WithReplyLanguage(lang string) Setup {
	s = s.clone()
	v := strings.TrimSpace(lang)
	s.session.replyLanguage = &v
	return s
}

// WithScenario sets session.scenario preset ("eager", "normal", "cautious") and description.
func (s Setup) WithScenario(preset ScenarioPreset, description string) Setup {
	s = s.clone()
	s.session.scenario = &ScenarioConfig{
		Preset:      preset,
		Description: takeRunes(description, ScenarioDescChars),
	}
	return s
}

// WithIdleStandby sets session.idle_timeout_s (5..60s, or 0 to disable) and optional wake_policy.
func (s Setup) WithIdleStandby(timeoutSeconds uint32, policy *WakePolicy) Setup {
	s = s.clone()
	ts := timeoutSeconds
	s.session.idleTimeoutS = &ts
	if policy != nil {
		wp := *policy
		if wp.VADThreshold != nil {
			th := *wp.VADThreshold
			wp.VADThreshold = &th
		}
		s.session.wakePolicy = &wp
	}
	return s
}

// WithSyncTool registers a synchronous function tool on the session.
func (s Setup) WithSyncTool(name, description string, parameters any) (Setup, error) {
	s = s.clone()
	tool, err := newFunctionTool(name, description, parameters, executionModeSync)
	if err != nil {
		return s, newLimit("tool parameters", err, "valid JSON schema")
	}
	if s.session.tools == nil {
		list := []toolSpec{tool}
		s.session.tools = &list
	} else {
		list := append(*s.session.tools, tool)
		s.session.tools = &list
	}
	return s, nil
}

// WithReadOnlySyncTool registers a read-only synchronous function tool on the session.
func (s Setup) WithReadOnlySyncTool(name, description string, parameters any) (Setup, error) {
	s = s.clone()
	tool, err := newFunctionTool(name, description, parameters, executionModeSync)
	if err != nil {
		return s, newLimit("tool parameters", err, "valid JSON schema")
	}
	tool = tool.withReadOnly()
	if s.session.tools == nil {
		list := []toolSpec{tool}
		s.session.tools = &list
	} else {
		list := append(*s.session.tools, tool)
		s.session.tools = &list
	}
	return s, nil
}

// WithTimeZone sets the client IANA time zone (ignored when blank).
func (s Setup) WithTimeZone(tz string) Setup {
	s = s.clone()
	if strings.TrimSpace(tz) != "" {
		s.context = &clientContext{TimeZone: tz}
	}
	return s
}

// WithVoice sets the voice name requested via change_voice during setup.
func (s Setup) WithVoice(voiceName string) Setup {
	s = s.clone()
	s.voice = voiceName
	return s
}

// WithBaseURL overrides the realtime WebSocket base URL (defaults to moss.LiveURL).
func (s Setup) WithBaseURL(rawURL string) Setup {
	s = s.clone()
	if trimmed := strings.TrimSpace(rawURL); trimmed != "" {
		s.endpoint.baseURL = trimmed
	}
	return s
}

// WithUser sets the stable end-user identifier carried in the connection URL.
func (s Setup) WithUser(user string) Setup {
	s = s.clone()
	s.endpoint.user = user
	return s
}

// WithMemoryScope sets MemoryScopeSession or MemoryScopeUser.
func (s Setup) WithMemoryScope(scope MemoryScope) Setup {
	s = s.clone()
	s.attach.MemoryScope = scope
	return s
}

// WithClientDelegation enables delegation: {"type":"client"} on attach_session.
func (s Setup) WithClientDelegation() Setup {
	s = s.clone()
	s.attach.Delegation = delegationClient
	return s
}

// WithServerDelegation enables delegation: {"type":"server"} on attach_session.
func (s Setup) WithServerDelegation() Setup {
	s = s.clone()
	s.attach.Delegation = delegationServer
	return s
}

// WithAudioProfile configures the media.configure audio profile (standard or low).
func (s Setup) WithAudioProfile(profile AudioProfile) Setup {
	s = s.clone()
	p := profile
	s.media.Profile = &p
	return s
}

// WithVideo configures MOSS-Live-1.1 realtime video parameters in media.configure.
func (s Setup) WithVideo(video VideoConfig) Setup {
	s = s.clone()
	v := video.Clone()
	s.media.Video = &v
	return s
}

// URL returns the WebSocket endpoint URL for this Setup.
func (s Setup) URL() string { return s.endpoint.url() }

// AttachSessionID returns the session_id configured for resume (empty for a fresh session).
func (s Setup) AttachSessionID() string { return s.attach.SessionID }

type sessionPhase int

const (
	phaseAttaching sessionPhase = iota
	phaseVoicing
	phaseConfiguring
	phaseNegotiating
	phaseLive
	phaseClosing
	phaseClosed
)

// EffectKind identifies the variant of a Sans-IO Effect returned by Session.
type EffectKind int

const (
	EffectSend EffectKind = iota
	EffectReady
	EffectPlay
	EffectFlush
	EffectSpeechStarted
	EffectInputCompleted
	EffectResponseEnded
	EffectToolCall
	EffectToolCancelled
	EffectDelegationEvent
	EffectInputTranscript
	EffectOutputTranscript
	EffectPaused
	EffectResumed
	EffectWarning
	EffectClosing
	EffectClosed
)

// Effect is a side-effect instruction produced by Session for the caller to execute.
type Effect struct {
	Kind EffectKind

	// EffectSend
	Frame LiveFrame

	// EffectReady
	SessionID     string
	OutputPCMRate *uint32

	// EffectPlay
	Audio  []byte
	Length time.Duration

	// EffectInputCompleted / EffectResponseEnded
	RunID   string
	Outcome string

	// EffectToolCall
	ToolCall *ToolCall

	// EffectToolCancelled / EffectPaused / EffectResumed
	CallID   string
	Reason   *string
	PausedMs uint64

	// EffectDelegationEvent
	DelegationEvent *InboundEvent

	// EffectInputTranscript / EffectOutputTranscript
	Text    string
	Turn    *string
	IsFinal bool

	// EffectWarning / EffectClosing
	Code      string
	CodeOpt   *string
	Message   string
	Reconnect *bool

	// EffectClosed
	Usage *SessionUsage
}

// SessionErrorKind categorizes errors produced by Session.
type SessionErrorKind string

const (
	SessionErrRefused     SessionErrorKind = "refused"
	SessionErrProtocol    SessionErrorKind = "protocol"
	SessionErrDecode      SessionErrorKind = "decode"
	SessionErrLimit       SessionErrorKind = "limit"
	SessionErrNotLive     SessionErrorKind = "not_live"
	SessionErrUnknownCall SessionErrorKind = "unknown_call"
)

// SessionError is returned by Session methods when a protocol rule or limit is violated.
type SessionError struct {
	Kind   SessionErrorKind
	Detail string
	Cause  error
}

func (e *SessionError) Error() string {
	if e == nil {
		return ""
	}
	switch e.Kind {
	case SessionErrRefused:
		return fmt.Sprintf("MOSS refused the session: %s", e.Detail)
	case SessionErrProtocol:
		return fmt.Sprintf("MOSS broke the realtime protocol: %s", e.Detail)
	case SessionErrDecode, SessionErrLimit:
		if e.Cause != nil {
			return e.Cause.Error()
		}
		return e.Detail
	case SessionErrNotLive:
		return "the MOSS session is not live"
	case SessionErrUnknownCall:
		return fmt.Sprintf("MOSS never asked for tool call `%s`", e.Detail)
	default:
		return e.Detail
	}
}

func (e *SessionError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// SessionErrorKindOf extracts the SessionErrorKind when err wraps *SessionError.
func SessionErrorKindOf(err error) (SessionErrorKind, bool) {
	var se *SessionError
	if errors.As(err, &se) && se != nil {
		return se.Kind, true
	}
	return "", false
}

func protocolErr(what string) *SessionError {
	return &SessionError{Kind: SessionErrProtocol, Detail: what}
}

func idOK(id string) bool { return len(id) > 0 && len(id) <= IDBytes }

type remembered struct {
	order []string
	set   map[string]struct{}
}

func newRemembered() remembered {
	return remembered{set: make(map[string]struct{})}
}

func (r *remembered) insert(key string) bool {
	if _, ok := r.set[key]; ok {
		return false
	}
	if len(r.order) == rememberedCapacity {
		old := r.order[0]
		copy(r.order, r.order[1:])
		r.order = r.order[:len(r.order)-1]
		delete(r.set, old)
	}
	r.order = append(r.order, key)
	r.set[key] = struct{}{}
	return true
}

func (r *remembered) contains(key string) bool {
	_, ok := r.set[key]
	return ok
}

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
	if !idOK(ctx.runID) || !idOK(ctx.chunkID) || len(ctx.turnID) > IDBytes {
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
	if !idOK(call.CallID) {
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
