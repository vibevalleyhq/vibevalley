package genui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
)

// TextExpr is a template-capable string expression (`${...}`).
type TextExpr string

// ExprSource is a formula expression string (optionally starting with `=`).
type ExprSource string

// ValueExprKind discriminates ValueExpr variants.
type ValueExprKind uint8

const (
	ValueExprLiteral ValueExprKind = iota
	ValueExprExpr
	ValueExprTemplate
)

// ValueExpr represents a literal, formula expression, or interpolated template value.
type ValueExpr struct {
	Kind     ValueExprKind
	Literal  StateValue
	Expr     ExprSource
	Template TextExpr
}

// LiteralValueExpr constructs a literal ValueExpr.
func LiteralValueExpr(v StateValue) ValueExpr {
	return ValueExpr{Kind: ValueExprLiteral, Literal: v}
}

// FormulaValueExpr constructs an expression ValueExpr.
func FormulaValueExpr(source string) ValueExpr {
	return ValueExpr{Kind: ValueExprExpr, Expr: ExprSource(source)}
}

// TemplateValueExpr constructs a template ValueExpr.
func TemplateValueExpr(source string) ValueExpr {
	return ValueExpr{Kind: ValueExprTemplate, Template: TextExpr(source)}
}

// MarshalJSON matches v-genui's ValueExpr wire encoding.
func (v ValueExpr) MarshalJSON() ([]byte, error) {
	switch v.Kind {
	case ValueExprLiteral:
		switch v.Literal.Kind {
		case ValueNull, ValueBool, ValueNumber:
			return json.Marshal(v.Literal)
		default:
			return json.Marshal(struct {
				Literal StateValue `json:"literal"`
			}{Literal: v.Literal})
		}
	case ValueExprExpr:
		return json.Marshal(struct {
			Expr ExprSource `json:"expr"`
		}{Expr: v.Expr})
	case ValueExprTemplate:
		return json.Marshal(struct {
			Template TextExpr `json:"template"`
		}{Template: v.Template})
	default:
		return []byte("null"), nil
	}
}

// UnmarshalJSON matches v-genui's ValueExpr decoding rules.
func (v *ValueExpr) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return fmt.Errorf("empty ValueExpr")
	}
	switch trimmed[0] {
	case 'n':
		if bytes.Equal(trimmed, []byte("null")) {
			*v = LiteralValueExpr(NullValue())
			return nil
		}
	case 't', 'f':
		var b bool
		if err := json.Unmarshal(trimmed, &b); err != nil {
			return err
		}
		*v = LiteralValueExpr(BoolValue(b))
		return nil
	case '"':
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		if containsUnescapedInterpolation(s) {
			*v = TemplateValueExpr(s)
		} else {
			*v = FormulaValueExpr(s)
		}
		return nil
	case '{':
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &raw); err != nil {
			return err
		}
		if len(raw) == 0 {
			return fmt.Errorf("empty ValueExpr object")
		}
		if len(raw) > 1 {
			return fmt.Errorf("unexpected extra key in ValueExpr")
		}
		for k, val := range raw {
			switch k {
			case "expr":
				var expr ExprSource
				if err := json.Unmarshal(val, &expr); err != nil {
					return err
				}
				*v = ValueExpr{Kind: ValueExprExpr, Expr: expr}
				return nil
			case "template":
				var tpl TextExpr
				if err := json.Unmarshal(val, &tpl); err != nil {
					return err
				}
				*v = ValueExpr{Kind: ValueExprTemplate, Template: tpl}
				return nil
			case "literal":
				var lit StateValue
				if err := json.Unmarshal(val, &lit); err != nil {
					return err
				}
				*v = ValueExpr{Kind: ValueExprLiteral, Literal: lit}
				return nil
			default:
				return fmt.Errorf("unknown field %q in ValueExpr", k)
			}
		}
	default:
		var num float64
		if err := json.Unmarshal(trimmed, &num); err != nil {
			return err
		}
		if math.IsNaN(num) || math.IsInf(num, 0) {
			return fmt.Errorf("non-finite number in ValueExpr")
		}
		*v = LiteralValueExpr(MustNumberValue(num))
		return nil
	}
	return fmt.Errorf("invalid ValueExpr JSON")
}

