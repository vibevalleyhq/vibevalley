package trajectory

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

const (
	waterfallLaneH   float32 = 10
	waterfallLaneGap float32 = 4
	waterfallBetween float32 = 4
	// waterfallShareUnit scales run shares into flex-grow factors (a sum below 1 would leave free space).
	waterfallShareUnit = 1000
)

// WaterfallLanes is the fixed lane order.
var WaterfallLanes = []protocol.TrajectoryWaterfallLane{
	protocol.TrajectoryWaterfallLaneAsked,
	protocol.TrajectoryWaterfallLaneModel,
	protocol.TrajectoryWaterfallLaneTool,
}

// WaterfallBar is one clickable span positioned within its run segment (fractions of the segment).
type WaterfallBar struct {
	Seq      int64
	Lane     protocol.TrajectoryWaterfallLane
	Row      int
	Left     float64
	Width    float64
	SpanMs   int64
	Critical bool
	TestID   string
}

// WaterfallSegment is one horizontal region. In Duration scale there is one per run, sized by the
// run's share; in Wall scale there is a single segment spanning the whole wall-clock range.
type WaterfallSegment struct {
	Share float64
	Bars  []WaterfallBar
}

// WaterfallLayout is the pure geometry of a waterfall.
type WaterfallLayout struct {
	Lanes    []protocol.TrajectoryWaterfallLane
	Segments []WaterfallSegment
	// Dividers are run boundaries as fractions of the single wall segment (Wall scale only).
	Dividers []float64
}

func shownLanes(w protocol.TrajectoryWaterfall) []protocol.TrajectoryWaterfallLane {
	var out []protocol.TrajectoryWaterfallLane
	for _, l := range WaterfallLanes {
		if slices.ContainsFunc(w.Spans, func(s protocol.TrajectoryLaneSpan) bool { return s.Lane == l }) {
			out = append(out, l)
		}
	}
	return out
}

func barTestID(seq int64, lane protocol.TrajectoryWaterfallLane, dup bool) string {
	if dup && lane != protocol.TrajectoryWaterfallLaneTool {
		return fmt.Sprintf("waterfall-bar-%s-%d", lane, seq)
	}
	return fmt.Sprintf("waterfall-bar-%d", seq)
}

func clamp01(v float64) float64 { return max(0, min(1, v)) }

// LayoutWaterfall computes bar geometry for the chosen scale.
func LayoutWaterfall(w protocol.TrajectoryWaterfall, scale SwimlaneScale) WaterfallLayout {
	lay := WaterfallLayout{Lanes: shownLanes(w)}
	if len(w.Spans) == 0 || len(lay.Lanes) == 0 {
		return lay
	}
	var totalSpan int64
	seqCount := map[int64]int{}
	for _, s := range w.Spans {
		totalSpan += max(0, s.End-s.Start)
		seqCount[s.Seq]++
	}
	totalSpan = max(1, totalSpan)
	mk := func(s protocol.TrajectoryLaneSpan, left, width float64) WaterfallBar {
		ms := max(0, s.End-s.Start)
		return WaterfallBar{
			Seq: s.Seq, Lane: s.Lane, Row: max(0, slices.Index(lay.Lanes, s.Lane)),
			Left: left, Width: width, SpanMs: ms,
			Critical: float64(ms)/float64(totalSpan) >= 0.25 && ms >= 1000,
			TestID:   barTestID(s.Seq, s.Lane, seqCount[s.Seq] > 1),
		}
	}
	if scale == ScaleWall {
		t0, t1 := w.Spans[0].Start, w.Spans[0].End
		for _, r := range w.Runs {
			t0, t1 = min(t0, r.Start), max(t1, r.End)
		}
		for _, s := range w.Spans {
			t0, t1 = min(t0, s.Start), max(t1, s.End)
		}
		total := float64(max(1, t1-t0))
		seg := WaterfallSegment{Share: 1}
		for _, s := range w.Spans {
			left := clamp01(float64(s.Start-t0) / total)
			width := max(float64(max(0, s.End-s.Start))/total, 0)
			seg.Bars = append(seg.Bars, mk(s, left, min(width, 1-left)))
		}
		for i, r := range w.Runs {
			if i > 0 {
				lay.Dividers = append(lay.Dividers, clamp01(float64(r.Start-t0)/total))
			}
		}
		lay.Segments = []WaterfallSegment{seg}
		return lay
	}
	runs := w.Runs
	if len(runs) == 0 {
		return lay
	}
	lay.Segments = make([]WaterfallSegment, len(runs))
	for i, r := range runs {
		lay.Segments[i].Share = max(r.Share, 0)
	}
	spans := slices.Clone(w.Spans)
	sort.SliceStable(spans, func(i, j int) bool { return spans[i].Start < spans[j].Start })
	r := 0
	for _, s := range spans {
		for r+1 < len(runs) && s.Start >= runs[r+1].Start {
			r++
		}
		for r > 0 && s.Start < runs[r].Start {
			r--
		}
		run := runs[r]
		took := float64(run.End - run.Start)
		left, width := 0.0, 1.0
		if took > 0 {
			left = clamp01(float64(s.Start-run.Start) / took)
			width = min(float64(max(0, s.End-s.Start))/took, 1-left)
		}
		lay.Segments[r].Bars = append(lay.Segments[r].Bars, mk(s, left, width))
	}
	return lay
}

