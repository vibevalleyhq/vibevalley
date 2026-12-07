package views

import (
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	wb "vibevalley.dev/vibevalley/kit/whiteboard"
)

func newTestNotesShell(t *testing.T) (*Workbench, *shell.Shell, *bridge.Bridge) {
	t.Helper()
	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	sh := shell.NewShell(b, platform.NewHost(), false)
	w := &Workbench{
		BoardFilter:      myui.NewSignal(""),
		ChannelDraft:     myui.NewSignal(""),
		LocalMessages:    make(map[string][]LocalChatMessage),
		InboxArchived:    make(map[string]bool),
		RemoteURLInput:   myui.NewSignal(""),
		RemoteTokenInput: myui.NewSignal(""),
	}
	return w, sh, b
}

func TestNotesWorkbenchCRDTAndSuggestionsAndUndo(t *testing.T) {
	w, sh, _ := newTestNotesShell(t)
	st := notesStateFor(w)

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			renderNotesView(w, sh)
		})
	}, 1280, 800)
	tester.Frame()

	// Verify live CRDT peer cursors are initialized and initial suggestion is pending.
	st.mu.Lock()
	if len(st.Peers) < 2 {
		st.mu.Unlock()
		t.Fatalf("expected live CRDT peers, got %d", len(st.Peers))
	}
	if len(st.Suggestions) != 1 || st.Suggestions[0].Status != "pending" {
		st.mu.Unlock()
		t.Fatalf("expected 1 pending note_suggestion, got %+v", st.Suggestions)
	}
	st.mu.Unlock()

	// Accept note_suggestion via UI button click and verify CRDT doc text updates.
	if err := tester.Click("suggestion-accept-sug-1"); err != nil {
		t.Fatalf("click Accept suggestion: %v", err)
	}
	tester.Frame()

	st.mu.Lock()
	b1AfterAccept, _ := st.CRDT.TextGet("b1")
	sugStatus := st.Suggestions[0].Status
	st.mu.Unlock()

	if sugStatus != "accepted" {
		t.Fatalf("expected suggestion status accepted, got %q", sugStatus)
	}
	if !strings.Contains(b1AfterAccept, "non-interleaving") {
		t.Fatalf("expected accepted suggestion text in CRDT block b1, got %q", b1AfterAccept)
	}

	// Undo AI Origin should revert only the agent origin without clobbering human initial text.
	if err := tester.Click("notes-undo-origin"); err != nil {
		t.Fatalf("click Undo AI Origin: %v", err)
	}
	tester.Frame()

	st.mu.Lock()
	b0AfterUndo, _ := st.CRDT.TextGet("b0")
	b1AfterUndo, _ := st.CRDT.TextGet("b1")
	undoCount := st.LastUndoCount
	st.mu.Unlock()

	if undoCount == 0 {
		t.Fatalf("expected undoOrigin to revert at least 1 op")
	}
	if !strings.Contains(b0AfterUndo, "VibeValley Native Notes Workbench") {
		t.Fatalf("human block b0 should remain intact after agent undo, got %q", b0AfterUndo)
	}
	if strings.Contains(b1AfterUndo, "non-interleaving") {
		t.Fatalf("agent suggestion origin should be reverted from b1, got %q", b1AfterUndo)
	}

	// Toggle Favorites filter & create a new note.
	if err := tester.Click("notes-filter-favorites"); err != nil {
		t.Fatalf("click favorites filter: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	if !st.FavoritesOnly {
		st.mu.Unlock()
		t.Fatalf("expected FavoritesOnly=true after click")
	}
	prevCount := len(st.Entries)
	st.mu.Unlock()

	if err := tester.Click("notes-new-note"); err != nil {
		t.Fatalf("click + New Note: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	if len(st.Entries) != prevCount+1 {
		st.mu.Unlock()
		t.Fatalf("expected entry count %d, got %d", prevCount+1, len(st.Entries))
	}
	st.mu.Unlock()

	// Switch through Markdown, Chart, and Dolly preview tabs and render each cleanly.
	for _, tc := range []struct {
		label string
		want  notesTab
	}{
		{"notes-tab-markdown", notesTabMarkdown},
		{"notes-tab-chart", notesTabChart},
		{"notes-tab-dolly", notesTabDolly},
	} {
		if err := tester.Click(tc.label); err != nil {
			t.Fatalf("click %s: %v", tc.label, err)
		}
		tester.Frame()
		st.mu.Lock()
		got := st.ActiveTab
		st.mu.Unlock()
		if got != tc.want {
			t.Fatalf("expected active tab %q, got %q", tc.want, got)
		}
	}

	// Step Dolly stage time.
	if err := tester.Click("notes-dolly-step"); err != nil {
		t.Fatalf("click dolly step: %v", err)
	}
	tester.Frame()
}

func TestNotesBaseAllFourViewsAndAcceptanceLock(t *testing.T) {
	w, sh, _ := newTestNotesShell(t)
	st := notesStateFor(w)

	st.SelectedNoteID.Set("note-tracker")
	st.mu.Lock()
	st.ActiveTab = notesTabBase
	trackerDoc := st.BaseDocs["note-tracker"]
	st.mu.Unlock()

	// Verify real formula evaluation on Base rows (Done rows double points: 8 * 2 = 16).
	sheet := trackerDoc.Sheets[0]
	evalRow0 := note.EvaluateRowFormulas(sheet.Columns, sheet.Rows[0])
	if got := note.CellAsText(evalRow0.Cells["weighted"]); got != "16" {
		t.Fatalf("expected formula cell weighted=16 for Done row, got %q", got)
	}
	evalRow1 := note.EvaluateRowFormulas(sheet.Columns, sheet.Rows[1])
	if got := note.CellAsText(evalRow1.Cells["weighted"]); got != "5" {
		t.Fatalf("expected formula cell weighted=5 for Doing row, got %q", got)
	}

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			renderNotesView(w, sh)
		})
	}, 1280, 800)
	tester.Frame()

	// Cycle all 4 Base views: Table -> Board -> Gallery -> Calendar.
	for _, tc := range []struct {
		btn  string
		kind protocol.BaseViewKind
	}{
		{"base-view-btn-board", protocol.BaseViewKindBoard},
		{"base-view-btn-gallery", protocol.BaseViewKindGallery},
		{"base-view-btn-timeline", protocol.BaseViewKindTimeline},
		{"base-view-btn-table", protocol.BaseViewKindTable},
	} {
		if err := tester.Click(tc.btn); err != nil {
			t.Fatalf("click %s: %v", tc.btn, err)
		}
		tester.Frame()
		st.mu.Lock()
		got := st.BaseViewKind
		st.mu.Unlock()
		if got != tc.kind {
			t.Fatalf("expected BaseViewKind=%q, got %q", tc.kind, got)
		}
	}

	// Switch to Acceptance Base and verify IsAcceptanceTable lock badge & progress.
	st.SelectedNoteID.Set("note-accept")
	st.mu.Lock()
	accDoc := st.BaseDocs["note-accept"]
	st.mu.Unlock()

	if !note.IsAcceptanceTable(accDoc) {
		t.Fatalf("expected note-accept to be recognized as an acceptance table")
	}
	prog := note.AcceptanceProgress(accDoc)
	if prog.Total != 3 || prog.Passed != 1 {
		t.Fatalf("expected acceptance progress 1/3, got %+v", prog)
	}

	tester.Frame()
}

