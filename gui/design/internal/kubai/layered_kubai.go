// Copyright (c) 2026 Kubai087 and the Kubai Icons contributors (MIT License)
// Copyright (c) 2026 yldm-tech (MIT License)
//
// Layered Kubai Icons renderer with soft drop shadows and smooth hover motion
// natively on MyGo v1.0.
package kubai

import (
	"image"
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// Variant is the look of a layered Kubai icon.
type LayeredVariant uint8

const (
	// Color is the rich accent look with crisp white marks.
	LayeredColor LayeredVariant = iota
	// LayeredSoft is the translucent light look with lifted fills and deep marks.
	LayeredSoft
)

// Options configures how a layered Kubai icon renders and animates.
type LayeredOptions struct {
	Size          float32
	Color         style.Color
	Variant LayeredVariant
	BadgeColor    style.Color
	SemanticBadge bool
	Still         bool
	Active        bool
	NoShadow      bool
	AmbientPeriod time.Duration
	HoveredFn     func() bool
	ReduceFn      func() bool
}

const (
	motionDuration = 460 * time.Millisecond
	canvas         = 31
	pad            = 2.5
	side           = canvas + 2*pad
	cacheMax       = 256
	bitmapMax      = 96
	motionSteps    = 64
)

var motionEase = myui.CubicBezier(0.22, 1, 0.36, 1)

// Icon is one shared layered Kubai icon definition. Safe for concurrent use.
type LayeredIcon struct {
	name      string
	tone      string
	tap       bool
	templates []template
	tracks    []layeredTrack

	mu      sync.Mutex
	cache   map[frameKey]*myui.SVG
	fills   map[fillKey]*template
	bitmaps map[bitmapKey]*myui.Bitmap
	last    *myui.Bitmap
}

func (ic *LayeredIcon) Name() string   { return ic.name }
func (ic *LayeredIcon) Tap() bool      { return ic.tap }
func (ic *LayeredIcon) Tone() string   { return ic.tone }
func (ic *LayeredIcon) String() string { return "kubai." + strconv.Quote(ic.name) }

const svgHead = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="-2.5 -5.5 36 36" width="36" height="36" fill="none">`

type frameKey struct {
	p    paint
	v, a uint16
	out  bool
}

func newFrameKey(p paint, v, a float64, out bool) frameKey {
	return frameKey{p: p, v: uint16(v*1024 + 0.5), a: uint16(a*1024 + 0.5), out: out}
}

func (ic *LayeredIcon) frame(p paint, v, a float64, out bool) *myui.SVG {
	k := newFrameKey(p, v, a, out)
	ic.mu.Lock()
	s := ic.cache[k]
	ic.mu.Unlock()
	if s != nil {
		return s
	}
	s = myui.MustParseSVG([]byte(svgHead + whole(ic.markup(p, k)) + "</svg>"))
	ic.mu.Lock()
	if ic.cache == nil || len(ic.cache) >= cacheMax {
		ic.cache = make(map[frameKey]*myui.SVG)
	}
	ic.cache[k] = s
	ic.mu.Unlock()
	return s
}

func (ic *LayeredIcon) markup(p paint, k frameKey) string {
	v, a := float64(k.v)/1024, float64(k.a)/1024
	ps := ic.pose(v, 0, k.out)
	if ic.tap && a > 0 {
		pa := ic.pose(v, 1, k.out)
		switch {
		case a >= 1:
			ps = pa
		case pa.t == ps.t:
			ps = layeredPose{t: ps.t, slots: lerp(ps.slots, pa.slots, a)}
		case a >= 0.5:
			ps = pa
		}
	}
	return ic.filled(p, ps.t).render(ps.slots)
}

type layerSVG struct {
	svg    *myui.SVG
	shadow bool
}

func (ic *LayeredIcon) layers(p paint, k frameKey) []layerSVG {
	defs, ls := splitLayers(ic.markup(p, k))
	out := make([]layerSVG, 0, len(ls))
	for _, l := range ls {
		if l.body == "" {
			continue
		}
		out = append(out, layerSVG{myui.MustParseSVG([]byte(svgHead + defs + l.body + "</svg>")), l.shadow})
	}
	return out
}

type bitmapKey struct {
	frameKey
	px     int
	shadow bool
}

func (ic *LayeredIcon) cached(k bitmapKey) *myui.Bitmap {
	ic.mu.Lock()
	defer ic.mu.Unlock()
	return ic.bitmaps[k]
}

var budget struct {
	mu        sync.Mutex
	frameTime time.Time
	window    time.Time
	spent     time.Duration
}

const (
	budgetPerFrame = 8 * time.Millisecond
	budgetWindow   = 12 * time.Millisecond
)

func overBudget(frameNow time.Time) bool {
	budget.mu.Lock()
	defer budget.mu.Unlock()
	now := time.Now()
	if !frameNow.Equal(budget.frameTime) || now.Sub(budget.window) > budgetWindow {
		budget.frameTime, budget.window, budget.spent = frameNow, now, 0
	}
	return budget.spent >= budgetPerFrame
}

func spend(d time.Duration) {
	budget.mu.Lock()
	budget.spent += d
	budget.mu.Unlock()
}

func (ic *LayeredIcon) bitmap(p paint, v, a float64, out bool, px int, shadow bool) *myui.Bitmap {
	if px < 1 {
		px = 1
	}
	k := bitmapKey{newFrameKey(p, v, a, out), px, shadow}
	ic.mu.Lock()
	b := ic.bitmaps[k]
	ic.mu.Unlock()
	if b != nil {
		return b
	}
	var img *image.RGBA
	if shadow {
		u := float64(px) / side
		c := parseHex(tint("#8AB6FF", p.c))
		img = image.NewRGBA(image.Rect(0, 0, px, px))
		for _, l := range ic.layers(p, k.frameKey) {
			li := l.svg.Image(px, px, nil)
			if l.shadow {
				shadowOnto(img, li, c, 2*u, 2*u, 0.21)
			}
			over(img, li)
		}
	} else {
		img = ic.frame(p, v, a, out).Image(px, px, nil)
	}
	b = myui.NewBitmap(img)
	ic.mu.Lock()
	if ic.bitmaps == nil || len(ic.bitmaps) >= bitmapMax {
		ic.bitmaps = make(map[bitmapKey]*myui.Bitmap)
	}
	ic.bitmaps[k] = b
	ic.mu.Unlock()
	return b
}

type fillKey struct {
	p paint
	t int
}

func (ic *LayeredIcon) filled(p paint, t int) *template {
	k := fillKey{p, t}
	ic.mu.Lock()
	defer ic.mu.Unlock()
	if f := ic.fills[k]; f != nil {
		return f
	}
	src := &ic.templates[t]
	f := &template{Text: make([]string, len(src.Text)), Refs: src.Refs}
	for i, s := range src.Text {
		f.Text[i] = p.fill(s)
	}
	if ic.fills == nil || len(ic.fills) >= cacheMax {
		ic.fills = make(map[fillKey]*template)
	}
	ic.fills[k] = f
	return f
}

func (ic *LayeredIcon) pose(v, active float64, out bool) layeredPose {
	var pick *layeredTrack
	for i := range ic.tracks {
		tr := &ic.tracks[i]
		if tr.Active != (active >= 1) {
			continue
		}
		if pick == nil || tr.Out == out {
			pick = tr
		}
	}
	return pick.at(v)
}

func (ic *LayeredIcon) paint(o LayeredOptions) paint {
	accent := o.Color
	if accent == (style.Color{}) {
		accent = LayeredDefaultColor
	}
	badge := ""
	switch {
	case o.SemanticBadge && ic.tone != "":
		badge = ic.tone
	case o.BadgeColor != (style.Color{}):
		badge = colorRGB(o.BadgeColor).hex()
	}
	return newPaint(colorRGB(accent), o.Variant == LayeredSoft, badge)
}

// SVG returns a static vector SVG of the icon (without blur shadow).
func (ic *LayeredIcon) SVG(o LayeredOptions, hovered bool) *myui.SVG {
	v, a := 0.0, 0.0
	if hovered {
		v = 1
	}
	if o.Active {
		a = 1
	}
	return ic.frame(ic.paint(o), v, a, false)
}

// DrawFunc returns a stateful MyGo v1.0 Painter callback that plays the icon's
// layered hover animation whenever the icon itself or HoveredFn is hovered.
func (ic *LayeredIcon) DrawFunc(o LayeredOptions) func(pt *myui.Painter, r myui.Rect) {
	p := ic.paint(o)
	shadow := !o.NoShadow
	var hover layeredMotion
	initialized := false
	var ambientStart time.Time
	activeVal := 0.0
	if o.Active {
		activeVal = 1.0
	}

	return func(pt *myui.Painter, r myui.Rect) {
		if r.W <= 0 || r.H <= 0 {
			return
		}
		now := pt.Now()
		hovered := false
		if !o.Still {
			hovered = pt.Hovered()
		}
		if !hovered && o.HoveredFn != nil {
			hovered = o.HoveredFn()
		}
		reduce := pt.ReduceMotion()
		if !reduce && o.ReduceFn != nil {
			reduce = o.ReduceFn()
		}
		engaged := hovered
		var nextAmbientWake time.Duration
		if !hovered && o.AmbientPeriod > 0 && !o.Still && !reduce {
			if ambientStart.IsZero() {
				ambientStart = now
			}
			period := max(o.AmbientPeriod, 2*motionDuration+200*time.Millisecond)
			cycle := now.Sub(ambientStart) % period
			if cycle < 0 {
				cycle += period
			}
			if cycle < motionDuration {
				engaged = true
				nextAmbientWake = motionDuration - cycle
			} else if cycle < 2*motionDuration {
				engaged = false
				nextAmbientWake = 2*motionDuration - cycle
			} else {
				engaged = false
				nextAmbientWake = period - cycle
			}
		}
		target := b2f(engaged)
		if !initialized {
			hover = newLayeredMotion(target, now)
			initialized = true
		} else {
			hover.toward(target, now, reduce)
		}

		v, moving := hover.moving(now)
		if moving {
			pt.AnimationFrame()
			v = math.Round(v*motionSteps) / motionSteps
		} else if nextAmbientWake > 0 {
			pt.RepaintAfter(nextAmbientWake)
		}
		out := !engaged
		unit := min(r.W, r.H) / canvas
		full := side * unit
		scale := pt.Scale()
		if scale <= 0 {
			scale = 1
		}
		px := int(math.Ceil(float64(full * scale)))
		cx := r.X + (r.W-canvas*unit)*0.5
		cy := r.Y + (r.H-canvas*unit)*0.5
		dst := myui.Rect{X: cx - pad*unit, Y: cy - pad*unit, W: full, H: full}

		b := ic.cached(bitmapKey{newFrameKey(p, v, activeVal, out), px, shadow})
		if b == nil {
			if overBudget(now) {
				ic.mu.Lock()
				last := ic.last
				ic.mu.Unlock()
				if last != nil {
					pt.Image(last, dst, myui.Contain)
				}
				pt.RepaintAfter(time.Millisecond)
				return
			}
			start := time.Now()
			b = ic.bitmap(p, v, activeVal, out, px, shadow)
			spend(time.Since(start))
		}
		ic.mu.Lock()
		ic.last = b
		ic.mu.Unlock()
		pt.Image(b, dst, myui.Contain)
	}
}

type layeredMotion struct {
	from, to float64
	start    time.Time
}

func newLayeredMotion(to float32, now time.Time) layeredMotion {
	return layeredMotion{from: float64(to), to: float64(to), start: now}
}

func (m *layeredMotion) toward(to float32, now time.Time, still bool) {
	switch t := float64(to); {
	case still:
		m.from, m.to, m.start = t, t, now
	case t != m.to:
		m.from, m.to, m.start = m.at(now), t, now
	}
}

func (m *layeredMotion) at(now time.Time) float64 {
	v, _ := m.moving(now)
	return v
}

func (m *layeredMotion) moving(now time.Time) (float64, bool) {
	if m.from == m.to || motionDuration <= 0 {
		return m.to, false
	}
	t := float32(now.Sub(m.start)) / float32(motionDuration)
	if t >= 1 {
		return m.to, false
	}
	return m.from + (m.to-m.from)*float64(motionEase(max(t, 0))), true
}

func b2f(b bool) float32 {
	if b {
		return 1
	}
	return 0
}
