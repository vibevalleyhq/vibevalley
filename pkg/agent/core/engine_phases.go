package core

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/compaction"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

type compactionEventPayload struct {
	Level   string `json:"level"`
	Summary string `json:"summary"`
}

func (e *Engine) phasePrepare(ctx context.Context, tc *durable.TaskContext, cp *checkpoint) (durable.Transition, error) {
	conv := tc.Task.ConversationID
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

	outcome, err := runner.RunBeforeTurn(ctx, hctx)
	if err != nil {
		return durable.Transition{}, err
	}
	switch outcome.Kind {
	case HookPark:
		return sleepTransition(PhasePrepare, cp, outcome.Signal, outcome.UntilMS)
	case HookDeny:
		return durable.Transition{}, durable.NewError(durable.ErrInvalid, outcome.Reason)
	}

	comp := e.effectiveCompactor(brain)
	var estTokens int
	var prevCompactionSeq *int64
	if err := e.store.Read(ctx, func(r *durable.Read) error {
		entries, err := r.VisibleEntries(conv)
		if err != nil {
			return err
		}
		estTokens = compaction.EstimateTokens(entries)
		for _, entrie := range slices.Backward(entries) {
			if entrie.Kind == "pi.compaction" {
				seq := entrie.Seq
				prevCompactionSeq = &seq
				break
			}
		}
		return nil
	}); err != nil {
		return durable.Transition{}, err
	}

	if estTokens >= comp.SoftTokens {
		level := compaction.LevelSoft
		if estTokens >= comp.HardTokens {
			level = compaction.LevelHard
		}
		cctx := &CompactCtx{
			Store:           e.store,
			ConversationID:  conv,
			Level:           level,
			EstimatedTokens: estTokens,
		}
		cOut, err := runner.RunBeforeCompact(ctx, cctx)
		if err != nil {
			return durable.Transition{}, err
		}
		switch cOut.Kind {
		case HookContinue:
			if err := comp.BeforeRequest(ctx, conv); err != nil {
				return durable.Transition{}, err
			}
			var newEntry *durable.Entry
			if err := e.store.Read(ctx, func(r *durable.Read) error {
				entries, err := r.VisibleEntries(conv)
				if err != nil {
					return err
				}
				for _, copyE := range slices.Backward(entries) {
					if copyE.Kind == "pi.compaction" {
						if prevCompactionSeq == nil || copyE.Seq != *prevCompactionSeq {

							newEntry = &copyE
						}
						break
					}
				}
				return nil
			}); err != nil {
				return durable.Transition{}, err
			}
			if newEntry != nil {
				var p compactionEventPayload
				_ = json.Unmarshal(newEntry.Payload, &p)
				if p.Level == "" {
					p.Level = "soft"
				}
				e.Emit(conv, tc.Task.ID, AgentEvent{
					Kind:    EventCompacted,
					Level:   p.Level,
					Summary: p.Summary,
				})
			}
		case HookPark:
			return sleepTransition(PhasePrepare, cp, cOut.Signal, cOut.UntilMS)
		}
	}

	return nextPhaseTransition(cp, PhaseGenerate)
}

