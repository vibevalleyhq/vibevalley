package board

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// PulseFilter identifies a board pulse quick-filter preset.
type PulseFilter string

const (
	PulseAll      PulseFilter = "all"
	PulseActive   PulseFilter = "active"
	PulseBlocked  PulseFilter = "blocked"
	PulseInReview PulseFilter = "in_review"
	PulseOverdue  PulseFilter = "overdue"
	PulseTriage   PulseFilter = "triage"
)

// PulseCounts holds issue counts for each PulseBar filter pill.
type PulseCounts struct {
	All      int
	Active   int
	Blocked  int
	InReview int
	Overdue  int
	Triage   int
}

// PulseBarProps configures the pure PulseBar component.
type PulseBarProps struct {
	Active            PulseFilter
	Counts            PulseCounts
	ShowSuggestTriage bool
	OnSelect          func(next PulseFilter)
	OnSuggestTriage   func()
}

// PulseBar renders All/Active/Blocked/InReview/Overdue/Triage filter pills with counts
// and an optional Suggest Triage action button.
func PulseBar(p design.Palette, props PulseBarProps) {
	active := props.Active
	if active == "" {
		active = PulseAll
	}
	pills := []struct {
		id    PulseFilter
		label string
		count int
		warn  bool
	}{
		{PulseAll, locales.CommonAll(), props.Counts.All, false},
		{PulseActive, locales.BoardActive(), props.Counts.Active, false},
		{PulseBlocked, "Blocked", props.Counts.Blocked, true},
		{PulseInReview, "In Review", props.Counts.InReview, false},
		{PulseOverdue, "Overdue", props.Counts.Overdue, true},
		{PulseTriage, "Triage", props.Counts.Triage, false},
	}

	myui.Row().
		Label("board-pulse-bar").
		Style(
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(16),
			style.PaddingY(7),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Gap(8),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
				for _, pl := range pills {
					item := pl
					selected := active == item.id
					bg, border, fg := p.Page, p.Line, p.Muted
					if selected {
						bg, border, fg = p.Selected, p.Accent, p.Ink
					} else if item.warn && item.count > 0 {
						bg, border, fg = p.WarnSoft, p.Wheat.Alpha(0.45), p.WarnInk
					}
					myui.ButtonBase().
						Label("pulse-pill-"+string(item.id)).
						Style(
							style.Direction(style.Horizontal),
							style.Height(24),
							style.PaddingX(8),
							style.Gap(5),
							style.Align(style.Center),
							style.Radius(components.DefaultRadii.SM),
							style.Background(bg),
							style.BorderWidth(1),
							style.BorderColor(border),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							if props.OnSelect != nil {
								props.OnSelect(item.id)
							}
						}).
						Children(func() {
							myui.Text(item.label).Style(
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(11),
								style.FontWeight(500),
								style.TextColor(fg),
								style.SingleLine(true),
							)
							components.CountPill(fmt.Sprintf("%d", item.count), selected, p)
						})
				}
			})

			if props.ShowSuggestTriage || props.OnSuggestTriage != nil {
				components.ActionButtonWithIcon("spark", locales.BoardTriageSuggestions(), components.ButtonSecondary, p).
					Label("pulse-suggest-triage").
					OnClick(func() {
						if props.OnSuggestTriage != nil {
							props.OnSuggestTriage()
						}
					})
			}
		})
}

// DisplayConfig stores Board/List display preferences.
type DisplayConfig struct {
	GroupBy    string // "status" | "priority" | "repo" | "assignee"
	Hierarchy  string // "all" | "root"
	ShowClosed bool
}

// DisplayMenuProps configures the pure DisplayMenu panel.
type DisplayMenuProps struct {
	Config   DisplayConfig
	OnChange func(next DisplayConfig)
}

