package engine

type gridNode struct {
	x, z        int16
	g, f, turns int16
}

// Prefer straighter routes, then continue along the current run when
// costs tie. The Manhattan estimate remains the primary priority.
func (n gridNode) before(o gridNode) bool {
	return n.f < o.f || n.f == o.f && (n.turns < o.turns || n.turns == o.turns && n.g > o.g)
}

func iabs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// FindPath computes a shortest 4-directional path on a size x size grid using A*,
// respecting blocked water canal tiles and building footprints while routing across
// the Stone Arch Bridge. Uses zero-allocation stack buffers for grids up to 16x16.
func FindPath(size int, walkable func(x, z int) bool, sx, sz, gx, gz int) [][2]int {
	return pathTo(size, walkable, sx, sz, gx, gz, false)
}

func pathTo(size int, walkable func(x, z int) bool, sx, sz, gx, gz int, approach bool) [][2]int {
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

	// Approach a blocked destination from the reachable side.
	blockedGoal := !walkable(gx, gz)
	approach = approach || blockedGoal

	total := size * size
	var gStack [256]int16
	var pStack [256]int16
	var cStack [256]bool
	var hStack [512]gridNode

	var gScore []int16
	var parent []int16
	var closed []bool
	var open []gridNode

	if total <= len(gStack) {
		gScore = gStack[:total]
		parent = pStack[:total]
		closed = cStack[:total]
		open = hStack[:0]
	} else {
		gScore = make([]int16, total)
		parent = make([]int16, total)
		closed = make([]bool, total)
		open = make([]gridNode, 0, total)
	}
	for i := range gScore {
		gScore[i] = 1<<14 - 1
		parent[i] = -1
	}

	startIdx := sz*size + sx
	goalIdx := gz*size + gx
	gScore[startIdx] = 0

	pushHeap := func(node gridNode) {
		open = append(open, node)
		i := len(open) - 1
		for i > 0 {
			p := (i - 1) >> 1
			if !open[i].before(open[p]) {
				break
			}
			open[p], open[i] = open[i], open[p]
			i = p
		}
	}
	popHeap := func() gridNode {
		top := open[0]
		last := len(open) - 1
		open[0] = open[last]
		open = open[:last]
		i := 0
		for {
			l := (i << 1) + 1
			if l >= last {
				break
			}
			best := l
			if r := l + 1; r < last && open[r].before(open[l]) {
				best = r
			}
			if !open[best].before(open[i]) {
				break
			}
			open[i], open[best] = open[best], open[i]
			i = best
		}
		return top
	}

	pushHeap(gridNode{x: int16(sx), z: int16(sz), g: 0, f: int16(iabs(gx-sx) + iabs(gz-sz))})

	dirs := [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}

	best := startIdx
	for len(open) > 0 {
		cur := popHeap()
		cx, cz := int(cur.x), int(cur.z)
		ci := cz*size + cx
		if closed[ci] {
			continue
		}
		closed[ci] = true
		if ci == goalIdx {
			best = ci
			break
		}
		if approach {
			current := iabs(cx-gx) + iabs(cz-gz)
			// All neighbors have h=1. The first one popped minimizes g,
			// and a blocked goal cannot be approached any closer.
			if blockedGoal && current == 1 {
				best = ci
				break
			}
			dist := iabs(best%size-gx) + iabs(best/size-gz)
			if current < dist || current == dist && cur.g < gScore[best] {
				best = ci
			}
		}

		for _, d := range dirs {
			nx, nz := cx+d[0], cz+d[1]
			if nx < 0 || nx >= size || nz < 0 || nz >= size {
				continue
			}
			ni := nz*size + nx
			ng := cur.g + 1
			if closed[ni] || ng >= gScore[ni] {
				continue
			}
			// A discovered tile is known to be traversable. Close walls on
			// first contact so their footprints are never tested twice.
			if parent[ni] < 0 && !walkable(nx, nz) {
				closed[ni] = true
				continue
			}
			gScore[ni] = ng
			parent[ni] = int16(ci)
			h := int16(iabs(gx-nx) + iabs(gz-nz))
			turns := cur.turns
			if ci != startIdx && ci-int(parent[ci]) != ni-ci {
				turns++
			}
			pushHeap(gridNode{x: int16(nx), z: int16(nz), g: ng, f: ng + h, turns: turns})
		}
	}
	if best != goalIdx && !approach {
		return nil
	}
	out := make([][2]int, int(gScore[best])+1)
	for i := len(out) - 1; i >= 0; i-- {
		out[i] = [2]int{best % size, best / size}
		best = int(parent[best])
	}
	return out
}
