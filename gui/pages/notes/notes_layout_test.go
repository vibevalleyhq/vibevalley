package notes

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/locales"
)

func noteBounds(t *testing.T, tt *myui.Tester, name string) myui.Rect {
	t.Helper()
	r, ok := tt.Find(name)
	if !ok || r.W <= 0 || r.H <= 0 {
		t.Fatalf("expected visible %q, got %+v", name, r)
	}
	return r
}

func checkNoteBindings(t *testing.T, tt *myui.Tester) {
	t.Helper()
	if reads, effects := tt.Untracked(), tt.StaticEffects(); len(reads)+len(effects) != 0 {
		t.Fatalf("untracked reads %v, static effects %v", reads, effects)
	}
}

func TestNotesReadingViewportAndPanelSwitch(t *testing.T) {
	st, sh, b := newTestNotesShell(t)
	if err := b.AttachEmbedded(&recordingNotesTransport{}); err != nil {
		t.Fatal(err)
	}
	sh.Navigate(string(shell.RouteNotes))
	tt := myui.NewTester(sh.View, 1440, 900)
	defer tt.Close()
	settle := func() { tt.Frame(); tt.Frame(); tt.Frame() }
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settle()
	}
	settle()
	id := st.SelectedNoteID.Peek()
	wide := noteBounds(t, tt, "notes-reading-viewport")
	st.docScroll.ScrollTo(0, 108)
	settle()
	prevY := st.docScroll.Y()
	if prevY <= 0 {
		t.Fatal("fixture did not scroll")
	}
	click(locales.NotesToggleSidebar())
	if got := noteBounds(t, tt, "notes-reading-viewport"); got.W <= wide.W {
		t.Fatalf("collapsing page tree did not widen editor: %+v -> %+v", wide, got)
	}
	click("notes-expand-sidebar")
	if st.docScroll.Y() != prevY || st.SelectedNoteID.Peek() != id {
		t.Fatalf("tree toggle changed scroll or document: %v -> %v", prevY, st.docScroll.Y())
	}
	noteBounds(t, tt, "notes-pagetree-sidebar")

	checkReview := func() {
		t.Helper()
		body := noteBounds(t, tt, "notes-doc-body")
		viewport := noteBounds(t, tt, "notes-reading-viewport")
		card := noteBounds(t, tt, "note-suggestion-sug-1")
		if body.W < 350 || viewport.H <= 0 || viewport.Y+viewport.H > card.Y {
			t.Fatalf("reading area squeezed or obscured: body %+v viewport %+v card %+v", body, viewport, card)
		}
		for _, label := range []string{"suggestion-reject-sug-1", "suggestion-accept-sug-1"} {
			b := noteBounds(t, tt, label)
			if b.X < card.X || b.X+b.W > card.X+card.W || b.Y < card.Y || b.Y+b.H > card.Y+card.H {
				t.Fatalf("%s %+v outside review card %+v", label, b, card)
			}
		}
	}
	click("notes-more-menu")
	click("notes-menu-asset")
	checkReview()
	click("notes-asset-close")
	tt.Resize(860, 620)
	settle()
	checkReview()
	noteBounds(t, tt, "doc-comment-rail")
	click("notes-expand-sidebar")
	noteBounds(t, tt, "notes-pagetree-sidebar")
	if _, shown := tt.Find("doc-comment-rail"); shown {
		t.Fatal("page tree and outline squeezed the narrow editor")
	}
	checkReview()
	click("notes-comments-toggle")
	noteBounds(t, tt, "doc-comment-rail")
	tt.Resize(790, 550)
	settle()
	checkReview()
	click("notes-suggestion-pill")
	if _, duplicate := tt.Find("note-suggestion-sug-1"); duplicate {
		t.Fatal("review card still visible with suggestions in rail")
	}
	tt.Resize(1440, 900)
	settle()
	noteBounds(t, tt, "notes-pagetree-sidebar")
	if st.SelectedNoteID.Peek() != id {
		t.Fatal("changing panels changed the selected document")
	}
	checkNoteBindings(t, tt)
}

