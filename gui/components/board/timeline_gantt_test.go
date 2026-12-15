package board_test

import (
	"reflect"
	"slices"
	"testing"

	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/locales"
)

const tgDay int64 = 86_400_000

// tgToday is 2026-03-10 00:00 UTC.
var tgToday = core.UtcDayStart(1_773_100_800_000)

func tgSpan(startOff, days int64) bizboard.TimelineSpan {
	s := tgToday + startOff*tgDay
	return bizboard.TimelineSpan{StartMs: s, EndMs: s + (days-1)*tgDay, DurationDays: days, HasExplicitStart: true, HasExplicitDue: true}
}

func tgRows() []bizboard.TimelineRow {
	rolled := tgSpan(-2, 10)
	rolled.HasExplicitStart, rolled.HasExplicitDue, rolled.RolledUp = false, false, true
	od := tgSpan(-5, 3)
	od.Overdue = true
	return []bizboard.TimelineRow{
		{ID: "p1", Number: 1, Title: "Parent epic", Status: "in_progress", Span: rolled, IsParent: true, ChildCount: 2, OwnerName: "Ada", OwnerKind: "user"},
		{ID: "c1", Number: 2, Title: "Child one with a rather long descriptive title", Status: "todo", Priority: "high", Span: tgSpan(-2, 4), Depth: 1,
			BlockedBy: []bizboard.TimelineBlocker{{ID: "b9", Number: 9, Title: "Blocker", Active: true}}},
		{ID: "c2", Number: 3, Title: "Narrow bar with an external label that cannot fit", Status: "in_review", Span: tgSpan(4, 1), Depth: 1},
		{ID: "o1", Number: 4, Title: "Overdue", Status: "todo", Priority: "urgent", Span: od},
	}
}

func tgTester(props bizboard.TimelineProps) *myui.Tester {
	if props.Scroll == nil {
		props.Scroll = myui.NewScrollState()
	}
	if props.TodayMs == 0 {
		props.TodayMs = tgToday
	}
	tt := myui.NewTester(func() { bizboard.IssueTimelineView(design.LightPalette, props) }, 1400, 700)
	tt.Frame()
	return tt
}

func tgCenter(t *testing.T, tt *myui.Tester, id string) myui.Point {
	t.Helper()
	r, ok := tt.Find(id)
	if !ok {
		t.Fatalf("missing element %q", id)
	}
	return myui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
}

func TestTimelineVisibleRowsCollapse(t *testing.T) {
	rows := tgRows()
	ids := func(rs []bizboard.TimelineRow) []string {
		out := []string{}
		for _, r := range rs {
			out = append(out, r.ID)
		}
		return out
	}
	if got := ids(bizboard.TimelineVisibleRows(rows, nil)); !reflect.DeepEqual(got, []string{"p1", "c1", "c2", "o1"}) {
		t.Fatalf("expanded: %v", got)
	}
	if got := ids(bizboard.TimelineVisibleRows(rows, map[string]bool{"p1": true})); !reflect.DeepEqual(got, []string{"p1", "o1"}) {
		t.Fatalf("collapsed parent should hide its subtree: %v", got)
	}
	// Collapsing a leaf (not a parent) changes nothing.
	if got := ids(bizboard.TimelineVisibleRows(rows, map[string]bool{"c1": true})); len(got) != 4 {
		t.Fatalf("leaf collapse: %v", got)
	}
}

func TestTimelineScaleAndBarGeometry(t *testing.T) {
	if bizboard.TimelineDayWidth(bizboard.TimelineScaleWeek) != 48 || bizboard.TimelineDayWidth(bizboard.TimelineScaleMonth) != 28 ||
		bizboard.TimelineDayWidth(bizboard.TimelineScaleQuarter) != 14 || bizboard.TimelineDayWidth("bogus") != 28 {
		t.Fatalf("unexpected day widths")
	}
	if bizboard.NormalizeTimelineScale("") != bizboard.TimelineScaleMonth {
		t.Fatalf("empty scale should be month")
	}
	g := bizboard.ComputeTimelineBar(tgToday-10*tgDay, tgToday, 3, 28)
	if g.Left != 10*28+2 || g.Width != 3*28-4 {
		t.Fatalf("geometry %+v", g)
	}
	// One-day bar on a quarter axis keeps the 18px minimum.
	if g := bizboard.ComputeTimelineBar(tgToday, tgToday, 1, 14); g.Width != 18 || g.Left != 2 {
		t.Fatalf("min width %+v", g)
	}
	if bizboard.TimelineDaysFrom(tgToday, tgToday+5*tgDay) != 5 || bizboard.TimelineDaysFrom(tgToday, tgToday-2*tgDay) != -2 {
		t.Fatalf("TimelineDaysFrom")
	}
}

