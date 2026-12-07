package pixel

import "math"

const (
	TileW   float32 = 28.0
	TileH   float32 = 14.0
	OriginX float32 = 242.0
	OriginY float32 = 58.0
)

var (
	NormTop   = [2]float32{0.0, -0.84}
	NormLeft  = [2]float32{-0.76, 0.24}
	NormRight = [2]float32{0.76, 0.24}
	NormRoofL = [2]float32{-0.54, -0.74}
	NormRoofR = [2]float32{0.54, -0.74}
)

// Iso projects isometric grid coordinates (u, v, heightPx) to integer art pixel (sx, sy).
func Iso(u, v, h float32) (int32, int32) {
	return roundI32(OriginX + (u-v)*(TileW*0.5)), roundI32(OriginY + (u+v)*(TileH*0.5) - h)
}

// IsoF projects isometric grid coordinates (u, v, heightPx) to floating art pixel (sx, sy).
func IsoF(u, v, h float32) (float32, float32) {
	return OriginX + (u-v)*(TileW*0.5), OriginY + (u+v)*(TileH*0.5) - h
}

// ScreenToIso performs the inverse 2:1 isometric projection at elevation h.
func ScreenToIso(sx, sy, h float32) (float32, float32) {
	dx := (sx - OriginX) / (TileW * 0.5)
	dy := (sy + h - OriginY) / (TileH * 0.5)
	return (dx + dy) * 0.5, (dy - dx) * 0.5
}

// IsoZ computes per-pixel exact isometric depth z from (u+v) and height h.
func IsoZ(u, v, h, bias float32) float32 {
	depth := (u+v)*0.0085 + (h+16.0)*0.00085
	return clampF32(0.58-depth+bias, 0.22, 0.60)
}

// TopStyle chooses the procedural surface texture of an isometric top diamond.
type TopStyle uint8

const (
	TopGrass TopStyle = iota
	TopStone
	TopPath
	TopSoil
	TopSoilDry
	TopFallow
	TopWood
	TopWater
)

// SideStyle chooses the procedural surface texture of an isometric vertical face.
type SideStyle uint8

const (
	SideBlock SideStyle = iota
	SideCliff
	SidePlank
	SidePlaster
	SideWaterEdge
)

// IsoBoxSpec parameterizes PaintIsoBox.
type IsoBoxSpec struct {
	U, V, DU, DV float32
	H0, H1       float32
	TopRamp      []uint32
	SideRamp     []uint32
	TopStyle     TopStyle
	SideStyle    SideStyle
	Occ          uint8
	Mat          MaterialKind
	Seed         uint32
	ZBias        float32
}

