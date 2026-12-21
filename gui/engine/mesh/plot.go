package mesh

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

const soilHeight = float32(0.34)

// BuildPlotServerBase builds a raised bed in a ventilated server chassis.
func BuildPlotServerBase() *Mesh {
	m := New("plot_server_base")
	v, rgb := math3d.V3, math3d.HexRGB
	iron, inset, steel := rgb(0x475061), rgb(0x0D1625), rgb(0xA2B0B2)
	// The rolled rim slopes down into the soil. Break it at the same
	// intervals as the bays so sorting keeps both lips in front of the tray.
	for side := range 4 {
		// Local Z points out of the rack. The fixed camera sees the front
		// and right panels and only the top edges of the other two sides.
		point := func(x, y, d float32) math3d.Vec3 {
			switch side {
			case 0:
				return v(x, y, d)
			case 1:
				return v(d, y, -x)
			case 2:
				return v(-x, y, -d)
			default:
				return v(-d, y, x)
			}
		}
		strip := func(x, half, y0, d0, y1, d1 float32, col math3d.ColorRGB, glow float32) {
			m.AddQuadEx(point(x-half, y0, d0), point(x+half, y0, d0), point(x+half, y1, d1), point(x-half, y1, d1), col, 1, glow, false)
		}
		for _, x := range [...]float32{-.48, 0, .48} {
			strip(x, .24, .315, .892, .369, .853, rgb(0x6E7A83), 0)
			strip(x, .24, .369, .853, .384, .84, rgb(0xCDD6CA), 0)
			strip(x, .24, .384, .84, .384, .748, iron, 0)
			// Short recessed light pipes inside the brass corner guards.
			if x != 0 {
				// Center the inlay on the rail so its higher face sorts last.
				strip(x, .19, .386, .824, .386, .764, inset, 0)
				strip(x, .166, .388, .813, .388, .775, rgb(0x35DACC), .85)
				strip(x, .147, .39, .801, .39, .787, rgb(0xB0FFF1), .77)
			}
			if side >= 2 {
				strip(x, .24, .384, .748, soilHeight-.045, .74, inset, 0)
				continue
			}
			strip(x, .24, 0, .838, .063, .838, inset, 0)
			strip(x, .24, .063, .87, .092, .883, iron, 0)
			// Segment the backplate so all indicator lamps sort in front of it.
			bay := func(mid, half float32) {
				strip(mid, half, .092, .883, .311, .883, rgb(0x303745), 0)
				strip(mid, half-.009, .122, .888, .286, .888, inset, 0)
			}
			strip(x, .24, .311, .883, .326, .892, inset, 0)
			switch {
			case x == 0 && side == 0:
				// Recessed pull bar with two return brackets.
				bay(0, .105)
				for _, dx := range [...]float32{-.1725, .1725} {
					bay(dx, .0675)
					AddBox(m, dx-.025, .158, .885, dx+.025, .254, .912, steel, iron)
				}
				strip(x, .17, .154, .915, .23, .915, rgb(0x206363), .19)
				strip(x, .126, .168, .916, .213, .916, rgb(0x57E4CD), .77)
				strip(x, .17, .23, .915, .252, .89, rgb(0xCFD6D5), 0)
			case side == 1 && x == 0:
				// Brass coolant port aligned with the cross-pipe.
				bay(-.18, .06)
				bay(.18, .06)
				for i := range 4 {
					strip(-.09+.06*float32(i), .03, .092, .882, .311, .882, inset, 0)
				}
				ring := func(i int, r, d float32) math3d.Vec3 {
					sn, cs := math.Sincos(float64(i) * math.Pi / 3)
					return point(r*float32(cs), .178+r*float32(sn), d)
				}
				for j := range 6 {
					m.AddQuad(ring(j, .11, .891), ring(j+1, .11, .891), ring(j+1, .071, .915), ring(j, .071, .915), rgb(0xE29A4A))
					m.AddTri(point(0, .178, .915), ring(j, .071, .915), ring(j+1, .071, .915), rgb(0x7D4425))
				}
			case side == 1 && x < 0:
				for i := range 3 {
					dx := x + .16*float32(i-1)
					bay(dx, .08)
					strip(dx, .055, .158, .912, .244, .912, rgb(0x25454C), 0)
					strip(dx, .062, .25, .912, .264, .904, steel, 0)
				}
			default:
				// Split the grille into cells so the angled fins keep a
				// visible dark gap when seen from above.
				for j := range 6 {
					dx := x + .08*(float32(j)-2.5)
					strip(dx, .040, .092, .883, .311, .883, inset, 0)
					strip(dx, .012, .13, .91, .28, .894, rgb(0x73808C), 0)
					strip(dx, .04, .195, .913, .208, .907, rgb(0x627582), 0)
				}
			}
		}
	}
	// Corner guards wrap around both sides and fold over the top rail.
	for _, x := range [...]float32{-.818, .818} {
		for _, z := range [...]float32{-.818, .818} {
			// A pair of brass studs secure the shoe underneath the cap.
			for _, axis := range [...]math3d.Vec3{v(1, 0, 0), v(0, 0, -1)} {
				n := v(-axis.Z, 0, axis.X)
				at := func(dx, y, r float32) math3d.Vec3 {
					return v(x, y, z).Add(axis.Mul(dx)).Add(n.Mul(r))
				}
				band := func(y0, y1, r float32, col math3d.ColorRGB) {
					m.AddQuad(at(-r, y0, r), at(r, y0, r), at(r, y1, r), at(-r, y1, r), col)
				}
				band(0, .21, .096, rgb(0x364355))
				band(.21, .23, .098, inset)
				m.AddQuadEx(at(-.023, .109, .099), at(0, .086, .099), at(.023, .109, .099), at(0, .132, .099), rgb(0xFDBC6C), 1, .41, false)
				m.AddQuadEx(at(-.101, .23, .101), at(.101, .23, .101), at(.101, .379, .101), at(-.101, .379, .101), rgb(0xEA803D), 1, .27, false)
			}
			const outer, inner = .101, .078
			a, b, c, d := v(x-outer, .379, z-outer), v(x-outer, .379, z+outer), v(x+outer, .379, z+outer), v(x+outer, .379, z-outer)
			p, q, r, s := v(x-inner, .402, z-inner), v(x-inner, .402, z+inner), v(x+inner, .402, z+inner), v(x+inner, .402, z-inner)
			trim := rgb(0xFFD181)
			m.AddQuad(a, b, q, p, trim)
			m.AddQuad(b, c, r, q, trim)
			m.AddQuad(c, d, s, r, trim)
			m.AddQuad(d, a, p, s, trim)
			m.AddQuad(p, q, r, s, rgb(0xEA913B))
			// Recessed washer and a bright slotted screw.
			bolt := func(y, radius float32, col math3d.ColorRGB) {
				m.AddQuad(v(x-radius, y, z), v(x, y, z+radius), v(x+radius, y, z), v(x, y, z-radius), col)
			}
			bolt(.406, .064, rgb(0x8E4019))
			bolt(.414, .045, rgb(0xFFE9AC))
			m.AddQuad(v(x-.025, .423, z-.006), v(x-.025, .423, z+.006), v(x+.025, .423, z+.006), v(x+.025, .423, z-.006), inset)
		}
	}
	return m
}

