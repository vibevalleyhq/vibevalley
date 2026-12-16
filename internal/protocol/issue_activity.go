package protocol

import (
	"encoding/json"
	"fmt"
)

type IssueActionDoes string

const (
	IssueActionDoesMove IssueActionDoes = "move"
	IssueActionDoesSay  IssueActionDoes = "say"
	IssueActionDoesStop IssueActionDoes = "stop"
)

type IssueAction struct {
	Does   IssueActionDoes `json:"does"`
	Act    IssueAct        `json:"act"`
	Status *IssueStatus    `json:"status,omitempty"`
	Words  *ActWords       `json:"words,omitempty"`
}

func IssueActionMove(act IssueAct, status IssueStatus, words ActWords) IssueAction {
	return IssueAction{Does: IssueActionDoesMove, Act: act, Status: &status, Words: &words}
}

func IssueActionSay(act IssueAct) IssueAction {
	return IssueAction{Does: IssueActionDoesSay, Act: act}
}

func IssueActionStop(act IssueAct) IssueAction {
	return IssueAction{Does: IssueActionDoesStop, Act: act}
}

func (a IssueAction) MarshalJSON() ([]byte, error) {
	type alias IssueAction
	switch a.Does {
	case IssueActionDoesMove:
		if a.Status == nil || a.Words == nil {
			return nil, fmt.Errorf("IssueAction(move): missing status or words")
		}
		return json.Marshal(alias(a))
	case IssueActionDoesSay, IssueActionDoesStop:
		return json.Marshal(alias{Does: a.Does, Act: a.Act})
	default:
		return nil, fmt.Errorf("IssueAction: invalid does %q", a.Does)
	}
}

func (a *IssueAction) UnmarshalJSON(data []byte) error {
	type alias IssueAction
	var raw alias
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch raw.Does {
	case IssueActionDoesMove:
		if raw.Status == nil || raw.Words == nil {
			return fmt.Errorf("IssueAction(move): missing status or words")
		}
		*a = IssueAction(raw)
	case IssueActionDoesSay, IssueActionDoesStop:
		*a = IssueAction{Does: raw.Does, Act: raw.Act}
	default:
		return fmt.Errorf("IssueAction: invalid does %q", raw.Does)
	}
	return nil
}

type IssueStage struct {
	State  IssueStageKind   `json:"state"`
	Since  *int64           `json:"since,omitempty"`
	Stuck  *StuckReason     `json:"stuck,omitempty"`
	Lead   *IssueAct        `json:"lead,omitempty"`
	Acts   []IssueAction    `json:"acts"`
	Prompt *IssuePromptKind `json:"prompt,omitempty"`
}

func (s IssueStage) MarshalJSON() ([]byte, error) {
	type alias IssueStage
	cp := alias(s)
	cp.Acts = NonNilSlice(cp.Acts)
	return json.Marshal(cp)
}

func IssueStageDraft(since int64) IssueStage {
	return IssueStage{
		State: IssueStageKindDraft,
		Since: &since,
		Acts:  []IssueAction{},
	}
}

type MilestoneKind string

const (
	MilestoneKindOpened              MilestoneKind = "opened"
	MilestoneKindRefined             MilestoneKind = "refined"
	MilestoneKindStarted             MilestoneKind = "started"
	MilestoneKindReported            MilestoneKind = "reported"
	MilestoneKindAsked               MilestoneKind = "asked"
	MilestoneKindFailed              MilestoneKind = "failed"
	MilestoneKindStopped             MilestoneKind = "stopped"
	MilestoneKindRejected            MilestoneKind = "rejected"
	MilestoneKindAccepted            MilestoneKind = "accepted"
	MilestoneKindClosed              MilestoneKind = "closed"
	MilestoneKindStatusChanged       MilestoneKind = "status_changed"
	MilestoneKindDatesChanged        MilestoneKind = "dates_changed"
	MilestoneKindAssigneeChanged     MilestoneKind = "assignee_changed"
	MilestoneKindOwnerChanged        MilestoneKind = "owner_changed"
	MilestoneKindPriorityChanged     MilestoneKind = "priority_changed"
	MilestoneKindTagsChanged         MilestoneKind = "tags_changed"
	MilestoneKindParentChanged       MilestoneKind = "parent_changed"
	MilestoneKindDependenciesChanged MilestoneKind = "dependencies_changed"
	MilestoneKindRelationsChanged    MilestoneKind = "relations_changed"
	MilestoneKindTitleChanged        MilestoneKind = "title_changed"
	MilestoneKindRepoChanged         MilestoneKind = "repo_changed"
	MilestoneKindMentionDispatched   MilestoneKind = "mention_dispatched"
)

