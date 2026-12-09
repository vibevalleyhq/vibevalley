package engine

import (
	"math"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/render"
)

type surfaceBaseKey struct {
	w, h    int
	timeDay TimeOfDay
	panX    float32
	panY    float32
	zoom    float32
	size    int
	lantern uint64
}

type surfaceFullKey struct {
	base         surfaceBaseKey
	simTime      float32
	selectedPlot int
	rainEnabled  bool
	plotCount    int
	helperCount  int
	decCount     int
	tagCount     int
	rippleCount  int
	plotsDigest  uint64
	helperDigest uint64
	decsDigest   uint64
}

func fnvMix(h, v uint64) uint64 {
	h ^= v
	h *= 1099511628211
	return h
}

func computeLanternDigest(world *World) uint64 {
	var h uint64 = 14695981039346656037
	for i := range world.Decorations {
		d := world.Decorations[i]
		if d.Asset == "lantern" || d.Asset == "lantern-stone" || d.Asset == "p_lantern" {
			h = fnvMix(h, uint64(math.Float32bits(d.X)))
			h = fnvMix(h, uint64(math.Float32bits(d.Z)))
		}
	}
	return h
}

func computeFullKey(bounds myui.Rect, world *World) surfaceFullKey {
	w := max(1, int(bounds.W+0.5))
	h := max(1, int(bounds.H+0.5))
	base := surfaceBaseKey{
		w:       w,
		h:       h,
		timeDay: world.TimeOfDay,
		panX:    world.CamPanX,
		panY:    world.CamPanY,
		zoom:    world.CamZoom,
		size:    world.Size,
		lantern: computeLanternDigest(world),
	}
	var pd uint64 = 14695981039346656037
	for i := range world.Plots {
		pl := &world.Plots[i]
		pd = fnvMix(pd, uint64(pl.Index))
		pd = fnvMix(pd, uint64(len(pl.Stage)))
		if len(pl.Stage) > 0 {
			pd = fnvMix(pd, uint64(pl.Stage[0])|(uint64(pl.Stage[len(pl.Stage)-1])<<8))
		}
		if len(pl.Species) > 0 {
			pd = fnvMix(pd, uint64(pl.Species[0]))
		}
	}
	var hd uint64 = 14695981039346656037
	for i := range world.Helpers {
		hp := &world.Helpers[i]
		hd = fnvMix(hd, uint64(math.Float32bits(hp.X)))
		hd = fnvMix(hd, uint64(math.Float32bits(hp.Z)))
		hd = fnvMix(hd, uint64(math.Float32bits(hp.Phase)))
		hd = fnvMix(hd, uint64(math.Float32bits(hp.Yaw)))
	}
	var dd uint64 = 14695981039346656037
	for i := range world.Decorations {
		d := &world.Decorations[i]
		dd = fnvMix(dd, uint64(math.Float32bits(d.X)))
		dd = fnvMix(dd, uint64(math.Float32bits(d.Z)))
		dd = fnvMix(dd, uint64(len(d.Asset)))
	}
	ripples := 0
	if world.Water != nil {
		ripples = len(world.Water.Ripples)
	}
	return surfaceFullKey{
		base:         base,
		simTime:      world.SimTime,
		selectedPlot: world.SelectedPlot,
		rainEnabled:  world.RainEnabled,
		plotCount:    len(world.Plots),
		helperCount:  len(world.Helpers),
		decCount:     len(world.Decorations),
		tagCount:     len(world.Tags),
		rippleCount:  ripples,
		plotsDigest:  pd,
		helperDigest: hd,
		decsDigest:   dd,
	}
}

func (s *Surface) ensureCanvas(slot **myui.Canvas, w, h int) *myui.Canvas {
	if *slot != nil {
		cw, ch := (*slot).Size()
		if cw == w && ch == h {
			return *slot
		}
	}
	cv := myui.NewCanvas(w, h)
	*slot = cv
	return cv
}

func (s *Surface) drawBaseLayerToCanvas(p *myui.Painter, key surfaceBaseKey, world *World, mood render.Mood) {
	cv := s.ensureCanvas(&s.baseCanvas, key.w, key.h)
	localBounds := myui.Rect{X: 0, Y: 0, W: float32(key.w), H: float32(key.h)}
	ox, oy := s.viewportCenter(localBounds)
	cv.Draw(p, func(cp *myui.Painter) {
		render.PaintBackdrop(cp, localBounds, mood)
		s.Renderer.Reset()
		s.Renderer.SetViewport(localBounds)
		s.registerLights(world)
		s.Renderer.Submit(s.islandBase, math3d.IdentityTransform(), render.LayerPlinth, s.Camera, ox, oy, mood)
		s.submitCourtyardGround(world, ox, oy, mood)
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
