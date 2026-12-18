package chart

import (
	"fmt"
)

const (
	MaxInputBytes      = 1024 * 1024
	MaxSeries          = 32
	MaxCategories      = 2_000
	MaxPointsPerSeries = 5_000
	MaxTotalPoints     = 20_000
	MaxSlices          = 64
	MaxHeatmapRows     = 100
	MaxHeatmapCols     = 100
	MaxHeatmapCells    = 2_500
	MaxAnnotations     = 64
	MaxBins            = 200
	MaxHistogramValues = 50_000
	MaxBoxplotGroups   = 64
	MaxSamplesPerGroup = 10_000
	MaxDimension       = 4096.0
)

// ValidateSpec validates all dimensions, guardrails, colors, axes, annotations,
// and chart-family invariants of a ChartSpec.
func ValidateSpec(spec *ChartSpec) error {
	if spec == nil {
		return errEmptyData("spec", "chart specification cannot be nil")
	}

	isSparkline := spec.Kind.Type == ChartTypeSparkline
	minW := 120.0
	minH := 80.0
	if isSparkline {
		minW = 24.0
		minH = 12.0
	}

	if spec.Width != nil {
		if err := checkDimension("width", *spec.Width, minW, MaxDimension); err != nil {
			return err
		}
	}
	if spec.Height != nil {
		if err := checkDimension("height", *spec.Height, minH, MaxDimension); err != nil {
			return err
		}
	}

	if spec.Palette != nil {
		if len(spec.Palette) == 0 {
			return errEmptyData("palette", "palette cannot be empty when specified")
		}
		if len(spec.Palette) > MaxSeries {
			return errLimitExceeded("palette", MaxSeries, len(spec.Palette))
		}
		for idx, color := range spec.Palette {
			if err := ValidateColor(fmt.Sprintf("palette[%d]", idx), color); err != nil {
				return err
			}
		}
	}

	if err := validateAxis("xAxis", &spec.XAxis); err != nil {
		return err
	}
	if err := validateAxis("yAxis", &spec.YAxis); err != nil {
		return err
	}
	if err := validateAxis("y2Axis", &spec.Y2Axis); err != nil {
		return err
	}

	if len(spec.Annotations) > MaxAnnotations {
		return errLimitExceeded("annotations", MaxAnnotations, len(spec.Annotations))
	}
	for idx := range spec.Annotations {
		if err := validateAnnotation(idx, &spec.Annotations[idx]); err != nil {
			return err
		}
	}

	switch spec.Kind.Type {
	case ChartTypeBar:
		if spec.Kind.Bar == nil {
			return errEmptyData("bar", "bar chart requires BarSpec")
		}
		return validateBar(spec, spec.Kind.Bar)
	case ChartTypeLine:
		if spec.Kind.Line == nil {
			return errEmptyData("line", "line chart requires LineSpec")
		}
		return validateLine(spec, spec.Kind.Line)
	case ChartTypeArea:
		if spec.Kind.Area == nil {
			return errEmptyData("area", "area chart requires AreaSpec")
		}
		return validateArea(spec, spec.Kind.Area)
	case ChartTypeScatter:
		if spec.Kind.Scatter == nil {
			return errEmptyData("scatter", "scatter chart requires ScatterSpec")
		}
		return validateScatter(spec, spec.Kind.Scatter, false)
	case ChartTypeBubble:
		if spec.Kind.Bubble == nil {
			return errEmptyData("bubble", "bubble chart requires ScatterSpec")
		}
		return validateScatter(spec, spec.Kind.Bubble, true)
	case ChartTypePie:
		if spec.Kind.Pie == nil {
			return errEmptyData("pie", "pie chart requires PieSpec")
		}
		return validatePie(spec.Kind.Pie, false)
	case ChartTypeDonut:
		if spec.Kind.Donut == nil {
			return errEmptyData("donut", "donut chart requires PieSpec")
		}
		return validatePie(spec.Kind.Donut, true)
	case ChartTypeCombo:
		if spec.Kind.Combo == nil {
			return errEmptyData("combo", "combo chart requires ComboSpec")
		}
		return validateCombo(spec, spec.Kind.Combo)
	case ChartTypeHeatmap:
		if spec.Kind.Heatmap == nil {
			return errEmptyData("heatmap", "heatmap chart requires HeatmapSpec")
		}
		return validateHeatmap(spec.Kind.Heatmap)
	case ChartTypeBoxplot:
		if spec.Kind.Boxplot == nil {
			return errEmptyData("boxplot", "boxplot chart requires BoxplotSpec")
		}
		return validateBoxplot(spec, spec.Kind.Boxplot)
	case ChartTypeHistogram:
		if spec.Kind.Histogram == nil {
			return errEmptyData("histogram", "histogram chart requires HistogramSpec")
		}
		return validateHistogram(spec, spec.Kind.Histogram)
	case ChartTypeSparkline:
		if spec.Kind.Sparkline == nil {
			return errEmptyData("sparkline", "sparkline chart requires SparklineSpec")
		}
		return validateSparkline(spec.Kind.Sparkline)
	default:
		return errOutOfRange("type", fmt.Sprintf("unknown chart type %q", spec.Kind.Type))
	}
}

