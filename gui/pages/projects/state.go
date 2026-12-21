package projects

import (
	"context"
	"fmt"
	"maps"
	"math"
	"strings"
	"sync"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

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

func (f RightOpenFile) ImageKey() ImageSourceKey {
	if f.AttachmentID != "" {
		return AttachmentImageKey(f.AttachmentID)
	}
	return FileImageKey(f.Path)
}

// RightTerminalTab represents one live terminal tab inside the right Terminal pane.
type RightTerminalTab struct {
	TermID string
	Title  string
}

// WorktreeItem represents a Git worktree discovered on disk for a repository.
type WorktreeItem struct {
	Path         string
	ResolvedPath string
	Branch       string
	Main         bool
	Changed      int
	Ahead        int
	Behind       int
}

// GitChange represents one staged, unstaged, or untracked working-tree change.
type GitChange struct {
	Path    string
	Status  string // "M" | "A" | "D"
	Added   int
	Removed int
	Staged  bool
}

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
	Tree               []widgets.TreeItemNode
	TreeLoadedDirs     map[string]bool
	TreeLoaded         bool
	GitLoaded          bool
	LastSettledEditSeq int64
}

type sessionPollerEntry struct {
	gen    uint64
	cancel context.CancelFunc
}

type cachedAttachmentImage struct {
	Name   string
	Mime   string
	Size   int64
	IsDoc  bool
	Raw    []byte
	Source myui.ImageSource
}

