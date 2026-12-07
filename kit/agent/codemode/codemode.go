// Package codemode runs deterministic JavaScript turns driven by durable child tasks and timers.
package codemode

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"vibevalley.dev/vibevalley/kit/agent/durable"
)

const (
	Kind      = "pi.codemode"
	Exec      = "codemode_exec"
	toolKind  = "pi.codemode.tool"
	Run       = "codemode_tool_run"
	wakePhase = "codemode_sleep_wake"
)

// ToolFunc executes a tool invocation from codemode and returns its JSON result.
type ToolFunc func(ctx context.Context, tc *durable.TaskContext, name string, args json.RawMessage) (json.RawMessage, error)

// ToolTransitionFunc executes a tool invocation from codemode and may return any durable Transition
// (including parking on a permission or budget signal).
type ToolTransitionFunc func(ctx context.Context, tc *durable.TaskContext, name string, args json.RawMessage) (durable.Transition, error)

// Register registers codemode phases on scheduler using a simple JSON-returning tool handler.
func Register(scheduler *durable.Scheduler, tool ToolFunc) {
	RegisterWith(scheduler, func(ctx context.Context, tc *durable.TaskContext, name string, args json.RawMessage) (durable.Transition, error) {
		res, err := tool(ctx, tc, name, args)
		if err != nil {
			return durable.Transition{}, err
		}
		return durable.Complete(res), nil
	})
}

// RegisterWith registers codemode phases on scheduler, allowing the tool handler to park
// on the same permission or budget signals as generation tasks.
func RegisterWith(scheduler *durable.Scheduler, tool ToolTransitionFunc) {
	scheduler.Register(Kind, Exec, execPhase)
	scheduler.Register(Kind, wakePhase, func(ctx context.Context, tc *durable.TaskContext) (durable.Transition, error) {
		var sleep sleepCheckpoint
		if err := json.Unmarshal(tc.Task.Checkpoint, &sleep); err != nil {
			return durable.Transition{}, durable.WrapError(durable.ErrJSON, "decode codemode sleep checkpoint", err)
		}
		if _, err := tc.Memo(ctx, sleep.SleepKey, func(context.Context) (json.RawMessage, error) {
			return json.RawMessage("true"), nil
		}); err != nil {
			return durable.Transition{}, err
		}
		specBytes, err := json.Marshal(sleep.Spec)
		if err != nil {
			return durable.Transition{}, durable.WrapError(durable.ErrJSON, "encode codemode spec", err)
		}
		return durable.NextPhase(Exec, specBytes), nil
	})
	scheduler.Register(toolKind, Run, func(ctx context.Context, tc *durable.TaskContext) (durable.Transition, error) {
		var call toolCallCheckpoint
		if err := json.Unmarshal(tc.Task.Checkpoint, &call); err != nil {
			return durable.Transition{}, durable.WrapError(durable.ErrJSON, "decode codemode tool checkpoint", err)
		}
		return tool(ctx, tc, call.ToolName, call.Args)
	})
}

func execPhase(ctx context.Context, tc *durable.TaskContext) (durable.Transition, error) {
	var spec CodeModeSpec
	if err := json.Unmarshal(tc.Task.Checkpoint, &spec); err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "decode codemode spec", err)
	}

	records := make(map[string]toolRecord)
	sleeps := make(map[string]struct{})
	prefix := fmt.Sprintf("%s:call:", tc.Task.ID)

	var memoObj map[string]json.RawMessage
	if len(tc.Task.Memo) > 0 {
		_ = json.Unmarshal(tc.Task.Memo, &memoObj)
	}
	for k, v := range memoObj {
		if strings.HasPrefix(k, prefix) {
			var rec toolRecord
			if err := json.Unmarshal(v, &rec); err != nil {
				return durable.Transition{}, durable.WrapError(durable.ErrJSON, "decode codemode memo tool record", err)
			}
			records[k] = rec
		}
		if strings.HasPrefix(k, "__cm_sleep_") {
			sleeps[k] = struct{}{}
		}
	}

	var children []durable.Task
	if err := tc.Store.Read(ctx, func(r *durable.Read) error {
		var err error
		children, err = r.Children(tc.Task.ID)
		return err
	}); err != nil {
		return durable.Transition{}, err
	}

	for _, child := range children {
		if child.Kind != toolKind || child.Status != durable.TaskTerminal {
			continue
		}
		if _, exists := records[child.DedupKey]; exists {
			continue
		}
		var call toolCallCheckpoint
		if err := json.Unmarshal(child.Checkpoint, &call); err != nil {
			return durable.Transition{}, durable.WrapError(durable.ErrJSON, "decode codemode child checkpoint", err)
		}
		ok := child.TerminalReason == "completed"
		var rec toolRecord
		rec.ToolName = call.ToolName
		rec.Ok = ok
		if ok {
			res := child.Result
			if len(res) == 0 {
				res = json.RawMessage("null")
			}
			rec.Result = res
		} else {
			errMsg := child.ErrorText
			if errMsg == "" {
				errMsg = child.TerminalReason
			}
			rec.Error = &errMsg
		}
		recBytes, err := json.Marshal(rec)
		if err != nil {
			return durable.Transition{}, durable.WrapError(durable.ErrJSON, "encode codemode tool record", err)
		}
		if _, err := tc.Memo(ctx, child.DedupKey, func(context.Context) (json.RawMessage, error) {
			return recBytes, nil
		}); err != nil {
			return durable.Transition{}, err
		}
		records[child.DedupKey] = rec
	}

	outcome, vmErr := executeVM(tc.Context(), tc.Task.ID, tc.Task.CreatedAtMS, &spec, records, sleeps)
	if vmErr != nil {
		return durable.Transition{}, durable.NewError(durable.ErrInvalid, vmErr.Error())
	}

	switch outcome.kind {
	case outcomeComplete:
		resBytes, err := json.Marshal(outcome.result)
		if err != nil {
			return durable.Transition{}, durable.WrapError(durable.ErrJSON, "encode codemode result", err)
		}
		return durable.Complete(resBytes), nil

	case outcomeTool:
		child := durable.NewTask(toolKind, Run)
		child.DedupKey = outcome.toolKey
		cpBytes, err := json.Marshal(outcome.toolCall)
		if err != nil {
			return durable.Transition{}, durable.WrapError(durable.ErrJSON, "encode codemode tool call", err)
		}
		child.Checkpoint = cpBytes
		spawned, _, err := tc.SpawnChild(ctx, child)
		if err != nil {
			return durable.Transition{}, err
		}
		return durable.WaitChildren(Exec, nil, durable.WaitModeFailFast, []string{spawned.ID}), nil

	case outcomeSleep:
		now := tc.Store.NowMS()
		if outcome.sleepMs > 0 && now > math.MaxInt64-outcome.sleepMs {
			return durable.Transition{}, durable.NewError(durable.ErrInvalid, "sleep duration overflow")
		}
		untilMS := now + outcome.sleepMs
		if untilMS < 1 {
			untilMS = 1
		}
		cpBytes, err := json.Marshal(sleepCheckpoint{
			Spec:     spec,
			SleepKey: outcome.sleepKey,
			SleepMs:  outcome.sleepMs,
		})
		if err != nil {
			return durable.Transition{}, durable.WrapError(durable.ErrJSON, "encode codemode sleep", err)
		}
		return durable.WakeAfter(wakePhase, cpBytes, untilMS), nil

	default:
		return durable.Transition{}, durable.NewError(durable.ErrInvalid, "unknown codemode VM outcome")
	}
}
