package layout

import "math"

type componentPart struct {
	nodes  []int
	edges  []int
	left   float64
	top    float64
	right  float64
	bottom float64
}

func newComponentPart() *componentPart {
	return &componentPart{
		left:   math.Inf(1),
		top:    math.Inf(1),
		right:  math.Inf(-1),
		bottom: math.Inf(-1),
	}
}

func (p *componentPart) include(x, y, w, h float64) {
	p.left = min(p.left, x-w/2.0)
	p.top = min(p.top, y-h/2.0)
	p.right = max(p.right, x+w/2.0)
	p.bottom = max(p.bottom, y+h/2.0)
}

// WrapComponents moves disconnected parts into rows without changing the layout inside a part.
// Returns the new bounding size and true if wrapping reduced the total width.
func WrapComponents(nodes []CNode, edges []CEdge, width, gap float64) (CompoundResult, bool) {
	parent := make([]int, len(nodes))
	for i := range parent {
		parent[i] = i
	}
	root := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	for i := range nodes {
		if nodes[i].Parent >= 0 {
			ra := root(i)
			rb := root(int(nodes[i].Parent))
			parent[ra] = rb
		}
	}
	for i := range edges {
		ra := root(edges[i].Src)
		rb := root(edges[i].Dst)
		parent[ra] = rb
	}

	partsMap := make(map[int]*componentPart)
	var partsOrder []*componentPart
	for i := range nodes {
		id := root(i)
		part, ok := partsMap[id]
		if !ok {
			part = newComponentPart()
			partsMap[id] = part
			partsOrder = append(partsOrder, part)
		}
		part.nodes = append(part.nodes, i)
		part.include(nodes[i].X, nodes[i].Y, nodes[i].W, nodes[i].H)
	}
	if len(partsOrder) < 2 {
		return CompoundResult{}, false
	}
	for ei := range edges {
		e := &edges[ei]
		id := root(e.Src)
		part := partsMap[id]
		part.edges = append(part.edges, ei)
		for i := 0; i+1 < len(e.Route); i += 3 {
			part.include(e.Route[i], e.Route[i+1], 0.0, 0.0)
		}
		if e.LabelW > 0.0 {
			part.include(e.LabelX, e.LabelY, e.LabelW, e.LabelH)
		}
	}

	x := 0.0
	y := 0.0
	rowHeight := 0.0
	right := 0.0
	from := math.Inf(1)
	to := math.Inf(-1)
	shifts := make([][2]float64, 0, len(partsOrder))
	for _, part := range partsOrder {
		w := part.right - part.left
		h := part.bottom - part.top
		if x > 0.0 && x+w > width {
			y += rowHeight + gap
			x = 0.0
			rowHeight = 0.0
		}
		shifts = append(shifts, [2]float64{x - part.left, y - part.top})
		from = min(from, part.left)
		to = max(to, part.right)
		right = max(right, x+w)
		rowHeight = max(rowHeight, h)
		x += w + gap
	}
	if right >= to-from {
		return CompoundResult{}, false
	}
	for idx, part := range partsOrder {
		ox, oy := shifts[idx][0], shifts[idx][1]
		for _, ni := range part.nodes {
			nodes[ni].X += ox
			nodes[ni].Y += oy
		}
		for _, ei := range part.edges {
			e := &edges[ei]
			for k := 0; k+1 < len(e.Route); k += 3 {
				e.Route[k] += ox
				e.Route[k+1] += oy
			}
			e.LabelX += ox
			e.LabelY += oy
		}
	}
	return CompoundResult{
		Width:  right,
		Height: y + rowHeight,
	}, true
}
