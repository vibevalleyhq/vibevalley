package projects

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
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
		RightPaneOpen:        false,
		ActiveRightTab:       RightTabFiles,
		RightPaneWidth:       376,
		DiffMode:             design.DiffUnified,
		SwarmTab:             "overview",
		ActiveRuntime:        rt,
		ActiveModel:          defModel,
		ActiveEffort:         "medium",
		ActiveMachineID:      protocol.LocalMachineId,
		ActivePermissionMode: defaultPermissionModeForRuntime(rt),
		CopiedKeys:           make(map[string]bool),
		ChatExpandedKeys:     make(map[string]bool),
		ExpandedTreeDirs:     make(map[string]bool),
	}
}

func (pg *Page) ensureSessionUIMaps(ui *SessionUIState) *SessionUIState {
	if ui.ExpandedTreeDirs == nil {
		ui.ExpandedTreeDirs = make(map[string]bool)
	}
	if ui.CopiedKeys == nil {
		ui.CopiedKeys = make(map[string]bool)
	}
	if ui.ChatExpandedKeys == nil {
		ui.ChatExpandedKeys = make(map[string]bool)
	}
	if ui.SwarmTab == "" {
		ui.SwarmTab = "overview"
	}
	if ui.ActiveMachineID == "" {
		ui.ActiveMachineID = protocol.LocalMachineId
	}
	if ui.ActiveRightTab == "" {
		ui.ActiveRightTab = RightTabFiles
	}
	if ui.RightPaneWidth <= 0 {
		ui.RightPaneWidth = 376
	}
	if ui.ActivePermissionMode == "" {
		ui.ActivePermissionMode = defaultPermissionModeForRuntime(ui.ActiveRuntime)
	}
	return ui
}

// activeUI returns the single canonical *SessionUIState pointer for the active session
// (lazily initialized in pg.SessionUI[activeKey], or pg.emptySessionUI when no session is selected).
func (pg *Page) activeUI() *SessionUIState {
	key := pg.ActiveSessionUIKey
	if key.IsEmpty() {
		key = pg.activeSessionKeyLocked()
		if !key.IsEmpty() {
			pg.ActiveSessionUIKey = key
		}
	}
	if key.IsEmpty() {
		if pg.emptySessionUI == nil {
			pg.emptySessionUI = pg.defaultSessionUILocked("")
		}
		return pg.ensureSessionUIMaps(pg.emptySessionUI)
	}
	pg.ensureSessionUIMapLocked()
	ui := pg.SessionUI[key]
	if ui == nil {
		fallbackRT := ""
		if pg.emptySessionUI != nil {
			fallbackRT = pg.emptySessionUI.ActiveRuntime
		}
		ui = pg.defaultSessionUILocked(fallbackRT)
		if pg.domains != nil && pg.domains.RightPaneOpen != nil {
			ui.RightPaneOpen = pg.domains.RightPaneOpen.Peek()
		}
		if pg.domains != nil && pg.domains.ActiveRightTab != nil {
			if tab := RightHubTab(pg.domains.ActiveRightTab.Peek()); tab != "" {
				ui.ActiveRightTab = tab
			}
		}
		if pg.RightPaneWidth != nil {
			if w := pg.RightPaneWidth.Peek(); w > 0 {
				ui.RightPaneWidth = w
			}
		}
		pg.SessionUI[key] = ui
	}
	return pg.ensureSessionUIMaps(ui)
}

func (pg *Page) sessionUIOrActiveLocked(sessionID string) *SessionUIState {
	if sessionID != "" {
		key := SessionKey(sessionID)
		if key != pg.ActiveSessionUIKey && pg.SessionUI != nil {
			if target := pg.SessionUI[key]; target != nil {
				return pg.ensureSessionUIMaps(target)
			}
		}
	}
	return pg.activeUI()
}

// flushActiveSignalsLocked captures live MyGo signal values (ChatDraft, RightPaneWidth)
// and layout mirrors onto the active *SessionUIState pointer before switching or persisting.
func (pg *Page) flushActiveSignalsLocked() {
	key := pg.ActiveSessionUIKey
	if key.IsEmpty() {
		key = pg.activeSessionKeyLocked()
	}
	if key.IsEmpty() {
		return
	}
	pg.ensureSessionUIMapLocked()
	ui := pg.SessionUI[key]
	if ui == nil {
		fallbackRT := ""
		if pg.emptySessionUI != nil {
			fallbackRT = pg.emptySessionUI.ActiveRuntime
		}
		ui = pg.defaultSessionUILocked(fallbackRT)
		pg.SessionUI[key] = ui
	}
	pg.ensureSessionUIMaps(ui)
	ui.LayoutInitialized = true
	ui.RightPaneOpen = pg.rightPaneOpen()
	ui.ActiveRightTab = pg.activeRightTab()
	if pg.RightPaneWidth != nil {
		if w := pg.RightPaneWidth.Peek(); w > 0 {
			ui.RightPaneWidth = w
		}
	}
	if pg.ChatDraft != nil {
		ui.Draft = pg.ChatDraft.Peek()
	}
	pg.markProjectsPersistDirtyLocked()
}

