package pixel

import (
	"math"
	"sort"
)

// BakeStaticCourtyard paints the atmospheric backdrop and floating 11.2x10.6 isometric
// Jiangnan courtyard island with baked ambient occlusion.
func BakeStaticCourtyard(gbuf *GBuffer, world *DioramaWorld, mood *MoodConfig) {
	gbuf.Clear()
	PaintSkyBackdrop(gbuf, world.TimeOfDay, mood)
	PaintCloudSea(gbuf, mood)
	paintIslandBase(gbuf, world, mood)
	BakeOcclusion(gbuf, 4, 0.58, 0.42)
}

func paintIslandBase(pb *GBuffer, world *DioramaWorld, mood *MoodConfig) {
	// A. Unbroken 11.2 x 10.6 miniature diorama cutaway island base.
	PaintIsoBox(pb, &IsoBoxSpec{
		U: 0.0, V: 0.0, DU: 7.3, DV: 10.6, H0: -12.0, H1: 4.0,
		TopRamp: RampMeadow[:], SideRamp: RampCliff[:],
		TopStyle: TopGrass, SideStyle: SideCliff, Mat: MatMatte, Seed: 10,
	})
	PaintIsoBox(pb, &IsoBoxSpec{
		U: 7.3, V: 0.0, DU: 3.9, DV: 4.5, H0: -12.0, H1: 4.0,
		TopRamp: RampMeadow[:], SideRamp: RampCliff[:],
		TopStyle: TopGrass, SideStyle: SideCliff, Mat: MatMatte, Seed: 11,
	})

	// Southeast jade canal basin (u 7.3..11.2, v 4.4..10.6).
	PaintIsoBox(pb, &IsoBoxSpec{
		U: 7.3, V: 4.4, DU: 3.9, DV: 6.2, H0: -12.0, H1: 0.0,
		TopRamp: RampWater[:], SideRamp: RampCliff[:],
		TopStyle: TopWater, SideStyle: SideCliff, Mat: MatWater, Seed: 12,
	})
	PaintIsoBox(pb, &IsoBoxSpec{
		U: 7.3, V: 4.4, DU: 3.9, DV: 6.2, H0: 0.0, H1: 2.5,
		TopRamp: RampWater[:], SideRamp: RampWater[:],
		TopStyle: TopWater, SideStyle: SideWaterEdge, Mat: MatWater, Seed: 13, ZBias: -0.0005,
	})

	// East blossom peninsula receiving the stone arch bridge.
	PaintIsoBox(pb, &IsoBoxSpec{
		U: 9.6, V: 4.4, DU: 1.6, DV: 3.0, H0: 0.0, H1: 4.0,
		TopRamp: RampMeadow[:], SideRamp: RampStone[:],
		TopStyle: TopGrass, SideStyle: SideBlock, Occ: OccCast, Mat: MatMatte, Seed: 15,
	})

	// B. Upper elevated stone courtyard terrace (u 0..11.2, v 0..4.5, h = 4..10).
	PaintIsoBox(pb, &IsoBoxSpec{
		U: 0.0, V: 0.0, DU: 11.2, DV: 4.5, H0: 4.0, H1: 10.0,
		TopRamp: RampMeadow[:], SideRamp: RampStone[:],
		TopStyle: TopGrass, SideStyle: SideBlock, Occ: OccCast, Mat: MatMatte, Seed: 20,
	})
	PaintIsoTop(pb, 3.6, 0.5, 3.4, 3.8, 10.2, RampStone[:], TopStone, 21, MatMatte, 0.0)
	PaintIsoTop(pb, 0.4, 3.2, 10.4, 1.0, 10.2, RampStone[:], TopStone, 22, MatMatte, 0.0)

	// Stone stairs stepping down from upper terrace to farm terrace.
	PaintIsoBox(pb, &IsoBoxSpec{
		U: 4.4, V: 4.5, DU: 1.3, DV: 0.42, H0: 4.0, H1: 8.0,
		TopRamp: RampStone[:], SideRamp: RampStone[:],
		TopStyle: TopStone, SideStyle: SideBlock, Occ: OccCast, Mat: MatMatte, Seed: 24,
	})
	PaintIsoBox(pb, &IsoBoxSpec{
		U: 4.4, V: 4.92, DU: 1.3, DV: 0.42, H0: 4.0, H1: 6.0,
		TopRamp: RampStone[:], SideRamp: RampStone[:],
		TopStyle: TopStone, SideStyle: SideBlock, Occ: OccCast, Mat: MatMatte, Seed: 25,
	})

	// Stone balustrade parapet along upper terrace rim.
	for _, p := range [2]struct {
		u, du float32
		seed  uint32
	}{{0.1, 4.1, 26}, {5.9, 5.2, 27}} {
		PaintIsoBox(pb, &IsoBoxSpec{
			U: p.u, V: 4.25, DU: p.du, DV: 0.25, H0: 10.0, H1: 13.0,
			TopRamp: RampStone[:], SideRamp: RampStone[:],
			TopStyle: TopStone, SideStyle: SideBlock, Occ: OccCast, Mat: MatMatte, Seed: p.seed,
		})
	}

	// C. Stepping paths crisscrossing the lower farm terrace + waterside wooden boat dock.
	PaintIsoTop(pb, 0.25, 4.85, 6.95, 0.72, 4.2, RampPath[:], TopPath, 30, MatMatte, 0.0)
	PaintIsoTop(pb, 0.25, 7.62, 6.95, 0.44, 4.2, RampPath[:], TopPath, 31, MatMatte, 0.0)
	PaintIsoTop(pb, 2.50, 4.85, 0.34, 5.45, 4.2, RampPath[:], TopPath, 32, MatMatte, 0.0)
	PaintIsoTop(pb, 4.75, 4.85, 0.34, 5.45, 4.2, RampPath[:], TopPath, 33, MatMatte, 0.0)
	PaintIsoTop(pb, 0.25, 10.0, 6.95, 0.45, 4.2, RampPath[:], TopPath, 34, MatMatte, 0.0)

	PaintIsoBox(pb, &IsoBoxSpec{
		U: 7.0, V: 8.2, DU: 1.0, DV: 1.0, H0: 2.0, H1: 4.0,
		TopRamp: RampTimber[:], SideRamp: RampTimber[:],
		TopStyle: TopWood, SideStyle: SidePlank, Occ: OccCast, Mat: MatMatte, Seed: 35,
	})

	// D. Raised 2:1 isometric diamond farm plot beds.
	for i := range world.Plots {
		plot := &world.Plots[i]
		isDry := plot.Stage == StageWaiting || plot.Stage == StageBroken
		isEmpty := plot.Stage == StageEmpty || plot.Stage == StageLocked
		borderRamp := RampTimber[:]
		borderTop := TopWood
		borderSide := SidePlank
		if plot.Stage == StageLocked {
			borderRamp = RampStone[:]
			borderTop = TopStone
			borderSide = SideBlock
		}

		PaintIsoBox(pb, &IsoBoxSpec{
			U: plot.U, V: plot.V, DU: plot.DU, DV: plot.DV, H0: plot.H, H1: plot.H + 2.0,
			TopRamp: borderRamp, SideRamp: borderRamp,
			TopStyle: borderTop, SideStyle: borderSide,
			Occ: OccCast, Mat: MatMatte, Seed: 60 + uint32(i),
		})
		inset := clampF32(min(plot.DU, plot.DV)*0.08, 0.08, 0.14)
		soilRamp := RampSoil[:]
		soilStyle := TopSoil
		if isDry {
			soilRamp = RampSoilDry[:]
			soilStyle = TopSoilDry
		}
		if isEmpty {
			soilStyle = TopFallow
		}
		PaintIsoTop(pb, plot.U+inset, plot.V+inset, plot.DU-inset*2.0, plot.DV-inset*2.0,
			plot.H+2.2, soilRamp, soilStyle, 70+uint32(i), MatMatte, 0.0)

		if plot.Stage == StageHarvested {
			PaintIsoBox(pb, &IsoBoxSpec{
				U: plot.U + plot.DU*0.16, V: plot.V + plot.DV*0.18,
				DU: plot.DU * 0.32, DV: plot.DV * 0.32,
				H0: plot.H + 2.0, H1: plot.H + 8.0,
				TopRamp: RampTimber[:], SideRamp: RampTimber[:],
				TopStyle: TopWood, SideStyle: SidePlank, Occ: OccCast, Mat: MatMatte, Seed: 80 + uint32(i),
			})
			PaintIsoBox(pb, &IsoBoxSpec{
				U: plot.U + plot.DU*0.54, V: plot.V + plot.DV*0.44,
				DU: plot.DU * 0.28, DV: plot.DV * 0.28,
				H0: plot.H + 2.0, H1: plot.H + 7.0,
				TopRamp: RampCropAu[:], SideRamp: RampCropAu[:],
				TopStyle: TopPath, SideStyle: SidePlank, Occ: OccCast, Mat: MatMatte, Seed: 81 + uint32(i),
			})
		}
	}

	// E. Authentic Jiangnan architecture on upper terrace + central notice board.
	PaintJiangnanStudy(pb, 0.7, 0.65, 10.0, mood.LampsOn)
	PaintIsoWorkshop(pb, 7.1, 0.7, 10.0, mood.LampsOn)

	PaintIsoBox(pb, &IsoBoxSpec{
		U: 4.8, V: 1.3, DU: 1.0, DV: 0.2, H0: 13.0, H1: 20.0,
		TopRamp: RampTimber[:], SideRamp: RampTimber[:],
		TopStyle: TopWood, SideStyle: SidePlank, Occ: OccCast, Mat: MatMatte, Seed: 90,
	})
	nbx, nby := Iso(5.05, 1.52, 17.0)
	pb.Brush = Brush{Z: IsoZ(5.1, 1.6, 20.0, -0.005), Mat: MatMatte, ZTest: false}
	pb.Rect(nbx, nby, 4, 4, RampPlaster[4])
	pb.Rect(nbx+5, nby+2, 4, 3, RampCropAu[3])
	pb.Brush.ZTest = true

	// F. Arched Jiangnan stone footbridge & carved stone lanterns.
	PaintIsoBridge(pb, 7.1, 5.7, 2.5, mood.LampsOn)
	PaintIsoLantern(pb, 4.1, 4.05, 10.0, mood.LampsOn)
	PaintIsoLantern(pb, 6.1, 4.05, 10.0, mood.LampsOn)
	PaintIsoLantern(pb, 7.0, 7.8, 4.0, mood.LampsOn)
	for i := range world.Props {
		PaintIsoLantern(pb, world.Props[i].U, world.Props[i].V, 10.0, mood.LampsOn)
	}

	// G. Hand-pixelled Jiangnan flora.
	PaintIsoTree(pb, 0.38, 3.5, 10.0, TreeBlossom, 201)
	PaintIsoTree(pb, 4.1, 0.6, 10.0, TreeBamboo, 202)
	PaintIsoTree(pb, 6.4, 0.55, 10.0, TreeBamboo, 203)
	PaintIsoTree(pb, 10.5, 3.5, 10.0, TreeWillow, 204)
	PaintIsoTree(pb, 10.4, 6.2, 4.0, TreeBlossom, 205)

	// Meadow corner wildflowers.
	pb.Brush = Brush{Z: IsoZ(1.0, 5.5, 5.0, -0.002), NX: 0.0, NY: -0.8, Mat: MatMatte, ZTest: false}
	flowers := [6]struct {
		u, v, h float32
		c       uint32
	}{
		{0.3, 4.65, 4.0, 0xffe898},
		{6.9, 4.9, 4.0, 0xf8c0ce},
		{0.35, 10.2, 4.0, 0xfff4d0},
		{6.8, 10.2, 4.0, 0xf8c0ce},
		{10.1, 5.1, 4.0, 0xffe898},
		{10.5, 7.0, 4.0, 0xf8c0ce},
	}
	for _, fl := range flowers {
		fx, fy := Iso(fl.u, fl.v, fl.h)
		pb.Rect(fx, fy, 2, 2, fl.c)
	}
	pb.Brush.ZTest = true
}

