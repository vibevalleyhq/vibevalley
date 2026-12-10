package canvas

import (
	"math"
)

func TrimPolyline(points []Point2, t float64) []Point2 {
	clamped := clampF64(t, 0, 1)
	if len(points) == 0 || clamped <= 0 {
		return nil
	}
	if clamped >= 1 || len(points) < 2 {
		return append([]Point2(nil), points...)
	}
	lengths := make([]float64, len(points)-1)
	total := 0.0
	for i := 0; i+1 < len(points); i++ {
		l := points[i].Distance(points[i+1])
		lengths[i] = l
		total += l
	}
	if total <= 1e-6 {
		return append([]Point2(nil), points...)
	}
	target := clamped * total
	out := make([]Point2, 0, len(points))
	out = append(out, points[0])
	acc := 0.0
	for idx, l := range lengths {
		a, b := points[idx], points[idx+1]
		if acc+l < target && idx+1 < len(points)-1 {
			out = append(out, b)
			acc += l
		} else {
			localT := 1.0
			if l > 1e-9 {
				localT = clampF64((target-acc)/l, 0, 1)
			}
			out = append(out, Point2{X: a.X + (b.X-a.X)*localT, Y: a.Y + (b.Y-a.Y)*localT})
			break
		}
	}
	return out
}

// RouteShape represents a routed connector as either a polyline or a cubic Bezier chain.
type RouteShape struct {
	IsCubic  bool
	Polyline []Point2
	Cubics   []CubicSegment
}

// TrimRouteShape progressively trims a RouteShape to arc-length fraction t in [0, 1].
func TrimRouteShape(shape RouteShape, t float64) RouteShape {
	clamped := clampF64(t, 0, 1)
	if !shape.IsCubic {
		return RouteShape{IsCubic: false, Polyline: TrimPolyline(shape.Polyline, clamped)}
	}
	segs := shape.Cubics
	if len(segs) == 0 || clamped <= 0 {
		return RouteShape{IsCubic: true}
	}
	if clamped >= 1 {
		return RouteShape{IsCubic: true, Cubics: append([]CubicSegment(nil), segs...)}
	}
	lengths := make([]float64, len(segs))
	total := 0.0
	for i, s := range segs {
		l := s.ApproxLength()
		lengths[i] = l
		total += l
	}
	if total <= 1e-6 {
		return RouteShape{IsCubic: true, Cubics: append([]CubicSegment(nil), segs...)}
	}
	target := clamped * total
	out := make([]CubicSegment, 0, len(segs))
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
	return RouteShape{IsCubic: true, Cubics: out}
}

// TrimStrokePoints progressively trims freedraw StrokePoints along arc length t in [0, 1].
func TrimStrokePoints(points []StrokePoint, t float64) []StrokePoint {
	clamped := clampF64(t, 0, 1)
	if len(points) == 0 || clamped <= 0 {
		return nil
	}
	if clamped >= 1 || len(points) < 2 {
		return append([]StrokePoint(nil), points...)
	}
	lengths := make([]float64, len(points)-1)
	total := 0.0
	for i := 0; i+1 < len(points); i++ {
		l := points[i].Point2().Distance(points[i+1].Point2())
		lengths[i] = l
		total += l
	}
	if total <= 1e-6 {
		return append([]StrokePoint(nil), points...)
	}
	target := clamped * total
	out := make([]StrokePoint, 0, len(points))
	out = append(out, points[0])
	acc := 0.0
	for idx, l := range lengths {
		a, b := points[idx], points[idx+1]
		if acc+l < target && idx+1 < len(points)-1 {
			out = append(out, b)
			acc += l
		} else {
			localT := 1.0
			if l > 1e-9 {
				localT = clampF64((target-acc)/l, 0, 1)
			}
			out = append(out, StrokePoint{
				X:        a.X + (b.X-a.X)*localT,
				Y:        a.Y + (b.Y-a.Y)*localT,
				Pressure: a.Pressure + (b.Pressure-a.Pressure)*float32(localT),
			})
			break
		}
	}
	return out
}

