package mesh

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

// The isometric camera sees the +Z facade and the +X return. Build the
// joinery in the wall plane so that the painter never needs to depth-sort
// a window against a solid wall directly behind it.
func facade(m *Mesh, x0, y0, x1, y1, z float32, color math3d.ColorRGB, glow float32) {
	m.AddQuadEx(math3d.V3(x0, y0, z), math3d.V3(x1, y0, z), math3d.V3(x1, y1, z), math3d.V3(x0, y1, z), color, 1, glow, false)
}

// The window's central diamond and the small corner panes meet at
// timber glazing bars. Build them as separate panes to keep their
// boundaries crisp through the changes in light.
func lattice(m *Mesh, x, z float32) {
	v, rgb := math3d.V3, math3d.HexRGB
	frame, ash := rgb(0x6F3824), rgb(0xA16739)
	paper := rgb(0xFFCA6F)
	const y = .65
	for i := range 4 {
		x0 := x - .40 + float32(i)*.20
		for j := range 4 {
			y0 := float32(y) + float32(j)*.215
			if (i == 1 || i == 2) && (j == 1 || j == 2) {
				continue
			}
			facade(m, x0, y0, x0+.038, y0+.215, z, frame, 0)
			facade(m, x0+.038, y0, x0+.2, y0+.038, z, frame, 0)
			facade(m, x0+.038, y0+.038, x0+.2, y0+.215, z, paper, .84)
		}
	}
	facade(m, x+.4, y, x+.44, y+.905, z, frame, 0)
	facade(m, x-.4, y+.86, x+.4, y+.905, z, frame, 0)
	facade(m, x-.2, y+.215, x-.162, y+.645, z, frame, 0)
	facade(m, x-.162, y+.215, x+.2, y+.253, z, frame, 0)
	x += .019
	// Inlaid diamond. Meeting panes share their edges in the frame plane.
	for _, dx := range []float32{-1, 1} {
		for _, dy := range []float32{-1, 1} {
			point := func(a, b float32) math3d.Vec3 { return v(x+dx*a, 1.099+dy*b, z) }
			u, v := point(.181, 0), point(0, .196)
			a, b := point(.181, .072), point(.067, .196)
			m.AddTriEx(a, point(.181, .196), b, paper, 1, .84, true)
			m.AddQuadEx(u, a, b, v, frame, 1, 0, true)
			m.AddQuadEx(point(.065, 0), u, v, point(0, .071), rgb(0xFFEBA1), 1, .9, true)
		}
	}
	m.AddQuad(v(x-.065, 1.099, z), v(x, 1.028, z), v(x+.065, 1.099, z), v(x, 1.17, z), frame)
	for i := range 3 {
		a := x - .48 + .32*float32(i)
		AddBox(m, a, y-.068, z, a+.32, y, z+.105, ash, frame)
		AddBox(m, a, 1.555, z, a+.32, 1.635, z+.078, ash, frame)
	}
}

// Two staggered courses carry the plaster above splash height.
func brickSkirt(m *Mesh, x0, x1, z float32, n int) {
	width := (x1 - x0) / float32(n)
	brick, mortar := math3d.HexRGB(0x848487), math3d.HexRGB(0x57545C)
	for j := range 2 {
		y := .18 + .139*float32(j)
		for i := range n + j {
			x := x0 + width*(float32(i)-.5*float32(j))
			a, b := max(x, x0), min(x+width, x1)
			facade(m, a, y, b, y+.021, z+.03, mortar, 0)
			facade(m, a, y+.021, a+.017, y+.139, z+.03, mortar, 0)
			facade(m, a+.017, y+.021, b, y+.139, z+.03, brick.Mul(.89+.083*float32((i+2*j)%4)), 0)
		}
	}
	for i := range n {
		x := x0 + float32(i)*width
		AddBox(m, x, .458, z, x+width, .524, z+.084, brick.Mul(1.58), brick.Mul(1.13))
	}
}

