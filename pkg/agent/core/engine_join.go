package core

import (
	"context"
	"encoding/json"
	"fmt"
	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/compaction"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

type joinedToolRecord struct {
	call ai.ToolCall
	args json.RawMessage
	rec  toolOutputRecord
}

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
	records, err := collectJoinedToolRecords(ctx, e, tc, cp, brain, runner, tr)
	if err != nil {
		return durable.Transition{}, err
	}

	batchLen := len(cp.BatchCalls)
	var next string
	if err := e.store.Write(ctx, func(tx *durable.Tx) error {
		var txErr error
		next, txErr = commitToolJoinTx(tx, tc, cp, conv, records, batchLen)
		return txErr
	}); err != nil {
		return durable.Transition{}, err
	}

	return nextPhaseTransition(cp, next)
}

func collectJoinedToolRecords(
	ctx context.Context,
	e *Engine,
	tc *durable.TaskContext,
	cp *checkpoint,
	brain *Brain,
	runner *ExtensionRunner,
	tr *Transcript,
) ([]joinedToolRecord, error) {
	conv := tc.Task.ConversationID
	extTools := runner.Tools()
	obs := func(ev AgentEvent) { e.Emit(conv, tc.Task.ID, ev) }
	records := make([]joinedToolRecord, 0, len(cp.BatchCalls))

	for offset, childID := range cp.BatchCalls {
		idx := cp.Index + offset
		if idx >= len(cp.Calls) {
			return nil, durable.NewError(durable.ErrInvalid, "tool_join batch index out of bounds")
		}
		call := cp.Calls[idx]
		args, parseErr := parseCallArgs(call.Arguments)
		if parseErr != nil {
			args = json.RawMessage("null")
		}
		child, err := loadJoinedChildTask(ctx, e, tc, childID)
		if err != nil {
			return nil, err
		}
		rec := decodeJoinedChildOutput(child, call)
		if err := runAfterToolJoin(ctx, e, tc, cp, brain, runner, extTools, tr, call, args, rec, obs); err != nil {
			return nil, err
		}
		records = append(records, joinedToolRecord{call: call, args: args, rec: rec})
	}
	return records, nil
}

func loadJoinedChildTask(ctx context.Context, e *Engine, tc *durable.TaskContext, childID string) (durable.Task, error) {
	for _, c := range tc.Children {
		if c.ID == childID {
			return c, nil
		}
	}
	var child durable.Task
	err := e.store.Read(ctx, func(r *durable.Read) error {
		var readErr error
		child, readErr = r.Task(childID)
		return readErr
	})
	return child, err
}

func decodeJoinedChildOutput(child durable.Task, call ai.ToolCall) toolOutputRecord {
	if child.TerminalReason != "completed" {
		errText := child.ErrorText
		if errText == "" {
			errText = fmt.Sprintf("tool task failed (%s)", child.TerminalReason)
		}
		return toolOutputRecord{
			CallID:      call.ID,
			ToolName:    call.Name,
			Text:        errText,
			IsError:     true,
			Overridable: false,
		}
	}
	var parsed toolOutputRecord
	if err := json.Unmarshal(child.Result, &parsed); err == nil && parsed.CallID != "" {
		return parsed
	}
	var strVal string
	text := string(child.Result)
	if json.Unmarshal(child.Result, &strVal) == nil {
		text = strVal
	}
	return toolOutputRecord{
		CallID:      call.ID,
		ToolName:    call.Name,
		Text:        text,
		IsError:     false,
		Overridable: true,
	}
}

func runAfterToolJoin(
	ctx context.Context,
	e *Engine,
	tc *durable.TaskContext,
	cp *checkpoint,
	brain *Brain,
	runner *ExtensionRunner,
	extTools []Tool,
	tr *Transcript,
	call ai.ToolCall,
	args json.RawMessage,
	rec toolOutputRecord,
	obs func(AgentEvent),
) error {
	conv := tc.Task.ConversationID
	out := ToolOutput{Text: rec.Text, IsError: rec.IsError}
	resolved, err := e.resolveTool(ctx, conv, brain, extTools, call.Name)
	if err != nil {
		return err
	}
	afterCtx := &ToolCallHookCtx{
		Hook:       e.makeHookCtx(tc, cp, brain, obs),
		ToolCallID: call.ID,
		ToolName:   call.Name,
		Args:       args,
		IsMCP:      resolved != nil && resolved.IsMCP(),
		Entries:    tr.Entries,
		Output:     &out,
	}
	if _, err := runner.RunAfterTool(ctx, afterCtx); err != nil {
		return err
	}
	e.Emit(conv, tc.Task.ID, AgentEvent{
		Kind:   EventToolEnd,
		ID:     call.ID,
		Name:   call.Name,
		Output: out,
	})
	return nil
}

func commitToolJoinTx(
	tx *durable.Tx,
	tc *durable.TaskContext,
	cp *checkpoint,
	conv string,
	records []joinedToolRecord,
	batchLen int,
) (string, error) {
	task, err := runningTask(tc, tx)
	if err != nil {
		return "", err
	}
	for _, item := range records {
		if err := appendJoinedToolResult(tx, conv, item); err != nil {
			return "", err
		}
	}

	cp.Index += batchLen
	cp.BatchCalls = nil

	steers, err := TakePendingSteers(tx, conv)
	if err != nil {
		return "", err
	}
	next, err := resolveNextPhaseAfterJoin(tx, cp, conv, steers)
	if err != nil {
		return "", err
	}
	return next, checkpointTransition(&task, tx, cp, next)
}

func appendJoinedToolResult(tx *durable.Tx, conv string, item joinedToolRecord) error {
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
	return nil
}

func resolveNextPhaseAfterJoin(tx *durable.Tx, cp *checkpoint, conv string, steers []durable.Submission) (string, error) {
	if len(steers) > 0 {
		if err := applyPendingSteersAfterJoin(tx, cp, conv, steers); err != nil {
			return "", err
		}
		return PhasePrepare, nil
	}
	if cp.Index < len(cp.Calls) {
		return PhaseToolDispatch, nil
	}
	cp.Calls = nil
	cp.Index = 0
	return PhasePrepare, nil
}

func applyPendingSteersAfterJoin(tx *durable.Tx, cp *checkpoint, conv string, steers []durable.Submission) error {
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
	return nil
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
