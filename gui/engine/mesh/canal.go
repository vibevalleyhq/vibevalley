package mesh

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

// BuildStoneLantern turns the foot and stem as a single stepped profile,
// keeping the center of the paper light .9 units above the ground.
func BuildStoneLantern() *Mesh {
	m := New("stone_lantern")
	v, rgb := math3d.V3, math3d.HexRGB
	stone, dark, paper := rgb(0xCFC8B5), rgb(0x8D8981), rgb(0xFFCE62)
	type tier struct {
		r, y  float32
		color math3d.ColorRGB
	}
	profile := [...]tier{
		{.244, 0, dark}, {.244, .082, dark}, {.177, .156, stone},
		{.138, .156, stone}, {.138, .20, dark}, {.111, .23, stone},
		{.096, .585, dark.Mul(1.17)}, {.154, .629, stone},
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
	AddBox(m, -.2, .695, -.2, .2, .773, .2, stone, dark)
	for i := range 4 {
		turn := func(x, y, z float32) math3d.Vec3 { return v(x, y, z).RotateY(float32(i) * math.Pi / 2) }
		// Flared shoulder beneath the bowl.
		m.AddQuad(turn(-.132, .62, .132), turn(.132, .62, .132), turn(.193, .695, .193), turn(-.193, .695, .193), stone.Mul(.86))
		// Split each window at the mullion so the lit panes never sort
		// in front of a post on the far side.
		panel := func(a, b float32, c math3d.ColorRGB, e float32) {
			m.AddQuadEx(turn(a, .773, .158), turn(b, .773, .158), turn(b, 1.027, .158), turn(a, 1.027, .158), c, 1, e, false)
		}
		panel(-.158, -.12, dark, 0)
		panel(-.12, -.012, paper, .94)
		panel(-.012, .012, dark, 0)
		panel(.012, .12, paper, .94)
		panel(.12, .158, dark, 0)
		// Each corner sweeps up out of the eave's curved stone lip.
		edge := func(x float32) math3d.Vec3 { return turn(.27*x, 1.046+.061*x*x, .27) }
		for _, a := range []float32{-1, 0} {
			left, right := edge(a), edge(a+1)
			m.AddQuad(left.Sub(v(0, .053, 0)), right.Sub(v(0, .053, 0)), right, left, dark)
			p, q := turn(.149*a, 1.105, .149), turn(.149*(a+1), 1.105, .149)
			m.AddQuad(left, right, q, p, stone)
			m.AddQuad(p, q, turn(.062*(a+1), 1.193, .062), turn(.062*a, 1.193, .062), stone.Mul(.94))
		}
	}
	AddPyramid(m, 0, 1.193, 0, .062, .062, .127, dark)
	return m
}

// BuildWupengBoat lofts two strakes and a raised gunwale along the hull.
// The bow faces +Z, with the sculling oar tucked along the opposite end.
func BuildWupengBoat() *Mesh {
	m := New("wupeng_boat")
	v, rgb := math3d.V3, math3d.HexRGB
	hull, wood, canvas := rgb(0x85502C), rgb(0xBD8447), rgb(0x313848)
	brass, rope := rgb(0xE6AC4A), rgb(0xEDC180)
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
			m.AddQuadEx(joint0, p, q, joint1, hull, 1, 0, true)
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
			cover(z, z+.047, .405, wood)
			lip := z + .047
			m.AddQuad(point(i, lip, .405), point(i+1, lip, .405), point(i+1, lip, .359), point(i, lip, .359), wood.Mul(1.15))
			if j < 2 {
				cover(lip, z+.41, .388, canvas.Mul(.94+.065*float32(i%3)))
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
	m.AddQuadEx(handle.Sub(rim), handle.Add(rim), neck.Add(rim), neck.Sub(rim), wood, 1, 0, true)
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
