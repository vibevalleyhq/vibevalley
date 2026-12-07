package note

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/crdt"
)

var defaultPresenceColors = []string{"#3b82f6", "#10b981", "#f59e0b", "#ef4444", "#8b5cf6", "#ec4899"}

func defaultPresenceColor(id string) string {
	var h uint32
	for i := 0; i < len(id); i++ {
		h = h*31 + uint32(id[i])
	}
	return defaultPresenceColors[int(h)%len(defaultPresenceColors)]
}

func historyEntryToWire(e crdt.HistoryEntry) protocol.NoteHistoryEntry {
	var author, origin string
	var agent *string
	var sessionID *protocol.SessionId
	var turn *int64
	var summary *string
	at := e.Timestamp * 1000
	if e.Meta != nil {
		author = e.Meta.Author
		origin = e.Meta.Origin
		agent = e.Meta.Agent
		if e.Meta.SessionID != nil {
			sid := protocol.SessionId(*e.Meta.SessionID)
			sessionID = &sid
		}
		if e.Meta.Turn != nil {
			t := int64(*e.Meta.Turn)
			turn = &t
		}
		summary = e.Meta.Summary
		if e.Meta.At != 0 {
			at = e.Meta.At
		}
	}
	return protocol.NoteHistoryEntry{
		Frontiers: crdt.EncodeFrontiers(e.AfterFrontiers),
		Author:    author,
		Agent:     agent,
		SessionId: sessionID,
		Turn:      turn,
		Origin:    origin,
		Summary:   summary,
		At:        at,
	}
}

// CollabExport exports CRDT updates since optional req.VersionVector (or a full snapshot).
func (m *NoteManager) CollabExport(ctx context.Context, req protocol.NoteCollabExportRequest) (protocol.NoteCollabExportResult, error) {
	m.FlushPendingWrites(ctx, req.ID)
	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return protocol.NoteCollabExportResult{}, err
	}
	defer unlock()

	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.NoteCollabExportResult{}, err
	}
	diskFiles, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return protocol.NoteCollabExportResult{}, err
	}
	doc, bootstrapped, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return protocol.NoteCollabExportResult{}, err
	}
	if bootstrapped {
		if snap, sErr := doc.ExportSnapshot(); sErr == nil {
			_ = m.host.UpsertCollabSnapshot(ctx, row.ID, snap, m.host.Now())
		}
	}

	var sinceVV *crdt.VersionVector
	if req.VersionVector != nil && strings.TrimSpace(*req.VersionVector) != "" {
		parsed, err := crdt.DecodeVersionVectorBase64(strings.TrimSpace(*req.VersionVector))
		if err != nil {
			return protocol.NoteCollabExportResult{}, noteRefusedErr(fmt.Sprintf("invalid versionVector: %v", err))
		}
		sinceVV = &parsed
	}
	exp, err := doc.ExportSyncSince(sinceVV)
	if err != nil {
		return protocol.NoteCollabExportResult{}, internalErr("collab export sync", err)
	}
	return protocol.NoteCollabExportResult{
		NoteId:        row.ID,
		Seq:           row.Seq,
		VersionVector: crdt.EncodeVersionVector(exp.VersionVector),
		Frontiers:     crdt.EncodeFrontiers(exp.Frontiers),
		Snapshot:      exp.IsSnapshot,
		Update:        base64.StdEncoding.EncodeToString(exp.Bytes),
	}, nil
}

