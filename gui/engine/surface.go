package engine

import (
	"math"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/input"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/mesh"
	"vibevalley.dev/vibevalley/gui/engine/render"
)

var surfaceTagTextStyle = style.Of(style.FontSize(11))

// Surface binds a 3D Low-Poly render.Renderer, IsoCamera, and input.Picker to a MyGo UI element.
// It replaces the legacy CPU pixel-buffer CanvasSurface with direct hardware-accelerated
// Low-Poly vector face rendering via mygo/ui.Painter.
type Surface struct {
	Camera   *math3d.IsoCamera
	Renderer *render.Renderer
	Picker   *input.Picker
	Lib      *mesh.Library

	lastBounds  myui.Rect
	islandBase  *mesh.Mesh
	baseCanvas  *myui.Canvas
	lastBaseKey surfaceBaseKey
	baseValid   bool
	fullCanvas  *myui.Canvas
	lastFullKey surfaceFullKey
	fullValid   bool
}

// NewSurface allocates a reusable 3D Low-Poly GPU surface.
func NewSurface() *Surface {
	return &Surface{
		Camera:     math3d.NewIsoCamera(float32(30 * math.Pi / 180)),
		Renderer:   render.NewRenderer(),
		Picker:     input.NewPicker(WorldSize, CanalMinX, CanalMaxX, 0, WorldSize),
		Lib:        mesh.DefaultLibrary(),
		islandBase: buildIslandPlinth(),
	}
}

// Release releases transient render queue capacity when a view hibernates.
func (s *Surface) Release() {
	if s.Renderer != nil {
		s.Renderer.Reset()
	}
	s.baseCanvas = nil
	s.baseValid = false
	s.fullCanvas = nil
	s.fullValid = false
}

// Click performs isometric 3D picking at element-local (x, y) coordinates and triggers
// courtyard interaction (water ripple + koi dispersal, plot tending, building/helper focus).
func (s *Surface) Click(x, y float32, world *World) InteractionOutcome {
	if world == nil || s.lastBounds.W <= 0 || s.lastBounds.H <= 0 {
		return InteractionOutcome{Kind: InteractNone}
	}
	s.syncCamera(s.lastBounds, world)
	ox, oy := s.viewportCenter(s.lastBounds)
	hit := s.Picker.Pick(x, y, s.Camera, ox, oy, world.PickTargets())
	return world.HandlePick(hit)
}

func (s *Surface) syncCamera(bounds myui.Rect, world *World) {
	s.Camera.FitViewport(bounds.W, bounds.H, float32(world.Size))
	s.Camera.PanX = world.CamPanX
	s.Camera.PanY = world.CamPanY
	z := world.CamZoom
	if z < 0.6 {
		z = 1.0
	}
	s.Camera.Zoom = z
}

func (s *Surface) viewportCenter(bounds myui.Rect) (float32, float32) {
	return bounds.X + bounds.W*0.5, bounds.Y + bounds.H*0.52
}

// Draw renders the complete 3D Low-Poly Jiangnan Cyber Server-Room courtyard onto painter p.
// Uses two-tier myui.Canvas render-to-texture caching:
//   - Static worlds (e.g. Notes 3D cover, paused farm) blit a single cached full-frame texture.
//   - Animated worlds blit the cached static backdrop+plinth+ground canvas and only project dynamic layers.
func (s *Surface) Draw(p *myui.Painter, bounds myui.Rect, world *World) {
	if p == nil || world == nil || bounds.W <= 0 || bounds.H <= 0 {
		return
	}
	s.lastBounds = bounds
	s.syncCamera(bounds, world)

	fullKey := computeFullKey(bounds, world)
	if s.fullValid && fullKey == s.lastFullKey && s.fullCanvas != nil {
		p.Image(s.fullCanvas.Bitmap(), bounds, myui.FillBox)
		return
	}

	mood := render.MoodFor(world.TimeOfDay.String())
	if !s.baseValid || fullKey.base != s.lastBaseKey || s.baseCanvas == nil {
		s.drawBaseLayerToCanvas(p, fullKey.base, world, mood)
	}

	// Render full frame into fullCanvas when world is static (or first frame) so subsequent
	// identical repaints (e.g. Notes cover on keystroke/scroll) hit the O(1) GPU blit path.
	if s.lastFullKey.simTime == fullKey.simTime && s.lastFullKey.base == fullKey.base {
		cv := s.ensureCanvas(&s.fullCanvas, fullKey.base.w, fullKey.base.h)
		localBounds := myui.Rect{X: 0, Y: 0, W: float32(fullKey.base.w), H: float32(fullKey.base.h)}
		ox, oy := s.viewportCenter(localBounds)
		cv.Draw(p, func(cp *myui.Painter) {
			cp.Image(s.baseCanvas.Bitmap(), localBounds, myui.FillBox)
			s.drawDynamicLayers(cp, localBounds, world, ox, oy, mood)
		})
		s.lastFullKey = fullKey
		s.fullValid = true
		p.Image(s.fullCanvas.Bitmap(), bounds, myui.FillBox)
		return
	}

	s.fullValid = false
	s.lastFullKey = fullKey
	ox, oy := s.viewportCenter(bounds)
	p.Image(s.baseCanvas.Bitmap(), bounds, myui.FillBox)
	s.drawDynamicLayers(p, bounds, world, ox, oy, mood)
}

