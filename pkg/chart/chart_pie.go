package chart

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
)

type pieGeometry struct {
	cx     float64
	cy     float64
	outerR float64
	innerR float64
	bounds Rect
}

type sliceGeom struct {
	idx   int
	label string
	value float64
	frac  float64
	start float64
	end   float64
	mid   float64
	sweep float64
	color string
}

type calloutItem struct {
	mid     float64
	anchorX float64
	anchorY float64
	elbowX  float64
	targetY float64
	text    string
	color   string
}

func renderPie(spec *ChartSpec, pie *PieSpec, isDonut bool, ctx drawCtx, sink drawSink) ChartHitMap {
	colors := make([]string, len(pie.Slices))
	legendItems := make([]legendItem, len(pie.Slices))
	for i, s := range pie.Slices {
		colors[i] = ctx.tokens.seriesColor(i, s.Color, spec.Palette)
		legendItems[i] = legendItem{
			label:  s.Label,
			color:  colors[i],
			swatch: swatchCircle,
			dashed: false,
		}
	}

	chrome := computeChromeLayout(spec, ctx, legendItems, resolvedLegendRight)
	chrome.drawHeader(sink, ctx.tokens)

	showLabels := true
	if pie.ShowLabels != nil {
		showLabels = *pie.ShowLabels
	}
	labelFormat := pie.LabelFormat.effective()
	if labelFormat == PieLabelAuto {
		if chrome.legendPos == resolvedLegendNone {
			labelFormat = PieLabelLabelAndPercent
		} else {
			labelFormat = PieLabelPercent
		}
	}

	sideRoom := 8.0
	if showLabels {
		switch labelFormat {
		case PieLabelLabelAndPercent, PieLabelLabelAndValue:
			sideRoom = clampFloat(chrome.content.Width*0.24, 64.0, 125.0)
		default:
			sideRoom = clampFloat(chrome.content.Width*0.14, 36.0, 68.0)
		}
	}
	vertRoom := 8.0
	if showLabels {
		vertRoom = 22.0
	}

	availW := math.Max(chrome.content.Width-sideRoom*2.0, 40.0)
	availH := math.Max(chrome.content.Height-vertRoom*2.0, 40.0)
	outerR := math.Max(math.Min(availW, availH)*0.5, 18.0)
	innerRatio := 0.0
	if isDonut {
		innerRatio = 0.56
	}
	if pie.InnerRadiusRatio != nil {
		innerRatio = *pie.InnerRadiusRatio
	}
	innerR := outerR * innerRatio

	geom := pieGeometry{
		cx:     chrome.content.CenterX(),
		cy:     chrome.content.CenterY(),
		outerR: outerR,
		innerR: innerR,
		bounds: chrome.content,
	}

	total := 0.0
	nonZeroCount := 0
	for _, s := range pie.Slices {
		total += s.Value
		if s.Value > 0.0 {
			nonZeroCount++
		}
	}

	const fracPi2 = math.Pi / 2.0
	const tau = 2.0 * math.Pi

	sliceGeoms := make([]sliceGeom, 0, len(pie.Slices))
	angle := -fracPi2
	for idx, slice := range pie.Slices {
		frac := 0.0
		if total > 0.0 {
			frac = slice.Value / total
		}
		sweep := frac * tau
		start := angle
		end := angle + sweep
		angle = end
		if slice.Value <= 0.0 {
			continue
		}
		sliceGeoms = append(sliceGeoms, sliceGeom{
			idx:   idx,
			label: slice.Label,
			value: slice.Value,
			frac:  frac,
			start: start,
			end:   end,
			mid:   (start + end) * 0.5,
			sweep: sweep,
			color: colors[idx],
		})
	}

	sink.openGroup("series")
	strokeW := 0.0
	if nonZeroCount > 1 {
		strokeW = 1.5
	}
	for _, sg := range sliceGeoms {
		sink.openGroupWithName("pie-slice", sg.label)
		if sg.sweep >= tau-1e-5 {
			sink.circle(geom.cx, geom.cy, geom.outerR, paintFill(sg.color))
			if geom.innerR > 0.1 {
				sink.circle(geom.cx, geom.cy, geom.innerR, paintFill(ctx.tokens.background))
			}
		} else {
			d := annularSectorPath(geom.cx, geom.cy, geom.outerR, geom.innerR, sg.start, sg.end)
			paint := paintFill(sg.color)
			if strokeW > 0.0 {
				paint = paint.withStroke(ctx.tokens.background, strokeW)
			}
			sink.path(d, paint)
		}
		sink.closeGroup()
	}
	sink.closeGroup()

	if geom.innerR >= 22.0 && (pie.CenterLabel != nil || pie.CenterSublabel != nil) {
		sink.openGroup("donut-center")
		maxCenterW := geom.innerR * 1.72
		switch {
		case pie.CenterLabel != nil && pie.CenterSublabel != nil:
			mainT := TruncateText(*pie.CenterLabel, maxCenterW, 16.0, true, ctx.measurer)
			subT := TruncateText(*pie.CenterSublabel, maxCenterW, 10.5, false, ctx.measurer)
			sink.text(geom.cx, geom.cy-7.0, mainT, newTextStyle(ctx.tokens.text, 16.0).withBold(true).withAnchor(textAnchorMiddle).withBaseline(baselineCentral))
			sink.text(geom.cx, geom.cy+11.0, subT, newTextStyle(ctx.tokens.textMuted, 10.5).withAnchor(textAnchorMiddle).withBaseline(baselineCentral))
		case pie.CenterLabel != nil:
			mainT := TruncateText(*pie.CenterLabel, maxCenterW, 16.0, true, ctx.measurer)
			sink.text(geom.cx, geom.cy, mainT, newTextStyle(ctx.tokens.text, 16.0).withBold(true).withAnchor(textAnchorMiddle).withBaseline(baselineCentral))
		case pie.CenterSublabel != nil:
			subT := TruncateText(*pie.CenterSublabel, maxCenterW, 11.0, false, ctx.measurer)
			sink.text(geom.cx, geom.cy, subT, newTextStyle(ctx.tokens.textMuted, 11.0).withAnchor(textAnchorMiddle).withBaseline(baselineCentral))
		}
		sink.closeGroup()
	}

	if showLabels {
		drawPieLabels(sink, sliceGeoms, pie, spec, labelFormat, &geom, ctx)
	}

	chrome.drawLegend(sink, ctx.tokens)

	hitMap := NewChartHitMap(ctx.width, ctx.height)
	hitMap.SetPlot(geom.bounds)
	minDim := math.Max(math.Min(ctx.width, ctx.height), 1.0)
	midR := geom.outerR * 0.58
	if geom.innerR > 0.0 {
		midR = (geom.outerR + geom.innerR) * 0.5
	}
	for _, sg := range sliceGeoms {
		hitMap.Categories = append(hitMap.Categories, sg.label)
		hitMap.PushSeries(sg.idx, sg.label, sg.color)
		valStr := FormatValue(sg.value, spec.YAxis.Format, spec.YAxis.CurrencySymbol, spec.YAxis.Decimals)
		pctStr := FormatValue(sg.frac, FormatPercent, nil, nil)
		anchorX := geom.cx + midR*math.Cos(sg.mid)
		anchorY := geom.cy + midR*math.Sin(sg.mid)
		hitMap.Points = append(hitMap.Points, ChartPointHit{
			SeriesIndex:    sg.idx,
			SeriesName:     sg.label,
			Category:       sg.label,
			Color:          sg.color,
			Value:          sg.value,
			FormattedValue: fmt.Sprintf("%s (%s)", valStr, pctStr),
			XNorm:          hitMap.NormX(anchorX),
			YNorm:          hitMap.NormY(anchorY),
			PieSector: &PieSectorGeometry{
				CXNorm:     hitMap.NormX(geom.cx),
				CYNorm:     hitMap.NormY(geom.cy),
				InnerRNorm: geom.innerR / minDim,
				OuterRNorm: geom.outerR / minDim,
				StartRad:   sg.start,
				EndRad:     sg.end,
				Percent:    sg.frac * 100.0,
			},
		})
	}
	return hitMap
}

