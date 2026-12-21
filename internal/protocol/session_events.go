package protocol

import (
	"encoding/json"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

type ToolConnectionStatus string

const (
	ToolConnectionStatusUnknown   ToolConnectionStatus = "unknown"
	ToolConnectionStatusStarting  ToolConnectionStatus = "starting"
	ToolConnectionStatusReady     ToolConnectionStatus = "ready"
	ToolConnectionStatusFailed    ToolConnectionStatus = "failed"
	ToolConnectionStatusCancelled ToolConnectionStatus = "cancelled"
)

func ParseToolConnectionStatus(s string) (ToolConnectionStatus, bool) {
	return parseEnum(s, ToolConnectionStatusUnknown, ToolConnectionStatusStarting, ToolConnectionStatusReady, ToolConnectionStatusFailed, ToolConnectionStatusCancelled)
}

func (s *ToolConnectionStatus) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ToolConnectionStatus", ParseToolConnectionStatus, s)
}

type ToolConnection struct {
	Server string               `json:"server"`
	Status ToolConnectionStatus `json:"status"`
	Reason *string              `json:"reason,omitempty"`
}

type SubagentStatus string

const (
	SubagentStatusPendingInit SubagentStatus = "pendingInit"
	SubagentStatusRunning     SubagentStatus = "running"
	SubagentStatusInterrupted SubagentStatus = "interrupted"
	SubagentStatusCompleted   SubagentStatus = "completed"
	SubagentStatusErrored     SubagentStatus = "errored"
	SubagentStatusShutdown    SubagentStatus = "shutdown"
	SubagentStatusNotFound    SubagentStatus = "notFound"
)

func ParseSubagentStatus(s string) (SubagentStatus, bool) {
	return parseEnum(s, SubagentStatusPendingInit, SubagentStatusRunning, SubagentStatusInterrupted, SubagentStatusCompleted, SubagentStatusErrored, SubagentStatusShutdown, SubagentStatusNotFound)
}

func (s *SubagentStatus) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "SubagentStatus", ParseSubagentStatus, s)
}

type SubagentStepStatus string

const (
	SubagentStepStatusPending    SubagentStepStatus = "pending"
	SubagentStepStatusInProgress SubagentStepStatus = "inProgress"
	SubagentStepStatusCompleted  SubagentStepStatus = "completed"
)

func ParseSubagentStepStatus(s string) (SubagentStepStatus, bool) {
	return parseEnum(s, SubagentStepStatusPending, SubagentStepStatusInProgress, SubagentStepStatusCompleted)
}

func (s *SubagentStepStatus) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "SubagentStepStatus", ParseSubagentStepStatus, s)
}

type SubagentStep struct {
	Step   string             `json:"step"`
	Status SubagentStepStatus `json:"status"`
}

type SubagentThread struct {
	ThreadId       string          `json:"threadId"`
	AgentName      *string         `json:"agentName,omitempty"`
	ParentThreadId *string         `json:"parentThreadId,omitempty"`
	TurnId         *string         `json:"turnId,omitempty"`
	Steps          *[]SubagentStep `json:"steps,omitempty"`
	Task           *string         `json:"task,omitempty"`
	Status         *SubagentStatus `json:"status,omitempty"`
	LastActivity   *string         `json:"lastActivity,omitempty"`
	LastAction     *ToolAction     `json:"lastAction,omitempty"`
	UpdatedAt      int64           `json:"updatedAt"`
}

type SubagentWait struct {
	ThreadId string   `json:"threadId"`
	CallId   string   `json:"callId"`
	Targets  []string `json:"targets"`
}

func (w SubagentWait) MarshalJSON() ([]byte, error) {
	type alias SubagentWait
	cp := alias(w)
	cp.Targets = NonNilSlice(cp.Targets)
	return json.Marshal(cp)
}

