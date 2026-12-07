package rich

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// WidgetFaultKind classifies sandbox faults caught by the VvWidget boundary.
type WidgetFaultKind string

const (
	FaultEmptySource   WidgetFaultKind = "emptySource"
	FaultSyntax        WidgetFaultKind = "syntax"
	FaultRuntime       WidgetFaultKind = "runtime"
	FaultTimeout       WidgetFaultKind = "timeout"
	FaultOutOfMemory   WidgetFaultKind = "outOfMemory"
	FaultSecurity      WidgetFaultKind = "security"
	FaultInvalidOutput WidgetFaultKind = "invalidOutput"
)

// BadgeLabel returns the human-readable badge label for the fault boundary card.
func (k WidgetFaultKind) BadgeLabel() string {
	switch k {
	case FaultEmptySource:
		return "EmptySource"
	case FaultSyntax:
		return "SyntaxError"
	case FaultRuntime:
		return "RuntimeError"
	case FaultTimeout:
		return "Timeout"
	case FaultOutOfMemory:
		return "OutOfMemory"
	case FaultSecurity:
		return "SecurityError"
	case FaultInvalidOutput:
		return "InvalidOutput"
	default:
		return "RuntimeError"
	}
}

// WidgetFault is a structured fault returned when widget compilation, evaluation, or rendering fails.
type WidgetFault struct {
	Kind    WidgetFaultKind `json:"kind"`
	Message string          `json:"message"`
	Line    *uint32         `json:"line,omitempty"`
	Column  *uint32         `json:"column,omitempty"`
}

func (f *WidgetFault) Error() string {
	if f == nil {
		return ""
	}
	if loc := f.LocationHint(); loc != "" {
		return fmt.Sprintf("%s (%s): %s", f.Kind.BadgeLabel(), loc, f.Message)
	}
	return fmt.Sprintf("%s: %s", f.Kind.BadgeLabel(), f.Message)
}

// LocationHint formats a "line N[, col M]" location string when line information is available.
func (f *WidgetFault) LocationHint() string {
	if f == nil || f.Line == nil {
		return ""
	}
	if f.Column != nil {
		return fmt.Sprintf("line %d, col %d", *f.Line, *f.Column)
	}
	return fmt.Sprintf("line %d", *f.Line)
}

// NewWidgetFault constructs a WidgetFault without location info.
func NewWidgetFault(kind WidgetFaultKind, message string) *WidgetFault {
	return &WidgetFault{Kind: kind, Message: message}
}

// WithLocation attaches optional line/column coordinates to f.
func (f *WidgetFault) WithLocation(line, col int) *WidgetFault {
	if line > 0 {
		l := uint32(line)
		f.Line = &l
	}
	if col > 0 {
		c := uint32(col)
		f.Column = &c
	}
	return f
}

// WidgetThemeContext is the Papertrails semantic theme context exposed as ctx.theme / vv.context.theme.
type WidgetThemeContext struct {
	Dark         bool              `json:"dark"`
	ReduceMotion bool              `json:"reduceMotion"`
	Tokens       map[string]string `json:"tokens"`
}

// WidgetThemeForMode returns VibeValley's light or dark semantic theme tokens for widgets.
func WidgetThemeForMode(dark, reduceMotion bool) WidgetThemeContext {
	var tokens map[string]string
	if dark {
		tokens = map[string]string{
			"page":   "#151413",
			"side":   "#1b1a18",
			"ink":    "#ecebe8",
			"muted":  "#a9a49e",
			"accent": "#7fae4f",
			"berry":  "#e47d6d",
			"water":  "#6aa6dc",
			"wheat":  "#e5a93c",
		}
	} else {
		tokens = map[string]string{
			"page":   "#fcfcfb",
			"side":   "#f6f5f3",
			"ink":    "#1c1917",
			"muted":  "#5e5852",
			"accent": "#4d7a2a",
			"berry":  "#a83a2c",
			"water":  "#2c6aa3",
			"wheat":  "#e5a93c",
		}
	}
	return WidgetThemeContext{
		Dark:         dark,
		ReduceMotion: reduceMotion,
		Tokens:       tokens,
	}
}

