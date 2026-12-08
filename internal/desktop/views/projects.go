package views

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"maps"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"vibevalley.dev/vibevalley/locales"

	myterm "github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/workspace"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/shiki"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/kit/vfs"
)

func init() {
	RegisterProjectsView(renderProjectsView)
}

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
	mu                    sync.Mutex
	workbench             *Workbench
	rev                   *myui.Signal[uint64]
	MountPathInput        *myui.Signal[string]
	CommitMsg             *myui.Signal[string]
	NewBranchInput        *myui.Signal[string]
	ChatDraft             *myui.Signal[string]
	InteractionReplyInput *myui.Signal[string]
	PlanRevisionInput     *myui.Signal[string]
	SwarmBoardQuery       *myui.Signal[string]
	ModelSearch           *myui.Signal[string]
	FileFilter            *myui.Signal[string]
	SelectedFileID        *myui.Signal[string]
	SidebarVisible        bool
	RightPaneOpen         bool
	ActiveRightTab        rightHubTab
	MountFormOpen         bool
	SessionMenuOpenID     string
	Repos                 []*projectRepoEntry
	ActiveRepoID          string
	ExpandedRepos         map[string]bool
	ExpandedTreeDirs      map[string]bool
	OpenFiles             []rightOpenFile
	ActiveOpenFile        string
	RightTerminals        []rightTerminalTab
	ActiveRightTermID     string
	NextTabSeq            int
	NextSessionSeq        int
	DiffMode              widgets.DiffMode
	SelectedDiffPath      string
	SelectedDiffStaged    bool
	DiffOldText           string
	DiffNewText           string
	SelectedCommitHash    string
	SelectedCommitDiff    string
	BranchNotice          string
	SelectedFilePath      string
	SelectedFileContent   string
	SelectedFileLang      string
	SelectedFileError     string
	PTYs                  map[string]*projectPTYHandle
	PTYSpawning           map[string]bool
	CommitNotice          string
	PRNotice              string
	MountError            string
	SessionStatusNotice   string
	SyncedRepoKeys        string
	RPCBootstrapped       bool
	Agents                []protocol.Agent
	Runtimes              []protocol.RuntimeInfo
	RuntimesProbed        bool
	RuntimesRefreshing    bool
	LastRuntimeSyncSeq    int64
	ActiveRuntime         string
	UserPickedRuntime     bool
	ActiveAgentID         string
	ActiveModel           string
	ActiveEffort          string
	ActivePermissionMode  protocol.SessionPermissionMode
	ActiveSessionUIKey    string
	SessionUI             map[string]*projectSessionUIState
	knownBridgeSessions   map[string]bool
	cachedPaneHas         bool
	cachedPaneRev         uint64
	cachedShellRev        uint64
	cachedPaneSessionID   string
	cachedPaneKey         string
	cachedPaneSnap        projectSessionPaneSnapshot
	cachedFeedSig         string
	cachedFeedEntries     []ChatFeedEntry
	LastSessionsSeq       int64
	StreamTasks           *kitcore.TaskGroup
	StreamSessionID       string
	StreamCancel          context.CancelFunc
	StreamPollInterval    time.Duration
	SessionWorking        map[string]bool
	RepoIssues            []protocol.Issue
	RepoNotes             []protocol.Note
	PendingAttachments    []string
	PendingAttachNames    []string
	AttachmentCache       map[string]*cachedAttachmentImage
	SlashCommands         []protocol.SessionSlashCommand
	SessionEvents         map[string][]protocol.SessionEvent
	SessionHasMore        map[string]bool
	SessionOldestSeq      map[string]int64
	SessionChildSteps     map[string][]protocol.SessionChildStep
	SessionSwarms         map[string]*protocol.SessionSwarmState
	ActiveChildConvID     string
	ResolvedRequests      map[string]bool
	PromptInputs          map[string]*myui.Signal[string]
	PromptErrors          map[string]string
	ActivePromptIndex     int
	CopiedKeys            map[string]bool
	EditingSeq            int64
	EditingPreview        string
	VerboseProcess        bool
	AutocompleteIdx       int
	AutocompleteDismissed string
	HistoryRecalled       string
	DraftBySessionID      map[string]string
	lastDraftSessionKey   string
	QueuedPrompts         []string
	HistoryIdx            int
	HistorySavedDraft     string
	ChatExpandedKeys      map[string]bool
	InteractionChoices    map[string]map[string]bool
	ChatFollowTail        bool
	ChatScroll            *myui.ScrollState
	ComposerFocusedSig    *myui.Signal[bool]
	lastFeedScrollSession string
	lastFeedScrollSig     string
	TelemetryOpen         bool
	ModelMenuOpen         bool
	ModeMenuOpen          bool
	ComposerFocused       bool
	TaskHudOpen           bool
	TaskHudPinned         bool
	SwarmOpen             bool
	SwarmTab              string
	SwarmSelectedMember   string
	SwarmAgentFilter      string
	SwarmBoardReversed    bool
	VoiceRecording        bool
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

func (st *projectsViewState) loadSessionEventsRPC(s *shell.Shell, sessionID string) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	limit := int64(200)
	reply, err := s.Bridge.Call(ctx, protocol.EndpointSessionEventList.Op(), protocol.SessionEventListInput{
		Id:    sessionID,
		Limit: &limit,
	})
	if err != nil || len(reply.Payload) == 0 {
		return
	}
	var page protocol.SessionEventPage
	if json.Unmarshal(reply.Payload, &page) != nil {
		return
	}
	if len(page.Events) > 0 {
		st.mu.Lock()
		st.SessionEvents[sessionID] = page.Events
		st.SessionHasMore[sessionID] = page.HasMore
		if page.OldestSeq != nil && *page.OldestSeq > 0 {
			st.SessionOldestSeq[sessionID] = *page.OldestSeq
		} else {
			st.SessionOldestSeq[sessionID] = page.Events[0].Seq
		}
		st.mu.Unlock()
	}
}

func (st *projectsViewState) loadEarlierSessionEventsRPC(s *shell.Shell, sessionID string) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	st.mu.Lock()
	oldest := st.SessionOldestSeq[sessionID]
	if oldest <= 0 {
		if existing := st.SessionEvents[sessionID]; len(existing) > 0 {
			oldest = existing[0].Seq
		}
	}
	st.mu.Unlock()
	if oldest <= 1 {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	limit := int64(200)
	reply, err := s.Bridge.Call(ctx, protocol.EndpointSessionEventList.Op(), protocol.SessionEventListInput{
		Id:        sessionID,
		BeforeSeq: &oldest,
		Limit:     &limit,
	})
	if err != nil || len(reply.Payload) == 0 {
		return
	}
	var page protocol.SessionEventPage
	if json.Unmarshal(reply.Payload, &page) != nil {
		return
	}
	st.mu.Lock()
	if len(page.Events) > 0 {
		existing := st.SessionEvents[sessionID]
		seen := make(map[int64]bool, len(page.Events)+len(existing))
		merged := make([]protocol.SessionEvent, 0, len(page.Events)+len(existing))
		for _, ev := range page.Events {
			if !seen[ev.Seq] {
				seen[ev.Seq] = true
				merged = append(merged, ev)
			}
		}
		for _, ev := range existing {
			if !seen[ev.Seq] {
				seen[ev.Seq] = true
				merged = append(merged, ev)
			}
		}
		st.SessionEvents[sessionID] = merged
		st.SessionOldestSeq[sessionID] = merged[0].Seq
	}
	st.SessionHasMore[sessionID] = page.HasMore
	if page.OldestSeq != nil && *page.OldestSeq > 0 {
		st.SessionOldestSeq[sessionID] = *page.OldestSeq
	}
	st.mu.Unlock()
	st.bump(s)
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

func (st *projectsViewState) closeWorkspaceSessionRPC(s *shell.Shell, repo *projectRepoEntry, tabID workspace.TabID, sessionID string) {
	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionCloseWorkspace.Op(), protocol.SessionCloseWorkspaceInput{Id: sessionID}); err != nil {
			s.NotifyError(locales.AgentsCloseWorkspace(), err)
			return
		}
	}
	var nextSID, nextRT, nextDraft, nextFile string
	switched := false
	st.mu.Lock()
	if sessionID != "" && st.SessionUI != nil {
		if closedUI := st.SessionUI["sess:"+sessionID]; closedUI != nil {
			for _, rt := range closedUI.RightTerminals {
				st.closePTYLocked(rt.TermID)
			}
		}
		delete(st.SessionUI, "sess:"+sessionID)
	}
	if st.StreamSessionID == sessionID && st.StreamCancel != nil {
		st.StreamCancel()
		st.StreamCancel = nil
		st.StreamSessionID = ""
	}
	if repo != nil {
		closed := repo.Layout.CloseTab(tabID)
		for _, ct := range closed {
			if ct.Kind.Kind == workspace.PaneTerminal && ct.Kind.TerminalID != "" {
				st.closePTYLocked(ct.Kind.TerminalID)
			}
		}
		if len(repo.Layout.Sessions) == 0 {
			repo.Layout.OpenChatSession("", st.defaultSessionUILocked("").ActiveRuntime, repo.Path, new("Antigravity"))
		}
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			nextSID = sw.SessionID()
			nextRT = sw.Chat.Kind.Runtime
		}
		targetKey := st.sessionKeyForRepoSessionLocked(repo, nextSID)
		if st.ActiveSessionUIKey == "sess:"+sessionID || st.ActiveRepoID == repo.ID {
			nextDraft, nextFile = st.restoreSessionUILocked(targetKey, nextRT)
			switched = true
		}
	}
	st.mu.Unlock()
	if switched {
		st.setWorkbenchSelectedSessionID(nextSID)
		if st.ChatDraft != nil {
			st.ChatDraft.Set(nextDraft)
		}
		if st.SelectedFileID != nil {
			st.SelectedFileID.Set(nextFile)
		}
	}
	st.bump(s)
}

func (st *projectsViewState) sendSessionPromptRPC(s *shell.Shell, repo *projectRepoEntry, text string) {
	st.sendSessionPromptWithAttachmentsRPC(s, repo, text, nil, true)
}

func (st *projectsViewState) sendSessionPromptWithAttachmentsRPC(s *shell.Shell, repo *projectRepoEntry, text string, extraAttachments []string, consumeComposer bool) {
	st.sendSessionPromptToSessionRPC(s, repo, "", text, extraAttachments, consumeComposer)
}

func (st *projectsViewState) sendSessionPromptToSessionRPC(s *shell.Shell, repo *projectRepoEntry, targetSID string, text string, extraAttachments []string, consumeComposer bool) {
	clean := strings.TrimSpace(text)
	if repo == nil {
		return
	}
	st.mu.Lock()
	sid := strings.TrimSpace(targetSID)
	if sid == "" {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
	}
	targetKey := st.sessionKeyForRepoSessionLocked(repo, sid)
	var attachments []string
	var attachNames []string
	if consumeComposer {
		if st.ActiveSessionUIKey == "" || st.ActiveSessionUIKey == targetKey {
			attachments = make([]string, len(st.PendingAttachments))
			copy(attachments, st.PendingAttachments)
			attachNames = make([]string, len(st.PendingAttachNames))
			copy(attachNames, st.PendingAttachNames)
		} else if ui := st.SessionUI[targetKey]; ui != nil {
			attachments = make([]string, len(ui.PendingAttachments))
			copy(attachments, ui.PendingAttachments)
			attachNames = make([]string, len(ui.PendingAttachNames))
			copy(attachNames, ui.PendingAttachNames)
		}
	}
	if len(extraAttachments) > 0 {
		attachments = append(attachments, extraAttachments...)
	}
	if clean == "" && len(attachments) == 0 {
		st.mu.Unlock()
		return
	}
	st.mu.Unlock()

	if sid == "" {
		sid = st.openWorkspaceSessionRPC(s, repo, "")
		st.mu.Lock()
		targetKey = st.sessionKeyForRepoSessionLocked(repo, sid)
		st.mu.Unlock()
	}

	req := protocol.SessionSendInput{
		Id:      sid,
		Text:    clean,
		SendKey: new(fmt.Sprintf("send-%d", time.Now().UnixNano())),
	}
	if len(attachments) > 0 {
		req.Attachments = &attachments
	}
	var ctxFiles []protocol.SessionContextFile
	for _, part := range ExtractDraftParts(clean) {
		if part.Kind == "file" && strings.TrimSpace(part.Label) != "" {
			ctxFiles = append(ctxFiles, protocol.SessionContextFile{Path: strings.TrimSpace(part.Label)})
		}
	}
	if len(ctxFiles) > 0 {
		req.ContextFiles = &ctxFiles
	}
	clearComposerForTargetLocked := func() {
		if ui := st.SessionUI[targetKey]; ui != nil {
			ui.PendingAttachments = nil
			ui.PendingAttachNames = nil
			ui.EditingSeq = 0
			ui.EditingPreview = ""
			ui.Draft = ""
		}
		if st.ActiveSessionUIKey == "" || st.ActiveSessionUIKey == targetKey {
			st.PendingAttachments = nil
			st.PendingAttachNames = nil
			st.EditingSeq = 0
			st.EditingPreview = ""
		}
	}
	sendOK := true
	stillActiveTarget := false
	if s != nil && s.Bridge != nil {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSend.Op(), req); err != nil {
			sendOK = false
			st.mu.Lock()
			st.SessionStatusNotice = err.Error()
			st.SessionWorking[sid] = false
			st.mu.Unlock()
		} else {
			st.mu.Lock()
			st.SessionWorking[sid] = true
			if consumeComposer {
				clearComposerForTargetLocked()
			}
			stillActiveTarget = st.ActiveSessionUIKey == "" || st.ActiveSessionUIKey == targetKey
			st.mu.Unlock()
			st.loadSessionEventsRPC(s, sid)
			st.ensureStreamPoller(s, sid)
		}
	} else if consumeComposer {
		st.mu.Lock()
		clearComposerForTargetLocked()
		stillActiveTarget = st.ActiveSessionUIKey == "" || st.ActiveSessionUIKey == targetKey
		st.mu.Unlock()
	}
	_ = attachNames
	if sendOK && consumeComposer && stillActiveTarget {
		st.ChatDraft.Set("")
	}
	st.bump(s)
}

func (st *projectsViewState) stopSessionRPC(s *shell.Shell, sessionID string) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	_, err := s.Bridge.Call(ctx, protocol.EndpointSessionStop.Op(), protocol.SessionStopInput{Id: sessionID})
	st.mu.Lock()
	st.SessionWorking[sessionID] = false
	if err != nil {
		st.SessionStatusNotice = err.Error()
	} else {
		st.SessionStatusNotice = locales.ProjectsStopRequested()
	}
	sameStream := st.StreamSessionID == sessionID
	st.mu.Unlock()
	if sameStream {
		st.stopStreamPoller()
	}
	st.bump(s)
}

func sessionEventsSignature(events []protocol.SessionEvent) string {
	if len(events) == 0 {
		return "0"
	}
	var h uint64 = 14695981039346656037
	mix := func(v uint64) {
		h ^= v
		h *= 1099511628211
	}
	for _, ev := range events {
		mix(uint64(ev.Seq))
		mix(uint64(ev.Revision))
		mix(uint64(len(ev.Text)))
		if ev.Output != nil {
			mix(uint64(len(*ev.Output)))
		}
		if ev.Ok != nil {
			if *ev.Ok {
				mix(2)
			} else {
				mix(1)
			}
		} else {
			mix(3)
		}
	}
	last := events[len(events)-1]
	return fmt.Sprintf("%d:%d:%x:%s", len(events), last.Seq, h, last.Type)
}

func sessionEndedByEvents(events []protocol.SessionEvent) bool {
	if len(events) == 0 {
		return false
	}
	last := events[len(events)-1]
	return last.Type == protocol.SessionEventTypeRunEnd || last.Type == protocol.SessionEventTypeRunError
}

func (st *projectsViewState) fetchSessionEventsAndWake(s *shell.Shell, sessionID string) (ended bool, callErr bool) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return false, true
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	limit := int64(200)
	reply, err := s.Bridge.Call(ctx, protocol.EndpointSessionEventList.Op(), protocol.SessionEventListInput{
		Id:    sessionID,
		Limit: &limit,
	})
	if err != nil {
		return false, true
	}
	if len(reply.Payload) == 0 {
		return false, false
	}
	var page protocol.SessionEventPage
	if json.Unmarshal(reply.Payload, &page) != nil || len(page.Events) == 0 {
		return false, false
	}
	ended = sessionEndedByEvents(page.Events)
	st.mu.Lock()
	prevSig := sessionEventsSignature(st.SessionEvents[sessionID])
	nextSig := sessionEventsSignature(page.Events)
	changed := prevSig != nextSig
	if changed {
		// Preserve any older prepended history events beyond the 200-event tail window.
		existing := st.SessionEvents[sessionID]
		if len(existing) > 0 && len(page.Events) > 0 && existing[0].Seq < page.Events[0].Seq {
			firstTail := page.Events[0].Seq
			prefix := make([]protocol.SessionEvent, 0, len(existing))
			for _, ev := range existing {
				if ev.Seq < firstTail {
					prefix = append(prefix, ev)
				}
			}
			st.SessionEvents[sessionID] = append(prefix, page.Events...)
		} else {
			st.SessionEvents[sessionID] = page.Events
			st.SessionHasMore[sessionID] = page.HasMore
			if page.OldestSeq != nil && *page.OldestSeq > 0 {
				st.SessionOldestSeq[sessionID] = *page.OldestSeq
			} else if len(page.Events) > 0 {
				st.SessionOldestSeq[sessionID] = page.Events[0].Seq
			}
		}
	}
	var nextQueued string
	var targetRepo *projectRepoEntry
	if ended {
		st.SessionWorking[sessionID] = false
		sessKey := "sess:" + sessionID
		activeKey := st.ActiveSessionUIKey
		if activeKey == "" {
			activeKey = st.activeSessionKeyLocked()
		}
		if activeKey == sessKey && len(st.QueuedPrompts) > 0 {
			nextQueued = st.QueuedPrompts[0]
			st.QueuedPrompts = st.QueuedPrompts[1:]
			if ui := st.SessionUI[sessKey]; ui != nil {
				ui.QueuedPrompts = append([]string(nil), st.QueuedPrompts...)
			}
			targetRepo = st.repoForSessionLocked(sessionID)
		} else if ui := st.SessionUI[sessKey]; ui != nil && len(ui.QueuedPrompts) > 0 {
			nextQueued = ui.QueuedPrompts[0]
			ui.QueuedPrompts = ui.QueuedPrompts[1:]
			targetRepo = st.repoForSessionLocked(sessionID)
		}
	}
	st.mu.Unlock()
	if nextQueued != "" && targetRepo != nil {
		st.runBackgroundTask("chat-queue-drain-"+sessionID, func(context.Context) {
			st.sendSessionPromptToSessionRPC(s, targetRepo, sessionID, nextQueued, nil, false)
		})
	}
	if changed || ended {
		st.wakeFromBackground(s)
	}
	return ended, false
}

