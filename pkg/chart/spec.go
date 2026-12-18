package chart

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"
)

// Pointer helper constructors for ergonomic Go ChartSpec literals.
//
//go:fix inline
func FloatPtr(v float64) *float64 { return new(v) }

//go:fix inline
func BoolPtr(v bool) *bool { return new(v) }

//go:fix inline
func StringPtr(s string) *string { return new(s) }

//go:fix inline
func IntPtr(v int) *int { return new(v) }

//go:fix inline
func Uint8Ptr(v uint8) *uint8 { return new(v) }

func unmarshalEnum[T ~string](data []byte, dst *T, name string, valid ...T) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	v := T(s)
	if !slices.Contains(valid, v) {
		return fmt.Errorf("unknown %s %q", name, s)
	}
	*dst = v
	return nil
}

func effectiveOr[T ~string](v, def T) T {
	if v == "" {
		return def
	}
	return v
}

// ChartType enumerates the closed set of supported chart families.
type ChartType string

const (
	ChartTypeBar       ChartType = "bar"
	ChartTypeLine      ChartType = "line"
	ChartTypeArea      ChartType = "area"
	ChartTypeScatter   ChartType = "scatter"
	ChartTypeBubble    ChartType = "bubble"
	ChartTypePie       ChartType = "pie"
	ChartTypeDonut     ChartType = "donut"
	ChartTypeCombo     ChartType = "combo"
	ChartTypeHeatmap   ChartType = "heatmap"
	ChartTypeBoxplot   ChartType = "boxplot"
	ChartTypeHistogram ChartType = "histogram"
	ChartTypeSparkline ChartType = "sparkline"
)

// LegendPosition controls legend placement.
type LegendPosition string

const (
	LegendAuto   LegendPosition = "auto"
	LegendTop    LegendPosition = "top"
	LegendBottom LegendPosition = "bottom"
	LegendRight  LegendPosition = "right"
	LegendNone   LegendPosition = "none"
)

func (l LegendPosition) effective() LegendPosition { return effectiveOr(l, LegendAuto) }
func (l *LegendPosition) UnmarshalJSON(data []byte) error {
	return unmarshalEnum(data, l, "legend position", LegendAuto, LegendTop, LegendBottom, LegendRight, LegendNone)
}

// NumberFormat selects numeric formatting for ticks, labels, and hit-map telemetry.
type NumberFormat string

const (
	FormatNumber   NumberFormat = "number"
	FormatCompact  NumberFormat = "compact"
	FormatPercent  NumberFormat = "percent"
	FormatCurrency NumberFormat = "currency"
	FormatDuration NumberFormat = "duration"
)

func (f NumberFormat) effective() NumberFormat { return effectiveOr(f, FormatNumber) }
func (f *NumberFormat) UnmarshalJSON(data []byte) error {
	return unmarshalEnum(data, f, "number format", FormatNumber, FormatCompact, FormatPercent, FormatCurrency, FormatDuration)
}

// AxisScale selects linear or logarithmic scaling.
type AxisScale string

const (
	AxisScaleLinear AxisScale = "linear"
	AxisScaleLog    AxisScale = "log"
)

func (a AxisScale) effective() AxisScale { return effectiveOr(a, AxisScaleLinear) }
func (a *AxisScale) UnmarshalJSON(data []byte) error {
	return unmarshalEnum(data, a, "axis scale", AxisScaleLinear, AxisScaleLog)
}

// ValueAxisSide identifies left or right Y axis.
type ValueAxisSide string

const (
	ValueAxisLeft  ValueAxisSide = "left"
	ValueAxisRight ValueAxisSide = "right"
)

func (v ValueAxisSide) effectiveOr(def ValueAxisSide) ValueAxisSide { return effectiveOr(v, def) }
func (v *ValueAxisSide) UnmarshalJSON(data []byte) error {
	return unmarshalEnum(data, v, "value axis side", ValueAxisLeft, ValueAxisRight)
}

// AxisSpec configures a chart axis.
type AxisSpec struct {
	Label          *string      `json:"label,omitempty"`
	Format         NumberFormat `json:"format,omitempty"`
	CurrencySymbol *string      `json:"currencySymbol,omitempty"`
	Decimals       *uint8       `json:"decimals,omitempty"`
	Min            *float64     `json:"min,omitempty"`
	Max            *float64     `json:"max,omitempty"`
	Gridlines      *bool        `json:"gridlines,omitempty"`
	Scale          AxisScale    `json:"scale,omitempty"`
	TickCount      *int         `json:"tickCount,omitempty"`
}

// XRef is an untagged reference coordinate on the X axis (either numeric or category label).
type XRef struct {
	IsNumber bool
	Number   float64
	Category string
}

func XRefNumber(v float64) XRef  { return XRef{IsNumber: true, Number: v} }
func XRefCategory(s string) XRef { return XRef{Category: s} }

func (x XRef) MarshalJSON() ([]byte, error) {
	if x.IsNumber {
		return json.Marshal(x.Number)
	}
	return json.Marshal(x.Category)
}

func (x *XRef) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return errors.New("empty XRef")
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*x = XRefCategory(s)
		return nil
	}
	var num float64
	if err := json.Unmarshal(trimmed, &num); err != nil {
		return fmt.Errorf("expected number or string for XRef: %w", err)
	}
	*x = XRefNumber(num)
	return nil
}

