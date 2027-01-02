package note

import (
	"context"
	"fmt"
	"maps"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// DocView projects a Doc note into a typed protocol.DocView.
func (m *Service) DocView(ctx context.Context, noteID protocol.NoteId) (protocol.DocView, error) {
	m.FlushPendingWrites(ctx, noteID)
	row, err := m.row(ctx, noteID)
	if err != nil {
		return protocol.DocView{}, err
	}
	if row.NoteType != protocol.NoteTypeDoc {
		return protocol.DocView{}, noteRefusedErr(fmt.Sprintf("note %q is %s, expected doc", noteID, row.NoteType))
	}
	if err := m.ensureLiveDirectory(ctx, row); err != nil {
		return protocol.DocView{}, err
	}
	files, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return protocol.DocView{}, err
	}
	if _, ok := files[DocFilePath]; !ok {
		return protocol.DocView{}, noteNotFoundErr(fmt.Sprintf("file %q not found in note %q", DocFilePath, row.Title))
	}
	return projectDocView(row.ID, row.Title, files), nil
}

// DocApplyOps applies granular DocMutationOps directly onto the CRDT tree/texts and commits atomically.
func (m *Service) DocApplyOps(ctx context.Context, maker Maker, req protocol.NoteDocApplyOpsRequest) (protocol.DocView, error) {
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

	blocks := normalizeDocBlocks(doc.ExportDocBlocks())
	if err := validateDocBlocks(blocks); err != nil {
		m.invalidateCollabRoom(row.ID)
		return protocol.DocView{}, err
	}
	docStruct := DocDocument{Version: DocSchemaVersion, Blocks: blocks}
	encoded, err := serializeDocDocument(&docStruct)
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
	return docToView(row.ID, row.Title, &docStruct), nil
}

// DocAppendBlock appends a single DocBlock (optionally after req.AfterBlockId).
func (m *Service) DocAppendBlock(ctx context.Context, maker Maker, req protocol.NoteDocAppendBlockRequest) (protocol.DocView, error) {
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
func (m *Service) BaseView(ctx context.Context, req protocol.BaseViewRequest) (protocol.BaseViewSnapshot, error) {
	m.FlushPendingWrites(ctx, req.ID)
	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.BaseViewSnapshot{}, err
	}
	if row.NoteType != protocol.NoteTypeBase {
		return protocol.BaseViewSnapshot{}, noteRefusedErr(fmt.Sprintf("note %q is %s, expected base", req.ID, row.NoteType))
	}
	if err := m.ensureLiveDirectory(ctx, row); err != nil {
		return protocol.BaseViewSnapshot{}, err
	}
	files, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return protocol.BaseViewSnapshot{}, err
	}
	return projectBaseView(row.ID, files, req)
}

// UpsertAnnotation upserts a non-destructive MediaAnnotation on a Doc block or Media note.
func (m *Service) UpsertAnnotation(ctx context.Context, maker Maker, req protocol.NoteAnnotationUpsertRequest) (protocol.NoteAnnotationMutationResult, error) {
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
		_, list, err := upsertDocBlockAnnotation(parsedDoc.Blocks, strings.TrimSpace(*req.BlockId), req.Annotation, genID, at)
		if err != nil {
			return protocol.NoteAnnotationMutationResult{}, err
		}
		encoded, err = serializeDocDocument(&parsedDoc)
		if err != nil {
			return protocol.NoteAnnotationMutationResult{}, err
		}
		if err := doc.SyncDocBlocks(parsedDoc.Blocks); err != nil {
			return protocol.NoteAnnotationMutationResult{}, err
		}
		targetPath = DocFilePath
		anns = list
	case protocol.NoteTypeMedia:
		rawMedia := string(diskFiles[mediaFilePath])
		var err error
		encoded, _, anns, err = upsertMediaDocAnnotation(rawMedia, req.BlockId, req.Annotation, genID, at)
		if err != nil {
			return protocol.NoteAnnotationMutationResult{}, err
		}
		if err := upsertSingleFileInDoc(doc, mediaFilePath, "application/json", []byte(encoded)); err != nil {
			return protocol.NoteAnnotationMutationResult{}, err
		}
		targetPath = mediaFilePath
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
		Summary:     summarizeAnnotations(anns),
	}, nil
}

// UnfurlEmbed unfurls an external URL with SSRF protection and bounded TTL caching.
func (m *Service) UnfurlEmbed(ctx context.Context, rawURL string) (protocol.EmbedMeta, error) {
	return m.Embed.Unfurl(ctx, rawURL)
}