type SessionSubagents struct {
	Run            string           `json:"run"`
	RootThreadId   string           `json:"rootThreadId"`
	DisconnectedAt *int64           `json:"disconnectedAt,omitempty"`
	Threads        []SubagentThread `json:"threads"`
	Waits          []SubagentWait   `json:"waits"`
}

func (s SessionSubagents) MarshalJSON() ([]byte, error) {
	type alias SessionSubagents
	cp := alias(s)
	cp.Threads = NonNilSlice(cp.Threads)
	cp.Waits = NonNilSlice(cp.Waits)
	return json.Marshal(cp)
}

type SessionEventType string

const (
	SessionEventTypeRunStart            SessionEventType = "run/start"
	SessionEventTypeUserMessage         SessionEventType = "user/message"
	SessionEventTypeMemoryRecalled      SessionEventType = "memory/recalled"
	SessionEventTypeAssistantThinking   SessionEventType = "assistant/thinking"
	SessionEventTypeAssistantMessage    SessionEventType = "assistant/message"
	SessionEventTypeToolCall            SessionEventType = "tool/call"
	SessionEventTypeToolResult          SessionEventType = "tool/result"
	SessionEventTypePermissionRequest   SessionEventType = "permission/request"
	SessionEventTypePermissionResolved  SessionEventType = "permission/resolved"
	SessionEventTypeInteractionRequest  SessionEventType = "interaction/request"
	SessionEventTypeInteractionResolved SessionEventType = "interaction/resolved"
	SessionEventTypeLlmRetry            SessionEventType = "llm/retry"
	SessionEventTypeLlmUsage            SessionEventType = "llm/usage"
	SessionEventTypeRunError            SessionEventType = "run/error"
	SessionEventTypeRunEnd              SessionEventType = "run/end"
	SessionEventTypeContextCompacted    SessionEventType = "context/compacted"
	SessionEventTypeHookNotice          SessionEventType = "hook/notice"
	SessionEventTypeSubagentReport      SessionEventType = "subagent/report"
	SessionEventTypeSubagentActivity    SessionEventType = "subagent/activity"
)

func ParseSessionEventType(s string) (SessionEventType, bool) {
	return parseEnum(s, SessionEventTypeRunStart, SessionEventTypeUserMessage, SessionEventTypeMemoryRecalled, SessionEventTypeAssistantThinking, SessionEventTypeAssistantMessage, SessionEventTypeToolCall, SessionEventTypeToolResult, SessionEventTypePermissionRequest, SessionEventTypePermissionResolved, SessionEventTypeInteractionRequest, SessionEventTypeInteractionResolved, SessionEventTypeLlmRetry, SessionEventTypeLlmUsage, SessionEventTypeRunError, SessionEventTypeRunEnd, SessionEventTypeContextCompacted, SessionEventTypeHookNotice, SessionEventTypeSubagentReport, SessionEventTypeSubagentActivity)
}

func (t *SessionEventType) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "SessionEventType", ParseSessionEventType, t)
}

type ToolAction string

const (
	ToolActionRunCommand ToolAction = "run_command"
	ToolActionReadFile   ToolAction = "read_file"
	ToolActionEditFile   ToolAction = "edit_file"
	ToolActionSearch     ToolAction = "search"
	ToolActionWeb        ToolAction = "web"
	ToolActionMcp        ToolAction = "mcp"
	ToolActionWait       ToolAction = "wait"
	ToolActionOther      ToolAction = "other"
)

var AllToolActions = []ToolAction{
	ToolActionRunCommand, ToolActionReadFile, ToolActionEditFile, ToolActionSearch,
	ToolActionWeb, ToolActionMcp, ToolActionWait, ToolActionOther,
}

func ParseToolAction(s string) (ToolAction, bool) {
	return ParseWireEnum(s, AllToolActions)
}

func (a ToolAction) I18nKey() string              { return "shared.action." + string(a) }
func (a ToolAction) SessionAction() SessionAction { return SessionAction(a) }

