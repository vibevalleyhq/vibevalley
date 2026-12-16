package note

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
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
		snapBytes, ok, err := m.host.CollabSnapshot(ctx, row.ID)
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
