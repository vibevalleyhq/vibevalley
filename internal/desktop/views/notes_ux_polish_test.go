package views

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type failingNotesOpTransport struct {
	recordingNotesTransport
	failOps map[string]error
}

func (f *failingNotesOpTransport) Call(ctx context.Context, op string, body json.RawMessage) (bridge.CallReply, error) {
	if err, ok := f.failOps[op]; ok {
		return bridge.CallReply{}, err
	}
	return f.recordingNotesTransport.Call(ctx, op, body)
}

func TestNotesUX018TopBarProgressiveDisclosureAndOutlineToggle(t *testing.T) {
	w, sh, _ := newTestNotesShell(t)
	st := notesStateFor(w)
	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			renderNotesView(w, sh)
		})
	}, 1440, 900)
	tester.Frame()

	// Outline toggle collapses and restores outline panel.
	if err := tester.Click("notes-outline-toggle"); err != nil {
		t.Fatalf("click notes-outline-toggle: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	hidden := st.uxLocked().OutlineHidden
	st.mu.Unlock()
	if !hidden {
		t.Fatalf("expected OutlineHidden=true after toggle")
	}
	if err := tester.Click("notes-outline-toggle"); err != nil {
		t.Fatalf("click notes-outline-toggle 2nd: %v", err)
	}
	tester.Frame()

	// Topbar Share Card button opens Share Card Studio directly (#018 + #107).
	if err := tester.Click("notes-share-card-btn"); err != nil {
		t.Fatalf("click notes-share-card-btn: %v", err)
	}
	tester.Frame()
	if !shareStudioFor(sh).open.Get() {
		t.Fatalf("expected Share Card Studio open after clicking notes-share-card-btn")
	}
	closeShareCardStudio(sh)
	tester.Frame()

	// More menu houses secondary grouped actions (history, undo-origin, markdown, export, files).
	if err := tester.Click("notes-more-menu"); err != nil {
		t.Fatalf("click notes-more-menu: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-menu-history"); err != nil {
		t.Fatalf("click notes-menu-history inside More popover: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	histOpen := st.HistoryOpen
	st.mu.Unlock()
	if !histOpen {
		t.Fatalf("expected HistoryOpen=true after clicking notes-menu-history")
	}
}

func TestVideoUX020AspectPresetsAndCollapsedAdvancedEncoding(t *testing.T) {
	w, sh, _ := newTestNotesShell(t)
	st := videoStateFor(w)
	proj := st.Catalog[0]
	st.openProject(sh, proj)

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			renderVideoView(w, sh)
		})
	}, 1440, 900)
	tester.Frame()

	// Clicking resolution readout opens aspect presets + collapsed advanced encoding bar.
	if err := tester.Click("video-params-trigger"); err != nil {
		t.Fatalf("click video-params-trigger: %v", err)
	}
	tester.Frame()

	// Advanced encoding panel must stay collapsed by default (#020).
	if err := tester.Click("video-codec-hevc"); err == nil {
		t.Fatalf("expected advanced encoding controls hidden before expanding toggle")
	}

	// Clicking 9:16 vertical preset updates project dimensions immediately.
	if err := tester.Click("video-preset-9x16"); err != nil {
		t.Fatalf("click video-preset-9x16: %v", err)
	}
	tester.Frame()
	if proj.Width != 1080 || proj.Height != 1920 || proj.FPS != 60 {
		t.Fatalf("expected 1080x1920@60 after 9:16 preset, got %dx%d@%d", proj.Width, proj.Height, proj.FPS)
	}

	// Expanding advanced encoding exposes Codec / CRF / Bitrate / Audio controls.
	if err := tester.Click("video-advanced-encoding-toggle"); err != nil {
		t.Fatalf("click video-advanced-encoding-toggle: %v", err)
	}
	tester.Frame()
	for _, btn := range []string{"video-codec-hevc", "video-crf-dec", "video-bitrate-inc", "video-audio-rate-toggle"} {
		if err := tester.Click(btn); err != nil {
			t.Fatalf("click %s: %v", btn, err)
		}
		tester.Frame()
	}
	st.mu.Lock()
	ux := *st.uxLocked()
	st.mu.Unlock()
	if ux.Codec != "HEVC" || ux.CRF != 16 || ux.BitrateMbps != 14 || ux.AudioRateHz != 44100 {
		t.Fatalf("unexpected advanced encoding state: %+v", ux)
	}
}

