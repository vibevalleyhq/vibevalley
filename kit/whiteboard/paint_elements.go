package whiteboard

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type arrowLabelCacheKey struct {
	doc   *BoardDoc
	seq   int64
	ver   int64
	count int
}

var (
	arrowLabelCacheMu      sync.Mutex
	arrowLabelCacheKeyLast arrowLabelCacheKey
	arrowLabelCacheVal     map[ElementID]Point2

	wbPathCacheMu sync.RWMutex
	wbPathCache   = make(map[string]*ui.Path, 128)
)

func cachedArrowLabelPositions(doc *BoardDoc, lookup map[ElementID]Rect2) map[ElementID]Point2 {
	if doc == nil {
		return nil
	}
	key := arrowLabelCacheKey{doc: doc, seq: doc.Seq, ver: doc.Version, count: len(doc.Elements)}
	arrowLabelCacheMu.Lock()
	if arrowLabelCacheVal != nil && arrowLabelCacheKeyLast == key {
		out := arrowLabelCacheVal
		arrowLabelCacheMu.Unlock()
		return out
	}
	arrowLabelCacheMu.Unlock()

	computed := ResolveArrowLabelPositions(doc, lookup)
	arrowLabelCacheMu.Lock()
	arrowLabelCacheKeyLast = key
	arrowLabelCacheVal = computed
	arrowLabelCacheMu.Unlock()
	return computed
}

func cachedWBPath(key string, build func() *ui.Path) *ui.Path {
	wbPathCacheMu.RLock()
	if p, ok := wbPathCache[key]; ok {
		wbPathCacheMu.RUnlock()
		return p
	}
	wbPathCacheMu.RUnlock()

	p := build()
	wbPathCacheMu.Lock()
	if len(wbPathCache) >= 1024 {
		clear(wbPathCache)
	}
	wbPathCache[key] = p
	wbPathCacheMu.Unlock()
	return p
}

func uiRect(r Rect2) ui.Rect {
	return ui.Rect{X: float32(r.X), Y: float32(r.Y), W: float32(r.W), H: float32(r.H)}
}

func scaleAlpha(c style.Color, factor float32) style.Color {
	if factor >= 0.999 {
		return c
	}
	if factor <= 0 {
		return c.Alpha(0)
	}
	return c.Alpha((float32(c.A) / 255.0) * factor)
}

func fastShadowColor(pal *WhiteboardPalette) style.Color {
	return pal.CardShadow.Alpha(0.08)
}

func drawRoundRectShadowed(p *ui.Painter, r ui.Rect, radius float32, fill style.Color, pal *WhiteboardPalette, fastShadows bool, blur, dy float32) {
	if fastShadows {
		sr := ui.Rect{X: r.X, Y: r.Y + dy, W: r.W, H: r.H}
		p.Fill(sr, fastShadowColor(pal), radius)
		p.Fill(r, fill, radius)
		return
	}
	p.Shadow(r, radius, 0, dy, blur, 0, pal.CardShadow)
	p.Fill(r, fill, radius)
}

func drawTextAligned(p *ui.Painter, text string, x, y, size float32, weight int, color style.Color, align TextAlign, baseline string) {
	if text == "" {
		return
	}
	st := style.Of(
		style.Font(diagramFontSans),
		style.FontSize(size),
		style.FontWeight(weight),
	)
	layout := p.ShapeText(text, st, 0)
	tw, th := float32(0), float32(0)
	if layout != nil {
		tw, th = layout.Width, layout.Height
	}
	if tw <= 0 {
		tw = float32(MeasureTextSpan(text, float64(size), weight >= 600))
	}
	if th <= 0 {
		th = size * 1.25
	}
	dx := float32(0)
	switch align {
	case TextAlignCenter:
		dx = -tw * 0.5
	case TextAlignRight:
		dx = -tw
	}
	dy := float32(0)
	switch baseline {
	case "middle":
		dy = -th * 0.5
	case "bottom":
		dy = -th
	}
	if layout != nil {
		p.Text(layout, x+dx, y+dy, color)
	}
}

func addEllipseToPath(path *ui.Path, cx, cy, rx, ry float32) {
	const k = float32(0.5522847498)
	kx := rx * k
	ky := ry * k
	path.MoveTo(cx+rx, cy)
	path.CubeTo(cx+rx, cy+ky, cx+kx, cy+ry, cx, cy+ry)
	path.CubeTo(cx-kx, cy+ry, cx-rx, cy+ky, cx-rx, cy)
	path.CubeTo(cx-rx, cy-ky, cx-kx, cy-ry, cx, cy-ry)
	path.CubeTo(cx+kx, cy-ry, cx+rx, cy-ky, cx+rx, cy)
	path.Close()
}

func addRoundRectToPath(path *ui.Path, rect Rect2, radius float32) {
	maxR := float32(math.Min(rect.W, rect.H) * 0.5)
	r := clampF32(radius, 0, maxR)
	x0, y0 := float32(rect.X), float32(rect.Y)
	x1, y1 := float32(rect.Right()), float32(rect.Bottom())
	if r <= 0.5 {
		path.MoveTo(x0, y0).LineTo(x1, y0).LineTo(x1, y1).LineTo(x0, y1).Close()
		return
	}
	const k = float32(0.5522847498)
	kr := r * k
	path.MoveTo(x0+r, y0)
	path.LineTo(x1-r, y0)
	path.CubeTo(x1-r+kr, y0, x1, y0+r-kr, x1, y0+r)
	path.LineTo(x1, y1-r)
	path.CubeTo(x1, y1-r+kr, x1-r+kr, y1, x1-r, y1)
	path.LineTo(x0+r, y1)
	path.CubeTo(x0+r-kr, y1, x0, y1-r+kr, x0, y1-r)
	path.LineTo(x0, y0+r)
	path.CubeTo(x0, y0+r-kr, x0+r-kr, y0, x0+r, y0)
	path.Close()
}