func containsUnescapedInterpolation(s string) bool {
	for i := 0; i+1 < len(s); i++ {
		if s[i] == '\\' && i+2 < len(s) && s[i+1] == '$' && s[i+2] == '{' {
			i += 2
			continue
		}
		if s[i] == '$' && s[i+1] == '{' {
			return true
		}
	}
	return false
}

// StackDirection selects vertical or horizontal layout for Stack nodes.
type StackDirection string

const (
	StackVertical   StackDirection = "vertical"
	StackHorizontal StackDirection = "horizontal"
)

// Align specifies cross-axis alignment for Stack nodes.
type Align string

const (
	AlignStart   Align = "start"
	AlignCenter  Align = "center"
	AlignEnd     Align = "end"
	AlignStretch Align = "stretch"
)

// Tone specifies semantic emphasis tone for Text and Badge nodes.
type Tone string

const (
	ToneDefault  Tone = "default"
	ToneMuted    Tone = "muted"
	ToneAccent   Tone = "accent"
	TonePositive Tone = "positive"
	ToneWarning  Tone = "warning"
	ToneDanger   Tone = "danger"
)

// TextSize specifies typographic size for Text nodes.
type TextSize string

const (
	TextXs TextSize = "xs"
	TextSm TextSize = "sm"
	TextMd TextSize = "md"
	TextLg TextSize = "lg"
	TextXl TextSize = "xl"
)

// CalloutKind specifies semantic severity for Callout nodes.
type CalloutKind string

const (
	CalloutInfo    CalloutKind = "info"
	CalloutTip     CalloutKind = "tip"
	CalloutWarning CalloutKind = "warning"
	CalloutDanger  CalloutKind = "danger"
	CalloutSuccess CalloutKind = "success"
)

// TextAlign specifies horizontal alignment for Table columns.
type TextAlign string

const (
	TextAlignLeft   TextAlign = "left"
	TextAlignCenter TextAlign = "center"
	TextAlignRight  TextAlign = "right"
)

// ChartKind identifies reactive chart types supported by GenUI.
type ChartKind string

const (
	ChartLine       ChartKind = "line"
	ChartArea       ChartKind = "area"
	ChartBar        ChartKind = "bar"
	ChartStackedBar ChartKind = "stacked_bar"
	ChartScatter    ChartKind = "scatter"
	ChartPie        ChartKind = "pie"
	ChartDonut      ChartKind = "donut"
	ChartSparkline  ChartKind = "sparkline"
)

// AsSpecStr maps ChartKind to kit/chart's JSON `type` string.
func (c ChartKind) AsSpecStr() string {
	switch c {
	case ChartLine:
		return "line"
	case ChartArea:
		return "area"
	case ChartBar, ChartStackedBar:
		return "bar"
	case ChartScatter:
		return "scatter"
	case ChartPie:
		return "pie"
	case ChartDonut:
		return "donut"
	case ChartSparkline:
		return "sparkline"
	default:
		return "line"
	}
}

// TabItem defines a single tab page inside a Tabs node.
type TabItem struct {
	ID       string   `json:"id"`
	Label    TextExpr `json:"label"`
	Children []string `json:"children"`
}

// TableColumn defines a single column in a Table node.
type TableColumn struct {
	Key    string      `json:"key"`
	Label  TextExpr    `json:"label"`
	Align  *TextAlign  `json:"align,omitempty"`
	Format *FormatKind `json:"format,omitempty"`
}

// TableRows holds either static row templates or a reactive list expression.
type TableRows struct {
	IsExpr bool
	Static [][]TextExpr
	Expr   ExprSource
}

// StaticTableRows constructs static TableRows.
func StaticTableRows(rows [][]TextExpr) TableRows {
	return TableRows{Static: rows}
}

// ExprTableRows constructs expression-driven TableRows.
func ExprTableRows(expr string) TableRows {
	return TableRows{IsExpr: true, Expr: ExprSource(expr)}
}

// MarshalJSON encodes TableRows matching v-genui wire format.
func (r TableRows) MarshalJSON() ([]byte, error) {
	if r.IsExpr {
		return json.Marshal(struct {
			Expr ExprSource `json:"expr"`
		}{Expr: r.Expr})
	}
	if r.Static == nil {
		return []byte("[]"), nil
	}
	return json.Marshal(r.Static)
}

