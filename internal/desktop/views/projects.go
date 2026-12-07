package views

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/workspace"
	"vibevalley.dev/vibevalley/kit/shiki"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/kit/vfs"
)

func init() {
	RegisterProjectsView(renderProjectsView)
}

type projectPrimaryTabKind string

const (
	primaryTabSession  projectPrimaryTabKind = "session"
	primaryTabTerminal projectPrimaryTabKind = "terminal"
	primaryTabSource   projectPrimaryTabKind = "source"
)

type projectPrimaryTab struct {
	ID       string
	Kind     projectPrimaryTabKind
	Title    string
	FilePath string
	TermID   string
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
	Tree           []widgets.TreeItemNode
	TreeLoaded     bool
}

type projectsViewState struct {
	mu                     sync.Mutex
	rev                    *myui.Signal[uint64]
	Search                 *myui.Signal[string]
	MountPathInput         *myui.Signal[string]
	CommitMsg              *myui.Signal[string]
	ChatDraft              *myui.Signal[string]
	InteractionReplyInput  *myui.Signal[string]
	FileFilter             *myui.Signal[string]
	SelectedFileID         *myui.Signal[string]
	SidebarVisible         bool
	MountFormOpen          bool
	Repos                  []*projectRepoEntry
	ActiveRepoID           string
	ExpandedRepos          map[string]bool
	PrimaryTabs            []projectPrimaryTab
	ActivePrimaryTabID     string
	NextTabSeq             int
	NextSessionSeq         int
	DiffMode               widgets.DiffMode
	SelectedDiffPath       string
	SelectedDiffStaged     bool
	DiffOldText            string
	DiffNewText            string
	SelectedFilePath       string
	SelectedFileContent    string
	SelectedFileLang       string
	SelectedFileError      string
	TerminalState          *surfaces.TerminalSurfaceState
	PTYs                   map[string]*projectPTYHandle
	CommitNotice           string
	PRNotice               string
	MountError             string
	SessionStatusNotice    string
	SyncedRepoKeys         string
	RPCBootstrapped        bool
	Agents                 []protocol.Agent
	Runtimes               []protocol.RuntimeInfo
	ActiveRuntime          string
	ActivePermissionMode   protocol.SessionPermissionMode
	RepoIssues             []protocol.Issue
	RepoNotes              []protocol.Note
	PendingAttachments     []string
	SessionEvents          map[string][]protocol.SessionEvent
	SessionChildSteps      map[string][]protocol.SessionChildStep
	ActiveChildConvID      string
	ResolvedRequests       map[string]bool
}

var (
	projectsStateMu sync.Mutex
	projectsStates  = make(map[*Workbench]*projectsViewState)
)

func projectsStateFor(w *Workbench) *projectsViewState {
	projectsStateMu.Lock()
	defer projectsStateMu.Unlock()
	if st, ok := projectsStates[w]; ok {
		return st
	}
	st := &projectsViewState{
		rev:                   myui.NewSignal(uint64(0)),
		Search:                myui.NewSignal(""),
		MountPathInput:        myui.NewSignal(""),
		CommitMsg:             myui.NewSignal(""),
		ChatDraft:             myui.NewSignal(""),
		InteractionReplyInput: myui.NewSignal(""),
		FileFilter:            myui.NewSignal(""),
		SelectedFileID:        myui.NewSignal(""),
		SidebarVisible:        true,
		ExpandedRepos:         make(map[string]bool),
		NextTabSeq:            4,
		NextSessionSeq:        1,
		DiffMode:              widgets.DiffUnified,
		TerminalState:         surfaces.NewTerminalSurfaceState(),
		PTYs:                  make(map[string]*projectPTYHandle),
		ActiveRuntime:         "claude",
		ActivePermissionMode:  protocol.SessionPermissionModeAsk,
		SessionEvents:         make(map[string][]protocol.SessionEvent),
		SessionChildSteps:     make(map[string][]protocol.SessionChildStep),
		ResolvedRequests:      make(map[string]bool),
	}
	st.PrimaryTabs = []projectPrimaryTab{
		{ID: "ptab-1", Kind: primaryTabSession, Title: "会话"},
		{ID: "ptab-2", Kind: primaryTabTerminal, Title: "终端", TermID: "term-main"},
		{ID: "ptab-3", Kind: primaryTabSource, Title: "代码"},
	}
	st.ActivePrimaryTabID = "ptab-1"
	projectsStates[w] = st
	return st
}

func (st *projectsViewState) bump(s *shell.Shell) {
	if st.rev != nil {
		st.rev.Set(st.rev.Get() + 1)
	}
	if s != nil {
		s.Bump()
	}
}

func rpcTimeoutCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 2*time.Second)
}

func (st *projectsViewState) bootstrapRPCs(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	st.mu.Lock()
	if st.RPCBootstrapped {
		st.mu.Unlock()
		return
	}
	st.RPCBootstrapped = true
	st.mu.Unlock()

	st.fetchRepoListRPC(s)
	st.fetchCatalogMetadataRPCs(s)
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
	if active := st.activeRepoLocked(); active != nil {
		st.syncActiveRepoSelectionLocked(active)
	}
	st.mu.Unlock()
}

// fetchCatalogMetadataRPCs loads real agents, runtimes, issues, and notes for session controls & @context.
func (st *projectsViewState) fetchCatalogMetadataRPCs(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()

	if reply, err := s.Bridge.Call(ctx, protocol.EndpointAgentList.Op(), nil); err == nil && len(reply.Payload) > 0 {
		var agents []protocol.Agent
		if json.Unmarshal(reply.Payload, &agents) == nil {
			st.mu.Lock()
			st.Agents = agents
			st.mu.Unlock()
		}
	}

	if reply, err := s.Bridge.Call(ctx, protocol.EndpointRuntimeList.Op(), nil); err == nil && len(reply.Payload) > 0 {
		var runtimes []protocol.RuntimeInfo
		if json.Unmarshal(reply.Payload, &runtimes) == nil && len(runtimes) > 0 {
			st.mu.Lock()
			st.Runtimes = runtimes
			for _, rt := range runtimes {
				if rt.Id != "" {
					st.ActiveRuntime = rt.Id
					break
				}
			}
			st.mu.Unlock()
		}
	}

	if reply, err := s.Bridge.Call(ctx, protocol.EndpointIssueList.Op(), protocol.IssueFilter{}); err == nil && len(reply.Payload) > 0 {
		var issues []protocol.Issue
		if json.Unmarshal(reply.Payload, &issues) == nil {
			st.mu.Lock()
			st.RepoIssues = issues
			st.mu.Unlock()
		}
	}

	if reply, err := s.Bridge.Call(ctx, protocol.EndpointNoteList.Op(), protocol.NoteListRequest{}); err == nil && len(reply.Payload) > 0 {
		var notes []protocol.Note
		if json.Unmarshal(reply.Payload, &notes) == nil {
			st.mu.Lock()
			st.RepoNotes = notes
			st.mu.Unlock()
		}
	}
}

func (st *projectsViewState) syncReposFromBridgeLocked(s *shell.Shell) {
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
		return
	}
	st.SyncedRepoKeys = key

	existingByPath := make(map[string]*projectRepoEntry, len(st.Repos))
	for _, r := range st.Repos {
		existingByPath[r.Path] = r
		existingByPath[r.Name] = r
	}

	// Merge any real disk CWDs reported by live Bridge sessions.
	for _, sess := range sessions {
		if sess.Cwd == nil || strings.TrimSpace(*sess.Cwd) == "" {
			continue
		}
		cwd := filepath.Clean(strings.TrimSpace(*sess.Cwd))
		if info, err := os.Stat(cwd); err != nil || !info.IsDir() {
			continue
		}
		if entry, ok := existingByPath[cwd]; ok {
			attachSessionToRepoLayout(entry, sess)
			continue
		}
		entry := buildRealProjectRepoEntry(filepath.Base(cwd), cwd, nil, sessions)
		st.Repos = append(st.Repos, entry)
		existingByPath[cwd] = entry
		existingByPath[entry.Name] = entry
		st.ExpandedRepos[entry.ID] = len(st.Repos) == 1
	}

	if st.ActiveRepoID == "" && len(st.Repos) > 0 {
		st.ActiveRepoID = st.Repos[0].ID
	}
	if active := st.activeRepoLocked(); active != nil {
		st.syncActiveRepoSelectionLocked(active)
	}
}

func attachSessionToRepoLayout(entry *projectRepoEntry, sess protocol.SessionView) {
	sid := string(sess.Id)
	if sid == "" {
		return
	}
	if _, ok := entry.Layout.FindChatBySessionID(sid); ok {
		return
	}
	title := sess.Name
	if title == "" {
		title = sid
	}
	rt := sess.Runtime
	if rt == "" {
		rt = "claude"
	}
	tCopy := title
	entry.Layout.OpenChatSession(sid, rt, entry.Path, &tCopy)
}

