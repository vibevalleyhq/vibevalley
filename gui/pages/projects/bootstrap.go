package projects

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"strings"

	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func (pg *Page) scheduleBootstrap(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	pg.mu.Lock()
	if pg.RPCBootstrapped {
		pg.mu.Unlock()
		return
	}
	pg.RPCBootstrapped = true
	tg := pg.ensureTasksLocked()
	pg.mu.Unlock()

	if !platform.IsAppRunning() {
		pg.loadPersistedProjectsState(context.Background())
		pg.fetchRepoListRPC(s)
		pg.fetchCatalogMetadataRPCs(s)
		return
	}

	tg.Go("projects-bootstrap", func(ctx context.Context) {
		pg.loadPersistedProjectsState(ctx)
		pg.fetchRepoListRPC(s)
		pg.wakeFromBackground(s)
		pg.mu.Lock()
		active := pg.activeRepoLocked()
		pg.mu.Unlock()
		if active != nil {
			pg.scheduleRepoDiskRefresh(s, active)
		}
		pg.fetchCatalogMetadataRPCs(s)
		pg.wakeFromBackground(s)
	})
}

// fetchRepoListRPC loads real local repositories from the server via repo.list.
func (pg *Page) fetchRepoListRPC(s *shell.Shell) {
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

	pg.mu.Lock()
	existing := make(map[string]*RepoEntry, len(pg.Repos))
	for _, r := range pg.Repos {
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
		entry := BuildRepoEntry(sum.Name, sum.Path, sum.Branch, sessions)
		pg.applySavedLayoutLocked(entry, sessions)
		pg.Repos = append(pg.Repos, entry)
		existing[entry.Path] = entry
		existing[entry.Name] = entry
		pg.ExpandedRepos[entry.ID] = len(pg.Repos) == 1
		if pg.savedActiveRepoPath != "" && filepath.Clean(entry.Path) == pg.savedActiveRepoPath {
			pg.ActiveRepoID = entry.ID
			pg.ExpandedRepos[entry.ID] = true
		}
	}
	if pg.ActiveRepoID == "" && len(pg.Repos) > 0 {
		pg.ActiveRepoID = pg.Repos[0].ID
	}
	var pendingDiff *pendingDiffLoad
	var nextDraft, nextFile string
	hasInitialRestore := false
	if active := pg.activeRepoLocked(); active != nil {
		if pg.ActiveSessionUIKey == "" {
			var sid, rt string
			if sw := active.Layout.ActiveSessionPtr(); sw != nil {
				sid = sw.SessionID()
				rt = sw.Chat.Kind.Runtime
			}
			if key := pg.sessionKeyForRepoSessionLocked(active, sid); key != "" {
				if pg.SessionUI[key] != nil {
					nextDraft, nextFile = pg.restoreSessionUILocked(key, rt)
					hasInitialRestore = true
				} else {
					pg.ActiveSessionUIKey = key
					curDraft := ""
					if pg.ChatDraft != nil {
						curDraft = pg.ChatDraft.Peek()
					}
					pg.saveActiveSessionUILocked(curDraft)
				}
			}
		}
		pendingDiff = pg.syncActiveRepoSelectionLocked(active)
	}
	pg.mu.Unlock()
	if hasInitialRestore {
		pg.applyRestoredSessionSignals(nextDraft, nextFile)
	}
	pg.applyPendingDiffLoad(pendingDiff)
}

// fetchCatalogMetadataRPCs loads real agents, runtimes, issues, and notes for session controls & @context.
func (pg *Page) fetchCatalogMetadataRPCs(s *shell.Shell) {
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
				pg.mu.Lock()
				pg.Agents = agents
				pg.mu.Unlock()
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
				pg.mu.Lock()
				pg.applyRuntimesLocked(runtimes)
				pg.mu.Unlock()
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
				pg.mu.Lock()
				pg.RepoIssues = issues
				pg.mu.Unlock()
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
				pg.mu.Lock()
				pg.RepoNotes = notes
				pg.mu.Unlock()
			}
		}
	}
}

func (pg *Page) applyRuntimesLocked(runtimes []protocol.RuntimeInfo) {
	pg.Runtimes = runtimes
	pg.RuntimesProbed = RuntimesHaveLiveModels(runtimes)
	rtID, defModel := PickPreferredRuntime(runtimes, pg.ActiveRuntime, pg.UserPickedRuntime)
	if rtID != "" {
		pg.ActiveRuntime = rtID
	}
	if defModel != "" && (pg.ActiveModel == "" || (!pg.UserPickedRuntime && !RuntimeHasModel(runtimes, pg.ActiveRuntime, pg.ActiveModel))) {
		pg.ActiveModel = defModel
	}
}

