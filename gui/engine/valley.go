package engine

import (
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/mesh"
	"vibevalley.dev/vibevalley/gui/engine/render"
)

type valleyMeshes struct {
	quay, hills, tea, town *mesh.Mesh
	reflections            []reflection
}

var sharedValley = sync.OnceValue(func() *valleyMeshes {
	banks := &valleyMeshes{
		quay: buildWaterfront(), hills: buildFoothills(), tea: mesh.BuildTeaTerraces(), town: mesh.BuildRiverTown(),
	}
	banks.reflections = riverReflections(banks)
	return banks
})

// NewValleySurface adds the two outer banks to the desktop map. The compact
// scene used by note covers and mobile does not allocate the district meshes.
func newValleySurfaceImpl() *Surface {
	s := NewSurface()
	s.valley = sharedValley()
	return s
}

// DistrictAt uses local pointer coordinates and the same camera as the farm.
// The courtyard takes precedence over scenery and keeps its own pick targets.
func (s *Surface) DistrictAt(x, y float32, w *World) (CameraPreset, bool) {
	if s.valley == nil || w == nil || s.lastBounds.W <= 0 || s.lastBounds.H <= 0 {
		return "", false
	}
	s.syncCamera(s.lastBounds, w)
	ox, oy := s.viewportCenter(myui.Rect{W: s.lastBounds.W, H: s.lastBounds.H})
	wx, wz := s.Camera.ScreenToWorld(x, y, ox, oy, 0)
	if wx < 0 && meshContains(s.valley.tea, wx, wz, s.Camera.SinP) {
		return CameraTea, true
	}
	if wz < 0 && meshContains(s.valley.town, wx, wz, s.Camera.SinP) {
		return CameraHarbor, true
	}
	return "", false
}

// Project the silhouette onto the same ground plane as the pointer. This
// includes treetops and eaves without turning the surrounding water into a hit.
func meshContains(m *mesh.Mesh, x, z, sinPitch float32) bool {
	b := m.Bounds
	slope := .5 / sinPitch
	if x < b.Min.X-b.Max.Y*slope || x > b.Max.X-b.Min.Y*slope ||
		z < b.Min.Z-b.Max.Y*slope || z > b.Max.Z-b.Min.Y*slope {
		return false
	}
	for i := range m.Faces {
		f := &m.Faces[i]
		a := f.V[f.Count-1]
		ax, az := a.X-a.Y*slope, a.Z-a.Y*slope
		in := false
		for _, v := range f.V[:f.Count] {
			bx, bz := v.X-v.Y*slope, v.Z-v.Y*slope
			if (az > z) != (bz > z) && x < ax+(z-az)*(bx-ax)/(bz-az) {
				in = !in
			}
			ax, az = bx, bz
		}
		if in {
			return true
		}
	}
	return false
}