func (e *Engine) phaseGenerate(ctx context.Context, tc *durable.TaskContext, cp *checkpoint) (durable.Transition, error) {
	conv := tc.Task.ConversationID
	tr, err := LoadTranscript(ctx, e.store, conv)
	if err != nil {
		return durable.Transition{}, err
	}
	brain, err := e.resolveBrainRequired(ctx, conv, tr.ProviderAffinity)
	if err != nil {
		return durable.Transition{}, err
	}
	maxSteps := brain.MaxSteps
	if maxSteps <= 0 {
		maxSteps = 200
	}
	if cp.Step >= maxSteps {
		return durable.Transition{}, durable.NewError(durable.ErrInvalid, "model step limit reached")
	}

	e.Emit(conv, tc.Task.ID, AgentEvent{Kind: EventTurnStart, Step: cp.Step + 1})

	runner := e.ExtensionsSnapshot()
	obs := func(ev AgentEvent) { e.Emit(conv, tc.Task.ID, ev) }
	hctx := e.makeHookCtx(tc, cp, brain, obs)

	agentMsgs, err := TransformContext(ctx, tr.AgentMessages(), runner, hctx)
	if err != nil {
		return durable.Transition{}, err
	}
	messages := ConvertToLLM(agentMsgs)
	tools, err := e.collectToolSpecs(ctx, conv, brain, runner)
	if err != nil {
		return durable.Transition{}, err
	}

	req := &ai.ChatRequest{
		Model:    brain.Model,
		Messages: messages,
		Tools:    tools,
		Effort:   brain.Effort,
	}

	callCtx := tc.Context()
	emittedAnyDelta := false
	resp, callErr := brain.Client.Complete(callCtx, req, func(delta ai.Delta) {
		emittedAnyDelta = true
		switch delta.Kind {
		case ai.DeltaText:
			e.Emit(conv, tc.Task.ID, AgentEvent{Kind: EventTextDelta, Delta: delta.Text})
		case ai.DeltaReasoning:
			e.Emit(conv, tc.Task.ID, AgentEvent{Kind: EventReasoningDelta, Delta: delta.Text})
		}
	})

	if callErr != nil && ai.IsKind(callErr, ai.ErrContextOverflow) && !emittedAnyDelta {
		comp := e.effectiveCompactor(brain)
		entry, cErr := comp.Compact(ctx, conv, compaction.LevelOverflow, nil)
		if cErr != nil {
			return durable.Transition{}, cErr
		}
		if entry != nil {
			var p compactionEventPayload
			_ = json.Unmarshal(entry.Payload, &p)
			e.Emit(conv, tc.Task.ID, AgentEvent{
				Kind:    EventCompacted,
				Level:   "overflow",
				Summary: p.Summary,
			})
		}
		tr2, err := LoadTranscript(ctx, e.store, conv)
		if err != nil {
			return durable.Transition{}, err
		}
		agentMsgs2, err := TransformContext(ctx, tr2.AgentMessages(), runner, hctx)
		if err != nil {
			return durable.Transition{}, err
		}
		req.Messages = ConvertToLLM(agentMsgs2)
		resp, callErr = brain.Client.Complete(callCtx, req, func(delta ai.Delta) {
			switch delta.Kind {
			case ai.DeltaText:
				e.Emit(conv, tc.Task.ID, AgentEvent{Kind: EventTextDelta, Delta: delta.Text})
			case ai.DeltaReasoning:
				e.Emit(conv, tc.Task.ID, AgentEvent{Kind: EventReasoningDelta, Delta: delta.Text})
			}
		})
	}

	if callErr != nil {
		if ai.IsKind(callErr, ai.ErrNoKey) {
			return durable.Transition{}, durable.NewError(durable.ErrMissingApiKey, "")
		}
		return durable.Transition{}, durable.NewError(durable.ErrInvalid, callErr.Error())
	}

	usageTotals := UsageTotalsFromUsage(brain.Model, resp.Usage)
	payload, err := ModelPayload(&resp.Message, tc.Task.ID)
	if err != nil {
		return durable.Transition{}, err
	}

	cp.Step++
	cp.Usage.Add(resp.Usage)
	cp.LastOutput = resp.Message.ContentText()
	cp.Calls = resp.Message.ToolCalls
	cp.Index = 0
	cp.BatchCalls = nil
	cp.Parked = nil
	cp.ParkSignal = nil
	cp.ParkUntilMS = nil
	cp.Approved = nil
	cp.PreDenied = nil

	next := PhaseToolDispatch
	if len(cp.Calls) == 0 {
		next = PhaseYieldCheck
	}

	if err := e.store.Write(ctx, func(tx *durable.Tx) error {
		task, err := runningTask(tc, tx)
		if err != nil {
			return err
		}
		if _, err := tx.AppendEntry(conv, "pi.assistant", payload); err != nil {
			return err
		}
		if err := usageTotals.Record(tx, conv); err != nil {
			return err
		}
		return checkpointTransition(&task, tx, cp, next)
	}); err != nil {
		return durable.Transition{}, err
	}

	e.Emit(conv, tc.Task.ID, AgentEvent{
		Kind:  EventTurnEnd,
		Step:  cp.Step,
		Usage: resp.Usage,
	})
	return nextPhaseTransition(cp, next)
}

type toolDispatchStep uint8

const (
	toolDispatchProceed toolDispatchStep = iota
	toolDispatchContinue
	toolDispatchReturn
)

type toolBatchItem struct {
	call ai.ToolCall
	args json.RawMessage
}

