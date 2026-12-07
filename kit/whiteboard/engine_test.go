package whiteboard

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestSpatialIndexViewportCullingPointQueriesAndGuard(t *testing.T) {
	doc := NewBoardDoc("Spatial")
	doc.Elements = append(doc.Elements,
		MakeStickyOrShape("near", 50, 60, ShapeRect, "Near", "", FillDefault),
		MakeStickyOrShape("far", 4200, 3600, ShapeRect, "Far", "", FillDefault),
	)
	spatial := BuildSpatialIndex(&doc)
	visible := spatial.VisibleElementIDs(&doc, NewRect2(0, 0, 800, 600), 32)
	if len(visible) != 1 || visible[0] != "near" {
		t.Fatalf("expected [near], got %v", visible)
	}
	ptHits := spatial.QueryPoint(NewPoint2(4250, 3650), 12)
	if len(ptHits) != 1 || ptHits[0] != 1 {
		t.Fatalf("expected index [1], got %v", ptHits)
	}

	// Non-finite and absurdly huge rects must not OOM or panic.
	extremeDoc := NewBoardDoc("Extreme")
	extremeDoc.Elements = append(extremeDoc.Elements,
		NewElementRecord("nan", &ShapeElement{X: math.NaN(), Y: 0, W: 100, H: 100, Shape: ShapeRect}),
		NewElementRecord("huge", &ShapeElement{X: -1e9, Y: -1e9, W: 2e9, H: 2e9, Shape: ShapeRect}),
	)
	extremeSpatial := BuildSpatialIndex(&extremeDoc)
	_ = extremeSpatial.QueryRect(NewRect2(-100, -100, 200, 200))
}

func TestGeometryCameraSplinesArrowRoutingTrimAndRotationBBox(t *testing.T) {
	cam := Camera{PanX: 100, PanY: 80, Zoom: 1.0}
	cursor := NewPoint2(420, 290)
	worldBefore := cam.ScreenToWorld(cursor)
	cam.ZoomAt(cursor, 1.8)
	worldAfter := cam.ScreenToWorld(cursor)
	if worldBefore.Distance(worldAfter) >= 1e-6 {
		t.Fatalf("ZoomAt drifted anchor: before=%+v after=%+v", worldBefore, worldAfter)
	}

	pts := []Point2{NewPoint2(0, 0), NewPoint2(100, -40), NewPoint2(220, 20)}
	sampled := SamplePolyline(pts, 0.5)
	if sampled.X <= 60 || sampled.X >= 160 {
		t.Fatalf("unexpected SamplePolyline midpoint: %+v", sampled)
	}
	tProj := ProjectPointToPolyline(pts, sampled)
	if math.Abs(tProj-0.5) >= 0.15 {
		t.Fatalf("ProjectPointToPolyline drift: got %v", tProj)
	}

	// TrimPolyline & TrimStrokePoints progressive reveal.
	trimmed := TrimPolyline([]Point2{NewPoint2(0, 0), NewPoint2(100, 0), NewPoint2(100, 100)}, 0.5)
	if len(trimmed) < 2 || math.Abs(trimmed[len(trimmed)-1].X-100) > 1e-6 || math.Abs(trimmed[len(trimmed)-1].Y-0) > 1e-6 {
		t.Fatalf("TrimPolyline(0.5) unexpected: %+v", trimmed)
	}
	trimmedStroke := TrimStrokePoints([]StrokePoint{NewStrokePoint(0, 0, 0.5), NewStrokePoint(100, 0, 0.9)}, 0.5)
	if len(trimmedStroke) != 2 || math.Abs(trimmedStroke[1].X-50) > 1e-6 {
		t.Fatalf("TrimStrokePoints(0.5) unexpected: %+v", trimmedStroke)
	}

	sideE := AnchorE
	sideW := AnchorW
	lookup := map[ElementID]Rect2{
		"left":  NewRect2(100, 100, 140, 80),
		"right": NewRect2(400, 100, 140, 80),
	}
	smooth, ok := RouteArrow(
		BoundEndpoint("left", &sideE),
		BoundEndpoint("right", &sideW),
		nil, ArrowSmooth, lookup,
	)
	if !ok || math.Abs(smooth.Start.X-240) > 1e-6 || math.Abs(smooth.End.X-400) > 1e-6 {
		t.Fatalf("smooth arrow failed: ok=%v geom=%+v", ok, smooth)
	}
	trimmedSmooth := TrimRouteShape(smooth.Shape, 0.5)
	if len(trimmedSmooth.Cubics) == 0 && len(trimmedSmooth.Polyline) < 2 {
		t.Fatalf("TrimRouteShape failed: %+v", trimmedSmooth)
	}

	// Opposite-facing orthogonal connector must detour around boxes rather than cutting through.
	orthoDetour, ok := RouteArrow(
		BoundEndpoint("left", &sideW),
		BoundEndpoint("right", &sideE),
		nil, ArrowOrthogonal, lookup,
	)
	if !ok {
		t.Fatal("ortho detour failed")
	}
	poly := orthoDetour.SamplePoints()
	if len(poly) < 6 {
		t.Fatalf("expected >=6 orthogonal detour vertices, got %d", len(poly))
	}
	hasDetourY := false
	for _, p := range poly {
		if p.Y < 100 || p.Y > 180 {
			hasDetourY = true
			break
		}
	}
	if !hasDetourY {
		t.Fatalf("orthogonal connector did not detour vertically: %+v", poly)
	}

	straight, ok := RouteArrow(
		FreeEndpoint(NewPoint2(10, 10)),
		FreeEndpoint(NewPoint2(110, 60)),
		nil, ArrowStraight, lookup,
	)
	if !ok || len(straight.SamplePoints()) != 2 {
		t.Fatalf("straight arrow failed: ok=%v pts=%+v", ok, straight.SamplePoints())
	}

	r := NewRect2(100, 100, 160, 80)
	rot90 := RotatedBBox(r, 90)
	if math.Abs(rot90.W-80) > 1e-4 || math.Abs(rot90.H-160) > 1e-4 {
		t.Fatalf("RotatedBBox(90) unexpected: %+v", rot90)
	}
}

