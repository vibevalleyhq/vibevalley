package desktop

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/host/platform"
	pagesprojects "vibevalley.dev/vibevalley/gui/pages/projects"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestWave5ScrollRetentionOnBoardKanbanSliceTick(t *testing.T) {
	issues := make([]protocol.Issue, 0, 28)
	repo := "vibevalley"
	for i := 1; i <= 28; i++ {
		iss := protocol.NewIssue(protocol.IssueId(fmt.Sprintf("iss-scroll-%d", i)), int64(i), fmt.Sprintf("Scrollable Kanban Issue #%d", i), 1_700_000_000_000+int64(i)*1000)
		iss.Status = protocol.IssueStatusTodo
		iss.Repo = &repo
		issues = append(issues, iss)
	}
	stub := &stubInProc{
		bundle: protocol.SliceBundle{
			Seq:   1,
			Board: protocol.BoardSlice{Seq: 1, Issues: issues},
		},
	}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh := shell.NewShell(b, platform.NewHost(), true)
	wb := NewWorkbench()
	wb.Bind(sh)
	sh.Navigate(string(shell.RouteBoard))

	tester := myui.NewTester(sh.View, 1280, 600)
	defer tester.Close()
	tester.Frame()

	colRect, ok := tester.Find("board-col-todo")
	if !ok {
		t.Fatalf("expected board-col-todo column to render")
	}
	scrollPt := myui.Point{X: colRect.X + colRect.W/2, Y: colRect.Y + colRect.H/2}
	for range 5 {
		tester.Scroll(scrollPt, 0, 160)
		tester.Frame()
	}

	laneState := sh.ScrollState("board:lane:todo")
	beforeY := laneState.Y()
	if beforeY <= 0 {
		t.Fatalf("expected todo kanban lane scrollY > 0 after scrolling down, got %v", beforeY)
	}

	// Simulate reactive slice tick + shell bump; scroll position MUST NOT snap back to 0.
	sh.BoardSeq.Set(sh.BoardSeq.Peek() + 1)
	sh.MarkDirty()
	tester.Frame()

	afterY := laneState.Y()
	if afterY <= 0 {
		t.Fatalf("kanban lane scroll snapped back to 0 after slice tick (before=%v, after=%v)", beforeY, afterY)
	}
}

func TestWave5ScrollRetentionOnInboxRouteSliceTick(t *testing.T) {
	items := make([]protocol.InboxItem, 0, 30)
	for i := 1; i <= 30; i++ {
		items = append(items, protocol.InboxItem{
			Id:     fmt.Sprintf("inb-scroll-%d", i),
			Kind:   protocol.InboxKindMention,
			From:   protocol.InboxFrom{Kind: protocol.InboxFromKindSession},
			Who:    "Laozhou",
			Text:   fmt.Sprintf("Attention item #%d requiring review", i),
			At:     1_700_000_000_000 + int64(i)*1000,
			Target: protocol.NewInboxTargetChat("general"),
			Words: protocol.InboxWords{
				Label: "Mention",
				Title: fmt.Sprintf("Attention item #%d requiring review", i),
				Body:  "Long enough summary to make the inbox list scroll well past one viewport.",
			},
		})
	}
	stub := &stubInProc{
		bundle: protocol.SliceBundle{
			Seq:   1,
			Inbox: protocol.InboxSlice{Seq: 1, Items: items, Call: protocol.CallStateIdle},
		},
	}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh := shell.NewShell(b, platform.NewHost(), true)
	wb := NewWorkbench()
	wb.Bind(sh)
	sh.Navigate(string(shell.RouteInbox))

	tester := myui.NewTester(sh.View, 1280, 500)
	defer tester.Close()
	tester.Frame()

	viewRect, ok := tester.Find("inbox-view")
	if !ok {
		t.Fatalf("expected inbox-view to render")
	}
	scrollPt := myui.Point{X: viewRect.X + viewRect.W/2, Y: viewRect.Y + viewRect.H/2}
	for range 5 {
		tester.Scroll(scrollPt, 0, 160)
		tester.Frame()
	}

	inboxScroll := sh.ScrollState("inbox:main")
	beforeY := inboxScroll.Y()
	if beforeY <= 0 {
		t.Fatalf("expected inbox scrollY > 0 after scrolling down, got %v", beforeY)
	}

	// Simulate reactive slice tick + shell bump; ScrollView outside Dynamic must keep scrollY > 0.
	sh.InboxSeq.Set(sh.InboxSeq.Peek() + 1)
	sh.MarkDirty()
	tester.Frame()

	afterY := inboxScroll.Y()
	if afterY <= 0 {
		t.Fatalf("inbox scroll snapped back to 0 after slice tick (before=%v, after=%v)", beforeY, afterY)
	}
}

