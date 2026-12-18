package canvas

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

// ExportSVG renders doc to a standalone editorial SVG document.
func ExportSVG(doc *BoardDoc, dark bool) string {
	colors := svgColorsForMode(dark)
	bounds := ExportBounds(doc)
	lookup := doc.RectLookup()
	pageFill := colors.page
	if doc.Meta.Background != nil && *doc.Meta.Background != "" {
		pageFill = *doc.Meta.Background
	}

	var out strings.Builder
	out.Grow(16 * 1024)
	fmt.Fprintf(&out, `<svg xmlns="http://www.w3.org/2000/svg" width="%g" height="%g" viewBox="%g %g %g %g">`+"\n",
		math.Ceil(bounds.W), math.Ceil(bounds.H), bounds.X, bounds.Y, bounds.W, bounds.H)

	fmt.Fprintf(&out, `<defs><filter id="wb-shadow" x="-15%%" y="-15%%" width="130%%" height="140%%"><feDropShadow dx="0" dy="3" stdDeviation="4" flood-color="%s" flood-opacity="%s"/></filter>`+"\n",
		colors.shadowColor, colors.shadowOpacity)
	fmt.Fprintf(&out, `<linearGradient id="wb-tl-grad" x1="0%%" y1="50%%" x2="100%%" y2="50%%"><stop offset="0%%" stop-color="%s"/><stop offset="55%%" stop-color="%s"/><stop offset="100%%" stop-color="%s"/></linearGradient></defs>`+"\n",
		colors.tlStart, colors.tlMid, colors.tlEnd)

	fmt.Fprintf(&out, `<rect x="%g" y="%g" width="%g" height="%g" fill="%s"/>`+"\n",
		bounds.X, bounds.Y, bounds.W, bounds.H, escAttr(pageFill))

	writeSVGGrid(&out, doc.Meta.Grid, bounds, colors)

	arrowLabelPositions := ResolveArrowLabelPositions(doc, lookup)
	for pass := range 7 {
		for i := range doc.Elements {
			el := &doc.Elements[i]
			if !matchesRenderPass(el.Kind, pass) {
				continue
			}
			var labelPos *Point2
			if p, ok := arrowLabelPositions[el.ID]; ok {
				cp := p
				labelPos = &cp
			}
			writeSVGElement(&out, el, lookup, colors, dark, labelPos)
		}
	}

	writeSVGPresences(&out, doc.Presences, colors, dark)
	out.WriteString("</svg>")
	return out.String()
}

// MatchesRenderPass reports whether kind belongs to render pass 0 (containers/timelines),
// pass 1 (content shapes/cards), or pass 2 (arrows/paths).
func MatchesRenderPass(kind ElementKind, pass int) bool { return matchesRenderPass(kind, pass) }

func matchesRenderPass(kind ElementKind, pass int) bool {
	switch pass {
	case 0:
		switch kind.(type) {
		case *ContainerElement, *ClaimElement:
			return true
		}
	case 1:
		_, ok := kind.(*ArrowElement)
		return ok
	case 2:
		_, ok := kind.(*TimelineElement)
		return ok
	case 3:
		switch kind.(type) {
		case *ShapeElement, *TableElement, *ImageElement, *HTMLEmbedElement:
			return true
		}
	case 4:
		_, ok := kind.(*TextElement)
		return ok
	case 5:
		switch kind.(type) {
		case *StickerElement, *SVGElement:
			return true
		}
	default:
		_, ok := kind.(*PathElement)
		return ok
	}
	return false
}

func writeSVGGrid(out *strings.Builder, grid GridStyle, bounds Rect2, colors *svgColors) {
	switch grid {
	case GridArchitectural:
		const step = 24.0
		const major = 120.0
		startX := math.Floor(bounds.X/step) * step
		startY := math.Floor(bounds.Y/step) * step
		for x := startX; x <= bounds.Right(); x += step {
			frac := math.Abs(x/major - math.Trunc(x/major))
			stroke := colors.gridMinor
			if frac < 0.01 || math.Abs(frac-1.0) < 0.01 {
				stroke = colors.gridMajor
			}
			fmt.Fprintf(out, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="%s" stroke-width="1"/>`+"\n",
				x, bounds.Y, x, bounds.Bottom(), stroke)
		}
		for y := startY; y <= bounds.Bottom(); y += step {
			frac := math.Abs(y/major - math.Trunc(y/major))
			stroke := colors.gridMinor
			if frac < 0.01 || math.Abs(frac-1.0) < 0.01 {
				stroke = colors.gridMajor
			}
			fmt.Fprintf(out, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="%s" stroke-width="1"/>`+"\n",
				bounds.X, y, bounds.Right(), y, stroke)
		}
	case GridDots:
		const step = 24.0
		startX := math.Floor(bounds.X/step) * step
		startY := math.Floor(bounds.Y/step) * step
		for x := startX; x <= bounds.Right(); x += step {
			for y := startY; y <= bounds.Bottom(); y += step {
				fmt.Fprintf(out, `<circle cx="%.1f" cy="%.1f" r="1.2" fill="%s"/>`+"\n", x, y, colors.gridDot)
			}
		}
	}
}

func writeSVGElement(out *strings.Builder, el *ElementRecord, lookup map[ElementID]Rect2, colors *svgColors, dark bool, arrowLabelPos *Point2) {
	hasRot := math.Abs(el.RotationDeg) > 1e-4 && !el.IsArrow()
	hasAlpha := el.Opacity < 0.995
	if hasRot || hasAlpha {
		c := el.BBox(lookup).Center()
		out.WriteString("<g")
		if hasAlpha {
			fmt.Fprintf(out, ` opacity="%.3f"`, clampF32(el.Opacity, 0.05, 1.0))
		}
		if hasRot {
			fmt.Fprintf(out, ` transform="rotate(%.2f %.2f %.2f)"`, el.RotationDeg, c.X, c.Y)
		}
		out.WriteByte('>')
	}

	switch k := el.Kind.(type) {
	case *ContainerElement:
		writeSVGContainer(out, k, colors, dark)
	case *ClaimElement:
		writeSVGClaim(out, k, colors, dark)
	case *ArrowElement:
		writeSVGArrow(out, k, lookup, colors, arrowLabelPos)
	case *TimelineElement:
		writeSVGTimeline(out, k, colors)
	case *ShapeElement:
		writeSVGShape(out, k, colors, dark)
	case *TableElement:
		writeSVGTable(out, k, colors, dark)
	case *ImageElement:
		writeSVGImage(out, k, colors)
	case *HTMLEmbedElement:
		writeSVGHTMLEmbed(out, k, colors, dark)
	case *TextElement:
		writeSVGText(out, k, colors, dark)
	case *StickerElement:
		writeSVGSticker(out, k)
	case *SVGElement:
		writeNestedSVG(out, k.X, k.Y, k.W, k.H, k.SVG)
	case *PathElement:
		writeSVGPath(out, k)
	}

	if hasRot || hasAlpha {
		out.WriteString("</g>")
	}
}

