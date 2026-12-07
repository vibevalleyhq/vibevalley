package chart

import (
	"fmt"
	"math"
	"sort"
)

func defaultHistogramYFormat(mode HistogramMode) NumberFormat {
	if mode.effective() == HistogramPercent {
		return FormatPercent
	}
	return FormatNumber
}

// ComputeBoxStats computes Tukey five-number summary, 1.5*IQR whiskers, outliers, and mean from raw samples.
func ComputeBoxStats(samples []float64) BoxStats {
	sorted := make([]float64, 0, len(samples))
	for _, v := range samples {
		if isFinite(v) {
			sorted = append(sorted, v)
		}
	}
	sort.Float64s(sorted)
	if len(sorted) == 0 {
		return BoxStats{Mean: FloatPtr(0.0)}
	}

	q1 := percentileSorted(sorted, 0.25)
	median := percentileSorted(sorted, 0.50)
	q3 := percentileSorted(sorted, 0.75)
	iqr := q3 - q1
	lowerFence := q1 - 1.5*iqr
	upperFence := q3 + 1.5*iqr

	whiskerLow := sorted[0]
	for _, v := range sorted {
		if v >= lowerFence {
			whiskerLow = v
			break
		}
	}
	whiskerHigh := sorted[len(sorted)-1]
	for i := len(sorted) - 1; i >= 0; i-- {
		if sorted[i] <= upperFence {
			whiskerHigh = sorted[i]
			break
		}
	}

	var outliers []float64
	sum := 0.0
	for _, v := range sorted {
		sum += v
		if v < whiskerLow || v > whiskerHigh {
			outliers = append(outliers, v)
		}
	}
	mean := sum / float64(len(sorted))

	return BoxStats{
		Min:      whiskerLow,
		Q1:       q1,
		Median:   median,
		Q3:       q3,
		Max:      whiskerHigh,
		Outliers: outliers,
		Mean:     &mean,
	}
}

func percentileSorted(sorted []float64, p float64) float64 {
	if len(sorted) == 1 {
		return sorted[0]
	}
	idx := clampFloat(p, 0.0, 1.0) * float64(len(sorted)-1)
	lo := int(math.Floor(idx))
	hi := int(math.Ceil(idx))
	if lo == hi {
		return sorted[lo]
	}
	frac := idx - float64(lo)
	return sorted[lo] + (sorted[hi]-sorted[lo])*frac
}

type resolvedBoxGroup struct {
	label string
	stats BoxStats
	color string
}