// ProjectPointToPolyline projects pt onto points and returns normalized arc-length t in [0, 1].
func ProjectPointToPolyline(points []Point2, pt Point2) float64 {
	if len(points) < 2 {
		return 0.5
	}
	segLengths := make([]float64, len(points)-1)
	total := 0.0
	for i := 0; i+1 < len(points); i++ {
		l := points[i].Distance(points[i+1])
		segLengths[i] = l
		total += l
	}
	if total <= 1e-6 {
		return 0.5
	}
	bestDistSq := math.Inf(1)
	bestT := 0.5
	acc := 0.0
	for idx := 0; idx+1 < len(points); idx++ {
		a, b := points[idx], points[idx+1]
		ab := b.Sub(a)
		lenSq := ab.X*ab.X + ab.Y*ab.Y
		localT := 0.0
		if lenSq > 1e-9 {
			localT = clampF64(((pt.X-a.X)*ab.X+(pt.Y-a.Y)*ab.Y)/lenSq, 0, 1)
		}
		proj := Point2{X: a.X + ab.X*localT, Y: a.Y + ab.Y*localT}
		dSq := proj.DistanceSq(pt)
		if dSq < bestDistSq {
			bestDistSq = dSq
			bestT = (acc + segLengths[idx]*localT) / total
		}
		acc += segLengths[idx]
	}
	return clampF64(bestT, 0, 1)
}

// AutoAnchorSides selects facing anchor sides between two rectangles.
func AutoAnchorSides(from, to Rect2) (AnchorSide, AnchorSide) {
	fc := from.Center()
	tc := to.Center()
	dx := tc.X - fc.X
	dy := tc.Y - fc.Y
	if math.Abs(dx) >= math.Abs(dy) {
		if dx >= 0 {
			return AnchorE, AnchorW
		}
		return AnchorW, AnchorE
	}
	if dy >= 0 {
		return AnchorS, AnchorN
	}
	return AnchorN, AnchorS
}

// ResolveArrowEndpoints resolves start/end points and optional bound sides for an arrow.
func ResolveArrowEndpoints(from, to ArrowEndpoint, lookup map[ElementID]Rect2) (start Point2, fromSide *AnchorSide, end Point2, toSide *AnchorSide, ok bool) {
	var fromRect, toRect Rect2
	var expFrom, expTo *AnchorSide
	var fromFree, toFree *Point2

	if from.Bound {
		r, exists := lookup[from.ID]
		if !exists {
			return ZeroPoint, nil, ZeroPoint, nil, false
		}
		fromRect = r
		expFrom = from.Side
	} else {
		fromRect = Rect2{X: from.Point.X, Y: from.Point.Y}
		p := from.Point
		fromFree = &p
	}

	if to.Bound {
		r, exists := lookup[to.ID]
		if !exists {
			return ZeroPoint, nil, ZeroPoint, nil, false
		}
		toRect = r
		expTo = to.Side
	} else {
		toRect = Rect2{X: to.Point.X, Y: to.Point.Y}
		p := to.Point
		toFree = &p
	}

	autoFrom, autoTo := AutoAnchorSides(fromRect, toRect)
	fs := autoFrom
	if expFrom != nil {
		fs = *expFrom
	}
	ts := autoTo
	if expTo != nil {
		ts = *expTo
	}

	if fromFree != nil {
		start = *fromFree
	} else {
		start = AnchorPoint(fromRect, fs)
		s := fs
		fromSide = &s
	}
	if toFree != nil {
		end = *toFree
	} else {
		end = AnchorPoint(toRect, ts)
		s := ts
		toSide = &s
	}
	return start, fromSide, end, toSide, true
}

