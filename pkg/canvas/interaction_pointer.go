package canvas

import (
	"math"
	"slices"
	"strings"
)

// HandlePointerDown processes a pointer press event and returns resulting effects.
func (c *WhiteboardController) HandlePointerDown(input PointerInput) []ControllerEffect {
	var effects []ControllerEffect
	worldPt := c.Camera.ScreenToWorld(input.ScreenPos)

	if input.Button == PointerSecondary {
		c.Mode = InteractionMode{Kind: ModeIdle}
		c.ActiveGuides = nil
		hit := HitTest(&c.Doc, c.Lookup, c.Selection, c.Hovered, worldPt, c.hitCfg())
		targetID := hitElementID(hit)
		if targetID != nil && !containsElementID(c.Selection, *targetID) {
			c.Selection = []ElementID{*targetID}
			effects = append(effects, ControllerEffect{Kind: EffectSelectionChanged, Selection: []ElementID{*targetID}})
		}
		effects = append(effects, ControllerEffect{
			Kind:      EffectOpenContextMenu,
			ScreenPos: input.ScreenPos,
			WorldPos:  worldPt,
			TargetID:  targetID,
		})
		return effects
	}

	if input.Button == PointerMiddle || input.Modifiers.Space || c.Tool.Kind == ToolHand {
		c.CancelFollow(&effects)
		c.Mode = InteractionMode{Kind: ModePanning, LastScreen: input.ScreenPos}
		return effects
	}

	switch c.Tool.Kind {
	case ToolPen:
		c.Mode = InteractionMode{
			Kind:      ModeDrawingInk,
			InkPoints: []StrokePoint{NewStrokePoint(worldPt.X, worldPt.Y, input.Pressure)},
			InkMode:   InkPen,
		}
		return effects
	case ToolHighlighter:
		c.Mode = InteractionMode{
			Kind:      ModeDrawingInk,
			InkPoints: []StrokePoint{NewStrokePoint(worldPt.X, worldPt.Y, 0.7)},
			InkMode:   InkHighlighter,
		}
		return effects
	case ToolEraser:
		hit := StrokesHitByEraser(&c.Doc, []Point2{worldPt}, 14.0/c.Camera.Zoom)
		c.Mode = InteractionMode{
			Kind:        ModeErasing,
			ErasePoints: []Point2{worldPt},
			ErasedIDs:   hit,
		}
		return effects
	case ToolArrow:
		snap, hasSnap := SnapAnchorEndpoint(&c.Doc, c.Lookup, worldPt, nil, 22.0/c.Camera.Zoom)
		var from ArrowEndpoint
		var snapPtr *AnchorSnapTarget
		if hasSnap {
			from = BoundEndpointSide(snap.ID, snap.Side)
			cp := snap
			snapPtr = &cp
		} else {
			from = FreeEndpoint(worldPt)
		}
		c.Mode = InteractionMode{
			Kind:       ModeConnectingArrow,
			From:       from,
			CurWorld:   worldPt,
			SnapTarget: snapPtr,
		}
		return effects
	case ToolSticker:
		id := c.freshID("s")
		el := NewElementRecord(id, &StickerElement{
			X:       math.Round(worldPt.X - 36.0),
			Y:       math.Round(worldPt.Y - 36.0),
			W:       72.0,
			H:       72.0,
			Sticker: c.Tool.StickerID,
		})
		res := ApplyCommand(&c.Doc, &c.History, BoardCommand{Kind: CmdCreateElements, Elements: []ElementRecord{el}}, nil, false)
		c.finishCreate(res, &effects)
		return effects
	case ToolText, ToolCallout, ToolContainer, ToolCard, ToolSticky, ToolShape, ToolTimeline, ToolTable:
		c.Mode = InteractionMode{
			Kind:       ModeDrawingBox,
			StartWorld: worldPt,
			CurWorld:   worldPt,
		}
		return effects
	}

	// Select tool hit-testing.
	hit := HitTest(&c.Doc, c.Lookup, c.Selection, c.Hovered, worldPt, c.hitCfg())
	switch hit.Kind {
	case HitRotateHandle:
		if rect, ok := c.Lookup[hit.ID]; ok {
			if el := c.Doc.Element(hit.ID); el != nil && !el.Locked {
				center := rect.Center()
				angle := math.Atan2(worldPt.Y-center.Y, worldPt.X-center.X) * 180.0 / math.Pi
				c.Mode = InteractionMode{
					Kind:               ModeRotating,
					ID:                 hit.ID,
					Center:             center,
					StartAngleDeg:      angle,
					InitialRotationDeg: el.RotationDeg,
					Changed:            false,
					OpKey:              c.nextCoalesceKey("rot"),
				}
			}
		}
	case HitResizeHandle:
		if startRect, ok := c.Lookup[hit.ID]; ok {
			if el := c.Doc.Element(hit.ID); el != nil && !el.Locked {
				c.Mode = InteractionMode{
					Kind:       ModeResizing,
					ID:         hit.ID,
					Handle:     hit.Handle,
					StartRect:  startRect,
					StartWorld: worldPt,
					Changed:    false,
					OpKey:      c.nextCoalesceKey("res"),
				}
			}
		}
	case HitAnchorPort:
		c.Mode = InteractionMode{
			Kind:     ModeConnectingArrow,
			From:     BoundEndpointSide(hit.ID, hit.Side),
			CurWorld: worldPt,
		}
	case HitArrowEndpoint:
		if el := c.Doc.Element(hit.ID); el != nil && !el.Locked {
			c.Mode = InteractionMode{
				Kind:    ModeDraggingArrowEndpoint,
				ID:      hit.ID,
				IsStart: hit.IsStart,
				OpKey:   c.nextCoalesceKey("arrow-ep"),
			}
		}
	case HitArrowBend:
	case HitTimelineControl:
		if el := c.Doc.Element(hit.ID); el != nil && !el.Locked {
			c.Mode = InteractionMode{
				Kind:  ModeDraggingTimelineControl,
				ID:    hit.ID,
				Index: hit.Index,
				OpKey: c.nextCoalesceKey("tl-ctrl"),
			}
		}
	case HitTimelineMilestone:
		if el := c.Doc.Element(hit.ID); el != nil && !el.Locked {
			if input.Clicks >= 2 {
				idx := hit.Index
				if inline, ok := c.buildInlineTarget(hit.ID, &idx); ok {
					effects = append(effects, ControllerEffect{Kind: EffectOpenInlineEditor, Inline: inline})
					return effects
				}
			}
			c.Mode = InteractionMode{
				Kind:  ModeDraggingTimelineMilestone,
				ID:    hit.ID,
				Index: hit.Index,
				OpKey: c.nextCoalesceKey("tl-ms"),
			}
		}
	case HitContainerHeader, HitElement:
		if input.Clicks >= 2 {
			if inline, ok := c.buildInlineTarget(hit.ID, nil); ok {
				effects = append(effects, ControllerEffect{Kind: EffectOpenInlineEditor, Inline: inline})
				return effects
			}
		}
		c.updateSelectionOnClick(hit.ID, input.Modifiers.Shift, &effects)
		expanded := c.expandGroupAndSelection()
		var movingIDs []ElementID
		for _, mid := range expanded {
			if el := c.Doc.Element(mid); el != nil && !el.Locked {
				movingIDs = append(movingIDs, mid)
			}
		}
		if len(movingIDs) > 0 {
			anchorRect, ok := c.SelectionBBox(movingIDs)
			if !ok {
				anchorRect = c.Lookup[hit.ID]
			}
			c.Mode = InteractionMode{
				Kind:       ModeDragging,
				StartWorld: worldPt,
				PrevWorld:  worldPt,
				AnchorRect: anchorRect,
				IDs:        movingIDs,
				MovedAny:   false,
				OpKey:      c.nextCoalesceKey("drag"),
			}
		}
	case HitBackground:
		if !input.Modifiers.Shift && len(c.Selection) > 0 {
			c.Selection = nil
			effects = append(effects, ControllerEffect{Kind: EffectSelectionChanged, Selection: []ElementID{}})
		}
		c.Mode = InteractionMode{
			Kind:       ModeMarquee,
			StartWorld: worldPt,
			CurWorld:   worldPt,
		}
	}
	return effects
}