// SessionUIState stores per-session layout, composer, and right-hub state so switching
// sessions preserves each session's workspace context independently.
type SessionUIState struct {
	LayoutInitialized    bool
	RightPaneOpen        bool
	ActiveRightTab       RightHubTab
	RightPaneWidth       float32
	DiffMode             widgets.DiffMode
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
type Page struct {
	mu sync.Mutex

	// Cross-page callbacks wired by Workbench (never import sibling gui/pages/*).
	OnSelectSession        func(sessionID string)
	OnOpenShareCard        func(s *shell.Shell, req ShareCardRequest)
	OnOpenImageLightbox    func(s *shell.Shell, filePath, title string)
	OnOpenMarkdownLink     func(s *shell.Shell, url string)
	HasConfiguredProvider  func(s *shell.Shell) bool
	RenderNoProviderBanner func(s *shell.Shell, p design.Palette)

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
	SidebarVisible        bool
	RightPaneOpen         bool
	ActiveRightTab        RightHubTab
	SessionMenuOpenID     string
	Repos                 []*RepoEntry
	ActiveRepoID          string
	ExpandedRepos         map[string]bool
	ExpandedTreeDirs      map[string]bool
	OpenFiles             []RightOpenFile
	ActiveOpenFile        string
	imagePreviewCache     map[ImageSourceKey]*rightImageCacheEntry
	imageZoom             map[ImageSourceKey]float32
	RightTerminals        []RightTerminalTab
	ActiveRightTermID     string
	NextTabSeq            int

	DiffMode                                                                                    widgets.DiffMode
	SelectedDiffPath                                                                            string
	SelectedDiffStaged                                                                          bool
	DiffOldText                                                                                 string
	DiffNewText                                                                                 string
	SelectedCommitHash                                                                          string
	SelectedCommitDiff                                                                          string
	BranchNotice                                                                                string
	SelectedFilePath                                                                            string
	SelectedFileContent                                                                         string
	SelectedFileLang                                                                            string
	SelectedFileError                                                                           string
	PTYs                                                                                        map[string]*shell.PTYHandle
	PTYSpawning                                                                                 map[string]bool
	CommitNotice                                                                                string
	PRNotice                                                                                    string
	MountError                                                                                  string
	SessionStatusNotice                                                                         string
	SyncedRepoKeys                                                                              string
	RPCBootstrapped                                                                             bool
	Agents                                                                                      []protocol.Agent
	Runtimes                                                                                    []protocol.RuntimeInfo
	modelProbes                                                                                 map[string]modelProbe
	RuntimesRefreshing                                                                          bool
	LastRuntimeSyncSeq                                                                          int64
	ActiveRuntime                                                                               string
	UserPickedRuntime                                                                           bool
	ActiveAgentID                                                                               string
	ActiveModel                                                                                 string
	ActiveEffort                                                                                string
	ActiveMachineID                                                                             string
	ActivePermissionMode                                                                        protocol.SessionPermissionMode
	DisableUserQuestions                                                                        bool
	ActiveSessionUIKey                                                                          SessionUIKey
	SessionUI                                                                                   map[SessionUIKey]*SessionUIState
	knownBridgeSessions                                                                         map[string]bool
	optimisticArchived                                                                          map[string]bool
	viewingArchivedSessionID                                                                    string
	cachedPaneHas                                                                               bool
	cachedPaneFeedRev, cachedPaneComposerRev, cachedShellRev                                    uint64
	cachedPaneKey                                                                               SessionUIKey
	cachedPaneSessionID, cachedFeedSig                                                          string
	cachedPaneSnap                                                                              projectSessionPaneSnapshot
	cachedFeedEntries                                                                           []ChatFeedEntry
	composerCache                                                                               composerMemoCache
	LastSessionsSeq                                                                             int64
	StreamTasks                                                                                 *kitcore.TaskGroup
	StreamPollers                                                                               map[string]*sessionPollerEntry
	StreamPollerGen                                                                             uint64
	StreamPollInterval                                                                          time.Duration
	TurnFacts                                                                                   map[SessionUIKey]SessionTurnFacts
	RepoIssues                                                                                  []protocol.Issue
	RepoNotes                                                                                   []protocol.Note
	PendingAttachments, PendingAttachNames                                                      []string
	AttachmentCache                                                                             map[string]*cachedAttachmentImage
	SlashCommands                                                                               []SessionSlashCommand
	SessionEvents                                                                               map[string][]protocol.SessionEvent
	SessionDerived                                                                              map[string]*sessionDerivedSnapshot
	SessionEventsLoaded                                                                         map[string]bool
	SessionEventsLoading                                                                        map[string]bool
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
	ActiveChildConvID                                                                           string
	ResolvedRequests                                                                            map[string]bool
	PromptInputs                                                                                map[chat.PromptSignalKey]*myui.Signal[string]
	PromptErrors                                                                                map[string]string
	ActivePromptIndex                                                                           int
	CopiedKeys                                                                                  map[string]bool
	EditingSeq                                                                                  int64
	EditingPreview                                                                              string
	VerboseProcess                                                                              bool
	AutocompleteIdx                                                                             int
	AutocompleteDismissed, HistoryRecalled, HistorySavedDraft                                   string
	DraftBySessionID                                                                            map[RepoSessionKey]string
	lastDraftSessionKey                                                                         RepoSessionKey
	HistoryIdx                                                                                  int
	ChatExpandedKeys                                                                            map[string]bool
	InteractionChoices                                                                          map[string]map[string]bool
	ChatFollowTail                                                                              bool
	ChatScroll                                                                                  *myui.ScrollState
	ComposerFocusedSig                                                                          *myui.Signal[bool]
	lastFeedScrollSession                                                                       string
	RightPaneWidth, SidebarWidth, ChangesListWidth, FilesTreeWidth                              *myui.Signal[float32]
	ModelMenuSig, MachineMenuSig, ModeMenuSig, TelemetryOpenSig, QuotaOpenSig, FilesTreeVisible *myui.Signal[bool]
	sessionSwitcher                                                                             *SessionSwitcherState
	TaskHudOpen, TaskHudPinned, SwarmOpen, SwarmBoardReversed, VoiceRecording                   bool
	SwarmTab, SwarmSelectedMember, SwarmAgentFilter                                             string
	pendingRightPaneWidth                                                                       float32
	persistStore                                                                                *workspace.Store
	persistInitTried, persistLoaded, persistScheduled, persistOwned                             bool
	persistSeq                                                                                  uint64
	savedLayoutsByPath                                                                          map[string]workspace.Layout
	savedActiveRepoPath                                                                         string
	ux                                                                                          projectsUXState
	chatUX                                                                                      *chatUXState
	repoSvc                                                                                     *workspace.RepoWatchService[repoDiskSnapshot]
	repoSvcShell                                                                                *shell.Shell
}

// rightHubNeedsDiskLocked reports whether the right-hand workspace hub is currently
// displaying a disk or Git tab that requires local filesystem / git inspection.
func (pg *Page) rightHubNeedsDiskLocked() bool {
	if !pg.RightPaneOpen {
		return false
	}
	tab := pg.ActiveRightTab
	if tab == "" {
		tab = RightTabFiles
	}
	switch tab {
	case RightTabFiles, RightTabChanges, RightTabBranches, RightTabCommits:
		return true
	default:
		return false
	}
}

// New initializes a standalone Projects + Chat workspace Page with Papertrails defaults.
func New() *Page {
	pg := &Page{
		rev:                   myui.NewSignal(uint64(0)),
		MountPathInput:        myui.NewSignal(""),
		NewProjectNameInput:   myui.NewSignal(""),
		CommitMsg:             myui.NewSignal(""),
		NewBranchInput:        myui.NewSignal(""),
		ChatDraft:             myui.NewSignal(""),
		transfer:              myui.NewSignal(draftTransfer{}),
		InteractionReplyInput: myui.NewSignal(""),
		PlanRevisionInput:     myui.NewSignal(""),
		SwarmBoardQuery:       myui.NewSignal(""),
		ModelSearch:           myui.NewSignal(""),
		FileFilter:            myui.NewSignal(""),
		SelectedFileID:        myui.NewSignal(""),
		SidebarVisible:        true,
		RightPaneOpen:         false,
		SidebarWidth:          myui.NewSignal[float32](256),
		RightPaneWidth:        myui.NewSignal[float32](376),
		ChangesListWidth:      myui.NewSignal[float32](240),
		FilesTreeWidth:        myui.NewSignal[float32](220),
		FilesTreeVisible:      myui.NewSignal(true),
		ModelMenuSig:          myui.NewSignal(false),
		MachineMenuSig:        myui.NewSignal(false),
		ModeMenuSig:           myui.NewSignal(false),
		TelemetryOpenSig:      myui.NewSignal(false),
		QuotaOpenSig:          myui.NewSignal(false),
		ActiveRightTab:        RightTabFiles,
		ExpandedRepos:         make(map[string]bool),
		ExpandedTreeDirs:      make(map[string]bool),
		NextTabSeq:            1,

		DiffMode:              widgets.DiffUnified,
		PTYs:                  make(map[string]*shell.PTYHandle),
		PTYSpawning:           make(map[string]bool),
		ActiveRuntime:         "antigravity",
		ActiveModel:           "",
		ActiveEffort:          "medium",
		ActiveMachineID:       protocol.LocalMachineId,
		ActivePermissionMode:  defaultPermissionModeForRuntime("antigravity"),
		SessionUI:             make(map[SessionUIKey]*SessionUIState),
		knownBridgeSessions:   make(map[string]bool),
		optimisticArchived:    make(map[string]bool),
		StreamTasks:           kitcore.NewTaskGroup(context.Background()),
		StreamPollInterval:    200 * time.Millisecond,
		TurnFacts:             make(map[SessionUIKey]SessionTurnFacts),
		SessionEvents:         make(map[string][]protocol.SessionEvent),
		SessionDerived:        make(map[string]*sessionDerivedSnapshot),
		SessionEventsLoaded:   make(map[string]bool),
		SessionEventsLoading:  make(map[string]bool),
		SessionHasMore:        make(map[string]bool),
		SessionLoadingEarlier: make(map[string]bool),
		SessionOldestSeq:      make(map[string]int64),
		SessionChildSteps:     make(map[string][]protocol.SessionChildStep),
		SessionSwarms:         make(map[string]*SessionSwarmState),
		SessionCrews:          make(map[string]*protocol.SessionCrewSnapshot),
		CrewCollapsed:         make(map[string]bool),
		CrewExpandedSigs:      make(map[string]*myui.Signal[string]),
		CrewInspectMember:     make(map[string]string),
		CrewSteerMember:       make(map[string]string),
		AttachmentCache:       make(map[string]*cachedAttachmentImage),
		ResolvedRequests:      make(map[string]bool),
		PromptInputs:          make(map[chat.PromptSignalKey]*myui.Signal[string]),
		PromptErrors:          make(map[string]string),
		CopiedKeys:            make(map[string]bool),
		ChatExpandedKeys:      make(map[string]bool),
		DraftBySessionID:      make(map[RepoSessionKey]string),
		InteractionChoices:    make(map[string]map[string]bool),
		ChatFollowTail:        true,
		ChatScroll:            myui.NewScrollState(),
		ComposerFocusedSig:    myui.NewSignal(false),
		SwarmTab:              "overview",
		chatUX:                newChatUXState(),
	}
	pg.initDomainSignals()
	return pg
}

// ── Internal Core Helpers ────────────────────────────────────────────────────

func (pg *Page) markViewDirty(s *shell.Shell) {
	pg.bumpDomains(s, DomainAll)
}

func (pg *Page) activeSessionTarget() (*RepoEntry, string) {
	pg.mu.Lock()
	defer pg.mu.Unlock()
	repo := pg.activeRepoLocked()
	var sid string
	if repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
	}
	return repo, sid
}

