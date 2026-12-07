package style

import (
	"math"
	"testing"
)

func TestColorsNamedHexRGBHSL(t *testing.T) {
	c, ok := NamedColor("rebeccapurple")
	if !ok || math.Abs(c.R-0x66/255.0) > 1e-6 || math.Abs(c.G-0x33/255.0) > 1e-6 || math.Abs(c.B-0x99/255.0) > 1e-6 {
		t.Fatalf("unexpected rebeccapurple: %+v ok=%v", c, ok)
	}
	tr, ok := NamedColor("transparent")
	if !ok || tr.A != 0 {
		t.Fatalf("expected transparent alpha=0")
	}
	c2, err := ReadColor("#336699cc")
	if err != nil || math.Abs(c2.A-0xcc/255.0) > 1e-6 {
		t.Fatalf("hex parse failed: %+v err=%v", c2, err)
	}
	c3, err := ReadColor("rgba(255, 128, 0, 0.5)")
	if err != nil || math.Abs(c3.R-1.0) > 1e-6 || math.Abs(c3.A-0.5) > 1e-6 {
		t.Fatalf("rgba parse failed: %+v err=%v", c3, err)
	}
	c4, err := ReadColor("hsl(120deg, 100%, 50%)")
	if err != nil || c4.G < 0.99 || c4.R > 0.01 || c4.B > 0.01 {
		t.Fatalf("hsl green failed: %+v err=%v", c4, err)
	}
}

func TestGradientFilterFontAndSVGPath(t *testing.T) {
	g, err := ParseGradient("linear-gradient(90deg, red, blue 50%, rgba(0, 255, 0, 0))")
	if err != nil {
		t.Fatalf("ParseGradient: %v", err)
	}
	paint := g.Resolve(200, 100, 16)
	if paint.Kind != PaintLinear || len(paint.Stops) < 3 {
		t.Fatalf("unexpected resolved gradient: %+v", paint)
	}

	rg, err := ParseGradient("radial-gradient(circle farthest-corner at 25% 75%, #fff, #000)")
	if err != nil {
		t.Fatalf("ParseGradient radial: %v", err)
	}
	rp := rg.Resolve(200, 100, 16)
	if rp.Kind != PaintRadial || math.Abs(rp.Center[0]-50) > 1e-6 || math.Abs(rp.Center[1]-75) > 1e-6 {
		t.Fatalf("unexpected radial paint: %+v", rp)
	}

	steps, err := ParseFilter("blur(4px) brightness(120%) drop-shadow(2px 4px 6px rgba(0,0,0,0.4)) hue-rotate(45deg)")
	if err != nil || len(steps) != 4 {
		t.Fatalf("ParseFilter failed: %v steps=%d", err, len(steps))
	}

	f, err := ParseFont("italic bold 18px/1.4 'Inter', sans-serif")
	if err != nil || !f.Italic || f.Weight != 700 || f.Size != 18 {
		t.Fatalf("ParseFont failed: %+v err=%v", f, err)
	}

	ops := ParsePathData("M 10 20 L 50 20 A 10 10 0 0 1 60 30 Q 60 50 40 50 C 30 50 20 40 10 20 Z")
	if len(ops) < 15 || ops[0] != PathVerbMove || ops[len(ops)-1] != PathVerbClose {
		t.Fatalf("unexpected SVG path ops: %v", ops)
	}
}
