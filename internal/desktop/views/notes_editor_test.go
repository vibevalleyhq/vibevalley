package views

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// statefulEditorTransport implements bridge.EmbeddedTransport with real persistent Doc blocks
// so block click, typing, Enter split, Backspace merge, Markdown prefix conversion, and reload
// are exercised through the exact sh.View / RenderRoute path used in the desktop app.
type statefulEditorTransport struct {
	mu     sync.Mutex
	bundle protocol.SliceBundle
	notes  map[protocol.NoteId]protocol.Note
	blocks map[protocol.NoteId][]protocol.DocBlock
	opsLog []string
}

func newStatefulEditorTransport() *statefulEditorTransport {
	return &statefulEditorTransport{
		bundle: protocol.SliceBundle{Seq: 1},
		notes: map[protocol.NoteId]protocol.Note{
			"note-oauth": {
				ID:       "note-oauth",
				Title:    "OAuth Design",
				NoteType: protocol.NoteTypeDoc,
				Version:  1,
			},
		},
		blocks: map[protocol.NoteId][]protocol.DocBlock{
			"note-oauth": {
				{ID: "b1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 1, Text: "OAuth Design"}}},
				{ID: "b2", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "hello world"}}},
			},
		},
	}
}

func (t *statefulEditorTransport) Call(_ context.Context, op string, body json.RawMessage) (bridge.CallReply, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.opsLog = append(t.opsLog, op)
	encode := func(v any) (bridge.CallReply, error) {
		raw, err := json.Marshal(v)
		return bridge.CallReply{Seq: t.bundle.Seq, Payload: raw}, err
	}
	switch op {
	case protocol.EndpointNoteList.Op():
		var out []protocol.Note
		for _, n := range t.notes {
			out = append(out, n)
		}
		return encode(out)
	case protocol.EndpointNoteCreate.Op():
		var req protocol.NoteRequest
		_ = json.Unmarshal(body, &req)
		id := protocol.NoteId("note-created-doc")
		title := req.Title
		if title == "" {
			title = "Untitled"
		}
		created := protocol.Note{ID: id, Title: title, NoteType: protocol.NoteTypeDoc, Version: 1}
		t.notes[id] = created
		t.blocks[id] = []protocol.DocBlock{
			{ID: "b1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 1, Text: title}}},
			{ID: "b2", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: ""}}},
		}
		return encode(created)
	case protocol.EndpointNoteGet.Op():
		var req protocol.NoteGetInput
		_ = json.Unmarshal(body, &req)
		return encode(t.notes[req.ID])
	case protocol.EndpointNoteDocView.Op():
		var req protocol.NoteDocViewRequest
		_ = json.Unmarshal(body, &req)
		n := t.notes[req.ID]
		blks := append([]protocol.DocBlock(nil), t.blocks[req.ID]...)
		return encode(protocol.DocView{NoteId: req.ID, Title: n.Title, Blocks: blks})
	case protocol.EndpointNoteContentGet.Op():
		var req protocol.NoteReadRequest
		_ = json.Unmarshal(body, &req)
		blks := t.blocks[req.ID]
		docPayload, _ := json.Marshal(struct {
			SchemaVersion int                 `json:"schemaVersion"`
			Blocks        []protocol.DocBlock `json:"blocks"`
		}{SchemaVersion: 1, Blocks: blks})
		return encode(protocol.NoteContent{Version: t.notes[req.ID].Version, Content: string(docPayload)})
	case protocol.EndpointNoteDocApplyOps.Op():
		var req protocol.NoteDocApplyOpsRequest
		_ = json.Unmarshal(body, &req)
		blks := note.ApplyDocMutationOps(t.blocks[req.ID], req.Ops)
		t.blocks[req.ID] = blks
		n := t.notes[req.ID]
		n.Version++
		t.notes[req.ID] = n
		return encode(protocol.DocView{NoteId: req.ID, Title: n.Title, Blocks: blks})
	case protocol.EndpointNoteUpdate.Op():
		var req protocol.NoteUpdateRequest
		_ = json.Unmarshal(body, &req)
		n := t.notes[req.ID]
		if req.Title != nil {
			n.Title = *req.Title
		}
		t.notes[req.ID] = n
		return encode(n)
	}
	return encode(struct{}{})
}