func (pg *Page) ensureSessionUIMapLocked() {
	if pg.SessionUI == nil {
		pg.SessionUI = make(map[SessionUIKey]*SessionUIState)
	}
}

func (pg *Page) notifySelectSession(sid string) {
	if pg != nil && pg.OnSelectSession != nil {
		pg.OnSelectSession(sid)
	}
}

func (pg *Page) sessionKeyForRepoSessionLocked(repo *RepoEntry, sid string) SessionUIKey {
	if sid != "" {
		return SessionKey(sid)
	}
	if repo == nil {
		return SessionUIKey{}
	}
	if sw := repo.Layout.ActiveSessionPtr(); sw != nil && sw.Key() != "" {
		return RepoDraftKey(repo.ID, sw.Key())
	}
	return RepoRootKey(repo.ID)
}

func (pg *Page) activeSessionKeyLocked() SessionUIKey {
	repo := pg.activeRepoLocked()
	var sid string
	if repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
	}
	return pg.sessionKeyForRepoSessionLocked(repo, sid)
}

func (pg *Page) repoForSessionLocked(sessionID string) *RepoEntry {
	if sessionID != "" {
		for _, r := range pg.Repos {
			if _, ok := r.Layout.FindChatBySessionID(sessionID); ok {
				return r
			}
		}
	}
	return pg.activeRepoLocked()
}