func (st *projectsViewState) ensureStreamPoller(s *shell.Shell, sessionID string) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	st.mu.Lock()
	if st.StreamSessionID == sessionID && st.StreamCancel != nil {
		st.mu.Unlock()
		return
	}
	if st.StreamCancel != nil {
		st.StreamCancel()
		st.StreamCancel = nil
	}
	if st.StreamTasks == nil {
		st.StreamTasks = kitcore.NewTaskGroup(context.Background())
	}
	interval := st.StreamPollInterval
	if interval <= 0 {
		interval = 200 * time.Millisecond
	}
	pollCtx, cancel := context.WithCancel(context.Background())
	st.StreamSessionID = sessionID
	st.StreamCancel = cancel
	tg := st.StreamTasks
	st.mu.Unlock()

	startSeq := s.Bridge.Sessions().Seq
	tg.Go("projects-stream-poll-"+sessionID, func(ctx context.Context) {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		defer func() {
			st.mu.Lock()
			if st.StreamSessionID == sessionID {
				st.StreamSessionID = ""
				st.StreamCancel = nil
			}
			st.mu.Unlock()
		}()
		consecutiveErrors := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-pollCtx.Done():
				return
			case <-ticker.C:
				if s.RouteSig != nil && s.RouteSig.Peek() != shell.RouteProjects {
					continue
				}
				ended, callErr := st.fetchSessionEventsAndWake(s, sessionID)
				if ended {
					return
				}
				if callErr {
					consecutiveErrors++
					if consecutiveErrors >= 5 {
						st.mu.Lock()
						st.SessionWorking[sessionID] = false
						st.mu.Unlock()
						st.wakeFromBackground(s)
						return
					}
					continue
				}
				consecutiveErrors = 0
				// Stop polling cleanly once Bridge delivers a fresh snapshot reporting Resting/Closed.
				sessSlice := s.Bridge.Sessions()
				if sessSlice.Seq != startSeq {
					for _, sv := range sessSlice.Sessions {
						if sv.Id == sessionID && sv.Phase.Tag != protocol.PhaseKindWorking {
							st.mu.Lock()
							st.SessionWorking[sessionID] = false
							st.mu.Unlock()
							_, _ = st.fetchSessionEventsAndWake(s, sessionID)
							return
						}
					}
				}
			}
		}
	})
}

func (st *projectsViewState) stopStreamPoller() {
	st.mu.Lock()
	cancel := st.StreamCancel
	st.StreamCancel = nil
	st.StreamSessionID = ""
	st.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (st *projectsViewState) syncLiveSessionStreaming(s *shell.Shell, sessionID string) bool {
	if s == nil || s.Bridge == nil || sessionID == "" {
		st.stopStreamPoller()
		return false
	}
	sessSlice := s.Bridge.Sessions()
	var bridgeWorking, bridgeFound bool
	for _, sv := range sessSlice.Sessions {
		if sv.Id == sessionID {
			bridgeFound = true
			bridgeWorking = sv.Phase.Tag == protocol.PhaseKindWorking
			break
		}
	}

	st.mu.Lock()
	seqChanged := sessSlice.Seq != st.LastSessionsSeq
	if seqChanged {
		st.LastSessionsSeq = sessSlice.Seq
		if bridgeFound && !bridgeWorking {
			st.SessionWorking[sessionID] = false
		}
	}
	working := bridgeWorking || st.SessionWorking[sessionID]
	if st.StreamTasks == nil {
		st.StreamTasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := st.StreamTasks
	st.mu.Unlock()

	if seqChanged {
		tg.Go("projects-sse-sync-"+sessionID, func(_ context.Context) {
			_, _ = st.fetchSessionEventsAndWake(s, sessionID)
		})
	}
	if working {
		st.ensureStreamPoller(s, sessionID)
	} else {
		st.stopStreamPoller()
	}
	return working
}

func (st *projectsViewState) compactSessionRPC(s *shell.Shell, sessionID string) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	reply, err := s.Bridge.Call(ctx, protocol.EndpointSessionCompact.Op(), protocol.SessionCompactInput{Id: sessionID})
	st.mu.Lock()
	if err != nil {
		st.SessionStatusNotice = err.Error()
	} else {
		var res protocol.SessionCompactResult
		if json.Unmarshal(reply.Payload, &res) == nil && res.Summary != nil && *res.Summary != "" {
			st.SessionStatusNotice = *res.Summary
		} else {
			st.SessionStatusNotice = locales.ProjectsSessionContextCompacted()
		}
	}
	st.mu.Unlock()
	st.loadSessionEventsRPC(s, sessionID)
	st.bump(s)
}

func (st *projectsViewState) refreshRuntimesRPC(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	reply, err := s.Bridge.Call(ctx, protocol.EndpointRuntimeRefresh.Op(), nil)
	if err == nil && len(reply.Payload) > 0 {
		var runtimes []protocol.RuntimeInfo
		if json.Unmarshal(reply.Payload, &runtimes) == nil {
			st.mu.Lock()
			st.Runtimes = runtimes
			if rtID, defModel := PickPreferredRuntime(runtimes, st.ActiveRuntime, st.UserPickedRuntime); rtID != "" {
				st.ActiveRuntime = rtID
				if defModel != "" && !st.UserPickedRuntime {
					st.ActiveModel = defModel
				}
			}
			st.SessionStatusNotice = fmt.Sprintf("%s (%d)", locales.ProjectsRefreshedRuntimes(), len(runtimes))
			st.mu.Unlock()
		}
	}
	st.bump(s)
}

func (st *projectsViewState) cachedAttachmentImage(id string) *cachedAttachmentImage {
	if id == "" {
		return nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.AttachmentCache == nil {
		return nil
	}
	return st.AttachmentCache[id]
}

func (st *projectsViewState) cacheAttachmentImageLocked(id, name, mimeType string, raw []byte) {
	if id == "" || len(raw) == 0 || !strings.HasPrefix(strings.ToLower(mimeType), "image/") {
		return
	}
	imgSrc, err := myui.DecodeImage(raw)
	if err != nil || imgSrc == nil {
		return
	}
	if st.AttachmentCache == nil {
		st.AttachmentCache = make(map[string]*cachedAttachmentImage)
	}
	if len(st.AttachmentCache) >= 48 {
		for k := range st.AttachmentCache {
			delete(st.AttachmentCache, k)
			break
		}
	}
	copied := make([]byte, len(raw))
	copy(copied, raw)
	st.AttachmentCache[id] = &cachedAttachmentImage{
		Name:   name,
		Mime:   mimeType,
		Raw:    copied,
		Source: imgSrc,
	}
}

func (st *projectsViewState) attachBytesRPC(s *shell.Shell, name, mimeType string, raw []byte) {
	if s == nil || s.Bridge == nil || len(raw) == 0 {
		return
	}
	if strings.TrimSpace(name) == "" {
		name = "attachment"
	}
	if strings.TrimSpace(mimeType) == "" {
		mimeType = http.DetectContentType(raw)
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
	}
	st.mu.Lock()
	targetKey := st.ActiveSessionUIKey
	if targetKey == "" {
		targetKey = st.activeSessionKeyLocked()
	}
	st.mu.Unlock()
	ctx, cancel := rpcTimeoutCtx()
	reply, callErr := s.Bridge.Call(ctx, protocol.EndpointAttachmentCreate.Op(), protocol.AttachmentUpload{
		Name: name,
		Type: mimeType,
		Data: base64.StdEncoding.EncodeToString(raw),
	})
	cancel()
	st.mu.Lock()
	if callErr != nil {
		st.SessionStatusNotice = callErr.Error()
	} else {
		var att struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(reply.Payload, &att) == nil && att.ID != "" {
			st.ensureSessionUIMapLocked()
			if st.ActiveSessionUIKey == "" || st.ActiveSessionUIKey == targetKey {
				st.PendingAttachments = append(st.PendingAttachments, att.ID)
				st.PendingAttachNames = append(st.PendingAttachNames, name)
			}
			if targetKey != "" {
				ui := st.SessionUI[targetKey]
				if ui == nil {
					ui = st.defaultSessionUILocked("")
					st.SessionUI[targetKey] = ui
				}
				ui.PendingAttachments = append(ui.PendingAttachments, att.ID)
				ui.PendingAttachNames = append(ui.PendingAttachNames, name)
			}
			st.cacheAttachmentImageLocked(att.ID, name, mimeType, raw)
		}
		st.SessionStatusNotice = fmt.Sprintf("%s: %s", locales.ProjectsAttached(), name)
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) attachPickedFilesRPC(s *shell.Shell, paths []string) {
	if s == nil || s.Bridge == nil || len(paths) == 0 {
		return
	}
	for _, fp := range paths {
		raw, err := os.ReadFile(fp)
		if err != nil {
			st.mu.Lock()
			st.SessionStatusNotice = err.Error()
			st.mu.Unlock()
			st.bump(s)
			continue
		}
		name := filepath.Base(fp)
		mimeType := http.DetectContentType(raw)
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		st.attachBytesRPC(s, name, mimeType, raw)
	}
}

func (st *projectsViewState) attachCurrentFileRPC(s *shell.Shell, repo *projectRepoEntry) {
	if s == nil || s.Bridge == nil {
		return
	}
	if s.PickFilesAsync(locales.ProjectsAttachFiles(), true, func(paths []string) {
		st.attachPickedFilesRPC(s, paths)
	}) {
		return
	}
	st.mu.Lock()
	targetKey := st.ActiveSessionUIKey
	if targetKey == "" {
		targetKey = st.activeSessionKeyLocked()
	}
	fp := st.SelectedFilePath
	content := st.SelectedFileContent
	st.mu.Unlock()

	name := "workspace-context.txt"
	if fp != "" {
		name = filepath.Base(fp)
	}
	if content == "" && repo != nil {
		content = fmt.Sprintf("repo=%s branch=%s path=%s", repo.Name, repo.Branch, repo.Path)
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	reply, err := s.Bridge.Call(ctx, protocol.EndpointAttachmentCreate.Op(), protocol.AttachmentUpload{
		Name: name,
		Type: "text/plain",
		Data: base64.StdEncoding.EncodeToString([]byte(content)),
	})
	st.mu.Lock()
	if err != nil {
		st.SessionStatusNotice = err.Error()
	} else {
		var att struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(reply.Payload, &att) == nil && att.ID != "" {
			st.ensureSessionUIMapLocked()
			if st.ActiveSessionUIKey == "" || st.ActiveSessionUIKey == targetKey {
				st.PendingAttachments = append(st.PendingAttachments, att.ID)
				st.PendingAttachNames = append(st.PendingAttachNames, name)
			}
			if targetKey != "" {
				ui := st.SessionUI[targetKey]
				if ui == nil {
					ui = st.defaultSessionUILocked("")
					st.SessionUI[targetKey] = ui
				}
				ui.PendingAttachments = append(ui.PendingAttachments, att.ID)
				ui.PendingAttachNames = append(ui.PendingAttachNames, name)
			}
		}
		st.SessionStatusNotice = fmt.Sprintf("%s: %s", locales.ProjectsAttached(), name)
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) loadChildTranscriptRPC(s *shell.Shell, sessionID, convID string) {
	if s == nil || s.Bridge == nil || sessionID == "" || convID == "" {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	limit := int64(50)
	reply, err := s.Bridge.Call(ctx, protocol.EndpointSessionChildTranscript.Op(), protocol.SessionChildTranscriptInput{
		Id:             sessionID,
		ConversationId: convID,
		Limit:          &limit,
	})
	if err != nil || len(reply.Payload) == 0 {
		return
	}
	var tr protocol.SessionChildTranscript
	if json.Unmarshal(reply.Payload, &tr) == nil {
		st.mu.Lock()
		st.SessionChildSteps[convID] = tr.Steps
		st.ensureSessionUIMapLocked()
		sessKey := "sess:" + sessionID
		if ui := st.SessionUI[sessKey]; ui != nil {
			ui.ActiveChildConvID = convID
		}
		activeKey := st.ActiveSessionUIKey
		if activeKey == "" {
			activeKey = st.activeSessionKeyLocked()
		}
		if activeKey == sessKey {
			st.ActiveChildConvID = convID
		}
		st.mu.Unlock()
		st.bump(s)
	}
}

func (st *projectsViewState) promptInputSignal(kind, requestID string) *myui.Signal[string] {
	key := kind + ":" + requestID
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.PromptInputs == nil {
		st.PromptInputs = make(map[string]*myui.Signal[string])
	}
	if sig, ok := st.PromptInputs[key]; ok {
		return sig
	}
	sig := myui.NewSignal("")
	st.PromptInputs[key] = sig
	return sig
}

func (st *projectsViewState) clearPromptStateLocked(requestID string) {
	delete(st.PromptErrors, requestID)
	delete(st.InteractionChoices, requestID)
	delete(st.PromptInputs, "interaction:"+requestID)
	delete(st.PromptInputs, "plan:"+requestID)
	delete(st.PromptInputs, "perm_deny:"+requestID)
}

func (st *projectsViewState) runBackgroundTask(name string, fn func(context.Context)) {
	st.mu.Lock()
	if st.StreamTasks == nil {
		st.StreamTasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := st.StreamTasks
	st.mu.Unlock()
	tg.Go(name, fn)
}

func (st *projectsViewState) flashCopied(s *shell.Shell, key string) {
	if key == "" {
		return
	}
	st.mu.Lock()
	if st.CopiedKeys == nil {
		st.CopiedKeys = make(map[string]bool)
	}
	st.CopiedKeys[key] = true
	st.mu.Unlock()
	st.bump(s)
	st.runBackgroundTask("chat-copy-reset-"+key, func(ctx context.Context) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(1500 * time.Millisecond):
		}
		st.mu.Lock()
		delete(st.CopiedKeys, key)
		st.mu.Unlock()
		st.wakeFromBackground(s)
	})
}

func (st *projectsViewState) respondPermissionRPC(s *shell.Shell, sessionID, requestID string, decision protocol.SessionPermissionDecision, message string) bool {
	if s == nil || s.Bridge == nil || sessionID == "" || requestID == "" {
		return false
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	payload := protocol.SessionRespondPermissionInput{
		Id:        sessionID,
		RequestId: requestID,
		Decision:  decision,
	}
	if trimmed := strings.TrimSpace(message); trimmed != "" {
		payload.Message = new(trimmed)
	}
	if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionRespondPermission.Op(), payload); err != nil {
		st.mu.Lock()
		if st.PromptErrors == nil {
			st.PromptErrors = make(map[string]string)
		}
		st.PromptErrors[requestID] = err.Error()
		st.mu.Unlock()
		st.bump(s)
		return false
	}
	st.mu.Lock()
	st.ResolvedRequests[requestID] = true
	st.clearPromptStateLocked(requestID)
	st.mu.Unlock()
	st.loadSessionEventsRPC(s, sessionID)
	st.bump(s)
	return true
}

func (st *projectsViewState) respondPermissionBatchAsync(s *shell.Shell, sessionID string, perms []protocol.SessionPermissionRequest, decision protocol.SessionPermissionDecision) {
	if s == nil || s.Bridge == nil || sessionID == "" || len(perms) == 0 {
		return
	}
	batch := append([]protocol.SessionPermissionRequest(nil), perms...)
	st.runBackgroundTask("chat-perm-batch-"+sessionID, func(context.Context) {
		for _, perm := range batch {
			if perm.Plan != nil && strings.TrimSpace(*perm.Plan) != "" {
				continue
			}
			ctx, cancel := rpcTimeoutCtx()
			_, err := s.Bridge.Call(ctx, protocol.EndpointSessionRespondPermission.Op(), protocol.SessionRespondPermissionInput{
				Id:        sessionID,
				RequestId: perm.RequestId,
				Decision:  decision,
			})
			cancel()
			st.mu.Lock()
			if err != nil {
				if st.PromptErrors == nil {
					st.PromptErrors = make(map[string]string)
				}
				st.PromptErrors[perm.RequestId] = err.Error()
			} else {
				st.ResolvedRequests[perm.RequestId] = true
				st.clearPromptStateLocked(perm.RequestId)
			}
			st.mu.Unlock()
		}
		st.loadSessionEventsRPC(s, sessionID)
		st.wakeFromBackground(s)
	})
}

func (st *projectsViewState) respondInteractionRPC(s *shell.Shell, sessionID, requestID, text string, cancelled bool) bool {
	if s == nil || s.Bridge == nil || sessionID == "" || requestID == "" {
		return false
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	req := protocol.SessionRespondInteractionInput{
		Id:        sessionID,
		RequestId: requestID,
		Cancelled: new(cancelled),
	}
	if !cancelled && strings.TrimSpace(text) != "" {
		req.Text = new(strings.TrimSpace(text))
	}
	if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionRespondInteraction.Op(), req); err != nil {
		st.mu.Lock()
		if st.PromptErrors == nil {
			st.PromptErrors = make(map[string]string)
		}
		st.PromptErrors[requestID] = err.Error()
		st.mu.Unlock()
		st.bump(s)
		return false
	}
	st.mu.Lock()
	st.ResolvedRequests[requestID] = true
	st.clearPromptStateLocked(requestID)
	st.mu.Unlock()
	st.InteractionReplyInput.Set("")
	st.loadSessionEventsRPC(s, sessionID)
	st.bump(s)
	return true
}

func renderProjectsView(w *Workbench, s *shell.Shell) {
	p := s.Env.Palette
	st := projectsStateFor(w)
	winCtx := myui.Current()

	st.scheduleBootstrap(s)
	st.scheduleRuntimesSync(s, false)

	syncAndHydrate := func() *projectRepoEntry {
		if s != nil {
			trackSeqSig(s.SessionsSeq)
			trackSeqSig(s.BoardSeq)
			trackShellRev(s)
		}
		if st.rev != nil {
			_ = st.rev.Get()
		}
		st.mu.Lock()
		pendingDiff := st.syncReposFromBridgeLocked(s)
		activeRepo := st.activeRepoLocked()
		needActiveHydrate := activeRepo != nil && !activeRepo.GitLoaded && !activeRepo.DiskLoading
		st.mu.Unlock()
		st.applyPendingDiffLoad(pendingDiff)
		if needActiveHydrate {
			st.scheduleRepoDiskRefresh(s, activeRepo)
		}
		return activeRepo
	}

	myui.Row().
		Label("projects-view").
		Style(
			style.Grow(1),
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.Background(p.Page),
			style.Overflow(style.Clip),
		).
		Children(func() {
			// Column 1: Left 256px warm Papertrails Sidebar — Repo -> Sessions
			myui.Dynamic(func() {
				activeRepo := syncAndHydrate()
				st.mu.Lock()
				sidebarVisible := st.SidebarVisible
				mountFormOpen := st.MountFormOpen
				mountError := st.MountError
				repos := make([]*projectRepoEntry, len(st.Repos))
				copy(repos, st.Repos)
				st.mu.Unlock()
				if sidebarVisible {
					renderProjectsSidebar(p, s, st, repos, activeRepo, mountFormOpen, mountError)
				}
			})

			// Column 2: Center Dedicated Main Chat Area (44px Session Header + persistent WorkspaceChatPane)
			myui.Column().
				Label("projects-main-stage").
				Style(
					style.Grow(1),
					style.MinWidth(0),
					style.Height(style.Percent(100)),
					style.Background(p.Page),
					style.Overflow(style.Clip),
				).
				Children(func() {
					myui.Dynamic(func() {
						activeRepo := syncAndHydrate()
						st.mu.Lock()
						sidebarVisible := st.SidebarVisible
						rightPaneOpen := st.RightPaneOpen
						activeRightTab := st.ActiveRightTab
						if activeRightTab == "" {
							activeRightTab = rightTabFiles
						}
						st.mu.Unlock()
						renderProjectsTopBar(p, s, st, activeRepo, sidebarVisible, rightPaneOpen, activeRightTab)
					})

					myui.DynamicOn(func() bool {
						return syncAndHydrate() != nil
					}, func(hasRepo bool) {
						if !hasRepo {
							myui.Dynamic(func() {
								_ = syncAndHydrate()
								renderProjectsEmptyState(p, s, st)
							})
							return
						}
						myui.Column().
							Label("workspace-primary-chat").
							Style(
								style.Grow(1),
								style.MinHeight(0),
								style.Width(style.Percent(100)),
								style.Background(p.Page),
								style.Overflow(style.Clip),
							).
							Children(func() {
								renderProjectSessionPane(p, s, st)
							})
					})
				})

			// Column 3: Right Multi-Tab Hub (文件 · 变更 N · 分支 · 提交 · 终端 · 轨迹)
			// Mounted via DynamicOn so live Ghostty terminals stay mounted across s.Bump() ticks.
			// Auto-collapse on compact windows (<1100px) so the main session pane stays readable (VV-075).
			myui.DynamicOn(func() bool {
				activeRepo := syncAndHydrate()
				winW := windowWidthOf(winCtx)
				st.mu.Lock()
				open := activeRepo != nil && st.RightPaneOpen
				st.mu.Unlock()
				if winW > 0 && winW < 1100 {
					return false
				}
				return open
			}, func(open bool) {
				if !open {
					return
				}
				renderRightHubPane(p, s, st)
			})
		})
}

func renderProjectsSidebar(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repos []*projectRepoEntry,
	activeRepo *projectRepoEntry,
	mountFormOpen bool,
	mountError string,
) {
	st.mu.Lock()
	anyExpanded := false
	for _, r := range repos {
		if st.ExpandedRepos[r.ID] {
			anyExpanded = true
			break
		}
	}
	st.mu.Unlock()

	myui.Column().
		Label("projects-sidebar").
		Style(
			style.Width(256),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		Children(func() {
			// 44px Sidebar Header: [sidebar] 项目 | [collapseAll] [repos] [folder]
			myui.Row().
				DragWindow().
				Style(
					style.Height(44),
					style.Width(style.Percent(100)),
					style.NoShrink(true),
					style.PaddingX(10),
					style.Gap(6),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						components.IconToggleButton("sidebar", 14, locales.ProjectsCollapseSidebar(), false, p).
							Label("sidebar-toggle").
							OnClick(func() {
								st.mu.Lock()
								st.SidebarVisible = false
								st.mu.Unlock()
								st.bump(s)
							})
						myui.Text(locales.ProjectsProjects()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(13),
							style.FontWeight(600),
							style.TextColor(p.Ink),
							style.NoWrap(true),
						)
					})
					myui.Row().Style(style.Align(style.Center), style.Gap(2)).Children(func() {
						if len(repos) > 0 {
							foldIcon := "collapseAll"
							foldTip := locales.ProjectsCollapseAllRepos()
							if !anyExpanded {
								foldIcon = "expandAll"
								foldTip = locales.ProjectsExpandAllRepos()
							}
							components.IconToggleButton(foldIcon, 13, foldTip, false, p).
								Label("sidebar-fold-all").
								OnClick(func() {
									st.mu.Lock()
									next := !anyExpanded
									for _, r := range repos {
										st.ExpandedRepos[r.ID] = next
									}
									st.mu.Unlock()
									st.bump(s)
								})
						}
						components.IconToggleButton("repos", 13, locales.ProjectsManageRefreshRepos(), false, p).
							Label("sidebar-manage-repos").
							OnClick(func() {
								st.fetchRepoListRPC(s)
								if activeRepo != nil {
									st.refreshRepoDiskState(activeRepo)
								}
								st.bump(s)
							})
						components.IconToggleButton("folder", 13, locales.ProjectsMountLocalRepo(), mountFormOpen, p).
							Label("sidebar-add-repo").
							OnClick(func() {
								st.mu.Lock()
								st.MountFormOpen = !st.MountFormOpen
								st.MountError = ""
								st.mu.Unlock()
								st.bump(s)
							})
					})
				})

			// Inline mount repository form (only shown when user clicks folder icon)
			if mountFormOpen {
				myui.Column().
					Label("projects-mount-form").
					Style(
						style.Margin(8, 8, 4, 8),
						style.Padding(8),
						style.Gap(6),
						style.Radius(8),
						style.Background(p.Elevated),
						style.BorderWidth(1),
						style.BorderColor(p.LineStrong),
						style.NoShrink(true),
					).
					Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
							myui.Text(locales.ProjectsMountLocalGitRepository()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.FontWeight(500),
								style.TextColor(p.Ink),
							)
							components.CompactIconButton("folder", locales.ProjectsBrowseFolder(), components.CompactToneDefault, p).
								Label("projects-pick-folder").
								OnClick(func() {
									if s.Host != nil && s.Host.MainWindow() != nil {
										if picked, err := platform.PickFolder(locales.ProjectsSelectLocalGitRepository()); err == nil && picked != "" {
											st.MountPathInput.Set(picked)
											st.bump(s)
										}
									}
								})
						})
						components.TextField(st.MountPathInput, locales.ProjectsAbsolutePathToRepo(), p)
						if mountError != "" {
							myui.Text(mountError).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.TextColor(p.Berry),
							)
						}
						myui.Row().Style(style.Gap(6), style.Justify(style.End)).Children(func() {
							components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).OnClick(func() {
								st.mu.Lock()
								st.MountFormOpen = false
								st.MountError = ""
								st.mu.Unlock()
								st.bump(s)
							})
							components.ActionButton(locales.ProjectsMount(), components.ButtonPrimary, p).
								Label("projects-mount-confirm").
								OnClick(func() {
									raw := strings.TrimSpace(st.MountPathInput.Get())
									st.mountRepoPath(s, raw)
								})
						})
					})
			}

			// Scrollable Repo -> Sessions Tree (straight below 44px header; generous breathing room)
			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Padding(8, 8, 14, 8), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
					if len(repos) == 0 {
						myui.Text(locales.ProjectsNoMountedRepositoriesClick()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(400),
							style.TextColor(p.Faint),
							style.Padding(10),
						)
						return
					}
					for _, repo := range repos {
						renderSidebarRepoGroup(p, s, st, repo, activeRepo != nil && activeRepo.ID == repo.ID)
					}
				})
			}).Style(style.Grow(1), style.MinHeight(0))
		})
}

