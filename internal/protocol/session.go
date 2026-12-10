package protocol

import (
	"encoding/json"
	"fmt"
	"strings"
)

type SessionAction string

const (
	SessionActionRunCommand   SessionAction = "run_command"
	SessionActionReadFile     SessionAction = "read_file"
	SessionActionEditFile     SessionAction = "edit_file"
	SessionActionSearch       SessionAction = "search"
	SessionActionWeb          SessionAction = "web"
	SessionActionMcp          SessionAction = "mcp"
	SessionActionWait         SessionAction = "wait"
	SessionActionOther        SessionAction = "other"
	SessionActionThinking     SessionAction = "thinking"
	SessionActionSpeakingText SessionAction = "speaking_text"
	SessionActionNone         SessionAction = "none"
)

var AllSessionActions = []SessionAction{
	SessionActionRunCommand, SessionActionReadFile, SessionActionEditFile, SessionActionSearch,
	SessionActionWeb, SessionActionMcp, SessionActionWait, SessionActionOther,
	SessionActionThinking, SessionActionSpeakingText, SessionActionNone,
}

func ParseSessionAction(s string) (SessionAction, bool) {
	switch SessionAction(s) {
	case SessionActionRunCommand, SessionActionReadFile, SessionActionEditFile, SessionActionSearch,
		SessionActionWeb, SessionActionMcp, SessionActionWait, SessionActionOther,
		SessionActionThinking, SessionActionSpeakingText, SessionActionNone:
		return SessionAction(s), true
	default:
		return "", false
	}
}

func (a *SessionAction) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "SessionAction", ParseSessionAction, a)
}

type PhaseKind string

const (
	PhaseKindWorking PhaseKind = "working"
	PhaseKindResting PhaseKind = "resting"
	PhaseKindDone    PhaseKind = "done"
	PhaseKindFailed  PhaseKind = "failed"
	PhaseKindClosed  PhaseKind = "closed"
)

var AllPhaseKinds = []PhaseKind{PhaseKindWorking, PhaseKindResting, PhaseKindDone, PhaseKindFailed, PhaseKindClosed}

func ParsePhaseKind(s string) (PhaseKind, bool) {
	switch PhaseKind(s) {
	case PhaseKindWorking, PhaseKindResting, PhaseKindDone, PhaseKindFailed, PhaseKindClosed:
		return PhaseKind(s), true
	default:
		return "", false
	}
}

func (k PhaseKind) I18nKey() string { return "web.session.hub.status." + string(k) }

func (k *PhaseKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "PhaseKind", ParsePhaseKind, k)
}

type PhaseTone string

const (
	PhaseToneWater PhaseTone = "water"
	PhaseToneWheat PhaseTone = "wheat"
	PhaseToneLeaf  PhaseTone = "leaf"
	PhaseToneBerry PhaseTone = "berry"
	PhaseToneMuted PhaseTone = "muted"
)

func ParsePhaseTone(s string) (PhaseTone, bool) {
	switch PhaseTone(s) {
	case PhaseToneWater, PhaseToneWheat, PhaseToneLeaf, PhaseToneBerry, PhaseToneMuted:
		return PhaseTone(s), true
	default:
		return "", false
	}
}

func (t *PhaseTone) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "PhaseTone", ParsePhaseTone, t)
}

type PhaseSpec struct {
	Kind    PhaseKind `json:"kind"`
	Tone    PhaseTone `json:"tone"`
	Icon    string    `json:"icon"`
	I18nKey string    `json:"i18nKey"`
}

var phaseSpecs = [5]PhaseSpec{
	{Kind: PhaseKindWorking, Tone: PhaseToneWater, Icon: "bolt", I18nKey: PhaseKindWorking.I18nKey()},
	{Kind: PhaseKindResting, Tone: PhaseToneWheat, Icon: "wait", I18nKey: PhaseKindResting.I18nKey()},
	{Kind: PhaseKindDone, Tone: PhaseToneLeaf, Icon: "check", I18nKey: PhaseKindDone.I18nKey()},
	{Kind: PhaseKindFailed, Tone: PhaseToneBerry, Icon: "cross", I18nKey: PhaseKindFailed.I18nKey()},
	{Kind: PhaseKindClosed, Tone: PhaseToneMuted, Icon: "wait", I18nKey: PhaseKindClosed.I18nKey()},
}

func AllPhaseSpecs() []PhaseSpec {
	out := make([]PhaseSpec, len(phaseSpecs))
	copy(out, phaseSpecs[:])
	return out
}

func (k PhaseKind) Spec() PhaseSpec {
	switch k {
	case PhaseKindWorking:
		return phaseSpecs[0]
	case PhaseKindResting:
		return phaseSpecs[1]
	case PhaseKindDone:
		return phaseSpecs[2]
	case PhaseKindFailed:
		return phaseSpecs[3]
	case PhaseKindClosed:
		return phaseSpecs[4]
	default:
		return phaseSpecs[1]
	}
}

type Doing struct {
	Action SessionAction `json:"action"`
	Label  string        `json:"label"`
}

type DoingView struct {
	Action     SessionAction `json:"action"`
	Label      string        `json:"label"`
	ActionText string        `json:"actionText"`
}

type PhaseWorking struct {
	Since      int64  `json:"since"`
	QuietSince *int64 `json:"quietSince,omitempty"`
	Retry      *Retry `json:"retry,omitempty"`
	Doing      Doing  `json:"doing"`
}

type PhaseWorkingView struct {
	Since      int64     `json:"since"`
	QuietSince *int64    `json:"quietSince,omitempty"`
	Retry      *Retry    `json:"retry,omitempty"`
	Doing      DoingView `json:"doing"`
}

type PhaseDone struct{}
type PhaseFailed struct{}
type PhaseResting struct{}

type SessionClose string

const (
	SessionCloseMerged    SessionClose = "merged"
	SessionCloseCompleted SessionClose = "completed"
	SessionCloseDismissed SessionClose = "dismissed"
	SessionCloseLost      SessionClose = "lost"
)

func ParseSessionClose(s string) (SessionClose, bool) {
	switch SessionClose(s) {
	case SessionCloseMerged, SessionCloseCompleted, SessionCloseDismissed, SessionCloseLost:
		return SessionClose(s), true
	default:
		return "", false
	}
}

func (c *SessionClose) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "SessionClose", ParseSessionClose, c)
}

type PhaseClosed struct {
	At     int64        `json:"at"`
	Closed SessionClose `json:"closed"`
}

type Phase struct {
	Tag     PhaseKind     `json:"_tag"`
	Working *PhaseWorking `json:"-"`
	Done    *PhaseDone    `json:"-"`
	Failed  *PhaseFailed  `json:"-"`
	Resting *PhaseResting `json:"-"`
	Closed  *PhaseClosed  `json:"-"`
}

func NewPhaseWorking(since int64, action SessionAction, label string) Phase {
	return Phase{
		Tag: PhaseKindWorking,
		Working: &PhaseWorking{
			Since: since,
			Doing: Doing{Action: action, Label: label},
		},
	}
}

func NewPhaseDone() Phase    { return Phase{Tag: PhaseKindDone, Done: &PhaseDone{}} }
func NewPhaseFailed() Phase  { return Phase{Tag: PhaseKindFailed, Failed: &PhaseFailed{}} }
func NewPhaseResting() Phase { return Phase{Tag: PhaseKindResting, Resting: &PhaseResting{}} }
func NewPhaseClosed(at int64, closed SessionClose) Phase {
	return Phase{Tag: PhaseKindClosed, Closed: &PhaseClosed{At: at, Closed: closed}}
}

func (p Phase) IsWorking() bool { return p.Tag == PhaseKindWorking }

func (p Phase) MarshalJSON() ([]byte, error) {
	switch p.Tag {
	case PhaseKindWorking:
		if p.Working == nil {
			return nil, fmt.Errorf("Phase(working): nil payload")
		}
		return json.Marshal(struct {
			Tag PhaseKind `json:"_tag"`
			*PhaseWorking
		}{p.Tag, p.Working})
	case PhaseKindDone, PhaseKindFailed, PhaseKindResting:
		return json.Marshal(struct {
			Tag PhaseKind `json:"_tag"`
		}{p.Tag})
	case PhaseKindClosed:
		if p.Closed == nil {
			return nil, fmt.Errorf("Phase(closed): nil payload")
		}
		return json.Marshal(struct {
			Tag PhaseKind `json:"_tag"`
			*PhaseClosed
		}{p.Tag, p.Closed})
	default:
		return nil, fmt.Errorf("Phase: invalid _tag %q", p.Tag)
	}
}