func (pg *Page) restoreSessionUILocked(key SessionUIKey, fallbackRuntime string) (string, string) {
	pg.ensureSessionUIMapLocked()
	ui, ok := pg.SessionUI[key]
	if !ok || ui == nil {
		ui = pg.defaultSessionUILocked(fallbackRuntime)
		if !key.IsEmpty() {
			pg.SessionUI[key] = ui
		}
	}
	if !ui.LayoutInitialized {
		ui.LayoutInitialized = true
		ui.RightPaneOpen = len(ui.OpenFiles) > 0 || ui.SelectedFilePath != ""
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
	pg.ensureSessionUIMaps(ui)
	if fallbackRuntime != "" && ui.ActiveRuntime == "" && !ui.UserPickedRuntime {
		ui.ActiveRuntime = fallbackRuntime
	}
	if pg.ActiveSessionUIKey != key {
		pg.SessionStatusNotice = ""
	}
	pg.ActiveSessionUIKey = key
	pg.HistoryRecalled = ""
	pg.setRightPaneOpen(ui.RightPaneOpen)
	pg.setActiveRightTab(ui.ActiveRightTab)
	pg.markProjectsPersistDirtyLocked()
	return ui.Draft, ui.SelectedFilePath
}

func (pg *Page) applyRestoredSessionSignals(nextDraft, nextFile string) {
	rightW := pg.activeUI().RightPaneWidth
	if rightW <= 0 {
		rightW = 376
	}
	if pg.ChatDraft != nil && pg.ChatDraft.Peek() != nextDraft {
		pg.ChatDraft.Set(nextDraft)
	}
	if pg.SelectedFileID != nil && pg.SelectedFileID.Peek() != nextFile {
		pg.SelectedFileID.Set(nextFile)
	}
	if pg.RightPaneWidth != nil && pg.RightPaneWidth.Peek() != rightW {
		pg.RightPaneWidth.Set(rightW)
	}
}

func (pg *Page) migratePendingSessionUILocked(oldKey SessionUIKey, newSessionID string) {
	if oldKey.IsEmpty() || newSessionID == "" || oldKey.IsSession() {
		return
	}
	pg.ensureSessionUIMapLocked()
	newKey := SessionKey(newSessionID)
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
	if pg.ActiveSessionUIKey == oldKey {
		pg.ActiveSessionUIKey = newKey
	}
	pg.migrateTurnFactsLocked(oldKey, newSessionID)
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
// (from sidebar click, keyboard cycle, or repo switch).
// It deduplicates event fetches, avoids synchronous os.Stat on the UI thread, and uses
// lightweight AfterSeq delta sync for already-loaded sessions.
func (pg *Page) activateSession(
	s *state.App,
	repo *RepoEntry,
	sessionKey string,
	sid string,
	cwd string,
	fallbackRuntime string,
	forceDiskRefresh bool,
) {
	if repo == nil {
		return
	}
	saveSessionScrollMemo(pg, pg.lastFeedScrollSession)

	const (
		fetchNone = iota
		fetchFull
		fetchDelta
	)

	var (
		wtChanged       bool
		repoChanged     bool
		rightHubChanged bool
		verifyWorktree  string
		nextDraft       string
		nextFile        string
		fetchMode       int
		afterSeq        int64
		anchorSeq       int64
		tg              *kitcore.TaskGroup
	)

	prevRightFP := pg.rightHubFingerprintLocked()
	repoChanged = pg.ActiveRepoID != repo.ID

	pg.flushActiveSignalsLocked()
	pg.ActiveRepoID = repo.ID
	pg.setSessionMenuOpen("")
	if sid != "" {
		repo.Layout.Activate(sid)
	} else if sessionKey != "" {
		repo.Layout.Activate(sessionKey)
	}
	if sessCwd := strings.TrimSpace(cwd); sessCwd != "" {
		cleanCwd := filepath.Clean(sessCwd)
		if filepath.Clean(repo.ActiveWorktree) != cleanCwd {
			if repoKnowsWorktreePathLocked(repo, cleanCwd) {
				repo.ActiveWorktree = cleanCwd
				wtChanged = true
			} else if s == nil || !s.IsLiveUI() {
				if info, err := os.Stat(cleanCwd); err == nil && info.IsDir() {
					repo.ActiveWorktree = cleanCwd
					wtChanged = true
				}
			} else {
				verifyWorktree = cleanCwd
			}
		}
	}
	targetKey := pg.sessionKeyForRepoSessionLocked(repo, sid)
	nextDraft, nextFile = pg.restoreSessionUILocked(targetKey, fallbackRuntime)
	pg.syncExpandedDirsCacheForRepo(repo)
	rightHubChanged = pg.rightHubFingerprintLocked() != prevRightFP || wtChanged || forceDiskRefresh
	if sid != "" {
		evStatus := pg.SessionEventsStatus[sid]
		alreadyLoaded := evStatus.Loaded
		alreadyLoading := evStatus.Busy()
		if alreadyLoaded && len(pg.SessionEvents[sid]) > 0 {
			afterSeq = pg.SessionEvents[sid][len(pg.SessionEvents[sid])-1].Seq
		}
		anchorSeq = pg.anchorSeqForSession(sid)
		if !alreadyLoading {
			if !alreadyLoaded {
				pg.beginSessionEventsLoadingLocked(sid)
				fetchMode = fetchFull
			} else if afterSeq > 0 {
				pg.beginSessionEventsLoadingLocked(sid)
				fetchMode = fetchDelta
			}
		}
	}
	tg = pg.ensureTasksLocked()
	hasRepoDir := repoTargetDirLocked(repo) != ""

	pg.applyRestoredSessionSignals(nextDraft, nextFile)
	pg.hydrateRestoredSessionFilesAsync(s, repo)
	pg.schedulePersistProjectsState(s)
	if hasRepoDir {
		pg.focusWorkspaceRepo(s, repo)
		if forceDiskRefresh && !wtChanged {
			pg.scheduleRepoDiskRefresh(s, repo)
		}
	} else {
		pg.focusWorkspaceRepo(s, nil)
	}
	liveAsync := s != nil && s.IsLiveUI()
	if verifyWorktree != "" && liveAsync && hasRepoDir {
		targetRepo := repo
		targetCwd := verifyWorktree
		tg.Go("projects-verify-worktree-"+repo.ID, func(_ context.Context) {
			if info, err := os.Stat(targetCwd); err != nil || !info.IsDir() {
				return
			}
			pg.onMain(s, func() {
				changed := filepath.Clean(targetRepo.ActiveWorktree) != targetCwd
				if changed {
					targetRepo.ActiveWorktree = targetCwd
					if pg.ActiveRepoID == targetRepo.ID {
						ui := pg.activeUI()
						ui.SelectedCommitHash = ""
						ui.SelectedCommitDiff = ""
						ui.DiffOldText = ""
						ui.DiffNewText = ""
						clear(ui.ExpandedTreeDirs)
						pg.syncExpandedDirsCacheForRepo(targetRepo)
					}
					pg.focusWorkspaceRepo(s, targetRepo)
				}
			})
		})
	}
	if sid != "" {
		if liveAsync {
			switch fetchMode {
			case fetchFull:
				aSeq := anchorSeq
				tg.Go("projects-session-events-"+sid, func(_ context.Context) {
					_, _, _ = pg.fetchSessionEventsAndWake(s, sid, aSeq, true)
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
				pg.clearSessionEventsLoadingLocked(sid)
			}
		}
	}
	mask := DomainFeed | DomainComposer
	if repoChanged {
		mask |= DomainNav
	}
	if rightHubChanged {
		mask |= DomainRightHub
	}
	pg.bumpDomains(s, mask)
}

func (pg *Page) switchActiveSessionWithDraft(s *state.App, repo *RepoEntry, sid, fallbackRuntime string) {
	pg.flushActiveSignalsLocked()
	if repo != nil {
		pg.ActiveRepoID = repo.ID
		if sid != "" {
			repo.Layout.Activate(sid)
		}
	}
	targetKey := pg.sessionKeyForRepoSessionLocked(repo, sid)
	nextDraft, nextFile := pg.restoreSessionUILocked(targetKey, fallbackRuntime)

	pg.applyRestoredSessionSignals(nextDraft, nextFile)
	pg.hydrateRestoredSessionFilesAsync(s, repo)
	pg.schedulePersistProjectsState(s)
}

func (pg *Page) recordActiveDraftChanged(s *state.App, val string) {
	ui := pg.activeUI()
	ui.Draft = val
	if trimmed := strings.TrimSpace(val); trimmed != "" && !strings.HasPrefix(trimmed, "/") {
		pg.ux.LastNonSlashDraft = val
	}
	if ui.HistoryIdx > 0 && val != pg.HistoryRecalled {
		ui.HistoryIdx = 0
		pg.HistoryRecalled = ""
	}
	pg.markProjectsPersistDirtyLocked()
	pg.schedulePersistProjectsState(s)
}

func (pg *Page) clearComposerForTargetLocked(_ *RepoEntry, _ string, targetKey SessionUIKey) {
	if !targetKey.IsEmpty() {
		if ui := pg.SessionUI[targetKey]; ui != nil {
			ui.PendingAttachments, ui.PendingAttachNames, ui.EditingSeq, ui.EditingPreview, ui.Draft = nil, nil, 0, "", ""
		}
	} else if pg.ActiveSessionUIKey.IsEmpty() {
		ui := pg.activeUI()
		ui.PendingAttachments, ui.PendingAttachNames, ui.EditingSeq, ui.EditingPreview, ui.Draft = nil, nil, 0, "", ""
	}
	if pg.ux.PastedSnippets != nil {
		delete(pg.ux.PastedSnippets, targetKey)
	}
	pg.markProjectsPersistDirtyLocked()
}
