package voice

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/media/moss"
)

const (
	// MaxReconnectAttempts bounds automatic Session.Resume retries after a live drop.
	MaxReconnectAttempts uint32 = 3
	// SilentMicWarningTicks is 8 seconds of silent unmuted 20ms ticks before surfacing a mic check hint.
	SilentMicWarningTicks uint64 = 400
	// IdleHangupTicks is 5 minutes (15,000 * 20ms) of inactivity before auto-hangup.
	IdleHangupTicks uint64 = 15_000
)

var reconnectBackoffMs = [3]time.Duration{
	800 * time.Millisecond,
	2000 * time.Millisecond,
	4000 * time.Millisecond,
}

// LiveVoicePhase represents the connection lifecycle of a MOSS Live call.
type LiveVoicePhase string

const (
	LiveVoicePhaseIdle         LiveVoicePhase = "idle"
	LiveVoicePhaseConnecting   LiveVoicePhase = "connecting"
	LiveVoicePhaseLive         LiveVoicePhase = "live"
	LiveVoicePhaseReconnecting LiveVoicePhase = "reconnecting"
	LiveVoicePhaseStopping     LiveVoicePhase = "stopping"
)

// LiveVoiceTurnPhase represents the conversational turn phase during a live call.
type LiveVoiceTurnPhase string

const (
	LiveVoiceTurnIdle         LiveVoiceTurnPhase = "idle"
	LiveVoiceTurnListening    LiveVoiceTurnPhase = "listening"
	LiveVoiceTurnUserSpeaking LiveVoiceTurnPhase = "user_speaking"
	LiveVoiceTurnThinking     LiveVoiceTurnPhase = "thinking"
	LiveVoiceTurnSpeaking     LiveVoiceTurnPhase = "speaking"
	LiveVoiceTurnDelegating   LiveVoiceTurnPhase = "delegating"
)

// VoiceTrajectoryEvent is one typed entry in the live call conversation trajectory.
type VoiceTrajectoryEvent struct {
	Seq      int64  `json:"seq"`
	Revision int64  `json:"revision"`
	Time     int64  `json:"time"`
	Run      string `json:"run"`
	Kind     string `json:"kind"` // "user_message" | "assistant_message" | "tool_call" | "tool_result"
	Text     string `json:"text"`
	Tool     string `json:"tool,omitempty"`
	Input    string `json:"input,omitempty"`
	Output   string `json:"output,omitempty"`
	CallSeq  *int64 `json:"call,omitempty"`
	OK       *bool  `json:"ok,omitempty"`
}

// LiveVoiceState is the observable state of the global MOSS Live voice call singleton.
type LiveVoiceState struct {
	Phase            LiveVoicePhase         `json:"phase"`
	TurnPhase        LiveVoiceTurnPhase     `json:"turnPhase"`
	Muted            bool                   `json:"muted"`
	MicLevel         float64                `json:"micLevel"`
	MicSilentWarning bool                   `json:"micSilentWarning"`
	ReconnectAttempt uint32                 `json:"reconnectAttempt"`
	Heard            string                 `json:"heard"`
	Said             string                 `json:"said"`
	Problem          *string                `json:"problem,omitempty"`
	Trajectory       []VoiceTrajectoryEvent `json:"trajectory,omitempty"`
}

func defaultLiveState() LiveVoiceState {
	return LiveVoiceState{
		Phase:     LiveVoicePhaseIdle,
		TurnPhase: LiveVoiceTurnIdle,
	}
}

func cloneLiveState(s LiveVoiceState) LiveVoiceState {
	if s.Problem != nil {
		p := *s.Problem
		s.Problem = &p
	}
	if len(s.Trajectory) > 0 {
		cp := make([]VoiceTrajectoryEvent, len(s.Trajectory))
		copy(cp, s.Trajectory)
		s.Trajectory = cp
	}
	return s
}

var (
	liveSlotOnce sync.Once
	liveSlotInst *OwnerSlot[LiveVoiceState]

	userSayMu sync.Mutex
	userSayTx chan string
)

func liveSlot() *OwnerSlot[LiveVoiceState] {
	liveSlotOnce.Do(func() {
		liveSlotInst = NewOwnerSlot(defaultLiveState, cloneLiveState)
	})
	return liveSlotInst
}

// LiveState returns the current live voice call state (or global state when owner is empty).
func LiveState(owner string) LiveVoiceState {
	if owner == "" {
		return liveSlot().ReadState(func(s *LiveVoiceState) LiveVoiceState { return cloneLiveState(*s) })
	}
	return liveSlot().State(owner)
}

