package projects

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/components/syntax"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

const persistedSessionUISettingKey = "projects.session_ui.v1"

type persistedOpenFileItem struct {
	Path  string `json:"path"`
	Title string `json:"title"`
}

type persistedSessionSnapshot struct {
	Draft                string                         `json:"draft,omitempty"`
	QueuedPrompts        []chat.QueuedPrompt            `json:"queuedPrompts,omitempty"`
	RightPaneOpen        bool                           `json:"rightPaneOpen"`
	ActiveRightTab       string                         `json:"activeRightTab,omitempty"`
	RightPaneWidth       float32                        `json:"rightPaneWidth,omitempty"`
	DiffMode             int                            `json:"diffMode,omitempty"`
	OpenFiles            []persistedOpenFileItem        `json:"openFiles,omitempty"`
	ActiveOpenFile       string                         `json:"activeOpenFile,omitempty"`
	SelectedFilePath     string                         `json:"selectedFilePath,omitempty"`
	SelectedDiffPath     string                         `json:"selectedDiffPath,omitempty"`
	SelectedDiffStaged   bool                           `json:"selectedDiffStaged,omitempty"`
	ExpandedTreeDirs     []string                       `json:"expandedTreeDirs,omitempty"`
	TaskHudOpen          bool                           `json:"taskHudOpen,omitempty"`
	TaskHudPinned        bool                           `json:"taskHudPinned,omitempty"`
	SwarmOpen            bool                           `json:"swarmOpen,omitempty"`
	SwarmTab             string                         `json:"swarmTab,omitempty"`
	ActiveRuntime        string                         `json:"activeRuntime,omitempty"`
	ActiveAgentID        string                         `json:"activeAgentId,omitempty"`
	ActiveModel          string                         `json:"activeModel,omitempty"`
	ActiveEffort         string                         `json:"activeEffort,omitempty"`
	DisableUserQuestions bool                           `json:"disableUserQuestions,omitempty"`
	ActivePermissionMode protocol.SessionPermissionMode `json:"activePermissionMode,omitempty"`
	UserPickedRuntime    bool                           `json:"userPickedRuntime,omitempty"`
}

type persistedProjectsStateEnvelope struct {
	ActiveRepoPath string                                    `json:"activeRepoPath,omitempty"`
	SidebarVisible *bool                                     `json:"sidebarVisible,omitempty"`
	SidebarWidth   float32                                   `json:"sidebarWidth,omitempty"`
	Sessions       map[SessionUIKey]persistedSessionSnapshot `json:"sessions,omitempty"`
}

// AttachPersistence binds a *workspace.Store (such as workspace.OpenInMemoryStore
// in tests or shell/state.db in live desktop execution) and loads any saved session layouts & drafts.
func (pg *Page) AttachPersistence(ctx context.Context, store *workspace.Store) {
	pg.mu.Lock()
	pg.persistStore = store
	pg.persistOwned = false
	pg.persistLoaded = false
	pg.mu.Unlock()
	pg.loadPersistedProjectsState(ctx, nil)
}

func (pg *Page) ensureLivePersistenceStore() *workspace.Store {
	pg.mu.Lock()
	if pg.persistStore != nil {
		s := pg.persistStore
		pg.mu.Unlock()
		return s
	}
	if !platform.IsAppRunning() || pg.persistInitTried {
		pg.mu.Unlock()
		return nil
	}
	pg.persistInitTried = true
	pg.mu.Unlock()

	dbPath := filepath.Join(platform.DetectCapabilities().HomeDir, "shell", "state.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil
	}
	opened, err := workspace.OpenStore(context.Background(), dbPath)
	if err != nil {
		return nil
	}
	pg.mu.Lock()
	if pg.persistStore == nil {
		pg.persistStore = opened
		pg.persistOwned = true
	} else {
		_ = opened.Close()
	}
	store := pg.persistStore
	pg.mu.Unlock()
	return store
}

func (pg *Page) markProjectsPersistDirtyLocked() {
	pg.persistSeq++
}

