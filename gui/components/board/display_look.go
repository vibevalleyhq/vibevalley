package board

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// BoardLook is the persisted presentation of the Issue Board/List/Timeline/Calendar views.
// Every field is a closed vocabulary; callers decode once at the edge.
type BoardLook struct {
	View      string // "board" | "list" | "timeline" | "calendar"
	Grouping  string // "status" | "repo" | "agent" | "none"
	Ordering  string // "manual" | "priority" | "updated" | "created"
	GroupBy   string // "none" | "repo" | "owner" | "agent" | "priority" | "parent"
	Hierarchy string // "all" | "top_level" | "parents_only"
	Density   string // "comfortable" | "compact"
	Fields    IssueFieldVisibility
}

// IssueFieldKey names a toggleable issue metadata slot.
type IssueFieldKey string

// IssueFieldKeys lists the toggleable slots in display order.
var IssueFieldKeys = []IssueFieldKey{"number", "priority", "repo", "owner", "agent", "tags", "dates", "progress", "preview"}

// IssueFieldVisibility records the slots a user switched off. The zero value shows every slot.
type IssueFieldVisibility struct {
	Hidden map[IssueFieldKey]bool
}

// Shown reports whether key is visible.
func (v IssueFieldVisibility) Shown(key IssueFieldKey) bool { return !v.Hidden[key] }

// Toggled returns a copy with key flipped.
func (v IssueFieldVisibility) Toggled(key IssueFieldKey) IssueFieldVisibility {
	next := make(map[IssueFieldKey]bool, len(v.Hidden)+1)
	for k, off := range v.Hidden {
		if off {
			next[k] = true
		}
	}
	if next[key] {
		delete(next, key)
	} else {
		next[key] = true
	}
	return IssueFieldVisibility{Hidden: next}
}

// DefaultBoardLook is the look a fresh machine starts with.
func DefaultBoardLook() BoardLook {
	return BoardLook{View: "board", Grouping: "status", Ordering: "manual", GroupBy: "none", Hierarchy: "all", Density: "comfortable"}
}

// normalized fills empty vocabulary fields with defaults.
func (l BoardLook) normalized() BoardLook {
	d := DefaultBoardLook()
	if l.View == "" {
		l.View = d.View
	}
	if l.Grouping == "" {
		l.Grouping = d.Grouping
	}
	if l.Ordering == "" {
		l.Ordering = d.Ordering
	}
	if l.GroupBy == "" {
		l.GroupBy = d.GroupBy
	}
	if l.Hierarchy == "" {
		l.Hierarchy = d.Hierarchy
	}
	if l.Density == "" {
		l.Density = d.Density
	}
	return l
}

// IsLookCustomized reports whether any presentation setting (excluding the active view tab) differs from the default.
func IsLookCustomized(l BoardLook) bool {
	l = l.normalized()
	d := DefaultBoardLook()
	if l.Grouping != d.Grouping || l.Ordering != d.Ordering || l.GroupBy != d.GroupBy || l.Hierarchy != d.Hierarchy || l.Density != d.Density {
		return true
	}
	for _, k := range IssueFieldKeys {
		if !l.Fields.Shown(k) {
			return true
		}
	}
	return false
}

// ResetBoardLook restores every presentation setting to its default while keeping the active view tab.
func ResetBoardLook(l BoardLook) BoardLook {
	d := DefaultBoardLook()
	d.View = l.normalized().View
	return d
}

// ToggleBoardField returns a copy of l with one metadata slot flipped.
func ToggleBoardField(l BoardLook, key IssueFieldKey) BoardLook {
	l = l.normalized()
	l.Fields = l.Fields.Toggled(key)
	return l
}

// BoardLookMenuProps configures the Display popover.
type BoardLookMenuProps struct {
	Look     BoardLook
	OnChange func(next BoardLook)
}

type lookOpt struct {
	id    string
	label func() string
}

