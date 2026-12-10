package protocol

import (
	"encoding/json"
	"fmt"
)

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
