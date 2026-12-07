package whiteboard

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"image/png"
	"io"
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestRoughStrokeDeterminismAndProgressiveReveal(t *testing.T) {
	r1 := RoughRngFromID("card-42")
	r2 := RoughRngFromID("card-42")
	for i := 0; i < 8; i++ {
		if r1.NextF64() != r2.NextF64() {
			t.Fatal("RoughRng must be deterministic for identical seeds")
		}
	}

	opts := DefaultRoughOptions()
	segs := DoubleLine(NewPoint2(0, 0), NewPoint2(100, 0), opts, &r1)
	if len(segs) != 2 {
		t.Fatalf("expected 2 double-line cubic strokes, got %d", len(segs))
	}

	if len(RoughRect(NewRect2(10, 20, 140, 80), opts, &r1)) == 0 {
		t.Fatal("RoughRect produced no strokes")
	}
	if len(RoughRoundedRect(NewRect2(10, 20, 140, 80), 12, opts, &r1)) == 0 {
		t.Fatal("RoughRoundedRect produced no strokes")
	}
	if len(RoughDiamond(NewRect2(10, 20, 140, 80), opts, &r1)) == 0 {
		t.Fatal("RoughDiamond produced no strokes")
	}
	if len(RoughEllipse(80, 60, 50, 30, opts, &r1)) == 0 {
		t.Fatal("RoughEllipse produced no strokes")
	}
	poly := RoundedRectPolygon(NewRect2(10, 20, 140, 80), 8)
	if len(RoughHachureFill(poly, opts, &r1)) == 0 {
		t.Fatal("RoughHachureFill produced no strokes")
	}

	geom, ok := RouteArrow(
		FreeEndpoint(NewPoint2(0, 0)),
		FreeEndpoint(NewPoint2(200, 0)),
		nil, ArrowStraight, nil,
	)
	if !ok {
		t.Fatal("RouteArrow straight failed")
	}
	rFull := RoughRngFromID("a1")
	rHalf := RoughRngFromID("a1")
	arrFull := RoughArrow(&geom, ArrowHeadNone, ArrowHeadArrow, 1.0, 1.0, opts, &rFull)
	arrHalf := RoughArrow(&geom, ArrowHeadNone, ArrowHeadArrow, 1.0, 0.5, opts, &rHalf)
	if len(arrFull.ShaftPasses) == 0 || len(arrHalf.ShaftPasses) == 0 || len(arrFull.EndHeadStrokes) == 0 {
		t.Fatalf("RoughArrow produced empty paths: full=%+v half=%+v", arrFull, arrHalf)
	}
	fullEndX := arrFull.ShaftPasses[0][len(arrFull.ShaftPasses[0])-1].P3.X
	halfEndX := arrHalf.ShaftPasses[0][len(arrHalf.ShaftPasses[0])-1].P3.X
	if halfEndX >= fullEndX*0.7 {
		t.Fatalf("expected half-revealed shaft to end much earlier than full shaft: halfEndX=%v fullEndX=%v", halfEndX, fullEndX)
	}
}

