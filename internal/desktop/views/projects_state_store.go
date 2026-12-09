package views

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/desktop/workspace"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

const persistedSessionUISettingKey = "projects.session_ui.v1"

type persistedOpenFileItem struct {
	Path  string `json:"path"`
	Title string `json:"title"`
}

type persistedSessionSnapshot struct {
	Draft                string                         `json:"draft,omitempty"`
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
	ActivePermissionMode protocol.SessionPermissionMode `json:"activePermissionMode,omitempty"`
	UserPickedRuntime    bool                           `json:"userPickedRuntime,omitempty"`
}

type persistedProjectsStateEnvelope struct {
	ActiveRepoPath string                              `json:"activeRepoPath,omitempty"`
	SidebarVisible *bool                               `json:"sidebarVisible,omitempty"`
	SidebarWidth   float32                             `json:"sidebarWidth,omitempty"`
	Sessions       map[string]persistedSessionSnapshot `json:"sessions,omitempty"`
}

// AttachPersistence binds a workspace.Persistence store (such as workspace.OpenInMemoryStore
// in tests or shell/state.db in live desktop execution) and loads any saved session layouts & drafts.
func (st *projectsViewState) AttachPersistence(ctx context.Context, store workspace.Persistence) {
	st.mu.Lock()
	st.persistStore = store
	st.persistLoaded = false
	st.mu.Unlock()
	st.loadPersistedProjectsState(ctx)
}

func (st *projectsViewState) ensureLivePersistenceStore() workspace.Persistence {
	st.mu.Lock()
	if st.persistStore != nil {
		s := st.persistStore
		st.mu.Unlock()
		return s
	}
	if !platform.IsAppRunning() || st.persistInitTried {
		st.mu.Unlock()
		return nil
	}
	st.persistInitTried = true
	st.mu.Unlock()

	dbPath := filepath.Join(env.Home(), "shell", "state.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil
	}
	opened, err := workspace.OpenStore(context.Background(), dbPath)
	if err != nil {
		return nil
	}
	st.mu.Lock()
	if st.persistStore == nil {
		st.persistStore = opened
	} else {
		_ = opened.Close()
	}
	store := st.persistStore
	st.mu.Unlock()
	return store
}

func (st *projectsViewState) markProjectsPersistDirtyLocked() {
	st.persistSeq++
}

func (st *projectsViewState) schedulePersistProjectsState(s *shell.Shell) {
	store := st.ensureLivePersistenceStore()
	if store == nil {
		return
	}
	if !platform.IsAppRunning() {
		_ = st.FlushPersistedState(context.Background())
		return
	}
	st.mu.Lock()
	if st.persistScheduled {
		st.mu.Unlock()
		return
	}
	st.persistScheduled = true
	tg := st.ensureTasksLocked()
	st.mu.Unlock()

	tg.Go("projects-persist-state", func(ctx context.Context) {
		timer := time.NewTimer(320 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			st.mu.Lock()
			st.persistScheduled = false
			st.mu.Unlock()
			return
		case <-timer.C:
		}
		st.mu.Lock()
		st.persistScheduled = false
		st.mu.Unlock()
		_ = st.FlushPersistedState(ctx)
		_ = s
	})
}

