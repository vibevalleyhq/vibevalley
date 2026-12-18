package engine

import (
	"math"
	"slices"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/mesh"
	"vibevalley.dev/vibevalley/gui/engine/render"
)

// Follow the paving around both ends of the bridge. A tile-center path
// would climb the parapet when turning off the deck onto the quay.
func waypoint(tx, tz int) (x, z float32) {
	x, z = float32(tx)+.5, float32(tz)+.5
	switch tx {
	case CanalMinX - 1:
		x = 6.01
	case CanalMaxX:
		x = 9.99
	}
	if tx >= CanalMinX-1 && tx <= CanalMaxX && tz >= BridgeMinZ && tz < BridgeMaxZ {
		z = 7.61 + .78*float32(tz-BridgeMinZ)
	}
	if tx >= CanalMaxX && tz == 9 {
		z = (eastRow2 + eastRow3) / 2
	}
	return x, z
}

// IsWalkable tests a helper's footprint at the actual waypoint.
func (w *World) IsWalkable(tx, tz int) bool {
	if tx < 0 || tx >= w.Size || tz < 0 || tz >= w.Size || w.IsWater(tx, tz) {
		return false
	}
	if tx == 0 && tz >= 6 && tz <= 10 && tz != 7 || tx == 9 && tz == 2 {
		return false
	}
	if tz == 15 && (tx <= 3 || tx >= 12) { // front fence
		return false
	}
	x, z := waypoint(tx, tz)
	const radius = .18
	for i := range w.Buildings {
		b := &w.Buildings[i]
		if b.Kind != "bridge" && abs(x-b.X) < b.HalfX+radius && abs(z-b.Z) < b.HalfZ+radius {
			return false
		}
	}
	for i := range w.Plots {
		p := &w.Plots[i]
		if abs(x-p.X) < plotHalfSize+radius && abs(z-p.Z) < plotHalfSize+radius {
			return false
		}
	}
	for _, c := range [...]clearing{wellSite, cartSite} {
		if c.overlaps(x, z, radius) && c.vacant(w) {
			return false
		}
	}
	for i := range w.Decorations {
		d := &w.Decorations[i]
		dx, dz := x-d.X, z-d.Z
		// Reject distant props before testing rotated footprints.
		reach := 1.1*d.Scale + radius
		if abs(dx) > reach || abs(dz) > reach {
			continue
		}
		var halfX, halfZ float32
		switch d.Asset {
		case "flower", "p_flower_bush", "boat", "p_boat":
			continue
		case "bench":
			halfX, halfZ = .77, .32
		case "tea-pavilion", "pavilion":
			halfX, halfZ = .75, .75
		case "rockery", "p_terrace_hill", "bamboo", "p_bamboo":
			halfX, halfZ = .45, .45
		default:
			halfX, halfZ = .24, .24
		}
		if d.Yaw != 0 {
			local := math3d.V3(dx, 0, dz).RotateY(-d.Yaw)
			dx, dz = local.X, local.Z
		}
		if abs(dx) < halfX*d.Scale+radius && abs(dz) < halfZ*d.Scale+radius {
			return false
		}
	}
	return true
}

func abs(f float32) float32 {
	if f < 0 {
		return -f
	}
	return f
}

