package notes

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"

	myui "github.com/egoist/mygo/ui"
	bizblock "vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type blockEditorTestTransport struct {
	mu      sync.Mutex
	bundle  protocol.SliceBundle
	ops     []string
	annReqs []protocol.NoteAnnotationUpsertRequest
	imgReqs []protocol.MediaImageRequest
}

func (t *blockEditorTestTransport) Call(_ context.Context, op string, body json.RawMessage) (bridge.CallReply, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ops = append(t.ops, op)
	encode := func(v any) (bridge.CallReply, error) {
		raw, err := json.Marshal(v)
		return bridge.CallReply{Seq: t.bundle.Seq, Payload: raw}, err
	}
	switch op {
	case protocol.EndpointNoteAnnotationUpsert.Op():
		var req protocol.NoteAnnotationUpsertRequest
		_ = json.Unmarshal(body, &req)
		t.annReqs = append(t.annReqs, req)
		return encode(protocol.NoteAnnotationMutationResult{
			NoteId:      req.ID,
			BlockId:     req.BlockId,
			Annotations: []protocol.MediaAnnotation{req.Annotation},
		})
	case protocol.EndpointMediaImageCreate.Op():
		var req protocol.MediaImageRequest
		_ = json.Unmarshal(body, &req)
		t.imgReqs = append(t.imgReqs, req)
		return encode(protocol.MediaImageJob{
			Kind:   protocol.MediaImageJobKindImage,
			Id:     "img-job-42",
			Prompt: req.Prompt,
			Source: protocol.MediaSourceUser(),
			Phase:  protocol.AllMediaPhases[0],
			Attachment: &protocol.Attachment{
				Id:   "att-42",
				Name: "generated.png",
			},
		})
	case protocol.EndpointNoteDocApplyOps.Op():
		return encode(protocol.DocView{NoteId: "note-30"})
	}
	return encode(struct{}{})
}

func (t *blockEditorTestTransport) SnapshotBundle() protocol.SliceBundle {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.bundle
}

func (t *blockEditorTestTransport) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}

func TestNotesBlockEditorAll30KindsAndPresenceAndBaseEmbed(t *testing.T) {
	st, sh, b := newTestNotesShell(t)
	tr := &blockEditorTestTransport{bundle: protocol.SliceBundle{Seq: 1}}
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	agentName := "agent-shenkuo"
	b.ApplyBundle(protocol.SliceMaskBoard|protocol.SliceMaskCollab, protocol.SliceBundle{
		Board: protocol.BoardSlice{
			Seq: 2,
			Issues: []protocol.Issue{
				{Id: "iss-99", Number: 99, Title: "BlockEditor 30-block integration", Status: protocol.IssueStatusInProgress},
			},
		},
		Collab: protocol.CollabSlice{
			Seq: 2,
			Chat: &protocol.Chat{
				UserMentions: []protocol.UserMention{
					{Channel: "general", Message: protocol.ChatMessage{Name: "沈括", Agent: &agentName}},
				},
			},
		},
	})

	allKinds := []protocol.BlockKindType{
		protocol.BlockKindTypeProse, protocol.BlockKindTypeHeading, protocol.BlockKindTypeBulleted,
		protocol.BlockKindTypeNumbered, protocol.BlockKindTypeTodo, protocol.BlockKindTypeCallout,
		protocol.BlockKindTypeQuote, protocol.BlockKindTypeCode, protocol.BlockKindTypeDivider,
		protocol.BlockKindTypeToggle, protocol.BlockKindTypeColumns, protocol.BlockKindTypeColumn,
		protocol.BlockKindTypeTable, protocol.BlockKindTypeBookmark, protocol.BlockKindTypeToc,
		protocol.BlockKindTypePageBreak, protocol.BlockKindTypeChart, protocol.BlockKindTypeDiagram,
		protocol.BlockKindTypeMath, protocol.BlockKindTypeKpi, protocol.BlockKindTypeCompare,
		protocol.BlockKindTypeSvgArtifact, protocol.BlockKindTypeMotionScene, protocol.BlockKindTypeWidget,
		protocol.BlockKindTypePreview, protocol.BlockKindTypeEmbed, protocol.BlockKindTypeMedia,
		protocol.BlockKindTypeBaseEmbed, protocol.BlockKindTypeIssueCard, protocol.BlockKindTypeIssueList,
	}
	blocks := make([]protocol.DocBlock, 0, len(allKinds))
	for _, k := range allKinds {
		blk := bizblock.DefaultBlockForKind(k)
		if k == protocol.BlockKindTypeIssueCard && blk.Kind.IssueCard != nil {
			blk.Kind.IssueCard.IssueId = "iss-99"
		}
		blocks = append(blocks, blk)
	}

	st.mu.Lock()
	st.LoadedCustomDoc = true
	st.DocBlocks = blocks
	st.mu.Unlock()
	sh.Navigate(string(state.RouteNotes))

	tt := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Store.Rev.Get()
			st.Render(sh)
		})
	}, 1440, 1200)
	defer tt.Close()
	tt.Frame()

	if len(tt.Untracked()) != 0 {
		t.Fatalf("expected 0 untracked signals, got %v", tt.Untracked())
	}
	if len(tt.StaticEffects()) != 0 {
		t.Fatalf("expected 0 static effects, got %v", tt.StaticEffects())
	}
}