// Each raised seed row has a dark furrow either side of the crown.
// Keep the crown level with the planted roots and below the lotus pond.
func BuildPlotSoil(col math3d.ColorRGB) *Mesh {
	m := New("plot_soil")
	v := math3d.V3
	const step, half, low = .296, .085, soilHeight - .044
	for i := range 5 {
		x := float32(i-2) * step
		for j := range 4 {
			z := (float32(j) - 1.5) * .37
			k := (i*17 + j*11 + i*j*7) % 19
			earth := col.Mul(.62 + .021*float32(k))
			strip := func(x0, y0, x1, y1, shade float32) {
				m.AddQuad(v(x+x0, y0, z-.185), v(x+x0, y0, z+.185), v(x+x1, y1, z+.185), v(x+x1, y1, z-.185), earth.Mul(shade))
			}
			strip(-step/2, low, -half, soilHeight, .65)
			strip(-half, soilHeight, half, soilHeight, 1.06)
			strip(half, soilHeight, step/2, low, .77)
			// Clods and straw are low enough to stay submerged in flooded beds.
			at := v(x+.021*float32(k%4-1), soilHeight, z+.021*float32(k%6))
			r := .019 + .007*float32(k%4)
			peak := at.Add(v(.21*r, .019, 0))
			a, b := at.Add(v(-r, 0, r*.71)), at.Add(v(r, 0, r*.71))
			m.AddTri(a, b, peak, earth.Mul(1.35))
			m.AddTri(b, at.Add(v(r*.45, 0, -r)), peak, earth.Mul(1.81))
			speck := v(x+.038, soilHeight+.002, z-.017*float32(k%5))
			m.AddTri(speck.Add(v(-.03, 0, .003)), speck.Add(v(.024, .012, .02)), speck.Add(v(.019, 0, -.012)), col.Mul(1.43))
		}
	}
	return m
}

