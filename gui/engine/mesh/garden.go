package mesh

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

func buildBench() *Mesh {
	m := New("bench")
	wood, leg := math3d.HexRGB(0xCC894A), math3d.HexRGB(0x855133)
	for _, x := range []float32{-.54, .54} {
		AddBox(m, x-.065, 0, -.20, x+.065, .83, -.09, wood, leg)
		AddBox(m, x-.065, 0, .09, x+.065, .36, .20, wood, leg)
		AddBox(m, x-.09, .25, -.25, x+.09, .36, .25, leg, leg)
	}
	AddBox(m, -.54, .12, -.19, .54, .2, -.12, wood, leg)
	for i, z := range []float32{-.155, 0, .155} {
		AddBox(m, -.725, .36, z-.07, .725, .46, z+.07, wood.Mul(1-.05*float32(i)), wood.Mul(.82))
	}
	for _, y := range []float32{.54, .71} {
		AddBox(m, -.69, y, -.12, .69, y+.13, -.055, wood, wood.Mul(.88))
	}
	return m
}

// BuildGardenWall builds a whitewashed garden wall with an open moon gate
// and a pierced window. Its front faces +Z before the turn along the bank.
func BuildGardenWall() *Mesh {
	m := New("garden_wall")
	v, rgb := math3d.V3, math3d.HexRGB
	wall, brick, sill := rgb(0xF5EFDF), rgb(0x6D777B), rgb(0xAAA99D)
	// Each voussoir shares its outer edge with the plaster and its
	// inner edge with the stone reveal, preserving the round opening.
	const cx, cy, inside, outside = .95, .92, .776, .90
	const segments = 12
	for i := range segments {
		for _, side := range []float32{-1, 1} {
			point := func(index int, radius, z float32) math3d.Vec3 {
				s, c := math.Sincos(float64(index) * math.Pi / segments)
				return v(cx-radius*float32(c), cy+radius*float32(s)*side, z)
			}
			a, b := point(i, outside, .12), point(i+1, outside, .12)
			if side > 0 {
				m.AddQuad(a, b, v(b.X, 1.96, .12), v(a.X, 1.96, .12), wall)
			} else {
				m.AddQuad(v(a.X, 0, .12), v(b.X, 0, .12), b, a, wall)
			}
			outer := v(0, 0, .063)
			p, q := point(i, inside, .183), point(i+1, inside, .183)
			color := brick.Mul(.94 + .09*float32(i%3))
			if side < 0 {
				a, b, p, q = b, a, q, p
			}
			m.AddQuad(a, a.Add(outer), b.Add(outer), b, sill)
			m.AddQuad(p, q, b.Add(outer), a.Add(outer), color)
			back := v(0, 0, -.303)
			m.AddQuadEx(p, p.Add(back), q.Add(back), q, color.Mul(.83), 1, 0, true)
		}
	}
	AddBox(m, .45, 0, -.15, 1.45, .115, .31, sill, brick)

	// Use short spans to sort the window jambs and sloping tile ends
	// independently of the plaster panels surrounding the opening.
	const left, right, bottom, top = -1.60, -.86, .53, 1.27
	strip := func(x0, x1, y0, y1 float32) {
		for x := x0; x < x1-.001; x += .185 {
			facade(m, x, y0, min(x+.185, x1), y1, .12, wall, 0)
		}
	}
	strip(-2, left, .20, 1.50)
	strip(left, right, .20, bottom)
	strip(left, right, top, 1.50)
	strip(right, cx-outside, .20, 1.50)
	// Exposed blockwork at the foot of the wall.
	for i := range 5 {
		x := float32(i)*.41 - 2
		AddBox(m, x, 0, -.12, x+.41, .2, .156, sill, brick.Mul(1+.1*float32(i%2)))
	}
	facade(m, cx+outside, 0, 2, 1.96, .12, wall, 0)
	m.AddQuad(v(-2, .2, -.12), v(-2, .2, .12), v(-2, 1.50, .12), v(-2, 1.50, -.12), wall)
	addPiercedWindow(m, left, bottom, right-left)
	addGardenCoping(m, wall)
	addGardenPine(m)
	return m
}

func addPiercedWindow(m *Mesh, x, y, size float32) {
	v, rgb := math3d.V3, math3d.HexRGB
	frame, wood := rgb(0x868A82), rgb(0x70482F)
	for _, h := range []float32{y, y + size - .062} {
		AddBox(m, x-.04, h, -.12, x+size+.04, h+.062, .18, frame.Mul(1.23), frame)
	}
	for _, u := range []float32{x, x + size - .062} {
		AddBox(m, u, y+.062, -.12, u+.062, y+size-.062, .165, frame, frame)
	}
	center := v(x+size*.5, y+size*.5, .13)
	// Two nested diamonds tied into the surrounding stone frame.
	for i := range 4 {
		angle := float64(i) * math.Pi / 2
		s, c := math.Sincos(angle)
		a, b := v(float32(c), float32(s), 0), v(-float32(s), float32(c), 0)
		for _, radius := range []float32{.16, .316} {
			m.AddQuad(center.Add(a.Mul(radius)), center.Add(b.Mul(radius)), center.Add(b.Mul(radius-.05)), center.Add(a.Mul(radius-.05)), wood)
		}
		p := center.Add(a.Mul(.145))
		q := center.Add(a.Mul(.31))
		w := b.Mul(.018)
		m.AddQuad(p.Sub(w), q.Sub(w), q.Add(w), p.Add(w), wood)
	}
}