func TestNotesUX033PerNoteIndependentScrollRestoration(t *testing.T) {
	w, sh, _ := newTestNotesShell(t)
	st := notesStateFor(w)
	// Seed enough blocks so the document scroll container has real scrollable height.
	var longBlocks []protocol.DocBlock
	for i := range 30 {
		longBlocks = append(longBlocks, protocol.DocBlock{
			ID:   "blk_s_" + string(rune('a'+i%26)) + string(rune('0'+i/26)),
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Scroll continuity test paragraph line content for per-note restoration."}},
		})
	}
	st.mu.Lock()
	st.LoadedCustomDoc = true
	st.DocBlocks = longBlocks
	st.mu.Unlock()

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			renderNotesView(w, sh)
		})
	}, 1440, 600)
	tester.Frame()

	// Scroll note-arch to Y=320 and render a frame so ScrollState applies it.
	st.docScroll.ScrollTo(0, 320)
	tester.Frame()
	archY := st.docScroll.Y()
	if archY <= 0 {
		t.Fatalf("expected positive docScroll.Y() on note-arch after scroll, got %v", archY)
	}

	// Switch to unvisited note-oauth -> must start at Y=0 and remember note-arch's Y.
	st.selectAndLoadNoteRPC(sh, noteEntry{ID: "note-oauth", Title: "OAuth2", NoteType: protocol.NoteTypeDoc, Default: notesTabEditor})
	tester.Frame()
	if got := st.docScroll.Y(); got != 0 {
		t.Fatalf("expected unvisited note to reset scroll to 0, got %v", got)
	}
	if got := st.noteScrollOffset("note-arch"); got != archY {
		t.Fatalf("expected saved scroll offset %v for note-arch, got %v", archY, got)
	}

	// Scroll note-oauth to Y=140, switch back to note-arch -> must restore archY.
	st.docScroll.ScrollTo(0, 140)
	tester.Frame()
	oauthY := st.docScroll.Y()
	if oauthY <= 0 {
		t.Fatalf("expected positive docScroll.Y() on note-oauth, got %v", oauthY)
	}
	st.selectAndLoadNoteRPC(sh, noteEntry{ID: "note-arch", Title: "Arch", NoteType: protocol.NoteTypeDoc, Default: notesTabEditor})
	tester.Frame()
	if got := st.docScroll.Y(); got != archY {
		t.Fatalf("expected restored scroll %v for note-arch, got %v", archY, got)
	}

	// Switch back to note-oauth -> must restore oauthY.
	st.selectAndLoadNoteRPC(sh, noteEntry{ID: "note-oauth", Title: "OAuth2", NoteType: protocol.NoteTypeDoc, Default: notesTabEditor})
	tester.Frame()
	if got := st.docScroll.Y(); got != oauthY {
		t.Fatalf("expected restored scroll %v for note-oauth, got %v", oauthY, got)
	}

	// Creating a brand-new note starts at top (Y=0).
	st.createNoteRPC(sh, "Brand New Note", protocol.NoteTypeDoc, "")
	tester.Frame()
	if got := st.docScroll.Y(); got != 0 {
		t.Fatalf("expected newly created note to start at Y=0, got %v", got)
	}
}

func TestNotesUX046SlashCommandFilteringAndKeyboardInsert(t *testing.T) {
	w, sh, b := newTestNotesShell(t)
	w.Bind(sh)
	tr := newStatefulEditorTransport()
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh.Navigate(string(shell.RouteNotes))
	st := notesStateFor(w)
	st.selectAndLoadNoteRPC(sh, noteEntry{ID: "note-oauth", Title: "OAuth Design", NoteType: protocol.NoteTypeDoc})

	// Verify filtering for all 5 requested commands.
	for _, tc := range []struct {
		draft  string
		wantID string
	}{
		{"/code", "code"},
		{"/todo", "todo"},
		{"/quote", "quote"},
		{"/image", "image"},
		{"/share", "share"},
	} {
		_, items, open := filterNotesSlashCommands(sh, tc.draft)
		if !open || len(items) == 0 || items[0].ID != tc.wantID {
			t.Fatalf("filterNotesSlashCommands(%q): open=%v items=%+v, want top ID %q", tc.draft, open, items, tc.wantID)
		}
	}

	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	// Edit b2 -> type "/todo" -> press Enter -> converts b2 to Todo block purely via keyboard.
	if err := tester.Click("notes-block-b2"); err != nil {
		t.Fatalf("click notes-block-b2: %v", err)
	}
	tester.Frame()
	st.EditDraft.Set("/todo")
	st.mu.Lock()
	st.SlashMenuOpen = true
	st.SlashAfterBlockID = "b2"
	st.SlashMenuIdx = 0
	st.mu.Unlock()
	st.bumpOverlay(sh)
	tester.Frame()

	tester.Key(0, myui.KeyEnter)
	tester.Frame()
	st.mu.Lock()
	gotKind := st.DocBlocks[1].Kind.Type
	st.mu.Unlock()
	if gotKind != protocol.BlockKindTypeTodo {
		t.Fatalf("expected /todo + Enter to create Todo block, got %s", gotKind)
	}

	// Execute /image -> inserts media block and opens asset panel.
	_, imgItems, _ := filterNotesSlashCommands(sh, "/image")
	st.executeSlashCommand(sh, "note-oauth", "b2", imgItems[0])
	st.mu.Lock()
	assetOpen := st.AssetPanelOpen
	hasMedia := false
	for _, blk := range st.DocBlocks {
		if blk.Kind.Type == protocol.BlockKindTypeMedia {
			hasMedia = true
		}
	}
	st.mu.Unlock()
	if !assetOpen || !hasMedia {
		t.Fatalf("expected /image to insert media block and open AssetPanelOpen, assetOpen=%v hasMedia=%v", assetOpen, hasMedia)
	}

	// Execute /share -> opens Share Card Studio.
	_, shareItems, _ := filterNotesSlashCommands(sh, "/share")
	st.executeSlashCommand(sh, "note-oauth", "b2", shareItems[0])
	if !shareStudioFor(sh).open.Get() {
		t.Fatalf("expected /share command to open Share Card Studio")
	}
}