func addBedSurface(m *Mesh, y float32, col math3d.ColorRGB) {
	v := math3d.V3
	const step = .37
	for i := range 4 {
		for j := range 4 {
			x, z := step*float32(i-2), step*float32(j-2)
			c := col.Mul(.94 + .035*float32((i*3+j)%4))
			m.AddQuad(v(x, y, z), v(x, y, z+step), v(x+step, y, z+step), v(x+step, y, z), c)
		}
	}
}

// BuildCropMesh returns the static mesh cached for a crop stage and species.
func BuildCropMesh(stage, species string) *Mesh {
	m := New("crop_" + stage + "_" + species)
	v, rgb := math3d.V3, math3d.HexRGB
	switch stage {
	case "growing", "flowering":
		bloom := stage == "flowering"
		switch species {
		case "go":
			addBeanVines(m, bloom)
		case "python":
			addRice(m, bloom)
		case "js":
			addLotus(m, bloom)
		case "rust":
			addKumquat(m, bloom)
		default:
			addCamellias(m, bloom)
		}
	case "seeding":
		// A dormant seed tray stays visibly distinct from a queued sprout.
		for _, x := range []float32{-.34, .34} {
			for _, z := range []float32{-.37, 0, .37} {
				rootShadow(m, v(x, soilHeight, z), .185)
				AddPyramid(m, x, soilHeight+.003, z, .174, .14, .11, rgb(0x9E6746))
				AddOctahedron(m, x+.01, soilHeight+.09, z, .054, .06, .047, rgb(0xFFCF6D))
			}
		}
	case "sprout":
		for i, p := range [][2]float32{{-.34, -.36}, {.32, -.38}, {-.30, .32}, {.34, .36}} {
			x, z := p[0], p[1]
			rootShadow(m, v(x, soilHeight, z), .246)
			AddPyramid(m, x, soilHeight, z, .109, .11, .036, rgb(0x724B32))
			h := .212 + .027*float32(i%3)
			stalk(m, x, z, soilHeight, soilHeight+h, .015, rgb(0x819F26))
			root := v(x, soilHeight+h, z)
			angle := .34 + float32(i)*.49
			blade(m, root, angle+1.57, .232, .18, .142, .083, rgb(0xBCD946))
			blade(m, root, angle-1.57, .241, .146, .093, .082, rgb(0x8DC92E))
			blade(m, root, angle, .116, .184, .219, .041, rgb(0xCCE351))
		}
	case "waiting":
		// Tapered fissures reach from the parched ground towards each root.
		for i, p := range [][2]float32{{-.4, -.3}, {.30, -.33}, {-.26, .31}, {.39, .37}} {
			root := v(p[0], soilHeight, p[1])
			yaw := float32(i) * 1.57
			crack := rgb(0x80502F)
			mid := root.Mul(.42).Add(v(.12, 0, 0).RotateY(yaw))
			mid.Y = soilHeight + .006
			a, b := mid.Add(v(.032, 0, 0)), mid.Sub(v(.032, 0, 0))
			m.AddTriEx(a, b, root, crack, 1, 0, true)
			m.AddTriEx(b, a, v(0, soilHeight+.006, 0), crack, 1, 0, true)
			m.AddTriEx(a, mid.Add(v(0, 0, .054)), mid.Add(v(.22, 0, .13)), crack, 1, 0, true)
			rootShadow(m, root, .20)
			h := .27 + .053*float32((i*2)%3)
			stalk(m, root.X, root.Z, soilHeight, soilHeight+h, .029, rgb(0x92713E))
			for j := range 4 {
				y := .10 + .043*float32(j)
				leaf(m, root.Add(v(0, y, 0)), float32(j)*1.57+.41*float32(i), .285, h-y, .029-y, .103, rgb(0xE0A834).Mul(.71+.11*float32(j)))
			}
		}
		amber := rgb(0xFFA32A)
		AddBoxEx(m, -.065, 1, -.065, .065, 1.34, .065, amber, amber, 1, .75)
		AddOctahedron(m, 0, .858, 0, .093, .093, .093, amber)
	case "weedy":
		for i := range 9 {
			root := v(.38*float32(i%3-1), soilHeight, .38*float32(i/3-1))
			rootShadow(m, root, .234)
			for j := range 4 {
				yaw := float32(i)*.837 + float32(j)*1.57
				h := .36 + .123*float32((i+j)%4)
				leaf(m, root, yaw, .34, h*.47, h, .075, rgb(0x687634).Mul(.79+.14*float32(j)))
			}
			if i%2 == 0 {
				// Thorny purple brambles rise above the coarse grass.
				tip := root.Add(v(.099, .774+.065*float32(i%3), -.053))
				at := root
				for j := range 5 {
					end := root.Lerp(tip, .2*float32(j+1))
					end.X += .089 * float32(1-2*(j%2))
					w := v(.023, 0, -.023)
					m.AddQuadEx(at.Sub(w), at.Add(w), end.Add(w), end.Sub(w), rgb(0x794554), 1, .12, true)
					spur := end.Add(v(.138*float32(1-2*(j%2)), .095, 0))
					m.AddTriEx(at.Lerp(end, .48), end, spur, rgb(0xE58395), 1, .27, true)
					at = end
				}
			}
		}
	case "broken":
		// Burnt stalks split at the tips to reveal the glowing core.
		for i, p := range [][2]float32{{-.32, -.35}, {.32, .36}, {.36, -.32}, {-.33, .34}} {
			h := .435 + .109*float32(i%3)
			x, z := p[0], p[1]
			rootShadow(m, v(x, soilHeight, z), .278)
			AddCylinder(m, x, soilHeight, z, .09, .066, h, 5, rgb(0xEF592F), rgb(0x482B29))
			bud := v(x, soilHeight+h, z)
			for j := range 4 {
				yaw := .3*float32(i) + float32(j)*1.57
				leaf(m, bud.Sub(v(0, .123, 0)), yaw, .256, .07, -.256, .081, rgb(0x953F34))
				point := bud.Add(v(.117, .147+.096*float32(j%2), 0).RotateY(yaw))
				side := v(0, 0, .069).RotateY(yaw)
				m.AddTriEx(bud.Sub(side), bud.Add(side), point, rgb(0xFC4123), 1, .77, true)
			}
			AddBoxEx(m, x-.038, bud.Y, z-.038, x+.038, bud.Y+.126, z+.038, rgb(0xFFDEA2), rgb(0xFF9A30), 1, .88)
		}
	case "harvested":
		addSheaves(m)
	}
	return m
}

