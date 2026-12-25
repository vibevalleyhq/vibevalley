package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/agent/pool"
	"vibevalley.dev/vibevalley/internal/protocol"
	oarmcp "vibevalley.dev/vibevalley/pkg/oar/mcp"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

var _ RuntimePort = (*ScriptedRuntimePort)(nil)

// ScriptedRuntimePort implements RuntimePort for deterministic offline FakeMode and tests.
// When an optional backing *Bridge is supplied, non-turn infrastructure (Crew delegation,
// MachineService registry & bash execution, child transcripts) delegates to the bridge,
// while session turns, runtime probes, and lifecycle calls stay deterministic and offline.
type ScriptedRuntimePort struct {
	replyFn func(prompt string) string
	version string
	bridge  *Bridge
}

// NewFakeRuntimePort constructs a deterministic offline RuntimePort backed by replyFn.
// bridge is optional; when non-nil, machine registry/exec and Crew delegation delegate to it.
func NewFakeRuntimePort(replyFn func(prompt string) string, version string, bridge *Bridge) *ScriptedRuntimePort {
	return &ScriptedRuntimePort{
		replyFn: replyFn,
		version: version,
		bridge:  bridge,
	}
}

func (f *ScriptedRuntimePort) IsFake() bool { return true }

func (f *ScriptedRuntimePort) NormalizeRuntimeID(id string) string {
	return NormalizeRuntimeAlias(id)
}

func (f *ScriptedRuntimePort) CachedRuntimeInfo(id string, settings protocol.RuntimeSettings) (protocol.RuntimeInfo, bool) {
	norm := NormalizeRuntimeAlias(id)
	ver := f.version
	localID := protocol.LocalMachineId
	return protocol.RuntimeInfo{
		Id:        norm,
		MachineId: &localID,
		Preset:    PresetOf(norm, "zh"),
		Support:   SupportOf(norm, "zh"),
		Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
			Via:     protocol.ViaBundled,
			Command: norm,
			Version: &ver,
		}),
		Settings: settings,
	}, true
}

func (f *ScriptedRuntimePort) SetCachedProbe(string, protocol.RuntimeInfo) {}
func (f *ScriptedRuntimePort) InvalidateRuntimeProbe(string)               {}
func (f *ScriptedRuntimePort) BumpCredentialGen() uint64                   { return 0 }

func (f *ScriptedRuntimePort) ProbeRuntime(_ context.Context, id string, settings protocol.RuntimeSettings, _ bool) (protocol.RuntimeInfo, bool) {
	return f.CachedRuntimeInfo(id, settings)
}

func (f *ScriptedRuntimePort) ProbeAllRuntimes(_ context.Context, _ map[string]protocol.RuntimeSettings) map[string]protocol.RuntimeInfo {
	return nil
}

func (f *ScriptedRuntimePort) OpenSession(_ context.Context, _ LiveSessionOpen) error { return nil }
func (f *ScriptedRuntimePort) HasActiveTurn(_ string) bool                            { return false }

func (f *ScriptedRuntimePort) SendTurn(ctx context.Context, req LiveTurnRequest, sink LiveTurnSink) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var reply string
	if f.replyFn != nil {
		reply = f.replyFn(req.Prompt)
	}
	if reply != "" && sink.OnTextDelta != nil {
		sink.OnTextDelta(reply)
	}
	if sink.OnTurnFinished != nil {
		sink.OnTurnFinished(protocol.OutcomeCompleted, "")
	}
	return nil
}

func (f *ScriptedRuntimePort) SteerSession(_ context.Context, _, _ string) (bool, error) {
	return false, nil
}

func (f *ScriptedRuntimePort) StopSession(_ context.Context, _ string) error  { return nil }
func (f *ScriptedRuntimePort) CloseSession(_ context.Context, _ string) error { return nil }

func (f *ScriptedRuntimePort) RespondPermission(_ context.Context, _, _ string, _ protocol.SessionPermissionDecision, _ *string) error {
	return nil
}

func (f *ScriptedRuntimePort) RespondInteraction(_ context.Context, _, _ string, _ bool, _ map[string]protocol.SessionQuestionItemAnswer) error {
	return nil
}

func (f *ScriptedRuntimePort) EvictIdleSession(_ string) {}

func (f *ScriptedRuntimePort) SetConfig(_ context.Context, _ string, _, _ *string, _ *protocol.SessionPermissionMode, _ *bool) error {
	return nil
}

func (f *ScriptedRuntimePort) CompactSession(_ context.Context, _ string) (string, error) {
	return "", nil
}

func (f *ScriptedRuntimePort) ReadChildTranscript(sessionID, conversationID string, limit int) []protocol.SessionChildStep {
	if f.bridge != nil {
		return f.bridge.ReadChildTranscript(sessionID, conversationID, limit)
	}
	return nil
}

func (f *ScriptedRuntimePort) InstallRuntime(_ context.Context, _ string, _ protocol.RuntimeSettings) protocol.RuntimeInstallResult {
	return protocol.RuntimeInstallResult{
		Kind:   "unsupported",
		Reason: "live_runtime_unavailable",
		Detail: "live runtime installer is unavailable in this server mode",
	}
}

