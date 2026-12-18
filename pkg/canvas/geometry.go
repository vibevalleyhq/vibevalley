package canvas

import (
	"encoding/json"
	"math"
	"strings"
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

// CanvasSchemaVersion is the current canonical schema version persisted in
// whiteboard structure/board.json files.
const CanvasSchemaVersion int64 = 1

// ElementID uniquely identifies an element on a board.
type ElementID string

// String returns the raw element identifier.
func (id ElementID) String() string { return string(id) }

// Point2 is a 2D Cartesian point in world or screen space.
type Point2 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Pt2 is an alias for Point2.
type Pt2 = Point2

// ZeroPoint is the origin (0, 0).
var ZeroPoint = Point2{}

// NewPoint2 constructs a Point2.
func NewPoint2(x, y float64) Point2 { return Point2{X: x, Y: y} }

// Distance returns the Euclidean distance to other.
func (p Point2) Distance(other Point2) float64 {
	return math.Sqrt(p.DistanceSq(other))
}

// DistanceSq returns the squared Euclidean distance to other.
func (p Point2) DistanceSq(other Point2) float64 {
	dx := p.X - other.X
	dy := p.Y - other.Y
	return dx*dx + dy*dy
}

// Offset translates p by delta.
func (p Point2) Offset(delta Vec2) Point2 {
	return Point2{X: p.X + delta.X, Y: p.Y + delta.Y}
}

// Sub returns the displacement vector p - rhs.
func (p Point2) Sub(rhs Point2) Vec2 {
	return Vec2{X: p.X - rhs.X, Y: p.Y - rhs.Y}
}

// Vec2 is a 2D displacement vector.
type Vec2 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// ZeroVec is the zero vector (0, 0).
var ZeroVec = Vec2{}

// NewVec2 constructs a Vec2.
func NewVec2(x, y float64) Vec2 { return Vec2{X: x, Y: y} }

// Length returns the Euclidean length of v.
func (v Vec2) Length() float64 { return math.Sqrt(v.X*v.X + v.Y*v.Y) }

// Normalized returns the unit vector along v and true, or zero and false if degenerate.
func (v Vec2) Normalized() (Vec2, bool) {
	l := v.Length()
	if l <= 1e-9 {
		return Vec2{}, false
	}
	return Vec2{X: v.X / l, Y: v.Y / l}, true
}

// Scale multiplies v by factor.
func (v Vec2) Scale(factor float64) Vec2 {
	return Vec2{X: v.X * factor, Y: v.Y * factor}
}

// Perp returns the 90-degree counter-clockwise perpendicular vector (-y, x).
func (v Vec2) Perp() Vec2 {
	return Vec2{X: -v.Y, Y: v.X}
}

// Neg returns the negated vector (-x, -y).
func (v Vec2) Neg() Vec2 {
	return Vec2{X: -v.X, Y: -v.Y}
}

// Rect2 is an axis-aligned 2D rectangle with float64 coordinates.
type Rect2 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// ZeroRect is the empty rectangle at origin.
var ZeroRect = Rect2{}

// NewRect2 constructs a Rect2.
func NewRect2(x, y, w, h float64) Rect2 { return Rect2{X: x, Y: y, W: w, H: h} }

// Rect2FromCorners builds the smallest Rect2 containing a and b.
func Rect2FromCorners(a, b Point2) Rect2 {
	minX := math.Min(a.X, b.X)
	minY := math.Min(a.Y, b.Y)
	maxX := math.Max(a.X, b.X)
	maxY := math.Max(a.Y, b.Y)
	return Rect2{X: minX, Y: minY, W: maxX - minX, H: maxY - minY}
}

// Right returns X + W.
func (r Rect2) Right() float64 { return r.X + r.W }

// Bottom returns Y + H.
func (r Rect2) Bottom() float64 { return r.Y + r.H }

// Center returns the midpoint of r.
func (r Rect2) Center() Point2 { return Point2{X: r.X + r.W*0.5, Y: r.Y + r.H*0.5} }

// Expand inflates r by margin on all sides (clamping W/H to >= 0).
func (r Rect2) Expand(margin float64) Rect2 {
	return Rect2{
		X: r.X - margin,
		Y: r.Y - margin,
		W: math.Max(r.W+margin*2.0, 0.0),
		H: math.Max(r.H+margin*2.0, 0.0),
	}
}

// Union returns the smallest Rect2 containing both r and other.
func (r Rect2) Union(other Rect2) Rect2 {
	x := math.Min(r.X, other.X)
	y := math.Min(r.Y, other.Y)
	right := math.Max(r.Right(), other.Right())
	bottom := math.Max(r.Bottom(), other.Bottom())
	return Rect2{X: x, Y: y, W: math.Max(right-x, 0.0), H: math.Max(bottom-y, 0.0)}
}

// ContainsPoint reports whether pt lies inside or on the boundary of r.
func (r Rect2) ContainsPoint(pt Point2) bool {
	return pt.X >= r.X && pt.X <= r.Right() && pt.Y >= r.Y && pt.Y <= r.Bottom()
}

// ContainsRect reports whether other lies completely inside r.
func (r Rect2) ContainsRect(other Rect2) bool {
	return other.X >= r.X && other.Y >= r.Y && other.Right() <= r.Right() && other.Bottom() <= r.Bottom()
}

// Intersects reports whether r and other overlap (inclusive of edges).
func (r Rect2) Intersects(other Rect2) bool {
	return r.X <= other.Right() && r.Right() >= other.X && r.Y <= other.Bottom() && r.Bottom() >= other.Y
}

// IntersectsWithMargin reports whether r and other overlap when expanded by margin.
func (r Rect2) IntersectsWithMargin(other Rect2, margin float64) bool {
	return r.X < other.Right()+margin && r.Right()+margin > other.X && r.Y < other.Bottom()+margin && r.Bottom()+margin > other.Y
}

// ScreenRect is an axis-aligned rectangle in float32 canvas view points.
type ScreenRect struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
	W float32 `json:"w"`
	H float32 `json:"h"`
}

