// Package charts provides pure R2 BoardUI-aligned chart and KPI cards
// built on kit/chart, gui/widgets.ChartHost, and gui/design.
package charts

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/kit/chart"
)

// StatCardItem describes one KPI metric card in StatCards.
type StatCardItem struct {
	Label string
	Value string
	Delta string
	Tone  design.TagTone
	Icon  string
}

// ChartCardOptions configures the shared header, KPI readout, range switcher, and height of a chart card.
type ChartCardOptions struct {
	Title       string
	Subtitle    string
	Value       string
	Delta       string
	DeltaTone   design.TagTone
	Height      float32
	Ranges      []string
	ActiveRange string
	OnRange     func(string)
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
					myui.Text(it.Label).Style(
						style.Grow(1),
						style.MinWidth(0),
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(design.DefaultTypography.SizeXS.Size),
						style.FontWeight(design.FontWeightMedium),
						style.TextColor(p.Muted),
						style.SingleLine(true),
					)
					if it.Icon != "" {
						design.Icon(it.Icon, design.IconSizeSM, p.Faint)
					}
				})
				myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					myui.Text(it.Value).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(design.DefaultTypography.SizeXL.Size),
						style.LineHeight(design.DefaultTypography.SizeXL.LineHeight),
						style.FontWeight(design.FontWeightSemibold),
						style.FontFeatures("tnum"),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
					if it.Delta != "" {
						tone := it.Tone
						if tone == "" {
							tone = design.TagToneOk
						}
						design.Chip(it.Delta, design.ChipOptions{Tone: tone, Soft: true}, p)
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
						myui.Text(opts.Title).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(design.DefaultTypography.SizeBase.Size),
							style.LineHeight(design.DefaultTypography.SizeBase.LineHeight),
							style.FontWeight(design.FontWeightSemibold),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
					}
					if opts.Subtitle != "" {
						myui.Text(opts.Subtitle).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(design.DefaultTypography.SizeXS.Size),
							style.LineHeight(design.DefaultTypography.SizeXS.LineHeight),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
					}
					if opts.Value != "" {
						myui.Row().Style(style.PaddingTop(4), style.Gap(8), style.Align(style.Center)).Children(func() {
							myui.Text(opts.Value).Style(
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(design.DefaultTypography.SizeXL.Size),
								style.LineHeight(design.DefaultTypography.SizeXL.LineHeight),
								style.FontWeight(design.FontWeightSemibold),
								style.FontFeatures("tnum"),
								style.TextColor(p.Ink),
								style.SingleLine(true),
							)
							if opts.Delta != "" {
								tone := opts.DeltaTone
								if tone == "" {
									tone = design.TagToneOk
								}
								design.Chip(opts.Delta, design.ChipOptions{Tone: tone, Soft: true}, p)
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
					design.SegmentedControl(segOpts, active, opts.OnRange, p)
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

// ChartCard renders a generic BoardUI chart card hosting a compiled kit/chart.ChartSpec
// on gui/widgets.ChartHost.
func ChartCard(opts ChartCardOptions, spec *chart.ChartSpec, p design.Palette) myui.Element {
	h := opts.Height
	if h <= 0 {
		h = 220
	}
	var compiled *chart.Scene
	if spec != nil {
		ro := renderOptionsForPalette(p)
		if sc, err := chart.CompileScene(spec, &ro); err == nil {
			compiled = sc
		}
	}
	return chartCardShell("chart-card", opts, p, func() {
		myui.Box().Style(style.Width(style.Percent(100)), style.Height(h)).Children(func() {
			widgets.ChartHost(p, func(pt *myui.Painter, viewport myui.Rect, _ widgets.CameraState) {
				if compiled == nil {
					return
				}
				chart.PaintScene(pt, compiled, &chart.PainterOptions{
					Viewport: viewport,
					Fit:      true,
					Clip:     true,
				})
			}, nil)
		})
	})
}

// AreaChartCard renders an area chart wrapped in a BoardUI ChartCard.
func AreaChartCard(opts ChartCardOptions, spec chart.AreaSpec, p design.Palette) myui.Element {
	cs := chart.NewChartSpec(chart.ChartKind{Type: chart.ChartTypeArea, Area: &spec})
	return ChartCard(opts, &cs, p)
}

// LineChartCard renders a line chart wrapped in a BoardUI ChartCard.
func LineChartCard(opts ChartCardOptions, spec chart.LineSpec, p design.Palette) myui.Element {
	cs := chart.NewChartSpec(chart.ChartKind{Type: chart.ChartTypeLine, Line: &spec})
	return ChartCard(opts, &cs, p)
}

// BarChartCard renders a bar chart wrapped in a BoardUI ChartCard.
func BarChartCard(opts ChartCardOptions, spec chart.BarSpec, p design.Palette) myui.Element {
	cs := chart.NewChartSpec(chart.ChartKind{Type: chart.ChartTypeBar, Bar: &spec})
	return ChartCard(opts, &cs, p)
}

// ComboChartCard renders a dual-axis bar + line combo chart wrapped in a BoardUI ChartCard.
func ComboChartCard(opts ChartCardOptions, spec chart.ComboSpec, p design.Palette) myui.Element {
	cs := chart.NewChartSpec(chart.ChartKind{Type: chart.ChartTypeCombo, Combo: &spec})
	return ChartCard(opts, &cs, p)
}

// ScatterChartCard renders a scatter chart wrapped in a BoardUI ChartCard.
func ScatterChartCard(opts ChartCardOptions, spec chart.ScatterSpec, p design.Palette) myui.Element {
	cs := chart.NewChartSpec(chart.ChartKind{Type: chart.ChartTypeScatter, Scatter: &spec})
	return ChartCard(opts, &cs, p)
}

// HeatmapChartCard renders a matrix heatmap chart wrapped in a BoardUI ChartCard.
func HeatmapChartCard(opts ChartCardOptions, spec chart.HeatmapSpec, p design.Palette) myui.Element {
	cs := chart.NewChartSpec(chart.ChartKind{Type: chart.ChartTypeHeatmap, Heatmap: &spec})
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
	cs := chart.NewChartSpec(chart.ChartKind{Type: chart.ChartTypeHeatmap, Heatmap: &spec})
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
					myui.Text(it.Label).Style(
						style.Grow(1),
						style.MinWidth(0),
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(design.DefaultTypography.SizeXS.Size),
						style.FontWeight(design.FontWeightMedium),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
					myui.Text(valLbl).Style(
						style.NoShrink(true),
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(design.DefaultTypography.SizeXS.Size),
						style.FontWeight(design.FontWeightMedium),
						style.FontFeatures("tnum"),
						style.TextColor(p.Muted),
						style.SingleLine(true),
					)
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
							myui.Text(ring.Label).Style(
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(design.DefaultTypography.SizeXS.Size),
								style.FontWeight(design.FontWeightMedium),
								style.TextColor(p.Ink),
								style.SingleLine(true),
							)
						})
						myui.Text(valLbl).Style(
							style.NoShrink(true),
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(design.DefaultTypography.SizeXS.Size),
							style.FontFeatures("tnum"),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
					})
				}
			})
		})
	})
}