// Gather the cut stems at a narrow binding, with uneven seed heads
// above the tie and loose straw spreading out against the soil.
func addSheaves(m *Mesh) {
	v, rgb := math3d.V3, math3d.HexRGB
	for j, p := range [][2]float32{{-.32, -.31}, {.34, -.31}, {-.34, .34}, {.34, .35}} {
		x, z := p[0], p[1]
		rootShadow(m, v(x, soilHeight, z), .293)
		offset := .29 * float32(j)
		h := .92 + .069*float32((j+2)%3)
		// A knotted scarlet binding and two loose ribbon tails.
		knot := v(x+.09, .65, z+.09)
		for _, side := range []float32{-1, 1} {
			tail := knot.Add(v(.089+.098*side, -.184+.035*side, .089-.098*side))
			w := v(.03, 0, -.03)
			m.AddQuadEx(knot.Sub(w), knot.Add(w), tail.Add(w), tail.Sub(w), rgb(0xF1401F), 1, .28, true)
		}
		AddOctahedron(m, knot.X, knot.Y, knot.Z, .061, .056, .061, rgb(0xFF5F2D))
		axis := func(i int) math3d.Vec3 {
			return v(1, 0, 0).RotateY(offset + float32(i)*math.Pi/4)
		}
		for i := range 8 {
			a, b := axis(i), axis(i+1)
			at := func(d math3d.Vec3, y, r float32) math3d.Vec3 { return v(x, y, z).Add(d.Mul(r)) }
			tone := .82 + .086*float32((i*3)%4)
			gold := rgb(0xF6B942).Mul(tone)
			m.AddQuad(at(a, soilHeight, .247), at(b, soilHeight, .247), at(b, .609, .124), at(a, .609, .124), gold)
			m.AddQuad(at(a, .609, .124), at(b, .609, .124), at(b, .689, .124), at(a, .689, .124), rgb(0xCC512C))
			m.AddQuad(at(a, .689, .124), at(b, .689, .124), at(b, h-.085, .195), at(a, h-.085, .195), gold.Mul(1.14))
			tip := at(a.Lerp(b, .5), h+.049*float32((i+j)%4), .232)
			m.AddTriEx(at(a, h-.085, .195), at(b, h-.085, .195), tip, rgb(0xFFCF64).Mul(tone), 1, .29, true)
			m.AddTri(v(x, h-.012, z), at(a, h-.085, .195), at(b, h-.085, .195), rgb(0xFFD260).Mul(tone))
			if i%2 == 0 {
				m.AddTriEx(at(a, h-.054, .103), at(b, h-.054, .103), at(a, h+.159, .113), rgb(0xFFE297), 1, .36, true)
			}
		}
	}
}