// WaterfallProps configures WaterfallView.
type WaterfallProps struct {
	Waterfall protocol.TrajectoryWaterfall
	// Scale is the Duration/Wall toggle state; nil makes the view own it.
	Scale *myui.Signal[SwimlaneScale]
	// SelectedSeq reports the selected step seq reactively (-1 for none); nil means no selection.
	SelectedSeq func() int64
	// ToneOf colours a bar; nil falls back to a lane-based tone.
	ToneOf func(seq int64, lane protocol.TrajectoryWaterfallLane) StepTone
	// SummaryOf gives the second tooltip line of a bar.
	SummaryOf func(seq int64) string
	OnPick    func(seq int64)
}

func defaultLaneTone(_ int64, lane protocol.TrajectoryWaterfallLane) StepTone {
	switch lane {
	case protocol.TrajectoryWaterfallLaneAsked:
		return ToneWheat
	case protocol.TrajectoryWaterfallLaneModel:
		return ToneWater
	}
	return ToneLeaf
}

func waterfallMissingNote(lanes []protocol.TrajectoryWaterfallLane) string {
	var notes []string
	if !slices.Contains(lanes, protocol.TrajectoryWaterfallLaneModel) {
		notes = append(notes, "no model time")
	}
	if !slices.Contains(lanes, protocol.TrajectoryWaterfallLaneTool) {
		notes = append(notes, "no tool time")
	}
	return strings.Join(notes, " · ")
}

// WaterfallView renders the 3-lane (asked/model/tool) swimlane minimap with run dividers, a
// Duration/Wall-clock scale toggle and clickable bars labelled `waterfall-bar-<seq>`.
func WaterfallView(p design.Palette, props WaterfallProps) {
	lanes := shownLanes(props.Waterfall)
	if len(lanes) == 0 {
		return
	}
	scale := props.Scale
	if scale == nil {
		scale = myui.NewSignal(ScaleDuration)
	}
	toneOf := props.ToneOf
	if toneOf == nil {
		toneOf = defaultLaneTone
	}
	trackH := waterfallLaneH*float32(len(lanes)) + waterfallLaneGap*float32(max(0, len(lanes)-1))

	myui.Column().Label("waterfall").Style(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Gap(6),
		style.Padding(8, 10, 8, 10),
		style.Radius(components.DefaultRadii.LG),
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
			segmentRail(p, "waterfall-scales").Children(func() {
				for _, s := range SwimlaneScales {
					toggleButton("waterfall-scale-"+string(s), lblScale(s), p,
						func() bool { return scale.Get() == s },
						func() { scale.Set(s) })
				}
			})
			if note := waterfallMissingNote(lanes); note != "" {
				myui.Text(note).Label("waterfall-missing").Style(append(sans(10, 400, p.Faint), style.SingleLine(true))...)
			}
		})
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
			myui.Column().Style(style.Width(44), style.NoShrink(true), style.Height(trackH), style.Justify(style.SpaceBetween)).Children(func() {
				for _, l := range lanes {
					label(lblLane(string(l)), 10, 500, p.Faint).Label("waterfall-lane-" + string(l))
				}
			})
			myui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(trackH), style.Overflow(style.Clip)).Children(func() {
				myui.Dynamic(func() {
					waterfallTrack(p, props, lanes, scale.Get(), toneOf, trackH)
				})
			})
		})
	})
}

