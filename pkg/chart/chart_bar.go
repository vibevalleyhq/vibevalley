package chart

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

type barDrawStyle struct {
	mode        BarMode
	axis        *AxisSpec
	defaultFmt  NumberFormat
	colors      []string
	specPalette []string
	radius      float64
	showValues  bool
}

func buildValueAxisAndScale(base *AxisSpec, mode BarMode, dataMin, dataMax float64, defaultFmt NumberFormat) (AxisSpec, NumericScale) {
	axis := *base
	if mode.effective() == BarModePercentStacked {
		if axis.Min == nil {
			axis.Min = new(0.0)
		}
		if axis.Max == nil {
			axis.Max = new(1.0)
		}
	}
	includeZero := axis.Scale.effective() == AxisScaleLinear
	scale := BuildNumericScale(dataMin, dataMax, &axis, includeZero, defaultFmt)
	return axis, scale
}

type barHitRecord struct {
	seriesIdx int
	catIdx    int
	val       float64
	anchorX   float64
	anchorY   float64
	rect      Rect
}

func renderBar(spec *ChartSpec, bar *BarSpec, ctx drawCtx, sink drawSink) ChartHitMap {
	colors := make([]string, len(bar.Series))
	legendItems := make([]legendItem, len(bar.Series))
	for i, s := range bar.Series {
		colors[i] = ctx.tokens.seriesColor(i, s.Color, spec.Palette)
		legendItems[i] = legendItem{
			label:  s.Name,
			color:  colors[i],
			swatch: swatchSquare,
			dashed: false,
		}
	}

	defaultLegend := resolvedLegendNone
	if len(bar.Series) > 1 {
		defaultLegend = resolvedLegendTop
	}

	chrome := computeChromeLayout(spec, ctx, legendItems, defaultLegend)
	chrome.drawHeader(sink, ctx.tokens)

	hitMap := NewChartHitMap(ctx.width, ctx.height)
	hitMap.Categories = append([]string(nil), bar.Categories...)
	for i, s := range bar.Series {
		hitMap.PushSeries(i, s.Name, colors[i])
	}

	mode := bar.Mode.effective()
	dataMin, dataMax := barValueExtent(bar.Series, len(bar.Categories), mode)
	defaultFmt := FormatNumber
	if mode == BarModePercentStacked {
		defaultFmt = FormatPercent
	}
	radius := 3.0
	if bar.CornerRadius != nil {
		radius = *bar.CornerRadius
	}
	var records []barHitRecord

	switch bar.Orientation.effective() {
	case BarVertical:
		yAxis, yScale := buildValueAxisAndScale(&spec.YAxis, mode, dataMin, dataMax, defaultFmt)
		axes := cartesianAxes{
			xAxis:       &spec.XAxis,
			yAxis:       &yAxis,
			yScale:      &yScale,
			xCategories: bar.Categories,
			hasXCat:     true,
		}
		plot, xPlan := computeCartesianPlot(chrome.content, &axes, ctx.measurer)
		hitMap.SetPlot(plot)
		annScales := annotationScales{
			xMap:  xAxisMapping{categories: bar.Categories, centerInSlot: true},
			yLeft: &yScale,
		}

		drawYGridlines(sink, plot, &yScale, &yAxis, ctx.tokens)
		drawAnnotationsBack(sink, plot, spec.Annotations, &annScales, ctx.tokens)

		style := barDrawStyle{
			mode:        mode,
			axis:        &yAxis,
			defaultFmt:  defaultFmt,
			colors:      colors,
			specPalette: spec.Palette,
			radius:      radius,
			showValues:  bar.ShowValues,
		}
		drawBars(sink, plot, bar.Series, len(bar.Categories), &yScale, &style, ctx.tokens, BarVertical, &records)

		if yScale.DomainMin < 0.0 && yScale.DomainMax > 0.0 {
			zy := yScale.Map(0.0, plot.Bottom(), plot.Y)
			sink.line(plot.X, zy, plot.Right(), zy, paintStroke(ctx.tokens.axis, 1.0))
		}

		drawLeftYAxis(sink, plot, chrome.content.X, &yScale, &yAxis, ctx.tokens)
		if xPlan != nil {
			drawCategoryXAxis(sink, plot, bar.Categories, xPlan, &spec.XAxis, true, ctx)
		}
		drawAnnotationsFront(sink, plot, spec.Annotations, &annScales, ctx)

		populateVerticalBarHits(&hitMap, bar.Categories, bar.Series, colors, records, plot, defaultFmt, &yAxis)

	case BarHorizontal:
		xAxis, xScale := buildValueAxisAndScale(&spec.XAxis, mode, dataMin, dataMax, defaultFmt)
		plot, maxCatPx := computeHorizontalPlot(chrome.content, &xAxis, &spec.YAxis, bar.Categories, ctx.measurer)
		hitMap.SetPlot(plot)

		drawXGridlines(sink, plot, &xScale, &xAxis, true, ctx.tokens)

		catMax := float64(len(bar.Categories))
		if catMax < 1.0 {
			catMax = 1.0
		}
		dummyY := BuildNumericScale(0.0, catMax, &spec.YAxis, true, FormatNumber)
		annScales := annotationScales{
			xMap:  xAxisMapping{numericScale: &xScale},
			yLeft: &dummyY,
		}
		drawAnnotationsBack(sink, plot, spec.Annotations, &annScales, ctx.tokens)

		style := barDrawStyle{
			mode:        mode,
			axis:        &xAxis,
			defaultFmt:  defaultFmt,
			colors:      colors,
			specPalette: spec.Palette,
			radius:      radius,
			showValues:  bar.ShowValues,
		}
		drawBars(sink, plot, bar.Series, len(bar.Categories), &xScale, &style, ctx.tokens, BarHorizontal, &records)

		if xScale.DomainMin < 0.0 && xScale.DomainMax > 0.0 {
			zx := xScale.Map(0.0, plot.X, plot.Right())
			sink.line(zx, plot.Y, zx, plot.Bottom(), paintStroke(ctx.tokens.axis, 1.0))
		}

		drawCategoryYAxis(sink, plot, chrome.content.X, bar.Categories, maxCatPx, &spec.YAxis, ctx)
		drawNumericXAxis(sink, plot, &xScale, &xAxis, ctx)
		drawAnnotationsFront(sink, plot, spec.Annotations, &annScales, ctx)

		populateHorizontalBarHits(&hitMap, bar.Categories, bar.Series, colors, records, defaultFmt, &xAxis)
	}

	chrome.drawLegend(sink, ctx.tokens)
	return hitMap
}