func ParseMilestoneKind(s string) (MilestoneKind, bool) {
	return parseEnum(s, MilestoneKindOpened, MilestoneKindRefined, MilestoneKindStarted, MilestoneKindReported, MilestoneKindAsked, MilestoneKindFailed, MilestoneKindStopped, MilestoneKindRejected, MilestoneKindAccepted, MilestoneKindClosed, MilestoneKindStatusChanged, MilestoneKindDatesChanged, MilestoneKindAssigneeChanged, MilestoneKindOwnerChanged, MilestoneKindPriorityChanged, MilestoneKindTagsChanged, MilestoneKindParentChanged, MilestoneKindDependenciesChanged, MilestoneKindRelationsChanged, MilestoneKindTitleChanged, MilestoneKindRepoChanged, MilestoneKindMentionDispatched)
}

func (k *MilestoneKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MilestoneKind", ParseMilestoneKind, k)
}

type IssueActivityPayloadKind string

const (
	IssueActivityPayloadKindStatusChanged       IssueActivityPayloadKind = "status_changed"
	IssueActivityPayloadKindStartAtChanged      IssueActivityPayloadKind = "start_at_changed"
	IssueActivityPayloadKindDueAtChanged        IssueActivityPayloadKind = "due_at_changed"
	IssueActivityPayloadKindAssigneeChanged     IssueActivityPayloadKind = "assignee_changed"
	IssueActivityPayloadKindOwnerChanged        IssueActivityPayloadKind = "owner_changed"
	IssueActivityPayloadKindPriorityChanged     IssueActivityPayloadKind = "priority_changed"
	IssueActivityPayloadKindTagsChanged         IssueActivityPayloadKind = "tags_changed"
	IssueActivityPayloadKindParentChanged       IssueActivityPayloadKind = "parent_changed"
	IssueActivityPayloadKindDependenciesChanged IssueActivityPayloadKind = "dependencies_changed"
	IssueActivityPayloadKindRelationsChanged    IssueActivityPayloadKind = "relations_changed"
	IssueActivityPayloadKindTitleChanged        IssueActivityPayloadKind = "title_changed"
	IssueActivityPayloadKindRepoChanged         IssueActivityPayloadKind = "repo_changed"
	IssueActivityPayloadKindMentionDispatched   IssueActivityPayloadKind = "mention_dispatched"
)

type IssueActivityStatusChanged struct {
	From IssueStatus `json:"from"`
	To   IssueStatus `json:"to"`
}
type IssueActivityTimestampChanged struct {
	From *int64 `json:"from,omitempty"`
	To   *int64 `json:"to,omitempty"`
}
type IssueActivityOptStringChanged struct {
	From *string `json:"from,omitempty"`
	To   *string `json:"to,omitempty"`
}
type IssueActivityOwnerChanged struct {
	From *ActorRef `json:"from,omitempty"`
	To   *ActorRef `json:"to,omitempty"`
}
type IssueActivityPriorityChanged struct {
	From Priority `json:"from"`
	To   Priority `json:"to"`
}
type IssueActivityStringListChanged struct {
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
}
type IssueActivityRelationsChanged struct {
	Added   []IssueRelation `json:"added"`
	Removed []IssueRelation `json:"removed"`
}
type IssueActivityTitleChanged struct {
	From string `json:"from"`
	To   string `json:"to"`
}
type IssueActivityMentionDispatched struct {
	CommentId string   `json:"commentId"`
	Target    ActorRef `json:"target"`
	Mode      string   `json:"mode"`
}

