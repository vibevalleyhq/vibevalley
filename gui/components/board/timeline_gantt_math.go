package board

import (
	"math"
	"strconv"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
)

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
