package board_test

import (
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
)

func TestDatePropertyPresetsUseLocalDay(t *testing.T) {
	for _, tc := range []struct {
		name    string
		now     time.Time
		elapsed time.Duration
		want    time.Time
	}{
		{"east", time.Date(2027, 1, 1, 0, 1, 0, 0, time.FixedZone("UTC+8", 8*3600)), 0, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)},
		{"west", time.Date(2026, 12, 31, 23, 59, 0, 0, time.FixedZone("UTC-8", -8*3600)), 0, time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)},
		{"across-midnight", time.Date(2026, 12, 31, 23, 59, 0, 0, time.FixedZone("UTC+8", 8*3600)), 2 * time.Minute, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got time.Time
			tt := myui.NewTesterWith(func() {
				bizboard.DatePropertyEditor(design.LightPalette, bizboard.DatePropertyEditorProps{
					OnChange: func(next *int64) {
						if next == nil {
							t.Fatal("unexpected date reset")
						}
						got = time.UnixMilli(*next).UTC()
					},
				})
			}, 600, 640, myui.TesterOptions{Now: tc.now})
			defer tt.Close()
			tt.Frame()
			for _, item := range []struct {
				label string
				delta int
			}{{"today", 0}, {"plus1d", 1}, {"plus7d", 7}} {
				bdClick(t, tt, "date-editor")
				if item.delta == 0 {
					tt.Advance(tc.elapsed)
				}
				bdClick(t, tt, "date-editor-"+item.label)
				want := tc.want.AddDate(0, 0, item.delta)
				if !got.Equal(want) {
					t.Errorf("%s: want %v, got %v", item.label, want, got)
				}
			}
			assertCleanTester(t, tt)
		})
	}
}

func TestDatePropertyKeepsEncodedDay(t *testing.T) {
	now := time.Date(2026, 12, 31, 23, 59, 0, 0, time.FixedZone("UTC-8", -8*3600))
	stored := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	var got int64
	tt := myui.NewTesterWith(func() {
		bizboard.DatePropertyEditor(design.LightPalette, bizboard.DatePropertyEditorProps{
			Value: &stored,
			OnChange: func(next *int64) {
				if next != nil {
					got = *next
				}
			},
		})
	}, 600, 640, myui.TesterOptions{Now: now})
	defer tt.Close()
	tt.Frame()
	bdClick(t, tt, "date-editor")
	bdClick(t, tt, "date-editor-apply")
	if got != stored {
		t.Fatalf("reapplying a stored date changed %d to %d", stored, got)
	}
	assertCleanTester(t, tt)
}

func TestDateRangeGuardKeepsPickerOpen(t *testing.T) {
	now := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	first := now.AddDate(0, 0, 1).UnixMilli()
	var got int64
	tt := myui.NewTesterWith(func() {
		bizboard.DatePropertyEditor(design.LightPalette, bizboard.DatePropertyEditorProps{MinDay: &first, OnChange: func(v *int64) { got = *v }})
	}, 600, 640, myui.TesterOptions{Now: now})
	defer tt.Close()
	tt.Frame()
	bdClick(t, tt, "date-editor")
	bdClick(t, tt, "date-editor-today")
	bdMust(t, tt, "date-editor-invalid")
	if got != 0 {
		t.Fatal("invalid date escaped the picker")
	}
	bdClick(t, tt, "date-editor-plus1d")
	if got != first {
		t.Fatal("equal start and due days must be allowed")
	}
}