// PaintIsoTop paints a crisp 2:1 isometric top diamond with per-pixel isometric depth Z.
func PaintIsoTop(pb *GBuffer, u, v, du, dv, h float32, ramp []uint32, style TopStyle, seed uint32, mat MaterialKind, zBias float32) {
	if len(ramp) == 0 {
		return
	}
	_, yTop := Iso(u, v, h)
	xRight, _ := Iso(u+du, v, h)
	xLeft, _ := Iso(u, v+dv, h)
	_, yBot := Iso(u+du, v+dv, h)

	minX := max(xLeft-1, int32(0))
	maxX := min(xRight+1, int32(pb.W)-1)
	minY := max(yTop-1, int32(0))
	maxY := min(yBot+1, int32(pb.H)-1)
	maxIdx := int32(len(ramp) - 1)

	pb.Brush = Brush{
		Z: 0.5, NX: NormTop[0], NY: NormTop[1],
		Occ: 0, Emis: 0, Mat: mat, ZTest: true,
	}

	for sy := minY; sy <= maxY; sy++ {
		for sx := minX; sx <= maxX; sx++ {
			gu, gv := ScreenToIso(float32(sx)+0.5, float32(sy)+0.5, h)
			if gu < u || gu >= u+du || gv < v || gv >= v+dv {
				continue
			}
			lu := gu - u
			lv := gv - v
			fu := lu - float32(math.Floor(float64(lu)))
			fv := lv - float32(math.Floor(float64(lv)))
			ti := int32(math.Floor(float64(gu)))
			tj := int32(math.Floor(float64(gv)))
			edgeRim := lu < 0.06 || lv < 0.06
			edgeBot := lu > du-0.06 || lv > dv-0.06

			var step int32
			switch style {
			case TopGrass:
				n := ValueNoise(gu*0.5, gv*0.5, seed)
				switch {
				case n > 0.62:
					step = 3
				case n < 0.28:
					step = 1
				default:
					step = 2
				}
				if Hash2(sx>>1, sy, seed+7) > 0.91 {
					step = min(step+1, int32(4))
				}
				if edgeRim && Hash2(sx, sy, seed+13) > 0.35 {
					step = min(step+1, int32(3))
				}
			case TopStone:
				seam := fu < 0.065 || fv < 0.065
				hTile := Hash2(ti, tj, seed)
				drift := int32(0)
				if hTile < 0.26 {
					drift = -1
				} else if hTile > 0.72 {
					drift = 1
				}
				if seam {
					step = 1
				} else {
					step = 2 + drift
					if fu < 0.13 || fv < 0.13 {
						step = min(step+1, int32(4))
					}
				}
			case TopPath:
				n := ValueNoise(gu, gv, seed+3)
				switch {
				case edgeRim || edgeBot:
					step = 1
				case n > 0.58:
					step = 3
				case n < 0.32:
					step = 1
				default:
					step = 2
				}
			case TopSoil, TopSoilDry:
				furrow := int32(math.Floor(float64(lv*4.0)))%2 == 0
				sub := lv*4.0 - float32(math.Floor(float64(lv*4.0)))
				if furrow {
					if sub < 0.35 {
						step = 3
					} else {
						step = 2
					}
				} else {
					step = 1
				}
				if Hash2(sx>>1, sy, seed+5) > 0.88 {
					step = max(step-1, int32(0))
				}
			case TopFallow:
				border := lu < 0.18 || lv < 0.18 || lu > du-0.18 || lv > dv-0.18
				if border {
					step = 1
				} else {
					step = 2
				}
			case TopWood:
				plank := int32(math.Floor(float64(lv * 4.0)))
				seam := (lv*4.0 - float32(plank)) < 0.11
				if seam {
					step = 0
				} else {
					step = 2
					if Hash2(plank, ti, seed) > 0.65 {
						step = 3
					}
				}
			case TopWater:
				bank := lu < 0.20 || lv < 0.20 || lu > du-0.20 || lv > dv-0.20
				switch {
				case edgeRim:
					step = 3
				case bank:
					step = 2
				default:
					step = 1
				}
			}

			pb.Brush.Z = IsoZ(gu, gv, h, zBias)
			pb.Put(sx, sy, ramp[clampI32(step, 0, maxIdx)])
		}
	}
}

// PaintIsoBox paints a crisp 2:1 isometric prism with per-pixel depth Z on all 3 visible faces.
func PaintIsoBox(pb *GBuffer, spec *IsoBoxSpec) {
	if len(spec.SideRamp) == 0 {
		return
	}
	h := max(roundI32(spec.H1-spec.H0), int32(1))
	maxIdx := int32(len(spec.SideRamp) - 1)

	if len(spec.TopRamp) > 0 {
		PaintIsoTop(pb, spec.U, spec.V, spec.DU, spec.DV, spec.H1, spec.TopRamp, spec.TopStyle, spec.Seed, spec.Mat, spec.ZBias)
	}

	// Left (SW) vertical face: (u, v+dv) -> (u+du, v+dv)
	lx0, ly0 := Iso(spec.U, spec.V+spec.DV, spec.H1)
	lx1, ly1 := Iso(spec.U+spec.DU, spec.V+spec.DV, spec.H1)
	lSpan := max(lx1-lx0, int32(1))
	pb.Brush = Brush{
		Z: 0.5, NX: NormLeft[0], NY: NormLeft[1],
		Occ: spec.Occ, Emis: 0, Mat: spec.Mat, ZTest: true,
	}
	for i := int32(0); i <= lSpan; i++ {
		t := float32(i) / float32(lSpan)
		gu := spec.U + spec.DU*t
		gv := spec.V + spec.DV
		x := lx0 + i
		yTop := roundI32(float32(ly0) + float32(ly1-ly0)*t)
		for j := int32(0); j < h; j++ {
			y := yTop + j
			curH := spec.H1 - float32(j)
			step := sideStep(spec.SideStyle, i, j, lSpan, h, spec.Seed, false)
			pb.Brush.Z = IsoZ(gu, gv, curH, spec.ZBias-0.001)
			pb.Put(x, y, spec.SideRamp[clampI32(step, 0, maxIdx)])
		}
	}

	// Right (SE) vertical face: (u+du, v+dv) -> (u+du, v)
	rx0, ry0 := Iso(spec.U+spec.DU, spec.V+spec.DV, spec.H1)
	rx1, ry1 := Iso(spec.U+spec.DU, spec.V, spec.H1)
	rSpan := max(rx1-rx0, int32(1))
	pb.Brush.NX = NormRight[0]
	pb.Brush.NY = NormRight[1]
	for i := int32(0); i <= rSpan; i++ {
		t := float32(i) / float32(rSpan)
		gu := spec.U + spec.DU
		gv := spec.V + spec.DV*(1.0-t)
		x := rx0 + i
		yTop := roundI32(float32(ry0) + float32(ry1-ry0)*t)
		for j := int32(0); j < h; j++ {
			y := yTop + j
			curH := spec.H1 - float32(j)
			step := sideStep(spec.SideStyle, i, j, rSpan, h, spec.Seed+19, true)
			pb.Brush.Z = IsoZ(gu, gv, curH, spec.ZBias-0.001)
			pb.Put(x, y, spec.SideRamp[clampI32(step, 0, maxIdx)])
		}
	}
}