func buildShapePath(rect Rect2, shape ShapeKind, r float32) *ui.Path {
	path := &ui.Path{}
	switch shape {
	case ShapeEllipse:
		c := rect.Center()
		addEllipseToPath(path, float32(c.X), float32(c.Y), float32(rect.W*0.5), float32(rect.H*0.5))
	case ShapeDiamond:
		c := rect.Center()
		path.MoveTo(float32(c.X), float32(rect.Y)).
			LineTo(float32(rect.Right()), float32(c.Y)).
			LineTo(float32(c.X), float32(rect.Bottom())).
			LineTo(float32(rect.X), float32(c.Y)).
			Close()
	case ShapeTriangle:
		c := rect.Center()
		path.MoveTo(float32(c.X), float32(rect.Y)).
			LineTo(float32(rect.Right()), float32(rect.Bottom())).
			LineTo(float32(rect.X), float32(rect.Bottom())).
			Close()
	case ShapeCylinder:
		ry := clampF64(rect.H*0.16, 8.0, 18.0)
		x0, x1 := float32(rect.X), float32(rect.Right())
		y0, y1 := float32(rect.Y+ry), float32(rect.Bottom()-ry)
		path.MoveTo(x0, y0).
			CubeTo(x0, float32(rect.Y), x1, float32(rect.Y), x1, y0).
			LineTo(x1, y1).
			CubeTo(x1, float32(rect.Bottom()), x0, float32(rect.Bottom()), x0, y1).
			Close()
	default:
		addRoundRectToPath(path, rect, r)
	}
	return path
}

func applyStrokeDash(path *ui.Path, style StrokeStyle, dash, gap, dot float32) {
	switch style {
	case StrokeDashed:
		path.Dash(0, dash, gap)
	case StrokeDotted:
		path.Dash(0, dot, gap)
	}
}

// PaintBoardIntoPainter paints all board elements in canonical 7-pass order into p (already in world space).
func PaintBoardIntoPainter(
	p *ui.Painter,
	doc *BoardDoc,
	lookup map[ElementID]Rect2,
	pal *WhiteboardPalette,
	visibleIndices map[int]struct{},
	editingID *ElementID,
	animHiddenIDs map[ElementID]struct{},
) {
	PaintBoardIntoPainterAnimated(p, doc, lookup, pal, visibleIndices, editingID, nil, animHiddenIDs, false, nil, false, 1.0)
}

// PaintBoardIntoPainterAnimated paints all 7 layers with entrance animations, sketch mode, and semantic LOD.
func PaintBoardIntoPainterAnimated(
	p *ui.Painter,
	doc *BoardDoc,
	lookup map[ElementID]Rect2,
	pal *WhiteboardPalette,
	visibleIndices map[int]struct{},
	editingID *ElementID,
	editingMilestone *int,
	animHiddenIDs map[ElementID]struct{},
	fastShadows bool,
	elementAppear map[ElementID]ElementAppearState,
	sketchMode bool,
	zoom float64,
) {
	collapsedContainers := make(map[ElementID]struct{})
	for i := range doc.Elements {
		if cont, ok := doc.Elements[i].Kind.(*ContainerElement); ok && cont.Collapsed {
			collapsedContainers[doc.Elements[i].ID] = struct{}{}
		}
	}
	hiddenByCollapse := make(map[ElementID]struct{})
	if len(collapsedContainers) > 0 {
		for i := range doc.Elements {
			el := &doc.Elements[i]
			if el.ParentID != nil {
				if _, collapsed := collapsedContainers[*el.ParentID]; collapsed {
					hiddenByCollapse[el.ID] = struct{}{}
				}
			}
		}
	}

	shouldDraw := func(idx int, el *ElementRecord) bool {
		if _, hid := animHiddenIDs[el.ID]; hid {
			return false
		}
		if _, hid := hiddenByCollapse[el.ID]; hid {
			return false
		}
		if len(hiddenByCollapse) > 0 {
			if arr, ok := el.Kind.(*ArrowElement); ok {
				_, fh := hiddenByCollapse[arr.From.ID]
				_, th := hiddenByCollapse[arr.To.ID]
				if (arr.From.Bound && fh) || (arr.To.Bound && th) {
					return false
				}
			}
		}
		if visibleIndices != nil {
			_, vis := visibleIndices[idx]
			return vis
		}
		return true
	}

	appearOf := func(id ElementID) float32 {
		if elementAppear == nil {
			return 1.0
		}
		if st, ok := elementAppear[id]; ok {
			return st.Progress
		}
		return 1.0
	}

	arrowLabelPositions := cachedArrowLabelPositions(doc, lookup)

	// Single-pass 7-bucket partitioning over visible elements (O(V) instead of 7*N scan).
	var buckets [7][]int
	addIdx := func(idx int) {
		el := &doc.Elements[idx]
		if !shouldDraw(idx, el) {
			return
		}
		for pass := range 7 {
			if matchesRenderPass(el.Kind, pass) {
				buckets[pass] = append(buckets[pass], idx)
				return
			}
		}
	}
	if visibleIndices != nil {
		visSorted := make([]int, 0, len(visibleIndices))
		for idx := range visibleIndices {
			if idx >= 0 && idx < len(doc.Elements) {
				visSorted = append(visSorted, idx)
			}
		}
		slices.Sort(visSorted)
		for _, idx := range visSorted {
			addIdx(idx)
		}
	} else {
		for idx := range doc.Elements {
			addIdx(idx)
		}
	}

	for pass := range 7 {
		for _, idx := range buckets[pass] {
			el := &doc.Elements[idx]
			isEditing := editingID != nil && *editingID == el.ID
			hideText := isEditing
			var hideMs *int
			if pass == 2 {
				if isEditing {
					hideMs = editingMilestone
				}
				hideText = isEditing && editingMilestone == nil
			}
			if pass == 5 || pass == 6 {
				hideText = false
			}
			var labelPos *Point2
			if pass == 1 {
				if lp, ok := arrowLabelPositions[el.ID]; ok {
					cp := lp
					labelPos = &cp
				}
			}
			paintElementLOD(p, el, lookup, pal, hideText, hideMs, fastShadows, appearOf(el.ID), labelPos, sketchMode, zoom)
		}
	}
}