func populateVerticalBarHits(
	hitMap *ChartHitMap,
	categories []string,
	series []BarSeries,
	colors []string,
	records []barHitRecord,
	plot Rect,
	defaultFmt NumberFormat,
	axis *AxisSpec,
) {
	count := len(categories)
	if count == 0 {
		return
	}
	xCenters := make([]float64, count)
	for i := range count {
		xCenters[i] = plot.X + (float64(i)+0.5)*(plot.Width/float64(count))
	}
	bands := buildColumnBands(xCenters, plot, hitMap.Width)
	prevVals := make([]*float64, len(series))

	for cIdx, cat := range categories {
		b := bands[cIdx]
		entries := make([]ChartDatumHit, 0, len(series))
		for sIdx, s := range series {
			rec := findBarRecord(records, sIdx, cIdx)
			if rec == nil {
				continue
			}
			formattedValue, delta, formattedDelta := formatValueAndDelta(rec.val, prevVals[sIdx], defaultFmt, axis)
			v := rec.val
			prevVals[sIdx] = &v
			nr := NormRectFromSVG(rec.rect, hitMap.Width, hitMap.Height)
			entries = append(entries, ChartDatumHit{
				SeriesIndex:    sIdx,
				SeriesName:     s.Name,
				Color:          colors[sIdx],
				Value:          &v,
				FormattedValue: formattedValue,
				Delta:          delta,
				FormattedDelta: formattedDelta,
				XNorm:          hitMap.NormX(rec.anchorX),
				YNorm:          hitMap.NormY(rec.anchorY),
				RectNorm:       &nr,
			})
		}
		hitMap.Columns = append(hitMap.Columns, ChartColumnHit{
			Index:   cIdx,
			Label:   cat,
			XNorm:   b.xNorm,
			BandX0:  b.bandX0,
			BandX1:  b.bandX1,
			Entries: entries,
		})
	}
}

func populateHorizontalBarHits(
	hitMap *ChartHitMap,
	categories []string,
	series []BarSeries,
	colors []string,
	records []barHitRecord,
	defaultFmt NumberFormat,
	axis *AxisSpec,
) {
	prevVals := make([]*float64, len(series))
	for cIdx, cat := range categories {
		for sIdx, s := range series {
			rec := findBarRecord(records, sIdx, cIdx)
			if rec == nil {
				continue
			}
			formattedValue, delta, formattedDelta := formatValueAndDelta(rec.val, prevVals[sIdx], defaultFmt, axis)
			v := rec.val
			prevVals[sIdx] = &v
			nr := NormRectFromSVG(rec.rect, hitMap.Width, hitMap.Height)
			hitMap.Points = append(hitMap.Points, ChartPointHit{
				SeriesIndex:    sIdx,
				SeriesName:     s.Name,
				Category:       cat,
				Color:          colors[sIdx],
				Value:          v,
				FormattedValue: formattedValue,
				Delta:          delta,
				FormattedDelta: formattedDelta,
				XNorm:          hitMap.NormX(rec.anchorX),
				YNorm:          hitMap.NormY(rec.anchorY),
				RectNorm:       &nr,
			})
		}
	}
}

func findBarRecord(records []barHitRecord, sIdx, cIdx int) *barHitRecord {
	for i := range records {
		if records[i].seriesIdx == sIdx && records[i].catIdx == cIdx {
			return &records[i]
		}
	}
	return nil
}

func barValueExtent(series []BarSeries, catCount int, mode BarMode) (float64, float64) {
	switch mode.effective() {
	case BarModePercentStacked:
		return 0.0, 1.0
	case BarModeGrouped:
		minV := math.Inf(1)
		maxV := math.Inf(-1)
		for _, s := range series {
			for _, v := range s.Data {
				if v == nil {
					continue
				}
				if *v < minV {
					minV = *v
				}
				if *v > maxV {
					maxV = *v
				}
			}
		}
		if !isFinite(minV) {
			return 0.0, 1.0
		}
		return minV, maxV
	case BarModeStacked:
		minV := 0.0
		maxV := 0.0
		for idx := range catCount {
			pos := 0.0
			neg := 0.0
			for _, s := range series {
				if idx < len(s.Data) && s.Data[idx] != nil {
					v := *s.Data[idx]
					if v >= 0.0 {
						pos += v
					} else {
						neg += v
					}
				}
			}
			if pos > maxV {
				maxV = pos
			}
			if neg < minV {
				minV = neg
			}
		}
		return minV, maxV
	default:
		return 0.0, 1.0
	}
}

func drawVerticalBars(
	sink drawSink,
	plot Rect,
	series []BarSeries,
	catCount int,
	yScale *NumericScale,
	style *barDrawStyle,
	tokens *paintTokens,
	records *[]barHitRecord,
) {
	drawBars(sink, plot, series, catCount, yScale, style, tokens, BarVertical, records)
}

type barLabel struct {
	lx       float64
	ly       float64
	text     string
	positive bool
	fill     string
}

type barLayoutCtx struct {
	plot        Rect
	catCount    int
	scale       *NumericScale
	style       *barDrawStyle
	tokens      *paintTokens
	orientation BarOrientation
	fmtKind     NumberFormat
	records     *[]barHitRecord
	slotSpan    float64
	catOrigin   float64
	valStart    float64
	valEnd      float64
	valMin      float64
	valMax      float64
	stackedMaxW float64
	labelMinLen float64
	posRound    barRoundEnd
	negRound    barRoundEnd
	baselineVal float64
	baselinePx  float64
	groupSpan   float64
}

