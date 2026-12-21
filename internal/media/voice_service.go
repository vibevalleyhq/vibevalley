// Package voice implements the isolated live voice workflow service.
// It has zero SQL table dependencies and communicates solely via explicit ports and callbacks.
package media

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// VoiceDeps declares the explicit, immutable dependencies of the Voice workflow service.
type VoiceDeps struct {
	Readiness   func() map[protocol.Feature]protocol.Readiness
	MossAccount func() (apiKey, wsURL, model string, ok bool)
	Clock       kitcore.Clock
	Runtime     *VoiceRuntime
	Port        VoiceCallPort
	NextSeq     func(ctx context.Context) int64
	SyncSlices  func(context.Context, protocol.SliceMask)
}

// VoiceFastTool describes one of the low-latency fast tools available during a live voice call.
type VoiceFastTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// VoiceFastTools lists the canonical fast tools exposed to live voice workflows.
var VoiceFastTools = []VoiceFastTool{
	{Name: "status_summary", Description: "Summarize active issues, sessions, and unread messages."},
	{Name: "list_issues", Description: "List open issues on the board."},
	{Name: "create_issue", Description: "Create a new issue on the board."},
	{Name: "send_message", Description: "Post a message into a collaboration channel."},
	{Name: "list_notes", Description: "List recent notes."},
	{Name: "read_note", Description: "Read a note summary by id."},
	{Name: "stop_session", Description: "Stop a running coding session."},
}

// VoiceCallPort abstracts the active live voice transport (MOSS Live or fake test port).
type VoiceCallPort interface {
	StartCall(ctx context.Context, agentID string) error
	StopCall(ctx context.Context, reason string) error
	State() protocol.CallState
}

// VoiceCallControls may be implemented by a VoiceCallPort to support mute, typed speech,
// scene context priming, and delegated action status projection.
type VoiceCallControls interface {
	SetCallContext(sceneCtx string)
	MuteCall(muted bool) error
	SayCall(text string) error
	ActiveTask() string
}

// VoiceDelegationRunner executes delegated voice tool calls asynchronously against server domains.
type VoiceDelegationRunner interface {
	ExecuteTool(ctx context.Context, toolName string, args json.RawMessage) (string, error)
}

// VoiceService coordinates live voice call state transitions and fast-tool delegation
// directly over its owned VoiceRuntime without maintaining a shadow LiveVoiceState mirror.
type VoiceService struct {
	mu          sync.Mutex
	readiness   func() map[protocol.Feature]protocol.Readiness
	mossAccount func() (apiKey, wsURL, model string, ok bool)
	clock       kitcore.Clock
	rt          *VoiceRuntime
	port        VoiceCallPort
	nextSeq     func(ctx context.Context) int64
	syncSlices  func(context.Context, protocol.SliceMask)
	runner      VoiceDelegationRunner

	agentID    string
	stopReason string
	updatedAt  int64
}

// NewVoiceService creates a VoiceService in Idle state owning an isolated VoiceRuntime.
func NewVoiceService(deps VoiceDeps) *VoiceService {
	clk := deps.Clock
	if clk == nil {
		clk = kitcore.SystemClock{}
	}
	rt := deps.Runtime
	if rt == nil {
		rt = NewVoiceRuntime()
	}
	v := &VoiceService{
		readiness:   deps.Readiness,
		mossAccount: deps.MossAccount,
		clock:       clk,
		rt:          rt,
		port:        deps.Port,
		nextSeq:     deps.NextSeq,
		syncSlices:  deps.SyncSlices,
	}
	rt.SetLiveStateObserver(func(ms LiveVoiceState) {
		v.mu.Lock()
		if ms.Phase == LiveVoicePhaseLive {
			v.stopReason = ""
		}
		v.updatedAt = v.nowMS()
		stopReason := v.stopReason
		v.mu.Unlock()
		st, rs := callStateFromLive(ms, stopReason)
		v.emit(context.Background(), st, rs)
	})
	return v
}

// Runtime returns the isolated VoiceRuntime owned by this VoiceService.
func (v *VoiceService) Runtime() *VoiceRuntime { return v.rt }

func (v *VoiceService) nowMS() int64 { return v.clock.Now().UnixMilli() }

func callStateFromLive(ms LiveVoiceState, stopReason string) (protocol.CallState, string) {
	switch ms.Phase {
	case LiveVoicePhaseConnecting, LiveVoicePhaseReconnecting:
		return protocol.CallStateConnecting, ""
	case LiveVoicePhaseLive:
		return protocol.CallStateLive, ""
	case LiveVoicePhaseStopping:
		return protocol.CallStateEnding, stopReason
	default:
		if ms.Problem != nil && strings.TrimSpace(*ms.Problem) != "" {
			return protocol.CallStateError, strings.TrimSpace(*ms.Problem)
		}
		return protocol.CallStateIdle, stopReason
	}
}