func TestTextRunLineBoxAndVisiblePieces(t *testing.T) {
	metrics := TextRunMetrics{Width: 40, Ascent: 8, Descent: 2}
	makeRun := func(align TextRunAlign, baseline TextBaseline) TextRun {
		return TextRun{
			Text:     "label",
			X:        100,
			Y:        50,
			Scale:    2,
			FontSize: 10,
			Color:    style.RGB(0, 0, 0),
			Align:    align,
			Baseline: baseline,
		}
	}

	rTop := makeRun(TextRunAlignStart, TextBaselineTop)
	if got := rTop.LineBox(metrics); got != NewScreenRect(100, 50, 80, 20) {
		t.Fatalf("Top baseline LineBox mismatch: %+v", got)
	}
	rAlpha := makeRun(TextRunAlignCenter, TextBaselineAlphabetic)
	if got := rAlpha.LineBox(metrics); got != NewScreenRect(60, 34, 80, 20) {
		t.Fatalf("Alphabetic baseline LineBox mismatch: %+v", got)
	}
	rBot := makeRun(TextRunAlignEnd, TextBaselineBottom)
	if got := rBot.LineBox(metrics); got != NewScreenRect(20, 30, 80, 20) {
		t.Fatalf("Bottom baseline LineBox mismatch: %+v", got)
	}
	rMid := makeRun(TextRunAlignStart, TextBaselineMiddle)
	if got := rMid.LineBox(metrics); got != NewScreenRect(100, 40, 80, 20) {
		t.Fatalf("Middle baseline LineBox mismatch: %+v", got)
	}

	line := NewScreenRect(0, 0, 100, 20)
	if got := VisiblePieces(line, nil); len(got) != 1 || got[0] != line {
		t.Fatalf("no covers mismatch: %+v", got)
	}
	if got := VisiblePieces(line, []ScreenRect{NewScreenRect(200, 0, 50, 50)}); len(got) != 1 || got[0] != line {
		t.Fatalf("disjoint cover mismatch: %+v", got)
	}
	if got := VisiblePieces(line, []ScreenRect{NewScreenRect(60, -10, 100, 100)}); len(got) != 1 || got[0] != NewScreenRect(0, 0, 60, 20) {
		t.Fatalf("right cover mismatch: %+v", got)
	}
	if got := VisiblePieces(line, []ScreenRect{NewScreenRect(40, -10, 20, 100)}); len(got) != 2 ||
		got[0] != NewScreenRect(0, 0, 40, 20) || got[1] != NewScreenRect(60, 0, 40, 20) {
		t.Fatalf("middle cover split mismatch: %+v", got)
	}
	if got := VisiblePieces(line, []ScreenRect{NewScreenRect(-5, -5, 200, 200)}); len(got) != 0 {
		t.Fatalf("full cover should hide line: %+v", got)
	}
}

func TestMinimapTransformRoundtripAndClickToPan(t *testing.T) {
	enCopy := TemplateCopyEn()
	doc := BuildTemplateDoc(TemplateArchitecture, &enCopy)
	ctrl := NewWhiteboardController(doc)
	ctrl.SetViewportSize(1200, 800)
	vis := ctrl.Camera.VisibleWorldRect(1200, 800)
	bounds, ok := ctrl.Doc.ContentBounds()
	if !ok {
		t.Fatal("expected content bounds")
	}
	mt := ComputeMinimapTransform(&bounds, vis, 180, 120)
	worldPt := vis.Center()
	miniPt := mt.WorldToMinimap(worldPt)
	back := mt.MinimapToWorld(miniPt)
	if worldPt.Distance(back) > 1e-4 {
		t.Fatalf("MinimapTransform roundtrip drift: world=%+v back=%+v", worldPt, back)
	}
	panned := mt.PanCameraToMinimapPoint(miniPt, ctrl.Camera, 1200, 800)
	if panned.VisibleWorldRect(1200, 800).Center().Distance(worldPt) > 1e-2 {
		t.Fatalf("PanCameraToMinimapPoint drift: %+v", panned)
	}
}

func TestExportJSONSVGAndPNG(t *testing.T) {
	enCopy := TemplateCopyEn()
	for _, kind := range AllTemplateKinds {
		doc := BuildTemplateDoc(kind, &enCopy)

		// JSON export is valid JSON.
		jsonOut, err := ExportJSON(&doc)
		if err != nil || !json.Valid([]byte(jsonOut)) {
			t.Fatalf("ExportJSON(%v) failed: err=%v", kind, err)
		}

		// SVG export (light & dark) is well-formed XML.
		for _, dark := range []bool{false, true} {
			svg := ExportSVG(&doc, dark)
			if !strings.HasPrefix(svg, "<svg ") || !strings.HasSuffix(svg, "</svg>") {
				t.Fatalf("ExportSVG(%v, dark=%v) missing svg wrapper", kind, dark)
			}
			dec := xml.NewDecoder(strings.NewReader(svg))
			for {
				_, err := dec.Token()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatalf("ExportSVG(%v, dark=%v) invalid XML: %v", kind, dark, err)
				}
			}
		}
	}

	// PNG export produces a valid non-blank RGBA PNG image.
	doc := BuildTemplateDoc(TemplateArchitecture, &enCopy)
	pngBytes, err := ExportPNG(&doc, false, 0.5)
	if err != nil {
		t.Fatalf("ExportPNG failed: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("decode ExportPNG output: %v", err)
	}
	b := img.Bounds()
	if b.Dx() < 100 || b.Dy() < 60 {
		t.Fatalf("unexpected PNG dimensions: %v", b)
	}
	first := img.At(0, 0)
	distinct := false
	for y := b.Min.Y; y < b.Max.Y && !distinct; y += 3 {
		for x := b.Min.X; x < b.Max.X; x += 3 {
			if img.At(x, y) != first {
				distinct = true
				break
			}
		}
	}
	if !distinct {
		t.Fatal("ExportPNG rendered a single flat color")
	}
}

