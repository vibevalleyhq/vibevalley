package views

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
	wb "vibevalley.dev/vibevalley/kit/whiteboard"
)

func newDefaultWhiteboardController() *wb.WhiteboardController {
	doc := wb.NewBoardDoc("网关高并发鉴权与主从容灾架构")
	doc.Meta.Grid = wb.GridDots

	n1 := wb.NewElementRecord("wb-node-crdt", &wb.ShapeElement{
		X:     70,
		Y:     70,
		W:     230,
		H:     112,
		Shape: wb.ShapeRounded,
		Title: "core-gateway 鉴权层",
		Body:  "OAuth2 PKCE + Refresh 防重放锁",
		Fill:  wb.FillLeaf,
	})
	n2 := wb.NewElementRecord("wb-node-note", &wb.ShapeElement{
		X:     360,
		Y:     70,
		W:     230,
		H:     112,
		Shape: wb.ShapeRounded,
		Title: "Redis / Outbox 降级",
		Body:  "租户级 KeyLock + 429 退避策略",
		Fill:  wb.FillSun,
	})
	n3 := wb.NewElementRecord("wb-node-ui", &wb.ShapeElement{
		X:     215,
		Y:     240,
		W:     240,
		H:     112,
		Shape: wb.ShapeCard,
		Title: "console-web 审批台",
		Body:  "429 退避横幅 + 会话续期弹窗",
		Fill:  wb.FillWater,
	})
	doc.Elements = []wb.ElementRecord{n1, n2, n3}

	status := "正在审阅鉴权容灾链路"
	doc.Presences = []wb.Presence{
		{
			ID:     "agent-codex",
			Name:   "沈括",
			Kind:   wb.PresenceKindCursor,
			Color:  wb.PresenceCoral,
			X:      455,
			Y:      125,
			Status: &status,
		},
	}

	return wb.NewWhiteboardController(doc)
}

func (st *notesViewState) persistWhiteboardRPC(s *shell.Shell, summary string) {
	noteID := st.SelectedNoteID.Get()
	st.mu.Lock()
	ctrl := st.WBCtrl
	var encoded string
	var encErr error
	if ctrl != nil {
		encoded, encErr = wb.EncodeBoardJSON(&ctrl.Doc)
	}
	st.mu.Unlock()
	if encErr == nil && encoded != "" {
		entryPath := protocol.TypeSpec(protocol.NoteTypeCanvas).EntryPath
		st.writeNoteFileRPC(s, noteID, entryPath, encoded, summary)
	}
	st.emitPresenceRPC(s, noteID, "canvas:"+noteID, summary)
}

func (st *notesViewState) addWhiteboardElementRPC(s *shell.Shell, sticky bool) wb.ElementID {
	st.mu.Lock()
	if st.WBCtrl == nil {
		st.WBCtrl = newDefaultWhiteboardController()
	}
	ctrl := st.WBCtrl
	st.WBNextElementSeq++
	seq := st.WBNextElementSeq
	offset := float64((seq % 5) * 44)
	var id wb.ElementID
	var rec wb.ElementRecord
	if sticky {
		id = wb.ElementID(fmt.Sprintf("wb-sticky-%d", seq))
		rec = wb.NewElementRecord(id, &wb.ShapeElement{
			X:     120 + offset,
			Y:     380 + offset*0.4,
			W:     180,
			H:     110,
			Shape: wb.ShapeSticky,
			Title: fmt.Sprintf("便签 %d", seq),
			Body:  "点击或拖拽调整位置",
			Fill:  wb.FillSun,
		})
	} else {
		id = wb.ElementID(fmt.Sprintf("wb-shape-%d", seq))
		rec = wb.NewElementRecord(id, &wb.ShapeElement{
			X:     520 + offset,
			Y:     220 + offset*0.4,
			W:     210,
			H:     104,
			Shape: wb.ShapeRounded,
			Title: fmt.Sprintf("新增节点 %d", seq),
			Body:  "支持连线、移动与撤销",
			Fill:  wb.FillLeaf,
		})
	}
	wb.ApplyCommand(&ctrl.Doc, &ctrl.History, wb.BoardCommand{
		Kind:     wb.CmdCreateElements,
		Elements: []wb.ElementRecord{rec},
	}, nil, false)
	ctrl.Selection = []wb.ElementID{id}
	ctrl.RebuildIndex()
	st.LastStatusMsg = "已添加白板元素 " + string(id)
	st.mu.Unlock()

	st.persistWhiteboardRPC(s, "add element "+string(id))
	st.bump(s)
	return id
}

