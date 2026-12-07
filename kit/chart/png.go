package chart

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strings"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

// PNGOptions configures PNG rasterization of a chart.
type PNGOptions struct {
	// Render overrides the chart RenderOptions (theme, measurer).
	Render *RenderOptions
	// Scale multiplies pixel dimensions (e.g. 2.0 for retina output). Values <= 0 default to 1.0.
	Scale float64
	// Transparent leaves the background transparent instead of filling with the theme background color.
	Transparent bool
}

// RenderPNG validates, renders, and rasterizes a ChartSpec into PNG bytes using pure Go.
func RenderPNG(spec *ChartSpec, opts *RenderOptions) ([]byte, error) {
	return RenderPNGWithOptions(spec, &PNGOptions{Render: opts})
}

// RenderPNGWithOptions validates, renders, and rasterizes a ChartSpec into PNG bytes with full options.
func RenderPNGWithOptions(spec *ChartSpec, opts *PNGOptions) ([]byte, error) {
	var renderOpts RenderOptions
	scale := 1.0
	transparent := false
	if opts != nil {
		renderOpts = resolveRenderOptions(opts.Render)
		if opts.Scale > 0 && isFinite(opts.Scale) {
			scale = clampFloat(opts.Scale, 0.25, 4.0)
		}
		transparent = opts.Transparent
	} else {
		renderOpts = DefaultRenderOptions()
	}

	// oksvg requires concrete colors rather than CSS var(...) expressions.
	if renderOpts.Theme.CSSVariables {
		renderOpts.Theme = ThemeLight()
	}

	rendered, err := Render(spec, &renderOpts)
	if err != nil {
		return nil, err
	}

	var bg *color.RGBA
	if !transparent {
		tokens := paintTokensFromMode(renderOpts.Theme)
		if rgb, ok := ParseRGB(tokens.background); ok {
			c := color.RGBA{R: rgb.R, G: rgb.G, B: rgb.B, A: 255}
			bg = &c
		}
	}

	imgW := int(math.Max(math.Round(rendered.Width*scale), 1.0))
	imgH := int(math.Max(math.Round(rendered.Height*scale), 1.0))
	return rasterizeSVGToPNG(rendered.SVG, imgW, imgH, bg)
}

// RenderJSONPNG parses a JSON/JSONC chart specification and renders it to PNG bytes.
func RenderJSONPNG(input string, opts *RenderOptions) ([]byte, error) {
	spec, err := ParseSpec(input)
	if err != nil {
		return nil, err
	}
	return RenderPNG(spec, opts)
}

// RenderPNGFromSVG rasterizes an SVG document into PNG bytes of size width x height.
// Pass bg == nil for a transparent background.
func RenderPNGFromSVG(svg string, width, height int, bg *color.RGBA) ([]byte, error) {
	if width <= 0 || height <= 0 {
		return nil, errInvalidDimension("png", "width and height must be positive")
	}
	return rasterizeSVGToPNG(svg, width, height, bg)
}

func rasterizeSVGToPNG(svg string, width, height int, bg *color.RGBA) ([]byte, error) {
	icon, err := oksvg.ReadIconStream(strings.NewReader(svg), oksvg.IgnoreErrorMode)
	if err != nil {
		return nil, errRender("parse SVG for PNG rasterization", err)
	}
	icon.SetTarget(0, 0, float64(width), float64(height))

	rgba := image.NewRGBA(image.Rect(0, 0, width, height))
	if bg != nil {
		draw.Draw(rgba, rgba.Bounds(), &image.Uniform{C: *bg}, image.Point{}, draw.Src)
	}

	scanner := rasterx.NewScannerGV(width, height, rgba, rgba.Bounds())
	dasher := rasterx.NewDasher(width, height, scanner)
	icon.Draw(dasher, 1.0)

	var buf bytes.Buffer
	if err := png.Encode(&buf, rgba); err != nil {
		return nil, errRender("encode PNG", err)
	}
	return buf.Bytes(), nil
}