func drawPieLabels(sink drawSink, slices []sliceGeom, pie *PieSpec, spec *ChartSpec, format PieLabelFormat, geom *pieGeometry, ctx drawCtx) {
	var leftCallouts []calloutItem
	var rightCallouts []calloutItem
	ringThickness := geom.outerR - geom.innerR
	midR := geom.outerR * 0.62
	if geom.innerR > 0.0 {
		midR = (geom.outerR + geom.innerR) * 0.5
	}

	const fracPi2 = math.Pi / 2.0
	const tau = 2.0 * math.Pi

	sink.openGroup("data-labels")

	for _, sg := range slices {
		text := formatSliceLabel(&sg, format, spec)
		metrics := ctx.measurer.Measure(text, dataLabelFont, true)

		chordW := 2.0 * midR * math.Sin(math.Min(sg.sweep*0.5, fracPi2))
		fitsInside := (format == PieLabelPercent || format == PieLabelValue) &&
			sg.sweep >= 0.38 &&
			ringThickness >= 24.0 &&
			metrics.Width+8.0 <= chordW &&
			metrics.Width+6.0 <= ringThickness*1.35

		if fitsInside {
			lx, ly := geom.cx+midR*math.Cos(sg.mid), geom.cy+midR*math.Sin(sg.mid)
			if sg.sweep >= tau-1e-5 && geom.innerR <= 0.1 {
				lx, ly = geom.cx, geom.cy
			}
			rgb := ctx.tokens.concreteSeriesRGB(sg.idx, pie.Slices[sg.idx].Color, spec.Palette)
			ink := rgb.ContrastInk("#1c1917", "#fcfcfb")
			sink.text(lx, ly, text, newTextStyle(ink, dataLabelFont).withBold(true).withAnchor(textAnchorMiddle).withBaseline(baselineCentral))
		} else {
			cosA := math.Cos(sg.mid)
			sinA := math.Sin(sg.mid)
			elbowR := geom.outerR + 12.0
			item := calloutItem{
				mid:     sg.mid,
				anchorX: geom.cx + geom.outerR*cosA,
				anchorY: geom.cy + geom.outerR*sinA,
				elbowX:  geom.cx + elbowR*cosA,
				targetY: geom.cy + elbowR*sinA,
				text:    text,
				color:   sg.color,
			}
			if cosA >= 0.0 {
				rightCallouts = append(rightCallouts, item)
			} else {
				leftCallouts = append(leftCallouts, item)
			}
		}
	}

	minGap := dataLabelFont * 1.45
	minY := geom.bounds.Y + 8.0
	maxY := math.Max(geom.bounds.Bottom()-8.0, minY+minGap)

	spreadCallouts(rightCallouts, minY, maxY, minGap)
	spreadCallouts(leftCallouts, minY, maxY, minGap)

	rightX := math.Min(geom.cx+geom.outerR+22.0, geom.bounds.Right()-24.0)
	leftX := math.Max(geom.cx-geom.outerR-22.0, geom.bounds.X+24.0)

	for _, item := range rightCallouts {
		maxW := math.Max(geom.bounds.Right()-rightX-4.0, 24.0)
		label := TruncateText(item.text, maxW, dataLabelFont, false, ctx.measurer)
		elbowX := math.Min(item.elbowX, rightX-4.0)
		d := fmt.Sprintf("M%s %sL%s %sL%s %s",
			fmtNum(item.anchorX), fmtNum(item.anchorY),
			fmtNum(elbowX), fmtNum(item.targetY),
			fmtNum(rightX-3.0), fmtNum(item.targetY),
		)
		sink.path(d, paintStroke(item.color, 1.0).withStrokeOpacity(0.75).withRoundCaps())
		sink.text(rightX, item.targetY, label, newTextStyle(ctx.tokens.textMuted, dataLabelFont).withBaseline(baselineCentral))
	}

	for _, item := range leftCallouts {
		maxW := math.Max(leftX-geom.bounds.X-4.0, 24.0)
		label := TruncateText(item.text, maxW, dataLabelFont, false, ctx.measurer)
		elbowX := math.Max(item.elbowX, leftX+4.0)
		d := fmt.Sprintf("M%s %sL%s %sL%s %s",
			fmtNum(item.anchorX), fmtNum(item.anchorY),
			fmtNum(elbowX), fmtNum(item.targetY),
			fmtNum(leftX+3.0), fmtNum(item.targetY),
		)
		sink.path(d, paintStroke(item.color, 1.0).withStrokeOpacity(0.75).withRoundCaps())
		sink.text(leftX, item.targetY, label, newTextStyle(ctx.tokens.textMuted, dataLabelFont).withAnchor(textAnchorEnd).withBaseline(baselineCentral))
	}

	sink.closeGroup()
}

