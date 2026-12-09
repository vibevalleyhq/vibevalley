// Package input implements isometric screen-to-world picking and hit-testing
// for VibeValley's 3D Low-Poly engine.
package input

import (
	"math"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

// TargetKind discriminates pickable courtyard entities.
type TargetKind uint8

const (
	TargetGround TargetKind = iota
	TargetWater
	TargetPlot
	TargetBuilding
	TargetHelper
	TargetDecoration
)

// PickTarget describes one interactive 3D entity in the courtyard.
type PickTarget struct {
	Kind    TargetKind
	Index   int
	ID      string
	Label   string
	Center  math3d.Vec3 // World center
	HalfExt math3d.Vec3 // World half-extents (X, Y, Z)
}

// PickResult is the resolved pointer hit in both world coordinates and entity identity.
type PickResult struct {
	Kind   TargetKind
	Index  int
	ID     string
	Label  string
	WorldX float32
	WorldZ float32
	TileX  int
	TileZ  int
}

// Picker resolves screen-space pointer coordinates against isometric world planes
// and entity volumes.
type Picker struct {
	WaterMinX, WaterMaxX int
	WaterMinZ, WaterMaxZ int
	WorldSize            int
}

// NewPicker creates a Picker configured for a worldSize x worldSize grid with a water canal.
func NewPicker(worldSize, waterMinX, waterMaxX, waterMinZ, waterMaxZ int) *Picker {
	return &Picker{
		WorldSize: worldSize,
		WaterMinX: waterMinX,
		WaterMaxX: waterMaxX,
		WaterMinZ: waterMinZ,
		WaterMaxZ: waterMaxZ,
	}
}

// Pick tests screen coordinates (sx, sy) against targets and ground/water planes.
// Priority: Helpers -> Plots -> Buildings -> Decorations -> Water -> Ground.
func (p *Picker) Pick(
	sx, sy float32,
	cam *math3d.IsoCamera,
	offsetX, offsetY float32,
	targets []PickTarget,
) PickResult {
	wx, wz := cam.ScreenToWorld(sx, sy, offsetX, offsetY, 0)
	tx := int(math.Floor(float64(wx)))
	tz := int(math.Floor(float64(wz)))

	// 1. Check elevated/foreground entities by projecting their 3D center + screen radius,
	// preferring entities closer to the camera (higher depth) within the same priority class.
	bestScore := float32(-1e9)
	bestIdx := -1
	bestPriority := -1

	for i := range targets {
		t := targets[i]
		prio := targetPriority(t.Kind)
		hit := false

		// Ground-plane AABB check at the entity's elevation (handles flat plots accurately).
		ewx, ewz := cam.ScreenToWorld(sx, sy, offsetX, offsetY, t.Center.Y)
		if math.Abs(float64(ewx-t.Center.X)) <= float64(t.HalfExt.X) &&
			math.Abs(float64(ewz-t.Center.Z)) <= float64(t.HalfExt.Z) {
			hit = true
		}

		// Elevated screen-space hit test for vertical helpers and buildings.
		if !hit && (t.Kind == TargetHelper || t.Kind == TargetBuilding) {
			mid := math3d.V3(t.Center.X, t.Center.Y+t.HalfExt.Y, t.Center.Z)
			psx, psy, _ := cam.Project(mid, offsetX, offsetY)
			scale := cam.TileScale * cam.Zoom
			rx := max(t.HalfExt.X, t.HalfExt.Z) * scale * 1.1
			ry := max(t.HalfExt.Y, 0.5) * scale * 1.25
			if rx > 0 && ry > 0 {
				dx := (sx - psx) / rx
				dy := (sy - psy) / ry
				if dx*dx+dy*dy <= 1.0 {
					hit = true
				}
			}
		}

		if !hit {
			continue
		}
		depth := t.Center.X + t.Center.Z + t.Center.Y*0.18
		if prio > bestPriority || (prio == bestPriority && depth > bestScore) {
			bestPriority = prio
			bestScore = depth
			bestIdx = i
		}
	}

	if bestIdx >= 0 {
		t := targets[bestIdx]
		return PickResult{
			Kind:   t.Kind,
			Index:  t.Index,
			ID:     t.ID,
			Label:  t.Label,
			WorldX: wx,
			WorldZ: wz,
			TileX:  tx,
			TileZ:  tz,
		}
	}

	// 2. Check water canal tiles.
	if tx >= p.WaterMinX && tx < p.WaterMaxX && tz >= p.WaterMinZ && tz < p.WaterMaxZ {
		return PickResult{
			Kind:   TargetWater,
			ID:     "water_canal",
			Label:  "水冷渠",
			WorldX: wx,
			WorldZ: wz,
			TileX:  tx,
			TileZ:  tz,
		}
	}

	// 3. Fallback ground tile.
	return PickResult{
		Kind:   TargetGround,
		WorldX: wx,
		WorldZ: wz,
		TileX:  tx,
		TileZ:  tz,
	}
}

func targetPriority(k TargetKind) int {
	switch k {
	case TargetHelper:
		return 4
	case TargetPlot:
		return 3
	case TargetBuilding:
		return 2
	case TargetDecoration:
		return 1
	default:
		return 0
	}
}