func TestTimelineBarLabelPolicy(t *testing.T) {
	wide := bizboard.ComputeTimelineBarLabel(200, true, 7, "Anything at all")
	if !wide.ShowTitleInside || wide.ShowExternal || !wide.ShowNumberInside {
		t.Fatalf("wide: %+v", wide)
	}
	narrow := bizboard.ComputeTimelineBarLabel(24, true, 7, "A long title that will not fit")
	if narrow.ShowTitleInside || !narrow.ShowExternal || narrow.ShowNumberInside {
		t.Fatalf("narrow: %+v", narrow)
	}
	short := bizboard.ComputeTimelineBarLabel(60, true, 7, "Hi")
	if !short.ShowTitleInside || short.ShowExternal {
		t.Fatalf("short title should fit inside 60px: %+v", short)
	}
}

func TestTimelineDragMath(t *testing.T) {
	for _, c := range []struct {
		dx, dw float32
		want   int
	}{{0, 28, 0}, {13, 28, 0}, {14, 28, 1}, {42, 28, 2}, {-13, 28, 0}, {-15, 28, -1}, {-42, 28, -1}, {-43, 28, -2}, {10, 0, 0}} {
		if got := bizboard.TimelineDragDeltaDays(c.dx, c.dw); got != c.want {
			t.Fatalf("delta(%v,%v)=%d want %d", c.dx, c.dw, got, c.want)
		}
	}
	span := tgSpan(0, 4)
	mv := bizboard.ComputeTimelineDrag(span, bizboard.TimelineDragMove, 3)
	if mv.StartMs != span.StartMs+3*tgDay || mv.EndMs != span.EndMs+3*tgDay || mv.DurationDays != 4 ||
		mv.StartAtMs == nil || *mv.StartAtMs != mv.StartMs || mv.DueAtMs == nil || *mv.DueAtMs != mv.EndMs {
		t.Fatalf("move: %+v", mv)
	}
	rs := bizboard.ComputeTimelineDrag(span, bizboard.TimelineDragResizeStart, 99)
	if rs.StartMs != span.EndMs || rs.DurationDays != 1 {
		t.Fatalf("resize-start clamps to due: %+v", rs)
	}
	re := bizboard.ComputeTimelineDrag(span, bizboard.TimelineDragResizeEnd, -99)
	if re.EndMs != span.StartMs || re.DurationDays != 1 {
		t.Fatalf("resize-end clamps to start: %+v", re)
	}
	re2 := bizboard.ComputeTimelineDrag(span, bizboard.TimelineDragResizeEnd, 2)
	if re2.EndMs != span.EndMs+2*tgDay || re2.DurationDays != 6 || *re2.DueAtMs != re2.EndMs {
		t.Fatalf("resize-end: %+v", re2)
	}
	// A rolled-up parent has no explicit dates: moving it writes both.
	rolled := tgRows()[0].Span
	rm := bizboard.ComputeTimelineDrag(rolled, bizboard.TimelineDragMove, 1)
	if rm.StartAtMs == nil || rm.DueAtMs == nil || rm.Span.RolledUp {
		t.Fatalf("rolled-up move: %+v", rm)
	}
	// Only-start span moved keeps due untouched.
	onlyStart := tgSpan(0, 1)
	onlyStart.HasExplicitDue = false
	if m := bizboard.ComputeTimelineDrag(onlyStart, bizboard.TimelineDragMove, 1); m.DueAtMs != nil || m.StartAtMs == nil {
		t.Fatalf("start-only move: %+v", m)
	}
}

