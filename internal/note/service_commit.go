package note

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/canvas"
	"vibevalley.dev/vibevalley/pkg/crdt"
)

const assetSentinelPrefix = "__vvAssetSha256:"

type noteTxContext struct {
	row          NoteRow
	diskFiles    map[string][]byte
	doc          *CollabDoc
	bootstrapped bool
	at           int64
}

type noteTxCommit struct {
	doc                *CollabDoc
	finalFiles         map[string][]byte
	commitMeta         *crdt.CommitMeta // non-nil when Commit() should be called
	alreadyFrontiers   string
	alreadyActor       string
	alreadyOrigin      string
	newTitle           *string
	recordHumanTouched bool
	writtenFiles       []protocol.NoteFileMeta
	deletedPaths       []string
	acceptedSuggestion *AcceptedSuggestionRef
	at                 int64
}

type committedEdit struct {
	seq       int64
	frontiers string
	files     []protocol.NoteFileMeta
	deleted   []string
}

func applyOriginOverride(meta *crdt.CommitMeta, rawOrigin *string) {
	if rawOrigin == nil {
		return
	}
	origin := strings.TrimSpace(*rawOrigin)
	if origin == "" {
		return
	}
	meta.Origin = origin
	if rest, ok := strings.CutPrefix(origin, "agent:"); ok {
		if actor := strings.TrimSpace(rest); actor != "" {
			meta.Author = actor
			meta.Agent = &actor
		}
	} else if IsUserActor(origin) {
		meta.Author = NoteUserOrigin
		meta.Agent = nil
	}
}

func guessMIME(path string, data []byte) string {
	inferred := InferMIME(path)
	if inferred != "application/octet-stream" {
		return inferred
	}
	if utf8.Valid(data) {
		return "text/plain; charset=utf-8"
	}
	return inferred
}

func upsertAssetRefInDoc(doc *CollabDoc, path, mime, hash string) error {
	return doc.UpsertStoreEntry(path, "text", mime, assetSentinelPrefix+hash)
}

func upsertSingleFileInDoc(doc *CollabDoc, path, mime string, data []byte) error {
	if (IsTextMIME(mime) || !strings.HasPrefix(path, "asset/")) && utf8.Valid(data) {
		text := string(data)
		switch path {
		case DocFilePath:
			if parsedDoc, err := ParseDocDocument(text); err == nil {
				if err := doc.SyncDocBlocks(parsedDoc.Blocks); err != nil {
					return internalErr("collab sync doc blocks", err)
				}
				return doc.Raw().EntrySetMeta(path, "projected", mime)
			}
		case BoardFilePath:
			if parsedBoard, err := canvas.ParseBoardJSON(text); err == nil {
				if err := SyncCanvasFullIntoDoc(doc, &parsedBoard); err != nil {
					return internalErr("collab sync canvas elements", err)
				}
				return doc.Raw().EntrySetMeta(path, "projected", mime)
			}
		}
		kind := "text"
		if strings.HasSuffix(strings.ToLower(path), ".json") {
			kind = "json"
		}
		return doc.UpsertStoreEntry(path, kind, mime, text)
	}
	return upsertAssetRefInDoc(doc, path, mime, SHA256Hex(data))
}

func ingestFilesIntoDoc(doc *CollabDoc, files map[string][]byte, existingPaths map[string]struct{}) error {
	for deletedPath := range existingPaths {
		if _, exists := files[deletedPath]; !exists {
			_ = doc.DeleteStoreEntry(deletedPath)
		}
	}
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if err := upsertSingleFileInDoc(doc, p, guessMIME(p, files[p]), files[p]); err != nil {
			return err
		}
	}
	return nil
}