// spreadCallouts performs two-pass vertical relaxation so thin-slice callout labels never collide.
func spreadCallouts(items []calloutItem, minY, maxY, minGap float64) {
	if len(items) == 0 {
		return
	}
	slices.SortFunc(items, func(a, b calloutItem) int {
		return cmp.Or(cmp.Compare(a.targetY, b.targetY), cmp.Compare(a.mid, b.mid))
	})

	items[0].targetY = clampFloat(items[0].targetY, minY, maxY)
	for i := 1; i < len(items); i++ {
		needed := items[i-1].targetY + minGap
		if items[i].targetY < needed {
			items[i].targetY = needed
		}
	}

	last := len(items) - 1
	if items[last].targetY > maxY {
		items[last].targetY = maxY
		for i := last - 1; i >= 0; i-- {
			ceiling := items[i+1].targetY - minGap
			if items[i].targetY > ceiling {
				items[i].targetY = ceiling
			}
		}
	}

	for i := range items {
		items[i].targetY = clampFloat(items[i].targetY, minY, maxY)
	}
}

func formatSliceLabel(sg *sliceGeom, format PieLabelFormat, spec *ChartSpec) string {
	pct := FormatValue(sg.frac, FormatPercent, nil, nil)
	val := FormatValue(sg.value, spec.YAxis.Format, spec.YAxis.CurrencySymbol, spec.YAxis.Decimals)
	switch format {
	case PieLabelValue:
		return val
	case PieLabelLabelAndPercent:
		return fmt.Sprintf("%s (%s)", sg.label, pct)
	case PieLabelLabelAndValue:
		return fmt.Sprintf("%s (%s)", sg.label, val)
	default:
		return pct
	}
}

func annularSectorPath(cx, cy, outerR, innerR, start, end float64) string {
	largeArc := 0
	if math.Abs(end-start) > math.Pi {
		largeArc = 1
	}
	ox0 := cx + outerR*math.Cos(start)
	oy0 := cy + outerR*math.Sin(start)
	ox1 := cx + outerR*math.Cos(end)
	oy1 := cy + outerR*math.Sin(end)

	if innerR <= 0.1 {
		return fmt.Sprintf("M%s %sL%s %sA%s %s 0 %d 1 %s %sZ",
			fmtNum(cx), fmtNum(cy),
			fmtNum(ox0), fmtNum(oy0),
			fmtNum(outerR), fmtNum(outerR), largeArc,
			fmtNum(ox1), fmtNum(oy1),
		)
	}
	ix0 := cx + innerR*math.Cos(start)
	iy0 := cy + innerR*math.Sin(start)
	ix1 := cx + innerR*math.Cos(end)
	iy1 := cy + innerR*math.Sin(end)
	return fmt.Sprintf("M%s %sA%s %s 0 %d 1 %s %sL%s %sA%s %s 0 %d 0 %s %sZ",
		fmtNum(ox0), fmtNum(oy0),
		fmtNum(outerR), fmtNum(outerR), largeArc,
		fmtNum(ox1), fmtNum(oy1),
		fmtNum(ix1), fmtNum(iy1),
		fmtNum(innerR), fmtNum(innerR), largeArc,
		fmtNum(ix0), fmtNum(iy0),
	)
}