func (s *Surface) drawDynamicLayers(p *myui.Painter, bounds myui.Rect, world *World, ox, oy float32, mood render.Mood) {
	// Reset per-frame render queue & register warm lantern / building lights
	s.Renderer.Reset()
	s.Renderer.SetViewport(bounds)
	s.registerLights(world)

	// 4. Submit animated water-cooling canal & koi fish
	world.Water.Submit(s.Renderer, s.Camera, ox, oy, mood)

	// 5. Submit buildings (Matou-wall Study, Timber Workshop, Stone Arch Bridge)
	for i := range world.Buildings {
		b := world.Buildings[i]
		tr := math3d.Transform{
			Pos:   math3d.V3(b.X, 0, b.Z),
			Scale: math3d.V3(1, 1, 1),
		}
		var m *mesh.Mesh
		switch b.Kind {
		case "study":
			m = s.Lib.StudyBuilding
		case "workshop":
			m = s.Lib.WorkshopBuilding
		case "bridge":
			m = s.Lib.ArchBridge
		}
		s.Renderer.Submit(m, tr, render.LayerScene, s.Camera, ox, oy, mood)
	}

	// 6. Submit server-rack farm plots & multi-language Low-Poly crops
	for i := range world.Plots {
		pl := world.Plots[i]
		tr := math3d.Transform{
			Pos:   math3d.V3(pl.X, 0, pl.Z),
			Scale: math3d.V3(1, 1, 1),
		}
		s.Renderer.Submit(s.Lib.PlotServerBase, tr, render.LayerScene, s.Camera, ox, oy, mood)

		soil := s.Lib.PlotSoilHealthy
		switch pl.Stage {
		case StageWaiting:
			soil = s.Lib.PlotSoilDry
		case StageBroken:
			soil = s.Lib.PlotSoilBroken
		}
		s.Renderer.Submit(soil, tr, render.LayerScene, s.Camera, ox, oy, mood)

		if pl.Stage != StageEmpty && pl.Stage != StageLocked {
			crop := s.Lib.Crop(string(pl.Stage), string(pl.Species))
			// Subtle gentle breeze sway for growing/flowering crops
			sway := float32(0)
			if pl.Stage == StageGrowing || pl.Stage == StageFlowering {
				sway = float32(math.Sin(float64(world.SimTime*1.8+float32(pl.Index)))) * 0.05
			}
			cropTr := math3d.Transform{
				Pos:   math3d.V3(pl.X, 0, pl.Z),
				Scale: math3d.V3(1, 1, 1),
				Yaw:   sway,
			}
			s.Renderer.Submit(crop, cropTr, render.LayerScene, s.Camera, ox, oy, mood)
		}
	}

	// 7. Submit courtyard decorations (lanterns, bamboo, willow, boat, rockery, tea pavilion)
	for i := range world.Decorations {
		d := world.Decorations[i]
		sc := d.Scale
		if sc <= 0 {
			sc = 1.0
		}
		y := float32(0)
		if d.Asset == "boat" || d.Asset == "p_boat" {
			y = world.Water.HeightAt(d.X, d.Z)
		}
		tr := math3d.Transform{
			Pos:   math3d.V3(d.X, y, d.Z),
			Scale: math3d.V3(sc, sc, sc),
			Yaw:   d.Yaw,
		}
		s.Renderer.Submit(s.Lib.Decoration(d.Asset), tr, render.LayerScene, s.Camera, ox, oy, mood)
	}

	// 8. Submit A*-patrolling Low-Poly chibi helpers (zero-alloc cached body + swung limbs)
	for i := range world.Helpers {
		h := world.Helpers[i]
		bob := float32(math.Abs(math.Sin(float64(h.Phase)))) * 0.05
		swing := float32(math.Sin(float64(h.Phase))) * 0.08
		parts := s.Lib.HelperParts(h.Colors.Coat, h.Colors.Accent, h.Colors.Hair, h.HasHat)
		baseTr := math3d.Transform{
			Pos:   math3d.V3(h.X, bob, h.Z),
			Scale: math3d.V3(1, 1, 1),
			Yaw:   h.Yaw,
		}
		s.Renderer.Submit(parts.Body, baseTr, render.LayerScene, s.Camera, ox, oy, mood)
		s64, c64 := math.Sincos(float64(h.Yaw))
		sinY, cosY := float32(s64), float32(c64)
		posTr := baseTr
		posTr.Pos.X += swing * sinY
		posTr.Pos.Z += swing * cosY
		s.Renderer.Submit(parts.LimbPos, posTr, render.LayerScene, s.Camera, ox, oy, mood)
		negTr := baseTr
		negTr.Pos.X -= swing * sinY
		negTr.Pos.Z -= swing * cosY
		s.Renderer.Submit(parts.LimbNeg, negTr, render.LayerScene, s.Camera, ox, oy, mood)
	}

	// 9. Depth-sort back-to-front and paint all Low-Poly faces
	s.Renderer.Flush(p)

	// 10. Overlay effects: water ripples, selected plot outline, rain streaks, floating tags
	world.Water.PaintRipples(p, s.Camera, ox, oy)
	s.paintSelectedPlotHighlight(p, world, ox, oy)
	if world.RainEnabled {
		s.paintRain(p, world, ox, oy)
	}
	s.paintFloatingTags(p, world, ox, oy, mood)
}

