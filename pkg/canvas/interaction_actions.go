package canvas

import (
	"math"
	"slices"
	"strings"
)

// CommitInlineEdit commits edited text for id (or a specific timeline milestone).
func (c *WhiteboardController) CommitInlineEdit(id ElementID, title, body string, milestoneIndex *int) []ControllerEffect {
	orig := c.Doc.Element(id)
	if orig == nil || orig.Locked {
		return nil
	}
	el := orig.Clone()
	changed := false
	switch k := el.Kind.(type) {
	case *TextElement:
		changed = k.Label != title
		k.Label = title
	case *ShapeElement:
		changed = k.Title != title || k.Body != body
		k.Title = title
		k.Body = body
	case *ContainerElement:
		changed = k.Title != title
		k.Title = title
	case *ArrowElement:
		clean := strings.TrimSpace(title)
		var next *string
		if clean != "" {
			next = &clean
		}
		changed = !strPtrEqual(k.Label, next)
		k.Label = next
	case *TimelineElement:
		if milestoneIndex != nil && *milestoneIndex >= 0 && *milestoneIndex < len(k.Milestones) {
			changed = k.Milestones[*milestoneIndex].Label != title
			k.Milestones[*milestoneIndex].Label = title
		}
	default:
		return nil
	}
	if !changed {
		return nil
	}
	res := applyCommand(&c.Doc, &c.History, boardCommand{Kind: cmdUpdateElement, Updated: &el}, nil, true)
	var effects []ControllerEffect
	c.emitApplyEffects(res, &effects)
	return effects
}