// CollabImport merges client CRDT update/snapshot bytes, reconciles disk files, and commits atomically.
func (m *NoteManager) CollabImport(ctx context.Context, maker Maker, req protocol.NoteCollabImportRequest) (protocol.NoteCollabImportResult, error) {
	m.FlushPendingWrites(ctx, req.ID)
	rawUpdate, err := base64.StdEncoding.DecodeString(strings.TrimSpace(req.Update))
	if err != nil {
		return protocol.NoteCollabImportResult{}, noteRefusedErr(fmt.Sprintf("invalid base64 update: %v", err))
	}

	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return protocol.NoteCollabImportResult{}, err
	}
	defer unlock()

	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.NoteCollabImportResult{}, err
	}
	diskFiles, err := m.Storage.ReadAllRaw(string(row.ID), nil)
	if err != nil {
		return protocol.NoteCollabImportResult{}, err
	}
	doc, _, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return protocol.NoteCollabImportResult{}, err
	}

	if _, err := doc.ImportBytesWithStatus(rawUpdate); err != nil {
		return protocol.NoteCollabImportResult{}, noteRefusedErr(fmt.Sprintf("collab import failed: %v", err))
	}
	snap := doc.ProjectSnapshot()
	nextFiles := projectSnapshotToFiles(row.NoteType, snap, diskFiles)

	written, deleted, err := m.Storage.MaterializeDirectory(string(row.ID), row.NoteType, row.Title, nextFiles)
	if err != nil {
		m.invalidateCollabRoom(row.ID)
		return protocol.NoteCollabImportResult{}, err
	}

	origin := NoteUserOrigin
	if req.Origin != nil && strings.TrimSpace(*req.Origin) != "" {
		origin = strings.TrimSpace(*req.Origin)
	}
	at := m.host.Now()
	frontiersB64 := crdt.EncodeFrontiers(doc.Frontiers())
	edited, err := m.finalizeNoteCommit(ctx, row, noteTxCommit{
		doc:                doc,
		finalFiles:         nextFiles,
		alreadyFrontiers:   frontiersB64,
		alreadyActor:       maker.By,
		alreadyOrigin:      origin,
		recordHumanTouched: IsUserActor(maker.By),
		writtenFiles:       written,
		deletedPaths:       deleted,
		at:                 at,
	})
	if err != nil {
		m.invalidateCollabRoom(row.ID)
		return protocol.NoteCollabImportResult{}, err
	}

	var serverUpdate *string
	var serverSnapshot *bool
	if req.ClientVersionVector != nil && strings.TrimSpace(*req.ClientVersionVector) != "" {
		if cvv, err := crdt.DecodeVersionVectorBase64(strings.TrimSpace(*req.ClientVersionVector)); err == nil {
			if exp, err := doc.ExportSyncSince(&cvv); err == nil && len(exp.Bytes) > 0 {
				enc := base64.StdEncoding.EncodeToString(exp.Bytes)
				serverUpdate = &enc
				isSnap := exp.IsSnapshot
				serverSnapshot = &isSnap
			}
		}
	}

	return protocol.NoteCollabImportResult{
		NoteId:         row.ID,
		Seq:            edited.seq,
		VersionVector:  crdt.EncodeVersionVector(doc.VersionVector()),
		Frontiers:      edited.frontiers,
		Files:          edited.files,
		Deleted:        edited.deleted,
		ServerUpdate:   serverUpdate,
		ServerSnapshot: serverSnapshot,
	}, nil
}

// HistoryList returns recent CRDT commit history entries (newest-first).
func (m *NoteManager) HistoryList(ctx context.Context, req protocol.NoteHistoryListRequest) ([]protocol.NoteHistoryEntry, error) {
	m.FlushPendingWrites(ctx, req.ID)
	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return nil, err
	}
	defer unlock()

	row, err := m.row(ctx, req.ID)
	if err != nil {
		return nil, err
	}
	diskFiles, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return nil, err
	}
	doc, _, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return nil, err
	}
	limit := 100
	if req.Limit != nil && *req.Limit > 0 {
		limit = int(*req.Limit)
	}
	entries := doc.History(limit)
	out := make([]protocol.NoteHistoryEntry, len(entries))
	for i, e := range entries {
		out[i] = historyEntryToWire(e)
	}
	return out, nil
}