// Slender stems use two adjoining faces, the camera-facing sides of a square cane.
func stalk(m *Mesh, x, z, y, top, r float32, color math3d.ColorRGB) {
	v := math3d.V3
	m.AddQuad(v(x-r, y, z+r), v(x+r, y, z+r), v(x+r, top, z+r), v(x-r, top, z+r), color)
	m.AddQuad(v(x+r, y, z-r), v(x+r, top, z-r), v(x+r, top, z+r), v(x+r, y, z+r), color)
}

// leaf folds a curved blade along its midrib. The underside remains visible
// when a leaf leans toward the viewer or the plant turns in the breeze.
func leaf(m *Mesh, root math3d.Vec3, yaw, reach, bend, height, width float32, col math3d.ColorRGB) {
	d := math3d.V3(1, 0, 0).RotateY(yaw)
	side := math3d.V3(-d.Z, 0, d.X).Mul(width)
	mid := root.Add(d.Mul(reach * .52))
	mid.Y += bend
	vein := mid
	vein.Y += width * .45
	tip := root.Add(d.Mul(reach))
	tip.Y += height
	a, b := mid.Add(side), mid.Sub(side)
	m.AddTriEx(root, a, vein, col, 1, 0, true)
	m.AddTriEx(root, vein, b, col, 1, 0, true)
	m.AddTriEx(vein, a, tip, col, 1, 0, true)
	m.AddTriEx(vein, tip, b, col, 1, 0, true)
}

// Young leaves arch away from the stem, then taper to a drooping tip.
// The paired facets on either side of the midrib catch alternating light.
func blade(m *Mesh, root math3d.Vec3, yaw, reach, rise, height, width float32, col math3d.ColorRGB) {
	v := math3d.V3
	d := v(reach, 0, 0).RotateY(yaw)
	w := v(0, 0, width).RotateY(yaw)
	stem := root.Add(d.Mul(.24)).Add(v(0, rise*.69, 0))
	crest := root.Add(d.Mul(.66)).Add(v(0, rise, 0))
	tip := root.Add(d).Add(v(0, height, 0))
	for _, side := range []float32{-1, 1} {
		a := stem.Add(w.Mul(side * .86)).Sub(v(0, .022, 0))
		b := crest.Add(w.Mul(side)).Sub(v(0, .023, 0))
		tone := col.Mul(.98 + .09*side)
		m.AddTriEx(root, stem, a, tone.Mul(.78), 1, .17, true)
		m.AddQuadEx(stem, crest, b, a, tone, 1, .24, true)
		m.AddTriEx(crest, tip, b, tone.Mul(1.12), 1, .32, true)
	}
}

