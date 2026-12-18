package projects

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/vfs"
)

type repoDiskSnapshot struct {
	Dir        string
	Git        projectGitSnapshot
	Tree       []widgets.TreeItemNode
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

func (pg *Page) ensureRepoServiceLocked(s *shell.Shell) *workspace.RepoWatchService[repoDiskSnapshot] {
	if s != nil {
		pg.repoSvcShell = s
	}
	if pg.repoSvc != nil {
		return pg.repoSvc
	}
	pg.repoSvc = workspace.NewRepoWatchService(workspace.RepoWatchOptions[repoDiskSnapshot]{
		SyncMode: !platform.IsAppRunning(),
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
	gitSnap := inspectRealGitRepo(canonicalDir)

	pg.mu.Lock()
	var expanded map[string]bool
	if active := pg.activeRepoLocked(); active != nil && workspace.CanonicalRepoDir(repoTargetDirLocked(active)) == canonicalDir && len(pg.ExpandedTreeDirs) > 0 {
		expanded = make(map[string]bool, len(pg.ExpandedTreeDirs))
		maps.Copy(expanded, pg.ExpandedTreeDirs)
	}
	pg.mu.Unlock()

	tree, loadedDirs := scanRealRepoFileTree(canonicalDir, expanded)
	return repoDiskSnapshot{
		Dir:        canonicalDir,
		Git:        gitSnap,
		Tree:       tree,
		LoadedDirs: loadedDirs,
	}
}

func (pg *Page) applyRepoDiskSnapshot(canonicalDir string, snap repoDiskSnapshot) {
	tree := snap.Tree
	loadedDirs := snap.LoadedDirs

	// If the user expanded additional folders while the scan was in flight,
	// hydrate those too before swapping repo.Tree so open folders never go blank.
	for {
		pg.mu.Lock()
		var missing []string
		if active := pg.activeRepoLocked(); active != nil && workspace.CanonicalRepoDir(repoTargetDirLocked(active)) == canonicalDir {
			for dir, isExp := range pg.ExpandedTreeDirs {
				if isExp && !loadedDirs[dir] {
					missing = append(missing, dir)
				}
			}
		}
		if len(missing) == 0 {
			var pendingDiff *pendingDiffLoad
			var matched bool
			for _, repo := range pg.Repos {
				if workspace.CanonicalRepoDir(repoTargetDirLocked(repo)) != canonicalDir {
					continue
				}
				matched = true
				applySnapshotToRepoLocked(repo, snap.Git, tree, loadedDirs)
				if repo.ID == pg.ActiveRepoID {
					pendingDiff = pg.syncActiveRepoSelectionLocked(repo)
				}
			}
			sh := pg.repoSvcShell
			pg.mu.Unlock()
			pg.applyPendingDiffLoad(pendingDiff)
			if matched && sh != nil {
				pg.wakeDomainsFromBackground(sh, DomainRightHub)
			}
			return
		}
		pg.mu.Unlock()

		tree, loadedDirs = hydrateTreeDirs(canonicalDir, tree, loadedDirs, missing)
	}
}

func applySnapshotToRepoLocked(repo *RepoEntry, gitSnap projectGitSnapshot, tree []widgets.TreeItemNode, loadedDirs map[string]bool) {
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
}

// focusWorkspaceRepo activates the workspace-scoped RepoWatchService on repo's
// active directory (or clears focus for logical 0-repo projects). Switching
// sessions within the same repo/worktree hits the cached snapshot with zero re-scans.
func (pg *Page) focusWorkspaceRepo(s *shell.Shell, repo *RepoEntry) {
	if pg == nil {
		return
	}
	pg.mu.Lock()
	targetDir := repoTargetDirLocked(repo)
	if targetDir == "" {
		if repo != nil {
			repo.IsGit = false
			repo.GitLoaded = true
			repo.TreeLoaded = true
		}
		svc := pg.repoSvc
		pg.mu.Unlock()
		if svc != nil {
			svc.Focus("")
		}
		return
	}
	svc := pg.ensureRepoServiceLocked(s)
	pg.mu.Unlock()

	snap, hit := svc.Focus(targetDir)
	if !hit {
		return
	}
	canonical := workspace.CanonicalRepoDir(targetDir)
	pg.mu.Lock()
	var pendingDiff *pendingDiffLoad
	if repo != nil && workspace.CanonicalRepoDir(repoTargetDirLocked(repo)) == canonical && !repo.GitLoaded {
		applySnapshotToRepoLocked(repo, snap.Git, snap.Tree, snap.LoadedDirs)
		if repo.ID == pg.ActiveRepoID {
			pendingDiff = pg.syncActiveRepoSelectionLocked(repo)
		}
	}
	pg.mu.Unlock()
	pg.applyPendingDiffLoad(pendingDiff)
}

// RefreshFocusedWorkspace triggers a single-flight refresh of the currently focused
// workspace directory (e.g. when the desktop window regains focus).
func (pg *Page) RefreshFocusedWorkspace() {
	if pg == nil {
		return
	}
	pg.mu.Lock()
	svc := pg.repoSvc
	pg.mu.Unlock()
	if svc != nil {
		svc.RefreshFocused()
	}
}

// FocusedRepoDir returns the canonical directory currently watched by RepoWatchService.
func (pg *Page) FocusedRepoDir() string {
	if pg == nil {
		return ""
	}
	pg.mu.Lock()
	svc := pg.repoSvc
	pg.mu.Unlock()
	if svc == nil {
		return ""
	}
	return svc.FocusedDir()
}

func (pg *Page) refreshRepoDiskState(repo *RepoEntry) {
	if repo == nil {
		return
	}
	pg.mu.Lock()
	targetDir := repoTargetDirLocked(repo)
	if targetDir == "" {
		repo.IsGit = false
		repo.GitLoaded = true
		repo.TreeLoaded = true
		pg.mu.Unlock()
		return
	}
	pg.mu.Unlock()
	canonical := workspace.CanonicalRepoDir(targetDir)
	snap := pg.inspectWorkspaceDir(canonical)
	pg.applyRepoDiskSnapshot(canonical, snap)
	pg.mu.Lock()
	inList := slices.Contains(pg.Repos, repo)
	if !inList {
		applySnapshotToRepoLocked(repo, snap.Git, snap.Tree, snap.LoadedDirs)
	}
	pg.mu.Unlock()
}

type pendingDiffLoad struct {
	repoID string
	wt     string
	change GitChange
}

// gitFileDiffLoader is a package-private hook so tests can verify lock-free execution.
var gitFileDiffLoader = loadRealGitFileDiff

func (pg *Page) syncActiveRepoSelectionLocked(repo *RepoEntry) *pendingDiffLoad {
	if repo == nil {
		return nil
	}
	// Keep selected diff synced to a real changed file.
	var found *GitChange
	for i := range repo.Changes {
		if repo.Changes[i].Path == pg.SelectedDiffPath && repo.Changes[i].Staged == pg.SelectedDiffStaged {
			found = &repo.Changes[i]
			break
		}
	}
	if found == nil && len(repo.Changes) > 0 {
		found = &repo.Changes[0]
		pg.SelectedDiffPath = found.Path
		pg.SelectedDiffStaged = found.Staged
	}
	if found != nil {
		if pg.ActiveRightTab == RightTabChanges || !platform.IsAppRunning() {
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
	pg.SelectedDiffPath = ""
	pg.DiffOldText = ""
	pg.DiffNewText = ""
	return nil
}

// applyPendingDiffLoad runs loadRealGitFileDiff without holding pg.mu and commits
// the result only if the active repo & diff selection still match.
func (pg *Page) applyPendingDiffLoad(pending *pendingDiffLoad) {
	if pending == nil {
		return
	}
	oldText, newText := gitFileDiffLoader(pending.wt, pending.change)
	pg.mu.Lock()
	if pg.ActiveRepoID == pending.repoID &&
		pg.SelectedDiffPath == pending.change.Path &&
		pg.SelectedDiffStaged == pending.change.Staged {
		pg.DiffOldText = oldText
		pg.DiffNewText = newText
	}
	pg.mu.Unlock()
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

func (pg *Page) toggleTreeDir(s *shell.Shell, repo *RepoEntry, dirID string) {
	if repo == nil || dirID == "" {
		return
	}
	pg.mu.Lock()
	if pg.ExpandedTreeDirs[dirID] {
		delete(pg.ExpandedTreeDirs, dirID)
		pg.mu.Unlock()
		pg.markViewDirty(s)
		return
	}
	pg.ExpandedTreeDirs[dirID] = true
	needLoad := !repo.TreeLoadedDirs[dirID]
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	pg.mu.Unlock()

	if needLoad && wt != "" {
		children := scanRepoDirChildren(wt, dirID)
		pg.mu.Lock()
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
		pg.mu.Unlock()
	}
	pg.markViewDirty(s)
}

func (pg *Page) selectRepo(s *shell.Shell, repo *RepoEntry) {
	if repo == nil {
		return
	}
	var sessionKey, sid, rt, cwd string
	pg.mu.Lock()
	pg.ExpandedRepos[repo.ID] = true
	pg.SelectedCommitHash = ""
	pg.SelectedCommitDiff = ""
	pg.DiffOldText = ""
	pg.DiffNewText = ""
	pg.CommitNotice = ""
	pg.PRNotice = ""
	pg.BranchNotice = ""
	clear(pg.ExpandedTreeDirs)
	if sess := repo.Layout.ActiveSessionPtr(); sess != nil {
		sessionKey = sess.Key()
		sid = sess.SessionID()
		rt = sess.Runtime
		cwd = sess.CWD()
	}
	pg.mu.Unlock()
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

func (pg *Page) mountRepoPath(s *shell.Shell, rawPath string) {
	clean := strings.TrimSpace(rawPath)
	if clean == "" {
		pg.mu.Lock()
		pg.MountError = locales.ProjectsPleaseEnterALocal()
		pg.mu.Unlock()
		pg.markViewDirty(s)
		return
	}
	if strings.HasPrefix(clean, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			clean = filepath.Join(home, clean[2:])
		}
	}
	info, err := os.Stat(clean)
	if err != nil || !info.IsDir() {
		pg.mu.Lock()
		pg.MountError = locales.ProjectsDirectoryNotFound() + clean
		pg.mu.Unlock()
		pg.markViewDirty(s)
		return
	}

	name := filepath.Base(clean)
	pg.mu.Lock()
	existing, nameTaken := pg.loadedMountTargetLocked(clean, name)
	if existing != nil {
		active := pg.ActiveRepoID == existing.ID
		pg.ExpandedRepos[existing.ID] = true
		pg.MountError = ""
		pg.mu.Unlock()
		if !active {
			pg.selectRepo(s, existing)
		}
		pg.finishMount(s)
		return
	}
	if nameTaken {
		pg.MountError = locales.ProjectsRepoNameInUse()
		pg.mu.Unlock()
		pg.markViewDirty(s)
		return
	}
	pg.mu.Unlock()

	if s != nil && s.Bridge != nil {
		ctx, cancel := serverCallTimeout()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointRepoValidate.Op(), protocol.NewRepo{Name: name}); err != nil {
			pg.mu.Lock()
			pg.MountError = err.Error()
			pg.mu.Unlock()
			s.NotifyError(locales.ProjectsMountLocalRepo(), err)
			pg.markViewDirty(s)
			return
		}
		if _, err := s.Bridge.Call(ctx, protocol.EndpointRepoMount.Op(), protocol.MountRepo{Path: clean, Name: new(name)}); err != nil {
			pg.mu.Lock()
			pg.MountError = err.Error()
			pg.mu.Unlock()
			s.NotifyError(locales.ProjectsMountLocalRepo(), err)
			pg.markViewDirty(s)
			return
		}
		if s.Store != nil && s.Store.Catalog != nil {
			s.Store.Catalog.Invalidate(state.CatalogRepos)
		}
	}

	var sessions []protocol.SessionView
	if s != nil && s.Bridge != nil {
		sessions = s.Bridge.Sessions().Sessions
	}
	entry := BuildRepoEntry(name, clean, nil, sessions)
	pg.mu.Lock()
	if !pg.attachRepositoryLocked(entry) {
		pg.Repos = append(pg.Repos, entry)
	}
	pg.ActiveRepoID = entry.ID
	pg.ExpandedRepos[entry.ID] = true
	pg.MountError = ""
	pendingDiff := pg.syncActiveRepoSelectionLocked(entry)
	pg.mu.Unlock()
	pg.applyPendingDiffLoad(pendingDiff)
	pg.focusWorkspaceRepo(s, entry)
	pg.finishMount(s)
}

func (pg *Page) finishMount(s *shell.Shell) {
	if pg.MountOpenSig != nil {
		pg.MountOpenSig.Set(false)
	}
	pg.MountPathInput.Set("")
	pg.markViewDirty(s)
}

func (pg *Page) openWorkspaceSession(s *shell.Shell, repo *RepoEntry, expectedKey SessionUIKey) string {
	if repo == nil {
		return ""
	}
	curDraft := ""
	if pg.ChatDraft != nil {
		curDraft = pg.ChatDraft.Peek()
	}
	pg.mu.Lock()
	if pg.activeSessionKeyLocked() != expectedKey || pg.activeRepoLocked() != repo {
		pg.mu.Unlock()
		return ""
	}
	pg.saveActiveSessionUILocked(curDraft)
	pendingKey := expectedKey
	rt := pg.ActiveRuntime
	model := pg.ActiveModel
	effort := pg.ActiveEffort
	permMode := pg.ActivePermissionMode
	questions := !pg.DisableUserQuestions
	if !pendingKey.IsEmpty() {
		if pui := pg.SessionUI[pendingKey]; pui != nil {
			if pui.ActiveRuntime != "" {
				rt = pui.ActiveRuntime
			}
			if pui.ActiveModel != "" {
				model = pui.ActiveModel
			}
			if pui.ActiveEffort != "" {
				effort = pui.ActiveEffort
			}
			questions = !pui.DisableUserQuestions
			if pui.ActivePermissionMode != "" {
				permMode = pui.ActivePermissionMode
			}
		}
	}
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
	requestedRT := rt
	machineID := pg.activeMachineIDLocked()
	pg.mu.Unlock()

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
	var openedID string
	var openedTitle string
	var openedSW *protocol.SessionWorkspace
	if s != nil && s.Bridge != nil {
		ctx, cancel := serverCallTimeout()
		defer cancel()
		if sw, err := shell.CallServer[protocol.SessionWorkspace](ctx, s, protocol.EndpointSessionOpenWorkspace, req); err == nil && string(sw.Id) != "" {
			openedSW = &sw
			openedID = string(sw.Id)
			if sw.Title != nil && *sw.Title != "" {
				openedTitle = *sw.Title
			}
		}
	}

	pg.mu.Lock()
	// A different workspace, tab, or user-selected runtime may have become active while the RPC was in flight.
	staleRuntime := pg.UserPickedRuntime && pg.ActiveRuntime != "" && requestedRT != "" && !sameRuntimeID(pg.ActiveRuntime, requestedRT)
	if pg.activeSessionKeyLocked() != expectedKey || pg.activeRepoLocked() != repo || staleRuntime {
		var tg *kitcore.TaskGroup
		if staleRuntime && strings.TrimSpace(openedID) != "" && s != nil && s.Bridge != nil {
			tg = pg.ensureTasksLocked()
		}
		pg.mu.Unlock()
		if tg != nil {
			tg.Go("close-stale-open-"+openedID, func(_ context.Context) {
				rpcCtx, cancel := serverCallTimeout()
				defer cancel()
				_, _ = s.Bridge.Call(rpcCtx, protocol.EndpointSessionCloseWorkspace.Op(), protocol.SessionCloseWorkspaceInput{Id: openedID})
			})
		}
		return ""
	}
	if strings.TrimSpace(openedID) == "" {
		pg.SessionStatusNotice = locales.ProjectSessionNotOpened()
		pg.mu.Unlock()
		pg.markViewDirty(s)
		return ""
	}
	pg.saveActiveSessionUILocked(pg.ChatDraft.Peek())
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
	if !pendingKey.IsEmpty() {
		pg.migratePendingSessionUILocked(pendingKey, openedID)
		pendingDraftKey = pendingKey.Draft
	}
	tCopy := openedTitle
	repo.Layout.BindDraftSession(pendingDraftKey, openedID, rt, wt, &tCopy)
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
	pg.mu.Unlock()

	pg.notifySelectSession(openedID)
	pg.applyRestoredSessionSignals(nextDraft, nextFile)
	pg.schedulePersistProjectsState(s)

	pg.loadSessionEvents(s, openedID)
	pg.markViewDirty(s)
	return openedID
}
