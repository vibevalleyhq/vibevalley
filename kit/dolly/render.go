package dolly

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os/exec"
	"runtime"
	"strings"
	"sync"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vibevalley.dev/vibevalley/kit/gfx"
	"vibevalley.dev/vibevalley/kit/gfx/style"
)

const (
	defaultWidth    = 640.0
	defaultHeight   = 240.0
	systemFontStack = "PingFang SC, SF Pro Text, sans-serif"
)

type renderCtx struct {
	t      float64
	theme  ThemeColors
	tracks []DollyTrack
	defs   strings.Builder
	defSeq int
}

func (c *renderCtx) resolvePaint(p *DollyPaint, fallback string) string {
	if p == nil {
		return fallback
	}
	if p.Gradient != nil {
		id := c.emitGradient(p.Gradient)
		return fmt.Sprintf("url(#%s)", id)
	}
	if p.Color == "" {
		return fallback
	}
	return c.theme.ResolveCSSVar(p.Color)
}

func (c *renderCtx) emitGradient(g *DollyGradient) string {
	gid := sanitizeID(g.ID)
	if g.Kind == "radialGradient" {
		cx, cy, r := 0.5, 0.5, 0.5
		if g.CX != nil {
			cx = *g.CX
		}
		if g.CY != nil {
			cy = *g.CY
		}
		if g.R != nil {
			r = *g.R
		}
		fmt.Fprintf(&c.defs, `<radialGradient id="%s" cx="%s" cy="%s" r="%s">`, gid, pctAttr(cx), pctAttr(cy), pctAttr(r))
		for _, s := range g.Stops {
			op := ""
			if s.Opacity != nil {
				op = fmt.Sprintf(` stop-opacity="%.3f"`, *s.Opacity)
			}
			fmt.Fprintf(&c.defs, `<stop offset="%s" stop-color="%s"%s/>`, pctAttr(s.Offset), escapeAttr(s.Color), op)
		}
		c.defs.WriteString(`</radialGradient>`)
		return gid
	}
	x1, y1, x2, y2 := 0.0, 0.0, 1.0, 0.0
	if g.X1 != nil {
		x1 = *g.X1
	}
	if g.Y1 != nil {
		y1 = *g.Y1
	}
	if g.X2 != nil {
		x2 = *g.X2
	}
	if g.Y2 != nil {
		y2 = *g.Y2
	}
	fmt.Fprintf(&c.defs, `<linearGradient id="%s" x1="%s" y1="%s" x2="%s" y2="%s">`, gid, pctAttr(x1), pctAttr(y1), pctAttr(x2), pctAttr(y2))
	for _, s := range g.Stops {
		op := ""
		if s.Opacity != nil {
			op = fmt.Sprintf(` stop-opacity="%.3f"`, *s.Opacity)
		}
		fmt.Fprintf(&c.defs, `<stop offset="%s" stop-color="%s"%s/>`, pctAttr(s.Offset), escapeAttr(s.Color), op)
	}
	c.defs.WriteString(`</linearGradient>`)
	return gid
}

func (c *renderCtx) emitShadowFilter(shadows []DollyShadow) string {
	c.defSeq++
	fid := fmt.Sprintf("dolly_shadow_%d", c.defSeq)
	fmt.Fprintf(&c.defs, `<filter id="%s" x="-35%%" y="-35%%" width="170%%" height="170%%">`, fid)
	for i, s := range shadows {
		blur := s.Blur
		if blur == 0 {
			blur = 8.0
		}
		stdDev := math.Max(0, blur*0.5)
		op := 1.0
		if s.Opacity != nil {
			op = math.Max(0, math.Min(1, *s.Opacity))
		}
		col := s.Color
		if col == "" {
			col = "rgba(28, 25, 23, 0.16)"
		}
		fmt.Fprintf(&c.defs, `<feGaussianBlur in="SourceAlpha" stdDeviation="%.2f" result="b_%d"/><feOffset in="b_%d" dx="%.2f" dy="%.2f" result="o_%d"/><feFlood flood-color="%s" flood-opacity="%.3f" result="f_%d"/><feComposite in="f_%d" in2="o_%d" operator="in" result="c_%d"/>`,
			stdDev, i, i, s.DX, s.DY, i, escapeAttr(col), op, i, i, i, i)
	}
	c.defs.WriteString(`<feMerge>`)
	for i := range shadows {
		fmt.Fprintf(&c.defs, `<feMergeNode in="c_%d"/>`, i)
	}
	c.defs.WriteString(`<feMergeNode in="SourceGraphic"/></feMerge></filter>`)
	return fid
}

func (c *renderCtx) emitClipRect(x, y, w, h, r float64) string {
	c.defSeq++
	cid := fmt.Sprintf("dolly_clip_%d", c.defSeq)
	fmt.Fprintf(&c.defs, `<clipPath id="%s"><rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="%.2f"/></clipPath>`, cid, x, y, w, h, r)
	return cid
}

// EvaluateFrame deterministically evaluates spec at tSecs and renders an SVG frame string.
func EvaluateFrame(spec *DollySceneSpec, tSecs float64, dark bool) (string, error) {
	if spec == nil {
		return "", &DollyError{Kind: "spec", Message: "nil scene spec"}
	}
	t := UseTime(tSecs)
	width := defaultWidth
	if spec.Width != nil && *spec.Width > 0 {
		width = *spec.Width
	}
	height := defaultHeight
	if spec.Height != nil && *spec.Height > 0 {
		height = *spec.Height
	}
	theme := NewThemeColors(dark)
	bg := spec.Background
	if bg == "" {
		bg = theme.BG
	} else {
		bg = theme.ResolveCSSVar(bg)
	}

	ctx := &renderCtx{t: t, theme: theme, tracks: spec.Tracks}
	for i := range spec.Gradients {
		ctx.emitGradient(&spec.Gradients[i])
	}
	for i := range spec.Masks {
		m := &spec.Masks[i]
		mid := sanitizeID(m.ID)
		var inner strings.Builder
		for j := range m.Children {
			renderNodeSVG(&m.Children[j], ctx, width, height, 0, 0, nil, &inner)
		}
		fmt.Fprintf(&ctx.defs, `<mask id="%s">%s</mask>`, mid, inner.String())
	}

	var body strings.Builder
	if spec.Camera != nil {
		camX := EvalAnimNumber(spec.Camera.X, t)
		camY := EvalAnimNumber(spec.Camera.Y, t)
		camZoom := 1.0
		if spec.Camera.Zoom != nil {
			z := EvalAnimNumber(spec.Camera.Zoom, t)
			if isFinite(z) && z > 0.01 {
				camZoom = z
			}
		}
		camRot := EvalAnimNumber(spec.Camera.Rotation, t)
		fmt.Fprintf(&body, `<g transform="translate(%.2f, %.2f) scale(%.4f) rotate(%.2f) translate(%.2f, %.2f)">`,
			width*0.5-camX, height*0.5-camY, camZoom, camRot, -width*0.5, -height*0.5)
		renderNodeSVG(&spec.Root, ctx, width, height, 0, 0, nil, &body)
		body.WriteString(`</g>`)
	} else {
		renderNodeSVG(&spec.Root, ctx, width, height, 0, 0, nil, &body)
	}

	defsBlock := ""
	if ctx.defs.Len() > 0 {
		defsBlock = "<defs>" + ctx.defs.String() + "</defs>"
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.2f %.2f">%s<rect x="0" y="0" width="%.2f" height="%.2f" fill="%s"/>%s</svg>`,
		width, height, width, height, defsBlock, width, height, escapeAttr(bg), body.String()), nil
}