func (pg *Page) schedulePersistProjectsState(s *shell.Shell) {
	store := pg.ensureLivePersistenceStore()
	if store == nil {
		return
	}
	if !platform.IsAppRunning() {
		_ = pg.FlushPersistedState(context.Background())
		return
	}
	pg.mu.Lock()
	if pg.persistScheduled {
		pg.mu.Unlock()
		return
	}
	pg.persistScheduled = true
	tg := pg.ensureTasksLocked()
	pg.mu.Unlock()

	tg.Go("projects-persist-state", func(ctx context.Context) {
		timer := time.NewTimer(320 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			pg.mu.Lock()
			pg.persistScheduled = false
			pg.mu.Unlock()
			return
		case <-timer.C:
		}
		pg.mu.Lock()
		pg.persistScheduled = false
		pg.mu.Unlock()
		_ = pg.FlushPersistedState(ctx)
		_ = s
	})
}

// FlushPersistedState synchronously writes per-project layouts and per-session composer drafts/layouts to state.db.
func (pg *Page) FlushPersistedState(ctx context.Context) error {
	store := pg.ensureLivePersistenceStore()
	if store == nil {
		return nil
	}
	curDraft := ""
	if pg.ChatDraft != nil {
		curDraft = pg.ChatDraft.Peek()
	}
	sideW := float32(256)
	if pg.SidebarWidth != nil {
		if w := pg.SidebarWidth.Peek(); w > 0 {
			sideW = w
		}
	}

	type repoLayoutWrite struct {
		path string
		raw  json.RawMessage
	}
	var layoutWrites []repoLayoutWrite

	pg.mu.Lock()
	if !pg.ActiveSessionUIKey.IsEmpty() {
		pg.saveActiveSessionUILocked(curDraft)
	}
	vis := pg.SidebarVisible
	envSnap := persistedProjectsStateEnvelope{
		SidebarVisible: &vis,
		SidebarWidth:   sideW,
		Sessions:       make(map[SessionUIKey]persistedSessionSnapshot, len(pg.SessionUI)),
	}
	if active := pg.activeRepoLocked(); active != nil {
		envSnap.ActiveRepoPath = active.Path
	}
	for _, r := range pg.Repos {
		if r == nil || strings.TrimSpace(r.Path) == "" {
			continue
		}
		if raw, err := json.Marshal(r.Layout); err == nil {
			layoutWrites = append(layoutWrites, repoLayoutWrite{path: r.Path, raw: raw})
		}
	}
	for k, ui := range pg.SessionUI {
		if ui == nil || k.IsEmpty() {
			continue
		}
		openItems := make([]persistedOpenFileItem, 0, len(ui.OpenFiles))
		for _, of := range ui.OpenFiles {
			if of.Path != "" {
				openItems = append(openItems, persistedOpenFileItem{Path: of.Path, Title: of.Title})
			}
		}
		var expDirs []string
		for d, on := range ui.ExpandedTreeDirs {
			if on && d != "" {
				expDirs = append(expDirs, d)
			}
		}
		envSnap.Sessions[k] = persistedSessionSnapshot{
			Draft:                ui.Draft,
			QueuedPrompts:        pg.queuedPromptsForKeyLocked(k),
			RightPaneOpen:        ui.RightPaneOpen,
			ActiveRightTab:       string(ui.ActiveRightTab),
			RightPaneWidth:       ui.RightPaneWidth,
			DiffMode:             int(ui.DiffMode),
			OpenFiles:            openItems,
			ActiveOpenFile:       ui.ActiveOpenFile,
			SelectedFilePath:     ui.SelectedFilePath,
			SelectedDiffPath:     ui.SelectedDiffPath,
			SelectedDiffStaged:   ui.SelectedDiffStaged,
			ExpandedTreeDirs:     expDirs,
			TaskHudOpen:          ui.TaskHudOpen,
			TaskHudPinned:        ui.TaskHudPinned,
			SwarmOpen:            ui.SwarmOpen,
			SwarmTab:             ui.SwarmTab,
			ActiveRuntime:        ui.ActiveRuntime,
			ActiveAgentID:        ui.ActiveAgentID,
			ActiveModel:          ui.ActiveModel,
			ActiveEffort:         ui.ActiveEffort,
			ActivePermissionMode: ui.ActivePermissionMode,
			DisableUserQuestions: ui.DisableUserQuestions,
			UserPickedRuntime:    ui.UserPickedRuntime,
		}
	}
	for k, facts := range pg.TurnFacts {
		if k.IsEmpty() || len(facts.Queue) == 0 {
			continue
		}
		if _, exists := envSnap.Sessions[k]; !exists {
			envSnap.Sessions[k] = persistedSessionSnapshot{
				QueuedPrompts: cloneQueuedPromptSlice(facts.Queue),
			}
		}
	}
	pg.mu.Unlock()

	for _, lw := range layoutWrites {
		if proj, err := store.AddProject(ctx, lw.path); err == nil {
			_ = store.SetLayout(ctx, proj.ID, lw.raw)
		}
	}
	rawEnv, err := json.Marshal(envSnap)
	if err != nil {
		return err
	}
	return store.SetSetting(ctx, persistedSessionUISettingKey, rawEnv)
}

