package chart

import "math"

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
		legendItems = append(legendItems, legendItem{
			label:  b.Name,
			color:  c,
			swatch: swatchSquare,
			dashed: false,
		})
		barColors[i] = c
	}

	lineOffset := len(combo.Bars)
	for i, l := range combo.Lines {
		c := ctx.tokens.seriesColor(lineOffset+i, l.Color, spec.Palette)
		legendItems = append(legendItems, legendItem{
			label:  l.Name,
			color:  c,
			swatch: swatchLine,
			dashed: l.Dashed,
		})
		lineColors[i] = c
	}

	defaultLegend := resolvedLegendNone
	if len(legendItems) > 1 {
		defaultLegend = resolvedLegendTop
	}

	chrome := computeChromeLayout(spec, ctx, legendItems, defaultLegend)
	chrome.drawHeader(sink, ctx.tokens)

	barMode := combo.BarMode.effective()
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
				if *v < leftMin {
					leftMin = *v
				}
				if *v > leftMax {
					leftMax = *v
				}
			} else {
				hasRight = true
				if *v < rightMin {
					rightMin = *v
				}
				if *v > rightMax {
					rightMax = *v
				}
			}
		}
	}
	if !isFinite(leftMin) {
		leftMin = 0.0
		leftMax = 1.0
	}

	defaultLeftFmt := FormatNumber
	if barMode == BarModePercentStacked && len(combo.Bars) > 0 {
		defaultLeftFmt = FormatPercent
	}
	yAxis := spec.YAxis
	if barMode == BarModePercentStacked && len(combo.Bars) > 0 {
		if yAxis.Min == nil {
			yAxis.Min = FloatPtr(0.0)
		}
		if yAxis.Max == nil {
			yAxis.Max = FloatPtr(1.0)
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

	showPoints := combo.shouldShowPoints()
	if len(combo.Lines) > 0 {
		count := len(combo.Categories)
		xCoords := make([]float64, count)
		for idx := 0; idx < count; idx++ {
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
			scale := &yScale
			axisSpec := &yAxis
			if line.effectiveAxis() == ValueAxisRight {
				if y2Scale != nil {
					scale = y2Scale
				}
				axisSpec = &spec.Y2Axis
			}

			sink.openGroupWithName("line-series", line.Name)
			segments := splitSeriesRuns(line.Data, xCoords, scale, plot, false)
			for _, seg := range segments {
				if len(seg) >= 2 {
					pts := make([][2]float64, len(seg))
					for i, p := range seg {
						pts[i] = [2]float64{p.x, p.y}
					}
					d := buildCurvePath(pts, combo.Interpolation)
					sink.path(d, paintStroke(color, sw).withDash(dash).withRoundCaps())
				}
				for _, p := range seg {
					if showPoints || len(seg) == 1 {
						sink.circle(p.x, p.y, 3.6, paintFill(color).withStroke(ctx.tokens.background, 1.5))
					}
					if combo.ShowValues {
						txt := FormatValue(p.raw, axisSpec.Format, axisSpec.CurrencySymbol, axisSpec.Decimals)
						labels = append(labels, comboLineLabel{
							x:     p.x,
							y:     math.Max(p.y-8.0, plot.Y+8.0),
							txt:   txt,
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

	drawLeftYAxis(sink, plot, chrome.content.X, &yScale, &yAxis, ctx.tokens)
	if y2Scale != nil {
		drawRightYAxis(sink, plot, chrome.content.Right(), y2Scale, &spec.Y2Axis, ctx.tokens)
	}
	if xPlan != nil {
		drawCategoryXAxis(sink, plot, combo.Categories, xPlan, &spec.XAxis, true, ctx)
	}

	drawAnnotationsFront(sink, plot, spec.Annotations, &annScales, ctx)
	chrome.drawLegend(sink, ctx.tokens)

	hitMap := NewChartHitMap(ctx.width, ctx.height)
	hitMap.SetPlot(plot)
	hitMap.Categories = append([]string(nil), combo.Categories...)
	for i, b := range combo.Bars {
		hitMap.PushSeries(i, b.Name, barColors[i])
	}
	for i, l := range combo.Lines {
		hitMap.PushSeries(lineOffset+i, l.Name, lineColors[i])
	}

	count := len(combo.Categories)
	xCenters := make([]float64, count)
	for idx := 0; idx < count; idx++ {
		xCenters[idx] = categoryXCenter(plot, idx, count, true)
	}
	bands := buildColumnBands(xCenters, plot, ctx.width)
	prevBar := make([]*float64, len(combo.Bars))
	prevLine := make([]*float64, len(combo.Lines))

	for cIdx, cat := range combo.Categories {
		b := bands[cIdx]
		entries := make([]ChartDatumHit, 0, len(combo.Bars)+len(combo.Lines))
		for sIdx, bs := range combo.Bars {
			rec := findBarRecord(barRecords, sIdx, cIdx)
			if rec == nil {
				continue
			}
			formattedValue, delta, formattedDelta := formatValueAndDelta(rec.val, prevBar[sIdx], defaultLeftFmt, &yAxis)
			v := rec.val
			prevBar[sIdx] = &v
			nr := NormRectFromSVG(rec.rect, ctx.width, ctx.height)
			entries = append(entries, ChartDatumHit{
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
		for lIdx, ls := range combo.Lines {
			if cIdx >= len(ls.Data) || ls.Data[cIdx] == nil {
				continue
			}
			val := *ls.Data[cIdx]
			scale := &yScale
			axisSpec := &yAxis
			if ls.effectiveAxis() == ValueAxisRight {
				if y2Scale != nil {
					scale = y2Scale
				}
				axisSpec = &spec.Y2Axis
			}
			py := clampFloat(scale.Map(val, plot.Bottom(), plot.Y), plot.Y, plot.Bottom())
			formattedValue, delta, formattedDelta := formatValueAndDelta(val, prevLine[lIdx], FormatNumber, axisSpec)
			v := val
			prevLine[lIdx] = &v
			entries = append(entries, ChartDatumHit{
				SeriesIndex:    lineOffset + lIdx,
				SeriesName:     ls.Name,
				Color:          lineColors[lIdx],
				Value:          &v,
				FormattedValue: formattedValue,
				Delta:          delta,
				FormattedDelta: formattedDelta,
				XNorm:          b.xNorm,
				YNorm:          hitMap.NormY(py),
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
	return hitMap
}
