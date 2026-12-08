package surfaces

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/termvt"
)

func TestSnapshotFromTermVTMarksSelectionCellsAndScrollMeta(t *testing.T) {
	vt := &termvt.Snapshot{
		Size: termvt.TermSize{Cols: 6, Rows: 2},
		Rows: []*termvt.Row{
			{Runs: []termvt.Run{{StartCol: 0, Cols: 5, Text: "hello"}}},
			{Runs: []termvt.Run{{StartCol: 0, Cols: 5, Text: "world"}}},
		},
		Selection: &termvt.SelectionRange{
			Start: termvt.Point{Row: 0, Col: 2},
			End:   termvt.Point{Row: 1, Col: 1},
		},
		ScrollOffset:   12,
		ScrollbackLen:  200,
		MouseReporting: true,
	}
	snap := SnapshotFromTermVT(vt, "/tmp")
	if snap.ScrollOffset != 12 || snap.ScrollbackLen != 200 || !snap.MouseReporting {
		t.Fatalf("expected scroll/mouse metadata preserved, got %+v", snap)
	}
	if snap.Cells[0].Selected || snap.Cells[1].Selected {
		t.Fatalf("expected row 0 cols 0..1 unselected")
	}
	if !snap.Cells[2].Selected || !snap.Cells[5].Selected || !snap.Cells[6].Selected || !snap.Cells[7].Selected {
		t.Fatalf("expected cells within selection range marked Selected")
	}
	if snap.Cells[8].Selected {
		t.Fatalf("expected row 1 col 2 unselected")
	}
}

func TestTerminalBoundsForRangeUsesCursorOrigin(t *testing.T) {
	st := NewTerminalSurfaceState()
	st.cursorOrigin = myui.Point{X: 48, Y: 90}
	rect, _, ok := st.BoundsForRange(myui.TextInputRange{Start: 2, End: 4})
	if !ok {
		t.Fatalf("expected ok=true")
	}
	if rect.Y != 90 {
		t.Fatalf("expected IME Y=90 (cursorOrigin.Y), got %v", rect.Y)
	}
	if rect.X <= 48 {
		t.Fatalf("expected IME X > cursorOrigin.X, got %v", rect.X)
	}
}

func TestTranslateTerminalKeyCoversArrowsFuncAndCtrl(t *testing.T) {
	ki, ok := TranslateTerminalKey(myui.KeyF5, 0)
	if !ok || ki.Key.Kind != termvt.KeyF || ki.Key.F != 5 {
		t.Fatalf("expected F5, got %+v ok=%v", ki, ok)
	}
	ki, ok = TranslateTerminalKey(myui.KeyC, myui.Ctrl)
	if !ok || ki.Key.Kind != termvt.KeyChar || ki.Key.Char != "c" || !ki.Mods.Ctrl {
		t.Fatalf("expected Ctrl+c, got %+v ok=%v", ki, ok)
	}
}