func TestNotesBlockEditorRecursiveToggleIndentTableAndColumns(t *testing.T) {
	st, sh, b := newTestNotesShell(t)
	tr := &blockEditorTestTransport{bundle: protocol.SliceBundle{Seq: 1}}
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}

	child := protocol.DocBlock{
		ID:   "child-1",
		Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Nested body"}},
	}
	children := []protocol.DocBlock{child}
	st.mu.Lock()
	st.LoadedCustomDoc = true
	st.DocBlocks = []protocol.DocBlock{
		{ID: "li-1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: "Item 1"}}},
		{ID: "li-2", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: "Item 2"}}},
		{ID: "tog-1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeToggle, Toggle: &protocol.BlockToggle{Title: "Details"}}, Children: &children},
		{ID: "tbl-1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeTable, Table: &protocol.BlockTable{
			Headers: []string{"Name", "Score"},
			Rows:    [][]string{{"Alpha", "10"}, {"Beta", "20"}},
		}}},
		{ID: "p-left", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Left"}}},
		{ID: "p-right", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Right"}}},
	}
	st.mu.Unlock()

	// 1. Indent & Outdent li-2 under li-1 via blockeditor/note tree ops.
	if !st.indentDocBlockRPC(sh, "note-30", "li-2") {
		t.Fatalf("expected indentDocBlockRPC(li-2) to succeed")
	}
	st.mu.Lock()
	li1 := note.FindBlock(st.DocBlocks, "li-1")
	indented := li1 != nil && li1.Children != nil && len(*li1.Children) == 1 && (*li1.Children)[0].ID == "li-2"
	st.mu.Unlock()
	if !indented {
		t.Fatalf("expected li-2 nested under li-1 after indent")
	}
	if !st.outdentDocBlockRPC(sh, "note-30", "li-2") {
		t.Fatalf("expected outdentDocBlockRPC(li-2) to succeed")
	}

	// 2. Table mutation via doc_ops_table.go (addRow, addCol, setCell).
	st.mutateDocTableRPC(sh, "note-30", "tbl-1", "addRow", 2, 0, nil)
	st.mutateDocTableRPC(sh, "note-30", "tbl-1", "addCol", 2, 0, nil)
	val := "Gamma"
	st.mutateDocTableRPC(sh, "note-30", "tbl-1", "setCell", 2, 0, &val)
	st.mu.Lock()
	tbl := note.FindBlock(st.DocBlocks, "tbl-1")
	rowsCount := len(tbl.Kind.Table.Rows)
	colsCount := len(tbl.Kind.Table.Headers)
	cellVal := tbl.Kind.Table.Rows[2][0]
	st.mu.Unlock()
	if rowsCount != 3 || colsCount != 3 || cellVal != "Gamma" {
		t.Fatalf("expected 3x3 table with Gamma, got %dx%d cell=%q", rowsCount, colsCount, cellVal)
	}

	// 3. 4-edge drag-to-columns via doc_ops_columns.go.
	st.dropDocBlockRPC(sh, "note-30", "p-right", "p-left", bizblock.DropEdgeRight)
	st.mu.Lock()
	hasColumns := false
	for _, blk := range st.DocBlocks {
		if blk.Kind.Type == protocol.BlockKindTypeColumns && blk.Children != nil && len(*blk.Children) == 2 {
			hasColumns = true
			break
		}
	}
	st.mu.Unlock()
	if !hasColumns {
		t.Fatalf("expected dropDocBlockRPC(DropEdgeRight) to wrap p-left and p-right in a 2-column block")
	}

	// 4. Toggle collapse renders cleanly with zero untracked/static-effect leaks.
	tt := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Store.Rev.Get()
			st.Render(sh)
		})
	}, 1440, 1000)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("toggle-chevron-tog-1"); err != nil {
		t.Fatalf("click toggle-chevron-tog-1: %v", err)
	}
	tt.Frame()
	st.mu.Lock()
	tog := note.FindBlock(st.DocBlocks, "tog-1")
	collapsed := tog != nil && tog.Collapsed != nil && *tog.Collapsed
	st.mu.Unlock()
	if !collapsed {
		t.Fatalf("expected tog-1 collapsed after clicking toggle-btn-tog-1")
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("expected clean signals, untracked=%v static=%v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestNotesBlockEditorOverlaysWikilinkLightboxAIImageCoverFocalAndPresent(t *testing.T) {
	st, sh, b := newTestNotesShell(t)
	tr := &blockEditorTestTransport{bundle: protocol.SliceBundle{Seq: 1}}
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}

	st.mu.Lock()
	st.LoadedCustomDoc = true
	st.DocBlocks = []protocol.DocBlock{
		{ID: "s1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 1, Text: "Slide One"}}},
		{ID: "img-ai", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeMedia, Media: &protocol.BlockMedia{MediaKind: protocol.MediaKindImage, Src: ""}}},
		{ID: "pb-1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypePageBreak, PageBreak: &protocol.BlockPageBreak{}}},
		{ID: "s2", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Slide Two"}}},
	}
	ux := st.uxLocked()
	ux.SelectedBlockIDs = map[string]bool{"s1": true, "s2": true}
	ux.LightboxOpen = true
	ux.LightboxBlockID = "img-ai"
	ux.LightboxSrc = "asset/demo.png"
	st.mu.Unlock()

	tt := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Store.Rev.Get()
			st.Render(sh)
		})
	}, 1440, 1200)
	defer tt.Close()
	tt.Frame()

	// 1. VisualReviewLightbox add pin -> persists via EndpointNoteAnnotationUpsert.
	if err := tt.Click("lightbox-add-pin"); err != nil {
		t.Fatalf("click lightbox-add-pin: %v", err)
	}
	tt.Frame()
	tr.mu.Lock()
	annCount := len(tr.annReqs)
	tr.mu.Unlock()
	if annCount != 1 {
		t.Fatalf("expected 1 note.annotation.upsert RPC, got %d", annCount)
	}

	// 2. /image AI generation -> calls EndpointMediaImageCreate and writes media block.
	st.generateAIImageRPC(sh, "note-30", "img-ai", "cyberpunk jiangnan server farm")
	tr.mu.Lock()
	imgCount := len(tr.imgReqs)
	hasMediaOp := slices.Contains(tr.ops, protocol.EndpointMediaImageCreate.Op())
	tr.mu.Unlock()
	if imgCount != 1 || !hasMediaOp {
		t.Fatalf("expected media.image.create RPC, imgCount=%d ops=%v", imgCount, tr.ops)
	}
	st.mu.Lock()
	imgBlk := note.FindBlock(st.DocBlocks, "img-ai")
	imgSrc := ""
	if imgBlk != nil && imgBlk.Kind.Media != nil {
		imgSrc = imgBlk.Kind.Media.Src
	}
	st.mu.Unlock()
	if !strings.Contains(imgSrc, "att-42") {
		t.Fatalf("expected generated attachment src in media block, got %q", imgSrc)
	}

	// 3. Wikilink selection replaces trailing [[query in EditDraft.
	st.EditDraft.Set("See [[arch")
	st.insertWikilinkSelection(sh, "note-30", "[[note:note-arch|Arch]]")
	if got := st.EditDraft.Peek(); !strings.Contains(got, "[[note:note-arch|Arch]]") {
		t.Fatalf("expected wikilink inserted into EditDraft, got %q", got)
	}

	// 4. Cover focal offset controls.
	st.ensureSignalsInitialized()
	st.coverPickerSig.Set(true)
	tt.Frame()
	if err := tt.Click("notes-cover-focal-up"); err != nil {
		t.Fatalf("click notes-cover-focal-up: %v", err)
	}
	tt.Frame()
	st.mu.Lock()
	focal := st.uxLocked().CoverFocalY
	st.mu.Unlock()
	if focal >= 0.5 {
		t.Fatalf("expected CoverFocalY < 0.5 after focal-up, got %v", focal)
	}

	// 5. /present pageBreak slide splitting (2 slides around pb-1).
	st.mu.Lock()
	st.uxLocked().PresentMode = true
	st.uxLocked().PresentSlideIdx = 0
	st.mu.Unlock()
	st.bumpDoc(sh)
	tt.Frame()
	if err := tt.Click("notes-present-next"); err != nil {
		t.Fatalf("click notes-present-next: %v", err)
	}
	tt.Frame()
	st.mu.Lock()
	slideIdx := st.uxLocked().PresentSlideIdx
	st.mu.Unlock()
	if slideIdx != 1 {
		t.Fatalf("expected slide index 1 after notes-present-next, got %d", slideIdx)
	}
	if err := tt.Click("notes-present-exit"); err != nil {
		t.Fatalf("click notes-present-exit: %v", err)
	}
	tt.Frame()

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("expected clean signals, untracked=%v static=%v", tt.Untracked(), tt.StaticEffects())
	}
}
