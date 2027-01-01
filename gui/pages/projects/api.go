package projects

import (
	"context"
	myui "github.com/egoist/mygo/ui"
	"time"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/git"
)

// ChatSnapshot exposes read-only Agent ChatUI state for behavioral tests and telemetry.
type ChatSnapshot struct {
	ActiveSessionID string
	ActiveRuntime   string
	ActiveModel     string
	ActiveEffort    string
	PermissionMode  protocol.SessionPermissionMode
	Draft           string
	EventCount      int
	AttachCount     int
	AttachIDs       []string
	TelemetryOpen   bool
	TaskHudOpen     bool
	SwarmOpen       bool
	SwarmTab        string
	SwarmMember     string
	VoiceRecording  bool
	StatusNotice    string
	ExpandedKeys    map[string]bool
	ResolvedCount   int
}

const (
	SlashActionCompact = chat.SlashActionCompact
	slashActionClear   = chat.SlashActionClear
	slashActionModel   = chat.SlashActionModel
	slashActionPlan    = chat.SlashActionPlan
	slashActionStop    = chat.SlashActionStop
	slashActionEffort  = chat.SlashActionEffort
	slashActionReview  = chat.SlashActionReview
)

const (
	ToolPreviewBash     = chat.ToolPreviewBash
	ToolPreviewRead     = chat.ToolPreviewRead
	ToolPreviewEdit     = chat.ToolPreviewEdit
	ToolPreviewSearch   = chat.ToolPreviewSearch
	ToolPreviewWeb      = chat.ToolPreviewWeb
	ToolPreviewMCP      = chat.ToolPreviewMCP
	ToolPreviewSubagent = chat.ToolPreviewSubagent
	ToolPreviewTodo     = chat.ToolPreviewTodo
	toolPreviewOther    = chat.ToolPreviewOther
)

// ChatFeedEntry represents one chronological step in ChatFeed.
type ChatFeedEntry struct {
	Step *protocol.SessionEvent
}

// DomainMask selects which fine-grained Projects UI domains should invalidate.
type DomainMask uint8

const (
	DomainNav DomainMask = 1 << iota
	DomainFeed
	DomainComposer
	DomainRightHub
	DomainAll = DomainNav | DomainFeed | DomainComposer | DomainRightHub
)

// DomainSignals holds the four independent domain revision signals and five
// atomic selection/layout signals for the Projects page.
type DomainSignals struct {
	NavRev          *myui.Signal[uint64]
	FeedRev         *myui.Signal[uint64]
	ComposerRev     *myui.Signal[uint64]
	RightHubRev     *myui.Signal[uint64]
	ActiveSession   *myui.Signal[string]
	SessionMenuOpen *myui.Signal[string]
	SidebarVisible  *myui.Signal[bool]
	RightPaneOpen   *myui.Signal[bool]
	ActiveRightTab  *myui.Signal[string]
}

// RightHubFingerprint is a comparable snapshot of RightHub-visible state used
// to skip rightHubRev bumps when switching sessions with identical right-pane state.
type RightHubFingerprint struct {
	ActiveRepoID       string
	ActiveWorktree     string
	RightPaneOpen      bool
	ActiveRightTab     string
	ActiveOpenFile     string
	OpenFilesSig       uint64
	ActiveRightTermID  string
	RightTermsSig      uint64
	SelectedDiffPath   string
	SelectedDiffStaged bool
	SelectedFilePath   string
	SelectedCommitHash string
	DiffMode           design.DiffMode
	TrajectorySession  string
}

// RightHubFingerprintInput supplies raw fields to ComputeRightHubFingerprint.
type RightHubFingerprintInput struct {
	ActiveRepoID       string
	ActiveWorktree     string
	RightPaneOpen      bool
	ActiveRightTab     string
	ActiveOpenFile     string
	OpenFilePaths      []string
	ActiveRightTermID  string
	RightTermIDs       []string
	SelectedDiffPath   string
	SelectedDiffStaged bool
	SelectedFilePath   string
	SelectedCommitHash string
	DiffMode           design.DiffMode
	TrajectorySession  string
}

