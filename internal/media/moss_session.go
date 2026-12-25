package media

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// SETUP_TIMEOUT is how long session setup may take before the caller gives up.
	setup_timeout = 20 * time.Second
	// CloseDrainTimeout is the MOSS-Live-1.1 5-second window to wait for session.closed after session.close.
	closeDrainTimeout  = 5 * time.Second
	rememberedCapacity = 512
)

func newBaseSetup(ep endpoint) Setup {
	return Setup{
		endpoint: ep,
		attach:   defaultAttachPayload(),
		mic:      true,
	}
}

// CallSetup configures a two-way MOSS Live voice call
// (16 kHz PCM16 uplink, 48 kHz PCM16 downlink, client playback receipts).
func callSetupImpl(model LiveModel) Setup {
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
func dictationSetupImpl(model LiveModel) Setup {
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
		value: persona{Name: name, Prompt: takeRunes(prompt, personaPromptChars)},
	}
	return s
}

// WithInstructions sets the initial session instructions (truncated to InstructionsChars runes).
func (s Setup) WithInstructions(text string) Setup {
	s = s.clone()
	clipped := takeRunes(text, instructionsChars)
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
	s.session.scenario = &scenarioConfig{
		Preset:      preset,
		Description: takeRunes(description, scenarioDescChars),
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
type effectKind int

const (
	effectSend effectKind = iota
	effectReady
	effectPlay
	effectFlush
	effectSpeechStarted
	effectInputCompleted
	effectResponseEnded
	effectToolCall
	effectToolCancelled
	effectDelegationEvent
	effectInputTranscript
	effectOutputTranscript
	effectPaused
	effectResumed
	effectWarning
	effectClosing
	effectClosed
)

// Effect is a side-effect instruction produced by Session for the caller to execute.
type intEffect struct {
	Kind effectKind

	// EffectSend
	Frame liveFrame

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
	Usage *sessionUsage
}

// SessionErrorKind categorizes errors produced by Session.
type sessionErrorKind string

const (
	sessionErrRefused     sessionErrorKind = "refused"
	sessionErrProtocol    sessionErrorKind = "protocol"
	sessionErrDecode      sessionErrorKind = "decode"
	sessionErrLimit       sessionErrorKind = "limit"
	sessionErrNotLive     sessionErrorKind = "not_live"
	sessionErrUnknownCall sessionErrorKind = "unknown_call"
)

// SessionError is returned by Session methods when a protocol rule or limit is violated.
type sessionError struct {
	Kind   sessionErrorKind
	Detail string
	Cause  error
}

func (e *sessionError) Error() string {
	if e == nil {
		return ""
	}
	switch e.Kind {
	case sessionErrRefused:
		return fmt.Sprintf("MOSS refused the session: %s", e.Detail)
	case sessionErrProtocol:
		return fmt.Sprintf("MOSS broke the realtime protocol: %s", e.Detail)
	case sessionErrDecode, sessionErrLimit:
		if e.Cause != nil {
			return e.Cause.Error()
		}
		return e.Detail
	case sessionErrNotLive:
		return "the MOSS session is not live"
	case sessionErrUnknownCall:
		return fmt.Sprintf("MOSS never asked for tool call `%s`", e.Detail)
	default:
		return e.Detail
	}
}

func (e *sessionError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// SessionErrorKindOf extracts the SessionErrorKind when err wraps *SessionError.
func sessionErrorKindOf(err error) (sessionErrorKind, bool) {
	var se *sessionError
	if errors.As(err, &se) && se != nil {
		return se.Kind, true
	}
	return "", false
}

func protocolErr(what string) *sessionError {
	return &sessionError{Kind: sessionErrProtocol, Detail: what}
}

func mossIDOK(id string) bool { return len(id) > 0 && len(id) <= idBytes }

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
