package board_test

import (
	"math"
	"slices"
	"testing"
	"time"

	myi18n "github.com/egoist/mygo/i18n"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
)

func displayBounds(t *testing.T, tt *myui.Tester, label string) myui.Rect {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok || r.W <= 0 || r.H <= 0 {
		t.Fatalf("missing or empty %s: %v", label, r)
	}
	return r
}

func TestBoardLookMenuFitsOptions(t *testing.T) {
	old := myi18n.Locale()
	defer myi18n.SetLocaleFunc(func() string { return old })
	for _, lang := range []string{"en", "zh-Hans"} {
		t.Run(lang, func(t *testing.T) {
			myi18n.SetLocaleFunc(func() string { return lang })
			var picked string
			tt := myui.NewTester(func() {
				bizboard.BoardLookMenu(design.LightPalette, bizboard.BoardLookMenuProps{
					Look:     bizboard.BoardLook{View: "list"},
					OnChange: func(next bizboard.BoardLook) { picked = next.Ordering },
				})
			}, 680, 750)
			defer tt.Close()
			tt.Frame()
			bdClick(t, tt, "look-display")
			tt.Frame()
			panel := displayBounds(t, tt, "look-menu")
			want := "Created"
			if lang == "zh-Hans" {
				want = "创建时间"
			}
			if !slices.Contains(tt.Texts(), want) {
				t.Fatalf("expected sorting option %q", want)
			}
			for _, label := range []string{"look-grouping-none", "look-hierarchy-parents_only", "look-ordering-created", "look-density-compact"} {
				r := displayBounds(t, tt, label)
				if r.X < panel.X || r.X+r.W > panel.X+panel.W-10 {
					t.Errorf("%s %v escapes panel content %v", label, r, panel)
				}
			}
			bdClick(t, tt, "look-ordering-created")
			if picked != "created" {
				t.Fatalf("picked %q", picked)
			}
			assertCleanTester(t, tt)
		})
	}
}

func TestIssueCalendarBarsFollowDayColumns(t *testing.T) {
	day := func(n int) *int64 { v := time.Date(2026, 12, n, 0, 0, 0, 0, time.UTC).UnixMilli(); return &v }
	issues := []bizboard.CalendarIssue{
		{ID: "monday", StartMs: day(7)},
		{ID: "multi", StartMs: day(10), DueMs: day(12)},
		{ID: "sunday", StartMs: day(13), DueMs: day(15)},
	}
	tt := myui.NewTester(func() {
		bizboard.IssueCalendarGrid(design.LightPalette, bizboard.IssueCalendarGridProps{
			Year: 2026, Month: time.December, TodayMs: *day(10), Issues: issues,
		})
	}, 1332, 800)
	defer tt.Close()
	for _, width := range []float32{1332, 680} {
		tt.Resize(width, 800)
		tt.Frame()
		for _, test := range []struct{ issue, first, last, weekday string }{
			{"monday", "07", "07", "mon"},
			{"multi", "10", "12", "thu"},
			{"sunday", "13", "13", "sun"},
		} {
			r := displayBounds(t, tt, "calendar-issue-"+test.issue)
			first := displayBounds(t, tt, "calendar-day-2026-12-"+test.first)
			last := displayBounds(t, tt, "calendar-day-2026-12-"+test.last)
			header := displayBounds(t, tt, "calendar-wd-"+test.weekday)
			if math.Abs(float64(r.X-first.X)) > 1 || math.Abs(float64(r.X+r.W-last.X-last.W)) > 1 || math.Abs(float64(r.X-header.X)) > 1 {
				t.Errorf("width %g: %s bar %v should line up with %v through %v, header %v", width, test.issue, r, first, last, header)
			}
		}
	}
	assertCleanTester(t, tt)
}