type IssueActivityPayload struct {
	Kind                IssueActivityPayloadKind        `json:"kind"`
	StatusChanged       *IssueActivityStatusChanged     `json:"-"`
	StartAtChanged      *IssueActivityTimestampChanged  `json:"-"`
	DueAtChanged        *IssueActivityTimestampChanged  `json:"-"`
	AssigneeChanged     *IssueActivityOptStringChanged  `json:"-"`
	OwnerChanged        *IssueActivityOwnerChanged      `json:"-"`
	PriorityChanged     *IssueActivityPriorityChanged   `json:"-"`
	TagsChanged         *IssueActivityStringListChanged `json:"-"`
	ParentChanged       *IssueActivityOptStringChanged  `json:"-"`
	DependenciesChanged *IssueActivityStringListChanged `json:"-"`
	RelationsChanged    *IssueActivityRelationsChanged  `json:"-"`
	TitleChanged        *IssueActivityTitleChanged      `json:"-"`
	RepoChanged         *IssueActivityOptStringChanged  `json:"-"`
	MentionDispatched   *IssueActivityMentionDispatched `json:"-"`
}

func (p IssueActivityPayload) MilestoneKind() MilestoneKind {
	switch p.Kind {
	case IssueActivityPayloadKindStatusChanged:
		return MilestoneKindStatusChanged
	case IssueActivityPayloadKindStartAtChanged, IssueActivityPayloadKindDueAtChanged:
		return MilestoneKindDatesChanged
	case IssueActivityPayloadKindAssigneeChanged:
		return MilestoneKindAssigneeChanged
	case IssueActivityPayloadKindOwnerChanged:
		return MilestoneKindOwnerChanged
	case IssueActivityPayloadKindPriorityChanged:
		return MilestoneKindPriorityChanged
	case IssueActivityPayloadKindTagsChanged:
		return MilestoneKindTagsChanged
	case IssueActivityPayloadKindParentChanged:
		return MilestoneKindParentChanged
	case IssueActivityPayloadKindDependenciesChanged:
		return MilestoneKindDependenciesChanged
	case IssueActivityPayloadKindRelationsChanged:
		return MilestoneKindRelationsChanged
	case IssueActivityPayloadKindTitleChanged:
		return MilestoneKindTitleChanged
	case IssueActivityPayloadKindRepoChanged:
		return MilestoneKindRepoChanged
	case IssueActivityPayloadKindMentionDispatched:
		return MilestoneKindMentionDispatched
	default:
		return MilestoneKindStatusChanged
	}
}

func (p IssueActivityPayload) MarshalJSON() ([]byte, error) {
	switch p.Kind {
	case IssueActivityPayloadKindStatusChanged:
		return MarshalTaggedOpt("kind", p.Kind, p.StatusChanged)
	case IssueActivityPayloadKindStartAtChanged:
		return MarshalTaggedOpt("kind", p.Kind, p.StartAtChanged)
	case IssueActivityPayloadKindDueAtChanged:
		return MarshalTaggedOpt("kind", p.Kind, p.DueAtChanged)
	case IssueActivityPayloadKindAssigneeChanged:
		return MarshalTaggedOpt("kind", p.Kind, p.AssigneeChanged)
	case IssueActivityPayloadKindOwnerChanged:
		return MarshalTaggedOpt("kind", p.Kind, p.OwnerChanged)
	case IssueActivityPayloadKindPriorityChanged:
		return MarshalTaggedOpt("kind", p.Kind, p.PriorityChanged)
	case IssueActivityPayloadKindTagsChanged:
		if p.TagsChanged == nil {
			return nil, fmt.Errorf("IssueActivityPayload(tags_changed): nil")
		}
		cp := IssueActivityStringListChanged{Added: NonNilSlice(p.TagsChanged.Added), Removed: NonNilSlice(p.TagsChanged.Removed)}
		return MarshalTaggedValue("kind", p.Kind, cp)
	case IssueActivityPayloadKindParentChanged:
		return MarshalTaggedOpt("kind", p.Kind, p.ParentChanged)
	case IssueActivityPayloadKindDependenciesChanged:
		if p.DependenciesChanged == nil {
			return nil, fmt.Errorf("IssueActivityPayload(dependencies_changed): nil")
		}
		cp := IssueActivityStringListChanged{Added: NonNilSlice(p.DependenciesChanged.Added), Removed: NonNilSlice(p.DependenciesChanged.Removed)}
		return MarshalTaggedValue("kind", p.Kind, cp)
	case IssueActivityPayloadKindRelationsChanged:
		if p.RelationsChanged == nil {
			return nil, fmt.Errorf("IssueActivityPayload(relations_changed): nil")
		}
		cp := IssueActivityRelationsChanged{Added: NonNilSlice(p.RelationsChanged.Added), Removed: NonNilSlice(p.RelationsChanged.Removed)}
		return MarshalTaggedValue("kind", p.Kind, cp)
	case IssueActivityPayloadKindTitleChanged:
		return MarshalTaggedOpt("kind", p.Kind, p.TitleChanged)
	case IssueActivityPayloadKindRepoChanged:
		return MarshalTaggedOpt("kind", p.Kind, p.RepoChanged)
	case IssueActivityPayloadKindMentionDispatched:
		return MarshalTaggedOpt("kind", p.Kind, p.MentionDispatched)
	default:
		return nil, fmt.Errorf("IssueActivityPayload: unknown kind %q", p.Kind)
	}
}

