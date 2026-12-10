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
