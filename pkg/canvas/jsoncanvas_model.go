package canvas

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
)

// ColorError indicates an invalid JSON Canvas color specification.
type ColorError struct {
	Value string
}

func (e *ColorError) Error() string {
	return fmt.Sprintf(`invalid canvas color %q: expected preset "1".."6" or hex "#RGB"/"#RGBA"/"#RRGGBB"/"#RRGGBBAA"`, e.Value)
}

type NodeID string

func (id NodeID) IsEmpty() bool  { return id == "" }
func (id NodeID) String() string { return string(id) }

type EdgeID string

func (id EdgeID) IsEmpty() bool  { return id == "" }
func (id EdgeID) String() string { return string(id) }

// NodeBounds represents the integer pixel bounds mandated by JSON Canvas 1.0.
type NodeBounds struct {
	X      int64 `json:"x"`
	Y      int64 `json:"y"`
	Width  int64 `json:"width"`
	Height int64 `json:"height"`
}

func NewNodeBounds(x, y, width, height int64) NodeBounds {
	return NodeBounds{X: x, Y: y, Width: width, Height: height}
}
func (b NodeBounds) IsPositive() bool { return b.Width > 0 && b.Height > 0 }
func (b NodeBounds) ToRect() Rect {
	return Rect{X: float64(b.X), Y: float64(b.Y), Width: float64(b.Width), Height: float64(b.Height)}
}

// Rect represents a 2D axis-aligned rectangle in floating-point canvas coordinates.
type Rect struct {
	X, Y, Width, Height float64
}

func NewRect(x, y, width, height float64) Rect { return Rect{X: x, Y: y, Width: width, Height: height} }
func (r Rect) Right() float64                  { return r.X + r.Width }
func (r Rect) Bottom() float64                 { return r.Y + r.Height }

func (r Rect) Union(other Rect) Rect {
	minX, minY := math.Min(r.X, other.X), math.Min(r.Y, other.Y)
	return Rect{X: minX, Y: minY, Width: math.Max(r.Right(), other.Right()) - minX, Height: math.Max(r.Bottom(), other.Bottom()) - minY}
}

func (r Rect) Expand(margin float64) Rect {
	return Rect{X: r.X - margin, Y: r.Y - margin, Width: r.Width + margin*2, Height: r.Height + margin*2}
}

// RGBA8 represents an 8-bit per channel sRGB color with straight alpha.
type RGBA8 struct{ R, G, B, A uint8 }

func RGB(r, g, b uint8) RGBA8         { return RGBA8{R: r, G: g, B: b, A: 255} }
func RGBA(r, g, b, a uint8) RGBA8     { return RGBA8{R: r, G: g, B: b, A: a} }
func RGBA8FromHexU32(rgb uint32) RGBA8 { return RGB(uint8(rgb>>16), uint8(rgb>>8), uint8(rgb)) }
func (c RGBA8) ToHexRGB() string      { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }
func (c RGBA8) Opacity() float64      { return float64(c.A) / 255.0 }

// PresetColor enumerates the six JSON Canvas 1.0 preset color codes ("1".."6").
type PresetColor uint8

const (
	PresetRed PresetColor = iota + 1
	PresetOrange
	PresetYellow
	PresetGreen
	PresetCyan
	PresetPurple
)

var AllPresetColors = [6]PresetColor{PresetRed, PresetOrange, PresetYellow, PresetGreen, PresetCyan, PresetPurple}

func (p PresetColor) Code() string {
	if p >= PresetRed && p <= PresetPurple {
		return string(rune('0' + p))
	}
	return ""
}
func (p PresetColor) Index() int {
	if p >= PresetRed && p <= PresetPurple {
		return int(p - 1)
	}
	return 0
}
func (p PresetColor) String() string { return p.Code() }

func ParsePresetColor(code string) (PresetColor, bool) {
	if len(code) == 1 && code[0] >= '1' && code[0] <= '6' {
		return PresetColor(code[0] - '0'), true
	}
	return 0, false
}