func checkDimension(field string, val, minV, maxV float64) error {
	if !isFinite(val) {
		return errNonFiniteValue(field)
	}
	if val < minV || val > maxV {
		return errInvalidDimension(field, fmt.Sprintf("must be between %v and %v pixels (got %v)", minV, maxV, val))
	}
	return nil
}

func checkFinite(field string, val float64) error {
	if !isFinite(val) {
		return errNonFiniteValue(field)
	}
	return nil
}

func validateAxis(name string, axis *AxisSpec) error {
	scale := axis.Scale.effective()
	if axis.Min != nil {
		if err := checkFinite(name+".min", *axis.Min); err != nil {
			return err
		}
		if scale == AxisScaleLog && *axis.Min <= 0.0 {
			return errInvalidAxis(name, fmt.Sprintf("log scale requires min > 0 (got %v)", *axis.Min))
		}
	}
	if axis.Max != nil {
		if err := checkFinite(name+".max", *axis.Max); err != nil {
			return err
		}
		if scale == AxisScaleLog && *axis.Max <= 0.0 {
			return errInvalidAxis(name, fmt.Sprintf("log scale requires max > 0 (got %v)", *axis.Max))
		}
	}
	if axis.Min != nil && axis.Max != nil && *axis.Min >= *axis.Max {
		return errInvalidAxis(name, fmt.Sprintf("min (%v) must be strictly less than max (%v)", *axis.Min, *axis.Max))
	}
	if axis.TickCount != nil && (*axis.TickCount < 2 || *axis.TickCount > 50) {
		return errInvalidAxis(name, fmt.Sprintf("tickCount must be between 2 and 50 (got %d)", *axis.TickCount))
	}
	if axis.Decimals != nil && *axis.Decimals > 8 {
		return errInvalidAxis(name, fmt.Sprintf("decimals must be between 0 and 8 (got %d)", *axis.Decimals))
	}
	return nil
}

func validateAnnotation(idx int, ann *Annotation) error {
	switch ann.Type {
	case AnnotationHorizontalLine:
		if err := checkFinite(fmt.Sprintf("annotations[%d].value", idx), ann.Value); err != nil {
			return err
		}
		if ann.Color != nil {
			if err := ValidateColor(fmt.Sprintf("annotations[%d].color", idx), *ann.Color); err != nil {
				return err
			}
		}
	case AnnotationVerticalLine:
		if err := validateXRef(fmt.Sprintf("annotations[%d].value", idx), ann.XValue); err != nil {
			return err
		}
		if ann.Color != nil {
			if err := ValidateColor(fmt.Sprintf("annotations[%d].color", idx), *ann.Color); err != nil {
				return err
			}
		}
	case AnnotationHorizontalBand:
		if err := checkFinite(fmt.Sprintf("annotations[%d].from", idx), ann.From); err != nil {
			return err
		}
		if err := checkFinite(fmt.Sprintf("annotations[%d].to", idx), ann.To); err != nil {
			return err
		}
		if ann.Color != nil {
			if err := ValidateColor(fmt.Sprintf("annotations[%d].color", idx), *ann.Color); err != nil {
				return err
			}
		}
		if ann.Opacity != nil {
			if err := checkOpacity(fmt.Sprintf("annotations[%d].opacity", idx), *ann.Opacity); err != nil {
				return err
			}
		}
	case AnnotationVerticalBand:
		if err := validateXRef(fmt.Sprintf("annotations[%d].from", idx), ann.XFrom); err != nil {
			return err
		}
		if err := validateXRef(fmt.Sprintf("annotations[%d].to", idx), ann.XTo); err != nil {
			return err
		}
		if ann.Color != nil {
			if err := ValidateColor(fmt.Sprintf("annotations[%d].color", idx), *ann.Color); err != nil {
				return err
			}
		}
		if ann.Opacity != nil {
			if err := checkOpacity(fmt.Sprintf("annotations[%d].opacity", idx), *ann.Opacity); err != nil {
				return err
			}
		}
	default:
		return errOutOfRange(fmt.Sprintf("annotations[%d].type", idx), fmt.Sprintf("unknown annotation type %q", ann.Type))
	}
	return nil
}

func validateXRef(field string, xref XRef) error {
	if xref.IsNumber {
		return checkFinite(field, xref.Number)
	}
	return nil
}