func TestSnapAlignDistributeAndTidyGrid(t *testing.T) {
	doc := NewBoardDoc("Snap")
	specs := []struct {
		id         ElementID
		x, y, w, h float64
	}{
		{"a", 100, 100, 120, 80},
		{"b", 260, 100, 120, 80},
		{"c", 425, 104, 120, 80},
	}
	for _, s := range specs {
		doc.Elements = append(doc.Elements, NewElementRecord(s.id, &ShapeElement{
			X: s.x, Y: s.y, W: s.w, H: s.h,
			Shape: ShapeRect, Title: string(s.id), Fill: FillDefault,
			StrokeStyle: StrokeSolid, Align: TextAlignCenter,
		}))
	}

	lookup := doc.RectLookup()
	cfg := DefaultSnapConfig()
	proposed := NewRect2(420, 103, 120, 80)
	delta, guides := ComputeMoveSnap(&doc, lookup, []ElementID{"c"}, proposed, cfg)
	if math.Abs(delta.Y-(-3.0)) > 1e-6 {
		t.Fatalf("expected snap delta Y = -3, got %v", delta.Y)
	}
	hasAlign := false
	hasSpacing := false
	for _, g := range guides {
		if g.Kind == SnapGuideAlign {
			hasAlign = true
		}
		if g.Kind == SnapGuideSpacing && math.Abs(g.Gap-40) < 2.0 {
			hasSpacing = true
		}
	}
	if !hasAlign || !hasSpacing {
		t.Fatalf("expected both Align and Spacing(40) guides, got %+v", guides)
	}

	resized, resGuides := ComputeResizeSnap(&doc, lookup, "c", HandleSe, NewRect2(425, 104, 120, 74), cfg)
	if math.Abs(resized.Bottom()-180) > 1e-6 || len(resGuides) == 0 {
		t.Fatalf("ComputeResizeSnap mismatch: rect=%+v guides=%+v", resized, resGuides)
	}

	ids := []ElementID{"a", "b", "c"}
	alignTop := ComputeAlignDeltas(&doc, ids, AlignTop)
	if len(alignTop) != 3 || math.Abs(alignTop[2].Delta.Y-(-4.0)) > 1e-6 {
		t.Fatalf("ComputeAlignDeltas mismatch: %+v", alignTop)
	}

	distH := ComputeDistributeDeltas(&doc, ids, DistributeHorizontal)
	if len(distH) != 3 {
		t.Fatalf("ComputeDistributeDeltas len=%d", len(distH))
	}
	bNewX := 260 + distH[1].Delta.X
	if math.Abs(bNewX-262.5) > 1e-6 {
		t.Fatalf("expected distributed b.x = 262.5, got %v", bNewX)
	}

	tidy := ComputeTidyGridDeltas(&doc, ids, 24)
	if len(tidy) != 3 {
		t.Fatalf("ComputeTidyGridDeltas len=%d", len(tidy))
	}
}