func (a *ToolAction) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ToolAction", ParseToolAction, a)
}

type EventTokens struct {
	Input         int64  `json:"input"`
	CacheRead     int64  `json:"cacheRead"`
	Output        int64  `json:"output"`
	CacheWrite    *int64 `json:"cacheWrite,omitempty"`
	Reasoning     *int64 `json:"reasoning,omitempty"`
	ContextUsed   *int64 `json:"contextUsed,omitempty"`
	ContextWindow *int64 `json:"contextWindow,omitempty"`
	CostMicros    *int64 `json:"costMicros,omitempty"`
}

type SessionTelemetry struct {
	InputTokens      int64  `json:"inputTokens"`
	CacheReadTokens  int64  `json:"cacheReadTokens"`
	OutputTokens     int64  `json:"outputTokens"`
	CacheWriteTokens *int64 `json:"cacheWriteTokens,omitempty"`
	ReasoningTokens  *int64 `json:"reasoningTokens,omitempty"`
	ContextUsed      *int64 `json:"contextUsed,omitempty"`
	ContextWindow    *int64 `json:"contextWindow,omitempty"`
	LlmRetries       int64  `json:"llmRetries"`
	RunErrors        int64  `json:"runErrors"`
}

type SessionPermissionMode string

const (
	SessionPermissionModeAsk         SessionPermissionMode = "ask"
	SessionPermissionModeAcceptEdits SessionPermissionMode = "acceptEdits"
	SessionPermissionModeBypass      SessionPermissionMode = "bypass"
	SessionPermissionModePlan        SessionPermissionMode = "plan"
)

func ParseSessionPermissionMode(s string) (SessionPermissionMode, bool) {
	return parseEnum(s, SessionPermissionModeAsk, SessionPermissionModeAcceptEdits, SessionPermissionModeBypass, SessionPermissionModePlan)
}

func (m *SessionPermissionMode) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "SessionPermissionMode", ParseSessionPermissionMode, m)
}

type SessionPermissionDecision string

const (
	SessionPermissionDecisionAllowOnce   SessionPermissionDecision = "allowOnce"
	SessionPermissionDecisionAllowAlways SessionPermissionDecision = "allowAlways"
	SessionPermissionDecisionDeny        SessionPermissionDecision = "deny"
)

func ParseSessionPermissionDecision(s string) (SessionPermissionDecision, bool) {
	return parseEnum(s, SessionPermissionDecisionAllowOnce, SessionPermissionDecisionAllowAlways, SessionPermissionDecisionDeny)
}

func (d *SessionPermissionDecision) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "SessionPermissionDecision", ParseSessionPermissionDecision, d)
}

type SessionPermissionRequest struct {
	RequestId string  `json:"requestId"`
	Tool      string  `json:"tool"`
	Summary   string  `json:"summary"`
	Input     *string `json:"input,omitempty"`
	Plan      *string `json:"plan,omitempty"`
}

type (
	SessionQuestionItem       = sessionmodel.QuestionItem
	SessionQuestionItemAnswer = sessionmodel.QuestionItemAnswer
	SessionInteractionOption  = sessionmodel.QuestionOption
)

type SessionInteractionRequest struct {
	RequestId string                `json:"requestId"`
	Questions []SessionQuestionItem `json:"questions"`
}

func (r SessionInteractionRequest) MarshalJSON() ([]byte, error) {
	type alias SessionInteractionRequest
	cp := alias(r)
	cp.Questions = NonNilSlice(cp.Questions)
	return json.Marshal(cp)
}

type SessionInteractionResolution struct {
	RequestId string  `json:"requestId"`
	Accepted  bool    `json:"accepted"`
	Choice    *string `json:"choice,omitempty"`
}

