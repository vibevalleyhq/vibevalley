package chart

import "fmt"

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
