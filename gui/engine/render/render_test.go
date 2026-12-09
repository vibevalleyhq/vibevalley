package render

import (
	"math"
	"testing"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/engine/mesh"
)

func TestRendererBackfaceCullingAndDepthOrder(t *testing.T) {
	cam := math3d.NewIsoCamera(float32(30 * math.Pi / 180))
	cam.FitViewport(960, 540, 16)
	mood := MoodFor("noon")

	box := mesh.New("unit_box")
	mesh.AddBox(box, 0, 0, 0, 1, 1, 1, math3d.HexRGB(0xECEEE7), math3d.HexRGB(0xC8C4B8))

	r := NewRenderer()
	r.Submit(box, math3d.IdentityTransform(), LayerScene, cam, 480, 270, mood)

	// A 5-face open-bottom box has 3 visible faces (+Y, +X, +Z) and 2 culled faces (-X, -Z).
	if got := r.QueueLen(); got != 3 {
		t.Fatalf("expected 3 visible faces after backface culling, got %d", got)
	}
}

func TestMoodNightGlowIncreasesEmissive(t *testing.T) {
	albedo := math3d.HexRGB(0xF6C76B)
	n := math3d.V3(0, 1, 0)
	pos := math3d.V3(4, 1, 4)

	night := MoodFor("night")
	plain := ShadeFlat(albedo, n, pos, 0.0, night, nil)
	glow := ShadeFlat(albedo, n, pos, 0.9, night, nil)
	if glow.R <= plain.R || glow.G <= plain.G {
		t.Fatalf("expected emissive face to glow brighter at night: plain=%+v glow=%+v", plain, glow)
	}
}

func TestWaterMeshRippleAndKoiDispersal(t *testing.T) {
	w := NewWaterMesh(7, 9, 0, 16)
	w.AddRipple(8.0, 3.5)
	if len(w.Ripples) != 1 {
		t.Fatalf("expected 1 ripple, got %d", len(w.Ripples))
	}
	dispersed := w.DisperseKoi(8.0, 3.5)
	if dispersed == 0 {
		t.Fatal("expected nearby koi to disperse when water clicked")
	}
	w.Update(0.5)
	if len(w.Ripples) != 1 {
		t.Fatalf("ripple should still be active at t=0.5s, got %d", len(w.Ripples))
	}
	w.Update(2.0)
	if len(w.Ripples) != 0 {
		t.Fatalf("expired ripple should be pruned, got %d", len(w.Ripples))
	}
}
