package layout

import (
	"cmp"
	"math"
	"slices"
)

const (
	maxPorts        = 40_000
	maxOrderedPorts = 400
	maxOrderedEdges = 500
	flatSlack       = 1.5
	flatSpare       = 4.0
)

// CompoundLayout lays out a compound (nested group) graph in the given root direction.
func CompoundLayout(nodes []CNode, edges []CEdge, rootDir Dir, opt LayeredOptions) CompoundResult {
	n := len(nodes)
	var order []level
	levelIdx := make(map[int32]int)

	children := make([][]int, n)
	var rootItems []int
	for i := 0; i < n; i++ {
		p := nodes[i].Parent
		if p >= 0 && int(p) < n && int(p) != i && nodes[p].IsGroup {
			children[p] = append(children[p], i)
		} else {
			nodes[i].Parent = -1
			rootItems = append(rootItems, i)
		}
	}

	root := newLevel(-1, rootDir)
	root.items = rootItems
	levelIdx[-1] = 0
	order = append(order, root)

	depth := make([]int, n)
	placed := make([]bool, n)
	descend := func(from int) {
		q := from
		for q < len(order) {
			levelID := order[q].id
			levelDir := order[q].dir
			items := make([]int, len(order[q].items))
			copy(items, order[q].items)
			for _, item := range items {
				placed[item] = true
				if levelID < 0 {
					depth[item] = 0
				} else {
					depth[item] = depth[levelID] + 1
				}
				if nodes[item].IsGroup {
					childDir := levelDir
					if nodes[item].Dir != nil {
						childDir = *nodes[item].Dir
					}
					child := newLevel(int32(item), childDir)
					child.items = append([]int(nil), children[item]...)
					idx := len(order)
					levelIdx[int32(item)] = idx
					order = append(order, child)
				}
			}
			q++
		}
	}
	descend(0)

	// Groups that contain each other are unreachable from the root; lift them out.
	for i := 0; i < n; i++ {
		if placed[i] {
			continue
		}
		former := int(nodes[i].Parent)
		filtered := children[former][:0]
		for _, c := range children[former] {
			if c != i {
				filtered = append(filtered, c)
			}
		}
		children[former] = filtered
		nodes[i].Parent = -1
		order[0].items = append(order[0].items, i)
		placed[i] = true
		depth[i] = 0
		if nodes[i].IsGroup {
			from := len(order)
			childDir := rootDir
			if nodes[i].Dir != nil {
				childDir = *nodes[i].Dir
			}
			child := newLevel(int32(i), childDir)
			child.items = append([]int(nil), children[i]...)
			levelIdx[int32(i)] = from
			order = append(order, child)
			descend(from)
		}
	}

	for q := len(order) - 1; q >= 1; q-- {
		seq := math.MaxInt
		for _, item := range order[q].items {
			if nodes[item].Seq < seq {
				seq = nodes[item].Seq
			}
		}
		if seq != math.MaxInt {
			nodes[order[q].id].Seq = seq
		}
	}
	for q := range order {
		slices.SortStableFunc(order[q].items, func(a, b int) int {
			if c := cmp.Compare(nodes[a].Seq, nodes[b].Seq); c != 0 {
				return c
			}
			return cmp.Compare(a, b)
		})
	}

	ports := 0
	for i := range edges {
		e := &edges[i]
		a := e.Src
		b := e.Dst
		crossed := 0
		for depth[a] > depth[b] {
			a = int(nodes[a].Parent)
			crossed++
		}
		for depth[b] > depth[a] {
			b = int(nodes[b].Parent)
			crossed++
		}
		for a != b && nodes[a].Parent != nodes[b].Parent {
			a = int(nodes[a].Parent)
			b = int(nodes[b].Parent)
			crossed += 2
		}
		if a == b {
			continue
		}
		if ports+crossed > maxPorts {
			e.Src = a
			e.Dst = b
		} else {
			ports += crossed
		}
	}

	var loops []int
	var stray []int
	for ei := range edges {
		e := &edges[ei]
		e.Route = e.Route[:0]
		if e.Src == e.Dst {
			loops = append(loops, ei)
			continue
		}
		a := e.Src
		b := e.Dst
		var aPath []int
		var bPath []int
		for depth[a] > depth[b] {
			aPath = append(aPath, a)
			a = int(nodes[a].Parent)
		}
		for depth[b] > depth[a] {
			bPath = append(bPath, b)
			b = int(nodes[b].Parent)
		}
		if a == b {
			stray = append(stray, ei)
			continue
		}
		for nodes[a].Parent != nodes[b].Parent {
			aPath = append(aPath, a)
			bPath = append(bPath, b)
			a = int(nodes[a].Parent)
			b = int(nodes[b].Parent)
		}
		sharedIdx := levelIdx[nodes[a].Parent]
		order[sharedIdx].edges = append(order[sharedIdx].edges, levelEdge{e: ei, a: a, b: b})
		paths := [2]struct {
			path []int
			out  bool
		}{
			{aPath, true},
			{bPath, false},
		}
		for _, item := range paths {
			for _, inner := range item.path {
				lvIdx := levelIdx[nodes[inner].Parent]
				lv := &order[lvIdx]
				portIdx := len(lv.ports)
				lv.ports = append(lv.ports, portEdge{
					e:     ei,
					inner: inner,
					out:   item.out,
					side:  sideTop,
					hint:  math.NaN(),
				})
				pKey := ei * 2
				if !item.out {
					pKey++
				}
				lv.portOf[pKey] = portIdx
			}
		}
	}

	ordered := ports > 1 && ports <= maxOrderedPorts && len(edges) <= maxOrderedEdges
	key := make([]float64, n)
	for i := range key {
		key[i] = math.NaN()
	}
	flatCrossings := 0
	var fg *flatGuide
	flat := len(order) > 1 && ordered
	for i := range order {
		if order[i].dir != rootDir {
			flat = false
		}
	}
	if flat {
		vertical := rootDir.IsVertical()
		leaf := make([]int32, n)
		group := make([]int32, n)
		for i := 0; i < n; i++ {
			leaf[i] = -1
			group[i] = -1
		}
		var lnodes []LNode
		var of []int32
		var parent []int32
		for i := 0; i < n; i++ {
			if !nodes[i].IsGroup {
				continue
			}
			group[i] = int32(len(parent))
			parent = append(parent, -1)
		}
		for i := 0; i < n; i++ {
			p := nodes[i].Parent
			if nodes[i].IsGroup {
				if p >= 0 {
					parent[group[i]] = group[p]
				} else {
					parent[group[i]] = -1
				}
			} else {
				leaf[i] = int32(len(lnodes))
				w, h := nodes[i].H, nodes[i].W
				if vertical {
					w, h = nodes[i].W, nodes[i].H
				}
				lnodes = append(lnodes, NewLNode(w, h, KindNode))
				if p >= 0 {
					of = append(of, group[p])
				} else {
					of = append(of, -1)
				}
			}
		}
		var ledges []LEdge
		ledgeOf := make([]int32, len(edges))
		for i := range ledgeOf {
			ledgeOf[i] = -1
		}
		for ei := range edges {
			e := &edges[ei]
			if e.Src == e.Dst || leaf[e.Src] < 0 || leaf[e.Dst] < 0 {
				continue
			}
			ledgeOf[ei] = int32(len(ledges))
			lw, lh := e.LabelH, e.LabelW
			if vertical {
				lw, lh = e.LabelW, e.LabelH
			}
			ledges = append(ledges, NewLEdge(int(leaf[e.Src]), int(leaf[e.Dst]), e.MinLen, lw, lh))
		}
		flatOpt := opt
		flatOpt.Groups = &Groups{Of: of, Parent: parent}
		flatOpt.OrderOnly = true
		flatLayout := Layered(lnodes, ledges, flatOpt)
		fc, fd := 0, 0
		if flatLayout.Crossings != nil {
			fc = *flatLayout.Crossings
		}
		if flatLayout.Declared != nil {
			fd = *flatLayout.Declared
		}
		flatCrossings = min(fc, fd)
		sum := make([]float64, n)
		count := make([]int, n)
		last := make([]int32, n)
		for i := range last {
			last[i] = -1
		}
		for i := 0; i < n; i++ {
			if leaf[i] < 0 {
				continue
			}
			li := int(leaf[i])
			key[i] = lnodes[li].X
			p := nodes[i].Parent
			for p >= 0 {
				sum[p] += key[i]
				count[p]++
				if int32(lnodes[li].Rank) > last[p] {
					last[p] = int32(lnodes[li].Rank)
				}
				p = nodes[p].Parent
			}
		}
		for i := 0; i < n; i++ {
			if count[i] > 0 {
				key[i] = sum[i] / float64(count[i])
			}
		}
		fg = &flatGuide{ledgeOf: ledgeOf, ledges: ledges, last: last}
	}

	laid := make(map[int32][]cachedLayout)
	local := make([]int, n)
	var total CompoundResult

	style := StyleOf(opt)
	keyed := flat
	placeCompound(order, levelIdx, nodes, edges, local, opt, ordered, keyed, key, fg, laid, &total)

	hasCrossings := false
	crossings := 0
	if flat {
		c := RouteCrossings(nodes, edges, style)
		hasCrossings = true
		crossings = c
		if float64(c) > float64(flatCrossings)*flatSlack+flatSpare {
			first := takeSnapshot(nodes, edges, order, total)
			keyed = false
			placeCompound(order, levelIdx, nodes, edges, local, opt, ordered, keyed, key, fg, laid, &total)
			own := RouteCrossings(nodes, edges, style)
			if own >= c {
				keyed = true
				total = restoreSnapshot(first, nodes, edges, order)
			} else {
				crossings = own
			}
		}
	}

	if keyed == flat && ordered {
		again := false
		for qi := range order {
			lv := &order[qi]
			if lv.id < 0 {
				continue
			}
			boxNode := &nodes[lv.id]
			vertical := lv.dir.IsVertical()
			end := startSide(lv.dir).opposite()
			var seen [][2]float64
			for pi := range lv.ports {
				port := &lv.ports[pi]
				if port.side != end {
					continue
				}
				route := edges[port.e].Route
				bx := lv.x + port.px
				by := lv.y + port.py
				atIdx := -1
				for k := 0; k+1 < len(route) && (atIdx < 0 || port.out); k += 3 {
					if math.Abs(route[k]-bx) < 0.01 && math.Abs(route[k+1]-by) < 0.01 {
						atIdx = k
					}
				}
				if atIdx < 0 {
					continue
				}
				a := 1
				if vertical {
					a = 0
				}
				stepDelta := -3
				if port.out {
					stepDelta = 3
				}
				next := atIdx + stepDelta
				for next >= 0 && next < len(route) && math.Abs(route[next+a]-route[atIdx+a]) < inLine {
					next += stepDelta
				}
				if next < 0 || next >= len(route) {
					continue
				}
				base := boxNode.Y - boxNode.H/2.0
				if vertical {
					base = boxNode.X - boxNode.W/2.0
				}
				port.hint = route[next+a] - base
				posCoord := port.py
				if vertical {
					posCoord = port.px
				}
				seen = append(seen, [2]float64{posCoord, port.hint})
			}
			slices.SortStableFunc(seen, func(p, q [2]float64) int {
				return totalCmp(p[0], q[0])
			})
			for i := 1; i < len(seen); i++ {
				if seen[i-1][1] > seen[i][1] {
					again = true
				}
			}
		}
		if again {
			before := crossings
			if !hasCrossings {
				before = RouteCrossings(nodes, edges, style)
			}
			if before > 0 {
				first := takeSnapshot(nodes, edges, order, total)
				placeCompound(order, levelIdx, nodes, edges, local, opt, ordered, keyed, key, fg, laid, &total)
				if RouteCrossings(nodes, edges, style) >= before {
					total = restoreSnapshot(first, nodes, edges, order)
				}
			}
		}
	}

	for _, ei := range stray {
		e := &edges[ei]
		ax, ay := nodes[e.Src].X, nodes[e.Src].Y
		bx, by := nodes[e.Dst].X, nodes[e.Dst].Y
		e.Route = []float64{ax, ay, 0.0, bx, by, 0.0}
		e.LabelX = (ax + bx) / 2.0
		e.LabelY = (ay + by) / 2.0
	}
	for _, ei := range loops {
		e := &edges[ei]
		node := &nodes[e.Src]
		e.LabelX = node.X + node.W/2.0 + 28.0 + e.LabelW/2.0
		e.LabelY = node.Y
	}

	return total
}