func (p *Phase) UnmarshalJSON(data []byte) error {
	var tag struct {
		Tag PhaseKind `json:"_tag"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*p = Phase{Tag: tag.Tag}
	switch tag.Tag {
	case PhaseKindWorking:
		var v PhaseWorking
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.Working = &v
	case PhaseKindDone:
		p.Done = &PhaseDone{}
	case PhaseKindFailed:
		p.Failed = &PhaseFailed{}
	case PhaseKindResting:
		p.Resting = &PhaseResting{}
	case PhaseKindClosed:
		var v PhaseClosed
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.Closed = &v
	default:
		return fmt.Errorf("Phase: invalid _tag %q", tag.Tag)
	}
	return nil
}

type PhaseView struct {
	Tag     PhaseKind         `json:"_tag"`
	Working *PhaseWorkingView `json:"-"`
	Done    *PhaseDone        `json:"-"`
	Failed  *PhaseFailed      `json:"-"`
	Resting *PhaseResting     `json:"-"`
	Closed  *PhaseClosed      `json:"-"`
}

func (p PhaseView) MarshalJSON() ([]byte, error) {
	switch p.Tag {
	case PhaseKindWorking:
		if p.Working == nil {
			return nil, fmt.Errorf("PhaseView(working): nil payload")
		}
		return json.Marshal(struct {
			Tag PhaseKind `json:"_tag"`
			*PhaseWorkingView
		}{p.Tag, p.Working})
	case PhaseKindDone, PhaseKindFailed, PhaseKindResting:
		return json.Marshal(struct {
			Tag PhaseKind `json:"_tag"`
		}{p.Tag})
	case PhaseKindClosed:
		if p.Closed == nil {
			return nil, fmt.Errorf("PhaseView(closed): nil payload")
		}
		return json.Marshal(struct {
			Tag PhaseKind `json:"_tag"`
			*PhaseClosed
		}{p.Tag, p.Closed})
	default:
		return nil, fmt.Errorf("PhaseView: invalid _tag %q", p.Tag)
	}
}

func (p *PhaseView) UnmarshalJSON(data []byte) error {
	var tag struct {
		Tag PhaseKind `json:"_tag"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*p = PhaseView{Tag: tag.Tag}
	switch tag.Tag {
	case PhaseKindWorking:
		var v PhaseWorkingView
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.Working = &v
	case PhaseKindDone:
		p.Done = &PhaseDone{}
	case PhaseKindFailed:
		p.Failed = &PhaseFailed{}
	case PhaseKindResting:
		p.Resting = &PhaseResting{}
	case PhaseKindClosed:
		var v PhaseClosed
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.Closed = &v
	default:
		return fmt.Errorf("PhaseView: invalid _tag %q", tag.Tag)
	}
	return nil
}

type PhaseRestingOnly struct{}

func (PhaseRestingOnly) MarshalJSON() ([]byte, error) {
	return []byte(`{"_tag":"resting"}`), nil
}

func (*PhaseRestingOnly) UnmarshalJSON(data []byte) error {
	var tag struct {
		Tag PhaseKind `json:"_tag"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	if tag.Tag != PhaseKindResting {
		return fmt.Errorf("PhaseRestingOnly: expected _tag=resting, got %q", tag.Tag)
	}
	return nil
}

type IssueAnswer struct {
	Conclusion string   `json:"conclusion"`
	Evidence   []string `json:"evidence"`
	Unsure     []string `json:"unsure"`
	Next       []string `json:"next"`
}

func (a IssueAnswer) MarshalJSON() ([]byte, error) {
	type alias IssueAnswer
	cp := alias(a)
	cp.Evidence = NonNilSlice(cp.Evidence)
	cp.Unsure = NonNilSlice(cp.Unsure)
	cp.Next = NonNilSlice(cp.Next)
	return json.Marshal(cp)
}

type LastRun struct {
	NeedsReconciliation bool         `json:"needsReconciliation,omitempty"`
	Outcome             Outcome      `json:"outcome"`
	Summary             string       `json:"summary"`
	At                  int64        `json:"at"`
	Spent               *Spent       `json:"spent,omitempty"`
	Answer              *IssueAnswer `json:"answer,omitempty"`
	Fix                 *Missing     `json:"fix,omitempty"`
}

type ToolConnectionStatus string

const (
	ToolConnectionStatusUnknown   ToolConnectionStatus = "unknown"
	ToolConnectionStatusStarting  ToolConnectionStatus = "starting"
	ToolConnectionStatusReady     ToolConnectionStatus = "ready"
	ToolConnectionStatusFailed    ToolConnectionStatus = "failed"
	ToolConnectionStatusCancelled ToolConnectionStatus = "cancelled"
)

func ParseToolConnectionStatus(s string) (ToolConnectionStatus, bool) {
	switch ToolConnectionStatus(s) {
	case ToolConnectionStatusUnknown, ToolConnectionStatusStarting, ToolConnectionStatusReady, ToolConnectionStatusFailed, ToolConnectionStatusCancelled:
		return ToolConnectionStatus(s), true
	default:
		return "", false
	}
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
	switch SubagentStatus(s) {
	case SubagentStatusPendingInit, SubagentStatusRunning, SubagentStatusInterrupted,
		SubagentStatusCompleted, SubagentStatusErrored, SubagentStatusShutdown, SubagentStatusNotFound:
		return SubagentStatus(s), true
	default:
		return "", false
	}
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
	switch SubagentStepStatus(s) {
	case SubagentStepStatusPending, SubagentStepStatusInProgress, SubagentStepStatusCompleted:
		return SubagentStepStatus(s), true
	default:
		return "", false
	}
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

type SessionController string

const (
	SessionControllerUser       SessionController = "user"
	SessionControllerIssueBoard SessionController = "issueBoard"
	SessionControllerChannel    SessionController = "channel"
	SessionControllerDaemon     SessionController = "daemon"
)

func ParseSessionController(s string) (SessionController, bool) {
	switch SessionController(s) {
	case SessionControllerUser, SessionControllerIssueBoard, SessionControllerChannel, SessionControllerDaemon:
		return SessionController(s), true
	default:
		return "", false
	}
}

func (c *SessionController) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "SessionController", ParseSessionController, c)
}

type SessionMode string

const (
	SessionModeInteractive SessionMode = "interactive"
	SessionModeExecute     SessionMode = "execute"
	SessionModeDraft       SessionMode = "draft"
	SessionModeReview      SessionMode = "review"
	SessionModeCollaborate SessionMode = "collaborate"
	SessionModeDaemon      SessionMode = "daemon"
)

func ParseSessionMode(s string) (SessionMode, bool) {
	switch SessionMode(s) {
	case SessionModeInteractive, SessionModeExecute, SessionModeDraft, SessionModeReview, SessionModeCollaborate, SessionModeDaemon:
		return SessionMode(s), true
	default:
		return "", false
	}
}

func (m *SessionMode) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "SessionMode", ParseSessionMode, m)
}

type SessionSubjectKind string

const (
	SessionSubjectKindIssue        SessionSubjectKind = "issue"
	SessionSubjectKindChannel      SessionSubjectKind = "channel"
	SessionSubjectKindWorkspace    SessionSubjectKind = "workspace"
	SessionSubjectKindProject      SessionSubjectKind = "project"
	SessionSubjectKindOrchestrator SessionSubjectKind = "orchestrator"
)

type SessionSubject struct {
	Kind    SessionSubjectKind `json:"kind"`
	Id      string             `json:"id,omitempty"`
	Repo    string             `json:"repo,omitempty"`
	AgentId string             `json:"agentId,omitempty"`
}

func SessionSubjectIssue(id IssueId) SessionSubject {
	return SessionSubject{Kind: SessionSubjectKindIssue, Id: id}
}
func SessionSubjectChannel(id string) SessionSubject {
	return SessionSubject{Kind: SessionSubjectKindChannel, Id: id}
}
func SessionSubjectWorkspace(repo string) SessionSubject {
	return SessionSubject{Kind: SessionSubjectKindWorkspace, Repo: repo}
}
func SessionSubjectOrchestrator(agentId string) SessionSubject {
	return SessionSubject{Kind: SessionSubjectKindOrchestrator, AgentId: agentId}
}

func (s SessionSubject) MarshalJSON() ([]byte, error) {
	switch s.Kind {
	case SessionSubjectKindIssue, SessionSubjectKindChannel, SessionSubjectKindProject:
		return json.Marshal(struct {
			Kind SessionSubjectKind `json:"kind"`
			Id   string             `json:"id"`
		}{s.Kind, s.Id})
	case SessionSubjectKindWorkspace:
		return json.Marshal(struct {
			Kind SessionSubjectKind `json:"kind"`
			Repo string             `json:"repo"`
		}{s.Kind, s.Repo})
	case SessionSubjectKindOrchestrator:
		return json.Marshal(struct {
			Kind    SessionSubjectKind `json:"kind"`
			AgentId string             `json:"agentId"`
		}{s.Kind, s.AgentId})
	default:
		return nil, fmt.Errorf("SessionSubject: invalid kind %q", s.Kind)
	}
}

func (s *SessionSubject) UnmarshalJSON(data []byte) error {
	var raw struct {
		Kind    SessionSubjectKind `json:"kind"`
		Id      string             `json:"id"`
		Repo    string             `json:"repo"`
		AgentId string             `json:"agentId"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch raw.Kind {
	case SessionSubjectKindIssue, SessionSubjectKindChannel, SessionSubjectKindProject:
		*s = SessionSubject{Kind: raw.Kind, Id: raw.Id}
	case SessionSubjectKindWorkspace:
		*s = SessionSubject{Kind: raw.Kind, Repo: raw.Repo}
	case SessionSubjectKindOrchestrator:
		*s = SessionSubject{Kind: raw.Kind, AgentId: raw.AgentId}
	default:
		return fmt.Errorf("SessionSubject: invalid kind %q", raw.Kind)
	}
	return nil
}

type ExecutionPolicyKind string

const (
	ExecutionPolicyKindDirectCwd  ExecutionPolicyKind = "directCwd"
	ExecutionPolicyKindSandboxDir ExecutionPolicyKind = "sandboxDir"
)

type ExecutionPolicy struct {
	Kind           ExecutionPolicyKind   `json:"kind"`
	Repo           *string               `json:"repo,omitempty"`
	PermissionMode SessionPermissionMode `json:"permissionMode,omitempty"`
}

func ExecutionPolicyDirectCwd(repo *string, mode SessionPermissionMode) ExecutionPolicy {
	return ExecutionPolicy{Kind: ExecutionPolicyKindDirectCwd, Repo: repo, PermissionMode: mode}
}

func ExecutionPolicySandboxDir() ExecutionPolicy {
	return ExecutionPolicy{Kind: ExecutionPolicyKindSandboxDir}
}

func (p ExecutionPolicy) MarshalJSON() ([]byte, error) {
	switch p.Kind {
	case ExecutionPolicyKindDirectCwd:
		return json.Marshal(struct {
			Kind           ExecutionPolicyKind   `json:"kind"`
			Repo           *string               `json:"repo,omitempty"`
			PermissionMode SessionPermissionMode `json:"permissionMode"`
		}{p.Kind, p.Repo, p.PermissionMode})
	case ExecutionPolicyKindSandboxDir:
		return json.Marshal(struct {
			Kind ExecutionPolicyKind `json:"kind"`
		}{p.Kind})
	default:
		return nil, fmt.Errorf("ExecutionPolicy: invalid kind %q", p.Kind)
	}
}

func (p *ExecutionPolicy) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind ExecutionPolicyKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Kind {
	case ExecutionPolicyKindDirectCwd:
		var v struct {
			Repo           *string               `json:"repo,omitempty"`
			PermissionMode SessionPermissionMode `json:"permissionMode"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*p = ExecutionPolicy{Kind: tag.Kind, Repo: v.Repo, PermissionMode: v.PermissionMode}
	case ExecutionPolicyKindSandboxDir:
		*p = ExecutionPolicy{Kind: tag.Kind}
	default:
		return fmt.Errorf("ExecutionPolicy: invalid kind %q", tag.Kind)
	}
	return nil
}

type Session struct {
	Id              SessionId         `json:"id"`
	Controller      SessionController `json:"controller"`
	Role            *AgentRole        `json:"role,omitempty"`
	Subject         *SessionSubject   `json:"subject,omitempty"`
	Mode            *SessionMode      `json:"mode,omitempty"`
	Name            string            `json:"name"`
	Profile         *string           `json:"profile,omitempty"`
	Runtime         string            `json:"runtime"`
	Brief           string            `json:"brief"`
	Cwd             *string           `json:"cwd,omitempty"`
	Policy          ExecutionPolicy   `json:"policy"`
	Bindings        []ContextRef      `json:"bindings"`
	HiredAt         int64             `json:"hiredAt"`
	Runs            int64             `json:"runs"`
	LastRun         *LastRun          `json:"lastRun,omitempty"`
	Spent           *Spent            `json:"spent,omitempty"`
	Subagents       *SessionSubagents `json:"subagents,omitempty"`
	ToolConnections *[]ToolConnection `json:"toolConnections,omitempty"`
	Telemetry       *SessionTelemetry `json:"telemetry,omitempty"`
	Machine         *string           `json:"machine,omitempty"`
	Phase           Phase             `json:"phase"`
}

func (s Session) MarshalJSON() ([]byte, error) {
	type alias Session
	cp := alias(s)
	cp.Bindings = NonNilSlice(cp.Bindings)
	return json.Marshal(cp)
}

type SessionView struct {
	Id              SessionId         `json:"id"`
	Controller      SessionController `json:"controller"`
	Role            *AgentRole        `json:"role,omitempty"`
	Subject         *SessionSubject   `json:"subject,omitempty"`
	Mode            *SessionMode      `json:"mode,omitempty"`
	Name            string            `json:"name"`
	Profile         *string           `json:"profile,omitempty"`
	Runtime         string            `json:"runtime"`
	Brief           string            `json:"brief"`
	Cwd             *string           `json:"cwd,omitempty"`
	Policy          ExecutionPolicy   `json:"policy"`
	Bindings        []ContextRef      `json:"bindings"`
	HiredAt         int64             `json:"hiredAt"`
	Runs            int64             `json:"runs"`
	LastRun         *LastRun          `json:"lastRun,omitempty"`
	Spent           *Spent            `json:"spent,omitempty"`
	Subagents       *SessionSubagents `json:"subagents,omitempty"`
	ToolConnections *[]ToolConnection `json:"toolConnections,omitempty"`
	Telemetry       *SessionTelemetry `json:"telemetry,omitempty"`
	Machine         *string           `json:"machine,omitempty"`
	Phase           PhaseView         `json:"phase"`
	PhaseText       string            `json:"phaseText"`
	Issue           *IssueId          `json:"issue,omitempty"`
	Channel         *string           `json:"channel,omitempty"`
	ProjectId       *ProjectId        `json:"projectId,omitempty"`
	Repo            *string           `json:"repo,omitempty"`
	Repositories    []string          `json:"repositories,omitempty"`
	Orchestrator    bool              `json:"orchestrator,omitempty"`
	FreeUser        bool              `json:"freeUser,omitempty"`
}

func (s SessionView) MarshalJSON() ([]byte, error) {
	type alias SessionView
	cp := alias(s)
	cp.Bindings = NonNilSlice(cp.Bindings)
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
)

func ParseSessionEventType(s string) (SessionEventType, bool) {
	switch SessionEventType(s) {
	case SessionEventTypeRunStart, SessionEventTypeUserMessage, SessionEventTypeMemoryRecalled,
		SessionEventTypeAssistantThinking, SessionEventTypeAssistantMessage, SessionEventTypeToolCall,
		SessionEventTypeToolResult, SessionEventTypePermissionRequest, SessionEventTypePermissionResolved,
		SessionEventTypeInteractionRequest, SessionEventTypeInteractionResolved, SessionEventTypeLlmRetry,
		SessionEventTypeLlmUsage, SessionEventTypeRunError, SessionEventTypeRunEnd,
		SessionEventTypeContextCompacted, SessionEventTypeHookNotice:
		return SessionEventType(s), true
	default:
		return "", false
	}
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
	switch ToolAction(s) {
	case ToolActionRunCommand, ToolActionReadFile, ToolActionEditFile, ToolActionSearch,
		ToolActionWeb, ToolActionMcp, ToolActionWait, ToolActionOther:
		return ToolAction(s), true
	default:
		return "", false
	}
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
	SessionPermissionModeReadOnly    SessionPermissionMode = "readOnly"
	SessionPermissionModePlan        SessionPermissionMode = "plan"
)

func ParseSessionPermissionMode(s string) (SessionPermissionMode, bool) {
	switch SessionPermissionMode(s) {
	case SessionPermissionModeAsk, SessionPermissionModeAcceptEdits, SessionPermissionModeBypass, SessionPermissionModeReadOnly, SessionPermissionModePlan:
		return SessionPermissionMode(s), true
	default:
		return "", false
	}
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
	switch SessionPermissionDecision(s) {
	case SessionPermissionDecisionAllowOnce, SessionPermissionDecisionAllowAlways, SessionPermissionDecisionDeny:
		return SessionPermissionDecision(s), true
	default:
		return "", false
	}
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

type SessionInteractionOption struct {
	Id          string  `json:"id"`
	Label       string  `json:"label"`
	Description *string `json:"description,omitempty"`
	Warning     *string `json:"warning,omitempty"`
}

type SessionInteractionRequest struct {
	RequestId   string                     `json:"requestId"`
	Question    string                     `json:"question"`
	Options     []SessionInteractionOption `json:"options"`
	AllowCustom bool                       `json:"allowCustom"`
	Header      *string                    `json:"header,omitempty"`
	MultiSelect bool                       `json:"multiSelect"`
}

func (r SessionInteractionRequest) MarshalJSON() ([]byte, error) {
	type alias SessionInteractionRequest
	cp := alias(r)
	cp.Options = NonNilSlice(cp.Options)
	return json.Marshal(cp)
}

type SessionSlashCommand struct {
	Name         string  `json:"name"`
	Description  *string `json:"description,omitempty"`
	ArgumentHint *string `json:"argumentHint,omitempty"`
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
	Call                  *int64                        `json:"call,omitempty"`
	Action                *ToolAction                   `json:"action,omitempty"`
	ActionText            *string                       `json:"actionText,omitempty"`
	Tool                  *string                       `json:"tool,omitempty"`
	Input                 *string                       `json:"input,omitempty"`
	Output                *string                       `json:"output,omitempty"`
	Ok                    *bool                         `json:"ok,omitempty"`
	Attachments           *[]string                     `json:"attachments,omitempty"`
	SendKey               *string                       `json:"sendKey,omitempty"`
	Connection            *ToolConnection               `json:"connection,omitempty"`
	Permission            *SessionPermissionRequest     `json:"permission,omitempty"`
	Interaction           *SessionInteractionRequest    `json:"interaction,omitempty"`
	InteractionResolution *SessionInteractionResolution `json:"interactionResolution,omitempty"`
	Tokens                *EventTokens                  `json:"tokens,omitempty"`
	Fix                   *Missing                      `json:"fix,omitempty"`
	Outcome               *Outcome                      `json:"outcome,omitempty"`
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
	e.Text = f(e.Text)
	switch e.Type {
	case SessionEventTypeToolCall:
		if e.Input != nil {
			v := f(*e.Input)
			e.Input = &v
		}
		if e.Output != nil {
			v := f(*e.Output)
			e.Output = &v
		}
	case SessionEventTypeToolResult:
		if e.Output != nil {
			v := f(*e.Output)
			e.Output = &v
		}
	case SessionEventTypePermissionRequest:
		if e.Input != nil {
			v := f(*e.Input)
			e.Input = &v
		}
		if e.Permission != nil {
			e.Permission.Summary = f(e.Permission.Summary)
			if e.Permission.Input != nil {
				v := f(*e.Permission.Input)
				e.Permission.Input = &v
			}
		}
	case SessionEventTypePermissionResolved:
		if e.Permission != nil {
			e.Permission.Summary = f(e.Permission.Summary)
			if e.Permission.Input != nil {
				v := f(*e.Permission.Input)
				e.Permission.Input = &v
			}
		}
	case SessionEventTypeInteractionRequest:
		if e.Interaction != nil {
			e.Interaction.Question = f(e.Interaction.Question)
			for i := range e.Interaction.Options {
				e.Interaction.Options[i].Label = f(e.Interaction.Options[i].Label)
				if e.Interaction.Options[i].Description != nil {
					v := f(*e.Interaction.Options[i].Description)
					e.Interaction.Options[i].Description = &v
				}
			}
		}
	case SessionEventTypeInteractionResolved:
		if e.InteractionResolution != nil && e.InteractionResolution.Choice != nil {
			v := f(*e.InteractionResolution.Choice)
			e.InteractionResolution.Choice = &v
		}
	}
}

func (e SessionEvent) MarshalJSON() ([]byte, error) {
	type base struct {
		Seq      int64            `json:"seq"`
		Revision int64            `json:"revision"`
		Time     int64            `json:"time"`
		Run      *string          `json:"run,omitempty"`
		Under    *int64           `json:"under,omitempty"`
		ThreadId *string          `json:"threadId,omitempty"`
		Type     SessionEventType `json:"type"`
		Text     string           `json:"text"`
	}
	b := base{Seq: e.Seq, Revision: e.Revision, Time: e.Time, Run: e.Run, Under: e.Under, ThreadId: e.ThreadId, Type: e.Type, Text: e.Text}
	switch e.Type {
	case SessionEventTypeRunStart, SessionEventTypeMemoryRecalled, SessionEventTypeAssistantThinking, SessionEventTypeAssistantMessage, SessionEventTypeLlmRetry:
		return json.Marshal(b)
	case SessionEventTypeUserMessage:
		return json.Marshal(struct {
			base
			Attachments *[]string `json:"attachments,omitempty"`
			SendKey     *string   `json:"sendKey,omitempty"`
		}{b, e.Attachments, e.SendKey})
	case SessionEventTypeToolCall:
		return json.Marshal(struct {
			base
			Action      *ToolAction     `json:"action,omitempty"`
			ActionText  *string         `json:"actionText,omitempty"`
			Tool        *string         `json:"tool,omitempty"`
			Input       *string         `json:"input,omitempty"`
			Output      *string         `json:"output,omitempty"`
			Ok          *bool           `json:"ok,omitempty"`
			Attachments *[]string       `json:"attachments,omitempty"`
			Connection  *ToolConnection `json:"connection,omitempty"`
		}{b, e.Action, e.ActionText, e.Tool, e.Input, e.Output, e.Ok, e.Attachments, e.Connection})
	case SessionEventTypeToolResult:
		return json.Marshal(struct {
			base
			Call        *int64    `json:"call,omitempty"`
			Output      *string   `json:"output,omitempty"`
			Ok          *bool     `json:"ok,omitempty"`
			Attachments *[]string `json:"attachments,omitempty"`
		}{b, e.Call, e.Output, e.Ok, e.Attachments})
	case SessionEventTypePermissionRequest:
		return json.Marshal(struct {
			base
			Tool       *string                   `json:"tool,omitempty"`
			Input      *string                   `json:"input,omitempty"`
			Permission *SessionPermissionRequest `json:"permission,omitempty"`
		}{b, e.Tool, e.Input, e.Permission})
	case SessionEventTypePermissionResolved:
		return json.Marshal(struct {
			base
			Ok         *bool                     `json:"ok,omitempty"`
			Input      *string                   `json:"input,omitempty"`
			Output     *string                   `json:"output,omitempty"`
			Permission *SessionPermissionRequest `json:"permission,omitempty"`
		}{b, e.Ok, e.Input, e.Output, e.Permission})
	case SessionEventTypeInteractionRequest:
		return json.Marshal(struct {
			base
			Interaction *SessionInteractionRequest `json:"interaction,omitempty"`
		}{b, e.Interaction})
	case SessionEventTypeInteractionResolved:
		return json.Marshal(struct {
			base
			Ok                    *bool                         `json:"ok,omitempty"`
			InteractionResolution *SessionInteractionResolution `json:"interactionResolution,omitempty"`
		}{b, e.Ok, e.InteractionResolution})
	case SessionEventTypeLlmUsage, SessionEventTypeContextCompacted:
		return json.Marshal(struct {
			base
			Tokens *EventTokens `json:"tokens,omitempty"`
		}{b, e.Tokens})
	case SessionEventTypeRunError:
		return json.Marshal(struct {
			base
			Connection *ToolConnection `json:"connection,omitempty"`
			Fix        *Missing        `json:"fix,omitempty"`
		}{b, e.Connection, e.Fix})
	case SessionEventTypeRunEnd:
		return json.Marshal(struct {
			base
			Outcome *Outcome `json:"outcome,omitempty"`
		}{b, e.Outcome})
	case SessionEventTypeHookNotice:
		return json.Marshal(struct {
			base
			Tool *string `json:"tool,omitempty"`
			Ok   *bool   `json:"ok,omitempty"`
		}{b, e.Tool, e.Ok})
	default:
		return nil, fmt.Errorf("SessionEvent: invalid type %q", e.Type)
	}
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
	switch RunTriggerKind(s) {
	case RunTriggerKindIssue, RunTriggerKindComment, RunTriggerKindCron, RunTriggerKindRefine, RunTriggerKindRuntime:
		return RunTriggerKind(s), true
	default:
		return "", false
	}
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
	switch TrajectoryWaterfallLane(s) {
	case TrajectoryWaterfallLaneAsked, TrajectoryWaterfallLaneModel, TrajectoryWaterfallLaneTool:
		return TrajectoryWaterfallLane(s), true
	default:
		return "", false
	}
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

type ActivityStep struct {
	Step       SessionEvent `json:"step"`
	DurationMs *int64       `json:"durationMs,omitempty"`
}

type ActivityEditedFile struct {
	Path    string `json:"path"`
	Line    *int64 `json:"line,omitempty"`
	CanDiff bool   `json:"canDiff"`
}

type ActivityCommandPreview struct {
	Seq     int64  `json:"seq"`
	Command string `json:"command"`
	Running bool   `json:"running"`
	Failed  bool   `json:"failed"`
}

type TodoStepStatus string

const (
	TodoStepStatusPending    TodoStepStatus = "pending"
	TodoStepStatusInProgress TodoStepStatus = "in_progress"
	TodoStepStatusDone       TodoStepStatus = "done"
	TodoStepStatusSkipped    TodoStepStatus = "skipped"
	TodoStepStatusFailed     TodoStepStatus = "failed"
)

func ParseTodoStepStatus(s string) (TodoStepStatus, bool) {
	switch TodoStepStatus(s) {
	case TodoStepStatusPending, TodoStepStatusInProgress, TodoStepStatusDone, TodoStepStatusSkipped, TodoStepStatusFailed:
		return TodoStepStatus(s), true
	default:
		return "", false
	}
}

func (s *TodoStepStatus) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "TodoStepStatus", ParseTodoStepStatus, s)
}

type TodoStep struct {
	Title  string         `json:"title"`
	Status TodoStepStatus `json:"status"`
}

type TodoChecklist struct {
	Seq             int64      `json:"seq"`
	Steps           []TodoStep `json:"steps"`
	DoneCount       int64      `json:"doneCount"`
	InProgressCount int64      `json:"inProgressCount"`
	FailedCount     int64      `json:"failedCount"`
	TotalCount      int64      `json:"totalCount"`
	ActiveStep      *TodoStep  `json:"activeStep,omitempty"`
}

func (c TodoChecklist) MarshalJSON() ([]byte, error) {
	type alias TodoChecklist
	cp := alias(c)
	cp.Steps = NonNilSlice(cp.Steps)
	return json.Marshal(cp)
}

type ActivitySummary struct {
	TotalSteps     int64                   `json:"totalSteps"`
	ThinkingCount  int64                   `json:"thinkingCount"`
	ReadCount      int64                   `json:"readCount"`
	SearchCount    int64                   `json:"searchCount"`
	EditCount      int64                   `json:"editCount"`
	CommandCount   int64                   `json:"commandCount"`
	OtherToolCount int64                   `json:"otherToolCount"`
	TotalTools     int64                   `json:"totalTools"`
	RunningCount   int64                   `json:"runningCount"`
	FailedCount    int64                   `json:"failedCount"`
	StartedAt      int64                   `json:"startedAt"`
	DurationMs     int64                   `json:"durationMs"`
	EditedFiles    []ActivityEditedFile    `json:"editedFiles"`
	LatestCommand  *ActivityCommandPreview `json:"latestCommand,omitempty"`
}

func (s ActivitySummary) MarshalJSON() ([]byte, error) {
	type alias ActivitySummary
	cp := alias(s)
	cp.EditedFiles = NonNilSlice(cp.EditedFiles)
	return json.Marshal(cp)
}

type ChatFeedItemKind string

const (
	ChatFeedItemKindStep     ChatFeedItemKind = "step"
	ChatFeedItemKindActivity ChatFeedItemKind = "activity"
	ChatFeedItemKindSubagent ChatFeedItemKind = "subagent"
)

type ChatFeedItemStep struct {
	Key        string       `json:"key"`
	Step       SessionEvent `json:"step"`
	DurationMs *int64       `json:"durationMs,omitempty"`
	Trailing   bool         `json:"trailing"`
}
type ChatFeedItemActivity struct {
	Key      string          `json:"key"`
	Steps    []ActivityStep  `json:"steps"`
	Summary  ActivitySummary `json:"summary"`
	Trailing bool            `json:"trailing"`
}
type ChatFeedItemSubagent struct {
	Key        string          `json:"key"`
	Task       SessionEvent    `json:"task"`
	DurationMs *int64          `json:"durationMs,omitempty"`
	Steps      []ActivityStep  `json:"steps"`
	Summary    ActivitySummary `json:"summary"`
	Trailing   bool            `json:"trailing"`
}

type ChatFeedItem struct {
	Kind     ChatFeedItemKind      `json:"kind"`
	Step     *ChatFeedItemStep     `json:"-"`
	Activity *ChatFeedItemActivity `json:"-"`
	Subagent *ChatFeedItemSubagent `json:"-"`
}

func (i ChatFeedItem) MarshalJSON() ([]byte, error) {
	switch i.Kind {
	case ChatFeedItemKindStep:
		return json.Marshal(struct {
			Kind ChatFeedItemKind `json:"kind"`
			*ChatFeedItemStep
		}{i.Kind, i.Step})
	case ChatFeedItemKindActivity:
		if i.Activity == nil {
			return nil, fmt.Errorf("ChatFeedItem(activity): nil")
		}
		return json.Marshal(struct {
			Kind     ChatFeedItemKind `json:"kind"`
			Key      string           `json:"key"`
			Steps    []ActivityStep   `json:"steps"`
			Summary  ActivitySummary  `json:"summary"`
			Trailing bool             `json:"trailing"`
		}{i.Kind, i.Activity.Key, NonNilSlice(i.Activity.Steps), i.Activity.Summary, i.Activity.Trailing})
	case ChatFeedItemKindSubagent:
		if i.Subagent == nil {
			return nil, fmt.Errorf("ChatFeedItem(subagent): nil")
		}
		return json.Marshal(struct {
			Kind       ChatFeedItemKind `json:"kind"`
			Key        string           `json:"key"`
			Task       SessionEvent     `json:"task"`
			DurationMs *int64           `json:"durationMs,omitempty"`
			Steps      []ActivityStep   `json:"steps"`
			Summary    ActivitySummary  `json:"summary"`
			Trailing   bool             `json:"trailing"`
		}{i.Kind, i.Subagent.Key, i.Subagent.Task, i.Subagent.DurationMs, NonNilSlice(i.Subagent.Steps), i.Subagent.Summary, i.Subagent.Trailing})
	default:
		return nil, fmt.Errorf("ChatFeedItem: invalid kind %q", i.Kind)
	}
}

func (i *ChatFeedItem) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind ChatFeedItemKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*i = ChatFeedItem{Kind: tag.Kind}
	switch tag.Kind {
	case ChatFeedItemKindStep:
		var v ChatFeedItemStep
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		i.Step = &v
	case ChatFeedItemKindActivity:
		var v ChatFeedItemActivity
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		i.Activity = &v
	case ChatFeedItemKindSubagent:
		var v ChatFeedItemSubagent
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		i.Subagent = &v
	default:
		return fmt.Errorf("ChatFeedItem: invalid kind %q", tag.Kind)
	}
	return nil
}

type TerminalColor string

const (
	TerminalColorBlack         TerminalColor = "black"
	TerminalColorRed           TerminalColor = "red"
	TerminalColorGreen         TerminalColor = "green"
	TerminalColorYellow        TerminalColor = "yellow"
	TerminalColorBlue          TerminalColor = "blue"
	TerminalColorMagenta       TerminalColor = "magenta"
	TerminalColorCyan          TerminalColor = "cyan"
	TerminalColorWhite         TerminalColor = "white"
	TerminalColorBrightBlack   TerminalColor = "brightBlack"
	TerminalColorBrightRed     TerminalColor = "brightRed"
	TerminalColorBrightGreen   TerminalColor = "brightGreen"
	TerminalColorBrightYellow  TerminalColor = "brightYellow"
	TerminalColorBrightBlue    TerminalColor = "brightBlue"
	TerminalColorBrightMagenta TerminalColor = "brightMagenta"
	TerminalColorBrightCyan    TerminalColor = "brightCyan"
	TerminalColorBrightWhite   TerminalColor = "brightWhite"
)

func ParseTerminalColor(s string) (TerminalColor, bool) {
	switch TerminalColor(s) {
	case TerminalColorBlack, TerminalColorRed, TerminalColorGreen, TerminalColorYellow,
		TerminalColorBlue, TerminalColorMagenta, TerminalColorCyan, TerminalColorWhite,
		TerminalColorBrightBlack, TerminalColorBrightRed, TerminalColorBrightGreen, TerminalColorBrightYellow,
		TerminalColorBrightBlue, TerminalColorBrightMagenta, TerminalColorBrightCyan, TerminalColorBrightWhite:
		return TerminalColor(s), true
	default:
		return "", false
	}
}

func (c *TerminalColor) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "TerminalColor", ParseTerminalColor, c)
}

type TerminalSpan struct {
	Text  string         `json:"text"`
	Color *TerminalColor `json:"color,omitempty"`
	Bold  bool           `json:"bold"`
	Dim   bool           `json:"dim"`
}

type TerminalLine struct {
	Spans []TerminalSpan `json:"spans"`
}

func (l TerminalLine) MarshalJSON() ([]byte, error) {
	type alias TerminalLine
	cp := alias(l)
	cp.Spans = NonNilSlice(cp.Spans)
	return json.Marshal(cp)
}

type ToolField struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type PlanOutcome string

const (
	PlanOutcomeWaiting      PlanOutcome = "waiting"
	PlanOutcomeApproved     PlanOutcome = "approved"
	PlanOutcomeKeptPlanning PlanOutcome = "keptPlanning"
)

func ParsePlanOutcome(s string) (PlanOutcome, bool) {
	switch PlanOutcome(s) {
	case PlanOutcomeWaiting, PlanOutcomeApproved, PlanOutcomeKeptPlanning:
		return PlanOutcome(s), true
	default:
		return "", false
	}
}

func (o *PlanOutcome) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "PlanOutcome", ParsePlanOutcome, o)
}

type ToolPreviewKind string

const (
	ToolPreviewKindEdit     ToolPreviewKind = "edit"
	ToolPreviewKindCommand  ToolPreviewKind = "command"
	ToolPreviewKindSubagent ToolPreviewKind = "subagent"
	ToolPreviewKindRead     ToolPreviewKind = "read"
	ToolPreviewKindFields   ToolPreviewKind = "fields"
	ToolPreviewKindPlan     ToolPreviewKind = "plan"
	ToolPreviewKindWeb      ToolPreviewKind = "web"
	ToolPreviewKindMcp      ToolPreviewKind = "mcp"
)

type ToolPreviewEdit struct {
	Path    string `json:"path"`
	Patch   string `json:"patch"`
	Added   int64  `json:"added"`
	Removed int64  `json:"removed"`
	Rows    int64  `json:"rows"`
	Created bool   `json:"created"`
}
type ToolPreviewCommand struct {
	Command     string         `json:"command"`
	Cwd         *string        `json:"cwd,omitempty"`
	Description *string        `json:"description,omitempty"`
	Background  bool           `json:"background"`
	Shell       *string        `json:"shell,omitempty"`
	ExitCode    *int64         `json:"exitCode,omitempty"`
	Output      []TerminalLine `json:"output"`
	HiddenLines int64          `json:"hiddenLines"`
}
type ToolPreviewSubagent struct {
	Description *string `json:"description,omitempty"`
	Prompt      string  `json:"prompt"`
	Agent       *string `json:"agent,omitempty"`
}
type ToolPreviewRead struct {
	Path string `json:"path"`
	Line *int64 `json:"line,omitempty"`
}
type ToolPreviewFields struct {
	Fields []ToolField `json:"fields"`
}
type ToolPreviewPlan struct {
	Plan     string      `json:"plan"`
	Outcome  PlanOutcome `json:"outcome"`
	Feedback *string     `json:"feedback,omitempty"`
}
type ToolPreviewWeb struct {
	Url     *string `json:"url,omitempty"`
	Query   *string `json:"query,omitempty"`
	Excerpt *string `json:"excerpt,omitempty"`
}
type ToolPreviewMcp struct {
	Server string      `json:"server"`
	Tool   string      `json:"tool"`
	Fields []ToolField `json:"fields"`
}

type ToolPreview struct {
	Kind     ToolPreviewKind      `json:"kind"`
	Edit     *ToolPreviewEdit     `json:"-"`
	Command  *ToolPreviewCommand  `json:"-"`
	Subagent *ToolPreviewSubagent `json:"-"`
	Read     *ToolPreviewRead     `json:"-"`
	Fields   *ToolPreviewFields   `json:"-"`
	Plan     *ToolPreviewPlan     `json:"-"`
	Web      *ToolPreviewWeb      `json:"-"`
	Mcp      *ToolPreviewMcp      `json:"-"`
}

func (p ToolPreview) MarshalJSON() ([]byte, error) {
	switch p.Kind {
	case ToolPreviewKindEdit:
		return json.Marshal(struct {
			Kind ToolPreviewKind `json:"kind"`
			*ToolPreviewEdit
		}{p.Kind, p.Edit})
	case ToolPreviewKindCommand:
		if p.Command == nil {
			return nil, fmt.Errorf("ToolPreview(command): nil")
		}
		cp := *p.Command
		cp.Output = NonNilSlice(cp.Output)
		return json.Marshal(struct {
			Kind ToolPreviewKind `json:"kind"`
			ToolPreviewCommand
		}{p.Kind, cp})
	case ToolPreviewKindSubagent:
		return json.Marshal(struct {
			Kind ToolPreviewKind `json:"kind"`
			*ToolPreviewSubagent
		}{p.Kind, p.Subagent})
	case ToolPreviewKindRead:
		return json.Marshal(struct {
			Kind ToolPreviewKind `json:"kind"`
			*ToolPreviewRead
		}{p.Kind, p.Read})
	case ToolPreviewKindFields:
		if p.Fields == nil {
			return nil, fmt.Errorf("ToolPreview(fields): nil")
		}
		return json.Marshal(struct {
			Kind   ToolPreviewKind `json:"kind"`
			Fields []ToolField     `json:"fields"`
		}{p.Kind, NonNilSlice(p.Fields.Fields)})
	case ToolPreviewKindPlan:
		return json.Marshal(struct {
			Kind ToolPreviewKind `json:"kind"`
			*ToolPreviewPlan
		}{p.Kind, p.Plan})
	case ToolPreviewKindWeb:
		return json.Marshal(struct {
			Kind ToolPreviewKind `json:"kind"`
			*ToolPreviewWeb
		}{p.Kind, p.Web})
	case ToolPreviewKindMcp:
		if p.Mcp == nil {
			return nil, fmt.Errorf("ToolPreview(mcp): nil")
		}
		cp := *p.Mcp
		cp.Fields = NonNilSlice(cp.Fields)
		return json.Marshal(struct {
			Kind ToolPreviewKind `json:"kind"`
			ToolPreviewMcp
		}{p.Kind, cp})
	default:
		return nil, fmt.Errorf("ToolPreview: invalid kind %q", p.Kind)
	}
}

func (p *ToolPreview) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind ToolPreviewKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*p = ToolPreview{Kind: tag.Kind}
	switch tag.Kind {
	case ToolPreviewKindEdit:
		var v ToolPreviewEdit
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.Edit = &v
	case ToolPreviewKindCommand:
		var v ToolPreviewCommand
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.Command = &v
	case ToolPreviewKindSubagent:
		var v ToolPreviewSubagent
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.Subagent = &v
	case ToolPreviewKindRead:
		var v ToolPreviewRead
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.Read = &v
	case ToolPreviewKindFields:
		var v ToolPreviewFields
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.Fields = &v
	case ToolPreviewKindPlan:
		var v ToolPreviewPlan
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.Plan = &v
	case ToolPreviewKindWeb:
		var v ToolPreviewWeb
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.Web = &v
	case ToolPreviewKindMcp:
		var v ToolPreviewMcp
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.Mcp = &v
	default:
		return fmt.Errorf("ToolPreview: invalid kind %q", tag.Kind)
	}
	return nil
}

type ToolTarget struct {
	Path    string `json:"path"`
	Line    *int64 `json:"line,omitempty"`
	CanDiff bool   `json:"canDiff"`
}

type ToolDetails struct {
	Headline       string `json:"headline"`
	FormattedInput string `json:"formattedInput"`
	OutputLines    int64  `json:"outputLines"`
}

type ChatTelemetry struct {
	CachedRead         int64  `json:"cachedRead"`
	UncachedInput      int64  `json:"uncachedInput"`
	TotalInput         int64  `json:"totalInput"`
	Output             int64  `json:"output"`
	Reasoning          int64  `json:"reasoning"`
	ContextUsed        int64  `json:"contextUsed"`
	ContextWindow      int64  `json:"contextWindow"`
	ContextPct         int64  `json:"contextPct"`
	CacheHitPct        int64  `json:"cacheHitPct"`
	Turns              int64  `json:"turns"`
	ToolCount          int64  `json:"toolCount"`
	HasData            bool   `json:"hasData"`
	CostMicros         int64  `json:"costMicros"`
	LastTurnCostMicros *int64 `json:"lastTurnCostMicros,omitempty"`
}

type BoardTextTokenKind string

const (
	BoardTextTokenKindText    BoardTextTokenKind = "text"
	BoardTextTokenKindMention BoardTextTokenKind = "mention"
	BoardTextTokenKindSeq     BoardTextTokenKind = "seq"
	BoardTextTokenKindTag     BoardTextTokenKind = "tag"
)

func ParseBoardTextTokenKind(s string) (BoardTextTokenKind, bool) {
	switch BoardTextTokenKind(s) {
	case BoardTextTokenKindText, BoardTextTokenKindMention, BoardTextTokenKindSeq, BoardTextTokenKindTag:
		return BoardTextTokenKind(s), true
	default:
		return "", false
	}
}

func (k *BoardTextTokenKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BoardTextTokenKind", ParseBoardTextTokenKind, k)
}

type BoardTextToken struct {
	Kind  BoardTextTokenKind `json:"kind"`
	Value string             `json:"value"`
}

type ChatToolStepProjection struct {
	Seq     int64          `json:"seq"`
	Target  *ToolTarget    `json:"target,omitempty"`
	Details ToolDetails    `json:"details"`
	Todo    *TodoChecklist `json:"todo,omitempty"`
	Preview *ToolPreview   `json:"preview,omitempty"`
}

type ChatSessionProjection struct {
	VisibleSteps []SessionEvent           `json:"visibleSteps"`
	FeedItems    []ChatFeedItem           `json:"feedItems"`
	LatestTodos  *TodoChecklist           `json:"latestTodos,omitempty"`
	Telemetry    ChatTelemetry            `json:"telemetry"`
	ToolEntries  []ChatToolStepProjection `json:"toolEntries"`
}

func (p ChatSessionProjection) MarshalJSON() ([]byte, error) {
	type alias ChatSessionProjection
	cp := alias(p)
	cp.VisibleSteps = NonNilSlice(cp.VisibleSteps)
	cp.FeedItems = NonNilSlice(cp.FeedItems)
	cp.ToolEntries = NonNilSlice(cp.ToolEntries)
	return json.Marshal(cp)
}

type ChatStepSplice struct {
	From  uint32         `json:"from"`
	Steps []SessionEvent `json:"steps"`
}

func (s ChatStepSplice) MarshalJSON() ([]byte, error) {
	type alias ChatStepSplice
	cp := alias(s)
	cp.Steps = NonNilSlice(cp.Steps)
	return json.Marshal(cp)
}

type ChatFeedSplice struct {
	From  uint32         `json:"from"`
	Items []ChatFeedItem `json:"items"`
}

func (s ChatFeedSplice) MarshalJSON() ([]byte, error) {
	type alias ChatFeedSplice
	cp := alias(s)
	cp.Items = NonNilSlice(cp.Items)
	return json.Marshal(cp)
}

type ChatToolSplice struct {
	From    uint32                   `json:"from"`
	Entries []ChatToolStepProjection `json:"entries"`
}

func (s ChatToolSplice) MarshalJSON() ([]byte, error) {
	type alias ChatToolSplice
	cp := alias(s)
	cp.Entries = NonNilSlice(cp.Entries)
	return json.Marshal(cp)
}

type ChatProjectionDelta struct {
	Visible     ChatStepSplice `json:"visible"`
	Feed        ChatFeedSplice `json:"feed"`
	Tools       ChatToolSplice `json:"tools"`
	LatestTodos *TodoChecklist `json:"latestTodos,omitempty"`
	Telemetry   ChatTelemetry  `json:"telemetry"`
}

type SessionEventPage struct {
	Events     []SessionEvent              `json:"events"`
	HasMore    bool                        `json:"hasMore"`
	OldestSeq  *int64                      `json:"oldestSeq,omitempty"`
	NewestSeq  *int64                      `json:"newestSeq,omitempty"`
	Trajectory SessionTrajectoryProjection `json:"trajectory"`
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
	Runtime        string                 `json:"runtime"`
	Profile        *string                `json:"profile,omitempty"`
	Cwd            *string                `json:"cwd,omitempty"`
	Repository     *string                `json:"repository,omitempty"`
	Repositories   []string               `json:"repositories,omitempty"`
	Repo           *string                `json:"repo,omitempty"`
	Model          *string                `json:"model,omitempty"`
	Effort         *string                `json:"effort,omitempty"`
	PermissionMode *SessionPermissionMode `json:"permissionMode,omitempty"`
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
}

type SessionSendInput struct {
	Id           string                `json:"id"`
	Text         string                `json:"text"`
	Attachments  *[]string             `json:"attachments,omitempty"`
	ContextFiles *[]SessionContextFile `json:"contextFiles,omitempty"`
	SendKey      *string               `json:"sendKey,omitempty"`
}

type SessionRespondPermissionInput struct {
	Id        string                    `json:"id"`
	RequestId string                    `json:"requestId"`
	Decision  SessionPermissionDecision `json:"decision"`
	Message   *string                   `json:"message,omitempty"`
}

type SessionRespondInteractionInput struct {
	Id        string    `json:"id"`
	RequestId string    `json:"requestId"`
	OptionId  *string   `json:"optionId,omitempty"`
	OptionIds *[]string `json:"optionIds,omitempty"`
	Text      *string   `json:"text,omitempty"`
	Cancelled *bool     `json:"cancelled,omitempty"`
}

type SessionSetConfigInput struct {
	Id             string                 `json:"id"`
	Model          *string                `json:"model,omitempty"`
	Effort         *string                `json:"effort,omitempty"`
	PermissionMode *SessionPermissionMode `json:"permissionMode,omitempty"`
}

type SessionSwarmRole string

const (
	SessionSwarmRoleCoordinator SessionSwarmRole = "coordinator"
	SessionSwarmRoleWorker      SessionSwarmRole = "worker"
)

func ParseSessionSwarmRole(s string) (SessionSwarmRole, bool) {
	switch SessionSwarmRole(s) {
	case SessionSwarmRoleCoordinator, SessionSwarmRoleWorker:
		return SessionSwarmRole(s), true
	default:
		return "", false
	}
}

func (r *SessionSwarmRole) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "SessionSwarmRole", ParseSessionSwarmRole, r)
}

type SessionSwarmMemberState string

const (
	SessionSwarmMemberStateWorking SessionSwarmMemberState = "working"
	SessionSwarmMemberStateWaiting SessionSwarmMemberState = "waiting"
	SessionSwarmMemberStateStopped SessionSwarmMemberState = "stopped"
	SessionSwarmMemberStateKilled  SessionSwarmMemberState = "killed"
)

func ParseSessionSwarmMemberState(s string) (SessionSwarmMemberState, bool) {
	switch SessionSwarmMemberState(s) {
	case SessionSwarmMemberStateWorking, SessionSwarmMemberStateWaiting, SessionSwarmMemberStateStopped, SessionSwarmMemberStateKilled:
		return SessionSwarmMemberState(s), true
	default:
		return "", false
	}
}

func (s *SessionSwarmMemberState) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "SessionSwarmMemberState", ParseSessionSwarmMemberState, s)
}

type SessionSwarmMember struct {
	Name           string                  `json:"name"`
	ConversationId string                  `json:"conversationId"`
	Role           SessionSwarmRole        `json:"role"`
	State          SessionSwarmMemberState `json:"state"`
	WakeMode       *string                 `json:"wakeMode,omitempty"`
	WaitSince      *int64                  `json:"waitSince,omitempty"`
	Model          *string                 `json:"model,omitempty"`
	WorkspaceMode  *string                 `json:"workspaceMode,omitempty"`
	Workspace      *string                 `json:"workspace,omitempty"`
	DiffAdded      *int64                  `json:"diffAdded,omitempty"`
	DiffRemoved    *int64                  `json:"diffRemoved,omitempty"`
	Task           *string                 `json:"task,omitempty"`
}

type SessionSwarmThread struct {
	Id      string   `json:"id"`
	Title   string   `json:"title"`
	Goal    *string  `json:"goal,omitempty"`
	Members []string `json:"members"`
}

func (t SessionSwarmThread) MarshalJSON() ([]byte, error) {
	type alias SessionSwarmThread
	cp := alias(t)
	cp.Members = NonNilSlice(cp.Members)
	return json.Marshal(cp)
}

type SessionSwarmOverview struct {
	GoalTitle *string              `json:"goalTitle,omitempty"`
	GoalLine  *string              `json:"goalLine,omitempty"`
	Threads   []SessionSwarmThread `json:"threads"`
	Tasks     map[string]string    `json:"tasks"`
}

func (o SessionSwarmOverview) MarshalJSON() ([]byte, error) {
	type alias SessionSwarmOverview
	cp := alias(o)
	cp.Threads = NonNilSlice(cp.Threads)
	cp.Tasks = NonNilMap(cp.Tasks)
	return json.Marshal(cp)
}

type SessionSwarmMessage struct {
	Seq   int64   `json:"seq"`
	Agent string  `json:"agent"`
	Text  string  `json:"text"`
	Time  string  `json:"time"`
	Kind  *string `json:"kind,omitempty"`
}

type SessionSwarmState struct {
	SwarmId       string                `json:"swarmId"`
	Title         *string               `json:"title,omitempty"`
	WorkingCount  int64                 `json:"workingCount"`
	ActiveCount   int64                 `json:"activeCount"`
	Members       []SessionSwarmMember  `json:"members"`
	Overview      *SessionSwarmOverview `json:"overview,omitempty"`
	Messages      []SessionSwarmMessage `json:"messages"`
	TotalMessages int64                 `json:"totalMessages"`
}

func (s SessionSwarmState) MarshalJSON() ([]byte, error) {
	type alias SessionSwarmState
	cp := alias(s)
	cp.Members = NonNilSlice(cp.Members)
	cp.Messages = NonNilSlice(cp.Messages)
	return json.Marshal(cp)
}

type SessionChildToolCall struct {
	Name string  `json:"name"`
	Args *string `json:"args,omitempty"`
}

type SessionChildStep struct {
	StepIndex       int64                  `json:"stepIndex"`
	Source          string                 `json:"source"`
	Kind            string                 `json:"kind"`
	Status          *string                `json:"status,omitempty"`
	CreatedAt       *string                `json:"createdAt,omitempty"`
	Model           *string                `json:"model,omitempty"`
	Thinking        *string                `json:"thinking,omitempty"`
	Content         *string                `json:"content,omitempty"`
	Error           *string                `json:"error,omitempty"`
	ToolCalls       []SessionChildToolCall `json:"toolCalls"`
	InputTokens     *int64                 `json:"inputTokens,omitempty"`
	CacheReadTokens *int64                 `json:"cacheReadTokens,omitempty"`
	OutputTokens    *int64                 `json:"outputTokens,omitempty"`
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
	Swarm               *SessionSwarmState          `json:"swarm,omitempty"`
	Commands            []SessionSlashCommand       `json:"commands"`
}
type SessionWatchEventHistory struct {
	Session    SessionId             `json:"session"`
	Projection ChatSessionProjection `json:"projection"`
}
type SessionWatchEventEvent struct {
	Session SessionId           `json:"session"`
	Event   SessionEvent        `json:"event"`
	Delta   ChatProjectionDelta `json:"delta"`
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

func (e SessionWatchEvent) MarshalJSON() ([]byte, error) {
	switch e.Kind {
	case SessionWatchEventKindState:
		if e.State == nil {
			return nil, fmt.Errorf("SessionWatchEvent(state): nil")
		}
		cp := *e.State
		cp.PendingPermissions = NonNilSlice(cp.PendingPermissions)
		cp.PendingInteractions = NonNilSlice(cp.PendingInteractions)
		cp.Commands = NonNilSlice(cp.Commands)
		return json.Marshal(struct {
			Kind SessionWatchEventKind `json:"kind"`
			SessionWatchEventState
		}{e.Kind, cp})
	case SessionWatchEventKindHistory:
		return json.Marshal(struct {
			Kind SessionWatchEventKind `json:"kind"`
			*SessionWatchEventHistory
		}{e.Kind, e.History})
	case SessionWatchEventKindEvent:
		return json.Marshal(struct {
			Kind SessionWatchEventKind `json:"kind"`
			*SessionWatchEventEvent
		}{e.Kind, e.Event})
	case SessionWatchEventKindMissing:
		return json.Marshal(struct {
			Kind SessionWatchEventKind `json:"kind"`
			*SessionWatchEventMissing
		}{e.Kind, e.Missing})
	default:
		return nil, fmt.Errorf("SessionWatchEvent: invalid kind %q", e.Kind)
	}
}

func (e *SessionWatchEvent) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind SessionWatchEventKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*e = SessionWatchEvent{Kind: tag.Kind}
	switch tag.Kind {
	case SessionWatchEventKindState:
		var v SessionWatchEventState
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		e.State = &v
	case SessionWatchEventKindHistory:
		var v SessionWatchEventHistory
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		e.History = &v
	case SessionWatchEventKindEvent:
		var v SessionWatchEventEvent
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		e.Event = &v
	case SessionWatchEventKindMissing:
		var v SessionWatchEventMissing
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		e.Missing = &v
	default:
		return fmt.Errorf("SessionWatchEvent: invalid kind %q", tag.Kind)
	}
	return nil
}