func renderSidebarRepoGroup(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	isActiveRepo bool,
) {
	st.mu.Lock()
	expanded := st.ExpandedRepos[repo.ID]
	activeSessionIdx := repo.Layout.ActiveSession
	sessionsCopy := make([]workspace.SessionWorkspace, len(repo.Layout.Sessions))
	copy(sessionsCopy, repo.Layout.Sessions)
	worktrees := make([]projectWorktreeItem, len(repo.Worktrees))
	copy(worktrees, repo.Worktrees)
	menuOpenID := st.SessionMenuOpenID
	workingMap := make(map[string]bool, len(st.SessionWorking))
	maps.Copy(workingMap, st.SessionWorking)
	st.mu.Unlock()

	parentHint := filepath.Base(filepath.Dir(repo.Path))
	if parentHint == "." || parentHint == "/" || parentHint == repo.Name {
		parentHint = ""
	}

	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(3)).Children(func() {
		// Top level = Project (bound to 1 repo): Line 1 = Name + parentHint + `+`; Line 2 = path + ⑂ branch
		rowBg := style.Transparent
		if isActiveRepo && !expanded {
			rowBg = p.Selected
		}
		myui.Row().
			Label("workspace-repo-"+repo.Name).
			Style(
				style.Width(style.Percent(100)),
				style.MinHeight(46),
				style.Padding(7, 6, 7, 8),
				style.Gap(6),
				style.Align(style.Start),
				style.Radius(7),
				style.Background(rowBg),
				style.Hover(style.Background(p.Hover)),
			).
			Children(func() {
				if isActiveRepo && !expanded {
					myui.Box().Style(
						style.Width(2),
						style.Height(18),
						style.MarginTop(2),
						style.Radius(1),
						style.Background(p.Accent),
						style.NoShrink(true),
					)
				}

				// Clickable project header (toggles expand + activates project)
				myui.ButtonBase().
					Label("repo-"+repo.Name).
					Style(
						style.Direction(style.Horizontal),
						style.Grow(1),
						style.MinWidth(0),
						style.Gap(8),
						style.Align(style.Start),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						if isActiveRepo {
							st.mu.Lock()
							st.ExpandedRepos[repo.ID] = !st.ExpandedRepos[repo.ID]
							st.mu.Unlock()
							st.bump(s)
						} else {
							st.selectRepo(s, repo)
						}
					}).
					Children(func() {
						iconCol := p.Muted
						if isActiveRepo {
							iconCol = p.Accent
						} else if expanded {
							iconCol = p.Ink
						}
						myui.Box().Style(style.PaddingTop(2), style.NoShrink(true)).Children(func() {
							components.Icon("repos", 14, iconCol)
						})
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
							myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(5)).Children(func() {
								myui.Text(repo.Name).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(13),
									style.FontWeight(600),
									style.TextColor(p.Ink),
									style.NoWrap(true),
								)
								if parentHint != "" {
									myui.Text(projectsTruncateRunes(parentHint, 10)).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11),
										style.FontWeight(400),
										style.TextColor(p.Faint),
										style.NoWrap(true),
									)
								}
							})
							myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
								myui.Text(compactMiddlePath(repo.Path, 20)).Style(
									style.Grow(1),
									style.MinWidth(0),
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(10.5),
									style.FontWeight(400),
									style.TextColor(p.Faint),
									style.NoWrap(true),
									style.Overflow(style.Clip),
								)
								if repo.Branch != "" {
									myui.Row().
										Style(
											style.Align(style.Center),
											style.Gap(2.5),
											style.Padding(1, 5, 1, 4),
											style.Radius(4),
											style.Background(p.Page),
											style.BorderWidth(1),
											style.BorderColor(p.Line),
											style.NoShrink(true),
										).
										Children(func() {
											components.Icon("branch", 9.5, p.Faint)
											myui.Text(projectsTruncateRunes(repo.Branch, 11)).Style(
												style.Font(components.DefaultTypography.Mono),
												style.FontSize(10),
												style.FontWeight(400),
												style.TextColor(p.Muted),
												style.NoWrap(true),
											)
										})
								}
							})
						})
					})

				// Compact + button to open a new session in this project
				myui.ButtonBase().
					Label("sidebar-new-chat-repo-"+repo.Name).
					Tooltip(locales.ProjectsNewSession()).
					Style(
						style.Width(22),
						style.Height(22),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(5),
						style.Cursor(style.CursorPointer),
						style.NoShrink(true),
						style.Hover(style.Background(p.Selected)),
					).
					OnClick(func() {
						curDraft := st.ChatDraft.Peek()
						st.mu.Lock()
						st.saveActiveSessionUILocked(curDraft)
						st.ActiveRepoID = repo.ID
						st.ExpandedRepos[repo.ID] = true
						st.mu.Unlock()
						st.openWorkspaceSessionRPC(s, repo, "")
					}).
					Children(func() {
						components.Icon("add", 12, p.Muted)
					})
			})

		// Second level = Sessions directly under Project (pure 2-level tree; zero intermediate worktree rows!)
		if expanded {
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(3), style.PaddingTop(1)).Children(func() {
				renderSidebarSessionsList(p, s, st, repo, worktrees, isActiveRepo, activeSessionIdx, sessionsCopy, menuOpenID, workingMap, 16)
			})
		}
	})
}

func resolveSessionDiffBranch(sessCwd, primaryBranch string, worktrees []projectWorktreeItem) string {
	if sessCwd == "" || len(worktrees) <= 1 {
		return ""
	}
	cleanCwd := filepath.Clean(sessCwd)
	resolvedCwd, _ := filepath.EvalSymlinks(cleanCwd)
	for _, wt := range worktrees {
		cleanWT := filepath.Clean(wt.Path)
		resolvedWT, _ := filepath.EvalSymlinks(cleanWT)
		if cleanWT == cleanCwd || (resolvedCwd != "" && resolvedWT == resolvedCwd) {
			if wt.Branch != "" && wt.Branch != primaryBranch {
				return wt.Branch
			}
			return ""
		}
	}
	return ""
}