// HandlePointerMove updates the active gesture or hover target.
func (c *WhiteboardController) HandlePointerMove(input PointerInput) []ControllerEffect {
	var effects []ControllerEffect
	worldPt := c.Camera.ScreenToWorld(input.ScreenPos)

	if c.Mode.Kind == ModeIdle {
		hit := HitTest(&c.Doc, c.Lookup, c.Selection, c.Hovered, worldPt, c.hitCfg())
		c.Hovered = hitElementID(hit)
		return effects
	}

	mode := c.Mode
	c.Mode = InteractionMode{Kind: ModeIdle}

	switch mode.Kind {
	case ModePanning:
		c.userMovedCamera = true
		c.Camera.PanX += input.ScreenPos.X - mode.LastScreen.X
		c.Camera.PanY += input.ScreenPos.Y - mode.LastScreen.Y
		mode.LastScreen = input.ScreenPos
		c.Mode = mode
	case ModeMarquee:
		picked := MarqueeSelect(&c.Doc, &c.Spatial, c.Lookup, mode.StartWorld, worldPt)
		if !elementIDSliceEqual(picked, c.Selection) {
			c.Selection = picked
			effects = append(effects, ControllerEffect{Kind: EffectSelectionChanged, Selection: append([]ElementID(nil), c.Selection...)})
		}
		mode.CurWorld = worldPt
		c.Mode = mode
	case ModeDragging:
		totalDelta := worldPt.Sub(mode.StartWorld)
		if input.Modifiers.Shift {
			if math.Abs(totalDelta.X) >= math.Abs(totalDelta.Y) {
				totalDelta.Y = 0
			} else {
				totalDelta.X = 0
			}
		}
		proposedRect := Rect2{
			X: mode.AnchorRect.X + totalDelta.X,
			Y: mode.AnchorRect.Y + totalDelta.Y,
			W: mode.AnchorRect.W,
			H: mode.AnchorRect.H,
		}
		snapOffset, guides := ComputeMoveSnap(&c.Doc, c.Lookup, mode.IDs, proposedRect, c.SnapConfig)
		c.ActiveGuides = guides
		targetWorld := Point2{
			X: mode.StartWorld.X + totalDelta.X + snapOffset.X,
			Y: mode.StartWorld.Y + totalDelta.Y + snapOffset.Y,
		}
		stepDelta := targetWorld.Sub(mode.PrevWorld)
		didMove := mode.MovedAny || stepDelta.Length() > 0.25
		if stepDelta.Length() > 1e-4 {
			deltas := make([]MoveDelta, len(mode.IDs))
			for i, id := range mode.IDs {
				deltas[i] = MoveDelta{ID: id, Delta: stepDelta}
			}
			opKey := mode.OpKey
			_ = ApplyCommand(&c.Doc, &c.History, BoardCommand{
				Kind:                     CmdMoveElements,
				Deltas:                   deltas,
				IncludeContainerChildren: true,
			}, &opKey, true)
			c.RebuildIndex()
		}
		mode.PrevWorld = targetWorld
		mode.MovedAny = didMove
		c.Mode = mode
	case ModeResizing:
		next := computeResizedRect(mode.StartRect, mode.Handle, worldPt.Sub(mode.StartWorld), input.Modifiers.Shift, input.Modifiers.Alt)
		if !input.Modifiers.Shift {
			snapped, guides := ComputeResizeSnap(&c.Doc, c.Lookup, mode.ID, mode.Handle, next, c.SnapConfig)
			next = snapped
			c.ActiveGuides = guides
		} else {
			c.ActiveGuides = nil
		}
		opKey := mode.OpKey
		_ = ApplyCommand(&c.Doc, &c.History, BoardCommand{
			Kind: CmdSetBounds, ID: mode.ID, Rect: next,
		}, &opKey, true)
		c.RebuildIndex()
		mode.Changed = mode.Changed || next != mode.StartRect
		c.Mode = mode
	case ModeRotating:
		curAngle := math.Atan2(worldPt.Y-mode.Center.Y, worldPt.X-mode.Center.X) * 180.0 / math.Pi
		nextRot := mode.InitialRotationDeg + (curAngle - mode.StartAngleDeg)
		if input.Modifiers.Shift {
			nextRot = math.Round(nextRot/15.0) * 15.0
		}
		opKey := mode.OpKey
		_ = ApplyCommand(&c.Doc, &c.History, BoardCommand{
			Kind:      CmdSetRotation,
			Rotations: []RotationChange{{ID: mode.ID, Deg: nextRot}},
		}, &opKey, true)
		c.RebuildIndex()
		mode.Changed = mode.Changed || math.Abs(nextRot-mode.InitialRotationDeg) > 0.1
		c.Mode = mode
	case ModeDrawingBox:
		mode.CurWorld = worldPt
		c.Mode = mode
	case ModeDrawingInk:
		if len(mode.InkPoints) == 0 || mode.InkPoints[len(mode.InkPoints)-1].Point2().DistanceSq(worldPt) >= 3.0 {
			mode.InkPoints = append(mode.InkPoints, NewStrokePoint(worldPt.X, worldPt.Y, input.Pressure))
		}
		c.Mode = mode
	case ModeErasing:
		mode.ErasePoints = append(mode.ErasePoints, worldPt)
		newlyHit := StrokesHitByEraser(&c.Doc, []Point2{worldPt}, 14.0/c.Camera.Zoom)
		for _, hid := range newlyHit {
			if !containsElementID(mode.ErasedIDs, hid) {
				mode.ErasedIDs = append(mode.ErasedIDs, hid)
			}
		}
		c.Mode = mode
	case ModeConnectingArrow:
		var exclude *ElementID
		if mode.From.Bound {
			id := mode.From.ID
			exclude = &id
		}
		snap, hasSnap := SnapAnchorEndpoint(&c.Doc, c.Lookup, worldPt, exclude, 24.0/c.Camera.Zoom)
		mode.CurWorld = worldPt
		if hasSnap {
			cp := snap
			mode.SnapTarget = &cp
		} else {
			mode.SnapTarget = nil
		}
		c.Mode = mode
	case ModeDraggingArrowEndpoint:
		exclude := mode.ID
		snap, hasSnap := SnapAnchorEndpoint(&c.Doc, c.Lookup, worldPt, &exclude, 24.0/c.Camera.Zoom)
		var nextEP ArrowEndpoint
		if hasSnap {
			nextEP = BoundEndpointSide(snap.ID, snap.Side)
			cp := snap
			mode.SnapTarget = &cp
		} else {
			nextEP = FreeEndpoint(worldPt)
			mode.SnapTarget = nil
		}
		if orig := c.Doc.Element(mode.ID); orig != nil {
			next := orig.Clone()
			if arr, ok := next.Kind.(*ArrowElement); ok {
				if mode.IsStart {
					arr.From = nextEP
				} else {
					arr.To = nextEP
				}
				opKey := mode.OpKey
				_ = ApplyCommand(&c.Doc, &c.History, BoardCommand{Kind: CmdUpdateElement, Updated: &next}, &opKey, true)
			}
		}
		c.Mode = mode
	case ModeDraggingTimelineControl:
		if orig := c.Doc.Element(mode.ID); orig != nil {
			next := orig.Clone()
			if tl, ok := next.Kind.(*TimelineElement); ok && mode.Index >= 0 && mode.Index < len(tl.Points) {
				tl.Points[mode.Index] = worldPt
				opKey := mode.OpKey
				_ = ApplyCommand(&c.Doc, &c.History, BoardCommand{Kind: CmdUpdateElement, Updated: &next}, &opKey, true)
				c.RebuildIndex()
			}
		}
		c.Mode = mode
	case ModeDraggingTimelineMilestone:
		if orig := c.Doc.Element(mode.ID); orig != nil {
			next := orig.Clone()
			if tl, ok := next.Kind.(*TimelineElement); ok && mode.Index >= 0 && mode.Index < len(tl.Milestones) {
				t := ProjectPointToPolyline(tl.Points, worldPt)
				tl.Milestones[mode.Index].T = &t
				tl.Milestones[mode.Index].Pos = nil
				opKey := mode.OpKey
				_ = ApplyCommand(&c.Doc, &c.History, BoardCommand{Kind: CmdUpdateElement, Updated: &next}, &opKey, true)
			}
		}
		c.Mode = mode
	}

	return effects
}

