package workspace

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/kit/core"
)

func TestLayoutEnsureSessionCreatesOnceAndReuses(t *testing.T) {
	l := NewLayout()
	first := l.EnsureSession("/repo/a")
	second := l.EnsureSession("/repo/b")
	if first != second {
		t.Fatalf("EnsureSession should reuse existing session: %d != %d", first, second)
	}
	if len(l.Sessions) != 1 || l.ActiveSessionPtr().CWD() != "/repo/a" {
		t.Fatalf("unexpected session state: %+v", l.Sessions)
	}
}

func TestLayoutOpenChatSessionDeduplicatesBySessionID(t *testing.T) {
	l := NewLayout()
	t1 := "First"
	id1 := l.OpenChatSession("sid-1", "claude", "/repo", &t1)
	id2 := l.OpenChatSession("sid-2", "codex", "/repo", nil)
	if id1 == id2 || len(l.Sessions) != 2 {
		t.Fatalf("expected 2 distinct sessions, got %d/%d len=%d", id1, id2, len(l.Sessions))
	}
	again := l.OpenChatSession("sid-1", "claude", "/repo", nil)
	if again != id1 {
		t.Fatalf("re-opening sid-1 should activate existing tab %d, got %d", id1, again)
	}
	if l.ActiveSessionPtr().SessionID() != "sid-1" || l.Focus != FocusChat {
		t.Fatalf("expected sid-1 active with FocusChat, got sid=%q focus=%v", l.ActiveSessionPtr().SessionID(), l.Focus)
	}
	found, ok := l.FindChatBySessionID("sid-2")
	if !ok || found != id2 {
		t.Fatalf("FindChatBySessionID(sid-2) = (%d, %v), want (%d, true)", found, ok, id2)
	}
}

func TestLayoutSplitRatioClampingAndInvalidRejection(t *testing.T) {
	l := NewLayout()
	l.OpenChatSession("s1", "claude", "/repo", nil)
	if !l.SetSplitRatio(0.10) {
		t.Fatalf("expected SetSplitRatio(0.10) to clamp and succeed")
	}
	if l.ActiveSessionPtr().SplitRatio != MinSplitRatio {
		t.Fatalf("ratio = %v, want %v", l.ActiveSessionPtr().SplitRatio, MinSplitRatio)
	}
	if !l.SetSplitRatio(0.95) {
		t.Fatalf("expected SetSplitRatio(0.95) to clamp and succeed")
	}
	if l.ActiveSessionPtr().SplitRatio != MaxSplitRatio {
		t.Fatalf("ratio = %v, want %v", l.ActiveSessionPtr().SplitRatio, MaxSplitRatio)
	}
	// NaN and Inf must be rejected.
	if l.SetSplitRatio(float32(math.NaN())) || l.SetSplitRatio(float32(math.Inf(1))) {
		t.Fatalf("NaN/Inf split ratio must return false")
	}
	if empty := NewLayout(); empty.SetSplitRatio(0.5) {
		t.Fatalf("SetSplitRatio on empty layout must return false")
	}
}

func TestLayoutToggleFocusSwitchesBetweenChatAndCompanion(t *testing.T) {
	l := NewLayout()
	l.OpenChatSession("s1", "claude", "/repo", nil)
	// Without a visible companion, ToggleFocus stays on FocusChat.
	l.ToggleFocus()
	if l.Focus != FocusChat {
		t.Fatalf("ToggleFocus with collapsed companion must remain FocusChat, got %v", l.Focus)
	}
	l.OpenCompanion(NewTerminalPane("term-1"))
	if l.Focus != FocusCompanion {
		t.Fatalf("OpenCompanion should focus companion, got %v", l.Focus)
	}
	l.ToggleFocus()
	if l.Focus != FocusChat {
		t.Fatalf("expected FocusChat after toggle, got %v", l.Focus)
	}
	l.ToggleFocus()
	if l.Focus != FocusCompanion {
		t.Fatalf("expected FocusCompanion after second toggle, got %v", l.Focus)
	}
}

