package whiteboard

import (
	"encoding/json"
	"math"
	"sort"
	"strings"
)

// CanvasSchemaVersion is the current canonical schema version persisted in
// whiteboard structure/board.json files.
const CanvasSchemaVersion int64 = 1

// ElementID uniquely identifies an element on a board.
type ElementID string

// String returns the raw element identifier.
func (id ElementID) String() string { return string(id) }

// Point2 is a 2D Cartesian point in world or screen space.
type Point2 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Pt2 is an alias for Point2.
type Pt2 = Point2

// ZeroPoint is the origin (0, 0).
var ZeroPoint = Point2{}

// NewPoint2 constructs a Point2.
func NewPoint2(x, y float64) Point2 { return Point2{X: x, Y: y} }

// Distance returns the Euclidean distance to other.
func (p Point2) Distance(other Point2) float64 {
	return math.Sqrt(p.DistanceSq(other))
}

// DistanceSq returns the squared Euclidean distance to other.
func (p Point2) DistanceSq(other Point2) float64 {
	dx := p.X - other.X
	dy := p.Y - other.Y
	return dx*dx + dy*dy
}

// Offset translates p by delta.
func (p Point2) Offset(delta Vec2) Point2 {
	return Point2{X: p.X + delta.X, Y: p.Y + delta.Y}
}

// Sub returns the displacement vector p - rhs.
func (p Point2) Sub(rhs Point2) Vec2 {
	return Vec2{X: p.X - rhs.X, Y: p.Y - rhs.Y}
}

// Vec2 is a 2D displacement vector.
type Vec2 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// ZeroVec is the zero vector (0, 0).
var ZeroVec = Vec2{}

// NewVec2 constructs a Vec2.
func NewVec2(x, y float64) Vec2 { return Vec2{X: x, Y: y} }

// Length returns the Euclidean length of v.
func (v Vec2) Length() float64 { return math.Sqrt(v.X*v.X + v.Y*v.Y) }

// Normalized returns the unit vector along v and true, or zero and false if degenerate.
func (v Vec2) Normalized() (Vec2, bool) {
	l := v.Length()
	if l <= 1e-9 {
		return Vec2{}, false
	}
	return Vec2{X: v.X / l, Y: v.Y / l}, true
}

// Scale multiplies v by factor.
func (v Vec2) Scale(factor float64) Vec2 {
	return Vec2{X: v.X * factor, Y: v.Y * factor}
}

// Perp returns the 90-degree counter-clockwise perpendicular vector (-y, x).
func (v Vec2) Perp() Vec2 {
	return Vec2{X: -v.Y, Y: v.X}
}

// Neg returns the negated vector (-x, -y).
func (v Vec2) Neg() Vec2 {
	return Vec2{X: -v.X, Y: -v.Y}
}

// Rect2 is an axis-aligned 2D rectangle with float64 coordinates.
type Rect2 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// ZeroRect is the empty rectangle at origin.
var ZeroRect = Rect2{}

// NewRect2 constructs a Rect2.
func NewRect2(x, y, w, h float64) Rect2 { return Rect2{X: x, Y: y, W: w, H: h} }

// Rect2FromCorners builds the smallest Rect2 containing a and b.
func Rect2FromCorners(a, b Point2) Rect2 {
	minX := math.Min(a.X, b.X)
	minY := math.Min(a.Y, b.Y)
	maxX := math.Max(a.X, b.X)
	maxY := math.Max(a.Y, b.Y)
	return Rect2{X: minX, Y: minY, W: maxX - minX, H: maxY - minY}
}

// Right returns X + W.
func (r Rect2) Right() float64 { return r.X + r.W }

// Bottom returns Y + H.
func (r Rect2) Bottom() float64 { return r.Y + r.H }

// Center returns the midpoint of r.
func (r Rect2) Center() Point2 { return Point2{X: r.X + r.W*0.5, Y: r.Y + r.H*0.5} }

// Expand inflates r by margin on all sides (clamping W/H to >= 0).
func (r Rect2) Expand(margin float64) Rect2 {
	return Rect2{
		X: r.X - margin,
		Y: r.Y - margin,
		W: math.Max(r.W+margin*2.0, 0.0),
		H: math.Max(r.H+margin*2.0, 0.0),
	}
}

// Union returns the smallest Rect2 containing both r and other.
func (r Rect2) Union(other Rect2) Rect2 {
	x := math.Min(r.X, other.X)
	y := math.Min(r.Y, other.Y)
	right := math.Max(r.Right(), other.Right())
	bottom := math.Max(r.Bottom(), other.Bottom())
	return Rect2{X: x, Y: y, W: math.Max(right-x, 0.0), H: math.Max(bottom-y, 0.0)}
}

// ContainsPoint reports whether pt lies inside or on the boundary of r.
func (r Rect2) ContainsPoint(pt Point2) bool {
	return pt.X >= r.X && pt.X <= r.Right() && pt.Y >= r.Y && pt.Y <= r.Bottom()
}

// ContainsRect reports whether other lies completely inside r.
func (r Rect2) ContainsRect(other Rect2) bool {
	return other.X >= r.X && other.Y >= r.Y && other.Right() <= r.Right() && other.Bottom() <= r.Bottom()
}

// Intersects reports whether r and other overlap (inclusive of edges).
func (r Rect2) Intersects(other Rect2) bool {
	return r.X <= other.Right() && r.Right() >= other.X && r.Y <= other.Bottom() && r.Bottom() >= other.Y
}

// IntersectsWithMargin reports whether r and other overlap when expanded by margin.
func (r Rect2) IntersectsWithMargin(other Rect2, margin float64) bool {
	return r.X < other.Right()+margin && r.Right()+margin > other.X && r.Y < other.Bottom()+margin && r.Bottom()+margin > other.Y
}

// ScreenRect is an axis-aligned rectangle in float32 canvas view points.
type ScreenRect struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
	W float32 `json:"w"`
	H float32 `json:"h"`
}

// NewScreenRect constructs a ScreenRect.
func NewScreenRect(x, y, w, h float32) ScreenRect { return ScreenRect{X: x, Y: y, W: w, H: h} }

// Right returns X + W.
func (r ScreenRect) Right() float32 { return r.X + r.W }

// Bottom returns Y + H.
func (r ScreenRect) Bottom() float32 { return r.Y + r.H }

// Intersects reports strict overlap between two screen rectangles.
func (r ScreenRect) Intersects(other ScreenRect) bool {
	return r.X < other.Right() && other.X < r.Right() && r.Y < other.Bottom() && other.Y < r.Bottom()
}

