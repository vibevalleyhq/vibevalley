package canvas

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
	"strings"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

// RenderSVGDefault renders canvas using default light options.
func RenderSVGDefault(canvas *Canvas) string {
	opts := DefaultRenderOptions()
	return RenderSVG(canvas, &opts)
}

// RenderSVG renders canvas to standalone SVG 1.1 without <foreignObject>,
// suitable for offline rasterization, previews, thumbnails, and export.
func RenderSVG(canvas *Canvas, options *SvgRenderOptions) string {
	return renderSVGInternal(canvas, options, false)
}

func renderSVGInternal(canvas *Canvas, options *SvgRenderOptions, expandPatterns bool) string {
	opts := DefaultRenderOptions()
	if options != nil {
		opts = *options
	}
	palette := opts.Theme.Palette()
	viewBox := ComputeViewBox(canvas, &opts)

	var svgW, svgH uint32
	if opts.ExplicitSize != nil {
		svgW = max(opts.ExplicitSize.Width, 1)
		svgH = max(opts.ExplicitSize.Height, 1)
	} else {
		svgW = max(uint32(math.Ceil(viewBox.Width)), 1)
		svgH = max(uint32(math.Ceil(viewBox.Height)), 1)
	}

	var defs strings.Builder
	var body strings.Builder

	if opts.ShowGrid && opts.GridSpacing >= 4.0 && !expandPatterns {
		s := opts.GridSpacing
		fmt.Fprintf(
			&defs,
			`<pattern id="vv-grid" width="%.2f" height="%.2f" patternUnits="userSpaceOnUse"><circle cx="%.2f" cy="%.2f" r="1.1" fill="%s"/></pattern>`,
			s, s, s*0.5, s*0.5, palette.DotColor.ToHexRGB(),
		)
	}

	fmt.Fprintf(
		&body,
		`<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="%s"/>`,
		viewBox.X, viewBox.Y, viewBox.Width, viewBox.Height, palette.Background.ToHexRGB(),
	)
	if opts.ShowGrid && opts.GridSpacing >= 4.0 {
		if !expandPatterns {
			fmt.Fprintf(
				&body,
				`<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="url(#vv-grid)"/>`,
				viewBox.X, viewBox.Y, viewBox.Width, viewBox.Height,
			)
		} else {
			s := opts.GridSpacing
			dotHex := palette.DotColor.ToHexRGB()
			startX := math.Floor(viewBox.X/s)*s + s*0.5
			startY := math.Floor(viewBox.Y/s)*s + s*0.5
			for gy := startY; gy <= viewBox.Bottom(); gy += s {
				for gx := startX; gx <= viewBox.Right(); gx += s {
					if gx >= viewBox.X && gy >= viewBox.Y {
						fmt.Fprintf(&body, `<circle cx="%.2f" cy="%.2f" r="1.1" fill="%s"/>`, gx, gy, dotHex)
					}
				}
			}
		}
	}

	body.WriteString(`<g id="vv-nodes">`)
	if canvas != nil {
		for i := range canvas.Nodes {
			renderNodeSVG(&canvas.Nodes[i], i, &palette, &opts, expandPatterns, &defs, &body)
		}
	}
	body.WriteString(`</g>`)

	body.WriteString(`<g id="vv-edges">`)
	if canvas != nil {
		for i := range canvas.Edges {
			renderEdgeSVG(canvas, &canvas.Edges[i], &palette, &opts, &body)
		}
	}
	body.WriteString(`</g>`)

	var svg strings.Builder
	svg.Grow(defs.Len() + body.Len() + 256)
	fmt.Fprintf(
		&svg,
		`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="%.2f %.2f %.2f %.2f">`,
		svgW, svgH, viewBox.X, viewBox.Y, viewBox.Width, viewBox.Height,
	)
	if defs.Len() > 0 {
		svg.WriteString("<defs>")
		svg.WriteString(defs.String())
		svg.WriteString("</defs>")
	}
	svg.WriteString(body.String())
	svg.WriteString("</svg>")
	return svg.String()
}