func checkOpacity(field string, op float64) error {
	if err := checkFinite(field, op); err != nil {
		return err
	}
	if op < 0.0 || op > 1.0 {
		return errOutOfRange(field, fmt.Sprintf("opacity must be between 0.0 and 1.0 (got %v)", op))
	}
	return nil
}

func validatePie(pie *PieSpec, isDonut bool) error {
	if len(pie.Slices) == 0 {
		return errEmptyData("slices", "pie/donut chart requires at least one slice")
	}
	if len(pie.Slices) > MaxSlices {
		return errLimitExceeded("slices", MaxSlices, len(pie.Slices))
	}
	if pie.InnerRadiusRatio != nil {
		ratio := *pie.InnerRadiusRatio
		if err := checkFinite("innerRadiusRatio", ratio); err != nil {
			return err
		}
		minRatio := 0.0
		if isDonut {
			minRatio = 0.05
		}
		if ratio < minRatio || ratio >= 0.92 {
			return errOutOfRange("innerRadiusRatio", fmt.Sprintf("must be in [%v, 0.92) (got %v)", minRatio, ratio))
		}
	}

	total := 0.0
	for idx, slice := range pie.Slices {
		field := fmt.Sprintf("slices[%d].value", idx)
		if err := checkFinite(field, slice.Value); err != nil {
			return err
		}
		if slice.Value < 0.0 {
			return errOutOfRange(field, fmt.Sprintf("slice value must be non-negative (got %v)", slice.Value))
		}
		if slice.Color != nil {
			if err := ValidateColor(fmt.Sprintf("slices[%d].color", idx), *slice.Color); err != nil {
				return err
			}
		}
		total += slice.Value
	}

	if total <= 0.0 || !isFinite(total) {
		return errEmptyData("slices", "sum of pie/donut slice values must be strictly positive")
	}
	return nil
}

func validateHeatmap(hm *HeatmapSpec) error {
	if len(hm.XLabels) == 0 {
		return errEmptyData("xLabels", "heatmap requires at least one column label")
	}
	if len(hm.YLabels) == 0 {
		return errEmptyData("yLabels", "heatmap requires at least one row label")
	}
	if len(hm.XLabels) > MaxHeatmapCols {
		return errLimitExceeded("xLabels", MaxHeatmapCols, len(hm.XLabels))
	}
	if len(hm.YLabels) > MaxHeatmapRows {
		return errLimitExceeded("yLabels", MaxHeatmapRows, len(hm.YLabels))
	}
	cells := saturatingMul(len(hm.XLabels), len(hm.YLabels))
	if cells > MaxHeatmapCells {
		return errLimitExceeded("values", MaxHeatmapCells, cells)
	}
	if len(hm.Values) != len(hm.YLabels) {
		return errLengthMismatch("values", len(hm.YLabels), len(hm.Values))
	}

	if hm.Min != nil {
		if err := checkFinite("min", *hm.Min); err != nil {
			return err
		}
	}
	if hm.Max != nil {
		if err := checkFinite("max", *hm.Max); err != nil {
			return err
		}
	}
	if hm.Midpoint != nil {
		if err := checkFinite("midpoint", *hm.Midpoint); err != nil {
			return err
		}
	}
	if hm.Min != nil && hm.Max != nil && *hm.Min >= *hm.Max {
		return errOutOfRange("min", fmt.Sprintf("heatmap min (%v) must be strictly less than max (%v)", *hm.Min, *hm.Max))
	}
	if hm.CellRadius != nil {
		r := *hm.CellRadius
		if err := checkFinite("cellRadius", r); err != nil {
			return err
		}
		if r < 0.0 || r > 32.0 {
			return errOutOfRange("cellRadius", fmt.Sprintf("must be between 0 and 32 (got %v)", r))
		}
	}
	if hm.CellGap != nil {
		gap := *hm.CellGap
		if err := checkFinite("cellGap", gap); err != nil {
			return err
		}
		if gap < 0.0 || gap > 24.0 {
			return errOutOfRange("cellGap", fmt.Sprintf("must be between 0 and 24 (got %v)", gap))
		}
	}

	if hm.ColorScale.effectiveKind() == HeatmapScaleCustom {
		if err := ValidateColor("colorScale.low", hm.ColorScale.Low); err != nil {
			return err
		}
		if hm.ColorScale.Mid != nil {
			if err := ValidateColor("colorScale.mid", *hm.ColorScale.Mid); err != nil {
				return err
			}
		}
		if err := ValidateColor("colorScale.high", hm.ColorScale.High); err != nil {
			return err
		}
	}

	hasAny := false
	for rIdx, row := range hm.Values {
		if len(row) != len(hm.XLabels) {
			return errLengthMismatch(fmt.Sprintf("values[%d]", rIdx), len(hm.XLabels), len(row))
		}
		for cIdx, cell := range row {
			if cell == nil {
				continue
			}
			hasAny = true
			if err := checkFinite(fmt.Sprintf("values[%d][%d]", rIdx, cIdx), *cell); err != nil {
				return err
			}
		}
	}

	if !hasAny {
		return errEmptyData("values", "heatmap must contain at least one non-null cell value")
	}
	return nil
}

