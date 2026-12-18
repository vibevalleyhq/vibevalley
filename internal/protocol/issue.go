package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

type IssueRelationKind string

const (
	IssueRelationKindDuplicate IssueRelationKind = "duplicate"
	IssueRelationKindRelated   IssueRelationKind = "related"
)

func ParseIssueRelationKind(s string) (IssueRelationKind, bool) {
	return parseEnum(s, IssueRelationKindDuplicate, IssueRelationKindRelated)
}

func (k *IssueRelationKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "IssueRelationKind", ParseIssueRelationKind, k)
}

type IssueRelation struct {
	Kind  IssueRelationKind `json:"kind"`
	Issue IssueId           `json:"issue"`
}

type ActorRefKind string

const (
	ActorRefKindUser  ActorRefKind = "user"
	ActorRefKindAgent ActorRefKind = "agent"
)

func ParseActorRefKind(s string) (ActorRefKind, bool) {
	return parseEnum(s, ActorRefKindUser, ActorRefKindAgent)
}

func (k *ActorRefKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ActorRefKind", ParseActorRefKind, k)
}

type ActorRef struct {
	Kind ActorRefKind `json:"kind"`
	Id   string       `json:"id"`
}

func ActorRefSelfUser() ActorRef       { return ActorRef{Kind: ActorRefKindUser, Id: "self"} }
func ActorRefUser(id string) ActorRef  { return ActorRef{Kind: ActorRefKindUser, Id: id} }
func ActorRefAgent(id string) ActorRef { return ActorRef{Kind: ActorRefKindAgent, Id: id} }

type Landing string

const (
	LandingMerged      Landing = "merged"
	LandingPullRequest Landing = "pull_request"
	LandingSubmitted   Landing = "submitted"
	LandingKept        Landing = "kept"
	LandingNone        Landing = "none"
)

var AllLandings = []Landing{LandingMerged, LandingPullRequest, LandingSubmitted, LandingKept, LandingNone}

func ParseLanding(s string) (Landing, bool) {
	return ParseWireEnum(s, AllLandings)
}

func (l *Landing) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "Landing", ParseLanding, l)
}

type DeliveryReceiptKind string

const (
	DeliveryReceiptKindPullRequest DeliveryReceiptKind = "pull_request"
	DeliveryReceiptKindCommit      DeliveryReceiptKind = "commit"
	DeliveryReceiptKindNote        DeliveryReceiptKind = "note"
	DeliveryReceiptKindAnswer      DeliveryReceiptKind = "answer"
)

type DeliveryReceiptPullRequest struct {
	Url     string  `json:"url"`
	Number  *int64  `json:"number,omitempty"`
	Branch  *string `json:"branch,omitempty"`
	Summary *string `json:"summary,omitempty"`
}

type DeliveryReceiptCommit struct {
	Sha     string  `json:"sha"`
	Branch  *string `json:"branch,omitempty"`
	Summary *string `json:"summary,omitempty"`
}

type DeliveryReceiptNote struct {
	NoteId  NoteId  `json:"noteId"`
	Title   *string `json:"title,omitempty"`
	Summary *string `json:"summary,omitempty"`
}

type DeliveryReceiptAnswer struct {
	Summary string `json:"summary"`
}

type DeliveryReceipt struct {
	Kind        DeliveryReceiptKind         `json:"kind"`
	PullRequest *DeliveryReceiptPullRequest `json:"-"`
	Commit      *DeliveryReceiptCommit      `json:"-"`
	Note        *DeliveryReceiptNote        `json:"-"`
	Answer      *DeliveryReceiptAnswer      `json:"-"`
}

func (r DeliveryReceipt) MarshalJSON() ([]byte, error) {
	switch r.Kind {
	case DeliveryReceiptKindPullRequest:
		return MarshalTaggedOpt("kind", r.Kind, r.PullRequest)
	case DeliveryReceiptKindCommit:
		return MarshalTaggedOpt("kind", r.Kind, r.Commit)
	case DeliveryReceiptKindNote:
		return MarshalTaggedOpt("kind", r.Kind, r.Note)
	case DeliveryReceiptKindAnswer:
		return MarshalTaggedOpt("kind", r.Kind, r.Answer)
	default:
		return nil, fmt.Errorf("DeliveryReceipt: unknown kind %q", r.Kind)
	}
}

