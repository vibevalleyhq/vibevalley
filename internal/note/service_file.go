package note

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/crdt"
)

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
			if err := m.host.AddSuggestion(ctx, StoredSuggestion{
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
		stored, err := m.host.StoredSuggestions(ctx, row.ID, 1000)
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
	for k, v := range diskFiles {
		freshDisk[k] = v
	}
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
	dispatched, err := m.host.IsAcceptanceNoteDispatched(ctx, noteID)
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