// A projecting tiled hood, a pierced bracket at either end and the
// study's brass mountain emblem above the door.
func entranceHood(m *Mesh, z float32, roof, wood math3d.ColorRGB) {
	v, rgb := math3d.V3, math3d.HexRGB
	beam, brass := wood.Mul(.68), rgb(0xF5BD67)
	edge := func(i int, t float32) math3d.Vec3 {
		rise := max(0, 1-.5*float32(min(i, 10-i)))
		return v(-.96+.192*float32(i), 2.13-.30*t+.14*rise*rise*t*t, z+.60*t)
	}
	for i := range 10 {
		a, b := edge(i, 0), edge(i+1, 0)
		c, d := edge(i+1, 1), edge(i, 1)
		peak := v(0, .044, 0)
		e, f := a.Lerp(b, .48).Add(peak), d.Lerp(c, .48).Add(peak)
		m.AddQuad(a, d, f, e, roof.Mul(1.27))
		m.AddQuad(e, f, c, b, roof.Mul(.86))
		tip := f.Add(v(0, -.13, .012))
		m.AddQuad(d, tip, c, f, roof.Mul(.7))
		m.AddTri(d.Lerp(f, .48), tip.Add(v(0, .03, .012)), c.Lerp(f, .48), roof.Mul(1.3))
	}
	for _, x := range []float32{-.708, .708} {
		AddBox(m, x-.075, 1.705, z, x+.075, 1.82, z+.55, wood, beam)
		AddBox(m, x-.147, 1.652, z+.22, x+.147, 1.735, z+.50, wood, beam)
		AddBox(m, x-.075, 1.61, z+.37, x+.075, 1.673, z+.51, brass, wood)
		paperLantern(m, x, 1.62, z+.44)
	}
	for i := range 4 {
		x := -.36 + .18*float32(i)
		facade(m, x, 1.513, x+.18, 1.713, z+.625, rgb(0x283744), 0)
		for _, h := range []float32{1.496, 1.704} {
			facade(m, x, h, x+.18, h+.027, z+.63, brass, .42)
		}
	}
	for i, x := range []float32{-.17, 0, .17} {
		h := float32(1.646)
		if i == 1 {
			h = 1.682
		}
		m.AddTriEx(v(x-.09, 1.56, z+.672), v(x+.09, 1.56, z+.672), v(x, h, z+.672), brass, 1, .8, false)
	}
}