func TestNotesUX060OptimisticTreeRenameMoveAndRollback(t *testing.T) {
	w, sh, b := newTestNotesShell(t)
	tr := &failingNotesOpTransport{failOps: make(map[string]error)}
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	st := notesStateFor(w)

	// 1. Optimistic rename succeeds and persists via note.update.
	if !st.optimisticRenameNoteRPC(sh, "note-oauth", "OAuth2 安全轮换规范 v2") {
		t.Fatalf("expected optimistic rename to succeed")
	}
	if !tr.hasOp(protocol.EndpointNoteUpdate.Op()) {
		t.Fatalf("expected note.update RPC call")
	}

	// 2. Rename RPC failure rolls back title & restores focus to rename input.
	tr.failOps[protocol.EndpointNoteUpdate.Op()] = errors.New("permission denied")
	if st.optimisticRenameNoteRPC(sh, "note-oauth", "Will Rollback") {
		t.Fatalf("expected failed rename RPC to return false")
	}
	st.mu.Lock()
	var gotTitle string
	for _, e := range st.Entries {
		if e.ID == "note-oauth" {
			gotTitle = e.Title
		}
	}
	renamingID := st.uxLocked().RenamingNoteID
	draft := st.uxLocked().RenameDraft.Peek()
	st.mu.Unlock()
	if gotTitle != "OAuth2 安全轮换规范 v2" {
		t.Fatalf("expected title rolled back, got %q", gotTitle)
	}
	if renamingID != "note-oauth" || draft != "Will Rollback" {
		t.Fatalf("expected focus restored to rename input with draft preserved, got id=%q draft=%q", renamingID, draft)
	}

	// 3. Optimistic move succeeds; RPC failure rolls back ParentID & reopens move picker.
	if !st.optimisticMoveNoteRPC(sh, "note-oauth", "") {
		t.Fatalf("expected move to root to succeed")
	}
	if !tr.hasOp(protocol.EndpointNoteTreeMove.Op()) {
		t.Fatalf("expected note.tree.move RPC call")
	}
	tr.failOps[protocol.EndpointNoteTreeMove.Op()] = errors.New("conflict")
	if st.optimisticMoveNoteRPC(sh, "note-oauth", "note-arch") {
		t.Fatalf("expected failed move RPC to return false")
	}
	st.mu.Lock()
	var parentAfterRollback string
	for _, e := range st.Entries {
		if e.ID == "note-oauth" {
			parentAfterRollback = e.ParentID
		}
	}
	movingID := st.uxLocked().MovingNoteID
	st.mu.Unlock()
	if parentAfterRollback != "" || movingID != "note-oauth" {
		t.Fatalf("expected move rollback to root & MovingNoteID restored, got parent=%q moving=%q", parentAfterRollback, movingID)
	}
}

