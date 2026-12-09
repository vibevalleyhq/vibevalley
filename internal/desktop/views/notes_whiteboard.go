package views

import (
	"fmt"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
	wb "vibevalley.dev/vibevalley/kit/whiteboard"
)

func newDefaultWhiteboardController() *wb.WhiteboardController {
	doc := wb.NewBoardDoc("网关高并发鉴权与主从容灾架构白板")
	doc.Meta.Grid = wb.GridArchitectural

	// Centering offset (dx=+36, dy=+64) frames the showcase diagram to match note-whiteboard-light.png 1:1 at zoom=1, pan=(0,0).
	const dx = 36.0
	const dy = 64.0
	badgeLock := "6.4ms"
	badgePG := "1.8ms"
	lblRefresh := "Refresh"
	lblOK := "正常"
	lblFallback := "超时降级"
	lblAudit := "审计落库"

	tTitle := wb.NewElementRecord("t_title", &wb.TextElement{
		X:       48 + dx,
		Y:       20 + dy,
		W:       820,
		H:       44,
		Variant: wb.TextTitle,
		Label:   "core-gateway 高并发鉴权与多租户限流架构",
	})

	grpEdge := wb.NewElementRecord("grp_edge", &wb.ContainerElement{
		X:     48 + dx,
		Y:     84 + dy,
		W:     492,
		H:     264,
		Title: "接入与鉴权层 (Rust / Axum)",
		Fill:  wb.FillWater,
	})
	nClient := wb.NewElementRecord("n_client", &wb.ShapeElement{
		X:     68 + dx,
		Y:     144 + dy,
		W:     162,
		H:     64,
		Shape: wb.ShapePill,
		Title: "Web / 桌面端",
		Body:  "Bearer + PKCE",
		Fill:  wb.FillSide,
	})
	nClient.ParentID = new(wb.ElementID("grp_edge"))

	nLock := wb.NewElementRecord("wb-node-crdt", &wb.ShapeElement{
		X:     316 + dx,
		Y:     132 + dy,
		W:     200,
		H:     88,
		Shape: wb.ShapeCard,
		Badge: &badgeLock,
		Title: "OAuth2 KeyLock",
		Body:  "同租户并发换票归并",
		Fill:  wb.FillWater,
	})
	nLock.ParentID = new(wb.ElementID("grp_edge"))

	nCheck := wb.NewElementRecord("n_check", &wb.ShapeElement{
		X:     350 + dx,
		Y:     248 + dy,
		W:     132,
		H:     76,
		Shape: wb.ShapeDiamond,
		Title: "Redis 在线?",
		Fill:  wb.FillSun,
	})
	nCheck.ParentID = new(wb.ElementID("grp_edge"))

	grpData := wb.NewElementRecord("grp_data", &wb.ContainerElement{
		X:     624 + dx,
		Y:     84 + dy,
		W:     444,
		H:     264,
		Title: "配额存储与降级兜底",
		Fill:  wb.FillLeaf,
	})
	nRedis := wb.NewElementRecord("wb-node-note", &wb.ShapeElement{
		X:     648 + dx,
		Y:     132 + dy,
		W:     156,
		H:     88,
		Shape: wb.ShapeCylinder,
		Title: "Redis 滑动窗",
		Body:  "租户级 QPS 计数",
		Fill:  wb.FillPeach,
	})
	nRedis.ParentID = new(wb.ElementID("grp_data"))

	nFallback := wb.NewElementRecord("n_fallback", &wb.ShapeElement{
		X:     892 + dx,
		Y:     132 + dy,
		W:     152,
		H:     88,
		Shape: wb.ShapeSticky,
		Title: "本地令牌桶",
		Body:  "断连 <1.5ms 兜底",
		Fill:  wb.FillSun,
	})
	nFallback.ParentID = new(wb.ElementID("grp_data"))

	nPG := wb.NewElementRecord("n_pg", &wb.ShapeElement{
		X:     648 + dx,
		Y:     248 + dy,
		W:     396,
		H:     80,
		Shape: wb.ShapeCylinder,
		Badge: &badgePG,
		Title: "PostgreSQL 主从池 + Outbox",
		Body:  "空闲回收与死信分片游标投递",
		Fill:  wb.FillLeaf,
	})
	nPG.ParentID = new(wb.ElementID("grp_data"))

	grpOps := wb.NewElementRecord("grp_ops", &wb.ContainerElement{
		X:     48 + dx,
		Y:     376 + dy,
		W:     1020,
		H:     148,
		Title: "可观测告警与控制台联动",
		Fill:  wb.FillLavender,
	})
	nProm := wb.NewElementRecord("n_prom", &wb.ShapeElement{
		X:     76 + dx,
		Y:     420 + dy,
		W:     296,
		H:     82,
		Shape: wb.ShapeCard,
		Title: "Prometheus 慢查询指标",
		Body:  "pg_pool_idle_reaped_total",
		Fill:  wb.FillLavender,
	})
	nProm.ParentID = new(wb.ElementID("grp_ops"))

	nWeb429 := wb.NewElementRecord("wb-node-ui", &wb.ShapeElement{
		X:     410 + dx,
		Y:     420 + dy,
		W:     296,
		H:     82,
		Shape: wb.ShapeCard,
		Title: "控制台 429 退避横幅",
		Body:  "自动解析 Retry-After 续期",
		Fill:  wb.FillWater,
	})
	nWeb429.ParentID = new(wb.ElementID("grp_ops"))

	nOncall := wb.NewElementRecord("n_oncall", &wb.ShapeElement{
		X:     744 + dx,
		Y:     420 + dy,
		W:     296,
		H:     82,
		Shape: wb.ShapeSticky,
		Title: "周五预发容灾演练",
		Body:  "验证 30s 主从自动切换 RTO",
		Fill:  wb.FillPeach,
	})
	nOncall.ParentID = new(wb.ElementID("grp_ops"))

	e1 := wb.NewElementRecord("e_1", &wb.ArrowElement{
		From:        wb.BoundEndpointSide("n_client", wb.AnchorE),
		To:          wb.BoundEndpointSide("wb-node-crdt", wb.AnchorW),
		Curve:       wb.ArrowSmooth,
		Style:       wb.StrokeSolid,
		StartHead:   wb.ArrowHeadNone,
		EndHead:     wb.ArrowHeadArrow,
		StrokeWidth: 1.5,
		Label:       &lblRefresh,
	})
	e2 := wb.NewElementRecord("e_2", &wb.ArrowElement{
		From:        wb.BoundEndpointSide("wb-node-crdt", wb.AnchorS),
		To:          wb.BoundEndpointSide("n_check", wb.AnchorN),
		Curve:       wb.ArrowSmooth,
		Style:       wb.StrokeSolid,
		StartHead:   wb.ArrowHeadNone,
		EndHead:     wb.ArrowHeadArrow,
		StrokeWidth: 1.5,
	})
	e3 := wb.NewElementRecord("e_3", &wb.ArrowElement{
		From:        wb.BoundEndpointSide("n_check", wb.AnchorE),
		To:          wb.BoundEndpointSide("wb-node-note", wb.AnchorW),
		Curve:       wb.ArrowSmooth,
		Style:       wb.StrokeSolid,
		StartHead:   wb.ArrowHeadNone,
		EndHead:     wb.ArrowHeadArrow,
		StrokeWidth: 1.5,
		Label:       &lblOK,
	})
	e4 := wb.NewElementRecord("e_4", &wb.ArrowElement{
		From:        wb.BoundEndpointSide("wb-node-note", wb.AnchorE),
		To:          wb.BoundEndpointSide("n_fallback", wb.AnchorW),
		Curve:       wb.ArrowSmooth,
		Style:       wb.StrokeDashed,
		StartHead:   wb.ArrowHeadNone,
		EndHead:     wb.ArrowHeadArrow,
		StrokeWidth: 1.5,
		Label:       &lblFallback,
	})
	e5 := wb.NewElementRecord("e_5", &wb.ArrowElement{
		From:        wb.BoundEndpointSide("wb-node-crdt", wb.AnchorE),
		To:          wb.BoundEndpointSide("n_pg", wb.AnchorW),
		Curve:       wb.ArrowSmooth,
		Style:       wb.StrokeSolid,
		StartHead:   wb.ArrowHeadNone,
		EndHead:     wb.ArrowHeadArrow,
		StrokeWidth: 1.5,
		Label:       &lblAudit,
	})

	doc.Elements = []wb.ElementRecord{
		tTitle,
		grpEdge, nClient, nLock, nCheck,
		grpData, nRedis, nFallback, nPG,
		grpOps, nProm, nWeb429, nOncall,
		e1, e2, e3, e4, e5,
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
		TemplateZh: s == nil || s.LocaleCode() != "en",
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
	st.mu.Unlock()

	dark := p.Dark

	myui.Column().
		Label("notes-whiteboard-view").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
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
						style.Background(p.WarnSoft),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
					).
					Children(func() {
						bannerText := guidance.Banner
						if bannerText == "" && followActive {
							bannerText = locales.NotesFollowingAgentViewport()
						}
						myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
							components.Tag(locales.NotesGuidance(), components.TagToneWait, p)
							myui.Text(bannerText).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.TextColor(p.Ink),
							)
						})
						components.ActionButton(locales.NotesClear2(), components.ButtonGhost, p).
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
							st.WBInteracting = true
							effects = st.WBCtrl.HandlePointerDown(input)
						case myui.PointerMove:
							effects = st.WBCtrl.HandlePointerMove(input)
						case myui.PointerRelease:
							st.WBInteracting = false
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
					if ev.Kind == myui.PointerMove {
						// VV-014: pointer moves repaint the canvas surface without rebuilding the UI tree.
						if len(effects) > 0 && s != nil && s.Host != nil {
							s.Host.Invalidate()
						}
					} else if len(effects) > 0 || flushed {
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
					interacting := st.WBInteracting
					st.mu.Unlock()

					wb.PaintBoardFrame(painter, &wb.FramePaintInput{
						Controller:  ctrl,
						Viewport:    viewport,
						Dark:        dark,
						Guidance:    &g,
						FastShadows: interacting,
					})
				},
				OverlayHUD: func() {
					renderWhiteboardHUD(p, s, st, ctrl, activeTool, followActive, templateOpen, canUndo, canRedo, zoomPct, dark)
				},
			})
		})
}

