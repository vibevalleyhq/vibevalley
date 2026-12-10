package gfx

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

// RenderSVGToRGBA rasterizes an SVG document string into an *image.RGBA using oksvg + rasterx (pure Go, CGO=0).
func RenderSVGToRGBA(svgText string, width, height int) (*image.RGBA, error) {
	return RenderSVGToRGBAWithBg(svgText, width, height, nil)
}

// RenderSVGToRGBAWithBg rasterizes an SVG document string into an *image.RGBA, optionally pre-filling bg.
func RenderSVGToRGBAWithBg(svgText string, width, height int, bg color.Color) (*image.RGBA, error) {
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("gfx: invalid raster size %dx%d", width, height)
	}
	icon, err := oksvg.ReadIconStream(strings.NewReader(svgText), oksvg.IgnoreErrorMode)
	if err != nil {
		return nil, fmt.Errorf("gfx: parse svg: %w", err)
	}
	icon.SetTarget(0, 0, float64(width), float64(height))
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	if bg != nil {
		draw.Draw(img, img.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)
	}
	scanner := rasterx.NewScannerGV(width, height, img, img.Bounds())
	dasher := rasterx.NewDasher(width, height, scanner)
	icon.Draw(dasher, 1.0)
	return img, nil
}

// RenderSVGToPNG rasterizes an SVG document string into PNG bytes using oksvg + rasterx.
func RenderSVGToPNG(svgText string, width, height int) ([]byte, error) {
	return RenderSVGToPNGWithBg(svgText, width, height, nil)
}

// RenderSVGToPNGWithBg rasterizes an SVG document string into PNG bytes, optionally pre-filling bg.
func RenderSVGToPNGWithBg(svgText string, width, height int, bg color.Color) ([]byte, error) {
	img, err := RenderSVGToRGBAWithBg(svgText, width, height, bg)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
