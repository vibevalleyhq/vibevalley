package core

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
)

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
	return protocol.UnmarshalWireEnum(data, "IssueScope", ParseIssueScope, s)
}

func (s IssueScope) Contains(status protocol.IssueStatus) bool {
	switch s {
	case IssueScopeAll:
		return true
	case IssueScopeActive:
		return !status.IsClosed()
	case IssueScopeBacklog:
		return status == protocol.IssueStatusBacklog
	case IssueScopeReview:
		return status == protocol.IssueStatusInReview
	case IssueScopeClosed:
		return status.IsClosed()
	default:
		return false
	}
}

func (s IssueScope) Statuses() []protocol.IssueStatus {
	out := make([]protocol.IssueStatus, 0, len(protocol.AllIssueStatuses))
	for _, st := range protocol.AllIssueStatuses {
		if s.Contains(st) {
			out = append(out, st)
		}
	}
	return out
}

type ActivityFoldEntry struct {
	Key            string                  `json:"key"`
	At             int64                   `json:"at"`
	DayKey         string                  `json:"dayKey"`
	IsMessage      bool                    `json:"isMessage"`
	MilestoneKind  *protocol.MilestoneKind `json:"milestoneKind,omitempty"`
	HasSaid        bool                    `json:"hasSaid"`
	AttachRunSteps bool                    `json:"attachRunSteps"`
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
		}{r.Kind, r.Key, protocol.NonNilSlice(r.Indices)})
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

// FeedFoldEntry is one message as the channel feed folder needs it.
type FeedFoldEntry struct {
	Sender       string `json:"sender"`
	At           int64  `json:"at"`
	DayKey       string `json:"dayKey"`
	IsReply      bool   `json:"isReply"`
	HasReactions bool   `json:"hasReactions"`
	StartsThread bool   `json:"startsThread"`
}

// FeedFoldRow describes how the feed draws one message.
type FeedFoldRow struct {
	Continues bool `json:"continues"`
	NewDay    bool `json:"newDay"`
}

// SwitchTargetKind identifies what a quick-switcher row leads to.
type SwitchTargetKind string

const (
	SwitchTargetKindChannel SwitchTargetKind = "channel"
	SwitchTargetKindDirect  SwitchTargetKind = "direct"
	SwitchTargetKindThread  SwitchTargetKind = "thread"
	SwitchTargetKindProfile SwitchTargetKind = "profile"
)

var AllSwitchTargetKinds = []SwitchTargetKind{
	SwitchTargetKindChannel,
	SwitchTargetKindDirect,
	SwitchTargetKindThread,
	SwitchTargetKindProfile,
}

func ParseSwitchTargetKind(s string) (SwitchTargetKind, bool) {
	switch SwitchTargetKind(s) {
	case SwitchTargetKindChannel, SwitchTargetKindDirect, SwitchTargetKindThread, SwitchTargetKindProfile:
		return SwitchTargetKind(s), true
	default:
		return "", false
	}
}

func (k *SwitchTargetKind) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "SwitchTargetKind", ParseSwitchTargetKind, k)
}

// SwitchTarget is one quick-switcher row.
type SwitchTarget struct {
	Kind   SwitchTargetKind `json:"kind"`
	Id     string           `json:"id"`
	Label  string           `json:"label"`
	Hint   string           `json:"hint"`
	Unread int64            `json:"unread"`
	At     int64            `json:"at"`
}

type CompareMarkdownSegmentKind string

const (
	CompareMarkdownSegmentKindMarkdown CompareMarkdownSegmentKind = "markdown"
	CompareMarkdownSegmentKindCompare  CompareMarkdownSegmentKind = "compare"
)

type CompareMarkdownSegment struct {
	Kind CompareMarkdownSegmentKind `json:"kind"`
	Text string                     `json:"text,omitempty"`
	Raw  string                     `json:"raw,omitempty"`
	Spec *protocol.CompareSpec      `json:"spec,omitempty"`
}

func (s CompareMarkdownSegment) MarshalJSON() ([]byte, error) {
	switch s.Kind {
	case CompareMarkdownSegmentKindMarkdown:
		return json.Marshal(struct {
			Kind CompareMarkdownSegmentKind `json:"kind"`
			Text string                     `json:"text"`
		}{Kind: s.Kind, Text: s.Text})
	case CompareMarkdownSegmentKindCompare:
		if s.Spec == nil {
			return nil, fmt.Errorf("CompareMarkdownSegment(compare): nil Spec")
		}
		return json.Marshal(struct {
			Kind CompareMarkdownSegmentKind `json:"kind"`
			Raw  string                     `json:"raw"`
			Spec protocol.CompareSpec       `json:"spec"`
		}{Kind: s.Kind, Raw: s.Raw, Spec: *s.Spec})
	default:
		return nil, fmt.Errorf("CompareMarkdownSegment: invalid kind %q", s.Kind)
	}
}

