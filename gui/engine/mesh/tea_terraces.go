package mesh

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

// BuildTeaTerraces builds the stepped western bank in world coordinates.
// The five contours are shared by the four fields. Treads, banks and crop
// rows follow the same bends so that no soil shows through the flooded bed.
func BuildTeaTerraces() *Mesh {
	m := New("tea_terraces")
	type section struct {
		z float32
		x [5]float32
	}
	land := [...]section{
		{4.32, [5]float32{-5.21, -4.74, -4.1, -3.36, -2.91}},
		{4.88, [5]float32{-6.44, -5.39, -4.18, -2.56, -1.61}},
		{5.72, [5]float32{-7.05, -5.72, -4.21, -2.41, -.88}},
		{6.74, [5]float32{-7.21, -5.84, -4.17, -2.38, -.59}},
		{7.58, [5]float32{-7.14, -5.72, -4.05, -2.26, -.41}},
		{8.45, [5]float32{-7.41, -5.53, -3.94, -2.11, -.65}},
		{9.41, [5]float32{-7.78, -5.65, -3.99, -2.19, -.81}},
		{10.24, [5]float32{-7.94, -5.94, -4.24, -2.39, -.71}},
		{11.11, [5]float32{-7.71, -6.08, -4.39, -2.53, -.47}},
		{12.08, [5]float32{-7.33, -5.91, -4.23, -2.45, -.52}},
		{13.04, [5]float32{-6.81, -5.48, -3.89, -2.21, -.79}},
		{13.91, [5]float32{-6.45, -5.1, -3.55, -1.94, -.7}},
		{14.82, [5]float32{-5.38, -4.51, -3.23, -1.89, -1.28}},
		{15.37, [5]float32{-4.07, -3.53, -3.11, -2.73, -2.24}},
	}
	const water = -.16
	levels := [...]float32{1.19, .84, .48, .14, water}
	rgb, v := math3d.HexRGB, math3d.V3
	for j, a := range land[:len(land)-1] {
		b := land[j+1]
		for bed, y := range levels[:4] {
			field := terraceStrip{
				v(a.x[bed], y, a.z), v(b.x[bed], y, b.z),
				v(a.x[bed+1], y, a.z), v(b.x[bed+1], y, b.z),
			}
			if j == 6 {
				field.sluice(m, levels[bed+1])
				continue
			}
			tone := .92 + float32((j*3+bed*7)%5)*.022
			turf := rgb(0xAFC756).Mul(tone)
			switch {
			case bed == 3 && j >= 3 && j < 10:
				field.paddy(m, j)
			case bed == 2 && j >= 3 && j < 9:
				field.rows(m, j, true, j == 5 || j == 8)
			case bed == 1 && j >= 1 && j < 8, bed == 0 && j >= 2 && j < 11:
				field.rows(m, j, false, j == 5 || bed == 0 && j == 10 || bed == 1 && j == 7)
			default:
				ground := turf
				if bed == 2 && j > 0 && j < 12 {
					ground = rgb(0xDEBA75).Mul(tone)
				}
				// Short spans keep the painted ground behind the building's posts.
				field.ribbon(m, 0, 0, .44, 0, ground)
				field.ribbon(m, .44, 0, .87, 0, ground)
			}
			// Capped turf, a narrow stripe of exposed earth and coursed stones.
			field.ribbon(m, .87, 0, .9, .053, turf.Mul(.9))
			field.ribbon(m, .9, .053, 1, .053, turf.Mul(1.08))
			field.ribbon(m, 1, .053, 1, -.075, rgb(0x78983D).Mul(tone))
			field.ribbon(m, 1, -.075, 1, levels[bed+1]-y, rgb(0x967758).Mul(tone))
			// Close the banks down to the water line, including the sloping
			// sections around both ends that face the isometric camera.
			if bed == 0 {
				field.ribbon(m, 0, water-y, 0, 0, rgb(0x8B805E))
			}
			if j == 0 || j == len(land)-2 {
				l, r := field.left0, field.right0
				if j != 0 {
					l, r = field.right1, field.left1
				}
				m.AddQuad(l, r, v(r.X, water, r.Z), v(l.X, water, l.Z), rgb(0x907457))
			}
		}
	}
	teaHouse(m, v(-3.39, levels[2], 5.97))
	floweringPlum(m, v(-5.2, levels[1], 11.16), 1.06)
	floweringPlum(m, v(-1.6, levels[3], 5.99), .79)
	floweringPlum(m, v(-2.72, levels[2], 13.62), .82)
	teaBasket(m, v(-5.07, levels[1], 12.42))
	// Three risers lead from the footbridge landing to the drying yard.
	for i, top := range [...]float32{.204, .317, .428, .535} {
		x := -.955 - float32(i)*.30
		z := 13.5 - float32(i)*.065
		AddBox(m, x-.3, levels[3], z-.31, x, top, z+.31, rgb(0xE2CF9C), rgb(0xA99577))
	}
	addStrawStack(m, v(-3.68, levels[2], 12.37), .42)
	addStrawStack(m, v(-3.03, levels[2], 12.02), .32)
	return m
}