func (t *statefulEditorTransport) SnapshotBundle() protocol.SliceBundle {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.bundle
}

func (t *statefulEditorTransport) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}

func TestNotesEditorClickFocusTypingAndBumpPreservation(t *testing.T) {
	w, sh, b := newTestNotesShell(t)
	w.Bind(sh)
	tr := newStatefulEditorTransport()
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh.Navigate(string(shell.RouteNotes))
	st := notesStateFor(w)
	st.selectAndLoadNoteRPC(sh, noteEntry{ID: "note-oauth", Title: "OAuth Design", NoteType: protocol.NoteTypeDoc})

	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	// Click rendered prose block (contains .IgnoreInput(true) on Markdown child) -> mounts TextAreaBase with focus.
	if err := tester.Click("notes-block-b2"); err != nil {
		t.Fatalf("click prose block b2: %v", err)
	}
	tester.Frame()
	if !tester.Focused("notes-inline-input-b2") {
		t.Fatalf("expected notes-inline-input-b2 to hold focus after click")
	}

	// Simulate typing and verify EditDraft + Bump() do NOT unmount or steal focus!
	tester.Type("!")
	tester.Frame()
	if got := st.EditDraft.Peek(); got == "hello world" {
		t.Fatalf("expected typing to update EditDraft, still %q", got)
	}
	draftBeforeBump := st.EditDraft.Peek()
	sh.Bump()
	tester.Frame()
	if !tester.Focused("notes-inline-input-b2") {
		t.Fatalf("expected sh.Bump() to preserve focus on notes-inline-input-b2")
	}
	if st.EditDraft.Peek() != draftBeforeBump {
		t.Fatalf("expected sh.Bump() to preserve EditDraft %q, got %q", draftBeforeBump, st.EditDraft.Peek())
	}

	// Open "/" slash menu inside inline editor -> keeps focus/draft until item selected or saved.
	if err := tester.Click("notes-block-save"); err != nil {
		t.Fatalf("click notes-block-save: %v", err)
	}
	tester.Frame()

	tr.mu.Lock()
	savedText := tr.blocks["note-oauth"][1].Kind.Prose.Text
	tr.mu.Unlock()
	if savedText != draftBeforeBump {
		t.Fatalf("expected saved block text %q in transport, got %q", draftBeforeBump, savedText)
	}
}

