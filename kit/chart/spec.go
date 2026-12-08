package chart

import (
	"bytes"
	"encoding/json"
	"fmt"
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

func (l LegendPosition) effective() LegendPosition {
	if l == "" {
		return LegendAuto
	}
	return l
}

func (l *LegendPosition) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	switch LegendPosition(s) {
	case LegendAuto, LegendTop, LegendBottom, LegendRight, LegendNone:
		*l = LegendPosition(s)
		return nil
	default:
		return fmt.Errorf("unknown legend position %q", s)
	}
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

func (f NumberFormat) effective() NumberFormat {
	if f == "" {
		return FormatNumber
	}
	return f
}

func (f *NumberFormat) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	switch NumberFormat(s) {
	case FormatNumber, FormatCompact, FormatPercent, FormatCurrency, FormatDuration:
		*f = NumberFormat(s)
		return nil
	default:
		return fmt.Errorf("unknown number format %q", s)
	}
}

// AxisScale selects linear or logarithmic scaling.
type AxisScale string

const (
	AxisScaleLinear AxisScale = "linear"
	AxisScaleLog    AxisScale = "log"
)

func (a AxisScale) effective() AxisScale {
	if a == "" {
		return AxisScaleLinear
	}
	return a
}

func (a *AxisScale) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	switch AxisScale(s) {
	case AxisScaleLinear, AxisScaleLog:
		*a = AxisScale(s)
		return nil
	default:
		return fmt.Errorf("unknown axis scale %q", s)
	}
}

// ValueAxisSide identifies left or right Y axis.
type ValueAxisSide string

const (
	ValueAxisLeft  ValueAxisSide = "left"
	ValueAxisRight ValueAxisSide = "right"
)

func (v ValueAxisSide) effectiveOr(def ValueAxisSide) ValueAxisSide {
	if v == "" {
		return def
	}
	return v
}

func (v *ValueAxisSide) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	switch ValueAxisSide(s) {
	case ValueAxisLeft, ValueAxisRight:
		*v = ValueAxisSide(s)
		return nil
	default:
		return fmt.Errorf("unknown value axis side %q", s)
	}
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

// XRefNumber creates a numeric XRef.
func XRefNumber(v float64) XRef {
	return XRef{IsNumber: true, Number: v}
}

// XRefCategory creates a category-label XRef.
func XRefCategory(s string) XRef {
	return XRef{IsNumber: false, Category: s}
}

func (x XRef) MarshalJSON() ([]byte, error) {
	if x.IsNumber {
		return json.Marshal(x.Number)
	}
	return json.Marshal(x.Category)
}

func (x *XRef) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return fmt.Errorf("empty XRef")
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		x.IsNumber = false
		x.Number = 0
		x.Category = s
		return nil
	}
	var num float64
	if err := json.Unmarshal(trimmed, &num); err != nil {
		return fmt.Errorf("expected number or string for XRef: %w", err)
	}
	x.IsNumber = true
	x.Number = num
	x.Category = ""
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

func (a Annotation) isDashed() bool {
	if a.Dashed == nil {
		return true
	}
	return *a.Dashed
}

type annotationTypeHeader struct {
	Type AnnotationType `json:"type"`
}

type horizontalLineWire struct {
	Type   AnnotationType `json:"type"`
	Value  *float64       `json:"value"`
	Axis   ValueAxisSide  `json:"axis,omitempty"`
	Label  *string        `json:"label,omitempty"`
	Color  *string        `json:"color,omitempty"`
	Dashed *bool          `json:"dashed,omitempty"`
}

type verticalLineWire struct {
	Type   AnnotationType `json:"type"`
	Value  *XRef          `json:"value"`
	Label  *string        `json:"label,omitempty"`
	Color  *string        `json:"color,omitempty"`
	Dashed *bool          `json:"dashed,omitempty"`
}

type horizontalBandWire struct {
	Type    AnnotationType `json:"type"`
	From    *float64       `json:"from"`
	To      *float64       `json:"to"`
	Axis    ValueAxisSide  `json:"axis,omitempty"`
	Label   *string        `json:"label,omitempty"`
	Color   *string        `json:"color,omitempty"`
	Opacity *float64       `json:"opacity,omitempty"`
}

