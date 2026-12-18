package board

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// TimelineProps configures the pure Gantt-style issue timeline. Everything is controlled by the
// caller: scale, collapsed parents and the unscheduled drawer change only through callbacks.
type TimelineProps struct {
	// Rows are the scheduled issues, depth-first with Depth/IsParent set.
	Rows        []TimelineRow
	Unscheduled []TimelineUnscheduledItem
	// TodayMs is the board day for today. Zero uses the local calendar date.
	TodayMs int64
	Scale   TimelineScale
	// ShowUnscheduled opens the bottom drawer (it is always open while nothing is scheduled).
	ShowUnscheduled bool
	// Collapsed holds the ids of parents whose children are hidden.
	Collapsed  map[string]bool
	Compact    bool
	Loading    bool
	SelectedID string
	// Scroll keeps the horizontal position across rebuilds; when nil an internal state
	// scrolls to today once.
	Scroll         *myui.ScrollState
	VerticalScroll *myui.ScrollState
	DrawerScroll   *myui.ScrollState

	OnOpen           func(id string)
	OnReschedule     func(id string, startMs, endMs *int64) // nil leaves that date untouched
	OnToggleCollapse func(id string)
	OnScheduleToday  func(id string, startMs, dueMs int64)
	OnChangeScale    func(next TimelineScale)
	OnChangeFilter   func(showUnscheduled bool)
}

type tgDragState struct {
	ID    string
	Mode  TimelineDragMode
	Delta int
}

type tgMetrics struct {
	rowH, barH, leftW float32
	dayW              float32
	totalW            float32
	todayIdx          int
	rangeStartMs      int64
	axis              core.TimelineAxisData
}

// IssueTimelineView renders the timeline header, the issue tree column, the time axis with Gantt
// bars (move / resize-start / resize-end by pointer drag) and the bottom unscheduled drawer.
func IssueTimelineView(p design.Palette, props TimelineProps) {
	props.Scale = NormalizeTimelineScale(props.Scale)
	today := core.UtcDayStart(props.TodayMs)
	if props.TodayMs <= 0 {
		today = CalendarDayMs(myui.Current().Now())
	}
	c := &tgCtx{p: p, props: props, today: today, rows: TimelineVisibleRows(props.Rows, props.Collapsed)}
	c.m = tgBuildMetrics(props, today)
	c.scroll = props.Scroll
	if c.scroll == nil {
		c.scroll = myui.NewScrollState()
		c.scroll.ScrollTo(TimelineScrollTarget(float32(c.m.todayIdx)*c.m.dayW, c.m.totalW, 0), 0)
	}
	c.drag = myui.NewSignal(tgDragState{})
	drawerOpen := props.ShowUnscheduled || (len(props.Rows) == 0 && len(props.Unscheduled) > 0)

	myui.Column().Label("issue-timeline").
		Style(style.Width(style.Percent(100)), style.Grow(1), style.MinHeight(0), style.Background(p.Page)).
		Children(func() {
			c.header()
			switch {
			case props.Loading:
				tgNote(p, "timeline-loading", "Loading…", "")
			case len(props.Rows) == 0 && len(props.Unscheduled) == 0:
				tgNote(p, "timeline-empty", locales.BoardNoScheduledIssues(), "")
			case len(props.Rows) == 0:
				tgNote(p, "timeline-no-scheduled", locales.BoardNoScheduledIssues(), "Schedule an issue below to see it on the timeline.")
			default:
				c.grid()
			}
			if drawerOpen && len(props.Unscheduled) > 0 {
				c.drawer(len(props.Rows) > 0)
			}
		})
}

type tgCtx struct {
	p       design.Palette
	props   TimelineProps
	today   int64
	rows    []TimelineRow
	m       tgMetrics
	scroll  *myui.ScrollState
	drag    *myui.Signal[tgDragState]
	gridEl  myui.Element
	hasGrid bool
}

func tgBuildMetrics(props TimelineProps, today int64) tgMetrics {
	m := tgMetrics{rowH: 38, barH: 24, leftW: 272, dayW: TimelineDayWidth(props.Scale)}
	if props.Compact {
		m.rowH, m.barH, m.leftW = 30, 20, 240
	}
	m.axis = BuildTimelineAxis(props.Rows, today, props.Scale)
	m.rangeStartMs = m.axis.RangeStartMs
	m.totalW = float32(m.axis.TotalDays) * m.dayW
	m.todayIdx = TimelineDaysFrom(m.rangeStartMs, today)
	return m
}

// jumpToday scrolls the grid so today sits about a third into the viewport.
func (c *tgCtx) jumpToday() {
	vw := float32(0)
	if c.hasGrid {
		vw = c.gridEl.Bounds().W
	}
	c.scroll.ScrollTo(TimelineScrollTarget(float32(c.m.todayIdx)*c.m.dayW, c.m.totalW, vw), 0, myui.Smooth)
}

