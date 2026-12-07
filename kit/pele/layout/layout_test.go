package layout

import (
	"fmt"
	"math"
	"slices"
	"testing"
)

var allDirs = [4]Dir{DirTB, DirBT, DirLR, DirRL}

type lcg struct {
	state uint32
}

func newLCG(seed uint32) *lcg {
	return &lcg{state: seed}
}

func (r *lcg) nextF64() float64 {
	r.state = r.state*1664525 + 1013904223
	return float64(r.state) / 4_294_967_296.0
}

func (r *lcg) nextInt(upper int) int {
	if upper == 0 {
		return 0
	}
	return int(r.nextF64() * float64(upper))
}

func assertClose(t *testing.T, actual, expected, tol float64, msg string) {
	t.Helper()
	if math.Abs(actual-expected) > tol {
		t.Fatalf("%s: %v vs %v (tol=%v)", msg, actual, expected, tol)
	}
}

func baseOptions() LayeredOptions {
	opt := DefaultLayeredOptions()
	opt.NodeSep = 40.0
	opt.EdgeSep = 16.0
	opt.RankSep = 48.0
	opt.PortSep = 20.0
	return opt
}

func testEdge(src, dst int, labelW, labelH float64) CEdge {
	return NewCEdge(src, dst, 1, labelW, labelH)
}

func plainEdge(src, dst int) CEdge {
	return testEdge(src, dst, 0.0, 0.0)
}

func testGroup(seq int) CNode {
	node := NewCNode(0.0, 0.0, -1)
	node.IsGroup = true
	node.PadX = 20.0
	node.PadTop = 40.0
	node.PadBottom = 20.0
	node.Span = math.Inf(1)
	node.Seq = seq
	return node
}

func randomGraph(seed uint32) ([]CNode, []CEdge, Dir) {
	rng := newLCG(seed)
	var nodes []CNode
	var groups []int
	groupCount := rng.nextInt(5)
	for g := 0; g < groupCount; g++ {
		parent := int32(-1)
		if len(groups) > 0 && rng.nextF64() < 0.4 {
			parent = int32(groups[rng.nextInt(len(groups))])
		}
		node := NewCNode(0.0, 0.0, parent)
		node.IsGroup = true
		node.PadX = 20.0
		node.PadTop = 40.0
		node.PadBottom = 20.0
		node.MinW = 60.0
		if rng.nextF64() < 0.3 {
			d := allDirs[rng.nextInt(4)]
			node.Dir = &d
		}
		node.Seq = 1000 + g
		if seed%2 == 0 {
			node.Span = math.Inf(1)
		}
		groups = append(groups, len(nodes))
		nodes = append(nodes, node)
	}
	leaves := 3 + rng.nextInt(30)
	for i := 0; i < leaves; i++ {
		parent := int32(-1)
		if len(groups) > 0 && rng.nextF64() < 0.5 {
			parent = int32(groups[rng.nextInt(len(groups))])
		}
		node := NewCNode(30.0+float64(rng.nextInt(120)), 30.0+float64(rng.nextInt(50)), parent)
		node.Seq = i
		if seed%2 == 0 {
			node.Span = min(node.W, node.H) - 24.0
		}
		nodes = append(nodes, node)
	}
	var edges []CEdge
	count := rng.nextInt(leaves * 2)
	for i := 0; i < count; i++ {
		labelled := rng.nextF64() < 0.3
		src := rng.nextInt(len(nodes))
		dst := rng.nextInt(len(nodes))
		lw, lh := 0.0, 0.0
		if labelled {
			lw = 20.0 + float64(rng.nextInt(60))
			lh = 24.0
		}
		edges = append(edges, testEdge(src, dst, lw, lh))
	}
	dir := allDirs[rng.nextInt(4)]
	return nodes, edges, dir
}

func isAncestor(nodes []CNode, a, b int) bool {
	p := nodes[b].Parent
	for p >= 0 {
		if int(p) == a {
			return true
		}
		p = nodes[p].Parent
	}
	return false
}

func onBorder(node *CNode, x, y float64) bool {
	dx := math.Abs(x - node.X)
	dy := math.Abs(y - node.Y)
	inside := dx <= node.W/2.0+0.5 && dy <= node.H/2.0+0.5
	edgeX := math.Abs(dx-node.W/2.0) <= 0.5
	edgeY := math.Abs(dy-node.H/2.0) <= 0.5
	return inside && (edgeX || edgeY)
}

func fan(children int, span float64) ([]CNode, []CEdge, float64) {
	nodes := []CNode{NewCNode(100.0, 40.0, -1)}
	var edges []CEdge
	for i := 1; i <= children; i++ {
		nodes = append(nodes, NewCNode(100.0, 40.0, -1))
		edges = append(edges, plainEdge(0, i))
	}
	for i := range nodes {
		nodes[i].Seq = i
		nodes[i].Span = span
	}
	CompoundLayout(nodes, edges, DirTB, baseOptions())
	gap := nodes[1].Y - nodes[0].Y - 40.0
	return nodes, edges, gap
}

