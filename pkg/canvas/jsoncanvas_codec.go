package canvas

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

func (n *Node) ID() NodeID {
	switch n.Type {
	case NodeTypeText:
		if n.Text != nil {
			return n.Text.ID
		}
	case NodeTypeFile:
		if n.File != nil {
			return n.File.ID
		}
	case NodeTypeLink:
		if n.Link != nil {
			return n.Link.ID
		}
	case NodeTypeGroup:
		if n.Group != nil {
			return n.Group.ID
		}
	}
	return ""
}

// X returns the node's X coordinate.
func (n *Node) X() int64 {
	switch n.Type {
	case NodeTypeText:
		if n.Text != nil {
			return n.Text.X
		}
	case NodeTypeFile:
		if n.File != nil {
			return n.File.X
		}
	case NodeTypeLink:
		if n.Link != nil {
			return n.Link.X
		}
	case NodeTypeGroup:
		if n.Group != nil {
			return n.Group.X
		}
	}
	return 0
}

// Y returns the node's Y coordinate.
func (n *Node) Y() int64 {
	switch n.Type {
	case NodeTypeText:
		if n.Text != nil {
			return n.Text.Y
		}
	case NodeTypeFile:
		if n.File != nil {
			return n.File.Y
		}
	case NodeTypeLink:
		if n.Link != nil {
			return n.Link.Y
		}
	case NodeTypeGroup:
		if n.Group != nil {
			return n.Group.Y
		}
	}
	return 0
}

// Width returns the node's width.
func (n *Node) Width() int64 {
	switch n.Type {
	case NodeTypeText:
		if n.Text != nil {
			return n.Text.Width
		}
	case NodeTypeFile:
		if n.File != nil {
			return n.File.Width
		}
	case NodeTypeLink:
		if n.Link != nil {
			return n.Link.Width
		}
	case NodeTypeGroup:
		if n.Group != nil {
			return n.Group.Width
		}
	}
	return 0
}

// Height returns the node's height.
func (n *Node) Height() int64 {
	switch n.Type {
	case NodeTypeText:
		if n.Text != nil {
			return n.Text.Height
		}
	case NodeTypeFile:
		if n.File != nil {
			return n.File.Height
		}
	case NodeTypeLink:
		if n.Link != nil {
			return n.Link.Height
		}
	case NodeTypeGroup:
		if n.Group != nil {
			return n.Group.Height
		}
	}
	return 0
}

// Bounds returns the node's integer bounds.
func (n *Node) Bounds() NodeBounds {
	return NodeBounds{X: n.X(), Y: n.Y(), Width: n.Width(), Height: n.Height()}
}

// Rect returns the node's floating-point bounding Rect.
func (n *Node) Rect() Rect {
	return n.Bounds().ToRect()
}

// Color returns the optional node color.
func (n *Node) Color() *CanvasColor {
	switch n.Type {
	case NodeTypeText:
		if n.Text != nil {
			return n.Text.Color
		}
	case NodeTypeFile:
		if n.File != nil {
			return n.File.Color
		}
	case NodeTypeLink:
		if n.Link != nil {
			return n.Link.Color
		}
	case NodeTypeGroup:
		if n.Group != nil {
			return n.Group.Color
		}
	}
	return nil
}

// SetColor updates the optional node color.
func (n *Node) SetColor(color *CanvasColor) {
	var c *CanvasColor
	if color != nil {
		cp := *color
		c = &cp
	}
	switch n.Type {
	case NodeTypeText:
		if n.Text != nil {
			n.Text.Color = c
		}
	case NodeTypeFile:
		if n.File != nil {
			n.File.Color = c
		}
	case NodeTypeLink:
		if n.Link != nil {
			n.Link.Color = c
		}
	case NodeTypeGroup:
		if n.Group != nil {
			n.Group.Color = c
		}
	}
}

