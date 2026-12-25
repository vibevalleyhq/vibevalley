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
	"time"

	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/state"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/git"
)

func (pg *Page) scheduleBootstrap(s *state.App) {
	if s == nil || s.Bridge == nil {
		return
	}
	if pg.RPCBootstrapped {
		if len(pg.Repos) == 0 && s.IsLiveUI() {
			pg.refreshRepos(s)
		}
		return
	}
	pg.RPCBootstrapped = true

	if !s.IsLiveUI() {
		pg.loadPersistedProjectsState(context.Background(), s)
		pg.fetchRepoListRPC(s)
		pg.fetchCatalogMetadataRPCs(s)
		return
	}

	store, needPersist := pg.preparePersistLoad(s)
	s.Tasks().Go("projects-bootstrap", func(ctx context.Context) {
		var loaded persistedLoadResult
		var openedStore workspace.Persistence
		if needPersist {
			if store == nil {
				openedStore = openDefaultPersistenceStore()
				store = openedStore
			}
			if store != nil {
				loaded = readPersistedProjectsState(ctx, store)
			}
		}
		summaries, repoErr := fetchRepoSummariesRPC(s)
		pg.onMain(s, func() {
			if openedStore != nil {
				pg.installOwnedPersistenceStore(openedStore)
			}
			if needPersist && loaded.valid {
				pg.applyLoadedPersistedState(s, loaded)
			}
			if repoErr == nil {
				pg.applyRepoSummaries(s, summaries)
			}
			pg.focusWorkspaceRepo(s, pg.activeRepoLocked())
			pg.bumpDomains(s, DomainAll)
		})

		meta := fetchCatalogMetadataOffThread(s)
		pg.onMain(s, func() {
			pg.applyCatalogMetadata(meta)
			pg.bumpDomains(s, DomainAll)
		})
	})
}

