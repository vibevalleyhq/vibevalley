package note

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/canvas"
)

// DocView projects a Doc note into a typed protocol.DocView.
func (m *NoteManager) DocView(ctx context.Context, noteID protocol.NoteId) (protocol.DocView, error) {
	m.FlushPendingWrites(ctx, noteID)
	row, err := m.row(ctx, noteID)
	if err != nil {
		return protocol.DocView{}, err
	}
	if row.NoteType != protocol.NoteTypeDoc {
		return protocol.DocView{}, noteRefusedErr(fmt.Sprintf("note %q is %s, expected doc", noteID, row.NoteType))
	}
	files, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return protocol.DocView{}, err
	}
	return ProjectDocView(row.ID, row.Title, files), nil
}

// DocApplyOps applies granular DocMutationOps directly onto the CRDT tree/texts and commits atomically.
func (m *NoteManager) DocApplyOps(ctx context.Context, maker Maker, req protocol.NoteDocApplyOpsRequest) (protocol.DocView, error) {
	if len(req.Ops) == 0 {
		return m.DocView(ctx, req.ID)
	}
	m.FlushPendingWrites(ctx, req.ID)
	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return protocol.DocView{}, err
	}
	defer unlock()

	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.DocView{}, err
	}
	if row.NoteType != protocol.NoteTypeDoc {
		return protocol.DocView{}, noteRefusedErr(fmt.Sprintf("note %q is %s, expected doc", req.ID, row.NoteType))
	}
	diskFiles, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return protocol.DocView{}, err
	}
	doc, _, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return protocol.DocView{}, err
	}
	if err := doc.ApplyDocOps(req.Ops); err != nil {
		m.invalidateCollabRoom(row.ID)
		return protocol.DocView{}, err
	}

	blocks := NormalizeDocBlocks(doc.ExportDocBlocks())
	if err := ValidateDocBlocks(blocks); err != nil {
		m.invalidateCollabRoom(row.ID)
		return protocol.DocView{}, err
	}
	docStruct := DocDocument{Version: DocSchemaVersion, Blocks: blocks}
	encoded, err := SerializeDocDocument(&docStruct)
	if err != nil {
		return protocol.DocView{}, err
	}

	enc := protocol.NoteFileEncodingUtf8
	written, err := m.Storage.WriteFiles(string(row.ID), row.NoteType, row.Title, []protocol.NoteFileWriteItem{{
		Path:     DocFilePath,
		Content:  encoded,
		Encoding: &enc,
	}})
	if err != nil {
		m.invalidateCollabRoom(row.ID)
		return protocol.DocView{}, err
	}

	freshDisk := make(map[string][]byte, len(diskFiles)+1)
	maps.Copy(freshDisk, diskFiles)
	freshDisk[DocFilePath] = []byte(encoded)

	at := m.host.Now()
	meta := CommitMetaForMaker(maker, req.Summary, at)
	applyOriginOverride(&meta, req.Origin)
	if _, err := m.finalizeNoteCommit(ctx, row, noteTxCommit{
		doc:                doc,
		finalFiles:         freshDisk,
		commitMeta:         &meta,
		recordHumanTouched: IsUserActor(meta.Author),
		writtenFiles:       written,
		at:                 at,
	}); err != nil {
		m.invalidateCollabRoom(row.ID)
		return protocol.DocView{}, err
	}
	return DocToView(row.ID, row.Title, &docStruct), nil
}

// DocAppendBlock appends a single DocBlock (optionally after req.AfterBlockId).
func (m *NoteManager) DocAppendBlock(ctx context.Context, maker Maker, req protocol.NoteDocAppendBlockRequest) (protocol.DocView, error) {
	return m.DocApplyOps(ctx, maker, protocol.NoteDocApplyOpsRequest{
		ID: req.ID,
		Ops: []protocol.DocMutationOp{{
			Op: protocol.DocMutationOpInsertBlock,
			InsertBlock: &protocol.DocMutationInsertBlock{
				Block:        req.Block,
				AfterBlockId: req.AfterBlockId,
			},
		}},
		Origin: req.Origin,
	})
}