func tgText(text string, size float32, weight int, col style.Color, mono bool) myui.Element {
	font := design.DefaultTypography.Sans
	if mono {
		font = design.DefaultTypography.Mono
	}
	return myui.Text(text).Style(style.Font(font), style.FontSize(size), style.FontWeight(weight), style.TextColor(col), style.SingleLine(true), style.FontFeatures("tnum"))
}

func tgNote(p design.Palette, label, title, hint string) {
	myui.Column().Label(label).
		Style(style.Width(style.Percent(100)), style.Padding(20, 20, 20, 20), style.Gap(6), style.Align(style.Start), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
		Children(func() {
			tgText(title, 13, 500, p.Ink, false)
			if hint != "" {
				tgText(hint, 11, 400, p.Muted, false)
			}
		})
}

func (c *tgCtx) header() {
	p, props := c.p, c.props
	h := float32(40)
	if props.Compact {
		h = 36
	}
	scaleOpts := make([]design.SegmentedOption, 0, len(TimelineScales))
	for _, s := range TimelineScales {
		name := string(s)
		label := locales.BoardTimelineMonth()
		switch s {
		case TimelineScaleWeek:
			label = locales.BoardTimelineWeek()
		case TimelineScaleQuarter:
			label = locales.BoardTimelineQuarter()
		}
		scaleOpts = append(scaleOpts, design.SegmentedOption{ID: name, Label: label, TestLabel: "timeline-scale-" + name})
	}
	myui.Row().Label("timeline-header").
		Style(style.Width(style.Percent(100)), style.Height(h), style.NoShrink(true), style.PaddingX(16), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8),
			style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				design.SegmentedControl(scaleOpts, string(props.Scale), func(id string) {
					if props.OnChangeScale != nil {
						props.OnChangeScale(NormalizeTimelineScale(TimelineScale(id)))
					}
				}, p)
				design.ActionButtonWithIcon("calendar", strings.TrimSpace(locales.BoardToday()), design.ButtonSecondary, p).Label("timeline-today-jump").OnClick(c.jumpToday)
			})
			if len(props.Unscheduled) == 0 {
				tgText(fmt.Sprintf("%d %s", len(props.Rows), locales.BoardScheduled()), 11, 400, p.Faint, false).Label("timeline-scheduled-count")
				return
			}
			active := "scheduled"
			if props.ShowUnscheduled || len(props.Rows) == 0 {
				active = "unscheduled"
			}
			design.SegmentedControl([]design.SegmentedOption{
				{ID: "scheduled", Label: locales.BoardScheduled(), TestLabel: "timeline-filter-scheduled", Count: len(props.Rows)},
				{ID: "unscheduled", Label: locales.BoardUnscheduled(), TestLabel: "timeline-filter-unscheduled", Count: len(props.Unscheduled)},
			}, active, func(id string) {
				if props.OnChangeFilter != nil {
					props.OnChangeFilter(id == "unscheduled")
				}
			}, p)
		})
}

func (c *tgCtx) grid() {
	m := c.m
	vsv := myui.ScrollView().Label("timeline-scroll")
	if c.props.VerticalScroll != nil {
		vsv = vsv.TrackScroll(c.props.VerticalScroll)
	}
	vsv.Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Start)).Children(func() {
			c.treeColumn()
			c.hasGrid = true
			myui.Row().Label("timeline-grid-scroll").
				Style(style.Grow(1), style.MinWidth(0), style.Align(style.Start), style.Overflow(style.ScrollX)).
				TrackScroll(c.scroll).Ref(&c.gridEl).
				Children(func() {
					myui.Column().Style(style.Width(m.totalW), style.NoShrink(true), style.Padding(0, 0, 14, 0)).Children(func() {
						c.axisHeader()
						c.body()
					})
				})
		})
	})
}

func (c *tgCtx) treeColumn() {
	p, m := c.p, c.m
	myui.Column().Label("timeline-tree").
		Style(style.Width(m.leftW), style.NoShrink(true), style.Background(p.Page), style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.Line)).
		Children(func() {
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Height(tgHeaderHeight), style.PaddingX(12), style.Align(style.Center), style.Justify(style.SpaceBetween),
					style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
				Children(func() {
					tgText(locales.ChannelsIssues(), 11, 600, p.Muted, false)
					design.CountPill(strconv.Itoa(len(c.props.Rows)), false, p)
				})
			for _, r := range c.rows {
				c.treeRow(r)
			}
		})
}