// HistoryPreview materializes a historical checkout at req.Frontiers without mutating live state.
func (m *NoteManager) HistoryPreview(ctx context.Context, req protocol.NoteHistoryPreviewRequest) (protocol.NoteHistoryPreviewResult, error) {
	frontiers, err := crdt.DecodeFrontiersBase64(strings.TrimSpace(req.Frontiers))
	if err != nil {
		return protocol.NoteHistoryPreviewResult{}, noteRefusedErr(fmt.Sprintf("invalid frontiers: %v", err))
	}
	m.FlushPendingWrites(ctx, req.ID)
	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return protocol.NoteHistoryPreviewResult{}, err
	}
	defer unlock()

	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.NoteHistoryPreviewResult{}, err
	}
	diskFiles, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return protocol.NoteHistoryPreviewResult{}, err
	}
	doc, _, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return protocol.NoteHistoryPreviewResult{}, err
	}
	snap, err := doc.CheckoutSnapshot(frontiers)
	if err != nil {
		return protocol.NoteHistoryPreviewResult{}, noteRefusedErr(fmt.Sprintf("history checkout failed: %v", err))
	}
	projected := projectSnapshotToFiles(row.NoteType, snap, diskFiles)
	files := make([]protocol.NoteFileContent, 0, len(projected))
	for path, data := range projected {
		mime := InferMIME(path)
		enc := protocol.NoteFileEncodingBase64
		content := ""
		if IsTextMIME(mime) && utf8.Valid(data) {
			enc = protocol.NoteFileEncodingUtf8
			content = string(data)
		} else {
			content = base64.StdEncoding.EncodeToString(data)
		}
		files = append(files, protocol.NoteFileContent{
			NoteId:    row.ID,
			Path:      path,
			Mime:      mime,
			Encoding:  enc,
			Content:   content,
			Size:      int64(len(data)),
			Hash:      SHA256Hex(data),
			UpdatedAt: row.UpdatedAt,
		})
	}
	return protocol.NoteHistoryPreviewResult{
		NoteId:    row.ID,
		NoteType:  row.NoteType,
		Frontiers: req.Frontiers,
		Files:     files,
	}, nil
}

// HistoryRestore restores the note to req.Frontiers as a forward CRDT commit.
func (m *NoteManager) HistoryRestore(ctx context.Context, maker Maker, req protocol.NoteHistoryRestoreRequest) (protocol.Note, error) {
	frontiers, err := crdt.DecodeFrontiersBase64(strings.TrimSpace(req.Frontiers))
	if err != nil {
		return protocol.Note{}, noteRefusedErr(fmt.Sprintf("invalid frontiers: %v", err))
	}
	m.FlushPendingWrites(ctx, req.ID)
	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return protocol.Note{}, err
	}
	defer unlock()

	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.Note{}, err
	}
	diskFiles, err := m.Storage.ReadAllRaw(string(row.ID), nil)
	if err != nil {
		return protocol.Note{}, err
	}
	doc, _, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return protocol.Note{}, err
	}
	at := m.host.Now()
	summary := req.Note
	if summary == nil {
		s := "Restore historical version"
		summary = &s
	}
	meta := CommitMetaForMaker(maker, summary, at)
	if err := doc.RestoreTo(frontiers, meta); err != nil {
		return protocol.Note{}, noteRefusedErr(fmt.Sprintf("restore failed: %v", err))
	}
	nextFiles := projectSnapshotToFiles(row.NoteType, doc.ProjectSnapshot(), diskFiles)
	written, deleted, err := m.Storage.MaterializeDirectory(string(row.ID), row.NoteType, row.Title, nextFiles)
	if err != nil {
		m.invalidateCollabRoom(row.ID)
		return protocol.Note{}, err
	}
	if _, err := m.finalizeNoteCommit(ctx, row, noteTxCommit{
		doc:              doc,
		finalFiles:       nextFiles,
		alreadyFrontiers: crdt.EncodeFrontiers(doc.Frontiers()),
		alreadyActor:     meta.Author,
		alreadyOrigin:    meta.Origin,
		writtenFiles:     written,
		deletedPaths:     deleted,
		at:               at,
	}); err != nil {
		m.invalidateCollabRoom(row.ID)
		return protocol.Note{}, err
	}
	return m.Get(ctx, row.ID)
}

// HistoryUndoOrigin generates selective compensating CRDT ops for target req.Origin without clobbering concurrent edits.
func (m *NoteManager) HistoryUndoOrigin(ctx context.Context, maker Maker, req protocol.NoteHistoryUndoOriginRequest) (protocol.Note, error) {
	origin := strings.TrimSpace(req.Origin)
	if origin == "" {
		return protocol.Note{}, noteRefusedErr("origin cannot be empty")
	}
	m.FlushPendingWrites(ctx, req.ID)
	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return protocol.Note{}, err
	}
	defer unlock()

	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.Note{}, err
	}
	diskFiles, err := m.Storage.ReadAllRaw(string(row.ID), nil)
	if err != nil {
		return protocol.Note{}, err
	}
	doc, _, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return protocol.Note{}, err
	}
	at := m.host.Now()
	summary := "Undo origin " + origin
	meta := CommitMetaForMaker(maker, &summary, at)
	changed, err := doc.UndoOrigin(origin, meta)
	if err != nil {
		return protocol.Note{}, noteRefusedErr(fmt.Sprintf("undo origin failed: %v", err))
	}
	if !changed {
		return m.Get(ctx, row.ID)
	}
	nextFiles := projectSnapshotToFiles(row.NoteType, doc.ProjectSnapshot(), diskFiles)
	written, deleted, err := m.Storage.MaterializeDirectory(string(row.ID), row.NoteType, row.Title, nextFiles)
	if err != nil {
		m.invalidateCollabRoom(row.ID)
		return protocol.Note{}, err
	}
	if _, err := m.finalizeNoteCommit(ctx, row, noteTxCommit{
		doc:              doc,
		finalFiles:       nextFiles,
		alreadyFrontiers: crdt.EncodeFrontiers(doc.Frontiers()),
		alreadyActor:     meta.Author,
		alreadyOrigin:    meta.Origin,
		writtenFiles:     written,
		deletedPaths:     deleted,
		at:               at,
	}); err != nil {
		m.invalidateCollabRoom(row.ID)
		return protocol.Note{}, err
	}
	return m.Get(ctx, row.ID)
}

