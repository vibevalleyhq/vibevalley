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
	maxRank := g.maxRank
	segments := len(g.ef)
	gap := make([]float64, n)
	for i := 0; i < n; i++ {
		gap[i] = halfRoom(g, opt, i)
	}

	key := make([]int32, segments)
	for e := 0; e < segments; e++ {
		key[e] = g.pos[g.et[e]]
	}
	for v := 0; v < n; v++ {
		if g.succStart[v+1]-g.succStart[v] > 1 {
			sortRangeI32(g.succE, g.succStart[v], g.succStart[v+1], key)
		}
	}
	for e := 0; e < segments; e++ {
		key[e] = g.pos[g.ef[e]]
	}
	for v := 0; v < n; v++ {
		if g.predStart[v+1]-g.predStart[v] > 1 {
			sortRangeI32(g.predE, g.predStart[v], g.predStart[v+1], key)
		}
	}

	conflict := make([]bool, segments)
	for r := 1; r <= maxRank; r++ {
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
					w := g.order[j]
					wDummy := g.kind[w].isDummy()
					for _, e := range g.predE[g.predStart[w]:g.predStart[w+1]] {
						up := g.pos[g.ef[e]]
						if (up < k0 || k1 < up) && !(wDummy && g.kind[g.ef[e]].isDummy()) {
							conflict[e] = true
						}
					}
				}
				scan = i + 1
				k0 = k1
			}
		}
	}

	results := make([][]float64, 0, 4)
	root := make([]int, n)
	align := make([]int, n)
	shift := make([]float64, n)
	eFrom := make([]int, n)
	eTo := make([]int, n)
	eW := make([]float64, n)
	indeg := make([]int, n)
	outStart := make([]int, n+1)
	outE := make([]int, n)
	fill := make([]int, n)
	topo := make([]int, n)
	x := make([]float64, n)

	for variant := 0; variant < 4; variant++ {
		up := variant < 2
		right := (variant & 1) == 1
		var startAdj, listAdj, otherAdj []int
		var ownDX, otherDX []float64
		if up {
			startAdj, listAdj, otherAdj, ownDX, otherDX = g.predStart, g.predE, g.ef, g.etd, g.efd
		} else {
			startAdj, listAdj, otherAdj, ownDX, otherDX = g.succStart, g.succE, g.et, g.efd, g.etd
		}
		for i := 0; i < n; i++ {
			root[i] = i
			align[i] = i
			shift[i] = 0.0
			indeg[i] = 0
			outStart[i+1] = 0
			x[i] = 0.0
		}
		outStart[0] = 0

		for step := 0; step <= maxRank; step++ {
			r := maxRank - step
			if up {
				r = step
			}
			s := g.layerStart[r]
			end := g.layerStart[r+1]
			var adjacentLast int32
			if up {
				if r > 0 {
					adjacentLast = int32(g.layerStart[r]-g.layerStart[r-1]) - 1
				}
			} else if r < maxRank {
				adjacentLast = int32(g.layerStart[r+2]-g.layerStart[r+1]) - 1
			}
			prevIdx := int32(-1)
			layerLen := end - s
			for offset := 0; offset < layerLen; offset++ {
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
				for pass := 0; pass < 2; pass++ {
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
					if align[v] == v && prevIdx < idx && !conflict[e] {
						align[w] = v
						root[v] = root[w]
						align[v] = root[w]
						shift[v] = shift[w] + otherDX[e] - ownDX[e]
						prevIdx = idx
					}
				}
			}
		}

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
				eFrom[blockEdges] = root[a]
				eTo[blockEdges] = root[b]
				if right {
					eW[blockEdges] = sep - shift[a] + shift[b]
				} else {
					eW[blockEdges] = sep + shift[a] - shift[b]
				}
				indeg[root[b]]++
				outStart[root[a]+1]++
				blockEdges++
			}
		}
		for i := 0; i < n; i++ {
			outStart[i+1] += outStart[i]
		}
		copy(fill, outStart[:n])
		for e := 0; e < blockEdges; e++ {
			u := eFrom[e]
			outE[fill[u]] = e
			fill[u]++
		}

		count := 0
		for i := 0; i < n; i++ {
			if root[i] == i && indeg[i] == 0 {
				topo[count] = i
				count++
			}
		}
		q := 0
		for q < count {
			v := topo[q]
			q++
			for _, e := range outE[outStart[v]:outStart[v+1]] {
				w := eTo[e]
				if x[v]+eW[e] > x[w] {
					x[w] = x[v] + eW[e]
				}
				indeg[w]--
				if indeg[w] == 0 {
					topo[count] = w
					count++
				}
			}
		}
		for qi := count - 1; qi >= 0; qi-- {
			v := topo[qi]
			minX := math.Inf(1)
			for _, e := range outE[outStart[v]:outStart[v+1]] {
				cand := x[eTo[e]] - eW[e]
				if cand < minX {
					minX = cand
				}
			}
			if !math.IsInf(minX, 0) && !math.IsNaN(minX) && minX > x[v] {
				x[v] = minX
			}
		}
		xs := make([]float64, n)
		for i := 0; i < n; i++ {
			base := x[root[i]]
			if right {
				base = -base
			}
			xs[i] = base + shift[i]
		}
		results = append(results, xs)
	}

	narrowest := 0
	bestWidth := math.Inf(1)
	var mins, maxs [4]float64
	for k := 0; k < 4; k++ {
		lo := math.Inf(1)
		hi := math.Inf(-1)
		for i := 0; i < n; i++ {
			val := results[k][i]
			half := g.w[i] / 2.0
			if val-half < lo {
				lo = val - half
			}
			if val+half > hi {
				hi = val + half
			}
		}
		mins[k] = lo
		maxs[k] = hi
		if hi-lo < bestWidth {
			bestWidth = hi - lo
			narrowest = k
		}
	}
	for k := 0; k < 4; k++ {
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
	for i := 0; i < n; i++ {
		a := results[0][i]
		b := results[1][i]
		c := results[2][i]
		d := results[3][i]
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