func rootShadow(m *Mesh, root math3d.Vec3, radius float32) {
	v := math3d.V3
	x, z := root.X, root.Z
	y := root.Y + .004
	color := math3d.HexRGB(0x302015)
	r := radius * .52
	a, b := v(x-radius, y, z), v(x+radius, y, z)
	m.AddQuadEx(a, v(x-r, y, z+r), v(x+r, y, z+r), b, color, .32, 0, false)
	m.AddQuadEx(b, v(x+r, y, z-r), v(x-r, y, z-r), a, color, .32, 0, false)
}

// BuildBeanTrellis builds the shared rigid frame. Only the vines move in wind.
func BuildBeanTrellis() *Mesh {
	m := New("bean_trellis")
	v, rgb := math3d.V3, math3d.HexRGB
	cane, shadow := rgb(0xE1AC61), rgb(0xAF6F37)
	AddBox(m, -.71, 1.29, -.038, .71, 1.37, .038, cane, shadow)
	for _, x := range []float32{-.52, 0, .52} {
		AddBox(m, x-.048, 1.26, -.062, x+.048, 1.385, .062, rgb(0xF4CA81), rgb(0x98592E))
		for _, s := range []float32{-1, 1} {
			end, z := .54*s, -.05*s
			rootShadow(m, v(x, soilHeight, end), .15)
			m.AddQuad(v(x-.037, soilHeight, end+.032), v(x+.037, soilHeight, end+.032), v(x+.037, 1.39, z+.032), v(x-.037, 1.39, z+.032), cane)
			m.AddQuad(v(x+.037, soilHeight, end-.032), v(x+.037, 1.39, z-.032), v(x+.037, 1.39, z+.032), v(x+.037, soilHeight, end+.032), shadow)
		}
	}
	for _, z := range []float32{-.23, .23} {
		AddBox(m, -.63, .87, z-.023, .63, .92, z+.023, cane, shadow)
	}
	return m
}

func addBeanVines(m *Mesh, bloom bool) {
	v, rgb := math3d.V3, math3d.HexRGB
	for _, x := range []float32{-.52, 0, .52} {
		for _, s := range []float32{-1, 1} {
			end := .54 * s
			// The climbing stem wraps each pole. Leaves alternate on
			// the exposed nodes instead of forming identical rows.
			prev := v(x, soilHeight, end)
			for j := range 9 {
				h := soilHeight + .123*float32(j+1)
				angle := float32(j)*1.19 + x*2.3 + s
				node := v(x, h, s*(.54-(h-soilHeight)*.56)).Add(v(.084, 0, 0).RotateY(angle))
				w := v(.014, 0, -.014)
				if s > 0 || j >= 4 {
					m.AddQuadEx(prev.Sub(w), prev.Add(w), node.Add(w), node.Sub(w), rgb(0x659029), 1, .085, true)
				}
				prev = node
				if j%2 != 0 || s < 0 && j < 4 {
					continue
				}
				yaw := -1.57*s + .865*float32(j%4-1) + x*.26
				if s < 0 {
					d := v(.172, .114, 0).RotateY(yaw)
					w := v(0, 0, .123).RotateY(yaw)
					mid := node.Add(d)
					m.AddTriEx(node, mid.Add(w), mid.Sub(w), rgb(0x719B37), 1, 0, true)
					m.AddTriEx(mid.Add(w), node.Add(v(.258, .067, 0).RotateY(yaw)), mid.Sub(w), rgb(0x82B341), 1, 0, true)
				} else {
					leaf(m, node, yaw, .251, .16, .028, .136, rgb(0x469947).Mix(rgb(0xA6DA56), float32(j)*.12))
				}
			}
		}
	}
	// Hang pairs of curved pods off the front vines with a brighter
	// seam down their length. The tips bend back towards one another.
	for _, x := range []float32{-.256, .29} {
		branch := v(x, 1.12, .38)
		for _, dir := range []float32{-1, 1} {
			join := branch.Add(v(dir*.258, .066, -.273))
			w := v(.021, 0, 0)
			m.AddQuadEx(join.Sub(w), join.Add(w), branch.Add(w), branch.Sub(w), rgb(0x669630), 1, .06, true)
			leaf(m, branch, -1.57+dir*.88, .202, .128, .123, .112, rgb(0x5E993D))
		}
		if !bloom {
			continue
		}
		for j, bud := range []math3d.Vec3{branch.Add(v(.06, .06, .038)), branch.Add(v(-.081, -.023, .133))} {
			w := v(.016, 0, -.016)
			m.AddQuadEx(branch.Sub(w), branch.Add(w), bud.Add(w), bud.Sub(w), rgb(0x659029), 1, .08, true)
			blossom(m, bud, .211-.051*float32(j), x+.56*float32(j), rgb(0xBD76E5))
		}
		for _, s := range []float32{-1, 1} {
			base := branch
			joint := v(x+.088*s, .93, .536)
			tip := v(x+.053*s, .673+.076*s, .638)
			w := v(.047, 0, -.037)
			seam := joint.Add(v(.046, .016, .033))
			m.AddTriEx(base, joint.Sub(w), seam, rgb(0xD6DF45), 1, .13, true)
			m.AddTriEx(base, seam, joint.Add(w), rgb(0xABCA41), 1, .14, true)
			m.AddTriEx(joint.Sub(w), tip, seam, rgb(0xDDE64E), 1, .15, true)
			m.AddTriEx(seam, tip, joint.Add(w), rgb(0xADCB45), 1, .14, true)
		}
	}
}