func newBarLayoutCtx(plot Rect, catCount int, scale *NumericScale, style *barDrawStyle, tokens *paintTokens, orientation BarOrientation, records *[]barHitRecord) *barLayoutCtx {
	fmtKind := style.axis.Format.effective()
	if fmtKind == FormatNumber {
		fmtKind = style.defaultFmt.effective()
	}
	lc := &barLayoutCtx{
		plot: plot, catCount: catCount, scale: scale, style: style, tokens: tokens,
		orientation: orientation, fmtKind: fmtKind, records: records,
	}
	if orientation == BarHorizontal {
		lc.slotSpan = plot.Height / float64(catCount)
		lc.catOrigin = plot.Y
		lc.valStart, lc.valEnd = plot.X, plot.Right()
		lc.valMin, lc.valMax = plot.X, plot.Right()
		lc.stackedMaxW = 48.0
		lc.labelMinLen = 24.0
		lc.posRound, lc.negRound = barRoundRight, barRoundLeft
	} else {
		lc.slotSpan = plot.Width / float64(catCount)
		lc.catOrigin = plot.X
		lc.valStart, lc.valEnd = plot.Bottom(), plot.Y
		lc.valMin, lc.valMax = plot.Y, plot.Bottom()
		lc.stackedMaxW = 72.0
		lc.labelMinLen = 14.0
		lc.posRound, lc.negRound = barRoundTop, barRoundBottom
	}
	lc.groupSpan = math.Max(lc.slotSpan*0.72, 2.0)
	lc.baselineVal = clampFloat(0.0, scale.DomainMin, scale.DomainMax)
	if scale.Scale.effective() == AxisScaleLog {
		lc.baselineVal = scale.DomainMin
	}
	lc.baselinePx = scale.Map(lc.baselineVal, lc.valStart, lc.valEnd)
	return lc
}

func (lc *barLayoutCtx) barRect(cross, valPos, thick, length float64) (float64, float64, float64, float64) {
	if lc.orientation == BarHorizontal {
		return valPos, cross, length, thick
	}
	return cross, valPos, thick, length
}

func (lc *barLayoutCtx) barCenter(cross, thick, valPos float64) (float64, float64) {
	if lc.orientation == BarHorizontal {
		return valPos, cross + thick*0.5
	}
	return cross + thick*0.5, valPos
}

func drawBars(
	sink drawSink,
	plot Rect,
	series []BarSeries,
	catCount int,
	scale *NumericScale,
	style *barDrawStyle,
	tokens *paintTokens,
	orientation BarOrientation,
	records *[]barHitRecord,
) {
	if catCount == 0 || len(series) == 0 {
		return
	}
	lc := newBarLayoutCtx(plot, catCount, scale, style, tokens, orientation, records)
	sink.openGroup("series")
	var labels []barLabel
	mode := style.mode.effective()
	if mode == BarModeGrouped {
		labels = drawGroupedBars(lc, sink, series)
	} else {
		labels = drawStackedBars(lc, sink, series, mode)
	}
	sink.closeGroup()

	if style.showValues && len(labels) > 0 {
		drawBarDataLabels(sink, labels, mode, orientation, plot)
	}
}

func drawGroupedBars(lc *barLayoutCtx, sink drawSink, series []BarSeries) []barLabel {
	var labels []barLabel
	n := len(series)
	gap := 0.0
	if n > 1 {
		gap = clampFloat(lc.groupSpan*0.08, 1.0, 4.0)
	}
	barThick := math.Max((lc.groupSpan-gap*float64(n-1))/float64(n), 1.5)
	totalSpan := barThick*float64(n) + gap*float64(n-1)

	for sIdx, s := range series {
		sink.openGroupWithName("bar-series", s.Name)
		for cIdx, valOpt := range s.Data {
			if valOpt == nil {
				continue
			}
			val := *valOpt
			slotOffset := lc.catOrigin + float64(cIdx)*lc.slotSpan + (lc.slotSpan-totalSpan)*0.5
			cross := slotOffset + float64(sIdx)*(barThick+gap)
			vPx := clampFloat(lc.scale.Map(val, lc.valStart, lc.valEnd), lc.valMin, lc.valMax)
			startPx := math.Min(vPx, lc.baselinePx)
			length := math.Abs(vPx - lc.baselinePx)
			if length > 0.05 {
				end := lc.negRound
				if val >= lc.baselineVal {
					end = lc.posRound
				}
				rx, ry, rw, rh := lc.barRect(cross, startPx, barThick, length)
				sink.path(roundedBarPath(rx, ry, rw, rh, lc.style.radius, end), paintFill(lc.style.colors[sIdx]))
			}
			rx, ry, rw, rh := lc.barRect(cross, startPx, barThick, length)
			if lc.records != nil {
				ax, ay := lc.barCenter(cross, barThick, vPx)
				*lc.records = append(*lc.records, barHitRecord{
					seriesIdx: sIdx, catIdx: cIdx, val: val, anchorX: ax, anchorY: ay,
					rect: Rect{X: rx, Y: ry, Width: rw, Height: rh},
				})
			}
			if lc.style.showValues {
				lx, ly := lc.barCenter(cross, barThick, vPx)
				labels = append(labels, barLabel{
					lx: lx, ly: ly,
					text:     FormatValue(val, lc.fmtKind, lc.style.axis.CurrencySymbol, lc.style.axis.Decimals),
					positive: val >= lc.baselineVal,
					fill:     lc.tokens.textMuted,
				})
			}
		}
		sink.closeGroup()
	}
	return labels
}

func stackedCategoryTotals(series []BarSeries, catCount int) []float64 {
	totals := make([]float64, catCount)
	for c := range catCount {
		sum := 0.0
		for _, s := range series {
			if c < len(s.Data) && s.Data[c] != nil && *s.Data[c] > 0.0 {
				sum += *s.Data[c]
			}
		}
		totals[c] = sum
	}
	return totals
}

func lastSignedSeries(series []BarSeries, catCount int) (lastPos, lastNeg []int) {
	lastPos = make([]int, catCount)
	lastNeg = make([]int, catCount)
	for i := range lastPos {
		lastPos[i] = -1
		lastNeg[i] = -1
	}
	for sIdx, s := range series {
		for cIdx, valOpt := range s.Data {
			if valOpt == nil {
				continue
			}
			if *valOpt > 0.0 {
				lastPos[cIdx] = sIdx
			} else if *valOpt < 0.0 {
				lastNeg[cIdx] = sIdx
			}
		}
	}
	return lastPos, lastNeg
}

