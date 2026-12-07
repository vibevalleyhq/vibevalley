package protocol

import (
	"encoding/json"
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
	switch IssueRelationKind(s) {
	case IssueRelationKindDuplicate, IssueRelationKindRelated:
		return IssueRelationKind(s), true
	default:
		return "", false
	}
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
	switch ActorRefKind(s) {
	case ActorRefKindUser, ActorRefKindAgent:
		return ActorRefKind(s), true
	default:
		return "", false
	}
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
	switch Landing(s) {
	case LandingMerged, LandingPullRequest, LandingSubmitted, LandingKept, LandingNone:
		return Landing(s), true
	default:
		return "", false
	}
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
		return json.Marshal(struct {
			Kind DeliveryReceiptKind `json:"kind"`
			*DeliveryReceiptPullRequest
		}{r.Kind, r.PullRequest})
	case DeliveryReceiptKindCommit:
		return json.Marshal(struct {
			Kind DeliveryReceiptKind `json:"kind"`
			*DeliveryReceiptCommit
		}{r.Kind, r.Commit})
	case DeliveryReceiptKindNote:
		return json.Marshal(struct {
			Kind DeliveryReceiptKind `json:"kind"`
			*DeliveryReceiptNote
		}{r.Kind, r.Note})
	case DeliveryReceiptKindAnswer:
		return json.Marshal(struct {
			Kind DeliveryReceiptKind `json:"kind"`
			*DeliveryReceiptAnswer
		}{r.Kind, r.Answer})
	default:
		return nil, fmt.Errorf("DeliveryReceipt: unknown kind %q", r.Kind)
	}
}

func (r *DeliveryReceipt) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind DeliveryReceiptKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*r = DeliveryReceipt{Kind: tag.Kind}
	switch tag.Kind {
	case DeliveryReceiptKindPullRequest:
		var v DeliveryReceiptPullRequest
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		r.PullRequest = &v
	case DeliveryReceiptKindCommit:
		var v DeliveryReceiptCommit
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		r.Commit = &v
	case DeliveryReceiptKindNote:
		var v DeliveryReceiptNote
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		r.Note = &v
	case DeliveryReceiptKindAnswer:
		var v DeliveryReceiptAnswer
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		r.Answer = &v
	default:
		return fmt.Errorf("DeliveryReceipt: unknown kind %q", tag.Kind)
	}
	return nil
}

type IssueCanceled string

const (
	IssueCanceledDismissed IssueCanceled = "dismissed"
	IssueCanceledLost      IssueCanceled = "lost"
)

func ParseIssueCanceled(s string) (IssueCanceled, bool) {
	switch IssueCanceled(s) {
	case IssueCanceledDismissed, IssueCanceledLost:
		return IssueCanceled(s), true
	default:
		return "", false
	}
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
	switch Priority(s) {
	case PriorityUrgent, PriorityHigh, PriorityMedium, PriorityLow:
		return Priority(s), true
	default:
		return "", false
	}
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
	switch IssueStatus(s) {
	case IssueStatusBacklog, IssueStatusTodo, IssueStatusInProgress, IssueStatusInReview, IssueStatusDone, IssueStatusCanceled:
		return IssueStatus(s), true
	default:
		return "", false
	}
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
	switch IssueMove(s) {
	case IssueMoveStart, IssueMoveUnqueue, IssueMoveRound, IssueMoveReopen,
		IssueMoveRevive, IssueMoveTrack, IssueMoveComplete, IssueMoveCancel, IssueMoveDrop:
		return IssueMove(s), true
	default:
		return "", false
	}
}

func (m *IssueMove) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "IssueMove", ParseIssueMove, m)
}

type IssueMoveOption struct {
	To   IssueStatus `json:"to"`
	Does IssueMove   `json:"does"`
}

type IssueStatusTone string

const (
	IssueStatusToneFaint IssueStatusTone = "faint"
	IssueStatusToneMuted IssueStatusTone = "muted"
	IssueStatusToneWater IssueStatusTone = "water"
	IssueStatusToneWheat IssueStatusTone = "wheat"
	IssueStatusToneLeaf  IssueStatusTone = "leaf"
)

func ParseIssueStatusTone(s string) (IssueStatusTone, bool) {
	switch IssueStatusTone(s) {
	case IssueStatusToneFaint, IssueStatusToneMuted, IssueStatusToneWater, IssueStatusToneWheat, IssueStatusToneLeaf:
		return IssueStatusTone(s), true
	default:
		return "", false
	}
}

func (t *IssueStatusTone) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "IssueStatusTone", ParseIssueStatusTone, t)
}

type IssueStatusSpec struct {
	Status IssueStatus     `json:"status"`
	Closed bool            `json:"closed"`
	Order  uint32          `json:"order"`
	Tone   IssueStatusTone `json:"tone"`
}