// WidgetContextInfo is the read-only host context injected into vv.context and passed to render(state, ctx).
type WidgetContextInfo struct {
	Theme WidgetThemeContext `json:"theme"`
	Note  json.RawMessage    `json:"note,omitempty"`
	Base  json.RawMessage    `json:"base,omitempty"`
	Issue json.RawMessage    `json:"issue,omitempty"`
	Props json.RawMessage    `json:"props"`
}

// DefaultWidgetContextInfo returns a default light-mode WidgetContextInfo with empty props.
func DefaultWidgetContextInfo() WidgetContextInfo {
	return WidgetContextInfo{
		Theme: WidgetThemeForMode(false, false),
		Props: json.RawMessage("{}"),
	}
}

// BuildWidgetContext constructs WidgetContextInfo from optional props JSON, context JSON, and mode flags.
func BuildWidgetContext(propsJSON, contextJSON string, dark, reduceMotion bool) WidgetContextInfo {
	info := WidgetContextInfo{
		Theme: WidgetThemeForMode(dark, reduceMotion),
		Props: json.RawMessage("{}"),
	}
	if trimmed := strings.TrimSpace(contextJSON); trimmed != "" {
		var raw struct {
			Note  json.RawMessage `json:"note"`
			Base  json.RawMessage `json:"base"`
			Issue json.RawMessage `json:"issue"`
		}
		if err := json.Unmarshal([]byte(trimmed), &raw); err == nil {
			if len(raw.Note) > 0 && string(raw.Note) != "null" {
				info.Note = raw.Note
			}
			if len(raw.Base) > 0 && string(raw.Base) != "null" {
				info.Base = raw.Base
			}
			if len(raw.Issue) > 0 && string(raw.Issue) != "null" {
				info.Issue = raw.Issue
			}
		}
	}
	if trimmed := strings.TrimSpace(propsJSON); trimmed != "" && json.Valid([]byte(trimmed)) {
		info.Props = json.RawMessage(trimmed)
	}
	return info
}

// WidgetAction is a host action emitted via vv.action.*.
type WidgetAction struct {
	Action  string          `json:"action"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// WidgetStateOp is an incremental state mutation emitted by state.set / state.update / state.delete.
type WidgetStateOp struct {
	Op    string          `json:"op"` // "set" or "delete"
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value,omitempty"`
}

// WidgetStatePatch is a batch of state changes produced by a widget event handler.
type WidgetStatePatch struct {
	Ops       []WidgetStateOp            `json:"ops"`
	NextState map[string]json.RawMessage `json:"nextState"`
}

// WidgetAlign aligns children inside Row/Col containers.
type WidgetAlign string

const (
	WidgetAlignStart   WidgetAlign = "start"
	WidgetAlignCenter  WidgetAlign = "center"
	WidgetAlignEnd     WidgetAlign = "end"
	WidgetAlignStretch WidgetAlign = "stretch"
)

// WidgetTone selects semantic color styling for widget controls/text.
type WidgetTone string

const (
	WidgetToneDefault  WidgetTone = "default"
	WidgetToneMuted    WidgetTone = "muted"
	WidgetToneAccent   WidgetTone = "accent"
	WidgetTonePositive WidgetTone = "positive"
	WidgetToneWarning  WidgetTone = "warning"
	WidgetToneDanger   WidgetTone = "danger"
)

// WidgetTextSize selects point scale for WidgetNode text.
type WidgetTextSize string

const (
	WidgetTextXs WidgetTextSize = "xs"
	WidgetTextSm WidgetTextSize = "sm"
	WidgetTextMd WidgetTextSize = "md"
	WidgetTextLg WidgetTextSize = "lg"
	WidgetTextXl WidgetTextSize = "xl"
)

