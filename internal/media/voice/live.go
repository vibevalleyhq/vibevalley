package voice

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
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
	// DefaultSpeechHoldDuration is the maximum barge-in hold window applied when user speech starts.
	DefaultSpeechHoldDuration = 3 * time.Second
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
	LiveVoiceTurnPaused       LiveVoiceTurnPhase = "paused"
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
	SessionID        string                 `json:"sessionId,omitempty"`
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

	stateObsMu sync.RWMutex
	stateObsFn func(LiveVoiceState)

	speechHoldUntilNs atomic.Int64
)

func liveSlot() *OwnerSlot[LiveVoiceState] {
	liveSlotOnce.Do(func() {
		liveSlotInst = NewOwnerSlot(defaultLiveState, cloneLiveState)
	})
	return liveSlotInst
}

// SetLiveStateObserver registers a callback notified on semantic LiveVoiceState changes
// (phase, turn phase, mute, session id, transcripts, and errors; never spammed on 20ms mic RMS ticks).
func SetLiveStateObserver(fn func(LiveVoiceState)) {
	stateObsMu.Lock()
	stateObsFn = fn
	stateObsMu.Unlock()
}

func notifyLiveStateObserver() {
	notifyLiveStateObserverSnap(LiveState(""))
}

func notifyLiveStateObserverSnap(snap LiveVoiceState) {
	stateObsMu.RLock()
	fn := stateObsFn
	stateObsMu.RUnlock()
	if fn != nil {
		fn(snap)
	}
}

// ArmSpeechHold activates the barge-in input hold gate for d (defaults to DefaultSpeechHoldDuration).
// Mutating desktop input actions check WaitForSpeechHoldClear before posting OS mouse/keyboard events.
func ArmSpeechHold(d time.Duration) {
	if d <= 0 {
		d = DefaultSpeechHoldDuration
	}
	speechHoldUntilNs.Store(time.Now().Add(d).UnixNano())
}

// ClearSpeechHold immediately releases any active barge-in input hold gate.
func ClearSpeechHold() {
	speechHoldUntilNs.Store(0)
}

// IsSpeechHoldActive reports whether user barge-in speech is currently holding mutating OS inputs.
func IsSpeechHoldActive() bool {
	until := speechHoldUntilNs.Load()
	return until > 0 && time.Now().UnixNano() < until
}

// WaitForSpeechHoldClear blocks while user barge-in speech is in progress (up to the hold deadline)
// and aborts immediately if ctx is cancelled (e.g. when the user said "停！" and cancelled the delegation).
func WaitForSpeechHoldClear(ctx context.Context) error {
	for IsSpeechHoldActive() {
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		timer := time.NewTimer(25 * time.Millisecond)
		if ctx != nil {
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		} else {
			<-timer.C
		}
	}
	if ctx != nil {
		return ctx.Err()
	}
	return nil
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
	st, err := liveSlot().TryStart(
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
			ClearSpeechHold()
			s.Phase = LiveVoicePhaseIdle
			s.TurnPhase = LiveVoiceTurnIdle
			s.SessionID = ""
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
			snap := cloneLiveState(*s)
			liveSlot().tasks.Go("voice.live.observer", func(_ context.Context) {
				notifyLiveStateObserverSnap(snap)
			})
		},
	)
	if err == nil {
		notifyLiveStateObserver()
	}
	return st, err
}

// StopLive terminates the active MOSS Live call.
func StopLive(owner *string) LiveVoiceState {
	ClearSpeechHold()
	var st LiveVoiceState
	if owner == nil || *owner == "" {
		st = liveSlot().Stop("", false, func(s *LiveVoiceState) {
			s.Phase = LiveVoicePhaseStopping
			s.TurnPhase = LiveVoiceTurnIdle
		})
	} else {
		st = liveSlot().Stop(*owner, true, func(s *LiveVoiceState) {
			s.Phase = LiveVoicePhaseStopping
			s.TurnPhase = LiveVoiceTurnIdle
		})
	}
	notifyLiveStateObserver()
	return st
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
	var st LiveVoiceState
	if owner == "" {
		st = liveSlot().ReadState(func(s *LiveVoiceState) LiveVoiceState {
			apply(s)
			return cloneLiveState(*s)
		})
	} else {
		st = liveSlot().UpdateOwned(owner, apply)
	}
	notifyLiveStateObserver()
	return st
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
	now := max(time.Now().UnixMilli(), l.lastTimeMs)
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

// CallAudio handles full-duplex call audio I/O for live calls (production & tests).
type CallAudio struct {
	StartFn      func(outputSampleRate uint32) error
	MicrophoneFn func() ([]byte, error)
	AppendFn     func(pcm []byte) error
	CompletedFn  func() uint64
	CutFn        func(outputSampleRate uint32) error
	StopFn       func()
}

func newNativeCallAudio(host *EngineAudioHost, lease AudioLease) *CallAudio {
	return &CallAudio{
		StartFn: func(rate uint32) error {
			return host.StartCallDuplex(PcmFormat{SampleRate: rate, Channels: 1})
		},
		MicrophoneFn: host.CaptureRead,
		AppendFn:     host.AppendBytes,
		CompletedFn:  host.CompletedFrames,
		CutFn: func(rate uint32) error {
			return host.StartPCM(PcmFormat{SampleRate: rate, Channels: 1})
		},
		StopFn: func() {
			host.CaptureStop()
			host.StopOutput()
			if lease != nil {
				lease.Release()
				lease = nil
			}
		},
	}
}

func (a *CallAudio) Start(rate uint32) error {
	if a == nil || a.StartFn == nil {
		return nil
	}
	return a.StartFn(rate)
}

func (a *CallAudio) Microphone() ([]byte, error) {
	if a == nil || a.MicrophoneFn == nil {
		return nil, nil
	}
	return a.MicrophoneFn()
}

func (a *CallAudio) Append(pcm []byte) error {
	if a == nil || a.AppendFn == nil {
		return nil
	}
	return a.AppendFn(pcm)
}

func (a *CallAudio) Completed() uint64 {
	if a == nil || a.CompletedFn == nil {
		return 0
	}
	return a.CompletedFn()
}

func (a *CallAudio) Cut(rate uint32) error {
	if a == nil || a.CutFn == nil {
		return nil
	}
	return a.CutFn(rate)
}

func (a *CallAudio) Stop() {
	if a != nil && a.StopFn != nil {
		a.StopFn()
	}
}

func logWarn(msg string, args ...any) {
	slog.Warn(msg, args...)
}