// The slate courses follow the stepped wall up to the moon gate.
func addGardenCoping(m *Mesh, wall math3d.ColorRGB) {
	v, slate := math3d.V3, math3d.HexRGB(0x525966)
	height := func(x float32) float32 {
		t := math3d.Clamp01((x + .75) / .8)
		return 1.50 + .46*t*t*(3-2*t)
	}
	for i := range 21 {
		x := float32(i)*.2 - 2.15
		y, z := height(x), height(x+.2)
		if i > 7 && i < 11 {
			m.AddQuad(v(x, 1.50, .12), v(x+.2, 1.50, .12), v(x+.2, z, .12), v(x, y, .12), wall)
		} else if i == 7 {
			m.AddTri(v(x, 1.50, .12), v(x+.2, 1.50, .12), v(x+.2, z, .12), wall)
		}
		a, b := v(x, y, .23), v(x+.2, z, .23)
		lip, ridge := v(0, .077, 0), v(0, .17, -.23)
		clay := slate.Mul(.94 + .09*float32(i%3))
		m.AddQuad(a, b, b.Add(lip), a.Add(lip), clay.Mul(.67))
		m.AddQuad(a.Add(ridge), a.Add(lip), b.Add(lip), b.Add(ridge), clay)
		m.AddQuad(a.Add(v(0, .077, -.46)), a.Add(ridge), b.Add(ridge), b.Add(v(0, .077, -.46)), clay.Mul(.75))
		cap := v(.048, .036, 0)
		m.AddQuad(a.Add(ridge), a.Add(lip), a.Add(lip).Add(cap), a.Add(ridge).Add(cap), clay.Mul(1.27))
		if i == 0 {
			m.AddTri(a.Add(lip), a.Add(ridge), a.Add(v(0, .077, -.46)), slate)
			m.AddQuad(a.Add(v(0, 0, -.46)), a, a.Add(lip), a.Add(v(0, .077, -.46)), slate.Mul(.63))
		}
	}
}

func addGardenPine(m *Mesh) {
	v := math3d.V3
	knee := v(-1.12, 1.72, -.41)
	crook := v(-.84, 2.21, -.43)
	addBranch(m, v(-.95, 0, -.43), knee, .145, .095)
	addBranch(m, knee, crook, .095, .067)
	addBranch(m, knee, v(-1.58, 1.98, -.41), .069, .036)
	addBranch(m, crook, v(-1.09, 2.73, -.4), .065, .043)
	addBranch(m, knee, v(-.49, 2, -.48), .062, .034)
	// Scalloped rims of three flat, fan-shaped layers.
	cloud := func(center math3d.Vec3, span float32, shade uint32) {
		const n = 12
		point := func(i int) math3d.Vec3 {
			r := .89 + .135*float32(i%2)
			return v(r, 0, 0).RotateY(float32(i%n) * 2 * math.Pi / n).MulVec(v(span, 1, .35))
		}
		peak := center.Add(v(-.035, .26, 0))
		for i := range n {
			a, b := point(i), point(i+1)
			color := math3d.HexRGB(shade).Mul(.97 + .05*float32(i%3))
			u, w := a.Mul(.65).Add(v(0, .174, 0)), b.Mul(.65).Add(v(0, .174, 0))
			m.AddTri(peak, center.Add(u), center.Add(w), color)
			m.AddQuad(center.Add(a), center.Add(b), center.Add(w), center.Add(u), color.Mul(.89))
			m.AddTri(center.Add(a), center.Add(v(0, -.09, 0)), center.Add(b), color.Mul(.6))
		}
	}
	cloud(v(-1.59, 1.96, -.41), .57, 0x579955)
	cloud(v(-.29, 1.95, -.48), .61, 0x55994F)
	cloud(v(-1.09, 2.72, -.4), .62, 0x6BAB52)
}

// addBranch joins two horizontal polygon rings with a taper.
func addBranch(m *Mesh, p, q math3d.Vec3, r0, r1 float32) {
	wood := math3d.HexRGB(0x815335)
	const n = 5
	for i := range n {
		a := math3d.V3(1, 0, 0).RotateY(float32(i) * 2 * math.Pi / n)
		b := math3d.V3(1, 0, 0).RotateY(float32(i+1) * 2 * math.Pi / n)
		m.AddQuad(p.Add(a.Mul(r0)), p.Add(b.Mul(r0)), q.Add(b.Mul(r1)), q.Add(a.Mul(r1)), wood)
	}
}

