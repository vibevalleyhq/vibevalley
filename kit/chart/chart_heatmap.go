package chart

import (
	"fmt"
	"math"
)

type heatmapCellLabel struct {
	lx  float64
	ly  float64
	txt string
	ink string
}

func renderHeatmap(spec *ChartSpec, hm *HeatmapSpec, ctx drawCtx, sink drawSink) ChartHitMap {
	chrome := computeChromeLayout(spec, ctx, nil, resolvedLegendNone)
	chrome.drawHeader(sink, ctx.tokens)

	obsMin := math.Inf(1)
	obsMax := math.Inf(-1)
	for _, row := range hm.Values {
		for _, cell := range row {
			if cell == nil {
				continue
			}
			if *cell < obsMin {
				obsMin = *cell
			}
			if *cell > obsMax {
				obsMax = *cell
			}
		}
	}
	minV := obsMin
	if hm.Min != nil {
		minV = *hm.Min
	}
	maxV := obsMax
	if hm.Max != nil {
		maxV = *hm.Max
	}
	showColorBar := true
	if hm.ShowColorBar != nil {
		showColorBar = *hm.ShowColorBar
	}

	maxRowCap := clampFloat(chrome.content.Width*0.28, 56.0, 150.0)
	rowLabelW := 24.0
	for _, l := range hm.YLabels {
		w := ctx.measurer.Measure(l, tickFont, false).Width
		if w > rowLabelW {
			rowLabelW = w
		}
	}
	if rowLabelW > maxRowCap {
		rowLabelW = maxRowCap
	}

	yTitleW := 0.0
	if spec.YAxis.Label != nil && *spec.YAxis.Label != "" {
		yTitleW = axisTitleFont * 1.6
	}
	leftMargin := rowLabelW + 10.0 + yTitleW
	const rightMargin = 10.0
	gridW := math.Max(chrome.content.Width-leftMargin-rightMargin, 60.0)

	xPlan := ComputeCategoryXPlan(hm.XLabels, gridW, ctx.measurer)
	xTitleH := 0.0
	if spec.XAxis.Label != nil && *spec.XAxis.Label != "" {
		xTitleH = axisTitleFont * 1.6
	}
	barH := 0.0
	if showColorBar {
		barH = 32.0
	}
	bottomMargin := xPlan.LabelHeight + 8.0 + xTitleH + barH
	gridH := math.Max(chrome.content.Height-bottomMargin-4.0, 48.0)

	grid := Rect{
		X:      chrome.content.X + leftMargin,
		Y:      chrome.content.Y + 4.0,
		Width:  gridW,
		Height: gridH,
	}

	rows := len(hm.YLabels)
	cols := len(hm.XLabels)
	cellW := grid.Width / float64(cols)
	cellH := grid.Height / float64(rows)
	rawGap := 2.0
	if hm.CellGap != nil {
		rawGap = *hm.CellGap
	}
	gap := math.Min(math.Min(rawGap, cellW*0.25), cellH*0.25)
	radius := 2.0
	if hm.CellRadius != nil {
		radius = *hm.CellRadius
	}
	showValues := cellW >= 28.0 && cellH >= 18.0
	if hm.ShowValues != nil {
		showValues = *hm.ShowValues
	}

	ramp := resolveHeatmapRamp(hm.ColorScale, ctx.tokens)
	isDiverging := hm.ColorScale.effectiveKind() == HeatmapScaleDiverging ||
		(hm.ColorScale.effectiveKind() == HeatmapScaleCustom && hm.ColorScale.Mid != nil)
	defaultMid := (minV + maxV) * 0.5
	if minV < 0.0 && maxV > 0.0 {
		defaultMid = 0.0
	}
	midpoint := defaultMid
	if hm.Midpoint != nil {
		midpoint = *hm.Midpoint
	}

	hitMap := NewChartHitMap(ctx.width, ctx.height)
	hitMap.SetPlot(grid)
	hitMap.Categories = append([]string(nil), hm.XLabels...)

	sink.openGroup("series")
	var cellLabels []heatmapCellLabel
	for rIdx, row := range hm.Values {
		for cIdx, valOpt := range row {
			x := grid.X + float64(cIdx)*cellW + gap*0.5
			y := grid.Y + float64(rIdx)*cellH + gap*0.5
			w := math.Max(cellW-gap, 1.0)
			h := math.Max(cellH-gap, 1.0)

			if valOpt != nil {
				v := *valOpt
				t := normalizeHeatmap(v, minV, maxV, isDiverging, midpoint)
				rgb := InterpolateRamp(ramp, t)
				hex := rgb.ToHex()
				sink.rect(x, y, w, h, radius, true, paintFill(hex))

				txt := FormatValue(v, hm.ValueFormat, spec.YAxis.CurrencySymbol, spec.YAxis.Decimals)
				xLbl := ""
				if cIdx < len(hm.XLabels) {
					xLbl = hm.XLabels[cIdx]
				}
				yLbl := ""
				if rIdx < len(hm.YLabels) {
					yLbl = hm.YLabels[rIdx]
				}
				cat := yLbl
				if xLbl != "" {
					cat = fmt.Sprintf("%s · %s", xLbl, yLbl)
				}
				nr := hitMap.NormRect(x, y, w, h)
				hitMap.Points = append(hitMap.Points, ChartPointHit{
					SeriesIndex:    rIdx,
					SeriesName:     yLbl,
					Category:       cat,
					Color:          hex,
					Value:          v,
					FormattedValue: txt,
					XNorm:          hitMap.NormX(x + w*0.5),
					YNorm:          hitMap.NormY(y + h*0.5),
					RectNorm:       &nr,
				})

				if showValues {
					tw := ctx.measurer.Measure(txt, dataLabelFont, false).Width
					if tw <= w-4.0 && dataLabelFont <= h-2.0 {
						ink := rgb.ContrastInk("#1c1917", "#fcfcfb")
						cellLabels = append(cellLabels, heatmapCellLabel{
							lx:  x + w*0.5,
							ly:  y + h*0.5,
							txt: txt,
							ink: ink,
						})
					}
				}
			} else {
				sink.rect(x, y, w, h, radius, true, paintFill(ctx.tokens.surface).withStroke(ctx.tokens.border, 0.6))
			}
		}
	}
	sink.closeGroup()

	if len(cellLabels) > 0 {
		sink.openGroup("data-labels")
		for _, cl := range cellLabels {
			sink.text(cl.lx, cl.ly, cl.txt, newTextStyle(cl.ink, dataLabelFont).withAnchor(textAnchorMiddle).withBaseline(baselineCentral))
		}
		sink.closeGroup()
	}

	sink.openGroup("y-axis")
	for rIdx, lbl := range hm.YLabels {
		cy := grid.Y + (float64(rIdx)+0.5)*cellH
		text := TruncateText(lbl, maxRowCap, tickFont, false, ctx.measurer)
		sink.text(grid.X-7.0, cy, text, newTextStyle(ctx.tokens.textFaint, tickFont).withAnchor(textAnchorEnd).withBaseline(baselineCentral))
	}
	if spec.YAxis.Label != nil && *spec.YAxis.Label != "" {
		sink.text(
			chrome.content.X+axisTitleFont*0.65,
			grid.CenterY(),
			*spec.YAxis.Label,
			newTextStyle(ctx.tokens.textMuted, axisTitleFont).withAnchor(textAnchorMiddle).withBaseline(baselineCentral).withRotate(-90.0),
		)
	}
	sink.closeGroup()

	sink.openGroup("x-axis")
	for cIdx, lbl := range hm.XLabels {
		if cIdx%xPlan.Stride != 0 && cIdx != cols-1 {
			continue
		}
		cx := grid.X + (float64(cIdx)+0.5)*cellW
		text := TruncateText(lbl, xPlan.MaxLabelPx, tickFont, false, ctx.measurer)
		if xPlan.RotationDeg != nil {
			sink.text(
				cx+2.0,
				grid.Bottom()+8.0,
				text,
				newTextStyle(ctx.tokens.textFaint, tickFont).withAnchor(textAnchorEnd).withBaseline(baselineHanging).withRotate(*xPlan.RotationDeg),
			)
		} else {
			sink.text(
				cx,
				grid.Bottom()+6.0,
				text,
				newTextStyle(ctx.tokens.textFaint, tickFont).withAnchor(textAnchorMiddle).withBaseline(baselineHanging),
			)
		}
	}
	if spec.XAxis.Label != nil && *spec.XAxis.Label != "" {
		sink.text(
			grid.CenterX(),
			grid.Bottom()+xPlan.LabelHeight+16.0,
			*spec.XAxis.Label,
			newTextStyle(ctx.tokens.textMuted, axisTitleFont).withAnchor(textAnchorMiddle),
		)
	}
	sink.closeGroup()

	// Segmented color bar avoids <defs> ID collisions when multiple SVGs share a page.
	if showColorBar {
		cbW := clampFloat(grid.Width*0.55, 120.0, 260.0)
		cbX := grid.CenterX() - cbW*0.5
		cbY := chrome.content.Bottom() - 22.0
		const cbH = 9.0
		const steps = 28
		stepW := cbW / float64(steps)

		sink.openGroup("color-bar")
		for i := 0; i < steps; i++ {
			t := float64(i) / float64(steps-1)
			hex := InterpolateRamp(ramp, t).ToHex()
			sink.rect(cbX+float64(i)*stepW, cbY, stepW+0.4, cbH, 0, false, paintFill(hex))
		}
		sink.rect(cbX, cbY, cbW, cbH, 2.0, true, paintStroke(ctx.tokens.border, 0.8))

		minLbl := FormatValue(minV, hm.ValueFormat, spec.YAxis.CurrencySymbol, spec.YAxis.Decimals)
		maxLbl := FormatValue(maxV, hm.ValueFormat, spec.YAxis.CurrencySymbol, spec.YAxis.Decimals)
		sink.text(cbX, cbY+cbH+4.0, minLbl, newTextStyle(ctx.tokens.textFaint, dataLabelFont).withBaseline(baselineHanging))
		if isDiverging {
			midLbl := FormatValue(midpoint, hm.ValueFormat, spec.YAxis.CurrencySymbol, spec.YAxis.Decimals)
			sink.text(
				cbX+cbW*0.5,
				cbY+cbH+4.0,
				midLbl,
				newTextStyle(ctx.tokens.textFaint, dataLabelFont).withAnchor(textAnchorMiddle).withBaseline(baselineHanging),
			)
		}
		sink.text(
			cbX+cbW,
			cbY+cbH+4.0,
			maxLbl,
			newTextStyle(ctx.tokens.textFaint, dataLabelFont).withAnchor(textAnchorEnd).withBaseline(baselineHanging),
		)
		sink.closeGroup()
	}

	return hitMap
}

