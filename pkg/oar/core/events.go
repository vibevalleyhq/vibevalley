package core

import (
	"bytes"
	"encoding/json"
	"fmt"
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

func AllowOnce() PermissionDecision             { return PermissionDecision{Kind: DecisionAllowOnce} }
func AllowAlways() PermissionDecision           { return PermissionDecision{Kind: DecisionAllowAlways} }
func Deny(message *string) PermissionDecision   { return PermissionDecision{Kind: DecisionDeny, Message: message} }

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
