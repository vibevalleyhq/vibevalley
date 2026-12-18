package layout

import (
	"cmp"
	"math"
	"slices"
)

const (
	maxDummies  = 20_000
	minSlope    = 0.125
	maxGap      = 3.0
	trackMargin = 18.0
	trackPitch  = 10.0
	trackSpread = 14.0
	levelWide   = 2.0
	levelMargin = 28.0
	levelPitch  = 12.0
)

// Layered runs a Sugiyama-style layered layout on one flat graph with ranks running down the y axis.
func Layered(nodes []LNode, edges []LEdge, opt LayeredOptions) LayeredResult {
	realCount := len(nodes)
	if realCount == 0 {
		return LayeredResult{}
	}
	m := len(edges)
	if realCount == 1 && m == 0 && nodes[0].Kind == KindNode {
		node := &nodes[0]
		node.Rank = 0
		node.X = node.W / 2.0
		node.Y = node.H / 2.0
		return LayeredResult{
			Width:  node.W,
			Height: node.H,
		}
	}

	// Every edge gets a middle rank of its own when labels or parallel edges need the room.
	step := layeredStepSize(edges, realCount)
	Orient(nodes, edges)
	Rank(nodes, edges, int32(step))

	span, dummies, direct := layeredDirectBudget(nodes, edges)
	n := realCount + dummies
	maxRank := 0
	for i := range nodes {
		if nodes[i].Rank > maxRank {
			maxRank = nodes[i].Rank
		}
	}
	segments := 0
	for ei := range m {
		if !direct[ei] {
			segments += span[ei]
		}
	}

	g := layeredGraph{n: n, real: realCount, maxRank: maxRank}
	st := layeredPlacementState{step: step, segments: segments, span: span, direct: direct}
	keyArr := initLayeredArrays(&g, &st, nodes)
	fillLayeredSegments(&g, &st, keyArr, edges)
	buildLayeredGroups(&g, edges, st.firstDummy, span, opt.Groups)
	buildLayeredCSR(&g, segments)
	initLayeredLayerOrder(&g)
	sortLayeredInitialOrder(&g, keyArr, nodes)
	setPositions(&g)

	crossings := 0
	declared := 0
	if segments > 0 && maxRank > 0 {
		crossings, declared = reduceCrossings(&g, nodes)
		setPositions(&g)
	}

	if opt.OrderOnly {
		return layeredOrderOnlyResult(&g, nodes, edges, &opt, span, direct, st.firstDummy, crossings, declared)
	}

	return finishLayeredPlacement(&g, nodes, edges, opt, st)
}

func layeredStepSize(edges []LEdge, realCount int) int {
	m := len(edges)
	if m == 0 {
		return 1
	}
	seen := make(map[uint64]struct{}, m)
	for i := range edges {
		e := &edges[i]
		a := uint64(min(e.Tail, e.Head))
		b := uint64(max(e.Tail, e.Head))
		key := a*uint64(realCount) + b
		if e.LabelW > 0.0 {
			return 2
		}
		if _, exists := seen[key]; exists {
			return 2
		}
		seen[key] = struct{}{}
	}
	return 1
}

