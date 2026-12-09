package views

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/desktop/workspace"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/kit/vfs"
)

type rightHubTab string

const (
	rightTabFiles      rightHubTab = "files"
	rightTabChanges    rightHubTab = "changes"
	rightTabBranches   rightHubTab = "branches"
	rightTabCommits    rightHubTab = "commits"
	rightTabTerminal   rightHubTab = "terminal"
	rightTabTrajectory rightHubTab = "trajectory"
)

type rightOpenFile struct {
	Path    string
	Title   string
	Content string
	Lang    string
	ErrMsg  string
}

type rightTerminalTab struct {
	TermID string
	Title  string
}

type projectWorktreeItem struct {
	Path    string
	Branch  string
	Main    bool
	Changed int
	Ahead   int
	Behind  int
}

type projectGitChange struct {
	Path    string
	Status  string // "M" | "A" | "D"
	Added   int
	Removed int
	Staged  bool
}

type projectRepoEntry struct {
	ID             string
	Name           string
	Path           string
	IsGit          bool
	Branch         string
	Ahead          int
	Behind         int
	Commits        int64
	GitError       string
	Layout         workspace.Layout
	Worktrees      []projectWorktreeItem
	ActiveWorktree string
	Changes        []projectGitChange
	Branches       []projectGitBranch
	CommitsList    []projectGitCommit
	Tree           []widgets.TreeItemNode
	TreeLoadedDirs map[string]bool
	TreeLoaded     bool
	GitLoaded      bool
	DiskLoading    bool
}

type cachedAttachmentImage struct {
	Name   string
	Mime   string
	Raw    []byte
	Source myui.ImageSource
}

type projectSessionUIState struct {
	Draft                string
	QueuedPrompts        []string
	PendingAttachments   []string
	PendingAttachNames   []string
	ActiveRuntime        string
	ActiveAgentID        string
	ActiveModel          string
	ActiveEffort         string
	ActivePermissionMode protocol.SessionPermissionMode
	UserPickedRuntime    bool
	ActiveChildConvID    string
	CopiedKeys           map[string]bool
	ChatExpandedKeys     map[string]bool
	EditingSeq           int64
	EditingPreview       string
	HistoryIdx           int
	HistorySavedDraft    string
	RightTerminals       []rightTerminalTab
	ActiveRightTermID    string
	OpenFiles            []rightOpenFile
	ActiveOpenFile       string
	SelectedFilePath     string
	SelectedFileLang     string
	SelectedFileContent  string
	SelectedFileError    string
	SelectedDiffPath     string
	SelectedDiffStaged   bool
}

type projectsViewState struct {
	mu                                                                        sync.Mutex
	workbench                                                                 *Workbench
	rev                                                                       *myui.Signal[uint64]
	MountPathInput                                                            *myui.Signal[string]
	CommitMsg                                                                 *myui.Signal[string]
	NewBranchInput                                                            *myui.Signal[string]
	ChatDraft                                                                 *myui.Signal[string]
	InteractionReplyInput                                                     *myui.Signal[string]
	PlanRevisionInput                                                         *myui.Signal[string]
	SwarmBoardQuery                                                           *myui.Signal[string]
	ModelSearch                                                               *myui.Signal[string]
	FileFilter                                                                *myui.Signal[string]
	SelectedFileID                                                            *myui.Signal[string]
	SidebarVisible                                                            bool
	RightPaneOpen                                                             bool
	ActiveRightTab                                                            rightHubTab
	MountFormOpen                                                             bool
	SessionMenuOpenID                                                         string
	Repos                                                                     []*projectRepoEntry
	ActiveRepoID                                                              string
	ExpandedRepos                                                             map[string]bool
	ExpandedTreeDirs                                                          map[string]bool
	OpenFiles                                                                 []rightOpenFile
	ActiveOpenFile                                                            string
	RightTerminals                                                            []rightTerminalTab
	ActiveRightTermID                                                         string
	NextTabSeq                                                                int
	NextSessionSeq                                                            int
	DiffMode                                                                  widgets.DiffMode
	SelectedDiffPath                                                          string
	SelectedDiffStaged                                                        bool
	DiffOldText                                                               string
	DiffNewText                                                               string
	SelectedCommitHash                                                        string
	SelectedCommitDiff                                                        string
	BranchNotice                                                              string
	SelectedFilePath                                                          string
	SelectedFileContent                                                       string
	SelectedFileLang                                                          string
	SelectedFileError                                                         string
	PTYs                                                                      map[string]*projectPTYHandle
	PTYSpawning                                                               map[string]bool
	CommitNotice                                                              string
	PRNotice                                                                  string
	MountError                                                                string
	SessionStatusNotice                                                       string
	SyncedRepoKeys                                                            string
	RPCBootstrapped                                                           bool
	Agents                                                                    []protocol.Agent
	Runtimes                                                                  []protocol.RuntimeInfo
	RuntimesProbed                                                            bool
	RuntimesRefreshing                                                        bool
	LastRuntimeSyncSeq                                                        int64
	ActiveRuntime                                                             string
	UserPickedRuntime                                                         bool
	ActiveAgentID                                                             string
	ActiveModel                                                               string
	ActiveEffort                                                              string
	ActivePermissionMode                                                      protocol.SessionPermissionMode
	ActiveSessionUIKey                                                        string
	SessionUI                                                                 map[string]*projectSessionUIState
	knownBridgeSessions                                                       map[string]bool
	cachedPaneHas                                                             bool
	cachedPaneRev, cachedShellRev                                             uint64
	cachedPaneSessionID, cachedPaneKey, cachedFeedSig                         string
	cachedPaneSnap                                                            projectSessionPaneSnapshot
	cachedFeedEntries                                                         []ChatFeedEntry
	LastSessionsSeq                                                           int64
	StreamTasks                                                               *kitcore.TaskGroup
	StreamSessionID                                                           string
	StreamCancel                                                              context.CancelFunc
	StreamPollInterval                                                        time.Duration
	SessionWorking                                                            map[string]bool
	RepoIssues                                                                []protocol.Issue
	RepoNotes                                                                 []protocol.Note
	PendingAttachments, PendingAttachNames                                    []string
	AttachmentCache                                                           map[string]*cachedAttachmentImage
	SlashCommands                                                             []protocol.SessionSlashCommand
	SessionEvents                                                             map[string][]protocol.SessionEvent
	SessionEventsLoaded                                                       map[string]bool
	SessionEventsLoading                                                      map[string]bool
	SessionHasMore                                                            map[string]bool
	SessionOldestSeq                                                          map[string]int64
	SessionChildSteps                                                         map[string][]protocol.SessionChildStep
	SessionSwarms                                                             map[string]*protocol.SessionSwarmState
	ActiveChildConvID                                                         string
	ResolvedRequests                                                          map[string]bool
	PromptInputs                                                              map[string]*myui.Signal[string]
	PromptErrors                                                              map[string]string
	ActivePromptIndex                                                         int
	CopiedKeys                                                                map[string]bool
	EditingSeq                                                                int64
	EditingPreview                                                            string
	VerboseProcess                                                            bool
	AutocompleteIdx                                                           int
	AutocompleteDismissed, HistoryRecalled, HistorySavedDraft                 string
	DraftBySessionID                                                          map[string]string
	lastDraftSessionKey                                                       string
	QueuedPrompts                                                             []string
	HistoryIdx                                                                int
	ChatExpandedKeys                                                          map[string]bool
	InteractionChoices                                                        map[string]map[string]bool
	ChatFollowTail                                                            bool
	ChatScroll                                                                *myui.ScrollState
	ComposerFocusedSig                                                        *myui.Signal[bool]
	lastFeedScrollSession, lastFeedScrollSig                                  string
	TelemetryOpen, ModelMenuOpen, ModeMenuOpen, ComposerFocused               bool
	RightPaneWidth, SidebarWidth                                              *myui.Signal[float32]
	ModelMenuSig, ModeMenuSig                                                 *myui.Signal[bool]
	TaskHudOpen, TaskHudPinned, SwarmOpen, SwarmBoardReversed, VoiceRecording bool
	SwarmTab, SwarmSelectedMember, SwarmAgentFilter                           string
	ux                                                                        projectsUXState
}