func sideStep(style SideStyle, i, j, span, h int32, seed uint32, rightFace bool) int32 {
	switch style {
	case SideBlock:
		row := j / 4
		seamH := (j % 4) == 3
		bx := i + (row&1)*5
		seamV := (bx % 10) == 0
		var s int32
		if seamH || seamV {
			s = 1
		} else {
			s = 2
			if Hash2(bx/10, row, seed) > 0.7 {
				s = 3
			}
		}
		if j == 0 {
			s = min(s+1, int32(4))
		}
		return s
	case SideCliff:
		if j < 2 {
			return 3
		}
		if j < 5 {
			if rightFace {
				return 2
			}
			if Hash2(i>>2, j, seed) > 0.62 {
				return 3
			}
			return 2
		}
		row := j / 4
		if j%4 == 3 || ((i+row*4)%10 == 0) {
			return 0
		}
		if rightFace {
			return 1
		}
		if Hash2(i>>3, row, seed) > 0.58 {
			return 2
		}
		return 1
	case SidePlank:
		if (j % 3) == 2 {
			return 1
		}
		if Hash2(i>>3, j/3, seed) > 0.7 {
			return 3
		}
		return 2
	case SidePlaster:
		s := int32(3)
		if j >= h-4 {
			s = 1
		} else if j < 2 {
			s = 2
		}
		if i <= 1 || i >= span-1 {
			s = 1
		}
		return s
	case SideWaterEdge:
		if rightFace {
			if j == 0 {
				return 2
			}
			return 1
		}
		if j == 0 {
			return 3
		}
		if j == 1 {
			return 2
		}
		return 1
	default:
		return 1
	}
}

// PaintIsoWindow paints a Jiangnan carved wooden lattice window on the SW (left=true) or SE wall.
func PaintIsoWindow(pb *GBuffer, u, v, hBase float32, left bool, wPx, hPx int32, frameRamp []uint32, glassCol uint32, lit bool) {
	ox, oy := Iso(u, v, hBase)
	nx, ny := NormRight[0], NormRight[1]
	slope := float32(-0.5)
	duOff, dvOff := float32(0.0), float32(-0.3)
	if left {
		nx, ny = NormLeft[0], NormLeft[1]
		slope = 0.5
		duOff, dvOff = 0.3, 0.0
	}
	z := IsoZ(u+duOff, v+dvOff, hBase+float32(hPx), -0.004)

	for i := int32(0); i < wPx; i++ {
		dy := roundI32(float32(i) * slope)
		for j := int32(0); j < hPx; j++ {
			border := i == 0 || i == wPx-1 || j == 0 || j == hPx-1
			mullion := i == (wPx>>1) || j == (hPx>>1)
			if border || mullion {
				pb.Brush = Brush{Z: z, NX: nx, NY: ny, Occ: 0, Emis: 0, Mat: MatMatte, ZTest: false}
				idx := 0
				if border && len(frameRamp) > 1 {
					idx = 1
				}
				pb.Put(ox+i, oy+dy-j, frameRamp[idx])
			} else {
				emis := uint8(0)
				col := uint32(0x222a3a)
				if lit {
					emis = 140
					col = glassCol
				}
				pb.Brush = Brush{Z: z, NX: nx, NY: ny, Occ: 0, Emis: emis, Mat: MatMatte, ZTest: false}
				pb.Put(ox+i, oy+dy-j, col)
			}
		}
	}
	pb.Brush.ZTest = true
	pb.Brush.Emis = 0
}

