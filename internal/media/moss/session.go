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
	// SetupTimeout is a Go-cased alias for SETUP_TIMEOUT.
	SetupTimeout = SETUP_TIMEOUT

	// MaxAutoResumeAttempts is the bounded number of automatic Session.Resume retries after a live drop.
	MaxAutoResumeAttempts = 3
	// WSCloseCodeRefused (1008) indicates policy/option refusal and must never be auto-resumed.
	WSCloseCodeRefused uint16 = 1008

	// SilenceGuardTimeout is the 5-minute idle auto-hangup guardrail when neither human speech,
	// AI audio, nor delegations are active.
	SilenceGuardTimeout = 5 * time.Minute
	// SilenceGuardTickInterval is the standard 20ms uplink tick period.
	SilenceGuardTickInterval = 20 * time.Millisecond
	// SilenceGuardTicks is the number of 20ms silent ticks in 5 minutes (15,000).
	SilenceGuardTicks uint64 = 15_000

	rememberedCapacity = 512
)

// AutoResumeBackoffs defines the growing pause before each of the 3 automatic resume attempts.
var AutoResumeBackoffs = [MaxAutoResumeAttempts]time.Duration{
	800 * time.Millisecond,
	2 * time.Second,
	4 * time.Second,
}

// ResumePolicy enforces the 3x bounded auto-resume rule, refusing reconnects on WS close code 1008.
type ResumePolicy struct {
	attempts int
}

// NewResumePolicy constructs a fresh ResumePolicy.
func NewResumePolicy() *ResumePolicy {
	return &ResumePolicy{}
}

// ShouldAutoResume returns whether the caller should reconnect using Session.Resume and the backoff pause.
// WS close code 1008 (policy/refused) is always ignored (returns false, 0).
func (p *ResumePolicy) ShouldAutoResume(wasLive bool, closeCode uint16, serverRequestedReconnect bool) (bool, time.Duration) {
	if closeCode == WSCloseCodeRefused {
		return false, 0
	}
	if !wasLive && !serverRequestedReconnect {
		return false, 0
	}
	if p.attempts >= MaxAutoResumeAttempts {
		return false, 0
	}
	backoff := AutoResumeBackoffs[p.attempts]
	p.attempts++
	return true, backoff
}

// Reset clears the attempt counter once a resumed session reaches Live again.
func (p *ResumePolicy) Reset() {
	p.attempts = 0
}

// Attempts returns how many auto-resume attempts have been consumed since the last Reset.
func (p *ResumePolicy) Attempts() int {
	return p.attempts
}

// SilenceGuard tracks continuous silence with no active in-flight audio or delegations
// to enforce the 5-minute auto-hangup guardrail.
type SilenceGuard struct {
	timeout      time.Duration
	maxTicks     uint64
	lastActivity time.Time
	idleTicks    uint64
}

// NewSilenceGuard creates a SilenceGuard with the given timeout (defaults to SilenceGuardTimeout = 5m).
func NewSilenceGuard(timeout time.Duration) *SilenceGuard {
	if timeout <= 0 {
		timeout = SilenceGuardTimeout
	}
	ticks := uint64(timeout / SilenceGuardTickInterval)
	if ticks == 0 {
		ticks = 1
	}
	return &SilenceGuard{
		timeout:  timeout,
		maxTicks: ticks,
	}
}

// RecordActivity resets the silence clock and tick counter.
func (g *SilenceGuard) RecordActivity(now time.Time) {
	g.lastActivity = now
	g.idleTicks = 0
}

// Check evaluates wall-clock silence; returns true when silence reached the guardrail timeout
// with no in-flight reply, pending audio, or active delegations.
func (g *SilenceGuard) Check(now time.Time, hasInFlight, hasPendingAudio, hasActiveDelegations bool) bool {
	if hasInFlight || hasPendingAudio || hasActiveDelegations {
		g.lastActivity = now
		g.idleTicks = 0
		return false
	}
	if g.lastActivity.IsZero() {
		g.lastActivity = now
		return false
	}
	return now.Sub(g.lastActivity) >= g.timeout
}