// SnapshotFromMarkdownSeed materializes a canonical CRDT CollabDoc snapshot from a legacy migration markdown seed payload.
func SnapshotFromMarkdownSeed(noteType protocol.NoteType, title, rawPayload string, at int64) ([]byte, error) {
	md := rawPayload
	if trimmed := strings.TrimSpace(rawPayload); strings.HasPrefix(trimmed, "{") {
		var envelope struct {
			Markdown string `json:"markdown"`
			Content  string `json:"content"`
		}
		if err := json.Unmarshal([]byte(trimmed), &envelope); err == nil {
			if envelope.Markdown != "" {
				md = envelope.Markdown
			} else if envelope.Content != "" {
				md = envelope.Content
			}
		}
	}
	entryPath := protocol.TypeSpec(noteType).EntryPath
	content := MarkdownEntryContent(noteType, title, md)
	doc := NewCollabDoc()
	if err := ingestFilesIntoDoc(doc, map[string][]byte{entryPath: []byte(content)}, nil); err != nil {
		return nil, err
	}
	summary := "Upgrade markdown seed"
	if err := doc.Commit(crdt.CommitMeta{Author: "system", Origin: "migration_0014", Summary: &summary, At: at}); err != nil {
		return nil, err
	}
	return doc.ExportSnapshot()
}

// loadOrBootstrapDoc loads the hot CollabDoc from LRU cache or SQLite snapshot.
// If SQLite has no snapshot or holds a legacy Rust Loro binary blob that kit/crdt cannot decode,
// it seamlessly cold-boot seeds a fresh kit/crdt CollabDoc from the on-disk directory files!
func (m *NoteManager) loadOrBootstrapDoc(
	ctx context.Context,
	row *NoteRow,
	diskFiles map[string][]byte,
) (*CollabDoc, bool, error) {
	now := m.host.Now()
	return m.collabCache.GetOrLoad(string(row.ID), now, func() (*CollabDoc, bool, error) {
		snapBytes, ok, err := m.collab.CollabSnapshot(ctx, row.ID)
		if err != nil {
			return nil, false, err
		}
		if ok && len(snapBytes) > 0 {
			if cd, decErr := CollabDocFromSnapshot(snapBytes); decErr == nil {
				return cd, false, nil
			}
			// Legacy Rust Loro snapshot or corrupt bytes -> fall through to seamless cold-boot seed from disk!
		}
		seeded, err := SeedCollabDocFromFiles(row.NoteType, diskFiles, row.ByID, now)
		if err != nil {
			return nil, false, internalErr("cold-boot seed collab doc", err)
		}
		return seeded, true, nil
	})
}

func (m *NoteManager) invalidateCollabRoom(noteID protocol.NoteId) {
	m.collabCache.Invalidate(string(noteID))
}

func (m *NoteManager) cacheCreatedDoc(noteID protocol.NoteId, doc *CollabDoc, nowMS int64) {
	m.collabCache.Insert(string(noteID), doc, nowMS)
}

