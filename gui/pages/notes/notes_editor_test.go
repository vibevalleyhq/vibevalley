package notes

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
)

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
	st, sh, b := newTestNotesShell(t)
	tr := newStatefulEditorTransport()
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh.Navigate(string(shell.RouteNotes))
	st.selectAndLoadNoteRPC(sh, noteEntry{ID: "note-oauth", Title: "OAuth Design", NoteType: protocol.NoteTypeDoc})

	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// Click rendered prose block -> mounts isomorphic blockeditor InlineEditor with focus.
	if err := tester.Click("block-read-b2"); err != nil {
		t.Fatalf("click prose block b2: %v", err)
	}
	tester.Frame()
	if !tester.Focused("block-textarea-b2") {
		t.Fatalf("expected block-textarea-b2 to hold focus after click")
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
	if !tester.Focused("block-textarea-b2") {
		t.Fatalf("expected sh.Bump() to preserve focus on block-textarea-b2")
	}
	if st.EditDraft.Peek() != draftBeforeBump {
		t.Fatalf("expected sh.Bump() to preserve EditDraft %q, got %q", draftBeforeBump, st.EditDraft.Peek())
	}

	// Press Escape to commit inline edit seamlessly.
	tester.Key(0, myui.KeyEscape)
	tester.Frame()

	tr.mu.Lock()
	savedText := tr.blocks["note-oauth"][1].Kind.Prose.Text
	tr.mu.Unlock()
	if savedText != draftBeforeBump {
		t.Fatalf("expected saved block text %q in transport, got %q", draftBeforeBump, savedText)
	}
}

func TestNotesEditorEnterSplitBackspaceMergeAndMarkdownInputRule(t *testing.T) {
	st, sh, b := newTestNotesShell(t)
	tr := newStatefulEditorTransport()
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh.Navigate(string(shell.RouteNotes))
	st.selectAndLoadNoteRPC(sh, noteEntry{ID: "note-oauth", Title: "OAuth Design", NoteType: protocol.NoteTypeDoc})

	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// Click b2 ("hello world") -> position caret at 5 -> press Enter -> splits into 2 blocks ("hello" and " world").
	if err := tester.Click("block-read-b2"); err != nil {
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
	if !tester.Focused("block-textarea-b2") {
		t.Fatalf("expected newly created doc to auto-focus block-textarea-b2")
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
	st, sh, b := newTestNotesShell(t)
	tr := newStatefulEditorTransport()
	tr.blocks["note-empty"] = []protocol.DocBlock{}
	tr.notes["note-empty"] = protocol.Note{ID: "note-empty", Title: "Empty Doc", NoteType: protocol.NoteTypeDoc, Version: 1}
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh.Navigate(string(shell.RouteNotes))
	st.selectAndLoadNoteRPC(sh, noteEntry{ID: "note-empty", Title: "Empty Doc", NoteType: protocol.NoteTypeDoc})

	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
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
	if !tester.Focused("block-textarea-" + editID) {
		t.Fatalf("expected block-textarea-%s focused immediately", editID)
	}
	// Trailing append zone also works when blocks already exist.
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
	if !tester.Focused("block-textarea-" + tailEditID) {
		t.Fatalf("expected tail block-textarea-%s focused immediately", tailEditID)
	}
}

func TestNotesEditorZeroBoxShiftAndFlushLeftAlignment(t *testing.T) {
	st, sh, b := newTestNotesShell(t)
	tr := newStatefulEditorTransport()
	nestedChildren := []protocol.DocBlock{
		{
			ID: "b4_c1",
			Kind: protocol.BlockKind{
				Type:     protocol.BlockKindTypeBulleted,
				Bulleted: &protocol.BlockText{Text: "定位：`apps/mac/ui/features/channel/views/Composer.tsx`（`testID=\"stop\"` 与 `testID=\"send\"`）。"},
			},
		},
	}
	tr.blocks["note-oauth"] = []protocol.DocBlock{
		{ID: "b1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 1, Text: "日常使用体验小问题记录"}}},
		{ID: "b2", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "收集日常使用 VibeValley Alpha 过程中遇到的交互细节问题与期望方案，附对应源码定位以便随时跟进收敛。"}}},
		{ID: "b3", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 2, Text: "Chat 工作台"}}},
		{ID: "b4", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Text: "发送按钮原地切换为停止按钮（而非分开并排显示）"}}, Children: &nestedChildren},
	}
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh.Navigate(string(shell.RouteNotes))
	st.selectAndLoadNoteRPC(sh, noteEntry{ID: "note-oauth", Title: "日常使用体验小问题记录", NoteType: protocol.NoteTypeDoc})

	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	coverRect, ok := tester.Find("notes-doc-cover")
	if !ok {
		t.Fatalf("expected notes-doc-cover")
	}
	h1Read, ok := tester.Find("block-read-b1")
	if !ok {
		t.Fatalf("expected block-read-b1")
	}
	proseRead, ok := tester.Find("block-read-b2")
	if !ok {
		t.Fatalf("expected block-read-b2")
	}
	todoFrame, ok := tester.Find("block-todo-b4")
	if !ok {
		t.Fatalf("expected block-todo-b4")
	}
	childBullet, ok := tester.Find("block-bulleted-b4_c1")
	if !ok {
		t.Fatalf("expected block-bulleted-b4_c1")
	}

	// 1. Zero left ghost gap: H1, Prose, and Todo align flush with the cover banner's left edge.
	if dx := h1Read.X - coverRect.X; dx < -0.5 || dx > 0.5 {
		t.Fatalf("expected H1 flush with cover left edge (cover.X=%.1f, h1.X=%.1f, dx=%.1f)", coverRect.X, h1Read.X, dx)
	}
	if dx := proseRead.X - coverRect.X; dx < -0.5 || dx > 0.5 {
		t.Fatalf("expected Prose flush with cover left edge (cover.X=%.1f, prose.X=%.1f, dx=%.1f)", coverRect.X, proseRead.X, dx)
	}
	if dx := todoFrame.X - coverRect.X; dx < -0.5 || dx > 0.5 {
		t.Fatalf("expected Todo flush with cover left edge (cover.X=%.1f, todo.X=%.1f, dx=%.1f)", coverRect.X, todoFrame.X, dx)
	}
	// Nested bullet should indent by 24px under Todo, NOT 64px/108px from an in-flow gutter.
	if indent := childBullet.X - todoFrame.X; indent < 20 || indent > 28 {
		t.Fatalf("expected nested bullet indent ~24px under Todo, got %.1f (todo.X=%.1f child.X=%.1f)", indent, todoFrame.X, childBullet.X)
	}

	// 2. Clicking Prose into edit mode produces 0px X shift, <=1.5px width delta, and <=2px sibling Y shift.
	h2Before, ok := tester.Find("block-read-b3")
	if !ok {
		t.Fatalf("expected block-read-b3 before click")
	}
	if err := tester.Click("block-read-b2"); err != nil {
		t.Fatalf("click block-read-b2: %v", err)
	}
	tester.Frame()
	tester.Frame()

	proseEdit, ok := tester.Find("block-textarea-b2")
	if !ok {
		t.Fatalf("expected block-textarea-b2 after click")
	}
	h2After, ok := tester.Find("block-read-b3")
	if !ok {
		t.Fatalf("expected block-read-b3 while editing b2")
	}
	if dx := proseEdit.X - proseRead.X; dx < -0.5 || dx > 0.5 {
		t.Fatalf("expected 0px X shift on click prose: read.X=%.1f edit.X=%.1f", proseRead.X, proseEdit.X)
	}
	if dw := proseEdit.W - proseRead.W; dw < -1.5 || dw > 1.5 {
		t.Fatalf("expected unchanged width on click prose (no right actions squeeze): read.W=%.1f edit.W=%.1f", proseRead.W, proseEdit.W)
	}
	if dy := h2After.Y - h2Before.Y; dy < -2 || dy > 2 {
		t.Fatalf("expected sibling H2 Y stable when editing prose: before.Y=%.1f after.Y=%.1f", h2Before.Y, h2After.Y)
	}
}

