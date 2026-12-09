package views

import (
	"fmt"
	"path/filepath"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func buildBulkSessionEvents(prefix string, count int) []protocol.SessionEvent {
	events := make([]protocol.SessionEvent, 0, count)
	for i := 1; i <= count; i++ {
		seq := int64(i)
		ts := int64(1_700_000_000_000) + seq*1000
		switch {
		case i == count:
			events = append(events, protocol.SessionEvent{
				Seq:  seq,
				Time: ts,
				Type: protocol.SessionEventTypeRunEnd,
			})
		case i%4 == 1:
			events = append(events, protocol.SessionEvent{
				Seq:  seq,
				Time: ts,
				Type: protocol.SessionEventTypeUserMessage,
				Text: fmt.Sprintf("[%s] Turn %d: inspect architecture and optimize rendering", prefix, i),
			})
		case i%4 == 2:
			events = append(events, protocol.SessionEvent{
				Seq:    seq,
				Time:   ts,
				Type:   protocol.SessionEventTypeToolCall,
				Tool:   new("Read"),
				Action: new(protocol.ToolActionReadFile),
				Input:  new(fmt.Sprintf(`{"filePath":"internal/desktop/views/file_%d.go"}`, i)),
				Output: new("package views\nfunc helper() {}\n"),
				Ok:     new(true),
			})
		case i%4 == 3:
			events = append(events, protocol.SessionEvent{
				Seq:    seq,
				Time:   ts,
				Type:   protocol.SessionEventTypeToolCall,
				Tool:   new("Bash"),
				Action: new(protocol.ToolActionRunCommand),
				Input:  new(`{"command":"go test ./internal/desktop/views/..."}`),
				Output: new("ok vibevalley.dev/vibevalley/internal/desktop/views 0.4s"),
				Ok:     new(true),
			})
		default:
			events = append(events, protocol.SessionEvent{
				Seq:  seq,
				Time: ts,
				Type: protocol.SessionEventTypeAssistantMessage,
				Text: fmt.Sprintf("## [%s] Result %d\n\nUpdated module cleanly:\n\n```go\nfunc step%d() int { return %d }\n```", prefix, i, i, i),
			})
		}
	}
	return events
}

func TestProjectsChatFeedVirtualListBoundsOn200Events(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	st := projectsStateFor(wb)
	dir := initTempGitRepoUX(t)
	repo := buildRealProjectRepoEntry("perf-repo", dir, nil, nil)
	repo.Layout.Sessions = nil
	repo.Layout.OpenChatSession("sess-200", "antigravity", dir, new("Perf 200"))

	events := buildBulkSessionEvents("S1", 200)
	st.mu.Lock()
	st.Repos = []*projectRepoEntry{repo}
	st.ActiveRepoID = repo.ID
	st.ExpandedRepos[repo.ID] = true
	st.SessionEvents["sess-200"] = events
	st.SessionEventsLoaded["sess-200"] = true
	st.mu.Unlock()

	sh.Navigate(string(shell.RouteProjects))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	mounted := 0
	for i := 1; i <= 200; i++ {
		if _, ok := tester.Find(fmt.Sprintf("chat-user-msg-%d", i)); ok {
			mounted++
		}
		if _, ok := tester.Find(fmt.Sprintf("chat-assistant-msg-%d", i)); ok {
			mounted++
		}
	}
	if mounted == 0 || mounted >= 35 {
		t.Fatalf("expected bounded virtualized mount (1..34) for 200 events, got %d", mounted)
	}
	if untracked := tester.Untracked(); len(untracked) > 0 {
		t.Fatalf("expected zero untracked reads in Projects ChatFeed, got %v", untracked)
	}
	if staticEff := tester.StaticEffects(); len(staticEff) > 0 {
		t.Fatalf("expected zero static effects in Projects ChatFeed, got %v", staticEff)
	}
}

func TestProjectsSessionSwitchNoRedundantRebuildOrGitStorm(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	st := projectsStateFor(wb)
	dir := initTempGitRepoUX(t)
	repo := buildRealProjectRepoEntry("switch-repo", dir, nil, nil)
	repo.Layout.Sessions = nil
	repo.Layout.OpenChatSession("sess-1", "antigravity", dir, new("Session One"))
	repo.Layout.OpenChatSession("sess-2", "antigravity", dir, new("Session Two"))
	tab1, _ := repo.Layout.FindChatBySessionID("sess-1")
	tab2, _ := repo.Layout.FindChatBySessionID("sess-2")
	repo.Layout.Activate(tab1)

	ev1 := buildBulkSessionEvents("One", 200)
	ev2 := buildBulkSessionEvents("Two", 200)
	st.mu.Lock()
	st.Repos = []*projectRepoEntry{repo}
	st.ActiveRepoID = repo.ID
	st.ExpandedRepos[repo.ID] = true
	st.RightPaneOpen = true
	st.SessionEvents["sess-1"] = ev1
	st.SessionEvents["sess-2"] = ev2
	st.SessionEventsLoaded["sess-1"] = true
	st.SessionEventsLoaded["sess-2"] = true
	// Configure different RightPaneOpen values per session to verify main stage is NOT torn down.
	st.SessionUI["sess:sess-1"] = &projectSessionUIState{
		LayoutInitialized: true,
		RightPaneOpen:     true,
		ActiveRightTab:    rightTabFiles,
		RightPaneWidth:    376,
	}
	st.SessionUI["sess:sess-2"] = &projectSessionUIState{
		LayoutInitialized: true,
		RightPaneOpen:     false,
		ActiveRightTab:    rightTabFiles,
		RightPaneWidth:    376,
	}
	st.ActiveSessionUIKey = "sess:sess-1"
	st.mu.Unlock()

	sh.Navigate(string(shell.RouteProjects))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	st.mu.Lock()
	composerRefBefore := st.ux.ComposerInputRef
	st.mu.Unlock()
	if !composerRefBefore.Valid() {
		t.Fatalf("expected valid ComposerInputRef before session switch")
	}

	// 1. Switching to sess-2 (RightPaneOpen=false) must NOT tear down renderMainStage / ChatComposer.
	st.activateSession(sh, repo, tab2, "sess-2", dir, "antigravity", false)
	tester.Frame()

	st.mu.Lock()
	composerRefAfter := st.ux.ComposerInputRef
	rightOpen := st.RightPaneOpen
	diskLoading := repo.DiskLoading
	diskDirty := repo.DiskDirty
	st.mu.Unlock()

	if rightOpen {
		t.Fatalf("expected RightPaneOpen=false after switching to sess-2")
	}
	if !composerRefAfter.Valid() || composerRefAfter != composerRefBefore {
		t.Fatalf("expected renderMainStage / ChatComposer to stay mounted across RightPaneOpen toggle (before=%v after=%v)", composerRefBefore, composerRefAfter)
	}
	if diskLoading || diskDirty {
		t.Fatalf("expected switching sessions in same worktree not to schedule git disk refresh")
	}

	// 2. Delta fetch returning 0 new events must trigger 0 rev bumps.
	revBefore := st.rev.Peek()
	st.fetchSessionEventsDeltaAndWake(sh, "sess-2", 200)
	if got := st.rev.Peek(); got != revBefore {
		t.Fatalf("expected empty delta fetch to perform 0 rev bumps, got %d -> %d", revBefore, got)
	}

	// 3. resolveSessionDiffBranch matches worktree branch using pre-resolved ResolvedPath without FS syscalls.
	wtPath := filepath.Join("/private/var/tmp", "wt-feat")
	worktrees := []projectWorktreeItem{
		{Path: dir, ResolvedPath: dir, Branch: "main", Main: true},
		{Path: wtPath, ResolvedPath: wtPath, Branch: "feat/virtual-feed", Main: false},
	}
	if got := resolveSessionDiffBranch("/var/tmp/wt-feat", "main", worktrees); got != "feat/virtual-feed" {
		t.Fatalf("expected resolveSessionDiffBranch to match normalized worktree path, got %q", got)
	}
}

func TestProjectsChatFeedScrollContinuityAndTurnJump(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	st := projectsStateFor(wb)
	dir := initTempGitRepoUX(t)
	repo := buildRealProjectRepoEntry("scroll-repo", dir, nil, nil)
	repo.Layout.Sessions = nil
	repo.Layout.OpenChatSession("sess-scroll", "antigravity", dir, new("Scroll Session"))

	events := buildBulkSessionEvents("Scroll", 96)
	st.mu.Lock()
	st.Repos = []*projectRepoEntry{repo}
	st.ActiveRepoID = repo.ID
	st.ExpandedRepos[repo.ID] = true
	st.SessionEvents["sess-scroll"] = events
	st.SessionEventsLoaded["sess-scroll"] = true
	st.mu.Unlock()

	sh.Navigate(string(shell.RouteProjects))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// TurnNavigator shows up to 12 most recent turns; clicking the earliest shown turn scrolls away from end.
	turns := ExtractChatTurns(BuildChatFeedEntries(events))
	if len(turns) < 12 {
		t.Fatalf("expected >= 12 turns, got %d", len(turns))
	}
	firstShown := turns[len(turns)-12]
	if err := tester.Click(fmt.Sprintf("chat-turn-nav-%d", firstShown.Index)); err != nil {
		t.Fatalf("click TurnNavigator turn %d: %v", firstShown.Index, err)
	}
	tester.Frame()

	if _, ok := tester.Find("chat-jump-latest"); !ok {
		t.Fatalf("expected chat-jump-latest pill to appear after scrolling to earlier turn")
	}

	if err := tester.Click("chat-jump-latest"); err != nil {
		t.Fatalf("click chat-jump-latest: %v", err)
	}
	tester.Frame()

	if _, ok := tester.Find("chat-jump-latest"); ok {
		t.Fatalf("expected chat-jump-latest pill to hide after jumping back to end")
	}
}

func TestProjectsPhase2DomainIsolationAndSidebarForReuse(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	st := projectsStateFor(wb)
	dir := initTempGitRepoUX(t)
	repo := buildRealProjectRepoEntry("demo", dir, nil, nil)
	repo.Layout.Sessions = nil
	repo.Layout.OpenChatSession("sess-1", "antigravity", dir, new("Session One"))
	repo.Layout.OpenChatSession("sess-2", "antigravity", dir, new("Session Two"))
	repo.Layout.ActiveSession = 0

	st.mu.Lock()
	st.Repos = []*projectRepoEntry{repo}
	st.ActiveRepoID = repo.ID
	st.ExpandedRepos[repo.ID] = true
	st.SidebarVisible = true
	st.RightPaneOpen = true
	st.ActiveRightTab = rightTabFiles
	st.SessionEvents["sess-1"] = buildBulkSessionEvents("One", 12)
	st.SessionEvents["sess-2"] = buildBulkSessionEvents("Two", 12)
	st.SessionEventsLoaded["sess-1"] = true
	st.SessionEventsLoaded["sess-2"] = true
	st.mu.Unlock()

	sh.Navigate(string(shell.RouteProjects))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// 1. Same-repo session switch with identical RightHub state must NOT bump navRev or rightHubRev.
	navBefore := st.navRev.Peek()
	feedBefore := st.feedRev.Peek()
	compBefore := st.composerRev.Peek()
	rightBefore := st.rightHubRev.Peek()

	if err := tester.Click("project-session-demo-1"); err != nil {
		t.Fatalf("click project-session-demo-1: %v", err)
	}
	tester.Frame()

	if got := st.activeSessionSig.Peek(); got != "sess-2" {
		t.Fatalf("expected activeSessionSig=sess-2, got %q", got)
	}
	if st.feedRev.Peek() <= feedBefore {
		t.Fatalf("expected feedRev to increment on session switch (%d -> %d)", feedBefore, st.feedRev.Peek())
	}
	if st.composerRev.Peek() <= compBefore {
		t.Fatalf("expected composerRev to increment on session switch (%d -> %d)", compBefore, st.composerRev.Peek())
	}
	if st.navRev.Peek() != navBefore {
		t.Fatalf("expected navRev unchanged on same-repo switch (%d -> %d)", navBefore, st.navRev.Peek())
	}
	if st.rightHubRev.Peek() != rightBefore {
		t.Fatalf("expected rightHubRev unchanged when RightHub state is identical (%d -> %d)", rightBefore, st.rightHubRev.Peek())
	}

	// 2. Per-session derived cache reuses the exact same pointer across repeated snapshots.
	st.mu.Lock()
	d1 := st.SessionDerived["sess-2"]
	st.mu.Unlock()
	if d1 == nil {
		t.Fatalf("expected SessionDerived[sess-2] to be populated")
	}
	_ = st.snapshotSessionPane(sh)
	st.mu.Lock()
	d2 := st.SessionDerived["sess-2"]
	st.mu.Unlock()
	if d1 != d2 {
		t.Fatalf("expected SessionDerived[sess-2] pointer to be reused across snapshots")
	}

	// 3. Opening/closing sidebar session context menu updates only atomic sessionMenuOpenSig (zero domain bumps).
	navBefore, feedBefore, compBefore, rightBefore = st.navRev.Peek(), st.feedRev.Peek(), st.composerRev.Peek(), st.rightHubRev.Peek()
	if err := tester.Click("sidebar-session-more-sess-2"); err != nil {
		t.Fatalf("click sidebar-session-more-sess-2: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("sidebar-session-menu-sess-2"); !ok {
		t.Fatalf("expected sidebar-session-menu-sess-2 to open")
	}
	if st.navRev.Peek() != navBefore || st.feedRev.Peek() != feedBefore || st.composerRev.Peek() != compBefore || st.rightHubRev.Peek() != rightBefore {
		t.Fatalf("opening session menu bumped domain revs unexpectedly: nav=%d/%d feed=%d/%d comp=%d/%d right=%d/%d",
			navBefore, st.navRev.Peek(), feedBefore, st.feedRev.Peek(), compBefore, st.composerRev.Peek(), rightBefore, st.rightHubRev.Peek())
	}

	// 4. RightHub action bumps ONLY rightHubRev.
	navBefore, feedBefore, compBefore, rightBefore = st.navRev.Peek(), st.feedRev.Peek(), st.composerRev.Peek(), st.rightHubRev.Peek()
	st.switchRightHubTab(sh, rightTabChanges, false)
	tester.Frame()
	if st.rightHubRev.Peek() <= rightBefore {
		t.Fatalf("expected rightHubRev to increment on switchRightHubTab")
	}
	if st.navRev.Peek() != navBefore || st.feedRev.Peek() != feedBefore || st.composerRev.Peek() != compBefore {
		t.Fatalf("RightHub action leaked into other domains: nav=%d/%d feed=%d/%d comp=%d/%d",
			navBefore, st.navRev.Peek(), feedBefore, st.feedRev.Peek(), compBefore, st.composerRev.Peek())
	}

	// 5. Feed action bumps ONLY feedRev.
	navBefore, feedBefore, compBefore, rightBefore = st.navRev.Peek(), st.feedRev.Peek(), st.composerRev.Peek(), st.rightHubRev.Peek()
	st.toggleChatExpandedKey(sh, "tool:1")
	tester.Frame()
	if st.feedRev.Peek() <= feedBefore {
		t.Fatalf("expected feedRev to increment on toggleChatExpandedKey")
	}
	if st.navRev.Peek() != navBefore || st.composerRev.Peek() != compBefore || st.rightHubRev.Peek() != rightBefore {
		t.Fatalf("Feed action leaked into other domains: nav=%d/%d comp=%d/%d right=%d/%d",
			navBefore, st.navRev.Peek(), compBefore, st.composerRev.Peek(), rightBefore, st.rightHubRev.Peek())
	}

	// 6. Composer action bumps ONLY composerRev.
	navBefore, feedBefore, compBefore, rightBefore = st.navRev.Peek(), st.feedRev.Peek(), st.composerRev.Peek(), st.rightHubRev.Peek()
	st.mu.Lock()
	st.ModelMenuOpen = !st.ModelMenuOpen
	st.mu.Unlock()
	st.bumpDomains(sh, projDomainComposer)
	tester.Frame()
	if st.composerRev.Peek() <= compBefore {
		t.Fatalf("expected composerRev to increment on composer action")
	}
	if st.navRev.Peek() != navBefore || st.feedRev.Peek() != feedBefore || st.rightHubRev.Peek() != rightBefore {
		t.Fatalf("Composer action leaked into other domains: nav=%d/%d feed=%d/%d right=%d/%d",
			navBefore, st.navRev.Peek(), feedBefore, st.feedRev.Peek(), rightBefore, st.rightHubRev.Peek())
	}

	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if se := tester.StaticEffects(); len(se) > 0 {
		t.Fatalf("unexpected static effects: %v", se)
	}
}