// ImageSourceKind discriminates disk file images from in-memory session image attachments.
type ImageSourceKind uint8

const (
	ImageSourceFile ImageSourceKind = iota + 1
	ImageSourceAttachment
)

// ImageSourceKey is a comparable value-object key for right-pane image caches and zoom maps.
type ImageSourceKey struct {
	Kind         ImageSourceKind
	Path         string
	AttachmentID string
}

// SessionUIKeyKind discriminates live session UI slots from repository draft/root slots.
type SessionUIKeyKind uint8

const (
	SessionKeyEmpty SessionUIKeyKind = iota
	SessionKeyLive
	SessionKeyRepoDraft
	SessionKeyRepoRoot
	SessionKeyDefault
)

// SessionUIKey is a comparable value-object key replacing stringly-typed "sess:...",
// "repo:...:draft:...", and "repo:..." composite strings across Page state maps.
type SessionUIKey struct {
	Kind  SessionUIKeyKind
	ID    string
	Draft string
}

// LayoutProps configures the persistent 3-pane Projects page shell.
type LayoutProps struct {
	SidebarVisible   func() bool
	RightPaneVisible func() bool
	SidebarWidth     *myui.Signal[float32]
	RightPaneWidth   *myui.Signal[float32]
	RenderSidebar    func()
	RenderMainStage  func()
	RenderRightPane  func()
}

// RightHubTab identifies the active tab inside the right-hand workspace hub.
type RightHubTab string

const (
	RightTabFiles      RightHubTab = "files"
	RightTabChanges    RightHubTab = "changes"
	RightTabBranches   RightHubTab = "branches"
	RightTabCommits    RightHubTab = "commits"
	RightTabTerminal   RightHubTab = "terminal"
	RightTabTrajectory RightHubTab = "trajectory"
)

// RightOpenFile represents one open source or image file tab inside the right Files pane.
type RightOpenFile struct {
	Path         string
	AbsPath      string
	AttachmentID string
	Title        string
	Content      string
	Lang         string
	ErrMsg       string
	IsImage      bool
}

// RightTerminalTab represents one live terminal tab inside the right Terminal pane.
type RightTerminalTab struct {
	TermID string
	Title  string
}

// WorktreeItem represents a Git worktree discovered on disk for a repository.
type WorktreeItem = git.Worktree

// GitChange represents one staged, unstaged, or untracked working-tree change.
type GitChange = git.Change

// GitBranch describes a local or remote Git branch discovered in a repository.
type GitBranch = git.Branch

// GitCommit describes one commit entry in the Git log.
type GitCommit = git.Commit

// RepoEntry holds live workspace state for a logical Project and its optional attached Repository carrier.
// When IsLogical is true (0 attached Repositories), Path is empty and no disk/Git I/O is ever performed.
type RepoEntry struct {
	ID                 string
	ProjectID          protocol.ProjectId
	Name               string
	Path               string
	Repositories       []string
	IsLogical          bool
	IsGit              bool
	Branch             string
	Ahead              int
	Behind             int
	Commits            int64
	GitError           string
	Layout             workspace.Layout
	Worktrees          []WorktreeItem
	ActiveWorktree     string
	Changes            []GitChange
	Branches           []GitBranch
	CommitsList        []GitCommit
	Tree               []design.TreeItemNode
	TreeLoadedDirs     map[string]bool
	DiskStatus         state.AsyncStatus
	LastSettledEditSeq int64
}

