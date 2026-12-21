package canvas

import (
	"fmt"
	"math"
	"strings"
)

const (
	MinZoom = 0.1
	MaxZoom = 4.0
)

// Camera maps between screen pixels and infinite whiteboard world coordinates.
type Camera struct {
	PanX float64 `json:"panX"`
	PanY float64 `json:"panY"`
	Zoom float64 `json:"zoom"`
}

// DefaultCamera returns the default whiteboard camera clearing the top-left HUD band.
func DefaultCamera() Camera {
	return Camera{
		PanX: 36.0,
		PanY: 64.0,
		Zoom: 1.0,
	}
}

// ScreenToWorld converts screen coordinates to world coordinates.
func (c Camera) ScreenToWorld(pt Point2) Point2 {
	z := clampF64(c.Zoom, MinZoom, MaxZoom)
	return Point2{
		X: (pt.X - c.PanX) / z,
		Y: (pt.Y - c.PanY) / z,
	}
}

// WorldToScreen converts world coordinates to screen coordinates.
func (c Camera) WorldToScreen(pt Point2) Point2 {
	z := clampF64(c.Zoom, MinZoom, MaxZoom)
	return Point2{
		X: pt.X*z + c.PanX,
		Y: pt.Y*z + c.PanY,
	}
}

// ZoomAt multiplies zoom by factor while keeping screenPt fixed in world space.
func (c *Camera) ZoomAt(screenPt Point2, factor float64) {
	if !isFinite(factor) || factor <= 0 {
		return
	}
	worldBefore := c.ScreenToWorld(screenPt)
	c.Zoom = clampF64(c.Zoom*factor, MinZoom, MaxZoom)
	c.PanX = screenPt.X - worldBefore.X*c.Zoom
	c.PanY = screenPt.Y - worldBefore.Y*c.Zoom
}

// SetZoomCentered sets zoom to nextZoom anchored at the viewport center.
func (c *Camera) SetZoomCentered(viewportW, viewportH, nextZoom float64) {
	center := Point2{X: viewportW * 0.5, Y: viewportH * 0.5}
	factor := clampF64(nextZoom, MinZoom, MaxZoom) / math.Max(c.Zoom, MinZoom)
	c.ZoomAt(center, factor)
}

// VisibleWorldRect returns the world-space rectangle visible in a viewport of size (viewportW, viewportH).
func (c Camera) VisibleWorldRect(viewportW, viewportH float64) Rect2 {
	tl := c.ScreenToWorld(ZeroPoint)
	br := c.ScreenToWorld(Point2{X: math.Max(viewportW, 1.0), Y: math.Max(viewportH, 1.0)})
	return Rect2FromCorners(tl, br)
}

// FitBounds adjusts pan and zoom to center bounds inside the viewport with padding.
func (c *Camera) FitBounds(bounds Rect2, viewportW, viewportH, padding, maxZoom float64) {
	vw := math.Max(viewportW, 64.0)
	vh := math.Max(viewportH, 64.0)
	bw := math.Max(bounds.W, 40.0)
	bh := math.Max(bounds.H, 40.0)
	zx := math.Max(vw-padding*2.0, 40.0) / bw
	zy := math.Max(vh-padding*2.0, 40.0) / bh
	c.Zoom = clampF64(math.Min(math.Min(zx, zy), maxZoom), MinZoom, MaxZoom)
	center := bounds.Center()
	c.PanX = vw*0.5 - center.X*c.Zoom
	c.PanY = vh*0.5 - center.Y*c.Zoom
}

// CubicSegment is a 2D cubic Bezier curve segment.
type CubicSegment struct {
	P0 Point2
	C1 Point2
	C2 Point2
	P3 Point2
}

// Eval evaluates the cubic Bezier at t in [0, 1].
func (s CubicSegment) Eval(t float64) Point2 {
	t = clampF64(t, 0, 1)
	u := 1.0 - t
	uu := u * u
	tt := t * t
	uuu := uu * u
	ttt := tt * t
	return Point2{
		X: uuu*s.P0.X + 3.0*uu*t*s.C1.X + 3.0*u*tt*s.C2.X + ttt*s.P3.X,
		Y: uuu*s.P0.Y + 3.0*uu*t*s.C1.Y + 3.0*u*tt*s.C2.Y + ttt*s.P3.Y,
	}
}

// Tangent returns the first derivative vector at t in [0, 1].
func (s CubicSegment) Tangent(t float64) Vec2 {
	t = clampF64(t, 0, 1)
	u := 1.0 - t
	dx := 3.0*u*u*(s.C1.X-s.P0.X) + 6.0*u*t*(s.C2.X-s.C1.X) + 3.0*t*t*(s.P3.X-s.C2.X)
	dy := 3.0*u*u*(s.C1.Y-s.P0.Y) + 6.0*u*t*(s.C2.Y-s.C1.Y) + 3.0*t*t*(s.P3.Y-s.C2.Y)
	return Vec2{X: dx, Y: dy}
}

