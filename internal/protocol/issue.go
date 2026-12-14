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