// BuildBambooGrove places sprays of narrow pointed leaves at the joints of
// a few tapering culms. Each shoot leans away from the center of the grove.
func BuildBambooGrove() *Mesh {
	m := New("bamboo_grove")
	v, rgb := math3d.V3, math3d.HexRGB
	stem, joint := rgb(0x82AA4A), rgb(0xC7D576)
	for i, p := range []math3d.Vec3{
		v(-.45, 2.02, -.23), v(.05, 2.64, -.3),
		v(-.26, 2.34, .33), v(.062, 1.86, .09),
	} {
		base := v(p.X, 0, p.Z)
		apex := v(1.3*p.X, p.Y, 1.52*p.Z)
		for j := range 4 {
			root, tip := base.Lerp(apex, float32(j)/4), base.Lerp(apex, float32(j+1)/4)
			r := .078 - float32(j)*.006
			collar := tip.Add(v(0, -.044, 0))
			for k := range 4 {
				a := v(r, 0, 0).RotateY(float32(k) * math.Pi / 2)
				b := v(r, 0, 0).RotateY(float32(k+1) * math.Pi / 2)
				m.AddQuad(root.Add(a), root.Add(b), collar.Add(b), collar.Add(a), stem)
				m.AddQuad(collar.Add(a), collar.Add(b), tip.Add(b.Mul(1.16)), tip.Add(a.Mul(1.16)), joint)
			}
			if j == 0 {
				continue
			}
			angle := float32(i)*1.6 + float32(j)*2.7
			sprig := tip.Add(v(.25, .21, 0).RotateY(angle))
			m.AddQuadEx(tip, tip.Add(v(0, -.047, 0)), sprig.Add(v(0, -.018, 0)), sprig, stem, 1, 0, true)
			if j == 3 {
				sheath := tip.Add(v(.03, 0, -.05))
				m.AddTriEx(sheath, tip.Add(v(-.03, 0, .04)), tip.Add(v(-.16, .24, .04).RotateY(angle)), joint, 1, 0, true)
			}
			for k := -1; k <= 1; k++ {
				yaw := angle + float32(k)*.85
				mid := sprig.Add(v(.19, .04, 0).RotateY(yaw))
				end := sprig.Add(v(.45, -.20-float32(k)*.10, 0).RotateY(yaw))
				width := v(0, .03, .09).RotateY(yaw)
				leaf := rgb(0x96C64C).Mul(.94 + float32(k)*.13)
				m.AddTriEx(sprig, mid.Add(width), mid.Sub(width), leaf, 1, .12, true)
				m.AddTriEx(mid.Add(width), end, mid.Sub(width), leaf.Mul(.95), 1, .13, true)
			}
		}
	}
	return m
}

// BuildWeepingWillow splits the trunk below the crown. Separate clusters
// let light through the trailing leaves and keep the branch forks visible.
func BuildWeepingWillow() *Mesh {
	m := New("weeping_willow")
	v, rgb := math3d.V3, math3d.HexRGB
	base, fork := v(.13, .63, .08), v(-.16, 1.24, .06)
	addBranch(m, v(0, 0, 0), base, .27, .16)
	addBranch(m, base, fork, .16, .13)
	addBranch(m, fork, v(.03, 2.32, -.22), .13, .075)
	addBranch(m, fork, v(-.66, 1.91, .34), .095, .055)
	addBranch(m, base, v(.59, 1.22, -.04), .11, .08)
	addBranch(m, v(.59, 1.22, -.04), v(.84, 2, -.16), .08, .05)
	addBranch(m, fork, v(.35, 1.85, .66), .095, .045)
	addWillowCrown(m, v(-.63, 1.91, .36), .65, 1.02, .2, rgb(0x83B83F))
	addWillowCrown(m, v(.81, 2.07, -.14), .76, 1.16, .6, rgb(0x9AC448))
	addWillowCrown(m, v(.03, 2.52, -.22), .83, .94, 1.3, rgb(0xB0D452))
	addWillowCrown(m, v(.5, 2.13, .49), .53, .66, 2.1, rgb(0x82B749))
	return m
}

func addWillowCrown(m *Mesh, center math3d.Vec3, radius, drop, phase float32, green math3d.ColorRGB) {
	v := math3d.V3
	const n = 8
	point := func(i int, r, h float32) math3d.Vec3 {
		angle := phase + float32(i%n)*2*math.Pi/n
		scale := .91 + .045*float32((i%n)*3%5)
		return center.Add(v(radius*r*scale, h*radius, 0).RotateY(angle))
	}
	peak := center.Add(v(-.09, .54*radius, .08))
	for i := range n {
		a, b := point(i, .64, .37), point(i+1, .64, .37)
		c, d := point(i, 1, 0), point(i+1, 1, 0)
		tone := green.Mul(.86 + .052*float32((i*3)%5))
		m.AddTri(peak, a, b, tone)
		m.AddQuad(c, d, b, a, tone.Mul(.95))

		// Lift the edge of each cluster before breaking it into trailing
		// leaves. Vary the length of neighbouring shoots independently.
		left, right := point(i, 1.1, -.39), point(i+1, 1.1, -.39)
		m.AddQuadEx(c, left, right, d, tone.Mul(.91), 1, 0, true)
		for j := range 2 {
			length := drop * (.37 + .13*float32((5*i+3*j)%7))
			start := left.Lerp(right, .24+.51*float32(j))
			width := right.Sub(left).Mul(.22)
			arc := start.Add(v(.10, -length*.52, .015))
			narrow := width.Mul(.6)
			end := start.Add(v(.035, -length, .06))
			leaf := tone.Mul(.94 + .18*float32(j))
			m.AddQuadEx(start.Sub(width), arc.Sub(narrow), arc.Add(narrow), start.Add(width), leaf, 1, .09, true)
			m.AddTriEx(arc.Sub(narrow), end, arc.Add(narrow), leaf, 1, .16, true)
			if j == 1 && length > .55 {
				tip := arc.Add(v(.14, -.22, 0))
				m.AddTriEx(arc, tip, arc.Add(v(.02, .19, .02)), leaf.Mix(math3d.HexRGB(0xD8EB70), .45), 1, .15, true)
			}
		}
	}
}

