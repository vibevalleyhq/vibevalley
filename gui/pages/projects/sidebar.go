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
	s.RunAsync("pick-project-folder", func(ctx context.Context) {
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
		},
		ReadRepos: func() []bizworkspace.RepoItem {
			activeRepo := syncAndHydrate()
			activeRepoID := ""
			if activeRepo != nil {
				activeRepoID = activeRepo.ID
			}
			pg.mu.Lock()
			defer pg.mu.Unlock()
			items := make([]bizworkspace.RepoItem, 0, len(pg.Repos))
			for _, repo := range pg.Repos {
				parentHint := ""
				if repo.Path != "" {
					parentHint = filepath.Base(filepath.Dir(repo.Path))
					if parentHint == "." || parentHint == "/" || parentHint == repo.Name {
						parentHint = ""
					}
				}
				repoCount := len(repo.Repositories)
				if repoCount == 0 && !repo.IsLogical && repo.Path != "" {
					repoCount = 1
				}
				items = append(items, bizworkspace.RepoItem{
					ID:              repo.ID,
					ProjectID:       repo.ProjectID,
					Name:            repo.Name,
					Path:            repo.Path,
					ParentHint:      parentHint,
					Branch:          repo.Branch,
					RepositoryCount: repoCount,
					IsLogical:       repo.IsLogical || repo.Path == "",
					Expanded:        pg.ExpandedRepos[repo.ID],
					IsActiveRepo:    repo.ID == activeRepoID,
				})
			}
			return items
		},
		ReadSessions: func(repoID string) []bizworkspace.SessionItem {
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
			sessions := make([]workspace.SessionWorkspace, len(repo.Layout.Sessions))
			copy(sessions, repo.Layout.Sessions)
			worktrees := make([]WorktreeItem, len(repo.Worktrees))
			copy(worktrees, repo.Worktrees)
			workingMap := pg.busySessionMapLocked()
			pg.mu.Unlock()

			out := make([]bizworkspace.SessionItem, 0, len(sessions))
			for idx, sw := range sessions {
				sid := sw.SessionID()
				rowKey := sw.Key()
				if rowKey == "" {
					rowKey = fmt.Sprintf("%s-%d", repo.ID, idx)
				}
				rt := sw.Runtime
				title := "Antigravity"
				if sw.Title != nil && *sw.Title != "" {
					title = *sw.Title
				} else if IsPiRuntime(rt) {
					title = "Pi"
				} else if IsDSHRuntime(rt) {
					title = "DeepSeek Harness"
				} else if rt != "" && rt != "antigravity" && rt != "agy" {
					title = rt
				}
				out = append(out, bizworkspace.SessionItem{
					RowKey:     rowKey,
					RepoID:     repo.ID,
					RepoName:   repo.Name,
					SessionIdx: idx,
					SessionID:  sid,
					CWD:        sw.CWD(),
					Runtime:    rt,
					Title:      title,
					IsWorking:  workingMap[sid],
					DiffBranch: resolveSessionDiffBranch(sw.CWD(), repo.Branch, worktrees),
					LocaleZh:   zh,
				})
			}
			return out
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
		OnRefreshRepos: func() {
			pg.refreshRepos(s)
		},
		OnCreateProject: func(name string) {
			pg.createLogicalProject(s, name)
		},
		OnToggleMountForm: func() {
			next := pg.MountOpenSig == nil || !pg.MountOpenSig.Peek()
			pg.mu.Lock()
			pg.MountError = ""
			pg.mu.Unlock()
			if pg.MountOpenSig != nil {
				pg.MountOpenSig.Set(next)
			}
			pg.bumpDomains(s, DomainNav)
		},
		OnMountOpenChange: func(open bool) {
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
		},
		OnPickMountFolder: func() { pg.OpenLocalProject(s) },
		OnCancelMount: func() {
			pg.mu.Lock()
			pg.MountError = ""
			pg.mu.Unlock()
			if pg.MountOpenSig != nil {
				pg.MountOpenSig.Set(false)
			}
			pg.bumpDomains(s, DomainNav)
		},
		OnConfirmMount: func(rawPath string) {
			pg.mountRepoPath(s, rawPath)
		},
		OnClickRepo: func(repoID string) {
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
			} else {
				pg.selectRepo(s, repo)
			}
		},
		OnNewSession: func(repoID string) {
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
		},
		OnSelectSession: func(item bizworkspace.SessionItem) {
			repo := pg.repoByID(item.RepoID)
			if repo == nil {
				return
			}
			pg.activateSession(s, repo, item.RowKey, item.SessionID, item.CWD, item.Runtime, false)
		},
		OnToggleSessionMenu: func(rowKey string) {
			pg.mu.Lock()
			if pg.SessionMenuOpenID == rowKey {
				pg.SessionMenuOpenID = ""
			} else {
				pg.SessionMenuOpenID = rowKey
			}
			pg.mu.Unlock()
			pg.bumpDomains(s, 0)
		},
		OnSessionMenuChange: func(rowKey string) {
			pg.mu.Lock()
			if rowKey != "" {
				pg.SessionMenuOpenID = rowKey
			} else if pg.domains == nil || pg.domains.SessionMenuOpen == nil || pg.domains.SessionMenuOpen.Peek() == "" {
				pg.SessionMenuOpenID = ""
			}
			pg.mu.Unlock()
		},
		OnOpenTrajectory: func(item bizworkspace.SessionItem) {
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
				pg.loadSessionEventsRPC(s, item.SessionID)
			}
			mask := DomainFeed | DomainComposer | DomainRightHub
			if repoChanged {
				mask |= DomainNav
			}
			pg.bumpDomains(s, mask)
		},
		OnNewTerminal: func(item bizworkspace.SessionItem) {
			if repo := pg.repoByID(item.RepoID); repo != nil {
				pg.openNewRightTerminal(p, s, repo)
			}
		},
		OnRevealInFinder: func(item bizworkspace.SessionItem) {
			pg.mu.Lock()
			pg.SessionMenuOpenID = ""
			pg.mu.Unlock()
			if repo := pg.repoByID(item.RepoID); repo != nil {
				wt := repo.ActiveWorktree
				if wt == "" {
					wt = repo.Path
				}
				_ = platform.RevealInFileManager(wt)
			}
			pg.bumpDomains(s, 0)
		},
		OnCopyPath: func(item bizworkspace.SessionItem) {
			pg.mu.Lock()
			pg.SessionMenuOpenID = ""
			pg.mu.Unlock()
			if repo := pg.repoByID(item.RepoID); repo != nil {
				wt := repo.ActiveWorktree
				if wt == "" {
					wt = repo.Path
				}
				platform.ClipboardWrite(wt)
			}
			pg.bumpDomains(s, 0)
		},
		OnCloseSession: func(item bizworkspace.SessionItem) {
			pg.mu.Lock()
			pg.SessionMenuOpenID = ""
			pg.mu.Unlock()
			if repo := pg.repoByID(item.RepoID); repo != nil {
				pg.archiveSessionWithUndo(s, repo, item.RowKey, item.SessionID)
			}
		},
	})
}

func (pg *Page) refreshRepos(s *shell.Shell) {
	pg.runBackgroundTask("refresh-repos", func(context.Context) {
		pg.fetchRepoListRPC(s)
		pg.mu.Lock()
		activeRepo := pg.activeRepoLocked()
		pg.mu.Unlock()
		pg.scheduleRepoDiskRefresh(s, activeRepo)
		pg.wakeDomainsFromBackground(s, DomainNav|DomainRightHub)
	})
}
