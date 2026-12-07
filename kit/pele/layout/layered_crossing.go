package layout

import (
	"cmp"
	"math"
	"slices"
)

const maxSweeps = 24

func sortByBary(list []int, count int, bary []float64, pos []int32, right bool, spare []int) {
	before := func(a, b int) bool {
		if bary[a] < bary[b] {
			return true
		}
		if bary[a] == bary[b] {
			if right {
				return pos[a] > pos[b]
			}
			return pos[a] < pos[b]
		}
		return false
	}
	const run = 8
	for s := 0; s < count; s += run {
		end := min(count, s+run)
		for i := s + 1; i < end; i++ {
			item := list[i]
			j := i
			for j > s && before(item, list[j-1]) {
				list[j] = list[j-1]
				j--
			}
			list[j] = item
		}
	}
	intoSpare := true
	for width := run; width < count; width *= 2 {
		var src, dst []int
		if intoSpare {
			src, dst = list[:count], spare[:count]
		} else {
			src, dst = spare[:count], list[:count]
		}
		for start := 0; start < count; start += 2 * width {
			mid := min(count, start+width)
			end := min(count, start+2*width)
			i, j, k := start, mid, start
			for i < mid && j < end {
				if before(src[j], src[i]) {
					dst[k] = src[j]
					j++
				} else {
					dst[k] = src[i]
					i++
				}
				k++
			}
			for i < mid {
				dst[k] = src[i]
				i++
				k++
			}
			for j < end {
				dst[k] = src[j]
				j++
				k++
			}
		}
		intoSpare = !intoSpare
	}
	if !intoSpare {
		copy(list[:count], spare[:count])
	}
}

