package geo3d

import (
	"math"
	"sort"

	"vibevalley.dev/vibevalley/kit/gfx/style"
)

// Mat4 is a column-major 4x4 matrix (m[col][row]) matching Three.js Matrix4.
type Mat4 [4][4]float64

// Mat4Identity returns the 4x4 identity matrix.
func Mat4Identity() Mat4 {
	return Mat4{
		{1, 0, 0, 0},
		{0, 1, 0, 0},
		{0, 0, 1, 0},
		{0, 0, 0, 1},
	}
}

// Mul multiplies a * b in column-major order.
func (a Mat4) Mul(b Mat4) Mat4 {
	var out Mat4
	for c := 0; c < 4; c++ {
		for r := 0; r < 4; r++ {
			out[c][r] = a[0][r]*b[c][0] + a[1][r]*b[c][1] + a[2][r]*b[c][2] + a[3][r]*b[c][3]
		}
	}
	return out
}

// TransformPoint applies m to a 3D point with perspective divide.
func (m Mat4) TransformPoint(v Vec3) (Vec3, float64) {
	x := m[0][0]*v.X + m[1][0]*v.Y + m[2][0]*v.Z + m[3][0]
	y := m[0][1]*v.X + m[1][1]*v.Y + m[2][1]*v.Z + m[3][1]
	z := m[0][2]*v.X + m[1][2]*v.Y + m[2][2]*v.Z + m[3][2]
	w := m[0][3]*v.X + m[1][3]*v.Y + m[2][3]*v.Z + m[3][3]
	if math.Abs(w) > 1e-12 {
		return Vec3{x / w, y / w, z / w}, w
	}
	return Vec3{x, y, z}, w
}

// Perspective builds a right-handed perspective projection matrix.
func Perspective(fovYRad, aspect, near, far float64) Mat4 {
	f := 1.0 / math.Tan(fovYRad*0.5)
	nf := 1.0 / (near - far)
	return Mat4{
		{f / aspect, 0, 0, 0},
		{0, f, 0, 0},
		{0, 0, (far + near) * nf, -1},
		{0, 0, (2 * far * near) * nf, 0},
	}
}

// LookAt builds a right-handed view matrix looking from eye to target.
func LookAt(eye, target, up Vec3) Mat4 {
	z := eye.Sub(target).Normalized()
	x := up.Cross(z).Normalized()
	y := z.Cross(x)
	return Mat4{
		{x.X, y.X, z.X, 0},
		{x.Y, y.Y, z.Y, 0},
		{x.Z, y.Z, z.Z, 0},
		{-x.Dot(eye), -y.Dot(eye), -z.Dot(eye), 1},
	}
}

// Translate builds a 3D translation matrix.
func Translate(x, y, z float64) Mat4 {
	m := Mat4Identity()
	m[3][0], m[3][1], m[3][2] = x, y, z
	return m
}

// RotateY builds a rotation matrix around the Y axis.
func RotateY(rad float64) Mat4 {
	c, s := math.Cos(rad), math.Sin(rad)
	return Mat4{
		{c, 0, -s, 0},
		{0, 1, 0, 0},
		{s, 0, c, 0},
		{0, 0, 0, 1},
	}
}

// RotateX builds a rotation matrix around the X axis.
func RotateX(rad float64) Mat4 {
	c, s := math.Cos(rad), math.Sin(rad)
	return Mat4{
		{1, 0, 0, 0},
		{0, c, s, 0},
		{0, -s, c, 0},
		{0, 0, 0, 1},
	}
}

// ProjectedTri is a depth-sorted screen-space shaded triangle ready for 2D vector or GPU rendering.
type ProjectedTri struct {
	Points [3][2]float64
	Depth  float64
	Shade  float64 // Lambertian lighting factor in [0.15, 1.0]
}