// syncHelpers preserves the route and animation of each continuing session.
// nil means that this partial snapshot does not contain a roster.
func (w *World) syncHelpers(roster []HelperSync, layoutChanged bool) {
	if roster != nil {
		existing := make(map[string]Helper, len(w.Helpers))
		for i := range w.Helpers {
			h := &w.Helpers[i]
			existing[h.ID] = *h
		}
		w.Helpers = make([]Helper, len(roster))
		for i, hs := range roster {
			h, ok := existing[hs.ID]
			if !ok {
				seed := mixString(0, hs.ID)
				h = Helper{
					ID: hs.ID, X: -1, Z: -1, Speed: 1.65,
					HasHat: seed&4 == 0, Colors: DefaultHelperSwatches[seed%uint64(len(DefaultHelperSwatches))],
				}
			}
			h.Name, h.Activity = hs.Name, hs.Activity
			state := hs.State
			if !ok || h.HomePlot != hs.HomePlot || h.State != state {
				h.State, h.HomePlot = state, hs.HomePlot
				h.Path, h.PathIdx, h.WaitTimer, h.returning = nil, 0, 0, false
			}
			w.Helpers[i] = h
		}
	}
	if roster == nil && !layoutChanged {
		return
	}
	for i := range w.Helpers {
		h := &w.Helpers[i]
		if h.X < 0 {
			// Stagger arrivals between the two banks instead of forming a
			// queue through the study doorway on the first snapshot.
			entries := [...][2]float32{{3.5, 5.5}, {10, 9.36}, {3.5, 10.5}, {13.5, 4.5}, {5.5, 7.5}, {10, 13.5}}
			entry := entries[i%len(entries)]
			sx, sz := w.nearestStop(h, entry[0], entry[1], true)
			if sx >= 0 {
				h.X, h.Z = waypoint(sx, sz)
			}
		}
		if layoutChanged || len(h.Path) == 0 && h.WaitTimer == 0 {
			w.assignHelperPath(h)
		}
	}
}

func (w *World) destination(h *Helper) (x, z float32) {
	hasPlot := h.HomePlot >= 0 && h.HomePlot < len(w.Plots)
	if !h.returning {
		switch h.State {
		case HelperStateTesting:
			return 12.5, 4.5
		case HelperStateReading:
			return 3.5, 4.5
		case HelperStateResting:
			return 6.01, 8.39
		}
		if !hasPlot {
			return 6.01, 8.39
		}
	} else if !hasPlot {
		if h.State == HelperStateReading {
			return 6.01, 8.39
		}
		return 3.5, 4.5
	} else if h.State == HelperStateWorking {
		// Restock on the same bank; through traffic uses the bridge.
		if w.Plots[h.HomePlot].X > CanalMaxX {
			return 12.5, 4.5
		}
		return 3.5, 4.5
	}
	p := w.Plots[h.HomePlot]
	return p.X, p.Z
}

// Reserve stopping places, not whole routes. Helpers can file through the
// same aisle but choose distinct places to stand at a busy workstation.
func (w *World) nearestStop(h *Helper, x, z float32, spawn bool) (int, int) {
	best := float32(math.MaxFloat32)
	gx, gz := -1, -1
	for tz := range w.Size {
		for tx := range w.Size {
			wx, wz := waypoint(tx, tz)
			d := (wx-x)*(wx-x) + (wz-z)*(wz-z)
			if d >= best || !w.IsWalkable(tx, tz) {
				continue
			}
			for i := range w.Helpers {
				o := &w.Helpers[i]
				if o == h {
					continue
				}
				if !spawn && len(o.Path) != 0 {
					if o.Path[len(o.Path)-1] == [2]int{tx, tz} {
						d += 9
					}
				} else if abs(o.X-wx) < .62 && abs(o.Z-wz) < .62 {
					d += 9
				}
			}
			if d < best {
				gx, gz, best = tx, tz, d
			}
		}
	}
	return gx, gz
}

