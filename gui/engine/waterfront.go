package engine

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/mesh"
)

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
			box(t, -.18, worldSize-.01, t+.498, .008, worldSize+d, rock, rock.Mul(.7))
			if i%6 == 0 || i%7 == 3 {
				box(t, -.166, worldSize+d, t+.56, -.09, worldSize+d+.15, c(0x87aa4d), c(0x698150))
			}
		}
		start := 2.5 + float32(side*4)
		for j := range 18 {
			x := start + float32(j)*.17
			col := c(0xbe804a).Mul(.94 + .04*float32(j%4))
			box(x, .005, worldSize-.04, x+.162, .086, worldSize+1.16, col, c(0x804127))
		}
		for _, d := range []float32{.12, 1.46, 2.94} {
			for _, z := range []float32{worldSize + .12, worldSize + 1.07} {
				x := start + d
				box(x-.064, -.16, z-.064, x+.064, .33, z+.064, c(0xbf9564), c(0x6c4732))
				box(x-.075, .22, z-.075, x+.075, .288, z+.075, c(0xe6bf83), c(0xc8a170))
			}
		}
		// Mooring crates and a pair of tied shipping bales.
		for j := range 3 {
			x, z := start+.33+.51*float32(j%2), worldSize+.23+.4*float32(j/2)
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
				z := worldSize + .45 + .056*float32(k) + float32(math.Sin(a))*.33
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
				z := worldSize + .28 + .06*float32(j%3)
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
			addFoothillSpur(m, i, j, x, z, r, h, spur)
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

func addFoothillSpur(m *mesh.Mesh, i, j int, x, z, r, h float32, spur [4]float32) {
	c, v := math3d.HexRGB, math3d.V3
	base := v(x+spur[0]*r, -.17, z+spur[1]*r)
	height, radius := h*spur[3], r*spur[2]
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
