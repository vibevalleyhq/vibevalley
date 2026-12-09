package engine

import "container/heap"

type gridNode struct {
	x, z int
	g, f int
	idx  int
}

type nodeHeap []*gridNode

func (h nodeHeap) Len() int           { return len(h) }
func (h nodeHeap) Less(i, j int) bool { return h[i].f < h[j].f }
func (h nodeHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].idx = i
	h[j].idx = j
}
func (h *nodeHeap) Push(x any) {
	n := x.(*gridNode)
	n.idx = len(*h)
	*h = append(*h, n)
}
func (h *nodeHeap) Pop() any {
	old := *h
	n := old[len(old)-1]
	*h = old[:len(old)-1]
	return n
}

func iabs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// FindPath computes a shortest 4-directional path on a size x size grid using A*,
// respecting blocked water canal tiles and building footprints while routing across
// the Stone Arch Bridge.
func FindPath(size int, walkable func(x, z int) bool, sx, sz, gx, gz int) [][2]int {
	if size <= 0 {
		return nil
	}
	clamp := func(v int) int {
		if v < 0 {
			return 0
		}
		if v >= size {
			return size - 1
		}
		return v
	}
	sx, sz = clamp(sx), clamp(sz)
	gx, gz = clamp(gx), clamp(gz)
	if sx == gx && sz == gz {
		return [][2]int{{gx, gz}}
	}

	// If goal itself is blocked (e.g. inside a building), nudge to nearest walkable neighbor.
	if !walkable(gx, gz) {
		found := false
		for r := 1; r <= 3 && !found; r++ {
			for dz := -r; dz <= r && !found; dz++ {
				for dx := -r; dx <= r && !found; dx++ {
					nx, nz := clamp(gx+dx), clamp(gz+dz)
					if walkable(nx, nz) {
						gx, gz = nx, nz
						found = true
					}
				}
			}
		}
		if !found {
			return nil
		}
	}

	total := size * size
	gScore := make([]int, total)
	parent := make([]int, total)
	closed := make([]bool, total)
	for i := range gScore {
		gScore[i] = 1 << 28
		parent[i] = -1
	}

	startIdx := sz*size + sx
	goalIdx := gz*size + gx
	gScore[startIdx] = 0

	open := &nodeHeap{}
	heap.Init(open)
	heap.Push(open, &gridNode{x: sx, z: sz, g: 0, f: iabs(gx-sx) + iabs(gz-sz)})

	dirs := [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}

	for open.Len() > 0 {
		cur := heap.Pop(open).(*gridNode)
		ci := cur.z*size + cur.x
		if closed[ci] {
			continue
		}
		closed[ci] = true
		if ci == goalIdx {
			var rev [][2]int
			for p := goalIdx; p >= 0; p = parent[p] {
				rev = append(rev, [2]int{p % size, p / size})
				if p == startIdx {
					break
				}
			}
			// Reverse into start -> goal order.
			for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
				rev[i], rev[j] = rev[j], rev[i]
			}
			return rev
		}

		for _, d := range dirs {
			nx, nz := cur.x+d[0], cur.z+d[1]
			if nx < 0 || nx >= size || nz < 0 || nz >= size {
				continue
			}
			ni := nz*size + nx
			if closed[ni] {
				continue
			}
			if ni != goalIdx && !walkable(nx, nz) {
				continue
			}
			ng := cur.g + 1
			if ng < gScore[ni] {
				gScore[ni] = ng
				parent[ni] = ci
				h := iabs(gx-nx) + iabs(gz-nz)
				heap.Push(open, &gridNode{x: nx, z: nz, g: ng, f: ng + h})
			}
		}
	}
	return nil
}