func TestTimelineAxisTicksAndTone(t *testing.T) {
	rows := tgRows()
	for _, sc := range bizboard.TimelineScales {
		ax := bizboard.BuildTimelineAxis(rows, tgToday, sc)
		if ax.TotalDays == 0 || len(ax.Ticks) != int(ax.TotalDays) || len(ax.Months) == 0 {
			t.Fatalf("%s axis %+v", sc, ax.TotalDays)
		}
		idx := bizboard.TimelineDaysFrom(ax.RangeStartMs, tgToday)
		if idx < 0 || idx >= int(ax.TotalDays) || !ax.Ticks[idx].IsToday {
			t.Fatalf("%s today idx %d", sc, idx)
		}
		if ax.RangeStartMs > tgToday-5*tgDay || ax.RangeEndMs < tgToday+7*tgDay {
			t.Fatalf("%s range does not cover the rows", sc)
		}
	}
	if bizboard.TimelineTickLabelVisible(bizboard.TimelineScaleMonth, 10, 10, false, true, 28) {
		t.Fatalf("today tick must not carry a label")
	}
	if bizboard.TimelineTickLabelVisible(bizboard.TimelineScaleWeek, 11, 10, false, false, 20) {
		t.Fatalf("tick next to the today chip must hide its label")
	}
	if !bizboard.TimelineTickLabelVisible(bizboard.TimelineScaleWeek, 13, 10, false, false, 48) {
		t.Fatalf("week ticks label every day")
	}
	if bizboard.TimelineTickLabelVisible(bizboard.TimelineScaleMonth, 13, 10, false, false, 28) {
		t.Fatalf("month ticks label every other day from today")
	}
	if !bizboard.TimelineTickLabelVisible(bizboard.TimelineScaleQuarter, 24, 10, true, false, 14) || bizboard.TimelineTickLabelVisible(bizboard.TimelineScaleQuarter, 25, 10, false, false, 14) {
		t.Fatalf("quarter labels only Mondays")
	}
	if bizboard.TimelineGridLineVisible(bizboard.TimelineScaleQuarter, false, false, false) || !bizboard.TimelineGridLineVisible(bizboard.TimelineScaleQuarter, true, false, false) ||
		!bizboard.TimelineGridLineVisible(bizboard.TimelineScaleWeek, false, false, false) {
		t.Fatalf("grid line thinning")
	}
	for _, c := range []struct {
		status, prio string
		overdue      bool
		want         string
	}{
		{"done", "urgent", true, "leaf"}, {"cancelled", "", false, "muted"}, {"in_progress", "", true, "berry"},
		{"in_progress", "low", false, "water"}, {"in_review", "", false, "wheat"}, {"todo", "urgent", false, "berry"},
		{"todo", "high", false, "wheat"}, {"backlog", "low", false, "muted"},
	} {
		if got := bizboard.TimelineBarTone(c.status, c.prio, c.overdue); got != c.want {
			t.Fatalf("tone(%v)=%s want %s", c, got, c.want)
		}
	}
	if x := bizboard.TimelineScrollTarget(1000, 3000, 800); x != 1000-256 {
		t.Fatalf("scroll target %v", x)
	}
	if x := bizboard.TimelineScrollTarget(100, 3000, 800); x != 0 {
		t.Fatalf("scroll target clamps to 0: %v", x)
	}
	if x := bizboard.TimelineScrollTarget(2900, 3000, 800); x != 2200 {
		t.Fatalf("scroll target clamps to max: %v", x)
	}
	s, d := bizboard.TimelineScheduleTodaySpan(tgToday)
	if s != tgToday || d != tgToday+2*tgDay {
		t.Fatalf("schedule today span")
	}
}

func TestTimelinePriorityIsReadableOnFocus(t *testing.T) {
	tt := tgTester(bizboard.TimelineProps{Rows: tgRows()})
	defer tt.Close()
	if err := tt.Focus("timeline-priority-o1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Contains(tt.Texts(), locales.SharedPriorityUrgent()) || !slices.Contains(tt.Texts(), locales.BoardPriorityHigh()) {
		t.Fatal("priority names missing")
	}
}