func addRice(m *Mesh, bloom bool) {
	v, rgb := math3d.V3, math3d.HexRGB
	for i := range 9 {
		root := v(.367*float32(i%3-1), soilHeight, .404*float32(i/3-1))
		rootShadow(m, root, .23)
		for j := range 4 {
			yaw := .58*float32(i) + 1.571*float32(j)
			h := .434 + .106*float32((3*i+j)%4)
			d := v(.343, 0, 0).RotateY(yaw)
			a := root.Add(d.Mul(.196)).Add(v(0, h*.61, 0))
			b := root.Add(d.Mul(.63)).Add(v(0, h, 0))
			tip := root.Add(d).Add(v(0, h-.12-.054*float32(j%2), 0))
			s := v(-d.Z, 0, d.X).Mul(.205)
			c := rgb(0x579038).Mix(rgb(0xB8D92A), float32(j)*.29)
			if bloom {
				c = c.Mix(rgb(0xEFB524), .49)
			}
			m.AddTriEx(root, a.Add(s), a.Sub(s), c.Mul(.73), 1, .17, true)
			m.AddQuadEx(a.Sub(s), a.Add(s), b.Add(s), b.Sub(s), c, 1, .28, true)
			m.AddTriEx(b.Sub(s), b.Add(s), tip, c.Mul(1.13), 1, .34, true)
		}
		if !bloom {
			continue
		}
		// A bowed stalk carrying alternating pairs of ripe grains.
		s := float32(1 - 2*(i%2))
		d := v(.331*s, 0, -.215*s)
		head := root.Add(v(.015, .874+.102*float32((i+i/3)%3), .015))
		w := v(.018, 0, -.018)
		m.AddQuadEx(root.Sub(w), root.Add(w), head.Add(w), head.Sub(w), rgb(0xD2B42B), 1, .13, true)
		a := head
		for j := range 5 {
			t := float32(j+1) / 5
			b := head.Add(d.Mul(t))
			b.Y += t * (.378 - .618*t)
			mid := a.Lerp(b, .5)
			// Tilt the kernels down as the weight of the panicle increases.
			tip := mid.Add(v(.049*s, -.147-.067*t, .027*s))
			keel := mid.Lerp(tip, .5).Add(v(.013, 0, .013))
			w := v(.044, 0, -.034)
			m.AddTriEx(a, mid.Add(v(.018, .055, -.028)), b, rgb(0xF1A928), 1, .64, true)
			m.AddTriEx(a, b, mid.Lerp(tip, .3), rgb(0xFFE793), 1, .78, true)
			m.AddTriEx(mid, keel.Sub(w), tip, rgb(0xF69C19), 1, .69, true)
			m.AddTriEx(mid, tip, keel.Add(w), rgb(0xFFDD5B), 1, .76, true)
			a = b
		}
	}
}

