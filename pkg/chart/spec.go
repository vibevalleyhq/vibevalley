package chart

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
)

// Pointer helper constructors for ergonomic Go Spec literals.
//
//go:fix inline
func floatPtrImpl(v float64) *float64 { return new(v) }

//go:fix inline
func stringPtrImpl(s string) *string { return new(s) }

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

func (l LegendPosition) effective() LegendPosition { return effectiveOr(l, LegendAuto) }
func (l *LegendPosition) UnmarshalJSON(data []byte) error {
	return unmarshalEnum(data, l, "legend position", LegendAuto, LegendTop, LegendBottom, LegendRight, LegendNone)
}

func (f NumberFormat) effective() NumberFormat { return effectiveOr(f, FormatNumber) }
func (f *NumberFormat) UnmarshalJSON(data []byte) error {
	return unmarshalEnum(data, f, "number format", FormatNumber, FormatCompact, FormatPercent, FormatCurrency, FormatDuration)
}

func (a AxisScale) effective() AxisScale { return effectiveOr(a, AxisScaleLinear) }
func (a *AxisScale) UnmarshalJSON(data []byte) error {
	return unmarshalEnum(data, a, "axis scale", AxisScaleLinear, AxisScaleLog)
}

func (v ValueAxisSide) effectiveOr(def ValueAxisSide) ValueAxisSide { return effectiveOr(v, def) }
func (v *ValueAxisSide) UnmarshalJSON(data []byte) error {
	return unmarshalEnum(data, v, "value axis side", ValueAxisLeft, ValueAxisRight)
}

func xRefNumber(v float64) XRef  { return XRef{IsNumber: true, Number: v} }
func xRefCategory(s string) XRef { return XRef{Category: s} }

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
		*x = xRefCategory(s)
		return nil
	}
	var num float64
	if err := json.Unmarshal(trimmed, &num); err != nil {
		return fmt.Errorf("expected number or string for XRef: %w", err)
	}
	*x = xRefNumber(num)
	return nil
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
			return fmt.Errorf("horizontalLine annotation requires `value`")
		}
		if err := json.Unmarshal(w.Value, &out.Value); err != nil {
			return err
		}
		out.Axis, out.Dashed = w.Axis.effectiveOr(ValueAxisLeft), w.Dashed
	case AnnotationVerticalLine:
		if len(w.Value) == 0 || bytes.Equal(bytes.TrimSpace(w.Value), []byte("null")) {
			return fmt.Errorf("verticalLine annotation requires `value`")
		}
		if err := json.Unmarshal(w.Value, &out.XValue); err != nil {
			return err
		}
		out.Dashed = w.Dashed
	case AnnotationHorizontalBand:
		if len(w.From) == 0 || len(w.To) == 0 || bytes.Equal(bytes.TrimSpace(w.From), []byte("null")) || bytes.Equal(bytes.TrimSpace(w.To), []byte("null")) {
			return fmt.Errorf("horizontalBand annotation requires `from` and `to`")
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
			return fmt.Errorf("verticalBand annotation requires `from` and `to`")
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

func (o BarOrientation) effective() BarOrientation { return effectiveOr(o, BarVertical) }
func (o *BarOrientation) UnmarshalJSON(data []byte) error {
	return unmarshalEnum(data, o, "bar orientation", BarVertical, BarHorizontal)
}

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

func (f PieLabelFormat) effective() PieLabelFormat { return effectiveOr(f, PieLabelAuto) }
func (f *PieLabelFormat) UnmarshalJSON(data []byte) error {
	return unmarshalEnum(data, f, "pie label format", PieLabelAuto, PieLabelPercent, PieLabelValue, PieLabelLabelAndPercent, PieLabelLabelAndValue)
}

func (c ComboLineSeries) effectiveAxis() ValueAxisSide { return c.Axis.effectiveOr(ValueAxisRight) }

func (c ComboSpec) shouldShowPoints() bool { return c.ShowPoints == nil || *c.ShowPoints }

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
		return fmt.Errorf("empty heatmap colorScale")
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
		return fmt.Errorf("expected {\"custom\": {\"low\": ..., \"high\": ...}} for custom heatmap colorScale")
	}
	*h = HeatmapScale{Kind: HeatmapScaleCustom, Low: w.Custom.Low, Mid: w.Custom.Mid, High: w.Custom.High}
	return nil
}

func (m HistogramMode) effective() HistogramMode { return effectiveOr(m, HistogramCount) }
func (m *HistogramMode) UnmarshalJSON(data []byte) error {
	return unmarshalEnum(data, m, "histogram mode", HistogramCount, HistogramPercent, HistogramDensity)
}

func (v SparklineVariant) effective() SparklineVariant { return effectiveOr(v, SparklineLine) }
func (v *SparklineVariant) UnmarshalJSON(data []byte) error {
	return unmarshalEnum(data, v, "sparkline variant", SparklineLine, SparklineArea, SparklineBar)
}

// NewChartSpec constructs a Spec with sensible defaults for the given Kind.
func newChartSpecImpl(kind Kind) Spec {
	return Spec{Legend: LegendAuto, Kind: kind}
}

// ResolvedDimensions returns the concrete (width, height) in pixels, applying chart-family defaults.
func (s *Spec) ResolvedDimensions() (float64, float64) {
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