// NewScreenRect constructs a ScreenRect.
func NewScreenRect(x, y, w, h float32) ScreenRect { return ScreenRect{X: x, Y: y, W: w, H: h} }

// Right returns X + W.
func (r ScreenRect) Right() float32 { return r.X + r.W }

// Bottom returns Y + H.
func (r ScreenRect) Bottom() float32 { return r.Y + r.H }

// Intersects reports strict overlap between two screen rectangles.
func (r ScreenRect) Intersects(other ScreenRect) bool {
	return r.X < other.Right() && other.X < r.Right() && r.Y < other.Bottom() && other.Y < r.Bottom()
}

// Minus appends the disjoint parts of r outside cut (at most 4 rectangles).
func (r ScreenRect) Minus(cut ScreenRect, out *[]ScreenRect) {
	if !r.Intersects(cut) {
		*out = append(*out, r)
		return
	}
	top := r.Y
	if cut.Y > top {
		top = cut.Y
	}
	bottom := r.Bottom()
	if cut.Bottom() < bottom {
		bottom = cut.Bottom()
	}
	if cut.Y > r.Y {
		*out = append(*out, ScreenRect{X: r.X, Y: r.Y, W: r.W, H: cut.Y - r.Y})
	}
	if cut.Bottom() < r.Bottom() {
		*out = append(*out, ScreenRect{X: r.X, Y: cut.Bottom(), W: r.W, H: r.Bottom() - cut.Bottom()})
	}
	if cut.X > r.X {
		*out = append(*out, ScreenRect{X: r.X, Y: top, W: cut.X - r.X, H: bottom - top})
	}
	if cut.Right() < r.Right() {
		*out = append(*out, ScreenRect{X: cut.Right(), Y: top, W: r.Right() - cut.Right(), H: bottom - top})
	}
}