func validateBoxplot(spec *ChartSpec, bp *BoxplotSpec) error {
	if len(bp.Groups) == 0 {
		return errEmptyData("groups", "boxplot requires at least one group")
	}
	if len(bp.Groups) > MaxBoxplotGroups {
		return errLimitExceeded("groups", MaxBoxplotGroups, len(bp.Groups))
	}

	valueAxis := &spec.YAxis
	if bp.Orientation.effective() == BarHorizontal {
		valueAxis = &spec.XAxis
	}
	isLog := valueAxis.Scale.effective() == AxisScaleLog

	for idx, group := range bp.Groups {
		if group.Color != nil {
			if err := ValidateColor(fmt.Sprintf("groups[%d].color", idx), *group.Color); err != nil {
				return err
			}
		}
		hasSamples := group.Samples != nil
		hasStats := group.Stats != nil
		switch {
		case hasSamples && hasStats:
			return errOutOfRange(fmt.Sprintf("groups[%d]", idx), "provide either `samples` or `stats`, not both")
		case !hasSamples && !hasStats:
			return errEmptyData("groups", fmt.Sprintf("groups[%d] must provide either `samples` or `stats`", idx))
		case hasSamples:
			if len(group.Samples) == 0 {
				return errEmptyData("samples", fmt.Sprintf("groups[%d].samples cannot be empty", idx))
			}
			if len(group.Samples) > MaxSamplesPerGroup {
				return errLimitExceeded("samples", MaxSamplesPerGroup, len(group.Samples))
			}
			for sIdx, val := range group.Samples {
				field := fmt.Sprintf("groups[%d].samples[%d]", idx, sIdx)
				if err := checkFinite(field, val); err != nil {
					return err
				}
				if isLog && val <= 0.0 {
					return errOutOfRange(field, fmt.Sprintf("log scale requires strictly positive values (got %v)", val))
				}
			}
		case hasStats:
			st := group.Stats
			prefix := fmt.Sprintf("groups[%d].stats", idx)
			if err := checkFinite(prefix+".min", st.Min); err != nil {
				return err
			}
			if err := checkFinite(prefix+".q1", st.Q1); err != nil {
				return err
			}
			if err := checkFinite(prefix+".median", st.Median); err != nil {
				return err
			}
			if err := checkFinite(prefix+".q3", st.Q3); err != nil {
				return err
			}
			if err := checkFinite(prefix+".max", st.Max); err != nil {
				return err
			}
			if !(st.Min <= st.Q1 && st.Q1 <= st.Median && st.Median <= st.Q3 && st.Q3 <= st.Max) {
				return errOutOfRange(prefix, "box stats must satisfy min <= q1 <= median <= q3 <= max")
			}
			if isLog && st.Min <= 0.0 {
				return errOutOfRange(prefix+".min", "log scale requires strictly positive stats")
			}
			if st.Mean != nil {
				if err := checkFinite(prefix+".mean", *st.Mean); err != nil {
					return err
				}
			}
			for oIdx, o := range st.Outliers {
				field := fmt.Sprintf("%s.outliers[%d]", prefix, oIdx)
				if err := checkFinite(field, o); err != nil {
					return err
				}
				if isLog && o <= 0.0 {
					return errOutOfRange(field, fmt.Sprintf("log scale requires strictly positive outliers (got %v)", o))
				}
			}
		}
	}
	return nil
}

func validateHistogram(spec *ChartSpec, hist *HistogramSpec) error {
	if len(hist.Values) == 0 {
		return errEmptyData("values", "histogram requires at least one numeric value")
	}
	if len(hist.Values) > MaxHistogramValues {
		return errLimitExceeded("values", MaxHistogramValues, len(hist.Values))
	}
	if hist.Color != nil {
		if err := ValidateColor("color", *hist.Color); err != nil {
			return err
		}
	}
	if hist.Bins != nil && (*hist.Bins <= 0 || *hist.Bins > MaxBins) {
		return errOutOfRange("bins", fmt.Sprintf("bins must be between 1 and %d (got %d)", MaxBins, *hist.Bins))
	}
	if hist.BinEdges != nil {
		if len(hist.BinEdges) < 2 {
			return errOutOfRange("binEdges", "binEdges must contain at least 2 edges")
		}
		if len(hist.BinEdges) > MaxBins+1 {
			return errLimitExceeded("binEdges", MaxBins+1, len(hist.BinEdges))
		}
		for i, e := range hist.BinEdges {
			if err := checkFinite(fmt.Sprintf("binEdges[%d]", i), e); err != nil {
				return err
			}
			if i > 0 && e <= hist.BinEdges[i-1] {
				return errOutOfRange(fmt.Sprintf("binEdges[%d]", i), "binEdges must be strictly increasing")
			}
		}
	}
	isLogX := spec.XAxis.Scale.effective() == AxisScaleLog
	for idx, v := range hist.Values {
		field := fmt.Sprintf("values[%d]", idx)
		if err := checkFinite(field, v); err != nil {
			return err
		}
		if isLogX && v <= 0.0 {
			return errOutOfRange(field, fmt.Sprintf("log xAxis requires strictly positive values (got %v)", v))
		}
	}
	return nil
}

