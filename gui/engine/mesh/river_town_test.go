package mesh

import "testing"

func TestRiverTownFootprintAndDetail(t *testing.T) {
	m := BuildRiverTown()
	b := m.Bounds
	if b.Min.X < 5.5 || b.Max.X > 15.9 || b.Min.Z < -8 || b.Max.Z > -.40 || b.Max.Y > 4.1 || b.Min.Y > -.16 {
		t.Fatalf("river town outside its berth: %+v", b)
	}
	var triangles, lit int
	for i, f := range m.Faces {
		if n := f.Normal.LenSq(); !(n > .999 && n < 1.001) {
			t.Fatalf("degenerate river town face %d: %+v", i, f)
		}
		triangles += int(f.Count) - 2
		if f.Emissive > .5 {
			lit++
		}
	}
	t.Logf("%d faces, %d triangles, %d emissive panels; bounds %+v", len(m.Faces), triangles, lit, b)
	if triangles > 4500 || lit == 0 {
		t.Fatalf("unexpected river town budget or lighting: %d triangles, %d lights", triangles, lit)
	}
}
