package canvas

import (
	"fmt"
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
	res := ApplyCommand(&c.Doc, &c.History, BoardCommand{Kind: CmdUpdateElement, Updated: &el}, nil, true)
	var effects []ControllerEffect
	c.emitApplyEffects(res, &effects)
	return effects
}

// RunAction executes a BoardAction and returns all resulting ControllerEffects.
func (c *WhiteboardController) RunAction(action BoardAction) []ControllerEffect {
	if eff, ok := c.runEditOrClipboardAction(action); ok {
		return eff
	}
	if eff, ok := c.runArrangeAction(action); ok {
		return eff
	}
	if eff, ok := c.runViewAction(action); ok {
		return eff
	}
	if eff, ok := c.runStyleAction(action); ok {
		return eff
	}
	return nil
}

func (c *WhiteboardController) applyCommandResult(cmd BoardCommand, includeIfRev bool) []ControllerEffect {
	res := ApplyCommand(&c.Doc, &c.History, cmd, nil, includeIfRev)
	var effects []ControllerEffect
	c.emitApplyEffects(res, &effects)
	return effects
}

func (c *WhiteboardController) stepHistory(redo bool) []ControllerEffect {
	var entry HistoryEntry
	var ok bool
	if redo {
		entry, ok = c.History.PopRedo()
	} else {
		entry, ok = c.History.PopUndo()
	}
	if !ok {
		return nil
	}
	var effects []ControllerEffect
	writes := ApplyHistoryStep(&c.Doc, &entry, !redo, true)
	c.RebuildIndex()
	c.pruneEphemeralRefs(&effects)
	effects = append(effects, ControllerEffect{Kind: EffectFlushBatch, Writes: writes})
	c.pushHistoryEffect(&effects)
	return effects
}

func (c *WhiteboardController) copySelectionToClipboard() {
	selSet := idSet(c.Selection)
	c.Clipboard = nil
	for i := range c.Doc.Elements {
		if _, ok := selSet[c.Doc.Elements[i].ID]; ok {
			c.Clipboard = append(c.Clipboard, c.Doc.Elements[i].Clone())
		}
	}
}

func (c *WhiteboardController) pasteClipboard() []ControllerEffect {
	if len(c.Clipboard) == 0 {
		return nil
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
		item.Rev = 0
		item.Z = 0
		item.Locked = false
		item.Translate(32.0, 32.0)
		remapArrowEndpoints(&item, idMap)
		items = append(items, item)
	}
	c.Clipboard = make([]ElementRecord, len(items))
	for i := range items {
		c.Clipboard[i] = items[i].Clone()
	}
	return c.applyCommandResult(BoardCommand{Kind: CmdCreateElements, Elements: items}, false)
}

func (c *WhiteboardController) runEditOrClipboardAction(action BoardAction) ([]ControllerEffect, bool) {
	switch action.Kind {
	case ActionUndo:
		return c.stepHistory(false), true
	case ActionRedo:
		return c.stepHistory(true), true
	case ActionDeleteSelection:
		if len(c.Selection) == 0 {
			return nil, true
		}
		return c.applyCommandResult(BoardCommand{Kind: CmdDeleteElements, IDs: append([]ElementID(nil), c.Selection...)}, true), true
	case ActionDuplicateSelection:
		if len(c.Selection) == 0 {
			return nil, true
		}
		return c.applyCommandResult(BoardCommand{Kind: CmdDuplicateSelection, IDs: append([]ElementID(nil), c.Selection...)}, false), true
	case ActionCopySelection:
		c.copySelectionToClipboard()
		return nil, true
	case ActionCutSelection:
		c.copySelectionToClipboard()
		if len(c.Selection) == 0 {
			return nil, true
		}
		return c.applyCommandResult(BoardCommand{Kind: CmdDeleteElements, IDs: append([]ElementID(nil), c.Selection...)}, true), true
	case ActionPaste:
		return c.pasteClipboard(), true
	}
	return nil, false
}

func (c *WhiteboardController) applyMoveDeltas(deltas []MoveDelta) []ControllerEffect {
	if len(deltas) == 0 {
		return nil
	}
	return c.applyCommandResult(BoardCommand{Kind: CmdMoveElements, Deltas: deltas, IncludeContainerChildren: false}, true)
}

