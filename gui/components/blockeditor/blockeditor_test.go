package blockeditor_test

import (
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestEditorStateBlockCRUDAndSlashFilter(t *testing.T) {
	st := &blockeditor.EditorState{}
	st.InsertAfter("", blockeditor.BlockItem{ID: "b1", Kind: protocol.BlockKindTypeHeading, Text: "Intro"})
	st.InsertAfter("b1", blockeditor.BlockItem{ID: "b2", Kind: protocol.BlockKindTypeProse, Text: "Body"})
	st.InsertAfter("b1", blockeditor.BlockItem{ID: "b3", Kind: protocol.BlockKindTypeTodo, Text: "Task"})

	if len(st.Blocks) != 3 || st.Blocks[1].ID != "b3" {
		t.Fatalf("expected b3 inserted after b1, got %+v", st.Blocks)
	}
	if !st.Move("b3", 1) || st.Blocks[2].ID != "b3" {
		t.Fatalf("expected b3 moved down to index 2, got %+v", st.Blocks)
	}
	if !st.UpdateText("b3", "Updated Task") || st.Blocks[2].Text != "Updated Task" {
		t.Fatalf("expected b3 text updated")
	}
	if !st.Delete("b3") || len(st.Blocks) != 2 || st.ActiveBlockID != "b2" {
		t.Fatalf("expected b3 deleted and focus moved to b2, got active=%q len=%d", st.ActiveBlockID, len(st.Blocks))
	}

	filtered := blockeditor.FilterSlashCommands(blockeditor.DefaultSlashCommands(), "code")
	if len(filtered) != 1 || filtered[0].Kind != protocol.BlockKindTypeCode {
		t.Fatalf("expected 1 code slash command, got %+v", filtered)
	}
}

func TestSlashMenuInsertAndCloseCallbacks(t *testing.T) {
	var inserted protocol.BlockKindType
	closed := false
	tester := myui.NewTester(func() {
		blockeditor.SlashMenu(design.LightPalette, blockeditor.SlashMenuProps{
			Query: "code", OnInsert: func(k protocol.BlockKindType) { inserted = k },
			OnClose: func() { closed = true },
		})
	}, 900, 140)
	defer tester.Close()
	tester.Frame()

	if err := tester.Click("notes-slash-code"); err != nil {
		t.Fatalf("click notes-slash-code: %v", err)
	}
	if inserted != protocol.BlockKindTypeCode {
		t.Fatalf("expected BlockKindTypeCode, got %q", inserted)
	}
	if err := tester.Click("notes-slash-close"); err != nil {
		t.Fatalf("click notes-slash-close: %v", err)
	}
	if !closed {
		t.Fatalf("expected OnClose called")
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestBlockEditorCrossBlockDragSelection(t *testing.T) {
	var startedEdit string
	blocks := []protocol.DocBlock{
		{ID: "b1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "First block alpha text"}}},
		{ID: "b2", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Second block beta text"}}},
	}
	tt := myui.NewTester(func() {
		blockeditor.RenderBlockTree(design.LightPalette, &blockeditor.DocContext{
			NoteID:         "n1",
			Blocks:         blocks,
			Embedded:       true,
			KeepTitleBlock: true,
			OnStartEdit: func(blockID, _ string) {
				startedEdit = blockID
			},
		})
	}, 480, 200)
	defer tt.Close()
	tt.Frame()

	b1, ok1 := tt.Find("block-read-b1")
	b2, ok2 := tt.Find("block-read-b2")
	if !ok1 || !ok2 {
		t.Fatalf("expected block-read-b1 and block-read-b2 to mount")
	}

	// Drag across both blocks and copy with Cmd+C.
	tt.Drag(myui.Point{X: b1.X + 8, Y: b1.Y + b1.H*0.5}, myui.Point{X: b2.X + b2.W - 2, Y: b2.Y + b2.H*0.5})
	tt.Frame()
	tt.Key(myui.Cmd, myui.KeyC)
	tt.Frame()

	got := tt.Clipboard()
	if !strings.Contains(got, "alpha text") || !strings.Contains(got, "Second block") {
		t.Fatalf("expected cross-block drag selection to copy both blocks, got %q (startedEdit=%q)", got, startedEdit)
	}

	// Single click on b1 still enters inline edit mode.
	startedEdit = ""
	if err := tt.Click("block-read-b1"); err != nil {
		t.Fatalf("click block-read-b1: %v", err)
	}
	if startedEdit != "b1" {
		t.Fatalf("expected single click on b1 to start edit, got %q", startedEdit)
	}
}
