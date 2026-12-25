package projects

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/git"
	"vibevalley.dev/vibevalley/pkg/vfs"
)

type repoDiskSnapshot struct {
	Dir        string
	Git        git.Snapshot
	Tree       []design.TreeItemNode
	LoadedDirs map[string]bool
}

func repoTargetDirLocked(repo *RepoEntry) string {
	if repo == nil {
		return ""
	}
	if wt := strings.TrimSpace(repo.ActiveWorktree); wt != "" {
		return wt
	}
	return strings.TrimSpace(repo.Path)
}

func (pg *Page) ensureRepoServiceLocked(s *state.App) *workspace.RepoWatchService[repoDiskSnapshot] {
	if s != nil {
		pg.repoSvcShell = s
		pg.repoSvcShellAtom.Store(s)
	}
	if pg.repoSvc != nil {
		return pg.repoSvc
	}
	pg.repoSvc = workspace.NewRepoWatchService(workspace.RepoWatchOptions[repoDiskSnapshot]{
		SyncMode: s == nil || !s.IsLiveUI(),
		Inspect: func(_ context.Context, canonicalDir string) repoDiskSnapshot {
			return pg.inspectWorkspaceDir(canonicalDir)
		},
		OnUpdate: func(canonicalDir string, snap repoDiskSnapshot) {
			pg.applyRepoDiskSnapshot(canonicalDir, snap)
		},
	})
	return pg.repoSvc
}

func (pg *Page) inspectWorkspaceDir(canonicalDir string) repoDiskSnapshot {
	gitSnap := git.Open(canonicalDir).Inspect()
	var expanded map[string]bool
	if raw, ok := pg.expandedDirsByDir.Load(canonicalDir); ok {
		if dirs, ok := raw.([]string); ok && len(dirs) > 0 {
			expanded = make(map[string]bool, len(dirs))
			for _, d := range dirs {
				expanded[d] = true
			}
		}
	}
	tree, loadedDirs := scanRealRepoFileTree(canonicalDir, expanded)
	return repoDiskSnapshot{
		Dir:        canonicalDir,
		Git:        gitSnap,
		Tree:       tree,
		LoadedDirs: loadedDirs,
	}
}

func (pg *Page) applyRepoDiskSnapshot(canonicalDir string, snap repoDiskSnapshot) {
	sh := pg.repoSvcShellAtom.Load()
	apply := func() {
		tree := snap.Tree
		loadedDirs := snap.LoadedDirs
		var missing []string
		if active := pg.activeRepoLocked(); active != nil && workspace.CanonicalRepoDir(repoTargetDirLocked(active)) == canonicalDir {
			for dir, isExp := range pg.activeUI().ExpandedTreeDirs {
				if isExp && !loadedDirs[dir] {
					missing = append(missing, dir)
				}
			}
		}
		if len(missing) > 0 {
			tree, loadedDirs = hydrateTreeDirs(canonicalDir, tree, loadedDirs, missing)
		}
		var pendingDiff *pendingDiffLoad
		var matched bool
		for _, repo := range pg.Repos {
			if workspace.CanonicalRepoDir(repoTargetDirLocked(repo)) != canonicalDir {
				continue
			}
			matched = true
			applySnapshotToRepoLocked(repo, snap.Git, tree, loadedDirs)
			if repo.ID == pg.ActiveRepoID {
				pendingDiff = pg.syncActiveRepoSelectionLocked(sh, repo)
			}
		}
		if pendingDiff != nil {
			if sh == nil || !sh.IsLiveUI() {
				pg.applyPendingDiffLoad(pendingDiff)
			} else {
				pg.loadPendingDiffAsync(sh, pendingDiff)
			}
		}
		if matched && sh != nil {
			pg.wakeDomainsFromBackground(sh, DomainRightHub)
		}
	}
	pg.onMain(sh, apply)
}

func applySnapshotToRepoLocked(repo *RepoEntry, gitSnap git.Snapshot, tree []design.TreeItemNode, loadedDirs map[string]bool) {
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
	repo.DiskStatus.Succeed("")
}