func resolveHeatmapRamp(scale HeatmapScale, tokens *paintTokens) []RGB {
	switch scale.effectiveKind() {
	case HeatmapScaleDiverging:
		stops := tokens.palette.DivergingStops()
		return stops[:]
	case HeatmapScaleCustom:
		lo, okLo := ParseRGB(scale.Low)
		if !okLo {
			lo = NewRGB(0xf6, 0xf5, 0xf3)
		}
		hi, okHi := ParseRGB(scale.High)
		if !okHi {
			hi = NewRGB(0x4d, 0x7a, 0x2a)
		}
		if scale.Mid != nil {
			if m, okM := ParseRGB(*scale.Mid); okM {
				return []RGB{lo, m, hi}
			}
		}
		return []RGB{lo, hi}
	default:
		stops := tokens.palette.SequentialStops()
		return stops[:]
	}
}

func normalizeHeatmap(v, minV, maxV float64, diverging bool, midpoint float64) float64 {
	if math.Abs(maxV-minV) < 1e-12 {
		return 0.5
	}
	if diverging {
		if v <= midpoint {
			span := math.Max(midpoint-minV, 1e-12)
			return clampFloat((v-minV)/span, 0.0, 1.0) * 0.5
		}
		span := math.Max(maxV-midpoint, 1e-12)
		return 0.5 + clampFloat((v-midpoint)/span, 0.0, 1.0)*0.5
	}
	return clampFloat((v-minV)/(maxV-minV), 0.0, 1.0)
}