func (pg *Page) loadPersistedProjectsState(ctx context.Context, s *shell.Shell) {
	store := pg.ensureLivePersistenceStore()
	if store == nil {
		return
	}
	pg.mu.Lock()
	if pg.persistLoaded {
		pg.mu.Unlock()
		return
	}
	pg.persistLoaded = true
	pg.mu.Unlock()

	savedLayouts := loadSavedWorkspaceLayouts(ctx, store)
	envSnap, hasEnv := loadPersistedProjectsEnvelope(ctx, store)

	pg.mu.Lock()
	applySavedLayoutsToReposLocked(pg, savedLayouts)
	var sideW float32
	if hasEnv {
		sideW = applyPersistedEnvelopeLocked(pg, envSnap)
	}
	restoredSID, nextDraft, nextFile, hasRestore := restoreActiveRepoSessionLocked(pg)
	key := pg.ActiveSessionUIKey
	pg.mu.Unlock()

	pg.restoreOnUI(s, key, func() {
		if sideW > 0 && pg.SidebarWidth != nil && pg.SidebarWidth.Peek() != sideW {
			pg.SidebarWidth.Set(sideW)
		}
		if hasRestore {
			pg.notifySelectSession(restoredSID)
			pg.applyRestoredSessionSignals(nextDraft, nextFile)
		}
	})
}

func loadSavedWorkspaceLayouts(ctx context.Context, store *workspace.Store) map[string]workspace.Layout {
	projects, _ := store.Projects(ctx)
	savedLayouts := make(map[string]workspace.Layout, len(projects))
	for _, p := range projects {
		raw, ok, err := store.Layout(ctx, p.ID)
		if err != nil || !ok || len(raw) == 0 {
			continue
		}
		if l, ok := workspace.LayoutFromJSON(raw); ok {
			savedLayouts[filepath.Clean(p.Path)] = l
		}
	}
	return savedLayouts
}

func loadPersistedProjectsEnvelope(ctx context.Context, store *workspace.Store) (persistedProjectsStateEnvelope, bool) {
	raw, ok, err := store.Setting(ctx, persistedSessionUISettingKey)
	if err != nil || !ok || len(raw) == 0 {
		return persistedProjectsStateEnvelope{}, false
	}
	var envSnap persistedProjectsStateEnvelope
	if json.Unmarshal(raw, &envSnap) != nil {
		return persistedProjectsStateEnvelope{}, false
	}
	return envSnap, true
}

