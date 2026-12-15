package board

import (
	"slices"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
)

func TestBoardCalendarUsesLocalDateAcrossUTCMonthBoundary(t *testing.T) {
	for _, now := range []time.Time{
		time.Date(2027, time.January, 1, 0, 1, 0, 0, time.FixedZone("UTC+8", 8*3600)),
		time.Date(2027, time.January, 1, 8, 1, 0, 0, time.FixedZone("UTC+8", 8*3600)),
		time.Date(2026, time.December, 31, 23, 59, 0, 0, time.FixedZone("UTC-8", -8*3600)),
	} {
		t.Run(now.Format("2006-01-02_1504"), func(t *testing.T) {
			pg, s, _ := newTestBoardHarness(t)
			pg.SwitchBoardMode(s, "calendar")
			tt := myui.NewTesterWith(func() { pg.Render(s) }, 1440, 900, myui.TesterOptions{Now: now})
			defer tt.Close()
			tt.Frame()
			checkToday := func() {
				t.Helper()
				if !slices.Contains(tt.Texts(), now.Format("2006-01")) {
					t.Fatalf("expected month %s", now.Format("2006-01"))
				}
				day, found := tt.Find("calendar-day-" + now.Format("2006-01-02"))
				badge, visible := tt.Find("calendar-today-badge")
				if !found || !visible || badge.X < day.X || badge.X+badge.W > day.X+day.W || badge.Y < day.Y || badge.Y+badge.H > day.Y+day.H {
					t.Fatalf("expected today %v in %v, got badge %v", now, day, badge)
				}
			}
			checkToday()
			for _, label := range []string{"calendar-next", "calendar-today"} {
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if label == "calendar-next" {
					next := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, now.Location())
					if !slices.Contains(tt.Texts(), next.Format("2006-01")) {
						t.Fatalf("expected next month %s", next.Format("2006-01"))
					}
				}
			}
			checkToday()
		})
	}
}
