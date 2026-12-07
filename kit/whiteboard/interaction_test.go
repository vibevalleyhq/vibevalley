package whiteboard

import (
	"fmt"
	"math"
	"math/rand"
	"slices"
	"testing"
)

func downPrimary(pos Point2) PointerInput {
	return PointerInput{
		ScreenPos: pos,
		Clicks:    1,
		Button:    PointerPrimary,
		Pressure:  0.7,
	}
}

func makePtr(x, y float64, button PointerButton, clicks uint32, mods Modifiers) PointerInput {
	return PointerInput{
		ScreenPos: NewPoint2(x, y),
		Clicks:    clicks,
		Button:    button,
		Modifiers: mods,
		Pressure:  0.6,
	}
}

func assertControllerInvariants(t *testing.T, ctrl *WhiteboardController, stepLabel string) {
	t.Helper()

	existing := make(map[ElementID]struct{}, len(ctrl.Doc.Elements))
	for i := range ctrl.Doc.Elements {
		id := ctrl.Doc.Elements[i].ID
		if _, dup := existing[id]; dup {
			t.Fatalf("[%s] duplicate element id %q in doc", stepLabel, id)
		}
		existing[id] = struct{}{}
	}

	for _, id := range ctrl.Selection {
		if _, ok := existing[id]; !ok {
			t.Fatalf("[%s] selection contains dangling id %q", stepLabel, id)
		}
	}

	if ctrl.Hovered != nil {
		if _, ok := existing[*ctrl.Hovered]; !ok {
			t.Fatalf("[%s] hovered contains dangling id %q", stepLabel, *ctrl.Hovered)
		}
	}

	if !isFinite(ctrl.Camera.PanX) || !isFinite(ctrl.Camera.PanY) || !isFinite(ctrl.Camera.Zoom) {
		t.Fatalf("[%s] non-finite camera: %+v", stepLabel, ctrl.Camera)
	}
	if ctrl.Camera.Zoom < 0.05 || ctrl.Camera.Zoom > 5.0 {
		t.Fatalf("[%s] zoom out of sane bounds: %v", stepLabel, ctrl.Camera.Zoom)
	}

	for i := range ctrl.Doc.Elements {
		el := &ctrl.Doc.Elements[i]
		if !isFinite(el.RotationDeg) {
			t.Fatalf("[%s] non-finite rotation on %q", stepLabel, el.ID)
		}
		var rect Rect2
		if _, isArrow := el.Kind.(*ArrowElement); isArrow {
			rect = el.BBox(ctrl.Lookup)
		} else {
			r, ok := ctrl.Lookup[el.ID]
			if !ok {
				t.Fatalf("[%s] missing lookup rect for %q", stepLabel, el.ID)
			}
			rect = r
		}
		if !isFinite(rect.X) || !isFinite(rect.Y) || !isFinite(rect.W) || !isFinite(rect.H) {
			t.Fatalf("[%s] non-finite rect %+v for %q", stepLabel, rect, el.ID)
		}
	}
}

