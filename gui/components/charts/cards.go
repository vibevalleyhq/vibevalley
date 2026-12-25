// Package charts provides pure R2 chart and KPI cards
// built on kit/chart, gui/design.ChartHost, and gui/design.
package charts

import (
	"fmt"
	"math"
	"slices"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/pkg/chart"
)

// StatCardItem describes one KPI metric card in StatCards.
type StatCardItem struct {
	Label string
	Value string
	Delta string
	Tone  design.TagTone
	Icon  string
}

// ChartSelection describes a user-clicked data point or category column on an interactive chart.
type ChartSelection struct {
	Index          int
	Label          string
	SeriesIndex    int
	SeriesName     string
	Value          float64
	FormattedValue string
}

// ChartCardOptions configures the shared header, KPI readout, range switcher, and height of a chart card.
type ChartCardOptions struct {
	Title         string
	Subtitle      string
	Value         string
	Delta         string
	DeltaTone     design.TagTone
	Width         float32
	Height        float32
	Ranges        []string
	ActiveRange   string
	OnRange       func(string)
	SelectedIndex *int
	OnSelect      func(ChartSelection)
}

// BarListItem describes one ranked horizontal bar row in BarListCard.
type BarListItem struct {
	Label      string
	ValueLabel string
	Value      float64
	Tone       design.TagTone
}

// ActivityRingItem describes one concentric progress ring in ActivityRingsCard.
type ActivityRingItem struct {
	Label      string
	ValueLabel string
	Ratio      float32
	Color      style.Color
}

var (
	statCardBase = style.Of(
		style.Grow(1),
		style.MinWidth(140),
		style.Padding(12, 14),
		style.Gap(6),
		style.Radius(design.DefaultRadii.LG),
		style.BorderWidth(1),
	)
	chartCardBase = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Padding(14, 16),
		style.Gap(12),
		style.Radius(design.DefaultRadii.XL),
		style.BorderWidth(1),
	)
)

// StatCards renders a responsive horizontal row of KPI metric cards.
func StatCards(items []StatCardItem, p design.Palette) myui.Element {
	return myui.Row().Label("stat-cards").Style(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Gap(10),
		style.Wrap(true),
	).Children(func() {
		for _, item := range items {
			it := item
			myui.Column().BaseStyle(
				statCardBase,
				style.Background(p.Elevated),
				style.BorderColor(p.Line),
			).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Gap(6)).Children(func() {
					design.Text(it.Label, design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					if it.Icon != "" {
						design.Icon(it.Icon, design.IconSizeSM, p.Faint)
					}
				})
				myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					design.Text(it.Value, design.RoleMetric, p, style.SingleLine(true))
					if it.Delta != "" {
						tone := it.Tone
						if tone == "" {
							tone = design.TagToneOk
						}
						design.Tag(it.Delta, tone, p)
					}
				})
			})
		}
	})
}

func chartCardShell(label string, opts ChartCardOptions, p design.Palette, body func()) myui.Element {
	return myui.Column().Label(label).BaseStyle(
		chartCardBase,
		style.Background(p.Elevated),
		style.BorderColor(p.Line),
	).Children(func() {
		if opts.Title != "" || opts.Subtitle != "" || opts.Value != "" || len(opts.Ranges) > 0 {
			myui.Row().Style(
				style.Width(style.Percent(100)),
				style.MinWidth(0),
				style.Align(style.Start),
				style.Justify(style.SpaceBetween),
				style.Gap(10),
				style.Wrap(true),
			).Children(func() {
				myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					if opts.Title != "" {
						design.Text(opts.Title, design.RoleHeading, p, style.SingleLine(true))
					}
					if opts.Subtitle != "" {
						design.Text(opts.Subtitle, design.RoleMuted, p, style.SingleLine(true))
					}
					if opts.Value != "" {
						myui.Row().Style(style.PaddingTop(4), style.Gap(8), style.Align(style.Center)).Children(func() {
							design.Text(opts.Value, design.RoleMetric, p, style.SingleLine(true))
							if opts.Delta != "" {
								tone := opts.DeltaTone
								if tone == "" {
									tone = design.TagToneOk
								}
								design.Tag(opts.Delta, tone, p)
							}
						})
					}
				})
				if len(opts.Ranges) > 0 {
					segOpts := make([]design.SegmentedOption, 0, len(opts.Ranges))
					for _, r := range opts.Ranges {
						segOpts = append(segOpts, design.SegmentedOption{ID: r, Label: r})
					}
					active := opts.ActiveRange
					if active == "" {
						active = opts.Ranges[0]
					}
					rangeSel := myui.NewSignal(max(0, slices.IndexFunc(segOpts, func(o design.SegmentedOption) bool { return o.ID == active })))
					design.Segmented(rangeSel, segOpts, false, p).OnChange(func() {
						if opts.OnRange != nil {
							opts.OnRange(segOpts[rangeSel.Peek()].ID)
						}
					})
				}
			})
		}
		if body != nil {
			body()
		}
	})
}

