package canvas

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// ColorError indicates an invalid JSON Canvas color specification.
type ColorError struct {
	Value string
}

func (e *ColorError) Error() string {
	return fmt.Sprintf(`invalid canvas color %q: expected preset "1".."6" or hex "#RGB"/"#RGBA"/"#RRGGBB"/"#RRGGBBAA"`, e.Value)
}

// NodeID uniquely identifies a node in a JSON Canvas document.
type NodeID string

// IsEmpty reports whether the node ID is empty.
func (id NodeID) IsEmpty() bool { return id == "" }

// String returns the string representation of the node ID.
func (id NodeID) String() string { return string(id) }

// EdgeID uniquely identifies an edge in a JSON Canvas document.
type EdgeID string

// IsEmpty reports whether the edge ID is empty.
func (id EdgeID) IsEmpty() bool { return id == "" }

// String returns the string representation of the edge ID.
func (id EdgeID) String() string { return string(id) }

// NodeBounds represents the integer pixel bounds mandated by JSON Canvas 1.0.
type NodeBounds struct {
	X      int64 `json:"x"`
	Y      int64 `json:"y"`
	Width  int64 `json:"width"`
	Height int64 `json:"height"`
}

// NewNodeBounds constructs integer pixel node bounds.
func NewNodeBounds(x, y, width, height int64) NodeBounds {
	return NodeBounds{X: x, Y: y, Width: width, Height: height}
}

// IsPositive reports whether width and height are strictly greater than zero.
func (b NodeBounds) IsPositive() bool {
	return b.Width > 0 && b.Height > 0
}

// ToRect converts integer node bounds into a floating-point Rect.
func (b NodeBounds) ToRect() Rect {
	return Rect{
		X:      float64(b.X),
		Y:      float64(b.Y),
		Width:  float64(b.Width),
		Height: float64(b.Height),
	}
}

// Rect represents a 2D axis-aligned rectangle in floating-point canvas coordinates.
type Rect struct {
	X      float64
	Y      float64
	Width  float64
	Height float64
}

// NewRect constructs a Rect.
func NewRect(x, y, width, height float64) Rect {
	return Rect{X: x, Y: y, Width: width, Height: height}
}

// Right returns X + Width.
func (r Rect) Right() float64 { return r.X + r.Width }

// Bottom returns Y + Height.
func (r Rect) Bottom() float64 { return r.Y + r.Height }

// Union returns the smallest Rect enclosing both r and other.
func (r Rect) Union(other Rect) Rect {
	minX := math.Min(r.X, other.X)
	minY := math.Min(r.Y, other.Y)
	maxX := math.Max(r.Right(), other.Right())
	maxY := math.Max(r.Bottom(), other.Bottom())
	return Rect{
		X:      minX,
		Y:      minY,
		Width:  maxX - minX,
		Height: maxY - minY,
	}
}

// Expand grows r outward by margin on all four sides.
func (r Rect) Expand(margin float64) Rect {
	return Rect{
		X:      r.X - margin,
		Y:      r.Y - margin,
		Width:  r.Width + margin*2,
		Height: r.Height + margin*2,
	}
}

// RGBA8 represents an 8-bit per channel sRGB color with straight alpha.
type RGBA8 struct {
	R uint8
	G uint8
	B uint8
	A uint8
}

// RGB constructs an opaque RGBA8 color.
func RGB(r, g, b uint8) RGBA8 {
	return RGBA8{R: r, G: g, B: b, A: 255}
}

// RGBA constructs an RGBA8 color with explicit alpha.
func RGBA(r, g, b, a uint8) RGBA8 {
	return RGBA8{R: r, G: g, B: b, A: a}
}

// RGBA8FromHexU32 constructs an opaque RGBA8 color from a 0xRRGGBB integer.
func RGBA8FromHexU32(rgb uint32) RGBA8 {
	return RGB(uint8((rgb>>16)&0xff), uint8((rgb>>8)&0xff), uint8(rgb&0xff))
}

// ToHexRGB formats the color as lowercase "#rrggbb".
func (c RGBA8) ToHexRGB() string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

// Opacity returns the normalized [0, 1] alpha value.
func (c RGBA8) Opacity() float64 {
	return float64(c.A) / 255.0
}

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

// AllPresetColors lists all 6 JSON Canvas preset colors in code order.
var AllPresetColors = [6]PresetColor{
	PresetRed,
	PresetOrange,
	PresetYellow,
	PresetGreen,
	PresetCyan,
	PresetPurple,
}

// Code returns the JSON Canvas 1.0 preset code ("1".."6").
func (p PresetColor) Code() string {
	switch p {
	case PresetRed:
		return "1"
	case PresetOrange:
		return "2"
	case PresetYellow:
		return "3"
	case PresetGreen:
		return "4"
	case PresetCyan:
		return "5"
	case PresetPurple:
		return "6"
	default:
		return ""
	}
}