func (pg *Page) activeRepoLocked() *RepoEntry {
	for _, r := range pg.Repos {
		if r.ID == pg.ActiveRepoID {
			return r
		}
	}
	if len(pg.Repos) > 0 {
		pg.ActiveRepoID = pg.Repos[0].ID
		return pg.Repos[0]
	}
	return nil
}

func cloneBoolMap(src map[string]bool) map[string]bool {
	out := make(map[string]bool, len(src))
	maps.Copy(out, src)
	return out
}

func (pg *Page) jumpChatFeedToLatest() {
	pg.mu.Lock()
	pg.ChatFollowTail = true
	pg.mu.Unlock()
	scrollChatListToEnd(pg)
	if pg.ChatScroll != nil {
		pg.ChatScroll.ScrollTo(0, math.MaxFloat32)
	}
}

func (pg *Page) ensureTasksLocked() *kitcore.TaskGroup {
	if pg.StreamTasks == nil {
		pg.StreamTasks = kitcore.NewTaskGroup(context.Background())
	}
	return pg.StreamTasks
}

// wakeFromBackground safely triggers a projects UI rebuild from any non-UI goroutine
// without mutating MyGo reactive signals off the UI thread.
func (pg *Page) wakeFromBackground(s *shell.Shell) {
	pg.wakeDomainsFromBackground(s, DomainAll)
}

func serverCallTimeout() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 2*time.Second)
}

func (pg *Page) ensurePTYLocked(s *shell.Shell, termID, cwd string, pal design.TerminalPalette) *shell.PTYHandle {
	if h, ok := pg.PTYs[termID]; ok && h != nil {
		h.SetTheme(pal)
		return h
	}
	if !platform.IsAppRunning() {
		h, _ := shell.SpawnTerminal(cwd, pal, func() {
			if s != nil {
				s.WakeFromBackground()
			}
		})
		pg.PTYs[termID] = h
		return h
	}
	if pg.PTYSpawning == nil {
		pg.PTYSpawning = make(map[string]bool)
	}
	if pg.PTYSpawning[termID] {
		return nil
	}
	pg.PTYSpawning[termID] = true
	tg := pg.ensureTasksLocked()
	tg.Go("projects-pty-"+termID, func(_ context.Context) {
		h, _ := shell.SpawnTerminal(cwd, pal, func() {
			if s != nil {
				s.WakeFromBackground()
			}
		})
		pg.mu.Lock()
		delete(pg.PTYSpawning, termID)
		pg.PTYs[termID] = h
		pg.mu.Unlock()
		pg.wakeFromBackground(s)
	})
	return nil
}

