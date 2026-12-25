package chart

import (
	"image/color"
	"math"

	"vibevalley.dev/vibevalley/pkg/gfx"
)

// PNGOptions configures PNG rasterization of a chart.
type pngOptions struct {
	// Render overrides the chart RenderOptions (theme, measurer).
	Render *RenderOptions
	// Scale multiplies pixel dimensions (e.g. 2.0 for retina output). Values <= 0 default to 1.0.
	Scale float64
	// Transparent leaves the background transparent instead of filling with the theme background color.
	Transparent bool
}

// RenderPNG validates, renders, and rasterizes a Spec into PNG bytes using pure Go.
func renderPNG(spec *Spec, opts *RenderOptions) ([]byte, error) {
	return renderPNGWithOptions(spec, &pngOptions{Render: opts})
}

// RenderPNGWithOptions validates, renders, and rasterizes a Spec into PNG bytes with full options.
func renderPNGWithOptions(spec *Spec, opts *pngOptions) ([]byte, error) {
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
		renderOpts = defaultRenderOptions()
	}

	// oksvg requires concrete colors rather than CSS var(...) expressions.
	if renderOpts.Theme.CSSVariables {
		renderOpts.Theme = themeLight()
	}

	rendered, err := render(spec, &renderOpts)
	if err != nil {
		return nil, err
	}

	var bg *color.RGBA
	if !transparent {
		tokens := paintTokensFromMode(renderOpts.Theme)
		if rgb, ok := parseRGB(tokens.background); ok {
			c := color.RGBA{R: rgb.R, G: rgb.G, B: rgb.B, A: 255}
			bg = &c
		}
	}

	imgW := int(math.Max(math.Round(rendered.Width*scale), 1.0))
	imgH := int(math.Max(math.Round(rendered.Height*scale), 1.0))
	return rasterizeSVGToPNG(rendered.SVG, imgW, imgH, bg)
}

func rasterizeSVGToPNG(svg string, width, height int, bg *color.RGBA) ([]byte, error) {
	var bgColor color.Color
	if bg != nil {
		bgColor = *bg
	}
	out, err := gfx.RenderSVGToPNGWithBg(svg, width, height, bgColor)
	if err != nil {
		return nil, errRender("rasterize SVG to PNG", err)
	}
	return out, nil
}
