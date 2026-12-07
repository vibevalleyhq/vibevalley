package geom

import (
	"encoding/json"
	"math"
	"testing"
)

func almostEq(a, b, eps float64) bool {
	return math.Abs(a-b) <= eps
}

func TestPointAndVec2(t *testing.T) {
	a := NewPoint2(1, 2)
	b := NewPoint2(4, 6)
	if !almostEq(a.Distance(b), 5.0, 1e-9) {
		t.Fatalf("expected distance 5, got %v", a.Distance(b))
	}
	v := b.Sub(a)
	if v != NewVec2(3, 4) {
		t.Fatalf("unexpected sub: %+v", v)
	}
	if a.Offset(v) != b {
		t.Fatalf("offset round-trip mismatch")
	}
	u, ok := v.Normalized()
	if !ok || !almostEq(u.Length(), 1.0, 1e-9) {
		t.Fatalf("unexpected normalized: %+v, %v", u, ok)
	}
	if _, ok := Vec2Zero.Normalized(); ok {
		t.Fatalf("zero vector must not normalize")
	}
	if v.Perp() != NewVec2(-4, 3) {
		t.Fatalf("unexpected perp: %+v", v.Perp())
	}
	if !almostEq(v.Dot(v.Perp()), 0, 1e-9) {
		t.Fatalf("perp must be orthogonal")
	}
}

func TestRect2AndRotation(t *testing.T) {
	r := Rect2FromCorners(NewPoint2(10, 20), NewPoint2(2, 5))
	if r != NewRect2(2, 5, 8, 15) {
		t.Fatalf("unexpected from_corners: %+v", r)
	}
	if r.Center() != NewPoint2(6, 12.5) {
		t.Fatalf("unexpected center: %+v", r.Center())
	}
	if !r.ContainsPoint(NewPoint2(2, 5)) || !r.ContainsPoint(NewPoint2(10, 20)) {
		t.Fatalf("boundary points must be contained")
	}
	if !r.ContainsRect(NewRect2(3, 6, 4, 5)) {
		t.Fatalf("inner rect must be contained")
	}
	expanded := r.Expand(2)
	if expanded != NewRect2(0, 3, 12, 19) {
		t.Fatalf("unexpected expand: %+v", expanded)
	}
	u := r.Union(NewRect2(15, 0, 5, 5))
	if u != NewRect2(2, 0, 18, 20) {
		t.Fatalf("unexpected union: %+v", u)
	}
	if !r.Intersects(NewRect2(10, 20, 2, 2)) {
		t.Fatalf("touching edge should intersect for Rect2")
	}
	if !r.IntersectsWithMargin(NewRect2(11, 20, 2, 2), 2.0) {
		t.Fatalf("margin intersection expected")
	}

	p := NewPoint2(10, 0)
	rot := RotatePoint(p, Point2Zero, 90)
	if !almostEq(rot.X, 0, 1e-9) || !almostEq(rot.Y, 10, 1e-9) {
		t.Fatalf("unexpected rotated point: %+v", rot)
	}
	back := UnrotatePoint(rot, Point2Zero, 90)
	if !almostEq(back.X, p.X, 1e-9) || !almostEq(back.Y, p.Y, 1e-9) {
		t.Fatalf("unrotate mismatch: %+v", back)
	}

	bbox := RotatedBBox(NewRect2(0, 0, 10, 20), 90)
	if !almostEq(bbox.W, 20, 1e-9) || !almostEq(bbox.H, 10, 1e-9) {
		t.Fatalf("unexpected 90deg rotated bbox: %+v", bbox)
	}
}

func TestRect2FMinus(t *testing.T) {
	outer := NewRect2F(0, 0, 100, 100)
	cut := NewRect2F(20, 30, 40, 20)
	parts := outer.Minus(cut, nil)
	if len(parts) != 4 {
		t.Fatalf("expected 4 disjoint pieces, got %d: %+v", len(parts), parts)
	}
	var area float32
	for _, p := range parts {
		if p.Intersects(cut) {
			t.Fatalf("piece %+v intersects cut %+v", p, cut)
		}
		area += p.W * p.H
	}
	expected := outer.W*outer.H - cut.W*cut.H
	if math.Abs(float64(area-expected)) > 1e-3 {
		t.Fatalf("expected remaining area %v, got %v", expected, area)
	}

	disjoint := outer.Minus(NewRect2F(200, 200, 10, 10), nil)
	if len(disjoint) != 1 || disjoint[0] != outer {
		t.Fatalf("disjoint minus should return original rect, got %+v", disjoint)
	}
}

func TestAffine2DAndVec3AndColor(t *testing.T) {
	m := Translate2D(10, 20).Mul(Scale2D(2, 3))
	p := m.Apply(NewPoint2(4, 5))
	if !almostEq(p.X, 18, 1e-9) || !almostEq(p.Y, 35, 1e-9) {
		t.Fatalf("unexpected transform: %+v", p)
	}
	inv, ok := m.Invert()
	if !ok {
		t.Fatalf("expected invertible matrix")
	}
	back := inv.Apply(p)
	if !almostEq(back.X, 4, 1e-9) || !almostEq(back.Y, 5, 1e-9) {
		t.Fatalf("inverse round-trip mismatch: %+v", back)
	}

	xAxis := NewVec3(1, 0, 0)
	yAxis := NewVec3(0, 1, 0)
	if z := xAxis.Cross(yAxis); z != NewVec3(0, 0, 1) {
		t.Fatalf("unexpected cross: %+v", z)
	}

	c := HexRGB(0x336699).WithAlpha(0.5)
	if math.Abs(float64(c.A-0.5)) > 1e-6 {
		t.Fatalf("unexpected alpha: %+v", c)
	}
	raw, err := json.Marshal(NewRect2(1, 2, 3, 4))
	if err != nil {
		t.Fatalf("json marshal: %v", err)
	}
	var decoded Rect2
	if err := json.Unmarshal(raw, &decoded); err != nil || decoded != NewRect2(1, 2, 3, 4) {
		t.Fatalf("json roundtrip failed: %v %+v", err, decoded)
	}
}