// RenderPNG rasterizes the SVG output of canvas into PNG bytes using oksvg + rasterx.
func RenderPNG(canvas *Canvas, options *SvgRenderOptions) ([]byte, error) {
	opts := DefaultRenderOptions()
	if options != nil {
		opts = *options
	}
	svgText := renderSVGInternal(canvas, &opts, true)
	icon, err := oksvg.ReadIconStream(strings.NewReader(svgText), oksvg.IgnoreErrorMode)
	if err != nil {
		return nil, fmt.Errorf("canvas png parse svg: %w", err)
	}
	viewBox := ComputeViewBox(canvas, &opts)
	w := int(math.Ceil(viewBox.Width))
	h := int(math.Ceil(viewBox.Height))
	if opts.ExplicitSize != nil {
		w = int(opts.ExplicitSize.Width)
		h = int(opts.ExplicitSize.Height)
	}
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	icon.SetTarget(0, 0, float64(w), float64(h))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	scanner := rasterx.NewScannerGV(w, h, img, img.Bounds())
	dasher := rasterx.NewDasher(w, h, scanner)
	icon.Draw(dasher, 1.0)

	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, fmt.Errorf("canvas png encode: %w", err)
	}
	return out.Bytes(), nil
}

func renderNodeSVG(node *Node, index int, palette *ThemePalette, opts *SvgRenderOptions, expandPatterns bool, defs, out *strings.Builder) {
	switch node.Type {
	case NodeTypeGroup:
		if node.Group != nil {
			renderGroupNodeSVG(node.Group, index, palette, opts, expandPatterns, defs, out)
		}
	case NodeTypeText:
		if node.Text != nil {
			renderTextNodeSVG(node.Text, index, palette, opts, defs, out)
		}
	case NodeTypeFile:
		if node.File != nil {
			renderFileNodeSVG(node.File, index, palette, opts, defs, out)
		}
	case NodeTypeLink:
		if node.Link != nil {
			renderLinkNodeSVG(node.Link, index, palette, opts, defs, out)
		}
	}
}

func renderGroupNodeSVG(group *GroupNode, index int, palette *ThemePalette, opts *SvgRenderOptions, expandPatterns bool, defs, out *strings.Builder) {
	border, tint, labelColor := palette.resolveSwatch(group.Color, palette.GroupBorder)
	x := float64(group.X)
	y := float64(group.Y)
	w := float64(group.Width)
	h := float64(group.Height)
	r := math.Min(opts.CornerRadius+2.0, math.Min(w*0.5, h*0.5))

	fillColor := palette.GroupFill
	fillOpacity := palette.GroupFillOpacity
	if tint != nil {
		fillColor = tint.Color
		fillOpacity = math.Min(tint.Opacity+0.04, 0.35)
	}

	fmt.Fprintf(out, `<g data-node-type="group" data-node-id="%s">`, EscapeXML(group.ID.String()))
	fmt.Fprintf(
		out,
		`<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="%.2f" ry="%.2f" fill="%s" fill-opacity="%.3f" stroke="%s" stroke-width="1.5"/>`,
		x, y, w, h, r, r, fillColor.ToHexRGB(), fillOpacity, border.ToHexRGB(),
	)

	if group.Background != nil && *group.Background != "" {
		renderGroupBackgroundHintSVG(group, index, border, palette, opts, expandPatterns, defs, out, *group.Background)
	}

	if group.Label != nil && *group.Label != "" {
		labelRect, ok := GroupLabelRect(group)
		if !ok {
			labelRect = Rect{X: x, Y: y - GroupLabelHeight - GroupLabelGap, Width: 80, Height: GroupLabelHeight}
		}
		pillBg := palette.GroupLabelBg.ToHexRGB()
		pillOpacity := 1.0
		if tint != nil {
			pillBg = tint.Color.ToHexRGB()
			pillOpacity = 0.16
		}
		fmt.Fprintf(
			out,
			`<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="5" ry="5" fill="%s" fill-opacity="%.3f" stroke="%s" stroke-opacity="0.45" stroke-width="1"/>`,
			labelRect.X, labelRect.Y, labelRect.Width, labelRect.Height, pillBg, pillOpacity, border.ToHexRGB(),
		)
		textX := labelRect.X + 8.0
		textY := labelRect.Y + labelRect.Height*0.68
		fmt.Fprintf(
			out,
			`<text x="%.2f" y="%.2f" font-family="%s" font-size="12.5" font-weight="600" fill="%s">%s</text>`,
			textX, textY, EscapeXML(opts.FontFamily), labelColor.ToHexRGB(), EscapeXML(*group.Label),
		)
	}

	out.WriteString("</g>")
}

