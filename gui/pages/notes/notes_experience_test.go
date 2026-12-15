package notes

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func noteTester(t *testing.T, sh *shell.Shell) *myui.Tester {
	t.Helper()
	sh.Navigate(string(shell.RouteNotes))
	tt := myui.NewTester(sh.View, 1440, 900)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	return tt
}
func clickNoteControl(t *testing.T, tt *myui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
}

func TestNotesPresenceRequiresCurrentDocument(t *testing.T) {
	st, sh, b := newTestNotesShell(t)
	b.ApplyBundle(protocol.SliceMaskCollab, protocol.SliceBundle{Collab: protocol.CollabSlice{Seq: 8, Chat: &protocol.Chat{UserMentions: []protocol.UserMention{{Message: protocol.ChatMessage{Name: "Only in chat"}}}}}})
	st.Entries = nil
	entry := st.createNoteRPC(sh, "Actual document", protocol.NoteTypeDoc, "")
	now := time.Now().UnixMilli()
	id := st.DocBlocks[0].ID
	ux := st.uxLocked()
	ux.RemotePresences["elsewhere"] = []protocol.NotePresence{{ID: "other", UpdatedAt: now, NodeId: &id}}
	ux.RemotePresences[entry.ID] = []protocol.NotePresence{{ID: "stale", UpdatedAt: now - 60000, NodeId: &id}}
	tt := noteTester(t, sh)
	if _, ok := tt.Find("collab-presence-strip"); ok {
		t.Fatal("channel mention, other document or expired presence shown")
	}
	if got := st.documentPresencesLocked(entry.ID, st.DocBlocks); len(got) != 0 {
		t.Fatalf("unexpected cursors: %v", got)
	}
	ux.RemotePresences[entry.ID] = append(ux.RemotePresences[entry.ID], protocol.NotePresence{ID: "peer", Name: "Live peer", NodeId: &id, UpdatedAt: now})
	st.bump(sh)
	tt.Frame()
	noteBounds(t, tt, "collab-peer-peer")
	if got := st.documentPresencesLocked(entry.ID, st.DocBlocks); len(got) != 1 || got[0].BlockID != id || got[0].ActorID != "peer" {
		t.Fatalf("wrong document cursor: %v", got)
	}
}

func TestNotesSlashVideoLocalizedAndSearchable(t *testing.T) {
	for _, q := range []string{"视频", "shipin", "Video"} {
		t.Run(q, func(t *testing.T) {
			st, sh, _ := newTestNotesShell(t)
			tt := noteTester(t, sh)
			clickNoteControl(t, tt, "notes-new-note")
			clickNoteControl(t, tt, "notes-new-doc")
			tt.Type("/")
			tt.Frame()
			tt.Frame()
			if !tt.HasExactText(locales.NotesSlashGroupEmbeds()) || !tt.HasExactText(locales.NotesSlashVideo()) {
				t.Fatalf("missing localized group or video option: %v", tt.Texts())
			}
			clickNoteControl(t, tt, "notes-slash-search")
			tt.Type(q)
			tt.Frame()
			noteBounds(t, tt, "notes-slash-video")
			if _, ok := tt.Find("notes-slash-image"); ok {
				t.Fatal("search did not narrow results")
			}
			clickNoteControl(t, tt, "notes-slash-video")
			found := false
			for _, blk := range st.DocBlocks {
				if blk.Kind.Media != nil && blk.Kind.Media.MediaKind == protocol.MediaKindVideo {
					found = true
				}
			}
			if !found {
				t.Fatalf("video selection did not create video block")
			}
			if _, items, ok := filterNotesSlashCommands(sh, "/"+q); !ok || len(items) == 0 || items[0].ID != "video" {
				t.Fatal("inline keyboard search differs from menu")
			}
			if len(blockeditor.FilterSlashCommands(blockeditor.DefaultSlashCommands(), q)) == 0 {
				t.Fatal("no grouped results")
			}
		})
	}
}