var (
	lookGroupBys = []lookOpt{
		{"none", locales.BoardLookNone}, {"repo", locales.BoardLookRepo}, {"owner", locales.BoardAssignee}, {"agent", locales.ChatAgent}, {"priority", locales.BoardPriority}, {"parent", locales.BoardParentIssue},
	}
	lookGroupings = []lookOpt{{"status", locales.BoardLookStatus}, {"repo", locales.BoardLookRepo}, {"agent", locales.ChatAgent}, {"none", locales.BoardLookNone}}
	lookHierarchy = []lookOpt{{"all", locales.CommonAll}, {"top_level", locales.BoardLookTopLevel}, {"parents_only", locales.BoardLookParentsOnly}}
	lookOrdering  = []lookOpt{{"manual", locales.BoardLookManual}, {"priority", locales.BoardPriority}, {"updated", locales.BoardLookUpdated}, {"created", locales.BoardLookCreated}}
	lookDensity   = []lookOpt{{"comfortable", locales.BoardLookComfortable}, {"compact", locales.BoardLookCompact}}
	lookKeys      = []struct {
		say  func() string
		caps string
	}{
		{locales.BoardNewIssue, "C"}, {locales.BoardLookMove, "J K"}, {locales.BoardLookPeek, "↵"}, {locales.BoardLookOpen, "E"}, {locales.BoardLookShortcuts, "?"},
	}
)

func lookFieldLabel(k IssueFieldKey) string {
	switch k {
	case "number":
		return locales.BoardLookNumber()
	case "priority":
		return locales.BoardPriority()
	case "repo":
		return locales.BoardLookRepo()
	case "owner":
		return locales.BoardAssignee()
	case "agent":
		return locales.ChatAgent()
	case "tags":
		return locales.BoardTags()
	case "dates":
		return locales.BoardLookDates()
	case "progress":
		return locales.BoardLookProgress()
	default:
		return locales.BoardPreview()
	}
}

// lookNotes explains the interplay between settings, as the legacy Display panel did.
func lookNotes(l BoardLook) []string {
	var notes []string
	if l.View == "board" && l.GroupBy == "none" {
		notes = append(notes, locales.BoardLookLanes())
	}
	if l.Ordering != "manual" {
		notes = append(notes, locales.BoardLookAutoOrder())
	}
	if l.View != "board" && l.Ordering == "manual" {
		notes = append(notes, locales.BoardLookKeepOrder())
	}
	return notes
}

func lookRowLabel(p design.Palette, text string) {
	myui.Text(text).Style(
		style.Width(80), style.NoShrink(true),
		design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightRegular),
		style.TextColor(p.Muted), style.SingleLine(true))
}

func lookSegmentRow(p design.Palette, title, testPrefix string, opts []lookOpt, active string, pick func(id string)) {
	segs := make([]design.SegmentedOption, len(opts))
	for i, o := range opts {
		segs[i] = design.SegmentedOption{ID: o.id, Label: o.label(), TestLabel: testPrefix + o.id}
	}
	// Keep the radio group intact when its translated labels need the full row.
	myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Align(style.Center), style.GapX(10), style.GapY(4)).Children(func() {
		lookRowLabel(p, title)
		design.SegmentedControl(segs, active, pick, p)
	})
}

func lookChip(p design.Palette, testID, text string, active bool, onClick func()) {
	bg, border, fg := p.Page, p.Line, p.Muted
	if active {
		bg, border, fg = p.Selected, p.Accent, p.Ink
	}
	myui.ButtonBase().
		Label(testID).
		Style(
			style.Height(22), style.PaddingX(8), style.Align(style.Center),
			style.Radius(design.DefaultRadii.SM), style.Background(bg),
			style.BorderWidth(1), style.BorderColor(border), style.Cursor(style.CursorPointer),
			style.Hover(style.BorderColor(p.LineStrong)),
		).
		OnClick(onClick).
		Children(func() {
			myui.Text(text).Style(
				design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightRegular),
				style.TextColor(fg), style.SingleLine(true))
		})
}