func (r *DeliveryReceipt) UnmarshalJSON(data []byte) error {
	t, err := UnmarshalKindTag[DeliveryReceiptKind](data)
	if err != nil {
		return err
	}
	*r = DeliveryReceipt{Kind: t}
	switch t {
	case DeliveryReceiptKindPullRequest:
		return UnmarshalTagged(data, &r.PullRequest)
	case DeliveryReceiptKindCommit:
		return UnmarshalTagged(data, &r.Commit)
	case DeliveryReceiptKindNote:
		return UnmarshalTagged(data, &r.Note)
	case DeliveryReceiptKindAnswer:
		return UnmarshalTagged(data, &r.Answer)
	default:
		return fmt.Errorf("DeliveryReceipt: unknown kind %q", t)
	}
}

type IssueCanceled string

const (
	IssueCanceledDismissed IssueCanceled = "dismissed"
	IssueCanceledLost      IssueCanceled = "lost"
)

func ParseIssueCanceled(s string) (IssueCanceled, bool) {
	return parseEnum(s, IssueCanceledDismissed, IssueCanceledLost)
}

func (c *IssueCanceled) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "IssueCanceled", ParseIssueCanceled, c)
}

type Priority string

const (
	PriorityUrgent Priority = "urgent"
	PriorityHigh   Priority = "high"
	PriorityMedium Priority = "medium"
	PriorityLow    Priority = "low"
)

var AllPriorities = []Priority{PriorityUrgent, PriorityHigh, PriorityMedium, PriorityLow}

func ParsePriority(s string) (Priority, bool) {
	return ParseWireEnum(s, AllPriorities)
}

func (p *Priority) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "Priority", ParsePriority, p)
}

type IssueStatus string

const (
	IssueStatusBacklog    IssueStatus = "backlog"
	IssueStatusTodo       IssueStatus = "todo"
	IssueStatusInProgress IssueStatus = "in_progress"
	IssueStatusInReview   IssueStatus = "in_review"
	IssueStatusDone       IssueStatus = "done"
	IssueStatusCanceled   IssueStatus = "canceled"
)

var AllIssueStatuses = []IssueStatus{
	IssueStatusBacklog,
	IssueStatusTodo,
	IssueStatusInProgress,
	IssueStatusInReview,
	IssueStatusDone,
	IssueStatusCanceled,
}

func ParseIssueStatus(s string) (IssueStatus, bool) {
	return ParseWireEnum(s, AllIssueStatuses)
}

func (s IssueStatus) I18nKey() string { return "shared.status." + string(s) }
func (s IssueStatus) IsClosed() bool  { return s == IssueStatusDone || s == IssueStatusCanceled }
func (s IssueStatus) Lane() IssueLane { return IssueLane(s) }

func (s *IssueStatus) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "IssueStatus", ParseIssueStatus, s)
}

type IssueMove string

const (
	IssueMoveStart    IssueMove = "start"
	IssueMoveUnqueue  IssueMove = "unqueue"
	IssueMoveRound    IssueMove = "round"
	IssueMoveReopen   IssueMove = "reopen"
	IssueMoveRevive   IssueMove = "revive"
	IssueMoveTrack    IssueMove = "track"
	IssueMoveComplete IssueMove = "complete"
	IssueMoveCancel   IssueMove = "cancel"
	IssueMoveDrop     IssueMove = "drop"
)

func ParseIssueMove(s string) (IssueMove, bool) {
	return parseEnum(s, IssueMoveStart, IssueMoveUnqueue, IssueMoveRound, IssueMoveReopen, IssueMoveRevive, IssueMoveTrack, IssueMoveComplete, IssueMoveCancel, IssueMoveDrop)
}