// PaintJiangnanStudy paints the white-plaster Jiangnan Study with stepped horse-head gables,
// dark-slate tile roof, carved lattice windows, and porch lanterns.
func PaintJiangnanStudy(pb *GBuffer, u, v, hBase float32, lampsOn bool) {
	du := float32(2.9)
	dv := float32(2.4)
	wallH := float32(24.0)

	PaintIsoBox(pb, &IsoBoxSpec{
		U: u, V: v, DU: du, DV: dv, H0: hBase, H1: hBase + wallH,
		TopRamp: RampPlaster[:], SideRamp: RampPlaster[:],
		TopStyle: TopStone, SideStyle: SidePlaster,
		Occ: OccCast, Mat: MatMatte, Seed: 301,
	})

	// Stepped Jiangnan 马头墙 (Horse-Head Gables).
	gableSteps := [3][3]float32{
		{v - 0.10, v + dv + 0.10, 6.0},
		{v + 0.32, v + dv - 0.32, 12.0},
		{v + 0.78, v + dv - 0.78, 18.0},
	}
	for _, gu := range [2]float32{u - 0.08, u + du - 0.14} {
		for _, g := range gableSteps {
			PaintIsoBox(pb, &IsoBoxSpec{
				U: gu, V: g[0], DU: 0.24, DV: g[1] - g[0],
				H0: hBase + wallH - 1.0, H1: hBase + wallH + g[2],
				TopRamp: RampSlate[:], SideRamp: RampPlaster[:],
				TopStyle: TopStone, SideStyle: SidePlaster,
				Occ: OccCast, Mat: MatRoof, Seed: 305, ZBias: -0.004,
			})
		}
	}

	// Airtight concave dark-slate tile roof.
	roofH := float32(16.0)
	vMid := v + dv*0.5
	stepsU := roundI32(du * 26.0)
	stepsV := roundI32((dv + 0.5) * 26.0)
	for iv := int32(0); iv <= stepsV; iv++ {
		gv := (v - 0.25) + (float32(iv)/float32(stepsV))*(dv+0.5)
		dist := absF32(gv-vMid) / (dv*0.5 + 0.25)
		rh := float32(math.Round(float64(roofH * float32(math.Pow(math.Max(0.0, float64(1.0-dist)), 0.84)))))
		n := NormRoofL
		if gv < vMid {
			n = NormRoofR
		}
		for iu := int32(0); iu <= stepsU; iu++ {
			gu := u + 0.10 + (float32(iu)/float32(stepsU))*(du-0.20)
			sx, sy := Iso(gu, gv, hBase+wallH+rh)
			rib := ((iu / 4) % 2) == 0
			course := ((iv / 5) % 2) == 0
			onRidge := absF32(gv-vMid) < 0.10
			onEave := dist > 0.90
			step := 1
			switch {
			case onRidge:
				step = 4
			case onEave:
				step = 1
			case rib || course:
				step = 2
			}
			pb.Brush = Brush{
				Z: IsoZ(gu, gv, hBase+wallH+rh, -0.006),
				NX: n[0], NY: n[1], Occ: OccCast, Emis: 0, Mat: MatRoof, ZTest: true,
			}
			pb.Put(sx, sy, RampSlate[step])
			sub := step - 1
			if sub < 0 {
				sub = 0
			}
			pb.Put(sx, sy+1, RampSlate[sub])
		}
	}

	PaintIsoWindow(pb, u+0.35, v+dv, hBase+8.0, true, 11, 10, RampTimber[:], 0xffe290, lampsOn)
	PaintIsoWindow(pb, u+1.45, v+dv, hBase+1.0, true, 12, 16, RampTimber[:], 0x3b2618, false)
	if lampsOn {
		dx, dy := Iso(u+1.8, v+dv, hBase+7.0)
		pb.Brush = Brush{
			Z: IsoZ(u+1.8, v+dv, hBase+16.0, -0.006),
			NX: NormLeft[0], NY: NormLeft[1], Occ: 0, Emis: 85, Mat: MatMatte, ZTest: false,
		}
		pb.Put(dx, dy, RampWarm[3])
		pb.Put(dx+1, dy, RampWarm[2])
	}
	PaintIsoWindow(pb, u+du, v+dv-0.35, hBase+8.0, false, 13, 10, RampTimber[:], 0xffe290, lampsOn)

	// Hanging red porch lanterns under eaves.
	for _, pos := range [2][2]float32{{u + 1.25, v + dv + 0.16}, {u + 2.45, v + dv + 0.16}} {
		lu, lv := pos[0], pos[1]
		lx, ly := Iso(lu, lv, hBase+19.0)
		emis := uint8(0)
		cMid0, cMid1 := uint32(0xe86c58), uint32(0xd44638)
		if lampsOn {
			emis = 155
			cMid0, cMid1 = 0xffe694, 0xffc664
		}
		pb.Brush = Brush{
			Z: IsoZ(lu, lv, hBase+26.0, -0.008),
			Occ: 0, Emis: emis, Mat: MatMatte, ZTest: false,
		}
		pb.Put(lx, ly-2, 0x24160e)
		pb.Put(lx-1, ly, 0xd44638)
		pb.Put(lx, ly, cMid0)
		pb.Put(lx+1, ly, 0xd44638)
		pb.Put(lx-1, ly+1, 0xb03028)
		pb.Put(lx, ly+1, cMid1)
		pb.Put(lx+1, ly+1, 0xb03028)
		pb.Put(lx, ly+2, 0xf2c258)
	}
	pb.Brush.ZTest = true
	pb.Brush.Emis = 0
}