func (p *IssueActivityPayload) UnmarshalJSON(data []byte) error {
	t, err := UnmarshalKindTag[IssueActivityPayloadKind](data)
	if err != nil {
		return err
	}
	*p = IssueActivityPayload{Kind: t}
	switch t {
	case IssueActivityPayloadKindStatusChanged:
		return UnmarshalTagged(data, &p.StatusChanged)
	case IssueActivityPayloadKindStartAtChanged:
		return UnmarshalTagged(data, &p.StartAtChanged)
	case IssueActivityPayloadKindDueAtChanged:
		return UnmarshalTagged(data, &p.DueAtChanged)
	case IssueActivityPayloadKindAssigneeChanged:
		return UnmarshalTagged(data, &p.AssigneeChanged)
	case IssueActivityPayloadKindOwnerChanged:
		return UnmarshalTagged(data, &p.OwnerChanged)
	case IssueActivityPayloadKindPriorityChanged:
		return UnmarshalTagged(data, &p.PriorityChanged)
	case IssueActivityPayloadKindTagsChanged:
		return UnmarshalTagged(data, &p.TagsChanged)
	case IssueActivityPayloadKindParentChanged:
		return UnmarshalTagged(data, &p.ParentChanged)
	case IssueActivityPayloadKindDependenciesChanged:
		return UnmarshalTagged(data, &p.DependenciesChanged)
	case IssueActivityPayloadKindRelationsChanged:
		return UnmarshalTagged(data, &p.RelationsChanged)
	case IssueActivityPayloadKindTitleChanged:
		return UnmarshalTagged(data, &p.TitleChanged)
	case IssueActivityPayloadKindRepoChanged:
		return UnmarshalTagged(data, &p.RepoChanged)
	case IssueActivityPayloadKindMentionDispatched:
		return UnmarshalTagged(data, &p.MentionDispatched)
	default:
		return fmt.Errorf("IssueActivityPayload: unknown kind %q", t)
	}
}

type IssueActivityRecord struct {
	Id        string               `json:"id"`
	IssueId   IssueId              `json:"issueId"`
	Actor     ActorRef             `json:"actor"`
	Payload   IssueActivityPayload `json:"payload"`
	SessionId *string              `json:"sessionId,omitempty"`
	CreatedAt int64                `json:"createdAt"`
}

type Milestone struct {
	At          int64         `json:"at"`
	Kind        MilestoneKind `json:"kind"`
	Who         *string       `json:"who,omitempty"`
	Text        string        `json:"text"`
	Said        *string       `json:"said,omitempty"`
	Run         *string       `json:"run,omitempty"`
	SessionId   *string       `json:"sessionId,omitempty"`
	SessionName *string       `json:"sessionName,omitempty"`
	Fix         *Missing      `json:"fix,omitempty"`
}

type IssueTimeline struct {
	Milestones []Milestone `json:"milestones"`
	Spent      *Spent      `json:"spent,omitempty"`
}

func (t IssueTimeline) MarshalJSON() ([]byte, error) {
	type alias IssueTimeline
	cp := alias(t)
	cp.Milestones = NonNilSlice(cp.Milestones)
	return json.Marshal(cp)
}

type Deliverable string

const (
	DeliverableChange      Deliverable = "change"
	DeliverableBranch      Deliverable = "branch"
	DeliverableAnswer      Deliverable = "answer"
	DeliverablePullRequest Deliverable = "pull_request"
)

var AllDeliverables = []Deliverable{DeliverableChange, DeliverableBranch, DeliverableAnswer, DeliverablePullRequest}

