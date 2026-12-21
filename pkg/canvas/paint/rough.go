package paint

import (
	"math"
	"sort"
	"vibevalley.dev/vibevalley/pkg/canvas"

	"github.com/egoist/mygo/ui"
)

// RoughRng is a deterministic SplitMix64 PRNG for flicker-free hand-drawn stroke generation.
type RoughRng struct {
	state uint64
}

// SeedFromID computes a deterministic FNV-1a 64-bit seed from an element ID string.
func SeedFromID(id string) uint64 {
	var hash uint64 = 0xcbf29ce484222325
	for i := 0; i < len(id); i++ {
		hash ^= uint64(id[i])
		hash *= 0x00000100000001b3
	}
	return hash
}

// NewRoughRng creates a PRNG with the given 64-bit seed.
func NewRoughRng(seed uint64) RoughRng {
	return RoughRng{state: seed}
}

// RoughRngFromID creates a deterministic PRNG seeded from an element ID.
func RoughRngFromID(id string) RoughRng {
	return NewRoughRng(SeedFromID(id))
}

// NextU64 advances SplitMix64 and returns the next pseudo-random uint64.
func (r *RoughRng) NextU64() uint64 {
	r.state += 0x9e3779b97f4a7c15
	z := r.state
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// NextF64 returns a uniform float64 in [0.0, 1.0).
func (r *RoughRng) NextF64() float64 {
	return float64(r.NextU64()>>11) * (1.0 / float64(uint64(1)<<53))
}

// Range returns a uniform float64 in [min, max).
func (r *RoughRng) Range(min, max float64) float64 {
	return min + (max-min)*r.NextF64()
}

// Offset returns a roughness-scaled random offset in [roughness*min, roughness*max).
func (r *RoughRng) Offset(min, max, roughness float64) float64 {
	return roughness * r.Range(min, max)
}

// OffsetOpt returns a symmetric roughness-scaled random offset in [-x*roughness, x*roughness).
func (r *RoughRng) OffsetOpt(x, roughness float64) float64 {
	return r.Offset(-x, x, roughness)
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

// DefaultRoughOptions returns standard sketch parameters.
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

// LightRoughOptions returns subtle sketch parameters for cards and sticky notes.
func LightRoughOptions() RoughOptions {
	o := DefaultRoughOptions()
	o.Roughness = 0.65
	o.Bowing = 0.75
	o.MaxRandomnessOffset = 1.4
	o.HachureGap = 9.0
	return o
}

// ContainerRoughOptions returns gentle hand-drawn parameters for containers/frames.
func ContainerRoughOptions() RoughOptions {
	o := DefaultRoughOptions()
	o.Roughness = 0.85
	o.Bowing = 0.7
	o.MaxRandomnessOffset = 1.8
	o.HachureGap = 11.0
	return o
}

// RoughSingleLine generates one hand-drawn cubic Bezier line segment between a and b.
func RoughSingleLine(a, b canvas.Point2, opts RoughOptions, rng *RoughRng, overlay bool) canvas.CubicSegment {
	dx := b.X - a.X
	dy := b.Y - a.Y
	length := math.Sqrt(dx*dx + dy*dy)
	if length <= 1e-6 {
		return canvas.CubicSegment{P0: a, C1: a, C2: b, P3: b}
	}
	roughnessGain := 1.0
	if length > 500.0 {
		roughnessGain = 0.4
	} else if length >= 200.0 {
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

	p0 := canvas.Point2{
		X: a.X + rng.OffsetOpt(endJitter, effRoughness),
		Y: a.Y + rng.OffsetOpt(endJitter, effRoughness),
	}
	p3 := canvas.Point2{
		X: b.X + rng.OffsetOpt(endJitter, effRoughness),
		Y: b.Y + rng.OffsetOpt(endJitter, effRoughness),
	}
	c1 := canvas.Point2{
		X: midX + a.X + dx*divergePoint + rng.OffsetOpt(halfOffset, effRoughness),
		Y: midY + a.Y + dy*divergePoint + rng.OffsetOpt(halfOffset, effRoughness),
	}
	c2 := canvas.Point2{
		X: midX + a.X + dx*(0.5+divergePoint*0.5) + rng.OffsetOpt(halfOffset, effRoughness),
		Y: midY + a.Y + dy*(0.5+divergePoint*0.5) + rng.OffsetOpt(halfOffset, effRoughness),
	}
	return canvas.CubicSegment{P0: p0, C1: c1, C2: c2, P3: p3}
}

// DoubleLine generates 2 slightly offset cubic Bezier passes between a and b.
func DoubleLine(a, b canvas.Point2, opts RoughOptions, rng *RoughRng) []canvas.CubicSegment {
	first := RoughSingleLine(a, b, opts, rng, false)
	if opts.DisableMultiStroke {
		return []canvas.CubicSegment{first}
	}
	second := RoughSingleLine(a, b, opts, rng, true)
	return []canvas.CubicSegment{first, second}
}

// RoughPolygon generates rough double-stroke segments along polygon edges.
func RoughPolygon(vertices []canvas.Point2, closed bool, opts RoughOptions, rng *RoughRng) []canvas.CubicSegment {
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
	out := make([]canvas.CubicSegment, 0, edgeCount*mult)
	for i := 0; i < edgeCount; i++ {
		a := vertices[i]
		b := vertices[(i+1)%len(vertices)]
		out = append(out, DoubleLine(a, b, opts, rng)...)
	}
	return out
}

// RoughRect generates rough double-stroke segments for an axis-aligned rectangle.
func RoughRect(rect canvas.Rect2, opts RoughOptions, rng *RoughRng) []canvas.CubicSegment {
	corners := []canvas.Point2{
		{X: rect.X, Y: rect.Y},
		{X: rect.Right(), Y: rect.Y},
		{X: rect.Right(), Y: rect.Bottom()},
		{X: rect.X, Y: rect.Bottom()},
	}
	return RoughPolygon(corners, true, opts, rng)
}

// RoughRoundedRect generates rough double-stroke segments for a rounded rectangle.
func RoughRoundedRect(rect canvas.Rect2, radius float64, opts RoughOptions, rng *RoughRng) []canvas.CubicSegment {
	maxR := math.Max(math.Min(rect.W*0.5, rect.H*0.5), 0.0)
	r := 0.0
	if isFinite(radius) {
		r = clampF64(radius, 0, maxR)
	}
	if r <= 2.5 {
		return RoughRect(rect, opts, rng)
	}

	x0, y0 := rect.X, rect.Y
	x1, y1 := rect.Right(), rect.Bottom()
	k := 0.5522847498 * r

	out := make([]canvas.CubicSegment, 0, 16)
	if x1-x0 > 2.0*r+1.0 {
		out = append(out, DoubleLine(canvas.Point2{X: x0 + r, Y: y0}, canvas.Point2{X: x1 - r, Y: y0}, opts, rng)...)
		out = append(out, DoubleLine(canvas.Point2{X: x1 - r, Y: y1}, canvas.Point2{X: x0 + r, Y: y1}, opts, rng)...)
	}
	if y1-y0 > 2.0*r+1.0 {
		out = append(out, DoubleLine(canvas.Point2{X: x1, Y: y0 + r}, canvas.Point2{X: x1, Y: y1 - r}, opts, rng)...)
		out = append(out, DoubleLine(canvas.Point2{X: x0, Y: y1 - r}, canvas.Point2{X: x0, Y: y0 + r}, opts, rng)...)
	}

	corners := [4]canvas.CubicSegment{
		{P0: canvas.Point2{X: x1 - r, Y: y0}, C1: canvas.Point2{X: x1 - r + k, Y: y0}, C2: canvas.Point2{X: x1, Y: y0 + r - k}, P3: canvas.Point2{X: x1, Y: y0 + r}},
		{P0: canvas.Point2{X: x1, Y: y1 - r}, C1: canvas.Point2{X: x1, Y: y1 - r + k}, C2: canvas.Point2{X: x1 - r + k, Y: y1}, P3: canvas.Point2{X: x1 - r, Y: y1}},
		{P0: canvas.Point2{X: x0 + r, Y: y1}, C1: canvas.Point2{X: x0 + r - k, Y: y1}, C2: canvas.Point2{X: x0, Y: y1 - r + k}, P3: canvas.Point2{X: x0, Y: y1 - r}},
		{P0: canvas.Point2{X: x0, Y: y0 + r}, C1: canvas.Point2{X: x0, Y: y0 + r - k}, C2: canvas.Point2{X: x0 + r - k, Y: y0}, P3: canvas.Point2{X: x0 + r, Y: y0}},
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
func RoughDiamond(rect canvas.Rect2, opts RoughOptions, rng *RoughRng) []canvas.CubicSegment {
	c := rect.Center()
	verts := []canvas.Point2{
		{X: c.X, Y: rect.Y},
		{X: rect.Right(), Y: c.Y},
		{X: c.X, Y: rect.Bottom()},
		{X: rect.X, Y: c.Y},
	}
	return RoughPolygon(verts, true, opts, rng)
}

// RoughTriangle generates rough double-stroke segments for an upright triangle inscribed in rect.
func RoughTriangle(rect canvas.Rect2, opts RoughOptions, rng *RoughRng) []canvas.CubicSegment {
	c := rect.Center()
	verts := []canvas.Point2{
		{X: c.X, Y: rect.Y},
		{X: rect.Right(), Y: rect.Bottom()},
		{X: rect.X, Y: rect.Bottom()},
	}
	return RoughPolygon(verts, true, opts, rng)
}

// RoughEllipse generates a 2-pass perturbed loop for an ellipse centered at (cx, cy).
func RoughEllipse(cx, cy, rx, ry float64, opts RoughOptions, rng *RoughRng) [][]canvas.CubicSegment {
	rx = math.Abs(rx)
	ry = math.Abs(ry)
	if rx <= 0.5 || ry <= 0.5 {
		return nil
	}
	steps := max(opts.CurveStepCount, 8)
	tau := 2.0 * math.Pi
	increment := tau / float64(steps)
	rxJitter := math.Min(rx*0.04, opts.MaxRandomnessOffset*1.1)
	ryJitter := math.Min(ry*0.04, opts.MaxRandomnessOffset*1.1)
	passes := 2
	if opts.DisableMultiStroke {
		passes = 1
	}

	out := make([][]canvas.CubicSegment, 0, passes)
	for pass := 0; pass < passes; pass++ {
		scale := 1.0
		overlap := increment * 0.45
		if pass > 0 {
			scale = 0.72
			overlap = increment * 0.25
		}
		startAngle := rng.Offset(-0.18, 0.18, opts.Roughness)
		pts := make([]canvas.Point2, 0, steps+3)
		angle := startAngle
		for i := 0; i <= steps; i++ {
			x := cx + (rx+rng.OffsetOpt(rxJitter*scale, opts.Roughness))*math.Cos(angle) + rng.OffsetOpt(opts.MaxRandomnessOffset*0.35*scale, opts.Roughness)
			y := cy + (ry+rng.OffsetOpt(ryJitter*scale, opts.Roughness))*math.Sin(angle) + rng.OffsetOpt(opts.MaxRandomnessOffset*0.35*scale, opts.Roughness)
			pts = append(pts, canvas.Point2{X: x, Y: y})
			angle += increment
		}
		endAngle := startAngle + tau + overlap
		pts = append(pts, canvas.Point2{
			X: cx + (rx+rng.OffsetOpt(rxJitter*scale, opts.Roughness))*math.Cos(endAngle),
			Y: cy + (ry+rng.OffsetOpt(ryJitter*scale, opts.Roughness))*math.Sin(endAngle),
		})
		segs := canvas.CatmullRomCubics(pts, 0.55)
		if len(segs) > 0 {
			out = append(out, segs)
		}
	}
	return out
}

// RoughPolyline generates 2 continuous rough passes along an open polyline.
func RoughPolyline(points []canvas.Point2, opts RoughOptions, rng *RoughRng) [][]canvas.CubicSegment {
	if len(points) < 2 {
		return nil
	}
	passes := 2
	if opts.DisableMultiStroke {
		passes = 1
	}
	out := make([][]canvas.CubicSegment, 0, passes)
	for pass := 0; pass < passes; pass++ {
		overlay := pass > 0
		chain := make([]canvas.CubicSegment, 0, len(points)-1)
		for i := 0; i+1 < len(points); i++ {
			chain = append(chain, RoughSingleLine(points[i], points[i+1], opts, rng, overlay))
		}
		out = append(out, chain)
	}
	return out
}

// RoughCubics generates 2 continuous rough passes perturbing an existing cubic Bezier chain.
func RoughCubics(segs []canvas.CubicSegment, opts RoughOptions, rng *RoughRng) [][]canvas.CubicSegment {
	if len(segs) == 0 {
		return nil
	}
	passes := 2
	if opts.DisableMultiStroke {
		passes = 1
	}
	out := make([][]canvas.CubicSegment, 0, passes)
	for pass := 0; pass < passes; pass++ {
		scale := 1.0
		if pass > 0 {
			scale = 0.65
		}
		chain := make([]canvas.CubicSegment, 0, len(segs))
		var prevEnd *canvas.Point2
		for _, seg := range segs {
			chord := seg.P0.Distance(seg.P3)
			jitter := math.Min(opts.MaxRandomnessOffset*0.85*scale, chord*0.08)
			perturbed := PerturbCubic(seg, jitter, opts.Roughness, rng)
			if prevEnd != nil {
				perturbed.P0 = *prevEnd
			}
			end := perturbed.P3
			prevEnd = &end
			chain = append(chain, perturbed)
		}
		out = append(out, chain)
	}
	return out
}

// TrimCubicChain progressively trims a chain of cubic Bezier segments to normalized arc-length t in [0, 1].
func TrimCubicChain(segs []canvas.CubicSegment, t float64) []canvas.CubicSegment {
	clamped := clampF64(t, 0, 1)
	if len(segs) == 0 || clamped <= 0 {
		return nil
	}
	if clamped >= 1 {
		return append([]canvas.CubicSegment(nil), segs...)
	}
	lengths := make([]float64, len(segs))
	total := 0.0
	for i, s := range segs {
		l := s.ApproxLength()
		lengths[i] = l
		total += l
	}
	if total <= 1e-6 {
		return append([]canvas.CubicSegment(nil), segs...)
	}
	target := clamped * total
	out := make([]canvas.CubicSegment, 0, len(segs))
	acc := 0.0
	for idx, seg := range segs {
		l := lengths[idx]
		if acc+l < target && idx+1 < len(segs) {
			out = append(out, seg)
			acc += l
		} else {
			localT := 1.0
			if l > 1e-9 {
				localT = clampF64((target-acc)/l, 0, 1)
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
func RoughHachureFill(polygon []canvas.Point2, opts RoughOptions, rng *RoughRng) []canvas.CubicSegment {
	if len(polygon) < 3 {
		return nil
	}
	gap := math.Max(opts.HachureGap, 2.0)
	rad := opts.HachureAngleDeg * math.Pi / 180.0
	sin, cos := math.Sincos(rad)

	rotated := make([]canvas.Point2, len(polygon))
	minY, maxY := math.Inf(1), math.Inf(-1)
	for i, p := range polygon {
		ry := -p.X*sin + p.Y*cos
		rotated[i] = canvas.Point2{X: p.X*cos + p.Y*sin, Y: ry}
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

	var out []canvas.CubicSegment
	var intersections []float64
	y := minY + gap*0.5
	for count := 0; y < maxY && count < 160; count++ {
		intersections = intersections[:0]
		for i := range rotated {
			a := rotated[i]
			b := rotated[(i+1)%len(rotated)]
			if (a.Y <= y && b.Y > y) || (b.Y <= y && a.Y > y) {
				t := (y - a.Y) / (b.Y - a.Y)
				intersections = append(intersections, a.X+t*(b.X-a.X))
			}
		}
		sort.Float64s(intersections)
		for i := 0; i+1 < len(intersections); i += 2 {
			x0, x1 := intersections[i], intersections[i+1]
			if x1-x0 < 2.0 {
				continue
			}
			p0 := canvas.Point2{X: x0*cos - y*sin, Y: x0*sin + y*cos}
			p1 := canvas.Point2{X: x1*cos - y*sin, Y: x1*sin + y*cos}
			out = append(out, RoughSingleLine(p0, p1, hachureOpts, rng, false))
		}
		y += gap
	}
	return out
}

// EllipsePolygon samples a closed polygon approximating an ellipse.
func EllipsePolygon(cx, cy, rx, ry float64, steps int) []canvas.Point2 {
	n := max(steps, 12)
	out := make([]canvas.Point2, n)
	for i := range n {
		a := float64(i) * (2.0 * math.Pi) / float64(n)
		out[i] = canvas.Point2{X: cx + rx*math.Cos(a), Y: cy + ry*math.Sin(a)}
	}
	return out
}

// RoundedRectPolygon samples a closed polygon approximating a rounded rectangle.
func RoundedRectPolygon(rect canvas.Rect2, radius float64) []canvas.Point2 {
	maxR := math.Max(math.Min(rect.W*0.5, rect.H*0.5), 0.0)
	r := 0.0
	if isFinite(radius) {
		r = clampF64(radius, 0, maxR)
	}
	if r <= 2.5 {
		return []canvas.Point2{
			{X: rect.X, Y: rect.Y},
			{X: rect.Right(), Y: rect.Y},
			{X: rect.Right(), Y: rect.Bottom()},
			{X: rect.X, Y: rect.Bottom()},
		}
	}
	inset := r * 0.3
	return []canvas.Point2{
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
func PerturbCubic(seg canvas.CubicSegment, jitter, roughness float64, rng *RoughRng) canvas.CubicSegment {
	pt := func(p canvas.Point2, scale float64) canvas.Point2 {
		return canvas.Point2{
			X: p.X + rng.OffsetOpt(jitter*scale, roughness),
			Y: p.Y + rng.OffsetOpt(jitter*scale, roughness),
		}
	}
	return canvas.CubicSegment{
		P0: pt(seg.P0, 0.7),
		C1: pt(seg.C1, 1.0),
		C2: pt(seg.C2, 1.0),
		P3: pt(seg.P3, 0.7),
	}
}

// RoughArrowPaths holds generated rough arrow shaft passes and arrowhead strokes/loops.
type RoughArrowPaths struct {
	ShaftPasses      [][]canvas.CubicSegment
	StartHeadStrokes []canvas.CubicSegment
	StartHeadLoops   [][]canvas.CubicSegment
	EndHeadStrokes   []canvas.CubicSegment
	EndHeadLoops     [][]canvas.CubicSegment
}

// RoughArrow generates progressive rough shaft passes and hand-drawn arrowheads.
func RoughArrow(geom *canvas.ArrowGeometry, startHead, endHead canvas.ArrowHead, headScale float64, revealT float32, opts RoughOptions, rng *RoughRng) RoughArrowPaths {
	rt := clampF32(revealT, 0, 1)
	var fullPasses [][]canvas.CubicSegment
	if geom.Shape.IsCubic {
		fullPasses = RoughCubics(geom.Shape.Cubics, opts, rng)
	} else {
		fullPasses = RoughPolyline(geom.Shape.Polyline, opts, rng)
	}
	var shaftPasses [][]canvas.CubicSegment
	if rt < 0.999 {
		for _, pass := range fullPasses {
			trimmed := TrimCubicChain(pass, float64(rt))
			if len(trimmed) > 0 {
				shaftPasses = append(shaftPasses, trimmed)
			}
		}
	} else {
		shaftPasses = fullPasses
	}

	headOpts := opts
	headOpts.Roughness = opts.Roughness * 0.85
	headOpts.Bowing = opts.Bowing * 0.6
	headOpts.MaxRandomnessOffset = math.Min(opts.MaxRandomnessOffset*0.65, 1.4)

	var startStrokes, endStrokes []canvas.CubicSegment
	var startLoops, endLoops [][]canvas.CubicSegment
	if h, ok := canvas.ArrowheadGeometry(geom.Start, geom.StartDir.Neg(), startHead, headScale); ok {
		startStrokes, startLoops = roughHeadShape(h, headOpts, rng)
	}
	if h, ok := canvas.ArrowheadGeometry(geom.End, geom.EndDir, endHead, headScale); ok {
		endStrokes, endLoops = roughHeadShape(h, headOpts, rng)
	}

	return RoughArrowPaths{
		ShaftPasses:      shaftPasses,
		StartHeadStrokes: startStrokes,
		StartHeadLoops:   startLoops,
		EndHeadStrokes:   endStrokes,
		EndHeadLoops:     endLoops,
	}
}

func roughHeadShape(shape canvas.HeadShape, opts RoughOptions, rng *RoughRng) ([]canvas.CubicSegment, [][]canvas.CubicSegment) {
	switch shape.Kind {
	case canvas.HeadTriangle:
		strokes := DoubleLine(shape.Triangle[0], shape.Triangle[1], opts, rng)
		strokes = append(strokes, DoubleLine(shape.Triangle[0], shape.Triangle[2], opts, rng)...)
		return strokes, nil
	case canvas.HeadDiamond:
		return RoughPolygon(shape.Diamond[:], true, opts, rng), nil
	case canvas.HeadCircle:
		return nil, RoughEllipse(shape.Center.X, shape.Center.Y, shape.Radius, shape.Radius, opts, rng)
	default:
		return nil, nil
	}
}

func traceRoughSegmentsPath(path *ui.Path, segs []canvas.CubicSegment) {
	for _, seg := range segs {
		path.MoveTo(float32(seg.P0.X), float32(seg.P0.Y))
		path.CubeTo(
			float32(seg.C1.X), float32(seg.C1.Y),
			float32(seg.C2.X), float32(seg.C2.Y),
			float32(seg.P3.X), float32(seg.P3.Y),
		)
	}
}

func traceRoughChainsPath(path *ui.Path, chains [][]canvas.CubicSegment) {
	for _, chain := range chains {
		if len(chain) == 0 {
			continue
		}
		path.MoveTo(float32(chain[0].P0.X), float32(chain[0].P0.Y))
		for _, seg := range chain {
			path.CubeTo(
				float32(seg.C1.X), float32(seg.C1.Y),
				float32(seg.C2.X), float32(seg.C2.Y),
				float32(seg.P3.X), float32(seg.P3.Y),
			)
		}
	}
}
