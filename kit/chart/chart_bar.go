package chart

import "math"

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
			axis.Min = FloatPtr(0.0)
		}
		if axis.Max == nil {
			axis.Max = FloatPtr(1.0)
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
	for i := 0; i < count; i++ {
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
		for idx := 0; idx < catCount; idx++ {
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
	fmtKind := style.axis.Format.effective()
	if fmtKind == FormatNumber {
		fmtKind = style.defaultFmt.effective()
	}

	var slotSpan, catOrigin, valStart, valEnd, valMin, valMax, stackedMaxThick, labelMinLen float64
	var posRound, negRound barRoundEnd
	if orientation == BarHorizontal {
		slotSpan = plot.Height / float64(catCount)
		catOrigin = plot.Y
		valStart = plot.X
		valEnd = plot.Right()
		valMin = plot.X
		valMax = plot.Right()
		stackedMaxThick = 48.0
		labelMinLen = 24.0
		posRound = barRoundRight
		negRound = barRoundLeft
	} else {
		slotSpan = plot.Width / float64(catCount)
		catOrigin = plot.X
		valStart = plot.Bottom()
		valEnd = plot.Y
		valMin = plot.Y
		valMax = plot.Bottom()
		stackedMaxThick = 72.0
		labelMinLen = 14.0
		posRound = barRoundTop
		negRound = barRoundBottom
	}

	barRect := func(cross, valPos, thick, length float64) (float64, float64, float64, float64) {
		if orientation == BarHorizontal {
			return valPos, cross, length, thick
		}
		return cross, valPos, thick, length
	}
	barCenter := func(cross, thick, valPos float64) (float64, float64) {
		if orientation == BarHorizontal {
			return valPos, cross + thick*0.5
		}
		return cross + thick*0.5, valPos
	}

	groupSpan := math.Max(slotSpan*0.72, 2.0)
	baselineVal := clampFloat(0.0, scale.DomainMin, scale.DomainMax)
	if scale.Scale.effective() == AxisScaleLog {
		baselineVal = scale.DomainMin
	}
	baselinePx := scale.Map(baselineVal, valStart, valEnd)

	sink.openGroup("series")
	var labels []barLabel

	switch style.mode.effective() {
	case BarModeGrouped:
		n := len(series)
		gap := 0.0
		if n > 1 {
			gap = clampFloat(groupSpan*0.08, 1.0, 4.0)
		}
		barThick := math.Max((groupSpan-gap*float64(n-1))/float64(n), 1.5)
		totalSpan := barThick*float64(n) + gap*float64(n-1)

		for sIdx, s := range series {
			sink.openGroupWithName("bar-series", s.Name)
			for cIdx, valOpt := range s.Data {
				if valOpt == nil {
					continue
				}
				val := *valOpt
				slotOffset := catOrigin + float64(cIdx)*slotSpan + (slotSpan-totalSpan)*0.5
				cross := slotOffset + float64(sIdx)*(barThick+gap)
				vPx := clampFloat(scale.Map(val, valStart, valEnd), valMin, valMax)
				startPx := math.Min(vPx, baselinePx)
				length := math.Abs(vPx - baselinePx)
				if length > 0.05 {
					end := negRound
					if val >= baselineVal {
						end = posRound
					}
					rx, ry, rw, rh := barRect(cross, startPx, barThick, length)
					d := roundedBarPath(rx, ry, rw, rh, style.radius, end)
					sink.path(d, paintFill(style.colors[sIdx]))
				}
				if records != nil {
					rx, ry, rw, rh := barRect(cross, startPx, barThick, length)
					ax, ay := barCenter(cross, barThick, vPx)
					*records = append(*records, barHitRecord{
						seriesIdx: sIdx,
						catIdx:    cIdx,
						val:       val,
						anchorX:   ax,
						anchorY:   ay,
						rect:      Rect{X: rx, Y: ry, Width: rw, Height: rh},
					})
				}
				if style.showValues {
					txt := FormatValue(val, fmtKind, style.axis.CurrencySymbol, style.axis.Decimals)
					lx, ly := barCenter(cross, barThick, vPx)
					labels = append(labels, barLabel{
						lx:       lx,
						ly:       ly,
						text:     txt,
						positive: val >= baselineVal,
						fill:     tokens.textMuted,
					})
				}
			}
			sink.closeGroup()
		}

	case BarModeStacked, BarModePercentStacked:
		barThick := clampFloat(slotSpan*0.62, 2.0, stackedMaxThick)
		totals := make([]float64, catCount)
		for c := 0; c < catCount; c++ {
			sum := 0.0
			for _, s := range series {
				if c < len(s.Data) && s.Data[c] != nil && *s.Data[c] > 0.0 {
					sum += *s.Data[c]
				}
			}
			totals[c] = sum
		}

		lastPos := make([]int, catCount)
		lastNeg := make([]int, catCount)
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

		accPos := make([]float64, catCount)
		accNeg := make([]float64, catCount)

		for sIdx, s := range series {
			insideInk := tokens.concreteSeriesRGB(sIdx, s.Color, style.specPalette).ContrastInk("#1c1917", "#fcfcfb")
			sink.openGroupWithName("bar-series", s.Name)
			for cIdx, valOpt := range s.Data {
				if valOpt == nil {
					continue
				}
				raw := *valOpt
				val := raw
				if style.mode.effective() == BarModePercentStacked {
					if totals[cIdx] <= 0.0 {
						val = 0.0
					} else {
						val = raw / totals[cIdx]
					}
				}
				if math.Abs(val) < 1e-12 {
					continue
				}
				var start, endVal float64
				roundEnd := barRoundNone
				if val >= 0.0 {
					start = accPos[cIdx]
					accPos[cIdx] += val
					endVal = accPos[cIdx]
					if lastPos[cIdx] == sIdx {
						roundEnd = posRound
					}
				} else {
					start = accNeg[cIdx]
					accNeg[cIdx] += val
					endVal = accNeg[cIdx]
					if lastNeg[cIdx] == sIdx {
						roundEnd = negRound
					}
				}

				p0 := clampFloat(scale.Map(start, valStart, valEnd), valMin, valMax)
				p1 := clampFloat(scale.Map(endVal, valStart, valEnd), valMin, valMax)
				startPx := math.Min(p0, p1)
				length := math.Abs(p1 - p0)
				cross := catOrigin + float64(cIdx)*slotSpan + (slotSpan-barThick)*0.5
				if length > 0.05 {
					rx, ry, rw, rh := barRect(cross, startPx, barThick, length)
					d := roundedBarPath(rx, ry, rw, rh, style.radius, roundEnd)
					sink.path(d, paintFill(style.colors[sIdx]))
				}
				if records != nil {
					rx, ry, rw, rh := barRect(cross, startPx, barThick, length)
					edgePx := p0
					if val >= 0.0 {
						edgePx = p1
					}
					ax, ay := barCenter(cross, barThick, edgePx)
					*records = append(*records, barHitRecord{
						seriesIdx: sIdx,
						catIdx:    cIdx,
						val:       val,
						anchorX:   ax,
						anchorY:   ay,
						rect:      Rect{X: rx, Y: ry, Width: rw, Height: rh},
					})
				}
				if style.showValues && length >= labelMinLen {
					txt := FormatValue(val, fmtKind, style.axis.CurrencySymbol, style.axis.Decimals)
					lx, ly := barCenter(cross, barThick, startPx+length*0.5)
					labels = append(labels, barLabel{
						lx:       lx,
						ly:       ly,
						text:     txt,
						positive: true,
						fill:     insideInk,
					})
				}
			}
			sink.closeGroup()
		}
	}
	sink.closeGroup()

	if style.showValues && len(labels) > 0 {
		sink.openGroup("data-labels")
		isStacked := style.mode.effective() == BarModeStacked || style.mode.effective() == BarModePercentStacked
		for _, lbl := range labels {
			var tx, ty float64
			var anchor textAnchor
			var baseline dominantBaseline
			if isStacked {
				tx, ty = lbl.lx, lbl.ly
				anchor = textAnchorMiddle
				baseline = baselineCentral
			} else if orientation == BarHorizontal {
				ty = lbl.ly
				baseline = baselineCentral
				if lbl.positive {
					tx = lbl.lx + 4.0
					anchor = textAnchorStart
				} else {
					tx = lbl.lx - 4.0
					anchor = textAnchorEnd
				}
			} else {
				tx = lbl.lx
				anchor = textAnchorMiddle
				if lbl.positive {
					ty = math.Max(lbl.ly-4.0, plot.Y+8.0)
					baseline = baselineAuto
				} else {
					ty = math.Min(lbl.ly+4.0, plot.Bottom()-4.0)
					baseline = baselineHanging
				}
			}
			sink.text(tx, ty, lbl.text, newTextStyle(lbl.fill, dataLabelFont).withBold(isStacked).withAnchor(anchor).withBaseline(baseline))
		}
		sink.closeGroup()
	}
}