// PaintDynamicLayer paints all per-frame dynamic elements and returns collected point lights.
func PaintDynamicLayer(pb *GBuffer, world *DioramaWorld, mood *MoodConfig, lights []PointLight) []PointLight {
	lights = lights[:0]
	t := world.SimTime

	// 1. Rooftop Workshop waving crimson pennant flag.
	pxFlag, pyFlag := Iso(9.35, 1.15, 70.0)
	pb.Brush = Brush{Z: 0.26, NX: 0.0, NY: -0.4, Mat: MatMatte, ZTest: true}
	for col := int32(0); col < 12; col++ {
		phase := t*5.0 - float32(col)*0.45
		s := float32(math.Sin(float64(phase)))
		wy := roundI32(s * float32(col) * 0.14)
		tone := RampCrimson[1]
		if s > 0.25 {
			tone = RampCrimson[3]
		} else if s > -0.35 {
			tone = RampCrimson[2]
		}
		height := int32(5)
		if col > 9 {
			height = 4
		}
		pb.Rect(pxFlag+2+col, pyFlag+wy, 1, height, tone)
	}

	// 2. Canal water shimmer, lotus blossoms, swimming koi & bobbing moored boat.
	paintCanalLife(pb, t, mood.LampsOn)

	// 3. Dynamic isometric crops + selection/hover outlines + status badges + night glow.
	lights = paintCrops(pb, world, lights)

	// 4. Napping breathing calico cat on Study porch.
	catX, catY := Iso(2.2, 3.6, 10.5)
	breathe := int32(0)
	if math.Sin(float64(t)*2.2) > 0.35 {
		breathe = 1
	}
	DrawCalicoCat(pb, catX, catY, breathe, IsoZ(2.2, 3.6, 14.0, -0.008))

	// 5. Depth-sorted chibi isometric teammates.
	order := make([]int, len(world.Helpers))
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(i, j int) bool {
		a := world.Helpers[order[i]]
		b := world.Helpers[order[j]]
		return (a.U + a.V) < (b.U + b.V)
	})
	for _, idx := range order {
		h := &world.Helpers[idx]
		sx, sy := Iso(h.U, h.V, h.H+0.5)
		zA := IsoZ(h.U, h.V, h.H+14.0, -0.012)
		DrawChibiAgent(pb, sx, sy, zA, h.Colors, h.Phase, h.Working, h.DirX, h.HasHat)
		isSel := world.Selected != nil && world.Selected.Kind == HitHelper && world.Selected.ID == h.ID
		isHov := world.Hovered != nil && world.Hovered.Kind == HitHelper && world.Hovered.ID == h.ID
		if isSel || isHov {
			pb.Brush = Brush{Z: 0.21, Emis: 100, Mat: MatUnlit, ZTest: false}
			col := uint32(0xd8f0ff)
			if isSel {
				col = 0xffe484
			}
			pb.Rect(sx-6, sy+2, 13, 2, col)
			pb.Brush.ZTest = true
		}
	}

	// 6. Living ambient particles (peach petals, smoke, fireflies, optional rain).
	paintParticles(pb, world, mood)

	// 7. Collect deferred warm lantern/window/beacon point lights.
	if mood.LampsOn {
		lm := mood.LampMul
		warmCol := HexToLinear(0xffc66e)
		lamps := [8][5]float32{
			{2.0, 3.3, 22.0, 62.0, 0.38 * lm},
			{3.8, 2.5, 22.0, 54.0, 0.34 * lm},
			{4.1, 4.05, 18.0, 70.0, 0.52 * lm},
			{6.1, 4.05, 18.0, 70.0, 0.52 * lm},
			{8.3, 3.3, 20.0, 62.0, 0.42 * lm},
			{8.4, 7.0, 17.0, 72.0, 0.58 * lm},
			{7.0, 7.8, 12.0, 58.0, 0.48 * lm},
			{9.8, 9.1, 5.0, 48.0, 0.44 * lm},
		}
		for _, lp := range lamps {
			lx, ly := Iso(lp[0], lp[1], lp[2])
			lights = append(lights, PointLight{
				X: float32(lx), Y: float32(ly),
				Radius: lp[3], Intensity: lp[4], Color: warmCol,
			})
		}
	}

	// Radio tower blinking crimson beacon.
	if math.Sin(float64(t)*3.1) > -0.2 {
		rx, ry := Iso(9.35, 1.15, 72.0)
		inten := float32(0.24)
		if mood.LampsOn {
			inten = 0.62
		}
		lights = append(lights, PointLight{
			X: float32(rx), Y: float32(ry),
			Radius: 22.0, Intensity: inten, Color: HexToLinear(0xff5a48),
		})
	}
	return lights
}