// The tiled slopes deliberately share a profile but different overhangs.
// Raise the outer two tiles of each eave and return the ridge at both ends.
func tiledRoof(m *Mesh, halfSpan, halfDepth float32, tile math3d.ColorRGB) {
	v := math3d.V3
	timber := math3d.HexRGB(0xAB633A)
	shadow := tile.Mul(.7)
	const courses, columns = 5, 10
	const crest, eave = 2.91, 2.09
	dz := 2 * halfDepth / columns
	point := func(t, j, sign float32) math3d.Vec3 {
		corner := max(0, 1-min(j, columns-j)*.5)
		lift := corner * corner * t * t
		y := eave + (crest-eave)*(1-t)*(1-.56*t) + .21*lift
		return v(sign*(halfSpan*t+.12*lift), y, -halfDepth+j*dz)
	}
	for i := range courses {
		t0, t1 := float32(i)/courses, float32(i+1)/courses
		for _, sign := range []float32{-1, 1} {
			// The foreshortened back slope only needs its silhouette.
			for j := 0; j < columns; {
				next := j + 1
				if sign < 0 && j == 2 {
					next = columns - 2
				}
				a, b := point(t0, float32(j), sign), point(t0, float32(next), sign)
				c, d := point(t1, float32(next), sign), point(t1, float32(j), sign)
				if sign < 0 {
					m.AddQuad(b, a, d, c, tile)
				} else {
					// Crowns of the barrel tiles rise from a darker channel.
					lip, rib := v(0, .028, 0), v(0, .039, 0)
					c, d = c.Add(lip), d.Add(lip)
					e, f := a.Lerp(b, .72).Add(rib), d.Lerp(c, .72).Add(rib)
					clay := tile.Mul(.92 + .05*float32((j+2*i)%4))
					m.AddQuad(a, e, f, d, clay)
					m.AddQuad(e, b, c, f, shadow)
					m.AddQuad(d.Sub(lip), d, f, f.Sub(lip), shadow)
					m.AddQuad(f.Sub(lip), f, c, c.Sub(lip), shadow)
					if i == courses-1 {
						// Faceted end tiles, with a dark drip moulding below.
						g := d.Lerp(c, .5).Add(v(.018, -.126, 0))
						m.AddQuad(d, f, c, g, shadow)
						under := v(-.022, -.17, 0)
						m.AddQuad(d.Add(under), d, c, c.Add(under), timber.Mul(.66))
						m.AddTri(d.Lerp(c, .25), g.Add(v(.01, .015, 0)), d.Lerp(c, .75), tile.Mul(1.4))
						h := g.Add(v(-.16, -.078, 0))
						AddBox(m, h.X-.16, h.Y, h.Z-.051, h.X+.08, h.Y+.106, h.Z+.051, timber, timber.Mul(.87))
					}
				}
				j = next
			}
			a, b := point(t0, columns, sign), point(t1, columns, sign)
			if sign < 0 {
				a, b = b, a
			}
			m.AddQuad(a.Add(v(0, -.11, 0)), b.Add(v(0, -.11, 0)), b.Add(v(0, .055, 0)), a.Add(v(0, .055, 0)), shadow)
			m.AddQuad(a.Add(v(0, -.18, -.05)), b.Add(v(0, -.18, -.05)), b.Add(v(0, -.1, -.05)), a.Add(v(0, -.1, -.05)), timber)
			q := v(0, .055, .012)
			m.AddQuad(a.Add(q), b.Add(q), b.Add(v(0, .115, .012)), a.Add(v(0, .115, .012)), tile.Mul(1.33))
			m.AddQuad(a.Add(v(0, .115, -.104)), a.Add(v(0, .115, .012)), b.Add(v(0, .115, .012)), b.Add(v(0, .115, -.104)), tile.Mul(1.5))
		}
	}
	for j := range columns {
		z := -halfDepth + float32(j)*dz
		AddBox(m, -.114, crest-.08, z, .114, crest+.07, z+dz, tile.Mul(1.2+.09*float32(j%2)), shadow)
		a, b := v(.114, crest+.07, z), v(.114, crest+.07, z+dz)
		q := v(-.114, .071, 0)
		m.AddQuad(a.Add(q), b.Add(q), b, a, tile.Mul(1.3+.1*float32(j%2)))
		m.AddQuad(a.Add(v(-.228, 0, 0)), b.Add(v(-.228, 0, 0)), b.Add(q), a.Add(q), tile.Mul(1.12))
	}
	for _, sign := range []float32{-1, 1} {
		z := halfDepth * sign
		for i := range 3 {
			j := float32(i)
			end := z + .095*j*sign
			AddBox(m, -.12+j*.018, crest-.06+j*.075, end-.053, .12-j*.018, crest+.12+j*.075, end+.053, tile.Mul(1.29), tile)
		}
	}
}

