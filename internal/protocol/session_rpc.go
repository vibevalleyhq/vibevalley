package protocol

import (
	"encoding/json"
	"fmt"

	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

type SessionStopInput struct {
	Id string `json:"id"`
}

type SessionListInput struct {
	Profile    *string            `json:"profile,omitempty"`
	Controller *SessionController `json:"controller,omitempty"`
	Limit      *int64             `json:"limit,omitempty"`
}

type SessionGetInput struct {
	Id string `json:"id"`
}

type SessionEventListInput struct {
	Id         string  `json:"id"`
	Run        *string `json:"run,omitempty"`
	BeforeSeq  *int64  `json:"beforeSeq,omitempty"`
	AfterSeq   *int64  `json:"afterSeq,omitempty"`
	Limit      *int64  `json:"limit,omitempty"`
	RecentRuns *int64  `json:"recentRuns,omitempty"`
}

type TrajectoryRunView struct {
	Run     *string           `json:"run,omitempty"`
	Asked   *SessionEvent     `json:"asked,omitempty"`
	Steps   []SessionEvent    `json:"steps"`
	Summary TrajectorySummary `json:"summary"`
}

func (v TrajectoryRunView) MarshalJSON() ([]byte, error) {
	type alias TrajectoryRunView
	cp := alias(v)
	cp.Steps = NonNilSlice(cp.Steps)
	return json.Marshal(cp)
}

type TrajectoryWaterfallLane string

const (
	TrajectoryWaterfallLaneAsked TrajectoryWaterfallLane = "asked"
	TrajectoryWaterfallLaneModel TrajectoryWaterfallLane = "model"
	TrajectoryWaterfallLaneTool  TrajectoryWaterfallLane = "tool"
)

func ParseTrajectoryWaterfallLane(s string) (TrajectoryWaterfallLane, bool) {
	return parseEnum(s, TrajectoryWaterfallLaneAsked, TrajectoryWaterfallLaneModel, TrajectoryWaterfallLaneTool)
}

func (l *TrajectoryWaterfallLane) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "TrajectoryWaterfallLane", ParseTrajectoryWaterfallLane, l)
}

type TrajectoryLaneSpan struct {
	Lane  TrajectoryWaterfallLane `json:"lane"`
	Start int64                   `json:"start"`
	End   int64                   `json:"end"`
	Seq   int64                   `json:"seq"`
}

type TrajectoryWaterfallRun struct {
	Start int64   `json:"start"`
	End   int64   `json:"end"`
	Share float64 `json:"share"`
}

type TrajectoryWaterfall struct {
	Runs  []TrajectoryWaterfallRun `json:"runs"`
	Spans []TrajectoryLaneSpan     `json:"spans"`
}

func (w TrajectoryWaterfall) MarshalJSON() ([]byte, error) {
	type alias TrajectoryWaterfall
	cp := alias(w)
	cp.Runs = NonNilSlice(cp.Runs)
	cp.Spans = NonNilSlice(cp.Spans)
	return json.Marshal(cp)
}

type TrajectorySummary struct {
	Runs      int64 `json:"runs"`
	Steps     int64 `json:"steps"`
	ModelMs   int64 `json:"modelMs"`
	ToolMs    int64 `json:"toolMs"`
	Input     int64 `json:"input"`
	CacheRead int64 `json:"cacheRead"`
	Output    int64 `json:"output"`
}

type TrajectoryStepDuration struct {
	Seq        int64 `json:"seq"`
	DurationMs int64 `json:"durationMs"`
}

type TrajectoryStepMeta struct {
	Seq              int64       `json:"seq"`
	DurationMs       int64       `json:"durationMs"`
	ReadableInput    *string     `json:"readableInput,omitempty"`
	CollapsedSummary *string     `json:"collapsedSummary,omitempty"`
	ToolName         *string     `json:"toolName,omitempty"`
	ArgSummary       *string     `json:"argSummary,omitempty"`
	ResultSummary    *string     `json:"resultSummary,omitempty"`
	Target           *ToolTarget `json:"target,omitempty"`
}

type SessionTrajectoryProjection struct {
	Shown         []SessionEvent           `json:"shown"`
	Runs          []TrajectoryRunView      `json:"runs"`
	Waterfall     TrajectoryWaterfall      `json:"waterfall"`
	Summary       TrajectorySummary        `json:"summary"`
	StepDurations []TrajectoryStepDuration `json:"stepDurations"`
	StepMeta      []TrajectoryStepMeta     `json:"stepMeta"`
	Telemetry     SessionTelemetry         `json:"telemetry"`
}