func TestInkSimplifyTaperedOutlineAndEraserHit(t *testing.T) {
	line := make([]StrokePoint, 12)
	for i := range line {
		y := 100.0
		if i == 6 {
			y = 100.2
		}
		line[i] = NewStrokePoint(float64(i)*20, y, 0.7)
	}
	simplified := SimplifyStrokePoints(line, 1.5)
	if len(simplified) != 2 {
		t.Fatalf("expected 2 simplified points, got %d", len(simplified))
	}

	penOutline := BuildInkOutline(simplified, 4.0, InkPen)
	hlOutline := BuildInkOutline(simplified, 16.0, InkHighlighter)
	if len(penOutline) != 4 || len(hlOutline) != 4 {
		t.Fatalf("expected 4 outline vertices, got pen=%d hl=%d", len(penOutline), len(hlOutline))
	}

	doc := NewBoardDoc("Ink")
	doc.Elements = append(doc.Elements, NewElementRecord("p-1", &PathElement{
		Points:      simplified,
		Stroke:      "#a83a2c",
		StrokeWidth: 4.0,
		Mode:        InkPen,
	}))
	hits := StrokesHitByEraser(&doc, []Point2{NewPoint2(100, 104)}, 8.0)
	if len(hits) != 1 || hits[0] != "p-1" {
		t.Fatalf("expected hit [p-1], got %v", hits)
	}
	misses := StrokesHitByEraser(&doc, []Point2{NewPoint2(100, 160)}, 8.0)
	if len(misses) != 0 {
		t.Fatalf("expected miss, got %v", misses)
	}
}

func TestLayoutCJKOrphanPreventionTruncationAndPresenceColors(t *testing.T) {
	wrapped := WrapText("白板自动布局防止末行孤字", 110, 12, false, 4)
	if len(wrapped) < 2 {
		t.Fatalf("expected >=2 wrapped lines, got %v", wrapped)
	}
	lastRunes := len([]rune(wrapped[len(wrapped)-1]))
	if lastRunes < 3 {
		t.Fatalf("last line must not have <=2 CJK orphan chars: %v", wrapped)
	}

	truncated := WrapText("第一行内容非常非常长用来测试超出行数截断效果追加省略号", 80, 12, false, 2)
	if len(truncated) != 2 || !strings.HasSuffix(truncated[1], "…") {
		t.Fatalf("truncated line must end with ellipsis: %v", truncated)
	}

	if span, ok := LocateHighlightSpan("Wait on locked config", "locked config", 14, 240, TextAlignLeft); !ok || span.BoxWidth <= 0 {
		t.Fatalf("LocateHighlightSpan failed: %+v %v", span, ok)
	}

	card := LayoutCard(NewRect2(0, 0, 180, 100), "Title", "Body line content", true)
	if len(card.TitleLines) == 0 || len(card.BodyLines) == 0 {
		t.Fatalf("LayoutCard returned empty lines: %+v", card)
	}

	tbl := LayoutTable(NewRect2(0, 0, 300, 120), []string{"Col A", "Col B"}, [][]string{{"1", "2"}, {"3", "4"}})
	if tbl.ColCount != 2 || tbl.RowHeight <= 0 {
		t.Fatalf("LayoutTable mismatch: %+v", tbl)
	}

	// Presence colors are deterministic and spread across distinct actors.
	c1 := PresenceColorForActorID("agent:claude-1")
	c2 := PresenceColorForActorID("agent:codex-2")
	c3 := PresenceColorForActorID("agent:gemini-3")
	unique := map[PresenceColor]struct{}{c1: {}, c2: {}, c3: {}}
	if len(unique) < 2 {
		t.Fatalf("distinct agent IDs should hash across palette colors: %v %v %v", c1, c2, c3)
	}
	if c1 != PresenceColorForActorID("agent:claude-1") {
		t.Fatal("PresenceColorForActorID is not deterministic")
	}
}

