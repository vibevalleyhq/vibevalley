package media

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

const (
	// MaxReconnectAttempts bounds automatic Session.Resume retries after a live drop.
	maxReconnectAttempts uint32 = 3
	// SilentMicWarningTicks is 8 seconds of silent unmuted 20ms ticks before surfacing a mic check hint.
	silentMicWarningTicks uint64 = 400
	// IdleHangupTicks is 5 minutes (15,000 * 20ms) of inactivity before auto-hangup.
	intIdleHangupTicks uint64 = 15_000
	// DefaultSpeechHoldDuration is the maximum barge-in hold window applied when user speech starts.
	defaultSpeechHoldDuration = 3 * time.Second
)

var reconnectBackoffMs = [3]time.Duration{
	800 * time.Millisecond,
	2000 * time.Millisecond,
	4000 * time.Millisecond,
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

// LiveState returns the current live voice call state (or runtime-wide state when owner is empty).
func (rt *VoiceRuntime) LiveState(owner string) LiveVoiceState {
	if owner == "" {
		return rt.live.ReadState(func(s *LiveVoiceState) LiveVoiceState { return cloneLiveState(*s) })
	}
	return rt.live.State(owner)
}

// StartLive starts a full-duplex MOSS Live call, preempting any active TTS speech or ASR dictation.
func (rt *VoiceRuntime) StartLive(port LiveVoicePort, owner string) (LiveVoiceState, error) {
	if owner == "" || len(owner) > 128 {
		return LiveVoiceState{}, &voiceSessionError{Kind: errKindInvalidOwner, Message: "voice call requires an owner ID"}
	}
	st, err := rt.live.TryStart(
		"voice.live.run",
		owner,
		"a voice call is already open",
		func() LiveVoiceState {
			return LiveVoiceState{
				Phase:     LiveVoicePhaseConnecting,
				TurnPhase: LiveVoiceTurnIdle,
			}
		},
		func(pair cancelPair) error {
			return rt.runLiveCall(pair.AbortCtx, port)
		},
		func(s *LiveVoiceState, err error) {
			rt.ClearSpeechHold()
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
			rt.live.tasks.Go("voice.live.observer", func(_ context.Context) {
				rt.notifyLiveStateObserverSnap(snap)
			})
		},
	)
	if err == nil {
		rt.notifyLiveStateObserver()
	}
	return st, err
}

// StopLive terminates the active MOSS Live call.
func (rt *VoiceRuntime) StopLive(owner *string) LiveVoiceState {
	rt.ClearSpeechHold()
	var st LiveVoiceState
	if owner == nil || *owner == "" {
		st = rt.live.Stop("", false, func(s *LiveVoiceState) {
			s.Phase = LiveVoicePhaseStopping
			s.TurnPhase = LiveVoiceTurnIdle
		})
	} else {
		st = rt.live.Stop(*owner, true, func(s *LiveVoiceState) {
			s.Phase = LiveVoicePhaseStopping
			s.TurnPhase = LiveVoiceTurnIdle
		})
	}
	rt.notifyLiveStateObserver()
	return st
}

// MuteLive toggles microphone mute on the active MOSS Live call.
func (rt *VoiceRuntime) MuteLive(owner string, muted bool) LiveVoiceState {
	apply := func(s *LiveVoiceState) {
		s.Muted = muted
		if muted {
			s.MicLevel = 0
			s.MicSilentWarning = false
		}
	}
	var st LiveVoiceState
	if owner == "" {
		st = rt.live.ReadState(func(s *LiveVoiceState) LiveVoiceState {
			apply(s)
			return cloneLiveState(*s)
		})
	} else {
		st = rt.live.UpdateOwned(owner, apply)
	}
	rt.notifyLiveStateObserver()
	return st
}

// SayLive injects typed user text into the currently active MOSS Live call.
func (rt *VoiceRuntime) SayLive(owner, text string) (LiveVoiceState, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return rt.LiveState(owner), nil
	}
	rt.userSayMu.Lock()
	tx := rt.userSayTx
	rt.userSayMu.Unlock()
	if tx == nil {
		return LiveVoiceState{}, &voiceSessionError{Kind: errKindWire, Message: "no active MOSS Live call"}
	}
	select {
	case tx <- trimmed:
		return rt.LiveState(owner), nil
	default:
		return LiveVoiceState{}, &voiceSessionError{Kind: errKindWire, Message: "MOSS Live message queue is full"}
	}
}