// Pt returns the point size corresponding to s.
func (s WidgetTextSize) Pt() float32 {
	switch s {
	case WidgetTextXs:
		return 11.0
	case WidgetTextSm:
		return 12.5
	case WidgetTextLg:
		return 16.0
	case WidgetTextXl:
		return 20.0
	default:
		return 14.0
	}
}

// WidgetTextAlign aligns table columns.
type WidgetTextAlign string

const (
	WidgetTextAlignLeft   WidgetTextAlign = "left"
	WidgetTextAlignCenter WidgetTextAlign = "center"
	WidgetTextAlignRight  WidgetTextAlign = "right"
)

// WidgetTabItem is one tab page inside a WidgetNode "tabs" container.
type WidgetTabItem struct {
	ID       string       `json:"id"`
	Label    string       `json:"label"`
	OnSelect string       `json:"onSelect,omitempty"`
	Children []WidgetNode `json:"children,omitempty"`
}

// WidgetSelectOption is one option inside a WidgetNode "select" control.
type WidgetSelectOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// WidgetTableColumn is one column header inside a WidgetNode "table".
type WidgetTableColumn struct {
	Label string          `json:"label"`
	Align WidgetTextAlign `json:"align,omitempty"`
}

// WidgetCanvasCmd is a declarative draw command for vv.ui.Canvas2D compiled into safe SVG markup.
type WidgetCanvasCmd struct {
	Op          string   `json:"op"` // "rect", "circle", "line", "text", "path"
	X           float32  `json:"x,omitempty"`
	Y           float32  `json:"y,omitempty"`
	W           float32  `json:"w,omitempty"`
	H           float32  `json:"h,omitempty"`
	Rx          *float32 `json:"rx,omitempty"`
	Cx          float32  `json:"cx,omitempty"`
	Cy          float32  `json:"cy,omitempty"`
	R           float32  `json:"r,omitempty"`
	X1          float32  `json:"x1,omitempty"`
	Y1          float32  `json:"y1,omitempty"`
	X2          float32  `json:"x2,omitempty"`
	Y2          float32  `json:"y2,omitempty"`
	Text        string   `json:"text,omitempty"`
	Size        *float32 `json:"size,omitempty"`
	D           string   `json:"d,omitempty"`
	Fill        string   `json:"fill,omitempty"`
	Stroke      string   `json:"stroke,omitempty"`
	StrokeWidth *float32 `json:"strokeWidth,omitempty"`
}

// WidgetNode is a declarative UI tree node emitted by vv.ui.* inside the widget sandbox.
type WidgetNode struct {
	Kind string `json:"kind"`

	// Layout
	Gap      *float32     `json:"gap,omitempty"`
	Align    WidgetAlign  `json:"align,omitempty"`
	Wrap     *bool        `json:"wrap,omitempty"`
	Columns  int          `json:"columns,omitempty"`
	Children []WidgetNode `json:"children,omitempty"`

	// Card / Chart
	Title    string `json:"title,omitempty"`
	Subtitle string `json:"subtitle,omitempty"`

	// Tabs
	Active string          `json:"active,omitempty"`
	Tabs   []WidgetTabItem `json:"tabs,omitempty"`

	// Controls / Text / Metric / Badge / Progress / Divider
	Label       string               `json:"label,omitempty"`
	Tone        WidgetTone           `json:"tone,omitempty"`
	Disabled    bool                 `json:"disabled,omitempty"`
	OnPress     string               `json:"onPress,omitempty"`
	OnChange    string               `json:"onChange,omitempty"`
	OnSubmit    string               `json:"onSubmit,omitempty"`
	Value       json.RawMessage      `json:"value,omitempty"` // string or number depending on Kind
	Min         *float64             `json:"min,omitempty"`
	Max         *float64             `json:"max,omitempty"`
	Step        *float64             `json:"step,omitempty"`
	Unit        string               `json:"unit,omitempty"`
	Checked     bool                 `json:"checked,omitempty"`
	Selected    string               `json:"selected,omitempty"`
	Options     []WidgetSelectOption `json:"options,omitempty"`
	Placeholder string               `json:"placeholder,omitempty"`
	Delta       string               `json:"delta,omitempty"`
	Size        WidgetTextSize       `json:"size,omitempty"`
	Mono        bool                 `json:"mono,omitempty"`

	// Table
	TableColumns []WidgetTableColumn `json:"-"`
	Rows         [][]string          `json:"rows,omitempty"`

	// Canvas2D / Svg
	Width    *float32          `json:"width,omitempty"`
	Height   *float32          `json:"height,omitempty"`
	Commands []WidgetCanvasCmd `json:"commands,omitempty"`
	Markup   string            `json:"markup,omitempty"`

	// Markdown / Chart / Diagram / Code
	Text     string          `json:"text,omitempty"`
	Spec     json.RawMessage `json:"spec,omitempty"`
	Source   string          `json:"source,omitempty"`
	MaxWidth *float32        `json:"maxWidth,omitempty"`
	Code     string          `json:"code,omitempty"`
	Language string          `json:"language,omitempty"`
}

