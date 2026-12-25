package engine

import (
	"math"
	"slices"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

const helperStopDuration = 2.2

// Turn along the short arc, including the wrap between +π and -π.
func (h *Helper) turn(yaw, dt float32) {
	angle := float32(math.Remainder(float64(yaw-h.Yaw), 2*math.Pi))
	h.Yaw += math3d.Clamp(angle, -8*dt, 8*dt)
}

func (w *World) updateHelpers(dt float32) {
	for i := range w.Helpers {
		h := &w.Helpers[i]
		if h.PathIdx >= len(h.Path) {
			h.Stride = max(0, h.Stride-dt*6)
			if h.WaitTimer > 0 {
				h.turn(h.faceYaw, dt)
				h.WaitTimer -= dt
				if h.WaitTimer <= 0 {
					if !h.yielding {
						h.returning = !h.returning
					}
					w.assignHelperPath(h)
				}
			}
			continue
		}
		w.walk(h, dt)
	}
}

func (w *World) walk(h *Helper, dt float32) {
	// Keep a little speed into the last step so even a very short stop
	// completes in finite time. Consume the residual step after each node.
	h.Stride = min(1, h.Stride+dt*5)
	budget := h.Speed * h.Stride * dt
	turnTime := dt
	for h.PathIdx < len(h.Path) {
		step := h.Path[h.PathIdx]
		x, z := waypoint(step[0], step[1])
		dx, dz := x-h.X, z-h.Z
		dist := float32(math.Sqrt(float64(dx*dx + dz*dz)))
		last := h.PathIdx == len(h.Path)-1
		if dist < .0001 || !last && dist < .25 && w.canRound(h) {
			h.PathIdx++
			if last {
				h.WaitTimer = helperStopDuration
				if h.yielding {
					h.WaitTimer = 1 + float32(len(h.Path))/h.Speed
				}
			}
			continue
		}
		angle := float32(math.Atan2(float64(dx), float64(dz)))
		h.turn(angle, turnTime)
		turnTime = 0
		// Finish a reversal on the spot; the first step faces forward.
		if math.Cos(float64(angle-h.Yaw)) < 0 {
			h.Stride = max(0, h.Stride-12*dt)
			return
		}
		if last && dist < .26 {
			h.Stride = min(h.Stride, .2+3*dist)
			budget = min(budget, h.Speed*h.Stride*dt)
		}
		run := min(dist, budget)
		if run <= 0 {
			return
		}
		nextX, nextZ := h.X+dx*run/dist, h.Z+dz*run/dist
		if other := w.obstacle(h, nextX, nextZ); other != nil {
			h.Stride = max(0, h.Stride-12*dt)
			h.blocked += dt
			if h.blocked > .35 && (other.blocked > .15 || len(other.Path) == 0) {
				w.yieldTo(h, other)
			}
			return
		}
		h.X, h.Z = nextX, nextZ
		h.blocked = 0
		h.Phase += run * (2 * math.Pi / helperStrideLength)
		if h.Phase >= 2*math.Pi {
			h.Phase -= 2 * math.Pi
		}
		budget -= run
		if run < dist {
			return
		}
	}
}

// Cut the inside of an open corner only. Preserve the entry and exit
// nodes on the bridge, where a diagonal would cross a stone railing.
func (w *World) canRound(h *Helper) bool {
	i := h.PathIdx
	if i == 0 {
		return false
	}
	a, b, c := h.Path[i-1], h.Path[i], h.Path[i+1]
	if a[0] == c[0] || a[1] == c[1] || b[0] >= canalMinX-1 && b[0] <= canalMaxX {
		return false
	}
	return w.IsWalkable(a[0]+c[0]-b[0], a[1]+c[1]-b[1])
}

func (w *World) obstacle(h *Helper, x, z float32) *Helper {
	for i := range w.Helpers {
		o := &w.Helpers[i]
		if o == h {
			continue
		}
		dx, dz := x-o.X, z-o.Z
		if dx*dx+dz*dz < .58*.58 && (o.X-h.X)*(x-h.X)+(o.Z-h.Z)*(z-h.Z) > 0 {
			return o
		}
	}
	return nil
}

// Back out of a single-file aisle to a passing place, then resume the
// same assignment. The first helper to yield releases its counterpart.
func (w *World) yieldTo(h, other *Helper) {
	h.blocked = 0
	from := h.Path[max(0, h.PathIdx-1)]
	if x, z := waypoint(from[0], from[1]); w.obstacle(h, x, z) != nil {
		return
	}
	var queue [worldSize * worldSize][2]int
	var prev [worldSize * worldSize]int
	queue[0] = from
	prev[from[1]*w.Size+from[0]] = 1
	blocked := other.Path[max(0, other.PathIdx-1):]
	for head, n := 0, 1; head < n; head++ {
		c := queue[head]
		if c != from && !slices.Contains(blocked, c) && (c[0] < canalMinX || c[0] >= canalMaxX) {
			h.Path = h.Path[:0]
			for {
				h.Path = append(h.Path, c)
				if c == from {
					break
				}
				c = queue[prev[c[1]*w.Size+c[0]]-1]
			}
			slices.Reverse(h.Path)
			h.PathIdx, h.yielding, h.faceYaw = 0, true, h.Yaw
			return
		}
		for _, d := range [4][2]int{{0, -1}, {0, 1}, {-1, 0}, {1, 0}} {
			x, z := c[0]+d[0], c[1]+d[1]
			if !w.IsWalkable(x, z) || prev[z*w.Size+x] != 0 || x >= canalMinX && x < canalMaxX {
				continue
			}
			wx, wz := waypoint(x, z)
			if w.obstacle(h, wx, wz) != nil || x == int(other.X) && z == int(other.Z) {
				continue
			}
			prev[z*w.Size+x] = head + 1
			queue[n] = [2]int{x, z}
			n++
		}
	}
}
