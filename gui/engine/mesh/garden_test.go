package mesh

import (
	"testing"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

func TestCourtyardMeshes(t *testing.T) {
	lib := DefaultLibrary()
	parts := lib.HelperParts(math3d.HexRGB(0x2C4278), math3d.HexRGB(0xF2C258), math3d.HexRGB(0x18151D), true)
	models := []*Mesh{BuildGardenWall(), lib.Well, lib.ProduceCart, parts.Body, parts.Head, parts.Eyes, parts.Sleeve, parts.Cuff, parts.Leg, parts.Boot, lib.Parcel, lib.Book, lib.Terminal, lib.WateringCan, lib.Teacup}
	for _, asset := range []string{"bench", "willow", "bamboo", "boat", "lantern", "rockery"} {
		m := lib.Decoration(asset)
		if asset != "lantern" && m == lib.Decoration("lantern") {
			t.Fatalf("%s unexpectedly uses the fallback lantern", asset)
		}
		models = append(models, m)
	}
	for _, m := range models {
		for i, f := range m.Faces {
			if n := f.Normal.LenSq(); !(n > .999 && n < 1.001) {
				t.Errorf("%s face %d has degenerate normal %+v", m.Name, i, f.Normal)
			}
		}
	}
}

func TestWupengBoatFitsCanal(t *testing.T) {
	boat := BuildWupengBoat()
	// The two-unit canal must clear both the hull and the projecting oar.
	if boat.Bounds.Min.X <= -1 || boat.Bounds.Max.X >= 1 {
		t.Fatalf("boat overlaps the quay: %+v", boat.Bounds)
	}
	for _, f := range boat.Faces {
		if f.Emissive > .9 && f.V[0].Y > .5 && f.V[0].Z > 0 {
			return
		}
	}
	t.Fatal("missing suspended bow light")
}

func TestGardenWallHasOpenPassage(t *testing.T) {
	wall := BuildGardenWall()
	// The middle square of the opening must be completely clear, even at
	// the back edge of the gate. Only its stone threshold may cross below.
	for i, f := range wall.Faces {
		b := math3d.EmptyAABB()
		for j := range f.Count {
			b.Expand(f.V[j])
		}
		if b.Min.X < 1.35 && b.Max.X > .55 && b.Min.Y < 1.32 && b.Max.Y > .52 {
			t.Fatalf("face %d blocks the moon gate: %+v", i, b)
		}
	}
}
