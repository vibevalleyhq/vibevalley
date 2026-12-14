// Package runtime implements the built-in `vivian` OAR runtime backed by
// VibeValley's durable execution harness and extension system.
package runtime

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/core"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	"vibevalley.dev/vibevalley/pkg/agent/extensions"
	"vibevalley.dev/vibevalley/pkg/agent/extensions/vivianplugin"
	"vibevalley.dev/vibevalley/pkg/agent/harness"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

type trackedToolCall struct {
	name  string
	input json.RawMessage
}

type pathInputProbe struct {
	Path string `json:"path"`
}

type workerCheckpointProbe struct {
	Prompt     string `json:"prompt"`
	Submission string `json:"submission"`
}

type completedTaskResult struct {
	Usage                ai.Usage            `json:"usage"`
	MaxIterationsReached bool                `json:"maxIterationsReached"`
	RubricVerdict        *core.RubricVerdict `json:"rubricVerdict"`
}

type settleFailurePayload struct {
	Reason string `json:"reason"`
	Error  string `json:"error"`
}

type workerDriver struct {
	oarcore.BaseDriver

	execution    *harness.SharedExecution
	conversation string
	brain        *core.Brain
	core         *oarcore.SessionCore

	activeMu sync.Mutex
	activeID string

	cancelCtx context.Context
	cancel    context.CancelFunc
}