func renderGroupBackgroundHintSVG(group *GroupNode, index int, border RGBA8, palette *ThemePalette, opts *SvgRenderOptions, expandPatterns bool, defs, out *strings.Builder, bgPath string) {
	x := float64(group.X)
	y := float64(group.Y)
	w := float64(group.Width)
	h := float64(group.Height)
	clipID := fmt.Sprintf("vv-gbg-%d", index)
	fmt.Fprintf(
		defs,
		`<clipPath id="%s"><rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="%.2f" ry="%.2f"/></clipPath>`,
		clipID, x, y, w, h, opts.CornerRadius+2.0, opts.CornerRadius+2.0,
	)

	style := BackgroundCover
	if group.BackgroundStyle != nil {
		style = *group.BackgroundStyle
	}
	fmt.Fprintf(out, `<g clip-path="url(#%s)" opacity="0.22">`, clipID)
	switch style {
	case BackgroundCover:
		fmt.Fprintf(out, `<line x1="%.2f" y1="%.2f" x2="%.2f" y2="%.2f" stroke="%s" stroke-width="1"/>`, x, y, x+w, y+h, border.ToHexRGB())
		fmt.Fprintf(out, `<line x1="%.2f" y1="%.2f" x2="%.2f" y2="%.2f" stroke="%s" stroke-width="1"/>`, x+w, y, x, y+h, border.ToHexRGB())
	case BackgroundRatio:
		insetX := w * 0.12
		insetY := h * 0.12
		fmt.Fprintf(
			out,
			`<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="none" stroke="%s" stroke-width="1" stroke-dasharray="4 4"/>`,
			x+insetX, y+insetY, math.Max(w-insetX*2.0, 1.0), math.Max(h-insetY*2.0, 1.0), border.ToHexRGB(),
		)
	case BackgroundRepeat:
		if !expandPatterns {
			patID := fmt.Sprintf("vv-gpat-%d", index)
			fmt.Fprintf(
				defs,
				`<pattern id="%s" width="24" height="24" patternUnits="userSpaceOnUse"><path d="M 0 12 L 24 12 M 12 0 L 12 24" stroke="%s" stroke-width="0.75"/></pattern>`,
				patID, border.ToHexRGB(),
			)
			fmt.Fprintf(out, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="url(#%s)"/>`, x, y, w, h, patID)
		} else {
			hex := border.ToHexRGB()
			for gx := x + 12.0; gx < x+w; gx += 24.0 {
				fmt.Fprintf(out, `<line x1="%.2f" y1="%.2f" x2="%.2f" y2="%.2f" stroke="%s" stroke-width="0.75"/>`, gx, y, gx, y+h, hex)
			}
			for gy := y + 12.0; gy < y+h; gy += 24.0 {
				fmt.Fprintf(out, `<line x1="%.2f" y1="%.2f" x2="%.2f" y2="%.2f" stroke="%s" stroke-width="0.75"/>`, x, gy, x+w, gy, hex)
			}
		}
	}
	out.WriteString("</g>")

	badgeX := x + 10.0
	badgeY := y + h - 10.0
	name := baseFileName(bgPath)
	fmt.Fprintf(
		out,
		`<text x="%.2f" y="%.2f" font-family="%s" font-size="10.5" fill="%s" opacity="0.75">%s</text>`,
		badgeX, badgeY, EscapeXML(opts.FontFamily), palette.Muted.ToHexRGB(), EscapeXML(name),
	)
}

func renderCardFrameSVG(rect Rect, color *CanvasColor, palette *ThemePalette, opts *SvgRenderOptions, out *strings.Builder) RGBA8 {
	border, tint, _ := palette.resolveSwatch(color, palette.CardBorder)
	r := math.Min(opts.CornerRadius, math.Min(rect.Width*0.5, rect.Height*0.5))
	fmt.Fprintf(
		out,
		`<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="%.2f" ry="%.2f" fill="%s" stroke="%s" stroke-width="1.5"/>`,
		rect.X, rect.Y, rect.Width, rect.Height, r, r, palette.CardFill.ToHexRGB(), border.ToHexRGB(),
	)
	if tint != nil {
		fmt.Fprintf(
			out,
			`<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="%.2f" ry="%.2f" fill="%s" fill-opacity="%.3f"/>`,
			rect.X+0.75, rect.Y+0.75, math.Max(rect.Width-1.5, 0.0), math.Max(rect.Height-1.5, 0.0), r, r,
			tint.Color.ToHexRGB(), tint.Opacity,
		)
	}
	return border
}

func beginClippedCardSVG(nodeType, id string, rect Rect, color *CanvasColor, index int, palette *ThemePalette, opts *SvgRenderOptions, defs, out *strings.Builder) RGBA8 {
	clipID := fmt.Sprintf("vv-clip-%d", index)
	fmt.Fprintf(
		defs,
		`<clipPath id="%s"><rect x="%.2f" y="%.2f" width="%.2f" height="%.2f"/></clipPath>`,
		clipID, rect.X+4.0, rect.Y+4.0, math.Max(rect.Width-8.0, 1.0), math.Max(rect.Height-8.0, 1.0),
	)
	fmt.Fprintf(out, `<g data-node-type="%s" data-node-id="%s">`, nodeType, EscapeXML(id))
	accent := renderCardFrameSVG(rect, color, palette, opts, out)
	fmt.Fprintf(out, `<g clip-path="url(#%s)">`, clipID)
	return accent
}

func renderTextNodeSVG(node *TextNode, index int, palette *ThemePalette, opts *SvgRenderOptions, defs, out *strings.Builder) {
	x := float64(node.X)
	y := float64(node.Y)
	w := float64(node.Width)
	h := float64(node.Height)
	const pad = 14.0
	beginClippedCardSVG("text", node.ID.String(), Rect{X: x, Y: y, Width: w, Height: h}, node.Color, index, palette, opts, defs, out)

	innerW := math.Max(w-pad*2.0, 20.0)
	styledLines := LayoutMarkdownLines(node.Text, innerW, opts.FontSize)

	cursorY := y + pad
	maxY := y + h - 6.0
	for _, line := range styledLines {
		lineHeight := line.FontSize * 1.4
		cursorY += line.FontSize
		if cursorY > maxY {
			break
		}
		if line.Text != "" {
			weight := "400"
			if line.Bold {
				weight = "600"
			}
			fmt.Fprintf(
				out,
				`<text x="%.2f" y="%.2f" font-family="%s" font-size="%.1f" font-weight="%s" fill="%s">%s</text>`,
				x+pad, cursorY, EscapeXML(opts.FontFamily), line.FontSize, weight, palette.Text.ToHexRGB(), EscapeXML(line.Text),
			)
		}
		cursorY += lineHeight - line.FontSize
	}
	out.WriteString("</g></g>")
}

func renderFileNodeSVG(node *FileNode, index int, palette *ThemePalette, opts *SvgRenderOptions, defs, out *strings.Builder) {
	x := float64(node.X)
	y := float64(node.Y)
	w := float64(node.Width)
	h := float64(node.Height)
	const pad = 14.0
	accent := beginClippedCardSVG("file", node.ID.String(), Rect{X: x, Y: y, Width: w, Height: h}, node.Color, index, palette, opts, defs, out)

	ix := x + pad
	iy := y + pad
	fmt.Fprintf(
		out,
		`<path d="M %.2f %.2f L %.2f %.2f L %.2f %.2f L %.2f %.2f L %.2f %.2f Z M %.2f %.2f L %.2f %.2f L %.2f %.2f" fill="none" stroke="%s" stroke-width="1.4" stroke-linejoin="round"/>`,
		ix, iy, ix+9.0, iy, ix+13.0, iy+4.0, ix+13.0, iy+16.0, ix, iy+16.0,
		ix+9.0, iy, ix+9.0, iy+4.0, ix+13.0, iy+4.0,
		accent.ToHexRGB(),
	)

	name := baseFileName(node.File)
	fmt.Fprintf(
		out,
		`<text x="%.2f" y="%.2f" font-family="%s" font-size="%.1f" font-weight="600" fill="%s">%s</text>`,
		ix+20.0, iy+13.0, EscapeXML(opts.FontFamily), opts.FontSize, palette.Text.ToHexRGB(), EscapeXML(name),
	)

	nextY := iy + 34.0
	if node.File != name {
		wrapped := WrapText(node.File, math.Max(w-pad*2.0, 24.0), opts.FontSize*0.85)
		limit := min(len(wrapped), 2)
		for _, line := range wrapped[:limit] {
			if nextY > y+h-8.0 {
				break
			}
			fmt.Fprintf(
				out,
				`<text x="%.2f" y="%.2f" font-family="%s" font-size="%.1f" fill="%s">%s</text>`,
				ix, nextY, EscapeXML(opts.FontFamily), opts.FontSize*0.85, palette.Muted.ToHexRGB(), EscapeXML(line),
			)
			nextY += opts.FontSize * 1.25
		}
	}

	if node.Subpath != nil && nextY+10.0 <= y+h-6.0 {
		subpath := *node.Subpath
		pillW := math.Min(EstimateTextWidth(subpath, opts.FontSize*0.8)+14.0, math.Max(w-pad*2.0, 32.0))
		pillY := nextY - 4.0
		fmt.Fprintf(
			out,
			`<rect x="%.2f" y="%.2f" width="%.2f" height="20" rx="4" ry="4" fill="%s" fill-opacity="0.14"/>`,
			ix, pillY, pillW, accent.ToHexRGB(),
		)
		fmt.Fprintf(
			out,
			`<text x="%.2f" y="%.2f" font-family="%s" font-size="%.1f" fill="%s">%s</text>`,
			ix+7.0, pillY+14.0, EscapeXML(opts.FontFamily), opts.FontSize*0.8, palette.Text.ToHexRGB(), EscapeXML(subpath),
		)
	}

	out.WriteString("</g></g>")
}

func renderLinkNodeSVG(node *LinkNode, index int, palette *ThemePalette, opts *SvgRenderOptions, defs, out *strings.Builder) {
	x := float64(node.X)
	y := float64(node.Y)
	w := float64(node.Width)
	h := float64(node.Height)
	const pad = 14.0
	beginClippedCardSVG("link", node.ID.String(), Rect{X: x, Y: y, Width: w, Height: h}, node.Color, index, palette, opts, defs, out)

	ix := x + pad
	iy := y + pad
	fmt.Fprintf(
		out,
		`<circle cx="%.2f" cy="%.2f" r="6" fill="none" stroke="%s" stroke-width="1.4"/><line x1="%.2f" y1="%.2f" x2="%.2f" y2="%.2f" stroke="%s" stroke-width="1.2"/>`,
		ix+7.0, iy+8.0, palette.Link.ToHexRGB(), ix+1.5, iy+8.0, ix+12.5, iy+8.0, palette.Link.ToHexRGB(),
	)

	host, ok := ExtractURLHost(node.URL)
	if !ok {
		host = node.URL
	}
	fmt.Fprintf(
		out,
		`<text x="%.2f" y="%.2f" font-family="%s" font-size="%.1f" font-weight="600" fill="%s">%s</text>`,
		ix+20.0, iy+12.5, EscapeXML(opts.FontFamily), opts.FontSize, palette.Link.ToHexRGB(), EscapeXML(host),
	)

	cursorY := iy + 34.0
	wrapped := WrapText(node.URL, math.Max(w-pad*2.0, 24.0), opts.FontSize*0.82)
	limit := min(len(wrapped), 3)
	for _, line := range wrapped[:limit] {
		if cursorY > y+h-8.0 {
			break
		}
		fmt.Fprintf(
			out,
			`<text x="%.2f" y="%.2f" font-family="%s" font-size="%.1f" fill="%s">%s</text>`,
			ix, cursorY, EscapeXML(opts.FontFamily), opts.FontSize*0.82, palette.Muted.ToHexRGB(), EscapeXML(line),
		)
		cursorY += opts.FontSize * 1.2
	}

	out.WriteString("</g></g>")
}

func renderEdgeSVG(canvas *Canvas, edge *Edge, palette *ThemePalette, opts *SvgRenderOptions, out *strings.Builder) {
	geom, ok := ComputeEdgeGeometry(canvas, edge, opts.ArrowConfig)
	if !ok {
		return
	}
	strokeColor := palette.Edge
	if edge.Color != nil {
		strokeColor = palette.ResolveColor(edge.Color)
	}
	strokeHex := strokeColor.ToHexRGB()

	style := opts.EdgeStroke
	if _, isDashed := opts.DashedEdges[edge.ID]; isDashed {
		if !style.Dashed {
			style = DashedStroke(6.0, 4.0)
		}
	}
	var dashAttr string
	if style.Dashed {
		dashAttr = fmt.Sprintf(` stroke-dasharray="%.1f %.1f"`, style.Dash, style.Gap)
	}

	drawnCurve := TrimCurveForArrows(geom.Curve, geom.FromArrow != nil, geom.ToArrow != nil, opts.ArrowConfig.Length*0.55)

	fmt.Fprintf(out, `<g data-edge-id="%s">`, EscapeXML(edge.ID.String()))
	fmt.Fprintf(
		out,
		`<path d="%s" fill="none" stroke="%s" stroke-width="%.2f" stroke-linecap="butt"%s/>`,
		drawnCurve.SVGPathData(), strokeHex, opts.EdgeStrokeWidth, dashAttr,
	)

	if geom.FromArrow != nil {
		fmt.Fprintf(out, `<polygon points="%s" fill="%s"/>`, geom.FromArrow.SVGPoints(), strokeHex)
	}
	if geom.ToArrow != nil {
		fmt.Fprintf(out, `<polygon points="%s" fill="%s"/>`, geom.ToArrow.SVGPoints(), strokeHex)
	}

	if edge.Label != nil && *edge.Label != "" {
		label := *edge.Label
		labelFont := math.Max(opts.FontSize*0.86, 10.0)
		textW := EstimateTextWidth(label, labelFont)
		pillW := textW + 14.0
		pillH := labelFont + 10.0
		px := geom.LabelAnchor.X - pillW*0.5
		py := geom.LabelAnchor.Y - pillH*0.5
		fmt.Fprintf(
			out,
			`<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="4" ry="4" fill="%s" stroke="%s" stroke-opacity="0.4" stroke-width="1"/>`,
			px, py, pillW, pillH, palette.EdgeLabelBg.ToHexRGB(), strokeHex,
		)
		fmt.Fprintf(
			out,
			`<text x="%.2f" y="%.2f" text-anchor="middle" font-family="%s" font-size="%.1f" fill="%s">%s</text>`,
			geom.LabelAnchor.X, geom.LabelAnchor.Y+labelFont*0.35, EscapeXML(opts.FontFamily), labelFont, palette.Text.ToHexRGB(), EscapeXML(label),
		)
	}

	out.WriteString("</g>")
}

func baseFileName(path string) string {
	if idx := strings.LastIndexByte(path, '/'); idx >= 0 {
		return path[idx+1:]
	}
	return path
}