// Extensions returns a pointer to the node's ExtensionFields.
func (n *Node) Extensions() *ExtensionFields {
	switch n.Type {
	case NodeTypeText:
		if n.Text != nil {
			return &n.Text.Extensions
		}
	case NodeTypeFile:
		if n.File != nil {
			return &n.File.Extensions
		}
	case NodeTypeLink:
		if n.Link != nil {
			return &n.Link.Extensions
		}
	case NodeTypeGroup:
		if n.Group != nil {
			return &n.Group.Extensions
		}
	}
	return nil
}

// AsText returns the underlying TextNode if n is a text node.
func (n *Node) AsText() *TextNode {
	if n.Type == NodeTypeText {
		return n.Text
	}
	return nil
}

// AsFile returns the underlying FileNode if n is a file node.
func (n *Node) AsFile() *FileNode {
	if n.Type == NodeTypeFile {
		return n.File
	}
	return nil
}

// AsLink returns the underlying LinkNode if n is a link node.
func (n *Node) AsLink() *LinkNode {
	if n.Type == NodeTypeLink {
		return n.Link
	}
	return nil
}

// AsGroup returns the underlying GroupNode if n is a group node.
func (n *Node) AsGroup() *GroupNode {
	if n.Type == NodeTypeGroup {
		return n.Group
	}
	return nil
}

var (
	textNodeKnownKeys = map[string]struct{}{
		"type": {}, "id": {}, "x": {}, "y": {}, "width": {}, "height": {}, "color": {}, "text": {},
	}
	fileNodeKnownKeys = map[string]struct{}{
		"type": {}, "id": {}, "x": {}, "y": {}, "width": {}, "height": {}, "color": {}, "file": {}, "subpath": {},
	}
	linkNodeKnownKeys = map[string]struct{}{
		"type": {}, "id": {}, "x": {}, "y": {}, "width": {}, "height": {}, "color": {}, "url": {},
	}
	groupNodeKnownKeys = map[string]struct{}{
		"type": {}, "id": {}, "x": {}, "y": {}, "width": {}, "height": {}, "color": {}, "label": {}, "background": {}, "backgroundStyle": {},
	}
	edgeKnownKeys = map[string]struct{}{
		"id": {}, "fromNode": {}, "fromSide": {}, "fromEnd": {}, "toNode": {}, "toSide": {}, "toEnd": {}, "color": {}, "label": {},
	}
	canvasKnownKeys = map[string]struct{}{
		"nodes": {}, "edges": {},
	}
)