func TestNotesUX070SoftDeleteUndoToastForNotesAndFiles(t *testing.T) {
	w, sh, b := newTestNotesShell(t)
	tr := &recordingNotesTransport{}
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	st := notesStateFor(w)

	origCount := len(st.Entries)
	target := st.Entries[1] // note-oauth
	trashID := st.softDeleteNoteRPC(sh, target)
	if trashID == "" {
		t.Fatalf("expected non-empty trashID")
	}
	if len(st.Entries) != origCount-1 {
		t.Fatalf("expected immediate optimistic removal from Entries, got %d vs %d", len(st.Entries), origCount-1)
	}
	if tr.hasOp(protocol.EndpointNoteDelete.Op()) {
		t.Fatalf("expected note.delete NOT called while inside 8s undo window")
	}

	// Verify Undo toast was pushed via shell.NotifyUndo and triggers restore!
	toasts := sh.Toasts.Items()
	if len(toasts) == 0 || toasts[len(toasts)-1].ActionLabel == "" {
		t.Fatalf("expected Undo toast with ActionLabel, got %+v", toasts)
	}
	if !sh.Toasts.TriggerAction(toasts[len(toasts)-1].ID) {
		t.Fatalf("expected TriggerAction on Undo toast to succeed")
	}
	if len(st.Entries) != origCount {
		t.Fatalf("expected note restored after Undo click, got %d entries", len(st.Entries))
	}

	// Non-undone soft delete commits note.delete when TTL expires.
	trashID2 := st.softDeleteNoteRPC(sh, target)
	st.commitSoftDeletedNote(sh, trashID2)
	if !tr.hasOp(protocol.EndpointNoteDelete.Op()) {
		t.Fatalf("expected note.delete RPC called after commitSoftDeletedNote")
	}

	// Regular note file soft-deletes with Undo toast; irreversible doc.json retains confirmation.
	if !isIrreversibleNoteFile("structure/doc.json") || isIrreversibleNoteFile("structure/notes.md") {
		t.Fatalf("unexpected isIrreversibleNoteFile classification")
	}
	st.mu.Lock()
	st.NoteFiles = []protocol.NoteFileMeta{
		{Path: "structure/doc.json", Mime: "application/json", Size: 200},
		{Path: "structure/notes.md", Mime: "text/markdown", Size: 80},
	}
	st.mu.Unlock()
	fileTrash := st.softDeleteNoteFileRPC(sh, "note-arch", st.NoteFiles[1])
	if fileTrash == "" || len(st.NoteFiles) != 1 {
		t.Fatalf("expected regular file soft-deleted immediately, len=%d", len(st.NoteFiles))
	}
	ftoasts := sh.Toasts.Items()
	if !sh.Toasts.TriggerAction(ftoasts[len(ftoasts)-1].ID) {
		t.Fatalf("expected Undo toast for deleted file to trigger")
	}
	if len(st.NoteFiles) != 2 {
		t.Fatalf("expected soft-deleted note file restored via Undo, got %d files", len(st.NoteFiles))
	}
}