// BuildRockery carves the irregular opening through a Taihu limestone
// outcrop. A pair of low, mossy stones anchor the taller slab.
func BuildRockery() *Mesh {
	m := New("rockery")
	v, rgb := math3d.V3, math3d.HexRGB
	// Orient the broad face towards the garden, leaving the bed aisle clear.
	point := func(x, y, z float32) math3d.Vec3 {
		return v(x, y, z).RotateY(math.Pi / 4)
	}
	type section struct{ edge, hole math3d.Vec3 }
	rim := []section{
		{point(.32, .54, .06), point(.14, .56, .12)},
		{point(.26, .8, .12), point(.12, .70, .15)},
		{point(.35, 1.21, .06), point(.05, .81, .12)},
		{point(-.07, 1.05, .11), point(-.11, .75, .15)},
		{point(-.24, .87, .05), point(-.17, .62, .11)},
		{point(-.30, .58, .09), point(-.14, .51, .17)},
		{point(-.39, .21, .13), point(-.08, .40, .16)},
		{point(.13, .15, .19), point(.10, .45, .14)},
	}
	stone := rgb(0xA4ADB0)
	back := point(0, 0, -.20)
	for i, a := range rim {
		b := rim[(i+1)%len(rim)]
		tone := stone.Mul(.84 + .09*float32(i%4))
		m.AddTri(a.edge, b.edge, a.hole, tone)
		m.AddTri(b.edge, b.hole, a.hole, tone.Mul(.85))
		m.AddQuad(a.hole, b.hole, b.hole.Add(back), a.hole.Add(back), stone.Mul(.55))
		m.AddQuad(a.edge, a.edge.Add(back), b.edge.Add(back), b.edge, stone)
	}
	for _, p := range []math3d.Vec3{point(-.17, 0, .02), point(.22, 0, .08)} {
		AddCylinder(m, p.X, 0, p.Z, .246, .19, .23, 5, stone, stone.Mul(.82))
		AddOctahedron(m, p.X, .24, p.Z, .22, .14, .18, stone.Mul(.92))
		AddOctahedron(m, p.X-.03, .29, p.Z+.04, .15, .091, .16, rgb(0x748E42))
	}
	return m
}

// BuildWell lays open rings of individually cut stones. The half-block offset on
// alternate courses leaves a continuous inner wall around the water.
func BuildWell() *Mesh {
	m := New("garden_well")
	v, rgb := math3d.V3, math3d.HexRGB
	wood, dark, rope := rgb(0x985B36), rgb(0x5C382E), rgb(0xD9A65C)
	brass, iron := rgb(0xE9B45A), rgb(0x4D5362)
	AddCylinder(m, 0, .02, 0, .82, .82, .086, 12, rgb(0xACA892), rgb(0x807565))
	AddCylinder(m, 0, .12, 0, .54, .54, .19, 12, rgb(0x368B85), rgb(0x285875))
	for k := range 3 {
		y := .10 + .19*float32(k)
		r := float32(.698)
		if k == 2 {
			r = .773
		}
		for i := range 12 {
			a := float32(i)*math.Pi/6 + float32(k%2)*math.Pi/12
			p := func(radius, h, angle float32) math3d.Vec3 { return v(radius, h, 0).RotateY(angle) }
			b := a + math.Pi/6
			u, w := p(r, y, a), p(r, y, b)
			t := v(0, .18, 0)
			o, q := p(.472, y, a), p(.472, y, b)
			c := rgb(0xB8B6A8).Mul(.77 + float32((i*3+k)%5)*.051)
			if k == 2 {
				c = rgb(0xE1D7BD).Mul(1 - float32(i%3)*.046)
			}
			m.AddQuad(u, w, w.Add(t), u.Add(t), c.Mul(.86))
			m.AddQuad(q, o, o.Add(t), q.Add(t), c.Mul(.58))
			m.AddQuad(o.Add(t), u.Add(t), w.Add(t), q.Add(t), c)
			m.AddQuad(u.Add(t), w.Add(t), w.Add(t).Add(v(0, .013, 0)), u.Add(t).Add(v(0, .013, 0)), c.Mul(.48))
		}
	}
	// End plates, hardwood uprights and the pegged lintel.
	for _, x := range []float32{-.625, .625} {
		AddBox(m, x-.078, .62, -.124, x+.078, 1.84, .054, wood, wood)
		for _, y := range []float32{.67, 1.63} {
			AddBox(m, x-.104, y, -.148, x+.104, y+.11, .083, iron, iron)
			AddOctahedron(m, x, y+.055, .092, .034, .034, .02, brass)
		}
	}
	AddBox(m, -.87, 1.76, -.13, .87, 1.895, .075, wood.Mul(1.35), wood)
	AddBox(m, -.82, 1.335, -.095, .854, 1.43, .024, wood, dark)
	for i := range 7 {
		x := float32(i-3) * .078
		AddBox(m, x-.038, 1.26, -.16, x+.038, 1.493, .086, rope.Mul(.96+.16*float32(i%2)), rope)
	}
	for _, x := range []float32{-.309, .309} {
		AddBox(m, x-.047, 1.214, -.193, x+.047, 1.534, .121, wood, dark)
	}
	AddBox(m, -.015, .29, .076, .016, 1.395, .105, rope, rope)
	AddBox(m, .806, 1.032, -.082, .879, 1.423, .026, brass, iron)
	AddBox(m, .864, 1.024, -.071, 1.06, 1.092, .015, wood, wood)
	// Open bucket on the coping, with two hoops and a bent bail.
	for _, y := range []float32{.685, .896} {
		AddCylinder(m, .215, y, .55, .155, .159, .035, 8, iron, iron)
	}
	AddCylinder(m, .215, .705, .55, .145, .167, .18, 8, dark, wood.Mul(1.23))
	AddCylinder(m, .215, .924, .55, .136, .136, .011, 8, rgb(0x4A9DA3), dark)
	for _, x := range []float32{.08, .35} {
		AddBox(m, x-.014, .875, .537, x+.014, 1.094, .563, iron, iron)
	}
	AddBox(m, .069, 1.085, .534, .365, 1.119, .566, rope, wood)
	return m
}

