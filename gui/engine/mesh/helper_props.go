package mesh

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

// The grip is the local origin. Two-handed props span the two palms.
func buildParcel() *Mesh {
	m := New("parcel")
	rgb := math3d.HexRGB
	kraft, twine := rgb(0xE69F53), rgb(0x833B24)
	AddBox(m, -.204, -.069, -.114, .204, .152, .163, kraft, kraft.Mul(.84))
	AddBox(m, -.028, -.073, -.119, .028, .158, .169, twine, twine)
	AddBox(m, -.208, -.072, -.008, .208, .159, .04, twine, twine)
	AddBox(m, .065, -.02, .163, .177, .087, .17, rgb(0xFFF2D3), rgb(0xFFE5B7))
	return m
}

func buildBook() *Mesh {
	m := New("thread_bound_book")
	v, rgb := math3d.V3, math3d.HexRGB
	cover, paper, ink := rgb(0x31476C), rgb(0xFFE8AE), rgb(0xAE7345)
	for _, side := range []float32{-1, 1} {
		x := side * .243
		page := func(x, y, z float32) math3d.Vec3 { return v(x, side*x*.24+y, z) }
		a, b := min(x, 0), max(x, 0)
		m.AddQuad(page(a, 0, -.124), page(b, 0, -.124), page(b, 0, .124), page(a, 0, .124), cover)
		m.AddQuad(page(a, 0, .124), page(b, 0, .124), page(b, .047, .124), page(a, .047, .124), paper.Mul(.8))
		m.AddQuad(page(b, 0, -.124), page(a, 0, -.124), page(a, .047, -.124), page(b, .047, -.124), cover)
		m.AddQuadEx(page(x, 0, -.124), page(x, 0, .124), page(x, .047, .124), page(x, .047, -.124), paper.Mul(.9), 1, 0, true)
		// Inlay the columns into the page. Separate decals would sort
		// behind the paper as the reader turns towards the camera.
		strip := func(l, r, z0, z1 float32, c math3d.ColorRGB) {
			m.AddQuadEx(page(a+l, .047, z0), page(a+l, .047, z1), page(a+r, .047, z1), page(a+r, .047, z0), c, 1, .28, false)
		}
		strip(0, .243, -.124, -.087, paper)
		strip(0, .243, .087, .124, paper)
		edge := float32(0)
		for j := range 3 {
			col := .047 + .063*float32(j)
			strip(edge, col, -.087, .087, paper)
			strip(col, col+.018, -.087, .087, ink)
			edge = col + .018
		}
		strip(edge, .243, -.087, .087, paper)
	}
	AddBox(m, -.017, .012, .118, .017, .057, .182, rgb(0xEB5435), rgb(0xEB5435))
	return m
}

func buildTerminal() *Mesh {
	m := New("portable_terminal")
	v, rgb := math3d.V3, math3d.HexRGB
	body, glass := rgb(0x1B263D), rgb(0x205869)
	// Keep the bezel in the same plane as the display.
	tile := func(l, r, z0, z1 float32, c math3d.ColorRGB, glow float32) {
		m.AddQuadEx(v(l, .033, z0), v(l, .033, z1), v(r, .033, z1), v(r, .033, z0), c, 1, glow, false)
	}
	tile(-.239, -.201, -.115, .115, body, 0)
	tile(.201, .239, -.115, .115, body, 0)
	tile(-.201, .201, -.115, -.087, body, 0)
	tile(-.201, .201, .087, .115, body, 0)
	for i, w := range []float32{.152, .241, .11} {
		z := .058 - float32(i)*.058
		tile(-.201, .201, z-.029, z-.014, glass, .45)
		tile(-.201, w-.201, z-.014, z+.014, rgb(0x52FFEB), .98)
		tile(w-.201, .201, z-.014, z+.014, glass, .45)
		tile(-.201, .201, z+.014, z+.029, glass, .45)
	}
	for _, z := range []float32{-.115, .115} {
		m.AddQuadEx(v(-.239, -.03, z), v(.239, -.03, z), v(.239, .033, z), v(-.239, .033, z), body, 1, 0, true)
	}
	for _, x := range []float32{-.239, .239} {
		m.AddQuadEx(v(x, -.03, -.115), v(x, .033, -.115), v(x, .033, .115), v(x, -.03, .115), body, 1, 0, true)
	}
	return m
}

// Model the liquid and rim as adjacent polygons rather than overlapping
// cylinder caps, which would interleave during per-face depth sorting.
func vessel(m *Mesh, y0, y1, bottom, rim float32, shell, edge, liquid math3d.ColorRGB) {
	v := math3d.V3
	for j := range 8 {
		point := func(i int, r, y float32) math3d.Vec3 { return v(r, y, 0).RotateY(float32(i) * math.Pi / 4) }
		a, b := point(j, rim, y1), point(j+1, rim, y1)
		c, d := point(j+1, .80*rim, y1), point(j, .80*rim, y1)
		m.AddQuad(point(j, bottom, y0), point(j+1, bottom, y0), b, a, shell)
		m.AddQuad(a, b, c, d, edge)
		m.AddTriEx(d, c, v(0, y1, 0), liquid, 1, .32, false)
	}
}

func buildWateringCan() *Mesh {
	m := New("celadon_watering_can")
	v, rgb := math3d.V3, math3d.HexRGB
	tin, brass := rgb(0x4BC9B2), rgb(0xFFB750)
	vessel(m, -.103, .144, .185, .173, tin, brass, rgb(0x1A607D))
	for _, side := range []float32{-1, 1} {
		AddBox(m, side*.195-.023, -.021, -.033, side*.195+.023, .032, .035, brass, brass)
	}
	for i := range 4 {
		side := func(j int) math3d.Vec3 {
			return [...]math3d.Vec3{v(-.04, .04, 0), v(.04, .04, 0), v(.04, -.04, 0), v(-.04, -.04, 0)}[j%4]
		}
		from, to := v(0, -.025, .125), v(0, .115, .376)
		a, b := side(i), side(i+1)
		m.AddQuadEx(from.Add(a), to.Add(a), to.Add(b), from.Add(b), tin, 1, 0, true)
	}
	AddBox(m, -.064, .065, .362, .064, .158, .416, brass, brass)
	return m
}

func buildTeacup() *Mesh {
	m := New("tea")
	rgb := math3d.HexRGB
	vessel(m, -.067, .073, .059, .084, rgb(0xDCEFE2), rgb(0xFFFBDA), rgb(0xAF5A1F))
	return m
}
