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

// Deps declares the explicit, immutable dependencies of the Voice workflow service.
type VoiceDeps struct {
	Readiness   func() map[protocol.Feature]protocol.Readiness
	MossAccount func() (apiKey, wsURL, model string, ok bool)
	Clock       kitcore.Clock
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

// Service coordinates live voice call state transitions and fast-tool delegation.
type VoiceService struct {
	mu          sync.Mutex
	readiness   func() map[protocol.Feature]protocol.Readiness
	mossAccount func() (apiKey, wsURL, model string, ok bool)
	clock       kitcore.Clock
	port        VoiceCallPort
	nextSeq     func(ctx context.Context) int64
	syncSlices  func(context.Context, protocol.SliceMask)
	runner      VoiceDelegationRunner

	state     protocol.CallState
	turnPhase string
	sessionID string
	agentID   string
	muted     bool
	micSilent bool
	heard     string
	said      string
	reason    string
	updatedAt int64
}

// New creates a Voice Service in Idle state.
func NewVoiceService(deps VoiceDeps) *VoiceService {
	clk := deps.Clock
	if clk == nil {
		clk = kitcore.SystemClock{}
	}
	return &VoiceService{
		readiness:   deps.Readiness,
		mossAccount: deps.MossAccount,
		clock:       clk,
		port:        deps.Port,
		nextSeq:     deps.NextSeq,
		syncSlices:  deps.SyncSlices,
		state:       protocol.CallStateIdle,
	}
}

func (v *VoiceService) nowMS() int64 { return v.clock.Now().UnixMilli() }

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

// State returns the current CallState and reason.
func (v *VoiceService) State() (protocol.CallState, string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.state, v.reason
}

// CallStatus returns a value snapshot of the live voice call state.
func (v *VoiceService) CallStatus() protocol.VoiceCallStatus {
	v.mu.Lock()
	st := protocol.VoiceCallStatus{
		State:            v.state,
		TurnPhase:        v.turnPhase,
		SessionId:        v.sessionID,
		AgentId:          v.agentID,
		Muted:            v.muted,
		MicSilentWarning: v.micSilent,
		Heard:            v.heard,
		Said:             v.said,
		Reason:           v.reason,
		UpdatedAt:        v.updatedAt,
	}
	port := v.port
	v.mu.Unlock()
	if st.UpdatedAt == 0 {
		st.UpdatedAt = v.nowMS()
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

// SyncFromMediaState updates Service state from the underlying mediavoice full-duplex runtime
// and triggers an InboxSlice projection update.
func (v *VoiceService) SyncFromMediaState(ms LiveVoiceState) {
	v.mu.Lock()
	switch ms.Phase {
	case LiveVoicePhaseConnecting, LiveVoicePhaseReconnecting:
		v.state = protocol.CallStateConnecting
	case LiveVoicePhaseLive:
		v.state = protocol.CallStateLive
		v.reason = ""
	case LiveVoicePhaseStopping:
		v.state = protocol.CallStateEnding
	case LiveVoicePhaseIdle:
		if ms.Problem != nil && strings.TrimSpace(*ms.Problem) != "" {
			v.state = protocol.CallStateError
			v.reason = strings.TrimSpace(*ms.Problem)
		} else {
			v.state = protocol.CallStateIdle
		}
	}
	v.turnPhase = string(ms.TurnPhase)
	if ms.SessionID != "" || ms.Phase == LiveVoicePhaseIdle {
		v.sessionID = ms.SessionID
	}
	v.muted = ms.Muted
	v.micSilent = ms.MicSilentWarning
	if ms.Heard != "" || ms.Phase == LiveVoicePhaseIdle {
		v.heard = ms.Heard
	}
	if ms.Said != "" || ms.Phase == LiveVoicePhaseIdle {
		v.said = ms.Said
	}
	v.updatedAt = v.nowMS()
	curState := v.state
	curReason := v.reason
	v.mu.Unlock()
	v.emit(context.Background(), curState, curReason)
}

// NotifyTaskUpdate triggers an InboxSlice sync when a delegated action task starts, progresses, or ends.
func (v *VoiceService) NotifyTaskUpdate(ctx context.Context) {
	v.mu.Lock()
	v.updatedAt = v.nowMS()
	st := v.state
	rs := v.reason
	v.mu.Unlock()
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

	v.mu.Lock()
	if v.state == protocol.CallStateLive || v.state == protocol.CallStateConnecting {
		v.mu.Unlock()
		return v.CallStatus(), protocol.NewApiError(protocol.BizCodeVoiceCallFailed, "call already active")
	}
	port := v.port
	v.state = protocol.CallStateConnecting
	v.turnPhase = string(LiveVoiceTurnIdle)
	v.agentID = agentID
	v.sessionID = ""
	v.muted = false
	v.micSilent = false
	v.heard = ""
	v.said = ""
	v.reason = ""
	v.updatedAt = v.nowMS()
	v.mu.Unlock()

	if ctrl, ok := port.(VoiceCallControls); ok {
		ctrl.SetCallContext(strings.TrimSpace(req.Context))
	}

	v.emit(ctx, protocol.CallStateConnecting, "")
	if port != nil {
		if err := port.StartCall(ctx, agentID); err != nil {
			v.mu.Lock()
			v.state = protocol.CallStateError
			v.reason = err.Error()
			v.updatedAt = v.nowMS()
			v.mu.Unlock()
			v.emit(ctx, protocol.CallStateError, err.Error())
			return v.CallStatus(), protocol.NewApiError(protocol.BizCodeVoiceCallFailed, err.Error())
		}
		// Synchronous test ports transition straight to Live; async media ports report Connecting first
		// and transition to Live once MOSS session_attached + media.configured complete.
		portState := port.State()
		if portState == protocol.CallStateLive {
			v.mu.Lock()
			v.state = protocol.CallStateLive
			v.turnPhase = string(LiveVoiceTurnListening)
			v.updatedAt = v.nowMS()
			v.mu.Unlock()
			v.emit(ctx, protocol.CallStateLive, "")
		}
	} else {
		v.mu.Lock()
		v.state = protocol.CallStateLive
		v.turnPhase = string(LiveVoiceTurnListening)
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
	v.state = protocol.CallStateEnding
	v.reason = reason
	v.updatedAt = v.nowMS()
	v.mu.Unlock()
	if port != nil {
		_ = port.StopCall(ctx, reason)
	}
	v.mu.Lock()
	v.state = protocol.CallStateIdle
	v.turnPhase = string(LiveVoiceTurnIdle)
	v.sessionID = ""
	v.muted = false
	v.micSilent = false
	v.reason = reason
	v.updatedAt = v.nowMS()
	v.mu.Unlock()
	v.emit(ctx, protocol.CallStateIdle, reason)
	return v.CallStatus(), nil
}

// MuteCall toggles microphone mute on the active voice call (`voice.call.mute`).
func (v *VoiceService) MuteCall(ctx context.Context, req protocol.VoiceCallMuteInput) (protocol.VoiceCallStatus, *protocol.ApiError) {
	v.mu.Lock()
	port := v.port
	v.muted = req.Muted
	v.updatedAt = v.nowMS()
	curState := v.state
	curReason := v.reason
	v.mu.Unlock()
	if ctrl, ok := port.(VoiceCallControls); ok {
		if err := ctrl.MuteCall(req.Muted); err != nil {
			return v.CallStatus(), protocol.NewApiError(protocol.BizCodeVoiceCallFailed, err.Error())
		}
	}
	v.emit(ctx, curState, curReason)
	return v.CallStatus(), nil
}

// SayCall injects typed user text into the active voice call (`voice.call.say`).
func (v *VoiceService) SayCall(ctx context.Context, req protocol.VoiceCallSayInput) (protocol.VoiceCallStatus, *protocol.ApiError) {
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return v.CallStatus(), nil
	}
	v.mu.Lock()
	port := v.port
	curState := v.state
	v.mu.Unlock()
	if curState != protocol.CallStateLive && curState != protocol.CallStateConnecting {
		return v.CallStatus(), protocol.NewApiError(protocol.BizCodeVoiceCallFailed, "no active voice call")
	}
	if ctrl, ok := port.(VoiceCallControls); ok {
		if err := ctrl.SayCall(text); err != nil {
			return v.CallStatus(), protocol.NewApiError(protocol.BizCodeVoiceCallFailed, err.Error())
		}
	}
	v.mu.Lock()
	v.heard = text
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
	return LiveState(owner)
}

// TranscribeSnapshot returns the current voice ASR transcription state snapshot for owner.
func (v *VoiceService) TranscribeSnapshot(owner string) ASRState {
	return ASRStateOf(owner)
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