func paintElementLOD(
	p *ui.Painter,
	el *ElementRecord,
	lookup map[ElementID]Rect2,
	pal *WhiteboardPalette,
	hideText bool,
	hideMilestone *int,
	fastShadows bool,
	appearProg float32,
	arrowLabelPos *Point2,
	sketchMode bool,
	zoom float64,
) {
	isEntering := appearProg < 0.999
	if isEntering && appearProg <= 0.001 {
		return
	}
	_, isArr := el.Kind.(*ArrowElement)
	_, isPath := el.Kind.(*PathElement)
	isStroke := isArr || isPath
	hasRot := math.Abs(el.RotationDeg) > 1e-4 && !isArr
	appearEase := float32(1.0)
	if isEntering {
		appearEase = EaseOutCubic(appearProg)
	}
	popEntering := isEntering && !isStroke
	alpha := clampF32(el.Opacity, 0, 1)
	if popEntering {
		alpha = clampF32(alpha*appearEase, 0, 1)
	}
	center := el.BBox(lookup).Center()

	drawBody := func() {
		switch k := el.Kind.(type) {
		case *ContainerElement:
			title := k.Title
			if hideText {
				title = ""
			}
			paintContainerUI(p, el.ID, Rect2{X: k.X, Y: k.Y, W: k.W, H: k.H}, title, k.Fill, k.Stroke, k.Collapsed, pal, alpha, sketchMode, zoom)
		case *ClaimElement:
			paintClaimUI(p, Rect2{X: k.X, Y: k.Y, W: k.W, H: k.H}, k.Label, k.AgentID, k.Status, pal, alpha)
		case *ArrowElement:
			if geom, ok := RouteArrow(k.From, k.To, k.Bends, k.Curve, lookup); ok {
				if arrowLabelPos != nil {
					geom.LabelPos = *arrowLabelPos
				}
				col := pal.ArrowDefault
				if k.Stroke != nil {
					if c, ok := ParseHexColor(*k.Stroke); ok {
						col = c
					}
				}
				lbl := k.Label
				if hideText {
					lbl = nil
				}
				paintArrowUI(p, el.ID, &geom, k.Style, k.StartHead, k.EndHead, scaleAlpha(col, alpha), k.StrokeWidth, lbl, pal, appearEase, sketchMode)
			}
		case *TimelineElement:
			paintTimelineUI(p, Rect2{X: k.X, Y: k.Y, W: k.W, H: k.H}, k.Points, k.Milestones, pal, alpha, hideText, hideMilestone, fastShadows)
		case *ShapeElement:
			body := k.Body
			if zoom < 0.35 {
				body = ""
			}
			paintShapeUI(p, el.ID, Rect2{X: k.X, Y: k.Y, W: k.W, H: k.H}, k.Shape, k.Title, body, k.Fill, k.Stroke, k.StrokeStyle, k.CornerRadius, k.Sticker, k.StickerSVG, k.Badge, k.Align, pal, alpha, hideText, fastShadows, sketchMode)
		case *TableElement:
			paintTableUI(p, Rect2{X: k.X, Y: k.Y, W: k.W, H: k.H}, k.Headers, k.Rows, k.Fill, pal, alpha, fastShadows)
		case *ImageElement:
			paintImageCardUI(p, Rect2{X: k.X, Y: k.Y, W: k.W, H: k.H}, k.Alt, k.URI, pal, alpha)
		case *HTMLEmbedElement:
			paintHTMLCardUI(p, Rect2{X: k.X, Y: k.Y, W: k.W, H: k.H}, k.Title, pal, alpha)
		case *TextElement:
			paintTextUI(p, Rect2{X: k.X, Y: k.Y, W: k.W, H: k.H}, k.Variant, k.Label, k.Highlight, k.Align, k.FontSize, k.Fill, k.Color, pal, alpha, hideText)
		case *StickerElement:
			st := k.Sticker
			if src, ok := ResolveStickerSVG(&st, k.SVG); ok {
				paintEmbeddedSVGUI(p, k.X, k.Y, k.W, k.H, src)
			}
		case *SVGElement:
			paintEmbeddedSVGUI(p, k.X, k.Y, k.W, k.H, k.SVG)
		case *PathElement:
			pts := k.Points
			if isEntering {
				pts = TrimStrokePoints(k.Points, float64(appearEase))
				if len(pts) < 2 {
					return
				}
			}
			paintInkStrokeUI(p, pts, k.Stroke, k.StrokeWidth, k.Mode, pal, alpha)
		}

		if popEntering {
			glowRect := el.BBox(lookup).Expand(float64((1.0 - appearEase) * 5.0))
			ringAlpha := appearEase * (1.0 - appearEase) * 1.4
			if ringAlpha > 0.45 {
				ringAlpha = 0.45
			}
			p.Border(uiRect(glowRect), pal.Selection.Alpha(ringAlpha), 1.8, 12.0)
		}
	}

	if popEntering || hasRot {
		var xf ui.Matrix
		if popEntering {
			s := 0.92 + 0.08*EaseOutSpring(appearProg)
			lift := (1.0 - appearEase) * 8.0
			xf = ui.Scaling(s, s).Then(ui.Translation(0, lift))
		}
		if hasRot {
			rot := ui.Rotation(float32(el.RotationDeg))
			if popEntering {
				xf = xf.Then(rot)
			} else {
				xf = rot
			}
		}
		p.Transform(xf.Around(float32(center.X), float32(center.Y)), drawBody)
		return
	}
	drawBody()
}

func paintContainerUI(p *ui.Painter, id ElementID, rect Rect2, title string, fill WbFill, stroke *string, collapsed bool, pal *WhiteboardPalette, alpha float32, sketchMode bool, zoom float64) {
	tone := pal.Tone(fill)
	boxBg := tone.Fill.Alpha(0.22 * alpha)
	if fill == FillSide || fill == FillDefault || fill == "" {
		boxBg = scaleAlpha(pal.ContainerBg, alpha)
	}
	boxBorder := pal.ContainerBorder
	if stroke != nil {
		if c, ok := ParseHexColor(*stroke); ok {
			boxBorder = c
		}
	}
	boxBorder = scaleAlpha(boxBorder, alpha)
	drawH := rect.H
	if collapsed {
		drawH = 36.0
	}
	drawRect := Rect2{X: rect.X, Y: rect.Y, W: rect.W, H: drawH}
	r := uiRect(drawRect)
	p.Fill(r, boxBg, 12.0)

	if sketchMode {
		if !collapsed && fill != FillSide && fill != FillDefault && fill != "" {
			hKey := fmt.Sprintf("cont-h:%s:%.1f,%.1f,%.1f,%.1f", id, drawRect.X, drawRect.Y, drawRect.W, drawRect.H)
			hp := cachedWBPath(hKey, func() *ui.Path {
				rng := RoughRngFromID(string(id))
				opts := ContainerRoughOptions()
				poly := RoundedRectPolygon(drawRect, 12.0)
				hachure := RoughHachureFill(poly, opts, &rng)
				if len(hachure) == 0 {
					return nil
				}
				out := &ui.Path{}
				out.Cap(ui.RoundCap)
				traceRoughSegmentsPath(out, hachure)
				return out
			})
			if hp != nil {
				p.StrokePath(hp, 1.0, boxBorder.Alpha(0.12*alpha))
			}
		}
		oKey := fmt.Sprintf("cont-o:%s:%t:%.1f,%.1f,%.1f,%.1f", id, collapsed, drawRect.X, drawRect.Y, drawRect.W, drawRect.H)
		op := cachedWBPath(oKey, func() *ui.Path {
			rng := RoughRngFromID(string(id))
			opts := ContainerRoughOptions()
			outline := RoughRoundedRect(drawRect, 12.0, opts, &rng)
			out := &ui.Path{}
			out.Cap(ui.RoundCap).Join(ui.RoundJoin)
			if collapsed {
				out.Dash(0, 5.0, 4.0)
			}
			traceRoughSegmentsPath(out, outline)
			return out
		})
		p.StrokePath(op, 1.3, boxBorder)
	} else {
		if collapsed {
			op := &ui.Path{}
			addRoundRectToPath(op, drawRect, 12.0)
			op.Dash(0, 5.0, 4.0)
			p.StrokePath(op, 1.2, boxBorder)
		} else {
			p.Border(r, boxBorder, 1.2, 12.0)
		}
	}

	if strings.TrimSpace(title) != "" {
		worldFont := 12.5
		if zoom < 0.75 {
			worldFont = clampF64(12.0/math.Max(zoom, 0.15), 12.5, 48.0)
		}
		yOff := math.Min(9.0*(worldFont/12.5), 34.0)
		drawTextAligned(p, title, float32(rect.X+2.0), float32(rect.Y-yOff), float32(worldFont), 500, scaleAlpha(pal.Muted, alpha), TextAlignLeft, "bottom")
	}
}

