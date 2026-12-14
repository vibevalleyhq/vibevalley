package mesh

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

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