func TestNotesNarrowDrawerControlsRemainClickable(t *testing.T) {
	st, sh, b := newTestNotesShell(t)
	if err := b.AttachEmbedded(&recordingNotesTransport{}); err != nil {
		t.Fatal(err)
	}
	sh.Navigate(string(shell.RouteNotes))
	tt := myui.NewTester(sh.View, 860, 620)
	defer tt.Close()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
	}
	checkDrawer := func(panel, other string, buttons ...string) {
		t.Helper()
		for _, name := range []string{other, "doc-comment-rail"} {
			if _, shown := tt.Find(name); shown {
				t.Fatalf("%s visible alongside %s", name, panel)
			}
		}
		drawer := noteBounds(t, tt, panel)
		body := noteBounds(t, tt, "notes-doc-body")
		card := noteBounds(t, tt, "note-suggestion-sug-1")
		if body.W < 350 || card.X+card.W > drawer.X || drawer.X+drawer.W > 860 || drawer.Y+drawer.H > 620 {
			t.Fatalf("narrow drawer overlaps document or extends outside window: %+v %+v %+v", drawer, body, card)
		}
		for _, name := range buttons {
			b := noteBounds(t, tt, name)
			if b.X < drawer.X || b.X+b.W > drawer.X+drawer.W || b.Y < drawer.Y || b.Y+b.H > drawer.Y+drawer.H {
				t.Fatalf("%s %+v outside %+v", name, b, drawer)
			}
		}
	}
	tt.Frame()
	tt.Frame()
	click("notes-history-trigger")
	checkDrawer("notes-history-drawer", "notes-files-drawer", "notes-history-close", "notes-history-item-0")
	click("notes-more-menu")
	click("notes-menu-files")
	checkDrawer("notes-files-drawer", "notes-history-drawer", "notes-files-close", "notes-files-refresh", "notes-file-create", "notes-file-row-0")
	click("notes-files-refresh")
	click("notes-file-row-0")
	checkDrawer("notes-files-drawer", "notes-history-drawer", "notes-file-save")
	click("notes-files-close")
	noteBounds(t, tt, "doc-comment-rail")
	click("notes-history-trigger")
	click("notes-history-item-0")
	click("notes-history-close")
	noteBounds(t, tt, "doc-comment-rail")
	click("notes-history-trigger")
	click("notes-comments-toggle")
	noteBounds(t, tt, "doc-comment-rail")
	if _, shown := tt.Find("notes-history-drawer"); shown {
		t.Fatal("comments did not replace the history drawer")
	}
	click("notes-history-trigger")
	st.beginInlineCommentDraft(sh, st.SelectedNoteID.Peek(), "b2", 0, 1, "x")
	tt.Frame()
	tt.Frame()
	noteBounds(t, tt, "comment-draft-card")
	if _, shown := tt.Find("notes-history-drawer"); shown {
		t.Fatal("history covers the new inline comment draft")
	}
	checkNoteBindings(t, tt)
}

func TestNotesMediaPinsFollowImage(t *testing.T) {
	st, sh, b := newTestNotesShell(t)
	if err := b.AttachEmbedded(&recordingNotesTransport{}); err != nil {
		t.Fatal(err)
	}
	sh.Navigate(string(shell.RouteNotes))
	st.OpenMediaRecord(sh)
	tt := myui.NewTester(sh.View, 1440, 900)
	defer tt.Close()
	for _, w := range []float32{1440, 940, 1280} {
		tt.Resize(w, 900)
		tt.Frame()
		tt.Frame()
		frame := noteBounds(t, tt, "media-annotation-frame")
		left := noteBounds(t, tt, "media-pin-1")
		right := noteBounds(t, tt, "media-pin-2")
		if !left.Contains(myui.Point{X: frame.X + 8, Y: frame.Y + 32}) || !right.Contains(myui.Point{X: frame.X + frame.W - 12, Y: frame.Y + 17}) {
			t.Fatalf("at width %.0f pins %+v, %+v detached from frame %+v", w, left, right, frame)
		}
	}
	if err := tt.Click("media-pin-2"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if st.MediaSelectedPin != 2 {
		t.Fatal("click missed pin 2")
	}
	if err := tt.Click("media-ann-unresolved"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	noteBounds(t, tt, "media-pin-1")
	if _, ok := tt.Find("media-pin-2"); ok {
		t.Fatal("resolved pin remains visible")
	}
	checkNoteBindings(t, tt)
}

func TestNotesMotionPreviewTextStaysInsideCard(t *testing.T) {
	proj := defaultNotesMotionProject()
	if proj == nil {
		t.Fatal("motion preview did not compile")
	}
	defer proj.Close()
	const frameTime = 0.65
	const scale = 2
	tt := myui.NewTester(func() {
		myui.Box().Style(style.Width(520*scale), style.Height(220*scale)).Draw(func(p *myui.Painter, r myui.Rect) {
			proj.Paint(p, r, frameTime)
		})
	}, 520*scale, 220*scale)
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	// Check the painted glyphs: text can exceed its declared layout box.
	img := tt.Image()
	for _, node := range proj.OutlineAt(frameTime) {
		if node.ID != "card" {
			continue
		}
		start := int((node.X + node.W + 3) * scale)
		if start >= img.Bounds().Max.X || img.At(start, 220) == img.At(520, 220) {
			t.Fatal("motion preview card missing")
		}
		for y := int(node.Y * scale); y < int((node.Y+node.H)*scale); y++ {
			for x := start; x < img.Bounds().Max.X; x++ {
				if img.At(x, y) != img.At(img.Bounds().Max.X-1, y) {
					t.Fatalf("motion preview overflow at (%d, %d)", x, y)
				}
			}
		}
		checkNoteBindings(t, tt)
		return
	}
	t.Fatal("no preview card")
}
