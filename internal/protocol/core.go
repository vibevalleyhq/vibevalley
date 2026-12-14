package protocol

import (
	"encoding/json"
	"fmt"
)

type SliceKind string

const (
	SliceKindBoard    SliceKind = "board"
	SliceKindSessions SliceKind = "sessions"
	SliceKindCollab   SliceKind = "collab"
	SliceKindInbox    SliceKind = "inbox"
	SliceKindOps      SliceKind = "ops"
	SliceKindFarm     SliceKind = "farm"
)

var AllSliceKinds = []SliceKind{
	SliceKindBoard,
	SliceKindSessions,
	SliceKindCollab,
	SliceKindInbox,
	SliceKindOps,
	SliceKindFarm,
}

func ParseSliceKind(s string) (SliceKind, bool) {
	return ParseWireEnum(s, AllSliceKinds)
}

func (k *SliceKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "SliceKind", ParseSliceKind, k)
}

// SliceMask is a bitmask of dirty slices (matching crates/core SliceMask).
type SliceMask uint8

const (
	SliceMaskEmpty    SliceMask = 0
	SliceMaskBoard    SliceMask = 1 << 0
	SliceMaskSessions SliceMask = 1 << 1
	SliceMaskCollab   SliceMask = 1 << 2
	SliceMaskInbox    SliceMask = 1 << 3
	SliceMaskOps      SliceMask = 1 << 4
	SliceMaskFarm     SliceMask = 1 << 5
	SliceMaskAll      SliceMask = SliceMaskBoard | SliceMaskSessions | SliceMaskCollab | SliceMaskInbox | SliceMaskOps | SliceMaskFarm
)

func SliceMaskFor(kind SliceKind) SliceMask {
	switch kind {
	case SliceKindBoard:
		return SliceMaskBoard
	case SliceKindSessions:
		return SliceMaskSessions
	case SliceKindCollab:
		return SliceMaskCollab
	case SliceKindInbox:
		return SliceMaskInbox
	case SliceKindOps:
		return SliceMaskOps
	case SliceKindFarm:
		return SliceMaskFarm
	default:
		return SliceMaskEmpty
	}
}

func (m SliceMask) IsEmpty() bool               { return m == 0 }
func (m SliceMask) Union(o SliceMask) SliceMask { return m | o }
func (m SliceMask) Contains(kind SliceKind) bool {
	bit := SliceMaskFor(kind)
	return bit != 0 && (m&bit) == bit
}

type NoticeLevel string

const (
	NoticeLevelInfo  NoticeLevel = "info"
	NoticeLevelWarn  NoticeLevel = "warn"
	NoticeLevelError NoticeLevel = "error"
)

var AllNoticeLevels = []NoticeLevel{NoticeLevelInfo, NoticeLevelWarn, NoticeLevelError}

func ParseNoticeLevel(s string) (NoticeLevel, bool) {
	return ParseWireEnum(s, AllNoticeLevels)
}

func (l *NoticeLevel) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "NoticeLevel", ParseNoticeLevel, l)
}

type SpaceState struct {
	Call              CallState               `json:"call"`
	CallReason        string                  `json:"callReason"`
	Media             *[]MediaJob             `json:"media,omitempty"`
	Chat              *Chat                   `json:"chat,omitempty"`
	Commits           *CommitCount            `json:"commits,omitempty"`
	Progress          *Progress               `json:"progress,omitempty"`
	Issues            []Issue                 `json:"issues"`
	Connectors        []ConnectorStatus       `json:"connectors"`
	Machines          []Machine               `json:"machines"`
	Sessions          []Session               `json:"sessions"`
	Crons             []Cron                  `json:"crons"`
	Plays             *map[string]SessionPlay `json:"plays,omitempty"`
	RuntimeInboxItems []InboxItem             `json:"runtimeInboxItems,omitempty"`
}

func (s SpaceState) MarshalJSON() ([]byte, error) {
	type alias SpaceState
	cp := alias(s)
	cp.Issues = NonNilSlice(cp.Issues)
	cp.Connectors = NonNilSlice(cp.Connectors)
	cp.Machines = NonNilSlice(cp.Machines)
	cp.Sessions = NonNilSlice(cp.Sessions)
	cp.Crons = NonNilSlice(cp.Crons)
	if cp.Plays != nil && *cp.Plays == nil {
		empty := map[string]SessionPlay{}
		cp.Plays = &empty
	}
	return json.Marshal(cp)
}