// SessionUIState stores per-session layout, composer, and right-hub state so switching
// sessions preserves each session's workspace context independently.
type SessionUIState struct {
	LayoutInitialized    bool
	RightPaneOpen        bool
	ActiveRightTab       RightHubTab
	RightPaneWidth       float32
	DiffMode             design.DiffMode
	DiffOldText          string
	DiffNewText          string
	SelectedCommitHash   string
	SelectedCommitDiff   string
	ExpandedTreeDirs     map[string]bool
	TaskHudOpen          bool
	TaskHudPinned        bool
	SwarmOpen            bool
	SwarmTab             string
	SwarmSelectedMember  string
	Draft                string
	PendingAttachments   []string
	PendingAttachNames   []string
	ActiveRuntime        string
	ActiveAgentID        string
	ActiveModel          string
	ActiveEffort         string
	ActiveMachineID      string
	ActivePermissionMode protocol.SessionPermissionMode
	DisableUserQuestions bool
	UserPickedRuntime    bool
	ActiveChildConvID    string
	CopiedKeys           map[string]bool
	ChatExpandedKeys     map[string]bool
	EditingSeq           int64
	EditingPreview       string
	HistoryIdx           int
	HistorySavedDraft    string
	RightTerminals       []RightTerminalTab
	ActiveRightTermID    string
	OpenFiles            []RightOpenFile
	ActiveOpenFile       string
	SelectedFilePath     string
	SelectedFileLang     string
	SelectedFileContent  string
	SelectedFileError    string
	SelectedDiffPath     string
	SelectedDiffStaged   bool
}