// DisplayMenu renders GroupBy (status/priority/repo/assignee), Hierarchy (all/root),
// and ShowClosed toggle controls.
func DisplayMenu(p design.Palette, props DisplayMenuProps) {
	cfg := props.Config
	if cfg.GroupBy == "" {
		cfg.GroupBy = "status"
	}
	if cfg.Hierarchy == "" {
		cfg.Hierarchy = "all"
	}

	emit := func(next DisplayConfig) {
		if props.OnChange != nil {
			props.OnChange(next)
		}
	}

	groupByOpts := []struct {
		id    string
		label string
	}{
		{"status", "Status"},
		{"priority", locales.BoardPriority()},
		{"repo", "Repo"},
		{"assignee", locales.BoardAssignee()},
	}
	hierarchyOpts := []components.SegmentedOption{
		{ID: "all", Label: locales.CommonAll(), TestLabel: "display-hierarchy-all"},
		{ID: "root", Label: "Root only", TestLabel: "display-hierarchy-root"},
	}

	myui.Column().
		Label("display-menu").
		Style(
			style.Width(320),
			style.Padding(12, 12, 12, 12),
			style.Gap(10),
			style.Radius(components.DefaultRadii.LG),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Text(locales.BoardDisplay()).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(600),
				style.TextColor(p.Ink),
			)

			// GroupBy row
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
				myui.Text("Group by").Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted))
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(4)).Children(func() {
					for _, opt := range groupByOpts {
						o := opt
						active := cfg.GroupBy == o.id
						bg, border, fg := p.Page, p.Line, p.Muted
						if active {
							bg, border, fg = p.Selected, p.Accent, p.Ink
						}
						myui.ButtonBase().
							Label("display-groupby-" + o.id).
							Style(
								style.Height(24),
								style.PaddingX(8),
								style.Align(style.Center),
								style.Radius(components.DefaultRadii.SM),
								style.Background(bg),
								style.BorderWidth(1),
								style.BorderColor(border),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								next := cfg
								next.GroupBy = o.id
								emit(next)
							}).
							Children(func() {
								myui.Text(o.label).Style(
									style.Font(design.DefaultTypography.Sans),
									style.FontSize(11),
									style.FontWeight(500),
									style.TextColor(fg),
									style.SingleLine(true),
								)
							})
					}
				})
			})

			// Hierarchy row
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
				myui.Text("Hierarchy").Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted))
				components.SegmentedControl(hierarchyOpts, cfg.Hierarchy, func(nextID string) {
					next := cfg
					next.Hierarchy = nextID
					emit(next)
				}, p)
			})

			// Show closed toggle
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
				myui.Text("Show closed").Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted))
				components.ToggleSwitch(cfg.ShowClosed, "display-show-closed", func() {
					next := cfg
					next.ShowClosed = !cfg.ShowClosed
					emit(next)
				}, p)
			})
		})
}

// CalendarIssue describes an issue positioned on the 7-column Mon–Sun calendar grid.
type CalendarIssue struct {
	ID       string
	Number   int64
	Title    string
	Status   string
	Priority string
	StartMs  *int64
	DueMs    *int64
}

// CalendarDayCell represents a single day slot in a Mon–Sun week row.
type CalendarDayCell struct {
	DateKey string
	Year    int
	Month   time.Month
	Day     int
	DayMs   int64
	InMonth bool
	IsToday bool
}

// CalendarWeekBar represents a single horizontal issue span bar within a week row.
type CalendarWeekBar struct {
	Issue          CalendarIssue
	StartCol       int
	EndCol         int
	SpanCols       int
	ContinuesLeft  bool
	ContinuesRight bool
}

// CalendarWeekLane holds non-overlapping horizontal issue bars in one week row.
type CalendarWeekLane struct {
	Bars []CalendarWeekBar
}

// CalendarWeekRow represents one Mon–Sun week with its 7 day cells and packed issue lanes.
type CalendarWeekRow struct {
	Days  [7]CalendarDayCell
	Lanes []CalendarWeekLane
}

// CalendarMonthGrid is the pure computed layout for a Mon–Sun calendar month view.
type CalendarMonthGrid struct {
	Year           int
	Month          time.Month
	Weeks          []CalendarWeekRow
	ScheduledCount int
	Unscheduled    []CalendarIssue
}

const dayMillis int64 = 24 * 60 * 60 * 1000

func utcDayStartMs(ms int64) int64 {
	t := time.UnixMilli(ms).UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC).UnixMilli()
}