// StartLive starts a full-duplex MOSS Live call, preempting any active TTS speech or ASR dictation.
func StartLive(port LiveVoicePort, owner string) (LiveVoiceState, error) {
	if owner == "" || len(owner) > 128 {
		return LiveVoiceState{}, &VoiceSessionError{Kind: ErrKindInvalidOwner, Message: "voice call requires an owner ID"}
	}
	return liveSlot().TryStart(
		"voice.live.run",
		owner,
		"a voice call is already open",
		func(s *LiveVoiceState) bool { return s.Phase == LiveVoicePhaseIdle },
		func() LiveVoiceState {
			return LiveVoiceState{
				Phase:     LiveVoicePhaseConnecting,
				TurnPhase: LiveVoiceTurnIdle,
			}
		},
		func(pair CancelPair) error {
			return runLiveCall(pair.AbortCtx, port)
		},
		func(s *LiveVoiceState, err error) {
			s.Phase = LiveVoicePhaseIdle
			s.TurnPhase = LiveVoiceTurnIdle
			s.Muted = false
			s.MicLevel = 0
			s.ReconnectAttempt = 0
			s.MicSilentWarning = false
			if err != nil {
				msg := err.Error()
				s.Problem = &msg
			} else {
				s.Problem = nil
			}
		},
	)
}

// StopLive terminates the active MOSS Live call.
func StopLive(owner *string) LiveVoiceState {
	if owner == nil || *owner == "" {
		return liveSlot().Stop("", false, func(s *LiveVoiceState) {
			s.Phase = LiveVoicePhaseStopping
			s.TurnPhase = LiveVoiceTurnIdle
		})
	}
	return liveSlot().Stop(*owner, true, func(s *LiveVoiceState) {
		s.Phase = LiveVoicePhaseStopping
		s.TurnPhase = LiveVoiceTurnIdle
	})
}

// MuteLive toggles microphone mute on the active MOSS Live call.
func MuteLive(owner string, muted bool) LiveVoiceState {
	apply := func(s *LiveVoiceState) {
		s.Muted = muted
		if muted {
			s.MicLevel = 0
			s.MicSilentWarning = false
		}
	}
	if owner == "" {
		return liveSlot().ReadState(func(s *LiveVoiceState) LiveVoiceState {
			apply(s)
			return cloneLiveState(*s)
		})
	}
	return liveSlot().UpdateOwned(owner, apply)
}

// SayLive injects typed user text into the currently active MOSS Live call.
func SayLive(owner, text string) (LiveVoiceState, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return LiveState(owner), nil
	}
	userSayMu.Lock()
	tx := userSayTx
	userSayMu.Unlock()
	if tx == nil {
		return LiveVoiceState{}, &VoiceSessionError{Kind: ErrKindWire, Message: "no active MOSS Live call"}
	}
	select {
	case tx <- trimmed:
		return LiveState(owner), nil
	default:
		return LiveVoiceState{}, &VoiceSessionError{Kind: ErrKindWire, Message: "MOSS Live message queue is full"}
	}
}

// VoiceTrajectoryLog tracks bounded conversation events with consecutive VAD-split user turn merging.
type VoiceTrajectoryLog struct {
	events                []VoiceTrajectoryEvent
	nextSeq               int64
	turnIdx               uint64
	lastTimeMs            int64
	currentRunHasResponse bool
	openUserSeq           *int64
	openUserPrefix        string
	openAssistantSeq      *int64
	callSeqByID           map[string]int64
}

func (l *VoiceTrajectoryLog) allocSeq() int64 {
	l.nextSeq++
	return l.nextSeq
}

func (l *VoiceTrajectoryLog) monotonicNow() int64 {
	now := time.Now().UnixMilli()
	if now < l.lastTimeMs {
		now = l.lastTimeMs
	}
	l.lastTimeMs = now
	return now
}

func (l *VoiceTrajectoryLog) runID() string {
	idx := l.turnIdx
	if idx == 0 {
		idx = 1
	}
	return fmt.Sprintf("voice-turn-%d", idx)
}

func (l *VoiceTrajectoryLog) trim() {
	const maxEvents = 240
	if len(l.events) > maxEvents {
		dropN := len(l.events) - maxEvents
		l.events = append([]VoiceTrajectoryEvent(nil), l.events[dropN:]...)
		minSeq := l.events[0].Seq
		for k, seq := range l.callSeqByID {
			if seq < minSeq {
				delete(l.callSeqByID, k)
			}
		}
	}
}

func (l *VoiceTrajectoryLog) snapshot() []VoiceTrajectoryEvent {
	out := make([]VoiceTrajectoryEvent, len(l.events))
	copy(out, l.events)
	return out
}