func renderSidebarSessionsList(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	worktrees []projectWorktreeItem,
	isActiveRepo bool,
	activeSessionIdx int,
	sessions []workspace.SessionWorkspace,
	menuOpenID string,
	workingMap map[string]bool,
	indentLeft float32,
) {
	for idx, sw := range sessions {
		sIdx := idx
		chatTab := sw.Chat
		sid := sw.SessionID()
		rowKey := fmt.Sprintf("%s-%d", repo.ID, sIdx)
		if sid != "" {
			rowKey = sid
		}
		rt := chatTab.Kind.Runtime
		title := "Antigravity"
		if chatTab.Kind.Title != nil && *chatTab.Kind.Title != "" {
			title = *chatTab.Kind.Title
		} else if rt != "" && rt != "antigravity" && rt != "agy" {
			title = rt
		}
		sessSelected := isActiveRepo && activeSessionIdx == sIdx
		isWorking := workingMap[sid]
		sBg := style.Transparent
		if sessSelected {
			sBg = p.Selected
		}

		rowAttrs := []style.Attr{
			style.Width(style.Percent(100)),
			style.Height(30),
			style.Padding(0, 6, 0, indentLeft),
			style.Gap(6),
			style.Align(style.Center),
			style.Radius(6),
			style.Background(sBg),
		}
		if sessSelected {
			rowAttrs = append(rowAttrs, style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}))
		} else {
			rowAttrs = append(rowAttrs, style.Hover(style.Background(p.Hover)))
		}

		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
			myui.Row().
				Label("sidebar-session-row-"+rowKey).
				Style(rowAttrs...).
				Children(func() {
					myui.ButtonBase().
						Label("project-session-"+repo.Name+"-"+fmt.Sprintf("%d", sIdx)).
						Style(
							style.Direction(style.Horizontal),
							style.Grow(1),
							style.MinWidth(0),
							style.Height(28),
							style.Gap(7),
							style.Align(style.Center),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							curDraft := st.ChatDraft.Peek()
							st.mu.Lock()
							st.saveActiveSessionUILocked(curDraft)
							st.ActiveRepoID = repo.ID
							st.SessionMenuOpenID = ""
							repo.Layout.Activate(chatTab.ID)
							wtChanged := false
							if sessCwd := strings.TrimSpace(sw.CWD()); sessCwd != "" {
								cleanCwd := filepath.Clean(sessCwd)
								if info, err := os.Stat(cleanCwd); err == nil && info.IsDir() {
									if filepath.Clean(repo.ActiveWorktree) != cleanCwd {
										repo.ActiveWorktree = cleanCwd
										st.SelectedCommitHash = ""
										st.SelectedCommitDiff = ""
										st.DiffOldText = ""
										st.DiffNewText = ""
										clear(st.ExpandedTreeDirs)
										wtChanged = true
									}
								}
							}
							targetKey := st.sessionKeyForRepoSessionLocked(repo, sid)
							nextDraft, nextFile := st.restoreSessionUILocked(targetKey, sw.Chat.Kind.Runtime)
							st.mu.Unlock()
							st.setWorkbenchSelectedSessionID(sid)
							if st.ChatDraft != nil {
								st.ChatDraft.Set(nextDraft)
							}
							if st.SelectedFileID != nil {
								st.SelectedFileID.Set(nextFile)
							}
							if wtChanged {
								st.scheduleRepoDiskRefresh(s, repo)
							}
							if sid != "" {
								if platform.IsAppRunning() {
									st.mu.Lock()
									tg := st.ensureTasksLocked()
									st.mu.Unlock()
									tg.Go("projects-session-events-"+sid, func(_ context.Context) {
										_, _ = st.fetchSessionEventsAndWake(s, sid)
									})
								} else {
									st.loadSessionEventsRPC(s, sid)
								}
							}
							st.bump(s)
						}).
						Children(func() {
							renderRuntimeEmblem(p, rt, sessSelected, isWorking)
							weight := style.Weight(400)
							fg := p.Muted
							if sessSelected {
								weight = style.Weight(500)
								fg = p.Ink
							}
							myui.Text(title).Style(
								style.Grow(1),
								style.MinWidth(0),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13),
								style.FontWeight(weight),
								style.TextColor(fg),
								style.NoWrap(true),
								style.Overflow(style.Clip),
							)
							if diffBranch := resolveSessionDiffBranch(chatTab.Kind.CWD, repo.Branch, worktrees); diffBranch != "" {
								myui.Row().Style(style.Align(style.Center), style.Gap(2), style.NoShrink(true)).Children(func() {
									components.Icon("branch", 10, p.Faint)
									myui.Text(projectsTruncateRunes(diffBranch, 10)).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(10),
										style.TextColor(p.Faint),
										style.NoWrap(true),
									)
								})
							}
						})

					// Subtle ⋯ session context menu trigger
					myui.ButtonBase().
						Label("sidebar-session-more-"+rowKey).
						Tooltip(locales.ProjectsSessionActions()).
						Style(
							style.Width(20),
							style.Height(20),
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Radius(4),
							style.Cursor(style.CursorPointer),
							style.NoShrink(true),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							st.mu.Lock()
							if st.SessionMenuOpenID == rowKey {
								st.SessionMenuOpenID = ""
							} else {
								st.SessionMenuOpenID = rowKey
							}
							st.mu.Unlock()
							st.bump(s)
						}).
						Children(func() {
							components.Icon("more", 12, p.Faint)
						})
				})

			// Inline 5-item Session Action Popover
			if menuOpenID == rowKey {
				myui.Column().
					Label("sidebar-session-menu-"+rowKey).
					Style(
						style.Margin(0, 6, 4, indentLeft),
						style.Padding(4),
						style.Gap(2),
						style.Radius(8),
						style.Background(p.Elevated),
						style.BorderWidth(1),
						style.BorderColor(p.LineStrong),
					).
					Children(func() {
						sessionMenuItem(p, "log", locales.ProjectsOpenTrajectory(), "session-action-trajectory-"+rowKey, func() {
							st.mu.Lock()
							st.ActiveRepoID = repo.ID
							st.SessionMenuOpenID = ""
							st.RightPaneOpen = true
							st.ActiveRightTab = rightTabTrajectory
							repo.Layout.Activate(chatTab.ID)
							st.mu.Unlock()
							if sid != "" {
								st.loadSessionEventsRPC(s, sid)
							}
							st.bump(s)
						})
						sessionMenuItem(p, "terminal", locales.ProjectsNewTerminalHere(), "session-action-terminal-"+rowKey, func() {
							st.openNewRightTerminal(p, s, repo)
						})
						sessionMenuItem(p, "folder", locales.ProjectsRevealInFinder(), "session-action-finder-"+rowKey, func() {
							st.mu.Lock()
							st.SessionMenuOpenID = ""
							st.mu.Unlock()
							wt := repo.ActiveWorktree
							if wt == "" {
								wt = repo.Path
							}
							_ = platform.RevealInFileManager(wt)
							st.bump(s)
						})
						sessionMenuItem(p, "copy", locales.ProjectsCopyPath(), "session-action-copy-"+rowKey, func() {
							st.mu.Lock()
							st.SessionMenuOpenID = ""
							st.mu.Unlock()
							wt := repo.ActiveWorktree
							if wt == "" {
								wt = repo.Path
							}
							platform.ClipboardWrite(wt)
							st.bump(s)
						})
						sessionMenuItem(p, "close", locales.ProjectsCloseSession(), "close-session-"+repo.Name+"-"+fmt.Sprintf("%d", sIdx), func() {
							st.mu.Lock()
							st.SessionMenuOpenID = ""
							st.mu.Unlock()
							st.closeWorkspaceSessionRPC(s, repo, chatTab.ID, sid)
						})
					})
			}
		})
	}
}

func renderRuntimeEmblem(p components.Palette, runtime string, selected, working bool) {
	myui.Box().
		Style(
			style.Position(style.Relative),
			style.Width(16),
			style.Height(16),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.NoShrink(true),
		).
		Children(func() {
			components.EngineLogo(runtime, 16, p)
			if working {
				myui.Box().
					Style(
						style.Position(style.Absolute),
						style.Right(-1),
						style.Bottom(-1),
						style.Width(6),
						style.Height(6),
						style.Radius(3),
						style.Background(p.Leaf),
						style.BorderWidth(1),
						style.BorderColor(p.Side),
					)
			}
		})
}

func sessionMenuItem(p components.Palette, iconName, text, label string, onClick func()) {
	myui.ButtonBase().
		Label(label).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Height(24),
			style.PaddingX(8),
			style.Gap(6),
			style.Align(style.Center),
			style.Radius(5),
			style.Cursor(style.CursorPointer),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(onClick).
		Children(func() {
			components.Icon(iconName, 12, p.Muted)
			myui.Text(text).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(11.5),
				style.FontWeight(400),
				style.TextColor(p.Ink),
				style.NoWrap(true),
			)
		})
}

func renderProjectsTopBar(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	activeRepo *projectRepoEntry,
	sidebarVisible bool,
	rightPaneOpen bool,
	activeRightTab rightHubTab,
) {
	var sessionTitle, repoSub string
	var isWorking bool
	var termCount int

	if activeRepo != nil {
		st.mu.Lock()
		sessionTitle = "Antigravity"
		if sess := activeRepo.Layout.ActiveSessionPtr(); sess != nil {
			if sess.Chat.Kind.Title != nil && *sess.Chat.Kind.Title != "" {
				sessionTitle = *sess.Chat.Kind.Title
			}
			isWorking = st.SessionWorking[sess.SessionID()]
		}
		repoSub = activeRepo.Name
		if activeRepo.Branch != "" {
			repoSub += " · " + activeRepo.Branch
		}
		termCount = len(st.RightTerminals)
		st.mu.Unlock()
	} else {
		sessionTitle = locales.ProjectsProjects()
	}

	// Clean 44px Center Session Header (NO sprawling file/terminal tab strip!)
	myui.Row().
		Label("workspace-session-header").
		DragWindow().
		Style(
			style.Height(44),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(12),
			style.Gap(8),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// Left: optional expand-sidebar + status dot + active session title + quiet repo·branch subtitle
			myui.Row().Style(style.Align(style.Center), style.Gap(8), style.MinWidth(0)).Children(func() {
				if !sidebarVisible {
					components.IconToggleButton("sidebar", 14, locales.ProjectsShowSidebar(), false, p).
						Label("expand-left-sidebar").
						OnClick(func() {
							st.mu.Lock()
							st.SidebarVisible = true
							st.mu.Unlock()
							st.bump(s)
						})
				}
				if activeRepo != nil {
					dotCol := p.Accent
					if isWorking {
						dotCol = p.Leaf
					}
					components.StatusDot(6, dotCol)
				}
				myui.Text(sessionTitle).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13.5),
					style.FontWeight(600),
					style.TextColor(p.Ink),
					style.NoWrap(true),
				)
				if repoSub != "" {
					myui.Text(repoSub).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(11.5),
						style.FontWeight(400),
						style.TextColor(p.Faint),
						style.NoWrap(true),
					)
				}
			})

			// Right: quick jump/toggle controls for the Right Hub (文件 / 变更 / 终端 | 切换右侧面板)
			if activeRepo != nil {
				myui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
					components.IconToggleButton("folder", 13.5, locales.CommonFiles(), rightPaneOpen && activeRightTab == rightTabFiles, p).
						Label("header-toggle-files").
						OnClick(func() {
							st.refreshRepoDiskState(activeRepo)
							st.switchRightHubTab(s, rightTabFiles, true)
						})

					components.IconToggleButton("diff", 13.5, locales.ProjectsGitChanges(), rightPaneOpen && activeRightTab == rightTabChanges, p).
						Label("header-toggle-diff").
						OnClick(func() {
							st.refreshRepoDiskState(activeRepo)
							st.switchRightHubTab(s, rightTabChanges, true)
						})

					myui.Row().Style(style.Align(style.Center), style.Gap(2)).Children(func() {
						components.IconToggleButton("terminal", 13.5, locales.CommonTerminal(), rightPaneOpen && activeRightTab == rightTabTerminal, p).
							Label("header-new-terminal").
							OnClick(func() {
								st.openOrFocusRightTerminal(p, s, activeRepo)
							})
						if termCount > 0 {
							myui.Textf("%d", termCount).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(10),
								style.FontWeight(500),
								style.TextColor(p.Muted),
								style.NoWrap(true),
							)
						}
					})

					myui.Box().Style(
						style.Width(1),
						style.Height(14),
						style.MarginX(2),
						style.Background(p.Line),
						style.NoShrink(true),
					)

					components.IconToggleButton("sidebar", 13.5, locales.ProjectsToggleRightPanel(), rightPaneOpen, p).
						Label("header-toggle-right-pane").
						OnClick(func() {
							st.mu.Lock()
							st.RightPaneOpen = !st.RightPaneOpen
							st.mu.Unlock()
							st.bump(s)
						})
				})
			}
		})
}

type projectSessionPaneSnapshot struct {
	Notice          string
	SwarmOpen       bool
	ActiveSessionID string
	Swarm           *protocol.SessionSwarmState
	FeedOpts        ChatFeedOptions
	ComposerOpts    ChatComposerOptions
}

func sessionDraftKey(repo *projectRepoEntry, sessionID string) string {
	repoID := ""
	if repo != nil {
		repoID = repo.ID
	}
	return repoID + ":" + sessionID
}

func (st *projectsViewState) snapshotSessionPane(s *shell.Shell) projectSessionPaneSnapshot {
	curRev := uint64(0)
	if st.rev != nil {
		curRev = st.rev.Peek()
	}
	shellRev := uint64(0)
	if s != nil && s.Rev != nil {
		shellRev = s.Rev.Peek()
	}
	st.mu.Lock()
	repo := st.activeRepoLocked()
	var activeSessionID string
	var tabRuntime string
	if repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			activeSessionID = sw.SessionID()
		}
	}
	// Swap per-session draft when active (repo, session) changes (VV-069).
	draftKey := sessionDraftKey(repo, activeSessionID)
	var restoredDraft string
	shouldRestoreDraft := false
	if st.ChatDraft != nil && draftKey != st.lastDraftSessionKey {
		if st.DraftBySessionID == nil {
			st.DraftBySessionID = make(map[string]string)
		}
		if st.lastDraftSessionKey != "" {
			st.DraftBySessionID[st.lastDraftSessionKey] = st.ChatDraft.Peek()
		}
		st.lastDraftSessionKey = draftKey
		st.HistoryIdx = 0
		st.HistoryRecalled = ""
		restoredDraft = st.DraftBySessionID[draftKey]
		shouldRestoreDraft = true
	}
	if shouldRestoreDraft {
		st.mu.Unlock()
		st.ChatDraft.Set(restoredDraft)
		st.mu.Lock()
		repo = st.activeRepoLocked()
		activeSessionID = ""
		if repo != nil {
			if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
				activeSessionID = sw.SessionID()
			}
		}
	}
	if repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			activeSessionID = sw.SessionID()
			tabRuntime = sw.Chat.Kind.Runtime
		}
	}
	paneKey := st.sessionKeyForRepoSessionLocked(repo, activeSessionID)
	if st.cachedPaneHas && st.cachedPaneRev == curRev && st.cachedShellRev == shellRev && st.cachedPaneSessionID == activeSessionID && st.cachedPaneKey == paneKey {
		cached := st.cachedPaneSnap
		st.mu.Unlock()
		return cached
	}

	var ui *projectSessionUIState
	useAltUI := paneKey != "" && st.ActiveSessionUIKey != "" && paneKey != st.ActiveSessionUIKey
	if useAltUI {
		ui = st.SessionUI[paneKey]
	}
	activeRuntime := tabRuntime
	uiRuntime := st.ActiveRuntime
	uiUserPicked := st.UserPickedRuntime
	activeAgentID := st.ActiveAgentID
	activeModel := st.ActiveModel
	activeEffort := st.ActiveEffort
	permMode := st.ActivePermissionMode
	pendingAttIDs := append([]string(nil), st.PendingAttachments...)
	pendingAttNames := append([]string(nil), st.PendingAttachNames...)
	expanded := cloneBoolMap(st.ChatExpandedKeys)
	activeChildID := st.ActiveChildConvID
	editingSeq := st.EditingSeq
	editingPreview := st.EditingPreview
	queuedPrompts := append([]string(nil), st.QueuedPrompts...)
	copiedKeys := cloneBoolMap(st.CopiedKeys)
	openFileHints := make([]MentionTabHint, 0, len(st.OpenFiles))
	if useAltUI {
		if ui != nil {
			uiRuntime = ui.ActiveRuntime
			uiUserPicked = ui.UserPickedRuntime
			activeAgentID = ui.ActiveAgentID
			activeModel = ui.ActiveModel
			activeEffort = ui.ActiveEffort
			permMode = ui.ActivePermissionMode
			pendingAttIDs = append([]string(nil), ui.PendingAttachments...)
			pendingAttNames = append([]string(nil), ui.PendingAttachNames...)
			expanded = cloneBoolMap(ui.ChatExpandedKeys)
			activeChildID = ui.ActiveChildConvID
			editingSeq = ui.EditingSeq
			editingPreview = ui.EditingPreview
			queuedPrompts = append([]string(nil), ui.QueuedPrompts...)
			copiedKeys = cloneBoolMap(ui.CopiedKeys)
			openFileHints = make([]MentionTabHint, 0, len(ui.OpenFiles))
			for _, f := range ui.OpenFiles {
				openFileHints = append(openFileHints, MentionTabHint{
					Title:  f.Path,
					Active: f.Path == ui.ActiveOpenFile,
					Kind:   "file",
				})
			}
		} else {
			def := st.defaultSessionUILocked(tabRuntime)
			uiRuntime = def.ActiveRuntime
			uiUserPicked = false
			activeAgentID = ""
			activeModel = def.ActiveModel
			activeEffort = def.ActiveEffort
			permMode = def.ActivePermissionMode
			pendingAttIDs = nil
			pendingAttNames = nil
			expanded = map[string]bool{}
			activeChildID = ""
			editingSeq = 0
			editingPreview = ""
			queuedPrompts = nil
			copiedKeys = map[string]bool{}
		}
	} else {
		for _, f := range st.OpenFiles {
			openFileHints = append(openFileHints, MentionTabHint{
				Title:  f.Path,
				Active: f.Path == st.ActiveOpenFile,
				Kind:   "file",
			})
		}
	}
	if activeRuntime == "" {
		if uiUserPicked && uiRuntime != "" {
			activeRuntime = uiRuntime
		} else {
			activeRuntime, _ = PickPreferredRuntime(st.Runtimes, uiRuntime, uiUserPicked)
		}
	} else if uiUserPicked && uiRuntime != "" && !useAltUI {
		activeRuntime = uiRuntime
	}
	events := append([]protocol.SessionEvent(nil), st.SessionEvents[activeSessionID]...)
	notice := st.SessionStatusNotice
	runtimes := append([]protocol.RuntimeInfo(nil), st.Runtimes...)
	agents := append([]protocol.Agent(nil), st.Agents...)
	slashCmds := append([]protocol.SessionSlashCommand(nil), st.SlashCommands...)
	issues := append([]protocol.Issue(nil), st.RepoIssues...)
	if len(issues) == 0 && s != nil && s.Bridge != nil {
		issues = append(issues, s.Bridge.Board().Issues...)
	}
	notes := append([]protocol.Note(nil), st.RepoNotes...)
	resolved := make(map[string]bool, len(st.ResolvedRequests))
	maps.Copy(resolved, st.ResolvedRequests)
	childSteps := append([]protocol.SessionChildStep(nil), st.SessionChildSteps[activeChildID]...)
	swarm := st.SessionSwarms[activeSessionID]
	swarmOpen := st.SwarmOpen
	telemetryOpen := st.TelemetryOpen
	modelMenuOpen := st.ModelMenuOpen
	modeMenuOpen := st.ModeMenuOpen
	composerFocused := st.ComposerFocused
	taskHudOpen := st.TaskHudOpen
	taskHudPinned := st.TaskHudPinned
	followTail := st.ChatFollowTail
	voiceRec := st.VoiceRecording
	verboseProcess := st.VerboseProcess
	autocompleteIdx := st.AutocompleteIdx
	autocompleteDismissed := st.AutocompleteDismissed
	hasMore := st.SessionHasMore[activeSessionID]
	localSendWorking := st.SessionWorking[activeSessionID]
	st.mu.Unlock()

	liveWorking := st.syncLiveSessionStreaming(s, activeSessionID)

	deniedSeqs := ComputeDeniedToolSeqs(events)
	turnDurations := ComputeTurnDurations(events)
	var lastTurnMs int64
	for _, d := range turnDurations {
		lastTurnMs = d
	}
	telemetry := ComputeChatTelemetry(events, 200_000)

	resolved = CollectResolvedRequestIDs(events, resolved)
	pendingPrompts, _ := CollectPendingPrompts(events, resolved)
	pendingPromptCount := len(pendingPrompts)
	eventWorking := false
	for _, ev := range events {
		if ev.Type == protocol.SessionEventTypeRunStart {
			eventWorking = true
		} else if ev.Type == protocol.SessionEventTypeRunEnd || ev.Type == protocol.SessionEventTypeRunError {
			eventWorking = false
		}
	}
	// Newly created / empty resting sessions stay calm/idle unless actively streaming an in-flight turn.
	working := eventWorking || localSendWorking || (liveWorking && len(events) > 0)

	todos := ExtractChatTodos(events)
	subagents := ExtractHudSubagents(events, working)
	editedFiles := ExtractHudEditedFiles(events)
	mentionedIssues := ExtractMentionedIssueNumbers(events, st.ChatDraft.Peek(), 4)
	hudIssues := ResolveHudIssues(issues, activeSessionID, mentionedIssues, 4)
	hudSummary := SummarizeTaskHud(todos, subagents, swarm, hudIssues, editedFiles, pendingPromptCount, working)

	composerOpts := ChatComposerOptions{
		SessionID:         activeSessionID,
		Repo:              repo,
		ActiveRuntime:     activeRuntime,
		ActiveAgentID:     activeAgentID,
		ActiveModel:       activeModel,
		ActiveEffort:      activeEffort,
		PermissionMode:    permMode,
		Runtimes:          runtimes,
		Agents:            agents,
		SlashCommands:     slashCmds,
		Issues:            issues,
		Notes:             notes,
		PendingAttachIDs:  pendingAttIDs,
		PendingAttachName: pendingAttNames,
		Telemetry:         telemetry,
		LastTurnMs:        lastTurnMs,
		TelemetryOpen:     telemetryOpen,
		ModelMenuOpen:     modelMenuOpen,
		ModeMenuOpen:      modeMenuOpen,
		ComposerFocused:   composerFocused,
		TaskHudOpen:       taskHudOpen,
		TaskHudPinned:     taskHudPinned,
		SwarmOpen:         swarmOpen,
		VoiceRecording:    voiceRec,
		Working:           working,
		Todos:             todos,
		Subagents:         subagents,
		Swarm:             swarm,
		HudIssues:         hudIssues,
		EditedFiles:       editedFiles,
		HudSummary:        hudSummary,
		OpenFileTabs:      openFileHints,
		EditingSeq:            editingSeq,
		EditingPreview:        editingPreview,
		VerboseProcess:        verboseProcess,
		AutocompleteIdx:       autocompleteIdx,
		AutocompleteDismissed: autocompleteDismissed,
		QueuedPrompts:         queuedPrompts,
	}

	feedOpts := ChatFeedOptions{
		SessionID:         activeSessionID,
		Repo:              repo,
		ActiveRuntime:     activeRuntime,
		Events:            events,
		ResolvedRequests:  resolved,
		ExpandedKeys:      expanded,
		CopiedKeys:        copiedKeys,
		DeniedToolSeqs:    deniedSeqs,
		TurnDurations:     turnDurations,
		StepDurations:     ComputeStepDurations(events),
		ActiveChildConvID: activeChildID,
		ChildSteps:        childSteps,
		FollowTail:        followTail,
		Working:           working,
		HasTaskHud:        hudSummary.HasContent,
		VerboseProcess:    verboseProcess,
		HasMore:           hasMore,
	}

	out := projectSessionPaneSnapshot{
		Notice:          notice,
		SwarmOpen:       swarmOpen,
		ActiveSessionID: activeSessionID,
		Swarm:           swarm,
		FeedOpts:        feedOpts,
		ComposerOpts:    composerOpts,
	}
	st.mu.Lock()
	st.cachedPaneHas = true
	st.cachedPaneRev = curRev
	st.cachedShellRev = shellRev
	st.cachedPaneSessionID = activeSessionID
	st.cachedPaneKey = paneKey
	st.cachedPaneSnap = out
	st.mu.Unlock()
	return out
}