func (c *WhiteboardController) runArrangeAction(action BoardAction) ([]ControllerEffect, bool) {
	switch action.Kind {
	case ActionSelectAll:
		c.Selection = make([]ElementID, len(c.Doc.Elements))
		for i := range c.Doc.Elements {
			c.Selection[i] = c.Doc.Elements[i].ID
		}
		return []ControllerEffect{{Kind: EffectSelectionChanged, Selection: append([]ElementID(nil), c.Selection...)}}, true
	case ActionAlign:
		return c.applyMoveDeltas(ComputeAlignDeltas(&c.Doc, c.Selection, action.AlignOp)), true
	case ActionDistribute:
		return c.applyMoveDeltas(ComputeDistributeDeltas(&c.Doc, c.Selection, action.DistAxis)), true
	case ActionTidyGrid:
		return c.applyMoveDeltas(ComputeTidyGridDeltas(&c.Doc, c.Selection, 36.0)), true
	case ActionReorder:
		if len(c.Selection) == 0 {
			return nil, true
		}
		return c.applyCommandResult(BoardCommand{Kind: CmdReorderZOrder, IDs: append([]ElementID(nil), c.Selection...), Dir: action.ZDir}, true), true
	case ActionGroupSelection:
		return c.applyCommandResult(BoardCommand{Kind: CmdGroupSelection, IDs: append([]ElementID(nil), c.Selection...)}, true), true
	case ActionUngroupSelection:
		return c.applyCommandResult(BoardCommand{Kind: CmdUngroupSelection, IDs: append([]ElementID(nil), c.Selection...)}, true), true
	case ActionToggleLockSelection:
		anyUnlocked := false
		for _, id := range c.Selection {
			if el := c.Doc.Element(id); el != nil && !el.Locked {
				anyUnlocked = true
				break
			}
		}
		return c.applyCommandResult(BoardCommand{Kind: CmdSetLocked, IDs: append([]ElementID(nil), c.Selection...), Locked: anyUnlocked}, true), true
	case ActionWrapInContainer:
		return c.applyCommandResult(BoardCommand{Kind: CmdWrapInContainer, IDs: append([]ElementID(nil), c.Selection...), Title: action.Title}, true), true
	}
	return nil, false
}

func (c *WhiteboardController) fitContentWithMargin(margin, maxZoom float64) []ControllerEffect {
	if bounds, ok := c.Doc.ContentBounds(); ok {
		c.Camera.FitBounds(bounds, c.ViewportW, c.ViewportH, margin, maxZoom)
		return []ControllerEffect{{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom}}
	}
	return nil
}

func (c *WhiteboardController) beginUserCameraMove(effects *[]ControllerEffect) {
	c.userMovedCamera = true
	c.CancelFollow(effects)
}

func (c *WhiteboardController) applyTemplateAction(action BoardAction, effects *[]ControllerEffect) {
	c.CancelFollow(effects)
	copy := TemplateCopyEn()
	if action.TemplateZh {
		copy = TemplateCopyZh()
	}
	doc := BuildTemplateDoc(action.Template, &copy)
	res := ApplyCommand(&c.Doc, &c.History, BoardCommand{Kind: CmdApplyDoc, Doc: &doc}, nil, true)
	c.emitApplyEffects(res, effects)
	c.SyncPresenceTargets(true)
	c.userMovedCamera = false
	if bounds, ok := c.Doc.ContentBounds(); ok {
		c.Camera.FitBounds(bounds, c.ViewportW, c.ViewportH, 68.0, 1.0)
		*effects = append(*effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom})
	}
}

func (c *WhiteboardController) followActorAction(action BoardAction) []ControllerEffect {
	var effects []ControllerEffect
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
		switch {
		case cameraClose(c.Camera, target):
			c.cameraTarget = nil
		case c.SmoothAnimations:
			cp := target
			c.cameraTarget = &cp
		default:
			c.Camera = target
			c.cameraTarget = nil
			effects = append(effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom})
		}
	}
	return effects
}