// BuildProduceCart keeps the wheel spokes open against the grass. The
// runners, axles and wheels are independent of the slatted fruit crate.
func BuildProduceCart() *Mesh {
	m := New("produce_cart")
	v, rgb := math3d.V3, math3d.HexRGB
	honey, oak, iron := rgb(0xEBB566), rgb(0xAB6235), rgb(0x51433C)
	AddBox(m, -.27, .296, -.72, -.15, .407, .72, iron, iron)
	for _, side := range []float32{-1, 1} {
		z := side * .612
		p := func(r, angle, d float32) math3d.Vec3 {
			s, c := math.Sincos(float64(angle))
			return v(-.21+r*float32(c), .381+r*float32(s), z+d)
		}
		for i := range 12 {
			a, b := float32(i)*math.Pi/6, float32(i+1)*math.Pi/6
			m.AddQuad(p(.29, a, .055), p(.375, a, .055), p(.375, b, .055), p(.29, b, .055), oak)
			m.AddQuad(p(.375, a, .055), p(.375, a, -.055), p(.375, b, -.055), p(.375, b, .055), iron)
			if i%2 == 0 {
				m.AddQuad(p(.046, a-.4, 0), p(.315, a-.08, 0), p(.315, a+.08, 0), p(.046, a+.4, 0), honey)
			}
		}
		AddBox(m, -.29, .297, z-.078, -.13, .458, z+.078, honey, oak)
		AddOctahedron(m, -.21, .38, z+.09, .055, .055, .03, iron)
		z = side * .326
		AddBox(m, -.774, .374, z-.052, 1.49, .465, z+.052, honey, oak)
		AddBox(m, .56, .01, z-.048, .656, .382, z+.048, honey, oak)
		AddBox(m, 1.19, .371, z-.055, 1.47, .475, z+.055, iron, iron)
	}
	AddBox(m, -.84, .46, -.515, .84, .54, .515, honey, oak)
	for j := range 3 {
		y := .54 + float32(j)*.14
		for _, side := range []float32{-1, 1} {
			x, z := side*.811, side*.487
			c := honey.Mul(1 - .086*float32(j%2))
			AddBox(m, -.78, y, z-.039, .78, y+.11, z+.039, c, c.Mul(.82))
			AddBox(m, x-.038, y, -.494, x+.038, y+.11, .494, c, c.Mul(.83))
		}
	}
	for _, x := range []float32{-.77, 0, .77} {
		for _, z := range []float32{-.492, .492} {
			AddBox(m, x-.048, .464, z-.06, x+.048, .993, z+.06, honey, oak)
			AddOctahedron(m, x, .86, z+.069, .022, .025, .013, iron)
		}
	}
	// A paper lantern hangs clear of the fruit and the handles.
	AddBox(m, .737, .91, -.523, .805, 1.757, -.454, oak, oak)
	AddBox(m, .693, 1.719, -.527, 1.222, 1.791, -.45, honey, oak)
	AddBox(m, .723, 1.51, -.536, .821, 1.571, -.443, iron, iron)
	paperLantern(m, 1.146, 1.723, -.489)
	// Separate baskets of citrus and red fruit with a short dividing board.
	AddBox(m, -.035, .53, -.46, .035, .976, .46, honey, oak)
	for i := range 12 {
		x := float32(i%4)*.369 - .552
		z := float32(i/4-1)*.286 + .035*float32(i%2)
		y := .922 + .043*float32((i*7)%3)
		c := rgb(0xFFAD23)
		if x > 0 {
			c = rgb(0xE64D2F)
		}
		c = c.Mul(.96 + .054*float32(i%3))
		AddCylinder(m, x, y-.124, z, .108, .177, .136, 6, c, c.Mul(.79))
		AddCylinder(m, x, y, z, .18, .084, .123, 6, c.Mul(1.12), c)
		root := v(x, y+.12, z)
		yaw := float32(i) * 2.39
		m.AddTriEx(root, root.Add(v(.097, .084, -.067).RotateY(yaw)), root.Add(v(.188, .117, .011).RotateY(yaw)), rgb(0x88B53C), 1, .15, true)
	}
	return m
}

