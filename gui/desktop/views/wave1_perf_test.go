package views

import (
	"fmt"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

func TestVV010FineGrainedSliceAndViewBumpIsolation(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(shell.RouteProjects))
	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	revBefore := sh.Rev.Get()
	chromeBefore := sh.ChromeRev.Get()
	projState := projectsStateFor(wb)
	projRevBefore := projState.rev.Get()

	// Advance ONLY Farm slice -> must not trigger shell Rev, ChromeRev, or /projects rev.
	stub.mu.Lock()
	stub.bundle.Farm.Seq++
	stub.mu.Unlock()
	sh.BumpSlice(protocol.SliceMaskFarm)
	tester.Frame()

	if sh.Rev.Get() != revBefore {
		t.Fatalf("expected Farm slice update not to bump Shell.Rev (%d -> %d)", revBefore, sh.Rev.Get())
	}
	if sh.ChromeRev.Get() != chromeBefore {
		t.Fatalf("expected Farm slice update not to bump Shell.ChromeRev (%d -> %d)", chromeBefore, sh.ChromeRev.Get())
	}
	if projState.rev.Get() != projRevBefore {
		t.Fatalf("expected Farm slice update not to bump projectsViewState.rev")
	}

	// Switch to /notes and bump doc locally -> Shell.Rev and Shell.ChromeRev must stay unchanged.
	sh.Navigate(string(shell.RouteNotes))
	tester.Frame()
	revBefore = sh.Rev.Get()
	chromeBefore = sh.ChromeRev.Get()
	notesSt := notesStateFor(wb)
	notesSt.bumpDoc(sh)
	tester.Frame()

	if sh.Rev.Get() != revBefore || sh.ChromeRev.Get() != chromeBefore {
		t.Fatalf("expected notes local bumpDoc not to bump Shell.Rev/ChromeRev")
	}
}

func TestVV015ViewportWindowAnd500ItemBoundedMount(t *testing.T) {
	// 1. Unit check ComputeViewportWindow bounds on 500 items.
	topWin := widgets.ComputeViewportWindow(500, 0, 720, 72, 6, false)
	if count := topWin.End - topWin.Start; count <= 0 || count >= 40 {
		t.Fatalf("expected bounded top window (<40 items), got [%d,%d) = %d", topWin.Start, topWin.End, count)
	}
	if topWin.TopSpacerPx != 0 || topWin.BottomSpacerPx <= 0 {
		t.Fatalf("unexpected top window spacers: top=%v bottom=%v", topWin.TopSpacerPx, topWin.BottomSpacerPx)
	}

	botWin := widgets.ComputeViewportWindow(500, 0, 720, 72, 6, true)
	if count := botWin.End - botWin.Start; count <= 0 || count >= 40 {
		t.Fatalf("expected bounded bottom window (<40 items), got [%d,%d) = %d", botWin.Start, botWin.End, count)
	}
	if botWin.End != 500 || botWin.TopSpacerPx <= 0 || botWin.BottomSpacerPx != 0 {
		t.Fatalf("unexpected bottom window: %+v", botWin)
	}

	// 2. Render 500 issues on Board Kanban and verify bounded mounted cards (<40).
	wb, sh, stub := newSeededWorkbench(t)
	nowMs := time.Now().UnixMilli()
	manyIssues := make([]protocol.Issue, 500)
	for i := range 500 {
		iss := protocol.NewIssue(fmt.Sprintf("iss-bulk-%03d", i), int64(i+1), fmt.Sprintf("Bulk Issue %d", i+1), nowMs)
		iss.Status = protocol.IssueStatusTodo
		manyIssues[i] = iss
	}
	stub.mu.Lock()
	stub.bundle.Board.Issues = manyIssues
	stub.bundle.Board.Seq++
	stub.mu.Unlock()
	if err := sh.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatalf("re-attach embedded for 500 issues: %v", err)
	}
	sh.BumpSlice(protocol.SliceMaskBoard)

	sh.Navigate(string(shell.RouteBoard))
	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	mountedCards := 0
	for i := range 500 {
		if _, ok := tester.Find(fmt.Sprintf("Bulk Issue %d", i+1)); ok {
			mountedCards++
		}
	}
	if mountedCards == 0 || mountedCards >= 40 {
		t.Fatalf("expected bounded mounted kanban cards (1..39) for 500 issues, got %d", mountedCards)
	}

	// 3. Render 500 channel messages and verify bounded mounted rows (<40).
	chID := "general"
	manyMentions := make([]protocol.UserMention, 500)
	for i := range 500 {
		manyMentions[i] = protocol.UserMention{
			Channel: chID,
			Address: "#" + chID,
			Message: protocol.ChatMessage{
				Id:      protocol.MessageId(fmt.Sprintf("m-bulk-%03d", i)),
				Number:  int64(i + 1),
				Channel: chID,
				Name:    "worker",
				Text:    fmt.Sprintf("Message body %d", i+1),
				At:      nowMs + int64(i)*1000,
			},
		}
	}
	stub.mu.Lock()
	stub.bundle.Collab.Chat.UserMentions = manyMentions
	stub.bundle.Collab.Seq++
	stub.mu.Unlock()
	if err := sh.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatalf("re-attach embedded for 500 messages: %v", err)
	}
	wb.mu.Lock()
	wb.SelectedChannelID = chID
	wb.mu.Unlock()
	sh.BumpSlice(protocol.SliceMaskCollab)
	sh.Navigate(string(shell.RouteChannels))
	sh.Bump()
	tester.Frame()

	mountedMsgs := 0
	for i := range 500 {
		if _, ok := tester.Find(fmt.Sprintf("channel-msg-row-m-bulk-%03d", i)); ok {
			mountedMsgs++
		}
	}
	if mountedMsgs == 0 || mountedMsgs >= 40 {
		t.Fatalf("expected bounded mounted channel messages (1..39) for 500 messages, got %d", mountedMsgs)
	}
}