func (st *notesViewState) connectWhiteboardNodesRPC(s *shell.Shell) wb.ElementID {
	st.mu.Lock()
	if st.WBCtrl == nil {
		st.WBCtrl = newDefaultWhiteboardController()
	}
	ctrl := st.WBCtrl
	var shapeIDs []wb.ElementID
	for _, el := range ctrl.Doc.Elements {
		if !el.IsArrow() {
			shapeIDs = append(shapeIDs, el.ID)
		}
	}
	if len(shapeIDs) < 2 {
		st.mu.Unlock()
		return ""
	}
	fromID := shapeIDs[len(shapeIDs)-2]
	toID := shapeIDs[len(shapeIDs)-1]
	st.WBNextElementSeq++
	arrowID := wb.ElementID(fmt.Sprintf("wb-arrow-%d", st.WBNextElementSeq))
	arrow := wb.NewElementRecord(arrowID, &wb.ArrowElement{
		From:        wb.BoundEndpointSide(fromID, wb.AnchorE),
		To:          wb.BoundEndpointSide(toID, wb.AnchorW),
		Curve:       wb.ArrowStraight,
		Style:       wb.StrokeSolid,
		StartHead:   wb.ArrowHeadNone,
		EndHead:     wb.ArrowHeadArrow,
		Stroke:      new("#4D7A2A"),
		StrokeWidth: 1.8,
	})
	wb.ApplyCommand(&ctrl.Doc, &ctrl.History, wb.BoardCommand{
		Kind:     wb.CmdCreateElements,
		Elements: []wb.ElementRecord{arrow},
	}, nil, false)
	ctrl.Selection = []wb.ElementID{arrowID}
	ctrl.RebuildIndex()
	st.LastStatusMsg = fmt.Sprintf("已连接 %s -> %s", fromID, toID)
	st.mu.Unlock()

	st.persistWhiteboardRPC(s, "connect "+string(fromID)+"->"+string(toID))
	st.bump(s)
	return arrowID
}

func (st *notesViewState) moveWhiteboardSelectionRPC(s *shell.Shell, dx, dy float64) bool {
	st.mu.Lock()
	if st.WBCtrl == nil {
		st.WBCtrl = newDefaultWhiteboardController()
	}
	ctrl := st.WBCtrl
	targets := append([]wb.ElementID(nil), ctrl.Selection...)
	if len(targets) == 0 && len(ctrl.Doc.Elements) > 0 {
		for i := len(ctrl.Doc.Elements) - 1; i >= 0; i-- {
			if !ctrl.Doc.Elements[i].IsArrow() {
				targets = []wb.ElementID{ctrl.Doc.Elements[i].ID}
				break
			}
		}
	}
	if len(targets) == 0 {
		st.mu.Unlock()
		return false
	}
	deltas := make([]wb.MoveDelta, len(targets))
	for i, id := range targets {
		deltas[i] = wb.MoveDelta{ID: id, Delta: wb.Vec2{X: dx, Y: dy}}
	}
	wb.ApplyCommand(&ctrl.Doc, &ctrl.History, wb.BoardCommand{
		Kind:                     wb.CmdMoveElements,
		Deltas:                   deltas,
		IncludeContainerChildren: true,
	}, nil, false)
	ctrl.Selection = targets
	ctrl.RebuildIndex()
	st.LastStatusMsg = fmt.Sprintf("已移动 %d 个白板元素", len(targets))
	st.mu.Unlock()

	st.persistWhiteboardRPC(s, "move whiteboard selection")
	st.bump(s)
	return true
}