// A strip interpolates between two cross sections of one field. Successive
// ribbons share their edges, including the sides of raised rows of tea.
type terraceStrip struct {
	left0, left1, right0, right1 math3d.Vec3
}

func (s terraceStrip) ribbon(m *Mesh, from, y0, to, y1 float32, c math3d.ColorRGB) {
	a, b := s.left0.Lerp(s.right0, from), s.left1.Lerp(s.right1, from)
	d, e := s.left0.Lerp(s.right0, to), s.left1.Lerp(s.right1, to)
	a.Y += y0
	b.Y += y0
	d.Y += y1
	e.Y += y1
	m.AddQuad(a, b, e, d, c)
}

// A stone race splits the tea rows. Short sections of water step down
// between the beds and discharge at the same elevation as the outer canal.
func (s terraceStrip) sluice(m *Mesh, lower float32) {
	rgb, v := math3d.HexRGB, math3d.V3
	stone, water := rgb(0xB6AA85), rgb(0x62C5B9)
	for i := range 3 {
		x := float32(i) / 3
		end := float32(i+1) / 3
		bank := terraceStrip{
			s.left0.Lerp(s.right0, x), s.left0.Lerp(s.right0, end),
			s.left1.Lerp(s.right1, x), s.left1.Lerp(s.right1, end),
		}
		// The transverse section goes from -Z to +Z along a channel
		// running west to east. Reverse its endpoints for upward faces.
		bank.left0, bank.left1 = bank.left1, bank.left0
		bank.right0, bank.right1 = bank.right1, bank.right0
		shade := stone.Mul(.96 + .04*float32(i%2))
		bank.ribbon(m, 0, .05, .27, .05, shade)
		bank.ribbon(m, .27, .05, .27, 0, shade.Mul(.67))
		bank.ribbon(m, .27, 0, .73, 0, water.Mul(.9+.06*float32(i)))
		bank.ribbon(m, .73, 0, .73, .05, shade.Mul(.67))
		bank.ribbon(m, .73, .05, 1, .05, shade)
	}
	a, b := s.right0, s.right1
	l, r := a.Lerp(b, .27), a.Lerp(b, .73)
	wall := func(p, q math3d.Vec3, c math3d.ColorRGB) {
		m.AddQuad(p, q, v(q.X, lower, q.Z), v(p.X, lower, p.Z), c)
	}
	lip := v(0, .05, 0)
	wall(a.Add(lip), l.Add(lip), stone.Mul(.81))
	wall(l, r, water)
	wall(r.Add(lip), b.Add(lip), stone.Mul(.81))
	for i := range 3 {
		p := l.Lerp(r, .15+float32(i)*.34)
		wall(p.Add(v(.016, 0, 0)), p.Add(v(.016, 0, .034)), rgb(0xBEEFEA))
		AddOctahedron(m, p.X+.077, lower+.047, p.Z, .068, .045, .058, rgb(0xD0F6EB))
	}
}