// ComputeCalendarMonthGrid builds a pure 7-column Mon–Sun month calendar grid,
// packing multi-day issue spans into non-overlapping lanes per week and separating
// unscheduled issues.
func ComputeCalendarMonthGrid(year int, month time.Month, todayMs int64, issues []CalendarIssue) CalendarMonthGrid {
	firstOfMonth := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	lastOfMonth := firstOfMonth.AddDate(0, 1, -1)

	// Shift Monday = 0 .. Sunday = 6
	mondayOffset := (int(firstOfMonth.Weekday()) + 6) % 7
	gridStart := firstOfMonth.AddDate(0, 0, -mondayOffset)
	sundayOffset := (7 - ((int(lastOfMonth.Weekday()) + 6) % 7) - 1)
	gridEnd := lastOfMonth.AddDate(0, 0, sundayOffset)

	todayDayMs := utcDayStartMs(todayMs)

	type spanItem struct {
		issue   CalendarIssue
		startMs int64
		endMs   int64
	}
	var scheduled []spanItem
	var unscheduled []CalendarIssue
	for _, iss := range issues {
		if iss.StartMs == nil && iss.DueMs == nil {
			unscheduled = append(unscheduled, iss)
			continue
		}
		var sMs, eMs int64
		switch {
		case iss.StartMs != nil && iss.DueMs != nil:
			sMs = utcDayStartMs(*iss.StartMs)
			eMs = utcDayStartMs(*iss.DueMs)
		case iss.StartMs != nil:
			sMs = utcDayStartMs(*iss.StartMs)
			eMs = sMs
		default:
			eMs = utcDayStartMs(*iss.DueMs)
			sMs = eMs
		}
		if eMs < sMs {
			sMs, eMs = eMs, sMs
		}
		scheduled = append(scheduled, spanItem{issue: iss, startMs: sMs, endMs: eMs})
	}

	var weeks []CalendarWeekRow
	for cur := gridStart; !cur.After(gridEnd); cur = cur.AddDate(0, 0, 7) {
		var row CalendarWeekRow
		for col := range 7 {
			d := cur.AddDate(0, 0, col)
			dMs := d.UnixMilli()
			row.Days[col] = CalendarDayCell{
				DateKey: d.Format("2006-01-02"),
				Year:    d.Year(),
				Month:   d.Month(),
				Day:     d.Day(),
				DayMs:   dMs,
				InMonth: d.Month() == month && d.Year() == year,
				IsToday: dMs == todayDayMs,
			}
		}
		weekStartMs := row.Days[0].DayMs
		weekEndMs := row.Days[6].DayMs

		var segs []CalendarWeekBar
		for _, item := range scheduled {
			if item.endMs < weekStartMs || item.startMs > weekEndMs {
				continue
			}
			startCol := max(0, int((item.startMs-weekStartMs)/dayMillis))
			endCol := min(6, int((item.endMs-weekStartMs)/dayMillis))
			if endCol < startCol {
				continue
			}
			segs = append(segs, CalendarWeekBar{
				Issue:          item.issue,
				StartCol:       startCol,
				EndCol:         endCol,
				SpanCols:       endCol - startCol + 1,
				ContinuesLeft:  item.startMs < weekStartMs,
				ContinuesRight: item.endMs > weekEndMs,
			})
		}

		sort.Slice(segs, func(i, j int) bool {
			if segs[i].StartCol != segs[j].StartCol {
				return segs[i].StartCol < segs[j].StartCol
			}
			if segs[i].SpanCols != segs[j].SpanCols {
				return segs[i].SpanCols > segs[j].SpanCols
			}
			return segs[i].Issue.Number < segs[j].Issue.Number
		})

		var laneEnds []int
		var lanes []CalendarWeekLane
		for _, seg := range segs {
			placed := false
			for li := range laneEnds {
				if laneEnds[li] <= seg.StartCol {
					laneEnds[li] = seg.EndCol + 1
					lanes[li].Bars = append(lanes[li].Bars, seg)
					placed = true
					break
				}
			}
			if !placed {
				laneEnds = append(laneEnds, seg.EndCol+1)
				lanes = append(lanes, CalendarWeekLane{Bars: []CalendarWeekBar{seg}})
			}
		}
		row.Lanes = lanes
		weeks = append(weeks, row)
	}

	return CalendarMonthGrid{
		Year:           year,
		Month:          month,
		Weeks:          weeks,
		ScheduledCount: len(scheduled),
		Unscheduled:    unscheduled,
	}
}