// BaseView projects a Base note into a typed protocol.BaseViewSnapshot.
func (m *NoteManager) BaseView(ctx context.Context, req protocol.BaseViewRequest) (protocol.BaseViewSnapshot, error) {
	m.FlushPendingWrites(ctx, req.ID)
	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.BaseViewSnapshot{}, err
	}
	if row.NoteType != protocol.NoteTypeBase {
		return protocol.BaseViewSnapshot{}, noteRefusedErr(fmt.Sprintf("note %q is %s, expected base", req.ID, row.NoteType))
	}
	files, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return protocol.BaseViewSnapshot{}, err
	}
	return ProjectBaseView(row.ID, files, req)
}

// BaseCreate creates a new Base note from a BaseTemplateKind preset.
func (m *NoteManager) BaseCreate(ctx context.Context, maker Maker, req protocol.BaseCreateRequest) (protocol.Note, error) {
	tpl := protocol.BaseTemplateKindBlank
	if req.Template != nil {
		tpl = *req.Template
	}
	doc := BaseDocumentForTemplate(tpl, req.Title)
	encoded, err := SerializeBaseDocument(&doc)
	if err != nil {
		return protocol.Note{}, err
	}
	return m.Create(ctx, maker, protocol.NoteRequest{
		Title:    req.Title,
		NoteType: protocol.NoteTypeBase,
		ParentId: req.ParentId,
		Content:  &encoded,
		Channel:  req.Channel,
		Issue:    req.Issue,
	})
}

// CanvasAllocateFrame allocates a non-overlapping Frame on a Canvas note and commits to CRDT.
func (m *NoteManager) CanvasAllocateFrame(ctx context.Context, maker Maker, req protocol.NoteCanvasAllocateFrameRequest) (protocol.NoteCanvasFrameResult, error) {
	m.FlushPendingWrites(ctx, req.ID)
	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return protocol.NoteCanvasFrameResult{}, err
	}
	defer unlock()

	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.NoteCanvasFrameResult{}, err
	}
	if row.NoteType != protocol.NoteTypeCanvas {
		return protocol.NoteCanvasFrameResult{}, noteRefusedErr(fmt.Sprintf("note %q is %s, expected canvas", req.ID, row.NoteType))
	}
	diskFiles, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return protocol.NoteCanvasFrameResult{}, err
	}
	doc, _, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return protocol.NoteCanvasFrameResult{}, err
	}

	board := loadBoardFromDisk(diskFiles)
	alloc, err := AllocateFrame(&board, req, newPrefixedID("frame"))
	if err != nil {
		return protocol.NoteCanvasFrameResult{}, err
	}
	if len(alloc.Changed) == 0 {
		return protocol.NoteCanvasFrameResult{
			NoteId:  row.ID,
			Seq:     row.Seq,
			FrameId: alloc.FrameID,
			Title:   req.Title,
			Bounds:  CanvasRectToWire(alloc.Bounds),
		}, nil
	}

	seq, err := m.commitCanvasBoard(ctx, maker, row, doc, diskFiles, &board, alloc.Changed, req.Origin, req.Summary)
	if err != nil {
		return protocol.NoteCanvasFrameResult{}, err
	}
	return protocol.NoteCanvasFrameResult{
		NoteId:  row.ID,
		Seq:     seq,
		FrameId: alloc.FrameID,
		Title:   req.Title,
		Bounds:  CanvasRectToWire(alloc.Bounds),
	}, nil
}

// CanvasDrawFlowchart draws a layered flowchart on a Canvas note and commits to CRDT.
func (m *NoteManager) CanvasDrawFlowchart(ctx context.Context, maker Maker, req protocol.NoteCanvasDrawFlowchartRequest) (protocol.NoteCanvasMutationResult, error) {
	m.FlushPendingWrites(ctx, req.ID)
	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return protocol.NoteCanvasMutationResult{}, err
	}
	defer unlock()

	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.NoteCanvasMutationResult{}, err
	}
	if row.NoteType != protocol.NoteTypeCanvas {
		return protocol.NoteCanvasMutationResult{}, noteRefusedErr(fmt.Sprintf("note %q is %s, expected canvas", req.ID, row.NoteType))
	}
	diskFiles, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return protocol.NoteCanvasMutationResult{}, err
	}
	doc, _, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return protocol.NoteCanvasMutationResult{}, err
	}

	board := loadBoardFromDisk(diskFiles)
	mut, err := DrawFlowchart(&board, req, newPrefixedID)
	if err != nil {
		return protocol.NoteCanvasMutationResult{}, err
	}
	seq, err := m.commitCanvasBoard(ctx, maker, row, doc, diskFiles, &board, mut.Changed, req.Origin, req.Summary)
	if err != nil {
		return protocol.NoteCanvasMutationResult{}, err
	}
	return protocol.NoteCanvasMutationResult{
		NoteId:     row.ID,
		Seq:        seq,
		FrameId:    mut.FrameID,
		CreatedIds: mut.CreatedIDs,
		Bounds:     CanvasRectToWire(mut.Bounds),
	}, nil
}