// RunAction executes a BoardAction and returns all resulting ControllerEffects.
func (c *WhiteboardController) RunAction(action BoardAction) []ControllerEffect {
	var effects []ControllerEffect
	switch action.Kind {
	case ActionUndo:
		if entry, ok := c.History.PopUndo(); ok {
			writes := applyHistoryStep(&c.Doc, &entry, true, true)
			c.RebuildIndex()
			c.pruneEphemeralRefs(&effects)
			effects = append(effects, ControllerEffect{Kind: EffectFlushBatch, Writes: writes})
			c.pushHistoryEffect(&effects)
		}
	case ActionRedo:
		if entry, ok := c.History.PopRedo(); ok {
			writes := applyHistoryStep(&c.Doc, &entry, false, true)
			c.RebuildIndex()
			c.pruneEphemeralRefs(&effects)
			effects = append(effects, ControllerEffect{Kind: EffectFlushBatch, Writes: writes})
			c.pushHistoryEffect(&effects)
		}
	case ActionDeleteSelection:
		if len(c.Selection) > 0 {
			res := applyCommand(&c.Doc, &c.History, boardCommand{
				Kind: cmdDeleteElements,
				IDs:  append([]ElementID(nil), c.Selection...),
			}, nil, true)
			c.emitApplyEffects(res, &effects)
		}
	case ActionDuplicateSelection:
		if len(c.Selection) > 0 {
			res := applyCommand(&c.Doc, &c.History, boardCommand{
				Kind: cmdDuplicateSelection,
				IDs:  append([]ElementID(nil), c.Selection...),
			}, nil, false)
			c.emitApplyEffects(res, &effects)
		}
	case ActionCopySelection:
		selSet := idSet(c.Selection)
		c.Clipboard = nil
		for i := range c.Doc.Elements {
			if _, ok := selSet[c.Doc.Elements[i].ID]; ok {
				c.Clipboard = append(c.Clipboard, c.Doc.Elements[i].Clone())
			}
		}
	case ActionCutSelection:
		selSet := idSet(c.Selection)
		c.Clipboard = nil
		for i := range c.Doc.Elements {
			if _, ok := selSet[c.Doc.Elements[i].ID]; ok {
				c.Clipboard = append(c.Clipboard, c.Doc.Elements[i].Clone())
			}
		}
		if len(c.Selection) > 0 {
			res := applyCommand(&c.Doc, &c.History, boardCommand{
				Kind: cmdDeleteElements,
				IDs:  append([]ElementID(nil), c.Selection...),
			}, nil, true)
			c.emitApplyEffects(res, &effects)
		}
	case ActionPaste:
		c.pasteClipboard(&effects)
	case ActionSelectAll:
		c.Selection = make([]ElementID, len(c.Doc.Elements))
		for i := range c.Doc.Elements {
			c.Selection[i] = c.Doc.Elements[i].ID
		}
		effects = append(effects, ControllerEffect{Kind: EffectSelectionChanged, Selection: append([]ElementID(nil), c.Selection...)})
	case ActionAlign:
		deltas := computeAlignDeltas(&c.Doc, c.Selection, action.AlignOp)
		if len(deltas) > 0 {
			res := applyCommand(&c.Doc, &c.History, boardCommand{
				Kind: cmdMoveElements, Deltas: deltas, IncludeContainerChildren: false,
			}, nil, true)
			c.emitApplyEffects(res, &effects)
		}
	case ActionDistribute:
		deltas := computeDistributeDeltas(&c.Doc, c.Selection, action.DistAxis)
		if len(deltas) > 0 {
			res := applyCommand(&c.Doc, &c.History, boardCommand{
				Kind: cmdMoveElements, Deltas: deltas, IncludeContainerChildren: false,
			}, nil, true)
			c.emitApplyEffects(res, &effects)
		}
	case ActionTidyGrid:
		deltas := computeTidyGridDeltas(&c.Doc, c.Selection, 36.0)
		if len(deltas) > 0 {
			res := applyCommand(&c.Doc, &c.History, boardCommand{
				Kind: cmdMoveElements, Deltas: deltas, IncludeContainerChildren: false,
			}, nil, true)
			c.emitApplyEffects(res, &effects)
		}
	case ActionReorder:
		if len(c.Selection) > 0 {
			res := applyCommand(&c.Doc, &c.History, boardCommand{
				Kind: cmdReorderZOrder, IDs: append([]ElementID(nil), c.Selection...), Dir: action.ZDir,
			}, nil, true)
			c.emitApplyEffects(res, &effects)
		}
	case ActionGroupSelection:
		res := applyCommand(&c.Doc, &c.History, boardCommand{
			Kind: cmdGroupSelection, IDs: append([]ElementID(nil), c.Selection...),
		}, nil, true)
		c.emitApplyEffects(res, &effects)
	case ActionUngroupSelection:
		res := applyCommand(&c.Doc, &c.History, boardCommand{
			Kind: cmdUngroupSelection, IDs: append([]ElementID(nil), c.Selection...),
		}, nil, true)
		c.emitApplyEffects(res, &effects)
	case ActionToggleLockSelection:
		anyUnlocked := false
		for _, id := range c.Selection {
			if el := c.Doc.Element(id); el != nil && !el.Locked {
				anyUnlocked = true
				break
			}
		}
		res := applyCommand(&c.Doc, &c.History, boardCommand{
			Kind: cmdSetLocked, IDs: append([]ElementID(nil), c.Selection...), Locked: anyUnlocked,
		}, nil, true)
		c.emitApplyEffects(res, &effects)
	case ActionWrapInContainer:
		res := applyCommand(&c.Doc, &c.History, boardCommand{
			Kind: cmdWrapInContainer, IDs: append([]ElementID(nil), c.Selection...), Title: action.Title,
		}, nil, true)
		c.emitApplyEffects(res, &effects)
	case ActionFitToContent:
		c.userMovedCamera = true
		c.CancelFollow(&effects)
		if bounds, ok := c.Doc.ContentBounds(); ok {
			c.Camera.FitBounds(bounds, c.ViewportW, c.ViewportH, 68.0, 1.0)
			effects = append(effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom})
		}
	case ActionZoomToSelection:
		c.userMovedCamera = true
		c.CancelFollow(&effects)
		if bounds, ok := c.SelectionBBox(c.Selection); ok {
			c.Camera.FitBounds(bounds, c.ViewportW, c.ViewportH, 72.0, 1.8)
			effects = append(effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom})
		}
	case ActionResetZoom:
		c.userMovedCamera = true
		c.CancelFollow(&effects)
		c.Camera.SetZoomCentered(c.ViewportW, c.ViewportH, 1.0)
		effects = append(effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom})
	case ActionZoomBy:
		c.userMovedCamera = true
		c.CancelFollow(&effects)
		var factor float64
		if action.ZoomDelta >= 0 {
			factor = 1.0 + action.ZoomDelta
		} else {
			factor = 1.0 / (1.0 - action.ZoomDelta)
		}
		next := clampF64(c.Camera.Zoom*factor, MinZoom, MaxZoom)
		c.Camera.SetZoomCentered(c.ViewportW, c.ViewportH, next)
		effects = append(effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom})
	case ActionSetSketchMode:
		if c.SketchMode != action.SketchMode {
			c.SketchMode = action.SketchMode
			effects = append(effects, ControllerEffect{Kind: EffectSketchModeChanged, SketchMode: action.SketchMode})
		}
	case ActionSetGrid:
		meta := c.Doc.Meta.Clone()
		meta.Grid = action.Grid
		res := applyCommand(&c.Doc, &c.History, boardCommand{Kind: cmdUpdateMeta, Meta: meta}, nil, false)
		c.emitApplyEffects(res, &effects)
		effects = append(effects, ControllerEffect{Kind: EffectGridChanged, Grid: action.Grid})
	case ActionSetFillSelection:
		c.ActiveFill = action.Fill
		c.mutateSelection(&effects, func(el *ElementRecord) bool {
			switch k := el.Kind.(type) {
			case *ShapeElement:
				k.Fill = action.Fill
				return true
			case *ContainerElement:
				k.Fill = action.Fill
				return true
			case *TimelineElement:
				k.Fill = action.Fill
				return true
			case *TableElement:
				k.Fill = action.Fill
				return true
			case *TextElement:
				f := action.Fill
				k.Fill = &f
				return true
			default:
				return false
			}
		})
	case ActionSetShapeSelection:
		c.mutateSelection(&effects, func(el *ElementRecord) bool {
			if sh, ok := el.Kind.(*ShapeElement); ok {
				sh.Shape = action.Shape
				return true
			}
			return false
		})
	case ActionSetArrowCurveSelection:
		c.mutateSelection(&effects, func(el *ElementRecord) bool {
			if arr, ok := el.Kind.(*ArrowElement); ok {
				arr.Curve = action.Curve
				return true
			}
			return false
		})
	case ActionSetStrokeStyleSelection:
		c.mutateSelection(&effects, func(el *ElementRecord) bool {
			switch k := el.Kind.(type) {
			case *ShapeElement:
				k.StrokeStyle = action.StrokeStyle
				return true
			case *ArrowElement:
				k.Style = action.StrokeStyle
				return true
			default:
				return false
			}
		})
	case ActionSetStickerSelection:
		c.mutateSelection(&effects, func(el *ElementRecord) bool {
			switch k := el.Kind.(type) {
			case *ShapeElement:
				k.Sticker = cloneStrPtr(action.Sticker)
				k.StickerSVG = nil
				return true
			case *StickerElement:
				if action.Sticker != nil {
					k.Sticker = *action.Sticker
					return true
				}
				return false
			default:
				return false
			}
		})
	case ActionApplyTemplate:
		c.CancelFollow(&effects)
		var copy TemplateCopy
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(action.TemplateLocale)), "zh") {
			copy = TemplateCopyZh()
		} else {
			copy = TemplateCopyEn()
		}
		doc := BuildTemplateDoc(action.Template, &copy)
		res := applyCommand(&c.Doc, &c.History, boardCommand{Kind: cmdApplyDoc, Doc: &doc}, nil, true)
		c.emitApplyEffects(res, &effects)
		c.SyncPresenceTargets(true)
		c.userMovedCamera = false
		if bounds, ok := c.Doc.ContentBounds(); ok {
			c.Camera.FitBounds(bounds, c.ViewportW, c.ViewportH, 68.0, 1.0)
			effects = append(effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom})
		}
	case ActionFollowActor:
		if action.Actor == nil {
			c.CancelFollow(&effects)
			return effects
		}
		name := *action.Actor
		var found *Presence
		for i := range c.Doc.Presences {
			if c.Doc.Presences[i].ID == name || c.Doc.Presences[i].Name == name {
				cp := c.Doc.Presences[i].Clone()
				found = &cp
				break
			}
		}
		canonical := name
		if found != nil {
			canonical = found.ID
		}
		c.FollowActor = new(canonical)
		effects = append(effects, ControllerEffect{Kind: EffectFollowChanged, Follow: new(canonical)})
		if found != nil {
			c.userMovedCamera = true
			target := c.ComputeFollowCamera(found)
			if cameraClose(c.Camera, target) {
				c.cameraTarget = nil
			} else if c.SmoothAnimations {
				cp := target
				c.cameraTarget = &cp
			} else {
				c.Camera = target
				c.cameraTarget = nil
				effects = append(effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom})
			}
		}
	case ActionAskOrchestrator:
		effects = append(effects, ControllerEffect{
			Kind:      EffectOpenChatWithSelection,
			Selection: append([]ElementID(nil), c.Selection...),
		})
	case ActionExport:
		effects = append(effects, ControllerEffect{Kind: EffectRequestExport, Format: action.ExportFmt})
	}
	return effects
}