// RenderPosterPNG renders a DollySceneSpec at tSecs to PNG bytes via oksvg + rasterx.
func RenderPosterPNG(spec *DollySceneSpec, tSecs float64, dark bool) ([]byte, error) {
	svgStr, err := EvaluateFrame(spec, tSecs, dark)
	if err != nil {
		return nil, err
	}
	w := int(defaultWidth)
	h := int(defaultHeight)
	if spec.Width != nil && *spec.Width > 0 {
		w = int(math.Round(*spec.Width))
	}
	if spec.Height != nil && *spec.Height > 0 {
		h = int(math.Round(*spec.Height))
	}
	return gfx.RenderSVGToPNG(svgStr, w, h)
}

// RenderRGBA renders frameIdx of spec at fps into a tightly packed width x height RGBA image,
// applying gradients, rounded clips, shadows, and any configured PostFX (bloom glow, film grain, vignette).
func RenderRGBA(spec *DollySceneSpec, frameIdx int, fps float64, width, height int, dark bool) (*image.RGBA, error) {
	if fps <= 0 || !isFinite(fps) {
		fps = 30.0
	}
	if frameIdx < 0 {
		frameIdx = 0
	}
	tSecs := float64(frameIdx) / fps
	img, err := RenderRGBAAt(spec, tSecs, width, height, dark)
	if err != nil {
		return nil, err
	}
	if spec.PostFX != nil && spec.PostFX.FilmGrain > 0 {
		ApplyFilmGrainRGBA(img, spec.PostFX.FilmGrain, uint64(frameIdx+1)*0x9e3779b97f4a7c15)
	}
	return img, nil
}

// RenderRGBAAt rasterizes spec at timestamp tSecs into a pure-Go *image.RGBA buffer.
func RenderRGBAAt(spec *DollySceneSpec, tSecs float64, width, height int, dark bool) (*image.RGBA, error) {
	if spec == nil {
		return nil, &DollyError{Kind: "spec", Message: "nil scene spec"}
	}
	if width <= 0 {
		if spec.Width != nil && *spec.Width > 0 {
			width = int(math.Round(*spec.Width))
		} else {
			width = int(defaultWidth)
		}
	}
	if height <= 0 {
		if spec.Height != nil && *spec.Height > 0 {
			height = int(math.Round(*spec.Height))
		} else {
			height = int(defaultHeight)
		}
	}
	svgStr, err := EvaluateFrame(spec, tSecs, dark)
	if err != nil {
		return nil, err
	}
	img, err := gfx.RenderSVGToRGBA(svgStr, width, height)
	if err != nil {
		return nil, &DollyError{Kind: "render", Message: "rasterize frame rgba", Cause: err}
	}
	if spec.PostFX != nil {
		if spec.PostFX.BloomIntensity > 0 {
			thresh := int(math.Round(spec.PostFX.BloomThreshold * 255))
			if thresh <= 0 {
				thresh = 180
			}
			rad := spec.PostFX.BloomRadius
			if rad <= 0 {
				rad = 4
			}
			ApplyBloomRGBA(img, thresh, rad, spec.PostFX.BloomIntensity)
		}
		if spec.PostFX.Vignette > 0 {
			applyVignetteRGBA(img, spec.PostFX.Vignette)
		}
	}
	return img, nil
}