// CanvasAddSticky places a categorized sticky note on a Canvas note and commits to CRDT.
func (m *NoteManager) CanvasAddSticky(ctx context.Context, maker Maker, req protocol.NoteCanvasAddStickyRequest) (protocol.NoteCanvasMutationResult, error) {
	m.FlushPendingWrites(ctx, req.ID)
	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return protocol.NoteCanvasMutationResult{}, err
	}
	defer unlock()

	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.NoteCanvasMutationResult{}, err
	}
	if row.NoteType != protocol.NoteTypeCanvas {
		return protocol.NoteCanvasMutationResult{}, noteRefusedErr(fmt.Sprintf("note %q is %s, expected canvas", req.ID, row.NoteType))
	}
	diskFiles, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return protocol.NoteCanvasMutationResult{}, err
	}
	doc, _, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return protocol.NoteCanvasMutationResult{}, err
	}

	board := loadBoardFromDisk(diskFiles)
	mut, err := AddSticky(&board, req, newPrefixedID("sticky"))
	if err != nil {
		return protocol.NoteCanvasMutationResult{}, err
	}
	seq, err := m.commitCanvasBoard(ctx, maker, row, doc, diskFiles, &board, mut.Changed, req.Origin, req.Summary)
	if err != nil {
		return protocol.NoteCanvasMutationResult{}, err
	}
	return protocol.NoteCanvasMutationResult{
		NoteId:     row.ID,
		Seq:        seq,
		FrameId:    mut.FrameID,
		CreatedIds: mut.CreatedIDs,
		Bounds:     CanvasRectToWire(mut.Bounds),
	}, nil
}

func loadBoardFromDisk(diskFiles map[string][]byte) canvas.BoardDoc {
	if raw, ok := diskFiles[BoardFilePath]; ok && utf8.Valid(raw) {
		if parsed, err := canvas.ParseBoardJSON(string(raw)); err == nil {
			return parsed
		}
	}
	return canvas.DefaultBoardDoc()
}

func (m *NoteManager) commitCanvasBoard(
	ctx context.Context,
	maker Maker,
	row *NoteRow,
	doc *CollabDoc,
	diskFiles map[string][]byte,
	board *canvas.BoardDoc,
	changed []ElementPatch,
	origin *string,
	summary *string,
) (int64, error) {
	if err := SyncCanvasPatchesIntoDoc(doc, board, changed); err != nil {
		m.invalidateCollabRoom(row.ID)
		return 0, internalErr("sync canvas patches into collab doc", err)
	}
	encoded, err := canvas.EncodeBoardJSON(board)
	if err != nil {
		return 0, internalErr("encode board.json", err)
	}
	enc := protocol.NoteFileEncodingUtf8
	written, err := m.Storage.WriteFiles(string(row.ID), row.NoteType, row.Title, []protocol.NoteFileWriteItem{{
		Path:     BoardFilePath,
		Content:  encoded,
		Encoding: &enc,
	}})
	if err != nil {
		m.invalidateCollabRoom(row.ID)
		return 0, err
	}
	freshDisk := make(map[string][]byte, len(diskFiles)+1)
	maps.Copy(freshDisk, diskFiles)
	freshDisk[BoardFilePath] = []byte(encoded)
	at := m.host.Now()
	meta := CommitMetaForMaker(maker, summary, at)
	applyOriginOverride(&meta, origin)
	edited, err := m.finalizeNoteCommit(ctx, row, noteTxCommit{
		doc:                doc,
		finalFiles:         freshDisk,
		commitMeta:         &meta,
		recordHumanTouched: IsUserActor(meta.Author),
		writtenFiles:       written,
		at:                 at,
	})
	if err != nil {
		m.invalidateCollabRoom(row.ID)
		return 0, err
	}
	return edited.seq, nil
}

