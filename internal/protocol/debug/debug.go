package debug

import (
	"encoding/json"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func init() {
	protocol.RegisterResultChecker(protocol.EndpointDebugSnapshot, protocol.DecodeRelayPayload[DebugSnapshot])
	protocol.RegisterResultChecker(protocol.EndpointDebugTrajectoryList, protocol.DecodeRelayPayload[[]DebugTrajectorySummary])
	protocol.RegisterResultChecker(protocol.EndpointDebugTrajectoryGet, protocol.DecodeRelayPayload[DebugTrajectoryDetail])
	protocol.RegisterResultChecker(protocol.EndpointDebugTrajectoryExport, protocol.DecodeRelayPayload[DebugTrajectoryExportResult])
	protocol.RegisterResultChecker(protocol.EndpointDebugOverrideSet, protocol.DecodeRelayPayload[DebugOverrideConfig])
	protocol.RegisterResultChecker(protocol.EndpointDebugBundleExport, protocol.DecodeRelayPayload[DebugBundleResult])
}

var (
	OpDebugSnapshot         = protocol.Define[protocol.NoInput, DebugSnapshot](protocol.EndpointDebugSnapshot, protocol.EndpointDebugSnapshot.Spec())
	OpDebugTrajectoryList   = protocol.Define[protocol.NoInput, []DebugTrajectorySummary](protocol.EndpointDebugTrajectoryList, protocol.EndpointDebugTrajectoryList.Spec())
	OpDebugTrajectoryGet    = protocol.Define[DebugTrajectoryGetRequest, DebugTrajectoryDetail](protocol.EndpointDebugTrajectoryGet, protocol.EndpointDebugTrajectoryGet.Spec())
	OpDebugTrajectoryExport = protocol.Define[DebugTrajectoryExportRequest, DebugTrajectoryExportResult](protocol.EndpointDebugTrajectoryExport, protocol.EndpointDebugTrajectoryExport.Spec())
	OpDebugOverrideSet      = protocol.Define[DebugOverrideConfig, DebugOverrideConfig](protocol.EndpointDebugOverrideSet, protocol.EndpointDebugOverrideSet.Spec())
	OpDebugBundleExport     = protocol.Define[protocol.NoInput, DebugBundleResult](protocol.EndpointDebugBundleExport, protocol.EndpointDebugBundleExport.Spec())
)

type DebugTimelineLane string

const (
	DebugTimelineLaneCoreApply DebugTimelineLane = "core_apply"
	DebugTimelineLaneBridgeRpc DebugTimelineLane = "bridge_rpc"
	DebugTimelineLaneOarWire   DebugTimelineLane = "oar_wire"
	DebugTimelineLaneGpuiFrame DebugTimelineLane = "gpui_frame"
)

var AllDebugTimelineLanes = []DebugTimelineLane{
	DebugTimelineLaneCoreApply,
	DebugTimelineLaneBridgeRpc,
	DebugTimelineLaneOarWire,
	DebugTimelineLaneGpuiFrame,
}

func ParseDebugTimelineLane(s string) (DebugTimelineLane, bool) {
	return protocol.ParseWireEnum(s, AllDebugTimelineLanes)
}

func (l *DebugTimelineLane) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "DebugTimelineLane", ParseDebugTimelineLane, l)
}

type DebugTimelineDetail struct {
	Status  string  `json:"status,omitempty"`
	BizCode *uint32 `json:"bizCode,omitempty"`
	Message *string `json:"message,omitempty"`
}

type DebugTimelineEvent struct {
	Id         int64                `json:"id"`
	Time       int64                `json:"time"`
	Lane       DebugTimelineLane    `json:"lane"`
	Kind       string               `json:"kind"`
	TraceId    *string              `json:"traceId,omitempty"`
	DurationUs *int64               `json:"durationUs,omitempty"`
	Summary    string               `json:"summary"`
	Detail     *DebugTimelineDetail `json:"detail,omitempty"`
	Slow       *bool                `json:"slow,omitempty"`
}