type BoardSlice struct {
	Seq           int64                 `json:"seq"`
	Issues        []Issue               `json:"issues"`
	BoardSummary  BoardSummary          `json:"boardSummary"`
	TotalIssues   int64                 `json:"totalIssues,omitempty"`
	TotalByStatus map[IssueStatus]int64 `json:"totalByStatus,omitempty"`
	Commits       *CommitCount          `json:"commits,omitempty"`
	RepoHealth    []RepoHealth          `json:"repoHealth,omitempty"`
}

func (s BoardSlice) MarshalJSON() ([]byte, error) {
	type alias BoardSlice
	s.Issues = NonNilSlice(s.Issues)
	return json.Marshal(alias(s))
}

type SessionsSlice struct {
	Seq      int64         `json:"seq"`
	Sessions []SessionView `json:"sessions"`
	Machines []Machine     `json:"machines"`
	Projects []Project     `json:"projects,omitempty"`
}

func (s SessionsSlice) MarshalJSON() ([]byte, error) {
	type alias SessionsSlice
	s.Sessions = NonNilSlice(s.Sessions)
	s.Machines = NonNilSlice(s.Machines)
	return json.Marshal(alias(s))
}

type CollabSlice struct {
	Seq            int64             `json:"seq"`
	Chat           *Chat             `json:"chat,omitempty"`
	ChannelSummary ChannelSummary    `json:"channelSummary"`
	Connectors     []ConnectorStatus `json:"connectors"`
	Users          []UserSummary     `json:"users,omitempty"`
}

func (s CollabSlice) MarshalJSON() ([]byte, error) {
	type alias CollabSlice
	s.Connectors = NonNilSlice(s.Connectors)
	return json.Marshal(alias(s))
}

// ComputerTakeoverStatus projects active desktop Computer Use takeover or KillSwitch state
// onto InboxSlice so the Dynamic Island and desktop UI render real-time stop/resume controls.
type ComputerTakeoverStatus struct {
	Active    bool   `json:"active"`
	Summary   string `json:"summary,omitempty"`
	Tripped   bool   `json:"tripped"`
	Reason    string `json:"reason,omitempty"`
	UpdatedAt int64  `json:"updatedAt"`
}

// ComputerKillSwitchInput controls the human-only `computer.killSwitch` RPC (`action`: "trip" or "reset").
type ComputerKillSwitchInput struct {
	Action string `json:"action"`
	Reason string `json:"reason,omitempty"`
}

type InboxSlice struct {
	Seq              int64                   `json:"seq"`
	Items            []InboxItem             `json:"items"`
	Call             CallState               `json:"call"`
	CallReason       string                  `json:"callReason"`
	VoiceCall        *VoiceCallStatus        `json:"voiceCall,omitempty"`
	ComputerTakeover *ComputerTakeoverStatus `json:"computerTakeover,omitempty"`
}

func (s InboxSlice) MarshalJSON() ([]byte, error) {
	type alias InboxSlice
	s.Items = NonNilSlice(s.Items)
	return json.Marshal(alias(s))
}

type OpsSlice struct {
	Seq          int64        `json:"seq"`
	Crons        []CronView   `json:"crons"`
	Media        *[]MediaJob  `json:"media,omitempty"`
	MediaSummary MediaSummary `json:"mediaSummary"`
}

func (s OpsSlice) MarshalJSON() ([]byte, error) {
	type alias OpsSlice
	s.Crons = NonNilSlice(s.Crons)
	return json.Marshal(alias(s))
}

// FarmSlice is an alias for FarmFrame (the 6th slice in StateFeed).
type FarmSlice = FarmFrame

type SliceBundle struct {
	Seq      int64         `json:"seq"`
	Board    BoardSlice    `json:"board"`
	Sessions SessionsSlice `json:"sessions"`
	Collab   CollabSlice   `json:"collab"`
	Inbox    InboxSlice    `json:"inbox"`
	Ops      OpsSlice      `json:"ops"`
	Farm     FarmFrame     `json:"farm"`
}

type Health struct {
	Ok      bool   `json:"ok"`
	Version string `json:"version"`
}

type FactType string

