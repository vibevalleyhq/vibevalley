package layout

import "math"

func sortRangeI32(list []int, from, to int, key []int32) {
	for i := from + 1; i < to; i++ {
		item := list[i]
		k := key[item]
		j := i
		for j > from && (key[list[j-1]] > k || (key[list[j-1]] == k && list[j-1] > item)) {
			list[j] = list[j-1]
			j--
		}
		list[j] = item
	}
}

func position(g *layeredGraph, opt *LayeredOptions) []float64 {
	gap := preparePositionAdjacency(g, opt)
	conflict := positionConflicts(g)
	sc := &bkScratch{
		root: make([]int, g.n), align: make([]int, g.n), shift: make([]float64, g.n),
		eFrom: make([]int, g.n), eTo: make([]int, g.n), eW: make([]float64, g.n),
		indeg: make([]int, g.n), outStart: make([]int, g.n+1), outE: make([]int, g.n),
		fill: make([]int, g.n), topo: make([]int, g.n), x: make([]float64, g.n),
	}
	results := make([][]float64, 0, 4)
	for variant := range 4 {
		results = append(results, sc.runVariant(g, variant, gap, conflict))
	}
	return combinePositionVariants(g, results)
}

func preparePositionAdjacency(g *layeredGraph, opt *LayeredOptions) []float64 {
	n := g.n
	gap := make([]float64, n)
	for i := range n {
		gap[i] = halfRoom(g, opt, i)
	}
	key := make([]int32, len(g.ef))
	for e := range g.ef {
		key[e] = g.pos[g.et[e]]
	}
	for v := range n {
		if g.succStart[v+1]-g.succStart[v] > 1 {
			sortRangeI32(g.succE, g.succStart[v], g.succStart[v+1], key)
		}
	}
	for e := range g.ef {
		key[e] = g.pos[g.ef[e]]
	}
	for v := range n {
		if g.predStart[v+1]-g.predStart[v] > 1 {
			sortRangeI32(g.predE, g.predStart[v], g.predStart[v+1], key)
		}
	}
	return gap
}

func positionConflicts(g *layeredGraph) []bool {
	conflict := make([]bool, len(g.ef))
	for r := 1; r <= g.maxRank; r++ {
		positionConflictRank(g, r, conflict)
	}
	return conflict
}

func positionConflictRank(g *layeredGraph, r int, conflict []bool) {
	prevLen := int32(g.layerStart[r] - g.layerStart[r-1])
	s := g.layerStart[r]
	end := g.layerStart[r+1]
	k0 := int32(0)
	scan := s
	for i := s; i < end; i++ {
		v := g.order[i]
		hasInner := false
		inner := 0
		if g.kind[v].isDummy() {
			u := g.ef[g.predE[g.predStart[v]]]
			if g.kind[u].isDummy() {
				hasInner = true
				inner = u
			}
		}
		k1 := prevLen
		if hasInner {
			k1 = g.pos[inner]
		}
		if hasInner || i+1 == end {
			for j := scan; j <= i; j++ {
				markLayeredSegmentConflicts(g, g.order[j], k0, k1, conflict)
			}
			scan = i + 1
			k0 = k1
		}
	}
}

func markLayeredSegmentConflicts(g *layeredGraph, w int, k0, k1 int32, conflict []bool) {
	wDummy := g.kind[w].isDummy()
	for _, e := range g.predE[g.predStart[w]:g.predStart[w+1]] {
		up := g.pos[g.ef[e]]
		if (up < k0 || k1 < up) && (!wDummy || !g.kind[g.ef[e]].isDummy()) {
			conflict[e] = true
		}
	}
}

type bkScratch struct {
	root, align, eFrom, eTo, indeg, outStart, outE, fill, topo []int
	shift, eW, x                                               []float64
}

func (sc *bkScratch) reset(n int) {
	for i := range n {
		sc.root[i] = i
		sc.align[i] = i
		sc.shift[i] = 0.0
		sc.indeg[i] = 0
		sc.outStart[i+1] = 0
		sc.x[i] = 0.0
	}
	sc.outStart[0] = 0
}

func (sc *bkScratch) alignLayer(g *layeredGraph, r int, up, right bool, startAdj, listAdj, otherAdj []int, ownDX, otherDX []float64, conflict []bool) {
	s := g.layerStart[r]
	end := g.layerStart[r+1]
	var adjacentLast int32
	if up {
		if r > 0 {
			adjacentLast = int32(g.layerStart[r]-g.layerStart[r-1]) - 1
		}
	} else if r < g.maxRank {
		adjacentLast = int32(g.layerStart[r+2]-g.layerStart[r+1]) - 1
	}
	prevIdx := int32(-1)
	layerLen := end - s
	for offset := range layerLen {
		i := s + offset
		if right {
			i = end - 1 - offset
		}
		v := g.order[i]
		from := startAdj[v]
		d := startAdj[v+1] - from
		if d == 0 {
			continue
		}
		lo := from + ((d - 1) >> 1)
		hi := from + (d >> 1)
		for pass := range 2 {
			if pass == 1 && lo == hi {
				break
			}
			pick := hi
			if (pass == 0) != right {
				pick = lo
			}
			e := listAdj[pick]
			w := otherAdj[e]
			idx := g.pos[w]
			if right {
				idx = adjacentLast - g.pos[w]
			}
			if sc.align[v] == v && prevIdx < idx && !conflict[e] {
				sc.align[w] = v
				sc.root[v] = sc.root[w]
				sc.align[v] = sc.root[w]
				sc.shift[v] = sc.shift[w] + otherDX[e] - ownDX[e]
				prevIdx = idx
			}
		}
	}
}