func (s terraceStrip) rows(m *Mesh, j int, gold, end bool) {
	rgb := math3d.HexRGB
	n, height := 2, float32(.26)
	soil, crown, leaves := rgb(0x658340), rgb(0x97D05A), rgb(0x509546)
	if gold {
		n, height = 3, .19
		soil, crown, leaves = rgb(0xB48D3D), rgb(0xFFDE56), rgb(0xEFA832)
	}
	step := float32(.87) / float32(n)
	for k := range n {
		start := float32(k) * step
		tone := .9 + float32((j+2*k)%4)*.045
		s.ribbon(m, start, 0, start+.14*step, 0, soil)
		s.ribbon(m, start+.14*step, 0, start+.34*step, height, leaves.Mul(.72))
		s.ribbon(m, start+.34*step, height, start+.74*step, height, crown.Mul(tone))
		s.ribbon(m, start+.74*step, height, start+step, 0, leaves.Mul(tone))
		if end {
			up := math3d.V3(0, height, 0)
			at := func(f float32) math3d.Vec3 { return s.left1.Lerp(s.right1, start+f*step) }
			m.AddQuad(at(.14), at(1), at(.74).Add(up), at(.34).Add(up), leaves)
		}
		if !gold {
			// Stagger fresh shoots along each hedge, with their broad leaves
			// fanning away from the tips into the picking lane.
			for i := range 2 {
				a := start + (.45+.2*float32((j+i+k)%2))*step
				t := .25 + .4*float32(i) + .05*float32((j+2*k+i)%3)
				p := s.left0.Lerp(s.right0, a).Lerp(s.left1.Lerp(s.right1, a), t)
				p.Y += height
				teaShoot(m, p, .72+.16*float32((j+i+k*2)%4))
			}
		} else {
			for i := range 3 {
				pos := s.left0.Lerp(s.right0, start+.54*step).Lerp(s.left1.Lerp(s.right1, start+.54*step), float32(i)*.3+.18)
				pos.Y += height
				dir := float32((j+k+i)%3-1) * .065
				m.AddTriEx(pos.Add(math3d.V3(-.072, 0, 0)), pos.Add(math3d.V3(.072, 0, 0)), pos.Add(math3d.V3(dir, .13, .013)), rgb(0xFFF19A), 1, 0, true)
			}
		}
	}
}

func teaShoot(m *Mesh, p math3d.Vec3, scale float32) {
	v, rgb := math3d.V3, math3d.HexRGB
	for _, side := range [...]float32{-1, 1} {
		tip := p.Add(v(.14*side, .14+.035*side, -.056*side).Mul(scale))
		mid := p.Lerp(tip, .53)
		edge := v(.008*side, .058, .044*side).Mul(scale)
		shade := rgb(0xD6E969)
		if side < 0 {
			shade = rgb(0x91CB54)
		}
		a, b := mid.Sub(edge), mid.Add(edge)
		if a.Sub(p).Cross(tip.Sub(p)).Y < 0 {
			a, b = b, a
		}
		m.AddQuadEx(p, a, tip, b, shade, 1, .17, true)
	}
}

func teaBasket(m *Mesh, p math3d.Vec3) {
	v, rgb := math3d.V3, math3d.HexRGB
	wood, straw := rgb(0x99602E), rgb(0xEBAC50)
	AddCylinder(m, p.X, p.Y+.012, p.Z, .32, .32, .003, 8, rgb(0x839339), rgb(0x839339))
	AddCylinder(m, p.X, p.Y, p.Z, .207, .304, .48, 8, wood, straw)
	for _, y := range [...]float32{.09, .415} {
		r := .229 + y*.195
		AddCylinder(m, p.X, p.Y+y, p.Z, r, r+.005, .044, 8, wood, wood)
	}
	for _, offset := range [...]math3d.Vec3{v(-.1, .49, .04), v(.096, .48, -.083), v(.097, .485, .089)} {
		at := p.Add(offset)
		AddOctahedron(m, at.X, at.Y, at.Z, .156, .11, .153, rgb(0x7DB339))
		teaShoot(m, at.Add(v(0, .057, 0)), .82)
	}
}