func TestNotesSuggestionFailureKeepsOriginalAndRetries(t *testing.T) {
	st, sh, b := newTestNotesShell(t)
	tr := &failingNotesOpTransport{failOps: map[string]error{protocol.EndpointNoteSuggestionAccept.Op(): errors.New("connection lost")}}
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatal(err)
	}
	before, _ := st.CRDT.TextGet("b1")
	tt := noteTester(t, sh)
	clickNoteControl(t, tt, "suggestion-accept-sug-1")
	if !tt.HasText(locales.NotesSuggestionUnsynced()) || st.Suggestions[0].Status != "pending" {
		t.Fatalf("missing pending suggestion/error: %v %v", st.notice, st.Suggestions)
	}
	if got, _ := st.CRDT.TextGet("b1"); got != before {
		t.Fatal("failed request changed original text")
	}
	noteBounds(t, tt, "suggestion-accept-sug-1")
	delete(tr.failOps, protocol.EndpointNoteSuggestionAccept.Op())
	clickNoteControl(t, tt, "notes-notice-retry")
	if got, _ := st.CRDT.TextGet("b1"); got == before || st.Suggestions[0].Status != "accepted" || tt.HasText(locales.NotesSuggestionUnsynced()) {
		t.Fatalf("retry did not commit: %s", got)
	}
}

func TestNotesExportFailureCancelAndSave(t *testing.T) {
	st, sh, b := newTestNotesShell(t)
	tr := &failingNotesOpTransport{failOps: map[string]error{protocol.EndpointNoteExportHtml.Op(): errors.New("offline")}}
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatal(err)
	}
	before, _ := st.CRDT.TextGet("b1")
	tt := noteTester(t, sh)
	clickNoteControl(t, tt, "notes-more-menu")
	clickNoteControl(t, tt, "notes-menu-export-html")
	if !tt.HasText(locales.NotesExportFailure()) || st.ExportResult != nil {
		t.Fatal("failed export reported success")
	}
	clickNoteControl(t, tt, "notes-notice-retry")
	if got, _ := st.CRDT.TextGet("b1"); got != before {
		t.Fatal("failed export changed original text")
	}
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "server.html"), filepath.Join(dir, "chosen.html")
	res := protocol.NoteExportHtmlResult{Path: src, Bytes: 4}
	st.finishExport(sh, "note-arch", res, "", nil)
	tt.Frame()
	if !tt.HasText(locales.NotesExportCancelled()) || st.notice.retry != nil {
		t.Fatal("cancel not distinguished")
	}
	st.finishExport(sh, "note-arch", res, dst, nil)
	if _, err := os.Stat(dst); !os.IsNotExist(err) || st.notice.retry == nil {
		t.Fatal("missing export created an empty file")
	}
	if err := os.WriteFile(src, []byte("note"), 0600); err != nil {
		t.Fatal(err)
	}
	st.finishExport(sh, "note-arch", res, dir, nil)
	if st.ExportResult != nil || st.notice.retry == nil {
		t.Fatal("destination write failure reported success")
	}
	st.finishExport(sh, "note-arch", res, dst, nil)
	tt.Frame()
	if got, err := os.ReadFile(dst); err != nil || string(got) != "note" || st.ExportResult == nil || !tt.HasText(st.ExportResult.Path) {
		t.Fatalf("bad saved export: %q, %v", got, err)
	}
}

func TestNotesInvalidAttachmentDoesNotMutate(t *testing.T) {
	st, sh, b := newTestNotesShell(t)
	tr := &failingNotesOpTransport{failOps: map[string]error{}}
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatal(err)
	}
	tt := noteTester(t, sh)
	clickNoteControl(t, tt, "notes-more-menu")
	clickNoteControl(t, tt, "notes-menu-asset")
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.png")
	if err := os.WriteFile(empty, nil, 0600); err != nil {
		t.Fatal(err)
	}
	n := len(st.DocBlocks)
	for _, path := range []string{"", dir, filepath.Join(dir, "missing.png"), empty} {
		st.AssetPathInput.Set(path)
		clickNoteControl(t, tt, "notes-asset-import-submit")
		if !tt.HasText(locales.NotesAssetInvalid()) || st.AssetPathInput.Peek() != path || len(st.Attachments) != 0 || len(st.DocBlocks) != n || tr.hasOp(protocol.EndpointAttachmentCreate.Op()) {
			t.Fatalf("bad path %q created an attachment or lost feedback", path)
		}
	}
	if err := os.WriteFile(empty, tiny1x1PNG, 0600); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{protocol.EndpointAttachmentCreate.Op(), protocol.EndpointNoteAssetImport.Op()} {
		tr.failOps[op] = errors.New("offline")
		clickNoteControl(t, tt, "notes-asset-import-submit")
		if !tt.HasText(locales.NotesAssetFailed()) || len(st.Attachments) != 0 || len(st.DocBlocks) != n {
			t.Fatalf("%s failure changed document", op)
		}
		delete(tr.failOps, op)
	}
	clickNoteControl(t, tt, "notes-notice-retry")
	if len(st.Attachments) != 1 || len(st.DocBlocks) != n+1 {
		t.Fatal("valid import did not add exactly one attachment")
	}
}