// UpsertAnnotation upserts a non-destructive MediaAnnotation on a Doc block or Media note.
func (m *NoteManager) UpsertAnnotation(ctx context.Context, maker Maker, req protocol.NoteAnnotationUpsertRequest) (protocol.NoteAnnotationMutationResult, error) {
	m.FlushPendingWrites(ctx, req.ID)
	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return protocol.NoteAnnotationMutationResult{}, err
	}
	defer unlock()

	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.NoteAnnotationMutationResult{}, err
	}
	diskFiles, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return protocol.NoteAnnotationMutationResult{}, err
	}
	doc, _, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return protocol.NoteAnnotationMutationResult{}, err
	}

	at := m.host.Now()
	genID := newPrefixedID("ann")
	var targetPath, encoded string
	var anns []protocol.MediaAnnotation

	switch row.NoteType {
	case protocol.NoteTypeDoc:
		if req.BlockId == nil || strings.TrimSpace(*req.BlockId) == "" {
			return protocol.NoteAnnotationMutationResult{}, invalidInputErr("blockId is required for doc note annotations", nil)
		}
		rawDoc := string(diskFiles[DocFilePath])
		parsedDoc, err := ParseDocDocument(rawDoc)
		if err != nil {
			return protocol.NoteAnnotationMutationResult{}, err
		}
		_, list, err := UpsertDocBlockAnnotation(parsedDoc.Blocks, strings.TrimSpace(*req.BlockId), req.Annotation, genID, at)
		if err != nil {
			return protocol.NoteAnnotationMutationResult{}, err
		}
		encoded, err = SerializeDocDocument(&parsedDoc)
		if err != nil {
			return protocol.NoteAnnotationMutationResult{}, err
		}
		if err := doc.SyncDocBlocks(parsedDoc.Blocks); err != nil {
			return protocol.NoteAnnotationMutationResult{}, err
		}
		targetPath = DocFilePath
		anns = list
	case protocol.NoteTypeMedia:
		rawMedia := string(diskFiles[MediaFilePath])
		var err error
		encoded, _, anns, err = UpsertMediaDocAnnotation(rawMedia, req.BlockId, req.Annotation, genID, at)
		if err != nil {
			return protocol.NoteAnnotationMutationResult{}, err
		}
		if err := upsertSingleFileInDoc(doc, MediaFilePath, "application/json", []byte(encoded)); err != nil {
			return protocol.NoteAnnotationMutationResult{}, err
		}
		targetPath = MediaFilePath
	default:
		return protocol.NoteAnnotationMutationResult{}, noteRefusedErr("annotations are supported only on doc and media notes")
	}

	enc := protocol.NoteFileEncodingUtf8
	written, err := m.Storage.WriteFiles(string(row.ID), row.NoteType, row.Title, []protocol.NoteFileWriteItem{{
		Path:     targetPath,
		Content:  encoded,
		Encoding: &enc,
	}})
	if err != nil {
		return protocol.NoteAnnotationMutationResult{}, err
	}
	freshDisk := make(map[string][]byte, len(diskFiles)+1)
	maps.Copy(freshDisk, diskFiles)
	freshDisk[targetPath] = []byte(encoded)

	summary := "Upsert annotation"
	meta := CommitMetaForMaker(maker, &summary, at)
	applyOriginOverride(&meta, req.Origin)
	if _, err := m.finalizeNoteCommit(ctx, row, noteTxCommit{
		doc:                doc,
		finalFiles:         freshDisk,
		commitMeta:         &meta,
		recordHumanTouched: IsUserActor(meta.Author),
		writtenFiles:       written,
		at:                 at,
	}); err != nil {
		m.invalidateCollabRoom(row.ID)
		return protocol.NoteAnnotationMutationResult{}, err
	}

	return protocol.NoteAnnotationMutationResult{
		NoteId:      row.ID,
		BlockId:     req.BlockId,
		Annotations: anns,
		Summary:     SummarizeAnnotations(anns),
	}, nil
}

// UnfurlEmbed unfurls an external URL with SSRF protection and bounded TTL caching.
func (m *NoteManager) UnfurlEmbed(ctx context.Context, rawURL string) (protocol.EmbedMeta, error) {
	return m.Embed.Unfurl(ctx, rawURL)
}