type DebugTimelineQuery struct {
	Lane    *DebugTimelineLane `json:"lane,omitempty"`
	AfterId *int64             `json:"afterId,omitempty"`
	Limit   *uint32            `json:"limit,omitempty"`
	Search  *string            `json:"search,omitempty"`
}

type DebugTimelinePage struct {
	Events   []DebugTimelineEvent `json:"events"`
	LatestId int64                `json:"latestId"`
	Dropped  int64                `json:"dropped"`
}

func (p DebugTimelinePage) MarshalJSON() ([]byte, error) {
	type alias DebugTimelinePage
	cp := alias(p)
	cp.Events = protocol.NonNilSlice(cp.Events)
	return json.Marshal(cp)
}

type DebugTrajectoryKind string

const (
	DebugTrajectoryKindIssueSession  DebugTrajectoryKind = "issue_session"
	DebugTrajectoryKindWorkspaceChat DebugTrajectoryKind = "workspace_chat"
	DebugTrajectoryKindOrchestrator  DebugTrajectoryKind = "orchestrator"
)

var AllDebugTrajectoryKinds = []DebugTrajectoryKind{
	DebugTrajectoryKindIssueSession,
	DebugTrajectoryKindWorkspaceChat,
	DebugTrajectoryKindOrchestrator,
}

func ParseDebugTrajectoryKind(s string) (DebugTrajectoryKind, bool) {
	return protocol.ParseWireEnum(s, AllDebugTrajectoryKinds)
}

func (k *DebugTrajectoryKind) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "DebugTrajectoryKind", ParseDebugTrajectoryKind, k)
}

type DebugTrajectorySummary struct {
	Id              string                `json:"id"`
	Kind            DebugTrajectoryKind   `json:"kind"`
	Title           string                `json:"title"`
	Runtime         string                `json:"runtime"`
	Status          string                `json:"status"`
	UpdatedAt       int64                 `json:"updatedAt"`
	EventCount      uint32                `json:"eventCount"`
	HasVoyageRecord bool                  `json:"hasVoyageRecord"`
	HasSilentError  bool                  `json:"hasSilentError"`
	Tokens          *protocol.EventTokens `json:"tokens,omitempty"`
}

type DebugTrajectoryRawEntry struct {
	Seq           int64    `json:"seq"`
	Time          int64    `json:"time"`
	Kind          string   `json:"kind"`
	FrameType     *string  `json:"frameType,omitempty"`
	AgentPath     []string `json:"agentPath"`
	TraceId       *string  `json:"traceId,omitempty"`
	Summary       string   `json:"summary"`
	Payload       *string  `json:"payload,omitempty"`
	OriginalBytes uint32   `json:"originalBytes"`
	Truncated     bool     `json:"truncated"`
}

func (e DebugTrajectoryRawEntry) MarshalJSON() ([]byte, error) {
	type alias DebugTrajectoryRawEntry
	cp := alias(e)
	cp.AgentPath = protocol.NonNilSlice(cp.AgentPath)
	return json.Marshal(cp)
}

type DebugTrajectoryTurn struct {
	Index        uint32                    `json:"index"`
	Prompt       *string                   `json:"prompt,omitempty"`
	StartedAt    int64                     `json:"startedAt"`
	EndedAt      *int64                    `json:"endedAt,omitempty"`
	DurationMs   *int64                    `json:"durationMs,omitempty"`
	Events       []protocol.SessionEvent   `json:"events"`
	RawEntries   []DebugTrajectoryRawEntry `json:"rawEntries"`
	Tokens       *protocol.EventTokens     `json:"tokens,omitempty"`
	SilentErrors []string                  `json:"silentErrors"`
	TraceIds     []string                  `json:"traceIds"`
}

