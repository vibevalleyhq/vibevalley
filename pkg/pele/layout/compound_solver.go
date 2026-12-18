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

type compoundSolver struct {
	nodes         []CNode
	edges         []CEdge
	rootDir       Dir
	opt           LayeredOptions
	order         []level
	levelIdx      map[int32]int
	depth         []int
	children      [][]int
	rootItems     []int
	ports         int
	loops         []int
	stray         []int
	key           []float64
	fg            *flatGuide
	flat          bool
	ordered       bool
	flatCrossings int
	laid          map[int32][]cachedLayout
	local         []int
	total         CompoundResult
}

// CompoundLayout lays out a compound (nested group) graph in the given root direction.
func CompoundLayout(nodes []CNode, edges []CEdge, rootDir Dir, opt LayeredOptions) CompoundResult {
	s := &compoundSolver{
		nodes: nodes, edges: edges, rootDir: rootDir, opt: opt,
		levelIdx: make(map[int32]int), depth: make([]int, len(nodes)),
		children: make([][]int, len(nodes)),
		laid:     make(map[int32][]cachedLayout), local: make([]int, len(nodes)),
	}
	s.buildCompoundLevels()
	s.sortCompoundLevelsBySeq()
	s.assignCompoundPorts()
	s.key = s.buildFlatKeyGuide()
	s.keyedRun()

	for _, ei := range s.stray {
		e := &s.edges[ei]
		ax, ay := s.nodes[e.Src].X, s.nodes[e.Src].Y
		bx, by := s.nodes[e.Dst].X, s.nodes[e.Dst].Y
		e.Route = []float64{ax, ay, 0.0, bx, by, 0.0}
		e.LabelX = (ax + bx) / 2.0
		e.LabelY = (ay + by) / 2.0
	}
	for _, ei := range s.loops {
		e := &s.edges[ei]
		node := &s.nodes[e.Src]
		e.LabelX = node.X + node.W/2.0 + 28.0 + e.LabelW/2.0
		e.LabelY = node.Y
	}
	return s.total
}

func (s *compoundSolver) buildCompoundLevels() {
	n := len(s.nodes)
	for i := range n {
		p := s.nodes[i].Parent
		if p >= 0 && int(p) < n && int(p) != i && s.nodes[p].IsGroup {
			s.children[p] = append(s.children[p], i)
		} else {
			s.nodes[i].Parent = -1
			s.rootItems = append(s.rootItems, i)
		}
	}
	root := newLevel(-1, s.rootDir)
	root.items = s.rootItems
	s.levelIdx[-1] = 0
	s.order = append(s.order, root)
	placed := make([]bool, n)
	s.descendFrom(0, placed)
	s.liftUnreachableGroups(placed)
}

func (s *compoundSolver) descendFrom(from int, placed []bool) {
	q := from
	for q < len(s.order) {
		levelID := s.order[q].id
		levelDir := s.order[q].dir
		items := slices.Clone(s.order[q].items)
		for _, item := range items {
			placed[item] = true
			if levelID < 0 {
				s.depth[item] = 0
			} else {
				s.depth[item] = s.depth[levelID] + 1
			}
			if s.nodes[item].IsGroup {
				childDir := levelDir
				if s.nodes[item].Dir != nil {
					childDir = *s.nodes[item].Dir
				}
				child := newLevel(int32(item), childDir)
				child.items = slices.Clone(s.children[item])
				idx := len(s.order)
				s.levelIdx[int32(item)] = idx
				s.order = append(s.order, child)
			}
		}
		q++
	}
}

func (s *compoundSolver) liftUnreachableGroups(placed []bool) {
	n := len(s.nodes)
	for i := range n {
		if placed[i] {
			continue
		}
		former := int(s.nodes[i].Parent)
		filtered := s.children[former][:0]
		for _, c := range s.children[former] {
			if c != i {
				filtered = append(filtered, c)
			}
		}
		s.children[former] = filtered
		s.nodes[i].Parent = -1
		s.order[0].items = append(s.order[0].items, i)
		placed[i] = true
		s.depth[i] = 0
		if s.nodes[i].IsGroup {
			from := len(s.order)
			childDir := s.rootDir
			if s.nodes[i].Dir != nil {
				childDir = *s.nodes[i].Dir
			}
			child := newLevel(int32(i), childDir)
			child.items = slices.Clone(s.children[i])
			s.levelIdx[int32(i)] = from
			s.order = append(s.order, child)
			s.descendFrom(from, placed)
		}
	}
}