func ParseDeliverable(s string) (Deliverable, bool) {
	return ParseWireEnum(s, AllDeliverables)
}

func (d *Deliverable) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "Deliverable", ParseDeliverable, d)
}

type ExecutionKind string

const (
	ExecutionKindWorker       ExecutionKind = "worker"
	ExecutionKindOrchestrator ExecutionKind = "orchestrator"
)

func ParseExecutionKind(s string) (ExecutionKind, bool) {
	return parseEnum(s, ExecutionKindWorker, ExecutionKindOrchestrator)
}

func (k *ExecutionKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ExecutionKind", ParseExecutionKind, k)
}

type Execution struct {
	Kind      ExecutionKind `json:"kind"`
	Session   SessionId     `json:"session"`
	StartedAt int64         `json:"startedAt"`
}

type Assignment struct {
	Id         string      `json:"id"`
	Issue      IssueId     `json:"issue"`
	Agent      string      `json:"agent"`
	AssignedAt int64       `json:"assignedAt"`
	EndedAt    *int64      `json:"endedAt,omitempty"`
	Executions []Execution `json:"executions"`
}

func (a Assignment) MarshalJSON() ([]byte, error) {
	type alias Assignment
	cp := alias(a)
	cp.Executions = NonNilSlice(cp.Executions)
	return json.Marshal(cp)
}

type MandateStrength string

const (
	MandateStrengthExplicit MandateStrength = "explicit"
	MandateStrengthInferred MandateStrength = "inferred"
)

func ParseMandateStrength(s string) (MandateStrength, bool) {
	return parseEnum(s, MandateStrengthExplicit, MandateStrengthInferred)
}

func (m *MandateStrength) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MandateStrength", ParseMandateStrength, m)
}

type HumanPauseSource string

const (
	HumanPauseSourceUserStop HumanPauseSource = "user_stop"
	HumanPauseSourceUserChat HumanPauseSource = "user_chat"
)

func ParseHumanPauseSource(s string) (HumanPauseSource, bool) {
	return parseEnum(s, HumanPauseSourceUserStop, HumanPauseSourceUserChat)
}

func (s *HumanPauseSource) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "HumanPauseSource", ParseHumanPauseSource, s)
}

type ResumeCondition string

const (
	ResumeConditionExplicitUserResume ResumeCondition = "explicit_user_resume"
)

func ParseResumeCondition(s string) (ResumeCondition, bool) {
	return parseEnum(s, ResumeConditionExplicitUserResume)
}

func (c *ResumeCondition) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ResumeCondition", ParseResumeCondition, c)
}

type HumanPause struct {
	Source         HumanPauseSource `json:"source"`
	ClearCondition ResumeCondition  `json:"clearCondition"`
	PausedAt       int64            `json:"pausedAt"`
	SessionId      *string          `json:"sessionId,omitempty"`
	Note           *string          `json:"note,omitempty"`
}

type IssueMandate struct {
	OriginTriggerId    *string         `json:"originTriggerId,omitempty"`
	Strength           MandateStrength `json:"strength"`
	MaxBotReviewRounds int64           `json:"maxBotReviewRounds"`
	AutoSubmitPr       bool            `json:"autoSubmitPr"`
	Pause              *HumanPause     `json:"pause,omitempty"`
}

func IssueMandateExplicit(originTriggerId string, autoSubmitPr bool) IssueMandate {
	var origin *string
	if originTriggerId != "" {
		origin = &originTriggerId
	}
	return IssueMandate{
		OriginTriggerId:    origin,
		Strength:           MandateStrengthExplicit,
		MaxBotReviewRounds: DefaultBotReviewRounds,
		AutoSubmitPr:       autoSubmitPr,
	}
}

func IssueMandateInferred(originTriggerId string) IssueMandate {
	m := IssueMandateExplicit(originTriggerId, false)
	m.Strength = MandateStrengthInferred
	return m
}

func (m IssueMandate) IsPaused() bool { return m.Pause != nil }

type IssueReportMemoryScope string

const (
	IssueReportMemoryScopeRepo IssueReportMemoryScope = "repo"
	IssueReportMemoryScopeAll  IssueReportMemoryScope = "all"
)

func ParseIssueReportMemoryScope(s string) (IssueReportMemoryScope, bool) {
	return parseEnum(s, IssueReportMemoryScopeRepo, IssueReportMemoryScopeAll)
}