func TestVV019ProjectsDiffLoadRunsLockFreeAndDropsStaleSelection(t *testing.T) {
	origLoader := gitFileDiffLoader
	entered := make(chan struct{})
	release := make(chan struct{})
	gitFileDiffLoader = func(_ string, ch projectGitChange) (string, string) {
		close(entered)
		<-release
		return "old-" + ch.Path, "new-" + ch.Path
	}
	t.Cleanup(func() { gitFileDiffLoader = origLoader })

	wb := NewWorkbench()
	st := projectsStateFor(wb)
	repo := &projectRepoEntry{
		ID:   "repo-1",
		Name: "demo",
		Path: t.TempDir(),
		Changes: []projectGitChange{
			{Path: "a.go", Staged: false},
			{Path: "b.go", Staged: false},
		},
	}

	st.mu.Lock()
	st.Repos = []*projectRepoEntry{repo}
	st.ActiveRepoID = repo.ID
	st.ActiveRightTab = rightTabChanges
	st.SelectedDiffPath = "a.go"
	pending := st.syncActiveRepoSelectionLocked(repo)
	st.mu.Unlock()
	if pending == nil {
		t.Fatalf("expected pendingDiffLoad for a.go")
	}

	done := make(chan struct{})
	go func() {
		st.applyPendingDiffLoad(pending)
		close(done)
	}()

	<-entered

	// Verify st.mu is NOT held while gitFileDiffLoader is running, and change selection mid-flight.
	locked := make(chan struct{})
	go func() {
		st.mu.Lock()
		st.SelectedDiffPath = "b.go"
		st.mu.Unlock()
		close(locked)
	}()
	select {
	case <-locked:
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("st.mu was held while loadRealGitFileDiff was in flight")
	}

	close(release)
	<-done

	// Because selection moved to b.go mid-flight, stale diff for a.go must NOT overwrite DiffNewText.
	st.mu.Lock()
	gotNew := st.DiffNewText
	st.mu.Unlock()
	if gotNew != "" {
		t.Fatalf("expected stale diff to be discarded after selection changed, got %q", gotNew)
	}
}