func buildRealProjectRepoEntry(name, repoPath string, branchHint *string, sessions []protocol.SessionView) *projectRepoEntry {
	clean := filepath.Clean(strings.TrimSpace(repoPath))
	if name == "" {
		name = filepath.Base(clean)
	}
	if name == "" || name == "." || name == "/" {
		name = "workspace"
	}
	id := "repo-" + sanitizeProjectSlug(name) + "-" + fmt.Sprintf("%d", len(clean))

	layout := workspace.NewLayout()
	for _, sess := range sessions {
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
	if len(layout.Sessions) > 0 {
		layout.ActiveSession = 0
	}

	gitSnap := inspectRealGitRepo(clean)
	branch := gitSnap.Branch
	if branch == "" && branchHint != nil {
		branch = *branchHint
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
	}
	entry.Tree = scanRealRepoFileTree(clean)
	entry.TreeLoaded = true
	return entry
}

func (st *projectsViewState) refreshRepoDiskState(repo *projectRepoEntry) {
	if repo == nil {
		return
	}
	targetDir := repo.ActiveWorktree
	if targetDir == "" {
		targetDir = repo.Path
	}
	gitSnap := inspectRealGitRepo(targetDir)
	tree := scanRealRepoFileTree(targetDir)

	st.mu.Lock()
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
	repo.Tree = tree
	repo.TreeLoaded = true
	st.syncActiveRepoSelectionLocked(repo)
	st.mu.Unlock()
}

func (st *projectsViewState) syncActiveRepoSelectionLocked(repo *projectRepoEntry) {
	if repo == nil {
		return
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
		wt := repo.ActiveWorktree
		if wt == "" {
			wt = repo.Path
		}
		st.DiffOldText, st.DiffNewText = loadRealGitFileDiff(wt, *found)
	} else {
		st.SelectedDiffPath = ""
		st.DiffOldText = ""
		st.DiffNewText = ""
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

func scanRealRepoFileTree(rootPath string) []widgets.TreeItemNode {
	if rootPath == "" {
		return nil
	}
	info, err := os.Stat(rootPath)
	if err != nil || !info.IsDir() {
		return nil
	}
	return scanDirToTree(rootPath, 4, 240)
}

func scanDirToTree(root string, maxDepth, maxEntries int) []widgets.TreeItemNode {
	var entries []vfs.WalkEntry
	var mu sync.Mutex
	_ = vfs.Walk(root, vfs.WalkOptions{
		MaxDepth:    maxDepth,
		IncludeDirs: true,
		ExcludeDirs: []string{".git", "node_modules", "target", "dist", ".next"},
		Concurrency: 2,
	}, func(e vfs.WalkEntry) bool {
		mu.Lock()
		defer mu.Unlock()
		if len(entries) >= maxEntries {
			return false
		}
		entries = append(entries, e)
		return true
	})
	if len(entries) == 0 {
		return nil
	}

	slices.SortFunc(entries, func(a, b vfs.WalkEntry) int {
		if a.Depth != b.Depth {
			return a.Depth - b.Depth
		}
		if a.Kind != b.Kind {
			if a.Kind == vfs.EntryDir {
				return -1
			}
			return 1
		}
		return strings.Compare(a.RelPath, b.RelPath)
	})

	byPath := make(map[string]*widgets.TreeItemNode, len(entries))
	var rootOrder []string
	childOrder := make(map[string][]string)

	for _, e := range entries {
		icon := "file"
		if e.Kind == vfs.EntryDir {
			icon = "folder"
		}
		node := &widgets.TreeItemNode{
			ID:    e.RelPath,
			Label: e.Name,
			Icon:  icon,
		}
		byPath[e.RelPath] = node
		parent := filepath.ToSlash(filepath.Dir(e.RelPath))
		if parent == "." || parent == "" {
			rootOrder = append(rootOrder, e.RelPath)
		} else {
			childOrder[parent] = append(childOrder[parent], e.RelPath)
		}
	}

	var build func(rel string) widgets.TreeItemNode
	build = func(rel string) widgets.TreeItemNode {
		n := *byPath[rel]
		for _, c := range childOrder[rel] {
			n.Children = append(n.Children, build(c))
		}
		return n
	}

	out := make([]widgets.TreeItemNode, 0, len(rootOrder))
	for _, r := range rootOrder {
		out = append(out, build(r))
	}
	return out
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
	h, _ := SpawnProjectTerminal(cwd, pal, func() {
		if s != nil {
			s.WakeFromBackground()
		}
	})
	st.PTYs[termID] = h
	return h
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
	st.mu.Lock()
	st.SessionEvents[sessionID] = page.Events
	st.mu.Unlock()
}

func (st *projectsViewState) openWorkspaceSessionRPC(s *shell.Shell, repo *projectRepoEntry, existingID string) string {
	if repo == nil {
		return ""
	}
	st.mu.Lock()
	rt := st.ActiveRuntime
	if rt == "" {
		rt = "claude"
	}
	permMode := st.ActivePermissionMode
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
	if existingID != "" {
		req.SessionId = new(existingID)
	}

	var openedID string
	var openedTitle string
	if s != nil && s.Bridge != nil {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		reply, err := s.Bridge.Call(ctx, protocol.EndpointSessionOpenWorkspace.Op(), req)
		if err == nil && len(reply.Payload) > 0 {
			var sw protocol.SessionWorkspace
			if json.Unmarshal(reply.Payload, &sw) == nil && string(sw.Id) != "" {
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
		openedTitle = fmt.Sprintf("%s · %s", rt, repo.Name)
	}
	tCopy := openedTitle
	repo.Layout.OpenChatSession(openedID, rt, wt, &tCopy)
	if len(st.PrimaryTabs) > 0 {
		st.PrimaryTabs[0].Title = openedTitle
		st.ActivePrimaryTabID = st.PrimaryTabs[0].ID
	}
	st.SessionStatusNotice = ""
	st.mu.Unlock()

	st.loadSessionEventsRPC(s, openedID)
	st.bump(s)
	return openedID
}

func (st *projectsViewState) closeWorkspaceSessionRPC(s *shell.Shell, repo *projectRepoEntry, tabID workspace.TabID, sessionID string) {
	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		_, _ = s.Bridge.Call(ctx, protocol.EndpointSessionCloseWorkspace.Op(), protocol.SessionCloseWorkspaceInput{Id: sessionID})
	}
	if repo != nil {
		st.mu.Lock()
		closed := repo.Layout.CloseTab(tabID)
		for _, ct := range closed {
			if ct.Kind.Kind == workspace.PaneTerminal && ct.Kind.TerminalID != "" {
				st.closePTYLocked(ct.Kind.TerminalID)
			}
		}
		st.mu.Unlock()
	}
	st.bump(s)
}

func (st *projectsViewState) sendSessionPromptRPC(s *shell.Shell, repo *projectRepoEntry, text string) {
	clean := strings.TrimSpace(text)
	if clean == "" || repo == nil {
		return
	}
	st.mu.Lock()
	var sid string
	if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
		sid = sw.SessionID()
	}
	attachments := make([]string, len(st.PendingAttachments))
	copy(attachments, st.PendingAttachments)
	st.PendingAttachments = nil
	st.mu.Unlock()

	if sid == "" {
		sid = st.openWorkspaceSessionRPC(s, repo, "")
	}

	req := protocol.SessionSendInput{
		Id:   sid,
		Text: clean,
	}
	if len(attachments) > 0 {
		req.Attachments = &attachments
	}
	if s != nil && s.Bridge != nil {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSend.Op(), req); err != nil {
			st.mu.Lock()
			st.SessionStatusNotice = err.Error()
			st.mu.Unlock()
		} else {
			st.loadSessionEventsRPC(s, sid)
		}
	}
	st.ChatDraft.Set("")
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
	if err != nil {
		st.SessionStatusNotice = err.Error()
	} else {
		st.SessionStatusNotice = s.L("已发送停止信号", "Stop requested")
	}
	st.mu.Unlock()
	st.bump(s)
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
			st.SessionStatusNotice = s.L("已触发会话上下文压缩", "Session context compacted")
		}
	}
	st.mu.Unlock()
	st.loadSessionEventsRPC(s, sessionID)
	st.bump(s)
}

func (st *projectsViewState) cycleSessionPermissionConfigRPC(s *shell.Shell, sessionID string) {
	modes := []protocol.SessionPermissionMode{
		protocol.SessionPermissionModeAsk,
		protocol.SessionPermissionModeAcceptEdits,
		protocol.SessionPermissionModePlan,
		protocol.SessionPermissionModeReadOnly,
	}
	st.mu.Lock()
	next := modes[0]
	for i, m := range modes {
		if m == st.ActivePermissionMode {
			next = modes[(i+1)%len(modes)]
			break
		}
	}
	st.ActivePermissionMode = next
	st.mu.Unlock()

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		_, _ = s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
			Id:             sessionID,
			PermissionMode: new(next),
		})
	}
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
			st.SessionStatusNotice = fmt.Sprintf("%s (%d)", s.L("已刷新运行时环境", "Refreshed runtimes"), len(runtimes))
			st.mu.Unlock()
		}
	}
	st.bump(s)
}

func (st *projectsViewState) attachCurrentFileRPC(s *shell.Shell, repo *projectRepoEntry) {
	if s == nil || s.Bridge == nil {
		return
	}
	st.mu.Lock()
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
			st.PendingAttachments = append(st.PendingAttachments, att.ID)
		}
		st.SessionStatusNotice = fmt.Sprintf("%s: %s", s.L("已附加文件", "Attached"), name)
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
		st.ActiveChildConvID = convID
		st.mu.Unlock()
		st.bump(s)
	}
}