func TestHeadlessGPUPainterSmoke(t *testing.T) {
	enCopy := TemplateCopyEn()
	templates := []TemplateKind{TemplateArchitecture, TemplateTimeline, TemplateWorkshop}
	for _, tk := range templates {
		for _, dark := range []bool{false, true} {
			for _, sketch := range []bool{false, true} {
				doc := BuildTemplateDoc(tk, &enCopy)
				ctrl := NewWhiteboardController(doc)
				ctrl.SetViewportSize(640, 400)
				ctrl.SketchMode = sketch
				if len(ctrl.Doc.Elements) > 0 {
					ctrl.Selection = []ElementID{ctrl.Doc.Elements[0].ID}
				}

				tester := ui.NewTester(func() {
					ui.Box().Style(style.Width(640), style.Height(400)).Draw(func(p *ui.Painter, r ui.Rect) {
						PaintBoardFrame(p, &FramePaintInput{
							Controller:  ctrl,
							Viewport:    r,
							Dark:        dark,
							FastShadows: false,
						})
						PaintMinimap(p, ui.Rect{X: r.W - 170, Y: r.H - 110, W: 160, H: 100}, &ctrl.Doc, ctrl.Lookup, ctrl.Camera, r.W, r.H, dark)
					})
				}, 640, 400)
				tester.Frame()
				img := tester.Image()
				if img == nil || img.Bounds().Dx() != 640 || img.Bounds().Dy() != 400 {
					t.Fatalf("headless tester returned invalid image for %v dark=%v sketch=%v", tk, dark, sketch)
				}
				first := img.RGBAAt(0, 0)
				diffPixels := 0
				for y := 0; y < 400; y += 4 {
					for x := 0; x < 640; x += 4 {
						if img.RGBAAt(x, y) != first {
							diffPixels++
						}
					}
				}
				if diffPixels < 20 {
					t.Fatalf("headless paint appeared blank for %v dark=%v sketch=%v (diffPixels=%d)", tk, dark, sketch, diffPixels)
				}
			}
		}
	}

	// Verify PaintStaticLayer + PaintOverlayLayer split path.
	zhCopy := TemplateCopyZh()
	doc := BuildTemplateDoc(TemplateQuadrant, &zhCopy)
	ctrl := NewWhiteboardController(doc)
	ctrl.SetViewportSize(640, 400)
	ctrl.SmoothAnimations = true
	if len(ctrl.Doc.Elements) > 0 {
		ctrl.ElementAppear[ctrl.Doc.Elements[0].ID] = NewElementAppearState(0, popInDurationSecs)
	}
	img := ui.Render(func() {
		ui.Box().Style(style.Width(640), style.Height(400)).Draw(func(p *ui.Painter, r ui.Rect) {
			PaintStaticLayer(p, &LayerPaintInput{
				Doc:       &ctrl.Doc,
				Index:     &ctrl.Spatial,
				Lookup:    ctrl.Lookup,
				Camera:    ctrl.Camera,
				Viewport:  r,
				Selection: ctrl.Selection,
				Dark:      false,
			})
			PaintOverlayLayer(p, ctrl, r, false, nil)
		})
	}, 640, 400, 1.0)
	if img == nil || math.IsNaN(ctrl.Camera.Zoom) {
		t.Fatal("split layer ui.Render failed")
	}
}
