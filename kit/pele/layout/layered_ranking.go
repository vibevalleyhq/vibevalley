package layout

// Orient reverses the edges that close a cycle, found by depth-first search in declaration order.
func Orient(nodes []LNode, edges []LEdge) {
	n := len(nodes)
	start := make([]int, n+1)
	for i := range edges {
		e := &edges[i]
		e.Reversed = nodes[e.Head].Kind == KindStartPort || nodes[e.Tail].Kind == KindEndPort
		if !e.Reversed {
			start[e.Tail+1]++
		}
	}
	for i := 0; i < n; i++ {
		start[i+1] += start[i]
	}
	out := make([]int, start[n])
	fill := make([]int, n)
	copy(fill, start[:n])
	for i := range edges {
		if !edges[i].Reversed {
			t := edges[i].Tail
			out[fill[t]] = i
			fill[t]++
		}
	}

	state := make([]uint8, n)
	cursor := make([]int, n)
	copy(cursor, start[:n])
	stack := make([]int, 0)
	for root := 0; root < n; root++ {
		if state[root] != 0 {
			continue
		}
		stack = append(stack, root)
		state[root] = 1
		for len(stack) > 0 {
			v := stack[len(stack)-1]
			if cursor[v] < start[v+1] {
				ei := out[cursor[v]]
				cursor[v]++
				w := edges[ei].Head
				if state[w] == 1 {
					edges[ei].Reversed = true
				} else if state[w] == 0 {
					state[w] = 1
					stack = append(stack, w)
				}
			} else {
				state[v] = 2
				stack = stack[:len(stack)-1]
			}
		}
	}
}

// Rank assigns non-negative integer ranks to nodes respecting edge minimum lengths and port constraints.
func Rank(nodes []LNode, edges []LEdge, step int32) {
	n := len(nodes)
	m := len(edges)
	from := make([]int, m)
	to := make([]int, m)
	length := make([]int32, m)
	outStart := make([]int, n+1)
	inStart := make([]int, n+1)
	for i := range edges {
		e := &edges[i]
		a, b := e.Tail, e.Head
		if e.Reversed {
			a, b = e.Head, e.Tail
		}
		from[i] = a
		to[i] = b
		ml := e.MinLen
		if ml < 1 {
			ml = 1
		}
		length[i] = ml * step
		outStart[a+1]++
		inStart[b+1]++
	}
	for i := 0; i < n; i++ {
		outStart[i+1] += outStart[i]
		inStart[i+1] += inStart[i]
	}
	outE := make([]int, m)
	inE := make([]int, m)
	of := make([]int, n)
	inf := make([]int, n)
	copy(of, outStart[:n])
	copy(inf, inStart[:n])
	for i := 0; i < m; i++ {
		outE[of[from[i]]] = i
		of[from[i]]++
		inE[inf[to[i]]] = i
		inf[to[i]]++
	}

	r := make([]int32, n)
	for i := range nodes {
		if nodes[i].Kind == KindStartPort {
			r[i] = -step
		}
	}
	indeg := make([]int, n)
	for i := 0; i < n; i++ {
		indeg[i] = inStart[i+1] - inStart[i]
	}
	topo := make([]int, n)
	count := 0
	for i, deg := range indeg {
		if deg == 0 {
			topo[count] = i
			count++
		}
	}
	q := 0
	for q < count {
		v := topo[q]
		q++
		for _, ei := range outE[outStart[v]:outStart[v+1]] {
			w := to[ei]
			if r[v]+length[ei] > r[w] {
				r[w] = r[v] + length[ei]
			}
			indeg[w]--
			if indeg[w] == 0 {
				topo[count] = w
				count++
			}
		}
	}

	// Tighten loosely attached nodes toward the side with more incident edges.
	for pass := 0; pass < 8; pass++ {
		changed := false
		for qi := count - 1; qi >= 0; qi-- {
			v := topo[qi]
			ins := inStart[v+1] - inStart[v]
			outs := outStart[v+1] - outStart[v]
			if ins == 0 && outs == 0 {
				continue
			}
			var lo, hi int32
			hasLo, hasHi := false, false
			for _, ei := range inE[inStart[v]:inStart[v+1]] {
				cand := r[from[ei]] + length[ei]
				if !hasLo || cand > lo {
					lo = cand
					hasLo = true
				}
			}
			for _, ei := range outE[outStart[v]:outStart[v+1]] {
				cand := r[to[ei]] - length[ei]
				if !hasHi || cand < hi {
					hi = cand
					hasHi = true
				}
			}
			next := r[v]
			if outs > ins && hasHi {
				next = hi
			} else if ins > outs && hasLo {
				next = lo
			}
			if next != r[v] {
				r[v] = next
				changed = true
			}
		}
		if !changed {
			break
		}
	}

	var minR, maxR int32
	hasMinMax := false
	startPorts := false
	for i := range nodes {
		switch nodes[i].Kind {
		case KindStartPort:
			startPorts = true
		case KindEndPort:
		case KindNode, KindDummy, KindLabel:
			if !hasMinMax {
				minR = r[i]
				maxR = r[i]
				hasMinMax = true
			} else {
				if r[i] < minR {
					minR = r[i]
				}
				if r[i] > maxR {
					maxR = r[i]
				}
			}
		}
	}
	minVal := int32(0)
	maxVal := int32(0)
	if hasMinMax {
		minVal = minR
		maxVal = maxR
	}
	for i := range nodes {
		switch nodes[i].Kind {
		case KindStartPort:
			r[i] = minVal - step
		case KindEndPort:
			r[i] = maxVal + step
		case KindNode, KindDummy, KindLabel:
		}
	}
	if startPorts {
		minVal -= step
	}
	for i := range nodes {
		nodes[i].Rank = int(r[i] - minVal)
	}
}