// ArrowGeometry holds the computed curve, endpoints, tangents, and label anchor of an arrow.
type ArrowGeometry struct {
	Shape    RouteShape
	Start    Point2
	End      Point2
	StartDir Vec2
	EndDir   Vec2
	LabelPos Point2
}

// SamplePoints flattens the arrow geometry into a polyline.
func (g *ArrowGeometry) SamplePoints() []Point2 {
	if !g.Shape.IsCubic {
		return append([]Point2(nil), g.Shape.Polyline...)
	}
	segs := g.Shape.Cubics
	out := make([]Point2, 0, len(segs)*16+1)
	for i, seg := range segs {
		s := seg.Sample(16)
		if i == 0 {
			out = append(out, s...)
		} else {
			out = append(out, s[1:]...)
		}
	}
	return out
}

// DistanceToPoint returns the minimum Euclidean distance from pt to the arrow curve.
func (g *ArrowGeometry) DistanceToPoint(pt Point2) float64 {
	return DistanceToPolyline(g.SamplePoints(), pt)
}

// SampleAtWithTangent returns the point and unit tangent at normalized arc length t in [0, 1].
func (g *ArrowGeometry) SampleAtWithTangent(t float64) (Point2, Vec2) {
	pts := g.SamplePoints()
	if len(pts) == 0 {
		return g.Start, Vec2{X: 1, Y: 0}
	}
	if len(pts) == 1 {
		return pts[0], Vec2{X: 1, Y: 0}
	}
	total := 0.0
	segLens := make([]float64, len(pts)-1)
	for i := 0; i+1 < len(pts); i++ {
		d := pts[i].Distance(pts[i+1])
		segLens[i] = d
		total += d
	}
	if total <= 1e-6 {
		return pts[0], Vec2{X: 1, Y: 0}
	}
	target := clampF64(t, 0, 1) * total
	acc := 0.0
	for i, l := range segLens {
		if acc+l >= target || i+1 == len(segLens) {
			local := 0.0
			if l > 1e-6 {
				local = clampF64((target-acc)/l, 0, 1)
			}
			a, b := pts[i], pts[i+1]
			pt := Point2{X: a.X + (b.X-a.X)*local, Y: a.Y + (b.Y-a.Y)*local}
			dir, ok := b.Sub(a).Normalized()
			if !ok {
				dir = Vec2{X: 1, Y: 0}
			}
			return pt, dir
		}
		acc += l
	}
	return g.End, g.EndDir
}

// DistanceToPolyline returns the minimum Euclidean distance from pt to points.
func DistanceToPolyline(points []Point2, pt Point2) float64 {
	if len(points) == 0 {
		return math.Inf(1)
	}
	if len(points) == 1 {
		return points[0].Distance(pt)
	}
	minSq := math.Inf(1)
	for i := 0; i+1 < len(points); i++ {
		dSq := DistSqPointSegment(pt, points[i], points[i+1])
		if dSq < minSq {
			minSq = dSq
		}
	}
	return math.Sqrt(minSq)
}

// DistSqPointSegment returns the squared distance from p to segment a-b.
func DistSqPointSegment(p, a, b Point2) float64 {
	dx := b.X - a.X
	dy := b.Y - a.Y
	lenSq := dx*dx + dy*dy
	if lenSq <= 1e-9 {
		return p.DistanceSq(a)
	}
	t := clampF64(((p.X-a.X)*dx+(p.Y-a.Y)*dy)/lenSq, 0, 1)
	proj := Point2{X: a.X + dx*t, Y: a.Y + dy*t}
	return p.DistanceSq(proj)
}