func (st *projectsViewState) respondPermissionRPC(s *shell.Shell, sessionID, requestID string, decision protocol.SessionPermissionDecision) {
	if s == nil || s.Bridge == nil || sessionID == "" || requestID == "" {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	_, _ = s.Bridge.Call(ctx, protocol.EndpointSessionRespondPermission.Op(), protocol.SessionRespondPermissionInput{
		Id:        sessionID,
		RequestId: requestID,
		Decision:  decision,
	})
	st.mu.Lock()
	st.ResolvedRequests[requestID] = true
	st.mu.Unlock()
	st.loadSessionEventsRPC(s, sessionID)
	st.bump(s)
}

func (st *projectsViewState) respondInteractionRPC(s *shell.Shell, sessionID, requestID, text string, cancelled bool) {
	if s == nil || s.Bridge == nil || sessionID == "" || requestID == "" {
		return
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
	_, _ = s.Bridge.Call(ctx, protocol.EndpointSessionRespondInteraction.Op(), req)
	st.mu.Lock()
	st.ResolvedRequests[requestID] = true
	st.mu.Unlock()
	st.InteractionReplyInput.Set("")
	st.loadSessionEventsRPC(s, sessionID)
	st.bump(s)
}

func renderProjectsView(w *Workbench, s *shell.Shell) {
	p := s.Env.Palette
	st := projectsStateFor(w)
	_ = st.rev.Get()

	st.bootstrapRPCs(s)

	st.mu.Lock()
	st.syncReposFromBridgeLocked(s)
	sidebarVisible := st.SidebarVisible
	mountFormOpen := st.MountFormOpen
	mountError := st.MountError
	repos := make([]*projectRepoEntry, len(st.Repos))
	copy(repos, st.Repos)
	activeRepo := st.activeRepoLocked()
	primaryTabs := make([]projectPrimaryTab, len(st.PrimaryTabs))
	copy(primaryTabs, st.PrimaryTabs)
	activePrimaryTabID := st.ActivePrimaryTabID
	diffMode := st.DiffMode
	selectedDiffPath := st.SelectedDiffPath
	selectedDiffStaged := st.SelectedDiffStaged
	diffOldText := st.DiffOldText
	diffNewText := st.DiffNewText
	selectedFilePath := st.SelectedFilePath
	selectedFileContent := st.SelectedFileContent
	selectedFileLang := st.SelectedFileLang
	selectedFileError := st.SelectedFileError
	commitNotice := st.CommitNotice
	prNotice := st.PRNotice
	searchQuery := strings.TrimSpace(strings.ToLower(st.Search.Get()))
	st.mu.Unlock()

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
			// Left 248px warm Papertrails Project/Repo & Session Sidebar
			if sidebarVisible {
				renderProjectsSidebar(p, s, st, repos, activeRepo, searchQuery, mountFormOpen, mountError)
			}

			// Right Main 2-Pane Workspace Stage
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
					renderProjectsTopBar(p, s, st, activeRepo, sidebarVisible)

					if activeRepo == nil {
						renderProjectsEmptyState(p, s, st)
						return
					}

					st.mu.Lock()
					sess := activeRepo.Layout.ActiveSessionPtr()
					var companionVisible bool
					var activeCompTab *workspace.Tab
					var compTabs []workspace.Tab
					if sess != nil {
						companionVisible = sess.IsCompanionVisible()
						if len(sess.Companions) > 0 {
							compTabs = make([]workspace.Tab, len(sess.Companions))
							copy(compTabs, sess.Companions)
							if tab := sess.ActiveCompanionTab(); tab != nil {
								cp := *tab
								activeCompTab = &cp
							}
						}
					}
					st.mu.Unlock()

					// True 2-Pane Workspace Body (Primary Pane | optional Companion Pane)
					myui.Row().
						Label("projects-2pane-body").
						Style(
							style.Grow(1),
							style.MinHeight(0),
							style.Width(style.Percent(100)),
							style.Overflow(style.Clip),
						).
						Children(func() {
							primaryAttrs := []style.Attr{
								style.Grow(1),
								style.MinWidth(0),
								style.Height(style.Percent(100)),
								style.Background(p.Page),
								style.Overflow(style.Clip),
							}
							if companionVisible {
								primaryAttrs = append(primaryAttrs, style.Width(style.Percent(54)))
							}
							myui.Column().
								Label("projects-primary-pane").
								Style(primaryAttrs...).
								Children(func() {
									renderPrimaryTabBar(p, s, st, activeRepo, primaryTabs, activePrimaryTabID)
									renderPrimaryPaneBody(p, s, st, activeRepo, primaryTabs, activePrimaryTabID, selectedFilePath, selectedFileContent, selectedFileLang, selectedFileError)
								})

							if companionVisible && activeCompTab != nil {
								myui.Box().Style(
									style.Width(1),
									style.Height(style.Percent(100)),
									style.NoShrink(true),
									style.Background(p.Line),
								)

								myui.Column().
									Label("projects-companion-pane").
									Style(
										style.Width(style.Percent(46)),
										style.MinWidth(300),
										style.Height(style.Percent(100)),
										style.Background(p.Page),
										style.Overflow(style.Clip),
									).
									Children(func() {
										renderCompanionTabBar(p, s, st, activeRepo, compTabs, activeCompTab.ID)
										renderCompanionPaneBody(p, s, st, activeRepo, activeCompTab, diffMode, selectedDiffPath, selectedDiffStaged, diffOldText, diffNewText, commitNotice, prNotice)
									})
							}
						})
				})
		})
}

