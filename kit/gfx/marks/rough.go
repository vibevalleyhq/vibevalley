package marks

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"vibevalley.dev/vibevalley/kit/geom"
)

// CubicSegment is a 2D cubic Bezier curve segment.
type CubicSegment struct {
	P0 geom.Point2 `json:"p0"`
	C1 geom.Point2 `json:"c1"`
	C2 geom.Point2 `json:"c2"`
	P3 geom.Point2 `json:"p3"`
}

// Eval evaluates the cubic Bezier at t in [0, 1].
func (s CubicSegment) Eval(t float64) geom.Point2 {
	t = clamp01(t)
	u := 1.0 - t
	uu := u * u
	tt := t * t
	uuu := uu * u
	ttt := tt * t
	return geom.Point2{
		X: uuu*s.P0.X + 3.0*uu*t*s.C1.X + 3.0*u*tt*s.C2.X + ttt*s.P3.X,
		Y: uuu*s.P0.Y + 3.0*uu*t*s.C1.Y + 3.0*u*tt*s.C2.Y + ttt*s.P3.Y,
	}
}

// Tangent computes the derivative vector at t in [0, 1].
func (s CubicSegment) Tangent(t float64) geom.Vec2 {
	t = clamp01(t)
	u := 1.0 - t
	dx := 3.0*u*u*(s.C1.X-s.P0.X) + 6.0*u*t*(s.C2.X-s.C1.X) + 3.0*t*t*(s.P3.X-s.C2.X)
	dy := 3.0*u*u*(s.C1.Y-s.P0.Y) + 6.0*u*t*(s.C2.Y-s.C1.Y) + 3.0*t*t*(s.P3.Y-s.C2.Y)
	return geom.Vec2{X: dx, Y: dy}
}

// Sample returns steps+1 points along the curve (minimum 4 steps).
func (s CubicSegment) Sample(steps int) []geom.Point2 {
	if steps < 4 {
		steps = 4
	}
	pts := make([]geom.Point2, steps+1)
	for i := 0; i <= steps; i++ {
		pts[i] = s.Eval(float64(i) / float64(steps))
	}
	return pts
}

// ApproxLength approximates arc length via 12-chord summation.
func (s CubicSegment) ApproxLength() float64 {
	pts := s.Sample(12)
	total := 0.0
	for i := 1; i < len(pts); i++ {
		total += pts[i-1].Distance(pts[i])
	}
	return total
}

// SplitPrefix returns the exact de Casteljau prefix segment for t in [0, 1].
func (s CubicSegment) SplitPrefix(t float64) CubicSegment {
	t = clamp01(t)
	lerp := func(a, b geom.Point2) geom.Point2 {
		return geom.Point2{X: a.X + (b.X-a.X)*t, Y: a.Y + (b.Y-a.Y)*t}
	}
	p01 := lerp(s.P0, s.C1)
	p12 := lerp(s.C1, s.C2)
	p23 := lerp(s.C2, s.P3)
	p012 := lerp(p01, p12)
	p123 := lerp(p12, p23)
	p0123 := lerp(p012, p123)
	return CubicSegment{P0: s.P0, C1: p01, C2: p012, P3: p0123}
}

