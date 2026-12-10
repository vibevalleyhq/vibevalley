package canvas

import (
	"fmt"
	"math"
)

const (
	// GroupLabelHeight is the floating group title pill height.
	GroupLabelHeight = 24.0
	// GroupLabelGap is the vertical gap between a group box and its floating title pill.
	GroupLabelGap = 6.0
)

// GroupLabelRect computes the floating label pill rect above a labeled group node.
func GroupLabelRect(group *GroupNode) (Rect, bool) {
	if group == nil || group.Label == nil || *group.Label == "" {
		return Rect{}, false
	}
	runeCount := len([]rune(*group.Label))
	maxW := math.Max(float64(group.Width), 48.0)
	estimatedWidth := math.Min(maxW, math.Max(48.0, float64(runeCount)*8.0+16.0))
	return Rect{
		X:      float64(group.X),
		Y:      float64(group.Y) - GroupLabelHeight - GroupLabelGap,
		Width:  estimatedWidth,
		Height: GroupLabelHeight,
	}, true
}

// Point is a 2D point in canvas coordinate space.
type Point struct {
	X float64
	Y float64
}

// Distance returns the Euclidean distance between p and other.
func (p Point) Distance(other Point) float64 {
	return math.Sqrt(p.distanceSquared(other))
}

func (p Point) distanceSquared(other Point) float64 {
	dx := p.X - other.X
	dy := p.Y - other.Y
	return dx*dx + dy*dy
}

func (p Point) offset(delta Vec2) Point {
	return Point{X: p.X + delta.X, Y: p.Y + delta.Y}
}

func (p Point) sub(other Point) Vec2 {
	return Vec2{X: p.X - other.X, Y: p.Y - other.Y}
}

// Vec2 is a 2D direction or displacement vector.
type Vec2 struct {
	X float64
	Y float64
}

func (v Vec2) length() float64 {
	return math.Hypot(v.X, v.Y)
}

func (v Vec2) normalized() (Vec2, bool) {
	l := v.length()
	if l <= 1e-9 {
		return Vec2{}, false
	}
	return Vec2{X: v.X / l, Y: v.Y / l}, true
}

func (v Vec2) scale(factor float64) Vec2 {
	return Vec2{X: v.X * factor, Y: v.Y * factor}
}

func (v Vec2) negate() Vec2 {
	return Vec2{X: -v.X, Y: -v.Y}
}

func (v Vec2) perp() Vec2 {
	return Vec2{X: -v.Y, Y: v.X}
}

func sideNormal(side Side) Vec2 {
	switch side {
	case SideTop:
		return Vec2{X: 0, Y: -1}
	case SideRight:
		return Vec2{X: 1, Y: 0}
	case SideBottom:
		return Vec2{X: 0, Y: 1}
	case SideLeft:
		return Vec2{X: -1, Y: 0}
	default:
		return Vec2{X: 1, Y: 0}
	}
}

// AnchorPoint returns the midpoint of the requested side of rect.
func AnchorPoint(rect Rect, side Side) Point {
	switch side {
	case SideTop:
		return Point{X: rect.X + rect.Width*0.5, Y: rect.Y}
	case SideRight:
		return Point{X: rect.Right(), Y: rect.Y + rect.Height*0.5}
	case SideBottom:
		return Point{X: rect.X + rect.Width*0.5, Y: rect.Bottom()}
	case SideLeft:
		return Point{X: rect.X, Y: rect.Y + rect.Height*0.5}
	default:
		return Point{X: rect.Right(), Y: rect.Y + rect.Height*0.5}
	}
}

// ResolveEdgeSides chooses omitted fromSide/toSide ports matching Obsidian Canvas routing.
func ResolveEdgeSides(from, to Rect, fromSide, toSide *Side, isSelfLoop bool) (Side, Side) {
	if fromSide != nil && toSide != nil {
		return *fromSide, *toSide
	}
	if isSelfLoop {
		switch {
		case fromSide != nil && toSide == nil:
			return *fromSide, fromSide.Clockwise()
		case fromSide == nil && toSide != nil:
			return toSide.Clockwise().Clockwise().Clockwise(), *toSide
		default:
			return SideRight, SideBottom
		}
	}

	order := []Side{SideRight, SideLeft, SideBottom, SideTop}
	fromCandidates := order
	if fromSide != nil {
		fromCandidates = []Side{*fromSide}
	}
	toCandidates := order
	if toSide != nil {
		toCandidates = []Side{*toSide}
	}

	bestFrom, bestTo := fromCandidates[0], toCandidates[0]
	bestDist := math.Inf(1)
	for _, fs := range fromCandidates {
		fp := AnchorPoint(from, fs)
		for _, ts := range toCandidates {
			tp := AnchorPoint(to, ts)
			dist := fp.distanceSquared(tp)
			if dist+1e-6 < bestDist {
				bestDist = dist
				bestFrom = fs
				bestTo = ts
			}
		}
	}
	return bestFrom, bestTo
}

// CubicBezier represents a 2D cubic Bezier curve segment.
type CubicBezier struct {
	P0 Point
	P1 Point
	P2 Point
	P3 Point
}

