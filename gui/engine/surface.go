package engine

import (
	"image"
	"image/color"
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

	lastTick   time.Time
	lastBounds myui.Rect
	*courtyardMeshes
	valley      *valleyMeshes
	rotor       *mesh.Mesh
	cropWind    *mesh.CropWind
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
		cropWind:        new(mesh.CropWind),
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
	s.lastTick = time.Time{}
	s.baseCanvas = nil
	s.baseValid = false
	s.fullCanvas = nil
	s.fullValid = false
}

// Click performs isometric 3D picking at element-local (x, y) coordinates and triggers
// courtyard interaction (water ripple + koi dispersal, plot tending, building/helper focus).
func (s *Surface) Click(x, y float32, world *World) InteractionOutcome {
	if world == nil {
		return InteractionOutcome{Kind: InteractNone}
	}
	return world.HandlePick(s.HitAt(x, y, world))
}

// HitAt previews the exact click target, including moving leaves, without changing the scene.
func (s *Surface) HitAt(x, y float32, world *World) input.PickResult {
	if world == nil || s.lastBounds.W <= 0 || s.lastBounds.H <= 0 {
		return input.PickResult{}
	}
	s.syncCamera(s.lastBounds, world)
	// Pointer events are relative to the element, unlike the paint bounds.
	ox, oy := s.viewportCenter(myui.Rect{W: s.lastBounds.W, H: s.lastBounds.H})
	hit := s.Picker.Pick(x, y, s.Camera, ox, oy, world.PickTargets())
	if hit.Kind != input.TargetHelper {
		if plot := s.pickCrop(world, hit.WorldX, hit.WorldZ); plot != nil {
			hit.Kind, hit.Index, hit.ID, hit.Label = input.TargetPlot, plot.Index, plot.IssueID, plot.Title
		}
	}
	return hit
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

// DrawLive advances a retained farm at most once per frame. Repaints
// for pointer motion or a path atlas retry share the same simulation time.
func (s *Surface) DrawLive(p *myui.Painter, bounds myui.Rect, w *World, animate bool) {
	if animate {
		s.advance(w, p.Now())
		if w.HasActiveMotion() {
			p.AnimationFrameRate(30)
		} else {
			p.AnimationFrameRate(6)
		}
	} else {
		s.lastTick = time.Time{}
	}
	s.Draw(p, bounds, w)
}

func (s *Surface) advance(w *World, now time.Time) {
	last := s.lastTick
	s.lastTick = now
	if last.IsZero() {
		return
	}
	// Accept the full ambient 6 Hz interval, but don't replay a hidden
	// window's backlog. Bound integration steps independently of refresh.
	dt := min(now.Sub(last), 200*time.Millisecond)
	for dt > 0 {
		step := min(dt, time.Second/30)
		w.Update(float32(step.Seconds()))
		dt -= step
	}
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
	if world.RainEnabled {
		mood.SunStrength *= .5
		mood.SkyAmbient = mood.SkyAmbient.Mix(mood.SkyTop, .28)
		mood.Haze = .12
		mood.WaterCrest = mood.WaterCrest.Mix(mood.SkyTop, .38)
	}
	p.Clip(bounds, 0, func() {
		s.drawScene(p, bounds, world, mood)

		// Keep line widths and text in logical units even on a cached frame.
		ox, oy := s.viewportCenter(bounds)
		s.paintSelectedPlotHighlight(p, world, ox, oy)
		if world.RainEnabled {
			s.paintRain(p, bounds, world.SimTime)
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

	if s.baseDrawn.Equal(now) || !s.baseValid || fullKey.base != s.lastBaseKey || s.baseCanvas == nil {
		s.drawBaseLayerToCanvas(p, fullKey.base, world, mood)
		s.baseDrawn = now
	}

	// A paused world gets a full texture on the second identical frame.
	// Animated worlds normally project directly into the window. During
	// oversized rebuilds, apply the same pixel limit to the moving faces.
	rebuilding := s.baseDrawn.Equal(now) && p.Scale() > scale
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
	s.Renderer.Flush(p)
	s.paintCaustics(p, world.Water, ox, oy, mood)
	s.Renderer.Reset()
	s.Renderer.SetViewport(bounds)
	s.registerLights(world)

	s.submitSpray(world, ox, oy, mood)
	s.turnWheel(world.SimTime)
	s.Renderer.Submit(s.rotor, math3d.Transform{Pos: math3d.V3(8, 1.08, 2)}, render.LayerScene, s.Camera, ox, oy, mood)
	s.Renderer.Submit(s.waterworks, math3d.IdentityTransform(), render.LayerScene, s.Camera, ox, oy, mood)
	bridge := math3d.Transform{Pos: math3d.V3(8, 0, 8)}
	s.Renderer.Submit(s.Lib.ArchBridge, bridge, render.LayerBridge, s.Camera, ox, oy, mood)
	s.Renderer.Submit(s.Lib.BridgeRails, bridge, render.LayerScene, s.Camera, ox, oy, mood)

	// Keep the chassis and neutral soil in the terrain texture. A live
	// issue can change its entire crop without rebuilding the riverbanks.
	for _, pl := range world.Plots {
		if pl.Stage == StageEmpty || pl.Stage == StageLocked {
			continue
		}
		tr := math3d.Transform{Pos: math3d.V3(pl.X, 0, pl.Z)}
		switch pl.Stage {
		case StageWaiting:
			s.Renderer.Submit(s.Lib.PlotSoilDry, tr, render.LayerScene, s.Camera, ox, oy, mood)
		case StageBroken:
			s.Renderer.Submit(s.Lib.PlotSoilBroken, tr, render.LayerScene, s.Camera, ox, oy, mood)
		}
		crop := s.Lib.Crop(string(pl.Stage), string(pl.Species))
		if pl.sways() {
			if pl.Species == SpeciesGo || pl.Species == "" {
				s.Renderer.Submit(s.Lib.BeanTrellis, tr, render.LayerScene, s.Camera, ox, oy, mood)
			}
			crop = s.cropWind.Bend(crop, world.SimTime, pl.X, pl.Z)
		}
		s.Renderer.Submit(crop, tr, render.LayerScene, s.Camera, ox, oy, mood)
	}
	s.submitRackLights(world, ox, oy, mood)
	s.submitForeground(world, ox, oy, mood)

	s.submitHelpers(world, ox, oy, mood)
	if s.valley != nil && !world.RainEnabled && mood.NightGlow < .7 {
		s.submitSwallows(world.SimTime, ox, oy, mood)
	}

	// Depth-sort back-to-front and paint all Low-Poly faces
	s.Renderer.Flush(p)

	s.paintLanternGlow(p, world, ox, oy, mood)
	if mood.NightGlow > .7 {
		s.paintEvening(p, world, ox, oy, mood)
	}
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
		anchor := math3d.V3(tag.X, tag.Y, tag.Z)
		if tag.helperID != "" {
			h := world.findHelper(tag.helperID)
			if h == nil {
				continue
			}
			tag.Text = h.label()
			anchor = math3d.V3(h.X, 1.48+bridgeHeight(h.X, h.Z), h.Z)
			s.paintRoute(p, h, ox, oy, tag.Age, tag.MaxAge)
		}
		if tag.stage != "" {
			s.paintPetals(p, tag, ox, oy)
		}
		if tag.Text == "" {
			continue
		}
		sx, sy, _ := s.Camera.Project(anchor, ox, oy)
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

const (
	maxCanvasSide   = 4096
	maxCanvasPixels = 3840 * 2160
)

type surfaceBaseKey struct {
	w, h       int
	scale      float32
	panX, panY float32
	timeDay    TimeOfDay
	rain       bool
	preset     CameraPreset
	size       int
	props      uint64
	beds       uint64
}

type surfaceFullKey struct {
	base        surfaceBaseKey
	simTime     float32
	plotCount   int
	helperCount int
	decCount    int
	ripples     uint64

	helperDigest uint64
	cropDigest   uint64
}

func fnvMix(h, v uint64) uint64 {
	h ^= v
	h *= 1099511628211
	return h
}

func mixString(h uint64, s string) uint64 {
	h = fnvMix(h, uint64(len(s)))
	for i := 0; i < len(s); i++ {
		h = fnvMix(h, uint64(s[i]))
	}
	return h
}

func computeFullKey(bounds myui.Rect, world *World) surfaceFullKey {
	// Enforce the texture budget after rounding fractional device pixels.
	w := min(maxCanvasSide, max(1, int(bounds.W+0.5)))
	h := min(maxCanvasSide, maxCanvasPixels/w, max(1, int(bounds.H+0.5)))
	base := surfaceBaseKey{
		w:       w,
		h:       h,
		timeDay: world.TimeOfDay,
		rain:    world.RainEnabled,
		preset:  world.CamPreset,
		size:    world.Size,
	}
	var pd uint64 = 14695981039346656037
	crops := pd
	for i := range world.Plots {
		pl := &world.Plots[i]
		pd = fnvMix(pd, uint64(math.Float32bits(pl.X))<<32|uint64(math.Float32bits(pl.Z)))
		crops = mixString(mixString(crops, string(pl.Stage)), string(pl.Species))
		if pl.IssueID != "" {
			crops = fnvMix(crops, 1)
		}
	}
	base.beds = pd
	var hd uint64 = 14695981039346656037
	for i := range world.Helpers {
		hp := &world.Helpers[i]
		hd = fnvMix(hd, uint64(math.Float32bits(hp.X)))
		hd = fnvMix(hd, uint64(math.Float32bits(hp.Z)))
		hd = fnvMix(hd, uint64(math.Float32bits(hp.Phase)))
		hd = fnvMix(hd, uint64(math.Float32bits(hp.Yaw)))
		hd = fnvMix(hd, uint64(math.Float32bits(hp.Stride)))
		hd = mixString(hd, hp.ID)
		hd = mixString(hd, string(hp.State))
		hd = mixString(hd, string(hp.poseState(world)))
		hd = fnvMix(hd, uint64(math.Float32bits(hp.WaitTimer))<<32|uint64(uint32(hp.HomePlot)))
		for _, color := range [...]math3d.ColorRGB{hp.Colors.Coat, hp.Colors.Hair, hp.Colors.Accent} {
			hd = fnvMix(hd, uint64(math.Float32bits(color.R))<<32|uint64(math.Float32bits(color.G)))
			hd = fnvMix(hd, uint64(math.Float32bits(color.B)))
		}
		if hp.HasHat {
			hd = fnvMix(hd, 2)
		}
		if hp.carryingParcel() {
			hd = fnvMix(hd, 1)
		}
	}
	var dd uint64 = 14695981039346656037
	for i := range world.Decorations {
		d := &world.Decorations[i]
		dd = fnvMix(dd, uint64(math.Float32bits(d.X)))
		dd = fnvMix(dd, uint64(math.Float32bits(d.Z)))
		dd = fnvMix(dd, uint64(math.Float32bits(d.Scale))<<32|uint64(math.Float32bits(d.Yaw)))
		dd = mixString(dd, d.Asset)
	}
	base.props = dd
	var ripples uint64
	if world.Water != nil {
		for _, r := range world.Water.Ripples {
			ripples = fnvMix(ripples, uint64(math.Float32bits(r.X))<<32|uint64(math.Float32bits(r.Z)))
			ripples = fnvMix(ripples, uint64(math.Float32bits(r.Age)))
		}
	}
	return surfaceFullKey{
		base:        base,
		simTime:     world.SimTime,
		plotCount:   len(world.Plots),
		helperCount: len(world.Helpers),
		decCount:    len(world.Decorations),
		ripples:     ripples,

		helperDigest: hd,
		cropDigest:   crops,
	}
}

// Keep each RGBA texture within 4K and bound the work sent to MyGo's
// shared 4096² path atlas. A Canvas painter always works in pixels, even
// when the window painter uses Retina points.
func canvasScale(bounds myui.Rect, deviceScale float32) float32 {
	scale := min(deviceScale, 2, maxCanvasSide/max(bounds.W, bounds.H))
	if pixels := bounds.W * bounds.H; pixels*scale*scale > maxCanvasPixels {
		scale = float32(math.Sqrt(maxCanvasPixels / float64(pixels)))
	}
	return scale
}

// Project faces into actual canvas pixels before MyGo rasterizes path masks.
// The window camera and pointer coordinates always stay in logical units.
func (s *Surface) pixelView(scale float32) *Surface {
	view, cam := *s, *s.Camera
	cam.TileScale *= scale
	cam.PanX *= scale
	cam.PanY *= scale
	view.Camera = &cam
	return &view
}

func ensureCanvas(p *myui.Painter, slot **myui.Canvas, w, h int) *myui.Canvas {
	if *slot != nil {
		cw, ch := (*slot).Size()
		if cw == w && ch == h {
			return *slot
		}
		// When the path atlas fills, MyGo retains a CPU layer for as long
		// as its canvas scene still references it. Clear the old scene on
		// resize so the next draw can reuse that memory.
		(*slot).Draw(p, func(*myui.Painter) {})
	}
	cv := myui.NewCanvas(w, h)
	*slot = cv
	return cv
}

func (s *Surface) drawBaseLayerToCanvas(p *myui.Painter, key surfaceBaseKey, world *World, mood render.Mood) {
	cv := ensureCanvas(p, &s.baseCanvas, key.w, key.h)
	localBounds := myui.Rect{X: 0, Y: 0, W: float32(key.w), H: float32(key.h)}
	ox, oy := s.viewportCenter(localBounds)
	cv.Draw(p, func(cp *myui.Painter) {
		s := s.pixelView(key.scale)
		if s.valley == nil {
			render.PaintBackdrop(cp, localBounds, mood)
		} else {
			s.paintEstuary(cp, localBounds, ox, oy, mood)
		}
		s.Renderer.Reset()
		s.Renderer.SetViewport(localBounds)
		if s.valley == nil {
			s.Renderer.Submit(s.islandBase, math3d.IdentityTransform(), render.LayerPlinth, s.Camera, ox, oy, mood)
		} else {
			s.submitRiverbanks(ox, oy, mood)
		}
		s.submitCourtyardGround(world, ox, oy, mood)
		s.registerLights(world)
		s.Renderer.Submit(s.meadow, math3d.IdentityTransform(), render.LayerScene, s.Camera, ox, oy, mood)
		s.Renderer.Submit(s.paving, math3d.IdentityTransform(), render.LayerScene, s.Camera, ox, oy, mood)
		s.Renderer.Flush(cp)
		s.paintLightPools(cp, world, ox, oy, mood)
		// Shadows are deliberately soft. Record their masks at logical size
		// on dense displays, reserving the full texture for mesh detail.
		shadowScale := max(1, key.scale)
		shadowView := s.pixelView(1 / shadowScale)
		shadowTransform := myui.Matrix{A: shadowScale, D: shadowScale}
		cp.Transform(shadowTransform, func() {
			shadowView.paintShadows(cp, world, ox/shadowScale, oy/shadowScale)
		})
		s.Renderer.Reset()
		s.Renderer.SetViewport(localBounds)
		s.registerLights(world)
		for _, pl := range world.Plots {
			tr := math3d.Transform{
				Pos:   math3d.V3(pl.X, 0, pl.Z),
				Scale: math3d.V3(1, 1, 1),
			}
			s.Renderer.Submit(s.Lib.PlotServerBase, tr, render.LayerScene, s.Camera, ox, oy, mood)

			s.Renderer.Submit(s.Lib.PlotSoilHealthy, tr, render.LayerScene, s.Camera, ox, oy, mood)
		}
		var outline myui.Path
		shadow := func(m *mesh.Mesh, tr math3d.Transform) {
			cp.Transform(shadowTransform, func() {
				shadowView.castShadow(cp, &outline, m, tr, ox/shadowScale, oy/shadowScale, mood)
			})
		}
		place := func(m *mesh.Mesh, tr math3d.Transform) {
			shadow(m, tr)
			s.Renderer.Submit(m, tr, render.LayerScene, s.Camera, ox, oy, mood)
		}
		for _, d := range world.Decorations {
			if d.floating() {
				continue
			}
			m, tr := s.Lib.Decoration(d.Asset), d.transform(0)
			if d.inForeground(world) {
				shadow(m, tr)
			} else {
				place(m, tr)
			}
		}
		if wellSite.vacant(world) {
			place(s.Lib.Well, math3d.Transform{Pos: math3d.V3(wellSite.x, 0, wellSite.z)})
		}
		if cartSite.vacant(world) {
			place(s.Lib.ProduceCart, math3d.Transform{Pos: math3d.V3(cartSite.x, 0, cartSite.z)})
		}
		s.Renderer.Submit(s.fixtures, math3d.IdentityTransform(), render.LayerScene, s.Camera, ox, oy, mood)
		place(s.gardenWall, math3d.Transform{Pos: math3d.V3(.85, 0, 8.5), Yaw: math.Pi / 2})
		for _, b := range world.Buildings {
			m := s.Lib.StudyBuilding
			switch b.Kind {
			case "study":
			case "workshop":
				m = s.Lib.WorkshopBuilding
			default:
				continue
			}
			place(m, math3d.Transform{Pos: math3d.V3(b.X, 0, b.Z)})
		}
		s.Renderer.Flush(cp)
	})
	s.lastBaseKey = key
	s.baseValid = true
}

// HasActiveMotion reports whether the courtyard has active agents, ripples, tags, or rain
// that warrant full 30 FPS animation; idle courtyards can safely tick at a gentle ambient rate.
func (w *World) HasActiveMotion() bool {
	if w == nil {
		return false
	}
	if w.RainEnabled || len(w.Tags) > 0 {
		return true
	}
	if w.Water != nil && len(w.Water.Ripples) > 0 {
		return true
	}
	for i := range w.Helpers {
		st := w.Helpers[i].State
		if st != HelperStateIdle || len(w.Helpers[i].Path) > 0 {
			return true
		}
	}
	return false
}

const groundTexels = 64 // per world unit

// Combine broad weather stains with finer flecks. One translucent 256²
// material gives slate and grass a grain without subdividing either mesh.
var groundGrain = sync.OnceValue(func() *myui.Bitmap {
	const side = 4 * groundTexels
	var field [side + 1][side + 1]int8
	var seed uint32 = 34571
	for y := range field {
		for x := range field[y] {
			seed = seed*1664525 + 1013904223
			field[y][x] = int8(int(seed>>24) - 128)
		}
	}
	// Interpolate the broader bands so there is no grid behind the chips.
	noise := func(x, y, step int) int {
		i, j := x%step, y%step
		a, b := field[y-j][:], field[y-j+step][:]
		u := int(a[x-i])*(step-i) + int(a[x-i+step])*i
		v := int(b[x-i])*(step-i) + int(b[x-i+step])*i
		return (u*(step-j) + v*j) / (step * step)
	}
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	for y := range side {
		for x := range side {
			tone := (noise(x, y, 32)*25 + noise(x, y, 8)*22 + noise(x, y, 2)*16 + int(field[y][x])*26) / 128
			if tone > 0 {
				img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 244, B: 189, A: uint8(tone)})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: 48, G: 62, B: 40, A: uint8(-tone)})
			}
		}
	}
	return myui.NewBitmap(img)
})

// Map a flat material to the same X/Z axes as the paving. Keep local
// coordinates in texels so the painter snaps only the source pixels.
func (s *Surface) groundTransform(ox, oy float32) myui.Matrix {
	x, y, _ := s.Camera.Project(math3d.Vec3{}, ox, oy)
	k := s.Camera.TileScale * s.Camera.Zoom / groundTexels
	c, d := k*s.Camera.CosP, k*s.Camera.SinP
	return myui.Matrix{A: c, B: d, C: -c, D: d, X: x, Y: y}
}

func (s *Surface) paintGroundDetail(p *myui.Painter, w *World, ox, oy float32) {
	mood := render.MoodFor(w.TimeOfDay.String())
	p.Transform(s.groundTransform(ox, oy), func() {
		// The fine grain is subpixel at overview scale. Clip each strip
		// to its bank, leaving the animated canal clear.
		if s.Camera.TileScale*s.Camera.Zoom >= groundTexels*.75 {
			grain := groundGrain()
			tint := style.RGBA(255, 255, 255, 1-.43*mood.NightGlow)
			for z := 0; z < WorldSize; z += 4 {
				for x := 0; x < WorldSize; x += 4 {
					left, right := x, x+4
					if x < CanalMinX {
						right = min(right, CanalMinX)
					} else {
						left = max(left, CanalMaxX)
					}
					dst := myui.Rect{X: float32(left * groundTexels), Y: float32(z * groundTexels), W: float32((right - left) * groundTexels), H: 4 * groundTexels}
					p.ImageRegion(grain, myui.Rect{W: dst.W, H: dst.H}, dst, myui.ImageOptions{Tint: tint, FlipX: x%8 != 0, FlipY: z%8 != 0})
				}
			}
		}
		// Near-contact occlusion and the wider penumbra can use plain
		// rounded quads in this space instead of two path masks per rack.
		ray := mood.SunDir.Mul(-.18 / mood.SunDir.Y)
		for _, pl := range w.Plots {
			fill := func(dx, dz, half, alpha float32) {
				p.Fill(myui.Rect{
					X: (pl.X + dx - half) * groundTexels, Y: (pl.Z + dz - half) * groundTexels,
					W: 2 * half * groundTexels, H: 2 * half * groundTexels,
				}, style.RGBA(24, 29, 44, alpha), (half-.84)*groundTexels)
			}
			fill(ray.X, ray.Z, 1.08, .14)
			fill(ray.X*.56, ray.Z*.56, 1.01, .21)
			fill(0, 0, .947, .41)
		}
		for _, c := range meadowSites {
			p.Fill(myui.Rect{
				X: (c[0] - .33 + ray.X*.55) * groundTexels, Y: (c[1] - .145 + ray.Z*.55) * groundTexels,
				W: .66 * groundTexels, H: .29 * groundTexels,
			}, style.RGBA(36, 61, 15, .21), .145*groundTexels)
		}
	})
}

// Low-frequency color changes give each bank its own slopes of light.
// Keep the fine stone joints on the paths and the grass uninterrupted.
func (s *Surface) submitCourtyardGround(world *World, ox, oy float32, mood render.Mood) {
	rgb, v := math3d.HexRGB, math3d.V3
	for tx := range world.Size {
		if tx >= CanalMinX && tx < CanalMaxX {
			continue
		}
		for tz := range world.Size {
			x, z := float32(tx), float32(tz)
			t := float32(math.Sin(float64(.76*x+.46*z))*.18 + math.Cos(float64(.58*z-.32*x))*.19 + .43)
			c := rgb(0x85A844).Mix(rgb(0xABBC46), t)
			switch {
			case tx == CanalMinX-1 || tx == CanalMaxX:
				c = rgb(0x738159)
			case tz <= 4 && ((tx > 0 && tx < 6) || (tx >= 10 && tx < 15)):
				c = rgb(0x827B68)
			}
			s.Renderer.SubmitQuadUp(v(x, 0, z), v(x, 0, z+1), v(x+1, 0, z+1), v(x+1, 0, z), c, 1, 0, render.LayerGround, s.Camera, ox, oy, mood)
		}
	}
}

// Cut corners and a narrow bevel along the upper face catch the light
// without relying on outlines. The same profile is used for smaller pavers.
func flagstone(m *mesh.Mesh, x, z, rx, rz, y, chamfer, yaw float32, c math3d.ColorRGB) {
	v := math3d.V3
	sn, cs := math.Sincos(float64(yaw))
	point := func(px, pz, h float32) math3d.Vec3 {
		return v(x+px*float32(cs)+pz*float32(sn), h, z+pz*float32(cs)-px*float32(sn))
	}
	r := chamfer
	edge := [...]math3d.Vec3{point(-rx+r, -rz, y), point(-rx, -rz+r, y), point(-rx, rz-r, y), point(-rx+r, rz, y), point(rx-r, rz, y), point(rx, rz-r, y), point(rx, -rz+r, y), point(rx-r, -rz, y)}
	m.AddQuad(edge[0], edge[3], edge[4], edge[7], c)
	m.AddQuad(edge[0], edge[1], edge[2], edge[3], c)
	m.AddQuad(edge[7], edge[4], edge[5], edge[6], c)
	for i, a := range edge {
		b := edge[(i+1)%len(edge)]
		outer := func(p math3d.Vec3) math3d.Vec3 { return v(x+(p.X-x)*1.037, y*.69, z+(p.Z-z)*1.037) }
		u, w := outer(a), outer(b)
		m.AddQuad(a, u, w, b, c.Mul(1.07))
		m.AddQuad(u, v(u.X, -.008, u.Z), v(w.X, -.008, w.Z), w, c.Mul(.76))
	}
}

// The forward edges of each paving stone slope into the mortar.
// Two narrow facets catch different amounts of the side light.
func slate(m *mesh.Mesh, x0, z0, x1, z1, h float32, tone math3d.ColorRGB) {
	v := math3d.V3
	const lip = .025
	a, b := v(x0, h, z0), v(x0, h, z1-lip)
	c, d := v(x1-lip, h, z1-lip), v(x1-lip, h, z0)
	e, f, g := v(x0, h-.022, z1), v(x1, h-.022, z1), v(x1, h-.022, z0)
	m.AddQuad(a, b, c, d, tone)
	m.AddQuad(b, e, f, c, tone.Mul(1.2))
	m.AddQuad(c, f, g, d, tone.Mul(1.08))
	if h < .05 {
		shadow := tone.Mul(.70)
		m.AddQuad(e, v(e.X, 0, e.Z), v(f.X, 0, f.Z), f, shadow)
		m.AddQuad(f, v(f.X, 0, f.Z), v(g.X, 0, g.Z), g, shadow)
	}
}

func addSedge(m *mesh.Mesh, x, z, y float32) {
	v := math3d.V3
	root := v(x, y, z)
	moss := math3d.HexRGB(0x83A337)
	m.AddQuad(root.Add(v(-.012, 0, -.13)), root.Add(v(-.02, 0, .1)), root.Add(v(.016, 0, .16)), root.Add(v(.011, 0, -.09)), moss)
	for i := range 4 {
		yaw := float32(i)*2.4 + x
		w := v(.02, 0, 0).RotateY(yaw)
		tip := root.Add(v(0, .045+.022*float32(i), .095).RotateY(yaw))
		m.AddTriEx(root.Add(w), root.Sub(w), tip, moss.Mul(1+.13*float32(i)), 1, .4, true)
	}
}

func buildPaving() *mesh.Mesh {
	m := mesh.New("quay")
	rgb := math3d.HexRGB
	for _, x := range []float32{6.78, 9.22} {
		for i := range WorldSize {
			z := float32(i)
			color := rgb(0xC0BCAC).Mul(1 - .034*float32(i%3))
			mesh.AddBox(m, x-.218, -.18, z+.01, x+.218, .066, z+.99, color, color.Mul(.76))
			slate(m, x-.215, z+.012, x+.215, z+.988, .09, color.Mul(1.07))
			inner := x - .48
			if x > 8 {
				inner = x + .48
			}
			for j := range 2 {
				fz := z + .5*float32(j)
				tone := rgb(0xA09B91).Mul(.91 + .035*float32((i+j)%4))
				slate(m, inner-.229, fz+.012, inner+.229, fz+.49, .029, tone)
			}
		}
	}
	// Broken joints in the slate terraces under the study and workshop.
	for _, left := range []float32{1, 10} {
		rows := 8
		if left == 10 {
			rows = 19
		}
		for j := range rows {
			z := .5 + .61*float32(j)
			for k := range 6 {
				x := float32(k) - float32(j%2)*.5
				a, b := max(0, x), min(x+1, float32(5))
				if a >= b {
					continue
				}
				// Skip slabs completely covered by the building plinths.
				if j >= 2 && j < 5 && a >= 1.1 && b <= 3.8 {
					continue
				}
				t := float32((j*7+k*3+j*k)%11) / 10
				c := rgb(0xA09C96).Mix(rgb(0xC8B9A5), t)
				if j >= 8 && (b > 4 || j > 16) {
					c = c.Mix(rgb(0x9AAC61), .18+.3*t)
				}
				slate(m, left+a+.01, z+.01, left+b-.01, z+.60, .036, c)
				if (j*11+k*7)%5 == 2 {
					addSedge(m, left+a, z, .044)
				}
				if j >= 8 && (b == 5 || j == rows-1) {
					addSedge(m, left+b, z+.45, .038)
				}
			}
		}
	}
	for i, c := range [...][2]float32{
		{3.13, 4.67}, {3.08, 5.32}, {3.24, 6.02}, {3.41, 6.73}, {3.54, 7.48},
		{2.7, 7.53}, {1.88, 7.6}, {4.38, 7.58}, {5.21, 7.76}, {5.99, 7.94},
		{9.88, 8.01}, {9.86, 7.28}, {9.86, 6.57}, {9.85, 5.87}, {9.85, 5.17},
		{3.67, 8.41}, {3.54, 9.25}, {3.48, 10.07}, {3.67, 10.86}, {4.27, 11.47}, {5.07, 11.79}, {5.79, 12.32},
	} {
		small := i >= 15
		rx, rz := float32(.362), float32(.303)
		if small {
			rx, rz = .302, .264
		}
		tone := rgb(0xBFB4A2).Mul(1 - .044*float32((i*13)%5))
		flagstone(m, c[0], c[1], rx, rz, .055+.009*float32(i%3), .06+.024*float32(i%4), .052*float32((i*7)%5-2), tone)
		if i%3 == 2 {
			addSedge(m, c[0]-.21, c[1]+rz, .032)
		}
		if small || i < 5 {
			side := float32(1 - 2*(i%2))
			flagstone(m, c[0]+side*(rx+.126), c[1]+.11, .092, .14, .037, .044, .26*side, tone.Mul(.86))
		}
	}
	return m
}

// The two visible sides are masonry above a recessed metal service tray.
// All dimensions are in world units, including the open end of the canal.
func buildIslandPlinth() *mesh.Mesh {
	m := mesh.New("island_plinth")
	v, rgb := math3d.V3, math3d.HexRGB
	for side := range 2 {
		pt := func(t, y, depth float32) math3d.Vec3 {
			if side == 0 {
				return v(t, y, WorldSize+depth)
			}
			return v(WorldSize+depth, y, WorldSize-t)
		}
		panel := func(x0, x1, y0, y1, depth float32, c math3d.ColorRGB, light float32) {
			m.AddQuadEx(pt(x0, y0, depth), pt(x1, y0, depth), pt(x1, y1, depth), pt(x0, y1, depth), c, 1, light, false)
		}
		for i := range WorldSize {
			a := float32(i)
			shade := 1 - .035*float32((i*3+side)%4)
			panel(a, a+1, -1.05, -.59, 0, rgb(0x384051).Mul(shade), 0)
			panel(a, a+1, -1.05, -.958, .006, rgb(0x242C3B), 0)
			panel(a, a+1, -.733, -.596, .01, rgb(0x242C37), 0)
			if i%4 == 1 {
				for j := range 3 {
					x := a + .29 + .155*float32(j)
					panel(x, x+.095, -.865, -.795, .02, rgb(0x5CCBE2), .82)
				}
			}
			if side == 0 && i >= CanalMinX && i < CanalMaxX {
				panel(a, a+1, -.64, 0, .02, rgb(0x187083), .14)
				for j := range 4 {
					x := a + float32(j)*.25
					panel(x, x+.25, -.546, -.03, .026, rgb(0x308E98).Mul(.85+.06*float32((i+j)%4)), .14)
				}
				continue
			}
			// Split stones where their face meets a recessed mortar joint.
			for j := range 2 {
				x := a + float32(j)*.5
				h := .026 * float32((i*5+j*7+side)%4)
				panel(x, x+.5, -.614, -.34+h, 0, rgb(0x777F84).Mul(shade+.05*float32(j)), 0)
				panel(x, x+.5, -.343+h, -.117, 0, rgb(0x929697).Mul(shade-.058*float32(j)), 0)
			}
			if (side == 0 && (i == 6 || i == 9)) || (side == 1 && i > 10 && i < 15) {
				panel(a, a+1, -.14, 0, .012, rgb(0xADAE9E), 0)
			} else {
				panel(a, a+1, -.154, 0, .012, rgb(0x719443), 0)
				panel(a, a+1, -.054, 0, .018, rgb(0xADC958), 0)
				for j := range 3 {
					x := a + .12 + .31*float32(j)
					h := .021 * float32((i*19+j*7+side*2)%6)
					panel(x, x+.16, -.14-h, -.09, .016, rgb(0x779944), 0)
				}
			}
		}
	}
	return m
}

// The rain field is sampled directly from the simulation clock. Set the
// same clock twice and even the streaks over the two outer districts match.
func (s *Surface) paintRain(p *myui.Painter, bounds myui.Rect, t float32) {
	for i := range 188 {
		depth := float32(i%5) * .25
		period := 1.15 - .5*depth
		f := float64(t/period) + float64(i)*.618034
		fall := float32(f - math.Floor(f))
		x := bounds.X + bounds.W*(float32((i*79)%191)/191+.12*(.5-fall))
		y := bounds.Y + (bounds.H+26)*fall
		l := 7 + 15*depth
		p.Line(x, y, x-l*.19, y+l, .65+.55*depth, style.RGBA(211, 238, 254, .27+.38*depth))
	}
}

// A pair of swallows banks above the front quay. The long forked tail
// follows the tangent while the primaries flex behind the leading edge.
func (s *Surface) submitSwallows(t float32, ox, oy float32, mood render.Mood) {
	v, rgb := math3d.V3, math3d.HexRGB
	for i := range 2 {
		a := float64(t)*.46 + float64(i)*.26
		sn, cs := math.Sincos(a)
		x, z := float32(9+6*sn), float32(18.25+1.06*cs+.63*float64(i))
		h := float32(1.41 + .83*math.Sin(a*2+.2) + .4*float64(i))
		// A horizontal shadow keeps the birds connected to the water.
		shadow := v(x, riverLevel, z).Sub(mood.SunDir.Mul(h / mood.SunDir.Y))
		if shadow.Z > 17.48 {
			s.Renderer.SubmitQuadUp(shadow.Add(v(-.35, 0, 0)), shadow.Add(v(0, 0, .15)), shadow.Add(v(.35, 0, 0)), shadow.Add(v(0, 0, -.15)), rgb(0x123449), .24, 0, render.LayerWater, s.Camera, ox, oy, mood)
		}
		tr := math3d.Transform{Pos: v(x, h, z), Yaw: float32(math.Atan2(6*cs, -1.06*sn))}
		flap := float32(math.Sin(41*a) * max(0, math.Cos(3*a)))
		var faces [12]mesh.Face
		bird := mesh.Mesh{Faces: faces[:0], Bounds: math3d.EmptyAABB()}
		mesh.AddOctahedron(&bird, 0, 0, 0, .085, .083, .256, rgb(0x263451))
		for _, side := range [...]float32{-1, 1} {
			wing := v(side*.28, .112+flap*.13, .14)
			tip := v(side*(.57-.09*flap*flap), .12+flap*.34-.14*side*float32(sn), -.13)
			bird.AddQuadEx(v(0, 0, .13), wing, tip, v(side*.139, .02, -.06), rgb(0x26334e), 1, .24, true)
			bird.AddTriEx(v(0, 0, -.12), v(side*.156, .058, -.427), v(side*.079, 0, -.07), rgb(0x14223b), 1, .22, true)
		}
		s.Renderer.Submit(&bird, tr, render.LayerOverlay, s.Camera, ox, oy, mood)
	}
}

func (s *Surface) paintEvening(p *myui.Painter, world *World, ox, oy float32, mood render.Mood) {
	scale := s.Camera.TileScale * s.Camera.Zoom
	if s.valley != nil {
		// Broken trails begin beyond the edge of the dock, below the lamps.
		for _, tr := range moorings {
			bow := tr.Apply(math3d.V3(-.205, .69, .83))
			x, y, _ := s.Camera.Project(bow, ox, oy)
			y += scale * (bow.Y - riverLevel + .26)
			for j := range 12 {
				phase := float64(world.SimTime)*2.8 + float64(j)*2.11 + float64(bow.X)
				w := scale * float32(.26+.15*math.Sin(phase))
				dx := scale * float32(.14*math.Cos(phase*.5))
				alpha := mood.NightGlow * (.88 - .069*float32(j))
				p.Fill(myui.Rect{X: x + dx - w*.5, Y: y + scale*.092*float32(j), W: w, H: .043 * scale}, style.RGBA(255, 192, 76, alpha), 0)
			}
		}
	}
	if world.RainEnabled {
		return
	}
	for i := range 26 {
		a := float64(i) * 2.4
		t := float64(world.SimTime)
		center := math3d.V3(4.4, .83, 12.98)
		if i%2 == 1 {
			center = math3d.V3(11.9, .83, 12.26)
		}
		pt := center.Add(math3d.V3(float32(2.13*math.Sin(a+.45*t)), float32(.58*math.Sin(7*a+1.38*t)), float32(2.22*math.Cos(2.21*a+.67*t))))
		x, y, _ := s.Camera.Project(pt, ox, oy)
		r := scale * .044 * math3d.Clamp01(float32(.48+.72*math.Sin(5*a+2.6*t)))
		if r < .29 {
			continue
		}
		for j, alpha := range [...]float32{.09, .21, 1} {
			d := r * float32(5-2*j)
			p.Fill(myui.Rect{X: x - d, Y: y - d, W: 2 * d, H: 2 * d}, style.RGBA(255, 246, 121, alpha), d)
		}
	}
}