var projectsStateMu sync.Mutex

func projectsStateFor(w *Workbench) *projectsViewState {
	projectsStateMu.Lock()
	defer projectsStateMu.Unlock()
	if w != nil && w.projectsState != nil {
		return w.projectsState
	}
	st := &projectsViewState{
		workbench:             w,
		rev:                   myui.NewSignal(uint64(0)),
		MountPathInput:        myui.NewSignal(""),
		CommitMsg:             myui.NewSignal(""),
		NewBranchInput:        myui.NewSignal(""),
		ChatDraft:             myui.NewSignal(""),
		InteractionReplyInput: myui.NewSignal(""),
		PlanRevisionInput:     myui.NewSignal(""),
		SwarmBoardQuery:       myui.NewSignal(""),
		ModelSearch:           myui.NewSignal(""),
		FileFilter:            myui.NewSignal(""),
		SelectedFileID:        myui.NewSignal(""),
		SidebarVisible:        true,
		RightPaneOpen:         true,
		SidebarWidth:          myui.NewSignal[float32](256),
		RightPaneWidth:        myui.NewSignal[float32](376),
		ModelMenuSig:          myui.NewSignal(false),
		ModeMenuSig:           myui.NewSignal(false),
		ActiveRightTab:        rightTabFiles,
		ExpandedRepos:         make(map[string]bool),
		ExpandedTreeDirs:      make(map[string]bool),
		NextTabSeq:            1,
		NextSessionSeq:        1,
		DiffMode:              widgets.DiffUnified,
		PTYs:                  make(map[string]*projectPTYHandle),
		PTYSpawning:           make(map[string]bool),
		ActiveRuntime:         "antigravity",
		ActiveModel:           "",
		ActiveEffort:          "medium",
		ActivePermissionMode:  protocol.SessionPermissionModeAsk,
		SessionUI:             make(map[string]*projectSessionUIState),
		knownBridgeSessions:   make(map[string]bool),
		StreamTasks:           kitcore.NewTaskGroup(context.Background()),
		StreamPollInterval:    200 * time.Millisecond,
		SessionWorking:        make(map[string]bool),
		SessionEvents:         make(map[string][]protocol.SessionEvent),
		SessionEventsLoaded:   make(map[string]bool),
		SessionEventsLoading:  make(map[string]bool),
		SessionHasMore:        make(map[string]bool),
		SessionOldestSeq:      make(map[string]int64),
		SessionChildSteps:     make(map[string][]protocol.SessionChildStep),
		SessionSwarms:         make(map[string]*protocol.SessionSwarmState),
		AttachmentCache:       make(map[string]*cachedAttachmentImage),
		ResolvedRequests:      make(map[string]bool),
		PromptInputs:          make(map[string]*myui.Signal[string]),
		PromptErrors:          make(map[string]string),
		CopiedKeys:            make(map[string]bool),
		ChatExpandedKeys:      make(map[string]bool),
		DraftBySessionID:      make(map[string]string),
		InteractionChoices:    make(map[string]map[string]bool),
		ChatFollowTail:        true,
		ChatScroll:            myui.NewScrollState(),
		ComposerFocusedSig:    myui.NewSignal(false),
		SwarmTab:              "overview",
	}
	if w != nil {
		w.projectsState = st
	}
	return st
}

func (st *projectsViewState) bump(s *shell.Shell) {
	st.syncComposerMenuSignals(s)
	if st.rev != nil {
		st.rev.Update(func(v uint64) uint64 { return v + 1 })
	}
	if s != nil && s.Host != nil {
		s.Host.Invalidate()
	}
}

func (st *projectsViewState) activeSessionTarget() (*projectRepoEntry, string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	repo := st.activeRepoLocked()
	var sid string
	if repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
	}
	return repo, sid
}

func (st *projectsViewState) ensureSessionUIMapLocked() {
	if st.SessionUI == nil {
		st.SessionUI = make(map[string]*projectSessionUIState)
	}
}

func (st *projectsViewState) setWorkbenchSelectedSessionID(sid string) {
	if st == nil || st.workbench == nil {
		return
	}
	st.workbench.mu.Lock()
	st.workbench.SelectedSessionID = sid
	st.workbench.mu.Unlock()
}

func (st *projectsViewState) sessionKeyForRepoSessionLocked(repo *projectRepoEntry, sid string) string {
	if sid != "" {
		return "sess:" + sid
	}
	if repo == nil {
		return ""
	}
	if sw := repo.Layout.ActiveSessionPtr(); sw != nil && sw.Chat.ID != 0 {
		return "repo:" + repo.ID + ":tab:" + fmt.Sprintf("%d", sw.Chat.ID)
	}
	return "repo:" + repo.ID
}

func (st *projectsViewState) activeSessionKeyLocked() string {
	repo := st.activeRepoLocked()
	var sid string
	if repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
	}
	return st.sessionKeyForRepoSessionLocked(repo, sid)
}