// Sample evaluates steps+1 points along the segment (minimum 4 steps).
func (s CubicSegment) Sample(steps int) []Point2 {
	count := max(steps, 4)
	out := make([]Point2, count+1)
	for i := 0; i <= count; i++ {
		out[i] = s.Eval(float64(i) / float64(count))
	}
	return out
}

// ApproxLength estimates the arc length of the cubic segment via 12-chord summation.
func (s CubicSegment) ApproxLength() float64 {
	pts := s.Sample(12)
	total := 0.0
	for i := 0; i+1 < len(pts); i++ {
		total += pts[i].Distance(pts[i+1])
	}
	return total
}

// SplitPrefix performs exact de Casteljau prefix subdivision for parameter t in [0, 1].
func (s CubicSegment) SplitPrefix(t float64) CubicSegment {
	t = clampF64(t, 0, 1)
	lerp := func(a, b Point2) Point2 {
		return Point2{X: a.X + (b.X-a.X)*t, Y: a.Y + (b.Y-a.Y)*t}
	}
	p01 := lerp(s.P0, s.C1)
	p12 := lerp(s.C1, s.C2)
	p23 := lerp(s.C2, s.P3)
	p012 := lerp(p01, p12)
	p123 := lerp(p12, p23)
	p0123 := lerp(p012, p123)
	return CubicSegment{P0: s.P0, C1: p01, C2: p012, P3: p0123}
}

// CatmullRomCubics converts control points into a chain of Catmull-Rom cubic Bezier segments.
func CatmullRomCubics(points []Point2, tension float64) []CubicSegment {
	if len(points) < 2 {
		return nil
	}
	if len(points) == 2 {
		a, b := points[0], points[1]
		return []CubicSegment{{
			P0: a,
			C1: Point2{X: a.X + (b.X-a.X)/3.0, Y: a.Y + (b.Y-a.Y)/3.0},
			C2: Point2{X: a.X + (b.X-a.X)*2.0/3.0, Y: a.Y + (b.Y-a.Y)*2.0/3.0},
			P3: b,
		}}
	}
	factor := tension / 3.0
	segs := make([]CubicSegment, 0, len(points)-1)
	for i := 0; i < len(points)-1; i++ {
		i0 := max(i-1, 0)
		i3 := i + 2
		if i3 >= len(points) {
			i3 = len(points) - 1
		}
		p0 := points[i0]
		p1 := points[i]
		p2 := points[i+1]
		p3 := points[i3]
		c1 := Point2{X: p1.X + (p2.X-p0.X)*factor*0.5, Y: p1.Y + (p2.Y-p0.Y)*factor*0.5}
		c2 := Point2{X: p2.X - (p3.X-p1.X)*factor*0.5, Y: p2.Y - (p3.Y-p1.Y)*factor*0.5}
		segs = append(segs, CubicSegment{P0: p1, C1: c1, C2: c2, P3: p2})
	}
	return segs
}

// CubicsToSVGPath formats cubic segments as an SVG path "d" attribute.
func CubicsToSVGPath(segments []CubicSegment) string {
	if len(segments) == 0 {
		return ""
	}
	var b strings.Builder
	first := segments[0]
	fmt.Fprintf(&b, "M %g %g", math.Round(first.P0.X), math.Round(first.P0.Y))
	for _, seg := range segments {
		fmt.Fprintf(&b, " C %g %g %g %g %g %g",
			math.Round(seg.C1.X), math.Round(seg.C1.Y),
			math.Round(seg.C2.X), math.Round(seg.C2.Y),
			math.Round(seg.P3.X), math.Round(seg.P3.Y))
	}
	return b.String()
}

// SamplePolyline samples a Catmull-Rom spline (3+ pts) or polyline along normalized arc length t in [0, 1].
func SamplePolyline(points []Point2, t float64) Point2 {
	if len(points) == 0 {
		return ZeroPoint
	}
	if len(points) == 1 {
		return points[0]
	}
	var dense []Point2
	if len(points) >= 3 {
		segs := CatmullRomCubics(points, 0.5)
		dense = make([]Point2, 0, len(segs)*16+1)
		for i, seg := range segs {
			pts := seg.Sample(16)
			if i == 0 {
				dense = append(dense, pts...)
			} else {
				dense = append(dense, pts[1:]...)
			}
		}
	} else {
		dense = points
	}
	clamped := clampF64(t, 0, 1)
	lengths := make([]float64, len(dense)-1)
	total := 0.0
	for i := 0; i+1 < len(dense); i++ {
		l := dense[i].Distance(dense[i+1])
		lengths[i] = l
		total += l
	}
	if total <= 1e-6 {
		return dense[0]
	}
	target := clamped * total
	acc := 0.0
	for idx, l := range lengths {
		if acc+l >= target || idx == len(lengths)-1 {
			a, b := dense[idx], dense[idx+1]
			localT := 0.0
			if l > 1e-9 {
				localT = (target - acc) / l
			}
			return Point2{X: a.X + (b.X-a.X)*localT, Y: a.Y + (b.Y-a.Y)*localT}
		}
		acc += l
	}
	return dense[len(dense)-1]
}

// TrimPolyline progressively trims a polyline to normalized arc-length fraction t in [0, 1].