func TestTimelineViewRendersAndCallbacks(t *testing.T) {
	var opened, toggled []string
	var scale bizboard.TimelineScale
	var filter *bool
	var schedID string
	var schedStart, schedDue int64
	props := bizboard.TimelineProps{
		Rows: tgRows(), Scale: bizboard.TimelineScaleMonth, SelectedID: "c1",
		Unscheduled:      []bizboard.TimelineUnscheduledItem{{ID: "u1", Number: 10, Title: "Unplanned", Status: "backlog"}},
		OnOpen:           func(id string) { opened = append(opened, id) },
		OnToggleCollapse: func(id string) { toggled = append(toggled, id) },
		OnChangeScale:    func(next bizboard.TimelineScale) { scale = next },
		OnChangeFilter:   func(v bool) { filter = &v },
		OnScheduleToday:  func(id string, s, d int64) { schedID, schedStart, schedDue = id, s, d },
	}
	tt := tgTester(props)
	defer tt.Close()
	for _, id := range []string{"timeline-header", "timeline-today-jump", "timeline-scale-week", "timeline-scale-quarter", "timeline-filter-unscheduled",
		"timeline-tree", "timeline-axis", "timeline-body", "timeline-today-line", "timeline-today-chip", "timeline-month-2026-3",
		"timeline-row-p1", "timeline-row-toggle-p1", "timeline-bar-p1", "timeline-bar-c1", "timeline-resize-start-c1", "timeline-resize-end-c1",
		"timeline-bar-external-label-c1", "timeline-bar-external-label-c2", "timeline-blocked-by-b9", "timeline-overdue-o1"} {
		if _, ok := tt.Find(id); !ok {
			t.Fatalf("expected element %q", id)
		}
	}
	if _, ok := tt.Find("timeline-bar-external-label-p1"); ok {
		t.Fatalf("wide bar must not get an external label")
	}
	if _, ok := tt.Find("timeline-unscheduled-list"); ok {
		t.Fatalf("drawer must stay closed until requested while rows exist")
	}
	if _, ok := tt.Find("timeline-row-toggle-c1"); ok {
		t.Fatalf("leaf rows have no collapse chevron")
	}

	// Today line sits at the column of today: left edge of the grid + todayIdx*dayWidth + dayWidth/2.
	today, _ := tt.Find("timeline-today-line")
	chip, _ := tt.Find("timeline-today-chip")
	if d := (chip.X + chip.W/2) - (today.X + today.W/2); d > 1 || d < -1 {
		t.Fatalf("today chip and line misaligned by %v", d)
	}

	// Bar widths follow the scale: c1 spans 4 days.
	if r, _ := tt.Find("timeline-bar-c1"); r.W != 4*28-4 {
		t.Fatalf("bar width %v", r.W)
	}

	if err := tt.Click("timeline-row-toggle-p1"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(toggled, []string{"p1"}) || len(opened) != 0 {
		t.Fatalf("toggle must not open the row: toggled=%v opened=%v", toggled, opened)
	}
	if err := tt.Click("timeline-row-c2"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("timeline-bar-c1"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("timeline-blocked-by-b9"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("timeline-bar-external-label-c2"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"c2", "c1", "b9", "c2"}; !reflect.DeepEqual(opened, want) {
		t.Fatalf("opened %v want %v", opened, want)
	}
	if err := tt.Click("timeline-scale-quarter"); err != nil {
		t.Fatal(err)
	}
	if scale != bizboard.TimelineScaleQuarter {
		t.Fatalf("scale %q", scale)
	}
	if err := tt.Click("timeline-filter-unscheduled"); err != nil {
		t.Fatal(err)
	}
	if filter == nil || !*filter {
		t.Fatalf("filter callback %v", filter)
	}
	if err := tt.Click("timeline-today-jump"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	assertCleanTester(t, tt)

	// Open drawer: Schedule Today passes today .. today+2d.
	props.ShowUnscheduled = true
	tt2 := tgTester(props)
	defer tt2.Close()
	if _, ok := tt2.Find("timeline-unscheduled-close"); !ok {
		t.Fatalf("drawer with rows must be closable")
	}
	if err := tt2.Click("timeline-schedule-today-u1"); err != nil {
		t.Fatal(err)
	}
	if schedID != "u1" || schedStart != tgToday || schedDue != tgToday+2*tgDay {
		t.Fatalf("schedule today: %q %d %d", schedID, schedStart, schedDue)
	}
	if err := tt2.Click("timeline-unscheduled-close"); err != nil {
		t.Fatal(err)
	}
	if filter == nil || *filter {
		t.Fatalf("close should report filter=false")
	}
	assertCleanTester(t, tt2)
}

func TestTimelineBarDragAndResize(t *testing.T) {
	type call struct {
		id         string
		start, due *int64
	}
	var calls []call
	var opened []string
	tt := tgTester(bizboard.TimelineProps{
		Rows: tgRows(), Scale: bizboard.TimelineScaleMonth,
		OnOpen:       func(id string) { opened = append(opened, id) },
		OnReschedule: func(id string, s, d *int64) { calls = append(calls, call{id, s, d}) },
	})
	defer tt.Close()
	span := tgRows()[1].Span // c1

	// Move by +2 days: 56px.
	from := tgCenter(t, tt, "timeline-bar-c1")
	tt.Press(from, 0)
	tt.MoveTo(myui.Point{X: from.X + 30, Y: from.Y})
	tt.Frame()
	if _, ok := tt.Find("timeline-drag-pill-c1"); !ok {
		t.Fatalf("drag pill expected while dragging")
	}
	tt.MoveTo(myui.Point{X: from.X + 56, Y: from.Y})
	tt.Release(myui.Point{X: from.X + 56, Y: from.Y})
	tt.Frame()
	if len(calls) != 1 || calls[0].id != "c1" || calls[0].start == nil || *calls[0].start != span.StartMs+2*tgDay || calls[0].due == nil || *calls[0].due != span.EndMs+2*tgDay {
		t.Fatalf("move calls: %+v", calls)
	}
	if len(opened) != 0 {
		t.Fatalf("a drag must not open the issue: %v", opened)
	}
	if _, ok := tt.Find("timeline-drag-pill-c1"); ok {
		t.Fatalf("drag pill must disappear after release")
	}

	// Resize end by +1 day.
	calls = nil
	h := tgCenter(t, tt, "timeline-resize-end-c1")
	tt.Press(h, 0)
	tt.MoveTo(myui.Point{X: h.X + 28, Y: h.Y})
	tt.Release(myui.Point{X: h.X + 28, Y: h.Y})
	if len(calls) != 1 || calls[0].due == nil || *calls[0].due != span.EndMs+tgDay || calls[0].start == nil || *calls[0].start != span.StartMs {
		t.Fatalf("resize-end calls: %+v", calls)
	}
	if len(opened) != 0 {
		t.Fatalf("resize must not open: %v", opened)
	}

	// Resize start by -1 day.
	calls = nil
	h = tgCenter(t, tt, "timeline-resize-start-c1")
	tt.Press(h, 0)
	tt.MoveTo(myui.Point{X: h.X - 28, Y: h.Y})
	tt.Release(myui.Point{X: h.X - 28, Y: h.Y})
	if len(calls) != 1 || calls[0].start == nil || *calls[0].start != span.StartMs-tgDay || calls[0].due == nil || *calls[0].due != span.EndMs {
		t.Fatalf("resize-start calls: %+v", calls)
	}

	// Sub-day travel snaps back: no reschedule.
	calls = nil
	from = tgCenter(t, tt, "timeline-bar-c1")
	tt.Press(from, 0)
	tt.MoveTo(myui.Point{X: from.X + 8, Y: from.Y})
	tt.Release(myui.Point{X: from.X + 8, Y: from.Y})
	if len(calls) != 0 {
		t.Fatalf("snapped-to-zero drag must not reschedule: %+v", calls)
	}

	// Rolled-up parent moves with both dates.
	calls = nil
	from = tgCenter(t, tt, "timeline-bar-p1")
	tt.Press(from, 0)
	tt.MoveTo(myui.Point{X: from.X - 28, Y: from.Y})
	tt.Release(myui.Point{X: from.X - 28, Y: from.Y})
	if len(calls) != 1 || calls[0].id != "p1" || calls[0].start == nil || calls[0].due == nil {
		t.Fatalf("rollup move calls: %+v", calls)
	}
	// A plain click after all those drags still opens the issue.
	opened = nil
	if err := tt.Click("timeline-bar-c1"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(opened, []string{"c1"}) {
		t.Fatalf("click after drag should open: %v", opened)
	}
	assertCleanTester(t, tt)
}

func TestTimelineViewStates(t *testing.T) {
	for _, c := range []struct {
		name  string
		props bizboard.TimelineProps
		want  []string
		not   []string
	}{
		{"loading", bizboard.TimelineProps{Loading: true}, []string{"timeline-loading"}, []string{"timeline-body"}},
		{"empty", bizboard.TimelineProps{}, []string{"timeline-empty", "timeline-scheduled-count"}, []string{"timeline-body", "timeline-unscheduled-list"}},
		{"only-unscheduled", bizboard.TimelineProps{Unscheduled: []bizboard.TimelineUnscheduledItem{{ID: "u1", Number: 1, Title: "T", Status: "todo"}}},
			[]string{"timeline-no-scheduled", "timeline-unscheduled-list", "timeline-filter-unscheduled"}, []string{"timeline-body", "timeline-unscheduled-close"}},
		{"collapsed", bizboard.TimelineProps{Rows: tgRows(), Collapsed: map[string]bool{"p1": true}},
			[]string{"timeline-row-p1", "timeline-row-o1"}, []string{"timeline-row-c1", "timeline-bar-c2"}},
		{"week-compact", bizboard.TimelineProps{Rows: tgRows(), Scale: bizboard.TimelineScaleWeek, Compact: true}, []string{"timeline-bar-c1"}, nil},
	} {
		tt := tgTester(c.props)
		for _, id := range c.want {
			if _, ok := tt.Find(id); !ok {
				t.Errorf("%s: expected %q", c.name, id)
			}
		}
		for _, id := range c.not {
			if _, ok := tt.Find(id); ok {
				t.Errorf("%s: unexpected %q", c.name, id)
			}
		}
		assertCleanTester(t, tt)
		tt.Close()
	}
}
