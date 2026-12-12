package engine

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/mesh"
	"vibevalley.dev/vibevalley/gui/engine/render"
)

const (
	wheelSpeed   = .42
	wheelBuckets = 16
	pumpZ        = 2.65
)

// The wheel turns about the local X axis. Both rims share the same mortises,
// with one thick spoke for every other bucket.
func buildMillWheel() *mesh.Mesh {
	m := mesh.New("waterwheel")
	v, rgb := math3d.V3, math3d.HexRGB
	oak, iron, bronze := rgb(0xB76732), rgb(0x553E39), rgb(0xFFD17A)
	point := func(x, r float32, angle float64) math3d.Vec3 {
		s, c := math.Sincos(angle)
		return v(x, r*float32(c), r*float32(s))
	}
	for i := range wheelBuckets {
		a, b := float64(i)*2*math.Pi/wheelBuckets, float64(i+1)*2*math.Pi/wheelBuckets
		trim := oak.Mul(1.07 + .105*float32(i%2))
		// The camera always sees the positive end of the axle.
		ring := func(x, r0, r1 float32, col math3d.ColorRGB) {
			m.AddQuad(point(x, r0, a), point(x, r1, a), point(x, r1, b), point(x, r0, b), col)
		}
		barrel := func(x0, x1, r float32, col math3d.ColorRGB) {
			m.AddQuad(point(x0, r, a), point(x0, r, b), point(x1, r, b), point(x1, r, a), col)
		}
		for _, x := range []float32{-.386, .386} {
			p, q := x-.065, x+.065
			ring(q, .916, 1.075, trim)
			barrel(p, q, 1.075, rgb(0xDA944D))
			barrel(q, p, .916, oak.Mul(.65))
			if i%2 == 0 {
				// Square-section radial struts let the sky show through the wheel.
				strut := func(x float32, sign float64) (math3d.Vec3, math3d.Vec3) {
					return point(x, .18, a+.25*sign), point(x, .966, a+.061*sign)
				}
				r, s := strut(x+.049, -1)
				t, u := strut(x+.049, 1)
				j, k := strut(x-.049, -1)
				l, n := strut(x-.049, 1)
				m.AddQuad(r, s, u, t, oak.Mul(1.13))
				m.AddQuad(j, k, s, r, oak.Mul(.72))
				m.AddQuad(t, u, n, l, oak.Mul(.82))
			}
		}
		ring(.458, .962, 1.033, iron)
		ring(.465, 1.018, 1.038, bronze)
		hub := point(.483, .992, a)
		mesh.AddOctahedron(m, hub.X, hub.Y, hub.Z, .024, .049, .049, bronze)
		// Angled scoop, pale outer lip and a darker submerged end grain.
		for j := range 2 {
			left, right := float32(j-1)*.45, float32(j)*.45
			m.AddQuadEx(point(left, 1.01, a), point(right, 1.01, a), point(right, 1.224, a+.077), point(left, 1.224, a+.077), trim, 1, 0, true)
			m.AddQuad(point(left, 1.224, a+.077), point(right, 1.224, a+.077), point(right, 1.224, a+.022), point(left, 1.224, a+.022), bronze)
		}
		m.AddQuad(point(.45, 1.01, a-.052), point(.45, 1.224, a+.022), point(.45, 1.224, a+.077), point(.45, 1.01, a), oak.Mul(.63))
		barrel(-.49, .49, .266, trim)
		ring(.492, .182, .268, iron)
		ring(.5, .128, .188, bronze)
		barrel(.5, .62, .132, rgb(0x95633F))
	}
	return m
}

func (s *Surface) turnWheel(t float32) {
	sn, cs := math.Sincos(float64(t) * wheelSpeed)
	rotate := func(v math3d.Vec3) math3d.Vec3 {
		return math3d.V3(v.X, v.Y*float32(cs)-v.Z*float32(sn), v.Z*float32(cs)+v.Y*float32(sn))
	}
	for i, f := range s.wheel.Faces {
		dst := &s.rotor.Faces[i]
		for j := range f.Count {
			dst.V[j] = rotate(f.V[j])
		}
		dst.Normal = rotate(f.Normal)
	}
}

