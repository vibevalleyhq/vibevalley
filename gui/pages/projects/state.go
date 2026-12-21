// Package projects implements the desktop Projects & Agent Chat workspace page
// (left repository/session sidebar, virtualized agent chat feed, multi-line composer
// with /@/# autocomplete and Task HUD, Swarm inspector, and right-hand Files/Git/Terminal/Trajectory hub).
package projects

import (
	"context"
	"maps"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/state"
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
	Tree               []design.TreeItemNode
	TreeLoadedDirs     map[string]bool
	TreeLoaded         bool
	GitLoaded          bool
	LastSettledEditSeq int64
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

	// Cross-page callbacks wired by Workbench (never import sibling gui/pages/*).
	OnSelectSession        func(sessionID string)
	OnOpenShareCard        func(s *state.App, req ShareCardRequest)
	OnOpenImageLightbox    func(s *state.App, filePath, title string)
	OnOpenMarkdownLink     func(s *state.App, url string)
	HasConfiguredProvider  func(s *state.App) bool
	RenderNoProviderBanner func(s *state.App, p design.Palette)

	rev                   *myui.Signal[uint64]
	domains               *DomainSignals
	pickingFolder         bool
	MountOpenSig          *myui.Signal[bool]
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

	DiffMode                                                                                    design.DiffMode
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
	modelProbes                                                                                 map[string]modelProbe
	refreshingRuntimes                                                                          map[string]bool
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
	cachedPaneHas                                                                               bool
	cachedPaneFeedRev, cachedPaneComposerRev, cachedShellRev                                    uint64
	cachedPaneKey                                                                               SessionUIKey
	cachedPaneSessionID, cachedFeedSig                                                          string
	cachedPaneSnap                                                                              projectSessionPaneSnapshot
	cachedFeedEntries                                                                           []ChatFeedEntry
	composerCache                                                                               composerMemoCache
	LastSessionsSeq                                                                             int64
	StreamTasks                                                                                 *kitcore.TaskGroup
	StreamSessionID                                                                             string
	StreamCancel                                                                                context.CancelFunc
	streamEnded                                                                                 *atomic.Bool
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
	lastFeedScrollSession, lastFeedScrollSig                                                    string
	RightPaneWidth, SidebarWidth, ChangesListWidth, FilesTreeWidth                              *myui.Signal[float32]
	ModelMenuSig, MachineMenuSig, ModeMenuSig, TelemetryOpenSig, QuotaOpenSig, FilesTreeVisible *myui.Signal[bool]
	TaskHudOpen, TaskHudPinned, SwarmOpen, SwarmBoardReversed, VoiceRecording                   bool
	SwarmTab, SwarmSelectedMember, SwarmAgentFilter                                             string
	pendingRightPaneWidth                                                                       float32
	persistStore                                                                                workspace.Persistence
	persistInitTried, persistLoaded, persistScheduled, persistOwned                             bool
	persistSeq                                                                                  uint64
	savedLayoutsByPath                                                                          map[string]workspace.Layout
	savedActiveRepoPath                                                                         string
	ux                                                                                          projectsUXState
	chatUX                                                                                      *chatUXState
	repoSvc                                                                                     *workspace.RepoWatchService[repoDiskSnapshot]
	repoSvcShell                                                                                *state.App
	repoSvcShellAtom                                                                            atomic.Pointer[state.App]
	expandedDirsByDir                                                                           sync.Map
	pendingPolledEvents                                                                         sync.Map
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
		answers:               rich.NewStreamDocEngineCache(256),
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

		DiffMode:              design.DiffUnified,
		PTYs:                  make(map[string]*workspace.PTYHandle),
		PTYSpawning:           make(map[string]bool),
		ActiveRuntime:         "antigravity",
		ActiveModel:           "",
		ActiveEffort:          "medium",
		ActiveMachineID:       protocol.LocalMachineId,
		ActivePermissionMode:  defaultPermissionModeForRuntime("antigravity"),
		SessionUI:             make(map[SessionUIKey]*SessionUIState),
		knownBridgeSessions:   make(map[string]bool),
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

func (pg *Page) bump(s *state.App) {
	pg.bumpDomains(s, DomainAll)
}

func (pg *Page) activeSessionTarget() (*RepoEntry, string) {
	repo := pg.activeRepoLocked()
	var sid string
	if repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
	}
	return repo, sid
}

