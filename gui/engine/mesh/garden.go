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