// focusWorkspaceRepo activates the workspace-scoped RepoWatchService on repo's
// active directory (or clears focus for logical 0-repo projects). Switching
// sessions within the same repo/worktree hits the cached snapshot with zero re-scans.
func (pg *Page) focusWorkspaceRepo(s *state.App, repo *RepoEntry) {
	if pg == nil {
		return
	}
	targetDir := repoTargetDirLocked(repo)
	if targetDir == "" {
		if repo != nil {
			repo.IsGit = false
			repo.DiskStatus.Succeed("")
		}
		if pg.repoSvc != nil {
			pg.repoSvc.Focus("")
		}
		return
	}
	pg.syncExpandedDirsCacheForRepo(repo)
	svc := pg.ensureRepoServiceLocked(s)

	snap, hit := svc.Focus(targetDir)
	if !hit {
		return
	}
	canonical := workspace.CanonicalRepoDir(targetDir)
	var pendingDiff *pendingDiffLoad
	if repo != nil && workspace.CanonicalRepoDir(repoTargetDirLocked(repo)) == canonical && !repo.DiskReady() {
		applySnapshotToRepoLocked(repo, snap.Git, snap.Tree, snap.LoadedDirs)
		if repo.ID == pg.ActiveRepoID {
			pendingDiff = pg.syncActiveRepoSelectionLocked(s, repo)
		}
	}
	pg.applyPendingDiffLoad(pendingDiff)
}

// RefreshFocusedWorkspace triggers a single-flight refresh of the currently focused
// workspace directory (e.g. when the desktop window regains focus).
func (pg *Page) RefreshFocusedWorkspace() {
	if pg == nil || pg.repoSvc == nil {
		return
	}
	pg.repoSvc.RefreshFocused()
}

// FocusedRepoDir returns the canonical directory currently watched by RepoWatchService.
func (pg *Page) FocusedRepoDir() string {
	if pg == nil || pg.repoSvc == nil {
		return ""
	}
	return pg.repoSvc.FocusedDir()
}

func (pg *Page) refreshRepoDiskState(repo *RepoEntry) {
	if repo == nil {
		return
	}
	targetDir := repoTargetDirLocked(repo)
	if targetDir == "" {
		repo.IsGit = false
		repo.DiskStatus.Succeed("")
		return
	}
	pg.syncExpandedDirsCacheForRepo(repo)
	canonical := workspace.CanonicalRepoDir(targetDir)
	snap := pg.inspectWorkspaceDir(canonical)
	pg.applyRepoDiskSnapshot(canonical, snap)
	if !slices.Contains(pg.Repos, repo) {
		applySnapshotToRepoLocked(repo, snap.Git, snap.Tree, snap.LoadedDirs)
	}
}

type pendingDiffLoad struct {
	repoID string
	wt     string
	change GitChange
}

// gitFileDiffLoader is a package-private hook so tests can verify lock-free execution.
var gitFileDiffLoader = func(repoPath string, ch GitChange) (string, string) {
	return git.Open(repoPath).FileDiff(ch)
}

type gitTreeMark struct {
	code  string
	count int
}

// computeGitTreeStatus counts each path once even when it has both staged
// and unstaged edits. Ancestor counts include directories not yet expanded.
func computeGitTreeStatus(changes []GitChange) map[string]gitTreeMark {
	if len(changes) == 0 {
		return nil
	}
	marks := make(map[string]gitTreeMark, len(changes)*2)
	for _, ch := range changes {
		rel := filepath.ToSlash(filepath.Clean(ch.Path))
		if rel == "." || rel == "/" {
			continue
		}
		mark := marks[rel]
		seen := mark.code != ""
		if mark.code != "A" {
			mark.code = ch.Status
		}
		marks[rel] = mark
		if seen {
			continue
		}
		for dir := filepath.ToSlash(filepath.Dir(rel)); dir != "." && dir != "/"; {
			parent := marks[dir]
			parent.count++
			marks[dir] = parent
			next := filepath.ToSlash(filepath.Dir(dir))
			if next == dir {
				break
			}
			dir = next
		}
	}
	return marks
}