// The jade river continues beyond the canal. Long, broken horizontal bands
// follow the projection of the water plane instead of the window size.
func (s *Surface) paintEstuary(p *myui.Painter, b myui.Rect, ox, oy float32, mood render.Mood) {
	deep := mood.WaterDeep.Mix(mood.SkyTop, .055)
	top := mood.SkyTop.Mix(mood.SkyBottom, .37)
	bottom := deep.Mix(mood.WaterCrest, .13)
	p.FillGradient(b, myui.LinearGradient{Stops: []myui.GradientStop{
		{Color: top.ToStyleColor(1)}, {At: .36, Color: mood.WaterCrest.Mix(mood.SkyTop, .24).ToStyleColor(1)},
		{At: .72, Color: mood.WaterCrest.Mix(deep, .43).ToStyleColor(1)}, {At: 1, Color: bottom.ToStyleColor(1)}}, Angle: 180, Oklab: true}, 0)
	scale := s.Camera.TileScale * s.Camera.Zoom
	s.paintRiverLight(p, ox, oy, mood)
	s.paintReflections(p, b, ox, oy, mood)
	// Group highlights into short, staggered runs on the water.
	var seed uint32 = 5767
	random := func() float32 {
		seed = seed*1664525 + 1013904223
		return float32(seed>>8) / 16777216
	}
	for range 870 {
		i, j := random()*56-27, random()*32-9
		u, v := i*.5+j, j-i*.5
		x, y, _ := s.Camera.Project(math3d.V3(u, -.14, v), ox, oy)
		t := random()
		alpha := .15 + .32*random()
		if x < -2*scale || y < -scale || x > b.W+scale || y > b.H+scale {
			continue
		}
		tone := mood.SkyBottom.Mix(mood.WaterCrest, .32)
		if t < .43 {
			tone = mood.WaterDeep
			alpha *= .61
		}
		if mood.Name == "night" {
			tone = mood.WaterCrest
			alpha *= .43
		}
		width := (.14 + t*t*.78) * scale
		for k := 0; k < 1+int(t*3); k++ {
			w := width * (1 - float32(k)*.22)
			h := max(.031*scale, 1)
			p.Fill(myui.Rect{X: x + .15*float32(k%2)*scale, Y: y + float32(k)*.092*scale, W: w, H: h}, tone.ToStyleColor(alpha), 0)
		}
	}
	// A bank casts a thin parallelogram. Shear a strip along the projected
	// edge instead of allocating a path mask as large as the whole quay.
	for _, bank := range [][4]float32{{0, 16, 7, 16}, {9, 16, 16, 16}, {16, 16, 16, 0}} {
		x0, y0, _ := s.Camera.Project(math3d.V3(bank[0], -.14, bank[1]), ox, oy)
		x1, y1, _ := s.Camera.Project(math3d.V3(bank[2], -.14, bank[3]), ox, oy)
		if x1 < 0 || x0 > b.W || max(y0, y1)+scale < 0 || min(y0, y1) > b.H {
			continue
		}
		p.Transform(myui.Matrix{A: 1, B: (y1 - y0) / (x1 - x0), D: 1, X: x0, Y: y0}, func() {
			for i := 3; i > 0; i-- {
				p.Fill(myui.Rect{W: x1 - x0, H: float32(i) * .18 * scale}, style.RGBA(13, 58, 69, .18), 0)
			}
		})
	}
}

var bankLamps = [...]math3d.Vec3{
	math3d.V3(-2.83, 1.31, 6.9), math3d.V3(9.86, 1.03, -2.21), math3d.V3(12.34, 1.03, -2.21),
	math3d.V3(16.42, .84, 6.96), math3d.V3(5.22, .84, 16.46),
}

func (s *Surface) submitRiverbanks(ox, oy float32, mood render.Mood) {
	v := math3d.V3
	for _, pos := range bankLamps {
		s.Renderer.AddPointLight(render.PointLight{Pos: pos, Color: math3d.HexRGB(0xffa443), Radius: 2, Strength: 1.4})
	}
	// Keep the static river landscape behind the playable plots and characters.
	for _, bank := range [...]struct {
		model *mesh.Mesh
		haze  float32
	}{
		{s.valley.hills, .60}, {s.valley.tea, .065}, {s.valley.town, .08}, {s.valley.quay, 0},
	} {
		light := mood
		light.Haze += bank.haze * (1 - light.Haze)
		s.Renderer.Submit(bank.model, math3d.IdentityTransform(), render.LayerPlinth, s.Camera, ox, oy, light)
	}
	prop := func(layer render.RenderLayer, name string, x, y, z, scale, yaw float32) {
		s.Renderer.Submit(s.Lib.Decoration(name), math3d.Transform{Pos: v(x, y, z), Scale: v(scale, scale, scale), Yaw: yaw}, layer, s.Camera, ox, oy, mood)
	}
	for _, tr := range moorings {
		s.Renderer.Submit(s.Lib.Decoration("boat"), tr, render.LayerPlinth, s.Camera, ox, oy, mood)
	}
	prop(render.LayerScene, "lantern", 16.42, .075, 6.96, .85, 0)
	prop(render.LayerScene, "lantern", 5.22, .075, 16.46, .85, 0)
}