func (sc *bkScratch) alignBlocks(g *layeredGraph, conflict []bool, up, right bool, startAdj, listAdj, otherAdj []int, ownDX, otherDX []float64) {
	maxRank := g.maxRank
	for step := 0; step <= maxRank; step++ {
		r := maxRank - step
		if up {
			r = step
		}
		sc.alignLayer(g, r, up, right, startAdj, listAdj, otherAdj, ownDX, otherDX, conflict)
	}
}

func (sc *bkScratch) indexBlockGraph(g *layeredGraph, gap []float64, right bool) int {
	n, maxRank := g.n, g.maxRank
	blockEdges := 0
	for r := 0; r <= maxRank; r++ {
		s := g.layerStart[r]
		end := g.layerStart[r+1]
		for i := s + 1; i < end; i++ {
			a, b := g.order[i-1], g.order[i]
			if right {
				a, b = g.order[i], g.order[i-1]
			}
			sep := gap[a] + gap[b]
			sc.eFrom[blockEdges] = sc.root[a]
			sc.eTo[blockEdges] = sc.root[b]
			if right {
				sc.eW[blockEdges] = sep - sc.shift[a] + sc.shift[b]
			} else {
				sc.eW[blockEdges] = sep + sc.shift[a] - sc.shift[b]
			}
			sc.indeg[sc.root[b]]++
			sc.outStart[sc.root[a]+1]++
			blockEdges++
		}
	}
	for i := range n {
		sc.outStart[i+1] += sc.outStart[i]
	}
	copy(sc.fill, sc.outStart[:n])
	for e := 0; e < blockEdges; e++ {
		u := sc.eFrom[e]
		sc.outE[sc.fill[u]] = e
		sc.fill[u]++
	}
	count := 0
	for i := range n {
		if sc.root[i] == i && sc.indeg[i] == 0 {
			sc.topo[count] = i
			count++
		}
	}
	return count
}

func (sc *bkScratch) solveBlockPositions(count int) {
	q := 0
	for q < count {
		v := sc.topo[q]
		q++
		for _, e := range sc.outE[sc.outStart[v]:sc.outStart[v+1]] {
			w := sc.eTo[e]
			if sc.x[v]+sc.eW[e] > sc.x[w] {
				sc.x[w] = sc.x[v] + sc.eW[e]
			}
			sc.indeg[w]--
			if sc.indeg[w] == 0 {
				sc.topo[count] = w
				count++
			}
		}
	}
	for qi := count - 1; qi >= 0; qi-- {
		v := sc.topo[qi]
		minX := math.Inf(1)
		for _, e := range sc.outE[sc.outStart[v]:sc.outStart[v+1]] {
			cand := sc.x[sc.eTo[e]] - sc.eW[e]
			if cand < minX {
				minX = cand
			}
		}
		if !math.IsInf(minX, 0) && !math.IsNaN(minX) && minX > sc.x[v] {
			sc.x[v] = minX
		}
	}
}

func (sc *bkScratch) runVariant(g *layeredGraph, variant int, gap []float64, conflict []bool) []float64 {
	up := variant < 2
	right := (variant & 1) == 1
	var startAdj, listAdj, otherAdj []int
	var ownDX, otherDX []float64
	if up {
		startAdj, listAdj, otherAdj, ownDX, otherDX = g.predStart, g.predE, g.ef, g.etd, g.efd
	} else {
		startAdj, listAdj, otherAdj, ownDX, otherDX = g.succStart, g.succE, g.et, g.efd, g.etd
	}
	sc.reset(g.n)
	sc.alignBlocks(g, conflict, up, right, startAdj, listAdj, otherAdj, ownDX, otherDX)
	count := sc.indexBlockGraph(g, gap, right)
	sc.solveBlockPositions(count)
	xs := make([]float64, g.n)
	for i := range g.n {
		base := sc.x[sc.root[i]]
		if right {
			base = -base
		}
		xs[i] = base + sc.shift[i]
	}
	return xs
}

func positionVariantBounds(xs []float64, w []float64) (lo, hi float64) {
	lo = math.Inf(1)
	hi = math.Inf(-1)
	for i, val := range xs {
		half := w[i] / 2.0
		lo = math.Min(lo, val-half)
		hi = math.Max(hi, val+half)
	}
	return lo, hi
}

func combinePositionVariants(g *layeredGraph, results [][]float64) []float64 {
	n := g.n
	narrowest := 0
	bestWidth := math.Inf(1)
	var mins, maxs [4]float64
	for k := range 4 {
		lo, hi := positionVariantBounds(results[k], g.w)
		mins[k], maxs[k] = lo, hi
		if hi-lo < bestWidth {
			bestWidth = hi - lo
			narrowest = k
		}
	}
	for k := range 4 {
		var delta float64
		if (k & 1) == 0 {
			delta = mins[narrowest] - mins[k]
		} else {
			delta = maxs[narrowest] - maxs[k]
		}
		if delta != 0.0 {
			for i := range results[k] {
				results[k][i] += delta
			}
		}
	}

	out := make([]float64, n)
	for i := range n {
		a, b := results[0][i], results[1][i]
		c, d := results[2][i], results[3][i]
		if a > b {
			a, b = b, a
		}
		if c > d {
			c, d = d, c
		}
		if a > c {
			a, c = c, a
		}
		if b > d {
			b, d = d, b
		}
		if b > c {
			b, c = c, b
		}
		out[i] = (b + c) / 2.0
	}
	return out
}