func (f *ScriptedRuntimePort) UpgradeRuntime(_ context.Context, _ string, _ protocol.RuntimeSettings) protocol.RuntimeUpgradeResult {
	return protocol.RuntimeUpgradeResult{
		Kind:   "unsupported",
		Reason: "live_runtime_unavailable",
		Detail: "live runtime upgrader is unavailable in this server mode",
	}
}

func (f *ScriptedRuntimePort) AuthLoginRuntime(_ context.Context, _ protocol.RuntimeAuthLoginInput, _ protocol.RuntimeSettings, _ func(string, bool)) protocol.RuntimeAuthLoginResult {
	return protocol.RuntimeAuthLoginResult{
		Kind:   "unsupported",
		Reason: "live_runtime_unavailable",
		Detail: "live runtime authentication is unavailable in this server mode",
	}
}

func (f *ScriptedRuntimePort) AuthLogoutRuntime(_ context.Context, _ string, _ protocol.RuntimeSettings) protocol.RuntimeAuthLogoutResult {
	return protocol.RuntimeAuthLogoutResult{
		Kind:   "unsupported",
		Reason: "live_runtime_unavailable",
		Detail: "live runtime authentication is unavailable in this server mode",
	}
}

func (f *ScriptedRuntimePort) SetCrewHooks(onCrewChange func(string), onIdleReport func(string, []sessionmodel.SubagentReport)) {
	if f.bridge != nil {
		f.bridge.SetCrewHooks(onCrewChange, onIdleReport)
	}
}

func (f *ScriptedRuntimePort) CrewMcpToolDefs() []oarmcp.ToolDef {
	if f.bridge != nil {
		return f.bridge.CrewMcpToolDefs()
	}
	return nil
}

func (f *ScriptedRuntimePort) CallCrewMcpTool(ctx context.Context, sessionID, fallbackCwd, toolName string, args json.RawMessage) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
	if f.bridge != nil {
		return f.bridge.CallCrewMcpTool(ctx, sessionID, fallbackCwd, toolName, args)
	}
	return oarmcp.ErrorToolResult("live runtime bridge unavailable"), nil
}

func (f *ScriptedRuntimePort) CrewSnapshot(sessionID string) *protocol.SessionCrewSnapshot {
	if f.bridge != nil {
		return f.bridge.CrewSnapshot(sessionID)
	}
	return nil
}

func (f *ScriptedRuntimePort) CrewSend(ctx context.Context, sessionID, memberID, message string, mode *sessionmodel.CrewDeliveryMode) (protocol.SessionCrewSendResult, error) {
	if f.bridge != nil {
		return f.bridge.CrewSend(ctx, sessionID, memberID, message, mode)
	}
	return protocol.SessionCrewSendResult{}, fmt.Errorf("live runtime bridge unavailable")
}

func (f *ScriptedRuntimePort) CrewStop(ctx context.Context, sessionID, memberID string, closeMember bool) (protocol.SessionCrewStopResult, error) {
	if f.bridge != nil {
		return f.bridge.CrewStop(ctx, sessionID, memberID, closeMember)
	}
	return protocol.SessionCrewStopResult{}, fmt.Errorf("live runtime bridge unavailable")
}

func (f *ScriptedRuntimePort) ProtocolMachines() []protocol.Machine {
	if f.bridge != nil {
		return f.bridge.ProtocolMachines()
	}
	p := pool.CurrentPlatform()
	st := protocol.MachineStatusOnline
	return []protocol.Machine{{
		Id:       protocol.LocalMachineId,
		Name:     "Local",
		Here:     true,
		Online:   true,
		Platform: &p,
		Status:   &st,
		Runtimes: append([]string(nil), LoadRuntimePresets("zh").RuntimeIDs...),
	}}
}

func (f *ScriptedRuntimePort) ExecMachine(ctx context.Context, machineID string, req protocol.MachineExecInput) (protocol.MachineExecResult, *protocol.ApiError) {
	if f.bridge != nil {
		return f.bridge.ExecMachine(ctx, machineID, req)
	}
	id := strings.TrimSpace(machineID)
	if id == "" {
		id = protocol.LocalMachineId
	}
	if id != protocol.LocalMachineId {
		return protocol.MachineExecResult{}, protocol.NewApiError(protocol.BizCodeNotFound, fmt.Sprintf("machine %q is not connected", id))
	}
	var cwd string
	if req.Cwd != nil {
		cwd = strings.TrimSpace(*req.Cwd)
	}
	var timeout time.Duration
	if req.TimeoutMs != nil && *req.TimeoutMs > 0 {
		timeout = time.Duration(*req.TimeoutMs) * time.Millisecond
	}
	res, err := pool.RunLocalBash(ctx, pool.ExecRequest{
		Command: strings.TrimSpace(req.Command),
		Cwd:     cwd,
		Timeout: timeout,
	})
	if err != nil {
		return protocol.MachineExecResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return protocol.MachineExecResult{
		MachineId:  id,
		Command:    strings.TrimSpace(req.Command),
		Cwd:        res.Cwd,
		Stdout:     res.Stdout,
		Stderr:     res.Stderr,
		ExitCode:   res.ExitCode,
		DurationMs: res.DurationMs,
		TimedOut:   res.TimedOut,
		Truncated:  res.Truncated,
	}, nil
}