func (e *Engine) phaseToolDispatch(ctx context.Context, tc *durable.TaskContext, cp *checkpoint) (durable.Transition, error) {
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

	for cp.Index < len(cp.Calls) {
		step, trOut, err := dispatchSingleToolStep(ctx, e, tc, cp, conv, brain, runner, extTools, tr, obs)
		if err != nil || step == toolDispatchReturn {
			return trOut, err
		}
	}

	cp.Calls = nil
	cp.Index = 0
	cp.BatchCalls = nil
	return nextPhaseTransition(cp, PhasePrepare)
}

func dispatchSingleToolStep(
	ctx context.Context,
	e *Engine,
	tc *durable.TaskContext,
	cp *checkpoint,
	conv string,
	brain *Brain,
	runner *ExtensionRunner,
	extTools []Tool,
	tr *Transcript,
	obs func(AgentEvent),
) (toolDispatchStep, durable.Transition, error) {
	call := cp.Calls[cp.Index]
	if tc.IsCancelled() {
		return toolDispatchReturn, durable.Transition{}, durable.NewError(durable.ErrInvalid, "generation cancelled")
	}

	step, trOut, err := checkPendingToolCallGates(ctx, e, tc, cp, &call)
	if err != nil || step != toolDispatchProceed {
		return step, trOut, err
	}

	args, err := parseCallArgs(call.Arguments)
	if err != nil {
		if recErr := e.recordDeniedTool(ctx, tc, cp, &call, fmt.Sprintf("invalid arguments: %v", err), false); recErr != nil {
			return toolDispatchReturn, durable.Transition{}, recErr
		}
		return toolDispatchContinue, durable.Transition{}, nil
	}

	resolved, err := e.resolveTool(ctx, conv, brain, extTools, call.Name)
	if err != nil {
		return toolDispatchReturn, durable.Transition{}, err
	}
	isMCP := resolved != nil && resolved.IsMCP()

	if cp.Approved == nil || *cp.Approved != call.ID {
		step, trOut, err := evaluateBeforeToolDispatch(ctx, e, tc, cp, brain, runner, tr, &call, args, isMCP, obs)
		if err != nil || step != toolDispatchProceed {
			return step, trOut, err
		}
	}
	cp.Approved = nil

	firstSafe := resolved != nil && resolved.ReplaySafe()
	batch, err := collectReplaySafeToolBatch(ctx, e, tc, cp, brain, runner, extTools, tr, toolBatchItem{call: call, args: args}, firstSafe, obs)
	if err != nil {
		return toolDispatchReturn, durable.Transition{}, err
	}
	trOut, err = spawnToolBatchChildren(ctx, tc, cp, batch)
	return toolDispatchReturn, trOut, err
}

func checkPendingToolCallGates(
	ctx context.Context,
	e *Engine,
	tc *durable.TaskContext,
	cp *checkpoint,
	call *ai.ToolCall,
) (toolDispatchStep, durable.Transition, error) {
	if denied, ok := cp.PreDenied[call.ID]; ok {
		delete(cp.PreDenied, call.ID)
		if err := e.recordDeniedTool(ctx, tc, cp, call, denied.Reason, denied.Overridable); err != nil {
			return toolDispatchReturn, durable.Transition{}, err
		}
		return toolDispatchContinue, durable.Transition{}, nil
	}
	if cp.Parked != nil {
		return resolveParkedToolDispatch(ctx, e, tc, cp, call)
	}
	return toolDispatchProceed, durable.Transition{}, nil
}

func resolveParkedToolDispatch(
	ctx context.Context,
	e *Engine,
	tc *durable.TaskContext,
	cp *checkpoint,
	call *ai.ToolCall,
) (toolDispatchStep, durable.Transition, error) {
	parkedID := *cp.Parked
	signalName := PermissionSignal
	if cp.ParkSignal != nil && *cp.ParkSignal != "" {
		signalName = *cp.ParkSignal
	}
	untilMS := cp.ParkUntilMS

	if tc.Signal != nil && tc.Signal.SignalName == PermissionSignal {
		return handleParkedPermissionSignal(ctx, e, tc, cp, call, parkedID, signalName, untilMS)
	}
	if tc.Signal != nil && tc.Signal.SignalName == signalName {
		clearCheckpointPark(cp)
		return toolDispatchProceed, durable.Transition{}, nil
	}
	trOut, err := sleepTransition(PhaseToolDispatch, cp, signalName, untilMS)
	return toolDispatchReturn, trOut, err
}