// PointAt evaluates the Bezier curve at parameter t in [0, 1].
func (c CubicBezier) PointAt(t float64) Point {
	u := 1.0 - t
	uu := u * u
	tt := t * t
	uuu := uu * u
	ttt := tt * t
	return Point{
		X: uuu*c.P0.X + 3.0*uu*t*c.P1.X + 3.0*u*tt*c.P2.X + ttt*c.P3.X,
		Y: uuu*c.P0.Y + 3.0*uu*t*c.P1.Y + 3.0*u*tt*c.P2.Y + ttt*c.P3.Y,
	}
}

// TangentAt computes the curve derivative vector at parameter t.
func (c CubicBezier) TangentAt(t float64) Vec2 {
	u := 1.0 - t
	dx := 3.0*u*u*(c.P1.X-c.P0.X) + 6.0*u*t*(c.P2.X-c.P1.X) + 3.0*t*t*(c.P3.X-c.P2.X)
	dy := 3.0*u*u*(c.P1.Y-c.P0.Y) + 6.0*u*t*(c.P2.Y-c.P1.Y) + 3.0*t*t*(c.P3.Y-c.P2.Y)
	v := Vec2{X: dx, Y: dy}
	if v.length() > 1e-9 {
		return v
	}
	if t <= 0.0 {
		alt := c.P2.sub(c.P0)
		if alt.length() > 1e-9 {
			return alt
		}
		return c.P3.sub(c.P0)
	}
	if t >= 1.0 {
		alt := c.P3.sub(c.P1)
		if alt.length() > 1e-9 {
			return alt
		}
		return c.P3.sub(c.P0)
	}
	return c.P3.sub(c.P0)
}

// Midpoint returns the curve point at t = 0.5.
func (c CubicBezier) Midpoint() Point {
	return c.PointAt(0.5)
}

// BoundingBox computes the tight axis-aligned bounding box of the cubic Bezier curve.
func (c CubicBezier) BoundingBox() Rect {
	minX, maxX := cubicAxisExtrema(c.P0.X, c.P1.X, c.P2.X, c.P3.X)
	minY, maxY := cubicAxisExtrema(c.P0.Y, c.P1.Y, c.P2.Y, c.P3.Y)
	return Rect{
		X:      minX,
		Y:      minY,
		Width:  maxX - minX,
		Height: maxY - minY,
	}
}

// SVGPathData formats the curve as an SVG path data string.
func (c CubicBezier) SVGPathData() string {
	return fmt.Sprintf(
		"M %.2f %.2f C %.2f %.2f, %.2f %.2f, %.2f %.2f",
		c.P0.X, c.P0.Y, c.P1.X, c.P1.Y, c.P2.X, c.P2.Y, c.P3.X, c.P3.Y,
	)
}

func cubicAxisExtrema(p0, p1, p2, p3 float64) (float64, float64) {
	minV := math.Min(p0, p3)
	maxV := math.Max(p0, p3)

	eval := func(t float64) float64 {
		u := 1.0 - t
		return u*u*u*p0 + 3.0*u*u*t*p1 + 3.0*u*t*t*p2 + t*t*t*p3
	}

	a := p3 - 3.0*p2 + 3.0*p1 - p0
	b := p2 - 2.0*p1 + p0
	c := p1 - p0

	consider := func(t float64) {
		if t > 0.0 && t < 1.0 {
			v := eval(t)
			minV = math.Min(minV, v)
			maxV = math.Max(maxV, v)
		}
	}

	if math.Abs(a) < 1e-12 {
		if math.Abs(b) > 1e-12 {
			consider(-c / (2.0 * b))
		}
	} else {
		disc := b*b - a*c
		if disc >= 0.0 {
			root := math.Sqrt(disc)
			consider((-b - root) / a)
			consider((-b + root) / a)
		}
	}
	return minV, maxV
}

// ArrowConfig controls arrowhead dimensions.
type ArrowConfig struct {
	Length float64
	Width  float64
}

// DefaultArrowConfig returns the default arrowhead geometry.
func DefaultArrowConfig() ArrowConfig {
	return ArrowConfig{Length: 10.0, Width: 8.0}
}

// Arrowhead represents a filled triangular arrowhead polygon.
type Arrowhead struct {
	Tip   Point
	Left  Point
	Right Point
}

func computeArrowhead(tip Point, incomingDir Vec2, config ArrowConfig) *Arrowhead {
	dir, ok := incomingDir.normalized()
	if !ok {
		return nil
	}
	base := Point{X: tip.X - dir.X*config.Length, Y: tip.Y - dir.Y*config.Length}
	halfW := config.Width * 0.5
	perp := dir.perp()
	return &Arrowhead{
		Tip:   tip,
		Left:  Point{X: base.X + perp.X*halfW, Y: base.Y + perp.Y*halfW},
		Right: Point{X: base.X - perp.X*halfW, Y: base.Y - perp.Y*halfW},
	}
}

