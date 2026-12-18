package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"strings"
	"time"
	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/codemode"
	"vibevalley.dev/vibevalley/pkg/agent/compaction"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

type codemodeToolMemo struct {
	Value json.RawMessage `json:"value,omitempty"`
	Error *string         `json:"error,omitempty"`
}

// CheckDispatchedMemo returns a cached memoized Transition if a dispatched extension tool already finished.
func (e *Engine) CheckDispatchedMemo(tc *durable.TaskContext) (bool, durable.Transition, error) {
	if tc.Task.PhaseName == codemode.Run {
		if raw, ok := memoLookup(tc.Task.Memo, "toolOutput"); ok {
			var out codemodeToolMemo
			if err := json.Unmarshal(raw, &out); err == nil {
				if out.Error != nil {
					return true, durable.Transition{}, durable.NewError(durable.ErrInvalid, *out.Error)
				}
				val := out.Value
				if len(val) == 0 {
					val = json.RawMessage("null")
				}
				return true, durable.Complete(val), nil
			}
		}
		return false, durable.Transition{}, nil
	}
	if saved, ok := memoLookup(tc.Task.Memo, "output"); ok {
		return true, durable.Complete(saved), nil
	}
	return false, durable.Transition{}, nil
}

// CompleteDispatchedTool memoizes and returns the terminal Transition for an extension-dispatched tool.
func (e *Engine) CompleteDispatchedTool(ctx context.Context, tc *durable.TaskContext, call *ai.ToolCall, text string, isError bool) (durable.Transition, error) {
	if tc.Task.PhaseName == codemode.Run {
		var decoded json.RawMessage
		if json.Valid([]byte(text)) {
			decoded = json.RawMessage(text)
		} else {
			b, _ := json.Marshal(text)
			decoded = b
		}
		var cache codemodeToolMemo
		if isError {
			t := text
			cache.Error = &t
		} else {
			cache.Value = decoded
		}
		cacheBytes, err := json.Marshal(cache)
		if err != nil {
			return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal codemode tool memo", err)
		}
		if _, err := tc.Memo(ctx, "toolOutput", func(context.Context) (json.RawMessage, error) {
			return cacheBytes, nil
		}); err != nil {
			return durable.Transition{}, err
		}
		if isError {
			return durable.Transition{}, durable.NewError(durable.ErrInvalid, text)
		}
		return durable.Complete(decoded), nil
	}
	recBytes, err := json.Marshal(toolOutputRecord{
		CallID:      call.ID,
		ToolName:    call.Name,
		Text:        text,
		IsError:     isError,
		Overridable: false,
	})
	if err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal dispatched tool output", err)
	}
	if _, err := tc.Memo(ctx, "output", func(context.Context) (json.RawMessage, error) {
		return recBytes, nil
	}); err != nil {
		return durable.Transition{}, err
	}
	return durable.Complete(recBytes), nil
}

type codemodeParkCheckpoint struct {
	ToolName    string          `json:"toolName"`
	Args        json.RawMessage `json:"args"`
	Parked      bool            `json:"parked,omitempty"`
	ParkSignal  string          `json:"parkSignal,omitempty"`
	ParkUntilMS *int64          `json:"parkUntilMs,omitempty"`
}