func renderProjectsSidebar(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repos []*projectRepoEntry,
	activeRepo *projectRepoEntry,
	searchQuery string,
	mountFormOpen bool,
	mountError string,
) {
	myui.Column().
		Label("projects-sidebar").
		Style(
			style.Width(248),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		Children(func() {
			// 44px warm sidebar header aligned with main 44px toolbar (h-11)
			myui.Row().
				DragWindow().
				Style(
					style.Height(44),
					style.Width(style.Percent(100)),
					style.NoShrink(true),
					style.PaddingX(12),
					style.Gap(6),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						components.IconToggleButton("sidebar", 14, s.L("折叠项目栏", "Collapse Sidebar"), false, p).OnClick(func() {
							st.mu.Lock()
							st.SidebarVisible = false
							st.mu.Unlock()
							st.bump(s)
						})
						myui.Text(s.L("项目", "Projects")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(13),
							style.FontWeight(500),
							style.TextColor(p.Ink),
							style.NoWrap(true),
						)
						countPill(len(repos), p)
					})
					myui.Row().Style(style.Align(style.Center), style.Gap(2)).Children(func() {
						components.IconToggleButton("refresh", 13, s.L("刷新仓库列表", "Refresh Repos"), false, p).
							Label("projects-refresh-repos").
							OnClick(func() {
								st.fetchRepoListRPC(s)
								if activeRepo != nil {
									st.refreshRepoDiskState(activeRepo)
								}
								st.bump(s)
							})
						components.IconToggleButton("folder", 13.5, s.L("挂载仓库", "Mount Repo"), mountFormOpen, p).
							Label("projects-toggle-mount-form").
							OnClick(func() {
								st.mu.Lock()
								st.MountFormOpen = !st.MountFormOpen
								st.MountError = ""
								st.mu.Unlock()
								st.bump(s)
							})
						components.IconToggleButton("add", 13.5, s.L("新建会话", "New Session"), false, p).
							Label("projects-new-session").
							OnClick(func() {
								st.openWorkspaceSessionRPC(s, activeRepo, "")
							})
					})
				})

			// Quick search bar
			myui.Box().Style(style.Padding(10, 10, 6, 10), style.NoShrink(true)).Children(func() {
				components.SearchField(st.Search, s.L("搜索仓库或会话...", "Filter repos or sessions..."), p)
			})

			// Inline mount repository form (with live repo.validate + platform.PickFolder + repo.mount)
			if mountFormOpen {
				myui.Column().
					Label("projects-mount-form").
					Style(
						style.Margin(0, 10, 8, 10),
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
							myui.Text(s.L("挂载本地 Git 仓库", "Mount Local Git Repository")).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.FontWeight(500),
								style.TextColor(p.Ink),
							)
							components.CompactIconButton("folder", s.L("选择目录", "Browse Folder"), components.CompactToneDefault, p).
								Label("projects-pick-folder").
								OnClick(func() {
									if s.Host != nil && s.Host.MainWindow() != nil {
										if picked, err := platform.PickFolder(s.L("选择本地 Git 仓库目录", "Select Local Git Repository")); err == nil && picked != "" {
											st.MountPathInput.Set(picked)
											st.bump(s)
										}
									}
								})
						})
						components.TextField(st.MountPathInput, s.L("输入绝对路径，如 /path/to/repo", "/absolute/path/to/repo"), p)
						if mountError != "" {
							myui.Text(mountError).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.TextColor(p.Berry),
							)
						}
						myui.Row().Style(style.Gap(6), style.Justify(style.End)).Children(func() {
							components.ActionButton(s.L("取消", "Cancel"), components.ButtonGhost, p).OnClick(func() {
								st.mu.Lock()
								st.MountFormOpen = false
								st.MountError = ""
								st.mu.Unlock()
								st.bump(s)
							})
							components.ActionButton(s.L("挂载", "Mount"), components.ButtonPrimary, p).
								Label("projects-mount-confirm").
								OnClick(func() {
									raw := strings.TrimSpace(st.MountPathInput.Get())
									st.mountRepoPath(s, raw)
								})
						})
					})
			}

			// Scrollable Repo + Worktree + Session tree
			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Padding(4, 8, 10, 8), style.Gap(4), style.Width(style.Percent(100))).Children(func() {
					visibleRepos := 0
					for _, repo := range repos {
						if searchQuery != "" {
							hay := strings.ToLower(repo.Name + " " + repo.Path + " " + repo.Branch)
							if !strings.Contains(hay, searchQuery) {
								continue
							}
						}
						visibleRepos++
						renderSidebarRepoGroup(p, s, st, repo, activeRepo != nil && activeRepo.ID == repo.ID)
					}
					if visibleRepos == 0 {
						msg := s.L("暂无挂载仓库，点击下方「挂载仓库」添加。", "No mounted repositories yet.")
						if searchQuery != "" {
							msg = s.L("未找到匹配的仓库", "No matching repositories")
						}
						myui.Text(msg).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(400),
							style.TextColor(p.Faint),
							style.Padding(12),
						)
					}
				})
			}).Style(style.Grow(1), style.MinHeight(0))

			// Bottom compact action footer
			myui.Row().
				Style(
					style.NoShrink(true),
					style.Padding(8, 10, 8, 10),
					style.Gap(6),
					style.BorderWidth(1, 0, 0, 0),
					style.BorderColor(p.Line),
					style.Background(p.Side),
				).
				Children(func() {
					components.ActionButtonWithIcon("add", s.L("挂载仓库", "Mount Repo"), components.ButtonSecondary, p).
						Label("projects-mount-repo-btn").
						Style(style.Grow(1), style.MinWidth(0), style.Height(28)).
						OnClick(func() {
							st.mu.Lock()
							st.MountFormOpen = !st.MountFormOpen
							st.MountError = ""
							st.mu.Unlock()
							st.bump(s)
						})
				})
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
	uncommitted := len(repo.Changes)
	worktrees := make([]projectWorktreeItem, len(repo.Worktrees))
	copy(worktrees, repo.Worktrees)
	activeWT := repo.ActiveWorktree
	st.mu.Unlock()

	rowBg := style.Transparent
	if isActiveRepo {
		rowBg = p.Selected
	}

	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
		// Repo header row
		myui.Row().
			Style(
				style.Width(style.Percent(100)),
				style.Height(30),
				style.PaddingX(6),
				style.Gap(5),
				style.Align(style.Center),
				style.Radius(6),
				style.Background(rowBg),
				style.Hover(style.Background(p.Hover)),
			).
			Children(func() {
				if isActiveRepo {
					myui.Box().Style(
						style.Width(2),
						style.Height(14),
						style.Radius(1),
						style.Background(p.Accent),
						style.NoShrink(true),
					)
				}
				chevronIcon := "expand"
				if expanded {
					chevronIcon = "choose"
				}
				myui.ButtonBase().
					Label("toggle-repo-"+repo.Name).
					Style(
						style.Width(16),
						style.Height(16),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Cursor(style.CursorPointer),
						style.NoShrink(true),
					).
					OnClick(func() {
						st.mu.Lock()
						st.ExpandedRepos[repo.ID] = !st.ExpandedRepos[repo.ID]
						st.mu.Unlock()
						st.bump(s)
					}).
					Children(func() {
						components.Icon(chevronIcon, 11, p.Faint)
					})

				myui.ButtonBase().
					Label("repo-"+repo.Name).
					Style(
						style.Direction(style.Horizontal),
						style.Grow(1),
						style.MinWidth(0),
						style.Height(26),
						style.Gap(5),
						style.Align(style.Center),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						st.selectRepo(s, repo)
					}).
					Children(func() {
						iconCol := p.Muted
						weight := style.Weight(400)
						if isActiveRepo {
							iconCol = p.Accent
							weight = style.Weight(500)
						}
						components.Icon("repos", 13.5, iconCol)
						myui.Text(repo.Name).Style(
							style.Grow(1),
							style.MinWidth(0),
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FontWeight(weight),
							style.TextColor(p.Ink),
							style.NoWrap(true),
						)
					})

				if uncommitted > 0 {
					myui.Box().Style(
						style.PaddingX(5),
						style.PaddingY(1),
						style.Radius(4),
						style.Background(p.WarnSoft),
						style.NoShrink(true),
					).Children(func() {
						myui.Text(fmt.Sprintf("%d", uncommitted)).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(10),
							style.FontWeight(500),
							style.TextColor(p.WarnInk),
							style.NoWrap(true),
						)
					})
				}

				if isActiveRepo {
					components.CompactIconButton("close", s.L("移除仓库", "Unmount Repo"), components.CompactToneDefault, p).
						Label("unmount-repo-"+repo.Name).
						OnClick(func() {
							st.unmountRepo(s, repo)
						})
				}
			})

		// Expanded worktrees & sessions
		if expanded {
			myui.Column().Style(style.PaddingLeft(18), style.Gap(2), style.Width(style.Percent(100))).Children(func() {
				for _, wt := range worktrees {
					wItem := wt
					wtActive := isActiveRepo && filepath.Clean(activeWT) == filepath.Clean(wItem.Path)
					myui.ButtonBase().
						Label("worktree-"+repo.Name+"-"+wItem.Branch).
						Style(
							style.Direction(style.Horizontal),
							style.Width(style.Percent(100)),
							style.Height(24),
							style.PaddingX(6),
							style.Gap(5),
							style.Align(style.Center),
							style.Radius(5),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							st.mu.Lock()
							st.ActiveRepoID = repo.ID
							repo.ActiveWorktree = wItem.Path
							repo.Branch = wItem.Branch
							st.mu.Unlock()
							st.refreshRepoDiskState(repo)
							st.bump(s)
						}).
						Children(func() {
							dotCol := p.Faint
							if wtActive {
								dotCol = p.Accent
							}
							components.Icon("branch", 11, dotCol)
							myui.Text(wItem.Branch).Style(
								style.Grow(1),
								style.MinWidth(0),
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11),
								style.FontWeight(400),
								style.TextColor(p.Muted),
								style.NoWrap(true),
							)
							if wItem.Main {
								myui.Text("main").Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(9.5),
									style.TextColor(p.Faint),
									style.NoWrap(true),
								)
							}
						})
				}

				for idx, sw := range sessionsCopy {
					sIdx := idx
					chatTab := sw.Chat
					sid := sw.SessionID()
					title := s.L("新会话", "Session")
					if chatTab.Kind.Title != nil && *chatTab.Kind.Title != "" {
						title = *chatTab.Kind.Title
					} else if chatTab.Kind.Runtime != "" {
						title = chatTab.Kind.Runtime
					}
					sessSelected := isActiveRepo && activeSessionIdx == sIdx
					sBg := style.Transparent
					if sessSelected {
						sBg = p.Selected
					}
					myui.Row().
						Style(
							style.Width(style.Percent(100)),
							style.Height(27),
							style.PaddingX(6),
							style.Gap(4),
							style.Align(style.Center),
							style.Radius(6),
							style.Background(sBg),
							style.Hover(style.Background(p.Hover)),
						).
						Children(func() {
							myui.ButtonBase().
								Label("project-session-"+repo.Name+"-"+fmt.Sprintf("%d", sIdx)).
								Style(
									style.Direction(style.Horizontal),
									style.Grow(1),
									style.MinWidth(0),
									style.Height(25),
									style.Gap(6),
									style.Align(style.Center),
									style.Cursor(style.CursorPointer),
								).
								OnClick(func() {
									st.mu.Lock()
									st.ActiveRepoID = repo.ID
									repo.Layout.Activate(chatTab.ID)
									if len(st.PrimaryTabs) > 0 {
										st.PrimaryTabs[0].Title = title
										st.ActivePrimaryTabID = st.PrimaryTabs[0].ID
									}
									st.mu.Unlock()
									if sid != "" {
										st.loadSessionEventsRPC(s, sid)
									}
									st.bump(s)
								}).
								Children(func() {
									components.StatusDot(6, p.Leaf)
									weight := style.Weight(400)
									if sessSelected {
										weight = style.Weight(500)
									}
									myui.Text(title).Style(
										style.Grow(1),
										style.MinWidth(0),
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12),
										style.FontWeight(weight),
										style.TextColor(p.Ink),
										style.NoWrap(true),
									)
								})
							if sessSelected {
								components.CompactIconButton("close", s.L("关闭会话", "Close Session"), components.CompactToneDefault, p).
									Label("close-session-"+repo.Name+"-"+fmt.Sprintf("%d", sIdx)).
									OnClick(func() {
										st.closeWorkspaceSessionRPC(s, repo, chatTab.ID, sid)
									})
							}
						})
				}
			})
		}
	})
}

