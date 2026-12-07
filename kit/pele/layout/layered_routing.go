package layout

import (
	"cmp"
	"math"
	"slices"
)

const (
	levelLead    = 12.0
	levelClear   = 8.0
	levelTouch   = 4.0
	crossedSlope = 0.5
	maxWeighed   = 400
	curveSamples = 16
)

// Ease returns the share of along-flow travel reached by plain S-curve handles.
func Ease(across, along float64) float64 {
	denom := math.Abs(across)
	if denom == 0.0 {
		denom = 1.0
	}
	return clampFloat((4.0*math.Abs(along))/denom, 0.25, 0.5)
}

func assignTracks(pcs *pieces, trackCount []int32, curved bool, room []float64, tall []float64) {
	total := len(pcs.from)
	byRankMap := make(map[int][]int)
	var byRankOrder []int
	for k := 0; k < total; k++ {
		pcs.track = append(pcs.track, -1)
		pcs.levels = append(pcs.levels, 0)
		if math.Abs(pcs.from[k]-pcs.to[k]) < inLine {
			continue
		}
		rk := pcs.rank[k]
		if _, exists := byRankMap[rk]; !exists {
			byRankOrder = append(byRankOrder, rk)
		}
		byRankMap[rk] = append(byRankMap[rk], k)
	}
	if len(byRankOrder) == 0 {
		return
	}

	lo := make([]float64, total)
	hi := make([]float64, total)
	for k := 0; k < total; k++ {
		lo[k] = min(pcs.from[k], pcs.to[k])
		hi[k] = max(pcs.from[k], pcs.to[k])
	}
	from := pcs.from
	to := pcs.to
	wide := pcs.wide

	within := func(x float64, k int) int32 {
		if x >= lo[k]-inLine && x <= hi[k]+inLine {
			return 1
		}
		return 0
	}
	mates := func(a, b int) bool {
		return math.Abs(from[a]-from[b]) < inLine || math.Abs(to[a]-to[b]) < inLine
	}
	overlap := func(a, b int) bool {
		return lo[a] < hi[b]-inLine && lo[b] < hi[a]-inLine
	}
	clash := func(a, b int) bool {
		return overlap(a, b) && !mates(a, b)
	}
	meet := func(a, b int) bool {
		return overlap(a, b) || within(to[a], b)+within(from[b], a)+within(to[b], a)+within(from[a], b) > 0
	}
	crossings := func(a, b int) int32 {
		return within(to[a], b) + within(from[b], a)
	}

	nearPairs := func(list []int) [][2]int {
		byLo := make([]int, len(list))
		for i := range byLo {
			byLo[i] = i
		}
		slices.SortStableFunc(byLo, func(a, b int) int {
			return totalCmp(lo[list[a]], lo[list[b]])
		})
		var pairs [][2]int
		for x := 0; x < len(byLo); x++ {
			i := byLo[x]
			reach := hi[list[i]] + 4.0*inLine
			y := x + 1
			for y < len(byLo) && lo[list[byLo[y]]] <= reach {
				j := byLo[y]
				pairs = append(pairs, [2]int{min(i, j), max(i, j)})
				y++
			}
		}
		return pairs
	}

	lay := func(list []int, track, levels []int32) int32 {
		slices.SortStableFunc(list, func(a, b int) int {
			if c := totalCmp(hi[b]-lo[b], hi[a]-lo[a]); c != 0 {
				return c
			}
			if c := totalCmp(lo[a], lo[b]); c != 0 {
				return c
			}
			return cmp.Compare(a, b)
		})
		count := len(list)
		group := make([]int, count)
		for i := range group {
			group[i] = i
		}
		find := func(i int) int {
			for group[i] != i {
				group[i] = group[group[i]]
				i = group[i]
			}
			return i
		}
		weighed := count <= maxWeighed
		var pairs [][2]int
		var clashes [][]int
		if weighed {
			pairs = nearPairs(list)
			clashes = make([][]int, count)
		}
		for _, pr := range pairs {
			i, j := pr[0], pr[1]
			if !clash(list[i], list[j]) {
				continue
			}
			clashes[i] = append(clashes[i], j)
			clashes[j] = append(clashes[j], i)
		}
		var above [][]int
		sequence := make([]int, count)
		for i := range sequence {
			sequence[i] = i
		}
		if weighed {
			waiting := make([]int32, count)
			after := make([][]int, count)
			above = make([][]int, count)
			for _, pr := range pairs {
				i, j := pr[0], pr[1]
				a := list[i]
				b := list[j]
				if !meet(a, b) {
					continue
				}
				ri := find(i)
				rj := find(j)
				group[ri] = rj
				ab := crossings(a, b)
				ba := crossings(b, a)
				if ab == ba {
					continue
				}
				first, second := j, i
				if ab < ba {
					first, second = i, j
				}
				above[second] = append(above[second], first)
				after[first] = append(after[first], second)
				waiting[second]++
			}
			placed := make([]bool, count)
			sequence = sequence[:0]
			for step := 0; step < count; step++ {
				pick := -1
				for i := 0; i < count; i++ {
					if placed[i] {
						continue
					}
					if pick < 0 || waiting[i] < waiting[pick] {
						pick = i
					}
					if waiting[i] == 0 {
						break
					}
				}
				placed[pick] = true
				sequence = append(sequence, pick)
				for _, j := range after[pick] {
					waiting[j]--
				}
			}
		}
		taken := make(map[int32]struct{})
		var onTrack [][]int
		rows := int32(0)
		for _, at := range sequence {
			k := list[at]
			t := int32(0)
			if at < len(above) {
				for _, i := range above[at] {
					if track[list[i]] >= t {
						t = track[list[i]] + 1
					}
				}
			}
			if weighed {
				clear(taken)
				for _, i := range clashes[at] {
					taken[track[list[i]]] = struct{}{}
				}
				for {
					if _, exists := taken[t]; !exists {
						break
					}
					t++
				}
			} else {
				for int(t) < len(onTrack) {
					conflict := false
					for _, other := range onTrack[t] {
						if clash(k, other) {
							conflict = true
							break
						}
					}
					if !conflict {
						break
					}
					t++
				}
				tu := int(t)
				for len(onTrack) <= tu {
					onTrack = append(onTrack, nil)
				}
				onTrack[tu] = append(onTrack[tu], k)
			}
			track[k] = t
			if t >= rows {
				rows = t + 1
			}
		}
		first := make([]int32, count)
		last := make([]int32, count)
		for i := 0; i < count; i++ {
			first[i] = rows
			last[i] = -1
		}
		for i := 0; i < count; i++ {
			root := find(i)
			if track[list[i]] < first[root] {
				first[root] = track[list[i]]
			}
			if track[list[i]] > last[root] {
				last[root] = track[list[i]]
			}
		}
		for i := 0; i < count; i++ {
			root := find(i)
			levels[list[i]] = last[root] - first[root] + 1
			if curved {
				track[list[i]] -= first[root]
			}
		}
		return rows
	}

	sample := func(k int, h float64, out *[2*curveSamples + 2]float64) {
		c := Ease(to[k]-from[k], h)
		for i := 0; i <= curveSamples; i++ {
			t := float64(i) / float64(curveSamples)
			u := 1.0 - t
			out[2*i] = from[k] + (to[k]-from[k])*t*t*(3.0-2.0*t)
			out[2*i+1] = h * (3.0*c*t*u*u + 3.0*(1.0-c)*t*t*u + t*t*t)
		}
	}
	reaches := func(points, line *[2*curveSamples + 2]float64, limit float64) bool {
		bound := limit * limit * (1.0 + 1e-9)
		for i := 0; i <= curveSamples; i++ {
			px := points[2*i]
			py := points[2*i+1]
			for j := 0; j < curveSamples; j++ {
				dx := line[2*j+2] - line[2*j]
				dy := line[2*j+3] - line[2*j+1]
				denom := dx*dx + dy*dy
				if denom == 0.0 {
					denom = 1.0
				}
				t := clampFloat(((px-line[2*j])*dx+(py-line[2*j+1])*dy)/denom, 0.0, 1.0)
				ex := px - line[2*j] - t*dx
				ey := py - line[2*j+1] - t*dy
				if ex*ex+ey*ey < bound && math.Hypot(ex, ey) < limit {
					return true
				}
			}
		}
		return false
	}
	var lineA, lineB [2*curveSamples + 2]float64

	for _, r := range byRankOrder {
		all := byRankMap[r]
		if !curved {
			trackCount[r] = lay(all, pcs.track, pcs.levels)
			continue
		}
		if len(all) > maxWeighed {
			continue
		}
		var far []int
		for _, k := range all {
			if wide[k] == 1 {
				far = append(far, k)
			}
		}
		lay(far, pcs.track, pcs.levels)
		level := make(map[int]struct{})
		for _, k := range far {
			if pcs.levels[k] > 1 {
				level[k] = struct{}{}
			}
		}
		pairs := nearPairs(all)
		for _, pr := range pairs {
			a := all[pr[0]]
			b := all[pr[1]]
			_, aIn := level[a]
			_, bIn := level[b]
			if (aIn && bIn) || !clash(a, b) || (from[a] < to[a]) != (from[b] < to[b]) {
				continue
			}
			limit := levelTouch
			if wide[a] == 1 || wide[b] == 1 {
				limit = levelClear
			}
			h := max(room[r]/2.0, room[r]-2.0*levelLead)
			sample(a, h, &lineA)
			sample(b, h, &lineB)
			if reaches(&lineA, &lineB, limit) || reaches(&lineB, &lineA, limit) {
				level[a] = struct{}{}
				level[b] = struct{}{}
			}
		}
		for _, k := range far {
			pcs.track[k] = -1
			pcs.levels[k] = 0
		}
		if len(level) == 0 {
			continue
		}
		crossing := 0
		alongside := 0
		beside := make(map[int]struct{})
		for _, pr := range pairs {
			a := all[pr[0]]
			b := all[pr[1]]
			_, aIn := level[a]
			_, bIn := level[b]
			if aIn && bIn {
				if !overlap(a, b) {
					continue
				}
				if (from[a] < to[a]) != (from[b] < to[b]) {
					crossing++
				} else if !mates(a, b) {
					alongside++
				}
			} else if (aIn || bIn) && meet(a, b) {
				beside[a] = struct{}{}
				beside[b] = struct{}{}
			}
		}
		if crossing > alongside {
			for _, k := range all {
				need := (hi[k] - lo[k]) * crossedSlope
				if need > tall[r] {
					tall[r] = need
				}
			}
			continue
		}
		var members []int
		for _, k := range all {
			_, inLevel := level[k]
			_, inBeside := beside[k]
			if inLevel || (wide[k] != 1 && inBeside) {
				members = append(members, k)
			}
		}
		lay(members, pcs.track, pcs.levels)
		most := int32(0)
		for _, k := range members {
			if pcs.levels[k] > most {
				most = pcs.levels[k]
			}
		}
		trackCount[r] = most
	}
}