func (t DebugTrajectoryTurn) MarshalJSON() ([]byte, error) {
	type alias DebugTrajectoryTurn
	cp := alias(t)
	cp.Events = protocol.NonNilSlice(cp.Events)
	cp.RawEntries = protocol.NonNilSlice(cp.RawEntries)
	cp.SilentErrors = protocol.NonNilSlice(cp.SilentErrors)
	cp.TraceIds = protocol.NonNilSlice(cp.TraceIds)
	return json.Marshal(cp)
}

type DebugTrajectorySubagentNode struct {
	Id         string   `json:"id"`
	ParentId   *string  `json:"parentId,omitempty"`
	Path       string   `json:"path"`
	Label      string   `json:"label"`
	AgentName  *string  `json:"agentName,omitempty"`
	Status     *string  `json:"status,omitempty"`
	TurnCount  uint32   `json:"turnCount"`
	EventCount uint32   `json:"eventCount"`
	RawCount   uint32   `json:"rawCount"`
	StartedAt  *int64   `json:"startedAt,omitempty"`
	EndedAt    *int64   `json:"endedAt,omitempty"`
	TraceIds   []string `json:"traceIds"`
}

func (n DebugTrajectorySubagentNode) MarshalJSON() ([]byte, error) {
	type alias DebugTrajectorySubagentNode
	cp := alias(n)
	cp.TraceIds = protocol.NonNilSlice(cp.TraceIds)
	return json.Marshal(cp)
}

type DebugTrajectoryDetail struct {
	Summary           DebugTrajectorySummary        `json:"summary"`
	SystemPrompt      *string                       `json:"systemPrompt,omitempty"`
	Turns             []DebugTrajectoryTurn         `json:"turns"`
	SubagentPaths     []string                      `json:"subagentPaths"`
	SubagentNodes     []DebugTrajectorySubagentNode `json:"subagentNodes"`
	VoyageRecordCount uint32                        `json:"voyageRecordCount"`
}

func (d DebugTrajectoryDetail) MarshalJSON() ([]byte, error) {
	type alias DebugTrajectoryDetail
	cp := alias(d)
	cp.Turns = protocol.NonNilSlice(cp.Turns)
	cp.SubagentPaths = protocol.NonNilSlice(cp.SubagentPaths)
	cp.SubagentNodes = protocol.NonNilSlice(cp.SubagentNodes)
	return json.Marshal(cp)
}

type DebugTrajectoryGetRequest struct {
	Id   string               `json:"id"`
	Kind *DebugTrajectoryKind `json:"kind,omitempty"`
}

type DebugTrajectoryExportRequest struct {
	Id     string               `json:"id"`
	Kind   *DebugTrajectoryKind `json:"kind,omitempty"`
	OutDir *string              `json:"outDir,omitempty"`
}

type DebugTrajectoryExportResult struct {
	Dir                   string `json:"dir"`
	ReplaySpecPath        string `json:"replaySpecPath"`
	ConversationId        string `json:"conversationId"`
	SourceKind            string `json:"sourceKind"`
	EntriesExported       uint32 `json:"entriesExported"`
	TasksExported         uint32 `json:"tasksExported"`
	ConversationsExported uint32 `json:"conversationsExported"`
	InspectCmd            string `json:"inspectCmd"`
	ReplayCmd             string `json:"replayCmd"`
}

type DebugRuntimeSummary struct {
	Id        string  `json:"id"`
	Name      string  `json:"name"`
	Installed bool    `json:"installed"`
	Ready     bool    `json:"ready"`
	Version   *string `json:"version,omitempty"`
}

type DebugOverview struct {
	Channel             string                `json:"channel"`
	Version             string                `json:"version"`
	LoopbackUrl         *string               `json:"loopbackUrl,omitempty"`
	HomePath            string                `json:"homePath"`
	WorkRoot            string                `json:"workRoot"`
	DbPath              string                `json:"dbPath"`
	BundleMode          *string               `json:"bundleMode,omitempty"`
	BootMs              *int64                `json:"bootMs,omitempty"`
	ActiveSessions      uint32                `json:"activeSessions"`
	ActiveClients       uint32                `json:"activeClients"`
	ActiveSubscriptions uint32                `json:"activeSubscriptions"`
	LatestSeq           int64                 `json:"latestSeq"`
	LastFrameMs         *float64              `json:"lastFrameMs,omitempty"`
	Runtimes            []DebugRuntimeSummary `json:"runtimes"`
}