// Index returns the zero-based index (0..5) into ThemePalette.Presets.
func (p PresetColor) Index() int {
	if p >= PresetRed && p <= PresetPurple {
		return int(p - 1)
	}
	return 0
}

// String returns the preset code string.
func (p PresetColor) String() string { return p.Code() }

// ParsePresetColor parses a JSON Canvas preset code ("1".."6").
func ParsePresetColor(code string) (PresetColor, bool) {
	switch code {
	case "1":
		return PresetRed, true
	case "2":
		return PresetOrange, true
	case "3":
		return PresetYellow, true
	case "4":
		return PresetGreen, true
	case "5":
		return PresetCyan, true
	case "6":
		return PresetPurple, true
	default:
		return 0, false
	}
}

// CanvasColor represents either a JSON Canvas preset ("1".."6") or a hex color string.
type CanvasColor struct {
	IsPreset bool
	Preset   PresetColor
	Hex      string
}

// PresetCanvasColor constructs a preset CanvasColor.
func PresetCanvasColor(p PresetColor) CanvasColor {
	return CanvasColor{IsPreset: true, Preset: p}
}

// HexCanvasColor validates and constructs a hex CanvasColor.
func HexCanvasColor(value string) (CanvasColor, error) {
	if _, ok := ParseHexRGBA(value); !ok {
		return CanvasColor{}, &ColorError{Value: value}
	}
	return CanvasColor{IsPreset: false, Hex: value}, nil
}

// ParseCanvasColor parses either a preset code ("1".."6") or hex color string.
func ParseCanvasColor(s string) (CanvasColor, error) {
	if p, ok := ParsePresetColor(s); ok {
		return PresetCanvasColor(p), nil
	}
	if _, ok := ParseHexRGBA(s); ok {
		return CanvasColor{IsPreset: false, Hex: s}, nil
	}
	return CanvasColor{}, &ColorError{Value: s}
}

// IsValid reports whether the color is a valid preset or valid hex string.
func (c CanvasColor) IsValid() bool {
	if c.IsPreset {
		return c.Preset >= PresetRed && c.Preset <= PresetPurple
	}
	_, ok := ParseHexRGBA(c.Hex)
	return ok
}

// String returns the JSON Canvas string representation.
func (c CanvasColor) String() string {
	if c.IsPreset {
		return c.Preset.Code()
	}
	return c.Hex
}

// ToHexRGBA returns the parsed RGBA8 if c is a hex color.
func (c CanvasColor) ToHexRGBA() (RGBA8, bool) {
	if c.IsPreset {
		return RGBA8{}, false
	}
	return ParseHexRGBA(c.Hex)
}

// MarshalJSON encodes CanvasColor as a JSON string.
func (c CanvasColor) MarshalJSON() ([]byte, error) {
	return json.Marshal(c.String())
}

// UnmarshalJSON decodes a JSON string into CanvasColor.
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
	if !ok {
		return RGBA8{}, false
	}
	n := len(hexStr)
	if n != 3 && n != 4 && n != 6 && n != 8 {
		return RGBA8{}, false
	}
	nibbles := make([]uint8, n)
	for i := 0; i < n; i++ {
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
	switch n {
	case 3:
		return RGB(nibbles[0]*17, nibbles[1]*17, nibbles[2]*17), true
	case 4:
		return RGBA(nibbles[0]*17, nibbles[1]*17, nibbles[2]*17, nibbles[3]*17), true
	case 6:
		return RGB((nibbles[0]<<4)|nibbles[1], (nibbles[2]<<4)|nibbles[3], (nibbles[4]<<4)|nibbles[5]), true
	case 8:
		return RGBA((nibbles[0]<<4)|nibbles[1], (nibbles[2]<<4)|nibbles[3], (nibbles[4]<<4)|nibbles[5], (nibbles[6]<<4)|nibbles[7]), true
	default:
		return RGBA8{}, false
	}
}

// Side indicates an edge connection side on a node rectangle.
type Side string

const (
	SideTop    Side = "top"
	SideRight  Side = "right"
	SideBottom Side = "bottom"
	SideLeft   Side = "left"
)

// Opposite returns the side directly opposite s.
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

// Clockwise returns the next side clockwise from s.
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

// IsValid reports whether s is a valid JSON Canvas side.
func (s Side) IsValid() bool {
	return s == SideTop || s == SideRight || s == SideBottom || s == SideLeft
}

// UnmarshalJSON validates Side values during decoding.
func (s *Side) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	v := Side(raw)
	if !v.IsValid() {
		return fmt.Errorf("invalid canvas side %q", raw)
	}
	*s = v
	return nil
}

// End indicates the arrowhead shape at an edge endpoint.
type End string

const (
	EndNone  End = "none"
	EndArrow End = "arrow"
)

// IsValid reports whether e is a valid JSON Canvas edge end.
func (e End) IsValid() bool {
	return e == EndNone || e == EndArrow
}

// UnmarshalJSON validates End values during decoding.
func (e *End) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	v := End(raw)
	if !v.IsValid() {
		return fmt.Errorf("invalid canvas end %q", raw)
	}
	*e = v
	return nil
}

