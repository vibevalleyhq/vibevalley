package mesh

import "vibevalley.dev/vibevalley/gui/engine/math3d"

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
