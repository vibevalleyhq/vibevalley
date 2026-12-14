package mesh

import "testing"

func TestTeaTerraces(t *testing.T) {
	m := BuildTeaTerraces()
	b := m.Bounds
	if b.Min.X < -8 || b.Max.X > -.3 || b.Min.Z < 4 || b.Max.Z > 15.5 || b.Min.Y > -.16 {
		t.Fatalf("terraces outside the western bank or floating above the water: %+v", b)
	}
	tris, windows := 0, 0
	for i, f := range m.Faces {
		tris += int(f.Count) - 2
		if n := f.Normal.LenSq(); !(n > .999 && n < 1.001) {
			t.Fatalf("degenerate terrace face %d: %+v", i, f)
		}
		if f.Emissive > .75 {
			windows++
		}
	}
	t.Logf("%d triangles, bounds %+v", tris, b)
	if tris > 3500 || windows == 0 {
		t.Fatalf("terrace budget exceeded or missing night light: %d triangles, %d windows", tris, windows)
	}
}
