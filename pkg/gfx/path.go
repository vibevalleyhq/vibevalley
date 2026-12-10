// Package gfx provides VibeValley's pure-Go 2D graphics helpers:
//   - kit/gfx/style: CSS Color 4 named colors, gradients, filters, fonts, SVG path parsing
//   - PathVerb -> mygo/ui.Path conversion and centralized oksvg + rasterx SVG-to-RGBA/PNG rasterization
package gfx

import (
	"math"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vibevalley.dev/vibevalley/pkg/gfx/style"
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

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