func renderScatter(spec *ChartSpec, scatter *ScatterSpec, isBubble bool, ctx drawCtx, sink drawSink) ChartHitMap {
	colors := make([]string, len(scatter.Series))
	legendItems := make([]legendItem, len(scatter.Series))
	for i, s := range scatter.Series {
		colors[i] = ctx.tokens.seriesColor(i, s.Color, spec.Palette)
		legendItems[i] = legendItem{
			label:  s.Name,
			color:  colors[i],
			swatch: swatchCircle,
			dashed: false,
		}
	}

	defaultLegend := resolvedLegendNone
	if len(scatter.Series) > 1 {
		defaultLegend = resolvedLegendTop
	}

	chrome := computeChromeLayout(spec, ctx, legendItems, defaultLegend)
	chrome.drawHeader(sink, ctx.tokens)

	minX, maxX := math.Inf(1), math.Inf(-1)
	minY, maxY := math.Inf(1), math.Inf(-1)
	minSize, maxSize := math.Inf(1), math.Inf(-1)

	for _, s := range scatter.Series {
		for _, pt := range s.Points {
			if pt.X < minX {
				minX = pt.X
			}
			if pt.X > maxX {
				maxX = pt.X
			}
			if pt.Y < minY {
				minY = pt.Y
			}
			if pt.Y > maxY {
				maxY = pt.Y
			}
			if pt.Size != nil {
				if *pt.Size < minSize {
					minSize = *pt.Size
				}
				if *pt.Size > maxSize {
					maxSize = *pt.Size
				}
			}
		}
	}

	xScale := BuildNumericScale(minX, maxX, &spec.XAxis, false, FormatNumber)
	yScale := BuildNumericScale(minY, maxY, &spec.YAxis, false, FormatNumber)

	axes := cartesianAxes{
		xAxis:  &spec.XAxis,
		yAxis:  &spec.YAxis,
		yScale: &yScale,
		xScale: &xScale,
	}
	plot, _ := computeCartesianPlot(chrome.content, &axes, ctx.measurer)
	annScales := annotationScales{
		xMap:  xAxisMapping{numericScale: &xScale},
		yLeft: &yScale,
	}

	drawYGridlines(sink, plot, &yScale, &spec.YAxis, ctx.tokens)
	drawXGridlines(sink, plot, &xScale, &spec.XAxis, true, ctx.tokens)
	drawAnnotationsBack(sink, plot, spec.Annotations, &annScales, ctx.tokens)

	baseR := 5.0
	if scatter.PointRadius != nil {
		baseR = *scatter.PointRadius
	}
	minR := 5.0
	if scatter.MinRadius != nil {
		minR = *scatter.MinRadius
	}
	maxR := 22.0
	if scatter.MaxRadius != nil {
		maxR = *scatter.MaxRadius
	}
	hasSizes := isBubble || isFinite(minSize)
	fillOp := 0.85
	if hasSizes {
		fillOp = 0.65
	}

	hitMap := NewChartHitMap(ctx.width, ctx.height)
	hitMap.SetPlot(plot)

	sink.openGroup("series")
	var labels []valueLabel
	for sIdx, s := range scatter.Series {
		color := colors[sIdx]
		hitMap.PushSeries(sIdx, s.Name, color)
		sink.openGroupWithName("scatter-series", s.Name)
		for _, pt := range s.Points {
			px := clampFloat(xScale.Map(pt.X, plot.X, plot.Right()), plot.X, plot.Right())
			py := clampFloat(yScale.Map(pt.Y, plot.Bottom(), plot.Y), plot.Y, plot.Bottom())
			r := baseR
			if pt.Size != nil {
				sz := *pt.Size
				// Scale radius by sqrt(size) so bubble area stays proportional to value.
				if math.Abs(maxSize-minSize) < 1e-12 {
					r = (minR + maxR) * 0.5
				} else {
					t := clampFloat((math.Sqrt(sz)-math.Sqrt(minSize))/(math.Sqrt(maxSize)-math.Sqrt(minSize)), 0.0, 1.0)
					r = minR + (maxR-minR)*t
				}
			}

			sink.circle(px, py, r, paintFill(color).withFillOpacity(fillOp).withStroke(color, 1.4))
			xStr := FormatValue(pt.X, spec.XAxis.Format, spec.XAxis.CurrencySymbol, spec.XAxis.Decimals)
			yStr := FormatValue(pt.Y, spec.YAxis.Format, spec.YAxis.CurrencySymbol, spec.YAxis.Decimals)
			cat := "x: " + xStr
			if pt.Label != nil && strings.TrimSpace(*pt.Label) != "" {
				cat = *pt.Label
			}
			var delta *float64
			var formattedDelta *string
			if pt.Size != nil {
				sz := *pt.Size
				delta = &sz
				fd := "size: " + FormatValue(sz, FormatNumber, nil, nil)
				formattedDelta = &fd
			}
			hitMap.Points = append(hitMap.Points, ChartPointHit{
				SeriesIndex:    sIdx,
				SeriesName:     s.Name,
				Category:       cat,
				Color:          color,
				Value:          pt.Y,
				FormattedValue: yStr,
				Delta:          delta,
				FormattedDelta: formattedDelta,
				XNorm:          hitMap.NormX(px),
				YNorm:          hitMap.NormY(py),
			})
			if scatter.ShowLabels && pt.Label != nil && *pt.Label != "" {
				labels = append(labels, valueLabel{
					x:   px,
					y:   math.Max(py-r-4.0, plot.Y+8.0),
					txt: *pt.Label,
				})
			}
		}
		sink.closeGroup()
	}
	sink.closeGroup()

	if len(labels) > 0 {
		sink.openGroup("data-labels")
		for _, l := range labels {
			sink.text(l.x, l.y, l.txt, newTextStyle(ctx.tokens.textMuted, dataLabelFont).withAnchor(textAnchorMiddle))
		}
		sink.closeGroup()
	}

	drawLeftYAxis(sink, plot, chrome.content.X, &yScale, &spec.YAxis, ctx.tokens)
	drawNumericXAxis(sink, plot, &xScale, &spec.XAxis, ctx)
	drawAnnotationsFront(sink, plot, spec.Annotations, &annScales, ctx)
	chrome.drawLegend(sink, ctx.tokens)
	return hitMap
}

type heatmapCellLabel struct {
	lx  float64
	ly  float64
	txt string
	ink string
}

type heatmapScaleInfo struct {
	minV        float64
	maxV        float64
	midpoint    float64
	isDiverging bool
	ramp        []RGB
}

type heatmapLayoutInfo struct {
	grid       Rect
	maxRowCap  float64
	cellW      float64
	cellH      float64
	gap        float64
	radius     float64
	showValues bool
	xPlan      CategoryXPlan
}

func renderHeatmap(spec *ChartSpec, hm *HeatmapSpec, ctx drawCtx, sink drawSink) ChartHitMap {
	chrome := computeChromeLayout(spec, ctx, nil, resolvedLegendNone)
	chrome.drawHeader(sink, ctx.tokens)

	si := heatmapScaleFor(hm, ctx.tokens)
	li := computeHeatmapLayout(spec, hm, chrome, ctx)
	showColorBar := true
	if hm.ShowColorBar != nil {
		showColorBar = *hm.ShowColorBar
	}

	hitMap := NewChartHitMap(ctx.width, ctx.height)
	hitMap.SetPlot(li.grid)
	hitMap.Categories = append([]string(nil), hm.XLabels...)

	sink.openGroup("series")
	cellLabels := drawHeatmapCells(spec, hm, li, si, ctx, sink, &hitMap)
	sink.closeGroup()

	if len(cellLabels) > 0 {
		sink.openGroup("data-labels")
		for _, cl := range cellLabels {
			sink.text(cl.lx, cl.ly, cl.txt, newTextStyle(cl.ink, dataLabelFont).withAnchor(textAnchorMiddle).withBaseline(baselineCentral))
		}
		sink.closeGroup()
	}

	drawHeatmapYAxis(spec, hm, chrome, li, ctx, sink)
	drawHeatmapXAxis(spec, hm, li, ctx, sink)
	if showColorBar {
		drawHeatmapColorBar(spec, hm, chrome, li.grid, si, ctx, sink)
	}
	return hitMap
}

