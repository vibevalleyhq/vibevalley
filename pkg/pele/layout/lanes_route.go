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
	laneOfItem := env.laneOfItem
	coord := env.coord
	size := env.size
	depth := env.depth
	bandStart := env.bandStart
	bandEnd := env.bandEnd
	firstDummy := env.firstDummy
	labelItem := env.labelItem
	span := env.span
	pad := env.pad
	laneStart := env.laneStart
	breadthTotal := env.breadthTotal
	length := env.length
	axis := env.axis
	sideways := env.sideways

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
	// Compute saturating multiplication m * (realCount + len(edges) + routePoints).
	work := saturatingMul(m, env.realCount+len(edges)+routePoints)
	if work <= routeBudget {
		amid := func(i int) float64 {
			return (bandStart[itemRank[i]] + bandEnd[itemRank[i]]) / 2.0
		}
		labels := make([][2]float64, len(edges))
		for i := range edges {
			e := &edges[i]
			if sideways {
				labels[i] = [2]float64{e.LabelY, env.flip(e.LabelX)}
			} else {
				labels[i] = [2]float64{e.LabelX, env.flip(e.LabelY)}
			}
		}
		overlaps := func(c0, a0, c1, a1, lc, la, cw, ah float64) bool {
			return c1 > lc-cw/2.0 && c0 < lc+cw/2.0 && a1 > la-ah/2.0 && a0 < la+ah/2.0
		}
		isClear := func(c0, a0, c1, a1 float64, src, dst, ei int) bool {
			for i := 0; i < env.realCount; i++ {
				if i != src && i != dst && overlaps(c0, a0, c1, a1, coord[i], amid(i), size[i]+8.0, depth[i]+8.0) {
					return false
				}
			}
			for i := range edges {
				e := &edges[i]
				if i != ei && e.LabelW > 0.0 && e.Src != e.Dst {
					lw, lh := e.LabelW, e.LabelH
					if sideways {
						lw, lh = e.LabelH, e.LabelW
					}
					if overlaps(c0, a0, c1, a1, labels[i][0], labels[i][1], lw, lh) {
						return false
					}
				}
			}
			return true
		}
		crossings := func(x0, y0, x1, y1 float64, ei int) int {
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
		meets := func(x, y float64, ei int) int {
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
		retraces := func(x0, y0, x1, y1 float64, ei int) bool {
			upright := math.Abs(x1-x0) < 0.5
			var lo, hi, line float64
			if upright {
				lo, hi = min(y0, y1), max(y0, y1)
				line = x0
			} else {
				lo, hi = min(x0, x1), max(x0, x1)
				line = y0
			}
			curSrc := edges[ei].Src
			curDst := edges[ei].Dst
			for i := range edges {
				other := &edges[i]
				if i == ei || other.Src == curSrc || other.Dst == curDst {
					continue
				}
				route := other.Route
				uOff, vOff := 1, 0
				if upright {
					uOff, vOff = 0, 1
				}
				for j := 3; j < len(route); j += 3 {
					u0 := route[j-3+uOff]
					u1 := route[j+uOff]
					if math.Abs(u0-line) < laneNear && math.Abs(u1-line) < laneNear {
						v0 := route[j-3+vOff]
						v1 := route[j+vOff]
						if min(hi, max(v0, v1))-max(lo, min(v0, v1)) > 1.0 {
							return true
						}
					}
				}
			}
			return false
		}

		for k := range m {
			e := &ledges[k]
			ei := edgeOf[k]
			a := e.Tail
			b := e.Head
			if laneOfItem[a] == laneOfItem[b] || math.Abs(coord[b]-coord[a]) < 1.0 {
				continue
			}
			ac := coord[a]
			bc := coord[b]
			aa := amid(a)
			ba := amid(b)
			dc := jsSign(bc - ac)
			da := jsSign(ba - aa)

			attempt := func(pts []float64, margin float64) bool {
				for p := 2; p < len(pts); p += 2 {
					if !isClear(
						min(pts[p-2], pts[p])-margin,
						min(pts[p-1], pts[p+1])-margin,
						max(pts[p-2], pts[p])+margin,
						max(pts[p-1], pts[p+1])+margin,
						a, b, ei,
					) {
						return false
					}
					if retraces(
						env.px(pts[p-2], pts[p-1]),
						env.py(pts[p-2], pts[p-1]),
						env.px(pts[p], pts[p+1]),
						env.py(pts[p], pts[p+1]),
						ei,
					) {
						return false
					}
				}
				lc := 0.0
				la := 0.0
				longest := -1.0
				outLW := edges[ei].LabelW
				outLH := edges[ei].LabelH
				if outLW > 0.0 {
					cw := e.LabelW
					ah := e.LabelH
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
						if run > longest &&
							fits &&
							cc-cw/2.0 >= 0.0 &&
							cc+cw/2.0 <= breadthTotal &&
							ca-ah/2.0 >= 0.0 &&
							ca+ah/2.0 <= length &&
							isClear(cc-cw/2.0, ca-ah/2.0, cc+cw/2.0, ca+ah/2.0, -1, -1, ei) {
							lx := env.px(cc, ca)
							ly := env.py(cc, ca)
							if crossings(lx-outLW/2.0, ly-outLH/2.0, lx+outLW/2.0, ly+outLH/2.0, ei) == 0 {
								lc = cc
								la = ca
								longest = run
							}
						}
					}
					if longest < 0.0 {
						return false
					}
				}

				way := []float64{pts[0], pts[1]}
				for p := 2; p < len(pts); p += 2 {
					dx := pts[p] - pts[p-2]
					dy := pts[p+1] - pts[p-1]
					run := math.Abs(dx) + math.Abs(dy)
					first := 0.0
					if p > 2 {
						first = laneTurn
					}
					last := 0.0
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
				newRoute := make([]float64, 0, (len(way)/2)*3)
				for wp := 0; wp < len(way); wp += 2 {
					var crosswise bool
					if wp == 0 {
						crosswise = way[0] != way[2]
					} else {
						crosswise = way[wp] != way[wp-2]
					}
					ptAxis := axis
					if crosswise {
						ptAxis = 1.0 - axis
					}
					newRoute = append(newRoute, env.px(way[wp], way[wp+1]), env.py(way[wp], way[wp+1]), ptAxis)
				}
				edges[ei].Route = newRoute
				if outLW > 0.0 {
					edges[ei].LabelX = env.px(lc, la)
					edges[ei].LabelY = env.py(lc, la)
					labels[ei] = [2]float64{lc, la}
				}
				routed[k] = true
				return true
			}

			cornerA := [6]float64{ac + dc*size[a]/2.0, aa, bc, aa, bc, ba - da*depth[b]/2.0}
			if attempt(cornerA[:], 2.0) {
				continue
			}
			cornerB := [6]float64{ac, aa + da*depth[a]/2.0, ac, ba, bc - dc*size[b]/2.0, ba}
			if attempt(cornerB[:], 2.0) {
				continue
			}

			if work > routeBudget/laneRelay {
				continue
			}
			type aroundCand struct {
				pts  [8]float64
				cost float64
				lane int
			}
			var around []aroundCand
			candLanes := [2]int{laneOfItem[a], laneOfItem[b]}
			if laneOfItem[a] < laneOfItem[b] {
				candLanes = [2]int{laneOfItem[b], laneOfItem[a]}
			}
			for _, lane := range candLanes {
				inset := max(pad[lane]-laneLeg, min(pad[lane]/2.0, laneMargin-laneLeg))
				for _, ch := range [2]float64{laneStart[lane] + inset, laneStart[lane+1] - inset} {
					if math.Abs(ch-ac) < size[a]/2.0+4.0 || math.Abs(ch-bc) < size[b]/2.0+4.0 {
						continue
					}
					pts := [8]float64{
						ac + jsSign(ch-ac)*size[a]/2.0,
						aa,
						ch,
						aa,
						ch,
						ba,
						bc + jsSign(ch-bc)*size[b]/2.0,
						ba,
					}
					cost := float64(meets(env.px(pts[0], pts[1]), env.py(pts[0], pts[1]), ei)+meets(env.px(pts[6], pts[7]), env.py(pts[6], pts[7]), ei)) * 1e6
					for p := 2; p < len(pts); p += 2 {
						x0 := env.px(pts[p-2], pts[p-1])
						y0 := env.py(pts[p-2], pts[p-1])
						x1 := env.px(pts[p], pts[p+1])
						y1 := env.py(pts[p], pts[p+1])
						cost += float64(crossings(min(x0, x1), min(y0, y1), max(x0, x1), max(y0, y1), ei))*1e6 + math.Abs(x1-x0) + math.Abs(y1-y0)
					}
					around = append(around, aroundCand{pts: pts, cost: cost, lane: lane})
				}
			}
			slices.SortStableFunc(around, func(p, q aroundCand) int {
				return totalCmp(p.cost, q.cost)
			})
			for i := range around {
				if !attempt(around[i].pts[:], 1.0) {
					continue
				}
				used[around[i].lane] = true
				break
			}
		}
	}

	return routed, used, work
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