// RouteArrow computes full connector geometry for an arrow.
func RouteArrow(from, to ArrowEndpoint, bends []Point2, curve ArrowCurve, lookup map[ElementID]Rect2) (ArrowGeometry, bool) {
	start, fromSide, end, toSide, ok := ResolveArrowEndpoints(from, to, lookup)
	if !ok {
		return ArrowGeometry{}, false
	}

	if curve == ArrowStraight {
		pts := make([]Point2, 0, len(bends)+2)
		pts = append(pts, start)
		pts = append(pts, bends...)
		pts = append(pts, end)
		labelPt := SamplePolyline(pts, 0.5)
		startDir, ok := pts[1].Sub(pts[0]).Normalized()
		if !ok {
			startDir = Vec2{X: 1, Y: 0}
		}
		endDir, ok := pts[len(pts)-1].Sub(pts[len(pts)-2]).Normalized()
		if !ok {
			endDir = startDir
		}
		return ArrowGeometry{
			Shape:    RouteShape{IsCubic: false, Polyline: pts},
			Start:    start,
			End:      end,
			StartDir: startDir,
			EndDir:   endDir,
			LabelPos: Point2{X: labelPt.X, Y: labelPt.Y - 10.0},
		}, true
	}

	if curve == ArrowOrthogonal {
		var pts []Point2
		if len(bends) == 0 {
			pts = orthogonalRoute(start, fromSide, end, toSide, from, to, lookup)
		} else {
			pts = make([]Point2, 0, len(bends)+2)
			pts = append(pts, start)
			pts = append(pts, bends...)
			pts = append(pts, end)
		}
		labelPt := SamplePolyline(pts, 0.5)
		p1 := end
		if len(pts) > 1 {
			p1 = pts[1]
		}
		startDir, ok := p1.Sub(start).Normalized()
		if !ok {
			startDir = Vec2{X: 1, Y: 0}
		}
		last := end
		if len(pts) > 0 {
			last = pts[len(pts)-1]
		}
		prev := start
		if len(pts) >= 2 {
			prev = pts[len(pts)-2]
		}
		endDir, ok := last.Sub(prev).Normalized()
		if !ok {
			endDir = startDir
		}
		return ArrowGeometry{
			Shape:    RouteShape{IsCubic: false, Polyline: pts},
			Start:    start,
			End:      end,
			StartDir: startDir,
			EndDir:   endDir,
			LabelPos: Point2{X: labelPt.X, Y: labelPt.Y - 10.0},
		}, true
	}

	if len(bends) > 0 {
		pts := make([]Point2, 0, len(bends)+2)
		pts = append(pts, start)
		pts = append(pts, bends...)
		pts = append(pts, end)
		segs := CatmullRomCubics(pts, 0.5)
		labelPt := start
		if len(segs) > 0 {
			labelPt = segs[len(segs)/2].Eval(0.5)
		}
		startDir := Vec2{X: 1, Y: 0}
		if len(segs) > 0 {
			if d, ok := segs[0].Tangent(0).Normalized(); ok {
				startDir = d
			}
		}
		endDir := startDir
		if len(segs) > 0 {
			if d, ok := segs[len(segs)-1].Tangent(1).Normalized(); ok {
				endDir = d
			}
		}
		return ArrowGeometry{
			Shape:    RouteShape{IsCubic: true, Cubics: segs},
			Start:    start,
			End:      end,
			StartDir: startDir,
			EndDir:   endDir,
			LabelPos: Point2{X: labelPt.X, Y: labelPt.Y - 10.0},
		}, true
	}

	dist := start.Distance(end)
	span := clampF64(dist*0.42, 32.0, 140.0)
	var v1, v2 Vec2
	if fromSide != nil {
		v1 = fromSide.Normal().Scale(span)
	} else {
		v1 = Vec2{X: (end.X - start.X) * 0.35}
	}
	if toSide != nil {
		v2 = toSide.Normal().Scale(span)
	} else {
		v2 = Vec2{X: -(end.X - start.X) * 0.35}
	}
	seg := CubicSegment{
		P0: start,
		C1: start.Offset(v1),
		C2: end.Offset(v2),
		P3: end,
	}
	mid := seg.Eval(0.5)
	startDir, ok := seg.Tangent(0).Normalized()
	if !ok {
		startDir, ok = end.Sub(start).Normalized()
		if !ok {
			startDir = Vec2{X: 1, Y: 0}
		}
	}
	endDir, ok := seg.Tangent(1).Normalized()
	if !ok {
		endDir = startDir
	}
	return ArrowGeometry{
		Shape:    RouteShape{IsCubic: true, Cubics: []CubicSegment{seg}},
		Start:    start,
		End:      end,
		StartDir: startDir,
		EndDir:   endDir,
		LabelPos: Point2{X: mid.X, Y: mid.Y - 10.0},
	}, true
}

