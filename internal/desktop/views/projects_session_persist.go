package views

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/desktop/workspace"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

func (st *projectsViewState) defaultSessionUILocked(fallbackRuntime string) *projectSessionUIState {
	rt := strings.TrimSpace(fallbackRuntime)
	var defModel string
	if rt == "" {
		rt, defModel = PickPreferredRuntime(st.Runtimes, "", false)
	} else {
		for _, r := range st.Runtimes {
			if strings.EqualFold(r.Id, rt) || (IsAntigravityRuntime(r.Id) && IsAntigravityRuntime(rt)) {
				defModel = defaultModelForRuntimeInfo(r)
				break
			}
		}
	}
	return &projectSessionUIState{
		LayoutInitialized:    true,
		RightPaneOpen:        true,
		ActiveRightTab:       rightTabFiles,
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

func (st *projectsViewState) syncDraftIndexLocked(repo *projectRepoEntry, sid, draft string) {
	if repo == nil {
		return
	}
	if st.DraftBySessionID == nil {
		st.DraftBySessionID = make(map[string]string)
	}
	dk := sessionDraftKey(repo, sid)
	if strings.TrimSpace(draft) == "" {
		delete(st.DraftBySessionID, dk)
	} else {
		st.DraftBySessionID[dk] = draft
	}
}

func (st *projectsViewState) saveActiveSessionUILocked(draft string) {
	key := st.ActiveSessionUIKey
	if key == "" {
		key = st.activeSessionKeyLocked()
	}
	if key == "" {
		return
	}
	st.ensureSessionUIMapLocked()
	if repo := st.activeRepoLocked(); repo != nil {
		var sid string
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
		// Only mirror onto activeRepo's draft index when ActiveSessionUIKey still belongs to activeRepo.
		if key == st.sessionKeyForRepoSessionLocked(repo, sid) {
			st.syncDraftIndexLocked(repo, sid, draft)
		}
	}
	rightW := float32(376)
	if st.RightPaneWidth != nil {
		if w := st.RightPaneWidth.Peek(); w > 0 {
			rightW = w
		}
	}
	activeTab := st.ActiveRightTab
	if activeTab == "" {
		activeTab = rightTabFiles
	}
	swarmTab := st.SwarmTab
	if swarmTab == "" {
		swarmTab = "overview"
	}
	st.SessionUI[key] = &projectSessionUIState{
		LayoutInitialized:    true,
		RightPaneOpen:        st.RightPaneOpen,
		ActiveRightTab:       activeTab,
		RightPaneWidth:       rightW,
		DiffMode:             st.DiffMode,
		DiffOldText:          st.DiffOldText,
		DiffNewText:          st.DiffNewText,
		SelectedCommitHash:   st.SelectedCommitHash,
		SelectedCommitDiff:   st.SelectedCommitDiff,
		ExpandedTreeDirs:     cloneBoolMap(st.ExpandedTreeDirs),
		TaskHudOpen:          st.TaskHudOpen,
		TaskHudPinned:        st.TaskHudPinned,
		SwarmOpen:            st.SwarmOpen,
		SwarmTab:             swarmTab,
		SwarmSelectedMember:  st.SwarmSelectedMember,
		Draft:                draft,
		QueuedPrompts:        append([]string(nil), st.QueuedPrompts...),
		PendingAttachments:   append([]string(nil), st.PendingAttachments...),
		PendingAttachNames:   append([]string(nil), st.PendingAttachNames...),
		ActiveRuntime:        st.ActiveRuntime,
		ActiveAgentID:        st.ActiveAgentID,
		ActiveModel:          st.ActiveModel,
		ActiveEffort:         st.ActiveEffort,
		ActivePermissionMode: st.ActivePermissionMode,
		UserPickedRuntime:    st.UserPickedRuntime,
		ActiveChildConvID:    st.ActiveChildConvID,
		CopiedKeys:           cloneBoolMap(st.CopiedKeys),
		ChatExpandedKeys:     cloneBoolMap(st.ChatExpandedKeys),
		EditingSeq:           st.EditingSeq,
		EditingPreview:       st.EditingPreview,
		HistoryIdx:           st.HistoryIdx,
		HistorySavedDraft:    st.HistorySavedDraft,
		RightTerminals:       append([]rightTerminalTab(nil), st.RightTerminals...),
		ActiveRightTermID:    st.ActiveRightTermID,
		OpenFiles:            append([]rightOpenFile(nil), st.OpenFiles...),
		ActiveOpenFile:       st.ActiveOpenFile,
		SelectedFilePath:     st.SelectedFilePath,
		SelectedFileLang:     st.SelectedFileLang,
		SelectedFileContent:  st.SelectedFileContent,
		SelectedFileError:    st.SelectedFileError,
		SelectedDiffPath:     st.SelectedDiffPath,
		SelectedDiffStaged:   st.SelectedDiffStaged,
	}
	st.markProjectsPersistDirtyLocked()
}

func (st *projectsViewState) restoreSessionUILocked(key, fallbackRuntime string) (string, string) {
	st.ensureSessionUIMapLocked()
	ui, ok := st.SessionUI[key]
	if !ok || ui == nil {
		ui = st.defaultSessionUILocked(fallbackRuntime)
		if key != "" {
			st.SessionUI[key] = ui
		}
	}
	if !ui.LayoutInitialized {
		ui.LayoutInitialized = true
		ui.RightPaneOpen = true
		if ui.ActiveRightTab == "" {
			ui.ActiveRightTab = rightTabFiles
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
	st.ActiveSessionUIKey = key
	st.RightPaneOpen = ui.RightPaneOpen
	if ui.ActiveRightTab != "" {
		st.ActiveRightTab = ui.ActiveRightTab
	} else {
		st.ActiveRightTab = rightTabFiles
	}
	if ui.RightPaneWidth > 0 {
		st.pendingRightPaneWidth = ui.RightPaneWidth
	} else {
		st.pendingRightPaneWidth = 376
	}
	st.DiffMode = ui.DiffMode
	st.DiffOldText = ui.DiffOldText
	st.DiffNewText = ui.DiffNewText
	st.SelectedCommitHash = ui.SelectedCommitHash
	st.SelectedCommitDiff = ui.SelectedCommitDiff
	st.ExpandedTreeDirs = cloneBoolMap(ui.ExpandedTreeDirs)
	st.TaskHudOpen = ui.TaskHudOpen
	st.TaskHudPinned = ui.TaskHudPinned
	st.SwarmOpen = ui.SwarmOpen
	if ui.SwarmTab != "" {
		st.SwarmTab = ui.SwarmTab
	} else {
		st.SwarmTab = "overview"
	}
	st.SwarmSelectedMember = ui.SwarmSelectedMember

	st.QueuedPrompts = append([]string(nil), ui.QueuedPrompts...)
	st.PendingAttachments = append([]string(nil), ui.PendingAttachments...)
	st.PendingAttachNames = append([]string(nil), ui.PendingAttachNames...)
	st.ActiveRuntime = ui.ActiveRuntime
	st.ActiveAgentID = ui.ActiveAgentID
	st.ActiveModel = ui.ActiveModel
	st.ActiveEffort = ui.ActiveEffort
	if ui.ActivePermissionMode != "" {
		st.ActivePermissionMode = ui.ActivePermissionMode
	} else {
		st.ActivePermissionMode = protocol.SessionPermissionModeAsk
	}
	st.UserPickedRuntime = ui.UserPickedRuntime
	st.ActiveChildConvID = ui.ActiveChildConvID
	st.CopiedKeys = cloneBoolMap(ui.CopiedKeys)
	st.ChatExpandedKeys = cloneBoolMap(ui.ChatExpandedKeys)
	st.EditingSeq = ui.EditingSeq
	st.EditingPreview = ui.EditingPreview
	st.HistoryIdx = ui.HistoryIdx
	st.HistoryRecalled = ""
	st.HistorySavedDraft = ui.HistorySavedDraft
	st.RightTerminals = append([]rightTerminalTab(nil), ui.RightTerminals...)
	st.ActiveRightTermID = ui.ActiveRightTermID
	st.OpenFiles = append([]rightOpenFile(nil), ui.OpenFiles...)
	st.ActiveOpenFile = ui.ActiveOpenFile
	st.SelectedFilePath = ui.SelectedFilePath
	st.SelectedFileLang = ui.SelectedFileLang
	st.SelectedFileContent = ui.SelectedFileContent
	st.SelectedFileError = ui.SelectedFileError
	st.SelectedDiffPath = ui.SelectedDiffPath
	st.SelectedDiffStaged = ui.SelectedDiffStaged

	if repo := st.activeRepoLocked(); repo != nil {
		var sid string
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
		dk := sessionDraftKey(repo, sid)
		st.lastDraftSessionKey = dk
		st.syncDraftIndexLocked(repo, sid, ui.Draft)
	}
	st.markProjectsPersistDirtyLocked()
	return ui.Draft, ui.SelectedFilePath
}

func (st *projectsViewState) applyRestoredSessionSignals(nextDraft, nextFile string) {
	st.mu.Lock()
	rightW := st.pendingRightPaneWidth
	st.mu.Unlock()
	if st.ChatDraft != nil {
		st.ChatDraft.Set(nextDraft)
	}
	if st.SelectedFileID != nil {
		st.SelectedFileID.Set(nextFile)
	}
	if st.RightPaneWidth != nil && rightW > 0 {
		st.RightPaneWidth.Set(rightW)
	}
}

func (st *projectsViewState) migratePendingSessionUILocked(oldKey, newSessionID string) {
	if oldKey == "" || newSessionID == "" || strings.HasPrefix(oldKey, "sess:") {
		return
	}
	st.ensureSessionUIMapLocked()
	newKey := "sess:" + newSessionID
	if ui, ok := st.SessionUI[oldKey]; ok && ui != nil {
		if _, exists := st.SessionUI[newKey]; !exists {
			st.SessionUI[newKey] = ui
		}
		delete(st.SessionUI, oldKey)
	}
	if st.ux.PastedSnippets != nil {
		if snips, ok := st.ux.PastedSnippets[oldKey]; ok && len(snips) > 0 {
			st.ux.PastedSnippets[newKey] = snips
			delete(st.ux.PastedSnippets, oldKey)
		}
	}
	if repo := st.activeRepoLocked(); repo != nil && st.DraftBySessionID != nil {
		emptyDK := sessionDraftKey(repo, "")
		if d, ok := st.DraftBySessionID[emptyDK]; ok {
			delete(st.DraftBySessionID, emptyDK)
			if strings.TrimSpace(d) != "" {
				st.DraftBySessionID[sessionDraftKey(repo, newSessionID)] = d
			}
		}
	}
	if st.ActiveSessionUIKey == oldKey {
		st.ActiveSessionUIKey = newKey
	}
}

func repoKnowsWorktreePathLocked(repo *projectRepoEntry, cleanCwd string) bool {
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
func (st *projectsViewState) activateSession(
	s *shell.Shell,
	repo *projectRepoEntry,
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
	if st.ChatDraft != nil {
		curDraft = st.ChatDraft.Peek()
	}
	saveSessionScrollMemo(st, st.lastFeedScrollSession)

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

	st.mu.Lock()
	prevRepo := st.activeRepoLocked()
	var prevSID string
	if prevRepo != nil {
		if sw := prevRepo.Layout.ActiveSessionPtr(); sw != nil {
			prevSID = sw.SessionID()
		}
	}
	prevDraftKey := sessionDraftKey(prevRepo, prevSID)
	prevHadDraft := prevRepo != nil && st.DraftBySessionID[prevDraftKey] != ""
	prevDraftCount := len(st.DraftBySessionID)
	prevRightFP := st.rightHubFingerprintLocked()
	repoChanged = st.ActiveRepoID != repo.ID

	st.saveActiveSessionUILocked(curDraft)
	st.ActiveRepoID = repo.ID
	st.SessionMenuOpenID = ""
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
				st.SelectedCommitHash = ""
				st.SelectedCommitDiff = ""
				st.DiffOldText = ""
				st.DiffNewText = ""
				clear(st.ExpandedTreeDirs)
				wtChanged = true
			} else if !platform.IsAppRunning() {
				if info, err := os.Stat(cleanCwd); err == nil && info.IsDir() {
					repo.ActiveWorktree = cleanCwd
					st.SelectedCommitHash = ""
					st.SelectedCommitDiff = ""
					st.DiffOldText = ""
					st.DiffNewText = ""
					clear(st.ExpandedTreeDirs)
					wtChanged = true
				}
			} else {
				verifyWorktree = cleanCwd
			}
		}
	}
	targetKey := st.sessionKeyForRepoSessionLocked(repo, sid)
	nextDraft, nextFile = st.restoreSessionUILocked(targetKey, fallbackRuntime)
	nextHadDraft := prevRepo != nil && st.DraftBySessionID[prevDraftKey] != ""
	draftBadgeChanged = nextHadDraft != prevHadDraft || len(st.DraftBySessionID) != prevDraftCount
	rightHubChanged = st.rightHubFingerprintLocked() != prevRightFP || wtChanged || forceDiskRefresh
	if sid != "" {
		alreadyLoaded := st.SessionEventsLoaded[sid]
		alreadyLoading := st.SessionEventsLoading[sid]
		if alreadyLoaded && len(st.SessionEvents[sid]) > 0 {
			afterSeq = st.SessionEvents[sid][len(st.SessionEvents[sid])-1].Seq
		}
		if !alreadyLoading {
			if st.SessionEventsLoading == nil {
				st.SessionEventsLoading = make(map[string]bool)
			}
			if !alreadyLoaded {
				st.SessionEventsLoading[sid] = true
				fetchMode = fetchFull
			} else if afterSeq > 0 {
				st.SessionEventsLoading[sid] = true
				fetchMode = fetchDelta
			}
		}
	}
	tg = st.ensureTasksLocked()
	st.mu.Unlock()

	st.setWorkbenchSelectedSessionID(sid)
	st.applyRestoredSessionSignals(nextDraft, nextFile)
	st.hydrateRestoredSessionFilesAsync(s, repo)
	st.schedulePersistProjectsState(s)
	if wtChanged || forceDiskRefresh {
		st.scheduleRepoDiskRefresh(s, repo)
	}
	if verifyWorktree != "" && platform.IsAppRunning() {
		targetRepo := repo
		targetCwd := verifyWorktree
		tg.Go("projects-verify-worktree-"+repo.ID, func(_ context.Context) {
			if info, err := os.Stat(targetCwd); err != nil || !info.IsDir() {
				return
			}
			st.mu.Lock()
			changed := filepath.Clean(targetRepo.ActiveWorktree) != targetCwd
			if changed {
				targetRepo.ActiveWorktree = targetCwd
				if st.ActiveRepoID == targetRepo.ID {
					st.SelectedCommitHash = ""
					st.SelectedCommitDiff = ""
					st.DiffOldText = ""
					st.DiffNewText = ""
					clear(st.ExpandedTreeDirs)
				}
			}
			st.mu.Unlock()
			if changed {
				st.scheduleRepoDiskRefresh(s, targetRepo)
			}
		})
	}
	if sid != "" {
		if platform.IsAppRunning() {
			switch fetchMode {
			case fetchFull:
				tg.Go("projects-session-events-"+sid, func(_ context.Context) {
					_, _ = st.fetchSessionEventsAndWake(s, sid)
				})
			case fetchDelta:
				seq := afterSeq
				tg.Go("projects-session-delta-"+sid, func(_ context.Context) {
					st.fetchSessionEventsDeltaAndWake(s, sid, seq)
				})
			}
		} else {
			if fetchMode == fetchFull {
				st.loadSessionEventsRPC(s, sid)
			}
			if fetchMode != fetchNone {
				st.mu.Lock()
				delete(st.SessionEventsLoading, sid)
				st.mu.Unlock()
			}
		}
	}
	mask := projDomainFeed | projDomainComposer
	if repoChanged || draftBadgeChanged {
		mask |= projDomainNav
	}
	if rightHubChanged {
		mask |= projDomainRightHub
	}
	st.bumpDomains(s, mask)
}

func (st *projectsViewState) switchActiveSessionWithDraft(s *shell.Shell, repo *projectRepoEntry, sid, fallbackRuntime string) {
	curDraft := ""
	if st.ChatDraft != nil {
		curDraft = st.ChatDraft.Peek()
	}
	st.mu.Lock()
	st.saveActiveSessionUILocked(curDraft)
	if repo != nil {
		st.ActiveRepoID = repo.ID
		if sid != "" {
			if tabID, ok := repo.Layout.FindChatBySessionID(sid); ok {
				repo.Layout.Activate(tabID)
			}
		}
	}
	targetKey := st.sessionKeyForRepoSessionLocked(repo, sid)
	nextDraft, nextFile := st.restoreSessionUILocked(targetKey, fallbackRuntime)
	st.mu.Unlock()

	st.setWorkbenchSelectedSessionID(sid)
	st.applyRestoredSessionSignals(nextDraft, nextFile)
	st.hydrateRestoredSessionFilesAsync(s, repo)
	st.schedulePersistProjectsState(s)
}

func (st *projectsViewState) recordActiveDraftChanged(s *shell.Shell, val string) {
	st.mu.Lock()
	repo := st.activeRepoLocked()
	var sid string
	if repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
	}
	activeKey := st.ActiveSessionUIKey
	if activeKey == "" {
		activeKey = st.sessionKeyForRepoSessionLocked(repo, sid)
		st.ActiveSessionUIKey = activeKey
	}
	st.ensureSessionUIMapLocked()
	if activeKey != "" {
		ui := st.SessionUI[activeKey]
		if ui == nil {
			ui = st.defaultSessionUILocked(st.ActiveRuntime)
			st.SessionUI[activeKey] = ui
		}
		ui.Draft = val
	}
	st.syncDraftIndexLocked(repo, sid, val)
	st.lastDraftSessionKey = sessionDraftKey(repo, sid)
	if trimmed := strings.TrimSpace(val); trimmed != "" && !strings.HasPrefix(trimmed, "/") {
		st.ux.LastNonSlashDraft = val
	}
	if st.HistoryIdx > 0 && val != st.HistoryRecalled {
		st.HistoryIdx = 0
		st.HistoryRecalled = ""
	}
	st.markProjectsPersistDirtyLocked()
	st.mu.Unlock()
	st.schedulePersistProjectsState(s)
}

func (st *projectsViewState) clearComposerForTargetLocked(repo *projectRepoEntry, sid, targetKey string) {
	if ui := st.SessionUI[targetKey]; ui != nil {
		ui.PendingAttachments, ui.PendingAttachNames, ui.EditingSeq, ui.EditingPreview, ui.Draft = nil, nil, 0, "", ""
	}
	if st.ActiveSessionUIKey == "" || st.ActiveSessionUIKey == targetKey {
		st.PendingAttachments, st.PendingAttachNames, st.EditingSeq, st.EditingPreview = nil, nil, 0, ""
	}
	st.syncDraftIndexLocked(repo, sid, "")
	if st.ux.PastedSnippets != nil {
		delete(st.ux.PastedSnippets, targetKey)
	}
	st.markProjectsPersistDirtyLocked()
}

func (st *projectsViewState) openDiffInRightHub(s *shell.Shell, repo *projectRepoEntry, fp string) {
	if repo == nil || fp == "" {
		return
	}
	st.mu.Lock()
	repo.Layout.EnsureSession(repo.Path)
	repo.Layout.OpenCompanion(workspace.NewDiffPane(workspace.DiffSpec{Type: workspace.DiffUncommitted}, fp, repo.Name))
	st.RightPaneOpen = true
	st.ActiveRightTab = rightTabChanges
	st.SelectedDiffPath = fp
	staged := false
	var matched *projectGitChange
	for i := range repo.Changes {
		if repo.Changes[i].Path == fp {
			cp := repo.Changes[i]
			matched = &cp
			staged = cp.Staged
			break
		}
	}
	st.SelectedDiffStaged = staged
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	st.markProjectsPersistDirtyLocked()
	st.mu.Unlock()

	ch := projectGitChange{Path: fp, Status: "M", Staged: staged}
	if matched != nil {
		ch = *matched
	}
	if !platform.IsAppRunning() {
		st.applyPendingDiffLoad(&pendingDiffLoad{repoID: repo.ID, wt: wt, change: ch})
		st.bumpDomains(s, projDomainRightHub)
		return
	}
	st.runBackgroundTask("projects-open-diff-"+fp, func(context.Context) {
		st.applyPendingDiffLoad(&pendingDiffLoad{repoID: repo.ID, wt: wt, change: ch})
		st.wakeDomainsFromBackground(s, projDomainRightHub)
	})
	st.bumpDomains(s, projDomainRightHub)
}

func (st *projectsViewState) hydrateRestoredSessionFilesAsync(s *shell.Shell, repo *projectRepoEntry) {
	if repo == nil {
		return
	}
	st.mu.Lock()
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	selFile := st.SelectedFilePath
	needFile := selFile != "" && st.SelectedFileContent == "" && st.SelectedFileError == ""
	var pendingDiff *pendingDiffLoad
	if st.SelectedDiffPath != "" && st.DiffOldText == "" && st.DiffNewText == "" {
		pendingDiff = &pendingDiffLoad{
			repoID: repo.ID,
			wt:     wt,
			change: projectGitChange{Path: st.SelectedDiffPath, Status: "M", Staged: st.SelectedDiffStaged},
		}
	}
	st.mu.Unlock()
	if !needFile && pendingDiff == nil {
		return
	}
	load := func() {
		if needFile {
			content, ferr := readRealRepoFile(wt, selFile)
			var errMsg string
			if ferr != nil {
				errMsg = ferr.Error()
			}
			lang := detectShikiLanguage(selFile)
			st.mu.Lock()
			if st.ActiveRepoID == repo.ID && st.SelectedFilePath == selFile {
				st.SelectedFileContent = content
				st.SelectedFileError = errMsg
				st.SelectedFileLang = lang
				for i := range st.OpenFiles {
					if st.OpenFiles[i].Path == selFile && st.OpenFiles[i].Content == "" {
						st.OpenFiles[i].Content = content
						st.OpenFiles[i].ErrMsg = errMsg
						st.OpenFiles[i].Lang = lang
					}
				}
			}
			st.mu.Unlock()
		}
		st.applyPendingDiffLoad(pendingDiff)
	}
	if !platform.IsAppRunning() {
		load()
		return
	}
	st.runBackgroundTask("projects-hydrate-session-files", func(context.Context) {
		load()
		st.wakeDomainsFromBackground(s, projDomainRightHub)
	})
}

// ── Coalesced & Settled-State Git/Disk Refresh ───────────────────────────────

func (st *projectsViewState) scheduleRepoDiskRefresh(s *shell.Shell, repo *projectRepoEntry) {
	if repo == nil {
		return
	}
	if !platform.IsAppRunning() {
		st.refreshRepoDiskState(repo)
		return
	}
	st.mu.Lock()
	if repo.DiskLoading {
		repo.DiskDirty = true
		st.mu.Unlock()
		return
	}
	repo.DiskLoading = true
	repo.DiskDirty = false
	tg := st.ensureTasksLocked()
	st.mu.Unlock()

	tg.Go("projects-disk-"+repo.ID, func(_ context.Context) {
		for {
			st.refreshRepoDiskState(repo)
			st.mu.Lock()
			if !repo.DiskDirty {
				repo.DiskLoading = false
				st.mu.Unlock()
				break
			}
			repo.DiskDirty = false
			st.mu.Unlock()
		}
		st.wakeDomainsFromBackground(s, projDomainRightHub)
	})
}

// notifySessionEventsSettled triggers a Git/diff refresh only when file mutations have
// stabilized (no in-flight Edit/Bash tool call with Ok == nil, or the turn ended),
// avoiding mid-write diff flicker while ensuring settled changes always appear.
func (st *projectsViewState) notifySessionEventsSettled(s *shell.Shell, sessionID string, events []protocol.SessionEvent, ended bool) {
	if sessionID == "" {
		return
	}
	hasInFlightMutation := false
	var maxCompletedMutationSeq int64
	for _, ev := range events {
		if ev.Type != protocol.SessionEventTypeToolCall {
			continue
		}
		pv := BuildToolPreview(ev)
		if pv.Kind != ToolPreviewEdit && pv.Kind != ToolPreviewBash {
			continue
		}
		if ev.Ok == nil && !ended {
			hasInFlightMutation = true
		} else if ev.Seq > maxCompletedMutationSeq {
			maxCompletedMutationSeq = ev.Seq
		}
	}

	st.mu.Lock()
	repo := st.repoForSessionLocked(sessionID)
	if repo == nil {
		st.mu.Unlock()
		return
	}
	if ended {
		if maxCompletedMutationSeq > repo.LastSettledEditSeq {
			repo.LastSettledEditSeq = maxCompletedMutationSeq
		}
		st.mu.Unlock()
		st.scheduleRepoDiskRefresh(s, repo)
		return
	}
	if hasInFlightMutation || maxCompletedMutationSeq <= repo.LastSettledEditSeq {
		st.mu.Unlock()
		return
	}
	repo.LastSettledEditSeq = maxCompletedMutationSeq
	expectedSeq := maxCompletedMutationSeq
	tg := st.ensureTasksLocked()
	st.mu.Unlock()

	if !platform.IsAppRunning() {
		st.scheduleRepoDiskRefresh(s, repo)
		return
	}
	tg.Go("projects-settled-diff-"+sessionID, func(ctx context.Context) {
		timer := time.NewTimer(260 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		st.mu.Lock()
		evs := st.SessionEvents[sessionID]
		stillStable := true
		for _, ev := range evs {
			if ev.Type == protocol.SessionEventTypeToolCall && ev.Ok == nil && ev.Seq > expectedSeq {
				pv := BuildToolPreview(ev)
				if pv.Kind == ToolPreviewEdit || pv.Kind == ToolPreviewBash {
					stillStable = false
					break
				}
			}
		}
		st.mu.Unlock()
		if stillStable {
			st.scheduleRepoDiskRefresh(s, repo)
		}
	})
}