func TestNotesWhiteboardAndCanvasGuidance(t *testing.T) {
	w, sh, _ := newTestNotesShell(t)
	st := notesStateFor(w)

	st.SelectedNoteID.Set("note-canvas")
	st.mu.Lock()
	st.ActiveTab = notesTabWhiteboard
	st.mu.Unlock()

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			renderNotesView(w, sh)
		})
	}, 1280, 800)
	tester.Frame()

	// Switch whiteboard tool via floating tool pill.
	if err := tester.Click("wb-tool-sticky"); err != nil {
		t.Fatalf("click wb-tool-sticky: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	if st.WBCtrl.Tool.Kind != wb.ToolSticky {
		st.mu.Unlock()
		t.Fatalf("expected ToolSticky, got %v", st.WBCtrl.Tool)
	}
	st.mu.Unlock()

	// Trigger CanvasGuidance FocusElement + Highlight.
	if err := tester.Click("wb-guidance-focus"); err != nil {
		t.Fatalf("click wb-guidance-focus: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	if st.WBGuidance.FocusElementID == nil || *st.WBGuidance.FocusElementID != "wb-node-crdt" {
		st.mu.Unlock()
		t.Fatalf("expected CanvasGuidance focus on wb-node-crdt, got %+v", st.WBGuidance)
	}
	if len(st.WBGuidance.HighlightIDs) != 2 {
		st.mu.Unlock()
		t.Fatalf("expected 2 highlighted elements, got %d", len(st.WBGuidance.HighlightIDs))
	}
	st.mu.Unlock()

	// Trigger CanvasGuidance Follow Agent.
	if err := tester.Click("wb-guidance-follow"); err != nil {
		t.Fatalf("click wb-guidance-follow: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	if !st.WBFollowActive || st.WBGuidance.FollowActorID == nil || *st.WBGuidance.FollowActorID != "agent-codex" {
		st.mu.Unlock()
		t.Fatalf("expected FollowActorID=agent-codex, got active=%v guidance=%+v", st.WBFollowActive, st.WBGuidance)
	}
	st.mu.Unlock()

	// Zoom in and reset via HUD buttons.
	if err := tester.Click("wb-zoom-in"); err != nil {
		t.Fatalf("click wb-zoom-in: %v", err)
	}
	tester.Frame()
	if err := tester.Click("wb-zoom-reset"); err != nil {
		t.Fatalf("click wb-zoom-reset: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	if st.WBCamera.Zoom != 1.0 || st.WBCamera.PanX != 0 || st.WBCamera.PanY != 0 {
		st.mu.Unlock()
		t.Fatalf("expected reset camera (0,0,1.0), got %+v", st.WBCamera)
	}
	st.mu.Unlock()
}

func TestMediaLibraryViewsFiltersAnd11StatusBadges(t *testing.T) {
	w, sh, b := newTestNotesShell(t)

	wavFmt := protocol.MediaAudioFormatWav
	jobs := []protocol.MediaJob{
		protocol.NewMediaJobImage(protocol.MediaImageJob{
			Kind:       protocol.MediaImageJobKindImage,
			Id:         "job-img-1",
			Prompt:     "Pixel art Jiangnan village at dusk",
			Model:      "gpt-image-1",
			Connection: "openai",
			Source:     protocol.MediaSource{Kind: protocol.MediaSourceKindUser},
			Phase:      protocol.MediaPhaseReady,
			PhaseText:  "Completed",
		}),
		protocol.NewMediaJobAudio(protocol.MediaAudioJob{
			Kind: protocol.MediaAudioJobKindTranscription,
			MediaAudioJobBase: protocol.MediaAudioJobBase{
				Id:         "job-aud-1",
				Prompt:     "Meeting transcript",
				Model:      "whisper-v3",
				Connection: "openai",
				Source:     protocol.MediaSource{Kind: protocol.MediaSourceKindOrchestrator},
				Phase:      protocol.MediaPhaseGenerating,
				PhaseText:  "Transcribing audio",
				Format:     &wavFmt,
			},
		}),
		protocol.NewMediaJobSpeech(protocol.MediaSpeechJob{
			Kind:       protocol.MediaSpeechJobKindSpeech,
			Id:         "job-spc-1",
			Prompt:     "Daily standup narration",
			Model:      "tts-1-hd",
			Connection: "openai",
			Voice:      "alloy",
			Format:     protocol.MediaAudioFormatMp3,
			Source:     protocol.MediaSource{Kind: protocol.MediaSourceKindUser},
			Phase:      protocol.MediaPhaseDownloadFailed,
			Problem:    "HTTP 503 upstream timeout",
		}),
		protocol.NewMediaJobUnderstanding(protocol.MediaUnderstandingJob{
			Kind:       protocol.MediaUnderstandingJobKindUnderstanding,
			Id:         "job-und-1",
			Prompt:     "Summarize architecture diagram",
			Model:      "gemini-2.5-pro",
			Connection: "gemini",
			Source:     protocol.MediaSource{Kind: protocol.MediaSourceKindOrchestrator},
			Phase:      protocol.MediaUnderstandingPhaseUploading,
			Cleanup:    protocol.MediaCleanupPending,
		}),
	}

	b.ApplyBundle(protocol.SliceMaskOps, protocol.SliceBundle{
		Ops: protocol.OpsSlice{
			Media: &jobs,
			MediaSummary: protocol.MediaSummary{
				ActiveCount: 2,
				ActiveIds:   []string{"job-aud-1", "job-und-1"},
			},
		},
	})

	st := mediaStateFor(w)
	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			renderMediaView(w, sh)
		})
	}, 1280, 800)
	tester.Frame()

	// Select a card and verify inspector follows selection.
	if err := tester.Click("media-card-job-spc-1"); err != nil {
		t.Fatalf("click media card job-spc-1: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	if st.SelectedJobID != "job-spc-1" {
		st.mu.Unlock()
		t.Fatalf("expected SelectedJobID=job-spc-1, got %q", st.SelectedJobID)
	}
	st.mu.Unlock()

	// Toggle List and back to Grid.
	if err := tester.Click("media-mode-list"); err != nil {
		t.Fatalf("click media-mode-list: %v", err)
	}
	tester.Frame()
	st.mu.Lock()
	if st.Mode != mediaViewList {
		st.mu.Unlock()
		t.Fatalf("expected mediaViewList, got %q", st.Mode)
	}
	st.mu.Unlock()

	if err := tester.Click("media-mode-grid"); err != nil {
		t.Fatalf("click media-mode-grid: %v", err)
	}
	tester.Frame()

	// Exercise every category filter tab.
	for _, f := range []struct {
		btn  string
		want mediaFilterKind
	}{
		{"media-filter-image", mediaFilterImage},
		{"media-filter-audio", mediaFilterAudio},
		{"media-filter-speech", mediaFilterSpeech},
		{"media-filter-understanding", mediaFilterUnderstanding},
		{"media-filter-all", mediaFilterAll},
	} {
		if err := tester.Click(f.btn); err != nil {
			t.Fatalf("click %s: %v", f.btn, err)
		}
		tester.Frame()
		st.mu.Lock()
		got := st.Filter
		st.mu.Unlock()
		if got != f.want {
			t.Fatalf("expected filter %q, got %q", f.want, got)
		}
	}

	// Verify all 11 media job states map cleanly to badges & tones.
	all11States := []struct {
		phase string
		label string
		tone  components.TagTone
	}{
		{string(protocol.MediaUnderstandingPhaseAuthorized), "Authorized", components.TagToneInfo},
		{string(protocol.MediaPhaseQueued), "Queued", components.TagToneNeutral},
		{string(protocol.MediaUnderstandingPhaseUploading), "Uploading", components.TagToneInfo},
		{string(protocol.MediaPhaseGenerating), "Generating", components.TagToneWait},
		{string(protocol.MediaPhaseDownloading), "Downloading", components.TagToneInfo},
		{string(protocol.MediaPhaseReady), "Ready", components.TagToneOk},
		{string(protocol.MediaUnderstandingPhaseIncomplete), "Incomplete", components.TagToneWait},
		{string(protocol.MediaPhaseFailed), "Failed", components.TagToneBad},
		{string(protocol.MediaPhaseDownloadFailed), "Download Failed", components.TagToneBad},
		{string(protocol.MediaPhaseCanceled), "Canceled", components.TagToneNeutral},
		{string(protocol.MediaPhaseUnknown), "Unknown", components.TagToneWait},
	}
	for _, tc := range all11States {
		gotLabel, gotTone := mediaStatusBadge(tc.phase)
		if gotLabel != tc.label || gotTone != tc.tone {
			t.Fatalf("mediaStatusBadge(%q) = (%q, %q), want (%q, %q)", tc.phase, gotLabel, gotTone, tc.label, tc.tone)
		}
	}
}
