package projects

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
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

// AttachPersistence binds a workspace.Persistence store (such as workspace.OpenInMemoryStore
// in tests or shell/state.db in live desktop execution) and loads any saved session layouts & drafts.
func (pg *Page) AttachPersistence(ctx context.Context, store workspace.Persistence) {
	pg.persistStore = store
	pg.persistOwned = false
	pg.persistLoaded = false
	pg.loadPersistedProjectsState(ctx, nil)
}

func openDefaultPersistenceStore() workspace.Persistence {
	dbPath := filepath.Join(env.Home(), "shell", "state.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil
	}
	opened, err := workspace.OpenStore(context.Background(), dbPath)
	if err != nil {
		return nil
	}
	return opened
}

func (pg *Page) installOwnedPersistenceStore(opened workspace.Persistence) {
	if opened == nil {
		return
	}
	if pg.persistStore == nil {
		pg.persistStore = opened
		pg.persistOwned = true
		return
	}
	if c, ok := opened.(io.Closer); ok {
		_ = c.Close()
	}
}

func (pg *Page) preparePersistLoad() (workspace.Persistence, bool) {
	if pg.persistLoaded {
		return nil, false
	}
	pg.persistLoaded = true
	if pg.persistStore != nil {
		return pg.persistStore, true
	}
	if !platform.IsAppRunning() || pg.persistInitTried {
		return nil, false
	}
	pg.persistInitTried = true
	return nil, true
}

func (pg *Page) ensureLivePersistenceStore() workspace.Persistence {
	if pg.persistStore != nil {
		return pg.persistStore
	}
	if !platform.IsAppRunning() || pg.persistInitTried {
		return nil
	}
	pg.persistInitTried = true
	if opened := openDefaultPersistenceStore(); opened != nil {
		pg.installOwnedPersistenceStore(opened)
	}
	return pg.persistStore
}

func (pg *Page) markProjectsPersistDirtyLocked() {
	pg.persistSeq++
}

type repoLayoutWrite struct {
	path string
	raw  json.RawMessage
}

type persistedWritePayload struct {
	layoutWrites []repoLayoutWrite
	envSnap      persistedProjectsStateEnvelope
}

func (pg *Page) buildPersistedWritePayload() persistedWritePayload {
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

	var layoutWrites []repoLayoutWrite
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
	return persistedWritePayload{layoutWrites: layoutWrites, envSnap: envSnap}
}

func writePersistedStatePayload(ctx context.Context, store workspace.Persistence, payload persistedWritePayload) error {
	for _, lw := range payload.layoutWrites {
		if proj, err := store.AddProject(ctx, lw.path); err == nil {
			_ = store.SetLayout(ctx, proj.ID, lw.raw)
		}
	}
	rawEnv, err := json.Marshal(payload.envSnap)
	if err != nil {
		return err
	}
	return store.SetSetting(ctx, persistedSessionUISettingKey, rawEnv)
}

func (pg *Page) schedulePersistProjectsState(s *state.App) {
	store := pg.ensureLivePersistenceStore()
	if store == nil {
		return
	}
	if !platform.IsAppRunning() || !s.HasLiveWindow() {
		_ = pg.FlushPersistedState(context.Background())
		return
	}
	if pg.persistScheduled {
		return
	}
	pg.persistScheduled = true
	tg := pg.ensureTasksLocked()

	tg.Go("projects-persist-state", func(ctx context.Context) {
		timer := time.NewTimer(320 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			pg.onMain(s, func() { pg.persistScheduled = false })
			return
		case <-timer.C:
		}
		payloadCh := make(chan persistedWritePayload, 1)
		pg.onMain(s, func() {
			pg.persistScheduled = false
			payloadCh <- pg.buildPersistedWritePayload()
		})
		select {
		case <-ctx.Done():
			return
		case payload := <-payloadCh:
			_ = writePersistedStatePayload(ctx, store, payload)
		}
	})
}

// FlushPersistedState synchronously writes per-project layouts and per-session composer drafts/layouts to state.db.
func (pg *Page) FlushPersistedState(ctx context.Context) error {
	store := pg.ensureLivePersistenceStore()
	if store == nil {
		return nil
	}
	return writePersistedStatePayload(ctx, store, pg.buildPersistedWritePayload())
}

type persistedLoadResult struct {
	valid        bool
	savedLayouts map[string]workspace.Layout
	envSnap      persistedProjectsStateEnvelope
	hasEnv       bool
}