// Page owns all reactive UI state, persistence, PTY handles, and streaming tasks
// for the desktop Projects + Chat workspace route.
// All UI state lives on the MyGo main thread with zero mutexes.
type Page struct {
	answers *rich.StreamDocEngineCache

	rev                   *myui.Signal[uint64]
	domains               *DomainSignals
	pickingFolder         bool
	MountOpenSig          *myui.Signal[bool]
	ArchivedExpandedSig   *myui.Signal[bool]
	MountPathInput        *myui.Signal[string]
	NewProjectNameInput   *myui.Signal[string]
	CommitMsg             *myui.Signal[string]
	NewBranchInput        *myui.Signal[string]
	transfer              *myui.Signal[draftTransfer]
	ChatDraft             *myui.Signal[string]
	InteractionReplyInput *myui.Signal[string]
	PlanRevisionInput     *myui.Signal[string]
	SwarmBoardQuery       *myui.Signal[string]
	ModelSearch           *myui.Signal[string]
	FileFilter            *myui.Signal[string]
	SelectedFileID        *myui.Signal[string]
	Repos                 []*RepoEntry
	ActiveRepoID          string
	ExpandedRepos         map[string]bool
	imagePreviewCache     map[ImageSourceKey]*rightImageCacheEntry
	imageZoom             map[ImageSourceKey]float32
	NextTabSeq            int

	BranchNotice                                                                                string
	PTYs                                                                                        map[string]*workspace.PTYHandle
	PTYSpawning                                                                                 map[string]bool
	CommitNotice                                                                                string
	PRNotice                                                                                    string
	MountError                                                                                  string
	SessionStatusNotice                                                                         string
	SyncedRepoKeys                                                                              string
	RPCBootstrapped                                                                             bool
	Agents                                                                                      []protocol.Agent
	Runtimes                                                                                    []protocol.RuntimeInfo
	ModelPickerAgentID                                                                          string
	ModelPickerRuntime                                                                          string
	modelProbes                                                                                 map[string]modelProbe
	refreshingRuntimes                                                                          map[string]bool
	RuntimesRefreshing                                                                          bool
	LastRuntimeSyncSeq                                                                          int64
	ActiveSessionUIKey                                                                          SessionUIKey
	SessionUI                                                                                   map[SessionUIKey]*SessionUIState
	emptySessionUI                                                                              *SessionUIState
	knownBridgeSessions                                                                         map[string]bool
	optimisticArchived                                                                          map[string]bool
	viewingArchivedSessionID                                                                    string
	cachedPaneHas                                                                               bool
	cachedPaneFeedRev, cachedPaneComposerRev                                                    uint64
	cachedSessionsSeq, cachedBoardSeq                                                           int64
	cachedPaneKey                                                                               SessionUIKey
	cachedPaneSessionID, cachedFeedSig                                                          string
	cachedPaneSnap                                                                              projectSessionPaneSnapshot
	cachedFeedEntries                                                                           []ChatFeedEntry
	composerCache                                                                               composerMemoCache
	LastSessionsSeq                                                                             int64
	StreamSessionID                                                                             string
	StreamCancel                                                                                context.CancelFunc
	StreamPollInterval                                                                          time.Duration
	TurnFacts                                                                                   map[SessionUIKey]SessionTurnFacts
	RepoIssues                                                                                  []protocol.Issue
	RepoNotes                                                                                   []protocol.Note
	AttachmentCache                                                                             map[string]*cachedAttachmentImage
	SlashCommands                                                                               []SessionSlashCommand
	SessionEvents                                                                               map[string][]protocol.SessionEvent
	SessionDerived                                                                              map[string]*sessionDerivedSnapshot
	SessionEventsStatus                                                                         map[string]state.AsyncStatus
	SessionHasMore                                                                              map[string]bool
	SessionLoadingEarlier                                                                       map[string]bool
	SessionOldestSeq                                                                            map[string]int64
	SessionChildSteps                                                                           map[string][]protocol.SessionChildStep
	SessionSwarms                                                                               map[string]*SessionSwarmState
	SessionCrews                                                                                map[string]*protocol.SessionCrewSnapshot
	CrewCollapsed                                                                               map[string]bool
	CrewExpandedSigs                                                                            map[string]*myui.Signal[string]
	CrewInspectMember                                                                           map[string]string
	CrewSteerMember                                                                             map[string]string
	ResolvedRequests                                                                            map[string]bool
	PromptInputs                                                                                map[chat.PromptSignalKey]*myui.Signal[string]
	PromptErrors                                                                                map[string]string
	ActivePromptIndex                                                                           int
	VerboseProcess                                                                              bool
	AutocompleteIdx                                                                             int
	AutocompleteDismissed, HistoryRecalled                                                      string
	InteractionChoices                                                                          map[string]map[string]bool
	ChatFollowTail                                                                              bool
	ChatScroll                                                                                  *myui.ScrollState
	ComposerFocusedSig                                                                          *myui.Signal[bool]
	lastFeedScrollSession                                                                       string
	RightPaneWidth, SidebarWidth, ChangesListWidth, FilesTreeWidth                              *myui.Signal[float32]
	ModelMenuSig, MachineMenuSig, ModeMenuSig, TelemetryOpenSig, QuotaOpenSig, FilesTreeVisible *myui.Signal[bool]
	SwarmBoardReversed                                                                          bool
	lastDictationActive                                                                         bool
	SwarmAgentFilter                                                                            string
	persistStore                                                                                workspace.Persistence
	persistInitTried, persistLoaded, persistScheduled, persistOwned                             bool
	persistSeq                                                                                  uint64
	savedLayoutsByPath                                                                          map[string]workspace.Layout
	savedActiveRepoPath                                                                         string
	ux                                                                                          projectsUXState
	chatUX                                                                                      *chatUXState
	repoSvc                                                                                     *workspace.RepoWatchService[repoDiskSnapshot]
	repoSvcShell                                                                                *state.App
	async                                                                                       *projectsAsyncBridge
}

// SessionSlashCommand describes one slash command candidate offered in the session composer.
type SessionSlashCommand struct {
	Name         string  `json:"name"`
	Description  *string `json:"description,omitempty"`
	ArgumentHint *string `json:"argumentHint,omitempty"`
}

type SessionSwarmRole string

const (
	SessionSwarmRoleCoordinator SessionSwarmRole = "coordinator"
	SessionSwarmRoleWorker      SessionSwarmRole = "worker"
)