func (s *Surface) registerLights(world *World) {
	// Warm doorway & workshop lights
	s.Renderer.AddPointLight(render.PointLight{
		Pos: math3d.V3(3.1, 1.2, 3.8), Color: math3d.HexRGB(0xFFCA6E), Radius: 5.5, Strength: 0.95,
	})
	s.Renderer.AddPointLight(render.PointLight{
		Pos: math3d.V3(12.6, 1.2, 3.4), Color: math3d.HexRGB(0x70D8F0), Radius: 5.0, Strength: 0.85,
	})
	for _, d := range world.Decorations {
		if d.Asset == "lantern" || d.Asset == "lantern-stone" || d.Asset == "p_lantern" {
			s.Renderer.AddPointLight(render.PointLight{
				Pos: math3d.V3(d.X, 1.1, d.Z), Color: math3d.HexRGB(0xFFD07A), Radius: 4.5, Strength: 0.90,
			})
		}
	}
}

func (s *Surface) submitCourtyardGround(world *World, ox, oy float32, mood render.Mood) {
	stoneLight := math3d.HexRGB(0xE2DDD0)
	stoneAlt := math3d.HexRGB(0xD8D3C5)
	grassLight := math3d.HexRGB(0x88AE74)
	grassAlt := math3d.HexRGB(0x7DA36B)
	curbStone := math3d.HexRGB(0xC2BEB2)

	// Emit merged runs along Z where consecutive tiles share color (e.g. full canal quays).
	emitBank := func(x0, x1 int) {
		for tx := x0; tx < x1; tx++ {
			fx := float32(tx)
			tileColor := func(tz int) math3d.ColorRGB {
				isEdge := tx == x0 || tx == x1-1 || tz == 0 || tz == world.Size-1
				isCanalQuay := tx == CanalMinX-1 || tx == CanalMaxX
				if isCanalQuay {
					return curbStone
				}
				if isEdge {
					if (tx+tz)%2 == 0 {
						return grassLight
					}
					return grassAlt
				}
				if tz <= 4 {
					if (tx+tz)%2 == 0 {
						return stoneLight
					}
					return stoneAlt
				}
				if (tx+tz)%2 == 0 {
					return grassLight.Mix(stoneLight, 0.35)
				}
				return grassAlt.Mix(stoneAlt, 0.35)
			}
			for tz := 0; tz < world.Size; {
				col := tileColor(tz)
				runEnd := tz + 1
				for runEnd < world.Size && tileColor(runEnd) == col {
					runEnd++
				}
				s.Renderer.SubmitQuadUp(
					math3d.V3(fx, 0, float32(tz)),
					math3d.V3(fx, 0, float32(runEnd)),
					math3d.V3(fx+1, 0, float32(runEnd)),
					math3d.V3(fx+1, 0, float32(tz)),
					col, 1.0, 0.0, render.LayerGround, s.Camera, ox, oy, mood,
				)
				tz = runEnd
			}
		}
	}
	emitBank(0, CanalMinX)
	emitBank(CanalMaxX, world.Size)
}