// SVGPoints formats the arrowhead triangle for an SVG <polygon points="..."> attribute.
func (a Arrowhead) SVGPoints() string {
	return fmt.Sprintf(
		"%.2f,%.2f %.2f,%.2f %.2f,%.2f",
		a.Tip.X, a.Tip.Y, a.Left.X, a.Left.Y, a.Right.X, a.Right.Y,
	)
}

// EdgeGeometry holds the computed curve, label anchor, and arrowheads for an edge.
type EdgeGeometry struct {
	Curve       CubicBezier
	LabelAnchor Point
	FromArrow   *Arrowhead
	ToArrow     *Arrowhead
}

func computeEdgeGeometryBetween(from, to Rect, edge *Edge, arrowConfig ArrowConfig) EdgeGeometry {
	isSelfLoop := edge.FromNode == edge.ToNode
	fromSide, toSide := ResolveEdgeSides(from, to, edge.FromSide, edge.ToSide, isSelfLoop)

	p0 := AnchorPoint(from, fromSide)
	p3 := AnchorPoint(to, toSide)
	n0 := sideNormal(fromSide)
	n3 := sideNormal(toSide)

	var offset float64
	if isSelfLoop {
		offset = 80.0
	} else {
		dist := p0.Distance(p3)
		facingShort := fromSide.Opposite() == toSide && dist < 80.0
		if facingShort {
			offset = math.Max(dist*0.5, 8.0)
		} else {
			offset = math.Min(240.0, math.Max(32.0, dist*0.45))
		}
	}

	curve := CubicBezier{
		P0: p0,
		P1: p0.offset(n0.scale(offset)),
		P2: p3.offset(n3.scale(offset)),
		P3: p3,
	}

	var fromArrow *Arrowhead
	if edge.EffectiveFromEnd() == EndArrow {
		fromArrow = computeArrowhead(p0, curve.TangentAt(0.0).negate(), arrowConfig)
	}
	var toArrow *Arrowhead
	if edge.EffectiveToEnd() == EndArrow {
		toArrow = computeArrowhead(p3, curve.TangentAt(1.0), arrowConfig)
	}

	return EdgeGeometry{
		Curve:       curve,
		LabelAnchor: curve.Midpoint(),
		FromArrow:   fromArrow,
		ToArrow:     toArrow,
	}
}

// ComputeEdgeGeometry computes routed geometry for edge within canvas.
func ComputeEdgeGeometry(canvas *Canvas, edge *Edge, arrowConfig ArrowConfig) (EdgeGeometry, bool) {
	if canvas == nil || edge == nil {
		return EdgeGeometry{}, false
	}
	fromNode := canvas.Node(edge.FromNode)
	toNode := canvas.Node(edge.ToNode)
	if fromNode == nil || toNode == nil {
		return EdgeGeometry{}, false
	}
	return computeEdgeGeometryBetween(fromNode.Rect(), toNode.Rect(), edge, arrowConfig), true
}

// TrimCurveForArrows trims curve endpoints slightly so strokes do not poke past arrowhead tips.
func TrimCurveForArrows(curve CubicBezier, trimStart, trimEnd bool, amount float64) CubicBezier {
	if curve.P0.Distance(curve.P3) <= amount*2.5 {
		return curve
	}
	if trimStart {
		if dir, ok := curve.TangentAt(0.0).normalized(); ok {
			curve.P0 = Point{X: curve.P0.X + dir.X*amount, Y: curve.P0.Y + dir.Y*amount}
		}
	}
	if trimEnd {
		if dir, ok := curve.TangentAt(1.0).normalized(); ok {
			curve.P3 = Point{X: curve.P3.X - dir.X*amount, Y: curve.P3.Y - dir.Y*amount}
		}
	}
	return curve
}

// ComputeViewBox computes the padded bounding box covering all nodes, group labels, and edges.
func ComputeViewBox(canvas *Canvas, options *SvgRenderOptions) Rect {
	opts := DefaultRenderOptions()
	if options != nil {
		opts = *options
	}
	var hasBounds bool
	var bounds Rect
	include := func(r Rect) {
		if !hasBounds {
			bounds = r
			hasBounds = true
		} else {
			bounds = bounds.Union(r)
		}
	}

	if canvas != nil {
		nodeByID := make(map[NodeID]Rect, len(canvas.Nodes))
		for i := range canvas.Nodes {
			node := &canvas.Nodes[i]
			nr := node.Rect()
			nodeByID[node.ID()] = nr
			include(nr)
			if g := node.AsGroup(); g != nil {
				if lr, ok := GroupLabelRect(g); ok {
					include(lr)
				}
			}
		}
		for i := range canvas.Edges {
			edge := &canvas.Edges[i]
			fromRect, ok1 := nodeByID[edge.FromNode]
			toRect, ok2 := nodeByID[edge.ToNode]
			if ok1 && ok2 {
				geom := computeEdgeGeometryBetween(fromRect, toRect, edge, opts.ArrowConfig)
				include(geom.Curve.BoundingBox().Expand(opts.ArrowConfig.Length + 12.0))
			}
		}
	}

	if !hasBounds {
		return Rect{X: 0, Y: 0, Width: 400, Height: 300}
	}
	return bounds.Expand(math.Max(opts.Padding, 0.0))
}
