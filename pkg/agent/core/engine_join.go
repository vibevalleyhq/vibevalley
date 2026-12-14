package core

import (
	"context"
	"encoding/json"
	"fmt"
	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/compaction"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

func (e *Engine) phaseToolJoin(ctx context.Context, tc *durable.TaskContext, cp *checkpoint) (durable.Transition, error) {
	conv := tc.Task.ConversationID
	tr, err := LoadTranscript(ctx, e.store, conv)
	if err != nil {
		return durable.Transition{}, err
	}
	brain, err := e.resolveBrainRequired(ctx, conv, tr.ProviderAffinity)
	if err != nil {
		return durable.Transition{}, err
	}
	runner := e.ExtensionsSnapshot()
	extTools := runner.Tools()
	obs := func(ev AgentEvent) { e.Emit(conv, tc.Task.ID, ev) }

	type joinedRecord struct {
		call ai.ToolCall
		args json.RawMessage
		rec  toolOutputRecord
	}
	records := make([]joinedRecord, 0, len(cp.BatchCalls))

	for offset, childID := range cp.BatchCalls {
		idx := cp.Index + offset
		if idx >= len(cp.Calls) {
			return durable.Transition{}, durable.NewError(durable.ErrInvalid, "tool_join batch index out of bounds")
		}
		call := cp.Calls[idx]
		args, parseErr := parseCallArgs(call.Arguments)
		if parseErr != nil {
			args = json.RawMessage("null")
		}

		var child durable.Task
		foundChild := false
		for _, c := range tc.Children {
			if c.ID == childID {
				child = c
				foundChild = true
				break
			}
		}
		if !foundChild {
			if err := e.store.Read(ctx, func(r *durable.Read) error {
				var e error
				child, e = r.Task(childID)
				return e
			}); err != nil {
				return durable.Transition{}, err
			}
		}

		var rec toolOutputRecord
		if child.TerminalReason == "completed" {
			var parsed toolOutputRecord
			if err := json.Unmarshal(child.Result, &parsed); err == nil && parsed.CallID != "" {
				rec = parsed
			} else {
				var strVal string
				text := string(child.Result)
				if json.Unmarshal(child.Result, &strVal) == nil {
					text = strVal
				}
				rec = toolOutputRecord{
					CallID:      call.ID,
					ToolName:    call.Name,
					Text:        text,
					IsError:     false,
					Overridable: true,
				}
			}
		} else {
			errText := child.ErrorText
			if errText == "" {
				errText = fmt.Sprintf("tool task failed (%s)", child.TerminalReason)
			}
			rec = toolOutputRecord{
				CallID:      call.ID,
				ToolName:    call.Name,
				Text:        errText,
				IsError:     true,
				Overridable: false,
			}
		}

		out := ToolOutput{Text: rec.Text, IsError: rec.IsError}
		resolved, err := e.resolveTool(ctx, conv, brain, extTools, call.Name)
		if err != nil {
			return durable.Transition{}, err
		}
		isMCP := resolved != nil && resolved.IsMCP()
		hctx := e.makeHookCtx(tc, cp, brain, obs)
		afterCtx := &ToolCallHookCtx{
			Hook:       hctx,
			ToolCallID: call.ID,
			ToolName:   call.Name,
			Args:       args,
			IsMCP:      isMCP,
			Entries:    tr.Entries,
			Output:     &out,
		}
		if _, err := runner.RunAfterTool(ctx, afterCtx); err != nil {
			return durable.Transition{}, err
		}
		e.Emit(conv, tc.Task.ID, AgentEvent{
			Kind:   EventToolEnd,
			ID:     call.ID,
			Name:   call.Name,
			Output: out,
		})
		records = append(records, joinedRecord{call: call, args: args, rec: rec})
	}

	batchLen := len(cp.BatchCalls)
	var next string
	if err := e.store.Write(ctx, func(tx *durable.Tx) error {
		task, err := runningTask(tc, tx)
		if err != nil {
			return err
		}
		for _, item := range records {
			okVal := !item.rec.IsError
			wire := toolResultEntryWire{
				ToolCallID: item.rec.CallID,
				ToolName:   item.rec.ToolName,
				Ok:         &okVal,
			}
			if item.rec.IsError {
				ov := item.rec.Overridable
				wire.ClientOverridable = &ov
				wire.Error = item.rec.Text
			} else {
				encodedText, _ := json.Marshal(item.rec.Text)
				wire.Output = encodedText
			}
			payload, err := json.Marshal(wire)
			if err != nil {
				return durable.WrapError(durable.ErrJSON, "marshal tool result entry", err)
			}
			if _, err := tx.AppendEntry(conv, "pi.tool_result", payload); err != nil {
				return err
			}
			if !item.rec.IsError {
				if _, err := UpdateDoc(tx, FileOpsDoc, ConversationScope, conv, func(ops *compaction.FileOps) error {
					recordToolFileOp(ops, item.call.Name, item.args)
					return nil
				}); err != nil {
					return err
				}
			}
		}

		cp.Index += batchLen
		cp.BatchCalls = nil

		steers, err := TakePendingSteers(tx, conv)
		if err != nil {
			return err
		}
		if len(steers) > 0 {
			for j := cp.Index; j < len(cp.Calls); j++ {
				skipped := cp.Calls[j]
				okFalse := false
				skipBytes, _ := json.Marshal(toolResultEntryWire{
					ToolCallID: skipped.ID,
					ToolName:   skipped.Name,
					Ok:         &okFalse,
					Error:      "skipped due to user steering",
				})
				if _, err := tx.AppendEntry(conv, "pi.tool_result", skipBytes); err != nil {
					return err
				}
			}
			for _, steer := range steers {
				if _, err := tx.AppendEntry(conv, "pi.user", steer.Payload); err != nil {
					return err
				}
				if _, err := tx.Settle(steer.ID, durable.SubmissionDone, json.RawMessage(`{"steered":true}`)); err != nil {
					return err
				}
			}
			cp.Calls = nil
			cp.Index = 0
			cp.Parked = nil
			cp.ParkSignal = nil
			cp.ParkUntilMS = nil
			cp.Approved = nil
			cp.PreDenied = nil
			next = PhasePrepare
		} else if cp.Index < len(cp.Calls) {
			next = PhaseToolDispatch
		} else {
			cp.Calls = nil
			cp.Index = 0
			next = PhasePrepare
		}
		return checkpointTransition(&task, tx, cp, next)
	}); err != nil {
		return durable.Transition{}, err
	}

	return nextPhaseTransition(cp, next)
}

type generationResultPayload struct {
	Output               string         `json:"output"`
	Iterations           uint32         `json:"iterations"`
	Usage                ai.Usage       `json:"usage"`
	RubricVerdict        *RubricVerdict `json:"rubricVerdict,omitempty"`
	MaxIterationsReached *bool          `json:"maxIterationsReached,omitempty"`
}

func (e *Engine) phaseYieldCheck(ctx context.Context, tc *durable.TaskContext, cp *checkpoint) (durable.Transition, error) {
	conv := tc.Task.ConversationID
	if done, ok := memoLookup(tc.Task.Memo, "yielded"); ok {
		return durable.Complete(done), nil
	}
	var provider string
	if err := e.store.Read(ctx, func(r *durable.Read) error {
		c, err := r.Conversation(conv)
		if err != nil {
			return err
		}
		provider = c.ProviderAffinity
		return nil
	}); err != nil {
		return durable.Transition{}, err
	}
	brain, err := e.resolveBrainRequired(ctx, conv, provider)
	if err != nil {
		return durable.Transition{}, err
	}
	runner := e.ExtensionsSnapshot()
	obs := func(ev AgentEvent) { e.Emit(conv, tc.Task.ID, ev) }
	hctx := e.makeHookCtx(tc, cp, brain, obs)

	rctx := &RunEndCtx{
		Hook:  hctx,
		Usage: cp.Usage,
	}
	out, err := runner.RunAfterRun(ctx, rctx)
	if err != nil {
		return durable.Transition{}, err
	}
	switch out.Kind {
	case HookPark:
		return sleepTransition(PhaseYieldCheck, cp, out.Signal, out.UntilMS)
	case HookRetry:
		cp.Iteration++
		if err := e.store.Write(ctx, func(tx *durable.Tx) error {
			task, err := runningTask(tc, tx)
			if err != nil {
				return err
			}
			if _, err := tx.AppendEntry(conv, "pi.user", out.FeedbackEntry); err != nil {
				return err
			}
			return checkpointTransition(&task, tx, cp, PhasePrepare)
		}); err != nil {
			return durable.Transition{}, err
		}
		return nextPhaseTransition(cp, PhasePrepare)
	case HookDeny:
		return durable.Transition{}, durable.NewError(durable.ErrInvalid, out.Reason)
	}

	if rctx.Verdict != nil {
		cp.Iteration++
	}
	resObj := generationResultPayload{
		Output:     cp.LastOutput,
		Iterations: cp.Iteration,
		Usage:      cp.Usage,
	}
	if rctx.Verdict != nil {
		resObj.RubricVerdict = rctx.Verdict
		maxReached := rctx.MaxIterationsReached
		resObj.MaxIterationsReached = &maxReached
	}
	resBytes, err := json.Marshal(resObj)
	if err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal generation result", err)
	}
	cp.FinalResult = resBytes

	if err := e.store.Write(ctx, func(tx *durable.Tx) error {
		task, err := runningTask(tc, tx)
		if err != nil {
			return err
		}
		return checkpointTransition(&task, tx, cp, PhaseFollowUpCheck)
	}); err != nil {
		return durable.Transition{}, err
	}
	return nextPhaseTransition(cp, PhaseFollowUpCheck)
}