func (m *NoteManager) finalizeNoteCommit(ctx context.Context, row *NoteRow, commit noteTxCommit) (committedEdit, error) {
	ty := row.NoteType
	var frontiersB64, actor, origin string
	if commit.commitMeta != nil {
		if err := commit.doc.Commit(*commit.commitMeta); err != nil {
			return committedEdit{}, internalErr("collab commit", err)
		}
		frontiersB64 = crdt.EncodeFrontiers(commit.doc.Frontiers())
		actor = commit.commitMeta.Author
		origin = commit.commitMeta.Origin
	} else {
		frontiersB64 = commit.alreadyFrontiers
		actor = commit.alreadyActor
		origin = commit.alreadyOrigin
	}

	m.collabCache.MarkDirty(string(row.ID), commit.at)
	prepared, err := m.collabCache.PrepareFlush(string(row.ID), FlushModeFullOrCompact)
	if err != nil {
		return committedEdit{}, internalErr("collab prepare flush", err)
	}
	var docBytes []byte
	compacted := false
	var flushedVV *crdt.VersionVector
	if prepared != nil {
		if len(prepared.Snapshot) > 0 {
			docBytes = prepared.Snapshot
		} else {
			docBytes, err = commit.doc.ExportSnapshot()
			if err != nil {
				return committedEdit{}, internalErr("export collab snapshot", err)
			}
		}
		compacted = prepared.Compacted
		vv := prepared.VersionVector
		flushedVV = &vv
	} else {
		docBytes, err = commit.doc.ExportSnapshot()
		if err != nil {
			return committedEdit{}, internalErr("export collab snapshot", err)
		}
	}

	newSeq := row.Seq + 1
	writtenPaths := make([]string, len(commit.writtenFiles))
	for i, fm := range commit.writtenFiles {
		writtenPaths[i] = fm.Path
	}
	effectiveTitle := row.Title
	if commit.newTitle != nil {
		effectiveTitle = *commit.newTitle
	}

	parsedLinks := ExtractNoteParsedLinks(row.ID, effectiveTitle, ty, commit.finalFiles)
	preview := ExtractNotePreview(ty, commit.finalFiles)
	acceptance := AcceptanceProgressOfFiles(ty, commit.finalFiles)

	frontiersCopy := frontiersB64
	dirtyIssue, err := m.host.CommitNoteEdit(ctx, NoteCommitInput{
		NoteID:             row.ID,
		NoteType:           ty,
		NewSeq:             newSeq,
		NewTitle:           commit.newTitle,
		DocSnapshot:        docBytes,
		Actor:              actor,
		RecordHumanTouched: commit.recordHumanTouched,
		Frontiers:          &frontiersCopy,
		WrittenPaths:       writtenPaths,
		DeletedPaths:       commit.deletedPaths,
		ParsedLinks:        parsedLinks,
		HasParsedLinks:     true,
		Preview:            &preview,
		Acceptance:         acceptance,
		AcceptedSuggestion: commit.acceptedSuggestion,
		At:                 commit.at,
	})
	if err != nil {
		return committedEdit{}, err
	}

	if flushedVV != nil {
		if compacted {
			_, _ = m.collabCache.MarkFlushedAndShrink(string(row.ID), *flushedVV, docBytes, commit.at)
		} else {
			m.collabCache.MarkFlushed(string(row.ID), *flushedVV, false, commit.at)
		}
	}

	mask := protocol.SliceMaskCollab
	if dirtyIssue {
		mask = mask.Union(protocol.SliceMaskBoard)
	}
	m.host.MarkDirty(mask)

	originCopy := origin
	fCopy := frontiersB64
	m.emitChange(row.ID, protocol.NoteEvent{
		Tag: protocol.NoteEventTagFiles,
		Files: &protocol.NoteEventFiles{
			Seq:       newSeq,
			Files:     commit.writtenFiles,
			Deleted:   commit.deletedPaths,
			Origin:    &originCopy,
			Frontiers: &fCopy,
		},
	})

	return committedEdit{
		seq:       newSeq,
		frontiers: frontiersB64,
		files:     commit.writtenFiles,
		deleted:   commit.deletedPaths,
	}, nil
}

// ExtractNoteParsedLinks extracts outgoing cross-entity links from any of the 4 NoteType primitives.
func ExtractNoteParsedLinks(noteID protocol.NoteId, title string, ty protocol.NoteType, files map[string][]byte) []protocol.NoteLinkRef {
	var links []protocol.NoteLinkRef
	links = append(links, ExtractMarkdownLinks(title)...)
	switch ty {
	case protocol.NoteTypeDoc:
		if raw, ok := files[DocFilePath]; ok && utf8.Valid(raw) {
			if doc, err := ParseDocDocument(string(raw)); err == nil {
				links = append(links, ExtractDocLinks(doc.Blocks)...)
			}
		}
	case protocol.NoteTypeBase:
		links = append(links, ExtractBaseLinks(files)...)
	case protocol.NoteTypeMedia:
		if raw, ok := files[MediaFilePath]; ok && utf8.Valid(raw) {
			if doc, err := ParseMediaDocument(string(raw)); err == nil {
				links = append(links, ExtractMediaLinks(&doc)...)
			}
		}
	case protocol.NoteTypeCanvas:
		if raw, ok := files[BoardFilePath]; ok && utf8.Valid(raw) {
			if board, err := canvas.ParseBoardJSON(string(raw)); err == nil {
				for i := range board.Elements {
					el := &board.Elements[i]
					links = append(links, ExtractMarkdownLinks(el.DisplayTitle())...)
					if s, ok := el.Kind.(*canvas.ShapeElement); ok && s.Body != "" {
						links = append(links, ExtractMarkdownLinks(s.Body)...)
					}
				}
			}
		}
	}
	deduped := DedupLinks(links)
	// Filter out self-links to this note.
	out := make([]protocol.NoteLinkRef, 0, len(deduped))
	for _, l := range deduped {
		if l.Kind == protocol.EntityKindNote && l.ID == string(noteID) {
			continue
		}
		out = append(out, l)
	}
	return out
}