// MarshalJSON serializes Node with `"type"` tag and flattened extension fields.
func (n Node) MarshalJSON() ([]byte, error) {
	switch n.Type {
	case NodeTypeText:
		if n.Text == nil {
			return nil, fmt.Errorf("nil TextNode payload")
		}
		type wire struct {
			Type   NodeType     `json:"type"`
			ID     NodeID       `json:"id"`
			X      int64        `json:"x"`
			Y      int64        `json:"y"`
			Width  int64        `json:"width"`
			Height int64        `json:"height"`
			Color  *CanvasColor `json:"color,omitempty"`
			Text   string       `json:"text"`
		}
		base, err := json.Marshal(wire{
			Type: NodeTypeText, ID: n.Text.ID, X: n.Text.X, Y: n.Text.Y,
			Width: n.Text.Width, Height: n.Text.Height, Color: n.Text.Color, Text: n.Text.Text,
		})
		if err != nil {
			return nil, err
		}
		return mergeExtensionsIntoObject(base, n.Text.Extensions)
	case NodeTypeFile:
		if n.File == nil {
			return nil, fmt.Errorf("nil FileNode payload")
		}
		type wire struct {
			Type    NodeType     `json:"type"`
			ID      NodeID       `json:"id"`
			X       int64        `json:"x"`
			Y       int64        `json:"y"`
			Width   int64        `json:"width"`
			Height  int64        `json:"height"`
			Color   *CanvasColor `json:"color,omitempty"`
			File    string       `json:"file"`
			Subpath *string      `json:"subpath,omitempty"`
		}
		base, err := json.Marshal(wire{
			Type: NodeTypeFile, ID: n.File.ID, X: n.File.X, Y: n.File.Y,
			Width: n.File.Width, Height: n.File.Height, Color: n.File.Color,
			File: n.File.File, Subpath: n.File.Subpath,
		})
		if err != nil {
			return nil, err
		}
		return mergeExtensionsIntoObject(base, n.File.Extensions)
	case NodeTypeLink:
		if n.Link == nil {
			return nil, fmt.Errorf("nil LinkNode payload")
		}
		type wire struct {
			Type   NodeType     `json:"type"`
			ID     NodeID       `json:"id"`
			X      int64        `json:"x"`
			Y      int64        `json:"y"`
			Width  int64        `json:"width"`
			Height int64        `json:"height"`
			Color  *CanvasColor `json:"color,omitempty"`
			URL    string       `json:"url"`
		}
		base, err := json.Marshal(wire{
			Type: NodeTypeLink, ID: n.Link.ID, X: n.Link.X, Y: n.Link.Y,
			Width: n.Link.Width, Height: n.Link.Height, Color: n.Link.Color, URL: n.Link.URL,
		})
		if err != nil {
			return nil, err
		}
		return mergeExtensionsIntoObject(base, n.Link.Extensions)
	case NodeTypeGroup:
		if n.Group == nil {
			return nil, fmt.Errorf("nil GroupNode payload")
		}
		type wire struct {
			Type            NodeType         `json:"type"`
			ID              NodeID           `json:"id"`
			X               int64            `json:"x"`
			Y               int64            `json:"y"`
			Width           int64            `json:"width"`
			Height          int64            `json:"height"`
			Color           *CanvasColor     `json:"color,omitempty"`
			Label           *string          `json:"label,omitempty"`
			Background      *string          `json:"background,omitempty"`
			BackgroundStyle *BackgroundStyle `json:"backgroundStyle,omitempty"`
		}
		base, err := json.Marshal(wire{
			Type: NodeTypeGroup, ID: n.Group.ID, X: n.Group.X, Y: n.Group.Y,
			Width: n.Group.Width, Height: n.Group.Height, Color: n.Group.Color,
			Label: n.Group.Label, Background: n.Group.Background, BackgroundStyle: n.Group.BackgroundStyle,
		})
		if err != nil {
			return nil, err
		}
		return mergeExtensionsIntoObject(base, n.Group.Extensions)
	default:
		return nil, fmt.Errorf("unknown node type %q", n.Type)
	}
}

// UnmarshalJSON decodes a JSON Canvas node by inspecting `"type"` and capturing extension fields.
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
		var v TextNode
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		ext, err := extractExtensions(data, textNodeKnownKeys)
		if err != nil {
			return err
		}
		v.Extensions = ext
		n.Text = &v
	case NodeTypeFile:
		var v FileNode
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		ext, err := extractExtensions(data, fileNodeKnownKeys)
		if err != nil {
			return err
		}
		v.Extensions = ext
		n.File = &v
	case NodeTypeLink:
		var v LinkNode
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		ext, err := extractExtensions(data, linkNodeKnownKeys)
		if err != nil {
			return err
		}
		v.Extensions = ext
		n.Link = &v
	case NodeTypeGroup:
		var v GroupNode
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		ext, err := extractExtensions(data, groupNodeKnownKeys)
		if err != nil {
			return err
		}
		v.Extensions = ext
		n.Group = &v
	default:
		return fmt.Errorf("unknown canvas node type %q", header.Type)
	}
	return nil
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

// NewEdge constructs a minimal Edge between fromNode and toNode.
func NewEdge(id EdgeID, fromNode, toNode NodeID) Edge {
	return Edge{ID: id, FromNode: fromNode, ToNode: toNode}
}

