package protocol

import (
	"encoding/json"
	"fmt"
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
	return ParseWireEnum(s, AllSessionActions)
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
	return ParseWireEnum(s, AllPhaseKinds)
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
	return parseEnum(s, PhaseToneWater, PhaseToneWheat, PhaseToneLeaf, PhaseToneBerry, PhaseToneMuted)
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
	return parseEnum(s, SessionCloseMerged, SessionCloseCompleted, SessionCloseDismissed, SessionCloseLost)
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
		return MarshalTagged("Phase", "_tag", p.Tag, p.Working)
	case PhaseKindDone, PhaseKindFailed, PhaseKindResting:
		return MarshalTagOnly("_tag", p.Tag)
	case PhaseKindClosed:
		return MarshalTagged("Phase", "_tag", p.Tag, p.Closed)
	default:
		return nil, fmt.Errorf("Phase: invalid _tag %q", p.Tag)
	}
}

func (p *Phase) UnmarshalJSON(data []byte) error {
	t, err := UnmarshalUnderscoreTag[PhaseKind](data)
	if err != nil {
		return err
	}
	*p = Phase{Tag: t}
	switch t {
	case PhaseKindWorking:
		return UnmarshalTagged(data, &p.Working)
	case PhaseKindDone:
		p.Done = &PhaseDone{}
	case PhaseKindFailed:
		p.Failed = &PhaseFailed{}
	case PhaseKindResting:
		p.Resting = &PhaseResting{}
	case PhaseKindClosed:
		return UnmarshalTagged(data, &p.Closed)
	default:
		return fmt.Errorf("Phase: invalid _tag %q", t)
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
		return MarshalTagged("PhaseView", "_tag", p.Tag, p.Working)
	case PhaseKindDone, PhaseKindFailed, PhaseKindResting:
		return MarshalTagOnly("_tag", p.Tag)
	case PhaseKindClosed:
		return MarshalTagged("PhaseView", "_tag", p.Tag, p.Closed)
	default:
		return nil, fmt.Errorf("PhaseView: invalid _tag %q", p.Tag)
	}
}

func (p *PhaseView) UnmarshalJSON(data []byte) error {
	t, err := UnmarshalUnderscoreTag[PhaseKind](data)
	if err != nil {
		return err
	}
	*p = PhaseView{Tag: t}
	switch t {
	case PhaseKindWorking:
		return UnmarshalTagged(data, &p.Working)
	case PhaseKindDone:
		p.Done = &PhaseDone{}
	case PhaseKindFailed:
		p.Failed = &PhaseFailed{}
	case PhaseKindResting:
		p.Resting = &PhaseResting{}
	case PhaseKindClosed:
		return UnmarshalTagged(data, &p.Closed)
	default:
		return fmt.Errorf("PhaseView: invalid _tag %q", t)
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

type SessionController string

const (
	SessionControllerUser       SessionController = "user"
	SessionControllerIssueBoard SessionController = "issueBoard"
	SessionControllerChannel    SessionController = "channel"
	SessionControllerDaemon     SessionController = "daemon"
)

func ParseSessionController(s string) (SessionController, bool) {
	return parseEnum(s, SessionControllerUser, SessionControllerIssueBoard, SessionControllerChannel, SessionControllerDaemon)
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
	return parseEnum(s, SessionModeInteractive, SessionModeExecute, SessionModeDraft, SessionModeReview, SessionModeCollaborate, SessionModeDaemon)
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
		return MarshalTaggedValue("kind", s.Kind, struct {
			Id string `json:"id"`
		}{s.Id})
	case SessionSubjectKindWorkspace:
		return MarshalTaggedValue("kind", s.Kind, struct {
			Repo string `json:"repo"`
		}{s.Repo})
	case SessionSubjectKindOrchestrator:
		return MarshalTaggedValue("kind", s.Kind, struct {
			AgentId string `json:"agentId"`
		}{s.AgentId})
	default:
		return nil, fmt.Errorf("SessionSubject: invalid kind %q", s.Kind)
	}
}

func (s *SessionSubject) UnmarshalJSON(data []byte) error {
	type alias SessionSubject
	var raw alias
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
		return MarshalTaggedValue("kind", p.Kind, struct {
			Repo           *string               `json:"repo,omitempty"`
			PermissionMode SessionPermissionMode `json:"permissionMode"`
		}{p.Repo, p.PermissionMode})
	case ExecutionPolicyKindSandboxDir:
		return MarshalTagOnly("kind", p.Kind)
	default:
		return nil, fmt.Errorf("ExecutionPolicy: invalid kind %q", p.Kind)
	}
}

func (p *ExecutionPolicy) UnmarshalJSON(data []byte) error {
	type alias ExecutionPolicy
	var raw alias
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch raw.Kind {
	case ExecutionPolicyKindDirectCwd:
		*p = ExecutionPolicy(raw)
	case ExecutionPolicyKindSandboxDir:
		*p = ExecutionPolicy{Kind: raw.Kind}
	default:
		return fmt.Errorf("ExecutionPolicy: invalid kind %q", raw.Kind)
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
