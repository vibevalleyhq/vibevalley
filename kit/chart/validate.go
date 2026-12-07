package chart

import "fmt"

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