// AnnotationType identifies a tagged Annotation variant.
type AnnotationType string

const (
	AnnotationHorizontalLine AnnotationType = "horizontalLine"
	AnnotationVerticalLine   AnnotationType = "verticalLine"
	AnnotationHorizontalBand AnnotationType = "horizontalBand"
	AnnotationVerticalBand   AnnotationType = "verticalBand"
)

// Annotation represents a horizontal/vertical reference line or shaded band.
type Annotation struct {
	Type    AnnotationType
	Value   float64       // HorizontalLine
	XValue  XRef          // VerticalLine
	From    float64       // HorizontalBand
	To      float64       // HorizontalBand
	XFrom   XRef          // VerticalBand
	XTo     XRef          // VerticalBand
	Axis    ValueAxisSide // HorizontalLine, HorizontalBand
	Label   *string
	Color   *string
	Dashed  *bool    // HorizontalLine, VerticalLine (nil defaults to true)
	Opacity *float64 // HorizontalBand, VerticalBand
}

func (a Annotation) isDashed() bool { return a.Dashed == nil || *a.Dashed }

type annotationWire struct {
	Type    AnnotationType  `json:"type"`
	Value   json.RawMessage `json:"value,omitempty"`
	From    json.RawMessage `json:"from,omitempty"`
	To      json.RawMessage `json:"to,omitempty"`
	Axis    ValueAxisSide   `json:"axis,omitempty"`
	Label   *string         `json:"label,omitempty"`
	Color   *string         `json:"color,omitempty"`
	Dashed  *bool           `json:"dashed,omitempty"`
	Opacity *float64        `json:"opacity,omitempty"`
}

func mustRawJSON(v any) (json.RawMessage, error) {
	b, err := json.Marshal(v)
	return json.RawMessage(b), err
}

func (a Annotation) MarshalJSON() ([]byte, error) {
	w := annotationWire{Type: a.Type, Label: a.Label, Color: a.Color}
	var err error
	switch a.Type {
	case AnnotationHorizontalLine:
		w.Axis = a.Axis.effectiveOr(ValueAxisLeft)
		w.Dashed = new(a.isDashed())
		if w.Value, err = mustRawJSON(a.Value); err != nil {
			return nil, err
		}
	case AnnotationVerticalLine:
		w.Dashed = new(a.isDashed())
		if w.Value, err = mustRawJSON(a.XValue); err != nil {
			return nil, err
		}
	case AnnotationHorizontalBand:
		w.Axis = a.Axis.effectiveOr(ValueAxisLeft)
		w.Opacity = a.Opacity
		if w.From, err = mustRawJSON(a.From); err != nil {
			return nil, err
		}
		if w.To, err = mustRawJSON(a.To); err != nil {
			return nil, err
		}
	case AnnotationVerticalBand:
		w.Opacity = a.Opacity
		if w.From, err = mustRawJSON(a.XFrom); err != nil {
			return nil, err
		}
		if w.To, err = mustRawJSON(a.XTo); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unknown annotation type %q", a.Type)
	}
	return json.Marshal(w)
}

func (a *Annotation) UnmarshalJSON(data []byte) error {
	var w annotationWire
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	out := Annotation{Type: w.Type, Label: w.Label, Color: w.Color}
	switch w.Type {
	case AnnotationHorizontalLine:
		if len(w.Value) == 0 || bytes.Equal(bytes.TrimSpace(w.Value), []byte("null")) {
			return errors.New("horizontalLine annotation requires `value`")
		}
		if err := json.Unmarshal(w.Value, &out.Value); err != nil {
			return err
		}
		out.Axis, out.Dashed = w.Axis.effectiveOr(ValueAxisLeft), w.Dashed
	case AnnotationVerticalLine:
		if len(w.Value) == 0 || bytes.Equal(bytes.TrimSpace(w.Value), []byte("null")) {
			return errors.New("verticalLine annotation requires `value`")
		}
		if err := json.Unmarshal(w.Value, &out.XValue); err != nil {
			return err
		}
		out.Dashed = w.Dashed
	case AnnotationHorizontalBand:
		if len(w.From) == 0 || len(w.To) == 0 || bytes.Equal(bytes.TrimSpace(w.From), []byte("null")) || bytes.Equal(bytes.TrimSpace(w.To), []byte("null")) {
			return errors.New("horizontalBand annotation requires `from` and `to`")
		}
		if err := json.Unmarshal(w.From, &out.From); err != nil {
			return err
		}
		if err := json.Unmarshal(w.To, &out.To); err != nil {
			return err
		}
		out.Axis, out.Opacity = w.Axis.effectiveOr(ValueAxisLeft), w.Opacity
	case AnnotationVerticalBand:
		if len(w.From) == 0 || len(w.To) == 0 || bytes.Equal(bytes.TrimSpace(w.From), []byte("null")) || bytes.Equal(bytes.TrimSpace(w.To), []byte("null")) {
			return errors.New("verticalBand annotation requires `from` and `to`")
		}
		if err := json.Unmarshal(w.From, &out.XFrom); err != nil {
			return err
		}
		if err := json.Unmarshal(w.To, &out.XTo); err != nil {
			return err
		}
		out.Opacity = w.Opacity
	default:
		return fmt.Errorf("unknown annotation type %q", w.Type)
	}
	*a = out
	return nil
}