func renderOptionsForPalette(p design.Palette) chart.RenderOptions {
	if p.Dark {
		return chart.DarkRenderOptions()
	}
	return chart.LightRenderOptions()
}

// ChartCard renders a generic chart card hosting a compiled kit/chart.Spec
// on gui/design.ChartHost with optional hover crosshairs and click-to-select datum callbacks.
func ChartCard(opts ChartCardOptions, spec *chart.Spec, p design.Palette) myui.Element {
	h := opts.Height
	if h <= 0 {
		h = 220
	}
	compiled, selectedTarget := compileCardScene(opts, spec, h, p)
	state := &chartCardInteraction{compiled: compiled}

	return chartCardShell("chart-card", opts, p, func() {
		myui.Box().Style(style.Width(style.Percent(100)), style.Height(h)).Children(func() {
			state.hostEl = design.CanvasHost(p, design.CanvasHostOptions{
				Label:      "chart-host",
				Kind:       design.HostChart,
				Background: p.Elevated,
				Draw: func(pt *myui.Painter, viewport myui.Rect, _ design.CameraState) {
					state.paint(pt, viewport, selectedTarget)
				},
				OnPointer: func(ev myui.PointerEvent, wx, wy float32) {
					state.handlePointer(ev, wx, wy, opts.OnSelect)
				},
			})
			if opts.OnSelect != nil {
				state.hostEl.Style(style.Cursor(style.CursorPointer))
			}
			state.hostEl.OnPointerMove(state.updateHover)
			state.hostEl.OnHover(state.handleHoverChange)
		})
	})
}

type chartCardInteraction struct {
	compiled    *chart.Scene
	hostEl      myui.Element
	lastBoxW    float32
	lastBoxH    float32
	hoverTarget *chart.HoverTarget
}

func compileCardScene(opts ChartCardOptions, spec *chart.Spec, h float32, p design.Palette) (*chart.Scene, *chart.HoverTarget) {
	if spec == nil {
		return nil, nil
	}
	effSpec := *spec
	if opts.Width > 0 && effSpec.Width == nil && effSpec.Height == nil {
		effSpec.Width = new(float64(max(float32(220), opts.Width-32)))
		effSpec.Height = new(float64(h))
	}
	ro := renderOptionsForPalette(p)
	compiled, err := chart.CompileScene(&effSpec, &ro)
	if err != nil || compiled == nil {
		return nil, nil
	}
	var selected *chart.HoverTarget
	if opts.SelectedIndex != nil {
		selected = compiled.HitMap.TargetAtIndex(*opts.SelectedIndex, nil)
	}
	return compiled, selected
}

func (c *chartCardInteraction) boxSize() (float32, float32) {
	if c.hostEl.Valid() {
		b := c.hostEl.Bounds()
		if b.W > 0 && b.H > 0 {
			return b.W, b.H
		}
	}
	return c.lastBoxW, c.lastBoxH
}

func (c *chartCardInteraction) repaint() {
	if c.hostEl.Valid() {
		c.hostEl.Repaint()
	}
}

func (c *chartCardInteraction) paint(pt *myui.Painter, viewport myui.Rect, selected *chart.HoverTarget) {
	if c.compiled == nil {
		return
	}
	c.lastBoxW, c.lastBoxH = viewport.W, viewport.H
	chart.PaintScene(pt, c.compiled, &chart.PainterOptions{
		Viewport: viewport,
		Fit:      true,
		Clip:     true,
		Selected: selected,
		Hover:    c.hoverTarget,
	})
}

func (c *chartCardInteraction) updateHover(wx, wy float32) {
	if c.compiled == nil {
		return
	}
	boxW, boxH := c.boxSize()
	next := c.compiled.HitTestLocal(boxW, boxH, true, 1.0, wx, wy, nil)
	if hoverTargetIndex(c.hoverTarget) != hoverTargetIndex(next) {
		c.hoverTarget = next
		c.repaint()
	}
}

func hoverTargetIndex(t *chart.HoverTarget) int {
	if t == nil {
		return -2
	}
	return t.Index
}

func (c *chartCardInteraction) handleHoverChange(inside bool) {
	if !inside && c.hoverTarget != nil {
		c.hoverTarget = nil
		c.repaint()
	}
}

func (c *chartCardInteraction) handlePointer(ev myui.PointerEvent, wx, wy float32, onSelect func(ChartSelection)) {
	if c.compiled == nil {
		return
	}
	switch ev.Kind {
	case myui.PointerMove:
		c.updateHover(wx, wy)
	case myui.PointerPress:
		if ev.Button != 0 {
			return
		}
		boxW, boxH := c.boxSize()
		hit := c.compiled.HitTestLocal(boxW, boxH, true, 1.0, wx, wy, nil)
		c.hoverTarget = hit
		c.repaint()
		emitChartSelection(hit, onSelect)
	case myui.PointerCancel:
		c.handleHoverChange(false)
	}
}