// HandlePointerUp finishes the active gesture, commits writes/history, and returns effects.

func (c *WhiteboardController) HandlePointerUp(input PointerInput) []ControllerEffect {
	var effects []ControllerEffect
	worldPt := c.Camera.ScreenToWorld(input.ScreenPos)
	c.ActiveGuides = nil
	mode := c.Mode
	c.Mode = InteractionMode{Kind: ModeIdle}

	switch mode.Kind {
	case ModePanning:
		effects = append(effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom})
	case ModeDragging:
		if mode.MovedAny {
			writes := make([]WhiteboardWriteInput, 0, len(mode.IDs))
			for _, id := range mode.IDs {
				if el := c.Doc.Element(id); el != nil {
					writes = append(writes, EncodeElementWrite(el, true))
				}
			}
			effects = append(effects, ControllerEffect{Kind: EffectFlushBatch, Writes: writes})
			c.pushHistoryEffect(&effects)
		}
	case ModeResizing, ModeRotating:
		if mode.Changed {
			if el := c.Doc.Element(mode.ID); el != nil {
				effects = append(effects, ControllerEffect{Kind: EffectFlushBatch, Writes: []WhiteboardWriteInput{EncodeElementWrite(el, true)}})
				c.pushHistoryEffect(&effects)
			}
		}
	case ModeDraggingArrowEndpoint, ModeDraggingTimelineControl, ModeDraggingTimelineMilestone:
		if el := c.Doc.Element(mode.ID); el != nil {
			effects = append(effects, ControllerEffect{Kind: EffectFlushBatch, Writes: []WhiteboardWriteInput{EncodeElementWrite(el, true)}})
			c.pushHistoryEffect(&effects)
		}
	case ModeDrawingBox:
		raw := Rect2FromCorners(mode.StartWorld, mode.CurWorld)
		isClick := raw.W < 10.0 && raw.H < 10.0
		var rect Rect2
		if isClick {
			dw, dh := defaultBoxSize(c.Tool)
			rect = Rect2{
				X: math.Round(mode.StartWorld.X - dw*0.5),
				Y: math.Round(mode.StartWorld.Y - dh*0.5),
				W: dw,
				H: dh,
			}
		} else {
			rect = Rect2{
				X: math.Round(raw.X),
				Y: math.Round(raw.Y),
				W: math.Round(math.Max(raw.W, 48.0)),
				H: math.Round(math.Max(raw.H, 36.0)),
			}
		}
		createdTool := c.Tool
		if el, ok := c.buildNewElementInBox(createdTool, rect); ok {
			createdID := el.ID
			res := ApplyCommand(&c.Doc, &c.History, BoardCommand{Kind: CmdCreateElements, Elements: []ElementRecord{el}}, nil, false)
			c.finishCreate(res, &effects)
			if createdTool.Kind == ToolText || createdTool.Kind == ToolCard || createdTool.Kind == ToolSticky || createdTool.Kind == ToolCallout {
				if inline, ok := c.buildInlineTarget(createdID, nil); ok {
					effects = append(effects, ControllerEffect{Kind: EffectOpenInlineEditor, Inline: inline})
				}
			}
		}
	case ModeDrawingInk:
		pts := mode.InkPoints
		if len(pts) == 1 {
			pts = append(pts, NewStrokePoint(worldPt.X+1.0, worldPt.Y+1.0, input.Pressure))
		}
		simplified := SimplifyStrokePoints(pts, 1.8)
		id := c.freshID("p")
		stroke := c.ActiveInkColor
		width := c.ActiveStrokeWidth
		if mode.InkMode == InkHighlighter {
			stroke = "#e5a93c"
			width = float32(math.Max(float64(c.ActiveStrokeWidth*4.5), 14.0))
		}
		el := NewElementRecord(id, &PathElement{
			Points:      simplified,
			Stroke:      stroke,
			StrokeWidth: width,
			Mode:        mode.InkMode,
		})
		res := ApplyCommand(&c.Doc, &c.History, BoardCommand{Kind: CmdCreateElements, Elements: []ElementRecord{el}}, nil, false)
		c.finishCreate(res, &effects)
	case ModeErasing:
		if len(mode.ErasedIDs) > 0 {
			res := ApplyCommand(&c.Doc, &c.History, BoardCommand{Kind: CmdDeleteElements, IDs: mode.ErasedIDs}, nil, true)
			c.emitApplyEffects(res, &effects)
		}
	case ModeConnectingArrow:
		var to ArrowEndpoint
		if mode.SnapTarget != nil {
			to = BoundEndpointSide(mode.SnapTarget.ID, mode.SnapTarget.Side)
		} else {
			to = FreeEndpoint(mode.CurWorld)
		}
		quickAdd := false
		if mode.From.Bound && mode.From.Side != nil && !to.Bound {
			if srcRect, ok := c.Lookup[mode.From.ID]; ok {
				zoom := math.Max(c.Camera.Zoom, 0.1)
				if to.Point.Distance(AnchorPortPos(srcRect, *mode.From.Side, 14.0/zoom)) < 14.0/zoom {
					quickAdd = true
					newW, newH := 184.0, 108.0
					shape := ShapeCard
					fill := c.ActiveFill
					if srcEl := c.Doc.Element(mode.From.ID); srcEl != nil {
						if sh, ok := srcEl.Kind.(*ShapeElement); ok {
							newW, newH, shape, fill = sh.W, sh.H, sh.Shape, sh.Fill
						}
					}
					const gap = 76.0
					var nx, ny float64
					var targetSide AnchorSide
					switch *mode.From.Side {
					case AnchorE:
						nx, ny, targetSide = srcRect.Right()+gap, srcRect.Center().Y-newH*0.5, AnchorW
					case AnchorW:
						nx, ny, targetSide = srcRect.X-gap-newW, srcRect.Center().Y-newH*0.5, AnchorE
					case AnchorS:
						nx, ny, targetSide = srcRect.Center().X-newW*0.5, srcRect.Bottom()+gap, AnchorN
					case AnchorN:
						nx, ny, targetSide = srcRect.Center().X-newW*0.5, srcRect.Y-gap-newH, AnchorS
					}
					nodeID := c.freshID("n")
					arrowID := c.freshID("a")
					nodeEl := NewElementRecord(nodeID, &ShapeElement{
						X: math.Round(nx), Y: math.Round(ny), W: newW, H: newH,
						Shape: shape, Fill: fill, StrokeStyle: StrokeSolid, Align: TextAlignLeft,
					})
					arrowEl := NewElementRecord(arrowID, &ArrowElement{
						From: mode.From.Clone(), To: BoundEndpointSide(nodeID, targetSide),
						Curve: ArrowSmooth, Style: StrokeSolid,
						StartHead: ArrowHeadNone, EndHead: ArrowHeadArrow, StrokeWidth: 1.75,
					})
					res := ApplyCommand(&c.Doc, &c.History, BoardCommand{
						Kind: CmdCreateElements, Elements: []ElementRecord{nodeEl, arrowEl},
					}, nil, false)
					c.emitApplyEffects(res, &effects)
					c.Selection = []ElementID{nodeID}
					effects = append(effects, ControllerEffect{Kind: EffectSelectionChanged, Selection: []ElementID{nodeID}})
					if inline, ok := c.buildInlineTarget(nodeID, nil); ok {
						effects = append(effects, ControllerEffect{Kind: EffectOpenInlineEditor, Inline: inline})
					}
				}
			}
		}
		if !quickAdd && !isTinyFreeArrow(mode.From, to) {
			id := c.freshID("a")
			el := NewElementRecord(id, &ArrowElement{
				From: mode.From.Clone(), To: to,
				Curve: ArrowSmooth, Style: StrokeSolid,
				StartHead: ArrowHeadNone, EndHead: ArrowHeadArrow, StrokeWidth: 1.75,
			})
			res := ApplyCommand(&c.Doc, &c.History, BoardCommand{Kind: CmdCreateElements, Elements: []ElementRecord{el}}, nil, false)
			c.finishCreate(res, &effects)
		}
	}

	return effects
}

