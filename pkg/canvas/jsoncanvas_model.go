package canvas

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// ColorError indicates an invalid JSON Canvas color specification.
type colorError struct {
	Value string
}

func (e *colorError) Error() string {
	return fmt.Sprintf(`invalid canvas color %q: expected preset "1".."6" or hex "#RGB"/"#RGBA"/"#RRGGBB"/"#RRGGBBAA"`, e.Value)
}

type intNodeID string

func (id intNodeID) IsEmpty() bool  { return id == "" }
func (id intNodeID) String() string { return string(id) }

type edgeID string

func (id edgeID) IsEmpty() bool  { return id == "" }
func (id edgeID) String() string { return string(id) }

// NodeBounds represents the integer pixel bounds mandated by JSON Canvas 1.0.
type nodeBounds struct {
	X      int64 `json:"x"`
	Y      int64 `json:"y"`
	Width  int64 `json:"width"`
	Height int64 `json:"height"`
}

func newNodeBounds(x, y, width, height int64) nodeBounds {
	return nodeBounds{X: x, Y: y, Width: width, Height: height}
}
func (b nodeBounds) IsPositive() bool { return b.Width > 0 && b.Height > 0 }

// RGBA8 represents an 8-bit per channel sRGB color with straight alpha.
type rgba8 struct{ R, G, B, A uint8 }

func rgb(r, g, b uint8) rgba8        { return rgba8{R: r, G: g, B: b, A: 255} }
func intRGBA(r, g, b, a uint8) rgba8 { return rgba8{R: r, G: g, B: b, A: a} }

// PresetColor enumerates the six JSON Canvas 1.0 preset color codes ("1".."6").
type presetColor uint8

const (
	presetRed presetColor = iota + 1
	presetOrange
	presetYellow
	presetGreen
	presetCyan
	presetPurple
)

func (p presetColor) Code() string {
	if p >= presetRed && p <= presetPurple {
		return string(rune('0' + p))
	}
	return ""
}
func (p presetColor) String() string { return p.Code() }

func parsePresetColor(code string) (presetColor, bool) {
	if len(code) == 1 && code[0] >= '1' && code[0] <= '6' {
		return presetColor(code[0] - '0'), true
	}
	return 0, false
}

// CanvasColor represents either a JSON Canvas preset ("1".."6") or a hex color string.
type canvasColor struct {
	IsPreset bool
	Preset   presetColor
	Hex      string
}

func presetCanvasColor(p presetColor) canvasColor { return canvasColor{IsPreset: true, Preset: p} }

func hexCanvasColor(value string) (canvasColor, error) {
	if _, ok := parseHexRGBA(value); !ok {
		return canvasColor{}, &colorError{Value: value}
	}
	return canvasColor{Hex: value}, nil
}

func parseCanvasColor(s string) (canvasColor, error) {
	if p, ok := parsePresetColor(s); ok {
		return presetCanvasColor(p), nil
	}
	if _, ok := parseHexRGBA(s); ok {
		return canvasColor{Hex: s}, nil
	}
	return canvasColor{}, &colorError{Value: s}
}

func (c canvasColor) IsValid() bool {
	if c.IsPreset {
		return c.Preset >= presetRed && c.Preset <= presetPurple
	}
	_, ok := parseHexRGBA(c.Hex)
	return ok
}

func (c canvasColor) String() string {
	if c.IsPreset {
		return c.Preset.Code()
	}
	return c.Hex
}

func (c canvasColor) MarshalJSON() ([]byte, error) { return json.Marshal(c.String()) }
func (c *canvasColor) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	parsed, err := parseCanvasColor(raw)
	if err != nil {
		return err
	}
	*c = parsed
	return nil
}

