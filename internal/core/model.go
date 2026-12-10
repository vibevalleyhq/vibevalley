package core

import (
	"encoding/json"
	"fmt"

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