func orthogonalRoute(start Point2, fromSide *AnchorSide, end Point2, toSide *AnchorSide, from, to ArrowEndpoint, lookup map[ElementID]Rect2) []Point2 {
	const stub = 28.0
	var fs AnchorSide
	if fromSide != nil {
		fs = *fromSide
	} else if math.Abs(end.X-start.X) >= math.Abs(end.Y-start.Y) {
		if end.X >= start.X {
			fs = AnchorE
		} else {
			fs = AnchorW
		}
	} else if end.Y >= start.Y {
		fs = AnchorS
	} else {
		fs = AnchorN
	}

	var ts AnchorSide
	if toSide != nil {
		ts = *toSide
	} else if math.Abs(end.X-start.X) >= math.Abs(end.Y-start.Y) {
		if end.X >= start.X {
			ts = AnchorW
		} else {
			ts = AnchorE
		}
	} else if end.Y >= start.Y {
		ts = AnchorN
	} else {
		ts = AnchorS
	}

	p1 := start.Offset(fs.Normal().Scale(stub))
	p2 := end.Offset(ts.Normal().Scale(stub))

	var fromBox, toBox *Rect2
	if from.Bound {
		if r, ok := lookup[from.ID]; ok {
			exp := r.Expand(14.0)
			fromBox = &exp
		}
	}
	if to.Bound {
		if r, ok := lookup[to.ID]; ok {
			exp := r.Expand(14.0)
			toBox = &exp
		}
	}

	horizFirst := fs == AnchorE || fs == AnchorW
	horizEnd := ts == AnchorE || ts == AnchorW

	pts := []Point2{start, p1}
	if horizFirst && horizEnd {
		facingOK := (fs == AnchorE && p2.X >= p1.X) || (fs != AnchorE && p2.X <= p1.X)
		if facingOK {
			midX := (p1.X + p2.X) * 0.5
			pts = append(pts, Point2{X: midX, Y: p1.Y}, Point2{X: midX, Y: p2.Y})
		} else {
			detourY := (p1.Y + p2.Y) * 0.5
			if comb, ok := unionOpt(fromBox, toBox); ok {
				topDist := math.Abs(p1.Y-comb.Y) + math.Abs(p2.Y-comb.Y)
				botDist := math.Abs(comb.Bottom()-p1.Y) + math.Abs(comb.Bottom()-p2.Y)
				if topDist <= botDist {
					detourY = comb.Y - 20.0
				} else {
					detourY = comb.Bottom() + 20.0
				}
			}
			pts = append(pts, Point2{X: p1.X, Y: detourY}, Point2{X: p2.X, Y: detourY})
		}
	} else if !horizFirst && !horizEnd {
		facingOK := (fs == AnchorS && p2.Y >= p1.Y) || (fs != AnchorS && p2.Y <= p1.Y)
		if facingOK {
			midY := (p1.Y + p2.Y) * 0.5
			pts = append(pts, Point2{X: p1.X, Y: midY}, Point2{X: p2.X, Y: midY})
		} else {
			detourX := (p1.X + p2.X) * 0.5
			if comb, ok := unionOpt(fromBox, toBox); ok {
				leftDist := math.Abs(p1.X-comb.X) + math.Abs(p2.X-comb.X)
				rightDist := math.Abs(comb.Right()-p1.X) + math.Abs(comb.Right()-p2.X)
				if leftDist <= rightDist {
					detourX = comb.X - 20.0
				} else {
					detourX = comb.Right() + 20.0
				}
			}
			pts = append(pts, Point2{X: detourX, Y: p1.Y}, Point2{X: detourX, Y: p2.Y})
		}
	} else if horizFirst {
		pts = append(pts, Point2{X: p2.X, Y: p1.Y})
	} else {
		pts = append(pts, Point2{X: p1.X, Y: p2.Y})
	}
	pts = append(pts, p2, end)
	return dedupCollinear(pts)
}