func (m *IssueMove) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "IssueMove", ParseIssueMove, m)
}

type IssueMoveOption struct {
	To   IssueStatus `json:"to"`
	Does IssueMove   `json:"does"`
}

var IssueClosedStatuses = [2]IssueStatus{IssueStatusDone, IssueStatusCanceled}

var IssueStatusOrder = [6]IssueStatus{
	IssueStatusInProgress,
	IssueStatusInReview,
	IssueStatusTodo,
	IssueStatusBacklog,
	IssueStatusDone,
	IssueStatusCanceled,
}

type IssueRef struct {
	Id     string `json:"id"`
	Number *int64 `json:"number,omitempty"`
}

func ParseIssueRef(raw string) (IssueRef, bool) {
	id := strings.TrimLeft(strings.TrimSpace(raw), "#")
	if id == "" {
		return IssueRef{}, false
	}
	var num *int64
	if n, err := strconv.ParseInt(id, 10, 64); err == nil && strconv.FormatInt(n, 10) == id {
		num = &n
	}
	return IssueRef{Id: id, Number: num}, true
}

func (r IssueRef) Matches(issue Issue) bool {
	return issue.Id == r.Id || (r.Number != nil && *r.Number == issue.Number)
}

type PullRequestState string

const (
	PullRequestStateOpen   PullRequestState = "open"
	PullRequestStateMerged PullRequestState = "merged"
	PullRequestStateClosed PullRequestState = "closed"
)

func ParsePullRequestState(s string) (PullRequestState, bool) {
	return parseEnum(s, PullRequestStateOpen, PullRequestStateMerged, PullRequestStateClosed)
}

func (s *PullRequestState) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "PullRequestState", ParsePullRequestState, s)
}

type PullRequest struct {
	Url    string           `json:"url"`
	Number int64            `json:"number"`
	State  PullRequestState `json:"state"`
}

type GitHubRefKind string

const (
	GitHubRefKindPullRequest GitHubRefKind = "pull_request"
	GitHubRefKindIssue       GitHubRefKind = "issue"
)

func ParseGitHubRefKind(s string) (GitHubRefKind, bool) {
	return parseEnum(s, GitHubRefKindPullRequest, GitHubRefKindIssue)
}

func (k *GitHubRefKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "GitHubRefKind", ParseGitHubRefKind, k)
}

type GitHubRefState string

const (
	GitHubRefStateDraft     GitHubRefState = "draft"
	GitHubRefStateOpen      GitHubRefState = "open"
	GitHubRefStateMerged    GitHubRefState = "merged"
	GitHubRefStateCompleted GitHubRefState = "completed"
	GitHubRefStateClosed    GitHubRefState = "closed"
)

func ParseGitHubRefState(s string) (GitHubRefState, bool) {
	return parseEnum(s, GitHubRefStateDraft, GitHubRefStateOpen, GitHubRefStateMerged, GitHubRefStateCompleted, GitHubRefStateClosed)
}

func (s *GitHubRefState) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "GitHubRefState", ParseGitHubRefState, s)
}

type GitHubRefOrigin string

const (
	GitHubRefOriginDelivery GitHubRefOrigin = "delivery"
	GitHubRefOriginMention  GitHubRefOrigin = "mention"
)

func ParseGitHubRefOrigin(s string) (GitHubRefOrigin, bool) {
	return parseEnum(s, GitHubRefOriginDelivery, GitHubRefOriginMention)
}

func (o *GitHubRefOrigin) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "GitHubRefOrigin", ParseGitHubRefOrigin, o)
}

type GitHubChecks struct {
	Passed  uint32 `json:"passed"`
	Failed  uint32 `json:"failed"`
	Pending uint32 `json:"pending"`
}