func (st *projectsViewState) repoForSessionLocked(sessionID string) *projectRepoEntry {
	if sessionID != "" {
		for _, r := range st.Repos {
			if _, ok := r.Layout.FindChatBySessionID(sessionID); ok {
				return r
			}
		}
	}
	return st.activeRepoLocked()
}

func cloneBoolMap(src map[string]bool) map[string]bool {
	out := make(map[string]bool, len(src))
	maps.Copy(out, src)
	return out
}

func (st *projectsViewState) defaultSessionUILocked(fallbackRuntime string) *projectSessionUIState {
	rt := strings.TrimSpace(fallbackRuntime)
	var defModel string
	if rt == "" {
		rt, defModel = PickPreferredRuntime(st.Runtimes, "", false)
	} else {
		for _, r := range st.Runtimes {
			if strings.EqualFold(r.Id, rt) || (IsAntigravityRuntime(r.Id) && IsAntigravityRuntime(rt)) {
				defModel = defaultModelForRuntimeInfo(r)
				break
			}
		}
	}
	return &projectSessionUIState{
		ActiveRuntime:        rt,
		ActiveModel:          defModel,
		ActiveEffort:         "medium",
		ActivePermissionMode: protocol.SessionPermissionModeAsk,
		CopiedKeys:           make(map[string]bool),
		ChatExpandedKeys:     make(map[string]bool),
	}
}

func (st *projectsViewState) saveActiveSessionUILocked(draft string) {
	key := st.ActiveSessionUIKey
	if key == "" {
		key = st.activeSessionKeyLocked()
	}
	if key == "" {
		return
	}
	st.ensureSessionUIMapLocked()
	if repo := st.activeRepoLocked(); repo != nil {
		var sid string
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
		if st.DraftBySessionID == nil {
			st.DraftBySessionID = make(map[string]string)
		}
		st.DraftBySessionID[sessionDraftKey(repo, sid)] = draft
	}
	st.SessionUI[key] = &projectSessionUIState{
		Draft:                draft,
		QueuedPrompts:        append([]string(nil), st.QueuedPrompts...),
		PendingAttachments:   append([]string(nil), st.PendingAttachments...),
		PendingAttachNames:   append([]string(nil), st.PendingAttachNames...),
		ActiveRuntime:        st.ActiveRuntime,
		ActiveAgentID:        st.ActiveAgentID,
		ActiveModel:          st.ActiveModel,
		ActiveEffort:         st.ActiveEffort,
		ActivePermissionMode: st.ActivePermissionMode,
		UserPickedRuntime:    st.UserPickedRuntime,
		ActiveChildConvID:    st.ActiveChildConvID,
		CopiedKeys:           cloneBoolMap(st.CopiedKeys),
		ChatExpandedKeys:     cloneBoolMap(st.ChatExpandedKeys),
		EditingSeq:           st.EditingSeq,
		EditingPreview:       st.EditingPreview,
		HistoryIdx:           st.HistoryIdx,
		HistorySavedDraft:    st.HistorySavedDraft,
		RightTerminals:       append([]rightTerminalTab(nil), st.RightTerminals...),
		ActiveRightTermID:    st.ActiveRightTermID,
		OpenFiles:            append([]rightOpenFile(nil), st.OpenFiles...),
		ActiveOpenFile:       st.ActiveOpenFile,
		SelectedFilePath:     st.SelectedFilePath,
		SelectedFileLang:     st.SelectedFileLang,
		SelectedFileContent:  st.SelectedFileContent,
		SelectedFileError:    st.SelectedFileError,
		SelectedDiffPath:     st.SelectedDiffPath,
		SelectedDiffStaged:   st.SelectedDiffStaged,
	}
}

func (st *projectsViewState) restoreSessionUILocked(key, fallbackRuntime string) (string, string) {
	st.ensureSessionUIMapLocked()
	ui, ok := st.SessionUI[key]
	if !ok || ui == nil {
		ui = st.defaultSessionUILocked(fallbackRuntime)
		if key != "" {
			st.SessionUI[key] = ui
		}
	}
	if fallbackRuntime != "" && ui.ActiveRuntime == "" && !ui.UserPickedRuntime {
		ui.ActiveRuntime = fallbackRuntime
	}
	st.ActiveSessionUIKey = key
	st.QueuedPrompts = append([]string(nil), ui.QueuedPrompts...)
	st.PendingAttachments = append([]string(nil), ui.PendingAttachments...)
	st.PendingAttachNames = append([]string(nil), ui.PendingAttachNames...)
	st.ActiveRuntime = ui.ActiveRuntime
	st.ActiveAgentID = ui.ActiveAgentID
	st.ActiveModel = ui.ActiveModel
	st.ActiveEffort = ui.ActiveEffort
	if ui.ActivePermissionMode != "" {
		st.ActivePermissionMode = ui.ActivePermissionMode
	} else {
		st.ActivePermissionMode = protocol.SessionPermissionModeAsk
	}
	st.UserPickedRuntime = ui.UserPickedRuntime
	st.ActiveChildConvID = ui.ActiveChildConvID
	st.CopiedKeys = cloneBoolMap(ui.CopiedKeys)
	st.ChatExpandedKeys = cloneBoolMap(ui.ChatExpandedKeys)
	st.EditingSeq = ui.EditingSeq
	st.EditingPreview = ui.EditingPreview
	st.HistoryIdx = ui.HistoryIdx
	st.HistorySavedDraft = ui.HistorySavedDraft
	st.RightTerminals = append([]rightTerminalTab(nil), ui.RightTerminals...)
	st.ActiveRightTermID = ui.ActiveRightTermID
	st.OpenFiles = append([]rightOpenFile(nil), ui.OpenFiles...)
	st.ActiveOpenFile = ui.ActiveOpenFile
	st.SelectedFilePath = ui.SelectedFilePath
	st.SelectedFileLang = ui.SelectedFileLang
	st.SelectedFileContent = ui.SelectedFileContent
	st.SelectedFileError = ui.SelectedFileError
	st.SelectedDiffPath = ui.SelectedDiffPath
	st.SelectedDiffStaged = ui.SelectedDiffStaged
	return ui.Draft, ui.SelectedFilePath
}

func (st *projectsViewState) migratePendingSessionUILocked(oldKey, newSessionID string) {
	if oldKey == "" || newSessionID == "" || strings.HasPrefix(oldKey, "sess:") {
		return
	}
	st.ensureSessionUIMapLocked()
	newKey := "sess:" + newSessionID
	if ui, ok := st.SessionUI[oldKey]; ok && ui != nil {
		if _, exists := st.SessionUI[newKey]; !exists {
			st.SessionUI[newKey] = ui
		}
		delete(st.SessionUI, oldKey)
	}
	if st.ActiveSessionUIKey == oldKey {
		st.ActiveSessionUIKey = newKey
	}
}

