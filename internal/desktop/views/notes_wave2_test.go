package views

import (
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestNotesBlockDocUndoRedoAndCancelRevert(t *testing.T) {
	w, s, _ := newTestNotesShell(t)
	st := notesStateFor(w)

	orig := []protocol.DocBlock{
		{ID: "b1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Original text"}}},
		{ID: "b2", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Second block"}}},
	}
	st.mu.Lock()
	st.DocBlocks = cloneDocBlocksSlice(orig)
	st.lastPersistedBlocks = cloneDocBlocksSlice(orig)
	st.EditingBlockID = "b1"
	st.mu.Unlock()

	// 1. Draft edit followed by cancelInlineBlockEdit must bump saveSeq and genuinely revert DocBlocks.
	seqBefore := st.saveSeq
	st.updateLocalBlockDraftAndScheduleSave(s, "note-1", "b1", "Unsaved draft mutation")
	st.mu.Lock()
	if got := docBlockPlainText(st.DocBlocks[0]); got != "Unsaved draft mutation" {
		st.mu.Unlock()
		t.Fatalf("expected working draft text, got %q", got)
	}
	seqAfterDraft := st.saveSeq
	st.mu.Unlock()
	if seqAfterDraft <= seqBefore {
		t.Fatalf("expected saveSeq to increment on draft edit")
	}

	st.cancelInlineBlockEdit(s, "note-1")
	st.mu.Lock()
	reverted := docBlockPlainText(st.DocBlocks[0])
	seqAfterCancel := st.saveSeq
	editing := st.EditingBlockID
	dirty := st.editDirty
	st.mu.Unlock()
	if reverted != "Original text" {
		t.Fatalf("expected cancelInlineBlockEdit to revert to %q, got %q", "Original text", reverted)
	}
	if seqAfterCancel <= seqAfterDraft {
		t.Fatalf("expected cancelInlineBlockEdit to bump saveSeq to cancel pending autosave")
	}
	if editing != "" || dirty {
		t.Fatalf("expected EditingBlockID=\"\" and editDirty=false after cancel, got editing=%q dirty=%v", editing, dirty)
	}

	// 2. Committed block mutation pushes undo stack; Undo restores original; Redo restores mutated.
	mutated := cloneDocBlocksSlice(orig)
	mutated[0].Kind.Prose.Text = "Committed edit"
	st.commitDocBlocksMutationRPC(s, "note-1", orig, mutated, "edit b1", false)

	if !st.undoDocBlocks(s, "note-1") {
		t.Fatal("expected undoDocBlocks to return true")
	}
	st.mu.Lock()
	afterUndo := docBlockPlainText(st.DocBlocks[0])
	st.mu.Unlock()
	if afterUndo != "Original text" {
		t.Fatalf("expected %q after undo, got %q", "Original text", afterUndo)
	}

	if !st.redoDocBlocks(s, "note-1") {
		t.Fatal("expected redoDocBlocks to return true")
	}
	st.mu.Lock()
	afterRedo := docBlockPlainText(st.DocBlocks[0])
	st.mu.Unlock()
	if afterRedo != "Committed edit" {
		t.Fatalf("expected %q after redo, got %q", "Committed edit", afterRedo)
	}
}

func TestSettingsShortcutsRowAndBoardModalLayerStack(t *testing.T) {
	_, s, _ := newTestNotesShell(t)

	// Clicking Settings ? row opens the global shortcuts modal in LayerStack.
	s.OpenShortcutsModal()
	if !s.Env.Layers.Contains("global-shortcuts-modal") {
		t.Fatal("expected global-shortcuts-modal in LayerStack after OpenShortcutsModal")
	}
	s.Env.Layers.HandleEscape()
	if s.Env.Layers.Contains("global-shortcuts-modal") {
		t.Fatal("expected HandleEscape to dismiss global-shortcuts-modal")
	}
}