func TestNotesRecentUsesWorkspace(t *testing.T) {
	st, sh, _ := newTestNotesShell(t)
	st.Entries = nil
	st.ServerSynced = true
	tt := noteTester(t, sh)
	clickNoteControl(t, tt, "notes-new-note")
	clickNoteControl(t, tt, "notes-new-doc")
	id := st.SelectedNoteID.Peek()
	clickNoteControl(t, tt, "notes-all-recent")
	noteBounds(t, tt, "notes-lib-card-0")
	if _, ok := tt.Find("notes-lib-card-1"); ok || st.FavoritesOnly || !tt.HasText(locales.NotesAll()+" 1") {
		t.Fatal("wrong workspace count or accidental favorite filter")
	}
	clickNoteControl(t, tt, "notes-filter-favorites")
	if _, ok := tt.Find("notes-lib-card-0"); ok || !st.FavoritesOnly {
		t.Fatal("favorites did not filter empty workspace")
	}
	clickNoteControl(t, tt, "notes-all-recent")
	clickNoteControl(t, tt, "notes-lib-card-0")
	if st.SelectedNoteID.Peek() != id || st.ActiveTab != notesTabEditor {
		t.Fatal("card did not open the created note")
	}
	cards, counts := recentNotes([]noteEntry{{ID: "old", Updated: 1}, {ID: "sample", Example: true}, {ID: "new", Updated: 3, Default: notesTabBase}}, "all", false, true)
	if len(cards) != 2 || cards[0].ID != "new" || counts["base"] != 1 || counts["doc"] != 1 {
		t.Fatalf("bad recency or category counts: %v %v", cards, counts)
	}
}

func TestNotesMotionPlaybackClockAndStep(t *testing.T) {
	st, sh, _ := newTestNotesShell(t)
	st.ActiveTab = notesTabMotion
	tt := noteTester(t, sh)
	if err := tt.Click("notes-motion-toggle"); err != nil {
		t.Fatal(err)
	}
	// Click and Advance each paint an additional 16 ms frame.
	tt.Advance(time.Second - 2*16*time.Millisecond)
	if math.Abs(st.MotionTimeSecs-1.65) > .035 || !tt.HasText(fmt.Sprintf("t=%.2fs", st.MotionTimeSecs)) {
		t.Fatalf("one second from 0.65 = %v", st.MotionTimeSecs)
	}
	clickNoteControl(t, tt, "notes-motion-toggle")
	paused := st.MotionTimeSecs
	tt.Advance(time.Second)
	tt.Frame()
	if st.MotionTimeSecs != paused {
		t.Fatal("paused clock still ticking")
	}
	clickNoteControl(t, tt, "notes-motion-step")
	if math.Abs(st.MotionTimeSecs-paused-.25) > .001 {
		t.Fatalf("step increment %v", st.MotionTimeSecs-paused)
	}
	clickNoteControl(t, tt, "notes-motion-step")
	if math.Abs(st.MotionTimeSecs-(paused+.5-2)) > .001 {
		t.Fatalf("wrap lost step remainder: %v", st.MotionTimeSecs)
	}
	checkNoteBindings(t, tt)
}

