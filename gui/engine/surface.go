package engine

import (
	"math"
	"sync"
	"time"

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

	lastBounds myui.Rect
	*courtyardMeshes
	valley      *valleyMeshes
	rotor       *mesh.Mesh
	baseCanvas  *myui.Canvas
	lastBaseKey surfaceBaseKey
	baseValid   bool
	baseDrawn   time.Time
	fullCanvas  *myui.Canvas
	lastFullKey surfaceFullKey
	fullValid   bool
	fullDrawn   time.Time
}

// Views share the immutable templates. Only the turning wheel needs
// a separate writable vertex buffer in each surface.
type courtyardMeshes struct {
	islandBase *mesh.Mesh
	paving     *mesh.Mesh
	fixtures   *mesh.Mesh
	meadow     *mesh.Mesh
	gardenWall *mesh.Mesh
	waterworks *mesh.Mesh
	wheel      *mesh.Mesh
}

var sharedCourtyard = sync.OnceValue(func() *courtyardMeshes {
	return &courtyardMeshes{
		wheel:      buildMillWheel(),
		gardenWall: mesh.BuildGardenWall(),
		waterworks: buildWaterworks(),
		paving:     buildPaving(),
		fixtures:   buildFixtures(),
		meadow:     buildMeadow(),
		islandBase: buildIslandPlinth(),
	}
})