func (c *WhiteboardController) pasteClipboard(effects *[]ControllerEffect) {
	if len(c.Clipboard) == 0 {
		return
	}
	idMap := make(map[ElementID]ElementID, len(c.Clipboard))
	snapshot := make([]ElementRecord, len(c.Clipboard))
	for i := range c.Clipboard {
		snapshot[i] = c.Clipboard[i].Clone()
		idMap[snapshot[i].ID] = c.freshID("p")
	}
	items := make([]ElementRecord, 0, len(snapshot))
	for _, item := range snapshot {
		if nid, ok := idMap[item.ID]; ok {
			item.ID = nid
		}
		item.Rev, item.Z, item.Locked = 0, 0, false
		item.Translate(32.0, 32.0)
		remapArrowEndpoints(&item, idMap)
		items = append(items, item)
	}
	c.Clipboard = make([]ElementRecord, len(items))
	for i := range items {
		c.Clipboard[i] = items[i].Clone()
	}
	res := applyCommand(&c.Doc, &c.History, boardCommand{Kind: cmdCreateElements, Elements: items}, nil, false)
	c.emitApplyEffects(res, effects)
}

func remapArrowEndpoints(item *ElementRecord, idMap map[ElementID]ElementID) {
	arr, ok := item.Kind.(*ArrowElement)
	if !ok {
		return
	}
	if arr.From.Bound {
		if mapped, ok := idMap[arr.From.ID]; ok {
			arr.From.ID = mapped
		}
	}
	if arr.To.Bound {
		if mapped, ok := idMap[arr.To.ID]; ok {
			arr.To.ID = mapped
		}
	}
}