// CanvasColor represents either a JSON Canvas preset ("1".."6") or a hex color string.
type CanvasColor struct {
	IsPreset bool
	Preset   PresetColor
	Hex      string
}

func PresetCanvasColor(p PresetColor) CanvasColor { return CanvasColor{IsPreset: true, Preset: p} }

func HexCanvasColor(value string) (CanvasColor, error) {
	if _, ok := ParseHexRGBA(value); !ok {
		return CanvasColor{}, &ColorError{Value: value}
	}
	return CanvasColor{Hex: value}, nil
}

func ParseCanvasColor(s string) (CanvasColor, error) {
	if p, ok := ParsePresetColor(s); ok {
		return PresetCanvasColor(p), nil
	}
	if _, ok := ParseHexRGBA(s); ok {
		return CanvasColor{Hex: s}, nil
	}
	return CanvasColor{}, &ColorError{Value: s}
}

func (c CanvasColor) IsValid() bool {
	if c.IsPreset {
		return c.Preset >= PresetRed && c.Preset <= PresetPurple
	}
	_, ok := ParseHexRGBA(c.Hex)
	return ok
}

func (c CanvasColor) String() string {
	if c.IsPreset {
		return c.Preset.Code()
	}
	return c.Hex
}

func (c CanvasColor) ToHexRGBA() (RGBA8, bool) {
	if c.IsPreset {
		return RGBA8{}, false
	}
	return ParseHexRGBA(c.Hex)
}

func (c CanvasColor) MarshalJSON() ([]byte, error) { return json.Marshal(c.String()) }
func (c *CanvasColor) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	parsed, err := ParseCanvasColor(raw)
	if err != nil {
		return err
	}
	*c = parsed
	return nil
}

// ParseHexRGBA parses #RGB, #RGBA, #RRGGBB, or #RRGGBBAA into RGBA8.
func ParseHexRGBA(input string) (RGBA8, bool) {
	hexStr, ok := strings.CutPrefix(input, "#")
	if !ok || (len(hexStr) != 3 && len(hexStr) != 4 && len(hexStr) != 6 && len(hexStr) != 8) {
		return RGBA8{}, false
	}
	var nibbles [8]uint8
	for i := range len(hexStr) {
		b := hexStr[i]
		switch {
		case b >= '0' && b <= '9':
			nibbles[i] = b - '0'
		case b >= 'a' && b <= 'f':
			nibbles[i] = b - 'a' + 10
		case b >= 'A' && b <= 'F':
			nibbles[i] = b - 'A' + 10
		default:
			return RGBA8{}, false
		}
	}
	switch len(hexStr) {
	case 3:
		return RGB(nibbles[0]*17, nibbles[1]*17, nibbles[2]*17), true
	case 4:
		return RGBA(nibbles[0]*17, nibbles[1]*17, nibbles[2]*17, nibbles[3]*17), true
	case 6:
		return RGB((nibbles[0]<<4)|nibbles[1], (nibbles[2]<<4)|nibbles[3], (nibbles[4]<<4)|nibbles[5]), true
	default:
		return RGBA((nibbles[0]<<4)|nibbles[1], (nibbles[2]<<4)|nibbles[3], (nibbles[4]<<4)|nibbles[5], (nibbles[6]<<4)|nibbles[7]), true
	}
}

func unmarshalCanvasEnum[T ~string](data []byte, dst *T, label string, valid ...T) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	v := T(raw)
	if !slices.Contains(valid, v) {
		return fmt.Errorf("invalid canvas %s %q", label, raw)
	}
	*dst = v
	return nil
}

type Side string

const (
	SideTop    Side = "top"
	SideRight  Side = "right"
	SideBottom Side = "bottom"
	SideLeft   Side = "left"
)

func (s Side) Opposite() Side {
	switch s {
	case SideTop:
		return SideBottom
	case SideRight:
		return SideLeft
	case SideBottom:
		return SideTop
	case SideLeft:
		return SideRight
	default:
		return s
	}
}