// Suspended octagonal paper shades. Each fold has a warm centre and
// deeper red shoulders, bound by the same brass as the door furniture.
func paperLantern(m *Mesh, x, y, z float32) {
	red, gold, cord := math3d.HexRGB(0xD53826), math3d.HexRGB(0xF3AB4E), math3d.HexRGB(0x6C331F)
	AddBox(m, x-.017, y-.13, z-.017, x+.017, y, z+.017, cord, cord)
	AddBox(m, x-.082, y-.135, z-.082, x+.082, y-.095, z+.082, gold, cord)
	for i := range 8 {
		fold := func(k int, r, h float32) math3d.Vec3 {
			a := float64(k) * math.Pi / 4
			return math3d.V3(x+r*float32(math.Cos(a)), y-h, z+r*float32(math.Sin(a)))
		}
		a, b := fold(i, .16, .225), fold(i+1, .16, .225)
		c, d := fold(i, .16, .395), fold(i+1, .16, .395)
		m.AddQuadEx(a, fold(i, .077, .13), fold(i+1, .077, .13), b, red, 1, .55, false)
		m.AddQuadEx(c, a, b, d, math3d.HexRGB(0xFF562A).Mul(1-.18*float32(i%2)), 1, .88, false)
		m.AddQuadEx(fold(i, .077, .49), c, d, fold(i+1, .077, .49), red, 1, .58, false)
	}
	AddBox(m, x-.073, y-.515, z-.073, x+.073, y-.483, z+.073, gold, gold)
	AddCylinder(m, x, y-.65, z, .039, .017, .135, 5, red, red)
}

