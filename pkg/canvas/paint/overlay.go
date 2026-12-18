package paint

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
	"vibevalley.dev/vibevalley/pkg/canvas"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	MinimapDefaultWidth  float32 = 164.0
	MinimapDefaultHeight float32 = 108.0
	minimapPadding               = 8.0
	minimapWorldMargin           = 60.0
)

// MinimapTransform maps bidirectionally between world coordinates and minimap pixel space.
type MinimapTransform struct {
	WorldBounds canvas.Rect2
	MinimapW    float64
	MinimapH    float64
	Scale       float64
	OffsetX     float64
	OffsetY     float64
}

// ComputeMinimapTransform computes a fit transform enclosing contentBounds and worldView.
func ComputeMinimapTransform(contentBounds *canvas.Rect2, worldView canvas.Rect2, minimapW, minimapH float32) MinimapTransform {
	mw := math.Max(float64(minimapW), 60.0)
	mh := math.Max(float64(minimapH), 40.0)
	worldBounds := worldView
	if contentBounds != nil {
		worldBounds = contentBounds.Union(worldView)
	}
	worldBounds = worldBounds.Expand(minimapWorldMargin)
	innerW := math.Max(mw-minimapPadding*2.0, 1.0)
	innerH := math.Max(mh-minimapPadding*2.0, 1.0)
	scale := math.Min(innerW/math.Max(worldBounds.W, 1.0), innerH/math.Max(worldBounds.H, 1.0))
	offsetX := minimapPadding + (innerW-worldBounds.W*scale)*0.5 - worldBounds.X*scale
	offsetY := minimapPadding + (innerH-worldBounds.H*scale)*0.5 - worldBounds.Y*scale
	return MinimapTransform{
		WorldBounds: worldBounds,
		MinimapW:    mw,
		MinimapH:    mh,
		Scale:       scale,
		OffsetX:     offsetX,
		OffsetY:     offsetY,
	}
}

// WorldToMinimap projects a world point into minimap space.
func (xf MinimapTransform) WorldToMinimap(world canvas.Point2) canvas.Point2 {
	return canvas.Point2{X: world.X*xf.Scale + xf.OffsetX, Y: world.Y*xf.Scale + xf.OffsetY}
}

// MinimapToWorld projects a minimap pixel back to world space.
func (xf MinimapTransform) MinimapToWorld(mm canvas.Point2) canvas.Point2 {
	return canvas.Point2{X: (mm.X - xf.OffsetX) / xf.Scale, Y: (mm.Y - xf.OffsetY) / xf.Scale}
}

// WorldRectToMinimap projects a world rectangle into minimap space.
func (xf MinimapTransform) WorldRectToMinimap(rect canvas.Rect2) canvas.Rect2 {
	tl := xf.WorldToMinimap(canvas.Point2{X: rect.X, Y: rect.Y})
	return canvas.Rect2{X: tl.X, Y: tl.Y, W: rect.W * xf.Scale, H: rect.H * xf.Scale}
}

// ViewportRectInMinimap computes the clamped viewport indicator rectangle inside the minimap.
func (xf MinimapTransform) ViewportRectInMinimap(worldView canvas.Rect2) canvas.Rect2 {
	raw := xf.WorldRectToMinimap(worldView)
	vx := clampF64(raw.X, 2.0, math.Max(xf.MinimapW-10.0, 2.0))
	vy := clampF64(raw.Y, 2.0, math.Max(xf.MinimapH-10.0, 2.0))
	vw := clampF64(raw.W, 8.0, math.Max(xf.MinimapW-vx-2.0, 8.0))
	vh := clampF64(raw.H, 8.0, math.Max(xf.MinimapH-vy-2.0, 8.0))
	return canvas.Rect2{X: vx, Y: vy, W: vw, H: vh}
}