func TestLayoutCompanionCycleWrapsForwardAndBackward(t *testing.T) {
	l := NewLayout()
	l.OpenChatSession("s1", "claude", "/repo", nil)
	t1, _ := l.OpenCompanion(NewTerminalPane("t1"))
	t2, _ := l.OpenCompanion(NewTerminalPane("t2"))
	t3, _ := l.OpenCompanion(NewTerminalPane("t3"))
	if l.ActiveTab().ID != t3 {
		t.Fatalf("expected t3 active, got %d", l.ActiveTab().ID)
	}
	l.CompanionCycle(1)
	if l.ActiveTab().ID != t1 {
		t.Fatalf("forward wrap should land on t1 (%d), got %d", t1, l.ActiveTab().ID)
	}
	l.CompanionCycle(-1)
	if l.ActiveTab().ID != t3 {
		t.Fatalf("backward wrap should land on t3 (%d), got %d", t3, l.ActiveTab().ID)
	}
	l.CompanionCycle(-1)
	if l.ActiveTab().ID != t2 {
		t.Fatalf("expected t2 (%d), got %d", t2, l.ActiveTab().ID)
	}
}

func TestLayoutCollapseCompanionPreservesTabsAndFocusesChat(t *testing.T) {
	l := NewLayout()
	chatID := l.OpenChatSession("s1", "claude", "/repo", nil)
	termID, _ := l.OpenCompanion(NewTerminalPane("t1"))
	l.CollapseCompanion()
	if l.ActiveSessionPtr().IsCompanionVisible() {
		t.Fatalf("companion should be collapsed")
	}
	if l.Focus != FocusChat || l.ActiveTab().ID != chatID {
		t.Fatalf("focus should return to chat (%d), got tab=%v focus=%v", chatID, l.ActiveTab(), l.Focus)
	}
	if len(l.ActiveSessionPtr().Companions) != 1 {
		t.Fatalf("collapsed companion tab must be preserved")
	}
	// Activating the hidden companion tab re-opens the right pane.
	if !l.Activate(termID) || !l.ActiveSessionPtr().IsCompanionVisible() || l.Focus != FocusCompanion {
		t.Fatalf("Activate(termID) should re-open companion pane")
	}
}

func TestLayoutMoveCompanionTabBoundsAndReindexing(t *testing.T) {
	l := NewLayout()
	l.OpenChatSession("s1", "claude", "/repo", nil)
	t1, _ := l.OpenCompanion(NewTerminalPane("t1"))
	t2, _ := l.OpenCompanion(NewTerminalPane("t2"))
	t3, _ := l.OpenCompanion(NewTerminalPane("t3"))
	// Activate t1, then move t1 to index 2 -> ActiveCompanion follows t1.
	l.Activate(t1)
	if !l.MoveCompanionTab(t1, 2) {
		t.Fatalf("MoveCompanionTab failed")
	}
	comps := l.ActiveSessionPtr().Companions
	if comps[0].ID != t2 || comps[1].ID != t3 || comps[2].ID != t1 {
		t.Fatalf("unexpected companion order: %+v", comps)
	}
	if l.ActiveSessionPtr().ActiveCompanionTab().ID != t1 {
		t.Fatalf("active companion should track moved tab t1")
	}
	// Moving a non-companion (chat) or unknown tab returns false.
	if l.MoveCompanionTab(l.ActiveSessionPtr().Chat.ID, 0) || l.MoveCompanionTab(TabID(9999), 0) {
		t.Fatalf("moving chat or unknown tab must return false")
	}
}

