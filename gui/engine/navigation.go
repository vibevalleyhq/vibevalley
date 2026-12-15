package engine

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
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
