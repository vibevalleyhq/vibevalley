package chart

import "math"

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
		for i := 0; i < xLen; i++ {
			sum := 0.0
			for _, s := range area.Series {
				if i < len(s.Data) && s.Data[i] != nil {
					sum += *s.Data[i]
				}
			}
			if sum > maxSum {
				maxSum = sum
			}
		}
		minY, maxY = 0.0, maxSum
	case AreaModePercentStacked:
		if yAxis.Min == nil {
			yAxis.Min = FloatPtr(0.0)
		}
		if yAxis.Max == nil {
			yAxis.Max = FloatPtr(1.0)
		}
		minY, maxY = 0.0, 1.0
	}

	includeZero := yAxis.Scale.effective() == AxisScaleLinear
	yScale := BuildNumericScale(minY, maxY, &yAxis, includeZero, defaultFmt)

	var xScale *NumericScale
	if len(area.XValues) > 0 {
		lo := math.Inf(1)
		hi := math.Inf(-1)
		for _, x := range area.XValues {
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

	var stackedYCoords [][]float64
	if mode == AreaModeStacked || mode == AreaModePercentStacked {
		stackedYCoords = make([][]float64, len(area.Series))
		for i := range stackedYCoords {
			stackedYCoords[i] = make([]float64, 0, xLen)
		}
	}

	sink.openGroup("series")
	switch mode {
	case AreaModeStandard:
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
			segments := splitSeriesRuns(s.Data, xCoords, &yScale, plot, area.ConnectNulls)
			for _, seg := range segments {
				if len(seg) >= 2 {
					top := make([][2]float64, len(seg))
					bot := make([][2]float64, len(seg))
					for i, p := range seg {
						top[i] = [2]float64{p.x, p.y}
						bot[i] = [2]float64{p.x, baseY}
					}
					areaD := buildAreaBandPath(top, bot, area.Interpolation)
					sink.path(areaD, paintFill(color).withFillOpacity(fillOp))
					strokeD := buildCurvePath(top, area.Interpolation)
					sink.path(strokeD, paintStroke(color, sw).withDash(dash).withRoundCaps())
				}
				for _, p := range seg {
					if area.ShowPoints || len(seg) == 1 {
						sink.circle(p.x, p.y, 3.2, paintFill(color).withStroke(ctx.tokens.background, 1.2))
					}
				}
			}
			sink.closeGroup()
		}

	case AreaModeStacked, AreaModePercentStacked:
		fillOp := 0.72
		if area.FillOpacity != nil {
			fillOp = *area.FillOpacity
		}
		totals := make([]float64, xLen)
		for i := 0; i < xLen; i++ {
			sum := 0.0
			for _, s := range area.Series {
				if i < len(s.Data) && s.Data[i] != nil {
					sum += *s.Data[i]
				}
			}
			totals[i] = sum
		}

		acc := make([]float64, xLen)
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
				if mode == AreaModePercentStacked {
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
				if stackedYCoords != nil {
					stackedYCoords[sIdx] = append(stackedYCoords[sIdx], yTop)
				}
			}

			sink.openGroupWithName("area-series", s.Name)
			if len(nextLayer) >= 2 {
				areaD := buildAreaBandPath(nextLayer, prevLayer, area.Interpolation)
				sink.path(areaD, paintFill(color).withFillOpacity(fillOp))
				strokeD := buildCurvePath(nextLayer, area.Interpolation)
				sink.path(strokeD, paintStroke(color, sw).withRoundCaps())
			}
			if area.ShowPoints || len(nextLayer) == 1 {
				for _, pt := range nextLayer {
					sink.circle(pt[0], pt[1], 3.0, paintFill(color).withStroke(ctx.tokens.background, 1.2))
				}
			}
			sink.closeGroup()
		}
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
	for idx := 0; idx < count; idx++ {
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
