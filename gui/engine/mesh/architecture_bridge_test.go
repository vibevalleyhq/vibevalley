package mesh

import "testing"

func TestBridgeParapetsClearBothLanes(t *testing.T) {
	// Walkers travelling in opposite directions take paths at ±.39
	// across the bridge and reserve .18 on each side of their centre.
	const clear = .39 + .18
	rails := buildBridgeRails()
	var near, far bool
	for _, f := range rails.Faces {
		lo, hi := f.V[0].Z, f.V[0].Z
		for _, p := range f.V[1:f.Count] {
			lo, hi = min(lo, p.Z), max(hi, p.Z)
		}
		if lo < clear && hi > -clear {
			t.Fatalf("a carved face crosses a walking lane: %.3f .. %.3f", lo, hi)
		}
		near, far = near || lo >= clear, far || hi <= -clear
	}
	if !near || !far {
		t.Fatal("missing a parapet")
	}
}