const (
	FactTypeCallChanged             FactType = "callChanged"
	FactTypeSessionToolChanged      FactType = "sessionToolChanged"
	FactTypeSessionToolsReset       FactType = "sessionToolsReset"
	FactTypeSessionSubagentsChanged FactType = "sessionSubagentsChanged"
	FactTypeSessionPhaseChanged     FactType = "sessionPhaseChanged"
	FactTypeMessageChanged          FactType = "messageChanged"
	FactTypeChannelChanged          FactType = "channelChanged"
	FactTypeUserMentionsChanged     FactType = "userMentionsChanged"
	FactTypeSessionChanged          FactType = "sessionChanged"
	FactTypeSessionReported         FactType = "sessionReported"
	FactTypeSessionLeft             FactType = "sessionLeft"
	FactTypeProgressChanged         FactType = "progressChanged"
	FactTypeIssueChanged            FactType = "issueChanged"
	FactTypeIssueRemoved            FactType = "issueRemoved"
	FactTypeChannelRemoved          FactType = "channelRemoved"
	FactTypeCronChanged             FactType = "cronChanged"
	FactTypeCronRemoved             FactType = "cronRemoved"
	FactTypeConnectorChanged        FactType = "connectorChanged"
	FactTypeMachineChanged          FactType = "machineChanged"
	FactTypeMachineRemoved          FactType = "machineRemoved"
	FactTypeMediaChanged            FactType = "mediaChanged"
	FactTypeRuntimeInboxChanged     FactType = "runtimeInboxChanged"
)

type Fact struct {
	Type                    FactType                     `json:"type"`
	CallChanged             *FactCallChanged             `json:"-"`
	SessionToolChanged      *FactSessionToolChanged      `json:"-"`
	SessionToolsReset       *FactSessionToolsReset       `json:"-"`
	SessionSubagentsChanged *FactSessionSubagentsChanged `json:"-"`
	SessionPhaseChanged     *FactSessionPhaseChanged     `json:"-"`
	MessageChanged          *FactMessageChanged          `json:"-"`
	ChannelChanged          *FactChannelChanged          `json:"-"`
	UserMentionsChanged     *FactUserMentionsChanged     `json:"-"`
	SessionChanged          *FactSessionChanged          `json:"-"`
	SessionReported         *FactSessionReported         `json:"-"`
	SessionLeft             *FactSessionLeft             `json:"-"`
	ProgressChanged         *FactProgressChanged         `json:"-"`
	IssueChanged            *FactIssueChanged            `json:"-"`
	IssueRemoved            *FactIssueRemoved            `json:"-"`
	ChannelRemoved          *FactChannelRemoved          `json:"-"`
	CronChanged             *FactCronChanged             `json:"-"`
	CronRemoved             *FactCronRemoved             `json:"-"`
	ConnectorChanged        *FactConnectorChanged        `json:"-"`
	MachineChanged          *FactMachineChanged          `json:"-"`
	MachineRemoved          *FactMachineRemoved          `json:"-"`
	MediaChanged            *FactMediaChanged            `json:"-"`
	RuntimeInboxChanged     *FactRuntimeInboxChanged     `json:"-"`
}

