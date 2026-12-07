package layout

import (
	"cmp"
	"math"
)

const (
	inLine = 0.5
	twin   = 1.0
)

// Kind identifies the role of a node in a layered graph.
type Kind uint8

const (
	KindNode Kind = iota
	KindDummy
	KindLabel
	KindStartPort
	KindEndPort
)

func (k Kind) isDummy() bool {
	return k == KindDummy || k == KindLabel
}

// LNode represents a node in a single layered graph.
type LNode struct {
	W, H float64
	Kind Kind
	Pin  int32
	// Hint is the port's cross-flow destination; NaN if unknown. Fully hinted port ranks keep this order.
	Hint float64
	// Key is the initial cross-flow position; NaN if unknown. Used only when every node in a rank has one.
	Key float64
	// Span is how much of the side that edges meet may be shared out between them; 0 keeps them all at its middle.
	Span float64
	X, Y float64
	Rank int
}

// LEdge represents a directed edge in a single layered graph.
type LEdge struct {
	Tail, Head int
	MinLen     int32
	LabelW     float64
	LabelH     float64
	TailDX     float64
	HeadDX     float64
	// TailFixed / HeadFixed mark ends held where their offset puts them, taking no part in sharing out a node's side.
	TailFixed bool
	HeadFixed bool
	Reversed  bool
	Points    []float64
	LabelX    float64
	LabelY    float64
}

// Groups defines hierarchical group membership for nodes during crossing reduction.
type Groups struct {
	Of     []int32
	Parent []int32
}

// LayeredOptions configures layered layout spacing and routing behavior.
type LayeredOptions struct {
	NodeSep   float64
	EdgeSep   float64
	RankSep   float64
	PortSep   float64
	Tracks    bool
	Straight  bool
	Apart     bool
	HeadRoom  float64
	Groups    *Groups
	OrderOnly bool
}

// DefaultLayeredOptions returns the default options for layered layout.
func DefaultLayeredOptions() LayeredOptions {
	return LayeredOptions{
		NodeSep:   50.0,
		EdgeSep:   20.0,
		RankSep:   50.0,
		PortSep:   20.0,
		Tracks:    false,
		Straight:  false,
		Apart:     false,
		HeadRoom:  0.0,
		Groups:    nil,
		OrderOnly: false,
	}
}

// LayeredResult holds the bounding dimensions and optional crossing counts of a layered layout.
type LayeredResult struct {
	Width     float64
	Height    float64
	Crossings *int
	Declared  *int
}

// NewLNode constructs an LNode with NaN Hint and Key.
func NewLNode(w, h float64, kind Kind) LNode {
	return LNode{
		W:    w,
		H:    h,
		Kind: kind,
		Hint: math.NaN(),
		Key:  math.NaN(),
	}
}

// NewLEdge constructs an LEdge.
func NewLEdge(tail, head int, minlen int32, labelW, labelH float64) LEdge {
	return LEdge{
		Tail:   tail,
		Head:   head,
		MinLen: minlen,
		LabelW: labelW,
		LabelH: labelH,
	}
}

type endKind uint8

const (
	endHeld endKind = iota
	endLeaves
	endArrives
)

type pieces struct {
	from   []float64
	to     []float64
	rank   []int
	lower  []int32
	track  []int32
	levels []int32
	wide   []uint8
}

type layeredGraph struct {
	n           int
	real        int
	maxRank     int
	w           []float64
	kind        []Kind
	rank        []int
	ef          []int
	et          []int
	efd         []float64
	etd         []float64
	succStart   []int
	succE       []int
	predStart   []int
	predE       []int
	layerStart  []int
	order       []int
	pos         []int32
	offsets     bool
	fixed       []bool
	grp         []int32
	groupParent []int32
}

func setPositions(g *layeredGraph) {
	for r := 0; r <= g.maxRank; r++ {
		s := g.layerStart[r]
		end := g.layerStart[r+1]
		for i := s; i < end; i++ {
			g.pos[g.order[i]] = int32(i - s)
		}
	}
}

func halfRoom(g *layeredGraph, opt *LayeredOptions, v int) float64 {
	sep := opt.EdgeSep
	if g.kind[v] == KindNode {
		sep = opt.NodeSep
	}
	return g.w[v]/2.0 + sep/2.0
}

func emptyRanks(g *layeredGraph) []bool {
	empty := make([]bool, g.maxRank+1)
	anyEmpty := false
	for r := 1; r < g.maxRank; r++ {
		only := g.layerStart[r+1] > g.layerStart[r]
		for i := g.layerStart[r]; i < g.layerStart[r+1]; i++ {
			if !only {
				break
			}
			if g.kind[g.order[i]] != KindDummy {
				only = false
			}
		}
		if only {
			empty[r] = true
			anyEmpty = true
		}
	}
	if anyEmpty {
		return empty
	}
	return nil
}

// totalCmp matches Rust's f64::total_cmp IEEE 754 total ordering.
func totalCmp(a, b float64) int {
	left := int64(math.Float64bits(a))
	right := int64(math.Float64bits(b))
	left ^= int64(uint64(left>>63) >> 1)
	right ^= int64(uint64(right>>63) >> 1)
	return cmp.Compare(left, right)
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func absDiffInt(a, b int) int {
	if a >= b {
		return a - b
	}
	return b - a
}