func renderBoxplot(spec *ChartSpec, bp *BoxplotSpec, ctx drawCtx, sink drawSink) ChartHitMap {
	chrome := computeChromeLayout(spec, ctx, nil, resolvedLegendNone)
	chrome.drawHeader(sink, ctx.tokens)
	hitMap := NewChartHitMap(ctx.width, ctx.height)

	resolved := make([]resolvedBoxGroup, len(bp.Groups))
	labels := make([]string, len(bp.Groups))
	minV := math.Inf(1)
	maxV := math.Inf(-1)

	for i, g := range bp.Groups {
		var st BoxStats
		switch {
		case len(g.Samples) > 0:
			st = ComputeBoxStats(g.Samples)
		case g.Stats != nil:
			st = *g.Stats
		default:
			st = ComputeBoxStats(nil)
		}
		color := ctx.tokens.seriesColor(i, g.Color, spec.Palette)
		resolved[i] = resolvedBoxGroup{label: g.Label, stats: st, color: color}
		labels[i] = g.Label

		if st.Min < minV {
			minV = st.Min
		}
		if st.Max > maxV {
			maxV = st.Max
		}
		for _, o := range st.Outliers {
			if o < minV {
				minV = o
			}
			if o > maxV {
				maxV = o
			}
		}
	}

	switch bp.Orientation.effective() {
	case BarVertical:
		yScale := BuildNumericScale(minV, maxV, &spec.YAxis, false, FormatNumber)
		axes := cartesianAxes{
			xAxis:       &spec.XAxis,
			yAxis:       &spec.YAxis,
			yScale:      &yScale,
			xCategories: labels,
			hasXCat:     true,
		}
		plot, xPlan := computeCartesianPlot(chrome.content, &axes, ctx.measurer)
		hitMap.SetPlot(plot)
		hitMap.Categories = append([]string(nil), labels...)
		annScales := annotationScales{
			xMap:  xAxisMapping{categories: labels, centerInSlot: true},
			yLeft: &yScale,
		}

		drawYGridlines(sink, plot, &yScale, &spec.YAxis, ctx.tokens)
		drawAnnotationsBack(sink, plot, spec.Annotations, &annScales, ctx.tokens)

		count := len(resolved)
		denomCount := count
		if denomCount < 1 {
			denomCount = 1
		}
		slotW := plot.Width / float64(denomCount)
		boxW := clampFloat(slotW*0.46, 10.0, 56.0)
		capW := boxW * 0.55

		sink.openGroup("series")
		for idx, g := range resolved {
			st := g.stats
			color := g.color
			cx := categoryXCenter(plot, idx, count, true)
			yMin := clampFloat(yScale.Map(st.Min, plot.Bottom(), plot.Y), plot.Y, plot.Bottom())
			yQ1 := clampFloat(yScale.Map(st.Q1, plot.Bottom(), plot.Y), plot.Y, plot.Bottom())
			yMed := clampFloat(yScale.Map(st.Median, plot.Bottom(), plot.Y), plot.Y, plot.Bottom())
			yQ3 := clampFloat(yScale.Map(st.Q3, plot.Bottom(), plot.Y), plot.Y, plot.Bottom())
			yMax := clampFloat(yScale.Map(st.Max, plot.Bottom(), plot.Y), plot.Y, plot.Bottom())

			sink.openGroupWithName("boxplot-group", g.label)
			sink.line(cx, yMax, cx, yQ3, paintStroke(color, 1.5))
			sink.line(cx, yQ1, cx, yMin, paintStroke(color, 1.5))
			sink.line(cx-capW*0.5, yMax, cx+capW*0.5, yMax, paintStroke(color, 1.5))
			sink.line(cx-capW*0.5, yMin, cx+capW*0.5, yMin, paintStroke(color, 1.5))

			boxTop := math.Min(yQ3, yQ1)
			boxH := math.Max(math.Abs(yQ1-yQ3), 1.0)
			sink.rect(cx-boxW*0.5, boxTop, boxW, boxH, 2.5, true, paintFill(color).withFillOpacity(0.24).withStroke(color, 1.6))
			sink.line(cx-boxW*0.5, yMed, cx+boxW*0.5, yMed, paintStroke(color, 2.4))

			iqrStr := fmt.Sprintf("Q1–Q3: %s–%s",
				FormatValue(st.Q1, spec.YAxis.Format, spec.YAxis.CurrencySymbol, spec.YAxis.Decimals),
				FormatValue(st.Q3, spec.YAxis.Format, spec.YAxis.CurrencySymbol, spec.YAxis.Decimals),
			)
			nr := hitMap.NormRect(cx-boxW*0.5, math.Min(yMax, yMin), boxW, math.Max(math.Abs(yMin-yMax), boxH))
			hitMap.Points = append(hitMap.Points, ChartPointHit{
				SeriesIndex:    0,
				SeriesName:     "Median",
				Category:       g.label,
				Color:          color,
				Value:          st.Median,
				FormattedValue: FormatValue(st.Median, spec.YAxis.Format, spec.YAxis.CurrencySymbol, spec.YAxis.Decimals),
				FormattedDelta: &iqrStr,
				XNorm:          hitMap.NormX(cx),
				YNorm:          hitMap.NormY(yMed),
				RectNorm:       &nr,
			})

			if bp.ShowMean && st.Mean != nil {
				ym := clampFloat(yScale.Map(*st.Mean, plot.Bottom(), plot.Y), plot.Y, plot.Bottom())
				const r = 4.0
				sink.polygon([][2]float64{{cx, ym - r}, {cx + r, ym}, {cx, ym + r}, {cx - r, ym}}, paintFill(ctx.tokens.background).withStroke(color, 1.6))
			}

			for _, o := range st.Outliers {
				yo := clampFloat(yScale.Map(o, plot.Bottom(), plot.Y), plot.Y, plot.Bottom())
				sink.circle(cx, yo, 3.2, paintFill(ctx.tokens.background).withStroke(color, 1.5))
			}
			sink.closeGroup()
		}
		sink.closeGroup()

		drawLeftYAxis(sink, plot, chrome.content.X, &yScale, &spec.YAxis, ctx.tokens)
		if xPlan != nil {
			drawCategoryXAxis(sink, plot, labels, xPlan, &spec.XAxis, true, ctx)
		}
		drawAnnotationsFront(sink, plot, spec.Annotations, &annScales, ctx)

	case BarHorizontal:
		xScale := BuildNumericScale(minV, maxV, &spec.XAxis, false, FormatNumber)
		plot, maxCatPx := computeHorizontalPlot(chrome.content, &spec.XAxis, &spec.YAxis, labels, ctx.measurer)
		hitMap.SetPlot(plot)
		hitMap.Categories = append([]string(nil), labels...)

		drawXGridlines(sink, plot, &xScale, &spec.XAxis, true, ctx.tokens)
		lblMax := float64(len(labels))
		if lblMax < 1.0 {
			lblMax = 1.0
		}
		dummyY := BuildNumericScale(0.0, lblMax, &spec.YAxis, true, FormatNumber)
		annScales := annotationScales{
			xMap:  xAxisMapping{numericScale: &xScale},
			yLeft: &dummyY,
		}
		drawAnnotationsBack(sink, plot, spec.Annotations, &annScales, ctx.tokens)

		count := len(resolved)
		denomCount := count
		if denomCount < 1 {
			denomCount = 1
		}
		slotH := plot.Height / float64(denomCount)
		boxH := clampFloat(slotH*0.46, 10.0, 42.0)
		capH := boxH * 0.55

		sink.openGroup("series")
		for idx, g := range resolved {
			st := g.stats
			color := g.color
			cy := plot.Y + (float64(idx)+0.5)*slotH
			xMin := clampFloat(xScale.Map(st.Min, plot.X, plot.Right()), plot.X, plot.Right())
			xQ1 := clampFloat(xScale.Map(st.Q1, plot.X, plot.Right()), plot.X, plot.Right())
			xMed := clampFloat(xScale.Map(st.Median, plot.X, plot.Right()), plot.X, plot.Right())
			xQ3 := clampFloat(xScale.Map(st.Q3, plot.X, plot.Right()), plot.X, plot.Right())
			xMax := clampFloat(xScale.Map(st.Max, plot.X, plot.Right()), plot.X, plot.Right())

			sink.openGroupWithName("boxplot-group", g.label)
			sink.line(xMin, cy, xQ1, cy, paintStroke(color, 1.5))
			sink.line(xQ3, cy, xMax, cy, paintStroke(color, 1.5))
			sink.line(xMin, cy-capH*0.5, xMin, cy+capH*0.5, paintStroke(color, 1.5))
			sink.line(xMax, cy-capH*0.5, xMax, cy+capH*0.5, paintStroke(color, 1.5))

			left := math.Min(xQ1, xQ3)
			w := math.Max(math.Abs(xQ3-xQ1), 1.0)
			sink.rect(left, cy-boxH*0.5, w, boxH, 2.5, true, paintFill(color).withFillOpacity(0.24).withStroke(color, 1.6))
			sink.line(xMed, cy-boxH*0.5, xMed, cy+boxH*0.5, paintStroke(color, 2.4))

			nr := hitMap.NormRect(math.Min(xMin, xMax), cy-boxH*0.5, math.Max(math.Abs(xMax-xMin), w), boxH)
			hitMap.Points = append(hitMap.Points, ChartPointHit{
				SeriesIndex:    0,
				SeriesName:     "Median",
				Category:       g.label,
				Color:          color,
				Value:          st.Median,
				FormattedValue: FormatValue(st.Median, spec.XAxis.Format, spec.XAxis.CurrencySymbol, spec.XAxis.Decimals),
				XNorm:          hitMap.NormX(xMed),
				YNorm:          hitMap.NormY(cy),
				RectNorm:       &nr,
			})

			if bp.ShowMean && st.Mean != nil {
				xm := clampFloat(xScale.Map(*st.Mean, plot.X, plot.Right()), plot.X, plot.Right())
				const r = 4.0
				sink.polygon([][2]float64{{xm, cy - r}, {xm + r, cy}, {xm, cy + r}, {xm - r, cy}}, paintFill(ctx.tokens.background).withStroke(color, 1.6))
			}

			for _, o := range st.Outliers {
				xo := clampFloat(xScale.Map(o, plot.X, plot.Right()), plot.X, plot.Right())
				sink.circle(xo, cy, 3.2, paintFill(ctx.tokens.background).withStroke(color, 1.5))
			}
			sink.closeGroup()
		}
		sink.closeGroup()

		drawCategoryYAxis(sink, plot, chrome.content.X, labels, maxCatPx, &spec.YAxis, ctx)
		drawNumericXAxis(sink, plot, &xScale, &spec.XAxis, ctx)
		drawAnnotationsFront(sink, plot, spec.Annotations, &annScales, ctx)
	}

	return hitMap
}