func TestControllerEndToEndInteractionsHistoryAndConcurrency(t *testing.T) {
	enCopy := TemplateCopyEn()
	ctrl := NewWhiteboardController(BuildTemplateDoc(TemplateArchitecture, &enCopy))
	ctrl.SetViewportSize(1200, 760)

	// Wheel & pinch zoom keep pointer anchor stable.
	zoomBefore := ctrl.Camera.Zoom
	_ = ctrl.HandleWheel(NewPoint2(500, 320), 0, -50, true, Modifiers{Accel: true})
	if ctrl.Camera.Zoom <= zoomBefore {
		t.Fatalf("expected zoom in: before=%v after=%v", zoomBefore, ctrl.Camera.Zoom)
	}
	zoomMid := ctrl.Camera.Zoom
	_ = ctrl.HandlePinch(NewPoint2(500, 320), 0.25)
	if ctrl.Camera.Zoom <= zoomMid {
		t.Fatalf("expected pinch zoom in: mid=%v after=%v", zoomMid, ctrl.Camera.Zoom)
	}
	_ = ctrl.RunAction(BoardAction{Kind: ActionResetZoom})
	if math.Abs(ctrl.Camera.Zoom-1.0) > 1e-6 {
		t.Fatalf("expected ResetZoom -> 1.0, got %v", ctrl.Camera.Zoom)
	}

	// Directional marquee: L->R (Contain) vs R->L (Intersect).
	nUI := ctrl.Lookup["n-ui"]
	pTL := ctrl.Camera.WorldToScreen(NewPoint2(nUI.X-10, nUI.Y-10))
	pMid := ctrl.Camera.WorldToScreen(nUI.Center())
	pBR := ctrl.Camera.WorldToScreen(NewPoint2(nUI.Right()+10, nUI.Bottom()+10))

	ctrl.HandlePointerDown(downPrimary(pTL))
	ctrl.HandlePointerMove(downPrimary(pMid))
	ctrl.HandlePointerUp(downPrimary(pMid))
	if slices.Contains(ctrl.Selection, ElementID("n-ui")) {
		t.Fatal("partial L->R marquee (Contain) should NOT select n-ui")
	}

	ctrl.HandlePointerDown(downPrimary(pBR))
	ctrl.HandlePointerMove(downPrimary(pMid))
	ctrl.HandlePointerUp(downPrimary(pMid))
	if !slices.Contains(ctrl.Selection, ElementID("n-ui")) {
		t.Fatal("partial R->L marquee (Intersect) MUST select n-ui")
	}

	ctrl.HandlePointerDown(downPrimary(pTL))
	ctrl.HandlePointerMove(downPrimary(pBR))
	ctrl.HandlePointerUp(downPrimary(pBR))
	if !slices.Contains(ctrl.Selection, ElementID("n-ui")) {
		t.Fatal("full L->R marquee MUST select n-ui")
	}

	// Drag with snap + Undo coalescing.
	startRect := ctrl.Lookup["n-ui"]
	startScreen := ctrl.Camera.WorldToScreen(startRect.Center())
	ctrl.HandlePointerDown(downPrimary(startScreen))
	ctrl.HandlePointerMove(downPrimary(NewPoint2(startScreen.X+12, startScreen.Y)))
	ctrl.HandlePointerMove(downPrimary(NewPoint2(startScreen.X+28, startScreen.Y)))
	moveEffects := ctrl.HandlePointerUp(downPrimary(NewPoint2(startScreen.X+42, startScreen.Y)))
	hasFlush := false
	for _, eff := range moveEffects {
		if eff.Kind == EffectFlushBatch && len(eff.Writes) > 0 {
			hasFlush = true
		}
	}
	if !hasFlush {
		t.Fatal("expected FlushBatch on pointer up after drag")
	}
	movedRect := ctrl.Lookup["n-ui"]
	if movedRect.X <= startRect.X+20 {
		t.Fatalf("expected moved x > %v, got %v", startRect.X+20, movedRect.X)
	}

	// 8-handle resize with Alt (from center) & Shift (aspect lock).
	ctrl.Selection = []ElementID{"n-ui"}
	seHandle := ctrl.Camera.WorldToScreen(NewPoint2(movedRect.Right(), movedRect.Bottom()))
	ctrl.HandlePointerDown(makePtr(seHandle.X, seHandle.Y, PointerPrimary, 1, Modifiers{Shift: true, Alt: true}))
	ctrl.HandlePointerMove(makePtr(seHandle.X+30, seHandle.Y+40, PointerPrimary, 1, Modifiers{Shift: true, Alt: true}))
	ctrl.HandlePointerUp(downPrimary(NewPoint2(seHandle.X+30, seHandle.Y+40)))
	resizedRect := ctrl.Lookup["n-ui"]
	if resizedRect.W <= movedRect.W {
		t.Fatalf("expected resized W > %v, got %v", movedRect.W, resizedRect.W)
	}
	if math.Abs((resizedRect.W/resizedRect.H)-(movedRect.W/movedRect.H)) >= 0.05 {
		t.Fatalf("aspect ratio not locked during Shift resize: before=%v after=%v", movedRect.W/movedRect.H, resizedRect.W/resizedRect.H)
	}

	// Rotation handle with Shift snaps to 15-degree increments.
	rotPos := ctrl.Camera.WorldToScreen(NewPoint2(resizedRect.Center().X, resizedRect.Y-26.0/ctrl.Camera.Zoom))
	ctrl.HandlePointerDown(downPrimary(rotPos))
	rotDrag := ctrl.Camera.WorldToScreen(NewPoint2(resizedRect.Right()+40, resizedRect.Center().Y))
	ctrl.HandlePointerMove(makePtr(rotDrag.X, rotDrag.Y, PointerPrimary, 1, Modifiers{Shift: true}))
	ctrl.HandlePointerUp(downPrimary(rotPos))
	rotDeg := ctrl.Doc.Element("n-ui").RotationDeg
	if math.Abs(math.Mod(rotDeg, 15.0)) >= 1e-4 {
		t.Fatalf("Shift rotation should snap to 15 deg, got %v", rotDeg)
	}

	// Container drag moves child elements with it.
	zCoreRect := ctrl.Lookup["z-core"]
	nEngBefore := ctrl.Lookup["n-eng"]
	headerPt := ctrl.Camera.WorldToScreen(NewPoint2(zCoreRect.X+40, zCoreRect.Y+14))
	ctrl.HandlePointerDown(downPrimary(headerPt))
	ctrl.HandlePointerMove(downPrimary(NewPoint2(headerPt.X+40, headerPt.Y+20)))
	ctrl.HandlePointerUp(downPrimary(NewPoint2(headerPt.X+40, headerPt.Y+20)))
	nEngAfter := ctrl.Lookup["n-eng"]
	if math.Abs(nEngAfter.X-nEngBefore.X-40) >= 12 {
		t.Fatalf("child n-eng did not move with container z-core: before=%v after=%v", nEngBefore.X, nEngAfter.X)
	}

	// Arrow tool bound to anchor ports.
	ctrl.SetTool(ArrowTool())
	srvRect := ctrl.Lookup["n-srv"]
	dbRect := ctrl.Lookup["n-db"]
	fromPt := ctrl.Camera.WorldToScreen(NewPoint2(srvRect.X+4, srvRect.Center().Y))
	toPt := ctrl.Camera.WorldToScreen(NewPoint2(dbRect.X+4, dbRect.Center().Y))
	ctrl.HandlePointerDown(downPrimary(fromPt))
	ctrl.HandlePointerMove(downPrimary(toPt))
	ctrl.HandlePointerUp(downPrimary(toPt))
	boundArrows := 0
	for i := range ctrl.Doc.Elements {
		if arr, ok := ctrl.Doc.Elements[i].Kind.(*ArrowElement); ok {
			if arr.From.Bound && arr.From.ID == "n-srv" && arr.To.Bound && arr.To.ID == "n-db" {
				boundArrows++
			}
		}
	}
	if boundArrows != 2 {
		t.Fatalf("expected 2 bound arrows between n-srv and n-db, got %d", boundArrows)
	}

	// Inline edit commit.
	editEff := ctrl.CommitInlineEdit("n-srv", "Updated Service", "SSE live", nil)
	if len(editEff) == 0 || ctrl.Doc.Element("n-srv").PrimaryLabel() != "Updated Service" {
		t.Fatal("CommitInlineEdit did not update n-srv")
	}

	// Duplicate selection remaps bound arrow endpoints to duplicated copies.
	ctrl.Selection = []ElementID{"n-srv", "n-db", "e-3"}
	_ = ctrl.RunAction(BoardAction{Kind: ActionDuplicateSelection})
	if len(ctrl.Selection) != 3 {
		t.Fatalf("expected 3 duplicated ids, got %v", ctrl.Selection)
	}
	dupArrow, ok := ctrl.Doc.Element(ctrl.Selection[2]).Kind.(*ArrowElement)
	if !ok {
		t.Fatalf("expected duplicated arrow at index 2, got %T", ctrl.Doc.Element(ctrl.Selection[2]).Kind)
	}
	if !dupArrow.From.Bound || dupArrow.From.ID != ctrl.Selection[0] ||
		!dupArrow.To.Bound || dupArrow.To.ID != ctrl.Selection[1] {
		t.Fatalf("duplicated arrow endpoints not remapped: from=%+v to=%+v", dupArrow.From, dupArrow.To)
	}

	// Pen draw + eraser sweep.
	ctrl.SetTool(PenTool())
	ctrl.HandlePointerDown(downPrimary(NewPoint2(120, 500)))
	ctrl.HandlePointerMove(downPrimary(NewPoint2(220, 510)))
	ctrl.HandlePointerMove(downPrimary(NewPoint2(320, 505)))
	ctrl.HandlePointerUp(downPrimary(NewPoint2(320, 505)))
	hasPath := func() bool {
		for i := range ctrl.Doc.Elements {
			if _, ok := ctrl.Doc.Elements[i].Kind.(*PathElement); ok {
				return true
			}
		}
		return false
	}
	if !hasPath() {
		t.Fatal("expected PathElement after pen stroke")
	}

	ctrl.SetTool(EraserTool())
	ctrl.HandlePointerDown(downPrimary(NewPoint2(220, 510)))
	ctrl.HandlePointerUp(downPrimary(NewPoint2(220, 510)))
	if hasPath() {
		t.Fatal("expected Eraser to remove PathElement")
	}

	// Simulate remote rev bump on n-ui before undoing so Undo preserves live rev.
	remoteUI := ctrl.Doc.Element("n-ui").Clone()
	remoteUI.Rev = 77
	wRemote := EncodeElementWrite(&remoteUI, false)
	ctrl.ApplyRemoteDelta([]WhiteboardEntry{makeTestEntry(wRemote.Path, 77, *wRemote.Value)}, nil, 99)

	for ctrl.History.CanUndo() {
		undoEff := ctrl.RunAction(BoardAction{Kind: ActionUndo})
		foundFlush := false
		for _, e := range undoEff {
			if e.Kind == EffectFlushBatch {
				foundFlush = true
			}
		}
		if !foundFlush {
			t.Fatal("Undo must emit FlushBatch")
		}
	}
	if ctrl.Doc.Element("n-ui").Rev != 77 {
		t.Fatalf("expected live rev 77 preserved across undo, got %d", ctrl.Doc.Element("n-ui").Rev)
	}
	redoEff := ctrl.RunAction(BoardAction{Kind: ActionRedo})
	if len(redoEff) == 0 {
		t.Fatal("Redo should emit effects")
	}
}