func drawStackedBars(lc *barLayoutCtx, sink drawSink, series []BarSeries, mode BarMode) []barLabel {
	var labels []barLabel
	barThick := clampFloat(lc.slotSpan*0.62, 2.0, lc.stackedMaxW)
	totals := stackedCategoryTotals(series, lc.catCount)
	lastPos, lastNeg := lastSignedSeries(series, lc.catCount)
	accPos := make([]float64, lc.catCount)
	accNeg := make([]float64, lc.catCount)
	percent := mode == BarModePercentStacked

	for sIdx, s := range series {
		insideInk := lc.tokens.concreteSeriesRGB(sIdx, s.Color, lc.style.specPalette).ContrastInk("#1c1917", "#fcfcfb")
		sink.openGroupWithName("bar-series", s.Name)
		for cIdx, valOpt := range s.Data {
			if valOpt == nil {
				continue
			}
			raw := *valOpt
			val := raw
			if percent {
				if totals[cIdx] <= 0.0 {
					val = 0.0
				} else {
					val = raw / totals[cIdx]
				}
			}
			if math.Abs(val) < 1e-12 {
				continue
			}
			start, endVal, roundEnd := stackAccumulate(cIdx, sIdx, val, accPos, accNeg, lastPos, lastNeg, lc.posRound, lc.negRound)
			p0 := clampFloat(lc.scale.Map(start, lc.valStart, lc.valEnd), lc.valMin, lc.valMax)
			p1 := clampFloat(lc.scale.Map(endVal, lc.valStart, lc.valEnd), lc.valMin, lc.valMax)
			startPx := math.Min(p0, p1)
			length := math.Abs(p1 - p0)
			cross := lc.catOrigin + float64(cIdx)*lc.slotSpan + (lc.slotSpan-barThick)*0.5
			rx, ry, rw, rh := lc.barRect(cross, startPx, barThick, length)
			if length > 0.05 {
				sink.path(roundedBarPath(rx, ry, rw, rh, lc.style.radius, roundEnd), paintFill(lc.style.colors[sIdx]))
			}
			if lc.records != nil {
				edgePx := p0
				if val >= 0.0 {
					edgePx = p1
				}
				ax, ay := lc.barCenter(cross, barThick, edgePx)
				*lc.records = append(*lc.records, barHitRecord{
					seriesIdx: sIdx, catIdx: cIdx, val: val, anchorX: ax, anchorY: ay,
					rect: Rect{X: rx, Y: ry, Width: rw, Height: rh},
				})
			}
			if lc.style.showValues && length >= lc.labelMinLen {
				lx, ly := lc.barCenter(cross, barThick, startPx+length*0.5)
				labels = append(labels, barLabel{
					lx: lx, ly: ly,
					text:     FormatValue(val, lc.fmtKind, lc.style.axis.CurrencySymbol, lc.style.axis.Decimals),
					positive: true, fill: insideInk,
				})
			}
		}
		sink.closeGroup()
	}
	return labels
}

func stackAccumulate(cIdx, sIdx int, val float64, accPos, accNeg []float64, lastPos, lastNeg []int, posRound, negRound barRoundEnd) (start, endVal float64, roundEnd barRoundEnd) {
	roundEnd = barRoundNone
	if val >= 0.0 {
		start = accPos[cIdx]
		accPos[cIdx] += val
		endVal = accPos[cIdx]
		if lastPos[cIdx] == sIdx {
			roundEnd = posRound
		}
		return start, endVal, roundEnd
	}
	start = accNeg[cIdx]
	accNeg[cIdx] += val
	endVal = accNeg[cIdx]
	if lastNeg[cIdx] == sIdx {
		roundEnd = negRound
	}
	return start, endVal, roundEnd
}

func barLabelPosition(lbl barLabel, isStacked bool, orientation BarOrientation, plot Rect) (tx, ty float64, anchor textAnchor, baseline dominantBaseline) {
	if isStacked {
		return lbl.lx, lbl.ly, textAnchorMiddle, baselineCentral
	}
	if orientation == BarHorizontal {
		baseline = baselineCentral
		if lbl.positive {
			return lbl.lx + 4.0, lbl.ly, textAnchorStart, baseline
		}
		return lbl.lx - 4.0, lbl.ly, textAnchorEnd, baseline
	}
	anchor = textAnchorMiddle
	if lbl.positive {
		return lbl.lx, math.Max(lbl.ly-4.0, plot.Y+8.0), anchor, baselineAuto
	}
	return lbl.lx, math.Min(lbl.ly+4.0, plot.Bottom()-4.0), anchor, baselineHanging
}

func drawBarDataLabels(sink drawSink, labels []barLabel, mode BarMode, orientation BarOrientation, plot Rect) {
	sink.openGroup("data-labels")
	isStacked := mode == BarModeStacked || mode == BarModePercentStacked
	for _, lbl := range labels {
		tx, ty, anchor, baseline := barLabelPosition(lbl, isStacked, orientation, plot)
		sink.text(tx, ty, lbl.text, newTextStyle(lbl.fill, dataLabelFont).withBold(isStacked).withAnchor(anchor).withBaseline(baseline))
	}
	sink.closeGroup()
}

type linePoint struct {
	x   float64
	y   float64
	raw float64
}

type valueLabel struct {
	x   float64
	y   float64
	txt string
}