func emitChartSelection(hit *chart.HoverTarget, onSelect func(ChartSelection)) {
	if hit == nil || onSelect == nil || len(hit.Entries) == 0 {
		return
	}
	first := hit.Entries[0]
	val := 0.0
	if first.Value != nil {
		val = *first.Value
	}
	onSelect(ChartSelection{
		Index:          hit.Index,
		Label:          hit.Title,
		SeriesIndex:    first.SeriesIndex,
		SeriesName:     first.SeriesName,
		Value:          val,
		FormattedValue: first.FormattedValue,
	})
}

// JSONChartCard parses a pkg/chart JSON specification and renders it via the canonical GPU ChartCard.
func JSONChartCard(specJSON, title string, height float32, p design.Palette) myui.Element {
	spec, err := chart.ParseSpec(specJSON)
	if err != nil || spec == nil {
		msg := "Chart render error"
		if err != nil {
			msg = err.Error()
		}
		return myui.Column().Style(style.Gap(4)).Children(func() {
			design.Text(msg, design.RoleMuted, p, style.TextColor(p.Berry))
		})
	}
	return ChartCard(ChartCardOptions{Title: title, Height: height}, spec, p)
}

// AreaChartCard renders an area chart wrapped in a ChartCard.
func AreaChartCard(opts ChartCardOptions, spec chart.AreaSpec, p design.Palette) myui.Element {
	cs := chart.NewChartSpec(chart.Kind{Type: chart.ChartTypeArea, Area: &spec})
	return ChartCard(opts, &cs, p)
}

// LineChartCard renders a line chart wrapped in a ChartCard.
func LineChartCard(opts ChartCardOptions, spec chart.LineSpec, p design.Palette) myui.Element {
	cs := chart.NewChartSpec(chart.Kind{Type: chart.ChartTypeLine, Line: &spec})
	return ChartCard(opts, &cs, p)
}

// BarChartCard renders a bar chart wrapped in a ChartCard.
func BarChartCard(opts ChartCardOptions, spec chart.BarSpec, p design.Palette) myui.Element {
	cs := chart.NewChartSpec(chart.Kind{Type: chart.ChartTypeBar, Bar: &spec})
	return ChartCard(opts, &cs, p)
}

// ComboChartCard renders a dual-axis bar + line combo chart wrapped in a ChartCard.
func ComboChartCard(opts ChartCardOptions, spec chart.ComboSpec, p design.Palette) myui.Element {
	cs := chart.NewChartSpec(chart.Kind{Type: chart.ChartTypeCombo, Combo: &spec})
	return ChartCard(opts, &cs, p)
}

// ScatterChartCard renders a scatter chart wrapped in a ChartCard.
func ScatterChartCard(opts ChartCardOptions, spec chart.ScatterSpec, p design.Palette) myui.Element {
	cs := chart.NewChartSpec(chart.Kind{Type: chart.ChartTypeScatter, Scatter: &spec})
	return ChartCard(opts, &cs, p)
}

// HeatmapChartCard renders a matrix heatmap chart wrapped in a ChartCard.
func HeatmapChartCard(opts ChartCardOptions, spec chart.HeatmapSpec, p design.Palette) myui.Element {
	cs := chart.NewChartSpec(chart.Kind{Type: chart.ChartTypeHeatmap, Heatmap: &spec})
	return ChartCard(opts, &cs, p)
}

// ContributionsCard renders a GitHub-style 7-row contribution activity heatmap built on kit/chart.HeatmapSpec.
func ContributionsCard(opts ChartCardOptions, weeks int, counts []int, p design.Palette) myui.Element {
	if weeks <= 0 {
		weeks = 12
	}
	if opts.Height <= 0 {
		opts.Height = 160
	}
	xLabels := make([]string, weeks)
	for w := range weeks {
		xLabels[w] = fmt.Sprintf("W%d", w+1)
	}
	yLabels := []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	values := make([][]*float64, 7)
	for row := range 7 {
		values[row] = make([]*float64, weeks)
		for col := range weeks {
			idx := col*7 + row
			v := 0.0
			if idx < len(counts) {
				v = float64(max(0, counts[idx]))
			}
			values[row][col] = new(v)
		}
	}
	hide := false
	radius := 3.0
	gap := 3.0
	spec := chart.HeatmapSpec{
		XLabels:      xLabels,
		YLabels:      yLabels,
		Values:       values,
		ColorScale:   chart.HeatmapScale{Kind: chart.HeatmapScaleSequential},
		ShowValues:   &hide,
		ShowColorBar: &hide,
		CellRadius:   &radius,
		CellGap:      &gap,
	}
	cs := chart.NewChartSpec(chart.Kind{Type: chart.ChartTypeHeatmap, Heatmap: &spec})
	return ChartCard(opts, &cs, p)
}