func TestLayoutCloseCompanionTabUpdatesActiveAndCollapsesLast(t *testing.T) {
	l := NewLayout()
	chatID := l.OpenChatSession("s1", "claude", "/repo", nil)
	t1, _ := l.OpenCompanion(NewTerminalPane("t1"))
	t2, _ := l.OpenCompanion(NewTerminalPane("t2"))

	closed := l.CloseTab(t2)
	if len(closed) != 1 || closed[0].ID != t2 {
		t.Fatalf("expected only t2 closed, got %+v", closed)
	}
	if l.ActiveTab().ID != t1 || !l.ActiveSessionPtr().IsCompanionVisible() {
		t.Fatalf("closing t2 should keep companion open on t1")
	}

	closed2 := l.CloseTab(t1)
	if len(closed2) != 1 || closed2[0].ID != t1 {
		t.Fatalf("expected t1 closed, got %+v", closed2)
	}
	if l.ActiveSessionPtr().IsCompanionVisible() || l.Focus != FocusChat || l.ActiveTab().ID != chatID {
		t.Fatalf("closing last companion should collapse pane and focus chat")
	}
}

func TestLayoutCloseActiveSessionSelectsNeighbor(t *testing.T) {
	l := NewLayout()
	s1 := l.OpenChatSession("s1", "claude", "/r", nil)
	s2 := l.OpenChatSession("s2", "claude", "/r", nil)
	s3 := l.OpenChatSession("s3", "claude", "/r", nil)
	l.Activate(s2)
	closed := l.CloseTab(s2)
	if len(closed) != 1 || closed[0].ID != s2 {
		t.Fatalf("expected s2 closed, got %+v", closed)
	}
	if len(l.Sessions) != 2 {
		t.Fatalf("expected 2 remaining sessions, got %d", len(l.Sessions))
	}
	if activeID := l.ActiveSessionPtr().Chat.ID; activeID != s1 && activeID != s3 {
		t.Fatalf("unexpected active session after closing s2: %d", activeID)
	}
}

func TestLayoutFileAndDiffCompanionReuseByKey(t *testing.T) {
	l := NewLayout()
	l.OpenChatSession("s1", "claude", "/r", nil)
	f1, ok1 := l.OpenCompanion(NewFilePane("src/main.go"))
	f1Again, ok2 := l.OpenCompanion(NewFilePane("src/main.go"))
	if !ok1 || !ok2 || f1 != f1Again {
		t.Fatalf("opening same file twice should reuse tab: (%d,%v) vs (%d,%v)", f1, ok1, f1Again, ok2)
	}
	d1, dOK1 := l.OpenCompanion(NewDiffPane(DiffSpec{Type: DiffUnstaged}, "src/main.go", "/r"))
	d1Again, dOK2 := l.OpenCompanion(NewDiffPane(DiffSpec{Type: DiffUnstaged}, "src/main.go", "/r"))
	if !dOK1 || !dOK2 || d1 != d1Again {
		t.Fatalf("opening same diff twice should reuse tab: (%d,%v) vs (%d,%v)", d1, dOK1, d1Again, dOK2)
	}
	if len(l.ActiveSessionPtr().Companions) != 2 {
		t.Fatalf("expected exactly 2 companion tabs (file + diff), got %d", len(l.ActiveSessionPtr().Companions))
	}
}

func TestLayoutVisibleTabsAndLocateMapping(t *testing.T) {
	l := NewLayout()
	c1 := l.OpenChatSession("s1", "claude", "/r", nil)
	if vis := l.VisibleTabs(); len(vis) != 1 || vis[0].ID != c1 {
		t.Fatalf("expected 1 visible tab before companion, got %+v", vis)
	}
	t1, _ := l.OpenCompanion(NewTerminalPane("t1"))
	if vis := l.VisibleTabs(); len(vis) != 2 || vis[0].ID != c1 || vis[1].ID != t1 {
		t.Fatalf("expected [chat, companion] visible, got %+v", vis)
	}
	locChat, ok := l.Locate(c1)
	if !ok || locChat.IsCompanion || locChat.SessionIndex != 0 {
		t.Fatalf("unexpected chat Locate: %+v ok=%v", locChat, ok)
	}
	locTerm, ok := l.Locate(t1)
	if !ok || !locTerm.IsCompanion || locTerm.CompanionIndex != 0 {
		t.Fatalf("unexpected companion Locate: %+v ok=%v", locTerm, ok)
	}
	if _, ok := l.Locate(TabID(9999)); ok {
		t.Fatalf("unknown tab ID should not locate")
	}
}

