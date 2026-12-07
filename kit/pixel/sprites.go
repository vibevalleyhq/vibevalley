package pixel

import "math"

// TreeKind identifies hand-pixelled Jiangnan flora.
type TreeKind uint8

const (
	TreeBlossom TreeKind = iota
	TreeWillow
	TreeBamboo
)

// PaintIsoTree paints hand-pixelled isometric peach blossom, weeping willow, or emerald bamboo.
func PaintIsoTree(pb *GBuffer, u, v, hBase float32, kind TreeKind, seed uint32) {
	cx, cy := Iso(u, v, hBase)
	z := IsoZ(u, v, hBase+20.0, -0.006)

	if kind == TreeBamboo {
		stalks := [5][3]int32{{-6, 0, 26}, {-2, 2, 30}, {2, -1, 28}, {5, 2, 23}, {8, 4, 20}}
		for s, st := range stalks {
			ox, oy, sh := st[0], st[1], st[2]
			sign := float32(1.0)
			if s%2 == 0 {
				sign = -1.0
			}
			pb.Brush = Brush{Z: z - 0.001, NX: -0.4, NY: -0.4, Mat: MatFoliage, ZTest: true}
			for j := int32(0); j < sh; j++ {
				lean := roundI32(float32(j*j) * 0.0035 * sign)
				node := j%6 == 0
				c1, c2 := RampBamboo[2], RampBamboo[3]
				if node {
					c1, c2 = RampBamboo[1], RampBamboo[2]
				}
				pb.Put(cx+ox+lean, cy+oy-j, c1)
				pb.Put(cx+ox+lean+1, cy+oy-j, c2)
			}
			tx := cx + ox + roundI32(float32(sh*sh)*0.0035*sign)
			ty := cy + oy - sh
			for k := int32(-5); k <= 5; k++ {
				ak := k
				if ak < 0 {
					ak = -ak
				}
				ly := ty + ak - 1
				col := RampBamboo[3]
				if k < 0 {
					col = RampBamboo[4]
				}
				pb.Put(tx+k, ly, col)
				if ak < 4 {
					pb.Put(tx+k, ly+2, RampBamboo[2])
				}
			}
		}
		return
	}

	// Ground contact shadow ellipse.
	pb.Brush = Brush{Z: IsoZ(u, v, hBase, -0.001), NX: NormTop[0], NY: NormTop[1], Mat: MatMatte, ZTest: true}
	for dy := int32(-3); dy <= 3; dy++ {
		for dx := int32(-9); dx <= 9; dx++ {
			if float32(dx*dx)/81.0+float32(dy*dy)/9.0 <= 1.0 {
				pb.Put(cx+dx+2, cy+1+dy, 0x1a3022)
			}
		}
	}

	trunkH := int32(16)
	if kind == TreeWillow {
		trunkH = 18
	}
	pb.Brush = Brush{Z: z + 0.002, NX: -0.45, NY: 0.0, Occ: OccCast, Mat: MatMatte, ZTest: true}
	for j := int32(0); j < trunkH; j++ {
		w := int32(1)
		if j < 4 {
			w = 2
		}
		var lean int32
		if kind == TreeWillow {
			lean = roundI32(float32(j) * 0.3)
		} else {
			lean = roundI32(float32(math.Sin(float64(j) * 0.22)))
		}
		for dx := -w; dx <= w; dx++ {
			cIdx := 1
			if dx < 0 {
				cIdx = 2
			}
			pb.Put(cx+lean+dx, cy-j, RampTimber[cIdx])
		}
	}

	ramp := RampLeaf
	puffs := [5][4]int32{{-7, -18, 10, 7}, {7, -18, 10, 7}, {0, -25, 11, 8}, {-2, -15, 9, 6}, {5, -22, 8, 6}}
	if kind == TreeBlossom {
		ramp = RampBlossom
	} else if kind == TreeWillow {
		puffs = [5][4]int32{{3, -20, 13, 8}, {11, -18, 10, 7}, {-6, -17, 10, 7}, {5, -26, 11, 6}, {15, -13, 8, 6}}
	}

	for pi, pf := range puffs {
		ox, oy, rx, ry := pf[0], pf[1], pf[2], pf[3]
		for dy := -ry; dy <= ry; dy++ {
			for dx := -rx; dx <= rx; dx++ {
				nx := float32(dx) / float32(rx)
				ny := float32(dy) / float32(ry)
				d := nx*nx + ny*ny
				if d > 1.0 {
					continue
				}
				if d > 0.78 && Hash2(dx+int32(pi)*7, dy, seed) < 0.40 {
					continue
				}
				shade := nx*-0.55 + ny*-0.82
				step := 1
				switch {
				case shade > 0.34:
					step = 4
				case shade > 0.02:
					step = 3
				case shade > -0.36:
					step = 2
				}
				if Hash2((dx+20)>>1, (dy+20)>>1, seed+uint32(pi)) > 0.84 && step < 4 {
					step++
				}
				pb.Brush = Brush{
					Z: z - 0.002 - float32(pi)*0.0005,
					NX: nx * 0.7, NY: ny*0.7 - 0.35,
					Occ: OccCast, Mat: MatFoliage, ZTest: true,
				}
				pb.Put(cx+ox+dx, cy+oy+dy, ramp[step])
			}
		}
	}

	if kind == TreeWillow {
		pb.Brush = Brush{Z: z - 0.007, NX: 0.0, NY: -0.3, Mat: MatFoliage, ZTest: true}
		for i := int32(-9); i <= 18; i += 3 {
			length := int32(9) + int32(Hash2(i+20, 3, seed)*10.0)
			for j := int32(0); j < length; j++ {
				xOff := int32(0)
				if j > length-3 {
					xOff = 1
				}
				cIdx := 2
				if j%3 == 0 {
					cIdx = 3
				}
				pb.Put(cx+i+xOff, cy-13+j, ramp[cIdx])
			}
		}
	}
}