// scheduleRuntimesSync asynchronously refreshes runtime.list when server background probing
// completes (signaled by SessionsSlice.Seq advancing) or when the model picker opens before models arrive.
func (pg *Page) scheduleRuntimesSync(s *shell.Shell, force bool) {
	if s == nil || s.Bridge == nil || !platform.IsAppRunning() {
		return
	}
	sessSeq := s.Bridge.Sessions().Seq
	pg.mu.Lock()
	if pg.RuntimesRefreshing {
		pg.mu.Unlock()
		return
	}
	if !force && (pg.RuntimesProbed || sessSeq == pg.LastRuntimeSyncSeq) {
		pg.mu.Unlock()
		return
	}
	pg.RuntimesRefreshing = true
	pg.LastRuntimeSyncSeq = sessSeq
	tg := pg.ensureTasksLocked()
	pg.mu.Unlock()

	tg.Go("projects-runtimes-sync", func(_ context.Context) {
		defer func() {
			pg.mu.Lock()
			pg.RuntimesRefreshing = false
			pg.mu.Unlock()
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
		pg.mu.Lock()
		pg.applyRuntimesLocked(runtimes)
		pg.mu.Unlock()
		pg.wakeFromBackground(s)
	})
}

func (pg *Page) syncReposFromBridgeLocked(s *shell.Shell) *pendingDiffLoad {
	board := s.Bridge.Board()
	sessions := s.Bridge.Sessions().Sessions

	var keyBuilder strings.Builder
	for _, sess := range sessions {
		keyBuilder.WriteString(string(sess.Id))
		keyBuilder.WriteByte('\x1f')
		keyBuilder.WriteString(sess.Name)
		keyBuilder.WriteByte('\x1f')
		keyBuilder.WriteString(sess.Runtime)
		keyBuilder.WriteByte('\x1f')
		keyBuilder.WriteString(string(sess.Phase.Tag))
		keyBuilder.WriteByte('\x1f')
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
	if pg.SyncedRepoKeys == key {
		return nil
	}
	pg.SyncedRepoKeys = key

	existingByPath := make(map[string]*RepoEntry, len(pg.Repos))
	for _, r := range pg.Repos {
		existingByPath[filepath.Clean(r.Path)] = r
	}

	if pg.knownBridgeSessions == nil {
		pg.knownBridgeSessions = make(map[string]bool)
	}
	liveIDs := make(map[string]bool, len(sessions))
	for _, sess := range sessions {
		sid := string(sess.Id)
		if sid == "" {
			continue
		}
		pg.knownBridgeSessions[sid] = true
		if sess.Phase.Tag != protocol.PhaseKindClosed {
			liveIDs[sid] = true
		}
	}

	// Prune sessions closed on the backend so they do not linger in workspace tabs or SessionUI.
	for _, r := range pg.Repos {
		for i := len(r.Layout.Sessions) - 1; i >= 0; i-- {
			sw := r.Layout.Sessions[i]
			sid := sw.SessionID()
			if sid != "" && pg.knownBridgeSessions[sid] && !liveIDs[sid] {
				closed := r.Layout.CloseTab(sw.Chat.ID)
				for _, ct := range closed {
					if ct.Kind.Kind == workspace.PaneTerminal && ct.Kind.TerminalID != "" {
						pg.closePTYLocked(ct.Kind.TerminalID)
					}
				}
				if pg.SessionUI != nil {
					if ui := pg.SessionUI["sess:"+sid]; ui != nil {
						for _, rt := range ui.RightTerminals {
							pg.closePTYLocked(rt.TermID)
						}
					}
					delete(pg.SessionUI, "sess:"+sid)
				}
			}
		}
	}

	// Merge any real disk CWDs reported by live Bridge sessions.
	layoutDirty := false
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
			if attachSessionToRepoLayout(entry, sess) {
				layoutDirty = true
			}
			continue
		}
		entry := BuildRepoEntry(filepath.Base(cwd), cwd, nil, sessions)
		pg.applySavedLayoutLocked(entry, sessions)
		pg.Repos = append(pg.Repos, entry)
		existingByPath[cwd] = entry
		pg.ExpandedRepos[entry.ID] = len(pg.Repos) == 1
		if pg.savedActiveRepoPath != "" && filepath.Clean(entry.Path) == pg.savedActiveRepoPath {
			pg.ActiveRepoID = entry.ID
			pg.ExpandedRepos[entry.ID] = true
		}
		layoutDirty = true
	}
	if layoutDirty {
		pg.markProjectsPersistDirtyLocked()
	}

	if pg.ActiveRepoID == "" && len(pg.Repos) > 0 {
		pg.ActiveRepoID = pg.Repos[0].ID
	}
	if active := pg.activeRepoLocked(); active != nil {
		if !platform.IsAppRunning() {
			return pg.syncActiveRepoSelectionLocked(active)
		}
	}
	return nil
}

