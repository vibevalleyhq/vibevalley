package projects

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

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
		ScrollState:         s.ScrollState("projects:sidebar"),
		ActiveSessionSig:    pg.domains.ActiveSession,
		MenuOpenSig:         pg.domains.SessionMenuOpen,
		MountOpenSig:        pg.MountOpenSig,
		MountPathSig:        pg.MountPathInput,
		ProjectNameSig:      pg.NewProjectNameInput,
		ArchivedExpandedSig: pg.ArchivedExpandedSig,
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
		ReadArchivedSessions: func() []bizworkspace.SessionItem {
			return readProjectsSidebarArchivedSessions(s, pg, syncAndHydrate)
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
			if item.Archived {
				pg.openArchivedSession(s, item)
				return
			}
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
		OnRevealInFinder:   func(item bizworkspace.SessionItem) { handleProjectsSidebarRepoPathAction(s, pg, item, false) },
		OnCopyPath:         func(item bizworkspace.SessionItem) { handleProjectsSidebarRepoPathAction(s, pg, item, true) },
		OnArchiveSession:   func(item bizworkspace.SessionItem) { pg.setSessionArchived(s, item, true) },
		OnUnarchiveSession: func(item bizworkspace.SessionItem) { pg.setSessionArchived(s, item, false) },
		OnCloseSession:     func(item bizworkspace.SessionItem) { handleProjectsSidebarCloseSession(s, pg, item) },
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
	viewingArchived := pg.viewingArchivedSessionID
	archivedSet := make(map[string]bool)
	if s != nil && s.Bridge != nil {
		for _, bs := range s.Bridge.Sessions().Sessions {
			if bs.Phase.Tag != protocol.PhaseKindClosed && pg.isSessionArchivedLocked(bs) {
				archivedSet[string(bs.Id)] = true
			}
		}
	}
	for sid, on := range pg.optimisticArchived {
		if on {
			archivedSet[sid] = true
		}
	}
	pg.mu.Unlock()

	out := make([]bizworkspace.SessionItem, 0, len(sessions))
	for idx, sw := range sessions {
		sid := sw.SessionID()
		if sid != "" && (sid == viewingArchived || archivedSet[sid]) {
			continue
		}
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

func readProjectsSidebarArchivedSessions(s *shell.Shell, pg *Page, syncAndHydrate func() *RepoEntry) []bizworkspace.SessionItem {
	_ = syncAndHydrate()
	if pg.domains != nil && pg.domains.NavRev != nil {
		_ = pg.domains.NavRev.Get()
	}
	if s != nil {
		shell.TrackSeqSig(s.SessionsSeq)
		s.TrackRev()
	}
	if s == nil || s.Bridge == nil {
		return nil
	}
	zh := s.Locale == protocol.LocaleZh
	bridgeSessions := s.Bridge.Sessions().Sessions

	pg.mu.Lock()
	idx := indexRepoEntries(pg.Repos)
	type archivedRow struct {
		archivedAt int64
		item       bizworkspace.SessionItem
	}
	var rows []archivedRow
	for _, sess := range bridgeSessions {
		if sess.Phase.Tag == protocol.PhaseKindClosed || !pg.isSessionArchivedLocked(sess) {
			continue
		}
		sid := string(sess.Id)
		if sid == "" {
			continue
		}
		var repo *RepoEntry
		if sess.ProjectId != nil && *sess.ProjectId != "" {
			repo = idx.byProjectID[*sess.ProjectId]
		}
		var cwd string
		if sess.Cwd != nil && strings.TrimSpace(*sess.Cwd) != "" {
			cwd = filepath.Clean(strings.TrimSpace(*sess.Cwd))
			if repo == nil {
				repo = idx.byPath[cwd]
			}
		}
		repoID, repoName := "", ""
		if repo != nil {
			repoID, repoName = repo.ID, repo.Name
			if cwd == "" {
				cwd = repo.Path
			}
		} else if cwd != "" {
			repoName = filepath.Base(cwd)
		}
		var ts int64
		if sess.Archived != nil {
			ts = *sess.Archived
		}
		rows = append(rows, archivedRow{
			archivedAt: ts,
			item: bizworkspace.SessionItem{
				RowKey:    sid,
				RepoID:    repoID,
				RepoName:  repoName,
				SessionID: sid,
				CWD:       cwd,
				Runtime:   sess.Runtime,
				Title:     sessionDisplayTitle(sess),
				Archived:  true,
				LocaleZh:  zh,
			},
		})
	}
	pg.mu.Unlock()

	slices.SortFunc(rows, func(a, b archivedRow) int {
		if c := cmp.Compare(b.archivedAt, a.archivedAt); c != 0 {
			return c
		}
		return cmp.Compare(b.item.SessionID, a.item.SessionID)
	})
	out := make([]bizworkspace.SessionItem, len(rows))
	for i := range rows {
		rows[i].item.SessionIdx = i
		out[i] = rows[i].item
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
	if item.Archived && item.SessionID != "" {
		if pg.viewingArchivedSessionID == item.SessionID {
			pg.viewingArchivedSessionID = ""
		}
		delete(pg.optimisticArchived, item.SessionID)
		for _, r := range pg.Repos {
			r.Layout.CloseSession(item.SessionID)
		}
		tg := pg.ensureTasksLocked()
		pg.mu.Unlock()
		pg.bumpDomains(s, DomainAll)
		if s != nil && s.Bridge != nil {
			callClose := func() {
				rpcCtx, cancel := serverCallTimeout()
				defer cancel()
				_, _ = s.Bridge.Call(rpcCtx, protocol.EndpointSessionCloseWorkspace.Op(), protocol.SessionCloseWorkspaceInput{Id: item.SessionID})
			}
			if platform.IsAppRunning() {
				tg.Go("close-archived-session-"+item.SessionID, func(context.Context) {
					callClose()
					pg.wakeFromBackground(s)
				})
			} else {
				callClose()
			}
		}
		return
	}
	pg.mu.Unlock()
	if repo := pg.repoByID(item.RepoID); repo != nil {
		pg.archiveSessionWithUndo(s, repo, item.RowKey, item.SessionID)
	}
}

func (pg *Page) resolveRepoForItemLocked(item bizworkspace.SessionItem) *RepoEntry {
	if item.RepoID != "" {
		for _, r := range pg.Repos {
			if r.ID == item.RepoID {
				return r
			}
		}
	}
	if clean := strings.TrimSpace(item.CWD); clean != "" {
		clean = filepath.Clean(clean)
		for _, r := range pg.Repos {
			if r.Path != "" && filepath.Clean(r.Path) == clean {
				return r
			}
		}
	}
	return pg.activeRepoLocked()
}

func (pg *Page) openArchivedSession(s *shell.Shell, item bizworkspace.SessionItem) {
	if item.SessionID == "" {
		return
	}
	pg.mu.Lock()
	repo := pg.resolveRepoForItemLocked(item)
	if repo == nil {
		pg.mu.Unlock()
		return
	}
	if prev := pg.viewingArchivedSessionID; prev != "" && prev != item.SessionID {
		for _, r := range pg.Repos {
			r.Layout.CloseSession(prev)
		}
	}
	pg.viewingArchivedSessionID = item.SessionID
	if repo.Layout.SessionPtr(item.SessionID) == nil {
		cwd := item.CWD
		if cwd == "" {
			cwd = repo.Path
		}
		rt := item.Runtime
		if rt == "" {
			rt = "antigravity"
		}
		title := item.Title
		repo.Layout.OpenChatSession(item.SessionID, rt, cwd, &title)
	}
	pg.mu.Unlock()
	pg.activateSession(s, repo, item.SessionID, item.SessionID, item.CWD, item.Runtime, false)
}

func (pg *Page) setSessionArchived(s *shell.Shell, item bizworkspace.SessionItem, archived bool) {
	if item.SessionID == "" {
		if archived {
			handleProjectsSidebarCloseSession(s, pg, item)
		}
		return
	}
	sid := item.SessionID
	pg.mu.Lock()
	pg.SessionMenuOpenID = ""
	if pg.optimisticArchived == nil {
		pg.optimisticArchived = make(map[string]bool)
	}
	pg.optimisticArchived[sid] = archived
	repo := pg.resolveRepoForItemLocked(item)
	var nextSID, nextRT, nextDraft, nextFile string
	switchedAfterArchive := false
	if archived {
		if pg.viewingArchivedSessionID == sid {
			pg.viewingArchivedSessionID = ""
		}
		if repo != nil {
			wasActive := repo.Layout.ActiveSessionPtr() != nil && repo.Layout.ActiveSessionPtr().SessionID() == sid
			repo.Layout.CloseSession(sid)
			if len(repo.Layout.Sessions) == 0 {
				repo.Layout.OpenChatSession("", pg.defaultSessionUILocked("").ActiveRuntime, repo.Path, new("Antigravity"))
			}
			if wasActive {
				if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
					nextSID, nextRT = sw.SessionID(), sw.Runtime
				}
				nextDraft, nextFile = pg.restoreSessionUILocked(pg.sessionKeyForRepoSessionLocked(repo, nextSID), nextRT)
				switchedAfterArchive = true
			}
		}
	} else {
		if pg.viewingArchivedSessionID == sid {
			pg.viewingArchivedSessionID = ""
		}
		if repo != nil {
			pg.ExpandedRepos[repo.ID] = true
			if repo.Layout.SessionPtr(sid) == nil {
				cwd := item.CWD
				if cwd == "" {
					cwd = repo.Path
				}
				rt := item.Runtime
				if rt == "" {
					rt = "antigravity"
				}
				title := item.Title
				repo.Layout.OpenChatSession(sid, rt, cwd, &title)
			}
		}
	}
	tg := pg.ensureTasksLocked()
	pg.mu.Unlock()

	if archived {
		if switchedAfterArchive {
			pg.notifySelectSession(nextSID)
			pg.applyRestoredSessionSignals(nextDraft, nextFile)
			pg.hydrateRestoredSessionFilesAsync(s, repo)
		}
		pg.schedulePersistProjectsState(s)
		pg.markViewDirty(s)
		if s != nil {
			captured := item
			captured.Archived = true
			s.NotifyUndo(locales.ProjectsSessionArchived(), captured.Title, "", 5*time.Second, func() {
				pg.setSessionArchived(s, captured, false)
			})
		}
	} else if repo != nil {
		pg.activateSession(s, repo, sid, sid, item.CWD, item.Runtime, false)
		pg.schedulePersistProjectsState(s)
		pg.markViewDirty(s)
	} else {
		pg.markViewDirty(s)
	}

	if s == nil || s.Bridge == nil {
		return
	}
	dispatch := func() {
		rpcCtx, cancel := serverCallTimeout()
		defer cancel()
		_, err := s.Bridge.Call(rpcCtx, protocol.EndpointSessionArchiveSet.Op(), protocol.OnSet{Id: sid, On: archived})
		if err != nil {
			pg.mu.Lock()
			delete(pg.optimisticArchived, sid)
			pg.mu.Unlock()
			if s != nil {
				s.NotifyError(locales.ProjectsArchiveSession(), err)
			}
		}
	}
	if platform.IsAppRunning() {
		tg.Go("session-archive-set-"+sid, func(context.Context) {
			dispatch()
			pg.wakeFromBackground(s)
		})
		return
	}
	dispatch()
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