// PaintIsoLantern paints a carved Jiangnan stone garden lantern (石灯笼).
func PaintIsoLantern(pb *GBuffer, u, v, hBase float32, lampsOn bool) {
	cx, cy := Iso(u, v, hBase)
	z := IsoZ(u, v, hBase+12.0, -0.005)
	pb.Brush = Brush{Z: z, NX: -0.3, NY: -0.5, Occ: OccCast, Mat: MatMatte, ZTest: true}
	for dx := int32(-2); dx <= 2; dx++ {
		pb.Put(cx+dx, cy, RampStone[1])
	}
	for j := int32(1); j <= 6; j++ {
		pb.Put(cx-1, cy-j, RampStone[2])
		pb.Put(cx, cy-j, RampStone[3])
	}
	pb.Brush.Z = z - 0.001
	pb.Brush.Occ = 0
	if lampsOn {
		pb.Brush.Emis = 155
	} else {
		pb.Brush.Emis = 0
	}
	pb.Brush.ZTest = false
	for j := int32(7); j <= 9; j++ {
		cL, cM, cR := RampStone[1], RampStone[2], RampStone[1]
		if lampsOn {
			cL, cM, cR = 0xffd268, 0xfff8d4, 0xffc454
		}
		pb.Put(cx-1, cy-j, cL)
		pb.Put(cx, cy-j, cM)
		pb.Put(cx+1, cy-j, cR)
	}
	pb.Brush.Z = z - 0.002
	pb.Brush.Occ = OccCast
	pb.Brush.Emis = 0
	pb.Brush.NX = 0.0
	pb.Brush.NY = -0.8
	for dx := int32(-3); dx <= 3; dx++ {
		pb.Put(cx+dx, cy-10, RampStone[2])
	}
	for dx := int32(-2); dx <= 2; dx++ {
		pb.Put(cx+dx, cy-11, RampStone[3])
	}
	pb.Put(cx, cy-12, RampStone[4])
	pb.Brush.ZTest = true
}

