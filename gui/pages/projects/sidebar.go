package projects

import (
	"context"
	"fmt"
	"path/filepath"

	bizworkspace "vibevalley.dev/vibevalley/gui/components/workspace"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) repoByID(repoID string) *RepoEntry {
	pg.mu.Lock()
	defer pg.mu.Unlock()
	for _, r := range pg.Repos {
		if r.ID == repoID {
			return r
		}
	}
	return nil
}

// OpenLocalProject keeps the originating page visible until a folder is chosen.
// Headless hosts can still enter the path manually in the same confirmation form.
func (pg *Page) OpenLocalProject(s *shell.Shell) {
	if s.Host == nil || s.Host.MainWindow() == nil {
		pg.showMountForm(s)
		return
	}
	pg.pickLocalProject(s, s.Host.PickFolder)
}

func (pg *Page) pickLocalProject(s *shell.Shell, pick func(string) (string, error)) {
	if pg.pickingFolder {
		return
	}
	pg.pickingFolder = true
	title := locales.ProjectsSelectLocalGitRepository()
	current := s.BeginTarget()
	fromForm := pg.MountOpenSig.Peek()
	s.RunBackground("pick-project-folder", func(ctx context.Context) {
		path, err := pick(title)
		s.UpdateOnMain(func() {
			pg.pickingFolder = false
			if ctx.Err() != nil || !current() || (fromForm && !pg.MountOpenSig.Peek()) {
				return
			}
			if err != nil {
				s.NotifyError(locales.ProjectOpenFolder(), err)
				return
			}
			if path != "" {
				pg.MountPathInput.Set(path)
				pg.showMountForm(s)
			}
		})
	})
}

func (pg *Page) showMountForm(s *shell.Shell) {
	pg.mu.Lock()
	pg.SidebarVisible = true
	pg.MountError = ""
	pg.mu.Unlock()
	if s.CurrentRoute() != shell.RouteProjects {
		s.Navigate(string(shell.RouteProjects))
	}
	pg.MountOpenSig.Set(true)
	pg.bumpDomains(s, DomainNav)
}

