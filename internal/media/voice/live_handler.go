package voice

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/media/moss"
)

// CallHooks handles live call lifecycle, transcript, tool, delegation, and meter updates.
// A zero-value CallHooks is safe for offline tests (with optional OnReadyFunc / OnToolCallFunc observers).
type CallHooks struct {
	port           LiveVoicePort
	agentID        string
	line           LiveVoiceLine
	log            VoiceTrajectoryLog
	sessionID      string
	OnReadyFunc    func()
	OnToolCallFunc func(moss.ToolCall)
}

func (h *CallHooks) live() bool { return h != nil && (h.port != nil || h.line != nil) }

func (h *CallHooks) OnInputTranscript(text string, turn *string, isFinal bool) error {
	if !h.live() {
		return nil
	}
	if isFinal && h.port != nil {
		if err := h.port.Heard(h.agentID, text, turn); err != nil {
			logWarn("MOSS Live failed to persist user transcript", "error", err)
		}
	}
	proj, ok := h.log.UpsertUser(text, isFinal)
	liveSlot().WithState(func(s *LiveVoiceState) {
		s.Heard = text
		if ok {
			s.Trajectory = proj
		}
	})
	if isFinal {
		notifyLiveStateObserver()
	}
	return nil
}

func (h *CallHooks) OnOutputTranscript(text string, isFinal bool) error {
	if !h.live() {
		return nil
	}
	if isFinal && h.port != nil {
		if err := h.port.Said(h.agentID, text); err != nil {
			logWarn("MOSS Live failed to persist assistant transcript", "error", err)
		}
	}
	proj, ok := h.log.UpsertAssistant(text, isFinal)
	liveSlot().WithState(func(s *LiveVoiceState) {
		s.Said = text
		if ok {
			s.Trajectory = proj
		}
	})
	if isFinal {
		notifyLiveStateObserver()
	}
	return nil
}

func (h *CallHooks) OnUserTyped(text string) {
	if !h.live() {
		return
	}
	proj, ok := h.log.UpsertUser(text, true)
	liveSlot().WithState(func(s *LiveVoiceState) {
		s.Heard = text
		if ok {
			s.Trajectory = proj
		}
	})
	notifyLiveStateObserver()
}

func (h *CallHooks) OnToolCall(call moss.ToolCall) {
	if h != nil && h.OnToolCallFunc != nil {
		h.OnToolCallFunc(call)
	}
	if !h.live() {
		return
	}
	proj := h.log.RecordToolCall(call)
	liveSlot().WithState(func(s *LiveVoiceState) { s.Trajectory = proj })
	if h.line != nil {
		h.line.OnToolCall(call)
	}
}

func (h *CallHooks) OnToolCancelled(callID string) {
	if !h.live() || h.line == nil {
		return
	}
	h.line.OnToolCancelled(callID)
}

func (h *CallHooks) OnToolResult(callID, output string, isError bool) {
	if !h.live() {
		return
	}
	proj := h.log.RecordToolResult(callID, output, isError)
	liveSlot().WithState(func(s *LiveVoiceState) { s.Trajectory = proj })
}

func (h *CallHooks) OnDelegationEvent(event moss.InboundEvent) {
	if !h.live() {
		return
	}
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
	if h.line != nil {
		h.line.OnDelegationEvent(event)
	}
}

func (h *CallHooks) OnDelegationOutbound(frame moss.OutboundFrame) {
	if !h.live() {
		return
	}
	if frame.Kind == moss.OutboundCommentaryAppend && frame.DelegationID != nil {
		if frame.Status == nil || *frame.Status != moss.AppendStatusInProgress {
			isErr := frame.Status != nil && *frame.Status == moss.AppendStatusFailed
			proj := h.log.RecordToolResult(*frame.DelegationID, frame.Content, isErr)
			liveSlot().WithState(func(s *LiveVoiceState) { s.Trajectory = proj })
		}
	}
}

func (h *CallHooks) OnTurnPhase(phase LiveVoiceTurnPhase) {
	if !h.live() {
		return
	}
	changed := false
	liveSlot().WithState(func(s *LiveVoiceState) {
		if s.Phase == LiveVoicePhaseLive && s.TurnPhase != phase {
			s.TurnPhase = phase
			changed = true
		}
	})
	if changed {
		notifyLiveStateObserver()
	}
}

func (h *CallHooks) OnMicSilentWarning(silent bool) {
	if !h.live() {
		return
	}
	changed := false
	liveSlot().WithState(func(s *LiveVoiceState) {
		if s.MicSilentWarning != silent {
			s.MicSilentWarning = silent
			changed = true
		}
	})
	if changed {
		notifyLiveStateObserver()
	}
}

func (h *CallHooks) Muted() bool {
	if !h.live() {
		return false
	}
	return liveSlot().ReadState(func(s *LiveVoiceState) LiveVoiceState { return *s }).Muted
}

