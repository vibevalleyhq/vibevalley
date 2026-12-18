package protocol

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"uuid"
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
			return nil, errors.New("Fact(userMentionsChanged): nil payload")
		}
		cp := *f.UserMentionsChanged
		cp.Mentions = NonNilSlice(cp.Mentions)
		return MarshalTaggedValue("type", f.Type, cp)
	case FactTypeSessionChanged:
		return MarshalTaggedOpt("type", f.Type, f.SessionChanged)
	case FactTypeSessionReported:
		if f.SessionReported == nil {
			return nil, errors.New("Fact(sessionReported): nil payload")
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
			return nil, errors.New("Fact(mediaChanged): nil payload")
		}
		cp := *f.MediaChanged
		cp.Jobs = NonNilSlice(cp.Jobs)
		return MarshalTaggedValue("type", f.Type, cp)
	case FactTypeRuntimeInboxChanged:
		if f.RuntimeInboxChanged == nil {
			return nil, errors.New("Fact(runtimeInboxChanged): nil payload")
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

type IssueId = string
type SessionId = string
type NoteId = string
type SuggestionId = string
type MessageId = string

// ParticipantKind discriminates ParticipantId.
type ParticipantKind string

const (
	ParticipantKindUser    ParticipantKind = "user"
	ParticipantKindAgent   ParticipantKind = "agent"
	ParticipantKindSession ParticipantKind = "session"
)

// ParticipantId is the unified collaboration participant identity:
// canonical wire format: "user:<id>", "agent:<profile>", "session:<id>".
type ParticipantId struct {
	Kind ParticipantKind
	ID   string
}

func ParticipantUser(id string) ParticipantId {
	return ParticipantId{Kind: ParticipantKindUser, ID: id}
}
func ParticipantAgent(p string) ParticipantId {
	return ParticipantId{Kind: ParticipantKindAgent, ID: p}
}
func ParticipantSession(id string) ParticipantId {
	return ParticipantId{Kind: ParticipantKindSession, ID: id}
}
func ParticipantLocalUser() ParticipantId {
	return ParticipantId{Kind: ParticipantKindUser, ID: "self"}
}

func ParticipantFromParts(kind, id string) (ParticipantId, bool) {
	if id == "" {
		return ParticipantId{}, false
	}
	switch ParticipantKind(kind) {
	case ParticipantKindUser, ParticipantKindAgent, ParticipantKindSession:
		return ParticipantId{Kind: ParticipantKind(kind), ID: id}, true
	default:
		return ParticipantId{}, false
	}
}

func ParseParticipantId(s string) (ParticipantId, bool) {
	kind, id, ok := strings.Cut(s, ":")
	if !ok {
		return ParticipantId{}, false
	}
	return ParticipantFromParts(kind, id)
}

func (p ParticipantId) KindStr() string { return string(p.Kind) }
func (p ParticipantId) RawId() string   { return p.ID }
func (p ParticipantId) IsHuman() bool   { return p.Kind == ParticipantKindUser }
func (p ParticipantId) IsAgent() bool {
	return p.Kind == ParticipantKindAgent || p.Kind == ParticipantKindSession
}
func (p ParticipantId) String() string { return string(p.Kind) + ":" + p.ID }

func (p ParticipantId) MarshalJSON() ([]byte, error) {
	if p.ID == "" || (p.Kind != ParticipantKindUser && p.Kind != ParticipantKindAgent && p.Kind != ParticipantKindSession) {
		return nil, fmt.Errorf("invalid ParticipantId: %+v", p)
	}
	return json.Marshal(p.String())
}

func (p *ParticipantId) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	parsed, ok := ParseParticipantId(s)
	if !ok {
		return fmt.Errorf("invalid ParticipantId %q; expected user:<id>, agent:<profile>, or session:<id>", s)
	}
	*p = parsed
	return nil
}

type Validation struct {
	Problem string `json:"problem"`
}

type ActorKind string

const (
	ActorKindUser   ActorKind = "user"
	ActorKindAgent  ActorKind = "agent"
	ActorKindSystem ActorKind = "system"
)

var AllActorKinds = []ActorKind{ActorKindUser, ActorKindAgent, ActorKindSystem}

func ParseActorKind(s string) (ActorKind, bool) {
	return ParseWireEnum(s, AllActorKinds)
}

func (k *ActorKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ActorKind", ParseActorKind, k)
}

type AgentRole string

const (
	AgentRoleOrchestrator AgentRole = "orchestrator"
	AgentRoleWorker       AgentRole = "worker"
)

var AllAgentRoles = []AgentRole{AgentRoleOrchestrator, AgentRoleWorker}

func ParseAgentRole(s string) (AgentRole, bool) {
	return ParseWireEnum(s, AllAgentRoles)
}

func (r *AgentRole) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "AgentRole", ParseAgentRole, r)
}

// Actor is internally tagged by "kind": user | agent | system.
type Actor struct {
	Kind    ActorKind  `json:"kind"`
	ID      string     `json:"id"`
	Role    *AgentRole `json:"role,omitempty"`
	Name    *string    `json:"name,omitempty"`
	ForUser *bool      `json:"forUser,omitempty"`
}