func (st *notesViewState) undoRedoWhiteboardRPC(s *shell.Shell, redo bool) {
	st.mu.Lock()
	if st.WBCtrl == nil {
		st.mu.Unlock()
		return
	}
	action := wb.BoardAction{Kind: wb.ActionUndo}
	summary := "whiteboard undo"
	if redo {
		action.Kind = wb.ActionRedo
		summary = "whiteboard redo"
	}
	st.WBCtrl.RunAction(action)
	st.WBCtrl.RebuildIndex()
	st.LastStatusMsg = summary
	st.mu.Unlock()

	st.persistWhiteboardRPC(s, summary)
	st.bump(s)
}

func (st *notesViewState) applyCanvasTemplateRPC(s *shell.Shell, tpl protocol.WhiteboardMeetingTemplateId) {
	noteID := st.SelectedNoteID.Get()
	mode := protocol.WhiteboardTemplateModeApply
	origin := "human:desktop"
	summary := "apply template " + string(tpl)
	_, _ = st.callNoteRPC(s, protocol.EndpointNoteCanvasApplyTemplate.Op(), protocol.NoteCanvasApplyTemplateRequest{
		ID:       protocol.NoteId(noteID),
		Template: tpl,
		Mode:     &mode,
		Origin:   &origin,
		Summary:  &summary,
	})

	kitTpl := wb.TemplateArchitecture
	switch tpl {
	case protocol.WhiteboardMeetingTemplateIdKickoff:
		kitTpl = wb.TemplateTimeline
	case protocol.WhiteboardMeetingTemplateIdBrainstorm:
		kitTpl = wb.TemplateWorkshop
	case protocol.WhiteboardMeetingTemplateIdRetro:
		kitTpl = wb.TemplateQuadrant
	}

	st.mu.Lock()
	if st.WBCtrl == nil {
		st.WBCtrl = newDefaultWhiteboardController()
	}
	st.WBCtrl.RunAction(wb.BoardAction{
		Kind:       wb.ActionApplyTemplate,
		Template:   kitTpl,
		TemplateZh: !nfIsEn(s),
	})
	st.WBCtrl.RebuildIndex()
	st.WBCamera.Reset()
	st.WBTemplateOpen = false
	st.WBLastTemplate = tpl
	st.LastStatusMsg = "已应用白板模板: " + string(tpl)
	st.mu.Unlock()

	st.emitPresenceRPC(s, noteID, "template:"+string(tpl), summary)
	st.bump(s)
}

