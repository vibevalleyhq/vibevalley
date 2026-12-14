package render

import (
	"math"
	"testing"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

func TestKoiCircuitAndEscape(t *testing.T) {
	w := NewWaterMesh(7, 9, 0, 16)
	k := &w.Koi[0]
	if w.DisperseKoi(k.X, k.Z-.1) != 2 || k.VZ < 1.5 || w.Koi[3].Startled != 0 {
		t.Fatal("tap failed to start a local escape stroke")
	}
	w.Update(.1)
	if k.Phase < .8 || k.Z < 3.5 {
		t.Fatalf("escape stroke did not speed up: %+v", *k)
	}

	// Swim through several lengths without ricocheting or stacking up at the ends.
	near, far := false, false
	for tick := range 30 * 150 {
		w.Update(1. / 30)
		near = near || k.Z < 1
		far = far || k.Z > 15
		for i, fish := range w.Koi {
			if fish.X < 7+koiClearance || fish.X > 9-koiClearance || fish.Z < koiClearance || fish.Z > 16-koiClearance {
				t.Fatalf("fin outside canal at frame %d: %+v", tick, fish)
			}
			for _, other := range w.Koi[:i] {
				d := math3d.V3(other.X-fish.X, 0, other.Z-fish.Z)
				if d.LenSq() < .22*.22 {
					t.Fatalf("overlapping fish at frame %d: %+v and %+v", tick, fish, other)
				}
			}
		}
	}
	if !near || !far || k.Startled != 0 {
		t.Fatalf("fish did not resume cruising: %+v", *k)
	}
}

func TestCrestTroughAndBankClipping(t *testing.T) {
	w := NewWaterMesh(7, 9, 0, 16)
	calm := NewWaterMesh(7, 9, 0, 16)
	for range 20 {
		w.AddRipple(7.01, 6.96)
	}
	w.Update(.6)
	calm.Update(.6)
	if len(w.Ripples) != 12 {
		t.Fatalf("unexpected ripple budget %d", len(w.Ripples))
	}
	rp := w.Ripples[0]
	sample := func(d float32) float32 {
		z := rp.Z + rp.radius() + d
		return w.HeightAt(rp.X, z) - calm.HeightAt(rp.X, z)
	}
	if crest := sample(0); crest < .01 || crest > .071 || sample(-.38) >= 0 || sample(.65) != 0 {
		t.Fatalf("incorrect crest %.3f, trough %.3f, far field %.3f", crest, sample(-.38), sample(.65))
	}
	w.Ripples = w.Ripples[:1]
	cam := math3d.NewIsoCamera(0)
	r := NewRenderer()
	w.submitRipples(r, cam, 0, 0, MoodFor("noon"))
	// Center next to a straight wall leaves roughly half of each circle.
	if r.QueueLen() < len(waveRing)-2 || r.QueueLen() > len(waveRing)+2 {
		t.Fatalf("expected two clipped rings, got %d segments", r.QueueLen())
	}
	for _, face := range r.queue {
		if face.Layer >= LayerScene {
			t.Fatalf("wave draws over bridge on layer %d", face.Layer)
		}
		for _, pt := range face.Pts {
			x, _ := cam.ScreenToWorld(pt.X, pt.Y, 0, 0, w.BaseY)
			if math.IsNaN(float64(x)) || x < 7-.14 {
				t.Fatalf("wave crossed bank: %v", pt)
			}
		}
	}
}

func TestMovingWaterRetainsBuffers(t *testing.T) {
	w, cam, r := NewWaterMesh(7, 9, 0, 16), math3d.NewIsoCamera(0), NewRenderer()
	mood := MoodFor("night")
	paint := func() {
		w.AddRipple(8, 5)
		w.DisperseKoi(8, 5)
		w.Update(1. / 30)
		r.Reset()
		w.Submit(r, cam, 0, 0, mood)
	}
	for range 20 {
		paint()
	}
	if got := testing.AllocsPerRun(100, paint); got != 0 {
		t.Fatalf("water simulation and submission allocated %.2f times/frame", got)
	}
}