func (e *Engine) phaseFollowUpCheck(ctx context.Context, tc *durable.TaskContext, cp *checkpoint) (durable.Transition, error) {
	conv := tc.Task.ConversationID
	if done, ok := memoLookup(tc.Task.Memo, "yielded"); ok {
		return durable.Complete(done), nil
	}
	result := cp.FinalResult
	if len(result) == 0 {
		result, _ = json.Marshal(generationResultPayload{
			Output:     cp.LastOutput,
			Iterations: cp.Iteration,
			Usage:      cp.Usage,
		})
	}

	var followUpNext bool
	if err := e.store.Write(ctx, func(tx *durable.Tx) error {
		task, err := runningTask(tc, tx)
		if err != nil {
			return err
		}
		followUps, err := TakePendingFollowUps(tx, conv)
		if err != nil {
			return err
		}
		if len(followUps) > 0 {
			for _, fu := range followUps {
				if _, err := tx.AppendEntry(conv, "pi.user", fu.Payload); err != nil {
					return err
				}
				cp.FollowUpSubmissions = append(cp.FollowUpSubmissions, fu.ID)
			}
			cp.FinalResult = nil
			followUpNext = true
			return checkpointTransition(&task, tx, cp, PhasePrepare)
		}
		if _, err := tx.Settle(cp.Submission, durable.SubmissionDone, result); err != nil {
			return err
		}
		for _, fid := range cp.FollowUpSubmissions {
			if _, err := tx.Settle(fid, durable.SubmissionDone, result); err != nil {
				return err
			}
		}
		memoObj := make(map[string]json.RawMessage)
		if len(task.Memo) > 0 {
			_ = json.Unmarshal(task.Memo, &memoObj)
		}
		memoObj["yielded"] = result
		encodedMemo, err := json.Marshal(memoObj)
		if err != nil {
			return durable.WrapError(durable.ErrJSON, "encode yielded memo", err)
		}
		task.Memo = encodedMemo
		_, err = tx.UpdateTask(task)
		return err
	}); err != nil {
		return durable.Transition{}, err
	}

	if followUpNext {
		return nextPhaseTransition(cp, PhasePrepare)
	}

	e.Emit(conv, tc.Task.ID, AgentEvent{
		Kind:    EventAgentEnd,
		Outcome: TurnCompleted,
		Usage:   cp.Usage,
		Text:    cp.LastOutput,
	})
	return durable.Complete(result), nil
}