// HistoryCompact compacts the note's CRDT history into a shallow snapshot at its current frontiers.
func (m *NoteManager) HistoryCompact(ctx context.Context, req protocol.NoteHistoryCompactRequest) error {
	m.FlushPendingWrites(ctx, req.ID)
	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return err
	}
	defer unlock()

	row, err := m.row(ctx, req.ID)
	if err != nil {
		return err
	}
	diskFiles, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return err
	}
	doc, _, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return err
	}
	compacted, err := doc.CompactShallowSnapshot()
	if err != nil {
		return internalErr("compact shallow snapshot", err)
	}
	now := m.host.Now()
	if err := m.host.UpsertCollabSnapshot(ctx, row.ID, compacted, now); err != nil {
		return err
	}
	_, _ = m.collabCache.MarkFlushedAndShrink(string(row.ID), doc.VersionVector(), compacted, now)
	return nil
}

// ---- Suggestions -----------------------------------------------------------

// ListSuggestions returns stored suggestions for noteID.
func (m *NoteManager) ListSuggestions(ctx context.Context, noteID protocol.NoteId) ([]protocol.Suggestion, error) {
	stored, err := m.host.StoredSuggestions(ctx, noteID, 1000)
	if err != nil {
		return nil, err
	}
	out := make([]protocol.Suggestion, len(stored))
	for i, s := range stored {
		out[i] = s.Wire
	}
	return out, nil
}

// CreateSuggestion creates a new open suggestion on a note file.
func (m *NoteManager) CreateSuggestion(ctx context.Context, maker Maker, req protocol.NoteSuggestionCreateInput) (protocol.Suggestion, error) {
	path := strings.TrimSpace(req.Path)
	if _, err := ValidateNotePath(path); err != nil {
		return protocol.Suggestion{}, noteRefusedErr(err.Error())
	}
	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.Suggestion{}, err
	}
	at := m.host.Now()
	sug := protocol.Suggestion{
		ID:          protocol.SuggestionId(newPrefixedID("sug")),
		NoteId:      row.ID,
		Path:        path,
		Author:      maker.By,
		BaseRev:     req.BaseRev,
		BaseHash:    req.BaseHash,
		Change:      req.Change,
		Status:      protocol.SuggestionStatusOpen,
		CreatedAt:   at,
		CursorStart: req.CursorStart,
		CursorEnd:   req.CursorEnd,
		StartOffset: req.StartOffset,
		EndOffset:   req.EndOffset,
	}
	origin := CommitMetaForMaker(maker, req.Change.Summary, at).Origin
	if err := m.host.AddSuggestion(ctx, StoredSuggestion{Wire: sug, Origin: &origin}); err != nil {
		return protocol.Suggestion{}, err
	}
	if all, err := m.ListSuggestions(ctx, row.ID); err == nil {
		m.emitSuggestions(row.ID, all)
	}
	return sug, nil
}