type verticalBandWire struct {
	Type    AnnotationType `json:"type"`
	From    *XRef          `json:"from"`
	To      *XRef          `json:"to"`
	Label   *string        `json:"label,omitempty"`
	Color   *string        `json:"color,omitempty"`
	Opacity *float64       `json:"opacity,omitempty"`
}

func (a Annotation) MarshalJSON() ([]byte, error) {
	switch a.Type {
	case AnnotationHorizontalLine:
		dashed := a.isDashed()
		return json.Marshal(horizontalLineWire{
			Type:   AnnotationHorizontalLine,
			Value:  new(a.Value),
			Axis:   a.Axis.effectiveOr(ValueAxisLeft),
			Label:  a.Label,
			Color:  a.Color,
			Dashed: &dashed,
		})
	case AnnotationVerticalLine:
		dashed := a.isDashed()
		xv := a.XValue
		return json.Marshal(verticalLineWire{
			Type:   AnnotationVerticalLine,
			Value:  &xv,
			Label:  a.Label,
			Color:  a.Color,
			Dashed: &dashed,
		})
	case AnnotationHorizontalBand:
		return json.Marshal(horizontalBandWire{
			Type:    AnnotationHorizontalBand,
			From:    new(a.From),
			To:      new(a.To),
			Axis:    a.Axis.effectiveOr(ValueAxisLeft),
			Label:   a.Label,
			Color:   a.Color,
			Opacity: a.Opacity,
		})
	case AnnotationVerticalBand:
		xf, xt := a.XFrom, a.XTo
		return json.Marshal(verticalBandWire{
			Type:    AnnotationVerticalBand,
			From:    &xf,
			To:      &xt,
			Label:   a.Label,
			Color:   a.Color,
			Opacity: a.Opacity,
		})
	default:
		return nil, fmt.Errorf("unknown annotation type %q", a.Type)
	}
}

func (a *Annotation) UnmarshalJSON(data []byte) error {
	var hdr annotationTypeHeader
	if err := json.Unmarshal(data, &hdr); err != nil {
		return err
	}
	switch hdr.Type {
	case AnnotationHorizontalLine:
		var w horizontalLineWire
		if err := json.Unmarshal(data, &w); err != nil {
			return err
		}
		if w.Value == nil {
			return fmt.Errorf("horizontalLine annotation requires `value`")
		}
		*a = Annotation{
			Type:   AnnotationHorizontalLine,
			Value:  *w.Value,
			Axis:   w.Axis.effectiveOr(ValueAxisLeft),
			Label:  w.Label,
			Color:  w.Color,
			Dashed: w.Dashed,
		}
		return nil
	case AnnotationVerticalLine:
		var w verticalLineWire
		if err := json.Unmarshal(data, &w); err != nil {
			return err
		}
		if w.Value == nil {
			return fmt.Errorf("verticalLine annotation requires `value`")
		}
		*a = Annotation{
			Type:   AnnotationVerticalLine,
			XValue: *w.Value,
			Label:  w.Label,
			Color:  w.Color,
			Dashed: w.Dashed,
		}
		return nil
	case AnnotationHorizontalBand:
		var w horizontalBandWire
		if err := json.Unmarshal(data, &w); err != nil {
			return err
		}
		if w.From == nil || w.To == nil {
			return fmt.Errorf("horizontalBand annotation requires `from` and `to`")
		}
		*a = Annotation{
			Type:    AnnotationHorizontalBand,
			From:    *w.From,
			To:      *w.To,
			Axis:    w.Axis.effectiveOr(ValueAxisLeft),
			Label:   w.Label,
			Color:   w.Color,
			Opacity: w.Opacity,
		}
		return nil
	case AnnotationVerticalBand:
		var w verticalBandWire
		if err := json.Unmarshal(data, &w); err != nil {
			return err
		}
		if w.From == nil || w.To == nil {
			return fmt.Errorf("verticalBand annotation requires `from` and `to`")
		}
		*a = Annotation{
			Type:    AnnotationVerticalBand,
			XFrom:   *w.From,
			XTo:     *w.To,
			Label:   w.Label,
			Color:   w.Color,
			Opacity: w.Opacity,
		}
		return nil
	default:
		return fmt.Errorf("unknown annotation type %q", hdr.Type)
	}
}