func waterfallTrack(p design.Palette, props WaterfallProps, lanes []protocol.TrajectoryWaterfallLane, scale SwimlaneScale, toneOf func(int64, protocol.TrajectoryWaterfallLane) StepTone, trackH float32) {
	lay := LayoutWaterfall(props.Waterfall, scale)
	for i := range lanes {
		myui.Box().Style(
			style.Position(style.Absolute), style.Left(0), style.Top(float32(i)*(waterfallLaneH+waterfallLaneGap)+(waterfallLaneH-2)/2),
			style.Width(style.Percent(100)), style.Height(2), style.Radius(1), style.Background(p.Line),
		)
	}
	myui.Row().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Width(style.Percent(100)), style.Height(trackH)).Children(func() {
		for i, seg := range lay.Segments {
			if i > 0 && scale == ScaleDuration {
				myui.Box().Style(style.Width(waterfallBetween), style.Height(style.Percent(100)), style.NoShrink(true), style.JustifyItems(style.Center)).Children(func() {
					myui.Box().Style(style.Width(1), style.Height(style.Percent(100)), style.Background(p.Line.Alpha(0.7)))
				})
			}
			myui.Box().Style(
				style.Grow(float32(seg.Share*waterfallShareUnit)), style.MinWidth(2), style.Height(style.Percent(100)),
			).Children(func() {
				for _, b := range seg.Bars {
					waterfallBar(p, props, b, toneOf)
				}
			})
		}
	})
	if scale == ScaleWall {
		for _, d := range lay.Dividers {
			myui.Box().Style(
				style.Position(style.Absolute), style.Left(style.Percent(float32(d*100))), style.Top(0),
				style.Width(1), style.Height(trackH), style.Background(p.Line.Alpha(0.7)),
			)
		}
	}
}

func waterfallBar(p design.Palette, props WaterfallProps, b WaterfallBar, toneOf func(int64, protocol.TrajectoryWaterfallLane) StepTone) {
	head := fmt.Sprintf("%s · %s", lblLane(string(b.Lane)), SecondsText(b.SpanMs))
	if props.SummaryOf != nil {
		if s := props.SummaryOf(b.Seq); s != "" {
			head += "\n" + s
		}
	}
	col := toneBar(p, toneOf(b.Seq, b.Lane))
	seq := b.Seq
	myui.ButtonBase().Label(b.TestID).Tooltip(head).Style(
		style.Position(style.Absolute),
		style.Left(style.Percent(float32(b.Left*100))),
		style.Top(float32(b.Row)*(waterfallLaneH+waterfallLaneGap)),
		style.Width(style.Percent(float32(b.Width*100))),
		style.MinWidth(5),
		style.Height(waterfallLaneH),
		style.Radius(components.DefaultRadii.XS),
		style.Cursor(style.CursorPointer),
		style.Background(func() style.Color {
			if props.SelectedSeq != nil && props.SelectedSeq() == seq {
				return p.Ink
			}
			return col
		}),
		style.Hover(style.Opacity(0.8)),
		style.FocusVisible(style.BorderColor(p.Focus), style.BorderWidth(2)),
	).OnClick(func() {
		if props.OnPick != nil {
			props.OnPick(seq)
		}
	})
}