func addLotus(m *Mesh, bloom bool) {
	v, rgb := math3d.V3, math3d.HexRGB
	addBedSurface(m, .365, rgb(0x247575))
	for _, p := range [][2]float32{{-.61, .015}, {-.16, -.55}, {.57, .058}, {.026, .55}} {
		center := v(p[0], .371, p[1])
		a, b := v(.084, 0, -.084), v(.021, 0, .021)
		m.AddQuadEx(center.Sub(a), center.Add(b), center.Add(a), center.Sub(b), rgb(0xB8F7E1), .57, .26, false)
	}
	for i, p := range [][2]float32{{-.39, -.29}, {-.36, .33}, {.34, -.32}, {.37, .38}, {.015, .05}} {
		root := v(p[0], .448+.081*float32(i%3), p[1])
		rootShadow(m, v(p[0], .365, p[1]), .309)
		stalk(m, p[0], p[1], .36, root.Y, .019, rgb(0x698627))
		// Leave the characteristic notch between the first and last facets.
		ang := .4*float32(i) - 1.65
		edge := func(k int) math3d.Vec3 {
			return root.Add(v(.318, .046+.027*float32(k%2), 0).RotateY(ang + .585*float32(k)))
		}
		for j := range 10 {
			col := rgb(0x229467).Mix(rgb(0x9DD250), .163*float32((j+i)%4)+.075*float32(i))
			a, b := edge(j), edge(j+1)
			m.AddTri(root, a, b, col)
			if j%2 == 0 {
				m.AddTri(root, a.Lerp(b, .08), a.Lerp(b, .155), rgb(0xA6CD54))
			}
		}
	}
	if !bloom {
		return
	}
	for i, p := range [][2]float32{{.015, .02}, {.335, -.472}} {
		h := 1.03 - .225*float32(i)
		stalk(m, p[0], p[1], .36, h, .02, rgb(0x91AD36))
		root := v(p[0], h, p[1])
		if i == 1 {
			top := root.Add(v(0, .322, 0))
			for j := range 6 {
				angle := float32(j) * math.Pi / 3
				a := root.Add(v(.115, .132, 0).RotateY(angle))
				b := root.Add(v(.115, .132, 0).RotateY(angle + math.Pi/3))
				m.AddTriEx(root, b, a, rgb(0xEA577A), 1, .42, false)
				m.AddTriEx(top, a, b, rgb(0xFFA7C3), 1, .5, false)
				leaf(m, root, angle, .132, .057, .135, .055, rgb(0x8CB450))
			}
			continue
		}
		// Overlapping tiers of cupped petals shading from blush to carmine.
		for j := range 8 {
			yaw := float32(j) * .7854
			for k := range 2 {
				angle := yaw + .393*float32(k)
				tip := root.Add(v(.386-.177*float32(k), .176+.078*float32(k), 0).RotateY(angle))
				fold := root.Lerp(tip, .62)
				fold.Y -= .04
				rib := fold.Add(v(0, .056, 0))
				w := v(0, 0, .126-.052*float32(k)).RotateY(angle)
				a, b := fold.Sub(w), fold.Add(w)
				m.AddTriEx(root, b, rib, rgb(0xFFE6D5), 1, .59, true)
				m.AddTriEx(root, rib, a, rgb(0xFFC4CF), 1, .55, true)
				m.AddTriEx(rib, b, tip, rgb(0xFF91B7), 1, .55, true)
				m.AddTriEx(rib, tip, a, rgb(0xF76198), 1, .48, true)
			}
		}
		// Radiant seed head and a ring of gold stamens.
		center := root.Add(v(0, .236, 0))
		for k := range 8 {
			angle := float32(k) * .7854
			a, b := v(.115, 0, 0).RotateY(angle), v(.115, 0, 0).RotateY(angle+.7854)
			m.AddTriEx(center, center.Add(a), center.Add(b), rgb(0xFFE986), 1, .9, false)
			m.AddQuadEx(center.Add(a), center.Add(b), root.Add(b.Mul(.68)), root.Add(a.Mul(.68)), rgb(0xFFAD21), 1, .62, false)
			base := center.Add(a.Mul(.78))
			w := v(.017, 0, -.014)
			m.AddTriEx(base.Sub(w), base.Add(w), base.Add(v(0, .046, 0)), rgb(0xD7822D), 1, .5, true)
		}
	}
}
