package canvas

import (
	"math"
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