func readPersistedProjectsState(ctx context.Context, store workspace.Persistence) persistedLoadResult {
	projects, _ := store.Projects(ctx)
	savedLayouts := make(map[string]workspace.Layout, len(projects))
	for _, p := range projects {
		if raw, ok, err := store.Layout(ctx, p.ID); err == nil && ok && len(raw) > 0 {
			if l, ok := workspace.LayoutFromJSON(raw); ok {
				savedLayouts[filepath.Clean(p.Path)] = l
			}
		}
	}
	var envSnap persistedProjectsStateEnvelope
	hasEnv := false
	if raw, ok, err := store.Setting(ctx, persistedSessionUISettingKey); err == nil && ok && len(raw) > 0 {
		if json.Unmarshal(raw, &envSnap) == nil {
			hasEnv = true
		}
	}
	return persistedLoadResult{
		valid:        true,
		savedLayouts: savedLayouts,
		envSnap:      envSnap,
		hasEnv:       hasEnv,
	}
}

func (pg *Page) loadPersistedProjectsState(ctx context.Context, s *state.App) {
	store := pg.ensureLivePersistenceStore()
	if store == nil || pg.persistLoaded {
		return
	}
	pg.persistLoaded = true
	pg.applyLoadedPersistedState(s, readPersistedProjectsState(ctx, store))
}

func (pg *Page) applyLoadedPersistedState(s *state.App, loaded persistedLoadResult) {
	savedLayouts := loaded.savedLayouts
	envSnap := loaded.envSnap
	hasEnv := loaded.hasEnv

	var nextDraft, nextFile, restoredSID string
	var sideW float32
	hasRestore := false

	if len(savedLayouts) > 0 {
		pg.savedLayoutsByPath = savedLayouts
		for _, r := range pg.Repos {
			if l, ok := savedLayouts[filepath.Clean(r.Path)]; ok && len(l.Sessions) > 0 {
				prevSessions := r.Layout.Sessions
				r.Layout = l.Clone()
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
				pg.SyncedRepoKeys = ""
			}
		}
	}
	if hasEnv {
		if envSnap.SidebarVisible != nil {
			pg.SidebarVisible = *envSnap.SidebarVisible
		}
		if envSnap.SidebarWidth > 0 {
			sideW = envSnap.SidebarWidth
		}
		pg.ensureSessionUIMapLocked()
		for k, snap := range envSnap.Sessions {
			openFiles := make([]RightOpenFile, 0, len(snap.OpenFiles))
			for _, it := range snap.OpenFiles {
				isImg := IsImageFilePath(it.Path)
				lang := design.DetectCodeLanguage(it.Path)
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
			if len(snap.QueuedPrompts) > 0 {
				_ = pg.stepTurnLocked(k, TurnEvent{
					Kind:     TurnEvRestorePersistedQueue,
					Restored: snap.QueuedPrompts,
				})
			}
			pg.SessionUI[k] = &SessionUIState{
				LayoutInitialized:    true,
				RightPaneOpen:        snap.RightPaneOpen,
				ActiveRightTab:       tab,
				RightPaneWidth:       snap.RightPaneWidth,
				DiffMode:             design.DiffMode(snap.DiffMode),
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
				SelectedFileLang:     design.DetectCodeLanguage(snap.SelectedFilePath),
				SelectedDiffPath:     snap.SelectedDiffPath,
				SelectedDiffStaged:   snap.SelectedDiffStaged,
			}
		}
		if envSnap.ActiveRepoPath != "" {
			cleanActive := filepath.Clean(envSnap.ActiveRepoPath)
			pg.savedActiveRepoPath = cleanActive
			for _, r := range pg.Repos {
				if filepath.Clean(r.Path) == cleanActive {
					pg.ActiveRepoID = r.ID
					pg.ExpandedRepos[r.ID] = true
					break
				}
			}
		}
	}
	if active := pg.activeRepoLocked(); active != nil {
		var sid, rt string
		if sw := active.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
			rt = sw.Runtime
		}
		restoredSID = sid
		key := pg.sessionKeyForRepoSessionLocked(active, sid)
		if !key.IsEmpty() {
			nextDraft, nextFile = pg.restoreSessionUILocked(key, rt)
			hasRestore = true
		}
	}
	if sideW > 0 && pg.SidebarWidth != nil && pg.SidebarWidth.Peek() != sideW {
		pg.SidebarWidth.Set(sideW)
	}
	if hasRestore {
		pg.notifySelectSession(restoredSID)
		pg.applyRestoredSessionSignals(nextDraft, nextFile)
	}
	_ = s
}

// restoreOnUI defers signal writes onto the next UI tick when running inside a render pass,
// guarding against session switch or user typing before the deferred callback runs.
func (pg *Page) restoreOnUI(s *state.App, key SessionUIKey, apply func()) {
	if s == nil || !s.HasLiveWindow() {
		apply()
		return
	}
	before := pg.ChatDraft.Peek()
	s.UpdateOnMain(func() {
		if pg.ActiveSessionUIKey == key && pg.ChatDraft.Peek() == before {
			apply()
		}
	})
}