// SetPort attaches or replaces the active VoiceCallPort after service construction.
func (v *VoiceService) SetPort(port VoiceCallPort) {
	v.mu.Lock()
	v.port = port
	v.mu.Unlock()
}

// SetRunner attaches the VoiceDelegationRunner for fast workspace tools.
func (v *VoiceService) SetRunner(r VoiceDelegationRunner) {
	v.mu.Lock()
	v.runner = r
	v.mu.Unlock()
}

// State returns the current CallState and reason derived directly from the owned VoiceRuntime.
func (v *VoiceService) State() (protocol.CallState, string) {
	ms := v.rt.LiveState("")
	v.mu.Lock()
	stopReason := v.stopReason
	v.mu.Unlock()
	return callStateFromLive(ms, stopReason)
}

// CallStatus returns a value snapshot of the live voice call state from the owned VoiceRuntime.
func (v *VoiceService) CallStatus() protocol.VoiceCallStatus {
	ms := v.rt.LiveState("")
	v.mu.Lock()
	agentID := v.agentID
	stopReason := v.stopReason
	updatedAt := v.updatedAt
	port := v.port
	v.mu.Unlock()

	callState, reason := callStateFromLive(ms, stopReason)
	if updatedAt == 0 {
		updatedAt = v.nowMS()
	}
	st := protocol.VoiceCallStatus{
		State:            callState,
		TurnPhase:        string(ms.TurnPhase),
		SessionId:        ms.SessionID,
		AgentId:          agentID,
		Muted:            ms.Muted,
		MicSilentWarning: ms.MicSilentWarning,
		Heard:            ms.Heard,
		Said:             ms.Said,
		Reason:           reason,
		UpdatedAt:        updatedAt,
	}
	if ctrl, ok := port.(VoiceCallControls); ok {
		st.ActiveTask = ctrl.ActiveTask()
	}
	return st
}

// InboxVoiceCall returns non-nil VoiceCallStatus when a call is active, connecting, ending, or in error.
func (v *VoiceService) InboxVoiceCall() *protocol.VoiceCallStatus {
	st := v.CallStatus()
	if st.State == protocol.CallStateIdle && st.Reason == "" && st.ActiveTask == "" {
		return nil
	}
	return &st
}

// SyncFromMediaState applies an external LiveVoiceState directly onto the canonical VoiceRuntime state
// and triggers an InboxSlice projection update.
func (v *VoiceService) SyncFromMediaState(ms LiveVoiceState) {
	v.rt.live.WithState(func(s *LiveVoiceState) {
		s.Phase = ms.Phase
		s.TurnPhase = ms.TurnPhase
		if ms.SessionID != "" || ms.Phase == LiveVoicePhaseIdle {
			s.SessionID = ms.SessionID
		}
		s.Muted = ms.Muted
		s.MicSilentWarning = ms.MicSilentWarning
		if ms.Heard != "" || ms.Phase == LiveVoicePhaseIdle {
			s.Heard = ms.Heard
		}
		if ms.Said != "" || ms.Phase == LiveVoicePhaseIdle {
			s.Said = ms.Said
		}
		if ms.Problem != nil && strings.TrimSpace(*ms.Problem) != "" {
			p := strings.TrimSpace(*ms.Problem)
			s.Problem = &p
		} else if ms.Phase == LiveVoicePhaseLive || ms.Phase == LiveVoicePhaseConnecting || ms.Phase == LiveVoicePhaseReconnecting || ms.Phase == LiveVoicePhaseIdle {
			s.Problem = nil
		}
		if len(ms.Trajectory) > 0 || ms.Phase == LiveVoicePhaseIdle {
			s.Trajectory = append([]VoiceTrajectoryEvent(nil), ms.Trajectory...)
		}
	})
	v.mu.Lock()
	if ms.Phase == LiveVoicePhaseLive {
		v.stopReason = ""
	}
	v.updatedAt = v.nowMS()
	stopReason := v.stopReason
	v.mu.Unlock()
	curState, curReason := callStateFromLive(ms, stopReason)
	v.emit(context.Background(), curState, curReason)
}

// NotifyTaskUpdate triggers an InboxSlice sync when a delegated action task starts, progresses, or ends.
func (v *VoiceService) NotifyTaskUpdate(ctx context.Context) {
	v.mu.Lock()
	v.updatedAt = v.nowMS()
	stopReason := v.stopReason
	v.mu.Unlock()
	st, rs := callStateFromLive(v.rt.LiveState(""), stopReason)
	v.emit(ctx, st, rs)
}

// FastTools returns the canonical VoiceFastTools.
func (v *VoiceService) FastTools() []VoiceFastTool {
	cp := make([]VoiceFastTool, len(VoiceFastTools))
	copy(cp, VoiceFastTools)
	return cp
}