func renderNodeSVG(node *DollyNode, ctx *renderCtx, availW, availH, posX, posY float64, sizeOverride *[2]float64, out *strings.Builder) {
	mw, mh := MeasureNode(node, ctx.tracks, ctx.t)
	if sizeOverride != nil {
		mw, mh = sizeOverride[0], sizeOverride[1]
	}
	tx := posX + resolveProp(ctx.tracks, node.ID, "x", node.X, ctx.t, 0)
	ty := posY + resolveProp(ctx.tracks, node.ID, "y", node.Y, ctx.t, 0)
	s := resolveProp(ctx.tracks, node.ID, "scale", node.Scale, ctx.t, 1)
	sx := resolveProp(ctx.tracks, node.ID, "scaleX", node.ScaleX, ctx.t, s)
	sy := resolveProp(ctx.tracks, node.ID, "scaleY", node.ScaleY, ctx.t, s)
	rot := resolveProp(ctx.tracks, node.ID, "rotation", node.Rotation, ctx.t, 0)
	opacity := math.Max(0, math.Min(1, resolveProp(ctx.tracks, node.ID, "opacity", node.Opacity, ctx.t, 1)))

	var transforms []string
	if math.Abs(tx) > 1e-6 || math.Abs(ty) > 1e-6 {
		transforms = append(transforms, fmt.Sprintf("translate(%.2f, %.2f)", tx, ty))
	}
	if math.Abs(rot) > 1e-6 {
		transforms = append(transforms, fmt.Sprintf("rotate(%.2f, %.2f, %.2f)", rot, mw*0.5, mh*0.5))
	}
	if math.Abs(sx-1) > 1e-6 || math.Abs(sy-1) > 1e-6 {
		transforms = append(transforms, fmt.Sprintf("scale(%.4f, %.4f)", sx, sy))
	}

	out.WriteString("<g")
	if node.ID != "" {
		fmt.Fprintf(out, ` data-dolly-id="%s"`, escapeAttr(node.ID))
	}
	if len(transforms) > 0 {
		fmt.Fprintf(out, ` transform="%s"`, strings.Join(transforms, " "))
	}
	if math.Abs(opacity-1) > 1e-6 {
		fmt.Fprintf(out, ` opacity="%.3f"`, opacity)
	}
	if len(node.Shadows) > 0 {
		fid := ctx.emitShadowFilter(node.Shadows)
		fmt.Fprintf(out, ` filter="url(#%s)"`, fid)
	}
	if node.Mask != "" {
		fmt.Fprintf(out, ` mask="url(#%s)"`, sanitizeID(node.Mask))
	}
	if node.Clip != nil {
		if node.Clip.IsRect {
			cid := ctx.emitClipRect(node.Clip.X, node.Clip.Y, node.Clip.Width, node.Clip.Height, node.Clip.Radius)
			fmt.Fprintf(out, ` clip-path="url(#%s)"`, cid)
		} else if node.Clip.Flag {
			cid := ctx.emitClipRect(0, 0, mw, mh, 0)
			fmt.Fprintf(out, ` clip-path="url(#%s)"`, cid)
		}
	}
	out.WriteByte('>')

	switch node.Kind {
	case "node", "group", "":
		for i := range node.Children {
			renderNodeSVG(&node.Children[i], ctx, mw, mh, 0, 0, nil, out)
		}
	case "layout":
		cw, ch := availW, availH
		if node.Width != nil {
			cw = *node.Width
		}
		if node.Height != nil {
			ch = *node.Height
		}
		boxes := ComputeFlexChildren(node, cw, ch, ctx.tracks, ctx.t)
		for i := range node.Children {
			b := boxes[i]
			sz := [2]float64{b.W, b.H}
			renderNodeSVG(&node.Children[i], ctx, b.W, b.H, b.X, b.Y, &sz, out)
		}
	case "rect":
		w, h := mw, mh
		radAnim := node.Radius
		if radAnim == nil {
			radAnim = node.RX
		}
		rx := math.Max(0, resolveProp(ctx.tracks, node.ID, "radius", radAnim, ctx.t, 0))
		fill := ctx.resolvePaint(node.Fill, ctx.theme.Surface)
		stroke := ctx.resolvePaint(node.Stroke, ctx.theme.Line)
		sw := resolveProp(ctx.tracks, node.ID, "strokeWidth", node.StrokeWidth, ctx.t, 1.5)
		fmt.Fprintf(out, `<rect x="0" y="0" width="%.2f" height="%.2f" rx="%.2f" fill="%s" stroke="%s" stroke-width="%.2f"/>`,
			w, h, rx, escapeAttr(fill), escapeAttr(stroke), sw)
		if lbl := strings.TrimSpace(node.Label); lbl != "" {
			fmt.Fprintf(out, `<text x="%.2f" y="%.2f" text-anchor="middle" dominant-baseline="central" font-family="%s" font-size="13" font-weight="600" fill="%s">%s</text>`,
				w*0.5, h*0.5, systemFontStack, ctx.theme.Ink, escapeXMLText(lbl))
		}
	case "circle":
		radAnim := node.Radius
		if radAnim == nil {
			radAnim = node.R
		}
		r := math.Max(0, resolveProp(ctx.tracks, node.ID, "radius", radAnim, ctx.t, 24))
		cx := resolveProp(ctx.tracks, node.ID, "cx", node.CX, ctx.t, r)
		cy := resolveProp(ctx.tracks, node.ID, "cy", node.CY, ctx.t, r)
		fill := ctx.resolvePaint(node.Fill, ctx.theme.Surface)
		stroke := ctx.resolvePaint(node.Stroke, ctx.theme.Line)
		sw := resolveProp(ctx.tracks, node.ID, "strokeWidth", node.StrokeWidth, ctx.t, 1.5)
		fmt.Fprintf(out, `<circle cx="%.2f" cy="%.2f" r="%.2f" fill="%s" stroke="%s" stroke-width="%.2f"/>`,
			cx, cy, r, escapeAttr(fill), escapeAttr(stroke), sw)
	case "line":
		x1 := resolveProp(ctx.tracks, node.ID, "x1", node.X1, ctx.t, 0)
		y1 := resolveProp(ctx.tracks, node.ID, "y1", node.Y1, ctx.t, 0)
		x2 := resolveProp(ctx.tracks, node.ID, "x2", node.X2, ctx.t, 120)
		y2 := resolveProp(ctx.tracks, node.ID, "y2", node.Y2, ctx.t, 0)
		stroke := ctx.resolvePaint(node.Stroke, ctx.theme.Accent)
		sw := resolveProp(ctx.tracks, node.ID, "strokeWidth", node.StrokeWidth, ctx.t, 2.0)
		fmt.Fprintf(out, `<line x1="%.2f" y1="%.2f" x2="%.2f" y2="%.2f" stroke="%s" stroke-width="%.2f" stroke-linecap="round"/>`,
			x1, y1, x2, y2, escapeAttr(stroke), sw)
	case "path":
		fill := ctx.resolvePaint(node.Fill, "none")
		stroke := ctx.resolvePaint(node.Stroke, ctx.theme.Accent)
		sw := resolveProp(ctx.tracks, node.ID, "strokeWidth", node.StrokeWidth, ctx.t, 2.0)
		fmt.Fprintf(out, `<path d="%s" fill="%s" stroke="%s" stroke-width="%.2f" stroke-linecap="round" stroke-linejoin="round"/>`,
			escapeAttr(node.D), escapeAttr(fill), escapeAttr(stroke), sw)
	case "cubicBezier":
		p0, p1, p2, p3 := Point2D{}, Point2D{}, Point2D{}, Point2D{}
		if node.P0 != nil {
			p0 = *node.P0
		}
		if node.P1 != nil {
			p1 = *node.P1
		}
		if node.P2 != nil {
			p2 = *node.P2
		}
		if node.P3 != nil {
			p3 = *node.P3
		}
		fill := ctx.resolvePaint(node.Fill, "none")
		stroke := ctx.resolvePaint(node.Stroke, ctx.theme.Accent)
		sw := resolveProp(ctx.tracks, node.ID, "strokeWidth", node.StrokeWidth, ctx.t, 2.0)
		fmt.Fprintf(out, `<path d="M %.2f %.2f C %.2f %.2f %.2f %.2f %.2f %.2f" fill="%s" stroke="%s" stroke-width="%.2f" stroke-linecap="round"/>`,
			p0.X, p0.Y, p1.X, p1.Y, p2.X, p2.Y, p3.X, p3.Y, escapeAttr(fill), escapeAttr(stroke), sw)
	case "txt":
		fs := resolveProp(ctx.tracks, node.ID, "fontSize", node.FontSize, ctx.t, 16)
		fw := node.FontWeight
		if fw == "" {
			fw = "500"
		}
		fill := ctx.resolvePaint(node.Fill, ctx.theme.Ink)
		anchor := "start"
		switch node.Align {
		case "center":
			anchor = "middle"
		case "right", "end":
			anchor = "end"
		}
		fmt.Fprintf(out, `<text x="0" y="%.2f" text-anchor="%s" font-family="%s" font-size="%.2f" font-weight="%s" fill="%s">%s</text>`,
			fs, anchor, systemFontStack, fs, escapeAttr(fw), escapeAttr(fill), escapeXMLText(node.Text))
	case "img", "video":
		w, h := mw, mh
		if w <= 0 {
			w = 160
		}
		if h <= 0 {
			h = 90
		}
		fmt.Fprintf(out, `<rect x="0" y="0" width="%.2f" height="%.2f" fill="%s" stroke="%s" stroke-width="1"/>`,
			w, h, ctx.theme.Surface, ctx.theme.Line)
	case "svg":
		raw := node.Markup
		if raw == "" {
			raw = node.SVG
		}
		out.WriteString(raw)
	}
	out.WriteString("</g>")
}