// UnmarshalJSON decodes static arrays, expression strings, or `{expr: "..."}`.
func (r *TableRows) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return fmt.Errorf("empty TableRows")
	}
	switch trimmed[0] {
	case '"':
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*r = ExprTableRows(s)
		return nil
	case '[':
		var rows [][]TextExpr
		if err := json.Unmarshal(trimmed, &rows); err != nil {
			return err
		}
		*r = StaticTableRows(rows)
		return nil
	case '{':
		expr, err := decodeSingleExprObject(trimmed, "TableRows")
		if err != nil {
			return err
		}
		*r = ExprTableRows(string(expr))
		return nil
	default:
		return fmt.Errorf("invalid TableRows JSON")
	}
}

// SelectOption represents an option in a Select input node.
type SelectOption struct {
	Value string   `json:"value"`
	Label TextExpr `json:"label"`
}

// CategoryBinding holds either static category labels or a reactive list expression.
type CategoryBinding struct {
	IsExpr bool
	Static []TextExpr
	Expr   ExprSource
}

// StaticCategories constructs static CategoryBinding.
func StaticCategories(items []TextExpr) CategoryBinding {
	return CategoryBinding{Static: items}
}

// ExprCategories constructs expression-driven CategoryBinding.
func ExprCategories(expr string) CategoryBinding {
	return CategoryBinding{IsExpr: true, Expr: ExprSource(expr)}
}

// MarshalJSON encodes CategoryBinding matching v-genui wire format.
func (c CategoryBinding) MarshalJSON() ([]byte, error) {
	if c.IsExpr {
		return json.Marshal(struct {
			Expr ExprSource `json:"expr"`
		}{Expr: c.Expr})
	}
	if c.Static == nil {
		return []byte("[]"), nil
	}
	return json.Marshal(c.Static)
}

// UnmarshalJSON decodes static arrays, expression strings, or `{expr: "..."}`.
func (c *CategoryBinding) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return fmt.Errorf("empty CategoryBinding")
	}
	switch trimmed[0] {
	case '"':
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*c = ExprCategories(s)
		return nil
	case '[':
		var items []TextExpr
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return err
		}
		*c = StaticCategories(items)
		return nil
	case '{':
		expr, err := decodeSingleExprObject(trimmed, "CategoryBinding")
		if err != nil {
			return err
		}
		*c = ExprCategories(string(expr))
		return nil
	default:
		return fmt.Errorf("invalid CategoryBinding JSON")
	}
}

// SeriesValuesBinding holds either static nullable numeric values or a reactive list expression.
type SeriesValuesBinding struct {
	IsExpr bool
	Static []*float64
	Expr   ExprSource
}

// StaticSeriesValues constructs static SeriesValuesBinding.
func StaticSeriesValues(values []*float64) SeriesValuesBinding {
	return SeriesValuesBinding{Static: values}
}

// ExprSeriesValues constructs expression-driven SeriesValuesBinding.
func ExprSeriesValues(expr string) SeriesValuesBinding {
	return SeriesValuesBinding{IsExpr: true, Expr: ExprSource(expr)}
}

// MarshalJSON encodes SeriesValuesBinding matching v-genui wire format.
func (s SeriesValuesBinding) MarshalJSON() ([]byte, error) {
	if s.IsExpr {
		return json.Marshal(struct {
			Expr ExprSource `json:"expr"`
		}{Expr: s.Expr})
	}
	if s.Static == nil {
		return []byte("[]"), nil
	}
	return json.Marshal(s.Static)
}

// UnmarshalJSON decodes static nullable number arrays, expression strings, or `{expr: "..."}`.
func (s *SeriesValuesBinding) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return fmt.Errorf("empty SeriesValuesBinding")
	}
	switch trimmed[0] {
	case '"':
		var str string
		if err := json.Unmarshal(trimmed, &str); err != nil {
			return err
		}
		*s = ExprSeriesValues(str)
		return nil
	case '[':
		var vals []*float64
		if err := json.Unmarshal(trimmed, &vals); err != nil {
			return err
		}
		for i, v := range vals {
			if v != nil {
				if math.IsNaN(*v) || math.IsInf(*v, 0) {
					return fmt.Errorf("non-finite number in chart series")
				}
				n := normalizeZero(*v)
				vals[i] = &n
			}
		}
		*s = StaticSeriesValues(vals)
		return nil
	case '{':
		expr, err := decodeSingleExprObject(trimmed, "SeriesValuesBinding")
		if err != nil {
			return err
		}
		*s = ExprSeriesValues(string(expr))
		return nil
	default:
		return fmt.Errorf("invalid SeriesValuesBinding JSON")
	}
}