func (st *projectsViewState) switchActiveSessionWithDraft(s *shell.Shell, repo *projectRepoEntry, sid, fallbackRuntime string) {
	curDraft := ""
	if st.ChatDraft != nil {
		curDraft = st.ChatDraft.Peek()
	}
	st.mu.Lock()
	st.saveActiveSessionUILocked(curDraft)
	targetKey := st.sessionKeyForRepoSessionLocked(repo, sid)
	nextDraft, nextFile := st.restoreSessionUILocked(targetKey, fallbackRuntime)
	st.mu.Unlock()

	st.setWorkbenchSelectedSessionID(sid)
	if st.ChatDraft != nil {
		st.ChatDraft.Set(nextDraft)
	}
	if st.SelectedFileID != nil {
		st.SelectedFileID.Set(nextFile)
	}
}

func (st *projectsViewState) jumpChatFeedToLatest() {
	st.mu.Lock()
	st.ChatFollowTail = true
	st.mu.Unlock()
	if st.ChatScroll != nil {
		st.ChatScroll.ScrollTo(0, math.MaxFloat32)
	}
}

func (st *projectsViewState) ensureTasksLocked() *kitcore.TaskGroup {
	if st.StreamTasks == nil {
		st.StreamTasks = kitcore.NewTaskGroup(context.Background())
	}
	return st.StreamTasks
}

// wakeFromBackground safely triggers a projects UI rebuild from any non-UI goroutine
// without mutating MyGo reactive signals off the UI thread.
func (st *projectsViewState) wakeFromBackground(s *shell.Shell) {
	if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
		s.Host.Update(func() {
			st.bump(s)
		})
	}
}

func rpcTimeoutCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 2*time.Second)
}

func (st *projectsViewState) scheduleBootstrap(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	st.mu.Lock()
	if st.RPCBootstrapped {
		st.mu.Unlock()
		return
	}
	st.RPCBootstrapped = true
	tg := st.ensureTasksLocked()
	st.mu.Unlock()

	if !platform.IsAppRunning() {
		st.fetchRepoListRPC(s)
		st.fetchCatalogMetadataRPCs(s)
		return
	}

	tg.Go("projects-bootstrap", func(_ context.Context) {
		st.fetchRepoListRPC(s)
		st.wakeFromBackground(s)
		st.mu.Lock()
		active := st.activeRepoLocked()
		st.mu.Unlock()
		if active != nil {
			st.scheduleRepoDiskRefresh(s, active)
		}
		st.fetchCatalogMetadataRPCs(s)
		st.wakeFromBackground(s)
	})
}

// fetchRepoListRPC loads real local repositories from the server via repo.list.
func (st *projectsViewState) fetchRepoListRPC(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	reply, err := s.Bridge.Call(ctx, protocol.EndpointRepoList.Op(), nil)
	if err != nil || len(reply.Payload) == 0 {
		return
	}
	var summaries []protocol.RepoSummary
	if err := json.Unmarshal(reply.Payload, &summaries); err != nil {
		return
	}
	sessions := s.Bridge.Sessions().Sessions

	st.mu.Lock()
	existing := make(map[string]*projectRepoEntry, len(st.Repos))
	for _, r := range st.Repos {
		existing[r.Path] = r
		existing[r.Name] = r
	}
	for _, sum := range summaries {
		if sum.Path == "" {
			continue
		}
		if cur, ok := existing[sum.Path]; ok {
			if sum.Branch != nil && *sum.Branch != "" && cur.Branch == "" {
				cur.Branch = *sum.Branch
			}
			continue
		}
		entry := buildRealProjectRepoEntry(sum.Name, sum.Path, sum.Branch, sessions)
		st.Repos = append(st.Repos, entry)
		existing[entry.Path] = entry
		existing[entry.Name] = entry
		st.ExpandedRepos[entry.ID] = len(st.Repos) == 1
	}
	if st.ActiveRepoID == "" && len(st.Repos) > 0 {
		st.ActiveRepoID = st.Repos[0].ID
	}
	var pendingDiff *pendingDiffLoad
	if active := st.activeRepoLocked(); active != nil {
		pendingDiff = st.syncActiveRepoSelectionLocked(active)
	}
	st.mu.Unlock()
	st.applyPendingDiffLoad(pendingDiff)
}

// fetchCatalogMetadataRPCs loads real agents, runtimes, issues, and notes for session controls & @context.
func (st *projectsViewState) fetchCatalogMetadataRPCs(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}

	{
		ctx, cancel := rpcTimeoutCtx()
		reply, err := s.Bridge.Call(ctx, protocol.EndpointAgentList.Op(), nil)
		cancel()
		if err == nil && len(reply.Payload) > 0 {
			var agents []protocol.Agent
			if json.Unmarshal(reply.Payload, &agents) == nil {
				st.mu.Lock()
				st.Agents = agents
				st.mu.Unlock()
			}
		}
	}

	{
		ctx, cancel := rpcTimeoutCtx()
		reply, err := s.Bridge.Call(ctx, protocol.EndpointRuntimeList.Op(), nil)
		cancel()
		if err == nil && len(reply.Payload) > 0 {
			var runtimes []protocol.RuntimeInfo
			if json.Unmarshal(reply.Payload, &runtimes) == nil && len(runtimes) > 0 {
				st.mu.Lock()
				st.applyRuntimesLocked(runtimes)
				st.mu.Unlock()
			}
		}
	}

	{
		ctx, cancel := rpcTimeoutCtx()
		reply, err := s.Bridge.Call(ctx, protocol.EndpointIssueList.Op(), protocol.IssueFilter{})
		cancel()
		if err == nil && len(reply.Payload) > 0 {
			var issues []protocol.Issue
			if json.Unmarshal(reply.Payload, &issues) == nil {
				st.mu.Lock()
				st.RepoIssues = issues
				st.mu.Unlock()
			}
		}
	}

	{
		ctx, cancel := rpcTimeoutCtx()
		reply, err := s.Bridge.Call(ctx, protocol.EndpointNoteList.Op(), protocol.NoteListRequest{})
		cancel()
		if err == nil && len(reply.Payload) > 0 {
			var notes []protocol.Note
			if json.Unmarshal(reply.Payload, &notes) == nil {
				st.mu.Lock()
				st.RepoNotes = notes
				st.mu.Unlock()
			}
		}
	}
}