func fanIn() ([]CNode, []CEdge) {
	nodes := []CNode{testGroup(100), testGroup(101), testGroup(102), NewCNode(80.0, 60.0, 2)}
	var edges []CEdge
	for _, g := range [2]int32{0, 1} {
		for i := 0; i < 5; i++ {
			v := len(nodes)
			n := NewCNode(40.0, 40.0, g)
			n.Seq = v
			nodes = append(nodes, n)
			if i > 0 {
				edges = append(edges, plainEdge(v-1, v))
			}
			edges = append(edges, plainEdge(v, 3))
		}
	}
	return nodes, edges
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func TestLayeredOrdersGroupsSideBySideAndCountsCrossings(t *testing.T) {
	nodes := make([]LNode, 6)
	for i := range nodes {
		nodes[i] = NewLNode(40.0, 40.0, KindNode)
	}
	of := []int32{0, 1, 0, -1, 0, -1}
	edges := []LEdge{
		NewLEdge(0, 4, 1, 0.0, 0.0),
		NewLEdge(1, 4, 1, 0.0, 0.0),
		NewLEdge(2, 5, 1, 0.0, 0.0),
		NewLEdge(3, 4, 1, 0.0, 0.0),
		NewLEdge(3, 5, 1, 0.0, 0.0),
	}
	opt := baseOptions()
	opt.Groups = &Groups{
		Of:     slices.Clone(of),
		Parent: []int32{-1, -1},
	}
	opt.OrderOnly = true
	res := Layered(nodes, edges, opt)

	type piece struct{ r, a0, a1 float64 }
	var pcs []piece
	for _, e := range edges {
		for k := 2; k < len(e.Points); k += 2 {
			pcs = append(pcs, piece{e.Points[k-2], e.Points[k-1], e.Points[k+1]})
		}
	}
	crossed := 0
	for i := 0; i < len(pcs); i++ {
		for j := i + 1; j < len(pcs); j++ {
			if pcs[i].r == pcs[j].r && (pcs[i].a0-pcs[j].a0)*(pcs[i].a1-pcs[j].a1) < 0.0 {
				crossed++
			}
		}
	}
	if res.Crossings == nil || *res.Crossings != crossed {
		t.Fatalf("expected crossings=%d, got %v", crossed, res.Crossings)
	}

	for i := 0; i < len(nodes); i++ {
		for j := 0; j < len(nodes); j++ {
			if of[i] < 0 || of[j] != of[i] || nodes[i].Rank != nodes[j].Rank || nodes[i].X >= nodes[j].X {
				continue
			}
			for k := 0; k < len(nodes); k++ {
				between := nodes[k].Rank == nodes[i].Rank && nodes[k].X > nodes[i].X && nodes[k].X < nodes[j].X
				if between && of[k] != of[i] {
					t.Fatalf("node %d between %d and %d", k, i, j)
				}
			}
		}
	}
}

func TestCompoundKeeps300RandomGraphsWellFormed(t *testing.T) {
	opt := baseOptions()
	for seed := uint32(1); seed <= 300; seed++ {
		nodes, edges, dir := randomGraph(seed)
		size := CompoundLayout(nodes, edges, dir, opt)
		w := fmt.Sprintf("seed %d", seed)
		if !isFinite(size.Width) || !isFinite(size.Height) {
			t.Fatalf("%s: non-finite size %+v", w, size)
		}

		for i := range nodes {
			node := &nodes[i]
			if !isFinite(node.X) || !isFinite(node.Y) {
				t.Fatalf("%s node %d non-finite", w, i)
			}
			if node.X-node.W/2.0 < -0.5 {
				t.Fatalf("%s node %d left", w, i)
			}
			if node.Y-node.H/2.0 < -0.5 {
				t.Fatalf("%s node %d top", w, i)
			}
			if node.X+node.W/2.0 > size.Width+0.5 {
				t.Fatalf("%s node %d right", w, i)
			}
			if node.Y+node.H/2.0 > size.Height+0.5 {
				t.Fatalf("%s node %d bottom", w, i)
			}
			if node.Parent >= 0 {
				parent := &nodes[node.Parent]
				if math.Abs(node.X-parent.X)+node.W/2.0 > parent.W/2.0+0.5 {
					t.Fatalf("%s node %d x in parent", w, i)
				}
				if math.Abs(node.Y-parent.Y)+node.H/2.0 > parent.H/2.0+0.5 {
					t.Fatalf("%s node %d y in parent", w, i)
				}
			}
		}

		for a := 0; a < len(nodes); a++ {
			for b := a + 1; b < len(nodes); b++ {
				if nodes[a].Parent != nodes[b].Parent {
					continue
				}
				overlapX := (nodes[a].W+nodes[b].W)/2.0 - math.Abs(nodes[a].X-nodes[b].X)
				overlapY := (nodes[a].H+nodes[b].H)/2.0 - math.Abs(nodes[a].Y-nodes[b].Y)
				if overlapX > 0.5 && overlapY > 0.5 {
					t.Fatalf("%s nodes %d and %d overlap", w, a, b)
				}
			}
		}

		for i := range edges {
			e := &edges[i]
			if e.Src == e.Dst {
				continue
			}
			if len(e.Route)%3 != 0 {
				t.Fatalf("%s edge %d route len%%3 != 0", w, i)
			}
			if len(e.Route) < 6 {
				t.Fatalf("%s edge %d has route len %d", w, i, len(e.Route))
			}
			for _, v := range e.Route {
				if !isFinite(v) {
					t.Fatalf("%s edge %d non-finite route", w, i)
				}
			}
			if isAncestor(nodes, e.Src, e.Dst) || isAncestor(nodes, e.Dst, e.Src) {
				continue
			}
			last := len(e.Route) - 3
			if !onBorder(&nodes[e.Src], e.Route[0], e.Route[1]) {
				t.Fatalf("%s edge %d starts on source", w, i)
			}
			if !onBorder(&nodes[e.Dst], e.Route[last], e.Route[last+1]) {
				t.Fatalf("%s edge %d ends on target", w, i)
			}
		}
	}
}

func TestCompoundIsDeterministic(t *testing.T) {
	opt := baseOptions()
	for seed := uint32(1); seed <= 40; seed++ {
		n1, e1, d1 := randomGraph(seed)
		n2, e2, d2 := randomGraph(seed)
		CompoundLayout(n1, e1, d1, opt)
		CompoundLayout(n2, e2, d2, opt)
		for i := range n1 {
			if n1[i].X != n2[i].X || n1[i].Y != n2[i].Y || n1[i].W != n2[i].W || n1[i].H != n2[i].H {
				t.Fatalf("seed %d node %d mismatch", seed, i)
			}
		}
		for i := range e1 {
			if !slices.Equal(e1[i].Route, e2[i].Route) {
				t.Fatalf("seed %d edge %d route mismatch", seed, i)
			}
		}
	}
}

func TestCompoundRunsRanksAlongRequestedDirection(t *testing.T) {
	opt := baseOptions()
	for _, dir := range allDirs {
		nodes := []CNode{NewCNode(60.0, 40.0, -1), NewCNode(60.0, 40.0, -1), NewCNode(60.0, 40.0, -1)}
		for i := range nodes {
			nodes[i].Seq = i
		}
		edges := []CEdge{plainEdge(0, 1), plainEdge(1, 2)}
		CompoundLayout(nodes, edges, dir, opt)
		coord := func(n *CNode) float64 {
			if dir.IsVertical() {
				return n.Y
			}
			return n.X
		}
		sign := 1.0
		if dir.IsFlipped() {
			sign = -1.0
		}
		if sign*(coord(&nodes[1])-coord(&nodes[0])) <= 40.0 {
			t.Fatalf("dir %v: rank 0->1 failed", dir)
		}
		if sign*(coord(&nodes[2])-coord(&nodes[1])) <= 40.0 {
			t.Fatalf("dir %v: rank 1->2 failed", dir)
		}
	}
}

func TestCompoundKeepsLongEdgeStraightThroughSkippedRanks(t *testing.T) {
	nodes := []CNode{NewCNode(60.0, 40.0, -1), NewCNode(60.0, 40.0, -1), NewCNode(60.0, 40.0, -1)}
	for i := range nodes {
		nodes[i].Seq = i
	}
	edges := []CEdge{plainEdge(0, 1), plainEdge(1, 2), plainEdge(0, 2)}
	CompoundLayout(nodes, edges, DirTB, baseOptions())
	route := edges[2].Route
	xs := make(map[int64]struct{})
	for i := 3; i < len(route)-3; i += 3 {
		xs[int64(math.Round(route[i]))] = struct{}{}
	}
	if len(xs) != 1 {
		t.Fatalf("expected 1 unique bend x, got %d", len(xs))
	}
}

func TestCompoundRunsSkipEdgeInLineWithOneEnd(t *testing.T) {
	nodes := make([]CNode, 8)
	for i := range nodes {
		nodes[i] = NewCNode(80.0, 40.0, -1)
		nodes[i].Seq = i
		nodes[i].Span = 56.0
	}
	edges := []CEdge{
		plainEdge(0, 1),
		plainEdge(1, 2),
		plainEdge(2, 3),
		plainEdge(3, 4),
		plainEdge(4, 5),
		plainEdge(5, 6),
		plainEdge(6, 7),
		plainEdge(0, 3),
		plainEdge(0, 7),
		plainEdge(1, 5),
		plainEdge(2, 6),
		plainEdge(6, 1),
		plainEdge(7, 0),
	}
	CompoundLayout(nodes, edges, DirTB, baseOptions())
	turns := func(route []float64) int {
		count := 0
		for i := 3; i < len(route); i += 3 {
			if math.Abs(route[i]-route[i-3]) > 0.01 {
				count++
			}
		}
		return count
	}
	for _, e := range edges[7:] {
		if got := turns(e.Route); got != 1 {
			t.Fatalf("%d to %d: expected 1 turn, got %d", e.Src, e.Dst, got)
		}
	}
	down := edges[9].Route
	up := edges[11].Route
	assertClose(t, down[3], down[0], 1e-4, "down")
	assertClose(t, up[len(up)-6], up[len(up)-3], 1e-4, "up")
}

func TestCompoundEdgeSpreadingAndPortOrdering(t *testing.T) {
	// Without span, edges stay at center.
	{
		nodes := []CNode{NewCNode(120.0, 40.0, -1), NewCNode(60.0, 40.0, -1), NewCNode(60.0, 40.0, -1), NewCNode(60.0, 40.0, -1)}
		for i := range nodes {
			nodes[i].Seq = i
		}
		edges := []CEdge{plainEdge(0, 1), plainEdge(0, 2), plainEdge(0, 3)}
		CompoundLayout(nodes, edges, DirTB, baseOptions())
		for _, e := range edges {
			assertClose(t, e.Route[0], nodes[0].X, 1e-4, "center")
		}
	}

	// With span, spread in target order across all four directions.
	for _, dir := range allDirs {
		nodes := []CNode{NewCNode(120.0, 120.0, -1), NewCNode(60.0, 60.0, -1), NewCNode(60.0, 60.0, -1), NewCNode(60.0, 60.0, -1)}
		for i := range nodes {
			nodes[i].Seq = i
		}
		nodes[0].Span = 96.0
		edges := []CEdge{plainEdge(0, 1), plainEdge(0, 2), plainEdge(0, 3)}
		CompoundLayout(nodes, edges, dir, baseOptions())
		across := 1
		center := nodes[0].Y
		if dir.IsVertical() {
			across = 0
			center = nodes[0].X
		}
		starts := make([]float64, len(edges))
		targets := make([]float64, len(edges))
		for i, e := range edges {
			starts[i] = e.Route[across] - center
			if across == 0 {
				targets[i] = nodes[e.Dst].X
			} else {
				targets[i] = nodes[e.Dst].Y
			}
		}
		byStart := []int{0, 1, 2}
		slices.SortStableFunc(byStart, func(a, b int) int { return totalCmp(starts[a], starts[b]) })
		byTarget := []int{0, 1, 2}
		slices.SortStableFunc(byTarget, func(a, b int) int { return totalCmp(targets[a], targets[b]) })
		if !slices.Equal(byStart, byTarget) {
			t.Fatalf("dir=%v: byStart=%v != byTarget=%v", dir, byStart, byTarget)
		}
		assertClose(t, starts[byStart[0]], -16.0, 1e-4, "first pitch")
		assertClose(t, starts[byStart[1]], 0.0, 1e-4, "middle pitch")
		assertClose(t, starts[byStart[2]], 16.0, 1e-4, "third pitch")
		for _, e := range edges {
			if !onBorder(&nodes[0], e.Route[0], e.Route[1]) {
				t.Fatalf("dir=%v: not on border", dir)
			}
		}
	}
}

func TestCompoundSeparatesOppositeDirectionsAndSharesWhenCrowded(t *testing.T) {
	// Opposite directions on same side stay a pitch apart.
	{
		nodes := []CNode{NewCNode(60.0, 40.0, -1), NewCNode(60.0, 40.0, -1)}
		for i := range nodes {
			nodes[i].Seq = i
			nodes[i].Span = 36.0
		}
		edges := []CEdge{plainEdge(0, 1), plainEdge(1, 0)}
		CompoundLayout(nodes, edges, DirTB, baseOptions())
		down := edges[0].Route
		up := edges[1].Route
		assertClose(t, math.Abs(down[len(down)-3]-up[0]), 16.0, 1e-4, "bottom")
		assertClose(t, math.Abs(down[0]-up[len(up)-3]), 16.0, 1e-4, "top")
	}

	// 12 incoming + 1 outgoing on crowded side.
	{
		nodes := make([]CNode, 13)
		for i := range nodes {
			nodes[i] = NewCNode(60.0, 40.0, -1)
			nodes[i].Seq = i
			nodes[i].Span = 36.0
		}
		edges := make([]CEdge, 0, 13)
		for i := 0; i < 12; i++ {
			edges = append(edges, plainEdge(i, 12))
		}
		edges = append(edges, plainEdge(12, 0))
		CompoundLayout(nodes, edges, DirTB, baseOptions())
		into := make([]float64, 12)
		unique := make(map[int64]struct{})
		for i := 0; i < 12; i++ {
			x := edges[i].Route[len(edges[i].Route)-3]
			into[i] = x
			unique[int64(math.Round(x*100.0))] = struct{}{}
		}
		if len(unique) > 2 {
			t.Fatalf("expected <= 2 unique incoming positions, got %d", len(unique))
		}
		back := edges[12].Route
		assertClose(t, back[1], nodes[12].Y-20.0, 1e-4, "back y")
		for _, x := range into {
			if math.Abs(x-back[0]) < 8.0 {
				t.Fatalf("incoming %v too close to back %v", x, back[0])
			}
		}
	}
}

func TestCompoundRankAlignmentGapGrowthAndLevels(t *testing.T) {
	opt := baseOptions()

	lay := func(span float64) []CNode {
		nodes := []CNode{NewCNode(60.0, 40.0, -1), NewCNode(60.0, 120.0, -1), NewCNode(60.0, 30.0, -1), NewCNode(60.0, 90.0, -1)}
		for i := range nodes {
			nodes[i].Seq = i
			nodes[i].Span = span
		}
		edges := []CEdge{plainEdge(0, 2), plainEdge(1, 2), plainEdge(0, 3), plainEdge(1, 3)}
		CompoundLayout(nodes, edges, DirTB, opt)
		return nodes
	}
	spreadNodes := lay(36.0)
	assertClose(t, spreadNodes[0].Y+20.0, spreadNodes[1].Y+60.0, 1e-4, "send bottom")
	assertClose(t, spreadNodes[2].Y-15.0, spreadNodes[3].Y-45.0, 1e-4, "recv top")
	plainNodes := lay(0.0)
	assertClose(t, plainNodes[0].Y, plainNodes[1].Y, 1e-4, "plain top")
	assertClose(t, plainNodes[2].Y, plainNodes[3].Y, 1e-4, "plain bottom")

	// Gap growth without span.
	_, _, g3 := fan(3, 0.0)
	assertClose(t, g3, opt.RankSep, 1e-4, "fan 3")
	_, _, g7 := fan(7, 0.0)
	assertClose(t, g7, 420.0/8.0, 1e-4, "fan 7")
	_, _, g40 := fan(40, 0.0)
	assertClose(t, g40, 3.0*opt.RankSep, 1e-4, "fan 40")

	// Levels with span.
	_, fewEdges, fewGap := fan(3, 76.0)
	assertClose(t, fewGap, opt.RankSep, 1e-4, "few gap")
	for _, e := range fewEdges {
		if len(e.Route) != 6 {
			t.Fatalf("expected 6 route floats, got %d", len(e.Route))
		}
	}
	nodes, edges, gap := fan(7, 76.0)
	levelOf := func(e *CEdge) float64 {
		if len(e.Route) != 12 {
			t.Fatalf("expected 12 route floats, got %d", len(e.Route))
		}
		assertClose(t, e.Route[3], e.Route[0], 1e-4, "v1")
		assertClose(t, e.Route[7], e.Route[4], 1e-4, "h")
		assertClose(t, e.Route[9], e.Route[6], 1e-4, "v2")
		return e.Route[4]
	}
	assertClose(t, levelOf(&edges[1])-levelOf(&edges[0]), 12.0, 1e-4, "l1-l0")
	assertClose(t, levelOf(&edges[2])-levelOf(&edges[1]), 12.0, 1e-4, "l2-l1")
	for i := 0; i < 3; i++ {
		assertClose(t, levelOf(&edges[6-i]), levelOf(&edges[i]), 1e-4, "sym")
	}
	if len(edges[3].Route) != 6 {
		t.Fatalf("expected mid route len 6, got %d", len(edges[3].Route))
	}
	assertClose(t, edges[3].Route[3], edges[3].Route[0], 1e-4, "mid straight")
	assertClose(t, levelOf(&edges[0])-nodes[0].Y-20.0, 28.0, 1e-4, "clearance")
	assertClose(t, gap, 2.0*28.0+2.0*12.0, 1e-4, "total gap")

	// Complete K4,4 draws plain curves in taller gap.
	k44Nodes := make([]CNode, 8)
	for i := range k44Nodes {
		k44Nodes[i] = NewCNode(80.0, 40.0, -1)
		k44Nodes[i].Seq = i
		k44Nodes[i].Span = 56.0
	}
	var k44Edges []CEdge
	for i := 0; i < 4; i++ {
		for j := 4; j < 8; j++ {
			k44Edges = append(k44Edges, plainEdge(i, j))
		}
	}
	CompoundLayout(k44Nodes, k44Edges, DirTB, opt)
	widest := 0.0
	for _, e := range k44Edges {
		if len(e.Route) != 6 {
			t.Fatalf("k44 expected len 6, got %d", len(e.Route))
		}
		d := math.Abs(e.Route[0] - e.Route[3])
		if d > widest {
			widest = d
		}
	}
	if widest <= 6.0*opt.RankSep {
		t.Fatalf("expected widest > %v, got %v", 6.0*opt.RankSep, widest)
	}
	assertClose(t, k44Nodes[4].Y-k44Nodes[0].Y-40.0, 3.0*opt.RankSep, 1e-4, "k44 gap")
}

func TestCompoundLabelHeadroomAndBackEdgeClearance(t *testing.T) {
	lay := func(headRoom float64) []CEdge {
		nodes := []CNode{NewCNode(60.0, 40.0, -1), NewCNode(60.0, 40.0, -1)}
		for i := range nodes {
			nodes[i].Seq = i
			nodes[i].Span = 36.0
		}
		edges := []CEdge{testEdge(0, 1, 40.0, 20.0), testEdge(0, 1, 50.0, 20.0), plainEdge(0, 1)}
		opt := baseOptions()
		opt.HeadRoom = headRoom
		CompoundLayout(nodes, edges, DirTB, opt)
		return edges
	}
	plain := lay(0.0)
	assertClose(t, plain[0].LabelY, (40.0+108.0)/2.0, 1e-4, "no headroom")
	withHead := lay(8.0)
	assertClose(t, withHead[0].LabelY, (40.0+108.0-8.0)/2.0, 1e-4, "headroom 8")
	assertClose(t, withHead[1].LabelY, withHead[0].LabelY, 1e-4, "same labelY")
	assertClose(t, withHead[0].Route[7]-withHead[0].Route[4], 20.0, 1e-4, "labelled run")
	assertClose(t, withHead[2].Route[7]-withHead[2].Route[4], 10.0, 1e-4, "bare run")
	assertClose(t, (withHead[2].Route[4]+withHead[2].Route[7])/2.0, withHead[0].LabelY, 1e-4, "bare center")

	// Back edge clearance beside shorter edge.
	nodes := make([]CNode, 5)
	for i := range nodes {
		nodes[i] = NewCNode(80.0, 40.0, -1)
		nodes[i].Seq = i
		nodes[i].Span = 56.0
	}
	edges := []CEdge{
		plainEdge(0, 1),
		plainEdge(0, 2),
		plainEdge(0, 3),
		plainEdge(1, 4),
		plainEdge(2, 4),
		plainEdge(3, 4),
		plainEdge(4, 0),
	}
	opt := baseOptions()
	CompoundLayout(nodes, edges, DirTB, opt)
	back := edges[6].Route
	n := len(back)
	lvl := back[n-5]
	assertClose(t, back[n-8], lvl, 1e-4, "back level")
	assertClose(t, back[n-6], back[n-3], 1e-4, "back final vertical")
	if math.Abs(back[n-9]-back[n-6]) <= 2.0*opt.RankSep {
		t.Fatalf("expected back horizontal span > %v", 2.0*opt.RankSep)
	}
	down := edges[2].Route
	if math.Abs(down[0]-back[n-3]) >= 20.0 {
		t.Fatalf("expected down[0] close to back end")
	}
	if len(down) != 9 {
		t.Fatalf("expected down len 9, got %d", len(down))
	}
	assertClose(t, down[3], down[0], 1e-4, "down straight")
	if down[4] <= lvl-0.01 {
		t.Fatalf("expected down[4] > level - 0.01")
	}
}

func TestCompoundStraightAlignmentCrowdingAndTwins(t *testing.T) {
	opt := baseOptions()

	// Wide node above 4 narrow ones -> straight edges.
	nodes := []CNode{
		NewCNode(400.0, 40.0, -1),
		NewCNode(40.0, 40.0, -1),
		NewCNode(40.0, 40.0, -1),
		NewCNode(40.0, 40.0, -1),
		NewCNode(40.0, 40.0, -1),
	}
	for i := range nodes {
		nodes[i].Seq = i
		nodes[i].Span = nodes[i].W - 24.0
	}
	edges := []CEdge{plainEdge(0, 1), plainEdge(0, 2), plainEdge(0, 3), plainEdge(0, 4)}
	CompoundLayout(nodes, edges, DirTB, opt)
	for _, e := range edges {
		assertClose(t, e.Route[0], e.Route[len(e.Route)-3], 1e-4, "straight")
	}

	twoWay := []CNode{NewCNode(200.0, 40.0, -1), NewCNode(40.0, 40.0, -1)}
	for i := range twoWay {
		twoWay[i].Seq = i
		twoWay[i].Span = twoWay[i].W - 24.0
	}
	pair := []CEdge{plainEdge(0, 1), plainEdge(1, 0)}
	CompoundLayout(twoWay, pair, DirTB, opt)
	assertClose(t, math.Abs(pair[0].Route[0]-pair[1].Route[len(pair[1].Route)-3]), 16.0, 1e-4, "two-way pitch")

	// 7 leaving edges squeeze to 6px pitch across 36px span.
	sqNodes := []CNode{NewCNode(60.0, 40.0, -1)}
	var sqEdges []CEdge
	for i := 1; i <= 7; i++ {
		sqNodes = append(sqNodes, NewCNode(60.0, 40.0, -1))
		sqEdges = append(sqEdges, plainEdge(0, i))
	}
	for i := range sqNodes {
		sqNodes[i].Seq = i
	}
	sqNodes[0].Span = 36.0
	CompoundLayout(sqNodes, sqEdges, DirTB, opt)
	starts := make([]float64, len(sqEdges))
	for i, e := range sqEdges {
		starts[i] = e.Route[0]
	}
	slices.SortStableFunc(starts, totalCmp)
	for i := 1; i < len(starts); i++ {
		assertClose(t, starts[i]-starts[i-1], 6.0, 1e-4, "squeezed gap")
	}

	// Twin edge rank avoidance for unrelated edges.
	layTwin := func(hasTwin bool) []CEdge {
		tn := make([]CNode, 4)
		for i := range tn {
			tn[i] = NewCNode(60.0, 40.0, -1)
			tn[i].Seq = i
			tn[i].Span = 36.0
		}
		te := []CEdge{plainEdge(0, 1), plainEdge(0, 2), plainEdge(0, 3)}
		if hasTwin {
			te = append(te, plainEdge(0, 3))
		}
		CompoundLayout(tn, te, DirTB, opt)
		return te
	}
	plain := layTwin(false)
	twinned := layTwin(true)
	for _, e := range twinned[:2] {
		if len(e.Route) != 6 {
			t.Fatalf("expected len 6, got %d", len(e.Route))
		}
	}
	assertClose(t, twinned[0].Route[1], plain[0].Route[1], 1e-4, "start y")
	assertClose(t, twinned[0].Route[4], plain[0].Route[4]+2.0*28.0+12.0-opt.RankSep, 1e-4, "end y")
	one := twinned[2].Route
	other := twinned[3].Route
	if math.Abs(one[0]-other[0]) < 8.0 {
		t.Fatalf("twin starts too close")
	}
	if math.Abs(one[len(one)-3]-other[len(other)-3]) < 8.0 {
		t.Fatalf("twin ends too close")
	}
	turnsAt := func(r []float64) float64 {
		if math.Abs(r[3]-r[0]) < 0.01 {
			return r[4]
		}
		return r[1]
	}
	if math.Abs(turnsAt(one)-turnsAt(other)) < 10.0 {
		t.Fatalf("twin turns too close")
	}

	// Twin edges without span bend apart by edge_sep.
	noSpan := []CNode{NewCNode(60.0, 40.0, -1), NewCNode(60.0, 40.0, -1)}
	for i := range noSpan {
		noSpan[i].Seq = i
	}
	noSpanE := []CEdge{plainEdge(0, 1), plainEdge(0, 1)}
	CompoundLayout(noSpan, noSpanE, DirTB, opt)
	if len(noSpanE[0].Route) != 9 || len(noSpanE[1].Route) != 9 {
		t.Fatalf("expected len 9 for both noSpan edges")
	}
	assertClose(t, noSpanE[0].Route[0], noSpanE[1].Route[0], 1e-4, "same start")
	assertClose(t, math.Abs(noSpanE[0].Route[3]-noSpanE[1].Route[3]), opt.EdgeSep, 1e-4, "edge sep")
}

func TestCompoundTracksRouteAtRightAnglesOn120RandomGraphs(t *testing.T) {
	opt := baseOptions()
	opt.Tracks = true
	for seed := uint32(1); seed <= 120; seed++ {
		rng := newLCG(seed * 7919)
		count := 3 + rng.nextInt(14)
		nodes := make([]CNode, count)
		for i := 0; i < count; i++ {
			n := NewCNode(40.0+float64(rng.nextInt(120)), 30.0+float64(rng.nextInt(60)), -1)
			n.Seq = i
			n.Span = n.W - 24.0
			nodes[i] = n
		}
		wanted := rng.nextInt(int(float64(count) * 2.5))
		var edges []CEdge
		for i := 0; i < wanted; i++ {
			src := rng.nextInt(count)
			dst := rng.nextInt(count)
			if src != dst {
				lw := 0.0
				if rng.nextF64() < 0.2 {
					lw = 30.0 + float64(rng.nextInt(40))
				}
				edges = append(edges, testEdge(src, dst, lw, 20.0))
			}
		}
		CompoundLayout(nodes, edges, DirTB, opt)
		w := fmt.Sprintf("seed %d", seed)
		type run struct {
			y, lo, hi, from, to float64
		}
		var runs []run
		for ei := range edges {
			e := &edges[ei]
			r := e.Route
			if !onBorder(&nodes[e.Src], r[0], r[1]) {
				t.Fatalf("%s edge %d start", w, ei)
			}
			if !onBorder(&nodes[e.Dst], r[len(r)-3], r[len(r)-2]) {
				t.Fatalf("%s edge %d end", w, ei)
			}
			for k := 3; k < len(r); k += 3 {
				across := math.Abs(r[k+1]-r[k-2]) < 0.01
				down := math.Abs(r[k]-r[k-3]) < 0.5
				if !across && !down {
					t.Fatalf("%s edge %d right angles", w, ei)
				}
				if across && !down {
					before := r[k-2]
					if k >= 6 {
						before = r[k-5]
					}
					fromFirst := before < r[k-2]-0.01 || (k+4 < len(r) && r[k+4] > r[k+1]+0.01)
					f, to := r[k], r[k-3]
					if fromFirst {
						f, to = r[k-3], r[k]
					}
					runs = append(runs, run{
						y:    r[k+1],
						lo:   min(r[k], r[k-3]),
						hi:   max(r[k], r[k-3]),
						from: f,
						to:   to,
					})
				}
			}
		}
		for a := 0; a < len(runs); a++ {
			for b := a + 1; b < len(runs); b++ {
				if math.Abs(runs[a].y-runs[b].y) > 0.01 {
					continue
				}
				overlap := runs[a].lo < runs[b].hi-0.5 && runs[b].lo < runs[a].hi-0.5
				mates := math.Abs(runs[a].from-runs[b].from) < 0.5 || math.Abs(runs[a].to-runs[b].to) < 0.5
				if overlap && !mates {
					t.Fatalf("%s runs %d and %d lie on one track", w, a, b)
				}
			}
		}
		for _, r := range runs {
			for i := range nodes {
				node := &nodes[i]
				inside := math.Abs(r.y-node.Y) < node.H/2.0-0.5 && r.lo < node.X+node.W/2.0-0.5 && r.hi > node.X-node.W/2.0+0.5
				if inside {
					t.Fatalf("%s run crosses a node", w)
				}
			}
		}
	}
}

func TestCompoundTracksNestFanAndCountCrossings(t *testing.T) {
	opt := baseOptions()
	opt.Tracks = true
	nodes := []CNode{
		NewCNode(120.0, 40.0, -1),
		NewCNode(60.0, 40.0, -1),
		NewCNode(60.0, 40.0, -1),
		NewCNode(60.0, 40.0, -1),
		NewCNode(60.0, 40.0, -1),
	}
	for i := range nodes {
		nodes[i].Seq = i
	}
	nodes[0].Span = 96.0
	edges := []CEdge{plainEdge(0, 1), plainEdge(0, 2), plainEdge(0, 3), plainEdge(0, 4)}
	CompoundLayout(nodes, edges, DirTB, opt)
	var left, right []*CEdge
	for i := range edges {
		if nodes[edges[i].Dst].X < nodes[0].X {
			left = append(left, &edges[i])
		} else if nodes[edges[i].Dst].X > nodes[0].X {
			right = append(right, &edges[i])
		}
	}
	slices.SortStableFunc(left, func(a, b *CEdge) int { return totalCmp(nodes[a.Dst].X, nodes[b.Dst].X) })
	slices.SortStableFunc(right, func(a, b *CEdge) int { return totalCmp(nodes[b.Dst].X, nodes[a.Dst].X) })
	for _, side := range [][]*CEdge{left, right} {
		for i := 1; i < len(side); i++ {
			if side[i-1].Route[4] >= side[i].Route[4] {
				t.Fatalf("tracks did not nest properly")
			}
		}
	}

	// RouteCrossings on crossing vs fanning vs merged runs vs styles.
	cnodes := make([]CNode, 4)
	for i := range cnodes {
		n := NewCNode(40.0, 40.0, -1)
		n.X = 100.0 * float64(i%2)
		n.Y = 200.0 * float64(i/2)
		cnodes[i] = n
	}
	crossed := []CEdge{plainEdge(0, 3), plainEdge(1, 2)}
	crossed[0].Route = []float64{0.0, 20.0, 0.0, 100.0, 180.0, 0.0}
	crossed[1].Route = []float64{100.0, 20.0, 0.0, 0.0, 180.0, 0.0}
	if got := RouteCrossings(cnodes, crossed, RouteStyleStraight); got != 1 {
		t.Fatalf("expected 1 crossing, got %d", got)
	}

	fanE := []CEdge{plainEdge(0, 2), plainEdge(0, 3)}
	fanE[0].Route = []float64{10.0, 20.0, 0.0, 0.0, 180.0, 0.0}
	fanE[1].Route = []float64{-10.0, 20.0, 0.0, 100.0, 180.0, 0.0}
	if got := RouteCrossings(cnodes, fanE, RouteStyleStraight); got != 0 {
		t.Fatalf("expected 0 fan crossings, got %d", got)
	}

	// Merged straight runs into one node.
	mnodes := []CNode{NewCNode(40.0, 40.0, -1), NewCNode(40.0, 40.0, -1), NewCNode(40.0, 40.0, -1)}
	mnodes[1].X = 100.0
	mnodes[2].X = 50.0
	mnodes[2].Y = 300.0
	medges := []CEdge{plainEdge(0, 2), plainEdge(1, 2)}
	medges[0].Route = []float64{0.0, 20.0, 0.0, 0.0, 200.0, 0.0, 50.0, 200.0, 0.0, 50.0, 280.0, 0.0}
	medges[1].Route = []float64{100.0, 20.0, 0.0, 100.0, 150.0, 0.0, 50.0, 150.0, 0.0, 50.0, 280.0, 0.0}
	if got := RouteCrossings(mnodes, medges, RouteStyleStraight); got != 0 {
		t.Fatalf("expected 0 merged crossings, got %d", got)
	}

	fiNodes, fiEdges := fanIn()
	CompoundLayout(fiNodes, fiEdges, DirTB, opt)
	if got := RouteCrossings(fiNodes, fiEdges, RouteStyleStraight); got != 0 {
		t.Fatalf("expected 0 fanIn crossings, got %d", got)
	}

	// Corner rounding clears crossing.
	cnodes[0].X = 0.0
	cnodes[0].Y = -20.0
	cnodes[1].X = 120.0
	cnodes[1].Y = 100.0
	cnodes[2].X = 5.0
	cnodes[2].Y = 170.0
	cnodes[3].X = 5.0
	cnodes[3].Y = 40.0
	corner := []CEdge{plainEdge(0, 1), plainEdge(2, 3)}
	corner[0].Route = []float64{0.0, 0.0, 0.0, 0.0, 100.0, 0.0, 100.0, 100.0, 1.0}
	corner[1].Route = []float64{5.0, 150.0, 0.0, 5.0, 60.0, 0.0}
	if got := RouteCrossings(cnodes, corner, RouteStyleSmooth); got != 0 {
		t.Fatalf("expected 0 smooth corner crossings, got %d", got)
	}
	if got := RouteCrossings(cnodes, corner, RouteStyleOrtho); got != 1 {
		t.Fatalf("expected 1 ortho corner crossing, got %d", got)
	}
	if got := RouteCrossings(cnodes, corner, RouteStyleStraight); got != 1 {
		t.Fatalf("expected 1 straight corner crossing, got %d", got)
	}

	fiNodes2, fiEdges2 := fanIn()
	CompoundLayout(fiNodes2, fiEdges2, DirTB, baseOptions())
	if got := RouteCrossings(fiNodes2, fiEdges2, RouteStyleSmooth); got > 4 {
		t.Fatalf("expected <= 4 curved fanIn crossings, got %d", got)
	}
}

func TestCompoundGroupPortsRowOrderingAndCyclicGroups(t *testing.T) {
	opt := baseOptions()

	// Port ordering on far side of groups for TB and LR.
	for _, dir := range [2]Dir{DirTB, DirLR} {
		nodes := []CNode{testGroup(100), testGroup(101), testGroup(102), NewCNode(80.0, 40.0, 2)}
		var edges []CEdge
		for _, g := range [2]int32{0, 1} {
			for i := 0; i < 5; i++ {
				v := len(nodes)
				nodes = append(nodes, NewCNode(100.0, 40.0, g))
				if i > 0 {
					edges = append(edges, plainEdge(v-1, v))
				}
				edges = append(edges, plainEdge(v, 3))
			}
		}
		for i := range nodes {
			if nodes[i].IsGroup {
				continue
			}
			nodes[i].Seq = i
			nodes[i].Span = 72.0
		}
		CompoundLayout(nodes, edges, dir, opt)
		across := 1
		if dir == DirTB {
			across = 0
		}
		at := func(e *CEdge, g int) float64 {
			for k := 0; k < len(e.Route); k += 3 {
				if onBorder(&nodes[g], e.Route[k], e.Route[k+1]) {
					return e.Route[k+across]
				}
			}
			return math.NaN()
		}
		var fanE []*CEdge
		for i := range edges {
			if edges[i].Dst == 3 {
				fanE = append(fanE, &edges[i])
			}
		}
		leave := make([]float64, len(fanE))
		enter := make([]float64, len(fanE))
		for i, e := range fanE {
			leave[i] = at(e, int(nodes[e.Src].Parent))
			enter[i] = at(e, 2)
		}
		signum := func(v float64) int {
			if v > 0.0 {
				return 1
			}
			if v < 0.0 {
				return -1
			}
			return 0
		}
		for i := 0; i < len(fanE); i++ {
			if math.IsNaN(leave[i]) || math.IsNaN(enter[i]) {
				t.Fatalf("dir=%v edge %d NaN border", dir, i)
			}
			for j := i + 1; j < len(fanE); j++ {
				if signum(leave[i]-leave[j]) != signum(enter[i]-enter[j]) {
					t.Fatalf("dir=%v edges %d and %d port order reversed", dir, i, j)
				}
			}
		}
	}

	// Straight across group border gap.
	for _, dir := range [2]Dir{DirTB, DirLR} {
		nodes := []CNode{testGroup(100), testGroup(101)}
		var from, to []int
		for i := 0; i < 3; i++ {
			id := len(nodes)
			nodes = append(nodes, NewCNode(60.0, 30.0, 0))
			from = append(from, id)
		}
		for i := 0; i < 5; i++ {
			id := len(nodes)
			nodes = append(nodes, NewCNode(60.0, 30.0, 1))
			to = append(to, id)
		}
		for i := range nodes {
			if nodes[i].IsGroup {
				continue
			}
			nodes[i].Seq = i
			nodes[i].Span = min(nodes[i].W, nodes[i].H) - 8.0
		}
		var edges []CEdge
		for _, b := range to {
			for _, a := range from {
				edges = append(edges, testEdge(a, b, 40.0, 16.0))
			}
		}
		CompoundLayout(nodes, edges, dir, opt)
		across := 1
		if dir == DirTB {
			across = 0
		}
		for i := range edges {
			e := &edges[i]
			last := len(e.Route) - 3
			k := 0
			for k < last && !onBorder(&nodes[1], e.Route[k], e.Route[k+1]) {
				k += 3
			}
			if k >= last {
				t.Fatalf("dir=%v edge %d enters", dir, i)
			}
			assertClose(t, e.Route[k+across], e.Route[last+across], 1e-4, "enters straight")
			k = last
			for k > 0 && !onBorder(&nodes[0], e.Route[k], e.Route[k+1]) {
				k -= 3
			}
			if k <= 0 {
				t.Fatalf("dir=%v edge %d leaves", dir, i)
			}
			assertClose(t, e.Route[k+across], e.Route[across], 1e-4, "leaves straight")
		}
	}

	// Straight when ends are less than a twin apart.
	{
		nodes := []CNode{testGroup(100), NewCNode(48.0, 48.0, 0), NewCNode(70.0, 66.0, 0), NewCNode(48.0, 48.0, -1)}
		for i := 1; i < len(nodes); i++ {
			nodes[i].Seq = i
		}
		nodes[1].Span = 24.0
		nodes[2].Span = 0.995
		nodes[3].Span = 24.0
		edges := []CEdge{testEdge(1, 2, 40.0, 16.0), plainEdge(2, 3), plainEdge(3, 2)}
		CompoundLayout(nodes, edges, DirTB, opt)
		for _, e := range edges[1:] {
			var xs []float64
			for k := 0; k < len(e.Route); k += 3 {
				xs = append(xs, e.Route[k])
			}
			lo := min(xs[0], xs[len(xs)-1])
			hi := max(xs[0], xs[len(xs)-1])
			for _, x := range xs {
				if x < lo-1.0 || x > hi+1.0 {
					t.Fatalf("route x=%v outside [%v, %v]", x, lo, hi)
				}
			}
		}
	}

	// Edge into a group runs straight when only bends need to move.
	{
		nodes := []CNode{testGroup(100), testGroup(101)}
		leaf := func(parent int32) int {
			v := len(nodes)
			n := NewCNode(54.0, 48.0, parent)
			n.Seq = v
			n.Span = 24.0
			nodes = append(nodes, n)
			return v
		}
		a1, a2, a3, b1, b2, c, d := leaf(0), leaf(0), leaf(0), leaf(1), leaf(1), leaf(-1), leaf(-1)
		edges := []CEdge{
			plainEdge(a1, a2),
			plainEdge(a1, a3),
			plainEdge(b1, b2),
			plainEdge(a2, b1),
			plainEdge(a3, b1),
			plainEdge(b2, a1),
			plainEdge(c, 0),
			plainEdge(c, 1),
			plainEdge(0, d),
			plainEdge(1, d),
		}
		CompoundLayout(nodes, edges, DirTB, opt)
		route := edges[7].Route
		x := route[len(route)-3]
		for k := 0; k < len(route); k += 3 {
			if route[k+1] > nodes[c].Y+nodes[c].H/2.0+24.0 {
				assertClose(t, route[k], x, 1e-4, "straight into group")
			}
		}
	}

	// Row of 3 groups ordered as one drawing -> 0 crossings.
	{
		nodes := []CNode{testGroup(100), testGroup(101), testGroup(102)}
		stage := func(g int32) []int {
			out := make([]int, 5)
			for i := 0; i < 5; i++ {
				v := len(nodes)
				n := NewCNode(80.0, 40.0, g)
				n.Seq = v + 1
				nodes = append(nodes, n)
				out[i] = v
			}
			return out
		}
		a := stage(0)
		b := stage(1)
		c := stage(2)
		var edges []CEdge
		for i, j := range [5]int{4, 2, 0, 3, 1} {
			edges = append(edges, plainEdge(a[i], b[j]))
		}
		for i, j := range [5]int{1, 3, 0, 4, 2} {
			edges = append(edges, plainEdge(b[i], c[j]))
		}
		CompoundLayout(nodes, edges, DirLR, opt)
		if got := RouteCrossings(nodes, edges, RouteStyleStraight); got != 0 {
			t.Fatalf("expected 0 crossings across 3 groups, got %d", got)
		}
	}

	// Cyclic group containment survives without infinite recursion.
	{
		a := NewCNode(0.0, 0.0, 1)
		b := NewCNode(0.0, 0.0, 0)
		a.IsGroup = true
		b.IsGroup = true
		leaf := NewCNode(40.0, 40.0, 0)
		nodes := []CNode{a, b, leaf, NewCNode(40.0, 40.0, -1)}
		edges := []CEdge{plainEdge(2, 3)}
		size := CompoundLayout(nodes, edges, DirTB, opt)
		if !isFinite(size.Width) {
			t.Fatalf("expected finite width")
		}
		if len(edges[0].Route) < 6 {
			t.Fatalf("expected route len >= 6")
		}
	}
}

func TestWrapComponentsFoldsDisconnectedNodesToFitWidth(t *testing.T) {
	nodes := make([]CNode, 6)
	for i := range nodes {
		nodes[i] = NewCNode(100.0, 40.0, -1)
		nodes[i].Seq = i
	}
	var edges []CEdge
	natural := CompoundLayout(nodes, edges, DirTB, baseOptions())
	if natural.Width <= 500.0 {
		t.Fatalf("expected natural width > 500, got %v", natural.Width)
	}
	size, ok := WrapComponents(nodes, edges, 280.0, 30.0)
	if !ok {
		t.Fatalf("expected WrapComponents to wrap")
	}
	if size.Width > 280.0 {
		t.Fatalf("expected wrapped width <= 280, got %v", size.Width)
	}
	if size.Height <= natural.Height {
		t.Fatalf("expected wrapped height > natural height (%v <= %v)", size.Height, natural.Height)
	}

	// Single connected component does not wrap.
	single := []CNode{NewCNode(100.0, 40.0, -1), NewCNode(100.0, 40.0, -1)}
	singleEdges := []CEdge{plainEdge(0, 1)}
	CompoundLayout(single, singleEdges, DirTB, baseOptions())
	if _, ok := WrapComponents(single, singleEdges, 50.0, 20.0); ok {
		t.Fatalf("expected single component not to wrap")
	}
}

func TestHelpersAndUtilities(t *testing.T) {
	if Direction("TB") != DirTB || Direction("BT") != DirBT || Direction("LR") != DirLR || Direction("RL") != DirRL || Direction("") != DirTB || Direction("unknown") != DirTB {
		t.Fatalf("Direction mapping mismatch")
	}
	if !DirTB.IsVertical() || !DirBT.IsVertical() || DirLR.IsVertical() || DirRL.IsVertical() {
		t.Fatalf("IsVertical mismatch")
	}
	if DirTB.IsFlipped() || !DirBT.IsFlipped() || DirLR.IsFlipped() || !DirRL.IsFlipped() {
		t.Fatalf("IsFlipped mismatch")
	}
	lr := DirLR
	nodes := []CNode{
		{IsGroup: true, Parent: -1, Dir: &lr},
		NewCNode(40, 40, 0),
		NewCNode(40, 40, -1),
	}
	InheritCrossedDirections(nodes, [][2]int{{1, 2}})
	if nodes[0].Dir != nil {
		t.Fatalf("expected crossed group direction to be cleared")
	}

	sn := []CNode{NewCNode(40, 40, -1), NewCNode(40, 40, -1)}
	se := []CEdge{testEdge(0, 1, 20, 10)}
	CompoundLayout(sn, se, DirTB, baseOptions())
	x0, y0 := sn[0].X, sn[0].Y
	lx0, ly0 := se[0].LabelX, se[0].LabelY
	rx0, ry0 := se[0].Route[0], se[0].Route[1]
	ShiftLayout(sn, se, 15.0, -7.5)
	assertClose(t, sn[0].X, x0+15.0, 1e-9, "shift node x")
	assertClose(t, sn[0].Y, y0-7.5, 1e-9, "shift node y")
	assertClose(t, se[0].LabelX, lx0+15.0, 1e-9, "shift label x")
	assertClose(t, se[0].LabelY, ly0-7.5, 1e-9, "shift label y")
	assertClose(t, se[0].Route[0], rx0+15.0, 1e-9, "shift route x")
	assertClose(t, se[0].Route[1], ry0-7.5, 1e-9, "shift route y")
}

func TestLaneLayoutAcrossDirectionsAndHandoffs(t *testing.T) {
	opt := baseOptions()
	for _, dir := range allDirs {
		// Groups listed last-declared first (matching pele convention).
		laneB := NewCNode(0, 0, -1)
		laneB.IsGroup = true
		laneB.MinW = 120.0
		laneA := NewCNode(0, 0, -1)
		laneA.IsGroup = true
		laneA.MinW = 120.0
		subG := NewCNode(0, 0, 1) // inside laneA
		subG.IsGroup = true
		subG.PadX = 12.0
		subG.PadTop = 24.0
		subG.PadBottom = 12.0

		nodes := []CNode{
			laneB,               // 0
			laneA,               // 1
			subG,                // 2
			NewCNode(80, 40, 2), // 3 in subG (laneA)
			NewCNode(80, 40, 1), // 4 in laneA
			NewCNode(80, 40, 0), // 5 in laneB
			NewCNode(80, 40, 0), // 6 in laneB
		}
		edges := []CEdge{
			plainEdge(3, 4),
			testEdge(3, 5, 40.0, 18.0), // handoff laneA -> laneB with label
			plainEdge(5, 6),
			plainEdge(6, 4), // back handoff laneB -> laneA
		}
		pad := 24.0
		res := LaneLayout(nodes, edges, dir, opt, &pad)
		if !isFinite(res.Width) || !isFinite(res.Height) || res.Width <= 0 || res.Height <= 0 {
			t.Fatalf("dir=%v invalid size %+v", dir, res)
		}
		// Both lanes should have equal extent along the flow and stay within bounds.
		for _, li := range [2]int{0, 1} {
			ln := &nodes[li]
			if !isFinite(ln.X) || !isFinite(ln.Y) || ln.W <= 0 || ln.H <= 0 {
				t.Fatalf("dir=%v invalid lane %d: %+v", dir, li, ln)
			}
			if ln.X-ln.W/2.0 < -0.5 || ln.Y-ln.H/2.0 < -0.5 || ln.X+ln.W/2.0 > res.Width+0.5 || ln.Y+ln.H/2.0 > res.Height+0.5 {
				t.Fatalf("dir=%v lane %d out of bounds: %+v in %+v", dir, li, ln, res)
			}
		}
		// Each leaf stays inside its lane.
		for _, idx := range [4]int{3, 4, 5, 6} {
			leaf := &nodes[idx]
			laneIdx := 1
			if idx >= 5 {
				laneIdx = 0
			}
			ln := &nodes[laneIdx]
			if math.Abs(leaf.X-ln.X)+leaf.W/2.0 > ln.W/2.0+0.5 || math.Abs(leaf.Y-ln.Y)+leaf.H/2.0 > ln.H/2.0+0.5 {
				t.Fatalf("dir=%v leaf %d outside lane %d", dir, idx, laneIdx)
			}
		}
		// Sub-group encloses its member node 3.
		if math.Abs(nodes[3].X-nodes[2].X)+nodes[3].W/2.0 > nodes[2].W/2.0+0.5 || math.Abs(nodes[3].Y-nodes[2].Y)+nodes[3].H/2.0 > nodes[2].H/2.0+0.5 {
			t.Fatalf("dir=%v node 3 outside subgroup", dir)
		}
		// All edges have valid finite routes.
		for ei, e := range edges {
			if len(e.Route) < 6 || len(e.Route)%3 != 0 {
				t.Fatalf("dir=%v edge %d invalid route len %d", dir, ei, len(e.Route))
			}
			for _, v := range e.Route {
				if !isFinite(v) {
					t.Fatalf("dir=%v edge %d non-finite coord", dir, ei)
				}
			}
		}
	}

	// Empty graph returns zero dimensions.
	emptyRes := LaneLayout(nil, nil, DirTB, opt, nil)
	if emptyRes.Width != 0 || emptyRes.Height != 0 {
		t.Fatalf("expected zero size for empty lane layout, got %+v", emptyRes)
	}

	// Lane layout with blocked direct handoff (forces around-margin routing), parallel edges, group edge, and nil lanePad.
	{
		laneC := NewCNode(0, 0, -1)
		laneC.IsGroup = true
		laneB := NewCNode(0, 0, -1)
		laneB.IsGroup = true
		laneA := NewCNode(0, 0, -1)
		laneA.IsGroup = true
		emptyGroup := NewCNode(60, 30, 2)
		emptyGroup.IsGroup = true

		nodes := []CNode{
			laneC,               // 0
			laneB,               // 1
			laneA,               // 2
			NewCNode(80, 40, 2), // 3 in laneA rank 0
			NewCNode(80, 40, 2), // 4 in laneA rank 1
			NewCNode(80, 40, 2), // 5 in laneA rank 2
			NewCNode(80, 40, 1), // 6 in laneB rank 0 (blocks corner)
			NewCNode(80, 40, 1), // 7 in laneB rank 1 (blocks corner)
			NewCNode(80, 40, 0), // 8 in laneC rank 2
			emptyGroup,          // 9 empty group in laneA
		}
		edges := []CEdge{
			plainEdge(3, 4),
			plainEdge(4, 5),
			plainEdge(3, 6),
			plainEdge(6, 7),
			plainEdge(7, 8),
			plainEdge(3, 8), // long handoff across blocked middle lane
			plainEdge(4, 5), // parallel edge triggers step=2
			plainEdge(2, 8), // edge starting at lane group -> border route
			plainEdge(5, 9), // edge to empty group
		}
		res := LaneLayout(nodes, edges, DirLR, opt, nil)
		if !isFinite(res.Width) || !isFinite(res.Height) || res.Width <= 0 || res.Height <= 0 {
			t.Fatalf("complex lane layout invalid size: %+v", res)
		}
		for ei, e := range edges {
			if len(e.Route) < 6 || len(e.Route)%3 != 0 {
				t.Fatalf("complex lane edge %d invalid route len %d", ei, len(e.Route))
			}
			for _, v := range e.Route {
				if !isFinite(v) {
					t.Fatalf("complex lane edge %d non-finite coord", ei)
				}
			}
		}
	}

	// StyleOf & Ease & Orient & Rank direct coverage.
	{
		o := DefaultLayeredOptions()
		if StyleOf(o) != RouteStyleSmooth || StyleOf(o) != RouteStyleCurved {
			t.Fatalf("expected default StyleOf to be Smooth/Curved")
		}
		o.Straight = true
		if StyleOf(o) != RouteStyleStraight || StyleOf(o) != RouteStyleLinear {
			t.Fatalf("expected Straight StyleOf to be Straight/Linear")
		}
		o.Tracks = true
		if StyleOf(o) != RouteStyleOrtho || StyleOf(o) != RouteStyleStepped {
			t.Fatalf("expected Tracks StyleOf to be Ortho/Stepped")
		}
		assertClose(t, Ease(0.0, 10.0), 0.5, 1e-9, "ease zero across")
		assertClose(t, Ease(1000.0, 1.0), 0.25, 1e-9, "ease clamp low")
		assertClose(t, Ease(100.0, 10.0), 0.4, 1e-9, "ease mid")

		ln := []LNode{NewLNode(40, 40, KindNode), NewLNode(40, 40, KindNode), NewLNode(40, 40, KindNode)}
		le := []LEdge{NewLEdge(0, 1, 1, 0, 0), NewLEdge(1, 2, 1, 0, 0), NewLEdge(2, 0, 1, 0, 0)}
		Orient(ln, le)
		if !le[2].Reversed || le[0].Reversed || le[1].Reversed {
			t.Fatalf("expected cycle closing edge 2->0 to be reversed, got %+v", le)
		}
		Rank(ln, le, 1)
		if ln[0].Rank != 0 || ln[1].Rank != 1 || ln[2].Rank != 2 {
			t.Fatalf("unexpected ranks: %d, %d, %d", ln[0].Rank, ln[1].Rank, ln[2].Rank)
		}
	}
}