// UpsertUser appends or updates the current user turn, merging consecutive VAD-split user segments.
func (l *VoiceTrajectoryLog) UpsertUser(text string, isFinal bool) ([]VoiceTrajectoryEvent, bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil, false
	}
	now := l.monotonicNow()
	if l.openUserSeq != nil {
		for i := len(l.events) - 1; i >= 0; i-- {
			if l.events[i].Seq == *l.openUserSeq {
				l.events[i].Revision++
				l.events[i].Time = now
				if l.openUserPrefix == "" {
					l.events[i].Text = trimmed
				} else {
					l.events[i].Text = l.openUserPrefix + " " + trimmed
				}
				if isFinal {
					l.openUserSeq = nil
					l.openUserPrefix = ""
				}
				return l.snapshot(), true
			}
		}
	}
	if !l.currentRunHasResponse && l.turnIdx > 0 && len(l.events) > 0 && l.events[len(l.events)-1].Kind == "user_message" {
		last := &l.events[len(l.events)-1]
		prefix := last.Text
		if last.Text != "" {
			last.Text += " "
		}
		last.Text += trimmed
		last.Revision++
		last.Time = now
		if !isFinal {
			seq := last.Seq
			l.openUserSeq = &seq
			l.openUserPrefix = prefix
		}
		return l.snapshot(), true
	}
	l.openAssistantSeq = nil
	l.openUserPrefix = ""
	l.turnIdx++
	l.currentRunHasResponse = false
	seq := l.allocSeq()
	l.events = append(l.events, VoiceTrajectoryEvent{
		Seq:      seq,
		Revision: 1,
		Time:     now,
		Run:      l.runID(),
		Kind:     "user_message",
		Text:     trimmed,
	})
	if !isFinal {
		s := seq
		l.openUserSeq = &s
	} else {
		l.openUserSeq = nil
	}
	l.trim()
	return l.snapshot(), true
}

// UpsertAssistant appends or updates the current assistant turn.
func (l *VoiceTrajectoryLog) UpsertAssistant(text string, isFinal bool) ([]VoiceTrajectoryEvent, bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil, false
	}
	now := l.monotonicNow()
	if l.turnIdx == 0 {
		l.turnIdx = 1
	}
	l.currentRunHasResponse = true
	if l.openAssistantSeq != nil {
		for i := len(l.events) - 1; i >= 0; i-- {
			if l.events[i].Seq == *l.openAssistantSeq {
				l.events[i].Revision++
				l.events[i].Time = now
				l.events[i].Text = trimmed
				if isFinal {
					l.openAssistantSeq = nil
				}
				return l.snapshot(), true
			}
		}
	}
	l.openUserSeq = nil
	l.openUserPrefix = ""
	seq := l.allocSeq()
	l.events = append(l.events, VoiceTrajectoryEvent{
		Seq:      seq,
		Revision: 1,
		Time:     now,
		Run:      l.runID(),
		Kind:     "assistant_message",
		Text:     trimmed,
	})
	if !isFinal {
		s := seq
		l.openAssistantSeq = &s
	} else {
		l.openAssistantSeq = nil
	}
	l.trim()
	return l.snapshot(), true
}

// RecordToolCall records an inbound tool or delegation call.
func (l *VoiceTrajectoryLog) RecordToolCall(call moss.ToolCall) []VoiceTrajectoryEvent {
	now := l.monotonicNow()
	if l.turnIdx == 0 {
		l.turnIdx = 1
	}
	l.currentRunHasResponse = true
	l.openUserSeq = nil
	l.openUserPrefix = ""
	l.openAssistantSeq = nil
	seq := l.allocSeq()
	if l.callSeqByID == nil {
		l.callSeqByID = make(map[string]int64)
	}
	l.callSeqByID[call.CallID] = seq
	l.events = append(l.events, VoiceTrajectoryEvent{
		Seq:      seq,
		Revision: 1,
		Time:     now,
		Run:      l.runID(),
		Kind:     "tool_call",
		Text:     call.Name,
		Tool:     call.Name,
		Input:    strings.TrimSpace(call.Arguments),
	})
	l.trim()
	return l.snapshot()
}

// RecordToolResult records a tool or delegation completion result.
func (l *VoiceTrajectoryLog) RecordToolResult(callID, output string, isError bool) []VoiceTrajectoryEvent {
	now := l.monotonicNow()
	if l.turnIdx == 0 {
		l.turnIdx = 1
	}
	var callSeq *int64
	if seq, ok := l.callSeqByID[callID]; ok {
		s := seq
		callSeq = &s
	}
	okVal := !isError
	runes := []rune(output)
	if len(runes) > 1200 {
		runes = runes[:1200]
	}
	seq := l.allocSeq()
	l.events = append(l.events, VoiceTrajectoryEvent{
		Seq:      seq,
		Revision: 1,
		Time:     now,
		Run:      l.runID(),
		Kind:     "tool_result",
		CallSeq:  callSeq,
		Output:   string(runes),
		OK:       &okVal,
	})
	l.trim()
	return l.snapshot()
}

// CallAudio abstracts full-duplex call audio I/O for live calls (production & tests).
type CallAudio interface {
	Start(outputSampleRate uint32) error
	Microphone() ([]byte, error)
	Append(pcm []byte) error
	Completed() uint64
	Cut(outputSampleRate uint32) error
	Stop()
}