// RotatePoint rotates pt around origin by angleDeg degrees clockwise.
func RotatePoint(pt, origin Point2, angleDeg float64) Point2 {
	if math.Abs(angleDeg) <= 1e-6 {
		return pt
	}
	rad := angleDeg * math.Pi / 180.0
	sin, cos := math.Sincos(rad)
	dx := pt.X - origin.X
	dy := pt.Y - origin.Y
	return Point2{
		X: origin.X + dx*cos - dy*sin,
		Y: origin.Y + dx*sin + dy*cos,
	}
}

// UnrotatePoint rotates pt around origin by -angleDeg degrees.
func UnrotatePoint(pt, origin Point2, angleDeg float64) Point2 {
	return RotatePoint(pt, origin, -angleDeg)
}

// RotatedBBox computes the axis-aligned bounding box of rect rotated around its center.
func RotatedBBox(rect Rect2, angleDeg float64) Rect2 {
	if math.Abs(angleDeg) <= 1e-6 {
		return rect
	}
	center := rect.Center()
	corners := [4]Point2{
		RotatePoint(Point2{X: rect.X, Y: rect.Y}, center, angleDeg),
		RotatePoint(Point2{X: rect.Right(), Y: rect.Y}, center, angleDeg),
		RotatePoint(Point2{X: rect.Right(), Y: rect.Bottom()}, center, angleDeg),
		RotatePoint(Point2{X: rect.X, Y: rect.Bottom()}, center, angleDeg),
	}
	minX := math.Inf(1)
	minY := math.Inf(1)
	maxX := math.Inf(-1)
	maxY := math.Inf(-1)
	for _, c := range corners {
		if c.X < minX {
			minX = c.X
		}
		if c.Y < minY {
			minY = c.Y
		}
		if c.X > maxX {
			maxX = c.X
		}
		if c.Y > maxY {
			maxY = c.Y
		}
	}
	return Rect2{X: minX, Y: minY, W: maxX - minX, H: maxY - minY}
}

// ExtraFields preserves unrecognized wire fields across codec round-trips.
type ExtraFields map[string]json.RawMessage

// Clone returns a deep copy of ExtraFields.
func (e ExtraFields) Clone() ExtraFields {
	if len(e) == 0 {
		return nil
	}
	out := make(ExtraFields, len(e))
	for k, v := range e {
		cp := make(json.RawMessage, len(v))
		copy(cp, v)
		out[k] = cp
	}
	return out
}

// GridStyle controls the background grid rendering mode.
type GridStyle string

const (
	GridArchitectural GridStyle = "architectural"
	GridDots          GridStyle = "dots"
	GridNone          GridStyle = "none"
)

// BoardMeta holds board-level display metadata.
type BoardMeta struct {
	Title      string    `json:"title"`
	Grid       GridStyle `json:"grid"`
	Background *string   `json:"background,omitempty"`
}

// Clone returns a deep copy of BoardMeta.
func (m BoardMeta) Clone() BoardMeta {
	out := m
	if m.Background != nil {
		s := *m.Background
		out.Background = &s
	}
	return out
}

// Equal reports whether m and other have identical values.
func (m BoardMeta) Equal(other BoardMeta) bool {
	if m.Title != other.Title || m.Grid != other.Grid {
		return false
	}
	return strPtrEqual(m.Background, other.Background)
}

// TextVariant classifies text element styles.
type TextVariant string

const (
	TextTitle    TextVariant = "title"
	TextSubtitle TextVariant = "subtitle"
	TextCallout  TextVariant = "callout"
	TextBody     TextVariant = "body"
)

// TextAlign controls horizontal text alignment.
type TextAlign string

const (
	TextAlignLeft   TextAlign = "left"
	TextAlignCenter TextAlign = "center"
	TextAlignRight  TextAlign = "right"
)

// ShapeKind identifies geometric shape variants.
type ShapeKind string

