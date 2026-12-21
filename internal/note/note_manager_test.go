package note

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	domaincore "vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/canvas"
	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/crdt"
)

type stubFetcher struct {
	mu       sync.Mutex
	handler  func(*http.Request) (*http.Response, error)
	requests []*http.Request
}

func (f *stubFetcher) Do(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	h := f.handler
	f.mu.Unlock()
	if h != nil {
		return h(req)
	}
	return &http.Response{
		StatusCode: http.StatusNotFound,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader("")),
	}, nil
}

type fakeNoteHost struct {
	clock   *core.ManualClock
	tasks   *core.TaskGroup
	fetcher *stubFetcher

	mu             sync.Mutex
	notes          map[protocol.NoteId]NoteRow
	versions       map[protocol.NoteId][]VersionRow
	snapshots      map[protocol.NoteId][]byte
	changes        map[protocol.NoteId][]FileChangeRow
	suggestions    map[protocol.NoteId][]StoredSuggestion
	links          map[protocol.NoteId][]protocol.NoteLinkRef
	dispatchedAcc  map[protocol.NoteId]bool
	dirtyMask      protocol.SliceMask
	lastAcceptance map[protocol.NoteId]*protocol.AcceptanceProgress
}

func newFakeNoteHost() *fakeNoteHost {
	return &fakeNoteHost{
		clock:          core.NewManualClock(1_700_000_000_000),
		tasks:          core.NewTaskGroup(context.Background()),
		fetcher:        &stubFetcher{},
		notes:          make(map[protocol.NoteId]NoteRow),
		versions:       make(map[protocol.NoteId][]VersionRow),
		snapshots:      make(map[protocol.NoteId][]byte),
		changes:        make(map[protocol.NoteId][]FileChangeRow),
		suggestions:    make(map[protocol.NoteId][]StoredSuggestion),
		links:          make(map[protocol.NoteId][]protocol.NoteLinkRef),
		dispatchedAcc:  make(map[protocol.NoteId]bool),
		lastAcceptance: make(map[protocol.NoteId]*protocol.AcceptanceProgress),
	}
}

func (h *fakeNoteHost) Now() int64             { return h.clock.NowMS() }
func (h *fakeNoteHost) Clock() core.Clock      { return h.clock }
func (h *fakeNoteHost) Tasks() *core.TaskGroup { return h.tasks }
func (h *fakeNoteHost) Fetcher() UnfurlFetcher { return h.fetcher }
func (h *fakeNoteHost) MarkDirty(mask protocol.SliceMask) {
	h.mu.Lock()
	h.dirtyMask = h.dirtyMask.Union(mask)
	h.mu.Unlock()
}

func (h *fakeNoteHost) GetNote(_ context.Context, id protocol.NoteId) (*NoteRow, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	row, ok := h.notes[id]
	if !ok {
		return nil, nil
	}
	cp := row
	cp.HumanTouchedPaths = append([]string(nil), row.HumanTouchedPaths...)
	return &cp, nil
}

func (h *fakeNoteHost) ListNotes(_ context.Context, filter NoteListFilter) ([]NoteRow, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []NoteRow
	for _, r := range h.notes {
		if filter.NoteType != nil && r.NoteType != *filter.NoteType {
			continue
		}
		if filter.Kind == NoteListFilterChildren {
			sameParent := (r.ParentID == nil && filter.ParentID == nil) ||
				(r.ParentID != nil && filter.ParentID != nil && *r.ParentID == *filter.ParentID)
			if !sameParent {
				continue
			}
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SortOrder != out[j].SortOrder {
			return out[i].SortOrder < out[j].SortOrder
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (h *fakeNoteHost) ListVersions(_ context.Context, noteID protocol.NoteId) ([]VersionRow, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]VersionRow(nil), h.versions[noteID]...), nil
}

func (h *fakeNoteHost) VersionsByNoteIDs(_ context.Context, noteIDs []protocol.NoteId) (map[protocol.NoteId][]VersionRow, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make(map[protocol.NoteId][]VersionRow, len(noteIDs))
	for _, id := range noteIDs {
		out[id] = append([]VersionRow(nil), h.versions[id]...)
	}
	return out, nil
}

func (h *fakeNoteHost) GetVersion(_ context.Context, noteID protocol.NoteId, version int64) (*VersionRow, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, v := range h.versions[noteID] {
		if v.Version == version {
			cp := v
			return &cp, nil
		}
	}
	return nil, nil
}

func (h *fakeNoteHost) DeleteNote(_ context.Context, id protocol.NoteId) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.notes, id)
	delete(h.versions, id)
	delete(h.snapshots, id)
	delete(h.changes, id)
	delete(h.suggestions, id)
	delete(h.links, id)
	return nil
}

