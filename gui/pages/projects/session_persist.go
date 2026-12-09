package projects

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

func (pg *Page) defaultSessionUILocked(fallbackRuntime string) *SessionUIState {
	rt := strings.TrimSpace(fallbackRuntime)
	var defModel string
	if rt == "" {
		rt, defModel = PickPreferredRuntime(pg.Runtimes, "", false)
	} else {
		for _, r := range pg.Runtimes {
			if strings.EqualFold(r.Id, rt) || (IsAntigravityRuntime(r.Id) && IsAntigravityRuntime(rt)) {
				defModel = defaultModelForRuntimeInfo(r)
				break
			}
		}
	}
	return &SessionUIState{
		LayoutInitialized:    true,
		RightPaneOpen:        true,
		ActiveRightTab:       RightTabFiles,
		RightPaneWidth:       376,
		DiffMode:             widgets.DiffUnified,
		SwarmTab:             "overview",
		ActiveRuntime:        rt,
		ActiveModel:          defModel,
		ActiveEffort:         "medium",
		ActivePermissionMode: protocol.SessionPermissionModeAsk,
		CopiedKeys:           make(map[string]bool),
		ChatExpandedKeys:     make(map[string]bool),
		ExpandedTreeDirs:     make(map[string]bool),
	}
}

func (pg *Page) syncDraftIndexLocked(repo *RepoEntry, sid, draft string) {
	if repo == nil {
		return
	}
	if pg.DraftBySessionID == nil {
		pg.DraftBySessionID = make(map[string]string)
	}
	dk := sessionDraftKey(repo, sid)
	if strings.TrimSpace(draft) == "" {
		delete(pg.DraftBySessionID, dk)
	} else {
		pg.DraftBySessionID[dk] = draft
	}
}

func (pg *Page) saveActiveSessionUILocked(draft string) {
	key := pg.ActiveSessionUIKey
	if key == "" {
		key = pg.activeSessionKeyLocked()
	}
	if key == "" {
		return
	}
	pg.ensureSessionUIMapLocked()
	if repo := pg.activeRepoLocked(); repo != nil {
		var sid string
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
		// Only mirror onto activeRepo's draft index when ActiveSessionUIKey still belongs to activeRepo.
		if key == pg.sessionKeyForRepoSessionLocked(repo, sid) {
			pg.syncDraftIndexLocked(repo, sid, draft)
		}
	}
	rightW := float32(376)
	if pg.RightPaneWidth != nil {
		if w := pg.RightPaneWidth.Peek(); w > 0 {
			rightW = w
		}
	}
	activeTab := pg.ActiveRightTab
	if activeTab == "" {
		activeTab = RightTabFiles
	}
	swarmTab := pg.SwarmTab
	if swarmTab == "" {
		swarmTab = "overview"
	}
	pg.SessionUI[key] = &SessionUIState{
		LayoutInitialized:    true,
		RightPaneOpen:        pg.RightPaneOpen,
		ActiveRightTab:       activeTab,
		RightPaneWidth:       rightW,
		DiffMode:             pg.DiffMode,
		DiffOldText:          pg.DiffOldText,
		DiffNewText:          pg.DiffNewText,
		SelectedCommitHash:   pg.SelectedCommitHash,
		SelectedCommitDiff:   pg.SelectedCommitDiff,
		ExpandedTreeDirs:     cloneBoolMap(pg.ExpandedTreeDirs),
		TaskHudOpen:          pg.TaskHudOpen,
		TaskHudPinned:        pg.TaskHudPinned,
		SwarmOpen:            pg.SwarmOpen,
		SwarmTab:             swarmTab,
		SwarmSelectedMember:  pg.SwarmSelectedMember,
		Draft:                draft,
		QueuedPrompts:        append([]string(nil), pg.QueuedPrompts...),
		PendingAttachments:   append([]string(nil), pg.PendingAttachments...),
		PendingAttachNames:   append([]string(nil), pg.PendingAttachNames...),
		ActiveRuntime:        pg.ActiveRuntime,
		ActiveAgentID:        pg.ActiveAgentID,
		ActiveModel:          pg.ActiveModel,
		ActiveEffort:         pg.ActiveEffort,
		ActivePermissionMode: pg.ActivePermissionMode,
		UserPickedRuntime:    pg.UserPickedRuntime,
		ActiveChildConvID:    pg.ActiveChildConvID,
		CopiedKeys:           cloneBoolMap(pg.CopiedKeys),
		ChatExpandedKeys:     cloneBoolMap(pg.ChatExpandedKeys),
		EditingSeq:           pg.EditingSeq,
		EditingPreview:       pg.EditingPreview,
		HistoryIdx:           pg.HistoryIdx,
		HistorySavedDraft:    pg.HistorySavedDraft,
		RightTerminals:       append([]RightTerminalTab(nil), pg.RightTerminals...),
		ActiveRightTermID:    pg.ActiveRightTermID,
		OpenFiles:            append([]RightOpenFile(nil), pg.OpenFiles...),
		ActiveOpenFile:       pg.ActiveOpenFile,
		SelectedFilePath:     pg.SelectedFilePath,
		SelectedFileLang:     pg.SelectedFileLang,
		SelectedFileContent:  pg.SelectedFileContent,
		SelectedFileError:    pg.SelectedFileError,
		SelectedDiffPath:     pg.SelectedDiffPath,
		SelectedDiffStaged:   pg.SelectedDiffStaged,
	}
	pg.markProjectsPersistDirtyLocked()
}

