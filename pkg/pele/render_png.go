package pele

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strings"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

// RenderSVGToPNG rasterizes an SVG document to PNG bytes using oksvg & rasterx (pure Go, CGO_ENABLED=0).
func RenderSVGToPNG(svg string, width, height int, bg color.RGBA) ([]byte, error) {
	if width <= 0 {
		width = 1
	}
	if height <= 0 {
		height = 1
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	if bg.A > 0 {
		draw.Draw(img, img.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)
	}

	cleaned := sanitizeSVGForOKSVG(svg)
	icon, err := oksvg.ReadIconStream(strings.NewReader(cleaned), oksvg.IgnoreErrorMode)
	if err != nil {
		return nil, fmt.Errorf("pele png parse svg: %w", err)
	}
	icon.SetTarget(0, 0, float64(width), float64(height))
	scanner := rasterx.NewScannerGV(width, height, img, img.Bounds())
	dasher := rasterx.NewDasher(width, height, scanner)
	icon.Draw(dasher, 1.0)

	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, fmt.Errorf("pele png encode: %w", err)
	}
	return out.Bytes(), nil
}

// PNG rasterizes the RenderResult to PNG bytes at the given pixel scale (e.g. 1.0 or 2.0).
func (r *RenderResult) PNG(scale float64) ([]byte, error) {
	if r == nil {
		return nil, fmt.Errorf("pele png: nil RenderResult")
	}
	if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		scale = 1.0
	}
	w := int(math.Ceil(math.Max(1.0, r.Width) * scale))
	h := int(math.Ceil(math.Max(1.0, r.Height) * scale))
	bg := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	if r.Theme != nil {
		pal := r.Theme.Palette()
		if cr, cg, cb, ok := ParseHexRGB(pal.Bg); ok {
			bg = color.RGBA{R: cr, G: cg, B: cb, A: 255}
		}
	}
	return RenderSVGToPNG(r.SVG, w, h, bg)
}

// sanitizeSVGForOKSVG strips XML/CSS features oksvg cannot parse (e.g. CSS var(), color-mix(), nested <svg> icons).
func sanitizeSVGForOKSVG(svg string) string {
	// Resolve any remaining CSS custom properties for CssVariables mode.
	pal := LightPalette()
	if strings.Contains(svg, "var(--") {
		r := strings.NewReplacer(
			"var(--_bg)", pal.Bg,
			"var(--_fg)", pal.Fg,
			"var(--_m)", pal.Muted,
			"var(--_l)", pal.Line,
			"var(--_s)", pal.Surface,
			"var(--_a)", pal.SurfaceAlt,
			"var(--_b)", pal.Border,
			"var(--_c)", pal.Accent,
			` style="rx:var(--_r)"`, ` rx="4"`,
			"rx:var(--_r);", "",
		)
		svg = r.Replace(svg)
	}
	return svg
}
