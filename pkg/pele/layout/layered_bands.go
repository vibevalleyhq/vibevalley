package layout

import "math"

type layeredPlacementState struct {
	step       int
	segments   int
	h          []float64
	span       []int
	direct     []bool
	firstDummy []int32
	labelNode  []int32
	firstSeg   []int
	lastSeg    []int
	heads      []uint8
	efk        []endKind
	etk        []endKind
}

type bandGeom struct {
	bandTop    []float64
	bandBottom []float64
	below      []int
	gapUnder   []float64
	between    []bool
	height     float64
}

func layerRankOnlyPorts(g *layeredGraph, r int, targetKind Kind) bool {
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

func buildLayeredPieces(g *layeredGraph, st *layeredPlacementState, xs []float64, empty []bool, onLine []bool, opt LayeredOptions, m int) (*pieces, []int) {
	pieceStart := make([]int, m+1)
	var pcs *pieces
	if opt.Tracks || (st.efk != nil && !opt.Straight) {
		pcs = &pieces{}
	}
	if pcs != nil {
		for ei := range m {
			pieceStart[ei] = len(pcs.from)
			appendEdgePieces(pcs, g, st, xs, empty, onLine, opt, ei)
		}
		pieceStart[m] = len(pcs.from)
	}
	return pcs, pieceStart
}

func appendEdgePieces(pcs *pieces, g *layeredGraph, st *layeredPlacementState, xs []float64, empty []bool, onLine []bool, opt LayeredOptions, ei int) {
	if st.direct[ei] {
		return
	}
	d0 := st.firstDummy[ei]
	isTwin := false
	if d0 >= 0 {
		d0u := int(d0)
		for d := d0u; d < d0u+st.span[ei]-1; d++ {
			bare := empty != nil && empty[g.rank[d]]
			if !opt.Tracks && bare != onLine[d] {
				isTwin = true
			}
		}
	}
	if isTwin {
		return
	}
	x := xs[g.ef[st.firstSeg[ei]]] + g.efd[st.firstSeg[ei]]
	curRank := g.rank[g.ef[st.firstSeg[ei]]]
	if d0 >= 0 {
		d0u := int(d0)
		for d := d0u; d < d0u+st.span[ei]-1; d++ {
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
	pcs.to = append(pcs.to, xs[g.et[st.lastSeg[ei]]]+g.etd[st.lastSeg[ei]])
	pcs.rank = append(pcs.rank, curRank)
	pcs.lower = append(pcs.lower, -1)
}

func layerUsualGap(r, startRanks, endRanks, maxRank, step int, opt LayeredOptions) float64 {
	sep := opt.RankSep
	if r < startRanks || r+endRanks >= maxRank {
		sep = opt.PortSep
	}
	return sep / float64(step)
}

func (bg *bandGeom) computeInitialGaps(g *layeredGraph, st *layeredPlacementState, xs []float64, step, startRanks, endRanks int, opt LayeredOptions) {
	maxRank := g.maxRank
	run := make([]float64, maxRank+1)
	for e := range st.segments {
		across := math.Abs(xs[g.ef[e]] + g.efd[e] - xs[g.et[e]] - g.etd[e])
		r := g.rank[g.ef[e]]
		if across > run[r] {
			run[r] = across
		}
	}
	bg.between = make([]bool, maxRank+1)
	for i := range bg.between {
		bg.between[i] = true
	}
	for i := range g.real {
		bg.between[g.rank[i]] = false
	}
	for r := range maxRank {
		usual := layerUsualGap(r, startRanks, endRanks, maxRank, step, opt)
		bg.gapUnder[r] = max(usual, min(maxGap*opt.RankSep/float64(step), run[r]*minSlope))
	}
}

func (bg *bandGeom) shiftHeadLabelGaps(g *layeredGraph, st *layeredPlacementState, opt LayeredOptions) {
	maxRank := g.maxRank
	for r := 1; r < maxRank; r++ {
		if opt.Tracks || !bg.between[r] || (st.heads[r] != 1 && st.heads[r] != 2) {
			continue
		}
		targetGap := bg.gapUnder[r]
		if st.heads[r] == 1 {
			targetGap = bg.gapUnder[r-1]
		}
		shift := min(opt.HeadRoom/2.0, targetGap/2.0)
		if st.heads[r] == 1 {
			bg.gapUnder[r-1] -= shift
			bg.gapUnder[r] += shift
		} else {
			bg.gapUnder[r-1] += shift
			bg.gapUnder[r] -= shift
		}
	}
}

func (bg *bandGeom) applyTrackGaps(g *layeredGraph, pcs *pieces, trackCount []int32, margin, leastPitch float64, opt LayeredOptions, empty []bool) {
	maxRank := g.maxRank
	room := make([]float64, maxRank+1)
	for r := range maxRank {
		if empty != nil && empty[r] {
			continue
		}
		next := r + 1
		room[r] = bg.gapUnder[r]
		for next < maxRank && empty != nil && empty[next] {
			room[r] += bg.gapUnder[next]
			next++
		}
		bg.below[r] = next
	}
	for k := range pcs.from {
		var isWide uint8
		if math.Abs(pcs.from[k]-pcs.to[k]) > levelWide*room[pcs.rank[k]] {
			isWide = 1
		}
		pcs.wide = append(pcs.wide, isWide)
	}
	tall := make([]float64, maxRank+1)
	assignTracks(pcs, trackCount, !opt.Tracks, room, tall)
	for r := range maxRank {
		if trackCount[r] > 0 {
			need := 2.0*margin + float64(trackCount[r]-1)*leastPitch
			bg.gapUnder[r] += max(need-room[r], 0.0)
		} else if tall[r] > 0.0 {
			bg.gapUnder[r] += max(min(maxGap*opt.RankSep, tall[r])-room[r], 0.0)
		}
	}
}

func (bg *bandGeom) computeVerticalBands(g *layeredGraph, h []float64) {
	maxRank := g.maxRank
	bg.bandTop = make([]float64, maxRank+1)
	bg.bandBottom = make([]float64, maxRank+1)
	y := 0.0
	for r := 0; r <= maxRank; r++ {
		rh := 0.0
		for i := g.layerStart[r]; i < g.layerStart[r+1]; i++ {
			hi := h[g.order[i]]
			if hi > rh {
				rh = hi
			}
		}
		bg.bandTop[r] = y
		bg.bandBottom[r] = y + rh
		y += rh + bg.gapUnder[r]
	}
	bg.height = y
}

func (bg *bandGeom) inset(g *layeredGraph, d int, tracks bool) float64 {
	if g.kind[d] == KindDummy && bg.between[g.rank[d]] && !tracks {
		return (bg.bandBottom[g.rank[d]] - bg.bandTop[g.rank[d]]) / 4.0
	}
	return 0.0
}

func (bg *bandGeom) trackY(pcs *pieces, piece int, onTrack int32, trackCount []int32, opt LayeredOptions) float64 {
	r := pcs.rank[piece]
	top := bg.bandBottom[r]
	bottom := bg.bandTop[bg.below[r]]
	count := pcs.levels[piece]
	if opt.Tracks {
		count = trackCount[r]
	}
	margin, mostPitch := trackMargin, trackSpread
	if !opt.Tracks {
		margin, mostPitch = levelMargin, levelPitch
	}
	pitch := 0.0
	if count > 1 {
		pitch = min(mostPitch, (bottom-top-2.0*margin)/float64(count-1))
	}
	return (top+bottom)/2.0 + (float64(onTrack)-float64(count-1)/2.0)*pitch
}

func finishPlacedEdgePoints(ei int, g *layeredGraph, nodes []LNode, edges []LEdge, xs, bandTop, bandBottom []float64, st *layeredPlacementState, bg *bandGeom, pcs *pieces, pieceStart []int, trackCount []int32, onLine []bool, minX float64, opt LayeredOptions) []float64 {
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
	d0 := st.firstDummy[ei]
	if pcs != nil && pieceStart[ei+1] > pieceStart[ei] {
		for k := pieceStart[ei]; k < pieceStart[ei+1]; k++ {
			if pcs.track[k] >= 0 && (opt.Tracks || pcs.wide[k] == 1) {
				across := bg.trackY(pcs, k, pcs.track[k], trackCount, opt)
				pts = append(pts, pcs.from[k]-minX, across, pcs.to[k]-minX, across)
			} else if pcs.track[k] > 0 {
				pts = append(pts, pcs.from[k]-minX, bg.trackY(pcs, k, pcs.track[k]-1, trackCount, opt))
			}
			dSigned := pcs.lower[k]
			if dSigned < 0 {
				continue
			}
			d := int(dSigned)
			top := bg.bandTop[g.rank[d]]
			bottom := bg.bandBottom[g.rank[d]]
			ins := bg.inset(g, d, opt.Tracks)
			pts = append(pts, xs[d]-minX, top+ins)
			if bottom > top {
				pts = append(pts, xs[d]-minX, bottom-ins)
			}
		}
	} else if d0 >= 0 {
		d0u := int(d0)
		for d := d0u; d < d0u+st.span[ei]-1; d++ {
			if onLine[d] {
				continue
			}
			x := xs[d] - minX
			top := bg.bandTop[g.rank[d]]
			bottom := bg.bandBottom[g.rank[d]]
			ins := bg.inset(g, d, opt.Tracks)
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
	ln := st.labelNode[ei]
	if ln >= 0 {
		lnu := int(ln)
		e.LabelX = xs[lnu] - minX
		e.LabelY = (bandTop[g.rank[lnu]] + bandBottom[g.rank[lnu]]) / 2.0
	} else if e.LabelW > 0.0 {
		e.LabelX = (pts[0] + pts[len(pts)-2]) / 2.0
		e.LabelY = (pts[1] + pts[len(pts)-1]) / 2.0
	}
	return pts
}

func finishLayeredPlacement(g *layeredGraph, nodes []LNode, edges []LEdge, opt LayeredOptions, st layeredPlacementState) LayeredResult {
	n := g.n
	realCount := g.real
	maxRank := g.maxRank
	m := len(edges)
	step := st.step

	if st.efk != nil && st.etk != nil {
		spread(g, nodes, st.efk, st.etk)
	}

	xs := position(g, &opt)
	empty := emptyRanks(g)
	if st.efk != nil && st.etk != nil {
		free := freeEnds(g, st.efk, st.etk)
		alignLabels(g, nodes, xs, &free, &opt, empty)
		settle(g, nodes, xs, st.efk, st.etk, &free, empty)
		snap(g, xs, empty, &opt)
		for ei := range edges {
			if st.direct[ei] {
				continue
			}
			e := &edges[ei]
			aDX := g.efd[st.firstSeg[ei]]
			bDX := g.etd[st.lastSeg[ei]]
			if e.Reversed {
				e.TailDX, e.HeadDX = bDX, aDX
			} else {
				e.TailDX, e.HeadDX = aDX, bDX
			}
		}
	}

	alignPorts(g, xs, empty)

	onLine := make([]bool, n)
	if empty != nil && !opt.Tracks {
		sepVal := opt.EdgeSep
		if opt.Apart {
			sepVal = 0.0
		}
		straighten(g, xs, empty, st.firstDummy, st.span, sepVal, onLine)
	}
	if !opt.Tracks {
		pastLabels(g, xs, st.firstDummy, st.span, opt.EdgeSep, onLine)
	}

	pcs, pieceStart := buildLayeredPieces(g, &st, xs, empty, onLine, opt, m)
	trackCount := make([]int32, maxRank+1)

	bg := &bandGeom{gapUnder: make([]float64, maxRank+1), below: make([]int, maxRank+1)}
	startRanks := 0
	if layerRankOnlyPorts(g, 0, KindStartPort) {
		startRanks = step
	}
	endRanks := 0
	if layerRankOnlyPorts(g, maxRank, KindEndPort) {
		endRanks = step
	}
	bg.computeInitialGaps(g, &st, xs, step, startRanks, endRanks, opt)
	bg.shiftHeadLabelGaps(g, &st, opt)

	margin, leastPitch := levelMargin, levelPitch
	if opt.Tracks {
		margin, leastPitch = trackMargin, trackPitch
	}
	if pcs != nil {
		bg.applyTrackGaps(g, pcs, trackCount, margin, leastPitch, opt, empty)
	}
	bg.computeVerticalBands(g, st.h)

	minX := math.Inf(1)
	maxX := math.Inf(-1)
	for i := range n {
		half := g.w[i] / 2.0
		minX = math.Min(minX, xs[i]-half)
		maxX = math.Max(maxX, xs[i]+half)
	}

	arrives := make([]bool, maxRank+1)
	leaves := make([]bool, maxRank+1)
	if st.efk != nil {
		for i := range realCount {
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
			node.Y = bg.bandBottom[r] - node.H/2.0
		} else if g.kind[i] == KindNode && arrives[r] && !leaves[r] {
			node.Y = bg.bandTop[r] + node.H/2.0
		} else {
			node.Y = (bg.bandTop[r] + bg.bandBottom[r]) / 2.0
		}
	}

	for ei := range edges {
		edges[ei].Points = finishPlacedEdgePoints(ei, g, nodes, edges, xs, bg.bandTop, bg.bandBottom, &st, bg, pcs, pieceStart, trackCount, onLine, minX, opt)
	}

	return LayeredResult{
		Width:  maxX - minX,
		Height: bg.height,
	}
}