// PaintFrame directly renders a DollySceneSpec onto a mygo/ui *ui.Painter at timestamp tSecs.
func PaintFrame(p *ui.Painter, bounds ui.Rect, spec *DollySceneSpec, tSecs float64, dark bool) {
	if p == nil || spec == nil || bounds.W <= 0 || bounds.H <= 0 {
		return
	}
	t := UseTime(tSecs)
	width := defaultWidth
	if spec.Width != nil && *spec.Width > 0 {
		width = *spec.Width
	}
	height := defaultHeight
	if spec.Height != nil && *spec.Height > 0 {
		height = *spec.Height
	}
	theme := NewThemeColors(dark)
	bg := spec.Background
	if bg == "" {
		bg = theme.BG
	} else {
		bg = theme.ResolveCSSVar(bg)
	}
	bgColor := parseUIColor(bg, mygostyle.Hex("#FCFCFB"))
	p.Fill(bounds, bgColor, 0)

	sx := bounds.W / float32(width)
	sy := bounds.H / float32(height)
	scale := sx
	if sy < scale {
		scale = sy
	}
	ox := bounds.X + (bounds.W-float32(width)*scale)*0.5
	oy := bounds.Y + (bounds.H-float32(height)*scale)*0.5
	if spec.Camera != nil {
		camX := float32(EvalAnimNumber(spec.Camera.X, t))
		camY := float32(EvalAnimNumber(spec.Camera.Y, t))
		if spec.Camera.Zoom != nil {
			z := EvalAnimNumber(spec.Camera.Zoom, t)
			if isFinite(z) && z > 0.01 {
				scale *= float32(z)
				ox = bounds.X + (bounds.W-float32(width)*scale)*0.5
				oy = bounds.Y + (bounds.H-float32(height)*scale)*0.5
			}
		}
		ox -= camX * scale
		oy -= camY * scale
	}

	p.Clip(bounds, 0, func() {
		paintNodeUI(p, &spec.Root, spec.Tracks, theme, t, width, height, ox, oy, scale, 1.0, nil)
	})
}