func (c *tgCtx) treeRow(r TimelineRow) {
	p, m := c.p, c.m
	selected := r.ID == c.props.SelectedID
	bg := p.Page
	if selected {
		bg = p.Selected
	}
	collapsed := c.props.Collapsed[r.ID]
	myui.Row().Label("timeline-row-"+r.ID).
		Style(style.Width(style.Percent(100)), style.Height(m.rowH), style.Padding(0, 10, 0, 10+float32(r.Depth)*14), style.Gap(6), style.Align(style.Center),
			style.Background(bg), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line.Alpha(0.55)), style.Cursor(style.CursorPointer)).
		OnClick(func() { c.open(r.ID) }).
		Children(func() {
			if r.IsParent {
				icon := "choose"
				if collapsed {
					icon = "next"
				}
				myui.ButtonBase().Label("timeline-row-toggle-"+r.ID).
					Style(style.Width(14), style.Height(14), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.Radius(design.DefaultRadii.SM), style.Cursor(style.CursorPointer)).
					OnClick(func() {
						if c.props.OnToggleCollapse != nil {
							c.props.OnToggleCollapse(r.ID)
						}
					}).
					Children(func() { design.Icon(icon, 11, p.Muted) })
			} else {
				myui.Box().Style(style.Width(14), style.Height(14), style.NoShrink(true))
			}
			StatusMark(r.Status, 13, p)
			tgText(fmt.Sprintf("#%d", r.Number), 10, 400, p.Faint, false).Style(style.NoShrink(true))
			design.EllipsisText(r.Title, style.Grow(1), style.MinWidth(0), design.FontSans(), style.FontSize(12), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Ink))
			if len(r.BlockedBy) > 0 {
				c.blockerLock(r)
			}
			if r.Span.Overdue {
				design.StatusDot(6, p.Berry).Label("timeline-overdue-" + r.ID).Tooltip(locales.BoardFilterOverdue())
			}
			if r.Priority == "urgent" || r.Priority == "high" {
				label, color := locales.BoardPriorityHigh(), p.WarnInk
				if r.Priority == "urgent" {
					label, color = locales.SharedPriorityUrgent(), p.Berry
				}
				tgText(label, 11, design.FontWeightMedium, color, false).Label("timeline-priority-" + r.ID).
					Tooltip(locales.BoardPriority() + " · " + label).Focusable().Style(style.NoShrink(true))
			}
			if r.OwnerName != "" {
				design.AgentAvatar(r.OwnerName, r.OwnerKind, 14, p)
			}
		})
}

func (c *tgCtx) open(id string) {
	if c.props.OnOpen != nil {
		c.props.OnOpen(id)
	}
}

func (c *tgCtx) blockerLock(r TimelineRow) {
	p := c.p
	first := r.BlockedBy[0]
	col, tips, active := p.Faint, make([]string, 0, len(r.BlockedBy)), false
	for _, b := range r.BlockedBy {
		tips = append(tips, fmt.Sprintf("%s #%d · %s", locales.BoardBlockedBy(), b.Number, b.Title))
		active = active || b.Active
	}
	if active {
		col = p.WarnInk
	}
	myui.ButtonBase().Label("timeline-blocked-by-"+first.ID).Tooltip(strings.Join(tips, "\n")).
		Style(style.Width(16), style.Height(16), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.Radius(design.DefaultRadii.SM), style.Cursor(style.CursorPointer)).
		OnClick(func() { c.open(first.ID) }).
		Children(func() { design.Icon("lock", 11, col) })
}

func (c *tgCtx) axisHeader() {
	p, m := c.p, c.m
	myui.Box().Label("timeline-axis").
		Style(style.Width(m.totalW), style.Height(tgHeaderHeight), style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
		Children(func() {
			for _, mb := range m.axis.Months {
				myui.Row().Label("timeline-month-"+mb.Key).
					Style(style.Position(style.Absolute), style.Left(float32(mb.StartIndex)*m.dayW), style.Top(0), style.Width(float32(mb.SpanDays)*m.dayW), style.Height(20),
						style.PaddingX(8), style.Align(style.Center), style.Overflow(style.Clip), style.BorderWidth(0, 1, 1, 0), style.BorderColor(p.Line.Alpha(0.6))).
					Children(func() { tgText(fmt.Sprintf("%04d-%02d", mb.Year, mb.Month), 11, 600, p.Muted, true) })
			}
			for i, t := range m.axis.Ticks {
				attrs := []style.Attr{style.Position(style.Absolute), style.Left(float32(i) * m.dayW), style.Top(20), style.Width(m.dayW), style.Height(22),
					style.Align(style.Center), style.Justify(style.Center), style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.Line.Alpha(0.45))}
				if t.IsWeekend {
					attrs = append(attrs, style.Background(p.Line.Alpha(0.18)))
				}
				myui.Row().Label("timeline-tick-" + t.DateKey).Style(attrs...).Children(func() {
					if !TimelineTickLabelVisible(c.props.Scale, i, m.todayIdx, t.IsMonday, t.IsToday, m.dayW) {
						return
					}
					label, col := strconv.FormatUint(uint64(t.DayOfMonth), 10), p.Muted
					if c.props.Scale == TimelineScaleWeek {
						label = fmt.Sprintf("%s %d", calendarWeekdays[t.WeekdayIndex%7](), t.DayOfMonth)
					}
					if t.IsWeekend {
						col = p.Faint
					}
					tgText(label, 11, 400, col, false)
				})
			}
			myui.Row().Label("timeline-today-chip").
				Style(style.Position(style.Absolute), style.Left(float32(m.todayIdx)*m.dayW+m.dayW/2-tgTodayChipHalf), style.Top(20), style.Width(tgTodayChipHalf*2), style.Height(22),
					style.Align(style.Center), style.Justify(style.Center)).
				Children(func() {
					myui.Row().Style(style.PaddingX(4), style.Radius(design.DefaultRadii.SM), style.Background(p.Accent)).
						Children(func() { tgText(strings.TrimSpace(locales.BoardToday()), 10, 600, p.OnAccent, false) })
				})
		})
}