func TestLayoutFromJSONRepairsCorruptIndicesAndSplitRatio(t *testing.T) {
	raw := json.RawMessage(`{
		"sessions": [{
			"chat": {"id": 5, "kind": "chat", "session_id": "s1", "runtime": "claude", "cwd": "/r"},
			"companions": [{"id": 9, "kind": "terminal", "terminal_id": "t9"}],
			"active_companion": 99,
			"companion_open": true,
			"split_ratio": 5.0
		}],
		"active_session": 42,
		"focus": "companion",
		"next_id": 1
	}`)
	restored, ok := LayoutFromJSON(raw)
	if !ok {
		t.Fatalf("LayoutFromJSON failed")
	}
	if restored.ActiveSession != 0 {
		t.Fatalf("active_session should clamp to 0, got %d", restored.ActiveSession)
	}
	sess := restored.ActiveSessionPtr()
	if sess.ActiveCompanion != 0 {
		t.Fatalf("active_companion should clamp to 0, got %d", sess.ActiveCompanion)
	}
	if sess.SplitRatio != MaxSplitRatio {
		t.Fatalf("split_ratio should clamp to %v, got %v", MaxSplitRatio, sess.SplitRatio)
	}
	if restored.NextID <= 9 {
		t.Fatalf("next_id should advance past max existing tab id 9, got %d", restored.NextID)
	}
	if _, ok := LayoutFromJSON(json.RawMessage(`{invalid`)); ok {
		t.Fatalf("corrupt JSON should return ok=false")
	}
}

func TestLayoutTerminalIDsEnumeratesAcrossAllSessions(t *testing.T) {
	l := NewLayout()
	l.OpenChatSession("s1", "claude", "/r", nil)
	l.OpenCompanion(NewTerminalPane("term-1"))
	l.OpenCompanion(NewFilePane("README.md"))
	l.OpenChatSession("s2", "codex", "/r", nil)
	l.OpenCompanion(NewTerminalPane("term-2"))

	ids := l.TerminalIDs()
	if len(ids) != 2 || ids[0] != "term-1" || ids[1] != "term-2" {
		t.Fatalf("TerminalIDs = %v, want [term-1 term-2]", ids)
	}
}

func TestHooksNormalizeIDAndWorkspaceKey(t *testing.T) {
	if got := NormalizeHookID("  IdeGraph_Hook!@# "); got != "idegraph_hook" {
		t.Fatalf("NormalizeHookID = %q, want idegraph_hook", got)
	}
	if got := NormalizeHookID("!!!"); got != "" {
		t.Fatalf("invalid-only hook id should normalize to empty, got %q", got)
	}
	if NormalizeWorkspaceKey("/tmp/proj///") != NormalizeWorkspaceKey("/tmp/proj") {
		t.Fatalf("NormalizeWorkspaceKey did not canonicalize trailing slashes")
	}
}

func TestHooksTabOverridesSetClearAndEquality(t *testing.T) {
	var o TabHookOverrides
	if !o.IsEmpty() {
		t.Fatalf("zero TabHookOverrides must be empty")
	}
	// Setting to match workspaceDefault keeps overrides empty.
	o.SetEnabled("idegraph", false, false)
	if !o.IsEmpty() {
		t.Fatalf("matching workspace default should not create override")
	}
	// Enabling when default is false adds to Enabled.
	o.SetEnabled("idegraph", false, true)
	if o.IsEmpty() {
		t.Fatalf("expected non-empty override")
	}
	// Reverting back to default clears it.
	o.SetEnabled("idegraph", false, false)
	if !o.IsEmpty() {
		t.Fatalf("reverting to workspace default must clear override")
	}
	// Disabling when default is true adds to Disabled.
	var a, b TabHookOverrides
	a.SetEnabled("custom", true, false)
	b.SetEnabled("CUSTOM", true, false)
	if !a.Equal(b) {
		t.Fatalf("normalized overrides should be equal: %+v vs %+v", a, b)
	}
}