func (o DebugOverview) MarshalJSON() ([]byte, error) {
	type alias DebugOverview
	cp := alias(o)
	cp.Runtimes = protocol.NonNilSlice(cp.Runtimes)
	return json.Marshal(cp)
}

type DebugGraphClient struct {
	Id            string   `json:"id"`
	Kind          string   `json:"kind"`
	Label         string   `json:"label"`
	Watches       []string `json:"watches"`
	Subscriptions []string `json:"subscriptions"`
}

func (c DebugGraphClient) MarshalJSON() ([]byte, error) {
	type alias DebugGraphClient
	cp := alias(c)
	cp.Watches = protocol.NonNilSlice(cp.Watches)
	cp.Subscriptions = protocol.NonNilSlice(cp.Subscriptions)
	return json.Marshal(cp)
}

type DebugGraphSession struct {
	SessionId string              `json:"sessionId"`
	IssueId   *int64              `json:"issueId,omitempty"`
	Title     string              `json:"title"`
	Runtime   string              `json:"runtime"`
	Status    string              `json:"status"`
	Cwd       *string             `json:"cwd,omitempty"`
	Kind      DebugTrajectoryKind `json:"kind"`
}

type DebugGraph struct {
	Clients  []DebugGraphClient  `json:"clients"`
	Sessions []DebugGraphSession `json:"sessions"`
}

func (g DebugGraph) MarshalJSON() ([]byte, error) {
	type alias DebugGraph
	cp := alias(g)
	cp.Clients = protocol.NonNilSlice(cp.Clients)
	cp.Sessions = protocol.NonNilSlice(cp.Sessions)
	return json.Marshal(cp)
}

type DebugCacheStat struct {
	Name    string  `json:"name"`
	Entries uint32  `json:"entries"`
	Detail  *string `json:"detail,omitempty"`
}

type DebugStateCounts struct {
	Issues    uint32 `json:"issues"`
	Sessions  uint32 `json:"sessions"`
	Channels  uint32 `json:"channels"`
	Agents    uint32 `json:"agents"`
	Repos     uint32 `json:"repos"`
	Notes     uint32 `json:"notes"`
	Inbox     uint32 `json:"inbox"`
	MediaJobs uint32 `json:"mediaJobs"`
}

type DebugCollabClock struct {
	PeerId  string `json:"peerId"`
	Counter int32  `json:"counter"`
}

type DebugCollabPresence struct {
	Id        string  `json:"id"`
	Name      string  `json:"name"`
	Color     *string `json:"color,omitempty"`
	Kind      string  `json:"kind"`
	Status    *string `json:"status,omitempty"`
	NodeId    *string `json:"nodeId,omitempty"`
	Path      *string `json:"path,omitempty"`
	Offset    *uint32 `json:"offset,omitempty"`
	EndOffset *uint32 `json:"endOffset,omitempty"`
	SessionId *string `json:"sessionId,omitempty"`
	UpdatedAt int64   `json:"updatedAt"`
}

type DebugCollabNoteState struct {
	NoteId         string                `json:"noteId"`
	Title          string                `json:"title"`
	NoteType       string                `json:"noteType"`
	Seq            int64                 `json:"seq"`
	SnapshotBytes  uint32                `json:"snapshotBytes"`
	Frontiers      string                `json:"frontiers"`
	FrontierIds    []DebugCollabClock    `json:"frontierIds"`
	VersionVector  string                `json:"versionVector"`
	VvEntries      []DebugCollabClock    `json:"vvEntries"`
	EphemeralTtlMs int64                 `json:"ephemeralTtlMs"`
	PresenceCount  uint32                `json:"presenceCount"`
	Presence       []DebugCollabPresence `json:"presence"`
	UpdatedAt      int64                 `json:"updatedAt"`
}