// BuildMatouStudy builds the whitewashed study with stepped firewalls,
// three lattice windows, a recessed doorway and a server on the terrace.
func BuildMatouStudy() *Mesh {
	m := New("matou_study")
	wall := math3d.HexRGB(0xFFF3D9)
	stone := math3d.HexRGB(0xD2C5AC)
	roof := math3d.HexRGB(0x444557)
	wood := math3d.HexRGB(0x915332)
	const z = 1.12
	for i := range 10 {
		x := -1.78 + .37*float32(i)
		v := math3d.V3
		m.AddQuad(v(x, .18, 1.12), v(x, .18, 1.42), v(x+.37, .18, 1.42), v(x+.37, .18, 1.12), stone)
		facade(m, x, 0, x+.37, .18, 1.42, stone.Mul(.75), 0)
	}
	for i := range 7 {
		z0 := -1.30 + .35*float32(i)
		v := math3d.V3
		m.AddQuad(v(1.54, .18, z0), v(1.54, .18, z0+.35), v(1.92, .18, z0+.35), v(1.92, .18, z0), stone)
	}
	for i := range 4 {
		x := -.60 + .30*float32(i)
		facade(m, x, 0, x+.30, .108, 1.73, stone.Mul(.75), 0)
		v := math3d.V3
		m.AddQuad(v(x, .108, 1.407), v(x, .108, 1.73), v(x+.30, .108, 1.73), v(x+.30, .108, 1.407), stone.Mul(1.09))
	}
	v := math3d.V3
	m.AddQuad(v(1.92, 0, -1.3), v(1.92, .18, -1.3), v(1.92, .18, 1.42), v(1.92, 0, 1.42), stone.Mul(.75))
	m.AddQuad(v(.6, 0, 1.42), v(.6, .108, 1.42), v(.6, .108, 1.73), v(.6, 0, 1.73), stone.Mul(.8))
	// The two front bays and the side bay share a sill height.
	bay := func(w *Mesh, x0, x1, x float32, count int) {
		// Keep the lintel panels short where the eave overlaps the return.
		for i := range count {
			d := (x1 - x0) / float32(count)
			a := x0 + d*float32(i)
			facade(w, a, .52, a+d, .65, z, wall, 0)
			h := float32(2.1)
			if w != m && (i == 0 || i == count-1) {
				h = 2.25
			}
			facade(w, a, 1.555, a+d, h, z, wall, 0)
		}
		facade(w, x0, .65, x-.4, 1.555, z, wall, 0)
		facade(w, x+.44, .65, x1, 1.555, z, wall, 0)
		brickSkirt(w, x0, x1, z, count/2+1)
		lattice(w, x, z)
	}
	bay(m, -1.54, -.46, -1.02, 4)
	bay(m, .46, 1.54, .98, 4)
	side := New("study_return")
	bay(side, -1.12, 1.12, .13, 10)
	m.Merge(side, math3d.Transform{Yaw: math.Pi / 2, Pos: math3d.V3(.42, 0, 0)})
	for i := range 4 {
		x := float32(i)*.23 - .46
		facade(m, x, 1.68, x+.23, 2.1, z, wall, 0)
	}
	// Recessed door panels, paper transoms, brass escutcheons.
	brass := math3d.HexRGB(0xF2BD64)
	trim := wood.Mul(.71)
	for _, x := range []float32{-.38, 0} {
		facade(m, x, .18, x+.38, .92, z, trim, 0)
		facade(m, x, .92, x+.19, 1.68, z, trim, 0)
		facade(m, x+.19, .92, x+.38, 1.68, z, trim, 0)
		facade(m, x+.042, .29, x+.338, .75, z+.053, wood.Mul(1.15), 0)
		for i := range 2 {
			x0 := x + .04 + .16*float32(i)
			for j := range 3 {
				y := .92 + .225*float32(j)
				facade(m, x0, y, x0+.135, y+.196, z+.089, math3d.HexRGB(0xFFBC57), .86)
			}
		}
	}
	for _, x := range []float32{-.07, .07} {
		AddOctahedron(m, x, .835, z+.17, .048, .065, .036, brass)
	}
	for _, x := range []float32{-.42, .42} {
		AddBox(m, x-.064, .18, z, x+.064, 1.7, z+.14, wood, wood)
		AddBox(m, x-.09, .18, z-.01, x+.09, .38, z+.17, stone, stone.Mul(.76))
		AddBox(m, x-.1, 1.55, z, x+.1, 1.66, z+.22, wood, trim)
	}
	for i := range 4 {
		x := float32(i)*.275 - .55
		AddBox(m, x, 1.64, z, x+.275, 1.77, z+.19, stone.Mul(.74), wood.Mul(.8))
	}
	AddBox(m, -.40, .18, z, .40, .24, z+.12, wood, wood)
	entranceHood(m, z, roof, wood)
	// Stepped firewalls at both gables. Leave the tiled slope visible
	// between them, with projecting caps on each plaster step.
	for _, zEnd := range []float32{-z, z} {
		for i, h := range []float32{2.35, 2.75, 3.11, 2.75, 2.35} {
			x := -1.55 + float32(i)*.62
			facade(m, x, 2.1, x+.62, h, zEnd, wall, 0)
			AddBox(m, x-.035, h-.062, zEnd-.11, x+.655, h+.035, zEnd+.096, roof, roof.Mul(.62))
			for k := range 4 {
				d := x - .035 + .1725*float32(k)
				AddBox(m, d, h+.035, zEnd-.14, d+.1725, h+.1, zEnd+.135, roof.Mul(1.2+.097*float32(k%2)), roof)
			}
			if i < 3 {
				AddBox(m, x-.035, h+.09, zEnd-.065, x+.04, h+.17, zEnd+.055, roof, roof)
			}
			if i >= 2 {
				AddBox(m, x+.58, h+.09, zEnd-.065, x+.655, h+.17, zEnd+.055, roof, roof)
			}
		}
	}
	tiledRoof(m, 1.76, z-.09, roof)
	cabinet(m, 1.72, .78, .18, 1.11)
	return m
}

