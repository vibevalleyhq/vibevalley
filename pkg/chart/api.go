package chart

import (
	"github.com/egoist/mygo/ui"
)

// RGB represents a concrete sRGB color with 8-bit channels.
type RGB struct {
	R uint8
	G uint8
	B uint8
}

// NormRect is a normalized `[0.0, 1.0]` rectangle relative to the rendered chart viewport `(width, height)`.
type NormRect struct {
	X      float64
	Y      float64
	Width  float64
	Height float64
}

// SeriesMeta preserves series metadata for interactive legends and tooltips.
type SeriesMeta struct {
	Index int
	Name  string
	Color string
}

// DatumHit is a single datum coordinate and formatted telemetry inside a vertical column.
type DatumHit struct {
	SeriesIndex    int
	SeriesName     string
	Color          string
	Value          *float64
	FormattedValue string
	Delta          *float64
	FormattedDelta *string
	XNorm          float64
	YNorm          float64
	RectNorm       *NormRect
}

// ColumnHit groups all series values at one X category/coordinate for vertical crosshairs.
type ColumnHit struct {
	Index   int
	Label   string
	XNorm   float64
	BandX0  float64
	BandX1  float64
	Entries []DatumHit
}

// PieSectorGeometry holds polar sector metadata for pie/donut slice hit testing.
type PieSectorGeometry struct {
	CXNorm     float64
	CYNorm     float64
	InnerRNorm float64
	OuterRNorm float64
	StartRad   float64
	EndRad     float64
	Percent    float64
}

// PointHit is an individual 2D hit target (horizontal bars, scatter/bubble, pie/donut, heatmap, stats).
type PointHit struct {
	SeriesIndex    int
	SeriesName     string
	Category       string
	Color          string
	Value          float64
	FormattedValue string
	Delta          *float64
	FormattedDelta *string
	XNorm          float64
	YNorm          float64
	RectNorm       *NormRect
	PieSector      *PieSectorGeometry
}

// HoverTarget is the result of hit-testing a normalized `(nx, ny)` cursor position.
type HoverTarget struct {
	Index          int
	Title          string
	CrosshairXNorm *float64
	Entries        []DatumHit
}

// HitMap holds structured hit-test geometry emitted alongside rendered chart output.
type HitMap struct {
	Width      float64
	Height     float64
	Plot       NormRect
	Categories []string
	Series     []SeriesMeta
	Columns    []ColumnHit
	Points     []PointHit
}

// Rect is an axis-aligned rectangle in chart pixel coordinates.
type Rect struct {
	X      float64
	Y      float64
	Width  float64
	Height float64
}

// TextMetrics is the measured bounding box of a single line of text in CSS/SVG pixels.
type TextMetrics struct {
	Width  float64
	Height float64
}

// TextMeasurer is a pluggable text measurement hook so callers (e.g. mygo/ui Painter)
// can supply exact shaped font metrics while keeping a deterministic pure-Go default.
type TextMeasurer interface {
	Measure(text string, fontSize float64, bold bool) TextMetrics
}

// Scene holds pre-laid-out vector draw commands and hit-test geometry for fast,
// repeated direct GPU rendering onto a mygo/ui *ui.Painter (e.g. across hover/animation frames).
type Scene struct {
	Width  float64
	Height float64
	HitMap HitMap
	tokens paintTokens
	ops    []drawOp
	paths  []*ui.Path // lazily or eagerly parsed SVG paths indexed by op position
}

// PainterOptions controls how a Spec or Scene is painted onto a *ui.Painter.
type PainterOptions struct {
	// Viewport positions and optionally scales/clips the chart inside the given DIP rect.
	// When Viewport.W > 0 && Viewport.H > 0 and Fit is true, the chart is uniformly scaled
	// and centered inside Viewport; otherwise it is translated to (Viewport.X, Viewport.Y)
	// and scaled by Scale (default 1.0).
	Viewport ui.Rect
	// Fit uniformly scales the chart to fit inside Viewport when Viewport has non-zero size.
	Fit bool
	// Scale applies a uniform scale factor when Fit is false (values <= 0 default to 1.0).
	Scale float32
	// Clip clips drawing to Viewport when Viewport has non-zero size.
	Clip bool
	// FillBackground paints the resolved theme background rectangle before drawing chart geometry.
	FillBackground bool
	// Selected optionally draws an active selection ring and value badge for a chosen datum/column.
	Selected *HoverTarget
	// Hover optionally draws an interactive crosshair and active datum highlight overlay.
	Hover *HoverTarget
	// Render configures theme and text measurement when using PaintSpec.
	Render *RenderOptions
}

// RenderOptions controls chart rendering (theme mode and pluggable text measurer).
type RenderOptions struct {
	Theme    ThemeMode
	Measurer TextMeasurer
}

// RenderedChart is the output of rendering a chart specification into pure SVG plus hit-test geometry.
type RenderedChart struct {
	SVG    string
	Width  float64
	Height float64
	HitMap HitMap
}