// Float a few bright dashes between the lines of newly planted seedlings.
func (s terraceStrip) paddy(m *Mesh, j int) {
	rgb, v := math3d.HexRGB, math3d.V3
	s.ribbon(m, 0, 0, .07, 0, rgb(0x478E74))
	for k := range 3 {
		x := .07 + .24*float32(k)
		tone := .94 + .029*float32((j+k)%4)
		s.ribbon(m, x, 0, x+.24, 0, rgb(0x65C5AD).Mul(tone))
		for i := range 2 {
			p := s.left0.Lerp(s.right0, x+.12).Lerp(s.left1.Lerp(s.right1, x+.12), .25+float32(i)*.5)
			for _, side := range []float32{-1, 1} {
				m.AddTriEx(p, p.Add(v(.047, 0, .013)), p.Add(v(.11*side, .16+.036*side, -.033*side)), rgb(0xB2D946), 1, 0, true)
			}
			if (i+j+k)%3 == 1 {
				d := p.Add(v(.057, .012, .095))
				m.AddQuad(d, d.Add(v(-.075, 0, .075)), d.Add(v(-.045, 0, .105)), d.Add(v(.03, 0, .03)), rgb(0xB9EFE0))
			}
		}
	}
	s.ribbon(m, .79, 0, .87, 0, rgb(0x8CCCA5))
}

func floweringPlum(m *Mesh, root math3d.Vec3, scale float32) {
	v, rgb := math3d.V3, math3d.HexRGB
	point := func(x, y, z float32) math3d.Vec3 { return root.Add(v(x, y, z).Mul(scale)) }
	m.AddQuadEx(point(-.55, .012, -.21), point(-.16, .012, .45), point(.35, .012, .13), point(.12, .012, -.49), rgb(0x3B4738), .46, 0, false)
	knee, fork := point(-.12, .62, .02), point(.12, 1.1, -.06)
	addBranch(m, root, knee, .12*scale, .09*scale)
	addBranch(m, knee, fork, .097*scale, .065*scale)
	for i, b := range [...]struct {
		x, y, z, r float32
		shade      uint32
	}{
		{-.48, 1.34, .14, .53, 0xF28D9E},
		{.1, 1.46, -.51, .49, 0xF99EAA},
		{.52, 1.42, .02, .51, 0xF79797},
		{.08, 1.33, .46, .42, 0xFCACB2},
		{-.03, 1.88, 0, .63, 0xFFBBC0},
	} {
		c := point(b.x, b.y, b.z)
		start := fork
		if i == 0 {
			start = knee
		}
		addBranch(m, start, c, .049*scale, .033*scale)
		// Small asymmetrical crowns with a broken, sunlit upper rim.
		r := b.r * scale
		n := 7
		ring := func(j int) math3d.Vec3 {
			t := float32(j%n)*2*math.Pi/float32(n) + float32(i)*.52
			return v(r*(.85+.14*float32(j%n%2)), 0, 0).RotateY(t)
		}
		for j := range n {
			a, b0 := ring(j), ring(j+1)
			hi := v(0, .41*r, 0)
			u, w := c.Add(a.Mul(.65)).Add(hi), c.Add(b0.Mul(.65)).Add(hi)
			p, q := c.Add(a), c.Add(b0)
			col := rgb(b.shade).Mul(.94 + .04*float32((i+j)%4))
			m.AddTri(c.Add(v(.05*r, .7*r, -.15*r)), u, w, col)
			m.AddQuad(p, q, w, u, col.Mul(.97))
			m.AddTri(p, c.Add(v(0, -.61*r, 0)), q, col.Mul(.85))
		}
	}
	for _, o := range [...][2]float32{{.32, .2}, {.48, .04}, {.29, -.17}, {.38, .26}, {.03, .55}} {
		p := point(o[0], .027, o[1])
		m.AddTri(p, p.Add(v(0, 0, .073)), p.Add(v(.088, 0, .021)), rgb(0xFFA4B7))
	}
}

func addStrawStack(m *Mesh, p math3d.Vec3, r float32) {
	rgb := math3d.HexRGB
	straw := rgb(0xF3C158)
	AddCylinder(m, p.X, p.Y, p.Z, r, r*.78, r*1.32, 8, straw, straw.Mul(.93))
	AddCylinder(m, p.X, p.Y+r*.77, p.Z, r*.92, r*.91, .046, 8, rgb(0x876131), rgb(0x876131))
	AddCylinder(m, p.X, p.Y+r*1.32, p.Z, r*.94, r*.12, r*1.16, 8, straw, straw)
}