const (
	ShapeCard     ShapeKind = "card"
	ShapeSticky   ShapeKind = "sticky"
	ShapeRect     ShapeKind = "rect"
	ShapeRounded  ShapeKind = "rounded"
	ShapeDiamond  ShapeKind = "diamond"
	ShapeEllipse  ShapeKind = "ellipse"
	ShapePill     ShapeKind = "pill"
	ShapeTriangle ShapeKind = "triangle"
	ShapeCylinder ShapeKind = "cylinder"
)

// StrokeStyle controls solid/dashed/dotted stroke rendering.
type StrokeStyle string

const (
	StrokeSolid  StrokeStyle = "solid"
	StrokeDashed StrokeStyle = "dashed"
	StrokeDotted StrokeStyle = "dotted"
)

// AnchorSide identifies the four cardinal anchor ports on an element.
type AnchorSide string

const (
	AnchorN AnchorSide = "n"
	AnchorE AnchorSide = "e"
	AnchorS AnchorSide = "s"
	AnchorW AnchorSide = "w"
)

// AllAnchorSides lists the four cardinal anchor sides in canonical order.
var AllAnchorSides = [4]AnchorSide{AnchorN, AnchorE, AnchorS, AnchorW}

// ParseAnchorSide parses wire anchor names (n/top, e/right, s/bottom, w/left).
func ParseAnchorSide(raw string) (AnchorSide, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "n", "top":
		return AnchorN, true
	case "e", "right":
		return AnchorE, true
	case "s", "bottom":
		return AnchorS, true
	case "w", "left":
		return AnchorW, true
	default:
		return "", false
	}
}

// Normal returns the outward unit normal vector for side.
func (s AnchorSide) Normal() Vec2 {
	switch s {
	case AnchorN:
		return Vec2{X: 0, Y: -1}
	case AnchorE:
		return Vec2{X: 1, Y: 0}
	case AnchorS:
		return Vec2{X: 0, Y: 1}
	case AnchorW:
		return Vec2{X: -1, Y: 0}
	default:
		return Vec2{X: 1, Y: 0}
	}
}

// AnchorPoint returns the anchor point on rect for side.
func AnchorPoint(rect Rect2, side AnchorSide) Point2 {
	switch side {
	case AnchorN:
		return Point2{X: rect.X + rect.W*0.5, Y: rect.Y}
	case AnchorE:
		return Point2{X: rect.X + rect.W, Y: rect.Y + rect.H*0.5}
	case AnchorS:
		return Point2{X: rect.X + rect.W*0.5, Y: rect.Y + rect.H}
	case AnchorW:
		return Point2{X: rect.X, Y: rect.Y + rect.H*0.5}
	default:
		return Point2{X: rect.X + rect.W, Y: rect.Y + rect.H*0.5}
	}
}

// WbFill represents either a semantic palette preset or a custom hex color string.
type WbFill string

const (
	FillDefault  WbFill = "default"
	FillSun      WbFill = "sun"
	FillPeach    WbFill = "peach"
	FillLeaf     WbFill = "leaf"
	FillWater    WbFill = "water"
	FillLavender WbFill = "lavender"
	FillBerry    WbFill = "berry"
	FillSide     WbFill = "side"
)

// PresetFills lists all 8 built-in semantic fill presets.
var PresetFills = [8]WbFill{
	FillDefault,
	FillSun,
	FillPeach,
	FillLeaf,
	FillWater,
	FillLavender,
	FillBerry,
	FillSide,
}

// WbFillFromWire normalizes a wire fill name or custom color string.
func WbFillFromWire(raw string) WbFill {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "default", "page", "white":
		return FillDefault
	case "sun", "wheat", "amber", "yellow":
		return FillSun
	case "peach", "orange":
		return FillPeach
	case "leaf", "green", "ok":
		return FillLeaf
	case "water", "blue":
		return FillWater
	case "lavender", "purple":
		return FillLavender
	case "berry", "red", "bad":
		return FillBerry
	case "side", "muted", "neutral":
		return FillSide
	default:
		return WbFill(strings.TrimSpace(raw))
	}
}