func handleParkedPermissionSignal(
	ctx context.Context,
	e *Engine,
	tc *durable.TaskContext,
	cp *checkpoint,
	call *ai.ToolCall,
	parkedID, signalName string,
	untilMS *int64,
) (toolDispatchStep, durable.Transition, error) {
	var dec permissionDecisionPayload
	if err := json.Unmarshal(tc.Signal.Payload, &dec); err != nil {
		return toolDispatchReturn, durable.Transition{}, durable.WrapError(durable.ErrJSON, "decode permission decision", err)
	}
	if dec.ToolCallID != parkedID {
		trOut, err := sleepTransition(PhaseToolDispatch, cp, signalName, untilMS)
		return toolDispatchReturn, trOut, err
	}
	clearCheckpointPark(cp)
	if dec.Approved {
		idCopy := parkedID
		cp.Approved = &idCopy
		return toolDispatchProceed, durable.Transition{}, nil
	}
	reason := dec.Reason
	if reason == "" {
		reason = "permission denied by user"
	}
	if err := e.recordDeniedTool(ctx, tc, cp, call, reason, true); err != nil {
		return toolDispatchReturn, durable.Transition{}, err
	}
	return toolDispatchContinue, durable.Transition{}, nil
}

func clearCheckpointPark(cp *checkpoint) {
	cp.Parked = nil
	cp.ParkSignal = nil
	cp.ParkUntilMS = nil
}

func evaluateBeforeToolDispatch(
	ctx context.Context,
	e *Engine,
	tc *durable.TaskContext,
	cp *checkpoint,
	brain *Brain,
	runner *ExtensionRunner,
	tr *Transcript,
	call *ai.ToolCall,
	args json.RawMessage,
	isMCP bool,
	obs func(AgentEvent),
) (toolDispatchStep, durable.Transition, error) {
	tctx := &ToolCallHookCtx{
		Hook:       e.makeHookCtx(tc, cp, brain, obs),
		ToolCallID: call.ID,
		ToolName:   call.Name,
		Args:       args,
		IsMCP:      isMCP,
		Entries:    tr.Entries,
	}
	out, err := runner.RunBeforeTool(ctx, tctx)
	if err != nil {
		return toolDispatchReturn, durable.Transition{}, err
	}
	switch out.Kind {
	case HookPark:
		idCopy := call.ID
		sigCopy := out.Signal
		cp.Parked = &idCopy
		cp.ParkSignal = &sigCopy
		cp.ParkUntilMS = out.UntilMS
		cpBytes, err := json.Marshal(cp)
		if err != nil {
			return toolDispatchReturn, durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal parked checkpoint", err)
		}
		if err := tc.Checkpoint(ctx, cpBytes); err != nil {
			return toolDispatchReturn, durable.Transition{}, err
		}
		trOut, err := sleepTransition(PhaseToolDispatch, cp, out.Signal, out.UntilMS)
		return toolDispatchReturn, trOut, err
	case HookDeny:
		if err := e.recordDeniedTool(ctx, tc, cp, call, out.Reason, out.Overridable); err != nil {
			return toolDispatchReturn, durable.Transition{}, err
		}
		return toolDispatchContinue, durable.Transition{}, nil
	default:
		return toolDispatchProceed, durable.Transition{}, nil
	}
}

func collectReplaySafeToolBatch(
	ctx context.Context,
	e *Engine,
	tc *durable.TaskContext,
	cp *checkpoint,
	brain *Brain,
	runner *ExtensionRunner,
	extTools []Tool,
	tr *Transcript,
	first toolBatchItem,
	firstSafe bool,
	obs func(AgentEvent),
) ([]toolBatchItem, error) {
	batch := []toolBatchItem{first}
	if !firstSafe {
		return batch, nil
	}
	conv := tc.Task.ConversationID
	for j := cp.Index + 1; j < len(cp.Calls); j++ {
		nextCall := cp.Calls[j]
		nextTool, err := e.resolveTool(ctx, conv, brain, extTools, nextCall.Name)
		if err != nil {
			return nil, err
		}
		if nextTool == nil || !nextTool.ReplaySafe() {
			break
		}
		nextArgs, err := parseCallArgs(nextCall.Arguments)
		if err != nil {
			break
		}
		nextToolCtx := &ToolCallHookCtx{
			Hook:       e.makeHookCtx(tc, cp, brain, obs),
			ToolCallID: nextCall.ID,
			ToolName:   nextCall.Name,
			Args:       nextArgs,
			IsMCP:      nextTool.IsMCP(),
			Entries:    tr.Entries,
		}
		out, err := runner.RunBeforeTool(ctx, nextToolCtx)
		if err != nil {
			return nil, err
		}
		if !applyBatchHookOutcome(cp, nextCall, nextArgs, out, &batch) {
			break
		}
	}
	return batch, nil
}

