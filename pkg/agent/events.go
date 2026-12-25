package agent

import (
	"vibevalley.dev/vibevalley/pkg/agent/ai"
)

// NewAgentMessage creates an Message of the given kind.
func newAgentMessageImpl(kind string, msg ai.Message) Message {
	return Message{
		Kind:    kind,
		Message: msg,
	}
}

// SystemAgentMessage creates a base pi.system Message.
func systemAgentMessage(text string) Message {
	return NewAgentMessage("pi.system", ai.SystemMessage(text))
}

// SystemDeltaAgentMessage creates a delta pi.system Message.
func systemDeltaAgentMessage(text string) Message {
	m := systemAgentMessage(text)
	m.IsDeltaSystem = true
	return m
}

// UserAgentMessage creates a pi.user Message.
func userAgentMessage(text string) Message {
	return NewAgentMessage("pi.user", ai.UserMessage(text))
}

// AssistantAgentMessage creates a pi.assistant Message.
func assistantAgentMessage(msg ai.Message) Message {
	return NewAgentMessage("pi.assistant", msg)
}

// ToolResultAgentMessage creates a pi.tool_result Message.
func toolResultAgentMessage(callID, text string) Message {
	return NewAgentMessage("pi.tool_result", ai.ToolMessage(callID, text))
}

// NewBrain constructs a Brain with default max_steps = 200.
func newBrainImpl(client ai.ModelClient, model, system string) *Brain {
	return &Brain{
		Client:   client,
		Model:    model,
		System:   system,
		MaxSteps: 200,
	}
}