func TestPresenceInterpolationFollowAndManualExit(t *testing.T) {
	ctrl := NewWhiteboardController(NewBoardDoc("Collab"))
	ctrl.SetViewportSize(1200, 760)
	ctrl.SmoothAnimations = true

	initial := DecodePresencesJSON(`[{"id":"p1","name":"Planner","color":"coral","x":100,"y":100,"status":"规划中"}]`)
	ctrl.ApplyLivePresences(nil, initial)
	if ctrl.NeedsAnimation() {
		t.Fatal("first presence spawn must not spin idle animation")
	}

	moved := DecodePresencesJSON(`[{"id":"p1","name":"Planner","color":"coral","x":400,"y":280,"status":"规划中"}]`)
	ctrl.ApplyLivePresences(nil, moved)
	if !ctrl.NeedsAnimation() {
		t.Fatal("presence move should start glide animation")
	}

	step1 := ctrl.StepAnimations(0.016, false)
	if !step1.PresenceMoved || step1.CameraMoved {
		t.Fatalf("unexpected step1: %+v", step1)
	}
	midPose := ctrl.DisplayedPose(&ctrl.Doc.Presences[0])
	if midPose.X <= 100 || midPose.X >= 400 || midPose.Y <= 100 || midPose.Y >= 280 {
		t.Fatalf("cursor should interpolate smoothly, got %+v", midPose)
	}

	for i := 0; i < 80 && ctrl.NeedsAnimation(); i++ {
		ctrl.StepAnimations(0.016, false)
	}
	if ctrl.NeedsAnimation() {
		t.Fatal("cursor animation must settle with zero idle spins")
	}
	finalPose := ctrl.DisplayedPose(&ctrl.Doc.Presences[0])
	if math.Abs(finalPose.X-400) > 1e-6 || math.Abs(finalPose.Y-280) > 1e-6 {
		t.Fatalf("final pose mismatch: %+v", finalPose)
	}

	// Reduced-motion snaps immediately.
	moved2 := DecodePresencesJSON(`[{"id":"p1","name":"Planner","color":"coral","x":900,"y":600}]`)
	ctrl.ApplyLivePresences(nil, moved2)
	snapRes := ctrl.StepAnimations(0.016, true)
	if !snapRes.PresenceMoved || snapRes.StillAnimating {
		t.Fatalf("instant snap failed: %+v", snapRes)
	}
	if math.Abs(ctrl.DisplayedPose(&ctrl.Doc.Presences[0]).X-900) > 1e-6 {
		t.Fatal("instant snap did not reach target X=900")
	}

	// Follow mode tracks viewport and exits on pan / wheel / reset / escape / peer offline.
	withVP := DecodePresencesJSON(`[{"id":"p1","name":"Planner","color":"coral","x":1200,"y":800,"viewport":{"x":900,"y":600,"w":600,"h":400,"zoom":1.4}}]`)
	ctrl.ApplyLivePresences(nil, withVP)
	p1 := "p1"
	followEffs := ctrl.RunAction(BoardAction{Kind: ActionFollowActor, Actor: &p1})
	if ctrl.FollowActor == nil || *ctrl.FollowActor != "p1" {
		t.Fatalf("expected FollowActor=p1, got %v", ctrl.FollowActor)
	}
	hasFollowChanged := func(effs []ControllerEffect, want *string) bool {
		for _, e := range effs {
			if e.Kind == EffectFollowChanged {
				if want == nil && e.Follow == nil {
					return true
				}
				if want != nil && e.Follow != nil && *want == *e.Follow {
					return true
				}
			}
		}
		return false
	}
	if !hasFollowChanged(followEffs, &p1) || !ctrl.NeedsAnimation() {
		t.Fatal("smooth follow should emit FollowChanged and queue camera interpolation")
	}

	for i := 0; i < 100 && ctrl.NeedsAnimation(); i++ {
		ctrl.StepAnimations(0.016, false)
	}
	if ctrl.NeedsAnimation() {
		t.Fatal("camera follow did not settle")
	}
	vis := ctrl.Camera.VisibleWorldRect(1200, 760)
	if math.Abs(vis.Center().X-1200) >= 2.0 || math.Abs(vis.Center().Y-800) >= 2.0 || math.Abs(ctrl.Camera.Zoom-1.4) >= 0.05 {
		t.Fatalf("camera did not center on followed viewport: center=%+v zoom=%v", vis.Center(), ctrl.Camera.Zoom)
	}

	// Manual pan exits follow.
	panEffs := ctrl.HandlePointerDown(makePtr(300, 300, PointerMiddle, 1, Modifiers{}))
	if ctrl.FollowActor != nil || !hasFollowChanged(panEffs, nil) {
		t.Fatal("manual pan must exit Follow mode")
	}
	ctrl.HandlePointerUp(makePtr(340, 300, PointerMiddle, 1, Modifiers{}))

	// Wheel exits follow.
	ctrl.RunAction(BoardAction{Kind: ActionFollowActor, Actor: &p1})
	wheelEffs := ctrl.HandleWheel(NewPoint2(400, 300), 10, 0, true, Modifiers{})
	if ctrl.FollowActor != nil || !hasFollowChanged(wheelEffs, nil) {
		t.Fatal("wheel must exit Follow mode")
	}

	// ResetZoom exits follow.
	ctrl.RunAction(BoardAction{Kind: ActionFollowActor, Actor: &p1})
	resetEffs := ctrl.RunAction(BoardAction{Kind: ActionResetZoom})
	if ctrl.FollowActor != nil || !hasFollowChanged(resetEffs, nil) || math.Abs(ctrl.Camera.Zoom-1.0) > 1e-6 {
		t.Fatal("ResetZoom must exit Follow mode")
	}

	// Escape exits follow.
	ctrl.RunAction(BoardAction{Kind: ActionFollowActor, Actor: &p1})
	escEffs := ctrl.HandleKeyDown("Escape", Modifiers{})
	if ctrl.FollowActor != nil || !hasFollowChanged(escEffs, nil) {
		t.Fatal("Escape must exit Follow mode")
	}

	// Peer going offline exits follow.
	ctrl.RunAction(BoardAction{Kind: ActionFollowActor, Actor: &p1})
	goneEffs := ctrl.ApplyLivePresences(nil, nil)
	if ctrl.FollowActor != nil || !hasFollowChanged(goneEffs, nil) {
		t.Fatal("offline peer must auto-exit Follow mode")
	}
}