// VoiceTrajectoryLog tracks bounded conversation events with consecutive VAD-split user turn merging.
type voiceTrajectoryLog struct {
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

func (l *voiceTrajectoryLog) allocSeq() int64 {
	l.nextSeq++
	return l.nextSeq
}

func (l *voiceTrajectoryLog) monotonicNow() int64 {
	now := max(time.Now().UnixMilli(), l.lastTimeMs)
	l.lastTimeMs = now
	return now
}

func (l *voiceTrajectoryLog) runID() string {
	idx := l.turnIdx
	if idx == 0 {
		idx = 1
	}
	return fmt.Sprintf("voice-turn-%d", idx)
}

func (l *voiceTrajectoryLog) trim() {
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

func (l *voiceTrajectoryLog) snapshot() []VoiceTrajectoryEvent {
	out := make([]VoiceTrajectoryEvent, len(l.events))
	copy(out, l.events)
	return out
}

// UpsertUser appends or updates the current user turn, merging consecutive VAD-split user segments.
func (l *voiceTrajectoryLog) UpsertUser(text string, isFinal bool) ([]VoiceTrajectoryEvent, bool) {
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
func (l *voiceTrajectoryLog) UpsertAssistant(text string, isFinal bool) ([]VoiceTrajectoryEvent, bool) {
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
func (l *voiceTrajectoryLog) RecordToolCall(call ToolCall) []VoiceTrajectoryEvent {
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
func (l *voiceTrajectoryLog) RecordToolResult(callID, output string, isError bool) []VoiceTrajectoryEvent {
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
type callAudio interface {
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

func logWarn(msg string, args ...any) {
	slog.Warn(msg, args...)
}

func (rt *VoiceRuntime) runLiveCall(ctx context.Context, port LiveVoicePort) error {
	if ctx.Err() != nil {
		return nil
	}
	rt.PreemptSpeechForCall(ctx)
	rt.PreemptASRForCall(ctx)
	if ctx.Err() != nil {
		return nil
	}

	host, err := InstalledAudioHost()
	if err != nil {
		return &voiceSessionError{Kind: errKindAudio, Cause: err}
	}
	lease, err := host.ReserveForCall()
	if err != nil {
		return &voiceSessionError{Kind: errKindAudio, Cause: err}
	}
	audio := &nativeCallAudio{host: host, lease: lease}
	defer audio.Stop()

	grant, err := port.Grant()
	if err != nil {
		return &voiceSessionError{Kind: errKindHost, Cause: err}
	}
	line, err := port.MossLine()
	if err != nil {
		return &voiceSessionError{Kind: errKindHost, Cause: err}
	}
	voiceCall, err := port.Start(grant.Channel, grant.UID)
	if err != nil {
		return &voiceSessionError{Kind: errKindHost, Cause: err}
	}
	defer port.Stop(voiceCall.AgentID)

	sayCh := make(chan string, 32)
	rt.userSayMu.Lock()
	rt.userSayTx = sayCh
	rt.userSayMu.Unlock()
	defer func() {
		rt.userSayMu.Lock()
		if rt.userSayTx == sayCh {
			rt.userSayTx = nil
		}
		rt.userSayMu.Unlock()
	}()

	setup := line.Setup()
	outgoing := line.TakeOutgoing()
	handler := newCallMossHandler(audio, &liveCallHooks{
		rt:      rt,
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
			if attempt == 0 || attempt >= maxReconnectAttempts {
				return &voiceSessionError{Kind: errKindWire, Message: connErr.Error(), Cause: connErr}
			}
			idx := min(int(attempt-1), len(reconnectBackoffMs)-1)
			wait := reconnectBackoffMs[idx]
			attempt++
			rt.live.WithState(func(s *LiveVoiceState) {
				s.Phase = LiveVoicePhaseReconnecting
				s.TurnPhase = LiveVoiceTurnIdle
				s.ReconnectAttempt = attempt
			})
			rt.notifyLiveStateObserver()
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil
			case <-timer.C:
			}
			continue
		}

		end, runErr := runMossSession(ctx, sink, source, setup, outgoing, handler)
		if runErr != nil {
			if isWireCancelled(runErr) {
				return nil
			}
			return &voiceSessionError{Kind: errKindWire, Message: runErr.Error(), Cause: runErr}
		}
		if end.Kind == sessionEndClean {
			return nil
		}
		if ctx.Err() != nil {
			return nil
		}
		if end.ResumeSetup != nil {
			setup = *end.ResumeSetup
		}
		if end.Proactive {
			attempt = 0
			continue
		}
		attempt++
		if attempt > maxReconnectAttempts {
			return &voiceSessionError{
				Kind:    errKindWire,
				Message: fmt.Sprintf("MOSS Live disconnected after %d reconnect attempts: %s", maxReconnectAttempts, end.Reason),
			}
		}
		idx := min(int(attempt-1), len(reconnectBackoffMs)-1)
		wait := reconnectBackoffMs[idx]
		rt.live.WithState(func(s *LiveVoiceState) {
			s.Phase = LiveVoicePhaseReconnecting
			s.TurnPhase = LiveVoiceTurnIdle
			s.ReconnectAttempt = attempt
		})
		rt.notifyLiveStateObserver()
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}