// BarOrientation chooses vertical or horizontal bars/boxplots.
type BarOrientation string

const (
	BarVertical   BarOrientation = "vertical"
	BarHorizontal BarOrientation = "horizontal"
)

func (o BarOrientation) effective() BarOrientation { return effectiveOr(o, BarVertical) }
func (o *BarOrientation) UnmarshalJSON(data []byte) error {
	return unmarshalEnum(data, o, "bar orientation", BarVertical, BarHorizontal)
}

// BarMode chooses grouped, stacked, or percent-stacked bars.
type BarMode string

const (
	BarModeGrouped        BarMode = "grouped"
	BarModeStacked        BarMode = "stacked"
	BarModePercentStacked BarMode = "percentStacked"
)

func (m BarMode) effective() BarMode { return effectiveOr(m, BarModeGrouped) }
func (m *BarMode) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	switch s {
	case "grouped":
		*m = BarModeGrouped
	case "stacked":
		*m = BarModeStacked
	case "percentStacked", "stacked100", "percent":
		*m = BarModePercentStacked
	default:
		return fmt.Errorf("unknown bar mode %q", s)
	}
	return nil
}

// BarSeries represents a single bar series.
type BarSeries struct {
	Name  string     `json:"name"`
	Data  []*float64 `json:"data"`
	Color *string    `json:"color,omitempty"`
}

// BarSpec configures a bar chart.
type BarSpec struct {
	Categories   []string       `json:"categories"`
	Series       []BarSeries    `json:"series"`
	Orientation  BarOrientation `json:"orientation,omitempty"`
	Mode         BarMode        `json:"mode,omitempty"`
	ShowValues   bool           `json:"showValues,omitempty"`
	CornerRadius *float64       `json:"cornerRadius,omitempty"`
}

// Interpolation selects line/area curve interpolation.
type Interpolation string

const (
	InterpLinear     Interpolation = "linear"
	InterpSmooth     Interpolation = "smooth"
	InterpStep       Interpolation = "step"
	InterpStepBefore Interpolation = "stepBefore"
	InterpStepMiddle Interpolation = "stepMiddle"
)

func (in Interpolation) effective() Interpolation { return effectiveOr(in, InterpLinear) }
func (in *Interpolation) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	switch s {
	case "linear":
		*in = InterpLinear
	case "smooth":
		*in = InterpSmooth
	case "step", "stepAfter":
		*in = InterpStep
	case "stepBefore":
		*in = InterpStepBefore
	case "stepMiddle":
		*in = InterpStepMiddle
	default:
		return fmt.Errorf("unknown interpolation %q", s)
	}
	return nil
}

// LineSeries represents a line or area series.
type LineSeries struct {
	Name        string     `json:"name"`
	Data        []*float64 `json:"data"`
	Color       *string    `json:"color,omitempty"`
	Dashed      bool       `json:"dashed,omitempty"`
	StrokeWidth *float64   `json:"strokeWidth,omitempty"`
}

// LineSpec configures a line chart.
type LineSpec struct {
	Categories    []string      `json:"categories,omitempty"`
	XValues       []float64     `json:"xValues,omitempty"`
	Series        []LineSeries  `json:"series"`
	Interpolation Interpolation `json:"interpolation,omitempty"`
	ShowPoints    bool          `json:"showPoints,omitempty"`
	ShowValues    bool          `json:"showValues,omitempty"`
	ConnectNulls  bool          `json:"connectNulls,omitempty"`
}

// AreaMode chooses standard, stacked, or percent-stacked area charts.
type AreaMode string

const (
	AreaModeStandard       AreaMode = "standard"
	AreaModeStacked        AreaMode = "stacked"
	AreaModePercentStacked AreaMode = "percentStacked"
)

func (m AreaMode) effective() AreaMode { return effectiveOr(m, AreaModeStandard) }
func (m *AreaMode) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	switch s {
	case "standard":
		*m = AreaModeStandard
	case "stacked":
		*m = AreaModeStacked
	case "percentStacked", "stacked100", "percent":
		*m = AreaModePercentStacked
	default:
		return fmt.Errorf("unknown area mode %q", s)
	}
	return nil
}

// AreaSpec configures an area chart.
type AreaSpec struct {
	Categories    []string      `json:"categories,omitempty"`
	XValues       []float64     `json:"xValues,omitempty"`
	Series        []LineSeries  `json:"series"`
	Mode          AreaMode      `json:"mode,omitempty"`
	Interpolation Interpolation `json:"interpolation,omitempty"`
	ShowPoints    bool          `json:"showPoints,omitempty"`
	FillOpacity   *float64      `json:"fillOpacity,omitempty"`
	ConnectNulls  bool          `json:"connectNulls,omitempty"`
}

// ScatterPoint represents one point in a scatter or bubble chart.
type ScatterPoint struct {
	X     float64  `json:"x"`
	Y     float64  `json:"y"`
	Size  *float64 `json:"size,omitempty"`
	Label *string  `json:"label,omitempty"`
}

// ScatterSeries represents a scatter or bubble series.
type ScatterSeries struct {
	Name   string         `json:"name"`
	Points []ScatterPoint `json:"points"`
	Color  *string        `json:"color,omitempty"`
}