func decodeSingleExprObject(data []byte, ctx string) (ExprSource, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return "", err
	}
	if len(raw) == 0 {
		return "", fmt.Errorf("empty %s object", ctx)
	}
	if len(raw) > 1 {
		return "", fmt.Errorf("unexpected extra key in %s", ctx)
	}
	val, ok := raw["expr"]
	if !ok {
		return "", fmt.Errorf("expected `expr` field in %s", ctx)
	}
	var expr ExprSource
	if err := json.Unmarshal(val, &expr); err != nil {
		return "", err
	}
	return expr, nil
}

// ChartSeriesBinding describes one reactive series inside a Reactive ChartSource.
type ChartSeriesBinding struct {
	Name   TextExpr            `json:"name"`
	Values SeriesValuesBinding `json:"values"`
	Color  *string             `json:"color,omitempty"`
}

// ChartSourceMode discriminates template vs reactive chart sources.
type ChartSourceMode string

const (
	ChartModeTemplate ChartSourceMode = "template"
	ChartModeReactive ChartSourceMode = "reactive"
)

// ChartSource describes either a raw JSONC template chart or a reactive bound chart.
type ChartSource struct {
	Mode       ChartSourceMode      `json:"mode"`
	Template   TextExpr             `json:"template,omitempty"`
	ChartKind  ChartKind            `json:"chart_kind,omitempty"`
	XLabel     *TextExpr            `json:"x_label,omitempty"`
	YLabel     *TextExpr            `json:"y_label,omitempty"`
	YFormat    *FormatKind          `json:"y_format,omitempty"`
	Categories CategoryBinding      `json:"categories,omitempty"`
	Series     []ChartSeriesBinding `json:"series,omitempty"`
}

// MarshalJSON emits only the fields relevant to Mode.
func (cs ChartSource) MarshalJSON() ([]byte, error) {
	switch cs.Mode {
	case ChartModeTemplate:
		return json.Marshal(struct {
			Mode     ChartSourceMode `json:"mode"`
			Template TextExpr        `json:"template"`
		}{Mode: ChartModeTemplate, Template: cs.Template})
	case ChartModeReactive:
		series := cs.Series
		if series == nil {
			series = []ChartSeriesBinding{}
		}
		return json.Marshal(struct {
			Mode       ChartSourceMode      `json:"mode"`
			ChartKind  ChartKind            `json:"chart_kind"`
			XLabel     *TextExpr            `json:"x_label,omitempty"`
			YLabel     *TextExpr            `json:"y_label,omitempty"`
			YFormat    *FormatKind          `json:"y_format,omitempty"`
			Categories CategoryBinding      `json:"categories"`
			Series     []ChartSeriesBinding `json:"series"`
		}{
			Mode: ChartModeReactive, ChartKind: cs.ChartKind, XLabel: cs.XLabel, YLabel: cs.YLabel,
			YFormat: cs.YFormat, Categories: cs.Categories, Series: series,
		})
	default:
		return nil, fmt.Errorf("unknown chart source mode %q", cs.Mode)
	}
}

// NodeKindTag identifies the 19 GenUI node kinds.
type NodeKindTag string

const (
	KindStack     NodeKindTag = "stack"
	KindGrid      NodeKindTag = "grid"
	KindCard      NodeKindTag = "card"
	KindTabs      NodeKindTag = "tabs"
	KindDivider   NodeKindTag = "divider"
	KindText      NodeKindTag = "text"
	KindMarkdown  NodeKindTag = "markdown"
	KindMetric    NodeKindTag = "metric"
	KindBadge     NodeKindTag = "badge"
	KindProgress  NodeKindTag = "progress"
	KindCallout   NodeKindTag = "callout"
	KindTable     NodeKindTag = "table"
	KindSlider    NodeKindTag = "slider"
	KindSwitch    NodeKindTag = "switch"
	KindSelect    NodeKindTag = "select"
	KindChart     NodeKindTag = "chart"
	KindDiagram   NodeKindTag = "diagram"
	KindCanvas    NodeKindTag = "canvas"
	KindCodeBlock NodeKindTag = "code_block"
)