func saturatingMul(a, b int) int {
	if a <= 0 || b <= 0 {
		return 0
	}
	const maxInt = int(^uint(0) >> 1)
	if a > maxInt/b {
		return maxInt
	}
	return a * b
}

func validateBar(spec *ChartSpec, bar *BarSpec) error {
	if len(bar.Categories) == 0 {
		return errEmptyData("categories", "bar chart requires at least one category")
	}
	if len(bar.Categories) > MaxCategories {
		return errLimitExceeded("categories", MaxCategories, len(bar.Categories))
	}
	if len(bar.Series) == 0 {
		return errEmptyData("series", "bar chart requires at least one series")
	}
	if len(bar.Series) > MaxSeries {
		return errLimitExceeded("series", MaxSeries, len(bar.Series))
	}
	totalPoints := saturatingMul(len(bar.Categories), len(bar.Series))
	if totalPoints > MaxTotalPoints {
		return errLimitExceeded("points", MaxTotalPoints, totalPoints)
	}

	if bar.CornerRadius != nil {
		r := *bar.CornerRadius
		if err := checkFinite("cornerRadius", r); err != nil {
			return err
		}
		if r < 0.0 || r > 64.0 {
			return errOutOfRange("cornerRadius", fmt.Sprintf("must be between 0 and 64 (got %v)", r))
		}
	}

	orient := bar.Orientation.effective()
	mode := bar.Mode.effective()
	valueAxis := &spec.YAxis
	valueAxisName := "yAxis"
	if orient == BarHorizontal {
		valueAxis = &spec.XAxis
		valueAxisName = "xAxis"
	}
	isLog := valueAxis.Scale.effective() == AxisScaleLog
	if isLog && mode == BarModePercentStacked {
		return errInvalidAxis(valueAxisName, "log scale cannot be combined with percentStacked bars")
	}

	hasAny := false
	for sIdx, s := range bar.Series {
		if s.Color != nil {
			if err := ValidateColor(fmt.Sprintf("series[%d].color", sIdx), *s.Color); err != nil {
				return err
			}
		}
		if len(s.Data) != len(bar.Categories) {
			return errLengthMismatch(fmt.Sprintf("series[%d].data", sIdx), len(bar.Categories), len(s.Data))
		}
		for pIdx, val := range s.Data {
			if val == nil {
				continue
			}
			v := *val
			hasAny = true
			field := fmt.Sprintf("series[%d].data[%d]", sIdx, pIdx)
			if err := checkFinite(field, v); err != nil {
				return err
			}
			if mode == BarModePercentStacked && v < 0.0 {
				return errOutOfRange(field, fmt.Sprintf("percentStacked bar charts require non-negative values (got %v)", v))
			}
			if isLog && v <= 0.0 {
				return errOutOfRange(field, fmt.Sprintf("log scale requires strictly positive values (got %v)", v))
			}
		}
	}

	if !hasAny {
		return errEmptyData("series", "bar chart must contain at least one non-null numeric value")
	}
	return nil
}

func validateXDomain(categories []string, xValues []float64, xAxis *AxisSpec) (int, error) {
	catEmpty := len(categories) == 0
	hasXValues := xValues != nil

	if catEmpty && !hasXValues {
		return 0, errEmptyData("categories", "provide either non-empty `categories` or numeric `xValues`")
	}
	if !catEmpty && hasXValues {
		return 0, errInvalidAxis("xAxis", "specify either `categories` or `xValues`, not both")
	}
	if !catEmpty {
		if len(categories) > MaxCategories {
			return 0, errLimitExceeded("categories", MaxCategories, len(categories))
		}
		return len(categories), nil
	}

	if len(xValues) == 0 {
		return 0, errEmptyData("xValues", "`xValues` must contain at least one value")
	}
	if len(xValues) > MaxPointsPerSeries {
		return 0, errLimitExceeded("xValues", MaxPointsPerSeries, len(xValues))
	}
	isLogX := xAxis.Scale.effective() == AxisScaleLog
	for idx, x := range xValues {
		field := fmt.Sprintf("xValues[%d]", idx)
		if err := checkFinite(field, x); err != nil {
			return 0, err
		}
		if isLogX && x <= 0.0 {
			return 0, errOutOfRange(field, fmt.Sprintf("log xAxis requires strictly positive values (got %v)", x))
		}
		if idx > 0 && x < xValues[idx-1] {
			return 0, errOutOfRange(field, "xValues must be sorted in non-decreasing order")
		}
	}
	return len(xValues), nil
}