func openWorkerDriver(
	ctx context.Context,
	execution *harness.SharedExecution,
	sessionID string,
	brain *core.Brain,
	sc *oarcore.SessionCore,
	cwd string,
	permMode oarcore.PermissionMode,
	caps oarcore.Capabilities,
) (oarcore.Session, error) {
	conversation := harness.WorkerConversation(sessionID)

	var cmdMu sync.Mutex
	commands := make(map[string]trackedToolCall)

	observer := func(event core.AgentEvent) {
		switch event.Kind {
		case core.EventTextDelta:
			sc.EmitRoot(oarcore.EventKind{Type: oarcore.EventTextDelta, Text: event.Delta})
		case core.EventReasoningDelta:
			sc.EmitRoot(oarcore.EventKind{Type: oarcore.EventThinkingDelta, Text: event.Delta})
		case core.EventToolStart:
			displayName, displayInput := unwrapGatewayToolEvent(event.Name, decodeOrQuoteJSON(event.Arguments))
			cmdMu.Lock()
			commands[event.ID] = trackedToolCall{name: displayName, input: displayInput}
			cmdMu.Unlock()
			sc.EmitRoot(oarcore.EventKind{
				Type:  oarcore.EventToolCallStarted,
				ID:    event.ID,
				Name:  displayName,
				Input: displayInput,
			})
		case core.EventToolEnd:
			ok := !event.Output.IsError
			outText := event.Output.Text
			sc.EmitRoot(oarcore.EventKind{
				Type:   oarcore.EventToolCallFinished,
				ID:     event.ID,
				OK:     ok,
				Output: outText,
			})
			cmdMu.Lock()
			tracked, found := commands[event.ID]
			delete(commands, event.ID)
			cmdMu.Unlock()
			if found && ok && (tracked.name == "write" || tracked.name == "edit") {
				var probe pathInputProbe
				if err := json.Unmarshal(tracked.input, &probe); err == nil && probe.Path != "" {
					change := oarcore.FileModified
					if tracked.name == "write" {
						change = oarcore.FileCreated
					}
					sc.EmitRoot(oarcore.EventKind{
						Type:   oarcore.EventFileChanged,
						Path:   filepath.Join(cwd, probe.Path),
						Change: change,
					})
				}
			}
		case core.EventPermissionRequested:
			displayTool, displayInput := unwrapGatewayToolEvent(event.ToolName, decodeOrQuoteJSON(event.Arguments))
			sc.EmitRoot(oarcore.EventKind{
				Type:      oarcore.EventPermissionRequested,
				RequestID: event.ToolCallID,
				Tool:      displayTool,
				Input:     displayInput,
				Summary:   event.Reason,
			})
		case core.EventSubagentSpawned:
			var taskPtr, namePtr *string
			if event.Brief != "" {
				v := event.Brief
				taskPtr = &v
			}
			if event.Label != "" {
				v := event.Label
				namePtr = &v
			}
			sc.EmitRoot(oarcore.EventKind{
				Type:           oarcore.EventSubagentSpawned,
				ParentThreadID: event.ParentConversationID,
				ThreadID:       event.ChildConversationID,
				Task:           taskPtr,
				AgentName:      namePtr,
			})
		case core.EventSubagentStatusChanged:
			var turnPtr, msgPtr *string
			if event.TaskID != "" {
				v := event.TaskID
				turnPtr = &v
			}
			if event.Message != "" {
				v := event.Message
				msgPtr = &v
			}
			sc.EmitRoot(oarcore.EventKind{
				Type:       oarcore.EventSubagentStatusChanged,
				ThreadID:   event.ChildConversationID,
				TurnIDOpt:  turnPtr,
				Status:     mapSubagentStatus(event.Status),
				MessageOpt: msgPtr,
			})
		case core.EventError:
			var code *oarcore.ErrorCode
			if event.Code != nil {
				c := *event.Code
				code = &c
			}
			sc.EmitRoot(oarcore.EventKind{
				Type:    oarcore.EventError,
				Message: event.Message,
				Code:    code,
			})
		}
	}

	if err := execution.Store().Write(ctx, func(tx *durable.Tx) error {
		if _, err := tx.Conversation(conversation); err != nil {
			if durable.IsKind(err, durable.ErrMissing) {
				if _, err := tx.CreateConversation(conversation, brain.Model); err != nil {
					return err
				}
			} else {
				return err
			}
		}
		state := core.OarSessionState{
			RuntimeID:       ID,
			VendorSessionID: sessionID,
			Cwd:             cwd,
			PermissionMode:  permissionModeStr(permMode.Effective()),
			Status:          "open",
		}
		_, err := core.WriteDoc(tx, core.OarSessionDoc, core.ConversationScope, conversation, &state)
		return err
	}); err != nil {
		return nil, failedStoreErr(err)
	}

	var unfinished *durable.Task
	var pendingApprovals []core.PendingApproval
	if err := execution.Store().Read(ctx, func(r *durable.Read) error {
		tasks, err := r.TasksByConversation(conversation)
		if err != nil {
			return err
		}
		for i := range tasks {
			if tasks[i].Kind == core.GenerationKind && tasks[i].Status != durable.TaskTerminal {
				cp := tasks[i]
				unfinished = &cp
				break
			}
		}
		gov, err := core.ReadDocOpt(r, core.GovernanceDoc, core.ConversationScope, conversation)
		if err != nil {
			return err
		}
		if gov != nil {
			for _, p := range gov.PendingPermissions {
				pendingApprovals = append(pendingApprovals, p)
			}
		}
		return nil
	}); err != nil {
		return nil, failedStoreErr(err)
	}

	// Register the resumed turn in SessionCore before AttachWorker wakes any sleeping task
	// so resumed stream/permission events strictly follow TurnStarted.
	if unfinished != nil {
		var probe workerCheckpointProbe
		_ = json.Unmarshal(unfinished.Checkpoint, &probe)
		if err := sc.BeginTurn(probe.Prompt); err != nil {
			return nil, err
		}
		for _, pending := range pendingApprovals {
			sc.EmitRoot(oarcore.EventKind{
				Type:      oarcore.EventPermissionRequested,
				RequestID: pending.ToolCallID,
				Tool:      pending.ToolName,
				Input:     pending.ArgsJSON,
				Summary:   pending.Evaluation.Reason,
			})
		}
	}

	if err := execution.Harness.AttachWorker(ctx, conversation, brain, observer); err != nil {
		return nil, failedStoreErr(err)
	}

	cancelCtx, cancel := context.WithCancel(context.Background())
	driver := &workerDriver{
		execution:    execution,
		conversation: conversation,
		brain:        brain,
		core:         sc,
		cancelCtx:    cancelCtx,
		cancel:       cancel,
	}
	if unfinished != nil {
		driver.follow(*unfinished)
	}
	return oarcore.NewCoreSession(sc, driver, caps), nil
}