// PanCameraToMinimapPoint centers camera on minimapPos while preserving zoom.
func (xf MinimapTransform) PanCameraToMinimapPoint(minimapPos canvas.Point2, cam canvas.Camera, viewportW, viewportH float64) canvas.Camera {
	world := xf.MinimapToWorld(minimapPos)
	return canvas.Camera{
		PanX: math.Max(viewportW, 1.0)*0.5 - world.X*cam.Zoom,
		PanY: math.Max(viewportH, 1.0)*0.5 - world.Y*cam.Zoom,
		Zoom: cam.Zoom,
	}
}

// PaintMinimap draws the whiteboard overview minimap into p within dstRect.
func PaintMinimap(p *ui.Painter, dstRect ui.Rect, doc *canvas.BoardDoc, lookup map[canvas.ElementID]canvas.Rect2, cam canvas.Camera, viewportW, viewportH float32, dark bool) {
	pal := PaletteForMode(dark)
	worldView := cam.VisibleWorldRect(math.Max(float64(viewportW), 1.0), math.Max(float64(viewportH), 1.0))
	var cb *canvas.Rect2
	if b, ok := doc.ContentBounds(); ok {
		cb = &b
	}
	xf := ComputeMinimapTransform(cb, worldView, dstRect.W, dstRect.H)
	ox, oy := dstRect.X, dstRect.Y

	p.Fill(ui.Rect{X: ox, Y: oy, W: float32(xf.MinimapW), H: float32(xf.MinimapH)}, pal.Side, 6.0)

	// Pass 1: Containers and claims.
	for i := range doc.Elements {
		el := &doc.Elements[i]
		switch k := el.Kind.(type) {
		case *canvas.ContainerElement:
			mr := xf.WorldRectToMinimap(el.BBox(lookup))
			mb := ui.Rect{X: ox + float32(mr.X), Y: oy + float32(mr.Y), W: float32(math.Max(mr.W, 4.0)), H: float32(math.Max(mr.H, 3.0))}
			p.Fill(mb, pal.Tone(k.Fill).Fill.Alpha(0.35), 2.0)
			p.Border(mb, pal.ContainerBorder, 0.8, 2.0)
		case *canvas.ClaimElement:
			mr := xf.WorldRectToMinimap(el.BBox(lookup))
			mb := ui.Rect{X: ox + float32(mr.X), Y: oy + float32(mr.Y), W: float32(math.Max(mr.W, 4.0)), H: float32(math.Max(mr.H, 3.0))}
			p.Fill(mb, pal.PresenceCoral.Alpha(0.16), 2.0)
			p.Border(mb, pal.PresenceCoral, 0.8, 2.0)
		}
	}

	// Pass 2: All foreground elements.
	for i := range doc.Elements {
		el := &doc.Elements[i]
		if el.IsContainer() {
			continue
		}
		if _, isClaim := el.Kind.(*canvas.ClaimElement); isClaim {
			continue
		}
		if arr, ok := el.Kind.(*canvas.ArrowElement); ok {
			if geom, ok := canvas.RouteArrow(arr.From, arr.To, arr.Bends, arr.Curve, lookup); ok {
				sPt := xf.WorldToMinimap(geom.Start)
				ePt := xf.WorldToMinimap(geom.End)
				p.Line(ox+float32(sPt.X), oy+float32(sPt.Y), ox+float32(ePt.X), oy+float32(ePt.Y), 0.8, pal.Muted.Alpha(0.55))
			}
			continue
		}
		mr := xf.WorldRectToMinimap(el.BBox(lookup))
		mb := ui.Rect{X: ox + float32(mr.X), Y: oy + float32(mr.Y), W: float32(math.Max(mr.W, 3.0)), H: float32(math.Max(mr.H, 2.0))}
		switch k := el.Kind.(type) {
		case *canvas.ShapeElement:
			tone := pal.ShapeTone(k.Shape, k.Fill)
			p.Fill(mb, tone.Fill, 1.5)
			p.Border(mb, tone.Border.Alpha(0.45), 0.6, 1.5)
		case *canvas.ImageElement:
			p.Fill(mb, pal.ToneWater.Fill, 1.5)
			p.Border(mb, pal.ToneWater.Border, 0.7, 1.5)
		case *canvas.TableElement:
			tone := pal.Tone(k.Fill)
			p.Fill(mb, tone.Fill, 1.5)
			p.Border(mb, tone.Border, 0.6, 1.5)
		case *canvas.TimelineElement:
			p.Fill(mb, pal.TimelineStart, 1.5)
		case *canvas.PathElement:
			col := pal.Ink
			if c, ok := ParseHexColor(k.Stroke); ok {
				col = c
			}
			p.Fill(mb, col.Alpha(0.72), 1.0)
		default:
			p.Fill(mb, pal.Muted.Alpha(0.7), 1.2)
		}
	}

	vr := xf.ViewportRectInMinimap(worldView)
	vb := ui.Rect{X: ox + float32(vr.X), Y: oy + float32(vr.Y), W: float32(vr.W), H: float32(vr.H)}
	p.Fill(vb, pal.SelectionSoft, 3.0)
	p.Border(vb, pal.Selection, 1.4, 3.0)
}

