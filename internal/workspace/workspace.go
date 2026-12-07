package workspace

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/kit/core"
)

const (
	// ShutdownBudget caps concurrent shutdown of all live terminal sessions on app quit.
	ShutdownBudget = 3 * time.Second
	// SavedScrollbackLines is the maximum number of lines captured per terminal on save.
	SavedScrollbackLines = 2000
)

// TerminalHandle is the narrow contract required from a live terminal session (e.g. kit/term.Session).
type TerminalHandle interface {
	CWD() string
	ScrollbackText(maxLines int) string
	IsAlive() bool
	Kill()
	BeginShutdown()
	ShutdownAndWait(timeout time.Duration)
}

// TerminalEntry tracks a live attached terminal inside an OpenProject.
type TerminalEntry[T TerminalHandle] struct {
	ID         string
	Handle     T
	Title      *string
	InitialCWD string
	Attention  bool
	Exited     bool
}

// LoadedProject bundles everything read from Persistence to open one project.
type LoadedProject struct {
	Info      Project
	Layout    json.RawMessage
	Terminals []SavedTerminal
}

// LoadProject registers path (or finds existing) and reads its saved layout and terminals.
func LoadProject(ctx context.Context, store Persistence, path string) (LoadedProject, error) {
	info, err := store.AddProject(ctx, path)
	if err != nil {
		return LoadedProject{}, err
	}
	return loadExistingProject(ctx, store, info)
}

// LoadAll reads every stored project in rail order.
func LoadAll(ctx context.Context, store Persistence) ([]LoadedProject, error) {
	projects, err := store.Projects(ctx)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(projects, func(a, b Project) int {
		if a.Position != b.Position {
			return int(a.Position - b.Position)
		}
		return int(a.ID - b.ID)
	})
	loaded := make([]LoadedProject, 0, len(projects))
	for _, info := range projects {
		lp, err := loadExistingProject(ctx, store, info)
		if err != nil {
			return nil, err
		}
		loaded = append(loaded, lp)
	}
	return loaded, nil
}

// PruneMissingProjects drops stored projects whose directory no longer exists on disk
// and removes their stale rows from store.
func PruneMissingProjects(ctx context.Context, store Persistence, projects []LoadedProject) []LoadedProject {
	kept := make([]LoadedProject, 0, len(projects))
	for _, proj := range projects {
		if info, err := os.Stat(proj.Info.Path); err == nil && info.IsDir() {
			kept = append(kept, proj)
		} else {
			_ = store.RemoveProject(ctx, proj.Info.ID)
		}
	}
	return kept
}

func loadExistingProject(ctx context.Context, store Persistence, info Project) (LoadedProject, error) {
	layout, _, err := store.Layout(ctx, info.ID)
	if err != nil {
		return LoadedProject{}, err
	}
	terms, err := store.Terminals(ctx, info.ID)
	if err != nil {
		return LoadedProject{}, err
	}
	return LoadedProject{Info: info, Layout: layout, Terminals: terms}, nil
}

// OpenProject manages an open project's Layout, live terminals, and lazily restorable terminals.
type OpenProject[T TerminalHandle] struct {
	Info       Project
	Layout     Layout
	terminals  map[string]*TerminalEntry[T]
	restorable map[string]SavedTerminal
}

// OpenProjectFromLoaded restores an OpenProject from a LoadedProject snapshot.
func OpenProjectFromLoaded[T TerminalHandle](loaded LoadedProject) *OpenProject[T] {
	layout, ok := LayoutFromJSON(loaded.Layout)
	if !ok {
		layout = NewLayout()
	}
	referenced := make(map[string]struct{})
	for _, id := range layout.TerminalIDs() {
		referenced[id] = struct{}{}
	}
	restorable := make(map[string]SavedTerminal)
	for _, t := range loaded.Terminals {
		if _, ok := referenced[t.ID]; ok {
			restorable[t.ID] = t
		}
	}
	if len(layout.Sessions) == 0 {
		layout.OpenChatSession("", "antigravity", loaded.Info.Path, nil)
	}
	return &OpenProject[T]{
		Info:       loaded.Info,
		Layout:     layout,
		terminals:  make(map[string]*TerminalEntry[T]),
		restorable: restorable,
	}
}

func (p *OpenProject[T]) ID() ProjectID { return p.Info.ID }
func (p *OpenProject[T]) Root() string  { return p.Info.Path }

// NewTerminalTab adds an independent terminal tab in the active session's companion pane.
func (p *OpenProject[T]) NewTerminalTab() (string, TabID) {
	p.Layout.EnsureSession(p.Info.Path)
	id := core.NewID()
	tabID, _ := p.Layout.OpenCompanion(NewTerminalPane(id))
	return id, tabID
}

func (p *OpenProject[T]) Terminal(id string) (*TerminalEntry[T], bool) {
	e, ok := p.terminals[id]
	return e, ok
}

func (p *OpenProject[T]) SavedTerminal(id string) (SavedTerminal, bool) {
	s, ok := p.restorable[id]
	return s, ok
}