// IsPreset reports whether f is one of the 8 built-in semantic fills.
func (f WbFill) IsPreset() bool {
	switch f {
	case FillDefault, FillSun, FillPeach, FillLeaf, FillWater, FillLavender, FillBerry, FillSide:
		return true
	default:
		return false
	}
}

// String returns the canonical wire string for f.
func (f WbFill) String() string {
	if f == "" {
		return string(FillDefault)
	}
	return string(f)
}

// ArrowEndpoint is either bound to an element anchor or free at a world Point2.
type ArrowEndpoint struct {
	Bound bool        `json:"-"`
	ID    ElementID   `json:"id,omitempty"`
	Side  *AnchorSide `json:"side,omitempty"`
	Point Point2      `json:"-"`
}

// BoundEndpoint constructs a bound ArrowEndpoint.
func BoundEndpoint(id ElementID, side *AnchorSide) ArrowEndpoint {
	var s *AnchorSide
	if side != nil {
		v := *side
		s = &v
	}
	return ArrowEndpoint{Bound: true, ID: id, Side: s}
}

// BoundEndpointSide constructs a bound ArrowEndpoint with an explicit side.
func BoundEndpointSide(id ElementID, side AnchorSide) ArrowEndpoint {
	s := side
	return ArrowEndpoint{Bound: true, ID: id, Side: &s}
}

// FreeEndpoint constructs an unbound ArrowEndpoint at pt.
func FreeEndpoint(pt Point2) ArrowEndpoint {
	return ArrowEndpoint{Bound: false, Point: pt}
}

// Clone returns a deep copy of ArrowEndpoint.
func (e ArrowEndpoint) Clone() ArrowEndpoint {
	out := e
	if e.Side != nil {
		s := *e.Side
		out.Side = &s
	}
	return out
}

// Equal reports whether e equals other.
func (e ArrowEndpoint) Equal(other ArrowEndpoint) bool {
	if e.Bound != other.Bound {
		return false
	}
	if e.Bound {
		if e.ID != other.ID {
			return false
		}
		if (e.Side == nil) != (other.Side == nil) {
			return false
		}
		return e.Side == nil || *e.Side == *other.Side
	}
	return e.Point == other.Point
}

// ArrowCurve selects connector routing geometry.
type ArrowCurve string

const (
	ArrowSmooth     ArrowCurve = "smooth"
	ArrowOrthogonal ArrowCurve = "orthogonal"
	ArrowStraight   ArrowCurve = "straight"
)

// ArrowHead selects arrow endpoint markers.
type ArrowHead string

const (
	ArrowHeadArrow   ArrowHead = "arrow"
	ArrowHeadNone    ArrowHead = "none"
	ArrowHeadDiamond ArrowHead = "diamond"
	ArrowHeadDot     ArrowHead = "dot"
)

// MilestoneKind distinguishes major pill milestones from minor circle milestones.
type MilestoneKind string

const (
	MilestoneMajor MilestoneKind = "major"
	MilestoneMinor MilestoneKind = "minor"
)

// TimelineMilestone represents one milestone along a timeline ribbon.
type TimelineMilestone struct {
	T       *float64      `json:"t,omitempty"`
	Pos     *Point2       `json:"pos,omitempty"`
	Label   string        `json:"label"`
	Kind    MilestoneKind `json:"kind"`
	Tone    *string       `json:"tone,omitempty"`
	Caption *string       `json:"caption,omitempty"`
}

// Clone returns a deep copy of TimelineMilestone.
func (m TimelineMilestone) Clone() TimelineMilestone {
	out := m
	if m.T != nil {
		v := *m.T
		out.T = &v
	}
	if m.Pos != nil {
		v := *m.Pos
		out.Pos = &v
	}
	if m.Tone != nil {
		v := *m.Tone
		out.Tone = &v
	}
	if m.Caption != nil {
		v := *m.Caption
		out.Caption = &v
	}
	return out
}

// StrokePoint is a pressure-sensitive ink sample.
