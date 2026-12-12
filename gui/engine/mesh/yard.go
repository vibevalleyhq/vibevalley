package mesh

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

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
