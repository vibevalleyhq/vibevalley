// Package gfx unifies VibeValley's pure-Go 2D/3D graphics engines:
//   - kit/gfx/marks: rough hand-drawn geometry and IEEE-754 Dolly marks
//   - kit/gfx/style: CSS Color 4 named colors, gradients, filters, fonts, SVG path parsing
//   - kit/gfx/geo3d: 3D procedural geometry, curves, extrusion, and projection
//
// Plus dual rendering helpers bridging PathVerb streams, Rough cubics, and projected 3D
// meshes directly to mygo/ui (*ui.Painter) and offline SVG/PNG export (oksvg + rasterx).
package gfx

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"

	"vibevalley.dev/vibevalley/kit/gfx/geo3d"
	"vibevalley.dev/vibevalley/kit/gfx/marks"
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

// PathOpsToUIPath converts a compact PathVerb float64 stream (from marks or style.ParsePathData)
// into a mygo/ui.Path ready for GPU FillPath / StrokePath.
func PathOpsToUIPath(ops []float64) *ui.Path {
	p := &ui.Path{}
	i := 0
	for i < len(ops) {
		verb := ops[i]
		i++
		switch verb {
		case marks.PathVerbMove:
			if i+2 > len(ops) {
				return p
			}
			p.MoveTo(float32(ops[i]), float32(ops[i+1]))
			i += 2
		case marks.PathVerbLine:
			if i+2 > len(ops) {
				return p
			}
			p.LineTo(float32(ops[i]), float32(ops[i+1]))
			i += 2
		case marks.PathVerbQuad:
			if i+4 > len(ops) {
				return p
			}
			p.QuadTo(float32(ops[i]), float32(ops[i+1]), float32(ops[i+2]), float32(ops[i+3]))
			i += 4
		case marks.PathVerbCubic:
			if i+6 > len(ops) {
				return p
			}
			p.CubeTo(float32(ops[i]), float32(ops[i+1]), float32(ops[i+2]), float32(ops[i+3]), float32(ops[i+4]), float32(ops[i+5]))
			i += 6
		case marks.PathVerbClose:
			p.Close()
		default:
			return p
		}
	}
	return p
}

// CubicsToUIPath converts rough marks.CubicSegment chains into a mygo/ui.Path.
func CubicsToUIPath(segs []marks.CubicSegment) *ui.Path {
	p := &ui.Path{}
	for _, s := range segs {
		p.MoveTo(float32(s.P0.X), float32(s.P0.Y))
		p.CubeTo(float32(s.C1.X), float32(s.C1.Y), float32(s.C2.X), float32(s.C2.Y), float32(s.P3.X), float32(s.P3.Y))
	}
	return p
}

// PaintProjectedMesh draws a depth-sorted 3D projected triangle mesh onto a mygo/ui.Painter.
func PaintProjectedMesh(p *ui.Painter, tris []geo3d.ProjectedTri, baseColor style.Color, offsetX, offsetY float32) {
	if p == nil {
		return
	}
	for _, tri := range tris {
		path := &ui.Path{}
		path.MoveTo(offsetX+float32(tri.Points[0][0]), offsetY+float32(tri.Points[0][1]))
		path.LineTo(offsetX+float32(tri.Points[1][0]), offsetY+float32(tri.Points[1][1]))
		path.LineTo(offsetX+float32(tri.Points[2][0]), offsetY+float32(tri.Points[2][1]))
		path.Close()
		shaded := style.Color{
			R: clamp01(baseColor.R * tri.Shade),
			G: clamp01(baseColor.G * tri.Shade),
			B: clamp01(baseColor.B * tri.Shade),
			A: baseColor.A,
		}
		p.FillPath(path, ToUIColor(shaded))
	}
}

// ProjectedMeshToSVG exports a projected 3D triangle mesh as a standalone SVG document.
func ProjectedMeshToSVG(tris []geo3d.ProjectedTri, baseColor style.Color, width, height float64) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%g" height="%g" viewBox="0 0 %g %g">`, width, height, width, height)
	for _, tri := range tris {
		shaded := style.Color{
			R: clamp01(baseColor.R * tri.Shade),
			G: clamp01(baseColor.G * tri.Shade),
			B: clamp01(baseColor.B * tri.Shade),
			A: baseColor.A,
		}
		fmt.Fprintf(&b, `<polygon points="%.2f,%.2f %.2f,%.2f %.2f,%.2f" fill="%s"/>`,
			tri.Points[0][0], tri.Points[0][1],
			tri.Points[1][0], tri.Points[1][1],
			tri.Points[2][0], tri.Points[2][1],
			shaded.CSSText())
	}
	b.WriteString(`</svg>`)
	return b.String()
}

// RenderSVGToRGBA rasterizes an SVG document string into an *image.RGBA using oksvg + rasterx (pure Go, CGO=0).
func RenderSVGToRGBA(svgText string, width, height int) (*image.RGBA, error) {
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("gfx: invalid raster size %dx%d", width, height)
	}
	icon, err := oksvg.ReadIconStream(strings.NewReader(svgText))
	if err != nil {
		return nil, fmt.Errorf("gfx: parse svg: %w", err)
	}
	icon.SetTarget(0, 0, float64(width), float64(height))
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	scanner := rasterx.NewScannerGV(width, height, img, img.Bounds())
	dasher := rasterx.NewDasher(width, height, scanner)
	icon.Draw(dasher, 1.0)
	return img, nil
}

// RenderSVGToPNG rasterizes an SVG document string into PNG bytes using oksvg + rasterx.
func RenderSVGToPNG(svgText string, width, height int) ([]byte, error) {
	img, err := RenderSVGToRGBA(svgText, width, height)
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
