package engine

import (
	"math"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/mesh"
	"vibevalley.dev/vibevalley/gui/engine/render"
)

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
		if !pl.sways() {
			pd = mixString(mixString(pd, string(pl.Stage)), string(pl.Species))
		}
		crops = mixString(mixString(crops, string(pl.Stage)), string(pl.Species))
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

			soil := s.Lib.PlotSoilHealthy
			switch pl.Stage {
			case StageWaiting:
				soil = s.Lib.PlotSoilDry
			case StageBroken:
				soil = s.Lib.PlotSoilBroken
			}
			s.Renderer.Submit(soil, tr, render.LayerScene, s.Camera, ox, oy, mood)
			if !pl.sways() && pl.Stage != StageEmpty && pl.Stage != StageLocked {
				s.Renderer.Submit(s.Lib.Crop(string(pl.Stage), string(pl.Species)), tr, render.LayerScene, s.Camera, ox, oy, mood)
			}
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