func (st *projectsViewState) applyRuntimesLocked(runtimes []protocol.RuntimeInfo) {
	st.Runtimes = runtimes
	st.RuntimesProbed = RuntimesHaveLiveModels(runtimes)
	rtID, defModel := PickPreferredRuntime(runtimes, st.ActiveRuntime, st.UserPickedRuntime)
	if rtID != "" {
		st.ActiveRuntime = rtID
	}
	if defModel != "" && (st.ActiveModel == "" || (!st.UserPickedRuntime && !RuntimeHasModel(runtimes, st.ActiveRuntime, st.ActiveModel))) {
		st.ActiveModel = defModel
	}
}

// scheduleRuntimesSync asynchronously refreshes runtime.list when server background probing
// completes (signaled by SessionsSlice.Seq advancing) or when the model picker opens before models arrive.
func (st *projectsViewState) scheduleRuntimesSync(s *shell.Shell, force bool) {
	if s == nil || s.Bridge == nil || !platform.IsAppRunning() {
		return
	}
	sessSeq := s.Bridge.Sessions().Seq
	st.mu.Lock()
	if st.RuntimesRefreshing {
		st.mu.Unlock()
		return
	}
	if !force && (st.RuntimesProbed || sessSeq == st.LastRuntimeSyncSeq) {
		st.mu.Unlock()
		return
	}
	st.RuntimesRefreshing = true
	st.LastRuntimeSyncSeq = sessSeq
	tg := st.ensureTasksLocked()
	st.mu.Unlock()

	tg.Go("projects-runtimes-sync", func(_ context.Context) {
		defer func() {
			st.mu.Lock()
			st.RuntimesRefreshing = false
			st.mu.Unlock()
		}()
		ctx, cancel := rpcTimeoutCtx()
		reply, err := s.Bridge.Call(ctx, protocol.EndpointRuntimeList.Op(), nil)
		cancel()
		if err != nil || len(reply.Payload) == 0 {
			return
		}
		var runtimes []protocol.RuntimeInfo
		if json.Unmarshal(reply.Payload, &runtimes) != nil || len(runtimes) == 0 {
			return
		}
		st.mu.Lock()
		st.applyRuntimesLocked(runtimes)
		st.mu.Unlock()
		st.wakeFromBackground(s)
	})
}

func (st *projectsViewState) syncReposFromBridgeLocked(s *shell.Shell) *pendingDiffLoad {
	board := s.Bridge.Board()
	sessions := s.Bridge.Sessions().Sessions

	var keyBuilder strings.Builder
	for _, sess := range sessions {
		keyBuilder.WriteString(string(sess.Id))
		if sess.Cwd != nil {
			keyBuilder.WriteString(*sess.Cwd)
		}
		keyBuilder.WriteByte(',')
	}
	for _, rh := range board.RepoHealth {
		keyBuilder.WriteString(rh.Repo)
		keyBuilder.WriteByte('|')
	}
	key := keyBuilder.String()
	if st.SyncedRepoKeys == key {
		return nil
	}
	st.SyncedRepoKeys = key

	existingByPath := make(map[string]*projectRepoEntry, len(st.Repos))
	for _, r := range st.Repos {
		existingByPath[filepath.Clean(r.Path)] = r
	}

	if st.knownBridgeSessions == nil {
		st.knownBridgeSessions = make(map[string]bool)
	}
	liveIDs := make(map[string]bool, len(sessions))
	for _, sess := range sessions {
		sid := string(sess.Id)
		if sid == "" {
			continue
		}
		st.knownBridgeSessions[sid] = true
		if sess.Phase.Tag != protocol.PhaseKindClosed {
			liveIDs[sid] = true
		}
	}

	// Prune sessions closed on the backend so they do not linger in workspace tabs or SessionUI.
	for _, r := range st.Repos {
		for i := len(r.Layout.Sessions) - 1; i >= 0; i-- {
			sw := r.Layout.Sessions[i]
			sid := sw.SessionID()
			if sid != "" && st.knownBridgeSessions[sid] && !liveIDs[sid] {
				closed := r.Layout.CloseTab(sw.Chat.ID)
				for _, ct := range closed {
					if ct.Kind.Kind == workspace.PaneTerminal && ct.Kind.TerminalID != "" {
						st.closePTYLocked(ct.Kind.TerminalID)
					}
				}
				if st.SessionUI != nil {
					if ui := st.SessionUI["sess:"+sid]; ui != nil {
						for _, rt := range ui.RightTerminals {
							st.closePTYLocked(rt.TermID)
						}
					}
					delete(st.SessionUI, "sess:"+sid)
				}
			}
		}
	}

	// Merge any real disk CWDs reported by live Bridge sessions.
	for _, sess := range sessions {
		if sess.Phase.Tag == protocol.PhaseKindClosed {
			continue
		}
		if sess.Cwd == nil || strings.TrimSpace(*sess.Cwd) == "" {
			continue
		}
		cwd := filepath.Clean(strings.TrimSpace(*sess.Cwd))
		if !platform.IsAppRunning() {
			if info, err := os.Stat(cwd); err != nil || !info.IsDir() {
				continue
			}
		}
		if entry, ok := existingByPath[cwd]; ok {
			attachSessionToRepoLayout(entry, sess)
			continue
		}
		entry := buildRealProjectRepoEntry(filepath.Base(cwd), cwd, nil, sessions)
		st.Repos = append(st.Repos, entry)
		existingByPath[cwd] = entry
		st.ExpandedRepos[entry.ID] = len(st.Repos) == 1
	}

	if st.ActiveRepoID == "" && len(st.Repos) > 0 {
		st.ActiveRepoID = st.Repos[0].ID
	}
	if active := st.activeRepoLocked(); active != nil {
		if !platform.IsAppRunning() {
			return st.syncActiveRepoSelectionLocked(active)
		}
	}
	return nil
}

func attachSessionToRepoLayout(entry *projectRepoEntry, sess protocol.SessionView) {
	if sess.Phase.Tag == protocol.PhaseKindClosed {
		return
	}
	sid := string(sess.Id)
	if sid == "" {
		return
	}
	if _, ok := entry.Layout.FindChatBySessionID(sid); ok {
		return
	}
	var prevTabID workspace.TabID
	var prevHasReal bool
	if cur := entry.Layout.ActiveSessionPtr(); cur != nil && cur.SessionID() != "" {
		prevTabID = cur.Chat.ID
		prevHasReal = true
	}
	title := sess.Name
	if title == "" {
		title = sid
	}
	rt := sess.Runtime
	if rt == "" {
		rt = "claude"
	}
	cwd := entry.Path
	if sess.Cwd != nil && strings.TrimSpace(*sess.Cwd) != "" {
		cwd = filepath.Clean(strings.TrimSpace(*sess.Cwd))
	}
	tCopy := title
	entry.Layout.OpenChatSession(sid, rt, cwd, &tCopy)
	for i := len(entry.Layout.Sessions) - 1; i >= 0; i-- {
		if entry.Layout.Sessions[i].SessionID() == "" {
			entry.Layout.CloseTab(entry.Layout.Sessions[i].Chat.ID)
		}
	}
	if prevHasReal {
		entry.Layout.Activate(prevTabID)
	}
}