// TakeRestorable removes and returns saved state for a dormant terminal so the caller can respawn it.
func (p *OpenProject[T]) TakeRestorable(id string) (SavedTerminal, bool) {
	s, ok := p.restorable[id]
	if ok {
		delete(p.restorable, id)
	}
	return s, ok
}

// AttachTerminal registers a live terminal handle, replacing and killing any previous handle for id.
func (p *OpenProject[T]) AttachTerminal(id string, handle T, cwd string, title *string) {
	delete(p.restorable, id)
	if old, ok := p.terminals[id]; ok {
		old.Handle.Kill()
	}
	p.terminals[id] = &TerminalEntry[T]{
		ID:         id,
		Handle:     handle,
		Title:      title,
		InitialCWD: cwd,
	}
}

// DropTerminal kills and forgets terminal id.
func (p *OpenProject[T]) DropTerminal(id string) {
	delete(p.restorable, id)
	if old, ok := p.terminals[id]; ok {
		delete(p.terminals, id)
		old.Handle.Kill()
	}
}

// CloseTab closes tab (or its entire session if a chat tab) and kills every terminal it owned.
func (p *OpenProject[T]) CloseTab(tab TabID) []Tab {
	closed := p.Layout.CloseTab(tab)
	for _, t := range closed {
		if t.Kind.Kind == PaneTerminal {
			p.DropTerminal(t.Kind.TerminalID)
		}
	}
	return closed
}

func (p *OpenProject[T]) NeedsAttention() bool {
	for _, t := range p.terminals {
		if t.Attention {
			return true
		}
	}
	return false
}

func (p *OpenProject[T]) LiveTerminals() int {
	n := 0
	for _, t := range p.terminals {
		if !t.Exited {
			n++
		}
	}
	return n
}

type liveSaveEntry[T TerminalHandle] struct {
	id         string
	title      *string
	initialCWD string
	handle     T
}

// SaveJob captures an immutable snapshot of project layout + terminal handles for background persistence.
type SaveJob[T TerminalHandle] struct {
	Project ProjectID
	layout  json.RawMessage
	live    []liveSaveEntry[T]
	dormant []SavedTerminal
}

// SaveJob prepares a SaveJob for p.
func (p *OpenProject[T]) SaveJob() SaveJob[T] {
	refList := p.Layout.TerminalIDs()
	refSet := make(map[string]struct{}, len(refList))
	for _, id := range refList {
		refSet[id] = struct{}{}
	}
	var live []liveSaveEntry[T]
	var dormant []SavedTerminal
	for _, id := range refList {
		if entry, ok := p.terminals[id]; ok {
			live = append(live, liveSaveEntry[T]{
				id:         entry.ID,
				title:      entry.Title,
				initialCWD: entry.InitialCWD,
				handle:     entry.Handle,
			})
		} else if saved, ok := p.restorable[id]; ok {
			dormant = append(dormant, saved)
		}
	}
	_ = refSet
	return SaveJob[T]{
		Project: p.Info.ID,
		layout:  p.Layout.ToJSON(),
		live:    live,
		dormant: dormant,
	}
}

// Run captures live terminal scrollback and persists layout & terminals into store.
func (j SaveJob[T]) Run(ctx context.Context, store Persistence) error {
	saved := make([]SavedTerminal, 0, len(j.dormant)+len(j.live))
	saved = append(saved, j.dormant...)
	for _, item := range j.live {
		cwd := item.handle.CWD()
		if cwd == "" {
			cwd = item.initialCWD
		}
		saved = append(saved, SavedTerminal{
			ID:         item.id,
			ProjectID:  j.Project,
			CWD:        cwd,
			Title:      item.title,
			Scrollback: item.handle.ScrollbackText(SavedScrollbackLines),
		})
	}
	if err := store.SetLayout(ctx, j.Project, j.layout); err != nil {
		return err
	}
	return store.SetTerminals(ctx, j.Project, saved)
}

// Workspace manages all open projects in rail order and tracks the active project.
type Workspace[T TerminalHandle] struct {
	projects []*OpenProject[T]
	active   ProjectID
	hasAct   bool
}

// NewWorkspace creates an empty Workspace.
func NewWorkspace[T TerminalHandle]() *Workspace[T] {
	return &Workspace[T]{}
}

func (w *Workspace[T]) Projects() []*OpenProject[T] { return w.projects }

func (w *Workspace[T]) Project(id ProjectID) *OpenProject[T] {
	for _, p := range w.projects {
		if p.Info.ID == id {
			return p
		}
	}
	return nil
}

func (w *Workspace[T]) ActiveID() (ProjectID, bool) {
	return w.active, w.hasAct
}

func (w *Workspace[T]) Active() *OpenProject[T] {
	if !w.hasAct {
		return nil
	}
	return w.Project(w.active)
}

// Open adds loaded to the rail (or returns existing ID). First opened project becomes active.
func (w *Workspace[T]) Open(loaded LoadedProject) ProjectID {
	id := loaded.Info.ID
	if w.Project(id) == nil {
		w.projects = append(w.projects, OpenProjectFromLoaded[T](loaded))
	}
	if !w.hasAct {
		w.active = id
		w.hasAct = true
	}
	return id
}

