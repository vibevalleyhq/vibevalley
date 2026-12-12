package mesh

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

// The character faces local +Z. Keep the satchel and collar on the torso
// so they don't swing when the hands and feet move past them.
func buildHelperParts(key helperPartKey) *HelperMeshParts {
	v, rgb := math3d.V3, math3d.HexRGB
	coat, accent := key.coat, key.accent
	skin, boots, pants := rgb(0xFFCB95), rgb(0x644335), rgb(0x28374D)
	leather, brass := rgb(0xA5522A), rgb(0xFFC369)
	body := New("helper_body")
	AddBox(body, -.18, .28, -.12, .18, .676, .12, coat, coat.Mul(.95))
	AddBox(body, -.19, .268, -.13, .19, .349, .13, coat, coat.Mul(.74))
	// Cross-collar tunic and leather shoulder strap.
	body.AddQuad(v(-.148, .663, .124), v(-.016, .552, .124), v(.018, .594, .124), v(-.086, .663, .124), accent)
	body.AddQuad(v(-.046, .547, .128), v(-.009, .526, .128), v(.153, .663, .128), v(.08, .663, .128), accent)
	body.AddQuad(v(-.168, .64, .144), v(.112, .393, .144), v(.172, .393, .144), v(-.114, .64, .144), boots)
	body.AddQuad(v(-.181, .661, -.122), v(.18, .445, -.122), v(.18, .39, -.122), v(-.181, .606, -.122), boots)
	AddBox(body, .038, .253, .127, .232, .419, .205, leather, leather)
	AddBox(body, .036, .357, .193, .234, .434, .226, brass, leather.Mul(1.35))
	body.AddQuad(v(.113, .321, .231), v(.157, .321, .231), v(.157, .392, .231), v(.113, .392, .231), brass)
	addHelperHead(body, key, skin)
	// Pair each boot with the opposite sleeve for the walking animation.
	limb := func(x float32) *Mesh {
		m := New("helper_limb")
		AddBox(m, x-.063, .065, -.07, x+.063, .295, .07, pants, pants)
		AddBox(m, x-.075, 0, -.088, x+.075, .034, .143, boots, boots.Mul(.54))
		// The boot has a sloped instep and a flat, darker sole.
		AddBox(m, x-.074, .034, -.081, x+.074, .074, .143, boots, boots)
		m.AddQuad(v(x-.074, .074, .143), v(x+.074, .074, .143), v(x+.074, .135, .055), v(x-.074, .135, .055), boots.Mul(1.26))
		for _, dx := range [...]float32{-.074, .074} {
			m.AddTriEx(v(x+dx, .074, .055), v(x+dx, .135, .055), v(x+dx, .074, .143), boots, 1, 0, true)
		}
		x *= -2.4
		AddBox(m, x-.064, .405, -.055, x+.064, .602, .124, coat, coat.Mul(.88))
		AddBox(m, x-.064, .414, .112, x+.064, .548, .2, coat, coat)
		AddBox(m, x-.065, .414, .173, x+.065, .549, .218, accent, accent)
		AddBox(m, x-.05, .433, .212, x+.05, .531, .279, skin, skin)
		return m
	}
	box := New("parcel")
	kraft := rgb(0xD29A55)
	AddBox(box, -.204, .415, .195, .204, .69, .49, kraft, kraft.Mul(.84))
	AddBox(box, -.028, .412, .19, .028, .698, .496, boots, boots)
	AddBox(box, -.207, .433, .316, .207, .7, .364, boots, boots)
	AddBox(box, .065, .50, .49, .177, .612, .501, rgb(0xFFF2D3), rgb(0xFFE5B7))
	return &HelperMeshParts{Body: body, LimbPos: limb(-.094), LimbNeg: limb(.094), Parcel: box}
}

func addHelperHead(m *Mesh, key helperPartKey, skin math3d.ColorRGB) {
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
		m.AddQuad(v(x-.03, .8, .219), v(x+.03, .8, .219), v(x+.03, .884, .219), v(x-.03, .884, .219), rgb(0x241916))
		m.AddQuadEx(v(x-.016, .855, .225), v(x+.003, .855, .225), v(x+.003, .876, .225), v(x-.016, .876, .225), rgb(0xFFF6DC), 1, .65, false)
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
		straw := rgb(0xEDB549).Mul(1 - .061*float32(i%2))
		course(.413, 1.046, .416, 1.076, rgb(0xBE7A31))
		course(.416, 1.076, .263, 1.158, straw)
		course(.263, 1.158, .23, 1.183, rgb(0xAB5F2B))
		course(.23, 1.183, .072, 1.318, straw.Mul(1.08))
		m.AddTri(point(i, .072, 1.318), point(i+1, .072, 1.318), v(0, 1.336, -.047), rgb(0xCC8734))
	}
}

// BuildHelperMesh poses a still figure using the same parts as the animated scene.
func BuildHelperMesh(coat, accent, hair math3d.ColorRGB, hasHat bool, stridePhase float32) *Mesh {
	p := DefaultLibrary().HelperParts(coat, accent, hair, hasHat)
	m := p.Body.Clone()
	m.Name = "helper_chibi"
	swing := float32(math.Sin(float64(stridePhase))) * .08
	m.Merge(p.LimbPos, math3d.Transform{Pos: math3d.V3(0, 0, swing)})
	m.Merge(p.LimbNeg, math3d.Transform{Pos: math3d.V3(0, 0, -swing)})
	return m
}