// FlushPersistedState synchronously writes per-project layouts and per-session composer drafts/layouts to state.db.
func (st *projectsViewState) FlushPersistedState(ctx context.Context) error {
	store := st.ensureLivePersistenceStore()
	if store == nil {
		return nil
	}
	curDraft := ""
	if st.ChatDraft != nil {
		curDraft = st.ChatDraft.Peek()
	}
	sideW := float32(256)
	if st.SidebarWidth != nil {
		if w := st.SidebarWidth.Peek(); w > 0 {
			sideW = w
		}
	}

	type repoLayoutWrite struct {
		path string
		raw  json.RawMessage
	}
	var layoutWrites []repoLayoutWrite

	st.mu.Lock()
	if st.ActiveSessionUIKey != "" {
		st.saveActiveSessionUILocked(curDraft)
	}
	vis := st.SidebarVisible
	envSnap := persistedProjectsStateEnvelope{
		SidebarVisible: &vis,
		SidebarWidth:   sideW,
		Sessions:       make(map[string]persistedSessionSnapshot, len(st.SessionUI)),
	}
	if active := st.activeRepoLocked(); active != nil {
		envSnap.ActiveRepoPath = active.Path
	}
	for _, r := range st.Repos {
		if r == nil || strings.TrimSpace(r.Path) == "" {
			continue
		}
		if raw, err := json.Marshal(r.Layout); err == nil {
			layoutWrites = append(layoutWrites, repoLayoutWrite{path: r.Path, raw: raw})
		}
	}
	for k, ui := range st.SessionUI {
		if ui == nil || k == "" {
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
			UserPickedRuntime:    ui.UserPickedRuntime,
		}
	}
	st.mu.Unlock()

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

func (st *projectsViewState) loadPersistedProjectsState(ctx context.Context) {
	store := st.ensureLivePersistenceStore()
	if store == nil {
		return
	}
	st.mu.Lock()
	if st.persistLoaded {
		st.mu.Unlock()
		return
	}
	st.persistLoaded = true
	st.mu.Unlock()

	projects, _ := store.Projects(ctx)
	savedLayouts := make(map[string]workspace.Layout, len(projects))
	for _, p := range projects {
		if raw, ok, err := store.Layout(ctx, p.ID); err == nil && ok && len(raw) > 0 {
			var l workspace.Layout
			if json.Unmarshal(raw, &l) == nil {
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

	var nextDraft, nextFile string
	var sideW float32
	hasRestore := false

	st.mu.Lock()
	if len(savedLayouts) > 0 {
		st.savedLayoutsByPath = savedLayouts
		for _, r := range st.Repos {
			if l, ok := savedLayouts[filepath.Clean(r.Path)]; ok && len(l.Sessions) > 0 {
				r.Layout = l
			}
		}
	}
	if hasEnv {
		if envSnap.SidebarVisible != nil {
			st.SidebarVisible = *envSnap.SidebarVisible
		}
		if envSnap.SidebarWidth > 0 {
			sideW = envSnap.SidebarWidth
		}
		st.ensureSessionUIMapLocked()
		for k, snap := range envSnap.Sessions {
			openFiles := make([]rightOpenFile, 0, len(snap.OpenFiles))
			for _, it := range snap.OpenFiles {
				openFiles = append(openFiles, rightOpenFile{
					Path:  it.Path,
					Title: it.Title,
					Lang:  detectShikiLanguage(it.Path),
				})
			}
			expMap := make(map[string]bool, len(snap.ExpandedTreeDirs))
			for _, d := range snap.ExpandedTreeDirs {
				expMap[d] = true
			}
			tab := rightHubTab(snap.ActiveRightTab)
			if tab == "" {
				tab = rightTabFiles
			}
			perm := snap.ActivePermissionMode
			if perm == "" {
				perm = protocol.SessionPermissionModeAsk
			}
			st.SessionUI[k] = &projectSessionUIState{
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
				UserPickedRuntime:    snap.UserPickedRuntime,
				CopiedKeys:           make(map[string]bool),
				ChatExpandedKeys:     make(map[string]bool),
				OpenFiles:            openFiles,
				ActiveOpenFile:       snap.ActiveOpenFile,
				SelectedFilePath:     snap.SelectedFilePath,
				SelectedFileLang:     detectShikiLanguage(snap.SelectedFilePath),
				SelectedDiffPath:     snap.SelectedDiffPath,
				SelectedDiffStaged:   snap.SelectedDiffStaged,
			}
		}
		if envSnap.ActiveRepoPath != "" {
			cleanActive := filepath.Clean(envSnap.ActiveRepoPath)
			st.savedActiveRepoPath = cleanActive
			for _, r := range st.Repos {
				if filepath.Clean(r.Path) == cleanActive {
					st.ActiveRepoID = r.ID
					break
				}
			}
		}
	}
	if active := st.activeRepoLocked(); active != nil {
		var sid, rt string
		if sw := active.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
			rt = sw.Chat.Kind.Runtime
		}
		key := st.sessionKeyForRepoSessionLocked(active, sid)
		if key != "" {
			nextDraft, nextFile = st.restoreSessionUILocked(key, rt)
			hasRestore = true
		}
	}
	st.mu.Unlock()

	if sideW > 0 && st.SidebarWidth != nil {
		st.SidebarWidth.Set(sideW)
	}
	if hasRestore {
		st.applyRestoredSessionSignals(nextDraft, nextFile)
	}
}
