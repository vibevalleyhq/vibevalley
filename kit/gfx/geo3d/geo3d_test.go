package geo3d

import (
	"math"
	"testing"
)

func TestPrimitivesAndCurvesAndProjection(t *testing.T) {
	box := Box(2, 2, 2)
	if len(box.Positions) != 72 || len(box.Indices) != 36 {
		t.Fatalf("unexpected box buffer sizes: pos=%d idx=%d", len(box.Positions), len(box.Indices))
	}
	sph := Sphere(1.0, 12, 8)
	if len(sph.Positions) == 0 || len(sph.Indices) == 0 {
		t.Fatalf("expected non-empty sphere geometry")
	}
	cyl := Cylinder(0.5, 1.0, 2.0, 12)
	if len(cyl.Indices) == 0 {
		t.Fatalf("expected non-empty cylinder geometry")
	}
	tor := Torus(1.0, 0.3, 8, 12)
	if len(tor.Indices) == 0 {
		t.Fatalf("expected non-empty torus geometry")
	}
	tub := Tube([]Vec3{{0, 0, 0}, {1, 1, 0}, {2, 0, 1}, {3, 1, 0}}, false, 10, 0.2, 6)
	if len(tub.Indices) == 0 {
		t.Fatalf("expected non-empty tube geometry")
	}

	contour := SampleSVGOutline("M 0 0 L 2 0 L 2 2 L 0 2 Z", 6)
	if len(contour) != 4 {
		t.Fatalf("expected 4 outline points, got %d", len(contour))
	}
	ext := ExtrudePolygon(contour, 1.0)
	if len(ext.Positions) == 0 {
		t.Fatalf("expected extruded mesh positions")
	}

	view := LookAt(Vec3{3, 2, 4}, Vec3{0, 0, 0}, Vec3{0, 1, 0})
	proj := Perspective(math.Pi/3, 16.0/9.0, 0.1, 100.0)
	tris := ProjectMesh(box, RotateY(0.4), proj.Mul(view), Vec3{1, 2, 1}, 640, 360)
	if len(tris) == 0 {
		t.Fatalf("expected visible projected triangles")
	}
}
