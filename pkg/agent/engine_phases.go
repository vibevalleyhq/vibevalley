package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	"vibevalley.dev/vibevalley/pkg/agent/tools"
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
	obs := func(ev Event) { e.Emit(conv, tc.Task.ID, ev) }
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
		estTokens = estimateTokens(entries)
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

	if estTokens < comp.SoftTokens {
		return nextPhaseTransition(cp, intPhaseGenerate)
	}
	level := LevelSoft
	if estTokens >= comp.HardTokens {
		level = LevelHard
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
		if err := e.emitNewCompactionEvent(ctx, conv, tc.Task.ID, prevCompactionSeq); err != nil {
			return durable.Transition{}, err
		}
	case HookPark:
		return sleepTransition(PhasePrepare, cp, cOut.Signal, cOut.UntilMS)
	}

	return nextPhaseTransition(cp, intPhaseGenerate)
}

func (e *Engine) emitNewCompactionEvent(ctx context.Context, conv, taskID string, prevSeq *int64) error {
	var newEntry *durable.Entry
	if err := e.store.Read(ctx, func(r *durable.Read) error {
		entries, err := r.VisibleEntries(conv)
		if err != nil {
			return err
		}
		for _, copyE := range slices.Backward(entries) {
			if copyE.Kind != "pi.compaction" {
				continue
			}
			if prevSeq == nil || copyE.Seq != *prevSeq {
				newEntry = &copyE
			}
			break
		}
		return nil
	}); err != nil {
		return err
	}
	if newEntry == nil {
		return nil
	}
	var p compactionEventPayload
	_ = json.Unmarshal(newEntry.Payload, &p)
	if p.Level == "" {
		p.Level = "soft"
	}
	e.Emit(conv, taskID, Event{Kind: EventCompacted, Level: p.Level, Summary: p.Summary})
	return nil
}

func (e *Engine) phaseGenerate(ctx context.Context, tc *durable.TaskContext, cp *checkpoint) (durable.Transition, error) {
	conv := tc.Task.ConversationID
	tr, err := loadTranscript(ctx, e.store, conv)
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

	e.Emit(conv, tc.Task.ID, Event{Kind: EventTurnStart, Step: cp.Step + 1})

	runner := e.ExtensionsSnapshot()
	obs := func(ev Event) { e.Emit(conv, tc.Task.ID, ev) }
	hctx := e.makeHookCtx(tc, cp, brain, obs)

	agentMsgs, err := transformContext(ctx, tr.AgentMessages(), runner, hctx)
	if err != nil {
		return durable.Transition{}, err
	}
	messages := convertToLLM(agentMsgs)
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
			e.Emit(conv, tc.Task.ID, Event{Kind: EventTextDelta, Delta: delta.Text})
		case ai.DeltaReasoning:
			e.Emit(conv, tc.Task.ID, Event{Kind: EventReasoningDelta, Delta: delta.Text})
		}
	})

	if callErr != nil && ai.IsKind(callErr, ai.ErrContextOverflow) && !emittedAnyDelta {
		comp := e.effectiveCompactor(brain)
		entry, cErr := comp.Compact(ctx, conv, LevelOverflow, nil)
		if cErr != nil {
			return durable.Transition{}, cErr
		}
		if entry != nil {
			var p compactionEventPayload
			_ = json.Unmarshal(entry.Payload, &p)
			e.Emit(conv, tc.Task.ID, Event{
				Kind:    EventCompacted,
				Level:   "overflow",
				Summary: p.Summary,
			})
		}
		tr2, err := loadTranscript(ctx, e.store, conv)
		if err != nil {
			return durable.Transition{}, err
		}
		agentMsgs2, err := transformContext(ctx, tr2.AgentMessages(), runner, hctx)
		if err != nil {
			return durable.Transition{}, err
		}
		req.Messages = convertToLLM(agentMsgs2)
		resp, callErr = brain.Client.Complete(callCtx, req, func(delta ai.Delta) {
			switch delta.Kind {
			case ai.DeltaText:
				e.Emit(conv, tc.Task.ID, Event{Kind: EventTextDelta, Delta: delta.Text})
			case ai.DeltaReasoning:
				e.Emit(conv, tc.Task.ID, Event{Kind: EventReasoningDelta, Delta: delta.Text})
			}
		})
	}

	if callErr != nil {
		if ai.IsKind(callErr, ai.ErrNoKey) {
			return durable.Transition{}, durable.NewError(durable.ErrMissingApiKey, "")
		}
		return durable.Transition{}, durable.NewError(durable.ErrInvalid, callErr.Error())
	}

	usageTotals := usageTotalsFromUsage(brain.Model, resp.Usage)
	payload, err := modelPayload(&resp.Message, tc.Task.ID)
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

	next := intPhaseToolDispatch
	if len(cp.Calls) == 0 {
		next = intPhaseYieldCheck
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

	e.Emit(conv, tc.Task.ID, Event{
		Kind:  EventTurnEnd,
		Step:  cp.Step,
		Usage: resp.Usage,
	})
	return nextPhaseTransition(cp, next)
}