func (s *Surface) paintSelectedPlotHighlight(p *myui.Painter, world *World, ox, oy float32) {
	if world.SelectedPlot < 0 || world.SelectedPlot >= len(world.Plots) {
		return
	}
	pl := world.Plots[world.SelectedPlot]
	r := float32(0.98)
	y := float32(0.24)
	corners := [4]math3d.Vec3{
		math3d.V3(pl.X-r, y, pl.Z-r),
		math3d.V3(pl.X-r, y, pl.Z+r),
		math3d.V3(pl.X+r, y, pl.Z+r),
		math3d.V3(pl.X+r, y, pl.Z-r),
	}
	var outline myui.Path
	for i, c := range corners {
		sx, sy, _ := s.Camera.Project(c, ox, oy)
		if i == 0 {
			outline.MoveTo(sx, sy)
		} else {
			outline.LineTo(sx, sy)
		}
	}
	outline.Close()
	p.StrokePath(&outline, 2.0, style.RGBA(244, 198, 86, 0.92))
}

func (s *Surface) paintRain(p *myui.Painter, world *World, ox, oy float32) {
	col := style.RGBA(205, 226, 240, 0.57)
	for i := range world.Rain {
		d := world.Rain[i]
		x0, y0, _ := s.Camera.Project(math3d.V3(d.X, d.Y, d.Z), ox, oy)
		x1, y1, _ := s.Camera.Project(math3d.V3(d.X-0.08, d.Y-0.55, d.Z), ox, oy)
		p.Line(x0, y0, x1, y1, 1.1, col)
	}
}

func (s *Surface) paintFloatingTags(p *myui.Painter, world *World, ox, oy float32, mood render.Mood) {
	if len(world.Tags) == 0 {
		return
	}
	bg := style.RGBA(248, 246, 240, 0.90)
	border := style.RGBA(186, 180, 168, 0.86)
	ink := style.RGBA(38, 42, 48, 1.0)
	if mood.Name == "night" {
		bg = style.RGBA(28, 36, 52, 0.90)
		border = style.RGBA(88, 108, 140, 0.86)
		ink = style.RGBA(236, 240, 248, 1.0)
	}
	for i := range world.Tags {
		tag := world.Tags[i]
		sx, sy, _ := s.Camera.Project(math3d.V3(tag.X, tag.Y, tag.Z), ox, oy)
		layout := p.ShapeText(tag.Text, surfaceTagTextStyle, 220)
		if layout == nil {
			continue
		}
		tw, th := layout.Width, layout.Height
		box := myui.Rect{X: sx - tw*0.5 - 8, Y: sy - th - 6, W: tw + 16, H: th + 8}
		p.Fill(box, bg, 6)
		p.Border(box, border, 1, 6)
		p.Text(layout, box.X+8, box.Y+4, ink)
	}
}

// buildIslandPlinth constructs the sculpted floating-island bluestone/earth cliff underside
// with an open central trough for the water-cooling canal.
func buildIslandPlinth() *mesh.Mesh {
	m := mesh.New("island_plinth")
	topTrim := math3d.HexRGB(0xAAA496)
	cliff := math3d.HexRGB(0x7B7468)
	deepEarth := math3d.HexRGB(0x575048)
	canalBed := math3d.HexRGB(0x3B5E68)
	canalWall := math3d.HexRGB(0x8D897F)

	// Left bank cliff slab [0..7]
	mesh.AddBox(m, 0, -0.55, 0, float32(CanalMinX), 0.0, float32(WorldSize), topTrim, cliff)
	mesh.AddBox(m, 0.35, -1.20, 0.35, float32(CanalMinX)-0.1, -0.55, float32(WorldSize)-0.35, cliff, deepEarth)

	// Right bank cliff slab [9..16]
	mesh.AddBox(m, float32(CanalMaxX), -0.55, 0, float32(WorldSize), 0.0, float32(WorldSize), topTrim, cliff)
	mesh.AddBox(m, float32(CanalMaxX)+0.1, -1.20, 0.35, float32(WorldSize)-0.35, -0.55, float32(WorldSize)-0.35, cliff, deepEarth)

	// Recessed canal floor beneath the water [7..9]
	mesh.AddBox(m, float32(CanalMinX), -0.60, 0, float32(CanalMaxX), -0.34, float32(WorldSize), canalBed, canalWall)
	mesh.AddBox(m, float32(CanalMinX), -1.15, 0.35, float32(CanalMaxX), -0.60, float32(WorldSize)-0.35, cliff, deepEarth)

	return m
}
