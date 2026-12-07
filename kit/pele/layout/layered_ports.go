package layout

import (
	"cmp"
	"math"
	"slices"
)

const (
	portPitch = 16.0
	minPitch  = 8.0
	snapDist  = 12.0
	bendSnap  = 24.0
	leanClear = 40.0
)

func sideEnds(g *layeredGraph, v, side int, span float64, kinds []endKind, ids *[]int, room *[]float64) float64 {
	var start, list, other []int
	if side == 0 {
		start, list, other = g.predStart, g.predE, g.ef
	} else {
		start, list, other = g.succStart, g.succE, g.et
	}
	pos := g.pos
	for _, e := range list[start[v]:start[v+1]] {
		if kinds[e] != endHeld {
			*ids = append(*ids, e)
		}
	}
	if len(*ids) < 2 {
		return 0.0
	}
	slices.SortStableFunc(*ids, func(a, b int) int {
		if c := cmp.Compare(pos[other[a]], pos[other[b]]); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
	*room = make([]float64, len(*ids))
	fill := func(share func(bool, bool) float64) float64 {
		total := 0.0
		(*room)[0] = 0.0
		for k := 1; k < len(*ids); k++ {
			same := kinds[(*ids)[k]] == kinds[(*ids)[k-1]]
			(*room)[k] = share(same && kinds[(*ids)[k]] == endLeaves, same)
			total += (*room)[k]
		}
		return total
	}
	total := fill(func(bool, bool) float64 { return 1.0 })
	if span/total < minPitch {
		total = fill(func(leaves, _ bool) float64 {
			if leaves {
				return 0.5
			}
			return 1.0
		})
	}
	if span/total < minPitch {
		total = fill(func(_, same bool) float64 {
			if same {
				return 0.0
			}
			return 1.0
		})
	}
	if total == 0.0 {
		return 0.0
	}
	pitch := min(portPitch, span/total)
	for k := 1; k < len(*ids); k++ {
		(*room)[k] *= pitch
	}
	return total * pitch
}

func spread(g *layeredGraph, nodes []LNode, efk, etk []endKind) {
	for v := 0; v < g.real; v++ {
		node := &nodes[v]
		span := min(node.Span, g.w[v])
		if span <= 0.0 || node.Kind != KindNode {
			continue
		}
		for side := 0; side < 2; side++ {
			var ids []int
			var room []float64
			kinds := efk
			if side == 0 {
				kinds = etk
			}
			total := sideEnds(g, v, side, span, kinds, &ids, &room)
			if total == 0.0 {
				continue
			}
			dx := g.efd
			if side == 0 {
				dx = g.etd
			}
			at := -total / 2.0
			for k, id := range ids {
				at += room[k]
				dx[id] = at
			}
		}
	}
}

func follow(g *layeredGraph, empty []bool, e, side int) int {
	if empty == nil {
		return e
	}
	for iter := 0; iter < 100_000; iter++ {
		u := g.et[e]
		if side == 0 {
			u = g.ef[e]
		}
		if g.kind[u] != KindDummy || !empty[g.rank[u]] {
			break
		}
		if side == 0 {
			e = g.predE[g.predStart[u]]
		} else {
			e = g.succE[g.succStart[u]]
		}
	}
	return e
}

func alignPorts(g *layeredGraph, xs []float64, empty []bool) {
	targets := [2]struct {
		r    int
		kind Kind
	}{
		{0, KindStartPort},
		{g.maxRank, KindEndPort},
	}
	for _, tgt := range targets {
		r := tgt.r
		targetKind := tgt.kind
		s := g.layerStart[r]
		end := g.layerStart[r+1]
		to := make([]float64, 0, end-s)
		start := targetKind == KindStartPort
		for i := s; i < end; i++ {
			v := g.order[i]
			var deg int
			if start {
				deg = g.succStart[v+1] - g.succStart[v]
			} else {
				deg = g.predStart[v+1] - g.predStart[v]
			}
			if g.kind[v] != targetKind || deg != 1 {
				break
			}
			var seg int
			var followSide int
			if start {
				seg = g.succE[g.succStart[v]]
				followSide = 1
			} else {
				seg = g.predE[g.predStart[v]]
				followSide = 0
			}
			e := follow(g, empty, seg, followSide)
			var at float64
			if start {
				at = xs[g.et[e]] + g.etd[e]
			} else {
				at = xs[g.ef[e]] + g.efd[e]
			}
			if len(to) > 0 && at < to[len(to)-1]+twin {
				break
			}
			to = append(to, at)
		}
		if len(to) == 0 || len(to) != end-s {
			continue
		}
		for idx, at := range to {
			xs[g.order[s+idx]] = at
		}
	}
}

func freeEnds(g *layeredGraph, efk, etk []endKind) [2][]int32 {
	free := [2][]int32{make([]int32, g.n), make([]int32, g.n)}
	for e := 0; e < len(g.ef); e++ {
		if etk[e] != endHeld {
			free[0][g.et[e]]++
		}
		if efk[e] != endHeld {
			free[1][g.ef[e]]++
		}
	}
	return free
}

func alignLabels(g *layeredGraph, nodes []LNode, xs []float64, free *[2][]int32, opt *LayeredOptions, empty []bool) {
	sep := opt.EdgeSep
	placed := func(v int) bool {
		return g.kind[v] == KindLabel || (g.kind[v] == KindDummy && (empty == nil || !empty[g.rank[v]]))
	}
	endInfo := func(e, side int) (float64, int32) {
		var u int
		var x float64
		if side == 0 {
			u = g.ef[e]
			x = xs[u] + g.efd[e]
		} else {
			u = g.et[e]
			x = xs[u] + g.etd[e]
		}
		count := int32(0)
		if u < g.real && nodes[u].Kind == KindNode {
			count = free[1-side][u]
		}
		return x, count
	}
	room := func(v int) (float64, float64) {
		s := g.layerStart[g.rank[v]]
		i := s + int(g.pos[v])
		clearDist := func(other int) float64 {
			var gap float64
			if g.kind[other] == KindNode {
				gap = opt.NodeSep/2.0 + sep/2.0
			} else if g.kind[other] == g.kind[v] {
				gap = sep
			} else {
				gap = sep / 2.0
			}
			return g.w[other]/2.0 + g.w[v]/2.0 + gap
		}
		lo := math.Inf(-1)
		if i > s {
			lo = xs[g.order[i-1]] + clearDist(g.order[i-1])
		}
		hi := math.Inf(1)
		if i+1 < g.layerStart[g.rank[v]+1] {
			hi = xs[g.order[i+1]] - clearDist(g.order[i+1])
		}
		return lo, hi
	}
	choose := func(x float64, upX float64, upC int32, downX float64, downC int32, lo, hi float64) float64 {
		var upFirst bool
		if upC != downC {
			upFirst = upC < downC
		} else {
			upFirst = math.Abs(upX-x) <= math.Abs(downX-x)
		}
		var choices [2]float64
		if upFirst {
			choices = [2]float64{upX, downX}
		} else {
			choices = [2]float64{downX, upX}
		}
		for _, choice := range choices {
			if choice >= lo && choice <= hi {
				return choice
			}
		}
		return max(min(choices[0], hi), lo)
	}

	done := make([]bool, g.n)
	var chain []int
	for r := 1; r < g.maxRank; r++ {
		for i := g.layerStart[r]; i < g.layerStart[r+1]; i++ {
			v := g.order[i]
			if !placed(v) || done[v] {
				continue
			}
			top := v
			for g.kind[g.ef[g.predE[g.predStart[top]]]].isDummy() {
				top = g.ef[g.predE[g.predStart[top]]]
			}
			bottom := top
			lo := math.Inf(-1)
			hi := math.Inf(1)
			chain = chain[:0]
			d := top
			for g.kind[d].isDummy() {
				bottom = d
				if placed(d) {
					done[d] = true
					chain = append(chain, d)
					least, most := room(d)
					if least > lo {
						lo = least
					}
					if most < hi {
						hi = most
					}
				}
				d = g.et[g.succE[g.succStart[d]]]
			}
			if lo <= hi {
				upX, upC := endInfo(g.predE[g.predStart[top]], 0)
				downX, downC := endInfo(g.succE[g.succStart[bottom]], 1)
				x := choose(xs[chain[0]], upX, upC, downX, downC, lo, hi)
				for _, cd := range chain {
					xs[cd] = x
				}
				continue
			}
			for _, cd := range chain {
				least, most := room(cd)
				if least > most {
					continue
				}
				upE := follow(g, empty, g.predE[g.predStart[cd]], 0)
				downE := follow(g, empty, g.succE[g.succStart[cd]], 1)
				upX, upC := endInfo(upE, 0)
				downX, downC := endInfo(downE, 1)
				xs[cd] = choose(xs[cd], upX, upC, downX, downC, least, most)
			}
		}
	}
}

type sideGroup struct {
	v    int
	side int
	span float64
	ids  []int
	room []float64
	all  []int
}

func settle(g *layeredGraph, nodes []LNode, xs []float64, efk, etk []endKind, free *[2][]int32, empty []bool) {
	var sides []sideGroup
	for v := 0; v < g.real; v++ {
		span := min(nodes[v].Span, g.w[v])
		if span <= 0.0 || nodes[v].Kind != KindNode {
			continue
		}
		for side := 0; side < 2; side++ {
			var other, start, list []int
			var kinds []endKind
			if side == 0 {
				other, start, list, kinds = g.ef, g.predStart, g.predE, etk
			} else {
				other, start, list, kinds = g.et, g.succStart, g.succE, efk
			}
			var ids []int
			var room []float64
			sideEnds(g, v, side, span, kinds, &ids, &room)
			if len(ids) == 0 {
				continue
			}
			if len(ids) == 1 {
				room = append(room, 0.0)
			}
			all := make([]int, start[v+1]-start[v])
			copy(all, list[start[v]:start[v+1]])
			slices.SortStableFunc(all, func(a, b int) int {
				if c := cmp.Compare(g.pos[other[a]], g.pos[other[b]]); c != 0 {
					return c
				}
				return cmp.Compare(a, b)
			})
			sides = append(sides, sideGroup{v: v, side: side, span: span, ids: ids, room: room, all: all})
		}
	}

	for pass := 0; pass < 6; pass++ {
		moved := false
		for si := range sides {
			sg := &sides[si]
			v := sg.v
			side := sg.side
			span := sg.span
			kinds := efk
			if side == 0 {
				kinds = etk
			}
			k := 0
			lo := -span / 2.0
			for i := 0; i <= len(sg.all); i++ {
				held := i < len(sg.all) && kinds[sg.all[i]] == endHeld
				if i < len(sg.all) && !held {
					continue
				}
				size := 0
				j := i
				for j > 0 && kinds[sg.all[j-1]] != endHeld {
					size++
					j--
				}
				hi := span / 2.0
				if held {
					var dxVal float64
					if side == 0 {
						dxVal = g.etd[sg.all[i]]
					} else {
						dxVal = g.efd[sg.all[i]]
					}
					hi = dxVal - portPitch
				}
				if size > 0 {
					sum := make([]float64, 0, size)
					count := make([]int, 0, size)
					before := 0.0
					for jj := 0; jj < size; jj++ {
						if jj > 0 {
							before += sg.room[k+jj]
						}
						wVal := wantedEnd(g, nodes, xs, efk, etk, free, empty, sg.ids[k+jj], side, v, span, pass > 0)
						sum = append(sum, wVal-before)
						count = append(count, 1)
						together := jj > 0 && sg.room[k+jj] == 0.0
						for len(sum) > 1 && (together || sum[len(sum)-2]/float64(count[len(count)-2]) > sum[len(sum)-1]/float64(count[len(count)-1])) {
							together = false
							top := sum[len(sum)-1]
							sum = sum[:len(sum)-1]
							pooled := count[len(count)-1]
							count = count[:len(count)-1]
							sum[len(sum)-1] += top
							count[len(count)-1] += pooled
						}
					}
					total := before
					jj := 0
					before = 0.0
					dx := g.efd
					if side == 0 {
						dx = g.etd
					}
					for b := 0; b < len(sum); b++ {
						var level float64
						if hi-total < lo {
							level = (lo + hi - total) / 2.0
						} else {
							level = clampFloat(sum[b]/float64(count[b]), lo, hi-total)
						}
						for c := 0; c < count[b]; c++ {
							if jj > 0 {
								before += sg.room[k+jj]
							}
							if math.Abs(dx[sg.ids[k+jj]]-level-before) > 0.01 {
								moved = true
							}
							dx[sg.ids[k+jj]] = level + before
							jj++
						}
					}
					k += size
				}
				if held {
					var dxVal float64
					if side == 0 {
						dxVal = g.etd[sg.all[i]]
					} else {
						dxVal = g.efd[sg.all[i]]
					}
					lo = dxVal + portPitch
				}
			}
		}
		if !moved {
			break
		}
	}
}

func wantedEnd(
	g *layeredGraph,
	nodes []LNode,
	xs []float64,
	efk, etk []endKind,
	free *[2][]int32,
	empty []bool,
	e, side, v int,
	span float64,
	again bool,
) float64 {
	if free[side][v] < 2 {
		return 0.0
	}
	e = follow(g, empty, e, side)
	var u int
	var point float64
	if side == 0 {
		u = g.ef[e]
		point = xs[u] + g.efd[e]
	} else {
		u = g.et[e]
		point = xs[u] + g.etd[e]
	}
	if again && math.Abs(point-xs[v]) <= span/2.0+inLine {
		return clampFloat(point-xs[v], -span/2.0, span/2.0)
	}
	middle := point
	width := 0.0
	otherEndKind := etk[e]
	if side == 0 {
		otherEndKind = efk[e]
	}
	if u < g.real && nodes[u].Kind == KindNode && otherEndKind != endHeld && free[1-side][u] >= 2 {
		width = max(min(nodes[u].Span, g.w[u]), 0.0)
		if width > 0.0 {
			middle = xs[u]
		}
	}
	lo := max(xs[v]-span/2.0, middle-width/2.0)
	hi := min(xs[v]+span/2.0, middle+width/2.0)
	if lo > hi+inLine {
		lean := max(span/2.0-leanClear, 0.0)
		return clampFloat(point-xs[v], -lean, lean)
	}
	place := (xs[v]*width + middle*span) / (width + span)
	return max(min(place, hi), lo) - xs[v]
}

func snap(g *layeredGraph, xs []float64, empty []bool, opt *LayeredOptions) {
	passed := func(u int) bool {
		return empty != nil && g.kind[u] == KindDummy && empty[g.rank[u]]
	}
	var a, b []int
	var da, db []float64
	for e := 0; e < len(g.ef); e++ {
		if passed(g.ef[e]) {
			continue
		}
		f := follow(g, empty, e, 1)
		a = append(a, g.ef[e])
		b = append(b, g.et[f])
		da = append(da, g.efd[e])
		db = append(db, g.etd[f])
	}
	off := func(k int) float64 {
		return xs[b[k]] + db[k] - xs[a[k]] - da[k]
	}

	block := make([]int, g.n)
	members := make([][]int, g.n)
	for i := 0; i < g.n; i++ {
		block[i] = i
		members[i] = []int{i}
	}
	join := func(x, y int) {
		keep := block[x]
		drop := block[y]
		if keep == drop {
			return
		}
		if len(members[keep]) < len(members[drop]) {
			keep, drop = drop, keep
		}
		moved := members[drop]
		members[drop] = nil
		for _, v := range moved {
			block[v] = keep
			members[keep] = append(members[keep], v)
		}
	}

	var near []int
	for k := 0; k < len(a); k++ {
		d := math.Abs(off(k))
		if d < 0.01 {
			join(a[k], b[k])
		} else if d <= bendSnap {
			near = append(near, k)
		}
	}
	if len(near) == 0 {
		return
	}
	slices.SortStableFunc(near, func(x, y int) int {
		if c := totalCmp(math.Abs(off(x)), math.Abs(off(y))); c != 0 {
			return c
		}
		return cmp.Compare(x, y)
	})

	freeMove := func(id int, shift float64) bool {
		for _, v := range members[id] {
			s := g.layerStart[g.rank[v]]
			end := g.layerStart[g.rank[v]+1]
			i := s + int(g.pos[v])
			if i > s {
				left := g.order[i-1]
				if block[left] != id && xs[v]+shift-xs[left] < halfRoom(g, opt, v)+halfRoom(g, opt, left)-0.01 {
					return false
				}
			}
			if i+1 < end {
				right := g.order[i+1]
				if block[right] != id && xs[right]-xs[v]-shift < halfRoom(g, opt, v)+halfRoom(g, opt, right)-0.01 {
					return false
				}
			}
		}
		return true
	}

	for _, k := range near {
		d := off(k)
		if math.Abs(d) < 0.01 {
			join(a[k], b[k])
			continue
		}
		if math.Abs(d) > bendSnap || block[a[k]] == block[b[k]] {
			continue
		}
		upper := block[a[k]]
		lower := block[b[k]]
		first, second := lower, upper
		if len(members[upper]) <= len(members[lower]) {
			first, second = upper, lower
		}
		for _, id := range [2]int{first, second} {
			shift := -d
			if id == upper {
				shift = d
			}
			if math.Abs(d) > snapDist {
				allDummy := true
				for _, v := range members[id] {
					if g.kind[v] != KindDummy {
						allDummy = false
						break
					}
				}
				if !allDummy {
					continue
				}
			}
			if !freeMove(id, shift) {
				continue
			}
			for _, v := range members[id] {
				xs[v] += shift
			}
			join(a[k], b[k])
			break
		}
	}
}