// cabinet has a vented intake, slide-out blades and a two-tone status
// strip. The front and return panels share their rack-unit spacing.
func cabinet(m *Mesh, x, z, y, h float32) {
	v, rgb := math3d.V3, math3d.HexRGB
	panel, led, vent := rgb(0x303B50), rgb(0x32EADD), rgb(0x121C28)
	for i := range 3 {
		low := y + float32(i)*(h/3)
		for j := range 3 {
			start := z - .23 + float32(j)*.46/3
			m.AddQuad(v(x+.19, low, start), v(x+.19, low+h/3, start), v(x+.19, low+h/3, start+.46/3), v(x+.19, low, start+.46/3), panel)
		}
		facade(m, x-.19, low, x+.19, low+h/3, z+.23, panel, 0)
	}
	for i := range 3 {
		y0 := y + h - .22 - float32(i)*.167
		facade(m, x-.15, y0-.026, x+.15, y0+.086, z+.246, vent, 0)
		facade(m, x-.118, y0, x+.118, y0+.055, z+.256, led, .96)
		side := func(z0, z1, y0, y1 float32, c math3d.ColorRGB, e float32) {
			u := x + .248
			m.AddQuadEx(v(u, y0, z+z0), v(u, y1, z+z0), v(u, y1, z+z1), v(u, y0, z+z1), c, 1, e, false)
		}
		side(-.19, .19, y0-.035, y0, vent, 0)
		side(-.19, .19, y0+.063, y0+.097, vent, 0)
		side(-.19, -.14, y0, y0+.063, vent, 0)
		side(-.14, .065, y0, y0+.063, led, .95)
		side(.065, .113, y0, y0+.063, vent, 0)
		side(.113, .19, y0, y0+.063, rgb(0xFFA639), .91)
	}
	for i := range 4 {
		h0 := y + .093 + .058*float32(i)
		facade(m, x-.139, h0, x+.139, h0+.034, z+.278, vent, 0)
		u := x + .239
		m.AddQuad(v(u, h0, z-.145), v(u, h0+.034, z-.145), v(u, h0+.034, z+.145), v(u, h0, z+.145), vent)
	}
	AddBox(m, x-.212, y+h-.07, z-.258, x+.212, y+h+.021, z+.258, panel.Mul(1.49), vent)
}