func (d *workerDriver) follow(task durable.Task) {
	d.activeMu.Lock()
	d.activeID = task.ID
	d.activeMu.Unlock()

	shared := d.execution
	sc := d.core
	model := d.brain.Model
	followCtx := d.cancelCtx

	sc.Tasks().Go("agent.worker.follow", func(runCtx context.Context) {
		waitCtx, cancelWait := context.WithCancel(followCtx)
		stop := context.AfterFunc(runCtx, cancelWait)
		defer func() {
			stop()
			cancelWait()
		}()

		done, err := shared.Scheduler.WaitUntilDone(waitCtx, task.ID)

		d.activeMu.Lock()
		if d.activeID != task.ID {
			d.activeMu.Unlock()
			return
		}
		d.activeID = ""
		d.activeMu.Unlock()

		if err != nil {
			if durable.IsKind(err, durable.ErrClosed) || followCtx.Err() != nil {
				return
			}
			var code *oarcore.ErrorCode
			if durable.IsKind(err, durable.ErrMissingApiKey) {
				c := oarcore.ErrorCodeMissingApiKey
				code = &c
			}
			sc.EmitRoot(oarcore.EventKind{
				Type:    oarcore.EventError,
				Message: err.Error(),
				Code:    code,
			})
			sc.EmitRoot(oarcore.EventKind{
				Type:   oarcore.EventTurnFinished,
				Reason: oarcore.StopError,
			})
			return
		}

		if done.TerminalReason == "completed" {
			var res completedTaskResult
			_ = json.Unmarshal(done.Result, &res)
			reason := oarcore.StopCompleted
			if res.MaxIterationsReached {
				var summary, unmet string
				if res.RubricVerdict != nil {
					summary = res.RubricVerdict.Summary
					unmet = strings.Join(res.RubricVerdict.UnmetItems, ", ")
				}
				msg := summary
				if unmet != "" {
					if msg != "" {
						msg += ": "
					}
					msg += unmet
				}
				sc.EmitRoot(oarcore.EventKind{
					Type:    oarcore.EventError,
					Message: msg,
				})
				reason = oarcore.StopMaxTurns
			}
			inTok := res.Usage.Input
			outTok := res.Usage.Output
			var costPtr *float64
			if price, ok := ai.ModelPrice(model); ok {
				usd := ai.ChargeUSD(price, res.Usage)
				costPtr = &usd
			}
			sc.EmitRoot(oarcore.EventKind{
				Type:   oarcore.EventTurnFinished,
				Reason: reason,
				Usage: oarcore.Usage{
					InputTokens:  &inTok,
					OutputTokens: &outTok,
					CostUSD:      costPtr,
				},
			})
			return
		}

		if done.ErrorText != "" {
			sc.EmitRoot(oarcore.EventKind{
				Type:    oarcore.EventError,
				Message: done.ErrorText,
			})
		}
		var probe workerCheckpointProbe
		if err := json.Unmarshal(task.Checkpoint, &probe); err == nil && probe.Submission != "" {
			raw, _ := json.Marshal(settleFailurePayload{
				Reason: done.TerminalReason,
				Error:  done.ErrorText,
			})
			_ = shared.Store().Write(context.Background(), func(tx *durable.Tx) error {
				_, err := tx.Settle(probe.Submission, durable.SubmissionUnanswered, raw)
				return err
			})
		}
		stopReason := oarcore.StopError
		if done.TerminalReason == "aborted" {
			stopReason = oarcore.StopAborted
		}
		sc.EmitRoot(oarcore.EventKind{
			Type:   oarcore.EventTurnFinished,
			Reason: stopReason,
		})
	})
}

func (d *workerDriver) StartTurn(ctx context.Context, content []oarcore.ContentBlock) error {
	prompt := oarcore.RenderText(content)
	span := d.core.SpanID()
	key := span
	if !strings.HasPrefix(key, "work:") {
		key = kitcore.NewID()
	}
	_, task, _, err := d.execution.Harness.Submit(ctx, core.Request{
		Conversation: d.conversation,
		Provider:     d.brain.Model,
		RequestID:    key,
		Prompt:       prompt,
		Source:       "agent",
		System:       d.brain.System,
		WhenBusy:     core.WhenBusyReject,
	})
	if err != nil {
		return failedStoreErr(err)
	}
	d.follow(task)
	return nil
}

func (d *workerDriver) Steer(ctx context.Context, content []oarcore.ContentBlock) error {
	prompt := oarcore.RenderText(content)
	key := kitcore.NewID()
	if err := d.execution.Store().Write(ctx, func(tx *durable.Tx) error {
		_, _, err := core.SubmitSteer(tx, d.conversation, key, prompt)
		return err
	}); err != nil {
		return failedStoreErr(err)
	}
	return nil
}