func TestWave5QueuedComposerCopyRemovedAndTruncated(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	st := wb.Projects
	longPrompt := strings.Repeat("QueuedFollowUpPromptSegment_", 5) // 140 chars
	st.WithLock(func() {
		st.Repos = []*pagesprojects.RepoEntry{{ID: "repo-1", Name: "vibevalley", Path: "/tmp/vibevalley", Branch: "main"}}
		st.ActiveRepoID = "repo-1"
		st.SetActiveQueuedPromptsLocked([]chat.QueuedPrompt{
			{ID: "q-1", Text: longPrompt},
			{ID: "q-2", Text: "Second compact follow-up"},
		})
	})

	const boxW float32 = 360
	tester := myui.NewTester(func() {
		p := sh.Env.Palette
		myui.Column().
			Label("composer-host").
			Style(style.Width(boxW), style.Height(420), style.Padding(8), style.Background(p.Page)).
			Children(func() {
				st.RenderChatComposer(p, sh)
			})
	}, 420, 460)
	defer tester.Close()
	tester.Frame()

	// Redundant queued header & work hint copy MUST be absent.
	forbidden := []string{
		"sends when current turn finishes",
		"待发送队列",
		"Enter 排队发送",
		"Enter Queue",
	}
	for _, bad := range forbidden {
		if tester.HasText(bad) {
			t.Fatalf("expected redundant queued copy %q to be removed, found in texts: %v", bad, tester.Texts())
		}
	}

	// Queued strip & remove buttons must exist and remain within container bounds.
	hostRect, ok := tester.Find("composer-host")
	if !ok {
		t.Fatalf("expected composer-host")
	}
	stripRect, ok := tester.Find("chat-queued-prompts")
	if !ok {
		t.Fatalf("expected chat-queued-prompts strip")
	}
	if stripRect.X+stripRect.W > hostRect.X+hostRect.W+1 {
		t.Fatalf("chat-queued-prompts overflowed host: strip=[%.1f..%.1f] host=[%.1f..%.1f]",
			stripRect.X, stripRect.X+stripRect.W, hostRect.X, hostRect.X+hostRect.W)
	}
	for _, btn := range []string{"chat-queue-remove-0", "chat-queue-remove-1"} {
		btnRect, found := tester.Find(btn)
		if !found {
			t.Fatalf("expected %s button", btn)
		}
		if btnRect.X+btnRect.W > hostRect.X+hostRect.W+1 {
			t.Fatalf("%s overflowed host: btn=[%.1f..%.1f] host=[%.1f..%.1f]",
				btn, btnRect.X, btnRect.X+btnRect.W, hostRect.X, hostRect.X+hostRect.W)
		}
	}
}