func (p SessionTrajectoryProjection) MarshalJSON() ([]byte, error) {
	type alias SessionTrajectoryProjection
	cp := alias(p)
	cp.Shown = NonNilSlice(cp.Shown)
	cp.Runs = NonNilSlice(cp.Runs)
	cp.StepDurations = NonNilSlice(cp.StepDurations)
	cp.StepMeta = NonNilSlice(cp.StepMeta)
	return json.Marshal(cp)
}

type ToolTarget struct {
	Path    string `json:"path"`
	Line    *int64 `json:"line,omitempty"`
	CanDiff bool   `json:"canDiff"`
}

type SessionCrewSnapshot struct {
	MaxConcurrent int                           `json:"maxConcurrent"`
	Members       []sessionmodel.CrewMemberItem `json:"members"`
}

func (s SessionCrewSnapshot) MarshalJSON() ([]byte, error) {
	type alias SessionCrewSnapshot
	cp := alias(s)
	cp.Members = NonNilSlice(cp.Members)
	return json.Marshal(cp)
}

type SessionCrewInput struct {
	Id string `json:"id"`
}

type SessionCrewSendInput struct {
	Id       string                         `json:"id"`
	MemberId string                         `json:"memberId"`
	Message  string                         `json:"message"`
	Mode     *sessionmodel.CrewDeliveryMode `json:"mode,omitempty"`
}

type SessionCrewSendResult struct {
	Accepted bool                           `json:"accepted"`
	Landed   *sessionmodel.CrewDeliveryMode `json:"landed,omitempty"`
	Code     *string                        `json:"code,omitempty"`
	Reason   *string                        `json:"reason,omitempty"`
}

type SessionCrewStopInput struct {
	Id       string `json:"id"`
	MemberId string `json:"memberId"`
	Close    *bool  `json:"close,omitempty"`
}

type SessionCrewStopResult struct {
	Stopped bool    `json:"stopped"`
	Reason  *string `json:"reason,omitempty"`
}

type SessionEventPage struct {
	Events     []SessionEvent              `json:"events"`
	HasMore    bool                        `json:"hasMore"`
	OldestSeq  *int64                      `json:"oldestSeq,omitempty"`
	NewestSeq  *int64                      `json:"newestSeq,omitempty"`
	Trajectory SessionTrajectoryProjection `json:"trajectory"`
	Crew       *SessionCrewSnapshot        `json:"crew,omitempty"`
}

func (p SessionEventPage) MarshalJSON() ([]byte, error) {
	type alias SessionEventPage
	cp := alias(p)
	cp.Events = NonNilSlice(cp.Events)
	return json.Marshal(cp)
}

type SessionContextFile struct {
	Path      string `json:"path"`
	StartLine *int64 `json:"startLine,omitempty"`
	EndLine   *int64 `json:"endLine,omitempty"`
}

type SessionOpenWorkspaceInput struct {
	SessionId      *string                `json:"sessionId,omitempty"`
	ProjectId      *ProjectId             `json:"projectId,omitempty"`
	MachineId      *string                `json:"machineId,omitempty"`
	Runtime        string                 `json:"runtime"`
	Profile        *string                `json:"profile,omitempty"`
	Cwd            *string                `json:"cwd,omitempty"`
	Repository     *string                `json:"repository,omitempty"`
	Repositories   []string               `json:"repositories,omitempty"`
	Repo           *string                `json:"repo,omitempty"`
	Model          *string                `json:"model,omitempty"`
	Effort         *string                `json:"effort,omitempty"`
	PermissionMode *SessionPermissionMode `json:"permissionMode,omitempty"`
	UserQuestions  *bool                  `json:"userQuestions,omitempty"`
	Title          *string                `json:"title,omitempty"`
}

type SessionCloseWorkspaceInput struct {
	Id string `json:"id"`
}

type SessionWorkspace struct {
	Id             SessionId             `json:"id"`
	Session        Session               `json:"session"`
	Title          *string               `json:"title,omitempty"`
	Model          *string               `json:"model,omitempty"`
	Effort         *string               `json:"effort,omitempty"`
	PermissionMode SessionPermissionMode `json:"permissionMode"`
	UserQuestions  *bool                 `json:"userQuestions,omitempty"`
}