func (pg *Page) restoreSessionUILocked(key, fallbackRuntime string) (string, string) {
	pg.ensureSessionUIMapLocked()
	ui, ok := pg.SessionUI[key]
	if !ok || ui == nil {
		ui = pg.defaultSessionUILocked(fallbackRuntime)
		if key != "" {
			pg.SessionUI[key] = ui
		}
	}
	if !ui.LayoutInitialized {
		ui.LayoutInitialized = true
		ui.RightPaneOpen = true
		if ui.ActiveRightTab == "" {
			ui.ActiveRightTab = RightTabFiles
		}
		if ui.RightPaneWidth <= 0 {
			ui.RightPaneWidth = 376
		}
		if ui.SwarmTab == "" {
			ui.SwarmTab = "overview"
		}
	}
	if fallbackRuntime != "" && ui.ActiveRuntime == "" && !ui.UserPickedRuntime {
		ui.ActiveRuntime = fallbackRuntime
	}
	pg.ActiveSessionUIKey = key
	pg.RightPaneOpen = ui.RightPaneOpen
	if ui.ActiveRightTab != "" {
		pg.ActiveRightTab = ui.ActiveRightTab
	} else {
		pg.ActiveRightTab = RightTabFiles
	}
	if ui.RightPaneWidth > 0 {
		pg.pendingRightPaneWidth = ui.RightPaneWidth
	} else {
		pg.pendingRightPaneWidth = 376
	}
	pg.DiffMode = ui.DiffMode
	pg.DiffOldText = ui.DiffOldText
	pg.DiffNewText = ui.DiffNewText
	pg.SelectedCommitHash = ui.SelectedCommitHash
	pg.SelectedCommitDiff = ui.SelectedCommitDiff
	pg.ExpandedTreeDirs = cloneBoolMap(ui.ExpandedTreeDirs)
	pg.TaskHudOpen = ui.TaskHudOpen
	pg.TaskHudPinned = ui.TaskHudPinned
	pg.SwarmOpen = ui.SwarmOpen
	if ui.SwarmTab != "" {
		pg.SwarmTab = ui.SwarmTab
	} else {
		pg.SwarmTab = "overview"
	}
	pg.SwarmSelectedMember = ui.SwarmSelectedMember

	pg.QueuedPrompts = append([]string(nil), ui.QueuedPrompts...)
	pg.PendingAttachments = append([]string(nil), ui.PendingAttachments...)
	pg.PendingAttachNames = append([]string(nil), ui.PendingAttachNames...)
	pg.ActiveRuntime = ui.ActiveRuntime
	pg.ActiveAgentID = ui.ActiveAgentID
	pg.ActiveModel = ui.ActiveModel
	pg.ActiveEffort = ui.ActiveEffort
	if ui.ActivePermissionMode != "" {
		pg.ActivePermissionMode = ui.ActivePermissionMode
	} else {
		pg.ActivePermissionMode = protocol.SessionPermissionModeAsk
	}
	pg.UserPickedRuntime = ui.UserPickedRuntime
	pg.ActiveChildConvID = ui.ActiveChildConvID
	pg.CopiedKeys = cloneBoolMap(ui.CopiedKeys)
	pg.ChatExpandedKeys = cloneBoolMap(ui.ChatExpandedKeys)
	pg.EditingSeq = ui.EditingSeq
	pg.EditingPreview = ui.EditingPreview
	pg.HistoryIdx = ui.HistoryIdx
	pg.HistoryRecalled = ""
	pg.HistorySavedDraft = ui.HistorySavedDraft
	pg.RightTerminals = append([]RightTerminalTab(nil), ui.RightTerminals...)
	pg.ActiveRightTermID = ui.ActiveRightTermID
	pg.OpenFiles = append([]RightOpenFile(nil), ui.OpenFiles...)
	pg.ActiveOpenFile = ui.ActiveOpenFile
	pg.SelectedFilePath = ui.SelectedFilePath
	pg.SelectedFileLang = ui.SelectedFileLang
	pg.SelectedFileContent = ui.SelectedFileContent
	pg.SelectedFileError = ui.SelectedFileError
	pg.SelectedDiffPath = ui.SelectedDiffPath
	pg.SelectedDiffStaged = ui.SelectedDiffStaged

	if repo := pg.activeRepoLocked(); repo != nil {
		var sid string
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
		dk := sessionDraftKey(repo, sid)
		pg.lastDraftSessionKey = dk
		pg.syncDraftIndexLocked(repo, sid, ui.Draft)
	}
	pg.markProjectsPersistDirtyLocked()
	return ui.Draft, ui.SelectedFilePath
}

