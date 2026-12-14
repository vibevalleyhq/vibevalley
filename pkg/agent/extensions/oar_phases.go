package extensions

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"vibevalley.dev/vibevalley/pkg/agent/core"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

func (o *OarExtension) phaseOpen(ctx context.Context, tc *durable.TaskContext, engine *core.Engine) (durable.Transition, error) {
	var cp oarRunCheckpoint
	if err := json.Unmarshal(tc.Task.Checkpoint, &cp); err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "decode oar checkpoint", err)
	}

	var existing *core.OarSessionState
	if err := engine.Store().Read(ctx, func(r *durable.Read) error {
		var err error
		existing, err = core.ReadDocOpt(r, core.OarSessionDoc, core.TaskScope, tc.Task.ID)
		return err
	}); err != nil {
		return durable.Transition{}, err
	}
	if existing != nil && existing.VendorSessionID != "" {
		return durable.NextPhase(OarPhaseRun, nil), nil
	}

	o.inner.pruneTerminalActive(ctx)
	o.inner.mu.Lock()
	if len(o.inner.active) >= o.inner.policy.MaxConcurrent {
		maxC := o.inner.policy.MaxConcurrent
		o.inner.mu.Unlock()
		return durable.Transition{}, durable.NewError(durable.ErrInvalid, fmt.Sprintf("max concurrent OAR sessions (%d) reached", maxC))
	}
	if cp.PermissionMode != oarcore.PermissionPlan {
		for _, rec := range o.inner.active {
			if rec.entry.CanonicalCwd == cp.CanonicalCwd && rec.entry.PermissionMode != oarcore.PermissionPlan {
				o.inner.mu.Unlock()
				return durable.Transition{}, durable.NewError(durable.ErrInvalid, fmt.Sprintf("concurrent mutating OAR session already active on `%s`", cp.CanonicalCwd))
			}
		}
	}
	o.inner.mu.Unlock()

	runtime, err := o.inner.registry.Require(cp.Runtime)
	if err != nil {
		return durable.Transition{}, durable.NewError(durable.ErrInvalid, err.Error())
	}
	session, err := runtime.Open(ctx, sessionOptions(&cp, cp.Resume))
	if err != nil {
		return durable.Transition{}, durable.NewError(durable.ErrInvalid, err.Error())
	}

	if tc.IsCancelled() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		abortAndDispose(cleanupCtx, session, tc.Task.ID, "phase_open_cancelled")
		cancel()
		return durable.Fail("aborted"), nil
	}

	vendorSessionID := resolveSessionID(session)
	state := core.OarSessionState{
		RuntimeID:       cp.Runtime,
		VendorSessionID: vendorSessionID,
		Cwd:             cp.Cwd,
		PermissionMode:  permissionModeStr(cp.PermissionMode),
		Status:          "opened",
	}
	if err := persistOarDoc(ctx, engine, tc.Task.ID, &state); err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		abortAndDispose(cleanupCtx, session, tc.Task.ID, "phase_open_persist_failed")
		cancel()
		return durable.Transition{}, err
	}

	if tc.IsCancelled() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		abortAndDispose(cleanupCtx, session, tc.Task.ID, "phase_open_post_persist_cancelled")
		cancel()
		return durable.Fail("aborted"), nil
	}

	o.inner.mu.Lock()
	o.inner.active[tc.Task.ID] = activeOarRecord{
		store: engine.Store(),
		entry: ActiveOarSession{
			TaskID:          tc.Task.ID,
			ConversationID:  cp.ParentConvID,
			RuntimeID:       cp.Runtime,
			VendorSessionID: vendorSessionID,
			Cwd:             cp.Cwd,
			CanonicalCwd:    cp.CanonicalCwd,
			PermissionMode:  cp.PermissionMode,
			Session:         session,
		},
	}
	o.inner.mu.Unlock()

	childConvLabel := "oar:" + vendorSessionID
	label := cp.Runtime
	if cp.Label != nil && *cp.Label != "" {
		label = *cp.Label
	}
	engine.Emit(cp.ParentConvID, cp.ParentToolTaskID, core.AgentEvent{
		Kind:                 core.EventSubagentSpawned,
		ParentConversationID: cp.ParentConvID,
		ChildConversationID:  childConvLabel,
		TaskID:               tc.Task.ID,
		Label:                label,
		Brief:                cp.Prompt,
	})
	engine.Emit(cp.ParentConvID, cp.ParentToolTaskID, core.AgentEvent{
		Kind:                core.EventSubagentStatusChanged,
		ChildConversationID: childConvLabel,
		TaskID:              tc.Task.ID,
		Status:              "running",
		Message:             "",
	})

	return durable.NextPhase(OarPhaseRun, nil), nil
}