// ParseHexRGBA parses #RGB, #RGBA, #RRGGBB, or #RRGGBBAA into RGBA8.
func parseHexRGBA(input string) (rgba8, bool) {
	hexStr, ok := strings.CutPrefix(input, "#")
	if !ok || (len(hexStr) != 3 && len(hexStr) != 4 && len(hexStr) != 6 && len(hexStr) != 8) {
		return rgba8{}, false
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
			return rgba8{}, false
		}
	}
	switch len(hexStr) {
	case 3:
		return rgb(nibbles[0]*17, nibbles[1]*17, nibbles[2]*17), true
	case 4:
		return intRGBA(nibbles[0]*17, nibbles[1]*17, nibbles[2]*17, nibbles[3]*17), true
	case 6:
		return rgb((nibbles[0]<<4)|nibbles[1], (nibbles[2]<<4)|nibbles[3], (nibbles[4]<<4)|nibbles[5]), true
	default:
		return intRGBA((nibbles[0]<<4)|nibbles[1], (nibbles[2]<<4)|nibbles[3], (nibbles[4]<<4)|nibbles[5], (nibbles[6]<<4)|nibbles[7]), true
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

type intSide string

const (
	sideTop    intSide = "top"
	sideRight  intSide = "right"
	sideBottom intSide = "bottom"
	sideLeft   intSide = "left"
)

func (s *intSide) UnmarshalJSON(data []byte) error {
	return unmarshalCanvasEnum(data, s, "side", sideTop, sideRight, sideBottom, sideLeft)
}

type intEnd string

const (
	endNone  intEnd = "none"
	endArrow intEnd = "arrow"
)

func (e *intEnd) UnmarshalJSON(data []byte) error {
	return unmarshalCanvasEnum(data, e, "end", endNone, endArrow)
}

type backgroundStyle string

const (
	backgroundCover  backgroundStyle = "cover"
	backgroundRatio  backgroundStyle = "ratio"
	backgroundRepeat backgroundStyle = "repeat"
)

func (b *backgroundStyle) UnmarshalJSON(data []byte) error {
	return unmarshalCanvasEnum(data, b, "backgroundStyle", backgroundCover, backgroundRatio, backgroundRepeat)
}

type nodeType string

const (
	nodeTypeText  nodeType = "text"
	nodeTypeFile  nodeType = "file"
	nodeTypeLink  nodeType = "link"
	nodeTypeGroup nodeType = "group"
)

// nodeBase holds fields common to all four JSON Canvas 1.0 node variants.
type nodeBase struct {
	ID         intNodeID       `json:"id"`
	X          int64           `json:"x"`
	Y          int64           `json:"y"`
	Width      int64           `json:"width"`
	Height     int64           `json:"height"`
	Color      *canvasColor    `json:"color,omitempty"`
	Extensions extensionFields `json:"-"`
}

func newnodeBase(id intNodeID, b nodeBounds) nodeBase {
	return nodeBase{ID: id, X: b.X, Y: b.Y, Width: b.Width, Height: b.Height}
}

type textNode struct {
	nodeBase
	Text string `json:"text"`
}

type fileNode struct {
	nodeBase
	File    string  `json:"file"`
	Subpath *string `json:"subpath,omitempty"`
}

type linkNode struct {
	nodeBase
	URL string `json:"url"`
}

type groupNode struct {
	nodeBase
	Label           *string          `json:"label,omitempty"`
	Background      *string          `json:"background,omitempty"`
	BackgroundStyle *backgroundStyle `json:"backgroundStyle,omitempty"`
}

// Node is the discriminated union of all JSON Canvas 1.0 node types.
type intNode struct {
	Type  nodeType
	Text  *textNode
	File  *fileNode
	Link  *linkNode
	Group *groupNode
}

func newTextNode(id intNodeID, bounds nodeBounds, text string) intNode {
	return intNode{Type: nodeTypeText, Text: &textNode{nodeBase: newnodeBase(id, bounds), Text: text}}
}
func newFileNode(id intNodeID, bounds nodeBounds, file string) intNode {
	return intNode{Type: nodeTypeFile, File: &fileNode{nodeBase: newnodeBase(id, bounds), File: file}}
}
func newLinkNode(id intNodeID, bounds nodeBounds, url string) intNode {
	return intNode{Type: nodeTypeLink, Link: &linkNode{nodeBase: newnodeBase(id, bounds), URL: url}}
}
func newGroupNode(id intNodeID, bounds nodeBounds, label *string) intNode {
	return intNode{Type: nodeTypeGroup, Group: &groupNode{nodeBase: newnodeBase(id, bounds), Label: label}}
}

func (n *intNode) base() *nodeBase {
	switch n.Type {
	case nodeTypeText:
		if n.Text != nil {
			return &n.Text.nodeBase
		}
	case nodeTypeFile:
		if n.File != nil {
			return &n.File.nodeBase
		}
	case nodeTypeLink:
		if n.Link != nil {
			return &n.Link.nodeBase
		}
	case nodeTypeGroup:
		if n.Group != nil {
			return &n.Group.nodeBase
		}
	}
	return nil
}

func (n intNode) WithColor(color canvasColor) intNode { n.SetColor(&color); return n }
func (n *intNode) ID() intNodeID {
	if b := n.base(); b != nil {
		return b.ID
	}
	return ""
}
func (n *intNode) X() int64 {
	if b := n.base(); b != nil {
		return b.X
	}
	return 0
}
func (n *intNode) Y() int64 {
	if b := n.base(); b != nil {
		return b.Y
	}
	return 0
}
func (n *intNode) Width() int64 {
	if b := n.base(); b != nil {
		return b.Width
	}
	return 0
}
func (n *intNode) Height() int64 {
	if b := n.base(); b != nil {
		return b.Height
	}
	return 0
}
func (n *intNode) Bounds() nodeBounds {
	return nodeBounds{X: n.X(), Y: n.Y(), Width: n.Width(), Height: n.Height()}
}
func (n *intNode) Color() *canvasColor {
	if b := n.base(); b != nil {
		return b.Color
	}
	return nil
}
func (n *intNode) SetColor(color *canvasColor) {
	if b := n.base(); b != nil {
		if color == nil {
			b.Color = nil
		} else {
			cp := *color
			b.Color = &cp
		}
	}
}
func (n *intNode) Extensions() *extensionFields {
	if b := n.base(); b != nil {
		return &b.Extensions
	}
	return nil
}
func (n *intNode) AsFile() *fileNode {
	if n.Type == nodeTypeFile {
		return n.File
	}
	return nil
}
func (n *intNode) AsLink() *linkNode {
	if n.Type == nodeTypeLink {
		return n.Link
	}
	return nil
}
func (n *intNode) AsGroup() *groupNode {
	if n.Type == nodeTypeGroup {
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

func marshalTaggedNode(typ nodeType, payload any, ext extensionFields) ([]byte, error) {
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

func (n intNode) MarshalJSON() ([]byte, error) {
	switch n.Type {
	case nodeTypeText:
		if n.Text == nil {
			return nil, fmt.Errorf("nil TextNode payload")
		}
		return marshalTaggedNode(nodeTypeText, n.Text, n.Text.Extensions)
	case nodeTypeFile:
		if n.File == nil {
			return nil, fmt.Errorf("nil FileNode payload")
		}
		return marshalTaggedNode(nodeTypeFile, n.File, n.File.Extensions)
	case nodeTypeLink:
		if n.Link == nil {
			return nil, fmt.Errorf("nil LinkNode payload")
		}
		return marshalTaggedNode(nodeTypeLink, n.Link, n.Link.Extensions)
	case nodeTypeGroup:
		if n.Group == nil {
			return nil, fmt.Errorf("nil GroupNode payload")
		}
		return marshalTaggedNode(nodeTypeGroup, n.Group, n.Group.Extensions)
	default:
		return nil, fmt.Errorf("unknown node type %q", n.Type)
	}
}

func decodeNodeVariant[T any](data []byte, known map[string]struct{}, dst **T, extOf func(*T) *extensionFields) error {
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

func (n *intNode) UnmarshalJSON(data []byte) error {
	var header struct {
		Type nodeType `json:"type"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return err
	}
	*n = intNode{Type: header.Type}
	switch header.Type {
	case nodeTypeText:
		return decodeNodeVariant(data, textNodeKnownKeys, &n.Text, func(v *textNode) *extensionFields { return &v.Extensions })
	case nodeTypeFile:
		return decodeNodeVariant(data, fileNodeKnownKeys, &n.File, func(v *fileNode) *extensionFields { return &v.Extensions })
	case nodeTypeLink:
		return decodeNodeVariant(data, linkNodeKnownKeys, &n.Link, func(v *linkNode) *extensionFields { return &v.Extensions })
	case nodeTypeGroup:
		return decodeNodeVariant(data, groupNodeKnownKeys, &n.Group, func(v *groupNode) *extensionFields { return &v.Extensions })
	default:
		return fmt.Errorf("unknown canvas node type %q", header.Type)
	}
}

// Edge represents a directed or undirected connector between two nodes.
type intEdge struct {
	ID         edgeID          `json:"id"`
	FromNode   intNodeID       `json:"fromNode"`
	FromSide   *intSide        `json:"fromSide,omitempty"`
	FromEnd    *intEnd         `json:"fromEnd,omitempty"`
	ToNode     intNodeID       `json:"toNode"`
	ToSide     *intSide        `json:"toSide,omitempty"`
	ToEnd      *intEnd         `json:"toEnd,omitempty"`
	Color      *canvasColor    `json:"color,omitempty"`
	Label      *string         `json:"label,omitempty"`
	Extensions extensionFields `json:"-"`
}

func newEdge(id edgeID, fromNode, toNode intNodeID) intEdge {
	return intEdge{ID: id, FromNode: fromNode, ToNode: toNode}
}
func (e intEdge) WithSides(fromSide, toSide *intSide) intEdge {
	e.FromSide, e.ToSide = fromSide, toSide
	return e
}
func (e intEdge) WithEnds(fromEnd, toEnd *intEnd) intEdge {
	e.FromEnd, e.ToEnd = fromEnd, toEnd
	return e
}
func (e intEdge) WithLabel(label string) intEdge { e.Label = &label; return e }

func (e intEdge) MarshalJSON() ([]byte, error) {
	type alias intEdge
	base, err := json.Marshal(alias(e))
	if err != nil {
		return nil, err
	}
	return mergeExtensionsIntoObject(base, e.Extensions)
}

func (e *intEdge) UnmarshalJSON(data []byte) error {
	type alias intEdge
	var tmp alias
	if err := json.Unmarshal(data, &tmp); err != nil {
		return err
	}
	ext, err := extractExtensions(data, edgeKnownKeys)
	if err != nil {
		return err
	}
	*e = intEdge(tmp)
	e.Extensions = ext
	return nil
}

// Canvas represents a JSON Canvas 1.0 document.
type intCanvas struct {
	Nodes      []intNode       `json:"nodes"`
	Edges      []intEdge       `json:"edges"`
	Extensions extensionFields `json:"-"`
}

func newCanvas() *intCanvas { return &intCanvas{Nodes: []intNode{}, Edges: []intEdge{}} }

func parseCanvas(input []byte) (*intCanvas, error) {
	c, err := parseCanvasUnchecked(input)
	if err != nil {
		return nil, err
	}
	if err := validate(c); err != nil {
		return nil, err
	}
	return c, nil
}

func parseCanvasUnchecked(input []byte) (*intCanvas, error) {
	var c intCanvas
	if err := json.Unmarshal(input, &c); err != nil {
		return nil, fmt.Errorf("json codec error: %w", err)
	}
	return &c, nil
}

func (c intCanvas) MarshalJSON() ([]byte, error) {
	nodes, edges := c.Nodes, c.Edges
	if nodes == nil {
		nodes = []intNode{}
	}
	if edges == nil {
		edges = []intEdge{}
	}
	base, err := json.Marshal(struct {
		Nodes []intNode `json:"nodes"`
		Edges []intEdge `json:"edges"`
	}{Nodes: nodes, Edges: edges})
	if err != nil {
		return nil, err
	}
	return mergeExtensionsIntoObject(base, c.Extensions)
}

func (c *intCanvas) UnmarshalJSON(data []byte) error {
	var w struct {
		Nodes []intNode `json:"nodes"`
		Edges []intEdge `json:"edges"`
	}
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	ext, err := extractExtensions(data, canvasKnownKeys)
	if err != nil {
		return err
	}
	if w.Nodes == nil {
		w.Nodes = []intNode{}
	}
	if w.Edges == nil {
		w.Edges = []intEdge{}
	}
	c.Nodes, c.Edges, c.Extensions = w.Nodes, w.Edges, ext
	return nil
}

func (c *intCanvas) ToJSONPretty() (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(c); err != nil {
		return "", fmt.Errorf("json codec error: %w", err)
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

func (c *intCanvas) Validate() error { return validate(c) }

func (c *intCanvas) StripExtensions() {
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