// Tick advances the 20ms tick counter; returns true when consecutive idle ticks reach maxTicks (15,000 for 5m).
func (g *SilenceGuard) Tick(hasInFlight, hasPendingAudio, hasActiveDelegations bool) bool {
	if hasInFlight || hasPendingAudio || hasActiveDelegations {
		g.idleTicks = 0
		return false
	}
	g.idleTicks++
	return g.idleTicks >= g.maxTicks
}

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
	inRate := uint32(16_000)
	pb := playbackModeClient
	s.media = mediaConfig{
		OutputAudio: &outputAudio{Format: outputFormatPCM16, SampleRate: &outRate},
		InputAudio:  &inputAudio{Format: inputFormatPCM16, SampleRate: &inRate},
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
	inRate := uint32(16_000)
	pb := playbackModeServer
	s.media = mediaConfig{
		InputAudio: &inputAudio{Format: inputFormatPCM16, SampleRate: &inRate},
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
		value: persona{
			Name:   name,
			Prompt: takeRunes(prompt, PersonaPromptChars),
		},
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

// WithAudioProfile configures the media.configure audio profile (default or low).
func (s Setup) WithAudioProfile(profile AudioProfile) Setup {
	s = s.clone()
	p := profile
	s.media.Profile = &p
	return s
}

// WithVideoStream configures realtime video stream parameters in media.configure.
func (s Setup) WithVideoStream(video VideoStreamConfig) Setup {
	s = s.clone()
	v := video
	s.media.VideoStream = &v
	return s
}

// URL returns the WebSocket endpoint URL for this Setup.
func (s Setup) URL() string {
	return s.endpoint.url()
}

// AttachSessionID returns the session_id configured for resume (empty for a fresh session).
func (s Setup) AttachSessionID() string {
	return s.attach.SessionID
}

type sessionPhase int

const (
	phaseAttaching sessionPhase = iota
	phaseVoicing
	phaseConfiguring
	phaseNegotiating
	phaseLive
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
	EffectResponseEnded
	EffectToolCall
	EffectToolCancelled
	EffectDelegationEvent
	EffectInputTranscript
	EffectOutputTranscript
	EffectWarning
	EffectClosing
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

	// EffectResponseEnded
	RunID string

	// EffectToolCall
	ToolCall *ToolCall

	// EffectToolCancelled
	CallID string
	Reason *string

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

func idOK(id string) bool {
	return len(id) > 0 && len(id) <= IDBytes
}

type remembered struct {
	order []string
	set   map[string]struct{}
}

func newRemembered() remembered {
	return remembered{
		set: make(map[string]struct{}),
	}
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
	return playbackState{
		ended: newRemembered(),
		seen:  newRemembered(),
	}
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
	start := p.queuedEnd
	if p.played > start {
		start = p.played
	}
	p.queuedEnd = start + length
	cp := chunk
	p.last = &cp
	p.queue = append(p.queue, queuedChunk{
		chunk: chunk,
		start: start,
		end:   p.queuedEnd,
	})
}

func (p *playbackState) drain(receipts bool) []LiveFrame {
	var out []LiveFrame
	for len(p.queue) > 0 && p.queue[0].end <= p.played {
		done := p.queue[0]
		p.queue = p.queue[1:]
		if receipts {
			ch := done.chunk
			out = append(out, LiveFrame{event: clientEvent{
				action:      "playback.chunk.completed",
				chunkPlayed: &ch,
			}})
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
			out = append(out, LiveFrame{event: clientEvent{
				action:       "playback.completed",
				playbackDone: &t,
			}})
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
	hits := func(r string) bool {
		return run == "" || r == run
	}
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
				heard = p.played - q.start
				span := q.end - q.start
				if heard > span {
					heard = span
				}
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
			stopped = append(stopped, stoppedTurn{
				turn:  pend.turn(),
				heard: 0,
			})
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
					}{
						runID:         runID,
						turnID:        turnID,
						playedAudioMs: playedMs,
					},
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
// Feed it what the socket and the player report; execute the Effects it returns.
type Session struct {
	setup     Setup
	phase     sessionPhase
	sessionID string
	resumed   bool
	media     mediaConfiguredData
	mic       bool
	playback  playbackState
	calls     callTracker
	micBuf    []byte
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
func (s *Session) URL() string {
	return s.setup.endpoint.url()
}

// IsLive reports whether setup handshake completed and the session is live.
func (s *Session) IsLive() bool {
	return s.phase == phaseLive
}

// SessionID returns the server-assigned session_id once attached, or empty string before attach.
func (s *Session) SessionID() string {
	return s.sessionID
}

// Resumed reports whether MOSS continued the session requested in attach.SessionID.
func (s *Session) Resumed() bool {
	return s.resumed
}

// VideoStreamNegotiated reports whether media.configured confirmed a realtime video stream.
func (s *Session) VideoStreamNegotiated() bool {
	return s.media.videoStream != nil
}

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
	if ev.kind == serverEventClosing {
		s.phase = phaseClosed
		out = append(out, Effect{
			Kind:      EffectClosing,
			CodeOpt:   ev.closing.code,
			Reason:    ev.closing.reason,
			Reconnect: ev.closing.reconnect,
		})
		return out, nil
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

	// Non-live phase fallbacks matching crates/media/src/moss/session.rs.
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

// OnBinary processes one downlink binary audio frame paired with the preceding response.audio.context.
func (s *Session) OnBinary(audio []byte) ([]Effect, error) {
	if s.phase != phaseLive {
		return nil, protocolErr("audio arrived before setup finished")
	}
	if s.playback.discardNext {
		s.playback.discardNext = false
		return nil, nil
	}
	output := s.media.output()
	if s.playback.pending == nil {
		if output.Format == outputFormatMP3 && s.playback.last != nil {
			cp := append([]byte(nil), audio...)
			return []Effect{{Kind: EffectPlay, Audio: cp, Length: 0}}, nil
		}
		return nil, protocolErr("audio arrived without response.audio.context")
	}
	ctx := *s.playback.pending
	s.playback.pending = nil

	var length time.Duration
	if ctx.durationMs != nil {
		length = time.Duration(*ctx.durationMs) * time.Millisecond
	} else if rate, isPCM := output.pcmRate(); isPCM {
		if len(audio) == 0 || len(audio)%2 != 0 {
			return nil, protocolErr("PCM audio is empty or splits a sample")
		}
		length = PCM16Duration(len(audio), rate)
	} else {
		return nil, protocolErr("compressed audio arrived without duration_ms")
	}

	s.playback.enqueue(ctx.chunk(), length)
	cp := append([]byte(nil), audio...)
	out := []Effect{{Kind: EffectPlay, Audio: cp, Length: length}}
	if length == 0 {
		for _, f := range s.receipts() {
			out = append(out, Effect{Kind: EffectSend, Frame: f})
		}
	}
	return out, nil
}

// OnPlayed advances the rendered playback position and returns any playback receipts now due.
func (s *Session) OnPlayed(position time.Duration) []LiveFrame {
	if position > s.playback.played {
		s.playback.played = position
	}
	return s.receipts()
}

func (s *Session) uplink(audio []byte) ([]byte, bool) {
	if s.phase != phaseLive {
		return nil, false
	}
	if s.mic {
		return encodeAudioFrame(audio), true
	}
	isOpus := s.media.inputAudio != nil && s.media.inputAudio.Format == inputFormatOpus
	if isOpus {
		return nil, false
	}
	return encodeSilentAudioFrame(len(audio)), true
}

// PushMic buffers captured 16 kHz mono PCM16 bytes and yields tagged 20 ms (640-byte payload) uplink frames.
func (s *Session) PushMic(pcm []byte) [][]byte {
	if s.phase != phaseLive {
		return nil
	}
	if len(pcm) > 0 {
		s.micBuf = append(s.micBuf, pcm...)
	}
	var frames [][]byte
	for len(s.micBuf) >= uplinkFrameBytes {
		chunk := s.micBuf[:uplinkFrameBytes]
		if tagged, ok := s.uplink(chunk); ok {
			frames = append(frames, tagged)
		}
		remaining := len(s.micBuf) - uplinkFrameBytes
		copy(s.micBuf, s.micBuf[uplinkFrameBytes:])
		s.micBuf = s.micBuf[:remaining]
	}
	return frames
}

// SetMic updates the microphone state and returns a mic_state frame when live and changed.
func (s *Session) SetMic(enabled bool) (LiveFrame, bool) {
	if s.phase != phaseLive || s.mic == enabled {
		return LiveFrame{}, false
	}
	s.mic = enabled
	return LiveFrame{event: clientEvent{action: "mic_state", micEnabled: enabled}}, true
}

// AppendInstructions encodes a validated session.instructions.append frame for hot context updates.
func (s *Session) AppendInstructions(eventID, content string) (LiveFrame, error) {
	if s.phase != phaseLive {
		return LiveFrame{}, &SessionError{Kind: SessionErrNotLive}
	}
	evID := eventID
	ce := clientEvent{
		action: "session.instructions.append",
		append: &appendPayload{
			Content: content,
			EventID: &evID,
		},
	}
	if err := ce.check(); err != nil {
		return LiveFrame{}, &SessionError{Kind: SessionErrLimit, Detail: err.Error(), Cause: err}
	}
	return LiveFrame{event: ce}, nil
}

// AppendCommentary encodes a validated session.commentary.append frame for the active session.
func (s *Session) AppendCommentary(eventID, content string) (LiveFrame, error) {
	if s.phase != phaseLive {
		return LiveFrame{}, &SessionError{Kind: SessionErrNotLive}
	}
	evID := eventID
	st := AppendStatusCompleted
	ce := clientEvent{
		action: "session.commentary.append",
		append: &appendPayload{
			Content: content,
			EventID: &evID,
			Status:  &st,
		},
	}
	if err := ce.check(); err != nil {
		return LiveFrame{}, &SessionError{Kind: SessionErrLimit, Detail: err.Error(), Cause: err}
	}
	return LiveFrame{event: ce}, nil
}

// SendDelegationFrame validates and wraps a DelegationBridge OutboundFrame for this live session.
func (s *Session) SendDelegationFrame(frame OutboundFrame) (LiveFrame, error) {
	if s.phase != phaseLive {
		return LiveFrame{}, &SessionError{Kind: SessionErrNotLive}
	}
	var ce clientEvent
	switch frame.Kind {
	case OutboundThinkingAppend:
		evID := frame.EventID
		ce = clientEvent{
			action: "session.thinking.append",
			append: &appendPayload{
				Content:      frame.Content,
				DelegationID: frame.DelegationID,
				EventID:      &evID,
				Status:       frame.Status,
			},
		}
	case OutboundCommentaryAppend:
		evID := frame.EventID
		ce = clientEvent{
			action: "session.commentary.append",
			append: &appendPayload{
				Content:      frame.Content,
				DelegationID: frame.DelegationID,
				EventID:      &evID,
				Status:       frame.Status,
			},
		}
	case OutboundInstructionsAppend:
		evID := frame.EventID
		ce = clientEvent{
			action: "session.instructions.append",
			append: &appendPayload{
				Content:      frame.Content,
				DelegationID: frame.DelegationID,
				EventID:      &evID,
				Status:       frame.Status,
			},
		}
	case OutboundDelegationCancel:
		did := ""
		if frame.DelegationID != nil {
			did = *frame.DelegationID
		}
		ce = clientEvent{
			action:       "session.delegation.cancel",
			delegationID: did,
		}
	case OutboundAttachSession:
		return LiveFrame{}, protocolErr("attach_session is managed by NewSession")
	default:
		return LiveFrame{}, protocolErr(fmt.Sprintf("unsupported delegation outbound frame %q", frame.Kind))
	}
	if err := ce.check(); err != nil {
		return LiveFrame{}, &SessionError{Kind: SessionErrLimit, Detail: err.Error(), Cause: err}
	}
	return LiveFrame{event: ce}, nil
}

// SetVideoState toggles camera or screen-share uplink; refuses enabling unless video_stream was negotiated.
func (s *Session) SetVideoState(source VideoSource, enabled bool) (LiveFrame, error) {
	if s.phase != phaseLive {
		return LiveFrame{}, &SessionError{Kind: SessionErrNotLive}
	}
	if enabled && s.media.videoStream == nil {
		return LiveFrame{}, &SessionError{
			Kind:   SessionErrRefused,
			Detail: "video_stream was not negotiated in media.configured",
		}
	}
	return LiveFrame{event: clientEvent{
		action:       "video.state",
		videoSource:  source,
		videoEnabled: enabled,
	}}, nil
}

// SetVideoStreamFocus selects the active video stream focus; requires a negotiated video_stream.
func (s *Session) SetVideoStreamFocus(source VideoSource) (LiveFrame, error) {
	if s.phase != phaseLive {
		return LiveFrame{}, &SessionError{Kind: SessionErrNotLive}
	}
	if s.media.videoStream == nil {
		return LiveFrame{}, &SessionError{
			Kind:   SessionErrRefused,
			Detail: "video_stream was not negotiated in media.configured",
		}
	}
	return LiveFrame{event: clientEvent{
		action:      "video.stream_focus",
		videoSource: source,
	}}, nil
}

// ToolOutput submits the answer for an open ToolCall; returns (zero, false, nil) if MOSS already cancelled it.
// response.create follows automatically once MOSS confirms conversation.item.created.
func (s *Session) ToolOutput(callID, output string) (LiveFrame, bool, error) {
	if s.phase != phaseLive {
		return LiveFrame{}, false, &SessionError{Kind: SessionErrNotLive}
	}
	accepted, err := s.calls.answer(callID)
	if err != nil {
		return LiveFrame{}, false, err
	}
	if !accepted {
		return LiveFrame{}, false, nil
	}
	return LiveFrame{event: clientEvent{
		action: "conversation.item.create",
		toolOutput: &toolOutputItem{
			Kind:   itemKindFunctionCallOutput,
			CallID: callID,
			Output: output,
		},
	}}, true, nil
}

func (s *Session) receipts() []LiveFrame {
	return s.playback.drain(s.media.playbackMode() == playbackModeClient)
}

func (s *Session) handleAttached(data attachedData, out *[]Effect) error {
	if !idOK(data.sessionID) {
		return protocolErr("session id is empty or too long")
	}
	if data.memoryScope != s.setup.attach.MemoryScope || data.delegation != s.setup.attach.Delegation {
		return &SessionError{
			Kind: SessionErrRefused,
			Detail: fmt.Sprintf(
				"asked for %s memory and %s delegation, got %s and %s",
				s.setup.attach.MemoryScope, s.setup.attach.Delegation, data.memoryScope, data.delegation,
			),
		}
	}
	s.resumed = s.setup.attach.SessionID != "" && s.setup.attach.SessionID == data.sessionID
	if s.setup.attach.Delegation == delegationClient {
		scopeStr := string(data.memoryScope)
		ev := InboundEvent{
			Kind:        InboundSessionAttached,
			SessionID:   data.sessionID,
			Delegation:  "client",
			MemoryScope: &scopeStr,
		}
		*out = append(*out, Effect{Kind: EffectDelegationEvent, DelegationEvent: &ev})
	}
	s.sessionID = data.sessionID
	if s.setup.voice != "" {
		s.phase = phaseVoicing
		*out = append(*out, Effect{
			Kind:  EffectSend,
			Frame: LiveFrame{event: clientEvent{action: "change_voice", voiceName: s.setup.voice}},
		})
	} else {
		s.sendConfigure(out)
	}
	return nil
}

func (s *Session) sendConfigure(out *[]Effect) {
	s.phase = phaseConfiguring
	sp := s.setup.session.clone()
	*out = append(*out, Effect{
		Kind:  EffectSend,
		Frame: LiveFrame{event: clientEvent{action: "session.update", session: &sp}},
	})
}

func (s *Session) handleNegotiated(data mediaConfiguredData, out *[]Effect) error {
	if data.errMsg != nil {
		return &SessionError{Kind: SessionErrRefused, Detail: *data.errMsg}
	}
	s.media = data
	s.phase = phaseLive
	s.mic = s.setup.mic
	*out = append(*out, Effect{
		Kind:  EffectSend,
		Frame: LiveFrame{event: clientEvent{action: "media.mode", binaryProtocol: binaryProtocolTaggedV1}},
	})
	if s.setup.context != nil {
		ctxCopy := *s.setup.context
		*out = append(*out, Effect{
			Kind:  EffectSend,
			Frame: LiveFrame{event: clientEvent{action: "client_context.update", context: &ctxCopy}},
		})
	}
	*out = append(*out, Effect{
		Kind:  EffectSend,
		Frame: LiveFrame{event: clientEvent{action: "mic_state", micEnabled: s.mic}},
	})
	var pcmRate *uint32
	if rate, ok := data.output().pcmRate(); ok {
		r := rate
		pcmRate = &r
	}
	*out = append(*out, Effect{
		Kind:          EffectReady,
		SessionID:     s.sessionID,
		OutputPCMRate: pcmRate,
	})
	return nil
}

func (s *Session) handleLive(ev serverEvent, out *[]Effect) error {
	receipts := s.media.playbackMode() == playbackModeClient
	switch ev.kind {
	case serverEventAudioContext:
		return s.playback.context(ev.audioContext)
	case serverEventAudioDone:
		if !s.playback.ended.contains(ev.audioDone.RunID) {
			s.playback.finished = append(s.playback.finished, ev.audioDone)
		}
		for _, f := range s.receipts() {
			*out = append(*out, Effect{Kind: EffectSend, Frame: f})
		}
	case serverEventAudioStop:
		*out = append(*out, s.playback.cut(ev.audioStop.runID, receipts)...)
	case serverEventInterrupted:
		*out = append(*out, s.playback.cut(ev.interrupted.runID, receipts)...)
	case serverEventResponseEnded:
		if ev.responseEnded.status == endStatusAborted || ev.responseEnded.status == endStatusFailed {
			*out = append(*out, s.playback.cut(ev.responseEnded.runID, receipts)...)
		}
		*out = append(*out, Effect{Kind: EffectResponseEnded, RunID: ev.responseEnded.runID})
	case serverEventToolCall:
		if tc, ok := s.calls.offer(ev.toolCall); ok {
			cp := tc
			*out = append(*out, Effect{Kind: EffectToolCall, ToolCall: &cp})
		}
	case serverEventResponseDone:
		for _, call := range ev.responseDone.calls {
			if tc, ok := s.calls.offer(call); ok {
				cp := tc
				*out = append(*out, Effect{Kind: EffectToolCall, ToolCall: &cp})
			}
		}
	case serverEventToolCancel:
		if s.calls.cancel(ev.toolCancel.callID) {
			*out = append(*out, Effect{
				Kind:   EffectToolCancelled,
				CallID: ev.toolCancel.callID,
				Reason: ev.toolCancel.reason,
			})
		}
	case serverEventItemCreated:
		if ev.itemCreated.kind == itemKindFunctionCallOutput && s.calls.acknowledged(ev.itemCreated.callID) {
			*out = append(*out, Effect{
				Kind: EffectSend,
				Frame: LiveFrame{event: clientEvent{
					action:         "response.create",
					responseCreate: &responseCreate{CallIDs: []string{ev.itemCreated.callID}},
				}},
			})
		}
	case serverEventMediaConfigured:
		if ev.mediaConfigured.errMsg == nil {
			s.media = ev.mediaConfigured
		}
	case serverEventInputTranscript:
		*out = append(*out, Effect{
			Kind:    EffectInputTranscript,
			Text:    ev.inputTranscript.text,
			Turn:    ev.inputTranscript.turn,
			IsFinal: false,
		})
	case serverEventInputTranscriptDone:
		*out = append(*out, Effect{
			Kind:    EffectInputTranscript,
			Text:    ev.inputTranscript.text,
			Turn:    ev.inputTranscript.turn,
			IsFinal: true,
		})
	case serverEventOutputTranscript:
		*out = append(*out, Effect{
			Kind:    EffectOutputTranscript,
			Text:    ev.outputText.text,
			IsFinal: false,
		})
	case serverEventOutputTranscriptDone:
		*out = append(*out, Effect{
			Kind:    EffectOutputTranscript,
			Text:    ev.outputText.text,
			IsFinal: true,
		})
	case serverEventError:
		*out = append(*out, Effect{
			Kind:    EffectWarning,
			Code:    string(ev.errFrame.code),
			Message: ev.errFrame.message,
		})
	case serverEventAttached:
		return protocolErr("session_attached arrived twice")
	case serverEventSpeechStarted:
		*out = append(*out, Effect{Kind: EffectSpeechStarted})
	}
	return nil
}