func TestNotesUX083BrokenLocalImagePlaceholderReselectAndReveal(t *testing.T) {
	tmpDir := t.TempDir()
	missingPath := filepath.Join(tmpDir, "missing.png")
	corruptPath := filepath.Join(tmpDir, "corrupt.png")
	validPath := filepath.Join(tmpDir, "valid.png")
	if err := os.WriteFile(corruptPath, []byte("not-a-valid-image"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(validPath, tiny1x1PNG, 0o600); err != nil {
		t.Fatal(err)
	}

	if h := inspectLocalImageFile(missingPath, ""); !h.Missing {
		t.Fatalf("expected missing local image flagged missing, got %+v", h)
	}
	if h := inspectLocalImageFile(corruptPath, ""); !h.Missing {
		t.Fatalf("expected corrupt local image flagged missing, got %+v", h)
	}
	if h := inspectLocalImageFile(validPath, ""); h.Missing {
		t.Fatalf("expected valid PNG flagged healthy, got %+v", h)
	}

	w, sh, _ := newTestNotesShell(t)
	st := notesStateFor(w)
	st.mu.Lock()
	st.LoadedCustomDoc = true
	st.DocBlocks = []protocol.DocBlock{
		{ID: "blk_img_broken", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeMedia, Media: &protocol.BlockMedia{MediaKind: protocol.MediaKindImage, Src: missingPath}}},
	}
	st.mu.Unlock()

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			renderNotesView(w, sh)
		})
	}, 1440, 900)
	tester.Frame()

	// Clicking "Reveal in Finder" resolves nearest existing parent folder safely.
	if err := tester.Click("notes-broken-img-reveal-blk_img_broken"); err != nil {
		t.Fatalf("click notes-broken-img-reveal-blk_img_broken: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	revealed := st.uxLocked().LastRevealedPath
	st.mu.Unlock()
	if revealed != tmpDir {
		t.Fatalf("expected nearest existing parent dir %q revealed, got %q", tmpDir, revealed)
	}

	// Relinking to validPath clears placeholder card and renders healthy media block.
	if !st.relinkMediaBlockPathRPC(sh, "note-arch", "blk_img_broken", validPath) {
		t.Fatalf("expected relinkMediaBlockPathRPC to succeed")
	}
	tester.Frame()
	if err := tester.Click("notes-broken-img-reveal-blk_img_broken"); err == nil {
		t.Fatalf("expected broken image card gone after relinking valid PNG")
	}
}

func TestNotesUX095BacklinksPillAndDirectNavigation(t *testing.T) {
	w, sh, b := newTestNotesShell(t)
	b.ApplyBundle(protocol.SliceMaskBoard|protocol.SliceMaskSessions, protocol.SliceBundle{
		Board: protocol.BoardSlice{
			Seq: 1,
			Issues: []protocol.Issue{
				{Id: "iss-1", Number: 5, Title: "OAuth2 令牌轮换实现", BodyNoteId: "note-arch", Status: protocol.IssueStatusInProgress},
				{Id: "iss-2", Number: 14, Title: "入职协同单验收", Description: "参考文档 note-arch 排期", Status: protocol.IssueStatusTodo},
			},
		},
		Sessions: protocol.SessionsSlice{
			Seq: 1,
			Sessions: []protocol.SessionView{
				{Id: "sess-42", Name: "网关压测会话", Brief: "依据 note-arch 排查防重放"},
			},
		},
	})

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			renderNotesView(w, sh)
		})
	}, 1440, 900)
	tester.Frame()

	// Multiple references -> clicking pill opens popover -> clicking item jumps to /board with issue selected.
	if err := tester.Click("notes-backlinks-pill"); err != nil {
		t.Fatalf("click notes-backlinks-pill: %v", err)
	}
	tester.Frame()
	if err := tester.Click("notes-backlink-item-0"); err != nil {
		t.Fatalf("click notes-backlink-item-0: %v", err)
	}
	tester.Frame()
	if sh.Route != shell.RouteBoard || w.SelectedIssueID != "iss-1" {
		t.Fatalf("expected navigation to /board with SelectedIssueID=iss-1, got route=%s issue=%q", sh.Route, w.SelectedIssueID)
	}
}

func TestNotesUX107ParagraphDispatchToProjectAgentAndShareCard(t *testing.T) {
	w, sh, _ := newTestNotesShell(t)
	st := notesStateFor(w)
	st.mu.Lock()
	st.LoadedCustomDoc = true
	st.DocBlocks = []protocol.DocBlock{
		{ID: "blk_req", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "实现 OAuth2 Refresh Token 并发防重放锁"}}},
	}
	st.EditingBlockID = "blk_req"
	st.BlockActionsOpen = true
	st.mu.Unlock()
	st.EditDraft.Set("实现 OAuth2 Refresh Token 并发防重放锁")

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			renderNotesView(w, sh)
		})
	}, 1440, 900)
	tester.Frame()

	// 1. Click Share Card intent button on active block -> opens Share Card Studio with paragraph text.
	if err := tester.Click("notes-block-share-card-blk_req"); err != nil {
		t.Fatalf("click notes-block-share-card-blk_req: %v", err)
	}
	tester.Frame()
	studio := shareStudioFor(sh)
	if !studio.open.Get() || !strings.Contains(studio.textSig.Get(), "OAuth2 Refresh Token") {
		t.Fatalf("expected Share Card Studio open with paragraph text, open=%v text=%q", studio.open.Get(), studio.textSig.Get())
	}
	closeShareCardStudio(sh)

	// 2. Click Send to Agent intent button -> prefills Projects ChatDraft & navigates to /projects.
	st.mu.Lock()
	st.BlockActionsOpen = true
	st.mu.Unlock()
	st.bumpOverlay(sh)
	tester.Frame()
	if err := tester.Click("notes-block-send-agent-blk_req"); err != nil {
		t.Fatalf("click notes-block-send-agent-blk_req: %v", err)
	}
	tester.Frame()
	if sh.Route != shell.RouteProjects {
		t.Fatalf("expected route /projects after dispatching note paragraph, got %s", sh.Route)
	}
	gotDraft := projectsStateFor(w).ChatDraft.Get()
	if !strings.Contains(gotDraft, "OAuth2 Refresh Token 并发防重放锁") {
		t.Fatalf("expected Projects ChatDraft prefilled with note paragraph, got %q", gotDraft)
	}
}
