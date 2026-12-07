// Package geom provides pure 2D and 3D Cartesian geometry primitives shared by
// whiteboard/canvas models, layout engines, 2D/3D graphics, and UI pipelines.
package geom

import "math"

// Point2 is a 2D Cartesian point in double precision.
type Point2 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Point2Zero is the origin (0, 0).
var Point2Zero = Point2{X: 0, Y: 0}

// NewPoint2 constructs a Point2.
func NewPoint2(x, y float64) Point2 {
	return Point2{X: x, Y: y}
}

// DistanceSq returns the squared Euclidean distance between p and other.
func (p Point2) DistanceSq(other Point2) float64 {
	dx := p.X - other.X
	dy := p.Y - other.Y
	return dx*dx + dy*dy
}

// Distance returns the Euclidean distance between p and other.
func (p Point2) Distance(other Point2) float64 {
	return math.Sqrt(p.DistanceSq(other))
}

// Offset translates p by delta.
func (p Point2) Offset(delta Vec2) Point2 {
	return Point2{X: p.X + delta.X, Y: p.Y + delta.Y}
}

// Sub returns the displacement vector p - other.
func (p Point2) Sub(other Point2) Vec2 {
	return Vec2{X: p.X - other.X, Y: p.Y - other.Y}
}

// Lerp linearly interpolates between p and other by t.
func (p Point2) Lerp(other Point2, t float64) Point2 {
	return Point2{
		X: p.X + (other.X-p.X)*t,
		Y: p.Y + (other.Y-p.Y)*t,
	}
}

// Vec2 is a 2D Euclidean vector in double precision.
type Vec2 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Vec2Zero is the zero vector (0, 0).
var Vec2Zero = Vec2{X: 0, Y: 0}

// NewVec2 constructs a Vec2.
func NewVec2(x, y float64) Vec2 {
	return Vec2{X: x, Y: y}
}

// LengthSq returns the squared length of v.
func (v Vec2) LengthSq() float64 {
	return v.X*v.X + v.Y*v.Y
}

// Length returns the Euclidean length of v.
func (v Vec2) Length() float64 {
	return math.Sqrt(v.LengthSq())
}

// Normalized returns the unit vector along v and true, or (Vec2Zero, false) if length <= 1e-9.
func (v Vec2) Normalized() (Vec2, bool) {
	length := v.Length()
	if length <= 1e-9 {
		return Vec2Zero, false
	}
	return Vec2{X: v.X / length, Y: v.Y / length}, true
}

// Scale multiplies v by factor.
func (v Vec2) Scale(factor float64) Vec2 {
	return Vec2{X: v.X * factor, Y: v.Y * factor}
}

// Add returns v + other.
func (v Vec2) Add(other Vec2) Vec2 {
	return Vec2{X: v.X + other.X, Y: v.Y + other.Y}
}

// Sub returns v - other.
func (v Vec2) Sub(other Vec2) Vec2 {
	return Vec2{X: v.X - other.X, Y: v.Y - other.Y}
}

// Dot returns the dot product of v and other.
func (v Vec2) Dot(other Vec2) float64 {
	return v.X*other.X + v.Y*other.Y
}

// Cross returns the 2D scalar cross product (z-component of 3D cross).
func (v Vec2) Cross(other Vec2) float64 {
	return v.X*other.Y - v.Y*other.X
}

// Perp returns the 90-degree counter-clockwise perpendicular vector (-y, x).
func (v Vec2) Perp() Vec2 {
	return Vec2{X: -v.Y, Y: v.X}
}

// Rect2 is an axis-aligned 2D rectangle in double precision.
type Rect2 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// Rect2Zero is the empty rectangle at origin.
var Rect2Zero = Rect2{}

// NewRect2 constructs a Rect2.
func NewRect2(x, y, w, h float64) Rect2 {
	return Rect2{X: x, Y: y, W: w, H: h}
}

// Rect2FromCorners builds the bounding Rect2 from two opposite corners.
func Rect2FromCorners(a, b Point2) Rect2 {
	minX := math.Min(a.X, b.X)
	minY := math.Min(a.Y, b.Y)
	maxX := math.Max(a.X, b.X)
	maxY := math.Max(a.Y, b.Y)
	return Rect2{
		X: minX,
		Y: minY,
		W: maxX - minX,
		H: maxY - minY,
	}
}

// Right returns x + w.
func (r Rect2) Right() float64 { return r.X + r.W }

// Bottom returns y + h.
func (r Rect2) Bottom() float64 { return r.Y + r.H }

// Center returns the midpoint of r.
func (r Rect2) Center() Point2 {
	return Point2{X: r.X + r.W*0.5, Y: r.Y + r.H*0.5}
}

// Expand grows r outward by margin on all four sides (clamping dimensions at 0).
func (r Rect2) Expand(margin float64) Rect2 {
	return Rect2{
		X: r.X - margin,
		Y: r.Y - margin,
		W: math.Max(0, r.W+margin*2),
		H: math.Max(0, r.H+margin*2),
	}
}