func straighten(g *layeredGraph, xs []float64, empty []bool, firstDummy []int32, span []int, sep float64, onLine []bool) {
	want := make([]float64, len(xs))
	from := make([]float64, len(xs))
	to := make([]float64, len(xs))
	for ei := 0; ei < len(firstDummy); ei++ {
		d0Signed := firstDummy[ei]
		if d0Signed < 0 {
			continue
		}
		d0 := int(d0Signed)
		end := d0 + span[ei] - 1
		base := g.rank[d0]
		d := d0
		for d < end {
			if !empty[base+d-d0] {
				d++
				continue
			}
			last := d
			for last+1 < end && empty[base+last+1-d0] {
				last++
			}
			above := g.predE[g.predStart[d]]
			below := g.succE[g.succStart[last]]
			x0 := xs[g.ef[above]] + g.efd[above]
			x1 := xs[g.et[below]] + g.etd[below]
			steps := float64(last - d + 2)
			for k := d; k <= last; k++ {
				want[k] = x0 + ((x1-x0)*float64(k-d+1))/steps
				from[k] = x0
				to[k] = x1
			}
			d = last + 1
		}
	}

	var twins []int
	for r := 1; r < g.maxRank; r++ {
		if !empty[r] {
			continue
		}
		s := g.layerStart[r]
		end := g.layerStart[r+1]
		row := make([]int, end-s)
		copy(row, g.order[s:end])
		slices.SortStableFunc(row, func(a, b int) int {
			if c := totalCmp(from[a], from[b]); c != 0 {
				return c
			}
			if c := totalCmp(to[a], to[b]); c != 0 {
				return c
			}
			return cmp.Compare(a, b)
		})
		i := 0
		for i < len(row) {
			twins = twins[:0]
			j := i
			for j < len(row) && math.Abs(from[row[j]]-from[row[i]]) < twin && math.Abs(to[row[j]]-to[row[i]]) < twin {
				twins = append(twins, row[j])
				j++
			}
			slices.SortStableFunc(twins, func(a, b int) int {
				return cmp.Compare(g.pos[a], g.pos[b])
			})
			tLen := len(twins)
			for k, d := range twins {
				xs[d] = want[d] + (float64(k)-float64(tLen-1)/2.0)*sep
				if tLen == 1 || sep == 0.0 {
					onLine[d] = true
				}
			}
			i = j
		}
	}
}