func TestWave5Long120CharTitlesZeroOverflow(t *testing.T) {
	longTitle := strings.Repeat("SuperLongUnbrokenTitleSegmentForEllipsisTest", 3) // 132 chars
	longRepo := strings.Repeat("very-long-repository-name-segment-", 4)            // 136 chars

	// 1. Board Kanban card with 120+ char title and repo name stays within its column bounds.
	iss := protocol.NewIssue("iss-long-1", 77, longTitle, 1_700_000_000_000)
	iss.Status = protocol.IssueStatusTodo
	iss.Repo = &longRepo
	stub := &stubInProc{
		bundle: protocol.SliceBundle{
			Seq:   1,
			Board: protocol.BoardSlice{Seq: 1, Issues: []protocol.Issue{iss}},
		},
	}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh := shell.NewShell(b, platform.NewHost(), true)
	wb := NewWorkbench()
	wb.Bind(sh)
	sh.Navigate(string(shell.RouteBoard))

	boardTester := myui.NewTester(sh.View, 1280, 800)
	defer boardTester.Close()
	boardTester.Frame()

	colRect, ok := boardTester.Find("board-col-todo")
	if !ok {
		t.Fatalf("expected board-col-todo")
	}
	cardRect, ok := boardTester.Find(fmt.Sprintf("#77 %s", longTitle))
	if !ok {
		t.Fatalf("expected long-title issue card in todo lane")
	}
	if cardRect.X+cardRect.W > colRect.X+colRect.W+1 {
		t.Fatalf("120-char board card overflowed kanban column: card=[%.1f..%.1f] col=[%.1f..%.1f]",
			cardRect.X, cardRect.X+cardRect.W, colRect.X, colRect.X+colRect.W)
	}

	// 2. Projects sidebar with 120+ char repo name stays within the 256px sidebar bounds.
	pSt := wb.Projects
	pSt.WithLock(func() {
		pSt.Repos = []*pagesprojects.RepoEntry{
			{
				ID:     "repo-long",
				Name:   longRepo,
				Path:   "/workspace/" + longRepo,
				Branch: "main",
			},
		}
		pSt.ActiveRepoID = "repo-long"
	})
	projTester := myui.NewTester(func() {
		p := sh.Env.Palette
		pSt.RenderSidebar(p, sh, func() *pagesprojects.RepoEntry { return pSt.Repos[0] })
	}, 400, 600)
	defer projTester.Close()
	projTester.Frame()

	sbRect, ok := projTester.Find("projects-sidebar")
	if !ok {
		t.Fatalf("expected projects-sidebar")
	}
	rowRect, ok := projTester.Find("workspace-repo-" + longRepo)
	if !ok {
		t.Fatalf("expected workspace-repo row for 120-char repo")
	}
	if rowRect.X+rowRect.W > sbRect.X+sbRect.W+1 {
		t.Fatalf("120-char repo row overflowed projects-sidebar: row=[%.1f..%.1f] sidebar=[%.1f..%.1f]",
			rowRect.X, rowRect.X+rowRect.W, sbRect.X, sbRect.X+sbRect.W)
	}
}

func TestWave5ProjectsRightHubDividerDragResizesTerminalPane(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	st := wb.Projects
	st.WithLock(func() {
		st.Repos = []*pagesprojects.RepoEntry{
			{
				ID:     "repo-split-test",
				Name:   "vibevalley",
				Path:   "/tmp/vibevalley",
				Branch: "main",
			},
		}
		st.ActiveRepoID = "repo-split-test"
		st.SidebarVisible = true
		st.RightPaneOpen = true
		st.ActiveRightTab = pagesprojects.RightTabFiles
	})
	sh.Navigate(string(shell.RouteProjects))

	tester := myui.NewTester(sh.View, 1440, 800)
	defer tester.Close()
	tester.Frame()

	stageRect, ok := tester.Find("projects-main-stage")
	if !ok {
		t.Fatalf("expected projects-main-stage")
	}
	paneRect, ok := tester.Find("projects-companion-pane")
	if !ok {
		t.Fatalf("expected projects-companion-pane")
	}
	if paneRect.W < 340 || paneRect.W > 410 {
		t.Fatalf("expected initial projects-companion-pane width ~376, got %.1f", paneRect.W)
	}

	// Drag the projects-right-split divider 180 DIPs to the left to widen the right hub / terminal pane.
	divX := (stageRect.X + stageRect.W + paneRect.X) / 2
	divY := paneRect.Y + paneRect.H/2
	tester.Drag(myui.Point{X: divX, Y: divY}, myui.Point{X: divX - 180, Y: divY})
	tester.Frame()

	wideStage, ok := tester.Find("projects-main-stage")
	if !ok {
		t.Fatalf("expected projects-main-stage after drag")
	}
	widePane, ok := tester.Find("projects-companion-pane")
	if !ok {
		t.Fatalf("expected projects-companion-pane after drag")
	}
	if widePane.W <= 500 {
		t.Fatalf("expected dragging projects-right-split divider left to widen pane > 500 DIPs, got %.1f (signal=%.1f)",
			widePane.W, st.RightPaneWidth.Peek())
	}

	// Double-click the divider at its new position to reset back to ~376 DIPs.
	newDivX := (wideStage.X + wideStage.W + widePane.X) / 2
	tester.ClickCount(myui.Point{X: newDivX, Y: divY}, 2)
	tester.Frame()

	resetPane, ok := tester.Find("projects-companion-pane")
	if !ok {
		t.Fatalf("expected projects-companion-pane after double-click reset")
	}
	if resetPane.W < 340 || resetPane.W > 410 {
		t.Fatalf("expected double-click on divider to reset projects-companion-pane to ~376 DIPs, got %.1f (signal=%.1f)",
			resetPane.W, st.RightPaneWidth.Peek())
	}
}