type oarInterruptedResult struct {
	Interrupted     bool    `json:"interrupted"`
	RuntimeID       string  `json:"runtimeId"`
	VendorSessionID string  `json:"vendorSessionId"`
	Cwd             string  `json:"cwd"`
	GitStatus       *string `json:"gitStatus"`
}

type oarCompletedResult struct {
	Interrupted     bool               `json:"interrupted"`
	RuntimeID       string             `json:"runtimeId"`
	VendorSessionID string             `json:"vendorSessionId"`
	StopReason      oarcore.StopReason `json:"stopReason"`
	Output          string             `json:"output"`
	Usage           oarcore.Usage      `json:"usage"`
	Error           *string            `json:"error"`
}

func (o *OarExtension) completeInterruptedRun(
	ctx context.Context,
	tc *durable.TaskContext,
	engine *core.Engine,
	cp *oarRunCheckpoint,
	doc *core.OarSessionState,
	childConvLabel string,
) (durable.Transition, error) {
	o.inner.mu.Lock()
	removed, hadActive := o.inner.active[tc.Task.ID]
	delete(o.inner.active, tc.Task.ID)
	o.inner.mu.Unlock()
	if hadActive {
		removed.entry.Session.Dispose(ctx)
	}

	gitSummary := core.GitStatusSummary(ctx, doc.Cwd)
	var gitStatusPtr *string
	if gitSummary != "" {
		gitStatusPtr = &gitSummary
	}
	doc.Status = "interrupted"
	if err := persistOarDoc(ctx, engine, tc.Task.ID, doc); err != nil {
		return durable.Transition{}, err
	}
	engine.Emit(cp.ParentConvID, cp.ParentToolTaskID, core.AgentEvent{
		Kind:                core.EventSubagentStatusChanged,
		ChildConversationID: childConvLabel,
		TaskID:              tc.Task.ID,
		Status:              "interrupted",
		Message:             gitSummary,
	})
	resultBytes, err := json.Marshal(oarInterruptedResult{
		Interrupted:     true,
		RuntimeID:       doc.RuntimeID,
		VendorSessionID: doc.VendorSessionID,
		Cwd:             doc.Cwd,
		GitStatus:       gitStatusPtr,
	})
	if err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal interrupted oar result", err)
	}
	if _, err := tc.Memo(ctx, "turnResult", func(context.Context) (json.RawMessage, error) {
		return resultBytes, nil
	}); err != nil {
		return durable.Transition{}, err
	}
	return durable.Complete(resultBytes), nil
}

func (o *OarExtension) acquireOrReopenSession(
	ctx context.Context,
	tc *durable.TaskContext,
	engine *core.Engine,
	cp *oarRunCheckpoint,
	doc *core.OarSessionState,
) (oarcore.Session, error) {
	o.inner.mu.Lock()
	if rec, ok := o.inner.active[tc.Task.ID]; ok {
		sess := rec.entry.Session
		o.inner.mu.Unlock()
		return sess, nil
	}
	o.inner.mu.Unlock()

	runtime, err := o.inner.registry.Require(cp.Runtime)
	if err != nil {
		return nil, durable.NewError(durable.ErrInvalid, err.Error())
	}
	resume := cp.Resume
	if runtime.Capabilities().Resume && doc.VendorSessionID != "" {
		vid := doc.VendorSessionID
		resume = &vid
	}
	reopened, err := runtime.Open(ctx, sessionOptions(cp, resume))
	if err != nil {
		return nil, durable.NewError(durable.ErrInvalid, err.Error())
	}
	newVID := resolveSessionID(reopened)
	if newVID != "" && doc.VendorSessionID != newVID {
		doc.VendorSessionID = newVID
		if err := persistOarDoc(ctx, engine, tc.Task.ID, doc); err != nil {
			reopened.Dispose(ctx)
			return nil, err
		}
	}
	o.inner.mu.Lock()
	o.inner.active[tc.Task.ID] = activeOarRecord{
		store: engine.Store(),
		entry: ActiveOarSession{
			TaskID:          tc.Task.ID,
			ConversationID:  cp.ParentConvID,
			RuntimeID:       cp.Runtime,
			VendorSessionID: doc.VendorSessionID,
			Cwd:             cp.Cwd,
			CanonicalCwd:    cp.CanonicalCwd,
			PermissionMode:  cp.PermissionMode,
			Session:         reopened,
		},
	}
	o.inner.mu.Unlock()
	return reopened, nil
}