// BoardLookPanel renders the Display panel body: GroupBy, Hierarchy, Ordering, Density,
// issue field visibility toggles, keyboard hints, interplay notes and Reset.
func BoardLookPanel(p design.Palette, props BoardLookMenuProps) {
	look := props.Look.normalized()
	emit := func(next BoardLook) {
		if props.OnChange != nil {
			props.OnChange(next)
		}
	}
	listing := look.View == "board" || look.View == "list"
	sectionRule := func() {
		myui.Box().Style(style.Width(style.Percent(100)), style.Height(1), style.Background(p.Line))
	}

	myui.Column().
		Label("look-menu").
		Style(
			style.Width(360), style.Padding(12), style.Gap(10),
			style.Radius(design.DefaultRadii.LG), style.Background(p.Elevated),
			style.BorderWidth(1), style.BorderColor(p.Line),
		).
		Children(func() {
			if listing {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Gap(10)).Children(func() {
					lookRowLabel(p, locales.BoardLookGroupBy())
					myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Wrap(true), style.Gap(4)).Children(func() {
						for _, o := range lookGroupBys {
							opt := o
							lookChip(p, "look-groupby-"+opt.id, opt.label(), look.GroupBy == opt.id, func() {
								next := look
								next.GroupBy = opt.id
								emit(next)
							})
						}
					})
				})
			}
			if look.View == "list" && look.GroupBy == "none" {
				lookSegmentRow(p, locales.BoardLookGrouping(), "look-grouping-", lookGroupings, look.Grouping, func(id string) {
					next := look
					next.Grouping = id
					emit(next)
				})
			}
			lookSegmentRow(p, locales.BoardLookHierarchy(), "look-hierarchy-", lookHierarchy, look.Hierarchy, func(id string) {
				next := look
				next.Hierarchy = id
				emit(next)
			})
			if listing {
				lookSegmentRow(p, locales.BoardLookOrder(), "look-ordering-", lookOrdering, look.Ordering, func(id string) {
					next := look
					next.Ordering = id
					emit(next)
				})
			}
			lookSegmentRow(p, locales.BoardLookDensity(), "look-density-", lookDensity, look.Density, func(id string) {
				next := look
				next.Density = id
				emit(next)
			})

			sectionRule()
			myui.Text(locales.BoardLookFields()).Style(design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Muted))
			myui.Row().Label("look-fields").Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
				for _, k := range IssueFieldKeys {
					key := k
					lookChip(p, "look-field-"+string(key), lookFieldLabel(key), look.Fields.Shown(key), func() {
						emit(ToggleBoardField(look, key))
					})
				}
			})

			sectionRule()
			myui.Text(locales.BoardLookKeys()).Style(design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Muted))
			myui.Row().Label("look-keys").Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(12), style.Align(style.Center)).Children(func() {
				for _, k := range lookKeys {
					hint := k
					myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
						design.KeyCap(hint.caps, p)
						myui.Text(hint.say()).Style(design.FontSans(), style.FontSize(11), style.TextColor(p.Muted), style.SingleLine(true))
					})
				}
			})

			if notes := lookNotes(look); len(notes) > 0 {
				sectionRule()
				myui.Column().Label("look-notes").Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
					for _, n := range notes {
						myui.Text(n).Style(design.FontSans(), style.FontSize(11), style.TextColor(p.Muted))
					}
				})
			}
			if IsLookCustomized(look) {
				design.ActionButton(locales.BoardLookReset(), design.ButtonGhost, p).
					Label("look-reset").
					OnClick(func() { emit(ResetBoardLook(look)) })
			}
		})
}