func renderLine(spec *ChartSpec, line *LineSpec, ctx drawCtx, sink drawSink) ChartHitMap {
	colors := make([]string, len(line.Series))
	legendItems := make([]legendItem, len(line.Series))
	for i, s := range line.Series {
		colors[i] = ctx.tokens.seriesColor(i, s.Color, spec.Palette)
		legendItems[i] = legendItem{
			label:  s.Name,
			color:  colors[i],
			swatch: swatchLine,
			dashed: s.Dashed,
		}
	}

	defaultLegend := resolvedLegendNone
	if len(line.Series) > 1 {
		defaultLegend = resolvedLegendTop
	}

	chrome := computeChromeLayout(spec, ctx, legendItems, defaultLegend)
	chrome.drawHeader(sink, ctx.tokens)

	minY, maxY := lineExtent(line.Series)
	yScale := BuildNumericScale(minY, maxY, &spec.YAxis, false, FormatNumber)

	var xScale *NumericScale
	if len(line.XValues) > 0 {
		lo := math.Inf(1)
		hi := math.Inf(-1)
		for _, x := range line.XValues {
			if x < lo {
				lo = x
			}
			if x > hi {
				hi = x
			}
		}
		s := BuildNumericScale(lo, hi, &spec.XAxis, false, FormatNumber)
		xScale = &s
	}

	axes := cartesianAxes{
		xAxis:       &spec.XAxis,
		yAxis:       &spec.YAxis,
		yScale:      &yScale,
		xCategories: line.Categories,
		hasXCat:     xScale == nil,
		xScale:      xScale,
	}
	plot, xPlan := computeCartesianPlot(chrome.content, &axes, ctx.measurer)

	var xMap xAxisMapping
	if xScale != nil {
		xMap = xAxisMapping{numericScale: xScale}
	} else {
		xMap = xAxisMapping{categories: line.Categories, centerInSlot: false}
	}
	annScales := annotationScales{
		xMap:  xMap,
		yLeft: &yScale,
	}

	drawYGridlines(sink, plot, &yScale, &spec.YAxis, ctx.tokens)
	if xScale != nil {
		drawXGridlines(sink, plot, xScale, &spec.XAxis, false, ctx.tokens)
	}
	drawAnnotationsBack(sink, plot, spec.Annotations, &annScales, ctx.tokens)

	xCoords := computeXCoords(plot, line.Categories, line.XValues, xScale)

	sink.openGroup("series")
	var valLabels []valueLabel
	for sIdx, s := range line.Series {
		color := colors[sIdx]
		sw := 2.2
		if s.StrokeWidth != nil {
			sw = *s.StrokeWidth
		}
		dash := ""
		if s.Dashed {
			dash = "6,4"
		}
		sink.openGroupWithName("line-series", s.Name)

		segments := splitSeriesRuns(s.Data, xCoords, &yScale, plot, line.ConnectNulls)
		for _, seg := range segments {
			if len(seg) >= 2 {
				pts := make([][2]float64, len(seg))
				for i, p := range seg {
					pts[i] = [2]float64{p.x, p.y}
				}
				d := buildCurvePath(pts, line.Interpolation)
				sink.path(d, paintStroke(color, sw).withDash(dash).withRoundCaps())
			}
			for _, p := range seg {
				if line.ShowPoints || len(seg) == 1 {
					sink.circle(p.x, p.y, 3.5, paintFill(color).withStroke(ctx.tokens.background, 1.4))
				}
				if line.ShowValues {
					lbl := FormatValue(p.raw, spec.YAxis.Format, spec.YAxis.CurrencySymbol, spec.YAxis.Decimals)
					valLabels = append(valLabels, valueLabel{x: p.x, y: p.y - 8.0, txt: lbl})
				}
			}
		}
		sink.closeGroup()
	}
	sink.closeGroup()

	if line.ShowValues && len(valLabels) > 0 {
		sink.openGroup("data-labels")
		for _, vl := range valLabels {
			sink.text(vl.x, math.Max(vl.y, plot.Y+8.0), vl.txt, newTextStyle(ctx.tokens.textMuted, dataLabelFont).withAnchor(textAnchorMiddle))
		}
		sink.closeGroup()
	}

	drawLeftYAxis(sink, plot, chrome.content.X, &yScale, &spec.YAxis, ctx.tokens)
	if xScale != nil {
		drawNumericXAxis(sink, plot, xScale, &spec.XAxis, ctx)
	} else if xPlan != nil {
		drawCategoryXAxis(sink, plot, line.Categories, xPlan, &spec.XAxis, false, ctx)
	}

	drawAnnotationsFront(sink, plot, spec.Annotations, &annScales, ctx)
	chrome.drawLegend(sink, ctx.tokens)

	return buildLineHitMap(
		ctx.width, ctx.height, plot,
		line.Categories, line.XValues, line.Series, colors, xCoords,
		&yScale, FormatNumber, &spec.YAxis, nil,
	)
}

func renderArea(spec *ChartSpec, area *AreaSpec, ctx drawCtx, sink drawSink) ChartHitMap {
	colors := make([]string, len(area.Series))
	legendItems := make([]legendItem, len(area.Series))
	for i, s := range area.Series {
		colors[i] = ctx.tokens.seriesColor(i, s.Color, spec.Palette)
		legendItems[i] = legendItem{
			label:  s.Name,
			color:  colors[i],
			swatch: swatchSquare,
			dashed: false,
		}
	}

	defaultLegend := resolvedLegendNone
	if len(area.Series) > 1 {
		defaultLegend = resolvedLegendTop
	}

	chrome := computeChromeLayout(spec, ctx, legendItems, defaultLegend)
	chrome.drawHeader(sink, ctx.tokens)

	xLen := len(area.Categories)
	if len(area.XValues) > 0 {
		xLen = len(area.XValues)
	}
	mode := area.Mode.effective()
	yAxis, yScale, defaultFmt := areaYScale(spec, area, mode, xLen)

	var xScale *NumericScale
	if len(area.XValues) > 0 {
		lo := slices.Min(area.XValues)
		hi := slices.Max(area.XValues)
		s := BuildNumericScale(lo, hi, &spec.XAxis, false, FormatNumber)
		xScale = &s
	}

	axes := cartesianAxes{
		xAxis:       &spec.XAxis,
		yAxis:       &yAxis,
		yScale:      &yScale,
		xCategories: area.Categories,
		hasXCat:     xScale == nil,
		xScale:      xScale,
	}
	plot, xPlan := computeCartesianPlot(chrome.content, &axes, ctx.measurer)
	var xMap xAxisMapping
	if xScale != nil {
		xMap = xAxisMapping{numericScale: xScale}
	} else {
		xMap = xAxisMapping{categories: area.Categories, centerInSlot: false}
	}
	annScales := annotationScales{
		xMap:  xMap,
		yLeft: &yScale,
	}

	drawYGridlines(sink, plot, &yScale, &yAxis, ctx.tokens)
	if xScale != nil {
		drawXGridlines(sink, plot, xScale, &spec.XAxis, false, ctx.tokens)
	}
	drawAnnotationsBack(sink, plot, spec.Annotations, &annScales, ctx.tokens)

	xCoords := computeXCoords(plot, area.Categories, area.XValues, xScale)
	baseVal := clampFloat(0.0, yScale.DomainMin, yScale.DomainMax)
	if yScale.Scale.effective() == AxisScaleLog {
		baseVal = yScale.DomainMin
	}
	baseY := yScale.Map(baseVal, plot.Bottom(), plot.Y)

	sink.openGroup("series")
	var stackedYCoords [][]float64
	switch mode {
	case AreaModeStandard:
		drawStandardAreas(sink, area, plot, &yScale, baseY, xCoords, colors, ctx.tokens.background)
	case AreaModeStacked, AreaModePercentStacked:
		stackedYCoords = drawStackedAreas(sink, area, mode, plot, &yScale, xCoords, xLen, colors, ctx.tokens.background)
	}
	sink.closeGroup()

	drawLeftYAxis(sink, plot, chrome.content.X, &yScale, &yAxis, ctx.tokens)
	if xScale != nil {
		drawNumericXAxis(sink, plot, xScale, &spec.XAxis, ctx)
	} else if xPlan != nil {
		drawCategoryXAxis(sink, plot, area.Categories, xPlan, &spec.XAxis, false, ctx)
	}

	drawAnnotationsFront(sink, plot, spec.Annotations, &annScales, ctx)
	chrome.drawLegend(sink, ctx.tokens)

	return buildLineHitMap(
		ctx.width, ctx.height, plot,
		area.Categories, area.XValues, area.Series, colors, xCoords,
		&yScale, defaultFmt, &yAxis, stackedYCoords,
	)
}