func (s Side) Clockwise() Side {
	switch s {
	case SideTop:
		return SideRight
	case SideRight:
		return SideBottom
	case SideBottom:
		return SideLeft
	case SideLeft:
		return SideTop
	default:
		return s
	}
}

func (s Side) IsValid() bool {
	return s == SideTop || s == SideRight || s == SideBottom || s == SideLeft
}
func (s *Side) UnmarshalJSON(data []byte) error {
	return unmarshalCanvasEnum(data, s, "side", SideTop, SideRight, SideBottom, SideLeft)
}

type End string

const (
	EndNone  End = "none"
	EndArrow End = "arrow"
)

func (e End) IsValid() bool { return e == EndNone || e == EndArrow }
func (e *End) UnmarshalJSON(data []byte) error {
	return unmarshalCanvasEnum(data, e, "end", EndNone, EndArrow)
}

type BackgroundStyle string

const (
	BackgroundCover  BackgroundStyle = "cover"
	BackgroundRatio  BackgroundStyle = "ratio"
	BackgroundRepeat BackgroundStyle = "repeat"
)

func (b BackgroundStyle) IsValid() bool {
	return b == BackgroundCover || b == BackgroundRatio || b == BackgroundRepeat
}
func (b *BackgroundStyle) UnmarshalJSON(data []byte) error {
	return unmarshalCanvasEnum(data, b, "backgroundStyle", BackgroundCover, BackgroundRatio, BackgroundRepeat)
}

type NodeType string

const (
	NodeTypeText  NodeType = "text"
	NodeTypeFile  NodeType = "file"
	NodeTypeLink  NodeType = "link"
	NodeTypeGroup NodeType = "group"
)

// NodeBase holds fields common to all four JSON Canvas 1.0 node variants.
type NodeBase struct {
	ID         NodeID          `json:"id"`
	X          int64           `json:"x"`
	Y          int64           `json:"y"`
	Width      int64           `json:"width"`
	Height     int64           `json:"height"`
	Color      *CanvasColor    `json:"color,omitempty"`
	Extensions ExtensionFields `json:"-"`
}

func newNodeBase(id NodeID, b NodeBounds) NodeBase {
	return NodeBase{ID: id, X: b.X, Y: b.Y, Width: b.Width, Height: b.Height}
}

type TextNode struct {
	NodeBase
	Text string `json:"text"`
}

type FileNode struct {
	NodeBase
	File    string  `json:"file"`
	Subpath *string `json:"subpath,omitempty"`
}

type LinkNode struct {
	NodeBase
	URL string `json:"url"`
}

type GroupNode struct {
	NodeBase
	Label           *string          `json:"label,omitempty"`
	Background      *string          `json:"background,omitempty"`
	BackgroundStyle *BackgroundStyle `json:"backgroundStyle,omitempty"`
}

// Node is the discriminated union of all JSON Canvas 1.0 node types.
type Node struct {
	Type  NodeType
	Text  *TextNode
	File  *FileNode
	Link  *LinkNode
	Group *GroupNode
}

func NewTextNode(id NodeID, bounds NodeBounds, text string) Node {
	return Node{Type: NodeTypeText, Text: &TextNode{NodeBase: newNodeBase(id, bounds), Text: text}}
}
func NewFileNode(id NodeID, bounds NodeBounds, file string) Node {
	return Node{Type: NodeTypeFile, File: &FileNode{NodeBase: newNodeBase(id, bounds), File: file}}
}
func NewLinkNode(id NodeID, bounds NodeBounds, url string) Node {
	return Node{Type: NodeTypeLink, Link: &LinkNode{NodeBase: newNodeBase(id, bounds), URL: url}}
}
func NewGroupNode(id NodeID, bounds NodeBounds, label *string) Node {
	return Node{Type: NodeTypeGroup, Group: &GroupNode{NodeBase: newNodeBase(id, bounds), Label: label}}
}

