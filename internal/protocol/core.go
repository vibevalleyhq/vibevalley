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

type DomainStampKind string

const (
	StampSettings   DomainStampKind = "settings"
	StampProviders  DomainStampKind = "providers"
	StampAgents     DomainStampKind = "agents"
	StampRuntimes   DomainStampKind = "runtimes"
	StampNotes      DomainStampKind = "notes"
	StampProjects   DomainStampKind = "projects"
	StampRepos      DomainStampKind = "repos"
	StampSkills     DomainStampKind = "skills"
	StampMemory     DomainStampKind = "memory"
	StampConnectors DomainStampKind = "connectors"
	StampChannels   DomainStampKind = "channels"
	StampIssues     DomainStampKind = "issues"
	StampMedia      DomainStampKind = "media"
)

// DomainStamps carries monotonic per-domain mutation counters piggybacked onto OpsSlice
// so any client (Desktop UI, Mobile, Remote) detects mutations made by any actor
// (UI, MCP, CLI, Cron, Voice, Connector) and selectively invalidates cached queries.
type DomainStamps struct {
	Settings   int64 `json:"settings,omitempty"`
	Providers  int64 `json:"providers,omitempty"`
	Agents     int64 `json:"agents,omitempty"`
	Runtimes   int64 `json:"runtimes,omitempty"`
	Notes      int64 `json:"notes,omitempty"`
	Projects   int64 `json:"projects,omitempty"`
	Repos      int64 `json:"repos,omitempty"`
	Skills     int64 `json:"skills,omitempty"`
	Memory     int64 `json:"memory,omitempty"`
	Connectors int64 `json:"connectors,omitempty"`
	Channels   int64 `json:"channels,omitempty"`
	Issues     int64 `json:"issues,omitempty"`
	Media      int64 `json:"media,omitempty"`
}

type OpsSlice struct {
	Seq          int64        `json:"seq"`
	Crons        []CronView   `json:"crons"`
	Media        *[]MediaJob  `json:"media,omitempty"`
	MediaSummary MediaSummary `json:"mediaSummary"`
	Stamps       DomainStamps `json:"stamps,omitzero"`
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
		return MarshalTaggedOpt("type", f.Type, f.CallChanged)
	case FactTypeSessionToolChanged:
		return MarshalTaggedOpt("type", f.Type, f.SessionToolChanged)
	case FactTypeSessionToolsReset:
		return MarshalTaggedOpt("type", f.Type, f.SessionToolsReset)
	case FactTypeSessionSubagentsChanged:
		return MarshalTaggedOpt("type", f.Type, f.SessionSubagentsChanged)
	case FactTypeSessionPhaseChanged:
		return MarshalTaggedOpt("type", f.Type, f.SessionPhaseChanged)
	case FactTypeMessageChanged:
		return MarshalTaggedOpt("type", f.Type, f.MessageChanged)
	case FactTypeChannelChanged:
		return MarshalTaggedOpt("type", f.Type, f.ChannelChanged)
	case FactTypeUserMentionsChanged:
		if f.UserMentionsChanged == nil {
			return nil, fmt.Errorf("Fact(userMentionsChanged): nil payload")
		}
		cp := *f.UserMentionsChanged
		cp.Mentions = NonNilSlice(cp.Mentions)
		return MarshalTaggedValue("type", f.Type, cp)
	case FactTypeSessionChanged:
		return MarshalTaggedOpt("type", f.Type, f.SessionChanged)
	case FactTypeSessionReported:
		if f.SessionReported == nil {
			return nil, fmt.Errorf("Fact(sessionReported): nil payload")
		}
		cp := *f.SessionReported
		cp.Questions = NonNilSlice(cp.Questions)
		return MarshalTaggedValue("type", f.Type, cp)
	case FactTypeSessionLeft:
		return MarshalTaggedOpt("type", f.Type, f.SessionLeft)
	case FactTypeProgressChanged:
		return MarshalTaggedOpt("type", f.Type, f.ProgressChanged)
	case FactTypeIssueChanged:
		return MarshalTaggedOpt("type", f.Type, f.IssueChanged)
	case FactTypeIssueRemoved:
		return MarshalTaggedOpt("type", f.Type, f.IssueRemoved)
	case FactTypeChannelRemoved:
		return MarshalTaggedOpt("type", f.Type, f.ChannelRemoved)
	case FactTypeCronChanged:
		return MarshalTaggedOpt("type", f.Type, f.CronChanged)
	case FactTypeCronRemoved:
		return MarshalTaggedOpt("type", f.Type, f.CronRemoved)
	case FactTypeConnectorChanged:
		return MarshalTaggedOpt("type", f.Type, f.ConnectorChanged)
	case FactTypeMachineChanged:
		return MarshalTaggedOpt("type", f.Type, f.MachineChanged)
	case FactTypeMachineRemoved:
		return MarshalTaggedOpt("type", f.Type, f.MachineRemoved)
	case FactTypeMediaChanged:
		if f.MediaChanged == nil {
			return nil, fmt.Errorf("Fact(mediaChanged): nil payload")
		}
		cp := *f.MediaChanged
		cp.Jobs = NonNilSlice(cp.Jobs)
		return MarshalTaggedValue("type", f.Type, cp)
	case FactTypeRuntimeInboxChanged:
		if f.RuntimeInboxChanged == nil {
			return nil, fmt.Errorf("Fact(runtimeInboxChanged): nil payload")
		}
		cp := *f.RuntimeInboxChanged
		cp.Items = NonNilSlice(cp.Items)
		return MarshalTaggedValue("type", f.Type, cp)
	default:
		return nil, fmt.Errorf("Fact: unknown type %q", f.Type)
	}
}

