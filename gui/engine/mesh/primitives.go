package mesh

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

// AddBox appends an axis-aligned 3D box spanning [x0..x1] x [y0..y1] x [z0..z1].
// Uses separate top/side colors for crisp Low-Poly readability.
func AddBox(m *Mesh, x0, y0, z0, x1, y1, z1 float32, topCol, sideCol math3d.ColorRGB) {
	AddBoxEx(m, x0, y0, z0, x1, y1, z1, topCol, sideCol, 1.0, 0.0)
}

// AddBoxEx appends a 3D box with explicit alpha and emissive strength.
func AddBoxEx(m *Mesh, x0, y0, z0, x1, y1, z1 float32, topCol, sideCol math3d.ColorRGB, alpha, emissive float32) {
	// Top (+Y)
	m.AddQuadEx(
		math3d.V3(x0, y1, z0),
		math3d.V3(x0, y1, z1),
		math3d.V3(x1, y1, z1),
		math3d.V3(x1, y1, z0),
		topCol, alpha, emissive, false,
	)
	// Front-right (+X)
	m.AddQuadEx(
		math3d.V3(x1, y0, z0),
		math3d.V3(x1, y1, z0),
		math3d.V3(x1, y1, z1),
		math3d.V3(x1, y0, z1),
		sideCol, alpha, emissive, false,
	)
	// Front-left (+Z)
	m.AddQuadEx(
		math3d.V3(x0, y0, z1),
		math3d.V3(x1, y0, z1),
		math3d.V3(x1, y1, z1),
		math3d.V3(x0, y1, z1),
		sideCol, alpha, emissive, false,
	)
	// Back-left (-X)
	m.AddQuadEx(
		math3d.V3(x0, y0, z1),
		math3d.V3(x0, y1, z1),
		math3d.V3(x0, y1, z0),
		math3d.V3(x0, y0, z0),
		sideCol, alpha, emissive, false,
	)
	// Back-right (-Z)
	m.AddQuadEx(
		math3d.V3(x1, y0, z0),
		math3d.V3(x0, y0, z0),
		math3d.V3(x0, y1, z0),
		math3d.V3(x1, y1, z0),
		sideCol, alpha, emissive, false,
	)
}

// AddPyramid appends a 4-sided pyramid centered at (cx, baseY, cz) with base radius r and height h.
func AddPyramid(m *Mesh, cx, baseY, cz, rx, rz, h float32, col math3d.ColorRGB) {
	apex := math3d.V3(cx, baseY+h, cz)
	p0 := math3d.V3(cx-rx, baseY, cz-rz)
	p1 := math3d.V3(cx-rx, baseY, cz+rz)
	p2 := math3d.V3(cx+rx, baseY, cz+rz)
	p3 := math3d.V3(cx+rx, baseY, cz-rz)
	m.AddTri(p0, p1, apex, col)
	m.AddTri(p1, p2, apex, col)
	m.AddTri(p2, p3, apex, col)
	m.AddTri(p3, p0, apex, col)
}

// AddGableRoof appends a traditional Jiangnan pitched gable roof running along Z
// (ridge along X=midX, eaves at x0 and x1, spanning z0..z1, rising from eaveY to ridgeY).
func AddGableRoof(m *Mesh, x0, z0, x1, z1, eaveY, ridgeY float32, roofCol, gableCol math3d.ColorRGB) {
	midX := 0.5 * (x0 + x1)
	// Left slope (-X facing)
	m.AddQuad(
		math3d.V3(x0, eaveY, z0),
		math3d.V3(x0, eaveY, z1),
		math3d.V3(midX, ridgeY, z1),
		math3d.V3(midX, ridgeY, z0),
		roofCol,
	)
	// Right slope (+X facing)
	m.AddQuad(
		math3d.V3(midX, ridgeY, z0),
		math3d.V3(midX, ridgeY, z1),
		math3d.V3(x1, eaveY, z1),
		math3d.V3(x1, eaveY, z0),
		roofCol,
	)
	// Front gable (+Z facing)
	m.AddTri(
		math3d.V3(x0, eaveY, z1),
		math3d.V3(x1, eaveY, z1),
		math3d.V3(midX, ridgeY, z1),
		gableCol,
	)
	// Back gable (-Z facing)
	m.AddTri(
		math3d.V3(x1, eaveY, z0),
		math3d.V3(x0, eaveY, z0),
		math3d.V3(midX, ridgeY, z0),
		gableCol,
	)
}

// AddCylinder appends a faceted vertical cylinder (Low-Poly prism) with `sides` faces.
func AddCylinder(m *Mesh, cx, y0, cz, rBottom, rTop, h float32, sides int, topCol, sideCol math3d.ColorRGB) {
	if sides < 3 {
		sides = 6
	}
	y1 := y0 + h
	step := 2.0 * math.Pi / float64(sides)
	topCenter := math3d.V3(cx, y1, cz)
	for i := 0; i < sides; i++ {
		a0 := float64(i) * step
		a1 := float64(i+1) * step
		c0, s0 := float32(math.Cos(a0)), float32(math.Sin(a0))
		c1, s1 := float32(math.Cos(a1)), float32(math.Sin(a1))

		b0 := math3d.V3(cx+c0*rBottom, y0, cz+s0*rBottom)
		b1 := math3d.V3(cx+c1*rBottom, y0, cz+s1*rBottom)
		t0 := math3d.V3(cx+c0*rTop, y1, cz+s0*rTop)
		t1 := math3d.V3(cx+c1*rTop, y1, cz+s1*rTop)

		m.AddQuad(b0, t0, t1, b1, sideCol)
		if rTop > 1e-4 {
			m.AddTri(topCenter, t1, t0, topCol)
		}
	}
}

// AddOctahedron appends a crisp Low-Poly diamond/foliage cluster centered at (cx, cy, cz).
func AddOctahedron(m *Mesh, cx, cy, cz, rx, ry, rz float32, col math3d.ColorRGB) {
	top := math3d.V3(cx, cy+ry, cz)
	bot := math3d.V3(cx, cy-ry, cz)
	p0 := math3d.V3(cx+rx, cy, cz)
	p1 := math3d.V3(cx, cy, cz+rz)
	p2 := math3d.V3(cx-rx, cy, cz)
	p3 := math3d.V3(cx, cy, cz-rz)

	// Upper 4 faces
	m.AddTri(p0, top, p1, col)
	m.AddTri(p1, top, p2, col)
	m.AddTri(p2, top, p3, col)
	m.AddTri(p3, top, p0, col)
	// Lower 4 faces
	m.AddTri(p1, bot, p0, col)
	m.AddTri(p2, bot, p1, col)
	m.AddTri(p3, bot, p2, col)
	m.AddTri(p0, bot, p3, col)
}