func pastLabels(g *layeredGraph, xs []float64, firstDummy []int32, span []int, clearDist float64, onLine []bool) {
	labelled := make([]bool, g.maxRank+1)
	anyLabelled := false
	for r := 1; r < g.maxRank; r++ {
		labels := false
		others := false
		for i := g.layerStart[r]; i < g.layerStart[r+1]; i++ {
			switch g.kind[g.order[i]] {
			case KindLabel:
				labels = true
			case KindDummy:
			case KindNode, KindStartPort, KindEndPort:
				others = true
			}
		}
		if labels && !others {
			labelled[r] = true
			anyLabelled = true
		}
	}
	if !anyLabelled {
		return
	}
	for ei := 0; ei < len(firstDummy); ei++ {
		d0Signed := firstDummy[ei]
		if d0Signed < 0 {
			continue
		}
		d0 := int(d0Signed)
		end := d0 + span[ei] - 1
		for d := d0; d < end; d++ {
			if g.kind[d] != KindDummy || !labelled[g.rank[d]] {
				continue
			}
			first := d
			last := d
			for first > d0 && onLine[first-1] {
				first--
			}
			for last+1 < end && onLine[last+1] {
				last++
			}
			above := g.predE[g.predStart[first]]
			below := g.succE[g.succStart[last]]
			from := xs[g.ef[above]] + g.efd[above]
			to := xs[g.et[below]] + g.etd[below]
			lo := min(from, to) - clearDist
			hi := max(from, to) + clearDist
			free := true
			r := g.rank[d]
			for i := g.layerStart[r]; i < g.layerStart[r+1]; i++ {
				label := g.order[i]
				if g.kind[label] == KindLabel && xs[label]+g.w[label]/2.0 > lo && xs[label]-g.w[label]/2.0 < hi {
					free = false
					break
				}
			}
			if !free {
				continue
			}
			onLine[d] = true
			steps := float64(last - first + 2)
			for k := first; k <= last; k++ {
				xs[k] = from + ((to-from)*float64(k-first+1))/steps
			}
		}
	}
}