func (s DebugCollabNoteState) MarshalJSON() ([]byte, error) {
	type alias DebugCollabNoteState
	cp := alias(s)
	cp.FrontierIds = protocol.NonNilSlice(cp.FrontierIds)
	cp.VvEntries = protocol.NonNilSlice(cp.VvEntries)
	cp.Presence = protocol.NonNilSlice(cp.Presence)
	return json.Marshal(cp)
}

type DebugStateCache struct {
	Seq           int64                  `json:"seq"`
	SliceSeqs     map[string]int64       `json:"sliceSeqs"`
	SliceWatchers map[string]uint32      `json:"sliceWatchers"`
	Counts        DebugStateCounts       `json:"counts"`
	Caches        []DebugCacheStat       `json:"caches"`
	Collab        []DebugCollabNoteState `json:"collab"`
}

func (c DebugStateCache) MarshalJSON() ([]byte, error) {
	type alias DebugStateCache
	cp := alias(c)
	cp.SliceSeqs = protocol.NonNilMap(cp.SliceSeqs)
	cp.SliceWatchers = protocol.NonNilMap(cp.SliceWatchers)
	cp.Caches = protocol.NonNilSlice(cp.Caches)
	cp.Collab = protocol.NonNilSlice(cp.Collab)
	return json.Marshal(cp)
}

type DebugOverrideConfig struct {
	RpcDelayMs      uint32  `json:"rpcDelayMs"`
	SliceDelayMs    uint32  `json:"sliceDelayMs"`
	TargetFilter    *string `json:"targetFilter,omitempty"`
	DisconnectTopic *string `json:"disconnectTopic,omitempty"`
}

type DebugBundleResult struct {
	Path          string   `json:"path"`
	SizeBytes     int64    `json:"sizeBytes"`
	Files         []string `json:"files"`
	RedactedCount uint32   `json:"redactedCount"`
}

func (r DebugBundleResult) MarshalJSON() ([]byte, error) {
	type alias DebugBundleResult
	cp := alias(r)
	cp.Files = protocol.NonNilSlice(cp.Files)
	return json.Marshal(cp)
}

type DebugRouteTab struct {
	Id           *uint64 `json:"id,omitempty"`
	Title        *string `json:"title,omitempty"`
	Kind         *string `json:"kind,omitempty"`
	Active       *bool   `json:"active,omitempty"`
	Running      *bool   `json:"running,omitempty"`
	RunningState *string `json:"runningState,omitempty"`
}

type DebugRouteProject struct {
	Id     *int64           `json:"id,omitempty"`
	Name   *string          `json:"name,omitempty"`
	Path   *string          `json:"path,omitempty"`
	Root   *string          `json:"root,omitempty"`
	Active *bool            `json:"active,omitempty"`
	Branch *string          `json:"branch,omitempty"`
	Tabs   *[]DebugRouteTab `json:"tabs,omitempty"`
}

type DebugRouteDiorama struct {
	Kind       string `json:"kind"`
	FramesSeen uint64 `json:"framesSeen"`
}

type DebugRouteState struct {
	Current         *string              `json:"current,omitempty"`
	Loaded          *bool                `json:"loaded,omitempty"`
	NativeWorkspace *bool                `json:"nativeWorkspace,omitempty"`
	Panel           *string              `json:"panel,omitempty"`
	SidebarVisible  *bool                `json:"sidebarVisible,omitempty"`
	InspectorOpen   *bool                `json:"inspectorOpen,omitempty"`
	ActiveProjectId *int64               `json:"activeProjectId,omitempty"`
	Projects        *[]DebugRouteProject `json:"projects,omitempty"`
	ActiveDiorama   *DebugRouteDiorama   `json:"activeDiorama,omitempty"`
}