// AcceptSuggestion applies an open suggestion (full content, JSON merge patch, or delete) and marks it accepted.
func (m *NoteManager) AcceptSuggestion(ctx context.Context, maker Maker, req protocol.NoteSuggestionAcceptInput) (protocol.Suggestion, error) {
	m.FlushPendingWrites(ctx, req.ID)
	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return protocol.Suggestion{}, err
	}
	defer unlock()

	stored, err := m.host.StoredSuggestion(ctx, string(req.Suggestion))
	if err != nil {
		return protocol.Suggestion{}, err
	}
	if stored == nil || stored.Wire.NoteId != req.ID {
		return protocol.Suggestion{}, noteNotFoundErr(fmt.Sprintf("suggestion %q not found", req.Suggestion))
	}
	if stored.Wire.Status != protocol.SuggestionStatusOpen {
		return protocol.Suggestion{}, noteRefusedErr("suggestion is already resolved")
	}

	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.Suggestion{}, err
	}
	diskFiles, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return protocol.Suggestion{}, err
	}
	doc, _, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return protocol.Suggestion{}, err
	}

	at := m.host.Now()
	var written []protocol.NoteFileMeta
	var deleted []string
	path := stored.Wire.Path
	if stored.Wire.Change.Delete != nil && *stored.Wire.Change.Delete {
		if err := m.Storage.DeleteFile(string(row.ID), row.NoteType, row.Title, path); err != nil {
			return protocol.Suggestion{}, err
		}
		_ = doc.DeleteStoreEntry(path)
		deleted = []string{path}
	} else {
		var nextContent string
		if stored.Wire.Change.Content != nil {
			nextContent = *stored.Wire.Change.Content
		} else if stored.Wire.Change.Patch != nil {
			var curPtr *string
			if raw, ok := diskFiles[path]; ok {
				s := string(raw)
				curPtr = &s
			}
			merged, err := ApplyJSONMergePatch(curPtr, *stored.Wire.Change.Patch)
			if err != nil {
				return protocol.Suggestion{}, err
			}
			nextContent = merged
		} else {
			return protocol.Suggestion{}, noteRefusedErr("suggestion has no content, patch, or delete")
		}
		enc := protocol.NoteFileEncodingUtf8
		written, err = m.Storage.WriteFiles(string(row.ID), row.NoteType, row.Title, []protocol.NoteFileWriteItem{{
			Path:     path,
			Content:  nextContent,
			Encoding: &enc,
		}})
		if err != nil {
			return protocol.Suggestion{}, err
		}
		if err := upsertSingleFileInDoc(doc, path, InferMIME(path), []byte(nextContent)); err != nil {
			return protocol.Suggestion{}, err
		}
	}

	freshDisk, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return protocol.Suggestion{}, err
	}
	meta := CommitMetaForMaker(maker, stored.Wire.Change.Summary, at)
	if _, err := m.finalizeNoteCommit(ctx, row, noteTxCommit{
		doc:                doc,
		finalFiles:         freshDisk,
		commitMeta:         &meta,
		recordHumanTouched: IsUserActor(maker.By),
		writtenFiles:       written,
		deletedPaths:       deleted,
		acceptedSuggestion: &AcceptedSuggestionRef{SuggestionID: string(req.Suggestion), ResolvedBy: maker.By},
		at:                 at,
	}); err != nil {
		m.invalidateCollabRoom(row.ID)
		return protocol.Suggestion{}, err
	}

	if err := m.host.ResolveSuggestion(ctx, string(req.Suggestion), protocol.SuggestionStatusAccepted, at, maker.By); err != nil {
		return protocol.Suggestion{}, err
	}
	wire := stored.Wire
	wire.Status = protocol.SuggestionStatusAccepted
	wire.ResolvedAt = &at
	resolvedBy := maker.By
	wire.ResolvedBy = &resolvedBy
	if all, err := m.ListSuggestions(ctx, row.ID); err == nil {
		m.emitSuggestions(row.ID, all)
	}
	return wire, nil
}

// RejectSuggestion marks an open suggestion rejected without touching note files.
func (m *NoteManager) RejectSuggestion(ctx context.Context, maker Maker, req protocol.NoteSuggestionAcceptInput) (protocol.Suggestion, error) {
	stored, err := m.host.StoredSuggestion(ctx, string(req.Suggestion))
	if err != nil {
		return protocol.Suggestion{}, err
	}
	if stored == nil || stored.Wire.NoteId != req.ID {
		return protocol.Suggestion{}, noteNotFoundErr(fmt.Sprintf("suggestion %q not found", req.Suggestion))
	}
	if stored.Wire.Status != protocol.SuggestionStatusOpen {
		return protocol.Suggestion{}, noteRefusedErr("suggestion is already resolved")
	}
	at := m.host.Now()
	if err := m.host.ResolveSuggestion(ctx, string(req.Suggestion), protocol.SuggestionStatusRejected, at, maker.By); err != nil {
		return protocol.Suggestion{}, err
	}
	wire := stored.Wire
	wire.Status = protocol.SuggestionStatusRejected
	wire.ResolvedAt = &at
	resolvedBy := maker.By
	wire.ResolvedBy = &resolvedBy
	if all, err := m.ListSuggestions(ctx, req.ID); err == nil {
		m.emitSuggestions(req.ID, all)
	}
	return wire, nil
}