func (n *Node) base() *NodeBase {
	switch n.Type {
	case NodeTypeText:
		if n.Text != nil {
			return &n.Text.NodeBase
		}
	case NodeTypeFile:
		if n.File != nil {
			return &n.File.NodeBase
		}
	case NodeTypeLink:
		if n.Link != nil {
			return &n.Link.NodeBase
		}
	case NodeTypeGroup:
		if n.Group != nil {
			return &n.Group.NodeBase
		}
	}
	return nil
}

func (n Node) WithColor(color CanvasColor) Node { n.SetColor(&color); return n }
func (n *Node) ID() NodeID {
	if b := n.base(); b != nil {
		return b.ID
	}
	return ""
}
func (n *Node) X() int64 {
	if b := n.base(); b != nil {
		return b.X
	}
	return 0
}
func (n *Node) Y() int64 {
	if b := n.base(); b != nil {
		return b.Y
	}
	return 0
}
func (n *Node) Width() int64 {
	if b := n.base(); b != nil {
		return b.Width
	}
	return 0
}
func (n *Node) Height() int64 {
	if b := n.base(); b != nil {
		return b.Height
	}
	return 0
}
func (n *Node) Bounds() NodeBounds {
	return NodeBounds{X: n.X(), Y: n.Y(), Width: n.Width(), Height: n.Height()}
}
func (n *Node) Rect() Rect { return n.Bounds().ToRect() }
func (n *Node) Color() *CanvasColor {
	if b := n.base(); b != nil {
		return b.Color
	}
	return nil
}
func (n *Node) SetColor(color *CanvasColor) {
	if b := n.base(); b != nil {
		if color == nil {
			b.Color = nil
		} else {
			cp := *color
			b.Color = &cp
		}
	}
}
func (n *Node) Extensions() *ExtensionFields {
	if b := n.base(); b != nil {
		return &b.Extensions
	}
	return nil
}
func (n *Node) AsText() *TextNode {
	if n.Type == NodeTypeText {
		return n.Text
	}
	return nil
}
func (n *Node) AsFile() *FileNode {
	if n.Type == NodeTypeFile {
		return n.File
	}
	return nil
}
func (n *Node) AsLink() *LinkNode {
	if n.Type == NodeTypeLink {
		return n.Link
	}
	return nil
}
func (n *Node) AsGroup() *GroupNode {
	if n.Type == NodeTypeGroup {
		return n.Group
	}
	return nil
}

var (
	textNodeKnownKeys  = map[string]struct{}{"type": {}, "id": {}, "x": {}, "y": {}, "width": {}, "height": {}, "color": {}, "text": {}}
	fileNodeKnownKeys  = map[string]struct{}{"type": {}, "id": {}, "x": {}, "y": {}, "width": {}, "height": {}, "color": {}, "file": {}, "subpath": {}}
	linkNodeKnownKeys  = map[string]struct{}{"type": {}, "id": {}, "x": {}, "y": {}, "width": {}, "height": {}, "color": {}, "url": {}}
	groupNodeKnownKeys = map[string]struct{}{"type": {}, "id": {}, "x": {}, "y": {}, "width": {}, "height": {}, "color": {}, "label": {}, "background": {}, "backgroundStyle": {}}
	edgeKnownKeys      = map[string]struct{}{"id": {}, "fromNode": {}, "fromSide": {}, "fromEnd": {}, "toNode": {}, "toSide": {}, "toEnd": {}, "color": {}, "label": {}}
	canvasKnownKeys    = map[string]struct{}{"nodes": {}, "edges": {}}
)

func marshalTaggedNode(typ NodeType, payload any, ext ExtensionFields) ([]byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	tagBytes, err := json.Marshal(typ)
	if err != nil {
		return nil, err
	}
	// Prepend `"type":<tag>` inside JSON object `{...}`
	out := make([]byte, 0, len(raw)+len(tagBytes)+10)
	out = append(out, `{"type":`...)
	out = append(out, tagBytes...)
	if len(raw) > 2 {
		out = append(out, ',')
		out = append(out, raw[1:]...)
	} else {
		out = append(out, '}')
	}
	return mergeExtensionsIntoObject(out, ext)
}