type nativeCallAudio struct {
	host  VoiceAudioHost
	lease AudioLease
}

func (n *nativeCallAudio) Start(rate uint32) error {
	return n.host.StartCallDuplex(PcmFormat{SampleRate: rate, Channels: 1})
}
func (n *nativeCallAudio) Microphone() ([]byte, error) { return n.host.CaptureRead() }
func (n *nativeCallAudio) Append(pcm []byte) error     { return n.host.AppendBytes(pcm) }
func (n *nativeCallAudio) Completed() uint64           { return n.host.CompletedFrames() }
func (n *nativeCallAudio) Cut(rate uint32) error {
	return n.host.StartPCM(PcmFormat{SampleRate: rate, Channels: 1})
}
func (n *nativeCallAudio) Stop() {
	n.host.CaptureStop()
	n.host.StopOutput()
	if n.lease != nil {
		n.lease.Release()
		n.lease = nil
	}
}

// CallHooks receives live call lifecycle, transcript, tool, delegation, and meter callbacks.
type CallHooks interface {
	OnInputTranscript(text string, turn *string, isFinal bool) error
	OnOutputTranscript(text string, isFinal bool) error
	OnUserTyped(text string)
	OnToolCall(call moss.ToolCall)
	OnToolCancelled(callID string)
	OnToolResult(callID, output string, isError bool)
	OnDelegationEvent(event moss.InboundEvent)
	OnDelegationOutbound(frame moss.OutboundFrame)
	OnTurnPhase(phase LiveVoiceTurnPhase)
	OnMicSilentWarning(silent bool)
	Muted() bool
	OnReady()
	OnMicLevel(level float64)
}

type liveCallHooks struct {
	port    LiveVoicePort
	agentID string
	line    LiveVoiceLine
	log     VoiceTrajectoryLog
}

func (h *liveCallHooks) OnInputTranscript(text string, turn *string, isFinal bool) error {
	if isFinal {
		if err := h.port.Heard(h.agentID, text, turn); err != nil {
			slog.Warn("MOSS Live failed to persist user transcript", "error", err)
		}
	}
	proj, ok := h.log.UpsertUser(text, isFinal)
	liveSlot().WithState(func(s *LiveVoiceState) {
		s.Heard = text
		if ok {
			s.Trajectory = proj
		}
	})
	return nil
}

func (h *liveCallHooks) OnOutputTranscript(text string, isFinal bool) error {
	if isFinal {
		if err := h.port.Said(h.agentID, text); err != nil {
			slog.Warn("MOSS Live failed to persist assistant transcript", "error", err)
		}
	}
	proj, ok := h.log.UpsertAssistant(text, isFinal)
	liveSlot().WithState(func(s *LiveVoiceState) {
		s.Said = text
		if ok {
			s.Trajectory = proj
		}
	})
	return nil
}

func (h *liveCallHooks) OnUserTyped(text string) {
	proj, ok := h.log.UpsertUser(text, true)
	liveSlot().WithState(func(s *LiveVoiceState) {
		s.Heard = text
		if ok {
			s.Trajectory = proj
		}
	})
}

func (h *liveCallHooks) OnToolCall(call moss.ToolCall) {
	proj := h.log.RecordToolCall(call)
	liveSlot().WithState(func(s *LiveVoiceState) { s.Trajectory = proj })
	h.line.OnToolCall(call)
}

func (h *liveCallHooks) OnToolCancelled(callID string) {
	h.line.OnToolCancelled(callID)
}

func (h *liveCallHooks) OnToolResult(callID, output string, isError bool) {
	proj := h.log.RecordToolResult(callID, output, isError)
	liveSlot().WithState(func(s *LiveVoiceState) { s.Trajectory = proj })
}

func (h *liveCallHooks) OnDelegationEvent(event moss.InboundEvent) {
	switch event.Kind {
	case moss.InboundDelegationCreated:
		if event.Created != nil {
			proj := h.log.RecordToolCall(moss.ToolCall{
				CallID:    event.Created.DelegationID,
				Name:      "delegation",
				Arguments: event.Created.Objective,
			})
			liveSlot().WithState(func(s *LiveVoiceState) { s.Trajectory = proj })
		}
	case moss.InboundDelegationCancelled:
		reason := "cancelled"
		if event.Reason != nil && *event.Reason != "" {
			reason = *event.Reason
		}
		proj := h.log.RecordToolResult(event.DelegationID, reason, true)
		liveSlot().WithState(func(s *LiveVoiceState) { s.Trajectory = proj })
	}
	h.line.OnDelegationEvent(event)
}

func (h *liveCallHooks) OnDelegationOutbound(frame moss.OutboundFrame) {
	if frame.Kind == moss.OutboundCommentaryAppend && frame.DelegationID != nil {
		isErr := frame.Status != nil && *frame.Status == moss.AppendStatusFailed
		proj := h.log.RecordToolResult(*frame.DelegationID, frame.Content, isErr)
		liveSlot().WithState(func(s *LiveVoiceState) { s.Trajectory = proj })
	}
}