// HandleWheel handles trackpad/mouse pan and accel+wheel zoom anchored at screenPos.
func (c *WhiteboardController) HandleWheel(screenPos Point2, deltaX, deltaY float64, precise bool, modifiers Modifiers) []ControllerEffect {
	if math.Abs(deltaX) < 1e-6 && math.Abs(deltaY) < 1e-6 {
		return nil
	}
	var effects []ControllerEffect
	c.userMovedCamera = true
	c.CancelFollow(&effects)
	if modifiers.Accel {
		scaledDY := deltaY
		if !precise {
			scaledDY *= 22.0
		}
		factor := clampF64(math.Exp(-scaledDY*0.004), 0.75, 1.35)
		c.Camera.ZoomAt(screenPos, factor)
	} else {
		scale := 1.0
		if !precise {
			scale = 22.0
		}
		c.Camera.PanX -= deltaX * scale
		c.Camera.PanY -= deltaY * scale
	}
	effects = append(effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom})
	return effects
}

// HandlePinch handles trackpad pinch-to-zoom anchored at screenPos.
func (c *WhiteboardController) HandlePinch(screenPos Point2, deltaFraction float64) []ControllerEffect {
	if math.Abs(deltaFraction) < 1e-6 {
		return nil
	}
	var effects []ControllerEffect
	c.userMovedCamera = true
	c.CancelFollow(&effects)
	c.Camera.ZoomAt(screenPos, clampF64(1.0+deltaFraction, 0.5, 1.8))
	effects = append(effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom})
	return effects
}