// NewSurface allocates a reusable 3D Low-Poly GPU surface.
func NewSurface() *Surface {
	models := sharedCourtyard()
	return &Surface{
		courtyardMeshes: models,
		rotor:           models.wheel.Clone(),
		Camera:          math3d.NewIsoCamera(float32(30 * math.Pi / 180)),
		Renderer:        render.NewRenderer(),
		Picker:          input.NewPicker(WorldSize, CanalMinX, CanalMaxX, 0, WorldSize),
		Lib:             mesh.DefaultLibrary(),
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
	// Pointer events are relative to the element, unlike the paint bounds.
	ox, oy := s.viewportCenter(myui.Rect{W: s.lastBounds.W, H: s.lastBounds.H})
	hit := s.Picker.Pick(x, y, s.Camera, ox, oy, world.PickTargets())
	return world.HandlePick(hit)
}

// PlotAnchor returns the visible edge of a bed in the last drawn viewport.
func (s *Surface) PlotAnchor(plot Plot) myui.Point {
	ox, oy := s.viewportCenter(s.lastBounds)
	x, y, _ := s.Camera.Project(math3d.V3(plot.X+.85, .45, plot.Z), ox, oy)
	return myui.Point{X: x, Y: y}
}

func (s *Surface) syncCamera(bounds myui.Rect, world *World) {
	s.Camera.FitViewport(bounds.W, bounds.H, float32(world.Size))
	s.Camera.Target, s.Camera.Zoom = world.CamPreset.framing()
	if s.valley != nil && world.CamPreset == CameraOverview {
		s.Camera.Target = math3d.V3(6.5, 0, 6.5)
		// Fit the three banks in a wide window, retaining the original yard
		// as the central subject in narrow windows.
		s.Camera.Zoom = min(bounds.W/36.8, bounds.H/22.5) / s.Camera.TileScale
	}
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
	mood := render.MoodFor(world.TimeOfDay.String())
	p.Clip(bounds, 0, func() {
		s.drawScene(p, bounds, world, mood)

		// Keep line widths and text in logical units even on a cached frame.
		ox, oy := s.viewportCenter(bounds)
		world.Water.PaintRipples(p, s.Camera, ox, oy)
		s.paintSelectedPlotHighlight(p, world, ox, oy)
		if world.RainEnabled {
			s.paintRain(p, world, ox, oy)
		}
		s.paintFloatingTags(p, world, ox, oy, mood)
	})
}

func (s *Surface) drawScene(p *myui.Painter, bounds myui.Rect, world *World, mood render.Mood) {
	// MyGo may repeat a paint in the same frame while growing its path mask
	// atlas. A canvas recorded in the incomplete pass must be recorded again.
	now := p.Now()
	scale := canvasScale(bounds, p.Scale())
	fullKey := computeFullKey(myui.Rect{W: bounds.W * scale, H: bounds.H * scale}, world)
	fullKey.base.scale = scale
	fullKey.base.panX, fullKey.base.panY = s.Camera.PanX, s.Camera.PanY
	if s.fullValid && s.fullDrawn != now && fullKey == s.lastFullKey && s.fullCanvas != nil {
		p.Image(s.fullCanvas.Bitmap(), bounds, myui.FillBox)
		return
	}

	if s.baseDrawn == now || !s.baseValid || fullKey.base != s.lastBaseKey || s.baseCanvas == nil {
		s.drawBaseLayerToCanvas(p, fullKey.base, world, mood)
		s.baseDrawn = now
	}

	// A paused world gets a full texture on the second identical frame.
	// Animated worlds normally project directly into the window. During
	// oversized rebuilds, apply the same pixel limit to the moving faces.
	rebuilding := s.baseDrawn == now && p.Scale() > scale
	static := s.baseDrawn != now && s.lastFullKey.simTime == fullKey.simTime && s.lastFullKey.base == fullKey.base
	if rebuilding || static {
		cv := ensureCanvas(p, &s.fullCanvas, fullKey.base.w, fullKey.base.h)
		localBounds := myui.Rect{X: 0, Y: 0, W: float32(fullKey.base.w), H: float32(fullKey.base.h)}
		ox, oy := s.viewportCenter(localBounds)
		cv.Draw(p, func(cp *myui.Painter) {
			cp.Image(s.baseCanvas.Bitmap(), localBounds, myui.FillBox)
			s.pixelView(scale).drawDynamicLayers(cp, localBounds, world, ox, oy, mood)
		})
		s.lastFullKey = fullKey
		s.fullDrawn = now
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

	// The mill and water move independently of the fixed terraces.
	world.Water.Submit(s.Renderer, s.Camera, ox, oy, mood)

	s.submitSpray(world, ox, oy, mood)
	s.turnWheel(world.SimTime)
	s.Renderer.Submit(s.rotor, math3d.Transform{Pos: math3d.V3(8, 1.08, 2)}, render.LayerScene, s.Camera, ox, oy, mood)
	s.Renderer.Submit(s.waterworks, math3d.IdentityTransform(), render.LayerScene, s.Camera, ox, oy, mood)
	s.Renderer.Submit(s.Lib.ArchBridge, math3d.Transform{Pos: math3d.V3(8, 0, 8)}, render.LayerScene, s.Camera, ox, oy, mood)

	// Only crops that move in the wind need per-frame transforms.
	for _, pl := range world.Plots {
		if pl.sways() {
			tr := math3d.Transform{Pos: math3d.V3(pl.X, 0, pl.Z), Yaw: float32(math.Sin(float64(world.SimTime*1.8+float32(pl.Index)))) * .05}
			s.Renderer.Submit(s.Lib.Crop(string(pl.Stage), string(pl.Species)), tr, render.LayerScene, s.Camera, ox, oy, mood)
		}
	}
	s.submitForeground(world, ox, oy, mood)

	// Submit A*-patrolling Low-Poly chibi helpers (zero-alloc cached body + swung limbs)
	for i := range world.Helpers {
		h := world.Helpers[i]
		deck := bridgeHeight(h.X, h.Z)
		layer := render.LayerScene
		if deck > 0 {
			layer = render.LayerWalker
		}
		v := math3d.V3
		s.Renderer.SubmitQuadUp(v(h.X-.34, deck, h.Z), v(h.X, deck, h.Z+.32), v(h.X+.34, deck, h.Z), v(h.X, deck, h.Z-.32), math3d.HexRGB(0x171B26), .35, 0, layer, s.Camera, ox, oy, mood)
		bob := deck + float32(math.Abs(math.Sin(float64(h.Phase))))*0.05
		swing := float32(math.Sin(float64(h.Phase))) * 0.08
		parts := s.Lib.HelperParts(h.Colors.Coat, h.Colors.Accent, h.Colors.Hair, h.HasHat)
		baseTr := math3d.Transform{
			Pos:   math3d.V3(h.X, bob, h.Z),
			Scale: math3d.V3(1, 1, 1),
			Yaw:   h.Yaw,
		}
		s.Renderer.Submit(parts.Body, baseTr, layer, s.Camera, ox, oy, mood)
		if h.carryingParcel() {
			s.Renderer.Submit(parts.Parcel, baseTr, layer, s.Camera, ox, oy, mood)
		}
		s64, c64 := math.Sincos(float64(h.Yaw))
		sinY, cosY := float32(s64), float32(c64)
		posTr := baseTr
		posTr.Pos.X += swing * sinY
		posTr.Pos.Z += swing * cosY
		s.Renderer.Submit(parts.LimbPos, posTr, layer, s.Camera, ox, oy, mood)
		negTr := baseTr
		negTr.Pos.X -= swing * sinY
		negTr.Pos.Z -= swing * cosY
		s.Renderer.Submit(parts.LimbNeg, negTr, layer, s.Camera, ox, oy, mood)
	}

	// Depth-sort back-to-front and paint all Low-Poly faces
	s.Renderer.Flush(p)

	s.paintLanternGlow(p, world, ox, oy, mood)
}

func (p Plot) sways() bool { return p.Stage == StageGrowing || p.Stage == StageFlowering }

func (d Decoration) floating() bool { return d.Asset == "boat" || d.Asset == "p_boat" }

func (d Decoration) transform(y float32) math3d.Transform {
	return math3d.Transform{Pos: math3d.V3(d.X, y, d.Z), Yaw: d.Yaw, Scale: math3d.V3(d.Scale, d.Scale, d.Scale)}
}

// Sort quay lamps with the bridge, and low branches with any crops behind them.
func (d Decoration) inForeground(w *World) bool {
	if d.Asset == "willow" || d.Asset == "p_willow" {
		for _, pl := range w.Plots {
			if pl.X > d.X-2*d.Scale && pl.X < d.X+2*d.Scale && pl.Z > d.Z-3*d.Scale && pl.Z < d.Z {
				return true
			}
		}
	}
	return d.floating() || d.isLantern() && d.X > CanalMinX-1.6 && d.X < CanalMaxX+1.6
}

func (s *Surface) submitForeground(world *World, ox, oy float32, mood render.Mood) {
	for _, d := range world.Decorations {
		if !d.inForeground(world) {
			continue
		}
		y := float32(0)
		if d.floating() {
			y = world.Water.HeightAt(d.X, d.Z)
			// A tapered contact shadow travels with the hull, below the gunwale.
			at := d.transform(y)
			v := math3d.V3
			for _, dir := range []float32{-1, 1} {
				s.Renderer.SubmitQuadUp(at.Apply(v(-.54, 0, 0)), at.Apply(v(-.28, 0, dir*1.04)), at.Apply(v(.22, 0, dir*1.04)), at.Apply(v(.46, 0, 0)), math3d.HexRGB(0x162E45), .55, 0, render.LayerGlint, s.Camera, ox, oy, mood)
			}
		}
		s.Renderer.Submit(s.Lib.Decoration(d.Asset), d.transform(y), render.LayerScene, s.Camera, ox, oy, mood)
	}
}

func cartLamp() math3d.Vec3 { return math3d.V3(cartSite.x+1.146, 1.414, cartSite.z-.489) }

func (s *Surface) registerLights(world *World) {
	if cartSite.vacant(world) {
		s.Renderer.AddPointLight(render.PointLight{Pos: cartLamp(), Color: math3d.HexRGB(0xFF9B3E), Radius: 2.55, Strength: .64})
	}
	// Warm doorway & workshop lights
	s.Renderer.AddPointLight(render.PointLight{
		Pos: math3d.V3(3.1, 1.2, 3.8), Color: math3d.HexRGB(0xFFCA6E), Radius: 4.5, Strength: 0.6,
	})
	s.Renderer.AddPointLight(render.PointLight{
		Pos: math3d.V3(12.6, 1.2, 3.4), Color: math3d.HexRGB(0x70D8F0), Radius: 4.7, Strength: 0.64,
	})
	s.Renderer.AddPointLight(render.PointLight{
		Pos: math3d.V3(8.75, 1.3, 2.05), Color: math3d.HexRGB(0xFFCA88), Radius: 3.25, Strength: .62,
	})
	for _, d := range world.Decorations {
		if d.floating() {
			s.Renderer.AddPointLight(render.PointLight{Pos: d.transform(0).Apply(math3d.V3(-.205, .69, .83)), Color: math3d.HexRGB(0xFFB248), Radius: 1.48, Strength: .5})
		}
		if d.isLantern() {
			s.Renderer.AddPointLight(render.PointLight{
				Pos: math3d.V3(d.X, 1.1, d.Z), Color: math3d.HexRGB(0xFFB944), Radius: 3.2, Strength: 0.34,
			})
		}
	}
}

func (s *Surface) paintSelectedPlotHighlight(p *myui.Painter, world *World, ox, oy float32) {
	if world.SelectedPlot < 0 || world.SelectedPlot >= len(world.Plots) {
		return
	}
	pl := world.Plots[world.SelectedPlot]
	r := float32(0.98)
	y := float32(0.42)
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