func ActorUser(id string, name *string) Actor {
	return Actor{Kind: ActorKindUser, ID: id, Name: name}
}

func ActorAgent(id string, role AgentRole, name *string, forUser *bool) Actor {
	return Actor{Kind: ActorKindAgent, ID: id, Role: &role, Name: name, ForUser: forUser}
}

func ActorSystem(id string, name *string) Actor {
	return Actor{Kind: ActorKindSystem, ID: id, Name: name}
}

func (a Actor) MarshalJSON() ([]byte, error) {
	type alias Actor
	switch a.Kind {
	case ActorKindUser, ActorKindSystem:
		return json.Marshal(alias{Kind: a.Kind, ID: a.ID, Name: a.Name})
	case ActorKindAgent:
		if a.Role == nil {
			return nil, errors.New("Actor(agent): missing role")
		}
		return json.Marshal(alias(a))
	default:
		return nil, fmt.Errorf("Actor: invalid kind %q", a.Kind)
	}
}

func (a *Actor) UnmarshalJSON(data []byte) error {
	type alias Actor
	var raw alias
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch raw.Kind {
	case ActorKindUser, ActorKindSystem:
		*a = Actor{Kind: raw.Kind, ID: raw.ID, Name: raw.Name}
	case ActorKindAgent:
		if raw.Role == nil {
			return errors.New("Actor(agent): missing role")
		}
		*a = Actor(raw)
	default:
		return fmt.Errorf("Actor: invalid kind %q", raw.Kind)
	}
	return nil
}

type Outcome string

const (
	OutcomeCompleted   Outcome = "completed"
	OutcomeFailed      Outcome = "failed"
	OutcomeInterrupted Outcome = "interrupted"
)

var AllOutcomes = []Outcome{OutcomeCompleted, OutcomeFailed, OutcomeInterrupted}

func ParseOutcome(s string) (Outcome, bool) {
	return ParseWireEnum(s, AllOutcomes)
}

func (o *Outcome) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "Outcome", ParseOutcome, o)
}

type Spent struct {
	Tokens int64     `json:"tokens"`
	Cny    *JsNumber `json:"cny,omitempty"`
}

type Retry struct {
	Attempt int64  `json:"attempt"`
	Of      *int64 `json:"of,omitempty"`
}

type Preview struct {
	Does []string `json:"does"`
}

func (p Preview) MarshalJSON() ([]byte, error) {
	type alias Preview
	p.Does = NonNilSlice(p.Does)
	return json.Marshal(alias(p))
}

type Applied struct {
	Seq int64 `json:"seq"`
}

type KeySource string

const (
	KeySourceSettings KeySource = "settings"
	KeySourceConfig   KeySource = "config"
)

var AllKeySources = []KeySource{KeySourceSettings, KeySourceConfig}

func ParseKeySource(s string) (KeySource, bool) {
	return ParseWireEnum(s, AllKeySources)
}

func (k *KeySource) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "KeySource", ParseKeySource, k)
}

// KeyStatus always serializes `source` (null when absent) per Rust #[serialize_always].
type KeyStatus struct {
	Source *KeySource `json:"source"`
	Hint   *string    `json:"hint,omitempty"`
}

type Locale string

const (
	LocaleZh Locale = "zh"
	LocaleEn Locale = "en"
)

var AllLocales = []Locale{LocaleZh, LocaleEn}

func ParseLocale(s string) (Locale, bool) {
	return ParseWireEnum(s, AllLocales)
}

func (l *Locale) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "Locale", ParseLocale, l)
}

type CompareAnnotationSide string

const (
	CompareAnnotationSideBefore CompareAnnotationSide = "before"
	CompareAnnotationSideAfter  CompareAnnotationSide = "after"
	CompareAnnotationSideBoth   CompareAnnotationSide = "both"
)

var AllCompareAnnotationSides = []CompareAnnotationSide{
	CompareAnnotationSideBefore,
	CompareAnnotationSideAfter,
	CompareAnnotationSideBoth,
}

func ParseCompareAnnotationSide(s string) (CompareAnnotationSide, bool) {
	return ParseWireEnum(s, AllCompareAnnotationSides)
}

func (v *CompareAnnotationSide) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "CompareAnnotationSide", ParseCompareAnnotationSide, v)
}

type CompareAnnotationTone string

const (
	CompareAnnotationToneIssue CompareAnnotationTone = "issue"
	CompareAnnotationToneFixed CompareAnnotationTone = "fixed"
	CompareAnnotationToneNote  CompareAnnotationTone = "note"
)

var AllCompareAnnotationTones = []CompareAnnotationTone{
	CompareAnnotationToneIssue,
	CompareAnnotationToneFixed,
	CompareAnnotationToneNote,
}

func ParseCompareAnnotationTone(s string) (CompareAnnotationTone, bool) {
	return ParseWireEnum(s, AllCompareAnnotationTones)
}

func (v *CompareAnnotationTone) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "CompareAnnotationTone", ParseCompareAnnotationTone, v)
}