func heatmapScaleFor(hm *HeatmapSpec, tokens *paintTokens) heatmapScaleInfo {
	obsMin := math.Inf(1)
	obsMax := math.Inf(-1)
	for _, row := range hm.Values {
		for _, cell := range row {
			if cell != nil {
				obsMin = math.Min(obsMin, *cell)
				obsMax = math.Max(obsMax, *cell)
			}
		}
	}
	si := heatmapScaleInfo{minV: obsMin, maxV: obsMax}
	if hm.Min != nil {
		si.minV = *hm.Min
	}
	if hm.Max != nil {
		si.maxV = *hm.Max
	}
	kind := hm.ColorScale.effectiveKind()
	si.ramp = resolveHeatmapRamp(hm.ColorScale, tokens)
	si.isDiverging = kind == HeatmapScaleDiverging || (kind == HeatmapScaleCustom && hm.ColorScale.Mid != nil)
	si.midpoint = (si.minV + si.maxV) * 0.5
	if si.minV < 0.0 && si.maxV > 0.0 {
		si.midpoint = 0.0
	}
	if hm.Midpoint != nil {
		si.midpoint = *hm.Midpoint
	}
	return si
}

func computeHeatmapLayout(spec *ChartSpec, hm *HeatmapSpec, chrome chromeLayout, ctx drawCtx) heatmapLayoutInfo {
	showColorBar := true
	if hm.ShowColorBar != nil {
		showColorBar = *hm.ShowColorBar
	}
	maxRowCap := clampFloat(chrome.content.Width*0.28, 56.0, 150.0)
	rowLabelW := 24.0
	for _, l := range hm.YLabels {
		rowLabelW = math.Max(rowLabelW, ctx.measurer.Measure(l, tickFont, false).Width)
	}
	rowLabelW = math.Min(rowLabelW, maxRowCap)

	yTitleW := 0.0
	if spec.YAxis.Label != nil && *spec.YAxis.Label != "" {
		yTitleW = axisTitleFont * 1.6
	}
	leftMargin := rowLabelW + 10.0 + yTitleW
	gridW := math.Max(chrome.content.Width-leftMargin-10.0, 60.0)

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

	li := heatmapLayoutInfo{
		grid: Rect{
			X:      chrome.content.X + leftMargin,
			Y:      chrome.content.Y + 4.0,
			Width:  gridW,
			Height: gridH,
		},
		maxRowCap: maxRowCap,
		xPlan:     xPlan,
	}
	cols, rows := len(hm.XLabels), len(hm.YLabels)
	li.cellW = li.grid.Width / float64(cols)
	li.cellH = li.grid.Height / float64(rows)
	rawGap := 2.0
	if hm.CellGap != nil {
		rawGap = *hm.CellGap
	}
	li.gap = math.Min(math.Min(rawGap, li.cellW*0.25), li.cellH*0.25)
	li.radius = 2.0
	if hm.CellRadius != nil {
		li.radius = *hm.CellRadius
	}
	li.showValues = li.cellW >= 28.0 && li.cellH >= 18.0
	if hm.ShowValues != nil {
		li.showValues = *hm.ShowValues
	}
	return li
}

func heatmapCellCategory(hm *HeatmapSpec, rIdx, cIdx int) (xLbl, yLbl string) {
	if cIdx < len(hm.XLabels) {
		xLbl = hm.XLabels[cIdx]
	}
	if rIdx < len(hm.YLabels) {
		yLbl = hm.YLabels[rIdx]
	}
	return xLbl, yLbl
}

func drawHeatmapCells(spec *ChartSpec, hm *HeatmapSpec, li heatmapLayoutInfo, si heatmapScaleInfo, ctx drawCtx, sink drawSink, hitMap *ChartHitMap) []heatmapCellLabel {
	var cellLabels []heatmapCellLabel
	for rIdx, row := range hm.Values {
		for cIdx, valOpt := range row {
			x := li.grid.X + float64(cIdx)*li.cellW + li.gap*0.5
			y := li.grid.Y + float64(rIdx)*li.cellH + li.gap*0.5
			w := math.Max(li.cellW-li.gap, 1.0)
			h := math.Max(li.cellH-li.gap, 1.0)
			if valOpt == nil {
				sink.rect(x, y, w, h, li.radius, true, paintFill(ctx.tokens.surface).withStroke(ctx.tokens.border, 0.6))
				continue
			}
			v := *valOpt
			rgb := InterpolateRamp(si.ramp, normalizeHeatmap(v, si.minV, si.maxV, si.isDiverging, si.midpoint))
			hex := rgb.ToHex()
			sink.rect(x, y, w, h, li.radius, true, paintFill(hex))

			txt := FormatValue(v, hm.ValueFormat, spec.YAxis.CurrencySymbol, spec.YAxis.Decimals)
			xLbl, yLbl := heatmapCellCategory(hm, rIdx, cIdx)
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
			if li.showValues {
				tw := ctx.measurer.Measure(txt, dataLabelFont, false).Width
				if tw <= w-4.0 && dataLabelFont <= h-2.0 {
					cellLabels = append(cellLabels, heatmapCellLabel{
						lx: x + w*0.5, ly: y + h*0.5, txt: txt,
						ink: rgb.ContrastInk("#1c1917", "#fcfcfb"),
					})
				}
			}
		}
	}
	return cellLabels
}

