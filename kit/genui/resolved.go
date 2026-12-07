package genui

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// ResolveDiagnostic records an evaluation or type error encountered while resolving a node field.
type ResolveDiagnostic struct {
	NodeID string     `json:"node_id"`
	Field  string     `json:"field"`
	Error  GenUiError `json:"error"`
}

// ResolvedDoc is the fully evaluated snapshot of a GenUI document for a given state revision.
type ResolvedDoc struct {
	Title         *string             `json:"title,omitempty"`
	Subtitle      *string             `json:"subtitle,omitempty"`
	IsComplete    bool                `json:"is_complete"`
	DocGeneration uint64              `json:"doc_generation"`
	StateRevision uint64              `json:"state_revision"`
	Root          *ResolvedNode       `json:"root,omitempty"`
	Diagnostics   []ResolveDiagnostic `json:"diagnostics,omitempty"`
}

// FindNode searches the resolved tree for a node with matching id.
func (d *ResolvedDoc) FindNode(id string) *ResolvedNode {
	if d == nil || d.Root == nil {
		return nil
	}
	return d.Root.FindByID(id)
}

// ResolvedNode is a single evaluated node in the resolved UI tree.
type ResolvedNode struct {
	ID         string           `json:"id"`
	Generation uint64           `json:"generation"`
	Kind       ResolvedNodeKind `json:"kind"`
}

// FindByID searches n and its descendants for a node with matching id.
func (n *ResolvedNode) FindByID(id string) *ResolvedNode {
	if n == nil {
		return nil
	}
	if n.ID == id {
		return n
	}
	switch n.Kind.Kind {
	case KindStack, KindGrid, KindCard:
		for i := range n.Kind.Children {
			if found := n.Kind.Children[i].FindByID(id); found != nil {
				return found
			}
		}
	case KindTabs:
		for i := range n.Kind.Tabs {
			for j := range n.Kind.Tabs[i].Children {
				if found := n.Kind.Tabs[i].Children[j].FindByID(id); found != nil {
					return found
				}
			}
		}
	}
	return nil
}

// ResolvedTab is an evaluated tab page inside a resolved Tabs node.
type ResolvedTab struct {
	ID       string         `json:"id"`
	Label    string         `json:"label"`
	Active   bool           `json:"active"`
	Children []ResolvedNode `json:"children"`
}

// ResolvedTableColumn is an evaluated Table column definition.
type ResolvedTableColumn struct {
	Key    string      `json:"key"`
	Label  string      `json:"label"`
	Align  TextAlign   `json:"align"`
	Format *FormatKind `json:"format,omitempty"`
}

// ResolvedTableRow is an evaluated row of formatted cell strings.
type ResolvedTableRow struct {
	Cells []string `json:"cells"`
}

// ResolvedSelectOption is an evaluated option inside a Select node.
type ResolvedSelectOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// ResolvedChartSeries is an evaluated series inside a reactive chart.
type ResolvedChartSeries struct {
	Name   string     `json:"name"`
	Values []*float64 `json:"values"`
	Color  *string    `json:"color,omitempty"`
}

// ResolvedReactiveChart is a fully evaluated reactive chart dataset.
type ResolvedReactiveChart struct {
	ChartKind  ChartKind             `json:"chart_kind"`
	XLabel     *string               `json:"x_label,omitempty"`
	YLabel     *string               `json:"y_label,omitempty"`
	YFormat    *FormatKind           `json:"y_format,omitempty"`
	Categories []string              `json:"categories"`
	Series     []ResolvedChartSeries `json:"series"`
}

// ResolvedChartContent holds either a Reactive dataset or a raw SpecJson string.
type ResolvedChartContent struct {
	Mode     string                 `json:"mode"`
	Reactive *ResolvedReactiveChart `json:"reactive,omitempty"`
	SpecJSON string                 `json:"spec_json,omitempty"`
}

// ResolvedChart is an evaluated Chart node payload.
type ResolvedChart struct {
	Title    *string              `json:"title,omitempty"`
	Subtitle *string              `json:"subtitle,omitempty"`
	Width    *uint32              `json:"width,omitempty"`
	Height   *uint32              `json:"height,omitempty"`
	Content  ResolvedChartContent `json:"content"`
}