func (c *tgCtx) body() {
	p, m := c.p, c.m
	myui.Box().Label("timeline-body").Style(style.Width(m.totalW), style.Height(float32(len(c.rows))*m.rowH)).Children(func() {
		for i, t := range m.axis.Ticks {
			if !TimelineGridLineVisible(c.props.Scale, t.IsMonday, t.IsFirstOfMonth, t.IsToday) {
				continue
			}
			lineA := float32(0.28)
			if t.IsMonday {
				lineA = 0.55
			}
			attrs := []style.Attr{style.Position(style.Absolute), style.Left(float32(i) * m.dayW), style.Top(0), style.Bottom(0), style.Width(m.dayW),
				style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.Line.Alpha(lineA))}
			if t.IsWeekend && c.props.Scale != TimelineScaleQuarter {
				attrs = append(attrs, style.Background(p.Line.Alpha(0.14)))
			}
			myui.Box().Style(attrs...)
		}
		myui.Box().Label("timeline-today-line").
			Style(style.Position(style.Absolute), style.Left(float32(m.todayIdx)*m.dayW+float32(int(m.dayW/2))), style.Top(0), style.Bottom(0), style.Width(2), style.Background(p.Accent))
		for i, r := range c.rows {
			c.lane(i, r)
		}
	})
}

// shown returns the bar geometry for r, following the live drag preview when r is being dragged.
func (c *tgCtx) shown(r TimelineRow) (TimelineBarGeometry, *TimelineDragResult) {
	if ds := c.drag.Get(); ds.ID == r.ID && ds.Mode != "" {
		res := ComputeTimelineDrag(r.Span, ds.Mode, ds.Delta)
		return ComputeTimelineBar(c.m.rangeStartMs, res.StartMs, res.DurationDays, c.m.dayW), &res
	}
	return ComputeTimelineBar(c.m.rangeStartMs, r.Span.StartMs, r.Span.DurationDays, c.m.dayW), nil
}

func tgDateSpan(startMs, endMs int64) string {
	s, e := FormatISODate(startMs), FormatISODate(endMs)
	if s == e {
		return s
	}
	return s + " → " + e
}

func tgTooltip(r TimelineRow) string {
	parts := []string{fmt.Sprintf("#%d %s", r.Number, r.Title), r.Status + " · " + tgDateSpan(r.Span.StartMs, r.Span.EndMs)}
	if r.Span.Overdue {
		parts = append(parts, locales.BoardFilterOverdue())
	}
	if r.Span.RolledUp {
		parts = append(parts, "Dates roll up from sub-issues")
	}
	return strings.Join(parts, "\n")
}

func (c *tgCtx) lane(i int, r TimelineRow) {
	p, m := c.p, c.m
	g0 := ComputeTimelineBar(m.rangeStartMs, r.Span.StartMs, r.Span.DurationDays, m.dayW)
	lbl := ComputeTimelineBarLabel(g0.Width, true, r.Number, r.Title)
	barTop := float32(int((m.rowH - m.barH) / 2))
	myui.Box().Label("timeline-lane-"+r.ID).
		Style(style.Position(style.Absolute), style.Left(0), style.Top(float32(i)*m.rowH), style.Width(m.totalW), style.Height(m.rowH),
			style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line.Alpha(0.45))).
		Children(func() {
			c.bar(r, barTop, lbl)
			if lbl.ShowExternal {
				myui.ButtonBase().Label("timeline-bar-external-label-"+r.ID).Tooltip(tgTooltip(r)).
					Style(style.Position(style.Absolute), style.Left(g0.Left+g0.Width+6), style.Top(barTop), style.Height(m.barH), style.MaxWidth(max(96, m.totalW-(g0.Left+g0.Width+14))),
						style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(4), style.PaddingX(6), style.Radius(design.DefaultRadii.SM), style.Background(p.Page), style.Cursor(style.CursorPointer),
						style.Dynamic(func() style.Attr {
							if c.drag.Get().ID == r.ID {
								return style.Opacity(0)
							}
							return style.Opacity(1)
						})).
					OnClick(func() { c.open(r.ID) }).
					Children(func() {
						if !lbl.ShowNumberInside {
							tgText(fmt.Sprintf("#%d", r.Number), 10, 500, p.Faint, false).Style(style.NoShrink(true))
						}
						design.EllipsisText(r.Title, style.Grow(1), style.MinWidth(0), design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Ink))
					})
			}
			myui.Show(func() bool { ds := c.drag.Get(); return ds.ID == r.ID && ds.Mode != "" }, func() {
				myui.Row().Label("timeline-drag-pill-"+r.ID).
					Style(style.Position(style.Absolute), style.Top(barTop-2), style.ZIndex(20), style.PaddingX(6), style.PaddingY(2), style.Radius(design.DefaultRadii.SM),
						style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Accent),
						style.Dynamic(func() style.Attr {
							g, _ := c.shown(r)
							return style.Left(g.Left + g.Width + 6)
						})).
					Children(func() {
						myui.Text(func() string {
							if _, res := c.shown(r); res != nil {
								return tgDateSpan(res.StartMs, res.EndMs)
							}
							return ""
						}).Style(design.FontMono(), style.FontSize(10), style.TextColor(p.Ink), style.SingleLine(true))
					})
			})
		})
}