func drawHeatmapYAxis(spec *ChartSpec, hm *HeatmapSpec, chrome chromeLayout, li heatmapLayoutInfo, ctx drawCtx, sink drawSink) {
	sink.openGroup("y-axis")
	for rIdx, lbl := range hm.YLabels {
		cy := li.grid.Y + (float64(rIdx)+0.5)*li.cellH
		text := TruncateText(lbl, li.maxRowCap, tickFont, false, ctx.measurer)
		sink.text(li.grid.X-7.0, cy, text, newTextStyle(ctx.tokens.textFaint, tickFont).withAnchor(textAnchorEnd).withBaseline(baselineCentral))
	}
	if spec.YAxis.Label != nil && *spec.YAxis.Label != "" {
		sink.text(
			chrome.content.X+axisTitleFont*0.65, li.grid.CenterY(), *spec.YAxis.Label,
			newTextStyle(ctx.tokens.textMuted, axisTitleFont).withAnchor(textAnchorMiddle).withBaseline(baselineCentral).withRotate(-90.0),
		)
	}
	sink.closeGroup()
}

func drawHeatmapXAxis(spec *ChartSpec, hm *HeatmapSpec, li heatmapLayoutInfo, ctx drawCtx, sink drawSink) {
	cols := len(hm.XLabels)
	sink.openGroup("x-axis")
	for cIdx, lbl := range hm.XLabels {
		if cIdx%li.xPlan.Stride != 0 && cIdx != cols-1 {
			continue
		}
		cx := li.grid.X + (float64(cIdx)+0.5)*li.cellW
		text := TruncateText(lbl, li.xPlan.MaxLabelPx, tickFont, false, ctx.measurer)
		if li.xPlan.RotationDeg != nil {
			sink.text(cx+2.0, li.grid.Bottom()+8.0, text, newTextStyle(ctx.tokens.textFaint, tickFont).withAnchor(textAnchorEnd).withBaseline(baselineHanging).withRotate(*li.xPlan.RotationDeg))
		} else {
			sink.text(cx, li.grid.Bottom()+6.0, text, newTextStyle(ctx.tokens.textFaint, tickFont).withAnchor(textAnchorMiddle).withBaseline(baselineHanging))
		}
	}
	if spec.XAxis.Label != nil && *spec.XAxis.Label != "" {
		sink.text(li.grid.CenterX(), li.grid.Bottom()+li.xPlan.LabelHeight+16.0, *spec.XAxis.Label, newTextStyle(ctx.tokens.textMuted, axisTitleFont).withAnchor(textAnchorMiddle))
	}
	sink.closeGroup()
}