// BarListCard renders a ranked horizontal bar-list card with inline proportional fills.
func BarListCard(opts ChartCardOptions, items []BarListItem, p design.Palette) myui.Element {
	maxVal := 0.0
	for _, it := range items {
		if it.Value > maxVal {
			maxVal = it.Value
		}
	}
	if maxVal <= 0 {
		maxVal = 1
	}
	return chartCardShell("bar-list-card", opts, p, func() {
		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
			for _, item := range items {
				it := item
				ratio := float32(max(0.0, it.Value) / maxVal)
				if ratio > 1 {
					ratio = 1
				}
				barCol := p.Accent.Alpha(0.18)
				if it.Tone != "" {
					bg, _ := p.TagColors(it.Tone)
					barCol = bg
				}
				valLbl := it.ValueLabel
				if valLbl == "" {
					valLbl = fmt.Sprintf("%.0f", it.Value)
				}
				myui.Row().Style(
					style.Width(style.Percent(100)),
					style.Height(28),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.PaddingX(8),
					style.Gap(8),
					style.Radius(design.DefaultRadii.SM),
				).Draw(func(pt *myui.Painter, r myui.Rect) {
					pt.Fill(r, p.Side, design.DefaultRadii.SM)
					if ratio > 0 {
						pt.Fill(myui.Rect{X: r.X, Y: r.Y, W: r.W * ratio, H: r.H}, barCol, design.DefaultRadii.SM)
					}
				}).Children(func() {
					design.Text(it.Label, design.RoleMuted, p, style.TextColor(p.Ink), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					design.Text(valLbl, design.RoleMuted, p, style.NoShrink(true), style.FontFeatures("tnum"), style.SingleLine(true))
				})
			}
		})
	})
}

// ActivityRingsCard renders concentric vector progress rings alongside a tabular legend.
func ActivityRingsCard(opts ChartCardOptions, rings []ActivityRingItem, p design.Palette) myui.Element {
	ringSize := opts.Height
	if ringSize <= 0 {
		ringSize = 132
	}
	paletteFallback := [4]style.Color{p.Accent, p.Water, p.Wheat, p.Berry}
	return chartCardShell("activity-rings-card", opts, p, func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Gap(16), style.Align(style.Center), style.Wrap(true)).Children(func() {
			myui.Box().Style(style.Width(ringSize), style.Height(ringSize), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
				cx := r.X + r.W*0.5
				cy := r.Y + r.H*0.5
				maxR := min(r.W, r.H)*0.5 - 8
				strokeW := float32(8)
				ringGap := float32(4)
				for idx, ring := range rings {
					rad := maxR - float32(idx)*(strokeW+ringGap)
					if rad < 10 {
						break
					}
					col := ring.Color
					if col.A == 0 {
						col = paletteFallback[idx%len(paletteFallback)]
					}
					var track myui.Path
					track.Circle(cx, cy, rad)
					pt.StrokePath(&track, strokeW, col.Alpha(0.18))

					ratio := ring.Ratio
					if ratio < 0 {
						ratio = 0
					} else if ratio > 1 {
						ratio = 1
					}
					if ratio > 0 {
						const steps = 36
						var arc myui.Path
						start := -math.Pi / 2
						sweep := float64(ratio) * 2 * math.Pi
						for s := 0; s <= steps; s++ {
							a := start + sweep*float64(s)/float64(steps)
							px := cx + rad*float32(math.Cos(a))
							py := cy + rad*float32(math.Sin(a))
							if s == 0 {
								arc.MoveTo(px, py)
							} else {
								arc.LineTo(px, py)
							}
						}
						pt.StrokePath(&arc, strokeW, col)
					}
				}
			})

			myui.Column().Style(style.Grow(1), style.MinWidth(120), style.Gap(8)).Children(func() {
				for idx, ring := range rings {
					col := ring.Color
					if col.A == 0 {
						col = paletteFallback[idx%len(paletteFallback)]
					}
					valLbl := ring.ValueLabel
					if valLbl == "" {
						valLbl = fmt.Sprintf("%d%%", int(ring.Ratio*100+0.5))
					}
					myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
						myui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0)).Children(func() {
							design.StatusDot(8, col)
							design.Text(ring.Label, design.RoleMuted, p, style.TextColor(p.Ink), style.SingleLine(true))
						})
						design.Text(valLbl, design.RoleMuted, p, style.NoShrink(true), style.FontFeatures("tnum"), style.SingleLine(true))
					})
				}
			})
		})
	})
}
