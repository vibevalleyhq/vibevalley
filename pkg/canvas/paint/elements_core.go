package paint

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"vibevalley.dev/vibevalley/pkg/canvas"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type arrowLabelCacheKey struct {
	doc   *canvas.BoardDoc
	seq   int64
	ver   int64
	count int
}

var (
	arrowLabelCacheMu      sync.Mutex
	arrowLabelCacheKeyLast arrowLabelCacheKey
	arrowLabelCacheVal     map[canvas.ElementID]canvas.Point2

	wbPathCacheMu sync.RWMutex
	wbPathCache   = make(map[string]*ui.Path, 128)
)

func cachedArrowLabelPositions(doc *canvas.BoardDoc, lookup map[canvas.ElementID]canvas.Rect2) map[canvas.ElementID]canvas.Point2 {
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

	computed := canvas.ResolveArrowLabelPositions(doc, lookup)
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

func uiRect(r canvas.Rect2) ui.Rect {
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

func drawTextAligned(p *ui.Painter, text string, x, y, size float32, weight int, color style.Color, align canvas.TextAlign, baseline string) {
	if text == "" {
		return
	}
	st := style.Of(
		style.Font(canvas.DiagramFontSans),
		style.FontSize(size),
		style.FontWeight(weight),
	)
	layout := p.ShapeText(text, st, 0)
	tw, th := float32(0), float32(0)
	if layout != nil {
		tw, th = layout.Width, layout.Height
	}
	if tw <= 0 {
		tw = float32(canvas.MeasureTextSpan(text, float64(size), weight >= 600))
	}
	if th <= 0 {
		th = size * 1.25
	}
	dx := float32(0)
	switch align {
	case canvas.TextAlignCenter:
		dx = -tw * 0.5
	case canvas.TextAlignRight:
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

func addRoundRectToPath(path *ui.Path, rect canvas.Rect2, radius float32) {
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

func buildShapePath(rect canvas.Rect2, shape canvas.ShapeKind, r float32) *ui.Path {
	path := &ui.Path{}
	switch shape {
	case canvas.ShapeEllipse:
		c := rect.Center()
		addEllipseToPath(path, float32(c.X), float32(c.Y), float32(rect.W*0.5), float32(rect.H*0.5))
	case canvas.ShapeDiamond:
		c := rect.Center()
		path.MoveTo(float32(c.X), float32(rect.Y)).
			LineTo(float32(rect.Right()), float32(c.Y)).
			LineTo(float32(c.X), float32(rect.Bottom())).
			LineTo(float32(rect.X), float32(c.Y)).
			Close()
	case canvas.ShapeTriangle:
		c := rect.Center()
		path.MoveTo(float32(c.X), float32(rect.Y)).
			LineTo(float32(rect.Right()), float32(rect.Bottom())).
			LineTo(float32(rect.X), float32(rect.Bottom())).
			Close()
	case canvas.ShapeCylinder:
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

func applyStrokeDash(path *ui.Path, style canvas.StrokeStyle, dash, gap, dot float32) {
	switch style {
	case canvas.StrokeDashed:
		path.Dash(0, dash, gap)
	case canvas.StrokeDotted:
		path.Dash(0, dot, gap)
	}
}

// PaintBoardIntoPainter paints all board elements in canonical 7-pass order into p (already in world space).
func PaintBoardIntoPainter(
	p *ui.Painter,
	doc *canvas.BoardDoc,
	lookup map[canvas.ElementID]canvas.Rect2,
	pal *WhiteboardPalette,
	visibleIndices map[int]struct{},
	editingID *canvas.ElementID,
	animHiddenIDs map[canvas.ElementID]struct{},
) {
	PaintBoardIntoPainterAnimated(p, doc, lookup, pal, visibleIndices, editingID, nil, animHiddenIDs, false, nil, false, 1.0)
}

// PaintBoardIntoPainterAnimated paints all 7 layers with entrance animations, sketch mode, and semantic LOD.
func PaintBoardIntoPainterAnimated(
	p *ui.Painter,
	doc *canvas.BoardDoc,
	lookup map[canvas.ElementID]canvas.Rect2,
	pal *WhiteboardPalette,
	visibleIndices map[int]struct{},
	editingID *canvas.ElementID,
	editingMilestone *int,
	animHiddenIDs map[canvas.ElementID]struct{},
	fastShadows bool,
	elementAppear map[canvas.ElementID]canvas.ElementAppearState,
	sketchMode bool,
	zoom float64,
) {
	collapsedContainers := make(map[canvas.ElementID]struct{})
	for i := range doc.Elements {
		if cont, ok := doc.Elements[i].Kind.(*canvas.ContainerElement); ok && cont.Collapsed {
			collapsedContainers[doc.Elements[i].ID] = struct{}{}
		}
	}
	hiddenByCollapse := make(map[canvas.ElementID]struct{})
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

	shouldDraw := func(idx int, el *canvas.ElementRecord) bool {
		if _, hid := animHiddenIDs[el.ID]; hid {
			return false
		}
		if _, hid := hiddenByCollapse[el.ID]; hid {
			return false
		}
		if len(hiddenByCollapse) > 0 {
			if arr, ok := el.Kind.(*canvas.ArrowElement); ok {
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

	appearOf := func(id canvas.ElementID) float32 {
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
			if canvas.MatchesRenderPass(el.Kind, pass) {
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
			var labelPos *canvas.Point2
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
	el *canvas.ElementRecord,
	lookup map[canvas.ElementID]canvas.Rect2,
	pal *WhiteboardPalette,
	hideText bool,
	hideMilestone *int,
	fastShadows bool,
	appearProg float32,
	arrowLabelPos *canvas.Point2,
	sketchMode bool,
	zoom float64,
) {
	isEntering := appearProg < 0.999
	if isEntering && appearProg <= 0.001 {
		return
	}
	_, isArr := el.Kind.(*canvas.ArrowElement)
	_, isPath := el.Kind.(*canvas.PathElement)
	isStroke := isArr || isPath
	hasRot := math.Abs(el.RotationDeg) > 1e-4 && !isArr
	appearEase := float32(1.0)
	if isEntering {
		appearEase = canvas.EaseOutCubic(appearProg)
	}
	popEntering := isEntering && !isStroke
	alpha := clampF32(el.Opacity, 0, 1)
	if popEntering {
		alpha = clampF32(alpha*appearEase, 0, 1)
	}
	center := el.BBox(lookup).Center()

	drawBody := func() {
		switch k := el.Kind.(type) {
		case *canvas.ContainerElement:
			title := k.Title
			if hideText {
				title = ""
			}
			paintContainerUI(p, el.ID, canvas.Rect2{X: k.X, Y: k.Y, W: k.W, H: k.H}, title, k.Fill, k.Stroke, k.Collapsed, pal, alpha, sketchMode, zoom)
		case *canvas.ClaimElement:
			paintClaimUI(p, canvas.Rect2{X: k.X, Y: k.Y, W: k.W, H: k.H}, k.Label, k.AgentID, k.Status, pal, alpha)
		case *canvas.ArrowElement:
			if geom, ok := canvas.RouteArrow(k.From, k.To, k.Bends, k.Curve, lookup); ok {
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
		case *canvas.TimelineElement:
			paintTimelineUI(p, canvas.Rect2{X: k.X, Y: k.Y, W: k.W, H: k.H}, k.Points, k.Milestones, pal, alpha, hideText, hideMilestone, fastShadows)
		case *canvas.ShapeElement:
			body := k.Body
			if zoom < 0.35 {
				body = ""
			}
			paintShapeUI(p, el.ID, canvas.Rect2{X: k.X, Y: k.Y, W: k.W, H: k.H}, k.Shape, k.Title, body, k.Fill, k.Stroke, k.StrokeStyle, k.CornerRadius, k.Sticker, k.StickerSVG, k.Badge, k.Align, pal, alpha, hideText, fastShadows, sketchMode)
		case *canvas.TableElement:
			paintTableUI(p, canvas.Rect2{X: k.X, Y: k.Y, W: k.W, H: k.H}, k.Headers, k.Rows, k.Fill, pal, alpha, fastShadows)
		case *canvas.ImageElement:
			paintImageCardUI(p, canvas.Rect2{X: k.X, Y: k.Y, W: k.W, H: k.H}, k.Alt, k.URI, pal, alpha)
		case *canvas.HTMLEmbedElement:
			paintHTMLCardUI(p, canvas.Rect2{X: k.X, Y: k.Y, W: k.W, H: k.H}, k.Title, pal, alpha)
		case *canvas.TextElement:
			paintTextUI(p, canvas.Rect2{X: k.X, Y: k.Y, W: k.W, H: k.H}, k.Variant, k.Label, k.Highlight, k.Align, k.FontSize, k.Fill, k.Color, pal, alpha, hideText)
		case *canvas.StickerElement:
			st := k.Sticker
			if src, ok := canvas.ResolveStickerSVG(&st, k.SVG); ok {
				paintEmbeddedSVGUI(p, k.X, k.Y, k.W, k.H, src)
			}
		case *canvas.SVGElement:
			paintEmbeddedSVGUI(p, k.X, k.Y, k.W, k.H, k.SVG)
		case *canvas.PathElement:
			pts := k.Points
			if isEntering {
				pts = canvas.TrimStrokePoints(k.Points, float64(appearEase))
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
			s := 0.92 + 0.08*canvas.EaseOutSpring(appearProg)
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

func paintContainerUI(p *ui.Painter, id canvas.ElementID, rect canvas.Rect2, title string, fill canvas.WbFill, stroke *string, collapsed bool, pal *WhiteboardPalette, alpha float32, sketchMode bool, zoom float64) {
	tone := pal.Tone(fill)
	boxBg := tone.Fill.Alpha(0.22 * alpha)
	if fill == canvas.FillSide || fill == canvas.FillDefault || fill == "" {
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
	drawRect := canvas.Rect2{X: rect.X, Y: rect.Y, W: rect.W, H: drawH}
	r := uiRect(drawRect)
	p.Fill(r, boxBg, 12.0)

	if sketchMode {
		if !collapsed && fill != canvas.FillSide && fill != canvas.FillDefault && fill != "" {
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
		drawTextAligned(p, title, float32(rect.X+2.0), float32(rect.Y-yOff), float32(worldFont), 500, scaleAlpha(pal.Muted, alpha), canvas.TextAlignLeft, "bottom")
	}
}

func paintClaimUI(p *ui.Painter, rect canvas.Rect2, label string, agentID, status *string, pal *WhiteboardPalette, alpha float32) {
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
	bw := math.Min(canvas.MeasureTextSpan(badgeText, 11.0, true)+18.0, math.Max(rect.W, 80.0))
	chip := ui.Rect{X: float32(rect.X + 10.0), Y: float32(rect.Y - 11.0), W: float32(bw), H: 22.0}
	p.Fill(chip, accent, 11.0)
	drawTextAligned(p, badgeText, float32(rect.X+19.0), float32(rect.Y), 10.5, 600, scaleAlpha(pal.PillInk, alpha), canvas.TextAlignLeft, "middle")
}

func paintShapeUI(
	p *ui.Painter,
	id canvas.ElementID,
	rect canvas.Rect2,
	shape canvas.ShapeKind,
	title, body string,
	fill canvas.WbFill,
	stroke *string,
	strokeStyle canvas.StrokeStyle,
	cornerRadius *float32,
	sticker, stickerSVGCustom, badge *string,
	align canvas.TextAlign,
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
		case canvas.ShapeRect:
			r = 2.0
		case canvas.ShapePill:
			r = float32(math.Min(rect.H, rect.W) * 0.5)
		default:
			r = 10.0
		}
	}

	isBoxShape := shape == canvas.ShapeCard || shape == canvas.ShapeSticky || shape == canvas.ShapeRect || shape == canvas.ShapeRounded || shape == canvas.ShapePill
	useShadow := shape == canvas.ShapeCard || shape == canvas.ShapeSticky
	if isBoxShape {
		ur := uiRect(rect)
		if useShadow {
			drawRoundRectShadowed(p, ur, r, toneFill, pal, fastShadows, 12.0, 3.0)
		} else {
			p.Fill(ur, toneFill, r)
		}
	} else {
		if useShadow && fastShadows {
			sr := canvas.Rect2{X: rect.X, Y: rect.Y + 3.0, W: rect.W, H: rect.H}
			p.FillPath(buildShapePath(sr, shape, r), fastShadowColor(pal))
		}
		p.FillPath(buildShapePath(rect, shape, r), toneFill)
	}

	if sketchMode {
		paintShapeSketchUI(p, id, rect, shape, r, fill, borderCol, strokeStyle, alpha)
	} else {
		if isBoxShape && strokeStyle == canvas.StrokeSolid {
			p.Border(uiRect(rect), borderCol, 1.2, r)
		} else {
			sp := buildShapePath(rect, shape, r)
			applyStrokeDash(sp, strokeStyle, 6.0, 4.0, 2.0)
			p.StrokePath(sp, 1.2, borderCol)
		}
		if shape == canvas.ShapeCylinder {
			rx := float32(rect.W * 0.5)
			ry := float32(clampF64(rect.H*0.16, 8.0, 18.0))
			topPath := &ui.Path{}
			addEllipseToPath(topPath, float32(rect.Center().X), float32(rect.Y)+ry, rx, ry)
			p.StrokePath(topPath, 1.25, borderCol)
		}
	}

	stickerSrc, hasSticker := canvas.ResolveStickerSVG(sticker, stickerSVGCustom)
	if hasSticker {
		const sw, sh = 58.0, 58.0
		paintEmbeddedSVGUI(p, rect.X+(rect.W-sw)*0.5, rect.Y-24.0, sw, sh, stickerSrc)
	}

	if badge != nil && strings.TrimSpace(*badge) != "" {
		b := *badge
		badgeBg, badgeInk := pal.BadgeColors(fill)
		bw := math.Max(canvas.MeasureTextSpan(b, 9.5, true)+12.0, 28.0)
		bb := ui.Rect{X: float32(rect.Right() - bw - 8.0), Y: float32(rect.Y + 8.0), W: float32(bw), H: 18.0}
		p.Fill(bb, scaleAlpha(badgeBg, alpha), 9.0)
		drawTextAligned(p, b, float32(rect.Right()-bw*0.5-8.0), float32(rect.Y+17.0), 9.5, 600, scaleAlpha(badgeInk, alpha), canvas.TextAlignCenter, "middle")
	}

	if !hideText && (strings.TrimSpace(title) != "" || strings.TrimSpace(body) != "") {
		layout := canvas.LayoutCard(rect, title, body, hasSticker)
		textX := float32(rect.Center().X)
		switch align {
		case canvas.TextAlignLeft:
			textX = float32(rect.X + 12.0)
		case canvas.TextAlignRight:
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