func (f *Fact) UnmarshalJSON(data []byte) error {
	t, err := UnmarshalTypeTag[FactType](data)
	if err != nil {
		return err
	}
	*f = Fact{Type: t}
	switch t {
	case FactTypeCallChanged:
		return UnmarshalTagged(data, &f.CallChanged)
	case FactTypeSessionToolChanged:
		return UnmarshalTagged(data, &f.SessionToolChanged)
	case FactTypeSessionToolsReset:
		return UnmarshalTagged(data, &f.SessionToolsReset)
	case FactTypeSessionSubagentsChanged:
		return UnmarshalTagged(data, &f.SessionSubagentsChanged)
	case FactTypeSessionPhaseChanged:
		return UnmarshalTagged(data, &f.SessionPhaseChanged)
	case FactTypeMessageChanged:
		return UnmarshalTagged(data, &f.MessageChanged)
	case FactTypeChannelChanged:
		return UnmarshalTagged(data, &f.ChannelChanged)
	case FactTypeUserMentionsChanged:
		return UnmarshalTagged(data, &f.UserMentionsChanged)
	case FactTypeSessionChanged:
		return UnmarshalTagged(data, &f.SessionChanged)
	case FactTypeSessionReported:
		return UnmarshalTagged(data, &f.SessionReported)
	case FactTypeSessionLeft:
		return UnmarshalTagged(data, &f.SessionLeft)
	case FactTypeProgressChanged:
		return UnmarshalTagged(data, &f.ProgressChanged)
	case FactTypeIssueChanged:
		return UnmarshalTagged(data, &f.IssueChanged)
	case FactTypeIssueRemoved:
		return UnmarshalTagged(data, &f.IssueRemoved)
	case FactTypeChannelRemoved:
		return UnmarshalTagged(data, &f.ChannelRemoved)
	case FactTypeCronChanged:
		return UnmarshalTagged(data, &f.CronChanged)
	case FactTypeCronRemoved:
		return UnmarshalTagged(data, &f.CronRemoved)
	case FactTypeConnectorChanged:
		return UnmarshalTagged(data, &f.ConnectorChanged)
	case FactTypeMachineChanged:
		return UnmarshalTagged(data, &f.MachineChanged)
	case FactTypeMachineRemoved:
		return UnmarshalTagged(data, &f.MachineRemoved)
	case FactTypeMediaChanged:
		return UnmarshalTagged(data, &f.MediaChanged)
	case FactTypeRuntimeInboxChanged:
		return UnmarshalTagged(data, &f.RuntimeInboxChanged)
	default:
		return fmt.Errorf("Fact: unknown type %q", t)
	}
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
		return MarshalTaggedOpt("type", e.Type, e.Event)
	case LiveEventTypeNotice:
		return MarshalTaggedOpt("type", e.Type, e.Notice)
	case LiveEventTypeRuntime:
		return MarshalTaggedOpt("type", e.Type, e.Runtime)
	default:
		return nil, fmt.Errorf("LiveEvent: unknown type %q", e.Type)
	}
}

func (e *LiveEvent) UnmarshalJSON(data []byte) error {
	t, err := UnmarshalTypeTag[LiveEventType](data)
	if err != nil {
		return err
	}
	*e = LiveEvent{Type: t}
	switch t {
	case LiveEventTypeEvent:
		return UnmarshalTagged(data, &e.Event)
	case LiveEventTypeNotice:
		return UnmarshalTagged(data, &e.Notice)
	case LiveEventTypeRuntime:
		return UnmarshalTagged(data, &e.Runtime)
	default:
		return fmt.Errorf("LiveEvent: unknown type %q", t)
	}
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