func syncManifestTitleRaw(existing []byte, ty protocol.NoteType, title string) ([]byte, error) {
	if !utf8.Valid(existing) {
		return existing, nil
	}
	manifest, err := ParseManifest(string(existing))
	if err != nil {
		return existing, nil
	}
	manifest.Title = title
	manifest.NoteType = ty
	encoded, err := SerializeManifest(&manifest)
	if err != nil {
		return nil, err
	}
	return []byte(encoded), nil
}

// projectSnapshotToFiles converts a crdt.DocSnapshot into a complete file map (path -> bytes),
// hydrating projected structure/doc.json and structure/board.json cleanly.
func projectSnapshotToFiles(noteType protocol.NoteType, snap crdt.DocSnapshot, existingDisk map[string][]byte) map[string][]byte {
	files := make(map[string][]byte)
	for _, entry := range snap.StoreEntries {
		if strings.HasPrefix(entry.Content, assetSentinelPrefix) {
			if prev, ok := existingDisk[entry.Path]; ok {
				files[entry.Path] = prev
			}
			continue
		}
		if entry.Kind == "projected" {
			continue
		}
		files[entry.Path] = []byte(entry.Content)
	}
	if noteType == protocol.NoteTypeDoc {
		blocks := DocBlocksFromSnapshot(snap)
		doc := DocDocument{Version: DocSchemaVersion, Blocks: blocks}
		if encoded, err := SerializeDocDocument(&doc); err == nil {
			files[DocFilePath] = []byte(encoded)
		}
	}
	if noteType == protocol.NoteTypeCanvas {
		if board, ok := ProjectCanvasFromSnapshot(snap); ok {
			if encoded, err := canvas.EncodeBoardJSON(board); err == nil {
				files[BoardFilePath] = []byte(encoded)
			}
		}
	}
	// Preserve binary asset files present on disk that aren't in StoreEntries.
	for path, data := range existingDisk {
		if strings.HasPrefix(path, "asset/") {
			if _, ok := files[path]; !ok {
				files[path] = data
			}
		}
	}
	if _, hasManifest := files[ManifestFile]; !hasManifest {
		if prev, ok := existingDisk[ManifestFile]; ok {
			files[ManifestFile] = prev
		}
	}
	return files
}

func formatSnapshotJSON(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal json: %w", err)
	}
	return append(b, '\n'), nil
}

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

// ListFiles flushes pending writes and lists managed files for req.ID.
func (m *NoteManager) ListFiles(ctx context.Context, req protocol.NoteFileListRequest) (protocol.NoteFileListResult, error) {
	m.FlushPendingWrites(ctx, req.ID)
	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.NoteFileListResult{}, err
	}
	prefix := ""
	if req.Prefix != nil {
		prefix = *req.Prefix
	}
	files, err := m.Storage.ListFiles(string(row.ID), prefix)
	if err != nil {
		return protocol.NoteFileListResult{}, err
	}
	return protocol.NoteFileListResult{
		NoteId: row.ID,
		Seq:    row.Seq,
		Files:  files,
	}, nil
}

// GetFile reads one managed file from live storage or an immutable version snapshot.
func (m *NoteManager) GetFile(ctx context.Context, req protocol.NoteFileGetRequest) (protocol.NoteFileContent, error) {
	if req.Version == nil {
		m.FlushPendingWrites(ctx, req.ID)
	}
	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.NoteFileContent{}, err
	}
	var storageID *string
	if req.Version != nil {
		ver, err := m.host.GetVersion(ctx, row.ID, *req.Version)
		if err != nil {
			return protocol.NoteFileContent{}, err
		}
		if ver == nil {
			return protocol.NoteFileContent{}, noteNotFoundErr(
				fmt.Sprintf("version %d of note %q not found (latest %d)", *req.Version, row.Title, row.Version),
			)
		}
		storageID = &ver.StorageID
	}
	return m.Storage.ReadFile(string(row.ID), row.Title, req.Path, storageID)
}