func nfWhitePill(p components.Palette, fn func()) myui.Element {
	return myui.Row().
		Style(
			style.Gap(4),
			style.PaddingX(7),
			style.PaddingY(4),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.XL),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}),
		).
		Children(fn)
}

func wbDockIconBtn(p components.Palette, label, tooltip, iconName string, active bool, onClick func()) {
	bg := style.Transparent
	fg := p.Muted
	if active {
		bg = p.Selected
		fg = p.Ink
	}
	myui.ButtonBase().
		Label(label).
		Tooltip(tooltip).
		Style(
			style.Width(28),
			style.Height(28),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Radius(components.DefaultRadii.MD),
			style.Background(bg),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
			style.NoShrink(true),
		).
		OnClick(onClick).
		Children(func() {
			components.Icon(iconName, 14, fg)
		})
}

func renderWhiteboardHUD(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
	ctrl *wb.WhiteboardController,
	activeTool wb.Tool,
	followActive bool,
	templateOpen bool,
	canUndo bool,
	canRedo bool,
	zoomPct int,
	dark bool,
) {
	myui.Column().
		Label("whiteboard-hud").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Justify(style.SpaceBetween)).
		Children(func() {
			// Top-left compact floating undo/redo pill ONLY (matching note-whiteboard-light.png 1:1)
			myui.Column().Style(style.Gap(8), style.Align(style.Start)).Children(func() {
				nfWhitePill(p, func() {
					undoColor := p.Faint
					if canUndo {
						undoColor = p.Ink
					}
					redoColor := p.Faint
					if canRedo {
						redoColor = p.Ink
					}
					myui.ButtonBase().
						Label("wb-undo").
						Tooltip(locales.NotesUndo()).
						Style(style.Width(26), style.Height(24), style.Align(style.Center), style.Justify(style.Center), style.Radius(components.DefaultRadii.MD), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
						OnClick(func() { st.undoRedoWhiteboardRPC(s, false) }).
						Children(func() { components.Icon("undo", 13.5, undoColor) })
					myui.ButtonBase().
						Label("wb-redo").
						Tooltip(locales.NotesRedo()).
						Style(style.Width(26), style.Height(24), style.Align(style.Center), style.Justify(style.Center), style.Radius(components.DefaultRadii.MD), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
						OnClick(func() { st.undoRedoWhiteboardRPC(s, true) }).
						Children(func() { components.Icon("retry", 13.5, redoColor) })
				})

				if templateOpen {
					myui.Row().Label("wb-template-picker").Style(style.Justify(style.Start)).Children(func() {
						nfWhitePill(p, func() {
							tpls := []struct {
								id   protocol.WhiteboardMeetingTemplateId
								text string
							}{
								{protocol.WhiteboardMeetingTemplateIdArchitecture, locales.NotesArchitecture()},
								{protocol.WhiteboardMeetingTemplateIdKickoff, locales.NotesKickoff()},
								{protocol.WhiteboardMeetingTemplateIdBrainstorm, locales.NotesBrainstorm()},
								{protocol.WhiteboardMeetingTemplateIdRetro, locales.NotesRetro()},
							}
							for _, tpl := range tpls {
								cur := tpl
								nfWhitePillBtn(p, cur.text, "wb-template-"+string(cur.id), "", false, func() {
									st.applyCanvasTemplateRPC(s, cur.id)
								})
							}
						})
					})
				}
			})

			// Bottom section: Minimap floating above bottom-right zoom pill + centered icon tool dock
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
				// Bottom-right live Minimap (matching note-whiteboard-light.png 1:1)
				myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End)).Children(func() {
					myui.Box().
						Label("wb-minimap").
						Style(
							style.Width(172),
							style.Height(112),
							style.Padding(6),
							style.Radius(components.DefaultRadii.XL),
							style.Background(p.Elevated),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Color: p.Float}),
						).
						Children(func() {
							myui.Box().Style(style.Width(style.Percent(100)), style.Height(style.Percent(100))).Draw(func(painter *myui.Painter, rect myui.Rect) {
								st.mu.Lock()
								curCtrl := st.WBCtrl
								if curCtrl == nil {
									curCtrl = ctrl
								}
								vpW := float32(curCtrl.ViewportW)
								vpH := float32(curCtrl.ViewportH)
								if vpW <= 0 {
									vpW = 1124
								}
								if vpH <= 0 {
									vpH = 856
								}
								docCopy := curCtrl.Doc
								lookupCopy := curCtrl.Lookup
								camCopy := curCtrl.Camera
								st.mu.Unlock()
								wb.PaintMinimap(painter, rect, &docCopy, lookupCopy, camCopy, vpW, vpH, dark)
							})
						})
				})

				// Bottom floating tool dock (centered) + right Zoom/Grid/Minimap pill
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
					myui.Box().Style(style.Width(172), style.NoShrink(true))

					// Centered compact icon-only dock + 问助手 + 实时语音 (matching note-whiteboard-light.png 1:1)
					nfWhitePill(p, func() {
						wbDockIconBtn(p, "wb-tool-select", locales.NotesSelect2(), "wbCursor", activeTool.Kind == wb.ToolSelect, func() {
							st.mu.Lock()
							st.WBCtrl.SetTool(wb.SelectTool())
							st.mu.Unlock()
							st.bump(s)
						})
						wbDockIconBtn(p, "wb-move-selected", locales.NotesHandMove(), "wbHand", activeTool.Kind == wb.ToolHand, func() {
							st.mu.Lock()
							st.WBCtrl.SetTool(wb.HandTool())
							st.mu.Unlock()
							st.moveWhiteboardSelectionRPC(s, 40, 20)
						})
						wbDockIconBtn(p, "wb-tool-text", locales.NotesText(), "wbText", activeTool.Kind == wb.ToolText, func() {
							st.mu.Lock()
							st.WBCtrl.SetTool(wb.TextTool())
							st.mu.Unlock()
							st.bump(s)
						})
						wbDockIconBtn(p, "wb-template-menu", locales.NotesFrameTemplates(), "wbFrame", templateOpen, func() {
							st.mu.Lock()
							st.WBTemplateOpen = !st.WBTemplateOpen
							st.mu.Unlock()
							st.bump(s)
						})
						wbDockIconBtn(p, "wb-add-sticky", locales.NotesCardAddSticky(), "wbCard", activeTool.Kind == wb.ToolCard, func() {
							st.addWhiteboardElementRPC(s, true)
						})
						wbDockIconBtn(p, "wb-tool-sticky", locales.NotesSticky(), "wbSticky", activeTool.Kind == wb.ToolSticky, func() {
							st.mu.Lock()
							st.WBCtrl.SetTool(wb.StickyTool())
							st.mu.Unlock()
							st.bump(s)
						})
						wbDockIconBtn(p, "wb-add-shape", locales.NotesRectAddShape(), "wbRect", activeTool.Kind == wb.ToolShape, func() {
							st.mu.Lock()
							st.WBCtrl.SetTool(wb.ShapeTool(wb.ShapeRect))
							st.mu.Unlock()
							st.addWhiteboardElementRPC(s, false)
						})
						wbDockIconBtn(p, "wb-connect-nodes", locales.NotesArrow(), "wbArrow", activeTool.Kind == wb.ToolArrow, func() {
							st.mu.Lock()
							st.WBCtrl.SetTool(wb.ArrowTool())
							st.mu.Unlock()
							st.connectWhiteboardNodesRPC(s)
						})
						wbDockIconBtn(p, "wb-tool-timeline", locales.NotesTimeline(), "wbTimeline", activeTool.Kind == wb.ToolTimeline, func() {
							st.mu.Lock()
							st.WBCtrl.SetTool(wb.TimelineTool())
							st.mu.Unlock()
							st.bump(s)
						})
						wbDockIconBtn(p, "wb-tool-table", locales.NotesTable(), "wbTable", activeTool.Kind == wb.ToolTable, func() {
							st.mu.Lock()
							st.WBCtrl.SetTool(wb.TableTool())
							st.mu.Unlock()
							st.bump(s)
						})
						wbDockIconBtn(p, "wb-tool-pen", locales.NotesPen(), "wbPen", activeTool.Kind == wb.ToolPen, func() {
							st.mu.Lock()
							st.WBCtrl.SetTool(wb.PenTool())
							st.mu.Unlock()
							st.bump(s)
						})
						wbDockIconBtn(p, "wb-tool-highlighter", locales.NotesHighlighter(), "wbHighlighter", activeTool.Kind == wb.ToolHighlighter, func() {
							st.mu.Lock()
							st.WBCtrl.SetTool(wb.HighlighterTool())
							st.mu.Unlock()
							st.bump(s)
						})
						wbDockIconBtn(p, "wb-tool-eraser", locales.NotesEraser(), "wbEraser", activeTool.Kind == wb.ToolEraser, func() {
							st.mu.Lock()
							st.WBCtrl.SetTool(wb.EraserTool())
							st.mu.Unlock()
							st.bump(s)
						})
						wbDockIconBtn(p, "wb-tool-sticker", locales.NotesSticker(), "wbSticker", activeTool.Kind == wb.ToolSticker, func() {
							st.mu.Lock()
							st.WBCtrl.SetTool(wb.StickerTool("star"))
							st.mu.Unlock()
							st.bump(s)
						})

						// Olive 问助手 pill (also triggers CanvasGuidance focus on wb-node-crdt)
						myui.ButtonBase().
							Label("wb-guidance-focus").
							Style(
								style.Direction(style.Horizontal),
								style.Height(28),
								style.PaddingX(11),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(components.DefaultRadii.Full),
								style.Background(p.Accent),
								style.Hover(style.Background(p.AccentHover)),
								style.Cursor(style.CursorPointer),
								style.NoShrink(true),
							).
							OnClick(func() {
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
							}).
							Children(func() {
								myui.Text(locales.NotesAsk()).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11),
									style.FontWeight(500),
									style.TextColor(p.OnAccent),
									style.SingleLine(true),
								)
							})

						// Subtle ● 实时语音 pill (also toggles CanvasGuidance follow)
						voiceBg := p.Side
						if followActive {
							voiceBg = p.Selected
						}
						myui.ButtonBase().
							Label("wb-guidance-follow").
							Style(
								style.Direction(style.Horizontal),
								style.Height(28),
								style.PaddingX(10),
								style.Gap(5),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(components.DefaultRadii.Full),
								style.Background(voiceBg),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Hover(style.Background(p.Hover)),
								style.Cursor(style.CursorPointer),
								style.NoShrink(true),
							).
							OnClick(func() {
								st.mu.Lock()
								st.WBFollowActive = !st.WBFollowActive
								if st.WBFollowActive {
									if len(st.WBCtrl.Doc.Presences) == 0 {
										status := "正在审阅鉴权容灾链路"
										st.WBCtrl.Doc.Presences = []wb.Presence{{
											ID: "agent-codex", Name: "沈括", Kind: wb.PresenceKindCursor,
											Color: wb.PresenceCoral, X: 455, Y: 190, Status: &status,
										}}
									}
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
							}).
							Children(func() {
								components.StatusDot(5, p.Leaf)
								myui.Text(locales.NotesLiveVoice()).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11),
									style.FontWeight(500),
									style.TextColor(p.Ink),
									style.SingleLine(true),
								)
							})
					})

					// Bottom-right Zoom + Fit + Grid + Minimap pill (matching note-whiteboard-light.png 1:1)
					nfWhitePill(p, func() {
						wbDockIconBtn(p, "wb-zoom-out", "Zoom out", "minus", false, func() {
							st.mu.Lock()
							st.WBCamera.Zoom *= 0.85
							st.WBCamera.ClampZoom()
							st.mu.Unlock()
							st.bump(s)
						})
						myui.Textf("%d%%", zoomPct).
							Label("wb-zoom-pct").
							Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11),
								style.TextColor(p.Ink),
								style.PaddingX(4),
								style.SingleLine(true),
							)
						wbDockIconBtn(p, "wb-zoom-in", "Zoom in", "add", false, func() {
							st.mu.Lock()
							st.WBCamera.Zoom *= 1.15
							st.WBCamera.ClampZoom()
							st.mu.Unlock()
							st.bump(s)
						})
						wbDockIconBtn(p, "wb-zoom-reset", locales.NotesFitView(), "wbFit", false, func() {
							st.mu.Lock()
							st.WBCamera.Reset()
							st.mu.Unlock()
							st.bump(s)
						})
						wbDockIconBtn(p, "wb-grid-toggle", locales.NotesToggleGrid(), "wbFrame", false, func() {
							st.mu.Lock()
							if st.WBCtrl.Doc.Meta.Grid == wb.GridArchitectural {
								st.WBCtrl.Doc.Meta.Grid = wb.GridDots
							} else {
								st.WBCtrl.Doc.Meta.Grid = wb.GridArchitectural
							}
							st.mu.Unlock()
							st.bump(s)
						})
						wbDockIconBtn(p, "wb-minimap-toggle", locales.NotesMinimap(), "wbMinimap", true, func() {
							st.bump(s)
						})
					})
				})
			})
		})
}

func nfWhitePillBtn(p components.Palette, text, label, iconName string, active bool, onClick func()) {
	bg := style.Transparent
	fg := p.Muted
	weight := 500
	if active {
		bg = p.Accent
		fg = p.OnAccent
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
			style.Radius(components.DefaultRadii.MD),
			style.Background(bg),
			style.Hover(style.Background(p.Hover)),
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
					style.FontSize(11),
					style.FontWeight(weight),
					style.TextColor(fg),
					style.SingleLine(true),
				)
			}
		})
}