func TestWheelZoomScalesLineDeltasAndIgnoresZeroDeltas(t *testing.T) {
	enCopy := TemplateCopyEn()
	ctrl := NewWhiteboardController(BuildTemplateDoc(TemplateArchitecture, &enCopy))
	ctrl.SetViewportSize(1200, 760)
	peer := "peer-1"
	ctrl.FollowActor = &peer
	initialCam := ctrl.Camera

	if effs := ctrl.HandleWheel(NewPoint2(600, 380), 0, 0, true, Modifiers{Accel: true}); len(effs) != 0 || ctrl.Camera != initialCam || ctrl.FollowActor == nil {
		t.Fatal("zero wheel delta must be a complete no-op")
	}
	if effs := ctrl.HandlePinch(NewPoint2(600, 380), 0); len(effs) != 0 || ctrl.Camera != initialCam || ctrl.FollowActor == nil {
		t.Fatal("zero pinch delta must be a complete no-op")
	}

	cursor := NewPoint2(500, 320)
	preciseCtrl := NewWhiteboardController(BuildTemplateDoc(TemplateArchitecture, &enCopy))
	preciseCtrl.SetViewportSize(1200, 760)
	accel := Modifiers{Accel: true}
	_ = ctrl.HandleWheel(cursor, 0, -3.0, false, accel)
	_ = preciseCtrl.HandleWheel(cursor, 0, -66.0, true, accel)
	if ctrl.Camera.Zoom <= initialCam.Zoom*1.25 {
		t.Fatalf("line-delta wheel zoom should zoom visibly: before=%v after=%v", initialCam.Zoom, ctrl.Camera.Zoom)
	}
	if math.Abs(ctrl.Camera.Zoom-preciseCtrl.Camera.Zoom) >= 1e-6 {
		t.Fatalf("line-delta (-3.0) must match precise (-66.0): line=%v precise=%v", ctrl.Camera.Zoom, preciseCtrl.Camera.Zoom)
	}
}

func TestRegressionsCreateInlineEnterZoomRemoteRefitAndQuickAdd(t *testing.T) {
	// 1. Creating Text / Card / Sticky / Callout opens inline editor; plain Rect does not.
	ctrl := NewWhiteboardController(NewBoardDoc("Create Inline"))
	ctrl.SetViewportSize(1200, 760)
	for idx, tool := range []Tool{CardTool(), TextTool(), StickyTool(), CalloutTool()} {
		ctrl.SetTool(tool)
		pos := downPrimary(NewPoint2(200+float64(idx)*120, 240))
		ctrl.HandlePointerDown(pos)
		effs := ctrl.HandlePointerUp(pos)
		if ctrl.Tool.Kind != ToolSelect {
			t.Fatalf("expected tool reset to Select for %v", tool.Kind)
		}
		opened := false
		for _, e := range effs {
			if e.Kind == EffectOpenInlineEditor && e.Inline != nil && ctrl.Doc.Element(e.Inline.ID) != nil {
				opened = true
			}
		}
		if !opened {
			t.Fatalf("creating %v must emit OpenInlineEditor", tool.Kind)
		}
	}
	ctrl.SetTool(ShapeTool(ShapeRect))
	ctrl.HandlePointerDown(downPrimary(NewPoint2(400, 420)))
	rectEffs := ctrl.HandlePointerUp(downPrimary(NewPoint2(520, 500)))
	for _, e := range rectEffs {
		if e.Kind == EffectOpenInlineEditor {
			t.Fatal("plain Rect creation must not auto-open inline editor")
		}
	}

	// 2. Enter starts inline edit & ZoomBy is proportional + GPUI bare arrow keys nudge.
	doc := NewBoardDoc("Keys")
	doc.Elements = append(doc.Elements, MakeStickyOrShape("n1", 100, 100, ShapeCard, "Hello", "", FillDefault))
	kctrl := NewWhiteboardController(doc)
	kctrl.Selection = []ElementID{"n1"}
	enterEffs := kctrl.HandleKeyDown("enter", Modifiers{})
	openedN1 := false
	for _, e := range enterEffs {
		if e.Kind == EffectOpenInlineEditor && e.Inline != nil && e.Inline.ID == "n1" {
			openedN1 = true
		}
	}
	if !openedN1 {
		t.Fatal("Enter on single selected card should start inline edit")
	}

	kctrl.Camera.Zoom = 0.25
	kctrl.RunAction(BoardAction{Kind: ActionZoomBy, ZoomDelta: -0.25})
	if math.Abs(kctrl.Camera.Zoom-0.20) >= 0.005 {
		t.Fatalf("proportional zoom out from 0.25 should be 0.20, got %v", kctrl.Camera.Zoom)
	}
	kctrl.RunAction(BoardAction{Kind: ActionZoomBy, ZoomDelta: 0.25})
	if math.Abs(kctrl.Camera.Zoom-0.25) >= 0.005 {
		t.Fatalf("proportional zoom in back to 0.25 failed, got %v", kctrl.Camera.Zoom)
	}

	kctrl.HandleKeyDown("right", Modifiers{})
	kctrl.HandleKeyDown("down", Modifiers{Shift: true})
	kctrl.HandleKeyDown("left", Modifiers{})
	kctrl.HandleKeyDown("up", Modifiers{})
	r := kctrl.Lookup["n1"]
	if r.X != 100 || r.Y != 109 {
		t.Fatalf("expected bare arrow nudge to (100,109), got (%v,%v)", r.X, r.Y)
	}

	// 3. Remote delta refits untouched camera, respects user-moved camera.
	initDoc := NewBoardDoc("Delta AutoFit")
	initDoc.Elements = append(initDoc.Elements,
		MakeStickyOrShape("c1", 48, 40, ShapeCard, "c1", "", FillWater),
		MakeStickyOrShape("c2", 340, 40, ShapeCard, "c2", "", FillWater),
	)
	dctrl := NewWhiteboardController(initDoc)
	dctrl.SetViewportSize(900, 620)
	camInitial := dctrl.Camera
	c3 := MakeStickyOrShape("c3", 48, 360, ShapeCard, "c3", "", FillWater)
	w3 := EncodeElementWrite(&c3, false)
	deltaEffs := dctrl.ApplyRemoteDelta([]WhiteboardEntry{makeTestEntry(w3.Path, 2, *w3.Value)}, nil, 2)
	if dctrl.Camera == camInitial || len(deltaEffs) == 0 {
		t.Fatal("untouched camera should refit when remote delta expands bounds")
	}
	dctrl.MarkUserMovedCamera()
	camLocked := dctrl.Camera
	c4 := MakeStickyOrShape("c4", 48, 720, ShapeCard, "c4", "", FillWater)
	w4 := EncodeElementWrite(&c4, false)
	lockedEffs := dctrl.ApplyRemoteDelta([]WhiteboardEntry{makeTestEntry(w4.Path, 3, *w4.Value)}, nil, 3)
	if dctrl.Camera != camLocked {
		t.Fatal("remote delta must not override user-moved camera")
	}
	for _, e := range lockedEffs {
		if e.Kind == EffectViewportChanged {
			t.Fatal("user-moved camera should not emit ViewportChanged on remote delta")
		}
	}

	// 4. Anchor port click quick-adds connected sibling node.
	qdoc := NewBoardDoc("QuickAdd")
	qdoc.Elements = append(qdoc.Elements, MakeStickyOrShape("n1", 100, 120, ShapeCard, "Step 1", "", FillWater))
	qctrl := NewWhiteboardController(qdoc)
	qctrl.SetViewportSize(1200, 800)
	qctrl.Camera = Camera{PanX: 0, PanY: 0, Zoom: 1.0}
	qctrl.Selection = []ElementID{"n1"}
	srcRect := qctrl.Lookup["n1"]
	eastWorld := AnchorPortPos(srcRect, AnchorE, 14)
	eastScreen := qctrl.Camera.WorldToScreen(eastWorld)
	qctrl.HandlePointerDown(downPrimary(eastScreen))
	qEffs := qctrl.HandlePointerUp(downPrimary(eastScreen))
	if len(qctrl.Doc.Elements) != 3 {
		t.Fatalf("expected 3 elements (source + sibling + arrow), got %d", len(qctrl.Doc.Elements))
	}
	hasInline := false
	for _, e := range qEffs {
		if e.Kind == EffectOpenInlineEditor {
			hasInline = true
		}
	}
	if !hasInline || len(qctrl.Selection) == 0 || qctrl.Selection[0] == "n1" {
		t.Fatalf("quick-add should select new sibling and open inline editor: sel=%v", qctrl.Selection)
	}
	newRect := qctrl.Lookup[qctrl.Selection[0]]
	if newRect.X <= srcRect.Right() {
		t.Fatalf("east anchor click must spawn sibling to the right: srcRight=%v newX=%v", srcRect.Right(), newRect.X)
	}
}

