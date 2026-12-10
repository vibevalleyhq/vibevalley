package paint

import (
	"fmt"
	"image/color"
	"math"
	"vibevalley.dev/vibevalley/pkg/canvas"

	"vibevalley.dev/vibevalley/pkg/gfx"
)

// ExportPNG rasterizes ExportSVG(doc, dark) to PNG bytes via kit/gfx.
// scale defaults to 1.0 when <= 0 and is clamped to [0.25, 4.0].
func ExportPNG(doc *canvas.BoardDoc, dark bool, scale float64) ([]byte, error) {
	if scale <= 0 || !isFinite(scale) {
		scale = 1.0
	}
	scale = clampF64(scale, 0.25, 4.0)

	svgSrc := canvas.ExportSVG(doc, dark)
	bounds := canvas.ExportBounds(doc)
	w := int(math.Ceil(bounds.W * scale))
	h := int(math.Ceil(bounds.H * scale))
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}

	var bg color.Color
	bgHex := canvas.SVGPageHex(dark)
	if doc.Meta.Background != nil && *doc.Meta.Background != "" {
		bgHex = *doc.Meta.Background
	}
	if bgCol, ok := ParseHexColor(bgHex); ok {
		bg = color.NRGBA{R: bgCol.R, G: bgCol.G, B: bgCol.B, A: bgCol.A}
	}

	out, err := gfx.RenderSVGToPNGWithBg(svgSrc, w, h, bg)
	if err != nil {
		return nil, fmt.Errorf("export whiteboard png: %w", err)
	}
	return out, nil
}