func applySavedLayoutsToReposLocked(pg *Page, savedLayouts map[string]workspace.Layout) {
	if len(savedLayouts) == 0 {
		return
	}
	pg.savedLayoutsByPath = savedLayouts
	for _, r := range pg.Repos {
		l, ok := savedLayouts[filepath.Clean(r.Path)]
		if !ok || len(l.Sessions) == 0 {
			continue
		}
		mergeSavedLayoutIntoRepo(r, l)
		pg.SyncedRepoKeys = ""
	}
}

func mergeSavedLayoutIntoRepo(r *RepoEntry, saved workspace.Layout) {
	prevSessions := r.Layout.Sessions
	r.Layout = saved.Clone()
	var savedActiveSID string
	if activeSW := r.Layout.ActiveSessionPtr(); activeSW != nil && activeSW.SessionID() != "" {
		savedActiveSID = activeSW.SessionID()
	}
	// Preserve any live sessions already discovered before persistence finished loading.
	for _, sw := range prevSessions {
		sid := sw.SessionID()
		if sid == "" {
			continue
		}
		if existing := r.Layout.SessionPtr(sid); existing != nil {
			if sw.Title != nil && *sw.Title != "" {
				tCopy := *sw.Title
				existing.Title = &tCopy
			}
			continue
		}
		var titlePtr *string
		if sw.Title != nil {
			tCopy := *sw.Title
			titlePtr = &tCopy
		}
		r.Layout.OpenChatSession(sid, sw.Runtime, sw.CWD(), titlePtr)
	}
	if savedActiveSID != "" {
		r.Layout.Activate(savedActiveSID)
	}
}

func applyPersistedEnvelopeLocked(pg *Page, envSnap persistedProjectsStateEnvelope) float32 {
	if envSnap.SidebarVisible != nil {
		pg.SidebarVisible = *envSnap.SidebarVisible
	}
	pg.ensureSessionUIMapLocked()
	for k, snap := range envSnap.Sessions {
		if len(snap.QueuedPrompts) > 0 {
			_ = pg.stepTurnLocked(k, TurnEvent{
				Kind:     TurnEvRestorePersistedQueue,
				Restored: snap.QueuedPrompts,
			})
		}
		pg.SessionUI[k] = buildSessionUIStateFromSnapshot(snap)
	}
	if envSnap.ActiveRepoPath != "" {
		restorePersistedActiveRepoLocked(pg, envSnap.ActiveRepoPath)
	}
	if envSnap.SidebarWidth > 0 {
		return envSnap.SidebarWidth
	}
	return 0
}

func buildSessionUIStateFromSnapshot(snap persistedSessionSnapshot) *SessionUIState {
	openFiles := make([]RightOpenFile, 0, len(snap.OpenFiles))
	for _, it := range snap.OpenFiles {
		isImg := IsImageFilePath(it.Path)
		lang := syntax.DetectCodeLanguage(it.Path)
		if isImg {
			lang = "image"
		}
		openFiles = append(openFiles, RightOpenFile{
			Path:    it.Path,
			Title:   it.Title,
			Lang:    lang,
			IsImage: isImg,
		})
	}
	expMap := make(map[string]bool, len(snap.ExpandedTreeDirs))
	for _, d := range snap.ExpandedTreeDirs {
		expMap[d] = true
	}
	tab := RightHubTab(snap.ActiveRightTab)
	if tab == "" {
		tab = RightTabFiles
	}
	perm := snap.ActivePermissionMode
	if perm == "" {
		perm = defaultPermissionModeForRuntime(snap.ActiveRuntime)
	}
	return &SessionUIState{
		LayoutInitialized:    true,
		RightPaneOpen:        snap.RightPaneOpen,
		ActiveRightTab:       tab,
		RightPaneWidth:       snap.RightPaneWidth,
		DiffMode:             widgets.DiffMode(snap.DiffMode),
		ExpandedTreeDirs:     expMap,
		TaskHudOpen:          snap.TaskHudOpen,
		TaskHudPinned:        snap.TaskHudPinned,
		SwarmOpen:            snap.SwarmOpen,
		SwarmTab:             firstNonEmpty(snap.SwarmTab, "overview"),
		Draft:                snap.Draft,
		ActiveRuntime:        snap.ActiveRuntime,
		ActiveAgentID:        snap.ActiveAgentID,
		ActiveModel:          snap.ActiveModel,
		ActiveEffort:         firstNonEmpty(snap.ActiveEffort, "medium"),
		ActivePermissionMode: perm,
		DisableUserQuestions: snap.DisableUserQuestions,
		UserPickedRuntime:    snap.UserPickedRuntime,
		CopiedKeys:           make(map[string]bool),
		ChatExpandedKeys:     make(map[string]bool),
		OpenFiles:            openFiles,
		ActiveOpenFile:       snap.ActiveOpenFile,
		SelectedFilePath:     snap.SelectedFilePath,
		SelectedFileLang:     syntax.DetectCodeLanguage(snap.SelectedFilePath),
		SelectedDiffPath:     snap.SelectedDiffPath,
		SelectedDiffStaged:   snap.SelectedDiffStaged,
	}
}