func (s *IssueReportMemoryScope) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "IssueReportMemoryScope", ParseIssueReportMemoryScope, s)
}

type IssueReportMemory struct {
	Text  string                 `json:"text"`
	Scope IssueReportMemoryScope `json:"scope"`
}

type IssueCheckResult string

const (
	IssueCheckResultPass IssueCheckResult = "pass"
	IssueCheckResultFail IssueCheckResult = "fail"
)

func ParseIssueCheckResult(s string) (IssueCheckResult, bool) {
	return parseEnum(s, IssueCheckResultPass, IssueCheckResultFail)
}

func (r *IssueCheckResult) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "IssueCheckResult", ParseIssueCheckResult, r)
}

type IssueCheckCompare struct {
	After  string `json:"after"`
	Before string `json:"before"`
	Label  string `json:"label"`
}

type IssueReportCheck struct {
	Compare []IssueCheckCompare `json:"compare,omitempty"`
	Proof   string              `json:"proof"`
	Result  IssueCheckResult    `json:"result"`
	Row     string              `json:"row"`
}

type IssueReport struct {
	Summary         string              `json:"summary"`
	Questions       []Question          `json:"questions"`
	Checks          []IssueReportCheck  `json:"checks"`
	Remember        []IssueReportMemory `json:"remember"`
	PrSubmit        bool                `json:"prSubmit"`
	Answer          *IssueAnswer        `json:"answer,omitempty"`
	DeliveryReceipt *DeliveryReceipt    `json:"deliveryReceipt,omitempty"`
}

func (r IssueReport) MarshalJSON() ([]byte, error) {
	type alias IssueReport
	cp := alias(r)
	cp.Questions = NonNilSlice(cp.Questions)
	cp.Checks = NonNilSlice(cp.Checks)
	cp.Remember = NonNilSlice(cp.Remember)
	return json.Marshal(cp)
}

type IssueConstraints struct {
	Check      *string  `json:"check,omitempty"`
	Scope      []string `json:"scope"`
	Acceptance bool     `json:"acceptance"`
}

func (c IssueConstraints) MarshalJSON() ([]byte, error) {
	type alias IssueConstraints
	cp := alias(c)
	cp.Scope = NonNilSlice(cp.Scope)
	return json.Marshal(cp)
}

type IssueLastRun struct {
	StartedAt int64    `json:"startedAt"`
	EndedAt   *int64   `json:"endedAt,omitempty"`
	Outcome   *Outcome `json:"outcome,omitempty"`
}

type CodeReview struct {
	At       int64          `json:"at"`
	Revision ReviewRevision `json:"revision"`
}

type ProjectCheckStatus string

const (
	ProjectCheckStatusPassed        ProjectCheckStatus = "passed"
	ProjectCheckStatusFailed        ProjectCheckStatus = "failed"
	ProjectCheckStatusNotConfigured ProjectCheckStatus = "not_configured"
)

func ParseProjectCheckStatus(s string) (ProjectCheckStatus, bool) {
	return parseEnum(s, ProjectCheckStatusPassed, ProjectCheckStatusFailed, ProjectCheckStatusNotConfigured)
}

func (s *ProjectCheckStatus) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ProjectCheckStatus", ParseProjectCheckStatus, s)
}

type ProjectCheckReceipt struct {
	TargetBranch    string             `json:"targetBranch"`
	TargetCommit    string             `json:"targetCommit"`
	SourceTree      string             `json:"sourceTree"`
	CandidateCommit string             `json:"candidateCommit"`
	CandidateTree   string             `json:"candidateTree"`
	Status          ProjectCheckStatus `json:"status"`
	Command         *string            `json:"command,omitempty"`
	Output          *string            `json:"output,omitempty"`
}

type DeliveryEvidence struct {
	Reviews      []CodeReview         `json:"reviews"`
	Check        *ProjectCheckReceipt `json:"check,omitempty"`
	MergedCommit *string              `json:"mergedCommit,omitempty"`
}

func (d DeliveryEvidence) MarshalJSON() ([]byte, error) {
	type alias DeliveryEvidence
	cp := alias(d)
	cp.Reviews = NonNilSlice(cp.Reviews)
	return json.Marshal(cp)
}
