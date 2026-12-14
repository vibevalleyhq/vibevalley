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
	switch a.Does {
	case IssueActionDoesMove:
		if a.Status == nil || a.Words == nil {
			return nil, fmt.Errorf("IssueAction(move): missing status or words")
		}
		return json.Marshal(struct {
			Does   IssueActionDoes `json:"does"`
			Act    IssueAct        `json:"act"`
			Status IssueStatus     `json:"status"`
			Words  ActWords        `json:"words"`
		}{a.Does, a.Act, *a.Status, *a.Words})
	case IssueActionDoesSay, IssueActionDoesStop:
		return json.Marshal(struct {
			Does IssueActionDoes `json:"does"`
			Act  IssueAct        `json:"act"`
		}{a.Does, a.Act})
	default:
		return nil, fmt.Errorf("IssueAction: invalid does %q", a.Does)
	}
}

func (a *IssueAction) UnmarshalJSON(data []byte) error {
	var raw struct {
		Does   IssueActionDoes `json:"does"`
		Act    IssueAct        `json:"act"`
		Status *IssueStatus    `json:"status,omitempty"`
		Words  *ActWords       `json:"words,omitempty"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch raw.Does {
	case IssueActionDoesMove:
		if raw.Status == nil || raw.Words == nil {
			return fmt.Errorf("IssueAction(move): missing status or words")
		}
		*a = IssueAction{Does: raw.Does, Act: raw.Act, Status: raw.Status, Words: raw.Words}
		return nil
	case IssueActionDoesSay, IssueActionDoesStop:
		*a = IssueAction{Does: raw.Does, Act: raw.Act}
		return nil
	default:
		return fmt.Errorf("IssueAction: invalid does %q", raw.Does)
	}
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
	switch MilestoneKind(s) {
	case MilestoneKindOpened, MilestoneKindRefined, MilestoneKindStarted, MilestoneKindReported,
		MilestoneKindAsked, MilestoneKindFailed, MilestoneKindStopped, MilestoneKindRejected,
		MilestoneKindAccepted, MilestoneKindClosed, MilestoneKindStatusChanged, MilestoneKindDatesChanged,
		MilestoneKindAssigneeChanged, MilestoneKindOwnerChanged, MilestoneKindPriorityChanged,
		MilestoneKindTagsChanged, MilestoneKindParentChanged, MilestoneKindDependenciesChanged,
		MilestoneKindRelationsChanged, MilestoneKindTitleChanged, MilestoneKindRepoChanged, MilestoneKindMentionDispatched:
		return MilestoneKind(s), true
	default:
		return "", false
	}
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
		return json.Marshal(struct {
			Kind IssueActivityPayloadKind `json:"kind"`
			*IssueActivityStatusChanged
		}{p.Kind, p.StatusChanged})
	case IssueActivityPayloadKindStartAtChanged:
		return json.Marshal(struct {
			Kind IssueActivityPayloadKind `json:"kind"`
			*IssueActivityTimestampChanged
		}{p.Kind, p.StartAtChanged})
	case IssueActivityPayloadKindDueAtChanged:
		return json.Marshal(struct {
			Kind IssueActivityPayloadKind `json:"kind"`
			*IssueActivityTimestampChanged
		}{p.Kind, p.DueAtChanged})
	case IssueActivityPayloadKindAssigneeChanged:
		return json.Marshal(struct {
			Kind IssueActivityPayloadKind `json:"kind"`
			*IssueActivityOptStringChanged
		}{p.Kind, p.AssigneeChanged})
	case IssueActivityPayloadKindOwnerChanged:
		return json.Marshal(struct {
			Kind IssueActivityPayloadKind `json:"kind"`
			*IssueActivityOwnerChanged
		}{p.Kind, p.OwnerChanged})
	case IssueActivityPayloadKindPriorityChanged:
		return json.Marshal(struct {
			Kind IssueActivityPayloadKind `json:"kind"`
			*IssueActivityPriorityChanged
		}{p.Kind, p.PriorityChanged})
	case IssueActivityPayloadKindTagsChanged:
		if p.TagsChanged == nil {
			return nil, fmt.Errorf("IssueActivityPayload(tags_changed): nil")
		}
		return json.Marshal(struct {
			Kind    IssueActivityPayloadKind `json:"kind"`
			Added   []string                 `json:"added"`
			Removed []string                 `json:"removed"`
		}{p.Kind, NonNilSlice(p.TagsChanged.Added), NonNilSlice(p.TagsChanged.Removed)})
	case IssueActivityPayloadKindParentChanged:
		return json.Marshal(struct {
			Kind IssueActivityPayloadKind `json:"kind"`
			*IssueActivityOptStringChanged
		}{p.Kind, p.ParentChanged})
	case IssueActivityPayloadKindDependenciesChanged:
		if p.DependenciesChanged == nil {
			return nil, fmt.Errorf("IssueActivityPayload(dependencies_changed): nil")
		}
		return json.Marshal(struct {
			Kind    IssueActivityPayloadKind `json:"kind"`
			Added   []string                 `json:"added"`
			Removed []string                 `json:"removed"`
		}{p.Kind, NonNilSlice(p.DependenciesChanged.Added), NonNilSlice(p.DependenciesChanged.Removed)})
	case IssueActivityPayloadKindRelationsChanged:
		if p.RelationsChanged == nil {
			return nil, fmt.Errorf("IssueActivityPayload(relations_changed): nil")
		}
		return json.Marshal(struct {
			Kind    IssueActivityPayloadKind `json:"kind"`
			Added   []IssueRelation          `json:"added"`
			Removed []IssueRelation          `json:"removed"`
		}{p.Kind, NonNilSlice(p.RelationsChanged.Added), NonNilSlice(p.RelationsChanged.Removed)})
	case IssueActivityPayloadKindTitleChanged:
		return json.Marshal(struct {
			Kind IssueActivityPayloadKind `json:"kind"`
			*IssueActivityTitleChanged
		}{p.Kind, p.TitleChanged})
	case IssueActivityPayloadKindRepoChanged:
		return json.Marshal(struct {
			Kind IssueActivityPayloadKind `json:"kind"`
			*IssueActivityOptStringChanged
		}{p.Kind, p.RepoChanged})
	case IssueActivityPayloadKindMentionDispatched:
		return json.Marshal(struct {
			Kind IssueActivityPayloadKind `json:"kind"`
			*IssueActivityMentionDispatched
		}{p.Kind, p.MentionDispatched})
	default:
		return nil, fmt.Errorf("IssueActivityPayload: unknown kind %q", p.Kind)
	}
}

func (p *IssueActivityPayload) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind IssueActivityPayloadKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*p = IssueActivityPayload{Kind: tag.Kind}
	switch tag.Kind {
	case IssueActivityPayloadKindStatusChanged:
		var v IssueActivityStatusChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.StatusChanged = &v
	case IssueActivityPayloadKindStartAtChanged:
		var v IssueActivityTimestampChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.StartAtChanged = &v
	case IssueActivityPayloadKindDueAtChanged:
		var v IssueActivityTimestampChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.DueAtChanged = &v
	case IssueActivityPayloadKindAssigneeChanged:
		var v IssueActivityOptStringChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.AssigneeChanged = &v
	case IssueActivityPayloadKindOwnerChanged:
		var v IssueActivityOwnerChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.OwnerChanged = &v
	case IssueActivityPayloadKindPriorityChanged:
		var v IssueActivityPriorityChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.PriorityChanged = &v
	case IssueActivityPayloadKindTagsChanged:
		var v IssueActivityStringListChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.TagsChanged = &v
	case IssueActivityPayloadKindParentChanged:
		var v IssueActivityOptStringChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.ParentChanged = &v
	case IssueActivityPayloadKindDependenciesChanged:
		var v IssueActivityStringListChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.DependenciesChanged = &v
	case IssueActivityPayloadKindRelationsChanged:
		var v IssueActivityRelationsChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.RelationsChanged = &v
	case IssueActivityPayloadKindTitleChanged:
		var v IssueActivityTitleChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.TitleChanged = &v
	case IssueActivityPayloadKindRepoChanged:
		var v IssueActivityOptStringChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.RepoChanged = &v
	case IssueActivityPayloadKindMentionDispatched:
		var v IssueActivityMentionDispatched
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.MentionDispatched = &v
	default:
		return fmt.Errorf("IssueActivityPayload: unknown kind %q", tag.Kind)
	}
	return nil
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
	switch ExecutionKind(s) {
	case ExecutionKindWorker, ExecutionKindOrchestrator:
		return ExecutionKind(s), true
	default:
		return "", false
	}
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
	switch MandateStrength(s) {
	case MandateStrengthExplicit, MandateStrengthInferred:
		return MandateStrength(s), true
	default:
		return "", false
	}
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
	switch HumanPauseSource(s) {
	case HumanPauseSourceUserStop, HumanPauseSourceUserChat:
		return HumanPauseSource(s), true
	default:
		return "", false
	}
}

func (s *HumanPauseSource) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "HumanPauseSource", ParseHumanPauseSource, s)
}

type ResumeCondition string

const (
	ResumeConditionExplicitUserResume ResumeCondition = "explicit_user_resume"
)

func ParseResumeCondition(s string) (ResumeCondition, bool) {
	switch ResumeCondition(s) {
	case ResumeConditionExplicitUserResume:
		return ResumeCondition(s), true
	default:
		return "", false
	}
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
	switch IssueReportMemoryScope(s) {
	case IssueReportMemoryScopeRepo, IssueReportMemoryScopeAll:
		return IssueReportMemoryScope(s), true
	default:
		return "", false
	}
}

func (s *IssueReportMemoryScope) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "IssueReportMemoryScope", ParseIssueReportMemoryScope, s)
}

type IssueReportMemory struct {
	Text  string                 `json:"text"`
	Scope IssueReportMemoryScope `json:"scope"`
}

type IssueReport struct {
	Summary         string              `json:"summary"`
	Questions       []Question          `json:"questions"`
	Checks          []json.RawMessage   `json:"checks"`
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
	switch ProjectCheckStatus(s) {
	case ProjectCheckStatusPassed, ProjectCheckStatusFailed, ProjectCheckStatusNotConfigured:
		return ProjectCheckStatus(s), true
	default:
		return "", false
	}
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