func (n Node) MarshalJSON() ([]byte, error) {
	switch n.Type {
	case NodeTypeText:
		if n.Text == nil {
			return nil, fmt.Errorf("nil TextNode payload")
		}
		return marshalTaggedNode(NodeTypeText, n.Text, n.Text.Extensions)
	case NodeTypeFile:
		if n.File == nil {
			return nil, fmt.Errorf("nil FileNode payload")
		}
		return marshalTaggedNode(NodeTypeFile, n.File, n.File.Extensions)
	case NodeTypeLink:
		if n.Link == nil {
			return nil, fmt.Errorf("nil LinkNode payload")
		}
		return marshalTaggedNode(NodeTypeLink, n.Link, n.Link.Extensions)
	case NodeTypeGroup:
		if n.Group == nil {
			return nil, fmt.Errorf("nil GroupNode payload")
		}
		return marshalTaggedNode(NodeTypeGroup, n.Group, n.Group.Extensions)
	default:
		return nil, fmt.Errorf("unknown node type %q", n.Type)
	}
}

func decodeNodeVariant[T any](data []byte, known map[string]struct{}, dst **T, extOf func(*T) *ExtensionFields) error {
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	ext, err := extractExtensions(data, known)
	if err != nil {
		return err
	}
	*extOf(&v) = ext
	*dst = &v
	return nil
}