func layeredDirectBudget(nodes []LNode, edges []LEdge) (span []int, dummies int, direct []bool) {
	m := len(edges)
	span = make([]int, m)
	for ei := range edges {
		d := absDiffInt(nodes[edges[ei].Head].Rank, nodes[edges[ei].Tail].Rank)
		span[ei] = d
		if d > 1 {
			dummies += d - 1
		}
	}
	direct = make([]bool, m)
	if dummies <= maxDummies {
		return span, dummies, direct
	}
	var longest []int
	for ei := range m {
		if span[ei] > 1 {
			longest = append(longest, ei)
		}
	}
	slices.SortStableFunc(longest, func(a, b int) int {
		if c := cmp.Compare(span[b], span[a]); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
	for _, ei := range longest {
		if dummies <= maxDummies {
			break
		}
		direct[ei] = true
		dummies -= span[ei] - 1
	}
	return span, dummies, direct
}

func initLayeredArrays(g *layeredGraph, st *layeredPlacementState, nodes []LNode) []float64 {
	n := g.n
	m := len(st.span)
	g.w = make([]float64, n)
	st.h = make([]float64, n)
	g.kind = make([]Kind, n)
	for i := range g.kind {
		g.kind[i] = KindDummy
	}
	g.rank = make([]int, n)
	for i := range nodes {
		g.w[i] = nodes[i].W
		st.h[i] = nodes[i].H
		g.kind[i] = nodes[i].Kind
		g.rank[i] = nodes[i].Rank
	}
	g.ef = make([]int, st.segments)
	g.et = make([]int, st.segments)
	g.efd = make([]float64, st.segments)
	g.etd = make([]float64, st.segments)
	st.firstDummy = make([]int32, m)
	st.labelNode = make([]int32, m)
	for i := range m {
		st.firstDummy[i] = -1
		st.labelNode[i] = -1
	}
	st.heads = make([]uint8, g.maxRank+1)
	spans := false
	for i := range nodes {
		if nodes[i].Span > 0.0 && nodes[i].Kind == KindNode {
			spans = true
			break
		}
	}
	if spans {
		st.efk = make([]endKind, st.segments)
		st.etk = make([]endKind, st.segments)
	}
	st.firstSeg = make([]int, m)
	st.lastSeg = make([]int, m)
	keyArr := make([]float64, n)
	for i := range n {
		keyArr[i] = math.NaN()
	}
	for i := range g.real {
		keyArr[i] = nodes[i].Key
	}
	return keyArr
}

type layeredSegFiller struct {
	g      *layeredGraph
	st     *layeredPlacementState
	keyArr []float64
	edges  []LEdge
	next   int
	ce     int
}

func labelRankForEdge(e *LEdge, ra, rb, step int) (int, bool) {
	if e.LabelW <= 0.0 {
		return 0, false
	}
	lr := ra + ((rb - ra) >> 1)
	if step == 2 && rb-ra >= 4 {
		if (lr & 1) == 1 {
			if e.Reversed {
				lr++
			} else {
				lr--
			}
		}
	} else if step == 2 && (lr&1) == 0 {
		if e.Reversed {
			lr++
		} else {
			lr--
		}
	}
	return lr, true
}

func (f *layeredSegFiller) fillEdge(ei int) {
	g, st := f.g, f.st
	e := &f.edges[ei]
	if st.direct[ei] {
		return
	}
	var a, b int
	var aDX, bDX float64
	if e.Reversed {
		a, b, aDX, bDX = e.Head, e.Tail, e.HeadDX, e.TailDX
	} else {
		a, b, aDX, bDX = e.Tail, e.Head, e.TailDX, e.HeadDX
	}
	if aDX != 0.0 || bDX != 0.0 {
		g.offsets = true
	}
	ra, rb := g.rank[a], g.rank[b]
	labelRank, hasLabelRank := labelRankForEdge(e, ra, rb, st.step)
	prev := a
	if rb-ra > 1 {
		st.firstDummy[ei] = int32(f.next)
	}
	st.firstSeg[ei] = f.ce
	if st.efk != nil {
		fixed := e.TailFixed
		if e.Reversed {
			fixed = e.HeadFixed
		}
		if !fixed {
			if e.Reversed {
				st.efk[f.ce] = endArrives
			} else {
				st.efk[f.ce] = endLeaves
			}
		}
	}
	for r := ra + 1; r < rb; r++ {
		d := f.next
		f.next++
		g.rank[d] = r
		f.keyArr[d] = f.keyArr[a] + ((f.keyArr[b]-f.keyArr[a])*float64(r-ra))/float64(rb-ra)
		if hasLabelRank && labelRank == r {
			g.w[d] = e.LabelW
			st.h[d] = e.LabelH
			g.kind[d] = KindLabel
			st.labelNode[ei] = int32(d)
			if e.Reversed {
				st.heads[r] |= 2
			} else {
				st.heads[r] |= 1
			}
		} else {
			g.kind[d] = KindDummy
		}
		g.ef[f.ce] = prev
		g.et[f.ce] = d
		if prev == a {
			g.efd[f.ce] = aDX
		} else {
			g.efd[f.ce] = 0.0
		}
		f.ce++
		prev = d
	}
	g.ef[f.ce] = prev
	g.et[f.ce] = b
	if prev == a {
		g.efd[f.ce] = aDX
	} else {
		g.efd[f.ce] = 0.0
	}
	g.etd[f.ce] = bDX
	if st.etk != nil {
		fixed := e.HeadFixed
		if e.Reversed {
			fixed = e.TailFixed
		}
		if !fixed {
			if e.Reversed {
				st.etk[f.ce] = endLeaves
			} else {
				st.etk[f.ce] = endArrives
			}
		}
	}
	st.lastSeg[ei] = f.ce
	f.ce++
}

func fillLayeredSegments(g *layeredGraph, st *layeredPlacementState, keyArr []float64, edges []LEdge) {
	f := &layeredSegFiller{g: g, st: st, keyArr: keyArr, edges: edges, next: g.real}
	for ei := range edges {
		f.fillEdge(ei)
	}
}

func groupTreeDepth(gr int32, parent []int32) int {
	d := 0
	for gr >= 0 {
		d++
		gr = parent[gr]
	}
	return d
}

func groupTreeLCA(x, y int32, parent []int32) int32 {
	dx := groupTreeDepth(x, parent)
	dy := groupTreeDepth(y, parent)
	for dx > dy {
		x = parent[x]
		dx--
	}
	for dy > dx {
		y = parent[y]
		dy--
	}
	for x != y {
		x = parent[x]
		y = parent[y]
	}
	return x
}

func buildLayeredGroups(g *layeredGraph, edges []LEdge, firstDummy []int32, span []int, groups *Groups) {
	if groups == nil {
		return
	}
	of, parent := groups.Of, groups.Parent
	g.groupParent = parent
	g.grp = make([]int32, g.n)
	copy(g.grp[:g.real], of[:g.real])
	for ei := range edges {
		if firstDummy[ei] < 0 {
			continue
		}
		gr := groupTreeLCA(of[edges[ei].Tail], of[edges[ei].Head], parent)
		d0 := int(firstDummy[ei])
		for d := d0; d < d0+span[ei]-1; d++ {
			g.grp[d] = gr
		}
	}
}

func buildLayeredCSR(g *layeredGraph, segments int) {
	g.succStart = make([]int, g.n+1)
	g.predStart = make([]int, g.n+1)
	for e := range segments {
		g.succStart[g.ef[e]+1]++
		g.predStart[g.et[e]+1]++
	}
	for i := range g.n {
		g.succStart[i+1] += g.succStart[i]
		g.predStart[i+1] += g.predStart[i]
	}
	g.succE = make([]int, segments)
	g.predE = make([]int, segments)
	sf := make([]int, g.n)
	pf := make([]int, g.n)
	copy(sf, g.succStart[:g.n])
	copy(pf, g.predStart[:g.n])
	for e := range segments {
		u := g.ef[e]
		g.succE[sf[u]] = e
		sf[u]++
		v := g.et[e]
		g.predE[pf[v]] = e
		pf[v]++
	}
}

func initLayeredLayerOrder(g *layeredGraph) {
	g.layerStart = make([]int, g.maxRank+2)
	for _, r := range g.rank {
		g.layerStart[r+1]++
	}
	for r := 0; r <= g.maxRank; r++ {
		g.layerStart[r+1] += g.layerStart[r]
	}
	g.order = make([]int, g.n)
	g.pos = make([]int32, g.n)

	// Initial order: depth-first from the top so that subtrees start out contiguous.
	byRank := make([]int, g.n)
	fill := make([]int, g.maxRank+1)
	copy(fill, g.layerStart[:g.maxRank+1])
	for i, r := range g.rank {
		byRank[fill[r]] = i
		fill[r]++
	}
	copy(fill, g.layerStart[:g.maxRank+1])
	visited := make([]bool, g.n)
	var stack []int
	for _, startV := range byRank {
		if visited[startV] {
			continue
		}
		stack = append(stack, startV)
		for len(stack) > 0 {
			v := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if visited[v] {
				continue
			}
			visited[v] = true
			r := g.rank[v]
			g.order[fill[r]] = v
			fill[r]++
			for j := g.succStart[v+1] - 1; j >= g.succStart[v]; j-- {
				nextW := g.et[g.succE[j]]
				if !visited[nextW] {
					stack = append(stack, nextW)
				}
			}
		}
	}
}

func sortLayerByKey(order []int, layerStart []int, r int, key func(int) float64) bool {
	s := layerStart[r]
	e := layerStart[r+1]
	if e-s < 2 {
		return false
	}
	for _, v := range order[s:e] {
		if math.IsNaN(key(v)) {
			return false
		}
	}
	slices.SortStableFunc(order[s:e], func(a, b int) int {
		return totalCmp(key(a), key(b))
	})
	return true
}

func sortLayeredInitialOrder(g *layeredGraph, keyArr []float64, nodes []LNode) {
	for r := 0; r <= g.maxRank; r++ {
		sortLayerByKey(g.order, g.layerStart, r, func(v int) float64 { return keyArr[v] })
	}
	pinned := false
	for i := range nodes {
		if nodes[i].Pin != 0 {
			pinned = true
			break
		}
	}
	if pinned {
		pinOf := func(v int) int32 {
			if v < g.real {
				return nodes[v].Pin
			}
			return 0
		}
		for r := 0; r <= g.maxRank; r++ {
			s := g.layerStart[r]
			e := g.layerStart[r+1]
			slices.SortStableFunc(g.order[s:e], func(a, b int) int {
				return cmp.Compare(pinOf(a), pinOf(b))
			})
		}
	}
	g.fixed = make([]bool, g.maxRank+1)
	hintFn := func(v int) float64 {
		if v < g.real && (nodes[v].Kind == KindStartPort || nodes[v].Kind == KindEndPort) {
			return nodes[v].Hint
		}
		return math.NaN()
	}
	for _, r := range [2]int{0, g.maxRank} {
		if sortLayerByKey(g.order, g.layerStart, r, hintFn) {
			g.fixed[r] = true
		}
	}
}

func layeredOrderOnlyResult(g *layeredGraph, nodes []LNode, edges []LEdge, opt *LayeredOptions, span []int, direct []bool, firstDummy []int32, crossings, declared int) LayeredResult {
	at := position(g, opt)
	for i := 0; i < g.real; i++ {
		nodes[i].X = at[i]
	}
	for ei := range edges {
		e := &edges[ei]
		a, b := e.Tail, e.Head
		if e.Reversed {
			a, b = e.Head, e.Tail
		}
		pts := []float64{float64(g.rank[a]), at[a]}
		if !direct[ei] && firstDummy[ei] >= 0 {
			d0 := int(firstDummy[ei])
			for d := d0; d < d0+span[ei]-1; d++ {
				pts = append(pts, float64(g.rank[d]), at[d])
			}
		}
		pts = append(pts, float64(g.rank[b]), at[b])
		e.Points = pts
	}
	cCopy := crossings
	dCopy := declared
	return LayeredResult{
		Crossings: &cCopy,
		Declared:  &dCopy,
	}
}