// PaintIsoWorkshop paints the Timber Workshop and Radio Pavilion with rooftop radio mast.
func PaintIsoWorkshop(pb *GBuffer, u, v, hBase float32, lampsOn bool) {
	du := float32(2.7)
	dv := float32(2.3)
	wallH := float32(22.0)

	PaintIsoBox(pb, &IsoBoxSpec{
		U: u, V: v, DU: du, DV: dv, H0: hBase, H1: hBase + wallH,
		TopRamp: RampTimber[:], SideRamp: RampTimber[:],
		TopStyle: TopWood, SideStyle: SidePlank,
		Occ: OccCast, Mat: MatMatte, Seed: 340,
	})

	roofH := float32(16.0)
	uMid := u + du*0.5
	vMid := v + dv*0.5
	stepsU := roundI32((du + 0.5) * 26.0)
	stepsV := roundI32((dv + 0.5) * 26.0)
	for iv := int32(0); iv <= stepsV; iv++ {
		gv := (v - 0.25) + (float32(iv)/float32(stepsV))*(dv+0.5)
		for iu := int32(0); iu <= stepsU; iu++ {
			gu := (u - 0.25) + (float32(iu)/float32(stepsU))*(du+0.5)
			duN := absF32(gu-uMid) / (du*0.5 + 0.25)
			dvN := absF32(gv-vMid) / (dv*0.5 + 0.25)
			d := max(duN, dvN)
			if d > 1.02 {
				continue
			}
			rh := float32(math.Round(math.Max(0.0, float64(roofH*(1.0-d*0.94)))))
			var n [2]float32
			if duN > dvN {
				if gu < uMid {
					n = NormRoofL
				} else {
					n = NormRoofR
				}
			} else if gv < vMid {
				n = NormRoofR
			} else {
				n = NormRoofL
			}
			sx, sy := Iso(gu, gv, hBase+wallH+rh)
			course := int32(math.Floor(float64(d*10.0)))%2 == 0
			step := 1
			if d < 0.13 {
				step = 4
			} else if course {
				step = 2
			}
			pb.Brush = Brush{
				Z: IsoZ(gu, gv, hBase+wallH+rh, -0.006),
				NX: n[0], NY: n[1], Occ: OccCast, Emis: 0, Mat: MatRoof, ZTest: true,
			}
			pb.Put(sx, sy, RampSlate[step])
			sub := step - 1
			if sub < 0 {
				sub = 0
			}
			pb.Put(sx, sy+1, RampSlate[sub])
		}
	}

	PaintIsoWindow(pb, u+0.35, v+dv, hBase+7.0, true, 11, 10, RampTimber[:], 0xffca68, lampsOn)
	PaintIsoWindow(pb, u+1.45, v+dv, hBase+1.0, true, 11, 15, RampTimber[:], 0x301d12, false)
	PaintIsoWindow(pb, u+du, v+dv-0.35, hBase+7.0, false, 11, 10, RampTimber[:], 0xffca68, lampsOn)

	// Radio lattice mast rising from north-east roof.
	mx, my := Iso(u+du-0.45, v+0.45, hBase+wallH+12.0)
	zMast := IsoZ(u+du-0.45, v+0.45, hBase+wallH+38.0, -0.010)
	pb.Brush = Brush{Z: zMast, NX: 0.0, NY: -0.5, Occ: 0, Emis: 0, Mat: MatMatte, ZTest: false}
	for j := int32(0); j < 28; j++ {
		spread := max(roundI32(3.5*(1.0-float32(j)/34.0)), int32(1))
		pb.Put(mx-spread, my-j, RampIron[2])
		pb.Put(mx+spread, my-j, RampIron[1])
		if j%5 == 0 {
			for x := -spread; x <= spread; x++ {
				pb.Put(mx+x, my-j, RampIron[2])
			}
		} else if j%5 == 2 {
			pb.Put(mx, my-j, RampIron[1])
		}
	}
	pb.Brush.Z = zMast - 0.002
	pb.Brush.Emis = 165
	pb.Put(mx-1, my-29, 0xff5a48)
	pb.Put(mx, my-29, 0xffc0ae)
	pb.Put(mx+1, my-29, 0xff5a48)
	pb.Put(mx, my-30, 0xff5a48)
	pb.Brush.ZTest = true
	pb.Brush.Emis = 0
}

