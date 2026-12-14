package mesh

import (
	"math"
	"testing"
)

func TestBridgeDeckHeight(t *testing.T) {
	bridge := BuildStoneArchBridge()
	// Sample the walking line down the middle of every rendered tread.
	var count int
	for _, f := range bridge.Faces {
		if f.Normal.Y < .999 || f.V[0].Z >= 0 || f.V[1].Z <= 0 {
			continue
		}
		x := (f.V[0].X + f.V[2].X) * .5
		for _, sample := range []float32{x, -x} {
			if h := BridgeDeckHeight(sample); math.Abs(float64(h-f.V[0].Y)) > 1e-5 {
				t.Errorf("helper at X=%v stands at %v, want deck at %v", sample, h, f.V[0].Y)
			}
		}
		count++
	}
	if count != bridgeTreads || BridgeDeckHeight(0) <= 0 || BridgeDeckHeight(2) != 0 || BridgeDeckHeight(-2) != 0 {
		t.Errorf("unexpected profile across %d treads", count)
	}
}

func TestArchitectureFaceNormals(t *testing.T) {
	for _, m := range []*Mesh{BuildMatouStudy(), BuildTimberWorkshop(), BuildStoneArchBridge(), buildBridgeRails()} {
		for i, f := range m.Faces {
			if n := f.Normal.LenSq(); !(n > .999 && n < 1.001) {
				t.Errorf("%s face %d has degenerate normal %+v", m.Name, i, f.Normal)
			}
		}
	}
}

func TestStoneArchClearance(t *testing.T) {
	bridge := BuildStoneArchBridge()
	// The underside runs from bank to bank across the full width of
	// the stair. Keep the middle open and below the walking line.
	covered := float32(0)
	for _, face := range bridge.Faces {
		if face.Normal.Y >= 0 || face.V[0].Z < bridgeHalfWidth || face.V[1].Z > -bridgeHalfWidth {
			continue
		}
		a, b := face.V[0], face.V[3]
		if a.X >= b.X || a.Y >= bridgeCrown(a.X) || b.Y >= bridgeCrown(b.X) {
			t.Fatalf("invalid vault span: %v to %v", a, b)
		}
		if a.X <= 0 && b.X >= 0 && min(a.Y, b.Y) < .75 {
			t.Fatalf("insufficient clearance at centre: %v to %v", a, b)
		}
		covered += b.X - a.X
	}
	if covered < 2 {
		t.Fatalf("vault span %v is narrower than the canal", covered)
	}
}