// HandleKeyDown dispatches keyboard shortcuts, tool hotkeys, nudging, and escape handling.
func (c *WhiteboardController) HandleKeyDown(key string, modifiers Modifiers) []ControllerEffect {
	lower := strings.ToLower(strings.TrimSpace(key))
	if modifiers.Accel {
		switch lower {
		case "z":
			if modifiers.Shift {
				return c.RunAction(BoardAction{Kind: ActionRedo})
			}
			return c.RunAction(BoardAction{Kind: ActionUndo})
		case "y":
			return c.RunAction(BoardAction{Kind: ActionRedo})
		case "d":
			return c.RunAction(BoardAction{Kind: ActionDuplicateSelection})
		case "c":
			return c.RunAction(BoardAction{Kind: ActionCopySelection})
		case "x":
			return c.RunAction(BoardAction{Kind: ActionCutSelection})
		case "v":
			return c.RunAction(BoardAction{Kind: ActionPaste})
		case "a":
			return c.RunAction(BoardAction{Kind: ActionSelectAll})
		case "g":
			if modifiers.Shift {
				return c.RunAction(BoardAction{Kind: ActionUngroupSelection})
			}
			return c.RunAction(BoardAction{Kind: ActionGroupSelection})
		case "l":
			return c.RunAction(BoardAction{Kind: ActionToggleLockSelection})
		case "0":
			return c.RunAction(BoardAction{Kind: ActionResetZoom})
		case "1":
			return c.RunAction(BoardAction{Kind: ActionFitToContent})
		case "2":
			return c.RunAction(BoardAction{Kind: ActionZoomToSelection})
		default:
			return nil
		}
	}

	switch lower {
	case "backspace", "delete":
		return c.RunAction(BoardAction{Kind: ActionDeleteSelection})
	case "enter", "return":
		if len(c.Selection) == 1 {
			if inline, ok := c.buildInlineTarget(c.Selection[0], nil); ok {
				return []ControllerEffect{{Kind: EffectOpenInlineEditor, Inline: inline}}
			}
		}
		return nil
	case "escape":
		if c.Mode.Kind != ModeIdle {
			c.Mode = InteractionMode{Kind: ModeIdle}
			c.ActiveGuides = nil
			return nil
		}
		if c.Tool.Kind != ToolSelect {
			return c.SetTool(SelectTool())
		}
		if len(c.Selection) > 0 {
			c.Selection = nil
			return []ControllerEffect{{Kind: EffectSelectionChanged, Selection: []ElementID{}}}
		}
		if c.FollowActor != nil {
			var effects []ControllerEffect
			c.CancelFollow(&effects)
			return effects
		}
		return nil
	case "[":
		dir := ZOrderBackward
		if modifiers.Shift {
			dir = ZOrderBack
		}
		return c.RunAction(BoardAction{Kind: ActionReorder, ZDir: dir})
	case "]":
		dir := ZOrderForward
		if modifiers.Shift {
			dir = ZOrderFront
		}
		return c.RunAction(BoardAction{Kind: ActionReorder, ZDir: dir})
	case "arrowleft", "left":
		return c.nudgeSelection(-NudgeStep(modifiers.Shift), 0)
	case "arrowright", "right":
		return c.nudgeSelection(NudgeStep(modifiers.Shift), 0)
	case "arrowup", "up":
		return c.nudgeSelection(0, -NudgeStep(modifiers.Shift))
	case "arrowdown", "down":
		return c.nudgeSelection(0, NudgeStep(modifiers.Shift))
	case "v":
		return c.SetTool(SelectTool())
	case "h":
		return c.SetTool(HandTool())
	case "t":
		return c.SetTool(TextTool())
	case "f":
		return c.SetTool(ContainerTool())
	case "c":
		return c.SetTool(CardTool())
	case "s":
		return c.SetTool(StickyTool())
	case "r":
		return c.SetTool(ShapeTool(ShapeRect))
	case "o":
		return c.SetTool(ShapeTool(ShapeEllipse))
	case "d":
		return c.SetTool(ShapeTool(ShapeDiamond))
	case "p":
		return c.SetTool(PenTool())
	case "b":
		return c.SetTool(HighlighterTool())
	case "e":
		return c.SetTool(EraserTool())
	case "a":
		return c.SetTool(ArrowTool())
	case "l":
		return c.SetTool(TimelineTool())
	case "1":
		return c.RunAction(BoardAction{Kind: ActionFitToContent})
	case "2":
		return c.RunAction(BoardAction{Kind: ActionZoomToSelection})
	case "0":
		return c.RunAction(BoardAction{Kind: ActionResetZoom})
	default:
		return nil
	}
}

func hitElementID(hit HitTarget) *ElementID {
	if hit.Kind == HitBackground {
		return nil
	}
	id := hit.ID
	return &id
}

func defaultBoxSize(tool Tool) (float64, float64) {
	switch tool.Kind {
	case ToolText:
		return 320.0, 44.0
	case ToolCallout:
		return 220.0, 52.0
	case ToolContainer:
		return 420.0, 260.0
	case ToolCard, ToolSticky:
		return 184.0, 114.0
	case ToolTimeline:
		return 640.0, 88.0
	case ToolTable:
		return 360.0, 160.0
	default:
		return 160.0, 92.0
	}
}

func isTinyFreeArrow(from, to ArrowEndpoint) bool {
	return !from.Bound && !to.Bound && from.Point.Distance(to.Point) < 8.0
}

func computeResizedRect(start Rect2, handle ResizeHandle8, delta Vec2, keepAspect, fromCenter bool) Rect2 {
	const minSide = 28.0
	x := start.X
	y := start.Y
	r := start.Right()
	b := start.Bottom()

	switch handle {
	case HandleNw:
		x += delta.X
		y += delta.Y
	case HandleN:
		y += delta.Y
	case HandleNe:
		r += delta.X
		y += delta.Y
	case HandleE:
		r += delta.X
	case HandleSe:
		r += delta.X
		b += delta.Y
	case HandleS:
		b += delta.Y
	case HandleSw:
		x += delta.X
		b += delta.Y
	case HandleW:
		x += delta.X
	}

	if fromCenter {
		cx := start.Center().X
		cy := start.Center().Y
		var halfW, halfH float64
		switch handle {
		case HandleN, HandleS:
			halfW = start.W * 0.5
		case HandleNw, HandleSw, HandleW:
			halfW = math.Abs(cx - x)
		default:
			halfW = math.Abs(r - cx)
		}
		halfW = math.Max(halfW, minSide*0.5)
		switch handle {
		case HandleE, HandleW:
			halfH = start.H * 0.5
		case HandleNw, HandleN, HandleNe:
			halfH = math.Abs(cy - y)
		default:
			halfH = math.Abs(b - cy)
		}
		halfH = math.Max(halfH, minSide*0.5)
		x = cx - halfW
		r = cx + halfW
		y = cy - halfH
		b = cy + halfH
	}

	if r-x < minSide {
		if handle == HandleNw || handle == HandleW || handle == HandleSw {
			x = r - minSide
		} else {
			r = x + minSide
		}
	}
	if b-y < minSide {
		if handle == HandleNw || handle == HandleN || handle == HandleNe {
			y = b - minSide
		} else {
			b = y + minSide
		}
	}

	out := Rect2{X: x, Y: y, W: r - x, H: b - y}
	isCorner := handle == HandleNw || handle == HandleNe || handle == HandleSe || handle == HandleSw
	if keepAspect && start.H > 0 && start.W > 0 && isCorner {
		aspect := start.W / start.H
		if out.W/out.H > aspect {
			out.W = out.H * aspect
		} else {
			out.H = out.W / aspect
		}
		if fromCenter {
			c := start.Center()
			out.X = c.X - out.W*0.5
			out.Y = c.Y - out.H*0.5
		} else {
			if handle == HandleNw || handle == HandleSw {
				out.X = r - out.W
			}
			if handle == HandleNw || handle == HandleNe {
				out.Y = b - out.H
			}
		}
	}
	return out
}

