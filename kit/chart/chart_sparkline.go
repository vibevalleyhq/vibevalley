package chart

import (
	"fmt"
	"math"
	"strings"
)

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

	minV := math.Inf(1)
	maxV := math.Inf(-1)
	for _, v := range spark.Data {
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
	if spark.Baseline != nil {
		if *spark.Baseline < minV {
			minV = *spark.Baseline
		}
		if *spark.Baseline > maxV {
			maxV = *spark.Baseline
		}
	}
	variant := spark.Variant.effective()
	if variant == SparklineBar {
		if 0.0 < minV {
			minV = 0.0
		}
		if 0.0 > maxV {
			maxV = 0.0
		}
	}
	if math.Abs(maxV-minV) < 1e-12 {
		minV -= 1.0
		maxV += 1.0
	}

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

	n := len(spark.Data)

	sink.openGroup("series")
	switch variant {
	case SparklineBar:
		slot := plot.Width / float64(n)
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
			d := roundedBarPath(x, top, barW, h, 1.5, end)
			sink.path(d, paintFill(fill))
		}

	case SparklineLine, SparklineArea:
		var runs [][]linePoint
		var current []linePoint
		var minPt, maxPt *linePoint
		var lastPt *[2]float64

		for i, valOpt := range spark.Data {
			if valOpt != nil {
				v := *valOpt
				px := plot.CenterX()
				if n > 1 {
					px = plot.X + plot.Width*(float64(i)/float64(n-1))
				}
				py := mapY(v)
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
			} else if len(current) > 0 {
				runs = append(runs, current)
				current = nil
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
					areaD := buildAreaBandPath(pts, bot, spark.Interpolation)
					sink.path(areaD, paintFill(color).withFillOpacity(0.22))
				}
				lineD := buildCurvePath(pts, spark.Interpolation)
				sink.path(lineD, paintStroke(color, 1.8).withRoundCaps())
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
			sink.circle(lastPt[0], lastPt[1], 2.6, paintFill(color).withStroke(ctx.tokens.background, 1.0))
		}
	}
	sink.closeGroup()

	hitMap := NewChartHitMap(ctx.width, ctx.height)
	hitMap.SetPlot(plot)
	seriesName := "Value"
	if spec.Title != nil {
		seriesName = *spec.Title
	}
	hitMap.PushSeries(0, seriesName, color)

	xCoords := make([]float64, n)
	denomN := n
	if denomN < 1 {
		denomN = 1
	}
	for i := 0; i < n; i++ {
		if variant == SparklineBar {
			xCoords[i] = plot.X + (float64(i)+0.5)*(plot.Width/float64(denomN))
		} else {
			if n <= 1 {
				xCoords[i] = plot.CenterX()
			} else {
				xCoords[i] = plot.X + plot.Width*(float64(i)/float64(n-1))
			}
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
			Index:   i,
			Label:   fmt.Sprintf("#%d", i+1),
			XNorm:   b.xNorm,
			BandX0:  b.bandX0,
			BandX1:  b.bandX1,
			Entries: entries,
		})
	}
	return hitMap
}