func restorePersistedActiveRepoLocked(pg *Page, activeRepoPath string) {
	cleanActive := filepath.Clean(activeRepoPath)
	pg.savedActiveRepoPath = cleanActive
	for _, r := range pg.Repos {
		if filepath.Clean(r.Path) == cleanActive {
			pg.ActiveRepoID = r.ID
			pg.ExpandedRepos[r.ID] = true
			return
		}
	}
}

func restoreActiveRepoSessionLocked(pg *Page) (restoredSID, nextDraft, nextFile string, ok bool) {
	active := pg.activeRepoLocked()
	if active == nil {
		return "", "", "", false
	}
	var sid, rt string
	if sw := active.Layout.ActiveSessionPtr(); sw != nil {
		sid = sw.SessionID()
		rt = sw.Runtime
	}
	key := pg.sessionKeyForRepoSessionLocked(active, sid)
	if key.IsEmpty() {
		return sid, "", "", false
	}
	nextDraft, nextFile = pg.restoreSessionUILocked(key, rt)
	return sid, nextDraft, nextFile, true
}

// Apply database and RPC results on the owning window. Loading can finish
// after the user changes sessions or starts typing in an empty conversation.
func (pg *Page) restoreOnUI(s *shell.Shell, key SessionUIKey, apply func()) {
	if s == nil || s.Host == nil || s.Host.MainWindow() == nil {
		apply()
		return
	}
	before := pg.ChatDraft.Peek()
	s.Host.Update(func() {
		pg.mu.Lock()
		current := pg.ActiveSessionUIKey == key
		pg.mu.Unlock()
		if current && pg.ChatDraft.Peek() == before {
			apply()
		}
	})
}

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
		DiffMode:             widgets.DiffUnified,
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

