package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/kit/core"
)

type fakeTerm struct {
	cwd        string
	scrollback string
	killed     *atomic.Bool
	begun      *atomic.Int32
	finished   *atomic.Int32
	waitDelay  time.Duration
}

func newFakeTerm(cwd, scrollback string) fakeTerm {
	return fakeTerm{
		cwd:        cwd,
		scrollback: scrollback,
		killed:     &atomic.Bool{},
		begun:      &atomic.Int32{},
		finished:   &atomic.Int32{},
	}
}

func (f fakeTerm) CWD() string                 { return f.cwd }
func (f fakeTerm) ScrollbackText(int) string   { return f.scrollback }
func (f fakeTerm) IsAlive() bool               { return !f.killed.Load() }
func (f fakeTerm) Kill()                       { f.killed.Store(true) }
func (f fakeTerm) BeginShutdown()              { f.begun.Add(1) }
func (f fakeTerm) ShutdownAndWait(t time.Duration) {
	if f.waitDelay > 0 {
		d := f.waitDelay
		if d > t {
			d = t
		}
		time.Sleep(d)
	}
	f.finished.Add(1)
}

func TestLayoutSessionsCompanionsAndHooksJSON(t *testing.T) {
	l := NewLayout()
	title1 := "First"
	s1 := l.OpenChatSession("sess-1", "claude", "/repo", &title1)
	t1, _ := l.OpenCompanion(NewTerminalPane("term-a1"))
	t2, _ := l.OpenCompanion(NewTerminalPane("term-a2"))
	if t1 == t2 {
		t.Fatalf("each terminal must open an independent companion tab")
	}
	if len(l.ActiveSessionPtr().Companions) != 2 || !l.ActiveSessionPtr().IsCompanionVisible() {
		t.Fatalf("expected 2 visible companions")
	}

	s2 := l.OpenChatSession("sess-2", "claude", "/repo", nil)
	if l.ActiveSessionPtr().Chat.ID != s2 || len(l.ActiveSessionPtr().Companions) != 0 {
		t.Fatalf("second session must isolate companions")
	}
	traj2, ok := l.ToggleCompanion(PaneKind{Kind: PaneTrajectory})
	if !ok || l.ActiveTab().ID != traj2 {
		t.Fatalf("toggle companion failed")
	}
	// Toggling again collapses without removing tab.
	if _, ok := l.ToggleCompanion(PaneKind{Kind: PaneTrajectory}); ok {
		t.Fatalf("expected collapse")
	}
	if l.ActiveSessionPtr().IsCompanionVisible() || len(l.ActiveSessionPtr().Companions) != 1 || l.Focus != FocusChat {
		t.Fatalf("expected collapsed right pane with 1 tab preserved")
	}

	// Switch back to s1 -> restores its 2 terminals.
	if !l.Activate(s1) || len(l.ActiveSessionPtr().Companions) != 2 || l.ActiveSessionPtr().ActiveCompanionTab().ID != t2 {
		t.Fatalf("switching back to s1 did not restore state")
	}

	// Empty hooks omitted in JSON; non-empty hooks round-trip.
	raw := l.ToJSON()
	if strings.Contains(string(raw), `"hooks"`) {
		t.Fatalf("empty hooks must be omitted from JSON: %s", string(raw))
	}
	var overrides TabHookOverrides
	overrides.SetEnabled("idegraph", false, true)
	if !l.SetTerminalHookOverrides("term-a1", overrides) {
		t.Fatalf("expected hook override update")
	}
	restored, ok := LayoutFromJSON(l.ToJSON())
	if !ok {
		t.Fatalf("LayoutFromJSON failed")
	}
	gotOverrides, ok := restored.TerminalHookOverrides("term-a1")
	if !ok || !gotOverrides.Equal(overrides) {
		t.Fatalf("hook overrides did not round-trip: %+v", gotOverrides)
	}

	// Reorder companions & close chat closes all its companions.
	f1, _ := restored.OpenCompanion(NewFilePane("a.go"))
	if !restored.MoveCompanionTab(f1, 0) || restored.ActiveSessionPtr().Companions[0].ID != f1 {
		t.Fatalf("MoveCompanionTab failed")
	}
	closed := restored.CloseTab(s1)
	if len(closed) != 4 {
		t.Fatalf("closing chat must close chat + 3 companions, got %d", len(closed))
	}
}