// Minus appends the disjoint parts of r outside cut (at most 4 rectangles).
func (r ScreenRect) Minus(cut ScreenRect, out *[]ScreenRect) {
	if !r.Intersects(cut) {
		*out = append(*out, r)
		return
	}
	top := r.Y
	if cut.Y > top {
		top = cut.Y
	}
	bottom := r.Bottom()
	if cut.Bottom() < bottom {
		bottom = cut.Bottom()
	}
	if cut.Y > r.Y {
		*out = append(*out, ScreenRect{X: r.X, Y: r.Y, W: r.W, H: cut.Y - r.Y})
	}
	if cut.Bottom() < r.Bottom() {
		*out = append(*out, ScreenRect{X: r.X, Y: cut.Bottom(), W: r.W, H: r.Bottom() - cut.Bottom()})
	}
	if cut.X > r.X {
		*out = append(*out, ScreenRect{X: r.X, Y: top, W: cut.X - r.X, H: bottom - top})
	}
	if cut.Right() < r.Right() {
		*out = append(*out, ScreenRect{X: cut.Right(), Y: top, W: r.Right() - cut.Right(), H: bottom - top})
	}
}

// RotatePoint rotates pt around origin by angleDeg degrees clockwise.
func RotatePoint(pt, origin Point2, angleDeg float64) Point2 {
	if math.Abs(angleDeg) <= 1e-6 {
		return pt
	}
	rad := angleDeg * math.Pi / 180.0
	sin, cos := math.Sincos(rad)
	dx := pt.X - origin.X
	dy := pt.Y - origin.Y
	return Point2{
		X: origin.X + dx*cos - dy*sin,
		Y: origin.Y + dx*sin + dy*cos,
	}
}

// UnrotatePoint rotates pt around origin by -angleDeg degrees.
func UnrotatePoint(pt, origin Point2, angleDeg float64) Point2 {
	return RotatePoint(pt, origin, -angleDeg)
}

// RotatedBBox computes the axis-aligned bounding box of rect rotated around its center.
func RotatedBBox(rect Rect2, angleDeg float64) Rect2 {
	if math.Abs(angleDeg) <= 1e-6 {
		return rect
	}
	center := rect.Center()
	corners := [4]Point2{
		RotatePoint(Point2{X: rect.X, Y: rect.Y}, center, angleDeg),
		RotatePoint(Point2{X: rect.Right(), Y: rect.Y}, center, angleDeg),
		RotatePoint(Point2{X: rect.Right(), Y: rect.Bottom()}, center, angleDeg),
		RotatePoint(Point2{X: rect.X, Y: rect.Bottom()}, center, angleDeg),
	}
	minX := math.Inf(1)
	minY := math.Inf(1)
	maxX := math.Inf(-1)
	maxY := math.Inf(-1)
	for _, c := range corners {
		if c.X < minX {
			minX = c.X
		}
		if c.Y < minY {
			minY = c.Y
		}
		if c.X > maxX {
			maxX = c.X
		}
		if c.Y > maxY {
			maxY = c.Y
		}
	}
	return Rect2{X: minX, Y: minY, W: maxX - minX, H: maxY - minY}
}

// ExtraFields preserves unrecognized wire fields across codec round-trips.
type ExtraFields map[string]json.RawMessage

// Clone returns a deep copy of ExtraFields.
func (e ExtraFields) Clone() ExtraFields {
	if len(e) == 0 {
		return nil
	}
	out := make(ExtraFields, len(e))
	for k, v := range e {
		cp := make(json.RawMessage, len(v))
		copy(cp, v)
		out[k] = cp
	}
	return out
}

// GridStyle controls the background grid rendering mode.
type GridStyle string

const (
	GridArchitectural GridStyle = "architectural"
	GridDots          GridStyle = "dots"
	GridNone          GridStyle = "none"
)

// BoardMeta holds board-level display metadata.
type BoardMeta struct {
	Title      string    `json:"title"`
	Grid       GridStyle `json:"grid"`
	Background *string   `json:"background,omitempty"`
}

// Clone returns a deep copy of BoardMeta.
func (m BoardMeta) Clone() BoardMeta {
	out := m
	if m.Background != nil {
		s := *m.Background
		out.Background = &s
	}
	return out
}

// Equal reports whether m and other have identical values.
func (m BoardMeta) Equal(other BoardMeta) bool {
	if m.Title != other.Title || m.Grid != other.Grid {
		return false
	}
	return strPtrEqual(m.Background, other.Background)
}

// TextVariant classifies text element styles.
type TextVariant string

const (
	TextTitle    TextVariant = "title"
	TextSubtitle TextVariant = "subtitle"
	TextCallout  TextVariant = "callout"
	TextBody     TextVariant = "body"
)

// TextAlign controls horizontal text alignment.
type TextAlign string

const (
	TextAlignLeft   TextAlign = "left"
	TextAlignCenter TextAlign = "center"
	TextAlignRight  TextAlign = "right"
)

// ShapeKind identifies geometric shape variants.
type ShapeKind string

const (
	ShapeCard     ShapeKind = "card"
	ShapeSticky   ShapeKind = "sticky"
	ShapeRect     ShapeKind = "rect"
	ShapeRounded  ShapeKind = "rounded"
	ShapeDiamond  ShapeKind = "diamond"
	ShapeEllipse  ShapeKind = "ellipse"
	ShapePill     ShapeKind = "pill"
	ShapeTriangle ShapeKind = "triangle"
	ShapeCylinder ShapeKind = "cylinder"
)

// StrokeStyle controls solid/dashed/dotted stroke rendering.
type StrokeStyle string

const (
	StrokeSolid  StrokeStyle = "solid"
	StrokeDashed StrokeStyle = "dashed"
	StrokeDotted StrokeStyle = "dotted"
)

// AnchorSide identifies the four cardinal anchor ports on an element.
type AnchorSide string

const (
	AnchorN AnchorSide = "n"
	AnchorE AnchorSide = "e"
	AnchorS AnchorSide = "s"
	AnchorW AnchorSide = "w"
)

// AllAnchorSides lists the four cardinal anchor sides in canonical order.
var AllAnchorSides = [4]AnchorSide{AnchorN, AnchorE, AnchorS, AnchorW}

// ParseAnchorSide parses wire anchor names (n/top, e/right, s/bottom, w/left).
func ParseAnchorSide(raw string) (AnchorSide, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "n", "top":
		return AnchorN, true
	case "e", "right":
		return AnchorE, true
	case "s", "bottom":
		return AnchorS, true
	case "w", "left":
		return AnchorW, true
	default:
		return "", false
	}
}

// Normal returns the outward unit normal vector for side.
func (s AnchorSide) Normal() Vec2 {
	switch s {
	case AnchorN:
		return Vec2{X: 0, Y: -1}
	case AnchorE:
		return Vec2{X: 1, Y: 0}
	case AnchorS:
		return Vec2{X: 0, Y: 1}
	case AnchorW:
		return Vec2{X: -1, Y: 0}
	default:
		return Vec2{X: 1, Y: 0}
	}
}