func paintCanalLife(pb *GBuffer, t float32, lampsOn bool) {
	zW := IsoZ(9.2, 9.2, 2.8, -0.004)
	pb.Brush = Brush{Z: zW, NX: 0.0, NY: -0.8, Mat: MatWater, ZTest: true}

	for k := 0; k < 6; k++ {
		shift := float32(math.Sin(float64(t)*1.4+float64(k)*1.3)) * 0.22
		wx, wy := Iso(7.8+float32(k%3)+shift, 7.8+float32(k/3)*1.2+float32(k%2)*0.4, 2.5)
		pb.Rect(wx, wy, 8, 1, RampWater[4])
		pb.Rect(wx+2, wy+1, 5, 1, RampWater[3])
	}

	lotuses := [5]struct {
		u, v   float32
		flower bool
	}{
		{8.0, 5.1, true},
		{9.1, 5.1, false},
		{8.2, 9.9, true},
		{10.2, 9.7, true},
		{10.6, 8.3, false},
	}
	for _, l := range lotuses {
		lx, ly := Iso(l.u, l.v, 2.5)
		pb.Rect(lx-3, ly-1, 7, 3, RampLeaf[3])
		pb.Rect(lx-2, ly, 5, 2, RampLeaf[2])
		if l.flower {
			pb.Rect(lx-1, ly-2, 3, 2, RampBlossom[3])
			pb.Rect(lx, ly-2, 1, 1, 0xfff2a8)
		}
	}

	k1x, k1y := Iso(8.9+float32(math.Cos(float64(t)*0.6))*0.7, 9.4+float32(math.Sin(float64(t)*0.6))*0.6, 2.5)
	pb.Rect(k1x, k1y, 4, 2, 0xf27b44)
	pb.Rect(k1x+1, k1y, 2, 1, 0xfff0d4)

	k2x, k2y := Iso(8.5+float32(math.Sin(float64(t)*0.5+1.4))*0.6, 5.1+float32(math.Cos(float64(t)*0.5+1.4))*0.3, 2.5)
	pb.Rect(k2x, k2y, 4, 2, 0xffd268)

	bx, by := Iso(9.2, 8.7, 3.5)
	boatBob := roundI32(float32(math.Sin(float64(t) * 2.1)))
	DrawWupengBoat(pb, bx, by, boatBob, IsoZ(9.2, 8.7, 7.0, -0.010), lampsOn)
}