func TestSQLiteStoreRoundTripAndScrollbackCap(t *testing.T) {
	ctx := context.Background()
	store, err := OpenInMemoryStore(ctx)
	if err != nil {
		t.Fatalf("OpenInMemoryStore: %v", err)
	}
	defer store.Close()

	p1, err := store.AddProject(ctx, "/code/alpha/")
	if err != nil {
		t.Fatalf("AddProject alpha: %v", err)
	}
	p1Dup, err := store.AddProject(ctx, "/code/alpha")
	if err != nil || p1Dup.ID != p1.ID {
		t.Fatalf("normalized duplicate path should return existing project: %+v vs %+v", p1Dup, p1)
	}
	p2, err := store.AddProject(ctx, "/code/beta")
	if err != nil {
		t.Fatalf("AddProject beta: %v", err)
	}
	if err := store.ReorderProjects(ctx, []ProjectID{p2.ID, p1.ID}); err != nil {
		t.Fatalf("ReorderProjects: %v", err)
	}
	projs, err := store.Projects(ctx)
	if err != nil || len(projs) != 2 || projs[0].ID != p2.ID {
		t.Fatalf("unexpected project order: %+v %v", projs, err)
	}

	// Scrollback truncation to 512 KiB valid UTF-8 tail.
	big := strings.Repeat("你", 200_000) // 600,000 bytes > 512 KiB
	title := "shell"
	if err := store.SetTerminals(ctx, p1.ID, []SavedTerminal{
		{ID: "t1", ProjectID: p1.ID, CWD: "/code/alpha", Title: &title, Scrollback: big},
	}); err != nil {
		t.Fatalf("SetTerminals: %v", err)
	}
	terms, err := store.Terminals(ctx, p1.ID)
	if err != nil || len(terms) != 1 || len(terms[0].Scrollback) > MaxTerminalScrollbackBytes {
		t.Fatalf("scrollback not bounded: len=%d err=%v", len(terms[0].Scrollback), err)
	}

	// Terminal hooks setting round-trip.
	hooks := LoadTerminalHooks(ctx, store)
	if hooks.IsWorkspaceHookEnabled("/code/alpha", "idegraph") {
		t.Fatalf("hooks must default OFF")
	}
	hooks.SetWorkspaceHookEnabled("/code/alpha", "idegraph", true)
	if err := SaveTerminalHooks(ctx, store, hooks); err != nil {
		t.Fatalf("SaveTerminalHooks: %v", err)
	}
	reloaded := LoadTerminalHooks(ctx, store)
	if !reloaded.IsWorkspaceHookEnabled("/code/alpha", "idegraph") {
		t.Fatalf("reloaded hook should be enabled")
	}
	if err := store.SetSetting(ctx, TerminalHooksSettings, json.RawMessage("null")); err != nil {
		t.Fatalf("delete setting via null failed: %v", err)
	}
	if _, ok, _ := store.Setting(ctx, TerminalHooksSettings); ok {
		t.Fatalf("setting should be deleted on null")
	}

	if err := store.RemoveProject(ctx, p1.ID); err != nil {
		t.Fatalf("RemoveProject: %v", err)
	}
	if err := store.RemoveProject(ctx, p1.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound removing missing project, got %v", err)
	}
}

func TestWorkspaceLifecycleSaveRestoreAndPrune(t *testing.T) {
	ctx := context.Background()
	store := NewMemStore()
	ws := NewWorkspace[fakeTerm]()

	liveDir := t.TempDir()
	goneDir := filepath.Join(t.TempDir(), "deleted-worktree")

	lp1, err := LoadProject(ctx, store, liveDir)
	if err != nil {
		t.Fatal(err)
	}
	lp2, err := LoadProject(ctx, store, goneDir)
	if err != nil {
		t.Fatal(err)
	}

	a := ws.Open(lp1)
	b := ws.Open(lp2)
	ta, _ := ws.Project(a).NewTerminalTab()
	tb, _ := ws.Project(b).NewTerminalTab()
	termA := newFakeTerm(liveDir, "$ make\nok\n")
	termB := newFakeTerm(goneDir, "$ ls\n")
	ws.Project(a).AttachTerminal(ta, termA, liveDir, nil)
	ws.Project(b).AttachTerminal(tb, termB, goneDir, nil)

	for _, job := range ws.SaveJobs() {
		if err := job.Run(ctx, store); err != nil {
			t.Fatalf("SaveJob.Run: %v", err)
		}
	}

	// PruneMissingProjects drops goneDir from store.
	all, err := LoadAll(ctx, store)
	if err != nil || len(all) != 2 {
		t.Fatalf("LoadAll expected 2, got %d %v", len(all), err)
	}
	kept := PruneMissingProjects(ctx, store, all)
	if len(kept) != 1 || kept[0].Info.Path != liveDir {
		t.Fatalf("PruneMissingProjects mismatch: %+v", kept)
	}

	// Restore lazily and verify live scrollback survived.
	ws2 := NewWorkspace[fakeTerm]()
	ws2.Open(kept[0])
	saved, ok := ws2.Project(a).TakeRestorable(ta)
	if !ok || saved.Scrollback != "$ make\nok\n" {
		t.Fatalf("expected restorable terminal, got %+v %v", saved, ok)
	}

	// Concurrent shutdown within budget.
	ws3 := NewWorkspace[fakeTerm]()
	ws3.Open(kept[0])
	var terms []fakeTerm
	for range 4 {
		id, _ := ws3.Project(a).NewTerminalTab()
		ft := newFakeTerm(liveDir, "")
		ft.waitDelay = 20 * time.Millisecond
		ws3.Project(a).AttachTerminal(id, ft, liveDir, nil)
		terms = append(terms, ft)
	}
	ws3.ShutdownAllAndWait(time.Second)
	for i, ft := range terms {
		if ft.begun.Load() != 1 || ft.finished.Load() != 1 {
			t.Fatalf("terminal %d did not complete graceful shutdown", i)
		}
	}
}

func TestLocalTreeProjectionAndGitDiff(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("git init smoke test on unix")
	}
	ctx := context.Background()
	dir := t.TempDir()
	if _, err := core.Command("git", "init", "-q").Dir(dir).Run(ctx); err != nil {
		t.Skipf("git unavailable: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tree, err := BuildLocalTree(ctx, dir, TreeOptions{MaxDepth: 4, MaxFiles: 100})
	if err != nil {
		t.Fatalf("BuildLocalTree: %v", err)
	}
	if tree.TotalFiles != 1 || len(tree.Entries) != 1 || !tree.Entries[0].IsDir || tree.Entries[0].Name != "src" {
		t.Fatalf("unexpected tree: %+v", tree)
	}
	if len(tree.Entries[0].Children) != 1 || tree.Entries[0].Children[0].GitStatus != core.GitUntracked {
		t.Fatalf("expected untracked main.go, got: %+v", tree.Entries[0].Children)
	}
}
