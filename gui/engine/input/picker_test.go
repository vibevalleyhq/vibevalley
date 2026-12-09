package input

import (
	"math"
	"testing"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

func TestPickerHitsWaterAndPlotsAndHelpers(t *testing.T) {
	cam := math3d.NewIsoCamera(float32(30 * math.Pi / 180))
	cam.FitViewport(960, 540, 16)
	offsetX, offsetY := float32(480), float32(270)

	picker := NewPicker(16, 7, 9, 0, 16)
	targets := []PickTarget{
		{
			Kind:    TargetPlot,
			Index:   0,
			ID:      "plot-0",
			Label:   "Issue #1024",
			Center:  math3d.V3(11.5, 0.2, 6.5),
			HalfExt: math3d.V3(0.9, 0.4, 0.9),
		},
		{
			Kind:    TargetHelper,
			Index:   0,
			ID:      "helper-0",
			Label:   "阿青",
			Center:  math3d.V3(4.5, 0.0, 9.5),
			HalfExt: math3d.V3(0.45, 0.65, 0.45),
		},
	}

	// Click water canal at (8.0, 4.2)
	wx, wy, _ := cam.Project(math3d.V3(8.0, 0, 4.2), offsetX, offsetY)
	hit := picker.Pick(wx, wy, cam, offsetX, offsetY, targets)
	if hit.Kind != TargetWater {
		t.Fatalf("expected TargetWater, got %+v", hit)
	}

	// Click plot 0
	px, py, _ := cam.Project(math3d.V3(11.5, 0.2, 6.5), offsetX, offsetY)
	hit = picker.Pick(px, py, cam, offsetX, offsetY, targets)
	if hit.Kind != TargetPlot || hit.Index != 0 {
		t.Fatalf("expected TargetPlot #0, got %+v", hit)
	}

	// Click helper 0 body
	hx, hy, _ := cam.Project(math3d.V3(4.5, 0.6, 9.5), offsetX, offsetY)
	hit = picker.Pick(hx, hy, cam, offsetX, offsetY, targets)
	if hit.Kind != TargetHelper || hit.ID != "helper-0" {
		t.Fatalf("expected TargetHelper helper-0, got %+v", hit)
	}
}
