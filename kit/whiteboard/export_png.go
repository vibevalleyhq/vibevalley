package whiteboard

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

// ExportPNG rasterizes ExportSVG(doc, dark) to PNG bytes via oksvg + rasterx + image/png.
// scale defaults to 1.0 when <= 0 and is clamped to [0.25, 4.0].
func ExportPNG(doc *BoardDoc, dark bool, scale float64) ([]byte, error) {
	if scale <= 0 || !isFinite(scale) {
		scale = 1.0
	}
	scale = clampF64(scale, 0.25, 4.0)

	svgSrc := ExportSVG(doc, dark)
	icon, err := oksvg.ReadIconStream(strings.NewReader(svgSrc), oksvg.IgnoreErrorMode)
	if err != nil {
		return nil, fmt.Errorf("parse whiteboard svg: %w", err)
	}

	bounds := ExportBounds(doc)
	w := int(math.Ceil(bounds.W * scale))
	h := int(math.Ceil(bounds.H * scale))
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bgHex := svgColorsForMode(dark).page
	if doc.Meta.Background != nil && *doc.Meta.Background != "" {
		bgHex = *doc.Meta.Background
	}
	if bgCol, ok := ParseHexColor(bgHex); ok {
		c := color.NRGBA{R: bgCol.R, G: bgCol.G, B: bgCol.B, A: bgCol.A}
		draw.Draw(img, img.Bounds(), &image.Uniform{C: c}, image.Point{}, draw.Src)
	}

	icon.SetTarget(0, 0, float64(w), float64(h))
	scanner := rasterx.NewScannerGV(w, h, img, img.Bounds())
	dasher := rasterx.NewDasher(w, h, scanner)
	icon.Draw(dasher, 1.0)

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("encode whiteboard png: %w", err)
	}
	return buf.Bytes(), nil
}