func paintClaimUI(p *ui.Painter, rect Rect2, label string, agentID, status *string, pal *WhiteboardPalette, alpha float32) {
	accent := scaleAlpha(pal.PresenceCoral, alpha)
	p.Fill(uiRect(rect), accent.Alpha(0.08*alpha), 12.0)
	borderPath := &ui.Path{}
	addRoundRectToPath(borderPath, rect, 12.0)
	borderPath.Dash(0, 6.0, 4.0)
	p.StrokePath(borderPath, 1.6, accent)

	badgeText := label
	if agentID != nil && status != nil {
		badgeText = *agentID + " · " + *status + " · " + label
	} else if agentID != nil {
		badgeText = *agentID + " · " + label
	}
	bw := math.Min(MeasureTextSpan(badgeText, 11.0, true)+18.0, math.Max(rect.W, 80.0))
	chip := ui.Rect{X: float32(rect.X + 10.0), Y: float32(rect.Y - 11.0), W: float32(bw), H: 22.0}
	p.Fill(chip, accent, 11.0)
	drawTextAligned(p, badgeText, float32(rect.X+19.0), float32(rect.Y), 10.5, 600, scaleAlpha(pal.PillInk, alpha), TextAlignLeft, "middle")
}

func paintShapeUI(
	p *ui.Painter,
	id ElementID,
	rect Rect2,
	shape ShapeKind,
	title, body string,
	fill WbFill,
	stroke *string,
	strokeStyle StrokeStyle,
	cornerRadius *float32,
	sticker, stickerSVGCustom, badge *string,
	align TextAlign,
	pal *WhiteboardPalette,
	alpha float32,
	hideText, fastShadows, sketchMode bool,
) {
	tone := pal.ShapeTone(shape, fill)
	border := tone.Border
	if stroke != nil {
		if c, ok := ParseHexColor(*stroke); ok {
			border = c
		}
	}
	toneFill := scaleAlpha(tone.Fill, alpha)
	borderCol := scaleAlpha(border, alpha)
	toneInk := scaleAlpha(tone.Ink, alpha)

	var r float32
	if cornerRadius != nil {
		r = *cornerRadius
	} else {
		switch shape {
		case ShapeRect:
			r = 2.0
		case ShapePill:
			r = float32(math.Min(rect.H, rect.W) * 0.5)
		default:
			r = 10.0
		}
	}

	isBoxShape := shape == ShapeCard || shape == ShapeSticky || shape == ShapeRect || shape == ShapeRounded || shape == ShapePill
	useShadow := shape == ShapeCard || shape == ShapeSticky
	if isBoxShape {
		ur := uiRect(rect)
		if useShadow {
			drawRoundRectShadowed(p, ur, r, toneFill, pal, fastShadows, 12.0, 3.0)
		} else {
			p.Fill(ur, toneFill, r)
		}
	} else {
		if useShadow && fastShadows {
			sr := Rect2{X: rect.X, Y: rect.Y + 3.0, W: rect.W, H: rect.H}
			p.FillPath(buildShapePath(sr, shape, r), fastShadowColor(pal))
		}
		p.FillPath(buildShapePath(rect, shape, r), toneFill)
	}

	if sketchMode {
		paintShapeSketchUI(p, id, rect, shape, r, fill, borderCol, strokeStyle, alpha)
	} else {
		if isBoxShape && strokeStyle == StrokeSolid {
			p.Border(uiRect(rect), borderCol, 1.2, r)
		} else {
			sp := buildShapePath(rect, shape, r)
			applyStrokeDash(sp, strokeStyle, 6.0, 4.0, 2.0)
			p.StrokePath(sp, 1.2, borderCol)
		}
		if shape == ShapeCylinder {
			rx := float32(rect.W * 0.5)
			ry := float32(clampF64(rect.H*0.16, 8.0, 18.0))
			topPath := &ui.Path{}
			addEllipseToPath(topPath, float32(rect.Center().X), float32(rect.Y)+ry, rx, ry)
			p.StrokePath(topPath, 1.25, borderCol)
		}
	}

	stickerSrc, hasSticker := ResolveStickerSVG(sticker, stickerSVGCustom)
	if hasSticker {
		const sw, sh = 58.0, 58.0
		paintEmbeddedSVGUI(p, rect.X+(rect.W-sw)*0.5, rect.Y-24.0, sw, sh, stickerSrc)
	}

	if badge != nil && strings.TrimSpace(*badge) != "" {
		b := *badge
		badgeBg, badgeInk := pal.BadgeColors(fill)
		bw := math.Max(MeasureTextSpan(b, 9.5, true)+12.0, 28.0)
		bb := ui.Rect{X: float32(rect.Right() - bw - 8.0), Y: float32(rect.Y + 8.0), W: float32(bw), H: 18.0}
		p.Fill(bb, scaleAlpha(badgeBg, alpha), 9.0)
		drawTextAligned(p, b, float32(rect.Right()-bw*0.5-8.0), float32(rect.Y+17.0), 9.5, 600, scaleAlpha(badgeInk, alpha), TextAlignCenter, "middle")
	}

	if !hideText && (strings.TrimSpace(title) != "" || strings.TrimSpace(body) != "") {
		layout := LayoutCard(rect, title, body, hasSticker)
		textX := float32(rect.Center().X)
		switch align {
		case TextAlignLeft:
			textX = float32(rect.X + 12.0)
		case TextAlignRight:
			textX = float32(rect.Right() - 12.0)
		}
		compact := rect.H <= 44.0
		fs, fw := float32(13.0), 600
		if compact {
			fs, fw = 12.5, 400
		} else if strings.TrimSpace(body) == "" {
			fs, fw = 13.0, 500
		}
		for i, line := range layout.TitleLines {
			y := float32(layout.TitleY + float64(i)*layout.LineHeightTitle)
			drawTextAligned(p, line, textX, y, fs, fw, toneInk, align, "top")
		}
		bodyCol := scaleAlpha(toneInk, 0.84)
		for i, line := range layout.BodyLines {
			y := float32(layout.BodyY + float64(i)*layout.LineHeightBody)
			drawTextAligned(p, line, textX, y, 11.5, 400, bodyCol, align, "top")
		}
	}
}