// AnchorPoint returns the anchor point on rect for side.
func AnchorPoint(rect Rect2, side AnchorSide) Point2 {
	switch side {
	case AnchorN:
		return Point2{X: rect.X + rect.W*0.5, Y: rect.Y}
	case AnchorE:
		return Point2{X: rect.X + rect.W, Y: rect.Y + rect.H*0.5}
	case AnchorS:
		return Point2{X: rect.X + rect.W*0.5, Y: rect.Y + rect.H}
	case AnchorW:
		return Point2{X: rect.X, Y: rect.Y + rect.H*0.5}
	default:
		return Point2{X: rect.X + rect.W, Y: rect.Y + rect.H*0.5}
	}
}

// WbFill represents either a semantic palette preset or a custom hex color string.
type WbFill string

const (
	FillDefault  WbFill = "default"
	FillSun      WbFill = "sun"
	FillPeach    WbFill = "peach"
	FillLeaf     WbFill = "leaf"
	FillWater    WbFill = "water"
	FillLavender WbFill = "lavender"
	FillBerry    WbFill = "berry"
	FillSide     WbFill = "side"
)

// PresetFills lists all 8 built-in semantic fill presets.
var PresetFills = [8]WbFill{
	FillDefault,
	FillSun,
	FillPeach,
	FillLeaf,
	FillWater,
	FillLavender,
	FillBerry,
	FillSide,
}

// WbFillFromWire normalizes a wire fill name or custom color string.
func WbFillFromWire(raw string) WbFill {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "default", "page", "white":
		return FillDefault
	case "sun", "wheat", "amber", "yellow":
		return FillSun
	case "peach", "orange":
		return FillPeach
	case "leaf", "green", "ok":
		return FillLeaf
	case "water", "blue":
		return FillWater
	case "lavender", "purple":
		return FillLavender
	case "berry", "red", "bad":
		return FillBerry
	case "side", "muted", "neutral":
		return FillSide
	default:
		return WbFill(strings.TrimSpace(raw))
	}
}

// IsPreset reports whether f is one of the 8 built-in semantic fills.
func (f WbFill) IsPreset() bool {
	switch f {
	case FillDefault, FillSun, FillPeach, FillLeaf, FillWater, FillLavender, FillBerry, FillSide:
		return true
	default:
		return false
	}
}

// String returns the canonical wire string for f.
func (f WbFill) String() string {
	if f == "" {
		return string(FillDefault)
	}
	return string(f)
}

// ArrowEndpoint is either bound to an element anchor or free at a world Point2.
type ArrowEndpoint struct {
	Bound bool        `json:"-"`
	ID    ElementID   `json:"id,omitempty"`
	Side  *AnchorSide `json:"side,omitempty"`
	Point Point2      `json:"-"`
}

// BoundEndpoint constructs a bound ArrowEndpoint.
func BoundEndpoint(id ElementID, side *AnchorSide) ArrowEndpoint {
	var s *AnchorSide
	if side != nil {
		v := *side
		s = &v
	}
	return ArrowEndpoint{Bound: true, ID: id, Side: s}
}

// BoundEndpointSide constructs a bound ArrowEndpoint with an explicit side.
func BoundEndpointSide(id ElementID, side AnchorSide) ArrowEndpoint {
	s := side
	return ArrowEndpoint{Bound: true, ID: id, Side: &s}
}

// FreeEndpoint constructs an unbound ArrowEndpoint at pt.
func FreeEndpoint(pt Point2) ArrowEndpoint {
	return ArrowEndpoint{Bound: false, Point: pt}
}

// Clone returns a deep copy of ArrowEndpoint.
func (e ArrowEndpoint) Clone() ArrowEndpoint {
	out := e
	if e.Side != nil {
		s := *e.Side
		out.Side = &s
	}
	return out
}

// Equal reports whether e equals other.
func (e ArrowEndpoint) Equal(other ArrowEndpoint) bool {
	if e.Bound != other.Bound {
		return false
	}
	if e.Bound {
		if e.ID != other.ID {
			return false
		}
		if (e.Side == nil) != (other.Side == nil) {
			return false
		}
		return e.Side == nil || *e.Side == *other.Side
	}
	return e.Point == other.Point
}

// ArrowCurve selects connector routing geometry.
type ArrowCurve string

const (
	ArrowSmooth     ArrowCurve = "smooth"
	ArrowOrthogonal ArrowCurve = "orthogonal"
	ArrowStraight   ArrowCurve = "straight"
)

// ArrowHead selects arrow endpoint markers.
type ArrowHead string

const (
	ArrowHeadArrow   ArrowHead = "arrow"
	ArrowHeadNone    ArrowHead = "none"
	ArrowHeadDiamond ArrowHead = "diamond"
	ArrowHeadDot     ArrowHead = "dot"
)

// MilestoneKind distinguishes major pill milestones from minor circle milestones.
type MilestoneKind string

const (
	MilestoneMajor MilestoneKind = "major"
	MilestoneMinor MilestoneKind = "minor"
)

// TimelineMilestone represents one milestone along a timeline ribbon.
type TimelineMilestone struct {
	T       *float64      `json:"t,omitempty"`
	Pos     *Point2       `json:"pos,omitempty"`
	Label   string        `json:"label"`
	Kind    MilestoneKind `json:"kind"`
	Tone    *string       `json:"tone,omitempty"`
	Caption *string       `json:"caption,omitempty"`
}

// Clone returns a deep copy of TimelineMilestone.
func (m TimelineMilestone) Clone() TimelineMilestone {
	out := m
	if m.T != nil {
		v := *m.T
		out.T = &v
	}
	if m.Pos != nil {
		v := *m.Pos
		out.Pos = &v
	}
	if m.Tone != nil {
		v := *m.Tone
		out.Tone = &v
	}
	if m.Caption != nil {
		v := *m.Caption
		out.Caption = &v
	}
	return out
}

// StrokePoint is a pressure-sensitive ink sample.
type StrokePoint struct {
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Pressure float32 `json:"pressure"`
}

// NewStrokePoint constructs a StrokePoint.
func NewStrokePoint(x, y float64, pressure float32) StrokePoint {
	return StrokePoint{X: x, Y: y, Pressure: pressure}
}

// Point2 converts p to a 2D point.
func (p StrokePoint) Point2() Point2 { return Point2{X: p.X, Y: p.Y} }

// InkMode selects pen vs translucent highlighter stroke rendering.
type InkMode string

const (
	InkPen         InkMode = "pen"
	InkHighlighter InkMode = "highlighter"
)

// ElementKind is the sealed union interface implemented by all 12 element variants.
type ElementKind interface {
	elementKindMarker()
	KindName() string
	Clone() ElementKind
}