func (st *projectsViewState) snapshotChatFeedOptions(s *shell.Shell) ChatFeedOptions {
	return st.snapshotSessionPane(s).FeedOpts
}

func (st *projectsViewState) hasVisibleFeedContent() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	repo := st.activeRepoLocked()
	if repo == nil {
		return false
	}
	sw := repo.Layout.ActiveSessionPtr()
	if sw == nil {
		return false
	}
	return len(st.SessionEvents[sw.SessionID()]) > 0
}

func (st *projectsViewState) snapshotComposerOptions(s *shell.Shell) ChatComposerOptions {
	return st.snapshotSessionPane(s).ComposerOpts
}

func renderProjectSessionPane(p components.Palette, s *shell.Shell, st *projectsViewState) {
	myui.Column().
		Label("projects-session-pane").
		Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)), style.Background(p.Page), style.Overflow(style.Clip)).
		Children(func() {
			// Real ChatPane.tsx has NO sub-toolbar above ChatFeed — feed sits directly under the primary tab strip.
			myui.Dynamic(func() {
				if s != nil && s.Rev != nil {
					_ = s.Rev.Get()
				}
				if st.rev != nil {
					_ = st.rev.Get()
				}
				snap := st.snapshotSessionPane(s)
				if snap.Notice != "" {
					components.NoticeStrip("info", snap.Notice, locales.CommonDismiss(), components.TagToneInfo, func() {
						st.mu.Lock()
						st.SessionStatusNotice = ""
						st.mu.Unlock()
						st.bump(s)
					}, p)
				}

				// Optional collapsible multi-agent SwarmPanel
				if snap.SwarmOpen && snap.Swarm != nil {
					SwarmPanel(p, s, st, snap.ActiveSessionID, snap.Swarm)
				}
			})

			// Feed Viewport (persistent ScrollView) + Absolute Top-Right FloatingTaskHud
			myui.Box().
				Label("chat-feed-viewport").
				Style(
					style.Position(style.Relative),
					style.Grow(1),
					style.MinHeight(0),
					style.Width(style.Percent(100)),
					style.Overflow(style.Clip),
				).
				Children(func() {
					ChatFeed(p, s, st)

					myui.Dynamic(func() {
						if s != nil && s.Rev != nil {
							_ = s.Rev.Get()
						}
						if st.rev != nil {
							_ = st.rev.Get()
						}
						snap := st.snapshotSessionPane(s)
						FloatingTaskHud(p, s, st, snap.ComposerOpts)
					})
				})

			// Composer-seated Prompt Dock for pending Plan / Permission / Ask-User cards
			ChatPromptDock(p, s, st)

			// Persistent Unified 1:1 ChatComposer Card + Footer Row below it
			ChatComposer(p, s, st)
		})
}

func renderProjectTerminalPane(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
) {
	resolveActiveTerm := func() (*projectRepoEntry, string, *projectPTYHandle) {
		if s != nil {
			trackSeqSig(s.SessionsSeq)
			trackSeqSig(s.BoardSeq)
			trackShellRev(s)
		}
		if st.rev != nil {
			_ = st.rev.Get()
		}
		st.mu.Lock()
		repo := st.activeRepoLocked()
		var wt string
		if repo != nil {
			wt = repo.ActiveWorktree
			if wt == "" {
				wt = repo.Path
			}
		}
		if len(st.RightTerminals) == 0 && repo != nil {
			seq := st.NextTabSeq
			st.NextTabSeq++
			tid := fmt.Sprintf("term-%d", seq)
			st.RightTerminals = append(st.RightTerminals, rightTerminalTab{
				TermID: tid,
				Title:  fmt.Sprintf("%s %d", shellDisplayTitle(resolveLoginShell()), seq),
			})
			st.ActiveRightTermID = tid
			st.ensurePTYLocked(s, tid, wt, p.Terminal)
		}
		activeID := st.ActiveRightTermID
		if activeID == "" && len(st.RightTerminals) > 0 {
			activeID = st.RightTerminals[0].TermID
			st.ActiveRightTermID = activeID
		}
		var ptyHandle *projectPTYHandle
		if activeID != "" && repo != nil {
			ptyHandle = st.ensurePTYLocked(s, activeID, wt, p.Terminal)
		}
		st.mu.Unlock()
		return repo, activeID, ptyHandle
	}

	myui.Column().
		Label("projects-terminal-pane").
		Style(style.Grow(1), style.MinHeight(0), style.Padding(8), style.Gap(6), style.Background(p.Page)).
		Children(func() {
			// Toolbar + optional search bar react to s.Rev/st.rev independently of the Ghostty terminal view.
			myui.Dynamic(func() {
				repo, termID, ptyHandle := resolveActiveTerm()
				if repo == nil {
					return
				}
				alive := ptyHandle != nil && ptyHandle.IsAlive()
				cwd := repo.ActiveWorktree
				if ptyHandle != nil && ptyHandle.CWD() != "" {
					cwd = ptyHandle.CWD()
				}
				dotCol := p.Leaf
				if !alive {
					dotCol = p.Berry
				}

				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6), style.NoShrink(true)).Children(func() {
					myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(5), style.Overflow(style.Clip)).Children(func() {
						components.StatusDot(6, dotCol)
						myui.Text(compactMiddlePath(cwd, 22)).Style(
							style.Grow(1),
							style.MinWidth(0),
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11),
							style.TextColor(p.Muted),
							style.NoWrap(true),
							style.Overflow(style.Clip),
						)
					})
					myui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
						components.IconButton("search", locales.ProjectsSearchTerminal(), ptyHandle != nil && ptyHandle.searchOpen, p).
							Label("projects-term-search-toggle").
							OnClick(func() {
								if ptyHandle == nil {
									return
								}
								ptyHandle.mu.Lock()
								ptyHandle.searchOpen = !ptyHandle.searchOpen
								open := ptyHandle.searchOpen
								ptyHandle.mu.Unlock()
								if !open {
									ptyHandle.EndSearch()
								}
								st.bump(s)
							})
						components.ActionButton("Ctrl+C", components.ButtonSecondary, p).
							Label("projects-term-ctrlc").
							Style(style.Height(22), style.PaddingX(6)).
							OnClick(func() {
								if ptyHandle != nil {
									_ = ptyHandle.WriteInput([]byte{0x03})
								}
							})
						components.ActionButton(locales.ProjectsClear(), components.ButtonSecondary, p).
							Label("projects-term-clear").
							Style(style.Height(22), style.PaddingX(6)).
							OnClick(func() {
								if ptyHandle != nil && !ptyHandle.ClearScreen() {
									_ = ptyHandle.WriteInput([]byte("clear\r"))
								}
							})
						components.ActionButton(locales.ProjectsRestart(), components.ButtonSecondary, p).
							Label("projects-term-restart").
							Style(style.Height(22), style.PaddingX(6)).
							OnClick(func() {
								wt := repo.ActiveWorktree
								if wt == "" {
									wt = repo.Path
								}
								st.mu.Lock()
								st.closePTYLocked(termID)
								st.ensurePTYLocked(s, termID, wt, p.Terminal)
								st.mu.Unlock()
								st.bump(s)
							})
					})
				})
				if ptyHandle != nil {
					ptyHandle.mu.Lock()
					searchOpen := ptyHandle.searchOpen
					searchSig := ptyHandle.searchQuery
					searchSt := ptyHandle.searchStatus
					ptyHandle.mu.Unlock()
					if searchOpen && searchSig != nil {
						myui.Row().
							Label("projects-term-search-bar").
							Style(
								style.Width(style.Percent(100)),
								style.Align(style.Center),
								style.Gap(6),
								style.Padding(4, 6, 4, 6),
								style.Radius(6),
								style.Background(p.Side),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.NoShrink(true),
							).
							Children(func() {
								inp := myui.TextInput(searchSig)
								inp.Placeholder(locales.ProjectsSearchTerminal())
								inp.Label("projects-term-search-input")
								inp.Style(style.Grow(1), style.MinWidth(0), style.Height(22), style.FontSize(11.5))
								inp.OnSubmit(func() {
									ptyHandle.Search(searchSig.Peek())
								})
								myui.Dynamic(func() {
									q := searchSig.Get()
									if q != searchSt.Text {
										ptyHandle.Search(q)
									}
									if searchSt.Total > 0 {
										myui.Textf("%d/%d", searchSt.Selected, searchSt.Total).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(11),
											style.TextColor(p.Muted),
											style.NoWrap(true),
										)
									}
								})
								components.ActionButton("↑", components.ButtonGhost, p).
									Label("projects-term-search-prev").
									Style(style.Height(22), style.PaddingX(6)).
									OnClick(func() { ptyHandle.SearchNext() })
								components.ActionButton("↓", components.ButtonGhost, p).
									Label("projects-term-search-next").
									Style(style.Height(22), style.PaddingX(6)).
									OnClick(func() { ptyHandle.SearchPrevious() })
								components.IconButton("close", locales.CommonClose(), false, p).
									Label("projects-term-search-close").
									OnClick(func() {
										ptyHandle.mu.Lock()
										ptyHandle.searchOpen = false
										ptyHandle.mu.Unlock()
										ptyHandle.EndSearch()
										st.bump(s)
									})
							})
					}
					ptyHandle.SetOpenLink(func(link string) bool {
						low := strings.ToLower(link)
						if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "mailto:") {
							return false
						}
						cleanPath := stripTerminalLinkLineCol(link)
						if strings.HasPrefix(cleanPath, "~/") {
							if home, err := os.UserHomeDir(); err == nil {
								cleanPath = filepath.Join(home, cleanPath[2:])
							}
						} else if !filepath.IsAbs(cleanPath) && cwd != "" {
							cleanPath = filepath.Join(cwd, cleanPath)
						}
						rel := cleanPath
						if repo != nil && repo.Path != "" {
							if r, err := filepath.Rel(repo.Path, cleanPath); err == nil && !strings.HasPrefix(r, "..") {
								rel = r
							}
						}
						st.openFileInPrimarySource(s, repo, rel)
						return true
					})
				}
			})

			// Mount the official Ghostty terminal view via DynamicOn keyed strictly on *myterm.Terminal
			// so unrelated s.Bump() ticks NEVER rebuild the view, drop focus, or clear its draw hook.
			myui.DynamicOn(func() *myterm.Terminal {
				_, _, ptyHandle := resolveActiveTerm()
				if ptyHandle == nil {
					return nil
				}
				return ptyHandle.Terminal()
			}, func(term *myterm.Terminal) {
				if term != nil {
					myterm.View(term).Style(
						style.Grow(1),
						style.MinHeight(0),
						style.Width(style.Percent(100)),
						style.Radius(6),
						style.Overflow(style.Clip),
					).Focus()
					return
				}
				myui.Dynamic(func() {
					_, _, ptyHandle := resolveActiveTerm()
					statusMsg := locales.ProjectsStartingTerminal()
					if ptyHandle != nil && ptyHandle.ErrMsg() != "" {
						statusMsg = ptyHandle.ErrMsg()
					}
					myui.Box().
						Label("Terminal").
						Style(
							style.Grow(1),
							style.MinHeight(0),
							style.Width(style.Percent(100)),
							style.Padding(12),
							style.Radius(6),
							style.Background(p.Terminal.Background),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							myui.Text(statusMsg).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(12),
								style.TextColor(p.Muted),
							)
						})
				})
			})
		})
}

func stripTerminalLinkLineCol(link string) string {
	s := strings.TrimSpace(link)
	for range 2 {
		idx := strings.LastIndexByte(s, ':')
		if idx <= 0 {
			break
		}
		tail := s[idx+1:]
		if tail == "" {
			break
		}
		allDigits := true
		for i := range len(tail) {
			if tail[i] < '0' || tail[i] > '9' {
				allDigits = false
				break
			}
		}
		if !allDigits {
			break
		}
		s = s[:idx]
	}
	return s
}

func renderProjectSourcePane(p components.Palette, s *shell.Shell, filePath, content, lang, errMsg string) {
	if filePath == "" {
		myui.Column().
			Label("projects-source-pane").
			Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(8), style.Padding(24)).
			Children(func() {
				components.Icon("file", 22, p.Faint)
				myui.Text(locales.ProjectsSelectAFileFrom()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.TextColor(p.Muted),
				)
			})
		return
	}
	if lang == "" {
		lang = detectShikiLanguage(filePath)
	}
	myui.Column().
		Label("projects-source-pane").
		Style(style.Grow(1), style.MinHeight(0), style.Padding(12), style.Gap(8), style.Background(p.Page)).
		Children(func() {
			myui.Row().
				Style(
					style.Height(32),
					style.PaddingX(10),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Radius(7),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.NoShrink(true),
				).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						components.Icon("file", 13.5, p.Muted)
						myui.Text(filePath).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(12),
							style.FontWeight(500),
							style.TextColor(p.Ink),
						)
						components.PillBadge(lang, p)
					})
					components.IconButton("copy", locales.ProjectsCopySource(), false, p).OnClick(func() {
						platform.ClipboardWrite(content)
					})
				})
			if errMsg != "" {
				myui.Text(errMsg).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Berry))
				return
			}
			components.ScrollContainer(p, func() {
				widgets.CodeBlock(p, widgets.CodeBlockOptions{
					Language:        lang,
					Code:            content,
					Highlight:       widgets.ShikiHighlight,
					ShowLineNumbers: true,
					OnCopy: func(code string) {
						platform.ClipboardWrite(code)
					},
				})
			}).Style(style.Grow(1), style.MinHeight(0))
		})
}

func renderRightHubPane(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
) {
	myui.Column().
		Label("projects-companion-pane").
		Style(
			style.Width(376),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Page),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.Dynamic(func() {
				if s != nil && s.Rev != nil {
					_ = s.Rev.Get()
				}
				if st.rev != nil {
					_ = st.rev.Get()
				}
				st.mu.Lock()
				repo := st.activeRepoLocked()
				activeTab := st.ActiveRightTab
				if activeTab == "" {
					activeTab = rightTabFiles
				}
				changedCount := 0
				if repo != nil {
					changedCount = len(repo.Changes)
				}
				termCount := len(st.RightTerminals)
				st.mu.Unlock()
				if repo == nil {
					return
				}
				renderRightHubTabBar(p, s, st, repo, activeTab, changedCount, termCount)
			})

			myui.DynamicOn(func() bool {
				if s != nil && s.Rev != nil {
					_ = s.Rev.Get()
				}
				if st.rev != nil {
					_ = st.rev.Get()
				}
				st.mu.Lock()
				isTerm := st.ActiveRightTab == rightTabTerminal
				st.mu.Unlock()
				return isTerm
			}, func(isTerm bool) {
				if isTerm {
					renderRightTerminalTab(p, s, st)
					return
				}
				myui.Dynamic(func() {
					if s != nil && s.Rev != nil {
						_ = s.Rev.Get()
					}
					if st.rev != nil {
						_ = st.rev.Get()
					}
					st.mu.Lock()
					repo := st.activeRepoLocked()
					activeTab := st.ActiveRightTab
					if activeTab == "" {
						activeTab = rightTabFiles
					}
					diffMode := st.DiffMode
					selectedDiffPath := st.SelectedDiffPath
					selectedDiffStaged := st.SelectedDiffStaged
					diffOldText := st.DiffOldText
					diffNewText := st.DiffNewText
					commitNotice := st.CommitNotice
					prNotice := st.PRNotice
					branchNotice := st.BranchNotice
					st.mu.Unlock()
					if repo == nil {
						return
					}
					switch activeTab {
					case rightTabChanges:
						renderCompanionGitDiff(p, s, st, repo, diffMode, selectedDiffPath, selectedDiffStaged, diffOldText, diffNewText, commitNotice, prNotice)
					case rightTabBranches:
						renderRightBranchesTab(p, s, st, repo, branchNotice)
					case rightTabCommits:
						renderRightCommitsTab(p, s, st, repo)
					case rightTabTrajectory:
						renderCompanionTrajectoryMinimap(p, s, st, repo)
					default:
						renderRightFilesTab(p, s, st, repo)
					}
				})
			})
		})
}