// WriteFilesWithMeta writes files atomically, coalescing rapid same-origin writes via OriginWriteBatcher
// and diverting agent overwrites of human-touched paths into note_suggestions.
func (m *NoteManager) WriteFilesWithMeta(
	ctx context.Context,
	maker Maker,
	req protocol.NoteFileWriteRequest,
	meta crdt.CommitMeta,
) (protocol.NoteFileWriteResult, error) {
	if len(req.Files) == 0 {
		return protocol.NoteFileWriteResult{}, noteRefusedErr("No files supplied")
	}
	normalized := make([]protocol.NoteFileWriteItem, len(req.Files))
	batchable := req.Announce == nil || !*req.Announce
	for i, item := range req.Files {
		item.Path = strings.TrimSpace(item.Path)
		if _, err := ValidateNotePath(item.Path); err != nil {
			return protocol.NoteFileWriteResult{}, noteRefusedErr(err.Error())
		}
		if item.ExpectedHash != nil {
			batchable = false
		}
		normalized[i] = item
	}

	effectiveMeta := meta.Clone()
	applyOriginOverride(&effectiveMeta, req.Origin)
	if req.Summary != nil {
		effectiveMeta.Summary = req.Summary
	}

	key := batchKey{noteID: req.ID, origin: effectiveMeta.Origin}
	window := m.writeBatcher.Window()
	if batchable && window > 0 && m.host.Tasks() != nil {
		ch, isNew, hitCap := m.writeBatcher.enqueue(key, maker, effectiveMeta, normalized)
		if hitCap {
			m.flushBatchBucket(ctx, key)
		} else if isNew {
			m.spawnBatchFlushTimer(key, window)
		}
		select {
		case res := <-ch:
			return res.res, res.err
		case <-ctx.Done():
			return protocol.NoteFileWriteResult{}, ctx.Err()
		}
	}

	m.flushBatchBucket(ctx, key)
	originCopy := effectiveMeta.Origin
	normReq := protocol.NoteFileWriteRequest{
		ID:       req.ID,
		Files:    normalized,
		Origin:   &originCopy,
		Summary:  effectiveMeta.Summary,
		Announce: req.Announce,
	}
	return m.executeWriteFilesNow(ctx, maker, normReq, effectiveMeta)
}

func (m *NoteManager) spawnBatchFlushTimer(key batchKey, window time.Duration) {
	tasks := m.host.Tasks()
	if tasks == nil {
		return
	}
	tasks.Go("note-batch-flush", func(tctx context.Context) {
		timer := time.NewTimer(window)
		defer timer.Stop()
		select {
		case <-timer.C:
			m.flushBatchBucket(tctx, key)
		case <-tctx.Done():
			m.flushBatchBucket(context.Background(), key)
		}
	})
}

func (m *NoteManager) flushBatchBucket(ctx context.Context, key batchKey) {
	batch, ok := m.writeBatcher.takeBucket(key)
	if !ok {
		return
	}
	originCopy := batch.meta.Origin
	req := protocol.NoteFileWriteRequest{
		ID:      key.noteID,
		Files:   batch.items,
		Origin:  &originCopy,
		Summary: batch.meta.Summary,
	}
	res, err := m.executeWriteFilesNow(ctx, batch.maker, req, batch.meta)
	for _, w := range batch.waiters {
		w <- writeBatchResult{res: res, err: err}
		close(w)
	}
}

