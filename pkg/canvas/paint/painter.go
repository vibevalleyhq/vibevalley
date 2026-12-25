package paint

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"math"
	"vibevalley.dev/vibevalley/pkg/canvas"
)

// LayerPaintInput configures static whiteboard layer painting onto a *ui.Painter.
type LayerPaintInput struct {
	Doc           *canvas.BoardDoc
	Index         *canvas.SpatialIndex
	Lookup        map[canvas.ElementID]canvas.Rect2
	Camera        canvas.Camera
	Viewport      ui.Rect
	Selection     []canvas.ElementID
	EditingID     *canvas.ElementID
	Dark          bool
	AnimHiddenIDs map[canvas.ElementID]struct{}
}

// FramePaintInput configures a complete atomic whiteboard frame paint onto a *ui.Painter.
type FramePaintInput struct {
	Controller       *canvas.WhiteboardController
	Viewport         ui.Rect
	EditingID        *canvas.ElementID
	EditingMilestone *int
	Dark             bool
	AnimHiddenIDs    map[canvas.ElementID]struct{}
	DismissedNotes   map[string]struct{}
	Guidance         *canvas.CanvasGuidance
	FastShadows      bool
}

// PaintGrid draws the architectural or dot grid into p within viewport.
func PaintGrid(p *ui.Painter, style canvas.GridStyle, cam canvas.Camera, viewport ui.Rect, pal *WhiteboardPalette) {
	if style == canvas.GridNone {
		return
	}
	vw := math.Max(float64(viewport.W), 1.0)
	vh := math.Max(float64(viewport.H), 1.0)
	ox, oy := viewport.X, viewport.Y
	zoom := math.Max(cam.Zoom, 0.1)

	stepWorld := 24.0
	for stepWorld*zoom < 10.0 {
		stepWorld *= 4.0
	}
	stepPx := stepWorld * zoom
	minorFade := float32(clampF64((stepPx-10.0)/14.0, 0, 1))

	worldView := cam.VisibleWorldRect(vw, vh)
	startWX := math.Floor(worldView.X/stepWorld) * stepWorld
	startWY := math.Floor(worldView.Y/stepWorld) * stepWorld

	switch style {
	case canvas.GridArchitectural:
		major := stepWorld * 4.0
		if minorFade > 0.05 {
			baseA := float32(pal.GridMinor.A) / 255.0
			if baseA < 0.06 {
				baseA = 0.06
			}
			a := baseA * minorFade
			if a > 0.14 {
				a = 0.14
			}
			minorCol := pal.GridMinor.Alpha(a)
			minorPath := &ui.Path{}
			hasMinor := false
			for wx := startWX; wx <= worldView.Right(); wx += stepWorld {
				frac := math.Abs(wx/major - math.Trunc(wx/major))
				if frac > 0.05 && math.Abs(frac-1.0) > 0.05 {
					sx := ox + float32(math.Floor(wx*zoom+cam.PanX)) + 0.5
					minorPath.MoveTo(sx, oy).LineTo(sx, oy+float32(vh))
					hasMinor = true
				}
			}
			for wy := startWY; wy <= worldView.Bottom(); wy += stepWorld {
				frac := math.Abs(wy/major - math.Trunc(wy/major))
				if frac > 0.05 && math.Abs(frac-1.0) > 0.05 {
					sy := oy + float32(math.Floor(wy*zoom+cam.PanY)) + 0.5
					minorPath.MoveTo(ox, sy).LineTo(ox+float32(vw), sy)
					hasMinor = true
				}
			}
			if hasMinor {
				p.StrokePath(minorPath, 1.0, minorCol)
			}
		}

		majorPath := &ui.Path{}
		hasMajor := false
		for mwx := math.Floor(worldView.X/major) * major; mwx <= worldView.Right(); mwx += major {
			sx := ox + float32(math.Floor(mwx*zoom+cam.PanX)) + 0.5
			majorPath.MoveTo(sx, oy).LineTo(sx, oy+float32(vh))
			hasMajor = true
		}
		for mwy := math.Floor(worldView.Y/major) * major; mwy <= worldView.Bottom(); mwy += major {
			sy := oy + float32(math.Floor(mwy*zoom+cam.PanY)) + 0.5
			majorPath.MoveTo(ox, sy).LineTo(ox+float32(vw), sy)
			hasMajor = true
		}
		if hasMajor {
			p.StrokePath(majorPath, 1.0, pal.GridMajor)
		}

	case canvas.GridDots:
		dotR := float32(clampF64(1.15*math.Sqrt(zoom), 0.8, 2.0))
		dotSize := dotR * 2.0
		baseA := float32(pal.GridDot.A) / 255.0
		dotCol := pal.GridDot.Alpha(clampF32(baseA*(0.45+0.55*minorFade), 0.05, 0.25))
		// Step up world grid stride when zoomed out so dot count stays bounded (< 2,500)
		// and draw instanced rounded-rect dots instead of a 52k-cubic vector path.
		dotStepWorld := stepWorld
		for dotStepWorld*zoom < 18.0 {
			dotStepWorld *= 2.0
		}
		dotStartWX := math.Floor(worldView.X/dotStepWorld) * dotStepWorld
		dotStartWY := math.Floor(worldView.Y/dotStepWorld) * dotStepWorld
		for wx := dotStartWX; wx <= worldView.Right(); wx += dotStepWorld {
			sx := ox + float32(math.Round(wx*zoom+cam.PanX)) - dotR
			for wy := dotStartWY; wy <= worldView.Bottom(); wy += dotStepWorld {
				sy := oy + float32(math.Round(wy*zoom+cam.PanY)) - dotR
				p.Fill(ui.Rect{X: sx, Y: sy, W: dotSize, H: dotSize}, dotCol, dotR)
			}
		}
	}
}

