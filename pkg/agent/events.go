// Package agent implements the built-in Vivian durable agent: six-phase state
// machine, context compaction, deterministic codemode VM, prompt/MCP/skill
// resources, built-in extensions, harness, and OAR runtime integration.
package agent

import (
	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/tools"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

// TurnOutcome classifies how a generation turn terminated.
type TurnOutcome string

const (
	TurnCompleted TurnOutcome = "completed"
	TurnAborted   TurnOutcome = "aborted"
	TurnFailed    TurnOutcome = "failed"
	TurnTooLong   TurnOutcome = "too_long"
)

// AgentMessage wraps an ai.Message with transcript sequence and entry metadata.
type AgentMessage struct {
	Seq            *int64     `json:"seq,omitempty"`
	Kind           string     `json:"kind"`
	Message        ai.Message `json:"message"`
	IsDeltaSystem  bool       `json:"is_delta_system,omitempty"`
	GenerationTask *string    `json:"generation_task,omitempty"`
}

// NewAgentMessage creates an AgentMessage of the given kind.
func NewAgentMessage(kind string, msg ai.Message) AgentMessage {
	return AgentMessage{
		Kind:    kind,
		Message: msg,
	}
}

// SystemAgentMessage creates a base pi.system AgentMessage.
func SystemAgentMessage(text string) AgentMessage {
	return NewAgentMessage("pi.system", ai.SystemMessage(text))
}

// SystemDeltaAgentMessage creates a delta pi.system AgentMessage.
func SystemDeltaAgentMessage(text string) AgentMessage {
	m := SystemAgentMessage(text)
	m.IsDeltaSystem = true
	return m
}

// UserAgentMessage creates a pi.user AgentMessage.
func UserAgentMessage(text string) AgentMessage {
	return NewAgentMessage("pi.user", ai.UserMessage(text))
}

// AssistantAgentMessage creates a pi.assistant AgentMessage.
func AssistantAgentMessage(msg ai.Message) AgentMessage {
	return NewAgentMessage("pi.assistant", msg)
}

// ToolResultAgentMessage creates a pi.tool_result AgentMessage.
func ToolResultAgentMessage(callID, text string) AgentMessage {
	return NewAgentMessage("pi.tool_result", ai.ToolMessage(callID, text))
}

// AgentMessageFromMessage converts an ai.Message to an AgentMessage by role.
func AgentMessageFromMessage(msg ai.Message) AgentMessage {
	kind := "pi.user"
	switch msg.Role {
	case ai.RoleSystem:
		kind = "pi.system"
	case ai.RoleUser:
		kind = "pi.user"
	case ai.RoleAssistant:
		kind = "pi.assistant"
	case ai.RoleTool:
		kind = "pi.tool_result"
	}
	return NewAgentMessage(kind, msg)
}

// AgentEventKind discriminates live events emitted by the durable agent Engine.
type AgentEventKind uint8

const (
	EventAgentStart AgentEventKind = iota + 1
	EventTurnStart
	EventTextDelta
	EventReasoningDelta
	EventToolStart
	EventToolUpdate
	EventToolEnd
	EventPermissionRequested
	EventSubagentSpawned
	EventSubagentStatusChanged
	EventCompacted
	EventTurnEnd
	EventAgentEnd
	EventError
)

// AgentEvent is a live observable event emitted during agent turn execution.
type AgentEvent struct {
	Kind AgentEventKind

	// TurnStart / TurnEnd
	Step  int
	Usage ai.Usage

	// TextDelta / ReasoningDelta
	Delta string

	// ToolStart / ToolUpdate / ToolEnd
	ID        string
	Name      string
	Arguments string
	Text      string
	Output    tools.ToolOutput

	// PermissionRequested
	TaskID     string
	ToolCallID string
	ToolName   string
	Reason     string

	// SubagentSpawned / SubagentStatusChanged
	ParentConversationID string
	ChildConversationID  string
	Label                string
	Brief                string
	Status               string
	Message              string

	// Compacted
	Level   string
	Summary string

	// AgentEnd
	Outcome TurnOutcome

	// Error
	Code *oarcore.ErrorCode
}

// Brain holds the model client, system prompt, tools, and workspace settings for a conversation.
type Brain struct {
	Client   ai.ModelClient
	Model    string
	System   string
	Tools    []tools.Tool
	MaxSteps int
	Effort   *string
	Cwd      string
}

// NewBrain constructs a Brain with default max_steps = 200.
func NewBrain(client ai.ModelClient, model, system string) *Brain {
	return &Brain{
		Client:   client,
		Model:    model,
		System:   system,
		MaxSteps: 200,
	}
}

// Tool looks up a registered tool by name.
func (b *Brain) Tool(name string) tools.Tool {
	if b == nil {
		return nil
	}
	for _, t := range b.Tools {
		if t.Spec().Name == name {
			return t
		}
	}
	return nil
}