func paintNodeUI(p *ui.Painter, node *DollyNode, tracks []DollyTrack, theme ThemeColors, t, availW, availH float64, ox, oy, scale, parentOpacity float32, sizeOverride *[2]float64) {
	mw, mh := MeasureNode(node, tracks, t)
	if sizeOverride != nil {
		mw, mh = sizeOverride[0], sizeOverride[1]
	}
	tx := resolveProp(tracks, node.ID, "x", node.X, t, 0)
	ty := resolveProp(tracks, node.ID, "y", node.Y, t, 0)
	op := parentOpacity * float32(math.Max(0, math.Min(1, resolveProp(tracks, node.ID, "opacity", node.Opacity, t, 1))))
	if op <= 0.001 {
		return
	}
	nx := ox + float32(tx)*scale
	ny := oy + float32(ty)*scale

	switch node.Kind {
	case "node", "group", "":
		for i := range node.Children {
			paintNodeUI(p, &node.Children[i], tracks, theme, t, mw, mh, nx, ny, scale, op, nil)
		}
	case "layout":
		cw, ch := availW, availH
		if node.Width != nil {
			cw = *node.Width
		}
		if node.Height != nil {
			ch = *node.Height
		}
		boxes := ComputeFlexChildren(node, cw, ch, tracks, t)
		for i := range node.Children {
			b := boxes[i]
			sz := [2]float64{b.W, b.H}
			paintNodeUI(p, &node.Children[i], tracks, theme, t, b.W, b.H, nx+float32(b.X)*scale, ny+float32(b.Y)*scale, scale, op, &sz)
		}
	case "rect":
		radAnim := node.Radius
		if radAnim == nil {
			radAnim = node.RX
		}
		rx := float32(math.Max(0, resolveProp(tracks, node.ID, "radius", radAnim, t, 0))) * scale
		r := ui.Rect{X: nx, Y: ny, W: float32(mw) * scale, H: float32(mh) * scale}
		for _, sh := range node.Shadows {
			shOp := float32(0.18)
			if sh.Opacity != nil {
				shOp = float32(max(0.0, min(1.0, *sh.Opacity)))
			}
			shCol := parseUIColor(sh.Color, mygostyle.RGBA(0x1C, 0x19, 0x17, shOp)).Alpha(shOp * op)
			sr := ui.Rect{X: r.X + float32(sh.DX)*scale, Y: r.Y + float32(sh.DY)*scale, W: r.W, H: r.H}
			p.Fill(sr, shCol, rx)
		}
		fillCol := paintColorUI(node.Fill, theme, theme.Surface).Alpha(op)
		p.Fill(r, fillCol, rx)
		if node.Stroke != nil {
			sw := float32(resolveProp(tracks, node.ID, "strokeWidth", node.StrokeWidth, t, 1.5)) * scale
			if sw > 0 {
				p.Border(r, paintColorUI(node.Stroke, theme, theme.Line).Alpha(op), sw, rx)
			}
		}
		if lbl := strings.TrimSpace(node.Label); lbl != "" {
			layout := p.ShapeText(lbl, mygostyle.FontSize(13*scale), 0)
			p.Text(layout, r.X+8*scale, r.Y+r.H*0.5-6*scale, parseUIColor(theme.Ink, mygostyle.Hex("#1F1914")).Alpha(op))
		}
	case "circle":
		radAnim := node.Radius
		if radAnim == nil {
			radAnim = node.R
		}
		rad := float32(math.Max(0, resolveProp(tracks, node.ID, "radius", radAnim, t, 24))) * scale
		cx := nx + float32(resolveProp(tracks, node.ID, "cx", node.CX, t, float64(rad/scale)))*scale
		cy := ny + float32(resolveProp(tracks, node.ID, "cy", node.CY, t, float64(rad/scale)))*scale
		path := &ui.Path{}
		path.Circle(cx, cy, rad)
		p.FillPath(path, paintColorUI(node.Fill, theme, theme.Surface).Alpha(op))
		if node.Stroke != nil {
			sw := float32(resolveProp(tracks, node.ID, "strokeWidth", node.StrokeWidth, t, 1.5)) * scale
			p.StrokePath(path, sw, paintColorUI(node.Stroke, theme, theme.Line).Alpha(op))
		}
	case "line":
		x1 := nx + float32(resolveProp(tracks, node.ID, "x1", node.X1, t, 0))*scale
		y1 := ny + float32(resolveProp(tracks, node.ID, "y1", node.Y1, t, 0))*scale
		x2 := nx + float32(resolveProp(tracks, node.ID, "x2", node.X2, t, 120))*scale
		y2 := ny + float32(resolveProp(tracks, node.ID, "y2", node.Y2, t, 0))*scale
		sw := float32(resolveProp(tracks, node.ID, "strokeWidth", node.StrokeWidth, t, 2.0)) * scale
		p.Line(x1, y1, x2, y2, sw, paintColorUI(node.Stroke, theme, theme.Accent).Alpha(op))
	case "path":
		path := cachedDollyUIPath(node.D)
		p.Transform(ui.Translation(nx, ny).Then(ui.Scaling(scale, scale)), func() {
			if node.Fill != nil {
				p.FillPath(path, paintColorUI(node.Fill, theme, theme.Surface).Alpha(op))
			}
			sw := float32(resolveProp(tracks, node.ID, "strokeWidth", node.StrokeWidth, t, 2.0))
			p.StrokePath(path, sw, paintColorUI(node.Stroke, theme, theme.Accent).Alpha(op))
		})
	case "cubicBezier":
		p0, p1, p2, p3 := Point2D{}, Point2D{}, Point2D{}, Point2D{}
		if node.P0 != nil {
			p0 = *node.P0
		}
		if node.P1 != nil {
			p1 = *node.P1
		}
		if node.P2 != nil {
			p2 = *node.P2
		}
		if node.P3 != nil {
			p3 = *node.P3
		}
		path := &ui.Path{}
		path.MoveTo(nx+float32(p0.X)*scale, ny+float32(p0.Y)*scale)
		path.CubeTo(nx+float32(p1.X)*scale, ny+float32(p1.Y)*scale, nx+float32(p2.X)*scale, ny+float32(p2.Y)*scale, nx+float32(p3.X)*scale, ny+float32(p3.Y)*scale)
		sw := float32(resolveProp(tracks, node.ID, "strokeWidth", node.StrokeWidth, t, 2.0)) * scale
		p.StrokePath(path, sw, paintColorUI(node.Stroke, theme, theme.Accent).Alpha(op))
	case "txt":
		fs := float32(resolveProp(tracks, node.ID, "fontSize", node.FontSize, t, 16)) * scale
		layout := p.ShapeText(node.Text, mygostyle.FontSize(fs), 0)
		p.Text(layout, nx, ny, paintColorUI(node.Fill, theme, theme.Ink).Alpha(op))
	}
}

func paintColorUI(paint *DollyPaint, theme ThemeColors, fallback string) mygostyle.Color {
	if paint == nil {
		return parseUIColor(fallback, mygostyle.Hex("#1F1914"))
	}
	if paint.Gradient != nil && len(paint.Gradient.Stops) > 0 {
		return parseUIColor(theme.ResolveCSSVar(paint.Gradient.Stops[0].Color), mygostyle.Hex("#4D7A2A"))
	}
	if paint.Color == "" {
		return parseUIColor(fallback, mygostyle.Hex("#1F1914"))
	}
	return parseUIColor(theme.ResolveCSSVar(paint.Color), parseUIColor(fallback, mygostyle.Hex("#1F1914")))
}

var (
	dollyPathCacheMu sync.RWMutex
	dollyPathCache   = make(map[string]*ui.Path, 64)

	dollyColorCacheMu sync.RWMutex
	dollyColorCache   = make(map[string]mygostyle.Color, 64)

	xmlAttrReplacer = strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;")
	xmlTextReplacer = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

	bloomBufPool = sync.Pool{}
)

func cachedDollyUIPath(d string) *ui.Path {
	dollyPathCacheMu.RLock()
	if p, ok := dollyPathCache[d]; ok {
		dollyPathCacheMu.RUnlock()
		return p
	}
	dollyPathCacheMu.RUnlock()

	p := gfx.PathOpsToUIPath(style.ParsePathData(d))
	dollyPathCacheMu.Lock()
	if len(dollyPathCache) >= 512 {
		clear(dollyPathCache)
	}
	dollyPathCache[d] = p
	dollyPathCacheMu.Unlock()
	return p
}

func parseUIColor(css string, fallback mygostyle.Color) mygostyle.Color {
	if css == "" {
		return fallback
	}
	dollyColorCacheMu.RLock()
	if c, ok := dollyColorCache[css]; ok {
		dollyColorCacheMu.RUnlock()
		return c
	}
	dollyColorCacheMu.RUnlock()

	c, err := style.ReadColor(css)
	if err != nil {
		return fallback
	}
	out := gfx.ToUIColor(c)
	dollyColorCacheMu.Lock()
	if len(dollyColorCache) >= 512 {
		clear(dollyColorCache)
	}
	dollyColorCache[css] = out
	dollyColorCacheMu.Unlock()
	return out
}

func pctAttr(v float64) string {
	if v >= 0 && v <= 1 {
		return fmt.Sprintf("%.1f%%", v*100.0)
	}
	return fmt.Sprintf("%.1f%%", v)
}

func sanitizeID(id string) string {
	var b strings.Builder
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "dolly_id"
	}
	return b.String()
}

