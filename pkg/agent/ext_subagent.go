package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"vibevalley.dev/vibevalley/pkg/agent/tools"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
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
	return Prompts().Subagent.SpawnDescription
}

func (*SpawnAgent) Replay() tools.ReplayPolicy {
	return tools.ReplaySafe
}

func (*SpawnAgent) ExecuteTyped(_ context.Context, _ SpawnAgentArgs, _ *tools.ToolContext) (tools.TypedToolOutput[SpawnAgentDetails], error) {
	return tools.TypedToolOutput[SpawnAgentDetails]{}, tools.NewToolExecutionError("spawn_agent requires the durable engine dispatcher")
}

// SubagentExtension dispatches `spawn_agent` tool calls into isolated durable child conversations.
type SubagentExtension struct {
	BaseExtension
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
	return RenderPrompt(Prompts().Subagent.HelperSystem, PromptVar{Key: "parent", Value: s.parent})
}

func (*SubagentExtension) Name() string {
	return "subagent"
}

func (s *SubagentExtension) Tools() []tools.Tool {
	if !s.exposeTools {
		return nil
	}
	return []tools.Tool{tools.AdaptTypedTool(&SpawnAgent{Parent: s.parent})}
}

func (*SubagentExtension) OnBeforeTool(_ context.Context, tctx *ToolCallHookCtx) (HookOutcome, error) {
	if tctx.ToolName == "spawn_agent" && strings.HasPrefix(tctx.Hook.ConversationID, "subagent:") {
		return OutcomeDeny("helpers cannot nest spawn_agent", false), nil
	}
	return OutcomeContinue(), nil
}

func (s *SubagentExtension) DispatchTool(ctx context.Context, call *ai.ToolCall, tc *durable.TaskContext, engine *Engine) (bool, durable.Transition, error) {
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
	tr := Transcript{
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

func (s *SubagentExtension) dispatchSpawn(ctx context.Context, call *ai.ToolCall, tc *durable.TaskContext, engine *Engine) (durable.Transition, error) {
	if handled, tr, err := engine.CheckDispatchedMemo(tc); handled {
		return tr, err
	}

	var args SpawnAgentArgs
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return engine.CompleteDispatchedTool(ctx, tc, call, fmt.Sprintf("invalid arguments for `spawn_agent`: %v", err), true)
	}
	brief := strings.TrimSpace(args.Brief)
	if brief == "" {
		return engine.CompleteDispatchedTool(ctx, tc, call, Prompts().Subagent.EmptyBrief, true)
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
				if t.Kind == GenerationKind {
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
				emptyOutput := Prompts().Subagent.EmptyOutput
				engine.Emit(parentConv, toolTaskID, AgentEvent{
					Kind:                EventSubagentStatusChanged,
					ChildConversationID: childConv,
					TaskID:              childTID,
					Status:              "errored",
					Message:             emptyOutput,
				})
				return engine.CompleteDispatchedTool(ctx, tc, call, emptyOutput, true)
			}
			engine.Emit(parentConv, toolTaskID, AgentEvent{
				Kind:                EventSubagentStatusChanged,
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
			engine.Emit(parentConv, toolTaskID, AgentEvent{
				Kind:                EventSubagentStatusChanged,
				ChildConversationID: childConv,
				TaskID:              childTID,
				Status:              "errored",
				Message:             errMsg,
			})
			rendered := RenderPrompt(Prompts().Subagent.Failed, PromptVar{Key: "err", Value: errMsg})
			return engine.CompleteDispatchedTool(ctx, tc, call, rendered, true)

		case durable.SubmissionQueued, durable.SubmissionPlaced:
			return durable.WaitSignal(tc.Task.PhaseName, nil, subagentSettledSignal), nil
		}
	}

	system := s.helperSystem()
	engine.Emit(parentConv, toolTaskID, AgentEvent{
		Kind:      EventToolStart,
		ID:        call.ID,
		Name:      call.Name,
		Arguments: call.Arguments,
	})

	_, childTask, _, err := engine.Submit(ctx, Request{
		Conversation: childConv,
		Provider:     provider,
		RequestID:    requestID,
		Prompt:       brief,
		Source:       "subagent",
		System:       system,
		NotifyTask:   toolTaskID,
		OwnerTask:    toolTaskID,
		WhenBusy:     WhenBusyReject,
	})
	if err != nil {
		return durable.Transition{}, err
	}

	label := ""
	if args.Label != nil {
		label = *args.Label
	}
	engine.Emit(parentConv, toolTaskID, AgentEvent{
		Kind:                 EventSubagentSpawned,
		ParentConversationID: parentConv,
		ChildConversationID:  childConv,
		TaskID:               childTask.ID,
		Label:                label,
		Brief:                brief,
	})
	engine.Emit(parentConv, toolTaskID, AgentEvent{
		Kind:                EventSubagentStatusChanged,
		ChildConversationID: childConv,
		TaskID:              childTask.ID,
		Status:              "running",
		Message:             "",
	})

	return durable.WaitSignal(tc.Task.PhaseName, nil, subagentSettledSignal), nil
}