// BarOrientation chooses vertical or horizontal bars/boxplots.
type BarOrientation string

const (
	BarVertical   BarOrientation = "vertical"
	BarHorizontal BarOrientation = "horizontal"
)

func (o BarOrientation) effective() BarOrientation {
	if o == "" {
		return BarVertical
	}
	return o
}

func (o *BarOrientation) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	switch BarOrientation(s) {
	case BarVertical, BarHorizontal:
		*o = BarOrientation(s)
		return nil
	default:
		return fmt.Errorf("unknown bar orientation %q", s)
	}
}

// BarMode chooses grouped, stacked, or percent-stacked bars.
type BarMode string

const (
	BarModeGrouped        BarMode = "grouped"
	BarModeStacked        BarMode = "stacked"
	BarModePercentStacked BarMode = "percentStacked"
)

func (m BarMode) effective() BarMode {
	if m == "" {
		return BarModeGrouped
	}
	return m
}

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

func (in Interpolation) effective() Interpolation {
	if in == "" {
		return InterpLinear
	}
	return in
}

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

func (m AreaMode) effective() AreaMode {
	if m == "" {
		return AreaModeStandard
	}
	return m
}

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

func (f PieLabelFormat) effective() PieLabelFormat {
	if f == "" {
		return PieLabelAuto
	}
	return f
}

func (f *PieLabelFormat) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	switch PieLabelFormat(s) {
	case PieLabelAuto, PieLabelPercent, PieLabelValue, PieLabelLabelAndPercent, PieLabelLabelAndValue:
		*f = PieLabelFormat(s)
		return nil
	default:
		return fmt.Errorf("unknown pie label format %q", s)
	}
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

func (c ComboLineSeries) effectiveAxis() ValueAxisSide {
	return c.Axis.effectiveOr(ValueAxisRight)
}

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

func (c ComboSpec) shouldShowPoints() bool {
	if c.ShowPoints == nil {
		return true
	}
	return *c.ShowPoints
}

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
	if h.Kind == "" {
		return HeatmapScaleSequential
	}
	return h.Kind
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
		return json.Marshal(heatmapCustomWire{
			Custom: &heatmapCustomPayload{
				Low:  h.Low,
				Mid:  h.Mid,
				High: h.High,
			},
		})
	default:
		return nil, fmt.Errorf("unknown heatmap scale %q", h.Kind)
	}
}

func (h *HeatmapScale) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return fmt.Errorf("empty heatmap colorScale")
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		switch s {
		case "sequential":
			*h = HeatmapScale{Kind: HeatmapScaleSequential}
			return nil
		case "diverging":
			*h = HeatmapScale{Kind: HeatmapScaleDiverging}
			return nil
		default:
			return fmt.Errorf("unknown heatmap colorScale %q", s)
		}
	}
	var w heatmapCustomWire
	if err := json.Unmarshal(trimmed, &w); err != nil {
		return err
	}
	if w.Custom == nil {
		return fmt.Errorf("expected {\"custom\": {\"low\": ..., \"high\": ...}} for custom heatmap colorScale")
	}
	*h = HeatmapScale{
		Kind: HeatmapScaleCustom,
		Low:  w.Custom.Low,
		Mid:  w.Custom.Mid,
		High: w.Custom.High,
	}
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

func (m HistogramMode) effective() HistogramMode {
	if m == "" {
		return HistogramCount
	}
	return m
}

func (m *HistogramMode) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	switch HistogramMode(s) {
	case HistogramCount, HistogramPercent, HistogramDensity:
		*m = HistogramMode(s)
		return nil
	default:
		return fmt.Errorf("unknown histogram mode %q", s)
	}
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