// ScatterSpec configures a scatter or bubble chart.
type ScatterSpec struct {
	Series      []ScatterSeries `json:"series"`
	PointRadius *float64        `json:"pointRadius,omitempty"`
	MinRadius   *float64        `json:"minRadius,omitempty"`
	MaxRadius   *float64        `json:"maxRadius,omitempty"`
	ShowLabels  bool            `json:"showLabels,omitempty"`
}

// PieLabelFormat controls pie/donut slice label formatting.
type PieLabelFormat string

const (
	PieLabelAuto            PieLabelFormat = "auto"
	PieLabelPercent         PieLabelFormat = "percent"
	PieLabelValue           PieLabelFormat = "value"
	PieLabelLabelAndPercent PieLabelFormat = "labelAndPercent"
	PieLabelLabelAndValue   PieLabelFormat = "labelAndValue"
)

func (f PieLabelFormat) effective() PieLabelFormat { return effectiveOr(f, PieLabelAuto) }
func (f *PieLabelFormat) UnmarshalJSON(data []byte) error {
	return unmarshalEnum(data, f, "pie label format", PieLabelAuto, PieLabelPercent, PieLabelValue, PieLabelLabelAndPercent, PieLabelLabelAndValue)
}

// PieSlice represents one slice in a pie or donut chart.
type PieSlice struct {
	Label string  `json:"label"`
	Value float64 `json:"value"`
	Color *string `json:"color,omitempty"`
}

// PieSpec configures a pie or donut chart.
type PieSpec struct {
	Slices           []PieSlice     `json:"slices"`
	InnerRadiusRatio *float64       `json:"innerRadiusRatio,omitempty"`
	CenterLabel      *string        `json:"centerLabel,omitempty"`
	CenterSublabel   *string        `json:"centerSublabel,omitempty"`
	ShowLabels       *bool          `json:"showLabels,omitempty"`
	LabelFormat      PieLabelFormat `json:"labelFormat,omitempty"`
}

// ComboLineSeries represents a line overlay series in a combo chart.
type ComboLineSeries struct {
	Name        string        `json:"name"`
	Data        []*float64    `json:"data"`
	Axis        ValueAxisSide `json:"axis,omitempty"` // defaults to ValueAxisRight
	Color       *string       `json:"color,omitempty"`
	Dashed      bool          `json:"dashed,omitempty"`
	StrokeWidth *float64      `json:"strokeWidth,omitempty"`
}

func (c ComboLineSeries) effectiveAxis() ValueAxisSide { return c.Axis.effectiveOr(ValueAxisRight) }

// ComboSpec configures a combined bar + dual-axis line chart.
type ComboSpec struct {
	Categories      []string          `json:"categories"`
	Bars            []BarSeries       `json:"bars,omitempty"`
	Lines           []ComboLineSeries `json:"lines,omitempty"`
	BarMode         BarMode           `json:"barMode,omitempty"`
	Interpolation   Interpolation     `json:"interpolation,omitempty"`
	ShowPoints      *bool             `json:"showPoints,omitempty"` // defaults to true
	ShowValues      bool              `json:"showValues,omitempty"`
	BarCornerRadius *float64          `json:"barCornerRadius,omitempty"`
}

func (c ComboSpec) shouldShowPoints() bool { return c.ShowPoints == nil || *c.ShowPoints }

// HeatmapScaleKind identifies the heatmap color scale mode.
type HeatmapScaleKind string

const (
	HeatmapScaleSequential HeatmapScaleKind = "sequential"
	HeatmapScaleDiverging  HeatmapScaleKind = "diverging"
	HeatmapScaleCustom     HeatmapScaleKind = "custom"
)

// HeatmapScale configures sequential, diverging, or custom color interpolation.
type HeatmapScale struct {
	Kind HeatmapScaleKind
	Low  string
	Mid  *string
	High string
}

func (h HeatmapScale) effectiveKind() HeatmapScaleKind {
	return effectiveOr(h.Kind, HeatmapScaleSequential)
}

type heatmapCustomPayload struct {
	Low  string  `json:"low"`
	Mid  *string `json:"mid,omitempty"`
	High string  `json:"high"`
}

type heatmapCustomWire struct {
	Custom *heatmapCustomPayload `json:"custom"`
}

func (h HeatmapScale) MarshalJSON() ([]byte, error) {
	switch h.effectiveKind() {
	case HeatmapScaleSequential:
		return json.Marshal("sequential")
	case HeatmapScaleDiverging:
		return json.Marshal("diverging")
	case HeatmapScaleCustom:
		return json.Marshal(heatmapCustomWire{Custom: &heatmapCustomPayload{Low: h.Low, Mid: h.Mid, High: h.High}})
	default:
		return nil, fmt.Errorf("unknown heatmap scale %q", h.Kind)
	}
}

func (h *HeatmapScale) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return errors.New("empty heatmap colorScale")
	}
	if trimmed[0] == '"' {
		var kind HeatmapScaleKind
		if err := unmarshalEnum(trimmed, &kind, "heatmap colorScale", HeatmapScaleSequential, HeatmapScaleDiverging); err != nil {
			return err
		}
		*h = HeatmapScale{Kind: kind}
		return nil
	}
	var w heatmapCustomWire
	if err := json.Unmarshal(trimmed, &w); err != nil {
		return err
	}
	if w.Custom == nil {
		return errors.New("expected {\"custom\": {\"low\": ..., \"high\": ...}} for custom heatmap colorScale")
	}
	*h = HeatmapScale{Kind: HeatmapScaleCustom, Low: w.Custom.Low, Mid: w.Custom.Mid, High: w.Custom.High}
	return nil
}