// LiveAnchorPoint resolves ep against lookup for live arrow preview rendering.
func LiveAnchorPoint(ep ArrowEndpoint, lookup map[ElementID]Rect2) (Point2, bool) {
	if !ep.Bound {
		return ep.Point, true
	}
	r, ok := lookup[ep.ID]
	if !ok {
		return ZeroPoint, false
	}
	side := AnchorE
	if ep.Side != nil {
		side = *ep.Side
	}
	return AnchorPoint(r, side), true
}

func containsElementID(list []ElementID, id ElementID) bool { return slices.Contains(list, id) }
func elementIDSliceEqual(a, b []ElementID) bool             { return slices.Equal(a, b) }

const (
	poseEps                 = 0.4
	zoomEps                 = 0.002
	staggerStepSecs         = float32(0.095)
	maxStaggerSpanSecs      = float32(1.10)
	popInDurationSecs       = float32(0.38)
	strokeRevealDurationSec = float32(0.44)
	presenceGlideDuration   = 0.28
)

// EaseOutCubic maps t in [0, 1] along a smooth cubic ease-out curve.
func EaseOutCubic(t float32) float32 {
	t = clampF32(t, 0, 1)
	u := 1.0 - t
	return 1.0 - u*u*u
}

// EaseOutSpring maps t in [0, 1] with a gentle spring settle overshoot.
func EaseOutSpring(t float32) float32 {
	t = clampF32(t, 0, 1)
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	const c1 = float32(1.15)
	const c3 = c1 + 1.0
	u := t - 1.0
	return 1.0 + c3*u*u*u + c1*u*u
}

func easeOutCubicF64(t float64) float64 {
	t = clampF64(t, 0, 1)
	u := 1.0 - t
	return 1.0 - u*u*u
}

// CancelFollow clears active camera follow and emits EffectFollowChanged(nil) if previously following.
func (c *WhiteboardController) CancelFollow(effects *[]ControllerEffect) bool {
	c.cameraTarget = nil
	if c.FollowActor != nil {
		c.FollowActor = nil
		*effects = append(*effects, ControllerEffect{Kind: EffectFollowChanged, Follow: nil})
		return true
	}
	return false
}

// PanCameraTo moves the camera to target, smoothly gliding when animate && SmoothAnimations are enabled.
func (c *WhiteboardController) PanCameraTo(target Camera, animate bool) []ControllerEffect {
	var effects []ControllerEffect
	c.MarkUserMovedCamera()
	c.CancelFollow(&effects)
	if animate && c.SmoothAnimations && !cameraClose(c.Camera, target) {
		cp := target
		c.cameraTarget = &cp
	} else {
		c.Camera = target
		c.cameraTarget = nil
		effects = append(effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom})
	}
	return effects
}

// DisplayedPose returns the current animated pose of presence p.
func (c *WhiteboardController) DisplayedPose(p *Presence) AnimatedPresencePose {
	if pose, ok := c.PresencePoses[p.ID]; ok {
		return pose
	}
	return AnimatedPresencePoseFromPresence(p)
}

// ComputeFollowCamera computes the target camera framing presence p.
func (c *WhiteboardController) ComputeFollowCamera(p *Presence) Camera {
	vw := math.Max(c.ViewportW, 120.0)
	vh := math.Max(c.ViewportH, 120.0)
	if p.Viewport != nil {
		if rect, ok := p.Viewport.Rect(); ok {
			cam := c.Camera
			maxZoom := 2.0
			if p.Viewport.Zoom != nil && isFinite(*p.Viewport.Zoom) && *p.Viewport.Zoom > 0 {
				maxZoom = clampF64(*p.Viewport.Zoom, MinZoom, MaxZoom)
			}
			cam.FitBounds(rect, vw, vh, 24.0, maxZoom)
			return cam
		}
	}
	if rect, ok := p.RegionRect(); ok {
		cam := c.Camera
		maxZoom := clampF64(cam.Zoom, MinZoom, MaxZoom)
		if rect.W*maxZoom > math.Max(vw-96.0, 40.0) || rect.H*maxZoom > math.Max(vh-96.0, 40.0) {
			cam.FitBounds(rect, vw, vh, 48.0, maxZoom)
		} else {
			center := rect.Center()
			cam.PanX = vw*0.5 - center.X*cam.Zoom
			cam.PanY = vh*0.5 - center.Y*cam.Zoom
		}
		return cam
	}
	cam := c.Camera
	if p.Viewport != nil && p.Viewport.Zoom != nil && isFinite(*p.Viewport.Zoom) && *p.Viewport.Zoom > 0 {
		cam.Zoom = clampF64(*p.Viewport.Zoom, MinZoom, MaxZoom)
	}
	focus := p.FocusPoint()
	cam.PanX = vw*0.5 - focus.X*cam.Zoom
	cam.PanY = vh*0.5 - focus.Y*cam.Zoom
	return cam
}

// SyncPresenceTargets synchronizes animated presence poses with c.Doc.Presences.
func (c *WhiteboardController) SyncPresenceTargets(instant bool) {
	activeIDs := make(map[string]struct{}, len(c.Doc.Presences))
	for i := range c.Doc.Presences {
		activeIDs[c.Doc.Presences[i].ID] = struct{}{}
	}
	for id := range c.PresencePoses {
		if _, ok := activeIDs[id]; !ok {
			delete(c.PresencePoses, id)
		}
	}
	for id := range c.presenceGlides {
		if _, ok := activeIDs[id]; !ok {
			delete(c.presenceGlides, id)
		}
	}
	for i := range c.Doc.Presences {
		p := &c.Doc.Presences[i]
		target := AnimatedPresencePoseFromPresence(p)
		if instant {
			c.PresencePoses[p.ID] = target
			delete(c.presenceGlides, p.ID)
			continue
		}
		current, exists := c.PresencePoses[p.ID]
		if !exists {
			// Initial spawn snaps cleanly without gliding from origin.
			c.PresencePoses[p.ID] = target
			continue
		}
		if existing, hasGlide := c.presenceGlides[p.ID]; hasGlide && poseClose(existing.to, target) {
			continue
		}
		if poseClose(current, target) {
			c.PresencePoses[p.ID] = target
			delete(c.presenceGlides, p.ID)
		} else {
			c.presenceGlides[p.ID] = presenceGlide{
				from:     current,
				to:       target,
				elapsed:  0,
				duration: presenceGlideDuration,
			}
		}
	}
}

// NeedsAnimation reports whether camera glide, element entrance, or presence glide animations are active.
func (c *WhiteboardController) NeedsAnimation() bool {
	return c.cameraTarget != nil || len(c.ElementAppear) > 0 || len(c.presenceGlides) > 0
}