// ToChartSpecJSON converts a ResolvedChart into a kit/chart-compatible JSON spec string.
func (rc *ResolvedChart) ToChartSpecJSON() (string, *GenUiError) {
	if rc.Content.Mode == "spec_json" {
		return rc.Content.SpecJSON, nil
	}
	chart := rc.Content.Reactive
	if chart == nil {
		return "{}", nil
	}
	type wireXAxis struct {
		Label string `json:"label"`
	}
	type wireYAxis struct {
		Label  *string `json:"label,omitempty"`
		Format *string `json:"format,omitempty"`
	}
	var xAxis *wireXAxis
	if chart.XLabel != nil {
		xAxis = &wireXAxis{Label: *chart.XLabel}
	}
	var yAxis *wireYAxis
	if chart.YLabel != nil || chart.YFormat != nil {
		yAxis = &wireYAxis{Label: chart.YLabel}
		if chart.YFormat != nil {
			f := chart.YFormat.AsChartFormat()
			yAxis.Format = &f
		}
	}

	serialize := func(v any) (string, *GenUiError) {
		b, err := json.Marshal(v)
		if err != nil {
			return "", &GenUiError{Code: ErrCodeSerialization, Message: err.Error()}
		}
		return string(b), nil
	}

	switch chart.ChartKind {
	case ChartLine, ChartArea, ChartBar, ChartStackedBar:
		var mode *string
		if chart.ChartKind == ChartStackedBar {
			m := "stacked"
			mode = &m
		}
		type wireSeries struct {
			Name  string     `json:"name"`
			Data  []*float64 `json:"data"`
			Color *string    `json:"color,omitempty"`
		}
		series := make([]wireSeries, len(chart.Series))
		for i, s := range chart.Series {
			data := s.Values
			if data == nil {
				data = []*float64{}
			}
			series[i] = wireSeries{Name: s.Name, Data: data, Color: s.Color}
		}
		cats := chart.Categories
		if cats == nil {
			cats = []string{}
		}
		return serialize(struct {
			Type       string       `json:"type"`
			Mode       *string      `json:"mode,omitempty"`
			Title      *string      `json:"title,omitempty"`
			Subtitle   *string      `json:"subtitle,omitempty"`
			Width      *uint32      `json:"width,omitempty"`
			Height     *uint32      `json:"height,omitempty"`
			Categories []string     `json:"categories"`
			XAxis      *wireXAxis   `json:"xAxis,omitempty"`
			YAxis      *wireYAxis   `json:"yAxis,omitempty"`
			Series     []wireSeries `json:"series"`
		}{
			Type: chart.ChartKind.AsSpecStr(), Mode: mode, Title: rc.Title, Subtitle: rc.Subtitle,
			Width: rc.Width, Height: rc.Height, Categories: cats, XAxis: xAxis, YAxis: yAxis, Series: series,
		})
	case ChartPie, ChartDonut:
		type wireSlice struct {
			Label string  `json:"label"`
			Value float64 `json:"value"`
			Color *string `json:"color,omitempty"`
		}
		var slices []wireSlice
		if len(chart.Categories) > 0 && len(chart.Series) > 0 {
			first := chart.Series[0]
			n := min(len(chart.Categories), len(first.Values))
			for i := 0; i < n; i++ {
				if first.Values[i] != nil && !math.IsNaN(*first.Values[i]) && !math.IsInf(*first.Values[i], 0) {
					slices = append(slices, wireSlice{Label: chart.Categories[i], Value: *first.Values[i]})
				}
			}
		} else {
			for _, s := range chart.Series {
				for _, v := range s.Values {
					if v != nil && !math.IsNaN(*v) && !math.IsInf(*v, 0) {
						slices = append(slices, wireSlice{Label: s.Name, Value: *v, Color: s.Color})
						break
					}
				}
			}
		}
		if slices == nil {
			slices = []wireSlice{}
		}
		return serialize(struct {
			Type     string      `json:"type"`
			Title    *string     `json:"title,omitempty"`
			Subtitle *string     `json:"subtitle,omitempty"`
			Width    *uint32     `json:"width,omitempty"`
			Height   *uint32     `json:"height,omitempty"`
			Slices   []wireSlice `json:"slices"`
		}{
			Type: chart.ChartKind.AsSpecStr(), Title: rc.Title, Subtitle: rc.Subtitle,
			Width: rc.Width, Height: rc.Height, Slices: slices,
		})
	case ChartSparkline:
		data := []*float64{}
		var color *string
		if len(chart.Series) > 0 {
			if chart.Series[0].Values != nil {
				data = chart.Series[0].Values
			}
			color = chart.Series[0].Color
		}
		return serialize(struct {
			Type     string     `json:"type"`
			Title    *string    `json:"title,omitempty"`
			Subtitle *string    `json:"subtitle,omitempty"`
			Width    *uint32    `json:"width,omitempty"`
			Height   *uint32    `json:"height,omitempty"`
			Data     []*float64 `json:"data"`
			Color    *string    `json:"color,omitempty"`
		}{
			Type: chart.ChartKind.AsSpecStr(), Title: rc.Title, Subtitle: rc.Subtitle,
			Width: rc.Width, Height: rc.Height, Data: data, Color: color,
		})
	case ChartScatter:
		type wirePoint struct {
			X float64 `json:"x"`
			Y float64 `json:"y"`
		}
		type wireScatterSeries struct {
			Name   string      `json:"name"`
			Points []wirePoint `json:"points"`
			Color  *string     `json:"color,omitempty"`
		}
		series := make([]wireScatterSeries, len(chart.Series))
		for si, s := range chart.Series {
			pts := make([]wirePoint, 0, len(s.Values))
			for i, maybeY := range s.Values {
				if maybeY == nil || math.IsNaN(*maybeY) || math.IsInf(*maybeY, 0) {
					continue
				}
				x := float64(i)
				if i < len(chart.Categories) {
					if parsed, err := strconv.ParseFloat(strings.TrimSpace(chart.Categories[i]), 64); err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) {
						x = parsed
					}
				}
				pts = append(pts, wirePoint{X: x, Y: *maybeY})
			}
			series[si] = wireScatterSeries{Name: s.Name, Points: pts, Color: s.Color}
		}
		return serialize(struct {
			Type     string              `json:"type"`
			Title    *string             `json:"title,omitempty"`
			Subtitle *string             `json:"subtitle,omitempty"`
			Width    *uint32             `json:"width,omitempty"`
			Height   *uint32             `json:"height,omitempty"`
			XAxis    *wireXAxis          `json:"xAxis,omitempty"`
			YAxis    *wireYAxis          `json:"yAxis,omitempty"`
			Series   []wireScatterSeries `json:"series"`
		}{
			Type: chart.ChartKind.AsSpecStr(), Title: rc.Title, Subtitle: rc.Subtitle,
			Width: rc.Width, Height: rc.Height, XAxis: xAxis, YAxis: yAxis, Series: series,
		})
	default:
		return "{}", nil
	}
}