type SessionSwarmMemberState string

const (
	SessionSwarmMemberStateWorking SessionSwarmMemberState = "working"
	SessionSwarmMemberStateWaiting SessionSwarmMemberState = "waiting"
	SessionSwarmMemberStateStopped SessionSwarmMemberState = "stopped"
	SessionSwarmMemberStateKilled  SessionSwarmMemberState = "killed"
)

type SessionSwarmMember struct {
	Name           string                  `json:"name"`
	ConversationId string                  `json:"conversationId"`
	Role           SessionSwarmRole        `json:"role"`
	State          SessionSwarmMemberState `json:"state"`
	WakeMode       *string                 `json:"wakeMode,omitempty"`
	WaitSince      *int64                  `json:"waitSince,omitempty"`
	Model          *string                 `json:"model,omitempty"`
	WorkspaceMode  *string                 `json:"workspaceMode,omitempty"`
	Workspace      *string                 `json:"workspace,omitempty"`
	DiffAdded      *int64                  `json:"diffAdded,omitempty"`
	DiffRemoved    *int64                  `json:"diffRemoved,omitempty"`
	Task           *string                 `json:"task,omitempty"`
}

type SessionSwarmThread struct {
	Id      string   `json:"id"`
	Title   string   `json:"title"`
	Goal    *string  `json:"goal,omitempty"`
	Members []string `json:"members"`
}

type SessionSwarmOverview struct {
	GoalTitle *string              `json:"goalTitle,omitempty"`
	GoalLine  *string              `json:"goalLine,omitempty"`
	Threads   []SessionSwarmThread `json:"threads"`
	Tasks     map[string]string    `json:"tasks"`
}

type SessionSwarmMessage struct {
	Seq   int64   `json:"seq"`
	Agent string  `json:"agent"`
	Text  string  `json:"text"`
	Time  string  `json:"time"`
	Kind  *string `json:"kind,omitempty"`
}

type SessionSwarmState struct {
	SwarmId       string                `json:"swarmId"`
	Title         *string               `json:"title,omitempty"`
	WorkingCount  int64                 `json:"workingCount"`
	ActiveCount   int64                 `json:"activeCount"`
	Members       []SessionSwarmMember  `json:"members"`
	Overview      *SessionSwarmOverview `json:"overview,omitempty"`
	Messages      []SessionSwarmMessage `json:"messages"`
	TotalMessages int64                 `json:"totalMessages"`
}

// TurnInFlightKind records the single in-flight local RPC mutation for a session (L1 client fact).
type TurnInFlightKind uint8

const (
	InFlightNone TurnInFlightKind = iota
	InFlightSending
	InFlightStopping
)

// SessionTurnFacts holds the L1 canonical facts for one session (single source of truth).
// No derived booleans are stored here; L2 states are purely computed via DeriveTurnState.
type SessionTurnFacts struct {
	// L1-A: Observed server facts
	EventWorking bool
	LiveActive   bool
	HasEvents    bool
	GatePending  bool

	// L1-B: Client intent facts
	InFlight       TurnInFlightKind
	InFlightPrompt *chat.QueuedPrompt
	InFlightOptID  string
	SteerTargetID  string
	Queue          []chat.QueuedPrompt
}

// BuildRepoEntry constructs a RepoEntry for a local repository directory and merges live sessions.
func BuildRepoEntry(name, repoPath string, branchHint *string, sessions []protocol.SessionView) *RepoEntry {
	return buildRepoEntryImpl(name, repoPath, branchHint, sessions)
}

// ChatComposer renders the persistent multi-line composer card + footer by assembling `gui/components/chat.Composer`.
func ChatComposer(p design.Palette, s *state.App, pg *Page) {
	chatComposerImpl(p, s, pg)
}

// ChatFeed renders the virtualized Agent conversation feed by assembling `gui/components/chat` rows.
func ChatFeed(p design.Palette, s *state.App, pg *Page) {
	chatFeedImpl(p, s, pg)
}

