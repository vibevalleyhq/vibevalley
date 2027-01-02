package note

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/canvas"
	"vibevalley.dev/vibevalley/pkg/crdt"
)

const assetSentinelPrefix = "__vvAssetSha256:"

type noteTxCommit struct {
	doc                *collabDoc
	finalFiles         map[string][]byte
	commitMeta         *crdt.CommitMeta // non-nil when Commit() should be called
	alreadyFrontiers   string
	alreadyActor       string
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
	inferred := inferMIME(path)
	if inferred != "application/octet-stream" {
		return inferred
	}
	if utf8.Valid(data) {
		return "text/plain; charset=utf-8"
	}
	return inferred
}

func upsertAssetRefInDoc(doc *collabDoc, path, mime, hash string) error {
	return doc.UpsertStoreEntry(path, "text", mime, assetSentinelPrefix+hash)
}

func upsertSingleFileInDoc(doc *collabDoc, path, mime string, data []byte) error {
	if (isTextMIME(mime) || !strings.HasPrefix(path, "asset/")) && utf8.Valid(data) {
		text := string(data)
		switch path {
		case DocFilePath:
			if parsedDoc, err := ParseDocDocument(text); err == nil {
				if err := doc.SyncDocBlocks(parsedDoc.Blocks); err != nil {
					return internalErr("collab sync doc blocks", err)
				}
				return doc.Raw().EntrySetMeta(path, "projected", mime)
			}
		case boardFilePath:
			if parsedBoard, err := canvas.ParseBoardJSON(text); err == nil {
				if err := syncCanvasFullIntoDoc(doc, &parsedBoard); err != nil {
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

func ingestFilesIntoDoc(doc *collabDoc, files map[string][]byte, existingPaths map[string]struct{}) error {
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
func snapshotFromMarkdownSeed(noteType protocol.NoteType, title, rawPayload string, at int64) ([]byte, error) {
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
	doc := newCollabDoc()
	if err := ingestFilesIntoDoc(doc, map[string][]byte{entryPath: []byte(content)}, nil); err != nil {
		return nil, err
	}
	summary := "Upgrade markdown seed"
	if err := doc.Commit(crdt.CommitMeta{Author: "system", Origin: "migration_0014", Summary: &summary, At: at}); err != nil {
		return nil, err
	}
	return doc.ExportSnapshot()
}

// ensureLiveDirectory verifies `<home>/note/<id>/` exists on disk, self-healing it from
// the SQLite CRDT snapshot when available, or returning BizCodeNoteNotFound when both are missing.
// Callers must NOT hold m.docLocks when invoking this helper.
func (m *Service) ensureLiveDirectory(ctx context.Context, row *Row) error {
	if exists, err := m.Storage.HasDirectory(string(row.ID)); err != nil {
		return err
	} else if exists {
		return nil
	}
	unlock, err := m.docLocks.Lock(ctx, row.ID)
	if err != nil {
		return err
	}
	defer unlock()

	if exists, err := m.Storage.HasDirectory(string(row.ID)); err != nil {
		return err
	} else if exists {
		return nil
	}
	snapBytes, ok, err := m.host.CollabSnapshot(ctx, row.ID)
	if err != nil {
		return err
	}
	if !ok || len(snapBytes) == 0 {
		return noteNotFoundErr(fmt.Sprintf("note %q (%s) backing storage is missing and has no CRDT snapshot", row.ID, row.Title))
	}
	cd, decErr := collabDocFromSnapshot(snapBytes)
	if decErr != nil {
		return internalErr("decode collab snapshot", decErr)
	}
	files := projectSnapshotToFiles(row.NoteType, cd.ProjectSnapshot(), nil)
	if _, _, err := m.Storage.MaterializeDirectory(string(row.ID), row.NoteType, row.Title, files); err != nil {
		return err
	}
	slog.Warn("self-healed missing note directory from collab snapshot", "noteId", row.ID)
	return nil
}

// loadOrBootstrapDoc loads the hot CollabDoc from LRU cache or SQLite snapshot,
// seeding from on-disk files only when no snapshot exists yet.
func (m *Service) loadOrBootstrapDoc(
	ctx context.Context,
	row *Row,
	diskFiles map[string][]byte,
) (*collabDoc, bool, error) {
	now := m.host.Now()
	return m.collabCache.GetOrLoad(string(row.ID), now, func() (*collabDoc, bool, error) {
		snapBytes, ok, err := m.host.CollabSnapshot(ctx, row.ID)
		if err != nil {
			return nil, false, err
		}
		if ok && len(snapBytes) > 0 {
			cd, decErr := collabDocFromSnapshot(snapBytes)
			if decErr != nil {
				return nil, false, internalErr("decode collab snapshot", decErr)
			}
			return cd, false, nil
		}
		seeded, err := seedCollabDocFromFiles(row.NoteType, diskFiles, row.ByID, now)
		if err != nil {
			return nil, false, internalErr("cold-boot seed collab doc", err)
		}
		return seeded, true, nil
	})
}

func (m *Service) invalidateCollabRoom(noteID protocol.NoteId) {
	m.collabCache.Invalidate(string(noteID))
}

func (m *Service) cacheCreatedDoc(noteID protocol.NoteId, doc *collabDoc, nowMS int64) {
	m.collabCache.Insert(string(noteID), doc, nowMS)
}

func (m *Service) finalizeNoteCommit(ctx context.Context, row *Row, commit noteTxCommit) (committedEdit, error) {
	ty := row.NoteType
	var frontiersB64, actor string
	if commit.commitMeta != nil {
		if err := commit.doc.Commit(*commit.commitMeta); err != nil {
			return committedEdit{}, internalErr("collab commit", err)
		}
		frontiersB64 = crdt.EncodeFrontiers(commit.doc.Frontiers())
		actor = commit.commitMeta.Author
	} else {
		frontiersB64 = commit.alreadyFrontiers
		actor = commit.alreadyActor
	}

	m.collabCache.MarkDirty(string(row.ID), commit.at)
	prepared, err := m.collabCache.PrepareFlush(string(row.ID), flushModeFullOrCompact)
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

	parsedLinks := extractNoteParsedLinks(row.ID, effectiveTitle, ty, commit.finalFiles)
	preview := extractNotePreview(ty, commit.finalFiles)
	acceptance := acceptanceProgressOfFiles(ty, commit.finalFiles)

	frontiersCopy := frontiersB64
	_, err = m.host.CommitNoteEdit(ctx, CommitInput{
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

	return committedEdit{
		seq:       newSeq,
		frontiers: frontiersB64,
		files:     commit.writtenFiles,
		deleted:   commit.deletedPaths,
	}, nil
}

// ExtractNoteParsedLinks extracts outgoing cross-entity links from any of the 4 NoteType primitives.
func extractNoteParsedLinks(noteID protocol.NoteId, title string, ty protocol.NoteType, files map[string][]byte) []protocol.NoteLinkRef {
	var links []protocol.NoteLinkRef
	links = append(links, extractMarkdownLinks(title)...)
	switch ty {
	case protocol.NoteTypeDoc:
		if raw, ok := files[DocFilePath]; ok && utf8.Valid(raw) {
			if doc, err := ParseDocDocument(string(raw)); err == nil {
				links = append(links, extractDocLinks(doc.Blocks)...)
			}
		}
	case protocol.NoteTypeBase:
		links = append(links, extractBaseLinks(files)...)
	case protocol.NoteTypeMedia:
		if raw, ok := files[mediaFilePath]; ok && utf8.Valid(raw) {
			if doc, err := parseMediaDocument(string(raw)); err == nil {
				links = append(links, extractMediaLinks(&doc)...)
			}
		}
	case protocol.NoteTypeCanvas:
		if raw, ok := files[boardFilePath]; ok && utf8.Valid(raw) {
			if board, err := canvas.ParseBoardJSON(string(raw)); err == nil {
				for i := range board.Elements {
					el := &board.Elements[i]
					links = append(links, extractMarkdownLinks(el.DisplayTitle())...)
					if s, ok := el.Kind.(*canvas.ShapeElement); ok && s.Body != "" {
						links = append(links, extractMarkdownLinks(s.Body)...)
					}
				}
			}
		}
	}
	deduped := dedupLinks(links)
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
		blocks := docBlocksFromSnapshot(snap)
		doc := DocDocument{Version: DocSchemaVersion, Blocks: blocks}
		if encoded, err := serializeDocDocument(&doc); err == nil {
			files[DocFilePath] = []byte(encoded)
		}
	}
	if noteType == protocol.NoteTypeCanvas {
		if board, ok := projectCanvasFromSnapshot(snap); ok {
			if encoded, err := canvas.EncodeBoardJSON(board); err == nil {
				files[boardFilePath] = []byte(encoded)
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