// ResolvedNodeKind holds the resolved concrete props for any of the 19 node kinds.
type ResolvedNodeKind struct {
	Kind NodeKindTag `json:"kind"`

	// Layout containers
	Direction StackDirection `json:"direction,omitempty"`
	Gap       float32        `json:"gap,omitempty"`
	Align     Align          `json:"align,omitempty"`
	Columns   uint16         `json:"columns,omitempty"`
	Children  []ResolvedNode `json:"children,omitempty"`

	// Card / Callout
	Title    *string `json:"title,omitempty"`
	Subtitle *string `json:"subtitle,omitempty"`

	// Tabs / Controls
	Bind      string                 `json:"bind,omitempty"`
	ActiveTab string                 `json:"active_tab,omitempty"`
	Tabs      []ResolvedTab          `json:"tabs,omitempty"`
	Checked   bool                   `json:"checked,omitempty"`
	Selected  string                 `json:"selected,omitempty"`
	Options   []ResolvedSelectOption `json:"options,omitempty"`

	// Common label/text
	Label     string   `json:"label,omitempty"`
	LabelOpt  *string  `json:"label_opt,omitempty"`
	ValueText string   `json:"value_text,omitempty"`
	Tone      Tone     `json:"tone,omitempty"`
	Size      TextSize `json:"size,omitempty"`
	Text      string   `json:"text,omitempty"`

	// Metric
	RawValue StateValue  `json:"raw_value,omitempty"`
	Delta    *string     `json:"delta,omitempty"`
	Format   *FormatKind `json:"format,omitempty"`

	// Progress / Slider
	NumValue float64 `json:"num_value,omitempty"`
	Min      float64 `json:"min,omitempty"`
	Max      float64 `json:"max,omitempty"`
	Ratio    float64 `json:"ratio,omitempty"`
	Step     float64 `json:"step,omitempty"`
	Unit     *string `json:"unit,omitempty"`

	// Callout
	CalloutKind CalloutKind `json:"callout_kind,omitempty"`
	Body        string      `json:"body,omitempty"`

	// Table
	TableColumns []ResolvedTableColumn `json:"table_columns,omitempty"`
	TableRows    []ResolvedTableRow    `json:"table_rows,omitempty"`

	// Chart
	Chart *ResolvedChart `json:"chart,omitempty"`

	// Diagram / Canvas / CodeBlock
	Source   string  `json:"source,omitempty"`
	Data     string  `json:"data,omitempty"`
	Code     string  `json:"code,omitempty"`
	Language *string `json:"language,omitempty"`
}