func (s *CompareMarkdownSegment) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind CompareMarkdownSegmentKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Kind {
	case CompareMarkdownSegmentKindMarkdown:
		var v struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*s = CompareMarkdownSegment{Kind: tag.Kind, Text: v.Text}
		return nil
	case CompareMarkdownSegmentKindCompare:
		var v struct {
			Raw  string               `json:"raw"`
			Spec protocol.CompareSpec `json:"spec"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*s = CompareMarkdownSegment{Kind: tag.Kind, Raw: v.Raw, Spec: &v.Spec}
		return nil
	default:
		return fmt.Errorf("CompareMarkdownSegment: invalid kind %q", tag.Kind)
	}
}

// Deep clone helpers so Core.Apply transitions and overlays never alias mutable slices/maps.

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func ptrEqual[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func cloneExecutionPolicy(p protocol.ExecutionPolicy) protocol.ExecutionPolicy {
	cp := p
	cp.Repo = clonePtr(p.Repo)
	return cp
}

func clonePhase(p protocol.Phase) protocol.Phase {
	cp := protocol.Phase{Tag: p.Tag}
	if p.Working != nil {
		w := *p.Working
		w.QuietSince = clonePtr(p.Working.QuietSince)
		if p.Working.Retry != nil {
			r := *p.Working.Retry
			w.Retry = &r
		}
		cp.Working = &w
	}
	if p.Done != nil {
		d := *p.Done
		cp.Done = &d
	}
	if p.Failed != nil {
		f := *p.Failed
		cp.Failed = &f
	}
	if p.Resting != nil {
		r := *p.Resting
		cp.Resting = &r
	}
	if p.Closed != nil {
		cl := *p.Closed
		cp.Closed = &cl
	}
	return cp
}

func cloneIssueAnswer(a protocol.IssueAnswer) protocol.IssueAnswer {
	cp := a
	if a.Evidence != nil {
		cp.Evidence = append([]string{}, a.Evidence...)
	}
	if a.Unsure != nil {
		cp.Unsure = append([]string{}, a.Unsure...)
	}
	if a.Next != nil {
		cp.Next = append([]string{}, a.Next...)
	}
	return cp
}

func cloneLastRun(lr protocol.LastRun) protocol.LastRun {
	cp := lr
	if lr.Spent != nil {
		s := *lr.Spent
		cp.Spent = &s
	}
	if lr.Answer != nil {
		a := cloneIssueAnswer(*lr.Answer)
		cp.Answer = &a
	}
	if lr.Fix != nil {
		f := *lr.Fix
		cp.Fix = &f
	}
	return cp
}

func cloneSessionSubagents(s *protocol.SessionSubagents) *protocol.SessionSubagents {
	if s == nil {
		return nil
	}
	cp := *s
	cp.DisconnectedAt = clonePtr(s.DisconnectedAt)
	if s.Threads != nil {
		cp.Threads = make([]protocol.SubagentThread, len(s.Threads))
		for i, th := range s.Threads {
			t := th
			if th.Steps != nil {
				st := append([]protocol.SubagentStep{}, *th.Steps...)
				t.Steps = &st
			}
			cp.Threads[i] = t
		}
	}
	if s.Waits != nil {
		cp.Waits = make([]protocol.SubagentWait, len(s.Waits))
		for i, w := range s.Waits {
			wc := w
			if w.Targets != nil {
				wc.Targets = append([]string{}, w.Targets...)
			}
			cp.Waits[i] = wc
		}
	}
	return &cp
}

func cloneSession(s protocol.Session) protocol.Session {
	cp := s
	cp.Role = clonePtr(s.Role)
	cp.Subject = clonePtr(s.Subject)
	cp.Mode = clonePtr(s.Mode)
	cp.Profile = clonePtr(s.Profile)
	cp.Cwd = clonePtr(s.Cwd)
	cp.Policy = cloneExecutionPolicy(s.Policy)
	if s.Bindings != nil {
		cp.Bindings = append([]protocol.ContextRef{}, s.Bindings...)
	}
	cp.Phase = clonePhase(s.Phase)
	if s.LastRun != nil {
		lr := cloneLastRun(*s.LastRun)
		cp.LastRun = &lr
	}
	if s.Spent != nil {
		sp := *s.Spent
		cp.Spent = &sp
	}
	cp.Subagents = cloneSessionSubagents(s.Subagents)
	if s.ToolConnections != nil {
		tc := append([]protocol.ToolConnection{}, *s.ToolConnections...)
		cp.ToolConnections = &tc
	}
	if s.Telemetry != nil {
		tel := *s.Telemetry
		cp.Telemetry = &tel
	}
	cp.Machine = clonePtr(s.Machine)
	return cp
}

func cloneIssue(iss protocol.Issue) protocol.Issue {
	cp := iss
	cp.Parent = clonePtr(iss.Parent)
	cp.Repo = clonePtr(iss.Repo)
	cp.MachineId = clonePtr(iss.MachineId)
	cp.AssignedAgent = clonePtr(iss.AssignedAgent)
	cp.Rank = clonePtr(iss.Rank)
	cp.QueuedAt = clonePtr(iss.QueuedAt)
	cp.ClosedAt = clonePtr(iss.ClosedAt)
	cp.Cron = clonePtr(iss.Cron)
	cp.ReviewedAt = clonePtr(iss.ReviewedAt)
	cp.AcceptanceNoteId = clonePtr(iss.AcceptanceNoteId)
	if iss.Sessions != nil {
		cp.Sessions = append([]protocol.SessionId{}, iss.Sessions...)
	}
	if iss.Assignments != nil {
		cp.Assignments = make([]protocol.Assignment, len(iss.Assignments))
		for i, a := range iss.Assignments {
			ac := a
			ac.EndedAt = clonePtr(a.EndedAt)
			if a.Executions != nil {
				ac.Executions = append([]protocol.Execution{}, a.Executions...)
			}
			cp.Assignments[i] = ac
		}
	}
	if iss.BlockedBy != nil {
		cp.BlockedBy = append([]protocol.IssueId{}, iss.BlockedBy...)
	}
	if iss.Tags != nil {
		cp.Tags = append([]string{}, iss.Tags...)
	}
	if iss.Moves != nil {
		cp.Moves = append([]protocol.IssueMoveOption{}, iss.Moves...)
	}
	if iss.Findings != nil {
		cp.Findings = append([]protocol.Finding{}, iss.Findings...)
	}
	if iss.Questions != nil {
		cp.Questions = make([]protocol.Question, len(iss.Questions))
		for i, q := range iss.Questions {
			qc := q
			if q.Options != nil {
				qc.Options = append([]string{}, q.Options...)
			}
			cp.Questions[i] = qc
		}
	}
	if iss.LastRun != nil {
		lr := *iss.LastRun
		cp.LastRun = &lr
	}
	if iss.Answer != nil {
		a := cloneIssueAnswer(*iss.Answer)
		cp.Answer = &a
	}
	if iss.Conflict != nil {
		c := *iss.Conflict
		c.Files = append([]string{}, iss.Conflict.Files...)
		cp.Conflict = &c
	}
	if iss.Stage.Acts != nil {
		cp.Stage.Acts = append([]protocol.IssueAction{}, iss.Stage.Acts...)
	}
	if iss.Attachments != nil {
		cp.Attachments = append([]protocol.Attachment{}, iss.Attachments...)
	}
	if iss.Relations != nil {
		cp.Relations = append([]protocol.IssueRelation{}, iss.Relations...)
	}
	if iss.Projects != nil {
		cp.Projects = append([]string{}, iss.Projects...)
	}
	if iss.Acceptance != nil {
		a := *iss.Acceptance
		cp.Acceptance = &a
	}
	return cp
}

func cloneCommitCount(c protocol.CommitCount) protocol.CommitCount {
	cp := c
	if c.Repos != nil {
		cp.Repos = append([]protocol.Repo{}, c.Repos...)
	}
	return cp
}

func cloneCronWhen(w protocol.CronWhen) protocol.CronWhen {
	cp := w
	if w.Weekly != nil {
		wk := *w.Weekly
		if w.Weekly.Days != nil {
			wk.Days = append([]int64{}, w.Weekly.Days...)
		}
		cp.Weekly = &wk
	}
	return cp
}

func cloneCron(c protocol.Cron) protocol.Cron {
	cp := c
	cp.Agent = clonePtr(c.Agent)
	cp.Repo = clonePtr(c.Repo)
	cp.LastRun = clonePtr(c.LastRun)
	cp.When = cloneCronWhen(c.When)
	return cp
}

func cloneMachine(m protocol.Machine) protocol.Machine {
	cp := m
	if m.Runtimes != nil {
		cp.Runtimes = append([]string{}, m.Runtimes...)
	}
	return cp
}

func cloneChat(c protocol.Chat) protocol.Chat {
	cp := protocol.Chat{
		Channels:     make([]protocol.Channel, len(c.Channels)),
		UserMentions: make([]protocol.UserMention, len(c.UserMentions)),
	}
	copy(cp.Channels, c.Channels)
	copy(cp.UserMentions, c.UserMentions)
	return cp
}

func cloneSpaceState(s *protocol.SpaceState) protocol.SpaceState {
	cp := protocol.SpaceState{
		Call:       s.Call,
		CallReason: s.CallReason,
	}
	if s.Media != nil {
		m := make([]protocol.MediaJob, len(*s.Media))
		copy(m, *s.Media)
		cp.Media = &m
	}
	if s.Chat != nil {
		ch := cloneChat(*s.Chat)
		cp.Chat = &ch
	}
	if s.Commits != nil {
		cm := cloneCommitCount(*s.Commits)
		cp.Commits = &cm
	}
	if s.Progress != nil {
		pr := CloneProgress(*s.Progress)
		cp.Progress = &pr
	}
	cp.Issues = make([]protocol.Issue, len(s.Issues))
	for i := range s.Issues {
		cp.Issues[i] = cloneIssue(s.Issues[i])
	}
	cp.Connectors = make([]protocol.ConnectorStatus, len(s.Connectors))
	copy(cp.Connectors, s.Connectors)
	cp.Machines = make([]protocol.Machine, len(s.Machines))
	for i := range s.Machines {
		cp.Machines[i] = cloneMachine(s.Machines[i])
	}
	cp.Sessions = make([]protocol.Session, len(s.Sessions))
	for i := range s.Sessions {
		cp.Sessions[i] = cloneSession(s.Sessions[i])
	}
	cp.Crons = make([]protocol.Cron, len(s.Crons))
	for i := range s.Crons {
		cp.Crons[i] = cloneCron(s.Crons[i])
	}
	if s.Plays != nil {
		m := make(map[string]protocol.SessionPlay, len(*s.Plays))
		for k, v := range *s.Plays {
			m[k] = CloneSessionPlay(v)
		}
		cp.Plays = &m
	}
	cp.RuntimeInboxItems = make([]protocol.InboxItem, len(s.RuntimeInboxItems))
	copy(cp.RuntimeInboxItems, s.RuntimeInboxItems)
	return cp
}

// CloneSpaceState deep-copies a protocol.SpaceState snapshot.
func CloneSpaceState(s *protocol.SpaceState) protocol.SpaceState {
	return cloneSpaceState(s)
}

// CloneProgress deep-copies a protocol.Progress snapshot.
func CloneProgress(p protocol.Progress) protocol.Progress {
	cp := p
	cp.Counts = make(map[string]int64, len(p.Counts))
	maps.Copy(cp.Counts, p.Counts)
	cp.Unlocked = append([]protocol.Unlock{}, p.Unlocked...)
	cp.Agents = make(map[string]protocol.AgentTally, len(p.Agents))
	maps.Copy(cp.Agents, p.Agents)
	cp.Purchased = append([]string{}, p.Purchased...)
	return cp
}

// CloneSessionPlay deep-copies a protocol.SessionPlay snapshot.
func CloneSessionPlay(p protocol.SessionPlay) protocol.SessionPlay {
	cp := p
	cp.Counts = make(map[string]int64, len(p.Counts))
	maps.Copy(cp.Counts, p.Counts)
	cp.Files = append([]string{}, p.Files...)
	cp.Commands = append([]string{}, p.Commands...)
	cp.History = append([]protocol.PlayAction{}, p.History...)
	return cp
}

// CopyStringMap clones a string-to-T map without aliasing.
func copyStringMap[V any](m map[string]V) map[string]V {
	if m == nil {
		return nil
	}
	out := make(map[string]V, len(m))
	maps.Copy(out, m)
	return out
}

func compareTextCaseFold(a, b string) int {
	if c := strings.Compare(strings.ToLower(a), strings.ToLower(b)); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

// IssueRowSortKey is one lightweight issue-card grouping/sorting key passed from the board view.
type IssueRowSortKey struct {
	Priority  *protocol.Priority
	CreatedAt int64
	UpdatedAt int64
	Repo      *string
	Owner     *string
	Agent     *string
	Parent    *string
}

// IssueGroupBucket is one grouped bucket of indices into the caller's card slice.
type IssueGroupBucket struct {
	Key     string
	Indices []uint32
}

// TimelineTickData is one tick along the timeline horizontal axis.
type TimelineTickData struct {
	DayMs          int64
	DateKey        string
	DayOfMonth     uint32
	WeekdayIndex   uint32
	IsMonday       bool
	IsWeekend      bool
	IsToday        bool
	IsFirstOfMonth bool
}

// TimelineMonthBandData is one month header band spanning consecutive timeline ticks.
type TimelineMonthBandData struct {
	Key        string
	Year       int32
	Month      uint32
	StartIndex uint32
	SpanDays   uint32
}

// TimelineAxisData holds the computed timeline axis range, daily ticks, and month bands.
type TimelineAxisData struct {
	RangeStartMs int64
	RangeEndMs   int64
	TotalDays    uint32
	Ticks        []TimelineTickData
	Months       []TimelineMonthBandData
}

// MonthCellData is one calendar cell inside a Mon–Sun month grid.
type MonthCellData struct {
	DayMs        int64
	DateKey      string
	Year         int32
	Month        uint32
	Day          uint32
	WeekdayIndex uint32
	InMonth      bool
	IsToday      bool
	IsWeekend    bool
}

// MonthGridData is a complete Mon–Sun calendar month grid (len(Cells) is always a multiple of 7).
type MonthGridData struct {
	Year       int32
	Month      uint32
	StartMs    int64
	EndMs      int64
	TodayDayMs int64
	Cells      []MonthCellData
}

// TimelineDragOutcome is the result of dragging or resizing a timeline bar by deltaDays.
type TimelineDragOutcome struct {
	StartMs      int64
	EndMs        int64
	DurationDays int64
	StartAt      *int64
	DueAt        *int64
	Span         protocol.IssueScheduleSpan
}

func issuePriorityRank(p *protocol.Priority) uint8 {
	if p == nil {
		return 4
	}
	switch *p {
	case protocol.PriorityUrgent:
		return 0
	case protocol.PriorityHigh:
		return 1
	case protocol.PriorityMedium:
		return 2
	case protocol.PriorityLow:
		return 3
	default:
		return 4
	}
}

func parsePriorityKey(k string) *protocol.Priority {
	p, ok := protocol.ParsePriority(k)
	if !ok {
		return nil
	}
	return &p
}

func ownerGroupRank(key string) uint8 {
	switch {
	case key == "":
		return 3
	case key == protocol.LocalUserParticipant:
		return 0
	case strings.HasPrefix(key, "user:"):
		return 1
	default:
		return 2
	}
}

// EligibleParentIDs returns eligible parent issue IDs for issueID: excludes self and all
// transitive descendants, sorted by number ascending.
func EligibleParentIDs(issueID string, allIssues []protocol.Issue) []string {
	byParent := make(map[string][]string)
	for i := range allIssues {
		if allIssues[i].Parent != nil {
			byParent[*allIssues[i].Parent] = append(byParent[*allIssues[i].Parent], allIssues[i].Id)
		}
	}
	excluded := map[string]struct{}{issueID: {}}
	stack := []string{issueID}
	for len(stack) > 0 {
		curr := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, child := range byParent[curr] {
			if _, seen := excluded[child]; !seen {
				excluded[child] = struct{}{}
				stack = append(stack, child)
			}
		}
	}
	kept := make([]*protocol.Issue, 0, len(allIssues))
	for i := range allIssues {
		if _, skip := excluded[allIssues[i].Id]; !skip {
			kept = append(kept, &allIssues[i])
		}
	}
	slices.SortStableFunc(kept, func(a, b *protocol.Issue) int {
		return cmp.Compare(a.Number, b.Number)
	})
	out := make([]string, len(kept))
	for i, iss := range kept {
		out[i] = iss.Id
	}
	return out
}

// EligibleBlockerIDs returns eligible blocker issue IDs for issueID: excludes self and any
// issue that would form a dependency cycle.
func EligibleBlockerIDs(issueID string, allIssues []protocol.Issue) []string {
	edges := make(map[string][]string)
	for i := range allIssues {
		item := &allIssues[i]
		for _, blocker := range item.BlockedBy {
			edges[item.Id] = append(edges[item.Id], blocker)
		}
		if item.Parent != nil {
			edges[*item.Parent] = append(edges[*item.Parent], item.Id)
		}
	}
	reaches := func(start string) bool {
		if issueID == "" {
			return false
		}
		visited := map[string]struct{}{start: {}}
		stack := []string{start}
		for len(stack) > 0 {
			curr := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if curr == issueID {
				return true
			}
			for _, next := range edges[curr] {
				if _, seen := visited[next]; !seen {
					visited[next] = struct{}{}
					stack = append(stack, next)
				}
			}
		}
		return false
	}
	kept := make([]*protocol.Issue, 0, len(allIssues))
	for i := range allIssues {
		if allIssues[i].Id != issueID && !reaches(allIssues[i].Id) {
			kept = append(kept, &allIssues[i])
		}
	}
	slices.SortStableFunc(kept, func(a, b *protocol.Issue) int {
		return cmp.Compare(a.Number, b.Number)
	})
	out := make([]string, len(kept))
	for i, iss := range kept {
		out[i] = iss.Id
	}
	return out
}

// EligibleRelationIDs returns eligible non-blocking relation issue IDs for issueID:
// excludes self, sorted by number ascending.
func EligibleRelationIDs(issueID string, allIssues []protocol.Issue) []string {
	kept := make([]*protocol.Issue, 0, len(allIssues))
	for i := range allIssues {
		if allIssues[i].Id != issueID {
			kept = append(kept, &allIssues[i])
		}
	}
	slices.SortStableFunc(kept, func(a, b *protocol.Issue) int {
		return cmp.Compare(a.Number, b.Number)
	})
	out := make([]string, len(kept))
	for i, iss := range kept {
		out[i] = iss.Id
	}
	return out
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// GroupCardIndices groups card indices by groupBy (`none`, `repo`, `owner`, `agent`,
// `priority`, `parent`) in canonical display order.
func GroupCardIndices(entries []IssueRowSortKey, groupBy string, parentNumbers map[string]int64) []IssueGroupBucket {
	if groupBy == "none" {
		indices := make([]uint32, len(entries))
		for i := range entries {
			indices[i] = uint32(i)
		}
		return []IssueGroupBucket{{Key: "", Indices: indices}}
	}
	byKey := make(map[string][]uint32)
	for idx, row := range entries {
		key := ""
		switch groupBy {
		case "repo":
			key = derefStr(row.Repo)
		case "owner":
			key = derefStr(row.Owner)
		case "agent":
			key = derefStr(row.Agent)
		case "priority":
			if row.Priority != nil {
				key = string(*row.Priority)
			}
		case "parent":
			key = derefStr(row.Parent)
		}
		byKey[key] = append(byKey[key], uint32(idx))
	}
	buckets := make([]IssueGroupBucket, 0, len(byKey))
	for k, indices := range byKey {
		buckets = append(buckets, IssueGroupBucket{Key: k, Indices: indices})
	}
	slices.SortFunc(buckets, func(a, b IssueGroupBucket) int {
		switch groupBy {
		case "priority":
			return cmp.Compare(issuePriorityRank(parsePriorityKey(a.Key)), issuePriorityRank(parsePriorityKey(b.Key)))
		case "owner":
			if c := cmp.Compare(ownerGroupRank(a.Key), ownerGroupRank(b.Key)); c != 0 {
				return c
			}
			return compareTextCaseFold(a.Key, b.Key)
		case "parent":
			aEmpty := a.Key == ""
			bEmpty := b.Key == ""
			if aEmpty != bEmpty {
				if !aEmpty {
					return -1
				}
				return 1
			}
			na, okA := parentNumbers[a.Key]
			nb, okB := parentNumbers[b.Key]
			if okA && okB {
				return cmp.Compare(na, nb)
			}
			return compareTextCaseFold(a.Key, b.Key)
		default:
			aEmpty := a.Key == ""
			bEmpty := b.Key == ""
			if aEmpty != bEmpty {
				if !aEmpty {
					return -1
				}
				return 1
			}
			return compareTextCaseFold(a.Key, b.Key)
		}
	})
	return buckets
}

// OrderRowIndices returns a stable ordering of row indices by ordering (`manual`, `priority`, `updated`, `created`).
func OrderRowIndices(entries []IssueRowSortKey, ordering string) []uint32 {
	indices := make([]uint32, len(entries))
	for i := range entries {
		indices[i] = uint32(i)
	}
	if ordering == "manual" {
		return indices
	}
	slices.SortFunc(indices, func(ai, bi uint32) int {
		a := entries[ai]
		b := entries[bi]
		ord := 0
		switch ordering {
		case "priority":
			ord = cmp.Compare(issuePriorityRank(a.Priority), issuePriorityRank(b.Priority))
		case "updated":
			ord = cmp.Compare(b.UpdatedAt, a.UpdatedAt)
		case "created":
			ord = cmp.Compare(b.CreatedAt, a.CreatedAt)
		}
		if ord != 0 {
			return ord
		}
		return cmp.Compare(ai, bi)
	})
	return indices
}

func formatUTCDate(t time.Time) string {
	return fmt.Sprintf("%04d-%02d-%02d", t.Year(), int(t.Month()), t.Day())
}

// FormatISODate formats UTC milliseconds as `YYYY-MM-DD`, or `""` when ms <= 0.
func FormatISODate(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return formatUTCDate(time.UnixMilli(ms).UTC())
}

func monSunIndex(t time.Time) uint32 {
	return uint32((int(t.Weekday()) + 6) % 7)
}

// BuildTimelineAxis builds the timeline horizontal axis (range bounds, daily ticks, and month bands)
// for scale (`week`, `month`, `quarter`).
func BuildTimelineAxis(scale string, minDayMs, maxDayMs, todayDayMs int64) TimelineAxisData {
	const dayMs = int64(protocol.DayMs)
	var minDays, padBefore, padAfter int64
	switch scale {
	case "week":
		minDays, padBefore, padAfter = 28, 7, 21
	case "quarter":
		minDays, padBefore, padAfter = 98, 14, 60
	default:
		minDays, padBefore, padAfter = 45, 10, 30
	}
	rangeStartMs := minDayMs - padBefore*dayMs
	if scale != "week" {
		d := time.UnixMilli(rangeStartMs).UTC()
		rangeStartMs -= int64(monSunIndex(d)) * dayMs
	}
	rangeEndMs := max(maxDayMs+padAfter*dayMs, rangeStartMs+(minDays-1)*dayMs)
	totalDaysSigned := max(((rangeEndMs-rangeStartMs)/dayMs)+1, 0)
	totalDays := uint32(totalDaysSigned)

	ticks := make([]TimelineTickData, 0, totalDays)
	var months []TimelineMonthBandData
	for i := range totalDays {
		dMs := rangeStartMs + int64(i)*dayMs
		date := time.UnixMilli(dMs).UTC()
		year := int32(date.Year())
		month := uint32(date.Month())
		dayOfMonth := uint32(date.Day())
		weekdayIdx := monSunIndex(date)
		ticks = append(ticks, TimelineTickData{
			DayMs:          dMs,
			DateKey:        formatUTCDate(date),
			DayOfMonth:     dayOfMonth,
			WeekdayIndex:   weekdayIdx,
			IsMonday:       weekdayIdx == 0,
			IsWeekend:      weekdayIdx >= 5,
			IsToday:        dMs == todayDayMs,
			IsFirstOfMonth: dayOfMonth == 1,
		})
		if n := len(months); n > 0 && months[n-1].Year == year && months[n-1].Month == month {
			months[n-1].SpanDays++
		} else {
			months = append(months, TimelineMonthBandData{
				Key:        fmt.Sprintf("%d-%d", year, month),
				Year:       year,
				Month:      month,
				StartIndex: i,
				SpanDays:   1,
			})
		}
	}
	if months == nil {
		months = []TimelineMonthBandData{}
	}
	return TimelineAxisData{
		RangeStartMs: rangeStartMs,
		RangeEndMs:   rangeEndMs,
		TotalDays:    totalDays,
		Ticks:        ticks,
		Months:       months,
	}
}

// BuildMonthGrid builds a Mon–Sun UTC calendar grid for (year, month) (1-based month,
// normalized across year overflow/underflow).
func BuildMonthGrid(year, month int32, todayDayMs int64) MonthGridData {
	const dayMs = int64(protocol.DayMs)
	totalMonths := int(year)*12 + (int(month) - 1)
	rem := totalMonths % 12
	if rem < 0 {
		rem += 12
	}
	targetYear := (totalMonths - rem) / 12
	targetMonth := rem + 1

	firstDate := time.Date(targetYear, time.Month(targetMonth), 1, 0, 0, 0, 0, time.UTC)
	daysInMonth := time.Date(targetYear, time.Month(targetMonth+1), 0, 0, 0, 0, 0, time.UTC).Day()
	firstDayMs := firstDate.UnixMilli()
	leading := int(monSunIndex(firstDate))
	totalCells := ((leading + daysInMonth + 6) / 7) * 7
	gridStartMs := firstDayMs - int64(leading)*dayMs
	gridEndMs := gridStartMs + int64(totalCells-1)*dayMs

	cells := make([]MonthCellData, 0, totalCells)
	for i := range totalCells {
		dMs := gridStartMs + int64(i)*dayMs
		date := time.UnixMilli(dMs).UTC()
		cellYear := int32(date.Year())
		cellMonth := uint32(date.Month())
		cellDay := uint32(date.Day())
		weekdayIdx := monSunIndex(date)
		cells = append(cells, MonthCellData{
			DayMs:        dMs,
			DateKey:      formatUTCDate(date),
			Year:         cellYear,
			Month:        cellMonth,
			Day:          cellDay,
			WeekdayIndex: weekdayIdx,
			InMonth:      cellYear == int32(targetYear) && cellMonth == uint32(targetMonth),
			IsToday:      dMs == todayDayMs,
			IsWeekend:    weekdayIdx >= 5,
		})
	}
	return MonthGridData{
		Year:       int32(targetYear),
		Month:      uint32(targetMonth),
		StartMs:    gridStartMs,
		EndMs:      gridEndMs,
		TodayDayMs: todayDayMs,
		Cells:      cells,
	}
}

// ComputeTimelineDrag computes snapped [StartMs, EndMs] and API date patch for timeline bar
// drag/resize (`move`, `resize-start`, `resize-end`).
func ComputeTimelineDrag(span protocol.IssueScheduleSpan, mode string, deltaDays int64) TimelineDragOutcome {
	const dayMs = int64(protocol.DayMs)
	shift := deltaDays * dayMs
	build := func(startMs, endMs int64, startAt, dueAt *int64) TimelineDragOutcome {
		durationDays := max(((endMs-startMs)/dayMs)+1, 1)
		hasExplicitStart := span.HasExplicitStart || startAt != nil
		hasExplicitDue := span.HasExplicitDue || dueAt != nil
		nextSpan := protocol.IssueScheduleSpan{
			StartMs:          startMs,
			EndMs:            endMs,
			DurationDays:     durationDays,
			HasExplicitStart: hasExplicitStart,
			HasExplicitDue:   hasExplicitDue,
			RolledUp:         span.RolledUp && !hasExplicitStart && !hasExplicitDue,
			Overdue:          span.Overdue,
		}
		return TimelineDragOutcome{
			StartMs:      startMs,
			EndMs:        endMs,
			DurationDays: durationDays,
			StartAt:      startAt,
			DueAt:        dueAt,
			Span:         nextSpan,
		}
	}
	switch mode {
	case "resize-start":
		startMs := min(span.EndMs, span.StartMs+shift)
		keepsDue := span.HasExplicitDue || span.EndMs != startMs
		sVal := startMs
		var dPtr *int64
		if keepsDue {
			dVal := span.EndMs
			dPtr = &dVal
		}
		return build(startMs, span.EndMs, &sVal, dPtr)
	case "resize-end":
		endMs := max(span.StartMs, span.EndMs+shift)
		keepsStart := span.HasExplicitStart || endMs != span.StartMs
		var sPtr *int64
		if keepsStart {
			sVal := span.StartMs
			sPtr = &sVal
		}
		eVal := endMs
		return build(span.StartMs, endMs, sPtr, &eVal)
	default:
		both := !span.HasExplicitStart && !span.HasExplicitDue
		startMs := span.StartMs + shift
		endMs := span.EndMs + shift
		var sPtr, ePtr *int64
		if both || span.HasExplicitStart {
			v := startMs
			sPtr = &v
		}
		if both || span.HasExplicitDue {
			v := endMs
			ePtr = &v
		}
		return build(startMs, endMs, sPtr, ePtr)
	}
}

func RankedTags(issues []protocol.Issue) []string {
	type stat struct {
		count  int
		latest int64
	}
	seen := make(map[string]stat)
	for _, issue := range issues {
		for _, raw := range issue.Tags {
			tag := strings.TrimSpace(raw)
			if tag == "" {
				continue
			}
			st, ok := seen[tag]
			if !ok {
				st = stat{count: 0, latest: issue.CreatedAt}
			}
			st.count++
			if issue.CreatedAt > st.latest {
				st.latest = issue.CreatedAt
			}
			seen[tag] = st
		}
	}
	type entry struct {
		tag string
		st  stat
	}
	ranked := make([]entry, 0, len(seen))
	for k, v := range seen {
		ranked = append(ranked, entry{tag: k, st: v})
	}
	slices.SortFunc(ranked, func(a, b entry) int {
		if c := cmp.Compare(b.st.count, a.st.count); c != 0 {
			return c
		}
		if c := cmp.Compare(b.st.latest, a.st.latest); c != 0 {
			return c
		}
		return strings.Compare(a.tag, b.tag)
	})
	out := make([]string, len(ranked))
	for i, e := range ranked {
		out[i] = e.tag
	}
	return out
}

type Move = protocol.IssueMove

type MoveRefusalKind string

const (
	MoveRefusalSame     MoveRefusalKind = "same"
	MoveRefusalDrafting MoveRefusalKind = "drafting"
)

type MoveRefusal struct {
	Why  MoveRefusalKind `json:"why"`
	Name string          `json:"name,omitempty"`
}

func (r MoveRefusal) Text() string {
	switch r.Why {
	case MoveRefusalSame:
		return coreMsgs().ServerIssueMoveSame()
	case MoveRefusalDrafting:
		return coreMsgs().ServerIssueMoveDrafting(r.Name)
	default:
		return string(r.Why)
	}
}

func (r MoveRefusal) Error() string { return r.Text() }

func StatusMove(issue *protocol.Issue, to protocol.IssueStatus) (Move, *MoveRefusal) {
	from := issue.Status
	if from == to {
		return "", &MoveRefusal{Why: MoveRefusalSame}
	}
	sent := issue.WasSent()
	if !sent {
		switch {
		case from == protocol.IssueStatusBacklog && to == protocol.IssueStatusTodo:
			if issue.Refining != nil {
				return "", &MoveRefusal{Why: MoveRefusalDrafting, Name: issue.Refining.Name}
			}
			return protocol.IssueMoveTrack, nil
		case from == protocol.IssueStatusTodo && to == protocol.IssueStatusBacklog:
			return protocol.IssueMoveUnqueue, nil
		case to == protocol.IssueStatusDone:
			return protocol.IssueMoveComplete, nil
		case to == protocol.IssueStatusCanceled:
			return protocol.IssueMoveDrop, nil
		case (from == protocol.IssueStatusDone || from == protocol.IssueStatusCanceled) && to == protocol.IssueStatusBacklog:
			return protocol.IssueMoveRevive, nil
		default:
			return protocol.IssueMoveTrack, nil
		}
	}
	switch {
	case from == protocol.IssueStatusBacklog && to == protocol.IssueStatusTodo:
		if issue.Refining != nil {
			return "", &MoveRefusal{Why: MoveRefusalDrafting, Name: issue.Refining.Name}
		}
		return protocol.IssueMoveTrack, nil
	case from == protocol.IssueStatusTodo && to == protocol.IssueStatusBacklog:
		return protocol.IssueMoveUnqueue, nil
	case (from == protocol.IssueStatusInProgress || from == protocol.IssueStatusInReview) && to == protocol.IssueStatusTodo:
		return protocol.IssueMoveRound, nil
	case (from == protocol.IssueStatusDone || from == protocol.IssueStatusCanceled) && to == protocol.IssueStatusTodo:
		return protocol.IssueMoveReopen, nil
	case to == protocol.IssueStatusDone:
		return protocol.IssueMoveComplete, nil
	case to == protocol.IssueStatusCanceled:
		return protocol.IssueMoveCancel, nil
	default:
		return protocol.IssueMoveTrack, nil
	}
}

func StatusMoves(issue *protocol.Issue) []protocol.IssueMoveOption {
	out := make([]protocol.IssueMoveOption, 0, len(protocol.AllIssueStatuses))
	for _, to := range protocol.AllIssueStatuses {
		if does, refusal := StatusMove(issue, to); refusal == nil {
			out = append(out, protocol.IssueMoveOption{To: to, Does: does})
		}
	}
	return out
}
