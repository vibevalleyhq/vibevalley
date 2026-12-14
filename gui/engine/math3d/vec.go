// Package math3d provides 3D vector/matrix math, color utilities, and isometric
// orthographic projection for VibeValley's Low-Poly 3D engine.
package math3d

import (
	"math"

	"github.com/egoist/mygo/style"
)

// Vec2 represents a 2D point or vector in screen/plane coordinates.
type Vec2 struct {
	X, Y float32
}

// Vec3 represents a 3D point or vector in right-handed world space:
// X increases to the front-right, Y is vertical elevation (up), Z increases to the front-left.
type Vec3 struct {
	X, Y, Z float32
}

// V3 constructs a Vec3.
func V3(x, y, z float32) Vec3 {
	return Vec3{X: x, Y: y, Z: z}
}

func (v Vec3) Add(o Vec3) Vec3 { return Vec3{X: v.X + o.X, Y: v.Y + o.Y, Z: v.Z + o.Z} }
func (v Vec3) Sub(o Vec3) Vec3 { return Vec3{X: v.X - o.X, Y: v.Y - o.Y, Z: v.Z - o.Z} }
func (v Vec3) Mul(s float32) Vec3 {
	return Vec3{X: v.X * s, Y: v.Y * s, Z: v.Z * s}
}
func (v Vec3) MulVec(o Vec3) Vec3 {
	return Vec3{X: v.X * o.X, Y: v.Y * o.Y, Z: v.Z * o.Z}
}

func (v Vec3) Dot(o Vec3) float32 {
	return v.X*o.X + v.Y*o.Y + v.Z*o.Z
}

func (v Vec3) Cross(o Vec3) Vec3 {
	return Vec3{
		X: v.Y*o.Z - v.Z*o.Y,
		Y: v.Z*o.X - v.X*o.Z,
		Z: v.X*o.Y - v.Y*o.X,
	}
}

func (v Vec3) LenSq() float32 {
	return v.X*v.X + v.Y*v.Y + v.Z*v.Z
}

func (v Vec3) Len() float32 {
	return float32(math.Sqrt(float64(v.LenSq())))
}

func (v Vec3) Normalize() Vec3 {
	l := v.Len()
	if l < 1e-6 {
		return Vec3{}
	}
	inv := 1.0 / l
	return Vec3{X: v.X * inv, Y: v.Y * inv, Z: v.Z * inv}
}

func (v Vec3) Lerp(o Vec3, t float32) Vec3 {
	return Vec3{
		X: v.X + (o.X-v.X)*t,
		Y: v.Y + (o.Y-v.Y)*t,
		Z: v.Z + (o.Z-v.Z)*t,
	}
}

// RotateY rotates v around the vertical Y axis by angleRad radians.
func (v Vec3) RotateY(angleRad float32) Vec3 {
	if angleRad == 0 {
		return v
	}
	c := float32(math.Cos(float64(angleRad)))
	s := float32(math.Sin(float64(angleRad)))
	return Vec3{
		X: v.X*c + v.Z*s,
		Y: v.Y,
		Z: -v.X*s + v.Z*c,
	}
}

// Transform maps local to world coordinates in scale, pitch, yaw, translation
// order. Pitch is around local +X, so a joint can nod in any heading.
type Transform struct {
	Pos   Vec3
	Scale Vec3
	Yaw   float32 // radians around +Y
	Pitch float32 // radians around +X
}

// IdentityTransform returns an unscaled, unrotated transform at the origin.
func IdentityTransform() Transform {
	return Transform{Scale: Vec3{X: 1, Y: 1, Z: 1}}
}

// Apply transforms a local-space point into world space.
func (t Transform) Apply(p Vec3) Vec3 {
	sx, sy, sz := t.Scale.X, t.Scale.Y, t.Scale.Z
	if sx == 0 && sy == 0 && sz == 0 {
		sx, sy, sz = 1, 1, 1
	}
	scaled := Vec3{X: p.X * sx, Y: p.Y * sy, Z: p.Z * sz}
	return t.ApplyNormal(scaled).Add(t.Pos)
}