// BoardLookMenu renders the Display trigger button (with an active dot when the look is
// customised) and its anchored popover holding BoardLookPanel.
func BoardLookMenu(p design.Palette, props BoardLookMenuProps) {
	open := myui.NewSignal(false)
	changed := IsLookCustomized(props.Look)
	trigger := myui.ButtonBase().
		Label("look-display").
		Style(
			style.Height(28), style.PaddingX(10), style.Gap(6), style.Align(style.Center),
			style.Radius(design.DefaultRadii.MD), style.Background(p.Page),
			style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(func() { open.Set(!open.Peek()) }).
		Children(func() {
			design.Icon("settings", 14, p.Muted)
			myui.Text(locales.BoardDisplay()).Style(design.FontSans(), style.FontSize(12), style.TextColor(p.Ink), style.SingleLine(true))
			if changed {
				design.StatusDot(6, p.Leaf).Label("look-active-dot")
			}
		})
	design.Popover(trigger, open, design.PopoverOptions{}, func() {
		BoardLookPanel(p, props)
	}, p)
}

// OlderLinkProps configures the folded-older-closed-issues link under a lane or list group.
type OlderLinkProps struct {
	Hidden    int
	TotalHint string
	OnClick   func()
}

// OlderLink shows how many older closed issues are folded away, or offers the way back to recent ones.
func OlderLink(p design.Palette, props OlderLinkProps) {
	myui.Column().
		Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(2)).
		Children(func() {
			if props.Hidden > 0 || props.OnClick != nil {
				text := "Back to recent"
				if props.Hidden > 0 {
					text = fmt.Sprintf("%d earlier", props.Hidden)
				}
				myui.ButtonBase().
					Label("board-older-link").
					Style(
						style.AlignSelf(style.Center), style.PaddingX(10), style.PaddingY(4),
						style.Radius(design.DefaultRadii.MD), style.Cursor(style.CursorPointer),
						style.Hover(style.Background(p.Hover)),
					).
					OnClick(func() {
						if props.OnClick != nil {
							props.OnClick()
						}
					}).
					Children(func() {
						myui.Text(text).Style(
							design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightRegular),
							style.TextColor(p.Muted), style.Underline(true), style.SingleLine(true))
					})
			}
			if props.TotalHint != "" {
				myui.Text(props.TotalHint).
					Label("board-older-hint").
					Style(
						design.FontMono(), style.FontSize(10), style.FontWeight(design.FontWeightRegular),
						style.TextColor(p.Faint), style.SingleLine(true))
			}
		})
}

// PulseFilter identifies a board pulse quick-filter preset.
type PulseFilter string

const (
	PulseAll      PulseFilter = "all"
	PulseBlocked  PulseFilter = "blocked"
	PulseInReview PulseFilter = "in_review"
	PulseOverdue  PulseFilter = "overdue"
)

// PulseCounts holds issue counts for each Pulse filter pill.
type PulseCounts struct {
	All      int
	Active   int
	Blocked  int
	InReview int
	Overdue  int
	Triage   int
}

// DisplayConfig stores Board/List display preferences.
type DisplayConfig struct {
	GroupBy    string // "status" | "priority" | "repo" | "assignee"
	Hierarchy  string // "all" | "root"
	ShowClosed bool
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

// CalendarDayMs encodes the date shown in t's time zone as a board day.
// Issue dates are stored at UTC midnight, even when today is a local date.
func CalendarDayMs(t time.Time) int64 {
	year, month, day := t.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC).UnixMilli()
}

func utcDayStartMs(ms int64) int64 {
	return CalendarDayMs(time.UnixMilli(ms).UTC())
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

var calendarWeekdays = [7]func() string{locales.BoardWeekMon, locales.BoardWeekTue, locales.BoardWeekWed, locales.BoardWeekThu, locales.BoardWeekFri, locales.BoardWeekSat, locales.BoardWeekSun}

// IssueCalendarGrid renders the 7-column Mon–Sun issue calendar with month navigation,
// Today highlight, multi-day spanning issue bars, and an unscheduled issues tray.
func IssueCalendarGrid(p design.Palette, props IssueCalendarGridProps) {
	todayMs := props.TodayMs
	if todayMs <= 0 {
		todayMs = CalendarDayMs(myui.Current().Now())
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
					Style(design.FontMono(), style.FontSize(13), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
				myui.Textf("%d %s", grid.ScheduledCount, locales.BoardScheduled()).
					Style(design.FontSans(), style.FontSize(11), style.TextColor(p.Faint))
			})
			myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
				design.IconButton("previous", "Previous month", false, p).Label("calendar-prev").OnClick(func() {
					if props.OnPrevMonth != nil {
						props.OnPrevMonth()
					}
				})
				design.ActionButton(locales.BoardToday(), design.ButtonSecondary, p).Label("calendar-today").OnClick(func() {
					if props.OnToday != nil {
						props.OnToday()
					}
				})
				design.IconButton("next", "Next month", false, p).Label("calendar-next").OnClick(func() {
					if props.OnNextMonth != nil {
						props.OnNextMonth()
					}
				})
			})
		})
}