// Start transitions the call into Connecting -> Live via VoiceCallPort (if configured).
func (v *VoiceService) Start(ctx context.Context, agentID string) *protocol.ApiError {
	_, apiErr := v.StartCall(ctx, protocol.VoiceCallStartInput{AgentId: agentID})
	return apiErr
}

// StartCall starts a full-duplex MOSS Live voice call (`voice.call.start`).
func (v *VoiceService) StartCall(ctx context.Context, req protocol.VoiceCallStartInput) (protocol.VoiceCallStatus, *protocol.ApiError) {
	agentID := strings.TrimSpace(req.AgentId)
	if agentID == "" {
		agentID = protocol.DefaultOrchestrator
	}

	alreadyActive := false
	v.rt.live.WithState(func(s *LiveVoiceState) {
		if s.Phase == LiveVoicePhaseLive || s.Phase == LiveVoicePhaseConnecting || s.Phase == LiveVoicePhaseReconnecting {
			alreadyActive = true
			return
		}
		*s = LiveVoiceState{
			Phase:     LiveVoicePhaseConnecting,
			TurnPhase: LiveVoiceTurnIdle,
		}
	})
	if alreadyActive {
		return v.CallStatus(), protocol.NewApiError(protocol.BizCodeVoiceCallFailed, "call already active")
	}

	v.mu.Lock()
	port := v.port
	v.agentID = agentID
	v.stopReason = ""
	v.updatedAt = v.nowMS()
	v.mu.Unlock()

	if ctrl, ok := port.(VoiceCallControls); ok {
		ctrl.SetCallContext(strings.TrimSpace(req.Context))
	}

	v.emit(ctx, protocol.CallStateConnecting, "")
	if port != nil {
		if err := port.StartCall(ctx, agentID); err != nil {
			msg := err.Error()
			v.rt.live.WithState(func(s *LiveVoiceState) {
				s.Phase = LiveVoicePhaseIdle
				s.TurnPhase = LiveVoiceTurnIdle
				s.Problem = &msg
			})
			v.mu.Lock()
			v.updatedAt = v.nowMS()
			v.mu.Unlock()
			v.emit(ctx, protocol.CallStateError, msg)
			return v.CallStatus(), protocol.NewApiError(protocol.BizCodeVoiceCallFailed, msg)
		}
		// Synchronous test ports transition straight to Live; async media ports report Connecting first
		// and transition to Live once MOSS session_attached + media.configured complete.
		if port.State() == protocol.CallStateLive {
			v.rt.live.WithState(func(s *LiveVoiceState) {
				s.Phase = LiveVoicePhaseLive
				s.TurnPhase = LiveVoiceTurnListening
				s.Problem = nil
			})
			v.mu.Lock()
			v.updatedAt = v.nowMS()
			v.mu.Unlock()
			v.emit(ctx, protocol.CallStateLive, "")
		}
	} else {
		v.rt.live.WithState(func(s *LiveVoiceState) {
			s.Phase = LiveVoicePhaseLive
			s.TurnPhase = LiveVoiceTurnListening
			s.Problem = nil
		})
		v.mu.Lock()
		v.updatedAt = v.nowMS()
		v.mu.Unlock()
		v.emit(ctx, protocol.CallStateLive, "")
	}
	return v.CallStatus(), nil
}

// Stop terminates an active voice call cleanly.
func (v *VoiceService) Stop(ctx context.Context, reason string) error {
	_, _ = v.StopCall(ctx, protocol.VoiceCallStopInput{Reason: reason})
	return nil
}

// StopCall terminates an active voice call (`voice.call.stop`).
func (v *VoiceService) StopCall(ctx context.Context, req protocol.VoiceCallStopInput) (protocol.VoiceCallStatus, *protocol.ApiError) {
	reason := strings.TrimSpace(req.Reason)
	v.mu.Lock()
	port := v.port
	v.stopReason = reason
	v.updatedAt = v.nowMS()
	v.mu.Unlock()

	v.rt.live.WithState(func(s *LiveVoiceState) {
		s.Phase = LiveVoicePhaseStopping
		s.TurnPhase = LiveVoiceTurnIdle
	})
	if port != nil {
		_ = port.StopCall(ctx, reason)
	}
	v.rt.live.WithState(func(s *LiveVoiceState) {
		s.Phase = LiveVoicePhaseIdle
		s.TurnPhase = LiveVoiceTurnIdle
		s.SessionID = ""
		s.Muted = false
		s.MicLevel = 0
		s.MicSilentWarning = false
		s.Problem = nil
	})
	v.mu.Lock()
	v.stopReason = reason
	v.updatedAt = v.nowMS()
	v.mu.Unlock()
	v.emit(ctx, protocol.CallStateIdle, reason)
	return v.CallStatus(), nil
}