func (e *Engine) phaseToolDispatch(ctx context.Context, tc *durable.TaskContext, cp *checkpoint) (durable.Transition, error) {
	conv := tc.Task.ConversationID
	tr, err := loadTranscript(ctx, e.store, conv)
	if err != nil {
		return durable.Transition{}, err
	}
	brain, err := e.resolveBrainRequired(ctx, conv, tr.ProviderAffinity)
	if err != nil {
		return durable.Transition{}, err
	}
	runner := e.ExtensionsSnapshot()
	extTools := runner.Tools()
	obs := func(ev Event) { e.Emit(conv, tc.Task.ID, ev) }

	for cp.Index < len(cp.Calls) {
		call := cp.Calls[cp.Index]
		if tc.IsCancelled() {
			return durable.Transition{}, durable.NewError(durable.ErrInvalid, "generation cancelled")
		}

		if denied, ok := cp.PreDenied[call.ID]; ok {
			delete(cp.PreDenied, call.ID)
			if err := e.recordDeniedTool(ctx, tc, cp, &call, denied.Reason, denied.Overridable); err != nil {
				return durable.Transition{}, err
			}
			continue
		}

		if cp.Parked != nil {
			parkedID := *cp.Parked
			signalName := permissionSignal
			if cp.ParkSignal != nil && *cp.ParkSignal != "" {
				signalName = *cp.ParkSignal
			}
			untilMS := cp.ParkUntilMS
			if tc.Signal != nil && tc.Signal.SignalName == permissionSignal {
				var dec permissionDecisionPayload
				if err := json.Unmarshal(tc.Signal.Payload, &dec); err != nil {
					return durable.Transition{}, durable.WrapError(durable.ErrJSON, "decode permission decision", err)
				}
				if dec.ToolCallID != parkedID {
					return sleepTransition(intPhaseToolDispatch, cp, signalName, untilMS)
				}
				cp.Parked = nil
				cp.ParkSignal = nil
				cp.ParkUntilMS = nil
				if dec.Approved {
					idCopy := parkedID
					cp.Approved = &idCopy
				} else {
					reason := dec.Reason
					if reason == "" {
						reason = "permission denied by user"
					}
					if err := e.recordDeniedTool(ctx, tc, cp, &call, reason, true); err != nil {
						return durable.Transition{}, err
					}
					continue
				}
			} else if tc.Signal != nil && tc.Signal.SignalName == signalName {
				cp.Parked = nil
				cp.ParkSignal = nil
				cp.ParkUntilMS = nil
			} else {
				return sleepTransition(intPhaseToolDispatch, cp, signalName, untilMS)
			}
		}

		args, err := parseCallArgs(call.Arguments)
		if err != nil {
			if recErr := e.recordDeniedTool(ctx, tc, cp, &call, fmt.Sprintf("invalid arguments: %v", err), false); recErr != nil {
				return durable.Transition{}, recErr
			}
			continue
		}

		resolved, err := e.resolveTool(ctx, conv, brain, extTools, call.Name)
		if err != nil {
			return durable.Transition{}, err
		}
		isMCP := resolved != nil && resolved.IsMCP()

		if cp.Approved == nil || *cp.Approved != call.ID {
			hctx := e.makeHookCtx(tc, cp, brain, obs)
			tctx := &ToolCallHookCtx{
				Hook:       hctx,
				ToolCallID: call.ID,
				ToolName:   call.Name,
				Args:       args,
				IsMCP:      isMCP,
				Entries:    tr.Entries,
			}
			out, err := runner.RunBeforeTool(ctx, tctx)
			if err != nil {
				return durable.Transition{}, err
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
					return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal parked checkpoint", err)
				}
				if err := tc.Checkpoint(ctx, cpBytes); err != nil {
					return durable.Transition{}, err
				}
				return sleepTransition(intPhaseToolDispatch, cp, out.Signal, out.UntilMS)
			case HookDeny:
				if err := e.recordDeniedTool(ctx, tc, cp, &call, out.Reason, out.Overridable); err != nil {
					return durable.Transition{}, err
				}
				continue
			}
		}
		cp.Approved = nil

		type batchItem struct {
			call ai.ToolCall
			args json.RawMessage
		}
		batch := []batchItem{{call: call, args: args}}
		firstSafe := resolved != nil && resolved.ReplaySafe()
		if firstSafe {
			for j := cp.Index + 1; j < len(cp.Calls); j++ {
				nextCall := cp.Calls[j]
				nextTool, err := e.resolveTool(ctx, conv, brain, extTools, nextCall.Name)
				if err != nil {
					return durable.Transition{}, err
				}
				if nextTool == nil || !nextTool.ReplaySafe() {
					break
				}
				nextArgs, err := parseCallArgs(nextCall.Arguments)
				if err != nil {
					break
				}
				nextHookCtx := e.makeHookCtx(tc, cp, brain, obs)
				nextToolCtx := &ToolCallHookCtx{
					Hook:       nextHookCtx,
					ToolCallID: nextCall.ID,
					ToolName:   nextCall.Name,
					Args:       nextArgs,
					IsMCP:      nextTool.IsMCP(),
					Entries:    tr.Entries,
				}
				out, err := runner.RunBeforeTool(ctx, nextToolCtx)
				if err != nil {
					return durable.Transition{}, err
				}
				if out.Kind == HookContinue {
					batch = append(batch, batchItem{call: nextCall, args: nextArgs})
				} else if out.Kind == HookPark {
					idCopy := nextCall.ID
					sigCopy := out.Signal
					cp.Parked = &idCopy
					cp.ParkSignal = &sigCopy
					cp.ParkUntilMS = out.UntilMS
					break
				} else if out.Kind == HookDeny {
					if cp.PreDenied == nil {
						cp.PreDenied = make(map[string]preDenied)
					}
					cp.PreDenied[nextCall.ID] = preDenied{Reason: out.Reason, Overridable: out.Overridable}
					break
				} else {
					break
				}
			}
		}

		childIDs := make([]string, 0, len(batch))
		for _, item := range batch {
			dedup := fmt.Sprintf("%s:s%d:c%s", tc.Task.ID, cp.Step, item.call.ID)
			child := durable.NewTask(intToolKind, toolRun)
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
		return durable.WaitChildren(intPhaseToolJoin, cpBytes, durable.WaitModeAllSettled, childIDs), nil
	}

	cp.Calls = nil
	cp.Index = 0
	cp.BatchCalls = nil
	return nextPhaseTransition(cp, PhasePrepare)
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
	e.Emit(conv, tc.Task.ID, Event{
		Kind:   EventToolEnd,
		ID:     call.ID,
		Name:   call.Name,
		Output: tools.ToolOutputError(reason),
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
		return durable.WaitSignal(toolRun, nil, attachedSignal), nil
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
		if status := gitStatusSummary(ctx, brain.Cwd); status != "" {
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

	e.Emit(conv, tc.Task.ID, Event{
		Kind:      EventToolStart,
		ID:        tCP.Call.ID,
		Name:      tCP.Call.Name,
		Arguments: tCP.Call.Arguments,
	})

	tctx := &tools.ToolContext{
		Cancel: ai.CancelTokenFromContext(tc.Context()),
		OnUpdate: func(upd tools.ToolUpdate) {
			e.Emit(conv, tCP.ParentTaskID, Event{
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

	var out tools.ToolOutput
	if resolved != nil {
		out = resolved.Execute(tc.Context(), tCP.Args, tctx)
	} else {
		out = tools.ToolOutputError(fmt.Sprintf("unknown tool: %s", tCP.Call.Name))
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
