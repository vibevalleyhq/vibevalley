package projects

import (
	"fmt"
	"path/filepath"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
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
				Input:  new(fmt.Sprintf(`{"filePath":"gui/pages/projects/file_%d.go"}`, i)),
				Output: new("package projects\nfunc helper() {}\n"),
				Ok:     new(true),
			})
		case i%4 == 3:
			events = append(events, protocol.SessionEvent{
				Seq:    seq,
				Time:   ts,
				Type:   protocol.SessionEventTypeToolCall,
				Tool:   new("Bash"),
				Action: new(protocol.ToolActionRunCommand),
				Input:  new(`{"command":"go test ./gui/pages/projects/..."}`),
				Output: new("ok vibevalley.dev/vibevalley/gui/pages/projects 0.4s"),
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
	pg, sh, _ := newSeededProjectsHarness(t)
	dir := initTempGitRepoUX(t)
	repo := BuildRepoEntry("perf-repo", dir, nil, nil)
	repo.Layout.Sessions = nil
	repo.Layout.OpenChatSession("sess-200", "antigravity", dir, new("Perf 200"))

	events := buildBulkSessionEvents("S1", 200)
	pg.mu.Lock()
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.ExpandedRepos[repo.ID] = true
	pg.SessionEvents["sess-200"] = events
	pg.SessionEventsLoaded["sess-200"] = true
	pg.mu.Unlock()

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
	pg, sh, _ := newSeededProjectsHarness(t)
	dir := initTempGitRepoUX(t)
	repo := BuildRepoEntry("switch-repo", dir, nil, nil)
	repo.Layout.Sessions = nil
	repo.Layout.OpenChatSession("sess-1", "antigravity", dir, new("Session One"))
	repo.Layout.OpenChatSession("sess-2", "antigravity", dir, new("Session Two"))
	tab1, _ := repo.Layout.FindChatBySessionID("sess-1")
	tab2, _ := repo.Layout.FindChatBySessionID("sess-2")
	repo.Layout.Activate(tab1)

	ev1 := buildBulkSessionEvents("One", 200)
	ev2 := buildBulkSessionEvents("Two", 200)
	pg.mu.Lock()
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.ExpandedRepos[repo.ID] = true
	pg.RightPaneOpen = true
	pg.SessionEvents["sess-1"] = ev1
	pg.SessionEvents["sess-2"] = ev2
	pg.SessionEventsLoaded["sess-1"] = true
	pg.SessionEventsLoaded["sess-2"] = true
	// Configure different RightPaneOpen values per session to verify main stage is NOT torn down.
	pg.SessionUI[SessionKey("sess-1")] = &SessionUIState{
		LayoutInitialized: true,
		RightPaneOpen:     true,
		ActiveRightTab:    RightTabFiles,
		RightPaneWidth:    376,
	}
	pg.SessionUI[SessionKey("sess-2")] = &SessionUIState{
		LayoutInitialized: true,
		RightPaneOpen:     false,
		ActiveRightTab:    RightTabFiles,
		RightPaneWidth:    376,
	}
	pg.ActiveSessionUIKey = SessionKey("sess-1")
	pg.mu.Unlock()

	sh.Navigate(string(shell.RouteProjects))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	pg.mu.Lock()
	composerRefBefore := pg.ux.ComposerInputRef
	pg.mu.Unlock()
	if !composerRefBefore.Valid() {
		t.Fatalf("expected valid ComposerInputRef before session switch")
	}

	// 1. Switching to sess-2 (RightPaneOpen=false) must NOT tear down renderMainStage / ChatComposer.
	pg.activateSession(sh, repo, tab2, "sess-2", dir, "antigravity", false)
	tester.Frame()

	pg.mu.Lock()
	composerRefAfter := pg.ux.ComposerInputRef
	rightOpen := pg.RightPaneOpen
	gitLoaded := repo.GitLoaded
	pg.mu.Unlock()

	if rightOpen {
		t.Fatalf("expected RightPaneOpen=false after switching to sess-2")
	}
	if !composerRefAfter.Valid() || composerRefAfter != composerRefBefore {
		t.Fatalf("expected renderMainStage / ChatComposer to stay mounted across RightPaneOpen toggle (before=%v after=%v)", composerRefBefore, composerRefAfter)
	}
	if !gitLoaded || pg.FocusedRepoDir() == "" {
		t.Fatalf("expected switching sessions in same worktree to keep shared repo snapshot loaded (gitLoaded=%v focused=%q)", gitLoaded, pg.FocusedRepoDir())
	}

	// 2. Delta fetch returning 0 new events must trigger 0 rev bumps.
	revBefore := pg.rev.Peek()
	pg.fetchSessionEventsDeltaAndWake(sh, "sess-2", 200)
	if got := pg.rev.Peek(); got != revBefore {
		t.Fatalf("expected empty delta fetch to perform 0 rev bumps, got %d -> %d", revBefore, got)
	}

	// 3. resolveSessionDiffBranch matches worktree branch using pre-resolved ResolvedPath without FS syscalls.
	wtPath := filepath.Join("/private/var/tmp", "wt-feat")
	worktrees := []WorktreeItem{
		{Path: dir, ResolvedPath: dir, Branch: "main", Main: true},
		{Path: wtPath, ResolvedPath: wtPath, Branch: "feat/virtual-feed", Main: false},
	}
	if got := resolveSessionDiffBranch("/var/tmp/wt-feat", "main", worktrees); got != "feat/virtual-feed" {
		t.Fatalf("expected resolveSessionDiffBranch to match normalized worktree path, got %q", got)
	}
}

func TestProjectsChatFeedScrollContinuityAndTurnJump(t *testing.T) {
	pg, sh, _ := newSeededProjectsHarness(t)
	dir := initTempGitRepoUX(t)
	repo := BuildRepoEntry("scroll-repo", dir, nil, nil)
	repo.Layout.Sessions = nil
	repo.Layout.OpenChatSession("sess-scroll", "antigravity", dir, new("Scroll Session"))

	events := buildBulkSessionEvents("Scroll", 96)
	pg.mu.Lock()
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.ExpandedRepos[repo.ID] = true
	pg.SessionEvents["sess-scroll"] = events
	pg.SessionEventsLoaded["sess-scroll"] = true
	pg.mu.Unlock()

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
	pg, sh, _ := newSeededProjectsHarness(t)
	dir := initTempGitRepoUX(t)
	repo := BuildRepoEntry("demo", dir, nil, nil)
	repo.Layout.Sessions = nil
	repo.Layout.OpenChatSession("sess-1", "antigravity", dir, new("Session One"))
	repo.Layout.OpenChatSession("sess-2", "antigravity", dir, new("Session Two"))
	repo.Layout.ActiveSession = 0

	pg.mu.Lock()
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.ExpandedRepos[repo.ID] = true
	pg.SidebarVisible = true
	pg.RightPaneOpen = false
	pg.ActiveRightTab = RightTabFiles
	pg.SessionEvents["sess-1"] = buildBulkSessionEvents("One", 12)
	pg.SessionEvents["sess-2"] = buildBulkSessionEvents("Two", 12)
	pg.SessionEventsLoaded["sess-1"] = true
	pg.SessionEventsLoaded["sess-2"] = true
	pg.mu.Unlock()

	sh.Navigate(string(shell.RouteProjects))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	dom := pg.domains

	// 1. Same-repo session switch with identical RightHub state must NOT bump NavRev or RightHubRev.
	navBefore := dom.NavRev.Peek()
	feedBefore := dom.FeedRev.Peek()
	compBefore := dom.ComposerRev.Peek()
	rightBefore := dom.RightHubRev.Peek()

	if err := tester.Click("project-session-demo-1"); err != nil {
		t.Fatalf("click project-session-demo-1: %v", err)
	}
	tester.Frame()

	if got := dom.ActiveSession.Peek(); got != "sess-2" {
		t.Fatalf("expected ActiveSession=sess-2, got %q", got)
	}
	if dom.FeedRev.Peek() <= feedBefore {
		t.Fatalf("expected FeedRev to increment on session switch (%d -> %d)", feedBefore, dom.FeedRev.Peek())
	}
	if dom.ComposerRev.Peek() <= compBefore {
		t.Fatalf("expected ComposerRev to increment on session switch (%d -> %d)", compBefore, dom.ComposerRev.Peek())
	}
	if dom.NavRev.Peek() != navBefore {
		t.Fatalf("expected NavRev unchanged on same-repo switch (%d -> %d)", navBefore, dom.NavRev.Peek())
	}
	if dom.RightHubRev.Peek() != rightBefore {
		t.Fatalf("expected RightHubRev unchanged when RightHub state is identical (%d -> %d)", rightBefore, dom.RightHubRev.Peek())
	}

	// 2. Per-session derived cache reuses the exact same pointer across repeated snapshots.
	pg.mu.Lock()
	d1 := pg.SessionDerived["sess-2"]
	pg.mu.Unlock()
	if d1 == nil {
		t.Fatalf("expected SessionDerived[sess-2] to be populated")
	}
	_ = pg.snapshotSessionPane(sh)
	pg.mu.Lock()
	d2 := pg.SessionDerived["sess-2"]
	pg.mu.Unlock()
	if d1 != d2 {
		t.Fatalf("expected SessionDerived[sess-2] pointer to be reused across snapshots")
	}

	// 3. Opening/closing sidebar session context menu updates only atomic SessionMenuOpen (zero domain bumps).
	navBefore, feedBefore, compBefore, rightBefore = dom.NavRev.Peek(), dom.FeedRev.Peek(), dom.ComposerRev.Peek(), dom.RightHubRev.Peek()
	if err := tester.Click("sidebar-session-more-sess-2"); err != nil {
		t.Fatalf("click sidebar-session-more-sess-2: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("sidebar-session-menu-sess-2"); !ok {
		t.Fatalf("expected sidebar-session-menu-sess-2 to open")
	}
	if dom.NavRev.Peek() != navBefore || dom.FeedRev.Peek() != feedBefore || dom.ComposerRev.Peek() != compBefore || dom.RightHubRev.Peek() != rightBefore {
		t.Fatalf("opening session menu bumped domain revs unexpectedly: nav=%d/%d feed=%d/%d comp=%d/%d right=%d/%d",
			navBefore, dom.NavRev.Peek(), feedBefore, dom.FeedRev.Peek(), compBefore, dom.ComposerRev.Peek(), rightBefore, dom.RightHubRev.Peek())
	}

	// 4. RightHub action bumps ONLY RightHubRev.
	navBefore, feedBefore, compBefore, rightBefore = dom.NavRev.Peek(), dom.FeedRev.Peek(), dom.ComposerRev.Peek(), dom.RightHubRev.Peek()
	pg.switchRightHubTab(sh, RightTabChanges, false)
	tester.Frame()
	if dom.RightHubRev.Peek() <= rightBefore {
		t.Fatalf("expected RightHubRev to increment on switchRightHubTab")
	}
	if dom.NavRev.Peek() != navBefore || dom.FeedRev.Peek() != feedBefore || dom.ComposerRev.Peek() != compBefore {
		t.Fatalf("RightHub action leaked into other domains: nav=%d/%d feed=%d/%d comp=%d/%d",
			navBefore, dom.NavRev.Peek(), feedBefore, dom.FeedRev.Peek(), compBefore, dom.ComposerRev.Peek())
	}

	// 5. Feed action bumps ONLY FeedRev.
	navBefore, feedBefore, compBefore, rightBefore = dom.NavRev.Peek(), dom.FeedRev.Peek(), dom.ComposerRev.Peek(), dom.RightHubRev.Peek()
	pg.toggleChatExpandedKey(sh, "tool:1")
	tester.Frame()
	if dom.FeedRev.Peek() <= feedBefore {
		t.Fatalf("expected FeedRev to increment on toggleChatExpandedKey")
	}
	if dom.NavRev.Peek() != navBefore || dom.ComposerRev.Peek() != compBefore || dom.RightHubRev.Peek() != rightBefore {
		t.Fatalf("Feed action leaked into other domains: nav=%d/%d comp=%d/%d right=%d/%d",
			navBefore, dom.NavRev.Peek(), compBefore, dom.ComposerRev.Peek(), rightBefore, dom.RightHubRev.Peek())
	}

	// 6. Composer action bumps ONLY ComposerRev.
	navBefore, feedBefore, compBefore, rightBefore = dom.NavRev.Peek(), dom.FeedRev.Peek(), dom.ComposerRev.Peek(), dom.RightHubRev.Peek()
	pg.ModelMenuSig.Set(!pg.ModelMenuSig.Peek())
	pg.bumpDomains(sh, DomainComposer)
	tester.Frame()
	if dom.ComposerRev.Peek() <= compBefore {
		t.Fatalf("expected ComposerRev to increment on composer action")
	}
	if dom.NavRev.Peek() != navBefore || dom.FeedRev.Peek() != feedBefore || dom.RightHubRev.Peek() != rightBefore {
		t.Fatalf("Composer action leaked into other domains: nav=%d/%d feed=%d/%d right=%d/%d",
			navBefore, dom.NavRev.Peek(), feedBefore, dom.FeedRev.Peek(), rightBefore, dom.RightHubRev.Peek())
	}

	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if se := tester.StaticEffects(); len(se) > 0 {
		t.Fatalf("unexpected static effects: %v", se)
	}
}