func TestAnimationsStaggerStrokeRevealPresenceGlideAndReduceMotion(t *testing.T) {
	if EaseOutCubic(0) != 0 || EaseOutCubic(1) != 1 || EaseOutSpring(0) != 0 || EaseOutSpring(1) != 1 {
		t.Fatal("easing boundary values mismatch")
	}
	if EaseOutSpring(0.65) <= 1.0 {
		t.Fatal("EaseOutSpring(0.65) should gently overshoot 1.0")
	}

	// Initial load triggers zero animations; full snapshot clears pending animations.
	initDoc := NewBoardDoc("Existing")
	initDoc.Elements = append(initDoc.Elements, MakeStickyOrShape("s1", 40, 40, ShapeCard, "s1", "", FillWater))
	ctrl := NewWhiteboardController(initDoc.Clone())
	ctrl.SmoothAnimations = true
	if len(ctrl.ElementAppear) != 0 || ctrl.NeedsAnimation() {
		t.Fatal("initial load must trigger zero animations")
	}
	s3 := MakeStickyOrShape("s3", 520, 40, ShapeCard, "s3", "", FillWater)
	w3 := EncodeElementWrite(&s3, false)
	ctrl.ApplyRemoteDelta([]WhiteboardEntry{makeTestEntry(w3.Path, 2, *w3.Value)}, nil, 2)
	if !ctrl.NeedsAnimation() {
		t.Fatal("remote delta should start pop-in animation")
	}
	ctrl.ApplyRemoteSnapshot(initDoc)
	if len(ctrl.ElementAppear) != 0 || ctrl.NeedsAnimation() {
		t.Fatal("full snapshot reload must clear pending animations")
	}

	// Small batch stagger & large batch cap.
	stagger := NewWhiteboardController(NewBoardDoc("Stagger"))
	stagger.SmoothAnimations = true
	var entries []WhiteboardEntry
	for idx, id := range []string{"a", "b", "c"} {
		el := MakeStickyOrShape(id, float64(idx)*220, 0, ShapeCard, id, "", FillWater)
		w := EncodeElementWrite(&el, false)
		entries = append(entries, makeTestEntry(w.Path, 1, *w.Value))
	}
	stagger.ApplyRemoteDelta(entries, nil, 1)
	if len(stagger.ElementAppear) != 3 ||
		math.Abs(float64(stagger.ElementAppear["a"].DelaySecs-0)) > 1e-5 ||
		math.Abs(float64(stagger.ElementAppear["b"].DelaySecs-0.095)) > 1e-5 ||
		math.Abs(float64(stagger.ElementAppear["c"].DelaySecs-0.19)) > 1e-5 {
		t.Fatalf("unexpected stagger delays: %+v", stagger.ElementAppear)
	}
	s1 := stagger.StepAnimations(0.05, false)
	if !s1.PresenceMoved || !s1.StillAnimating || stagger.ElementAppear["a"].Progress <= 0 || stagger.ElementAppear["b"].Progress != 0 {
		t.Fatalf("unexpected mid-stagger state: %+v %+v", s1, stagger.ElementAppear)
	}

	big := NewWhiteboardController(NewBoardDoc("Big"))
	big.SmoothAnimations = true
	var many []WhiteboardEntry
	for i := 0; i < 20; i++ {
		el := MakeStickyOrShape(fmt.Sprintf("n%d", i), float64(i)*20, 0, ShapeCard, "x", "", FillWater)
		w := EncodeElementWrite(&el, false)
		many = append(many, makeTestEntry(w.Path, 1, *w.Value))
	}
	big.ApplyRemoteDelta(many, nil, 1)
	maxDelay := float32(0)
	maxFinish := float32(0)
	for _, st := range big.ElementAppear {
		if st.DelaySecs > maxDelay {
			maxDelay = st.DelaySecs
		}
		if st.DelaySecs+st.DurationSecs > maxFinish {
			maxFinish = st.DelaySecs + st.DurationSecs
		}
	}
	if maxDelay > maxStaggerSpanSecs+1e-4 || maxFinish > 1.50 {
		t.Fatalf("large batch stagger exceeded cap: delay=%v finish=%v", maxDelay, maxFinish)
	}
	for i := 0; i < 30; i++ {
		big.StepAnimations(0.05, false)
	}
	if len(big.ElementAppear) != 0 || big.NeedsAnimation() {
		t.Fatal("large batch did not settle within 1500ms")
	}

	// Arrow & Path use 440ms strokeRevealDurationSec.
	flow := NewWhiteboardController(NewBoardDoc("Flow"))
	flow.SmoothAnimations = true
	arr := NewElementRecord("arr1", &ArrowElement{
		From: FreeEndpoint(NewPoint2(40, 80)), To: FreeEndpoint(NewPoint2(260, 80)),
		Curve: ArrowStraight, Style: StrokeSolid, EndHead: ArrowHeadArrow, StrokeWidth: 2,
	})
	pth := NewElementRecord("ink1", &PathElement{
		Points: []StrokePoint{NewStrokePoint(40, 140, 0.7), NewStrokePoint(220, 140, 0.7)},
		Stroke: "#a83a2c", StrokeWidth: 3, Mode: InkPen,
	})
	wa := EncodeElementWrite(&arr, false)
	wp := EncodeElementWrite(&pth, false)
	flow.ApplyRemoteDelta([]WhiteboardEntry{makeTestEntry(wa.Path, 1, *wa.Value), makeTestEntry(wp.Path, 1, *wp.Value)}, nil, 1)
	if math.Abs(float64(flow.ElementAppear["arr1"].DurationSecs-strokeRevealDurationSec)) > 1e-5 ||
		math.Abs(float64(flow.ElementAppear["ink1"].DurationSecs-strokeRevealDurationSec)) > 1e-5 {
		t.Fatalf("expected 440ms stroke reveal duration: %+v", flow.ElementAppear)
	}

	// Reduce motion bypasses all animations immediately.
	reduced := NewWhiteboardController(NewBoardDoc("Reduced"))
	reduced.SmoothAnimations = false
	elR := MakeStickyOrShape("s1", 20, 20, ShapeCard, "r", "", FillWater)
	wR := EncodeElementWrite(&elR, false)
	reduced.ApplyRemoteDelta([]WhiteboardEntry{makeTestEntry(wR.Path, 1, *wR.Value)}, nil, 1)
	if len(reduced.ElementAppear) != 0 || reduced.NeedsAnimation() {
		t.Fatal("reduce motion must bypass entrance animations")
	}
}