// HistogramBin is a single computed histogram bin.
type HistogramBin struct {
	X0     float64
	X1     float64
	Count  int
	Height float64
}

// ComputeHistogramBins bins values into histogram bars using explicit edges, explicit bin count,
// or Freedman-Diaconis / Sturges auto-binning snapped to Heckbert nice numbers.
func ComputeHistogramBins(values []float64, explicitBins *int, explicitEdges []float64, mode HistogramMode) []HistogramBin {
	sorted := make([]float64, 0, len(values))
	for _, v := range values {
		if isFinite(v) {
			sorted = append(sorted, v)
		}
	}
	sort.Float64s(sorted)
	if len(sorted) == 0 {
		return nil
	}

	var edges []float64
	if len(explicitEdges) > 0 {
		edges = append([]float64(nil), explicitEdges...)
	} else {
		minV := sorted[0]
		maxV := sorted[len(sorted)-1]
		lo, hi := minV, maxV
		if math.Abs(maxV-minV) < 1e-12 {
			lo = minV - 0.5
			hi = maxV + 0.5
		}

		var binCount int
		if explicitBins != nil {
			binCount = *explicitBins
			if binCount < 1 {
				binCount = 1
			}
			if binCount > 200 {
				binCount = 200
			}
			step := (hi - lo) / float64(binCount)
			edges = make([]float64, binCount+1)
			for i := 0; i <= binCount; i++ {
				edges[i] = lo + float64(i)*step
			}
			edges[len(edges)-1] = hi
		} else {
			binCount = autoBinCount(sorted)
			step := NiceNumber((hi-lo)/float64(binCount), true)
			start := math.Floor(lo/step) * step
			end := math.Ceil(hi/step) * step
			count := int(math.Round((end - start) / step))
			if count < 1 {
				count = 1
			}
			if count > 200 {
				count = 200
			}
			edges = make([]float64, count+1)
			for i := 0; i <= count; i++ {
				edges[i] = start + float64(i)*step
			}
			if edges[len(edges)-1] < hi {
				edges[len(edges)-1] = hi
			}
		}
	}

	if len(edges) < 2 {
		return nil
	}
	nBins := len(edges) - 1
	counts := make([]int, nBins)
	tol := 1e-12 * math.Max(math.Abs(edges[nBins]-edges[0]), 1.0)
	for _, v := range sorted {
		if v < edges[0]-tol || v > edges[nBins]+tol {
			continue
		}
		if v >= edges[nBins]-tol {
			counts[nBins-1]++
			continue
		}
		// Partition point where edges[pos] > v.
		pos := sort.Search(len(edges), func(i int) bool { return edges[i] > v })
		bin := pos - 1
		if bin < 0 {
			bin = 0
		}
		if bin >= nBins {
			bin = nBins - 1
		}
		counts[bin]++
	}

	total := float64(len(sorted))
	effMode := mode.effective()
	bins := make([]HistogramBin, nBins)
	for i := 0; i < nBins; i++ {
		x0 := edges[i]
		x1 := edges[i+1]
		width := math.Max(x1-x0, 1e-12)
		c := counts[i]
		var h float64
		switch effMode {
		case HistogramPercent:
			h = float64(c) / total
		case HistogramDensity:
			h = float64(c) / (total * width)
		default:
			h = float64(c)
		}
		bins[i] = HistogramBin{X0: x0, X1: x1, Count: c, Height: h}
	}
	return bins
}