func (s *compoundSolver) sortCompoundLevelsBySeq() {
	nodes := s.nodes
	for q := len(s.order) - 1; q >= 1; q-- {
		seq := math.MaxInt
		for _, item := range s.order[q].items {
			if nodes[item].Seq < seq {
				seq = nodes[item].Seq
			}
		}
		if seq != math.MaxInt {
			nodes[s.order[q].id].Seq = seq
		}
	}
	for q := range s.order {
		slices.SortStableFunc(s.order[q].items, func(a, b int) int {
			if c := cmp.Compare(nodes[a].Seq, nodes[b].Seq); c != 0 {
				return c
			}
			return cmp.Compare(a, b)
		})
	}
}

func (s *compoundSolver) budgetCompoundPorts() {
	nodes, edges, depth := s.nodes, s.edges, s.depth
	ports := 0
	for i := range edges {
		e := &edges[i]
		a, b := e.Src, e.Dst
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
	s.ports = ports
}

func (s *compoundSolver) addPathPorts(ei int, path []int, out bool) {
	for _, inner := range path {
		lv := &s.order[s.levelIdx[s.nodes[inner].Parent]]
		portIdx := len(lv.ports)
		lv.ports = append(lv.ports, portEdge{e: ei, inner: inner, out: out, side: sideTop, hint: math.NaN()})
		pKey := ei * 2
		if !out {
			pKey++
		}
		lv.portOf[pKey] = portIdx
	}
}

func (s *compoundSolver) routeEdgeEntry(ei int) {
	e := &s.edges[ei]
	nodes, depth := s.nodes, s.depth
	e.Route = e.Route[:0]
	if e.Src == e.Dst {
		s.loops = append(s.loops, ei)
		return
	}
	a, b := e.Src, e.Dst
	var aPath, bPath []int
	for depth[a] > depth[b] {
		aPath = append(aPath, a)
		a = int(nodes[a].Parent)
	}
	for depth[b] > depth[a] {
		bPath = append(bPath, b)
		b = int(nodes[b].Parent)
	}
	if a == b {
		s.stray = append(s.stray, ei)
		return
	}
	for nodes[a].Parent != nodes[b].Parent {
		aPath = append(aPath, a)
		bPath = append(bPath, b)
		a = int(nodes[a].Parent)
		b = int(nodes[b].Parent)
	}
	sharedIdx := s.levelIdx[nodes[a].Parent]
	s.order[sharedIdx].edges = append(s.order[sharedIdx].edges, levelEdge{e: ei, a: a, b: b})
	s.addPathPorts(ei, aPath, true)
	s.addPathPorts(ei, bPath, false)
}

func (s *compoundSolver) assignCompoundPorts() {
	s.budgetCompoundPorts()
	for ei := range s.edges {
		s.routeEdgeEntry(ei)
	}
	s.ordered = s.ports > 1 && s.ports <= maxOrderedPorts && len(s.edges) <= maxOrderedEdges
	s.flat = len(s.order) > 1 && s.ordered
	for i := range s.order {
		if s.order[i].dir != s.rootDir {
			s.flat = false
		}
	}
}

func (s *compoundSolver) buildFlatKeyGuide() []float64 {
	n := len(s.nodes)
	key := make([]float64, n)
	for i := range key {
		key[i] = math.NaN()
	}
	if !s.flat {
		return key
	}
	leaf, _, lnodes, of, parent := s.flatLeafGroupNodes(n)
	ledges, ledgeOf := s.flatGuideEdges(leaf)
	flatOpt := s.opt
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
	s.flatCrossings = min(fc, fd)
	sum := make([]float64, n)
	count := make([]int, n)
	last := make([]int32, n)
	for i := range last {
		last[i] = -1
	}
	for i := range n {
		if leaf[i] < 0 {
			continue
		}
		li := int(leaf[i])
		key[i] = lnodes[li].X
		p := s.nodes[i].Parent
		for p >= 0 {
			sum[p] += key[i]
			count[p]++
			if int32(lnodes[li].Rank) > last[p] {
				last[p] = int32(lnodes[li].Rank)
			}
			p = s.nodes[p].Parent
		}
	}
	for i := range n {
		if count[i] > 0 {
			key[i] = sum[i] / float64(count[i])
		}
	}
	s.fg = &flatGuide{ledgeOf: ledgeOf, ledges: ledges, last: last}
	return key
}

func (s *compoundSolver) flatLeafGroupNodes(n int) (leaf, group []int32, lnodes []LNode, of, parent []int32) {
	leaf = make([]int32, n)
	group = make([]int32, n)
	for i := range n {
		leaf[i] = -1
		group[i] = -1
	}
	vertical := s.rootDir.IsVertical()
	for i := range n {
		if s.nodes[i].IsGroup {
			group[i] = int32(len(parent))
			parent = append(parent, -1)
		}
	}
	for i := range n {
		p := s.nodes[i].Parent
		if s.nodes[i].IsGroup {
			if p >= 0 {
				parent[group[i]] = group[p]
			} else {
				parent[group[i]] = -1
			}
		} else {
			leaf[i] = int32(len(lnodes))
			w, h := s.nodes[i].H, s.nodes[i].W
			if vertical {
				w, h = s.nodes[i].W, s.nodes[i].H
			}
			lnodes = append(lnodes, NewLNode(w, h, KindNode))
			if p >= 0 {
				of = append(of, group[p])
			} else {
				of = append(of, -1)
			}
		}
	}
	return leaf, group, lnodes, of, parent
}

func (s *compoundSolver) flatGuideEdges(leaf []int32) ([]LEdge, []int32) {
	vertical := s.rootDir.IsVertical()
	var ledges []LEdge
	ledgeOf := make([]int32, len(s.edges))
	for i := range ledgeOf {
		ledgeOf[i] = -1
	}
	for ei := range s.edges {
		e := &s.edges[ei]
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
	return ledges, ledgeOf
}

func (s *compoundSolver) placeOnce(keyed bool) {
	placeCompound(s.order, s.levelIdx, s.nodes, s.edges, s.local, s.opt, s.ordered, keyed, s.key, s.fg, s.laid, &s.total)
}

func (s *compoundSolver) keyedRun() {
	style := StyleOf(s.opt)
	keyed := s.flat
	s.placeOnce(keyed)

	hasCrossings := false
	crossings := 0
	if s.flat {
		c := RouteCrossings(s.nodes, s.edges, style)
		hasCrossings = true
		crossings = c
		if float64(c) > float64(s.flatCrossings)*flatSlack+flatSpare {
			first := takeSnapshot(s.nodes, s.edges, s.order, s.total)
			keyed = false
			s.placeOnce(false)
			own := RouteCrossings(s.nodes, s.edges, style)
			if own >= c {
				keyed = true
				s.total = restoreSnapshot(first, s.nodes, s.edges, s.order)
			} else {
				crossings = own
			}
		}
	}

	if keyed == s.flat && s.ordered {
		s.refinePortHints(style, hasCrossings, crossings, keyed)
	}
}

func collectLevelPortHints(lv *level, boxNode *CNode, edges []CEdge) [][2]float64 {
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
	return seen
}

func (s *compoundSolver) refinePortHints(style RouteStyle, hasCrossings bool, crossings int, keyed bool) {
	again := false
	for qi := range s.order {
		lv := &s.order[qi]
		if lv.id < 0 {
			continue
		}
		seen := collectLevelPortHints(lv, &s.nodes[lv.id], s.edges)
		for i := 1; i < len(seen); i++ {
			if seen[i-1][1] > seen[i][1] {
				again = true
			}
		}
	}
	if again {
		before := crossings
		if !hasCrossings {
			before = RouteCrossings(s.nodes, s.edges, style)
		}
		if before > 0 {
			first := takeSnapshot(s.nodes, s.edges, s.order, s.total)
			s.placeOnce(keyed)
			if RouteCrossings(s.nodes, s.edges, style) >= before {
				s.total = restoreSnapshot(first, s.nodes, s.edges, s.order)
			}
		}
	}
}