func (o *OarExtension) abortActiveRun(
	ctx context.Context,
	tc *durable.TaskContext,
	engine *core.Engine,
	cp *oarRunCheckpoint,
	session oarcore.Session,
	doc *core.OarSessionState,
	childConvLabel string,
) durable.Transition {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	abortAndDispose(cleanupCtx, session, tc.Task.ID, "phase_run_cancelled")
	doc.Status = "aborted"
	persistOarDocBestEffort(cleanupCtx, engine, tc.Task.ID, doc, "aborted")
	engine.Emit(cp.ParentConvID, cp.ParentToolTaskID, core.AgentEvent{
		Kind:                core.EventSubagentStatusChanged,
		ChildConversationID: childConvLabel,
		TaskID:              tc.Task.ID,
		Status:              "aborted",
		Message:             "",
	})
	return durable.Fail("aborted")
}

func (o *OarExtension) failSessionRun(
	ctx context.Context,
	tc *durable.TaskContext,
	engine *core.Engine,
	session oarcore.Session,
	doc *core.OarSessionState,
	errMsg string,
	phase string,
) (durable.Transition, error) {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	session.Dispose(cleanupCtx)
	doc.Status = "errored"
	persistOarDocBestEffort(cleanupCtx, engine, tc.Task.ID, doc, phase)
	return durable.Transition{}, durable.NewError(durable.ErrInvalid, errMsg)
}

func (o *OarExtension) finishTurnRun(
	ctx context.Context,
	tc *durable.TaskContext,
	engine *core.Engine,
	cp *oarRunCheckpoint,
	session oarcore.Session,
	doc *core.OarSessionState,
	childConvLabel string,
	reason oarcore.StopReason,
	usage oarcore.Usage,
	output string,
	lastError *string,
) (durable.Transition, error) {
	session.Dispose(ctx)
	status := "errored"
	switch reason {
	case oarcore.StopCompleted:
		status = "completed"
	case oarcore.StopAborted:
		status = "aborted"
	case oarcore.StopMaxTurns, oarcore.StopError:
		status = "errored"
	}
	doc.Status = status

	var inTok, outTok int64
	if usage.InputTokens != nil {
		inTok = int64(*usage.InputTokens)
	}
	if usage.OutputTokens != nil {
		outTok = int64(*usage.OutputTokens)
	}
	var costMicros *int64
	if usage.CostUSD != nil {
		c := int64(math.Round(*usage.CostUSD * 1_000_000.0))
		costMicros = &c
	}
	totals := core.UsageTotals{
		InputTokens:  inTok,
		OutputTokens: outTok,
		CostMicros:   costMicros,
	}

	docWrite := *doc
	if err := engine.Store().Write(ctx, func(tx *durable.Tx) error {
		if err := totals.RecordTask(tx, tc.Task.ID); err != nil {
			return err
		}
		_, err := core.WriteDoc(tx, core.OarSessionDoc, core.TaskScope, tc.Task.ID, &docWrite)
		return err
	}); err != nil {
		return durable.Transition{}, err
	}

	resultBytes, err := json.Marshal(oarCompletedResult{
		Interrupted:     false,
		RuntimeID:       doc.RuntimeID,
		VendorSessionID: doc.VendorSessionID,
		StopReason:      reason,
		Output:          output,
		Usage:           usage,
		Error:           lastError,
	})
	if err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal completed oar result", err)
	}
	if _, err := tc.Memo(ctx, "turnResult", func(context.Context) (json.RawMessage, error) {
		return resultBytes, nil
	}); err != nil {
		return durable.Transition{}, err
	}
	engine.Emit(cp.ParentConvID, cp.ParentToolTaskID, core.AgentEvent{
		Kind:                core.EventSubagentStatusChanged,
		ChildConversationID: childConvLabel,
		TaskID:              tc.Task.ID,
		Status:              status,
		Message:             output,
	})
	return durable.Complete(resultBytes), nil
}