func drawDiamondOutline(pb *GBuffer, u, v, du, dv, h float32, col uint32) {
	x0, y0 := Iso(u, v, h)
	x1, y1 := Iso(u+du, v, h)
	x2, y2 := Iso(u+du, v+dv, h)
	x3, y3 := Iso(u, v+dv, h)
	pts := [4][2]int32{{x0, y0}, {x1, y1}, {x2, y2}, {x3, y3}}
	pb.Brush = Brush{Z: 0.21, Emis: 105, Mat: MatUnlit, ZTest: false}
	for e := 0; e < 4; e++ {
		ax, ay := pts[e][0], pts[e][1]
		bx, by := pts[(e+1)%4][0], pts[(e+1)%4][1]
		dx := bx - ax
		if dx < 0 {
			dx = -dx
		}
		dy := by - ay
		if dy < 0 {
			dy = -dy
		}
		steps := max(max(dx, dy), int32(1))
		for s := int32(0); s <= steps; s += 2 {
			fx := ax + ((bx-ax)*s)/steps
			fy := ay + ((by-ay)*s)/steps
			pb.Rect(fx, fy, 2, 1, col)
		}
	}
	pb.Brush.ZTest = true
}

func paintCrops(pb *GBuffer, world *DioramaWorld, lights []PointLight) []PointLight {
	t := world.SimTime
	sway := roundI32(float32(math.Sin(float64(t)*2.5)) * 1.1)

	for i := range world.Plots {
		plot := &world.Plots[i]
		isSel := world.Selected != nil && world.Selected.Kind == HitPlot && world.Selected.Index == i
		isHov := world.Hovered != nil && world.Hovered.Kind == HitPlot && world.Hovered.Index == i
		if isSel || isHov {
			col := uint32(0xd8f0ff)
			if isSel {
				col = 0xffe484
			}
			drawDiamondOutline(pb, plot.U-0.06, plot.V-0.06, plot.DU+0.12, plot.DV+0.12, plot.H+2.5, col)
		}

		zBase := IsoZ(plot.U+plot.DU*0.5, plot.V+plot.DV*0.5, plot.H+5.0, -0.008)
		pb.Brush = Brush{Z: zBase, NX: 0.0, NY: -0.6, Mat: MatFoliage, ZTest: true}

		gridN := 2
		if plot.DU >= 1.5 {
			gridN = 3
		}
		stepU := max(plot.DU-0.50, float32(0.4)) / float32(gridN)
		stepV := max(plot.DV-0.50, float32(0.4)) / float32(gridN)
		offU := plot.U + 0.34
		offV := plot.V + 0.34

		switch plot.Stage {
		case StageSeeding:
			for ri := 0; ri < gridN; ri++ {
				for ci := 0; ci < gridN; ci++ {
					sx, sy := Iso(offU+float32(ci)*stepU, offV+float32(ri)*stepV, plot.H+2.0)
					pb.Rect(sx, sy-2, 2, 3, RampCropG[2])
					pb.Rect(sx-2, sy-3, 2, 2, RampCropG[4])
					pb.Rect(sx+1, sy-3, 2, 2, RampCropG[3])
				}
			}
		case StageGrowing:
			for ri := 0; ri < gridN; ri++ {
				for ci := 0; ci < gridN; ci++ {
					sx, sy := Iso(offU+float32(ci)*stepU, offV+float32(ri)*stepV, plot.H+2.0)
					tip := -sway
					if (ri+ci)&1 == 1 {
						tip = sway
					}
					pb.Rect(sx-1, sy-5, 3, 5, RampCropG[1])
					pb.Rect(sx-2+tip, sy-7, 5, 4, RampCropG[3])
					pb.Rect(sx-1+tip, sy-8, 3, 2, RampCropG[4])
				}
			}
		case StageFlowering:
			for ri := 0; ri < gridN; ri++ {
				for ci := 0; ci < gridN; ci++ {
					sx, sy := Iso(offU+float32(ci)*stepU, offV+float32(ri)*stepV, plot.H+2.0)
					tip := int32(0)
					if (ri+ci)&1 == 1 {
						tip = sway
					}
					pb.Rect(sx-1, sy-6, 3, 6, RampCropAu[1])
					pb.Rect(sx-2+tip, sy-8, 5, 4, RampCropAu[3])
					pb.Rect(sx-1+tip, sy-9, 3, 2, RampCropAu[4])
				}
			}
			cx, cy := Iso(plot.U+plot.DU*0.5, plot.V+plot.DV*0.5, plot.H+16.0)
			bob := roundI32(float32(math.Sin(float64(t)*3.8+float64(i))) * 2.0)
			pb.Brush = Brush{Z: 0.22, Emis: 140, Mat: MatUnlit, ZTest: false}
			pb.Rect(cx-1, cy-3+bob, 3, 7, 0xffe68a)
			pb.Rect(cx-3, cy-1+bob, 7, 3, 0xffe68a)
			pb.Rect(cx, cy-1+bob, 1, 3, 0xfffce4)
			pb.Brush.ZTest = true

			if world.TimeOfDay == TimeDusk || world.TimeOfDay == TimeNight {
				lx, ly := Iso(plot.U+plot.DU*0.5, plot.V+plot.DV*0.5, plot.H+6.0)
				lights = append(lights, PointLight{
					X: float32(lx), Y: float32(ly),
					Radius: 42.0, Intensity: 0.45, Color: HexToLinear(0xffd268),
				})
			}
		case StageWaiting:
			for ri := 0; ri < gridN; ri++ {
				for ci := 0; ci < gridN; ci++ {
					sx, sy := Iso(offU+float32(ci)*stepU, offV+float32(ri)*stepV, plot.H+2.0)
					pb.Rect(sx, sy-4, 2, 5, RampSoilDry[2])
					pb.Rect(sx+1, sy-5, 3, 2, RampSoilDry[3])
				}
			}
			drawAlertBadge(pb, plot.U+plot.DU*0.5, plot.V+plot.DV*0.5, plot.H+15.0, t, 0xf28749)
		case StageWeedy:
			for ri := 0; ri < gridN; ri++ {
				for ci := 0; ci < gridN; ci++ {
					sx, sy := Iso(offU+float32(ci)*stepU, offV+float32(ri)*stepV, plot.H+2.0)
					pb.Rect(sx-2, sy-4, 4, 4, RampLeaf[0])
					pb.Rect(sx-1, sy-6, 3, 3, RampLeaf[1])
				}
			}
			drawAlertBadge(pb, plot.U+plot.DU*0.5, plot.V+plot.DV*0.5, plot.H+15.0, t, 0x72bc68)
		case StageBroken:
			for ri := 0; ri < gridN; ri++ {
				for ci := 0; ci < gridN; ci++ {
					sx, sy := Iso(offU+float32(ci)*stepU, offV+float32(ri)*stepV, plot.H+2.0)
					pb.Rect(sx, sy-3, 2, 4, RampSoilDry[1])
				}
			}
			drawAlertBadge(pb, plot.U+plot.DU*0.5, plot.V+plot.DV*0.5, plot.H+15.0, t, 0xd24c4a)
		case StageHarvested:
			fx, fy := Iso(plot.U+0.2, plot.V+0.2, plot.H+9.0)
			pb.Brush = Brush{Z: 0.22, Emis: 90, Mat: MatUnlit, ZTest: false}
			pb.Rect(fx, fy-5, 1, 8, RampTimber[3])
			pb.Rect(fx+1, fy-5, 6, 4, 0x6fd38a)
			pb.Brush.ZTest = true
		case StageEmpty:
			cx, cy := Iso(plot.U+plot.DU*0.5, plot.V+plot.DV*0.5, plot.H+3.0)
			pb.Brush = Brush{Z: zBase - 0.002, NX: 0.0, NY: -0.8, Mat: MatMatte, ZTest: true}
			pb.Rect(cx-1, cy-4, 2, 8, RampPlaster[4])
			pb.Rect(cx-4, cy-1, 8, 2, RampPlaster[4])
		case StageLocked:
		}
	}
	return lights
}

