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

type crossingCtx struct {
	g          *layeredGraph
	nodes      []LNode
	n          int
	realCount  int
	maxRank    int
	widest     int
	segCount   int
	place      []int
	placeIn    []int
	places     []int
	leaving    []int
	mixed      []bool
	tree       []int
	targets    []int
	bary       []float64
	moving     []int
	spare      []int
	depth      []int
	groupSum   []float64
	groupCount []int
	groupFirst []int
}

func newCrossingCtx(g *layeredGraph, nodes []LNode, widest int) *crossingCtx {
	segCount := len(g.ef)
	cx := &crossingCtx{
		g:         g,
		nodes:     nodes,
		n:         g.n,
		realCount: g.real,
		maxRank:   g.maxRank,
		widest:    widest,
		segCount:  segCount,
		targets:   make([]int, segCount),
		bary:      make([]float64, g.n),
		moving:    make([]int, widest),
		spare:     make([]int, widest),
	}
	if g.offsets {
		cx.initOffsets()
	}
	limit := widest
	if cx.place != nil {
		limit = widest + segCount
	}
	size := 1
	for size < limit {
		size <<= 1
	}
	cx.tree = make([]int, 2*size)

	gp := g.groupParent
	groupsLen := len(gp)
	cx.depth = make([]int, groupsLen)
	for gr := range groupsLen {
		for p := int32(gr); p >= 0; p = gp[p] {
			cx.depth[gr]++
		}
	}
	cx.groupSum = make([]float64, groupsLen)
	cx.groupCount = make([]int, groupsLen)
	cx.groupFirst = make([]int, groupsLen)
	return cx
}

func (cx *crossingCtx) initOffsets() {
	g := cx.g
	cx.place = make([]int, cx.segCount)
	cx.placeIn = make([]int, cx.segCount)
	cx.places = make([]int, cx.n)
	cx.leaving = make([]int, len(g.succE))
	copy(cx.leaving, g.succE)
	cx.mixed = make([]bool, cx.n)
	arriving := make([]int, len(g.predE))
	copy(arriving, g.predE)
	for v := range cx.n {
		cx.places[v] = 1
		if sortSliceByOffset(arriving, g.predStart[v], g.predStart[v+1], g.etd) {
			cx.assignArrivePlaces(arriving, v)
		}
		if sortSliceByOffset(cx.leaving, g.succStart[v], g.succStart[v+1], g.efd) {
			cx.mixed[v] = true
		}
	}
}

func (cx *crossingCtx) assignArrivePlaces(arriving []int, v int) {
	g := cx.g
	for k := g.predStart[v] + 1; k < g.predStart[v+1]; k++ {
		if g.etd[arriving[k]] != g.etd[arriving[k-1]] {
			cx.places[v]++
		}
		cx.placeIn[arriving[k]] = cx.places[v] - 1
	}
}

