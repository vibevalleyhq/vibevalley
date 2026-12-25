package layout

import (
	"cmp"
	"math"
	"slices"
)

type laneRouteEnv struct {
	nodes        []CNode
	edges        []CEdge
	ledges       []LEdge
	edgeOf       []int
	realCount    int
	laneCount    int
	itemRank     []int
	laneOfItem   []int
	coord        []float64
	size         []float64
	depth        []float64
	bandStart    []float64
	bandEnd      []float64
	firstDummy   []int32
	labelItem    []int32
	span         []int
	pad          []float64
	laneStart    []float64
	breadthTotal float64
	length       float64
	head         float64
	axis         float64
	sideways     bool
	flipped      bool
}

func (env *laneRouteEnv) flip(a float64) float64 {
	if env.flipped {
		return env.head + env.length - a
	}
	return a
}

func (env *laneRouteEnv) px(c, a float64) float64 {
	if env.sideways {
		return env.flip(a)
	}
	return c
}

func (env *laneRouteEnv) py(c, a float64) float64 {
	if env.sideways {
		return c
	}
	return env.flip(a)
}

func (env *laneRouteEnv) placeLaneBoxes(real, lanes []int, laneSlot, itemOf []int32) {
	nodes := env.nodes
	n := len(nodes)
	for k, nodeIdx := range real {
		a := (env.bandStart[env.itemRank[k]] + env.bandEnd[env.itemRank[k]]) / 2.0
		nodes[nodeIdx].X = env.px(env.coord[k], a)
		nodes[nodeIdx].Y = env.py(env.coord[k], a)
	}
	for k, laneIdx := range lanes {
		c := (env.laneStart[k] + env.laneStart[k+1]) / 2.0
		sz := env.laneStart[k+1] - env.laneStart[k]
		lane := &nodes[laneIdx]
		if env.sideways {
			lane.X = env.length / 2.0
			lane.Y = c
			lane.W = env.length
			lane.H = sz
		} else {
			lane.X = c
			lane.Y = env.length / 2.0
			lane.W = sz
			lane.H = env.length
		}
		lane.PadTop = env.head
	}

	// Groups inside a lane are drawn around their members, deepest first.
	depthOf := make([]int, n)
	var inner []int
	for i := range n {
		if !nodes[i].IsGroup || laneSlot[i] >= 0 || itemOf[i] >= 0 {
			continue
		}
		d := 0
		p := nodes[i].Parent
		for p >= 0 && d < maxLaneHops {
			d++
			p = nodes[p].Parent
		}
		depthOf[i] = d
		inner = append(inner, i)
	}
	slices.SortStableFunc(inner, func(a, b int) int {
		if c := cmp.Compare(depthOf[b], depthOf[a]); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
	bbox := make([][4]float64, n)
	for i := range bbox {
		bbox[i] = [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	}
	grow := func(g int, c *CNode) {
		b := &bbox[g]
		if c.X-c.W/2.0 < b[0] {
			b[0] = c.X - c.W/2.0
		}
		if c.Y-c.H/2.0 < b[1] {
			b[1] = c.Y - c.H/2.0
		}
		if c.X+c.W/2.0 > b[2] {
			b[2] = c.X + c.W/2.0
		}
		if c.Y+c.H/2.0 > b[3] {
			b[3] = c.Y + c.H/2.0
		}
	}
	for _, i := range real {
		p := nodes[i].Parent
		if p >= 0 && laneSlot[p] < 0 {
			grow(int(p), &nodes[i])
		}
	}
	for _, g := range inner {
		if math.IsInf(bbox[g][0], 1) {
			continue
		}
		bx0, by0, bx1, by1 := bbox[g][0], bbox[g][1], bbox[g][2], bbox[g][3]
		c := &nodes[g]
		w := max(bx1-bx0+2.0*c.PadX, c.MinW)
		c.X = (bx0 + bx1) / 2.0
		c.W = w
		c.Y = (by0 - c.PadTop + by1 + c.PadBottom) / 2.0
		c.H = by1 - by0 + c.PadTop + c.PadBottom
		p := c.Parent
		if p >= 0 && laneSlot[p] < 0 {
			cp := *c
			grow(int(p), &cp)
		}
	}
}

func (env *laneRouteEnv) routeLaneEdges() ([]bool, []bool, int) {
	nodes := env.nodes
	edges := env.edges
	ledges := env.ledges
	edgeOf := env.edgeOf
	m := len(ledges)
	itemRank := env.itemRank
	coord := env.coord
	depth := env.depth
	bandStart := env.bandStart
	bandEnd := env.bandEnd
	firstDummy := env.firstDummy
	labelItem := env.labelItem
	span := env.span
	axis := env.axis

	used := make([]bool, env.laneCount)

	for i := range edges {
		edges[i].Route = edges[i].Route[:0]
	}
	for k := range m {
		e := &ledges[k]
		out := &edges[edgeOf[k]]
		a, b := e.Tail, e.Head
		if e.Reversed {
			a, b = e.Head, e.Tail
		}
		pts := []float64{
			coord[a],
			bandEnd[itemRank[a]] - (bandEnd[itemRank[a]]-bandStart[itemRank[a]]-depth[a])/2.0,
		}
		d0 := firstDummy[k]
		if d0 >= 0 {
			d0u := int(d0)
			for d := d0u; d < d0u+span[k]-1; d++ {
				pts = append(pts, coord[d], bandStart[itemRank[d]])
				if bandEnd[itemRank[d]] > bandStart[itemRank[d]] {
					pts = append(pts, coord[d], bandEnd[itemRank[d]])
				}
			}
		}
		pts = append(pts,
			coord[b],
			bandStart[itemRank[b]]+(bandEnd[itemRank[b]]-bandStart[itemRank[b]]-depth[b])/2.0,
		)
		route := make([]float64, 0, (len(pts)/2)*3)
		for i := 0; i+1 < len(pts); i += 2 {
			route = append(route, env.px(pts[i], pts[i+1]), env.py(pts[i], pts[i+1]), axis)
		}
		if e.Reversed && len(route) >= 3 {
			i := 0
			j := len(route) - 3
			for i < j {
				route[i], route[j] = route[j], route[i]
				route[i+1], route[j+1] = route[j+1], route[i+1]
				i += 3
				j -= 3
			}
		}
		rlen := len(route)
		label := labelItem[k]
		if label >= 0 {
			lu := int(label)
			mid := (bandStart[itemRank[lu]] + bandEnd[itemRank[lu]]) / 2.0
			out.LabelX = env.px(coord[lu], mid)
			out.LabelY = env.py(coord[lu], mid)
		} else if rlen >= 3 {
			out.LabelX = (route[0] + route[rlen-3]) / 2.0
			out.LabelY = (route[1] + route[rlen-2]) / 2.0
		}
		out.Route = route
	}

	// An edge that starts or ends at a lane or a group runs straight to its border.
	for i := range edges {
		e := &edges[i]
		if len(e.Route) > 0 || e.Src == e.Dst {
			continue
		}
		a := &nodes[e.Src]
		b := &nodes[e.Dst]
		ax, ay := laneBorder(a, b)
		bx, by := laneBorder(b, a)
		flat := 0.0
		if math.Abs(bx-ax) > math.Abs(by-ay) {
			flat = 1.0
		}
		e.Route = []float64{ax, ay, flat, bx, by, flat}
		e.LabelX = (ax + bx) / 2.0
		e.LabelY = (ay + by) / 2.0
	}

	// A handoff can leave towards the other lane, then arrive along the flow (or vice versa).
	routed := make([]bool, m)
	routePoints := 0
	for i := range edges {
		routePoints += len(edges[i].Route) / 3
	}
	work := saturatingMul(m, env.realCount+len(edges)+routePoints)
	if work <= routeBudget {
		hr := newLaneHandoffRouter(env, routed, used, work)
		hr.routeAll()
	}

	return routed, used, work
}

type laneHandoffRouter struct {
	env    *laneRouteEnv
	labels [][2]float64
	routed []bool
	used   []bool
	work   int
}

func newLaneHandoffRouter(env *laneRouteEnv, routed, used []bool, work int) *laneHandoffRouter {
	labels := make([][2]float64, len(env.edges))
	for i := range env.edges {
		e := &env.edges[i]
		if env.sideways {
			labels[i] = [2]float64{e.LabelY, env.flip(e.LabelX)}
		} else {
			labels[i] = [2]float64{e.LabelX, env.flip(e.LabelY)}
		}
	}
	return &laneHandoffRouter{env: env, labels: labels, routed: routed, used: used, work: work}
}

func (hr *laneHandoffRouter) amid(i int) float64 {
	return (hr.env.bandStart[hr.env.itemRank[i]] + hr.env.bandEnd[hr.env.itemRank[i]]) / 2.0
}

func laneRectOverlaps(c0, a0, c1, a1, lc, la, cw, ah float64) bool {
	return c1 > lc-cw/2.0 && c0 < lc+cw/2.0 && a1 > la-ah/2.0 && a0 < la+ah/2.0
}

func (hr *laneHandoffRouter) isClear(c0, a0, c1, a1 float64, src, dst, ei int) bool {
	env := hr.env
	for i := range env.realCount {
		if i != src && i != dst && laneRectOverlaps(c0, a0, c1, a1, env.coord[i], hr.amid(i), env.size[i]+8.0, env.depth[i]+8.0) {
			return false
		}
	}
	for i := range env.edges {
		e := &env.edges[i]
		if i == ei || e.LabelW <= 0.0 || e.Src == e.Dst {
			continue
		}
		lw, lh := e.LabelW, e.LabelH
		if env.sideways {
			lw, lh = e.LabelH, e.LabelW
		}
		if laneRectOverlaps(c0, a0, c1, a1, hr.labels[i][0], hr.labels[i][1], lw, lh) {
			return false
		}
	}
	return true
}

func (hr *laneHandoffRouter) crossings(x0, y0, x1, y1 float64, ei int) int {
	edges := hr.env.edges
	count := 0
	for i := range edges {
		if i == ei {
			continue
		}
		route := edges[i].Route
		for j := 3; j < len(route); j += 3 {
			if max(route[j-3], route[j]) > x0 &&
				min(route[j-3], route[j]) < x1 &&
				max(route[j-2], route[j+1]) > y0 &&
				min(route[j-2], route[j+1]) < y1 {
				count++
				break
			}
		}
	}
	return count
}

func (hr *laneHandoffRouter) meets(x, y float64, ei int) int {
	edges := hr.env.edges
	count := 0
	for i := range edges {
		route := edges[i].Route
		if i == ei || len(route) == 0 {
			continue
		}
		last := len(route) - 3
		if (math.Abs(route[0]-x) < 1.0 && math.Abs(route[1]-y) < 1.0) ||
			(math.Abs(route[last]-x) < 1.0 && math.Abs(route[last+1]-y) < 1.0) {
			count++
		}
	}
	return count
}

func (hr *laneHandoffRouter) retraces(x0, y0, x1, y1 float64, ei int) bool {
	edges := hr.env.edges
	upright := math.Abs(x1-x0) < 0.5
	lo, hi, line := min(x0, x1), max(x0, x1), y0
	uOff, vOff := 1, 0
	if upright {
		lo, hi, line = min(y0, y1), max(y0, y1), x0
		uOff, vOff = 0, 1
	}
	curSrc, curDst := edges[ei].Src, edges[ei].Dst
	for i := range edges {
		other := &edges[i]
		if i == ei || other.Src == curSrc || other.Dst == curDst {
			continue
		}
		if segRetracesRoute(other.Route, uOff, vOff, line, lo, hi) {
			return true
		}
	}
	return false
}

func segRetracesRoute(route []float64, uOff, vOff int, line, lo, hi float64) bool {
	for j := 3; j < len(route); j += 3 {
		u0, u1 := route[j-3+uOff], route[j+uOff]
		if math.Abs(u0-line) >= laneNear || math.Abs(u1-line) >= laneNear {
			continue
		}
		v0, v1 := route[j-3+vOff], route[j+vOff]
		if min(hi, max(v0, v1))-max(lo, min(v0, v1)) > 1.0 {
			return true
		}
	}
	return false
}

func (hr *laneHandoffRouter) routeAll() {
	env := hr.env
	for k := range env.ledges {
		e := &env.ledges[k]
		a, b := e.Tail, e.Head
		if env.laneOfItem[a] == env.laneOfItem[b] || math.Abs(env.coord[b]-env.coord[a]) < 1.0 {
			continue
		}
		ei := env.edgeOf[k]
		ac, bc := env.coord[a], env.coord[b]
		aa, ba := hr.amid(a), hr.amid(b)
		dc, da := jsSign(bc-ac), jsSign(ba-aa)

		cornerA := [6]float64{ac + dc*env.size[a]/2.0, aa, bc, aa, bc, ba - da*env.depth[b]/2.0}
		if hr.attempt(k, ei, a, b, cornerA[:], 2.0) {
			continue
		}
		cornerB := [6]float64{ac, aa + da*env.depth[a]/2.0, ac, ba, bc - dc*env.size[b]/2.0, ba}
		if hr.attempt(k, ei, a, b, cornerB[:], 2.0) {
			continue
		}
		if hr.work <= routeBudget/laneRelay {
			hr.routeAround(k, ei, a, b, ac, bc, aa, ba)
		}
	}
}

func (hr *laneHandoffRouter) pickLabelPos(k, ei int, pts []float64) (float64, float64, bool) {
	env := hr.env
	e := &env.ledges[k]
	outLW, outLH := env.edges[ei].LabelW, env.edges[ei].LabelH
	if outLW <= 0.0 {
		return 0, 0, true
	}
	cw, ah := e.LabelW, e.LabelH
	lc, la, longest := 0.0, 0.0, -1.0
	for p := 2; p < len(pts); p += 2 {
		cc := (pts[p-2] + pts[p]) / 2.0
		ca := (pts[p-1] + pts[p+1]) / 2.0
		across := math.Abs(pts[p] - pts[p-2])
		alongLen := math.Abs(pts[p+1] - pts[p-1])
		run := across + alongLen
		fits := alongLen >= ah+8.0
		if across > 0.0 {
			fits = across >= cw+8.0
		}
		if run <= longest || !fits || cc-cw/2.0 < 0.0 || cc+cw/2.0 > env.breadthTotal || ca-ah/2.0 < 0.0 || ca+ah/2.0 > env.length {
			continue
		}
		if !hr.isClear(cc-cw/2.0, ca-ah/2.0, cc+cw/2.0, ca+ah/2.0, -1, -1, ei) {
			continue
		}
		lx, ly := env.px(cc, ca), env.py(cc, ca)
		if hr.crossings(lx-outLW/2.0, ly-outLH/2.0, lx+outLW/2.0, ly+outLH/2.0, ei) == 0 {
			lc, la, longest = cc, ca, run
		}
	}
	return lc, la, longest >= 0.0
}

func (hr *laneHandoffRouter) attempt(k, ei, a, b int, pts []float64, margin float64) bool {
	env := hr.env
	for p := 2; p < len(pts); p += 2 {
		if !hr.isClear(
			min(pts[p-2], pts[p])-margin, min(pts[p-1], pts[p+1])-margin,
			max(pts[p-2], pts[p])+margin, max(pts[p-1], pts[p+1])+margin,
			a, b, ei,
		) {
			return false
		}
		if hr.retraces(env.px(pts[p-2], pts[p-1]), env.py(pts[p-2], pts[p-1]), env.px(pts[p], pts[p+1]), env.py(pts[p], pts[p+1]), ei) {
			return false
		}
	}
	lc, la, okLabel := hr.pickLabelPos(k, ei, pts)
	if !okLabel {
		return false
	}
	way := buildRoundedWay(pts)
	newRoute := make([]float64, 0, (len(way)/2)*3)
	for wp := 0; wp < len(way); wp += 2 {
		crosswise := (wp == 0 && way[0] != way[2]) || (wp > 0 && way[wp] != way[wp-2])
		ptAxis := env.axis
		if crosswise {
			ptAxis = 1.0 - env.axis
		}
		newRoute = append(newRoute, env.px(way[wp], way[wp+1]), env.py(way[wp], way[wp+1]), ptAxis)
	}
	env.edges[ei].Route = newRoute
	if env.edges[ei].LabelW > 0.0 {
		env.edges[ei].LabelX = env.px(lc, la)
		env.edges[ei].LabelY = env.py(lc, la)
		hr.labels[ei] = [2]float64{lc, la}
	}
	hr.routed[k] = true
	return true
}

func buildRoundedWay(pts []float64) []float64 {
	way := []float64{pts[0], pts[1]}
	for p := 2; p < len(pts); p += 2 {
		dx, dy := pts[p]-pts[p-2], pts[p+1]-pts[p-1]
		run := math.Abs(dx) + math.Abs(dy)
		first, last := 0.0, 0.0
		if p > 2 {
			first = laneTurn
		}
		if p+2 < len(pts) {
			last = laneTurn
		}
		if run > first+last+1.0 {
			if first > 0.0 {
				way = append(way, pts[p-2]+(dx/run)*first, pts[p-1]+(dy/run)*first)
			}
			if last > 0.0 {
				way = append(way, pts[p]-(dx/run)*last, pts[p+1]-(dy/run)*last)
			}
		}
		way = append(way, pts[p], pts[p+1])
	}
	return way
}

func (hr *laneHandoffRouter) routeAround(k, ei, a, b int, ac, bc, aa, ba float64) {
	env := hr.env
	type aroundCand struct {
		pts  [8]float64
		cost float64
		lane int
	}
	var around []aroundCand
	candLanes := [2]int{env.laneOfItem[a], env.laneOfItem[b]}
	if env.laneOfItem[a] < env.laneOfItem[b] {
		candLanes = [2]int{env.laneOfItem[b], env.laneOfItem[a]}
	}
	for _, lane := range candLanes {
		inset := max(env.pad[lane]-laneLeg, min(env.pad[lane]/2.0, laneMargin-laneLeg))
		for _, ch := range [2]float64{env.laneStart[lane] + inset, env.laneStart[lane+1] - inset} {
			if math.Abs(ch-ac) < env.size[a]/2.0+4.0 || math.Abs(ch-bc) < env.size[b]/2.0+4.0 {
				continue
			}
			pts := [8]float64{
				ac + jsSign(ch-ac)*env.size[a]/2.0, aa, ch, aa,
				ch, ba, bc + jsSign(ch-bc)*env.size[b]/2.0, ba,
			}
			cost := float64(hr.meets(env.px(pts[0], pts[1]), env.py(pts[0], pts[1]), ei)+hr.meets(env.px(pts[6], pts[7]), env.py(pts[6], pts[7]), ei)) * 1e6
			for p := 2; p < len(pts); p += 2 {
				x0, y0 := env.px(pts[p-2], pts[p-1]), env.py(pts[p-2], pts[p-1])
				x1, y1 := env.px(pts[p], pts[p+1]), env.py(pts[p], pts[p+1])
				cost += float64(hr.crossings(min(x0, x1), min(y0, y1), max(x0, x1), max(y0, y1), ei))*1e6 + math.Abs(x1-x0) + math.Abs(y1-y0)
			}
			around = append(around, aroundCand{pts: pts, cost: cost, lane: lane})
		}
	}
	slices.SortStableFunc(around, func(p, q aroundCand) int {
		return totalCmp(p.cost, q.cost)
	})
	for i := range around {
		if !hr.attempt(k, ei, a, b, around[i].pts[:], 1.0) {
			continue
		}
		hr.used[around[i].lane] = true
		break
	}
}

func saturatingMul(a, b int) int {
	if a == 0 || b == 0 {
		return 0
	}
	if a > math.MaxInt/b {
		return math.MaxInt
	}
	return a * b
}

// laneBorder returns the point where the line from one box's center to another's leaves the first box.
// When the other center is inside the box, the point is on the nearest side instead.
func laneBorder(from, to *CNode) (float64, float64) {
	dx := to.X - from.X
	dy := to.Y - from.Y
	hw := max(from.W/2.0, 0.5)
	hh := max(from.H/2.0, 0.5)
	if math.Abs(dx) < hw && math.Abs(dy) < hh {
		toSide := hw - math.Abs(dx)
		toEnd := hh - math.Abs(dy)
		if toSide < toEnd {
			if dx < 0.0 {
				return from.X - hw, to.Y
			}
			return from.X + hw, to.Y
		}
		if dy < 0.0 {
			return to.X, from.Y - hh
		}
		return to.X, from.Y + hh
	}
	sx := math.Inf(1)
	if dx != 0.0 {
		sx = hw / math.Abs(dx)
	}
	sy := math.Inf(1)
	if dy != 0.0 {
		sy = hh / math.Abs(dy)
	}
	scale := min(sx, sy)
	return from.X + dx*scale, from.Y + dy*scale
}