func (h *CallHooks) OnReady() {
	if h != nil && h.OnReadyFunc != nil {
		h.OnReadyFunc()
	}
	if !h.live() {
		return
	}
	if h.line != nil {
		h.line.OnReady()
	}
	liveSlot().WithState(func(s *LiveVoiceState) {
		if h.sessionID != "" {
			s.SessionID = h.sessionID
		}
		if s.Phase == LiveVoicePhaseConnecting || s.Phase == LiveVoicePhaseReconnecting {
			s.Phase = LiveVoicePhaseLive
			s.TurnPhase = LiveVoiceTurnListening
			s.ReconnectAttempt = 0
			s.Problem = nil
		}
	})
	notifyLiveStateObserver()
}

func (h *CallHooks) OnMicLevel(raw float64) {
	if !h.live() {
		return
	}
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
// 100ms interrupt slicing, played_audio_ms tracking, silent-mic hint, speech-hold gate, and 5-min idle hangup.
type CallMossHandler struct {
	audio              CallAudio
	hooks              *CallHooks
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
func NewCallMossHandler(audio CallAudio, hooks *CallHooks, userSayRx <-chan string, enforceIdleTimeout bool) *CallMossHandler {
	if hooks == nil {
		hooks = &CallHooks{}
	}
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
	ClearSpeechHold()
	h.audio.Stop()
	h.audioStarted = false
}

// CanRollover reports whether the live voice call is currently in a quiet turn gap
// suitable for proactive 55-minute WebSocket rollover before MOSS-Live-1.1's 60-minute cap.
func (h *CallMossHandler) CanRollover() bool {
	if len(h.activeDelegations) > 0 || len(h.pendingAudio) > 0 {
		return false
	}
	if h.turnPhase != LiveVoiceTurnListening && h.turnPhase != LiveVoiceTurnPaused {
		return false
	}
	completed := h.audio.Completed()
	return h.enqueuedFrames <= completed
}

func (h *CallMossHandler) setTurnPhase(next LiveVoiceTurnPhase) {
	if h.turnPhase != next {
		h.turnPhase = next
		h.hooks.OnTurnPhase(next)
	}
}

func (h *CallMossHandler) markActivity() { h.idleTicks = 0 }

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
		sliceFrames := max(int(rate)/10, 1)
		sliceBytes := sliceFrames * 2
		if len(pcm) <= sliceBytes {
			cp := append([]byte(nil), pcm...)
			h.pendingBytes += len(cp)
			h.pendingAudio = append(h.pendingAudio, cp)
		} else {
			for off := 0; off < len(pcm); off += sliceBytes {
				end := min(off+sliceBytes, len(pcm))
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
	h.hooks.sessionID = sessionID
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

func (h *CallMossHandler) AfterReady() { h.hooks.OnReady() }

func (h *CallMossHandler) OnEffect(effect moss.Effect) error {
	switch effect.Kind {
	case moss.EffectPlay:
		return h.enqueueAudio(effect.Audio)
	case moss.EffectFlush:
		return h.flushAudio(h.curPlayed)
	case moss.EffectSpeechStarted:
		ArmSpeechHold(DefaultSpeechHoldDuration)
		h.markActivity()
		h.setTurnPhase(LiveVoiceTurnUserSpeaking)
	case moss.EffectInputCompleted:
		ClearSpeechHold()
		if effect.Outcome == "no_response" && h.turnPhase == LiveVoiceTurnUserSpeaking {
			if len(h.activeDelegations) == 0 {
				h.setTurnPhase(LiveVoiceTurnListening)
			} else {
				h.setTurnPhase(LiveVoiceTurnDelegating)
			}
		}
	case moss.EffectPaused:
		if len(h.activeDelegations) == 0 {
			h.setTurnPhase(LiveVoiceTurnPaused)
		}
	case moss.EffectResumed:
		if h.turnPhase == LiveVoiceTurnPaused {
			h.setTurnPhase(LiveVoiceTurnListening)
		}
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
		if effect.IsFinal {
			ClearSpeechHold()
		}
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

func (h *CallMossHandler) OnOutbound(session *moss.Session, msg LiveVoiceOutbound) []moss.LiveFrame {
	switch msg.Kind {
	case LiveVoiceOutboundCommentary:
		f, err := session.AppendCommentary(msg.EventID, msg.Content)
		if err != nil {
			slog.Warn("dropped MOSS commentary frame", "error", err)
			return nil
		}
		return []moss.LiveFrame{f}
	case LiveVoiceOutboundContextUpdate:
		f, err := session.AppendInstructions(msg.EventID, msg.Content)
		if err != nil {
			slog.Warn("dropped MOSS context update frame", "error", err)
			return nil
		}
		return []moss.LiveFrame{f}
	case LiveVoiceOutboundToolAnswer:
		h.hooks.OnToolResult(msg.CallID, msg.Output, msg.IsError)
		f, ok, err := session.ToolOutput(msg.CallID, msg.Output)
		if err != nil || !ok {
			if err != nil {
				slog.Warn("dropped MOSS tool answer", "call_id", msg.CallID, "error", err)
			}
			return nil
		}
		return []moss.LiveFrame{f}
	case LiveVoiceOutboundDelegation:
		if msg.Delegation == nil {
			return nil
		}
		if msg.Delegation.Kind == moss.OutboundCommentaryAppend && msg.Delegation.DelegationID != nil {
			if msg.Delegation.Status == nil || *msg.Delegation.Status != moss.AppendStatusInProgress {
				delete(h.activeDelegations, *msg.Delegation.DelegationID)
				if len(h.activeDelegations) == 0 && h.turnPhase == LiveVoiceTurnDelegating {
					h.setTurnPhase(LiveVoiceTurnListening)
				}
			}
		}
		h.hooks.OnDelegationOutbound(*msg.Delegation)
		f, err := session.SendDelegationFrame(*msg.Delegation)
		if err != nil {
			slog.Warn("dropped MOSS delegation frame", "error", err)
			return nil
		}
		return []moss.LiveFrame{f}
	case LiveVoiceOutboundSpeech:
		f, err := session.CreateSpeechResponse(msg.EventID, msg.Content, msg.Interrupt)
		if err != nil {
			slog.Warn("dropped MOSS speech frame", "error", err)
			return nil
		}
		return []moss.LiveFrame{f}
	case LiveVoiceOutboundImageContext:
		imf, err := session.CreateUserImageMessage(msg.ItemID, msg.Content, msg.ImageDataURLs...)
		if err != nil {
			slog.Warn("dropped MOSS image context frame", "error", err)
			return nil
		}
		return []moss.LiveFrame{imf}
	case LiveVoiceOutboundImagePrompt:
		imf, err := session.CreateUserImageMessage(msg.ItemID, msg.Content, msg.ImageDataURLs...)
		if err != nil {
			slog.Warn("dropped MOSS image message frame", "error", err)
			return nil
		}
		prompt := strings.TrimSpace(msg.Content)
		if prompt == "" {
			prompt = "请根据刚才上传的屏幕截图简要回答用户。"
		}
		rf, err := session.CreateInstructedResponse(msg.EventID, prompt, msg.Interrupt)
		if err != nil {
			return []moss.LiveFrame{imf}
		}
		return []moss.LiveFrame{imf, rf}
	case LiveVoiceOutboundScenario:
		f, err := session.UpdateScenario(msg.ScenarioPreset, msg.Content)
		if err != nil {
			slog.Warn("dropped MOSS scenario update", "error", err)
			return nil
		}
		return []moss.LiveFrame{f}
	default:
		return nil
	}
}

func (h *CallMossHandler) OnTick(session *moss.Session) (MossTick, error) {
	var out MossTick
	if err := h.drainPendingAudio(); err != nil {
		return out, err
	}
	h.curPlayed = moss.PCM16FramesDuration(h.audio.Completed(), h.outputRate)
	if playedFrames := session.OnPlayed(h.playedBase + h.curPlayed); len(playedFrames) > 0 {
		out.PostEvents = append(out.PostEvents, playedFrames...)
	}

	muted := h.hooks.Muted()
	if muted != h.lastMuted {
		h.lastMuted = muted
		if f, changed := session.SetMic(!muted); changed {
			out.PreEvent = &f
		}
	}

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
				itemID := fmt.Sprintf("user_say_%d", h.userSaySeq)
				evID := fmt.Sprintf("user_say_resp_%d", h.userSaySeq)
				if mf, err := session.CreateUserMessage(itemID, text); err == nil {
					out.PostEvents = append(out.PostEvents, mf)
					if rf, rErr := session.CreateInstructedResponse(evID, text, false); rErr == nil {
						out.PostEvents = append(out.PostEvents, rf)
					}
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
	handler := NewCallMossHandler(audio, &CallHooks{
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
			idx := min(int(attempt-1), len(reconnectBackoffMs)-1)
			wait := reconnectBackoffMs[idx]
			attempt++
			liveSlot().WithState(func(s *LiveVoiceState) {
				s.Phase = LiveVoicePhaseReconnecting
				s.TurnPhase = LiveVoiceTurnIdle
				s.ReconnectAttempt = attempt
			})
			notifyLiveStateObserver()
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
		if end.ResumeSetup != nil {
			setup = *end.ResumeSetup
		}
		if end.Proactive {
			attempt = 0
			continue
		}
		attempt++
		if attempt > MaxReconnectAttempts {
			return &VoiceSessionError{
				Kind:    ErrKindWire,
				Message: fmt.Sprintf("MOSS Live disconnected after %d reconnect attempts: %s", MaxReconnectAttempts, end.Reason),
			}
		}
		idx := min(int(attempt-1), len(reconnectBackoffMs)-1)
		wait := reconnectBackoffMs[idx]
		liveSlot().WithState(func(s *LiveVoiceState) {
			s.Phase = LiveVoicePhaseReconnecting
			s.TurnPhase = LiveVoiceTurnIdle
			s.ReconnectAttempt = attempt
		})
		notifyLiveStateObserver()
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}