func (c *WhiteboardController) nudgeSelection(dx, dy float64) []ControllerEffect {
	if len(c.Selection) == 0 {
		return nil
	}
	deltas := make([]moveDelta, len(c.Selection))
	for i, id := range c.Selection {
		deltas[i] = moveDelta{ID: id, Delta: Vec2{X: dx, Y: dy}}
	}
	res := applyCommand(&c.Doc, &c.History, boardCommand{
		Kind:                     cmdMoveElements,
		Deltas:                   deltas,
		IncludeContainerChildren: true,
	}, nil, true)
	var effects []ControllerEffect
	c.emitApplyEffects(res, &effects)
	return effects
}

func (c *WhiteboardController) mutateSelection(effects *[]ControllerEffect, f func(*ElementRecord) bool) {
	var writes []WhiteboardWriteInput
	var deltas []ElementDelta
	for _, id := range c.Selection {
		el := c.Doc.Element(id)
		if el == nil || el.Locked {
			continue
		}
		before := el.Clone()
		if f(el) {
			writes = append(writes, encodeElementWrite(el, true))
			after := el.Clone()
			deltas = append(deltas, ElementDelta{ID: el.ID, Before: &before, After: &after})
		}
	}
	if len(deltas) > 0 {
		c.History.Push(HistoryEntry{
			Label:         "Style",
			ElementDeltas: deltas,
		})
		c.RebuildIndex()
		*effects = append(*effects, ControllerEffect{Kind: EffectFlushBatch, Writes: writes})
		c.pushHistoryEffect(effects)
	}
}

func (c *WhiteboardController) finishCreate(res applyResult, effects *[]ControllerEffect) {
	c.emitApplyEffects(res, effects)
	switch c.Tool.Kind {
	case ToolPen, ToolHighlighter, ToolEraser, ToolSelect, ToolHand:
	default:
		c.Tool = SelectTool()
		*effects = append(*effects, ControllerEffect{Kind: EffectToolChanged, Tool: SelectTool()})
	}
}