func (d *workerDriver) Abort(ctx context.Context) error {
	d.activeMu.Lock()
	activeID := d.activeID
	d.activeMu.Unlock()
	if activeID != "" {
		if err := d.execution.Scheduler.Abort(ctx, activeID); err != nil {
			return failedStoreErr(err)
		}
	}
	return nil
}

func (d *workerDriver) Compact(ctx context.Context) error {
	_, err := d.execution.Harness.Engine().CompactManual(ctx, d.conversation, d.brain.Model)
	if err != nil {
		if durable.IsKind(err, durable.ErrInvalid) {
			return oarcore.RejectedError("busy: " + err.Error())
		}
		return failedStoreErr(err)
	}
	return nil
}

func (d *workerDriver) RespondPermission(ctx context.Context, requestID string, decision oarcore.PermissionDecision) error {
	var taskID string
	if err := d.execution.Store().Read(ctx, func(r *durable.Read) error {
		gov, err := core.ReadDocOpt(r, core.GovernanceDoc, core.ConversationScope, d.conversation)
		if err != nil {
			return err
		}
		if gov != nil {
			for _, p := range gov.PendingPermissions {
				if p.ToolCallID == requestID {
					taskID = p.TaskID
					break
				}
			}
		}
		return nil
	}); err != nil {
		return failedStoreErr(err)
	}
	if taskID == "" {
		d.activeMu.Lock()
		taskID = d.activeID
		d.activeMu.Unlock()
	}
	if taskID == "" {
		return oarcore.RejectedError("unknown_request: " + requestID)
	}
	approved := decision.Kind == oarcore.DecisionAllowOnce || decision.Kind == oarcore.DecisionAllowAlways
	var reason string
	if decision.Kind == oarcore.DecisionDeny && decision.Message != nil {
		reason = *decision.Message
	}
	if err := extensions.Resolve(ctx, d.execution.Store(), d.execution.Scheduler, d.conversation, taskID, extensions.Decision{
		ToolCallID: requestID,
		Approved:   approved,
		Reason:     reason,
	}); err != nil {
		return failedStoreErr(err)
	}
	return nil
}

func (d *workerDriver) Dispose(ctx context.Context) {
	_ = d.Abort(ctx)
	d.cancel()
	d.execution.Workers().Detach(d.conversation)
}

func (d *workerDriver) SignalDispose() {
	d.cancel()
	d.execution.Workers().Detach(d.conversation)
	d.activeMu.Lock()
	activeID := d.activeID
	d.activeMu.Unlock()
	if activeID != "" {
		sched := d.execution.Scheduler
		d.core.Tasks().Go("agent.worker.abort", func(runCtx context.Context) {
			_ = sched.Abort(runCtx, activeID)
		})
	}
}

func decodeOrQuoteJSON(raw string) json.RawMessage {
	if json.Valid([]byte(raw)) {
		return json.RawMessage(raw)
	}
	quoted, _ := json.Marshal(raw)
	return quoted
}

func permissionModeStr(mode oarcore.PermissionMode) string {
	switch mode {
	case oarcore.PermissionAsk:
		return "ask"
	case oarcore.PermissionAcceptEdits:
		return "accept_edits"
	case oarcore.PermissionBypass:
		return "bypass"
	case oarcore.PermissionPlan:
		return "plan"
	default:
		return "ask"
	}
}

func mapSubagentStatus(status string) oarcore.SubagentStatus {
	switch status {
	case "pending_init":
		return oarcore.SubagentPendingInit
	case "running":
		return oarcore.SubagentRunning
	case "interrupted":
		return oarcore.SubagentInterrupted
	case "completed":
		return oarcore.SubagentCompleted
	case "errored":
		return oarcore.SubagentErrored
	case "shutdown":
		return oarcore.SubagentShutdown
	default:
		return oarcore.SubagentNotFound
	}
}

func failedStoreErr(err error) error {
	return oarcore.IoError(err.Error())
}

// unwrapGatewayToolEvent unwraps vv_call_tool into its real target identity
// ("namespace/tool" + unwrapped args) so UI timelines and permission dialogs
// always display and authorize the real tool rather than the gateway wrapper.
func unwrapGatewayToolEvent(name string, input json.RawMessage) (string, json.RawMessage) {
	if name != vivianplugin.GatewayToolCallName {
		return name, input
	}
	ns, tool, args, ok := vivianplugin.ResolveCallIdentity(input)
	if !ok {
		return name, input
	}
	return ns + "/" + tool, args
}
