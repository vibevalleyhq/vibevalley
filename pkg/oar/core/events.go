package core

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"sync"
)

// FileChangeKind describes how a file changed.
type FileChangeKind string

const (
	FileCreated  FileChangeKind = "Created"
	FileModified FileChangeKind = "Modified"
	FileDeleted  FileChangeKind = "Deleted"
)

// StopReason explains why a turn finished.
type StopReason string

const (
	StopCompleted StopReason = "Completed"
	StopAborted   StopReason = "Aborted"
	StopMaxTurns  StopReason = "MaxTurns"
	StopError     StopReason = "Error"
)

// Usage holds per-turn token and cost metrics.
type Usage struct {
	InputTokens         *uint64  `json:"input_tokens"`
	OutputTokens        *uint64  `json:"output_tokens"`
	CostUSD             *float64 `json:"cost_usd"`
	CacheReadTokens     *uint64  `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens    *uint64  `json:"cache_write_tokens,omitempty"`
	ReasoningTokens     *uint64  `json:"reasoning_tokens,omitempty"`
	ContextUsedTokens   *uint64  `json:"context_used_tokens,omitempty"`
	ContextWindowTokens *uint64  `json:"context_window_tokens,omitempty"`
}

// PermissionDecisionKind discriminates PermissionDecision variants.
type PermissionDecisionKind string

const (
	DecisionAllowOnce   PermissionDecisionKind = "AllowOnce"
	DecisionAllowAlways PermissionDecisionKind = "AllowAlways"
	DecisionDeny        PermissionDecisionKind = "Deny"
)

// PermissionDecision answers a PermissionRequested or PlanProposed event.
type PermissionDecision struct {
	Kind    PermissionDecisionKind
	Message *string
}

func AllowOnce() PermissionDecision   { return PermissionDecision{Kind: DecisionAllowOnce} }
func AllowAlways() PermissionDecision { return PermissionDecision{Kind: DecisionAllowAlways} }
func Deny(message *string) PermissionDecision {
	return PermissionDecision{Kind: DecisionDeny, Message: message}
}

func (d PermissionDecision) MarshalJSON() ([]byte, error) {
	switch d.Kind {
	case DecisionAllowAlways:
		return json.Marshal("AllowAlways")
	case DecisionDeny:
		return json.Marshal(struct {
			Deny struct {
				Message *string `json:"message"`
			} `json:"Deny"`
		}{Deny: struct {
			Message *string `json:"message"`
		}{Message: d.Message}})
	default:
		return json.Marshal("AllowOnce")
	}
}

func (d *PermissionDecision) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '"' {
		var s PermissionDecisionKind
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		if s == DecisionAllowOnce || s == DecisionAllowAlways {
			*d = PermissionDecision{Kind: s}
			return nil
		}
		return fmt.Errorf("unknown PermissionDecision %q", s)
	}
	var raw struct {
		Deny *struct {
			Message *string `json:"message"`
		} `json:"Deny"`
	}
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return err
	}
	if raw.Deny != nil {
		*d = PermissionDecision{Kind: DecisionDeny, Message: raw.Deny.Message}
		return nil
	}
	return fmt.Errorf("invalid PermissionDecision JSON: %s", string(trimmed))
}

// InteractionOption is one choice presented in InteractionRequested.
type InteractionOption struct {
	ID          string  `json:"id"`
	Label       string  `json:"label"`
	Description *string `json:"description,omitempty"`
	Kind        *string `json:"kind,omitempty"`
	Warning     *string `json:"warning,omitempty"`
}

// InteractionDecisionKind discriminates InteractionDecision variants.
type InteractionDecisionKind string

const (
	InteractionSelect     InteractionDecisionKind = "select"
	InteractionSelectMany InteractionDecisionKind = "select_many"
	InteractionCustom     InteractionDecisionKind = "custom"
	InteractionCancel     InteractionDecisionKind = "cancel"
)

// InteractionDecision answers an InteractionRequested event.
type InteractionDecision struct {
	Kind      InteractionDecisionKind `json:"kind"`
	OptionID  string                  `json:"option_id,omitempty"`
	OptionIDs []string                `json:"option_ids,omitempty"`
	Text      string                  `json:"text,omitempty"`
}

func (d InteractionDecision) MarshalJSON() ([]byte, error) {
	switch d.Kind {
	case InteractionSelect:
		return json.Marshal(struct {
			Kind     InteractionDecisionKind `json:"kind"`
			OptionID string                  `json:"option_id"`
		}{InteractionSelect, d.OptionID})
	case InteractionSelectMany:
		ids := d.OptionIDs
		if ids == nil {
			ids = []string{}
		}
		return json.Marshal(struct {
			Kind      InteractionDecisionKind `json:"kind"`
			OptionIDs []string                `json:"option_ids"`
		}{InteractionSelectMany, ids})
	case InteractionCustom:
		return json.Marshal(struct {
			Kind InteractionDecisionKind `json:"kind"`
			Text string                  `json:"text"`
		}{InteractionCustom, d.Text})
	default:
		return json.Marshal(struct {
			Kind InteractionDecisionKind `json:"kind"`
		}{InteractionCancel})
	}
}

type ImageData struct {
	MediaType string `json:"mediaType"`
	Data      string `json:"data"`
}

type SlashCommand struct {
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	ArgumentHint string `json:"argumentHint,omitempty"`
}

type SubagentStatus string

const (
	SubagentPendingInit SubagentStatus = "pendingInit"
	SubagentRunning     SubagentStatus = "running"
	SubagentInterrupted SubagentStatus = "interrupted"
	SubagentCompleted   SubagentStatus = "completed"
	SubagentErrored     SubagentStatus = "errored"
	SubagentShutdown    SubagentStatus = "shutdown"
	SubagentNotFound    SubagentStatus = "notFound"
)

type SubagentPlanStatus string

const (
	SubagentPlanPending    SubagentPlanStatus = "pending"
	SubagentPlanInProgress SubagentPlanStatus = "inProgress"
	SubagentPlanCompleted  SubagentPlanStatus = "completed"
)

type SubagentPlanStep struct {
	Step   string             `json:"step"`
	Status SubagentPlanStatus `json:"status"`
}

type SubagentSnapshot struct {
	ParentThreadID *string
	AgentName      *string
	Status         *SubagentStatus
	Message        *string
}

func SubagentSnapshotUnsupported() *AgentError {
	return UnsupportedError("read_subagent", "runtime cannot read a saved child thread")
}

type SwarmMemberState string

const (
	SwarmWorking SwarmMemberState = "working"
	SwarmWaiting SwarmMemberState = "waiting"
	SwarmStopped SwarmMemberState = "stopped"
	SwarmKilled  SwarmMemberState = "killed"
)

type SwarmMember struct {
	Name           string           `json:"name"`
	ConversationID string           `json:"conversationId"`
	Role           string           `json:"role"`
	State          SwarmMemberState `json:"state"`
	WakeMode       *string          `json:"wakeMode,omitempty"`
	WaitSince      *uint64          `json:"waitSince,omitempty"`
	LastReadSeq    *uint64          `json:"lastReadSeq,omitempty"`
	Model          *string          `json:"model,omitempty"`
	WorkspaceMode  *string          `json:"workspaceMode,omitempty"`
	Workspace      *string          `json:"workspace,omitempty"`
	DiffAdded      *uint64          `json:"diffAdded,omitempty"`
	DiffRemoved    *uint64          `json:"diffRemoved,omitempty"`
	Task           *string          `json:"task,omitempty"`
}

type SwarmPlanThread struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Goal  *string  `json:"goal,omitempty"`
	Tasks []string `json:"tasks"`
}

type SwarmPlan struct {
	GoalTitle *string           `json:"goalTitle,omitempty"`
	GoalLine  *string           `json:"goalLine,omitempty"`
	Tasks     map[string]string `json:"tasks"`
	Threads   []SwarmPlanThread `json:"threads"`
}

type SwarmMessage struct {
	Seq   uint64  `json:"seq"`
	Agent string  `json:"agent"`
	Text  string  `json:"text"`
	Time  string  `json:"time"`
	Kind  *string `json:"kind,omitempty"`
}

type SwarmSnapshot struct {
	SwarmID       string         `json:"swarmId"`
	Title         *string        `json:"title,omitempty"`
	CreatedAt     *string        `json:"createdAt,omitempty"`
	Members       []SwarmMember  `json:"members"`
	WorkingCount  uint32         `json:"workingCount"`
	WaitingCount  uint32         `json:"waitingCount"`
	StoppedCount  uint32         `json:"stoppedCount"`
	KilledCount   uint32         `json:"killedCount"`
	Plan          *SwarmPlan     `json:"plan,omitempty"`
	Messages      []SwarmMessage `json:"messages"`
	TotalMessages uint64         `json:"totalMessages"`
}

type ChildToolCall struct {
	Name    string  `json:"name"`
	Summary *string `json:"summary,omitempty"`
}

type ChildTranscriptStep struct {
	StepIndex       uint64          `json:"stepIndex"`
	Source          string          `json:"source"`
	Kind            string          `json:"kind"`
	Status          *string         `json:"status,omitempty"`
	CreatedAt       *string         `json:"createdAt,omitempty"`
	Model           *string         `json:"model,omitempty"`
	InputTokens     *uint64         `json:"inputTokens,omitempty"`
	CacheReadTokens *uint64         `json:"cacheReadTokens,omitempty"`
	OutputTokens    *uint64         `json:"outputTokens,omitempty"`
	Thinking        *string         `json:"thinking,omitempty"`
	Content         *string         `json:"content,omitempty"`
	Error           *string         `json:"error,omitempty"`
	ToolCalls       []ChildToolCall `json:"toolCalls"`
}

type ToolAction string

const (
	ToolActionRunCommand ToolAction = "RunCommand"
	ToolActionReadFile   ToolAction = "ReadFile"
	ToolActionEditFile   ToolAction = "EditFile"
	ToolActionSearch     ToolAction = "Search"
	ToolActionWeb        ToolAction = "Web"
	ToolActionMcp        ToolAction = "Mcp"
	ToolActionWait       ToolAction = "Wait"
	ToolActionOther      ToolAction = "Other"
)

type EventType string

const (
	EventSessionStarted        EventType = "session_started"
	EventTurnStarted           EventType = "turn_started"
	EventTextDelta             EventType = "text_delta"
	EventThinkingDelta         EventType = "thinking_delta"
	EventToolCallStarted       EventType = "tool_call_started"
	EventToolCallInput         EventType = "tool_call_input"
	EventToolCallInputDelta    EventType = "tool_call_input_delta"
	EventToolCallFinished      EventType = "tool_call_finished"
	EventInputDropped          EventType = "input_dropped"
	EventInputHandled          EventType = "input_handled"
	EventSubagentSpawned       EventType = "subagent_spawned"
	EventSubagentWait          EventType = "subagent_wait"
	EventSubagentMessage       EventType = "subagent_message"
	EventSubagentPlanUpdated   EventType = "subagent_plan_updated"
	EventSubagentStatusChanged EventType = "subagent_status_changed"
	EventFileChanged           EventType = "file_changed"
	EventPermissionRequested   EventType = "permission_requested"
	EventPermissionResolved    EventType = "permission_resolved"
	EventInteractionRequested  EventType = "interaction_requested"
	EventInteractionResolved   EventType = "interaction_resolved"
	EventQuestion              EventType = "question"
	EventPlanProposed          EventType = "plan_proposed"
	EventPermissionModeChanged EventType = "permission_mode_changed"
	EventCommandsAvailable     EventType = "commands_available"
	EventToolImages            EventType = "tool_images"
	EventHookNotice            EventType = "hook_notice"
	EventContextCompacted      EventType = "context_compacted"
	EventTurnFinished          EventType = "turn_finished"
	EventError                 EventType = "error"
	EventSessionEnded          EventType = "session_ended"
)

// Event is one fact emitted by a session with strictly increasing seq.
type Event struct {
	Seq       uint64    `json:"seq"`
	AgentPath []string  `json:"agent_path"`
	AtMs      uint64    `json:"at_ms"`
	Kind      EventKind `json:"kind"`
	Elided    bool      `json:"elided,omitempty"`
}

// EventKind is a tagged union matching Rust's `#[serde(tag = "type", rename_all = "snake_case")] EventKind`.
type EventKind struct {
	Type EventType `json:"type"`

	SessionID string  `json:"session_id,omitempty"`
	Model     *string `json:"model,omitempty"`
	Prompt    string  `json:"prompt,omitempty"`
	Text      string  `json:"text,omitempty"`

	ID      string          `json:"id,omitempty"`
	Name    string          `json:"name,omitempty"`
	Input   json.RawMessage `json:"input,omitempty"`
	Delta   string          `json:"delta,omitempty"`
	OK      bool            `json:"ok,omitempty"`
	Output  string          `json:"output,omitempty"`
	InputID string          `json:"input_id,omitempty"`

	ParentThreadID string             `json:"parent_thread_id,omitempty"`
	ThreadID       string             `json:"thread_id,omitempty"`
	Task           *string            `json:"task,omitempty"`
	AgentName      *string            `json:"agent_name,omitempty"`
	CallID         string             `json:"call_id,omitempty"`
	Targets        []string           `json:"targets,omitempty"`
	Waiting        bool               `json:"waiting,omitempty"`
	TurnID         string             `json:"turn_id,omitempty"`
	TurnIDOpt      *string            `json:"-"`
	Steps          []SubagentPlanStep `json:"steps,omitempty"`
	Status         SubagentStatus     `json:"status,omitempty"`
	MessageOpt     *string            `json:"-"`

	Path   string         `json:"path,omitempty"`
	Change FileChangeKind `json:"change,omitempty"`

	RequestID           string               `json:"request_id,omitempty"`
	Tool                string               `json:"tool,omitempty"`
	Summary             string               `json:"summary,omitempty"`
	PermissionDecision  *PermissionDecision  `json:"-"`
	QuestionText        string               `json:"question,omitempty"`
	Options             []InteractionOption  `json:"options,omitempty"`
	AllowCustom         bool                 `json:"allow_custom,omitempty"`
	Header              *string              `json:"header,omitempty"`
	MultiSelect         bool                 `json:"multi_select,omitempty"`
	QuestionPrompt      *UserQuestionPrompt  `json:"question_prompt,omitempty"`
	QuestionAnswer      *UserQuestionAnswer  `json:"question_answer,omitempty"`
	InteractionDecision *InteractionDecision `json:"-"`
	Plan                string               `json:"plan,omitempty"`

	Mode         PermissionMode `json:"mode,omitempty"`
	Commands     []SlashCommand `json:"commands,omitempty"`
	Images       []ImageData    `json:"images,omitempty"`
	Hook         string         `json:"hook,omitempty"`
	Blocked      bool           `json:"blocked,omitempty"`
	Trigger      string         `json:"trigger,omitempty"`
	TokensBefore *uint64        `json:"tokens_before,omitempty"`
	TokensAfter  *uint64        `json:"tokens_after,omitempty"`
	Reason       StopReason     `json:"reason,omitempty"`
	Usage        Usage          `json:"-"`
	Failure      *FailureDetail `json:"failure,omitempty"`
	Message      string         `json:"message,omitempty"`
	Code         *ErrorCode     `json:"code,omitempty"`
}

func nonNilSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func nonEmptyJSON(raw json.RawMessage) json.RawMessage {
	if len(bytes.TrimSpace(raw)) == 0 {
		return json.RawMessage("null")
	}
	return raw
}

func (k EventKind) MarshalJSON() ([]byte, error) {
	switch k.Type {
	case EventSessionStarted:
		return json.Marshal(struct {
			Type      EventType `json:"type"`
			SessionID string    `json:"session_id"`
			Model     *string   `json:"model"`
		}{k.Type, k.SessionID, k.Model})
	case EventTurnStarted:
		return json.Marshal(struct {
			Type   EventType `json:"type"`
			Prompt string    `json:"prompt"`
		}{k.Type, k.Prompt})
	case EventTextDelta, EventThinkingDelta, EventQuestion:
		return json.Marshal(struct {
			Type EventType `json:"type"`
			Text string    `json:"text"`
		}{k.Type, k.Text})
	case EventToolCallStarted:
		return json.Marshal(struct {
			Type  EventType       `json:"type"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		}{k.Type, k.ID, k.Name, nonEmptyJSON(k.Input)})
	case EventToolCallInput:
		return json.Marshal(struct {
			Type  EventType       `json:"type"`
			ID    string          `json:"id"`
			Input json.RawMessage `json:"input"`
		}{k.Type, k.ID, nonEmptyJSON(k.Input)})
	case EventToolCallInputDelta:
		return json.Marshal(struct {
			Type  EventType `json:"type"`
			ID    string    `json:"id"`
			Delta string    `json:"delta"`
		}{k.Type, k.ID, k.Delta})
	case EventToolCallFinished:
		return json.Marshal(struct {
			Type   EventType `json:"type"`
			ID     string    `json:"id"`
			OK     bool      `json:"ok"`
			Output string    `json:"output"`
		}{k.Type, k.ID, k.OK, k.Output})
	case EventInputDropped:
		return json.Marshal(struct {
			Type    EventType `json:"type"`
			InputID string    `json:"input_id"`
			Message string    `json:"message"`
		}{k.Type, k.InputID, k.Message})
	case EventInputHandled:
		return json.Marshal(struct {
			Type      EventType `json:"type"`
			RequestID string    `json:"request_id"`
			InputID   string    `json:"input_id,omitempty"`
		}{k.Type, k.RequestID, k.InputID})
	case EventSubagentSpawned:
		return json.Marshal(struct {
			Type           EventType `json:"type"`
			ParentThreadID string    `json:"parent_thread_id"`
			ThreadID       string    `json:"thread_id"`
			Task           *string   `json:"task"`
			AgentName      *string   `json:"agent_name"`
		}{k.Type, k.ParentThreadID, k.ThreadID, k.Task, k.AgentName})
	case EventSubagentWait:
		return json.Marshal(struct {
			Type     EventType `json:"type"`
			ThreadID string    `json:"thread_id"`
			CallID   string    `json:"call_id"`
			Targets  []string  `json:"targets"`
			Waiting  bool      `json:"waiting"`
		}{k.Type, k.ThreadID, k.CallID, nonNilSlice(k.Targets), k.Waiting})
	case EventSubagentMessage:
		return json.Marshal(struct {
			Type     EventType `json:"type"`
			ThreadID string    `json:"thread_id"`
			TurnID   string    `json:"turn_id"`
			Text     string    `json:"text"`
		}{k.Type, k.ThreadID, k.TurnID, k.Text})
	case EventSubagentPlanUpdated:
		return json.Marshal(struct {
			Type     EventType          `json:"type"`
			ThreadID string             `json:"thread_id"`
			TurnID   string             `json:"turn_id"`
			Steps    []SubagentPlanStep `json:"steps"`
		}{k.Type, k.ThreadID, k.TurnID, nonNilSlice(k.Steps)})
	case EventSubagentStatusChanged:
		return json.Marshal(struct {
			Type     EventType      `json:"type"`
			ThreadID string         `json:"thread_id"`
			TurnID   *string        `json:"turn_id"`
			Status   SubagentStatus `json:"status"`
			Message  *string        `json:"message"`
		}{k.Type, k.ThreadID, k.TurnIDOpt, k.Status, k.MessageOpt})
	case EventFileChanged:
		return json.Marshal(struct {
			Type   EventType      `json:"type"`
			Path   string         `json:"path"`
			Change FileChangeKind `json:"change"`
		}{k.Type, k.Path, k.Change})
	case EventPermissionRequested:
		return json.Marshal(struct {
			Type      EventType       `json:"type"`
			RequestID string          `json:"request_id"`
			Tool      string          `json:"tool"`
			Input     json.RawMessage `json:"input"`
			Summary   string          `json:"summary"`
		}{k.Type, k.RequestID, k.Tool, nonEmptyJSON(k.Input), k.Summary})
	case EventPermissionResolved:
		dec := AllowOnce()
		if k.PermissionDecision != nil {
			dec = *k.PermissionDecision
		}
		return json.Marshal(struct {
			Type      EventType          `json:"type"`
			RequestID string             `json:"request_id"`
			Decision  PermissionDecision `json:"decision"`
		}{k.Type, k.RequestID, dec})
	case EventInteractionRequested:
		return json.Marshal(struct {
			Type           EventType           `json:"type"`
			RequestID      string              `json:"request_id"`
			Question       string              `json:"question"`
			Options        []InteractionOption `json:"options"`
			AllowCustom    bool                `json:"allow_custom"`
			Header         *string             `json:"header,omitempty"`
			MultiSelect    bool                `json:"multi_select"`
			QuestionPrompt *UserQuestionPrompt `json:"question_prompt,omitempty"`
		}{k.Type, k.RequestID, k.QuestionText, nonNilSlice(k.Options), k.AllowCustom, k.Header, k.MultiSelect, k.QuestionPrompt})
	case EventInteractionResolved:
		dec := InteractionDecision{Kind: InteractionCancel}
		if k.InteractionDecision != nil {
			dec = *k.InteractionDecision
		}
		return json.Marshal(struct {
			Type           EventType           `json:"type"`
			RequestID      string              `json:"request_id"`
			Decision       InteractionDecision `json:"decision"`
			QuestionAnswer *UserQuestionAnswer `json:"question_answer,omitempty"`
		}{k.Type, k.RequestID, dec, k.QuestionAnswer})
	case EventPlanProposed:
		return json.Marshal(struct {
			Type      EventType `json:"type"`
			RequestID string    `json:"request_id"`
			Plan      string    `json:"plan"`
		}{k.Type, k.RequestID, k.Plan})
	case EventPermissionModeChanged:
		return json.Marshal(struct {
			Type EventType      `json:"type"`
			Mode PermissionMode `json:"mode"`
		}{k.Type, k.Mode})
	case EventCommandsAvailable:
		return json.Marshal(struct {
			Type     EventType      `json:"type"`
			Commands []SlashCommand `json:"commands"`
		}{k.Type, nonNilSlice(k.Commands)})
	case EventToolImages:
		return json.Marshal(struct {
			Type   EventType   `json:"type"`
			ID     string      `json:"id"`
			Images []ImageData `json:"images"`
		}{k.Type, k.ID, nonNilSlice(k.Images)})
	case EventHookNotice:
		return json.Marshal(struct {
			Type    EventType `json:"type"`
			Hook    string    `json:"hook"`
			Blocked bool      `json:"blocked"`
			Message string    `json:"message"`
		}{k.Type, k.Hook, k.Blocked, k.Message})
	case EventContextCompacted:
		return json.Marshal(struct {
			Type         EventType `json:"type"`
			Trigger      string    `json:"trigger"`
			TokensBefore *uint64   `json:"tokens_before,omitempty"`
			TokensAfter  *uint64   `json:"tokens_after,omitempty"`
		}{k.Type, k.Trigger, k.TokensBefore, k.TokensAfter})
	case EventTurnFinished:
		return json.Marshal(struct {
			Type    EventType      `json:"type"`
			Reason  StopReason     `json:"reason"`
			Usage   Usage          `json:"usage"`
			Failure *FailureDetail `json:"failure,omitempty"`
		}{k.Type, k.Reason, k.Usage, k.Failure})
	case EventError:
		return json.Marshal(struct {
			Type    EventType      `json:"type"`
			Message string         `json:"message"`
			Code    *ErrorCode     `json:"code,omitempty"`
			Failure *FailureDetail `json:"failure,omitempty"`
		}{k.Type, k.Message, k.Code, k.Failure})
	case EventSessionEnded:
		return json.Marshal(struct {
			Type EventType `json:"type"`
		}{EventSessionEnded})
	default:
		return nil, fmt.Errorf("unknown EventKind type %q", k.Type)
	}
}

func (k *EventKind) UnmarshalJSON(data []byte) error {
	type alias EventKind
	var wire struct {
		alias
		Decision json.RawMessage `json:"decision"`
		Usage    Usage           `json:"usage"`
		TurnID   *string         `json:"turn_id"`
		Message  *string         `json:"message"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	out := EventKind(wire.alias)
	switch out.Type {
	case EventSessionStarted, EventTurnStarted, EventTextDelta, EventThinkingDelta, EventQuestion,
		EventToolCallStarted, EventToolCallInput, EventToolCallInputDelta, EventToolCallFinished,
		EventInputHandled, EventSubagentSpawned, EventSubagentWait,
		EventFileChanged, EventPermissionRequested, EventInteractionRequested, EventPlanProposed,
		EventPermissionModeChanged, EventCommandsAvailable, EventToolImages, EventContextCompacted,
		EventSessionEnded:
		// All fields decoded directly into alias
	case EventInputDropped:
		out.Message = derefStr(wire.Message)
	case EventSubagentMessage, EventSubagentPlanUpdated:
		out.TurnID = derefStr(wire.TurnID)
	case EventSubagentStatusChanged:
		out.TurnIDOpt, out.MessageOpt = wire.TurnID, wire.Message
	case EventHookNotice, EventError:
		out.Message = derefStr(wire.Message)
	case EventTurnFinished:
		out.Usage = wire.Usage
	case EventPermissionResolved:
		var d PermissionDecision
		if err := json.Unmarshal(wire.Decision, &d); err != nil {
			return err
		}
		out.PermissionDecision = &d
	case EventInteractionResolved:
		var d InteractionDecision
		if err := json.Unmarshal(wire.Decision, &d); err != nil {
			return err
		}
		out.InteractionDecision = &d
	default:
		return fmt.Errorf("unknown EventKind type %q", out.Type)
	}
	*k = out
	return nil
}

// SessionStatus is the coarse state derived from an event stream.
type SessionStatus string

const (
	StatusIdle              SessionStatus = "Idle"
	StatusRunning           SessionStatus = "Running"
	StatusWaitingPermission SessionStatus = "WaitingPermission"
	StatusWaitingReply      SessionStatus = "WaitingReply"
	StatusEnded             SessionStatus = "Ended"
	StatusFailed            SessionStatus = "Failed"
)

type ControlAction string

const (
	ActionPrompt   ControlAction = "prompt"
	ActionSteer    ControlAction = "steer"
	ActionQueue    ControlAction = "queue"
	ActionWithdraw ControlAction = "withdraw"
	ActionAbort    ControlAction = "abort"
	ActionCompact  ControlAction = "compact"
	ActionStopTask ControlAction = "stop_task"
)

type ControlStatus string

const (
	ControlAccepted    ControlStatus = "accepted"
	ControlRejected    ControlStatus = "rejected"
	ControlUnsupported ControlStatus = "unsupported"
	ControlNotRunning  ControlStatus = "not_running"
)

type ControlOutcome struct {
	Action  ControlAction `json:"action"`
	Status  ControlStatus `json:"status"`
	Code    string        `json:"code,omitempty"`
	Reason  string        `json:"reason,omitempty"`
	SpanID  string        `json:"spanId,omitempty"`
	InputID string        `json:"inputId,omitempty"`
}

func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

const (
	tailReadBytes     int64 = 64 * 1024
	writerBufCapacity       = 16 * 1024
	recorderVersion         = "vibevalley-oar/0.1.0"
)

// RecordHeader summarizes metadata from an oar-voyage/3 file header.
type RecordHeader struct {
	Format    string  `json:"format"`
	Runtime   string  `json:"runtime"`
	Model     *string `json:"model"`
	Cwd       string  `json:"cwd"`
	SessionID string  `json:"sessionId"`
	StartedAt uint64  `json:"startedAt"`
	Recorder  string  `json:"recorder"`
}

// RecordFile is an opened append-only JSONL voyage file ready for Recorder.
type RecordFile struct {
	Path      string
	file      *os.File
	Last      *uint64
	HasHeader bool
}

func recoverLastSeq(file *os.File, size int64) (*uint64, error) {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, IoError(err.Error())
	}
	if _, err := NewVoyageReader(file); err != nil {
		return nil, err
	}
	start := max(size-tailReadBytes, 0)
	if _, err := file.Seek(start, io.SeekStart); err != nil {
		return nil, IoError(err.Error())
	}
	buf, err := io.ReadAll(file)
	if err != nil {
		return nil, IoError(err.Error())
	}
	trimmed := bytes.TrimRight(buf, "\n\r \t")
	if len(trimmed) == 0 {
		return nil, nil
	}
	_, after, ok := bytes.CutLast(trimmed, []byte{'\n'})
	if ok {
		lastLine := after
		var rec VoyageRecord
		if err := json.Unmarshal(lastLine, &rec); err == nil && rec.Seq <= math.MaxInt64 && len(bytes.TrimSpace([]byte(rec.SessionID))) > 0 {
			seq := rec.Seq
			return &seq, nil
		}
	} else if start == 0 {
		// Entire file is a single non-empty line, already validated as header.
		return nil, nil
	}

	// Fallback when the trailing line exceeds tailReadBytes or tail parse fails.
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, IoError(err.Error())
	}
	reader, err := NewVoyageReader(file)
	if err != nil {
		return nil, err
	}
	var last *uint64
	for {
		rec, err := reader.Read()
		if err != nil {
			return nil, err
		}
		if rec == nil {
			break
		}
		seq := rec.Seq
		last = &seq
	}
	return last, nil
}

// OpenRecordFile opens or creates a 0600 oar-voyage/3 file for appending.
func OpenRecordFile(path string) (*RecordFile, error) {
	if path == "" {
		return nil, nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return nil, IoError(fmt.Sprintf("%s: %v", path, err))
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, IoError(err.Error())
	}
	size := info.Size()
	hasHeader := size != 0
	var last *uint64
	if hasHeader {
		last, err = recoverLastSeq(f, size)
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		if _, err := f.Seek(0, io.SeekEnd); err != nil {
			_ = f.Close()
			return nil, IoError(err.Error())
		}
	}
	return &RecordFile{
		Path:      path,
		file:      f,
		Last:      last,
		HasHeader: hasHeader,
	}, nil
}

type syncBufWriter struct {
	mu  sync.Mutex
	buf *bufio.Writer
	f   *os.File
}

func (w *syncBufWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *syncBufWriter) Flush() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Flush()
}

func (w *syncBufWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	flushErr := w.buf.Flush()
	closeErr := w.f.Close()
	if flushErr != nil {
		return flushErr
	}
	return closeErr
}

func shouldFlushRecord(rec *VoyageRecord) bool {
	if rec.Kind == VoyageControl {
		return true
	}
	if rec.FrameType == "turn_ended" || rec.FrameType == "exited" {
		return true
	}
	for _, ev := range rec.Events {
		if k, ok := getStringField(decodeJSONObj(ev), "kind"); ok && (k == "turn_ended" || k == "exited") {
			return true
		}
	}
	for i := range rec.NativeEvents {
		t := rec.NativeEvents[i].Kind.Type
		if t == EventTurnFinished || t == EventSessionEnded {
			return true
		}
	}
	return false
}

// Recorder buffers and appends VoyageRecords to a RecordFile.
type Recorder struct {
	path   string
	file   *RecordFile
	buf    *syncBufWriter
	writer *VoyageWriter
	header VoyageHeader
	base   uint64
}

func StartRecorder(file *RecordFile, runtime, sessionID, cwd string, model *string) *Recorder {
	if file == nil {
		return nil
	}
	var base uint64
	if file.Last != nil {
		base = *file.Last + 1
	}
	hdr := NewVoyageHeader(runtime, sessionID, NowMs())
	hdr.Metadata["cwd"] = cwd
	if model != nil {
		hdr.Metadata["model"] = *model
	}
	hdr.Metadata["recorder"] = recorderVersion
	return &Recorder{
		path:   file.Path,
		file:   file,
		header: hdr,
		base:   base,
	}
}

func (r *Recorder) Path() string { return r.path }
func (r *Recorder) Base() uint64 { return r.base }

func (r *Recorder) Flush() error {
	if r.buf != nil {
		if err := r.buf.Flush(); err != nil {
			return IoError(err.Error())
		}
	}
	return nil
}

func (r *Recorder) Close() error {
	if r.buf != nil {
		err := r.buf.Close()
		r.buf = nil
		r.writer = nil
		if err != nil {
			return IoError(err.Error())
		}
		return nil
	}
	if r.file != nil && r.file.file != nil {
		err := r.file.file.Close()
		r.file = nil
		if err != nil {
			return IoError(err.Error())
		}
	}
	return nil
}

func (r *Recorder) Write(rec *VoyageRecord) error {
	if r.file != nil {
		rf := r.file
		r.file = nil
		sb := &syncBufWriter{
			buf: bufio.NewWriterSize(rf.file, writerBufCapacity),
			f:   rf.file,
		}
		var w *VoyageWriter
		if rf.HasHeader {
			w = newVoyageWriterExisting(sb, rf.Last)
		} else {
			var err error
			w, err = NewVoyageWriter(sb, r.header)
			if err != nil {
				_ = sb.Close()
				return err
			}
		}
		r.buf = sb
		r.writer = w
	}
	persisted := rec.Clone()
	persisted.Seq += r.base
	persisted.TraceID = NormalizeTraceID(persisted.TraceID)
	if err := r.writer.Write(&persisted); err != nil {
		return err
	}
	if shouldFlushRecord(rec) {
		return r.Flush()
	}
	return nil
}

// ReadSessionRecords reads records in [base, base+count) from path and rebases their seq to 0.
func ReadSessionRecords(path string, base, count uint64) []VoyageRecord {
	if count == 0 {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	reader, err := NewVoyageReader(f)
	if err != nil {
		return nil
	}
	end := satAdd(base, count)
	var out []VoyageRecord
	for {
		rec, err := reader.Read()
		if err != nil || rec == nil {
			break
		}
		if rec.Seq >= base && rec.Seq < end {
			rec.Seq -= base
			out = append(out, *rec)
		}
	}
	return out
}

// ReadRecordWithHeader reads a JSONL record file written via SessionOptions.RecordTo.
func ReadRecordWithHeader(path string) (*RecordHeader, []Event, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, IoError(err.Error())
	}
	defer func() { _ = f.Close() }()
	reader, err := NewVoyageReader(f)
	if err != nil {
		return nil, nil, err
	}
	var events []Event
	for {
		row, err := reader.Read()
		if err != nil {
			return nil, nil, err
		}
		if row == nil {
			break
		}
		events = append(events, row.NativeEvents...)
	}
	h := reader.Header
	var model *string
	if m, ok := h.Metadata["model"]; ok {
		model = &m
	}
	hdr := &RecordHeader{
		Format:    h.Format,
		Runtime:   h.Runtime,
		Model:     model,
		Cwd:       h.Metadata["cwd"],
		SessionID: h.SessionID,
		StartedAt: h.CreatedAt,
		Recorder:  h.Metadata["recorder"],
	}
	return hdr, events, nil
}

// ReadRecord reads only the native events from a JSONL record file.
func ReadRecord(path string) ([]Event, error) {
	_, events, err := ReadRecordWithHeader(path)
	return events, err
}

// ContextWindowUsage summarizes the latest known context window occupancy for a session.
type ContextWindowUsage struct {
	Tokens        uint64  `json:"tokens"`
	ContextWindow uint64  `json:"contextWindow"`
	Percent       float64 `json:"percent"`
}

// ReadContextWindow returns the latest context-window reading for sess, or nil if unknown.
func ReadContextWindow(sess Session) *ContextWindowUsage {
	if sess == nil {
		return nil
	}
	if cs, ok := sess.(*CoreSession); ok {
		cs.core.mu.Lock()
		pair := cs.core.state.Billing.Meter.LastContextPair
		cs.core.mu.Unlock()
		if pair != nil && pair[1] > 0 {
			return &ContextWindowUsage{
				Tokens:        pair[0],
				ContextWindow: pair[1],
				Percent:       float64(pair[0]) / float64(pair[1]) * 100.0,
			}
		}
	}
	return nil
}

// SetRetainedBytes configures the in-memory payload byte cap for retained records and events.
// A limit of 0 leaves the ring buffers untrimmed; live subscribers and disk RecordTo files always
// receive full un-elided payloads before older in-memory frames are elided.
func (c *SessionCore) SetRetainedBytes(limit uint64) {
	c.mu.Lock()
	c.state.Recording.RetainedBytes = limit
	if limit > 0 {
		c.state.Recording.elideToLimit()
		elideEventRing(&c.state.EventHub, limit)
	}
	c.mu.Unlock()
}

// UpdateContextWindow records a fresh native context-window reading (usedTokens, windowTokens)
// onto the root session billing meter and emits a voyage usage record so ContextUsage() reflects it.
func (c *SessionCore) UpdateContextWindow(usedTokens, windowTokens uint64) {
	if windowTokens == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Lifecycle.Ended {
		return
	}
	pair := [2]uint64{usedTokens, windowTokens}
	c.state.Billing.Meter.LastContextPair = &pair

	pct := float64(usedTokens) / float64(windowTokens) * 100.0
	rec := NewVoyageRecord(VoyageFrame, c.SessionID(), NowMs())
	rec.FrameType = "context_readback"
	rec.Events = append(rec.Events, mustJSON(struct {
		Kind  string `json:"kind"`
		Usage struct {
			Context struct {
				Tokens        uint64  `json:"tokens"`
				ContextWindow uint64  `json:"contextWindow"`
				Percent       float64 `json:"percent"`
			} `json:"context"`
		} `json:"usage"`
	}{
		Kind: "usage",
		Usage: struct {
			Context struct {
				Tokens        uint64  `json:"tokens"`
				ContextWindow uint64  `json:"contextWindow"`
				Percent       float64 `json:"percent"`
			} `json:"context"`
		}{
			Context: struct {
				Tokens        uint64  `json:"tokens"`
				ContextWindow uint64  `json:"contextWindow"`
				Percent       float64 `json:"percent"`
			}{
				Tokens:        usedTokens,
				ContextWindow: windowTokens,
				Percent:       pct,
			},
		},
	}))
	c.recordLocked(rec)
}

func (rs *RecordState) pushRetainedRecord(rec VoyageRecord) {
	rs.RecordHub.push(rec)
	if rs.RetainedBytes > 0 {
		rs.elideToLimit()
	}
}

func (c *SessionCore) pushRetainedEventLocked(ev Event) {
	c.state.EventHub.push(ev)
	if c.state.Recording.RetainedBytes > 0 {
		elideEventRing(&c.state.EventHub, c.state.Recording.RetainedBytes)
	}
}

func recordPayloadBytes(rec *VoyageRecord) uint64 {
	if rec.Elided {
		return 0
	}
	size := uint64(len(rec.Raw))
	for _, ev := range rec.Events {
		obj := decodeJSONObj(ev)
		if obj == nil {
			continue
		}
		k, _ := getStringField(obj, "kind")
		switch k {
		case "tool_call_started", "tool_call_input", "tool_call_input_delta", "tool_call_progress", "tool_call_ended":
			size += uint64(len(ev))
		}
	}
	for i := range rec.NativeEvents {
		size += eventPayloadBytes(&rec.NativeEvents[i])
	}
	return size
}

func elideVoyageEvent(raw json.RawMessage) json.RawMessage {
	obj := decodeJSONObj(raw)
	if obj == nil {
		return raw
	}
	k, _ := getStringField(obj, "kind")
	switch k {
	case "tool_call_started":
		delete(obj, "input")
		return mustJSON(obj)
	case "tool_call_input":
		obj["input"] = json.RawMessage(`""`)
		return mustJSON(obj)
	case "tool_call_input_delta":
		obj["delta"] = json.RawMessage(`""`)
		return mustJSON(obj)
	case "tool_call_progress":
		delete(obj, "output")
		delete(obj, "outputDelta")
		return mustJSON(obj)
	case "tool_call_ended":
		delete(obj, "content")
		return mustJSON(obj)
	default:
		return raw
	}
}

func elideEventInPlace(ev *Event) {
	if ev.Elided {
		return
	}
	switch ev.Kind.Type {
	case EventToolCallStarted, EventToolCallInput:
		ev.Kind.Input = nil
		ev.Elided = true
	case EventToolCallInputDelta:
		ev.Kind.Delta = ""
		ev.Elided = true
	case EventToolCallFinished:
		ev.Kind.Output = ""
		ev.Elided = true
	case EventToolImages:
		ev.Kind.Images = nil
		ev.Elided = true
	}
}

func eventPayloadBytes(ev *Event) uint64 {
	if ev.Elided {
		return 0
	}
	switch ev.Kind.Type {
	case EventToolCallStarted, EventToolCallInput:
		return uint64(len(ev.Kind.Input))
	case EventToolCallInputDelta:
		return uint64(len(ev.Kind.Delta))
	case EventToolCallFinished:
		return uint64(len(ev.Kind.Output))
	case EventToolImages:
		var n uint64
		for _, img := range ev.Kind.Images {
			n += uint64(len(img.Data))
		}
		return n
	default:
		return 0
	}
}

func (rs *RecordState) elideToLimit() {
	items := rs.RecordHub.items
	if len(items) <= 1 {
		return
	}
	newestFrame := -1
	var held uint64
	sizes := make([]uint64, len(items))
	for i := range items {
		if items[i].Kind == VoyageFrame {
			newestFrame = i
			sz := recordPayloadBytes(&items[i])
			sizes[i] = sz
			held += sz
		}
	}
	if newestFrame <= 0 || held <= rs.RetainedBytes {
		return
	}
	for i := 0; i < newestFrame && held > rs.RetainedBytes; i++ {
		if items[i].Kind != VoyageFrame || items[i].Elided {
			continue
		}
		items[i].Raw = nil
		items[i].Elided = true
		for j := range items[i].Events {
			items[i].Events[j] = elideVoyageEvent(items[i].Events[j])
		}
		for j := range items[i].NativeEvents {
			elideEventInPlace(&items[i].NativeEvents[j])
		}
		if held >= sizes[i] {
			held -= sizes[i]
		} else {
			held = 0
		}
	}
}

func elideEventRing(ring *ringBuffer[Event], limit uint64) {
	items := ring.items
	if len(items) <= 1 {
		return
	}
	var held uint64
	sizes := make([]uint64, len(items))
	newest := -1
	for i := range items {
		sz := eventPayloadBytes(&items[i])
		if sz > 0 {
			newest = i
			sizes[i] = sz
			held += sz
		}
	}
	if newest <= 0 || held <= limit {
		return
	}
	for i := 0; i < newest && held > limit; i++ {
		if sizes[i] == 0 {
			continue
		}
		elideEventInPlace(&items[i])
		if held >= sizes[i] {
			held -= sizes[i]
		} else {
			held = 0
		}
	}
}