func (pg *Page) syncDraftIndexLocked(repo *RepoEntry, sid, draft string) {
	if repo == nil {
		return
	}
	if pg.DraftBySessionID == nil {
		pg.DraftBySessionID = make(map[RepoSessionKey]string)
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
	if key.IsEmpty() {
		key = pg.activeSessionKeyLocked()
	}
	if key.IsEmpty() {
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
		PendingAttachments:   append([]string(nil), pg.PendingAttachments...),
		PendingAttachNames:   append([]string(nil), pg.PendingAttachNames...),
		ActiveRuntime:        pg.ActiveRuntime,
		ActiveAgentID:        pg.ActiveAgentID,
		ActiveModel:          pg.ActiveModel,
		ActiveEffort:         pg.ActiveEffort,
		ActiveMachineID:      pg.ActiveMachineID,
		ActivePermissionMode: pg.ActivePermissionMode,
		DisableUserQuestions: pg.DisableUserQuestions,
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
	if fallbackRuntime != "" && ui.ActiveRuntime == "" && !ui.UserPickedRuntime {
		ui.ActiveRuntime = fallbackRuntime
	}
	if pg.ActiveSessionUIKey != key {
		pg.SessionStatusNotice = ""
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

	pg.PendingAttachments = append([]string(nil), ui.PendingAttachments...)
	pg.PendingAttachNames = append([]string(nil), ui.PendingAttachNames...)
	pg.ActiveRuntime = ui.ActiveRuntime
	pg.ActiveAgentID = ui.ActiveAgentID
	pg.ActiveModel = ui.ActiveModel
	pg.ActiveEffort = ui.ActiveEffort
	if ui.ActiveMachineID != "" {
		pg.ActiveMachineID = ui.ActiveMachineID
	} else {
		pg.ActiveMachineID = protocol.LocalMachineId
	}
	pg.DisableUserQuestions = ui.DisableUserQuestions
	if ui.ActivePermissionMode != "" {
		pg.ActivePermissionMode = ui.ActivePermissionMode
	} else {
		pg.ActivePermissionMode = defaultPermissionModeForRuntime(pg.ActiveRuntime)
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
	if pg.ChatDraft != nil && pg.ChatDraft.Peek() != nextDraft {
		pg.ChatDraft.Set(nextDraft)
	}
	if pg.SelectedFileID != nil && pg.SelectedFileID.Peek() != nextFile {
		pg.SelectedFileID.Set(nextFile)
	}
	if pg.RightPaneWidth != nil && rightW > 0 && pg.RightPaneWidth.Peek() != rightW {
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
	s *shell.Shell,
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
		wtChanged       bool
		repoChanged     bool
		rightHubChanged bool
		verifyWorktree  string
		nextDraft       string
		nextFile        string
		fetchMode       int
		afterSeq        int64
		tg              *kitcore.TaskGroup
	)

	pg.mu.Lock()
	prevRightFP := pg.rightHubFingerprintLocked()
	repoChanged = pg.ActiveRepoID != repo.ID

	pg.saveActiveSessionUILocked(curDraft)
	if pg.viewingArchivedSessionID != "" && sid != pg.viewingArchivedSessionID {
		prevArchived := pg.viewingArchivedSessionID
		pg.viewingArchivedSessionID = ""
		for _, r := range pg.Repos {
			r.Layout.CloseSession(prevArchived)
		}
	}
	pg.ActiveRepoID = repo.ID
	pg.SessionMenuOpenID = ""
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
	hasRepoDir := repoTargetDirLocked(repo) != ""
	pg.mu.Unlock()

	pg.notifySelectSession(sid)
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
	if verifyWorktree != "" && platform.IsAppRunning() && hasRepoDir {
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
				pg.focusWorkspaceRepo(s, targetRepo)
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
				pg.loadSessionEvents(s, sid)
			}
			if fetchMode != fetchNone {
				pg.mu.Lock()
				delete(pg.SessionEventsLoading, sid)
				pg.mu.Unlock()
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
			repo.Layout.Activate(sid)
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
	if activeKey.IsEmpty() {
		activeKey = pg.sessionKeyForRepoSessionLocked(repo, sid)
		pg.ActiveSessionUIKey = activeKey
	}
	pg.ensureSessionUIMapLocked()
	if !activeKey.IsEmpty() {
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

func (pg *Page) clearComposerForTargetLocked(repo *RepoEntry, sid string, targetKey SessionUIKey) {
	if ui := pg.SessionUI[targetKey]; ui != nil {
		ui.PendingAttachments, ui.PendingAttachNames, ui.EditingSeq, ui.EditingPreview, ui.Draft = nil, nil, 0, "", ""
	}
	if pg.ActiveSessionUIKey.IsEmpty() || pg.ActiveSessionUIKey == targetKey {
		pg.PendingAttachments, pg.PendingAttachNames, pg.EditingSeq, pg.EditingPreview = nil, nil, 0, ""
	}
	pg.syncDraftIndexLocked(repo, sid, "")
	if pg.ux.PastedSnippets != nil {
		delete(pg.ux.PastedSnippets, targetKey)
	}
	pg.markProjectsPersistDirtyLocked()
}