func escapeAttr(s string) string {
	return xmlAttrReplacer.Replace(s)
}

func escapeXMLText(s string) string {
	return xmlTextReplacer.Replace(s)
}

// --- Pure-Go 2D Post-FX, Gradient, Shadow, Clip & Sprite Helpers ---

func getBloomBuf(n int) *[]float32 {
	if v := bloomBufPool.Get(); v != nil {
		bp := v.(*[]float32)
		if cap(*bp) >= n {
			*bp = (*bp)[:n]
			return bp
		}
	}
	b := make([]float32, n)
	return &b
}

// ApplyBloomRGBA extracts pixels brighter than threshold [0..255], applies a pooled half-resolution
// O(W*H) sliding-window separable box blur of radius, and additively blends the glow back onto img.
func ApplyBloomRGBA(img *image.RGBA, threshold, radius int, intensity float64) {
	if img == nil || intensity <= 0 {
		return
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	bw := max(1, (w+1)/2)
	bh := max(1, (h+1)/2)
	r := max(1, min(16, (radius+1)/2))

	n := bw * bh * 3
	brightPtr := getBloomBuf(n)
	tmpPtr := getBloomBuf(n)
	defer bloomBufPool.Put(brightPtr)
	defer bloomBufPool.Put(tmpPtr)
	bright := *brightPtr
	tmp := *tmpPtr
	clear(bright)

	thresh := float32(threshold)
	for by := range bh {
		y0 := by * 2
		y1 := min(y0+1, h-1)
		for bx := range bw {
			x0 := bx * 2
			x1 := min(x0+1, w-1)
			var ar, ag, ab float32
			for _, yy := range [2]int{y0, y1} {
				for _, xx := range [2]int{x0, x1} {
					off := img.PixOffset(b.Min.X+xx, b.Min.Y+yy)
					pr, pg, pb := float32(img.Pix[off]), float32(img.Pix[off+1]), float32(img.Pix[off+2])
					if 0.299*pr+0.587*pg+0.114*pb > thresh {
						ar += pr
						ag += pg
						ab += pb
					}
				}
			}
			idx := (by*bw + bx) * 3
			bright[idx] = ar * 0.25
			bright[idx+1] = ag * 0.25
			bright[idx+2] = ab * 0.25
		}
	}

	// Horizontal sliding-window box blur: O(bw * bh) independent of radius.
	invWin := float32(1.0 / float64(2*r+1))
	for by := range bh {
		row := by * bw * 3
		var sr, sg, sb float32
		for dx := -r; dx <= r; dx++ {
			sx := max(0, min(bw-1, dx))
			i := row + sx*3
			sr += bright[i]
			sg += bright[i+1]
			sb += bright[i+2]
		}
		for bx := range bw {
			dst := row + bx*3
			tmp[dst] = sr * invWin
			tmp[dst+1] = sg * invWin
			tmp[dst+2] = sb * invWin
			subX := max(0, bx-r)
			addX := min(bw-1, bx+r+1)
			si := row + subX*3
			ai := row + addX*3
			sr += bright[ai] - bright[si]
			sg += bright[ai+1] - bright[si+1]
			sb += bright[ai+2] - bright[si+2]
		}
	}

	// Vertical sliding-window box blur into bright buffer (reusing pooled slice).
	for bx := range bw {
		var sr, sg, sb float32
		for dy := -r; dy <= r; dy++ {
			sy := max(0, min(bh-1, dy))
			i := (sy*bw + bx) * 3
			sr += tmp[i]
			sg += tmp[i+1]
			sb += tmp[i+2]
		}
		for by := range bh {
			dst := (by*bw + bx) * 3
			bright[dst] = sr * invWin
			bright[dst+1] = sg * invWin
			bright[dst+2] = sb * invWin
			subY := max(0, by-r)
			addY := min(bh-1, by+r+1)
			si := (subY*bw + bx) * 3
			ai := (addY*bw + bx) * 3
			sr += tmp[ai] - tmp[si]
			sg += tmp[ai+1] - tmp[si+1]
			sb += tmp[ai+2] - tmp[si+2]
		}
	}

	gain := float32(intensity)
	for y := range h {
		by := min(y>>1, bh-1)
		brow := by * bw
		for x := range w {
			bx := min(x>>1, bw-1)
			idx := (brow + bx) * 3
			off := img.PixOffset(b.Min.X+x, b.Min.Y+y)
			img.Pix[off] = clampU8(float64(float32(img.Pix[off]) + bright[idx]*gain))
			img.Pix[off+1] = clampU8(float64(float32(img.Pix[off+1]) + bright[idx+1]*gain))
			img.Pix[off+2] = clampU8(float64(float32(img.Pix[off+2]) + bright[idx+2]*gain))
		}
	}
}

// ApplyFilmGrainRGBA adds deterministic per-frame monochromatic film grain (amount in [0, 1]).
func ApplyFilmGrainRGBA(img *image.RGBA, amount float64, seed uint64) {
	if img == nil || amount <= 0 {
		return
	}
	amp := min(1.0, amount) * 48.0
	b := img.Bounds()
	state := seed ^ 0x517cc1b727220a95
	if state == 0 {
		state = 1
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			// xorshift64* deterministic PRNG
			state ^= state >> 12
			state ^= state << 25
			state ^= state >> 27
			u := float64((state*0x2545F4914F6CDD1D)>>40)/float64(1<<24)*2.0 - 1.0
			delta := u * amp
			off := img.PixOffset(x, y)
			img.Pix[off] = clampU8(float64(img.Pix[off]) + delta)
			img.Pix[off+1] = clampU8(float64(img.Pix[off+1]) + delta)
			img.Pix[off+2] = clampU8(float64(img.Pix[off+2]) + delta)
		}
	}
}

func applyVignetteRGBA(img *image.RGBA, strength float64) {
	if img == nil || strength <= 0 {
		return
	}
	b := img.Bounds()
	w, h := float64(b.Dx()), float64(b.Dy())
	if w <= 0 || h <= 0 {
		return
	}
	cx, cy := w*0.5, h*0.5
	maxDistSq := cx*cx + cy*cy
	if maxDistSq <= 0 {
		return
	}
	invMaxDistSq := 1.0 / maxDistSq
	s := min(1.0, strength)
	for y := range b.Dy() {
		dy := float64(y) - cy
		dy2 := dy * dy
		for x := range b.Dx() {
			dx := float64(x) - cx
			d2 := (dx*dx + dy2) * invMaxDistSq
			factor := max(0.0, 1.0-s*d2)
			off := img.PixOffset(b.Min.X+x, b.Min.Y+y)
			img.Pix[off] = clampU8(float64(img.Pix[off]) * factor)
			img.Pix[off+1] = clampU8(float64(img.Pix[off+1]) * factor)
			img.Pix[off+2] = clampU8(float64(img.Pix[off+2]) * factor)
		}
	}
}

