package gfx_test

import (
	"bytes"
	"image/color"
	"image/png"
	"testing"

	"vibevalley.dev/vibevalley/pkg/gfx"
)

func TestSVGRasterization(t *testing.T) {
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