func drawHeatmapColorBar(spec *ChartSpec, hm *HeatmapSpec, chrome chromeLayout, grid Rect, si heatmapScaleInfo, ctx drawCtx, sink drawSink) {
	// Segmented color bar avoids <defs> ID collisions when multiple SVGs share a page.
	cbW := clampFloat(grid.Width*0.55, 120.0, 260.0)
	cbX := grid.CenterX() - cbW*0.5
	cbY := chrome.content.Bottom() - 22.0
	const cbH = 9.0
	const steps = 28
	stepW := cbW / float64(steps)

	sink.openGroup("color-bar")
	for i := range steps {
		t := float64(i) / float64(steps-1)
		sink.rect(cbX+float64(i)*stepW, cbY, stepW+0.4, cbH, 0, false, paintFill(InterpolateRamp(si.ramp, t).ToHex()))
	}
	sink.rect(cbX, cbY, cbW, cbH, 2.0, true, paintStroke(ctx.tokens.border, 0.8))

	minLbl := FormatValue(si.minV, hm.ValueFormat, spec.YAxis.CurrencySymbol, spec.YAxis.Decimals)
	maxLbl := FormatValue(si.maxV, hm.ValueFormat, spec.YAxis.CurrencySymbol, spec.YAxis.Decimals)
	sink.text(cbX, cbY+cbH+4.0, minLbl, newTextStyle(ctx.tokens.textFaint, dataLabelFont).withBaseline(baselineHanging))
	if si.isDiverging {
		midLbl := FormatValue(si.midpoint, hm.ValueFormat, spec.YAxis.CurrencySymbol, spec.YAxis.Decimals)
		sink.text(cbX+cbW*0.5, cbY+cbH+4.0, midLbl, newTextStyle(ctx.tokens.textFaint, dataLabelFont).withAnchor(textAnchorMiddle).withBaseline(baselineHanging))
	}
	sink.text(cbX+cbW, cbY+cbH+4.0, maxLbl, newTextStyle(ctx.tokens.textFaint, dataLabelFont).withAnchor(textAnchorEnd).withBaseline(baselineHanging))
	sink.closeGroup()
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

type comboLineLabel struct {
	x     float64
	y     float64
	txt   string
	color string
}

func renderCombo(spec *ChartSpec, combo *ComboSpec, ctx drawCtx, sink drawSink) ChartHitMap {
	barColors := make([]string, len(combo.Bars))
	lineColors := make([]string, len(combo.Lines))
	legendItems := make([]legendItem, 0, len(combo.Bars)+len(combo.Lines))

	for i, b := range combo.Bars {
		c := ctx.tokens.seriesColor(i, b.Color, spec.Palette)
		legendItems = append(legendItems, legendItem{label: b.Name, color: c, swatch: swatchSquare})
		barColors[i] = c
	}
	lineOffset := len(combo.Bars)
	for i, l := range combo.Lines {
		c := ctx.tokens.seriesColor(lineOffset+i, l.Color, spec.Palette)
		legendItems = append(legendItems, legendItem{label: l.Name, color: c, swatch: swatchLine, dashed: l.Dashed})
		lineColors[i] = c
	}

	defaultLegend := resolvedLegendNone
	if len(legendItems) > 1 {
		defaultLegend = resolvedLegendTop
	}
	chrome := computeChromeLayout(spec, ctx, legendItems, defaultLegend)
	chrome.drawHeader(sink, ctx.tokens)

	barMode := combo.BarMode.effective()
	yAxis, yScale, y2Scale, y2AxisPtr, defaultLeftFmt := comboScales(spec, combo, barMode)

	axes := cartesianAxes{
		xAxis:       &spec.XAxis,
		yAxis:       &yAxis,
		y2Axis:      y2AxisPtr,
		yScale:      &yScale,
		y2Scale:     y2Scale,
		xCategories: combo.Categories,
		hasXCat:     true,
	}
	plot, xPlan := computeCartesianPlot(chrome.content, &axes, ctx.measurer)
	annScales := annotationScales{
		xMap:   xAxisMapping{categories: combo.Categories, centerInSlot: true},
		yLeft:  &yScale,
		yRight: y2Scale,
	}

	drawYGridlines(sink, plot, &yScale, &yAxis, ctx.tokens)
	drawAnnotationsBack(sink, plot, spec.Annotations, &annScales, ctx.tokens)

	var barRecords []barHitRecord
	if len(combo.Bars) > 0 {
		radius := 3.0
		if combo.BarCornerRadius != nil {
			radius = *combo.BarCornerRadius
		}
		style := barDrawStyle{
			mode:        barMode,
			axis:        &yAxis,
			defaultFmt:  defaultLeftFmt,
			colors:      barColors,
			specPalette: spec.Palette,
			radius:      radius,
			showValues:  combo.ShowValues,
		}
		drawVerticalBars(sink, plot, combo.Bars, len(combo.Categories), &yScale, &style, ctx.tokens, &barRecords)
	}

	if len(combo.Lines) > 0 {
		drawComboLines(spec, combo, plot, &yScale, y2Scale, &yAxis, lineColors, ctx, sink)
	}

	drawLeftYAxis(sink, plot, chrome.content.X, &yScale, &yAxis, ctx.tokens)
	if y2Scale != nil {
		drawRightYAxis(sink, plot, chrome.content.Right(), y2Scale, &spec.Y2Axis, ctx.tokens)
	}
	if xPlan != nil {
		drawCategoryXAxis(sink, plot, combo.Categories, xPlan, &spec.XAxis, true, ctx)
	}

	drawAnnotationsFront(sink, plot, spec.Annotations, &annScales, ctx)
	chrome.drawLegend(sink, ctx.tokens)

	return buildComboHitMap(spec, combo, plot, ctx, barColors, lineColors, barRecords, &yScale, y2Scale, &yAxis, defaultLeftFmt)
}

func comboScales(spec *ChartSpec, combo *ComboSpec, barMode BarMode) (AxisSpec, NumericScale, *NumericScale, *AxisSpec, NumberFormat) {
	leftMin, leftMax := math.Inf(1), math.Inf(-1)
	if len(combo.Bars) > 0 {
		leftMin, leftMax = barValueExtent(combo.Bars, len(combo.Categories), barMode)
	}
	rightMin, rightMax := math.Inf(1), math.Inf(-1)
	hasRight := false
	for _, l := range combo.Lines {
		side := l.effectiveAxis()
		for _, v := range l.Data {
			if v == nil {
				continue
			}
			if side == ValueAxisLeft {
				leftMin = math.Min(leftMin, *v)
				leftMax = math.Max(leftMax, *v)
			} else {
				hasRight = true
				rightMin = math.Min(rightMin, *v)
				rightMax = math.Max(rightMax, *v)
			}
		}
	}
	if !isFinite(leftMin) {
		leftMin, leftMax = 0.0, 1.0
	}

	percent := barMode == BarModePercentStacked && len(combo.Bars) > 0
	defaultLeftFmt := FormatNumber
	if percent {
		defaultLeftFmt = FormatPercent
	}
	yAxis := spec.YAxis
	if percent {
		if yAxis.Min == nil {
			yAxis.Min = new(0.0)
		}
		if yAxis.Max == nil {
			yAxis.Max = new(1.0)
		}
	}
	yScale := BuildNumericScale(leftMin, leftMax, &yAxis, len(combo.Bars) > 0 && yAxis.Scale.effective() == AxisScaleLinear, defaultLeftFmt)
	var y2Scale *NumericScale
	var y2AxisPtr *AxisSpec
	if hasRight {
		s2 := BuildNumericScale(rightMin, rightMax, &spec.Y2Axis, false, FormatNumber)
		y2Scale = &s2
		y2AxisPtr = &spec.Y2Axis
	}
	return yAxis, yScale, y2Scale, y2AxisPtr, defaultLeftFmt
}

func comboLineScale(line ComboLineSeries, yScale *NumericScale, y2Scale *NumericScale, yAxis *AxisSpec, spec *ChartSpec) (*NumericScale, *AxisSpec) {
	if line.effectiveAxis() == ValueAxisRight {
		s := yScale
		if y2Scale != nil {
			s = y2Scale
		}
		return s, &spec.Y2Axis
	}
	return yScale, yAxis
}

func drawComboLines(spec *ChartSpec, combo *ComboSpec, plot Rect, yScale, y2Scale *NumericScale, yAxis *AxisSpec, lineColors []string, ctx drawCtx, sink drawSink) {
	showPoints := combo.shouldShowPoints()
	count := len(combo.Categories)
	xCoords := make([]float64, count)
	for idx := range count {
		xCoords[idx] = categoryXCenter(plot, idx, count, true)
	}

	sink.openGroup("combo-lines")
	var labels []comboLineLabel
	for idx, line := range combo.Lines {
		color := lineColors[idx]
		sw := 2.4
		if line.StrokeWidth != nil {
			sw = *line.StrokeWidth
		}
		dash := ""
		if line.Dashed {
			dash = "6,4"
		}
		numScale, axisSpec := comboLineScale(line, yScale, y2Scale, yAxis, spec)
		sink.openGroupWithName("line-series", line.Name)
		segments := splitSeriesRuns(line.Data, xCoords, numScale, plot, false)
		for _, seg := range segments {
			if len(seg) >= 2 {
				pts := make([][2]float64, len(seg))
				for i, p := range seg {
					pts[i] = [2]float64{p.x, p.y}
				}
				sink.path(buildCurvePath(pts, combo.Interpolation), paintStroke(color, sw).withDash(dash).withRoundCaps())
			}
			for _, p := range seg {
				if showPoints || len(seg) == 1 {
					sink.circle(p.x, p.y, 3.6, paintFill(color).withStroke(ctx.tokens.background, 1.5))
				}
				if combo.ShowValues {
					labels = append(labels, comboLineLabel{
						x: p.x, y: math.Max(p.y-8.0, plot.Y+8.0),
						txt:   FormatValue(p.raw, axisSpec.Format, axisSpec.CurrencySymbol, axisSpec.Decimals),
						color: color,
					})
				}
			}
		}
		sink.closeGroup()
	}
	sink.closeGroup()

	if len(labels) > 0 {
		sink.openGroup("combo-line-labels")
		for _, l := range labels {
			sink.text(l.x, l.y, l.txt, newTextStyle(l.color, dataLabelFont).withBold(true).withAnchor(textAnchorMiddle))
		}
		sink.closeGroup()
	}
}

func buildComboHitMap(spec *ChartSpec, combo *ComboSpec, plot Rect, ctx drawCtx, barColors, lineColors []string, barRecords []barHitRecord, yScale *NumericScale, y2Scale *NumericScale, yAxis *AxisSpec, defaultLeftFmt NumberFormat) ChartHitMap {
	hitMap := NewChartHitMap(ctx.width, ctx.height)
	hitMap.SetPlot(plot)
	hitMap.Categories = append([]string(nil), combo.Categories...)
	lineOffset := len(combo.Bars)
	for i, b := range combo.Bars {
		hitMap.PushSeries(i, b.Name, barColors[i])
	}
	for i, l := range combo.Lines {
		hitMap.PushSeries(lineOffset+i, l.Name, lineColors[i])
	}

	count := len(combo.Categories)
	xCenters := make([]float64, count)
	for idx := range count {
		xCenters[idx] = categoryXCenter(plot, idx, count, true)
	}
	bands := buildColumnBands(xCenters, plot, ctx.width)
	prevBar := make([]*float64, len(combo.Bars))
	prevLine := make([]*float64, len(combo.Lines))

	for cIdx, cat := range combo.Categories {
		b := bands[cIdx]
		entries := make([]ChartDatumHit, 0, len(combo.Bars)+len(combo.Lines))
		entries = append(entries, comboBarColumnHits(combo, barRecords, barColors, prevBar, cIdx, &hitMap, yAxis, defaultLeftFmt, ctx)...)
		entries = append(entries, comboLineColumnHits(spec, combo, lineColors, prevLine, cIdx, b.xNorm, &hitMap, plot, yScale, y2Scale, yAxis)...)
		hitMap.Columns = append(hitMap.Columns, ChartColumnHit{
			Index: cIdx, Label: cat, XNorm: b.xNorm,
			BandX0: b.bandX0, BandX1: b.bandX1, Entries: entries,
		})
	}
	return hitMap
}

func comboBarColumnHits(combo *ComboSpec, barRecords []barHitRecord, barColors []string, prevBar []*float64, cIdx int, hitMap *ChartHitMap, yAxis *AxisSpec, defaultLeftFmt NumberFormat, ctx drawCtx) []ChartDatumHit {
	var out []ChartDatumHit
	for sIdx, bs := range combo.Bars {
		rec := findBarRecord(barRecords, sIdx, cIdx)
		if rec == nil {
			continue
		}
		formattedValue, delta, formattedDelta := formatValueAndDelta(rec.val, prevBar[sIdx], defaultLeftFmt, yAxis)
		v := rec.val
		prevBar[sIdx] = &v
		nr := NormRectFromSVG(rec.rect, ctx.width, ctx.height)
		out = append(out, ChartDatumHit{
			SeriesIndex:    sIdx,
			SeriesName:     bs.Name,
			Color:          barColors[sIdx],
			Value:          &v,
			FormattedValue: formattedValue,
			Delta:          delta,
			FormattedDelta: formattedDelta,
			XNorm:          hitMap.NormX(rec.anchorX),
			YNorm:          hitMap.NormY(rec.anchorY),
			RectNorm:       &nr,
		})
	}
	return out
}

func comboLineColumnHits(spec *ChartSpec, combo *ComboSpec, lineColors []string, prevLine []*float64, cIdx int, bandXNorm float64, hitMap *ChartHitMap, plot Rect, yScale, y2Scale *NumericScale, yAxis *AxisSpec) []ChartDatumHit {
	lineOffset := len(combo.Bars)
	var out []ChartDatumHit
	for lIdx, ls := range combo.Lines {
		if cIdx >= len(ls.Data) || ls.Data[cIdx] == nil {
			continue
		}
		val := *ls.Data[cIdx]
		numScale, axisSpec := comboLineScale(ls, yScale, y2Scale, yAxis, spec)
		py := clampFloat(numScale.Map(val, plot.Bottom(), plot.Y), plot.Y, plot.Bottom())
		formattedValue, delta, formattedDelta := formatValueAndDelta(val, prevLine[lIdx], FormatNumber, axisSpec)
		v := val
		prevLine[lIdx] = &v
		out = append(out, ChartDatumHit{
			SeriesIndex:    lineOffset + lIdx,
			SeriesName:     ls.Name,
			Color:          lineColors[lIdx],
			Value:          &v,
			FormattedValue: formattedValue,
			Delta:          delta,
			FormattedDelta: formattedDelta,
			XNorm:          bandXNorm,
			YNorm:          hitMap.NormY(py),
		})
	}
	return out
}