func unionOpt(a, b *Rect2) (Rect2, bool) {
	switch {
	case a != nil && b != nil:
		return a.Union(*b), true
	case a != nil:
		return *a, true
	case b != nil:
		return *b, true
	default:
		return ZeroRect, false
	}
}

func dedupCollinear(pts []Point2) []Point2 {
	out := make([]Point2, 0, len(pts))
	for _, pt := range pts {
		if len(out) > 0 && out[len(out)-1].DistanceSq(pt) < 0.25 {
			continue
		}
		if len(out) >= 2 {
			a := out[len(out)-2]
			b := out[len(out)-1]
			collinearX := math.Abs(a.X-b.X) < 0.1 && math.Abs(b.X-pt.X) < 0.1
			collinearY := math.Abs(a.Y-b.Y) < 0.1 && math.Abs(b.Y-pt.Y) < 0.1
			if collinearX || collinearY {
				out = out[:len(out)-1]
			}
		}
		out = append(out, pt)
	}
	if len(out) < 2 {
		return pts
	}
	return out
}

// HeadShapeKind identifies arrowhead polygon/circle geometry.
type HeadShapeKind uint8

const (
	HeadTriangle HeadShapeKind = iota + 1
	HeadDiamond
	HeadCircle
)

// HeadShape represents the geometric shape of an arrowhead.
type HeadShape struct {
	Kind     HeadShapeKind
	Triangle [3]Point2
	Diamond  [4]Point2
	Center   Point2
	Radius   float64
}

// ArrowheadGeometry computes arrowhead geometry at tip pointing along dir.
func ArrowheadGeometry(tip Point2, dir Vec2, kind ArrowHead, scale float64) (HeadShape, bool) {
	unit, ok := dir.Normalized()
	if !ok {
		return HeadShape{}, false
	}
	perp := unit.Perp()
	switch kind {
	case ArrowHeadNone:
		return HeadShape{}, false
	case ArrowHeadArrow:
		length := 10.5 * scale
		halfW := 4.6 * scale
		base := Point2{X: tip.X - unit.X*length, Y: tip.Y - unit.Y*length}
		left := Point2{X: base.X + perp.X*halfW, Y: base.Y + perp.Y*halfW}
		right := Point2{X: base.X - perp.X*halfW, Y: base.Y - perp.Y*halfW}
		return HeadShape{Kind: HeadTriangle, Triangle: [3]Point2{tip, left, right}}, true
	case ArrowHeadDiamond:
		length := 12.0 * scale
		halfW := 5.0 * scale
		mid := Point2{X: tip.X - unit.X*(length*0.5), Y: tip.Y - unit.Y*(length*0.5)}
		back := Point2{X: tip.X - unit.X*length, Y: tip.Y - unit.Y*length}
		left := Point2{X: mid.X + perp.X*halfW, Y: mid.Y + perp.Y*halfW}
		right := Point2{X: mid.X - perp.X*halfW, Y: mid.Y - perp.Y*halfW}
		return HeadShape{Kind: HeadDiamond, Diamond: [4]Point2{tip, left, back, right}}, true
	case ArrowHeadDot:
		radius := 3.8 * scale
		center := Point2{X: tip.X - unit.X*radius, Y: tip.Y - unit.Y*radius}
		return HeadShape{Kind: HeadCircle, Center: center, Radius: radius}, true
	default:
		return HeadShape{}, false
	}
}