func (h *fakeNoteHost) CollabSnapshot(_ context.Context, noteID protocol.NoteId) ([]byte, bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	b, ok := h.snapshots[noteID]
	if !ok {
		return nil, false, nil
	}
	return append([]byte(nil), b...), true, nil
}

func (h *fakeNoteHost) UpsertCollabSnapshot(_ context.Context, noteID protocol.NoteId, snapshot []byte, _ int64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.snapshots[noteID] = append([]byte(nil), snapshot...)
	return nil
}

func (h *fakeNoteHost) FileChangesAfter(_ context.Context, noteID protocol.NoteId, afterSeq int64, _ int64) ([]FileChangeRow, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []FileChangeRow
	for _, c := range h.changes[noteID] {
		if c.Seq > afterSeq {
			out = append(out, c)
		}
	}
	return out, nil
}

func (h *fakeNoteHost) StoredSuggestions(_ context.Context, noteID protocol.NoteId, _ int64) ([]StoredSuggestion, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]StoredSuggestion(nil), h.suggestions[noteID]...), nil
}

func (h *fakeNoteHost) StoredSuggestion(_ context.Context, suggestionID string) (*StoredSuggestion, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, list := range h.suggestions {
		for _, s := range list {
			if string(s.Wire.ID) == suggestionID {
				cp := s
				return &cp, nil
			}
		}
	}
	return nil, nil
}

func (h *fakeNoteHost) AddSuggestion(_ context.Context, sug StoredSuggestion) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.suggestions[sug.Wire.NoteId] = append(h.suggestions[sug.Wire.NoteId], sug)
	return nil
}

func (h *fakeNoteHost) ResolveSuggestion(_ context.Context, id string, status protocol.SuggestionStatus, at int64, resolvedBy string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for nid, list := range h.suggestions {
		for i := range list {
			if string(list[i].Wire.ID) == id {
				list[i].Wire.Status = status
				atCopy := at
				rbCopy := resolvedBy
				list[i].Wire.ResolvedAt = &atCopy
				list[i].Wire.ResolvedBy = &rbCopy
			}
		}
		h.suggestions[nid] = list
	}
	return nil
}

func (h *fakeNoteHost) CreateNote(_ context.Context, commit NoteCreateCommit) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	preview := commit.SyncPreview
	if preview == nil {
		preview = commit.Note.Preview
	}
	h.notes[commit.Note.ID] = NoteRow{
		ID:        commit.Note.ID,
		Title:     commit.Note.Title,
		NoteType:  commit.Note.NoteType,
		ParentID:  commit.Note.ParentID,
		SortOrder: commit.Note.SortOrder,
		InTree:    commit.Note.InTree,
		Preview:   preview,
		ByID:      commit.Note.ByID,
		ByName:    commit.Note.ByName,
		Version:   commit.Note.Version,
		Seq:       1,
		CreatedAt: commit.Note.CreatedAt,
		UpdatedAt: commit.At,
	}
	h.versions[commit.Note.ID] = []VersionRow{{
		Version:   commit.Version.Version,
		StorageID: commit.Version.StorageID,
		Size:      commit.Version.Size,
		Note:      commit.Version.Note,
		ByID:      commit.Version.ByID,
		ByName:    commit.Version.ByName,
		CreatedAt: commit.Version.CreatedAt,
	}}
	h.snapshots[commit.Note.ID] = append([]byte(nil), commit.DocSnapshot...)
	h.changes[commit.Note.ID] = []FileChangeRow{{
		Seq:       1,
		Frontiers: commit.Frontiers,
		Actor:     commit.Actor,
		Paths:     commit.Paths,
	}}
	h.links[commit.Note.ID] = commit.ParsedLinks
	return nil
}

func (h *fakeNoteHost) CommitNoteEdit(_ context.Context, commit NoteCommitInput) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	row, ok := h.notes[commit.NoteID]
	if !ok {
		return false, noteNotFoundErr("note not found")
	}
	if commit.NewTitle != nil {
		row.Title = *commit.NewTitle
	}
	row.Seq = commit.NewSeq
	row.Preview = commit.Preview
	row.UpdatedAt = commit.At
	if commit.RecordHumanTouched {
		seen := make(map[string]struct{}, len(row.HumanTouchedPaths))
		for _, p := range row.HumanTouchedPaths {
			seen[p] = struct{}{}
		}
		for _, p := range commit.WrittenPaths {
			if p == ManifestFile {
				continue
			}
			if _, exists := seen[p]; !exists {
				row.HumanTouchedPaths = append(row.HumanTouchedPaths, p)
				seen[p] = struct{}{}
			}
		}
	}
	h.notes[commit.NoteID] = row
	h.snapshots[commit.NoteID] = append([]byte(nil), commit.DocSnapshot...)
	h.changes[commit.NoteID] = append(h.changes[commit.NoteID], FileChangeRow{
		Seq:       commit.NewSeq,
		Frontiers: commit.Frontiers,
		Actor:     commit.Actor,
		Paths:     commit.WrittenPaths,
		Deleted:   commit.DeletedPaths,
	})
	if commit.HasParsedLinks {
		h.links[commit.NoteID] = commit.ParsedLinks
	}
	if commit.Acceptance != nil {
		h.lastAcceptance[commit.NoteID] = commit.Acceptance
		return true, nil
	}
	return false, nil
}