// WithSides returns a copy of e with fromSide and toSide set.
func (e Edge) WithSides(fromSide, toSide *Side) Edge {
	e.FromSide = fromSide
	e.ToSide = toSide
	return e
}

// WithEnds returns a copy of e with fromEnd and toEnd set.
func (e Edge) WithEnds(fromEnd, toEnd *End) Edge {
	e.FromEnd = fromEnd
	e.ToEnd = toEnd
	return e
}

// WithColor returns a copy of e with its color set.
func (e Edge) WithColor(color CanvasColor) Edge {
	e.Color = &color
	return e
}

// WithLabel returns a copy of e with its label set.
func (e Edge) WithLabel(label string) Edge {
	e.Label = &label
	return e
}

// EffectiveFromEnd returns JSON Canvas 1.0 default for fromEnd (none).
func (e *Edge) EffectiveFromEnd() End {
	if e.FromEnd != nil {
		return *e.FromEnd
	}
	return EndNone
}

// EffectiveToEnd returns JSON Canvas 1.0 default for toEnd (arrow).
func (e *Edge) EffectiveToEnd() End {
	if e.ToEnd != nil {
		return *e.ToEnd
	}
	return EndArrow
}

// MarshalJSON encodes Edge with flattened extension fields.
func (e Edge) MarshalJSON() ([]byte, error) {
	type alias Edge
	base, err := json.Marshal(alias(e))
	if err != nil {
		return nil, err
	}
	return mergeExtensionsIntoObject(base, e.Extensions)
}

// UnmarshalJSON decodes Edge and preserves unknown extension fields.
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

// NewCanvas constructs an empty Canvas.
func NewCanvas() *Canvas {
	return &Canvas{
		Nodes: []Node{},
		Edges: []Edge{},
	}
}

// ParseCanvas decodes a JSON Canvas 1.0 document and validates all specification invariants.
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

// ParseCanvasUnchecked decodes a JSON Canvas document without running semantic validation.
func ParseCanvasUnchecked(input []byte) (*Canvas, error) {
	var c Canvas
	if err := json.Unmarshal(input, &c); err != nil {
		return nil, fmt.Errorf("json codec error: %w", err)
	}
	return &c, nil
}

// MarshalJSON serializes Canvas with flattened top-level extension fields.
func (c Canvas) MarshalJSON() ([]byte, error) {
	nodes := c.Nodes
	if nodes == nil {
		nodes = []Node{}
	}
	edges := c.Edges
	if edges == nil {
		edges = []Edge{}
	}
	type wire struct {
		Nodes []Node `json:"nodes"`
		Edges []Edge `json:"edges"`
	}
	base, err := json.Marshal(wire{Nodes: nodes, Edges: edges})
	if err != nil {
		return nil, err
	}
	return mergeExtensionsIntoObject(base, c.Extensions)
}

// UnmarshalJSON decodes Canvas and preserves unknown top-level extension fields.
func (c *Canvas) UnmarshalJSON(data []byte) error {
	type wire struct {
		Nodes []Node `json:"nodes"`
		Edges []Edge `json:"edges"`
	}
	var w wire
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
	c.Nodes = w.Nodes
	c.Edges = w.Edges
	c.Extensions = ext
	return nil
}

// ToJSON encodes the canvas to compact JSON.
func (c *Canvas) ToJSON() (string, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("json codec error: %w", err)
	}
	return string(b), nil
}

// ToJSONPretty encodes the canvas to indented JSON.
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

// Validate checks all JSON Canvas 1.0 semantic invariants.
func (c *Canvas) Validate() error {
	return Validate(c)
}

// StripExtensions removes all extension fields from the canvas, nodes, and edges.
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

// Node finds the first node with matching id.
func (c *Canvas) Node(id NodeID) *Node {
	for i := range c.Nodes {
		if c.Nodes[i].ID() == id {
			return &c.Nodes[i]
		}
	}
	return nil
}

// ContentBounds returns the bounding Rect enclosing all nodes, or (Rect{}, false) if empty.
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