func paintShapeSketchUI(p *ui.Painter, id ElementID, rect Rect2, shape ShapeKind, r float32, fill WbFill, border style.Color, strokeStyle StrokeStyle, alpha float32) {
	rng := RoughRngFromID(string(id))
	isLightCard := shape == ShapeSticky || shape == ShapeCard
	opts := DefaultRoughOptions()
	if isLightCard {
		opts = LightRoughOptions()
	}

	hachurePoly := shapeHachurePolygon(rect, shape, float64(r))
	hachureLines := RoughHachureFill(hachurePoly, opts, &rng)
	if len(hachureLines) > 0 {
		ha := float32(0.17)
		if isLightCard || fill == FillDefault || fill == FillSide || fill == "" {
			ha = 0.09
		}
		hp := &ui.Path{}
		hp.Cap(ui.RoundCap)
		traceRoughSegmentsPath(hp, hachureLines)
		p.StrokePath(hp, 1.0, scaleAlpha(border, ha*alpha))
	}

	lw := float32(1.35)
	if isLightCard {
		lw = 1.25
	}
	op := &ui.Path{}
	op.Cap(ui.RoundCap).Join(ui.RoundJoin)
	applyStrokeDash(op, strokeStyle, 6.0, 4.0, 2.0)

	switch shape {
	case ShapeRect:
		if r <= 2.5 {
			traceRoughSegmentsPath(op, RoughRect(rect, opts, &rng))
		} else {
			traceRoughSegmentsPath(op, RoughRoundedRect(rect, float64(r), opts, &rng))
		}
	case ShapeDiamond:
		traceRoughSegmentsPath(op, RoughDiamond(rect, opts, &rng))
	case ShapeTriangle:
		traceRoughSegmentsPath(op, RoughTriangle(rect, opts, &rng))
	case ShapeEllipse:
		c := rect.Center()
		traceRoughChainsPath(op, RoughEllipse(c.X, c.Y, rect.W*0.5, rect.H*0.5, opts, &rng))
	case ShapeCylinder:
		rx := rect.W * 0.5
		ry := clampF64(rect.H*0.16, 8.0, 18.0)
		cx := rect.Center().X
		topCY := rect.Y + ry
		botCY := rect.Bottom() - ry
		traceRoughChainsPath(op, RoughEllipse(cx, topCY, rx, ry, opts, &rng))
		traceRoughChainsPath(op, RoughEllipse(cx, botCY, rx, ry, opts, &rng))
		traceRoughSegmentsPath(op, DoubleLine(Point2{X: rect.X, Y: topCY}, Point2{X: rect.X, Y: botCY}, opts, &rng))
		traceRoughSegmentsPath(op, DoubleLine(Point2{X: rect.Right(), Y: topCY}, Point2{X: rect.Right(), Y: botCY}, opts, &rng))
	default:
		traceRoughSegmentsPath(op, RoughRoundedRect(rect, float64(r), opts, &rng))
	}
	p.StrokePath(op, lw, border)
}

func shapeHachurePolygon(rect Rect2, shape ShapeKind, r float64) []Point2 {
	inset := rect.Expand(-3.0)
	if inset.W <= 4.0 || inset.H <= 4.0 {
		return nil
	}
	switch shape {
	case ShapeEllipse:
		c := inset.Center()
		return EllipsePolygon(c.X, c.Y, inset.W*0.5, inset.H*0.5, 24)
	case ShapeDiamond:
		c := inset.Center()
		return []Point2{
			{X: c.X, Y: inset.Y},
			{X: inset.Right(), Y: c.Y},
			{X: c.X, Y: inset.Bottom()},
			{X: inset.X, Y: c.Y},
		}
	case ShapeTriangle:
		c := inset.Center()
		return []Point2{
			{X: c.X, Y: inset.Y},
			{X: inset.Right(), Y: inset.Bottom()},
			{X: inset.X, Y: inset.Bottom()},
		}
	default:
		return RoundedRectPolygon(inset, math.Max(r-2.0, 0.0))
	}
}