func TestHooksWorkspaceConfigToggleAndPersistence(t *testing.T) {
	ctx := context.Background()
	store := NewMemStore()
	cfg := LoadTerminalHooks(ctx, store)
	cfg.SetWorkspaceHookEnabled("/repo/demo/", "idegraph", true)
	cfg.SetWorkspaceHookEnabled("/repo/demo", "custom_hook", true)
	if !cfg.IsWorkspaceHookEnabled("/repo/demo", "idegraph") || !cfg.IsWorkspaceHookEnabled("/repo/demo/", "custom_hook") {
		t.Fatalf("expected both hooks enabled")
	}
	cfg.SetWorkspaceHookEnabled("/repo/demo", "idegraph", false)
	if cfg.IsWorkspaceHookEnabled("/repo/demo", "idegraph") {
		t.Fatalf("idegraph should be disabled")
	}
	if err := SaveTerminalHooks(ctx, store, cfg); err != nil {
		t.Fatal(err)
	}
	reloaded := LoadTerminalHooks(ctx, store)
	if reloaded.IsWorkspaceHookEnabled("/repo/demo", "idegraph") || !reloaded.IsWorkspaceHookEnabled("/repo/demo", "custom_hook") {
		t.Fatalf("reloaded hooks mismatch: %+v", reloaded)
	}
}

func TestWorkspaceActivateIndexReorderAndCloseKillsTerminals(t *testing.T) {
	ctx := context.Background()
	store := NewMemStore()
	ws := NewWorkspace[fakeTerm]()

	lp1, _ := LoadProject(ctx, store, t.TempDir())
	lp2, _ := LoadProject(ctx, store, t.TempDir())
	lp3, _ := LoadProject(ctx, store, t.TempDir())

	id1 := ws.Open(lp1)
	id2 := ws.Open(lp2)
	id3 := ws.Open(lp3)

	if active, ok := ws.ActiveID(); !ok || active != id1 {
		t.Fatalf("first opened project should be active: %v %v", active, ok)
	}
	if got, ok := ws.ActivateIndex(2); !ok || got != id3 {
		t.Fatalf("ActivateIndex(2) = (%d, %v), want (%d, true)", got, ok, id3)
	}
	if _, ok := ws.ActivateIndex(9); ok {
		t.Fatalf("out-of-bounds ActivateIndex should return false")
	}

	order := ws.Reorder(id3, 0)
	if len(order) != 3 || order[0] != id3 || order[1] != id1 || order[2] != id2 {
		t.Fatalf("unexpected rail order after Reorder: %v", order)
	}

	tid, _ := ws.Project(id3).NewTerminalTab()
	ft := newFakeTerm(lp3.Info.Path, "$ echo hi\nhi\n")
	ws.Project(id3).AttachTerminal(tid, ft, lp3.Info.Path, nil)

	job, ok := ws.Close(id3)
	if !ok {
		t.Fatalf("Close(id3) should succeed")
	}
	if !ft.killed.Load() {
		t.Fatalf("closing project must kill live terminals")
	}
	if err := job.Run(ctx, store); err != nil {
		t.Fatalf("final SaveJob.Run failed: %v", err)
	}
	if active, ok := ws.ActiveID(); !ok || active == id3 {
		t.Fatalf("active project must move away from closed id3, got %d", active)
	}
}