func (pg *Page) applyRestoredSessionSignals(nextDraft, nextFile string) {
	pg.mu.Lock()
	rightW := pg.pendingRightPaneWidth
	pg.mu.Unlock()
	if pg.ChatDraft != nil {
		pg.ChatDraft.Set(nextDraft)
	}
	if pg.SelectedFileID != nil {
		pg.SelectedFileID.Set(nextFile)
	}
	if pg.RightPaneWidth != nil && rightW > 0 {
		pg.RightPaneWidth.Set(rightW)
	}
}

func (pg *Page) migratePendingSessionUILocked(oldKey, newSessionID string) {
	if oldKey == "" || newSessionID == "" || strings.HasPrefix(oldKey, "sess:") {
		return
	}
	pg.ensureSessionUIMapLocked()
	newKey := "sess:" + newSessionID
	if ui, ok := pg.SessionUI[oldKey]; ok && ui != nil {
		if _, exists := pg.SessionUI[newKey]; !exists {
			pg.SessionUI[newKey] = ui
		}
		delete(pg.SessionUI, oldKey)
	}
	if pg.ux.PastedSnippets != nil {
		if snips, ok := pg.ux.PastedSnippets[oldKey]; ok && len(snips) > 0 {
			pg.ux.PastedSnippets[newKey] = snips
			delete(pg.ux.PastedSnippets, oldKey)
		}
	}
	if repo := pg.activeRepoLocked(); repo != nil && pg.DraftBySessionID != nil {
		emptyDK := sessionDraftKey(repo, "")
		if d, ok := pg.DraftBySessionID[emptyDK]; ok {
			delete(pg.DraftBySessionID, emptyDK)
			if strings.TrimSpace(d) != "" {
				pg.DraftBySessionID[sessionDraftKey(repo, newSessionID)] = d
			}
		}
	}
	if pg.ActiveSessionUIKey == oldKey {
		pg.ActiveSessionUIKey = newKey
	}
}

func repoKnowsWorktreePathLocked(repo *RepoEntry, cleanCwd string) bool {
	if repo == nil || cleanCwd == "" {
		return false
	}
	normCwd := normalizeWorktreeComparePath(cleanCwd)
	if filepath.Clean(repo.Path) == cleanCwd || normalizeWorktreeComparePath(repo.Path) == normCwd {
		return true
	}
	for _, wt := range repo.Worktrees {
		if filepath.Clean(wt.Path) == cleanCwd ||
			(wt.ResolvedPath != "" && wt.ResolvedPath == cleanCwd) ||
			normalizeWorktreeComparePath(wt.Path) == normCwd ||
			(wt.ResolvedPath != "" && normalizeWorktreeComparePath(wt.ResolvedPath) == normCwd) {
			return true
		}
	}
	return false
}

