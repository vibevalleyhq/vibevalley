package dolly

import (
	"fmt"
	"math"
	"strings"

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
	renderNodeSVG(&spec.Root, ctx, width, height, 0, 0, nil, &body)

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
	case "node", "":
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
	case "img":
		w, h := mw, mh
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
	case "node", "":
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
		ops := style.ParsePathData(node.D)
		path := gfx.PathOpsToUIPath(ops)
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

func parseUIColor(css string, fallback mygostyle.Color) mygostyle.Color {
	c, err := style.ReadColor(css)
	if err != nil {
		return fallback
	}
	return gfx.ToUIColor(c)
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
	r := strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}

func escapeXMLText(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}