func renderProjectsTopBar(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	activeRepo *projectRepoEntry,
	sidebarVisible bool,
) {
	var title, branch, worktreePath string
	var trajActive, diffActive, filesActive, termActive bool
	var changedCount, termCount int

	if activeRepo != nil {
		st.mu.Lock()
		title = activeRepo.Name
		branch = activeRepo.Branch
		worktreePath = activeRepo.ActiveWorktree
		changedCount = len(activeRepo.Changes)
		if sess := activeRepo.Layout.ActiveSessionPtr(); sess != nil {
			if sess.Chat.Kind.Title != nil && *sess.Chat.Kind.Title != "" {
				title = *sess.Chat.Kind.Title
			}
			for _, ct := range sess.Companions {
				if ct.Kind.Kind == workspace.PaneTerminal {
					termCount++
				}
			}
			if sess.IsCompanionVisible() {
				if comp := sess.ActiveCompanionTab(); comp != nil {
					switch comp.Kind.Kind {
					case workspace.PaneTrajectory:
						trajActive = true
					case workspace.PaneDiff:
						diffActive = true
					case workspace.PaneFiles, workspace.PaneFile:
						filesActive = true
					case workspace.PaneTerminal:
						termActive = true
					}
				}
			}
		}
		st.mu.Unlock()
	} else {
		title = s.L("项目工作区", "Projects")
	}

	components.Toolbar(p, func() {
		if !sidebarVisible {
			components.IconToggleButton("sidebar", 14, s.L("展开项目栏", "Show Sidebar"), false, p).OnClick(func() {
				st.mu.Lock()
				st.SidebarVisible = true
				st.mu.Unlock()
				st.bump(s)
			})
		}
		if activeRepo != nil {
			components.StatusDot(6, p.Leaf)
		}
		myui.Text(title).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(14),
			style.FontWeight(500),
			style.TextColor(p.Ink),
			style.NoWrap(true),
		)
		if branch != "" {
			softChip(branch, p.Hover, p.Line, p.Muted, "branch", p.Faint)
		}
		if worktreePath != "" {
			myui.Text(compactWorktreePath(worktreePath, 44)).Style(
				style.MinWidth(0),
				style.Overflow(style.Clip),
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(11),
				style.FontWeight(400),
				style.TextColor(p.Faint),
				style.NoWrap(true),
			)
		}
	}, func() {
		components.IconToggleButton("log", 14.5, s.L("历史轨迹", "History"), trajActive, p).
			Label("projects-toggle-history").
			OnClick(func() {
				if activeRepo == nil {
					return
				}
				st.mu.Lock()
				activeRepo.Layout.EnsureSession(activeRepo.Path)
				activeRepo.Layout.ToggleCompanion(workspace.PaneKind{Kind: workspace.PaneTrajectory})
				var sid string
				if sw := activeRepo.Layout.ActiveSessionPtr(); sw != nil {
					sid = sw.SessionID()
				}
				st.mu.Unlock()
				if sid != "" {
					st.loadSessionEventsRPC(s, sid)
				}
				st.bump(s)
			})

		myui.Row().Style(style.Align(style.Center), style.Gap(2)).Children(func() {
			components.IconToggleButton("diff", 14.5, s.L("Git 变更", "Git Diff"), diffActive, p).
				Label("projects-toggle-diff").
				OnClick(func() {
					if activeRepo == nil {
						return
					}
					st.refreshRepoDiskState(activeRepo)
					st.mu.Lock()
					activeRepo.Layout.EnsureSession(activeRepo.Path)
					activeRepo.Layout.ToggleCompanion(workspace.NewDiffPane(workspace.DiffSpec{Type: workspace.DiffUncommitted}, "", activeRepo.Name))
					st.mu.Unlock()
					st.bump(s)
				})
			if changedCount > 0 {
				countPill(changedCount, p)
			}
		})

		components.IconToggleButton("folder", 14.5, s.L("文件树", "File Tree"), filesActive, p).
			Label("projects-toggle-files").
			OnClick(func() {
				if activeRepo == nil {
					return
				}
				st.refreshRepoDiskState(activeRepo)
				st.mu.Lock()
				activeRepo.Layout.EnsureSession(activeRepo.Path)
				activeRepo.Layout.ToggleCompanion(workspace.PaneKind{Kind: workspace.PaneFiles})
				st.mu.Unlock()
				st.bump(s)
			})

		myui.Box().Style(
			style.Width(1),
			style.Height(14),
			style.MarginX(2),
			style.Background(p.Line),
			style.NoShrink(true),
		)

		myui.Row().Style(style.Align(style.Center), style.Gap(2)).Children(func() {
			components.IconToggleButton("terminal", 14.5, s.L("终端分屏", "Terminal Split"), termActive, p).
				Label("projects-toggle-terminal").
				OnClick(func() {
					if activeRepo == nil {
						return
					}
					st.mu.Lock()
					activeRepo.Layout.EnsureSession(activeRepo.Path)
					sess := activeRepo.Layout.ActiveSessionPtr()
					hasCompTerm := false
					if sess != nil {
						for idx, ct := range sess.Companions {
							if ct.Kind.Kind == workspace.PaneTerminal {
								hasCompTerm = true
								if sess.IsCompanionVisible() && sess.ActiveCompanion == idx {
									activeRepo.Layout.CollapseCompanion()
								} else {
									sess.ActiveCompanion = idx
									sess.CompanionOpen = true
									activeRepo.Layout.Focus = workspace.FocusCompanion
								}
								break
							}
						}
					}
					if !hasCompTerm {
						tid := fmt.Sprintf("term-comp-%d", st.NextTabSeq)
						st.NextTabSeq++
						wt := activeRepo.ActiveWorktree
						if wt == "" {
							wt = activeRepo.Path
						}
						st.ensurePTYLocked(s, tid, wt, p.Terminal)
						activeRepo.Layout.OpenCompanion(workspace.NewTerminalPane(tid))
					}
					st.mu.Unlock()
					st.bump(s)
				})
			if termCount > 0 {
				countPill(termCount, p)
			}
		})

		components.IconButton("add", s.L("新建终端标签页", "New Terminal Tab"), false, p).
			Label("projects-new-tab").
			OnClick(func() {
				if activeRepo == nil {
					return
				}
				st.mu.Lock()
				seq := st.NextTabSeq
				st.NextTabSeq++
				tid := fmt.Sprintf("term-%d", seq)
				tabID := fmt.Sprintf("ptab-%d", seq)
				wt := activeRepo.ActiveWorktree
				if wt == "" {
					wt = activeRepo.Path
				}
				st.ensurePTYLocked(s, tid, wt, p.Terminal)
				st.PrimaryTabs = append(st.PrimaryTabs, projectPrimaryTab{
					ID:     tabID,
					Kind:   primaryTabTerminal,
					Title:  fmt.Sprintf("%s #%d", shellDisplayTitle(resolveLoginShell()), seq),
					TermID: tid,
				})
				st.ActivePrimaryTabID = tabID
				st.mu.Unlock()
				st.bump(s)
			})
	})
}

func renderPrimaryTabBar(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	activeRepo *projectRepoEntry,
	tabs []projectPrimaryTab,
	activeTabID string,
) {
	myui.Row().
		Label("projects-primary-tabbar").
		Style(
			style.Height(36),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(10),
			style.Gap(4),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			for _, tab := range tabs {
				t := tab
				active := t.ID == activeTabID
				bg := style.Transparent
				border := style.Transparent
				fg := p.Muted
				weight := style.Weight(400)
				if active {
					bg = p.Page
					border = p.Line
					fg = p.Ink
					weight = style.Weight(500)
				}
				iconName := "chat"
				switch t.Kind {
				case primaryTabTerminal:
					iconName = "terminal"
				case primaryTabSource:
					iconName = "file"
				}
				myui.Row().
					Style(
						style.Height(26),
						style.PaddingX(8),
						style.Gap(5),
						style.Align(style.Center),
						style.Radius(6),
						style.Background(bg),
						style.BorderWidth(1),
						style.BorderColor(border),
						style.NoShrink(true),
					).
					Children(func() {
						myui.ButtonBase().
							Label("primary-tab-"+string(t.Kind)+"-"+t.ID).
							Style(
								style.Direction(style.Horizontal),
								style.Gap(5),
								style.Align(style.Center),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								st.mu.Lock()
								st.ActivePrimaryTabID = t.ID
								st.mu.Unlock()
								st.bump(s)
							}).
							Children(func() {
								components.Icon(iconName, 12.5, fg)
								myui.Text(t.Title).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12),
									style.FontWeight(weight),
									style.TextColor(fg),
									style.NoWrap(true),
								)
							})
						if len(tabs) > 1 && t.Kind != primaryTabSession {
							myui.ButtonBase().
								Label("close-primary-tab-"+t.ID).
								Style(
									style.Width(16),
									style.Height(16),
									style.Align(style.Center),
									style.Justify(style.Center),
									style.Radius(4),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									st.closePrimaryTab(s, t.ID)
								}).
								Children(func() {
									components.Icon("close", 10, p.Faint)
								})
						}
					})
			}

			myui.Box().Style(style.Grow(1))

			commitLabel := activeRepo.Name
			if activeRepo.Commits > 0 {
				commitLabel = fmt.Sprintf("%s · %d %s", activeRepo.Name, activeRepo.Commits, s.L("提交", "commits"))
			}
			myui.Text(commitLabel).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(10.5),
				style.TextColor(p.Faint),
				style.NoWrap(true),
			)
		})
}

func renderPrimaryPaneBody(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	tabs []projectPrimaryTab,
	activeTabID string,
	selectedFilePath string,
	selectedFileContent string,
	selectedFileLang string,
	selectedFileError string,
) {
	var current projectPrimaryTab
	for _, t := range tabs {
		if t.ID == activeTabID {
			current = t
			break
		}
	}
	if current.ID == "" && len(tabs) > 0 {
		current = tabs[0]
	}

	switch current.Kind {
	case primaryTabTerminal:
		wt := repo.ActiveWorktree
		if wt == "" {
			wt = repo.Path
		}
		st.mu.Lock()
		ptyHandle := st.ensurePTYLocked(s, current.TermID, wt, p.Terminal)
		st.mu.Unlock()
		renderProjectTerminalPane(p, s, st, current.TermID, ptyHandle, repo)

	case primaryTabSource:
		fp := current.FilePath
		if fp == "" {
			fp = selectedFilePath
		}
		renderProjectSourcePane(p, s, fp, selectedFileContent, selectedFileLang, selectedFileError)

	default:
		renderProjectSessionPane(p, s, st, repo)
	}
}