func (o *OarExtension) phaseRun(ctx context.Context, tc *durable.TaskContext, engine *core.Engine) (durable.Transition, error) {
	if saved, ok := lookupMemoKey(tc.Task.Memo, "turnResult"); ok {
		o.inner.mu.Lock()
		delete(o.inner.active, tc.Task.ID)
		o.inner.mu.Unlock()
		return durable.Complete(saved), nil
	}

	var cp oarRunCheckpoint
	if err := json.Unmarshal(tc.Task.Checkpoint, &cp); err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "decode oar run checkpoint", err)
	}

	var doc core.OarSessionState
	if err := engine.Store().Read(ctx, func(r *durable.Read) error {
		var err error
		doc, err = core.ReadDoc(r, core.OarSessionDoc, core.TaskScope, tc.Task.ID)
		return err
	}); err != nil {
		return durable.Transition{}, err
	}
	if doc.RuntimeID == "" {
		doc.RuntimeID = cp.Runtime
		doc.Cwd = cp.Cwd
		doc.PermissionMode = permissionModeStr(cp.PermissionMode)
	}
	childConvLabel := "oar:" + doc.VendorSessionID

	if lookupMemoBool(tc.Task.Memo, "turnStarted") {
		return o.completeInterruptedRun(ctx, tc, engine, &cp, &doc, childConvLabel)
	}
	if tc.IsCancelled() {
		o.inner.mu.Lock()
		delete(o.inner.active, tc.Task.ID)
		o.inner.mu.Unlock()
		return durable.Fail("aborted"), nil
	}

	session, err := o.acquireOrReopenSession(ctx, tc, engine, &cp, &doc)
	if err != nil {
		return durable.Transition{}, err
	}
	defer func() {
		o.inner.mu.Lock()
		delete(o.inner.active, tc.Task.ID)
		o.inner.mu.Unlock()
	}()

	events := session.Events()
	if _, err := tc.Memo(ctx, "turnStarted", func(context.Context) (json.RawMessage, error) {
		return json.RawMessage("true"), nil
	}); err != nil {
		return durable.Transition{}, err
	}

	if err := session.Prompt(tc.Context(), []oarcore.ContentBlock{oarcore.TextBlock(cp.Prompt)}); err != nil {
		return o.failSessionRun(ctx, tc, engine, session, &doc, fmt.Sprintf("OAR prompt failed: %v", err), "prompt_failed")
	}

	var output strings.Builder
	var lastError *string
	cancelDone := tc.Context().Done()

	for {
		if tc.IsCancelled() {
			return o.abortActiveRun(ctx, tc, engine, &cp, session, &doc, childConvLabel), nil
		}

		select {
		case <-cancelDone:
			return o.abortActiveRun(ctx, tc, engine, &cp, session, &doc, childConvLabel), nil
		case ev, ok := <-events:
			if !ok {
				errMsg := "OAR event stream closed unexpectedly"
				if lastError != nil {
					errMsg = *lastError
				}
				return o.failSessionRun(ctx, tc, engine, session, &doc, errMsg, "stream_closed")
			}

			switch ev.Kind.Type {
			case oarcore.EventTextDelta:
				output.WriteString(ev.Kind.Text)
				engine.Emit(cp.ParentConvID, cp.ParentToolTaskID, core.AgentEvent{
					Kind: core.EventToolUpdate,
					ID:   cp.CallID,
					Name: "oar_run",
					Text: ev.Kind.Text,
				})

			case oarcore.EventToolCallStarted:
				engine.Emit(cp.ParentConvID, cp.ParentToolTaskID, core.AgentEvent{
					Kind:                core.EventSubagentStatusChanged,
					ChildConversationID: childConvLabel,
					TaskID:              tc.Task.ID,
					Status:              "running",
					Message:             "calling " + ev.Kind.Name,
				})

			case oarcore.EventPermissionRequested:
				decision := decideHeadlessPermission(cp.PermissionMode, ev.Kind.Tool, ev.Kind.Input)
				if err := session.RespondPermission(tc.Context(), ev.Kind.RequestID, decision); err != nil {
					slog.Warn("agent.oar failed to respond to permission request",
						slog.String("task_id", tc.Task.ID),
						slog.String("request_id", ev.Kind.RequestID),
						slog.String("error", err.Error()),
					)
				}

			case oarcore.EventPlanProposed:
				decision := decideHeadlessPermission(cp.PermissionMode, "ExitPlanMode", json.RawMessage("null"))
				if err := session.RespondPermission(tc.Context(), ev.Kind.RequestID, decision); err != nil {
					slog.Warn("agent.oar failed to respond to plan proposal",
						slog.String("task_id", tc.Task.ID),
						slog.String("request_id", ev.Kind.RequestID),
						slog.String("error", err.Error()),
					)
				}

			case oarcore.EventError:
				msg := ev.Kind.Message
				lastError = &msg

			case oarcore.EventTurnFinished:
				return o.finishTurnRun(
					ctx,
					tc,
					engine,
					&cp,
					session,
					&doc,
					childConvLabel,
					ev.Kind.Reason,
					ev.Kind.Usage,
					output.String(),
					lastError,
				)

			case oarcore.EventSessionEnded:
				errMsg := "OAR session ended before TurnFinished"
				if lastError != nil {
					errMsg = *lastError
				}
				return o.failSessionRun(ctx, tc, engine, session, &doc, errMsg, "session_ended")
			}
		}
	}
}