type SessionSendInput struct {
	InteractiveUI bool                  `json:"interactiveUI,omitempty"`
	Id            string                `json:"id"`
	Text          string                `json:"text"`
	Attachments   *[]string             `json:"attachments,omitempty"`
	ContextFiles  *[]SessionContextFile `json:"contextFiles,omitempty"`
	SendKey       *string               `json:"sendKey,omitempty"`
}

type SessionRespondPermissionInput struct {
	Id        string                    `json:"id"`
	RequestId string                    `json:"requestId"`
	Decision  SessionPermissionDecision `json:"decision"`
	Message   *string                   `json:"message,omitempty"`
}

type SessionRespondInteractionInput struct {
	Id        string                               `json:"id"`
	RequestId string                               `json:"requestId"`
	Cancelled *bool                                `json:"cancelled,omitempty"`
	Answers   map[string]SessionQuestionItemAnswer `json:"answers,omitempty"`
}

type SessionSetConfigInput struct {
	Id             string                 `json:"id"`
	Runtime        *string                `json:"runtime,omitempty"`
	MachineId      *string                `json:"machineId,omitempty"`
	Model          *string                `json:"model,omitempty"`
	Effort         *string                `json:"effort,omitempty"`
	PermissionMode *SessionPermissionMode `json:"permissionMode,omitempty"`
	UserQuestions  *bool                  `json:"userQuestions,omitempty"`
}

type SessionChildToolCall struct {
	Name string  `json:"name"`
	Args *string `json:"args,omitempty"`
}

type SessionChildStep struct {
	StepIndex       int64                         `json:"stepIndex"`
	Source          sessionmodel.ChildStepSource  `json:"source"`
	Kind            sessionmodel.ChildStepKind    `json:"kind"`
	Status          *sessionmodel.ChildStepStatus `json:"status,omitempty"`
	CreatedAt       *string                       `json:"createdAt,omitempty"`
	Model           *string                       `json:"model,omitempty"`
	Thinking        *string                       `json:"thinking,omitempty"`
	Content         *string                       `json:"content,omitempty"`
	Error           *string                       `json:"error,omitempty"`
	ToolCalls       []SessionChildToolCall        `json:"toolCalls"`
	InputTokens     *int64                        `json:"inputTokens,omitempty"`
	CacheReadTokens *int64                        `json:"cacheReadTokens,omitempty"`
	OutputTokens    *int64                        `json:"outputTokens,omitempty"`
}

func (s SessionChildStep) MarshalJSON() ([]byte, error) {
	type alias SessionChildStep
	cp := alias(s)
	cp.ToolCalls = NonNilSlice(cp.ToolCalls)
	return json.Marshal(cp)
}

type SessionChildTranscriptInput struct {
	Id             string `json:"id"`
	ConversationId string `json:"conversationId"`
	Limit          *int64 `json:"limit,omitempty"`
}

type SessionChildTranscript struct {
	ConversationId string             `json:"conversationId"`
	Steps          []SessionChildStep `json:"steps"`
}

func (t SessionChildTranscript) MarshalJSON() ([]byte, error) {
	type alias SessionChildTranscript
	cp := alias(t)
	cp.Steps = NonNilSlice(cp.Steps)
	return json.Marshal(cp)
}

type SessionCompactInput struct {
	Id string `json:"id"`
}

type SessionCompactResult struct {
	Id        string  `json:"id"`
	Compacted bool    `json:"compacted"`
	Summary   *string `json:"summary,omitempty"`
	Reason    *string `json:"reason,omitempty"`
}

type SessionRunCodeInput struct {
	Id        string    `json:"id"`
	Script    string    `json:"script"`
	Seed      *JsNumber `json:"seed,omitempty"`
	TimeoutMs *int64    `json:"timeoutMs,omitempty"`
	MaxSteps  *int64    `json:"maxSteps,omitempty"`
}

type SessionRunCodeResult struct {
	Id             string `json:"id"`
	TaskId         string `json:"taskId"`
	OutputJson     string `json:"outputJson"`
	ExecutedSteps  int64  `json:"executedSteps"`
	ReplayedCalls  int64  `json:"replayedCalls"`
	ReplayedSleeps int64  `json:"replayedSleeps"`
	VirtualNowMs   int64  `json:"virtualNowMs"`
}

type SessionEvalRequest struct {
	Id   *string  `json:"id,omitempty"`
	On   JsNumber `json:"on"`
	Want string   `json:"want"`
}

type SessionEval struct {
	Id   string `json:"id"`
	File string `json:"file"`
}