func paintArrowUI(
	p *ui.Painter,
	id ElementID,
	geom *ArrowGeometry,
	style StrokeStyle,
	startHead, endHead ArrowHead,
	color style.Color,
	width float32,
	label *string,
	pal *WhiteboardPalette,
	revealT float32,
	sketchMode bool,
) {
	rt := clampF32(revealT, 0, 1)
	if rt <= 0.001 {
		return
	}
	headScale := clampF64(float64(width)/1.75, 0.85, 1.45)
	startAlpha := float32(1.0)
	endAlpha := float32(1.0)
	if rt < 0.999 {
		startAlpha = clampF32(rt/0.2, 0, 1)
		endAlpha = clampF32((rt-0.82)/0.18, 0, 1)
	}
	lw := width
	if lw < 1.2 {
		lw = 1.2
	}

	if sketchMode {
		rng := RoughRngFromID(string(id))
		opts := DefaultRoughOptions()
		rough := RoughArrow(geom, startHead, endHead, headScale, rt, opts, &rng)
		if len(rough.ShaftPasses) > 0 {
			sp := &ui.Path{}
			sp.Cap(ui.RoundCap).Join(ui.RoundJoin)
			applyStrokeDash(sp, style, 7.0, 5.0, 2.0)
			traceRoughChainsPath(sp, rough.ShaftPasses)
			p.StrokePath(sp, lw, color)
		}
		headW := width * 0.95
		if headW < 1.3 {
			headW = 1.3
		}
		if startAlpha > 0.01 && (len(rough.StartHeadStrokes) > 0 || len(rough.StartHeadLoops) > 0) {
			hp := &ui.Path{}
			hp.Cap(ui.RoundCap).Join(ui.RoundJoin)
			traceRoughSegmentsPath(hp, rough.StartHeadStrokes)
			traceRoughChainsPath(hp, rough.StartHeadLoops)
			p.StrokePath(hp, headW, scaleAlpha(color, startAlpha))
		}
		if endAlpha > 0.01 && (len(rough.EndHeadStrokes) > 0 || len(rough.EndHeadLoops) > 0) {
			hp := &ui.Path{}
			hp.Cap(ui.RoundCap).Join(ui.RoundJoin)
			traceRoughSegmentsPath(hp, rough.EndHeadStrokes)
			traceRoughChainsPath(hp, rough.EndHeadLoops)
			p.StrokePath(hp, headW, scaleAlpha(color, endAlpha))
		}
	} else {
		shape := geom.Shape
		if rt < 0.999 {
			shape = TrimRouteShape(geom.Shape, float64(rt))
		}
		sp := buildRoutePath(shape)
		sp.Cap(ui.RoundCap).Join(ui.RoundJoin)
		applyStrokeDash(sp, style, 7.0, 5.0, 2.0)
		p.StrokePath(sp, lw, color)

		if startAlpha > 0.01 {
			if head, ok := ArrowheadGeometry(geom.Start, geom.StartDir.Neg(), startHead, headScale); ok {
				paintHeadShapeUI(p, head, scaleAlpha(color, startAlpha))
			}
		}
		if endAlpha > 0.01 {
			if head, ok := ArrowheadGeometry(geom.End, geom.EndDir, endHead, headScale); ok {
				paintHeadShapeUI(p, head, scaleAlpha(color, endAlpha))
			}
		}
	}

	labelAlpha := float32(1.0)
	if rt < 0.999 {
		labelAlpha = clampF32((rt-0.5)/0.35, 0, 1)
	}
	if labelAlpha > 0.01 && label != nil && strings.TrimSpace(*label) != "" {
		text := *label
		labelW := MeasureTextSpan(text, 11.5, true) + 16.0
		lbRect := Rect2{X: geom.LabelPos.X - labelW*0.5, Y: geom.LabelPos.Y - 11.0, W: labelW, H: 22.0}
		p.Fill(uiRect(lbRect), scaleAlpha(pal.ArrowLabelBg, labelAlpha), 6.0)
		if sketchMode {
			rng := RoughRngFromID(string(id) + ":label")
			outline := RoughRoundedRect(lbRect, 6.0, LightRoughOptions(), &rng)
			op := &ui.Path{}
			op.Cap(ui.RoundCap)
			traceRoughSegmentsPath(op, outline)
			p.StrokePath(op, 1.0, scaleAlpha(pal.Line, labelAlpha))
		} else {
			p.Border(uiRect(lbRect), scaleAlpha(pal.Line, labelAlpha), 1.0, 6.0)
		}
		drawTextAligned(p, text, float32(geom.LabelPos.X), float32(geom.LabelPos.Y), 11.0, 600, scaleAlpha(pal.Ink, labelAlpha), TextAlignCenter, "middle")
	}
}

func buildRoutePath(shape RouteShape) *ui.Path {
	path := &ui.Path{}
	if !shape.IsCubic {
		if len(shape.Polyline) > 0 {
			path.MoveTo(float32(shape.Polyline[0].X), float32(shape.Polyline[0].Y))
			for _, pt := range shape.Polyline[1:] {
				path.LineTo(float32(pt.X), float32(pt.Y))
			}
		}
		return path
	}
	if len(shape.Cubics) > 0 {
		path.MoveTo(float32(shape.Cubics[0].P0.X), float32(shape.Cubics[0].P0.Y))
		for _, seg := range shape.Cubics {
			path.CubeTo(
				float32(seg.C1.X), float32(seg.C1.Y),
				float32(seg.C2.X), float32(seg.C2.Y),
				float32(seg.P3.X), float32(seg.P3.Y),
			)
		}
	}
	return path
}

func paintHeadShapeUI(p *ui.Painter, shape HeadShape, color style.Color) {
	path := &ui.Path{}
	switch shape.Kind {
	case HeadTriangle:
		a, b, c := shape.Triangle[0], shape.Triangle[1], shape.Triangle[2]
		path.MoveTo(float32(a.X), float32(a.Y)).LineTo(float32(b.X), float32(b.Y)).LineTo(float32(c.X), float32(c.Y)).Close()
	case HeadDiamond:
		a, b, c, d := shape.Diamond[0], shape.Diamond[1], shape.Diamond[2], shape.Diamond[3]
		path.MoveTo(float32(a.X), float32(a.Y)).LineTo(float32(b.X), float32(b.Y)).LineTo(float32(c.X), float32(c.Y)).LineTo(float32(d.X), float32(d.Y)).Close()
	case HeadCircle:
		path.Circle(float32(shape.Center.X), float32(shape.Center.Y), float32(shape.Radius))
	}
	p.FillPath(path, color)
}

