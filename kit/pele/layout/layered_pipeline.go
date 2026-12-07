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
	step := 1
	if m > 0 {
		seen := make(map[uint64]struct{}, m)
		for i := range edges {
			e := &edges[i]
			a := uint64(min(e.Tail, e.Head))
			b := uint64(max(e.Tail, e.Head))
			key := a*uint64(realCount) + b
			if e.LabelW > 0.0 {
				step = 2
				break
			}
			if _, exists := seen[key]; exists {
				step = 2
				break
			}
			seen[key] = struct{}{}
		}
	}

	Orient(nodes, edges)
	Rank(nodes, edges, int32(step))

	span := make([]int, m)
	dummies := 0
	for ei := range edges {
		d := absDiffInt(nodes[edges[ei].Head].Rank, nodes[edges[ei].Tail].Rank)
		span[ei] = d
		if d > 1 {
			dummies += d - 1
		}
	}
	direct := make([]bool, m)
	if dummies > maxDummies {
		var longest []int
		for ei := 0; ei < m; ei++ {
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
	}

	n := realCount + dummies
	w := make([]float64, n)
	h := make([]float64, n)
	kind := make([]Kind, n)
	for i := range kind {
		kind[i] = KindDummy
	}
	rankArr := make([]int, n)
	maxRank := 0
	for i := range nodes {
		w[i] = nodes[i].W
		h[i] = nodes[i].H
		kind[i] = nodes[i].Kind
		rankArr[i] = nodes[i].Rank
		if nodes[i].Rank > maxRank {
			maxRank = nodes[i].Rank
		}
	}

	segments := 0
	for ei := 0; ei < m; ei++ {
		if !direct[ei] {
			segments += span[ei]
		}
	}
	ef := make([]int, segments)
	et := make([]int, segments)
	efd := make([]float64, segments)
	etd := make([]float64, segments)
	firstDummy := make([]int32, m)
	labelNode := make([]int32, m)
	for i := 0; i < m; i++ {
		firstDummy[i] = -1
		labelNode[i] = -1
	}
	heads := make([]uint8, maxRank+1)
	spans := false
	for i := range nodes {
		if nodes[i].Span > 0.0 && nodes[i].Kind == KindNode {
			spans = true
			break
		}
	}
	var efk, etk []endKind
	if spans {
		efk = make([]endKind, segments)
		etk = make([]endKind, segments)
	}
	firstSeg := make([]int, m)
	lastSeg := make([]int, m)
	keyArr := make([]float64, n)
	for i := 0; i < n; i++ {
		keyArr[i] = math.NaN()
	}
	for i := 0; i < realCount; i++ {
		keyArr[i] = nodes[i].Key
	}
	offsets := false
	{
		next := realCount
		ce := 0
		for ei := range edges {
			if direct[ei] {
				continue
			}
			e := &edges[ei]
			var a, b int
			var aDX, bDX float64
			if e.Reversed {
				a, b, aDX, bDX = e.Head, e.Tail, e.HeadDX, e.TailDX
			} else {
				a, b, aDX, bDX = e.Tail, e.Head, e.TailDX, e.HeadDX
			}
			if aDX != 0.0 || bDX != 0.0 {
				offsets = true
			}
			ra := rankArr[a]
			rb := rankArr[b]
			hasLabelRank := false
			labelRank := 0
			if e.LabelW > 0.0 {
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
				hasLabelRank = true
				labelRank = lr
			}
			prev := a
			if rb-ra > 1 {
				firstDummy[ei] = int32(next)
			}
			firstSeg[ei] = ce
			if efk != nil {
				fixed := e.TailFixed
				if e.Reversed {
					fixed = e.HeadFixed
				}
				if !fixed {
					if e.Reversed {
						efk[ce] = endArrives
					} else {
						efk[ce] = endLeaves
					}
				}
			}
			for r := ra + 1; r < rb; r++ {
				d := next
				next++
				rankArr[d] = r
				keyArr[d] = keyArr[a] + ((keyArr[b]-keyArr[a])*float64(r-ra))/float64(rb-ra)
				if hasLabelRank && labelRank == r {
					w[d] = e.LabelW
					h[d] = e.LabelH
					kind[d] = KindLabel
					labelNode[ei] = int32(d)
					if e.Reversed {
						heads[r] |= 2
					} else {
						heads[r] |= 1
					}
				} else {
					kind[d] = KindDummy
				}
				ef[ce] = prev
				et[ce] = d
				if prev == a {
					efd[ce] = aDX
				} else {
					efd[ce] = 0.0
				}
				ce++
				prev = d
			}
			ef[ce] = prev
			et[ce] = b
			if prev == a {
				efd[ce] = aDX
			} else {
				efd[ce] = 0.0
			}
			etd[ce] = bDX
			if etk != nil {
				fixed := e.HeadFixed
				if e.Reversed {
					fixed = e.TailFixed
				}
				if !fixed {
					if e.Reversed {
						etk[ce] = endLeaves
					} else {
						etk[ce] = endArrives
					}
				}
			}
			lastSeg[ei] = ce
			ce++
		}
	}

	// Bends belong to the innermost group containing both edge endpoints.
	var grp []int32
	var groupParent []int32
	if opt.Groups != nil {
		of := opt.Groups.Of
		parent := opt.Groups.Parent
		groupParent = parent
		grp = make([]int32, n)
		copy(grp[:realCount], of[:realCount])
		depth := func(gr int32) int {
			d := 0
			for gr >= 0 {
				d++
				gr = parent[gr]
			}
			return d
		}
		lca := func(x, y int32) int32 {
			dx := depth(x)
			dy := depth(y)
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
		for ei := range edges {
			if firstDummy[ei] < 0 {
				continue
			}
			gr := lca(of[edges[ei].Tail], of[edges[ei].Head])
			d0 := int(firstDummy[ei])
			for d := d0; d < d0+span[ei]-1; d++ {
				grp[d] = gr
			}
		}
	}

	succStart := make([]int, n+1)
	predStart := make([]int, n+1)
	for e := 0; e < segments; e++ {
		succStart[ef[e]+1]++
		predStart[et[e]+1]++
	}
	for i := 0; i < n; i++ {
		succStart[i+1] += succStart[i]
		predStart[i+1] += predStart[i]
	}
	succE := make([]int, segments)
	predE := make([]int, segments)
	{
		sf := make([]int, n)
		pf := make([]int, n)
		copy(sf, succStart[:n])
		copy(pf, predStart[:n])
		for e := 0; e < segments; e++ {
			u := ef[e]
			succE[sf[u]] = e
			sf[u]++
			v := et[e]
			predE[pf[v]] = e
			pf[v]++
		}
	}

	layerStart := make([]int, maxRank+2)
	for _, r := range rankArr {
		layerStart[r+1]++
	}
	for r := 0; r <= maxRank; r++ {
		layerStart[r+1] += layerStart[r]
	}
	order := make([]int, n)
	pos := make([]int32, n)

	// Initial order: depth-first from the top so that subtrees start out contiguous.
	{
		byRank := make([]int, n)
		fill := make([]int, maxRank+1)
		copy(fill, layerStart[:maxRank+1])
		for i, r := range rankArr {
			byRank[fill[r]] = i
			fill[r]++
		}
		copy(fill, layerStart[:maxRank+1])
		visited := make([]bool, n)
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
				r := rankArr[v]
				order[fill[r]] = v
				fill[r]++
				for j := succStart[v+1] - 1; j >= succStart[v]; j-- {
					nextW := et[succE[j]]
					if !visited[nextW] {
						stack = append(stack, nextW)
					}
				}
			}
		}
	}

	sortRank := func(r int, key func(int) float64) bool {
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
	for r := 0; r <= maxRank; r++ {
		sortRank(r, func(v int) float64 { return keyArr[v] })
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
			if v < realCount {
				return nodes[v].Pin
			}
			return 0
		}
		for r := 0; r <= maxRank; r++ {
			s := layerStart[r]
			e := layerStart[r+1]
			slices.SortStableFunc(order[s:e], func(a, b int) int {
				return cmp.Compare(pinOf(a), pinOf(b))
			})
		}
	}

	fixed := make([]bool, maxRank+1)
	hintFn := func(v int) float64 {
		if v < realCount && (nodes[v].Kind == KindStartPort || nodes[v].Kind == KindEndPort) {
			return nodes[v].Hint
		}
		return math.NaN()
	}
	for _, r := range [2]int{0, maxRank} {
		if sortRank(r, hintFn) {
			fixed[r] = true
		}
	}

	g := layeredGraph{
		n:           n,
		real:        realCount,
		maxRank:     maxRank,
		w:           w,
		kind:        kind,
		rank:        rankArr,
		ef:          ef,
		et:          et,
		efd:         efd,
		etd:         etd,
		succStart:   succStart,
		succE:       succE,
		predStart:   predStart,
		predE:       predE,
		layerStart:  layerStart,
		order:       order,
		pos:         pos,
		offsets:     offsets,
		fixed:       fixed,
		grp:         grp,
		groupParent: groupParent,
	}
	setPositions(&g)

	crossings := 0
	declared := 0
	if segments > 0 && maxRank > 0 {
		crossings, declared = reduceCrossings(&g, nodes)
		setPositions(&g)
	}

	if opt.OrderOnly {
		at := position(&g, &opt)
		for i := 0; i < realCount; i++ {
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

	if efk != nil && etk != nil {
		spread(&g, nodes, efk, etk)
	}

	xs := position(&g, &opt)

	empty := emptyRanks(&g)
	if efk != nil && etk != nil {
		free := freeEnds(&g, efk, etk)
		alignLabels(&g, nodes, xs, &free, &opt, empty)
		settle(&g, nodes, xs, efk, etk, &free, empty)
		snap(&g, xs, empty, &opt)
		for ei := range edges {
			if direct[ei] {
				continue
			}
			e := &edges[ei]
			aDX := g.efd[firstSeg[ei]]
			bDX := g.etd[lastSeg[ei]]
			if e.Reversed {
				e.TailDX = bDX
				e.HeadDX = aDX
			} else {
				e.TailDX = aDX
				e.HeadDX = bDX
			}
		}
	}

	alignPorts(&g, xs, empty)

	onLine := make([]bool, n)
	if empty != nil && !opt.Tracks {
		sepVal := opt.EdgeSep
		if opt.Apart {
			sepVal = 0.0
		}
		straighten(&g, xs, empty, firstDummy, span, sepVal, onLine)
	}
	if !opt.Tracks {
		pastLabels(&g, xs, firstDummy, span, opt.EdgeSep, onLine)
	}

	pieceStart := make([]int, m+1)
	var pcs *pieces
	if opt.Tracks || (efk != nil && !opt.Straight) {
		pcs = &pieces{}
	}
	trackCount := make([]int32, maxRank+1)
	if pcs != nil {
		for ei := 0; ei < m; ei++ {
			pieceStart[ei] = len(pcs.from)
			if direct[ei] {
				continue
			}
			d0 := firstDummy[ei]
			isTwin := false
			if d0 >= 0 {
				d0u := int(d0)
				for d := d0u; d < d0u+span[ei]-1; d++ {
					bare := empty != nil && empty[g.rank[d]]
					if !opt.Tracks && bare != onLine[d] {
						isTwin = true
					}
				}
			}
			if isTwin {
				continue
			}
			x := xs[g.ef[firstSeg[ei]]] + g.efd[firstSeg[ei]]
			curRank := g.rank[g.ef[firstSeg[ei]]]
			if d0 >= 0 {
				d0u := int(d0)
				for d := d0u; d < d0u+span[ei]-1; d++ {
					if empty != nil && empty[g.rank[d]] {
						continue
					}
					pcs.from = append(pcs.from, x)
					pcs.to = append(pcs.to, xs[d])
					pcs.rank = append(pcs.rank, curRank)
					pcs.lower = append(pcs.lower, int32(d))
					x = xs[d]
					curRank = g.rank[d]
				}
			}
			pcs.from = append(pcs.from, x)
			pcs.to = append(pcs.to, xs[g.et[lastSeg[ei]]]+g.etd[lastSeg[ei]])
			pcs.rank = append(pcs.rank, curRank)
			pcs.lower = append(pcs.lower, -1)
		}
		pieceStart[m] = len(pcs.from)
	}

	portOnly := func(r int, targetKind Kind) bool {
		found := false
		for i := g.layerStart[r]; i < g.layerStart[r+1]; i++ {
			k := g.kind[g.order[i]]
			if k == targetKind {
				found = true
			} else if k != KindDummy {
				return false
			}
		}
		return found
	}
	startRanks := 0
	if portOnly(0, KindStartPort) {
		startRanks = step
	}
	endRanks := 0
	if portOnly(maxRank, KindEndPort) {
		endRanks = step
	}

	run := make([]float64, maxRank+1)
	for e := 0; e < segments; e++ {
		across := math.Abs(xs[g.ef[e]] + g.efd[e] - xs[g.et[e]] - g.etd[e])
		r := g.rank[g.ef[e]]
		if across > run[r] {
			run[r] = across
		}
	}
	bandTop := make([]float64, maxRank+1)
	bandBottom := make([]float64, maxRank+1)
	usual := func(r int) float64 {
		sep := opt.RankSep
		if r < startRanks || r+endRanks >= maxRank {
			sep = opt.PortSep
		}
		return sep / float64(step)
	}
	gapUnder := make([]float64, maxRank+1)
	for r := 0; r < maxRank; r++ {
		if pcs != nil {
			gapUnder[r] = usual(r)
		} else {
			gapUnder[r] = max(usual(r), min(maxGap*opt.RankSep/float64(step), run[r]*minSlope))
		}
	}

	between := make([]bool, maxRank+1)
	for i := range between {
		between[i] = true
	}
	for i := 0; i < realCount; i++ {
		between[g.rank[i]] = false
	}
	for r := 1; r < maxRank; r++ {
		if opt.Tracks || !between[r] || (heads[r] != 1 && heads[r] != 2) {
			continue
		}
		targetGap := gapUnder[r]
		if heads[r] == 1 {
			targetGap = gapUnder[r-1]
		}
		shift := min(opt.HeadRoom/2.0, targetGap/2.0)
		if heads[r] == 1 {
			gapUnder[r-1] -= shift
			gapUnder[r] += shift
		} else {
			gapUnder[r-1] += shift
			gapUnder[r] -= shift
		}
	}

	margin := levelMargin
	leastPitch := levelPitch
	mostPitch := levelPitch
	if opt.Tracks {
		margin = trackMargin
		leastPitch = trackPitch
		mostPitch = trackSpread
	}
	below := make([]int, maxRank+1)
	if pcs != nil {
		room := make([]float64, maxRank+1)
		for r := 0; r < maxRank; r++ {
			if empty != nil && empty[r] {
				continue
			}
			next := r + 1
			room[r] = gapUnder[r]
			for next < maxRank && empty != nil && empty[next] {
				room[r] += gapUnder[next]
				next++
			}
			below[r] = next
		}
		for k := 0; k < len(pcs.from); k++ {
			var isWide uint8
			if math.Abs(pcs.from[k]-pcs.to[k]) > levelWide*room[pcs.rank[k]] {
				isWide = 1
			}
			pcs.wide = append(pcs.wide, isWide)
		}
		tall := make([]float64, maxRank+1)
		assignTracks(pcs, trackCount, !opt.Tracks, room, tall)
		for r := 0; r < maxRank; r++ {
			if trackCount[r] > 0 {
				need := 2.0*margin + float64(trackCount[r]-1)*leastPitch
				gapUnder[r] += max(need-room[r], 0.0)
			} else if tall[r] > 0.0 {
				gapUnder[r] += max(min(maxGap*opt.RankSep, tall[r])-room[r], 0.0)
			}
		}
	}

	y := 0.0
	for r := 0; r <= maxRank; r++ {
		rh := 0.0
		for i := g.layerStart[r]; i < g.layerStart[r+1]; i++ {
			hi := h[g.order[i]]
			if hi > rh {
				rh = hi
			}
		}
		bandTop[r] = y
		bandBottom[r] = y + rh
		y += rh + gapUnder[r]
	}
	height := y

	inset := func(d int) float64 {
		if g.kind[d] == KindDummy && between[g.rank[d]] && !opt.Tracks {
			return (bandBottom[g.rank[d]] - bandTop[g.rank[d]]) / 4.0
		}
		return 0.0
	}

	trackY := func(pcs *pieces, piece int, onTrack int32) float64 {
		r := pcs.rank[piece]
		top := bandBottom[r]
		bottom := bandTop[below[r]]
		count := pcs.levels[piece]
		if opt.Tracks {
			count = trackCount[r]
		}
		pitch := 0.0
		if count > 1 {
			pitch = min(mostPitch, (bottom-top-2.0*margin)/float64(count-1))
		}
		return (top+bottom)/2.0 + (float64(onTrack)-float64(count-1)/2.0)*pitch
	}

	minX := math.Inf(1)
	maxX := math.Inf(-1)
	for i := 0; i < n; i++ {
		half := g.w[i] / 2.0
		if xs[i]-half < minX {
			minX = xs[i] - half
		}
		if xs[i]+half > maxX {
			maxX = xs[i] + half
		}
	}

	arrives := make([]bool, maxRank+1)
	leaves := make([]bool, maxRank+1)
	if efk != nil {
		for i := 0; i < realCount; i++ {
			if g.kind[i] != KindNode {
				continue
			}
			if g.predStart[i+1] > g.predStart[i] {
				arrives[g.rank[i]] = true
			}
			if g.succStart[i+1] > g.succStart[i] {
				leaves[g.rank[i]] = true
			}
		}
	}
	for i := range nodes {
		node := &nodes[i]
		r := node.Rank
		node.X = xs[i] - minX
		if g.kind[i] == KindNode && leaves[r] && !arrives[r] {
			node.Y = bandBottom[r] - node.H/2.0
		} else if g.kind[i] == KindNode && arrives[r] && !leaves[r] {
			node.Y = bandTop[r] + node.H/2.0
		} else {
			node.Y = (bandTop[r] + bandBottom[r]) / 2.0
		}
	}

	for ei := range edges {
		e := &edges[ei]
		var firstIdx, lastIdx int
		var firstDX, lastDX float64
		if e.Reversed {
			firstIdx, lastIdx = e.Head, e.Tail
			firstDX, lastDX = e.HeadDX, e.TailDX
		} else {
			firstIdx, lastIdx = e.Tail, e.Head
			firstDX, lastDX = e.TailDX, e.HeadDX
		}
		first := &nodes[firstIdx]
		last := &nodes[lastIdx]
		pts := []float64{first.X + firstDX, first.Y + first.H/2.0}
		d0 := firstDummy[ei]
		if pcs != nil && pieceStart[ei+1] > pieceStart[ei] {
			for k := pieceStart[ei]; k < pieceStart[ei+1]; k++ {
				if pcs.track[k] >= 0 && (opt.Tracks || pcs.wide[k] == 1) {
					across := trackY(pcs, k, pcs.track[k])
					pts = append(pts, pcs.from[k]-minX, across, pcs.to[k]-minX, across)
				} else if pcs.track[k] > 0 {
					pts = append(pts, pcs.from[k]-minX, trackY(pcs, k, pcs.track[k]-1))
				}
				dSigned := pcs.lower[k]
				if dSigned < 0 {
					continue
				}
				d := int(dSigned)
				top := bandTop[g.rank[d]]
				bottom := bandBottom[g.rank[d]]
				ins := inset(d)
				pts = append(pts, xs[d]-minX, top+ins)
				if bottom > top {
					pts = append(pts, xs[d]-minX, bottom-ins)
				}
			}
		} else if d0 >= 0 {
			d0u := int(d0)
			for d := d0u; d < d0u+span[ei]-1; d++ {
				if onLine[d] {
					continue
				}
				x := xs[d] - minX
				top := bandTop[g.rank[d]]
				bottom := bandBottom[g.rank[d]]
				ins := inset(d)
				pts = append(pts, x, top+ins)
				if bottom > top {
					pts = append(pts, x, bottom-ins)
				}
			}
		}
		pts = append(pts, last.X+lastDX, last.Y-last.H/2.0)
		if e.Reversed {
			i := 0
			j := len(pts) - 2
			for i < j {
				pts[i], pts[j] = pts[j], pts[i]
				pts[i+1], pts[j+1] = pts[j+1], pts[i+1]
				i += 2
				j -= 2
			}
		}
		ln := labelNode[ei]
		if ln >= 0 {
			lnu := int(ln)
			e.LabelX = xs[lnu] - minX
			e.LabelY = (bandTop[g.rank[lnu]] + bandBottom[g.rank[lnu]]) / 2.0
		} else if e.LabelW > 0.0 {
			e.LabelX = (pts[0] + pts[len(pts)-2]) / 2.0
			e.LabelY = (pts[1] + pts[len(pts)-1]) / 2.0
		}
		e.Points = pts
	}

	return LayeredResult{
		Width:  maxX - minX,
		Height: height,
	}
}