func drawAlertBadge(pb *GBuffer, u, v, h, t float32, fill uint32) {
	cx, cy := Iso(u, v, h)
	bob := roundI32(float32(math.Sin(float64(t)*4.5)) * 2.0)
	pb.Brush = Brush{Z: 0.22, Emis: 120, Mat: MatUnlit, ZTest: false}
	pb.Rect(cx-4, cy-4+bob, 9, 8, 0x2b1812)
	pb.Rect(cx-3, cy-3+bob, 7, 6, fill)
	pb.Rect(cx, cy-2+bob, 1, 3, 0xfff4d6)
	pb.Rect(cx, cy+2+bob, 1, 1, 0xfff4d6)
	pb.Brush.ZTest = true
}

func paintParticles(pb *GBuffer, world *DioramaWorld, mood *MoodConfig) {
	t := world.SimTime
	pb.Brush = Brush{Z: 0.20, Mat: MatUnlit, ZTest: false}

	// Drifting peach-blossom petals.
	for i := 0; i < 8; i++ {
		phase := fractF32(t*0.18 + float32(i)*0.137)
		u, v := float32(10.4), float32(6.2)
		col := RampBlossom[3]
		if i%2 == 0 {
			u, v = 0.4, 3.6
			col = RampBlossom[4]
		}
		ox, oy := Iso(u, v, 28.0)
		px := ox + roundI32(phase*38.0+float32(math.Sin(float64(phase)*8.0+float64(i)))*5.0)
		py := oy + roundI32(phase*26.0)
		pb.Rect(px, py, 2, 1, col)
	}

	// Rising chimney smoke puffs above Workshop.
	sx0, sy0 := Iso(8.4, 1.4, 42.0)
	for i := 0; i < 5; i++ {
		phase := fractF32(t*0.35 + float32(i)*0.2)
		px := sx0 + roundI32(phase*10.0+float32(math.Sin(float64(phase)*5.0))*2.0)
		py := sy0 - roundI32(phase*18.0)
		col := RampStone[3]
		if phase < 0.4 {
			col = RampPlaster[4]
		}
		pb.Rect(px, py, 2, 2, col)
	}

	// Warm golden fireflies over rice fields & canal at dawn/dusk/night.
	if mood.Fireflies > 0.0 {
		pb.Brush.Emis = 165
		count := roundI32(10.0 * mood.Fireflies)
		for i := int32(0); i < count; i++ {
			fu := 1.0 + Hash2(i, 3, 99)*9.8
			fv := 4.2 + Hash2(i, 7, 99)*6.0
			fx, fy := Iso(fu, fv, 10.0)
			dx := roundI32(float32(math.Sin(float64(t)*1.1+float64(i)*1.7)) * 6.0)
			dy := roundI32(float32(math.Cos(float64(t)*1.6+float64(i)*2.3)) * 4.0)
			if math.Sin(float64(t)*2.8+float64(i)*1.1) > -0.1 {
				col := RampCropAu[4]
				if i%2 == 0 {
					col = RampWarm[4]
				}
				pb.Rect(fx+dx, fy+dy, 2, 2, col)
			}
		}
		pb.Brush.Emis = 0
	}

	// Optional crisp diagonal pixel rain streaks.
	if world.RainEnabled {
		w := int32(pb.W)
		h := int32(pb.H)
		for i := int32(0); i < 64; i++ {
			phase := fractF32(t*2.4 + Hash2(i, 11, 777))
			rx := (int32(Hash2(i, 23, 777)*float32(w)) + int32(phase*28.0)) % w
			ry := (int32(Hash2(i, 31, 777)*float32(h)) + int32(phase*140.0)) % h
			pb.Put(rx, ry, RampWater[4])
			pb.Put(rx-1, ry+2, RampWater[3])
			pb.Put(rx-2, ry+4, RampWater[2])
		}
	}

	pb.Brush.ZTest = true
}