// MergeSessionToolResults merges separate persisted `tool/result` events back onto their matching
// `tool/call` events (populating Ok and Output without mutating the caller's slice) while preserving
// all events in order so duration, telemetry, and prompt helpers keep full fidelity.
func MergeSessionToolResults(events []protocol.SessionEvent) []protocol.SessionEvent {
	return mergeSessionToolResultsImpl(events)
}

// BuildChatFeedEntries projects raw SessionEvents into stable chronological ChatFeedEntries:
//   - Merges separate tool/result rows onto their matching tool/call and skips non-renderable bookkeeping events.
//   - Suppresses a redundant failed `run/end` row when the same turn already emitted `run/error`.
//   - Nested child tool calls (`ev.Under != nil`) render inside their parent ToolCallRow tree.
//   - Every top-level renderable step (user message, thinking, tool call, assistant message, notice)
//     stays a stable 1-for-1 row without dynamic expand/merge grouping oscillation.
func BuildChatFeedEntries(events []protocol.SessionEvent) []ChatFeedEntry {
	return buildChatFeedEntriesImpl(events)
}

// FormatToolNaturalSummary formats a single-line verb (`读`/`写`/`改`/`删`) + target path/summary for collapsed tool rows.
func FormatToolNaturalSummary(ev protocol.SessionEvent, pv chat.ToolPreviewData) (string, string) {
	return formatToolNaturalSummaryImpl(ev, pv)
}

// SuggestNextStepActions derives 1-2 contextual next-step pills from the trailing assistant turn.
func SuggestNextStepActions(entries []ChatFeedEntry, lastAssistant protocol.SessionEvent, repo *RepoEntry) []chat.NextStepSuggestion {
	return suggestNextStepActionsImpl(entries, lastAssistant, repo)
}

// SlashItems lists built-in chat commands first, deduplicating matching session commands.
func SlashItems(commands []SessionSlashCommand, query string) []chat.SlashItem {
	return slashItemsImpl(commands, query)
}

// BuildHashRefItems builds canonical `#N` issue and `[[note:id|title]]` note reference items.
func BuildHashRefItems(issues []protocol.Issue, notes []protocol.Note) []chat.HashRefItem {
	return buildHashRefItemsImpl(issues, notes)
}

// PartitionBatchPermissions separates safe non-destructive permissions from risky or plan approvals.
func PartitionBatchPermissions(reqs []protocol.SessionPermissionRequest) (safe, risky []protocol.SessionPermissionRequest) {
	return partitionBatchPermissionsImpl(reqs)
}

// CollectResolvedRequestIDs reconciles locally-resolved request IDs with persisted
// permission/resolved and interaction/resolved events in the session history.
func CollectResolvedRequestIDs(events []protocol.SessionEvent, local map[string]bool) map[string]bool {
	return collectResolvedRequestIDsImpl(events, local)
}

// ComputeDeniedToolSeqs identifies tool calls that failed due to user permission denial.
func ComputeDeniedToolSeqs(steps []protocol.SessionEvent) map[int64]bool {
	return computeDeniedToolSeqsImpl(steps)
}

// ComputeTurnDurations computes elapsed milliseconds from each user/message or run/start to llm/usage or run/end.
func ComputeTurnDurations(steps []protocol.SessionEvent) map[int64]int64 {
	return computeTurnDurationsImpl(steps)
}

// ComputeStepDurations computes elapsed milliseconds for each thinking/tool step using the next event timestamp in the same turn.
func ComputeStepDurations(steps []protocol.SessionEvent) map[int64]int64 {
	return computeStepDurationsImpl(steps)
}

// ExtractMentionedIssueNumbers extracts unique `#N` issue numbers newest-first from draft and conversation steps.
func ExtractMentionedIssueNumbers(steps []protocol.SessionEvent, draft string, limit int) []int64 {
	return extractMentionedIssueNumbersImpl(steps, draft, limit)
}