func TestOpsCascadeDeleteBoundArrowsAndHistoryCap(t *testing.T) {
	sideE := AnchorE
	sideW := AnchorW
	doc := NewBoardDoc("Cascade")
	a := MakeStickyOrShape("a", 0, 0, ShapeCard, "A", "", FillDefault)
	b := MakeStickyOrShape("b", 300, 0, ShapeCard, "B", "", FillDefault)
	arrow := NewElementRecord("e1", &ArrowElement{
		From:        BoundEndpoint("a", &sideE),
		To:          BoundEndpoint("b", &sideW),
		Curve:       ArrowSmooth,
		Style:       StrokeSolid,
		StartHead:   ArrowHeadNone,
		EndHead:     ArrowHeadArrow,
		StrokeWidth: 1.75,
	})
	doc.Elements = []ElementRecord{a, b, arrow}

	hist := DefaultUndoHistory()
	ApplyCommand(&doc, &hist, BoardCommand{
		Kind: CmdDeleteElements,
		IDs:  []ElementID{"a"},
	}, nil, false)

	if doc.Element("a") != nil {
		t.Fatal("node a should be deleted")
	}
	if doc.Element("e1") != nil {
		t.Fatal("bound arrow e1 must be cascade-deleted")
	}
	if doc.Element("b") == nil {
		t.Fatal("node b must survive")
	}

	step, ok := hist.PopUndo()
	if !ok {
		t.Fatal("expected undo step")
	}
	ApplyHistoryStep(&doc, &step, true, false)
	if doc.Element("a") == nil || doc.Element("e1") == nil {
		t.Fatal("single undo must restore both node a and bound arrow e1")
	}

	// Bounded 200-step undo history cap.
	doc2 := NewBoardDoc("Bounded")
	hist2 := DefaultUndoHistory()
	ApplyCommand(&doc2, &hist2, BoardCommand{
		Kind:     CmdCreateElements,
		Elements: []ElementRecord{MakeStickyOrShape("item", 0, 0, ShapeRect, "Box", "", FillDefault)},
	}, nil, false)
	for i := 0; i < DefaultHistoryLimit+15; i++ {
		ApplyCommand(&doc2, &hist2, BoardCommand{
			Kind:   CmdMoveElements,
			Deltas: []MoveDelta{{ID: "item", Delta: NewVec2(2, 0)}},
		}, nil, false)
	}
	popped := 0
	for {
		if _, ok := hist2.PopUndo(); !ok {
			break
		}
		popped++
	}
	if popped != DefaultHistoryLimit {
		t.Fatalf("expected history cap %d, got %d", DefaultHistoryLimit, popped)
	}

	// Remote delete removes item cleanly.
	removed := ApplyRemoteEntries(&doc2, nil, []string{"elements/item"}, 100)
	if len(removed) != 1 || removed[0] != "item" || len(doc2.Elements) != 0 {
		t.Fatalf("ApplyRemoteEntries delete failed: removed=%v len=%d", removed, len(doc2.Elements))
	}
}

