package blockeditor_test

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/biz/blockeditor"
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
			OnInsert: func(k protocol.BlockKindType) { inserted = k },
			OnClose:  func() { closed = true },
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