func (c *WhiteboardController) runViewAction(action BoardAction) ([]ControllerEffect, bool) {
	switch action.Kind {
	case ActionFitToContent:
		effects := []ControllerEffect(nil)
		c.beginUserCameraMove(&effects)
		return append(effects, c.fitContentWithMargin(68.0, 1.0)...), true
	case ActionZoomToSelection:
		effects := []ControllerEffect(nil)
		c.beginUserCameraMove(&effects)
		if bounds, ok := c.SelectionBBox(c.Selection); ok {
			c.Camera.FitBounds(bounds, c.ViewportW, c.ViewportH, 72.0, 1.8)
			effects = append(effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom})
		}
		return effects, true
	case ActionResetZoom:
		effects := []ControllerEffect(nil)
		c.beginUserCameraMove(&effects)
		c.Camera.SetZoomCentered(c.ViewportW, c.ViewportH, 1.0)
		return append(effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom}), true
	case ActionZoomBy:
		effects := []ControllerEffect(nil)
		c.beginUserCameraMove(&effects)
		factor := 1.0 / (1.0 - action.ZoomDelta)
		if action.ZoomDelta >= 0 {
			factor = 1.0 + action.ZoomDelta
		}
		next := clampF64(c.Camera.Zoom*factor, MinZoom, MaxZoom)
		c.Camera.SetZoomCentered(c.ViewportW, c.ViewportH, next)
		return append(effects, ControllerEffect{Kind: EffectViewportChanged, Zoom: c.Camera.Zoom}), true
	case ActionSetSketchMode:
		if c.SketchMode == action.SketchMode {
			return nil, true
		}
		c.SketchMode = action.SketchMode
		return []ControllerEffect{{Kind: EffectSketchModeChanged, SketchMode: action.SketchMode}}, true
	case ActionSetGrid:
		meta := c.Doc.Meta.Clone()
		meta.Grid = action.Grid
		res := ApplyCommand(&c.Doc, &c.History, BoardCommand{Kind: CmdUpdateMeta, Meta: meta}, nil, false)
		var effects []ControllerEffect
		c.emitApplyEffects(res, &effects)
		return append(effects, ControllerEffect{Kind: EffectGridChanged, Grid: action.Grid}), true
	case ActionApplyTemplate:
		var effects []ControllerEffect
		c.applyTemplateAction(action, &effects)
		return effects, true
	case ActionFollowActor:
		return c.followActorAction(action), true
	case ActionAskOrchestrator:
		return []ControllerEffect{{Kind: EffectOpenChatWithSelection, Selection: append([]ElementID(nil), c.Selection...)}}, true
	case ActionExport:
		return []ControllerEffect{{Kind: EffectRequestExport, Format: action.ExportFmt}}, true
	}
	return nil, false
}

func applyFillToElement(el *ElementRecord, fill WbFill) bool {
	switch k := el.Kind.(type) {
	case *ShapeElement:
		k.Fill = fill
		return true
	case *ContainerElement:
		k.Fill = fill
		return true
	case *TimelineElement:
		k.Fill = fill
		return true
	case *TableElement:
		k.Fill = fill
		return true
	case *TextElement:
		f := fill
		k.Fill = &f
		return true
	}
	return false
}

func applyStrokeToElement(el *ElementRecord, stroke StrokeStyle) bool {
	switch k := el.Kind.(type) {
	case *ShapeElement:
		k.StrokeStyle = stroke
		return true
	case *ArrowElement:
		k.Style = stroke
		return true
	}
	return false
}

func applyStickerToElement(el *ElementRecord, sticker *string) bool {
	switch k := el.Kind.(type) {
	case *ShapeElement:
		k.Sticker = cloneStrPtr(sticker)
		k.StickerSVG = nil
		return true
	case *StickerElement:
		if sticker == nil {
			return false
		}
		k.Sticker = *sticker
		return true
	}
	return false
}