// TextElement represents title, subtitle, callout, or body text.
type TextElement struct {
	X         float64     `json:"x"`
	Y         float64     `json:"y"`
	W         float64     `json:"w"`
	H         float64     `json:"h"`
	Variant   TextVariant `json:"variant"`
	Label     string      `json:"label"`
	Highlight *string     `json:"highlight,omitempty"`
	Icon      *string     `json:"icon,omitempty"`
	Align     TextAlign   `json:"align"`
	FontSize  *float32    `json:"fontSize,omitempty"`
	Fill      *WbFill     `json:"fill,omitempty"`
	Color     *string     `json:"color,omitempty"`
}

func (*TextElement) elementKindMarker() {}
func (*TextElement) KindName() string   { return "text" }
func (t *TextElement) Clone() ElementKind {
	cp := *t
	cp.Highlight = cloneStrPtr(t.Highlight)
	cp.Icon = cloneStrPtr(t.Icon)
	cp.FontSize = cloneF32Ptr(t.FontSize)
	cp.Fill = cloneFillPtr(t.Fill)
	cp.Color = cloneStrPtr(t.Color)
	return &cp
}

// ShapeElement represents cards, stickies, rectangles, pills, diamonds, ellipses, triangles, and cylinders.
type ShapeElement struct {
	X            float64     `json:"x"`
	Y            float64     `json:"y"`
	W            float64     `json:"w"`
	H            float64     `json:"h"`
	Shape        ShapeKind   `json:"shape"`
	Title        string      `json:"title"`
	Body         string      `json:"body"`
	Fill         WbFill      `json:"fill"`
	Stroke       *string     `json:"stroke,omitempty"`
	StrokeStyle  StrokeStyle `json:"strokeStyle"`
	CornerRadius *float32    `json:"cornerRadius,omitempty"`
	Sticker      *string     `json:"sticker,omitempty"`
	StickerSVG   *string     `json:"stickerSvg,omitempty"`
	Badge        *string     `json:"badge,omitempty"`
	Align        TextAlign   `json:"align"`
}

func (*ShapeElement) elementKindMarker() {}
func (*ShapeElement) KindName() string   { return "shape" }
func (s *ShapeElement) Clone() ElementKind {
	cp := *s
	cp.Stroke = cloneStrPtr(s.Stroke)
	cp.CornerRadius = cloneF32Ptr(s.CornerRadius)
	cp.Sticker = cloneStrPtr(s.Sticker)
	cp.StickerSVG = cloneStrPtr(s.StickerSVG)
	cp.Badge = cloneStrPtr(s.Badge)
	return &cp
}

// ContainerElement represents a collapsible grouping frame/section.
type ContainerElement struct {
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	W         float64 `json:"w"`
	H         float64 `json:"h"`
	Title     string  `json:"title"`
	Fill      WbFill  `json:"fill"`
	Stroke    *string `json:"stroke,omitempty"`
	Collapsed bool    `json:"collapsed"`
}

func (*ContainerElement) elementKindMarker() {}
func (*ContainerElement) KindName() string   { return "container" }
func (c *ContainerElement) Clone() ElementKind {
	cp := *c
	cp.Stroke = cloneStrPtr(c.Stroke)
	return &cp
}

// TimelineElement represents a curved gradient ribbon with milestones.
type TimelineElement struct {
	X          float64             `json:"x"`
	Y          float64             `json:"y"`
	W          float64             `json:"w"`
	H          float64             `json:"h"`
	Fill       WbFill              `json:"fill"`
	Points     []Point2            `json:"points"`
	Milestones []TimelineMilestone `json:"milestones"`
}

func (*TimelineElement) elementKindMarker() {}
func (*TimelineElement) KindName() string   { return "timeline" }
func (t *TimelineElement) Clone() ElementKind {
	cp := *t
	if t.Points != nil {
		cp.Points = append([]Point2(nil), t.Points...)
	}
	if t.Milestones != nil {
		cp.Milestones = make([]TimelineMilestone, len(t.Milestones))
		for i, m := range t.Milestones {
			cp.Milestones[i] = m.Clone()
		}
	}
	return &cp
}

// ArrowElement represents a connector between two bound or free endpoints.
type ArrowElement struct {
	From        ArrowEndpoint `json:"from"`
	To          ArrowEndpoint `json:"to"`
	Bends       []Point2      `json:"bends,omitempty"`
	Curve       ArrowCurve    `json:"curve"`
	Style       StrokeStyle   `json:"style"`
	StartHead   ArrowHead     `json:"startHead"`
	EndHead     ArrowHead     `json:"endHead"`
	Stroke      *string       `json:"stroke,omitempty"`
	StrokeWidth float32       `json:"strokeWidth"`
	Label       *string       `json:"label,omitempty"`
}

func (*ArrowElement) elementKindMarker() {}
func (*ArrowElement) KindName() string   { return "arrow" }
func (a *ArrowElement) Clone() ElementKind {
	cp := *a
	cp.From = a.From.Clone()
	cp.To = a.To.Clone()
	if a.Bends != nil {
		cp.Bends = append([]Point2(nil), a.Bends...)
	}
	cp.Stroke = cloneStrPtr(a.Stroke)
	cp.Label = cloneStrPtr(a.Label)
	return &cp
}

// PathElement represents a freehand pressure-sensitive ink stroke.
type PathElement struct {
	Points      []StrokePoint `json:"points"`
	Stroke      string        `json:"stroke"`
	StrokeWidth float32       `json:"strokeWidth"`
	Mode        InkMode       `json:"mode"`
}

func (*PathElement) elementKindMarker() {}
func (*PathElement) KindName() string   { return "path" }
func (p *PathElement) Clone() ElementKind {
	cp := *p
	if p.Points != nil {
		cp.Points = append([]StrokePoint(nil), p.Points...)
	}
	return &cp
}

// StickerElement represents a standalone vector sticker.
type StickerElement struct {
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	W       float64 `json:"w"`
	H       float64 `json:"h"`
	Sticker string  `json:"sticker"`
	SVG     *string `json:"svg,omitempty"`
	Label   *string `json:"label,omitempty"`
}

func (*StickerElement) elementKindMarker() {}
func (*StickerElement) KindName() string   { return "sticker" }
func (s *StickerElement) Clone() ElementKind {
	cp := *s
	cp.SVG = cloneStrPtr(s.SVG)
	cp.Label = cloneStrPtr(s.Label)
	return &cp
}

// SVGElement represents an inline custom SVG graphic.
type SVGElement struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	SVG   string  `json:"svg"`
	Label *string `json:"label,omitempty"`
}