func validateLine(spec *ChartSpec, line *LineSpec) error {
	xLen, err := validateXDomain(line.Categories, line.XValues, &spec.XAxis)
	if err != nil {
		return err
	}
	if len(line.Series) == 0 {
		return errEmptyData("series", "line chart requires at least one series")
	}
	if len(line.Series) > MaxSeries {
		return errLimitExceeded("series", MaxSeries, len(line.Series))
	}
	totalPoints := saturatingMul(xLen, len(line.Series))
	if totalPoints > MaxTotalPoints {
		return errLimitExceeded("points", MaxTotalPoints, totalPoints)
	}

	isLogY := spec.YAxis.Scale.effective() == AxisScaleLog
	hasAny := false

	for sIdx, s := range line.Series {
		if s.Color != nil {
			if err := ValidateColor(fmt.Sprintf("series[%d].color", sIdx), *s.Color); err != nil {
				return err
			}
		}
		if s.StrokeWidth != nil {
			w := *s.StrokeWidth
			field := fmt.Sprintf("series[%d].strokeWidth", sIdx)
			if err := checkFinite(field, w); err != nil {
				return err
			}
			if w < 0.5 || w > 20.0 {
				return errOutOfRange(field, fmt.Sprintf("strokeWidth must be between 0.5 and 20 (got %v)", w))
			}
		}
		if len(s.Data) != xLen {
			return errLengthMismatch(fmt.Sprintf("series[%d].data", sIdx), xLen, len(s.Data))
		}
		for pIdx, val := range s.Data {
			if val == nil {
				continue
			}
			v := *val
			hasAny = true
			field := fmt.Sprintf("series[%d].data[%d]", sIdx, pIdx)
			if err := checkFinite(field, v); err != nil {
				return err
			}
			if isLogY && v <= 0.0 {
				return errOutOfRange(field, fmt.Sprintf("log yAxis requires strictly positive values (got %v)", v))
			}
		}
	}

	if !hasAny {
		return errEmptyData("series", "line chart must contain at least one non-null numeric value")
	}
	return nil
}

func validateArea(spec *ChartSpec, area *AreaSpec) error {
	xLen, err := validateXDomain(area.Categories, area.XValues, &spec.XAxis)
	if err != nil {
		return err
	}
	if len(area.Series) == 0 {
		return errEmptyData("series", "area chart requires at least one series")
	}
	if len(area.Series) > MaxSeries {
		return errLimitExceeded("series", MaxSeries, len(area.Series))
	}
	totalPoints := saturatingMul(xLen, len(area.Series))
	if totalPoints > MaxTotalPoints {
		return errLimitExceeded("points", MaxTotalPoints, totalPoints)
	}
	if area.FillOpacity != nil {
		if err := checkOpacity("fillOpacity", *area.FillOpacity); err != nil {
			return err
		}
	}

	mode := area.Mode.effective()
	isLogY := spec.YAxis.Scale.effective() == AxisScaleLog
	isStacked := mode == AreaModeStacked || mode == AreaModePercentStacked
	if isLogY && isStacked {
		return errInvalidAxis("yAxis", "log scale cannot be combined with stacked area charts")
	}

	hasAny := false
	for sIdx, s := range area.Series {
		if s.Color != nil {
			if err := ValidateColor(fmt.Sprintf("series[%d].color", sIdx), *s.Color); err != nil {
				return err
			}
		}
		if s.StrokeWidth != nil {
			w := *s.StrokeWidth
			field := fmt.Sprintf("series[%d].strokeWidth", sIdx)
			if err := checkFinite(field, w); err != nil {
				return err
			}
			if w < 0.5 || w > 20.0 {
				return errOutOfRange(field, fmt.Sprintf("strokeWidth must be between 0.5 and 20 (got %v)", w))
			}
		}
		if len(s.Data) != xLen {
			return errLengthMismatch(fmt.Sprintf("series[%d].data", sIdx), xLen, len(s.Data))
		}
		for pIdx, val := range s.Data {
			if val == nil {
				continue
			}
			v := *val
			hasAny = true
			field := fmt.Sprintf("series[%d].data[%d]", sIdx, pIdx)
			if err := checkFinite(field, v); err != nil {
				return err
			}
			if isStacked && v < 0.0 {
				return errOutOfRange(field, fmt.Sprintf("stacked area charts require non-negative values (got %v)", v))
			}
			if isLogY && v <= 0.0 {
				return errOutOfRange(field, fmt.Sprintf("log yAxis requires strictly positive values (got %v)", v))
			}
		}
	}

	if !hasAny {
		return errEmptyData("series", "area chart must contain at least one non-null numeric value")
	}
	return nil
}