func paintTimelineUI(p *ui.Painter, rect Rect2, points []Point2, milestones []TimelineMilestone, pal *WhiteboardPalette, alpha float32, hideText bool, hideMilestone *int, fastShadows bool) {
	ribbonPts := points
	if len(ribbonPts) < 2 {
		ribbonPts = []Point2{
			{X: rect.X, Y: rect.Center().Y + 10.0},
			{X: rect.Center().X, Y: rect.Center().Y - 4.0},
			{X: rect.Right(), Y: rect.Center().Y - 16.0},
		}
	}
	segs := CatmullRomCubics(ribbonPts, 0.55)
	ribbonPath := buildRoutePath(RouteShape{IsCubic: true, Cubics: segs})
	ribbonPath.Cap(ui.RoundCap).Join(ui.RoundJoin)

	p.StrokePath(ribbonPath, 16.0, scaleAlpha(pal.TimelineHalo, alpha))
	grad := ui.LinearGradient{
		Angle: 90,
		Stops: []ui.GradientStop{
			{Color: scaleAlpha(pal.TimelineStart, alpha), At: 0.0},
			{Color: scaleAlpha(pal.TimelineMid, alpha), At: 0.55},
			{Color: scaleAlpha(pal.TimelineEnd, alpha), At: 1.0},
		},
	}
	p.StrokePathGradient(ribbonPath, 11.5, grad)

	total := max(len(milestones), 1)
	for idx, m := range milestones {
		hideThis := hideText
		if hideMilestone != nil {
			hideThis = *hideMilestone == idx
		}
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
			cp := &ui.Path{}
			cp.Circle(float32(pt.X), float32(pt.Y), 10.5)
			p.FillPath(cp, scaleAlpha(pal.MinorNodeBg, alpha))
			p.StrokePath(cp, 1.6, scaleAlpha(pal.MinorNodeBorder, alpha))
			if !hideThis && m.Label != "" {
				drawTextAligned(p, m.Label, float32(pt.X), float32(pt.Y), 10.5, 600, scaleAlpha(pal.Muted, alpha), TextAlignCenter, "middle")
			}
		} else {
			pw := math.Max(MeasureTextSpan(m.Label, 12.0, true)+22.0, 52.0)
			const ph = 26.0
			pill := ui.Rect{X: float32(pt.X - pw*0.5), Y: float32(pt.Y - ph*0.5), W: float32(pw), H: ph}
			fillCol := pal.PillBg
			if m.Tone != nil {
				if c, ok := ParseHexColor(*m.Tone); ok {
					fillCol = c
				}
			}
			drawRoundRectShadowed(p, pill, 13.0, scaleAlpha(fillCol, alpha), pal, fastShadows, 6.0, 2.0)
			if !hideThis && m.Label != "" {
				drawTextAligned(p, m.Label, float32(pt.X), float32(pt.Y), 12.0, 600, scaleAlpha(pal.PillInk, alpha), TextAlignCenter, "middle")
			}
		}
		if !hideThis && m.Caption != nil && strings.TrimSpace(*m.Caption) != "" {
			drawTextAligned(p, *m.Caption, float32(pt.X), float32(pt.Y+18.0), 12.0, 600, scaleAlpha(pal.Ink, alpha), TextAlignCenter, "top")
		}
	}
}

func paintTextUI(p *ui.Painter, rect Rect2, variant TextVariant, label string, highlight *string, align TextAlign, fontSize *float32, fill *WbFill, color *string, pal *WhiteboardPalette, alpha float32, hideText bool) {
	if fill != nil {
		tone := pal.Tone(*fill)
		ur := uiRect(rect)
		p.Fill(ur, scaleAlpha(tone.Fill, alpha), 8.0)
		p.Border(ur, scaleAlpha(tone.Border, alpha), 1.0, 8.0)
	}
	ink := pal.Ink
	if variant == TextSubtitle {
		ink = pal.Muted
	}
	if color != nil {
		if c, ok := ParseHexColor(*color); ok {
			ink = c
		}
	}
	ink = scaleAlpha(ink, alpha)

	switch variant {
	case TextTitle:
		if hideText {
			return
		}
		fs := f32Or(fontSize, 30.0)
		x := float32(rect.X)
		switch align {
		case TextAlignCenter:
			x = float32(rect.Center().X)
		case TextAlignRight:
			x = float32(rect.Right())
		}
		drawTextAligned(p, label, x, float32(rect.Y+4.0), fs, 600, ink, align, "top")
	case TextSubtitle:
		if hideText {
			return
		}
		fs := f32Or(fontSize, 13.5)
		if highlight != nil {
			if span, ok := LocateHighlightSpan(label, *highlight, float64(fs), rect.W, align); ok {
				pillX := float32(rect.X + span.BoxOffsetX)
				p.Fill(ui.Rect{X: pillX, Y: float32(rect.Y), W: float32(span.BoxWidth), H: 21.0}, scaleAlpha(pal.HighlightBg, alpha), 4.0)
				beforeX := float32(rect.X)
				if align != TextAlignLeft {
					beforeX = float32(rect.X + span.BoxOffsetX + 5.0 - MeasureTextSpan(span.Before, float64(fs), false))
				}
				ty := float32(rect.Y + 3.0)
				if span.Before != "" {
					drawTextAligned(p, span.Before, beforeX, ty, fs, 400, ink, TextAlignLeft, "top")
				}
				drawTextAligned(p, span.Highlighted, pillX+5.0, ty, fs, 500, scaleAlpha(pal.HighlightInk, alpha), TextAlignLeft, "top")
				if span.After != "" {
					drawTextAligned(p, span.After, pillX+float32(span.BoxWidth)-5.0, ty, fs, 400, ink, TextAlignLeft, "top")
				}
				return
			}
		}
		drawTextAligned(p, label, float32(rect.X), float32(rect.Y+3.0), fs, 400, ink, TextAlignLeft, "top")
	case TextCallout:
		ix := float32(rect.X + 12.0)
		iy := float32(rect.Y + 15.0)
		tri := &ui.Path{}
		tri.MoveTo(ix, iy-9.0).LineTo(ix+9.0, iy+7.0).LineTo(ix-9.0, iy+7.0).Close()
		p.FillPath(tri, scaleAlpha(rgbHex(0xffe380), alpha))
		p.StrokePath(tri, 1.5, scaleAlpha(pal.Ink, alpha))
		drawTextAligned(p, "!", ix, iy+1.5, 10.0, 700, scaleAlpha(rgbHex(0x1c1917), alpha), TextAlignCenter, "middle")
		if !hideText {
			lines := WrapText(label, math.Max(rect.W-34.0, 60.0), 12.0, false, 3)
			for i, line := range lines {
				drawTextAligned(p, line, float32(rect.X+28.0), float32(rect.Y+6.0+float64(i)*16.0), 12.0, 500, scaleAlpha(pal.Ink, alpha), TextAlignLeft, "top")
			}
		}
	default:
		if hideText {
			return
		}
		fs := f32Or(fontSize, 13.0)
		lines := WrapText(label, math.Max(rect.W-16.0, 48.0), float64(fs), false, 6)
		tx := float32(rect.X + 8.0)
		switch align {
		case TextAlignCenter:
			tx = float32(rect.Center().X)
		case TextAlignRight:
			tx = float32(rect.Right() - 8.0)
		}
		for i, line := range lines {
			drawTextAligned(p, line, tx, float32(rect.Y+6.0+float64(i)*(float64(fs)+5.0)), fs, 400, ink, align, "top")
		}
	}
}