func renderProjectsSidebar(
	p design.Palette,
	s *shell.Shell,
	pg *Page,
	syncAndHydrate func() *RepoEntry,
) {
	bizworkspace.Sidebar(p, bizworkspace.SidebarProps{
		ScrollState:      s.ScrollState("projects:sidebar"),
		ActiveSessionSig: pg.domains.ActiveSession,
		MenuOpenSig:      pg.domains.SessionMenuOpen,
		MountOpenSig:     pg.MountOpenSig,
		MountPathSig:     pg.MountPathInput,
		ProjectNameSig:   pg.NewProjectNameInput,
		FallbackActiveSession: func() string {
			pg.mu.Lock()
			defer pg.mu.Unlock()
			return pg.activeSelectionKeyLocked()
		},
		ReadHeader: func() bizworkspace.SidebarHeaderState {
			return readProjectsSidebarHeader(pg, syncAndHydrate)
		},
		ReadRepos: func() []bizworkspace.RepoItem {
			return readProjectsSidebarRepos(pg, syncAndHydrate)
		},
		ReadSessions: func(repoID string) []bizworkspace.SessionItem {
			return readProjectsSidebarSessions(s, pg, repoID, syncAndHydrate)
		},
		OnToggleSidebar: func() {
			pg.mu.Lock()
			pg.SidebarVisible = false
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainNav)
		},
		OnFoldAll: func(nextExpanded bool) {
			pg.mu.Lock()
			for _, r := range pg.Repos {
				pg.ExpandedRepos[r.ID] = nextExpanded
			}
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainNav)
		},
		OnRefreshRepos:    func() { pg.refreshRepos(s) },
		OnCreateProject:   func(name string) { pg.createLogicalProject(s, name) },
		OnToggleMountForm: func() { toggleProjectsSidebarMountForm(s, pg) },
		OnMountOpenChange: func(open bool) { handleProjectsSidebarMountOpenChange(s, pg, open) },
		OnPickMountFolder: func() { pg.OpenLocalProject(s) },
		OnCancelMount:     func() { cancelProjectsSidebarMount(s, pg) },
		OnConfirmMount:    func(rawPath string) { pg.mountRepoPath(s, rawPath) },
		OnClickRepo:       func(repoID string) { handleProjectsSidebarClickRepo(s, pg, repoID) },
		OnNewSession:      func(repoID string) { handleProjectsSidebarNewSession(s, pg, repoID) },
		OnSelectSession: func(item bizworkspace.SessionItem) {
			if repo := pg.repoByID(item.RepoID); repo != nil {
				pg.activateSession(s, repo, item.RowKey, item.SessionID, item.CWD, item.Runtime, false)
			}
		},
		OnToggleSessionMenu: func(rowKey string) { toggleProjectsSidebarSessionMenu(s, pg, rowKey) },
		OnSessionMenuChange: func(rowKey string) { handleProjectsSidebarSessionMenuChange(pg, rowKey) },
		OnOpenTrajectory:    func(item bizworkspace.SessionItem) { handleProjectsSidebarOpenTrajectory(s, pg, item) },
		OnNewTerminal: func(item bizworkspace.SessionItem) {
			if repo := pg.repoByID(item.RepoID); repo != nil {
				pg.openNewRightTerminal(p, s, repo)
			}
		},
		OnRevealInFinder: func(item bizworkspace.SessionItem) { handleProjectsSidebarRepoPathAction(s, pg, item, false) },
		OnCopyPath:       func(item bizworkspace.SessionItem) { handleProjectsSidebarRepoPathAction(s, pg, item, true) },
		OnCloseSession:   func(item bizworkspace.SessionItem) { handleProjectsSidebarCloseSession(s, pg, item) },
	})
}

func readProjectsSidebarHeader(pg *Page, syncAndHydrate func() *RepoEntry) bizworkspace.SidebarHeaderState {
	_ = syncAndHydrate()
	pg.mu.Lock()
	defer pg.mu.Unlock()
	anyExpanded := false
	for _, r := range pg.Repos {
		if pg.ExpandedRepos[r.ID] {
			anyExpanded = true
			break
		}
	}
	return bizworkspace.SidebarHeaderState{
		RepoCount:     len(pg.Repos),
		AnyExpanded:   anyExpanded,
		MountFormOpen: pg.MountOpenSig != nil && pg.MountOpenSig.Peek(),
		MountError:    pg.MountError,
	}
}

func readProjectsSidebarRepos(pg *Page, syncAndHydrate func() *RepoEntry) []bizworkspace.RepoItem {
	activeRepo := syncAndHydrate()
	activeRepoID := ""
	if activeRepo != nil {
		activeRepoID = activeRepo.ID
	}
	pg.mu.Lock()
	defer pg.mu.Unlock()
	items := make([]bizworkspace.RepoItem, 0, len(pg.Repos))
	for _, repo := range pg.Repos {
		repoCount := len(repo.Repositories)
		if repoCount == 0 && !repo.IsLogical && repo.Path != "" {
			repoCount = 1
		}
		items = append(items, bizworkspace.RepoItem{
			ID:              repo.ID,
			ProjectID:       repo.ProjectID,
			Name:            repo.Name,
			Path:            repo.Path,
			ParentHint:      repoSidebarParentHint(repo),
			Branch:          repo.Branch,
			RepositoryCount: repoCount,
			IsLogical:       repo.IsLogical || repo.Path == "",
			Expanded:        pg.ExpandedRepos[repo.ID],
			IsActiveRepo:    repo.ID == activeRepoID,
		})
	}
	return items
}

