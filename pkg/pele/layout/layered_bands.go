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

func finishLayeredPlacement(g *layeredGraph, nodes []LNode, edges []LEdge, opt LayeredOptions, st layeredPlacementState) LayeredResult {
	n := g.n
	realCount := g.real
	maxRank := g.maxRank
	m := len(edges)
	step := st.step
	segments := st.segments
	h := st.h
	span := st.span
	direct := st.direct
	firstDummy := st.firstDummy
	labelNode := st.labelNode
	firstSeg := st.firstSeg
	lastSeg := st.lastSeg
	heads := st.heads
	efk := st.efk
	etk := st.etk

	if efk != nil && etk != nil {
		spread(g, nodes, efk, etk)
	}

	xs := position(g, &opt)

	empty := emptyRanks(g)
	if efk != nil && etk != nil {
		free := freeEnds(g, efk, etk)
		alignLabels(g, nodes, xs, &free, &opt, empty)
		settle(g, nodes, xs, efk, etk, &free, empty)
		snap(g, xs, empty, &opt)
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

	alignPorts(g, xs, empty)

	onLine := make([]bool, n)
	if empty != nil && !opt.Tracks {
		sepVal := opt.EdgeSep
		if opt.Apart {
			sepVal = 0.0
		}
		straighten(g, xs, empty, firstDummy, span, sepVal, onLine)
	}
	if !opt.Tracks {
		pastLabels(g, xs, firstDummy, span, opt.EdgeSep, onLine)
	}

	pieceStart := make([]int, m+1)
	var pcs *pieces
	if opt.Tracks || (efk != nil && !opt.Straight) {
		pcs = &pieces{}
	}
	trackCount := make([]int32, maxRank+1)
	if pcs != nil {
		for ei := range m {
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
	for e := range segments {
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
	for r := range maxRank {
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
	for i := range realCount {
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
		for r := range maxRank {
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
	for i := range n {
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