type DebugPerfStatSummary struct {
	Count        uint64   `json:"count"`
	MeanMs       float64  `json:"meanMs"`
	P50Ms        float64  `json:"p50Ms"`
	P95Ms        float64  `json:"p95Ms"`
	P99Ms        float64  `json:"p99Ms"`
	MaxMs        float64  `json:"maxMs"`
	OnePctLowFps *float64 `json:"onePctLowFps,omitempty"`
	HitchPct     *float64 `json:"hitchPct,omitempty"`
}

type DebugHitchOffender struct {
	Seq    uint64  `json:"seq"`
	Kind   string  `json:"kind"`
	Label  string  `json:"label"`
	Ms     float64 `json:"ms"`
	Route  string  `json:"route"`
	AtMs   float64 `json:"atMs"`
	Severe bool    `json:"severe"`
}

type DebugResponsivenessStatus string

const (
	DebugResponsivenessStatusHealthy  DebugResponsivenessStatus = "healthy"
	DebugResponsivenessStatusDegraded DebugResponsivenessStatus = "degraded"
	DebugResponsivenessStatusStalled  DebugResponsivenessStatus = "stalled"
)

var AllDebugResponsivenessStatuses = []DebugResponsivenessStatus{
	DebugResponsivenessStatusHealthy,
	DebugResponsivenessStatusDegraded,
	DebugResponsivenessStatusStalled,
}

func ParseDebugResponsivenessStatus(s string) (DebugResponsivenessStatus, bool) {
	return protocol.ParseWireEnum(s, AllDebugResponsivenessStatuses)
}

func (s *DebugResponsivenessStatus) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "DebugResponsivenessStatus", ParseDebugResponsivenessStatus, s)
}

type DebugResponsiveness struct {
	Status                 DebugResponsivenessStatus `json:"status"`
	ActiveRoute            string                    `json:"activeRoute"`
	HitchCount50ms         uint64                    `json:"hitchCount50ms"`
	SevereFreezeCount200ms uint64                    `json:"severeFreezeCount200ms"`
	InputToPaint           DebugPerfStatSummary      `json:"inputToPaint"`
	HeartbeatStalls        DebugPerfStatSummary      `json:"heartbeatStalls"`
	SlowHostOps            DebugPerfStatSummary      `json:"slowHostOps"`
	RecentOffenders        []DebugHitchOffender      `json:"recentOffenders"`
}

func (r DebugResponsiveness) MarshalJSON() ([]byte, error) {
	type alias DebugResponsiveness
	cp := alias(r)
	if cp.Status == "" {
		cp.Status = DebugResponsivenessStatusHealthy
	}
	cp.RecentOffenders = protocol.NonNilSlice(cp.RecentOffenders)
	return json.Marshal(cp)
}

func (r *DebugResponsiveness) UnmarshalJSON(data []byte) error {
	type alias DebugResponsiveness
	var tmp alias
	if err := json.Unmarshal(data, &tmp); err != nil {
		return err
	}
	if tmp.Status == "" {
		tmp.Status = DebugResponsivenessStatusHealthy
	}
	*r = DebugResponsiveness(tmp)
	return nil
}

type DebugSnapshot struct {
	Overview       DebugOverview        `json:"overview"`
	Routes         DebugRouteState      `json:"routes"`
	Overrides      DebugOverrideConfig  `json:"overrides"`
	Graph          DebugGraph           `json:"graph"`
	StateCache     DebugStateCache      `json:"stateCache"`
	RecentTimeline []DebugTimelineEvent `json:"recentTimeline"`
	Responsiveness *DebugResponsiveness `json:"responsiveness,omitempty"`
}

func (s DebugSnapshot) MarshalJSON() ([]byte, error) {
	type alias DebugSnapshot
	cp := alias(s)
	cp.RecentTimeline = protocol.NonNilSlice(cp.RecentTimeline)
	return json.Marshal(cp)
}