// CatmullRomCubics converts points into a smooth chain of cubic Bezier segments.
func CatmullRomCubics(points []geom.Point2, tension float64) []CubicSegment {
	if len(points) < 2 {
		return nil
	}
	if len(points) == 2 {
		a, b := points[0], points[1]
		return []CubicSegment{{
			P0: a,
			C1: geom.Point2{X: a.X + (b.X-a.X)/3.0, Y: a.Y + (b.Y-a.Y)/3.0},
			C2: geom.Point2{X: a.X + (b.X-a.X)*2.0/3.0, Y: a.Y + (b.Y-a.Y)*2.0/3.0},
			P3: b,
		}}
	}
	factor := tension / 3.0
	segs := make([]CubicSegment, 0, len(points)-1)
	for i := 0; i < len(points)-1; i++ {
		i0 := i - 1
		if i0 < 0 {
			i0 = 0
		}
		i3 := i + 2
		if i3 >= len(points) {
			i3 = len(points) - 1
		}
		p0, p1, p2, p3 := points[i0], points[i], points[i+1], points[i3]
		c1 := geom.Point2{X: p1.X + (p2.X-p0.X)*factor*0.5, Y: p1.Y + (p2.Y-p0.Y)*factor*0.5}
		c2 := geom.Point2{X: p2.X - (p3.X-p1.X)*factor*0.5, Y: p2.Y - (p3.Y-p1.Y)*factor*0.5}
		segs = append(segs, CubicSegment{P0: p1, C1: c1, C2: c2, P3: p2})
	}
	return segs
}

// CubicsToSVGPath formats a chain of cubic segments as an SVG path data string.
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

// RoughRng is a deterministic SplitMix64 PRNG for flicker-free hand-drawn stroke generation.
type RoughRng struct {
	state uint64
}

// RoughRngFromID seeds RoughRng from id using FNV-1a 64-bit.
func RoughRngFromID(id string) *RoughRng {
	return NewRoughRng(SeedFromID(id))
}

// NewRoughRng constructs a RoughRng from an explicit 64-bit seed.
func NewRoughRng(seed uint64) *RoughRng {
	return &RoughRng{state: seed}
}