// PaintIsoBridge paints an arched Jiangnan stone footbridge spanning the canal.
func PaintIsoBridge(pb *GBuffer, u, v, hWater float32, lampsOn bool) {
	du := float32(2.6)
	dv := float32(1.3)
	stepsU := roundI32(du * 26.0)
	stepsV := roundI32(dv * 26.0)

	for iu := int32(0); iu <= stepsU; iu++ {
		t := float32(iu) / float32(stepsU)
		archH := float32(math.Sin(float64(t)*math.Pi))*8.0 + 3.0
		gu := u + t*du
		for iv := int32(0); iv <= stepsV; iv++ {
			gv := v + (float32(iv)/float32(stepsV))*dv
			sx, sy := Iso(gu, gv, hWater+float32(math.Round(float64(archH))))
			isEdge := iv <= 2 || iv >= stepsV-2
			stepFlag := 3
			if ((iu / 6) % 2) == 0 {
				stepFlag = 2
			}
			z := IsoZ(gu, gv, hWater+archH, -0.005)
			pb.Brush = Brush{Z: z, NX: NormTop[0], NY: NormTop[1], Occ: OccCast, Emis: 0, Mat: MatMatte, ZTest: true}
			topIdx, botIdx := stepFlag, stepFlag
			if isEdge {
				topIdx, botIdx = 4, 3
			}
			pb.Put(sx, sy, RampStone[topIdx])
			pb.Put(sx, sy+1, RampStone[botIdx])

			if iv == stepsV {
				pb.Brush.Z = z - 0.001
				pb.Brush.NX = NormLeft[0]
				pb.Brush.NY = NormLeft[1]
				for k := int32(1); k <= 5; k++ {
					cIdx := 2
					if k == 5 {
						cIdx = 1
					}
					pb.Put(sx, sy+k, RampStone[cIdx])
				}
				if iu%14 == 0 {
					for k := int32(1); k <= 5; k++ {
						pb.Put(sx, sy-k, RampStone[3])
					}
				}
				pb.Put(sx, sy-4, RampStone[4])
			}
			if iv == 0 {
				pb.Brush.Z = z - 0.0005
				pb.Brush.Occ = 0
				pb.Brush.NX = NormRight[0]
				pb.Brush.NY = NormRight[1]
				if iu%14 == 0 {
					for k := int32(1); k <= 5; k++ {
						pb.Put(sx, sy-k, RampStone[3])
					}
				}
				pb.Put(sx, sy-4, RampStone[4])
			}
		}
	}

	lx, ly := Iso(u+du*0.5, v+dv, hWater+16.0)
	zL := IsoZ(u+du*0.5, v+dv, hWater+18.0, -0.010)
	emis := uint8(0)
	cSide, cMid := RampStone[2], RampStone[3]
	if lampsOn {
		emis = 155
		cSide, cMid = 0xffdc78, 0xfff8d6
	}
	pb.Brush = Brush{Z: zL, Occ: 0, Emis: emis, Mat: MatMatte, ZTest: false}
	pb.Put(lx-1, ly, cSide)
	pb.Put(lx, ly, cMid)
	pb.Put(lx+1, ly, cSide)
	pb.Brush.Z = zL - 0.001
	pb.Brush.Emis = 0
	pb.Brush.Occ = OccCast
	pb.Put(lx-1, ly-1, RampStone[3])
	pb.Put(lx, ly-2, RampStone[4])
	pb.Put(lx+1, ly-1, RampStone[3])
	pb.Brush.ZTest = true
}

func clampI32(v, lo, hi int32) int32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
