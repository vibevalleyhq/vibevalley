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
	for i := range n {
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

		// Items: the real ones, then a dummy for every rank an edge passes through.
		dummies := 0
		span := make([]int, m)
		for k := range m {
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
		for k := range m {
			firstDummy[k] = -1
			labelItem[k] = -1
		}
		var links []int
		{
			next := len(real)
			for k := range m {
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
		for sweep := range laneSweeps {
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
		for k := range laneCount {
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
		for pass := range 4 {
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
			for k := range m {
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
		axis := 0.0
		if sideways {
			axis = 1.0
		}
		env := laneRouteEnv{
			nodes:        nodes,
			edges:        edges,
			ledges:       ledges,
			edgeOf:       edgeOf,
			realCount:    len(real),
			laneCount:    laneCount,
			itemRank:     itemRank,
			laneOfItem:   laneOfItem,
			coord:        coord,
			size:         size,
			depth:        depth,
			bandStart:    bandStart,
			bandEnd:      bandEnd,
			firstDummy:   firstDummy,
			labelItem:    labelItem,
			span:         span,
			pad:          pad,
			laneStart:    laneStart,
			breadthTotal: breadthTotal,
			length:       length,
			head:         head,
			axis:         axis,
			sideways:     sideways,
			flipped:      flipped,
		}

		env.placeLaneBoxes(real, lanes, laneSlot, itemOf)
		routed, used, work := env.routeLaneEdges()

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
	for round := range laneRounds {
		if placed.work > routeBudget/laneRelay {
			break
		}
		next := make([]bool, m)
		if round == 0 {
			copy(next, placed.routed)
		} else {
			for k := range m {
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
	for k := range m {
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
