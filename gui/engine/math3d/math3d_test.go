package math3d

import (
	"math"
	"testing"
)

func TestIsoCameraRoundTripGroundPlane(t *testing.T) {
	cam := NewIsoCamera(float32(30 * math.Pi / 180))
	cam.FitViewport(960, 540, 16)
	cam.Zoom = 1.25
	cam.PanX = 32
	cam.PanY = -18

	offsetX, offsetY := float32(480), float32(270)
	cases := [][2]float32{
		{0, 0},
		{8, 8},
		{15.5, 3.25},
		{2.75, 13.5},
	}
	for _, tc := range cases {
		p := V3(tc[0], 0, tc[1])
		sx, sy, _ := cam.Project(p, offsetX, offsetY)
		wx, wz := cam.ScreenToWorld(sx, sy, offsetX, offsetY, 0)
		if math.Abs(float64(wx-tc[0])) > 1e-3 || math.Abs(float64(wz-tc[1])) > 1e-3 {
			t.Fatalf("round-trip mismatch for (%v,%v): got (%v,%v)", tc[0], tc[1], wx, wz)
		}
	}
}

func TestTransformApplyAndNormals(t *testing.T) {
	tr := Transform{
		Pos:   V3(4, 1, 6),
		Scale: V3(2, 2, 2),
		Yaw:   float32(math.Pi / 2),
	}
	got := tr.Apply(V3(1, 0, 0))
	// RotateY(pi/2) maps (2, 0, 0) -> (0, 0, -2), plus (4, 1, 6) -> (4, 1, 4).
	if math.Abs(float64(got.X-4)) > 1e-4 || math.Abs(float64(got.Y-1)) > 1e-4 || math.Abs(float64(got.Z-4)) > 1e-4 {
		t.Fatalf("Transform.Apply unexpected result: %+v", got)
	}
	n := tr.ApplyNormal(V3(1, 0, 0))
	if math.Abs(float64(n.X)) > 1e-4 || math.Abs(float64(n.Z+1)) > 1e-4 {
		t.Fatalf("Transform.ApplyNormal unexpected result: %+v", n)
	}
}

func TestColorRGBToStyleColor(t *testing.T) {
	c := HexRGB(0xECEEE7)
	sc := c.ToStyleColor(1.0)
	if sc.R != 0xEC || sc.G != 0xEE || sc.B != 0xE7 || sc.A != 0xFF {
		t.Fatalf("unexpected RGBA: %+v", sc)
	}
}
