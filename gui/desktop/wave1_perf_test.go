package desktop

import (
	"fmt"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestVV010FineGrainedSliceAndViewBumpIsolation(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteProjects))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	revBefore := sh.Store.Rev.Get()
	chromeBefore := sh.ChromeRev.Get()
	projState := wb.Projects
	projRevBefore := projState.Rev().Get()

	// Advance ONLY Farm slice -> must not trigger shell Rev, ChromeRev, or /projects rev.
	stub.mu.Lock()
	stub.bundle.Farm.Seq++
	stub.mu.Unlock()
	sh.BumpSlice(protocol.SliceMaskFarm)
	tester.Frame()

	if sh.Store.Rev.Get() != revBefore {
		t.Fatalf("expected Farm slice update not to bump Shell.Rev (%d -> %d)", revBefore, sh.Store.Rev.Get())
	}
	if sh.ChromeRev.Get() != chromeBefore {
		t.Fatalf("expected Farm slice update not to bump Shell.ChromeRev (%d -> %d)", chromeBefore, sh.ChromeRev.Get())
	}
	if projState.Rev().Get() != projRevBefore {
		t.Fatalf("expected Farm slice update not to bump projectsViewState.rev")
	}

	// Switch to /notes and bump doc locally -> Shell.Rev and Shell.ChromeRev must stay unchanged.
	sh.Navigate(string(state.RouteNotes))
	tester.Frame()
	revBefore = sh.Store.Rev.Get()
	chromeBefore = sh.ChromeRev.Get()
	wb.Notes.BumpDoc(sh.App)
	tester.Frame()

	if sh.Store.Rev.Get() != revBefore || sh.ChromeRev.Get() != chromeBefore {
		t.Fatalf("expected notes local bumpDoc not to bump Shell.Rev/ChromeRev")
	}
}

func TestVV015ViewportWindowAnd500ItemBoundedMount(t *testing.T) {
	// 1. Render 500 issues on Board Kanban and verify bounded mounted cards (<40).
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

	sh.Navigate(string(state.RouteBoard))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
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
	wb.Channels.SetSelectedChannel(chID)
	sh.BumpSlice(protocol.SliceMaskCollab)
	sh.Navigate(string(state.RouteChannels))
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