func tgToneColors(p design.Palette, tone string) (fill, border style.Color) {
	switch tone {
	case "leaf":
		return p.Leaf.Alpha(0.22), p.Leaf.Alpha(0.65)
	case "wheat":
		return p.Wheat.Alpha(0.22), p.Wheat.Alpha(0.65)
	case "berry":
		return p.Berry.Alpha(0.2), p.Berry.Alpha(0.65)
	case "water":
		return p.Water.Alpha(0.2), p.Water.Alpha(0.6)
	default:
		return p.Idle.Alpha(0.18), p.LineStrong
	}
}

// tgDragger turns the pointer events of one bar (body and both edge handles) into a drag preview
// and, on release, an OnReschedule call.
type tgDragger struct {
	c       *tgCtx
	row     TimelineRow
	mode    TimelineDragMode
	x0      float32
	active  bool
	started bool
	moved   bool // suppresses the click that follows a drag or a handle press
}

func (d *tgDragger) pointer(mode TimelineDragMode) func(myui.PointerEvent) {
	return func(ev myui.PointerEvent) {
		switch ev.Kind {
		case myui.PointerPress:
			if ev.Button != 0 {
				return
			}
			d.active, d.started, d.mode, d.x0 = true, false, mode, ev.Window.X
			d.moved = mode != TimelineDragMove
		case myui.PointerMove:
			if !d.active || d.mode != mode {
				return
			}
			dx := ev.Window.X - d.x0
			if !d.started && max(dx, -dx) < tgDragActivatePx {
				return
			}
			d.started, d.moved = true, true
			d.c.drag.Set(tgDragState{ID: d.row.ID, Mode: mode, Delta: TimelineDragDeltaDays(dx, d.c.m.dayW)})
		case myui.PointerRelease:
			d.finish(mode, ev.Window.X-d.x0, true)
		case myui.PointerCancel:
			d.finish(mode, 0, false)
		}
	}
}

func (d *tgDragger) finish(mode TimelineDragMode, dx float32, commit bool) {
	if !d.active || d.mode != mode {
		return
	}
	started := d.started
	d.active, d.started = false, false
	d.c.drag.Set(tgDragState{})
	if !commit || !started {
		return
	}
	res := ComputeTimelineDrag(d.row.Span, mode, TimelineDragDeltaDays(dx, d.c.m.dayW))
	if (res.StartMs != d.row.Span.StartMs || res.EndMs != d.row.Span.EndMs) && d.c.props.OnReschedule != nil {
		d.c.props.OnReschedule(d.row.ID, res.StartAtMs, res.DueAtMs)
	}
}

func (c *tgCtx) bar(r TimelineRow, top float32, lbl TimelineBarLabel) {
	p, m := c.p, c.m
	fill, border := tgToneColors(p, TimelineBarTone(r.Status, r.Priority, r.Span.Overdue))
	selected := r.ID == c.props.SelectedID
	dashed := r.Span.RolledUp && !r.Span.HasExplicitStart && !r.Span.HasExplicitDue
	d := &tgDragger{c: c, row: r}
	attrs := []style.Attr{
		style.Position(style.Absolute), style.Top(top), style.Height(m.barH),
		style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(6), style.PaddingX(8),
		style.Radius(design.DefaultRadii.SM), style.Background(p.Page), style.BorderWidth(1), style.Overflow(style.Clip), style.Cursor(style.CursorGrab),
		style.Dynamic(func() style.Attr {
			g, prev := c.shown(r)
			bc := border
			if selected || prev != nil {
				bc = p.Accent
			}
			dynAttrs := []style.Attr{style.Left(g.Left), style.Width(g.Width), style.BorderColor(bc)}
			return style.Of(dynAttrs...)
		}),
	}
	if dashed {
		attrs = append(attrs, style.BorderStyle(style.Dashed))
	}
	if !lbl.ShowTitleInside {
		attrs = append(attrs, style.Justify(style.Center), style.PaddingX(6))
	}
	myui.ButtonBase().Label("timeline-bar-" + r.ID).Tooltip(tgTooltip(r)).Style(attrs...).
		OnPointer(d.pointer(TimelineDragMove)).
		OnClick(func() {
			if d.moved {
				d.moved = false
				return
			}
			c.open(r.ID)
		}).
		Children(func() {
			myui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.Background(fill))
			if lbl.ShowNumberInside {
				tgText(fmt.Sprintf("#%d", r.Number), 10, 500, p.Ink, false).Style(style.NoShrink(true))
			}
			if lbl.ShowTitleInside {
				design.EllipsisText(r.Title, style.Grow(1), style.MinWidth(0), design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Ink))
			}
			c.handle(r, d, TimelineDragResizeStart)
			c.handle(r, d, TimelineDragResizeEnd)
		})
}