func (f Fact) MarshalJSON() ([]byte, error) {
	switch f.Type {
	case FactTypeCallChanged:
		return json.Marshal(struct {
			Type FactType `json:"type"`
			*FactCallChanged
		}{f.Type, f.CallChanged})
	case FactTypeSessionToolChanged:
		return json.Marshal(struct {
			Type FactType `json:"type"`
			*FactSessionToolChanged
		}{f.Type, f.SessionToolChanged})
	case FactTypeSessionToolsReset:
		return json.Marshal(struct {
			Type FactType `json:"type"`
			*FactSessionToolsReset
		}{f.Type, f.SessionToolsReset})
	case FactTypeSessionSubagentsChanged:
		return json.Marshal(struct {
			Type FactType `json:"type"`
			*FactSessionSubagentsChanged
		}{f.Type, f.SessionSubagentsChanged})
	case FactTypeSessionPhaseChanged:
		return json.Marshal(struct {
			Type FactType `json:"type"`
			*FactSessionPhaseChanged
		}{f.Type, f.SessionPhaseChanged})
	case FactTypeMessageChanged:
		return json.Marshal(struct {
			Type FactType `json:"type"`
			*FactMessageChanged
		}{f.Type, f.MessageChanged})
	case FactTypeChannelChanged:
		return json.Marshal(struct {
			Type FactType `json:"type"`
			*FactChannelChanged
		}{f.Type, f.ChannelChanged})
	case FactTypeUserMentionsChanged:
		if f.UserMentionsChanged == nil {
			return nil, fmt.Errorf("Fact(userMentionsChanged): nil payload")
		}
		type raw FactUserMentionsChanged
		cp := raw(*f.UserMentionsChanged)
		cp.Mentions = NonNilSlice(cp.Mentions)
		return json.Marshal(struct {
			Type FactType `json:"type"`
			raw
		}{f.Type, cp})
	case FactTypeSessionChanged:
		return json.Marshal(struct {
			Type FactType `json:"type"`
			*FactSessionChanged
		}{f.Type, f.SessionChanged})
	case FactTypeSessionReported:
		if f.SessionReported == nil {
			return nil, fmt.Errorf("Fact(sessionReported): nil payload")
		}
		type raw FactSessionReported
		cp := raw(*f.SessionReported)
		cp.Questions = NonNilSlice(cp.Questions)
		return json.Marshal(struct {
			Type FactType `json:"type"`
			raw
		}{f.Type, cp})
	case FactTypeSessionLeft:
		return json.Marshal(struct {
			Type FactType `json:"type"`
			*FactSessionLeft
		}{f.Type, f.SessionLeft})
	case FactTypeProgressChanged:
		return json.Marshal(struct {
			Type FactType `json:"type"`
			*FactProgressChanged
		}{f.Type, f.ProgressChanged})
	case FactTypeIssueChanged:
		return json.Marshal(struct {
			Type FactType `json:"type"`
			*FactIssueChanged
		}{f.Type, f.IssueChanged})
	case FactTypeIssueRemoved:
		return json.Marshal(struct {
			Type FactType `json:"type"`
			*FactIssueRemoved
		}{f.Type, f.IssueRemoved})
	case FactTypeChannelRemoved:
		return json.Marshal(struct {
			Type FactType `json:"type"`
			*FactChannelRemoved
		}{f.Type, f.ChannelRemoved})
	case FactTypeCronChanged:
		return json.Marshal(struct {
			Type FactType `json:"type"`
			*FactCronChanged
		}{f.Type, f.CronChanged})
	case FactTypeCronRemoved:
		return json.Marshal(struct {
			Type FactType `json:"type"`
			*FactCronRemoved
		}{f.Type, f.CronRemoved})
	case FactTypeConnectorChanged:
		return json.Marshal(struct {
			Type FactType `json:"type"`
			*FactConnectorChanged
		}{f.Type, f.ConnectorChanged})
	case FactTypeMachineChanged:
		return json.Marshal(struct {
			Type FactType `json:"type"`
			*FactMachineChanged
		}{f.Type, f.MachineChanged})
	case FactTypeMachineRemoved:
		return json.Marshal(struct {
			Type FactType `json:"type"`
			*FactMachineRemoved
		}{f.Type, f.MachineRemoved})
	case FactTypeMediaChanged:
		if f.MediaChanged == nil {
			return nil, fmt.Errorf("Fact(mediaChanged): nil payload")
		}
		type raw FactMediaChanged
		cp := raw(*f.MediaChanged)
		cp.Jobs = NonNilSlice(cp.Jobs)
		return json.Marshal(struct {
			Type FactType `json:"type"`
			raw
		}{f.Type, cp})
	case FactTypeRuntimeInboxChanged:
		if f.RuntimeInboxChanged == nil {
			return nil, fmt.Errorf("Fact(runtimeInboxChanged): nil payload")
		}
		type raw FactRuntimeInboxChanged
		cp := raw(*f.RuntimeInboxChanged)
		cp.Items = NonNilSlice(cp.Items)
		return json.Marshal(struct {
			Type FactType `json:"type"`
			raw
		}{f.Type, cp})
	default:
		return nil, fmt.Errorf("Fact: unknown type %q", f.Type)
	}
}