// RunCodeModeTool executes one JS-originated call(name, args) inside pi.codemode.tool
// through the shared governance, budget, extension dispatch, and Effect Sandwich pipeline.
func (e *Engine) RunCodeModeTool(ctx context.Context, tc *durable.TaskContext, name string, args json.RawMessage) (durable.Transition, error) {
	conv := tc.Task.ConversationID
	brain, err := resolveCodeModeBrain(ctx, e, conv)
	if err != nil {
		return durable.Transition{}, err
	}
	if brain == nil {
		return codeModeParkTransition(AttachedSignal, nil), nil
	}
	if strings.HasPrefix(conv, "worker:") {
		if err := e.clearAttachedSignals(ctx, tc.Task.ID); err != nil {
			return durable.Transition{}, err
		}
	}

	if ok, tr, err := e.CheckDispatchedMemo(tc); ok {
		return tr, err
	}

	syntheticCall := ai.ToolCall{
		ID:        tc.Task.ID,
		Name:      name,
		Arguments: string(args),
	}
	runner := e.ExtensionsSnapshot()
	tool, err := e.resolveTool(ctx, conv, brain, runner.Tools(), name)
	if err != nil {
		return durable.Transition{}, err
	}

	if !memoBool(tc.Task.Memo, "approved") && !memoBool(tc.Task.Memo, "toolStarted") {
		parked, tr, err := authorizeCodeModeTool(ctx, e, tc, conv, brain, runner, tool, name, args)
		if err != nil || parked {
			return tr, err
		}
	}

	if handled, tr, err := runner.DispatchTool(ctx, &syntheticCall, tc, e); handled {
		return tr, err
	}
	if tool == nil {
		return durable.Transition{}, durable.NewError(durable.ErrInvalid, fmt.Sprintf("unknown tool: %s", name))
	}
	if err := guardCodeModeReplay(ctx, tc, brain, tool); err != nil {
		return durable.Transition{}, err
	}
	if err := memoCodeModeFlag(ctx, tc, "toolStarted"); err != nil {
		return durable.Transition{}, err
	}

	out := executeCodeModeTool(e, tc, conv, name, args, tool)
	return e.CompleteDispatchedTool(ctx, tc, &syntheticCall, out.Text, out.IsError)
}

func codeModeParkTransition(signal string, untilMS *int64) durable.Transition {
	return durable.Sleep(codemode.Run, nil, untilMS, signal)
}

func resolveCodeModeBrain(ctx context.Context, e *Engine, conv string) (*Brain, error) {
	var provider string
	if err := e.store.Read(ctx, func(r *durable.Read) error {
		c, err := r.Conversation(conv)
		if err != nil {
			return err
		}
		provider = c.ProviderAffinity
		return nil
	}); err != nil {
		return nil, err
	}
	return e.provider.ResolveBrain(ctx, conv, provider)
}

func memoCodeModeFlag(ctx context.Context, tc *durable.TaskContext, key string) error {
	_, err := tc.Memo(ctx, key, func(context.Context) (json.RawMessage, error) {
		return json.RawMessage("true"), nil
	})
	return err
}

func authorizeCodeModeTool(
	ctx context.Context,
	e *Engine,
	tc *durable.TaskContext,
	conv string,
	brain *Brain,
	runner *ExtensionRunner,
	tool Tool,
	name string,
	args json.RawMessage,
) (bool, durable.Transition, error) {
	var cp checkpoint
	obs := func(ev AgentEvent) { e.Emit(conv, tc.Task.ID, ev) }
	out, err := runner.RunBeforeTurn(ctx, e.makeHookCtx(tc, &cp, brain, obs))
	if err != nil {
		return false, durable.Transition{}, err
	}
	switch out.Kind {
	case HookPark:
		return true, codeModeParkTransition(out.Signal, out.UntilMS), nil
	case HookDeny:
		return false, durable.Transition{}, durable.NewError(durable.ErrInvalid, out.Reason)
	}

	var parkCP codemodeParkCheckpoint
	_ = json.Unmarshal(tc.Task.Checkpoint, &parkCP)
	if parkCP.Parked {
		return resumeParkedCodeModeTool(ctx, tc, parkCP)
	}
	return runBeforeCodeModeTool(ctx, e, tc, conv, brain, runner, tool, name, args, &cp, parkCP, obs)
}

func resumeParkedCodeModeTool(ctx context.Context, tc *durable.TaskContext, parkCP codemodeParkCheckpoint) (bool, durable.Transition, error) {
	parkSig := parkCP.ParkSignal
	if parkSig == "" {
		parkSig = PermissionSignal
	}
	if tc.Signal != nil && tc.Signal.SignalName == PermissionSignal {
		var dec permissionDecisionPayload
		if err := json.Unmarshal(tc.Signal.Payload, &dec); err != nil {
			return false, durable.Transition{}, durable.WrapError(durable.ErrJSON, "decode permission decision", err)
		}
		if dec.ToolCallID != tc.Task.ID {
			return true, codeModeParkTransition(parkSig, parkCP.ParkUntilMS), nil
		}
		if !dec.Approved {
			reason := dec.Reason
			if reason == "" {
				reason = "permission denied"
			}
			return false, durable.Transition{}, durable.NewError(durable.ErrInvalid, reason)
		}
		return false, durable.Transition{}, memoCodeModeFlag(ctx, tc, "approved")
	}
	if tc.Signal != nil && tc.Signal.SignalName == parkSig {
		return false, durable.Transition{}, memoCodeModeFlag(ctx, tc, "approved")
	}
	return true, codeModeParkTransition(parkSig, parkCP.ParkUntilMS), nil
}

