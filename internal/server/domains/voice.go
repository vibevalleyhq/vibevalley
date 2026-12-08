package domains

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"vibevalley.dev/vibevalley/internal/media/moss"
	"vibevalley.dev/vibevalley/internal/media/voice"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// VoiceFastTool describes one of the 7 low-latency fast tools available during a live voice call.
type VoiceFastTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// VoiceFastTools lists the 7 canonical fast tools exposed to live voice workflows.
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

// VoiceDelegationRunner executes delegated voice tool calls asynchronously against server domains.
type VoiceDelegationRunner interface {
	ExecuteTool(ctx context.Context, toolName string, args json.RawMessage) (string, error)
}

// VoiceWorkflow coordinates live voice call state transitions and fast-tool delegation.
type VoiceWorkflow struct {
	mu       sync.Mutex
	store    *Store
	setting  *SettingService
	port     LiveVoicePort
	runner   VoiceDelegationRunner
	state    protocol.CallState
	reason   string
	agentID  string
	onChange func(context.Context, protocol.CallState, string)
}

// OpenVoice creates a VoiceWorkflow in Idle state.
func OpenVoice(store *Store, setting *SettingService, port LiveVoicePort) *VoiceWorkflow {
	return &VoiceWorkflow{
		store:   store,
		setting: setting,
		port:    port,
		state:   protocol.CallStateIdle,
	}
}

// SetRunner attaches the VoiceDelegationRunner for the 7 fast tools.
func (v *VoiceWorkflow) SetRunner(r VoiceDelegationRunner) {
	v.mu.Lock()
	v.runner = r
	v.mu.Unlock()
}

// SetOnChange registers a callback invoked whenever CallState changes.
func (v *VoiceWorkflow) SetOnChange(fn func(context.Context, protocol.CallState, string)) {
	v.mu.Lock()
	v.onChange = fn
	v.mu.Unlock()
}

// State returns the current CallState and reason.
func (v *VoiceWorkflow) State() (protocol.CallState, string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.state, v.reason
}

// FastTools returns the 7 canonical VoiceFastTools.
func (v *VoiceWorkflow) FastTools() []VoiceFastTool {
	cp := make([]VoiceFastTool, len(VoiceFastTools))
	copy(cp, VoiceFastTools)
	return cp
}

// Start transitions the call into Connecting -> Live via LiveVoicePort (if configured).
func (v *VoiceWorkflow) Start(ctx context.Context, agentID string) *protocol.ApiError {
	v.mu.Lock()
	if v.state == protocol.CallStateLive || v.state == protocol.CallStateConnecting {
		v.mu.Unlock()
		return protocol.NewApiError(protocol.BizCodeVoiceCallFailed, "call already active")
	}
	port := v.port
	v.state = protocol.CallStateConnecting
	v.agentID = agentID
	v.reason = ""
	v.mu.Unlock()

	v.emit(ctx, protocol.CallStateConnecting, "")
	if port != nil {
		if err := port.StartCall(ctx, agentID); err != nil {
			v.mu.Lock()
			v.state = protocol.CallStateError
			v.reason = err.Error()
			v.mu.Unlock()
			v.emit(ctx, protocol.CallStateError, err.Error())
			return protocol.NewApiError(protocol.BizCodeVoiceCallFailed, err.Error())
		}
	}
	v.mu.Lock()
	v.state = protocol.CallStateLive
	v.mu.Unlock()
	v.emit(ctx, protocol.CallStateLive, "")
	return nil
}

// Stop terminates an active voice call cleanly.
func (v *VoiceWorkflow) Stop(ctx context.Context, reason string) error {
	v.mu.Lock()
	port := v.port
	v.state = protocol.CallStateEnding
	v.reason = reason
	v.mu.Unlock()
	if port != nil {
		_ = port.StopCall(ctx, reason)
	}
	v.mu.Lock()
	v.state = protocol.CallStateIdle
	v.mu.Unlock()
	v.emit(ctx, protocol.CallStateIdle, reason)
	return nil
}

// DelegateTool invokes one of the 7 fast tools through VoiceDelegationRunner.
func (v *VoiceWorkflow) DelegateTool(ctx context.Context, toolName string, args json.RawMessage) (string, error) {
	v.mu.Lock()
	runner := v.runner
	v.mu.Unlock()
	if runner == nil {
		return "", fmt.Errorf("voice delegation runner not attached")
	}
	return runner.ExecuteTool(ctx, toolName, args)
}

// LiveSnapshot returns the current MOSS Live voice call state snapshot for owner.
func (v *VoiceWorkflow) LiveSnapshot(owner string) voice.LiveVoiceState {
	return voice.LiveState(owner)
}

// TranscribeSnapshot returns the current voice ASR transcription state snapshot for owner.
func (v *VoiceWorkflow) TranscribeSnapshot(owner string) voice.ASRState {
	return voice.ASRStateOf(owner)
}

// VerifyMoss checks MOSS voice credentials and readiness (voice.moss.verify).
func (v *VoiceWorkflow) VerifyMoss(_ context.Context) (protocol.Validation, *protocol.ApiError) {
	st := v.setting.Get()
	liveReady := st.Readiness[protocol.FeatureLive]
	if !liveReady.Ready {
		return protocol.Validation{
			Problem: "MOSS API key not configured",
		}, nil
	}
	if _, err := moss.BuildConnectURL("wss://studio.mosi.cn/v1/live", "", "verify"); err != nil {
		return protocol.Validation{
			Problem: err.Error(),
		}, nil
	}
	return protocol.Validation{}, nil
}

func (v *VoiceWorkflow) emit(ctx context.Context, state protocol.CallState, reason string) {
	_ = v.store.NextSeq(ctx)
	v.mu.Lock()
	cb := v.onChange
	v.mu.Unlock()
	if cb != nil {
		cb(ctx, state, reason)
	}
}