// A stamped octagonal cap. Its four facets meet at a raised centre,
// so the metal catches sunlight as the sky changes.
func roofBoss(m *Mesh, center, tangent math3d.Vec3, radius float32, metal math3d.ColorRGB) {
	up := math3d.V3(0, radius, 0)
	crown := center.Add(tangent.Cross(up).Mul(.23))
	arm := tangent.Mul(radius)
	for range 4 {
		m.AddQuadEx(crown, center.Add(arm), center.Add(arm.Add(up).Mul(.72)), center.Add(up), metal, 1, .41, false)
		arm, up = up, arm.Mul(-1)
	}
}

// Swept ridge with upturned end scrolls. Short segments keep the nearest
// end visible above the slanted tiles in the depth-sorted roof.
func tileRidge(m *Mesh, depth, crest float32, tile, metal math3d.ColorRGB) {
	v := math3d.V3
	sweep := func(a, b math3d.Vec3) {
		base, crown, mould := v(.138, -.067, 0), v(0, .152, 0), v(.138, .102, 0)
		m.AddQuad(a.Add(v(.138, -.171, 0)), a.Add(mould), b.Add(mould), b.Add(v(.138, -.171, 0)), tile.Mul(.84))
		m.AddQuad(a.Add(mould), a.Add(crown), b.Add(crown), b.Add(mould), tile.Mul(1.34))
		m.AddQuad(a.Add(crown), a.Sub(base), b.Sub(base), b.Add(crown), tile.Mul(1.06))
		trim := v(.164, .076, 0)
		m.AddQuadEx(a.Add(trim), a.Add(trim).Add(v(0, .022, 0)), b.Add(trim).Add(v(0, .022, 0)), b.Add(trim), metal, 1, .53, false)
	}
	for _, sign := range []float32{-1, 1} {
		last := v(0, crest+.121, 0)
		for i := 1; i <= 6; i++ {
			t := float32(i) / 6
			next := v(0, crest+.121+.168*t*t*t*t, sign*t*(depth+.135))
			if sign < 0 {
				sweep(next, last)
			} else {
				sweep(last, next)
			}
			last = next
		}
		end := last.Add(v(0, .032, 0))
		// Turn the glazed roll back into itself at the gable.
		roofBoss(m, end.Add(v(.137, 0, 0)), v(0, 0, -1), .147, tile)
		roofBoss(m, end.Add(v(.201, 0, 0)), v(0, 0, -1), .089, metal)
		roofBoss(m, end.Add(v(.244, 0, 0)), v(0, 0, -1), .042, tile)
		if sign > 0 {
			roofBoss(m, end.Add(v(0, 0, .141)), v(1, 0, 0), .122, metal)
		}
	}
	for _, z := range []float32{-.236, 0, .236} {
		roofBoss(m, v(.181, crest+.188, z), v(0, 0, -1), .101, metal)
		roofBoss(m, v(.225, crest+.188, z), v(0, 0, -1), .056, tile.Mul(1.4))
	}
}

// Layered stone foot, pegged bronze shoe and cantilevered dougong.
func workshopPost(m *Mesh, x, z float32, wood, oak, stone math3d.ColorRGB) {
	v, rgb := math3d.V3, math3d.HexRGB
	copper, brass := rgb(0xBB642B), rgb(0xFFC968)
	collar := func(rx, rz, y, h float32, top, side math3d.ColorRGB) {
		AddBox(m, x-rx, y, z-rz, x+rx, y+h, z+rz, top, side)
	}
	collar(.18, .18, .18, .043, stone.Mul(1.12), stone.Mul(.84))
	collar(.15, .15, .223, .202, stone, stone.Mul(.91))
	collar(.169, .169, .425, .031, stone.Mul(1.15), stone)
	collar(.096, .096, .59, .86, wood, wood)
	collar(.125, .125, .456, .134, brass, copper)
	if x < 0 && z < 0 {
		collar(.096, .096, 1.45, .48, wood, wood)
		return
	}
	for _, arm := range []math3d.Vec3{v(1, 0, 0), v(0, 0, -1)} {
		out := arm.Cross(v(0, 1, 0))
		center := v(x, .325, z).Add(out.Mul(.174))
		roofBoss(m, center, arm, .087, stone.Mul(.76))
		roofBoss(m, center.Add(out.Mul(.025)), arm, .053, stone.Mul(1.24))
		roofBoss(m, v(x, .528, z).Add(out.Mul(.139)), arm, .031, brass)
	}
	// A pair of corbels steps outward to carry both purlins.
	collar(.13, .13, 1.45, .123, wood, oak)
	for i := range 2 {
		h := 1.573 + float32(i)*.19
		s := .2 + float32(i)*.075
		collar(.098, s, h, .101, wood, wood.Mul(.92))
		collar(s, .109, h+.101, .089, wood, oak)
		roofBoss(m, v(x, h+.059, z+s+.02), v(1, 0, 0), .033, copper)
		roofBoss(m, v(x+s+.02, h+.146, z), v(0, 0, -1), .032, brass)
	}
}