func fetchRepoSummariesRPC(s *state.App) ([]protocol.RepoSummary, error) {
	if s == nil || s.Bridge == nil {
		return nil, nil
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	return s.Bridge.Call(ctx, protocol.OpRepoList, protocol.NoInput{})
}

// fetchRepoListRPC loads real local repositories from the server via repo.list.
func (pg *Page) fetchRepoListRPC(s *state.App) {
	summaries, err := fetchRepoSummariesRPC(s)
	if err != nil {
		return
	}
	pg.applyRepoSummaries(s, summaries)
}

func (pg *Page) applyRepoSummaries(s *state.App, summaries []protocol.RepoSummary) {
	sessions := sessionsSliceOf(s).Sessions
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
		entry := buildRepoEntry(sum.Name, sum.Path, sum.Branch, sessions, s != nil && s.IsLiveUI())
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
					pg.flushActiveSignalsLocked()
				}
			}
		}
		pendingDiff = pg.syncActiveRepoSelectionLocked(s, active)
	}
	if hasInitialRestore {
		pg.applyRestoredSessionSignals(nextDraft, nextFile)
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

type catalogMetadataBatch struct {
	agents      []protocol.Agent
	hasAgents   bool
	runtimes    []protocol.RuntimeInfo
	hasRuntimes bool
	issues      []protocol.Issue
	hasIssues   bool
	notes       []protocol.Note
	hasNotes    bool
}

func fetchCatalogMetadataOffThread(s *state.App) catalogMetadataBatch {
	var out catalogMetadataBatch
	if s == nil || s.Bridge == nil {
		return out
	}
	{
		ctx, cancel := rpcTimeoutCtx()
		agents, err := s.Bridge.Call(ctx, protocol.OpAgentList, protocol.NoInput{})
		cancel()
		if err == nil {
			out.agents = agents
			out.hasAgents = true
		}
	}
	{
		ctx, cancel := rpcTimeoutCtx()
		runtimes, err := s.Bridge.Call(ctx, protocol.OpRuntimeList, protocol.NoInput{})
		cancel()
		if err == nil && len(runtimes) > 0 {
			out.runtimes = runtimes
			out.hasRuntimes = true
		}
	}
	{
		ctx, cancel := rpcTimeoutCtx()
		issues, err := s.Bridge.Call(ctx, protocol.OpIssueList, protocol.IssueFilter{})
		cancel()
		if err == nil {
			out.issues = issues
			out.hasIssues = true
		}
	}
	{
		ctx, cancel := rpcTimeoutCtx()
		notes, err := s.Bridge.Call(ctx, protocol.OpNoteList, protocol.NoteListRequest{})
		cancel()
		if err == nil {
			out.notes = notes
			out.hasNotes = true
		}
	}
	return out
}

func (pg *Page) applyCatalogMetadata(m catalogMetadataBatch) {
	if m.hasAgents {
		pg.Agents = m.agents
	}
	if m.hasRuntimes {
		pg.applyRuntimesLocked(m.runtimes)
	}
	if m.hasIssues {
		pg.RepoIssues = m.issues
	}
	if m.hasNotes {
		pg.RepoNotes = m.notes
	}
}

// fetchCatalogMetadataRPCs loads real agents, runtimes, issues, and notes for session controls & @context.
func (pg *Page) fetchCatalogMetadataRPCs(s *state.App) {
	pg.applyCatalogMetadata(fetchCatalogMetadataOffThread(s))
}

func (pg *Page) reloadRuntimesRPC(s *state.App) {
	if s == nil || s.Bridge == nil {
		return
	}
	if !s.IsLiveUI() {
		s.CallOp("projects-runtimes-reload", 2*time.Second, protocol.OpRuntimeList, protocol.NoInput{}, func(runtimes []protocol.RuntimeInfo, err error) {
			if err == nil && len(runtimes) > 0 {
				pg.applyRuntimesLocked(runtimes)
				pg.bumpDomains(s, DomainComposer)
			}
		})
		return
	}
	pg.scheduleRuntimesSync(s, true)
}

func (pg *Page) reloadAgentsRPC(s *state.App) {
	if s == nil || s.Bridge == nil {
		return
	}
	s.CallOp("projects-agents-sync", 2*time.Second, protocol.OpAgentList, protocol.NoInput{}, func(agents []protocol.Agent, err error) {
		if err != nil {
			return
		}
		pg.Agents = agents
		pg.bumpDomains(s, DomainComposer)
	})
}

func (pg *Page) applyRuntimesLocked(runtimes []protocol.RuntimeInfo) {
	pg.Runtimes = mergeRuntimeCatalog(pg.Runtimes, runtimes)
	runtimes = pg.Runtimes
	ui := pg.activeUI()
	prevRT := ui.ActiveRuntime
	rtID, defModel := PickPreferredRuntime(runtimes, ui.ActiveRuntime, ui.UserPickedRuntime)
	if rtID != "" {
		ui.ActiveRuntime = rtID
		if !ui.UserPickedRuntime && (ui.ActivePermissionMode == "" || ui.ActivePermissionMode == defaultPermissionModeForRuntime(prevRT)) {
			ui.ActivePermissionMode = defaultPermissionModeForRuntime(rtID)
		}
	}
	if defModel != "" && (ui.ActiveModel == "" || (!ui.UserPickedRuntime && !runtimeHasModel(runtimes, ui.ActiveRuntime, ui.ActiveModel))) {
		ui.ActiveModel = defModel
	}
}

// scheduleRuntimesSync asynchronously refreshes runtime.list when server background probing
// completes (signaled by SessionsSlice.Seq advancing) or when the model picker opens before models arrive.
func (pg *Page) scheduleRuntimesSync(s *state.App, force bool) {
	if s == nil || s.Bridge == nil || !s.IsLiveUI() {
		return
	}
	sessSeq := sessionsSliceOf(s).Seq
	if pg.RuntimesRefreshing {
		return
	}
	ui := pg.activeUI()
	if !force && (runtimeHasModel(pg.Runtimes, ui.ActiveRuntime, ui.ActiveModel) || sessSeq == pg.LastRuntimeSyncSeq) {
		return
	}
	pg.RuntimesRefreshing = true
	pg.LastRuntimeSyncSeq = sessSeq
	s.CallOp("projects-runtimes-sync", 2*time.Second, protocol.OpRuntimeList, protocol.NoInput{}, func(runtimes []protocol.RuntimeInfo, err error) {
		pg.RuntimesRefreshing = false
		if err != nil || len(runtimes) == 0 {
			return
		}
		pg.applyRuntimesLocked(runtimes)
		pg.bumpDomains(s, DomainAll)
	})
}

func (pg *Page) syncReposFromBridgeLocked(s *state.App) *pendingDiffLoad {
	board := boardSliceOf(s)
	sessionsSlice := sessionsSliceOf(s)
	sessions := sessionsSlice.Sessions
	projects := sessionsSlice.Projects

	var keyBuilder strings.Builder
	for _, proj := range projects {
		keyBuilder.WriteString(proj.Id)
		keyBuilder.WriteByte('\x1f')
		keyBuilder.WriteString(proj.Name)
		keyBuilder.WriteByte('\x1f')
		for _, r := range proj.Repositories {
			keyBuilder.WriteString(r)
			keyBuilder.WriteByte(';')
		}
		keyBuilder.WriteByte('|')
	}
	for _, sess := range sessions {
		keyBuilder.WriteString(string(sess.Id))
		keyBuilder.WriteByte('\x1f')
		keyBuilder.WriteString(sess.Name)
		keyBuilder.WriteByte('\x1f')
		keyBuilder.WriteString(sess.Runtime)
		keyBuilder.WriteByte('\x1f')
		keyBuilder.WriteString(string(sess.Phase.Tag))
		keyBuilder.WriteByte('\x1f')
		if sess.ProjectId != nil {
			keyBuilder.WriteString(*sess.ProjectId)
		}
		keyBuilder.WriteByte('\x1f')
		if sess.Cwd != nil {
			keyBuilder.WriteString(*sess.Cwd)
		}
		keyBuilder.WriteByte('\x1f')
		if sess.Archived != nil {
			keyBuilder.WriteString(strconv.FormatInt(*sess.Archived, 10))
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

	pg.reconcileArchivedBridgeSessionsLocked(sessions)
	existingByPath := make(map[string]*RepoEntry, len(pg.Repos))
	existingByProjectID := make(map[protocol.ProjectId]*RepoEntry, len(pg.Repos))
	existingByName := make(map[string]*RepoEntry, len(pg.Repos))
	for _, r := range pg.Repos {
		if r.Path != "" {
			existingByPath[filepath.Clean(r.Path)] = r
		}
		if r.ProjectID != "" {
			existingByProjectID[r.ProjectID] = r
		}
		if r.Name != "" {
			existingByName[r.Name] = r
		}
	}

	// Project logical Projects from SessionsSlice onto workspace entries (including 0-repository Projects).
	for _, proj := range projects {
		if proj.Archived {
			continue
		}
		if cur, ok := existingByProjectID[proj.Id]; ok {
			cur.Name = proj.Name
			cur.Repositories = append([]string(nil), proj.Repositories...)
			continue
		}
		// Match an existing repository-backed entry by DefaultRepository or first attached Repository.
		var matched *RepoEntry
		if proj.DefaultRepository != nil && *proj.DefaultRepository != "" {
			matched = existingByName[*proj.DefaultRepository]
		}
		if matched == nil {
			for _, rName := range proj.Repositories {
				if cand, ok := existingByName[rName]; ok {
					matched = cand
					break
				}
			}
		}
		if matched != nil {
			matched.ProjectID = proj.Id
			matched.Name = proj.Name
			matched.Repositories = append([]string(nil), proj.Repositories...)
			existingByProjectID[proj.Id] = matched
			continue
		}
		// Pure logical Project with 0 attached Repositories (zero disk/git I/O).
		entry := buildLogicalProjectEntry(proj, sessions)
		pg.Repos = append(pg.Repos, entry)
		existingByProjectID[proj.Id] = entry
		existingByName[proj.Name] = entry
		pg.ExpandedRepos[entry.ID] = len(pg.Repos) == 1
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
		if sess.Phase.Tag != protocol.PhaseKindClosed && (!pg.isSessionArchivedLocked(sess) || sid == pg.viewingArchivedSessionID) {
			liveIDs[sid] = true
		}
	}

	// Prune sessions closed or archived on the backend so they do not linger in active workspace tabs.
	for _, r := range pg.Repos {
		for i := len(r.Layout.Sessions) - 1; i >= 0; i-- {
			sw := r.Layout.Sessions[i]
			sid := sw.SessionID()
			if sid != "" && pg.knownBridgeSessions[sid] && !liveIDs[sid] {
				r.Layout.CloseSession(sid)
				if pg.SessionUI != nil {
					sessKey := intSessionKey(sid)
					if ui := pg.SessionUI[sessKey]; ui != nil {
						for _, rt := range ui.RightTerminals {
							pg.closePTYLocked(rt.TermID)
						}
					}
					delete(pg.SessionUI, sessKey)
				}
			}
		}
	}

	// Merge live Bridge sessions: first attach by logical ProjectId (supports zero-repository sessions),
	// then fall back to matching real disk CWD for legacy workspace sessions.
	layoutDirty := false
	for _, sess := range sessions {
		if sess.Phase.Tag == protocol.PhaseKindClosed || (pg.isSessionArchivedLocked(sess) && string(sess.Id) != pg.viewingArchivedSessionID) {
			continue
		}
		if sess.ProjectId != nil && *sess.ProjectId != "" {
			if entry, ok := existingByProjectID[*sess.ProjectId]; ok {
				if attachSessionToRepoLayout(entry, sess) {
					layoutDirty = true
				}
				continue
			}
		}
		if sess.Cwd == nil || strings.TrimSpace(*sess.Cwd) == "" {
			continue
		}
		cwd := filepath.Clean(strings.TrimSpace(*sess.Cwd))
		if s == nil || !s.IsLiveUI() {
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
		entry := buildRepoEntry(filepath.Base(cwd), cwd, nil, sessions, s != nil && s.IsLiveUI())
		pg.applySavedLayoutLocked(entry, sessions)
		if pg.attachRepositoryLocked(entry) {
			continue
		}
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
		if s == nil || !s.IsLiveUI() {
			return pg.syncActiveRepoSelectionLocked(s, active)
		}
	}
	return nil
}

// BuildLogicalProjectEntry constructs a pure logical Project entry (0 attached Repositories,
// zero disk/Git I/O) and attaches any live Sessions belonging to proj.Id.
func buildLogicalProjectEntry(proj protocol.Project, sessions []protocol.SessionView) *RepoEntry {
	var diskStatus state.AsyncStatus
	if len(proj.Repositories) == 0 {
		diskStatus.Succeed("")
	}
	entry := &RepoEntry{
		ID:           "project-" + sanitizeProjectSlug(proj.Id),
		ProjectID:    proj.Id,
		Name:         proj.Name,
		Repositories: append([]string(nil), proj.Repositories...),
		IsLogical:    len(proj.Repositories) == 0,
		DiskStatus:   diskStatus,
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
func (pg *Page) createLogicalProject(s *state.App, rawName string) {
	name := strings.TrimSpace(rawName)
	if name == "" {
		pg.MountError = locales.ProjectsNameRequired()
		pg.bumpDomains(s, DomainNav)
		return
	}
	var created protocol.Project
	if s != nil && s.Bridge != nil {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		var err error
		created, err = s.Bridge.Call(ctx, protocol.OpProjectCreate, protocol.ProjectCreateInput{Name: name})
		if err != nil {
			pg.MountError = err.Error()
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

	var target *RepoEntry
	for _, r := range pg.Repos {
		if r.ProjectID == created.Id {
			target = r
			break
		}
	}
	if target == nil {
		target = buildLogicalProjectEntry(created, nil)
		pg.Repos = append(pg.Repos, target)
	}
	pg.ActiveRepoID = target.ID
	pg.ExpandedRepos[target.ID] = true
	pg.MountError = ""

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
		if isPiRuntime(trimmed) {
			return "Pi"
		}
		if isDSHRuntime(trimmed) {
			return "DeepSeek Harness"
		}
		return trimmed
	}
	if rt := strings.TrimSpace(sess.Runtime); rt != "" {
		if strings.EqualFold(rt, "antigravity") || strings.EqualFold(rt, "agy") {
			return "Antigravity"
		}
		if isPiRuntime(rt) {
			return "Pi"
		}
		if isDSHRuntime(rt) {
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
func buildRepoEntryImpl(name, repoPath string, branchHint *string, sessions []protocol.SessionView) *RepoEntry {
	return buildRepoEntry(name, repoPath, branchHint, sessions, false)
}

func buildRepoEntry(name, repoPath string, branchHint *string, sessions []protocol.SessionView, deferDisk bool) *RepoEntry {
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
	if deferDisk {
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

	gitSnap := git.Open(clean).Inspect()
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
	}
	entry.Tree, entry.TreeLoadedDirs = scanRealRepoFileTree(clean, nil)
	entry.DiskStatus.Succeed("")
	return entry
}