// SessionEvent flattens SessionEventKind at the top level (exact Rust #[serde(flatten)] parity).
type SessionEvent struct {
	Seq      int64            `json:"seq"`
	Revision int64            `json:"revision"`
	Time     int64            `json:"time"`
	Run      *string          `json:"run,omitempty"`
	Under    *int64           `json:"under,omitempty"`
	ThreadId *string          `json:"threadId,omitempty"`
	Type     SessionEventType `json:"type"`
	Text     string           `json:"text"`

	// Variant-specific fields (only serialized for their owning event type):
	Call                  *int64                         `json:"call,omitempty"`
	Action                *ToolAction                    `json:"action,omitempty"`
	ActionText            *string                        `json:"actionText,omitempty"`
	Tool                  *string                        `json:"tool,omitempty"`
	Input                 *string                        `json:"input,omitempty"`
	Output                *string                        `json:"output,omitempty"`
	Ok                    *bool                          `json:"ok,omitempty"`
	Attachments           *[]string                      `json:"attachments,omitempty"`
	SendKey               *string                        `json:"sendKey,omitempty"`
	Connection            *ToolConnection                `json:"connection,omitempty"`
	Permission            *SessionPermissionRequest      `json:"permission,omitempty"`
	Interaction           *SessionInteractionRequest     `json:"interaction,omitempty"`
	InteractionResolution *SessionInteractionResolution  `json:"interactionResolution,omitempty"`
	Tokens                *EventTokens                   `json:"tokens,omitempty"`
	Fix                   *Missing                       `json:"fix,omitempty"`
	Outcome               *Outcome                       `json:"outcome,omitempty"`
	ToolMeta              *sessionmodel.ToolMeta         `json:"toolMeta,omitempty"`
	SubagentReport        *sessionmodel.SubagentReport   `json:"subagentReport,omitempty"`
	SubagentActivity      *sessionmodel.SubagentActivity `json:"subagentActivity,omitempty"`
}

func NewSessionEvent(seq, revision, time int64, evType SessionEventType, text string) SessionEvent {
	ev := SessionEvent{
		Seq:      seq,
		Revision: revision,
		Time:     time,
		Type:     evType,
		Text:     text,
	}
	if evType == SessionEventTypeRunEnd {
		if o, ok := ParseOutcome(text); ok {
			ev.Outcome = &o
		}
	}
	return ev
}

func (e SessionEvent) IsFailure() bool {
	return e.Type == SessionEventTypeRunError || (e.Type == SessionEventTypeRunEnd && e.Outcome != nil && *e.Outcome == OutcomeFailed)
}

func (e SessionEvent) Summary() string {
	if e.Type == SessionEventTypeRunError && strings.TrimSpace(e.Text) == "" {
		return "run/error"
	}
	if e.Type == SessionEventTypeRunEnd && e.Outcome != nil && *e.Outcome == OutcomeFailed {
		return "run/end: failed"
	}
	return e.Text
}

func (e *SessionEvent) RedactStrings(f func(string) string) {
	redactPtr := func(p **string) {
		if *p != nil {
			v := f(**p)
			*p = &v
		}
	}
	e.Text = f(e.Text)
	switch e.Type {
	case SessionEventTypeToolCall:
		redactPtr(&e.Input)
		redactPtr(&e.Output)
		if e.ToolMeta != nil {
			e.ToolMeta.Command = f(e.ToolMeta.Command)
			e.ToolMeta.Query = f(e.ToolMeta.Query)
			e.ToolMeta.URL = f(e.ToolMeta.URL)
			e.ToolMeta.Summary = f(e.ToolMeta.Summary)
		}
	case SessionEventTypeToolResult:
		redactPtr(&e.Output)
	case SessionEventTypePermissionRequest, SessionEventTypePermissionResolved:
		if e.Type == SessionEventTypePermissionRequest {
			redactPtr(&e.Input)
		}
		if e.Permission != nil {
			e.Permission.Summary = f(e.Permission.Summary)
			redactPtr(&e.Permission.Input)
		}
	case SessionEventTypeInteractionRequest:
		if e.Interaction != nil {
			for i := range e.Interaction.Questions {
				e.Interaction.Questions[i].Question = f(e.Interaction.Questions[i].Question)
				redactPtr(&e.Interaction.Questions[i].Header)
				for j := range e.Interaction.Questions[i].Options {
					e.Interaction.Questions[i].Options[j].Label = f(e.Interaction.Questions[i].Options[j].Label)
					redactPtr(&e.Interaction.Questions[i].Options[j].Description)
				}
			}
		}
	case SessionEventTypeInteractionResolved:
		if e.InteractionResolution != nil {
			redactPtr(&e.InteractionResolution.Choice)
		}
	case SessionEventTypeSubagentReport:
		if e.SubagentReport != nil {
			e.SubagentReport.Body = f(e.SubagentReport.Body)
			redactPtr(&e.SubagentReport.Reason)
		}
	case SessionEventTypeSubagentActivity:
		if e.SubagentActivity != nil {
			e.SubagentActivity.Detail = f(e.SubagentActivity.Detail)
		}
	}
}