func validateScatter(spec *ChartSpec, scatter *ScatterSpec, requireSize bool) error {
	if len(scatter.Series) == 0 {
		return errEmptyData("series", "scatter/bubble chart requires at least one series")
	}
	if len(scatter.Series) > MaxSeries {
		return errLimitExceeded("series", MaxSeries, len(scatter.Series))
	}

	if scatter.PointRadius != nil {
		r := *scatter.PointRadius
		if err := checkFinite("pointRadius", r); err != nil {
			return err
		}
		if r < 1.0 || r > 64.0 {
			return errOutOfRange("pointRadius", fmt.Sprintf("must be between 1 and 64 (got %v)", r))
		}
	}
	if scatter.MinRadius != nil {
		r := *scatter.MinRadius
		if err := checkFinite("minRadius", r); err != nil {
			return err
		}
		if r < 1.0 || r > 64.0 {
			return errOutOfRange("minRadius", fmt.Sprintf("must be between 1 and 64 (got %v)", r))
		}
	}
	if scatter.MaxRadius != nil {
		r := *scatter.MaxRadius
		if err := checkFinite("maxRadius", r); err != nil {
			return err
		}
		if r < 1.0 || r > 120.0 {
			return errOutOfRange("maxRadius", fmt.Sprintf("must be between 1 and 120 (got %v)", r))
		}
	}
	if scatter.MinRadius != nil && scatter.MaxRadius != nil && *scatter.MinRadius > *scatter.MaxRadius {
		return errOutOfRange("minRadius", fmt.Sprintf("minRadius (%v) cannot exceed maxRadius (%v)", *scatter.MinRadius, *scatter.MaxRadius))
	}

	totalPoints := 0
	isLogX := spec.XAxis.Scale.effective() == AxisScaleLog
	isLogY := spec.YAxis.Scale.effective() == AxisScaleLog

	for sIdx, s := range scatter.Series {
		if s.Color != nil {
			if err := ValidateColor(fmt.Sprintf("series[%d].color", sIdx), *s.Color); err != nil {
				return err
			}
		}
		if len(s.Points) > MaxPointsPerSeries {
			return errLimitExceeded("points", MaxPointsPerSeries, len(s.Points))
		}
		totalPoints += len(s.Points)
		if totalPoints > MaxTotalPoints {
			return errLimitExceeded("points", MaxTotalPoints, totalPoints)
		}

		for pIdx, pt := range s.Points {
			xField := fmt.Sprintf("series[%d].points[%d].x", sIdx, pIdx)
			yField := fmt.Sprintf("series[%d].points[%d].y", sIdx, pIdx)
			if err := checkFinite(xField, pt.X); err != nil {
				return err
			}
			if err := checkFinite(yField, pt.Y); err != nil {
				return err
			}
			if isLogX && pt.X <= 0.0 {
				return errOutOfRange(xField, fmt.Sprintf("log xAxis requires strictly positive values (got %v)", pt.X))
			}
			if isLogY && pt.Y <= 0.0 {
				return errOutOfRange(yField, fmt.Sprintf("log yAxis requires strictly positive values (got %v)", pt.Y))
			}
			if pt.Size != nil {
				sz := *pt.Size
				sField := fmt.Sprintf("series[%d].points[%d].size", sIdx, pIdx)
				if err := checkFinite(sField, sz); err != nil {
					return err
				}
				if sz <= 0.0 {
					return errOutOfRange(sField, fmt.Sprintf("point size must be strictly positive (got %v)", sz))
				}
			} else if requireSize {
				return errOutOfRange(fmt.Sprintf("series[%d].points[%d].size", sIdx, pIdx), "bubble chart points require a positive `size` value")
			}
		}
	}

	if totalPoints == 0 {
		return errEmptyData("series", "scatter/bubble chart must contain at least one point")
	}
	return nil
}