// Inflate grows r by dx horizontally and dy vertically on each side.
func (r Rect2) Inflate(dx, dy float64) Rect2 {
	return Rect2{
		X: r.X - dx,
		Y: r.Y - dy,
		W: r.W + dx*2,
		H: r.H + dy*2,
	}
}

// Union returns the smallest Rect2 containing both r and other.
func (r Rect2) Union(other Rect2) Rect2 {
	x := math.Min(r.X, other.X)
	y := math.Min(r.Y, other.Y)
	right := math.Max(r.Right(), other.Right())
	bottom := math.Max(r.Bottom(), other.Bottom())
	return Rect2{
		X: x,
		Y: y,
		W: math.Max(0, right-x),
		H: math.Max(0, bottom-y),
	}
}

// ContainsPoint reports whether pt lies inside or on the boundary of r.
func (r Rect2) ContainsPoint(pt Point2) bool {
	return pt.X >= r.X && pt.X <= r.Right() && pt.Y >= r.Y && pt.Y <= r.Bottom()
}

// ContainsRect reports whether other lies entirely inside r.
func (r Rect2) ContainsRect(other Rect2) bool {
	return other.X >= r.X && other.Y >= r.Y && other.Right() <= r.Right() && other.Bottom() <= r.Bottom()
}

// Intersects reports whether r and other overlap (inclusive of touching edges, matching v/geom Rect2<f64>).
func (r Rect2) Intersects(other Rect2) bool {
	return r.X <= other.Right() && r.Right() >= other.X && r.Y <= other.Bottom() && r.Bottom() >= other.Y
}

// IntersectsWithMargin reports whether r and other overlap when expanded by margin.
func (r Rect2) IntersectsWithMargin(other Rect2, margin float64) bool {
	return r.X < other.Right()+margin &&
		r.Right()+margin > other.X &&
		r.Y < other.Bottom()+margin &&
		r.Bottom()+margin > other.Y
}

// Rect2F is an axis-aligned 2D rectangle in single precision (GPU/damage-rect layout).
type Rect2F struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
	W float32 `json:"w"`
	H float32 `json:"h"`
}

// NewRect2F constructs a Rect2F.
func NewRect2F(x, y, w, h float32) Rect2F {
	return Rect2F{X: x, Y: y, W: w, H: h}
}

// Right returns x + w.
func (r Rect2F) Right() float32 { return r.X + r.W }

// Bottom returns y + h.
func (r Rect2F) Bottom() float32 { return r.Y + r.H }

// Intersects reports strict interior overlap (matching v/geom Rect2<f32>).
func (r Rect2F) Intersects(other Rect2F) bool {
	return r.X < other.Right() && other.X < r.Right() && r.Y < other.Bottom() && other.Y < r.Bottom()
}

// Inflate grows r by dx horizontally and dy vertically on each side.
func (r Rect2F) Inflate(dx, dy float32) Rect2F {
	return Rect2F{X: r.X - dx, Y: r.Y - dy, W: r.W + dx*2, H: r.H + dy*2}
}

// Minus appends the parts of r outside cut (at most four disjoint rectangles) to out.
func (r Rect2F) Minus(cut Rect2F, out []Rect2F) []Rect2F {
	if !r.Intersects(cut) {
		return append(out, r)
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
		out = append(out, Rect2F{X: r.X, Y: r.Y, W: r.W, H: cut.Y - r.Y})
	}
	if cut.Bottom() < r.Bottom() {
		out = append(out, Rect2F{X: r.X, Y: cut.Bottom(), W: r.W, H: r.Bottom() - cut.Bottom()})
	}
	if cut.X > r.X {
		out = append(out, Rect2F{X: r.X, Y: top, W: cut.X - r.X, H: bottom - top})
	}
	if cut.Right() < r.Right() {
		out = append(out, Rect2F{X: cut.Right(), Y: top, W: r.Right() - cut.Right(), H: bottom - top})
	}
	return out
}

// RotatePoint rotates pt around origin by angleDeg degrees.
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

// RotatedBBox returns the axis-aligned bounding box of rect rotated around its center by angleDeg degrees.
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
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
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

// Affine2D represents a 2D affine transform matrix:
//
//	| A C E |
//	| B D F |
//	| 0 0 1 |
type Affine2D struct {
	A, B, C, D, E, F float64
}

// Identity2D returns the identity 2D affine transform.
func Identity2D() Affine2D {
	return Affine2D{A: 1, D: 1}
}

// Translate2D returns a translation transform.
func Translate2D(tx, ty float64) Affine2D {
	return Affine2D{A: 1, D: 1, E: tx, F: ty}
}

// Scale2D returns a scaling transform.
func Scale2D(sx, sy float64) Affine2D {
	return Affine2D{A: sx, D: sy}
}