// MuteCall toggles microphone mute on the active voice call (`voice.call.mute`).
func (v *VoiceService) MuteCall(ctx context.Context, req protocol.VoiceCallMuteInput) (protocol.VoiceCallStatus, *protocol.ApiError) {
	v.rt.live.WithState(func(s *LiveVoiceState) {
		s.Muted = req.Muted
		if req.Muted {
			s.MicLevel = 0
			s.MicSilentWarning = false
		}
	})
	v.mu.Lock()
	port := v.port
	v.updatedAt = v.nowMS()
	stopReason := v.stopReason
	v.mu.Unlock()
	if ctrl, ok := port.(VoiceCallControls); ok {
		if err := ctrl.MuteCall(req.Muted); err != nil {
			return v.CallStatus(), protocol.NewApiError(protocol.BizCodeVoiceCallFailed, err.Error())
		}
	}
	curState, curReason := callStateFromLive(v.rt.LiveState(""), stopReason)
	v.emit(ctx, curState, curReason)
	return v.CallStatus(), nil
}

// SayCall injects typed user text into the active voice call (`voice.call.say`).
func (v *VoiceService) SayCall(ctx context.Context, req protocol.VoiceCallSayInput) (protocol.VoiceCallStatus, *protocol.ApiError) {
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return v.CallStatus(), nil
	}
	curState, _ := v.State()
	if curState != protocol.CallStateLive && curState != protocol.CallStateConnecting {
		return v.CallStatus(), protocol.NewApiError(protocol.BizCodeVoiceCallFailed, "no active voice call")
	}
	v.mu.Lock()
	port := v.port
	v.mu.Unlock()
	if ctrl, ok := port.(VoiceCallControls); ok {
		if err := ctrl.SayCall(text); err != nil {
			return v.CallStatus(), protocol.NewApiError(protocol.BizCodeVoiceCallFailed, err.Error())
		}
	}
	v.rt.live.WithState(func(s *LiveVoiceState) {
		s.Heard = text
	})
	v.mu.Lock()
	v.updatedAt = v.nowMS()
	v.mu.Unlock()
	v.emit(ctx, curState, "")
	return v.CallStatus(), nil
}

// DelegateTool invokes one of the fast workspace tools through VoiceDelegationRunner.
func (v *VoiceService) DelegateTool(ctx context.Context, toolName string, args json.RawMessage) (string, error) {
	v.mu.Lock()
	runner := v.runner
	v.mu.Unlock()
	if runner == nil {
		return "", fmt.Errorf("voice delegation runner not attached")
	}
	return runner.ExecuteTool(ctx, toolName, args)
}

// LiveSnapshot returns the current MOSS Live voice call state snapshot for owner.
func (v *VoiceService) LiveSnapshot(owner string) LiveVoiceState {
	return v.rt.LiveState(owner)
}

// TranscribeSnapshot returns the current voice ASR transcription state snapshot for owner.
func (v *VoiceService) TranscribeSnapshot(owner string) ASRState {
	return v.rt.ASRStateOf(owner)
}

// VerifyMoss checks MOSS voice credentials and performs a real attach_session -> session.close probe
// when a production MossAccount resolver is wired (`voice.verify`).
func (v *VoiceService) VerifyMoss(ctx context.Context) (protocol.Validation, *protocol.ApiError) {
	var liveReady protocol.Readiness
	if v.readiness != nil {
		liveReady = v.readiness()[protocol.FeatureLive]
	}
	if !liveReady.Ready {
		return protocol.Validation{Problem: "MOSS API key not configured"}, nil
	}
	if v.mossAccount != nil {
		apiKey, wsURL, modelRaw, ok := v.mossAccount()
		if !ok || strings.TrimSpace(apiKey) == "" {
			return protocol.Validation{Problem: "MOSS API key not configured"}, nil
		}
		model, err := ParseLiveModel(modelRaw)
		if err != nil {
			model = DefaultLiveModel
		}
		if _, err := ProbeAPIKey(ctx, wsURL, model, apiKey); err != nil {
			return protocol.Validation{Problem: err.Error()}, nil
		}
		return protocol.Validation{}, nil
	}
	if _, err := BuildConnectURL(LiveURL, DefaultLiveModel.String(), ""); err != nil {
		return protocol.Validation{Problem: err.Error()}, nil
	}
	return protocol.Validation{}, nil
}

func (v *VoiceService) emit(ctx context.Context, _ protocol.CallState, _ string) {
	if v.nextSeq != nil {
		_ = v.nextSeq(ctx)
	}
	if v.syncSlices != nil {
		v.syncSlices(ctx, protocol.SliceMaskInbox)
	}
}