func collectVisibleIndices(doc *canvas.BoardDoc, index *canvas.SpatialIndex, lookup map[canvas.ElementID]canvas.Rect2, cam canvas.Camera, vw, vh float32) map[int]struct{} {
	worldView := cam.VisibleWorldRect(float64(vw), float64(vh))
	visList := index.QueryRect(worldView.Expand(120.0))
	visible := make(map[int]struct{}, len(visList))
	for _, idx := range visList {
		visible[idx] = struct{}{}
	}
	expanded := worldView.Expand(180.0)
	for idx := range doc.Elements {
		el := &doc.Elements[idx]
		_, isTimeline := el.Kind.(*canvas.TimelineElement)
		if (el.IsArrow() || isTimeline) && el.VisualBBox(lookup).Intersects(expanded) {
			visible[idx] = struct{}{}
		}
	}
	return visible
}

// PaintBoardFrame paints the full atomic whiteboard frame (backdrop, grid, elements, overlays, presences) onto p.
func PaintBoardFrame(p *ui.Painter, in *FramePaintInput) {
	if p == nil || in == nil || in.Controller == nil {
		return
	}
	ctrl := in.Controller
	cam := ctrl.Camera
	pal := PaletteForMode(in.Dark)
	vp := in.Viewport
	if vp.W < 1 {
		vp.W = 1
	}
	if vp.H < 1 {
		vp.H = 1
	}

	bg := pal.Page
	if ctrl.Doc.Meta.Background != nil {
		if c, ok := ParseHexColor(*ctrl.Doc.Meta.Background); ok {
			bg = c
		}
	}

	p.Clip(vp, 0, func() {
		p.Fill(vp, bg, 0)
		PaintGrid(p, ctrl.Doc.Meta.Grid, cam, vp, &pal)
		visible := collectVisibleIndices(&ctrl.Doc, &ctrl.Spatial, ctrl.Lookup, cam, vp.W, vp.H)

		z := float32(clampF64(cam.Zoom, canvas.MinZoom, canvas.MaxZoom))
		worldXf := ui.Scaling(z, z).Then(ui.Translation(vp.X+float32(cam.PanX), vp.Y+float32(cam.PanY)))
		p.Transform(worldXf, func() {
			var appearMap map[canvas.ElementID]canvas.ElementAppearState
			if len(ctrl.ElementAppear) > 0 {
				appearMap = ctrl.ElementAppear
			}
			PaintBoardIntoPainterAnimated(
				p,
				&ctrl.Doc,
				ctrl.Lookup,
				&pal,
				visible,
				in.EditingID,
				in.EditingMilestone,
				in.AnimHiddenIDs,
				in.FastShadows,
				appearMap,
				ctrl.SketchMode,
				cam.Zoom,
			)
			paintOverlayWorldContents(p, ctrl, &pal, cam.Zoom, in.DismissedNotes, in.Guidance, in.FastShadows)
		})
	})
}