func (pg *Page) closePTYLocked(termID string) {
	if h, ok := pg.PTYs[termID]; ok {
		delete(pg.PTYs, termID)
		if h != nil {
			h.Close()
		}
	}
}

func sanitizeProjectSlug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "repo"
	}
	return out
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

// RenderLayout mounts the persistent 3-pane Projects layout via gui/design.ThreePane.
func RenderLayout(p design.Palette, props LayoutProps) {
	design.ThreePane(p, design.ThreePaneProps{
		RootLabel:         "projects-view",
		SidebarSplitLabel: "projects-sidebar-split",
		RightSplitLabel:   "projects-right-split",
		SidebarVisible:    props.SidebarVisible,
		RightPaneVisible:  props.RightPaneVisible,
		SidebarWidth:      props.SidebarWidth,
		RightPaneWidth:    props.RightPaneWidth,
		MainMinW:          490,
		SidebarMinW:       180,
		SidebarMaxW:       420,
		SidebarResetW:     256,
		RightMinW:         260,
		RightMaxW:         1200,
		RightResetW:       376,
		RenderSidebar:     props.RenderSidebar,
		RenderMainStage:   props.RenderMainStage,
		RenderRightPane:   props.RenderRightPane,
	})
}

func (pg *Page) initDomainSignals() {
	pg.domains = NewDomainSignals(pg.SidebarVisible, pg.RightPaneOpen, string(pg.ActiveRightTab))
	pg.MountOpenSig = myui.NewSignal(false)
	pg.ArchivedExpandedSig = myui.NewSignal(false)
}

func (pg *Page) activeSelectionKeyLocked() string {
	repo := pg.activeRepoLocked()
	if repo == nil {
		return ""
	}
	sessions := repo.Layout.Sessions
	activeIdx := repo.Layout.ActiveSession
	if activeIdx < 0 || activeIdx >= len(sessions) {
		return ""
	}
	sw := sessions[activeIdx]
	if k := sw.Key(); k != "" {
		return k
	}
	return fmt.Sprintf("%s-%d", repo.ID, activeIdx)
}

func (pg *Page) rightHubFingerprintLocked() RightHubFingerprint {
	openPaths := make([]string, len(pg.OpenFiles))
	for i, f := range pg.OpenFiles {
		openPaths[i] = f.Path
	}
	termIDs := make([]string, len(pg.RightTerminals))
	for i, t := range pg.RightTerminals {
		termIDs[i] = t.TermID
	}
	var activeWT, trajSess string
	if repo := pg.activeRepoLocked(); repo != nil {
		activeWT = repo.ActiveWorktree
		if pg.ActiveRightTab == RightTabTrajectory {
			if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
				trajSess = sw.SessionID()
			}
		}
	}
	return ComputeRightHubFingerprint(RightHubFingerprintInput{
		ActiveRepoID:       pg.ActiveRepoID,
		ActiveWorktree:     activeWT,
		RightPaneOpen:      pg.RightPaneOpen,
		ActiveRightTab:     string(pg.ActiveRightTab),
		ActiveOpenFile:     pg.ActiveOpenFile,
		OpenFilePaths:      openPaths,
		ActiveRightTermID:  pg.ActiveRightTermID,
		RightTermIDs:       termIDs,
		SelectedDiffPath:   pg.SelectedDiffPath,
		SelectedDiffStaged: pg.SelectedDiffStaged,
		SelectedFilePath:   pg.SelectedFilePath,
		SelectedCommitHash: pg.SelectedCommitHash,
		DiffMode:           pg.DiffMode,
		TrajectorySession:  trajSess,
	})
}

func (pg *Page) applyAtomicSignals(
	activeSelKey, menuOpenID string,
	sidebarVis, rightOpen bool,
	rightTab RightHubTab,
) {
	if pg.domains != nil {
		pg.domains.ApplyAtomic(activeSelKey, menuOpenID, sidebarVis, rightOpen, string(rightTab))
	}
}

func (pg *Page) syncAtomicSignals() {
	pg.mu.Lock()
	activeSelKey := pg.activeSelectionKeyLocked()
	menuOpenID := pg.SessionMenuOpenID
	sidebarVis := pg.SidebarVisible
	rightOpen := pg.RightPaneOpen
	rightTab := pg.ActiveRightTab
	pg.mu.Unlock()
	pg.applyAtomicSignals(activeSelKey, menuOpenID, sidebarVis, rightOpen, rightTab)
}