func buildRealProjectRepoEntry(name, repoPath string, branchHint *string, sessions []protocol.SessionView) *projectRepoEntry {
	clean := filepath.Clean(strings.TrimSpace(repoPath))
	if name == "" {
		name = filepath.Base(clean)
	}
	if name == "" || name == "." || name == "/" {
		name = "workspace"
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(clean))
	id := fmt.Sprintf("repo-%s-%x", sanitizeProjectSlug(name), h.Sum64())

	layout := workspace.NewLayout()
	for _, sess := range sessions {
		if sess.Phase.Tag == protocol.PhaseKindClosed {
			continue
		}
		if sess.Cwd != nil && filepath.Clean(strings.TrimSpace(*sess.Cwd)) == clean {
			title := sess.Name
			if title == "" {
				title = string(sess.Id)
			}
			rt := sess.Runtime
			if rt == "" {
				rt = "claude"
			}
			tCopy := title
			layout.OpenChatSession(string(sess.Id), rt, clean, &tCopy)
		}
	}
	if len(layout.Sessions) == 0 {
		layout.OpenChatSession("", "antigravity", clean, new("Antigravity"))
	}
	if len(layout.Sessions) > 0 {
		layout.ActiveSession = 0
	}

	branch := ""
	if branchHint != nil {
		branch = *branchHint
	}

	// In live GUI mode, construct a lightweight entry immediately and hydrate
	// git status / file tree asynchronously so clicking Projects never blocks the UI thread.
	if platform.IsAppRunning() {
		return &projectRepoEntry{
			ID:             id,
			Name:           name,
			Path:           clean,
			IsGit:          true,
			Branch:         branch,
			Layout:         layout,
			ActiveWorktree: clean,
			Worktrees: []projectWorktreeItem{{
				Path:   clean,
				Branch: branch,
				Main:   true,
			}},
		}
	}

	gitSnap := inspectRealGitRepo(clean)
	if gitSnap.Branch != "" {
		branch = gitSnap.Branch
	}

	entry := &projectRepoEntry{
		ID:             id,
		Name:           name,
		Path:           clean,
		IsGit:          gitSnap.IsRepo,
		Branch:         branch,
		Ahead:          gitSnap.Ahead,
		Behind:         gitSnap.Behind,
		Commits:        gitSnap.Commits,
		GitError:       gitSnap.Error,
		Layout:         layout,
		Worktrees:      gitSnap.Worktrees,
		ActiveWorktree: clean,
		Changes:        gitSnap.Changes,
		Branches:       gitSnap.Branches,
		CommitsList:    gitSnap.CommitsList,
		GitLoaded:      true,
	}
	entry.Tree, entry.TreeLoadedDirs = scanRealRepoFileTree(clean, nil)
	entry.TreeLoaded = true
	return entry
}

func (st *projectsViewState) scheduleRepoDiskRefresh(s *shell.Shell, repo *projectRepoEntry) {
	if repo == nil {
		return
	}
	if !platform.IsAppRunning() {
		st.refreshRepoDiskState(repo)
		return
	}
	st.mu.Lock()
	if repo.DiskLoading {
		st.mu.Unlock()
		return
	}
	repo.DiskLoading = true
	tg := st.ensureTasksLocked()
	st.mu.Unlock()

	tg.Go("projects-disk-"+repo.ID, func(_ context.Context) {
		defer func() {
			st.mu.Lock()
			repo.DiskLoading = false
			st.mu.Unlock()
		}()
		st.refreshRepoDiskState(repo)
		st.wakeFromBackground(s)
	})
}

func (st *projectsViewState) refreshRepoDiskState(repo *projectRepoEntry) {
	if repo == nil {
		return
	}
	st.mu.Lock()
	targetDir := repo.ActiveWorktree
	if targetDir == "" {
		targetDir = repo.Path
	}
	st.mu.Unlock()
	gitSnap := inspectRealGitRepo(targetDir)

	st.mu.Lock()
	var expanded map[string]bool
	if st.ActiveRepoID == repo.ID && len(st.ExpandedTreeDirs) > 0 {
		expanded = make(map[string]bool, len(st.ExpandedTreeDirs))
		maps.Copy(expanded, st.ExpandedTreeDirs)
	}
	st.mu.Unlock()

	tree, loadedDirs := scanRealRepoFileTree(targetDir, expanded)

	// If the user expanded additional folders while the scan was in flight,
	// hydrate those too before swapping repo.Tree so open folders never go blank.
	for {
		st.mu.Lock()
		var missing []string
		if st.ActiveRepoID == repo.ID {
			for dir, isExp := range st.ExpandedTreeDirs {
				if isExp && !loadedDirs[dir] {
					missing = append(missing, dir)
				}
			}
		}
		if len(missing) == 0 {
			repo.IsGit = gitSnap.IsRepo
			if gitSnap.Branch != "" {
				repo.Branch = gitSnap.Branch
			}
			repo.Ahead = gitSnap.Ahead
			repo.Behind = gitSnap.Behind
			repo.Commits = gitSnap.Commits
			repo.GitError = gitSnap.Error
			repo.Worktrees = gitSnap.Worktrees
			repo.Changes = gitSnap.Changes
			repo.Branches = gitSnap.Branches
			repo.CommitsList = gitSnap.CommitsList
			repo.Tree = tree
			repo.TreeLoadedDirs = loadedDirs
			repo.TreeLoaded = true
			repo.GitLoaded = true
			pendingDiff := st.syncActiveRepoSelectionLocked(repo)
			st.mu.Unlock()
			st.applyPendingDiffLoad(pendingDiff)
			return
		}
		st.mu.Unlock()

		tree, loadedDirs = hydrateTreeDirs(targetDir, tree, loadedDirs, missing)
	}
}

type pendingDiffLoad struct {
	repoID string
	wt     string
	change projectGitChange
}

// gitFileDiffLoader is a package-private hook so tests can verify lock-free execution.
var gitFileDiffLoader = loadRealGitFileDiff