func TestPaperDesignSystemAdoptionInViews(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	st := wb.Projects
	longPath := "/Users/developer/workspace/organization/monorepo/services/payments/internal/ledger/v2/reconciler"
	st.WithLock(func() {
		st.Repos = []*pagesprojects.RepoEntry{
			{
				ID:             "repo-paper",
				Name:           "payments-reconciler-service",
				Path:           longPath,
				ActiveWorktree: longPath,
				Branch:         "main",
			},
		}
		st.ActiveRepoID = "repo-paper"
		st.SidebarVisible = true
		st.RightPaneOpen = true
		st.ActiveRightTab = pagesprojects.RightTabFiles
	})
	sh.Navigate(string(shell.RouteProjects))

	tester := myui.NewTester(sh.View, 1440, 800)
	defer tester.Close()
	tester.Frame()

	// 1. Sidebar displays the concise project name (full path/branch live in hover tooltip).
	if !tester.HasText("payments-reconciler-service") {
		t.Fatalf("expected sidebar to render project name, texts=%v", tester.Texts())
	}

	// 2. components.Tabs in projects-companion-tabbar switches tabs cleanly, and Git sub-bar switches to commits.
	if err := tester.Click("right-tab-changes"); err != nil {
		t.Fatalf("click right-tab-changes: %v", err)
	}
	tester.Frame()
	if err := tester.Click("right-tab-commits"); err != nil {
		t.Fatalf("click right-tab-commits: %v", err)
	}
	tester.Frame()
	var gotTab pagesprojects.RightHubTab
	st.WithLock(func() {
		gotTab = st.ActiveRightTab
	})
	if gotTab != pagesprojects.RightTabCommits {
		t.Fatalf("expected ActiveRightTab=%q after clicking Git sub-bar commits, got %q", pagesprojects.RightTabCommits, gotTab)
	}

	// 3. components.EllipsisText keeps 120-char channel titles bounded inside channel-sidebar.
	longChTitle := strings.Repeat("LongEngineeringChannelName", 5) // 130 chars
	if col := sh.Bridge.Collab(); col != nil && col.Chat != nil && len(col.Chat.Channels) > 0 {
		col.Chat.Channels[0].Title = longChTitle
	}
	sh.Navigate(string(shell.RouteChannels))
	tester.Frame()

	sbRect, ok := tester.Find("channel-sidebar")
	if !ok {
		t.Fatalf("expected channel-sidebar")
	}
	itemRect, ok := tester.Find("channel-item-general")
	if !ok {
		t.Fatalf("expected channel-item-general")
	}
	if itemRect.X+itemRect.W > sbRect.X+sbRect.W+1 {
		t.Fatalf("130-char channel row overflowed channel-sidebar: item=[%.1f..%.1f] sidebar=[%.1f..%.1f]",
			itemRect.X, itemRect.X+itemRect.W, sbRect.X, sbRect.X+sbRect.W)
	}
}