func (c *tgCtx) handle(r TimelineRow, d *tgDragger, mode TimelineDragMode) {
	p := c.p
	edge := style.Left(0)
	if mode == TimelineDragResizeEnd {
		edge = style.Right(0)
	}
	myui.Box().Label("timeline-"+string(mode)+"-"+r.ID).
		Style(style.Position(style.Absolute), edge, style.Top(0), style.Bottom(0), style.Width(6), style.ZIndex(2), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorResizeEW)).
		OnPointer(d.pointer(mode)).
		Children(func() {
			myui.Box().Style(style.Width(2), style.Height(12), style.Radius(1),
				style.Dynamic(func() style.Attr {
					if ds := c.drag.Get(); ds.ID == r.ID && ds.Mode == mode {
						return style.Background(p.Accent)
					}
					return style.Background(p.Accent.Alpha(0))
				}))
		})
}

func (c *tgCtx) drawer(canClose bool) {
	p := c.p
	items := c.props.Unscheduled
	myui.Column().Label("timeline-unscheduled-list").
		Style(style.Width(style.Percent(100)), style.NoShrink(true), style.MaxHeight(208), style.Background(p.Side), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Height(32), style.NoShrink(true), style.PaddingX(16), style.Align(style.Center), style.Justify(style.SpaceBetween), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						tgText(locales.BoardUnscheduled(), 11, 600, p.Muted, false)
						design.CountPill(strconv.Itoa(len(items)), false, p)
					})
					if canClose {
						design.IconButton("close", "Hide unscheduled", false, p).Label("timeline-unscheduled-close").OnClick(func() {
							if c.props.OnChangeFilter != nil {
								c.props.OnChangeFilter(false)
							}
						})
					}
				})
			dsv := myui.ScrollView()
			if c.props.DrawerScroll != nil {
				dsv = dsv.TrackScroll(c.props.DrawerScroll)
			}
			dsv.Style(style.MinHeight(0), style.MaxHeight(176), style.PaddingX(8), style.PaddingY(4)).Children(func() {
				startMs, dueMs := TimelineScheduleTodaySpan(c.today)
				for _, it := range items {
					c.drawerItem(it, startMs, dueMs)
				}
			})
		})
}

func (c *tgCtx) drawerItem(it TimelineUnscheduledItem, startMs, dueMs int64) {
	p := c.p
	myui.Row().Label("timeline-unscheduled-item-"+it.ID).
		Style(style.Width(style.Percent(100)), style.Height(32), style.PaddingX(8), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(design.DefaultRadii.SM)).
		Children(func() {
			myui.ButtonBase().Label("timeline-unscheduled-open-"+it.ID).
				Style(style.Direction(style.Horizontal), style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center), style.Cursor(style.CursorPointer)).
				OnClick(func() { c.open(it.ID) }).
				Children(func() {
					StatusMark(it.Status, 13, p)
					tgText(fmt.Sprintf("#%d", it.Number), 10, 400, p.Faint, false).Style(style.NoShrink(true))
					design.EllipsisText(it.Title, style.Grow(1), style.MinWidth(0), design.FontSans(), style.FontSize(12), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Ink))
				})
			design.ActionButtonWithIcon("calendar", "Schedule Today", design.ButtonGhost, p).Label("timeline-schedule-today-" + it.ID).OnClick(func() {
				if c.props.OnScheduleToday != nil {
					c.props.OnScheduleToday(it.ID, startMs, dueMs)
				}
			})
		})
}

// TimelineScale is the horizontal zoom of the issue timeline.
type TimelineScale string

const (
	TimelineScaleWeek    TimelineScale = "week"
	TimelineScaleMonth   TimelineScale = "month"
	TimelineScaleQuarter TimelineScale = "quarter"
)

// TimelineScales lists the selectable scales in display order.
var TimelineScales = []TimelineScale{TimelineScaleWeek, TimelineScaleMonth, TimelineScaleQuarter}

// TimelineDragMode names which part of a Gantt bar the pointer drags.
type TimelineDragMode string

const (
	TimelineDragMove        TimelineDragMode = "move"
	TimelineDragResizeStart TimelineDragMode = "resize-start"
	TimelineDragResizeEnd   TimelineDragMode = "resize-end"
)