// ApplyRoundedClipRGBA masks img in-place to a rounded rectangle using smooth SDF anti-aliasing.
func ApplyRoundedClipRGBA(img *image.RGBA, x, y, w, h, radius float64) {
	if img == nil || w <= 0 || h <= 0 {
		return
	}
	b := img.Bounds()
	r := max(0.0, min(radius, min(w, h)*0.5))
	cx := x + w*0.5
	cy := y + h*0.5
	hx := w*0.5 - r
	hy := h*0.5 - r
	for py := b.Min.Y; py < b.Max.Y; py++ {
		for px := b.Min.X; px < b.Max.X; px++ {
			qx := math.Abs(float64(px)+0.5-cx) - hx
			qy := math.Abs(float64(py)+0.5-cy) - hy
			dist := math.Hypot(max(qx, 0), max(qy, 0)) + min(max(qx, qy), 0) - r
			if dist > 0.5 {
				off := img.PixOffset(px, py)
				img.Pix[off], img.Pix[off+1], img.Pix[off+2], img.Pix[off+3] = 0, 0, 0, 0
			} else if dist > -0.5 {
				cov := 0.5 - dist
				off := img.PixOffset(px, py)
				img.Pix[off] = clampU8(float64(img.Pix[off]) * cov)
				img.Pix[off+1] = clampU8(float64(img.Pix[off+1]) * cov)
				img.Pix[off+2] = clampU8(float64(img.Pix[off+2]) * cov)
				img.Pix[off+3] = clampU8(float64(img.Pix[off+3]) * cov)
			}
		}
	}
}

// ApplyDropShadowRGBA composites a blurred colored drop shadow of src onto dst at offset (dx, dy).
func ApplyDropShadowRGBA(dst, src *image.RGBA, dx, dy, blur int, col color.NRGBA) {
	if dst == nil || src == nil {
		return
	}
	sb := src.Bounds()
	w, h := sb.Dx(), sb.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	rad := max(0, min(24, blur))
	alpha := make([]float64, w*h)
	for y := range h {
		for x := range w {
			off := src.PixOffset(sb.Min.X+x, sb.Min.Y+y)
			alpha[y*w+x] = float64(src.Pix[off+3]) / 255.0
		}
	}
	if rad > 0 {
		tmp := make([]float64, len(alpha))
		win := float64(2*rad + 1)
		for y := range h {
			for x := range w {
				sum := 0.0
				for k := -rad; k <= rad; k++ {
					sx := max(0, min(w-1, x+k))
					sum += alpha[y*w+sx]
				}
				tmp[y*w+x] = sum / win
			}
		}
		for y := range h {
			for x := range w {
				sum := 0.0
				for k := -rad; k <= rad; k++ {
					sy := max(0, min(h-1, y+k))
					sum += tmp[sy*w+x]
				}
				alpha[y*w+x] = sum / win
			}
		}
	}
	db := dst.Bounds()
	ca := float64(col.A) / 255.0
	for y := range h {
		ty := sb.Min.Y + y + dy
		if ty < db.Min.Y || ty >= db.Max.Y {
			continue
		}
		for x := range w {
			tx := sb.Min.X + x + dx
			if tx < db.Min.X || tx >= db.Max.X {
				continue
			}
			a := alpha[y*w+x] * ca
			if a <= 0.001 {
				continue
			}
			blendPixelOver(dst, tx, ty, float64(col.R), float64(col.G), float64(col.B), a)
		}
	}
}

// FillLinearGradientRGBA fills rect in img with a smooth linear gradient across stops.
func FillLinearGradientRGBA(img *image.RGBA, rect image.Rectangle, x1, y1, x2, y2 float64, stops []DollyGradientStop) {
	if img == nil || len(stops) == 0 {
		return
	}
	r := rect.Intersect(img.Bounds())
	if r.Empty() {
		return
	}
	dx, dy := x2-x1, y2-y1
	denom := dx*dx + dy*dy
	if denom < 1e-9 {
		denom = 1
	}
	w, h := float64(r.Dx()), float64(r.Dy())
	for py := r.Min.Y; py < r.Max.Y; py++ {
		ny := (float64(py-r.Min.Y) + 0.5) / max(1.0, h)
		for px := r.Min.X; px < r.Max.X; px++ {
			nx := (float64(px-r.Min.X) + 0.5) / max(1.0, w)
			t := max(0.0, min(1.0, ((nx-x1)*dx+(ny-y1)*dy)/denom))
			cr, cg, cb, ca := sampleGradientStops(stops, t)
			blendPixelOver(img, px, py, cr, cg, cb, ca)
		}
	}
}

// FillRadialGradientRGBA fills rect in img with a smooth radial gradient across stops.
func FillRadialGradientRGBA(img *image.RGBA, rect image.Rectangle, cx, cy, rad float64, stops []DollyGradientStop) {
	if img == nil || len(stops) == 0 {
		return
	}
	r := rect.Intersect(img.Bounds())
	if r.Empty() {
		return
	}
	if rad <= 1e-6 {
		rad = 0.5
	}
	w, h := float64(r.Dx()), float64(r.Dy())
	for py := r.Min.Y; py < r.Max.Y; py++ {
		ny := (float64(py-r.Min.Y) + 0.5) / max(1.0, h)
		for px := r.Min.X; px < r.Max.X; px++ {
			nx := (float64(px-r.Min.X) + 0.5) / max(1.0, w)
			t := max(0.0, min(1.0, math.Hypot(nx-cx, ny-cy)/rad))
			cr, cg, cb, ca := sampleGradientStops(stops, t)
			blendPixelOver(img, px, py, cr, cg, cb, ca)
		}
	}
}