// UnmarshalJSON decodes WidgetNode handling the polymorphic "columns" field
// (number for Grid, array of WidgetTableColumn for Table).
func (n *WidgetNode) UnmarshalJSON(data []byte) error {
	type wireNode struct {
		Kind        string               `json:"kind"`
		Gap         *float32             `json:"gap,omitempty"`
		Align       WidgetAlign          `json:"align,omitempty"`
		Wrap        *bool                `json:"wrap,omitempty"`
		ColumnsRaw  json.RawMessage      `json:"columns,omitempty"`
		Children    []WidgetNode         `json:"children,omitempty"`
		Title       string               `json:"title,omitempty"`
		Subtitle    string               `json:"subtitle,omitempty"`
		Active      string               `json:"active,omitempty"`
		Tabs        []WidgetTabItem      `json:"tabs,omitempty"`
		Label       string               `json:"label,omitempty"`
		Tone        WidgetTone           `json:"tone,omitempty"`
		Disabled    bool                 `json:"disabled,omitempty"`
		OnPress     string               `json:"onPress,omitempty"`
		OnChange    string               `json:"onChange,omitempty"`
		OnSubmit    string               `json:"onSubmit,omitempty"`
		Value       json.RawMessage      `json:"value,omitempty"`
		Min         *float64             `json:"min,omitempty"`
		Max         *float64             `json:"max,omitempty"`
		Step        *float64             `json:"step,omitempty"`
		Unit        string               `json:"unit,omitempty"`
		Checked     bool                 `json:"checked,omitempty"`
		Selected    string               `json:"selected,omitempty"`
		Options     []WidgetSelectOption `json:"options,omitempty"`
		Placeholder string               `json:"placeholder,omitempty"`
		Delta       string               `json:"delta,omitempty"`
		Size        WidgetTextSize       `json:"size,omitempty"`
		Mono        bool                 `json:"mono,omitempty"`
		Rows        [][]string           `json:"rows,omitempty"`
		Width       *float32             `json:"width,omitempty"`
		Height      *float32             `json:"height,omitempty"`
		Commands    []WidgetCanvasCmd    `json:"commands,omitempty"`
		Markup      string               `json:"markup,omitempty"`
		Text        string               `json:"text,omitempty"`
		Spec        json.RawMessage      `json:"spec,omitempty"`
		Source      string               `json:"source,omitempty"`
		MaxWidth    *float32             `json:"maxWidth,omitempty"`
		Code        string               `json:"code,omitempty"`
		Language    string               `json:"language,omitempty"`
	}
	var w wireNode
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	if w.Kind == "" {
		return fmt.Errorf("missing widget node kind")
	}
	*n = WidgetNode{
		Kind:        w.Kind,
		Gap:         w.Gap,
		Align:       w.Align,
		Wrap:        w.Wrap,
		Children:    w.Children,
		Title:       w.Title,
		Subtitle:    w.Subtitle,
		Active:      w.Active,
		Tabs:        w.Tabs,
		Label:       w.Label,
		Tone:        w.Tone,
		Disabled:    w.Disabled,
		OnPress:     w.OnPress,
		OnChange:    w.OnChange,
		OnSubmit:    w.OnSubmit,
		Value:       w.Value,
		Min:         w.Min,
		Max:         w.Max,
		Step:        w.Step,
		Unit:        w.Unit,
		Checked:     w.Checked,
		Selected:    w.Selected,
		Options:     w.Options,
		Placeholder: w.Placeholder,
		Delta:       w.Delta,
		Size:        w.Size,
		Mono:        w.Mono,
		Rows:        w.Rows,
		Width:       w.Width,
		Height:      w.Height,
		Commands:    w.Commands,
		Markup:      w.Markup,
		Text:        w.Text,
		Spec:        w.Spec,
		Source:      w.Source,
		MaxWidth:    w.MaxWidth,
		Code:        w.Code,
		Language:    w.Language,
	}
	if len(w.ColumnsRaw) > 0 && string(w.ColumnsRaw) != "null" {
		if w.Kind == "table" {
			var cols []WidgetTableColumn
			if err := json.Unmarshal(w.ColumnsRaw, &cols); err != nil {
				return fmt.Errorf("decode table columns: %w", err)
			}
			n.TableColumns = cols
		} else {
			var c int
			if err := json.Unmarshal(w.ColumnsRaw, &c); err == nil {
				n.Columns = c
			}
		}
	}
	return nil
}