func teaHouse(m *Mesh, base math3d.Vec3) {
	v, rgb := math3d.V3, math3d.HexRGB
	wood, roof, wall := rgb(0x8E562E), rgb(0x39465A), rgb(0xFCE3AC)
	box := func(x, y, z, w, h, d float32, c math3d.ColorRGB) {
		p := base.Add(v(x, y, z))
		AddBox(m, p.X, p.Y, p.Z, p.X+w, p.Y+h, p.Z+d, c, c.Mul(.88))
	}
	box(-.71, 0, -.81, 1.43, .11, 1.71, rgb(0xC5A57D))
	point := func(x, y, z float32) math3d.Vec3 { return base.Add(v(x, y, z)) }
	// Keep the windows and framing in one facade plane so the painter
	// cannot sort a long wall over its own panes.
	side := func(z, w, y, h float32, c math3d.ColorRGB, glow float32) {
		m.AddQuadEx(point(.61, y, z), point(.61, y+h, z),
			point(.61, y+h, z+w), point(.61, y, z+w), c, 1, glow, false)
	}
	for i := range 2 {
		z := -.72 + float32(i)*.72
		side(z, .72, .11, .21, wall, 0)
		side(z, .72, .32, .05, wood, 0)
		for j := range 6 {
			at := z + .12*float32(j)
			side(at, .12, .81, .05, wood, 0)
			side(at, .12, .86, .10, wall, 0)
		}
		for j := range 3 {
			at := z + .24*float32(j)
			side(at, .06, .37, .44, wood, 0)
			side(at+.06, .18, .37, .44, rgb(0xFFBB58), .88)
		}
	}
	m.AddQuad(point(-.61, .11, .72), point(.61, .11, .72), point(.61, .96, .72), point(-.61, .96, .72), wall)
	for _, x := range []float32{-.61, .61} {
		box(x-.034, .1, .703, .068, .86, .05, wood)
	}
	box(-.42, .1, .73, .81, .78, .05, wood)
	box(-.36, .11, .767, .68, .71, .06, rgb(0x402F2D))
	box(-.03, .11, .82, .06, .71, .025, wood)
	// A continuous roof skin with just two end gables. Each slate course
	// shares edges with the eave and ridge, without internal timber caps.
	m.AddTri(point(-.836, 1.015, .94), point(.836, 1.015, .94), point(0, 1.51, .94), wall)
	m.AddTri(point(.836, 1.015, -.94), point(-.836, 1.015, -.94), point(0, 1.51, -.94), wall)
	m.AddQuad(point(-.836, .955, .94), point(.836, .955, .94), point(.836, 1.015, .94), point(-.836, 1.015, .94), roof.Mul(.81))
	m.AddTri(point(-.045, 1.484, .94), point(.045, 1.484, .94), point(0, 1.573, .94), roof)
	for i := range 8 {
		z := -.94 + float32(i)*.235
		slate := roof.Mul(.97 + .09*float32(i%2))
		panel := func(x0, y0, x1, y1 float32, c math3d.ColorRGB) {
			m.AddQuad(point(x0, y0, z), point(x0, y0, z+.235), point(x1, y1, z+.235), point(x1, y1, z), c)
		}
		panel(-.836, 1.015, -.045, 1.484, slate)
		panel(-.045, 1.484, 0, 1.573, roof)
		panel(0, 1.573, .045, 1.484, roof)
		panel(.045, 1.484, .47, 1.232, slate)
		panel(.47, 1.232, .836, 1.015, slate)
		panel(.836, 1.015, .836, .955, roof.Mul(.81))
	}
	p := base.Add(v(.56, .72, .93))
	box(.54, .93, .92, .04, .15, .03, wood)
	AddCylinder(m, p.X, p.Y, p.Z, .109, .114, .225, 6, wood, rgb(0xFF643D))
	box(.51, .61, .88, .10, .12, .10, rgb(0xF7BC52))
}