// Type enumerates the closed set of supported chart families.
type Type string

const (
	ChartTypeBar       Type = "bar"
	ChartTypeLine      Type = "line"
	ChartTypeArea      Type = "area"
	ChartTypeScatter   Type = "scatter"
	ChartTypeBubble    Type = "bubble"
	ChartTypePie       Type = "pie"
	ChartTypeDonut     Type = "donut"
	ChartTypeCombo     Type = "combo"
	ChartTypeHeatmap   Type = "heatmap"
	ChartTypeBoxplot   Type = "boxplot"
	ChartTypeHistogram Type = "histogram"
	ChartTypeSparkline Type = "sparkline"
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

// NumberFormat selects numeric formatting for ticks, labels, and hit-map telemetry.
type NumberFormat string

const (
	FormatNumber   NumberFormat = "number"
	FormatCompact  NumberFormat = "compact"
	FormatPercent  NumberFormat = "percent"
	FormatCurrency NumberFormat = "currency"
	FormatDuration NumberFormat = "duration"
)

// AxisScale selects linear or logarithmic scaling.
type AxisScale string

const (
	AxisScaleLinear AxisScale = "linear"
	AxisScaleLog    AxisScale = "log"
)

// ValueAxisSide identifies left or right Y axis.
type ValueAxisSide string

const (
	ValueAxisLeft  ValueAxisSide = "left"
	ValueAxisRight ValueAxisSide = "right"
)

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

// BarOrientation chooses vertical or horizontal bars/boxplots.
type BarOrientation string

const (
	BarVertical   BarOrientation = "vertical"
	BarHorizontal BarOrientation = "horizontal"
)

// BarMode chooses grouped, stacked, or percent-stacked bars.
type BarMode string

const (
	BarModeGrouped        BarMode = "grouped"
	BarModeStacked        BarMode = "stacked"
	BarModePercentStacked BarMode = "percentStacked"
)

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

// Kind holds the tagged variant payload for a Spec.
type Kind struct {
	Type      Type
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

// Spec is the top-level declarative chart specification parsed from JSON/JSONC or constructed in Go.
type Spec struct {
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
	Kind        Kind
}

// ThemePalette holds concrete colors matching VibeValley's warm workbench aesthetic.
type ThemePalette struct {
	Background        string
	Surface           string
	Text              string
	TextMuted         string
	TextFaint         string
	Axis              string
	Grid              string
	Border            string
	Annotation        string
	Negative          string
	Series            []string
	HeatmapSequential [5]string
	HeatmapDiverging  [5]string
	FontFamily        string
}

// ThemeMode controls whether emitted SVG uses concrete resolved hex colors
// or CSS custom properties with concrete fallbacks.
type ThemeMode struct {
	Palette      *ThemePalette
	CSSVariables bool
}

// ParseSpec parses a JSON or JSONC chart specification string and validates all domain invariants.
func ParseSpec(input string) (*Spec, error) {
	return parseSpecImpl(input)
}

// CompileScene validates and lays out a Spec into a reusable vector Scene
// that can be painted directly onto a mygo/ui *ui.Painter without recomputing layout.
func CompileScene(spec *Spec, opts *RenderOptions) (*Scene, error) {
	return compileSceneImpl(spec, opts)
}

// PaintSpec validates, compiles, and paints a Spec directly onto a mygo/ui *ui.Painter,
// returning its HitMap for interactive pointer hit testing.
func PaintSpec(p *ui.Painter, spec *Spec, opts *PainterOptions) (HitMap, error) {
	return paintSpecImpl(p, spec, opts)
}

// PaintScene paints a compiled Scene onto a mygo/ui *ui.Painter with optional viewport,
// background fill, and hover/highlight overlays. A nil Painter or nil Scene is a safe no-op.
func PaintScene(p *ui.Painter, scene *Scene, opts *PainterOptions) {
	paintSceneImpl(p, scene, opts)
}

// LightRenderOptions returns light-theme rendering options.
func LightRenderOptions() RenderOptions {
	return lightRenderOptionsImpl()
}

// DarkRenderOptions returns dark-theme rendering options.
func DarkRenderOptions() RenderOptions {
	return darkRenderOptionsImpl()
}

// RenderJSON parses JSON/JSONC input, validates it, and renders SVG + hit map.
func RenderJSON(input string, opts *RenderOptions) (*RenderedChart, error) {
	return renderJSONImpl(input, opts)
}

// Pointer helper constructors for ergonomic Go Spec literals.
//
//go:fix inline
func FloatPtr(v float64) *float64 {
	return floatPtrImpl(v)
}

//go:fix inline
func StringPtr(s string) *string {
	return stringPtrImpl(s)
}

// NewChartSpec constructs a Spec with sensible defaults for the given Kind.
func NewChartSpec(kind Kind) Spec {
	return newChartSpecImpl(kind)
}
