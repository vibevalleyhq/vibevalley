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

// A chain of wooded islets closes the head of the canal. Each hill narrows
// into a crag with its own outline, canopy and exposed blue-grey rock face.
func buildFoothills() *mesh.Mesh {
	m := mesh.New("wooded_ridge")
	c, v := math3d.HexRGB, math3d.V3
	for i, site := range [][4]float32{{-6, 2.4, 2.4, 2.15}, {-3.6, 1.1, 2.3, 2.5}, {-1.3, -1.3, 2.65, 3.45}, {.88, -3.9, 2.2, 1.75}, {3.2, -5.8, 1.76, 1.22}, {-11, 7.2, 2.1, 1.65}, {7.1, -11.2, 2.25, 1.8}} {
		x, z, r, h := site[0], site[1], site[2], site[3]
		color := c(0x648986).Mix(c(0x89aea6), float32(i%3)*.24)
		// Shallow shelves and loose rock soften the contour at the waterline.
		mesh.AddCylinder(m, x, -.25, z, r*1.14, r*1.09, .09, 11, c(0x6fbcb2), c(0x519b94))
		for k := range 12 {
			sn, cs := math.Sincos(float64(k)*.25 - .48)
			px, pz := x+float32(cs)*r*.93, z+float32(sn)*r*.97
			s := .095 + .06*float32((i+k*7)%5)
			mesh.AddOctahedron(m, px, -.14, pz, s*1.48, s*1.12, s, c(0x96b1a3).Mul(.85+.05*float32(k%5)))
		}
		var ring [9]math3d.Vec3
		for j, fac := range []float32{1, .86, .54, .27} {
			var pts [9]math3d.Vec3
			for k := range pts {
				sn, cs := math.Sincos(float64(k)*2*math.Pi/9 + .17*float64(j))
				d := r * fac * (.9 + .045*float32((k*7+j)%4))
				y := h * []float32{0, .27, .72, .96}[j] * (.94 + .038*float32(k%3))
				pts[k] = v(x+float32(cs)*d-.17*float32(j), y-.17, z+float32(sn)*d)
			}
			if j != 0 {
				for k, a := range ring {
					next := (k + 1) % len(pts)
					col := color.Mul(.85 + .095*float32(k%4))
					if j == 3 {
						col = col.Mix(c(0x77ae71), .44)
					}
					m.AddTriEx(a, pts[k], ring[next], col, 1, 0, true)
					m.AddTriEx(pts[k], pts[next], ring[next], col.Mul(1.08), 1, 0, true)
				}
			}
			ring = pts
		}
		for k, a := range ring {
			m.AddTriEx(a, v(x-.47, h-.1, z), ring[(k+1)%9], c(0x779f59), 1, 0, true)
		}
		for j := range 7 {
			sn, cs := math.Sincos(float64(j)*.47 + .06)
			px, pz := x+float32(cs)*r*.72, z+float32(sn)*r*.7
			s := .36 + .11*float32((j+i)%4)
			foliage := c(0x488476).Mix(c(0x94bf72), .115*float32((j*7+i)%6))
			mesh.AddCylinder(m, px, 0, pz, .063, .043, s+.36, 5, c(0x674434), c(0x574032))
			for k := range 3 {
				y := .15 + s*(.35+.42*float32(k))
				mesh.AddCylinder(m, px, y, pz, s*(.73-.127*float32(k)), .025, s*.88, 6, foliage, foliage.Mul(.8+.15*float32(k)))
			}
		}
	}
	return m
}
