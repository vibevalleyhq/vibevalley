package layout

import "math"

// Dir specifies the flow direction of a diagram or compound group.
type Dir uint8

const (
	DirTB Dir = iota
	DirBT
	DirLR
	DirRL
)

// IsVertical reports whether the direction runs vertically (TB or BT).
func (d Dir) IsVertical() bool {
	return d == DirTB || d == DirBT
}

// IsFlipped reports whether the direction runs opposite to standard screen axes (BT or RL).
func (d Dir) IsFlipped() bool {
	return d == DirBT || d == DirRL
}

// Direction returns the direction named by dir, defaulting to DirTB for anything else.
func Direction(dir string) Dir {
	switch dir {
	case "BT":
		return DirBT
	case "LR":
		return DirLR
	case "RL":
		return DirRL
	default:
		return DirTB
	}
}

// CNode represents a node or group in a compound graph.
type CNode struct {
	W, H      float64
	Parent    int32
	IsGroup   bool
	Dir       *Dir
	PadX      float64
	PadTop    float64
	PadBottom float64
	MinW      float64
	// Seq is declaration order; a group takes the smallest value among its members.
	Seq int
	// Span is how much of a side its edges may spread along, measured across the flow; 0 keeps them at its middle.
	Span float64
	X, Y float64
}

// CEdge represents an edge in a compound graph.
type CEdge struct {
	Src, Dst int
	MinLen   int32
	LabelW   float64
	LabelH   float64
	// Route stores x, y, axis triples; axis is 0 where the edge runs vertically into the point, 1 horizontally.
	Route  []float64
	LabelX float64
	LabelY float64
}

// CompoundResult holds the overall bounding dimensions of a compound or lane layout.
type CompoundResult struct {
	Width  float64
	Height float64
}

// InheritCrossedDirections clears explicit directions on groups crossed by edges so they inherit their parent's direction.
func InheritCrossedDirections(nodes []CNode, ends [][2]int) {
	ancestors := func(i int) map[int]struct{} {
		set := make(map[int]struct{})
		p := nodes[i].Parent
		for p >= 0 {
			pu := int(p)
			if _, exists := set[pu]; exists {
				break
			}
			set[pu] = struct{}{}
			p = nodes[pu].Parent
		}
		return set
	}
	for _, end := range ends {
		src, dst := end[0], end[1]
		if src == dst || src < 0 || dst < 0 || src >= len(nodes) || dst >= len(nodes) {
			continue
		}
		a := ancestors(src)
		b := ancestors(dst)
		for g := range a {
			if _, ok := b[g]; !ok {
				nodes[g].Dir = nil
			}
		}
		for g := range b {
			if _, ok := a[g]; !ok {
				nodes[g].Dir = nil
			}
		}
	}
}

// ShiftLayout translates all node coordinates, edge routes, and edge labels by (ox, oy).
func ShiftLayout(nodes []CNode, edges []CEdge, ox, oy float64) {
	for i := range nodes {
		nodes[i].X += ox
		nodes[i].Y += oy
	}
	for i := range edges {
		e := &edges[i]
		for k := 0; k+1 < len(e.Route); k += 3 {
			e.Route[k] += ox
			e.Route[k+1] += oy
		}
		e.LabelX += ox
		e.LabelY += oy
	}
}

// NewCNode constructs a leaf CNode with the given dimensions and parent index (-1 for root).
func NewCNode(w, h float64, parent int32) CNode {
	return CNode{
		W:      w,
		H:      h,
		Parent: parent,
	}
}

// NewCEdge constructs a CEdge between src and dst.
func NewCEdge(src, dst int, minlen int32, labelW, labelH float64) CEdge {
	return CEdge{
		Src:    src,
		Dst:    dst,
		MinLen: minlen,
		LabelW: labelW,
		LabelH: labelH,
	}
}

type side uint8

const (
	sideTop side = iota
	sideRight
	sideBottom
	sideLeft
)

func (s side) opposite() side {
	switch s {
	case sideTop:
		return sideBottom
	case sideRight:
		return sideLeft
	case sideBottom:
		return sideTop
	default:
		return sideRight
	}
}

func startSide(dir Dir) side {
	switch dir {
	case DirTB:
		return sideTop
	case DirBT:
		return sideBottom
	case DirLR:
		return sideLeft
	default:
		return sideRight
	}
}

type portEdge struct {
	e     int
	inner int
	out   bool
	side  side
	hint  float64
	px    float64
	py    float64
	route []float64
}

type levelEdge struct {
	e int
	a int
	b int
}

type level struct {
	id     int32
	dir    Dir
	items  []int
	edges  []levelEdge
	ports  []portEdge
	portOf map[int]int
	routes map[int][]float64
	x      float64
	y      float64
}

func newLevel(id int32, dir Dir) level {
	return level{
		id:     id,
		dir:    dir,
		portOf: make(map[int]int),
		routes: make(map[int][]float64),
	}
}

type layoutSnapshot struct {
	nodes  []float64
	routes [][]float64
	labels []float64
	levels []float64
	total  CompoundResult
}

func takeSnapshot(nodes []CNode, edges []CEdge, levels []level, total CompoundResult) layoutSnapshot {
	at := make([]float64, 0, len(nodes)*4)
	for i := range nodes {
		c := &nodes[i]
		at = append(at, c.X, c.Y, c.W, c.H)
	}
	labels := make([]float64, 0, len(edges)*2)
	routes := make([][]float64, len(edges))
	for i := range edges {
		e := &edges[i]
		labels = append(labels, e.LabelX, e.LabelY)
		if e.Route != nil {
			cp := make([]float64, len(e.Route))
			copy(cp, e.Route)
			routes[i] = cp
		}
	}
	var places []float64
	for i := range levels {
		lv := &levels[i]
		places = append(places, lv.x, lv.y)
		for j := range lv.ports {
			places = append(places, lv.ports[j].px, lv.ports[j].py)
		}
	}
	return layoutSnapshot{
		nodes:  at,
		routes: routes,
		labels: labels,
		levels: places,
		total:  total,
	}
}

func restoreSnapshot(s layoutSnapshot, nodes []CNode, edges []CEdge, levels []level) CompoundResult {
	for i := range nodes {
		c := &nodes[i]
		c.X = s.nodes[4*i]
		c.Y = s.nodes[4*i+1]
		c.W = s.nodes[4*i+2]
		c.H = s.nodes[4*i+3]
	}
	for i := range edges {
		e := &edges[i]
		e.Route = s.routes[i]
		e.LabelX = s.labels[2*i]
		e.LabelY = s.labels[2*i+1]
	}
	k := 0
	for i := range levels {
		lv := &levels[i]
		lv.x = s.levels[k]
		lv.y = s.levels[k+1]
		k += 2
		for j := range lv.ports {
			lv.ports[j].px = s.levels[k]
			lv.ports[j].py = s.levels[k+1]
			k += 2
		}
	}
	return s.total
}

type flatGuide struct {
	ledgeOf []int32
	ledges  []LEdge
	last    []int32
}

type cachedLayout struct {
	given  []float64
	lnodes []LNode
	ledges []LEdge
	size   LayeredResult
}

func sameF64Bits(a, b float64) bool {
	return (math.IsNaN(a) && math.IsNaN(b)) || math.Float64bits(a) == math.Float64bits(b)
}

func endpointBelow(item int, e *CEdge, out bool) bool {
	if out {
		return e.Src != item
	}
	return e.Dst != item
}
