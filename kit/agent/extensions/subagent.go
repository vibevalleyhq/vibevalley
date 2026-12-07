package extensions

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/kit/agent/ai"
	"vibevalley.dev/vibevalley/kit/agent/core"
	"vibevalley.dev/vibevalley/kit/agent/durable"
	"vibevalley.dev/vibevalley/kit/agent/prompts"
)

const subagentSettledSignal = "pi.submission_settled"

// SpawnAgentArgs decodes arguments for the `spawn_agent` tool.
type SpawnAgentArgs struct {
	Brief string  `json:"brief" desc:"Clear, self-contained instructions for what the helper should do and report back."`
	Label *string `json:"label,omitempty" desc:"Optional short label for the helper task."`
}

// SpawnAgentDetails carries structured metadata for a completed subagent call.
type SpawnAgentDetails struct {
	ChildConversationID string `json:"childConversationId"`
	Output              string `json:"output"`
}

// SpawnAgent is the typed tool declaration for durable subagent delegation.
type SpawnAgent struct {
	Parent string
}

func (*SpawnAgent) Name() string {
	return "spawn_agent"
}

func (*SpawnAgent) Description() string {
	return prompts.Get().Subagent.SpawnDescription
}

func (*SpawnAgent) Replay() core.ReplayPolicy {
	return core.ReplaySafe
}

func (*SpawnAgent) ExecuteTyped(_ context.Context, _ SpawnAgentArgs, _ *core.ToolContext) (core.TypedToolOutput[SpawnAgentDetails], error) {
	return core.TypedToolOutput[SpawnAgentDetails]{}, core.NewToolExecutionError("spawn_agent requires the durable engine dispatcher")
}

// SubagentExtension dispatches `spawn_agent` tool calls into isolated durable child conversations.
type SubagentExtension struct {
	core.BaseExtension
	parent      string
	exposeTools bool
}

// NewSubagentExtension creates a SubagentExtension using parent as the delegating agent name.
func NewSubagentExtension(parent string) *SubagentExtension {
	return &SubagentExtension{
		parent:      parent,
		exposeTools: true,
	}
}

// DefaultSubagentExtension creates a SubagentExtension named "VibeValley" with global tools enabled.
func DefaultSubagentExtension() *SubagentExtension {
	return NewSubagentExtension("VibeValley")
}

// WithoutGlobalTools hides `spawn_agent` from the global tool list while retaining hooks and dispatch.
func (s *SubagentExtension) WithoutGlobalTools() *SubagentExtension {
	s.exposeTools = false
	return s
}

func (s *SubagentExtension) helperSystem() string {
	return prompts.Render(prompts.Get().Subagent.HelperSystem, prompts.Var{Key: "parent", Value: s.parent})
}

func (*SubagentExtension) Name() string {
	return "subagent"
}

func (s *SubagentExtension) Tools() []core.Tool {
	if !s.exposeTools {
		return nil
	}
	return []core.Tool{core.AdaptTypedTool(&SpawnAgent{Parent: s.parent})}
}

func (*SubagentExtension) OnBeforeTool(_ context.Context, tctx *core.ToolCallHookCtx) (core.HookOutcome, error) {
	if tctx.ToolName == "spawn_agent" && strings.HasPrefix(tctx.Hook.ConversationID, "subagent:") {
		return core.OutcomeDeny("helpers cannot nest spawn_agent", false), nil
	}
	return core.OutcomeContinue(), nil
}

func (s *SubagentExtension) DispatchTool(ctx context.Context, call *ai.ToolCall, tc *durable.TaskContext, engine *core.Engine) (bool, durable.Transition, error) {
	if call.Name != "spawn_agent" {
		return false, durable.Transition{}, nil
	}
	tr, err := s.dispatchSpawn(ctx, call, tc, engine)
	return true, tr, err
}

func lastAssistantAnswer(r *durable.Read, conv string) (string, error) {
	entries, err := r.VisibleEntries(conv)
	if err != nil {
		return "", err
	}
	tr := core.Transcript{
		ConversationID: conv,
		Entries:        entries,
	}
	msgs := tr.AgentMessages()
	for _, msg := range slices.Backward(msgs) {
		if msg.Kind == "pi.assistant" {
			return msg.Message.ContentText(), nil
		}
	}
	return "", nil
}

type submissionResultFields struct {
	Output *string `json:"output"`
	Error  *string `json:"error"`
}