// HeatmapSpec configures a matrix heatmap chart.
type HeatmapSpec struct {
	XLabels      []string     `json:"xLabels"`
	YLabels      []string     `json:"yLabels"`
	Values       [][]*float64 `json:"values"`
	ColorScale   HeatmapScale `json:"colorScale"`
	Min          *float64     `json:"min,omitempty"`
	Max          *float64     `json:"max,omitempty"`
	Midpoint     *float64     `json:"midpoint,omitempty"`
	ShowValues   *bool        `json:"showValues,omitempty"`
	ValueFormat  NumberFormat `json:"valueFormat,omitempty"`
	ShowColorBar *bool        `json:"showColorBar,omitempty"`
	CellRadius   *float64     `json:"cellRadius,omitempty"`
	CellGap      *float64     `json:"cellGap,omitempty"`
}

// BoxStats holds Tukey five-number summary, outliers, and optional mean.
type BoxStats struct {
	Min      float64   `json:"min"`
	Q1       float64   `json:"q1"`
	Median   float64   `json:"median"`
	Q3       float64   `json:"q3"`
	Max      float64   `json:"max"`
	Outliers []float64 `json:"outliers,omitempty"`
	Mean     *float64  `json:"mean,omitempty"`
}

// BoxplotGroup defines one group in a boxplot via raw samples or precomputed stats.
type BoxplotGroup struct {
	Label   string    `json:"label"`
	Samples []float64 `json:"samples,omitempty"`
	Stats   *BoxStats `json:"stats,omitempty"`
	Color   *string   `json:"color,omitempty"`
}

// BoxplotSpec configures a box-and-whisker chart.
type BoxplotSpec struct {
	Groups      []BoxplotGroup `json:"groups"`
	Orientation BarOrientation `json:"orientation,omitempty"`
	ShowMean    bool           `json:"showMean,omitempty"`
}

// HistogramMode selects count, percent, or probability density normalization.
type HistogramMode string

const (
	HistogramCount   HistogramMode = "count"
	HistogramPercent HistogramMode = "percent"
	HistogramDensity HistogramMode = "density"
)

func (m HistogramMode) effective() HistogramMode { return effectiveOr(m, HistogramCount) }
func (m *HistogramMode) UnmarshalJSON(data []byte) error {
	return unmarshalEnum(data, m, "histogram mode", HistogramCount, HistogramPercent, HistogramDensity)
}

// HistogramSpec configures a histogram chart.
type HistogramSpec struct {
	Values     []float64     `json:"values"`
	Bins       *int          `json:"bins,omitempty"`
	BinEdges   []float64     `json:"binEdges,omitempty"`
	Normalize  HistogramMode `json:"normalize,omitempty"`
	Color      *string       `json:"color,omitempty"`
	ShowValues bool          `json:"showValues,omitempty"`
	ShowMean   bool          `json:"showMean,omitempty"`
}

// SparklineVariant selects line, area, or bar sparkline rendering.
type SparklineVariant string

const (
	SparklineLine SparklineVariant = "line"
	SparklineArea SparklineVariant = "area"
	SparklineBar  SparklineVariant = "bar"
)

func (v SparklineVariant) effective() SparklineVariant { return effectiveOr(v, SparklineLine) }
func (v *SparklineVariant) UnmarshalJSON(data []byte) error {
	return unmarshalEnum(data, v, "sparkline variant", SparklineLine, SparklineArea, SparklineBar)
}

// SparklineSpec configures an inline sparkline chart.
type SparklineSpec struct {
	Data             []*float64       `json:"data"`
	Variant          SparklineVariant `json:"variant,omitempty"`
	Interpolation    Interpolation    `json:"interpolation,omitempty"`
	Color            *string          `json:"color,omitempty"`
	NegativeColor    *string          `json:"negativeColor,omitempty"`
	HighlightLast    *bool            `json:"highlightLast,omitempty"`
	HighlightExtrema bool             `json:"highlightExtrema,omitempty"`
	Baseline         *float64         `json:"baseline,omitempty"`
}

// ChartKind holds the tagged variant payload for a ChartSpec.
type ChartKind struct {
	Type      ChartType
	Bar       *BarSpec
	Line      *LineSpec
	Area      *AreaSpec
	Scatter   *ScatterSpec
	Bubble    *ScatterSpec
	Pie       *PieSpec
	Donut     *PieSpec
	Combo     *ComboSpec
	Heatmap   *HeatmapSpec
	Boxplot   *BoxplotSpec
	Histogram *HistogramSpec
	Sparkline *SparklineSpec
}

// ChartSpec is the top-level declarative chart specification parsed from JSON/JSONC or constructed in Go.
type ChartSpec struct {
	Title       *string
	Subtitle    *string
	Width       *float64
	Height      *float64
	Legend      LegendPosition
	Palette     []string
	XAxis       AxisSpec
	YAxis       AxisSpec
	Y2Axis      AxisSpec
	Annotations []Annotation
	Kind        ChartKind
}