func (f *Fact) UnmarshalJSON(data []byte) error {
	var tag struct {
		Type FactType `json:"type"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*f = Fact{Type: tag.Type}
	switch tag.Type {
	case FactTypeCallChanged:
		var v FactCallChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.CallChanged = &v
	case FactTypeSessionToolChanged:
		var v FactSessionToolChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.SessionToolChanged = &v
	case FactTypeSessionToolsReset:
		var v FactSessionToolsReset
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.SessionToolsReset = &v
	case FactTypeSessionSubagentsChanged:
		var v FactSessionSubagentsChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.SessionSubagentsChanged = &v
	case FactTypeSessionPhaseChanged:
		var v FactSessionPhaseChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.SessionPhaseChanged = &v
	case FactTypeMessageChanged:
		var v FactMessageChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MessageChanged = &v
	case FactTypeChannelChanged:
		var v FactChannelChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.ChannelChanged = &v
	case FactTypeUserMentionsChanged:
		var v FactUserMentionsChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.UserMentionsChanged = &v
	case FactTypeSessionChanged:
		var v FactSessionChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.SessionChanged = &v
	case FactTypeSessionReported:
		var v FactSessionReported
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.SessionReported = &v
	case FactTypeSessionLeft:
		var v FactSessionLeft
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.SessionLeft = &v
	case FactTypeProgressChanged:
		var v FactProgressChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.ProgressChanged = &v
	case FactTypeIssueChanged:
		var v FactIssueChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.IssueChanged = &v
	case FactTypeIssueRemoved:
		var v FactIssueRemoved
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.IssueRemoved = &v
	case FactTypeChannelRemoved:
		var v FactChannelRemoved
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.ChannelRemoved = &v
	case FactTypeCronChanged:
		var v FactCronChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.CronChanged = &v
	case FactTypeCronRemoved:
		var v FactCronRemoved
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.CronRemoved = &v
	case FactTypeConnectorChanged:
		var v FactConnectorChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.ConnectorChanged = &v
	case FactTypeMachineChanged:
		var v FactMachineChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MachineChanged = &v
	case FactTypeMachineRemoved:
		var v FactMachineRemoved
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MachineRemoved = &v
	case FactTypeMediaChanged:
		var v FactMediaChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.MediaChanged = &v
	case FactTypeRuntimeInboxChanged:
		var v FactRuntimeInboxChanged
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.RuntimeInboxChanged = &v
	default:
		return fmt.Errorf("Fact: unknown type %q", tag.Type)
	}
	return nil
}

type LiveEventSession struct {
	At       int64        `json:"at"`
	Id       SessionId    `json:"id"`
	Activity SessionEvent `json:"activity"`
}

type LiveEventNotice struct {
	At    int64       `json:"at"`
	Level NoticeLevel `json:"level"`
	Text  string      `json:"text"`
}

type LiveEventRuntime struct {
	At   int64       `json:"at"`
	Info RuntimeInfo `json:"info"`
}

type LiveEventType string

const (
	LiveEventTypeEvent   LiveEventType = "event"
	LiveEventTypeNotice  LiveEventType = "notice"
	LiveEventTypeRuntime LiveEventType = "runtime"
)

type LiveEvent struct {
	Type    LiveEventType     `json:"type"`
	Event   *LiveEventSession `json:"-"`
	Notice  *LiveEventNotice  `json:"-"`
	Runtime *LiveEventRuntime `json:"-"`
}

func (e LiveEvent) MarshalJSON() ([]byte, error) {
	switch e.Type {
	case LiveEventTypeEvent:
		return json.Marshal(struct {
			Type LiveEventType `json:"type"`
			*LiveEventSession
		}{e.Type, e.Event})
	case LiveEventTypeNotice:
		return json.Marshal(struct {
			Type LiveEventType `json:"type"`
			*LiveEventNotice
		}{e.Type, e.Notice})
	case LiveEventTypeRuntime:
		return json.Marshal(struct {
			Type LiveEventType `json:"type"`
			*LiveEventRuntime
		}{e.Type, e.Runtime})
	default:
		return nil, fmt.Errorf("LiveEvent: unknown type %q", e.Type)
	}
}

func (e *LiveEvent) UnmarshalJSON(data []byte) error {
	var tag struct {
		Type LiveEventType `json:"type"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*e = LiveEvent{Type: tag.Type}
	switch tag.Type {
	case LiveEventTypeEvent:
		var v LiveEventSession
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		e.Event = &v
	case LiveEventTypeNotice:
		var v LiveEventNotice
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		e.Notice = &v
	case LiveEventTypeRuntime:
		var v LiveEventRuntime
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		e.Runtime = &v
	default:
		return fmt.Errorf("LiveEvent: unknown type %q", tag.Type)
	}
	return nil
}

type ChannelFollowPayload struct {
	Id    string `json:"id"`
	After int64  `json:"after"`
}

type ChannelReportsPayload struct {
	After *string `json:"after,omitempty"`
}

type RetroWindow string

const (
	RetroWindowDays7  RetroWindow = "7d"
	RetroWindowDays14 RetroWindow = "14d"
	RetroWindowDays30 RetroWindow = "30d"
	RetroWindowAll    RetroWindow = "all"
)

var AllRetroWindows = []RetroWindow{RetroWindowDays7, RetroWindowDays14, RetroWindowDays30, RetroWindowAll}

func ParseRetroWindow(s string) (RetroWindow, bool) {
	return ParseWireEnum(s, AllRetroWindows)
}

func (w *RetroWindow) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "RetroWindow", ParseRetroWindow, w)
}