var issueStatusSpecs = [6]IssueStatusSpec{
	{Status: IssueStatusBacklog, Closed: false, Order: 3, Tone: IssueStatusToneFaint},
	{Status: IssueStatusTodo, Closed: false, Order: 2, Tone: IssueStatusToneMuted},
	{Status: IssueStatusInProgress, Closed: false, Order: 0, Tone: IssueStatusToneWater},
	{Status: IssueStatusInReview, Closed: false, Order: 1, Tone: IssueStatusToneWheat},
	{Status: IssueStatusDone, Closed: true, Order: 4, Tone: IssueStatusToneLeaf},
	{Status: IssueStatusCanceled, Closed: true, Order: 5, Tone: IssueStatusToneFaint},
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

func AllIssueStatusSpecs() []IssueStatusSpec {
	out := make([]IssueStatusSpec, len(issueStatusSpecs))
	copy(out, issueStatusSpecs[:])
	return out
}

func (s IssueStatus) Spec() IssueStatusSpec {
	switch s {
	case IssueStatusBacklog:
		return issueStatusSpecs[0]
	case IssueStatusTodo:
		return issueStatusSpecs[1]
	case IssueStatusInProgress:
		return issueStatusSpecs[2]
	case IssueStatusInReview:
		return issueStatusSpecs[3]
	case IssueStatusDone:
		return issueStatusSpecs[4]
	case IssueStatusCanceled:
		return issueStatusSpecs[5]
	default:
		return issueStatusSpecs[0]
	}
}

type IssueScope string

const (
	IssueScopeAll     IssueScope = "all"
	IssueScopeActive  IssueScope = "active"
	IssueScopeBacklog IssueScope = "backlog"
	IssueScopeReview  IssueScope = "review"
	IssueScopeClosed  IssueScope = "closed"
)

var AllIssueScopes = []IssueScope{
	IssueScopeAll,
	IssueScopeActive,
	IssueScopeBacklog,
	IssueScopeReview,
	IssueScopeClosed,
}

func ParseIssueScope(s string) (IssueScope, bool) {
	switch IssueScope(s) {
	case IssueScopeAll, IssueScopeActive, IssueScopeBacklog, IssueScopeReview, IssueScopeClosed:
		return IssueScope(s), true
	default:
		return "", false
	}
}

func (s *IssueScope) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "IssueScope", ParseIssueScope, s)
}

func (s IssueScope) Contains(status IssueStatus) bool {
	switch s {
	case IssueScopeAll:
		return true
	case IssueScopeActive:
		return !status.IsClosed()
	case IssueScopeBacklog:
		return status == IssueStatusBacklog
	case IssueScopeReview:
		return status == IssueStatusInReview
	case IssueScopeClosed:
		return status.IsClosed()
	default:
		return false
	}
}