// The character faces local +Z. Torso and head are sculpted in the rest
// pose. The arm and leg segments start at their proximal joint and point
// down local -Y. The same immutable meshes serve both sides of the body.
func buildHelperParts(key helperPartKey) *HelperMeshParts {
	v, rgb := math3d.V3, math3d.HexRGB
	coat, accent := key.coat, key.accent
	skin, boots, pants := rgb(0xFFD09F), rgb(0x673D30), rgb(0x28374D)
	leather, brass := rgb(0xAB522B), rgb(0xFFC369)
	body := New("helper_body")
	AddBox(body, -.18, .33, -.12, .18, .676, .12, coat, coat.Mul(.95))
	// Flared coat, contrast piping, obi and cross collar.
	for i := range 4 {
		panel := func(j int, y, r float32) math3d.Vec3 {
			x, z := [...]float32{-.18, .18, .18, -.18}[j%4], [...]float32{.12, .12, -.12, -.12}[j%4]
			return v(x*r, y, z*r)
		}
		body.AddQuad(panel(i, .278, 1.17), panel(i+1, .278, 1.17), panel(i+1, .401, 1.01), panel(i, .401, 1.01), coat)
		body.AddQuad(panel(i, .25, 1.18), panel(i+1, .25, 1.18), panel(i+1, .278, 1.17), panel(i, .278, 1.17), accent)
	}
	AddBox(body, -.184, .399, -.128, .184, .462, .128, accent, boots)
	body.AddQuad(v(-.148, .663, .13), v(-.016, .552, .13), v(.018, .594, .13), v(-.086, .663, .13), accent)
	body.AddQuad(v(-.046, .547, .132), v(-.009, .526, .132), v(.153, .663, .132), v(.08, .663, .132), accent)
	AddBox(body, -.034, .401, .133, .034, .465, .156, brass, brass)
	// A leather pack, brass latch and rolled sleeping mat are visible
	// when a helper turns away towards the workshop.
	for _, x := range [...]float32{-.135, .135} {
		AddBox(body, x-.021, .447, -.178, x+.021, .676, .138, leather, leather)
	}
	AddBox(body, -.156, .32, -.227, .156, .555, -.123, leather, leather)
	AddBox(body, -.16, .466, -.246, .16, .551, -.222, brass, leather.Mul(1.3))
	AddBox(body, -.031, .421, -.26, .031, .495, -.241, brass, brass)
	AddBox(body, -.191, .551, -.249, .191, .641, -.139, accent, accent.Mul(.9))
	for _, x := range [...]float32{-.112, .112} {
		AddBox(body, x-.021, .545, -.255, x+.021, .644, -.139, boots, boots)
	}
	head, eyes := New("helper_head"), New("helper_eyes")
	addHelperHead(head, eyes, key, skin)
	// Pitched sleeves can expose their bottom faces.
	sleeve := New("helper_sleeve")
	AddBox(sleeve, -.071, -.18, -.073, .071, .046, .073, coat.Mul(1.18), coat)
	arm := New("helper_cuff")
	AddBox(arm, -.07, -.118, -.071, .07, .042, .071, coat, coat)
	AddBox(arm, -.076, -.155, -.076, .076, -.102, .076, accent, accent)
	arm.AddQuad(v(-.076, -.155, -.076), v(.076, -.155, -.076), v(.076, -.155, .076), v(-.076, -.155, .076), accent)
	AddBox(arm, -.056, -.231, -.054, .056, -.149, .054, skin, skin)
	arm.AddQuad(v(-.056, -.231, -.054), v(.056, -.231, -.054), v(.056, -.231, .054), v(-.056, -.231, .054), skin)
	leg := New("helper_leg")
	AddBox(leg, -.063, -.167, -.066, .063, .028, .066, pants, pants)
	boot := New("helper_boot")
	AddBox(boot, -.082, 0, -.088, .082, .034, .143, boots, boots.Mul(.54))
	AddBox(boot, -.081, .034, -.081, .081, .118, .057, boots, boots)
	boot.AddQuad(v(-.081, .034, .143), v(.081, .034, .143), v(.081, .118, .057), v(-.081, .118, .057), boots.Mul(1.26))
	for _, dx := range [...]float32{-.081, .081} {
		boot.AddTriEx(v(dx, .034, .057), v(dx, .118, .057), v(dx, .034, .143), boots, 1, 0, true)
	}
	return &HelperMeshParts{Body: body, Head: head, Eyes: eyes, Sleeve: sleeve, Cuff: arm, Leg: leg, Boot: boot}
}