// NextU64 advances SplitMix64 and returns the next 64-bit integer.
func (r *RoughRng) NextU64() uint64 {
	r.state += 0x9e3779b97f4a7c15
	z := r.state
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// NextF64 returns a uniform float in [0.0, 1.0).
func (r *RoughRng) NextF64() float64 {
	return float64(r.NextU64()>>11) * (1.0 / float64(uint64(1)<<53))
}

// Range returns a uniform float in [minV, maxV).
func (r *RoughRng) Range(minV, maxV float64) float64 {
	return minV + (maxV-minV)*r.NextF64()
}

// Offset returns a roughness-scaled random offset in [roughness*minV, roughness*maxV).
func (r *RoughRng) Offset(minV, maxV, roughness float64) float64 {
	return roughness * r.Range(minV, maxV)
}

// OffsetOpt returns a symmetric roughness-scaled random offset in [-x*roughness, x*roughness).
func (r *RoughRng) OffsetOpt(x, roughness float64) float64 {
	return r.Offset(-x, x, roughness)
}

// SeedFromID computes a cross-platform FNV-1a 64-bit hash of id.
func SeedFromID(id string) uint64 {
	var hash uint64 = 0xcbf29ce484222325
	for i := 0; i < len(id); i++ {
		hash ^= uint64(id[i])
		hash *= 0x00000100000001b3
	}
	return hash
}

// RoughOptions configures Rough.js-style hand-drawn stroke generation.
type RoughOptions struct {
	Roughness           float64
	Bowing              float64
	MaxRandomnessOffset float64
	CurveStepCount      int
	HachureAngleDeg     float64
	HachureGap          float64
	DisableMultiStroke  bool
}

// DefaultRoughOptions returns standard hand-drawn sketch options.
func DefaultRoughOptions() RoughOptions {
	return RoughOptions{
		Roughness:           1.0,
		Bowing:              1.0,
		MaxRandomnessOffset: 2.0,
		CurveStepCount:      10,
		HachureAngleDeg:     -41.0,
		HachureGap:          7.5,
		DisableMultiStroke:  false,
	}
}

// LightRoughOptions returns refined sketch parameters for sticky notes and cards.
func LightRoughOptions() RoughOptions {
	o := DefaultRoughOptions()
	o.Roughness = 0.65
	o.Bowing = 0.75
	o.MaxRandomnessOffset = 1.4
	o.HachureGap = 9.0
	return o
}

// ContainerRoughOptions returns gentle hand-drawn parameters for frames and containers.
func ContainerRoughOptions() RoughOptions {
	o := DefaultRoughOptions()
	o.Roughness = 0.85
	o.Bowing = 0.7
	o.MaxRandomnessOffset = 1.8
	o.HachureGap = 11.0
	return o
}

// RoughSingleLine generates one hand-drawn cubic Bezier line segment between a and b.
func RoughSingleLine(a, b geom.Point2, opts RoughOptions, rng *RoughRng, overlay bool) CubicSegment {
	dx := b.X - a.X
	dy := b.Y - a.Y
	length := math.Sqrt(dx*dx + dy*dy)
	if length <= 1e-6 {
		return CubicSegment{P0: a, C1: a, C2: b, P3: b}
	}

	var roughnessGain float64
	switch {
	case length < 200.0:
		roughnessGain = 1.0
	case length > 500.0:
		roughnessGain = 0.4
	default:
		roughnessGain = -0.0016668*length + 1.233334
	}
	effRoughness := opts.Roughness * roughnessGain

	offset := opts.MaxRandomnessOffset
	if offset*offset*100.0 > length*length {
		offset = length / 10.0
	}
	halfOffset := offset * 0.5
	endJitter := offset
	if overlay {
		endJitter = halfOffset
	}

	divergePoint := 0.2 + rng.NextF64()*0.2
	midDispX := opts.Bowing * opts.MaxRandomnessOffset * dy / 200.0
	midDispY := opts.Bowing * opts.MaxRandomnessOffset * (-dx) / 200.0
	midX := rng.OffsetOpt(midDispX, effRoughness)
	midY := rng.OffsetOpt(midDispY, effRoughness)

	p0 := geom.Point2{X: a.X + rng.OffsetOpt(endJitter, effRoughness), Y: a.Y + rng.OffsetOpt(endJitter, effRoughness)}
	p3 := geom.Point2{X: b.X + rng.OffsetOpt(endJitter, effRoughness), Y: b.Y + rng.OffsetOpt(endJitter, effRoughness)}
	c1 := geom.Point2{
		X: midX + a.X + dx*divergePoint + rng.OffsetOpt(halfOffset, effRoughness),
		Y: midY + a.Y + dy*divergePoint + rng.OffsetOpt(halfOffset, effRoughness),
	}
	c2 := geom.Point2{
		X: midX + a.X + dx*(0.5+divergePoint*0.5) + rng.OffsetOpt(halfOffset, effRoughness),
		Y: midY + a.Y + dy*(0.5+divergePoint*0.5) + rng.OffsetOpt(halfOffset, effRoughness),
	}
	return CubicSegment{P0: p0, C1: c1, C2: c2, P3: p3}
}

// DoubleLine generates 2 slightly offset cubic Bezier passes between a and b.
func DoubleLine(a, b geom.Point2, opts RoughOptions, rng *RoughRng) []CubicSegment {
	first := RoughSingleLine(a, b, opts, rng, false)
	if opts.DisableMultiStroke {
		return []CubicSegment{first}
	}
	second := RoughSingleLine(a, b, opts, rng, true)
	return []CubicSegment{first, second}
}

// RoughPolygon generates rough double-stroke segments along a polygon's edges.
func RoughPolygon(vertices []geom.Point2, closed bool, opts RoughOptions, rng *RoughRng) []CubicSegment {
	if len(vertices) < 2 {
		return nil
	}
	edgeCount := len(vertices) - 1
	if closed {
		edgeCount = len(vertices)
	}
	mult := 2
	if opts.DisableMultiStroke {
		mult = 1
	}
	out := make([]CubicSegment, 0, edgeCount*mult)
	for i := 0; i < edgeCount; i++ {
		a := vertices[i]
		b := vertices[(i+1)%len(vertices)]
		out = append(out, DoubleLine(a, b, opts, rng)...)
	}
	return out
}

// RoughRect generates rough double-stroke segments for an axis-aligned rectangle.
func RoughRect(rect geom.Rect2, opts RoughOptions, rng *RoughRng) []CubicSegment {
	corners := []geom.Point2{
		{X: rect.X, Y: rect.Y},
		{X: rect.Right(), Y: rect.Y},
		{X: rect.Right(), Y: rect.Bottom()},
		{X: rect.X, Y: rect.Bottom()},
	}
	return RoughPolygon(corners, true, opts, rng)
}

// RoughRoundedRect generates rough double-stroke segments for a rounded rectangle.
func RoughRoundedRect(rect geom.Rect2, radius float64, opts RoughOptions, rng *RoughRng) []CubicSegment {
	maxR := math.Max(0.0, math.Min(rect.W*0.5, rect.H*0.5))
	r := 0.0
	if isFinite(radius) {
		r = math.Max(0.0, math.Min(radius, maxR))
	}
	if r <= 2.5 {
		return RoughRect(rect, opts, rng)
	}

	x0, y0 := rect.X, rect.Y
	x1, y1 := rect.Right(), rect.Bottom()
	k := 0.5522847498 * r

	out := make([]CubicSegment, 0, 16)
	if x1-x0 > 2.0*r+1.0 {
		out = append(out, DoubleLine(geom.Point2{X: x0 + r, Y: y0}, geom.Point2{X: x1 - r, Y: y0}, opts, rng)...)
		out = append(out, DoubleLine(geom.Point2{X: x1 - r, Y: y1}, geom.Point2{X: x0 + r, Y: y1}, opts, rng)...)
	}
	if y1-y0 > 2.0*r+1.0 {
		out = append(out, DoubleLine(geom.Point2{X: x1, Y: y0 + r}, geom.Point2{X: x1, Y: y1 - r}, opts, rng)...)
		out = append(out, DoubleLine(geom.Point2{X: x0, Y: y1 - r}, geom.Point2{X: x0, Y: y0 + r}, opts, rng)...)
	}

	corners := [4]CubicSegment{
		{P0: geom.Point2{X: x1 - r, Y: y0}, C1: geom.Point2{X: x1 - r + k, Y: y0}, C2: geom.Point2{X: x1, Y: y0 + r - k}, P3: geom.Point2{X: x1, Y: y0 + r}},
		{P0: geom.Point2{X: x1, Y: y1 - r}, C1: geom.Point2{X: x1, Y: y1 - r + k}, C2: geom.Point2{X: x1 - r + k, Y: y1}, P3: geom.Point2{X: x1 - r, Y: y1}},
		{P0: geom.Point2{X: x0 + r, Y: y1}, C1: geom.Point2{X: x0 + r - k, Y: y1}, C2: geom.Point2{X: x0, Y: y1 - r + k}, P3: geom.Point2{X: x0, Y: y1 - r}},
		{P0: geom.Point2{X: x0, Y: y0 + r}, C1: geom.Point2{X: x0, Y: y0 + r - k}, C2: geom.Point2{X: x0 + r - k, Y: y0}, P3: geom.Point2{X: x0 + r, Y: y0}},
	}
	passes := 2
	if opts.DisableMultiStroke {
		passes = 1
	}
	jitter := math.Min(opts.MaxRandomnessOffset*0.45, r*0.12)
	for _, seg := range corners {
		for pass := 0; pass < passes; pass++ {
			scale := 1.0
			if pass > 0 {
				scale = 0.6
			}
			out = append(out, PerturbCubic(seg, jitter*scale, opts.Roughness, rng))
		}
	}
	return out
}

// RoughDiamond generates rough double-stroke segments for a diamond inscribed in rect.
func RoughDiamond(rect geom.Rect2, opts RoughOptions, rng *RoughRng) []CubicSegment {
	c := rect.Center()
	verts := []geom.Point2{
		{X: c.X, Y: rect.Y},
		{X: rect.Right(), Y: c.Y},
		{X: c.X, Y: rect.Bottom()},
		{X: rect.X, Y: c.Y},
	}
	return RoughPolygon(verts, true, opts, rng)
}

// RoughTriangle generates rough double-stroke segments for an upright triangle in rect.
func RoughTriangle(rect geom.Rect2, opts RoughOptions, rng *RoughRng) []CubicSegment {
	c := rect.Center()
	verts := []geom.Point2{
		{X: c.X, Y: rect.Y},
		{X: rect.Right(), Y: rect.Bottom()},
		{X: rect.X, Y: rect.Bottom()},
	}
	return RoughPolygon(verts, true, opts, rng)
}

// RoughEllipse generates a 2-pass perturbed loop for an ellipse centered at (cx, cy).
func RoughEllipse(cx, cy, rx, ry float64, opts RoughOptions, rng *RoughRng) [][]CubicSegment {
	rx = math.Abs(rx)
	ry = math.Abs(ry)
	if rx <= 0.5 || ry <= 0.5 {
		return nil
	}
	steps := opts.CurveStepCount
	if steps < 8 {
		steps = 8
	}
	tau := 2.0 * math.Pi
	increment := tau / float64(steps)
	rxJitter := math.Min(rx*0.04, opts.MaxRandomnessOffset*1.1)
	ryJitter := math.Min(ry*0.04, opts.MaxRandomnessOffset*1.1)
	passes := 2
	if opts.DisableMultiStroke {
		passes = 1
	}

	out := make([][]CubicSegment, 0, passes)
	for pass := 0; pass < passes; pass++ {
		scale := 1.0
		overlap := increment * 0.45
		if pass > 0 {
			scale = 0.72
			overlap = increment * 0.25
		}
		startAngle := rng.Offset(-0.18, 0.18, opts.Roughness)
		pts := make([]geom.Point2, 0, steps+3)
		angle := startAngle
		for i := 0; i <= steps; i++ {
			x := cx + (rx+rng.OffsetOpt(rxJitter*scale, opts.Roughness))*math.Cos(angle) + rng.OffsetOpt(opts.MaxRandomnessOffset*0.35*scale, opts.Roughness)
			y := cy + (ry+rng.OffsetOpt(ryJitter*scale, opts.Roughness))*math.Sin(angle) + rng.OffsetOpt(opts.MaxRandomnessOffset*0.35*scale, opts.Roughness)
			pts = append(pts, geom.Point2{X: x, Y: y})
			angle += increment
		}
		endAngle := startAngle + tau + overlap
		pts = append(pts, geom.Point2{
			X: cx + (rx+rng.OffsetOpt(rxJitter*scale, opts.Roughness))*math.Cos(endAngle),
			Y: cy + (ry+rng.OffsetOpt(ryJitter*scale, opts.Roughness))*math.Sin(endAngle),
		})
		segs := CatmullRomCubics(pts, 0.55)
		if len(segs) > 0 {
			out = append(out, segs)
		}
	}
	return out
}

// RoughPolyline generates 2 continuous rough passes along an open polyline.
func RoughPolyline(points []geom.Point2, opts RoughOptions, rng *RoughRng) [][]CubicSegment {
	if len(points) < 2 {
		return nil
	}
	passes := 2
	if opts.DisableMultiStroke {
		passes = 1
	}
	out := make([][]CubicSegment, 0, passes)
	for pass := 0; pass < passes; pass++ {
		overlay := pass > 0
		chain := make([]CubicSegment, 0, len(points)-1)
		for i := 0; i < len(points)-1; i++ {
			chain = append(chain, RoughSingleLine(points[i], points[i+1], opts, rng, overlay))
		}
		out = append(out, chain)
	}
	return out
}

// RoughCubics generates 2 continuous rough passes perturbing an existing cubic chain.
func RoughCubics(segs []CubicSegment, opts RoughOptions, rng *RoughRng) [][]CubicSegment {
	if len(segs) == 0 {
		return nil
	}
	passes := 2
	if opts.DisableMultiStroke {
		passes = 1
	}
	out := make([][]CubicSegment, 0, passes)
	for pass := 0; pass < passes; pass++ {
		scale := 1.0
		if pass > 0 {
			scale = 0.65
		}
		chain := make([]CubicSegment, 0, len(segs))
		var hasPrev bool
		var prevEnd geom.Point2
		for _, seg := range segs {
			chord := seg.P0.Distance(seg.P3)
			jitter := math.Min(opts.MaxRandomnessOffset*0.85*scale, chord*0.08)
			perturbed := PerturbCubic(seg, jitter, opts.Roughness, rng)
			if hasPrev {
				perturbed.P0 = prevEnd
			}
			prevEnd = perturbed.P3
			hasPrev = true
			chain = append(chain, perturbed)
		}
		out = append(out, chain)
	}
	return out
}

// TrimCubicChain progressively trims a chain of cubic Bezier segments to arc-length fraction t in [0, 1].
func TrimCubicChain(segs []CubicSegment, t float64) []CubicSegment {
	clamped := clamp01(t)
	if len(segs) == 0 || clamped <= 0.0 {
		return nil
	}
	if clamped >= 1.0 {
		res := make([]CubicSegment, len(segs))
		copy(res, segs)
		return res
	}
	lengths := make([]float64, len(segs))
	total := 0.0
	for i, s := range segs {
		lengths[i] = s.ApproxLength()
		total += lengths[i]
	}
	if total <= 1e-6 {
		res := make([]CubicSegment, len(segs))
		copy(res, segs)
		return res
	}
	target := clamped * total
	out := make([]CubicSegment, 0, len(segs))
	acc := 0.0
	for i, seg := range segs {
		length := lengths[i]
		if acc+length < target && i+1 < len(segs) {
			out = append(out, seg)
			acc += length
		} else {
			localT := 1.0
			if length > 1e-9 {
				localT = clamp01((target - acc) / length)
			}
			if localT > 1e-6 {
				out = append(out, seg.SplitPrefix(localT))
			}
			break
		}
	}
	return out
}

// RoughHachureFill generates angled parallel hand-drawn hachure lines clipped to a closed polygon.
func RoughHachureFill(polygon []geom.Point2, opts RoughOptions, rng *RoughRng) []CubicSegment {
	if len(polygon) < 3 {
		return nil
	}
	gap := math.Max(opts.HachureGap, 2.0)
	rad := opts.HachureAngleDeg * math.Pi / 180.0
	sinA, cosA := math.Sin(rad), math.Cos(rad)

	rotated := make([]geom.Point2, len(polygon))
	minY := math.Inf(1)
	maxY := math.Inf(-1)
	for i, p := range polygon {
		rx := p.X*cosA + p.Y*sinA
		ry := -p.X*sinA + p.Y*cosA
		rotated[i] = geom.Point2{X: rx, Y: ry}
		if ry < minY {
			minY = ry
		}
		if ry > maxY {
			maxY = ry
		}
	}
	if !isFinite(minY) || !isFinite(maxY) || maxY-minY < 1.0 {
		return nil
	}

	hachureOpts := opts
	hachureOpts.Roughness = opts.Roughness * 0.75
	hachureOpts.Bowing = opts.Bowing * 0.5
	hachureOpts.MaxRandomnessOffset = math.Min(opts.MaxRandomnessOffset*0.6, 1.2)
	hachureOpts.DisableMultiStroke = true

	var out []CubicSegment
	var intersections []float64
	y := minY + gap*0.5
	const maxLines = 160
	for count := 0; y < maxY && count < maxLines; count++ {
		intersections = intersections[:0]
		for i := 0; i < len(rotated); i++ {
			a := rotated[i]
			b := rotated[(i+1)%len(rotated)]
			if (a.Y <= y && b.Y > y) || (b.Y <= y && a.Y > y) {
				t := (y - a.Y) / (b.Y - a.Y)
				intersections = append(intersections, a.X+t*(b.X-a.X))
			}
		}
		sort.Float64s(intersections)
		for j := 0; j+1 < len(intersections); j += 2 {
			x0, x1 := intersections[j], intersections[j+1]
			if x1-x0 < 2.0 {
				continue
			}
			p0 := geom.Point2{X: x0*cosA - y*sinA, Y: x0*sinA + y*cosA}
			p1 := geom.Point2{X: x1*cosA - y*sinA, Y: x1*sinA + y*cosA}
			out = append(out, RoughSingleLine(p0, p1, hachureOpts, rng, false))
		}
		y += gap
	}
	return out
}

// EllipsePolygon samples a closed polygon approximating an ellipse.
func EllipsePolygon(cx, cy, rx, ry float64, steps int) []geom.Point2 {
	if steps < 12 {
		steps = 12
	}
	tau := 2.0 * math.Pi
	out := make([]geom.Point2, steps)
	for i := 0; i < steps; i++ {
		a := float64(i) * tau / float64(steps)
		out[i] = geom.Point2{X: cx + rx*math.Cos(a), Y: cy + ry*math.Sin(a)}
	}
	return out
}

// RoundedRectPolygon samples a closed polygon approximating a rounded rectangle.
func RoundedRectPolygon(rect geom.Rect2, radius float64) []geom.Point2 {
	maxR := math.Max(0.0, math.Min(rect.W*0.5, rect.H*0.5))
	r := 0.0
	if isFinite(radius) {
		r = math.Max(0.0, math.Min(radius, maxR))
	}
	if r <= 2.5 {
		return []geom.Point2{
			{X: rect.X, Y: rect.Y},
			{X: rect.Right(), Y: rect.Y},
			{X: rect.Right(), Y: rect.Bottom()},
			{X: rect.X, Y: rect.Bottom()},
		}
	}
	inset := r * 0.3
	return []geom.Point2{
		{X: rect.X + r, Y: rect.Y},
		{X: rect.Right() - r, Y: rect.Y},
		{X: rect.Right() - inset, Y: rect.Y + inset},
		{X: rect.Right(), Y: rect.Y + r},
		{X: rect.Right(), Y: rect.Bottom() - r},
		{X: rect.Right() - inset, Y: rect.Bottom() - inset},
		{X: rect.Right() - r, Y: rect.Bottom()},
		{X: rect.X + r, Y: rect.Bottom()},
		{X: rect.X + inset, Y: rect.Bottom() - inset},
		{X: rect.X, Y: rect.Bottom() - r},
		{X: rect.X, Y: rect.Y + r},
		{X: rect.X + inset, Y: rect.Y + inset},
	}
}

// PerturbCubic perturbs a cubic Bezier segment's control points with bounded roughness jitter.
func PerturbCubic(seg CubicSegment, jitter, roughness float64, rng *RoughRng) CubicSegment {
	pt := func(p geom.Point2, scale float64) geom.Point2 {
		return geom.Point2{
			X: p.X + rng.OffsetOpt(jitter*scale, roughness),
			Y: p.Y + rng.OffsetOpt(jitter*scale, roughness),
		}
	}
	return CubicSegment{
		P0: pt(seg.P0, 0.7),
		C1: pt(seg.C1, 1.0),
		C2: pt(seg.C2, 1.0),
		P3: pt(seg.P3, 0.7),
	}
}

func clamp01(t float64) float64 {
	if t < 0.0 {
		return 0.0
	}
	if t > 1.0 {
		return 1.0
	}
	return t
}
