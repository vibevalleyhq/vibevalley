package chart

import (
	"encoding/json"
	"fmt"
)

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
		return fmt.Errorf("missing chart `type` field")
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