// DrawSpriteRGBA composites src onto dst at (dx, dy) with alpha blending and global opacity.
func DrawSpriteRGBA(dst, src *image.RGBA, dx, dy int, opacity float64) {
	if dst == nil || src == nil || opacity <= 0 {
		return
	}
	op := min(1.0, opacity)
	sb := src.Bounds()
	db := dst.Bounds()
	for y := sb.Min.Y; y < sb.Max.Y; y++ {
		ty := y - sb.Min.Y + dy
		if ty < db.Min.Y || ty >= db.Max.Y {
			continue
		}
		for x := sb.Min.X; x < sb.Max.X; x++ {
			tx := x - sb.Min.X + dx
			if tx < db.Min.X || tx >= db.Max.X {
				continue
			}
			off := src.PixOffset(x, y)
			sa := (float64(src.Pix[off+3]) / 255.0) * op
			if sa <= 0.001 {
				continue
			}
			// Convert premultiplied RGBA pixel to straight RGB for blendPixelOver.
			rawA := float64(src.Pix[off+3]) / 255.0
			sr := float64(src.Pix[off]) / rawA
			sg := float64(src.Pix[off+1]) / rawA
			sbVal := float64(src.Pix[off+2]) / rawA
			blendPixelOver(dst, tx, ty, sr, sg, sbVal, sa)
		}
	}
}

// CompositeAlphaRGBA composites src over dst at origin (0, 0) with opacity in [0, 1].
func CompositeAlphaRGBA(dst, src *image.RGBA, opacity float64) {
	DrawSpriteRGBA(dst, src, 0, 0, opacity)
}

func sampleGradientStops(stops []DollyGradientStop, t float64) (r, g, b, a float64) {
	parseStop := func(s DollyGradientStop) (float64, float64, float64, float64) {
		col, err := style.ReadColor(s.Color)
		if err != nil {
			return 128, 128, 128, 1
		}
		op := col.A
		if s.Opacity != nil {
			op *= max(0.0, min(1.0, *s.Opacity))
		}
		return col.R * 255, col.G * 255, col.B * 255, op
	}
	if len(stops) == 1 || t <= stops[0].Offset {
		return parseStop(stops[0])
	}
	last := stops[len(stops)-1]
	if t >= last.Offset {
		return parseStop(last)
	}
	for i := 0; i+1 < len(stops); i++ {
		s0, s1 := stops[i], stops[i+1]
		if t >= s0.Offset && t <= s1.Offset {
			span := s1.Offset - s0.Offset
			u := 0.0
			if span > 1e-9 {
				u = (t - s0.Offset) / span
			}
			r0, g0, b0, a0 := parseStop(s0)
			r1, g1, b1, a1 := parseStop(s1)
			return r0 + (r1-r0)*u, g0 + (g1-g0)*u, b0 + (b1-b0)*u, a0 + (a1-a0)*u
		}
	}
	return parseStop(last)
}

func blendPixelOver(dst *image.RGBA, x, y int, sr, sg, sb, sa float64) {
	off := dst.PixOffset(x, y)
	da := float64(dst.Pix[off+3]) / 255.0
	inv := 1.0 - sa
	outA := sa + da*inv
	dst.Pix[off] = clampU8(sr*sa + float64(dst.Pix[off])*inv)
	dst.Pix[off+1] = clampU8(sg*sa + float64(dst.Pix[off+1])*inv)
	dst.Pix[off+2] = clampU8(sb*sa + float64(dst.Pix[off+2])*inv)
	dst.Pix[off+3] = clampU8(outA * 255.0)
}

func clampU8(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(math.Round(v))
}

// --- Hardware Render / MP4 Export Backend Descriptor (Pure-Go, CGO_ENABLED=0) ---

// RenderBackendInfo reports available GPU/hardware video encoding backends on the current host.
type RenderBackendInfo struct {
	OS                   string `json:"os"`
	MetalAvailable       bool   `json:"metalAvailable"`
	VideoToolboxEnabled  bool   `json:"videoToolboxEnabled"`
	FFmpegPath           string `json:"ffmpegPath,omitempty"`
	PreferredMP4Codec    string `json:"preferredMp4Codec"`
	PureGoFallbackActive bool   `json:"pureGoFallbackActive"`
}

// DetectRenderBackend inspects local GPU/Metal and VideoToolbox/ffmpeg MP4 capabilities without CGO.
func DetectRenderBackend() RenderBackendInfo {
	info := RenderBackendInfo{
		OS:                runtime.GOOS,
		MetalAvailable:    runtime.GOOS == "darwin",
		PreferredMP4Codec: "mjpeg-purego",
	}
	if ff, err := exec.LookPath("ffmpeg"); err == nil {
		info.FFmpegPath = ff
		if runtime.GOOS == "darwin" {
			info.VideoToolboxEnabled = true
			info.PreferredMP4Codec = "h264_videotoolbox"
		} else {
			info.PreferredMP4Codec = "libx264"
		}
	} else {
		info.PureGoFallbackActive = true
	}
	return info
}

// MP4ExportPlan summarizes resolved frame count, even dimensions, and backend for ExportMP4.
type MP4ExportPlan struct {
	Width        int               `json:"width"`
	Height       int               `json:"height"`
	FPS          float64           `json:"fps"`
	Frames       int               `json:"frames"`
	DurationSecs float64           `json:"durationSecs"`
	Backend      RenderBackendInfo `json:"backend"`
}

// PlanExportMP4 computes a validated even-dimension MP4 export plan for spec.
func PlanExportMP4(spec *DollySceneSpec, width, height int, fps float64) (*MP4ExportPlan, error) {
	if spec == nil {
		return nil, &DollyError{Kind: "spec", Message: "nil scene spec"}
	}
	if width <= 0 {
		if spec.Width != nil && *spec.Width > 0 {
			width = int(math.Round(*spec.Width))
		} else {
			width = 960
		}
	}
	if height <= 0 {
		if spec.Height != nil && *spec.Height > 0 {
			height = int(math.Round(*spec.Height))
		} else {
			height = 540
		}
	}
	width = max(64, min(3840, width)) &^ 1
	height = max(64, min(3840, height)) &^ 1
	if fps <= 0 || !isFinite(fps) {
		if spec.FPS != nil && *spec.FPS >= 1 {
			fps = *spec.FPS
		} else {
			fps = 30
		}
	}
	fps = max(1.0, min(60.0, math.Round(fps)))
	dur := 3.0
	if spec.Duration != nil && *spec.Duration > 0 {
		dur = *spec.Duration
	}
	frames := max(1, int(math.Round(dur*fps)))
	return &MP4ExportPlan{
		Width:        width,
		Height:       height,
		FPS:          fps,
		Frames:       frames,
		DurationSecs: float64(frames) / fps,
		Backend:      DetectRenderBackend(),
	}, nil
}