func reduceCrossings(g *layeredGraph, nodes []LNode) (int, int) {
	n := g.n
	realCount := g.real
	maxRank := g.maxRank
	widest := 0
	for r := 0; r <= maxRank; r++ {
		if l := g.layerStart[r+1] - g.layerStart[r]; l > widest {
			widest = l
		}
	}
	if widest < 2 {
		return 0, 0
	}

	segCount := len(g.ef)
	var place []int
	var placeIn []int
	var places []int
	var leaving []int
	var mixed []bool
	if g.offsets {
		place = make([]int, segCount)
		placeIn = make([]int, segCount)
		places = make([]int, n)
		leaving = make([]int, len(g.succE))
		copy(leaving, g.succE)
		mixed = make([]bool, n)

		arriving := make([]int, len(g.predE))
		copy(arriving, g.predE)
		byOffset := func(list []int, from, to int, dx []float64) bool {
			for k := from + 1; k < to; k++ {
				if dx[list[k]] == dx[list[from]] {
					continue
				}
				slices.SortStableFunc(list[from:to], func(a, b int) int {
					return totalCmp(dx[a], dx[b])
				})
				return true
			}
			return false
		}
		for v := 0; v < n; v++ {
			places[v] = 1
			if byOffset(arriving, g.predStart[v], g.predStart[v+1], g.etd) {
				for k := g.predStart[v] + 1; k < g.predStart[v+1]; k++ {
					if g.etd[arriving[k]] != g.etd[arriving[k-1]] {
						places[v]++
					}
					placeIn[arriving[k]] = places[v] - 1
				}
			}
			if byOffset(leaving, g.succStart[v], g.succStart[v+1], g.efd) {
				mixed[v] = true
			}
		}
	}

	size := 1
	limit := widest
	if place != nil {
		limit = widest + segCount
	}
	for size < limit {
		size <<= 1
	}
	tree := make([]int, 2*size)
	targets := make([]int, segCount)

	countCrossings := func(order []int, pos []int32) int {
		total := 0
		for r := 0; r < maxRank; r++ {
			var southLen int
			if place != nil {
				next := 0
				for _, v := range order[g.layerStart[r+1]:g.layerStart[r+2]] {
					for _, pe := range g.predE[g.predStart[v]:g.predStart[v+1]] {
						place[pe] = next + placeIn[pe]
					}
					next += places[v]
				}
				southLen = next
			} else {
				southLen = g.layerStart[r+2] - g.layerStart[r+1]
			}
			if southLen < 2 {
				continue
			}
			t := 0
			for _, v := range order[g.layerStart[r]:g.layerStart[r+1]] {
				from := g.succStart[v]
				to := g.succStart[v+1]
				t0 := t
				if place != nil {
					for _, le := range leaving[from:to] {
						targets[t] = place[le]
						t++
					}
				} else {
					for _, se := range g.succE[from:to] {
						targets[t] = int(pos[g.et[se]])
						t++
					}
				}
				d := t - t0
				if d < 2 {
					continue
				}
				if place != nil && mixed[v] {
					for a := t0 + 1; a < t; a++ {
						item := targets[a]
						dx := g.efd[leaving[from+a-t0]]
						b := a
						for b > t0 && g.efd[leaving[from+b-1-t0]] == dx && targets[b-1] > item {
							targets[b] = targets[b-1]
							b--
						}
						targets[b] = item
					}
				} else if d <= 12 {
					for a := t0 + 1; a < t; a++ {
						item := targets[a]
						b := a
						for b > t0 && targets[b-1] > item {
							targets[b] = targets[b-1]
							b--
						}
						targets[b] = item
					}
				} else {
					slices.Sort(targets[t0:t])
				}
			}
			if t < 2 {
				continue
			}
			leaves := 1
			for leaves < southLen {
				leaves <<= 1
			}
			clear(tree[:2*leaves])
			for _, tgt := range targets[:t] {
				i := tgt + leaves
				tree[i]++
				for i > 1 {
					if (i & 1) == 0 {
						total += tree[i+1]
					}
					i >>= 1
					tree[i]++
				}
			}
		}
		return total
	}

	declared := countCrossings(g.order, g.pos)
	bary := make([]float64, n)
	moving := make([]int, widest)
	spare := make([]int, widest)

	groupParent := g.groupParent
	groupsLen := len(groupParent)
	depth := make([]int, groupsLen)
	if groupParent != nil {
		for gr := 0; gr < groupsLen; gr++ {
			p := int32(gr)
			for p >= 0 {
				depth[gr]++
				p = groupParent[p]
			}
		}
	}
	groupSum := make([]float64, groupsLen)
	groupCount := make([]int, groupsLen)
	groupFirst := make([]int, groupsLen)

	arrange := func(r int, key []float64, order []int, pos []int32) {
		grp := g.grp
		gp := groupParent
		s := g.layerStart[r]
		e := g.layerStart[r+1]
		for _, v := range order[s:e] {
			gr := grp[v]
			for gr >= 0 {
				groupSum[gr] = 0.0
				groupCount[gr] = 0
				gr = gp[gr]
			}
		}
		for idx, v := range order[s:e] {
			i := s + idx
			gr := grp[v]
			for gr >= 0 {
				if groupCount[gr] == 0 {
					groupFirst[gr] = i
				}
				groupSum[gr] += key[v]
				groupCount[gr]++
				gr = gp[gr]
			}
		}
		value := func(item int) float64 {
			if item >= n {
				return groupSum[item-n] / float64(groupCount[item-n])
			}
			return key[item]
		}
		first := func(item int) int {
			if item >= n {
				return groupFirst[item-n]
			}
			return s + int(pos[item])
		}
		row := make([]int, e-s)
		copy(row, order[s:e])
		slices.SortStableFunc(row, func(a, b int) int {
			ia, ib := a, b
			ca, cb := grp[a], grp[b]
			da, db := 0, 0
			if ca >= 0 {
				da = depth[ca]
			}
			if cb >= 0 {
				db = depth[cb]
			}
			for da > db {
				ia = n + int(ca)
				ca = gp[ca]
				da--
			}
			for db > da {
				ib = n + int(cb)
				cb = gp[cb]
				db--
			}
			for ca != cb {
				ia = n + int(ca)
				ca = gp[ca]
				ib = n + int(cb)
				cb = gp[cb]
			}
			if c := totalCmp(value(ia), value(ib)); c != 0 {
				return c
			}
			return cmp.Compare(first(ia), first(ib))
		})
		copy(order[s:e], row)
		for i := s; i < e; i++ {
			pos[order[i]] = int32(i - s)
		}
	}

	if g.grp != nil {
		at := make([]float64, n)
		for r := 0; r <= maxRank; r++ {
			s := g.layerStart[r]
			for i := s; i < g.layerStart[r+1]; i++ {
				at[g.order[i]] = float64(i - s)
			}
			arrange(r, at, g.order, g.pos)
		}
	}
	best := declared
	if g.grp != nil {
		best = countCrossings(g.order, g.pos)
	}
	if best == 0 {
		return 0, declared
	}
	bestOrder := make([]int, len(g.order))
	copy(bestOrder, g.order)
	startBound := min(best, declared)

	outOfOrder := func(order []int) int {
		total := 0
		for r := 0; r <= maxRank; r++ {
			s := g.layerStart[r]
			e := g.layerStart[r+1]
			for i := s; i < e; i++ {
				if order[i] >= realCount {
					continue
				}
				for j := i + 1; j < e; j++ {
					if order[j] < order[i] {
						total++
					}
				}
			}
		}
		return total
	}

	pinOf := func(v int) int32 {
		if v < realCount {
			return nodes[v].Pin
		}
		return 0
	}
	atPos := func(pos []int32, e int, up bool) float64 {
		u := g.et[e]
		if up {
			u = g.ef[e]
		}
		if g.offsets && g.w[u] > 0.0 {
			dx := g.etd[e]
			if up {
				dx = g.efd[e]
			}
			return float64(pos[u]) + dx/g.w[u]
		}
		return float64(pos[u])
	}
	betweenPair := func(pos []int32, a, b int) int {
		c := 0
		for _, pa := range g.predE[g.predStart[a]:g.predStart[a+1]] {
			x := atPos(pos, pa, true)
			for _, pb := range g.predE[g.predStart[b]:g.predStart[b+1]] {
				if x > atPos(pos, pb, true) {
					c++
				}
			}
		}
		for _, sa := range g.succE[g.succStart[a]:g.succStart[a+1]] {
			x := atPos(pos, sa, false)
			for _, sb := range g.succE[g.succStart[b]:g.succStart[b+1]] {
				if x > atPos(pos, sb, false) {
					c++
				}
			}
		}
		return c
	}

	settlePositions := func(pos []int32, order []int) {
		for r := 0; r <= maxRank; r++ {
			s := g.layerStart[r]
			for i := s; i < g.layerStart[r+1]; i++ {
				pos[order[i]] = int32(i - s)
			}
		}
	}

	initial := make([]int, len(g.order))
	copy(initial, g.order)
	small := n <= 600
	chosen := make([]int, len(bestOrder))
	copy(chosen, bestOrder)
	chosenOut := math.MaxInt
	attempts := 1
	if small {
		attempts = 2
	}
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			copy(g.order, initial)
			settlePositions(g.pos, g.order)
		}
		found := startBound
		foundOrder := make([]int, len(initial))
		copy(foundOrder, initial)
		stale := 0
		for i := 0; i < maxSweeps; i++ {
			if stale >= 4 {
				break
			}
			stale++
			down := (i+attempt)%2 == 0
			biasRight := (i % 4) >= 2
			var startAdj, listAdj, otherAdj []int
			var otherDX []float64
			if down {
				startAdj, listAdj, otherAdj, otherDX = g.predStart, g.predE, g.ef, g.efd
			} else {
				startAdj, listAdj, otherAdj, otherDX = g.succStart, g.succE, g.et, g.etd
			}
			for step := 1; step <= maxRank; step++ {
				r := maxRank - step
				if down {
					r = step
				}
				if g.fixed[r] {
					continue
				}
				s := g.layerStart[r]
				e := g.layerStart[r+1]
				movable := 0
				for idx := s; idx < e; idx++ {
					v := g.order[idx]
					pin := pinOf(v)
					if pin != 0 {
						bary[v] = float64(pin) * 1e9
						moving[movable] = v
						movable++
						continue
					}
					from := startAdj[v]
					to := startAdj[v+1]
					if from == to {
						if g.grp != nil {
							var across int
							if down {
								across = g.layerStart[r] - g.layerStart[r-1]
							} else {
								across = g.layerStart[r+2] - g.layerStart[r+1]
							}
							bary[v] = float64((idx-s)*across) / float64(e-s)
							continue
						}
						bary[v] = -1.0
						continue
					}
					sum := 0.0
					for _, edgeIdx := range listAdj[from:to] {
						u := otherAdj[edgeIdx]
						sum += float64(g.pos[u])
						if g.offsets && g.w[u] > 0.0 {
							sum += otherDX[edgeIdx] / g.w[u]
						}
					}
					bary[v] = sum / float64(to-from)
					moving[movable] = v
					movable++
				}
				if g.grp != nil {
					arrange(r, bary, g.order, g.pos)
					continue
				}
				if movable < 2 {
					continue
				}
				sortByBary(moving, movable, bary, g.pos, biasRight, spare)
				k := 0
				for idx := s; idx < e; idx++ {
					if bary[g.order[idx]] != -1.0 {
						g.order[idx] = moving[k]
						k++
					}
				}
				for idx := s; idx < e; idx++ {
					g.pos[g.order[idx]] = int32(idx - s)
				}
			}
			c := countCrossings(g.order, g.pos)
			if c < found {
				found = c
				copy(foundOrder, g.order)
				stale = 0
				if c == 0 {
					break
				}
			}
		}
		copy(g.order, foundOrder)
		if small && found > 0 {
			settlePositions(g.pos, g.order)
			for pass := 0; pass < 8; pass++ {
				improved := false
				for r := 0; r <= maxRank; r++ {
					if g.fixed[r] {
						continue
					}
					s := g.layerStart[r]
					e := g.layerStart[r+1]
					if e < s+2 {
						continue
					}
					for i := s; i < e-1; i++ {
						a := g.order[i]
						b := g.order[i+1]
						if pinOf(a) != pinOf(b) || (g.grp != nil && g.grp[a] != g.grp[b]) {
							continue
						}
						if betweenPair(g.pos, b, a) >= betweenPair(g.pos, a, b) {
							continue
						}
						g.order[i] = b
						g.order[i+1] = a
						g.pos[b] = int32(i - s)
						g.pos[a] = int32(i + 1 - s)
						improved = true
					}
				}
				if !improved {
					break
				}
			}
			c := countCrossings(g.order, g.pos)
			if c < found {
				found = c
				copy(foundOrder, g.order)
			}
		}
		out := 0
		if small {
			out = outOfOrder(g.order)
		}
		if attempt == 0 || found < best || (found == best && out < chosenOut) {
			best = found
			chosen = foundOrder
			chosenOut = out
		}
	}

	copy(g.order, chosen)
	settlePositions(g.pos, g.order)
	copy(bestOrder, chosen)
	if g.grp != nil {
		best = countCrossings(g.order, g.pos)
	}

	if !small {
		return best, declared
	}
	for i := range nodes {
		if nodes[i].Pin != 0 {
			return best, declared
		}
	}
	if chosenOut == 0 || g.fixed[0] || g.fixed[maxRank] {
		return best, declared
	}
	for r := 0; r <= maxRank; r++ {
		slices.Reverse(g.order[g.layerStart[r]:g.layerStart[r+1]])
	}
	settlePositions(g.pos, g.order)
	mirrorC := countCrossings(g.order, g.pos)
	if mirrorC > best || outOfOrder(g.order) >= chosenOut {
		copy(g.order, bestOrder)
	}
	return best, declared
}