func (*SVGElement) elementKindMarker() {}
func (*SVGElement) KindName() string   { return "svg" }
func (s *SVGElement) Clone() ElementKind {
	cp := *s
	cp.Label = cloneStrPtr(s.Label)
	return &cp
}

// ImageElement represents an attached or external image card.
type ImageElement struct {
	X            float64 `json:"x"`
	Y            float64 `json:"y"`
	W            float64 `json:"w"`
	H            float64 `json:"h"`
	AttachmentID *string `json:"attachmentId,omitempty"`
	URI          string  `json:"uri"`
	Alt          *string `json:"alt,omitempty"`
	Crop         *Rect2  `json:"crop,omitempty"`
}

func (*ImageElement) elementKindMarker() {}
func (*ImageElement) KindName() string   { return "image" }
func (im *ImageElement) Clone() ElementKind {
	cp := *im
	cp.AttachmentID = cloneStrPtr(im.AttachmentID)
	cp.Alt = cloneStrPtr(im.Alt)
	if im.Crop != nil {
		r := *im.Crop
		cp.Crop = &r
	}
	return &cp
}

// TableElement represents a structured tabular grid on the board.
type TableElement struct {
	X       float64    `json:"x"`
	Y       float64    `json:"y"`
	W       float64    `json:"w"`
	H       float64    `json:"h"`
	Headers []string   `json:"headers"`
	Rows    [][]string `json:"rows"`
	Fill    WbFill     `json:"fill"`
}

func (*TableElement) elementKindMarker() {}
func (*TableElement) KindName() string   { return "table" }
func (t *TableElement) Clone() ElementKind {
	cp := *t
	if t.Headers != nil {
		cp.Headers = append([]string(nil), t.Headers...)
	}
	if t.Rows != nil {
		cp.Rows = make([][]string, len(t.Rows))
		for i, row := range t.Rows {
			cp.Rows[i] = append([]string(nil), row...)
		}
	}
	return &cp
}

// ClaimElement marks a collaborator/agent active editing claim region.
type ClaimElement struct {
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	W       float64 `json:"w"`
	H       float64 `json:"h"`
	Label   string  `json:"label"`
	AgentID *string `json:"agentId,omitempty"`
	Status  *string `json:"status,omitempty"`
}

func (*ClaimElement) elementKindMarker() {}
func (*ClaimElement) KindName() string   { return "claim" }
func (c *ClaimElement) Clone() ElementKind {
	cp := *c
	cp.AgentID = cloneStrPtr(c.AgentID)
	cp.Status = cloneStrPtr(c.Status)
	return &cp
}

// HTMLEmbedElement represents an embedded HTML snippet card.
type HTMLEmbedElement struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	HTML  string  `json:"html"`
	Title *string `json:"title,omitempty"`
}

func (*HTMLEmbedElement) elementKindMarker() {}
func (*HTMLEmbedElement) KindName() string   { return "html" }
func (h *HTMLEmbedElement) Clone() ElementKind {
	cp := *h
	cp.Title = cloneStrPtr(h.Title)
	return &cp
}

// ElementRecord is a versioned, positioned element on a BoardDoc.
type ElementRecord struct {
	ID          ElementID   `json:"id"`
	Rev         int64       `json:"rev"`
	Z           int32       `json:"z"`
	Locked      bool        `json:"locked"`
	GroupID     *string     `json:"groupId,omitempty"`
	ParentID    *ElementID  `json:"parentId,omitempty"`
	RotationDeg float64     `json:"rotation"`
	Opacity     float32     `json:"opacity"`
	Kind        ElementKind `json:"-"`
	Extra       ExtraFields `json:"-"`
}

// NewElementRecord constructs an ElementRecord with default metadata.
func NewElementRecord(id ElementID, kind ElementKind) ElementRecord {
	return ElementRecord{
		ID:      id,
		Opacity: 1.0,
		Kind:    kind,
	}
}

// Clone returns a deep copy of ElementRecord.
func (el ElementRecord) Clone() ElementRecord {
	out := el
	out.GroupID = cloneStrPtr(el.GroupID)
	out.ParentID = cloneIDPtr(el.ParentID)
	if el.Kind != nil {
		out.Kind = el.Kind.Clone()
	}
	out.Extra = el.Extra.Clone()
	return out
}

// IsContainer reports whether el is a ContainerElement.
func (el *ElementRecord) IsContainer() bool {
	_, ok := el.Kind.(*ContainerElement)
	return ok
}

// IsArrow reports whether el is an ArrowElement.
func (el *ElementRecord) IsArrow() bool {
	_, ok := el.Kind.(*ArrowElement)
	return ok
}

// PrimaryLabel returns the display label used for accessibility and summaries.
func (el *ElementRecord) PrimaryLabel() string {
	switch k := el.Kind.(type) {
	case *TextElement:
		return k.Label
	case *ShapeElement:
		if k.Title != "" {
			return k.Title
		}
		return k.Body
	case *ContainerElement:
		return k.Title
	case *TimelineElement:
		if len(k.Milestones) > 0 {
			return k.Milestones[0].Label
		}
		return "Timeline"
	case *ArrowElement:
		if k.Label != nil {
			return *k.Label
		}
		return ""
	case *PathElement:
		return "Ink stroke"
	case *StickerElement:
		if k.Label != nil {
			return *k.Label
		}
		return k.Sticker
	case *SVGElement:
		if k.Label != nil {
			return *k.Label
		}
		return "SVG"
	case *ImageElement:
		if k.Alt != nil {
			return *k.Alt
		}
		return k.URI
	case *TableElement:
		if len(k.Headers) > 0 {
			return k.Headers[0]
		}
		return "Table"
	case *ClaimElement:
		return k.Label
	case *HTMLEmbedElement:
		if k.Title != nil {
			return *k.Title
		}
		return "Embed"
	default:
		return ""
	}
}

// DisplayTitle returns the trimmed human title or falls back to the element ID.
func (el *ElementRecord) DisplayTitle() string {
	var cand string
	switch k := el.Kind.(type) {
	case *ContainerElement:
		cand = k.Title
	case *ShapeElement:
		cand = k.Title
	case *TextElement:
		cand = k.Label
	case *ArrowElement:
		if k.Label != nil {
			cand = *k.Label
		}
	case *ImageElement:
		if k.Alt != nil {
			cand = *k.Alt
		}
	case *StickerElement:
		if k.Label != nil {
			cand = *k.Label
		}
	case *SVGElement:
		if k.Label != nil {
			cand = *k.Label
		}
	case *ClaimElement:
		cand = k.Label
	case *HTMLEmbedElement:
		if k.Title != nil {
			cand = *k.Title
		}
	case *TimelineElement:
		if len(k.Milestones) > 0 {
			cand = k.Milestones[0].Label
		}
	case *TableElement:
		if len(k.Headers) > 0 {
			cand = k.Headers[0]
		}
	case *PathElement:
		cand = ""
	}
	trimmed := strings.TrimSpace(cand)
	if trimmed != "" {
		return trimmed
	}
	return strings.TrimSpace(string(el.ID))
}

