package notes

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestBaseTableNarrowAcceptanceScroll(t *testing.T) {
	st, sh, _ := newTestNotesShell(t)
	labels := make([]string, 100)
	for i := range labels {
		labels[i] = fmt.Sprintf("N%03d · 验收条件应该完整可读", i+1)
	}
	doc := note.AcceptanceBaseDocument(protocol.AcceptancePresetUiReview, labels, nil, 1)
	st.BaseDocs["review"] = &doc
	sheet := doc.Sheets[0]
	first, last := sheet.Columns[0], sheet.Columns[len(sheet.Columns)-1]
	tt := myui.NewTester(func() {
		myui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			renderBaseTableView(design.PaperPalette(false), sh, st, "review", st.BaseSelectedID)
		})
	}, 540, 320)
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	header := func(col protocol.BaseColumn) myui.Rect { t.Helper(); return noteBounds(t, tt, "base-header-"+col.ID) }
	cell := func(i int, col protocol.BaseColumn) string { return "base-cell-" + sheet.Rows[i].ID + "-" + col.ID }
	start := noteBounds(t, tt, cell(0, first))
	if start.X != header(first).X || start.W != 280 || header(first).W != 280 || start.X < 0 || start.X+start.W > 540 {
		t.Fatalf("first column header %v and cell %v should both preserve 280px", header(first), start)
	}
	if _, ok := tt.Find(cell(99, last)); ok {
		t.Fatal("last row mounted before scrolling long table")
	}
	tt.Scroll(start.Center(), 5000, 0)
	end := noteBounds(t, tt, cell(0, last))
	fixed := header(last)
	if end.X != fixed.X || end.W != float32(*last.Width) || fixed.W != end.W || end.X < 0 || end.X+end.W > 540 {
		t.Fatalf("last column inaccessible or misaligned: header %v cell %v", fixed, end)
	}
	tt.Scroll(end.Center(), 0, 5000)
	tt.Frame()
	bottom := noteBounds(t, tt, cell(99, last))
	if bottom.Y < fixed.Y+fixed.H || bottom.Y+bottom.H > 320 || bottom.X != fixed.X || fixed != header(last) {
		t.Fatalf("header moved or last row unreachable: before %v after %v last %v", fixed, header(last), bottom)
	}
	if _, ok := tt.Find(cell(0, first)); ok {
		t.Fatal("virtualized list retained first row at bottom")
	}
	checkNoteBindings(t, tt)
}

func TestBaseTableShortRowsUseSharedColumnWidths(t *testing.T) {
	st, sh, _ := newTestNotesShell(t)
	sheet := &st.BaseDocs["note-tracker"].Sheets[0]
	sheet.Columns[0].Width = new(uint32(12))
	sheet.Columns[1].Width = new(uint32(175))
	tt := myui.NewTester(func() {
		myui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			renderBaseTableView(design.PaperPalette(false), sh, st, "note-tracker", st.BaseSelectedID)
		})
	}, 460, 112)
	defer tt.Close()
	tt.Frame()
	header := noteBounds(t, tt, "base-header-"+sheet.Columns[0].ID)
	if header.W < 220 {
		t.Fatalf("first column squeezed to %v", header)
	}
	for i, w := range []float32{220, 175} {
		id := sheet.Columns[i].ID
		h := noteBounds(t, tt, "base-header-"+id)
		r := noteBounds(t, tt, "base-cell-"+sheet.Rows[0].ID+"-"+id)
		if h.X != r.X || h.W != w || r.W != w {
			t.Fatalf("%s: header %v, row %v, expected width %v", id, h, r, w)
		}
	}
	tt.Scroll(myui.Point{X: 40, Y: 76}, 0, 900)
	last := noteBounds(t, tt, "base-cell-"+sheet.Rows[len(sheet.Rows)-1].ID+"-"+sheet.Columns[0].ID)
	if last.Y+last.H > 112 || header != noteBounds(t, tt, "base-header-"+sheet.Columns[0].ID) {
		t.Fatalf("short rows did not scroll under fixed header: %v %v", header, last)
	}
}