func (h *liveCallHooks) OnTurnPhase(phase LiveVoiceTurnPhase) {
	liveSlot().WithState(func(s *LiveVoiceState) {
		if s.Phase == LiveVoicePhaseLive {
			s.TurnPhase = phase
		}
	})
}

func (h *liveCallHooks) OnMicSilentWarning(silent bool) {
	liveSlot().WithState(func(s *LiveVoiceState) { s.MicSilentWarning = silent })
}

func (h *liveCallHooks) Muted() bool {
	return liveSlot().ReadState(func(s *LiveVoiceState) LiveVoiceState { return *s }).Muted
}

func (h *liveCallHooks) OnReady() {
	h.line.OnReady()
	liveSlot().WithState(func(s *LiveVoiceState) {
		if s.Phase == LiveVoicePhaseConnecting || s.Phase == LiveVoicePhaseReconnecting {
			s.Phase = LiveVoicePhaseLive
			s.TurnPhase = LiveVoiceTurnListening
			s.ReconnectAttempt = 0
			s.Problem = nil
		}
	})
}

func (h *liveCallHooks) OnMicLevel(raw float64) {
	liveSlot().WithState(func(s *LiveVoiceState) {
		if s.Muted {
			s.MicLevel = 0
			return
		}
		prev := s.MicLevel
		var next float64
		if raw <= 0.001 {
			next = prev * 0.45
		} else {
			next = prev*0.5 + raw*0.5
		}
		if next < 0.005 {
			s.MicLevel = 0
		} else {
			s.MicLevel = next
		}
	})
}

// CallMossHandler implements MossHandler for full-duplex MOSS Live calls with
// 100ms interrupt slicing, played_audio_ms tracking, silent-mic hint, and 5-min idle hangup.
type CallMossHandler struct {
	audio              CallAudio
	hooks              CallHooks
	audioStarted       bool
	outputRate         uint32
	playedBase         time.Duration
	curPlayed          time.Duration
	enqueuedFrames     uint64
	pendingAudio       [][]byte
	pendingBytes       int
	userSayRx          <-chan string
	userSaySeq         uint64
	activeDelegations  map[string]struct{}
	turnPhase          LiveVoiceTurnPhase
	silentMicTicks     uint64
	micEverActive      bool
	idleTicks          uint64
	enforceIdleTimeout bool
	idleHangupTicks    uint64
	lastMuted          bool
}

// NewCallMossHandler constructs a CallMossHandler for production or offline tests.
func NewCallMossHandler(audio CallAudio, hooks CallHooks, userSayRx <-chan string, enforceIdleTimeout bool) *CallMossHandler {
	return &CallMossHandler{
		audio:              audio,
		hooks:              hooks,
		outputRate:         48_000,
		userSayRx:          userSayRx,
		activeDelegations:  make(map[string]struct{}),
		turnPhase:          LiveVoiceTurnIdle,
		enforceIdleTimeout: enforceIdleTimeout,
		idleHangupTicks:    IdleHangupTicks,
	}
}

func (h *CallMossHandler) Label() string { return "MOSS Live" }

func (h *CallMossHandler) StopAudio() {
	h.audio.Stop()
	h.audioStarted = false
}

func (h *CallMossHandler) setTurnPhase(next LiveVoiceTurnPhase) {
	if h.turnPhase != next {
		h.turnPhase = next
		h.hooks.OnTurnPhase(next)
	}
}

func (h *CallMossHandler) markActivity() {
	h.idleTicks = 0
}

func (h *CallMossHandler) drainPendingAudio() error {
	rate := h.outputRate
	if rate == 0 {
		rate = 1
	}
	maxLookahead := uint64(rate) * 2
	for len(h.pendingAudio) > 0 {
		front := h.pendingAudio[0]
		chunkFrames := uint64(len(front) / 2)
		completed := h.audio.Completed()
		var inFlight uint64
		if h.enqueuedFrames > completed {
			inFlight = h.enqueuedFrames - completed
		}
		if inFlight > 0 && inFlight+chunkFrames > maxLookahead {
			break
		}
		if err := h.audio.Append(front); err != nil {
			return wireFailed(err.Error())
		}
		h.pendingAudio = h.pendingAudio[1:]
		h.pendingBytes -= len(front)
		h.enqueuedFrames += chunkFrames
	}
	return nil
}