// Fixed geometry, in DIPs, shared by the view and the math below.
const (
	tgHeaderHeight    float32 = 42
	tgBarMinWidth     float32 = 18
	tgBarTitleInside  float32 = 160
	tgBarNumberMin    float32 = 36
	tgBarInnerPadding float32 = 16
	tgBarInnerGap     float32 = 6
	tgTodayChipHalf   float32 = 20
	tgDragActivatePx  float32 = 4
)

// TimelineDayWidth returns the pixel width of one day column at scale (unknown scales read as month).
func TimelineDayWidth(scale TimelineScale) float32 {
	switch scale {
	case TimelineScaleWeek:
		return 48
	case TimelineScaleQuarter:
		return 14
	default:
		return 28
	}
}

// NormalizeTimelineScale maps empty or unknown values to the month scale.
func NormalizeTimelineScale(scale TimelineScale) TimelineScale {
	switch scale {
	case TimelineScaleWeek, TimelineScaleQuarter:
		return scale
	default:
		return TimelineScaleMonth
	}
}

// TimelineSpan is the UTC-day-aligned schedule of one issue (the server's resolved span).
type TimelineSpan struct {
	StartMs          int64
	EndMs            int64
	DurationDays     int64
	HasExplicitStart bool
	HasExplicitDue   bool
	RolledUp         bool // dates derived from children (dashed bar when neither date is explicit)
	Overdue          bool
}

// TimelineBlocker is one issue blocking a row.
type TimelineBlocker struct {
	ID     string
	Number int64
	Title  string
	Active bool // blocker not closed yet
}

// TimelineRow is one scheduled issue, supplied depth-first with Depth set.
type TimelineRow struct {
	ID         string
	Number     int64
	Title      string
	Status     string
	Priority   string
	OwnerName  string
	OwnerKind  string
	Span       TimelineSpan
	Depth      int
	IsParent   bool
	ChildCount int
	BlockedBy  []TimelineBlocker
}

// TimelineUnscheduledItem is one issue without any schedule.
type TimelineUnscheduledItem struct {
	ID     string
	Number int64
	Title  string
	Status string
}

// TimelineVisibleRows drops the descendants of collapsed parents; rows are depth-first.
func TimelineVisibleRows(rows []TimelineRow, collapsed map[string]bool) []TimelineRow {
	out := make([]TimelineRow, 0, len(rows))
	hideBelow := -1
	for _, r := range rows {
		if hideBelow >= 0 {
			if r.Depth > hideBelow {
				continue
			}
			hideBelow = -1
		}
		out = append(out, r)
		if r.IsParent && collapsed[r.ID] {
			hideBelow = r.Depth
		}
	}
	return out
}

// BuildTimelineAxis lays the day axis for scale over the rows' span union and today (all UTC day starts).
func BuildTimelineAxis(rows []TimelineRow, todayDayMs int64, scale TimelineScale) core.TimelineAxisData {
	minDay, maxDay := todayDayMs, todayDayMs
	for _, r := range rows {
		minDay = min(minDay, r.Span.StartMs)
		maxDay = max(maxDay, r.Span.EndMs)
	}
	return core.BuildTimelineAxis(string(NormalizeTimelineScale(scale)), minDay, maxDay, todayDayMs)
}

// TimelineDaysFrom is the whole-day distance between two UTC day starts.
func TimelineDaysFrom(startDayMs, endDayMs int64) int {
	return int(math.Round(float64(endDayMs-startDayMs) / float64(protocol.DayMs)))
}

// TimelineDragDeltaDays snaps a horizontal pointer travel dx (px) to whole days, rounding half up.
func TimelineDragDeltaDays(dx, dayWidth float32) int {
	if dayWidth <= 0 {
		return 0
	}
	return int(math.Floor(float64(dx/dayWidth) + 0.5))
}

// TimelineDragResult is the snapped outcome of dragging or resizing a bar.
type TimelineDragResult struct {
	StartMs      int64
	EndMs        int64
	DurationDays int64
	// StartAtMs and DueAtMs are the date patch to persist; nil leaves that date untouched.
	StartAtMs *int64
	DueAtMs   *int64
	// Span is the span once the patch lands, shown until the next schedule arrives.
	Span TimelineSpan
}

// ComputeTimelineDrag snaps a bar move or edge resize by deltaDays, clamping start <= due.
func ComputeTimelineDrag(span TimelineSpan, mode TimelineDragMode, deltaDays int) TimelineDragResult {
	res := core.ComputeTimelineDrag(protocol.IssueScheduleSpan{
		StartMs: span.StartMs, EndMs: span.EndMs, DurationDays: span.DurationDays,
		HasExplicitStart: span.HasExplicitStart, HasExplicitDue: span.HasExplicitDue,
		RolledUp: span.RolledUp, Overdue: span.Overdue,
	}, string(mode), int64(deltaDays))
	return TimelineDragResult{
		StartMs: res.StartMs, EndMs: res.EndMs, DurationDays: res.DurationDays,
		StartAtMs: res.StartAt, DueAtMs: res.DueAt,
		Span: TimelineSpan{
			StartMs: res.Span.StartMs, EndMs: res.Span.EndMs, DurationDays: res.Span.DurationDays,
			HasExplicitStart: res.Span.HasExplicitStart, HasExplicitDue: res.Span.HasExplicitDue,
			RolledUp: res.Span.RolledUp, Overdue: res.Span.Overdue,
		},
	}
}