func paintOverlayWorldContents(
	p *ui.Painter,
	ctrl *canvas.WhiteboardController,
	pal *WhiteboardPalette,
	zoom float64,
	dismissedNotes map[string]struct{},
	guidance *canvas.CanvasGuidance,
	fastShadows bool,
) {
	zf := float32(math.Max(zoom, 0.1))
	paintGuidanceRings(p, ctrl, pal, guidance, zoom, zf)
	paintPresenceRegions(p, ctrl, pal, zf, fastShadows)
	paintGesturePreviewOverlay(p, ctrl, pal, zf)
	paintAnchorPortDots(p, ctrl, pal, zoom, zf)
	paintSelectionChromeOverlay(p, ctrl, pal, zoom, zf)
	paintActiveSnapGuides(p, ctrl, pal, zf)
	for i := range ctrl.Doc.Presences {
		pr := &ctrl.Doc.Presences[i]
		paintPresenceCursorUI(p, pr, ctrl.DisplayedPose(pr), pal, zf, dismissedNotes, fastShadows)
	}
}

func paintGuidanceRings(p *ui.Painter, ctrl *canvas.WhiteboardController, pal *WhiteboardPalette, guidance *canvas.CanvasGuidance, zoom float64, zf float32) {
	if guidance == nil {
		return
	}
	for _, hid := range guidance.HighlightIDs {
		if r, ok := ctrl.Lookup[hid]; ok {
			ring := r.Expand(4.0 / zoom)
			p.Border(uiRect(ring), pal.Accent, 2.4/zf, 12.0)
		}
	}
}

func paintPresenceRegions(p *ui.Painter, ctrl *canvas.WhiteboardController, pal *WhiteboardPalette, zf float32, fastShadows bool) {
	for i := range ctrl.Doc.Presences {
		pr := &ctrl.Doc.Presences[i]
		pColor := pal.ResolvePresenceColor(pr)
		pose := ctrl.DisplayedPose(pr)
		isFollowed := ctrl.FollowActor != nil && *ctrl.FollowActor == pr.ID
		if pose.Viewport != nil {
			if r, ok := pose.Viewport.Rect(); ok {
				paintPresenceViewportUI(p, r, pr, pColor, zf, isFollowed, pal)
			}
		}
		if r, ok := pose.RegionRect(pr.Kind); ok {
			paintPresenceRegionUI(p, r, pr, pColor, zf, pal, fastShadows)
		}
		for _, selID := range pr.SelectedIDs {
			if r, ok := ctrl.Lookup[selID]; ok {
				sp := &ui.Path{}
				addRoundRectToPath(sp, r, 10.0)
				sp.Dash(0, 4.0/zf, 3.0/zf)
				p.StrokePath(sp, 2.0/zf, pColor)
			}
		}
	}
}