// DrawChibiAgent draws a 14x20 chibi isometric teammate with walking bob, arm swing, and optional straw hat.
func DrawChibiAgent(pb *GBuffer, x, y int32, z float32, colors ChibiColors, phase float32, working bool, dirX int32, hasHat bool) {
	step := roundI32(float32(math.Sin(float64(phase) * 2.0 * math.Pi)))
	bob := step
	if bob < 0 {
		bob = -bob
	}
	f := int32(-1)
	if dirX >= 0 {
		f = 1
	}

	pb.Brush = Brush{Z: z, NX: 0.0, NY: -0.5, Mat: MatMatte, ZTest: true}
	pb.Rect(x-4, y, 9, 2, 0x16221c)
	pb.Rect(x-3, y-1, 7, 1, 0x1e2e26)

	by := y - bob
	legL, legR := int32(0), int32(0)
	if step > 0 {
		legL = -1
	}
	if step < 0 {
		legR = -1
	}
	pb.Rect(x-2, by-3+legL, 2, 3, colors.Pants)
	pb.Rect(x+1, by-3+legR, 2, 3, colors.Pants)

	pb.Rect(x-3, by-9, 7, 6, colors.Coat)
	pb.Rect(x-2, by-9, 3, 5, colors.CoatHi)
	pb.Rect(x-3, by-5, 7, 1, colors.Accent)

	armLift := step
	if working {
		armLift = roundI32(float32(math.Sin(float64(phase)*14.0)) * 2.0)
	}
	armOff := int32(0)
	if armLift > 0 {
		armOff = 1
	}
	pb.Rect(x-4, by-8-armOff, 1, 4, colors.Coat)
	pb.Rect(x+4, by-8-armOff, 1, 4, colors.CoatHi)
	handX := int32(-4)
	if f > 0 {
		handX = 4
	}
	workOff := int32(0)
	if working {
		workOff = 1
	}
	pb.Rect(x+handX, by-5-workOff, 1, 1, colors.Skin)

	pb.Rect(x-3, by-15, 7, 6, colors.Skin)
	pb.Rect(x-2, by-15, 4, 2, colors.SkinHi)
	eye1, eye2 := int32(-2), int32(0)
	if f > 0 {
		eye1, eye2 = 0, 2
	}
	pb.Rect(x+eye1, by-12, 1, 2, 0x16141a)
	pb.Rect(x+eye2, by-12, 1, 2, 0x16141a)

	if hasHat {
		pb.Rect(x-6, by-15, 13, 2, 0xb88a44)
		pb.Rect(x-4, by-17, 9, 2, 0xdcb264)
		pb.Rect(x-2, by-18, 5, 1, 0xf2d28a)
	} else {
		pb.Rect(x-4, by-16, 9, 3, colors.Hair)
		pb.Rect(x-3, by-17, 7, 2, colors.Hair)
		pb.Rect(x-2, by-16, 3, 1, colors.HairHi)
		sideX := int32(4)
		if f > 0 {
			sideX = -4
		}
		pb.Rect(x+sideX, by-14, 1, 3, colors.Hair)
	}
}

// DrawWupengBoat draws a moored Jiangnan 乌篷船 gently bobbing on the canal.
func DrawWupengBoat(pb *GBuffer, x, y, bob int32, z float32, lampsOn bool) {
	sy := y + bob
	pb.Brush = Brush{Z: z, NX: 0.0, NY: -0.6, Mat: MatMatte, ZTest: true}
	pb.Rect(x-12, sy+5, 26, 2, 0x102834)
	for i := int32(-11); i <= 12; i++ {
		dy := roundI32(float32(i) * 0.5)
		hull := uint32(0x7c4c2c)
		if i%3 == 0 {
			hull = 0x5c361e
		}
		pb.Rect(x+i, sy+dy, 2, 3, hull)
		pb.Rect(x+i, sy+dy-1, 2, 1, 0xa86f44)
	}
	for i := int32(-4); i <= 5; i++ {
		dy := roundI32(float32(i) * 0.5)
		canopy := uint32(0x1c222e)
		if i < 1 {
			canopy = 0x2a3140
		}
		pb.Rect(x+i, sy+dy-6, 2, 5, canopy)
		pb.Rect(x+i, sy+dy-7, 2, 1, 0x455066)
	}
	if lampsOn {
		pb.Brush.Emis = 155
		pb.Rect(x+12, sy+3, 2, 2, 0xffe284)
		pb.Brush.Emis = 0
	}
}

// DrawCalicoCat draws a curled calico cat napping on the sunny Study porch.
func DrawCalicoCat(pb *GBuffer, x, y, breathe int32, z float32) {
	pb.Brush = Brush{Z: z, NX: 0.0, NY: -0.6, Mat: MatMatte, ZTest: true}
	pb.Rect(x-4, y+1, 9, 2, 0x20262c)
	pb.Rect(x-4, y-2-breathe, 8, 4+breathe, 0xf2e8d4)
	pb.Rect(x-2, y-2-breathe, 4, 3, 0xd8823c)
	pb.Rect(x+2, y-1, 2, 2, 0x3a2c24)
	pb.Rect(x-4, y-3, 1, 2, 0xd8823c)
	pb.Rect(x-2, y-3, 1, 2, 0x3a2c24)
	pb.Rect(x-3, y-1, 1, 1, 0x241a16)
	pb.Rect(x+3, y, 2, 1, 0xd8823c)
}