// activateSession is the unified entry point for switching the active Projects session
// (from sidebar click, keyboard cycle, repo switch, or other-drafts pill).
// It deduplicates event fetches, avoids synchronous os.Stat on the UI thread, and uses
// lightweight AfterSeq delta sync for already-loaded sessions.
func (pg *Page) activateSession(
	s *shell.Shell,
	repo *RepoEntry,
	tabID workspace.TabID,
	sid string,
	cwd string,
	fallbackRuntime string,
	forceDiskRefresh bool,
) {
	if repo == nil {
		return
	}
	curDraft := ""
	if pg.ChatDraft != nil {
		curDraft = pg.ChatDraft.Peek()
	}
	saveSessionScrollMemo(pg, pg.lastFeedScrollSession)

	const (
		fetchNone = iota
		fetchFull
		fetchDelta
	)

	var (
		wtChanged         bool
		repoChanged       bool
		draftBadgeChanged bool
		rightHubChanged   bool
		verifyWorktree    string
		nextDraft         string
		nextFile          string
		fetchMode         int
		afterSeq          int64
		tg                *kitcore.TaskGroup
	)

	pg.mu.Lock()
	prevRepo := pg.activeRepoLocked()
	var prevSID string
	if prevRepo != nil {
		if sw := prevRepo.Layout.ActiveSessionPtr(); sw != nil {
			prevSID = sw.SessionID()
		}
	}
	prevDraftKey := sessionDraftKey(prevRepo, prevSID)
	prevHadDraft := prevRepo != nil && pg.DraftBySessionID[prevDraftKey] != ""
	prevDraftCount := len(pg.DraftBySessionID)
	prevRightFP := pg.rightHubFingerprintLocked()
	repoChanged = pg.ActiveRepoID != repo.ID

	pg.saveActiveSessionUILocked(curDraft)
	pg.ActiveRepoID = repo.ID
	pg.SessionMenuOpenID = ""
	if tabID != 0 {
		repo.Layout.Activate(tabID)
	} else if sid != "" {
		if foundTabID, ok := repo.Layout.FindChatBySessionID(sid); ok {
			repo.Layout.Activate(foundTabID)
		}
	}
	if sessCwd := strings.TrimSpace(cwd); sessCwd != "" {
		cleanCwd := filepath.Clean(sessCwd)
		if filepath.Clean(repo.ActiveWorktree) != cleanCwd {
			if repoKnowsWorktreePathLocked(repo, cleanCwd) {
				repo.ActiveWorktree = cleanCwd
				pg.SelectedCommitHash = ""
				pg.SelectedCommitDiff = ""
				pg.DiffOldText = ""
				pg.DiffNewText = ""
				clear(pg.ExpandedTreeDirs)
				wtChanged = true
			} else if !platform.IsAppRunning() {
				if info, err := os.Stat(cleanCwd); err == nil && info.IsDir() {
					repo.ActiveWorktree = cleanCwd
					pg.SelectedCommitHash = ""
					pg.SelectedCommitDiff = ""
					pg.DiffOldText = ""
					pg.DiffNewText = ""
					clear(pg.ExpandedTreeDirs)
					wtChanged = true
				}
			} else {
				verifyWorktree = cleanCwd
			}
		}
	}
	targetKey := pg.sessionKeyForRepoSessionLocked(repo, sid)
	nextDraft, nextFile = pg.restoreSessionUILocked(targetKey, fallbackRuntime)
	nextHadDraft := prevRepo != nil && pg.DraftBySessionID[prevDraftKey] != ""
	draftBadgeChanged = nextHadDraft != prevHadDraft || len(pg.DraftBySessionID) != prevDraftCount
	rightHubChanged = pg.rightHubFingerprintLocked() != prevRightFP || wtChanged || forceDiskRefresh
	if sid != "" {
		alreadyLoaded := pg.SessionEventsLoaded[sid]
		alreadyLoading := pg.SessionEventsLoading[sid]
		if alreadyLoaded && len(pg.SessionEvents[sid]) > 0 {
			afterSeq = pg.SessionEvents[sid][len(pg.SessionEvents[sid])-1].Seq
		}
		if !alreadyLoading {
			if pg.SessionEventsLoading == nil {
				pg.SessionEventsLoading = make(map[string]bool)
			}
			if !alreadyLoaded {
				pg.SessionEventsLoading[sid] = true
				fetchMode = fetchFull
			} else if afterSeq > 0 {
				pg.SessionEventsLoading[sid] = true
				fetchMode = fetchDelta
			}
		}
	}
	tg = pg.ensureTasksLocked()
	pg.mu.Unlock()

	pg.notifySelectSession(sid)
	pg.applyRestoredSessionSignals(nextDraft, nextFile)
	pg.hydrateRestoredSessionFilesAsync(s, repo)
	pg.schedulePersistProjectsState(s)
	if wtChanged || forceDiskRefresh {
		pg.scheduleRepoDiskRefresh(s, repo)
	}
	if verifyWorktree != "" && platform.IsAppRunning() {
		targetRepo := repo
		targetCwd := verifyWorktree
		tg.Go("projects-verify-worktree-"+repo.ID, func(_ context.Context) {
			if info, err := os.Stat(targetCwd); err != nil || !info.IsDir() {
				return
			}
			pg.mu.Lock()
			changed := filepath.Clean(targetRepo.ActiveWorktree) != targetCwd
			if changed {
				targetRepo.ActiveWorktree = targetCwd
				if pg.ActiveRepoID == targetRepo.ID {
					pg.SelectedCommitHash = ""
					pg.SelectedCommitDiff = ""
					pg.DiffOldText = ""
					pg.DiffNewText = ""
					clear(pg.ExpandedTreeDirs)
				}
			}
			pg.mu.Unlock()
			if changed {
				pg.scheduleRepoDiskRefresh(s, targetRepo)
			}
		})
	}
	if sid != "" {
		if platform.IsAppRunning() {
			switch fetchMode {
			case fetchFull:
				tg.Go("projects-session-events-"+sid, func(_ context.Context) {
					_, _ = pg.fetchSessionEventsAndWake(s, sid)
				})
			case fetchDelta:
				seq := afterSeq
				tg.Go("projects-session-delta-"+sid, func(_ context.Context) {
					pg.fetchSessionEventsDeltaAndWake(s, sid, seq)
				})
			}
		} else {
			if fetchMode == fetchFull {
				pg.loadSessionEventsRPC(s, sid)
			}
			if fetchMode != fetchNone {
				pg.mu.Lock()
				delete(pg.SessionEventsLoading, sid)
				pg.mu.Unlock()
			}
		}
	}
	mask := DomainFeed | DomainComposer
	if repoChanged || draftBadgeChanged {
		mask |= DomainNav
	}
	if rightHubChanged {
		mask |= DomainRightHub
	}
	pg.bumpDomains(s, mask)
}