func paintTableUI(p *ui.Painter, rect Rect2, headers []string, rows [][]string, fill WbFill, pal *WhiteboardPalette, alpha float32, fastShadows bool) {
	tone := pal.Tone(fill)
	layout := LayoutTable(rect, headers, rows)
	ur := uiRect(rect)
	drawRoundRectShadowed(p, ur, 8.0, scaleAlpha(tone.Fill, alpha), pal, fastShadows, 8.0, 2.0)

	if layout.HeaderHeight > 0 {
		hb := ui.Rect{X: float32(rect.X), Y: float32(rect.Y), W: float32(rect.W), H: float32(layout.HeaderHeight)}
		p.Fill(hb, scaleAlpha(pal.TableHeaderBg, alpha), 8.0)
	}
	p.Border(ur, scaleAlpha(tone.Border, alpha), 1.2, 8.0)

	lineCol := scaleAlpha(pal.Line, alpha)
	for c := 1; c < layout.ColCount; c++ {
		cx := float32(rect.X + float64(c)*layout.ColWidth)
		p.Line(cx, float32(rect.Y), cx, float32(rect.Bottom()), 1.0, lineCol)
	}
	if layout.HeaderHeight > 0 {
		hy := float32(rect.Y + layout.HeaderHeight)
		p.Line(float32(rect.X), hy, float32(rect.Right()), hy, 1.1, scaleAlpha(tone.Border, alpha))
	}
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		ry := float32(rect.Y + layout.HeaderHeight + float64(rIdx)*layout.RowHeight)
		if ry < float32(rect.Bottom()) {
			p.Line(float32(rect.X), ry, float32(rect.Right()), ry, 1.0, lineCol)
		}
	}

	if layout.HeaderHeight > 0 {
		for c := 0; c < len(headers) && c < layout.ColCount; c++ {
			drawTextAligned(p, headers[c], float32(rect.X+float64(c)*layout.ColWidth+10.0), float32(rect.Y+layout.HeaderHeight*0.5), 12.0, 600, scaleAlpha(pal.Ink, alpha), TextAlignLeft, "middle")
		}
	}
	for rIdx, row := range rows {
		cy := rect.Y + layout.HeaderHeight + (float64(rIdx)+0.5)*layout.RowHeight
		if cy > rect.Bottom()-4.0 {
			break
		}
		for c := 0; c < len(row) && c < layout.ColCount; c++ {
			drawTextAligned(p, row[c], float32(rect.X+float64(c)*layout.ColWidth+10.0), float32(cy), 11.5, 400, scaleAlpha(pal.Muted, alpha), TextAlignLeft, "middle")
		}
	}
}

func paintImageCardUI(p *ui.Painter, rect Rect2, alt *string, uri string, pal *WhiteboardPalette, alpha float32) {
	ur := uiRect(rect)
	p.Fill(ur, scaleAlpha(pal.ToneSide.Fill, alpha), 10.0)
	p.Border(ur, scaleAlpha(pal.ToneSide.Border, alpha), 1.25, 10.0)

	cx := float32(rect.Center().X)
	cy := float32(rect.Center().Y - 6.0)
	mtn := &ui.Path{}
	mtn.MoveTo(cx-22, cy+14).LineTo(cx-7, cy-6).LineTo(cx+6, cy+8).LineTo(cx+14, cy-1).LineTo(cx+24, cy+14).Close()
	p.FillPath(mtn, scaleAlpha(pal.Faint, alpha))

	caption := uri
	if alt != nil && *alt != "" {
		caption = *alt
	}
	if caption != "" {
		drawTextAligned(p, caption, float32(rect.Center().X), float32(rect.Bottom()-8.0), 11.0, 500, scaleAlpha(pal.Muted, alpha), TextAlignCenter, "bottom")
	}
}

func paintHTMLCardUI(p *ui.Painter, rect Rect2, title *string, pal *WhiteboardPalette, alpha float32) {
	ur := uiRect(rect)
	p.Fill(ur, scaleAlpha(pal.ToneDefault.Fill, alpha), 10.0)
	p.Border(ur, scaleAlpha(pal.ToneDefault.Border, alpha), 1.25, 10.0)
	bar := ui.Rect{X: float32(rect.X), Y: float32(rect.Y), W: float32(rect.W), H: 26.0}
	p.Fill(bar, scaleAlpha(pal.ContainerHeaderBg, alpha), 10.0)
	t := "Embed"
	if title != nil {
		t = *title
	}
	drawTextAligned(p, t, float32(rect.X+10.0), float32(rect.Y+13.0), 11.0, 600, scaleAlpha(pal.Ink, alpha), TextAlignLeft, "middle")
}

func paintEmbeddedSVGUI(p *ui.Painter, x, y, w, h float64, svgSrc string) {
	svg := CachedSVGDrawing(svgSrc)
	if svg == nil {
		return
	}
	p.Image(svg, ui.Rect{X: float32(x), Y: float32(y), W: float32(w), H: float32(h)}, ui.Contain)
}

func paintInkStrokeUI(p *ui.Painter, points []StrokePoint, stroke string, strokeWidth float32, mode InkMode, pal *WhiteboardPalette, alpha float32) {
	if len(points) == 0 {
		return
	}
	first, last := points[0], points[len(points)-1]
	key := fmt.Sprintf("ink:%d:%s:%.2f:%.1f,%.1f->%.1f,%.1f", len(points), mode, strokeWidth, first.X, first.Y, last.X, last.Y)
	path := cachedWBPath(key, func() *ui.Path {
		contour := BuildInkOutline(points, strokeWidth, mode)
		if len(contour) == 0 {
			return nil
		}
		out := &ui.Path{}
		out.MoveTo(float32(contour[0].X), float32(contour[0].Y))
		for _, pt := range contour[1:] {
			out.LineTo(float32(pt.X), float32(pt.Y))
		}
		out.Close()
		return out
	})
	if path == nil {
		return
	}
	col := pal.Ink
	if c, ok := ParseHexColor(stroke); ok {
		col = c
	}
	modeAlpha := float32(0.95)
	if mode == InkHighlighter {
		modeAlpha = 0.34
	}
	p.FillPath(path, scaleAlpha(col, modeAlpha*alpha))
}