func autoBinCount(sorted []float64) int {
	n := len(sorted)
	if n <= 3 {
		if n < 1 {
			return 1
		}
		return n
	}
	sturges := int(math.Ceil(math.Log2(float64(n)))) + 1
	if sturges < 3 {
		sturges = 3
	}
	if sturges > 30 {
		sturges = 30
	}

	q1 := percentileSorted(sorted, 0.25)
	q3 := percentileSorted(sorted, 0.75)
	iqr := q3 - q1
	span := sorted[n-1] - sorted[0]
	if iqr > 1e-12 && span > 1e-12 {
		fdWidth := 2.0 * iqr / math.Cbrt(float64(n))
		if fdWidth > 0.0 {
			fdBins := int(math.Ceil(span / fdWidth))
			if fdBins < 4 {
				fdBins = 4
			}
			if fdBins > 30 {
				fdBins = 30
			}
			return fdBins
		}
	}
	return sturges
}

func renderHistogram(spec *ChartSpec, hist *HistogramSpec, ctx drawCtx, sink drawSink) ChartHitMap {
	chrome := computeChromeLayout(spec, ctx, nil, resolvedLegendNone)
	chrome.drawHeader(sink, ctx.tokens)
	hitMap := NewChartHitMap(ctx.width, ctx.height)

	bins := ComputeHistogramBins(hist.Values, hist.Bins, hist.BinEdges, hist.Normalize)
	if len(bins) == 0 {
		return hitMap
	}

	xMin := bins[0].X0
	xMax := bins[len(bins)-1].X1
	yMax := 0.0
	for _, b := range bins {
		if b.Height > yMax {
			yMax = b.Height
		}
	}

	defaultYFmt := defaultHistogramYFormat(hist.Normalize)

	xAxis := spec.XAxis
	if xAxis.Min == nil {
		xAxis.Min = FloatPtr(xMin)
	}
	if xAxis.Max == nil {
		xAxis.Max = FloatPtr(xMax)
	}
	xScale := BuildNumericScale(xMin, xMax, &xAxis, false, FormatNumber)
	yScale := BuildNumericScale(0.0, yMax, &spec.YAxis, spec.YAxis.Scale.effective() == AxisScaleLinear, defaultYFmt)

	axes := cartesianAxes{
		xAxis:  &xAxis,
		yAxis:  &spec.YAxis,
		yScale: &yScale,
		xScale: &xScale,
	}
	plot, _ := computeCartesianPlot(chrome.content, &axes, ctx.measurer)
	hitMap.SetPlot(plot)
	annScales := annotationScales{
		xMap:  xAxisMapping{numericScale: &xScale},
		yLeft: &yScale,
	}

	drawYGridlines(sink, plot, &yScale, &spec.YAxis, ctx.tokens)
	drawAnnotationsBack(sink, plot, spec.Annotations, &annScales, ctx.tokens)

	color := ctx.tokens.seriesColor(0, hist.Color, spec.Palette)
	hitMap.PushSeries(0, "Histogram", color)
	yFmt := spec.YAxis.Format.effective()
	if yFmt == FormatNumber {
		yFmt = defaultYFmt
	}

	sink.openGroup("series")
	var labels []valueLabel
	for _, bin := range bins {
		bx0 := clampFloat(xScale.Map(bin.X0, plot.X, plot.Right()), plot.X, plot.Right())
		bx1 := clampFloat(xScale.Map(bin.X1, plot.X, plot.Right()), plot.X, plot.Right())
		gap := 0.4
		if bx1-bx0 > 4.0 {
			gap = 1.5
		}
		w := math.Max(bx1-bx0-gap, 1.0)
		x := bx0 + gap*0.5
		top := clampFloat(yScale.Map(bin.Height, plot.Bottom(), plot.Y), plot.Y, plot.Bottom())
		h := math.Max(plot.Bottom()-top, 0.0)
		if h > 0.05 {
			d := roundedBarPath(x, top, w, h, 2.0, barRoundTop)
			sink.path(d, paintFill(color).withFillOpacity(0.85))
		}
		txt := FormatValue(bin.Height, yFmt, spec.YAxis.CurrencySymbol, spec.YAxis.Decimals)
		nr := hitMap.NormRect(x, plot.Y, w, plot.Height)
		hitMap.Points = append(hitMap.Points, ChartPointHit{
			SeriesIndex: 0,
			SeriesName:  "Bin",
			Category: fmt.Sprintf("%s–%s",
				FormatValue(bin.X0, spec.XAxis.Format, spec.XAxis.CurrencySymbol, spec.XAxis.Decimals),
				FormatValue(bin.X1, spec.XAxis.Format, spec.XAxis.CurrencySymbol, spec.XAxis.Decimals),
			),
			Color:          color,
			Value:          bin.Height,
			FormattedValue: txt,
			XNorm:          hitMap.NormX(x + w*0.5),
			YNorm:          hitMap.NormY(top),
			RectNorm:       &nr,
		})
		if hist.ShowValues && bin.Count > 0 && w >= 16.0 {
			labels = append(labels, valueLabel{x: x + w*0.5, y: math.Max(top-4.0, plot.Y+8.0), txt: txt})
		}
	}
	sink.closeGroup()

	if hist.ShowMean {
		sum := 0.0
		for _, v := range hist.Values {
			sum += v
		}
		mean := sum / float64(len(hist.Values))
		mx := xScale.Map(mean, plot.X, plot.Right())
		if mx >= plot.X && mx <= plot.Right() {
			sink.openGroup("histogram-mean")
			sink.line(mx, plot.Y, mx, plot.Bottom(), paintStroke(ctx.tokens.annotation, 1.5).withDash("5,3"))
			lbl := fmt.Sprintf("Mean %s", FormatValue(mean, spec.XAxis.Format, spec.XAxis.CurrencySymbol, spec.XAxis.Decimals))
			anchor := textAnchorStart
			if mx > plot.Right()-64.0 {
				anchor = textAnchorEnd
			}
			sink.text(math.Min(mx+4.0, plot.Right()-4.0), plot.Y+11.0, lbl, newTextStyle(ctx.tokens.annotation, dataLabelFont).withBold(true).withAnchor(anchor))
			sink.closeGroup()
		}
	}

	if len(labels) > 0 {
		sink.openGroup("data-labels")
		for _, l := range labels {
			sink.text(l.x, l.y, l.txt, newTextStyle(ctx.tokens.textMuted, dataLabelFont).withAnchor(textAnchorMiddle))
		}
		sink.closeGroup()
	}

	drawLeftYAxis(sink, plot, chrome.content.X, &yScale, &spec.YAxis, ctx.tokens)
	drawNumericXAxis(sink, plot, &xScale, &xAxis, ctx)
	drawAnnotationsFront(sink, plot, spec.Annotations, &annScales, ctx)
	return hitMap
}
