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
func tiledRoof(m *Mesh, halfSpan, halfDepth float32, tile, capColor math3d.ColorRGB) {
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
					m.AddQuad(b, a, d, c, tile.Mul(1+.03*float32(i%2)))
					if i > 0 {
						h := v(0, .015, 0)
						m.AddQuad(b.Add(h), a.Add(h), a.Lerp(d, .07), b.Lerp(c, .07), shadow)
					}
				} else {
					// A narrow crown, broad lit shoulder and recessed
					// gutter, continued from one clay course to the next.
					lip, rib := v(0, .025, 0), v(0, .056, 0)
					c, d = c.Add(lip), d.Add(lip)
					e, f := a.Lerp(b, .28).Add(rib), d.Lerp(c, .28).Add(rib)
					g, h := a.Lerp(b, .60).Add(rib), d.Lerp(c, .60).Add(rib)
					clay := tile.Mul(.98 + .054*float32((j+2*i)%4))
					m.AddQuad(a, e, f, d, clay.Mul(1.12))
					m.AddQuad(e, g, h, f, clay)
					m.AddQuad(g, b, c, h, clay.Mul(.82))
					m.AddQuad(d.Sub(lip), d, f, f.Sub(lip), shadow)
					m.AddQuad(f.Sub(lip), f, h, h.Sub(lip), shadow)
					m.AddQuad(h.Sub(lip), h, c, c.Sub(lip), shadow)
					if i == courses-1 {
						// Cap the open mouth of each barrel tile.
						base := v(-.012, -.146, 0)
						m.AddQuad(d.Add(base), d, c, c.Add(base), timber.Mul(.54))
						tip := d.Lerp(c, .46).Add(v(.026, -.031, 0))
						roofBoss(m, tip, v(0, 0, -1), .117, shadow)
						roofBoss(m, tip.Add(v(.05, 0, 0)), v(0, 0, -1), .082, capColor)
						roofBoss(m, tip.Add(v(.082, 0, 0)), v(0, 0, -1), .041, capColor.Mul(.61))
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
			glint := v(0, .027, .018)
			m.AddQuadEx(a.Add(glint), b.Add(glint), b.Add(q), a.Add(q), capColor, 1, .46, false)
			m.AddQuad(a.Add(v(0, .115, -.104)), a.Add(v(0, .115, .012)), b.Add(v(0, .115, .012)), b.Add(v(0, .115, -.104)), tile.Mul(1.5))
		}
	}
	tileRidge(m, halfDepth, crest, tile, capColor)
}

