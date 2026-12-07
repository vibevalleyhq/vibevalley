package layout

import (
	"cmp"
	"math"
	"slices"
)

// Layout for swimlanes. Every top-level group is a lane: a band that runs the length of the
// diagram along the flow. Ranks are shared by all lanes, so a step sits level with the steps
// that happen at the same time in other lanes, and each node stays inside its own lane.

const (
	laneHead    = 34.0
	lanePadDef  = 24.0
	laneSweeps  = 8
	maxLaneHops = 10_000
	routeBudget = 2_000_000
	// Parallel lines closer than this are drawn as one.
	laneNear   = 4.0
	laneRounds = 3
	laneRelay  = 8
	laneTurn   = 20.0
	// The room a lane keeps beside a handoff along its margin, and how much of it is between the
	// handoff and the lane's items.
	laneMargin = 20.0
	laneLeg    = 14.0
	laneClose  = 3.0
)

func jsSign(v float64) float64 {
	if v > 0.0 {
		return 1.0
	}
	if v < 0.0 {
		return -1.0
	}
	return 0.0
}

func jsRound(v float64) int {
	return int(math.Floor(v + 0.5))
}

type lanePlaceResult struct {
	width   float64
	height  float64
	routed  []bool
	margins []bool
	work    int
}

// LaneLayout performs swimlane layout where every top-level group is a lane band along the flow.
func LaneLayout(nodes []CNode, edges []CEdge, dir Dir, opt LayeredOptions, lanePad *float64) CompoundResult {
	n := len(nodes)
	if n == 0 {
		return CompoundResult{}
	}
	padVal := lanePadDef
	if lanePad != nil {
		padVal = *lanePad
	}
	sideways := dir == DirLR || dir == DirRL
	flipped := dir == DirBT || dir == DirRL

	// Lanes in the order they were written. The graph lists groups last-declared first.
	var lanes []int
	for i := n - 1; i >= 0; i-- {
		if nodes[i].Parent < 0 && nodes[i].IsGroup {
			lanes = append(lanes, i)
		}
	}
	laneCount := max(len(lanes), 1)
	laneSlot := make([]int32, n)
	for i := range laneSlot {
		laneSlot[i] = -1
	}
	for k, id := range lanes {
		laneSlot[id] = int32(k)
	}
	hasChild := make([]bool, n)
	for i := range nodes {
		if nodes[i].Parent >= 0 {
			hasChild[nodes[i].Parent] = true
		}
	}

	// Room a lane keeps around its items, so that the groups drawn around them stay inside it.
	lanePads := make([]float64, laneCount)
	for i := range lanePads {
		lanePads[i] = padVal
	}
	endPad := padVal
	laneOf := func(i int) int {
		t := i
		room := padVal
		hops := 0
		for nodes[t].Parent >= 0 && hops < maxLaneHops {
			t = int(nodes[t].Parent)
			if laneSlot[t] < 0 {
				room += max(nodes[t].PadX, nodes[t].PadTop, nodes[t].PadBottom)
			}
			hops++
		}
		lane := int(max(laneSlot[t], 0))
		if room > lanePads[lane] {
			lanePads[lane] = room
		}
		if room > endPad {
			endPad = room
		}
		return lane
	}

	// What gets ranked and placed: nodes, and groups that are empty and so act as nodes.
	itemOf := make([]int32, n)
	for i := range itemOf {
		itemOf[i] = -1
	}
	var real []int
	for i := 0; i < n; i++ {
		if laneSlot[i] >= 0 {
			continue
		}
		if !nodes[i].IsGroup || !hasChild[i] {
			itemOf[i] = int32(len(real))
			real = append(real, i)
		}
	}
	along := func(c *CNode) float64 {
		if sideways {
			return c.W
		}
		return c.H
	}
	cross := func(c *CNode) float64 {
		if sideways {
			return c.H
		}
		return c.W
	}

	lnodes := make([]LNode, len(real))
	for k, i := range real {
		lnodes[k] = NewLNode(cross(&nodes[i]), along(&nodes[i]), KindNode)
	}
	var ledges []LEdge
	var edgeOf []int
	step := int32(1)
	{
		seen := make(map[[2]int]struct{})
		for ei := range edges {
			e := &edges[ei]
			a := itemOf[e.Src]
			b := itemOf[e.Dst]
			if a < 0 || b < 0 || a == b {
				continue
			}
			au, bu := int(a), int(b)
			key := [2]int{min(au, bu), max(au, bu)}
			if e.LabelW > 0.0 {
				step = 2
			} else if _, exists := seen[key]; exists {
				step = 2
			}
			seen[key] = struct{}{}
			lw, lh := e.LabelW, e.LabelH
			if sideways {
				lw, lh = e.LabelH, e.LabelW
			}
			ledges = append(ledges, NewLEdge(au, bu, e.MinLen, lw, lh))
			edgeOf = append(edgeOf, ei)
		}
	}
	Orient(lnodes, ledges)
	Rank(lnodes, ledges, step)

	m := len(ledges)
	itemLane := make([]int, len(real))
	for k, i := range real {
		itemLane[k] = laneOf(i)
	}

	place := func(plain, margins []bool) lanePlaceResult {
		pad := make([]float64, laneCount)
		for lane, room := range lanePads {
			if margins[lane] {
				pad[lane] = max(room, laneMargin)
			} else {
				pad[lane] = room
			}
		}
		used := make([]bool, laneCount)

		// Items: the real ones, then a dummy for every rank an edge passes through.
		dummies := 0
		span := make([]int, m)
		for k := 0; k < m; k++ {
			span[k] = absDiffInt(lnodes[ledges[k].Head].Rank, lnodes[ledges[k].Tail].Rank)
			if !plain[k] && span[k] > 1 {
				dummies += span[k] - 1
			}
		}
		direct := dummies > maxDummies
		total := len(real)
		if !direct {
			total += dummies
		}
		itemRank := make([]int, total)
		laneOfItem := make([]int, total)
		size := make([]float64, total)
		depth := make([]float64, total)
		dummy := make([]bool, total)
		maxRank := 0
		for k := 0; k < len(real); k++ {
			itemRank[k] = lnodes[k].Rank
			laneOfItem[k] = itemLane[k]
			size[k] = lnodes[k].W
			depth[k] = lnodes[k].H
			if itemRank[k] > maxRank {
				maxRank = itemRank[k]
			}
		}

		firstDummy := make([]int32, m)
		labelItem := make([]int32, m)
		for k := 0; k < m; k++ {
			firstDummy[k] = -1
			labelItem[k] = -1
		}
		var links []int
		{
			next := len(real)
			for k := 0; k < m; k++ {
				e := &ledges[k]
				a, b := e.Tail, e.Head
				if e.Reversed {
					a, b = e.Head, e.Tail
				}
				if direct || span[k] < 2 || plain[k] {
					links = append(links, a, b)
					continue
				}
				ra := itemRank[a]
				rb := itemRank[b]
				labelRank := -1
				if e.LabelW > 0.0 {
					labelRank = ra + ((rb - ra) >> 1)
					if step == 2 && (labelRank&1) == 0 {
						labelRank--
					}
				}
				firstDummy[k] = int32(next)
				prev := a
				la := laneOfItem[a]
				lb := laneOfItem[b]
				for r := ra + 1; r < rb; r++ {
					d := next
					next++
					itemRank[d] = r
					// The edge crosses from its first lane to its last one evenly along the way.
					interp := (float64(lb-la) * float64(r-ra)) / float64(rb-ra)
					laneOfItem[d] = max(0, min(laneCount-1, la+jsRound(interp)))
					dummy[d] = true
					if r == labelRank {
						size[d] = e.LabelW
						depth[d] = e.LabelH
						labelItem[k] = int32(d)
					}
					links = append(links, prev, d)
					prev = d
				}
				links = append(links, prev, b)
			}
		}

		upStart := make([]int, total+1)
		downStart := make([]int, total+1)
		for i := 0; i+1 < len(links); i += 2 {
			downStart[links[i]+1]++
			upStart[links[i+1]+1]++
		}
		for i := 0; i < total; i++ {
			upStart[i+1] += upStart[i]
			downStart[i+1] += downStart[i]
		}
		up := make([]int, len(links)/2)
		down := make([]int, len(links)/2)
		{
			uf := make([]int, total)
			df := make([]int, total)
			copy(uf, upStart[:total])
			copy(df, downStart[:total])
			for i := 0; i+1 < len(links); i += 2 {
				u, v := links[i], links[i+1]
				down[df[u]] = v
				df[u]++
				up[uf[v]] = u
				uf[v]++
			}
		}

		// Order within each rank: by lane first, then by where the item's neighbours sit.
		rows := make([][]int, maxRank+1)
		for i, r := range itemRank {
			rows[r] = append(rows[r], i)
		}
		pos := make([]float64, total)
		key := make([]float64, total)
		settleRow := func(row []int) {
			slices.SortStableFunc(row, func(a, b int) int {
				if c := cmp.Compare(laneOfItem[a], laneOfItem[b]); c != 0 {
					return c
				}
				if c := totalCmp(key[a], key[b]); c != 0 {
					return c
				}
				return cmp.Compare(a, b)
			})
			for k, item := range row {
				pos[item] = float64(k)
			}
		}
		for r := range rows {
			for k, item := range rows[r] {
				key[item] = float64(k)
			}
			settleRow(rows[r])
		}
		for sweep := 0; sweep < laneSweeps; sweep++ {
			if maxRank == 0 {
				break
			}
			downward := (sweep & 1) == 0
			for s := 1; s <= maxRank; s++ {
				rowIdx := maxRank - s
				if downward {
					rowIdx = s
				}
				row := rows[rowIdx]
				var start, list []int
				if downward {
					start, list = upStart, up
				} else {
					start, list = downStart, down
				}
				for _, i := range row {
					sum := 0.0
					count := start[i+1] - start[i]
					for _, nbr := range list[start[i]:start[i+1]] {
						sum += pos[nbr]
					}
					if count > 0 {
						key[i] = sum / float64(count)
					} else {
						key[i] = pos[i]
					}
				}
				settleRow(row)
			}
		}

		// The items of one rank that share a lane sit side by side as a run.
		gap := func(a, b int) float64 {
			if dummy[a] || dummy[b] {
				return opt.EdgeSep
			}
			return opt.NodeSep
		}
		runSize := func(row []int, from, to int) float64 {
			s := size[row[from]]
			for k := from; k < to; k++ {
				s += gap(row[k], row[k+1]) + size[row[k+1]]
			}
			return s
		}

		// Lane breadth: enough for its fullest rank, and for its title.
		breadth := make([]float64, laneCount)
		head := 0.0
		if len(lanes) > 0 {
			head = laneHead
		}
		for k, laneIdx := range lanes {
			lane := &nodes[laneIdx]
			breadth[k] = max(lane.MinW-2.0*pad[k], 0.0)
			if lane.PadTop > head {
				head = lane.PadTop
			}
		}
		for _, row := range rows {
			from := 0
			for from < len(row) {
				to := from
				for to+1 < len(row) && laneOfItem[row[to+1]] == laneOfItem[row[from]] {
					to++
				}
				s := runSize(row, from, to)
				l := laneOfItem[row[from]]
				if s > breadth[l] {
					breadth[l] = s
				}
				from = to + 1
			}
		}
		laneStart := make([]float64, laneCount+1)
		for k := 0; k < laneCount; k++ {
			laneStart[k+1] = laneStart[k] + breadth[k] + 2.0*pad[k]
		}

		// Across the flow: each lane's items start centered, then line up with their neighbours in
		// the same lane as far as the lane and the items beside them allow.
		coord := make([]float64, total)
		want := make([]float64, total)
		for _, row := range rows {
			from := 0
			for from < len(row) {
				to := from
				for to+1 < len(row) && laneOfItem[row[to+1]] == laneOfItem[row[from]] {
					to++
				}
				lane := laneOfItem[row[from]]
				at := (laneStart[lane] + pad[lane] + (laneStart[lane+1] - pad[lane]) - runSize(row, from, to)) / 2.0
				for k := from; k <= to; k++ {
					coord[row[k]] = at + size[row[k]]/2.0
					if k < to {
						at += size[row[k]] + gap(row[k], row[k+1])
					}
				}
				from = to + 1
			}
		}
		for pass := 0; pass < 4; pass++ {
			if maxRank == 0 {
				break
			}
			downward := (pass & 1) == 0
			for s := 1; s <= maxRank; s++ {
				rowIdx := maxRank - s
				if downward {
					rowIdx = s
				}
				row := rows[rowIdx]
				var start, list []int
				if downward {
					start, list = upStart, up
				} else {
					start, list = downStart, down
				}
				for _, i := range row {
					sum := 0.0
					count := 0
					for _, nbr := range list[start[i]:start[i+1]] {
						if laneOfItem[nbr] != laneOfItem[i] {
							continue
						}
						sum += coord[nbr]
						count++
					}
					if count > 0 {
						want[i] = sum / float64(count)
					} else {
						want[i] = coord[i]
					}
				}
				from := 0
				for from < len(row) {
					to := from
					for to+1 < len(row) && laneOfItem[row[to+1]] == laneOfItem[row[from]] {
						to++
					}
					lane := laneOfItem[row[from]]
					floorVal := laneStart[lane] + pad[lane]
					for k := from; k <= to; k++ {
						i := row[k]
						coord[i] = max(want[i], floorVal+size[i]/2.0)
						if k < to {
							floorVal = coord[i] + size[i]/2.0 + gap(i, row[k+1])
						}
					}
					ceilVal := laneStart[lane+1] - pad[lane]
					for k := to; k >= from; k-- {
						i := row[k]
						coord[i] = min(coord[i], ceilVal-size[i]/2.0)
						if k > from {
							ceilVal = coord[i] - size[i]/2.0 - gap(row[k-1], i)
						}
					}
					from = to + 1
				}
			}
		}

		// Along the flow: one band per rank, after the lane titles.
		bandStart := make([]float64, maxRank+1)
		bandEnd := make([]float64, maxRank+1)
		sep := make([]float64, maxRank+1)
		fullSep := opt.RankSep / float64(step)
		for i := range sep {
			sep[i] = fullSep
		}
		anyPlain := false
		for _, on := range plain {
			if on {
				anyPlain = true
				break
			}
		}
		if anyPlain {
			for i := range sep {
				sep[i] = fullSep / laneClose
			}
			for k := 0; k < m; k++ {
				e := &ledges[k]
				a, b := e.Tail, e.Head
				if e.Reversed {
					a, b = e.Head, e.Tail
				}
				if plain[k] {
					if e.LabelH <= 0.0 || span[k] > int(step) {
						continue
					}
					room := min(fullSep, (e.LabelH+2.0*laneTurn-min(depth[a], depth[b])/2.0)/float64(span[k]))
					for r := itemRank[a]; r < itemRank[b]; r++ {
						if room > sep[r] {
							sep[r] = room
						}
					}
					continue
				}
				d0 := firstDummy[k]
				if d0 < 0 || span[k] <= int(max(step*e.MinLen, 0)) {
					for r := itemRank[a]; r < itemRank[b]; r++ {
						sep[r] = fullSep
					}
					continue
				}
				d0u := int(d0)
				endD := d0u + span[k] - 1
				for dIdx := 0; dIdx < span[k]; dIdx++ {
					u := d0u + dIdx - 1
					if dIdx == 0 {
						u = a
					}
					v := b
					if d0u+dIdx < endD {
						v = d0u + dIdx
					}
					if laneOfItem[u] != laneOfItem[v] || math.Abs(coord[u]-coord[v]) >= 0.5 {
						sep[itemRank[u]] = fullSep
					}
				}
			}
		}
		at := head + endPad
		for r := 0; r <= maxRank; r++ {
			bandDepth := 0.0
			for _, i := range rows[r] {
				if depth[i] > bandDepth {
					bandDepth = depth[i]
				}
			}
			bandStart[r] = at
			bandEnd[r] = at + bandDepth
			if r == maxRank {
				at += bandDepth
			} else {
				at += bandDepth + sep[r]
			}
		}
		length := at + endPad
		breadthTotal := laneStart[laneCount]
		flip := func(a float64) float64 {
			if flipped {
				return head + length - a
			}
			return a
		}
		px := func(c, a float64) float64 {
			if sideways {
				return flip(a)
			}
			return c
		}
		py := func(c, a float64) float64 {
			if sideways {
				return c
			}
			return flip(a)
		}
		axis := 0.0
		if sideways {
			axis = 1.0
		}

		for k, nodeIdx := range real {
			a := (bandStart[itemRank[k]] + bandEnd[itemRank[k]]) / 2.0
			nodes[nodeIdx].X = px(coord[k], a)
			nodes[nodeIdx].Y = py(coord[k], a)
		}
		for k, laneIdx := range lanes {
			c := (laneStart[k] + laneStart[k+1]) / 2.0
			sz := laneStart[k+1] - laneStart[k]
			lane := &nodes[laneIdx]
			if sideways {
				lane.X = length / 2.0
				lane.Y = c
				lane.W = length
				lane.H = sz
			} else {
				lane.X = c
				lane.Y = length / 2.0
				lane.W = sz
				lane.H = length
			}
			lane.PadTop = head
		}

		// Groups inside a lane are drawn around their members, deepest first.
		depthOf := make([]int, n)
		var inner []int
		for i := 0; i < n; i++ {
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

		for i := range edges {
			edges[i].Route = edges[i].Route[:0]
		}
		for k := 0; k < m; k++ {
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
				route = append(route, px(pts[i], pts[i+1]), py(pts[i], pts[i+1]), axis)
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
				out.LabelX = px(coord[lu], mid)
				out.LabelY = py(coord[lu], mid)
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
		// Compute saturating multiplication m * (len(real) + len(edges) + routePoints).
		work := saturatingMul(m, len(real)+len(edges)+routePoints)
		if work <= routeBudget {
			amid := func(i int) float64 {
				return (bandStart[itemRank[i]] + bandEnd[itemRank[i]]) / 2.0
			}
			labels := make([][2]float64, len(edges))
			for i := range edges {
				e := &edges[i]
				if sideways {
					labels[i] = [2]float64{e.LabelY, flip(e.LabelX)}
				} else {
					labels[i] = [2]float64{e.LabelX, flip(e.LabelY)}
				}
			}
			overlaps := func(c0, a0, c1, a1, lc, la, cw, ah float64) bool {
				return c1 > lc-cw/2.0 && c0 < lc+cw/2.0 && a1 > la-ah/2.0 && a0 < la+ah/2.0
			}
			isClear := func(c0, a0, c1, a1 float64, src, dst, ei int) bool {
				for i := 0; i < len(real); i++ {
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

			for k := 0; k < m; k++ {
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
							px(pts[p-2], pts[p-1]),
							py(pts[p-2], pts[p-1]),
							px(pts[p], pts[p+1]),
							py(pts[p], pts[p+1]),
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
								lx := px(cc, ca)
								ly := py(cc, ca)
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
						newRoute = append(newRoute, px(way[wp], way[wp+1]), py(way[wp], way[wp+1]), ptAxis)
					}
					edges[ei].Route = newRoute
					if outLW > 0.0 {
						edges[ei].LabelX = px(lc, la)
						edges[ei].LabelY = py(lc, la)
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
						cost := float64(meets(px(pts[0], pts[1]), py(pts[0], pts[1]), ei)+meets(px(pts[6], pts[7]), py(pts[6], pts[7]), ei)) * 1e6
						for p := 2; p < len(pts); p += 2 {
							x0 := px(pts[p-2], pts[p-1])
							y0 := py(pts[p-2], pts[p-1])
							x1 := px(pts[p], pts[p+1])
							y1 := py(pts[p], pts[p+1])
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

		resW, resH := breadthTotal, length
		if sideways {
			resW, resH = length, breadthTotal
		}
		return lanePlaceResult{
			width:   resW,
			height:  resH,
			routed:  routed,
			margins: used,
			work:    work,
		}
	}

	plain := make([]bool, m)
	margins := make([]bool, laneCount)
	placed := place(plain, margins)
	for round := 0; round < laneRounds; round++ {
		if placed.work > routeBudget/laneRelay {
			break
		}
		next := make([]bool, m)
		if round == 0 {
			copy(next, placed.routed)
		} else {
			for k := 0; k < m; k++ {
				next[k] = plain[k] && placed.routed[k]
			}
		}
		if slices.Equal(next, plain) && slices.Equal(placed.margins, margins) {
			break
		}
		plain = next
		margins = placed.margins
		placed = place(plain, margins)
	}
	needFallback := false
	for k := 0; k < m; k++ {
		if plain[k] && !placed.routed[k] {
			needFallback = true
			break
		}
	}
	if needFallback {
		placed = place(make([]bool, m), make([]bool, laneCount))
	}
	return CompoundResult{
		Width:  placed.width,
		Height: placed.height,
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