// FlushPendingWrites flushes all queued OriginWriteBatcher buckets for noteID.
func (m *NoteManager) FlushPendingWrites(ctx context.Context, noteID protocol.NoteId) {
	buckets := m.writeBatcher.takeNoteBuckets(noteID)
	for _, entry := range buckets {
		originCopy := entry.batch.meta.Origin
		req := protocol.NoteFileWriteRequest{
			ID:      entry.key.noteID,
			Files:   entry.batch.items,
			Origin:  &originCopy,
			Summary: entry.batch.meta.Summary,
		}
		res, err := m.executeWriteFilesNow(ctx, entry.batch.maker, req, entry.batch.meta)
		for _, w := range entry.batch.waiters {
			w <- writeBatchResult{res: res, err: err}
			close(w)
		}
	}
}

// FlushAllPendingWrites flushes all queued OriginWriteBatcher buckets across all notes.
func (m *NoteManager) FlushAllPendingWrites(ctx context.Context) {
	buckets := m.writeBatcher.takeAllBuckets()
	for _, entry := range buckets {
		originCopy := entry.batch.meta.Origin
		req := protocol.NoteFileWriteRequest{
			ID:      entry.key.noteID,
			Files:   entry.batch.items,
			Origin:  &originCopy,
			Summary: entry.batch.meta.Summary,
		}
		res, err := m.executeWriteFilesNow(ctx, entry.batch.maker, req, entry.batch.meta)
		for _, w := range entry.batch.waiters {
			w <- writeBatchResult{res: res, err: err}
			close(w)
		}
	}
}

