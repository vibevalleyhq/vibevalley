package canvas

import (
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func rgbaToUIColor(c RGBA8, alphaScale float64) style.Color {
	a := float32(c.Opacity() * alphaScale)
	if a < 0 {
		a = 0
	}
	if a > 1 {
		a = 1
	}
	return style.RGBA(c.R, c.G, c.B, a)
}

func paintText(p *ui.Painter, x, y, width float32, s string, size float32, weight style.Weight, c style.Color) {
	if s == "" {
		return
	}
	st := style.FontSize(size)
	if weight != 0 {
		st = style.Of(style.FontSize(size), style.FontWeight(weight))
	}
	layout := p.ShapeText(s, st, width)
	p.Text(layout, x, y, c)
}

// Paint renders canvas directly to a mygo/ui GPU Painter fitted inside viewport.
func Paint(p *ui.Painter, viewport ui.Rect, canvas *Canvas, options *SvgRenderOptions) {
	if p == nil || viewport.W <= 0 || viewport.H <= 0 {
		return
	}
	opts := DefaultRenderOptions()
	if options != nil {
		opts = *options
	}
	palette := opts.Theme.Palette()
	viewBox := ComputeViewBox(canvas, &opts)
	if viewBox.Width <= 0 || viewBox.Height <= 0 {
		return
	}

	scaleX := float64(viewport.W) / viewBox.Width
	scaleY := float64(viewport.H) / viewBox.Height
	scale := math.Min(scaleX, scaleY)
	offsetX := float64(viewport.X) + (float64(viewport.W)-viewBox.Width*scale)*0.5 - viewBox.X*scale
	offsetY := float64(viewport.Y) + (float64(viewport.H)-viewBox.Height*scale)*0.5 - viewBox.Y*scale

	p.Clip(viewport, 0, func() {
		p.Fill(viewport, rgbaToUIColor(palette.Background, 1.0), 0)
		PaintWorld(p, canvas, &opts, offsetX, offsetY, scale, viewport)
	})
}

// PaintWorld renders canvas directly onto p using explicit world-to-screen transform (offsetX/Y + scale).
func PaintWorld(p *ui.Painter, canvas *Canvas, options *SvgRenderOptions, offsetX, offsetY, scale float64, clipRect ui.Rect) {
	if p == nil || scale <= 0 {
		return
	}
	opts := DefaultRenderOptions()
	if options != nil {
		opts = *options
	}
	palette := opts.Theme.Palette()

	if opts.ShowGrid && opts.GridSpacing >= 4.0 && clipRect.W > 0 && clipRect.H > 0 {
		paintDotGrid(p, clipRect, &palette, opts.GridSpacing, offsetX, offsetY, scale)
	}
	if canvas == nil {
		return
	}

	hasClip := clipRect.W > 0 && clipRect.H > 0
	var wxMin, wyMin, wxMax, wyMax float64
	if hasClip {
		pad := 32.0 / scale
		wxMin = (float64(clipRect.X)-offsetX)/scale - pad
		wyMin = (float64(clipRect.Y)-offsetY)/scale - pad
		wxMax = (float64(clipRect.X+clipRect.W)-offsetX)/scale + pad
		wyMax = (float64(clipRect.Y+clipRect.H)-offsetY)/scale + pad
	}

	nodeRects := make(map[NodeID]Rect, len(canvas.Nodes))
	for i := range canvas.Nodes {
		nodeRects[canvas.Nodes[i].ID()] = canvas.Nodes[i].Rect()
	}

	tr := ui.Scaling(float32(scale), float32(scale)).Then(ui.Translation(float32(offsetX), float32(offsetY)))
	p.Transform(tr, func() {
		for i := range canvas.Nodes {
			nr := canvas.Nodes[i].Rect()
			if hasClip && (nr.X+nr.Width < wxMin || nr.X > wxMax || nr.Y+nr.Height < wyMin || nr.Y > wyMax) {
				continue
			}
			paintNode(p, &canvas.Nodes[i], &palette, &opts)
		}
		for i := range canvas.Edges {
			edge := &canvas.Edges[i]
			fromRect, ok1 := nodeRects[edge.FromNode]
			toRect, ok2 := nodeRects[edge.ToNode]
			if !ok1 || !ok2 {
				continue
			}
			if hasClip {
				eb := fromRect.Union(toRect).Expand(80.0)
				if eb.X+eb.Width < wxMin || eb.X > wxMax || eb.Y+eb.Height < wyMin || eb.Y > wyMax {
					continue
				}
			}
			paintEdgeWithRects(p, fromRect, toRect, edge, &palette, &opts, hasClip, float32(wxMin), float32(wyMin), float32(wxMax), float32(wyMax))
		}
	})
}

func paintDotGrid(p *ui.Painter, clip ui.Rect, palette *ThemePalette, spacing, offsetX, offsetY, scale float64) {
	step := spacing * scale
	if step <= 0 {
		return
	}
	for step < 18.0 {
		step *= 2.0
	}
	dotColor := rgbaToUIColor(palette.DotColor, 1.0)
	startX := math.Mod(offsetX-float64(clip.X), step)
	if startX < 0 {
		startX += step
	}
	startY := math.Mod(offsetY-float64(clip.Y), step)
	if startY < 0 {
		startY += step
	}
	r := float32(math.Max(1.0, 1.1*scale))
	d := r * 2
	for y := float64(clip.Y) + startY; y <= float64(clip.Y+clip.H); y += step {
		for x := float64(clip.X) + startX; x <= float64(clip.X+clip.W); x += step {
			p.Fill(ui.Rect{X: float32(x) - r, Y: float32(y) - r, W: d, H: d}, dotColor, r)
		}
	}
}

func paintNode(p *ui.Painter, node *Node, palette *ThemePalette, opts *SvgRenderOptions) {
	switch node.Type {
	case NodeTypeGroup:
		if node.Group != nil {
			paintGroupNode(p, node.Group, palette, opts)
		}
	case NodeTypeText:
		if node.Text != nil {
			paintTextNode(p, node.Text, palette, opts)
		}
	case NodeTypeFile:
		if node.File != nil {
			paintFileNode(p, node.File, palette, opts)
		}
	case NodeTypeLink:
		if node.Link != nil {
			paintLinkNode(p, node.Link, palette, opts)
		}
	}
}

func paintGroupNode(p *ui.Painter, group *GroupNode, palette *ThemePalette, opts *SvgRenderOptions) {
	border, tint, labelColor := palette.resolveSwatch(group.Color, palette.GroupBorder)
	r := float32(math.Min(opts.CornerRadius+2.0, math.Min(float64(group.Width)*0.5, float64(group.Height)*0.5)))
	rect := ui.Rect{X: float32(group.X), Y: float32(group.Y), W: float32(group.Width), H: float32(group.Height)}

	fillColor := palette.GroupFill
	fillOpacity := palette.GroupFillOpacity
	if tint != nil {
		fillColor = tint.Color
		fillOpacity = math.Min(tint.Opacity+0.04, 0.35)
	}
	p.Fill(rect, rgbaToUIColor(fillColor, fillOpacity), r)
	p.Border(rect, rgbaToUIColor(border, 1.0), 1.5, r)

	if group.Background != nil && *group.Background != "" {
		bgStyle := BackgroundCover
		if group.BackgroundStyle != nil {
			bgStyle = *group.BackgroundStyle
		}
		hintColor := rgbaToUIColor(border, 0.22)
		p.Clip(rect, r, func() {
			switch bgStyle {
			case BackgroundCover:
				p.Line(rect.X, rect.Y, rect.X+rect.W, rect.Y+rect.H, 1.0, hintColor)
				p.Line(rect.X+rect.W, rect.Y, rect.X, rect.Y+rect.H, 1.0, hintColor)
			case BackgroundRatio:
				ix := rect.W * 0.12
				iy := rect.H * 0.12
				p.StrokeDashed(ui.Rect{X: rect.X + ix, Y: rect.Y + iy, W: max(rect.W-ix*2, 1), H: max(rect.H-iy*2, 1)}, hintColor, 0, 1.0)
			case BackgroundRepeat:
				for gx := rect.X + 12; gx < rect.X+rect.W; gx += 24 {
					p.Line(gx, rect.Y, gx, rect.Y+rect.H, 0.75, hintColor)
				}
				for gy := rect.Y + 12; gy < rect.Y+rect.H; gy += 24 {
					p.Line(rect.X, gy, rect.X+rect.W, gy, 0.75, hintColor)
				}
			}
		})
		paintText(p, rect.X+10, rect.Y+rect.H-20, 0, baseFileName(*group.Background), 10.5, 0, rgbaToUIColor(palette.Muted, 0.75))
	}

	if group.Label != nil && *group.Label != "" {
		lr, ok := GroupLabelRect(group)
		if !ok {
			lr = Rect{X: float64(group.X), Y: float64(group.Y) - GroupLabelHeight - GroupLabelGap, Width: 80, Height: GroupLabelHeight}
		}
		pill := ui.Rect{X: float32(lr.X), Y: float32(lr.Y), W: float32(lr.Width), H: float32(lr.Height)}
		if tint != nil {
			p.Fill(pill, rgbaToUIColor(tint.Color, 0.16), 5)
		} else {
			p.Fill(pill, rgbaToUIColor(palette.GroupLabelBg, 1.0), 5)
		}
		p.Border(pill, rgbaToUIColor(border, 0.45), 1.0, 5)
		paintText(p, pill.X+8, pill.Y+4, 0, *group.Label, 12.5, style.Semibold, rgbaToUIColor(labelColor, 1.0))
	}
}

func paintCardFrame(p *ui.Painter, rect ui.Rect, color *CanvasColor, palette *ThemePalette, opts *SvgRenderOptions) RGBA8 {
	border, tint, _ := palette.resolveSwatch(color, palette.CardBorder)
	r := float32(math.Min(opts.CornerRadius, math.Min(float64(rect.W)*0.5, float64(rect.H)*0.5)))
	p.Fill(rect, rgbaToUIColor(palette.CardFill, 1.0), r)
	if tint != nil {
		inner := ui.Rect{X: rect.X + 0.75, Y: rect.Y + 0.75, W: max(rect.W-1.5, 0), H: max(rect.H-1.5, 0)}
		p.Fill(inner, rgbaToUIColor(tint.Color, tint.Opacity), r)
	}
	p.Border(rect, rgbaToUIColor(border, 1.0), 1.5, r)
	return border
}

func paintTextNode(p *ui.Painter, node *TextNode, palette *ThemePalette, opts *SvgRenderOptions) {
	rect := ui.Rect{X: float32(node.X), Y: float32(node.Y), W: float32(node.Width), H: float32(node.Height)}
	paintCardFrame(p, rect, node.Color, palette, opts)

	const pad = 14.0
	clip := ui.Rect{X: rect.X + 4, Y: rect.Y + 4, W: max(rect.W-8, 1), H: max(rect.H-8, 1)}
	p.Clip(clip, 0, func() {
		innerW := math.Max(float64(node.Width)-pad*2.0, 20.0)
		lines := LayoutMarkdownLines(node.Text, innerW, opts.FontSize)
		cursorY := float64(node.Y) + pad
		maxY := float64(node.Y+node.Height) - 6.0
		textColor := rgbaToUIColor(palette.Text, 1.0)
		for _, line := range lines {
			lineHeight := line.FontSize * 1.4
			if cursorY+line.FontSize > maxY {
				break
			}
			if line.Text != "" {
				weight := style.Weight(400)
				if line.Bold {
					weight = style.Semibold
				}
				paintText(p, float32(float64(node.X)+pad), float32(cursorY), float32(innerW), line.Text, float32(line.FontSize), weight, textColor)
			}
			cursorY += lineHeight
		}
	})
}

func paintFileNode(p *ui.Painter, node *FileNode, palette *ThemePalette, opts *SvgRenderOptions) {
	rect := ui.Rect{X: float32(node.X), Y: float32(node.Y), W: float32(node.Width), H: float32(node.Height)}
	accent := paintCardFrame(p, rect, node.Color, palette, opts)
	const pad = 14.0
	clip := ui.Rect{X: rect.X + 4, Y: rect.Y + 4, W: max(rect.W-8, 1), H: max(rect.H-8, 1)}
	p.Clip(clip, 0, func() {
		ix := float32(node.X) + pad
		iy := float32(node.Y) + pad
		iconCol := rgbaToUIColor(accent, 1.0)
		p.Line(ix, iy, ix+9, iy, 1.4, iconCol)
		p.Line(ix+9, iy, ix+13, iy+4, 1.4, iconCol)
		p.Line(ix+13, iy+4, ix+13, iy+16, 1.4, iconCol)
		p.Line(ix+13, iy+16, ix, iy+16, 1.4, iconCol)
		p.Line(ix, iy+16, ix, iy, 1.4, iconCol)
		p.Line(ix+9, iy, ix+9, iy+4, 1.2, iconCol)
		p.Line(ix+9, iy+4, ix+13, iy+4, 1.2, iconCol)

		name := baseFileName(node.File)
		paintText(p, ix+20, iy, max(rect.W-pad*2-20, 20), name, float32(opts.FontSize), style.Semibold, rgbaToUIColor(palette.Text, 1.0))

		nextY := float64(iy) + 22.0
		if node.File != name {
			wrapped := WrapText(node.File, math.Max(float64(node.Width)-pad*2.0, 24.0), opts.FontSize*0.85)
			limit := min(len(wrapped), 2)
			for _, line := range wrapped[:limit] {
				if nextY > float64(node.Y+node.Height)-8.0 {
					break
				}
				paintText(p, ix, float32(nextY), 0, line, float32(opts.FontSize*0.85), 0, rgbaToUIColor(palette.Muted, 1.0))
				nextY += opts.FontSize * 1.25
			}
		}

		if node.Subpath != nil && nextY+10.0 <= float64(node.Y+node.Height)-6.0 {
			subpath := *node.Subpath
			pillW := float32(math.Min(EstimateTextWidth(subpath, opts.FontSize*0.8)+14.0, math.Max(float64(node.Width)-pad*2.0, 32.0)))
			pillRect := ui.Rect{X: ix, Y: float32(nextY), W: pillW, H: 20}
			p.Fill(pillRect, rgbaToUIColor(accent, 0.14), 4)
			paintText(p, ix+7, pillRect.Y+3, 0, subpath, float32(opts.FontSize*0.8), 0, rgbaToUIColor(palette.Text, 1.0))
		}
	})
}

func paintLinkNode(p *ui.Painter, node *LinkNode, palette *ThemePalette, opts *SvgRenderOptions) {
	rect := ui.Rect{X: float32(node.X), Y: float32(node.Y), W: float32(node.Width), H: float32(node.Height)}
	paintCardFrame(p, rect, node.Color, palette, opts)
	const pad = 14.0
	clip := ui.Rect{X: rect.X + 4, Y: rect.Y + 4, W: max(rect.W-8, 1), H: max(rect.H-8, 1)}
	p.Clip(clip, 0, func() {
		ix := float32(node.X) + pad
		iy := float32(node.Y) + pad
		linkColor := rgbaToUIColor(palette.Link, 1.0)
		p.Border(ui.Rect{X: ix + 1, Y: iy + 2, W: 12, H: 12}, linkColor, 1.4, 6)
		p.Line(ix+1.5, iy+8, ix+12.5, iy+8, 1.2, linkColor)

		host, ok := ExtractURLHost(node.URL)
		if !ok {
			host = node.URL
		}
		paintText(p, ix+20, iy, max(rect.W-pad*2-20, 20), host, float32(opts.FontSize), style.Semibold, linkColor)

		cursorY := float64(iy) + 22.0
		wrapped := WrapText(node.URL, math.Max(float64(node.Width)-pad*2.0, 24.0), opts.FontSize*0.82)
		limit := min(len(wrapped), 3)
		for _, line := range wrapped[:limit] {
			if cursorY > float64(node.Y+node.Height)-8.0 {
				break
			}
			paintText(p, ix, float32(cursorY), 0, line, float32(opts.FontSize*0.82), 0, rgbaToUIColor(palette.Muted, 1.0))
			cursorY += opts.FontSize * 1.2
		}
	})
}

func paintEdgeWithRects(p *ui.Painter, fromRect, toRect Rect, edge *Edge, palette *ThemePalette, opts *SvgRenderOptions, hasClip bool, minX, minY, maxX, maxY float32) {
	geom := computeEdgeGeometryBetween(fromRect, toRect, edge, opts.ArrowConfig)
	strokeColor := palette.Edge
	if edge.Color != nil {
		strokeColor = palette.ResolveColor(edge.Color)
	}
	uiStroke := rgbaToUIColor(strokeColor, 1.0)

	edgeStyle := opts.EdgeStroke
	if _, isDashed := opts.DashedEdges[edge.ID]; isDashed && !edgeStyle.Dashed {
		edgeStyle = DashedStroke(6.0, 4.0)
	}

	drawnCurve := TrimCurveForArrows(geom.Curve, geom.FromArrow != nil, geom.ToArrow != nil, opts.ArrowConfig.Length*0.55)
	strokeW := float32(opts.EdgeStrokeWidth)
	if edgeStyle.Dashed {
		var path ui.Path
		path.MoveTo(float32(drawnCurve.P0.X), float32(drawnCurve.P0.Y))
		path.CubeTo(
			float32(drawnCurve.P1.X), float32(drawnCurve.P1.Y),
			float32(drawnCurve.P2.X), float32(drawnCurve.P2.Y),
			float32(drawnCurve.P3.X), float32(drawnCurve.P3.Y),
		)
		path.Dash(0, float32(edgeStyle.Dash), float32(edgeStyle.Gap))
		p.StrokePath(&path, strokeW, uiStroke)
	} else {
		// Viewport-clipped 2-point GPU line segments avoid CPU MaskAtlas rasterization completely.
		const segs = 16
		prev := drawnCurve.PointAt(0)
		px, py := float32(prev.X), float32(prev.Y)
		for i := 1; i <= segs; i++ {
			cur := drawnCurve.PointAt(float64(i) / float64(segs))
			cx, cy := float32(cur.X), float32(cur.Y)
			if hasClip {
				if ax, ay, bx, by, ok := clipSegmentRect(px, py, cx, cy, minX, minY, maxX, maxY); ok {
					p.Line(ax, ay, bx, by, strokeW, uiStroke)
				}
			} else {
				p.Line(px, py, cx, cy, strokeW, uiStroke)
			}
			px, py = cx, cy
		}
	}

	if geom.FromArrow != nil {
		paintArrowhead(p, *geom.FromArrow, strokeW, uiStroke, hasClip, minX, minY, maxX, maxY)
	}
	if geom.ToArrow != nil {
		paintArrowhead(p, *geom.ToArrow, strokeW, uiStroke, hasClip, minX, minY, maxX, maxY)
	}

	if edge.Label != nil && *edge.Label != "" {
		label := *edge.Label
		labelFont := math.Max(opts.FontSize*0.86, 10.0)
		textW := EstimateTextWidth(label, labelFont)
		pillW := textW + 14.0
		pillH := labelFont + 10.0
		pill := ui.Rect{
			X: float32(geom.LabelAnchor.X - pillW*0.5),
			Y: float32(geom.LabelAnchor.Y - pillH*0.5),
			W: float32(pillW),
			H: float32(pillH),
		}
		if !hasClip || (pill.X+pill.W >= minX && pill.X <= maxX && pill.Y+pill.H >= minY && pill.Y <= maxY) {
			p.Fill(pill, rgbaToUIColor(palette.EdgeLabelBg, 1.0), 4)
			p.Border(pill, rgbaToUIColor(strokeColor, 0.4), 1.0, 4)
			paintText(p, pill.X+7, pill.Y+4, 0, label, float32(labelFont), 0, rgbaToUIColor(palette.Text, 1.0))
		}
	}
}

func paintArrowhead(p *ui.Painter, arrow Arrowhead, strokeW float32, c style.Color, hasClip bool, minX, minY, maxX, maxY float32) {
	w := max(strokeW*1.15, 1.6)
	tx, ty := float32(arrow.Tip.X), float32(arrow.Tip.Y)
	lx, ly := float32(arrow.Left.X), float32(arrow.Left.Y)
	rx, ry := float32(arrow.Right.X), float32(arrow.Right.Y)
	if hasClip {
		if ax, ay, bx, by, ok := clipSegmentRect(tx, ty, lx, ly, minX, minY, maxX, maxY); ok {
			p.Line(ax, ay, bx, by, w, c)
		}
		if ax, ay, bx, by, ok := clipSegmentRect(tx, ty, rx, ry, minX, minY, maxX, maxY); ok {
			p.Line(ax, ay, bx, by, w, c)
		}
		return
	}
	p.Line(tx, ty, lx, ly, w, c)
	p.Line(tx, ty, rx, ry, w, c)
}