func paintGesturePreviewOverlay(p *ui.Painter, ctrl *canvas.WhiteboardController, pal *WhiteboardPalette, zf float32) {
	switch ctrl.Mode.Kind {
	case canvas.ModeDrawingBox:
		r := canvas.Rect2FromCorners(ctrl.Mode.StartWorld, ctrl.Mode.CurWorld)
		ur := uiRect(r)
		p.Fill(ur, pal.SelectionSoft, 8.0)
		p.Border(ur, pal.Selection, 1.6/zf, 8.0)
	case canvas.ModeDrawingInk:
		width := ctrl.ActiveStrokeWidth
		stroke := ctrl.ActiveInkColor
		if ctrl.Mode.InkMode == canvas.InkHighlighter {
			width = float32(math.Max(float64(ctrl.ActiveStrokeWidth*4.5), 14.0))
			stroke = "#e5a93c"
		}
		paintInkStrokeUI(p, ctrl.Mode.InkPoints, stroke, width, ctrl.Mode.InkMode, pal, 1.0)
	case canvas.ModeConnectingArrow:
		if start, ok := canvas.LiveAnchorPoint(ctrl.Mode.From, ctrl.Lookup); ok {
			end := ctrl.Mode.CurWorld
			if ctrl.Mode.SnapTarget != nil {
				end = ctrl.Mode.SnapTarget.Point
			}
			lp := &ui.Path{}
			lp.MoveTo(float32(start.X), float32(start.Y)).LineTo(float32(end.X), float32(end.Y)).Dash(0, 5.0/zf, 4.0/zf)
			p.StrokePath(lp, 2.0/zf, pal.Selection)
		}
		if ctrl.Mode.SnapTarget != nil {
			cp := &ui.Path{}
			cp.Circle(float32(ctrl.Mode.SnapTarget.Point.X), float32(ctrl.Mode.SnapTarget.Point.Y), 7.0/zf)
			p.FillPath(cp, pal.Selection)
		}
	case canvas.ModeMarquee:
		r := canvas.Rect2FromCorners(ctrl.Mode.StartWorld, ctrl.Mode.CurWorld)
		ur := uiRect(r)
		p.Fill(ur, pal.SelectionSoft, 0)
		if ctrl.Mode.CurWorld.X < ctrl.Mode.StartWorld.X {
			mp := &ui.Path{}
			addRoundRectToPath(mp, r, 0)
			mp.Dash(0, 5.0/zf, 4.0/zf)
			p.StrokePath(mp, 1.3/zf, pal.Selection)
		} else {
			p.Border(ur, pal.Selection, 1.3/zf, 0)
		}
	case canvas.ModeErasing:
		if len(ctrl.Mode.ErasePoints) > 0 {
			last := ctrl.Mode.ErasePoints[len(ctrl.Mode.ErasePoints)-1]
			ep := &ui.Path{}
			ep.Circle(float32(last.X), float32(last.Y), 14.0/zf)
			p.StrokePath(ep, 1.5/zf, pal.SnapGuide)
		}
	}
}

func paintAnchorPortDots(p *ui.Painter, ctrl *canvas.WhiteboardController, pal *WhiteboardPalette, zoom float64, zf float32) {
	portCands := make([]canvas.ElementID, 0, len(ctrl.Selection)+1)
	portCands = append(portCands, ctrl.Selection...)
	if ctrl.Hovered != nil {
		portCands = append(portCands, *ctrl.Hovered)
	}
	portOffset := 14.0 / zoom
	portR := 4.2 / zf
	for _, candID := range portCands {
		el := ctrl.Doc.Element(candID)
		if el == nil || !canvas.CanHostAnchorPort(el.Kind) {
			continue
		}
		rect, ok := ctrl.Lookup[el.ID]
		if !ok {
			continue
		}
		for _, side := range canvas.AllAnchorSides {
			pt := canvas.RotatePoint(canvas.AnchorPortPos(rect, side, portOffset), rect.Center(), el.RotationDeg)
			cp := &ui.Path{}
			cp.Circle(float32(pt.X), float32(pt.Y), portR)
			p.FillPath(cp, pal.Page)
			p.StrokePath(cp, 1.4/zf, pal.Selection)
		}
	}
}