func renderProjectSessionPane(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry) {
	st.mu.Lock()
	var activeSessionID string
	var activeRuntime string
	if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
		activeSessionID = sw.SessionID()
		activeRuntime = sw.Chat.Kind.Runtime
	}
	if activeRuntime == "" {
		activeRuntime = st.ActiveRuntime
	}
	permMode := st.ActivePermissionMode
	events := append([]protocol.SessionEvent(nil), st.SessionEvents[activeSessionID]...)
	notice := st.SessionStatusNotice
	runtimes := append([]protocol.RuntimeInfo(nil), st.Runtimes...)
	issues := append([]protocol.Issue(nil), st.RepoIssues...)
	notes := append([]protocol.Note(nil), st.RepoNotes...)
	pendingAtts := len(st.PendingAttachments)
	resolved := make(map[string]bool, len(st.ResolvedRequests))
	maps.Copy(resolved, st.ResolvedRequests)
	childSteps := append([]protocol.SessionChildStep(nil), st.SessionChildSteps[st.ActiveChildConvID]...)
	activeChildID := st.ActiveChildConvID
	st.mu.Unlock()

	myui.Column().
		Label("projects-session-pane").
		Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			// Real session control bar (runtime picker, refresh, permission mode, compact, stop, reload)
			myui.Row().
				Style(
					style.NoShrink(true),
					style.Height(36),
					style.PaddingX(16),
					style.Gap(6),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Background(p.Page),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						components.ActionButtonWithIcon("runtimes", activeRuntime, components.ButtonSecondary, p).
							Label("projects-cycle-runtime").
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(func() {
								st.mu.Lock()
								names := []string{"claude", "codex", "opencode", "antigravity"}
								if len(runtimes) > 0 {
									names = make([]string, 0, len(runtimes))
									for _, r := range runtimes {
										if r.Id != "" {
											names = append(names, r.Id)
										}
									}
								}
								next := names[0]
								for i, n := range names {
									if n == st.ActiveRuntime {
										next = names[(i+1)%len(names)]
										break
									}
								}
								st.ActiveRuntime = next
								st.mu.Unlock()
								st.bump(s)
							})

						components.IconToggleButton("refresh", 12.5, s.L("刷新运行时", "Refresh Runtimes"), false, p).
							Label("projects-refresh-runtimes").
							OnClick(func() {
								st.refreshRuntimesRPC(s)
							})

						components.ActionButton(string(permMode), components.ButtonSecondary, p).
							Label("projects-cycle-perm-mode").
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(func() {
								st.cycleSessionPermissionConfigRPC(s, activeSessionID)
							})
					})

					myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
						if activeSessionID != "" {
							components.ActionButton(s.L("压缩", "Compact"), components.ButtonGhost, p).
								Label("projects-session-compact").
								Style(style.Height(24), style.PaddingX(7)).
								OnClick(func() {
									st.compactSessionRPC(s, activeSessionID)
								})
							components.ActionButtonWithIcon("stop", s.L("停止", "Stop"), components.ButtonGhost, p).
								Label("projects-session-stop").
								Style(style.Height(24), style.PaddingX(7)).
								OnClick(func() {
									st.stopSessionRPC(s, activeSessionID)
								})
						} else {
							components.ActionButtonWithIcon("add", s.L("打开工作区会话", "Open Session"), components.ButtonSecondary, p).
								Label("projects-open-workspace-session").
								Style(style.Height(24), style.PaddingX(8)).
								OnClick(func() {
									st.openWorkspaceSessionRPC(s, repo, "")
								})
						}
					})
				})

			if notice != "" {
				components.NoticeStrip("info", notice, s.L("关闭", "Dismiss"), components.TagToneInfo, func() {
					st.mu.Lock()
					st.SessionStatusNotice = ""
					st.mu.Unlock()
					st.bump(s)
				}, p)
			}

			// Real persisted session events stream (ZERO fake demo conversation)
			components.ScrollContainer(p, func() {
				myui.Column().
					Style(style.Padding(16, 20, 16, 20), style.Gap(10), style.Width(style.Percent(100))).
					Children(func() {
						if len(events) == 0 {
							myui.Column().
								Style(
									style.Width(style.Percent(100)),
									style.Padding(24),
									style.Gap(8),
									style.Align(style.Center),
									style.Radius(10),
									style.Background(p.Side),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
								).
								Children(func() {
									components.Icon("chat", 20, p.Muted)
									myui.Text(fmt.Sprintf("%s · %s", repo.Name, repo.Branch)).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(13.5),
										style.FontWeight(500),
										style.TextColor(p.Ink),
									)
									myui.Text(s.L("当前会话尚无执行记录。在下方输入指令，或切换「终端」标签运行真实 Shell。", "No session events yet. Send a prompt below or open the Terminal tab for a live shell.")).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12),
										style.FontWeight(400),
										style.TextColor(p.Muted),
									)
								})
						}

						for _, ev := range events {
							e := ev
							renderSessionEventRow(p, s, st, activeSessionID, e, resolved)
						}

						if activeChildID != "" && len(childSteps) > 0 {
							components.Card(p, func() {
								myui.Text(s.L("子代理执行记录: ", "Subagent Transcript: ") + activeChildID).Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(11.5),
									style.FontWeight(500),
									style.TextColor(p.Ink),
								)
								for _, step := range childSteps {
									line := step.Kind
									if step.Content != nil && *step.Content != "" {
										line = *step.Content
									}
									myui.Text(line).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12),
										style.TextColor(p.Muted),
									)
								}
							})
						}
					})
			}).Style(style.Grow(1), style.MinHeight(0))

			// Real @issue / @note context bar (populated from issue.list & note.list)
			if len(issues) > 0 || len(notes) > 0 {
				myui.Row().
					Style(
						style.NoShrink(true),
						style.Padding(6, 16, 4, 16),
						style.Gap(6),
						style.Align(style.Center),
						style.Background(p.Page),
					).
					Children(func() {
						myui.Text("@").Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Faint))
						limit := min(3, len(issues))
						for i := range limit {
							iss := issues[i]
							myui.ButtonBase().
								Label(fmt.Sprintf("mention-issue-%d", iss.Number)).
								Style(
									style.Padding(2, 7, 2, 7),
									style.Radius(5),
									style.Background(p.Side),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									cur := st.ChatDraft.Get()
									st.ChatDraft.Set(strings.TrimSpace(cur + fmt.Sprintf(" #%d", iss.Number)))
									st.bump(s)
								}).
								Children(func() {
									myui.Text(fmt.Sprintf("#%d %s", iss.Number, projectsTruncateRunes(iss.Title, 18))).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11),
										style.TextColor(p.Muted),
										style.NoWrap(true),
									)
								})
						}
						if len(notes) > 0 {
							n := notes[0]
							myui.ButtonBase().
								Label("mention-note-0").
								Style(
									style.Padding(2, 7, 2, 7),
									style.Radius(5),
									style.Background(p.Side),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									cur := st.ChatDraft.Get()
									st.ChatDraft.Set(strings.TrimSpace(cur + fmt.Sprintf(" [[note:%s|%s]]", n.ID, n.Title)))
									st.bump(s)
								}).
								Children(func() {
									myui.Text(projectsTruncateRunes(n.Title, 18)).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11),
										style.TextColor(p.Muted),
										style.NoWrap(true),
									)
								})
						}
					})
			}

			// Bottom session prompt composer (attachment.create + session.send)
			myui.Row().
				Style(
					style.NoShrink(true),
					style.Padding(8, 16, 12, 16),
					style.Gap(8),
					style.Align(style.Center),
					style.Background(p.Page),
					style.BorderWidth(1, 0, 0, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					components.IconButton("attach", s.L("附加当前文件", "Attach Context"), pendingAtts > 0, p).
						Label("projects-session-attach").
						OnClick(func() {
							st.attachCurrentFileRPC(s, repo)
						})
					components.TextField(st.ChatDraft, s.L("向当前项目会话发送指令或 @工单...", "Send prompt to workspace session..."), p).
						Style(style.Grow(1))
					components.ActionButtonWithIcon("send", s.L("发送", "Send"), components.ButtonPrimary, p).
						Label("projects-session-send").
						OnClick(func() {
							st.sendSessionPromptRPC(s, repo, st.ChatDraft.Get())
						})
				})
		})
}

func renderSessionEventRow(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	sessionID string,
	ev protocol.SessionEvent,
	resolved map[string]bool,
) {
	switch ev.Type {
	case protocol.SessionEventTypePermissionRequest:
		if ev.Permission == nil || resolved[ev.Permission.RequestId] {
			return
		}
		req := ev.Permission
		myui.Column().
			Style(
				style.Width(style.Percent(100)),
				style.Padding(12),
				style.Gap(8),
				style.Radius(8),
				style.Background(p.WarnSoft),
				style.BorderWidth(1),
				style.BorderColor(p.Wheat),
			).
			Children(func() {
				myui.Text(s.L("权限确认: ", "Permission Request: ") + req.Tool).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.FontWeight(500),
					style.TextColor(p.WarnInk),
				)
				if ev.Text != "" {
					myui.Text(ev.Text).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.TextColor(p.Ink))
				}
				myui.Row().Style(style.Gap(6)).Children(func() {
					components.ActionButton(s.L("允许一次", "Allow Once"), components.ButtonPrimary, p).
						OnClick(func() {
							st.respondPermissionRPC(s, sessionID, req.RequestId, protocol.SessionPermissionDecisionAllowOnce)
						})
					components.ActionButton(s.L("始终允许", "Allow Always"), components.ButtonSecondary, p).
						OnClick(func() {
							st.respondPermissionRPC(s, sessionID, req.RequestId, protocol.SessionPermissionDecisionAllowAlways)
						})
					components.ActionButton(s.L("拒绝", "Deny"), components.ButtonDanger, p).
						OnClick(func() {
							st.respondPermissionRPC(s, sessionID, req.RequestId, protocol.SessionPermissionDecisionDeny)
						})
				})
			})
		return

	case protocol.SessionEventTypeInteractionRequest:
		if ev.Interaction == nil || resolved[ev.Interaction.RequestId] {
			return
		}
		req := ev.Interaction
		myui.Column().
			Style(
				style.Width(style.Percent(100)),
				style.Padding(12),
				style.Gap(8),
				style.Radius(8),
				style.Background(p.Side),
				style.BorderWidth(1),
				style.BorderColor(p.Accent),
			).
			Children(func() {
				myui.Text(req.Question).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.FontWeight(500),
					style.TextColor(p.Ink),
				)
				components.TextField(st.InteractionReplyInput, s.L("输入回复内容...", "Type response..."), p)
				myui.Row().Style(style.Gap(6)).Children(func() {
					components.ActionButton(s.L("提交回复", "Submit"), components.ButtonPrimary, p).
						OnClick(func() {
							st.respondInteractionRPC(s, sessionID, req.RequestId, st.InteractionReplyInput.Get(), false)
						})
					components.ActionButton(s.L("取消", "Cancel"), components.ButtonGhost, p).
						OnClick(func() {
							st.respondInteractionRPC(s, sessionID, req.RequestId, "", true)
						})
				})
			})
		return
	}

	bg := p.Elevated
	author := string(ev.Type)
	if ev.Type == protocol.SessionEventTypeUserMessage {
		bg = p.Side
		author = s.L("你", "You")
	} else if ev.Type == protocol.SessionEventTypeAssistantMessage {
		author = s.L("助手", "Assistant")
	} else if ev.Type == protocol.SessionEventTypeToolCall && ev.Tool != nil {
		author = "Tool · " + *ev.Tool
	}

	body := ev.Summary()
	if body == "" && ev.Input != nil {
		body = *ev.Input
	}
	if body == "" {
		return
	}

	myui.Column().
		Style(
			style.Width(style.Percent(100)),
			style.Padding(10, 12, 10, 12),
			style.Gap(4),
			style.Radius(8),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Text(author).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11.5),
					style.FontWeight(500),
					style.TextColor(p.Muted),
				)
				if ev.ThreadId != nil && *ev.ThreadId != "" {
					tid := *ev.ThreadId
					components.ActionButton(s.L("查看子记录", "Child Transcript"), components.ButtonGhost, p).
						Style(style.Height(22), style.PaddingX(6)).
						OnClick(func() {
							st.loadChildTranscriptRPC(s, sessionID, tid)
						})
				}
			})
			myui.Text(body).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(13),
				style.FontWeight(400),
				style.TextColor(p.Ink),
			)
		})
}