func TestStateMachineFullTransitionCoverageAndUXRegressions(t *testing.T) {
	ctrl := NewWhiteboardController(DefaultBoardDoc())
	ctrl.SetViewportSize(1200, 800)
	modesSeen := map[string]bool{}
	record := func(step string) {
		modesSeen[ctrl.Mode.Name()] = true
		assertControllerInvariants(t, ctrl, step)
	}
	runDown := func(label string, in PointerInput) {
		modesSeen[ctrl.Mode.Name()] = true
		ctrl.HandlePointerDown(in)
		record(label)
	}
	runMove := func(label string, in PointerInput) {
		modesSeen[ctrl.Mode.Name()] = true
		ctrl.HandlePointerMove(in)
		record(label)
	}
	runUp := func(label string, in PointerInput) {
		modesSeen[ctrl.Mode.Name()] = true
		ctrl.HandlePointerUp(in)
		record(label)
	}

	// 1. DrawingBox across Shape/Sticky/Card/Text/Container/Timeline/Table
	boxDraws := []struct {
		tool           Tool
		x0, y0, x1, y1 float64
	}{
		{ShapeTool(ShapeRect), 120, 120, 280, 220},
		{StickyTool(), 340, 120, 560, 260},
		{CardTool(), 620, 120, 840, 260},
		{TextTool(), 120, 300, 360, 344},
		{ContainerTool(), 100, 380, 500, 620},
		{TimelineTool(), 560, 420, 1120, 500},
		{TableTool(), 560, 560, 920, 720},
	}
	for _, d := range boxDraws {
		ctrl.SetTool(d.tool)
		runDown("draw-down", makePtr(d.x0, d.y0, PointerPrimary, 1, Modifiers{}))
		if ctrl.Mode.Name() != "drawing_box" {
			t.Fatalf("expected drawing_box, got %s", ctrl.Mode.Name())
		}
		runMove("draw-move", makePtr(d.x1, d.y1, PointerPrimary, 1, Modifiers{}))
		runUp("draw-up", makePtr(d.x1, d.y1, PointerPrimary, 1, Modifiers{}))
	}

	var stickyID ElementID
	for i := range ctrl.Doc.Elements {
		if sh, ok := ctrl.Doc.Elements[i].Kind.(*ShapeElement); ok && sh.Shape == ShapeSticky {
			stickyID = ctrl.Doc.Elements[i].ID
			break
		}
	}
	stickyRect := ctrl.Lookup[stickyID]
	if stickyRect.W < 219 {
		t.Fatalf("dragged sticky width should match drag box (>=219), got %v", stickyRect.W)
	}

	// 2. Sticker click
	ctrl.SetTool(StickerTool("rocket"))
	runDown("sticker-down", makePtr(960, 160, PointerPrimary, 1, Modifiers{}))
	runUp("sticker-up", makePtr(960, 160, PointerPrimary, 1, Modifiers{}))

	// 3. Pen & Highlighter (DrawingInk) + Eraser (Erasing)
	ctrl.SetTool(PenTool())
	runDown("pen-down", makePtr(200, 700, PointerPrimary, 1, Modifiers{}))
	if ctrl.Mode.Name() != "drawing_ink" {
		t.Fatalf("expected drawing_ink, got %s", ctrl.Mode.Name())
	}
	runMove("pen-move", makePtr(260, 710, PointerPrimary, 1, Modifiers{}))
	runUp("pen-up", makePtr(320, 700, PointerPrimary, 1, Modifiers{}))

	ctrl.SetTool(HighlighterTool())
	runDown("hi-down", makePtr(200, 730, PointerPrimary, 1, Modifiers{}))
	runMove("hi-move", makePtr(280, 730, PointerPrimary, 1, Modifiers{}))
	runUp("hi-up", makePtr(320, 730, PointerPrimary, 1, Modifiers{}))

	ctrl.SetTool(EraserTool())
	runDown("era-down", makePtr(240, 705, PointerPrimary, 1, Modifiers{}))
	if ctrl.Mode.Name() != "erasing" {
		t.Fatalf("expected erasing, got %s", ctrl.Mode.Name())
	}
	runMove("era-move", makePtr(280, 705, PointerPrimary, 1, Modifiers{}))
	runUp("era-up", makePtr(280, 705, PointerPrimary, 1, Modifiers{}))

	// 4. ConnectingArrow + DraggingArrowEndpoint
	rectID := ctrl.Doc.Elements[0].ID
	rectBox := ctrl.Lookup[rectID]
	ctrl.SetTool(ArrowTool())
	runDown("arrow-down", makePtr(rectBox.Right(), rectBox.Center().Y, PointerPrimary, 1, Modifiers{}))
	if ctrl.Mode.Name() != "connecting_arrow" {
		t.Fatalf("expected connecting_arrow, got %s", ctrl.Mode.Name())
	}
	runMove("arrow-move", makePtr(stickyRect.X, stickyRect.Center().Y, PointerPrimary, 1, Modifiers{}))
	runUp("arrow-up", makePtr(stickyRect.X, stickyRect.Center().Y, PointerPrimary, 1, Modifiers{}))
	arrowID := ctrl.Selection[0]

	ctrl.SetTool(SelectTool())
	ctrl.Selection = []ElementID{arrowID}
	runDown("arrow-ep-down", makePtr(stickyRect.X, stickyRect.Center().Y, PointerPrimary, 1, Modifiers{}))
	if ctrl.Mode.Name() != "dragging_arrow_endpoint" {
		t.Fatalf("expected dragging_arrow_endpoint, got %s", ctrl.Mode.Name())
	}
	runMove("arrow-ep-move", makePtr(stickyRect.X+15, stickyRect.Center().Y+10, PointerPrimary, 1, Modifiers{}))
	runUp("arrow-ep-up", makePtr(stickyRect.X+15, stickyRect.Center().Y+10, PointerPrimary, 1, Modifiers{}))

	// 5. Dragging, Resizing, Rotating
	ctrl.Selection = []ElementID{rectID}
	rb := ctrl.Lookup[rectID]
	rc := ctrl.Camera.WorldToScreen(rb.Center())
	runDown("drag-down", makePtr(rc.X, rc.Y, PointerPrimary, 1, Modifiers{}))
	if ctrl.Mode.Name() != "dragging" {
		t.Fatalf("expected dragging, got %s", ctrl.Mode.Name())
	}
	runMove("drag-move", makePtr(rc.X+24, rc.Y+12, PointerPrimary, 1, Modifiers{}))
	runUp("drag-up", makePtr(rc.X+24, rc.Y+12, PointerPrimary, 1, Modifiers{}))

	rb = ctrl.Lookup[rectID]
	seScreen := ctrl.Camera.WorldToScreen(HandleSe.PositionOn(rb))
	runDown("resize-down", makePtr(seScreen.X, seScreen.Y, PointerPrimary, 1, Modifiers{}))
	if ctrl.Mode.Name() != "resizing" {
		t.Fatalf("expected resizing, got %s", ctrl.Mode.Name())
	}
	runMove("resize-move", makePtr(seScreen.X+20, seScreen.Y+10, PointerPrimary, 1, Modifiers{}))
	runUp("resize-up", makePtr(seScreen.X+20, seScreen.Y+10, PointerPrimary, 1, Modifiers{}))

	rb = ctrl.Lookup[rectID]
	rotScreen := ctrl.Camera.WorldToScreen(NewPoint2(rb.Center().X, rb.Y-24.0/ctrl.Camera.Zoom))
	runDown("rot-down", makePtr(rotScreen.X, rotScreen.Y, PointerPrimary, 1, Modifiers{}))
	if ctrl.Mode.Name() != "rotating" {
		t.Fatalf("expected rotating, got %s", ctrl.Mode.Name())
	}
	runMove("rot-move", makePtr(rotScreen.X+30, rotScreen.Y+10, PointerPrimary, 1, Modifiers{}))
	runUp("rot-up", makePtr(rotScreen.X+30, rotScreen.Y+10, PointerPrimary, 1, Modifiers{}))

	// 6. Timeline control & milestone dragging
	var tlRec ElementRecord
	for i := range ctrl.Doc.Elements {
		if _, ok := ctrl.Doc.Elements[i].Kind.(*TimelineElement); ok {
			tlRec = ctrl.Doc.Elements[i].Clone()
			break
		}
	}
	ctrl.Selection = []ElementID{tlRec.ID}
	tl := tlRec.Kind.(*TimelineElement)
	ctrlPt := ctrl.Camera.WorldToScreen(tl.Points[0])
	runDown("tl-ctrl-down", makePtr(ctrlPt.X, ctrlPt.Y, PointerPrimary, 1, Modifiers{}))
	if ctrl.Mode.Name() != "dragging_timeline_control" {
		t.Fatalf("expected dragging_timeline_control, got %s", ctrl.Mode.Name())
	}
	runMove("tl-ctrl-move", makePtr(ctrlPt.X, ctrlPt.Y+12, PointerPrimary, 1, Modifiers{}))
	runUp("tl-ctrl-up", makePtr(ctrlPt.X, ctrlPt.Y+12, PointerPrimary, 1, Modifiers{}))

	msT := 0.5
	if tl.Milestones[1].T != nil {
		msT = *tl.Milestones[1].T
	}
	msPt := ctrl.Camera.WorldToScreen(SamplePolyline(tl.Points, msT))
	runDown("tl-ms-down", makePtr(msPt.X, msPt.Y, PointerPrimary, 1, Modifiers{}))
	if ctrl.Mode.Name() != "dragging_timeline_milestone" {
		t.Fatalf("expected dragging_timeline_milestone, got %s", ctrl.Mode.Name())
	}
	runMove("tl-ms-move", makePtr(msPt.X+18, msPt.Y, PointerPrimary, 1, Modifiers{}))
	runUp("tl-ms-up", makePtr(msPt.X+18, msPt.Y, PointerPrimary, 1, Modifiers{}))

	// 7. Marquee & Panning
	runDown("marquee-down", makePtr(20, 20, PointerPrimary, 1, Modifiers{}))
	if ctrl.Mode.Name() != "marquee" {
		t.Fatalf("expected marquee, got %s", ctrl.Mode.Name())
	}
	runMove("marquee-move", makePtr(600, 300, PointerPrimary, 1, Modifiers{}))
	runUp("marquee-up", makePtr(600, 300, PointerPrimary, 1, Modifiers{}))

	ctrl.SetTool(HandTool())
	runDown("pan-down", makePtr(400, 400, PointerPrimary, 1, Modifiers{}))
	if ctrl.Mode.Name() != "panning" {
		t.Fatalf("expected panning, got %s", ctrl.Mode.Name())
	}
	runMove("pan-move", makePtr(430, 420, PointerPrimary, 1, Modifiers{}))
	runUp("pan-up", makePtr(430, 420, PointerPrimary, 1, Modifiers{}))

	// 8. Verify 100% of InteractionMode variants were covered!
	for _, name := range AllInteractionModeNames {
		if !modesSeen[name] {
			t.Fatalf("uncovered InteractionMode: %q (seen: %v)", name, modesSeen)
		}
	}

	// 9. Locked element resists style mutation and inline edit; undo after create prunes selection.
	ctrl.SetTool(SelectTool())
	ctrl.Selection = []ElementID{rectID}
	ctrl.RunAction(BoardAction{Kind: ActionToggleLockSelection})
	if !ctrl.Doc.Element(rectID).Locked {
		t.Fatal("ToggleLockSelection did not lock element")
	}
	lockedFill := ctrl.Doc.Element(rectID).Kind.(*ShapeElement).Fill
	ctrl.RunAction(BoardAction{Kind: ActionSetFillSelection, Fill: FillBerry})
	ctrl.RunAction(BoardAction{Kind: ActionSetStrokeStyleSelection, StrokeStyle: StrokeDashed})
	if ctrl.Doc.Element(rectID).Kind.(*ShapeElement).Fill != lockedFill {
		t.Fatal("locked element must ignore style mutations")
	}
	if len(ctrl.CommitInlineEdit(rectID, "Hacked", "", nil)) != 0 {
		t.Fatal("locked element must reject inline edit")
	}

	ctrl.SetTool(ShapeTool(ShapeRect))
	runDown("tmp-down", makePtr(80, 80, PointerPrimary, 1, Modifiers{}))
	runUp("tmp-up", makePtr(80, 80, PointerPrimary, 1, Modifiers{}))
	if len(ctrl.Selection) != 1 {
		t.Fatal("expected created rect selected")
	}
	ctrl.RunAction(BoardAction{Kind: ActionUndo})
	if len(ctrl.Selection) != 0 {
		t.Fatal("undoing creation must prune deleted id from selection")
	}
}