func paintSingleSelectionHandles(p *ui.Painter, rect canvas.Rect2, zoom float64, zf float32, pal *WhiteboardPalette) {
	p.Border(uiRect(rect), pal.Selection, 1.5/zf, 0)
	hs := 7.0 / zf
	for _, h := range canvas.AllResizeHandles {
		hp := h.PositionOn(rect)
		hb := ui.Rect{X: float32(hp.X) - hs*0.5, Y: float32(hp.Y) - hs*0.5, W: hs, H: hs}
		p.Fill(hb, pal.Page, 0)
		p.Border(hb, pal.Selection, 1.4/zf, 0)
	}
	topMid := canvas.Point2{X: rect.X + rect.W*0.5, Y: rect.Y}
	rotPt := canvas.RotateHandlePos(rect, 0, 26.0/zoom)
	p.Line(float32(topMid.X), float32(topMid.Y), float32(rotPt.X), float32(rotPt.Y), 1.3/zf, pal.Selection)
	rp := &ui.Path{}
	rp.Circle(float32(rotPt.X), float32(rotPt.Y), 4.5/zf)
	p.FillPath(rp, pal.Page)
	p.StrokePath(rp, 1.3/zf, pal.Selection)
}

func paintSelectionChromeOverlay(p *ui.Painter, ctrl *canvas.WhiteboardController, pal *WhiteboardPalette, zoom float64, zf float32) {
	switch {
	case len(ctrl.Selection) == 1:
		id := ctrl.Selection[0]
		el := ctrl.Doc.Element(id)
		if el == nil {
			return
		}
		if arr, ok := el.Kind.(*canvas.ArrowElement); ok {
			if geom, ok := canvas.RouteArrow(arr.From, arr.To, arr.Bends, arr.Curve, ctrl.Lookup); ok {
				hr := 5.0 / zf
				pts := make([]canvas.Point2, 0, 2+len(arr.Bends))
				pts = append(pts, geom.Start, geom.End)
				pts = append(pts, arr.Bends...)
				for _, pt := range pts {
					cp := &ui.Path{}
					cp.Circle(float32(pt.X), float32(pt.Y), hr)
					p.FillPath(cp, pal.Page)
					p.StrokePath(cp, 1.6/zf, pal.Selection)
				}
			}
			return
		}
		if rect, ok := ctrl.Lookup[id]; ok {
			if math.Abs(el.RotationDeg) > 1e-4 {
				c := rect.Center()
				p.Transform(ui.Rotation(float32(el.RotationDeg)).Around(float32(c.X), float32(c.Y)), func() {
					paintSingleSelectionHandles(p, rect, zoom, zf, pal)
				})
			} else {
				paintSingleSelectionHandles(p, rect, zoom, zf, pal)
			}
		}
	case len(ctrl.Selection) > 1:
		if groupRect, ok := ctrl.SelectionBBox(ctrl.Selection); ok {
			p.Border(uiRect(groupRect), pal.Selection, 1.5/zf, 0)
		}
	}
}

func paintSnapGuideLine(p *ui.Painter, g canvas.SnapGuide, pal *WhiteboardPalette, zf float32) {
	if g.Kind == canvas.SnapGuideAlign {
		if g.Axis == canvas.SnapAxisX {
			p.Line(float32(g.Coord), float32(g.SpanMin), float32(g.Coord), float32(g.SpanMax), 1.2/zf, pal.SnapGuide)
		} else {
			p.Line(float32(g.SpanMin), float32(g.Coord), float32(g.SpanMax), float32(g.Coord), 1.2/zf, pal.SnapGuide)
		}
		return
	}
	var lx, ly float64
	if g.Axis == canvas.SnapAxisX {
		p.Line(float32(g.Start), float32(g.CrossCoord), float32(g.End), float32(g.CrossCoord), 1.3/zf, pal.SnapGuide)
		lx, ly = (g.Start+g.End)*0.5, g.CrossCoord
	} else {
		p.Line(float32(g.CrossCoord), float32(g.Start), float32(g.CrossCoord), float32(g.End), 1.3/zf, pal.SnapGuide)
		lx, ly = g.CrossCoord, (g.Start+g.End)*0.5
	}
	drawTextAligned(p, fmt.Sprintf("%.0f", g.Gap), float32(lx), float32(ly-3.0), 10.5, 600, pal.SnapGuide, canvas.TextAlignCenter, "bottom")
}

