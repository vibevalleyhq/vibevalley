package sessionmodel

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ChildStepSource identifies the actor that emitted a subagent transcript step.
type ChildStepSource string

const (
	ChildStepSourceUser      ChildStepSource = "user"
	ChildStepSourceAssistant ChildStepSource = "assistant"
	ChildStepSourceTool      ChildStepSource = "tool"
	ChildStepSourceSystem    ChildStepSource = "system"
)

func NormalizeChildStepSource(raw string) ChildStepSource {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "user", "human":
		return ChildStepSourceUser
	case "tool", "tool_result":
		return ChildStepSourceTool
	case "system":
		return ChildStepSourceSystem
	default:
		return ChildStepSourceAssistant
	}
}

func ParseChildStepSource(raw string) (ChildStepSource, bool) {
	switch ChildStepSource(strings.TrimSpace(raw)) {
	case ChildStepSourceUser, ChildStepSourceAssistant, ChildStepSourceTool, ChildStepSourceSystem:
		return ChildStepSource(strings.TrimSpace(raw)), true
	default:
		return "", false
	}
}

func (s *ChildStepSource) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	v, ok := ParseChildStepSource(raw)
	if !ok {
		return fmt.Errorf("invalid ChildStepSource %q", raw)
	}
	*s = v
	return nil
}

// ChildStepKind classifies the semantic kind of a subagent transcript step.
type ChildStepKind string

const (
	ChildStepKindUser      ChildStepKind = "user"
	ChildStepKindAssistant ChildStepKind = "assistant"
	ChildStepKindThinking  ChildStepKind = "thinking"
	ChildStepKindTool      ChildStepKind = "tool"
	ChildStepKindSystem    ChildStepKind = "system"
)

func NormalizeChildStepKind(raw string) ChildStepKind {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "user", "prompt", "user_input":
		return ChildStepKindUser
	case "thinking", "thought", "reasoning":
		return ChildStepKindThinking
	case "tool", "tool_call", "tool_use", "tool_result":
		return ChildStepKindTool
	case "system":
		return ChildStepKindSystem
	default:
		return ChildStepKindAssistant
	}
}

func ParseChildStepKind(raw string) (ChildStepKind, bool) {
	switch ChildStepKind(strings.TrimSpace(raw)) {
	case ChildStepKindUser, ChildStepKindAssistant, ChildStepKindThinking, ChildStepKindTool, ChildStepKindSystem:
		return ChildStepKind(strings.TrimSpace(raw)), true
	default:
		return "", false
	}
}

func (k *ChildStepKind) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	v, ok := ParseChildStepKind(raw)
	if !ok {
		return fmt.Errorf("invalid ChildStepKind %q", raw)
	}
	*k = v
	return nil
}

// ChildStepStatus represents the execution status of a subagent transcript step.
type ChildStepStatus string

const (
	ChildStepStatusPending ChildStepStatus = "pending"
	ChildStepStatusRunning ChildStepStatus = "running"
	ChildStepStatusDone    ChildStepStatus = "done"
	ChildStepStatusFailed  ChildStepStatus = "failed"
)

func NormalizeChildStepStatus(raw string) *ChildStepStatus {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return nil
	case "pending", "queued":
		v := ChildStepStatusPending
		return &v
	case "running", "in_progress", "inprogress", "working":
		v := ChildStepStatusRunning
		return &v
	case "failed", "error", "errored", "cancelled", "canceled", "aborted":
		v := ChildStepStatusFailed
		return &v
	default:
		v := ChildStepStatusDone
		return &v
	}
}

func ParseChildStepStatus(raw string) (ChildStepStatus, bool) {
	switch ChildStepStatus(strings.TrimSpace(raw)) {
	case ChildStepStatusPending, ChildStepStatusRunning, ChildStepStatusDone, ChildStepStatusFailed:
		return ChildStepStatus(strings.TrimSpace(raw)), true
	default:
		return "", false
	}
}

func (s *ChildStepStatus) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	v, ok := ParseChildStepStatus(raw)
	if !ok {
		return fmt.Errorf("invalid ChildStepStatus %q", raw)
	}
	*s = v
	return nil
}
