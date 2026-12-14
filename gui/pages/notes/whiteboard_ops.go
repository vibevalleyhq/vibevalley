package notes

import (
	"fmt"

	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	wb "vibevalley.dev/vibevalley/pkg/canvas"
)

func newDefaultWhiteboardController() *wb.WhiteboardController {
	doc := wb.NewBoardDoc("网关高并发鉴权与主从容灾架构白板")
	doc.Meta.Grid = wb.GridArchitectural

	// Centering offset (dx=+36, dy=+64) frames the showcase diagram at zoom=1, pan=(0,0).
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

func (st *Page) persistWhiteboardRPC(s *shell.Shell, summary string) {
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

func (st *Page) addWhiteboardElementRPC(s *shell.Shell, sticky bool) wb.ElementID {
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

func (st *Page) connectWhiteboardNodesRPC(s *shell.Shell) wb.ElementID {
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

func (st *Page) moveWhiteboardSelectionRPC(s *shell.Shell, dx, dy float64) bool {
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

func (st *Page) undoRedoWhiteboardRPC(s *shell.Shell, redo bool) {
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

func (st *Page) applyCanvasTemplateRPC(s *shell.Shell, tpl protocol.WhiteboardMeetingTemplateId) {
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
	st.WBLastTemplate = tpl
	st.LastStatusMsg = "已应用白板模板: " + string(tpl)
	st.mu.Unlock()
	if st.wbTemplateSig != nil {
		st.wbTemplateSig.Set(false)
	}

	st.emitPresenceRPC(s, noteID, "template:"+string(tpl), summary)
	st.bump(s)
}