func TestNotesMeetingFrameAndTranscript(t *testing.T) {
	st, sh, _ := newTestNotesShell(t)
	st.OpenMediaRecord(sh)
	tt := noteTester(t, sh)
	if !tt.HasText(locales.NotesVideoMissing()) {
		t.Fatal("missing sample warning")
	}
	_ = tt.Click("media-video-play")
	tt.Frame()
	if _, ok := tt.Find("media-video-frame"); ok {
		t.Fatal("no-source play showed a frame")
	}
	var encoded bytes.Buffer
	anim := &gif.GIF{Config: image.Config{Width: 4, Height: 4}}
	for _, c := range []color.RGBA{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}} {
		anim.Image = append(anim.Image, image.NewPaletted(image.Rect(0, 0, 4, 4), color.Palette{c}))
		anim.Delay = append(anim.Delay, 2400)
	}
	if err := gif.EncodeAll(&encoded, anim); err != nil {
		t.Fatal(err)
	}
	dec, err := myui.NewGIFDecoder(encoded.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	player, err := myui.NewVideoPlayer(dec)
	if err != nil {
		t.Fatal(err)
	}
	player.Pause()
	st.recording = meetingRecording{player: player, noteID: st.SelectedNoteID.Peek(), name: "sample.gif"}
	st.bump(sh)
	tt.Frame()
	tt.Frame()
	frame := noteBounds(t, tt, "media-video-frame")
	pixel := func(r myui.Rect) color.RGBA { return tt.Image().RGBAAt(int(r.X+r.W/2), int(r.Y+r.H/2)) }
	if pixel(frame).R != 255 {
		t.Fatal("missing first red frame")
	}
	line := noteBounds(t, tt, "media-video-line-00:24")
	bg := func() color.RGBA { return tt.Image().RGBAAt(int(line.X+3), int(line.Y+1)) }
	inactive := bg()
	clickNoteControl(t, tt, "media-video-play")
	if !player.Playing() {
		t.Fatal("video did not start")
	}
	tt.Advance(25 * time.Second)
	// The decoder runs independently of the test clock. Keep the playhead
	// fixed while the decoded frame and transcript reach the rendered view.
	deadline := time.Now().Add(2 * time.Second)
	for {
		tt.Frame()
		if pixel(frame).G == 255 && player.Position() >= 24*time.Second && bg() != inactive {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("second frame or highlight not advanced: %v at %v, bg %v vs %v", pixel(frame), player.Position(), bg(), inactive)
		}
		time.Sleep(time.Millisecond)
	}
	clickNoteControl(t, tt, "media-video-play")
	if player.Playing() {
		t.Fatal("video did not pause")
	}
	checkNoteBindings(t, tt)
}

func TestNotesNarrowEditingLineClearsSuggestion(t *testing.T) {
	st, sh, _ := newTestNotesShell(t)
	tt := noteTester(t, sh)
	tt.Resize(860, 620)
	tt.Frame()
	tt.Frame()
	clickNoteControl(t, tt, "block-read-b1")
	editor := noteBounds(t, tt, "block-editor-b1")
	viewport := noteBounds(t, tt, "notes-reading-viewport")
	card := noteBounds(t, tt, "note-suggestion-sug-1")
	if editor.Y < viewport.Y || editor.Y+editor.H > viewport.Y+viewport.H || editor.Y+editor.H >= card.Y {
		t.Fatalf("editing line %v clipped by viewport %v or suggestion %v", editor, viewport, card)
	}
	if st.EditingBlockID != "b1" {
		t.Fatal("click did not focus paragraph")
	}
	checkNoteBindings(t, tt)
}

func TestNotesClosingSlashReleasesNavigation(t *testing.T) {
	st, sh, _ := newTestNotesShell(t)
	tt := noteTester(t, sh)
	clickNoteControl(t, tt, "notes-new-note")
	clickNoteControl(t, tt, "notes-new-doc")
	tt.Type("/")
	tt.Frame()
	clickNoteControl(t, tt, "notes-slash-search")
	tt.Type("视频")
	tt.Frame()
	clickNoteControl(t, tt, "notes-slash-close")
	if _, ok := tt.Find("notes-slash-menu"); ok {
		t.Fatal("inline menu remained visible")
	}
	clickNoteControl(t, tt, "notes-all-recent")
	if st.ActiveTab != notesTabLibrary {
		t.Fatal("click after closing slash did not navigate")
	}
}
