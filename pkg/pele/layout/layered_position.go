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
	n := g.n
	segments := len(g.ef)
	gap := make([]float64, n)
	for i := range n {
		gap[i] = halfRoom(g, opt, i)
	}

	key := make([]int32, segments)
	for e := range segments {
		key[e] = g.pos[g.et[e]]
	}
	for v := range n {
		if g.succStart[v+1]-g.succStart[v] > 1 {
			sortRangeI32(g.succE, g.succStart[v], g.succStart[v+1], key)
		}
	}
	for e := range segments {
		key[e] = g.pos[g.ef[e]]
	}
	for v := range n {
		if g.predStart[v+1]-g.predStart[v] > 1 {
			sortRangeI32(g.predE, g.predStart[v], g.predStart[v+1], key)
		}
	}

	conflict := detectType1Conflicts(g)
	ws := newBKWorkspace(g, gap, conflict)
	results := make([][]float64, 0, 4)
	for variant := range 4 {
		results = append(results, ws.runVariant(variant))
	}
	return mergeFourPositions(g, results)
}

func detectType1Conflicts(g *layeredGraph) []bool {
	conflict := make([]bool, len(g.ef))
	for r := 1; r <= g.maxRank; r++ {
		prevLen := int32(g.layerStart[r] - g.layerStart[r-1])
		s, end := g.layerStart[r], g.layerStart[r+1]
		k0 := int32(0)
		scan := s
		for i := s; i < end; i++ {
			v := g.order[i]
			hasInner, inner := false, 0
			if g.kind[v].isDummy() {
				if u := g.ef[g.predE[g.predStart[v]]]; g.kind[u].isDummy() {
					hasInner, inner = true, u
				}
			}
			k1 := prevLen
			if hasInner {
				k1 = g.pos[inner]
			}
			if !hasInner && i+1 != end {
				continue
			}
			markSpanConflicts(g, scan, i, k0, k1, conflict)
			scan, k0 = i+1, k1
		}
	}
	return conflict
}

func markSpanConflicts(g *layeredGraph, scan, hi int, k0, k1 int32, conflict []bool) {
	for j := scan; j <= hi; j++ {
		w := g.order[j]
		wDummy := g.kind[w].isDummy()
		for _, e := range g.predE[g.predStart[w]:g.predStart[w+1]] {
			up := g.pos[g.ef[e]]
			if (up < k0 || k1 < up) && !(wDummy && g.kind[g.ef[e]].isDummy()) {
				conflict[e] = true
			}
		}
	}
}

type bkWorkspace struct {
	g        *layeredGraph
	gap      []float64
	conflict []bool
	root     []int
	align    []int
	shift    []float64
	eFrom    []int
	eTo      []int
	eW       []float64
	indeg    []int
	outStart []int
	outE     []int
	fill     []int
	topo     []int
	x        []float64
}

func newBKWorkspace(g *layeredGraph, gap []float64, conflict []bool) *bkWorkspace {
	n := g.n
	return &bkWorkspace{
		g: g, gap: gap, conflict: conflict,
		root: make([]int, n), align: make([]int, n), shift: make([]float64, n),
		eFrom: make([]int, n), eTo: make([]int, n), eW: make([]float64, n),
		indeg: make([]int, n), outStart: make([]int, n+1), outE: make([]int, n),
		fill: make([]int, n), topo: make([]int, n), x: make([]float64, n),
	}
}

func (ws *bkWorkspace) runVariant(variant int) []float64 {
	g := ws.g
	n := g.n
	up, right := variant < 2, (variant&1) == 1
	for i := range n {
		ws.root[i], ws.align[i], ws.shift[i] = i, i, 0.0
		ws.indeg[i], ws.outStart[i+1], ws.x[i] = 0, 0, 0.0
	}
	ws.outStart[0] = 0
	ws.alignLayers(up, right)
	blockEdges := ws.buildCompactionGraph(right)
	ws.compactBlocks(blockEdges)
	xs := make([]float64, n)
	for i := range n {
		base := ws.x[ws.root[i]]
		if right {
			base = -base
		}
		xs[i] = base + ws.shift[i]
	}
	return xs
}