func (h *fakeNoteHost) AddNoteVersion(_ context.Context, ver NewVersion) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	row := h.notes[ver.NoteID]
	row.Version = ver.Version
	h.notes[ver.NoteID] = row
	h.versions[ver.NoteID] = append(h.versions[ver.NoteID], VersionRow{
		Version:   ver.Version,
		StorageID: ver.StorageID,
		Size:      ver.Size,
		Note:      ver.Note,
		ByID:      ver.ByID,
		ByName:    ver.ByName,
		CreatedAt: ver.CreatedAt,
	})
	return nil
}

func (h *fakeNoteHost) UpdateNoteMeta(_ context.Context, update NoteMetaUpdate) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	row, ok := h.notes[update.NoteID]
	if !ok {
		return noteNotFoundErr("note not found")
	}
	if update.NewTitle != nil {
		row.Title = *update.NewTitle
	}
	if update.InTree != nil {
		row.InTree = *update.InTree
	}
	if update.HasTreeOrder {
		row.ParentID = update.ParentID
		row.SortOrder = update.SortOrder
	}
	row.UpdatedAt = update.At
	h.notes[update.NoteID] = row
	return nil
}

func (h *fakeNoteHost) ResolveIssueRef(_ context.Context, ref string) (string, bool, error) {
	return ref, true, nil
}
func (h *fakeNoteHost) IssueAcceptanceNote(_ context.Context, _ string) (*IssueAcceptanceNote, error) {
	return nil, nil
}
func (h *fakeNoteHost) IsAcceptanceNoteDispatched(_ context.Context, noteID protocol.NoteId) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.dispatchedAcc[noteID], nil
}
func (h *fakeNoteHost) IssueRepo(_ context.Context, _ string) (*string, bool, error) {
	return nil, false, nil
}
func (h *fakeNoteHost) ReadAttachmentForImport(_ context.Context, _ string) (*ImportedAttachment, error) {
	return nil, nil
}

func makeTestPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{R: 20, G: 120, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func TestNoteManagerAllFourPrimitivesAndDotPrefixIsolation(t *testing.T) {
	ctx := context.Background()
	host := newFakeNoteHost()
	defer func() { _ = host.tasks.Shutdown(time.Second) }()
	storage := OpenNoteStorage(t.TempDir(), host.Clock())
	mgr := OpenNoteManager(host, storage)
	mgr.SetStreamBatchWindow(0)

	user := Maker{From: "user", By: NoteUserOrigin}
	for _, ty := range protocol.AllNoteTypes {
		created, err := mgr.Create(ctx, user, protocol.NoteRequest{
			Title:    "Launch " + string(ty),
			NoteType: ty,
		})
		if err != nil {
			t.Fatalf("create %s: %v", ty, err)
		}
		if created.Preview == nil {
			t.Fatalf("expected non-nil preview for %s", ty)
		}

		// Force `.preview.json` and `.cover-*.png` dot-prefix caches onto disk.
		_ = storage.Preview(string(created.ID), ty, created.Seq)
		pngData := base64.StdEncoding.EncodeToString(makeTestPNG(16, 12))
		seq := created.Seq
		_, err = mgr.SetCover(ctx, protocol.NoteCoverSetRequest{
			ID:   created.ID,
			Seq:  &seq,
			Mime: new("image/png"),
			Data: &pngData,
		})
		if err != nil {
			t.Fatalf("set capture cover for %s: %v", ty, err)
		}

		// Dot-prefix derived caches MUST NEVER leak into ListFiles.
		listed, err := mgr.ListFiles(ctx, protocol.NoteFileListRequest{ID: created.ID})
		if err != nil {
			t.Fatalf("list files %s: %v", ty, err)
		}
		for _, fm := range listed.Files {
			if strings.HasPrefix(filepath.Base(fm.Path), ".") {
				t.Fatalf("dot-prefix derived cache %q leaked into ListFiles", fm.Path)
			}
		}
		if len(listed.Files) < 2 {
			t.Fatalf("expected manifest.json + entry file for %s, got %d", ty, len(listed.Files))
		}
	}
}

func TestExpectedHashConflictReturnsBizCodeNoteRefused(t *testing.T) {
	ctx := context.Background()
	host := newFakeNoteHost()
	defer func() { _ = host.tasks.Shutdown(time.Second) }()
	storage := OpenNoteStorage(t.TempDir(), host.Clock())
	mgr := OpenNoteManager(host, storage)
	mgr.SetStreamBatchWindow(0)

	user := Maker{From: "user", By: NoteUserOrigin}
	n, err := mgr.Create(ctx, user, protocol.NoteRequest{Title: "Spec", NoteType: protocol.NoteTypeDoc})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	fc, err := mgr.GetFile(ctx, protocol.NoteFileGetRequest{ID: n.ID, Path: DocFilePath})
	if err != nil {
		t.Fatalf("get file: %v", err)
	}

	// Wrong expectedHash must fail with BizCodeNoteRefused.
	staleHash := "0000000000000000000000000000000000000000000000000000000000000000"
	_, err = mgr.WriteFilesWithMeta(ctx, user, protocol.NoteFileWriteRequest{
		ID: n.ID,
		Files: []protocol.NoteFileWriteItem{{
			Path:         DocFilePath,
			Content:      fc.Content,
			ExpectedHash: &staleHash,
		}},
	}, CommitMetaForMaker(user, nil, host.Now()))
	if err == nil {
		t.Fatalf("expected conflict error on wrong expectedHash")
	}
	apiErr := AsApiError(err)
	if apiErr.BizCode != protocol.BizCodeNoteRefused {
		t.Fatalf("expected BizCodeNoteRefused, got %v (%s)", apiErr.BizCode, apiErr.Message)
	}

	// Matching expectedHash succeeds.
	res, err := mgr.WriteFilesWithMeta(ctx, user, protocol.NoteFileWriteRequest{
		ID: n.ID,
		Files: []protocol.NoteFileWriteItem{{
			Path:         DocFilePath,
			Content:      fc.Content,
			ExpectedHash: &fc.Hash,
		}},
	}, CommitMetaForMaker(user, nil, host.Now()))
	if err != nil {
		t.Fatalf("write with valid expectedHash failed: %v", err)
	}
	if res.Seq != 2 {
		t.Fatalf("expected seq 2, got %d", res.Seq)
	}
}

func TestHumanTouchAntiOverwriteSuggestionFlow(t *testing.T) {
	ctx := context.Background()
	host := newFakeNoteHost()
	defer func() { _ = host.tasks.Shutdown(time.Second) }()
	storage := OpenNoteStorage(t.TempDir(), host.Clock())
	mgr := OpenNoteManager(host, storage)
	mgr.SetStreamBatchWindow(0)

	human := Maker{From: "user", By: NoteUserOrigin}
	agent := Maker{From: "sess_1", By: "agent:planner"}

	n, err := mgr.Create(ctx, human, protocol.NoteRequest{Title: "Design RFC", NoteType: protocol.NoteTypeDoc})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// Human edits structure/doc.json -> recorded in HumanTouchedPaths.
	humanDoc := DocDocument{
		Version: 1,
		Blocks: []protocol.DocBlock{{
			ID:   "b1",
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Human draft referencing #42"}},
		}},
	}
	humanJSON, _ := SerializeDocDocument(&humanDoc)
	_, err = mgr.WriteFilesWithMeta(ctx, human, protocol.NoteFileWriteRequest{
		ID:    n.ID,
		Files: []protocol.NoteFileWriteItem{{Path: DocFilePath, Content: humanJSON}},
	}, CommitMetaForMaker(human, new("human edit"), host.Now()))
	if err != nil {
		t.Fatalf("human write: %v", err)
	}

	// Agent writes to same human-touched path -> diverted into open Suggestion, disk untouched!
	agentDoc := DocDocument{
		Version: 1,
		Blocks: []protocol.DocBlock{{
			ID:   "b1",
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Agent rewrite"}},
		}},
	}
	agentJSON, _ := SerializeDocDocument(&agentDoc)
	agentRes, err := mgr.WriteFilesWithMeta(ctx, agent, protocol.NoteFileWriteRequest{
		ID:      n.ID,
		Files:   []protocol.NoteFileWriteItem{{Path: DocFilePath, Content: agentJSON}},
		Summary: new("polish wording"),
	}, CommitMetaForMaker(agent, new("polish wording"), host.Now()))
	if err != nil {
		t.Fatalf("agent write: %v", err)
	}
	if agentRes.Suggestions == nil || len(*agentRes.Suggestions) != 1 {
		t.Fatalf("expected 1 diverted suggestion, got %+v", agentRes.Suggestions)
	}
	if len(agentRes.Files) != 0 {
		t.Fatalf("expected 0 direct file writes when diverted, got %d", len(agentRes.Files))
	}

	// Disk still has human draft!
	onDisk, _ := mgr.GetFile(ctx, protocol.NoteFileGetRequest{ID: n.ID, Path: DocFilePath})
	if !strings.Contains(onDisk.Content, "Human draft") {
		t.Fatalf("expected human content preserved on disk, got %q", onDisk.Content)
	}

	// Human accepts suggestion -> applied cleanly!
	sugID := (*agentRes.Suggestions)[0].ID
	accepted, err := mgr.AcceptSuggestion(ctx, human, protocol.NoteSuggestionAcceptInput{
		ID:         n.ID,
		Suggestion: sugID,
	})
	if err != nil {
		t.Fatalf("accept suggestion: %v", err)
	}
	if accepted.Status != protocol.SuggestionStatusAccepted {
		t.Fatalf("expected accepted status, got %s", accepted.Status)
	}
	afterDisk, _ := mgr.GetFile(ctx, protocol.NoteFileGetRequest{ID: n.ID, Path: DocFilePath})
	if !strings.Contains(afterDisk.Content, "Agent rewrite") {
		t.Fatalf("expected accepted suggestion content on disk, got %q", afterDisk.Content)
	}
}

func TestOriginWriteBatcherCoalescesRapidWrites(t *testing.T) {
	ctx := context.Background()
	host := newFakeNoteHost()
	defer func() { _ = host.tasks.Shutdown(time.Second) }()
	storage := OpenNoteStorage(t.TempDir(), host.Clock())
	mgr := OpenNoteManager(host, storage)
	mgr.SetStreamBatchWindow(40 * time.Millisecond)

	user := Maker{From: "user", By: NoteUserOrigin}
	n, err := mgr.Create(ctx, user, protocol.NoteRequest{Title: "Streamed", NoteType: protocol.NoteTypeDoc})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	var wg sync.WaitGroup
	errs := make([]error, 3)
	seqs := make([]int64, 3)
	for i := range 3 {
		wg.Add(1)
		idx := i
		go func() {
			defer wg.Done()
			doc := DocDocument{
				Version: 1,
				Blocks: []protocol.DocBlock{{
					ID:   "b1",
					Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "rev-" + string(rune('A'+idx))}},
				}},
			}
			raw, _ := SerializeDocDocument(&doc)
			res, err := mgr.WriteFilesWithMeta(ctx, user, protocol.NoteFileWriteRequest{
				ID:    n.ID,
				Files: []protocol.NoteFileWriteItem{{Path: DocFilePath, Content: raw}},
			}, CommitMetaForMaker(user, nil, host.Now()))
			errs[idx] = err
			seqs[idx] = res.Seq
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("write %d failed: %v", i, err)
		}
	}
	if seqs[0] != seqs[1] || seqs[1] != seqs[2] || seqs[0] != 2 {
		t.Fatalf("expected all 3 batched writes to coalesce into seq 2, got %v", seqs)
	}
}

