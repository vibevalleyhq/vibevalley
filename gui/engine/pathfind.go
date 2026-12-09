package engine

type gridNode struct {
	x, z int16
	g, f int16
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
			if open[p].f <= open[i].f {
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
			if r := l + 1; r < last && open[r].f < open[l].f {
				best = r
			}
			if open[i].f <= open[best].f {
				break
			}
			open[i], open[best] = open[best], open[i]
			i = best
		}
		return top
	}

	pushHeap(gridNode{x: int16(sx), z: int16(sz), g: 0, f: int16(iabs(gx-sx) + iabs(gz-sz))})

	dirs := [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}

	for len(open) > 0 {
		cur := popHeap()
		cx, cz := int(cur.x), int(cur.z)
		ci := cz*size + cx
		if closed[ci] {
			continue
		}
		closed[ci] = true
		if ci == goalIdx {
			// Count path length first so we allocate exactly once.
			steps := 0
			for p := goalIdx; p >= 0; p = int(parent[p]) {
				steps++
				if p == startIdx {
					break
				}
			}
			out := make([][2]int, steps)
			idx := steps - 1
			for p := goalIdx; p >= 0 && idx >= 0; p = int(parent[p]) {
				out[idx] = [2]int{p % size, p / size}
				idx--
				if p == startIdx {
					break
				}
			}
			return out
		}

		for _, d := range dirs {
			nx, nz := cx+d[0], cz+d[1]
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
				parent[ni] = int16(ci)
				h := int16(iabs(gx-nx) + iabs(gz-nz))
				pushHeap(gridNode{x: int16(nx), z: int16(nz), g: ng, f: ng + h})
			}
		}
	}
	return nil
}
