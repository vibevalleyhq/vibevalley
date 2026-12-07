package marks

import (
	"math"
	"testing"

	"vibevalley.dev/vibevalley/kit/geom"
)

func TestRoughRngDeterministicPerID(t *testing.T) {
	a := RoughRngFromID("node-alpha-42")
	b := RoughRngFromID("node-alpha-42")
	c := RoughRngFromID("node-beta-99")
	same := true
	for i := 0; i < 16; i++ {
		va, vb, vc := a.NextU64(), b.NextU64(), c.NextU64()
		if va != vb {
			t.Fatalf("expected deterministic identical sequence at %d", i)
		}
		if va != vc {
			same = false
		}
	}
	if same {
		t.Fatalf("different IDs produced identical RNG sequences")
	}
}

func TestRoughShapesAndHachureFill(t *testing.T) {
	opts := DefaultRoughOptions()
	rect := geom.NewRect2(20, 30, 160, 90)
	if len(RoughRect(rect, opts, RoughRngFromID("rect-1"))) != 8 {
		t.Fatalf("expected 8 segments for rough rect")
	}
	if len(RoughRoundedRect(rect, 12, opts, RoughRngFromID("rrect-1"))) != 16 {
		t.Fatalf("expected 16 segments for rough rounded rect")
	}
	if len(RoughDiamond(rect, opts, RoughRngFromID("diamond-1"))) != 8 {
		t.Fatalf("expected 8 segments for rough diamond")
	}
	ell := RoughEllipse(100, 75, 80, 45, opts, RoughRngFromID("ellipse-1"))
	if len(ell) != 2 || len(ell[0]) < 10 || len(ell[1]) < 10 {
		t.Fatalf("unexpected rough ellipse output: %d passes", len(ell))
	}

	poly := []geom.Point2{{X: 0, Y: 0}, {X: 120, Y: 0}, {X: 120, Y: 80}, {X: 0, Y: 80}}
	lines := RoughHachureFill(poly, opts, RoughRngFromID("fill-1"))
	if len(lines) < 8 {
		t.Fatalf("expected >=8 hachure lines, got %d", len(lines))
	}
	for _, seg := range lines {
		if seg.P0.X < -4 || seg.P0.X > 124 || seg.P0.Y < -4 || seg.P0.Y > 84 {
			t.Fatalf("hachure line out of bounds: %+v", seg)
		}
	}
}

func TestWobCelHatchSpecksSquiggleAndPathOps(t *testing.T) {
	id := [6]float64{1, 0, 0, 1, 0, 0}
	wobRes := Wob(WobParams{
		Pressure: 0.6, Amp: 2.0, Seed: 1.0, Smooth: true, Step: 4, Corner: 0.9, Freq: 1.0, LineWidth: 3.0,
		Pts: []float64{0, 0, 50, 20, 100, 0},
	}, id, 2.0)
	if !wobRes.IsPressure || len(wobRes.Marks) == 0 {
		t.Fatalf("expected pressure wob marks")
	}

	compiled := CompileCel([]CelStrokeInput{{
		Corner: 0.9, Width: 3.0, Seed: 7.0, Opacity: 1.0, ColorFlag: 1, RGBA: [4]float64{0.1, 0.2, 0.3, 1},
		Pts: []float64{0, 0, 40, 10, 80, 0},
	}})
	celMarks, sum := DrawCel(compiled, DrawCelOptions{Pencil: true, Opacity: 1.0, InitAlpha: 1.0, InitLW: 1.0}, id)
	if len(celMarks) == 0 || !sum.FinalSetStroke {
		t.Fatalf("expected cel marks and stroke set")
	}

	if len(HatchPath(0, 0, 40, 40, 10, 8, 1, 0.5, 0.8, nil, id)) == 0 {
		t.Fatalf("expected hatch path commands")
	}
	if len(HandHatchPath(0, 0, 40, 40, 0.4, 8, 12, 1.5, 3, 0.2, 0.3)) == 0 {
		t.Fatalf("expected hand hatch path commands")
	}
	if len(GenerateGrainSpecks(1, 5, 0, 0, 100, 100, 2)) != 20 {
		t.Fatalf("expected 20 floats for 5 grain specks")
	}
	if len(GenerateGranules(1, 3, 0, 0, 100, 100)) != 3*GranulePathStride {
		t.Fatalf("expected %d floats for 3 granules", 3*GranulePathStride)
	}
	if len(SquiggleTextPath(0, 0, 80, 2, 1, 14, 3, 1.2)) == 0 {
		t.Fatalf("expected squiggle text path commands")
	}

	linePath := []float64{PathVerbMove, 0, 0, PathVerbLine, 100, 0}
	if math.Abs(PathLength(linePath)-100.0) > 1e-6 {
		t.Fatalf("expected length 100, got %f", PathLength(linePath))
	}
	px, py := PathPointAt(linePath, 0.5)
	if math.Abs(px-50.0) > 1e-6 || math.Abs(py) > 1e-6 {
		t.Fatalf("expected midpoint (50, 0), got (%f, %f)", px, py)
	}
	trimmed := TrimPath(linePath, 0.25, 0.75)
	if math.Abs(PathLength(trimmed)-50.0) > 1e-5 {
		t.Fatalf("expected trimmed length 50, got %f", PathLength(trimmed))
	}
	boxPath := []float64{PathVerbMove, 0, 0, PathVerbLine, 100, 0, PathVerbLine, 100, 100, PathVerbClose}
	morphed := LerpPath(linePath, boxPath, 0.5, 16)
	if len(morphed) == 0 {
		t.Fatalf("expected non-empty morphed path")
	}
}