// The date labels and every event lane share column edges, including empty days.
var calendarColumns = style.Of(style.Width(style.Percent(100)), style.Columns(style.Repeat(7, style.Fr(1))), style.GapX(2))

func renderCalendarWeekdays(p design.Palette) {
	myui.Row().Label("calendar-weekdays").
		Style(calendarColumns, style.Height(28), style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
		Children(func() {
			for col, wd := range calendarWeekdays {
				borderLeft := float32(0)
				if col > 0 {
					borderLeft = 1
				}
				day := time.Weekday((col + 1) % 7)
				myui.Row().Label("calendar-wd-"+strings.ToLower(day.String()[:3])).
					Style(style.MinWidth(0), style.PaddingX(6), style.Align(style.Center), style.BorderWidth(0, 0, 0, borderLeft), style.BorderColor(p.Line)).
					Children(func() {
						myui.Text(wd()).Style(design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Muted))
					})
			}
		})
}

func renderCalendarWeekRow(p design.Palette, wIdx int, week CalendarWeekRow, selectedID string, onOpen func(string)) {
	myui.Column().Label(fmt.Sprintf("calendar-week-%d", wIdx)).
		Style(style.Width(style.Percent(100)), style.MinHeight(72), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line), style.Padding(4, 0, 6, 0), style.Gap(4)).
		Children(func() {
			myui.Row().Style(calendarColumns).Children(func() {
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
						Style(style.MinWidth(0), style.PaddingX(6), style.Align(style.Center), style.BorderWidth(0, 0, 0, borderLeft), style.BorderColor(p.Line)).
						Children(func() {
							if c.IsToday {
								myui.Row().Label("calendar-today-badge").
									Style(style.Height(18), style.PaddingX(5), style.Align(style.Center), style.Radius(9), style.Background(p.Accent)).
									Children(func() {
										myui.Textf("%d", c.Day).Style(design.FontMono(), style.FontSize(10), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Page))
									})
							} else {
								myui.Textf("%d", c.Day).Style(design.FontMono(), style.FontSize(11), style.TextColor(dayFg))
							}
						})
				}
			})

			for _, ln := range week.Lanes {
				myui.Row().Style(calendarColumns).Children(func() {
					for _, b := range ln.Bars {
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
								style.ColumnStart(b.StartCol+1), style.ColumnSpan(b.SpanCols),
								style.Direction(style.Horizontal), style.MinWidth(0),
								style.Height(22), style.PaddingX(6), style.Gap(4), style.Align(style.Center),
								style.Radius(design.DefaultRadii.SM), style.Background(bg),
								style.BorderWidth(1), style.BorderColor(border), style.Overflow(style.Clip), style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								if onOpen != nil {
									onOpen(issueID)
								}
							}).
							Children(func() {
								StatusMark(b.Issue.Status, 11, p)
								design.EllipsisText(fmt.Sprintf("#%d %s", b.Issue.Number, b.Issue.Title),
									style.Grow(1), style.MinWidth(0), design.FontSans(),
									style.FontSize(11), style.FontWeight(design.FontWeightRegular), style.TextColor(fg))
							})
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
				Style(design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Muted))
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
				for _, u := range unscheduled {
					iss := u
					myui.ButtonBase().Label("calendar-unscheduled-"+iss.ID).
						Style(
							style.Direction(style.Horizontal), style.Height(24), style.PaddingX(8), style.Gap(5),
							style.Align(style.Center), style.Radius(design.DefaultRadii.SM),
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
								Style(design.FontSans(), style.FontSize(11), style.TextColor(p.Ink), style.SingleLine(true))
						})
				}
			})
		})
}