func TestImmediateSplitPersistsPrecedingDraft(t *testing.T) {
	st, sh, b := newTestNotesShell(t)
	tr := newStatefulEditorTransport()
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatal(err)
	}
	sh.Navigate(string(shell.RouteNotes))
	const id = "note-oauth"
	st.selectAndLoadNoteRPC(sh, noteEntry{ID: id, Title: "OAuth Design", NoteType: protocol.NoteTypeDoc})
	st.updateLocalBlockDraftAndScheduleSave(sh, id, "b2", "第一段 Alpha")
	st.splitDocBlockRPC(sh, id, "b2", "第一段 Alpha", "")
	tr.mu.Lock()
	defer tr.mu.Unlock()
	got := note.FindBlock(tr.blocks[id], "b2")
	if got == nil || got.Kind.Prose.Text != "第一段 Alpha" {
		t.Fatalf("split discarded draft: %+v", got)
	}
}

func TestBlockLayoutSharesListGutterUntilInvalidated(t *testing.T) {
	st := New()
	st.DocBlocks = make([]protocol.DocBlock, 103)
	for i := range 100 {
		st.DocBlocks[i].Kind.Type = protocol.BlockKindTypeNumbered
	}
	st.DocBlocks[100].Kind.Type = protocol.BlockKindTypeTodo
	st.DocBlocks[101].Kind.Type = protocol.BlockKindTypeProse
	st.DocBlocks[102].Kind.Type = protocol.BlockKindTypeBulleted
	first := st.docBlockLayoutLocked()
	if first != st.docBlockLayoutLocked() || first.ordinals[99] != 100 || first.widths[0] != 36 || first.widths[100] != 36 || first.widths[102] != 24 {
		t.Fatal("inconsistent list gutters")
	}
	st.DocBlocks[98].Kind.Type = protocol.BlockKindTypeProse
	st.syncBlockOrder()
	next := st.docBlockLayoutLocked()
	if first == next || next.ordinals[99] != 1 || next.widths[100] != 24 || first.blocks[98].Kind.Type != protocol.BlockKindTypeNumbered {
		t.Fatal("same IDs hid a changed list boundary")
	}
}
