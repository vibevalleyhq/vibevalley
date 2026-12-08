// Package gfx provides VibeValley's pure-Go 2D graphics helpers:
//   - kit/gfx/style: CSS Color 4 named colors, gradients, filters, fonts, SVG path parsing
//   - PathVerb -> mygo/ui.Path conversion and centralized oksvg + rasterx SVG-to-RGBA/PNG rasterization
package gfx

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"

	"vibevalley.dev/vibevalley/kit/gfx/style"
)

// ToUIColor converts a style.Color into a mygo/style.Color.
func ToUIColor(c style.Color) mygostyle.Color {
	return mygostyle.RGBA(
		uint8(math.Round(clamp01(c.R)*255)),
		uint8(math.Round(clamp01(c.G)*255)),
		uint8(math.Round(clamp01(c.B)*255)),
		float32(clamp01(c.A)),
	)
}

// PathOpsToUIPath converts a compact PathVerb float64 stream (from style.ParsePathData)
// into a mygo/ui.Path ready for GPU FillPath / StrokePath.
func PathOpsToUIPath(ops []float64) *ui.Path {
	p := &ui.Path{}
	i := 0
	for i < len(ops) {
		verb := ops[i]
		i++
		switch verb {
		case style.PathVerbMove:
			if i+2 > len(ops) {
				return p
			}
			p.MoveTo(float32(ops[i]), float32(ops[i+1]))
			i += 2
		case style.PathVerbLine:
			if i+2 > len(ops) {
				return p
			}
			p.LineTo(float32(ops[i]), float32(ops[i+1]))
			i += 2
		case style.PathVerbQuad:
			if i+4 > len(ops) {
				return p
			}
			p.QuadTo(float32(ops[i]), float32(ops[i+1]), float32(ops[i+2]), float32(ops[i+3]))
			i += 4
		case style.PathVerbCubic:
			if i+6 > len(ops) {
				return p
			}
			p.CubeTo(float32(ops[i]), float32(ops[i+1]), float32(ops[i+2]), float32(ops[i+3]), float32(ops[i+4]), float32(ops[i+5]))
			i += 6
		case style.PathVerbClose:
			p.Close()
		default:
			return p
		}
	}
	return p
}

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

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