func (m *NoteManager) executeWriteFilesNow(
	ctx context.Context,
	maker Maker,
	req protocol.NoteFileWriteRequest,
	meta crdt.CommitMeta,
) (protocol.NoteFileWriteResult, error) {
	if len(req.Files) == 0 {
		return protocol.NoteFileWriteResult{}, noteRefusedErr("No files supplied")
	}
	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return protocol.NoteFileWriteResult{}, err
	}
	defer unlock()

	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.NoteFileWriteResult{}, err
	}
	diskFiles, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return protocol.NoteFileWriteResult{}, err
	}
	doc, _, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return protocol.NoteFileWriteResult{}, err
	}
	at := m.host.Now()

	// Human-touch anti-overwrite flow: if an agent writes to a text path previously edited by a human,
	// divert the edit into an open Suggestion instead of clobbering human work.
	humanTouched := make(map[string]struct{}, len(row.HumanTouchedPaths))
	for _, p := range row.HumanTouchedPaths {
		if p != ManifestFile {
			humanTouched[p] = struct{}{}
		}
	}
	originIsUser := req.Origin != nil && IsUserActor(*req.Origin)
	isAgent := !IsUserActor(maker.By) && !originIsUser

	var directItems []protocol.NoteFileWriteItem
	var diverted []protocol.Suggestion
	for _, item := range req.Files {
		item.Path = strings.TrimSpace(item.Path)
		if _, err := ValidateNotePath(item.Path); err != nil {
			return protocol.NoteFileWriteResult{}, noteRefusedErr(err.Error())
		}
		_, touched := humanTouched[item.Path]
		isBase64 := item.Encoding != nil && *item.Encoding == protocol.NoteFileEncodingBase64
		if isAgent && touched && !isBase64 {
			var baseHash *string
			if prev, ok := diskFiles[item.Path]; ok {
				h := SHA256Hex(prev)
				baseHash = &h
			}
			summary := req.Summary
			if summary == nil {
				summary = meta.Summary
			}
			contentCopy := item.Content
			sug := protocol.Suggestion{
				ID:       protocol.SuggestionId(newPrefixedID("sug")),
				NoteId:   row.ID,
				Path:     item.Path,
				Author:   maker.By,
				BaseRev:  row.Seq,
				BaseHash: baseHash,
				Change: protocol.SuggestionChange{
					Content: &contentCopy,
					Summary: summary,
				},
				Status:    protocol.SuggestionStatusOpen,
				CreatedAt: at,
			}
			originCopy := meta.Origin
			if err := m.collab.AddSuggestion(ctx, StoredSuggestion{
				Wire:   sug,
				Origin: &originCopy,
			}); err != nil {
				return protocol.NoteFileWriteResult{}, err
			}
			diverted = append(diverted, sug)
		} else {
			directItems = append(directItems, item)
		}
	}

	if len(diverted) > 0 {
		stored, err := m.collab.StoredSuggestions(ctx, row.ID, 1000)
		if err == nil {
			all := make([]protocol.Suggestion, len(stored))
			for i, s := range stored {
				all[i] = s.Wire
			}
			m.emitSuggestions(row.ID, all)
		}
	}

	if len(directItems) == 0 {
		return protocol.NoteFileWriteResult{
			NoteId:      row.ID,
			Seq:         row.Seq,
			Files:       []protocol.NoteFileMeta{},
			Suggestions: &diverted,
		}, nil
	}

	// Enforce acceptance table lock invariants when writing structure/base.json.
	for i := range directItems {
		isBase64 := directItems[i].Encoding != nil && *directItems[i].Encoding == protocol.NoteFileEncodingBase64
		if directItems[i].Path == BaseFilePath && !isBase64 {
			settled, err := m.settleAcceptanceFile(ctx, maker, row.ID, row.NoteType, diskFiles, []byte(directItems[i].Content))
			if err != nil {
				return protocol.NoteFileWriteResult{}, err
			}
			if settled != nil {
				directItems[i].Content = *settled
			}
		}
	}

	writtenMetas, err := m.Storage.WriteFiles(string(row.ID), row.NoteType, row.Title, directItems)
	if err != nil {
		return protocol.NoteFileWriteResult{}, err
	}

	freshDisk := make(map[string][]byte, len(diskFiles)+len(writtenMetas))
	maps.Copy(freshDisk, diskFiles)
	sawManifest := false
	for _, fm := range writtenMetas {
		if fm.Path == ManifestFile {
			sawManifest = true
		}
		if strings.HasPrefix(fm.Path, "asset/") {
			if err := upsertAssetRefInDoc(doc, fm.Path, fm.Mime, fm.Hash); err != nil {
				m.invalidateCollabRoom(row.ID)
				return protocol.NoteFileWriteResult{}, err
			}
		} else if raw, ok, rErr := m.Storage.ReadRawEntry(string(row.ID), fm.Path); rErr != nil {
			m.invalidateCollabRoom(row.ID)
			return protocol.NoteFileWriteResult{}, rErr
		} else if ok {
			if err := upsertSingleFileInDoc(doc, fm.Path, fm.Mime, raw); err != nil {
				m.invalidateCollabRoom(row.ID)
				return protocol.NoteFileWriteResult{}, err
			}
			freshDisk[fm.Path] = raw
		}
	}
	if !sawManifest {
		if raw, ok, _ := m.Storage.ReadRawEntry(string(row.ID), ManifestFile); ok {
			freshDisk[ManifestFile] = raw
		}
	}

	effectiveMeta := meta.Clone()
	applyOriginOverride(&effectiveMeta, req.Origin)
	if req.Summary != nil {
		effectiveMeta.Summary = req.Summary
	}
	effectiveMeta.At = at

	var newTitle *string
	if sawManifest {
		if mBytes, ok := freshDisk[ManifestFile]; ok && utf8.Valid(mBytes) {
			if parsed, pErr := ParseManifest(string(mBytes)); pErr == nil {
				if trimmed := strings.TrimSpace(parsed.Title); trimmed != "" && trimmed != row.Title {
					newTitle = &trimmed
				}
			}
		}
	}

	edited, err := m.finalizeNoteCommit(ctx, row, noteTxCommit{
		doc:                doc,
		finalFiles:         freshDisk,
		commitMeta:         &effectiveMeta,
		newTitle:           newTitle,
		recordHumanTouched: IsUserActor(effectiveMeta.Author),
		writtenFiles:       writtenMetas,
		at:                 at,
	})
	if err != nil {
		m.invalidateCollabRoom(row.ID)
		return protocol.NoteFileWriteResult{}, err
	}

	fCopy := edited.frontiers
	var sugPtr *[]protocol.Suggestion
	if len(diverted) > 0 {
		sugPtr = &diverted
	}
	return protocol.NoteFileWriteResult{
		NoteId:      row.ID,
		Seq:         edited.seq,
		Files:       edited.files,
		Frontiers:   &fCopy,
		Suggestions: sugPtr,
	}, nil
}