func (n *Node) UnmarshalJSON(data []byte) error {
	var header struct {
		Type NodeType `json:"type"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return err
	}
	*n = Node{Type: header.Type}
	switch header.Type {
	case NodeTypeText:
		return decodeNodeVariant(data, textNodeKnownKeys, &n.Text, func(v *TextNode) *ExtensionFields { return &v.Extensions })
	case NodeTypeFile:
		return decodeNodeVariant(data, fileNodeKnownKeys, &n.File, func(v *FileNode) *ExtensionFields { return &v.Extensions })
	case NodeTypeLink:
		return decodeNodeVariant(data, linkNodeKnownKeys, &n.Link, func(v *LinkNode) *ExtensionFields { return &v.Extensions })
	case NodeTypeGroup:
		return decodeNodeVariant(data, groupNodeKnownKeys, &n.Group, func(v *GroupNode) *ExtensionFields { return &v.Extensions })
	default:
		return fmt.Errorf("unknown canvas node type %q", header.Type)
	}
}

// Edge represents a directed or undirected connector between two nodes.
type Edge struct {
	ID         EdgeID          `json:"id"`
	FromNode   NodeID          `json:"fromNode"`
	FromSide   *Side           `json:"fromSide,omitempty"`
	FromEnd    *End            `json:"fromEnd,omitempty"`
	ToNode     NodeID          `json:"toNode"`
	ToSide     *Side           `json:"toSide,omitempty"`
	ToEnd      *End            `json:"toEnd,omitempty"`
	Color      *CanvasColor    `json:"color,omitempty"`
	Label      *string         `json:"label,omitempty"`
	Extensions ExtensionFields `json:"-"`
}

func NewEdge(id EdgeID, fromNode, toNode NodeID) Edge {
	return Edge{ID: id, FromNode: fromNode, ToNode: toNode}
}
func (e Edge) WithSides(fromSide, toSide *Side) Edge { e.FromSide, e.ToSide = fromSide, toSide; return e }
func (e Edge) WithEnds(fromEnd, toEnd *End) Edge     { e.FromEnd, e.ToEnd = fromEnd, toEnd; return e }
func (e Edge) WithColor(color CanvasColor) Edge      { e.Color = &color; return e }
func (e Edge) WithLabel(label string) Edge           { e.Label = &label; return e }
func (e *Edge) EffectiveFromEnd() End {
	if e.FromEnd != nil {
		return *e.FromEnd
	}
	return EndNone
}
func (e *Edge) EffectiveToEnd() End {
	if e.ToEnd != nil {
		return *e.ToEnd
	}
	return EndArrow
}

func (e Edge) MarshalJSON() ([]byte, error) {
	type alias Edge
	base, err := json.Marshal(alias(e))
	if err != nil {
		return nil, err
	}
	return mergeExtensionsIntoObject(base, e.Extensions)
}

func (e *Edge) UnmarshalJSON(data []byte) error {
	type alias Edge
	var tmp alias
	if err := json.Unmarshal(data, &tmp); err != nil {
		return err
	}
	ext, err := extractExtensions(data, edgeKnownKeys)
	if err != nil {
		return err
	}
	*e = Edge(tmp)
	e.Extensions = ext
	return nil
}

// Canvas represents a JSON Canvas 1.0 document.
type Canvas struct {
	Nodes      []Node          `json:"nodes"`
	Edges      []Edge          `json:"edges"`
	Extensions ExtensionFields `json:"-"`
}

func NewCanvas() *Canvas { return &Canvas{Nodes: []Node{}, Edges: []Edge{}} }

func ParseCanvas(input []byte) (*Canvas, error) {
	c, err := ParseCanvasUnchecked(input)
	if err != nil {
		return nil, err
	}
	if err := Validate(c); err != nil {
		return nil, err
	}
	return c, nil
}

func ParseCanvasUnchecked(input []byte) (*Canvas, error) {
	var c Canvas
	if err := json.Unmarshal(input, &c); err != nil {
		return nil, fmt.Errorf("json codec error: %w", err)
	}
	return &c, nil
}

func (c Canvas) MarshalJSON() ([]byte, error) {
	nodes, edges := c.Nodes, c.Edges
	if nodes == nil {
		nodes = []Node{}
	}
	if edges == nil {
		edges = []Edge{}
	}
	base, err := json.Marshal(struct {
		Nodes []Node `json:"nodes"`
		Edges []Edge `json:"edges"`
	}{Nodes: nodes, Edges: edges})
	if err != nil {
		return nil, err
	}
	return mergeExtensionsIntoObject(base, c.Extensions)
}

func (c *Canvas) UnmarshalJSON(data []byte) error {
	var w struct {
		Nodes []Node `json:"nodes"`
		Edges []Edge `json:"edges"`
	}
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	ext, err := extractExtensions(data, canvasKnownKeys)
	if err != nil {
		return err
	}
	if w.Nodes == nil {
		w.Nodes = []Node{}
	}
	if w.Edges == nil {
		w.Edges = []Edge{}
	}
	c.Nodes, c.Edges, c.Extensions = w.Nodes, w.Edges, ext
	return nil
}

func (c *Canvas) ToJSON() (string, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("json codec error: %w", err)
	}
	return string(b), nil
}

func (c *Canvas) ToJSONPretty() (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(c); err != nil {
		return "", fmt.Errorf("json codec error: %w", err)
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

func (c *Canvas) Validate() error { return Validate(c) }

func (c *Canvas) StripExtensions() {
	c.Extensions.Clear()
	for i := range c.Nodes {
		if ext := c.Nodes[i].Extensions(); ext != nil {
			ext.Clear()
		}
	}
	for i := range c.Edges {
		c.Edges[i].Extensions.Clear()
	}
}

func (c *Canvas) Node(id NodeID) *Node {
	for i := range c.Nodes {
		if c.Nodes[i].ID() == id {
			return &c.Nodes[i]
		}
	}
	return nil
}

func (c *Canvas) ContentBounds() (Rect, bool) {
	if len(c.Nodes) == 0 {
		return Rect{}, false
	}
	bounds := c.Nodes[0].Rect()
	for i := 1; i < len(c.Nodes); i++ {
		bounds = bounds.Union(c.Nodes[i].Rect())
	}
	return bounds, true
}
