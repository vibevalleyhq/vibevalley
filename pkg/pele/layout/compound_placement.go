package layout

import "slices"

import "math"

type levelBuilder struct {
	lv        *level
	allLevels []level
	levelIdx  map[int32]int
	nodes     []CNode
	edges     []CEdge
	local     []int
	keyed     bool
	key       []float64
	fg        *flatGuide
	sized     bool
	vertical  bool
	start     side
}

func (b *levelBuilder) itemLNode(item int) LNode {
	node := &b.nodes[item]
	var ln LNode
	if b.sized {
		if b.vertical {
			ln = NewLNode(node.W, node.H, KindNode)
		} else {
			ln = NewLNode(node.H, node.W, KindNode)
		}
	} else {
		ln = NewLNode(0.0, 0.0, KindNode)
	}
	if node.IsGroup {
		ln.Span = min(node.Span, ln.W-2.0*node.PadX)
	} else {
		ln.Span = node.Span
	}
	if b.keyed {
		ln.Key = b.key[item]
	} else {
		ln.Key = math.NaN()
	}
	return ln
}

func (b *levelBuilder) held(item, ei int, out bool) bool {
	return b.nodes[item].IsGroup && endpointBelow(item, &b.edges[ei], out)
}

func (b *levelBuilder) offset(item, ei int, out bool) float64 {
	if !b.sized || !b.nodes[item].IsGroup || !endpointBelow(item, &b.edges[ei], out) {
		return 0.0
	}
	childLv := &b.allLevels[b.levelIdx[int32(item)]]
	pKey := ei * 2
	if !out {
		pKey++
	}
	port := &childLv.ports[childLv.portOf[pKey]]
	if b.vertical {
		return port.px - b.nodes[item].W/2.0
	}
	return port.py - b.nodes[item].H/2.0
}

func (b *levelBuilder) portKey(i int) float64 {
	port := &b.lv.ports[i]
	if !b.keyed {
		return math.NaN()
	}
	if port.out {
		return b.key[b.edges[port.e].Dst]
	}
	return b.key[b.edges[port.e].Src]
}

func (b *levelBuilder) guideHint(i int) (float64, bool) {
	port := &b.lv.ports[i]
	if b.fg == nil {
		return math.NaN(), true
	}
	le := b.fg.ledgeOf[port.e]
	if le < 0 || b.lv.id < 0 || !port.out || port.side != startSide(b.lv.dir).opposite() {
		return math.NaN(), true
	}
	points := b.fg.ledges[le].Points
	inside := b.key[b.edges[port.e].Src]
	outside := 0.0
	lastR := float64(b.fg.last[b.lv.id])
	for idx := 0; idx+1 < len(points); idx += 2 {
		if points[idx] == lastR {
			inside = points[idx+1]
		}
		if points[idx] == lastR+1.0 {
			outside = points[idx+1]
		}
	}
	return inside + outside*1e-6, true
}

func (b *levelBuilder) portHint(i int) float64 {
	port := &b.lv.ports[i]
	if !math.IsNaN(port.hint) || !b.keyed {
		return port.hint
	}
	h, _ := b.guideHint(i)
	return h
}

func (b *levelBuilder) addEndPort(i int, lnodes []LNode, ledges []LEdge) ([]LNode, []LEdge) {
	port := &b.lv.ports[i]
	k := KindEndPort
	if port.side == b.start {
		k = KindStartPort
	}
	ln := NewLNode(0.0, 0.0, k)
	ln.Key = b.portKey(i)
	ln.Hint = b.portHint(i)
	d := len(lnodes)
	lnodes = append(lnodes, ln)
	var edge LEdge
	if port.out {
		edge = NewLEdge(b.local[port.inner], d, 1, 0.0, 0.0)
		edge.TailDX = b.offset(port.inner, port.e, true)
		edge.TailFixed = b.held(port.inner, port.e, true)
	} else {
		edge = NewLEdge(d, b.local[port.inner], 1, 0.0, 0.0)
		edge.HeadDX = b.offset(port.inner, port.e, false)
		edge.HeadFixed = b.held(port.inner, port.e, false)
	}
	return lnodes, append(ledges, edge)
}