func addHelperHead(m, eyes *Mesh, key helperPartKey, skin math3d.ColorRGB) {
	v, rgb := math3d.V3, math3d.HexRGB
	hair := key.hair
	// The two forward facets meet on the nose line. The eye and cheek
	// marks share each facet's center to avoid sorting behind the skin.
	outline := [...]math3d.Vec3{
		v(-.16, 0, .203), v(0, 0, .203), v(.16, 0, .203), v(.244, 0, .119), v(.244, 0, -.135),
		v(.158, 0, -.222), v(-.158, 0, -.222), v(-.244, 0, -.135), v(-.244, 0, .119),
	}
	for i, a := range outline {
		b := outline[(i+1)%len(outline)]
		chin, cheek, brow := v(0, .64, 0), v(0, .708, 0), v(0, .973, 0)
		tone := skin
		if i >= 4 && i <= 6 {
			tone = hair
		}
		m.AddQuad(a.Mul(.71).Add(chin), b.Mul(.71).Add(chin), b.Add(cheek), a.Add(cheek), tone.Mul(.94))
		m.AddQuadEx(a.Add(cheek), b.Add(cheek), b.Add(brow), a.Add(brow), tone, 1, .16, false)
		// A rounded cap with a swept crown. The hat conceals the hair above its band.
		base := v(0, .963, 0)
		if i > 2 && i < 8 {
			base.Y = .847
		}
		edge := v(0, 1.044, 0)
		if key.hasHat {
			edge.Y = .987
			base.Y -= .022
		}
		m.AddQuad(a.Mul(1.011).Add(base), b.Mul(1.011).Add(base), b.Mul(1.024).Add(edge), a.Mul(1.024).Add(edge), hair)
		if !key.hasHat {
			c, d := a.Mul(.79).Add(v(-.026, 1.149, 0)), b.Mul(.79).Add(v(-.026, 1.149, 0))
			m.AddQuad(a.Mul(1.024).Add(edge), b.Mul(1.024).Add(edge), d, c, hair.Mul(1.38))
			m.AddTri(c, d, v(-.065, 1.178, .025), hair.Mul(1.62))
		}
	}
	for _, s := range [...]float32{-1, 1} {
		x := s * .08
		eyes.AddQuad(v(x-.032, -.044, .219), v(x+.032, -.044, .219), v(x+.032, .044, .219), v(x-.032, .044, .219), rgb(0x241916))
		eyes.AddQuadEx(v(x-.016, .013, .225), v(x+.003, .013, .225), v(x+.003, .034, .225), v(x-.016, .034, .225), rgb(0xFFF6DC), 1, .65, false)
		m.AddQuadEx(v(x-.04, .749, .223), v(x+.04, .749, .223), v(x+.04, .771, .223), v(x-.04, .771, .223), rgb(0xEC835C), 1, .19, false)
		m.AddTriEx(v(s*.249, .858, .118), v(s*.249, .926, -.011), v(s*.249, .786, .105), hair, 1, 0, true)
	}
	// A few uneven locks break up the hairline at the temples.
	for i := range 4 {
		x := -.153 + .076*float32(i)
		h := .911 + .017*float32(i%3)
		m.AddTri(v(x, .982, .216), v(x+.018, h, .221), v(x+.091, .982, .216), hair)
	}
	if key.hasHat {
		addStrawHat(m)
	} else {
		// Tied topknot and a jade hairpin leave a distinct silhouette at distance.
		AddCylinder(m, -.045, 1.119, -.084, .094, .088, .058, 6, key.accent, rgb(0xFD7446))
		AddOctahedron(m, -.045, 1.219, -.084, .14, .112, .135, hair.Mul(1.54))
		AddBox(m, -.229, 1.185, -.105, .081, 1.211, -.077, key.accent, key.accent)
		AddOctahedron(m, -.232, 1.199, -.091, .042, .046, .04, rgb(0x58EED1))
	}
}

func addStrawHat(m *Mesh) {
	v, rgb := math3d.V3, math3d.HexRGB
	const panels = 10
	for i := range panels {
		point := func(k int, r, h float32) math3d.Vec3 {
			return v(r, h, 0).RotateY(float32(k) * 2 * math.Pi / panels).Add(v(0, 0, -.047))
		}
		course := func(from, y0, to, y1 float32, col math3d.ColorRGB) {
			m.AddQuad(point(i, from, y0), point(i+1, from, y0), point(i+1, to, y1), point(i, to, y1), col)
		}
		straw := rgb(0xFFCB58).Mul(1 - .061*float32(i%2))
		course(.413, 1.046, .416, 1.076, rgb(0xBE7A31))
		course(.416, 1.076, .263, 1.158, straw)
		course(.263, 1.158, .23, 1.183, rgb(0xAD4027))
		course(.23, 1.183, .072, 1.318, straw.Mul(1.08))
		m.AddTri(point(i, .072, 1.318), point(i+1, .072, 1.318), v(0, 1.336, -.047), rgb(0xED6338))
	}
	// A knotted cord and two folded leaves on the straw crown.
	AddOctahedron(m, .242, 1.19, -.025, .059, .057, .064, rgb(0xFC5426))
	AddOctahedron(m, .303, 1.229, -.09, .056, .034, .091, rgb(0x63C981))
	AddOctahedron(m, .256, 1.25, -.021, .041, .068, .044, rgb(0xA9DE55))
}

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