func (w *World) assignHelperPath(h *Helper) {
	h.blocked, h.WaitTimer, h.yielding = 0, 0, false
	sx, sz := int(h.X), int(h.Z)
	if !w.IsWalkable(sx, sz) {
		sx, sz = w.nearestStop(h, h.X, h.Z, true)
		if sx >= 0 {
			h.X, h.Z = waypoint(sx, sz)
		}
	}
	h.Path, h.PathIdx, h.faceYaw = nil, 0, h.Yaw
	if h.State == HelperStateIdle || sx < 0 {
		return
	}
	x, z := w.destination(h)
	gx, gz := w.nearestStop(h, x, z, false)
	if gx < 0 {
		return
	}
	// Opposite directions take opposite lanes. A route changed mid-bridge
	// joins the correct lane before continuing across the canal.
	walkable := func(tx, tz int) bool {
		if tx >= CanalMinX && tx < CanalMaxX {
			if gx < CanalMinX && tz != BridgeMinZ || gx >= CanalMaxX && tz != BridgeMaxZ-1 {
				return false
			}
		}
		return w.IsWalkable(tx, tz)
	}
	h.Path = pathTo(w.Size, walkable, sx, sz, gx, gz, true)
	if len(h.Path) == 0 {
		return // retry only when the destination or layout changes
	}
	// A retarget on the outgoing segment should not double back to
	// the center of the current tile first.
	if len(h.Path) > 1 {
		ax, az := waypoint(sx, sz)
		bx, bz := waypoint(h.Path[1][0], h.Path[1][1])
		if abs((h.X-ax)*(bz-az)-(h.Z-az)*(bx-ax)) < .001 && (h.X-ax)*(bx-ax)+(h.Z-az)*(bz-az) >= 0 {
			h.PathIdx = 1
		}
	}
	stop := h.Path[len(h.Path)-1]
	wx, wz := waypoint(stop[0], stop[1])
	if x == wx && z == wz {
		z-- // face the doorway
		if gx == 6 {
			x, z = 8, wz
		}
	}
	h.faceYaw = float32(math.Atan2(float64(x-wx), float64(z-wz)))
}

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
	if a[0] == c[0] || a[1] == c[1] || b[0] >= CanalMinX-1 && b[0] <= CanalMaxX {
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
	var queue [WorldSize * WorldSize][2]int
	var prev [WorldSize * WorldSize]int
	queue[0] = from
	prev[from[1]*w.Size+from[0]] = 1
	blocked := other.Path[max(0, other.PathIdx-1):]
	for head, n := 0, 1; head < n; head++ {
		c := queue[head]
		if c != from && !slices.Contains(blocked, c) && (c[0] < CanalMinX || c[0] >= CanalMaxX) {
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
			if !w.IsWalkable(x, z) || prev[z*w.Size+x] != 0 || x >= CanalMinX && x < CanalMaxX {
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

// A movement state never replaces the helper's assigned job. A courier
// checks a book when restocking and only waters at a plot.
func (h *Helper) poseState(world *World) HelperState {
	if h.PathIdx < len(h.Path) {
		return HelperStateWalking
	}
	if h.yielding || h.WaitTimer <= 0 || len(h.Path) == 0 {
		return HelperStateIdle
	}
	if h.State == HelperStateWorking {
		if h.returning {
			return HelperStateReading
		}
		if h.HomePlot < 0 || h.HomePlot >= len(world.Plots) {
			return HelperStateIdle
		}
		plot := world.Plots[h.HomePlot]
		delta := math3d.V3(plot.X-h.X, 0, plot.Z-h.Z).RotateY(-h.Yaw)
		// A reroute may end on the nearest reachable square outside
		// arm's reach. Wait for the final turn before raising the can.
		if delta.Z <= 0 || delta.Z > 1.84 || abs(delta.X) > .18 {
			return HelperStateIdle
		}
	}
	return h.State
}

type helperPose struct {
	body, head, eyes  math3d.Transform
	thigh, shin, boot [2]math3d.Transform
	sleeve, cuff      [2]math3d.Transform
	prop              *mesh.Mesh
	grip              math3d.Transform
}

// Rotation about a point in the sculpted rest pose.
func pivot(at, bind math3d.Vec3, yaw, pitch float32) math3d.Transform {
	tr := math3d.Transform{Yaw: yaw, Pitch: pitch}
	tr.Pos = at.Sub(tr.Apply(bind))
	return tr
}

func easePose(x float32) float32 {
	x = math3d.Clamp01(x)
	return x * x * (3 - 2*x)
}

func (h *Helper) pose(world *World, lib *mesh.Library, t float32) helperPose {
	v := math3d.V3
	// Stagger the start of each gesture by identity, independent of roster order.
	offset := float32(mixString(0, h.ID)%400) * .01
	t += offset
	var p helperPose
	sine := func(a float32) float32 { return float32(math.Sin(float64(a))) }
	breath := sine(t * 2.45)
	walk := h.Stride
	swing := float32(math.Cos(float64(h.Phase))) * walk
	// The hips follow the grade; only the soles snap to individual treads.
	var ground float32
	for k := -2; k <= 2; k++ {
		ground += bridgeHeight(h.X+.045*float32(k), h.Z) * .2
	}
	bob := .024*walk*(1-swing*swing) + .009*breath*(1-walk)
	hip := v(h.X, ground+.30+bob, h.Z)
	idleLean, idleNod, idleLook := .05*walk, .03*breath, .17*sine(t*1.46)*(1-walk)
	lean, nod, look := idleLean, idleNod, idleLook
	upper, lower, tilt := float32(0), float32(-.35), float32(0)
	// Leave the first .4 s for the final half-turn. Lower the arms
	// before departing, including when the next task starts in place.
	raise := helperStopDuration - h.WaitTimer - .4 - offset*.025
	hold := min(raise, h.WaitTimer)
	weight := easePose(hold / .34)
	state := h.poseState(world)
	switch {
	case h.carryingParcel():
		p.prop, upper, lower = lib.Parcel, -.49, -1.72
		weight = easePose((walk - .20) / .8)
	case state == HelperStateReading:
		p.prop, upper, lower, tilt = lib.Book, -.63, -2.12+.04*breath, -.43
		nod, look = .22+.035*breath, .12*sine(3*t)
	case state == HelperStateTesting:
		p.prop, upper, lower, tilt = lib.Terminal, -.71, -1.94, -.32
		nod, look = .16+.046*sine(t*6), 0
	case state == HelperStateWorking:
		pour := easePose((hold - .25) / .23)
		p.prop, upper, lower, tilt = lib.WateringCan, -.48-.67*pour, -1.64-.33*pour, .09+.41*pour
		lean, nod = .14*pour, .19*pour
	case state == HelperStateResting:
		p.prop, upper, lower, tilt = lib.Teacup, -.51, -2.11-.27*breath, -.15-.22*breath
		nod = -.08 * breath
	}
	lean = idleLean + weight*(lean-idleLean)
	nod = idleNod + weight*(nod-idleNod)
	look = idleLook + weight*(look-idleLook)
	p.body = pivot(hip, v(0, .30, 0), h.Yaw, lean)
	neck := v(0, .66, 0)
	p.head = pivot(p.body.Apply(neck), neck, h.Yaw+look, nod)
	p.eyes = p.head
	p.eyes.Pos = p.head.Apply(v(0, .84, 0))
	// Close the lids briefly, with different timing for each character.
	lid := math3d.Clamp((1-sine(t*1.69))*55, .13, 1)
	p.eyes.Scale = v(1, lid, 1)
	// Keep the primary hand on the handle as the tool unfolds. Zero scale
	// means identity in the renderer, so skip hidden props below.
	size := easePose((weight - .18) / .64)
	var grip math3d.Vec3
	for i, side := range [...]float32{-1, 1} {
		p.plantFoot(h, hip, i, side)
		a := -side*swing*.65 + .06*breath
		b := a - .37
		if p.prop != nil && (p.prop != lib.Teacup || i == 1) {
			a += weight * (upper - a)
			b += weight * (lower - b)
			if p.prop == lib.Terminal && i == 1 {
				b += weight * .18 * sine(t*15)
			}
		}
		shoulder := p.body.Apply(v(side*.223, .59, .018))
		p.sleeve[i] = math3d.Transform{Pos: shoulder, Yaw: h.Yaw, Pitch: a}
		elbow := p.sleeve[i].Apply(v(0, -.163, 0))
		p.cuff[i] = math3d.Transform{Pos: elbow, Yaw: h.Yaw, Pitch: b}
		hand := p.cuff[i].Apply(v(0, -.19, 0))
		if i == 0 && p.prop != lib.Teacup {
			grip = hand.Add(v(.223*size, 0, 0).RotateY(h.Yaw))
		} else if i == 1 && p.prop == lib.Teacup {
			grip = hand.Add(v(-.074, .026, 0).Mul(size).RotateY(h.Yaw))
		}
	}
	p.grip = math3d.Transform{Pos: grip, Yaw: h.Yaw, Pitch: tilt * weight, Scale: v(size, size, size)}
	return p
}

// Stance travels backward in local space at exactly the forward speed.
// In swing the boot arcs to the next contact. A two-link leg solves from
// hip to ankle so neither the knee bend nor breathing lifts a planted foot.
func (p *helperPose) plantFoot(h *Helper, hip math3d.Vec3, i int, side float32) {
	v := math3d.V3
	u := h.Phase/(2*math.Pi) + float32(i)*.5
	u -= float32(math.Floor(float64(u)))
	z, lift := (.25-u)*helperStrideLength, float32(0)
	if u > .5 {
		a := (u - .5) * 2 * math.Pi
		z = -.25 * helperStrideLength * float32(math.Cos(float64(a)))
		lift = .10 * float32(math.Sin(float64(a)))
	}
	z *= h.Stride
	hip = hip.Add(v(side*.095, 0, 0).RotateY(h.Yaw))
	sole := hip.Add(v(0, 0, z).RotateY(h.Yaw))
	sole.Y = bridgeHeight(sole.X, sole.Z) + lift*h.Stride
	p.boot[i] = math3d.Transform{Pos: sole, Yaw: h.Yaw}
	drop := hip.Y - (sole.Y + .084)
	distance := float32(math.Hypot(float64(drop), float64(z)))
	// At full extension or on stairs, share any extra reach between both segments.
	const link = .15
	length := max(link, distance*.5)
	bend := float32(math.Acos(float64(distance / (2 * length))))
	angle := float32(math.Atan2(float64(-z), float64(drop)))
	thigh := math3d.Transform{Pos: hip, Yaw: h.Yaw, Pitch: angle - bend, Scale: v(1, length/link, 1)}
	p.thigh[i] = thigh
	p.shin[i] = math3d.Transform{Pos: thigh.Apply(v(0, -link, 0)), Yaw: h.Yaw, Pitch: angle + bend, Scale: thigh.Scale}
}

func (s *Surface) submitHelpers(world *World, ox, oy float32, mood render.Mood) {
	for i := range world.Helpers {
		h := &world.Helpers[i]
		parts := s.Lib.HelperParts(h.Colors.Coat, h.Colors.Accent, h.Colors.Hair, h.HasHat)
		pose := h.pose(world, s.Lib, world.SimTime)
		layer := render.LayerScene
		draw := func(m *mesh.Mesh, tr math3d.Transform) {
			s.Renderer.Submit(m, tr, layer, s.Camera, ox, oy, mood)
		}
		draw(parts.Body, pose.body)
		draw(parts.Head, pose.head)
		draw(parts.Eyes, pose.eyes)
		if pose.grip.Scale.X > 0 {
			draw(pose.prop, pose.grip)
		}
		if pose.prop == s.Lib.WateringCan && pose.grip.Pitch > .39 {
			s.submitPour(pose.grip, world.Plots[h.HomePlot], world.SimTime, ox, oy, mood)
		}
		for j := range 2 {
			draw(parts.Sleeve, pose.sleeve[j])
			draw(parts.Cuff, pose.cuff[j])
			draw(parts.Leg, pose.thigh[j])
			draw(parts.Leg, pose.shin[j])
			draw(parts.Boot, pose.boot[j])
			foot := pose.boot[j].Pos
			ground := bridgeHeight(foot.X, foot.Z)
			weight := 1 - math3d.Clamp01((foot.Y-ground)*10)
			// Two feathered octagons follow each sole independently.
			for k, r := range [...]float32{.188, .114} {
				alpha := [...]float32{.10, .06 + .20*weight}[k]
				point := func(x, z float32) math3d.Vec3 { return math3d.V3(foot.X+x*r, ground, foot.Z+z*r) }
				strip := func(z0, z1, w0, w1 float32) {
					s.Renderer.SubmitQuadUp(point(-w0, z0), point(-w1, z1), point(w1, z1), point(w0, z0), math3d.HexRGB(0x14233B), alpha, 0, layer, s.Camera, ox, oy, mood)
				}
				strip(-1, -.42, .42, 1)
				strip(-.42, .42, 1, 1)
				strip(.42, 1, 1, .42)
			}
		}
	}
}

// Three staggered streams follow the brass rose and fall onto the nearest
// patch of soil. The drops are drawn in the crop layer, behind nearer leaves.
func (s *Surface) submitPour(grip math3d.Transform, plot Plot, t, ox, oy float32, mood render.Mood) {
	v := math3d.V3
	spout := grip.Apply(v(0, .104, .416))
	target := v(plot.X, .35, plot.Z)
	bed := target.Sub(spout)
	target = spout.Lerp(target, math3d.Clamp(.32/max(.01, bed.Len()), .32, .85))
	target.Y = .35
	for i := range 9 {
		phase := t*3.75 + float32(i)*.383
		u := phase - float32(math.Floor(float64(phase)))
		p := spout.Lerp(target, u)
		p.Y += (spout.Y - target.Y) * u * (1 - u)
		p = p.Add(v(float32(i%3-1)*(.023+.062*u), 0, 0).RotateY(grip.Yaw))
		side, up := v(.017, 0, -.017), v(0, .023+.022*u, 0)
		s.Renderer.SubmitQuad(p.Sub(side), p.Sub(up), p.Add(side), p.Add(up), math3d.HexRGB(0x97F8FF), .88, .86, render.LayerScene, s.Camera, ox, oy, mood)
	}
}

// A tall flower can project over an aisle or the next bed. Use the
// same wind pose and silhouette as the painter, frontmost bed first.
func (s *Surface) pickCrop(w *World, x, z float32) *Plot {
	var hit *Plot
	pitch := s.Camera.SinP
	for i := range w.Plots {
		pl := &w.Plots[i]
		if pl.Stage == StageEmpty || pl.Stage == StageLocked || hit != nil && pl.X+pl.Z < hit.X+hit.Z {
			continue
		}
		dx, dz := x-pl.X, z-pl.Z
		if dx > plotHalfSize || dz > plotHalfSize || dx < -3 || dz < -3 {
			continue
		}
		crop := s.Lib.Crop(string(pl.Stage), string(pl.Species))
		if pl.sways() {
			if (pl.Species == SpeciesGo || pl.Species == "") && meshContains(s.Lib.BeanTrellis, dx, dz, pitch) {
				hit = pl
				continue
			}
			crop = s.cropWind.Bend(crop, w.SimTime, pl.X, pl.Z)
		}
		if meshContains(crop, dx, dz, pitch) {
			hit = pl
		}
	}
	return hit
}

func (w *World) findHelper(id string) *Helper {
	for i := range w.Helpers {
		if w.Helpers[i].ID == id {
			return &w.Helpers[i]
		}
	}
	return nil
}

// Reveal the remaining route while the helper's callout is visible.
// Sample at world-space intervals and lift each marker onto its tread.
func (s *Surface) paintRoute(p *myui.Painter, h *Helper, ox, oy, age, duration float32) {
	scale := s.Camera.TileScale * s.Camera.Zoom
	fade := math3d.Clamp01((duration - age) * 3)
	a := math3d.V3(h.X, 0, h.Z)
	distance := float32(0)
	for i := h.PathIdx; i < len(h.Path); i++ {
		x, z := waypoint(h.Path[i][0], h.Path[i][1])
		b := math3d.V3(x, 0, z)
		n := max(1, int(math.Round(float64(b.Sub(a).Len()/.33))))
		for j := 1; j <= n; j++ {
			pt := a.Lerp(b, float32(j)/float32(n))
			if pt.Sub(math3d.V3(h.X, 0, h.Z)).LenSq() < .23 {
				continue
			}
			pt.Y = bridgeHeight(pt.X, pt.Z) + .055
			sx, sy, _ := s.Camera.Project(pt, ox, oy)
			pulse := .5 + .5*float32(math.Cos(float64(distance-age*5)))
			r := max(1.7, scale*(.043+.022*pulse))
			if i == len(h.Path)-1 && j == n {
				r *= 1.9
			}
			p.Fill(myui.Rect{X: sx - r - 1, Y: sy - r*.68 - 1, W: r*2 + 2, H: r*1.36 + 2}, style.RGBA(58, 47, 27, .5*fade), r+1)
			p.Fill(myui.Rect{X: sx - r, Y: sy - r*.68, W: r * 2, H: r * 1.36}, style.RGBA(255, 228, 117, (.78+.22*pulse)*fade), r)
			distance++
		}
		a = b
	}
}

func (s *Surface) paintSelectedPlotHighlight(p *myui.Painter, w *World, ox, oy float32) {
	if w.SelectedPlot < 0 || w.SelectedPlot >= len(w.Plots) {
		return
	}
	pl := w.Plots[w.SelectedPlot]
	var path myui.Path
	for _, a := range [...]float32{-1, 1} {
		for _, b := range [...]float32{-1, 1} {
			project := func(x, z float32) (float32, float32) {
				sx, sy, _ := s.Camera.Project(math3d.V3(pl.X+a*x, .42, pl.Z+b*z), ox, oy)
				return sx, sy
			}
			path.MoveTo(project(.53, .98))
			path.LineTo(project(.86, .98))
			path.LineTo(project(.98, .86))
			path.LineTo(project(.98, .53))
		}
	}
	p.StrokePath(&path, 4, style.RGBA(70, 46, 25, .55))
	p.StrokePath(&path, 2.1, style.RGBA(255, 224, 117, 1))
}

// Short ballistic arcs are visual feedback only. They never affect
// progress, coins or the server's harvest counters.
func (s *Surface) paintPetals(p *myui.Painter, tag FloatingTag, ox, oy float32) {
	if tag.Age >= .86 {
		return
	}
	scale := s.Camera.TileScale * s.Camera.Zoom
	for i := range 14 {
		u := tag.Age * (1.17 + .08*float32(i%5))
		if u >= 1 {
			continue
		}
		h := .6 + u*(1-u)*(3.2+.6*float32(i%4))
		pt := math3d.V3(.28+u*.88, 0, 0).RotateY(float32(i) * 2.4)
		x, y, _ := s.Camera.Project(pt.Add(math3d.V3(tag.X, h, tag.Z)), ox, oy)
		r := scale * (.063 - .032*u)
		color := math3d.HexRGB(0xbdee63)
		switch tag.stage {
		case StageHarvested:
			color = math3d.HexRGB(0xffbf36)
		case StageFlowering:
			color = math3d.HexRGB(0xff9eb0)
		}
		if i%3 == 0 {
			color = math3d.HexRGB(0xfffbd0)
		}
		dx := r * float32(math.Sin(float64(9*u+float32(i))))
		p.Line(x-dx, y+r, x+dx, y-r, r, color.ToStyleColor(math3d.Clamp01(4*(1-u))))
	}
}