func paintActiveSnapGuides(p *ui.Painter, ctrl *canvas.WhiteboardController, pal *WhiteboardPalette, zf float32) {
	for _, g := range ctrl.ActiveGuides {
		paintSnapGuideLine(p, g, pal, zf)
	}
}

// PaintPresencesIntoPainter draws all static collaborator viewports, regions, and cursors in world space.
func PaintPresencesIntoPainter(p *ui.Painter, doc *canvas.BoardDoc, pal *WhiteboardPalette, zoom float32, dismissedNotes map[string]struct{}) {
	for i := range doc.Presences {
		pr := &doc.Presences[i]
		col := pal.ResolvePresenceColor(pr)
		pose := canvas.AnimatedPresencePoseFromPresence(pr)
		if pose.Viewport != nil {
			if r, ok := pose.Viewport.Rect(); ok {
				paintPresenceViewportUI(p, r, pr, col, zoom, false, pal)
			}
		}
		if r, ok := pose.RegionRect(pr.Kind); ok {
			paintPresenceRegionUI(p, r, pr, col, zoom, pal, false)
		}
		paintPresenceCursorUI(p, pr, pose, pal, zoom, dismissedNotes, false)
	}
}

func paintPresenceViewportUI(p *ui.Painter, rect canvas.Rect2, pr *canvas.Presence, color style.Color, zoom float32, isFollowed bool, pal *WhiteboardPalette) {
	inv := float32(1.0) / float32(math.Max(float64(zoom), 0.25))
	fillAlpha := float32(0.018)
	strokeAlpha := float32(0.28)
	strokeW := float32(1.25) * inv
	if isFollowed {
		fillAlpha = 0.045
		strokeAlpha = 0.56
		strokeW = 1.8 * inv
	}
	radius := 8.0 * inv
	p.Fill(uiRect(rect), color.Alpha(fillAlpha), radius)
	vp := &ui.Path{}
	addRoundRectToPath(vp, rect, radius)
	vp.Dash(0, 8.0*inv, 6.0*inv)
	p.StrokePath(vp, strokeW, color.Alpha(strokeAlpha))

	tagText := pr.Name
	if pr.Kind == canvas.PresenceKindViewport && pr.Status != nil && strings.TrimSpace(*pr.Status) != "" {
		tagText = pr.Name + " · " + strings.TrimSpace(*pr.Status)
	}
	pillW := float32(math.Max(canvas.MeasureTextSpan(tagText, 10.5, true)+14.0, 36.0))
	const pillH float32 = 18.0
	chipAlpha := float32(0.68)
	if isFollowed {
		chipAlpha = 0.92
	}
	p.Transform(ui.Scaling(inv, inv).Then(ui.Translation(float32(rect.X), float32(rect.Y))), func() {
		p.Fill(ui.Rect{X: 6.0, Y: -pillH - 4.0, W: pillW, H: pillH}, color.Alpha(chipAlpha), 9.0)
		drawTextAligned(p, tagText, 6.0+pillW*0.5, -pillH*0.5-4.0, 10.5, 600, pal.PillInk.Alpha(chipAlpha), canvas.TextAlignCenter, "middle")
	})
}