func (pg *Page) bumpDomains(s *shell.Shell, mask DomainMask) {
	pg.syncAtomicSignals()
	pg.syncComposerMenuSignals(s)
	if pg.domains != nil {
		pg.domains.MarkDirty(mask)
	}
	s.BumpLocal(pg.rev)
}

func (pg *Page) wakeDomainsFromBackground(s *shell.Shell, mask DomainMask) {
	if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
		s.Host.Update(func() {
			pg.bumpDomains(s, mask)
		})
	}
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

// NewDomainSignals allocates all domain and atomic signals with initial layout defaults.
func NewDomainSignals(sidebarVisible, rightPaneOpen bool, activeRightTab string) *DomainSignals {
	return &DomainSignals{
		NavRev:          myui.NewSignal(uint64(0)),
		FeedRev:         myui.NewSignal(uint64(0)),
		ComposerRev:     myui.NewSignal(uint64(0)),
		RightHubRev:     myui.NewSignal(uint64(0)),
		ActiveSession:   myui.NewSignal(""),
		SessionMenuOpen: myui.NewSignal(""),
		SidebarVisible:  myui.NewSignal(sidebarVisible),
		RightPaneOpen:   myui.NewSignal(rightPaneOpen),
		ActiveRightTab:  myui.NewSignal(activeRightTab),
	}
}

// ApplyAtomic updates only the atomic selection/layout signals whose values changed.
func (d *DomainSignals) ApplyAtomic(activeSelKey, menuOpenID string, sidebarVis, rightOpen bool, rightTab string) {
	if d == nil {
		return
	}
	if d.ActiveSession != nil && d.ActiveSession.Peek() != activeSelKey {
		d.ActiveSession.Set(activeSelKey)
	}
	if d.SessionMenuOpen != nil && d.SessionMenuOpen.Peek() != menuOpenID {
		d.SessionMenuOpen.Set(menuOpenID)
	}
	if d.SidebarVisible != nil && d.SidebarVisible.Peek() != sidebarVis {
		d.SidebarVisible.Set(sidebarVis)
	}
	if d.RightPaneOpen != nil && d.RightPaneOpen.Peek() != rightOpen {
		d.RightPaneOpen.Set(rightOpen)
	}
	if d.ActiveRightTab != nil && d.ActiveRightTab.Peek() != rightTab {
		d.ActiveRightTab.Set(rightTab)
	}
}

// Bump increments only the domain revision signals enabled in mask.
func (d *DomainSignals) MarkDirty(mask DomainMask) {
	if d == nil {
		return
	}
	if mask&DomainNav != 0 && d.NavRev != nil {
		d.NavRev.Update(func(v uint64) uint64 { return v + 1 })
	}
	if mask&DomainFeed != 0 && d.FeedRev != nil {
		d.FeedRev.Update(func(v uint64) uint64 { return v + 1 })
	}
	if mask&DomainComposer != 0 && d.ComposerRev != nil {
		d.ComposerRev.Update(func(v uint64) uint64 { return v + 1 })
	}
	if mask&DomainRightHub != 0 && d.RightHubRev != nil {
		d.RightHubRev.Update(func(v uint64) uint64 { return v + 1 })
	}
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
	DiffMode           widgets.DiffMode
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
	DiffMode           widgets.DiffMode
	TrajectorySession  string
}

// ComputeRightHubFingerprint computes a strictly comparable RightHub fingerprint.
func ComputeRightHubFingerprint(in RightHubFingerprintInput) RightHubFingerprint {
	var openSig uint64 = 14695981039346656037
	for _, fp := range in.OpenFilePaths {
		openSig = fnvMixStr(openSig, fp)
	}
	var termSig uint64 = 14695981039346656037
	for _, tid := range in.RightTermIDs {
		termSig = fnvMixStr(termSig, tid)
	}
	return RightHubFingerprint{
		ActiveRepoID:       in.ActiveRepoID,
		ActiveWorktree:     in.ActiveWorktree,
		RightPaneOpen:      in.RightPaneOpen,
		ActiveRightTab:     in.ActiveRightTab,
		ActiveOpenFile:     in.ActiveOpenFile,
		OpenFilesSig:       openSig,
		ActiveRightTermID:  in.ActiveRightTermID,
		RightTermsSig:      termSig,
		SelectedDiffPath:   in.SelectedDiffPath,
		SelectedDiffStaged: in.SelectedDiffStaged,
		SelectedFilePath:   in.SelectedFilePath,
		SelectedCommitHash: in.SelectedCommitHash,
		DiffMode:           in.DiffMode,
		TrajectorySession:  in.TrajectorySession,
	}
}