func (h *CallMossHandler) enqueueAudio(pcm []byte) error {
	if len(pcm) > 0 {
		h.markActivity()
		h.setTurnPhase(LiveVoiceTurnSpeaking)
		rate := h.outputRate
		if rate == 0 {
			rate = 1
		}
		maxPendingBytes := int(rate) * 2 * 60
		if h.pendingBytes+len(pcm) > maxPendingBytes {
			return wireFailed("PCM playback buffer exceeded 60s limit")
		}
		// Slice into <=100 ms chunks so played_audio_ms stays accurate on barge-in.
		sliceFrames := int(rate) / 10
		if sliceFrames < 1 {
			sliceFrames = 1
		}
		sliceBytes := sliceFrames * 2
		if len(pcm) <= sliceBytes {
			cp := append([]byte(nil), pcm...)
			h.pendingBytes += len(cp)
			h.pendingAudio = append(h.pendingAudio, cp)
		} else {
			for off := 0; off < len(pcm); off += sliceBytes {
				end := off + sliceBytes
				if end > len(pcm) {
					end = len(pcm)
				}
				cp := append([]byte(nil), pcm[off:end]...)
				h.pendingBytes += len(cp)
				h.pendingAudio = append(h.pendingAudio, cp)
			}
		}
	}
	return h.drainPendingAudio()
}

func (h *CallMossHandler) flushAudio(playedDelta time.Duration) error {
	h.playedBase += playedDelta
	h.pendingAudio = nil
	h.pendingBytes = 0
	h.enqueuedFrames = 0
	if err := h.audio.Cut(h.outputRate); err != nil {
		return wireFailed(err.Error())
	}
	if h.turnPhase == LiveVoiceTurnSpeaking {
		if len(h.activeDelegations) == 0 {
			h.setTurnPhase(LiveVoiceTurnListening)
		} else {
			h.setTurnPhase(LiveVoiceTurnDelegating)
		}
	}
	return nil
}

func (h *CallMossHandler) BeforeText(session *moss.Session) []moss.LiveFrame {
	if session.IsLive() {
		h.curPlayed = moss.PCM16FramesDuration(h.audio.Completed(), h.outputRate)
		return session.OnPlayed(h.playedBase + h.curPlayed)
	}
	h.curPlayed = 0
	return nil
}

func (h *CallMossHandler) OnReady(sessionID string, outputPCMRate *uint32) error {
	if outputPCMRate == nil {
		return wireFailed("MOSS negotiated unsupported non-PCM output audio")
	}
	rate := *outputPCMRate
	h.outputRate = rate
	if h.audioStarted {
		h.playedBase = 0
		h.curPlayed = 0
		h.pendingAudio = nil
		h.pendingBytes = 0
		h.enqueuedFrames = 0
		if err := h.audio.Cut(rate); err != nil {
			return wireFailed(err.Error())
		}
	} else {
		if err := h.audio.Start(rate); err != nil {
			return wireFailed(err.Error())
		}
		h.audioStarted = true
	}
	h.turnPhase = LiveVoiceTurnListening
	h.markActivity()
	slog.Info("MOSS Live call live", "session_id", sessionID, "output_rate", rate)
	return nil
}

func (h *CallMossHandler) AfterReady() {
	h.hooks.OnReady()
}

func (h *CallMossHandler) OnEffect(effect moss.Effect) error {
	switch effect.Kind {
	case moss.EffectPlay:
		return h.enqueueAudio(effect.Audio)
	case moss.EffectFlush:
		return h.flushAudio(h.curPlayed)
	case moss.EffectSpeechStarted:
		h.markActivity()
		h.setTurnPhase(LiveVoiceTurnUserSpeaking)
	case moss.EffectResponseEnded:
		completed := h.audio.Completed()
		var inFlight uint64
		if h.enqueuedFrames > completed {
			inFlight = h.enqueuedFrames - completed
		}
		if inFlight == 0 && len(h.pendingAudio) == 0 && h.turnPhase == LiveVoiceTurnSpeaking {
			if len(h.activeDelegations) == 0 {
				h.setTurnPhase(LiveVoiceTurnListening)
			} else {
				h.setTurnPhase(LiveVoiceTurnDelegating)
			}
		}
	case moss.EffectToolCall:
		if effect.ToolCall != nil {
			h.markActivity()
			h.setTurnPhase(LiveVoiceTurnThinking)
			h.hooks.OnToolCall(*effect.ToolCall)
		}
	case moss.EffectToolCancelled:
		h.hooks.OnToolCancelled(effect.CallID)
	case moss.EffectDelegationEvent:
		if effect.DelegationEvent != nil {
			h.markActivity()
			ev := *effect.DelegationEvent
			switch ev.Kind {
			case moss.InboundDelegationCreated:
				if ev.Created != nil {
					h.activeDelegations[ev.Created.DelegationID] = struct{}{}
					if h.turnPhase != LiveVoiceTurnSpeaking {
						h.setTurnPhase(LiveVoiceTurnDelegating)
					}
				}
			case moss.InboundDelegationCancelled:
				delete(h.activeDelegations, ev.DelegationID)
				if len(h.activeDelegations) == 0 && h.turnPhase == LiveVoiceTurnDelegating {
					h.setTurnPhase(LiveVoiceTurnListening)
				}
			}
			h.hooks.OnDelegationEvent(ev)
		}
	case moss.EffectInputTranscript:
		h.markActivity()
		if effect.IsFinal && strings.TrimSpace(effect.Text) != "" {
			if h.turnPhase != LiveVoiceTurnSpeaking {
				h.setTurnPhase(LiveVoiceTurnThinking)
			}
		} else if strings.TrimSpace(effect.Text) != "" {
			h.setTurnPhase(LiveVoiceTurnUserSpeaking)
		}
		return h.hooks.OnInputTranscript(effect.Text, effect.Turn, effect.IsFinal)
	case moss.EffectOutputTranscript:
		h.markActivity()
		return h.hooks.OnOutputTranscript(effect.Text, effect.IsFinal)
	}
	return nil
}