func (pg *Page) syncActiveRepoSelectionLocked(s *state.App, repo *RepoEntry) *pendingDiffLoad {
	if repo == nil {
		return nil
	}
	ui := pg.activeUI()
	// Keep selected diff synced to a real changed file.
	var found *GitChange
	for i := range repo.Changes {
		if repo.Changes[i].Path == ui.SelectedDiffPath && repo.Changes[i].Staged == ui.SelectedDiffStaged {
			found = &repo.Changes[i]
			break
		}
	}
	if found == nil && len(repo.Changes) > 0 {
		found = &repo.Changes[0]
		ui.SelectedDiffPath = found.Path
		ui.SelectedDiffStaged = found.Staged
	}
	if found != nil {
		if pg.activeRightTab() == RightTabChanges || s == nil || !s.IsLiveUI() {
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
	ui.SelectedDiffPath = ""
	ui.DiffOldText = ""
	ui.DiffNewText = ""
	return nil
}

// applyPendingDiffLoad runs loadRealGitFileDiff and commits the result only if the active repo
// & diff selection still match.
func (pg *Page) applyPendingDiffLoad(pending *pendingDiffLoad) {
	if pending == nil {
		return
	}
	oldText, newText := gitFileDiffLoader(pending.wt, pending.change)
	pg.commitPendingDiffLoad(pending, oldText, newText)
}

func (pg *Page) commitPendingDiffLoad(pending *pendingDiffLoad, oldText, newText string) {
	if pending == nil {
		return
	}
	ui := pg.activeUI()
	if pg.ActiveRepoID == pending.repoID &&
		ui.SelectedDiffPath == pending.change.Path &&
		ui.SelectedDiffStaged == pending.change.Staged {
		ui.DiffOldText = oldText
		ui.DiffNewText = newText
	}
}

func (pg *Page) loadPendingDiffAsync(s *state.App, pending *pendingDiffLoad) {
	if pending == nil {
		return
	}
	s.Tasks().Go("projects-diff-"+pending.change.Path, func(context.Context) {
		oldText, newText := gitFileDiffLoader(pending.wt, pending.change)
		pg.onMain(s, func() {
			pg.commitPendingDiffLoad(pending, oldText, newText)
			pg.bumpDomains(s, DomainRightHub)
		})
	})
}

func scanRealRepoFileTree(rootPath string, expandedDirs map[string]bool) ([]design.TreeItemNode, map[string]bool) {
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
func scanRepoDirChildren(repoRoot, relDir string) []design.TreeItemNode {
	entries, err := vfs.ListDir(repoRoot, relDir, false)
	if err != nil || len(entries) == 0 {
		return nil
	}
	out := make([]design.TreeItemNode, 0, len(entries))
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
		out = append(out, design.TreeItemNode{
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
	tree []design.TreeItemNode,
	loadedDirs map[string]bool,
	dirs []string,
) ([]design.TreeItemNode, map[string]bool) {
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
func setTreeNodeChildren(nodes []design.TreeItemNode, targetID string, children []design.TreeItemNode) ([]design.TreeItemNode, bool) {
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

func (pg *Page) toggleTreeDir(s *state.App, repo *RepoEntry, dirID string) {
	if repo == nil || dirID == "" {
		return
	}
	ui := pg.activeUI()
	if ui.ExpandedTreeDirs[dirID] {
		delete(ui.ExpandedTreeDirs, dirID)
		pg.syncExpandedDirsCacheForRepo(repo)
		pg.bump(s)
		return
	}
	ui.ExpandedTreeDirs[dirID] = true
	pg.syncExpandedDirsCacheForRepo(repo)
	needLoad := !repo.TreeLoadedDirs[dirID]
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}

	if needLoad && wt != "" {
		children := scanRepoDirChildren(wt, dirID)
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
	}
	pg.bump(s)
}

func (pg *Page) selectRepo(s *state.App, repo *RepoEntry) {
	if repo == nil {
		return
	}
	var sessionKey, sid, rt, cwd string
	pg.ExpandedRepos[repo.ID] = true
	pg.CommitNotice = ""
	pg.PRNotice = ""
	pg.BranchNotice = ""
	if sess := repo.Layout.ActiveSessionPtr(); sess != nil {
		sessionKey = sess.Key()
		sid = sess.SessionID()
		rt = sess.Runtime
		cwd = sess.CWD()
	}
	pg.activateSession(s, repo, sessionKey, sid, cwd, rt, true)
}

// An attached project may display its project name instead of its repository
// name. Pathless projects must still be able to acquire their first directory.
func (pg *Page) loadedMountTargetLocked(path, name string) (existing *RepoEntry, nameTaken bool) {
	dir := normalizeWorktreeComparePath(path)
	for _, repo := range pg.Repos {
		if repo.Path == "" {
			continue
		}
		if normalizeWorktreeComparePath(repo.Path) == dir {
			return repo, false
		}
		if (repo.ProjectID == "" && repo.Name == name) || slices.Contains(repo.Repositories, name) {
			nameTaken = true
		}
	}
	return nil, nameTaken
}

func (pg *Page) mountRepoPath(s *state.App, rawPath string) {
	clean := strings.TrimSpace(rawPath)
	if clean == "" {
		pg.MountError = locales.ProjectsPleaseEnterALocal()
		pg.bump(s)
		return
	}
	if strings.HasPrefix(clean, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			clean = filepath.Join(home, clean[2:])
		}
	}
	info, err := os.Stat(clean)
	if err != nil || !info.IsDir() {
		pg.MountError = locales.ProjectsDirectoryNotFound() + clean
		pg.bump(s)
		return
	}

	name := filepath.Base(clean)
	existing, nameTaken := pg.loadedMountTargetLocked(clean, name)
	if existing != nil {
		active := pg.ActiveRepoID == existing.ID
		pg.ExpandedRepos[existing.ID] = true
		pg.MountError = ""
		if !active {
			pg.selectRepo(s, existing)
		}
		pg.finishMount(s)
		return
	}
	if nameTaken {
		pg.MountError = locales.ProjectsRepoNameInUse()
		pg.bump(s)
		return
	}

	if s != nil && s.Bridge != nil {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.OpRepoValidate, protocol.NewRepo{Name: name}); err != nil {
			pg.MountError = err.Error()
			s.NotifyError(locales.ProjectsMountLocalRepo(), err)
			pg.bump(s)
			return
		}
		if _, err := s.Bridge.Call(ctx, protocol.OpRepoMount, protocol.MountRepo{Path: clean, Name: new(name)}); err != nil {
			pg.MountError = err.Error()
			s.NotifyError(locales.ProjectsMountLocalRepo(), err)
			pg.bump(s)
			return
		}
	}

	sessions := sessionsSliceOf(s).Sessions
	entry := buildRepoEntry(name, clean, nil, sessions, s != nil && s.IsLiveUI())
	if !pg.attachRepositoryLocked(entry) {
		pg.Repos = append(pg.Repos, entry)
	}
	pg.ActiveRepoID = entry.ID
	pg.ExpandedRepos[entry.ID] = true
	pg.MountError = ""
	pendingDiff := pg.syncActiveRepoSelectionLocked(s, entry)
	pg.applyPendingDiffLoad(pendingDiff)
	pg.focusWorkspaceRepo(s, entry)
	pg.finishMount(s)
}

func (pg *Page) finishMount(s *state.App) {
	if pg.MountOpenSig != nil {
		pg.MountOpenSig.Set(false)
	}
	pg.MountPathInput.Set("")
	pg.bump(s)
}

type openWorkspacePlan struct {
	req         protocol.SessionOpenWorkspaceInput
	pendingKey  SessionUIKey
	requestedRT string
	wt          string
}

func (pg *Page) prepareOpenWorkspacePlan(repo *RepoEntry, expectedKey SessionUIKey) (openWorkspacePlan, bool) {
	if repo == nil || pg.activeSessionKeyLocked() != expectedKey || pg.activeRepoLocked() != repo {
		return openWorkspacePlan{}, false
	}
	pg.flushActiveSignalsLocked()
	pendingKey := expectedKey
	ui := pg.activeUI()
	if !pendingKey.IsEmpty() {
		if pui := pg.SessionUI[pendingKey]; pui != nil {
			ui = pui
		}
	}
	rt := ui.ActiveRuntime
	model := ui.ActiveModel
	effort := ui.ActiveEffort
	permMode := ui.ActivePermissionMode
	questions := !ui.DisableUserQuestions
	if rt == "" {
		rt, model = PickPreferredRuntime(pg.Runtimes, "", false)
	}
	if permMode == "" {
		permMode = defaultPermissionModeForRuntime(rt)
	}
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	projID := repo.ProjectID
	if projID == "" && repo.Name != "" {
		projID = "proj_" + repo.Name
	}
	attachedRepos := append([]string(nil), repo.Repositories...)
	if len(attachedRepos) == 0 && !repo.IsLogical && repo.Path != "" && repo.Name != "" {
		attachedRepos = []string{repo.Name}
	}
	machineID := pg.activeMachineIDLocked()

	req := protocol.SessionOpenWorkspaceInput{
		Runtime:        rt,
		PermissionMode: new(permMode),
		UserQuestions:  &questions,
	}
	if projID != "" {
		req.ProjectId = new(projID)
	}
	if machineID != "" && machineID != protocol.LocalMachineId {
		req.MachineId = new(machineID)
	} else if wt != "" {
		req.Cwd = new(wt)
	}
	if len(attachedRepos) > 0 {
		req.Repositories = attachedRepos
		req.Repository = new(attachedRepos[0])
		req.Repo = new(attachedRepos[0])
	}
	if model != "" {
		req.Model = new(model)
	}
	if effort != "" {
		req.Effort = new(effort)
	}
	return openWorkspacePlan{req: req, pendingKey: pendingKey, requestedRT: rt, wt: wt}, true
}

func callOpenWorkspaceRPC(s *state.App, req protocol.SessionOpenWorkspaceInput) *protocol.SessionWorkspace {
	if s == nil || s.Bridge == nil {
		return nil
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	if sw, err := s.Bridge.Call(ctx, protocol.OpSessionOpenWorkspace, req); err == nil && string(sw.Id) != "" {
		return &sw
	}
	return nil
}

func (pg *Page) commitOpenedWorkspace(s *state.App, repo *RepoEntry, expectedKey SessionUIKey, plan openWorkspacePlan, openedSW *protocol.SessionWorkspace) string {
	var openedID, openedTitle string
	if openedSW != nil {
		openedID = string(openedSW.Id)
		if openedSW.Title != nil && *openedSW.Title != "" {
			openedTitle = *openedSW.Title
		}
	}
	curUI := pg.activeUI()
	staleRuntime := curUI.UserPickedRuntime && curUI.ActiveRuntime != "" && plan.requestedRT != "" && !sameRuntimeID(curUI.ActiveRuntime, plan.requestedRT)
	if pg.activeSessionKeyLocked() != expectedKey || pg.activeRepoLocked() != repo || staleRuntime {
		if staleRuntime && strings.TrimSpace(openedID) != "" && s != nil && s.Bridge != nil {
			s.Tasks().Go("close-stale-open-"+openedID, func(_ context.Context) {
				rpcCtx, cancel := rpcTimeoutCtx()
				defer cancel()
				_ = s.Bridge.CallVoid(rpcCtx, protocol.OpSessionCloseWorkspace, protocol.SessionCloseWorkspaceInput{Id: openedID})
			})
		}
		return ""
	}
	if strings.TrimSpace(openedID) == "" {
		pg.SessionStatusNotice = locales.ProjectSessionNotOpened()
		pg.bump(s)
		return ""
	}
	pg.flushActiveSignalsLocked()
	rt := plan.requestedRT
	if openedTitle == "" {
		if rt == "antigravity" || rt == "agy" {
			openedTitle = "Antigravity"
		} else {
			openedTitle = fmt.Sprintf("%s · %s", rt, repo.Name)
		}
	}
	if openedSW.Session.Runtime != "" {
		rt = openedSW.Session.Runtime
	}
	var pendingDraftKey string
	if !plan.pendingKey.IsEmpty() {
		pg.migratePendingSessionUILocked(plan.pendingKey, openedID)
		pendingDraftKey = plan.pendingKey.Draft
	}
	tCopy := openedTitle
	repo.Layout.BindDraftSession(pendingDraftKey, openedID, rt, plan.wt, &tCopy)
	pg.ensureSessionUIMapLocked()
	sessKey := SessionKey(openedID)
	ui := pg.SessionUI[sessKey]
	if ui == nil {
		ui = pg.defaultSessionUILocked(rt)
		pg.SessionUI[sessKey] = ui
	}
	if rt != "" {
		ui.ActiveRuntime = rt
	}
	if openedSW.Model != nil && *openedSW.Model != "" {
		ui.ActiveModel = *openedSW.Model
	}
	if openedSW.Effort != nil && *openedSW.Effort != "" {
		ui.ActiveEffort = *openedSW.Effort
	}
	if openedSW.UserQuestions != nil {
		ui.DisableUserQuestions = !*openedSW.UserQuestions
	}
	if openedSW.PermissionMode != "" {
		ui.ActivePermissionMode = openedSW.PermissionMode
	}
	pg.ActiveRepoID = repo.ID
	pg.SessionStatusNotice = ""
	nextDraft, nextFile := pg.restoreSessionUILocked(sessKey, rt)

	pg.applyRestoredSessionSignals(nextDraft, nextFile)
	pg.schedulePersistProjectsState(s)

	pg.loadSessionEventsRPC(s, openedID)
	pg.bump(s)
	return openedID
}

func (pg *Page) openWorkspaceSessionRPC(s *state.App, repo *RepoEntry, expectedKey SessionUIKey) string {
	plan, ok := pg.prepareOpenWorkspacePlan(repo, expectedKey)
	if !ok {
		return ""
	}
	openedSW := callOpenWorkspaceRPC(s, plan.req)
	return pg.commitOpenedWorkspace(s, repo, expectedKey, plan, openedSW)
}