// TimelineBarGeometry is a bar's left offset and width in axis pixels.
type TimelineBarGeometry struct {
	Left  float32
	Width float32
}

// ComputeTimelineBar positions a bar starting at startMs lasting durationDays on an axis beginning at rangeStartMs.
func ComputeTimelineBar(rangeStartMs, startMs, durationDays int64, dayWidth float32) TimelineBarGeometry {
	idx := TimelineDaysFrom(rangeStartMs, startMs)
	width := max(tgBarMinWidth, dayWidth-4, float32(durationDays)*dayWidth-4)
	return TimelineBarGeometry{Left: float32(idx)*dayWidth + 2, Width: width}
}

// TimelineBarLabel decides where a bar's number and title go.
type TimelineBarLabel struct {
	ShowNumberInside bool // "#n" fits inside the bar
	ShowTitleInside  bool // title (possibly truncated) sits inside the bar
	ShowExternal     bool // number+title go to the right of the bar instead
}

// ComputeTimelineBarLabel picks inside/outside labelling for a bar of the given pixel width.
func ComputeTimelineBarLabel(width float32, showNumber bool, number int64, title string) TimelineBarLabel {
	numberW := float32(0)
	if showNumber {
		numberW = tgEstimateLabelWidth("#"+strconv.FormatInt(number, 10)) + tgBarInnerGap
	}
	fits := tgBarInnerPadding+numberW+tgEstimateLabelWidth(title) <= width
	inside := width >= tgBarTitleInside || fits
	return TimelineBarLabel{
		ShowNumberInside: showNumber && width >= tgBarNumberMin,
		ShowTitleInside:  inside,
		ShowExternal:     !inside,
	}
}

// TimelineTickLabelVisible reports whether the day tick at idx carries a label: on the scale's step,
// not today (the chip owns it) and clear of the today chip.
func TimelineTickLabelVisible(scale TimelineScale, idx, todayIdx int, isMonday, isToday bool, dayWidth float32) bool {
	if isToday {
		return false
	}
	scale = NormalizeTimelineScale(scale)
	step, half := 2, float32(8)
	switch scale {
	case TimelineScaleWeek:
		step, half = 1, 22
	case TimelineScaleQuarter:
		step, half = 7, 8
	}
	onStep := ((idx-todayIdx)%step+step)%step == 0
	if scale == TimelineScaleQuarter {
		onStep = isMonday
	}
	dist := float32(math.Abs(float64(idx-todayIdx))) * dayWidth
	return onStep && dist >= tgTodayChipHalf+half+2
}

// TimelineGridLineVisible reports whether a body column line is drawn for the tick (quarter thins to weeks).
func TimelineGridLineVisible(scale TimelineScale, isMonday, isFirstOfMonth, isToday bool) bool {
	if NormalizeTimelineScale(scale) != TimelineScaleQuarter {
		return true
	}
	return isMonday || isFirstOfMonth || isToday
}

// TimelineBarTone names the bar's colour family: "leaf", "wheat", "berry", "water" or "muted".
func TimelineBarTone(status, priority string, overdue bool) string {
	switch status {
	case "done":
		return "leaf"
	case "cancelled", "canceled":
		return "muted"
	}
	if overdue {
		return "berry"
	}
	switch status {
	case "in_progress":
		return "water"
	case "in_review":
		return "wheat"
	}
	switch priority {
	case "urgent":
		return "berry"
	case "high":
		return "wheat"
	}
	return "muted"
}

// TimelineScrollTarget is the horizontal offset that puts today about a third into a viewport.
func TimelineScrollTarget(todayX, totalWidth, viewportWidth float32) float32 {
	if viewportWidth <= 0 {
		viewportWidth = 720
	}
	maxScroll := max(0, totalWidth-viewportWidth)
	return min(maxScroll, max(0, todayX-float32(math.Round(float64(viewportWidth)*0.32))))
}

// TimelineScheduleTodaySpan is the default span given to an unscheduled issue: today through two days later.
func TimelineScheduleTodaySpan(todayDayMs int64) (startMs, dueMs int64) {
	return todayDayMs, todayDayMs + 2*int64(protocol.DayMs)
}

func tgEstimateLabelWidth(s string) float32 {
	var w float32
	for _, r := range s {
		if r >= 0x2E80 {
			w += 11
		} else {
			w += 6.2
		}
	}
	return w
}