// NewChartSpec constructs a ChartSpec with sensible defaults for the given ChartKind.
func NewChartSpec(kind ChartKind) ChartSpec {
	return ChartSpec{Legend: LegendAuto, Kind: kind}
}

// ResolvedDimensions returns the concrete (width, height) in pixels, applying chart-family defaults.
func (s *ChartSpec) ResolvedDimensions() (float64, float64) {
	w, h := 680.0, 400.0
	switch s.Kind.Type {
	case ChartTypePie, ChartTypeDonut:
		w, h = 560.0, 380.0
	case ChartTypeHeatmap:
		cols, rows := 1.0, 1.0
		if s.Kind.Heatmap != nil {
			cols = max(1.0, float64(len(s.Kind.Heatmap.XLabels)))
			rows = max(1.0, float64(len(s.Kind.Heatmap.YLabels)))
		}
		w = clampFloat(180.0+cols*54.0, 420.0, 880.0)
		h = clampFloat(140.0+rows*40.0, 280.0, 680.0)
	case ChartTypeSparkline:
		w, h = 160.0, 40.0
	}
	if s.Width != nil {
		w = *s.Width
	}
	if s.Height != nil {
		h = *s.Height
	}
	return w, h
}

type chartCommonWire struct {
	Type        ChartType      `json:"type"`
	Title       *string        `json:"title,omitempty"`
	Subtitle    *string        `json:"subtitle,omitempty"`
	Width       *float64       `json:"width,omitempty"`
	Height      *float64       `json:"height,omitempty"`
	Legend      LegendPosition `json:"legend,omitempty"`
	Palette     []string       `json:"palette,omitempty"`
	XAxis       *AxisSpec      `json:"xAxis,omitempty"`
	YAxis       *AxisSpec      `json:"yAxis,omitempty"`
	Y2Axis      *AxisSpec      `json:"y2Axis,omitempty"`
	Annotations []Annotation   `json:"annotations,omitempty"`
}

func optAxis(a AxisSpec) *AxisSpec {
	if a == (AxisSpec{}) {
		return nil
	}
	return &a
}

func marshalChartVariant[T any](cw chartCommonWire, payload *T, name string) ([]byte, error) {
	if payload == nil {
		return nil, fmt.Errorf("%s chart missing spec", name)
	}
	head, err := json.Marshal(cw)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	if len(body) <= 2 || string(body) == "null" {
		return head, nil
	}
	out := make([]byte, 0, len(head)+len(body))
	out = append(out, head[:len(head)-1]...)
	out = append(out, ',')
	out = append(out, body[1:]...)
	return out, nil
}

func unmarshalChartVariant[T any](data []byte, dst **T) error {
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*dst = &v
	return nil
}

// MarshalJSON serializes ChartSpec in the flattened Rust serde format (`{"type": "...", ...}`).
func (s ChartSpec) MarshalJSON() ([]byte, error) {
	cw := chartCommonWire{
		Type: s.Kind.Type, Title: s.Title, Subtitle: s.Subtitle,
		Width: s.Width, Height: s.Height, Legend: s.Legend.effective(),
		Palette: s.Palette, Annotations: s.Annotations,
		XAxis: optAxis(s.XAxis), YAxis: optAxis(s.YAxis), Y2Axis: optAxis(s.Y2Axis),
	}
	switch s.Kind.Type {
	case ChartTypeBar:
		return marshalChartVariant(cw, s.Kind.Bar, "bar")
	case ChartTypeLine:
		return marshalChartVariant(cw, s.Kind.Line, "line")
	case ChartTypeArea:
		return marshalChartVariant(cw, s.Kind.Area, "area")
	case ChartTypeScatter:
		return marshalChartVariant(cw, s.Kind.Scatter, "scatter")
	case ChartTypeBubble:
		return marshalChartVariant(cw, s.Kind.Bubble, "bubble")
	case ChartTypePie:
		return marshalChartVariant(cw, s.Kind.Pie, "pie")
	case ChartTypeDonut:
		return marshalChartVariant(cw, s.Kind.Donut, "donut")
	case ChartTypeCombo:
		return marshalChartVariant(cw, s.Kind.Combo, "combo")
	case ChartTypeHeatmap:
		return marshalChartVariant(cw, s.Kind.Heatmap, "heatmap")
	case ChartTypeBoxplot:
		return marshalChartVariant(cw, s.Kind.Boxplot, "boxplot")
	case ChartTypeHistogram:
		return marshalChartVariant(cw, s.Kind.Histogram, "histogram")
	case ChartTypeSparkline:
		return marshalChartVariant(cw, s.Kind.Sparkline, "sparkline")
	default:
		return nil, fmt.Errorf("unknown chart type %q", s.Kind.Type)
	}
}

