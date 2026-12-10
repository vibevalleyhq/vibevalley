package chat

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// agentThinkingGlyphSize returns the glyph box width for a mode (height is always 16).
func agentThinkingGlyphSize(mode ThinkingMode) float32 {
	switch mode {
	case ThinkingInfinity:
		return 30
	case ThinkingStars:
		return 22
	default:
		return 18
	}
}

func agentThinkingPeriod(mode ThinkingMode) time.Duration {
	switch mode {
	case ThinkingSpin:
		return 900 * time.Millisecond
	case ThinkingStars:
		return 2400 * time.Millisecond
	case ThinkingInfinity:
		return 2200 * time.Millisecond
	case ThinkingTimer:
		return 6 * time.Second
	default:
		return 1100 * time.Millisecond
	}
}

// agentThinkingGlyph is the frameless GPU-drawn indicator for one ThinkingMode. When inactive,
// or with motion disabled, it paints a still pose and requests no frames.
// Active motion uses p.Water per VibeValley's semantic active-indicator convention.
func agentThinkingGlyph(mode ThinkingMode, active bool, p design.Palette) myui.Element {
	col := p.Muted
	if active {
		col = p.Water
	}
	return myui.Box().Style(style.Width(agentThinkingGlyphSize(mode)), style.Height(16), style.NoShrink(true)).
		Draw(func(pt *myui.Painter, r myui.Rect) {
			ph := 0.28
			if active {
				ph = agentPhase(pt, agentThinkingPeriod(mode))
			}
			switch mode {
			case ThinkingSpin:
				agentDrawSpin(pt, r, ph, col)
			case ThinkingStars:
				agentDrawStars(pt, r, ph, col)
			case ThinkingInfinity:
				agentDrawInfinity(pt, r, ph, col)
			case ThinkingTimer:
				agentDrawClock(pt, r, ph, col)
			default:
				agentDrawWave(pt, r, ph, col)
			}
		})
}

func agentDrawWave(pt *myui.Painter, r myui.Rect, ph float64, col style.Color) {
	const bars = 5
	const barW, gap = 2.4, 1.8
	startX := r.X + (r.W-(barW*bars+gap*(bars-1)))*0.5
	cy := r.Y + r.H*0.5
	for i := range bars {
		k := 0.5 + 0.5*math.Sin(2*math.Pi*ph+float64(i)*0.95)
		h := float32(3 + 10*k)
		pt.Fill(myui.Rect{X: startX + float32(i)*(barW+gap), Y: cy - h*0.5, W: barW, H: h}, col.Alpha(float32(0.5+0.5*k)), 1.2)
	}
}

func agentDrawSpin(pt *myui.Painter, r myui.Rect, ph float64, col style.Color) {
	cx, cy := r.X+r.W*0.5, r.Y+r.H*0.5
	rad := min(r.W, r.H)*0.5 - 2
	var track myui.Path
	track.Circle(cx, cy, rad)
	pt.StrokePath(&track, 1.8, col.Alpha(0.16))
	head := 2 * math.Pi * ph
	const segs = 14
	const sweep = math.Pi * 1.15
	for i := range segs {
		a0 := head - sweep*float64(i+1)/segs
		a1 := head - sweep*float64(i)/segs
		var seg myui.Path
		seg.MoveTo(cx+rad*float32(math.Cos(a0)), cy+rad*float32(math.Sin(a0)))
		seg.LineTo(cx+rad*float32(math.Cos(a1)), cy+rad*float32(math.Sin(a1)))
		pt.StrokePath(&seg, 1.9, col.Alpha(1-float32(i)/segs))
	}
}

// agentFourStar appends a concave four-point sparkle to path.
func agentFourStar(path *myui.Path, cx, cy, rad float32) {
	path.MoveTo(cx, cy-rad)
	path.QuadTo(cx, cy, cx+rad, cy)
	path.QuadTo(cx, cy, cx, cy+rad)
	path.QuadTo(cx, cy, cx-rad, cy)
	path.QuadTo(cx, cy, cx, cy-rad)
	path.Close()
}

func agentDrawStars(pt *myui.Painter, r myui.Rect, ph float64, col style.Color) {
	type sparkle struct{ x, y, rad, off float32 }
	for _, s := range [...]sparkle{{0.40, 0.60, 6.4, 0}, {0.80, 0.28, 3.6, 0.33}, {0.14, 0.22, 2.7, 0.66}} {
		k := float32(0.5 + 0.5*math.Sin(2*math.Pi*(ph+float64(s.off))))
		var star myui.Path
		agentFourStar(&star, r.X+r.W*s.x, r.Y+r.H*s.y, s.rad*(0.55+0.45*k))
		pt.FillPath(&star, col.Alpha(0.45+0.55*k))
	}
}

// agentLissajous returns the figure-8 curve point for parameter u scaled into r.
func agentLissajous(r myui.Rect, u float64) (float32, float32) {
	sx, sy := r.W*0.5-2.5, r.H*0.5-2.5
	return r.X + r.W*0.5 + sx*float32(math.Sin(u)), r.Y + r.H*0.5 + sy*float32(math.Sin(2*u))
}

func agentDrawInfinity(pt *myui.Painter, r myui.Rect, ph float64, col style.Color) {
	const pts = 56
	line := make([][2]float32, 0, pts+1)
	for i := 0; i <= pts; i++ {
		x, y := agentLissajous(r, 2*math.Pi*float64(i)/pts)
		line = append(line, [2]float32{x, y})
	}
	pt.StrokePolyline(line, 1.3, col.Alpha(0.16))
	head := 2 * math.Pi * ph
	const trail = 18
	for i := trail; i >= 0; i-- {
		x, y := agentLissajous(r, head-float64(i)*0.12)
		k := 1 - float32(i)/trail
		var dot myui.Path
		dot.Circle(x, y, 0.7+1.5*k)
		pt.FillPath(&dot, col.Alpha(0.06+0.94*k*k))
	}
}

func agentDrawClock(pt *myui.Painter, r myui.Rect, ph float64, col style.Color) {
	cx, cy := r.X+r.W*0.5, r.Y+r.H*0.5
	var ring myui.Path
	ring.Circle(cx, cy, min(r.W, r.H)*0.5-2)
	pt.StrokePath(&ring, 1.4, col)
	a := 2*math.Pi*ph - math.Pi/2
	var hand myui.Path
	hand.MoveTo(cx, cy).LineTo(cx+4.4*float32(math.Cos(a)), cy+4.4*float32(math.Sin(a)))
	pt.StrokePath(&hand, 1.4, col)
}