// IssueCalendarGridProps configures the 7-column Mon–Sun IssueCalendarGrid component.
type IssueCalendarGridProps struct {
	Year        int
	Month       time.Month
	TodayMs     int64
	Issues      []CalendarIssue
	SelectedID  string
	OnPrevMonth func()
	OnToday     func()
	OnNextMonth func()
	OnOpenIssue func(id string)
}

var calendarWeekdays = [7]string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}

// IssueCalendarGrid renders the 7-column Mon–Sun issue calendar with month navigation,
// Today highlight, multi-day spanning issue bars, and an unscheduled issues tray.
func IssueCalendarGrid(p design.Palette, props IssueCalendarGridProps) {
	todayMs := props.TodayMs
	if todayMs <= 0 {
		todayMs = time.Now().UTC().UnixMilli()
	}
	grid := ComputeCalendarMonthGrid(props.Year, props.Month, todayMs, props.Issues)

	myui.Column().Label("issue-calendar").
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Background(p.Page)).
		Children(func() {
			renderCalendarHeader(p, grid, props)
			renderCalendarWeekdays(p)
			for wIdx, wk := range grid.Weeks {
				renderCalendarWeekRow(p, wIdx, wk, props.SelectedID, props.OnOpenIssue)
			}
			if len(grid.Unscheduled) > 0 {
				renderCalendarUnscheduledTray(p, grid.Unscheduled, props.OnOpenIssue)
			}
		})
}

func renderCalendarHeader(p design.Palette, grid CalendarMonthGrid, props IssueCalendarGridProps) {
	myui.Row().Label("calendar-header").
		Style(
			style.Width(style.Percent(100)), style.Height(40), style.PaddingX(16),
			style.Align(style.Center), style.Justify(style.SpaceBetween),
			style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(10)).Children(func() {
				myui.Textf("%04d-%02d", grid.Year, int(grid.Month)).Label("calendar-month-label").
					Style(style.Font(design.DefaultTypography.Mono), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
				myui.Textf("%d %s", grid.ScheduledCount, locales.BoardScheduled()).
					Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Faint))
			})
			myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
				components.ActionButton("<", components.ButtonGhost, p).Label("calendar-prev").OnClick(func() {
					if props.OnPrevMonth != nil {
						props.OnPrevMonth()
					}
				})
				components.ActionButton(locales.BoardToday(), components.ButtonSecondary, p).Label("calendar-today").OnClick(func() {
					if props.OnToday != nil {
						props.OnToday()
					}
				})
				components.ActionButton(">", components.ButtonGhost, p).Label("calendar-next").OnClick(func() {
					if props.OnNextMonth != nil {
						props.OnNextMonth()
					}
				})
			})
		})
}

func renderCalendarWeekdays(p design.Palette) {
	myui.Row().Label("calendar-weekdays").
		Style(style.Width(style.Percent(100)), style.Height(28), style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
		Children(func() {
			for col, wd := range calendarWeekdays {
				borderLeft := float32(0)
				if col > 0 {
					borderLeft = 1
				}
				myui.Row().Label("calendar-wd-"+strings.ToLower(wd)).
					Style(style.Grow(1), style.MinWidth(0), style.PaddingX(6), style.Align(style.Center), style.BorderWidth(0, 0, 0, borderLeft), style.BorderColor(p.Line)).
					Children(func() {
						myui.Text(wd).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(600), style.TextColor(p.Muted))
					})
			}
		})
}