func abortAndDispose(ctx context.Context, session oarcore.Session, taskID, reason string) {
	if err := session.Abort(ctx); err != nil {
		slog.Debug("agent.oar session abort returned error before dispose",
			slog.String("task_id", taskID),
			slog.String("reason", reason),
			slog.String("error", err.Error()),
		)
	}
	session.Dispose(ctx)
}

func persistOarDoc(ctx context.Context, engine *core.Engine, taskID string, doc *core.OarSessionState) error {
	docWrite := *doc
	return engine.Store().Write(ctx, func(tx *durable.Tx) error {
		_, err := core.WriteDoc(tx, core.OarSessionDoc, core.TaskScope, taskID, &docWrite)
		return err
	})
}

func persistOarDocBestEffort(ctx context.Context, engine *core.Engine, taskID string, doc *core.OarSessionState, phase string) {
	if err := persistOarDoc(ctx, engine, taskID, doc); err != nil {
		slog.Warn("agent.oar failed to persist session state",
			slog.String("task_id", taskID),
			slog.String("phase", phase),
			slog.String("error", err.Error()),
		)
	}
}

func findActiveSession(inner *oarInner, target string) (ActiveOarSession, bool) {
	inner.mu.Lock()
	defer inner.mu.Unlock()
	if rec, ok := inner.active[target]; ok {
		return rec.entry, true
	}
	for _, rec := range inner.active {
		if rec.entry.VendorSessionID == target {
			return rec.entry, true
		}
	}
	return ActiveOarSession{}, false
}

func removeActiveSession(inner *oarInner, target string) (ActiveOarSession, bool) {
	inner.mu.Lock()
	defer inner.mu.Unlock()
	if rec, ok := inner.active[target]; ok {
		delete(inner.active, target)
		return rec.entry, true
	}
	for id, rec := range inner.active {
		if rec.entry.VendorSessionID == target {
			delete(inner.active, id)
			return rec.entry, true
		}
	}
	return ActiveOarSession{}, false
}

func resolveSessionID(session oarcore.Session) string {
	if direct := session.ID(); direct != "" {
		return direct
	}
	history := session.EventsWithHistory()
	for {
		select {
		case ev, ok := <-history:
			if !ok {
				return ""
			}
			if ev.Kind.Type == oarcore.EventSessionStarted && ev.Kind.SessionID != "" {
				return ev.Kind.SessionID
			}
		default:
			return ""
		}
	}
}

func sessionOptions(cp *oarRunCheckpoint, resume *string) oarcore.SessionOptions {
	return oarcore.SessionOptions{
		Cwd:            cp.Cwd,
		Model:          cp.Model,
		Effort:         cp.Effort,
		PermissionMode: cp.PermissionMode,
		Resume:         resume,
		Env: []oarcore.EnvVar{
			{Key: oarDepthEnv, Value: strconv.FormatUint(uint64(cp.Depth+1), 10)},
		},
	}
}