func areaYScale(spec *ChartSpec, area *AreaSpec, mode AreaMode, xLen int) (AxisSpec, NumericScale, NumberFormat) {
	defaultFmt := FormatNumber
	if mode == AreaModePercentStacked {
		defaultFmt = FormatPercent
	}
	yAxis := spec.YAxis
	var minY, maxY float64
	switch mode {
	case AreaModeStandard:
		minY, maxY = lineExtent(area.Series)
	case AreaModeStacked:
		maxSum := 0.0
		for i := range xLen {
			sum := 0.0
			for _, s := range area.Series {
				if i < len(s.Data) && s.Data[i] != nil {
					sum += *s.Data[i]
				}
			}
			maxSum = max(maxSum, sum)
		}
		minY, maxY = 0.0, maxSum
	case AreaModePercentStacked:
		if yAxis.Min == nil {
			yAxis.Min = new(0.0)
		}
		if yAxis.Max == nil {
			yAxis.Max = new(1.0)
		}
		minY, maxY = 0.0, 1.0
	}
	includeZero := yAxis.Scale.effective() == AxisScaleLinear
	return yAxis, BuildNumericScale(minY, maxY, &yAxis, includeZero, defaultFmt), defaultFmt
}

func drawStandardAreas(sink drawSink, area *AreaSpec, plot Rect, yScale *NumericScale, baseY float64, xCoords []float64, colors []string, bgColor string) {
	fillOp := 0.24
	if area.FillOpacity != nil {
		fillOp = *area.FillOpacity
	}
	for sIdx, s := range area.Series {
		color := colors[sIdx]
		sw := 2.0
		if s.StrokeWidth != nil {
			sw = *s.StrokeWidth
		}
		dash := ""
		if s.Dashed {
			dash = "6,4"
		}
		sink.openGroupWithName("area-series", s.Name)
		segments := splitSeriesRuns(s.Data, xCoords, yScale, plot, area.ConnectNulls)
		for _, seg := range segments {
			if len(seg) >= 2 {
				top := make([][2]float64, len(seg))
				bot := make([][2]float64, len(seg))
				for i, p := range seg {
					top[i] = [2]float64{p.x, p.y}
					bot[i] = [2]float64{p.x, baseY}
				}
				sink.path(buildAreaBandPath(top, bot, area.Interpolation), paintFill(color).withFillOpacity(fillOp))
				sink.path(buildCurvePath(top, area.Interpolation), paintStroke(color, sw).withDash(dash).withRoundCaps())
			}
			if area.ShowPoints || len(seg) == 1 {
				for _, p := range seg {
					sink.circle(p.x, p.y, 3.2, paintFill(color).withStroke(bgColor, 1.2))
				}
			}
		}
		sink.closeGroup()
	}
}

func drawStackedAreas(sink drawSink, area *AreaSpec, mode AreaMode, plot Rect, yScale *NumericScale, xCoords []float64, xLen int, colors []string, bgColor string) [][]float64 {
	fillOp := 0.72
	if area.FillOpacity != nil {
		fillOp = *area.FillOpacity
	}
	totals := make([]float64, xLen)
	for i := range xLen {
		sum := 0.0
		for _, s := range area.Series {
			if i < len(s.Data) && s.Data[i] != nil {
				sum += *s.Data[i]
			}
		}
		totals[i] = sum
	}

	percent := mode == AreaModePercentStacked
	acc := make([]float64, xLen)
	stackedYCoords := make([][]float64, len(area.Series))
	for i := range stackedYCoords {
		stackedYCoords[i] = make([]float64, 0, xLen)
	}

	for sIdx, s := range area.Series {
		color := colors[sIdx]
		sw := 1.6
		if s.StrokeWidth != nil {
			sw = *s.StrokeWidth
		}
		prevLayer := make([][2]float64, 0, xLen)
		nextLayer := make([][2]float64, 0, xLen)
		for i, px := range xCoords {
			raw := 0.0
			if i < len(s.Data) && s.Data[i] != nil {
				raw = *s.Data[i]
			}
			delta := raw
			if percent {
				if totals[i] <= 0.0 {
					delta = 0.0
				} else {
					delta = raw / totals[i]
				}
			}
			yBot := clampFloat(yScale.Map(acc[i], plot.Bottom(), plot.Y), plot.Y, plot.Bottom())
			acc[i] += delta
			yTop := clampFloat(yScale.Map(acc[i], plot.Bottom(), plot.Y), plot.Y, plot.Bottom())
			prevLayer = append(prevLayer, [2]float64{px, yBot})
			nextLayer = append(nextLayer, [2]float64{px, yTop})
			stackedYCoords[sIdx] = append(stackedYCoords[sIdx], yTop)
		}

		sink.openGroupWithName("area-series", s.Name)
		if len(nextLayer) >= 2 {
			sink.path(buildAreaBandPath(nextLayer, prevLayer, area.Interpolation), paintFill(color).withFillOpacity(fillOp))
			sink.path(buildCurvePath(nextLayer, area.Interpolation), paintStroke(color, sw).withRoundCaps())
		}
		if area.ShowPoints || len(nextLayer) == 1 {
			for _, pt := range nextLayer {
				sink.circle(pt[0], pt[1], 3.0, paintFill(color).withStroke(bgColor, 1.2))
			}
		}
		sink.closeGroup()
	}
	return stackedYCoords
}