// NodeKind is the tagged union of all 19 GenUI node configurations.
type NodeKind struct {
	Kind NodeKindTag

	// Stack
	Direction StackDirection
	Gap       *float32
	Align     *Align
	Children  []string

	// Grid
	Columns uint16

	// Card / Callout / Chart
	Title    *TextExpr
	Subtitle *TextExpr

	// Tabs / Slider / Switch / Select
	Bind    string
	Tabs    []TabItem
	Options []SelectOption

	// Divider / Metric / Badge / Progress / Slider / Switch / Select
	Label *TextExpr

	// Text / Badge
	TextValue TextExpr
	Tone      Tone
	Size      TextSize

	// Markdown
	MarkdownText TextExpr

	// Metric / Progress
	ValueExpr ValueExpr
	MaxExpr   ValueExpr
	Delta     *TextExpr
	Format    *FormatKind

	// Callout
	CalloutKind CalloutKind
	Body        TextExpr

	// Table
	TableColumns []TableColumn
	TableRows    TableRows

	// Slider
	Min  float64
	Max  float64
	Step float64
	Unit *string

	// Chart
	Width       *uint32
	Height      *uint32
	ChartSource ChartSource

	// Diagram
	DiagramSource TextExpr

	// Canvas
	CanvasData TextExpr

	// CodeBlock
	Code     TextExpr
	Language *string
}

// KindName returns the canonical snake_case kind name.
func (k *NodeKind) KindName() string {
	return string(k.Kind)
}

// ChildIDs returns all child node IDs owned by this node.
func (k *NodeKind) ChildIDs() []string {
	switch k.Kind {
	case KindStack, KindGrid, KindCard:
		out := make([]string, len(k.Children))
		copy(out, k.Children)
		return out
	case KindTabs:
		var out []string
		for _, tab := range k.Tabs {
			out = append(out, tab.Children...)
		}
		return out
	default:
		return nil
	}
}

// GenUiNode represents a node in the GenUI specification tree.
type GenUiNode struct {
	ID         string
	Generation uint64
	Visible    *ExprSource
	Kind       NodeKind
}

// NewNode constructs a GenUiNode with generation 0.
func NewNode(id string, kind NodeKind) GenUiNode {
	return GenUiNode{ID: id, Kind: kind}
}

// WithVisible returns a copy of n with its visibility expression set.
func (n GenUiNode) WithVisible(expr string) GenUiNode {
	e := ExprSource(expr)
	n.Visible = &e
	return n
}

// MarshalJSON encodes GenUiNode with flattened NodeKind fields matching Rust serde.
func (n GenUiNode) MarshalJSON() ([]byte, error) {
	return marshalNodeWire(n)
}

// UnmarshalJSON decodes a GenUiNode with flattened NodeKind fields.
func (n *GenUiNode) UnmarshalJSON(data []byte) error {
	parsed, err := unmarshalNodeWire(data)
	if err != nil {
		return err
	}
	*n = parsed
	return nil
}

// GenUiSpec represents a complete serializable GenUI document specification.
type GenUiSpec struct {
	Title    *string               `json:"title,omitempty"`
	Subtitle *string               `json:"subtitle,omitempty"`
	RootID   *string               `json:"root_id,omitempty"`
	State    map[string]StateValue `json:"state"`
	Nodes    []GenUiNode           `json:"nodes"`
}

// FieldPatchState discriminates Keep / Clear / Set for nullable field patches.
type FieldPatchState uint8

const (
	FieldKeep FieldPatchState = iota
	FieldClear
	FieldSet
)

// FieldPatch represents a tri-state update for an optional field: omit = Keep, null = Clear, value = Set.
type FieldPatch[T any] struct {
	State FieldPatchState
	Value T
}

// KeepField returns a FieldPatch that leaves the target unchanged.
func KeepField[T any]() FieldPatch[T] { return FieldPatch[T]{State: FieldKeep} }

// ClearField returns a FieldPatch that clears the target to nil.
func ClearField[T any]() FieldPatch[T] { return FieldPatch[T]{State: FieldClear} }

// SetField returns a FieldPatch that sets the target to v.
func SetField[T any](v T) FieldPatch[T] { return FieldPatch[T]{State: FieldSet, Value: v} }

// IsKeep reports whether this patch leaves the field untouched.
func (fp FieldPatch[T]) IsKeep() bool { return fp.State == FieldKeep }

// Apply mutates target according to the tri-state patch.
func (fp FieldPatch[T]) Apply(target **T) {
	switch fp.State {
	case FieldClear:
		*target = nil
	case FieldSet:
		v := fp.Value
		*target = &v
	}
}