func paintPresenceRegionUI(p *ui.Painter, rect canvas.Rect2, pr *canvas.Presence, color style.Color, zoom float32, pal *WhiteboardPalette, fastShadows bool) {
	inv := float32(1.0) / float32(math.Max(float64(zoom), 0.25))
	p.Fill(uiRect(rect), color.Alpha(0.09), 12.0)
	rp := &ui.Path{}
	addRoundRectToPath(rp, rect, 12.0)
	rp.Dash(0, 6.0*inv, 4.0*inv)
	p.StrokePath(rp, 1.8*inv, color)

	if pr.HideLabel {
		return
	}
	badge := pr.Name
	if pr.Status != nil && strings.TrimSpace(*pr.Status) != "" {
		badge = pr.Name + " · " + strings.TrimSpace(*pr.Status)
	}
	bw := float32(math.Max(canvas.MeasureTextSpan(badge, 11.0, true)+18.0, 48.0))
	const bh float32 = 22.0
	p.Transform(ui.Scaling(inv, inv).Then(ui.Translation(float32(rect.X), float32(rect.Y))), func() {
		drawRoundRectShadowed(p, ui.Rect{X: 10.0, Y: -bh * 0.5, W: bw, H: bh}, 11.0, color, pal, fastShadows, 4.0, 1.5)
		drawTextAligned(p, badge, 10.0+bw*0.5, 0, 11.0, 600, pal.PillInk, canvas.TextAlignCenter, "middle")
	})
}

func paintPresenceCursorUI(p *ui.Painter, pr *canvas.Presence, pose canvas.AnimatedPresencePose, pal *WhiteboardPalette, zoom float32, dismissedNotes map[string]struct{}, fastShadows bool) {
	_, hasRegion := pose.RegionRect(pr.Kind)
	if pr.HideLabel || !pr.HasCursor || ((pr.Kind == canvas.PresenceKindSelection || pr.Kind == canvas.PresenceKindHighlight || pr.Kind == canvas.PresenceKindClaim) && hasRegion) {
		return
	}
	inv := float32(1.0) / float32(math.Max(float64(zoom), 0.25))
	color := pal.ResolvePresenceColor(pr)

	p.Transform(ui.Scaling(inv, inv).Then(ui.Translation(float32(pose.X), float32(pose.Y))), func() {
		cursor := &ui.Path{}
		cursor.MoveTo(0, 0).LineTo(11.0, 5.5).LineTo(6.0, 7.2).LineTo(4.2, 12.2).Close()
		p.FillPath(cursor, color)
		p.StrokePath(cursor, 1.2, pal.Page)

		statusOpt := ""
		if _, dismissed := dismissedNotes[pr.ID]; !dismissed && pr.Status != nil {
			statusOpt = strings.TrimSpace(*pr.Status)
		}

		if statusOpt != "" && utf8.RuneCountInString(statusOpt) > 14 {
			pillW := float32(clampF64(canvas.MeasureTextSpan(statusOpt, 12.5, false)+52.0, 160.0, 580.0))
			const pillH float32 = 32.0
			pb := ui.Rect{X: 10.0, Y: 10.0, W: pillW, H: pillH}
			closeCX := 10.0 + pillW - 17.0
			closeCY := 10.0 + pillH*0.5
			drawRoundRectShadowed(p, pb, 10.0, color, pal, fastShadows, 7.0, 2.0)
			drawTextAligned(p, statusOpt, 24.0, closeCY, 12.5, 500, pal.PillInk, canvas.TextAlignLeft, "middle")
			xCol := pal.PillInk.Alpha(0.85)
			p.Line(closeCX-3.5, closeCY-3.5, closeCX+3.5, closeCY+3.5, 1.4, xCol)
			p.Line(closeCX+3.5, closeCY-3.5, closeCX-3.5, closeCY+3.5, 1.4, xCol)
		} else {
			label := pr.Name
			if statusOpt != "" {
				label = pr.Name + " · " + statusOpt
			}
			pillW := float32(math.Max(canvas.MeasureTextSpan(label, 11.5, true)+18.0, 40.0))
			const pillH float32 = 22.0
			pb := ui.Rect{X: 10.0, Y: 10.0, W: pillW, H: pillH}
			drawRoundRectShadowed(p, pb, 11.0, color, pal, fastShadows, 5.0, 2.0)
			drawTextAligned(p, label, 10.0+pillW*0.5, 10.0+pillH*0.5, 11.5, 600, pal.PillInk, canvas.TextAlignCenter, "middle")
		}
	})
}