// renderNotesWhiteboardView mounts the embedded kit/whiteboard engine on a light Papertrails canvas
// with a floating pure-white tool pill, template picker, undo/redo, zoom/reset pill, and CanvasGuidance.
func renderNotesWhiteboardView(p components.Palette, s *shell.Shell, st *notesViewState) {
	c := nfColors(p)

	st.mu.Lock()
	if st.WBCtrl == nil {
		st.WBCtrl = newDefaultWhiteboardController()
	}
	ctrl := st.WBCtrl
	activeTool := ctrl.Tool
	guidance := st.WBGuidance
	followActive := st.WBFollowActive
	templateOpen := st.WBTemplateOpen
	canUndo := ctrl.History.CanUndo()
	canRedo := ctrl.History.CanRedo()
	zoomPct := int(st.WBCamera.Zoom * 100)
	elemCount := len(ctrl.Doc.Elements)
	st.mu.Unlock()

	dark := p.Dark

	myui.Column().
		Label("notes-whiteboard-view").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(c.warmPageBg)).
		Children(func() {
			if guidance.Banner != "" || followActive {
				myui.Row().
					Label("whiteboard-guidance-banner").
					Style(
						style.PaddingX(14),
						style.PaddingY(7),
						style.Gap(8),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.Background(c.sugBg),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(c.sugBorder),
					).
					Children(func() {
						bannerText := guidance.Banner
						if bannerText == "" && followActive {
							bannerText = nfTr(s, "正在跟随沈括视口", "Following agent viewport")
						}
						myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
							components.Tag(nfTr(s, "画布导览", "Guidance"), components.TagToneWait, p)
							myui.Text(bannerText).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.TextColor(c.ink),
							)
						})
						components.ActionButton(nfTr(s, "退出导览", "Clear"), components.ButtonGhost, p).
							Label("wb-clear-guidance").
							OnClick(func() {
								st.mu.Lock()
								st.WBGuidance.Clear()
								st.WBFollowActive = false
								st.mu.Unlock()
								st.bump(s)
							})
					})
			}

			surfaces.CanvasHost(p, surfaces.CanvasHostOptions{
				Label:         "whiteboard-host",
				Kind:          surfaces.HostWhiteboard,
				Camera:        &st.WBCamera,
				EnablePanZoom: activeTool.Kind == wb.ToolHand,
				OnPointer: func(ev myui.PointerEvent, _, _ float32) {
					input := wb.PointerInput{
						ScreenPos: wb.Point2{X: float64(ev.X), Y: float64(ev.Y)},
						Clicks:    1,
						Button:    wb.PointerPrimary,
					}
					var effects []wb.ControllerEffect
					st.mu.Lock()
					if st.WBCtrl != nil {
						switch ev.Kind {
						case myui.PointerPress:
							effects = st.WBCtrl.HandlePointerDown(input)
						case myui.PointerMove:
							effects = st.WBCtrl.HandlePointerMove(input)
						case myui.PointerRelease:
							effects = st.WBCtrl.HandlePointerUp(input)
						}
					}
					st.mu.Unlock()
					flushed := false
					for _, eff := range effects {
						if eff.Kind == wb.EffectFlushBatch {
							flushed = true
						}
					}
					if flushed {
						st.persistWhiteboardRPC(s, "canvas pointer edit")
					}
					if len(effects) > 0 {
						st.bump(s)
					}
				},
				Draw: func(painter *myui.Painter, viewport myui.Rect, cam surfaces.CameraState) {
					st.mu.Lock()
					ctrl := st.WBCtrl
					ctrl.ViewportW = float64(viewport.W)
					ctrl.ViewportH = float64(viewport.H)
					ctrl.Camera = wb.Camera{
						PanX: float64(cam.PanX),
						PanY: float64(cam.PanY),
						Zoom: float64(cam.Zoom),
					}
					g := st.WBGuidance
					st.mu.Unlock()

					wb.PaintBoardFrame(painter, &wb.FramePaintInput{
						Controller: ctrl,
						Viewport:   viewport,
						Dark:       dark,
						Guidance:   &g,
					})
				},
				OverlayHUD: func() {
					renderWhiteboardHUD(p, c, s, st, activeTool, followActive, templateOpen, canUndo, canRedo, zoomPct, elemCount)
				},
			})
		})
}

func nfWhitePill(c nfPalette, fn func()) myui.Element {
	return myui.Row().
		Style(
			style.Gap(4),
			style.PaddingX(7),
			style.PaddingY(4),
			style.Align(style.Center),
			style.Radius(11),
			style.Background(c.canvasBg),
			style.BorderWidth(1),
			style.BorderColor(c.border),
			style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: style.RGBA(0x1C, 0x19, 0x17, 0.10)}),
		).
		Children(fn)
}

