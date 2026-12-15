package projects

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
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
	pg.mu.Lock()
	pg.persistStore = store
	pg.persistOwned = false
	pg.persistLoaded = false
	pg.mu.Unlock()
	pg.loadPersistedProjectsState(ctx, nil)
}

func (pg *Page) ensureLivePersistenceStore() workspace.Persistence {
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

	dbPath := filepath.Join(env.Home(), "shell", "state.db")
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

	var nextDraft, nextFile, restoredSID string
	var sideW float32
	hasRestore := false

	pg.mu.Lock()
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
				lang := widgets.DetectCodeLanguage(it.Path)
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
				SelectedFileLang:     widgets.DetectCodeLanguage(snap.SelectedFilePath),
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