func runBeforeCodeModeTool(
	ctx context.Context,
	e *Engine,
	tc *durable.TaskContext,
	conv string,
	brain *Brain,
	runner *ExtensionRunner,
	tool Tool,
	name string,
	args json.RawMessage,
	cp *checkpoint,
	parkCP codemodeParkCheckpoint,
	obs func(AgentEvent),
) (bool, durable.Transition, error) {
	tr, err := LoadTranscript(ctx, e.store, conv)
	if err != nil {
		return false, durable.Transition{}, err
	}
	callCtx := &ToolCallHookCtx{
		Hook:       e.makeHookCtx(tc, cp, brain, obs),
		ToolCallID: tc.Task.ID,
		ToolName:   name,
		Args:       args,
		IsMCP:      tool != nil && tool.IsMCP(),
		Entries:    tr.Entries,
	}
	out, err := runner.RunBeforeTool(ctx, callCtx)
	if err != nil {
		return false, durable.Transition{}, err
	}
	switch out.Kind {
	case HookContinue:
		return false, durable.Transition{}, memoCodeModeFlag(ctx, tc, "approved")
	case HookDeny:
		return false, durable.Transition{}, durable.NewError(durable.ErrInvalid, out.Reason)
	case HookPark:
		if err := persistParkedCodeModeTool(ctx, e, tc, parkCP, name, args, out); err != nil {
			return false, durable.Transition{}, err
		}
		return true, codeModeParkTransition(out.Signal, out.UntilMS), nil
	default:
		return false, durable.Transition{}, nil
	}
}

func persistParkedCodeModeTool(
	ctx context.Context,
	e *Engine,
	tc *durable.TaskContext,
	parkCP codemodeParkCheckpoint,
	name string,
	args json.RawMessage,
	out HookOutcome,
) error {
	parkCP.ToolName = name
	parkCP.Args = args
	parkCP.Parked = true
	parkCP.ParkSignal = out.Signal
	parkCP.ParkUntilMS = out.UntilMS
	parkBytes, err := json.Marshal(parkCP)
	if err != nil {
		return durable.WrapError(durable.ErrJSON, "marshal parked codemode tool", err)
	}
	return e.store.Write(ctx, func(tx *durable.Tx) error {
		t, err := runningTask(tc, tx)
		if err != nil {
			return err
		}
		t.Checkpoint = parkBytes
		_, err = tx.UpdateTask(t)
		return err
	})
}

func guardCodeModeReplay(ctx context.Context, tc *durable.TaskContext, brain *Brain, tool Tool) error {
	if !memoBool(tc.Task.Memo, "toolStarted") || tool.ReplaySafe() {
		return nil
	}
	msg := "tool execution interrupted; inspect workspace before retrying"
	if status := GitStatusSummary(ctx, brain.Cwd); status != "" {
		msg += "\nworkspace git status:\n" + status
	}
	return durable.NewError(durable.ErrInvalid, msg)
}

func executeCodeModeTool(e *Engine, tc *durable.TaskContext, conv, name string, args json.RawMessage, tool Tool) ToolOutput {
	tctx := &ToolContext{
		Cancel: ai.CancelTokenFromContext(tc.Context()),
		OnUpdate: func(upd ToolUpdate) {
			e.Emit(conv, tc.Task.ID, AgentEvent{
				Kind: EventToolUpdate,
				ID:   tc.Task.ID,
				Name: name,
				Text: upd.Text,
			})
		},
		ConversationID: conv,
		TaskID:         tc.Task.ID,
		Store:          e.store,
		Scheduler:      e.Scheduler(),
	}
	return tool.Execute(tc.Context(), args, tctx)
}