func (e SessionEvent) MarshalJSON() ([]byte, error) {
	type alias SessionEvent
	cp := alias{Seq: e.Seq, Revision: e.Revision, Time: e.Time, Run: e.Run, Under: e.Under, ThreadId: e.ThreadId, Type: e.Type, Text: e.Text}
	switch e.Type {
	case SessionEventTypeRunStart, SessionEventTypeMemoryRecalled, SessionEventTypeAssistantThinking, SessionEventTypeAssistantMessage, SessionEventTypeLlmRetry:
	case SessionEventTypeUserMessage:
		cp.Attachments, cp.SendKey = e.Attachments, e.SendKey
	case SessionEventTypeToolCall:
		cp.Action, cp.ActionText, cp.Tool, cp.Input, cp.Output, cp.Ok, cp.Attachments, cp.Connection, cp.ToolMeta = e.Action, e.ActionText, e.Tool, e.Input, e.Output, e.Ok, e.Attachments, e.Connection, e.ToolMeta
	case SessionEventTypeToolResult:
		cp.Call, cp.Output, cp.Ok, cp.Attachments = e.Call, e.Output, e.Ok, e.Attachments
	case SessionEventTypePermissionRequest:
		cp.Tool, cp.Input, cp.Permission = e.Tool, e.Input, e.Permission
	case SessionEventTypePermissionResolved:
		cp.Ok, cp.Input, cp.Output, cp.Permission = e.Ok, e.Input, e.Output, e.Permission
	case SessionEventTypeInteractionRequest:
		cp.Interaction = e.Interaction
	case SessionEventTypeInteractionResolved:
		cp.Ok, cp.InteractionResolution = e.Ok, e.InteractionResolution
	case SessionEventTypeLlmUsage, SessionEventTypeContextCompacted:
		cp.Tokens = e.Tokens
	case SessionEventTypeRunError:
		cp.Connection, cp.Fix = e.Connection, e.Fix
	case SessionEventTypeRunEnd:
		cp.Outcome = e.Outcome
	case SessionEventTypeHookNotice:
		cp.Tool, cp.Ok = e.Tool, e.Ok
	case SessionEventTypeSubagentReport:
		cp.SubagentReport = e.SubagentReport
	case SessionEventTypeSubagentActivity:
		cp.SubagentActivity = e.SubagentActivity
	default:
		return nil, fmt.Errorf("SessionEvent: invalid type %q", e.Type)
	}
	return json.Marshal(cp)
}

func (e *SessionEvent) UnmarshalJSON(data []byte) error {
	type alias SessionEvent
	var tmp alias
	if err := json.Unmarshal(data, &tmp); err != nil {
		return err
	}
	if _, ok := ParseSessionEventType(string(tmp.Type)); !ok {
		return fmt.Errorf("SessionEvent: invalid type %q", tmp.Type)
	}
	*e = SessionEvent(tmp)
	return nil
}