type CompareImage struct {
	Attachment *string `json:"attachment,omitempty"`
	Url        *string `json:"url,omitempty"`
	Label      *string `json:"label,omitempty"`
}

type CompareAnnotation struct {
	N    int64                  `json:"n"`
	Side *CompareAnnotationSide `json:"side,omitempty"`
	Rect [4]float64             `json:"rect"`
	Tone *CompareAnnotationTone `json:"tone,omitempty"`
	Note string                 `json:"note"`
}

type CompareSpec struct {
	Title       *string              `json:"title,omitempty"`
	Before      *CompareImage        `json:"before,omitempty"`
	After       *CompareImage        `json:"after,omitempty"`
	Image       *CompareImage        `json:"image,omitempty"`
	Annotations *[]CompareAnnotation `json:"annotations,omitempty"`
}

// Secret wraps a credential string: serializes transparently as a JSON string (matching Rust Secret),
// never exposes raw bytes in String, GoString, or slog.LogValue, and masks short secrets (<= 8 runes)
// as "[redacted]" while showing only the last 4 runes ("…xxxx") for longer tokens.
type Secret struct {
	raw string
}

func NewSecret(raw string) Secret {
	return Secret{raw: raw}
}

func (s Secret) Expose() string {
	return s.raw
}

func (s Secret) IsEmpty() bool {
	return strings.TrimSpace(s.raw) == ""
}

func (s Secret) Trimmed() (Secret, bool) {
	trimmed := strings.TrimSpace(s.raw)
	if trimmed == "" {
		return Secret{}, false
	}
	return Secret{raw: trimmed}, true
}

// Hint returns a safe redacted suffix hint: "none" when blank, "[redacted]" for <= 8 runes,
// otherwise "…<last 4 runes>".
func (s Secret) Hint() string {
	trimmed := strings.TrimSpace(s.raw)
	if trimmed == "" {
		return "none"
	}
	runes := []rune(trimmed)
	if len(runes) <= 8 {
		return "[redacted]"
	}
	return "…" + string(runes[len(runes)-4:])
}

func (s Secret) Status(source KeySource) KeyStatus {
	if s.IsEmpty() {
		return KeyStatus{}
	}
	hint := s.Hint()
	return KeyStatus{
		Source: &source,
		Hint:   &hint,
	}
}

func (s Secret) String() string {
	return s.Hint()
}

func (s Secret) GoString() string {
	if s.IsEmpty() {
		return "Secret(none)"
	}
	return "Secret(" + s.Hint() + ")"
}

func (s Secret) LogValue() slog.Value {
	return slog.StringValue(s.Hint())
}

func (s Secret) MarshalJSON() ([]byte, error) {
	return json.Marshal(s.raw)
}

func (s *Secret) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	s.raw = raw
	return nil
}

const crockfordAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// NewTraceID generates a 26-character Crockford Base32 ULID string backed by UUIDv7.
func NewTraceID() string {
	u := uuid.NewV7()
	hi := binary.BigEndian.Uint64(u[0:8])
	lo := binary.BigEndian.Uint64(u[8:16])
	return encodeULID(hi, lo)
}

// NormalizeTraceID trims an optional trace identifier, discarding blank strings or legacy "0".
func NormalizeTraceID(traceID *string) *string {
	if traceID == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*traceID)
	if trimmed == "" || trimmed == "0" {
		return nil
	}
	return &trimmed
}

// IsValidTraceID reports whether traceID is a valid 26-character Crockford Base32 ULID.
func IsValidTraceID(traceID string) bool {
	if len(traceID) != 26 {
		return false
	}
	for i := range 26 {
		if strings.IndexByte(crockfordAlphabet, traceID[i]) < 0 {
			return false
		}
	}
	return true
}

func encodeULID(hi, lo uint64) string {
	var buf [26]byte
	for i := 25; i >= 0; i-- {
		buf[i] = crockfordAlphabet[lo&0x1f]
		lo = (lo >> 5) | (hi << 59)
		hi >>= 5
	}
	return string(buf[:])
}

// Attachment is a file kept by the farm: id is the sha256 of its bytes.
type Attachment struct {
	Id     string  `json:"id"`
	Name   string  `json:"name"`
	Type   string  `json:"type"`
	Size   int64   `json:"size"`
	Width  *uint32 `json:"width,omitempty"`
	Height *uint32 `json:"height,omitempty"`
}

// AttachmentUpload uploads at most attachmentMax bytes, as base64.
type AttachmentUpload struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Data string `json:"data"`
}

// AttachmentImportPathInput imports a local regular file directly into CAS without base64 framing.
type AttachmentImportPathInput struct {
	Path string  `json:"path"`
	Name *string `json:"name,omitempty"`
	Mime *string `json:"mime,omitempty"`
}

// AttachmentFileInput identifies an attachment by its sha256 id.
type AttachmentFileInput struct {
	Id string `json:"id"`
}

// AttachmentFile locates a kept attachment's bytes on this machine and its media type.
type AttachmentFile struct {
	Path string `json:"path"`
	Type string `json:"type"`
	Name string `json:"name"`
}