// ApplyNormal rotates a local direction without translating it.
func (t Transform) ApplyNormal(n Vec3) Vec3 {
	if t.Pitch != 0 {
		s, c := math.Sincos(float64(t.Pitch))
		n.Y, n.Z = n.Y*float32(c)-n.Z*float32(s), n.Y*float32(s)+n.Z*float32(c)
	}
	return n.RotateY(t.Yaw)
}

// AABB is an axis-aligned 3D bounding box.
type AABB struct {
	Min Vec3
	Max Vec3
}

// EmptyAABB returns an inverted AABB ready for Expand calls.
func EmptyAABB() AABB {
	inf := float32(math.MaxFloat32)
	return AABB{
		Min: Vec3{X: inf, Y: inf, Z: inf},
		Max: Vec3{X: -inf, Y: -inf, Z: -inf},
	}
}

// Expand grows the bounding box to include p.
func (b *AABB) Expand(p Vec3) {
	if p.X < b.Min.X {
		b.Min.X = p.X
	}
	if p.Y < b.Min.Y {
		b.Min.Y = p.Y
	}
	if p.Z < b.Min.Z {
		b.Min.Z = p.Z
	}
	if p.X > b.Max.X {
		b.Max.X = p.X
	}
	if p.Y > b.Max.Y {
		b.Max.Y = p.Y
	}
	if p.Z > b.Max.Z {
		b.Max.Z = p.Z
	}
}

// ContainsXZ reports whether (x, z) lies inside the horizontal footprint of the box.
func (b AABB) ContainsXZ(x, z float32) bool {
	return x >= b.Min.X && x <= b.Max.X && z >= b.Min.Z && z <= b.Max.Z
}

// ColorRGB stores linear-friendly RGB floats in [0, 1].
type ColorRGB struct {
	R, G, B float32
}

// HexRGB converts a 0xRRGGBB integer to ColorRGB.
func HexRGB(hex uint32) ColorRGB {
	return ColorRGB{
		R: float32((hex>>16)&0xFF) / 255.0,
		G: float32((hex>>8)&0xFF) / 255.0,
		B: float32(hex&0xFF) / 255.0,
	}
}

// Mix linearly interpolates between c and other by t in [0, 1].
func (c ColorRGB) Mix(other ColorRGB, t float32) ColorRGB {
	t = Clamp01(t)
	return ColorRGB{
		R: c.R + (other.R-c.R)*t,
		G: c.G + (other.G-c.G)*t,
		B: c.B + (other.B-c.B)*t,
	}
}

// Mul scales RGB channels by s.
func (c ColorRGB) Mul(s float32) ColorRGB {
	return ColorRGB{R: c.R * s, G: c.G * s, B: c.B * s}
}

// MulColor multiplies channels component-wise.
func (c ColorRGB) MulColor(o ColorRGB) ColorRGB {
	return ColorRGB{R: c.R * o.R, G: c.G * o.G, B: c.B * o.B}
}

// Add adds two colors component-wise.
func (c ColorRGB) Add(o ColorRGB) ColorRGB {
	return ColorRGB{R: c.R + o.R, G: c.G + o.G, B: c.B + o.B}
}

// ToStyleColor converts ColorRGB + alpha [0, 1] into a mygo style.Color.
func (c ColorRGB) ToStyleColor(alpha float32) style.Color {
	r := uint8(Clamp01(c.R)*255.0 + 0.5)
	g := uint8(Clamp01(c.G)*255.0 + 0.5)
	b := uint8(Clamp01(c.B)*255.0 + 0.5)
	return style.RGBA(r, g, b, Clamp01(alpha))
}

// Clamp restricts v to [lo, hi].
func Clamp(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Clamp01 restricts v to [0, 1].
func Clamp01(v float32) float32 {
	return Clamp(v, 0, 1)
}