func (pg *Page) switchActiveSessionWithDraft(s *shell.Shell, repo *RepoEntry, sid, fallbackRuntime string) {
	curDraft := ""
	if pg.ChatDraft != nil {
		curDraft = pg.ChatDraft.Peek()
	}
	pg.mu.Lock()
	pg.saveActiveSessionUILocked(curDraft)
	if repo != nil {
		pg.ActiveRepoID = repo.ID
		if sid != "" {
			if tabID, ok := repo.Layout.FindChatBySessionID(sid); ok {
				repo.Layout.Activate(tabID)
			}
		}
	}
	targetKey := pg.sessionKeyForRepoSessionLocked(repo, sid)
	nextDraft, nextFile := pg.restoreSessionUILocked(targetKey, fallbackRuntime)
	pg.mu.Unlock()

	pg.notifySelectSession(sid)
	pg.applyRestoredSessionSignals(nextDraft, nextFile)
	pg.hydrateRestoredSessionFilesAsync(s, repo)
	pg.schedulePersistProjectsState(s)
}

func (pg *Page) recordActiveDraftChanged(s *shell.Shell, val string) {
	pg.mu.Lock()
	repo := pg.activeRepoLocked()
	var sid string
	if repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
	}
	activeKey := pg.ActiveSessionUIKey
	if activeKey == "" {
		activeKey = pg.sessionKeyForRepoSessionLocked(repo, sid)
		pg.ActiveSessionUIKey = activeKey
	}
	pg.ensureSessionUIMapLocked()
	if activeKey != "" {
		ui := pg.SessionUI[activeKey]
		if ui == nil {
			ui = pg.defaultSessionUILocked(pg.ActiveRuntime)
			pg.SessionUI[activeKey] = ui
		}
		ui.Draft = val
	}
	pg.syncDraftIndexLocked(repo, sid, val)
	pg.lastDraftSessionKey = sessionDraftKey(repo, sid)
	if trimmed := strings.TrimSpace(val); trimmed != "" && !strings.HasPrefix(trimmed, "/") {
		pg.ux.LastNonSlashDraft = val
	}
	if pg.HistoryIdx > 0 && val != pg.HistoryRecalled {
		pg.HistoryIdx = 0
		pg.HistoryRecalled = ""
	}
	pg.markProjectsPersistDirtyLocked()
	pg.mu.Unlock()
	pg.schedulePersistProjectsState(s)
}

func (pg *Page) clearComposerForTargetLocked(repo *RepoEntry, sid, targetKey string) {
	if ui := pg.SessionUI[targetKey]; ui != nil {
		ui.PendingAttachments, ui.PendingAttachNames, ui.EditingSeq, ui.EditingPreview, ui.Draft = nil, nil, 0, "", ""
	}
	if pg.ActiveSessionUIKey == "" || pg.ActiveSessionUIKey == targetKey {
		pg.PendingAttachments, pg.PendingAttachNames, pg.EditingSeq, pg.EditingPreview = nil, nil, 0, ""
	}
	pg.syncDraftIndexLocked(repo, sid, "")
	if pg.ux.PastedSnippets != nil {
		delete(pg.ux.PastedSnippets, targetKey)
	}
	pg.markProjectsPersistDirtyLocked()
}
