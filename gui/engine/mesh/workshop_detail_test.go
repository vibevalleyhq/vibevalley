package mesh

import "testing"

func TestWorkshopRoofClearance(t *testing.T) {
	m := BuildTimberWorkshop()
	// Leave both wing tips and the ridge scrolls above the working
	// space and inside the workshop's four-tile lot.
	var tips [2]bool
	for _, f := range m.Faces {
		for _, p := range f.V[:f.Count] {
			if p.X < -2 || p.X > 2 || p.Z < -2 || p.Z > 2 || p.Y < 0 || p.Y > 3.5 {
				t.Fatalf("workshop vertex outside the lot: %+v", p)
			}
			if p.Y > 3.22 && p.X > -.3 && p.X < .3 {
				if p.Z < -1.35 {
					tips[0] = true
				}
				if p.Z > 1.35 {
					tips[1] = true
				}
			}
		}
	}
	if !tips[0] || !tips[1] {
		t.Fatalf("missing ridge return: %v", tips)
	}
}