// BBox returns the axis-aligned unrotated bounding box of el.
func (el *ElementRecord) BBox(lookup map[ElementID]Rect2) Rect2 {
	switch k := el.Kind.(type) {
	case *TextElement:
		return Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 12), H: math.Max(k.H, 12)}
	case *ShapeElement:
		return Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 12), H: math.Max(k.H, 12)}
	case *ContainerElement:
		return Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 12), H: math.Max(k.H, 12)}
	case *StickerElement:
		return Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 12), H: math.Max(k.H, 12)}
	case *SVGElement:
		return Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 12), H: math.Max(k.H, 12)}
	case *ImageElement:
		return Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 12), H: math.Max(k.H, 12)}
	case *TableElement:
		return Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 12), H: math.Max(k.H, 12)}
	case *ClaimElement:
		return Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 12), H: math.Max(k.H, 12)}
	case *HTMLEmbedElement:
		return Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 12), H: math.Max(k.H, 12)}
	case *TimelineElement:
		if len(k.Points) >= 2 {
			minX, minY := math.Inf(1), math.Inf(1)
			maxX, maxY := math.Inf(-1), math.Inf(-1)
			for _, p := range k.Points {
				minX = math.Min(minX, p.X-36)
				minY = math.Min(minY, p.Y-24)
				maxX = math.Max(maxX, p.X+36)
				maxY = math.Max(maxY, p.Y+44)
			}
			return Rect2{X: minX, Y: minY, W: math.Max(maxX-minX, 40), H: math.Max(maxY-minY, 32)}
		}
		return Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 80), H: math.Max(k.H, 32)}
	case *PathElement:
		if len(k.Points) == 0 {
			return ZeroRect
		}
		pad := math.Max(float64(k.StrokeWidth), 2.0)
		minX, minY := math.Inf(1), math.Inf(1)
		maxX, maxY := math.Inf(-1), math.Inf(-1)
		for _, p := range k.Points {
			minX = math.Min(minX, p.X)
			minY = math.Min(minY, p.Y)
			maxX = math.Max(maxX, p.X)
			maxY = math.Max(maxY, p.Y)
		}
		return Rect2{X: minX - pad, Y: minY - pad, W: (maxX - minX) + pad*2, H: (maxY - minY) + pad*2}
	case *ArrowElement:
		pts := make([]Point2, 0, len(k.Bends)+2)
		if p, ok := resolveEndpointPoint(k.From, lookup); ok {
			pts = append(pts, p)
		}
		pts = append(pts, k.Bends...)
		if p, ok := resolveEndpointPoint(k.To, lookup); ok {
			pts = append(pts, p)
		}
		if len(pts) == 0 {
			return ZeroRect
		}
		minX, minY := math.Inf(1), math.Inf(1)
		maxX, maxY := math.Inf(-1), math.Inf(-1)
		for _, p := range pts {
			minX = math.Min(minX, p.X)
			minY = math.Min(minY, p.Y)
			maxX = math.Max(maxX, p.X)
			maxY = math.Max(maxY, p.Y)
		}
		return Rect2{X: minX - 16, Y: minY - 16, W: math.Max(maxX-minX, 1) + 32, H: math.Max(maxY-minY, 1) + 32}
	default:
		return ZeroRect
	}
}

// VisualBBox returns the bounding box including overhanging stickers and rotation.
func (el *ElementRecord) VisualBBox(lookup map[ElementID]Rect2) Rect2 {
	rect := el.BBox(lookup)
	if sh, ok := el.Kind.(*ShapeElement); ok && (sh.Sticker != nil || sh.StickerSVG != nil) {
		rect = Rect2{X: rect.X, Y: rect.Y - 32, W: rect.W, H: rect.H + 32}
	}
	if math.Abs(el.RotationDeg) > 1e-4 && !el.IsArrow() {
		rect = RotatedBBox(rect, el.RotationDeg)
	}
	return rect
}

// SetBounds updates the element bounds, returning true if supported.
func (el *ElementRecord) SetBounds(rect Rect2) bool {
	w := math.Max(rect.W, 12.0)
	h := math.Max(rect.H, 12.0)
	switch k := el.Kind.(type) {
	case *TextElement:
		k.X, k.Y, k.W, k.H = rect.X, rect.Y, w, h
		return true
	case *ShapeElement:
		k.X, k.Y, k.W, k.H = rect.X, rect.Y, w, h
		return true
	case *ContainerElement:
		k.X, k.Y, k.W, k.H = rect.X, rect.Y, w, h
		return true
	case *StickerElement:
		k.X, k.Y, k.W, k.H = rect.X, rect.Y, w, h
		return true
	case *SVGElement:
		k.X, k.Y, k.W, k.H = rect.X, rect.Y, w, h
		return true
	case *ImageElement:
		k.X, k.Y, k.W, k.H = rect.X, rect.Y, w, h
		return true
	case *TableElement:
		k.X, k.Y, k.W, k.H = rect.X, rect.Y, w, h
		return true
	case *ClaimElement:
		k.X, k.Y, k.W, k.H = rect.X, rect.Y, w, h
		return true
	case *HTMLEmbedElement:
		k.X, k.Y, k.W, k.H = rect.X, rect.Y, w, h
		return true
	case *TimelineElement:
		var old Rect2
		if len(k.Points) >= 2 {
			minX, minY := math.Inf(1), math.Inf(1)
			maxX, maxY := math.Inf(-1), math.Inf(-1)
			for _, p := range k.Points {
				minX = math.Min(minX, p.X)
				minY = math.Min(minY, p.Y)
				maxX = math.Max(maxX, p.X)
				maxY = math.Max(maxY, p.Y)
			}
			old = Rect2{X: minX, Y: minY, W: math.Max(maxX-minX, 1), H: math.Max(maxY-minY, 1)}
		} else {
			old = Rect2{X: k.X, Y: k.Y, W: math.Max(k.W, 1), H: math.Max(k.H, 1)}
		}
		for i := range k.Points {
			k.Points[i].X = rect.X + ((k.Points[i].X-old.X)/old.W)*w
			k.Points[i].Y = rect.Y + ((k.Points[i].Y-old.Y)/old.H)*h
		}
		k.X, k.Y, k.W, k.H = rect.X, rect.Y, w, h
		return true
	case *PathElement:
		if len(k.Points) == 0 {
			return false
		}
		minX, minY := math.Inf(1), math.Inf(1)
		maxX, maxY := math.Inf(-1), math.Inf(-1)
		for _, p := range k.Points {
			minX = math.Min(minX, p.X)
			minY = math.Min(minY, p.Y)
			maxX = math.Max(maxX, p.X)
			maxY = math.Max(maxY, p.Y)
		}
		ow := math.Max(maxX-minX, 1.0)
		oh := math.Max(maxY-minY, 1.0)
		for i := range k.Points {
			k.Points[i].X = rect.X + ((k.Points[i].X-minX)/ow)*w
			k.Points[i].Y = rect.Y + ((k.Points[i].Y-minY)/oh)*h
		}
		return true
	case *ArrowElement:
		return false
	default:
		return false
	}
}