func renderProjectTerminalPane(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	termID string,
	ptyHandle *projectPTYHandle,
	repo *projectRepoEntry,
) {
	alive := ptyHandle != nil && ptyHandle.IsAlive()
	cwd := repo.ActiveWorktree
	if ptyHandle != nil && ptyHandle.CWD() != "" {
		cwd = ptyHandle.CWD()
	}
	dotCol := p.Leaf
	if !alive {
		dotCol = p.Berry
	}

	myui.Column().
		Label("projects-terminal-pane").
		Style(style.Grow(1), style.MinHeight(0), style.Padding(10), style.Gap(8), style.Background(p.Page)).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6), style.NoShrink(true)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					components.StatusDot(6, dotCol)
					components.Icon("terminal", 13.5, p.Accent)
					myui.Text(cwd).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(11.5),
						style.TextColor(p.Muted),
					)
				})
				myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
					components.ActionButton("Ctrl+C", components.ButtonSecondary, p).
						Label("projects-term-ctrlc").
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(func() {
							if ptyHandle != nil {
								_ = ptyHandle.WriteInput([]byte{0x03})
							}
						})
					components.ActionButton(s.L("清屏", "Clear"), components.ButtonSecondary, p).
						Label("projects-term-clear").
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(func() {
							if ptyHandle != nil {
								_ = ptyHandle.WriteInput([]byte("clear\r"))
							}
						})
					components.ActionButton(s.L("重启终端", "Restart"), components.ButtonSecondary, p).
						Label("projects-term-restart").
						Style(style.Height(24), style.PaddingX(8)).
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
			surfaces.TerminalSurface(p, st.TerminalState, ptyHandle).Style(style.Grow(1), style.MinHeight(0))
		})
}

func renderProjectSourcePane(p components.Palette, s *shell.Shell, filePath, content, lang, errMsg string) {
	if filePath == "" {
		myui.Column().
			Label("projects-source-pane").
			Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(8), style.Padding(24)).
			Children(func() {
				components.Icon("file", 22, p.Faint)
				myui.Text(s.L("在右侧「文件树」中选择任意文件查看源码", "Select a file from the File Tree companion pane to inspect source code.")).Style(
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
					components.IconButton("copy", s.L("复制代码", "Copy Source"), false, p).OnClick(func() {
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

func renderCompanionTabBar(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	tabs []workspace.Tab,
	activeTabID workspace.TabID,
) {
	myui.Row().
		Label("projects-companion-tabbar").
		Style(
			style.Height(36),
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
			for _, tab := range tabs {
				t := tab
				active := t.ID == activeTabID
				iconName, label := companionTabMeta(s, t.Kind)
				bg := style.Transparent
				border := style.Transparent
				fg := p.Muted
				weight := style.Weight(400)
				if active {
					bg = p.Page
					border = p.Line
					fg = p.Ink
					weight = style.Weight(500)
				}
				myui.ButtonBase().
					Label("companion-tab-"+string(t.Kind.Kind)).
					Style(
						style.Direction(style.Horizontal),
						style.Height(26),
						style.PaddingX(8),
						style.Gap(5),
						style.Align(style.Center),
						style.Radius(6),
						style.Background(bg),
						style.BorderWidth(1),
						style.BorderColor(border),
						style.Cursor(style.CursorPointer),
						style.NoShrink(true),
					).
					OnClick(func() {
						st.mu.Lock()
						repo.Layout.Activate(t.ID)
						st.mu.Unlock()
						st.bump(s)
					}).
					Children(func() {
						components.Icon(iconName, 12.5, fg)
						myui.Text(label).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(weight),
							style.TextColor(fg),
							style.NoWrap(true),
						)
					})
			}

			myui.Box().Style(style.Grow(1))

			components.IconButton("close", s.L("关闭伴生面板", "Collapse Companion"), false, p).
				Label("projects-close-companion").
				OnClick(func() {
					st.mu.Lock()
					repo.Layout.CollapseCompanion()
					st.mu.Unlock()
					st.bump(s)
				})
		})
}

func companionTabMeta(s *shell.Shell, kind workspace.PaneKind) (string, string) {
	switch kind.Kind {
	case workspace.PaneTrajectory:
		return "log", s.L("历史轨迹", "History")
	case workspace.PaneDiff:
		return "diff", s.L("Git 变更", "Git Diff")
	case workspace.PaneFiles, workspace.PaneFile:
		return "folder", s.L("文件树", "Files")
	case workspace.PaneTerminal:
		return "terminal", s.L("终端", "Terminal")
	default:
		return "file", string(kind.Kind)
	}
}

func renderCompanionPaneBody(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	activeTab *workspace.Tab,
	diffMode widgets.DiffMode,
	selectedDiffPath string,
	selectedDiffStaged bool,
	diffOldText string,
	diffNewText string,
	commitNotice string,
	prNotice string,
) {
	switch activeTab.Kind.Kind {
	case workspace.PaneFiles, workspace.PaneFile:
		renderCompanionFileTree(p, s, st, repo)
	case workspace.PaneDiff:
		renderCompanionGitDiff(p, s, st, repo, diffMode, selectedDiffPath, selectedDiffStaged, diffOldText, diffNewText, commitNotice, prNotice)
	case workspace.PaneTerminal:
		tid := activeTab.Kind.TerminalID
		if tid == "" {
			tid = "term-comp"
		}
		wt := repo.ActiveWorktree
		if wt == "" {
			wt = repo.Path
		}
		st.mu.Lock()
		ptyHandle := st.ensurePTYLocked(s, tid, wt, p.Terminal)
		st.mu.Unlock()
		renderProjectTerminalPane(p, s, st, tid, ptyHandle, repo)
	default:
		renderCompanionTrajectoryMinimap(p, s, st, repo)
	}
}

func renderCompanionFileTree(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry) {
	filter := strings.TrimSpace(strings.ToLower(st.FileFilter.Get()))
	st.mu.Lock()
	tree := repo.Tree
	st.mu.Unlock()
	if filter != "" {
		tree = filterTreeNodes(tree, filter)
	}

	myui.Column().
		Label("projects-companion-files").
		Style(style.Grow(1), style.MinHeight(0), style.Padding(10), style.Gap(8), style.Background(p.Page)).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(6), style.NoShrink(true)).Children(func() {
				components.SearchField(st.FileFilter, s.L("筛选文件...", "Filter files..."), p).Style(style.Grow(1))
				components.IconButton("refresh", s.L("刷新文件树", "Refresh Tree"), false, p).
					Label("projects-refresh-tree").
					OnClick(func() {
						st.refreshRepoDiskState(repo)
						st.bump(s)
					})
			})
			if len(tree) == 0 {
				myui.Text(s.L("该目录暂无可浏览文件。", "No files found in this directory.")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Faint),
					style.Padding(12),
				)
				return
			}
			components.ScrollContainer(p, func() {
				widgets.TreeView(p, tree, st.SelectedFileID, func(id string) {
					st.openFileInPrimarySource(s, repo, id)
				})
			}).Style(style.Grow(1), style.MinHeight(0))
		})
}