func writeSVGContainer(out *strings.Builder, k *ContainerElement, colors *svgColors, dark bool) {
	toneFill, _, _ := fillToneHex(k.Fill, dark)
	bg := toneFill
	bgOp := "0.22"
	if k.Fill == FillSide || k.Fill == FillDefault || k.Fill == "" {
		bg = colors.containerBg
		if dark {
			bgOp = "0.80"
		} else {
			bgOp = "0.72"
		}
	}
	border := colors.containerBorder
	if k.Stroke != nil && *k.Stroke != "" {
		border = *k.Stroke
	}
	drawH := k.H
	dash := ""
	if k.Collapsed {
		drawH = 36.0
		dash = ` stroke-dasharray="5 4"`
	}
	fmt.Fprintf(out, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="12" fill="%s" fill-opacity="%s" stroke="%s" stroke-width="1.2"%s/>`+"\n",
		k.X, k.Y, k.W, drawH, escAttr(bg), bgOp, escAttr(border), dash)
	if strings.TrimSpace(k.Title) != "" {
		fmt.Fprintf(out, `<text x="%.1f" y="%.1f" font-family="%s" font-size="12.5" font-weight="500" fill="%s">%s</text>`+"\n",
			k.X+2.0, k.Y-9.0, diagramFontSans, colors.muted, escText(k.Title))
	}
}

func writeSVGClaim(out *strings.Builder, k *ClaimElement, colors *svgColors, dark bool) {
	accent := presenceHex(PresenceCoral, dark)
	fmt.Fprintf(out, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="12" fill="%s" fill-opacity="0.08" stroke="%s" stroke-width="1.6" stroke-dasharray="6 4"/>`+"\n",
		k.X, k.Y, k.W, k.H, accent, accent)
	badgeText := k.Label
	if k.AgentID != nil && k.Status != nil {
		badgeText = *k.AgentID + " · " + *k.Status + " · " + k.Label
	} else if k.AgentID != nil {
		badgeText = *k.AgentID + " · " + k.Label
	}
	bw := math.Min(MeasureTextSpan(badgeText, 11.0, true)+18.0, math.Max(k.W, 80.0))
	fmt.Fprintf(out, `<rect x="%.1f" y="%.1f" width="%.1f" height="22" rx="11" fill="%s"/>`+"\n",
		k.X+10.0, k.Y-11.0, bw, accent)
	fmt.Fprintf(out, `<text x="%.1f" y="%.1f" dominant-baseline="central" font-family="%s" font-size="10.5" font-weight="600" fill="%s">%s</text>`+"\n",
		k.X+19.0, k.Y, diagramFontSans, colors.pillInk, escText(badgeText))
}

func writeSVGArrow(out *strings.Builder, k *ArrowElement, lookup map[ElementID]Rect2, colors *svgColors, arrowLabelPos *Point2) {
	geom, ok := RouteArrow(k.From, k.To, k.Bends, k.Curve, lookup)
	if !ok {
		return
	}
	if arrowLabelPos != nil {
		geom.LabelPos = *arrowLabelPos
	}
	color := colors.arrowDefault
	if k.Stroke != nil && *k.Stroke != "" {
		color = *k.Stroke
	}
	dash := ""
	switch k.Style {
	case StrokeDashed:
		dash = ` stroke-dasharray="7 5"`
	case StrokeDotted:
		dash = ` stroke-dasharray="2 5"`
	}
	d := routeShapeSVGD(geom.Shape)
	fmt.Fprintf(out, `<path d="%s" fill="none" stroke="%s" stroke-width="%.2f" stroke-linecap="round" stroke-linejoin="round"%s/>`+"\n",
		d, escAttr(color), k.StrokeWidth, dash)
	scale := clampF64(float64(k.StrokeWidth)/1.75, 0.85, 1.45)
	if hs, ok := ArrowheadGeometry(geom.Start, geom.StartDir.Neg(), k.StartHead, scale); ok {
		writeSVGHead(out, hs, color)
	}
	if hs, ok := ArrowheadGeometry(geom.End, geom.EndDir, k.EndHead, scale); ok {
		writeSVGHead(out, hs, color)
	}
	if k.Label != nil && strings.TrimSpace(*k.Label) != "" {
		txt := *k.Label
		lw := MeasureTextSpan(txt, 11.5, true) + 16.0
		fmt.Fprintf(out, `<rect x="%.1f" y="%.1f" width="%.1f" height="22" rx="6" fill="%s" stroke="%s" stroke-width="1"/>`+"\n",
			geom.LabelPos.X-lw*0.5, geom.LabelPos.Y-11.0, lw, colors.arrowLabelBg, colors.line)
		fmt.Fprintf(out, `<text x="%.1f" y="%.1f" text-anchor="middle" dominant-baseline="central" font-family="%s" font-size="11" font-weight="600" fill="%s">%s</text>`+"\n",
			geom.LabelPos.X, geom.LabelPos.Y, diagramFontSans, colors.ink, escText(txt))
	}
}