func (s IssueScope) Statuses() []IssueStatus {
	out := make([]IssueStatus, 0, len(AllIssueStatuses))
	for _, st := range AllIssueStatuses {
		if s.Contains(st) {
			out = append(out, st)
		}
	}
	return out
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
	switch PullRequestState(s) {
	case PullRequestStateOpen, PullRequestStateMerged, PullRequestStateClosed:
		return PullRequestState(s), true
	default:
		return "", false
	}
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
	switch GitHubRefKind(s) {
	case GitHubRefKindPullRequest, GitHubRefKindIssue:
		return GitHubRefKind(s), true
	default:
		return "", false
	}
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
	switch GitHubRefState(s) {
	case GitHubRefStateDraft, GitHubRefStateOpen, GitHubRefStateMerged, GitHubRefStateCompleted, GitHubRefStateClosed:
		return GitHubRefState(s), true
	default:
		return "", false
	}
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
	switch GitHubRefOrigin(s) {
	case GitHubRefOriginDelivery, GitHubRefOriginMention:
		return GitHubRefOrigin(s), true
	default:
		return "", false
	}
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

type AcceptanceCheck struct {
	Row     string           `json:"row"`
	Result  AcceptanceResult `json:"result"`
	Proof   string           `json:"proof"`
	Compare []ComparePair    `json:"compare,omitempty"`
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
	switch AcceptancePreset(s) {
	case AcceptancePresetGeneral, AcceptancePresetUiReview:
		return AcceptancePreset(s), true
	default:
		return "", false
	}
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
	switch EvidenceSide(s) {
	case EvidenceSideBefore, EvidenceSideAfter:
		return EvidenceSide(s), true
	default:
		return "", false
	}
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
	switch IssueStageKind(s) {
	case IssueStageKindDraft, IssueStageKindQueued, IssueStageKindWorking, IssueStageKindAsking,
		IssueStageKindReviewing, IssueStageKindStuck, IssueStageKindDone, IssueStageKindCanceled:
		return IssueStageKind(s), true
	default:
		return "", false
	}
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
	switch StuckReason(s) {
	case StuckReasonFailed, StuckReasonConflict, StuckReasonInterrupted, StuckReasonQuiet:
		return StuckReason(s), true
	default:
		return "", false
	}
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
	switch IssueAct(s) {
	case IssueActStart, IssueActAnswer, IssueActReject, IssueActComplete, IssueActAcknowledge,
		IssueActResolve, IssueActResume, IssueActCure, IssueActTell, IssueActStop, IssueActClose, IssueActReopen:
		return IssueAct(s), true
	default:
		return "", false
	}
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
	switch ActWords(s) {
	case ActWordsNone, ActWordsOptional, ActWordsRequired:
		return ActWords(s), true
	default:
		return "", false
	}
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
	CreatedAt int64                `json:"createdAt"`
}

type Milestone struct {
	At   int64         `json:"at"`
	Kind MilestoneKind `json:"kind"`
	Who  *string       `json:"who,omitempty"`
	Text string        `json:"text"`
	Said *string       `json:"said,omitempty"`
	Run  *string       `json:"run,omitempty"`
	Fix  *Missing      `json:"fix,omitempty"`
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

type ActivityFoldEntry struct {
	Key            string         `json:"key"`
	At             int64          `json:"at"`
	DayKey         string         `json:"dayKey"`
	IsMessage      bool           `json:"isMessage"`
	MilestoneKind  *MilestoneKind `json:"milestoneKind,omitempty"`
	HasSaid        bool           `json:"hasSaid"`
	AttachRunSteps bool           `json:"attachRunSteps"`
}

type ActivityFoldRowKind string

const (
	ActivityFoldRowKindDay  ActivityFoldRowKind = "day"
	ActivityFoldRowKindItem ActivityFoldRowKind = "item"
	ActivityFoldRowKindFold ActivityFoldRowKind = "fold"
)

type ActivityFoldRow struct {
	Kind    ActivityFoldRowKind `json:"kind"`
	Key     string              `json:"key"`
	At      int64               `json:"at,omitempty"`
	Index   uint32              `json:"index,omitempty"`
	Quiet   bool                `json:"quiet,omitempty"`
	Indices []uint32            `json:"indices,omitempty"`
}

func (r ActivityFoldRow) MarshalJSON() ([]byte, error) {
	switch r.Kind {
	case ActivityFoldRowKindDay:
		return json.Marshal(struct {
			Kind ActivityFoldRowKind `json:"kind"`
			Key  string              `json:"key"`
			At   int64               `json:"at"`
		}{r.Kind, r.Key, r.At})
	case ActivityFoldRowKindItem:
		return json.Marshal(struct {
			Kind  ActivityFoldRowKind `json:"kind"`
			Key   string              `json:"key"`
			Index uint32              `json:"index"`
			Quiet bool                `json:"quiet"`
		}{r.Kind, r.Key, r.Index, r.Quiet})
	case ActivityFoldRowKindFold:
		return json.Marshal(struct {
			Kind    ActivityFoldRowKind `json:"kind"`
			Key     string              `json:"key"`
			Indices []uint32            `json:"indices"`
		}{r.Kind, r.Key, NonNilSlice(r.Indices)})
	default:
		return nil, fmt.Errorf("ActivityFoldRow: unknown kind %q", r.Kind)
	}
}

func (r *ActivityFoldRow) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind ActivityFoldRowKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Kind {
	case ActivityFoldRowKindDay:
		var v struct {
			Key string `json:"key"`
			At  int64  `json:"at"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*r = ActivityFoldRow{Kind: tag.Kind, Key: v.Key, At: v.At}
	case ActivityFoldRowKindItem:
		var v struct {
			Key   string `json:"key"`
			Index uint32 `json:"index"`
			Quiet bool   `json:"quiet"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*r = ActivityFoldRow{Kind: tag.Kind, Key: v.Key, Index: v.Index, Quiet: v.Quiet}
	case ActivityFoldRowKindFold:
		var v struct {
			Key     string   `json:"key"`
			Indices []uint32 `json:"indices"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*r = ActivityFoldRow{Kind: tag.Kind, Key: v.Key, Indices: v.Indices}
	default:
		return fmt.Errorf("ActivityFoldRow: unknown kind %q", tag.Kind)
	}
	return nil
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
	switch Deliverable(s) {
	case DeliverableChange, DeliverableBranch, DeliverableAnswer, DeliverablePullRequest:
		return Deliverable(s), true
	default:
		return "", false
	}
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
	Checks          []AcceptanceCheck   `json:"checks"`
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

type Issue struct {
	Constraints      *IssueConstraints   `json:"constraints,omitempty"`
	Id               IssueId             `json:"id"`
	Number           int64               `json:"number"`
	Title            string              `json:"title"`
	Description      string              `json:"description"`
	Mandate          IssueMandate        `json:"mandate"`
	Conflict         *Conflict           `json:"conflict,omitempty"`
	Repo             *string             `json:"repo,omitempty"`
	MachineId        *string             `json:"machineId,omitempty"`
	Assignments      []Assignment        `json:"assignments"`
	AssignedAgent    *string             `json:"assignedAgent,omitempty"`
	Sessions         []SessionId         `json:"sessions,omitempty"`
	Priority         Priority            `json:"priority"`
	Rank             *int64              `json:"rank,omitempty"`
	CreatedAt        int64               `json:"createdAt"`
	QueuedAt         *int64              `json:"queuedAt,omitempty"`
	ClosedAt         *int64              `json:"closedAt,omitempty"`
	Delivered        *Landing            `json:"delivered,omitempty"`
	Canceled         *IssueCanceled      `json:"canceled,omitempty"`
	Parent           *IssueId            `json:"parent,omitempty"`
	BlockedBy        []IssueId           `json:"blockedBy"`
	Cron             *string             `json:"cron,omitempty"`
	Status           IssueStatus         `json:"status"`
	Moves            []IssueMoveOption   `json:"moves"`
	PullRequest      *PullRequest        `json:"pullRequest,omitempty"`
	Deliver          Deliverable         `json:"deliver"`
	ReviewedAt       *int64              `json:"reviewedAt,omitempty"`
	DeliveryEvidence *DeliveryEvidence   `json:"deliveryEvidence,omitempty"`
	DeliveryReceipt  *DeliveryReceipt    `json:"deliveryReceipt,omitempty"`
	Findings         []Finding           `json:"findings"`
	Questions        []Question          `json:"questions"`
	Refining         *IssueRefining      `json:"refining,omitempty"`
	LastRun          *IssueLastRun       `json:"lastRun,omitempty"`
	Answer           *IssueAnswer        `json:"answer,omitempty"`
	Stage            IssueStage          `json:"stage"`
	Attachments      []Attachment        `json:"attachments,omitempty"`
	Tags             []string            `json:"tags,omitempty"`
	StartAt          *JsNumber           `json:"startAt,omitempty"`
	DueAt            *JsNumber           `json:"dueAt,omitempty"`
	Owner            *ActorRef           `json:"owner,omitempty"`
	Relations        []IssueRelation     `json:"relations,omitempty"`
	Projects         []string            `json:"projects,omitempty"`
	BodyNoteId       NoteId              `json:"bodyNoteId"`
	AcceptanceNoteId *NoteId             `json:"acceptanceNoteId,omitempty"`
	Acceptance       *AcceptanceProgress `json:"acceptance,omitempty"`
}

func (i Issue) MarshalJSON() ([]byte, error) {
	type alias Issue
	cp := alias(i)
	cp.Assignments = NonNilSlice(cp.Assignments)
	cp.BlockedBy = NonNilSlice(cp.BlockedBy)
	cp.Moves = NonNilSlice(cp.Moves)
	cp.Findings = NonNilSlice(cp.Findings)
	cp.Questions = NonNilSlice(cp.Questions)
	return json.Marshal(cp)
}

type AppliedIssue struct {
	Issue
	Seq int64 `json:"seq"`
}

func (a AppliedIssue) MarshalJSON() ([]byte, error) {
	type rawIssue Issue
	cp := rawIssue(a.Issue)
	cp.Assignments = NonNilSlice(cp.Assignments)
	cp.BlockedBy = NonNilSlice(cp.BlockedBy)
	cp.Moves = NonNilSlice(cp.Moves)
	cp.Findings = NonNilSlice(cp.Findings)
	cp.Questions = NonNilSlice(cp.Questions)
	return json.Marshal(struct {
		rawIssue
		Seq int64 `json:"seq"`
	}{cp, a.Seq})
}

func AppliedIssueFrom(issue Issue, seq int64) AppliedIssue {
	issue.FillAssignmentFields()
	return AppliedIssue{Issue: issue, Seq: seq}
}

type IssueUpdate struct {
	Title           *string          `json:"title,omitempty"`
	Description     *string          `json:"description,omitempty"`
	Repo            *string          `json:"repo,omitempty"`
	Agent           *string          `json:"agent,omitempty"`
	MachineId       *string          `json:"machineId,omitempty"`
	Priority        *Priority        `json:"priority,omitempty"`
	Acceptance      *[]string        `json:"acceptance,omitempty"`
	Deliver         *Deliverable     `json:"deliver,omitempty"`
	Before          *string          `json:"before,omitempty"`
	Attachments     *[]string        `json:"attachments,omitempty"`
	Parent          *string          `json:"parent,omitempty"`
	BlockedBy       *[]string        `json:"blockedBy,omitempty"`
	Tags            *[]string        `json:"tags,omitempty"`
	StartAt         *JsNumber        `json:"startAt,omitempty"`
	DueAt           *JsNumber        `json:"dueAt,omitempty"`
	Owner           *ActorRef        `json:"owner,omitempty"`
	Relations       *[]IssueRelation `json:"relations,omitempty"`
	DeliveryReceipt *DeliveryReceipt `json:"deliveryReceipt,omitempty"`
}

type IssueHistory struct {
	Issue           Issue             `json:"issue"`
	Summary         BoardIssueSummary `json:"summary"`
	Sessions        []Session         `json:"sessions"`
	MissingSessions []SessionId       `json:"missingSessions"`
}

func (h IssueHistory) MarshalJSON() ([]byte, error) {
	type alias IssueHistory
	cp := alias(h)
	cp.Sessions = NonNilSlice(cp.Sessions)
	cp.MissingSessions = NonNilSlice(cp.MissingSessions)
	return json.Marshal(cp)
}

type IssueRefineRequest struct {
	Text *string      `json:"text,omitempty"`
	Edit *IssueUpdate `json:"edit,omitempty"`
}

type IssueRequest struct {
	Constraints      *IssueConstraints `json:"constraints,omitempty"`
	Title            string            `json:"title"`
	Parent           *IssueId          `json:"parent,omitempty"`
	BlockedBy        *[]IssueId        `json:"blockedBy,omitempty"`
	Description      *string           `json:"description,omitempty"`
	Repo             *string           `json:"repo,omitempty"`
	Agent            *string           `json:"agent,omitempty"`
	MachineId        *string           `json:"machineId,omitempty"`
	Priority         *Priority         `json:"priority,omitempty"`
	Deliver          *Deliverable      `json:"deliver,omitempty"`
	AutoSubmitPr     *bool             `json:"autoSubmitPr,omitempty"`
	Acceptance       *[]string         `json:"acceptance,omitempty"`
	AcceptancePreset *AcceptancePreset `json:"acceptancePreset,omitempty"`
	Attachments      *[]string         `json:"attachments,omitempty"`
	Tags             *[]string         `json:"tags,omitempty"`
	StartAt          *JsNumber         `json:"startAt,omitempty"`
	DueAt            *JsNumber         `json:"dueAt,omitempty"`
	Owner            *ActorRef         `json:"owner,omitempty"`
	Relations        *[]IssueRelation  `json:"relations,omitempty"`
	BodyNoteId       *NoteId           `json:"bodyNoteId,omitempty"`
	RequestKey       *string           `json:"requestKey,omitempty"`
}

type CommentRequest struct {
	Text    string  `json:"text"`
	SendKey *string `json:"sendKey,omitempty"`
}

type IssueReviewRequest struct {
	Revision *ReviewRevision `json:"revision,omitempty"`
	Pass     bool            `json:"pass"`
	Findings *[]string       `json:"findings,omitempty"`
	Text     *string         `json:"text,omitempty"`
}

type IssueFilter struct {
	Status    *IssueStatus `json:"status,omitempty"`
	Text      *string      `json:"text,omitempty"`
	Repo      *string      `json:"repo,omitempty"`
	Tag       *string      `json:"tag,omitempty"`
	Limit     *int64       `json:"limit,omitempty"`
	Closed    *bool        `json:"closed,omitempty"`
	WantsUser *bool        `json:"wantsUser,omitempty"`
}

type IssueChildDraft struct {
	Id         string    `json:"id"`
	Title      *string   `json:"title,omitempty"`
	Brief      string    `json:"brief"`
	Needs      *[]string `json:"needs,omitempty"`
	Agent      *string   `json:"agent,omitempty"`
	Check      *string   `json:"check,omitempty"`
	Scope      *[]string `json:"scope,omitempty"`
	Acceptance *bool     `json:"acceptance,omitempty"`
}

type IssueSplitRequest struct {
	Title *string           `json:"title,omitempty"`
	Tasks []IssueChildDraft `json:"tasks"`
}

func (r IssueSplitRequest) MarshalJSON() ([]byte, error) {
	type alias IssueSplitRequest
	cp := alias(r)
	cp.Tasks = NonNilSlice(cp.Tasks)
	return json.Marshal(cp)
}

type IssueStatusRequest struct {
	Revision        *ReviewRevision  `json:"revision,omitempty"`
	Status          IssueStatus      `json:"status"`
	Text            *string          `json:"text,omitempty"`
	Agent           *string          `json:"agent,omitempty"`
	Edit            *IssueUpdate     `json:"edit,omitempty"`
	DeliveryReceipt *DeliveryReceipt `json:"deliveryReceipt,omitempty"`
	RequestKey      *string          `json:"requestKey,omitempty"`
}

type FactSessionReported struct {
	At        int64             `json:"at"`
	Id        SessionId         `json:"id"`
	Run       *string           `json:"run,omitempty"`
	Outcome   Outcome           `json:"outcome"`
	Phase     *PhaseRestingOnly `json:"phase,omitempty"`
	Summary   string            `json:"summary"`
	Runs      int64             `json:"runs"`
	Spent     *Spent            `json:"spent,omitempty"`
	Questions []Question        `json:"questions"`
	Answer    *IssueAnswer      `json:"answer,omitempty"`
}

func (f FactSessionReported) MarshalJSON() ([]byte, error) {
	type alias FactSessionReported
	cp := alias(f)
	cp.Questions = NonNilSlice(cp.Questions)
	return json.Marshal(cp)
}

type FactIssueChanged struct {
	At    int64 `json:"at"`
	Issue Issue `json:"issue"`
}

type FactIssueRemoved struct {
	At int64   `json:"at"`
	Id IssueId `json:"id"`
}

type IssueWatchKind string

const (
	IssueWatchKindHistory IssueWatchKind = "history"
	IssueWatchKindState   IssueWatchKind = "state"
	IssueWatchKindEvent   IssueWatchKind = "event"
	IssueWatchKindGap     IssueWatchKind = "gap"
	IssueWatchKindMissing IssueWatchKind = "missing"
)

type IssueWatchHistory struct {
	Session SessionId      `json:"session"`
	Events  []SessionEvent `json:"events"`
}
type IssueWatchState struct {
	Issue           Issue       `json:"issue"`
	Sessions        []Session   `json:"sessions"`
	SessionIds      []SessionId `json:"sessionIds"`
	Settled         bool        `json:"settled"`
	OmittedSessions int64       `json:"omittedSessions"`
}
type IssueWatchEvent struct {
	Session SessionId    `json:"session"`
	Event   SessionEvent `json:"event"`
}
type IssueWatchGap struct {
	Session SessionId `json:"session"`
	Before  *int64    `json:"before,omitempty"`
}
type IssueWatchMissing struct {
	Issue IssueId `json:"issue"`
}

type IssueWatch struct {
	Kind    IssueWatchKind     `json:"kind"`
	History *IssueWatchHistory `json:"-"`
	State   *IssueWatchState   `json:"-"`
	Event   *IssueWatchEvent   `json:"-"`
	Gap     *IssueWatchGap     `json:"-"`
	Missing *IssueWatchMissing `json:"-"`
}

func (w IssueWatch) MarshalJSON() ([]byte, error) {
	switch w.Kind {
	case IssueWatchKindHistory:
		if w.History == nil {
			return nil, fmt.Errorf("IssueWatch(history): nil")
		}
		return json.Marshal(struct {
			Kind    IssueWatchKind `json:"kind"`
			Session SessionId      `json:"session"`
			Events  []SessionEvent `json:"events"`
		}{w.Kind, w.History.Session, NonNilSlice(w.History.Events)})
	case IssueWatchKindState:
		if w.State == nil {
			return nil, fmt.Errorf("IssueWatch(state): nil")
		}
		return json.Marshal(struct {
			Kind            IssueWatchKind `json:"kind"`
			Issue           Issue          `json:"issue"`
			Sessions        []Session      `json:"sessions"`
			SessionIds      []SessionId    `json:"sessionIds"`
			Settled         bool           `json:"settled"`
			OmittedSessions int64          `json:"omittedSessions"`
		}{w.Kind, w.State.Issue, NonNilSlice(w.State.Sessions), NonNilSlice(w.State.SessionIds), w.State.Settled, w.State.OmittedSessions})
	case IssueWatchKindEvent:
		return json.Marshal(struct {
			Kind IssueWatchKind `json:"kind"`
			*IssueWatchEvent
		}{w.Kind, w.Event})
	case IssueWatchKindGap:
		return json.Marshal(struct {
			Kind IssueWatchKind `json:"kind"`
			*IssueWatchGap
		}{w.Kind, w.Gap})
	case IssueWatchKindMissing:
		return json.Marshal(struct {
			Kind IssueWatchKind `json:"kind"`
			*IssueWatchMissing
		}{w.Kind, w.Missing})
	default:
		return nil, fmt.Errorf("IssueWatch: unknown kind %q", w.Kind)
	}
}

func (w *IssueWatch) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind IssueWatchKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*w = IssueWatch{Kind: tag.Kind}
	switch tag.Kind {
	case IssueWatchKindHistory:
		var v IssueWatchHistory
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		w.History = &v
	case IssueWatchKindState:
		var v IssueWatchState
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		w.State = &v
	case IssueWatchKindEvent:
		var v IssueWatchEvent
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		w.Event = &v
	case IssueWatchKindGap:
		var v IssueWatchGap
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		w.Gap = &v
	case IssueWatchKindMissing:
		var v IssueWatchMissing
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		w.Missing = &v
	default:
		return fmt.Errorf("IssueWatch: unknown kind %q", tag.Kind)
	}
	return nil
}

type IssueConversationGetInput struct {
	Id string `json:"id"`
}

type IssueGithubListInput struct {
	Id string `json:"id"`
}

type IssueComment struct {
	Id          string       `json:"id"`
	IssueId     IssueId      `json:"issueId"`
	Author      ActorRef     `json:"author"`
	Body        string       `json:"body"`
	Mentions    []ActorRef   `json:"mentions"`
	Attachments []Attachment `json:"attachments"`
	SendKey     *string      `json:"sendKey,omitempty"`
	CreatedAt   int64        `json:"createdAt"`
	UpdatedAt   *int64       `json:"updatedAt,omitempty"`
}

func (c IssueComment) MarshalJSON() ([]byte, error) {
	type alias IssueComment
	cp := alias(c)
	cp.Mentions = NonNilSlice(cp.Mentions)
	cp.Attachments = NonNilSlice(cp.Attachments)
	return json.Marshal(cp)
}

type IssueCommentListInput struct {
	Id     string    `json:"id"`
	Limit  *JsNumber `json:"limit,omitempty"`
	Before *int64    `json:"before,omitempty"`
}

type IssueCommentCreateInput struct {
	Id          string    `json:"id"`
	Text        string    `json:"text"`
	SendKey     *string   `json:"sendKey,omitempty"`
	Attachments *[]string `json:"attachments,omitempty"`
}

type IssueCommentDeleteInput struct {
	Id        string `json:"id"`
	CommentId string `json:"commentId"`
}

type IssueDiffGetInput struct {
	Id        string  `json:"id"`
	SinceTree *string `json:"sinceTree,omitempty"`
}

type IssueReviewInput struct {
	Revision *ReviewRevision `json:"revision,omitempty"`
	Id       string          `json:"id"`
	Pass     bool            `json:"pass"`
	Findings *[]string       `json:"findings,omitempty"`
	Text     *string         `json:"text,omitempty"`
}

type IssueSplitInput struct {
	Id    string            `json:"id"`
	Title *string           `json:"title,omitempty"`
	Tasks []IssueChildDraft `json:"tasks"`
}

func (i IssueSplitInput) MarshalJSON() ([]byte, error) {
	type alias IssueSplitInput
	cp := alias(i)
	cp.Tasks = NonNilSlice(cp.Tasks)
	return json.Marshal(cp)
}

type IssueGetInput struct {
	Id string `json:"id"`
}

type IssueRunListInput struct {
	Id string `json:"id"`
}

type IssueTimelineGetInput struct {
	Id string `json:"id"`
}

type IssueUpdateInput struct {
	Id              string           `json:"id"`
	Title           *string          `json:"title,omitempty"`
	Description     *string          `json:"description,omitempty"`
	Repo            *string          `json:"repo,omitempty"`
	Agent           *string          `json:"agent,omitempty"`
	MachineId       *string          `json:"machineId,omitempty"`
	Priority        *Priority        `json:"priority,omitempty"`
	Acceptance      *[]string        `json:"acceptance,omitempty"`
	Deliver         *Deliverable     `json:"deliver,omitempty"`
	Before          *string          `json:"before,omitempty"`
	Attachments     *[]string        `json:"attachments,omitempty"`
	Parent          *string          `json:"parent,omitempty"`
	BlockedBy       *[]string        `json:"blockedBy,omitempty"`
	Tags            *[]string        `json:"tags,omitempty"`
	StartAt         *JsNumber        `json:"startAt,omitempty"`
	DueAt           *JsNumber        `json:"dueAt,omitempty"`
	Owner           *ActorRef        `json:"owner,omitempty"`
	Relations       *[]IssueRelation `json:"relations,omitempty"`
	DeliveryReceipt *DeliveryReceipt `json:"deliveryReceipt,omitempty"`
}

type IssueDeleteInput struct {
	Id string `json:"id"`
}

type IssueStatusUpdateInput struct {
	Revision        *ReviewRevision  `json:"revision,omitempty"`
	Id              string           `json:"id"`
	Status          IssueStatus      `json:"status"`
	Text            *string          `json:"text,omitempty"`
	Agent           *string          `json:"agent,omitempty"`
	Edit            *IssueUpdate     `json:"edit,omitempty"`
	DeliveryReceipt *DeliveryReceipt `json:"deliveryReceipt,omitempty"`
	RequestKey      *string          `json:"requestKey,omitempty"`
}

type IssueRefineInput struct {
	Id   string       `json:"id"`
	Text *string      `json:"text,omitempty"`
	Edit *IssueUpdate `json:"edit,omitempty"`
}

type IssueLane string

const (
	IssueLaneBacklog    IssueLane = "backlog"
	IssueLaneTodo       IssueLane = "todo"
	IssueLaneInProgress IssueLane = "in_progress"
	IssueLaneInReview   IssueLane = "in_review"
	IssueLaneDone       IssueLane = "done"
	IssueLaneCanceled   IssueLane = "canceled"
)

func ParseIssueLane(s string) (IssueLane, bool) {
	switch IssueLane(s) {
	case IssueLaneBacklog, IssueLaneTodo, IssueLaneInProgress, IssueLaneInReview, IssueLaneDone, IssueLaneCanceled:
		return IssueLane(s), true
	default:
		return "", false
	}
}

func (l *IssueLane) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "IssueLane", ParseIssueLane, l)
}

type IssueCardKind string

const (
	IssueCardKindTodo         IssueCardKind = "todo"
	IssueCardKindIssue        IssueCardKind = "issue"
	IssueCardKindFamily       IssueCardKind = "family"
	IssueCardKindOrchestrator IssueCardKind = "orchestrator"
)

func ParseIssueCardKind(s string) (IssueCardKind, bool) {
	switch IssueCardKind(s) {
	case IssueCardKindTodo, IssueCardKindIssue, IssueCardKindFamily, IssueCardKindOrchestrator:
		return IssueCardKind(s), true
	default:
		return "", false
	}
}

func (k *IssueCardKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "IssueCardKind", ParseIssueCardKind, k)
}

type IssuePromptKind string

const (
	IssuePromptKindAsking                 IssuePromptKind = "asking"
	IssuePromptKindReviewAfterFailedCheck IssuePromptKind = "review_after_failed_check"
	IssuePromptKindReviewed               IssuePromptKind = "reviewed"
	IssuePromptKindHandedBack             IssuePromptKind = "handed_back"
	IssuePromptKindStuckConflict          IssuePromptKind = "stuck_conflict"
	IssuePromptKindStuckFailed            IssuePromptKind = "stuck_failed"
	IssuePromptKindStuckInterrupted       IssuePromptKind = "stuck_interrupted"
	IssuePromptKindStuckQuiet             IssuePromptKind = "stuck_quiet"
	IssuePromptKindStuckUnknown           IssuePromptKind = "stuck_unknown"
	IssuePromptKindCanceledReopenable     IssuePromptKind = "canceled_reopenable"
)

func ParseIssuePromptKind(s string) (IssuePromptKind, bool) {
	switch IssuePromptKind(s) {
	case IssuePromptKindAsking, IssuePromptKindReviewAfterFailedCheck, IssuePromptKindReviewed,
		IssuePromptKindHandedBack, IssuePromptKindStuckConflict, IssuePromptKindStuckFailed,
		IssuePromptKindStuckInterrupted, IssuePromptKindStuckQuiet, IssuePromptKindStuckUnknown,
		IssuePromptKindCanceledReopenable:
		return IssuePromptKind(s), true
	default:
		return "", false
	}
}

func (p *IssuePromptKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "IssuePromptKind", ParseIssuePromptKind, p)
}

type BoardLaneCounts struct {
	Backlog    int64 `json:"backlog"`
	Todo       int64 `json:"todo"`
	InProgress int64 `json:"inProgress"`
	InReview   int64 `json:"inReview"`
	Done       int64 `json:"done"`
	Canceled   int64 `json:"canceled"`
}

type BoardCardPreview struct {
	AttachmentId *string `json:"attachmentId,omitempty"`
	Url          *string `json:"url,omitempty"`
	IsCompare    bool    `json:"isCompare"`
}

type IssueScheduleSpan struct {
	StartMs          int64 `json:"startMs"`
	EndMs            int64 `json:"endMs"`
	DurationDays     int64 `json:"durationDays"`
	HasExplicitStart bool  `json:"hasExplicitStart"`
	HasExplicitDue   bool  `json:"hasExplicitDue"`
	RolledUp         bool  `json:"rolledUp"`
	Overdue          bool  `json:"overdue"`
}

type BoardScheduleEntry struct {
	IssueId    IssueId           `json:"issueId"`
	Span       IssueScheduleSpan `json:"span"`
	Depth      int64             `json:"depth"`
	IsParent   bool              `json:"isParent"`
	ChildCount int64             `json:"childCount"`
}

type BoardSchedule struct {
	TodayDayMs     int64                `json:"todayDayMs"`
	Scheduled      []BoardScheduleEntry `json:"scheduled"`
	UnscheduledIds []IssueId            `json:"unscheduledIds"`
}

func (s BoardSchedule) MarshalJSON() ([]byte, error) {
	type alias BoardSchedule
	cp := alias(s)
	cp.Scheduled = NonNilSlice(cp.Scheduled)
	cp.UnscheduledIds = NonNilSlice(cp.UnscheduledIds)
	return json.Marshal(cp)
}

type BoardIssueSummary struct {
	Lane        IssueLane          `json:"lane"`
	CardKind    IssueCardKind      `json:"cardKind"`
	FamilyDone  int64              `json:"familyDone"`
	FamilyTotal int64              `json:"familyTotal"`
	Preview     *BoardCardPreview  `json:"preview,omitempty"`
	Schedule    *IssueScheduleSpan `json:"schedule,omitempty"`
}

type BoardSummary struct {
	LaneCounts   BoardLaneCounts              `json:"laneCounts"`
	RunningSlots int64                        `json:"runningSlots"`
	MaxRunning   int64                        `json:"maxRunning"`
	ByIssue      map[string]BoardIssueSummary `json:"byIssue"`
	Schedule     BoardSchedule                `json:"schedule"`
	Tags         []string                     `json:"tags"`
}

func (s BoardSummary) MarshalJSON() ([]byte, error) {
	type alias BoardSummary
	cp := alias(s)
	cp.ByIssue = NonNilMap(cp.ByIssue)
	cp.Tags = NonNilSlice(cp.Tags)
	return json.Marshal(cp)
}

type TriagePatch struct {
	Priority  *Priority        `json:"priority,omitempty"`
	Repo      *string          `json:"repo,omitempty"`
	Agent     *string          `json:"agent,omitempty"`
	Tags      *[]string        `json:"tags,omitempty"`
	Status    *IssueStatus     `json:"status,omitempty"`
	Relations *[]IssueRelation `json:"relations,omitempty"`
	DueAt     *JsNumber        `json:"dueAt,omitempty"`
}

type BacklogTriageSuggestion struct {
	Id          string      `json:"id"`
	IssueId     IssueId     `json:"issueId"`
	IssueNumber int64       `json:"issueNumber"`
	IssueTitle  string      `json:"issueTitle"`
	Reason      string      `json:"reason"`
	Summary     string      `json:"summary"`
	Source      ActorKind   `json:"source"`
	Patch       TriagePatch `json:"patch"`
	CreatedAt   int64       `json:"createdAt"`
}

type DigestIssueRef struct {
	Id     IssueId      `json:"id"`
	Number int64        `json:"number"`
	Title  string       `json:"title"`
	Detail string       `json:"detail"`
	Stuck  *StuckReason `json:"stuck,omitempty"`
}

type DigestProgressSummary struct {
	Asking          []DigestIssueRef `json:"asking"`
	Reviewing       []DigestIssueRef `json:"reviewing"`
	Stuck           []DigestIssueRef `json:"stuck"`
	Working         []DigestIssueRef `json:"working"`
	CompletedRecent []DigestIssueRef `json:"completedRecent"`
	RunsTotal       int64            `json:"runsTotal"`
	RunsCompleted   int64            `json:"runsCompleted"`
	RunsFailed      int64            `json:"runsFailed"`
	RunsInterrupted int64            `json:"runsInterrupted"`
	TokensSpent     int64            `json:"tokensSpent"`
}

func (d DigestProgressSummary) MarshalJSON() ([]byte, error) {
	type alias DigestProgressSummary
	cp := alias(d)
	cp.Asking = NonNilSlice(cp.Asking)
	cp.Reviewing = NonNilSlice(cp.Reviewing)
	cp.Stuck = NonNilSlice(cp.Stuck)
	cp.Working = NonNilSlice(cp.Working)
	cp.CompletedRecent = NonNilSlice(cp.CompletedRecent)
	return json.Marshal(cp)
}

type MorningDigest struct {
	GeneratedAt int64                     `json:"generatedAt"`
	WindowStart int64                     `json:"windowStart"`
	WindowEnd   int64                     `json:"windowEnd"`
	Progress    DigestProgressSummary     `json:"progress"`
	RepoHealth  []RepoHealth              `json:"repoHealth"`
	Triage      []BacklogTriageSuggestion `json:"triage"`
}

func (d MorningDigest) MarshalJSON() ([]byte, error) {
	type alias MorningDigest
	cp := alias(d)
	cp.RepoHealth = NonNilSlice(cp.RepoHealth)
	cp.Triage = NonNilSlice(cp.Triage)
	return json.Marshal(cp)
}

type IssueDigestGetInput struct {
	WindowHours *int64 `json:"windowHours,omitempty"`
}

type BacklogTriageSuggestInput struct {
	IssueId string      `json:"issueId"`
	Reason  string      `json:"reason"`
	Summary *string     `json:"summary,omitempty"`
	Patch   TriagePatch `json:"patch"`
}

type BacklogTriageConfirmInput struct {
	Id string `json:"id"`
}

type BacklogTriageDismissInput struct {
	Id string `json:"id"`
}
