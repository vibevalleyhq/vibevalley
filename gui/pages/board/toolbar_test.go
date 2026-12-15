package board

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func TestBoardToolbarWrapsWithoutLosingSearch(t *testing.T) {
	for _, lang := range []protocol.Locale{protocol.LocaleEn, protocol.LocaleZh} {
		t.Run(string(lang), func(t *testing.T) {
			pg, s, _ := newTestBoardHarness(t)
			defer s.SetLocale(s.Locale)
			s.SetLocale(lang)
			tt := myui.NewTester(func() { pg.Render(s) }, 1440, 900)
			defer tt.Close()
			tt.Frame()
			if err := tt.Click(locales.BoardFilterIssues()); err != nil {
				t.Fatal(err)
			}
			tt.Type("Ship")
			for _, width := range []float32{680, 540, 1440} {
				tt.Resize(width, 750)
				tt.Frame()
				var prev myui.Rect
				for _, id := range []string{"board-search", locales.BoardFilter(), locales.CommonBoard(), locales.CommonCalendar(), locales.BoardDisplay(), locales.BoardNewIssue()} {
					r, ok := tt.Find(id)
					if !ok || r.X < 0 || r.X+r.W > width || r.W <= 0 || r.H <= 0 {
						t.Fatalf("width %g: %s offscreen: %v", width, id, r)
					}
					sameRow := r.Y < prev.Y+prev.H && r.Y+r.H > prev.Y
					if sameRow && r.X < prev.X+prev.W {
						t.Fatalf("width %g: %s %v overlaps %v", width, id, r, prev)
					}
					if width == 1440 && prev.W > 0 && !sameRow {
						t.Fatal("desktop toolbar no longer fits on one line")
					}
					prev = r
				}
			}
			tt.Type(" voice")
			if pg.Filter.Peek() != "Ship voice" {
				t.Fatalf("search lost text or focus: %q", pg.Filter.Peek())
			}
		})
	}
}