func (c *WhiteboardController) emitApplyEffects(res applyResult, effects *[]ControllerEffect) {
	c.RebuildIndex()
	if res.SelectedIDs != nil {
		c.Selection = append([]ElementID(nil), (*res.SelectedIDs)...)
		*effects = append(*effects, ControllerEffect{
			Kind:      EffectSelectionChanged,
			Selection: append([]ElementID(nil), c.Selection...),
		})
	}
	c.pruneEphemeralRefs(effects)
	if len(res.Writes) > 0 {
		*effects = append(*effects, ControllerEffect{Kind: EffectFlushBatch, Writes: res.Writes})
	}
	c.pushHistoryEffect(effects)
}

func (c *WhiteboardController) pushHistoryEffect(effects *[]ControllerEffect) {
	*effects = append(*effects, ControllerEffect{
		Kind:    EffectHistoryChanged,
		CanUndo: c.History.CanUndo(),
		CanRedo: c.History.CanRedo(),
	})
}

func (c *WhiteboardController) updateSelectionOnClick(id ElementID, shift bool, effects *[]ControllerEffect) {
	if shift {
		found := -1
		for i, x := range c.Selection {
			if x == id {
				found = i
				break
			}
		}
		if found >= 0 {
			c.Selection = append(c.Selection[:found], c.Selection[found+1:]...)
		} else {
			c.Selection = append(c.Selection, id)
		}
		*effects = append(*effects, ControllerEffect{
			Kind:      EffectSelectionChanged,
			Selection: append([]ElementID(nil), c.Selection...),
		})
	} else {
		contains := slices.Contains(c.Selection, id)
		if !contains {
			c.Selection = []ElementID{id}
			*effects = append(*effects, ControllerEffect{
				Kind:      EffectSelectionChanged,
				Selection: []ElementID{id},
			})
		}
	}
}

