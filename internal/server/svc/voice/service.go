// Package voice implements the isolated live voice workflow service.
// It has zero SQL table dependencies and communicates solely via explicit ports and callbacks.
package voice

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/media/moss"
	mediavoice "vibevalley.dev/vibevalley/internal/media/voice"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// Deps declares the explicit, immutable dependencies of the Voice workflow service.
type Deps struct {
	Readiness   func() map[protocol.Feature]protocol.Readiness
	MossAccount func() (apiKey, wsURL, model string, ok bool)
	Clock       kitcore.Clock
	Port        LiveVoicePort
	NextSeq     func(ctx context.Context) int64
	SyncSlices  feed.SyncFunc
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

// LiveVoicePort abstracts the active live voice transport (MOSS Live or fake test port).
type LiveVoicePort interface {
	StartCall(ctx context.Context, agentID string) error
	StopCall(ctx context.Context, reason string) error
	State() protocol.CallState
}

// LiveVoiceControls may be implemented by a LiveVoicePort to support mute, typed speech,
// scene context priming, and delegated action status projection.
type LiveVoiceControls interface {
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
type Service struct {
	mu          sync.Mutex
	readiness   func() map[protocol.Feature]protocol.Readiness
	mossAccount func() (apiKey, wsURL, model string, ok bool)
	clock       kitcore.Clock
	port        LiveVoicePort
	nextSeq     func(ctx context.Context) int64
	syncSlices  feed.SyncFunc
	runner      VoiceDelegationRunner

	state      protocol.CallState
	turnPhase  string
	sessionID  string
	agentID    string
	muted      bool
	micSilent  bool
	heard      string
	said       string
	reason     string
	updatedAt  int64
}

// New creates a Voice Service in Idle state.
func New(deps Deps) *Service {
	clk := deps.Clock
	if clk == nil {
		clk = kitcore.SystemClock{}
	}
	return &Service{
		readiness:   deps.Readiness,
		mossAccount: deps.MossAccount,
		clock:       clk,
		port:        deps.Port,
		nextSeq:     deps.NextSeq,
		syncSlices:  deps.SyncSlices,
		state:       protocol.CallStateIdle,
	}
}

func (v *Service) nowMS() int64 { return v.clock.Now().UnixMilli() }

// SetPort attaches or replaces the active LiveVoicePort after service construction.
func (v *Service) SetPort(port LiveVoicePort) {
	v.mu.Lock()
	v.port = port
	v.mu.Unlock()
}

// SetRunner attaches the VoiceDelegationRunner for fast workspace tools.
func (v *Service) SetRunner(r VoiceDelegationRunner) {
	v.mu.Lock()
	v.runner = r
	v.mu.Unlock()
}

// State returns the current CallState and reason.
func (v *Service) State() (protocol.CallState, string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.state, v.reason
}

// CallStatus returns a value snapshot of the live voice call state.
func (v *Service) CallStatus() protocol.VoiceCallStatus {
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
	if ctrl, ok := port.(LiveVoiceControls); ok {
		st.ActiveTask = ctrl.ActiveTask()
	}
	return st
}

// InboxVoiceCall returns non-nil VoiceCallStatus when a call is active, connecting, ending, or in error.
func (v *Service) InboxVoiceCall() *protocol.VoiceCallStatus {
	st := v.CallStatus()
	if st.State == protocol.CallStateIdle && st.Reason == "" && st.ActiveTask == "" {
		return nil
	}
	return &st
}

// SyncFromMediaState updates Service state from the underlying mediavoice full-duplex runtime
// and triggers an InboxSlice projection update.
func (v *Service) SyncFromMediaState(ms mediavoice.LiveVoiceState) {
	v.mu.Lock()
	switch ms.Phase {
	case mediavoice.LiveVoicePhaseConnecting, mediavoice.LiveVoicePhaseReconnecting:
		v.state = protocol.CallStateConnecting
	case mediavoice.LiveVoicePhaseLive:
		v.state = protocol.CallStateLive
		v.reason = ""
	case mediavoice.LiveVoicePhaseStopping:
		v.state = protocol.CallStateEnding
	case mediavoice.LiveVoicePhaseIdle:
		if ms.Problem != nil && strings.TrimSpace(*ms.Problem) != "" {
			v.state = protocol.CallStateError
			v.reason = strings.TrimSpace(*ms.Problem)
		} else {
			v.state = protocol.CallStateIdle
		}
	}
	v.turnPhase = string(ms.TurnPhase)
	if ms.SessionID != "" || ms.Phase == mediavoice.LiveVoicePhaseIdle {
		v.sessionID = ms.SessionID
	}
	v.muted = ms.Muted
	v.micSilent = ms.MicSilentWarning
	if ms.Heard != "" || ms.Phase == mediavoice.LiveVoicePhaseIdle {
		v.heard = ms.Heard
	}
	if ms.Said != "" || ms.Phase == mediavoice.LiveVoicePhaseIdle {
		v.said = ms.Said
	}
	v.updatedAt = v.nowMS()
	curState := v.state
	curReason := v.reason
	v.mu.Unlock()
	v.emit(context.Background(), curState, curReason)
}

// NotifyTaskUpdate triggers an InboxSlice sync when a delegated action task starts, progresses, or ends.
func (v *Service) NotifyTaskUpdate(ctx context.Context) {
	v.mu.Lock()
	v.updatedAt = v.nowMS()
	st := v.state
	rs := v.reason
	v.mu.Unlock()
	v.emit(ctx, st, rs)
}

// FastTools returns the canonical VoiceFastTools.
func (v *Service) FastTools() []VoiceFastTool {
	cp := make([]VoiceFastTool, len(VoiceFastTools))
	copy(cp, VoiceFastTools)
	return cp
}

// Start transitions the call into Connecting -> Live via LiveVoicePort (if configured).
func (v *Service) Start(ctx context.Context, agentID string) *protocol.ApiError {
	_, apiErr := v.StartCall(ctx, protocol.VoiceCallStartInput{AgentId: agentID})
	return apiErr
}

// StartCall starts a full-duplex MOSS Live voice call (`voice.call.start`).
func (v *Service) StartCall(ctx context.Context, req protocol.VoiceCallStartInput) (protocol.VoiceCallStatus, *protocol.ApiError) {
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
	v.turnPhase = string(mediavoice.LiveVoiceTurnIdle)
	v.agentID = agentID
	v.sessionID = ""
	v.muted = false
	v.micSilent = false
	v.heard = ""
	v.said = ""
	v.reason = ""
	v.updatedAt = v.nowMS()
	v.mu.Unlock()

	if ctrl, ok := port.(LiveVoiceControls); ok {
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
			v.turnPhase = string(mediavoice.LiveVoiceTurnListening)
			v.updatedAt = v.nowMS()
			v.mu.Unlock()
			v.emit(ctx, protocol.CallStateLive, "")
		}
	} else {
		v.mu.Lock()
		v.state = protocol.CallStateLive
		v.turnPhase = string(mediavoice.LiveVoiceTurnListening)
		v.updatedAt = v.nowMS()
		v.mu.Unlock()
		v.emit(ctx, protocol.CallStateLive, "")
	}
	return v.CallStatus(), nil
}

// Stop terminates an active voice call cleanly.
func (v *Service) Stop(ctx context.Context, reason string) error {
	_, _ = v.StopCall(ctx, protocol.VoiceCallStopInput{Reason: reason})
	return nil
}

// StopCall terminates an active voice call (`voice.call.stop`).
func (v *Service) StopCall(ctx context.Context, req protocol.VoiceCallStopInput) (protocol.VoiceCallStatus, *protocol.ApiError) {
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
	v.turnPhase = string(mediavoice.LiveVoiceTurnIdle)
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
func (v *Service) MuteCall(ctx context.Context, req protocol.VoiceCallMuteInput) (protocol.VoiceCallStatus, *protocol.ApiError) {
	v.mu.Lock()
	port := v.port
	v.muted = req.Muted
	v.updatedAt = v.nowMS()
	curState := v.state
	curReason := v.reason
	v.mu.Unlock()
	if ctrl, ok := port.(LiveVoiceControls); ok {
		if err := ctrl.MuteCall(req.Muted); err != nil {
			return v.CallStatus(), protocol.NewApiError(protocol.BizCodeVoiceCallFailed, err.Error())
		}
	}
	v.emit(ctx, curState, curReason)
	return v.CallStatus(), nil
}

// SayCall injects typed user text into the active voice call (`voice.call.say`).
func (v *Service) SayCall(ctx context.Context, req protocol.VoiceCallSayInput) (protocol.VoiceCallStatus, *protocol.ApiError) {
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
	if ctrl, ok := port.(LiveVoiceControls); ok {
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
func (v *Service) DelegateTool(ctx context.Context, toolName string, args json.RawMessage) (string, error) {
	v.mu.Lock()
	runner := v.runner
	v.mu.Unlock()
	if runner == nil {
		return "", fmt.Errorf("voice delegation runner not attached")
	}
	return runner.ExecuteTool(ctx, toolName, args)
}

// LiveSnapshot returns the current MOSS Live voice call state snapshot for owner.
func (v *Service) LiveSnapshot(owner string) mediavoice.LiveVoiceState {
	return mediavoice.LiveState(owner)
}

// TranscribeSnapshot returns the current voice ASR transcription state snapshot for owner.
func (v *Service) TranscribeSnapshot(owner string) mediavoice.ASRState {
	return mediavoice.ASRStateOf(owner)
}

// VerifyMoss checks MOSS voice credentials and performs a real attach_session -> session.close probe
// when a production MossAccount resolver is wired (`voice.moss.verify`).
func (v *Service) VerifyMoss(ctx context.Context) (protocol.Validation, *protocol.ApiError) {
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
		model, err := moss.ParseLiveModel(modelRaw)
		if err != nil {
			model = moss.DefaultLiveModel
		}
		if _, err := moss.ProbeAPIKey(ctx, wsURL, model, apiKey); err != nil {
			return protocol.Validation{Problem: err.Error()}, nil
		}
		return protocol.Validation{}, nil
	}
	if _, err := moss.BuildConnectURL(moss.LiveURL, moss.DefaultLiveModel.String(), ""); err != nil {
		return protocol.Validation{Problem: err.Error()}, nil
	}
	return protocol.Validation{}, nil
}

func (v *Service) emit(ctx context.Context, _ protocol.CallState, _ string) {
	if v.nextSeq != nil {
		_ = v.nextSeq(ctx)
	}
	v.syncSlices.Sync(ctx, protocol.SliceMaskInbox)
}