func renderRightHubTabBar(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	activeTab rightHubTab,
	changedCount int,
	termCount int,
) {
	type tabDef struct {
		id    rightHubTab
		label string
		text  string
		count int
	}
	tabs := []tabDef{
		{id: rightTabFiles, label: "right-tab-files", text: locales.CommonFiles()},
		{id: rightTabChanges, label: "right-tab-changes", text: locales.ProjectsChanges(), count: changedCount},
		{id: rightTabBranches, label: "right-tab-branches", text: locales.ProjectsBranches()},
		{id: rightTabCommits, label: "right-tab-commits", text: locales.ProjectsCommits()},
		{id: rightTabTerminal, label: "right-tab-terminal", text: locales.CommonTerminal(), count: termCount},
		{id: rightTabTrajectory, label: "right-tab-trajectory", text: locales.ProjectsTrace()},
	}

	// 44px Right Hub Tab Bar matching uploaded_media_1796701917455.jpg top-right 1:1
	myui.Row().
		Label("projects-companion-tabbar").
		DragWindow().
		Style(
			style.Height(44),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(8),
			style.Gap(2),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			for _, td := range tabs {
				cur := td
				active := cur.id == activeTab
				bg := style.Transparent
				fg := p.Muted
				weight := style.Weight(400)
				if active {
					bg = p.Selected
					fg = p.Ink
					weight = style.Weight(500)
				}
				myui.ButtonBase().
					Label(cur.label).
					Style(
						style.Direction(style.Horizontal),
						style.Height(26),
						style.PaddingX(7),
						style.Gap(4),
						style.Align(style.Center),
						style.Radius(6),
						style.Background(bg),
						style.Cursor(style.CursorPointer),
						style.NoShrink(true),
						style.Hover(style.Background(p.Hover)),
					).
					OnClick(func() {
						switch cur.id {
						case rightTabChanges, rightTabBranches, rightTabCommits, rightTabFiles:
							st.switchRightHubTab(s, cur.id, false)
							st.scheduleRepoDiskRefresh(s, repo)
						case rightTabTerminal:
							st.openOrFocusRightTerminal(p, s, repo)
						case rightTabTrajectory:
							st.switchRightHubTab(s, cur.id, false)
							st.mu.Lock()
							var sid string
							if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
								sid = sw.SessionID()
							}
							st.mu.Unlock()
							if sid != "" {
								st.loadSessionEventsRPC(s, sid)
							}
							st.bump(s)
						}
					}).
					Children(func() {
						myui.Text(cur.text).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FontWeight(weight),
							style.TextColor(fg),
							style.NoWrap(true),
						)
						if cur.count > 0 {
							myui.Textf("%d", cur.count).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11),
								style.FontWeight(500),
								style.TextColor(p.Muted),
								style.NoWrap(true),
							)
						}
					})
			}

			myui.Box().Style(style.Grow(1))

			myui.ButtonBase().
				Label("collapse-right-pane").
				Tooltip(locales.ProjectsCollapseRightPanel()).
				Style(
					style.Width(24),
					style.Height(24),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(6),
					style.Cursor(style.CursorPointer),
					style.NoShrink(true),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					st.mu.Lock()
					st.RightPaneOpen = false
					st.mu.Unlock()
					st.bump(s)
				}).
				Children(func() {
					components.Icon("close", 12, p.Faint)
				})
		})
}

func renderRightFilesTab(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry) {
	st.mu.Lock()
	tree := repo.Tree
	changes := append([]projectGitChange(nil), repo.Changes...)
	expandedDirs := make(map[string]bool, len(st.ExpandedTreeDirs))
	maps.Copy(expandedDirs, st.ExpandedTreeDirs)
	openFiles := append([]rightOpenFile(nil), st.OpenFiles...)
	activeFile := st.ActiveOpenFile
	st.mu.Unlock()

	var currentOpen *rightOpenFile
	if activeFile != "" {
		for i := range openFiles {
			if openFiles[i].Path == activeFile {
				currentOpen = &openFiles[i]
				break
			}
		}
	}

	// Open-file Code Viewer mode inside Right Column (with ← 文件树 + open-file sub-tabs)
	if currentOpen != nil {
		myui.Column().
			Label("projects-right-file-viewer").
			Style(style.Grow(1), style.MinHeight(0), style.Background(p.Page)).
			Children(func() {
				myui.Row().
					Style(
						style.Height(32),
						style.Width(style.Percent(100)),
						style.NoShrink(true),
						style.PaddingX(8),
						style.Gap(4),
						style.Align(style.Center),
						style.Background(p.Side),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
					).
					Children(func() {
						myui.ButtonBase().
							Label("right-files-back-tree").
							Style(
								style.Direction(style.Horizontal),
								style.Height(22),
								style.PaddingX(6),
								style.Gap(4),
								style.Align(style.Center),
								style.Radius(5),
								style.Cursor(style.CursorPointer),
								style.NoShrink(true),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								st.mu.Lock()
								st.ActiveOpenFile = ""
								st.mu.Unlock()
								st.bump(s)
							}).
							Children(func() {
								components.Icon("folder", 12, p.Muted)
								myui.Text(locales.ProjectsTree()).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11.5),
									style.FontWeight(500),
									style.TextColor(p.Muted),
									style.NoWrap(true),
								)
							})

						myui.Box().Style(style.Width(1), style.Height(12), style.Background(p.Line), style.NoShrink(true))

						for _, f := range openFiles {
							of := f
							isAct := of.Path == currentOpen.Path
							bg := style.Transparent
							fg := p.Muted
							if isAct {
								bg = p.Page
								fg = p.Ink
							}
							myui.Row().
								Style(
									style.Height(22),
									style.Padding(0, 4, 0, 7),
									style.Gap(4),
									style.Align(style.Center),
									style.Radius(5),
									style.Background(bg),
									style.NoShrink(true),
								).
								Children(func() {
									myui.ButtonBase().
										Label("open-file-tab-" + sanitizeProjectSlug(of.Title)).
										Style(style.Cursor(style.CursorPointer)).
										OnClick(func() {
											st.mu.Lock()
											st.ActiveOpenFile = of.Path
											st.mu.Unlock()
											st.bump(s)
										}).
										Children(func() {
											myui.Text(of.Title).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(11.5),
												style.FontWeight(500),
												style.TextColor(fg),
												style.NoWrap(true),
											)
										})
									myui.ButtonBase().
										Label("close-open-file-"+sanitizeProjectSlug(of.Title)).
										Style(
											style.Width(14),
											style.Height(14),
											style.Align(style.Center),
											style.Justify(style.Center),
											style.Radius(3),
											style.Cursor(style.CursorPointer),
											style.Hover(style.Background(p.Hover)),
										).
										OnClick(func() {
											st.closeOpenRightFile(s, of.Path)
										}).
										Children(func() {
											components.Icon("close", 9, p.Faint)
										})
								})
						}
					})

				renderProjectSourcePane(p, s, currentOpen.Path, currentOpen.Content, currentOpen.Lang, currentOpen.ErrMsg)
			})
		return
	}

	// Default File Tree view matching uploaded_media_1796701917455.jpg right column 1:1
	gitStatus := computeGitTreeStatus(changes)

	myui.Column().
		Label("projects-companion-files").
		Style(style.Grow(1), style.MinHeight(0), style.Background(p.Page)).
		Children(func() {
			// 32px sub-header: <repo.Name> on left | collapseAll (⤡) on right
			myui.Row().
				Style(
					style.Height(32),
					style.Width(style.Percent(100)),
					style.NoShrink(true),
					style.PaddingX(12),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Text(repo.Name).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12.5),
						style.FontWeight(500),
						style.TextColor(p.Ink),
						style.NoWrap(true),
					)
					myui.Row().Style(style.Align(style.Center), style.Gap(2)).Children(func() {
						if len(openFiles) > 0 {
							myui.ButtonBase().
								Label("right-files-resume-open").
								Style(
									style.Height(22),
									style.PaddingX(6),
									style.Align(style.Center),
									style.Radius(5),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									st.mu.Lock()
									st.ActiveOpenFile = openFiles[len(openFiles)-1].Path
									st.mu.Unlock()
									st.bump(s)
								}).
								Children(func() {
									myui.Text(openFiles[len(openFiles)-1].Title).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(10.5),
										style.TextColor(p.Accent),
										style.NoWrap(true),
									)
								})
						}
						myui.ButtonBase().
							Label("right-files-collapse-all").
							Tooltip(locales.ProjectsCollapseAllFolders()).
							Style(
								style.Width(22),
								style.Height(22),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(5),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								st.mu.Lock()
								clear(st.ExpandedTreeDirs)
								st.mu.Unlock()
								st.bump(s)
							}).
							Children(func() {
								components.Icon("collapseAll", 12, p.Faint)
							})
					})
				})

			if len(tree) == 0 {
				myui.Text(locales.ProjectsNoFilesFoundIn()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Faint),
					style.Padding(12),
				)
				return
			}

			components.ScrollContainer(p, func() {
				myui.Column().
					Style(style.Padding(6, 8, 12, 8), style.Gap(1), style.Width(style.Percent(100))).
					Children(func() {
						renderGitFileTreeNodes(p, s, st, repo, tree, gitStatus, expandedDirs, 0)
					})
			}).Style(style.Grow(1), style.MinHeight(0))
		})
}

func renderGitFileTreeNodes(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	nodes []widgets.TreeItemNode,
	gitStatus map[string]string,
	expandedDirs map[string]bool,
	depth int,
) {
	for _, n := range nodes {
		node := n
		isDir := node.Icon == "folder" || len(node.Children) > 0
		isExp := expandedDirs[node.ID]
		gst := gitStatus[filepath.ToSlash(node.ID)]

		textCol := p.Ink
		iconCol := p.Muted
		var dotCol style.Color
		hasDot := false
		switch gst {
		case "M":
			textCol = p.WarnInk
			iconCol = p.WarnInk
			dotCol = p.WarnInk
			hasDot = true
		case "A":
			textCol = p.Leaf
			iconCol = p.Leaf
			dotCol = p.Leaf
			hasDot = true
		}

		indent := float32(depth * 14)
		if !isDir {
			indent += 14
		}

		myui.ButtonBase().
			Label("tree-node-"+sanitizeProjectSlug(node.ID)).
			Style(
				style.Direction(style.Horizontal),
				style.Width(style.Percent(100)),
				style.Height(26),
				style.NoShrink(true),
				style.Padding(0, 8, 0, 6+indent),
				style.Gap(6),
				style.Align(style.Center),
				style.Radius(5),
				style.Cursor(style.CursorPointer),
				style.Hover(style.Background(p.Hover)),
			).
			OnClick(func() {
				if isDir {
					st.toggleTreeDir(s, repo, node.ID)
				} else {
					st.openFileInPrimarySource(s, repo, node.ID)
				}
			}).
			Children(func() {
				if isDir {
					chev := "expand"
					if isExp {
						chev = "choose"
					}
					components.Icon(chev, 10, p.Faint)
					components.Icon("folder", 13.5, iconCol)
				} else {
					components.Icon("file", 13, iconCol)
				}
				myui.Text(node.Label).Style(
					style.Grow(1),
					style.MinWidth(0),
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.FontWeight(400),
					style.TextColor(textCol),
					style.NoWrap(true),
					style.Overflow(style.Clip),
				)
				if hasDot {
					components.StatusDot(6, dotCol)
				}
			})

		if isDir && isExp && len(node.Children) > 0 {
			renderGitFileTreeNodes(p, s, st, repo, node.Children, gitStatus, expandedDirs, depth+1)
		}
	}
}

func renderRightBranchesTab(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	branchNotice string,
) {
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	st.mu.Lock()
	branches := append([]projectGitBranch(nil), repo.Branches...)
	worktrees := append([]projectWorktreeItem(nil), repo.Worktrees...)
	isGit := repo.IsGit
	st.mu.Unlock()

	if !isGit {
		myui.Column().
			Label("projects-right-branches").
			Style(style.Grow(1), style.Padding(16)).
			Children(func() {
				myui.Text(locales.ProjectsNotAGitRepository()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.TextColor(p.Muted),
				)
			})
		return
	}

	var localBranches, remoteBranches []projectGitBranch
	for _, b := range branches {
		if b.Remote {
			remoteBranches = append(remoteBranches, b)
		} else {
			localBranches = append(localBranches, b)
		}
	}

	myui.Column().
		Label("projects-right-branches").
		Style(style.Grow(1), style.MinHeight(0), style.Background(p.Page)).
		Children(func() {
			// Create new branch strip
			myui.Row().
				Style(
					style.NoShrink(true),
					style.Padding(10, 10, 10, 10),
					style.Gap(6),
					style.Align(style.Center),
					style.Background(p.Side),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					components.TextField(st.NewBranchInput, locales.ProjectsNewBranchName(), p).Style(style.Grow(1))
					components.ActionButtonWithIcon("add", locales.ProjectsCreate(), components.ButtonSecondary, p).
						Label("right-branch-create").
						Style(style.Height(26), style.NoShrink(true)).
						OnClick(func() {
							name := strings.TrimSpace(st.NewBranchInput.Get())
							if name == "" {
								return
							}
							if err := gitCreateBranch(wt, name); err != nil {
								st.mu.Lock()
								st.BranchNotice = err.Error()
								st.mu.Unlock()
							} else {
								st.NewBranchInput.Set("")
								st.mu.Lock()
								st.BranchNotice = locales.ProjectsCreatedCheckedOut() + name
								st.mu.Unlock()
								st.refreshRepoDiskState(repo)
							}
							st.bump(s)
						})
				})

			if branchNotice != "" {
				myui.Text(branchNotice).Style(
					style.Padding(6, 12, 2, 12),
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11),
					style.TextColor(p.OkInk),
				)
			}

			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Padding(10, 10, 14, 10), style.Gap(12), style.Width(style.Percent(100))).Children(func() {
					// Local Branches
					myui.Column().Style(style.Gap(3)).Children(func() {
						myui.Textf("%s (%d)", locales.ProjectsLocalBranches(), len(localBranches)).Style(
							style.Padding(0, 4, 2, 4),
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(500),
							style.TextColor(p.Faint),
						)
						for _, br := range localBranches {
							b := br
							bg := style.Transparent
							fg := p.Ink
							if b.Current {
								bg = p.Selected
							}
							myui.ButtonBase().
								Label("branch-row-"+sanitizeProjectSlug(b.Name)).
								Style(
									style.Direction(style.Horizontal),
									style.Width(style.Percent(100)),
									style.Height(28),
									style.PaddingX(8),
									style.Gap(6),
									style.Align(style.Center),
									style.Radius(6),
									style.Background(bg),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									if b.Current {
										return
									}
									if err := gitCheckoutBranch(wt, b.Name); err != nil {
										st.mu.Lock()
										st.BranchNotice = err.Error()
										st.mu.Unlock()
									} else {
										st.mu.Lock()
										st.BranchNotice = locales.ProjectsSwitchedTo() + b.Name
										st.mu.Unlock()
										st.refreshRepoDiskState(repo)
									}
									st.bump(s)
								}).
								Children(func() {
									if b.Current {
										components.Icon("check", 12, p.Accent)
									} else {
										components.Icon("branch", 12, p.Faint)
									}
									myui.Text(b.Name).Style(
										style.Grow(1),
										style.MinWidth(0),
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(12),
										style.FontWeight(500),
										style.TextColor(fg),
										style.NoWrap(true),
									)
									if b.Upstream != "" {
										myui.Text(b.Upstream).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
											style.NoWrap(true),
										)
									}
								})
						}
					})

					// Worktrees section
					if len(worktrees) > 0 {
						myui.Column().Style(style.Gap(3)).Children(func() {
							myui.Textf("%s (%d)", locales.ProjectsWorktrees(), len(worktrees)).Style(
								style.Padding(0, 4, 2, 4),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.FontWeight(500),
								style.TextColor(p.Faint),
							)
							for _, item := range worktrees {
								wItem := item
								isAct := filepath.Clean(wt) == filepath.Clean(wItem.Path)
								bg := p.Elevated
								border := p.Line
								if isAct {
									bg = p.Selected
									border = p.Accent
								}
								myui.ButtonBase().
									Label("right-worktree-"+sanitizeProjectSlug(wItem.Branch)).
									Style(
										style.Direction(style.Vertical),
										style.Align(style.Start),
										style.Width(style.Percent(100)),
										style.Padding(7, 8, 7, 8),
										style.Gap(3),
										style.Radius(7),
										style.Background(bg),
										style.BorderWidth(1),
										style.BorderColor(border),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										st.mu.Lock()
										repo.ActiveWorktree = wItem.Path
										repo.Branch = wItem.Branch
										st.mu.Unlock()
										st.refreshRepoDiskState(repo)
										st.bump(s)
									}).
									Children(func() {
										myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(5)).Children(func() {
											components.Icon("branch", 11.5, p.Accent)
											myui.Text(wItem.Branch).Style(
												style.Grow(1),
												style.MinWidth(0),
												style.Font(components.DefaultTypography.Mono),
												style.FontSize(11.5),
												style.FontWeight(500),
												style.TextColor(p.Ink),
												style.NoWrap(true),
											)
											if wItem.Main {
												components.PillBadge(locales.ProjectsMain(), p)
											}
										})
										myui.Text(compactMiddlePath(wItem.Path, 38)).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
											style.NoWrap(true),
										)
									})
							}
						})
					}

					// Remote Branches
					if len(remoteBranches) > 0 {
						myui.Column().Style(style.Gap(2)).Children(func() {
							myui.Textf("%s (%d)", locales.ProjectsRemoteBranches(), len(remoteBranches)).Style(
								style.Padding(0, 4, 2, 4),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.FontWeight(500),
								style.TextColor(p.Faint),
							)
							for _, br := range remoteBranches {
								b := br
								myui.Row().Style(style.Height(24), style.PaddingX(8), style.Gap(6), style.Align(style.Center)).Children(func() {
									components.Icon("branch", 11, p.Faint)
									myui.Text(b.Name).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(11.5),
										style.TextColor(p.Muted),
										style.NoWrap(true),
									)
								})
							}
						})
					}
				})
			}).Style(style.Grow(1), style.MinHeight(0))
		})
}

