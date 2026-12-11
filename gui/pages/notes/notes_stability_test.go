package notes

import (
	"fmt"
	"math"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestNotesCheckboxAndEditZeroCollateralRebuildsAndZeroScrollDrift(t *testing.T) {
	st, sh, _ := newTestNotesShell(t)
	sh.Navigate(string(shell.RouteNotes))

	blocks := []protocol.DocBlock{
		{ID: "h1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 1, Text: "Stability Acceptance Doc"}}},
	}
	for i := 1; i <= 14; i++ {
		if i%3 == 0 {
			blocks = append(blocks, protocol.DocBlock{
				ID:   fmt.Sprintf("t%d", i),
				Kind: protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: false, Text: fmt.Sprintf("Todo task item %d", i)}},
			})
		} else {
			blocks = append(blocks, protocol.DocBlock{
				ID:   fmt.Sprintf("p%d", i),
				Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: fmt.Sprintf("Paragraph line %d with enough text to test layout stability.", i)}},
			})
		}
	}

	st.mu.Lock()
	st.LoadedCustomDoc = true
	st.ServerSynced = true
	st.DocBlocks = blocks
	st.lastPersistedBlocks = cloneDocBlocksSlice(blocks)
	st.mu.Unlock()
	st.syncBlockOrder()

	tester := myui.NewTester(sh.View, 1280, 800)
	defer tester.Close()
	tester.Frame()

	// Snapshot every revision signal before clicking checkbox t3.
	coverBefore := st.coverRev.Peek()
	outlineBefore := st.outlineRev.Peek()
	chromeBefore := st.chromeRev.Peek()
	overlayBefore := st.overlayRev.Peek()
	docBefore := st.docRev.Peek()
	orderBefore := st.blockOrderRev.Peek()
	blockBefore := make(map[string]uint64, len(blocks))
	for _, b := range blocks {
		blockBefore[b.ID] = st.blockRevSignal(b.ID).Peek()
	}

	// 1. Toggle checkbox t3: ONLY t3's block signal may increment; 0 collateral rebuilds.
	if err := tester.Click("todo-check-t3"); err != nil {
		t.Fatalf("click todo-check-t3: %v", err)
	}
	tester.Frame()

	st.mu.Lock()
	var t3Checked bool
	for _, b := range st.DocBlocks {
		if b.ID == "t3" && b.Kind.Todo != nil {
			t3Checked = b.Kind.Todo.Checked
		}
	}
	st.mu.Unlock()
	if !t3Checked {
		t.Fatalf("expected t3 to become checked after clicking checkbox")
	}

	if got := st.coverRev.Peek() - coverBefore; got != 0 {
		t.Fatalf("checkbox toggle rebuilt coverRev %d times, want 0", got)
	}
	if got := st.outlineRev.Peek() - outlineBefore; got != 0 {
		t.Fatalf("checkbox toggle rebuilt outlineRev %d times, want 0", got)
	}
	if got := st.chromeRev.Peek() - chromeBefore; got != 0 {
		t.Fatalf("checkbox toggle rebuilt chromeRev %d times, want 0", got)
	}
	if got := st.overlayRev.Peek() - overlayBefore; got != 0 {
		t.Fatalf("checkbox toggle rebuilt overlayRev %d times, want 0", got)
	}
	if got := st.docRev.Peek() - docBefore; got != 0 {
		t.Fatalf("checkbox toggle rebuilt docRev %d times, want 0", got)
	}
	if got := st.blockOrderRev.Peek() - orderBefore; got != 0 {
		t.Fatalf("checkbox toggle rebuilt blockOrderRev %d times, want 0", got)
	}
	for _, b := range blocks {
		delta := st.blockRevSignal(b.ID).Peek() - blockBefore[b.ID]
		if b.ID == "t3" {
			if delta != 1 {
				t.Fatalf("target block t3 rev delta = %d, want 1", delta)
			}
		} else if delta != 0 {
			t.Fatalf("collateral block %s rev delta = %d, want 0", b.ID, delta)
		}
	}

	// 2. Scroll to mid-document and toggle a lower checkbox: scroll offset must not drift.
	st.docScroll.ScrollTo(0, 120)
	tester.Frame()
	scrollBefore := st.docScroll.Y()
	if err := tester.Click("todo-check-t9"); err != nil {
		t.Fatalf("click todo-check-t9 after scroll: %v", err)
	}
	tester.Frame()
	scrollAfter := st.docScroll.Y()
	if math.Abs(float64(scrollAfter-scrollBefore)) > 0.5 {
		t.Fatalf("scroll drifted on checkbox click: before=%.1f after=%.1f", scrollBefore, scrollAfter)
	}

	// 3. Click into prose block p4 to start editing: ONLY p4's block signal may increment.
	coverBefore = st.coverRev.Peek()
	chromeBefore = st.chromeRev.Peek()
	docBefore = st.docRev.Peek()
	p4Before := st.blockRevSignal("p4").Peek()
	p5Before := st.blockRevSignal("p5").Peek()

	if err := tester.Click("block-read-p4"); err != nil {
		t.Fatalf("click block-read-p4: %v", err)
	}
	tester.Frame()

	if st.coverRev.Peek() != coverBefore || st.chromeRev.Peek() != chromeBefore || st.docRev.Peek() != docBefore {
		t.Fatalf("entering block edit triggered collateral rebuilds (cover=%d chrome=%d doc=%d)",
			st.coverRev.Peek()-coverBefore, st.chromeRev.Peek()-chromeBefore, st.docRev.Peek()-docBefore)
	}
	if st.blockRevSignal("p4").Peek()-p4Before != 1 {
		t.Fatalf("expected p4 rev delta=1 on edit start, got %d", st.blockRevSignal("p4").Peek()-p4Before)
	}
	if st.blockRevSignal("p5").Peek() != p5Before {
		t.Fatalf("entering p4 edit rebuilt sibling p5")
	}
}