func sessionDisplayTitle(sess protocol.SessionView) string {
	trimmed := strings.TrimSpace(sess.Name)
	if trimmed != "" {
		if strings.EqualFold(trimmed, "antigravity") || strings.EqualFold(trimmed, "agy") {
			return "Antigravity"
		}
		if IsPiRuntime(trimmed) {
			return "Pi"
		}
		return trimmed
	}
	if rt := strings.TrimSpace(sess.Runtime); rt != "" {
		if strings.EqualFold(rt, "antigravity") || strings.EqualFold(rt, "agy") {
			return "Antigravity"
		}
		if IsPiRuntime(rt) {
			return "Pi"
		}
		return rt
	}
	return string(sess.Id)
}

func (pg *Page) applySavedLayoutLocked(entry *RepoEntry, sessions []protocol.SessionView) {
	if entry == nil {
		return
	}
	savedL, ok := pg.savedLayoutsByPath[filepath.Clean(entry.Path)]
	if !ok || len(savedL.Sessions) == 0 {
		return
	}
	entry.Layout = savedL
	for _, sess := range sessions {
		if sess.Cwd != nil && filepath.Clean(strings.TrimSpace(*sess.Cwd)) == entry.Path {
			attachSessionToRepoLayout(entry, sess)
		}
	}
}

func attachSessionToRepoLayout(entry *RepoEntry, sess protocol.SessionView) bool {
	if sess.Phase.Tag == protocol.PhaseKindClosed {
		return false
	}
	sid := string(sess.Id)
	if sid == "" {
		return false
	}
	title := sessionDisplayTitle(sess)
	rt := sess.Runtime
	if rt == "" {
		rt = "claude"
	}
	cwd := entry.Path
	if sess.Cwd != nil && strings.TrimSpace(*sess.Cwd) != "" {
		cwd = filepath.Clean(strings.TrimSpace(*sess.Cwd))
	}
	if tabID, ok := entry.Layout.FindChatBySessionID(sid); ok {
		changed := false
		if tab := entry.Layout.TabPtr(tabID); tab != nil {
			if tab.Kind.Title == nil || *tab.Kind.Title != title {
				tCopy := title
				tab.Kind.Title = &tCopy
				changed = true
			}
			if rt != "" && tab.Kind.Runtime != rt {
				tab.Kind.Runtime = rt
				changed = true
			}
			if cwd != "" && tab.Kind.CWD != cwd {
				tab.Kind.CWD = cwd
				changed = true
			}
		}
		return changed
	}
	var prevTabID workspace.TabID
	var prevHasReal bool
	if cur := entry.Layout.ActiveSessionPtr(); cur != nil && cur.SessionID() != "" {
		prevTabID = cur.Chat.ID
		prevHasReal = true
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
	return true
}

// BuildRepoEntry constructs a RepoEntry for a local repository directory and merges live sessions.
func BuildRepoEntry(name, repoPath string, branchHint *string, sessions []protocol.SessionView) *RepoEntry {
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
			title := sessionDisplayTitle(sess)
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
		layout.ActiveSession = len(layout.Sessions) - 1
	}

	branch := ""
	if branchHint != nil {
		branch = *branchHint
	}

	// In live GUI mode, construct a lightweight entry immediately and hydrate
	// git status / file tree asynchronously so clicking Projects never blocks the UI thread.
	if platform.IsAppRunning() {
		return &RepoEntry{
			ID:             id,
			Name:           name,
			Path:           clean,
			IsGit:          true,
			Branch:         branch,
			Layout:         layout,
			ActiveWorktree: clean,
			Worktrees: []WorktreeItem{{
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

	entry := &RepoEntry{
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