func (h *CallMossHandler) OnAudio(session *moss.Session, audio []byte) ([]moss.LiveFrame, error) {
	effects, err := session.OnBinary(audio)
	if err != nil {
		return nil, wireFailed(err.Error())
	}
	var toSend []moss.LiveFrame
	for _, eff := range effects {
		switch eff.Kind {
		case moss.EffectPlay:
			if err := h.enqueueAudio(eff.Audio); err != nil {
				return nil, err
			}
		case moss.EffectSend:
			toSend = append(toSend, eff.Frame)
		}
	}
	return toSend, nil
}

func (h *CallMossHandler) OnOutbound(session *moss.Session, msg LiveVoiceOutbound) *moss.LiveFrame {
	switch msg.Kind {
	case LiveVoiceOutboundCommentary:
		f, err := session.AppendCommentary(msg.EventID, msg.Content)
		if err != nil {
			slog.Warn("dropped MOSS commentary frame", "error", err)
			return nil
		}
		return &f
	case LiveVoiceOutboundContextUpdate:
		f, err := session.AppendInstructions(msg.EventID, msg.Content)
		if err != nil {
			slog.Warn("dropped MOSS context update frame", "error", err)
			return nil
		}
		return &f
	case LiveVoiceOutboundToolAnswer:
		h.hooks.OnToolResult(msg.CallID, msg.Output, msg.IsError)
		f, ok, err := session.ToolOutput(msg.CallID, msg.Output)
		if err != nil || !ok {
			if err != nil {
				slog.Warn("dropped MOSS tool answer", "call_id", msg.CallID, "error", err)
			}
			return nil
		}
		return &f
	case LiveVoiceOutboundDelegation:
		if msg.Delegation == nil {
			return nil
		}
		if msg.Delegation.Kind == moss.OutboundCommentaryAppend && msg.Delegation.DelegationID != nil {
			delete(h.activeDelegations, *msg.Delegation.DelegationID)
		}
		h.hooks.OnDelegationOutbound(*msg.Delegation)
		f, err := session.SendDelegationFrame(*msg.Delegation)
		if err != nil {
			slog.Warn("dropped MOSS delegation frame", "error", err)
			return nil
		}
		return &f
	default:
		return nil
	}
}

func (h *CallMossHandler) OnTick(session *moss.Session) (MossTick, error) {
	var out MossTick

	if err := h.drainPendingAudio(); err != nil {
		return out, err
	}

	// Report completed playback position so pending playback.stopped/done events emit promptly.
	h.curPlayed = moss.PCM16FramesDuration(h.audio.Completed(), h.outputRate)
	if playedFrames := session.OnPlayed(h.playedBase + h.curPlayed); len(playedFrames) > 0 {
		out.PostEvents = append(out.PostEvents, playedFrames...)
	}

	// Sync mute state changes to MOSS.
	muted := h.hooks.Muted()
	if muted != h.lastMuted {
		h.lastMuted = muted
		if f, changed := session.SetMic(!muted); changed {
			out.PreEvent = &f
		}
	}

	// Drain typed user messages injected via SayLive.
	if h.userSayRx != nil {
	drainSay:
		for {
			select {
			case text, ok := <-h.userSayRx:
				if !ok {
					h.userSayRx = nil
					break drainSay
				}
				h.userSaySeq++
				h.markActivity()
				h.hooks.OnUserTyped(text)
				evID := fmt.Sprintf("user-say-%d", h.userSaySeq)
				if f, err := session.AppendInstructions(evID, text); err == nil {
					out.PostEvents = append(out.PostEvents, f)
				}
			default:
				break drainSay
			}
		}
	}

	pcm, err := h.audio.Microphone()
	if err != nil {
		return out, wireFailed(err.Error())
	}
	if muted {
		h.hooks.OnMicLevel(0)
		h.silentMicTicks = 0
		h.hooks.OnMicSilentWarning(false)
	} else {
		rms := PCM16RMSLevel(pcm)
		h.hooks.OnMicLevel(rms)
		if rms > 0.01 {
			h.micEverActive = true
			h.silentMicTicks = 0
			h.hooks.OnMicSilentWarning(false)
			h.markActivity()
		} else if !h.micEverActive {
			h.silentMicTicks++
			if h.silentMicTicks >= SilentMicWarningTicks {
				h.hooks.OnMicSilentWarning(true)
			}
		}
		out.MicBytes = pcm
	}

	// 5-minute inactivity auto-hangup guard when nobody is speaking and no delegations are active.
	completed := h.audio.Completed()
	var inFlight uint64
	if h.enqueuedFrames > completed {
		inFlight = h.enqueuedFrames - completed
	}
	busy := inFlight > 0 || len(h.pendingAudio) > 0 || len(h.activeDelegations) > 0
	if busy {
		h.markActivity()
	} else if h.enforceIdleTimeout {
		h.idleTicks++
		if h.idleTicks >= h.idleHangupTicks {
			return out, wireFailed("MOSS Live ended after 5 minutes of silence")
		}
	}

	return out, nil
}