func (st *projectsViewState) syncActiveRepoSelectionLocked(repo *projectRepoEntry) *pendingDiffLoad {
	if repo == nil {
		return nil
	}
	// Keep selected diff synced to a real changed file.
	var found *projectGitChange
	for i := range repo.Changes {
		if repo.Changes[i].Path == st.SelectedDiffPath && repo.Changes[i].Staged == st.SelectedDiffStaged {
			found = &repo.Changes[i]
			break
		}
	}
	if found == nil && len(repo.Changes) > 0 {
		found = &repo.Changes[0]
		st.SelectedDiffPath = found.Path
		st.SelectedDiffStaged = found.Staged
	}
	if found != nil {
		if st.ActiveRightTab == rightTabChanges || !platform.IsAppRunning() {
			wt := repo.ActiveWorktree
			if wt == "" {
				wt = repo.Path
			}
			return &pendingDiffLoad{
				repoID: repo.ID,
				wt:     wt,
				change: *found,
			}
		}
		return nil
	}
	st.SelectedDiffPath = ""
	st.DiffOldText = ""
	st.DiffNewText = ""
	return nil
}

// applyPendingDiffLoad runs loadRealGitFileDiff without holding st.mu and commits
// the result only if the active repo & diff selection still match.
func (st *projectsViewState) applyPendingDiffLoad(pending *pendingDiffLoad) {
	if pending == nil {
		return
	}
	oldText, newText := gitFileDiffLoader(pending.wt, pending.change)
	st.mu.Lock()
	if st.ActiveRepoID == pending.repoID &&
		st.SelectedDiffPath == pending.change.Path &&
		st.SelectedDiffStaged == pending.change.Staged {
		st.DiffOldText = oldText
		st.DiffNewText = newText
	}
	st.mu.Unlock()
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

func scanRealRepoFileTree(rootPath string, expandedDirs map[string]bool) ([]widgets.TreeItemNode, map[string]bool) {
	if rootPath == "" {
		return nil, nil
	}
	info, err := os.Stat(rootPath)
	if err != nil || !info.IsDir() {
		return nil, nil
	}
	tree := scanRepoDirChildren(rootPath, "")
	loadedDirs := map[string]bool{"": true}
	if len(expandedDirs) == 0 {
		return tree, loadedDirs
	}
	dirs := make([]string, 0, len(expandedDirs))
	for dir, isExp := range expandedDirs {
		if isExp && dir != "" {
			dirs = append(dirs, dir)
		}
	}
	return hydrateTreeDirs(rootPath, tree, loadedDirs, dirs)
}

// scanRepoDirChildren lists the direct, gitignore-filtered children of relDir
// inside repoRoot without capping total repo size or nesting depth.
func scanRepoDirChildren(repoRoot, relDir string) []widgets.TreeItemNode {
	entries, err := vfs.ListDir(repoRoot, relDir, false)
	if err != nil || len(entries) == 0 {
		return nil
	}
	out := make([]widgets.TreeItemNode, 0, len(entries))
	for _, e := range entries {
		relPath := e.Name
		if relDir != "" {
			relPath = relDir + "/" + e.Name
		}
		icon := "file"
		switch e.Kind {
		case vfs.EntryDir:
			icon = "folder"
		case vfs.EntrySymlink:
			if info, statErr := os.Stat(e.Path); statErr == nil && info.IsDir() {
				icon = "folder"
			}
		}
		out = append(out, widgets.TreeItemNode{
			ID:    relPath,
			Label: e.Name,
			Icon:  icon,
		})
	}
	return out
}

// hydrateTreeDirs loads every directory in dirs (along with any unloaded ancestor
// directories) top-down into tree using copy-on-write updates.
func hydrateTreeDirs(
	repoRoot string,
	tree []widgets.TreeItemNode,
	loadedDirs map[string]bool,
	dirs []string,
) ([]widgets.TreeItemNode, map[string]bool) {
	if loadedDirs == nil {
		loadedDirs = make(map[string]bool)
	}
	needed := make(map[string]struct{}, len(dirs))
	for _, d := range dirs {
		cur := strings.Trim(filepath.ToSlash(d), "/")
		for cur != "" && cur != "." {
			if !loadedDirs[cur] {
				needed[cur] = struct{}{}
			}
			parent := filepath.ToSlash(filepath.Dir(cur))
			if parent == "." || parent == cur {
				break
			}
			cur = parent
		}
	}
	if len(needed) == 0 {
		return tree, loadedDirs
	}
	ordered := make([]string, 0, len(needed))
	for d := range needed {
		ordered = append(ordered, d)
	}
	slices.SortFunc(ordered, func(a, b string) int {
		da := strings.Count(a, "/")
		db := strings.Count(b, "/")
		if da != db {
			return da - db
		}
		return strings.Compare(a, b)
	})
	for _, dir := range ordered {
		children := scanRepoDirChildren(repoRoot, dir)
		tree, _ = setTreeNodeChildren(tree, dir, children)
		loadedDirs[dir] = true
	}
	return tree, loadedDirs
}

// setTreeNodeChildren returns a copy-on-write slice with targetID's Children replaced.
func setTreeNodeChildren(nodes []widgets.TreeItemNode, targetID string, children []widgets.TreeItemNode) ([]widgets.TreeItemNode, bool) {
	for i := range nodes {
		if nodes[i].ID == targetID {
			next := slices.Clone(nodes)
			next[i].Children = children
			return next, true
		}
		if strings.HasPrefix(targetID, nodes[i].ID+"/") && len(nodes[i].Children) > 0 {
			updated, ok := setTreeNodeChildren(nodes[i].Children, targetID, children)
			if ok {
				next := slices.Clone(nodes)
				next[i].Children = updated
				return next, true
			}
		}
	}
	return nodes, false
}

func (st *projectsViewState) toggleTreeDir(s *shell.Shell, repo *projectRepoEntry, dirID string) {
	if repo == nil || dirID == "" {
		return
	}
	st.mu.Lock()
	if st.ExpandedTreeDirs[dirID] {
		delete(st.ExpandedTreeDirs, dirID)
		st.mu.Unlock()
		st.bump(s)
		return
	}
	st.ExpandedTreeDirs[dirID] = true
	needLoad := !repo.TreeLoadedDirs[dirID]
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	st.mu.Unlock()

	if needLoad && wt != "" {
		children := scanRepoDirChildren(wt, dirID)
		st.mu.Lock()
		curWT := repo.ActiveWorktree
		if curWT == "" {
			curWT = repo.Path
		}
		if curWT == wt {
			repo.Tree, _ = setTreeNodeChildren(repo.Tree, dirID, children)
			if repo.TreeLoadedDirs == nil {
				repo.TreeLoadedDirs = make(map[string]bool)
			}
			repo.TreeLoadedDirs[dirID] = true
		}
		st.mu.Unlock()
	}
	st.bump(s)
}

func (st *projectsViewState) activeRepoLocked() *projectRepoEntry {
	for _, r := range st.Repos {
		if r.ID == st.ActiveRepoID {
			return r
		}
	}
	if len(st.Repos) > 0 {
		st.ActiveRepoID = st.Repos[0].ID
		return st.Repos[0]
	}
	return nil
}

func (st *projectsViewState) ensurePTYLocked(s *shell.Shell, termID, cwd string, pal components.TerminalPalette) *projectPTYHandle {
	if h, ok := st.PTYs[termID]; ok && h != nil {
		h.SetTheme(pal)
		return h
	}
	if !platform.IsAppRunning() {
		h, _ := SpawnProjectTerminal(cwd, pal, func() {
			if s != nil {
				s.WakeFromBackground()
			}
		})
		st.PTYs[termID] = h
		return h
	}
	if st.PTYSpawning == nil {
		st.PTYSpawning = make(map[string]bool)
	}
	if st.PTYSpawning[termID] {
		return nil
	}
	st.PTYSpawning[termID] = true
	tg := st.ensureTasksLocked()
	tg.Go("projects-pty-"+termID, func(_ context.Context) {
		h, _ := SpawnProjectTerminal(cwd, pal, func() {
			if s != nil {
				s.WakeFromBackground()
			}
		})
		st.mu.Lock()
		delete(st.PTYSpawning, termID)
		st.PTYs[termID] = h
		st.mu.Unlock()
		st.wakeFromBackground(s)
	})
	return nil
}

func (st *projectsViewState) closePTYLocked(termID string) {
	if h, ok := st.PTYs[termID]; ok {
		delete(st.PTYs, termID)
		if h != nil {
			h.Close()
		}
	}
}

func (st *projectsViewState) openWorkspaceSessionRPC(s *shell.Shell, repo *projectRepoEntry, existingID string) string {
	if repo == nil {
		return ""
	}
	curDraft := ""
	if st.ChatDraft != nil {
		curDraft = st.ChatDraft.Peek()
	}
	st.mu.Lock()
	st.saveActiveSessionUILocked(curDraft)
	pendingKey := ""
	if st.ActiveRepoID == repo.ID {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil && sw.SessionID() == "" {
			pendingKey = st.sessionKeyForRepoSessionLocked(repo, "")
		}
	}
	rt := st.ActiveRuntime
	model := st.ActiveModel
	effort := st.ActiveEffort
	permMode := st.ActivePermissionMode
	if pendingKey != "" {
		if pui := st.SessionUI[pendingKey]; pui != nil {
			if pui.ActiveRuntime != "" {
				rt = pui.ActiveRuntime
			}
			if pui.ActiveModel != "" {
				model = pui.ActiveModel
			}
			if pui.ActiveEffort != "" {
				effort = pui.ActiveEffort
			}
			if pui.ActivePermissionMode != "" {
				permMode = pui.ActivePermissionMode
			}
		}
	}
	if rt == "" {
		rt, model = PickPreferredRuntime(st.Runtimes, "", false)
	}
	if permMode == "" {
		permMode = protocol.SessionPermissionModeAsk
	}
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	st.mu.Unlock()

	req := protocol.SessionOpenWorkspaceInput{
		Runtime:        rt,
		Cwd:            new(wt),
		Repo:           new(repo.Name),
		PermissionMode: new(permMode),
	}
	if model != "" {
		req.Model = new(model)
	}
	if effort != "" {
		req.Effort = new(effort)
	}
	if existingID != "" {
		req.SessionId = new(existingID)
	}

	var openedID string
	var openedTitle string
	var openedSW *protocol.SessionWorkspace
	if s != nil && s.Bridge != nil {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		reply, err := s.Bridge.Call(ctx, protocol.EndpointSessionOpenWorkspace.Op(), req)
		if err == nil && len(reply.Payload) > 0 {
			var sw protocol.SessionWorkspace
			if json.Unmarshal(reply.Payload, &sw) == nil && string(sw.Id) != "" {
				openedSW = &sw
				openedID = string(sw.Id)
				if sw.Title != nil && *sw.Title != "" {
					openedTitle = *sw.Title
				}
			}
		}
	}

	st.mu.Lock()
	if openedID == "" {
		if existingID != "" {
			openedID = existingID
		} else {
			seq := st.NextSessionSeq
			st.NextSessionSeq++
			openedID = fmt.Sprintf("ws-%s-%d", sanitizeProjectSlug(repo.Name), seq)
		}
	}
	if openedTitle == "" {
		if rt == "antigravity" || rt == "agy" {
			openedTitle = "Antigravity"
		} else {
			openedTitle = fmt.Sprintf("%s · %s", rt, repo.Name)
		}
	}
	if openedSW != nil && openedSW.Session.Runtime != "" {
		rt = openedSW.Session.Runtime
	}
	if pendingKey != "" {
		st.migratePendingSessionUILocked(pendingKey, openedID)
		for i := len(repo.Layout.Sessions) - 1; i >= 0; i-- {
			if repo.Layout.Sessions[i].SessionID() == "" {
				repo.Layout.CloseTab(repo.Layout.Sessions[i].Chat.ID)
			}
		}
	}
	tCopy := openedTitle
	repo.Layout.OpenChatSession(openedID, rt, wt, &tCopy)
	st.ensureSessionUIMapLocked()
	sessKey := "sess:" + openedID
	ui := st.SessionUI[sessKey]
	if ui == nil {
		ui = st.defaultSessionUILocked(rt)
		st.SessionUI[sessKey] = ui
	}
	if rt != "" {
		ui.ActiveRuntime = rt
	}
	if openedSW != nil {
		if openedSW.Model != nil && *openedSW.Model != "" {
			ui.ActiveModel = *openedSW.Model
		}
		if openedSW.Effort != nil && *openedSW.Effort != "" {
			ui.ActiveEffort = *openedSW.Effort
		}
		if openedSW.PermissionMode != "" {
			ui.ActivePermissionMode = openedSW.PermissionMode
		}
	} else {
		if model != "" {
			ui.ActiveModel = model
		}
		if effort != "" {
			ui.ActiveEffort = effort
		}
		ui.ActivePermissionMode = permMode
	}
	st.ActiveRepoID = repo.ID
	st.SessionStatusNotice = ""
	nextDraft, nextFile := st.restoreSessionUILocked(sessKey, rt)
	st.mu.Unlock()

	st.setWorkbenchSelectedSessionID(openedID)
	if st.ChatDraft != nil {
		st.ChatDraft.Set(nextDraft)
	}
	if st.SelectedFileID != nil {
		st.SelectedFileID.Set(nextFile)
	}

	st.loadSessionEventsRPC(s, openedID)
	st.bump(s)
	return openedID
}