func (pg *Page) onMain(s *state.App, fn func()) {
	if fn == nil {
		return
	}
	if s != nil {
		s.UpdateOnMain(fn)
		return
	}
	fn()
}

func sessionsSliceOf(s *state.App) protocol.SessionsSlice {
	if s == nil {
		return protocol.SessionsSlice{}
	}
	if s.Store != nil && s.Store.Sessions != nil {
		sl := s.Store.Sessions.Peek()
		if s.Bridge != nil {
			if bs := s.Bridge.Sessions(); bs != nil && (bs.Seq > sl.Seq ||
				len(bs.Sessions) != len(sl.Sessions) ||
				len(bs.Machines) != len(sl.Machines) ||
				len(bs.Projects) != len(sl.Projects)) {
				return *bs
			}
		}
		return sl
	}
	if s.Bridge != nil {
		if sl := s.Bridge.Sessions(); sl != nil {
			return *sl
		}
	}
	return protocol.SessionsSlice{}
}

func boardSliceOf(s *state.App) protocol.BoardSlice {
	if s == nil {
		return protocol.BoardSlice{}
	}
	if s.Store != nil && s.Store.Board != nil {
		sl := s.Store.Board.Peek()
		if s.Bridge != nil {
			if bs := s.Bridge.Board(); bs != nil && (bs.Seq > sl.Seq ||
				len(bs.Issues) != len(sl.Issues) ||
				len(bs.RepoHealth) != len(sl.RepoHealth)) {
				return *bs
			}
		}
		return sl
	}
	if s.Bridge != nil {
		if sl := s.Bridge.Board(); sl != nil {
			return *sl
		}
	}
	return protocol.BoardSlice{}
}

func (pg *Page) isRuntimeRefreshing(rtID string) bool {
	if pg == nil || rtID == "" || pg.refreshingRuntimes == nil {
		return false
	}
	for id, busy := range pg.refreshingRuntimes {
		if busy && sameRuntimeID(id, rtID) {
			return true
		}
	}
	return false
}

func (pg *Page) syncExpandedDirsCacheForRepo(repo *RepoEntry) {
	if pg == nil || repo == nil {
		return
	}
	dir := workspace.CanonicalRepoDir(repoTargetDirLocked(repo))
	if dir == "" {
		return
	}
	if len(pg.ExpandedTreeDirs) == 0 {
		pg.expandedDirsByDir.Delete(dir)
		return
	}
	dirs := make([]string, 0, len(pg.ExpandedTreeDirs))
	for d, on := range pg.ExpandedTreeDirs {
		if on && d != "" {
			dirs = append(dirs, d)
		}
	}
	pg.expandedDirsByDir.Store(dir, dirs)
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
	pg.ChatFollowTail = true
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
func (pg *Page) wakeFromBackground(s *state.App) {
	pg.wakeDomainsFromBackground(s, DomainAll)
}

func rpcTimeoutCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 2*time.Second)
}

func (pg *Page) ensurePTYLocked(s *state.App, termID, cwd string, pal design.TerminalPalette) *workspace.PTYHandle {
	if h, ok := pg.PTYs[termID]; ok && h != nil {
		h.SetTheme(pal)
		return h
	}
	if !platform.IsAppRunning() {
		h, _ := workspace.SpawnTerminal(cwd, pal, func() {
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
		h, _ := workspace.SpawnTerminal(cwd, pal, func() {
			if s != nil {
				s.WakeFromBackground()
			}
		})
		pg.onMain(s, func() {
			delete(pg.PTYSpawning, termID)
			pg.PTYs[termID] = h
			pg.bumpDomains(s, DomainAll)
		})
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