func buildLevel(
	lv *level,
	allLevels []level,
	levelIdx map[int32]int,
	nodes []CNode,
	edges []CEdge,
	local []int,
	keyed bool,
	key []float64,
	fg *flatGuide,
	sized bool,
) ([]LNode, []LEdge, []int32) {
	b := &levelBuilder{
		lv: lv, allLevels: allLevels, levelIdx: levelIdx, nodes: nodes, edges: edges,
		local: local, keyed: keyed, key: key, fg: fg, sized: sized,
		vertical: lv.dir.IsVertical(), start: startSide(lv.dir),
	}
	lnodes := make([]LNode, 0, len(lv.items)+len(lv.ports))
	ledges := make([]LEdge, 0, len(lv.edges)+len(lv.ports))
	for i, item := range lv.items {
		local[item] = i
		lnodes = append(lnodes, b.itemLNode(item))
	}
	for _, le := range lv.edges {
		e := &edges[le.e]
		edge := NewLEdge(local[le.a], local[le.b], e.MinLen, 0.0, 0.0)
		if sized {
			if b.vertical {
				edge.LabelW, edge.LabelH = e.LabelW, e.LabelH
			} else {
				edge.LabelW, edge.LabelH = e.LabelH, e.LabelW
			}
			edge.TailDX = b.offset(le.a, le.e, true)
			edge.HeadDX = b.offset(le.b, le.e, false)
			edge.TailFixed = b.held(le.a, le.e, true)
			edge.HeadFixed = b.held(le.b, le.e, false)
		}
		ledges = append(ledges, edge)
	}
	dummies := make([]int32, len(lv.ports))
	for i := range dummies {
		dummies[i] = -1
	}
	for i := range lv.ports {
		port := &lv.ports[i]
		if port.side == b.start || port.side == b.start.opposite() {
			lnodes, ledges = b.addEndPort(i, lnodes, ledges)
			dummies[i] = int32(len(lnodes) - 1)
		} else if port.side == sideTop || port.side == sideLeft {
			lnodes[local[port.inner]].Pin = -1
		} else {
			lnodes[local[port.inner]].Pin = 1
		}
	}
	return lnodes, ledges, dummies
}

func cloneLEdges(src []LEdge) []LEdge {
	dst := make([]LEdge, len(src))
	copy(dst, src)
	for i := range src {
		if src[i].Points != nil {
			pts := make([]float64, len(src[i].Points))
			copy(pts, src[i].Points)
			dst[i].Points = pts
		}
	}
	return dst
}