func applyBatchHookOutcome(cp *checkpoint, nextCall ai.ToolCall, nextArgs json.RawMessage, out HookOutcome, batch *[]toolBatchItem) bool {
	switch out.Kind {
	case HookContinue:
		*batch = append(*batch, toolBatchItem{call: nextCall, args: nextArgs})
		return true
	case HookPark:
		idCopy := nextCall.ID
		sigCopy := out.Signal
		cp.Parked = &idCopy
		cp.ParkSignal = &sigCopy
		cp.ParkUntilMS = out.UntilMS
		return false
	case HookDeny:
		if cp.PreDenied == nil {
			cp.PreDenied = make(map[string]preDenied)
		}
		cp.PreDenied[nextCall.ID] = preDenied{Reason: out.Reason, Overridable: out.Overridable}
		return false
	default:
		return false
	}
}

func spawnToolBatchChildren(ctx context.Context, tc *durable.TaskContext, cp *checkpoint, batch []toolBatchItem) (durable.Transition, error) {
	childIDs := make([]string, 0, len(batch))
	for _, item := range batch {
		dedup := fmt.Sprintf("%s:s%d:c%s", tc.Task.ID, cp.Step, item.call.ID)
		child := durable.NewTask(ToolKind, ToolRun)
		child.DedupKey = dedup
		childCP, err := json.Marshal(toolTaskCheckpoint{
			ParentTaskID: tc.Task.ID,
			Step:         cp.Step,
			Call:         item.call,
			Args:         item.args,
			Prompt:       cp.Prompt,
			SubmissionID: cp.Submission,
			RequestID:    cp.RequestID,
			Iteration:    cp.Iteration,
		})
		if err != nil {
			return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal tool task checkpoint", err)
		}
		child.Checkpoint = childCP
		spawned, _, err := tc.SpawnChild(ctx, child)
		if err != nil {
			return durable.Transition{}, err
		}
		childIDs = append(childIDs, spawned.ID)
	}
	cp.BatchCalls = childIDs
	cpBytes, err := json.Marshal(cp)
	if err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal wait checkpoint", err)
	}
	return durable.WaitChildren(PhaseToolJoin, cpBytes, durable.WaitModeAllSettled, childIDs), nil
}

func (e *Engine) recordDeniedTool(ctx context.Context, tc *durable.TaskContext, cp *checkpoint, call *ai.ToolCall, reason string, overridable bool) error {
	conv := tc.Task.ConversationID
	cp.Index++
	okVal := false
	ovVal := overridable
	payload, err := json.Marshal(toolResultEntryWire{
		ToolCallID:        call.ID,
		ToolName:          call.Name,
		Ok:                &okVal,
		ClientOverridable: &ovVal,
		Error:             reason,
	})
	if err != nil {
		return durable.WrapError(durable.ErrJSON, "marshal denied tool result", err)
	}
	cpBytes, err := json.Marshal(cp)
	if err != nil {
		return durable.WrapError(durable.ErrJSON, "marshal checkpoint", err)
	}
	if err := e.store.Write(ctx, func(tx *durable.Tx) error {
		task, err := runningTask(tc, tx)
		if err != nil {
			return err
		}
		if _, err := tx.AppendEntry(conv, "pi.tool_result", payload); err != nil {
			return err
		}
		task.Checkpoint = cpBytes
		_, err = tx.UpdateTask(task)
		return err
	}); err != nil {
		return err
	}
	e.Emit(conv, tc.Task.ID, AgentEvent{
		Kind:   EventToolEnd,
		ID:     call.ID,
		Name:   call.Name,
		Output: ToolOutputError(reason),
	})
	return nil
}

