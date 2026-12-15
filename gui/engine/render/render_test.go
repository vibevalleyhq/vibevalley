package render

import (
	"math"
	"testing"

	myui "github.com/egoist/mygo/ui"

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

func TestPitchBeforeYaw(t *testing.T) {
	// A +Y-facing square becomes a +X-facing wall. Its new position must
	// survive culling even when the unpitched bounds are outside the viewport.
	cam, r := math3d.NewIsoCamera(0), NewRenderer()
	cam.Target = math3d.Vec3{}
	v := math3d.V3
	tr := math3d.Transform{Pos: v(1, 0, 0), Pitch: math.Pi / 2, Yaw: math.Pi / 2}
	if got := tr.Apply(v(0, 2, 0)); got.Sub(v(3, 0, 0)).LenSq() > 1e-8 {
		t.Fatalf("joint endpoint %+v", got)
	}
	n := tr.ApplyNormal(v(0, 1, 0))
	if n.Sub(v(1, 0, 0)).LenSq() > 1e-8 {
		t.Fatalf("face normal %+v", n)
	}
	m := mesh.New("joint")
	m.AddQuad(v(0, 2, 0), v(0, 2, .5), v(.5, 2, .5), v(.5, 2, 0), math3d.HexRGB(0xe0c38b))
	x, y, _ := cam.Project(v(3, 0, 0), 0, 0)
	r.SetViewport(myui.Rect{X: x - 1, Y: y - 1, W: 2, H: 2})
	mood := MoodFor("noon")
	r.Submit(m, tr, LayerScene, cam, 0, 0, mood)
	if r.QueueLen() != 1 {
		t.Fatal("rotated face culled")
	}
	if got := r.queue[0].Color; got != ShadeFlat(m.Faces[0].Color, n, v(3, -.25, -.25), 0, mood, nil).ToStyleColor(1) {
		t.Fatalf("wrong lighting %+v", got)
	}
	for j := range 4 {
		px, py, _ := cam.Project(tr.Apply(m.Faces[0].V[j]), 0, 0)
		got := r.queue[0].Pts[j]
		if math.Abs(float64(px-got.X))+math.Abs(float64(py-got.Y)) > .001 {
			t.Errorf("joint vertex %d = %+v, want (%v,%v)", j, got, px, py)
		}
	}
}