// Translate shifts el by (dx, dy) in world coordinates.
func (el *ElementRecord) Translate(dx, dy float64) {
	switch k := el.Kind.(type) {
	case *TextElement:
		k.X += dx
		k.Y += dy
	case *ShapeElement:
		k.X += dx
		k.Y += dy
	case *ContainerElement:
		k.X += dx
		k.Y += dy
	case *StickerElement:
		k.X += dx
		k.Y += dy
	case *SVGElement:
		k.X += dx
		k.Y += dy
	case *ImageElement:
		k.X += dx
		k.Y += dy
	case *TableElement:
		k.X += dx
		k.Y += dy
	case *ClaimElement:
		k.X += dx
		k.Y += dy
	case *HTMLEmbedElement:
		k.X += dx
		k.Y += dy
	case *TimelineElement:
		k.X += dx
		k.Y += dy
		for i := range k.Points {
			k.Points[i].X += dx
			k.Points[i].Y += dy
		}
		for i := range k.Milestones {
			if k.Milestones[i].Pos != nil {
				k.Milestones[i].Pos.X += dx
				k.Milestones[i].Pos.Y += dy
			}
		}
	case *PathElement:
		for i := range k.Points {
			k.Points[i].X += dx
			k.Points[i].Y += dy
		}
	case *ArrowElement:
		if !k.From.Bound {
			k.From.Point.X += dx
			k.From.Point.Y += dy
		}
		if !k.To.Bound {
			k.To.Point.X += dx
			k.To.Point.Y += dy
		}
		for i := range k.Bends {
			k.Bends[i].X += dx
			k.Bends[i].Y += dy
		}
	}
}

// Rect returns the explicit rectangular bounds of el if it has one and all values are finite.
func (el *ElementRecord) Rect() (Rect2, bool) {
	var x, y, w, h float64
	switch k := el.Kind.(type) {
	case *TextElement:
		x, y, w, h = k.X, k.Y, math.Max(k.W, 12), math.Max(k.H, 12)
	case *ShapeElement:
		x, y, w, h = k.X, k.Y, math.Max(k.W, 12), math.Max(k.H, 12)
	case *ContainerElement:
		x, y, w, h = k.X, k.Y, math.Max(k.W, 12), math.Max(k.H, 12)
	case *TimelineElement:
		x, y, w, h = k.X, k.Y, math.Max(k.W, 12), math.Max(k.H, 12)
	case *StickerElement:
		x, y, w, h = k.X, k.Y, math.Max(k.W, 12), math.Max(k.H, 12)
	case *SVGElement:
		x, y, w, h = k.X, k.Y, math.Max(k.W, 12), math.Max(k.H, 12)
	case *ImageElement:
		x, y, w, h = k.X, k.Y, math.Max(k.W, 12), math.Max(k.H, 12)
	case *TableElement:
		x, y, w, h = k.X, k.Y, math.Max(k.W, 12), math.Max(k.H, 12)
	case *ClaimElement:
		x, y, w, h = k.X, k.Y, math.Max(k.W, 12), math.Max(k.H, 12)
	case *HTMLEmbedElement:
		x, y, w, h = k.X, k.Y, math.Max(k.W, 12), math.Max(k.H, 12)
	default:
		return ZeroRect, false
	}
	if isFinite(x) && isFinite(y) && isFinite(w) && isFinite(h) {
		return Rect2{X: x, Y: y, W: w, H: h}, true
	}
	return ZeroRect, false
}

func resolveEndpointPoint(ep ArrowEndpoint, lookup map[ElementID]Rect2) (Point2, bool) {
	if !ep.Bound {
		return ep.Point, true
	}
	r, ok := lookup[ep.ID]
	if !ok {
		return ZeroPoint, false
	}
	side := AnchorE
	if ep.Side != nil {
		side = *ep.Side
	}
	return AnchorPoint(r, side), true
}

// BoardViewport is the saved viewport pan and zoom stored in board.json.
type BoardViewport struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Zoom float64 `json:"zoom"`
}

// Viewport is an alias for BoardViewport.
type Viewport = BoardViewport

// DefaultBoardViewport returns the default viewport (0, 0, zoom 1).
func DefaultBoardViewport() BoardViewport {
	return BoardViewport{X: 0, Y: 0, Zoom: 1}
}

// BoardDoc is the complete in-memory whiteboard document IR.
type BoardDoc struct {
	Version   int64         `json:"version"`
	Theme     *string       `json:"theme,omitempty"`
	Viewport  BoardViewport `json:"viewport"`
	Meta      BoardMeta     `json:"meta"`
	Elements  []ElementRecord
	Presences []Presence
	Seq       int64       `json:"seq"`
	Extra     ExtraFields `json:"-"`
}

// DefaultBoardDoc constructs an empty BoardDoc with canonical defaults.
func DefaultBoardDoc() BoardDoc {
	theme := "warm"
	return BoardDoc{
		Version:  CanvasSchemaVersion,
		Theme:    &theme,
		Viewport: DefaultBoardViewport(),
		Meta: BoardMeta{
			Grid: GridArchitectural,
		},
	}
}

// NewBoardDoc creates a new empty board with the given title.
func NewBoardDoc(title string) BoardDoc {
	doc := DefaultBoardDoc()
	doc.Meta.Title = title
	return doc
}

// Clone returns a deep copy of BoardDoc.
func (d *BoardDoc) Clone() BoardDoc {
	out := BoardDoc{
		Version:  d.Version,
		Theme:    cloneStrPtr(d.Theme),
		Viewport: d.Viewport,
		Meta:     d.Meta.Clone(),
		Seq:      d.Seq,
		Extra:    d.Extra.Clone(),
	}
	if d.Elements != nil {
		out.Elements = make([]ElementRecord, len(d.Elements))
		for i := range d.Elements {
			out.Elements[i] = d.Elements[i].Clone()
		}
	}
	if d.Presences != nil {
		out.Presences = make([]Presence, len(d.Presences))
		for i := range d.Presences {
			out.Presences[i] = d.Presences[i].Clone()
		}
	}
	return out
}