// DeleteFileWithMeta deletes one file under structure/ or asset/ and commits the deletion to CRDT + host.
func (m *NoteManager) DeleteFileWithMeta(
	ctx context.Context,
	maker Maker,
	req protocol.NoteFileDeleteRequest,
	meta crdt.CommitMeta,
) (protocol.NoteFileDeleteResult, error) {
	path := strings.TrimSpace(req.Path)
	if _, err := ValidateDeletablePath(path); err != nil {
		return protocol.NoteFileDeleteResult{}, noteRefusedErr(err.Error())
	}
	m.FlushPendingWrites(ctx, req.ID)
	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return protocol.NoteFileDeleteResult{}, err
	}
	defer unlock()

	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.NoteFileDeleteResult{}, err
	}
	diskFiles, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return protocol.NoteFileDeleteResult{}, err
	}
	doc, _, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return protocol.NoteFileDeleteResult{}, err
	}
	if path == BaseFilePath {
		if _, err := m.settleAcceptanceFile(ctx, maker, row.ID, row.NoteType, diskFiles, nil); err != nil {
			return protocol.NoteFileDeleteResult{}, err
		}
	}
	if err := m.Storage.DeleteFile(string(row.ID), row.NoteType, row.Title, path); err != nil {
		return protocol.NoteFileDeleteResult{}, err
	}
	_ = doc.DeleteStoreEntry(path)

	at := m.host.Now()
	effectiveMeta := meta.Clone()
	applyOriginOverride(&effectiveMeta, req.Origin)
	if req.Summary != nil {
		effectiveMeta.Summary = req.Summary
	}
	effectiveMeta.At = at

	freshDisk, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return protocol.NoteFileDeleteResult{}, err
	}
	edited, err := m.finalizeNoteCommit(ctx, row, noteTxCommit{
		doc:          doc,
		finalFiles:   freshDisk,
		commitMeta:   &effectiveMeta,
		deletedPaths: []string{path},
		at:           at,
	})
	if err != nil {
		m.invalidateCollabRoom(row.ID)
		return protocol.NoteFileDeleteResult{}, err
	}
	fCopy := edited.frontiers
	return protocol.NoteFileDeleteResult{
		NoteId:    row.ID,
		Seq:       edited.seq,
		Path:      path,
		Frontiers: &fCopy,
	}, nil
}

func (m *NoteManager) settleAcceptanceFile(
	ctx context.Context,
	maker Maker,
	noteID protocol.NoteId,
	noteType protocol.NoteType,
	diskFiles map[string][]byte,
	nextBytes []byte,
) (*string, error) {
	if noteType != protocol.NoteTypeBase {
		return nil, nil
	}
	prevRaw, ok := diskFiles[BaseFilePath]
	if !ok || !utf8.Valid(prevRaw) {
		return nil, nil
	}
	beforeDoc, err := ParseBaseDocument(string(prevRaw))
	if err != nil || !IsAcceptanceTable(&beforeDoc) {
		return nil, nil
	}
	dispatched, err := m.collab.IsAcceptanceNoteDispatched(ctx, noteID)
	if err != nil {
		return nil, err
	}
	if nextBytes == nil {
		if dispatched {
			return nil, noteRefusedErr("acceptance table cannot be deleted after dispatch")
		}
		return nil, nil
	}
	if !utf8.Valid(nextBytes) {
		return nil, noteRefusedErr("structure/base.json must be valid utf-8")
	}
	afterDoc, err := ParseBaseDocument(string(nextBytes))
	if err != nil {
		return nil, noteRefusedErr(err.Error())
	}
	if err := SettleAcceptanceEdit(&beforeDoc, &afterDoc, dispatched, maker.By, m.host.Now()); err != nil {
		return nil, err
	}
	encoded, err := SerializeBaseDocument(&afterDoc)
	if err != nil {
		return nil, err
	}
	return &encoded, nil
}