func renderRightCommitsTab(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry) {
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	st.mu.Lock()
	commits := append([]projectGitCommit(nil), repo.CommitsList...)
	selHash := st.SelectedCommitHash
	selDiff := st.SelectedCommitDiff
	isGit := repo.IsGit
	st.mu.Unlock()

	if !isGit {
		myui.Column().
			Label("projects-right-commits").
			Style(style.Grow(1), style.Padding(16)).
			Children(func() {
				myui.Text(locales.ProjectsNotAGitRepository()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.TextColor(p.Muted),
				)
			})
		return
	}

	myui.Column().
		Label("projects-right-commits").
		Style(style.Grow(1), style.MinHeight(0), style.Background(p.Page)).
		Children(func() {
			// If a commit is selected, show its real git show diff with a back button
			if selHash != "" {
				var selCommit *projectGitCommit
				for i := range commits {
					if commits[i].Hash == selHash {
						selCommit = &commits[i]
						break
					}
				}
				myui.Row().
					Style(
						style.Height(32),
						style.Width(style.Percent(100)),
						style.NoShrink(true),
						style.PaddingX(8),
						style.Gap(6),
						style.Align(style.Center),
						style.Background(p.Side),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
					).
					Children(func() {
						myui.ButtonBase().
							Label("right-commits-back").
							Style(
								style.Direction(style.Horizontal),
								style.Height(22),
								style.PaddingX(6),
								style.Gap(4),
								style.Align(style.Center),
								style.Radius(5),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								st.mu.Lock()
								st.SelectedCommitHash = ""
								st.SelectedCommitDiff = ""
								st.mu.Unlock()
								st.bump(s)
							}).
							Children(func() {
								myui.Text("← "+locales.ProjectsCommits2()).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11.5),
									style.FontWeight(500),
									style.TextColor(p.Muted),
									style.NoWrap(true),
								)
							})
						if selCommit != nil {
							myui.Text(selCommit.ShortHash).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11),
								style.FontWeight(500),
								style.TextColor(p.Accent),
								style.NoWrap(true),
							)
							myui.Text(projectsTruncateRunes(selCommit.Subject, 28)).Style(
								style.Grow(1),
								style.MinWidth(0),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.TextColor(p.Ink),
								style.NoWrap(true),
							)
						}
					})

				components.ScrollContainer(p, func() {
					myui.Box().Style(style.Padding(10), style.Width(style.Percent(100))).Children(func() {
						widgets.CodeBlock(p, widgets.CodeBlockOptions{
							Language:        "diff",
							Code:            selDiff,
							Highlight:       widgets.ShikiHighlight,
							ShowLineNumbers: false,
							OnCopy: func(code string) {
								platform.ClipboardWrite(code)
							},
						})
					})
				}).Style(style.Grow(1), style.MinHeight(0))
				return
			}

			// Commit history list
			myui.Row().
				Style(
					style.Height(32),
					style.Width(style.Percent(100)),
					style.NoShrink(true),
					style.PaddingX(12),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Textf("%s · %d", repo.Branch, len(commits)).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(11.5),
						style.FontWeight(500),
						style.TextColor(p.Muted),
						style.NoWrap(true),
					)
					components.IconButton("refresh", locales.ProjectsRefreshCommits(), false, p).
						Label("right-commits-refresh").
						OnClick(func() {
							st.refreshRepoDiskState(repo)
							st.bump(s)
						})
				})

			if len(commits) == 0 {
				myui.Text(locales.ProjectsNoGitCommitsFound()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Faint),
					style.Padding(14),
				)
				return
			}

			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Padding(8, 10, 12, 10), style.Gap(4), style.Width(style.Percent(100))).Children(func() {
					for _, cm := range commits {
						c := cm
						myui.ButtonBase().
							Label("commit-row-"+c.ShortHash).
							Style(
								style.Direction(style.Vertical),
								style.Align(style.Start),
								style.Width(style.Percent(100)),
								style.Padding(8, 10, 8, 10),
								style.Gap(4),
								style.Radius(7),
								style.Background(p.Elevated),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								diffText := loadRealGitCommitDiff(wt, c.Hash)
								st.mu.Lock()
								st.SelectedCommitHash = c.Hash
								st.SelectedCommitDiff = diffText
								st.mu.Unlock()
								st.bump(s)
							}).
							Children(func() {
								myui.Text(projectsTruncateRunes(c.Subject, 52)).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12.5),
									style.FontWeight(500),
									style.TextColor(p.Ink),
									style.NoWrap(true),
									style.Overflow(style.Clip),
								)
								myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
									myui.Text(c.ShortHash).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(11),
										style.FontWeight(500),
										style.TextColor(p.Accent),
										style.NoWrap(true),
									)
									myui.Text(c.Author).Style(
										style.Grow(1),
										style.MinWidth(0),
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11),
										style.TextColor(p.Muted),
										style.NoWrap(true),
									)
									myui.Text(c.RelTime).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(10.5),
										style.TextColor(p.Faint),
										style.NoWrap(true),
									)
								})
							})
					}
				})
			}).Style(style.Grow(1), style.MinHeight(0))
		})
}

func renderRightTerminalTab(p components.Palette, s *shell.Shell, st *projectsViewState) {
	myui.Column().
		Label("projects-right-terminal").
		Style(style.Grow(1), style.MinHeight(0), style.Background(p.Page)).
		Children(func() {
			// 32px multi-instance terminal sub-tab strip: [zsh 1 ×] [zsh 2 ×] [+]
			myui.Dynamic(func() {
				if s != nil && s.Rev != nil {
					_ = s.Rev.Get()
				}
				if st.rev != nil {
					_ = st.rev.Get()
				}
				st.mu.Lock()
				repo := st.activeRepoLocked()
				if repo == nil {
					st.mu.Unlock()
					return
				}
				wt := repo.ActiveWorktree
				if wt == "" {
					wt = repo.Path
				}
				if len(st.RightTerminals) == 0 {
					seq := st.NextTabSeq
					st.NextTabSeq++
					tid := fmt.Sprintf("term-%d", seq)
					st.RightTerminals = append(st.RightTerminals, rightTerminalTab{
						TermID: tid,
						Title:  fmt.Sprintf("%s %d", shellDisplayTitle(resolveLoginShell()), seq),
					})
					st.ActiveRightTermID = tid
					st.ensurePTYLocked(s, tid, wt, p.Terminal)
				}
				terms := append([]rightTerminalTab(nil), st.RightTerminals...)
				activeID := st.ActiveRightTermID
				if activeID == "" && len(terms) > 0 {
					activeID = terms[0].TermID
					st.ActiveRightTermID = activeID
				}
				st.mu.Unlock()

				myui.Row().
					Style(
						style.Height(32),
						style.Width(style.Percent(100)),
						style.NoShrink(true),
						style.PaddingX(8),
						style.Gap(4),
						style.Align(style.Center),
						style.Background(p.Side),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
					).
					Children(func() {
						for _, rt := range terms {
							cur := rt
							isAct := cur.TermID == activeID
							bg := style.Transparent
							fg := p.Muted
							if isAct {
								bg = p.Page
								fg = p.Ink
							}
							myui.Row().
								Style(
									style.Height(22),
									style.Padding(0, 4, 0, 7),
									style.Gap(4),
									style.Align(style.Center),
									style.Radius(5),
									style.Background(bg),
									style.NoShrink(true),
								).
								Children(func() {
									myui.ButtonBase().
										Label("right-term-tab-"+cur.TermID).
										Style(
											style.Direction(style.Horizontal),
											style.Gap(4),
											style.Align(style.Center),
											style.Cursor(style.CursorPointer),
										).
										OnClick(func() {
											st.mu.Lock()
											st.ActiveRightTermID = cur.TermID
											st.mu.Unlock()
											st.bump(s)
										}).
										Children(func() {
											components.Icon("terminal", 11.5, fg)
											myui.Text(cur.Title).Style(
												style.Font(components.DefaultTypography.Mono),
												style.FontSize(11),
												style.FontWeight(500),
												style.TextColor(fg),
												style.NoWrap(true),
											)
										})
									myui.ButtonBase().
										Label("close-right-term-"+cur.TermID).
										Style(
											style.Width(14),
											style.Height(14),
											style.Align(style.Center),
											style.Justify(style.Center),
											style.Radius(3),
											style.Cursor(style.CursorPointer),
											style.Hover(style.Background(p.Hover)),
										).
										OnClick(func() {
											st.closeRightTerminal(s, cur.TermID)
										}).
										Children(func() {
											components.Icon("close", 9, p.Faint)
										})
								})
						}

						myui.ButtonBase().
							Label("right-term-new").
							Tooltip(locales.ProjectsNewTerminal()).
							Style(
								style.Width(22),
								style.Height(22),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(5),
								style.Cursor(style.CursorPointer),
								style.NoShrink(true),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								st.openNewRightTerminal(p, s, repo)
							}).
							Children(func() {
								components.Icon("add", 12, p.Muted)
							})
					})
			})

			renderProjectTerminalPane(p, s, st)
		})
}

func renderCompanionGitDiff(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	diffMode widgets.DiffMode,
	selectedDiffPath string,
	selectedDiffStaged bool,
	diffOldText string,
	diffNewText string,
	commitNotice string,
	prNotice string,
) {
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	st.mu.Lock()
	changes := make([]projectGitChange, len(repo.Changes))
	copy(changes, repo.Changes)
	isGit := repo.IsGit
	gitErr := repo.GitError
	st.mu.Unlock()

	if !isGit {
		msg := locales.ProjectsNotAGitRepository()
		if gitErr != "" {
			msg = gitErr
		}
		myui.Column().
			Label("projects-companion-diff").
			Style(style.Grow(1), style.Padding(20), style.Gap(8)).
			Children(func() {
				myui.Text(msg).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.TextColor(p.Muted))
			})
		return
	}

	stagedCount := 0
	var activeChange *projectGitChange
	for i := range changes {
		if changes[i].Staged {
			stagedCount++
		}
		if changes[i].Path == selectedDiffPath && changes[i].Staged == selectedDiffStaged {
			activeChange = &changes[i]
		}
	}
	if activeChange == nil && len(changes) > 0 {
		activeChange = &changes[0]
	}

	myui.Column().
		Label("projects-companion-diff").
		Style(style.Grow(1), style.MinHeight(0), style.Background(p.Page)).
		Children(func() {
			// Real Git Commit & PR strip
			myui.Column().
				Style(
					style.NoShrink(true),
					style.Padding(10, 12, 10, 12),
					style.Gap(8),
					style.Background(p.Side),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					components.TextField(st.CommitMsg, locales.ProjectsCommitMessage(), p)
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						components.ActionButtonWithIcon("check", fmt.Sprintf("%s (%d)", locales.ProjectsCommit(), stagedCount), components.ButtonPrimary, p).
							Label("projects-git-commit").
							Style(style.Height(26)).
							OnClick(func() {
								msg := strings.TrimSpace(st.CommitMsg.Get())
								if msg == "" {
									st.mu.Lock()
									st.CommitNotice = locales.ProjectsEnterACommitMessage()
									st.mu.Unlock()
									st.bump(s)
									return
								}
								if stagedCount == 0 {
									st.mu.Lock()
									st.CommitNotice = locales.ProjectsStageAtLeastOne()
									st.mu.Unlock()
									st.bump(s)
									return
								}
								if _, err := gitCommitStaged(wt, msg); err != nil {
									st.mu.Lock()
									st.CommitNotice = err.Error()
									st.mu.Unlock()
								} else {
									st.mu.Lock()
									st.CommitNotice = fmt.Sprintf("%s: %s", locales.ProjectsCommitted(), msg)
									st.mu.Unlock()
									st.CommitMsg.Set("")
									st.refreshRepoDiskState(repo)
								}
								st.bump(s)
							})

						components.ActionButton(locales.ProjectsStageAll(), components.ButtonSecondary, p).
							Label("projects-git-stage-all").
							Style(style.Height(26)).
							OnClick(func() {
								if err := gitStageAll(wt); err != nil {
									st.mu.Lock()
									st.CommitNotice = err.Error()
									st.mu.Unlock()
								} else {
									st.mu.Lock()
									st.CommitNotice = locales.ProjectsStagedAllChangesGit()
									st.mu.Unlock()
									st.refreshRepoDiskState(repo)
								}
								st.bump(s)
							})

						components.ActionButtonWithIcon("branch", locales.ProjectsCreatePr(), components.ButtonSecondary, p).
							Label("projects-git-pr").
							Style(style.Height(26)).
							OnClick(func() {
								notice := fmt.Sprintf("PR %s -> main", repo.Branch)
								if s.Bridge != nil {
									ctx, cancel := rpcTimeoutCtx()
									defer cancel()
									dry := true
									if _, err := s.Bridge.Call(ctx, protocol.EndpointRepoPrSubmit.Op(), protocol.SubmitBranch{
										Cwd:    wt,
										Branch: repo.Branch,
										Base:   "main",
										Title:  "feat(" + repo.Name + "): workspace updates",
										DryRun: &dry,
									}); err != nil {
										notice = err.Error()
									}
								}
								st.mu.Lock()
								st.PRNotice = notice
								st.mu.Unlock()
								st.bump(s)
							})

						components.IconButton("refresh", locales.ProjectsRefreshGit(), false, p).
							Label("projects-git-refresh").
							OnClick(func() {
								st.refreshRepoDiskState(repo)
								st.bump(s)
							})
					})
					if commitNotice != "" {
						myui.Text(commitNotice).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.OkInk))
					}
					if prNotice != "" {
						myui.Text(prNotice).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Water))
					}
				})

			// Real changed files list (grouped by 已暂存 / 未暂存) + real DiffView
			var stagedList, unstagedList []projectGitChange
			for _, ch := range changes {
				if ch.Staged {
					stagedList = append(stagedList, ch)
				} else {
					unstagedList = append(unstagedList, ch)
				}
			}

			renderChangeSection := func(sectionTitle string, list []projectGitChange) {
				if len(list) == 0 {
					return
				}
				myui.Column().Style(style.Gap(4)).Children(func() {
					myui.Textf("%s (%d)", sectionTitle, len(list)).Style(
						style.Padding(0, 2, 2, 2),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(500),
						style.TextColor(p.Faint),
					)
					for _, ch := range list {
						cur := ch
						isSel := activeChange != nil && activeChange.Path == cur.Path && activeChange.Staged == cur.Staged
						bg := p.Elevated
						border := p.Line
						if isSel {
							bg = p.Selected
							border = p.Accent
						}
						statusCol := p.WarnInk
						if cur.Status == "A" {
							statusCol = p.Leaf
						} else if cur.Status == "D" {
							statusCol = p.Berry
						}
						myui.Row().
							Style(
								style.Width(style.Percent(100)),
								style.Padding(5, 8, 5, 8),
								style.Gap(6),
								style.Align(style.Center),
								style.Radius(6),
								style.Background(bg),
								style.BorderWidth(1),
								style.BorderColor(border),
							).
							Children(func() {
								myui.ButtonBase().
									Label("diff-file-"+filepath.Base(cur.Path)).
									Style(
										style.Direction(style.Horizontal),
										style.Grow(1),
										style.MinWidth(0),
										style.Gap(6),
										style.Align(style.Center),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										st.mu.Lock()
										st.SelectedDiffPath = cur.Path
										st.SelectedDiffStaged = cur.Staged
										repoID := repo.ID
										st.mu.Unlock()
										pending := &pendingDiffLoad{repoID: repoID, wt: wt, change: cur}
										if platform.IsAppRunning() {
											st.bump(s)
											st.runBackgroundTask("git-diff-"+cur.Path, func(context.Context) {
												st.applyPendingDiffLoad(pending)
												st.wakeFromBackground(s)
											})
											return
										}
										st.applyPendingDiffLoad(pending)
										st.bump(s)
									}).
									Children(func() {
										myui.Text(cur.Status).Style(
											style.Width(12),
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(11),
											style.FontWeight(500),
											style.TextColor(statusCol),
										)
										myui.Text(cur.Path).Style(
											style.Grow(1),
											style.MinWidth(0),
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(11.5),
											style.TextColor(p.Ink),
											style.NoWrap(true),
										)
										myui.Textf("+%d -%d", cur.Added, cur.Removed).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
											style.NoWrap(true),
										)
									})

								stageLbl := locales.ProjectsStage()
								stageIcon := "add"
								if cur.Staged {
									stageLbl = locales.ProjectsUnstage()
									stageIcon = "minus"
								}
								components.CompactIconButton(stageIcon, stageLbl, components.CompactToneDefault, p).
									Label("toggle-stage-" + filepath.Base(cur.Path)).
									OnClick(func() {
										runStage := func() {
											var err error
											if cur.Staged {
												err = gitUnstageFile(wt, cur.Path)
											} else {
												err = gitStageFile(wt, cur.Path)
											}
											if err != nil {
												st.mu.Lock()
												st.CommitNotice = err.Error()
												st.mu.Unlock()
											}
											st.refreshRepoDiskState(repo)
										}
										if platform.IsAppRunning() {
											st.runBackgroundTask("git-stage-"+cur.Path, func(context.Context) {
												runStage()
												st.wakeFromBackground(s)
											})
											return
										}
										runStage()
										st.bump(s)
									})
							})
					}
				})
			}

			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Padding(10, 12, 12, 12), style.Gap(10), style.Width(style.Percent(100))).Children(func() {
					renderChangeSection(locales.ProjectsStaged(), stagedList)
					renderChangeSection(locales.ProjectsUnstaged(), unstagedList)

					if activeChange != nil {
						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
							myui.Text(activeChange.Path).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11.5),
								style.FontWeight(500),
								style.TextColor(p.Ink),
							)
							modeID := "unified"
							if diffMode == widgets.DiffSplit {
								modeID = "split"
							}
							segmentedTabs([]labeledSegment{
								{ID: "unified", Display: locales.ProjectsUnified(), TestLabel: "Unified Diff"},
								{ID: "split", Display: locales.ProjectsSplit(), TestLabel: "Split Diff"},
							}, modeID, false, func(next string) {
								st.mu.Lock()
								if next == "split" {
									st.DiffMode = widgets.DiffSplit
								} else {
									st.DiffMode = widgets.DiffUnified
								}
								st.mu.Unlock()
								st.bump(s)
							}, p)
						})

						lines := widgets.ComputeLineDiff(diffOldText, diffNewText)
						if diffMode == widgets.DiffSplit {
							renderSideBySideDiff(p, activeChange.Path, lines)
						} else {
							widgets.DiffView(p, widgets.DiffViewOptions{
								Title: activeChange.Path,
								Mode:  widgets.DiffUnified,
								Lines: lines,
							})
						}
					} else {
						myui.Text(locales.ProjectsWorkingTreeCleanNo()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Faint),
							style.Padding(12),
						)
					}
				})
			}).Style(style.Grow(1), style.MinHeight(0))
		})
}

