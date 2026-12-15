package engine

import (
	"math"
	"testing"

	"vibevalley.dev/vibevalley/gui/engine/mesh"
)

func TestMillClearance(t *testing.T) {
	wheel := buildMillWheel()
	works := buildWaterworks()
	t.Logf("faces: rotor %d, waterworks %d, lantern %d, boat %d", len(wheel.Faces), len(works.Faces), len(mesh.BuildStoneLantern().Faces), len(mesh.BuildWupengBoat().Faces))
	for _, m := range []*mesh.Mesh{wheel, works} {
		for i, f := range m.Faces {
			if n := f.Normal.LenSq(); !(n > .999 && n < 1.001) {
				t.Fatalf("%s: invalid face %d", m.Name, i)
			}
		}
	}

	// Bearings overlap the axle, but all paddles and their fasteners
	// must turn freely between the supporting piers at every phase.
	var radius float64
	for _, face := range wheel.Faces {
		for _, p := range face.V[:face.Count] {
			r := math.Hypot(float64(p.Y), float64(p.Z))
			radius = max(radius, r)
			if r > .3 && math.Abs(float64(p.X)) >= .52 {
				t.Fatalf("rotor strikes bearing at %+v", p)
			}
		}
	}
	if radius < 1.16 || radius > 1.29 {
		t.Fatalf("paddle tips should dip just below the canal surface, radius %v", radius)
	}
}