func (ws *bkWorkspace) alignLayers(up, right bool) {
	g := ws.g
	startAdj, listAdj, otherAdj := g.succStart, g.succE, g.et
	ownDX, otherDX := g.efd, g.etd
	if up {
		startAdj, listAdj, otherAdj = g.predStart, g.predE, g.ef
		ownDX, otherDX = g.etd, g.efd
	}
	for step := 0; step <= g.maxRank; step++ {
		r := g.maxRank - step
		if up {
			r = step
		}
		adjacentLast := int32(0)
		if up && r > 0 {
			adjacentLast = int32(g.layerStart[r]-g.layerStart[r-1]) - 1
		} else if !up && r < g.maxRank {
			adjacentLast = int32(g.layerStart[r+2]-g.layerStart[r+1]) - 1
		}
		ws.alignOneLayer(r, right, adjacentLast, startAdj, listAdj, otherAdj, ownDX, otherDX)
	}
}

func (ws *bkWorkspace) alignOneLayer(r int, right bool, adjacentLast int32, startAdj, listAdj, otherAdj []int, ownDX, otherDX []float64) {
	g := ws.g
	s, end := g.layerStart[r], g.layerStart[r+1]
	prevIdx := int32(-1)
	for offset := range end - s {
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
		lo, hi := from+((d-1)>>1), from+(d>>1)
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
			if ws.align[v] == v && prevIdx < idx && !ws.conflict[e] {
				ws.align[w], ws.root[v], ws.align[v] = v, ws.root[w], ws.root[w]
				ws.shift[v] = ws.shift[w] + otherDX[e] - ownDX[e]
				prevIdx = idx
			}
		}
	}
}

func (ws *bkWorkspace) buildCompactionGraph(right bool) int {
	g := ws.g
	blockEdges := 0
	for r := 0; r <= g.maxRank; r++ {
		for i := g.layerStart[r] + 1; i < g.layerStart[r+1]; i++ {
			a, b := g.order[i-1], g.order[i]
			if right {
				a, b = b, a
			}
			sep := ws.gap[a] + ws.gap[b]
			ws.eFrom[blockEdges], ws.eTo[blockEdges] = ws.root[a], ws.root[b]
			if right {
				ws.eW[blockEdges] = sep - ws.shift[a] + ws.shift[b]
			} else {
				ws.eW[blockEdges] = sep + ws.shift[a] - ws.shift[b]
			}
			ws.indeg[ws.root[b]]++
			ws.outStart[ws.root[a]+1]++
			blockEdges++
		}
	}
	for i := range g.n {
		ws.outStart[i+1] += ws.outStart[i]
	}
	copy(ws.fill, ws.outStart[:g.n])
	for e := range blockEdges {
		u := ws.eFrom[e]
		ws.outE[ws.fill[u]] = e
		ws.fill[u]++
	}
	return blockEdges
}

func (ws *bkWorkspace) compactBlocks(_ int) {
	n := ws.g.n
	count := 0
	for i := range n {
		if ws.root[i] == i && ws.indeg[i] == 0 {
			ws.topo[count] = i
			count++
		}
	}
	for q := 0; q < count; q++ {
		v := ws.topo[q]
		for _, e := range ws.outE[ws.outStart[v]:ws.outStart[v+1]] {
			w := ws.eTo[e]
			if ws.x[v]+ws.eW[e] > ws.x[w] {
				ws.x[w] = ws.x[v] + ws.eW[e]
			}
			ws.indeg[w]--
			if ws.indeg[w] == 0 {
				ws.topo[count] = w
				count++
			}
		}
	}
	for qi := count - 1; qi >= 0; qi-- {
		v := ws.topo[qi]
		minX := math.Inf(1)
		for _, e := range ws.outE[ws.outStart[v]:ws.outStart[v+1]] {
			if cand := ws.x[ws.eTo[e]] - ws.eW[e]; cand < minX {
				minX = cand
			}
		}
		if !math.IsInf(minX, 0) && !math.IsNaN(minX) && minX > ws.x[v] {
			ws.x[v] = minX
		}
	}
}

func mergeFourPositions(g *layeredGraph, results [][]float64) []float64 {
	n := g.n
	narrowest := 0
	bestWidth := math.Inf(1)
	var mins, maxs [4]float64
	for k := range 4 {
		lo, hi := math.Inf(1), math.Inf(-1)
		for i := range n {
			val, half := results[k][i], g.w[i]/2.0
			lo, hi = min(lo, val-half), max(hi, val+half)
		}
		mins[k], maxs[k] = lo, hi
		if hi-lo < bestWidth {
			bestWidth, narrowest = hi-lo, k
		}
	}
	for k := range 4 {
		delta := mins[narrowest] - mins[k]
		if (k & 1) != 0 {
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
		a, b, c, d := results[0][i], results[1][i], results[2][i], results[3][i]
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
