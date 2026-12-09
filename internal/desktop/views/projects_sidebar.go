package views

import (
	"fmt"
	"path/filepath"

	bizworkspace "vibevalley.dev/vibevalley/gui/components/biz/workspace"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/desktop/workspace"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func (st *projectsViewState) repoByID(repoID string) *projectRepoEntry {
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, r := range st.Repos {
		if r.ID == repoID {
			return r
		}
	}
	return nil
}

func renderProjectsSidebar(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	syncAndHydrate func() *projectRepoEntry,
) {
	bizworkspace.Sidebar(p, bizworkspace.SidebarProps{
		ScrollState:      viewScrollState(s, "projects:sidebar"),
		ActiveSessionSig: st.activeSessionSig,
		MenuOpenSig:      st.sessionMenuOpenSig,
		MountPathSig:     st.MountPathInput,
		FallbackActiveSession: func() string {
			st.mu.Lock()
			defer st.mu.Unlock()
			return st.activeSelectionKeyLocked()
		},
		ReadHeader: func() bizworkspace.SidebarHeaderState {
			_ = syncAndHydrate()
			st.mu.Lock()
			defer st.mu.Unlock()
			anyExpanded := false
			for _, r := range st.Repos {
				if st.ExpandedRepos[r.ID] {
					anyExpanded = true
					break
				}
			}
			return bizworkspace.SidebarHeaderState{
				RepoCount:     len(st.Repos),
				AnyExpanded:   anyExpanded,
				MountFormOpen: st.MountFormOpen,
				MountError:    st.MountError,
			}
		},
		ReadRepos: func() []bizworkspace.RepoItem {
			activeRepo := syncAndHydrate()
			activeRepoID := ""
			if activeRepo != nil {
				activeRepoID = activeRepo.ID
			}
			st.mu.Lock()
			defer st.mu.Unlock()
			items := make([]bizworkspace.RepoItem, 0, len(st.Repos))
			for _, repo := range st.Repos {
				parentHint := filepath.Base(filepath.Dir(repo.Path))
				if parentHint == "." || parentHint == "/" || parentHint == repo.Name {
					parentHint = ""
				}
				items = append(items, bizworkspace.RepoItem{
					ID:           repo.ID,
					Name:         repo.Name,
					Path:         repo.Path,
					ParentHint:   parentHint,
					Branch:       repo.Branch,
					Expanded:     st.ExpandedRepos[repo.ID],
					IsActiveRepo: repo.ID == activeRepoID,
				})
			}
			return items
		},
		ReadSessions: func(repoID string) []bizworkspace.SessionItem {
			if st.navRev != nil {
				_ = st.navRev.Get()
			}
			if s != nil {
				trackSeqSig(s.SessionsSeq)
				trackShellRev(s)
			}
			repo := st.repoByID(repoID)
			if repo == nil {
				return nil
			}
			zh := s != nil && s.Locale == protocol.LocaleZh
			st.mu.Lock()
			sessions := make([]workspace.SessionWorkspace, len(repo.Layout.Sessions))
			copy(sessions, repo.Layout.Sessions)
			worktrees := make([]projectWorktreeItem, len(repo.Worktrees))
			copy(worktrees, repo.Worktrees)
			workingMap := make(map[string]bool, len(st.SessionWorking))
			for k, v := range st.SessionWorking {
				if v {
					workingMap[k] = true
				}
			}
			st.mu.Unlock()

			out := make([]bizworkspace.SessionItem, 0, len(sessions))
			for idx, sw := range sessions {
				chatTab := sw.Chat
				sid := sw.SessionID()
				rowKey := fmt.Sprintf("%s-%d", repo.ID, idx)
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
				out = append(out, bizworkspace.SessionItem{
					RowKey:     rowKey,
					RepoID:     repo.ID,
					RepoName:   repo.Name,
					SessionIdx: idx,
					TabID:      uint64(chatTab.ID),
					SessionID:  sid,
					CWD:        sw.CWD(),
					Runtime:    rt,
					Title:      title,
					IsWorking:  workingMap[sid],
					HasDraft:   st.sessionHasUnsentDraft(repo, sid, chatTab.ID),
					DiffBranch: resolveSessionDiffBranch(chatTab.Kind.CWD, repo.Branch, worktrees),
					LocaleZh:   zh,
				})
			}
			return out
		},
		OnToggleSidebar: func() {
			st.mu.Lock()
			st.SidebarVisible = false
			st.mu.Unlock()
			st.bumpDomains(s, projDomainNav)
		},
		OnFoldAll: func(nextExpanded bool) {
			st.mu.Lock()
			for _, r := range st.Repos {
				st.ExpandedRepos[r.ID] = nextExpanded
			}
			st.mu.Unlock()
			st.bumpDomains(s, projDomainNav)
		},
		OnRefreshRepos: func() {
			st.fetchRepoListRPC(s)
			st.mu.Lock()
			activeRepo := st.activeRepoLocked()
			st.mu.Unlock()
			if activeRepo != nil {
				st.refreshRepoDiskState(activeRepo)
			}
			st.bumpDomains(s, projDomainNav|projDomainRightHub)
		},
		OnToggleMountForm: func() {
			st.mu.Lock()
			st.MountFormOpen = !st.MountFormOpen
			st.MountError = ""
			st.mu.Unlock()
			st.bumpDomains(s, projDomainNav)
		},
		OnPickMountFolder: func() {
			if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
				if picked, err := platform.PickFolder(locales.ProjectsSelectLocalGitRepository()); err == nil && picked != "" {
					st.MountPathInput.Set(picked)
					st.bumpDomains(s, projDomainNav)
				}
			}
		},
		OnCancelMount: func() {
			st.mu.Lock()
			st.MountFormOpen = false
			st.MountError = ""
			st.mu.Unlock()
			st.bumpDomains(s, projDomainNav)
		},
		OnConfirmMount: func(rawPath string) {
			st.mountRepoPath(s, rawPath)
		},
		OnClickRepo: func(repoID string) {
			repo := st.repoByID(repoID)
			if repo == nil {
				return
			}
			st.mu.Lock()
			isActive := st.ActiveRepoID == repo.ID
			if isActive {
				st.ExpandedRepos[repo.ID] = !st.ExpandedRepos[repo.ID]
			}
			st.mu.Unlock()
			if isActive {
				st.bumpDomains(s, projDomainNav)
			} else {
				st.selectRepo(s, repo)
			}
		},
		OnNewSession: func(repoID string) {
			repo := st.repoByID(repoID)
			if repo == nil {
				return
			}
			curDraft := st.ChatDraft.Peek()
			st.mu.Lock()
			st.saveActiveSessionUILocked(curDraft)
			st.ActiveRepoID = repo.ID
			st.ExpandedRepos[repo.ID] = true
			st.mu.Unlock()
			st.openNewSessionOptimistic(s, repo)
		},
		OnSelectSession: func(item bizworkspace.SessionItem) {
			repo := st.repoByID(item.RepoID)
			if repo == nil {
				return
			}
			st.activateSession(s, repo, workspace.TabID(item.TabID), item.SessionID, item.CWD, item.Runtime, false)
		},
		OnToggleSessionMenu: func(rowKey string) {
			st.mu.Lock()
			if st.SessionMenuOpenID == rowKey {
				st.SessionMenuOpenID = ""
			} else {
				st.SessionMenuOpenID = rowKey
			}
			st.mu.Unlock()
			st.bumpDomains(s, 0)
		},
		OnOpenTrajectory: func(item bizworkspace.SessionItem) {
			repo := st.repoByID(item.RepoID)
			if repo == nil {
				return
			}
			st.mu.Lock()
			repoChanged := st.ActiveRepoID != repo.ID
			st.ActiveRepoID = repo.ID
			st.SessionMenuOpenID = ""
			st.RightPaneOpen = true
			st.ActiveRightTab = rightTabTrajectory
			repo.Layout.Activate(workspace.TabID(item.TabID))
			st.mu.Unlock()
			if item.SessionID != "" {
				st.loadSessionEventsRPC(s, item.SessionID)
			}
			mask := projDomainFeed | projDomainComposer | projDomainRightHub
			if repoChanged {
				mask |= projDomainNav
			}
			st.bumpDomains(s, mask)
		},
		OnNewTerminal: func(item bizworkspace.SessionItem) {
			if repo := st.repoByID(item.RepoID); repo != nil {
				st.openNewRightTerminal(p, s, repo)
			}
		},
		OnRevealInFinder: func(item bizworkspace.SessionItem) {
			st.mu.Lock()
			st.SessionMenuOpenID = ""
			st.mu.Unlock()
			if repo := st.repoByID(item.RepoID); repo != nil {
				wt := repo.ActiveWorktree
				if wt == "" {
					wt = repo.Path
				}
				_ = platform.RevealInFileManager(wt)
			}
			st.bumpDomains(s, 0)
		},
		OnCopyPath: func(item bizworkspace.SessionItem) {
			st.mu.Lock()
			st.SessionMenuOpenID = ""
			st.mu.Unlock()
			if repo := st.repoByID(item.RepoID); repo != nil {
				wt := repo.ActiveWorktree
				if wt == "" {
					wt = repo.Path
				}
				platform.ClipboardWrite(wt)
			}
			st.bumpDomains(s, 0)
		},
		OnCloseSession: func(item bizworkspace.SessionItem) {
			st.mu.Lock()
			st.SessionMenuOpenID = ""
			st.mu.Unlock()
			if repo := st.repoByID(item.RepoID); repo != nil {
				st.archiveSessionWithUndo(s, repo, workspace.TabID(item.TabID), item.SessionID)
			}
		},
	})
}