func (s *SubagentExtension) dispatchSpawn(ctx context.Context, call *ai.ToolCall, tc *durable.TaskContext, engine *core.Engine) (durable.Transition, error) {
	if handled, tr, err := engine.CheckDispatchedMemo(tc); handled {
		return tr, err
	}

	var args SpawnAgentArgs
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return engine.CompleteDispatchedTool(ctx, tc, call, fmt.Sprintf("invalid arguments for `spawn_agent`: %v", err), true)
	}
	brief := strings.TrimSpace(args.Brief)
	if brief == "" {
		return engine.CompleteDispatchedTool(ctx, tc, call, prompts.Get().Subagent.EmptyBrief, true)
	}

	parentConv := tc.Task.ConversationID
	toolTaskID := tc.Task.ID
	requestID := "spawn:" + toolTaskID
	childConv := "subagent:" + toolTaskID

	var provider string
	var sub *durable.Submission
	var answer string
	var existingChildTaskID string

	if err := engine.Store().Read(ctx, func(r *durable.Read) error {
		c, err := r.Conversation(parentConv)
		if err != nil {
			return err
		}
		provider = c.ProviderAffinity

		owned, err := r.ConversationsByOwnerTask(toolTaskID)
		if err != nil {
			return err
		}
		var existingConv string
		for _, oc := range owned {
			if oc.ID == childConv {
				existingConv = oc.ID
				break
			}
		}
		if existingConv != "" {
			sub, err = r.SubmissionByRequest(existingConv, requestID)
			if err != nil {
				return err
			}
		}
		if sub != nil && sub.Status == durable.SubmissionDone {
			answer, err = lastAssistantAnswer(r, childConv)
			if err != nil {
				return err
			}
		}
		if tasks, err := r.TasksByConversation(childConv); err == nil {
			for _, t := range tasks {
				if t.Kind == core.GenerationKind {
					existingChildTaskID = t.ID
					break
				}
			}
		}
		return nil
	}); err != nil {
		return durable.Transition{}, err
	}

	if sub != nil {
		switch sub.Status {
		case durable.SubmissionDone:
			answerText := answer
			if strings.TrimSpace(answerText) == "" {
				var fields submissionResultFields
				if err := json.Unmarshal(sub.Result, &fields); err == nil && fields.Output != nil {
					answerText = *fields.Output
				}
			}
			childTID := existingChildTaskID
			if childTID == "" {
				childTID = "gen-" + sub.ID
			}
			if strings.TrimSpace(answerText) == "" {
				emptyOutput := prompts.Get().Subagent.EmptyOutput
				engine.Emit(parentConv, toolTaskID, core.AgentEvent{
					Kind:                core.EventSubagentStatusChanged,
					ChildConversationID: childConv,
					TaskID:              childTID,
					Status:              "errored",
					Message:             emptyOutput,
				})
				return engine.CompleteDispatchedTool(ctx, tc, call, emptyOutput, true)
			}
			engine.Emit(parentConv, toolTaskID, core.AgentEvent{
				Kind:                core.EventSubagentStatusChanged,
				ChildConversationID: childConv,
				TaskID:              childTID,
				Status:              "completed",
				Message:             answerText,
			})
			return engine.CompleteDispatchedTool(ctx, tc, call, answerText, false)

		case durable.SubmissionUnanswered:
			childTID := existingChildTaskID
			if childTID == "" {
				childTID = "gen-" + sub.ID
			}
			errMsg := "subagent failed"
			var fields submissionResultFields
			if err := json.Unmarshal(sub.Result, &fields); err == nil && fields.Error != nil && *fields.Error != "" {
				errMsg = *fields.Error
			}
			engine.Emit(parentConv, toolTaskID, core.AgentEvent{
				Kind:                core.EventSubagentStatusChanged,
				ChildConversationID: childConv,
				TaskID:              childTID,
				Status:              "errored",
				Message:             errMsg,
			})
			rendered := prompts.Render(prompts.Get().Subagent.Failed, prompts.Var{Key: "err", Value: errMsg})
			return engine.CompleteDispatchedTool(ctx, tc, call, rendered, true)

		case durable.SubmissionQueued, durable.SubmissionPlaced:
			return durable.WaitSignal(tc.Task.PhaseName, nil, subagentSettledSignal), nil
		}
	}

	system := s.helperSystem()
	engine.Emit(parentConv, toolTaskID, core.AgentEvent{
		Kind:      core.EventToolStart,
		ID:        call.ID,
		Name:      call.Name,
		Arguments: call.Arguments,
	})

	_, childTask, _, err := engine.Submit(ctx, core.Request{
		Conversation: childConv,
		Provider:     provider,
		RequestID:    requestID,
		Prompt:       brief,
		Source:       "subagent",
		System:       system,
		NotifyTask:   toolTaskID,
		OwnerTask:    toolTaskID,
		WhenBusy:     core.WhenBusyReject,
	})
	if err != nil {
		return durable.Transition{}, err
	}

	label := ""
	if args.Label != nil {
		label = *args.Label
	}
	engine.Emit(parentConv, toolTaskID, core.AgentEvent{
		Kind:                 core.EventSubagentSpawned,
		ParentConversationID: parentConv,
		ChildConversationID:  childConv,
		TaskID:               childTask.ID,
		Label:                label,
		Brief:                brief,
	})
	engine.Emit(parentConv, toolTaskID, core.AgentEvent{
		Kind:                core.EventSubagentStatusChanged,
		ChildConversationID: childConv,
		TaskID:              childTask.ID,
		Status:              "running",
		Message:             "",
	})

	return durable.WaitSignal(tc.Task.PhaseName, nil, subagentSettledSignal), nil
}