func sortSliceByOffset(list []int, from, to int, dx []float64) bool {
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

func (cx *crossingCtx) countCrossings(order []int, pos []int32) int {
	total := 0
	for r := range cx.maxRank {
		southLen := cx.fillSouthPlaces(r, order)
		if southLen < 2 {
			continue
		}
		t := cx.collectLayerTargets(r, order, pos)
		if t < 2 {
			continue
		}
		total += cx.fenwickInversions(southLen, t)
	}
	return total
}

func (cx *crossingCtx) fillSouthPlaces(r int, order []int) int {
	g := cx.g
	if cx.place == nil {
		return g.layerStart[r+2] - g.layerStart[r+1]
	}
	next := 0
	for _, v := range order[g.layerStart[r+1]:g.layerStart[r+2]] {
		for _, pe := range g.predE[g.predStart[v]:g.predStart[v+1]] {
			cx.place[pe] = next + cx.placeIn[pe]
		}
		next += cx.places[v]
	}
	return next
}

func (cx *crossingCtx) collectLayerTargets(r int, order []int, pos []int32) int {
	g := cx.g
	t := 0
	for _, v := range order[g.layerStart[r]:g.layerStart[r+1]] {
		from, to := g.succStart[v], g.succStart[v+1]
		t0 := t
		if cx.place != nil {
			for _, le := range cx.leaving[from:to] {
				cx.targets[t] = cx.place[le]
				t++
			}
		} else {
			for _, se := range g.succE[from:to] {
				cx.targets[t] = int(pos[g.et[se]])
				t++
			}
		}
		cx.sortNodeTargets(v, from, t0, t)
	}
	return t
}

func (cx *crossingCtx) sortNodeTargets(v, from, t0, t int) {
	d := t - t0
	if d < 2 {
		return
	}
	if cx.place != nil && cx.mixed[v] {
		for a := t0 + 1; a < t; a++ {
			item := cx.targets[a]
			dx := cx.g.efd[cx.leaving[from+a-t0]]
			b := a
			for b > t0 && cx.g.efd[cx.leaving[from+b-1-t0]] == dx && cx.targets[b-1] > item {
				cx.targets[b] = cx.targets[b-1]
				b--
			}
			cx.targets[b] = item
		}
		return
	}
	if d <= 12 {
		for a := t0 + 1; a < t; a++ {
			item := cx.targets[a]
			b := a
			for b > t0 && cx.targets[b-1] > item {
				cx.targets[b] = cx.targets[b-1]
				b--
			}
			cx.targets[b] = item
		}
		return
	}
	slices.Sort(cx.targets[t0:t])
}

func (cx *crossingCtx) fenwickInversions(southLen, t int) int {
	leaves := 1
	for leaves < southLen {
		leaves <<= 1
	}
	clear(cx.tree[:2*leaves])
	total := 0
	for _, tgt := range cx.targets[:t] {
		i := tgt + leaves
		cx.tree[i]++
		for i > 1 {
			if (i & 1) == 0 {
				total += cx.tree[i+1]
			}
			i >>= 1
			cx.tree[i]++
		}
	}
	return total
}

func (cx *crossingCtx) arrange(r int, key []float64, order []int, pos []int32) {
	g := cx.g
	grp := g.grp
	gp := g.groupParent
	s, e := g.layerStart[r], g.layerStart[r+1]
	for _, v := range order[s:e] {
		for gr := grp[v]; gr >= 0; gr = gp[gr] {
			cx.groupSum[gr] = 0.0
			cx.groupCount[gr] = 0
		}
	}
	for idx, v := range order[s:e] {
		i := s + idx
		for gr := grp[v]; gr >= 0; gr = gp[gr] {
			if cx.groupCount[gr] == 0 {
				cx.groupFirst[gr] = i
			}
			cx.groupSum[gr] += key[v]
			cx.groupCount[gr]++
		}
	}
	value := func(item int) float64 {
		if item >= cx.n {
			return cx.groupSum[item-cx.n] / float64(cx.groupCount[item-cx.n])
		}
		return key[item]
	}
	first := func(item int) int {
		if item >= cx.n {
			return cx.groupFirst[item-cx.n]
		}
		return s + int(pos[item])
	}
	row := make([]int, e-s)
	copy(row, order[s:e])
	slices.SortStableFunc(row, func(a, b int) int {
		ia, ib := cx.lcaChildren(a, b)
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

func (cx *crossingCtx) lcaChildren(a, b int) (int, int) {
	grp, gp := cx.g.grp, cx.g.groupParent
	ia, ib := a, b
	ca, cb := grp[a], grp[b]
	da, db := 0, 0
	if ca >= 0 {
		da = cx.depth[ca]
	}
	if cb >= 0 {
		db = cx.depth[cb]
	}
	for da > db {
		ia = cx.n + int(ca)
		ca = gp[ca]
		da--
	}
	for db > da {
		ib = cx.n + int(cb)
		cb = gp[cb]
		db--
	}
	for ca != cb {
		ia = cx.n + int(ca)
		ca = gp[ca]
		ib = cx.n + int(cb)
		cb = gp[cb]
	}
	return ia, ib
}

func (cx *crossingCtx) outOfOrder(order []int) int {
	total := 0
	for r := 0; r <= cx.maxRank; r++ {
		s, e := cx.g.layerStart[r], cx.g.layerStart[r+1]
		for i := s; i < e; i++ {
			if order[i] >= cx.realCount {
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

func (cx *crossingCtx) pinOf(v int) int32 {
	if v < cx.realCount {
		return cx.nodes[v].Pin
	}
	return 0
}

func (cx *crossingCtx) atPos(pos []int32, e int, up bool) float64 {
	g := cx.g
	u, dx := g.et[e], g.etd[e]
	if up {
		u, dx = g.ef[e], g.efd[e]
	}
	if g.offsets && g.w[u] > 0.0 {
		return float64(pos[u]) + dx/g.w[u]
	}
	return float64(pos[u])
}

func (cx *crossingCtx) betweenPair(pos []int32, a, b int) int {
	g := cx.g
	c := 0
	for _, pa := range g.predE[g.predStart[a]:g.predStart[a+1]] {
		x := cx.atPos(pos, pa, true)
		for _, pb := range g.predE[g.predStart[b]:g.predStart[b+1]] {
			if x > cx.atPos(pos, pb, true) {
				c++
			}
		}
	}
	for _, sa := range g.succE[g.succStart[a]:g.succStart[a+1]] {
		x := cx.atPos(pos, sa, false)
		for _, sb := range g.succE[g.succStart[b]:g.succStart[b+1]] {
			if x > cx.atPos(pos, sb, false) {
				c++
			}
		}
	}
	return c
}

func (cx *crossingCtx) settlePositions(pos []int32, order []int) {
	for r := 0; r <= cx.maxRank; r++ {
		s := cx.g.layerStart[r]
		for i := s; i < cx.g.layerStart[r+1]; i++ {
			pos[order[i]] = int32(i - s)
		}
	}
}

func (cx *crossingCtx) sweepLayer(r int, down, biasRight bool) {
	g := cx.g
	if g.fixed[r] {
		return
	}
	startAdj, listAdj, otherAdj, otherDX := g.succStart, g.succE, g.et, g.etd
	if down {
		startAdj, listAdj, otherAdj, otherDX = g.predStart, g.predE, g.ef, g.efd
	}
	s, e := g.layerStart[r], g.layerStart[r+1]
	movable := cx.fillLayerBary(r, s, e, down, startAdj, listAdj, otherAdj, otherDX)
	if g.grp != nil {
		cx.arrange(r, cx.bary, g.order, g.pos)
		return
	}
	if movable < 2 {
		return
	}
	sortByBary(cx.moving, movable, cx.bary, g.pos, biasRight, cx.spare)
	k := 0
	for idx := s; idx < e; idx++ {
		if cx.bary[g.order[idx]] != -1.0 {
			g.order[idx] = cx.moving[k]
			k++
		}
	}
	for idx := s; idx < e; idx++ {
		g.pos[g.order[idx]] = int32(idx - s)
	}
}

func (cx *crossingCtx) fillLayerBary(r, s, e int, down bool, startAdj, listAdj, otherAdj []int, otherDX []float64) int {
	g := cx.g
	movable := 0
	for idx := s; idx < e; idx++ {
		v := g.order[idx]
		if pin := cx.pinOf(v); pin != 0 {
			cx.bary[v] = float64(pin) * 1e9
			cx.moving[movable] = v
			movable++
			continue
		}
		from, to := startAdj[v], startAdj[v+1]
		if from == to {
			cx.bary[v] = cx.isolatedBary(r, s, e, idx, down)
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
		cx.bary[v] = sum / float64(to-from)
		cx.moving[movable] = v
		movable++
	}
	return movable
}

func (cx *crossingCtx) isolatedBary(r, s, e, idx int, down bool) float64 {
	g := cx.g
	if g.grp == nil {
		return -1.0
	}
	across := g.layerStart[r+2] - g.layerStart[r+1]
	if down {
		across = g.layerStart[r] - g.layerStart[r-1]
	}
	return float64((idx-s)*across) / float64(e-s)
}

func (cx *crossingCtx) transposePass() bool {
	g := cx.g
	improved := false
	for r := 0; r <= cx.maxRank; r++ {
		if g.fixed[r] {
			continue
		}
		s, e := g.layerStart[r], g.layerStart[r+1]
		for i := s; i < e-1; i++ {
			a, b := g.order[i], g.order[i+1]
			if cx.pinOf(a) != cx.pinOf(b) || (g.grp != nil && g.grp[a] != g.grp[b]) {
				continue
			}
			if cx.betweenPair(g.pos, b, a) >= cx.betweenPair(g.pos, a, b) {
				continue
			}
			g.order[i], g.order[i+1] = b, a
			g.pos[b], g.pos[a] = int32(i-s), int32(i+1-s)
			improved = true
		}
	}
	return improved
}

func (cx *crossingCtx) runAttempt(attempt int, initial []int, startBound int, small bool) (int, []int) {
	g := cx.g
	if attempt > 0 {
		copy(g.order, initial)
		cx.settlePositions(g.pos, g.order)
	}
	found := startBound
	foundOrder := make([]int, len(initial))
	copy(foundOrder, initial)
	stale := 0
	for i := range maxSweeps {
		if stale >= 4 {
			break
		}
		stale++
		down := (i+attempt)%2 == 0
		biasRight := (i % 4) >= 2
		for step := 1; step <= cx.maxRank; step++ {
			r := cx.maxRank - step
			if down {
				r = step
			}
			cx.sweepLayer(r, down, biasRight)
		}
		if c := cx.countCrossings(g.order, g.pos); c < found {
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
		cx.settlePositions(g.pos, g.order)
		for range 8 {
			if !cx.transposePass() {
				break
			}
		}
		if c := cx.countCrossings(g.order, g.pos); c < found {
			found = c
			copy(foundOrder, g.order)
		}
	}
	return found, foundOrder
}

func reduceCrossings(g *layeredGraph, nodes []LNode) (int, int) {
	widest := 0
	for r := 0; r <= g.maxRank; r++ {
		if l := g.layerStart[r+1] - g.layerStart[r]; l > widest {
			widest = l
		}
	}
	if widest < 2 {
		return 0, 0
	}
	cx := newCrossingCtx(g, nodes, widest)
	declared := cx.countCrossings(g.order, g.pos)
	if g.grp != nil {
		at := make([]float64, cx.n)
		for r := 0; r <= cx.maxRank; r++ {
			s := g.layerStart[r]
			for i := s; i < g.layerStart[r+1]; i++ {
				at[g.order[i]] = float64(i - s)
			}
			cx.arrange(r, at, g.order, g.pos)
		}
	}
	best := declared
	if g.grp != nil {
		best = cx.countCrossings(g.order, g.pos)
	}
	if best == 0 {
		return 0, declared
	}
	bestOrder := make([]int, len(g.order))
	copy(bestOrder, g.order)
	startBound := min(best, declared)

	initial := make([]int, len(g.order))
	copy(initial, g.order)
	small := cx.n <= 600
	chosen := make([]int, len(bestOrder))
	copy(chosen, bestOrder)
	chosenOut := math.MaxInt
	attempts := 1
	if small {
		attempts = 2
	}
	for attempt := range attempts {
		found, foundOrder := cx.runAttempt(attempt, initial, startBound, small)
		out := 0
		if small {
			out = cx.outOfOrder(g.order)
		}
		if attempt == 0 || found < best || (found == best && out < chosenOut) {
			best = found
			chosen = foundOrder
			chosenOut = out
		}
	}

	copy(g.order, chosen)
	cx.settlePositions(g.pos, g.order)
	copy(bestOrder, chosen)
	if g.grp != nil {
		best = cx.countCrossings(g.order, g.pos)
	}
	if !small || chosenOut == 0 || g.fixed[0] || g.fixed[cx.maxRank] {
		return best, declared
	}
	for i := range nodes {
		if nodes[i].Pin != 0 {
			return best, declared
		}
	}
	for r := 0; r <= cx.maxRank; r++ {
		slices.Reverse(g.order[g.layerStart[r]:g.layerStart[r+1]])
	}
	cx.settlePositions(g.pos, g.order)
	mirrorC := cx.countCrossings(g.order, g.pos)
	if mirrorC > best || cx.outOfOrder(g.order) >= chosenOut {
		copy(g.order, bestOrder)
	}
	return best, declared
}
