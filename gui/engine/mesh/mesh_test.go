package mesh

import (
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

func TestParseOBJTrianglesAndQuads(t *testing.T) {
	src := `
# Simple low-poly cube top + side
usemtl roof
v 0 0 0
v 1 0 0
v 1 0 1
v 0 0 1
v 0.5 1 0.5
f 1 4 3 2
usemtl led_cyan
f 1/1/1 2/2/1 5/3/1
`
	m, err := ParseOBJ("test.obj", strings.NewReader(src), nil)
	if err != nil {
		t.Fatalf("ParseOBJ failed: %v", err)
	}
	if len(m.Faces) != 2 {
		t.Fatalf("expected 2 faces, got %d", len(m.Faces))
	}
	if m.Faces[0].Count != 4 {
		t.Fatalf("expected first face to stay quad (count=4), got %d", m.Faces[0].Count)
	}
	if m.Faces[1].Count != 3 || m.Faces[1].Emissive < 0.5 {
		t.Fatalf("expected emissive triangle on led_cyan material, got %+v", m.Faces[1])
	}
}

func TestDefaultLibraryPopulated(t *testing.T) {
	lib := DefaultLibrary()
	if lib.StudyBuilding == nil || len(lib.StudyBuilding.Faces) == 0 {
		t.Fatal("StudyBuilding mesh is empty")
	}
	if lib.WorkshopBuilding == nil || len(lib.WorkshopBuilding.Faces) == 0 {
		t.Fatal("WorkshopBuilding mesh is empty")
	}
	if lib.ArchBridge == nil || len(lib.ArchBridge.Faces) == 0 {
		t.Fatal("ArchBridge mesh is empty")
	}
	for _, stage := range []string{"seeding", "sprout", "growing", "flowering", "waiting", "weedy", "broken", "harvested"} {
		for _, sp := range []string{"go", "python", "js", "rust", "cpp"} {
			c := lib.Crop(stage, sp)
			if c == nil || len(c.Faces) == 0 {
				t.Fatalf("missing crop mesh for %s:%s", stage, sp)
			}
		}
	}
	h := lib.HelperParts(math3d.HexRGB(0x2C4278), math3d.HexRGB(0xF2C258), math3d.HexRGB(0x18151D), false)
	if len(h.Head.Faces) == 0 || len(h.Body.Faces) == 0 {
		t.Fatal("helper mesh is empty")
	}
}