// StepAnimations advances all active animations by dtSecs (or snaps immediately when instant is true).
func (c *WhiteboardController) StepAnimations(dtSecs float64, instant bool) AnimationStepResult {
	dt := clampF64(dtSecs, 0.001, 0.1)
	alphaCam := 1.0
	if !instant {
		alphaCam = clampF64(1.0-math.Exp(-dt/0.10), 0.08, 1.0)
	}

	presenceMoved := false
	if instant {
		if len(c.ElementAppear) > 0 {
			clear(c.ElementAppear)
			presenceMoved = true
		}
		if len(c.presenceGlides) > 0 {
			for id, glide := range c.presenceGlides {
				c.PresencePoses[id] = glide.to
			}
			clear(c.presenceGlides)
			presenceMoved = true
		}
		for i := range c.Doc.Presences {
			p := &c.Doc.Presences[i]
			target := AnimatedPresencePoseFromPresence(p)
			cur, exists := c.PresencePoses[p.ID]
			if !exists {
				c.PresencePoses[p.ID] = target
			} else if !poseClose(cur, target) {
				c.PresencePoses[p.ID] = target
				presenceMoved = true
			}
		}
	} else {
		if len(c.ElementAppear) > 0 {
			dt32 := float32(dt)
			for id, st := range c.ElementAppear {
				if st.Advance(dt32) {
					presenceMoved = true
				}
				if st.IsFinished() {
					delete(c.ElementAppear, id)
				} else {
					c.ElementAppear[id] = st
				}
			}
		}

		if len(c.presenceGlides) > 0 {
			var settledIDs []string
			for id, glide := range c.presenceGlides {
				glide.elapsed += dt
				rawT := clampF64(glide.elapsed/glide.duration, 0, 1)
				eased := easeOutCubicF64(rawT)
				next := glide.to
				if rawT < 1.0 {
					next = lerpPose(glide.from, glide.to, eased)
				}
				settled := rawT >= 1.0 || poseClose(next, glide.to)
				if settled {
					c.PresencePoses[id] = glide.to
					settledIDs = append(settledIDs, id)
				} else {
					c.PresencePoses[id] = next
					c.presenceGlides[id] = glide
				}
				presenceMoved = true
			}
			for _, id := range settledIDs {
				delete(c.presenceGlides, id)
			}
		}
	}

	cameraMoved := false
	if c.cameraTarget != nil {
		targetCam := *c.cameraTarget
		if instant || cameraClose(c.Camera, targetCam) {
			if !cameraClose(c.Camera, targetCam) {
				cameraMoved = true
			}
			c.Camera = targetCam
			c.cameraTarget = nil
		} else {
			next := lerpCamera(c.Camera, targetCam, alphaCam)
			if cameraClose(next, targetCam) {
				c.Camera = targetCam
				c.cameraTarget = nil
			} else {
				c.Camera = next
			}
			cameraMoved = true
		}
	}

	return AnimationStepResult{
		PresenceMoved:  presenceMoved,
		CameraMoved:    cameraMoved,
		StillAnimating: c.NeedsAnimation(),
	}
}

func (c *WhiteboardController) syncFollowCamera(effects *[]ControllerEffect) {
	if c.FollowActor == nil {
		return
	}
	actor := *c.FollowActor
	var found *Presence
	for i := range c.Doc.Presences {
		if c.Doc.Presences[i].ID == actor || c.Doc.Presences[i].Name == actor {
			cp := c.Doc.Presences[i].Clone()
			found = &cp
			break
		}
	}
	if found == nil {
		c.FollowActor = nil
		c.cameraTarget = nil
		*effects = append(*effects, ControllerEffect{Kind: EffectFollowChanged, Follow: nil})
		return
	}
	target := c.ComputeFollowCamera(found)
	if cameraClose(c.Camera, target) {
		c.cameraTarget = nil
	} else if c.SmoothAnimations {
		cp := target
		c.cameraTarget = &cp
	} else {
		c.Camera = target
		c.cameraTarget = nil
		*effects = append(*effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom})
	}
}

// ApplyLivePresences replaces stored presences, merges live updates, and updates follow/glides.
func (c *WhiteboardController) ApplyLivePresences(storePresences, live []Presence) []ControllerEffect {
	c.Doc.Presences = make([]Presence, len(storePresences))
	for i := range storePresences {
		c.Doc.Presences[i] = storePresences[i].Clone()
	}
	MergeLivePresences(&c.Doc, live)
	c.SyncPresenceTargets(!c.SmoothAnimations)
	var effects []ControllerEffect
	c.syncFollowCamera(&effects)
	return effects
}

// SetViewportSize updates viewport dimensions and fits untouched cameras or followed actors.
func (c *WhiteboardController) SetViewportSize(w, h float64) {
	c.ViewportW = math.Max(w, 120.0)
	c.ViewportH = math.Max(h, 120.0)
	if !c.userMovedCamera && len(c.Doc.Elements) > 0 {
		if bounds, ok := c.Doc.ContentBounds(); ok {
			c.Camera.FitBounds(bounds, c.ViewportW, c.ViewportH, 68.0, 1.0)
			return
		}
	}
	if c.FollowActor != nil {
		actor := *c.FollowActor
		for i := range c.Doc.Presences {
			if c.Doc.Presences[i].ID == actor || c.Doc.Presences[i].Name == actor {
				p := c.Doc.Presences[i].Clone()
				target := c.ComputeFollowCamera(&p)
				if c.SmoothAnimations {
					cp := target
					c.cameraTarget = &cp
				} else {
					c.Camera = target
					c.cameraTarget = nil
				}
				break
			}
		}
	}
}

// ApplyRemoteSnapshot replaces c.Doc with nextDoc while preserving local tool, camera, and valid selection.
func (c *WhiteboardController) ApplyRemoteSnapshot(nextDoc BoardDoc) []ControllerEffect {
	c.Doc = nextDoc
	clear(c.ElementAppear)
	c.cameraTarget = nil
	existing := make(map[ElementID]struct{}, len(c.Doc.Elements))
	for i := range c.Doc.Elements {
		existing[c.Doc.Elements[i].ID] = struct{}{}
	}
	kept := c.Selection[:0]
	for _, id := range c.Selection {
		if _, ok := existing[id]; ok {
			kept = append(kept, id)
		}
	}
	c.Selection = kept
	if c.Hovered != nil {
		if _, ok := existing[*c.Hovered]; !ok {
			c.Hovered = nil
		}
	}
	c.RebuildIndex()
	c.SyncPresenceTargets(!c.SmoothAnimations)

	var effects []ControllerEffect
	if !c.userMovedCamera && len(c.Doc.Elements) > 0 {
		if bounds, ok := c.Doc.ContentBounds(); ok {
			c.Camera.FitBounds(bounds, c.ViewportW, c.ViewportH, 68.0, 1.0)
			effects = append(effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom})
		}
	}
	c.syncFollowCamera(&effects)
	return effects
}