func fnvMixStr(h uint64, s string) uint64 {
	h ^= uint64(len(s))
	h *= 1099511628211
	for i := range len(s) {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	return h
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

func FileImageKey(path string) ImageSourceKey {
	return ImageSourceKey{Kind: ImageSourceFile, Path: strings.TrimSpace(path)}
}

func AttachmentImageKey(attachmentID string) ImageSourceKey {
	return ImageSourceKey{Kind: ImageSourceAttachment, AttachmentID: strings.TrimSpace(attachmentID)}
}

func (k ImageSourceKey) IsAttachment() bool {
	return k.Kind == ImageSourceAttachment && k.AttachmentID != ""
}

func (k ImageSourceKey) TabID() string {
	if k.IsAttachment() {
		return "attachment:" + k.AttachmentID
	}
	return k.Path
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

func DefaultSessionKey() SessionUIKey {
	return SessionUIKey{Kind: SessionKeyDefault, ID: "default"}
}

func SessionKey(sessionID string) SessionUIKey {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return SessionUIKey{}
	}
	return SessionUIKey{Kind: SessionKeyLive, ID: sid}
}

func RepoDraftKey(repoID, draftKey string) SessionUIKey {
	rid := strings.TrimSpace(repoID)
	dk := strings.TrimSpace(draftKey)
	if rid == "" {
		return SessionUIKey{}
	}
	if dk == "" {
		return SessionUIKey{Kind: SessionKeyRepoRoot, ID: rid}
	}
	return SessionUIKey{Kind: SessionKeyRepoDraft, ID: rid, Draft: dk}
}

func RepoRootKey(repoID string) SessionUIKey {
	rid := strings.TrimSpace(repoID)
	if rid == "" {
		return SessionUIKey{}
	}
	return SessionUIKey{Kind: SessionKeyRepoRoot, ID: rid}
}

func ParseSessionUIKey(raw string) SessionUIKey {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return SessionUIKey{}
	}
	if trimmed == "default" || trimmed == "active" {
		return DefaultSessionKey()
	}
	if sid, ok := strings.CutPrefix(trimmed, "sess:"); ok {
		return SessionKey(sid)
	}
	if rest, ok := strings.CutPrefix(trimmed, "repo:"); ok {
		if repoID, draftKey, hasDraft := strings.Cut(rest, ":draft:"); hasDraft {
			return RepoDraftKey(repoID, draftKey)
		}
		return RepoRootKey(rest)
	}
	return SessionKey(trimmed)
}

func (k SessionUIKey) IsEmpty() bool {
	return k.Kind == SessionKeyEmpty || k.ID == ""
}

func (k SessionUIKey) IsSession() bool {
	return k.Kind == SessionKeyLive && k.ID != ""
}

func (k SessionUIKey) SessionID() (string, bool) {
	if k.IsSession() {
		return k.ID, true
	}
	return "", false
}

func (k SessionUIKey) String() string {
	switch k.Kind {
	case SessionKeyLive:
		return "sess:" + k.ID
	case SessionKeyRepoDraft:
		return "repo:" + k.ID + ":draft:" + k.Draft
	case SessionKeyRepoRoot:
		return "repo:" + k.ID
	case SessionKeyDefault:
		return "default"
	default:
		return ""
	}
}

func (k SessionUIKey) MarshalText() ([]byte, error) {
	return []byte(k.String()), nil
}

func (k *SessionUIKey) UnmarshalText(text []byte) error {
	*k = ParseSessionUIKey(string(text))
	return nil
}

// RepoSessionKey is a comparable value-object key for per-(repo, session) draft and prompt-history maps.
type RepoSessionKey struct {
	RepoID    string
	SessionID string
}

func sessionDraftKey(repo *RepoEntry, sessionID string) RepoSessionKey {
	repoID := ""
	if repo != nil {
		repoID = repo.ID
	}
	return RepoSessionKey{RepoID: repoID, SessionID: sessionID}
}
