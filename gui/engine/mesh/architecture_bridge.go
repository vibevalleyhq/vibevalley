package mesh

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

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
	ashlar, mortar, limestone := rgb(0x9D9386), rgb(0x655E57), rgb(0xD6C7AA)
	const stones = 13 // one central keystone
	const z = bridgeHalfWidth
	joint := func(i int) (math3d.Vec3, math3d.Vec3) {
		s, c := math.Sincos(float64(i) * math.Pi / stones)
		return v(-1.11*float32(c), .91*float32(s)-.095, z), v(-1.34*float32(c), 1.132*float32(s)-.095, z)
	}
	for i := range stones {
		a, d := joint(i)
		b, c := joint(i + 1)
		back := v(0, 0, -2*z)
		m.AddQuad(a, a.Add(back), b.Add(back), b, mortar.Mul(.86+.14*float32(i%2)))
		sill := func(p math3d.Vec3) math3d.Vec3 { return v(p.X, bridgeCrown(p.X)+.09, z) }
		m.AddQuad(d, c, sill(c), sill(d), ashlar.Mul(.85+.09*float32(i%3)))
		// Radial wedge and recessed joints, with a darker bevel below.
		tone := limestone.Mul(.82 + .09*float32((i*3)%4))
		if i == stones/2 {
			tone = rgb(0xF8DFAB)
		}
		m.AddQuad(a, a.Lerp(b, .08), d.Lerp(c, .08), d, mortar)
		a, d = a.Lerp(b, .08), d.Lerp(c, .08)
		m.AddQuad(a, b, b.Lerp(c, .15), a.Lerp(d, .15), ashlar)
		m.AddQuad(a.Lerp(d, .15), b.Lerp(c, .15), c, d, tone)
	}
	// Splayed abutments fill the gap between the vault and the banks.
	for _, side := range []float32{-1, 1} {
		for i := range 3 {
			x := 1.34 + (bridgeHalfSpan-1.34)*float32(i)/3
			y := 1.34 + (bridgeHalfSpan-1.34)*float32(i+1)/3
			a, b := min(x*side, y*side), max(x*side, y*side)
			m.AddQuad(v(a, -.095, z), v(b, -.095, z), v(b, bridgeCrown(b)+.09, z), v(a, bridgeCrown(a)+.09, z), ashlar.Mul(1-.11*float32(i%2)))
		}
	}
}

func bridgeStair(m *Mesh, i int, a, b float32) {
	v, rgb := math3d.V3, math3d.HexRGB
	limestone, riser := rgb(0xD7CEB8), rgb(0xA2937E)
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
		color := limestone.Mul(1 - .056*float32((i+j*2)%3))
		if j > 0 {
			m.AddQuad(v(a, h, z0), v(a, h, z0+.022), v(b, h, z0+.022), v(b, h, z0), riser)
			z0 += .022
		}
		m.AddQuad(v(a, h, z0), v(a, h, z1), v(b, h, z1), v(b, h, z0), color)
		if i >= bridgeTreads/2 {
			z0 = edges[j]
			lip := max(below, h-.039)
			if lip > below {
				m.AddQuad(v(b, below, z0), v(b, lip, z0), v(b, lip, z1), v(b, below, z1), riser.Mul(.86+.07*float32(j)))
			}
			m.AddQuad(v(b, lip, z0), v(b, h, z0), v(b, h, z1), v(b, lip, z1), color)
		}
	}
}

// BuildStoneArchBridge spans the canal along X with a stepped walking
// line below the two open balustrades.
func BuildStoneArchBridge() *Mesh {
	m := New("stone_arch_bridge")
	bridgeVault(m)
	for i := range bridgeTreads {
		a, b := float32(i)*treadWidth-bridgeHalfSpan, float32(i+1)*treadWidth-bridgeHalfSpan
		bridgeStair(m, i, a, b)
	}
	return m
}

// Sort the two parapets together with the walkers so that feet stay
// behind the near rail and remain visible through the balusters.
func buildBridgeRails() *Mesh {
	m := New("bridge_rails")
	stone := math3d.HexRGB(0xB4A895)
	trim := math3d.HexRGB(0xD8CEB8)
	v := math3d.V3
	posts := [...]float32{-1.69, -.85, 0, .85, 1.69}
	for _, z := range []float32{-.81, .81} {
		for i, right := range posts[1:] {
			left := posts[i]
			for j := range 3 {
				a := left + .056 + (right-left-.112)*float32(j)/3
				b := left + .056 + (right-left-.112)*float32(j+1)/3
				for _, lift := range []float32{.053, .43} {
					p, q := bridgeCrown(a)+lift, bridgeCrown(b)+lift
					if lift < .1 {
						m.AddQuad(v(a, p-.13, z+.075), v(b, q-.13, z+.075), v(b, q+.02, z+.075), v(a, p+.02, z+.075), stone.Mul(.84))
					}
					m.AddQuad(v(a, p, z+.075), v(b, q, z+.075), v(b, q+.108, z+.075), v(a, p+.108, z+.075), stone)
					m.AddQuad(v(a, p+.108, z-.075), v(a, p+.108, z+.075), v(b, q+.108, z+.075), v(b, q+.108, z-.075), trim)
				}
			}
		}
	}
	// Open lozenge balusters under the handrail.
	for _, x := range []float32{-1.24, -.42, .42, 1.24} {
		for _, z := range []float32{-.81, .81} {
			p := func(dx, h float32) math3d.Vec3 { return math3d.V3(x+dx, bridgeCrown(x+dx)+h, z) }
			for _, s := range []float32{-1, 1} {
				m.AddQuadEx(p(0, .115), p(s*.218, .26), p(s*.118, .26), p(0, .18), stone, 1, 0, true)
				m.AddQuadEx(p(0, .46), p(s*.218, .26), p(s*.118, .26), p(0, .37), trim, 1, 0, true)
			}
		}
	}
	for _, x := range posts {
		h := bridgeCrown(x)
		for _, z := range []float32{-.81, .81} {
			AddBox(m, x-.082, h-.04, z-.082, x+.082, h+.56, z+.082, stone, stone)
			facade(m, x-.037, h+.22, x+.037, h+.466, z+.105, stone.Mul(.59), 0)
			facade(m, x-.022, h+.235, x+.022, h+.45, z+.109, trim, 0)
			AddBox(m, x-.115, h+.56, z-.115, x+.115, h+.64, z+.115, trim, stone)
			AddBox(m, x-.115, h-.045, z-.115, x+.115, h+.165, z+.115, trim, stone)
			AddPyramid(m, x, h+.64, z, .115, .115, .064, trim)
			AddOctahedron(m, x, h+.74, z, .078, .102, .078, trim)
		}
	}
	return m
}