// MarshalJSON serializes Clear as null and Set as its value.
func (fp FieldPatch[T]) MarshalJSON() ([]byte, error) {
	if fp.State == FieldSet {
		return json.Marshal(fp.Value)
	}
	return []byte("null"), nil
}

// UnmarshalJSON decodes explicit JSON null as Clear and any non-null JSON value as Set.
func (fp *FieldPatch[T]) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		fp.State = FieldClear
		var zero T
		fp.Value = zero
		return nil
	}
	var val T
	if err := json.Unmarshal(data, &val); err != nil {
		return err
	}
	fp.State = FieldSet
	fp.Value = val
	return nil
}

// PropsPatch describes a partial property update for a specific NodeKindTag.
type PropsPatch struct {
	Kind NodeKindTag

	Direction    *StackDirection
	Gap          FieldPatch[float32]
	Align        FieldPatch[Align]
	Children     *[]string
	Columns      *uint16
	Title        FieldPatch[TextExpr]
	Subtitle     FieldPatch[TextExpr]
	Bind         *string
	Tabs         *[]TabItem
	LabelPatch   FieldPatch[TextExpr]
	LabelReq     *TextExpr
	TextValue    *TextExpr
	Tone         *Tone
	Size         *TextSize
	MarkdownText *TextExpr
	ValueExpr    *ValueExpr
	MaxExpr      *ValueExpr
	Delta        FieldPatch[TextExpr]
	Format       FieldPatch[FormatKind]
	CalloutKind  *CalloutKind
	Body         *TextExpr
	TableColumns *[]TableColumn
	TableRows    *TableRows
	Min          *float64
	Max          *float64
	Step         *float64
	Unit         FieldPatch[string]
	Options      *[]SelectOption
	Width        FieldPatch[uint32]
	Height       FieldPatch[uint32]
	ChartSource  *ChartSource
	DiagramSrc   *TextExpr
	CanvasData   *TextExpr
	Code         *TextExpr
	Language     FieldPatch[string]
}

// KindName returns the snake_case kind name targeted by this patch.
func (p *PropsPatch) KindName() string { return string(p.Kind) }

// MarshalJSON encodes PropsPatch matching v-genui wire format.
func (p PropsPatch) MarshalJSON() ([]byte, error) {
	return marshalPropsPatchWire(p)
}

// UnmarshalJSON decodes PropsPatch matching v-genui wire format.
func (p *PropsPatch) UnmarshalJSON(data []byte) error {
	parsed, err := unmarshalPropsPatchWire(data)
	if err != nil {
		return err
	}
	*p = parsed
	return nil
}

// PatchOpKind identifies the 7 GenUI JSONL streaming patch operations.
type PatchOpKind string

const (
	OpTitle       PatchOpKind = "title"
	OpStateInit   PatchOpKind = "state_init"
	OpSetNode     PatchOpKind = "set_node"
	OpAppendChild PatchOpKind = "append_child"
	OpUpdateProps PatchOpKind = "update_props"
	OpRemoveNode  PatchOpKind = "remove_node"
	OpDone        PatchOpKind = "done"
)

// PatchOp represents a single incremental document mutation delivered over JSONL or API.
type PatchOp struct {
	Op        PatchOpKind
	Title     string
	Subtitle  *string
	State     map[string]StateValue
	Overwrite bool
	Node      *GenUiNode
	Root      bool
	ParentID  string
	ChildID   string
	TabID     *string
	ID        string
	Visible   FieldPatch[ExprSource]
	Props     *PropsPatch
	Recursive bool
}