func runLiveCall(ctx context.Context, port LiveVoicePort) error {
	if ctx.Err() != nil {
		return nil
	}
	PreemptSpeechForCall(ctx)
	PreemptASRForCall(ctx)
	if ctx.Err() != nil {
		return nil
	}

	host, err := InstalledAudioHost()
	if err != nil {
		return &VoiceSessionError{Kind: ErrKindAudio, Cause: err}
	}
	lease, err := host.ReserveForCall()
	if err != nil {
		return &VoiceSessionError{Kind: ErrKindAudio, Cause: err}
	}
	audio := &nativeCallAudio{host: host, lease: lease}
	defer audio.Stop()

	grant, err := port.Grant()
	if err != nil {
		return &VoiceSessionError{Kind: ErrKindHost, Cause: err}
	}
	line, err := port.MossLine()
	if err != nil {
		return &VoiceSessionError{Kind: ErrKindHost, Cause: err}
	}
	voiceCall, err := port.Start(grant.Channel, grant.UID)
	if err != nil {
		return &VoiceSessionError{Kind: ErrKindHost, Cause: err}
	}
	defer port.Stop(voiceCall.AgentID)

	sayCh := make(chan string, 32)
	userSayMu.Lock()
	userSayTx = sayCh
	userSayMu.Unlock()
	defer func() {
		userSayMu.Lock()
		if userSayTx == sayCh {
			userSayTx = nil
		}
		userSayMu.Unlock()
	}()

	setup := line.Setup()
	outgoing := line.TakeOutgoing()
	handler := NewCallMossHandler(audio, &liveCallHooks{
		port:    port,
		agentID: voiceCall.AgentID,
		line:    line,
	}, sayCh, true)

	var attempt uint32
	for {
		if ctx.Err() != nil {
			return nil
		}
		sink, source, connErr := connectMoss(ctx, setup.URL(), line.BearerToken(), "MOSS Live")
		if connErr != nil {
			if isWireCancelled(connErr) {
				return nil
			}
			if attempt == 0 || attempt >= MaxReconnectAttempts {
				return &VoiceSessionError{Kind: ErrKindWire, Message: connErr.Error(), Cause: connErr}
			}
			idx := int(attempt - 1)
			if idx >= len(reconnectBackoffMs) {
				idx = len(reconnectBackoffMs) - 1
			}
			wait := reconnectBackoffMs[idx]
			attempt++
			liveSlot().WithState(func(s *LiveVoiceState) {
				s.Phase = LiveVoicePhaseReconnecting
				s.TurnPhase = LiveVoiceTurnIdle
				s.ReconnectAttempt = attempt
			})
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil
			case <-timer.C:
			}
			continue
		}

		end, runErr := RunMossSession(ctx, sink, source, setup, outgoing, handler)
		if runErr != nil {
			if isWireCancelled(runErr) {
				return nil
			}
			return &VoiceSessionError{Kind: ErrKindWire, Message: runErr.Error(), Cause: runErr}
		}
		if end.Kind == SessionEndClean {
			return nil
		}
		if ctx.Err() != nil {
			return nil
		}
		attempt++
		if attempt > MaxReconnectAttempts {
			return &VoiceSessionError{
				Kind:    ErrKindWire,
				Message: fmt.Sprintf("MOSS Live disconnected after %d reconnect attempts: %s", MaxReconnectAttempts, end.Reason),
			}
		}
		idx := int(attempt - 1)
		if idx >= len(reconnectBackoffMs) {
			idx = len(reconnectBackoffMs) - 1
		}
		wait := reconnectBackoffMs[idx]
		liveSlot().WithState(func(s *LiveVoiceState) {
			s.Phase = LiveVoicePhaseReconnecting
			s.TurnPhase = LiveVoiceTurnIdle
			s.ReconnectAttempt = attempt
		})
		if end.ResumeSetup != nil {
			setup = *end.ResumeSetup
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}