func (v SparklineVariant) effective() SparklineVariant {
	if v == "" {
		return SparklineLine
	}
	return v
}

func (v *SparklineVariant) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	switch SparklineVariant(s) {
	case SparklineLine, SparklineArea, SparklineBar:
		*v = SparklineVariant(s)
		return nil
	default:
		return fmt.Errorf("unknown sparkline variant %q", s)
	}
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
	return ChartSpec{
		Legend: LegendAuto,
		Kind:   kind,
	}
}

// ResolvedDimensions returns the concrete (width, height) in pixels, applying chart-family defaults.
func (s *ChartSpec) ResolvedDimensions() (float64, float64) {
	var defaultW, defaultH float64
	switch s.Kind.Type {
	case ChartTypePie, ChartTypeDonut:
		defaultW, defaultH = 560.0, 380.0
	case ChartTypeHeatmap:
		cols := 1.0
		rows := 1.0
		if s.Kind.Heatmap != nil {
			if len(s.Kind.Heatmap.XLabels) > 1 {
				cols = float64(len(s.Kind.Heatmap.XLabels))
			}
			if len(s.Kind.Heatmap.YLabels) > 1 {
				rows = float64(len(s.Kind.Heatmap.YLabels))
			}
		}
		defaultW = clampFloat(180.0+cols*54.0, 420.0, 880.0)
		defaultH = clampFloat(140.0+rows*40.0, 280.0, 680.0)
	case ChartTypeSparkline:
		defaultW, defaultH = 160.0, 40.0
	default:
		defaultW, defaultH = 680.0, 400.0
	}
	w, h := defaultW, defaultH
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

func (s ChartSpec) commonWire() chartCommonWire {
	w := chartCommonWire{
		Type:        s.Kind.Type,
		Title:       s.Title,
		Subtitle:    s.Subtitle,
		Width:       s.Width,
		Height:      s.Height,
		Legend:      s.Legend.effective(),
		Palette:     s.Palette,
		Annotations: s.Annotations,
	}
	if !isZeroAxis(s.XAxis) {
		a := s.XAxis
		w.XAxis = &a
	}
	if !isZeroAxis(s.YAxis) {
		a := s.YAxis
		w.YAxis = &a
	}
	if !isZeroAxis(s.Y2Axis) {
		a := s.Y2Axis
		w.Y2Axis = &a
	}
	return w
}

func isZeroAxis(a AxisSpec) bool {
	return a.Label == nil &&
		a.Format == "" &&
		a.CurrencySymbol == nil &&
		a.Decimals == nil &&
		a.Min == nil &&
		a.Max == nil &&
		a.Gridlines == nil &&
		a.Scale == "" &&
		a.TickCount == nil
}

// MarshalJSON serializes ChartSpec in the flattened Rust serde format (`{"type": "...", ...}`).
func (s ChartSpec) MarshalJSON() ([]byte, error) {
	cw := s.commonWire()
	switch s.Kind.Type {
	case ChartTypeBar:
		if s.Kind.Bar == nil {
			return nil, fmt.Errorf("bar chart missing BarSpec")
		}
		return json.Marshal(struct {
			chartCommonWire
			*BarSpec
		}{cw, s.Kind.Bar})
	case ChartTypeLine:
		if s.Kind.Line == nil {
			return nil, fmt.Errorf("line chart missing LineSpec")
		}
		return json.Marshal(struct {
			chartCommonWire
			*LineSpec
		}{cw, s.Kind.Line})
	case ChartTypeArea:
		if s.Kind.Area == nil {
			return nil, fmt.Errorf("area chart missing AreaSpec")
		}
		return json.Marshal(struct {
			chartCommonWire
			*AreaSpec
		}{cw, s.Kind.Area})
	case ChartTypeScatter:
		if s.Kind.Scatter == nil {
			return nil, fmt.Errorf("scatter chart missing ScatterSpec")
		}
		return json.Marshal(struct {
			chartCommonWire
			*ScatterSpec
		}{cw, s.Kind.Scatter})
	case ChartTypeBubble:
		if s.Kind.Bubble == nil {
			return nil, fmt.Errorf("bubble chart missing ScatterSpec")
		}
		return json.Marshal(struct {
			chartCommonWire
			*ScatterSpec
		}{cw, s.Kind.Bubble})
	case ChartTypePie:
		if s.Kind.Pie == nil {
			return nil, fmt.Errorf("pie chart missing PieSpec")
		}
		return json.Marshal(struct {
			chartCommonWire
			*PieSpec
		}{cw, s.Kind.Pie})
	case ChartTypeDonut:
		if s.Kind.Donut == nil {
			return nil, fmt.Errorf("donut chart missing PieSpec")
		}
		return json.Marshal(struct {
			chartCommonWire
			*PieSpec
		}{cw, s.Kind.Donut})
	case ChartTypeCombo:
		if s.Kind.Combo == nil {
			return nil, fmt.Errorf("combo chart missing ComboSpec")
		}
		return json.Marshal(struct {
			chartCommonWire
			*ComboSpec
		}{cw, s.Kind.Combo})
	case ChartTypeHeatmap:
		if s.Kind.Heatmap == nil {
			return nil, fmt.Errorf("heatmap chart missing HeatmapSpec")
		}
		return json.Marshal(struct {
			chartCommonWire
			*HeatmapSpec
		}{cw, s.Kind.Heatmap})
	case ChartTypeBoxplot:
		if s.Kind.Boxplot == nil {
			return nil, fmt.Errorf("boxplot chart missing BoxplotSpec")
		}
		return json.Marshal(struct {
			chartCommonWire
			*BoxplotSpec
		}{cw, s.Kind.Boxplot})
	case ChartTypeHistogram:
		if s.Kind.Histogram == nil {
			return nil, fmt.Errorf("histogram chart missing HistogramSpec")
		}
		return json.Marshal(struct {
			chartCommonWire
			*HistogramSpec
		}{cw, s.Kind.Histogram})
	case ChartTypeSparkline:
		if s.Kind.Sparkline == nil {
			return nil, fmt.Errorf("sparkline chart missing SparklineSpec")
		}
		return json.Marshal(struct {
			chartCommonWire
			*SparklineSpec
		}{cw, s.Kind.Sparkline})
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
		return fmt.Errorf("missing chart `type` field")
	}

	out := ChartSpec{
		Title:       cw.Title,
		Subtitle:    cw.Subtitle,
		Width:       cw.Width,
		Height:      cw.Height,
		Legend:      cw.Legend.effective(),
		Palette:     cw.Palette,
		Annotations: cw.Annotations,
		Kind:        ChartKind{Type: cw.Type},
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

	switch cw.Type {
	case ChartTypeBar:
		var v BarSpec
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		out.Kind.Bar = &v
	case ChartTypeLine:
		var v LineSpec
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		out.Kind.Line = &v
	case ChartTypeArea:
		var v AreaSpec
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		out.Kind.Area = &v
	case ChartTypeScatter:
		var v ScatterSpec
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		out.Kind.Scatter = &v
	case ChartTypeBubble:
		var v ScatterSpec
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		out.Kind.Bubble = &v
	case ChartTypePie:
		var v PieSpec
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		out.Kind.Pie = &v
	case ChartTypeDonut:
		var v PieSpec
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		out.Kind.Donut = &v
	case ChartTypeCombo:
		var v ComboSpec
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		out.Kind.Combo = &v
	case ChartTypeHeatmap:
		var v HeatmapSpec
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		out.Kind.Heatmap = &v
	case ChartTypeBoxplot:
		var v BoxplotSpec
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		out.Kind.Boxplot = &v
	case ChartTypeHistogram:
		var v HistogramSpec
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		out.Kind.Histogram = &v
	case ChartTypeSparkline:
		var v SparklineSpec
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		out.Kind.Sparkline = &v
	default:
		return fmt.Errorf("unknown chart type %q", cw.Type)
	}

	*s = out
	return nil
}