// ValueString decodes n.Value as a string (falling back to compact text representation).
func (n WidgetNode) ValueString() string {
	if len(n.Value) == 0 || string(n.Value) == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(n.Value, &s); err == nil {
		return s
	}
	return strings.TrimSpace(string(n.Value))
}

// ValueFloat64 decodes n.Value as a finite float64.
func (n WidgetNode) ValueFloat64() float64 {
	if len(n.Value) == 0 {
		return 0
	}
	var f float64
	if err := json.Unmarshal(n.Value, &f); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
		return f
	}
	return 0
}

// VvWidgetStateEvent is emitted when an interactive control inside VvWidget mutates vv.state.
type VvWidgetStateEvent struct {
	WidgetID  string `json:"widgetId"`
	StateJSON string `json:"stateJson"`
	PatchJSON string `json:"patchJson"`
}

// VvWidgetActionPayload holds typed action payload fields emitted by VvWidgetActionEvent.
type VvWidgetActionPayload struct {
	Text    string  `json:"text,omitempty"`
	Path    string  `json:"path,omitempty"`
	Href    string  `json:"href,omitempty"`
	Content string  `json:"content,omitempty"`
	Patch   string  `json:"patch,omitempty"`
	Summary string  `json:"summary,omitempty"`
	Reason  string  `json:"reason,omitempty"`
	Kind    string  `json:"kind,omitempty"`
	Message string  `json:"message,omitempty"`
	Line    *uint32 `json:"line,omitempty"`
	Column  *uint32 `json:"column,omitempty"`
	Source  string  `json:"source,omitempty"`
}

// DecodeWidgetActionPayload decodes typed payload fields from raw JSON once at the boundary.
func DecodeWidgetActionPayload(raw json.RawMessage) VvWidgetActionPayload {
	if len(raw) == 0 {
		return VvWidgetActionPayload{}
	}
	var p VvWidgetActionPayload
	_ = json.Unmarshal(raw, &p)
	return p
}

// VvWidgetActionEvent is emitted when a widget control or fault card invokes vv.action.*.
type VvWidgetActionEvent struct {
	Action    string                `json:"action"`
	Payload   VvWidgetActionPayload `json:"payload"`
	StateJSON string                `json:"stateJson"`
}

// WidgetCollabEntryKey returns the canonical CRDT entry key ("widget:<state_key>").
func WidgetCollabEntryKey(stateKey string) string {
	trimmed := strings.TrimSpace(stateKey)
	if strings.HasPrefix(trimmed, "widget:") {
		return trimmed
	}
	return "widget:" + trimmed
}