func validateCombo(spec *ChartSpec, combo *ComboSpec) error {
	if len(combo.Categories) == 0 {
		return errEmptyData("categories", "combo chart requires at least one category")
	}
	if len(combo.Categories) > MaxCategories {
		return errLimitExceeded("categories", MaxCategories, len(combo.Categories))
	}
	if len(combo.Bars) == 0 && len(combo.Lines) == 0 {
		return errEmptyData("series", "combo chart requires at least one bar or line series")
	}
	seriesCount := len(combo.Bars) + len(combo.Lines)
	if seriesCount > MaxSeries {
		return errLimitExceeded("series", MaxSeries, seriesCount)
	}
	totalPoints := saturatingMul(len(combo.Categories), seriesCount)
	if totalPoints > MaxTotalPoints {
		return errLimitExceeded("points", MaxTotalPoints, totalPoints)
	}

	if combo.BarCornerRadius != nil {
		r := *combo.BarCornerRadius
		if err := checkFinite("barCornerRadius", r); err != nil {
			return err
		}
		if r < 0.0 || r > 64.0 {
			return errOutOfRange("barCornerRadius", fmt.Sprintf("must be between 0 and 64 (got %v)", r))
		}
	}

	barMode := combo.BarMode.effective()
	isLogY := spec.YAxis.Scale.effective() == AxisScaleLog
	if len(combo.Bars) > 0 && barMode == BarModePercentStacked && isLogY {
		return errInvalidAxis("yAxis", "log scale cannot be combined with percentStacked combo bars")
	}

	hasAny := false
	for idx, s := range combo.Bars {
		if s.Color != nil {
			if err := ValidateColor(fmt.Sprintf("bars[%d].color", idx), *s.Color); err != nil {
				return err
			}
		}
		if len(s.Data) != len(combo.Categories) {
			return errLengthMismatch(fmt.Sprintf("bars[%d].data", idx), len(combo.Categories), len(s.Data))
		}
		for pIdx, val := range s.Data {
			if val == nil {
				continue
			}
			v := *val
			hasAny = true
			field := fmt.Sprintf("bars[%d].data[%d]", idx, pIdx)
			if err := checkFinite(field, v); err != nil {
				return err
			}
			if barMode == BarModePercentStacked && v < 0.0 {
				return errOutOfRange(field, fmt.Sprintf("percentStacked combo bars require non-negative values (got %v)", v))
			}
			if isLogY && v <= 0.0 {
				return errOutOfRange(field, fmt.Sprintf("log yAxis requires strictly positive values (got %v)", v))
			}
		}
	}

	for idx, s := range combo.Lines {
		if s.Color != nil {
			if err := ValidateColor(fmt.Sprintf("lines[%d].color", idx), *s.Color); err != nil {
				return err
			}
		}
		if s.StrokeWidth != nil {
			w := *s.StrokeWidth
			field := fmt.Sprintf("lines[%d].strokeWidth", idx)
			if err := checkFinite(field, w); err != nil {
				return err
			}
			if w < 0.5 || w > 20.0 {
				return errOutOfRange(field, fmt.Sprintf("strokeWidth must be between 0.5 and 20 (got %v)", w))
			}
		}
		if len(s.Data) != len(combo.Categories) {
			return errLengthMismatch(fmt.Sprintf("lines[%d].data", idx), len(combo.Categories), len(s.Data))
		}
		axisScale := spec.Y2Axis.Scale.effective()
		if s.effectiveAxis() == ValueAxisLeft {
			axisScale = spec.YAxis.Scale.effective()
		}
		for pIdx, val := range s.Data {
			if val == nil {
				continue
			}
			v := *val
			hasAny = true
			field := fmt.Sprintf("lines[%d].data[%d]", idx, pIdx)
			if err := checkFinite(field, v); err != nil {
				return err
			}
			if axisScale == AxisScaleLog && v <= 0.0 {
				return errOutOfRange(field, fmt.Sprintf("log axis requires strictly positive values (got %v)", v))
			}
		}
	}

	if !hasAny {
		return errEmptyData("series", "combo chart must contain at least one non-null value")
	}
	return nil
}

func validateSparkline(spark *SparklineSpec) error {
	if len(spark.Data) == 0 {
		return errEmptyData("data", "sparkline requires at least one data point")
	}
	if len(spark.Data) > MaxPointsPerSeries {
		return errLimitExceeded("data", MaxPointsPerSeries, len(spark.Data))
	}
	if spark.Color != nil {
		if err := ValidateColor("color", *spark.Color); err != nil {
			return err
		}
	}
	if spark.NegativeColor != nil {
		if err := ValidateColor("negativeColor", *spark.NegativeColor); err != nil {
			return err
		}
	}
	if spark.Baseline != nil {
		if err := checkFinite("baseline", *spark.Baseline); err != nil {
			return err
		}
	}
	hasAny := false
	for idx, val := range spark.Data {
		if val == nil {
			continue
		}
		hasAny = true
		if err := checkFinite(fmt.Sprintf("data[%d]", idx), *val); err != nil {
			return err
		}
	}
	if !hasAny {
		return errEmptyData("data", "sparkline must contain at least one non-null numeric value")
	}
	return nil
}