// Rotate2D returns a rotation transform by rad radians.
func Rotate2D(rad float64) Affine2D {
	sin, cos := math.Sincos(rad)
	return Affine2D{A: cos, B: sin, C: -sin, D: cos}
}

// Apply transforms a Point2.
func (m Affine2D) Apply(p Point2) Point2 {
	return Point2{
		X: m.A*p.X + m.C*p.Y + m.E,
		Y: m.B*p.X + m.D*p.Y + m.F,
	}
}

// Mul composes m * other (applying other first, then m).
func (m Affine2D) Mul(other Affine2D) Affine2D {
	return Affine2D{
		A: m.A*other.A + m.C*other.B,
		B: m.B*other.A + m.D*other.B,
		C: m.A*other.C + m.C*other.D,
		D: m.B*other.C + m.D*other.D,
		E: m.A*other.E + m.C*other.F + m.E,
		F: m.B*other.E + m.D*other.F + m.F,
	}
}

// Invert returns the inverse transform and true, or (Identity2D(), false) if singular.
func (m Affine2D) Invert() (Affine2D, bool) {
	det := m.A*m.D - m.B*m.C
	if math.Abs(det) <= 1e-12 {
		return Identity2D(), false
	}
	invDet := 1.0 / det
	return Affine2D{
		A: m.D * invDet,
		B: -m.B * invDet,
		C: -m.C * invDet,
		D: m.A * invDet,
		E: (m.C*m.F - m.D*m.E) * invDet,
		F: (m.B*m.E - m.A*m.F) * invDet,
	}, true
}

// Vec3 is a 3D Euclidean vector in double precision.
type Vec3 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

// NewVec3 constructs a Vec3.
func NewVec3(x, y, z float64) Vec3 {
	return Vec3{X: x, Y: y, Z: z}
}

// Add returns v + other.
func (v Vec3) Add(other Vec3) Vec3 {
	return Vec3{X: v.X + other.X, Y: v.Y + other.Y, Z: v.Z + other.Z}
}

// Sub returns v - other.
func (v Vec3) Sub(other Vec3) Vec3 {
	return Vec3{X: v.X - other.X, Y: v.Y - other.Y, Z: v.Z - other.Z}
}

// Scale multiplies v by factor.
func (v Vec3) Scale(factor float64) Vec3 {
	return Vec3{X: v.X * factor, Y: v.Y * factor, Z: v.Z * factor}
}

// Dot returns the 3D dot product.
func (v Vec3) Dot(other Vec3) float64 {
	return v.X*other.X + v.Y*other.Y + v.Z*other.Z
}

// Cross returns the 3D cross product v × other.
func (v Vec3) Cross(other Vec3) Vec3 {
	return Vec3{
		X: v.Y*other.Z - v.Z*other.Y,
		Y: v.Z*other.X - v.X*other.Z,
		Z: v.X*other.Y - v.Y*other.X,
	}
}

// Length returns the Euclidean length of v.
func (v Vec3) Length() float64 {
	return math.Sqrt(v.X*v.X + v.Y*v.Y + v.Z*v.Z)
}

// Normalized returns the unit 3D vector and true, or zero vector and false if length <= 1e-9.
func (v Vec3) Normalized() (Vec3, bool) {
	length := v.Length()
	if length <= 1e-9 {
		return Vec3{}, false
	}
	return Vec3{X: v.X / length, Y: v.Y / length, Z: v.Z / length}, true
}

// Color represents a linear/sRGB RGBA color with components in [0, 1].
type Color struct {
	R float32 `json:"r"`
	G float32 `json:"g"`
	B float32 `json:"b"`
	A float32 `json:"a"`
}

// RGBA constructs a Color from normalized floats in [0, 1].
func RGBA(r, g, b, a float32) Color {
	return Color{R: r, G: g, B: b, A: a}
}

// RGBA8 constructs a Color from 8-bit channel values [0, 255].
func RGBA8(r, g, b, a uint8) Color {
	return Color{
		R: float32(r) / 255.0,
		G: float32(g) / 255.0,
		B: float32(b) / 255.0,
		A: float32(a) / 255.0,
	}
}

// HexRGB constructs an opaque Color from 0xRRGGBB.
func HexRGB(hex uint32) Color {
	return RGBA8(uint8((hex>>16)&0xff), uint8((hex>>8)&0xff), uint8(hex&0xff), 0xff)
}

// WithAlpha returns a copy of c with alpha set to a.
func (c Color) WithAlpha(a float32) Color {
	c.A = a
	return c
}

// Lerp linearly interpolates between c and other by t.
func (c Color) Lerp(other Color, t float32) Color {
	return Color{
		R: c.R + (other.R-c.R)*t,
		G: c.G + (other.G-c.G)*t,
		B: c.B + (other.B-c.B)*t,
		A: c.A + (other.A-c.A)*t,
	}
}
