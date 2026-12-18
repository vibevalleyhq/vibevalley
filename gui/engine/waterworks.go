package engine

import (
	"image"
	"math"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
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
	oak, iron, bronze := rgb(0xB6642B), rgb(0x5C3832), rgb(0xFFC365)
	point := func(x, r float32, angle float64) math3d.Vec3 {
		s, c := math.Sincos(angle)
		return v(x, r*float32(c), r*float32(s))
	}
	for i := range wheelBuckets {
		a, b := float64(i)*2*math.Pi/wheelBuckets, float64(i+1)*2*math.Pi/wheelBuckets
		trim := oak.Mul(.91 + .104*float32(i%3))
		// The camera always sees the positive end of the axle.
		const halfStrap = .066
		strip := func(x, r0, r1 float32, lo, hi float64, col math3d.ColorRGB) {
			m.AddQuad(point(x, r0, lo), point(x, r1, lo), point(x, r1, hi), point(x, r0, hi), col)
		}
		barrel := func(x0, x1, r float32, lo, hi float64, col math3d.ColorRGB) {
			m.AddQuad(point(x0, r, lo), point(x0, r, hi), point(x1, r, hi), point(x1, r, lo), col)
		}
		for _, x := range []float32{-.386, .386} {
			p, q := x-.065, x+.065
			if x < 0 {
				strip(q, .916, 1.075, a, b, trim)
				barrel(p, q, 1.075, a, b, rgb(0xDA944D))
				barrel(q, p, .916, a, b, oak.Mul(.65))
			} else {
				barrel(p, q, 1.075, a+halfStrap, b-halfStrap, rgb(0xDA944D))
				barrel(q, p, .916, a+halfStrap, b-halfStrap, oak.Mul(.65))
				barrel(p, .469, 1.164, a-halfStrap, a+halfStrap, bronze)
				barrel(.469, p, .903, a-halfStrap, a+halfStrap, rgb(0xAE612F))
			}
			if i%2 == 0 {
				// Square-section radial struts let the sky show through the wheel.
				strut := func(x float32, sign float64) (math3d.Vec3, math3d.Vec3) {
					return point(x, .18, a+.25*sign), point(x, .966, a+.061*sign)
				}
				r, s := strut(x+.049, -1)
				t, u := strut(x+.049, 1)
				j, k := strut(x-.049, -1)
				l, n := strut(x-.049, 1)
				if x > 0 {
					// A chamfer catches the sun along the exposed spoke.
					bevel := v(.018, 0, 0)
					p, q := r.Lerp(t, .22).Add(bevel), s.Lerp(u, .22).Add(bevel)
					m.AddQuad(r, s, q, p, rgb(0xEEAD63))
					m.AddQuad(p, q, u, t, oak.Mul(1.24))
				} else {
					m.AddQuad(r, s, u, t, oak.Mul(1.08))
				}
				m.AddQuad(j, k, s, r, oak.Mul(.72))
				m.AddQuad(t, u, n, l, oak.Mul(.82))
			}
		}
		// Cut the timber band at each strap so the moving hardware
		// cannot sort behind a long face halfway round the rim.
		strip(.452, .916, .968, a+halfStrap, b-halfStrap, trim)
		strip(.452, .968, 1.036, a+halfStrap, b-halfStrap, iron)
		strip(.452, 1.036, 1.075, a+halfStrap, b-halfStrap, rgb(0xE5974E))
		strip(.469, .903, 1.047, a-halfStrap, a+halfStrap, rgb(0xE8983E))
		strip(.469, 1.047, 1.164, a-halfStrap, a+halfStrap, bronze)
		// Split the rivet across its polished edge. The underside
		// is buried in the strap and needs no faces.
		for _, r := range []float32{.986, 1.103} {
			lo, hi := point(.504, r-.034, a), point(.504, r+.034, a)
			m.AddTri(lo, hi, point(.514, r, a+.036), iron)
			m.AddTri(lo, point(.514, r, a-.036), hi, rgb(0xFFF0AA))
		}
		// Angled scoop, pale outer lip and a darker submerged end grain.
		for j := range 2 {
			left, right := float32(j-1)*.45, float32(j)*.45
			m.AddQuadEx(point(left, 1.01, a), point(right, 1.01, a), point(right, 1.224, a+.077), point(left, 1.224, a+.077), trim.Mul(.89+.22*float32(j)), 1, 0, true)
			m.AddQuad(point(left, 1.224, a+.077), point(right, 1.224, a+.077), point(right, 1.224, a+.022), point(left, 1.224, a+.022), bronze)
		}
		m.AddQuad(point(.45, 1.01, a-.052), point(.45, 1.224, a+.022), point(.45, 1.224, a+.077), point(.45, 1.01, a), oak.Mul(.63))
		barrel(-.49, .49, .266, a, b, trim)
		strip(.492, .182, .268, a, b, iron)
		strip(.5, .128, .188, a, b, bronze)
		barrel(.5, .62, .132, a, b, rgb(0x95633F))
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
		// The mortised wooden cap sits proud of its bronze surround.
		box(x, 1.27, 2, .286, .018, .352, copper)
		for _, side := range []float32{-1, 1} {
			z := 2 + side*.109
			m.AddQuad(v(x-.098, 1.29, z-.02), v(x-.098, 1.29, z+.02), v(x+.098, 1.29, z+.012), v(x+.098, 1.29, z-.012), rgb(0xA85E31))
		}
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
	// An inset iron bearing and a chamfered bronze retaining ring.
	for i := range 12 {
		p := func(x, r float32, j int) math3d.Vec3 {
			sn, cs := math.Sincos(float64(j) * math.Pi / 6)
			return v(x, 1.084+r*float32(cs), 2+r*float32(sn))
		}
		m.AddQuad(p(8.9, .186, i), p(8.9, .186, i+1), p(8.979, .186, i+1), p(8.979, .186, i), copper)
		m.AddQuad(p(8.979, .186, i), p(8.979, .186, i+1), p(9.013, .159, i+1), p(9.013, .159, i), rgb(0xFFDA89))
		m.AddQuad(p(9.013, .107, i), p(9.013, .159, i), p(9.013, .159, i+1), p(9.013, .107, i+1), brass)
		m.AddTri(v(9.027, 1.084, 2), p(9.013, .107, i), p(9.013, .107, i+1), iron)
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

// Lichen-covered stone revetments and two landings connect the yard to the river.
func buildWaterfront() *mesh.Mesh {
	m := mesh.New("river_steps")
	v, c := math3d.V3, math3d.HexRGB
	for side := range 2 {
		pt := func(x, y, z float32) math3d.Vec3 {
			if side == 0 {
				return v(x, y, z)
			}
			return v(z, y, x)
		}
		box := func(x0, y0, z0, x1, y1, z1 float32, top, wall math3d.ColorRGB) {
			a, b := pt(x0, y0, z0), pt(x1, y1, z1)
			mesh.AddBox(m, a.X, a.Y, a.Z, b.X, b.Y, b.Z, top, wall)
		}
		// The two short crossings land at the tea steps and pavilion respectively.
		landing, boards := float32(14.22), 14
		if side == 1 {
			landing, boards = 13.5, 8
		}
		far := .22 - .15*float32(boards)
		for j := range boards {
			z := float32(j)*.15 + far
			y := .225 - .125*float32(j)/float32(boards)
			box(landing-.45, y-.12, z, landing+.45, y, z+.145, c(0xe2a663).Mul(.9+.09*float32(j%2)), c(0x865332))
		}
		for _, x := range []float32{landing - .43, landing + .43} {
			for _, z := range []float32{far + .1, -.1} {
				box(x-.055, -.17, z-.055, x+.055, .55, z+.055, c(0xcfa16c), c(0x844627))
				box(x-.06, .49, z-.06, x+.06, .53, z+.06, c(0xd89648), c(0xe7be73))
			}
			box(x-.036, .355, far+.05, x+.036, .43, -.04, c(0xc88a45), c(0x995326))
		}
		for i := range 32 {
			if side == 0 && i >= 14 && i < 18 {
				continue
			}
			t := float32(i) * .5
			d := .065 + .029*float32(i*7%5)
			rock := c(0x8c9a92).Mul(.9 + .044*float32(i%4))
			box(t, -.18, WorldSize-.01, t+.498, .008, WorldSize+d, rock, rock.Mul(.7))
			if i%6 == 0 || i%7 == 3 {
				box(t, -.166, WorldSize+d, t+.56, -.09, WorldSize+d+.15, c(0x87aa4d), c(0x698150))
			}
		}
		start := 2.5 + float32(side*4)
		for j := range 18 {
			x := start + float32(j)*.17
			col := c(0xbe804a).Mul(.94 + .04*float32(j%4))
			box(x, .005, WorldSize-.04, x+.162, .086, WorldSize+1.16, col, c(0x804127))
		}
		for _, d := range []float32{.12, 1.46, 2.94} {
			for _, z := range []float32{WorldSize + .12, WorldSize + 1.07} {
				x := start + d
				box(x-.064, -.16, z-.064, x+.064, .33, z+.064, c(0xbf9564), c(0x6c4732))
				box(x-.075, .22, z-.075, x+.075, .288, z+.075, c(0xe6bf83), c(0xc8a170))
			}
		}
		// Mooring crates and a pair of tied shipping bales.
		for j := range 3 {
			x, z := start+.33+.51*float32(j%2), WorldSize+.23+.4*float32(j/2)
			box(x, .09, z, x+.44, .42, z+.335, c(0xe4b362), c(0xb77638))
			for _, dx := range []float32{.07, .32} {
				box(x+dx, .09, z-.008, x+dx+.048, .434, z+.347, c(0x87613d), c(0x855a35))
			}
		}
		// Lily pads, reeds and lotus flowers grow in the shallows outside the quay.
		for _, t := range []float32{.7, 6.3, 11.3, 14.8} {
			if side == 1 && t == 6.3 {
				continue
			}
			for k := range 13 {
				a := float64(k) * 2.4
				x := t + float32(math.Cos(a))*.073*float32(k)
				z := WorldSize + .45 + .056*float32(k) + float32(math.Sin(a))*.33
				o := pt(x, -.136, z)
				r := .085 + float32(k%4)*.043
				pad := c(0x6f9f40).Mix(c(0xbdd769), float32(k%5)*.16)
				mesh.AddCylinder(m, o.X, -.155, o.Z, r, r, .027, 7, pad, c(0x367661))
				if k%6 == 1 {
					for j := range 5 {
						sn, cs := math.Sincos(float64(j) * 2 * math.Pi / 5)
						mesh.AddOctahedron(m, o.X+.065*float32(sn), -.05, o.Z+.065*float32(cs), .053, .079, .053, c(0xff94ae))
					}
					mesh.AddOctahedron(m, o.X, -.026, o.Z, .053, .06, .053, c(0xffcf45))
				}
			}
			for j := range 9 {
				x := t + .066*float32(j) - .24
				z := WorldSize + .28 + .06*float32(j%3)
				m.AddTriEx(pt(x, -.14, z), pt(x+.075, -.14, z), pt(x+.064*float32(j%5-2), .12+.11*float32(j%4), z+.08), c(0x80a855), 1, 0, true)
			}
		}
	}
	return m
}

// Karst outcrops rise in overlapping groups. Offset each summit from
// its foot and split it into unequal spurs along a common fault line.
func buildFoothills() *mesh.Mesh {
	m := mesh.New("wooded_ridge")
	c, v := math3d.HexRGB, math3d.V3
	for i, site := range [][4]float32{
		{-11, 7.2, 2.1, 2.05}, {-8.4, 4, 1.25, 1.2}, {-6, 2.4, 2.3, 2.38},
		{-3.6, 1.1, 1.7, 1.44}, {-1.35, -1.3, 2.44, 2.51}, {1.04, -3.7, 2, 3.24},
		{3.4, -5.5, 1.92, 1.37}, {5.83, -8.55, 1.45, 1.9}, {7.1, -11.2, 2.3, 1.96},
	} {
		x, z, r, h := site[0], site[1], site[2], site[3]
		mesh.AddCylinder(m, x, -.25, z, r*1.1, r*1.09, .09, 13, c(0x66ab9c), c(0x47867e))
		for j, spur := range [...][4]float32{{-.42, .18, .55, .72}, {.32, -.28, .58, .63}, {0, 0, .69, 1}, {.43, .22, .39, .42}} {
			base := v(x+spur[0]*r, -.17, z+spur[1]*r)
			height := h * spur[3]
			radius := r * spur[2]
			offset := v(-.18*radius, height, .08*radius)
			if i%2 == 0 {
				offset.X, offset.Z = -offset.Z, offset.X
			}
			var prev [8]math3d.Vec3
			for tier, profile := range [...][2]float32{{0, 1}, {.28, .76}, {.79, .48}, {.96, .35}} {
				var ring [8]math3d.Vec3
				for k := range ring {
					a := float32(k)*math.Pi/4 + .19*float32(i+j)
					t := profile[0] + .024*float32((k*7+j)%4)
					d := radius * profile[1] * (.8 + .078*float32((k*5+i+j)%5))
					ring[k] = base.Add(offset.Mul(t)).Add(v(d, 0, 0).RotateY(a))
					if tier == 0 {
						ring[k].Y = -.17
					}
				}
				if tier > 0 {
					for k, a := range prev {
						n := (k + 1) % len(ring)
						rock := c(0x436f77).Mix(c(0x89a697), .106*float32((k*5+i*3+j)%7))
						if tier == 3 || (k+j)%5 == 0 {
							rock = rock.Mix(c(0x619261), .72)
						}
						m.AddTri(a, prev[n], ring[n], rock)
						m.AddTri(a, ring[n], ring[k], rock.Mul(1.07))
					}
				}
				prev = ring
			}
			top := base.Add(offset.Mul(1.064))
			for k, a := range prev {
				m.AddTri(a, prev[(k+1)%len(prev)], top, c(0x8ca657))
			}
			if j == 0 || j == 2 && i%2 == 0 {
				ridgePine(m, top, .38*radius, i+j)
			}
		}
		for k := range 16 {
			sn, cs := math.Sincos(float64(k)*.215 - .7)
			shore := v(x+float32(cs)*r*.83, -.135, z+float32(sn)*r*.83)
			size := .14 + .083*float32((i+k*7)%5)
			mesh.AddOctahedron(m, shore.X, shore.Y, shore.Z, size*1.49, size, size, c(0x79958f))
			if k%3 == 0 {
				ridgePine(m, shore.Add(v(0, size*.62, 0)), .39+size, i+k)
			}
		}
	}
	return m
}

// Cluster flattened fans of needles along the trunk, with the highest
// branch projecting toward the river.
func ridgePine(m *mesh.Mesh, base math3d.Vec3, size float32, seed int) {
	c := math3d.HexRGB
	mesh.AddCylinder(m, base.X, base.Y-.07, base.Z, .056*size, .029*size, size*.89, 5, c(0x645448), c(0x564644))
	for i := range 4 {
		d := size * (.31 - .095*float32(i))
		p := base.Add(math3d.V3(d, size*(.38+.162*float32(i)), 0).RotateY(float32(seed) + float32(i)*2.42))
		tone := c(0x266353).Mix(c(0x84ab63), .158*float32(i+seed%3))
		mesh.AddCylinder(m, p.X, p.Y, p.Z, .37*size, .18*size, .19*size, 6, tone, tone.Mul(.94))
	}
}

const riverLevel = -.16

var moorings = [...]math3d.Transform{
	{Pos: math3d.V3(3.9, riverLevel, 17.58), Scale: math3d.V3(.87, .87, .87), Yaw: math.Pi/2 + .065},
	{Pos: math3d.V3(18.5, riverLevel, 8.3), Scale: math3d.V3(1.12, 1.12, 1.12), Yaw: -.19},
}

// Bake reflected silhouettes once at a fixed resolution in world units.
// A cell mask keeps gaps between pilings. Each continuous horizontal
// run becomes one broken brush stroke under the solid banks and hulls.
type reflection struct{ x, y, width, opacity float32 }

func riverReflections(valley *valleyMeshes) []reflection {
	const (
		step   = .075
		width  = 640
		height = 416
	)
	cam := math3d.NewIsoCamera(math.Pi / 6)
	cam.Target = math3d.Vec3{}
	cam.TileScale = 1 / step
	var mask [height][width]bool
	stamp := func(m *mesh.Mesh, tr math3d.Transform) {
		for i := range m.Faces {
			f := &m.Faces[i]
			var pts [4]math3d.Vec2
			lo, hi := height, 0
			for j := range f.Count {
				q := tr.Apply(f.V[j])
				q.Y = 2*riverLevel - q.Y
				x, y, _ := cam.Project(q, width/2, 100)
				pts[j] = math3d.Vec2{X: x, Y: y}
				lo, hi = min(lo, int(y)), max(hi, int(y))
			}
			for row := max(0, lo); row <= min(height-1, hi); row++ {
				y := float32(row) + .5
				a := pts[f.Count-1]
				left, right := width, -1
				for _, b := range pts[:f.Count] {
					if (a.Y > y) != (b.Y > y) {
						x := int(a.X + (b.X-a.X)*(y-a.Y)/(b.Y-a.Y))
						left, right = min(left, x), max(right, x)
					}
					a = b
				}
				for x := max(0, left); x <= min(width-1, right); x++ {
					mask[row][x] = true
				}
			}
		}
	}
	for _, m := range []*mesh.Mesh{valley.hills, valley.town, valley.tea, valley.quay} {
		stamp(m, math3d.IdentityTransform())
	}
	for _, tr := range moorings {
		stamp(mesh.DefaultLibrary().Decoration("boat"), tr)
	}
	var strips []reflection
	for j := range mask {
		shift := .13 * float32(math.Sin(float64(j)*2.4)+.53*math.Sin(float64(j)*.77))
		for i := 0; i < width; {
			if !mask[j][i] {
				i++
				continue
			}
			start := i
			for i < width && mask[j][i] {
				i++
			}
			strength := .12 + .033*float32(j*7%5)
			if j < 100 {
				strength *= .55
			}
			strips = append(strips, reflection{float32(start-width/2)*step + shift, float32(j-100) * step, float32(i-start) * step, strength})
		}
	}
	return strips
}

func (s *Surface) paintReflections(p *myui.Painter, b myui.Rect, ox, oy float32, mood render.Mood) {
	scale := s.Camera.TileScale * s.Camera.Zoom
	x0, y0, _ := s.Camera.Project(math3d.Vec3{}, ox, oy)
	ink := mood.WaterDeep.Mix(math3d.HexRGB(0x0d2440), .62)
	for _, strip := range s.valley.reflections {
		r := myui.Rect{X: x0 + strip.x*scale, Y: y0 + strip.y*scale, W: strip.width * scale, H: scale * .069}
		if r.X > b.W || r.Y > b.H || r.X+r.W < 0 || r.Y+r.H < 0 {
			continue
		}
		p.Fill(r, ink.ToStyleColor(strip.opacity), 0)
	}
}

// Bake the light concentrated between neighbouring wavelets. Both the
// distortion and the cell centres repeat, so the current can scroll through
// the texture without a seam. The tint follows daylight at draw time.
const causticSize = 192

var causticTile = sync.OnceValue(func() *myui.Bitmap {
	const cells = 8
	var sites [cells][cells]math3d.Vec2
	var seed uint32 = 379
	jitter := func() float32 {
		seed = seed*1664525 + 1013904223
		return .17 + .66*float32(seed>>8)/16777216
	}
	for i := range sites {
		for j := range sites[i] {
			sites[i][j] = math3d.Vec2{X: jitter(), Y: jitter()}
		}
	}
	var wave [causticSize]float32
	for i := range wave {
		wave[i] = float32(math.Sin(2 * math.Pi * float64(i) / causticSize))
	}
	img := image.NewRGBA(image.Rect(0, 0, causticSize, causticSize))
	for y := range causticSize {
		for x := range causticSize {
			u := float32(x)*cells/causticSize + .17*wave[(3*y+x)%causticSize] + .045*wave[7*y%causticSize]
			v := float32(y)*cells/causticSize + .13*wave[(2*x+3*y)%causticSize] + .064*wave[6*x%causticSize]
			i, j := int(u+cells)-cells, int(v+cells)-cells
			d1, d2 := float32(9), float32(9)
			for a := i - 1; a <= i+1; a++ {
				for b := j - 1; b <= j+1; b++ {
					p := sites[(a+cells)%cells][(b+cells)%cells]
					dx, dz := u-float32(a)-p.X, v-float32(b)-p.Y
					d := dx*dx + dz*dz
					d2, d1 = min(d2, max(d1, d)), min(d1, d)
				}
			}
			d := d2 - d1
			focus := .72 + .28*wave[(x+2*y)%causticSize]
			a := uint8(255 * focus * (.73*max(0, 1-10*d) + .27*max(0, 1-3*d)))
			k := y*img.Stride + x*4
			img.Pix[k], img.Pix[k+1], img.Pix[k+2], img.Pix[k+3] = a, a, a, a
		}
	}
	return myui.NewBitmap(img)
})

// Project onto the canal plane beneath the wheel, boat and arch. Two
// refracted bands travel at different speeds and disappear in the shade.
func (s *Surface) paintCaustics(p *myui.Painter, w *render.WaterMesh, ox, oy float32, mood render.Mood) {
	strength := mood.SunStrength * (1 - mood.NightGlow)
	scale := s.Camera.TileScale * s.Camera.Zoom
	if strength < .06 || scale < 28 {
		return
	}
	m := s.groundTransform(ox, oy)
	m.Y -= w.BaseY * scale
	p.Transform(m, func() {
		const band = 2 * groundTexels
		width := float32(w.MaxX-w.MinX) * groundTexels
		u := .5 + .15*float32(math.Sin(float64(w.Time)*.64))
		v := .5 + .2*float32(math.Cos(float64(w.Time)*.59))
		for z := w.MinZ; z < w.MaxZ; z += 2 {
			light := strength
			if z == 6 || z == 8 {
				light *= .18
			}
			dst := myui.Rect{X: float32(w.MinX) * groundTexels, Y: float32(z) * groundTexels, W: width, H: band}
			src := myui.Rect{X: u * causticSize * .5, Y: float32(z%4) * causticSize * .25, W: causticSize * .5, H: causticSize * .5}
			p.ImageRegion(causticTile(), src, dst, myui.ImageOptions{Tint: style.RGBA(163, 255, 235, light*.88)})
			src.X = v * causticSize * .5
			p.ImageRegion(causticTile(), src, dst, myui.ImageOptions{FlipX: true, Tint: style.RGBA(72, 232, 214, light*.36)})
		}
	})
}

func (s *Surface) paintRiverLight(p *myui.Painter, ox, oy float32, mood render.Mood) {
	scale := s.Camera.TileScale * s.Camera.Zoom
	if scale < 55 || mood.NightGlow > .7 {
		return
	}
	m := s.groundTransform(ox, oy)
	m.Y -= riverLevel * scale
	p.Transform(m, func() {
		const span = 5 * groundTexels
		options := myui.ImageOptions{Tint: style.RGBA(153, 245, 214, mood.SunStrength*.43)}
		for z := -10; z < 31; z += 5 {
			for x := -10; x < 31; x += 5 {
				if x >= 0 && z >= 0 && x < 15 && z < 15 {
					continue
				}
				p.ImageRegion(causticTile(), myui.Rect{}, myui.Rect{X: float32(x) * groundTexels, Y: float32(z) * groundTexels, W: span, H: span}, options)
			}
		}
	})
}