func filterTreeNodes(nodes []widgets.TreeItemNode, q string) []widgets.TreeItemNode {
	var out []widgets.TreeItemNode
	for _, n := range nodes {
		if len(n.Children) > 0 {
			kids := filterTreeNodes(n.Children, q)
			if len(kids) > 0 || strings.Contains(strings.ToLower(n.Label), q) {
				cp := n
				cp.Children = kids
				out = append(out, cp)
			}
			continue
		}
		if strings.Contains(strings.ToLower(n.Label+" "+n.ID), q) {
			out = append(out, n)
		}
	}
	return out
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
		msg := s.L("当前目录不是 Git 仓库。", "Not a Git repository.")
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
					components.TextField(st.CommitMsg, s.L("输入提交说明 (git commit)...", "Commit message..."), p)
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						components.ActionButtonWithIcon("check", fmt.Sprintf("%s (%d)", s.L("提交", "Commit"), stagedCount), components.ButtonPrimary, p).
							Label("projects-git-commit").
							Style(style.Height(26)).
							OnClick(func() {
								msg := strings.TrimSpace(st.CommitMsg.Get())
								if msg == "" {
									st.mu.Lock()
									st.CommitNotice = s.L("请先填写提交说明", "Enter a commit message first")
									st.mu.Unlock()
									st.bump(s)
									return
								}
								if stagedCount == 0 {
									st.mu.Lock()
									st.CommitNotice = s.L("请先暂存至少 1 个文件", "Stage at least one file first")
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
									st.CommitNotice = fmt.Sprintf("%s: %s", s.L("已提交", "Committed"), msg)
									st.mu.Unlock()
									st.CommitMsg.Set("")
									st.refreshRepoDiskState(repo)
								}
								st.bump(s)
							})

						components.ActionButton(s.L("暂存全部", "Stage All"), components.ButtonSecondary, p).
							Label("projects-git-stage-all").
							Style(style.Height(26)).
							OnClick(func() {
								if err := gitStageAll(wt); err != nil {
									st.mu.Lock()
									st.CommitNotice = err.Error()
									st.mu.Unlock()
								} else {
									st.mu.Lock()
									st.CommitNotice = s.L("已执行 git add -A", "Staged all changes (git add -A)")
									st.mu.Unlock()
									st.refreshRepoDiskState(repo)
								}
								st.bump(s)
							})

						components.ActionButtonWithIcon("branch", s.L("创建 PR", "Create PR"), components.ButtonSecondary, p).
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

						components.IconButton("refresh", s.L("刷新 Git 状态", "Refresh Git"), false, p).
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

			// Real changed files list + real DiffView
			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Padding(10, 12, 12, 12), style.Gap(10), style.Width(style.Percent(100))).Children(func() {
					myui.Column().Style(style.Gap(4)).Children(func() {
						for _, ch := range changes {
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
											oldT, newT := loadRealGitFileDiff(wt, cur)
											st.mu.Lock()
											st.SelectedDiffPath = cur.Path
											st.SelectedDiffStaged = cur.Staged
											st.DiffOldText = oldT
											st.DiffNewText = newT
											st.mu.Unlock()
											st.bump(s)
										}).
										Children(func() {
											myui.Text(cur.Status).Style(
												style.Width(12),
												style.Font(components.DefaultTypography.Mono),
												style.FontSize(11),
												style.FontWeight(600),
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
											if cur.Staged {
												components.PillBadge(s.L("已暂存", "staged"), p)
											}
											myui.Text(fmt.Sprintf("+%d -%d", cur.Added, cur.Removed)).Style(
												style.Font(components.DefaultTypography.Mono),
												style.FontSize(10.5),
												style.TextColor(p.Faint),
												style.NoWrap(true),
											)
										})

									stageLbl := s.L("暂存", "Stage")
									stageIcon := "add"
									if cur.Staged {
										stageLbl = s.L("取消暂存", "Unstage")
										stageIcon = "minus"
									}
									components.CompactIconButton(stageIcon, stageLbl, components.CompactToneDefault, p).
										Label("toggle-stage-"+filepath.Base(cur.Path)).
										OnClick(func() {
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
											st.bump(s)
										})
								})
						}
					})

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
								{ID: "unified", Display: s.L("合并", "Unified"), TestLabel: "Unified Diff"},
								{ID: "split", Display: s.L("分栏", "Split"), TestLabel: "Split Diff"},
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
						myui.Text(s.L("工作区干净，暂无未提交改动。", "Working tree clean — no uncommitted changes.")).Style(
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
				myui.Text(title + " · Split").Style(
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

	components.ScrollContainer(p, func() {
		myui.Column().
			Label("projects-companion-history").
			Style(style.Padding(12), style.Gap(8), style.Width(style.Percent(100))).
			Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
					myui.Text(s.L("会话历史与执行轨迹", "Session History & Trajectory")).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12.5),
						style.FontWeight(500),
						style.TextColor(p.Ink),
					)
					if sid != "" {
						components.IconButton("refresh", s.L("刷新轨迹", "Refresh Trajectory"), false, p).OnClick(func() {
							st.loadSessionEventsRPC(s, sid)
							st.bump(s)
						})
					}
				})
				if len(events) == 0 {
					myui.Text(s.L("暂无持久化会话轨迹事件。", "No persisted trajectory events for this session yet.")).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.TextColor(p.Faint),
						style.Padding(8),
					)
					return
				}
				for _, ev := range events {
					cur := ev
					dotCol := p.Leaf
					if cur.IsFailure() {
						dotCol = p.Berry
					} else if cur.Type == protocol.SessionEventTypePermissionRequest || cur.Type == protocol.SessionEventTypeInteractionRequest {
						dotCol = p.Wheat
					}
					myui.Column().
						Style(
							style.Width(style.Percent(100)),
							style.Padding(8, 10, 8, 10),
							style.Gap(3),
							style.Radius(8),
							style.Background(p.Elevated),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
									components.StatusDot(6, dotCol)
									myui.Text(string(cur.Type)).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(11),
										style.FontWeight(500),
										style.TextColor(p.Ink),
									)
								})
								myui.Text(fmt.Sprintf("#%d", cur.Seq)).Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(10.5),
									style.TextColor(p.Faint),
								)
							})
							if txt := cur.Summary(); txt != "" {
								myui.Text(projectsTruncateRunes(txt, 96)).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11.5),
									style.TextColor(p.Muted),
								)
							}
						})
				}
			})
	}).Style(style.Grow(1), style.MinHeight(0))
}

func renderProjectsEmptyState(p components.Palette, s *shell.Shell, st *projectsViewState) {
	myui.Column().
		Label("projects-empty-state").
		Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(32)).
		Children(func() {
			myui.Box().Style(style.Width(420)).Children(func() {
				components.EmptyCard(
					s.L("打开或挂载一个本地 Git 仓库", "Open or mount a local Git repository"),
					s.L("每个项目拥有独立的 2-Pane 会话工作区、文件树、Git 变更与真实 OS PTY 终端。", "Each project gets an isolated 2-pane session workspace, file tree, Git diff, and real OS PTY terminal."),
					s.L("挂载仓库", "Mount Repository"),
					"⌘O",
					func() {
						st.mu.Lock()
						st.MountFormOpen = true
						st.SidebarVisible = true
						st.mu.Unlock()
						st.bump(s)
					},
					p,
				)
			})
		})
}

func (st *projectsViewState) selectRepo(s *shell.Shell, repo *projectRepoEntry) {
	st.mu.Lock()
	st.ActiveRepoID = repo.ID
	st.ExpandedRepos[repo.ID] = true
	var sid string
	if sess := repo.Layout.ActiveSessionPtr(); sess != nil {
		sid = sess.SessionID()
		if len(st.PrimaryTabs) > 0 && sess.Chat.Kind.Title != nil && *sess.Chat.Kind.Title != "" {
			st.PrimaryTabs[0].Title = *sess.Chat.Kind.Title
		}
	}
	st.mu.Unlock()
	st.refreshRepoDiskState(repo)
	if sid != "" {
		st.loadSessionEventsRPC(s, sid)
	}
	st.bump(s)
}

func (st *projectsViewState) mountRepoPath(s *shell.Shell, rawPath string) {
	clean := strings.TrimSpace(rawPath)
	if clean == "" {
		st.mu.Lock()
		st.MountError = s.L("请输入本地仓库目录路径", "Please enter a local repository path")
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
		st.MountError = s.L("目录不存在: ", "Directory not found: ") + clean
		st.mu.Unlock()
		st.bump(s)
		return
	}

	name := filepath.Base(clean)
	if s != nil && s.Bridge != nil {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		// Validate name with server first, then mount via repo.mount.
		_, _ = s.Bridge.Call(ctx, protocol.EndpointRepoValidate.Op(), protocol.NewRepo{Name: name})
		_, _ = s.Bridge.Call(ctx, protocol.EndpointRepoMount.Op(), protocol.MountRepo{Path: clean, Name: new(name)})
	}

	entry := buildRealProjectRepoEntry(name, clean, nil, s.Bridge.Sessions().Sessions)
	st.mu.Lock()
	st.Repos = append(st.Repos, entry)
	st.ActiveRepoID = entry.ID
	st.ExpandedRepos[entry.ID] = true
	st.MountFormOpen = false
	st.MountError = ""
	st.syncActiveRepoSelectionLocked(entry)
	st.mu.Unlock()
	st.MountPathInput.Set("")
	st.bump(s)
}

func (st *projectsViewState) unmountRepo(s *shell.Shell, repo *projectRepoEntry) {
	if repo == nil {
		return
	}
	if s != nil && s.Bridge != nil {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		_, _ = s.Bridge.Call(ctx, protocol.EndpointRepoUnmount.Op(), protocol.RepoUnmountInput{Id: repo.Name})
	}
	st.mu.Lock()
	next := make([]*projectRepoEntry, 0, len(st.Repos))
	for _, r := range st.Repos {
		if r.ID != repo.ID {
			next = append(next, r)
		}
	}
	st.Repos = next
	if st.ActiveRepoID == repo.ID {
		if len(next) > 0 {
			st.ActiveRepoID = next[0].ID
		} else {
			st.ActiveRepoID = ""
		}
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) closePrimaryTab(s *shell.Shell, tabID string) {
	st.mu.Lock()
	idx := -1
	for i, t := range st.PrimaryTabs {
		if t.ID == tabID {
			idx = i
			break
		}
	}
	if idx >= 0 && len(st.PrimaryTabs) > 1 {
		removed := st.PrimaryTabs[idx]
		if removed.Kind == primaryTabTerminal && removed.TermID != "" {
			st.closePTYLocked(removed.TermID)
		}
		st.PrimaryTabs = append(st.PrimaryTabs[:idx], st.PrimaryTabs[idx+1:]...)
		if st.ActivePrimaryTabID == tabID {
			nextIdx := max(idx-1, 0)
			st.ActivePrimaryTabID = st.PrimaryTabs[nextIdx].ID
		}
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) openFileInPrimarySource(s *shell.Shell, repo *projectRepoEntry, relPath string) {
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	content, err := readRealRepoFile(wt, relPath)
	lang := detectShikiLanguage(relPath)

	st.mu.Lock()
	st.SelectedFilePath = relPath
	st.SelectedFileLang = lang
	if err != nil {
		st.SelectedFileContent = ""
		st.SelectedFileError = err.Error()
	} else {
		st.SelectedFileContent = content
		st.SelectedFileError = ""
	}
	found := false
	for i := range st.PrimaryTabs {
		if st.PrimaryTabs[i].Kind == primaryTabSource {
			st.PrimaryTabs[i].FilePath = relPath
			st.PrimaryTabs[i].Title = filepath.Base(relPath)
			st.ActivePrimaryTabID = st.PrimaryTabs[i].ID
			found = true
			break
		}
	}
	if !found {
		id := fmt.Sprintf("ptab-%d", st.NextTabSeq)
		st.NextTabSeq++
		st.PrimaryTabs = append(st.PrimaryTabs, projectPrimaryTab{
			ID:       id,
			Kind:     primaryTabSource,
			Title:    filepath.Base(relPath),
			FilePath: relPath,
		})
		st.ActivePrimaryTabID = id
	}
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

func compactWorktreePath(p string, maxLen int) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(p, home+"/") {
		p = "~" + p[len(home):]
	}
	r := []rune(p)
	if len(r) <= maxLen || maxLen < 12 {
		return p
	}
	tail := r[len(r)-(maxLen-2):]
	return "…" + string(tail)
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