func TestWorkspaceOpenDeduplicatesProjectOnRail(t *testing.T) {
	ctx := context.Background()
	store := NewMemStore()
	ws := NewWorkspace[fakeTerm]()
	lp, _ := LoadProject(ctx, store, t.TempDir())

	a := ws.Open(lp)
	b := ws.Open(lp)
	if a != b || len(ws.Projects()) != 1 {
		t.Fatalf("opening same LoadedProject twice should deduplicate: %d vs %d len=%d", a, b, len(ws.Projects()))
	}
}

func TestOpenProjectAttentionLiveCountAndDropTerminal(t *testing.T) {
	ctx := context.Background()
	store := NewMemStore()
	lp, _ := LoadProject(ctx, store, t.TempDir())
	op := OpenProjectFromLoaded[fakeTerm](lp)

	tid, _ := op.NewTerminalTab()
	ft := newFakeTerm(lp.Info.Path, "output")
	op.AttachTerminal(tid, ft, lp.Info.Path, nil)
	if op.LiveTerminals() != 1 || op.NeedsAttention() {
		t.Fatalf("expected 1 live terminal and no attention")
	}
	entry, ok := op.Terminal(tid)
	if !ok {
		t.Fatalf("expected terminal entry %s", tid)
	}
	entry.Attention = true
	if !op.NeedsAttention() {
		t.Fatalf("expected NeedsAttention true when terminal flagged")
	}
	op.DropTerminal(tid)
	if !ft.killed.Load() || op.LiveTerminals() != 0 {
		t.Fatalf("DropTerminal must kill handle and remove entry")
	}
}

func TestOpenProjectCloseTabDropsAttachedTerminal(t *testing.T) {
	ctx := context.Background()
	store := NewMemStore()
	lp, _ := LoadProject(ctx, store, t.TempDir())
	op := OpenProjectFromLoaded[fakeTerm](lp)

	tid, tabID := op.NewTerminalTab()
	ft := newFakeTerm(lp.Info.Path, "hello")
	op.AttachTerminal(tid, ft, lp.Info.Path, nil)

	closed := op.CloseTab(tabID)
	if len(closed) != 1 || closed[0].ID != tabID {
		t.Fatalf("expected closed tab %d, got %+v", tabID, closed)
	}
	if !ft.killed.Load() {
		t.Fatalf("CloseTab must kill attached terminal handle")
	}
	if _, exists := op.Terminal(tid); exists {
		t.Fatalf("terminal entry %s should be removed after CloseTab", tid)
	}
}

func TestBuildRestoreCommandWritesScrollbackFile(t *testing.T) {
	scratch := t.TempDir()
	cmd, err := BuildRestoreCommand(SavedTerminal{
		ID:         "term-restore-1",
		CWD:        scratch,
		Scrollback: "line1\nline2\n",
	}, scratch, "/bin/zsh")
	if err != nil {
		t.Fatalf("BuildRestoreCommand failed: %v", err)
	}
	if cmd == nil || cmd.Program != "/bin/sh" || cmd.CWD != scratch || len(cmd.Args) < 5 {
		t.Fatalf("unexpected RestoreCommand: %+v", cmd)
	}
	restoreFile := cmd.Args[3]
	raw, err := os.ReadFile(restoreFile)
	if err != nil || string(raw) != "line1\nline2\n" {
		t.Fatalf("scratch file mismatch: %q err=%v", string(raw), err)
	}
	// Missing CWD falls back to "/".
	cmdMissingCWD, err := BuildRestoreCommand(SavedTerminal{
		ID:         "term-restore-2",
		CWD:        filepath.Join(scratch, "does-not-exist"),
		Scrollback: "hello",
	}, scratch, "/bin/zsh")
	if err != nil || cmdMissingCWD == nil || cmdMissingCWD.CWD != "/" {
		t.Fatalf("missing CWD should fall back to '/': %+v err=%v", cmdMissingCWD, err)
	}
	// Empty scrollback returns nil command (nothing to replay).
	emptyCmd, err := BuildRestoreCommand(SavedTerminal{ID: "term-empty"}, scratch, "/bin/zsh")
	if err != nil || emptyCmd != nil {
		t.Fatalf("expected nil RestoreCommand for empty scrollback, got %+v err=%v", emptyCmd, err)
	}
}