// UnmarshalJSON parses a flattened Rust serde ChartSpec JSON object.
func (s *ChartSpec) UnmarshalJSON(data []byte) error {
	var cw chartCommonWire
	if err := json.Unmarshal(data, &cw); err != nil {
		return err
	}
	if cw.Type == "" {
		return errors.New("missing chart `type` field")
	}
	out := ChartSpec{
		Title: cw.Title, Subtitle: cw.Subtitle, Width: cw.Width, Height: cw.Height,
		Legend: cw.Legend.effective(), Palette: cw.Palette, Annotations: cw.Annotations,
		Kind: ChartKind{Type: cw.Type},
	}
	if cw.XAxis != nil {
		out.XAxis = *cw.XAxis
	}
	if cw.YAxis != nil {
		out.YAxis = *cw.YAxis
	}
	if cw.Y2Axis != nil {
		out.Y2Axis = *cw.Y2Axis
	}
	var err error
	switch cw.Type {
	case ChartTypeBar:
		err = unmarshalChartVariant(data, &out.Kind.Bar)
	case ChartTypeLine:
		err = unmarshalChartVariant(data, &out.Kind.Line)
	case ChartTypeArea:
		err = unmarshalChartVariant(data, &out.Kind.Area)
	case ChartTypeScatter:
		err = unmarshalChartVariant(data, &out.Kind.Scatter)
	case ChartTypeBubble:
		err = unmarshalChartVariant(data, &out.Kind.Bubble)
	case ChartTypePie:
		err = unmarshalChartVariant(data, &out.Kind.Pie)
	case ChartTypeDonut:
		err = unmarshalChartVariant(data, &out.Kind.Donut)
	case ChartTypeCombo:
		err = unmarshalChartVariant(data, &out.Kind.Combo)
	case ChartTypeHeatmap:
		err = unmarshalChartVariant(data, &out.Kind.Heatmap)
	case ChartTypeBoxplot:
		err = unmarshalChartVariant(data, &out.Kind.Boxplot)
	case ChartTypeHistogram:
		err = unmarshalChartVariant(data, &out.Kind.Histogram)
	case ChartTypeSparkline:
		err = unmarshalChartVariant(data, &out.Kind.Sparkline)
	default:
		return fmt.Errorf("unknown chart type %q", cw.Type)
	}
	if err != nil {
		return err
	}
	*s = out
	return nil
}

// StripJSONC strips `//` line comments, `/* ... */` block comments, and trailing commas
// before `}` or `]` in a single linear pass while preserving string contents.
func StripJSONC(input string) (string, error) {
	n := len(input)
	out := make([]byte, 0, n)
	i := 0

	// Strip UTF-8 BOM if present.
	if n >= 3 && input[0] == 0xEF && input[1] == 0xBB && input[2] == 0xBF {
		i = 3
	}

	for i < n {
		b := input[i]
		if b == '"' {
			end := scanJSONCString(input, i)
			out = append(out, input[i:end]...)
			i = end
			continue
		}
		if b == '/' && i+1 < n && input[i+1] == '/' {
			i = skipJSONCLineComment(input, i+2)
			continue
		}
		if b == '/' && i+1 < n && input[i+1] == '*' {
			end, newlines, closed := scanJSONCBlockComment(input, i)
			if !closed {
				return "", errJsoncSyntax(i, "unterminated block comment")
			}
			for range newlines {
				out = append(out, '\n')
			}
			i = end
			continue
		}
		if b == ',' {
			trailing, err := jsoncHasClosingTokenAhead(input, i+1)
			if err != nil {
				return "", err
			}
			if trailing {
				i++
				continue
			}
		}
		out = append(out, b)
		i++
	}

	return validateStrippedJSONC(out)
}

func scanJSONCString(input string, start int) int {
	n := len(input)
	for i := start + 1; i < n; i++ {
		if input[i] == '\\' {
			i++
			continue
		}
		if input[i] == '"' {
			return i + 1
		}
	}
	return n
}

func skipJSONCLineComment(input string, pos int) int {
	for pos < len(input) && input[pos] != '\n' {
		pos++
	}
	return pos
}

func scanJSONCBlockComment(input string, start int) (end int, newlines int, closed bool) {
	n := len(input)
	for i := start + 2; i+1 < n; i++ {
		if input[i] == '*' && input[i+1] == '/' {
			return i + 2, newlines, true
		}
		if input[i] == '\n' {
			newlines++
		}
	}
	return n, newlines, false
}

func jsoncHasClosingTokenAhead(input string, pos int) (bool, error) {
	n := len(input)
	for pos < n {
		lb := input[pos]
		if isASCIIWhitespace(lb) {
			pos++
			continue
		}
		if lb == '/' && pos+1 < n && input[pos+1] == '/' {
			pos = skipJSONCLineComment(input, pos+2)
			continue
		}
		if lb == '/' && pos+1 < n && input[pos+1] == '*' {
			end, _, closed := scanJSONCBlockComment(input, pos)
			if !closed {
				return false, errJsoncSyntax(pos, "unterminated block comment")
			}
			pos = end
			continue
		}
		return lb == '}' || lb == ']', nil
	}
	return false, nil
}

func validateStrippedJSONC(out []byte) (string, error) {
	if !utf8.Valid(out) {
		validUpTo := 0
		for validUpTo < len(out) {
			r, size := utf8.DecodeRune(out[validUpTo:])
			if r == utf8.RuneError && size == 1 {
				break
			}
			validUpTo += size
		}
		return "", errJsoncSyntax(validUpTo, "invalid UTF-8 after stripping comments")
	}
	return string(out), nil
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v'
}