func TestPropertyBasedControllerInvariants(t *testing.T) {
	tools := []Tool{
		SelectTool(),
		HandTool(),
		TextTool(),
		CalloutTool(),
		ContainerTool(),
		CardTool(),
		StickyTool(),
		ShapeTool(ShapeRect),
		ShapeTool(ShapeEllipse),
		PenTool(),
		HighlighterTool(),
		EraserTool(),
		StickerTool("rocket"),
		ArrowTool(),
		TimelineTool(),
	}
	keys := []string{
		"escape", "backspace", "delete", "left", "right", "up", "down",
		"z", "y", "d", "c", "x", "v", "a", "g", "l", "r", "s", "t",
		"f", "p", "e", "h", "[", "]", "0", "1", "2",
	}
	actions := []BoardAction{
		{Kind: ActionUndo},
		{Kind: ActionRedo},
		{Kind: ActionDeleteSelection},
		{Kind: ActionDuplicateSelection},
		{Kind: ActionCopySelection},
		{Kind: ActionCutSelection},
		{Kind: ActionPaste},
		{Kind: ActionSelectAll},
		{Kind: ActionAlign, AlignOp: AlignLeft},
		{Kind: ActionAlign, AlignOp: AlignCenterH},
		{Kind: ActionDistribute, DistAxis: DistributeHorizontal},
		{Kind: ActionTidyGrid},
		{Kind: ActionReorder, ZDir: ZOrderFront},
		{Kind: ActionReorder, ZDir: ZOrderBack},
		{Kind: ActionGroupSelection},
		{Kind: ActionUngroupSelection},
		{Kind: ActionToggleLockSelection},
		{Kind: ActionWrapInContainer, Title: "Section"},
		{Kind: ActionFitToContent},
		{Kind: ActionZoomToSelection},
		{Kind: ActionResetZoom},
		{Kind: ActionZoomBy, ZoomDelta: 0.15},
		{Kind: ActionSetFillSelection, Fill: FillLeaf},
		{Kind: ActionSetArrowCurveSelection, Curve: ArrowOrthogonal},
	}

	rng := rand.New(rand.NewSource(0x5742_4655_5A5A))
	for c := 0; c < 96; c++ {
		ctrl := NewWhiteboardController(DefaultBoardDoc())
		ctrl.SetViewportSize(1100, 720)
		numOps := 1 + rng.Intn(72)
		for step := 0; step < numOps; step++ {
			label := fmt.Sprintf("case-%d-step-%d", c, step)
			roll := rng.Intn(27)
			switch {
			case roll < 3:
				ctrl.SetTool(tools[rng.Intn(len(tools))])
				if ctrl.Mode.Name() != "idle" || len(ctrl.ActiveGuides) != 0 {
					t.Fatalf("[%s] SetTool left non-idle mode %q", label, ctrl.Mode.Name())
				}
			case roll < 7:
				btn := PointerPrimary
				switch rng.Intn(3) {
				case 1:
					btn = PointerSecondary
				case 2:
					btn = PointerMiddle
				}
				ctrl.HandlePointerDown(makePtr(
					float64(80+rng.Intn(880)),
					float64(80+rng.Intn(560)),
					btn,
					uint32(1+rng.Intn(2)),
					Modifiers{Shift: rng.Intn(2) == 1, Space: rng.Intn(2) == 1},
				))
			case roll < 11:
				ctrl.HandlePointerMove(makePtr(
					float64(80+rng.Intn(880)),
					float64(80+rng.Intn(560)),
					PointerPrimary, 1,
					Modifiers{Shift: rng.Intn(2) == 1, Alt: rng.Intn(2) == 1},
				))
			case roll < 15:
				ctrl.HandlePointerUp(makePtr(
					float64(80+rng.Intn(880)),
					float64(80+rng.Intn(560)),
					PointerPrimary, 1, Modifiers{},
				))
				if ctrl.Mode.Name() != "idle" || len(ctrl.ActiveGuides) != 0 {
					t.Fatalf("[%s] PointerUp left non-idle mode %q", label, ctrl.Mode.Name())
				}
			case roll < 17:
				ctrl.HandleWheel(
					NewPoint2(float64(80+rng.Intn(880)), float64(80+rng.Intn(560))),
					float64(rng.Intn(80)-40),
					float64(rng.Intn(80)-40),
					true,
					Modifiers{Accel: rng.Intn(2) == 1},
				)
			case roll < 21:
				k := keys[rng.Intn(len(keys))]
				accel := rng.Intn(2) == 1
				ctrl.HandleKeyDown(k, Modifiers{Shift: rng.Intn(2) == 1, Accel: accel})
				if k == "escape" && !accel && ctrl.Mode.Name() != "idle" {
					t.Fatalf("[%s] escape left non-idle mode %q", label, ctrl.Mode.Name())
				}
			case roll < 26:
				ctrl.RunAction(actions[rng.Intn(len(actions))])
			default:
				if len(ctrl.Selection) > 0 {
					ctrl.CommitInlineEdit(ctrl.Selection[0], "Title", "Body", nil)
				}
			}
			assertControllerInvariants(t, ctrl, label)
		}

		// Verify Undo -> Redo roundtrip preserves exact element IDs.
		beforeIDs := make([]ElementID, len(ctrl.Doc.Elements))
		for i := range ctrl.Doc.Elements {
			beforeIDs[i] = ctrl.Doc.Elements[i].ID
		}
		if ctrl.History.CanUndo() {
			ctrl.RunAction(BoardAction{Kind: ActionUndo})
			assertControllerInvariants(t, ctrl, fmt.Sprintf("case-%d-after-undo", c))
			ctrl.RunAction(BoardAction{Kind: ActionRedo})
			assertControllerInvariants(t, ctrl, fmt.Sprintf("case-%d-after-redo", c))
			afterIDs := make([]ElementID, len(ctrl.Doc.Elements))
			for i := range ctrl.Doc.Elements {
				afterIDs[i] = ctrl.Doc.Elements[i].ID
			}
			if !slices.Equal(beforeIDs, afterIDs) {
				t.Fatalf("case-%d Undo->Redo ID mismatch: before=%v after=%v", c, beforeIDs, afterIDs)
			}
		}
	}
}