// BuildTimberWorkshop builds an open timber frame around a two-screen desk.
func BuildTimberWorkshop() *Mesh {
	m := New("timber_workshop")
	wood := math3d.HexRGB(0xBD783B)
	oak := math3d.HexRGB(0x8A4A27)
	stone := math3d.HexRGB(0xB8AEA2)
	iron := math3d.HexRGB(0x283449)
	for i := range 5 {
		x := float32(i)*.696 - 1.74
		for j := range 4 {
			z := float32(j)*.70 - 1.4
			m.AddQuad(math3d.V3(x, .18, z), math3d.V3(x, .18, z+.7), math3d.V3(x+.696, .18, z+.7), math3d.V3(x+.696, .18, z), stone.Mul(1-.045*float32((i+j)%2)))
		}
	}
	facade(m, -1.74, 0, 1.74, .18, 1.4, stone.Mul(.76), 0)
	m.AddQuad(math3d.V3(1.74, 0, -1.4), math3d.V3(1.74, .18, -1.4), math3d.V3(1.74, .18, 1.4), math3d.V3(1.74, 0, 1.4), stone.Mul(.76))
	for _, x := range []float32{-1.33, 1.33} {
		for _, z := range []float32{-1, 1} {
			AddBox(m, x-.17, .18, z-.17, x+.17, .26, z+.17, stone, stone.Mul(.64))
			AddBox(m, x-.14, .26, z-.14, x+.14, .42, z+.14, stone, stone.Mul(.8))
			AddBox(m, x-.16, .38, z-.16, x+.16, .43, z+.16, stone.Mul(1.29), stone)
			AddBox(m, x-.086, .42, z-.086, x+.086, 1.96, z+.086, wood, wood)
			AddBox(m, x-.14, 1.79, z-.14, x+.14, 1.98, z+.14, wood, oak)
			AddBox(m, x-.105, .42, z-.105, x+.105, .51, z+.105, oak, oak)
			AddBox(m, x-.22, 1.74, z-.12, x+.22, 1.83, z+.12, wood, oak)
			AddBox(m, x-.104, 1.83, z-.26, x+.104, 1.95, z+.26, wood, wood)
			if x > 0 {
				sign := -z
				v := math3d.V3
				m.AddQuadEx(v(x+.09, 1.34, z), v(x+.09, 1.52, z), v(x+.09, 1.84, z+.40*sign), v(x+.09, 1.84, z+.58*sign), wood, 1, 0, true)
			}
			AddBox(m, x-.105, 1.34, z-.105, x+.105, 1.39, z+.105, oak, oak)
		}
		for b := range 5 {
			z := float32(b)*.48 - 1.2
			AddBox(m, x-.08, 1.82, z, x+.08, 1.97, z+.48, wood, oak)
		}
	}
	for _, z := range []float32{-1, 1} {
		for b := range 6 {
			x := float32(b)*.5 - 1.5
			AddBox(m, x, 1.84, z-.08, x+.5, 2, z+.08, wood, wood)
		}
		AddBox(m, -.06, 2, z-.06, .06, 2.68, z+.06, wood, wood)
		for _, sign := range []float32{-1, 1} {
			m.AddQuadEx(math3d.V3(sign*.12, 2, z), math3d.V3(sign*.29, 2, z), math3d.V3(sign*.83, 2.32, z), math3d.V3(sign*.71, 2.4, z), wood, 1, 0, true)
			m.AddQuadEx(math3d.V3(sign*.9, 1.85, z), math3d.V3(sign*1.07, 1.85, z), math3d.V3(sign*1.3, 1.62, z), math3d.V3(sign*1.3, 1.45, z), wood, 1, 0, true)
		}
	}
	tiledRoof(m, 1.77, 1.32, math3d.HexRGB(0x384F64))
	paperLantern(m, 1.36, 1.88, 1.25)
	paperLantern(m, -.73, 1.87, 1.055)
	cabinet(m, .96, .46, .18, 1.03)
	cabinet(m, .96, -.10, .18, 1.03)
	// The equipment bay routes two feeds to a rear distribution panel.
	copper, brass := math3d.HexRGB(0xB76432), math3d.HexRGB(0xF2B764)
	AddBox(m, 1.02, .18, -.89, 1.22, 1.54, -.43, iron, iron.Mul(.82))
	for _, z := range []float32{-.765, -.567} {
		AddBox(m, 1.21, .38, z-.033, 1.29, 1.45, z+.033, copper, copper)
		AddBox(m, 1.21, 1.38, z-.052, 1.30, 1.48, z+.052, brass, brass)
		AddBox(m, 1.21, .42, z-.053, 1.30, .50, z+.053, brass, brass)
	}
	AddBox(m, 1.23, 1.39, -.79, 1.284, 1.45, .42, copper, copper)
	AddBox(m, 1.22, 1.21, .354, 1.29, 1.46, .415, copper, copper)
	AddBox(m, .95, 1.20, .35, 1.30, 1.273, .42, brass, copper)
	// A tool drawer beneath each end of the desktop.
	for _, x := range []float32{-.95, .46} {
		AddBox(m, x-.155, .18, .34, x+.155, .66, .90, oak, oak)
		for i := range 2 {
			h := float32(i)*.22 + .21
			facade(m, x-.14, h, x+.14, h+.2, .92, wood, 0)
			facade(m, x-.05, h+.12, x+.05, h+.15, .94, iron, 0)
		}
	}
	// Leave a recess in the front board for the keyboard. Separate
	// narrow boards also keep the screen feet clear of their neighbours.
	board := func(a, b, z0, z1 float32) {
		v := math3d.V3
		m.AddQuad(v(a, .76, z0), v(a, .76, z1), v(b, .76, z1), v(b, .76, z0), math3d.HexRGB(0xECAC61))
	}
	for i := range 6 {
		x := float32(i)*.30 - 1.14
		board(x, x+.30, .27, .51)
		board(x, x+.30, .51, .73)
		facade(m, x, .66, x+.30, .76, .96, wood, 0)
	}
	board(-1.14, -.55, .73, .96)
	board(-.55, .108, .935, .96)
	board(.108, .313, .73, .96)
	board(.313, .478, .73, .96)
	board(.478, .66, .73, .96)
	v := math3d.V3
	m.AddQuad(v(.66, .66, .27), v(.66, .76, .27), v(.66, .76, .96), v(.66, .66, .96), wood.Mul(.86))
	// Recessed screen and status bars set flush in the bezel.
	for i, x := range []float32{-.55, .08} {
		AddBox(m, x-.04, .76, .52, x+.04, .9, .6, iron, iron)
		v := math3d.V3
		m.AddQuad(v(x+.283, .87, .54), v(x+.283, 1.31, .54), v(x+.283, 1.31, .63), v(x+.283, .87, .63), iron)
		m.AddQuad(v(x-.283, 1.31, .54), v(x-.283, 1.31, .63), v(x+.283, 1.31, .63), v(x+.283, 1.31, .54), iron)
		facade(m, x-.283, .87, x+.283, .917, .63, iron, 0)
		facade(m, x-.283, 1.268, x+.283, 1.31, .63, iron, 0)
		facade(m, x-.283, .917, x-.24, 1.268, .63, iron, 0)
		facade(m, x+.24, .917, x+.283, 1.268, .63, iron, 0)
		bg := math3d.HexRGB(0x176B80)
		facade(m, x-.24, .917, x+.24, .975, .63, bg, .76)
		for j := range 4 {
			y := .975 + float32(j)*.07325
			length := .089 + .055*float32((i+j*2)%3)
			color := math3d.HexRGB(0x86FFE8)
			if j == 3 {
				color = brass
			}
			facade(m, x-.24, y, x-.174, y+.028, .63, bg, .76)
			facade(m, x-.174, y, x-.119, y+.028, .63, color, .96)
			facade(m, x-.119, y, x-.074, y+.028, .63, bg, .76)
			facade(m, x-.074, y, x+length-.045, y+.028, .63, color, .94)
			facade(m, x+length-.045, y, x+.24, y+.028, .63, bg, .76)
			facade(m, x-.24, y+.028, x+.24, y+.07325, .63, bg, .76)
		}
	}
	for i := range 7 {
		x := -.55 + .094*float32(i)
		AddBox(m, x, .76, .73, x+.094, .79, .935, iron, iron)
		for j := range 2 {
			z := .756 + float32(j)*.083
			AddBox(m, x+.012, .79, z, x+.081, .805, z+.056, iron.Mul(2.4), iron)
		}
	}
	AddCylinder(m, .205, .76, .854, .069, .05, .05, 7, stone, iron)
	AddCylinder(m, .405, .76, .80, .063, .077, .15, 7, wood, math3d.HexRGB(0xE2E9D8))
	AddCylinder(m, .405, .91, .80, .06, .06, .012, 7, oak, oak)
	// A low stool leaves a clear view of the keyboard and both displays.
	for _, x := range []float32{-.46, .04} {
		AddBox(m, x-.035, .18, 1.10, x+.035, .48, 1.28, wood, oak)
	}
	for i := range 2 {
		x := float32(i)*.35 - .56
		AddBox(m, x, .46, 1.06, x+.35, .54, 1.32, wood, oak)
	}
	// Warm task light opposite the cool server LEDs.
	AddBox(m, -1.02, .76, .55, -.97, 1.42, .61, iron, iron)
	AddBox(m, -1.03, 1.4, .55, -.96, 1.45, .86, iron, iron)
	AddBoxEx(m, -1.09, 1.27, .72, -.90, 1.4, .90, wood, math3d.HexRGB(0xFFCA60), 1, .95)
	AddPyramid(m, -.995, 1.4, .81, .15, .15, .10, oak)
	// A slatted equipment shelf against the back wall.
	for _, h := range []float32{.36, .93, 1.50} {
		AddBox(m, -1.26, h, -1.02, 1.25, h+.08, -.65, wood, oak)
	}
	for i := range 4 {
		x := float32(i)*.56 - 1.14
		AddBox(m, x, .44, -.98, x+.49, .83, -.68, iron, iron)
		facade(m, x+.08, .65, x+.35, .70, -.66, math3d.HexRGB(0x59E2D9), .82)
		AddBox(m, x, 1.01, -.98, x+.45, 1.29, -.68, wood, oak)
	}
	return m
}
