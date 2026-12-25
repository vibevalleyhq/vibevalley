package projects

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/gui/components/ide"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) isSessionArchivedLocked(sess protocol.SessionView) bool {
	if pg.optimisticArchived != nil {
		if want, ok := pg.optimisticArchived[string(sess.Id)]; ok {
			return want
		}
	}
	return sess.Archived != nil
}

func (pg *Page) reconcileArchivedBridgeSessionsLocked(sessions []protocol.SessionView) {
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

func readProjectsSidebarSessions(
	s *state.App,
	pg *Page,
	repoID string,
	syncAndHydrate func() *RepoEntry,
) []ide.SessionItem {
	_ = syncAndHydrate()
	if pg.domains != nil {
		state.TrackLocal(pg.domains.NavRev)
	}
	s.TrackSlices(protocol.SliceMaskSessions)
	repo := pg.repoByID(repoID)
	if repo == nil {
		return nil
	}
	zh := s != nil && s.Locale == protocol.LocaleZh
	sessions := append([]workspace.SessionWorkspace(nil), repo.Layout.Sessions...)
	worktrees := append([]WorktreeItem(nil), repo.Worktrees...)
	workingMap := pg.busySessionMapLocked()
	viewingArchived := pg.viewingArchivedSessionID
	archivedSet := make(map[string]bool)
	for _, bs := range sessionsSliceOf(s).Sessions {
		if bs.Phase.Tag != protocol.PhaseKindClosed && pg.isSessionArchivedLocked(bs) {
			archivedSet[string(bs.Id)] = true
		}
	}
	for sid, on := range pg.optimisticArchived {
		if on {
			archivedSet[sid] = true
		}
	}

	out := make([]ide.SessionItem, 0, len(sessions))
	for idx, sw := range sessions {
		sid := sw.SessionID()
		if sid != "" && (sid == viewingArchived || archivedSet[sid]) {
			continue
		}
		rowKey := sw.Key()
		if rowKey == "" {
			rowKey = fmt.Sprintf("%s-%d", repo.ID, idx)
		}
		rt := sw.Runtime
		title := "Antigravity"
		if sw.Title != nil && *sw.Title != "" {
			title = *sw.Title
		} else if isPiRuntime(rt) {
			title = "Pi"
		} else if isDSHRuntime(rt) {
			title = "DeepSeek Harness"
		} else if rt != "" && rt != "antigravity" && rt != "agy" {
			title = rt
		}
		out = append(out, ide.SessionItem{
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
}

func readProjectsSidebarArchivedSessions(
	s *state.App,
	pg *Page,
	syncAndHydrate func() *RepoEntry,
) []ide.SessionItem {
	_ = syncAndHydrate()
	if pg.domains != nil {
		state.TrackLocal(pg.domains.NavRev)
	}
	s.TrackSlices(protocol.SliceMaskSessions)
	if s == nil {
		return nil
	}
	zh := s.Locale == protocol.LocaleZh
	bridgeSessions := sessionsSliceOf(s).Sessions

	byPath := make(map[string]*RepoEntry, len(pg.Repos))
	byProjectID := make(map[protocol.ProjectId]*RepoEntry, len(pg.Repos))
	for _, r := range pg.Repos {
		if r.Path != "" {
			byPath[filepath.Clean(r.Path)] = r
		}
		if r.ProjectID != "" {
			byProjectID[r.ProjectID] = r
		}
	}

	type archivedRow struct {
		archivedAt int64
		item       ide.SessionItem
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
			repo = byProjectID[*sess.ProjectId]
		}
		var cwd string
		if sess.Cwd != nil && strings.TrimSpace(*sess.Cwd) != "" {
			cwd = filepath.Clean(strings.TrimSpace(*sess.Cwd))
			if repo == nil {
				repo = byPath[cwd]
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
			item: ide.SessionItem{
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

	slices.SortFunc(rows, func(a, b archivedRow) int {
		if c := cmp.Compare(b.archivedAt, a.archivedAt); c != 0 {
			return c
		}
		return cmp.Compare(b.item.SessionID, a.item.SessionID)
	})
	out := make([]ide.SessionItem, len(rows))
	for i := range rows {
		rows[i].item.SessionIdx = i
		out[i] = rows[i].item
	}
	return out
}

func (pg *Page) resolveRepoForItemLocked(item ide.SessionItem) *RepoEntry {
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

func (pg *Page) handleCloseArchivedSession(s *state.App, sid string) {
	if pg.viewingArchivedSessionID == sid {
		pg.viewingArchivedSessionID = ""
	}
	delete(pg.optimisticArchived, sid)
	for _, r := range pg.Repos {
		r.Layout.CloseSession(sid)
	}
	pg.bumpDomains(s, DomainAll)
	if s != nil {
		s.CallOpVoid("close-archived-session-"+sid, 2*time.Second, protocol.OpSessionCloseWorkspace, protocol.SessionCloseWorkspaceInput{Id: sid}, func(_ error) {
			pg.bumpDomains(s, DomainAll)
		})
	}
}

func (pg *Page) openArchivedSession(s *state.App, item ide.SessionItem) {
	if item.SessionID == "" {
		return
	}
	repo := pg.resolveRepoForItemLocked(item)
	if repo == nil {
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
	pg.activateSession(s, repo, item.SessionID, item.SessionID, item.CWD, item.Runtime, false)
}

func (pg *Page) setSessionArchived(s *state.App, item ide.SessionItem, archived bool) {
	if item.SessionID == "" {
		if archived {
			pg.setSessionMenuOpen("")
			if repo := pg.repoByID(item.RepoID); repo != nil {
				pg.archiveSessionWithUndo(s, repo, item.RowKey, item.SessionID)
			}
		}
		return
	}
	sid := item.SessionID
	pg.setSessionMenuOpen("")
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

	if archived {
		if switchedAfterArchive {
			pg.applyRestoredSessionSignals(nextDraft, nextFile)
			pg.hydrateRestoredSessionFilesAsync(s, repo)
		}
		pg.schedulePersistProjectsState(s)
		pg.bumpDomains(s, DomainAll)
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
		pg.bumpDomains(s, DomainAll)
	} else {
		pg.bumpDomains(s, DomainAll)
	}

	if s == nil {
		return
	}
	s.CallOpVoid("session-archive-set-"+sid, 2*time.Second, protocol.OpSessionArchiveSet, protocol.OnSet{Id: sid, On: archived}, func(err error) {
		if err != nil {
			delete(pg.optimisticArchived, sid)
			s.NotifyError(locales.ProjectsArchiveSession(), err)
			pg.bumpDomains(s, DomainAll)
		}
	})
}