type IssueRetroGetInput struct {
	Window *RetroWindow `json:"window,omitempty"`
}

type RetroDurationStats struct {
	SampleCount int64  `json:"sampleCount"`
	MedianMs    *int64 `json:"medianMs,omitempty"`
	P90Ms       *int64 `json:"p90Ms,omitempty"`
}

type RetroOverdueItem struct {
	Id        IssueId     `json:"id"`
	Number    int64       `json:"number"`
	Title     string      `json:"title"`
	Status    IssueStatus `json:"status"`
	Repo      *string     `json:"repo,omitempty"`
	Agent     *string     `json:"agent,omitempty"`
	DueAt     int64       `json:"dueAt"`
	ClosedAt  *int64      `json:"closedAt,omitempty"`
	OverdueMs int64       `json:"overdueMs"`
}

type RetroReworkItem struct {
	Id              IssueId     `json:"id"`
	Number          int64       `json:"number"`
	Title           string      `json:"title"`
	Status          IssueStatus `json:"status"`
	Repo            *string     `json:"repo,omitempty"`
	Agent           *string     `json:"agent,omitempty"`
	FindingsCount   int64       `json:"findingsCount"`
	UnresolvedCount int64       `json:"unresolvedCount"`
}

type RetroBreakdownBucket struct {
	Key            string `json:"key"`
	TotalCount     int64  `json:"totalCount"`
	CompletedCount int64  `json:"completedCount"`
	CanceledCount  int64  `json:"canceledCount"`
	OverdueCount   int64  `json:"overdueCount"`
	ReworkCount    int64  `json:"reworkCount"`
	MedianCycleMs  *int64 `json:"medianCycleMs,omitempty"`
}

type IssueRetroReport struct {
	Window                  RetroWindow            `json:"window"`
	GeneratedAt             int64                  `json:"generatedAt"`
	WindowStartAt           *int64                 `json:"windowStartAt,omitempty"`
	TotalIssues             int64                  `json:"totalIssues"`
	OpenCount               int64                  `json:"openCount"`
	CompletedCount          int64                  `json:"completedCount"`
	CanceledCount           int64                  `json:"canceledCount"`
	CompletionRatePct       *JsNumber              `json:"completionRatePct,omitempty"`
	CycleTime               RetroDurationStats     `json:"cycleTime"`
	ReviewWait              RetroDurationStats     `json:"reviewWait"`
	WithDueCount            int64                  `json:"withDueCount"`
	WithoutDueCount         int64                  `json:"withoutDueCount"`
	OnTimeCount             int64                  `json:"onTimeCount"`
	OverdueCount            int64                  `json:"overdueCount"`
	UpcomingDueCount        int64                  `json:"upcomingDueCount"`
	OnTimeRatePct           *JsNumber              `json:"onTimeRatePct,omitempty"`
	OverdueRatePct          *JsNumber              `json:"overdueRatePct,omitempty"`
	ReworkIssueCount        int64                  `json:"reworkIssueCount"`
	TotalFindingsCount      int64                  `json:"totalFindingsCount"`
	UnresolvedFindingsCount int64                  `json:"unresolvedFindingsCount"`
	ReworkRatePct           *JsNumber              `json:"reworkRatePct,omitempty"`
	OverdueItems            []RetroOverdueItem     `json:"overdueItems"`
	ReworkItems             []RetroReworkItem      `json:"reworkItems"`
	ByRepo                  []RetroBreakdownBucket `json:"byRepo"`
	ByTag                   []RetroBreakdownBucket `json:"byTag"`
	ByAgent                 []RetroBreakdownBucket `json:"byAgent"`
}

func (r IssueRetroReport) MarshalJSON() ([]byte, error) {
	type alias IssueRetroReport
	cp := alias(r)
	cp.OverdueItems = NonNilSlice(cp.OverdueItems)
	cp.ReworkItems = NonNilSlice(cp.ReworkItems)
	cp.ByRepo = NonNilSlice(cp.ByRepo)
	cp.ByTag = NonNilSlice(cp.ByTag)
	cp.ByAgent = NonNilSlice(cp.ByAgent)
	return json.Marshal(cp)
}
