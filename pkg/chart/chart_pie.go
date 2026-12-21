package chart

import (
	"fmt"
	"math"
	"sort"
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
	sort.Slice(items, func(i, j int) bool {
		if items[i].targetY != items[j].targetY {
			return items[i].targetY < items[j].targetY
		}
		return items[i].mid < items[j].mid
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