// ParseSpec parses a JSON or JSONC chart specification string and validates all domain invariants.
func ParseSpec(input string) (*ChartSpec, error) {
	if len(input) > MaxInputBytes {
		return nil, errInputTooLarge(len(input), MaxInputBytes)
	}
	cleanJSON, err := StripJSONC(input)
	if err != nil {
		return nil, err
	}
	var spec ChartSpec
	if err := json.Unmarshal([]byte(cleanJSON), &spec); err != nil {
		return nil, errJsonParse(err)
	}
	if err := ValidateSpec(&spec); err != nil {
		return nil, err
	}
	return &spec, nil
}

// ErrorKind classifies structured errors returned when parsing, validating, or rendering a chart.
type ErrorKind uint8

const (
	ErrInputTooLarge ErrorKind = iota + 1
	ErrJsoncSyntax
	ErrJsonParse
	ErrInvalidDimension
	ErrEmptyData
	ErrLengthMismatch
	ErrNonFiniteValue
	ErrOutOfRange
	ErrInvalidAxis
	ErrInvalidColor
	ErrLimitExceeded
	ErrRender
)

// ChartError is a structured error returned when parsing, validating, or rendering a chart.
type ChartError struct {
	Kind        ErrorKind
	Field       string
	Axis        string
	Value       string
	Message     string
	Offset      int
	ActualBytes int
	MaxBytes    int
	Expected    int
	Actual      int
	Max         int
	Cause       error
}

// Error implements the error interface with messages matching v/chart/src/error.rs.
func (e *ChartError) Error() string {
	if e == nil {
		return "<nil>"
	}
	switch e.Kind {
	case ErrInputTooLarge:
		return fmt.Sprintf("chart input exceeds maximum size of %d bytes (got %d bytes)", e.MaxBytes, e.ActualBytes)
	case ErrJsoncSyntax:
		return fmt.Sprintf("JSONC syntax error at byte %d: %s", e.Offset, e.Message)
	case ErrJsonParse:
		if e.Cause != nil {
			return fmt.Sprintf("failed to parse chart specification JSON: %v", e.Cause)
		}
		return "failed to parse chart specification JSON: " + e.Message
	case ErrInvalidDimension:
		return fmt.Sprintf("invalid chart dimension `%s`: %s", e.Field, e.Message)
	case ErrEmptyData:
		return fmt.Sprintf("empty dataset in `%s`: %s", e.Field, e.Message)
	case ErrLengthMismatch:
		return fmt.Sprintf("mismatched length in `%s`: expected %d, got %d", e.Field, e.Expected, e.Actual)
	case ErrNonFiniteValue:
		return fmt.Sprintf("non-finite number (NaN or Infinity) in `%s`", e.Field)
	case ErrOutOfRange:
		return fmt.Sprintf("out-of-range value in `%s`: %s", e.Field, e.Message)
	case ErrInvalidAxis:
		return fmt.Sprintf("invalid axis `%s`: %s", e.Axis, e.Message)
	case ErrInvalidColor:
		return fmt.Sprintf("invalid color `%s` in `%s`: %s", e.Value, e.Field, e.Message)
	case ErrLimitExceeded:
		return fmt.Sprintf("guardrail limit exceeded for `%s`: maximum is %d, got %d", e.Field, e.Max, e.Actual)
	case ErrRender:
		if e.Cause != nil {
			return fmt.Sprintf("chart render failed: %s: %v", e.Message, e.Cause)
		}
		return "chart render failed: " + e.Message
	default:
		if e.Message != "" {
			return e.Message
		}
		return "chart error"
	}
}

// Unwrap returns the underlying error cause, if any.
func (e *ChartError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func errInputTooLarge(actualBytes, maxBytes int) error {
	return &ChartError{Kind: ErrInputTooLarge, ActualBytes: actualBytes, MaxBytes: maxBytes}
}

func errJsoncSyntax(offset int, message string) error {
	return &ChartError{Kind: ErrJsoncSyntax, Offset: offset, Message: message}
}

func errJsonParse(cause error) error {
	return &ChartError{Kind: ErrJsonParse, Cause: cause}
}

func errInvalidDimension(field, message string) error {
	return &ChartError{Kind: ErrInvalidDimension, Field: field, Message: message}
}

func errEmptyData(field, message string) error {
	return &ChartError{Kind: ErrEmptyData, Field: field, Message: message}
}

func errLengthMismatch(field string, expected, actual int) error {
	return &ChartError{Kind: ErrLengthMismatch, Field: field, Expected: expected, Actual: actual}
}

func errNonFiniteValue(field string) error {
	return &ChartError{Kind: ErrNonFiniteValue, Field: field}
}

func errOutOfRange(field, message string) error {
	return &ChartError{Kind: ErrOutOfRange, Field: field, Message: message}
}

func errInvalidAxis(axis, message string) error {
	return &ChartError{Kind: ErrInvalidAxis, Axis: axis, Message: message}
}

func errInvalidColor(field, value, message string) error {
	return &ChartError{Kind: ErrInvalidColor, Field: field, Value: value, Message: message}
}

func errLimitExceeded(field string, maxVal, actual int) error {
	return &ChartError{Kind: ErrLimitExceeded, Field: field, Max: maxVal, Actual: actual}
}

func errRender(message string, cause error) error {
	return &ChartError{Kind: ErrRender, Message: message, Cause: cause}
}