func renderWhiteboardHUD(
	p components.Palette,
	c nfPalette,
	s *shell.Shell,
	st *notesViewState,
	activeTool wb.Tool,
	followActive bool,
	templateOpen bool,
	canUndo bool,
	canRedo bool,
	zoomPct int,
	elemCount int,
) {
	tools := []struct {
		id    string
		icon  string
		label string
		tool  wb.Tool
	}{
		{"select", "wbCursor", nfTr(s, "选择", "Select"), wb.SelectTool()},
		{"hand", "wbHand", nfTr(s, "抓手", "Hand"), wb.HandTool()},
		{"rect", "wbRect", nfTr(s, "矩形", "Rect"), wb.ShapeTool(wb.ShapeRect)},
		{"sticky", "wbSticky", nfTr(s, "便签", "Sticky"), wb.StickyTool()},
		{"arrow", "wbArrow", nfTr(s, "连线", "Arrow"), wb.ArrowTool()},
		{"pen", "wbPen", nfTr(s, "画笔", "Pen"), wb.PenTool()},
	}

	myui.Column().
		Label("whiteboard-hud").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Padding(14), style.Justify(style.SpaceBetween)).
		Children(func() {
			// Top floating guidance, template picker, undo/redo & zoom pills
			myui.Column().Style(style.Gap(8)).Children(func() {
				myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
					nfWhitePill(c, func() {
						components.PillBadge(fmt.Sprintf("%d %s", elemCount, nfTr(s, "个节点", "nodes")), p)
						components.PillDivider(p)
						nfWhitePillBtn(c, nfTr(s, "模板", "Templates"), "wb-template-menu", "notes", templateOpen, func() {
							st.mu.Lock()
							st.WBTemplateOpen = !st.WBTemplateOpen
							st.mu.Unlock()
							st.bump(s)
						})
						nfWhitePillBtn(c, nfTr(s, "撤销", "Undo"), "wb-undo", "", canUndo, func() {
							st.undoRedoWhiteboardRPC(s, false)
						})
						nfWhitePillBtn(c, nfTr(s, "重做", "Redo"), "wb-redo", "", canRedo, func() {
							st.undoRedoWhiteboardRPC(s, true)
						})
						components.PillDivider(p)
						nfWhitePillBtn(c, nfTr(s, "聚焦鉴权层", "Focus CRDT"), "wb-guidance-focus", "", false, func() {
							st.mu.Lock()
							st.WBGuidance.FocusElement("wb-node-crdt", "已聚焦 core-gateway 鉴权层")
							st.WBGuidance.SetHighlights("wb-node-crdt", "wb-node-note")
							if target, ok := st.WBGuidance.ResolveCamera(st.WBCtrl); ok {
								st.WBCamera.PanX = float32(target.PanX)
								st.WBCamera.PanY = float32(target.PanY)
								st.WBCamera.Zoom = float32(target.Zoom)
								st.WBCamera.ClampZoom()
							}
							st.mu.Unlock()
							st.bump(s)
						})
						nfWhitePillBtn(c, nfTr(s, "跟随队友", "Follow"), "wb-guidance-follow", "", followActive, func() {
							st.mu.Lock()
							st.WBFollowActive = !st.WBFollowActive
							if st.WBFollowActive {
								st.WBGuidance.Follow("agent-codex")
								st.WBGuidance.Banner = "正在跟随沈括光标"
								if target, ok := st.WBGuidance.ResolveCamera(st.WBCtrl); ok {
									st.WBCamera.PanX = float32(target.PanX)
									st.WBCamera.PanY = float32(target.PanY)
									st.WBCamera.Zoom = float32(target.Zoom)
									st.WBCamera.ClampZoom()
								}
							} else {
								st.WBGuidance.ClearFollow()
								st.WBGuidance.Banner = ""
							}
							st.mu.Unlock()
							st.bump(s)
						})
					})

					nfWhitePill(c, func() {
						nfWhitePillBtn(c, "−", "wb-zoom-out", "", false, func() {
							st.mu.Lock()
							st.WBCamera.Zoom *= 0.85
							st.WBCamera.ClampZoom()
							st.mu.Unlock()
							st.bump(s)
						})
						myui.Text(fmt.Sprintf("%d%%", zoomPct)).
							Label("wb-zoom-pct").
							Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11.5),
								style.TextColor(c.ink),
								style.PaddingX(4),
							)
						nfWhitePillBtn(c, "+", "wb-zoom-in", "", false, func() {
							st.mu.Lock()
							st.WBCamera.Zoom *= 1.15
							st.WBCamera.ClampZoom()
							st.mu.Unlock()
							st.bump(s)
						})
						components.PillDivider(p)
						nfWhitePillBtn(c, nfTr(s, "重置", "Reset"), "wb-zoom-reset", "wbFit", false, func() {
							st.mu.Lock()
							st.WBCamera.Reset()
							st.mu.Unlock()
							st.bump(s)
						})
					})
				})

				if templateOpen {
					myui.Row().Label("wb-template-picker").Style(style.Justify(style.Start)).Children(func() {
						nfWhitePill(c, func() {
							tpls := []struct {
								id   protocol.WhiteboardMeetingTemplateId
								text string
							}{
								{protocol.WhiteboardMeetingTemplateIdArchitecture, nfTr(s, "架构评审", "Architecture")},
								{protocol.WhiteboardMeetingTemplateIdKickoff, nfTr(s, "项目启动", "Kickoff")},
								{protocol.WhiteboardMeetingTemplateIdBrainstorm, nfTr(s, "头脑风暴", "Brainstorm")},
								{protocol.WhiteboardMeetingTemplateIdRetro, nfTr(s, "复盘回顾", "Retro")},
							}
							for _, tpl := range tpls {
								cur := tpl
								nfWhitePillBtn(c, cur.text, "wb-template-"+string(cur.id), "", false, func() {
									st.applyCanvasTemplateRPC(s, cur.id)
								})
							}
						})
					})
				}
			})

			// Bottom centered floating white tool & direct shape action pill
			myui.Row().Style(style.Justify(style.Center)).Children(func() {
				nfWhitePill(c, func() {
					for _, t := range tools {
						cur := t
						active := activeTool.Kind == cur.tool.Kind && activeTool.Shape == cur.tool.Shape
						nfWhitePillBtn(c, cur.label, "wb-tool-"+cur.id, cur.icon, active, func() {
							st.mu.Lock()
							st.WBCtrl.SetTool(cur.tool)
							st.mu.Unlock()
							st.bump(s)
						})
					}
					components.PillDivider(p)
					nfWhitePillBtn(c, nfTr(s, "+ 节点", "+ Shape"), "wb-add-shape", "", false, func() {
						st.addWhiteboardElementRPC(s, false)
					})
					nfWhitePillBtn(c, nfTr(s, "+ 便签", "+ Sticky"), "wb-add-sticky", "", false, func() {
						st.addWhiteboardElementRPC(s, true)
					})
					nfWhitePillBtn(c, nfTr(s, "连接", "Connect"), "wb-connect-nodes", "", false, func() {
						st.connectWhiteboardNodesRPC(s)
					})
					nfWhitePillBtn(c, nfTr(s, "移动", "Move"), "wb-move-selected", "", false, func() {
						st.moveWhiteboardSelectionRPC(s, 40, 20)
					})
				})
			})
		})
}

func nfWhitePillBtn(c nfPalette, text, label, iconName string, active bool, onClick func()) {
	bg := style.Transparent
	fg := c.muted
	weight := 500
	if active {
		bg = c.accent
		fg = c.onAccent
		weight = 600
	}
	myui.ButtonBase().
		Label(label).
		Style(
			style.Direction(style.Horizontal),
			style.Height(26),
			style.PaddingX(8),
			style.Gap(4),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Radius(7),
			style.Background(bg),
			style.Hover(style.Background(c.hoverRow)),
			style.Cursor(style.CursorPointer),
			style.NoShrink(true),
		).
		OnClick(onClick).
		Children(func() {
			if iconName != "" {
				components.Icon(iconName, 13, fg)
			}
			if text != "" {
				myui.Text(text).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11.5),
					style.FontWeight(weight),
					style.TextColor(fg),
					style.NoWrap(true),
				)
			}
		})
}