type GitHubRef struct {
	Kind      GitHubRefKind   `json:"kind"`
	Origin    GitHubRefOrigin `json:"origin"`
	Url       string          `json:"url"`
	Repo      string          `json:"repo"`
	Number    int64           `json:"number"`
	Title     *string         `json:"title,omitempty"`
	State     *GitHubRefState `json:"state,omitempty"`
	Author    *string         `json:"author,omitempty"`
	Head      *string         `json:"head,omitempty"`
	Base      *string         `json:"base,omitempty"`
	Additions *int64          `json:"additions,omitempty"`
	Deletions *int64          `json:"deletions,omitempty"`
	Checks    *GitHubChecks   `json:"checks,omitempty"`
	Labels    *[]string       `json:"labels,omitempty"`
}

type Finding struct {
	Id       string `json:"id"`
	Text     string `json:"text"`
	At       int64  `json:"at"`
	Resolved bool   `json:"resolved"`
}

type IssueRefining struct {
	Session SessionId `json:"session"`
	Name    string    `json:"name"`
}

type Question struct {
	Question string   `json:"question"`
	Options  []string `json:"options"`
}

func (q Question) MarshalJSON() ([]byte, error) {
	type alias Question
	cp := alias(q)
	cp.Options = NonNilSlice(cp.Options)
	return json.Marshal(cp)
}

type AcceptanceResult string

const (
	AcceptanceResultPending       AcceptanceResult = "pending"
	AcceptanceResultPass          AcceptanceResult = "pass"
	AcceptanceResultFail          AcceptanceResult = "fail"
	AcceptanceResultNotApplicable AcceptanceResult = "na"
)

var AllAcceptanceResults = []AcceptanceResult{
	AcceptanceResultPending,
	AcceptanceResultPass,
	AcceptanceResultFail,
	AcceptanceResultNotApplicable,
}

func ParseAcceptanceResult(s string) (AcceptanceResult, bool) {
	switch AcceptanceResult(strings.TrimSpace(s)) {
	case AcceptanceResultPending, AcceptanceResultPass, AcceptanceResultFail, AcceptanceResultNotApplicable:
		return AcceptanceResult(strings.TrimSpace(s)), true
	default:
		return "", false
	}
}

func (r *AcceptanceResult) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "AcceptanceResult", ParseAcceptanceResult, r)
}

type AcceptanceProgress struct {
	Passed        int64 `json:"passed"`
	Failed        int64 `json:"failed"`
	Pending       int64 `json:"pending"`
	NotApplicable int64 `json:"notApplicable"`
	Total         int64 `json:"total"`
}

type AcceptancePreset string

const (
	AcceptancePresetGeneral  AcceptancePreset = "general"
	AcceptancePresetUiReview AcceptancePreset = "ui_review"
)

func ParseAcceptancePreset(s string) (AcceptancePreset, bool) {
	return parseEnum(s, AcceptancePresetGeneral, AcceptancePresetUiReview)
}

func (p *AcceptancePreset) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "AcceptancePreset", ParseAcceptancePreset, p)
}

type EvidenceSide string

const (
	EvidenceSideBefore EvidenceSide = "before"
	EvidenceSideAfter  EvidenceSide = "after"
)

func ParseEvidenceSide(s string) (EvidenceSide, bool) {
	return parseEnum(s, EvidenceSideBefore, EvidenceSideAfter)
}

func (e *EvidenceSide) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "EvidenceSide", ParseEvidenceSide, e)
}

type IssueEvidenceInput struct {
	Id           string       `json:"id"`
	Row          string       `json:"row"`
	Side         EvidenceSide `json:"side"`
	Label        *string      `json:"label,omitempty"`
	SourcePath   *string      `json:"sourcePath,omitempty"`
	AttachmentId *string      `json:"attachmentId,omitempty"`
}

type IssueStageKind string

const (
	IssueStageKindDraft     IssueStageKind = "draft"
	IssueStageKindQueued    IssueStageKind = "queued"
	IssueStageKindWorking   IssueStageKind = "working"
	IssueStageKindAsking    IssueStageKind = "asking"
	IssueStageKindReviewing IssueStageKind = "reviewing"
	IssueStageKindStuck     IssueStageKind = "stuck"
	IssueStageKindDone      IssueStageKind = "done"
	IssueStageKindCanceled  IssueStageKind = "canceled"
)

