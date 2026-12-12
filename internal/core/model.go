package core

import (
	"encoding/json"
	"fmt"
	"maps"

	"vibevalley.dev/vibevalley/internal/game"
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

func cloneStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneInt64Ptr(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneAgentRolePtr(p *protocol.AgentRole) *protocol.AgentRole {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneSessionModePtr(p *protocol.SessionMode) *protocol.SessionMode {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneSessionSubject(s *protocol.SessionSubject) *protocol.SessionSubject {
	if s == nil {
		return nil
	}
	cp := *s
	return &cp
}

func cloneExecutionPolicy(p protocol.ExecutionPolicy) protocol.ExecutionPolicy {
	cp := p
	cp.Repo = cloneStringPtr(p.Repo)
	return cp
}

func clonePhase(p protocol.Phase) protocol.Phase {
	cp := protocol.Phase{Tag: p.Tag}
	if p.Working != nil {
		w := *p.Working
		w.QuietSince = cloneInt64Ptr(p.Working.QuietSince)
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
	cp.DisconnectedAt = cloneInt64Ptr(s.DisconnectedAt)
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
	cp.Role = cloneAgentRolePtr(s.Role)
	cp.Subject = cloneSessionSubject(s.Subject)
	cp.Mode = cloneSessionModePtr(s.Mode)
	cp.Profile = cloneStringPtr(s.Profile)
	cp.Cwd = cloneStringPtr(s.Cwd)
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
	cp.Machine = cloneStringPtr(s.Machine)
	return cp
}

func cloneIssue(iss protocol.Issue) protocol.Issue {
	cp := iss
	cp.Parent = cloneStringPtr(iss.Parent)
	cp.Repo = cloneStringPtr(iss.Repo)
	cp.MachineId = cloneStringPtr(iss.MachineId)
	cp.AssignedAgent = cloneStringPtr(iss.AssignedAgent)
	cp.Rank = cloneInt64Ptr(iss.Rank)
	cp.QueuedAt = cloneInt64Ptr(iss.QueuedAt)
	cp.ClosedAt = cloneInt64Ptr(iss.ClosedAt)
	cp.Cron = cloneStringPtr(iss.Cron)
	cp.ReviewedAt = cloneInt64Ptr(iss.ReviewedAt)
	cp.AcceptanceNoteId = cloneStringPtr(iss.AcceptanceNoteId)
	if iss.Sessions != nil {
		cp.Sessions = append([]protocol.SessionId{}, iss.Sessions...)
	}
	if iss.Assignments != nil {
		cp.Assignments = make([]protocol.Assignment, len(iss.Assignments))
		for i, a := range iss.Assignments {
			ac := a
			ac.EndedAt = cloneInt64Ptr(a.EndedAt)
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
	cp.Agent = cloneStringPtr(c.Agent)
	cp.Repo = cloneStringPtr(c.Repo)
	cp.LastRun = cloneInt64Ptr(c.LastRun)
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
		pr := game.CloneProgress(*s.Progress)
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
			m[k] = game.CloneSessionPlay(v)
		}
		cp.Plays = &m
	}
	cp.RuntimeInboxItems = make([]protocol.InboxItem, len(s.RuntimeInboxItems))
	copy(cp.RuntimeInboxItems, s.RuntimeInboxItems)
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