func (c *WhiteboardController) expandGroupAndSelection() []ElementID {
	groupIDs := make(map[string]struct{})
	for _, id := range c.Selection {
		if el := c.Doc.Element(id); el != nil && el.GroupID != nil {
			groupIDs[*el.GroupID] = struct{}{}
		}
	}
	if len(groupIDs) == 0 {
		return append([]ElementID(nil), c.Selection...)
	}
	set := idSet(c.Selection)
	for i := range c.Doc.Elements {
		el := &c.Doc.Elements[i]
		if el.GroupID != nil {
			if _, ok := groupIDs[*el.GroupID]; ok {
				set[el.ID] = struct{}{}
			}
		}
	}
	out := make([]ElementID, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func (c *WhiteboardController) buildNewElementInBox(tool Tool, rect Rect2) (ElementRecord, bool) {
	switch tool.Kind {
	case ToolText:
		return NewElementRecord(c.freshID("t"), &TextElement{
			X: rect.X, Y: rect.Y, W: math.Max(rect.W, 220.0), H: math.Max(rect.H, 40.0),
			Variant: TextTitle, Label: "Title", Align: TextAlignLeft,
		}), true
	case ToolCallout:
		return NewElementRecord(c.freshID("co"), &TextElement{
			X: rect.X, Y: rect.Y, W: math.Max(rect.W, 220.0), H: math.Max(rect.H, 48.0),
			Variant: TextCallout, Label: "Key note or blocker", Icon: new("!"), Align: TextAlignLeft,
		}), true
	case ToolContainer:
		return NewElementRecord(c.freshID("z"), &ContainerElement{
			X: rect.X, Y: rect.Y, W: math.Max(rect.W, 280.0), H: math.Max(rect.H, 180.0),
			Title: "Section", Fill: FillSide,
		}), true
	case ToolCard:
		el := makeStickyOrShape(string(c.freshID("c")), rect.X, rect.Y, ShapeCard, "Milestone", "Details", c.ActiveFill)
		if sh, ok := el.Kind.(*ShapeElement); ok {
			sh.W = math.Max(sh.W, rect.W)
			sh.H = math.Max(sh.H, rect.H)
		}
		return el, true
	case ToolSticky:
		el := makeStickyOrShape(string(c.freshID("st")), rect.X, rect.Y, ShapeSticky, "Note", "", c.ActiveFill)
		if sh, ok := el.Kind.(*ShapeElement); ok {
			sh.W = math.Max(sh.W, rect.W)
			sh.H = math.Max(sh.H, rect.H)
		}
		return el, true
	case ToolShape:
		return NewElementRecord(c.freshID("sh"), &ShapeElement{
			X: rect.X, Y: rect.Y, W: math.Max(rect.W, 140.0), H: math.Max(rect.H, 84.0),
			Shape: tool.Shape, Title: "Node", Fill: c.ActiveFill,
			StrokeStyle: StrokeSolid, Align: TextAlignCenter,
		}), true
	case ToolTimeline:
		y := rect.Center().Y
		x0 := rect.X
		x1 := math.Max(rect.Right(), rect.X+560.0)
		return NewElementRecord(c.freshID("tl"), &TimelineElement{
			X: x0, Y: y - 40.0, W: x1 - x0, H: 80.0, Fill: FillPeach,
			Points: []Point2{
				{X: x0, Y: y + 18.0},
				{X: x0 + (x1-x0)*0.5, Y: y - 4.0},
				{X: x1, Y: y - 22.0},
			},
			Milestones: []TimelineMilestone{
				{T: new(0.1), Label: "Day 1", Kind: MilestoneMajor},
				{T: new(0.5), Label: "2", Kind: MilestoneMinor, Caption: new("Milestone")},
				{T: new(0.9), Label: "Day 7", Kind: MilestoneMajor},
			},
		}), true
	case ToolTable:
		return NewElementRecord(c.freshID("tb"), &TableElement{
			X: rect.X, Y: rect.Y, W: math.Max(rect.W, 360.0), H: math.Max(rect.H, 150.0),
			Headers: []string{"Item", "Status", "Notes"},
			Rows: [][]string{
				{"Step 1", "Ready", "Scoped"},
				{"Step 2", "Active", "In review"},
			},
			Fill: FillDefault,
		}), true
	default:
		return ElementRecord{}, false
	}
}

func (c *WhiteboardController) buildInlineTarget(id ElementID, milestoneIndex *int) (*InlineEditTarget, bool) {
	el := c.Doc.Element(id)
	if el == nil || el.Locked {
		return nil, false
	}
	var worldRect Rect2
	switch k := el.Kind.(type) {
	case *ArrowElement:
		g, ok := RouteArrow(k.From, k.To, k.Bends, k.Curve, c.Lookup)
		if !ok {
			return nil, false
		}
		pos := g.LabelPos
		if p, ok := ResolveArrowLabelPositions(&c.Doc, c.Lookup)[id]; ok {
			pos = p
		}
		worldRect = Rect2{X: pos.X - 80.0, Y: pos.Y - 16.0, W: 160.0, H: 32.0}
	case *TimelineElement:
		if milestoneIndex == nil || *milestoneIndex < 0 || *milestoneIndex >= len(k.Milestones) {
			return nil, false
		}
		m := k.Milestones[*milestoneIndex]
		var pt Point2
		if m.Pos != nil {
			pt = *m.Pos
		} else {
			t := 0.5
			if m.T != nil {
				t = *m.T
			}
			pt = SamplePolyline(k.Points, t)
		}
		worldRect = Rect2{X: pt.X - 70.0, Y: pt.Y - 18.0, W: 140.0, H: 36.0}
	default:
		r, ok := c.Lookup[id]
		if !ok {
			return nil, false
		}
		worldRect = r
	}

	tl := c.Camera.WorldToScreen(Point2{X: worldRect.X, Y: worldRect.Y})
	br := c.Camera.WorldToScreen(Point2{X: worldRect.Right(), Y: worldRect.Bottom()})
	screenRect := Rect2FromCorners(tl, br)

	var title, body string
	switch k := el.Kind.(type) {
	case *TextElement:
		title = k.Label
	case *ShapeElement:
		title, body = k.Title, k.Body
	case *ContainerElement:
		title = k.Title
	case *ArrowElement:
		if k.Label != nil {
			title = *k.Label
		}
	case *TimelineElement:
		if milestoneIndex == nil || *milestoneIndex < 0 || *milestoneIndex >= len(k.Milestones) {
			return nil, false
		}
		m := k.Milestones[*milestoneIndex]
		title = m.Label
		if m.Caption != nil {
			body = *m.Caption
		}
	default:
		return nil, false
	}

	var msIdx *int
	if milestoneIndex != nil {
		v := *milestoneIndex
		msIdx = &v
	}
	return &InlineEditTarget{
		ID:             id,
		ScreenRect:     screenRect,
		Title:          title,
		Body:           body,
		MilestoneIndex: msIdx,
	}, true
}