// RectLookup builds a map of non-arrow element bounding boxes for arrow routing and hit testing.
func (d *BoardDoc) RectLookup() map[ElementID]Rect2 {
	m := make(map[ElementID]Rect2, len(d.Elements))
	for i := range d.Elements {
		el := &d.Elements[i]
		if !el.IsArrow() {
			m[el.ID] = el.BBox(m)
		}
	}
	return m
}

// Element returns a pointer to the element with id, or nil if absent.
func (d *BoardDoc) Element(id ElementID) *ElementRecord {
	for i := range d.Elements {
		if d.Elements[i].ID == id {
			return &d.Elements[i]
		}
	}
	return nil
}

// ElementStr returns a pointer to the element with string id, or nil if absent.
func (d *BoardDoc) ElementStr(id string) *ElementRecord {
	return d.Element(ElementID(id))
}

// ContainsID reports whether an element with id exists on the board.
func (d *BoardDoc) ContainsID(id string) bool {
	return d.Element(ElementID(id)) != nil
}

// UpsertElement inserts el or replaces an existing element with the same ID.
func (d *BoardDoc) UpsertElement(el ElementRecord) {
	for i := range d.Elements {
		if d.Elements[i].ID == el.ID {
			d.Elements[i] = el
			return
		}
	}
	d.Elements = append(d.Elements, el)
}

// RemoveElement deletes and returns the element with id, if present.
func (d *BoardDoc) RemoveElement(id string) (ElementRecord, bool) {
	eid := ElementID(id)
	for i := range d.Elements {
		if d.Elements[i].ID == eid {
			removed := d.Elements[i]
			d.Elements = append(d.Elements[:i], d.Elements[i+1:]...)
			return removed, true
		}
	}
	return ElementRecord{}, false
}

// ElementRect returns the explicit rect of the named element.
func (d *BoardDoc) ElementRect(id string) (Rect2, bool) {
	el := d.Element(ElementID(id))
	if el == nil {
		return ZeroRect, false
	}
	return el.Rect()
}

// TopLevelRectEntry describes a top-level element rect for layout consumers.
type TopLevelRectEntry struct {
	ID          string
	IsContainer bool
	Rect        Rect2
}

// TopLevelRects returns all containers and unparented rectangular elements.
func (d *BoardDoc) TopLevelRects() []TopLevelRectEntry {
	var out []TopLevelRectEntry
	for i := range d.Elements {
		el := &d.Elements[i]
		isCont := el.IsContainer()
		if el.ParentID != nil && !isCont {
			continue
		}
		if r, ok := el.Rect(); ok {
			out = append(out, TopLevelRectEntry{
				ID:          string(el.ID),
				IsContainer: isCont,
				Rect:        r,
			})
		}
	}
	return out
}

// ChildRects returns the rects of elements parented to frameID.
func (d *BoardDoc) ChildRects(frameID string) []Rect2 {
	fid := ElementID(frameID)
	var out []Rect2
	for i := range d.Elements {
		el := &d.Elements[i]
		if el.ParentID != nil && *el.ParentID == fid {
			if r, ok := el.Rect(); ok {
				out = append(out, r)
			}
		}
	}
	return out
}

// ContainerCount returns the number of ContainerElement items on the board.
func (d *BoardDoc) ContainerCount() int {
	n := 0
	for i := range d.Elements {
		if d.Elements[i].IsContainer() {
			n++
		}
	}
	return n
}

// MatchElementIDs returns element IDs whose id, title, body, uri, sticker, or extra.name matches query.
func (d *BoardDoc) MatchElementIDs(query string) []string {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return nil
	}
	var out []string
	for i := range d.Elements {
		el := &d.Elements[i]
		if strings.Contains(strings.ToLower(string(el.ID)), needle) ||
			strings.Contains(strings.ToLower(el.DisplayTitle()), needle) {
			out = append(out, string(el.ID))
			continue
		}
		extraHit := false
		switch k := el.Kind.(type) {
		case *ShapeElement:
			extraHit = strings.Contains(strings.ToLower(k.Body), needle)
		case *ImageElement:
			extraHit = strings.Contains(strings.ToLower(k.URI), needle)
		case *StickerElement:
			extraHit = strings.Contains(strings.ToLower(k.Sticker), needle)
		}
		if !extraHit && el.Extra != nil {
			if rawName, ok := el.Extra["name"]; ok {
				var nameStr string
				if json.Unmarshal(rawName, &nameStr) == nil && strings.Contains(strings.ToLower(nameStr), needle) {
					extraHit = true
				}
			}
		}
		if extraHit {
			out = append(out, string(el.ID))
		}
	}
	return out
}

// SortByZ sorts elements stably by (z, id).
func (d *BoardDoc) SortByZ() {
	sort.Slice(d.Elements, func(i, j int) bool {
		if d.Elements[i].Z != d.Elements[j].Z {
			return d.Elements[i].Z < d.Elements[j].Z
		}
		return d.Elements[i].ID < d.Elements[j].ID
	})
}

// NextZ returns max(z) + 1 across elements (or 1 when empty).
func (d *BoardDoc) NextZ() int32 {
	var maxZ int32
	for i := range d.Elements {
		if d.Elements[i].Z > maxZ {
			maxZ = d.Elements[i].Z
		}
	}
	return maxZ + 1
}

// ContentBounds returns the union of visual bounding boxes of all non-empty elements.
func (d *BoardDoc) ContentBounds() (Rect2, bool) {
	if len(d.Elements) == 0 {
		return ZeroRect, false
	}
	lookup := d.RectLookup()
	var acc Rect2
	found := false
	for i := range d.Elements {
		r := d.Elements[i].VisualBBox(lookup)
		if r.W <= 0 && r.H <= 0 {
			continue
		}
		if !found {
			acc = r
			found = true
		} else {
			acc = acc.Union(r)
		}
	}
	return acc, found
}

// Small pointer/float helpers shared across the package.

func isFinite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func clampF64(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

//go:fix inline
func strPtr(s string) *string { return new(s) }

//go:fix inline
func f64Ptr(v float64) *float64 { return new(v) }

//go:fix inline
func f32Ptr(v float32) *float32 { return new(v) }

//go:fix inline
func boolPtr(v bool) *bool { return new(v) }

//go:fix inline
func i32Ptr(v int32) *int32 { return new(v) }

//go:fix inline
func i64Ptr(v int64) *int64 { return new(v) }

//go:fix inline
func fillPtr(f WbFill) *WbFill { return new(f) }

//go:fix inline
func sidePtr(s AnchorSide) *AnchorSide { return new(s) }

func cloneStrPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneIDPtr(p *ElementID) *ElementID {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneF32Ptr(p *float32) *float32 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneF64Ptr(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneFillPtr(p *WbFill) *WbFill {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func strPtrEqual(a, b *string) bool {
	if (a == nil) != (b == nil) {
		return false
	}
	return a == nil || *a == *b
}