// MarshalJSON encodes PatchOp with `"op"` discriminator matching Rust serde.
func (op PatchOp) MarshalJSON() ([]byte, error) {
	switch op.Op {
	case OpTitle:
		return json.Marshal(struct {
			Op       PatchOpKind `json:"op"`
			Title    string      `json:"title"`
			Subtitle *string     `json:"subtitle,omitempty"`
		}{Op: OpTitle, Title: op.Title, Subtitle: op.Subtitle})
	case OpStateInit:
		st := op.State
		if st == nil {
			st = map[string]StateValue{}
		}
		return json.Marshal(struct {
			Op        PatchOpKind           `json:"op"`
			State     map[string]StateValue `json:"state"`
			Overwrite bool                  `json:"overwrite,omitempty"`
		}{Op: OpStateInit, State: st, Overwrite: op.Overwrite})
	case OpSetNode:
		return json.Marshal(struct {
			Op   PatchOpKind `json:"op"`
			Node *GenUiNode  `json:"node"`
			Root bool        `json:"root,omitempty"`
		}{Op: OpSetNode, Node: op.Node, Root: op.Root})
	case OpAppendChild:
		return json.Marshal(struct {
			Op       PatchOpKind `json:"op"`
			ParentID string      `json:"parent_id"`
			ChildID  string      `json:"child_id"`
			TabID    *string     `json:"tab_id,omitempty"`
			Node     *GenUiNode  `json:"node,omitempty"`
		}{Op: OpAppendChild, ParentID: op.ParentID, ChildID: op.ChildID, TabID: op.TabID, Node: op.Node})
	case OpUpdateProps:
		type wire struct {
			Op      PatchOpKind             `json:"op"`
			ID      string                  `json:"id"`
			Visible *FieldPatch[ExprSource] `json:"visible,omitempty"`
			Props   *PropsPatch             `json:"props"`
		}
		w := wire{Op: OpUpdateProps, ID: op.ID, Props: op.Props}
		if !op.Visible.IsKeep() {
			v := op.Visible
			w.Visible = &v
		}
		return json.Marshal(w)
	case OpRemoveNode:
		return json.Marshal(struct {
			Op        PatchOpKind `json:"op"`
			ID        string      `json:"id"`
			Recursive bool        `json:"recursive,omitempty"`
		}{Op: OpRemoveNode, ID: op.ID, Recursive: op.Recursive})
	case OpDone:
		return json.Marshal(struct {
			Op PatchOpKind `json:"op"`
		}{Op: OpDone})
	default:
		return nil, fmt.Errorf("unknown patch op %q", op.Op)
	}
}

// UnmarshalJSON decodes PatchOp by inspecting `"op"`.
func (op *PatchOp) UnmarshalJSON(data []byte) error {
	var hdr struct {
		Op PatchOpKind `json:"op"`
	}
	if err := json.Unmarshal(data, &hdr); err != nil {
		return err
	}
	*op = PatchOp{Op: hdr.Op}
	switch hdr.Op {
	case OpTitle:
		var w struct {
			Title    *string `json:"title"`
			Subtitle *string `json:"subtitle"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return err
		}
		if w.Title == nil {
			return fmt.Errorf("missing required field `title`")
		}
		op.Title = *w.Title
		op.Subtitle = w.Subtitle
	case OpStateInit:
		var w struct {
			State     map[string]StateValue `json:"state"`
			Overwrite bool                  `json:"overwrite"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return err
		}
		if w.State == nil {
			return fmt.Errorf("missing required field `state`")
		}
		op.State = w.State
		op.Overwrite = w.Overwrite
	case OpSetNode:
		var w struct {
			Node *GenUiNode `json:"node"`
			Root bool       `json:"root"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return err
		}
		if w.Node == nil {
			return fmt.Errorf("missing required field `node`")
		}
		op.Node = w.Node
		op.Root = w.Root
	case OpAppendChild:
		var w struct {
			ParentID *string    `json:"parent_id"`
			ChildID  *string    `json:"child_id"`
			TabID    *string    `json:"tab_id"`
			Node     *GenUiNode `json:"node"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return err
		}
		if w.ParentID == nil || w.ChildID == nil {
			return fmt.Errorf("missing required field `parent_id` or `child_id`")
		}
		op.ParentID = *w.ParentID
		op.ChildID = *w.ChildID
		op.TabID = w.TabID
		op.Node = w.Node
	case OpUpdateProps:
		var w struct {
			ID      *string                `json:"id"`
			Visible FieldPatch[ExprSource] `json:"visible"`
			Props   *PropsPatch            `json:"props"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return err
		}
		if w.ID == nil || w.Props == nil {
			return fmt.Errorf("missing required field `id` or `props`")
		}
		op.ID = *w.ID
		op.Visible = w.Visible
		op.Props = w.Props
	case OpRemoveNode:
		var w struct {
			ID        *string `json:"id"`
			Recursive bool    `json:"recursive"`
		}
		if err := json.Unmarshal(data, &w); err != nil {
			return err
		}
		if w.ID == nil {
			return fmt.Errorf("missing required field `id`")
		}
		op.ID = *w.ID
		op.Recursive = w.Recursive
	case OpDone:
	default:
		return fmt.Errorf("unknown patch op %q", hdr.Op)
	}
	return nil
}