// CompileCanvas2DSVG compiles declarative Canvas2D draw commands into safe escaped SVG markup.
func CompileCanvas2DSVG(width, height float32, commands []WidgetCanvasCmd, fontFamily string) string {
	w := max(width, 1)
	h := max(height, 1)
	if fontFamily == "" {
		fontFamily = "sans-serif"
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %g %g" width="%g" height="%g">`, w, h, w, h)
	for _, cmd := range commands {
		switch cmd.Op {
		case "rect":
			rx := float32(0)
			if cmd.Rx != nil {
				rx = *cmd.Rx
			}
			fill := cmd.Fill
			if fill == "" {
				fill = "#4d7a2a"
			}
			stroke := cmd.Stroke
			if stroke == "" {
				stroke = "none"
			}
			fmt.Fprintf(&b, `<rect x="%g" y="%g" width="%g" height="%g" rx="%g" fill="%s" stroke="%s"/>`,
				cmd.X, cmd.Y, cmd.W, cmd.H, rx, escXMLAttr(fill), escXMLAttr(stroke))
		case "circle":
			fill := cmd.Fill
			if fill == "" {
				fill = "#4d7a2a"
			}
			stroke := cmd.Stroke
			if stroke == "" {
				stroke = "none"
			}
			fmt.Fprintf(&b, `<circle cx="%g" cy="%g" r="%g" fill="%s" stroke="%s"/>`,
				cmd.Cx, cmd.Cy, cmd.R, escXMLAttr(fill), escXMLAttr(stroke))
		case "line":
			stroke := cmd.Stroke
			if stroke == "" {
				stroke = "#5e5852"
			}
			sw := float32(1.5)
			if cmd.StrokeWidth != nil {
				sw = *cmd.StrokeWidth
			}
			fmt.Fprintf(&b, `<line x1="%g" y1="%g" x2="%g" y2="%g" stroke="%s" stroke-width="%g"/>`,
				cmd.X1, cmd.Y1, cmd.X2, cmd.Y2, escXMLAttr(stroke), sw)
		case "text":
			fill := cmd.Fill
			if fill == "" {
				fill = "#1c1917"
			}
			sz := float32(12)
			if cmd.Size != nil {
				sz = *cmd.Size
			}
			fmt.Fprintf(&b, `<text x="%g" y="%g" fill="%s" font-family="%s" font-size="%g">%s</text>`,
				cmd.X, cmd.Y, escXMLAttr(fill), escXMLAttr(fontFamily), sz, escXML(cmd.Text))
		case "path":
			fill := cmd.Fill
			if fill == "" {
				fill = "none"
			}
			stroke := cmd.Stroke
			if stroke == "" {
				stroke = "#4d7a2a"
			}
			sw := float32(1.5)
			if cmd.StrokeWidth != nil {
				sw = *cmd.StrokeWidth
			}
			fmt.Fprintf(&b, `<path d="%s" fill="%s" stroke="%s" stroke-width="%g"/>`,
				escXMLAttr(cmd.D), escXMLAttr(fill), escXMLAttr(stroke), sw)
		}
	}
	b.WriteString("</svg>")
	return b.String()
}

func escXML(raw string) string {
	r := strings.ReplaceAll(raw, "&", "&amp;")
	r = strings.ReplaceAll(r, "<", "&lt;")
	r = strings.ReplaceAll(r, ">", "&gt;")
	return r
}

func escXMLAttr(raw string) string {
	return strings.ReplaceAll(escXML(raw), `"`, "&quot;")
}

func formatCleanNumber(n float64) string {
	if math.Abs(n-math.Round(n)) < 1e-6 {
		return fmt.Sprintf("%d", int64(math.Round(n)))
	}
	s := fmt.Sprintf("%.2f", n)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	return s
}

func slugWidgetID(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "action"
	}
	return b.String()
}