func writeSVGTimeline(out *strings.Builder, k *TimelineElement, colors *svgColors) {
	ribbonPts := k.Points
	if len(ribbonPts) < 2 {
		ribbonPts = []Point2{
			{X: k.X, Y: k.Y + k.H*0.5 + 10.0},
			{X: k.X + k.W*0.5, Y: k.Y + k.H*0.5 - 4.0},
			{X: k.X + k.W, Y: k.Y + k.H*0.5 - 16.0},
		}
	}
	segs := CatmullRomCubics(ribbonPts, 0.55)
	d := CubicsToSVGPath(segs)
	fmt.Fprintf(out, `<path d="%s" fill="none" stroke="%s" stroke-opacity="0.78" stroke-width="16" stroke-linecap="round" stroke-linejoin="round"/>`+"\n",
		d, colors.page)
	fmt.Fprintf(out, `<path d="%s" fill="none" stroke="url(#wb-tl-grad)" stroke-width="11.5" stroke-linecap="round" stroke-linejoin="round"/>`+"\n", d)

	total := max(len(k.Milestones), 1)
	for idx, m := range k.Milestones {
		var pt Point2
		if m.Pos != nil {
			pt = *m.Pos
		} else {
			t := float64(idx+1) / float64(total+1)
			if m.T != nil {
				t = *m.T
			}
			pt = SamplePolyline(ribbonPts, t)
		}
		if m.Kind == MilestoneMinor {
			fmt.Fprintf(out, `<circle cx="%.1f" cy="%.1f" r="10.5" fill="%s" stroke="%s" stroke-width="1.6"/>`+"\n",
				pt.X, pt.Y, colors.minorBg, colors.minorBorder)
			if m.Label != "" {
				fmt.Fprintf(out, `<text x="%.1f" y="%.1f" text-anchor="middle" dominant-baseline="central" font-family="%s" font-size="10.5" font-weight="600" fill="%s">%s</text>`+"\n",
					pt.X, pt.Y, diagramFontSans, colors.muted, escText(m.Label))
			}
		} else {
			pw := math.Max(MeasureTextSpan(m.Label, 12.0, true)+22.0, 52.0)
			const ph = 26.0
			fill := colors.pillBg
			if m.Tone != nil && *m.Tone != "" {
				fill = *m.Tone
			}
			fmt.Fprintf(out, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="13" fill="%s" filter="url(#wb-shadow)"/>`+"\n",
				pt.X-pw*0.5, pt.Y-ph*0.5, pw, ph, escAttr(fill))
			if m.Label != "" {
				fmt.Fprintf(out, `<text x="%.1f" y="%.1f" text-anchor="middle" dominant-baseline="central" font-family="%s" font-size="12" font-weight="600" fill="%s">%s</text>`+"\n",
					pt.X, pt.Y, diagramFontSans, colors.pillInk, escText(m.Label))
			}
		}
		if m.Caption != nil && strings.TrimSpace(*m.Caption) != "" {
			fmt.Fprintf(out, `<text x="%.1f" y="%.1f" text-anchor="middle" font-family="%s" font-size="12" font-weight="600" fill="%s">%s</text>`+"\n",
				pt.X, pt.Y+28.0, diagramFontSans, colors.ink, escText(*m.Caption))
		}
	}
}

func writeSVGShape(out *strings.Builder, k *ShapeElement, colors *svgColors, dark bool) {
	rect := Rect2{X: k.X, Y: k.Y, W: k.W, H: k.H}
	toneFill, toneBorder, toneInk := shapeToneHex(k.Shape, k.Fill, dark)
	border := toneBorder
	if k.Stroke != nil && *k.Stroke != "" {
		border = *k.Stroke
	}
	var r float32
	if k.CornerRadius != nil {
		r = *k.CornerRadius
	} else {
		switch k.Shape {
		case ShapeRect:
			r = 2.0
		case ShapePill:
			r = float32(math.Min(rect.H, rect.W) * 0.5)
		default:
			r = 10.0
		}
	}
	filterAttr := ""
	if k.Shape == ShapeCard || k.Shape == ShapeSticky {
		filterAttr = ` filter="url(#wb-shadow)"`
	}
	dash := ""
	switch k.StrokeStyle {
	case StrokeDashed:
		dash = ` stroke-dasharray="6 4"`
	case StrokeDotted:
		dash = ` stroke-dasharray="2 4"`
	}
	writeSVGShapeGeom(out, rect, k.Shape, r, dash, toneFill, border, filterAttr)

	stickerSVG, hasSticker := ResolveStickerSVG(k.Sticker, k.StickerSVG)
	if hasSticker {
		const sw, sh = 58.0, 58.0
		writeNestedSVG(out, k.X+(k.W-sw)*0.5, k.Y-24.0, sw, sh, stickerSVG)
	}

	if k.Badge != nil && strings.TrimSpace(*k.Badge) != "" {
		b := *k.Badge
		bw := math.Max(MeasureTextSpan(b, 9.5, true)+12.0, 28.0)
		badgeBg, badgeInk := toneBorder, toneInk
		if k.Fill == FillBerry {
			badgeBg, badgeInk = colors.pillBg, colors.pillInk
		}
		fmt.Fprintf(out, `<rect x="%.1f" y="%.1f" width="%.1f" height="18" rx="9" fill="%s"/>`+"\n",
			rect.Right()-bw-8.0, rect.Y+8.0, bw, escAttr(badgeBg))
		fmt.Fprintf(out, `<text x="%.1f" y="%.1f" text-anchor="middle" dominant-baseline="central" font-family="%s" font-size="9.5" font-weight="600" fill="%s">%s</text>`+"\n",
			rect.Right()-bw*0.5-8.0, rect.Y+17.0, diagramFontSans, escAttr(badgeInk), escText(b))
	}

	if strings.TrimSpace(k.Title) != "" || strings.TrimSpace(k.Body) != "" {
		layout := LayoutCard(rect, k.Title, k.Body, hasSticker)
		tx, anchor := rect.Center().X, "middle"
		switch k.Align {
		case TextAlignLeft:
			tx, anchor = rect.X+12.0, "start"
		case TextAlignRight:
			tx, anchor = rect.Right()-12.0, "end"
		}
		compact := rect.H <= 44.0
		fs, fw := "13", "600"
		if compact {
			fs, fw = "12.5", "400"
		} else if strings.TrimSpace(k.Body) == "" {
			fs, fw = "13", "500"
		}
		baselineOff := 11.5
		if compact {
			baselineOff = 11.0
		}
		for i, line := range layout.TitleLines {
			ly := layout.TitleY + float64(i)*layout.LineHeightTitle + baselineOff
			fmt.Fprintf(out, `<text x="%.1f" y="%.1f" text-anchor="%s" font-family="%s" font-size="%s" font-weight="%s" fill="%s">%s</text>`+"\n",
				tx, ly, anchor, diagramFontSans, fs, fw, escAttr(toneInk), escText(line))
		}
		for i, line := range layout.BodyLines {
			ly := layout.BodyY + float64(i)*layout.LineHeightBody + 10.5
			fmt.Fprintf(out, `<text x="%.1f" y="%.1f" text-anchor="%s" font-family="%s" font-size="11.5" fill="%s" fill-opacity="0.84">%s</text>`+"\n",
				tx, ly, anchor, diagramFontSans, escAttr(toneInk), escText(line))
		}
	}
}

func writeSVGShapeGeom(out *strings.Builder, rect Rect2, shape ShapeKind, r float32, dashAttr, fill, border, filterAttr string) {
	switch shape {
	case ShapeEllipse:
		c := rect.Center()
		fmt.Fprintf(out, `<ellipse cx="%.1f" cy="%.1f" rx="%.1f" ry="%.1f" fill="%s" stroke="%s" stroke-width="1.25"%s/>`+"\n",
			c.X, c.Y, rect.W*0.5, rect.H*0.5, escAttr(fill), escAttr(border), dashAttr)
	case ShapeDiamond:
		c := rect.Center()
		fmt.Fprintf(out, `<polygon points="%.1f,%.1f %.1f,%.1f %.1f,%.1f %.1f,%.1f" fill="%s" stroke="%s" stroke-width="1.25" stroke-linejoin="round"%s/>`+"\n",
			c.X, rect.Y, rect.Right(), c.Y, c.X, rect.Bottom(), rect.X, c.Y, escAttr(fill), escAttr(border), dashAttr)
	case ShapeTriangle:
		c := rect.Center()
		fmt.Fprintf(out, `<polygon points="%.1f,%.1f %.1f,%.1f %.1f,%.1f" fill="%s" stroke="%s" stroke-width="1.25" stroke-linejoin="round"%s/>`+"\n",
			c.X, rect.Y, rect.Right(), rect.Bottom(), rect.X, rect.Bottom(), escAttr(fill), escAttr(border), dashAttr)
	case ShapeCylinder:
		ry := clampF64(rect.H*0.16, 8.0, 18.0)
		fmt.Fprintf(out, `<path d="M %.1f %.1f C %.1f %.1f %.1f %.1f %.1f %.1f L %.1f %.1f C %.1f %.1f %.1f %.1f %.1f %.1f Z" fill="%s" stroke="%s" stroke-width="1.25"%s/>`+"\n",
			rect.X, rect.Y+ry,
			rect.X, rect.Y, rect.Right(), rect.Y, rect.Right(), rect.Y+ry,
			rect.Right(), rect.Bottom()-ry,
			rect.Right(), rect.Bottom(), rect.X, rect.Bottom(), rect.X, rect.Bottom()-ry,
			escAttr(fill), escAttr(border), dashAttr)
		fmt.Fprintf(out, `<ellipse cx="%.1f" cy="%.1f" rx="%.1f" ry="%.1f" fill="none" stroke="%s" stroke-width="1.25"/>`+"\n",
			rect.Center().X, rect.Y+ry, rect.W*0.5, ry, escAttr(border))
	default:
		fmt.Fprintf(out, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="%.1f" fill="%s" stroke="%s" stroke-width="1.2"%s%s/>`+"\n",
			rect.X, rect.Y, rect.W, rect.H, r, escAttr(fill), escAttr(border), dashAttr, filterAttr)
	}
}

func writeSVGTable(out *strings.Builder, k *TableElement, colors *svgColors, dark bool) {
	rect := Rect2{X: k.X, Y: k.Y, W: k.W, H: k.H}
	toneFill, toneBorder, _ := fillToneHex(k.Fill, dark)
	layout := LayoutTable(rect, k.Headers, k.Rows)
	fmt.Fprintf(out, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="8" fill="%s" stroke="%s" stroke-width="1.2" filter="url(#wb-shadow)"/>`+"\n",
		k.X, k.Y, k.W, k.H, escAttr(toneFill), escAttr(toneBorder))
	if layout.HeaderHeight > 0 {
		fmt.Fprintf(out, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="8" fill="%s"/>`+"\n",
			k.X, k.Y, k.W, layout.HeaderHeight, colors.tableHeaderBg)
		fmt.Fprintf(out, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="%s" stroke-width="1.1"/>`+"\n",
			k.X, k.Y+layout.HeaderHeight, rect.Right(), k.Y+layout.HeaderHeight, escAttr(toneBorder))
	}
	for c := 1; c < layout.ColCount; c++ {
		cx := k.X + float64(c)*layout.ColWidth
		fmt.Fprintf(out, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="%s" stroke-width="1"/>`+"\n",
			cx, k.Y, cx, rect.Bottom(), colors.line)
	}
	for rIdx := 1; rIdx < len(k.Rows); rIdx++ {
		ry := k.Y + layout.HeaderHeight + float64(rIdx)*layout.RowHeight
		if ry < rect.Bottom() {
			fmt.Fprintf(out, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="%s" stroke-width="1"/>`+"\n",
				k.X, ry, rect.Right(), ry, colors.line)
		}
	}
	for c := 0; c < len(k.Headers) && c < layout.ColCount; c++ {
		fmt.Fprintf(out, `<text x="%.1f" y="%.1f" dominant-baseline="central" font-family="%s" font-size="12" font-weight="600" fill="%s">%s</text>`+"\n",
			k.X+float64(c)*layout.ColWidth+10.0, k.Y+layout.HeaderHeight*0.5, diagramFontSans, colors.ink, escText(k.Headers[c]))
	}
	for rIdx, row := range k.Rows {
		cy := k.Y + layout.HeaderHeight + (float64(rIdx)+0.5)*layout.RowHeight
		if cy > rect.Bottom()-4.0 {
			break
		}
		for c := 0; c < len(row) && c < layout.ColCount; c++ {
			fmt.Fprintf(out, `<text x="%.1f" y="%.1f" dominant-baseline="central" font-family="%s" font-size="11.5" fill="%s">%s</text>`+"\n",
				k.X+float64(c)*layout.ColWidth+10.0, cy, diagramFontSans, colors.muted, escText(row[c]))
		}
	}
}

func writeSVGImage(out *strings.Builder, k *ImageElement, colors *svgColors) {
	fmt.Fprintf(out, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="10" fill="%s" stroke="%s" stroke-width="1.25"/>`+"\n",
		k.X, k.Y, k.W, k.H, colors.side, colors.containerBorder)
	cx := k.X + k.W*0.5
	cy := k.Y + k.H*0.5 - 6.0
	fmt.Fprintf(out, `<polygon points="%.1f,%.1f %.1f,%.1f %.1f,%.1f %.1f,%.1f %.1f,%.1f" fill="%s"/>`+"\n",
		cx-22.0, cy+14.0, cx-7.0, cy-6.0, cx+6.0, cy+8.0, cx+14.0, cy-1.0, cx+24.0, cy+14.0, colors.faint)
	caption := k.URI
	if k.Alt != nil && *k.Alt != "" {
		caption = *k.Alt
	}
	if caption != "" {
		fmt.Fprintf(out, `<text x="%.1f" y="%.1f" text-anchor="middle" font-family="%s" font-size="11" fill="%s">%s</text>`+"\n",
			cx, k.Y+k.H-10.0, diagramFontSans, colors.muted, escText(caption))
	}
}

func writeSVGHTMLEmbed(out *strings.Builder, k *HTMLEmbedElement, colors *svgColors, dark bool) {
	bg, _, _ := fillToneHex(FillDefault, dark)
	fmt.Fprintf(out, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="10" fill="%s" stroke="%s" stroke-width="1.25"/>`+"\n",
		k.X, k.Y, k.W, k.H, bg, colors.containerBorder)
	fmt.Fprintf(out, `<rect x="%.1f" y="%.1f" width="%.1f" height="26" rx="10" fill="%s"/>`+"\n",
		k.X, k.Y, k.W, colors.containerHeaderBg)
	title := "Embed"
	if k.Title != nil {
		title = *k.Title
	}
	fmt.Fprintf(out, `<text x="%.1f" y="%.1f" dominant-baseline="central" font-family="%s" font-size="11" font-weight="600" fill="%s">%s</text>`+"\n",
		k.X+10.0, k.Y+13.0, diagramFontSans, colors.ink, escText(title))
}

func writeSVGSticker(out *strings.Builder, k *StickerElement) {
	sticker := k.Sticker
	if src, ok := ResolveStickerSVG(&sticker, k.SVG); ok {
		writeNestedSVG(out, k.X, k.Y, k.W, k.H, src)
	}
}

func writeSVGPath(out *strings.Builder, k *PathElement) {
	outline := BuildInkOutline(k.Points, k.StrokeWidth, k.Mode)
	if len(outline) == 0 {
		return
	}
	op := "0.95"
	if k.Mode == InkHighlighter {
		op = "0.34"
	}
	var d strings.Builder
	d.Grow(len(outline) * 16)
	for i, pt := range outline {
		if i == 0 {
			fmt.Fprintf(&d, "M %.2f %.2f", pt.X, pt.Y)
		} else {
			fmt.Fprintf(&d, " L %.2f %.2f", pt.X, pt.Y)
		}
	}
	d.WriteString(" Z")
	fmt.Fprintf(out, `<path d="%s" fill="%s" fill-opacity="%s"/>`+"\n", d.String(), escAttr(k.Stroke), op)
}

func writeSVGText(out *strings.Builder, k *TextElement, colors *svgColors, dark bool) {
	if k.Fill != nil {
		bf, bb, _ := fillToneHex(*k.Fill, dark)
		fmt.Fprintf(out, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="8" fill="%s" stroke="%s" stroke-width="1"/>`+"\n",
			k.X, k.Y, k.W, k.H, escAttr(bf), escAttr(bb))
	}
	ink := colors.ink
	if k.Variant == TextSubtitle {
		ink = colors.muted
	}
	if k.Color != nil && *k.Color != "" {
		ink = *k.Color
	}

	switch k.Variant {
	case TextTitle:
		fs := f32Or(k.FontSize, 30.0)
		tx, anchor := k.X, "start"
		switch k.Align {
		case TextAlignCenter:
			tx, anchor = k.X+k.W*0.5, "middle"
		case TextAlignRight:
			tx, anchor = k.X+k.W, "end"
		}
		fmt.Fprintf(out, `<text x="%.1f" y="%.1f" text-anchor="%s" font-family="%s" font-size="%.1f" font-weight="600" fill="%s">%s</text>`+"\n",
			tx, k.Y+float64(fs)*0.92, anchor, diagramFontSans, fs, escAttr(ink), escText(k.Label))
	case TextSubtitle:
		fs := f32Or(k.FontSize, 13.5)
		if k.Highlight != nil {
			if span, ok := LocateHighlightSpan(k.Label, *k.Highlight, float64(fs), k.W, k.Align); ok {
				pillX := k.X + span.BoxOffsetX
				fmt.Fprintf(out, `<rect x="%.1f" y="%.1f" width="%.1f" height="21" rx="4" fill="%s"/>`+"\n",
					pillX, k.Y, span.BoxWidth, colors.highlightBg)
				tx, anchor := k.X, "start"
				switch k.Align {
				case TextAlignCenter:
					tx, anchor = k.X+k.W*0.5, "middle"
				case TextAlignRight:
					tx, anchor = k.X+k.W, "end"
				}
				fmt.Fprintf(out, `<text x="%.1f" y="%.1f" text-anchor="%s" font-family="%s" font-size="%.1f" fill="%s"><tspan>%s</tspan><tspan fill="%s" font-weight="500">%s</tspan><tspan>%s</tspan></text>`+"\n",
					tx, k.Y+14.5, anchor, diagramFontSans, fs, escAttr(ink),
					escText(span.Before), colors.highlightInk, escText(span.Highlighted), escText(span.After))
				return
			}
		}
		fmt.Fprintf(out, `<text x="%.1f" y="%.1f" font-family="%s" font-size="%.1f" fill="%s">%s</text>`+"\n",
			k.X, k.Y+14.5, diagramFontSans, fs, escAttr(ink), escText(k.Label))
	case TextCallout:
		ix := k.X + 12.0
		iy := k.Y + 15.0
		fmt.Fprintf(out, `<polygon points="%.1f,%.1f %.1f,%.1f %.1f,%.1f" fill="#ffe380" stroke="%s" stroke-width="1.5" stroke-linejoin="round"/>`+"\n",
			ix, iy-9.0, ix+9.0, iy+7.0, ix-9.0, iy+7.0, colors.ink)
		fmt.Fprintf(out, `<text x="%.1f" y="%.1f" text-anchor="middle" dominant-baseline="central" font-family="%s" font-size="10" font-weight="700" fill="#1c1917">!</text>`+"\n",
			ix, iy+1.5, diagramFontSans)
		lines := WrapText(k.Label, math.Max(k.W-34.0, 60.0), 12.0, false, 3)
		for i, line := range lines {
			fmt.Fprintf(out, `<text x="%.1f" y="%.1f" font-family="%s" font-size="12" font-weight="500" fill="%s">%s</text>`+"\n",
				k.X+28.0, k.Y+16.5+float64(i)*16.0, diagramFontSans, colors.ink, escText(line))
		}
	default:
		fs := f32Or(k.FontSize, 13.0)
		lines := WrapText(k.Label, math.Max(k.W-16.0, 48.0), float64(fs), false, 6)
		tx, anchor := k.X+8.0, "start"
		switch k.Align {
		case TextAlignCenter:
			tx, anchor = k.X+k.W*0.5, "middle"
		case TextAlignRight:
			tx, anchor = k.X+k.W-8.0, "end"
		}
		for i, line := range lines {
			fmt.Fprintf(out, `<text x="%.1f" y="%.1f" text-anchor="%s" font-family="%s" font-size="%.1f" fill="%s">%s</text>`+"\n",
				tx, k.Y+16.0+float64(i)*(float64(fs)+5.0), anchor, diagramFontSans, fs, escAttr(ink), escText(line))
		}
	}
}

func writeSVGHead(out *strings.Builder, shape HeadShape, color string) {
	switch shape.Kind {
	case HeadTriangle:
		a, b, c := shape.Triangle[0], shape.Triangle[1], shape.Triangle[2]
		fmt.Fprintf(out, `<polygon points="%.1f,%.1f %.1f,%.1f %.1f,%.1f" fill="%s"/>`+"\n",
			a.X, a.Y, b.X, b.Y, c.X, c.Y, escAttr(color))
	case HeadDiamond:
		a, b, c, d := shape.Diamond[0], shape.Diamond[1], shape.Diamond[2], shape.Diamond[3]
		fmt.Fprintf(out, `<polygon points="%.1f,%.1f %.1f,%.1f %.1f,%.1f %.1f,%.1f" fill="%s"/>`+"\n",
			a.X, a.Y, b.X, b.Y, c.X, c.Y, d.X, d.Y, escAttr(color))
	case HeadCircle:
		fmt.Fprintf(out, `<circle cx="%.1f" cy="%.1f" r="%.1f" fill="%s"/>`+"\n",
			shape.Center.X, shape.Center.Y, shape.Radius, escAttr(color))
	}
}

func writeSVGPresences(out *strings.Builder, presences []Presence, colors *svgColors, dark bool) {
	for i := range presences {
		p := &presences[i]
		color := presenceHex(p.Color, dark)
		if p.CustomColor != nil && *p.CustomColor != "" {
			color = *p.CustomColor
		}
		statusOpt := ""
		if p.Status != nil {
			statusOpt = strings.TrimSpace(*p.Status)
		}

		if r, ok := p.RegionRect(); ok {
			fmt.Fprintf(out, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="12" fill="%s" fill-opacity="0.09" stroke="%s" stroke-width="1.6" stroke-dasharray="6 4"/>`+"\n",
				r.X, r.Y, r.W, r.H, escAttr(color), escAttr(color))
			badge := p.Name
			if statusOpt != "" {
				badge = p.Name + " · " + statusOpt
			}
			bw := math.Max(MeasureTextSpan(badge, 11.0, true)+18.0, 48.0)
			fmt.Fprintf(out, `<rect x="%.1f" y="%.1f" width="%.1f" height="22" rx="11" fill="%s"/>`+"\n",
				r.X+10.0, r.Y-11.0, bw, escAttr(color))
			fmt.Fprintf(out, `<text x="%.1f" y="%.1f" text-anchor="middle" dominant-baseline="central" font-family="%s" font-size="11" font-weight="600" fill="%s">%s</text>`+"\n",
				r.X+10.0+bw*0.5, r.Y, diagramFontSans, colors.pillInk, escText(badge))
			if p.Kind == PresenceKindHighlight || p.Kind == PresenceKindClaim {
				continue
			}
		}

		if !p.HasCursor {
			continue
		}
		fmt.Fprintf(out, `<g transform="translate(%.1f %.1f)">`+"\n", p.X, p.Y)
		fmt.Fprintf(out, `<polygon points="0,0 11,5.5 6,7.2 4.2,12.2" fill="%s" stroke="%s" stroke-width="1.2"/>`+"\n",
			escAttr(color), colors.page)
		if statusOpt != "" && utf8.RuneCountInString(statusOpt) > 14 {
			pillW := clampF64(MeasureTextSpan(statusOpt, 12.5, false)+52.0, 160.0, 580.0)
			closeCX := 10.0 + pillW - 17.0
			const closeCY = 26.0
			fmt.Fprintf(out, `<rect x="10" y="10" width="%.1f" height="32" rx="10" fill="%s" filter="url(#wb-shadow)"/>`+"\n",
				pillW, escAttr(color))
			fmt.Fprintf(out, `<text x="24" y="26" text-anchor="start" dominant-baseline="central" font-family="%s" font-size="12.5" font-weight="500" fill="%s">%s</text>`+"\n",
				diagramFontSans, colors.pillInk, escText(statusOpt))
			fmt.Fprintf(out, `<path d="M %.1f %.1f L %.1f %.1f M %.1f %.1f L %.1f %.1f" stroke="%s" stroke-opacity="0.85" stroke-width="1.4" stroke-linecap="round"/>`+"\n",
				closeCX-3.5, closeCY-3.5, closeCX+3.5, closeCY+3.5, closeCX+3.5, closeCY-3.5, closeCX-3.5, closeCY+3.5, colors.pillInk)
		} else {
			label := p.Name
			if statusOpt != "" {
				label = p.Name + " · " + statusOpt
			}
			pillW := math.Max(MeasureTextSpan(label, 11.5, true)+18.0, 40.0)
			fmt.Fprintf(out, `<rect x="10" y="10" width="%.1f" height="22" rx="11" fill="%s" filter="url(#wb-shadow)"/>`+"\n",
				pillW, escAttr(color))
			fmt.Fprintf(out, `<text x="%.1f" y="21" text-anchor="middle" dominant-baseline="central" font-family="%s" font-size="11.5" font-weight="600" fill="%s">%s</text>`+"\n",
				10.0+pillW*0.5, diagramFontSans, colors.pillInk, escText(label))
		}
		out.WriteString("</g>")
	}
}

func routeShapeSVGD(shape RouteShape) string {
	if shape.IsCubic {
		return CubicsToSVGPath(shape.Cubics)
	}
	var d strings.Builder
	for i, p := range shape.Polyline {
		if i == 0 {
			fmt.Fprintf(&d, "M %.1f %.1f", p.X, p.Y)
		} else {
			fmt.Fprintf(&d, " L %.1f %.1f", p.X, p.Y)
		}
	}
	return d.String()
}

func writeNestedSVG(out *strings.Builder, x, y, w, h float64, raw string) {
	trimmed := strings.TrimSpace(raw)
	openEnd := strings.IndexByte(trimmed, '>')
	closeStart := strings.LastIndex(trimmed, "</svg>")
	if openEnd >= 0 && closeStart > openEnd {
		openTag := trimmed[:openEnd]
		inner := trimmed[openEnd+1 : closeStart]
		viewBox := extractAttr(openTag, "viewBox")
		if viewBox == "" {
			viewBox = "0 0 64 64"
		}
		fmt.Fprintf(out, `<svg x="%.1f" y="%.1f" width="%.1f" height="%.1f" viewBox="%s">%s</svg>`+"\n",
			x, y, w, h, escAttr(viewBox), inner)
	}
}

func extractAttr(tag, name string) string {
	needleDQ := name + `="`
	if _, after, ok := strings.Cut(tag, needleDQ); ok {
		rest := after
		if before, _, ok := strings.Cut(rest, "\""); ok {
			return before
		}
	}
	needleSQ := name + `='`
	if _, after, ok := strings.Cut(tag, needleSQ); ok {
		rest := after
		if before, _, ok := strings.Cut(rest, "'"); ok {
			return before
		}
	}
	return ""
}

func escText(raw string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
	)
	return r.Replace(raw)
}

func escAttr(raw string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return r.Replace(raw)
}

const diagramFontSans = "PingFang SC, -apple-system, BlinkMacSystemFont, Helvetica Neue, sans-serif"

type svgColors struct {
	page              string
	side              string
	ink               string
	muted             string
	faint             string
	line              string
	gridMinor         string
	gridMajor         string
	gridDot           string
	tlStart           string
	tlMid             string
	tlEnd             string
	pillBg            string
	pillInk           string
	minorBg           string
	minorBorder       string
	highlightBg       string
	highlightInk      string
	arrowDefault      string
	arrowLabelBg      string
	containerBg       string
	containerBorder   string
	containerHeaderBg string
	tableHeaderBg     string
	shadowColor       string
	shadowOpacity     string
}

var svgColorsLight = svgColors{
	page:              "#fcfcfb",
	side:              "#f6f5f3",
	ink:               "#1c1917",
	muted:             "#5e5852",
	faint:             "#716a64",
	line:              "#ded8ce",
	gridMinor:         "#f2efe9",
	gridMajor:         "#e6e2da",
	gridDot:           "#d6cfc5",
	tlStart:           "#dd6f57",
	tlMid:             "#ec9658",
	tlEnd:             "#e5864c",
	pillBg:            "#d86c51",
	pillInk:           "#fefefe",
	minorBg:           "#fcfcfb",
	minorBorder:       "#d4cdc3",
	highlightBg:       "#e0ebf9",
	highlightInk:      "#2c5ea8",
	arrowDefault:      "#8a8178",
	arrowLabelBg:      "#fcfcfb",
	containerBg:       "#ffffff",
	containerBorder:   "#e5e1db",
	containerHeaderBg: "#ebe6de",
	tableHeaderBg:     "#f3f0eb",
	shadowColor:       "#1c1917",
	shadowOpacity:     "0.09",
}

var svgColorsDark = svgColors{
	page:              "#151413",
	side:              "#1b1a18",
	ink:               "#ecebe8",
	muted:             "#a9a49e",
	faint:             "#8b867f",
	line:              "#3a3732",
	gridMinor:         "#201e1b",
	gridMajor:         "#2b2824",
	gridDot:           "#3b3732",
	tlStart:           "#e48369",
	tlMid:             "#ef9f64",
	tlEnd:             "#e8925c",
	pillBg:            "#d87158",
	pillInk:           "#fcfcfb",
	minorBg:           "#262421",
	minorBorder:       "#524d47",
	highlightBg:       "#263952",
	highlightInk:      "#8ec1f2",
	arrowDefault:      "#9e978f",
	arrowLabelBg:      "#1b1a18",
	containerBg:       "#1d1c19",
	containerBorder:   "#3a3732",
	containerHeaderBg: "#262420",
	tableHeaderBg:     "#23211e",
	shadowColor:       "#000000",
	shadowOpacity:     "0.34",
}

func svgColorsForMode(dark bool) *svgColors {
	if dark {
		return &svgColorsDark
	}
	return &svgColorsLight
}

func fillToneHex(fill WbFill, dark bool) (bg, border, ink string) {
	if dark {
		switch fill {
		case "", FillDefault:
			return "#23211e", "#3e3a35", "#ecebe8"
		case FillSun:
			return "#4a3d1f", "#8a6f2e", "#f9ecc2"
		case FillPeach:
			return "#4d3121", "#9e633f", "#fadbc4"
		case FillLeaf:
			return "#253b25", "#4d7a44", "#d7eec7"
		case FillWater:
			return "#1f344b", "#4a7bad", "#d2e7fc"
		case FillLavender:
			return "#322848", "#7861aa", "#e7defc"
		case FillBerry:
			return "#492825", "#a85b52", "#fad8d2"
		case FillSide:
			return "#1b1a18", "#383530", "#ecebe8"
		default:
			return string(fill), "#4a4640", "#ecebe8"
		}
	}
	switch fill {
	case "", FillDefault:
		return "#fffdf9", "#ded8ce", "#1c1917"
	case FillSun:
		return "#ffe57f", "#e8c456", "#1c1917"
	case FillPeach:
		return "#f9ba7b", "#e29a57", "#1c1917"
	case FillLeaf:
		return "#cce6b6", "#9ac17a", "#1c1917"
	case FillWater:
		return "#cde2f8", "#94bae2", "#1c1917"
	case FillLavender:
		return "#dfd4f8", "#b39de4", "#1c1917"
	case FillBerry:
		return "#f8d0ca", "#de9a90", "#1c1917"
	case FillSide:
		return "#f6f5f3", "#d8d2c7", "#1c1917"
	default:
		return string(fill), "#cfc9bf", "#1c1917"
	}
}

func shapeToneHex(shape ShapeKind, fill WbFill, dark bool) (bg, border, ink string) {
	if shape == ShapeSticky {
		if dark {
			switch fill {
			case FillSun:
				return "#5b4814", "#9d7b22", "#fceeae"
			case FillPeach:
				return "#59351a", "#ab6b39", "#ffe2c7"
			case FillLeaf:
				return "#1f4a24", "#458c4d", "#d7f6d9"
			case FillWater:
				return "#1b3b5c", "#4482bf", "#d8ecff"
			case FillLavender:
				return "#382b59", "#7c63bd", "#e9e0ff"
			case FillBerry:
				return "#542239", "#a64d75", "#ffdce9"
			case FillSide:
				return "#2d2c28", "#47453f", "#ecebe8"
			default:
				return fillToneHex(fill, dark)
			}
		}
		switch fill {
		case FillSun:
			return "#f7d02c", "#e0b918", "#1c1917"
		case FillPeach:
			return "#f8b16e", "#de9450", "#241911"
		case FillLeaf:
			return "#6ed16f", "#55b856", "#152015"
		case FillWater:
			return "#69aef4", "#4f95dc", "#141d26"
		case FillLavender:
			return "#b39bf2", "#957bd9", "#1d172c"
		case FillBerry:
			return "#f080ae", "#d76594", "#23141c"
		case FillSide:
			return "#d8d6d2", "#c5c2bc", "#1c1917"
		default:
			return fillToneHex(fill, dark)
		}
	}
	if shape == ShapePill || shape == ShapeRounded {
		if dark {
			switch fill {
			case FillSide:
				return "#2c2b28", "#45423d", "#ecebe8"
			case FillLavender:
				return "#3d2e66", "#7d64c2", "#efeaff"
			default:
				return fillToneHex(fill, dark)
			}
		}
		switch fill {
		case FillSide:
			return "#d6d5d2", "#c4c2be", "#1c1917"
		case FillLavender:
			return "#b5a2f2", "#947de0", "#1c1917"
		default:
			return fillToneHex(fill, dark)
		}
	}
	return fillToneHex(fill, dark)
}

func presenceHex(color PresenceColor, dark bool) string {
	if dark {
		switch color {
		case PresenceTeal:
			return "#3ab2a4"
		case PresenceBlue:
			return "#6aa6dc"
		case PresenceLeaf:
			return "#8dbb5c"
		case PresenceWheat:
			return "#e5a93c"
		case PresenceLavender:
			return "#b48ef5"
		default:
			return "#d96d3d"
		}
	}
	switch color {
	case PresenceTeal:
		return "#1a7f74"
	case PresenceBlue:
		return "#2c6aa3"
	case PresenceLeaf:
		return "#4d7a2a"
	case PresenceWheat:
		return "#c48b20"
	case PresenceLavender:
		return "#7c52a8"
	default:
		return "#c8561f"
	}
}

// DiagramFontSans is the default sans-serif font stack for canvas text.
const DiagramFontSans = diagramFontSans

// SVGPageHex returns the default page background hex color for light/dark mode.
func SVGPageHex(dark bool) string { return svgColorsForMode(dark).page }

// ExportBounds computes the padded world bounding box enclosing all elements, container titles, and presences.
func ExportBounds(doc *BoardDoc) Rect2 {
	raw, ok := doc.ContentBounds()
	if !ok {
		raw = Rect2{X: 0, Y: 0, W: 960, H: 540}
	}
	out := raw.Expand(48.0)
	for i := range doc.Elements {
		if cont, ok := doc.Elements[i].Kind.(*ContainerElement); ok && strings.TrimSpace(cont.Title) != "" {
			out = out.Union(Rect2{X: cont.X - 12.0, Y: cont.Y - 34.0, W: cont.W + 24.0, H: cont.H + 46.0})
		}
	}
	for i := range doc.Presences {
		p := &doc.Presences[i]
		if r, ok := p.RegionRect(); ok {
			out = out.Union(r.Expand(18.0))
		}
		if !p.HasCursor {
			continue
		}
		statusMsg := ""
		if p.Status != nil {
			statusMsg = strings.TrimSpace(*p.Status)
		}
		var pillW float64
		if statusMsg != "" && utf8.RuneCountInString(statusMsg) > 14 {
			pillW = clampF64(MeasureTextSpan(statusMsg, 12.5, false)+56.0, 160.0, 580.0)
		} else if statusMsg != "" {
			pillW = math.Max(MeasureTextSpan(p.Name+" · "+statusMsg, 11.5, true)+28.0, 70.0)
		} else {
			pillW = math.Max(MeasureTextSpan(p.Name, 11.5, true)+28.0, 70.0)
		}
		pr := Rect2{X: p.X - 16.0, Y: p.Y - 16.0, W: pillW + 36.0, H: 62.0}
		out = out.Union(pr)
	}
	return Rect2{
		X: math.Floor(out.X),
		Y: math.Floor(out.Y),
		W: math.Ceil(math.Max(out.W, 320.0)),
		H: math.Ceil(math.Max(out.H, 240.0)),
	}
}

// ExportJSON exports doc to a pretty-printed JSON payload matching v-whiteboard's export_json.
func ExportJSON(doc *BoardDoc) (string, error) {
	elements := make([]json.RawMessage, 0, len(doc.Elements))
	for i := range doc.Elements {
		raw := EncodeElementRaw(&doc.Elements[i])
		if len(raw) > 0 {
			elements = append(elements, raw)
		}
	}
	presences := doc.Presences
	if presences == nil {
		presences = []Presence{}
	}
	type exportPayload struct {
		Meta      BoardMeta         `json:"meta"`
		Elements  []json.RawMessage `json:"elements"`
		Presences []Presence        `json:"presences"`
		Seq       int64             `json:"seq"`
	}
	b, err := json.MarshalIndent(exportPayload{
		Meta:      doc.Meta,
		Elements:  elements,
		Presences: presences,
		Seq:       doc.Seq,
	}, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}