func TestStoreTypedSettingsSaveLoadAndNullDelete(t *testing.T) {
	ctx := context.Background()
	store, err := OpenInMemoryStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	type prefs struct {
		FontSize int  `json:"fontSize"`
		Wrap     bool `json:"wrap"`
	}
	if got := LoadSetting[prefs](ctx, store, "editor.prefs"); got.FontSize != 0 || got.Wrap {
		t.Fatalf("missing setting should return zero value, got %+v", got)
	}
	if err := SaveSetting(ctx, store, "editor.prefs", prefs{FontSize: 15, Wrap: true}); err != nil {
		t.Fatal(err)
	}
	got := LoadSetting[prefs](ctx, store, "editor.prefs")
	if got.FontSize != 15 || !got.Wrap {
		t.Fatalf("loaded prefs mismatch: %+v", got)
	}
	if err := store.SetSetting(ctx, "editor.prefs", json.RawMessage("null")); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := store.Setting(ctx, "editor.prefs"); err != nil || ok {
		t.Fatalf("expected deleted setting on null, ok=%v err=%v", ok, err)
	}
}

func TestLocalTreeRespectsMaxDepthMaxFilesAndIgnore(t *testing.T) {
	dir := t.TempDir()
	for _, rel := range []string{
		"a.go",
		"ignored_dir/secret.txt",
		"sub/b.go",
		"sub/deep/c.go",
	} {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tree, err := BuildLocalTree(context.Background(), dir, TreeOptions{
		MaxDepth: 2,
		MaxFiles: 10,
		Ignore:   []string{"ignored_dir"},
	})
	if err != nil {
		t.Fatalf("BuildLocalTree: %v", err)
	}
	for _, e := range tree.Entries {
		if e.Name == "ignored_dir" {
			t.Fatalf("ignored_dir should be filtered out")
		}
	}
	if tree.TotalFiles > 2 {
		t.Fatalf("MaxDepth=2 should exclude sub/deep/c.go, got TotalFiles=%d", tree.TotalFiles)
	}
}

func TestDiffSnapshotUnstagedStagedAndCommit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("git diff test on unix")
	}
	ctx := context.Background()
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		if _, err := core.Command("git", args...).Dir(dir).Run(ctx); err != nil {
			t.Skipf("git %v unavailable/failed: %v", args, err)
		}
	}
	runGit("init", "-q")
	runGit("config", "user.email", "test@vibevalley.dev")
	runGit("config", "user.name", "VibeValley Test")

	fp := filepath.Join(dir, "hello.txt")
	if err := os.WriteFile(fp, []byte("line1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "hello.txt")
	runGit("commit", "-q", "-m", "initial")

	// Modify and stage -> DiffStaged sees change.
	if err := os.WriteFile(fp, []byte("line1\nline2-staged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "hello.txt")
	stagedDiff, err := DiffSnapshot(ctx, dir, DiffSpec{Type: DiffStaged}, "hello.txt")
	if err != nil || !strings.Contains(stagedDiff, "+line2-staged") {
		t.Fatalf("staged diff mismatch: %q err=%v", stagedDiff, err)
	}

	// Modify unstaged -> DiffUnstaged sees line3.
	if err := os.WriteFile(fp, []byte("line1\nline2-staged\nline3-unstaged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	unstagedDiff, err := DiffSnapshot(ctx, dir, DiffSpec{Type: DiffUnstaged}, "hello.txt")
	if err != nil || !strings.Contains(unstagedDiff, "+line3-unstaged") {
		t.Fatalf("unstaged diff mismatch: %q err=%v", unstagedDiff, err)
	}
}