var AllIssueStageKinds = []IssueStageKind{
	IssueStageKindDraft,
	IssueStageKindQueued,
	IssueStageKindWorking,
	IssueStageKindAsking,
	IssueStageKindReviewing,
	IssueStageKindStuck,
	IssueStageKindDone,
	IssueStageKindCanceled,
}

func ParseIssueStageKind(s string) (IssueStageKind, bool) {
	return ParseWireEnum(s, AllIssueStageKinds)
}

func (k IssueStageKind) WantsUser() bool {
	return k == IssueStageKindAsking || k == IssueStageKindReviewing || k == IssueStageKindStuck
}

func (k *IssueStageKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "IssueStageKind", ParseIssueStageKind, k)
}

type StuckReason string

const (
	StuckReasonFailed      StuckReason = "failed"
	StuckReasonConflict    StuckReason = "conflict"
	StuckReasonInterrupted StuckReason = "interrupted"
	StuckReasonQuiet       StuckReason = "quiet"
)

func ParseStuckReason(s string) (StuckReason, bool) {
	return parseEnum(s, StuckReasonFailed, StuckReasonConflict, StuckReasonInterrupted, StuckReasonQuiet)
}

func (r *StuckReason) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "StuckReason", ParseStuckReason, r)
}

type IssueAct string

const (
	IssueActStart       IssueAct = "start"
	IssueActAnswer      IssueAct = "answer"
	IssueActReject      IssueAct = "reject"
	IssueActComplete    IssueAct = "complete"
	IssueActAcknowledge IssueAct = "acknowledge"
	IssueActResolve     IssueAct = "resolve"
	IssueActResume      IssueAct = "resume"
	IssueActCure        IssueAct = "cure"
	IssueActTell        IssueAct = "tell"
	IssueActStop        IssueAct = "stop"
	IssueActClose       IssueAct = "close"
	IssueActReopen      IssueAct = "reopen"
)

func ParseIssueAct(s string) (IssueAct, bool) {
	return parseEnum(s, IssueActStart, IssueActAnswer, IssueActReject, IssueActComplete, IssueActAcknowledge, IssueActResolve, IssueActResume, IssueActCure, IssueActTell, IssueActStop, IssueActClose, IssueActReopen)
}

func (a *IssueAct) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "IssueAct", ParseIssueAct, a)
}

type ActWords string

const (
	ActWordsNone     ActWords = "none"
	ActWordsOptional ActWords = "optional"
	ActWordsRequired ActWords = "required"
)

func ParseActWords(s string) (ActWords, bool) {
	return parseEnum(s, ActWordsNone, ActWordsOptional, ActWordsRequired)
}

func (w *ActWords) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ActWords", ParseActWords, w)
}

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
			return nil, errors.New("IssueAction(move): missing status or words")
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
			return errors.New("IssueAction(move): missing status or words")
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
			return nil, errors.New("IssueActivityPayload(tags_changed): nil")
		}
		cp := IssueActivityStringListChanged{Added: NonNilSlice(p.TagsChanged.Added), Removed: NonNilSlice(p.TagsChanged.Removed)}
		return MarshalTaggedValue("kind", p.Kind, cp)
	case IssueActivityPayloadKindParentChanged:
		return MarshalTaggedOpt("kind", p.Kind, p.ParentChanged)
	case IssueActivityPayloadKindDependenciesChanged:
		if p.DependenciesChanged == nil {
			return nil, errors.New("IssueActivityPayload(dependencies_changed): nil")
		}
		cp := IssueActivityStringListChanged{Added: NonNilSlice(p.DependenciesChanged.Added), Removed: NonNilSlice(p.DependenciesChanged.Removed)}
		return MarshalTaggedValue("kind", p.Kind, cp)
	case IssueActivityPayloadKindRelationsChanged:
		if p.RelationsChanged == nil {
			return nil, errors.New("IssueActivityPayload(relations_changed): nil")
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