// ---- Presence --------------------------------------------------------------

// UpdatePresence upserts or removes an ephemeral participant presence (including CanvasGuidance)
// in memory only (never touches SQLite or bumps note.seq).
func (m *NoteManager) UpdatePresence(req protocol.NotePresenceUpdateRequest) error {
	hub := m.presenceHubFor(req.ID)
	if req.Presence != nil {
		p := *req.Presence
		if p.UpdatedAt <= 0 {
			p.UpdatedAt = m.host.Now()
		}
		if p.Color == nil || strings.TrimSpace(*p.Color) == "" {
			c := defaultPresenceColor(p.ID)
			p.Color = &c
		}
		if _, err := hub.Upsert(p); err != nil {
			return err
		}
		m.emitPresence(req.ID, protocol.NotePresenceEvent{
			Tag:  protocol.NotePresenceEventTagUpsert,
			Peer: &p,
		})
		return nil
	}
	if req.PeerId != nil && strings.TrimSpace(*req.PeerId) != "" {
		pid := strings.TrimSpace(*req.PeerId)
		hub.Remove(pid)
		m.emitPresence(req.ID, protocol.NotePresenceEvent{
			Tag:    protocol.NotePresenceEventTagRemove,
			PeerId: pid,
		})
	}
	return nil
}

// PresenceSnapshot returns all active non-expired presence payloads for noteID.
func (m *NoteManager) PresenceSnapshot(noteID protocol.NoteId) []protocol.NotePresence {
	return m.presenceHubFor(noteID).Snapshot()
}

// EvictStalePresence evicts expired participants across all active presence rooms.
func (m *NoteManager) EvictStalePresence() int {
	now := m.host.Now()
	m.presenceMu.Lock()
	rooms := make(map[protocol.NoteId]*PresenceHub, len(m.presenceRooms))
	for id, hub := range m.presenceRooms {
		rooms[id] = hub
	}
	m.presenceMu.Unlock()

	total := 0
	for id, hub := range rooms {
		evicted := hub.EvictStale(now)
		for _, peerID := range evicted {
			m.emitPresence(id, protocol.NotePresenceEvent{
				Tag:    protocol.NotePresenceEventTagRemove,
				PeerId: peerID,
			})
			total++
		}
	}
	return total
}

// FlushDueCollabRooms persists dirty hot CRDT rooms that exceeded flush thresholds.
func (m *NoteManager) FlushDueCollabRooms(ctx context.Context) int {
	now := m.host.Now()
	due := m.collabCache.DirtyRoomsDue(now)
	flushed := 0
	for _, id := range due {
		if m.flushOneCollabRoom(ctx, protocol.NoteId(id), FlushModeFullOrCompact) {
			flushed++
		}
	}
	return flushed
}

// FlushAllCollabRooms flushes all dirty hot CRDT rooms (for graceful shutdown).
func (m *NoteManager) FlushAllCollabRooms(ctx context.Context) int {
	ids := m.collabCache.AllDirtyRooms()
	flushed := 0
	for _, id := range ids {
		if m.flushOneCollabRoom(ctx, protocol.NoteId(id), FlushModeFullOrCompact) {
			flushed++
		}
	}
	return flushed
}

func (m *NoteManager) flushOneCollabRoom(ctx context.Context, noteID protocol.NoteId, mode FlushMode) bool {
	payload, err := m.collabCache.PrepareFlush(string(noteID), mode)
	if err != nil || payload == nil {
		return false
	}
	snap := payload.Snapshot
	if len(snap) == 0 {
		return false
	}
	now := m.host.Now()
	if err := m.host.UpsertCollabSnapshot(ctx, noteID, snap, now); err != nil {
		return false
	}
	if payload.Compacted {
		_, _ = m.collabCache.MarkFlushedAndShrink(string(noteID), payload.VersionVector, snap, now)
	} else {
		m.collabCache.MarkFlushed(string(noteID), payload.VersionVector, false, now)
	}
	return true
}