func TestNotesEditorEnterSplitBackspaceMergeAndMarkdownInputRule(t *testing.T) {
	w, sh, b := newTestNotesShell(t)
	w.Bind(sh)
	tr := newStatefulEditorTransport()
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh.Navigate(string(shell.RouteNotes))
	st := notesStateFor(w)
	st.selectAndLoadNoteRPC(sh, noteEntry{ID: "note-oauth", Title: "OAuth Design", NoteType: protocol.NoteTypeDoc})

	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	// Click b2 ("hello world") -> position caret at 5 -> press Enter -> splits into 2 blocks ("hello" and " world").
	if err := tester.Click("notes-block-b2"); err != nil {
		t.Fatalf("click b2: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	st.pendingCaret = 5
	st.mu.Unlock()
	st.bumpDoc(sh)
	tester.Frame()

	tester.Key(0, myui.KeyEnter)
	tester.Frame()

	st.mu.Lock()
	blockCount := len(st.DocBlocks)
	secondID := st.EditingBlockID
	secondText := docBlockPlainText(st.DocBlocks[blockCount-1])
	firstText := docBlockPlainText(st.DocBlocks[1])
	st.mu.Unlock()
	if blockCount != 3 || firstText != "hello" || secondText != " world" || secondID == "" || secondID == "b2" {
		t.Fatalf("expected split [hello |  world] across 3 blocks focused on new block, got count=%d first=%q second=%q editing=%q",
			blockCount, firstText, secondText, secondID)
	}

	// Put caret at start (0) of the split second block and press Backspace -> merges back into "hello world".
	st.mu.Lock()
	st.pendingCaret = 0
	st.mu.Unlock()
	st.bumpDoc(sh)
	tester.Frame()

	tester.Key(0, myui.KeyBackspace)
	tester.Frame()

	st.mu.Lock()
	mergedCount := len(st.DocBlocks)
	mergedText := docBlockPlainText(st.DocBlocks[1])
	st.mu.Unlock()
	if mergedCount != 2 || mergedText != "hello world" {
		t.Fatalf("expected backward Backspace merge -> 2 blocks with 'hello world', got count=%d text=%q", mergedCount, mergedText)
	}

	// Markdown input rule: newly created Doc auto-focuses b2; typing "## " turns b2 into a Heading level 2.
	_ = tester.Click("notes-new-note")
	tester.Frame()
	_ = tester.Click("notes-new-subpage")
	tester.Frame()
	if !tester.Focused("notes-inline-input-b2") {
		t.Fatalf("expected newly created doc to auto-focus notes-inline-input-b2")
	}
	tester.Type("## ")
	tester.Frame()
	st.mu.Lock()
	convertedType := st.DocBlocks[1].Kind.Type
	st.mu.Unlock()
	if convertedType != protocol.BlockKindTypeHeading {
		t.Fatalf("expected '## ' input rule to convert b2 to heading, got %s", convertedType)
	}
}

func TestNotesEditorEmptyDocAndTailClickToWrite(t *testing.T) {
	w, sh, b := newTestNotesShell(t)
	w.Bind(sh)
	tr := newStatefulEditorTransport()
	tr.blocks["note-empty"] = []protocol.DocBlock{}
	tr.notes["note-empty"] = protocol.Note{ID: "note-empty", Title: "Empty Doc", NoteType: protocol.NoteTypeDoc, Version: 1}
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh.Navigate(string(shell.RouteNotes))
	st := notesStateFor(w)
	st.selectAndLoadNoteRPC(sh, noteEntry{ID: "note-empty", Title: "Empty Doc", NoteType: protocol.NoteTypeDoc})

	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	if err := tester.Click("notes-empty-doc-start"); err != nil {
		t.Fatalf("click notes-empty-doc-start on empty doc: %v", err)
	}
	tester.Frame()

	st.mu.Lock()
	count := len(st.DocBlocks)
	editID := st.EditingBlockID
	activeID := st.selectedEntryLocked().ID
	st.mu.Unlock()
	if count == 0 || editID == "" {
		t.Fatalf("expected empty-doc click to append and edit a block, got count=%d editID=%q", count, editID)
	}
	if !tester.Focused("notes-inline-input-" + editID) {
		t.Fatalf("expected notes-inline-input-%s focused immediately", editID)
	}
	// Trailing append zone also works when blocks already exist: click notes-doc-append-tail adds & focuses a new block.
	st.commitInlineBlockEditRPC(sh, activeID, editID, "First line")
	tester.Frame()
	if err := tester.Click("notes-doc-append-tail"); err != nil {
		t.Fatalf("click notes-doc-append-tail: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	tailEditID := st.EditingBlockID
	tailCount := len(st.DocBlocks)
	st.mu.Unlock()
	if tailCount < count+1 || tailEditID == "" || tailEditID == editID {
		t.Fatalf("expected notes-doc-append-tail to append and focus a new block, got count=%d tailEditID=%q", tailCount, tailEditID)
	}
	if !tester.Focused("notes-inline-input-" + tailEditID) {
		t.Fatalf("expected tail notes-inline-input-%s focused immediately", tailEditID)
	}
}