func placeCompound(
	order []level,
	levelIdx map[int32]int,
	nodes []CNode,
	edges []CEdge,
	local []int,
	opt LayeredOptions,
	ordered bool,
	keyed bool,
	key []float64,
	fg *flatGuide,
	laid map[int32][]cachedLayout,
	total *CompoundResult,
) {
	// Rank parents first to determine which group sides edges cross.
	for q := range order {
		for pi := range order[q].ports {
			p := order[q].ports[pi]
			if nodes[p.inner].IsGroup && endpointBelow(p.inner, &edges[p.e], p.out) {
				childIdx := levelIdx[int32(p.inner)]
				pKey := p.e * 2
				if !p.out {
					pKey++
				}
				pIdx := order[childIdx].portOf[pKey]
				order[childIdx].ports[pIdx].side = p.side
			}
		}
		if len(order[q].edges) == 0 {
			continue
		}
		needed := false
		for _, le := range order[q].edges {
			e := &edges[le.e]
			if (nodes[le.a].IsGroup && e.Src != le.a) || (nodes[le.b].IsGroup && e.Dst != le.b) {
				needed = true
				break
			}
		}
		if !needed {
			continue
		}
		lnodes, ledges, _ := buildLevel(&order[q], order, levelIdx, nodes, edges, local, keyed, key, fg, false)
		Orient(lnodes, ledges)
		Rank(lnodes, ledges, 1)
		start := startSide(order[q].dir)
		for i, le := range order[q].edges {
			e := &edges[le.e]
			aAbove := !ledges[i].Reversed
			if nodes[le.a].IsGroup && e.Src != le.a {
				childIdx := levelIdx[int32(le.a)]
				pIdx := order[childIdx].portOf[le.e*2]
				if aAbove {
					order[childIdx].ports[pIdx].side = start.opposite()
				} else {
					order[childIdx].ports[pIdx].side = start
				}
			}
			if nodes[le.b].IsGroup && e.Dst != le.b {
				childIdx := levelIdx[int32(le.b)]
				pIdx := order[childIdx].portOf[le.e*2+1]
				if aAbove {
					order[childIdx].ports[pIdx].side = start
				} else {
					order[childIdx].ports[pIdx].side = start.opposite()
				}
			}
		}
	}

	// Lay out children first so their sizes are known.
	for q := len(order) - 1; q >= 0; q-- {
		levelID := order[q].id
		levelDir := order[q].dir
		vertical := levelDir.IsVertical()
		flip := levelDir.IsFlipped()
		lnodes, ledges, dummies := buildLevel(&order[q], order, levelIdx, nodes, edges, local, keyed, key, fg, true)

		var size LayeredResult
		if !ordered {
			size = Layered(lnodes, ledges, opt)
		} else {
			given := make([]float64, 0, len(lnodes)*7+len(ledges)*9)
			for i := range lnodes {
				ln := &lnodes[i]
				given = append(given, ln.W, ln.H, float64(ln.Kind), float64(ln.Pin), ln.Hint, ln.Key, ln.Span)
			}
			for i := range ledges {
				le := &ledges[i]
				tf, hf := 0.0, 0.0
				if le.TailFixed {
					tf = 1.0
				}
				if le.HeadFixed {
					hf = 1.0
				}
				given = append(given, float64(le.Tail), float64(le.Head), float64(le.MinLen), le.LabelW, le.LabelH, le.TailDX, le.HeadDX, tf, hf)
			}
			past := laid[levelID]
			hitIdx := -1
			for idx := range past {
				p := &past[idx]
				if len(p.given) != len(given) {
					continue
				}
				match := true
				for j := range given {
					if !sameF64Bits(p.given[j], given[j]) {
						match = false
						break
					}
				}
				if match {
					hitIdx = idx
					break
				}
			}
			if hitIdx >= 0 {
				hit := &past[hitIdx]
				lnodes = make([]LNode, len(hit.lnodes))
				copy(lnodes, hit.lnodes)
				ledges = cloneLEdges(hit.ledges)
				size = hit.size
			} else {
				size = Layered(lnodes, ledges, opt)
				lnCopy := make([]LNode, len(lnodes))
				copy(lnCopy, lnodes)
				laid[levelID] = append(past, cachedLayout{
					given:  given,
					lnodes: lnCopy,
					ledges: cloneLEdges(ledges),
					size:   size,
				})
			}
		}

		contentW, contentH := size.Height, size.Width
		if vertical {
			contentW, contentH = size.Width, size.Height
		}
		var padX, padTop, padBottom, minW float64
		if levelID >= 0 {
			g := &nodes[levelID]
			padX, padTop, padBottom, minW = g.PadX, g.PadTop, g.PadBottom, g.MinW
		}
		boxW := max(contentW+2.0*padX, minW)
		boxH := contentH + padTop + padBottom
		offX := (boxW - contentW) / 2.0
		offY := padTop
		tx := func(lx, ly float64) float64 {
			if vertical {
				return offX + lx
			}
			if flip {
				return offX + (size.Height - ly)
			}
			return offX + ly
		}
		ty := func(lx, ly float64) float64 {
			if vertical {
				if flip {
					return offY + (size.Height - ly)
				}
				return offY + ly
			}
			return offY + lx
		}
		axis := 1.0
		if vertical {
			axis = 0.0
		}
		convert := func(points []float64) []float64 {
			out := make([]float64, 0, (len(points)/2)*3)
			for i := 0; i+1 < len(points); i += 2 {
				out = append(out, tx(points[i], points[i+1]), ty(points[i], points[i+1]), axis)
			}
			return out
		}

		for i, item := range order[q].items {
			nodes[item].X = tx(lnodes[i].X, lnodes[i].Y)
			nodes[item].Y = ty(lnodes[i].X, lnodes[i].Y)
		}
		for i, le := range order[q].edges {
			edge := &ledges[i]
			order[q].routes[le.e] = convert(edge.Points)
			e := &edges[le.e]
			if e.LabelW > 0.0 {
				e.LabelX = tx(edge.LabelX, edge.LabelY)
				e.LabelY = ty(edge.LabelX, edge.LabelY)
			}
		}
		k := len(order[q].edges)
		for i := 0; i < len(order[q].ports); i++ {
			dummyID := dummies[i]
			portE := order[q].ports[i].e
			portInner := order[q].ports[i].inner
			portOut := order[q].ports[i].out
			portSide := order[q].ports[i].side
			if dummyID >= 0 {
				route := convert(ledges[k].Points)
				k++
				at := 0
				if portOut {
					at = len(route) - 3
				}
				bx := route[at]
				by := route[at+1]
				switch portSide {
				case sideTop:
					by = 0.0
				case sideBottom:
					by = boxH
				case sideLeft:
					bx = 0.0
				case sideRight:
					bx = boxW
				}
				if portOut {
					route = append(route, bx, by, axis)
				} else {
					newRoute := make([]float64, len(route)+3)
					newRoute[0] = bx
					newRoute[1] = by
					newRoute[2] = axis
					copy(newRoute[3:], route)
					route = newRoute
				}
				order[q].ports[i].px = bx
				order[q].ports[i].py = by
				order[q].ports[i].route = route
				continue
			}
			item := &nodes[portInner]
			ix := item.X
			iy := item.Y
			if item.IsGroup && endpointBelow(portInner, &edges[portE], portOut) {
				childIdx := levelIdx[int32(portInner)]
				pKey := portE * 2
				if !portOut {
					pKey++
				}
				innerPIdx := order[childIdx].portOf[pKey]
				innerPort := &order[childIdx].ports[innerPIdx]
				ix += innerPort.px - item.W/2.0
				iy += innerPort.py - item.H/2.0
			} else {
				switch portSide {
				case sideTop:
					iy -= item.H / 2.0
				case sideBottom:
					iy += item.H / 2.0
				case sideLeft:
					ix -= item.W / 2.0
				case sideRight:
					ix += item.W / 2.0
				}
			}
			bx := ix
			by := iy
			switch portSide {
			case sideTop:
				by = 0.0
			case sideBottom:
				by = boxH
			case sideLeft:
				bx = 0.0
			case sideRight:
				bx = boxW
			}
			a := 1.0
			if portSide == sideTop || portSide == sideBottom {
				a = 0.0
			}
			order[q].ports[i].px = bx
			order[q].ports[i].py = by
			if portOut {
				order[q].ports[i].route = []float64{ix, iy, a, bx, by, a}
			} else {
				order[q].ports[i].route = []float64{bx, by, a, ix, iy, a}
			}
		}

		if levelID >= 0 {
			g := &nodes[levelID]
			g.W = boxW
			g.H = boxH
		} else {
			*total = CompoundResult{Width: boxW, Height: boxH}
		}
	}

	for q := range order {
		ox := order[q].x
		oy := order[q].y
		for _, item := range order[q].items {
			nodes[item].X += ox
			nodes[item].Y += oy
			if nodes[item].IsGroup {
				childIdx := levelIdx[int32(item)]
				order[childIdx].x = nodes[item].X - nodes[item].W/2.0
				order[childIdx].y = nodes[item].Y - nodes[item].H/2.0
			}
		}
	}

	appendPart := func(route *[]float64, part []float64, ox, oy float64) {
		for i := 0; i+2 < len(part); i += 3 {
			x := part[i] + ox
			y := part[i+1] + oy
			rLen := len(*route)
			if rLen >= 3 && math.Abs((*route)[rLen-3]-x) < 0.01 && math.Abs((*route)[rLen-2]-y) < 0.01 {
				continue
			}
			*route = append(*route, x, y, part[i+2])
		}
	}

	for q := range order {
		levelID := order[q].id
		levelX := order[q].x
		levelY := order[q].y
		for _, le := range order[q].edges {
			e := &edges[le.e]
			var route []float64
			var outward []int
			item := e.Src
			for nodes[item].Parent != levelID {
				p := nodes[item].Parent
				outward = append(outward, levelIdx[p])
				item = int(p)
			}
			for _, lvIdx := range outward {
				lv := &order[lvIdx]
				pIdx := lv.portOf[le.e*2]
				appendPart(&route, lv.ports[pIdx].route, lv.x, lv.y)
			}
			appendPart(&route, order[q].routes[le.e], levelX, levelY)
			var inward []int
			item = e.Dst
			for nodes[item].Parent != levelID {
				p := nodes[item].Parent
				inward = append(inward, levelIdx[p])
				item = int(p)
			}
			for _, i := range slices.Backward(inward) {
				lv := &order[i]
				pIdx := lv.portOf[le.e*2+1]
				appendPart(&route, lv.ports[pIdx].route, lv.x, lv.y)
			}
			e.Route = route
			if e.LabelW > 0.0 {
				e.LabelX += levelX
				e.LabelY += levelY
			}
		}
	}
}
