package canvas

import (
	"encoding/json"
	"math"
	"strings"
)

// CanvasSchemaVersion is the current canonical schema version persisted in
// whiteboard structure/board.json files.
const canvasSchemaVersion int64 = 1

// String returns the raw element identifier.
func (id ElementID) String() string { return string(id) }

// ZeroPoint is the origin (0, 0).
var zeroPoint = Point2{}

// NewPoint2 constructs a Point2.
func newPoint2Impl(x, y float64) Point2 { return Point2{X: x, Y: y} }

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

// NewVec2 constructs a Vec2.
func newVec2(x, y float64) Vec2 { return Vec2{X: x, Y: y} }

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

// ZeroRect is the empty rectangle at origin.
var zeroRect = Rect2{}

// NewRect2 constructs a Rect2.
func newRect2Impl(x, y, w, h float64) Rect2 { return Rect2{X: x, Y: y, W: w, H: h} }

// Rect2FromCorners builds the smallest Rect2 containing a and b.
func rect2FromCornersImpl(a, b Point2) Rect2 {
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

// NewScreenRect constructs a ScreenRect.
func newScreenRectImpl(x, y, w, h float32) ScreenRect { return ScreenRect{X: x, Y: y, W: w, H: h} }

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
func rotatePointImpl(pt, origin Point2, angleDeg float64) Point2 {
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
func unrotatePoint(pt, origin Point2, angleDeg float64) Point2 {
	return RotatePoint(pt, origin, -angleDeg)
}

// RotatedBBox computes the axis-aligned bounding box of rect rotated around its center.
func rotatedBBox(rect Rect2, angleDeg float64) Rect2 {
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

// ParseAnchorSide parses wire anchor names (n/top, e/right, s/bottom, w/left).
func parseAnchorSide(raw string) (AnchorSide, bool) {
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
func anchorPoint(rect Rect2, side AnchorSide) Point2 {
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

// WbFillFromWire normalizes a wire fill name or custom color string.
func wbFillFromWireImpl(raw string) WbFill {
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

// String returns the canonical wire string for f.
func (f WbFill) String() string {
	if f == "" {
		return string(FillDefault)
	}
	return string(f)
}

// BoundEndpoint constructs a bound ArrowEndpoint.
func boundEndpointImpl(id ElementID, side *AnchorSide) ArrowEndpoint {
	var s *AnchorSide
	if side != nil {
		v := *side
		s = &v
	}
	return ArrowEndpoint{Bound: true, ID: id, Side: s}
}

// BoundEndpointSide constructs a bound ArrowEndpoint with an explicit side.
func boundEndpointSideImpl(id ElementID, side AnchorSide) ArrowEndpoint {
	s := side
	return ArrowEndpoint{Bound: true, ID: id, Side: &s}
}

// FreeEndpoint constructs an unbound ArrowEndpoint at pt.
func freeEndpointImpl(pt Point2) ArrowEndpoint {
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