func repoSidebarParentHint(repo *RepoEntry) string {
	if repo.Path == "" {
		return ""
	}
	parentHint := filepath.Base(filepath.Dir(repo.Path))
	if parentHint == "." || parentHint == "/" || parentHint == repo.Name {
		return ""
	}
	return parentHint
}

func readProjectsSidebarSessions(s *shell.Shell, pg *Page, repoID string, syncAndHydrate func() *RepoEntry) []bizworkspace.SessionItem {
	_ = syncAndHydrate()
	if pg.domains != nil && pg.domains.NavRev != nil {
		_ = pg.domains.NavRev.Get()
	}
	if s != nil {
		shell.TrackSeqSig(s.SessionsSeq)
		s.TrackRev()
	}
	repo := pg.repoByID(repoID)
	if repo == nil {
		return nil
	}
	zh := s != nil && s.Locale == protocol.LocaleZh
	pg.mu.Lock()
	sessions := append([]workspace.SessionWorkspace(nil), repo.Layout.Sessions...)
	worktrees := append([]WorktreeItem(nil), repo.Worktrees...)
	workingMap := pg.busySessionMapLocked()
	pg.mu.Unlock()

	out := make([]bizworkspace.SessionItem, 0, len(sessions))
	for idx, sw := range sessions {
		sid := sw.SessionID()
		rowKey := sw.Key()
		if rowKey == "" {
			rowKey = fmt.Sprintf("%s-%d", repo.ID, idx)
		}
		out = append(out, bizworkspace.SessionItem{
			RowKey:     rowKey,
			RepoID:     repo.ID,
			RepoName:   repo.Name,
			SessionIdx: idx,
			SessionID:  sid,
			CWD:        sw.CWD(),
			Runtime:    sw.Runtime,
			Title:      resolveSidebarSessionTitle(sw),
			IsWorking:  workingMap[sid],
			DiffBranch: resolveSessionDiffBranch(sw.CWD(), repo.Branch, worktrees),
			LocaleZh:   zh,
		})
	}
	return out
}

func resolveSidebarSessionTitle(sw workspace.SessionWorkspace) string {
	if sw.Title != nil && *sw.Title != "" {
		return *sw.Title
	}
	rt := sw.Runtime
	switch {
	case IsPiRuntime(rt):
		return "Pi"
	case IsDSHRuntime(rt):
		return "DeepSeek Harness"
	case rt != "" && rt != "antigravity" && rt != "agy":
		return rt
	default:
		return "Antigravity"
	}
}

func toggleProjectsSidebarMountForm(s *shell.Shell, pg *Page) {
	next := pg.MountOpenSig == nil || !pg.MountOpenSig.Peek()
	pg.mu.Lock()
	pg.MountError = ""
	pg.mu.Unlock()
	if pg.MountOpenSig != nil {
		pg.MountOpenSig.Set(next)
	}
	pg.bumpDomains(s, DomainNav)
}

func handleProjectsSidebarMountOpenChange(s *shell.Shell, pg *Page, open bool) {
	pg.mu.Lock()
	hadErr := !open && pg.MountError != ""
	if !open {
		pg.MountError = ""
	}
	pg.mu.Unlock()
	if pg.MountOpenSig != nil && pg.MountOpenSig.Peek() != open {
		pg.MountOpenSig.Set(open)
	}
	if hadErr {
		pg.bumpDomains(s, DomainNav)
	}
}

func cancelProjectsSidebarMount(s *shell.Shell, pg *Page) {
	pg.mu.Lock()
	pg.MountError = ""
	pg.mu.Unlock()
	if pg.MountOpenSig != nil {
		pg.MountOpenSig.Set(false)
	}
	pg.bumpDomains(s, DomainNav)
}

func handleProjectsSidebarClickRepo(s *shell.Shell, pg *Page, repoID string) {
	repo := pg.repoByID(repoID)
	if repo == nil {
		return
	}
	pg.mu.Lock()
	isActive := pg.ActiveRepoID == repo.ID
	if isActive {
		pg.ExpandedRepos[repo.ID] = !pg.ExpandedRepos[repo.ID]
	}
	pg.mu.Unlock()
	if isActive {
		pg.bumpDomains(s, DomainNav)
		return
	}
	pg.selectRepo(s, repo)
}