func buildLineHitMap(
	width, height float64,
	plot Rect,
	categories []string,
	xValues []float64,
	series []LineSeries,
	colors []string,
	xCoords []float64,
	yScale *NumericScale,
	defaultFmt NumberFormat,
	yAxis *AxisSpec,
	stackedY [][]float64,
) ChartHitMap {
	hitMap := NewChartHitMap(width, height)
	hitMap.SetPlot(plot)

	var labels []string
	if len(xValues) > 0 {
		labels = make([]string, len(xValues))
		for i, v := range xValues {
			labels[i] = FormatValue(v, FormatNumber, nil, nil)
		}
	} else {
		labels = append([]string(nil), categories...)
	}
	hitMap.Categories = append([]string(nil), labels...)
	for i, s := range series {
		hitMap.PushSeries(i, s.Name, colors[i])
	}

	bands := buildColumnBands(xCoords, plot, width)
	prevVals := make([]*float64, len(series))

	for idx, b := range bands {
		lbl := ""
		if idx < len(labels) {
			lbl = labels[idx]
		}
		entries := make([]ChartDatumHit, 0, len(series))
		for sIdx, s := range series {
			if idx >= len(s.Data) || s.Data[idx] == nil {
				continue
			}
			val := *s.Data[idx]
			py := clampFloat(yScale.Map(val, plot.Bottom(), plot.Y), plot.Y, plot.Bottom())
			if stackedY != nil && sIdx < len(stackedY) && idx < len(stackedY[sIdx]) {
				py = stackedY[sIdx][idx]
			}
			formattedValue, delta, formattedDelta := formatValueAndDelta(val, prevVals[sIdx], defaultFmt, yAxis)
			v := val
			prevVals[sIdx] = &v
			entries = append(entries, ChartDatumHit{
				SeriesIndex:    sIdx,
				SeriesName:     s.Name,
				Color:          colors[sIdx],
				Value:          &v,
				FormattedValue: formattedValue,
				Delta:          delta,
				FormattedDelta: formattedDelta,
				XNorm:          b.xNorm,
				YNorm:          hitMap.NormY(py),
			})
		}
		hitMap.Columns = append(hitMap.Columns, ChartColumnHit{
			Index:   idx,
			Label:   lbl,
			XNorm:   b.xNorm,
			BandX0:  b.bandX0,
			BandX1:  b.bandX1,
			Entries: entries,
		})
	}
	return hitMap
}

func lineExtent(series []LineSeries) (float64, float64) {
	minV := math.Inf(1)
	maxV := math.Inf(-1)
	for _, s := range series {
		for _, v := range s.Data {
			if v == nil {
				continue
			}
			if *v < minV {
				minV = *v
			}
			if *v > maxV {
				maxV = *v
			}
		}
	}
	if !isFinite(minV) {
		return 0.0, 1.0
	}
	return minV, maxV
}

func computeXCoords(plot Rect, categories []string, xValues []float64, xScale *NumericScale) []float64 {
	if len(xValues) > 0 && xScale != nil {
		coords := make([]float64, len(xValues))
		for i, x := range xValues {
			coords[i] = xScale.Map(x, plot.X, plot.Right())
		}
		return coords
	}
	count := len(categories)
	coords := make([]float64, count)
	for idx := range count {
		coords[idx] = categoryXCenter(plot, idx, count, false)
	}
	return coords
}

func splitSeriesRuns(data []*float64, xCoords []float64, yScale *NumericScale, plot Rect, connectNulls bool) [][]linePoint {
	var runs [][]linePoint
	var current []linePoint

	for idx, valOpt := range data {
		if valOpt != nil {
			px := xCoords[idx]
			py := clampFloat(yScale.Map(*valOpt, plot.Bottom(), plot.Y), plot.Y, plot.Bottom())
			current = append(current, linePoint{x: px, y: py, raw: *valOpt})
		} else if !connectNulls && len(current) > 0 {
			runs = append(runs, current)
			current = nil
		}
	}
	if len(current) > 0 {
		runs = append(runs, current)
	}
	return runs
}

func renderSparkline(spec *ChartSpec, spark *SparklineSpec, ctx drawCtx, sink drawSink) ChartHitMap {
	const sparkPadX = 4.0
	const sparkPadY = 4.0
	titleH := 0.0
	if spec.Title != nil && strings.TrimSpace(*spec.Title) != "" {
		titleH = 14.0
		sink.openGroup("header")
		sink.text(sparkPadX, 11.0, strings.TrimSpace(*spec.Title), newTextStyle(ctx.tokens.textMuted, 10.0).withBold(true))
		sink.closeGroup()
	}

	plot := Rect{
		X:      sparkPadX,
		Y:      sparkPadY + titleH,
		Width:  math.Max(ctx.width-sparkPadX*2.0, 8.0),
		Height: math.Max(ctx.height-sparkPadY*2.0-titleH, 6.0),
	}
	variant := spark.Variant.effective()
	minV, maxV := sparklineDomain(spark, variant)
	mapY := func(v float64) float64 {
		t := (v - minV) / (maxV - minV)
		return plot.Bottom() - t*plot.Height
	}

	if spark.Baseline != nil {
		by := mapY(*spark.Baseline)
		sink.openGroup("baseline")
		sink.line(plot.X, by, plot.Right(), by, paintStroke(ctx.tokens.axis, 0.9).withStrokeOpacity(0.75).withDash("2,2"))
		sink.closeGroup()
	}

	color := ctx.tokens.seriesColor(0, spark.Color, spec.Palette)
	negColor := ctx.tokens.negative
	if spark.NegativeColor != nil {
		negColor = canonicalOr(*spark.NegativeColor)
	}

	sink.openGroup("series")
	switch variant {
	case SparklineBar:
		drawSparkBars(sink, spark, plot, minV, maxV, mapY, color, negColor)
	case SparklineLine, SparklineArea:
		drawSparkLineArea(sink, spark, variant, plot, mapY, color, negColor, ctx.tokens.background)
	}
	sink.closeGroup()

	return buildSparkHitMap(spec, spark, plot, ctx, variant, mapY, color)
}