// ProjectMesh transforms g by mvp, performs backface culling and painter's algorithm depth sorting,
// and returns screen-space triangles mapped to viewport (width, height).
func ProjectMesh(g GeometryData, model, viewProj Mat4, lightDir Vec3, width, height float64) []ProjectedTri {
	mvp := viewProj.Mul(model)
	ld := lightDir.Normalized()
	getVert := func(idx uint32) Vec3 {
		base := int(idx) * 3
		if base+2 >= len(g.Positions) {
			return Vec3{}
		}
		return Vec3{float64(g.Positions[base]), float64(g.Positions[base+1]), float64(g.Positions[base+2])}
	}
	triCount := len(g.Positions) / 9
	indexed := len(g.Indices) >= 3
	if indexed {
		triCount = len(g.Indices) / 3
	}
	out := make([]ProjectedTri, 0, triCount)
	for t := 0; t < triCount; t++ {
		var i0, i1, i2 uint32
		if indexed {
			i0, i1, i2 = g.Indices[t*3], g.Indices[t*3+1], g.Indices[t*3+2]
		} else {
			i0, i1, i2 = uint32(t*3), uint32(t*3+1), uint32(t*3+2)
		}
		a, b, c := getVert(i0), getVert(i1), getVert(i2)
		wa, _ := model.TransformPoint(a)
		wb, _ := model.TransformPoint(b)
		wc, _ := model.TransformPoint(c)
		wn := wb.Sub(wa).Cross(wc.Sub(wa)).Normalized()

		pa, w0 := mvp.TransformPoint(a)
		pb, w1 := mvp.TransformPoint(b)
		pc, w2 := mvp.TransformPoint(c)
		if w0 <= 0 || w1 <= 0 || w2 <= 0 {
			continue
		}
		toScreen := func(p Vec3) [2]float64 {
			return [2]float64{(p.X*0.5 + 0.5) * width, (0.5 - p.Y*0.5) * height}
		}
		s0, s1, s2 := toScreen(pa), toScreen(pb), toScreen(pc)
		// Screen-space signed area backface cull (CCW front faces).
		area := (s1[0]-s0[0])*(s2[1]-s0[1]) - (s1[1]-s0[1])*(s2[0]-s0[0])
		if area >= 0 {
			continue
		}
		ndotl := math.Max(0.0, wn.Dot(ld))
		shade := 0.22 + 0.78*ndotl
		depth := (pa.Z + pb.Z + pc.Z) / 3.0
		out = append(out, ProjectedTri{
			Points: [3][2]float64{s0, s1, s2},
			Depth:  depth,
			Shade:  shade,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Depth > out[j].Depth
	})
	return out
}

// SampleSVGOutline parses an SVG path `d` into 2D polygon contour points for extrusion.
func SampleSVGOutline(d string, divisions int) [][2]float64 {
	if divisions < 2 {
		divisions = 8
	}
	ops := style.ParsePathData(d)
	var pts [][2]float64
	var cur [2]float64
	i := 0
	for i < len(ops) {
		op := ops[i]
		i++
		switch op {
		case style.PathVerbMove:
			if i+2 > len(ops) {
				return pts
			}
			cur = [2]float64{ops[i], ops[i+1]}
			pts = append(pts, cur)
			i += 2
		case style.PathVerbLine:
			if i+2 > len(ops) {
				return pts
			}
			cur = [2]float64{ops[i], ops[i+1]}
			pts = append(pts, cur)
			i += 2
		case style.PathVerbQuad:
			if i+4 > len(ops) {
				return pts
			}
			cx, cy, ex, ey := ops[i], ops[i+1], ops[i+2], ops[i+3]
			for k := 1; k <= divisions; k++ {
				t := float64(k) / float64(divisions)
				u := 1.0 - t
				pts = append(pts, [2]float64{u*u*cur[0] + 2*u*t*cx + t*t*ex, u*u*cur[1] + 2*u*t*cy + t*t*ey})
			}
			cur = [2]float64{ex, ey}
			i += 4
		case style.PathVerbCubic:
			if i+6 > len(ops) {
				return pts
			}
			ax, ay, bx, by, ex, ey := ops[i], ops[i+1], ops[i+2], ops[i+3], ops[i+4], ops[i+5]
			for k := 1; k <= divisions; k++ {
				t := float64(k) / float64(divisions)
				u := 1.0 - t
				x := u*u*u*cur[0] + 3*u*u*t*ax + 3*u*t*t*bx + t*t*t*ex
				y := u*u*u*cur[1] + 3*u*u*t*ay + 3*u*t*t*by + t*t*t*ey
				pts = append(pts, [2]float64{x, y})
			}
			cur = [2]float64{ex, ey}
			i += 6
		case style.PathVerbClose:
			return pts
		}
	}
	return pts
}
