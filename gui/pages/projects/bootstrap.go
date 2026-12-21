package projects

import (
	"context"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/shell/desktop"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) scheduleBootstrap(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	pg.mu.Lock()
	if pg.RPCBootstrapped {
		refresh := len(pg.Repos) == 0 && platform.IsAppRunning()
		pg.mu.Unlock()
		if refresh {
			pg.refreshRepos(s)
		}
		return
	}
	pg.RPCBootstrapped = true
	tg := pg.ensureTasksLocked()
	pg.mu.Unlock()

	if !platform.IsAppRunning() {
		pg.loadPersistedProjectsState(context.Background(), s)
		pg.fetchRepoList(s)
		pg.fetchCatalogMetadataRPCs(s)
		return
	}

	tg.Go("projects-bootstrap", func(ctx context.Context) {
		pg.loadPersistedProjectsState(ctx, s)
		pg.fetchRepoList(s)
		pg.wakeFromBackground(s)
		pg.mu.Lock()
		active := pg.activeRepoLocked()
		pg.mu.Unlock()
		pg.focusWorkspaceRepo(s, active)
		pg.fetchCatalogMetadataRPCs(s)
		pg.wakeFromBackground(s)
	})
}

// fetchRepoListRPC loads real local repositories from the server via repo.list.
func (pg *Page) fetchRepoList(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	ctx, cancel := serverCallTimeout()
	defer cancel()
	var summaries []protocol.RepoSummary
	var err error
	if s.Store != nil && s.Store.Catalog != nil {
		summaries, err = s.Store.Catalog.LoadRepos(ctx)
	} else {
		summaries, err = shell.CallServer[[]protocol.RepoSummary](ctx, s, protocol.EndpointRepoList, nil)
	}
	if err != nil {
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
		if pg.attachRepositoryLocked(entry) {
			continue
		}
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
		if pg.ActiveSessionUIKey.IsEmpty() {
			var sid, rt string
			if sw := active.Layout.ActiveSessionPtr(); sw != nil {
				sid = sw.SessionID()
				rt = sw.Runtime
			}
			if key := pg.sessionKeyForRepoSessionLocked(active, sid); !key.IsEmpty() {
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
	key := pg.ActiveSessionUIKey
	pg.mu.Unlock()
	if hasInitialRestore {
		pg.restoreOnUI(s, key, func() { pg.applyRestoredSessionSignals(nextDraft, nextFile) })
	}
	pg.applyPendingDiffLoad(pendingDiff)
}

// Projects can arrive in the sessions slice before repo.list supplies the
// working tree. Keep the original identity, tab selection and in-progress draft.
func (pg *Page) attachRepositoryLocked(disk *RepoEntry) bool {
	for _, cur := range pg.Repos {
		if cur.Path != "" || cur.ProjectID == "" || !slices.Contains(cur.Repositories, disk.Name) {
			continue
		}
		disk.ID, disk.ProjectID, disk.Name, disk.Repositories = cur.ID, cur.ProjectID, cur.Name, cur.Repositories
		if len(cur.Layout.Sessions) > 0 || pg.ActiveSessionUIKey == pg.sessionKeyForRepoSessionLocked(cur, "") {
			disk.Layout = cur.Layout
		}
		*cur = *disk
		return true
	}
	return false
}

// fetchCatalogMetadataRPCs loads real agents, runtimes, issues, and notes for session controls & @context.
func (pg *Page) fetchCatalogMetadataRPCs(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}

	{
		ctx, cancel := serverCallTimeout()
		var agents []protocol.Agent
		var err error
		if s.Store != nil && s.Store.Catalog != nil {
			agents, err = s.Store.Catalog.LoadAgents(ctx)
		} else {
			agents, err = shell.CallServer[[]protocol.Agent](ctx, s, protocol.EndpointAgentList, nil)
		}
		cancel()
		if err == nil {
			pg.mu.Lock()
			pg.Agents = agents
			pg.mu.Unlock()
		}
	}

	{
		ctx, cancel := serverCallTimeout()
		var runtimes []protocol.RuntimeInfo
		var err error
		if s.Store != nil && s.Store.Catalog != nil {
			runtimes, err = s.Store.Catalog.LoadRuntimes(ctx)
		} else {
			runtimes, err = shell.CallServer[[]protocol.RuntimeInfo](ctx, s, protocol.EndpointRuntimeList, nil)
		}
		cancel()
		if err == nil && len(runtimes) > 0 {
			pg.mu.Lock()
			pg.applyRuntimesLocked(runtimes)
			pg.mu.Unlock()
		}
	}

	{
		ctx, cancel := serverCallTimeout()
		issues, err := shell.CallServer[[]protocol.Issue](ctx, s, protocol.EndpointIssueList, protocol.IssueFilter{})
		cancel()
		if err == nil {
			pg.mu.Lock()
			pg.RepoIssues = issues
			pg.mu.Unlock()
		}
	}

	{
		ctx, cancel := serverCallTimeout()
		var notes []protocol.Note
		var err error
		if s.Store != nil && s.Store.Catalog != nil {
			notes, err = s.Store.Catalog.LoadNotes(ctx)
		} else {
			notes, err = shell.CallServer[[]protocol.Note](ctx, s, protocol.EndpointNoteList, protocol.NoteListRequest{})
		}
		cancel()
		if err == nil {
			pg.mu.Lock()
			pg.RepoNotes = notes
			pg.mu.Unlock()
		}
	}
}

func (pg *Page) applyRuntimesLocked(runtimes []protocol.RuntimeInfo) {
	pg.Runtimes = mergeRuntimeCatalog(pg.Runtimes, runtimes)
	runtimes = pg.Runtimes
	prevRT := pg.ActiveRuntime
	rtID, defModel := PickPreferredRuntime(runtimes, pg.ActiveRuntime, pg.UserPickedRuntime)
	if rtID != "" {
		pg.ActiveRuntime = rtID
		if !pg.UserPickedRuntime && (pg.ActivePermissionMode == "" || pg.ActivePermissionMode == defaultPermissionModeForRuntime(prevRT)) {
			pg.ActivePermissionMode = defaultPermissionModeForRuntime(rtID)
		}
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
	if !force && (RuntimeHasModel(pg.Runtimes, pg.ActiveRuntime, pg.ActiveModel) || sessSeq == pg.LastRuntimeSyncSeq) {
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
		ctx, cancel := serverCallTimeout()
		var runtimes []protocol.RuntimeInfo
		var err error
		if s.Store != nil && s.Store.Catalog != nil {
			runtimes, err = s.Store.Catalog.RefreshRuntimes(ctx)
		} else {
			runtimes, err = shell.CallServer[[]protocol.RuntimeInfo](ctx, s, protocol.EndpointRuntimeList, nil)
		}
		cancel()
		if err != nil || len(runtimes) == 0 {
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
	sessionsSlice := s.Bridge.Sessions()
	sessions := sessionsSlice.Sessions
	projects := sessionsSlice.Projects

	key := buildBridgeReposSyncKey(projects, sessions, board.RepoHealth)
	if pg.SyncedRepoKeys == key {
		return nil
	}
	pg.SyncedRepoKeys = key

	reconcileArchivedBridgeSessionsLocked(pg, sessions)
	idx := indexRepoEntries(pg.Repos)
	projectBridgeProjectsLocked(pg, projects, sessions, &idx)
	recordAndPruneClosedBridgeSessionsLocked(pg, sessions)
	if mergeBridgeSessionsLocked(pg, sessions, &idx) {
		pg.markProjectsPersistDirtyLocked()
	}

	if pg.ActiveRepoID == "" && len(pg.Repos) > 0 {
		pg.ActiveRepoID = pg.Repos[0].ID
	}
	if active := pg.activeRepoLocked(); active != nil && !platform.IsAppRunning() {
		return pg.syncActiveRepoSelectionLocked(active)
	}
	return nil
}

func buildBridgeReposSyncKey(projects []protocol.Project, sessions []protocol.SessionView, repoHealth []protocol.RepoHealth) string {
	var b strings.Builder
	for _, proj := range projects {
		b.WriteString(proj.Id)
		b.WriteByte('\x1f')
		b.WriteString(proj.Name)
		b.WriteByte('\x1f')
		for _, r := range proj.Repositories {
			b.WriteString(r)
			b.WriteByte(';')
		}
		b.WriteByte('|')
	}
	for _, sess := range sessions {
		b.WriteString(string(sess.Id))
		b.WriteByte('\x1f')
		b.WriteString(sess.Name)
		b.WriteByte('\x1f')
		b.WriteString(sess.Runtime)
		b.WriteByte('\x1f')
		b.WriteString(string(sess.Phase.Tag))
		b.WriteByte('\x1f')
		if sess.ProjectId != nil {
			b.WriteString(*sess.ProjectId)
		}
		b.WriteByte('\x1f')
		if sess.Cwd != nil {
			b.WriteString(*sess.Cwd)
		}
		b.WriteByte('\x1f')
		if sess.Archived != nil {
			b.WriteString(strconv.FormatInt(*sess.Archived, 10))
		}
		b.WriteByte(',')
	}
	for _, rh := range repoHealth {
		b.WriteString(rh.Repo)
		b.WriteByte('|')
	}
	return b.String()
}

type repoEntryIndex struct {
	byPath      map[string]*RepoEntry
	byProjectID map[protocol.ProjectId]*RepoEntry
	byName      map[string]*RepoEntry
}

func indexRepoEntries(repos []*RepoEntry) repoEntryIndex {
	idx := repoEntryIndex{
		byPath:      make(map[string]*RepoEntry, len(repos)),
		byProjectID: make(map[protocol.ProjectId]*RepoEntry, len(repos)),
		byName:      make(map[string]*RepoEntry, len(repos)),
	}
	for _, r := range repos {
		if r.Path != "" {
			idx.byPath[filepath.Clean(r.Path)] = r
		}
		if r.ProjectID != "" {
			idx.byProjectID[r.ProjectID] = r
		}
		if r.Name != "" {
			idx.byName[r.Name] = r
		}
	}
	return idx
}

func projectBridgeProjectsLocked(pg *Page, projects []protocol.Project, sessions []protocol.SessionView, idx *repoEntryIndex) {
	// Project logical Projects from SessionsSlice onto workspace entries (including 0-repository Projects).
	for _, proj := range projects {
		if proj.Archived {
			continue
		}
		if cur, ok := idx.byProjectID[proj.Id]; ok {
			cur.Name = proj.Name
			cur.Repositories = append([]string(nil), proj.Repositories...)
			continue
		}
		if matched := matchRepoEntryForProject(proj, idx.byName); matched != nil {
			matched.ProjectID = proj.Id
			matched.Name = proj.Name
			matched.Repositories = append([]string(nil), proj.Repositories...)
			idx.byProjectID[proj.Id] = matched
			continue
		}
		// Pure logical Project with 0 attached Repositories (zero disk/git I/O).
		entry := BuildLogicalProjectEntry(proj, sessions)
		pg.Repos = append(pg.Repos, entry)
		idx.byProjectID[proj.Id] = entry
		idx.byName[proj.Name] = entry
		pg.ExpandedRepos[entry.ID] = len(pg.Repos) == 1
	}
}

func matchRepoEntryForProject(proj protocol.Project, byName map[string]*RepoEntry) *RepoEntry {
	if proj.DefaultRepository != nil && *proj.DefaultRepository != "" {
		if cand := byName[*proj.DefaultRepository]; cand != nil {
			return cand
		}
	}
	for _, rName := range proj.Repositories {
		if cand, ok := byName[rName]; ok {
			return cand
		}
	}
	return nil
}

func (pg *Page) isSessionArchivedLocked(sess protocol.SessionView) bool {
	if pg.optimisticArchived != nil {
		if want, ok := pg.optimisticArchived[string(sess.Id)]; ok {
			return want
		}
	}
	return sess.Archived != nil
}

func reconcileArchivedBridgeSessionsLocked(pg *Page, sessions []protocol.SessionView) {
	if len(pg.optimisticArchived) == 0 && pg.viewingArchivedSessionID == "" {
		return
	}
	for _, sess := range sessions {
		sid := string(sess.Id)
		if sid == "" {
			continue
		}
		isArchived := sess.Archived != nil
		if want, ok := pg.optimisticArchived[sid]; ok && want == isArchived {
			delete(pg.optimisticArchived, sid)
		}
		if pg.viewingArchivedSessionID == sid && !isArchived {
			pg.viewingArchivedSessionID = ""
		}
	}
}

func recordAndPruneClosedBridgeSessionsLocked(pg *Page, sessions []protocol.SessionView) {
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
		if sess.Phase.Tag != protocol.PhaseKindClosed && (!pg.isSessionArchivedLocked(sess) || sid == pg.viewingArchivedSessionID) {
			liveIDs[sid] = true
		}
	}
	// Prune sessions closed or archived on the backend so they do not linger in active workspace tabs.
	for _, r := range pg.Repos {
		pruneClosedRepoSessionsLocked(pg, r, liveIDs)
	}
}

func pruneClosedRepoSessionsLocked(pg *Page, r *RepoEntry, liveIDs map[string]bool) {
	for i := len(r.Layout.Sessions) - 1; i >= 0; i-- {
		sid := r.Layout.Sessions[i].SessionID()
		if sid == "" || !pg.knownBridgeSessions[sid] || liveIDs[sid] {
			continue
		}
		r.Layout.CloseSession(sid)
		if pg.SessionUI == nil {
			continue
		}
		sessKey := SessionKey(sid)
		if ui := pg.SessionUI[sessKey]; ui != nil {
			for _, rt := range ui.RightTerminals {
				pg.closePTYLocked(rt.TermID)
			}
		}
		delete(pg.SessionUI, sessKey)
	}
}

func mergeBridgeSessionsLocked(pg *Page, sessions []protocol.SessionView, idx *repoEntryIndex) bool {
	// Merge live Bridge sessions: first attach by logical ProjectId (supports zero-repository sessions),
	// then fall back to matching real disk CWD for legacy workspace sessions.
	layoutDirty := false
	for _, sess := range sessions {
		if mergeOneBridgeSessionLocked(pg, sess, sessions, idx) {
			layoutDirty = true
		}
	}
	return layoutDirty
}

func mergeOneBridgeSessionLocked(pg *Page, sess protocol.SessionView, allSessions []protocol.SessionView, idx *repoEntryIndex) bool {
	if sess.Phase.Tag == protocol.PhaseKindClosed || (pg.isSessionArchivedLocked(sess) && string(sess.Id) != pg.viewingArchivedSessionID) {
		return false
	}
	if sess.ProjectId != nil && *sess.ProjectId != "" {
		if entry, ok := idx.byProjectID[*sess.ProjectId]; ok {
			return attachSessionToRepoLayout(entry, sess)
		}
	}
	if sess.Cwd == nil || strings.TrimSpace(*sess.Cwd) == "" {
		return false
	}
	cwd := filepath.Clean(strings.TrimSpace(*sess.Cwd))
	if !platform.IsAppRunning() {
		if info, err := os.Stat(cwd); err != nil || !info.IsDir() {
			return false
		}
	}
	if entry, ok := idx.byPath[cwd]; ok {
		return attachSessionToRepoLayout(entry, sess)
	}
	entry := BuildRepoEntry(filepath.Base(cwd), cwd, nil, allSessions)
	pg.applySavedLayoutLocked(entry, allSessions)
	if pg.attachRepositoryLocked(entry) {
		return false
	}
	pg.Repos = append(pg.Repos, entry)
	idx.byPath[cwd] = entry
	pg.ExpandedRepos[entry.ID] = len(pg.Repos) == 1
	if pg.savedActiveRepoPath != "" && filepath.Clean(entry.Path) == pg.savedActiveRepoPath {
		pg.ActiveRepoID = entry.ID
		pg.ExpandedRepos[entry.ID] = true
	}
	return true
}

// BuildLogicalProjectEntry constructs a pure logical Project entry (0 attached Repositories,
// zero disk/Git I/O) and attaches any live Sessions belonging to proj.Id.
func BuildLogicalProjectEntry(proj protocol.Project, sessions []protocol.SessionView) *RepoEntry {
	entry := &RepoEntry{
		ID:           "project-" + sanitizeProjectSlug(proj.Id),
		ProjectID:    proj.Id,
		Name:         proj.Name,
		Repositories: append([]string(nil), proj.Repositories...),
		IsLogical:    len(proj.Repositories) == 0,
		GitLoaded:    len(proj.Repositories) == 0,
		TreeLoaded:   len(proj.Repositories) == 0,
		Layout:       workspace.NewLayout(),
	}
	for _, sess := range sessions {
		if sess.Phase.Tag == protocol.PhaseKindClosed || sess.Archived != nil {
			continue
		}
		if sess.ProjectId != nil && *sess.ProjectId == proj.Id {
			attachSessionToRepoLayout(entry, sess)
		}
	}
	return entry
}

// createLogicalProject creates a new pure logical Project (0 Repositories required) via project.create.
func (pg *Page) createLogicalProject(s *shell.Shell, rawName string) {
	name := strings.TrimSpace(rawName)
	if name == "" {
		pg.mu.Lock()
		pg.MountError = locales.ProjectsNameRequired()
		pg.mu.Unlock()
		pg.bumpDomains(s, DomainNav)
		return
	}
	var created protocol.Project
	if s != nil && s.Bridge != nil {
		ctx, cancel := serverCallTimeout()
		defer cancel()
		var err error
		created, err = shell.CallServer[protocol.Project](ctx, s, protocol.EndpointProjectCreate, protocol.ProjectCreateInput{Name: name})
		if err != nil {
			pg.mu.Lock()
			pg.MountError = err.Error()
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainNav)
			return
		}
	}
	if created.Id == "" {
		created = protocol.Project{
			Id:   "proj_" + sanitizeProjectSlug(name),
			Name: name,
		}
	}

	pg.mu.Lock()
	var target *RepoEntry
	for _, r := range pg.Repos {
		if r.ProjectID == created.Id {
			target = r
			break
		}
	}
	if target == nil {
		target = BuildLogicalProjectEntry(created, nil)
		pg.Repos = append(pg.Repos, target)
	}
	pg.ActiveRepoID = target.ID
	pg.ExpandedRepos[target.ID] = true
	pg.MountError = ""
	pg.mu.Unlock()

	if pg.NewProjectNameInput != nil {
		pg.NewProjectNameInput.Set("")
	}
	if pg.MountOpenSig != nil {
		pg.MountOpenSig.Set(false)
	}
	pg.bumpDomains(s, DomainNav|DomainFeed|DomainRightHub)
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
		if IsDSHRuntime(trimmed) {
			return "DeepSeek Harness"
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
		if IsDSHRuntime(rt) {
			return "DeepSeek Harness"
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
	entry.Layout = savedL.Clone()
	for _, sess := range sessions {
		if sess.Archived != nil {
			continue
		}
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
	if existing := entry.Layout.SessionPtr(sid); existing != nil {
		changed := false
		if existing.Title == nil || *existing.Title != title {
			tCopy := title
			existing.Title = &tCopy
			changed = true
		}
		if rt != "" && existing.Runtime != rt {
			existing.Runtime = rt
			changed = true
		}
		if cwd != "" && existing.Dir != cwd {
			existing.Dir = cwd
			changed = true
		}
		return changed
	}
	var prevSID string
	if cur := entry.Layout.ActiveSessionPtr(); cur != nil && cur.SessionID() != "" {
		prevSID = cur.SessionID()
	}
	tCopy := title
	entry.Layout.OpenChatSession(sid, rt, cwd, &tCopy)
	for i := len(entry.Layout.Sessions) - 1; i >= 0; i-- {
		if entry.Layout.Sessions[i].SessionID() == "" {
			entry.Layout.CloseSession(entry.Layout.Sessions[i].Key())
		}
	}
	if prevSID != "" {
		entry.Layout.Activate(prevSID)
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
		if sess.Phase.Tag == protocol.PhaseKindClosed || sess.Archived != nil {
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