func runtimeAllowed(policy OarPolicy, runtimeID string) bool {
	if policy.AllowedRuntimes == nil {
		return true
	}
	return slices.Contains(policy.AllowedRuntimes, runtimeID)
}

func parsePermissionMode(raw string) (oarcore.PermissionMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "plan":
		return oarcore.PermissionPlan, nil
	case "ask":
		return oarcore.PermissionAsk, nil
	case "accept_edits", "acceptedits":
		return oarcore.PermissionAcceptEdits, nil
	case "bypass":
		return oarcore.PermissionBypass, nil
	default:
		return "", fmt.Errorf("invalid permission_mode `%s`: expected plan, ask, accept_edits, or bypass", strings.ToLower(strings.TrimSpace(raw)))
	}
}

func permissionModeStr(mode oarcore.PermissionMode) string {
	switch mode {
	case oarcore.PermissionPlan:
		return "plan"
	case oarcore.PermissionAsk:
		return "ask"
	case oarcore.PermissionAcceptEdits:
		return "accept_edits"
	case oarcore.PermissionBypass:
		return "bypass"
	default:
		return "plan"
	}
}

//go:fix inline
func strPtr(s string) *string { return new(s) }

func decideHeadlessPermission(mode oarcore.PermissionMode, tool string, input json.RawMessage) oarcore.PermissionDecision {
	action := oarcore.ClassifyToolAction(tool, input)
	switch mode {
	case oarcore.PermissionBypass:
		return oarcore.AllowAlways()
	case oarcore.PermissionPlan:
		switch action {
		case oarcore.ToolActionReadFile, oarcore.ToolActionSearch, oarcore.ToolActionWait:
			return oarcore.AllowOnce()
		default:
			return oarcore.Deny(new("denied non-readonly tool in Plan mode"))
		}
	case oarcore.PermissionAcceptEdits:
		switch action {
		case oarcore.ToolActionReadFile, oarcore.ToolActionSearch, oarcore.ToolActionEditFile, oarcore.ToolActionWait:
			return oarcore.AllowOnce()
		default:
			return oarcore.Deny(new("denied non-edit command in AcceptEdits mode"))
		}
	case oarcore.PermissionAsk:
		switch action {
		case oarcore.ToolActionReadFile, oarcore.ToolActionSearch, oarcore.ToolActionWait:
			return oarcore.AllowOnce()
		default:
			return oarcore.Deny(new("permission confirmation unavailable in headless oar_run"))
		}
	default:
		return oarcore.Deny(new("permission confirmation unavailable in headless oar_run"))
	}
}

func computeOarDepth(ctx context.Context, store *durable.Store, startTaskID string) (uint32, error) {
	var envDepth uint32
	if raw := os.Getenv(oarDepthEnv); raw != "" {
		if parsed, err := strconv.ParseUint(raw, 10, 32); err == nil {
			envDepth = uint32(parsed)
		}
	}

	var sqlDepth uint32
	if err := store.Read(ctx, func(r *durable.Read) error {
		seen := make(map[string]struct{})
		cur := startTaskID
		for range 32 {
			if cur == "" {
				break
			}
			if _, dup := seen[cur]; dup {
				break
			}
			seen[cur] = struct{}{}

			task, err := r.Task(cur)
			if err != nil {
				break
			}
			if task.Kind == OarTaskKind {
				if sqlDepth < math.MaxUint32 {
					sqlDepth++
				}
			}
			if task.OwnerTaskID != "" {
				cur = task.OwnerTaskID
				continue
			}
			conv, err := r.Conversation(task.ConversationID)
			if err == nil && conv.OwnerTaskID != "" {
				cur = conv.OwnerTaskID
				continue
			}
			break
		}
		return nil
	}); err != nil {
		return 0, err
	}

	if envDepth > sqlDepth {
		return envDepth, nil
	}
	return sqlDepth, nil
}

func lookupMemoKey(memo json.RawMessage, key string) (json.RawMessage, bool) {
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

func lookupMemoBool(memo json.RawMessage, key string) bool {
	raw, ok := lookupMemoKey(memo, key)
	if !ok {
		return false
	}
	var b bool
	return json.Unmarshal(raw, &b) == nil && b
}