// Suspended octagonal paper shades. Each fold has a warm centre and
// deeper red shoulders, bound by the same brass as the door furniture.
func paperLantern(m *Mesh, x, y, z float32) {
	red, gold, cord := math3d.HexRGB(0xD22A1D), math3d.HexRGB(0xF3AB4E), math3d.HexRGB(0x6C331F)
	AddBox(m, x-.017, y-.13, z-.017, x+.017, y, z+.017, cord, cord)
	AddCylinder(m, x, y-.136, z, .094, .089, .042, 8, gold, cord)
	for i := range 8 {
		fold := func(k int, r, h float32) math3d.Vec3 {
			a := float64(k) * math.Pi / 4
			return math3d.V3(x+r*float32(math.Cos(a)), y-h, z+r*float32(math.Sin(a)))
		}
		a, b := fold(i, .186, .225), fold(i+1, .186, .225)
		c, d := fold(i, .186, .395), fold(i+1, .186, .395)
		m.AddQuadEx(a, fold(i, .077, .13), fold(i+1, .077, .13), b, red, 1, .55, false)
		m.AddQuadEx(c, a, b, d, math3d.HexRGB(0xFF4323).Mul(1-.18*float32(i%2)), 1, .88, false)
		m.AddQuadEx(fold(i, .077, .49), c, d, fold(i+1, .077, .49), red, 1, .58, false)
		if i <= 2 {
			m.AddQuadEx(c, a, a.Lerp(b, .057), c.Lerp(d, .057), gold, 1, .82, false)
			if i < 2 {
				center := a.Lerp(d, .5).Add(math3d.V3(.026, 0, .026))
				arm, height := b.Sub(a).Mul(.241), math3d.V3(0, .041, 0)
				m.AddQuadEx(center.Add(arm), center.Add(height), center.Sub(arm), center.Sub(height), gold, 1, .96, true)
			}
		}
	}
	AddCylinder(m, x, y-.523, z, .085, .094, .042, 8, gold, gold)
	AddOctahedron(m, x, y-.556, z, .045, .056, .045, gold)
	AddCylinder(m, x, y-.806, z, .048, .021, .211, 6, red, red)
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
	tiledRoof(m, 1.76, z-.09, roof, roof.Mul(1.55))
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
	wood := math3d.HexRGB(0xC66A33)
	oak := math3d.HexRGB(0x8D4124)
	stone := math3d.HexRGB(0xDCCAB7)
	iron := math3d.HexRGB(0x283449)
	for i := range 5 {
		x := float32(i)*.696 - 1.74
		for j := range 4 {
			z := float32(j)*.70 - 1.4
			m.AddQuad(math3d.V3(x, .18, z), math3d.V3(x, .18, z+.7), math3d.V3(x+.696, .18, z+.7), math3d.V3(x+.696, .18, z), stone.Mul(.87-.035*float32((i+j)%2)-.16*float32(3-j)/3))
		}
	}
	facade(m, -1.74, 0, 1.74, .18, 1.4, stone.Mul(.76), 0)
	m.AddQuad(math3d.V3(1.74, 0, -1.4), math3d.V3(1.74, .18, -1.4), math3d.V3(1.74, .18, 1.4), math3d.V3(1.74, 0, 1.4), stone.Mul(.76))
	for _, x := range []float32{-1.33, 1.33} {
		for _, z := range []float32{-1, 1} {
			workshopPost(m, x, z, wood, oak, stone)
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
		if z < 0 {
			continue
		}
		AddBox(m, -.06, 2, z-.06, .06, 2.68, z+.06, wood, wood)
		for _, sign := range []float32{-1, 1} {
			// Short gable panels keep the sloping verge in front.
			for i := range 4 {
				x0 := sign * .265 * float32(i)
				x1 := x0 + sign*.265
				h := 2.55 - .115*float32(i)
				m.AddQuadEx(math3d.V3(x0, 2, z-.085), math3d.V3(x1, 2, z-.085), math3d.V3(x1, h-.115, z-.085), math3d.V3(x0, h, z-.085), stone, 1, 0, true)
			}
			m.AddQuadEx(math3d.V3(sign*.12, 2, z), math3d.V3(sign*.29, 2, z), math3d.V3(sign*.83, 2.32, z), math3d.V3(sign*.71, 2.4, z), wood, 1, 0, true)
			m.AddQuadEx(math3d.V3(sign*.9, 1.85, z), math3d.V3(sign*1.07, 1.85, z), math3d.V3(sign*1.3, 1.62, z), math3d.V3(sign*1.3, 1.45, z), wood, 1, 0, true)
		}
	}
	tiledRoof(m, 1.77, 1.32, math3d.HexRGB(0x344461), math3d.HexRGB(0xFFC266))
	roofBoss(m, math3d.V3(0, 2.093, 1.19), math3d.V3(1, 0, 0), .14, wood)
	roofBoss(m, math3d.V3(0, 2.093, 1.26), math3d.V3(1, 0, 0), .088, math3d.HexRGB(0xF6B153))
	for _, x := range []float32{-.888, 1.071} {
		AddBox(m, x-.035, 1.819, 1.035, x+.035, 1.896, 1.287, wood, oak)
		paperLantern(m, x, 1.829, 1.236)
	}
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
		m.AddQuad(v(a, .76, z0), v(a, .76, z1), v(b, .76, z1), v(b, .76, z0), math3d.HexRGB(0xEBA55D).Mul(.77+.26*z0))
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
		bg := math3d.HexRGB(0x0F6F6A)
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
	AddCylinder(m, .373, .76, .80, .063, .077, .15, 7, wood, math3d.HexRGB(0xE2E9D8))
	AddCylinder(m, .373, .91, .80, .06, .06, .012, 7, oak, oak)
	// A low stool leaves a clear view of the keyboard and both displays.
	for _, x := range []float32{-.46, .04} {
		for _, z := range []float32{1.104, 1.293} {
			AddBox(m, x-.032, .18, z-.032, x+.032, .48, z+.032, wood, oak)
		}
		AddBox(m, x-.024, .292, 1.104, x+.024, .327, 1.293, wood, oak)
	}
	for i := range 4 {
		x := -.56 + float32(i)*.175
		AddBox(m, x, .46, 1.048, x+.175, .54, 1.186, wood.Mul(1.07), oak)
		AddBox(m, x, .46, 1.186, x+.175, .54, 1.333, wood.Mul(1.13), oak)
	}
	// Warm task light opposite the cool server LEDs.
	AddBox(m, -1.02, .76, .55, -.97, 1.42, .61, iron, iron)
	AddBox(m, -1.03, 1.4, .55, -.96, 1.45, .86, iron, iron)
	AddBoxEx(m, -1.09, 1.27, .72, -.90, 1.4, .90, wood, math3d.HexRGB(0xFFCA60), 1, .95)
	AddPyramid(m, -.995, 1.4, .81, .15, .15, .10, oak)
	// A shaded plaster partition behind the workstation.
	facade(m, -1.31, .18, 1.28, 1.84, -.85, stone.Mul(.7), 0)
	m.AddQuad(v(-1.30, .18, -.85), v(-1.30, 1.84, -.85), v(-1.30, 1.84, .87), v(-1.30, .18, .87), stone.Mul(.58))
	return m
}

const (
	bridgeHalfSpan  = 1.8
	bridgeTreads    = 16
	bridgeHalfWidth = .9
	treadWidth      = 2 * bridgeHalfSpan / bridgeTreads
)

func bridgeCrown(x float32) float32 {
	return 1.09 * (1 - (x/bridgeHalfSpan)*(x/bridgeHalfSpan))
}

// BridgeDeckHeight returns the height of a tread at a local X coordinate.
func BridgeDeckHeight(x float32) float32 {
	if x <= -bridgeHalfSpan || x >= bridgeHalfSpan {
		return 0
	}
	step := min(int((x+bridgeHalfSpan)/treadWidth), bridgeTreads-1)
	return bridgeCrown((float32(step)+.5)*treadWidth - bridgeHalfSpan)
}

// bridgeVault lays the cut-stone ring on two concentric ellipses.
// The soffit and the faces use the same vertices at the canal opening.
func bridgeVault(m *Mesh) {
	v, rgb := math3d.V3, math3d.HexRGB
	ashlar, mortar, limestone := rgb(0xD3BDA6), rgb(0x7C695F), rgb(0xF5D9BD)
	const stones = 15 // one central keystone
	const z = bridgeHalfWidth
	joint := func(i int) (math3d.Vec3, math3d.Vec3) {
		s, c := math.Sincos(float64(i) * math.Pi / stones)
		return v(-1.11*float32(c), .91*float32(s)-.095, z), v(-1.34*float32(c), 1.132*float32(s)-.095, z)
	}
	for i := range stones {
		a, d := joint(i)
		b, c := joint(i + 1)
		back := v(0, 0, -2*z)
		m.AddQuad(a, a.Add(back), b.Add(back), b, mortar.Mul(1.18+.25*float32(i%2)))
		sill := func(p math3d.Vec3) math3d.Vec3 { return v(p.X, bridgeCrown(p.X)+.129, z) }
		m.AddQuad(d, c, sill(c), sill(d), ashlar.Mul(1.06+.12*float32(i%3)))
		// An eased edge on each voussoir catches the light above the
		// mortar. The keystone uses a lighter cut.
		tone := limestone.Mul(1.36 + .08*float32((i*3)%4))
		if i == stones/2 {
			tone = limestone.Mul(1.7)
		}
		e, f := a.Lerp(b, .055), d.Lerp(c, .055)
		p, q := a.Lerp(b, .10), d.Lerp(c, .10)
		m.AddQuad(a, e, f, d, mortar)
		m.AddQuad(e, p, q, f, limestone.Mul(2.1))
		m.AddQuad(p, b, c, q, tone)
	}
	// Splayed abutments fill the gap between the vault and the banks.
	for _, side := range []float32{-1, 1} {
		for i := range 3 {
			x := 1.34 + (bridgeHalfSpan-1.34)*float32(i)/3
			y := 1.34 + (bridgeHalfSpan-1.34)*float32(i+1)/3
			a, b := min(x*side, y*side), max(x*side, y*side)
			m.AddQuad(v(a, -.095, z), v(b, -.095, z), v(b, bridgeCrown(b)+.09, z), v(a, bridgeCrown(a)+.09, z), ashlar.Mul(1.27-.15*float32(i%2)))
		}
	}
}

func bridgeStair(m *Mesh, i int, a, b float32) {
	v, rgb := math3d.V3, math3d.HexRGB
	limestone, riser := rgb(0xE1CCB9), rgb(0xAF9580)
	h := BridgeDeckHeight((a + b) * .5)
	below := BridgeDeckHeight(b + treadWidth*.5)
	// Offset the stone joints on adjacent treads. Leave the central
	// walking line uninterrupted, including on the split crown.
	shift := .102 * float32((i%2)*2-1)
	edge := float32(.745)
	if i == 0 || i == bridgeTreads-1 {
		edge = .888
	}
	edges := [...]float32{-edge, -.284 + shift, .284 + shift, edge}
	for j, z1 := range edges[1:] {
		z0 := edges[j]
		color := limestone.Mul(1 - .038*float32((i+j*2)%3))
		if j > 0 {
			m.AddQuad(v(a, h, z0), v(a, h, z0+.013), v(b, h, z0+.013), v(b, h, z0), riser)
			z0 += .013
		}
		m.AddQuad(v(a, h, z0), v(a, h, z1), v(b, h, z1), v(b, h, z0), color)
		if i >= bridgeTreads/2 {
			z0 = edges[j]
			lip := max(below, h-.024)
			if lip > below {
				m.AddQuad(v(b, below, z0), v(b, lip, z0), v(b, lip, z1), v(b, below, z1), riser.Mul(.85+.06*float32((i+j)%3)))
			}
			m.AddQuad(v(b, lip, z0), v(b, h, z0), v(b, h, z1), v(b, lip, z1), color)
		}
	}
}

// BuildStoneArchBridge spans the canal along X with a stepped walking
// line between the two carved balustrades.
func BuildStoneArchBridge() *Mesh {
	m := New("stone_arch_bridge")
	bridgeVault(m)
	for i := range bridgeTreads {
		a, b := float32(i)*treadWidth-bridgeHalfSpan, float32(i+1)*treadWidth-bridgeHalfSpan
		bridgeStair(m, i, a, b)
	}
	return m
}

// The parapets sort with the walkers. Keep the walking lanes clear and
// the far parapet behind the feet while the near wall hides the ankles.
func buildBridgeRails() *Mesh {
	m := New("bridge_rails")
	posts := [...]float32{-1.69, -.85, 0, .85, 1.69}
	for _, z := range []float32{-.81, .81} {
		for i, right := range posts[1:] {
			bridgePanel(m, posts[i]+.077, right-.077, z)
		}
		for _, x := range posts {
			bridgePost(m, x, z)
		}
	}
	// A six-petal stone rosette on the keystone, with a chamfered rim.
	y := bridgeCrown(0) - .03
	stone := math3d.HexRGB(0xE9D6C4)
	for i := range 12 {
		point := func(j int, radius, depth float32) math3d.Vec3 {
			s, c := math.Sincos(math.Pi * float64(j) / 6)
			return math3d.V3(.196*radius*float32(s), y+.126*radius*float32(c), bridgeHalfWidth+depth)
		}
		edge := func(j int) math3d.Vec3 { return point(j, .69-.43*float32(j%2), .087) }
		u, v := edge(i), edge(i+1)
		a, b := point(i, .84, .087), point(i+1, .84, .087)
		c, d := point(i, .19, .087), point(i+1, .19, .087)
		m.AddTri(d, c, point(i, 0, .096), math3d.HexRGB(0xFFA02C).Mul(1.9))
		m.AddQuad(v, u, c, d, stone.Mul(1.79))
		m.AddQuad(u, v, b, a, stone.Mul(.85))
		m.AddQuad(a, b, point(i+1, 1, .061), point(i, 1, .061), stone.Mul(1.34))
		m.AddQuad(point(i, 1, .061), point(i+1, 1, .061), point(i+1, 1, 0), point(i, 1, 0), stone.Mul(1.1))
	}
	return m
}

// The cross section follows the arch, with a recessed field
// between the sill and a chamfered handrail.
func bridgePanel(m *Mesh, left, right, z float32) {
	v, rgb := math3d.V3, math3d.HexRGB
	stone := rgb(0xF0D4BB).Mul(1.42)
	trim := rgb(0xE3CCB9)
	hollow := rgb(0xE9C3A4).Mul(1.17)
	const n = 4
	for i := range n {
		a, b := left+(right-left)*float32(i)/n, left+(right-left)*float32(i+1)/n
		band := func(h0, d0, h1, d1 float32, tone math3d.ColorRGB) {
			p, q := bridgeCrown(a), bridgeCrown(b)
			m.AddQuad(v(a, p+h0, z+d0), v(b, q+h0, z+d0), v(b, q+h1, z+d1), v(a, p+h1, z+d1), tone)
		}
		band(-.036, .098, .06, .098, stone.Mul(.76))
		band(.06, .098, .155, .098, stone.Mul(1.05))
		band(.155, .098, .175, .054, trim)
		band(.175, .054, .445, .058, hollow)
		band(.445, .058, .445, .09, hollow)
		band(.445, .09, .51, .09, stone)
		band(.51, .09, .53, .065, trim)
		band(.53, .065, .53, -.09, trim)
		// Split each leaf along a raised midrib, facing outwards
		// on the left and right halves of the carved stone panel.
		sprig := func(t, h, d float32) math3d.Vec3 {
			x := a + (b-a)*t
			return v(x, bridgeCrown(x)+h, z+d)
		}
		low, high := float32(.19), float32(.347)
		if i == 1 || i == 2 {
			high = .414
		}
		if i < n/2 {
			low, high = high, low
		}
		u, w := sprig(.025, low, .094), sprig(.975, high, .094)
		m.AddTri(u, w, sprig(.5, (low+high)*.5+.060, .079), trim.Mul(1.44))
		m.AddTri(w, u, sprig(.5, (low+high)*.5-.060, .079), trim.Mul(1.79))
	}
}

func bridgePost(m *Mesh, x, z float32) {
	v, rgb := math3d.V3, math3d.HexRGB
	h := bridgeCrown(x)
	stone, trim, gilt := rgb(0xD2BAA4), rgb(0xE9D0BD), rgb(0xFFA02C)
	block := func(r, low, high float32) {
		facade(m, x-r, h+low, x+r, h+high, z+r, stone.Mul(1.58), 0)
		m.AddQuad(v(x+r, h+low, z-r), v(x+r, h+high, z-r), v(x+r, h+high, z+r), v(x+r, h+low, z+r), stone)
		m.AddQuad(v(x-r, h+high, z-r), v(x-r, h+high, z+r), v(x+r, h+high, z+r), v(x+r, h+high, z-r), trim)
	}
	block(.107, -.104, .137)
	block(.084, .137, .57)
	facade(m, x-.051, h+.19, x+.051, h+.52, z+.09, stone.Mul(.85), 0)
	facade(m, x-.036, h+.21, x+.036, h+.504, z+.094, trim.Mul(1.48), 0)
	block(.116, .57, .65)
	// Brass ferrule, rounded stone petals and a gold tip.
	const petals = 6
	for i := range petals {
		point := func(j int, y, r float32) math3d.Vec3 {
			s, c := math.Sincos(2 * math.Pi * float64(j) / petals)
			return v(x+float32(c)*r, h+y, z+float32(s)*r)
		}
		p, q := point(i, .671, .091), point(i+1, .671, .091)
		a, b := point(i, .76, .098), point(i+1, .76, .098)
		tip := v(x, h+.89, z)
		c, d := point(i, .824, .05), point(i+1, .824, .05)
		m.AddQuadEx(point(i, .65, .085), p, q, point(i+1, .65, .085), gilt, 1, .33, false)
		m.AddQuad(p, a, b, q, trim)
		m.AddQuad(a, c, d, b, trim.Mul(1+.09*float32(i%2)))
		m.AddTriEx(c, tip, d, gilt, 1, .23, false)
	}
}

const (
	quayHeight float32 = .21
	towerX     float32 = 11.1
	towerZ     float32 = -3.5
)

// BuildRiverTown builds the east bank in world coordinates. The landing
// steps point down the canal, leaving a narrow passage for the boats.
func BuildRiverTown() *Mesh {
	m := New("river_town")
	riverQuay(m)
	riverPavilion(m)
	riverHouse(m, 7.81, -3.52, 1.05, .88, 1.46, true)
	riverHouse(m, 8.46, -5.61, .77, .74, 1.81, false)
	riverHouse(m, 13.85, -3.25, 1.01, .88, 1.39, true)
	riverTrees(m)
	return m
}

func riverQuay(m *Mesh) {
	rgb, v := math3d.HexRGB, math3d.V3
	stone, edge := rgb(0xCDC6AE), rgb(0x898E86)
	// Each row follows the bend in the bank. Short pavers let the painter
	// sort individual stones against the posts standing on them.
	rows := [...]struct{ left, right float32 }{
		{10.4, 12.1}, {8.15, 13.15}, {7.53, 14.23}, {6.65, 14.73},
		{6.11, 15.19}, {5.77, 15.55}, {5.77, 15.55}, {5.77, 15.55},
		{6.16, 15.55}, {6.16, 15.19}, {6.75, 15.19}, {9.38, 12.59},
	}
	for i, row := range rows {
		z := float32(i)*.52 - 7.43
		for j, a := 0, row.left; a < row.right; j++ {
			b := min(row.right, a+.76)
			if j == 0 && i%2 == 0 {
				b = a + .38
			}
			if row.right-b < .22 {
				b = row.right
			}
			c := stone.Mul(.90 + .026*float32((i*3+j*7+i*j)%6))
			// Shadow under the galleries, the two shop awnings and cypresses.
			switch {
			case a < 6.95 || z < -6.45 || (a > 13.1 && z < -4.95):
				c = rgb(0x80A562).Mul(.9 + .04*float32((i+j)%4))
			case (a > 9.15 && a < 12.2 && z > -5.37 && z < -2.55) ||
				(z > -4.98 && z < -2.14 && (a > 6.18 && a < 8.61 || a > 12.1 && a < 14.7)):
				c = c.Mul(.72)
			}
			m.AddQuad(v(a, quayHeight, z), v(a, quayHeight, z+.52), v(b, quayHeight, z+.52), v(b, quayHeight, z), c)
			if i+1 == len(rows) || a < rows[i+1].left || b > rows[i+1].right {
				t := edge.Mul(.89 + .04*float32(j%4))
				facade(m, a, -.22, b, .135, z+.52, t, 0)
				facade(m, a, .135, b, quayHeight, z+.52, c, 0)
			}
			a = b
		}
		x := row.right
		m.AddQuad(v(x, -.22, z), v(x, quayHeight, z), v(x, quayHeight, z+.52), v(x, -.22, z+.52), edge)
	}
	for i := range 4 {
		z := -1.19 + .167*float32(i)
		AddBox(m, 10.31, -.22, z, 11.89, .14-float32(i)*.078, z+.167, stone, edge)
	}

	// A timber unloading stage, pegged at each corner.
	timber := rgb(0xA56637)
	for i := range 8 {
		x := 7.18 + float32(i)*.25
		AddBox(m, x, .03, -1.72, x+.246, .126, -.77, timber.Mul(1.14+.13*float32(i%2)), timber.Mul(.67))
	}
	for _, x := range [...]float32{7.21, 9.15} {
		for _, z := range [...]float32{-1.57, -.81} {
			AddCylinder(m, x, -.21, z, .081, .073, .49, 6, timber.Mul(1.5), timber.Mul(.72))
		}
	}
	for i := range 3 {
		x := 7.4 + .29*float32(i)
		AddBox(m, x, .126, -1.39, x+.26, .41, -1.05, timber.Mul(1.42), timber)
		AddBox(m, x+.105, .127, -1.4, x+.146, .426, -1.041, rgb(0xFFD48D), rgb(0xDFB764))
	}
}

func riverPavilion(m *Mesh) {
	v, rgb := math3d.V3, math3d.HexRGB
	wood, ochre := rgb(0xA64325), rgb(0xF6B357)
	for level, r := range [...]float32{.95, .72, .525} {
		base := .305 + .976*float32(level)
		crown := base + .91
		if level == 0 {
			base = quayHeight
		} else {
			base += .234
		}
		for side := range 2 {
			// Wall plane and windows meet edge to edge at the jambs.
			fill := func(a, b, lo, hi float32, c math3d.ColorRGB, light float32) {
				if side == 0 {
					facade(m, towerX+a, lo, towerX+b, hi, towerZ+r, c, light)
					return
				}
				x := towerX + r
				m.AddQuadEx(v(x, lo, towerZ-a), v(x, lo, towerZ-b), v(x, hi, towerZ-b), v(x, hi, towerZ-a), c, 1, light, false)
			}
			n := 7 - level*2
			for j := range n {
				a := -r + 2*r*float32(j)/float32(n)
				b := -r + 2*r*float32(j+1)/float32(n)
				fill(a, b, base, base+.093, wood.Mul(.67), 0)
				fill(a, b, crown-.175, crown-.118, ochre, .27)
				fill(a, b, crown-.118, crown-.054, wood, .05)
				fill(a, a+.064, base+.093, crown-.175, wood, .12)
				fill(a+.064, b-.03, base+.093, crown-.175, rgb(0xFFD57E).Mul(1-.14*float32(j%2)), .78)
				fill(b-.03, b, base+.093, crown-.175, wood.Mul(.67), 0)
			}
		}
		riverEaves(m, r+.32, crown, level == 2)
	}
	for _, x := range [...]float32{9.86, 12.34} {
		paperLantern(m, x, 1.34, -2.21)
	}
	// Gilded lotus finial.
	AddCylinder(m, towerX, 3.65, towerZ, .153, .079, .134, 8, ochre, wood)
	AddOctahedron(m, towerX, 3.83, towerZ, .111, .104, .111, ochre)
	AddCylinder(m, towerX, 3.91, towerZ, .046, .01, .14, 6, ochre, ochre)
}

// Sweep the roof out from a narrow hip to four raised corners. A shallow
// middle course changes the pitch before the upward flare of the last tiles.
func riverEaves(m *Mesh, radius, y float32, top bool) {
	v, rgb := math3d.V3, math3d.HexRGB
	tile, fascia := rgb(0x32536A), rgb(0x74341D)
	start, rise := radius-.60, float32(.305)
	if top {
		start, rise = .096, .555
	}
	for side := range 4 {
		point := func(t, u float32) math3d.Vec3 {
			turn := u * u * u * u * t * t
			r := start + (radius-start)*t + .065*turn
			h := y + rise*(1-t)*(1-.75*t) + .213*turn
			switch side {
			case 0:
				return v(towerX+r*u, h, towerZ+r)
			case 1:
				return v(towerX+r, h, towerZ-r*u)
			case 2:
				return v(towerX-r*u, h, towerZ-r)
			default:
				return v(towerX-r, h, towerZ+r*u)
			}
		}
		n := 8
		if side >= 2 {
			n = 4
		}
		for j := range n {
			u, w := 2*float32(j)/float32(n)-1, 2*float32(j+1)/float32(n)-1
			for k := range 3 {
				in, out := float32(k)/3, float32(k+1)/3
				c := tile.Mul(.86 + .13*float32(j%2) + .06*float32(k))
				m.AddQuad(point(in, u), point(out, u), point(out, w), point(in, w), c)
			}
			a, b := point(1, u), point(1, w)
			lip, beam := v(0, .063, 0), v(0, .124, 0)
			m.AddQuad(a.Sub(lip), b.Sub(lip), b, a, tile.Mul(.55))
			m.AddQuad(a.Sub(beam), b.Sub(beam), b.Sub(lip), a.Sub(lip), fascia)
		}
		// Bright hip tile follows the crease from crest to eave.
		for k := range 3 {
			a, b := point(float32(k)/3, 1), point(float32(k+1)/3, 1)
			u := v(0, .078, 0)
			m.AddQuadEx(a, b, b.Add(u), a.Add(u), tile.Mul(1.45), 1, .12, true)
		}
	}
	if top {
		AddBox(m, towerX-start, y+rise-.04, towerZ-start, towerX+start, y+rise+.03, towerZ+start, tile, tile)
	}
}

// riverHouse faces the port. A whitewashed gable, a timber-framed shop
// front and a striped cotton awning are built separately from the tiled roof.
func riverHouse(m *Mesh, x, z, rx, rz, eave float32, awning bool) {
	v, rgb := math3d.V3, math3d.HexRGB
	plaster, timber := rgb(0xFFEDD1), rgb(0x704127)
	tile := rgb(0x48556B)
	front := z + rz
	for j := range 3 {
		a := x - rx + float32(j)*rx*2/3
		b := a + rx*2/3
		facade(m, a, quayHeight, b, .41, front, rgb(0x807B74), 0)
		facade(m, a, .41, a+.108, eave-.226, front, timber, 0)
		facade(m, a+.108, .41, b, .59, front, plaster, .07)
		facade(m, a+.108, .59, b, eave-.32, front, rgb(0xE7A76D), .56)
		facade(m, a+.108, eave-.32, b, eave-.226, front, plaster, .07)
	}
	facade(m, x+rx-.062, quayHeight, x+rx, eave, front+.033, timber, 0)
	// Set the lattice in a cut-out in the gable wall, aligned with the shop windows.
	const w, h = .84, .76
	const sill, lintel = .11 + .65*h, .11 + 1.555*h
	if awning {
		side := New("shop_return")
		lattice(side, -.02, 0)
		m.Merge(side, math3d.Transform{Pos: v(x+rx, .11, z), Scale: v(w, h, .72), Yaw: math.Pi / 2})
	}
	edges := [...]float32{z - rz, z - .42*w, z, z + .42*w, z + rz}
	for j, a := range edges[:4] {
		b := edges[j+1]
		wall := func(lo, hi float32, c math3d.ColorRGB) {
			m.AddQuad(v(x+rx, lo, a), v(x+rx, hi, a), v(x+rx, hi, b), v(x+rx, lo, b), c)
		}
		wall(quayHeight, .396, rgb(0x908377))
		wall(.396, sill, plaster)
		if !awning || j == 0 || j == 3 {
			wall(sill, lintel, plaster)
		}
		wall(lintel, eave, plaster)
	}
	// Blue-grey tiles turn up at the verges. Rounded ridge caps
	// overlap the thick verge boards at the two gables.
	const height = .49
	m.AddTri(v(x+rx, eave, front), v(x+rx, eave, z-rz), v(x+rx, eave+height, z), plaster)
	for _, sign := range [...]float32{-1, 1} {
		point := func(i int, t float32) math3d.Vec3 {
			up := float32(0)
			if i == 0 || i == 8 {
				up = .115 * t * t
			}
			return v(x+(rx+.164)*(float32(i)*.25-1), eave+height*(1-t)*(1-.48*t)+up, z+sign*(rz+.22)*t)
		}
		for i := range 8 {
			a, b := i, i+1
			if sign < 0 {
				a, b = b, a
			}
			c := tile.Mul(.91 + .14*float32(i%2))
			for k := range 3 {
				p, q := float32(k)/3, float32(k+1)/3
				m.AddQuad(point(a, p), point(a, q), point(b, q), point(b, p), c.Mul(1-.04*float32(k)))
			}
			u, w := point(a, 1), point(b, 1)
			lip := v(0, .092, 0)
			m.AddQuad(u.Sub(lip), w.Sub(lip), w, u, tile.Mul(.53))
		}
	}
	for i := range 4 {
		a := x - rx - .2 + float32(i)*(.5*rx+.1)
		AddBox(m, a, eave+.46, z-.061, a+.5*rx+.1, eave+.582, z+.061, tile.Mul(1.25), tile.Mul(.69))
	}
	if !awning {
		return
	}
	// Bolts of silk run down the counter face beneath the valance.
	for i, tone := range [...]uint32{0xBB5645, 0xFAB252, 0xFFE0A2, 0x388C82, 0x80BF9E} {
		a := x - .72 + float32(i)*.288
		b := a + .288
		facade(m, a, quayHeight, b, .56, front+.41, timber, 0)
		facade(m, a, .56, b, .63, front+.41, rgb(0xAB754D), 0)
		facade(m, a+.025, .343, b-.025, .63, front+.45, rgb(tone), .3)
		m.AddQuad(v(a+.025, .63, front+.16), v(a+.025, .63, front+.45), v(b-.025, .63, front+.45), v(b-.025, .63, front+.16), rgb(tone))
	}
	for i := range 7 {
		a := x - rx + .06 + float32(i)*(2*rx-.12)/7
		b := a + (2*rx-.12)/7
		c := rgb(0xD95C30)
		if i%2 == 1 {
			c = rgb(0xFFC277)
		}
		r, l := v(a, 1.096, front+.43), v(b, 1.096, front+.43)
		m.AddQuad(v(a, 1.18, front+.017), r, l, v(b, 1.18, front+.017), c)
		facade(m, a, .996, b, 1.096, front+.43, c, .24)
		m.AddTriEx(v(a, .996, front+.43), v((a+b)/2, .92, front+.43), v(b, .996, front+.43), c, 1, .24, false)
	}
	for _, a := range [...]float32{x - rx + .104, x + rx - .104} {
		AddBox(m, a-.029, quayHeight, front+.337, a+.029, 1.055, front+.396, timber, timber)
	}
}

func riverTrees(m *Mesh) {
	rgb := math3d.HexRGB
	wood := rgb(0x764C30)
	for i, tree := range [...][3]float32{{6.27, -3.06, 1.34}, {6.59, -4.62, 1.68}, {10.67, -6.48, 1.37}, {12.17, -5.81, 1.98}, {12.93, -5.36, 1.51}, {14.84, -4.92, 1.46}} {
		x, z, h := tree[0], tree[1], tree[2]
		AddCylinder(m, x, quayHeight, z, .083, .052, h*.45, 5, wood, wood)
		for k := range 3 {
			t := float32(k) * .208
			c := rgb(0x36705B).Mix(rgb(0x9BC250), .15+.30*float32(k)+.12*float32(i%2))
			AddOctahedron(m, x+t*.106, quayHeight+h*(.44+t), z, .478-.5*t, h*.293, .465-.54*t, c)
		}
	}
	for i, p := range [...][2]float32{{6.14, -2.44}, {6.44, -2.15}, {6.75, -2.26}, {9.4, -2.045}, {9.71, -2.1}, {12.67, -2.06}, {14.66, -1.89}, {14.88, -2.09}} {
		c := rgb(0x96B944)
		if i%2 == 1 {
			c = rgb(0x728A38)
		}
		AddOctahedron(m, p[0], .34, p[1], .291, .29, .256, c)
	}
}

// BuildStoneLantern turns the foot and stem as a single stepped profile,
// keeping the center of the paper light .9 units above the ground.
func BuildStoneLantern() *Mesh {
	m := New("stone_lantern")
	v, rgb := math3d.V3, math3d.HexRGB
	stone, dark, paper := rgb(0xDED0B9), rgb(0xA28D7B), rgb(0xFFE58A)
	bronze, honey := rgb(0xB87236), rgb(0xFFB432)
	type tier struct {
		r, y  float32
		color math3d.ColorRGB
	}
	profile := [...]tier{
		{.256, 0, dark}, {.256, .088, dark}, {.213, .129, stone},
		{.177, .129, stone}, {.177, .158, dark}, {.138, .20, stone},
		{.119, .226, dark}, {.104, .585, stone}, {.154, .629, dark},
	}
	for i := range 8 {
		a := v(1, 0, 0).RotateY((float32(i) + .5) * math.Pi / 4)
		b := v(1, 0, 0).RotateY((float32(i) + 1.5) * math.Pi / 4)
		for j, t := range profile[1:] {
			u := profile[j]
			lo, hi := v(0, u.y, 0), v(0, t.y, 0)
			m.AddQuad(lo.Add(a.Mul(u.r)), lo.Add(b.Mul(u.r)), hi.Add(b.Mul(t.r)), hi.Add(a.Mul(t.r)), t.color)
		}
	}
	AddBox(m, -.213, .695, -.213, .213, .773, .213, stone, dark)
	for i := range 4 {
		turn := func(x, y, z float32) math3d.Vec3 { return v(x, y, z).RotateY(float32(i) * math.Pi / 2) }
		// Carved lozenge on every other face of the octagonal foot.
		base := turn(0, .062, .272)
		l, r := turn(-.052, .062, .251), turn(.052, .062, .251)
		lo, hi := turn(0, .017, .237), turn(0, .107, .237)
		m.AddTri(l, lo, base, dark)
		m.AddTri(lo, r, base, bronze)
		m.AddTri(r, hi, base, stone)
		m.AddTri(hi, l, base, dark)
		// Flared shoulder beneath the bowl.
		m.AddQuad(turn(-.132, .62, .132), turn(.132, .62, .132), turn(.193, .695, .193), turn(-.193, .695, .193), stone.Mul(.86))
		// Split each window at the mullion so the lit panes never sort
		// in front of a post on the far side.
		panel := func(a, b, bottom, top float32, c math3d.ColorRGB, e float32) {
			m.AddQuadEx(turn(a, bottom, .158), turn(b, bottom, .158), turn(b, top, .158), turn(a, top, .158), c, 1, e, false)
		}
		panel(-.158, -.13, .773, 1.027, bronze, 0)
		panel(-.13, .13, .773, .81, honey, .76)
		panel(-.13, -.009, .81, .969, paper, 1)
		panel(.009, .13, .81, .969, paper, 1)
		panel(-.13, .13, .969, 1.027, honey, .67)
		panel(-.009, .009, .81, .969, bronze, .3)
		panel(.13, .158, .773, 1.027, bronze, 0)
		// Each corner sweeps up out of the eave's curved stone lip.
		edge := func(x float32) math3d.Vec3 { return turn(.284*x, 1.047+.07*x*x, .284) }
		for j := range 4 {
			a := float32(j)*.5 - 1
			left, right := edge(a), edge(a+.5)
			m.AddQuad(left.Sub(v(0, .045, 0)), right.Sub(v(0, .045, 0)), right, left, dark)
			p, q := turn(.16*a, 1.108, .16), turn(.16*(a+.5), 1.108, .16)
			m.AddQuad(left, right, q, p, stone.Mul(.88+.105*float32(j%2)))
			m.AddQuad(p, q, turn(.082*(a+.5), 1.209, .082), turn(.082*a, 1.209, .082), stone)
		}
	}
	AddBox(m, -.099, 1.209, -.099, .099, 1.244, .099, stone, dark)
	AddPyramid(m, 0, 1.244, 0, .078, .078, .128, stone)
	return m
}

// BuildWupengBoat lofts two strakes and a raised gunwale along the hull.
// The bow faces +Z, with the sculling oar tucked along the opposite end.
func BuildWupengBoat() *Mesh {
	m := New("wupeng_boat")
	v, rgb := math3d.V3, math3d.HexRGB
	hull, wood, canvas := rgb(0x914D29), rgb(0xC58440), rgb(0x2C3B58)
	brass, rope := rgb(0xF3B64B), rgb(0xEDC180)
	type section struct{ z, width, height float32 }
	stations := []section{{-.96, .19, .31}, {-.61, .39, .24}, {.10, .39, .24}, {.46, .39, .255}, {.73, .297, .28}, {.92, .22, .31}, {1.05, .12, .34}}
	for i, a := range stations[1:] {
		b := stations[i]
		// The exposed floorboards taper with the beam.
		m.AddQuad(v(-b.width*.9, .162, b.z), v(-a.width*.9, .162, a.z), v(a.width*.9, .162, a.z), v(b.width*.9, .162, b.z), wood.Mul(.65+.14*float32(i%2)))
		for _, side := range []float32{-1, 1} {
			p, q := v(side*b.width, b.height, b.z), v(side*a.width, a.height, a.z)
			keel0, keel1 := v(side*b.width*.76, -.02, b.z), v(side*a.width*.76, -.02, a.z)
			joint0, joint1 := keel0.Lerp(p, .46), keel1.Lerp(q, .46)
			rim := v(side*.058, 0, 0)
			m.AddQuadEx(keel0, joint0, joint1, keel1, hull.Mul(.64), 1, 0, true)
			// A narrow rubbing strip runs just below the rail.
			t0, t1 := p.Lerp(joint0, .24), q.Lerp(joint1, .24)
			m.AddQuadEx(joint0, t0, t1, joint1, hull, 1, 0, true)
			m.AddQuadEx(t0, p, q, t1, wood, 1, 0, true)
			m.AddQuadEx(p.Sub(rim), q.Sub(rim), q, p, wood.Mul(1.17), 1, 0, true)
			m.AddQuadEx(p.Sub(rim), p.Sub(v(rim.X, .047, 0)), q.Sub(v(rim.X, .047, 0)), q.Sub(rim), hull.Mul(.82), 1, 0, true)
		}
	}
	AddBox(m, -.12, 0, 1.02, .12, .34, 1.06, wood, hull)
	AddBox(m, -.19, 0, -.97, .19, .31, -.89, wood, hull)
	for _, z := range []float32{-.68, .31, .62} {
		AddBox(m, -.28, .167, z-.047, .28, .241, z+.047, wood, hull)
	}
	// The cloth is inset from the cane hoops. Leave the bow end open,
	// framing a pair of short bamboo blinds and a dark cabin beyond.
	const spans = 8
	for i := range spans {
		point := func(index int, z, r float32) math3d.Vec3 {
			s, c := math.Sincos(float64(index) * math.Pi / spans)
			return v(r*float32(c), .245+.96*r*float32(s), z)
		}
		cover := func(z0, z1, r float32, c math3d.ColorRGB) {
			m.AddQuadEx(point(i, z0, r), point(i+1, z0, r), point(i+1, z1, r), point(i, z1, r), c, 1, 0, true)
		}
		for j := range 3 {
			z := float32(j)*.41 - .69
			cover(z, z+.047, .405, brass)
			lip := z + .047
			m.AddQuad(point(i, lip, .405), point(i+1, lip, .405), point(i+1, lip, .359), point(i, lip, .359), brass.Mul(1.2))
			if j < 2 {
				cover(lip, lip+.032, .388, canvas.Mul(.64))
				cover(lip+.032, z+.41, .388, canvas.Mul(.87+.096*float32(i%3)))
			}
		}
		m.AddTri(v(0, .245, -.29), point(i, -.29, .38), point(i+1, -.29, .38), canvas.Mul(.53))
	}
	for _, side := range []float32{-1, 1} {
		x := side * .24
		// Turn the jambs back into the cabin under the front hoop.
		m.AddQuadEx(v(side*.169, .245, .035), v(side*.169, .245, .13), v(side*.169, .462, .13), v(side*.169, .462, .035), hull.Mul(.8), 1, 0, true)
		for j := range 5 {
			y := .245 + .046*float32(j)
			m.AddQuad(v(x-.071, y, .13), v(x+.071, y, .13), v(x+.071, y+.046, .13), v(x-.071, y+.046, .13), wood.Mul(.81+.18*float32(j%2)))
		}
	}
	// A recessed bulkhead shades the open passage between the blinds.
	m.AddQuad(v(-.26, .165, .05), v(.26, .165, .05), v(.26, .495, .05), v(-.26, .495, .05), canvas.Mul(.57))
	// The sculling oar rests on a brass pin. Its blade broadens and
	// flattens as it enters the water.
	AddBox(m, .14, .25, -.92, .23, .40, -.85, wood, hull)
	AddBox(m, .135, .39, -.925, .235, .445, -.845, brass, brass)
	handle, neck, tip := v(-.16, .50, -.63), v(.57, .19, -1.20), v(.84, -.02, -1.53)
	rim := v(.019, 0, .025)
	top := v(0, .036, 0)
	m.AddQuadEx(handle.Sub(rim), handle.Add(rim), neck.Add(rim), neck.Sub(rim), wood.Mul(1.18), 1, 0, true)
	m.AddQuadEx(handle.Add(rim), handle.Add(rim).Sub(top), neck.Add(rim).Sub(top), neck.Add(rim), hull, 1, 0, true)
	blade := tip.Add(v(0, .016, 0))
	m.AddQuadEx(neck.Add(rim), neck.Add(rim).Sub(top), tip.Add(rim.Mul(3)), blade.Add(rim.Mul(3)), hull, 1, 0, true)
	m.AddQuadEx(neck.Sub(rim), neck.Add(rim), blade, blade.Sub(rim.Mul(3)), hull, 1, 0, true)
	m.AddTriEx(neck.Add(rim), blade.Add(rim.Mul(3)), blade, wood, 1, 0, true)
	// A coil of hemp line around the bow cleat, inside the gunwale so
	// it can rise and fall with the boat.
	AddBox(m, -.156, .165, .71, .156, .282, .958, wood, hull)
	AddBox(m, -.04, .28, .81, .04, .378, .89, wood, hull)
	AddBox(m, -.09, .372, .82, .09, .402, .88, brass, hull)
	for i := range 8 {
		a := v(1, 0, 0).RotateY(float32(i) * math.Pi / 4)
		b := v(1, 0, 0).RotateY(float32(i+1) * math.Pi / 4)
		base := v(0, .318, .85)
		m.AddQuad(base.Add(a.Mul(.064)), base.Add(a.Mul(.129)), base.Add(b.Mul(.129)), base.Add(b.Mul(.064)), rope)
		m.AddQuad(base.Add(a.Mul(.129)).Sub(top), base.Add(b.Mul(.129)).Sub(top), base.Add(b.Mul(.129)), base.Add(a.Mul(.129)), rope.Mul(.71))
	}

	// Bow lamp with dark lacquer caps, amber paper and a short tassel.
	AddBox(m, -.23, .24, .49, -.18, .94, .54, wood, hull)
	AddBox(m, -.23, .91, .48, -.18, .96, .94, brass, wood)
	AddBox(m, -.22, .82, .81, -.19, .93, .84, hull, hull)
	AddBox(m, -.3, .79, .74, -.11, .84, .92, wood, hull)
	AddBox(m, -.3, .51, .74, -.11, .55, .92, brass, hull)
	AddBoxEx(m, -.23, .395, .805, -.18, .51, .855, brass, math3d.HexRGB(0xCC4422), 1, .45)
	for i := range 8 {
		angle := float32(i) * math.Pi / 4
		a := v(1, 0, 0).RotateY(angle)
		b := v(1, 0, 0).RotateY(angle + math.Pi/4)
		paper := math3d.HexRGB(0xFFAF39).Mul(.87 + .13*float32(i%2))
		lo, mid, hi := v(-.205, .54, .83), v(-.205, .70, .83), v(-.205, .79, .83)
		m.AddQuadEx(lo.Add(a.Mul(.096)), lo.Add(b.Mul(.096)), mid.Add(b.Mul(.14)), mid.Add(a.Mul(.14)), paper, 1, 1, false)
		m.AddQuadEx(mid.Add(a.Mul(.14)), mid.Add(b.Mul(.14)), hi.Add(b.Mul(.096)), hi.Add(a.Mul(.096)), paper, 1, 1, false)
	}
	return m
}
