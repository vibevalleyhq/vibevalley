package projects

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestPerSessionLayoutComposerDraftIsolationAndPersistence(t *testing.T) {
	ctx := context.Background()
	memStore, err := workspace.OpenInMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open in-memory workspace store: %v", err)
	}
	defer func() { _ = memStore.Close() }()

	s, pg := newUXTestShellAndPage(t)
	pg.AttachPersistence(ctx, memStore)

	dir := initTempGitRepoUX(t)
	if err := os.WriteFile(filepath.Join(dir, "alpha.go"), []byte("package main\nvar alpha = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := BuildRepoEntry("demo", dir, nil, nil)
	repo.Layout.Sessions = nil
	repo.Layout.OpenChatSession("sess-a", "antigravity", dir, new("Alpha"))
	repo.Layout.OpenChatSession("sess-b", "antigravity", dir, new("Beta"))

	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	tabA, _ := repo.Layout.FindChatBySessionID("sess-a")
	repo.Layout.Activate(tabA)
	pg.restoreSessionUILocked(intSessionKey("sess-a"), "antigravity")

	// Configure Session A layout + composer draft.
	pg.openFileInPrimarySource(s, repo, "alpha.go")
	pg.switchRightHubTab(s, RightTabChanges, false)
	pg.activeUI().DiffMode = design.DiffSplit
	pg.RightPaneWidth.Set(460)
	pg.ChatDraft.Set("draft only for session A")
	pg.recordActiveDraftChanged(s, "draft only for session A")
	_ = pg.snapshotSessionPane(s)

	// Switch to Session B via cycleActiveRepoSession AND run snapshotSessionPane frames (regression: must NOT clobber A's draft!).
	if !pg.cycleActiveRepoSession(s, 1) {
		t.Fatalf("expected cycleActiveRepoSession to switch to sess-b")
	}
	_ = pg.snapshotSessionPane(s)

	if got := pg.ChatDraft.Peek(); got != "" {
		t.Fatalf("expected empty draft in sess-b, got %q", got)
	}
	bTab := pg.activeRightTab()
	bOpenFiles := len(pg.activeUI().OpenFiles)
	pg.setRightPaneOpen(false)
	if bTab != RightTabFiles || bOpenFiles != 0 {
		t.Fatalf("expected fresh default layout on sess-b, got tab=%q openFiles=%d", bTab, bOpenFiles)
	}
	pg.ChatDraft.Set("draft only for session B")
	pg.recordActiveDraftChanged(s, "draft only for session B")
	_ = pg.snapshotSessionPane(s)

	// Switch back to Session A -> exact layout (RightPaneOpen=true, Changes tab, DiffSplit, width=460, OpenFiles=[alpha.go]) and draft A restore!
	if !pg.cycleActiveRepoSession(s, -1) {
		t.Fatalf("expected cycleActiveRepoSession to switch back to sess-a")
	}
	_ = pg.snapshotSessionPane(s)

	if got := pg.ChatDraft.Peek(); got != "draft only for session A" {
		t.Fatalf("expected sess-a draft intact after round-trip, got %q", got)
	}
	aUI := pg.activeUI()
	aOpen, aTab, aMode, aFiles := pg.RightPaneOpen(), pg.ActiveRightTab(), aUI.DiffMode, len(aUI.OpenFiles)
	if !aOpen || aTab != RightTabChanges || aMode != design.DiffSplit || aFiles != 1 || pg.RightPaneWidth.Peek() != 460 {
		t.Fatalf("expected sess-a layout restored, got open=%v tab=%q mode=%v files=%d width=%v", aOpen, aTab, aMode, aFiles, pg.RightPaneWidth.Peek())
	}

	// Persist to state.db and restore into a brand-new Page (simulating app restart).
	if err := pg.FlushPersistedState(ctx); err != nil {
		t.Fatalf("flush persisted state: %v", err)
	}
	_, pg2 := newUXTestShellAndPage(t)
	repo2 := BuildRepoEntry("demo", dir, nil, nil)
	pg2.Repos = []*RepoEntry{repo2}
	pg2.ActiveRepoID = repo2.ID
	pg2.AttachPersistence(ctx, memStore)

	if got := pg2.ChatDraft.Peek(); got != "draft only for session A" {
		t.Fatalf("expected sess-a draft restored from state.db after restart, got %q", got)
	}
	rUI := pg2.activeUI()
	rOpen, rTab, rMode, rFiles := pg2.RightPaneOpen(), pg2.ActiveRightTab(), rUI.DiffMode, len(rUI.OpenFiles)
	if !rOpen || rTab != RightTabChanges || rMode != design.DiffSplit || rFiles != 1 || pg2.RightPaneWidth.Peek() != 460 {
		t.Fatalf("expected sess-a layout restored from state.db after restart, got open=%v tab=%q mode=%v files=%d width=%v", rOpen, rTab, rMode, rFiles, pg2.RightPaneWidth.Peek())
	}

	// Sending a prompt in Session A clears SessionUI.Draft so no ghost draft resurrects.
	pg2.sendSessionPromptRPC(s, repo2, pg2.ChatDraft.Peek())
	if got := pg2.ChatDraft.Peek(); got != "" {
		t.Fatalf("expected empty draft after sending prompt, got %q", got)
	}
	_ = pg2.cycleActiveRepoSession(s, 1)
	if got := pg2.ChatDraft.Peek(); got != "draft only for session B" {
		t.Fatalf("expected sess-b draft restored from state.db, got %q", got)
	}
	_ = pg2.cycleActiveRepoSession(s, -1)
	if got := pg2.ChatDraft.Peek(); got != "" {
		t.Fatalf("expected sent sess-a draft to remain empty on return, got %q", got)
	}
}

func TestFileToolVerbsAndCollapsedSingleColumnDiffUI(t *testing.T) {
	pg, sh, _ := newSeededProjectsHarness(t)
	sh.Locale = protocol.LocaleZh

	dir := initTempGitRepoUX(t)
	relFile := filepath.Join("gui", "components", "biz", "rich", "file_link.go")
	fullFile := filepath.Join(dir, relFile)
	if err := os.MkdirAll(filepath.Dir(fullFile), 0o755); err != nil {
		t.Fatal(err)
	}
	var baseSrc, modSrc strings.Builder
	baseSrc.WriteString("package rich\n\n")
	modSrc.WriteString("package rich\n\n")
	for i := 1; i <= 780; i++ {
		if i == 45 {
			baseSrc.WriteString("func renderOldPreview() int { return 45 }\n")
			modSrc.WriteString("func renderImageHoverCard() int { return 450 }\n")
		} else if i == 720 {
			baseSrc.WriteString("func openOldTarget() int { return 720 }\n")
			modSrc.WriteString("func openPaperLightbox() int { return 7200 }\n")
		} else {
			row := "var lineItem_" + filepath.Base(dir) + "_" + string(rune('a'+(i%26))) + "_" + time.Unix(int64(i), 0).UTC().Format("150405") + " = 1\n"
			baseSrc.WriteString(row)
			modSrc.WriteString(row)
		}
	}
	if err := os.WriteFile(fullFile, []byte(baseSrc.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	cmdAdd := exec.Command("git", "add", "-A")
	cmdAdd.Dir = dir
	if out, err := cmdAdd.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v (%s)", err, string(out))
	}
	cmdCommit := exec.Command("git", "-c", "user.name=VibeTest", "-c", "user.email=test@vibevalley.dev", "commit", "-m", "add large file_link.go")
	cmdCommit.Dir = dir
	if out, err := cmdCommit.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v (%s)", err, string(out))
	}
	if err := os.WriteFile(fullFile, []byte(modSrc.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	repo := BuildRepoEntry("vibevalley", dir, nil, nil)
	repo.Layout.Sessions = nil
	repo.Layout.OpenChatSession("sess-ui-1", "antigravity", dir, new("Antigravity"))

	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.setRightPaneOpen(true)
	pg.setActiveRightTab(RightTabChanges)
	pg.activeUI().SelectedDiffPath = filepath.ToSlash(relFile)
	pg.VerboseProcess = true
	pending := pg.syncActiveRepoSelectionLocked(sh, repo)
	pg.SessionEvents["sess-ui-1"] = []protocol.SessionEvent{
		{Seq: 1, Time: 1000, Type: protocol.SessionEventTypeUserMessage, Text: "收敛工具卡片与 Diff 预览"},
		{Seq: 2, Time: 1200, Type: protocol.SessionEventTypeToolCall, Tool: new("Read gui/components/biz/rich/file_link.go"), Input: new(`{"filePath":"gui/components/biz/rich/file_link.go","StartLine":1,"EndLine":80}`), Ok: new(true)},
		{Seq: 3, Time: 1400, Type: protocol.SessionEventTypeToolCall, Tool: new("File gui/desktop/views/image_lightbox.go"), Input: new(`{"filePath":"gui/desktop/views/image_lightbox.go","kind":"write","content":"package views\n"}`), Ok: new(true)},
		{Seq: 4, Time: 1600, Type: protocol.SessionEventTypeToolCall, Tool: new("File gui/pages/projects/chat_feed.go"), Input: new(`{"filePath":"gui/pages/projects/chat_feed.go","kind":"edit","oldText":"old","newText":"new\nline2"}`), Ok: new(true)},
		{Seq: 5, Time: 1800, Type: protocol.SessionEventTypeToolCall, Tool: new("Delete gui/desktop/views/legacy_stub.go"), Ok: new(true)},
	}
	pg.markSessionEventsLoadedLocked("sess-ui-1")
	pg.applyPendingDiffLoad(pending)

	sh.Navigate(string(state.RouteProjects))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	for _, txt := range tester.Texts() {
		if strings.HasPrefix(txt, "File gui/") {
			t.Fatalf("redundant 'File gui/...' label must not appear, got %q", txt)
		}
	}
	for _, wantVerb := range []string{"读", "写", "改", "删"} {
		if !tester.HasText(wantVerb) {
			t.Fatalf("expected verb %q in rendered tool rows, got texts=%v", wantVerb, tester.Texts())
		}
	}
	hasDiffHunk := tester.HasText("func renderImageHoverCard() int { return 450 }")
	if !hasDiffHunk {
		for _, info := range tester.AccessAll() {
			if strings.Contains(info.Value, "func renderImageHoverCard() int { return 450 }") || strings.Contains(info.Name, "func renderImageHoverCard() int { return 450 }") {
				hasDiffHunk = true
				break
			}
		}
	}
	if !hasDiffHunk {
		t.Fatalf("expected collapsed diff hunk around line 45 visible immediately without scrolling past 45 header lines")
	}
}

func TestProjectsTitleSyncAndCloseFlushAcrossRestart(t *testing.T) {
	ctx := context.Background()
	memStore, err := workspace.OpenInMemoryStore(ctx)
	if err != nil {
		t.Fatalf("OpenInMemoryStore: %v", err)
	}
	defer func() { _ = memStore.Close() }()

	dir := initTempGitRepoUX(t)
	cwdCopy := dir

	pg1, sh1, _ := newSeededProjectsHarness(t)
	pg1.AttachPersistence(ctx, memStore)

	sh1.Bridge.ApplyBundle(protocol.SliceMaskSessions, protocol.SliceBundle{
		Seq: 10,
		Sessions: protocol.SessionsSlice{
			Seq: 10,
			Sessions: []protocol.SessionView{
				{Id: "sess-1", Name: "antigravity", Runtime: "antigravity", Cwd: &cwdCopy, Phase: protocol.PhaseView{Tag: protocol.PhaseKindResting}},
				{Id: "sess-2", Name: "antigravity", Runtime: "antigravity", Cwd: &cwdCopy, Phase: protocol.PhaseView{Tag: protocol.PhaseKindResting}},
			},
		},
	})

	pg1.syncReposFromBridgeLocked(sh1)
	repo1 := pg1.activeRepoLocked()
	if repo1 == nil {
		t.Fatal("expected repo1 created from bridge sessions")
	}
	// Default active session without saved layout should be the newest session (sess-2).
	if sw := repo1.Layout.ActiveSessionPtr(); sw == nil || sw.SessionID() != "sess-2" {
		t.Fatalf("expected newest session sess-2 active by default, got %+v", sw)
	}

	// Backend updates session title in SessionsSlice -> syncReposFromBridgeLocked must refresh tab title in place.
	sh1.Bridge.ApplyBundle(protocol.SliceMaskSessions, protocol.SliceBundle{
		Seq: 11,
		Sessions: protocol.SessionsSlice{
			Seq: 11,
			Sessions: []protocol.SessionView{
				{Id: "sess-1", Name: "修复架构重排问题", Runtime: "antigravity", Cwd: &cwdCopy, Phase: protocol.PhaseView{Tag: protocol.PhaseKindResting}},
				{Id: "sess-2", Name: "继续上次聊天并更新标题", Runtime: "antigravity", Cwd: &cwdCopy, Phase: protocol.PhaseView{Tag: protocol.PhaseKindResting}},
			},
		},
	})

	pg1.syncReposFromBridgeLocked(sh1)
	var gotTitle1, gotTitle2 string
	if t1 := repo1.Layout.SessionPtr("sess-1"); t1 != nil && t1.Title != nil {
		gotTitle1 = *t1.Title
	}
	if t2 := repo1.Layout.SessionPtr("sess-2"); t2 != nil && t2.Title != nil {
		gotTitle2 = *t2.Title
	}
	if gotTitle1 != "修复架构重排问题" || gotTitle2 != "继续上次聊天并更新标题" {
		t.Fatalf("expected updated session titles, got (%q, %q)", gotTitle1, gotTitle2)
	}

	// Switch to sess-1 and close Page without manually calling FlushPersistedState -> Close() must flush.
	pg1.activateSession(sh1, repo1, "sess-1", "sess-1", dir, "antigravity", false)
	pg1.Close()

	// Restart into a new Page where bridge sessions sync BEFORE persisted state finishes loading.
	pg2, sh2, _ := newSeededProjectsHarness(t)
	sh2.Bridge.ApplyBundle(protocol.SliceMaskSessions, protocol.SliceBundle{
		Seq: 20,
		Sessions: protocol.SessionsSlice{
			Seq: 20,
			Sessions: []protocol.SessionView{
				{Id: "sess-1", Name: "修复架构重排问题", Runtime: "antigravity", Cwd: &cwdCopy, Phase: protocol.PhaseView{Tag: protocol.PhaseKindResting}},
				{Id: "sess-2", Name: "继续上次聊天并更新标题", Runtime: "antigravity", Cwd: &cwdCopy, Phase: protocol.PhaseView{Tag: protocol.PhaseKindResting}},
			},
		},
	})

	pg2.syncReposFromBridgeLocked(sh2)

	// Persisted layout arrives after initial bridge sync -> must restore active session sess-1 cleanly.
	pg2.AttachPersistence(ctx, memStore)

	pg2.syncReposFromBridgeLocked(sh2)
	repo2 := pg2.activeRepoLocked()
	var activeSID, activeTitle string
	if repo2 != nil {
		if sw := repo2.Layout.ActiveSessionPtr(); sw != nil {
			activeSID = sw.SessionID()
			if sw.Title != nil {
				activeTitle = *sw.Title
			}
		}
	}
	if activeSID != "sess-1" {
		t.Fatalf("expected restart to restore active session sess-1, got %q", activeSID)
	}
	if activeTitle != "修复架构重排问题" {
		t.Fatalf("expected restored active session title, got %q", activeTitle)
	}
}

func TestCompactToolCallVerticalCadenceAndNoTopStatusNotice(t *testing.T) {
	pg, sh, _ := newSeededProjectsHarness(t)

	dir := initTempGitRepoUX(t)
	repo := BuildRepoEntry("vibevalley", dir, nil, nil)
	repo.Layout.Sessions = nil
	repo.Layout.OpenChatSession("sess-compact-1", "antigravity", dir, new("Compact Tools"))

	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.SessionStatusNotice = "Attached: pasted-image-175338.png"
	pg.SessionEvents["sess-compact-1"] = []protocol.SessionEvent{
		{Seq: 1, Time: 1000, Type: protocol.SessionEventTypeUserMessage, Text: "检查工具行紧凑间距"},
		{Seq: 2, Time: 1100, Type: protocol.SessionEventTypeToolCall, Tool: new("Read README.md"), Input: new(`{"filePath":"README.md"}`), Ok: new(true)},
		{Seq: 3, Time: 1200, Type: protocol.SessionEventTypeToolCall, Tool: new("run_command"), Input: new(`{"command":"go test ./..."}`), Ok: new(true)},
		{Seq: 4, Time: 1300, Type: protocol.SessionEventTypeToolCall, Tool: new("Read go.mod"), Input: new(`{"filePath":"go.mod"}`), Ok: new(true)},
	}
	pg.markSessionEventsLoadedLocked("sess-compact-1")

	sh.Navigate(string(state.RouteProjects))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	if tester.HasText("Attached: pasted-image-175338.png") {
		t.Fatalf("top SessionStatusNotice strip must not render above chat feed")
	}

	r2, ok2 := tester.Find("chat-tool-2")
	r3, ok3 := tester.Find("chat-tool-3")
	r4, ok4 := tester.Find("chat-tool-4")
	if !ok2 || !ok3 || !ok4 {
		t.Fatalf("expected tool rows rendered: ok2=%v ok3=%v ok4=%v", ok2, ok3, ok4)
	}
	if pitch := r3.Y - r2.Y; pitch > 28 {
		t.Fatalf("expected compact vertical pitch between consecutive tool rows (<=28px), got %.1fpx (r2=%+v r3=%+v)", pitch, r2, r3)
	}
	if pitch := r4.Y - r3.Y; pitch > 28 {
		t.Fatalf("expected compact vertical pitch between consecutive tool rows (<=28px), got %.1fpx (r3=%+v r4=%+v)", pitch, r3, r4)
	}
}

func TestSidebarClickBottomSessionSelectsExactSessionAfterFileOpensAndReload(t *testing.T) {
	ctx := context.Background()
	memStore, err := workspace.OpenInMemoryStore(ctx)
	if err != nil {
		t.Fatalf("OpenInMemoryStore: %v", err)
	}
	defer memStore.Close()

	pg, sh, _ := newSeededProjectsHarness(t)
	pg.AttachPersistence(ctx, memStore)

	dir := initTempGitRepoUX(t)
	repo := BuildRepoEntry("vibevalley", dir, nil, nil)
	repo.Layout.Sessions = nil
	rows := []struct {
		id, rt, title string
	}{
		{"sess_claude_1", "claude", "Claude Code"},
		{"sess_claude_2", "claude", "Claude Code"},
		{"sess_agy_1", "antigravity", "UX Principles And Project Optimization"},
		{"sess_agy_2", "antigravity", "视频页面UI布局优化意见"},
		{"sess_8c68eb8a5ea7590d", "antigravity", "Terminal Font Appears Thicker"},
		{"sess_372e36ef22c657f6", "antigravity", "Issue And Notes Optimization"},
		{"sess_c0aa5b337fc4d080", "codex", "为何你写的关于一条差评有多重"},
		{"sess_5c4aee24517e1363", "codex", "从你的角度看看，咱们video 制作还有什么值得优化的地方？"},
	}
	for _, r := range rows {
		repo.Layout.OpenChatSession(r.id, r.rt, dir, new(r.title))
	}
	repo.Layout.Activate("sess_8c68eb8a5ea7590d")

	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.ExpandedRepos[repo.ID] = true
	pg.SetSidebarVisible(true)
	for _, r := range rows {
		pg.markSessionEventsLoadedLocked(r.id)
	}

	// Open files in the right hub on row #5 ("Terminal Font Appears Thicker"), flush & reload persistence.
	pg.openFileInPrimarySource(sh, repo, "README.md")
	if err := pg.FlushPersistedState(ctx); err != nil {
		t.Fatalf("FlushPersistedState: %v", err)
	}

	sh.Navigate(string(state.RouteProjects))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// Clicking bottom row #8 (index 7) must activate and highlight sess_5c4aee24517e1363, never row #5.
	if err := tester.Click("project-session-vibevalley-7"); err != nil {
		t.Fatalf("Click bottom session row 7: %v", err)
	}
	tester.Frame()

	activeSW := repo.Layout.ActiveSessionPtr()
	var gotSID string
	if activeSW != nil {
		gotSID = activeSW.SessionID()
	}

	if gotSID != "sess_5c4aee24517e1363" {
		t.Fatalf("expected active session sess_5c4aee24517e1363 after clicking row 7, got %q", gotSID)
	}
	if sel := pg.domains.ActiveSession.Peek(); sel != "sess_5c4aee24517e1363" {
		t.Fatalf("expected highlighted ActiveSession signal sess_5c4aee24517e1363, got %q", sel)
	}
}

func TestActiveUISinglePointerIdentityAcrossSessionSwitch(t *testing.T) {
	s, pg := newUXTestShellAndPage(t)
	dir := initTempGitRepoUX(t)
	repo := BuildRepoEntry("demo", dir, nil, nil)
	repo.Layout.Sessions = nil
	repo.Layout.OpenChatSession("sess-a", "antigravity", dir, new("Alpha"))
	repo.Layout.OpenChatSession("sess-b", "codex", dir, new("Beta"))

	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	repo.Layout.Activate("sess-a")
	pg.restoreSessionUILocked(intSessionKey("sess-a"), "antigravity")

	ptrA := pg.activeUI()
	if ptrA != pg.SessionUI[intSessionKey("sess-a")] {
		t.Fatalf("expected activeUI() to return canonical SessionUI[sess-a] pointer")
	}
	ptrA.DiffMode = design.DiffSplit
	ptrA.ExpandedTreeDirs["internal"] = true
	ptrA.ChatExpandedKeys["tool:1"] = true
	ptrA.TaskHudOpen = true
	ptrA.SwarmOpen = true
	ptrA.ActiveModel = "gemini-2.5-pro"

	if !pg.cycleActiveRepoSession(s, 1) {
		t.Fatalf("expected switch to sess-b")
	}
	ptrB := pg.activeUI()
	if ptrB != pg.SessionUI[intSessionKey("sess-b")] || ptrB == ptrA {
		t.Fatalf("expected distinct canonical SessionUI[sess-b] pointer")
	}
	if ptrB.DiffMode != design.DiffUnified || ptrB.ExpandedTreeDirs["internal"] || ptrB.ChatExpandedKeys["tool:1"] || ptrB.TaskHudOpen || ptrB.SwarmOpen || ptrB.ActiveModel == "gemini-2.5-pro" {
		t.Fatalf("unexpected cross-session state bleed into sess-b: %+v", ptrB)
	}

	if !pg.cycleActiveRepoSession(s, -1) {
		t.Fatalf("expected switch back to sess-a")
	}
	if got := pg.activeUI(); got != ptrA {
		t.Fatalf("expected zero-copy pointer identity on return to sess-a (want %p, got %p)", ptrA, got)
	}
	if !ptrA.ExpandedTreeDirs["internal"] || !ptrA.ChatExpandedKeys["tool:1"] || !ptrA.TaskHudOpen || !ptrA.SwarmOpen || ptrA.ActiveModel != "gemini-2.5-pro" {
		t.Fatalf("expected sess-a state preserved intact on same pointer: %+v", ptrA)
	}
}