// PaintStaticLayer paints only the backdrop, grid, and world elements (without live chrome/presences).
func PaintStaticLayer(p *ui.Painter, in *LayerPaintInput) {
	if p == nil || in == nil || in.Doc == nil {
		return
	}
	pal := PaletteForMode(in.Dark)
	vp := in.Viewport
	if vp.W < 1 {
		vp.W = 1
	}
	if vp.H < 1 {
		vp.H = 1
	}
	bg := pal.Page
	if in.Doc.Meta.Background != nil {
		if c, ok := ParseHexColor(*in.Doc.Meta.Background); ok {
			bg = c
		}
	}
	lookup := in.Lookup
	if lookup == nil {
		lookup = in.Doc.RectLookup()
	}
	idx := in.Index
	if idx == nil {
		built := canvas.BuildSpatialIndex(in.Doc)
		idx = &built
	}
	p.Clip(vp, 0, func() {
		p.Fill(vp, bg, 0)
		PaintGrid(p, in.Doc.Meta.Grid, in.Camera, vp, &pal)
		visible := collectVisibleIndices(in.Doc, idx, lookup, in.Camera, vp.W, vp.H)
		z := float32(clampF64(in.Camera.Zoom, canvas.MinZoom, canvas.MaxZoom))
		worldXf := ui.Scaling(z, z).Then(ui.Translation(vp.X+float32(in.Camera.PanX), vp.Y+float32(in.Camera.PanY)))
		p.Transform(worldXf, func() {
			PaintBoardIntoPainter(p, in.Doc, lookup, &pal, visible, in.EditingID, in.AnimHiddenIDs)
		})
	})
}

// PaintOverlayLayer paints only the interactive chrome, snap guides, and collaborator presences onto p.
func PaintOverlayLayer(p *ui.Painter, ctrl *canvas.WhiteboardController, viewport ui.Rect, dark bool, dismissedNotes map[string]struct{}) {
	if p == nil || ctrl == nil {
		return
	}
	pal := PaletteForMode(dark)
	cam := ctrl.Camera
	z := float32(clampF64(cam.Zoom, canvas.MinZoom, canvas.MaxZoom))
	worldXf := ui.Scaling(z, z).Then(ui.Translation(viewport.X+float32(cam.PanX), viewport.Y+float32(cam.PanY)))
	p.Clip(viewport, 0, func() {
		p.Transform(worldXf, func() {
			paintOverlayWorldContents(p, ctrl, &pal, cam.Zoom, dismissedNotes, nil, false)
		})
	})
}

// VisiblePieces returns the disjoint sub-rectangles of bounds not occluded by covers.
func VisiblePieces(bounds canvas.ScreenRect, covers []canvas.ScreenRect) []canvas.ScreenRect {
	pieces := []canvas.ScreenRect{bounds}
	for _, cover := range covers {
		next := make([]canvas.ScreenRect, 0, len(pieces)+3)
		for _, piece := range pieces {
			piece.Minus(cover, &next)
		}
		kept := next[:0]
		for _, pc := range next {
			if pc.W >= 0.5 && pc.H >= 0.5 {
				kept = append(kept, pc)
			}
		}
		pieces = kept
		if len(pieces) == 0 {
			break
		}
	}
	return pieces
}

// TextRunAlign identifies horizontal alignment of an extracted TextRun.
type TextRunAlign uint8

const (
	TextRunAlignStart TextRunAlign = iota
	TextRunAlignCenter
	TextRunAlignEnd
)

// TextBaseline identifies vertical baseline placement for TextRun.LineBox.
type TextBaseline uint8

const (
	TextBaselineAlphabetic TextBaseline = iota
	TextBaselineTop
	TextBaselineHanging
	TextBaselineMiddle
	TextBaselineIdeographic
	TextBaselineBottom
)

// TextRunMetrics holds unscaled font advance/ascent/descent measurements.
type TextRunMetrics struct {
	Width   float32
	Ascent  float32
	Descent float32
}

// TextRun represents a positioned native text run with occlusion covers.
type TextRun struct {
	Text     string
	X        float32
	Y        float32
	Scale    float32
	Rotation float32
	FontSize float32
	Weight   int
	Color    style.Color
	Align    TextRunAlign
	Baseline TextBaseline
	Covers   []canvas.ScreenRect
}

// LineBox returns the screen-space line box for r given unscaled font metrics.
func (r *TextRun) LineBox(m TextRunMetrics) canvas.ScreenRect {
	width := m.Width * r.Scale
	ascent := m.Ascent * r.Scale
	descent := m.Descent * r.Scale
	var dx float32
	switch r.Align {
	case TextRunAlignCenter:
		dx = -width * 0.5
	case TextRunAlignEnd:
		dx = -width
	}
	var down float32
	switch r.Baseline {
	case TextBaselineTop:
		down = ascent
	case TextBaselineHanging:
		down = ascent * 0.8
	case TextBaselineMiddle:
		down = (ascent - descent) * 0.5
	case TextBaselineIdeographic, TextBaselineBottom:
		down = -descent
	}
	return canvas.ScreenRect{
		X: r.X + dx,
		Y: r.Y + down - ascent,
		W: width,
		H: ascent + descent,
	}
}

func clampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampF64(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func f32Or(p *float32, fallback float32) float32 {
	if p == nil {
		return fallback
	}
	return *p
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