func handleProjectsSidebarNewSession(s *shell.Shell, pg *Page, repoID string) {
	repo := pg.repoByID(repoID)
	if repo == nil {
		return
	}
	curDraft := pg.ChatDraft.Peek()
	pg.mu.Lock()
	pg.saveActiveSessionUILocked(curDraft)
	pg.ActiveRepoID = repo.ID
	pg.ExpandedRepos[repo.ID] = true
	pg.mu.Unlock()
	pg.openNewSessionOptimistic(s, repo)
}

func toggleProjectsSidebarSessionMenu(s *shell.Shell, pg *Page, rowKey string) {
	pg.mu.Lock()
	if pg.SessionMenuOpenID == rowKey {
		pg.SessionMenuOpenID = ""
	} else {
		pg.SessionMenuOpenID = rowKey
	}
	pg.mu.Unlock()
	pg.bumpDomains(s, 0)
}

func handleProjectsSidebarSessionMenuChange(pg *Page, rowKey string) {
	pg.mu.Lock()
	if rowKey != "" {
		pg.SessionMenuOpenID = rowKey
	} else if pg.domains == nil || pg.domains.SessionMenuOpen == nil || pg.domains.SessionMenuOpen.Peek() == "" {
		pg.SessionMenuOpenID = ""
	}
	pg.mu.Unlock()
}

func handleProjectsSidebarOpenTrajectory(s *shell.Shell, pg *Page, item bizworkspace.SessionItem) {
	repo := pg.repoByID(item.RepoID)
	if repo == nil {
		return
	}
	pg.mu.Lock()
	repoChanged := pg.ActiveRepoID != repo.ID
	pg.ActiveRepoID = repo.ID
	pg.SessionMenuOpenID = ""
	pg.RightPaneOpen = true
	pg.ActiveRightTab = RightTabTrajectory
	repo.Layout.Activate(firstNonEmpty(item.SessionID, item.RowKey))
	pg.mu.Unlock()
	if item.SessionID != "" {
		pg.loadSessionEvents(s, item.SessionID)
	}
	mask := DomainFeed | DomainComposer | DomainRightHub
	if repoChanged {
		mask |= DomainNav
	}
	pg.bumpDomains(s, mask)
}

func handleProjectsSidebarRepoPathAction(s *shell.Shell, pg *Page, item bizworkspace.SessionItem, copyOnly bool) {
	pg.mu.Lock()
	pg.SessionMenuOpenID = ""
	pg.mu.Unlock()
	if repo := pg.repoByID(item.RepoID); repo != nil {
		wt := firstNonEmpty(repo.ActiveWorktree, repo.Path)
		if copyOnly {
			platform.ClipboardWrite(wt)
		} else {
			_ = platform.RevealInFileManager(wt)
		}
	}
	pg.bumpDomains(s, 0)
}

func handleProjectsSidebarCloseSession(s *shell.Shell, pg *Page, item bizworkspace.SessionItem) {
	pg.mu.Lock()
	pg.SessionMenuOpenID = ""
	pg.mu.Unlock()
	if repo := pg.repoByID(item.RepoID); repo != nil {
		pg.archiveSessionWithUndo(s, repo, item.RowKey, item.SessionID)
	}
}

func (pg *Page) refreshRepos(s *shell.Shell) {
	pg.runBackgroundTask("refresh-repos", func(context.Context) {
		pg.fetchRepoList(s)
		pg.mu.Lock()
		activeRepo := pg.activeRepoLocked()
		pg.mu.Unlock()
		pg.scheduleRepoDiskRefresh(s, activeRepo)
		pg.wakeDomainsFromBackground(s, DomainNav|DomainRightHub)
	})
}