func renderSideBySideDiff(p components.Palette, title string, lines []widgets.DiffLine) {
	myui.Column().
		Label("projects-split-diff").
		Style(
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Radius(components.DefaultRadii.MD),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.Row().Style(style.Height(26), style.PaddingX(10), style.Align(style.Center), style.Background(p.Side)).Children(func() {
				myui.Text(title+" · Split").Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(11),
					style.TextColor(p.Muted),
				)
			})
			components.Divider(p)
			for _, line := range lines {
				l := line
				leftBg, rightBg := style.Transparent, style.Transparent
				leftText, rightText := "", ""
				switch l.Kind {
				case widgets.DiffRemoved:
					leftBg = p.RemovedBg
					leftText = "- " + l.Text
				case widgets.DiffAdded:
					rightBg = p.AddedBg
					rightText = "+ " + l.Text
				default:
					leftText = "  " + l.Text
					rightText = "  " + l.Text
				}
				myui.Row().Style(style.Width(style.Percent(100))).Children(func() {
					myui.Box().Style(
						style.Width(style.Percent(50)),
						style.Padding(2, 6, 2, 6),
						style.Background(leftBg),
						style.BorderWidth(0, 1, 0, 0),
						style.BorderColor(p.Line),
					).Children(func() {
						myui.Text(leftText).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11),
							style.TextColor(p.Ink),
						)
					})
					myui.Box().Style(
						style.Width(style.Percent(50)),
						style.Padding(2, 6, 2, 6),
						style.Background(rightBg),
					).Children(func() {
						myui.Text(rightText).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11),
							style.TextColor(p.Ink),
						)
					})
				})
			}
		})
}

func renderCompanionTrajectoryMinimap(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry) {
	st.mu.Lock()
	var sid string
	if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
		sid = sw.SessionID()
	}
	events := append([]protocol.SessionEvent(nil), st.SessionEvents[sid]...)
	st.mu.Unlock()

	editedFiles := ExtractHudEditedFiles(events)

	components.ScrollContainer(p, func() {
		myui.Column().
			Label("projects-companion-history").
			Style(style.Padding(12), style.Gap(10), style.Width(style.Percent(100))).
			Children(func() {
				if len(editedFiles) > 0 {
					myui.Column().Style(style.Gap(4)).Children(func() {
						myui.Textf("%s (%d)", locales.ProjectsEditedFiles(), len(editedFiles)).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(500),
							style.TextColor(p.Faint),
						)
						for _, fp := range editedFiles {
							item := fp
							myui.ButtonBase().
								Label("traj-file-"+sanitizeProjectSlug(filepath.Base(item.Path))).
								Style(
									style.Direction(style.Horizontal),
									style.Width(style.Percent(100)),
									style.Height(26),
									style.PaddingX(8),
									style.Gap(6),
									style.Align(style.Center),
									style.Radius(6),
									style.Background(p.Elevated),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									st.openFileInPrimarySource(s, repo, item.Path)
								}).
								Children(func() {
									components.Icon("file", 12, p.Accent)
									myui.Text(item.Path).Style(
										style.Grow(1),
										style.MinWidth(0),
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(11.5),
										style.TextColor(p.Ink),
										style.NoWrap(true),
									)
									if item.Added > 0 || item.Removed > 0 {
										myui.Textf("+%d -%d", item.Added, item.Removed).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
											style.NoWrap(true),
										)
									}
								})
						}
					})
				}

				myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
					myui.Text(locales.ProjectsExecutionTrajectory()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(500),
						style.TextColor(p.Ink),
					)
					if sid != "" {
						components.IconButton("refresh", locales.ProjectsRefreshTrajectory(), false, p).OnClick(func() {
							st.loadSessionEventsRPC(s, sid)
							st.bump(s)
						})
					}
				})
				if len(events) == 0 {
					myui.Text(locales.ProjectsNoPersistedTrajectoryEvents()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.TextColor(p.Faint),
						style.Padding(6),
					)
					return
				}
				stepDurations := ComputeStepDurations(events)
				zh := s != nil && s.Locale == protocol.LocaleZh
				for _, ev := range events {
					cur := ev
					if cur.Type == protocol.SessionEventTypeLlmUsage || cur.Type == protocol.SessionEventTypeRunStart || cur.Type == protocol.SessionEventTypeRunEnd {
						continue
					}
					dotCol := p.Leaf
					if cur.IsFailure() || (cur.Ok != nil && !*cur.Ok) {
						dotCol = p.Berry
					} else if cur.Type == protocol.SessionEventTypePermissionRequest || cur.Type == protocol.SessionEventTypeInteractionRequest {
						dotCol = p.Wheat
					} else if cur.Type == protocol.SessionEventTypeAssistantThinking {
						dotCol = p.Muted
					} else if cur.Type == protocol.SessionEventTypeToolCall && cur.Ok == nil {
						dotCol = p.Water
					}
					title := string(cur.Type)
					detail := cur.Summary()
					var pv ToolPreviewData
					isTool := cur.Type == protocol.SessionEventTypeToolCall
					switch cur.Type {
					case protocol.SessionEventTypeUserMessage:
						if zh {
							title = "用户消息"
						} else {
							title = "User"
						}
					case protocol.SessionEventTypeAssistantMessage:
						if zh {
							title = "回复"
						} else {
							title = "Assistant"
						}
					case protocol.SessionEventTypeAssistantThinking:
						if zh {
							title = "深度思考"
						} else {
							title = "Thinking"
						}
					case protocol.SessionEventTypeToolCall:
						pv = BuildToolPreview(cur)
						verb := ToolOperationVerb(cur, pv, zh)
						if verb != "" {
							title = verb
						} else {
							title = pv.ToolName
						}
						detail = pv.Title
					}
					dur := FormatChatDurationLocale(stepDurations[cur.Seq], zh)
					myui.Column().
						Style(
							style.Width(style.Percent(100)),
							style.Padding(7, 10, 7, 10),
							style.Gap(4),
							style.Radius(8),
							style.Background(p.Elevated),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Grow(1), style.MinWidth(0)).Children(func() {
									components.StatusDot(6, dotCol)
									myui.Text(title).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11.5),
										style.FontWeight(500),
										style.TextColor(p.Ink),
										style.NoWrap(true),
									)
								})
								myui.Row().Style(style.Align(style.Center), style.Gap(5), style.NoShrink(true)).Children(func() {
									if isTool {
										renderToolHeaderChips(p, pv, zh)
									}
									if dur != "" {
										myui.Text(dur).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
											style.NoWrap(true),
										)
									}
								})
							})
							if txt := strings.TrimSpace(detail); txt != "" {
								fam := components.DefaultTypography.Sans
								if isTool && (pv.Kind == ToolPreviewRead || pv.Kind == ToolPreviewEdit || pv.Kind == ToolPreviewSearch || (pv.Kind == ToolPreviewBash && pv.Description == "")) {
									fam = components.DefaultTypography.Mono
								}
								myui.Text(projectsTruncateRunes(txt, 96)).Style(
									style.Font(fam),
									style.FontSize(11.5),
									style.TextColor(p.Muted),
								)
							}
						})
				}
			})
	}).Style(style.Grow(1), style.MinHeight(0))
}

func renderProjectsEmptyState(p components.Palette, s *shell.Shell, _ *projectsViewState) {
	// Quiet centered muted text matching real pane_layout.rs:21-38 (zero giant card!)
	myui.Column().
		Label("projects-empty-state").
		Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(32)).
		Children(func() {
			myui.Text(locales.ProjectsNoProjectOpenYet()).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(13),
				style.FontWeight(400),
				style.TextColor(p.Muted),
			)
		})
}

func (st *projectsViewState) switchRightHubTab(s *shell.Shell, tab rightHubTab, toggleIfSame bool) {
	st.mu.Lock()
	if toggleIfSame && st.RightPaneOpen && st.ActiveRightTab == tab {
		st.RightPaneOpen = false
	} else {
		st.RightPaneOpen = true
		st.ActiveRightTab = tab
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) openOrFocusRightTerminal(p components.Palette, s *shell.Shell, repo *projectRepoEntry) {
	if repo == nil {
		return
	}
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	st.mu.Lock()
	st.RightPaneOpen = true
	st.ActiveRightTab = rightTabTerminal
	if len(st.RightTerminals) == 0 {
		seq := st.NextTabSeq
		st.NextTabSeq++
		tid := fmt.Sprintf("term-%d", seq)
		st.RightTerminals = append(st.RightTerminals, rightTerminalTab{
			TermID: tid,
			Title:  fmt.Sprintf("%s %d", shellDisplayTitle(resolveLoginShell()), seq),
		})
		st.ActiveRightTermID = tid
		st.ensurePTYLocked(s, tid, wt, p.Terminal)
		repo.Layout.OpenCompanion(workspace.NewTerminalPane(tid))
	} else if st.ActiveRightTermID == "" {
		st.ActiveRightTermID = st.RightTerminals[0].TermID
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) openNewRightTerminal(p components.Palette, s *shell.Shell, repo *projectRepoEntry) {
	if repo == nil {
		return
	}
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	st.mu.Lock()
	st.SessionMenuOpenID = ""
	st.RightPaneOpen = true
	st.ActiveRightTab = rightTabTerminal
	seq := st.NextTabSeq
	st.NextTabSeq++
	tid := fmt.Sprintf("term-%d", seq)
	st.RightTerminals = append(st.RightTerminals, rightTerminalTab{
		TermID: tid,
		Title:  fmt.Sprintf("%s %d", shellDisplayTitle(resolveLoginShell()), seq),
	})
	st.ActiveRightTermID = tid
	st.ensurePTYLocked(s, tid, wt, p.Terminal)
	repo.Layout.OpenCompanion(workspace.NewTerminalPane(tid))
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) closeRightTerminal(s *shell.Shell, termID string) {
	st.mu.Lock()
	st.closePTYLocked(termID)
	next := make([]rightTerminalTab, 0, len(st.RightTerminals))
	for _, rt := range st.RightTerminals {
		if rt.TermID != termID {
			next = append(next, rt)
		}
	}
	st.RightTerminals = next
	if st.ActiveRightTermID == termID {
		if len(next) > 0 {
			st.ActiveRightTermID = next[len(next)-1].TermID
		} else {
			st.ActiveRightTermID = ""
		}
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) closeOpenRightFile(s *shell.Shell, path string) {
	st.mu.Lock()
	next := make([]rightOpenFile, 0, len(st.OpenFiles))
	for _, f := range st.OpenFiles {
		if f.Path != path {
			next = append(next, f)
		}
	}
	st.OpenFiles = next
	if st.ActiveOpenFile == path {
		if len(next) > 0 {
			st.ActiveOpenFile = next[len(next)-1].Path
		} else {
			st.ActiveOpenFile = ""
		}
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) selectRepo(s *shell.Shell, repo *projectRepoEntry) {
	if repo == nil {
		return
	}
	curDraft := ""
	if st.ChatDraft != nil {
		curDraft = st.ChatDraft.Peek()
	}
	st.mu.Lock()
	st.saveActiveSessionUILocked(curDraft)
	st.ActiveRepoID = repo.ID
	st.ExpandedRepos[repo.ID] = true
	st.SessionMenuOpenID = ""
	st.SelectedCommitHash = ""
	st.SelectedCommitDiff = ""
	st.DiffOldText = ""
	st.DiffNewText = ""
	st.CommitNotice = ""
	st.PRNotice = ""
	st.BranchNotice = ""
	clear(st.ExpandedTreeDirs)
	var sid string
	var rt string
	if sess := repo.Layout.ActiveSessionPtr(); sess != nil {
		sid = sess.SessionID()
		rt = sess.Chat.Kind.Runtime
		if sessCwd := strings.TrimSpace(sess.CWD()); sessCwd != "" {
			cleanCwd := filepath.Clean(sessCwd)
			if info, err := os.Stat(cleanCwd); err == nil && info.IsDir() {
				repo.ActiveWorktree = cleanCwd
			}
		}
	}
	targetKey := st.sessionKeyForRepoSessionLocked(repo, sid)
	nextDraft, nextFile := st.restoreSessionUILocked(targetKey, rt)
	st.mu.Unlock()
	st.setWorkbenchSelectedSessionID(sid)
	if st.ChatDraft != nil {
		st.ChatDraft.Set(nextDraft)
	}
	if st.SelectedFileID != nil {
		st.SelectedFileID.Set(nextFile)
	}
	st.scheduleRepoDiskRefresh(s, repo)
	if sid != "" {
		if platform.IsAppRunning() {
			st.mu.Lock()
			tg := st.ensureTasksLocked()
			st.mu.Unlock()
			tg.Go("projects-session-events-"+sid, func(_ context.Context) {
				_, _ = st.fetchSessionEventsAndWake(s, sid)
			})
		} else {
			st.loadSessionEventsRPC(s, sid)
		}
	}
	st.bump(s)
}

func (st *projectsViewState) mountRepoPath(s *shell.Shell, rawPath string) {
	clean := strings.TrimSpace(rawPath)
	if clean == "" {
		st.mu.Lock()
		st.MountError = locales.ProjectsPleaseEnterALocal()
		st.mu.Unlock()
		st.bump(s)
		return
	}
	if strings.HasPrefix(clean, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			clean = filepath.Join(home, clean[2:])
		}
	}
	info, err := os.Stat(clean)
	if err != nil || !info.IsDir() {
		st.mu.Lock()
		st.MountError = locales.ProjectsDirectoryNotFound() + clean
		st.mu.Unlock()
		st.bump(s)
		return
	}

	name := filepath.Base(clean)
	if s != nil && s.Bridge != nil {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointRepoValidate.Op(), protocol.NewRepo{Name: name}); err != nil {
			st.mu.Lock()
			st.MountError = err.Error()
			st.mu.Unlock()
			s.NotifyError(locales.ProjectsMountLocalRepo(), err)
			st.bump(s)
			return
		}
		if _, err := s.Bridge.Call(ctx, protocol.EndpointRepoMount.Op(), protocol.MountRepo{Path: clean, Name: new(name)}); err != nil {
			st.mu.Lock()
			st.MountError = err.Error()
			st.mu.Unlock()
			s.NotifyError(locales.ProjectsMountLocalRepo(), err)
			st.bump(s)
			return
		}
	}

	entry := buildRealProjectRepoEntry(name, clean, nil, s.Bridge.Sessions().Sessions)
	st.mu.Lock()
	st.Repos = append(st.Repos, entry)
	st.ActiveRepoID = entry.ID
	st.ExpandedRepos[entry.ID] = true
	st.MountFormOpen = false
	st.MountError = ""
	pendingDiff := st.syncActiveRepoSelectionLocked(entry)
	st.mu.Unlock()
	st.applyPendingDiffLoad(pendingDiff)
	st.MountPathInput.Set("")
	st.bump(s)
}

func (st *projectsViewState) openFileInPrimarySource(s *shell.Shell, repo *projectRepoEntry, relPath string) {
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	content, err := readRealRepoFile(wt, relPath)
	lang := detectShikiLanguage(relPath)

	entry := rightOpenFile{
		Path:  relPath,
		Title: filepath.Base(relPath),
		Lang:  lang,
	}
	if err != nil {
		entry.ErrMsg = err.Error()
	} else {
		entry.Content = content
	}

	st.mu.Lock()
	st.SelectedFilePath = relPath
	st.SelectedFileLang = lang
	st.SelectedFileContent = entry.Content
	st.SelectedFileError = entry.ErrMsg
	st.RightPaneOpen = true
	st.ActiveRightTab = rightTabFiles
	st.ActiveOpenFile = relPath

	found := false
	for i := range st.OpenFiles {
		if st.OpenFiles[i].Path == relPath {
			st.OpenFiles[i] = entry
			found = true
			break
		}
	}
	if !found {
		st.OpenFiles = append(st.OpenFiles, entry)
	}
	repo.Layout.OpenCompanion(workspace.NewFilePane(relPath))
	st.mu.Unlock()
	st.SelectedFileID.Set(relPath)
	st.bump(s)
}

func projectsTruncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}

func compactMiddlePath(p string, maxLen int) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(p, home+"/") {
		p = "~" + p[len(home):]
	}
	r := []rune(p)
	if len(r) <= maxLen || maxLen < 12 {
		return p
	}
	headLen := (maxLen - 1) / 2
	tailLen := maxLen - 1 - headLen
	return string(r[:headLen]) + "…" + string(r[len(r)-tailLen:])
}

func detectShikiLanguage(path string) string {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	if ext == "" || shiki.IsPlainLang(ext) {
		return "text"
	}
	switch ext {
	case "go", "json", "yaml", "yml", "toml", "sh", "bash", "zsh", "sql", "html", "css", "py", "python":
		return ext
	case "ts", "tsx":
		return "typescript"
	case "js", "jsx", "mjs":
		return "javascript"
	case "md", "markdown":
		return "markdown"
	case "rs":
		return "rust"
	default:
		return "go"
	}
}