func (c *WhiteboardController) runStyleAction(action BoardAction) ([]ControllerEffect, bool) {
	var effects []ControllerEffect
	switch action.Kind {
	case ActionSetFillSelection:
		c.ActiveFill = action.Fill
		c.mutateSelection(&effects, func(el *ElementRecord) bool { return applyFillToElement(el, action.Fill) })
	case ActionSetShapeSelection:
		c.mutateSelection(&effects, func(el *ElementRecord) bool {
			sh, ok := el.Kind.(*ShapeElement)
			if ok {
				sh.Shape = action.Shape
			}
			return ok
		})
	case ActionSetArrowCurveSelection:
		c.mutateSelection(&effects, func(el *ElementRecord) bool {
			arr, ok := el.Kind.(*ArrowElement)
			if ok {
				arr.Curve = action.Curve
			}
			return ok
		})
	case ActionSetStrokeStyleSelection:
		c.mutateSelection(&effects, func(el *ElementRecord) bool { return applyStrokeToElement(el, action.StrokeStyle) })
	case ActionSetStickerSelection:
		c.mutateSelection(&effects, func(el *ElementRecord) bool { return applyStickerToElement(el, action.Sticker) })
	default:
		return nil, false
	}
	return effects, true
}

func (c *WhiteboardController) nudgeSelection(dx, dy float64) []ControllerEffect {
	if len(c.Selection) == 0 {
		return nil
	}
	deltas := make([]MoveDelta, len(c.Selection))
	for i, id := range c.Selection {
		deltas[i] = MoveDelta{ID: id, Delta: Vec2{X: dx, Y: dy}}
	}
	res := ApplyCommand(&c.Doc, &c.History, BoardCommand{
		Kind:                     CmdMoveElements,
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
			writes = append(writes, EncodeElementWrite(el, true))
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

func (c *WhiteboardController) finishCreate(res ApplyResult, effects *[]ControllerEffect) {
	c.emitApplyEffects(res, effects)
	switch c.Tool.Kind {
	case ToolPen, ToolHighlighter, ToolEraser, ToolSelect, ToolHand:
	default:
		c.Tool = SelectTool()
		*effects = append(*effects, ControllerEffect{Kind: EffectToolChanged, Tool: SelectTool()})
	}
}

func (c *WhiteboardController) emitApplyEffects(res ApplyResult, effects *[]ControllerEffect) {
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
		el := MakeStickyOrShape(string(c.freshID("c")), rect.X, rect.Y, ShapeCard, "Milestone", "Details", c.ActiveFill)
		if sh, ok := el.Kind.(*ShapeElement); ok {
			sh.W = math.Max(sh.W, rect.W)
			sh.H = math.Max(sh.H, rect.H)
		}
		return el, true
	case ToolSticky:
		el := MakeStickyOrShape(string(c.freshID("st")), rect.X, rect.Y, ShapeSticky, "Note", "", c.ActiveFill)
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

// WhiteboardController is the headless interaction, history, camera, and animation state machine.
type WhiteboardController struct {
	Doc               BoardDoc
	Spatial           SpatialIndex
	Lookup            map[ElementID]Rect2
	Camera            Camera
	ViewportW         float64
	ViewportH         float64
	Tool              Tool
	Mode              InteractionMode
	Selection         []ElementID
	Hovered           *ElementID
	ActiveGuides      []SnapGuide
	SnapConfig        SnapConfig
	History           UndoHistory
	Clipboard         []ElementRecord
	ActiveFill        WbFill
	ActiveInkColor    string
	ActiveStrokeWidth float32
	FollowActor       *string
	PresencePoses     map[string]AnimatedPresencePose
	presenceGlides    map[string]presenceGlide
	ElementAppear     map[ElementID]ElementAppearState
	SmoothAnimations  bool
	SketchMode        bool
	cameraTarget      *Camera
	nextIDSeq         uint64
	gestureSeq        uint64
	userMovedCamera   bool
}

// NewWhiteboardController initializes a controller for doc.
func NewWhiteboardController(doc BoardDoc) *WhiteboardController {
	lookup := doc.RectLookup()
	spatial := BuildSpatialIndex(&doc)
	poses := make(map[string]AnimatedPresencePose, len(doc.Presences))
	for i := range doc.Presences {
		p := &doc.Presences[i]
		poses[p.ID] = AnimatedPresencePoseFromPresence(p)
	}
	return &WhiteboardController{
		Doc:               doc,
		Spatial:           spatial,
		Lookup:            lookup,
		Camera:            DefaultCamera(),
		ViewportW:         1100.0,
		ViewportH:         720.0,
		Tool:              SelectTool(),
		Mode:              InteractionMode{Kind: ModeIdle},
		SnapConfig:        DefaultSnapConfig(),
		History:           DefaultUndoHistory(),
		ActiveFill:        FillSun,
		ActiveInkColor:    "#a83a2c",
		ActiveStrokeWidth: 3.0,
		PresencePoses:     poses,
		presenceGlides:    make(map[string]presenceGlide),
		ElementAppear:     make(map[ElementID]ElementAppearState),
		nextIDSeq:         1,
		gestureSeq:        1,
	}
}

// MarkUserMovedCamera records that the user manually adjusted the camera so remote deltas won't auto-refit.
func (c *WhiteboardController) MarkUserMovedCamera() {
	c.userMovedCamera = true
}

// RebuildIndex refreshes Lookup and Spatial from c.Doc.
func (c *WhiteboardController) RebuildIndex() {
	c.Lookup = c.Doc.RectLookup()
	c.Spatial = BuildSpatialIndex(&c.Doc)
}

// SetTool switches the active tool and resets any in-flight gesture.
func (c *WhiteboardController) SetTool(tool Tool) []ControllerEffect {
	c.Mode = InteractionMode{Kind: ModeIdle}
	c.ActiveGuides = nil
	c.Tool = tool
	return []ControllerEffect{{Kind: EffectToolChanged, Tool: tool}}
}

func (c *WhiteboardController) pruneEphemeralRefs(effects *[]ControllerEffect) {
	existing := make(map[ElementID]struct{}, len(c.Doc.Elements))
	for i := range c.Doc.Elements {
		existing[c.Doc.Elements[i].ID] = struct{}{}
	}
	prevLen := len(c.Selection)
	kept := c.Selection[:0]
	for _, id := range c.Selection {
		if _, ok := existing[id]; ok {
			kept = append(kept, id)
		}
	}
	c.Selection = kept
	if len(c.Selection) != prevLen {
		*effects = append(*effects, ControllerEffect{
			Kind:      EffectSelectionChanged,
			Selection: append([]ElementID(nil), c.Selection...),
		})
	}
	if c.Hovered != nil {
		if _, ok := existing[*c.Hovered]; !ok {
			c.Hovered = nil
		}
	}
}

// HitTestScreen runs read-only hit testing at screenPos (for hover cursor feedback).
func (c *WhiteboardController) HitTestScreen(screenPos Point2) HitTarget {
	worldPt := c.Camera.ScreenToWorld(screenPos)
	return HitTest(&c.Doc, c.Lookup, c.Selection, c.Hovered, worldPt, c.hitCfg())
}

// SelectionBBox computes the combined bounding box of ids.
func (c *WhiteboardController) SelectionBBox(ids []ElementID) (Rect2, bool) {
	found := false
	var acc Rect2
	for _, id := range ids {
		r, ok := c.Lookup[id]
		if !ok {
			continue
		}
		if !found {
			acc = r
			found = true
		} else {
			acc = acc.Union(r)
		}
	}
	return acc, found
}

func (c *WhiteboardController) freshID(prefix string) ElementID {
	for {
		cand := ElementID(fmt.Sprintf("%s-%d", prefix, c.nextIDSeq))
		c.nextIDSeq++
		if c.Doc.Element(cand) == nil {
			return cand
		}
	}
}

func (c *WhiteboardController) nextCoalesceKey(kind string) string {
	k := fmt.Sprintf("%s-%d", kind, c.gestureSeq)
	c.gestureSeq++
	return k
}

func (c *WhiteboardController) hitCfg() HitConfig {
	cfg := DefaultHitConfig()
	cfg.Zoom = c.Camera.Zoom
	cfg.ShowPorts = c.Tool.Kind == ToolSelect || c.Tool.Kind == ToolArrow
	return cfg
}

// ToolKind selects the active whiteboard pointer tool.
type ToolKind uint8

const (
	ToolSelect ToolKind = iota
	ToolHand
	ToolText
	ToolCallout
	ToolContainer
	ToolCard
	ToolSticky
	ToolShape
	ToolPen
	ToolHighlighter
	ToolEraser
	ToolSticker
	ToolArrow
	ToolTimeline
	ToolTable
)

// Tool represents the active pointer tool (with optional ShapeKind or StickerID parameter).
type Tool struct {
	Kind      ToolKind
	Shape     ShapeKind
	StickerID string
}

// Convenience tool constructors.
func SelectTool() Tool           { return Tool{Kind: ToolSelect} }
func HandTool() Tool             { return Tool{Kind: ToolHand} }
func TextTool() Tool             { return Tool{Kind: ToolText} }
func CalloutTool() Tool          { return Tool{Kind: ToolCallout} }
func ContainerTool() Tool        { return Tool{Kind: ToolContainer} }
func CardTool() Tool             { return Tool{Kind: ToolCard} }
func StickyTool() Tool           { return Tool{Kind: ToolSticky} }
func ShapeTool(s ShapeKind) Tool { return Tool{Kind: ToolShape, Shape: s} }
func PenTool() Tool              { return Tool{Kind: ToolPen} }
func HighlighterTool() Tool      { return Tool{Kind: ToolHighlighter} }
func EraserTool() Tool           { return Tool{Kind: ToolEraser} }
func StickerTool(id string) Tool { return Tool{Kind: ToolSticker, StickerID: id} }
func ArrowTool() Tool            { return Tool{Kind: ToolArrow} }
func TimelineTool() Tool         { return Tool{Kind: ToolTimeline} }
func TableTool() Tool            { return Tool{Kind: ToolTable} }

// Name returns the stable lowercase identifier for inspection and coverage reports.
func (t Tool) Name() string {
	switch t.Kind {
	case ToolSelect:
		return "select"
	case ToolHand:
		return "hand"
	case ToolText:
		return "text"
	case ToolCallout:
		return "callout"
	case ToolContainer:
		return "container"
	case ToolCard:
		return "card"
	case ToolSticky:
		return "sticky"
	case ToolShape:
		switch t.Shape {
		case ShapeRect:
			return "shape:rect"
		case ShapeRounded:
			return "shape:rounded"
		case ShapePill:
			return "shape:pill"
		case ShapeDiamond:
			return "shape:diamond"
		case ShapeEllipse:
			return "shape:ellipse"
		case ShapeTriangle:
			return "shape:triangle"
		case ShapeCylinder:
			return "shape:cylinder"
		case ShapeSticky:
			return "shape:sticky"
		default:
			return "shape:card"
		}
	case ToolPen:
		return "pen"
	case ToolHighlighter:
		return "highlighter"
	case ToolEraser:
		return "eraser"
	case ToolSticker:
		return "sticker"
	case ToolArrow:
		return "arrow"
	case ToolTimeline:
		return "timeline"
	case ToolTable:
		return "table"
	default:
		return "select"
	}
}

// Modifiers captures keyboard modifier state during pointer/wheel/key events.
type Modifiers struct {
	Shift bool
	Alt   bool
	Accel bool
	Space bool
}

// PointerButton identifies primary, secondary, or middle mouse button.
type PointerButton uint8

const (
	PointerPrimary PointerButton = iota
	PointerSecondary
	PointerMiddle
)

// PointerInput carries normalized pointer event parameters.
type PointerInput struct {
	ScreenPos Point2
	Clicks    uint32
	Button    PointerButton
	Modifiers Modifiers
	Pressure  float32
}

// ExportFormat identifies supported whiteboard export formats.
type ExportFormat uint8

const (
	ExportFormatSVG ExportFormat = iota
	ExportFormatPNG
	ExportFormatJSON
	ExportFormatJSONCanvas
)

// InlineEditTarget describes the screen box and initial content for an inline text editor overlay.
type InlineEditTarget struct {
	ID             ElementID
	ScreenRect     Rect2
	Title          string
	Body           string
	MilestoneIndex *int
}

// AnimatedPresencePose holds smoothly interpolated presence coordinates and viewport.
type AnimatedPresencePose struct {
	X        float64
	Y        float64
	W        *float64
	H        *float64
	Viewport *PresenceViewport
}

// AnimatedPresencePoseFromPresence snapshots the target pose of p.
func AnimatedPresencePoseFromPresence(p *Presence) AnimatedPresencePose {
	var vp *PresenceViewport
	if p.Viewport != nil {
		cp := p.Viewport.Clone()
		vp = &cp
	}
	return AnimatedPresencePose{
		X:        p.X,
		Y:        p.Y,
		W:        cloneF64Ptr(p.W),
		H:        cloneF64Ptr(p.H),
		Viewport: vp,
	}
}

// RegionRect returns the interpolated highlight/selection/claim box if valid.
func (pose AnimatedPresencePose) RegionRect(kind PresenceKind) (Rect2, bool) {
	if pose.W == nil || pose.H == nil {
		return ZeroRect, false
	}
	w, h := *pose.W, *pose.H
	if !isFinite(w) || w <= 1.0 || !isFinite(h) || h <= 1.0 {
		return ZeroRect, false
	}
	if !isFinite(pose.X) || !isFinite(pose.Y) || kind == PresenceKindViewport {
		return ZeroRect, false
	}
	return Rect2{X: pose.X, Y: pose.Y, W: w, H: h}, true
}

// AnimationStepResult summarizes one call to StepAnimations.
type AnimationStepResult struct {
	PresenceMoved  bool
	CameraMoved    bool
	StillAnimating bool
}

// ElementAppearState tracks staggered pop-in / stroke-reveal entrance progress for an element.
type ElementAppearState struct {
	DelaySecs    float32
	Progress     float32
	DurationSecs float32
}

// NewElementAppearState constructs an ElementAppearState with clamped delay and duration.
func NewElementAppearState(delaySecs, durationSecs float32) ElementAppearState {
	if delaySecs < 0 {
		delaySecs = 0
	}
	if durationSecs < 0.01 {
		durationSecs = 0.01
	}
	return ElementAppearState{
		DelaySecs:    delaySecs,
		Progress:     0,
		DurationSecs: durationSecs,
	}
}

// IsFinished reports whether delay has elapsed and progress has reached completion.
func (s ElementAppearState) IsFinished() bool {
	return s.DelaySecs <= 0 && s.Progress >= 0.999
}

// Advance steps the animation by dtSecs, returning true if visible progress changed.
func (s *ElementAppearState) Advance(dtSecs float32) bool {
	remaining := dtSecs
	if remaining < 0 {
		remaining = 0
	}
	if s.DelaySecs > 0 {
		if remaining <= s.DelaySecs {
			s.DelaySecs -= remaining
			return false
		}
		remaining -= s.DelaySecs
		s.DelaySecs = 0
	}
	prev := s.Progress
	s.Progress = s.Progress + remaining/s.DurationSecs
	if s.Progress > 1.0 {
		s.Progress = 1.0
	}
	return math.Abs(float64(s.Progress-prev)) > 1e-6 || s.IsFinished()
}

type presenceGlide struct {
	from     AnimatedPresencePose
	to       AnimatedPresencePose
	elapsed  float64
	duration float64
}

// ControllerEffectKind classifies side effects emitted by WhiteboardController.
type ControllerEffectKind uint8

const (
	EffectFlushBatch ControllerEffectKind = iota + 1
	EffectSelectionChanged
	EffectToolChanged
	EffectViewportChanged
	EffectFollowChanged
	EffectOpenInlineEditor
	EffectOpenContextMenu
	EffectOpenChatWithSelection
	EffectRequestExport
	EffectGridChanged
	EffectSketchModeChanged
	EffectHistoryChanged
)

// ControllerEffect is a typed side-effect returned by controller methods for the host UI/store.
type ControllerEffect struct {
	Kind       ControllerEffectKind
	Writes     []WhiteboardWriteInput
	Selection  []ElementID
	Tool       Tool
	Zoom       float64
	Follow     *string
	Inline     *InlineEditTarget
	ScreenPos  Point2
	WorldPos   Point2
	TargetID   *ElementID
	Format     ExportFormat
	Grid       GridStyle
	SketchMode bool
	CanUndo    bool
	CanRedo    bool
}

// BoardActionKind classifies high-level toolbar/shortcut/menu actions.
type BoardActionKind uint8

const (
	ActionUndo BoardActionKind = iota + 1
	ActionRedo
	ActionDeleteSelection
	ActionDuplicateSelection
	ActionCopySelection
	ActionCutSelection
	ActionPaste
	ActionSelectAll
	ActionAlign
	ActionDistribute
	ActionTidyGrid
	ActionReorder
	ActionGroupSelection
	ActionUngroupSelection
	ActionToggleLockSelection
	ActionWrapInContainer
	ActionFitToContent
	ActionZoomToSelection
	ActionResetZoom
	ActionZoomBy
	ActionSetGrid
	ActionSetSketchMode
	ActionSetFillSelection
	ActionSetShapeSelection
	ActionSetArrowCurveSelection
	ActionSetStrokeStyleSelection
	ActionSetStickerSelection
	ActionApplyTemplate
	ActionFollowActor
	ActionAskOrchestrator
	ActionExport
)

// BoardAction represents a single user command executed via RunAction.
type BoardAction struct {
	Kind        BoardActionKind
	AlignOp     AlignOp
	DistAxis    DistributeAxis
	ZDir        ZOrderDir
	Title       string
	ZoomDelta   float64
	Grid        GridStyle
	SketchMode  bool
	Fill        WbFill
	Shape       ShapeKind
	Curve       ArrowCurve
	StrokeStyle StrokeStyle
	Sticker     *string
	Template    TemplateKind
	TemplateZh  bool
	Actor       *string
	ExportFmt   ExportFormat
}

// InteractionModeKind identifies the active pointer state-machine mode.
type InteractionModeKind uint8

const (
	ModeIdle InteractionModeKind = iota
	ModePanning
	ModeMarquee
	ModeDragging
	ModeResizing
	ModeRotating
	ModeDrawingBox
	ModeDrawingInk
	ModeErasing
	ModeConnectingArrow
	ModeDraggingArrowEndpoint
	ModeDraggingTimelineControl
	ModeDraggingTimelineMilestone
)

// AllInteractionModeNames lists all 13 interaction mode state names.
var AllInteractionModeNames = []string{
	"idle",
	"panning",
	"marquee",
	"dragging",
	"resizing",
	"rotating",
	"drawing_box",
	"drawing_ink",
	"erasing",
	"connecting_arrow",
	"dragging_arrow_endpoint",
	"dragging_timeline_control",
	"dragging_timeline_milestone",
}

// InteractionMode holds the active pointer gesture state.
type InteractionMode struct {
	Kind               InteractionModeKind
	LastScreen         Point2
	StartWorld         Point2
	PrevWorld          Point2
	CurWorld           Point2
	AnchorRect         Rect2
	StartRect          Rect2
	IDs                []ElementID
	ID                 ElementID
	Handle             ResizeHandle8
	Center             Point2
	StartAngleDeg      float64
	InitialRotationDeg float64
	MovedAny           bool
	Changed            bool
	OpKey              string
	InkPoints          []StrokePoint
	InkMode            InkMode
	ErasePoints        []Point2
	ErasedIDs          []ElementID
	From               ArrowEndpoint
	SnapTarget         *AnchorSnapTarget
	IsStart            bool
	Index              int
}

// Name returns the stable lowercase name of m.Kind.
func (m InteractionMode) Name() string {
	switch m.Kind {
	case ModeIdle:
		return "idle"
	case ModePanning:
		return "panning"
	case ModeMarquee:
		return "marquee"
	case ModeDragging:
		return "dragging"
	case ModeResizing:
		return "resizing"
	case ModeRotating:
		return "rotating"
	case ModeDrawingBox:
		return "drawing_box"
	case ModeDrawingInk:
		return "drawing_ink"
	case ModeErasing:
		return "erasing"
	case ModeConnectingArrow:
		return "connecting_arrow"
	case ModeDraggingArrowEndpoint:
		return "dragging_arrow_endpoint"
	case ModeDraggingTimelineControl:
		return "dragging_timeline_control"
	case ModeDraggingTimelineMilestone:
		return "dragging_timeline_milestone"
	default:
		return "idle"
	}
}