// The pillars and dock overlap the moving water and need depth sorting with the wheel.
func buildWaterworks() *mesh.Mesh {
	m := mesh.New("cooling_loop")
	rgb := math3d.HexRGB
	stone, iron, copper, brass := rgb(0xAAABA5), rgb(0x474D58), rgb(0xC16B39), rgb(0xF0B671)
	box := func(x, y, z, w, h, d float32, c math3d.ColorRGB) {
		mesh.AddBox(m, x-w/2, y, z-d/2, x+w/2, y+h, z+d/2, c, c.Mul(.86))
	}
	// Waterline on the visible retaining wall, down to the lowest trough.
	v := math3d.V3
	for i := range WorldSize {
		z := float32(i)
		face := func(lo, hi float32, c math3d.ColorRGB) {
			m.AddQuad(v(7, lo, z+.002), v(7, hi, z+.002), v(7, hi, z+.998), v(7, lo, z+.998), c)
		}
		face(-.123, -.021, rgb(0x446966))
		face(-.021, .049, rgb(0x789185).Mul(1-.081*float32(i%3)))
		face(.049, .088, rgb(0xA9AE9B))
	}
	for _, x := range []float32{7.28, 8.72} {
		box(x, -.12, 2, .446, .238, .635, stone.Mul(.75))
		box(x, .101, 2, .472, .088, .652, stone)
		box(x, .18, 2, .263, .792, .345, rgb(0x875337))
		box(x, .203, 2, .309, .087, .423, iron)
		box(x, .897, 2, .367, .163, .494, iron)
		box(x, 1.066, 2, .351, .148, .459, iron)
		box(x, 1.214, 2, .374, .056, .475, brass)
		// Front and back braces triangulate the bearing against the pier.
		for _, side := range []float32{-1, 1} {
			base := v(x, .102, 2+side*.57)
			top := v(x, .95, 2+side*.041)
			dx, dz := v(.067, 0, 0), v(0, 0, .091)
			m.AddQuad(base.Add(dx).Sub(dz), top.Add(dx).Sub(dz), top.Add(dx).Add(dz), base.Add(dx).Add(dz), rgb(0xAC6A3A))
			m.AddQuad(base.Sub(dx).Add(dz), base.Add(dx).Add(dz), top.Add(dx).Add(dz), top.Sub(dx).Add(dz), rgb(0xB67A45))
			box(x, .021, base.Z, .225, .182, .243, iron)
		}
		mesh.AddOctahedron(m, x, 1.091, 2.253, .083, .069, .025, brass)
	}
	box(8, 1.012, 2, 1.76, .141, .14, brass)
	for i := range 8 {
		p := func(x, r float32, j int) math3d.Vec3 {
			sn, cs := math.Sincos(float64(j) * math.Pi / 4)
			return v(x, 1.084+r*float32(cs), 2+r*float32(sn))
		}
		m.AddQuad(p(8.9, .18, i), p(8.9, .18, i+1), p(8.988, .18, i+1), p(8.988, .18, i), copper)
		m.AddQuad(p(8.991, .096, i), p(8.991, .18, i), p(8.991, .18, i+1), p(8.991, .096, i+1), brass)
		m.AddTri(v(8.996, 1.084, 2), p(8.996, .096, i), p(8.996, .096, i+1), iron)
	}
	// The return lines pass under the bearing into the cooling cabinet.
	for i, z := range []float32{1.865, 2.135} {
		mesh.AddCylinder(m, 8.96, .212, z, .066, .066, .723, 8, copper, copper)
		for _, y := range []float32{.235, .648, .824} {
			mesh.AddCylinder(m, 8.96, y, z, .082, .082, .068, 8, brass, brass)
		}
		x := 9.14 - .17*float32(i)
		end := pumpZ - .14 + .28*float32(i)
		box((8.96+x)/2, .173, z, x-8.96+.12, .114, .12, copper)
		box(x, .173, (z+end)/2, .12, .114, end-z, copper)
		box((x+9.31)/2, .173, end, 9.31-x, .114, .12, copper)
		box(x, .154, end, .144, .15, .153, brass)
	}
	// Split the top plate into strips around the recessed louvers. A single
	// broad quad here would overpaint vents lying behind its midpoint.
	box(9.55, .036, pumpZ, .62, .09, .702, iron.Mul(.68))
	m.AddQuad(v(9.27, .12, pumpZ+.32), v(9.83, .12, pumpZ+.32), v(9.83, .563, pumpZ+.32), v(9.27, .563, pumpZ+.32), iron)
	m.AddQuad(v(9.83, .12, pumpZ-.32), v(9.83, .563, pumpZ-.32), v(9.83, .563, pumpZ+.32), v(9.83, .12, pumpZ+.32), iron)
	top := func(x0, x1, z0, z1 float32, col math3d.ColorRGB) {
		m.AddQuad(v(x0, .563, pumpZ+z0), v(x0, .563, pumpZ+z1), v(x1, .563, pumpZ+z1), v(x1, .563, pumpZ+z0), col)
	}
	top(9.27, 9.83, -.32, -.207, brass)
	top(9.27, 9.83, .207, .32, brass)
	for i := range 4 {
		x := 9.27 + float32(i)*.14
		top(x, x+.039, -.207, .207, brass)
		top(x+.039, x+.101, -.207, .207, iron)
		top(x+.101, x+.14, -.207, .207, brass)
		box(9.844, .174+.087*float32(i), pumpZ, .032, .038, .471, rgb(0x232C3B))
	}
	for i := range 3 {
		y := .191 + .113*float32(i)
		mesh.AddBoxEx(m, 9.4, y, pumpZ+.323, 9.72, y+.051, pumpZ+.34, rgb(0x61F4F2), rgb(0x55D3E4), 1, .97)
	}
	// Wooden landing against the left bank.
	for i := range 6 {
		z := 11.98 + .28*float32(i)
		box(6.99, .015, z, 1.02, .10, .26, rgb(0xCD9153).Mul(1-.064*float32(i%3)))
		for _, x := range []float32{6.61, 7.36} {
			mesh.AddOctahedron(m, x, .115, z, .031, .013, .031, iron)
		}
	}
	// Split each mooring post into timber, a dark tie and a brass cap.
	for _, z := range []float32{11.9, 13.45} {
		mesh.AddCylinder(m, 7.4, -.16, z, .111, .097, .47, 8, stone, rgb(0x795337))
		mesh.AddCylinder(m, 7.4, .185, z, .118, .118, .075, 8, iron, iron)
		mesh.AddCylinder(m, 7.4, .28, z, .118, .109, .092, 8, brass, brass)
	}
	for _, p := range [][3]float32{{7.37, 4.72, .235}, {7.61, 4.92, .14}, {7.24, 4.35, .16}, {8.54, 10.58, .25}, {8.78, 10.26, .145}, {8.35, 10.93, .18}, {8.63, 14.47, .175}} {
		// Cut a wedge out of each lily pad, with a light folded edge.
		x, z, r := p[0], p[1], p[2]
		center := math3d.V3(x, -.018, z)
		point := func(i int) math3d.Vec3 { return center.Add(math3d.V3(r, .025, 0).RotateY(float32(i)*math.Pi/4 + z)) }
		for i := range 7 {
			m.AddTri(center, point(i), point(i+1), rgb(0x81B852).Mul(.92+float32(i%3)*.08))
		}
		if r > .22 {
			for i := range 5 {
				v := math3d.V3(.065, .105, 0).RotateY(float32(i) * 2 * math.Pi / 5).Add(center)
				mesh.AddOctahedron(m, v.X, v.Y, v.Z, .059, .081, .061, rgb(0xFFA8BB))
			}
			mesh.AddOctahedron(m, x, .152, z, .052, .05, .052, rgb(0xFFCD65))
		}
	}
	// Faceted reed clusters on the waterline, kept clear of the pier.
	for _, pos := range [][2]float32{{7.11, 5.3}, {8.86, 13.8}, {7.09, 11.3}} {
		for j := range 7 {
			x := pos[0] + .08*float32(j%3-1)
			z := pos[1] + .15*float32(j-3)
			h := .38 + .11*float32((j*5)%4)
			v := math3d.V3
			tip := v(x+.15*float32(j%3-1), h, z+.08)
			m.AddTriEx(v(x-.075, -.12, z), v(x+.075, -.12, z), tip, rgb(0x8EAF3D), 1, 0, true)
			if j%3 == 0 {
				mesh.AddOctahedron(m, tip.X, h, tip.Z, .055, .16, .055, rgb(0xE9BD54))
			}
		}
	}
	return m
}

// The lip of a paddle throws a short fan of foam as it leaves the water.
// Stagger flecks by bucket pitch. Height, spread and fade share one phase.
func (s *Surface) submitSpray(w *World, ox, oy float32, mood render.Mood) {
	v := math3d.V3
	for i := range 16 {
		phase := float64(w.SimTime)*wheelSpeed*wheelBuckets/(2*math.Pi) + float64(i)*.47
		t := float32(phase - math.Floor(phase))
		x := 7.51 + .068*float32(i*7%15) + float32(i%3-1)*t*.088
		z := 2.25 + .17*float32(i%3) + .58*t
		y := w.Water.HeightAt(x, z)
		if i%3 == 0 {
			y += .55 * t * (1 - t)
		}
		r := .029 + .049*t
		s.Renderer.SubmitQuadUp(v(x-r, y, z+r), v(x+.025, y, z+.025), v(x+r, y, z-r), v(x-.025, y, z-.025), math3d.HexRGB(0xCBFFEB), .82*(1-t), .62, render.LayerGlint, s.Camera, ox, oy, mood)
	}
}
