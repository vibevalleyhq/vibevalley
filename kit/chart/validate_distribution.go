package chart

import "fmt"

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