// BackgroundStyle specifies how a group's background image is rendered.
type BackgroundStyle string

const (
	BackgroundCover  BackgroundStyle = "cover"
	BackgroundRatio  BackgroundStyle = "ratio"
	BackgroundRepeat BackgroundStyle = "repeat"
)

// IsValid reports whether b is a valid JSON Canvas backgroundStyle.
func (b BackgroundStyle) IsValid() bool {
	return b == BackgroundCover || b == BackgroundRatio || b == BackgroundRepeat
}

// UnmarshalJSON validates BackgroundStyle values during decoding.
func (b *BackgroundStyle) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	v := BackgroundStyle(raw)
	if !v.IsValid() {
		return fmt.Errorf("invalid canvas backgroundStyle %q", raw)
	}
	*b = v
	return nil
}

// NodeType discriminates the four JSON Canvas 1.0 node variants.
type NodeType string

const (
	NodeTypeText  NodeType = "text"
	NodeTypeFile  NodeType = "file"
	NodeTypeLink  NodeType = "link"
	NodeTypeGroup NodeType = "group"
)

// TextNode represents a Markdown text card node.
type TextNode struct {
	ID         NodeID          `json:"id"`
	X          int64           `json:"x"`
	Y          int64           `json:"y"`
	Width      int64           `json:"width"`
	Height     int64           `json:"height"`
	Color      *CanvasColor    `json:"color,omitempty"`
	Text       string          `json:"text"`
	Extensions ExtensionFields `json:"-"`
}

// FileNode represents a file reference node.
type FileNode struct {
	ID         NodeID          `json:"id"`
	X          int64           `json:"x"`
	Y          int64           `json:"y"`
	Width      int64           `json:"width"`
	Height     int64           `json:"height"`
	Color      *CanvasColor    `json:"color,omitempty"`
	File       string          `json:"file"`
	Subpath    *string         `json:"subpath,omitempty"`
	Extensions ExtensionFields `json:"-"`
}

// LinkNode represents a URL link card node.
type LinkNode struct {
	ID         NodeID          `json:"id"`
	X          int64           `json:"x"`
	Y          int64           `json:"y"`
	Width      int64           `json:"width"`
	Height     int64           `json:"height"`
	Color      *CanvasColor    `json:"color,omitempty"`
	URL        string          `json:"url"`
	Extensions ExtensionFields `json:"-"`
}

// GroupNode represents a visual container group node.
type GroupNode struct {
	ID              NodeID           `json:"id"`
	X               int64            `json:"x"`
	Y               int64            `json:"y"`
	Width           int64            `json:"width"`
	Height          int64            `json:"height"`
	Color           *CanvasColor     `json:"color,omitempty"`
	Label           *string          `json:"label,omitempty"`
	Background      *string          `json:"background,omitempty"`
	BackgroundStyle *BackgroundStyle `json:"backgroundStyle,omitempty"`
	Extensions      ExtensionFields  `json:"-"`
}

// Node is the discriminated union of all JSON Canvas 1.0 node types.
type Node struct {
	Type  NodeType
	Text  *TextNode
	File  *FileNode
	Link  *LinkNode
	Group *GroupNode
}

// NewTextNode constructs a text node.
func NewTextNode(id NodeID, bounds NodeBounds, text string) Node {
	return Node{
		Type: NodeTypeText,
		Text: &TextNode{
			ID:     id,
			X:      bounds.X,
			Y:      bounds.Y,
			Width:  bounds.Width,
			Height: bounds.Height,
			Text:   text,
		},
	}
}

// NewFileNode constructs a file node.
func NewFileNode(id NodeID, bounds NodeBounds, file string) Node {
	return Node{
		Type: NodeTypeFile,
		File: &FileNode{
			ID:     id,
			X:      bounds.X,
			Y:      bounds.Y,
			Width:  bounds.Width,
			Height: bounds.Height,
			File:   file,
		},
	}
}

// NewLinkNode constructs a link node.
func NewLinkNode(id NodeID, bounds NodeBounds, url string) Node {
	return Node{
		Type: NodeTypeLink,
		Link: &LinkNode{
			ID:     id,
			X:      bounds.X,
			Y:      bounds.Y,
			Width:  bounds.Width,
			Height: bounds.Height,
			URL:    url,
		},
	}
}

// NewGroupNode constructs a group node.
func NewGroupNode(id NodeID, bounds NodeBounds, label *string) Node {
	return Node{
		Type: NodeTypeGroup,
		Group: &GroupNode{
			ID:     id,
			X:      bounds.X,
			Y:      bounds.Y,
			Width:  bounds.Width,
			Height: bounds.Height,
			Label:  label,
		},
	}
}

// WithColor returns a copy of n with its color set.
func (n Node) WithColor(color CanvasColor) Node {
	n.SetColor(&color)
	return n
}

// ID returns the node's identifier.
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
