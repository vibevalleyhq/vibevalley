package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/agent/machine/pool"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

// MachineExec runs a timeout-bounded bash command on the local host or a connected remote
// machine. When req.SessionId is set, the command and output are also persisted as
// session events so ChatUI renders and retains them in the conversation timeline.
func (a *Service) MachineExec(ctx context.Context, req protocol.MachineExecInput) (protocol.MachineExecResult, *protocol.ApiError) {
	cmdText := strings.TrimSpace(req.Command)
	if cmdText == "" {
		return protocol.MachineExecResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "command is required")
	}
	machineID := strings.TrimSpace(req.MachineId)
	if machineID == "" {
		machineID = protocol.LocalMachineId
	}

	a.mu.Lock()
	live := a.liveRuntime
	a.mu.Unlock()

	var (
		res    protocol.MachineExecResult
		apiErr *protocol.ApiError
	)
	if live != nil {
		res, apiErr = live.ExecMachine(ctx, machineID, req)
	} else if machineID == protocol.LocalMachineId {
		var cwd string
		if req.Cwd != nil {
			cwd = strings.TrimSpace(*req.Cwd)
		}
		var timeout time.Duration
		if req.TimeoutMs != nil && *req.TimeoutMs > 0 {
			timeout = time.Duration(*req.TimeoutMs) * time.Millisecond
		}
		localRes, err := pool.RunLocalBash(ctx, pool.ExecRequest{
			Command: cmdText,
			Cwd:     cwd,
			Timeout: timeout,
		})
		if err != nil {
			apiErr = protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		} else {
			res = protocol.MachineExecResult{
				MachineId:  machineID,
				Command:    cmdText,
				Cwd:        localRes.Cwd,
				Stdout:     localRes.Stdout,
				Stderr:     localRes.Stderr,
				ExitCode:   localRes.ExitCode,
				DurationMs: localRes.DurationMs,
				TimedOut:   localRes.TimedOut,
				Truncated:  localRes.Truncated,
			}
		}
	} else {
		apiErr = protocol.NewApiError(protocol.BizCodeNotFound, fmt.Sprintf("machine %q is not connected", machineID))
	}
	if apiErr != nil {
		return protocol.MachineExecResult{}, apiErr
	}

	if req.SessionId != nil && strings.TrimSpace(*req.SessionId) != "" {
		a.recordMachineExecSessionEvents(ctx, strings.TrimSpace(*req.SessionId), res)
	}
	return res, nil
}

type machineExecToolInput struct {
	Command   string `json:"command"`
	MachineID string `json:"machineId,omitempty"`
	Cwd       string `json:"cwd,omitempty"`
}

func (a *Service) recordMachineExecSessionEvents(ctx context.Context, sessionID string, res protocol.MachineExecResult) {
	if a.sessionRepo == nil {
		return
	}
	runID := core.PrefixedID("run")
	now := a.nowMS()
	okVal := res.ExitCode == 0 && !res.TimedOut
	combined := FormatMachineExecOutput(res)
	inputRaw, _ := json.Marshal(machineExecToolInput{
		Command:   res.Command,
		MachineID: res.MachineId,
		Cwd:       res.Cwd,
	})
	inputStr := string(inputRaw)
	toolName := "bash"
	action := protocol.ToolActionRunCommand
	outcome := protocol.OutcomeCompleted
	if !okVal {
		outcome = protocol.OutcomeFailed
	}

	_, err := a.sessionRepo.AppendTurn(ctx, sessionID, "", func(s *protocol.Session, nextSeq int64) ([]protocol.SessionEvent, error) {
		userEv := protocol.NewSessionEvent(nextSeq, 1, now, protocol.SessionEventTypeUserMessage, "! "+res.Command)
		userEv.Run = &runID

		callSeq := nextSeq + 1
		callEv := protocol.NewSessionEvent(callSeq, 1, now+1, protocol.SessionEventTypeToolCall, toolName)
		callEv.Run = &runID
		callEv.Action = &action
		callEv.Tool = &toolName
		callEv.Input = &inputStr
		callEv.ToolMeta = sessionmodel.ExtractToolMeta(toolName, string(action), "", inputStr, "", nil)

		resEv := protocol.NewSessionEvent(nextSeq+2, 1, now+2, protocol.SessionEventTypeToolResult, toolName)
		resEv.Run = &runID
		resEv.Call = &callSeq
		resEv.Tool = &toolName
		resEv.Ok = &okVal
		resEv.Output = &combined

		endEv := protocol.NewSessionEvent(nextSeq+3, 1, now+3, protocol.SessionEventTypeRunEnd, string(outcome))
		endEv.Run = &runID
		endEv.Outcome = &outcome

		s.Phase = protocol.NewPhaseResting()
		s.LastRun = &protocol.LastRun{Outcome: outcome, Summary: combined, At: now + 3}
		return []protocol.SessionEvent{userEv, callEv, resEv, endEv}, nil
	})
	if err == nil {
		a.notifySessionEvent(sessionID)
		a.notifySlices(ctx, protocol.SliceMaskSessions)
	}
}

// FormatMachineExecOutput formats a MachineExecResult into readable terminal output.
func FormatMachineExecOutput(res protocol.MachineExecResult) string {
	var b strings.Builder
	if out := strings.TrimRight(res.Stdout, "\n"); out != "" {
		b.WriteString(out)
	}
	if errOut := strings.TrimRight(res.Stderr, "\n"); errOut != "" {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(errOut)
	}
	if res.TimedOut {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("[timed out]")
	}
	if res.Truncated {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("[output truncated]")
	}
	if b.Len() == 0 {
		fmt.Fprintf(&b, "(exit %d, %dms)", res.ExitCode, res.DurationMs)
	}
	return b.String()
}