// ExtractChatTodos extracts the latest task checklist from `update_steps` or `TodoWrite` tool calls.
func ExtractChatTodos(steps []protocol.SessionEvent) *chat.TodoChecklist {
	return extractChatTodosImpl(steps)
}

// ExtractHudSubagents projects subagent tool calls from session events (newest first).
func ExtractHudSubagents(steps []protocol.SessionEvent, working bool) []chat.HudSubagentItem {
	return extractHudSubagentsImpl(steps, working)
}

// ExtractHudEditedFiles deduplicates and accumulates edited file stats across session tool calls.
func ExtractHudEditedFiles(steps []protocol.SessionEvent) []chat.HudEditedFileItem {
	return extractHudEditedFilesImpl(steps)
}

// ResolveHudIssues orders bound session issues before mentioned issue numbers.
func ResolveHudIssues(issues []protocol.Issue, sessionID string, mentionedNumbers []int64, limit int) []chat.HudIssueItem {
	return resolveHudIssuesImpl(issues, sessionID, mentionedNumbers, limit)
}

// SummarizeTaskHud computes aggregate counters for FloatingTaskHud.
func SummarizeTaskHud(
	todos *chat.TodoChecklist,
	subagents []chat.HudSubagentItem,
	swarm *SessionSwarmState,
	issues []chat.HudIssueItem,
	editedFiles []chat.HudEditedFileItem,
	pendingCount int,
	working bool,
) chat.TaskHudSummary {
	return summarizeTaskHudImpl(todos, subagents, swarm, issues, editedFiles, pendingCount, working)
}

// ComputeChatTelemetry aggregates llm/usage token telemetry from session events.
func ComputeChatTelemetry(steps []protocol.SessionEvent, defaultWindow int64) chat.TelemetrySummary {
	return computeChatTelemetryImpl(steps, defaultWindow)
}

// BuildToolPreview classifies a `tool/call` SessionEvent into a parameter-aware chat.ToolPreviewData.
func BuildToolPreview(ev protocol.SessionEvent) chat.ToolPreviewData {
	return buildToolPreviewImpl(ev)
}

// ExtractChatTurns collects user-message anchors across feed entries for TurnNavigator.
func ExtractChatTurns(entries []ChatFeedEntry) []chat.TurnAnchor {
	return extractChatTurnsImpl(entries)
}

// SummarizeActiveWork produces a live status label describing the currently executing tool call or thinking step.
func SummarizeActiveWork(events []protocol.SessionEvent, nowMs int64) string {
	return summarizeActiveWorkImpl(events, nowMs)
}

// PickPreferredRuntime selects the active runtime for /projects ChatPane.
// Harness priority order: #1 Antigravity -> #2 Pi -> other available runtimes.
func PickPreferredRuntime(runtimes []protocol.RuntimeInfo, current string, userPicked bool) (runtimeID, defaultModel string) {
	return pickPreferredRuntimeImpl(runtimes, current, userPicked)
}

// NewDomainSignals allocates all domain and atomic signals with initial layout defaults.
func NewDomainSignals(sidebarVisible, rightPaneOpen bool, activeRightTab string) *DomainSignals {
	return newDomainSignalsImpl(sidebarVisible, rightPaneOpen, activeRightTab)
}

// ComputeRightHubFingerprint computes a strictly comparable RightHub fingerprint.
func ComputeRightHubFingerprint(in RightHubFingerprintInput) RightHubFingerprint {
	return computeRightHubFingerprintImpl(in)
}

// RenderLayout mounts the persistent 3-pane Projects layout via gui/design.ThreePane.
func RenderLayout(p design.Palette, props LayoutProps) {
	renderLayoutImpl(p, props)
}

// New initializes a standalone Projects + Chat workspace Page with Papertrails defaults.
func New() *Page {
	return newImpl()
}