func renderCalendarWeekRow(p design.Palette, wIdx int, week CalendarWeekRow, selectedID string, onOpen func(string)) {
	myui.Column().Label(fmt.Sprintf("calendar-week-%d", wIdx)).
		Style(style.Width(style.Percent(100)), style.MinHeight(72), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line), style.Padding(4, 0, 6, 0), style.Gap(4)).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100))).Children(func() {
				for col, c := range week.Days {
					borderLeft := float32(0)
					if col > 0 {
						borderLeft = 1
					}
					dayFg := p.Ink
					if !c.InMonth {
						dayFg = p.Faint
					}
					myui.Row().Label("calendar-day-"+c.DateKey).
						Style(style.Grow(1), style.MinWidth(0), style.PaddingX(6), style.Align(style.Center), style.BorderWidth(0, 0, 0, borderLeft), style.BorderColor(p.Line)).
						Children(func() {
							if c.IsToday {
								myui.Row().Label("calendar-today-badge").
									Style(style.Height(18), style.PaddingX(5), style.Align(style.Center), style.Radius(9), style.Background(p.Accent)).
									Children(func() {
										myui.Textf("%d", c.Day).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10), style.FontWeight(600), style.TextColor(p.Page))
									})
							} else {
								myui.Textf("%d", c.Day).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(11), style.TextColor(dayFg))
							}
						})
				}
			})

			for _, ln := range week.Lanes {
				myui.Row().Style(style.Width(style.Percent(100)), style.Gap(2), style.PaddingX(2)).Children(func() {
					cursor := 0
					for _, b := range ln.Bars {
						if b.StartCol > cursor {
							myui.Box().Style(style.Grow(float32(b.StartCol-cursor)), style.MinWidth(0))
						}
						bg, border, fg := p.Side, p.Line, p.Ink
						switch {
						case selectedID == b.Issue.ID:
							bg, border = p.Selected, p.Accent
						case b.Issue.Status == "in_progress":
							bg, border = p.OkSoft, p.Leaf.Alpha(0.4)
						case b.Issue.Status == "in_review":
							bg, border = p.WarnSoft, p.Wheat.Alpha(0.45)
						}
						issueID := b.Issue.ID
						myui.ButtonBase().Label("calendar-issue-"+issueID).
							Style(
								style.Direction(style.Horizontal), style.Grow(float32(b.SpanCols)), style.MinWidth(0),
								style.Height(22), style.PaddingX(6), style.Gap(4), style.Align(style.Center),
								style.Radius(components.DefaultRadii.SM), style.Background(bg),
								style.BorderWidth(1), style.BorderColor(border), style.Overflow(style.Clip), style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								if onOpen != nil {
									onOpen(issueID)
								}
							}).
							Children(func() {
								StatusMark(b.Issue.Status, 11, p)
								components.EllipsisText(fmt.Sprintf("#%d %s", b.Issue.Number, b.Issue.Title),
									style.Grow(1), style.MinWidth(0), style.Font(design.DefaultTypography.Sans),
									style.FontSize(11), style.FontWeight(500), style.TextColor(fg))
							})
						cursor = b.EndCol + 1
					}
					if cursor < 7 {
						myui.Box().Style(style.Grow(float32(7-cursor)), style.MinWidth(0))
					}
				})
			}
		})
}

func renderCalendarUnscheduledTray(p design.Palette, unscheduled []CalendarIssue, onOpen func(string)) {
	myui.Column().Label("calendar-unscheduled-tray").
		Style(style.Width(style.Percent(100)), style.Padding(10, 16, 10, 16), style.Gap(6), style.Background(p.Side)).
		Children(func() {
			myui.Textf("%s (%d)", locales.BoardUnscheduledIssues(), len(unscheduled)).
				Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(600), style.TextColor(p.Muted))
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
				for _, u := range unscheduled {
					iss := u
					myui.ButtonBase().Label("calendar-unscheduled-"+iss.ID).
						Style(
							style.Direction(style.Horizontal), style.Height(24), style.PaddingX(8), style.Gap(5),
							style.Align(style.Center), style.Radius(components.DefaultRadii.SM),
							style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							if onOpen != nil {
								onOpen(iss.ID)
							}
						}).
						Children(func() {
							StatusMark(iss.Status, 11, p)
							myui.Textf("#%d %s", iss.Number, iss.Title).
								Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Ink), style.SingleLine(true))
						})
				}
			})
		})
}
