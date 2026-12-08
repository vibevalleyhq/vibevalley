package gfx_test

import (
	"bytes"
	"image/color"
	"image/png"
	"testing"

	"vibevalley.dev/vibevalley/kit/gfx"
	"vibevalley.dev/vibevalley/kit/gfx/style"
)

func TestPathOpsToUIPathAndSVGRasterization(t *testing.T) {
	ops := style.ParsePathData("M0 0 L20 0 L20 20 Z")
	p := gfx.PathOpsToUIPath(ops)
	if p == nil {
		t.Fatal("expected non-nil ui.Path")
	}

	c := gfx.ToUIColor(style.Color{R: 0.5, G: 0.25, B: 0.75, A: 1})
	if c.A != 255 {
		t.Fatalf("unexpected alpha %d", c.A)
	}

	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="32" height="32" viewBox="0 0 32 32"><rect x="4" y="4" width="24" height="24" fill="#4d7a2a"/></svg>`
	bg := color.RGBA{R: 252, G: 252, B: 251, A: 255}
	raw, err := gfx.RenderSVGToPNGWithBg(svg, 32, 32, bg)
	if err != nil {
		t.Fatalf("RenderSVGToPNGWithBg: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	if img.Bounds().Dx() != 32 || img.Bounds().Dy() != 32 {
		t.Fatalf("unexpected rasterized size: %v", img.Bounds())
	}
}