func TestColdBootSeedFromDirectoryAndRejectCorruptSnapshot(t *testing.T) {
	ctx := context.Background()
	host := newFakeNoteHost()
	defer func() { _ = host.tasks.Shutdown(time.Second) }()
	homeDir := t.TempDir()
	storage := OpenNoteStorage(homeDir, host.Clock())
	mgr := OpenNoteManager(host, storage)
	mgr.SetStreamBatchWindow(0)

	noteID := protocol.NoteId("note_cold_boot")
	noteDir := filepath.Join(homeDir, "note", string(noteID))
	if err := os.MkdirAll(filepath.Join(noteDir, "structure"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := DefaultManifest(string(noteID), protocol.NoteTypeDoc, "Directory Note")
	mJSON, _ := SerializeManifest(&manifest)
	docJSON := `{"version":1,"blocks":[{"id":"b1","type":"heading","level":1,"text":"Seeded From Disk"},{"id":"b2","type":"prose","text":"See [[note:note_other]] and #123"}]}`
	if err := os.WriteFile(filepath.Join(noteDir, ManifestFile), []byte(mJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(noteDir, "structure", "doc.json"), []byte(docJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	host.mu.Lock()
	host.notes[noteID] = NoteRow{
		ID:        noteID,
		Title:     "Directory Note",
		NoteType:  protocol.NoteTypeDoc,
		InTree:    true,
		ByID:      NoteUserOrigin,
		ByName:    "User",
		Version:   1,
		Seq:       3,
		CreatedAt: 1000,
		UpdatedAt: 2000,
	}
	// Corrupt / non-VVCR snapshot bytes must surface an error honestly rather than silently re-seeding.
	host.snapshots[noteID] = []byte("LORO_LEGACY_BINARY_SNAPSHOT_BYTES")
	host.mu.Unlock()

	if _, err := mgr.CollabExport(ctx, protocol.NoteCollabExportRequest{ID: noteID}); err == nil {
		t.Fatalf("expected corrupt snapshot decode error, got nil")
	}

	// Removing the corrupt snapshot slot allows clean cold-boot seeding when no snapshot exists yet.
	host.mu.Lock()
	delete(host.snapshots, noteID)
	host.mu.Unlock()

	exported, err := mgr.CollabExport(ctx, protocol.NoteCollabExportRequest{ID: noteID})
	if err != nil {
		t.Fatalf("cold-boot CollabExport failed: %v", err)
	}
	if !exported.Snapshot || exported.Update == "" {
		t.Fatalf("expected seeded VVCR snapshot from cold-boot")
	}
	snapBytes, err := base64.StdEncoding.DecodeString(exported.Update)
	if err != nil {
		t.Fatalf("decode exported update: %v", err)
	}
	hydrated, err := CollabDocFromSnapshot(snapBytes)
	if err != nil {
		t.Fatalf("re-hydrate cold-booted VVCR snapshot: %v", err)
	}
	blocks := hydrated.ExportDocBlocks()
	if len(blocks) != 2 || blocks[0].Kind.Heading.Text != "Seeded From Disk" {
		t.Fatalf("unexpected cold-boot blocks: %+v", blocks)
	}

	// DocApplyOps works seamlessly on the cold-booted note + UndoOrigin works!
	agent := Maker{From: "sess_9", By: "agent:writer"}
	view, err := mgr.DocApplyOps(ctx, agent, protocol.NoteDocApplyOpsRequest{
		ID: noteID,
		Ops: []protocol.DocMutationOp{{
			Op: protocol.DocMutationOpTextDiff,
			TextDiff: &protocol.DocMutationTextDiff{
				BlockId:     "b2",
				Offset:      0,
				DeleteCount: 0,
				Insert:      "[AI] ",
			},
		}},
		Origin: new("agent:writer"),
	})
	if err != nil {
		t.Fatalf("DocApplyOps: %v", err)
	}
	if !strings.HasPrefix(view.Blocks[1].Kind.Prose.Text, "[AI] See") {
		t.Fatalf("expected agent prefix, got %q", view.Blocks[1].Kind.Prose.Text)
	}
	if _, err := mgr.HistoryUndoOrigin(ctx, Maker{From: "user", By: NoteUserOrigin}, protocol.NoteHistoryUndoOriginRequest{
		ID:     noteID,
		Origin: "agent:writer",
	}); err != nil {
		t.Fatalf("HistoryUndoOrigin: %v", err)
	}
	viewAfterUndo, err := mgr.DocView(ctx, noteID)
	if err != nil {
		t.Fatalf("DocView after undo: %v", err)
	}
	if viewAfterUndo.Blocks[1].Kind.Prose.Text != "See [[note:note_other]] and #123" {
		t.Fatalf("expected original text after UndoOrigin, got %q", viewAfterUndo.Blocks[1].Kind.Prose.Text)
	}
}

func TestPageTreeCyclePreventionAndDeletePromotion(t *testing.T) {
	ctx := context.Background()
	host := newFakeNoteHost()
	defer func() { _ = host.tasks.Shutdown(time.Second) }()
	storage := OpenNoteStorage(t.TempDir(), host.Clock())
	mgr := OpenNoteManager(host, storage)
	mgr.SetStreamBatchWindow(0)

	user := Maker{From: "user", By: NoteUserOrigin}
	a, err := mgr.Create(ctx, user, protocol.NoteRequest{Title: "A", NoteType: protocol.NoteTypeDoc})
	if err != nil {
		t.Fatal(err)
	}
	b, err := mgr.Create(ctx, user, protocol.NoteRequest{Title: "B", NoteType: protocol.NoteTypeDoc, ParentId: &a.ID})
	if err != nil {
		t.Fatal(err)
	}
	c, err := mgr.Create(ctx, user, protocol.NoteRequest{Title: "C", NoteType: protocol.NoteTypeDoc, ParentId: &b.ID})
	if err != nil {
		t.Fatal(err)
	}

	// Moving A under C creates a cycle A -> B -> C -> A -> must be refused!
	_, err = mgr.MoveInTree(ctx, protocol.NoteTreeMoveRequest{ID: a.ID, ParentId: &c.ID, SortOrder: 0})
	if err == nil || AsApiError(err).BizCode != protocol.BizCodeNoteRefused {
		t.Fatalf("expected BizCodeNoteRefused on cycle move, got %v", err)
	}

	// Self-parenting must be refused!
	_, err = mgr.MoveInTree(ctx, protocol.NoteTreeMoveRequest{ID: a.ID, ParentId: &a.ID, SortOrder: 0})
	if err == nil || AsApiError(err).BizCode != protocol.BizCodeNoteRefused {
		t.Fatalf("expected BizCodeNoteRefused on self-parent, got %v", err)
	}

	// Deleting B promotes C's parent to A!
	if err := mgr.Delete(ctx, b.ID); err != nil {
		t.Fatalf("delete B: %v", err)
	}
	cAfter, err := mgr.Get(ctx, c.ID)
	if err != nil {
		t.Fatalf("get C after deleting B: %v", err)
	}
	if cAfter.ParentId == nil || *cAfter.ParentId != a.ID {
		t.Fatalf("expected C promoted under A (%s), got %+v", a.ID, cAfter.ParentId)
	}
}

func TestPresenceHubTTLAndCanvasGuidanceAndBinarySync(t *testing.T) {
	clock := core.NewManualClock(10_000)
	hubA := NewDefaultPresenceHub(clock)
	hubB := NewDefaultPresenceHub(clock)

	zoom := protocol.JsNumber(1.25)
	p1 := protocol.NotePresence{
		ID:        "agent:architect",
		Name:      "Architect",
		Kind:      protocol.NotePresenceKindHighlight,
		UpdatedAt: 10_000,
		Guidance: &protocol.CanvasGuidance{
			Kind:       protocol.CanvasGuidanceKindFocus,
			ElementIds: []string{"frame_1", "node_2"},
			Zoom:       &zoom,
			DimOthers:  new(true),
		},
	}

	// Rapid same-ms updates + tombstone propagate monotonically.
	for i := range 20 {
		p1.UpdatedAt = 10_000 + int64(i)
		delta, err := hubA.Upsert(p1)
		if err != nil {
			t.Fatalf("upsert: %v", err)
		}
		if err := hubB.Apply(delta); err != nil {
			t.Fatalf("apply: %v", err)
		}
		got, ok := hubB.Get("agent:architect")
		if !ok || got.Guidance == nil || len(got.Guidance.ElementIds) != 2 {
			t.Fatalf("expected guidance synced, got %+v (ok=%v)", got, ok)
		}
	}

	// Advance clock past 30s TTL -> evicted!
	clock.Advance(31 * time.Second)
	evicted := hubB.EvictStale(clock.NowMS())
	if len(evicted) != 1 || evicted[0] != "agent:architect" {
		t.Fatalf("expected agent:architect evicted after 30s TTL, got %v", evicted)
	}
	if !hubB.IsEmpty() {
		t.Fatalf("expected hubB empty after eviction")
	}
}

func TestUnfurlerSSRFGuardRejectsPrivateAndRedirectTargets(t *testing.T) {
	clock := core.NewManualClock(1_700_000_000_000)
	fetcher := &stubFetcher{}
	unfurler := NewUnfurler(clock, fetcher, true)
	ctx := context.Background()

	targets := []string{
		"http://127.0.0.1:8080/internal",
		"https://[::1]/secret",
		"http://169.254.169.254/latest/meta-data/",
		"https://10.0.0.2/admin",
		"https://localhost/admin",
		"https://metadata.google.internal/computeMetadata/v1/",
	}
	for i, target := range targets {
		loc := target
		fetcher.handler = func(_ *http.Request) (*http.Response, error) {
			h := make(http.Header)
			h.Set("Location", loc)
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     h,
				Body:       io.NopCloser(strings.NewReader("")),
			}, nil
		}
		_, err := unfurler.Unfurl(ctx, "https://example.com/hop-"+string(rune('0'+i)))
		if err == nil {
			t.Fatalf("expected SSRF rejection for redirect to %s", target)
		}
		if AsApiError(err).BizCode != protocol.BizCodeNoteRefused {
			t.Fatalf("expected BizCodeNoteRefused for %s, got %v", target, err)
		}
	}
}

func TestCollabRoomCachePinDirtyAndShrinkAndCanvasFlowchart(t *testing.T) {
	cfg := DefaultCollabCacheConfig()
	cfg.Capacity = 2
	cache := NewCollabRoomCache(cfg)

	doc1 := NewCollabDoc()
	_ = doc1.UpsertStoreEntry("structure/doc.json", "json", "application/json", `{"version":1,"blocks":[]}`)
	_ = doc1.Commit(crdt.CommitMeta{Author: "user", Origin: "user", At: 100})

	cache.InsertDirty("n1", doc1, 100)
	cache.Insert("n2", NewCollabDoc(), 101)
	cache.Insert("n3", NewCollabDoc(), 102) // evicts n1 from LRU, but n1 stays pinned in dirty!

	if !cache.IsDirty("n1") {
		t.Fatalf("dirty room n1 must stay pinned after LRU eviction")
	}
	due := cache.DirtyRoomsDue(102)
	if len(due) != 1 || due[0] != "n1" {
		t.Fatalf("expected evicted dirty room n1 to be immediately due, got %v", due)
	}
	payload, err := cache.PrepareFlush("n1", FlushModeCompact)
	if err != nil || payload == nil || len(payload.Snapshot) == 0 || !payload.Compacted {
		t.Fatalf("expected compacted flush payload, got %+v err=%v", payload, err)
	}
	clean, err := cache.MarkFlushedAndShrink("n1", payload.VersionVector, payload.Snapshot, 105)
	if err != nil || !clean || cache.IsDirty("n1") {
		t.Fatalf("expected n1 clean after MarkFlushedAndShrink, clean=%v err=%v", clean, err)
	}

	// Verify Canvas frame + flowchart + sticky + CRDT round-trip.
	board := canvas.DefaultBoardDoc()
	alloc, err := AllocateFrame(&board, protocol.NoteCanvasAllocateFrameRequest{Title: "Architecture"}, "frame_1")
	if err != nil {
		t.Fatalf("AllocateFrame: %v", err)
	}
	flow, err := DrawFlowchart(&board, protocol.NoteCanvasDrawFlowchartRequest{
		FrameId: &alloc.FrameID,
		Nodes: []protocol.CanvasFlowNodeInput{
			{ID: "a", Title: "Client"},
			{ID: "b", Title: "Gateway"},
		},
		Edges: []protocol.CanvasFlowEdgeInput{{From: "a", To: "b", Label: new("RPC")}},
	}, newPrefixedID)
	if err != nil {
		t.Fatalf("DrawFlowchart: %v", err)
	}
	sticky, err := AddSticky(&board, protocol.NoteCanvasAddStickyRequest{
		FrameId:  &alloc.FrameID,
		Category: protocol.CanvasStickyCategoryDecision,
		Title:    "Use pure Go CRDT",
	}, "sticky_1")
	if err != nil {
		t.Fatalf("AddSticky: %v", err)
	}

	collab := NewCollabDoc()
	allPatches := append(append(alloc.Changed, flow.Changed...), sticky.Changed...)
	if err := SyncCanvasPatchesIntoDoc(collab, &board, allPatches); err != nil {
		t.Fatalf("SyncCanvasPatchesIntoDoc: %v", err)
	}
	_ = collab.Commit(crdt.CommitMeta{Author: "agent", Origin: "agent:arch", At: 200})

	projected, ok := ProjectCanvasFromSnapshot(collab.ProjectSnapshot())
	if !ok {
		t.Fatalf("expected projected canvas from snapshot")
	}
	summary := SummarizeCanvas(projected)
	if len(summary.Frames) != 1 || len(summary.Decisions) != 1 || len(summary.FlowEdges) != 1 {
		t.Fatalf("unexpected canvas summary: %+v", summary)
	}
	md := RenderMeetingMinutesMarkdown("Arch Review", "note_canvas_1", summary)
	if !strings.Contains(md, "Use pure Go CRDT") || !strings.Contains(md, "Client --(RPC)--> Gateway") {
		t.Fatalf("unexpected meeting minutes markdown:\n%s", md)
	}

	// Verify CanonicalLink invariants.
	if err := domaincore.RejectHardBlockerRelationName("blocked-by"); err == nil {
		t.Fatalf("expected hard blocker relation rejected")
	}
	sym, err := domaincore.NewCanonicalLink(
		protocol.EntityRef{Kind: protocol.EntityKindNote, ID: "n2"},
		protocol.RelationKindRelated,
		protocol.EntityRef{Kind: protocol.EntityKindNote, ID: "n1"},
		protocol.LinkOriginExplicit,
		nil, "user", 100,
	)
	if err != nil || sym.Source.ID != "n1" || sym.Target.ID != "n2" {
		t.Fatalf("expected symmetric canonical order n1 -> n2, got %+v err=%v", sym, err)
	}
	var rawCheck json.RawMessage
	rawCheck, err = json.Marshal(summary)
	if err != nil || len(rawCheck) == 0 {
		t.Fatalf("marshal summary: %v", err)
	}
}