func sparklineDomain(spark *SparklineSpec, variant SparklineVariant) (minV, maxV float64) {
	minV = math.Inf(1)
	maxV = math.Inf(-1)
	for _, v := range spark.Data {
		if v != nil {
			minV = math.Min(minV, *v)
			maxV = math.Max(maxV, *v)
		}
	}
	if spark.Baseline != nil {
		minV = math.Min(minV, *spark.Baseline)
		maxV = math.Max(maxV, *spark.Baseline)
	}
	if variant == SparklineBar {
		minV = math.Min(minV, 0.0)
		maxV = math.Max(maxV, 0.0)
	}
	if math.Abs(maxV-minV) < 1e-12 {
		minV -= 1.0
		maxV += 1.0
	}
	return minV, maxV
}

func drawSparkBars(sink drawSink, spark *SparklineSpec, plot Rect, minV, maxV float64, mapY func(float64) float64, color, negColor string) {
	slot := plot.Width / float64(len(spark.Data))
	gap := 0.5
	if slot >= 5.0 {
		gap = 1.5
	}
	barW := math.Max(slot-gap, 1.0)
	zeroY := mapY(clampFloat(0.0, minV, maxV))

	for i, valOpt := range spark.Data {
		if valOpt == nil {
			continue
		}
		v := *valOpt
		x := plot.X + float64(i)*slot + gap*0.5
		vy := mapY(v)
		top := math.Min(vy, zeroY)
		h := math.Max(math.Abs(vy-zeroY), 0.8)
		fill := negColor
		end := barRoundBottom
		if v >= 0.0 {
			fill = color
			end = barRoundTop
		}
		sink.path(roundedBarPath(x, top, barW, h, 1.5, end), paintFill(fill))
	}
}

func sparkPointX(plot Rect, i, n int) float64 {
	if n <= 1 {
		return plot.CenterX()
	}
	return plot.X + plot.Width*(float64(i)/float64(n-1))
}

func drawSparkLineArea(sink drawSink, spark *SparklineSpec, variant SparklineVariant, plot Rect, mapY func(float64) float64, color, negColor, bgColor string) {
	n := len(spark.Data)
	var runs [][]linePoint
	var current []linePoint
	var minPt, maxPt *linePoint
	var lastPt *[2]float64

	for i, valOpt := range spark.Data {
		if valOpt == nil {
			if len(current) > 0 {
				runs = append(runs, current)
				current = nil
			}
			continue
		}
		v := *valOpt
		px, py := sparkPointX(plot, i, n), mapY(v)
		pt := linePoint{x: px, y: py, raw: v}
		current = append(current, pt)
		lp := [2]float64{px, py}
		lastPt = &lp
		if minPt == nil || v < minPt.raw {
			cp := pt
			minPt = &cp
		}
		if maxPt == nil || v > maxPt.raw {
			cp := pt
			maxPt = &cp
		}
	}
	if len(current) > 0 {
		runs = append(runs, current)
	}

	for _, seg := range runs {
		if len(seg) >= 2 {
			pts := make([][2]float64, len(seg))
			for i, p := range seg {
				pts[i] = [2]float64{p.x, p.y}
			}
			if variant == SparklineArea {
				bot := make([][2]float64, len(pts))
				for i, p := range pts {
					bot[i] = [2]float64{p[0], plot.Bottom()}
				}
				sink.path(buildAreaBandPath(pts, bot, spark.Interpolation), paintFill(color).withFillOpacity(0.22))
			}
			sink.path(buildCurvePath(pts, spark.Interpolation), paintStroke(color, 1.8).withRoundCaps())
		} else if len(seg) == 1 {
			sink.circle(seg[0].x, seg[0].y, 2.2, paintFill(color))
		}
	}

	if spark.HighlightExtrema {
		if minPt != nil {
			sink.circle(minPt.x, minPt.y, 2.5, paintFill(negColor))
		}
		if maxPt != nil {
			sink.circle(maxPt.x, maxPt.y, 2.5, paintFill(color))
		}
	}
	highlightLast := true
	if spark.HighlightLast != nil {
		highlightLast = *spark.HighlightLast
	}
	if highlightLast && lastPt != nil {
		sink.circle(lastPt[0], lastPt[1], 2.6, paintFill(color).withStroke(bgColor, 1.0))
	}
}

func buildSparkHitMap(spec *ChartSpec, spark *SparklineSpec, plot Rect, ctx drawCtx, variant SparklineVariant, mapY func(float64) float64, color string) ChartHitMap {
	hitMap := NewChartHitMap(ctx.width, ctx.height)
	hitMap.SetPlot(plot)
	seriesName := "Value"
	if spec.Title != nil {
		seriesName = *spec.Title
	}
	hitMap.PushSeries(0, seriesName, color)

	n := len(spark.Data)
	denomN := max(n, 1)
	xCoords := make([]float64, n)
	for i := range n {
		if variant == SparklineBar {
			xCoords[i] = plot.X + (float64(i)+0.5)*(plot.Width/float64(denomN))
		} else {
			xCoords[i] = sparkPointX(plot, i, n)
		}
	}
	bands := buildColumnBands(xCoords, plot, ctx.width)
	defaultAxis := AxisSpec{}
	var prevVal *float64

	for i, valOpt := range spark.Data {
		b := bands[i]
		var entries []ChartDatumHit
		if valOpt != nil {
			v := *valOpt
			py := clampFloat(mapY(v), plot.Y, plot.Bottom())
			formattedValue, delta, formattedDelta := formatValueAndDelta(v, prevVal, FormatNumber, &defaultAxis)
			vc := v
			prevVal = &vc
			entries = append(entries, ChartDatumHit{
				SeriesIndex:    0,
				SeriesName:     seriesName,
				Color:          color,
				Value:          &vc,
				FormattedValue: formattedValue,
				Delta:          delta,
				FormattedDelta: formattedDelta,
				XNorm:          b.xNorm,
				YNorm:          hitMap.NormY(py),
			})
		}
		hitMap.Columns = append(hitMap.Columns, ChartColumnHit{
			Index: i, Label: fmt.Sprintf("#%d", i+1), XNorm: b.xNorm,
			BandX0: b.bandX0, BandX1: b.bandX1, Entries: entries,
		})
	}
	return hitMap
}