func TestCanvasGuidanceFollowFocusAndHighlight(t *testing.T) {
	doc := NewBoardDoc("Guidance")
	doc.Elements = append(doc.Elements,
		MakeStickyOrShape("c1", 200, 150, ShapeCard, "Card 1", "", FillWater),
		MakeStickyOrShape("c2", 520, 150, ShapeCard, "Card 2", "", FillLeaf),
	)
	p := DefaultPresence()
	p.ID = "agent-1"
	p.Name = "Planner"
	p.X = 300
	p.Y = 200
	zoom := 1.2
	p.Viewport = &PresenceViewport{X: 100, Y: 50, W: 600, H: 400, Zoom: &zoom}
	doc.Presences = append(doc.Presences, p)

	ctrl := NewWhiteboardController(doc)
	ctrl.SetViewportSize(1200, 800)

	var g CanvasGuidance
	g.Follow("agent-1")
	if g.FollowActorID == nil || *g.FollowActorID != "agent-1" {
		t.Fatal("expected following agent-1")
	}
	cam, ok := g.ResolveCamera(ctrl)
	if !ok || math.Abs(cam.Zoom-1.2) > 0.05 {
		t.Fatalf("ResolveCamera follow mismatch: ok=%v cam=%+v", ok, cam)
	}

	g.FocusElement("c1", "Inspect Card 1")
	cam2, ok := g.ResolveCamera(ctrl)
	if !ok || cam2.Zoom <= 0 {
		t.Fatalf("ResolveCamera focus element mismatch: ok=%v cam=%+v", ok, cam2)
	}

	g.FocusRegion(NewRect2(180, 130, 560, 140), "Reviewing lane")
	g.SetHighlights("c1", "c2")
	if len(g.HighlightIDs) != 2 {
		t.Fatalf("expected 2 highlight IDs, got %d", len(g.HighlightIDs))
	}
	effs := g.ApplyGuidance(ctrl, false)
	if len(effs) == 0 {
		t.Fatal("ApplyGuidance should emit effects")
	}
	g.ClearFollow()
	if g.FollowActorID != nil {
		t.Fatal("ClearFollow should clear FollowActorID")
	}
	g.Clear()
	if len(g.HighlightIDs) != 0 || g.FocusRect != nil {
		t.Fatal("Clear should reset guidance")
	}
}

func TestStickersAndTemplatesAllValidAndBilingual(t *testing.T) {
	ClearStickerCache()
	if len(Stickers) < 25 {
		t.Fatalf("expected >=25 built-in stickers, got %d", len(Stickers))
	}
	for _, spec := range Stickers {
		if StickerDrawing(spec.ID) == nil {
			t.Fatalf("sticker %q failed to parse via ui.ParseSVG", spec.ID)
		}
	}
	stats := GetStickerCacheStats()
	if stats.Entries < 25 || stats.Bytes == 0 {
		t.Fatalf("unexpected sticker cache stats: %+v", stats)
	}

	zhCopy := TemplateCopyZh()
	enCopy := TemplateCopyEn()
	for _, kind := range AllTemplateKinds {
		zh := BuildTemplateDoc(kind, &zhCopy)
		en := BuildTemplateDoc(kind, &enCopy)
		if len(zh.Elements) == 0 || len(en.Elements) == 0 {
			t.Fatalf("template %v produced empty elements", kind)
		}
		if _, ok := zh.ContentBounds(); !ok {
			t.Fatalf("template %v ZH missing content bounds", kind)
		}
		if _, ok := en.ContentBounds(); !ok {
			t.Fatalf("template %v EN missing content bounds", kind)
		}
		writes := BuildTemplateWrites(kind, &enCopy)
		if len(writes) < 2 {
			t.Fatalf("BuildTemplateWrites(%v) returned too few writes: %d", kind, len(writes))
		}
	}

	wsEn := BuildTemplateDoc(TemplateWorkshop, &enCopy)
	containers := 0
	for i := range wsEn.Elements {
		if wsEn.Elements[i].IsContainer() {
			containers++
		}
	}
	if containers != 5 {
		t.Fatalf("expected 5 workshop containers, got %d", containers)
	}
	if len(wsEn.Presences) != 3 {
		t.Fatalf("expected 3 workshop presences, got %d", len(wsEn.Presences))
	}
	who1 := wsEn.Element("ws-who-1")
	if who1 == nil || who1.ParentID == nil || *who1.ParentID != "ws-c-who" {
		t.Fatalf("workshop sticky parent mismatch: %+v", who1)
	}
	_ = fmt.Sprint(wsEn.Meta.Title)
}