// ApplyRemoteDelta applies incremental remote entry updates/deletes, triggers staggered entrance animations, and refits untouched cameras.
func (c *WhiteboardController) ApplyRemoteDelta(updated []WhiteboardEntry, deleted []string, seq int64) []ControllerEffect {
	prevIDs := make(map[ElementID]struct{}, len(c.Doc.Elements))
	for i := range c.Doc.Elements {
		prevIDs[c.Doc.Elements[i].ID] = struct{}{}
	}
	removed := ApplyRemoteEntries(&c.Doc, updated, deleted, seq)
	hadRemovals := len(removed) > 0
	if hadRemovals {
		remSet := idSet(removed)
		kept := c.Selection[:0]
		for _, id := range c.Selection {
			if _, del := remSet[id]; !del {
				kept = append(kept, id)
			}
		}
		c.Selection = kept
		if c.Hovered != nil {
			if _, del := remSet[*c.Hovered]; del {
				c.Hovered = nil
			}
		}
		for id := range c.ElementAppear {
			if _, del := remSet[id]; del {
				delete(c.ElementAppear, id)
			}
		}
	}

	type newElInfo struct {
		id       ElementID
		isStroke bool
	}
	var newElements []newElInfo
	for i := range c.Doc.Elements {
		el := &c.Doc.Elements[i]
		if _, existed := prevIDs[el.ID]; !existed {
			_, isArr := el.Kind.(*ArrowElement)
			_, isPath := el.Kind.(*PathElement)
			newElements = append(newElements, newElInfo{id: el.ID, isStroke: isArr || isPath})
		}
	}

	if c.SmoothAnimations && len(newElements) > 0 {
		count := len(newElements)
		staggerStep := float32(0)
		if count > 1 {
			staggerStep = maxStaggerSpanSecs / float32(count-1)
			if staggerStep > staggerStepSecs {
				staggerStep = staggerStepSecs
			}
		}
		for idx, info := range newElements {
			delay := float32(idx) * staggerStep
			dur := popInDurationSecs
			if info.isStroke {
				dur = strokeRevealDurationSec
			}
			c.ElementAppear[info.id] = NewElementAppearState(delay, dur)
		}
	}

	c.RebuildIndex()

	hasNewBounds := false
	var newBounds Rect2
	for i := range c.Doc.Elements {
		el := &c.Doc.Elements[i]
		if _, existed := prevIDs[el.ID]; existed || el.IsArrow() {
			continue
		}
		b := el.VisualBBox(c.Lookup)
		if !hasNewBounds {
			newBounds = b
			hasNewBounds = true
		} else {
			newBounds = newBounds.Union(b)
		}
	}
	newCount := len(newElements)

	c.SyncPresenceTargets(!c.SmoothAnimations)
	var effects []ControllerEffect
	if !c.userMovedCamera && c.FollowActor == nil && len(c.Doc.Elements) > 0 {
		if allBounds, ok := c.Doc.ContentBounds(); ok {
			target := c.Camera
			if c.SmoothAnimations && !hadRemovals && newCount >= 1 && newCount <= 6 && hasNewBounds {
				target.FitBounds(newBounds, c.ViewportW, c.ViewportH, 160.0, 0.92)
			} else {
				target.FitBounds(allBounds, c.ViewportW, c.ViewportH, 68.0, 1.0)
			}
			if !cameraClose(c.Camera, target) {
				if c.SmoothAnimations {
					cp := target
					c.cameraTarget = &cp
				} else {
					c.Camera = target
					effects = append(effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom})
				}
			}
		}
	}
	c.syncFollowCamera(&effects)
	return effects
}

func lerpF64(a, b, alpha float64) float64 { return a + (b-a)*alpha }

func optF64Close(a, b *float64, eps float64) bool {
	if a == nil && b == nil {
		return true
	}
	if a != nil && b != nil {
		return math.Abs(*a-*b) <= eps
	}
	return false
}

func lerpOptF64(a, b *float64, alpha float64) *float64 {
	if a != nil && b != nil {
		v := lerpF64(*a, *b, alpha)
		return &v
	}
	return cloneF64Ptr(b)
}

func viewportClose(a, b *PresenceViewport) bool {
	if a == nil && b == nil {
		return true
	}
	if a != nil && b != nil {
		return math.Abs(a.X-b.X) <= poseEps &&
			math.Abs(a.Y-b.Y) <= poseEps &&
			math.Abs(a.W-b.W) <= poseEps &&
			math.Abs(a.H-b.H) <= poseEps &&
			optF64Close(a.Zoom, b.Zoom, zoomEps)
	}
	return false
}

func lerpViewport(a, b *PresenceViewport, alpha float64) *PresenceViewport {
	if a != nil && b != nil {
		return &PresenceViewport{
			X:    lerpF64(a.X, b.X, alpha),
			Y:    lerpF64(a.Y, b.Y, alpha),
			W:    lerpF64(a.W, b.W, alpha),
			H:    lerpF64(a.H, b.H, alpha),
			Zoom: lerpOptF64(a.Zoom, b.Zoom, alpha),
		}
	}
	if b == nil {
		return nil
	}
	cp := b.Clone()
	return &cp
}

func poseClose(a, b AnimatedPresencePose) bool {
	return math.Abs(a.X-b.X) <= poseEps &&
		math.Abs(a.Y-b.Y) <= poseEps &&
		optF64Close(a.W, b.W, poseEps) &&
		optF64Close(a.H, b.H, poseEps) &&
		viewportClose(a.Viewport, b.Viewport)
}

func lerpPose(a, b AnimatedPresencePose, alpha float64) AnimatedPresencePose {
	return AnimatedPresencePose{
		X:        lerpF64(a.X, b.X, alpha),
		Y:        lerpF64(a.Y, b.Y, alpha),
		W:        lerpOptF64(a.W, b.W, alpha),
		H:        lerpOptF64(a.H, b.H, alpha),
		Viewport: lerpViewport(a.Viewport, b.Viewport, alpha),
	}
}

func cameraClose(a, b Camera) bool {
	return math.Abs(a.PanX-b.PanX) <= 0.5 &&
		math.Abs(a.PanY-b.PanY) <= 0.5 &&
		math.Abs(a.Zoom-b.Zoom) <= zoomEps
}

func lerpCamera(a, b Camera, alpha float64) Camera {
	return Camera{
		PanX: lerpF64(a.PanX, b.PanX, alpha),
		PanY: lerpF64(a.PanY, b.PanY, alpha),
		Zoom: clampF64(lerpF64(a.Zoom, b.Zoom, alpha), MinZoom, MaxZoom),
	}
}