type SessionApprovalListInput struct {
	Id *string `json:"id,omitempty"`
}

type SessionApproval struct {
	Id            string `json:"id"`
	TaskId        string `json:"taskId"`
	ToolCallId    string `json:"toolCallId"`
	ToolName      string `json:"toolName"`
	ArgumentsJson string `json:"argumentsJson"`
	Reason        string `json:"reason"`
	RequestedAtMs int64  `json:"requestedAtMs"`
}

type SessionApprovalResolveInput struct {
	Id         string  `json:"id"`
	TaskId     string  `json:"taskId"`
	ToolCallId string  `json:"toolCallId"`
	Approved   bool    `json:"approved"`
	Reason     *string `json:"reason,omitempty"`
}

type SessionWatchPayload struct {
	Id       string `json:"id"`
	AfterSeq *int64 `json:"afterSeq,omitempty"`
}

type SessionWatchEventKind string

const (
	SessionWatchEventKindState   SessionWatchEventKind = "state"
	SessionWatchEventKindHistory SessionWatchEventKind = "history"
	SessionWatchEventKindEvent   SessionWatchEventKind = "event"
	SessionWatchEventKindMissing SessionWatchEventKind = "missing"
)

type SessionWatchEventState struct {
	Session             Session                     `json:"session"`
	Title               *string                     `json:"title,omitempty"`
	Model               *string                     `json:"model,omitempty"`
	Effort              *string                     `json:"effort,omitempty"`
	PermissionMode      SessionPermissionMode       `json:"permissionMode"`
	PendingPermissions  []SessionPermissionRequest  `json:"pendingPermissions"`
	PendingInteractions []SessionInteractionRequest `json:"pendingInteractions"`
	Tokens              *EventTokens                `json:"tokens,omitempty"`
	Swarm               json.RawMessage             `json:"swarm,omitempty"`
	Commands            []json.RawMessage           `json:"commands"`
}
type SessionWatchEventHistory struct {
	Session    SessionId       `json:"session"`
	Projection json.RawMessage `json:"projection"`
}
type SessionWatchEventEvent struct {
	Session SessionId       `json:"session"`
	Event   SessionEvent    `json:"event"`
	Delta   json.RawMessage `json:"delta"`
}
type SessionWatchEventMissing struct {
	Session SessionId `json:"session"`
}

type SessionWatchEvent struct {
	Kind    SessionWatchEventKind     `json:"kind"`
	State   *SessionWatchEventState   `json:"-"`
	History *SessionWatchEventHistory `json:"-"`
	Event   *SessionWatchEventEvent   `json:"-"`
	Missing *SessionWatchEventMissing `json:"-"`
}

func (s SessionWatchEventState) MarshalJSON() ([]byte, error) {
	type alias SessionWatchEventState
	s.PendingPermissions = NonNilSlice(s.PendingPermissions)
	s.PendingInteractions = NonNilSlice(s.PendingInteractions)
	s.Commands = NonNilSlice(s.Commands)
	return json.Marshal(alias(s))
}

func (e SessionWatchEvent) MarshalJSON() ([]byte, error) {
	switch e.Kind {
	case SessionWatchEventKindState:
		return MarshalTagged("SessionWatchEvent", "kind", e.Kind, e.State)
	case SessionWatchEventKindHistory:
		return MarshalTaggedOpt("kind", e.Kind, e.History)
	case SessionWatchEventKindEvent:
		return MarshalTaggedOpt("kind", e.Kind, e.Event)
	case SessionWatchEventKindMissing:
		return MarshalTaggedOpt("kind", e.Kind, e.Missing)
	default:
		return nil, fmt.Errorf("SessionWatchEvent: invalid kind %q", e.Kind)
	}
}

func (e *SessionWatchEvent) UnmarshalJSON(data []byte) error {
	kind, err := UnmarshalKindTag[SessionWatchEventKind](data)
	if err != nil {
		return err
	}
	*e = SessionWatchEvent{Kind: kind}
	switch kind {
	case SessionWatchEventKindState:
		return UnmarshalTagged(data, &e.State)
	case SessionWatchEventKindHistory:
		return UnmarshalTagged(data, &e.History)
	case SessionWatchEventKindEvent:
		return UnmarshalTagged(data, &e.Event)
	case SessionWatchEventKindMissing:
		return UnmarshalTagged(data, &e.Missing)
	default:
		return fmt.Errorf("SessionWatchEvent: invalid kind %q", kind)
	}
}
