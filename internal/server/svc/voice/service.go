// Package voice implements the isolated live voice workflow service.
// It has zero SQL table dependencies and communicates solely via explicit ports and callbacks.
package voice

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"vibevalley.dev/vibevalley/internal/media/moss"
	mediavoice "vibevalley.dev/vibevalley/internal/media/voice"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// Deps declares the explicit, immutable dependencies of the Voice workflow service.
type Deps struct {
	Readiness  func() map[protocol.Feature]protocol.Readiness
	Port       LiveVoicePort
	NextSeq    func(ctx context.Context) int64
	SyncSlices func(ctx context.Context, mask protocol.SliceMask)
}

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

// Service coordinates live voice call state transitions and fast-tool delegation.
type Service struct {
	mu         sync.Mutex
	readiness  func() map[protocol.Feature]protocol.Readiness
	port       LiveVoicePort
	nextSeq    func(ctx context.Context) int64
	syncSlices func(ctx context.Context, mask protocol.SliceMask)
	runner     VoiceDelegationRunner
	state      protocol.CallState
	reason     string
	agentID    string
}

// New creates a Voice Service in Idle state.
func New(deps Deps) *Service {
	return &Service{
		readiness:  deps.Readiness,
		port:       deps.Port,
		nextSeq:    deps.NextSeq,
		syncSlices: deps.SyncSlices,
		state:      protocol.CallStateIdle,
	}
}

// SetRunner attaches the VoiceDelegationRunner for the 7 fast tools.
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

// FastTools returns the 7 canonical VoiceFastTools.
func (v *Service) FastTools() []VoiceFastTool {
	cp := make([]VoiceFastTool, len(VoiceFastTools))
	copy(cp, VoiceFastTools)
	return cp
}

// Start transitions the call into Connecting -> Live via LiveVoicePort (if configured).
func (v *Service) Start(ctx context.Context, agentID string) *protocol.ApiError {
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
func (v *Service) Stop(ctx context.Context, reason string) error {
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

// VerifyMoss checks MOSS voice credentials and readiness (voice.moss.verify).
func (v *Service) VerifyMoss(_ context.Context) (protocol.Validation, *protocol.ApiError) {
	var liveReady protocol.Readiness
	if v.readiness != nil {
		liveReady = v.readiness()[protocol.FeatureLive]
	}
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

func (v *Service) emit(ctx context.Context, _ protocol.CallState, _ string) {
	if v.nextSeq != nil {
		_ = v.nextSeq(ctx)
	}
	if v.syncSlices != nil {
		v.syncSlices(ctx, protocol.SliceMaskInbox)
	}
}