type RunTriggerKind string

const (
	RunTriggerKindIssue   RunTriggerKind = "issue"
	RunTriggerKindComment RunTriggerKind = "comment"
	RunTriggerKindCron    RunTriggerKind = "cron"
	RunTriggerKindRefine  RunTriggerKind = "refine"
	RunTriggerKindRuntime RunTriggerKind = "runtime"
)

func ParseRunTriggerKind(s string) (RunTriggerKind, bool) {
	return parseEnum(s, RunTriggerKindIssue, RunTriggerKindComment, RunTriggerKindCron, RunTriggerKindRefine, RunTriggerKindRuntime)
}

func (k *RunTriggerKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "RunTriggerKind", ParseRunTriggerKind, k)
}

type RunTrigger struct {
	Kind    RunTriggerKind `json:"kind"`
	Message *string        `json:"message,omitempty"`
	Channel *string        `json:"channel,omitempty"`
	Cron    *string        `json:"cron,omitempty"`
	Missed  *bool          `json:"missed,omitempty"`
}

type Run struct {
	NeedsReconciliation bool              `json:"needsReconciliation,omitempty"`
	Id                  string            `json:"id"`
	Session             SessionId         `json:"session"`
	Subagents           *SessionSubagents `json:"subagents,omitempty"`
	TriggeredBy         RunTrigger        `json:"triggeredBy"`
	Heard               []string          `json:"heard"`
	StartedAt           int64             `json:"startedAt"`
	EndedAt             *int64            `json:"endedAt,omitempty"`
	Outcome             *Outcome          `json:"outcome,omitempty"`
	Summary             string            `json:"summary"`
	Spent               *Spent            `json:"spent,omitempty"`
	Fix                 *Missing          `json:"fix,omitempty"`
}

func (r Run) MarshalJSON() ([]byte, error) {
	type alias Run
	cp := alias(r)
	cp.Heard = NonNilSlice(cp.Heard)
	return json.Marshal(cp)
}

type FactSessionPhaseChanged struct {
	At      int64     `json:"at"`
	Id      SessionId `json:"id"`
	Phase   Phase     `json:"phase"`
	Channel *string   `json:"channel,omitempty"`
	Spent   *Spent    `json:"spent,omitempty"`
	Brief   *string   `json:"brief,omitempty"`
}

type FactSessionSubagentsChanged struct {
	At        int64             `json:"at"`
	Id        SessionId         `json:"id"`
	Subagents *SessionSubagents `json:"subagents,omitempty"`
}

type FactSessionChanged struct {
	At      int64   `json:"at"`
	Session Session `json:"session"`
}

type FactSessionLeft struct {
	At     int64         `json:"at"`
	Id     SessionId     `json:"id"`
	Closed *SessionClose `json:"closed,omitempty"`
	Merged *int64        `json:"merged,omitempty"`
}

type FactSessionToolChanged struct {
	At         int64          `json:"at"`
	Id         SessionId      `json:"id"`
	Connection ToolConnection `json:"connection"`
}

type FactSessionToolsReset struct {
	At int64     `json:"at"`
	Id SessionId `json:"id"`
}

type Machine struct {
	Id        string           `json:"id"`
	Name      string           `json:"name"`
	Here      bool             `json:"here"`
	Online    bool             `json:"online"`
	JoinedAt  int64            `json:"joinedAt"`
	Platform  *MachinePlatform `json:"platform,omitempty"`
	Status    *MachineStatus   `json:"status,omitempty"`
	Ephemeral bool             `json:"ephemeral,omitempty"`
	Runtimes  []string         `json:"runtimes,omitempty"`
}

type FactMachineChanged struct {
	At      int64   `json:"at"`
	Machine Machine `json:"machine"`
}

type FactMachineRemoved struct {
	At int64  `json:"at"`
	Id string `json:"id"`
}