// Activate switches the active project without killing sessions of other projects.
func (w *Workspace[T]) Activate(id ProjectID) bool {
	if w.Project(id) == nil {
		return false
	}
	w.active = id
	w.hasAct = true
	return true
}

// ActivateIndex selects a project by 0-based rail index (Cmd+1..9).
func (w *Workspace[T]) ActivateIndex(index int) (ProjectID, bool) {
	if index < 0 || index >= len(w.projects) {
		return 0, false
	}
	id := w.projects[index].Info.ID
	w.active = id
	w.hasAct = true
	return id, true
}

// Close removes a project from the rail, kills its live terminals, and returns its final SaveJob.
func (w *Workspace[T]) Close(id ProjectID) (SaveJob[T], bool) {
	idx := -1
	for i, p := range w.projects {
		if p.Info.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return SaveJob[T]{}, false
	}
	proj := w.projects[idx]
	w.projects = append(w.projects[:idx], w.projects[idx+1:]...)
	job := proj.SaveJob()
	if w.hasAct && w.active == id {
		if len(w.projects) == 0 {
			w.active = 0
			w.hasAct = false
		} else {
			nextIdx := idx - 1
			if nextIdx < 0 {
				nextIdx = 0
			}
			w.active = w.projects[nextIdx].Info.ID
		}
	}
	for _, entry := range proj.terminals {
		entry.Handle.Kill()
	}
	return job, true
}

// Reorder moves project id to rail position toIndex and returns the new ordered IDs.
func (w *Workspace[T]) Reorder(id ProjectID, toIndex int) []ProjectID {
	from := -1
	for i, p := range w.projects {
		if p.Info.ID == id {
			from = i
			break
		}
	}
	if from >= 0 {
		proj := w.projects[from]
		w.projects = append(w.projects[:from], w.projects[from+1:]...)
		if toIndex < 0 {
			toIndex = 0
		}
		if toIndex > len(w.projects) {
			toIndex = len(w.projects)
		}
		w.projects = append(w.projects[:toIndex], append([]*OpenProject[T]{proj}, w.projects[toIndex:]...)...)
	}
	ids := make([]ProjectID, len(w.projects))
	for i, p := range w.projects {
		ids[i] = p.Info.ID
	}
	return ids
}

// SaveJobs collects SaveJobs for all open projects.
func (w *Workspace[T]) SaveJobs() []SaveJob[T] {
	jobs := make([]SaveJob[T], len(w.projects))
	for i, p := range w.projects {
		jobs[i] = p.SaveJob()
	}
	return jobs
}

// KillAll forcefully terminates all live terminals across all projects.
func (w *Workspace[T]) KillAll() {
	for _, p := range w.projects {
		for _, e := range p.terminals {
			e.Handle.Kill()
		}
	}
}

// ShutdownAllAndWait fans out graceful shutdown of all live terminals concurrently within budget.
func (w *Workspace[T]) ShutdownAllAndWait(budget time.Duration) {
	if budget <= 0 {
		budget = ShutdownBudget
	}
	var handles []T
	for _, p := range w.projects {
		for _, e := range p.terminals {
			handles = append(handles, e.Handle)
		}
		clear(p.terminals)
	}
	if len(handles) == 0 {
		return
	}
	for _, h := range handles {
		h.BeginShutdown()
	}

	tg := core.NewTaskGroup(context.Background())
	var wg sync.WaitGroup
	for _, h := range handles {
		handle := h
		wg.Add(1)
		tg.Go("workspace.term.shutdown", func(_ context.Context) {
			defer wg.Done()
			handle.ShutdownAndWait(budget)
		})
	}
	tg.Shutdown(budget)
}

// RestoreCommand describes the command used to replay saved scrollback before exec-ing the login shell.
type RestoreCommand struct {
	Program string
	Args    []string
	CWD     string
}

// BuildRestoreCommand writes saved scrollback into scratchDir and returns a shell command
// that replays the scrollback and execs shell. Returns (nil, nil) if scrollback is blank.
func BuildRestoreCommand(saved SavedTerminal, scratchDir, shell string) (*RestoreCommand, error) {
	text := strings.TrimRight(saved.Scrollback, " \t\r\n")
	if text == "" {
		return nil, nil
	}
	if err := os.MkdirAll(scratchDir, 0o755); err != nil {
		return nil, err
	}
	file := filepath.Join(scratchDir, saved.ID+".restore")
	if err := os.WriteFile(file, []byte(text+"\n"), 0o600); err != nil {
		return nil, err
	}
	cwd := "/"
	if info, err := os.Stat(saved.CWD); err == nil && info.IsDir() {
		cwd = saved.CWD
	}
	script := `cat "$1"; rm -f "$1"; printf '\033[2m── restored ──\033[0m\n'; exec "$2" -l`
	return &RestoreCommand{
		Program: "/bin/sh",
		Args:    []string{"-c", script, "vibevalley-restore", file, shell},
		CWD:     cwd,
	}, nil
}