// CompactManual manually triggers durable context compaction for conv outside a running turn.
func (e *Engine) CompactManual(ctx context.Context, conv, fallbackModel string) (*string, error) {
	var provider string
	var busy bool
	if err := e.store.Read(ctx, func(r *durable.Read) error {
		c, err := r.Conversation(conv)
		if err != nil {
			return err
		}
		provider = c.ProviderAffinity
		tasks, err := r.TasksByConversation(conv)
		if err != nil {
			return err
		}
		for _, t := range tasks {
			if t.Kind == GenerationKind && t.Status != durable.TaskTerminal {
				busy = true
				break
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if busy {
		return nil, durable.NewError(durable.ErrInvalid, "turn in progress; wait for completion before compacting")
	}

	e.mu.RLock()
	comp := e.compactor
	e.mu.RUnlock()
	if comp == nil {
		hint := strings.TrimSpace(provider)
		if hint == "" {
			hint = fallbackModel
		}
		brain, err := e.provider.ResolveBrain(ctx, conv, hint)
		if err != nil {
			return nil, err
		}
		if brain != nil {
			comp = e.effectiveCompactor(brain)
		} else {
			comp = compaction.Deterministic(e.store)
		}
	}

	entry, err := comp.Compact(ctx, conv, compaction.LevelManual, nil)
	if err != nil || entry == nil {
		return nil, err
	}
	var p compactionEventPayload
	_ = json.Unmarshal(entry.Payload, &p)
	e.Emit(conv, "manual-compact", AgentEvent{
		Kind:    EventCompacted,
		Level:   compaction.LevelManual.Name(),
		Summary: p.Summary,
	})
	return &p.Summary, nil
}

// RunCodeModeScript runs a standalone deterministic CodeMode JavaScript task within conv and awaits its output.
func (e *Engine) RunCodeModeScript(ctx context.Context, conv, script string, seed *uint64, timeoutMS, maxSteps *int64) (string, codemode.CodeModeResult, error) {
	if strings.TrimSpace(script) == "" {
		return "", codemode.CodeModeResult{}, durable.NewError(durable.ErrInvalid, "script must not be empty")
	}
	scheduler := e.Scheduler()
	if scheduler == nil {
		return "", codemode.CodeModeResult{}, durable.NewError(durable.ErrClosed, "")
	}
	tMS := int64(10_000)
	if timeoutMS != nil {
		tMS = *timeoutMS
	}
	if tMS < 100 {
		tMS = 100
	}
	if tMS > 60_000 {
		tMS = 60_000
	}
	steps := int64(10_000)
	if maxSteps != nil {
		steps = *maxSteps
	}
	if steps < 1 {
		steps = 1
	}
	if steps > 100_000 {
		steps = 100_000
	}

	task := durable.NewTask(codemode.Kind, codemode.Exec)
	task.ConversationID = conv
	var effectiveSeed uint64
	if seed != nil {
		effectiveSeed = *seed
	} else {
		h := fnv.New64a()
		_, _ = h.Write([]byte(task.ID))
		effectiveSeed = h.Sum64()
		if effectiveSeed == 0 {
			effectiveSeed = 1
		}
	}
	spec := codemode.CodeModeSpec{
		Script:         script,
		Seed:           effectiveSeed,
		StartTimeMs:    e.store.NowMS(),
		MaxSteps:       steps,
		MaxVars:        256,
		MaxOutputBytes: 65_536,
		MaxMemoryBytes: 16 * 1024 * 1024,
		MaxStringBytes: 32_768,
		TimeoutMs:      tMS,
	}
	specBytes, err := json.Marshal(spec)
	if err != nil {
		return "", codemode.CodeModeResult{}, durable.WrapError(durable.ErrJSON, "marshal codemode spec", err)
	}
	task.Checkpoint = specBytes

	var spawned durable.Task
	if err := e.store.Write(ctx, func(tx *durable.Tx) error {
		if _, err := tx.Conversation(conv); err != nil {
			if durable.IsKind(err, durable.ErrMissing) {
				if _, err := tx.CreateConversation(conv, ""); err != nil {
					return err
				}
			} else {
				return err
			}
		}
		var err error
		spawned, _, err = tx.CreateTask(task)
		return err
	}); err != nil {
		return "", codemode.CodeModeResult{}, err
	}
	scheduler.Wake()

	done, err := scheduler.Wait(ctx, spawned.ID, time.Duration(tMS+5000)*time.Millisecond)
	if err != nil {
		return "", codemode.CodeModeResult{}, err
	}
	if done.TerminalReason == "completed" {
		var res codemode.CodeModeResult
		if err := json.Unmarshal(done.Result, &res); err != nil {
			return "", codemode.CodeModeResult{}, durable.WrapError(durable.ErrJSON, "decode codemode result", err)
		}
		return done.ID, res, nil
	}
	msg := done.ErrorText
	if msg == "" {
		msg = fmt.Sprintf("codemode task failed (%s)", done.TerminalReason)
	}
	return "", codemode.CodeModeResult{}, durable.NewError(durable.ErrInvalid, msg)
}

func findGenerationTaskForSubmission(r *durable.Read, conv string, sub *durable.Submission) (durable.Task, error) {
	directID := "gen-" + sub.ID
	if t, err := r.Task(directID); err == nil {
		return t, nil
	}
	tasks, err := r.TasksByConversation(conv)
	if err != nil {
		return durable.Task{}, err
	}
	var best *durable.Task
	for i := range tasks {
		if tasks[i].Kind != GenerationKind {
			continue
		}
		if best == nil || tasks[i].CreatedAtMS > best.CreatedAtMS {
			t := tasks[i]
			best = &t
		}
	}
	if best == nil {
		return durable.Task{}, durable.NewError(durable.ErrMissing, directID)
	}
	return *best, nil
}

func parseCallArgs(raw string) (json.RawMessage, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return json.RawMessage("{}"), nil
	}
	if !json.Valid([]byte(trimmed)) {
		return nil, errors.New("malformed JSON arguments")
	}
	return json.RawMessage(trimmed), nil
}

type pathArgWire struct {
	Path string `json:"path"`
}

func recordToolFileOp(ops *compaction.FileOps, toolName string, args json.RawMessage) {
	var p pathArgWire
	if err := json.Unmarshal(args, &p); err != nil {
		return
	}
	path := strings.TrimSpace(p.Path)
	if path == "" {
		return
	}
	switch toolName {
	case "read", "grep", "find":
		ops.AddRead(path)
	case "write", "edit":
		ops.AddModified(path)
	}
}

// GitStatusSummary returns up to 20 lines of `git status --short` for cwd (empty if not a git repo or clean).
func GitStatusSummary(ctx context.Context, cwd string) string {
	if strings.TrimSpace(cwd) == "" {
		return ""
	}
	repo := kitcore.NewGitRepo(cwd)
	if _, err := repo.TopLevel(ctx); err != nil {
		return ""
	}
	raw, err := repo.StatusShort(ctx)
	if err != nil {
		return ""
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) <= 20 {
		return strings.Join(lines, "\n")
	}
	return fmt.Sprintf("%s\n... (%d more entries)", strings.Join(lines[:20], "\n"), len(lines)-20)
}

func runningTask(tc *durable.TaskContext, tx *durable.Tx) (durable.Task, error) {
	task, err := tx.Task(tc.Task.ID)
	if err != nil {
		return durable.Task{}, err
	}
	if task.Status != durable.TaskRunning || tc.IsCancelled() {
		return durable.Task{}, durable.NewError(durable.ErrInvalid, "phase no longer owns generation")
	}
	return task, nil
}

func checkpointTransition(task *durable.Task, tx *durable.Tx, cp *checkpoint, next string) error {
	saved := *cp
	nextCopy := next
	saved.NextPhase = &nextCopy
	encoded, err := json.Marshal(saved)
	if err != nil {
		return durable.WrapError(durable.ErrJSON, "marshal checkpoint transition", err)
	}
	task.Checkpoint = encoded
	task.RestartCount = 0
	_, err = tx.UpdateTask(*task)
	return err
}

func nextPhaseTransition(cp *checkpoint, phase string) (durable.Transition, error) {
	encoded, err := json.Marshal(cp)
	if err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal next phase checkpoint", err)
	}
	return durable.NextPhase(phase, encoded), nil
}

func sleepTransition(phase string, cp *checkpoint, signal string, untilMS *int64) (durable.Transition, error) {
	encoded, err := json.Marshal(cp)
	if err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal sleep checkpoint", err)
	}
	return durable.Sleep(phase, encoded, untilMS, signal), nil
}
