package chart

import (
	"fmt"
	"math"
	"strings"
)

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
			cat := fmt.Sprintf("x: %s", xStr)
			if pt.Label != nil && strings.TrimSpace(*pt.Label) != "" {
				cat = *pt.Label
			}
			var delta *float64
			var formattedDelta *string
			if pt.Size != nil {
				sz := *pt.Size
				delta = &sz
				fd := fmt.Sprintf("size: %s", FormatValue(sz, FormatNumber, nil, nil))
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