func memoLookup(memo json.RawMessage, key string) (json.RawMessage, bool) {
	if len(memo) == 0 {
		return nil, false
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(memo, &obj); err != nil {
		return nil, false
	}
	val, ok := obj[key]
	return val, ok
}

func memoBool(memo json.RawMessage, key string) bool {
	val, ok := memoLookup(memo, key)
	if !ok {
		return false
	}
	var b bool
	return json.Unmarshal(val, &b) == nil && b
}

func (e *Engine) phaseToolRun(ctx context.Context, tc *durable.TaskContext) (durable.Transition, error) {
	var tCP toolTaskCheckpoint
	if err := json.Unmarshal(tc.Task.Checkpoint, &tCP); err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "decode tool task checkpoint", err)
	}
	conv := tc.Task.ConversationID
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
	brain, err := e.provider.ResolveBrain(ctx, conv, provider)
	if err != nil {
		return durable.Transition{}, err
	}
	if brain == nil {
		return durable.WaitSignal(ToolRun, nil, AttachedSignal), nil
	}
	if strings.HasPrefix(conv, "worker:") {
		if err := e.clearAttachedSignals(ctx, tc.Task.ID); err != nil {
			return durable.Transition{}, err
		}
	}

	if saved, ok := memoLookup(tc.Task.Memo, "output"); ok {
		return durable.Complete(saved), nil
	}

	runner := e.ExtensionsSnapshot()
	if handled, tr, err := runner.DispatchTool(ctx, &tCP.Call, tc, e); handled {
		return tr, err
	}

	extTools := runner.Tools()
	resolved, err := e.resolveTool(ctx, conv, brain, extTools, tCP.Call.Name)
	if err != nil {
		return durable.Transition{}, err
	}
	replaySafe := resolved != nil && resolved.ReplaySafe()

	if memoBool(tc.Task.Memo, "started") && !replaySafe {
		msg := "interrupted: tool execution started before crash; inspect workspace before retrying"
		if status := GitStatusSummary(ctx, brain.Cwd); status != "" {
			msg += "\nworkspace git status:\n" + status
		}
		recBytes, err := json.Marshal(toolOutputRecord{
			CallID:      tCP.Call.ID,
			ToolName:    tCP.Call.Name,
			Text:        msg,
			IsError:     true,
			Overridable: false,
		})
		if err != nil {
			return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal interrupted tool record", err)
		}
		if _, err := tc.Memo(ctx, "output", func(context.Context) (json.RawMessage, error) {
			return recBytes, nil
		}); err != nil {
			return durable.Transition{}, err
		}
		return durable.Complete(recBytes), nil
	}

	if _, err := tc.Memo(ctx, "started", func(context.Context) (json.RawMessage, error) {
		return json.RawMessage("true"), nil
	}); err != nil {
		return durable.Transition{}, err
	}

	e.Emit(conv, tc.Task.ID, AgentEvent{
		Kind:      EventToolStart,
		ID:        tCP.Call.ID,
		Name:      tCP.Call.Name,
		Arguments: tCP.Call.Arguments,
	})

	tctx := &ToolContext{
		Cancel: ai.CancelTokenFromContext(tc.Context()),
		OnUpdate: func(upd ToolUpdate) {
			e.Emit(conv, tCP.ParentTaskID, AgentEvent{
				Kind: EventToolUpdate,
				ID:   tCP.Call.ID,
				Name: tCP.Call.Name,
				Text: upd.Text,
			})
		},
		ConversationID: conv,
		TaskID:         tc.Task.ID,
		Store:          e.store,
		Scheduler:      e.Scheduler(),
	}

	var out ToolOutput
	if resolved != nil {
		out = resolved.Execute(tc.Context(), tCP.Args, tctx)
	} else {
		out = ToolOutputError(fmt.Sprintf("unknown tool: %s", tCP.Call.Name))
	}

	recBytes, err := json.Marshal(toolOutputRecord{
		CallID:      tCP.Call.ID,
		ToolName:    tCP.Call.Name,
		Text:        out.Text,
		IsError:     out.IsError,
		Overridable: true,
	})
	if err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal tool output record", err)
	}
	if _, err := tc.Memo(ctx, "output", func(context.Context) (json.RawMessage, error) {
		return recBytes, nil
	}); err != nil {
		return durable.Transition{}, err
	}
	return durable.Complete(recBytes), nil
}
