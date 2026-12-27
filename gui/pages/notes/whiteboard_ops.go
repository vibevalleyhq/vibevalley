package notes

import (
	"context"

	"github.com/egoist/mygo/i18n"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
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

func (st *Page) persistWhiteboardRPC(s *state.App, summary string) {
	noteID := st.SelectedNoteID.Get()
	ctrl := st.WBCtrl
	var encoded string
	var encErr error
	if ctrl != nil {
		encoded, encErr = wb.EncodeBoardJSON(&ctrl.Doc)
	}
	if encErr == nil && encoded != "" {
		entryPath := protocol.TypeSpec(protocol.NoteTypeCanvas).EntryPath
		st.writeNoteFileRPC(s, noteID, entryPath, encoded, summary)
	}
	st.emitPresenceRPC(s, noteID, "canvas:"+noteID, summary)
}

func (st *Page) undoRedoWhiteboardRPC(s *state.App, redo bool) {
	if st.WBCtrl == nil {
		return
	}
	action := wb.BoardAction{Kind: wb.ActionUndo}
	summary := "whiteboard undo"
	if redo {
		action.Kind = wb.ActionRedo
		summary = "whiteboard redo"
	}
	if len(st.WBCtrl.RunAction(action)) == 0 {
		return
	}
	st.WBCtrl.RebuildIndex()
	st.LastStatusMsg = summary

	st.persistWhiteboardRPC(s, summary)
	st.bump(s)
}

func (st *Page) applyCanvasTemplateRPC(s *state.App, tpl protocol.WhiteboardMeetingTemplateId) {
	noteID := st.SelectedNoteID.Get()
	mode := protocol.WhiteboardTemplateModeApply
	origin := "human:desktop"
	summary := "apply template " + string(tpl)
	if s != nil && s.Bridge != nil {
		_, _ = s.Bridge.Call(context.Background(), protocol.OpNoteCanvasApplyTemplate, protocol.NoteCanvasApplyTemplateRequest{
			ID:       protocol.NoteId(noteID),
			Template: tpl,
			Mode:     &mode,
			Origin:   &origin,
			Summary:  &summary,
		})
	}

	kitTpl := wb.TemplateArchitecture
	switch tpl {
	case protocol.WhiteboardMeetingTemplateIdKickoff:
		kitTpl = wb.TemplateTimeline
	case protocol.WhiteboardMeetingTemplateIdBrainstorm:
		kitTpl = wb.TemplateWorkshop
	case protocol.WhiteboardMeetingTemplateIdRetro:
		kitTpl = wb.TemplateQuadrant
	}

	if st.WBCtrl == nil {
		st.WBCtrl = newDefaultWhiteboardController()
	}
	st.WBCtrl.RunAction(wb.BoardAction{
		Kind:           wb.ActionApplyTemplate,
		Template:       kitTpl,
		TemplateLocale: i18n.Locale(),
	})
	st.WBCtrl.RebuildIndex()
	st.WBCamera.Reset()
	st.WBLastTemplate = tpl
	st.LastStatusMsg = locales.NotesWbTemplateApplied(string(tpl))
	if st.wbTemplateSig != nil {
		st.wbTemplateSig.Set(false)
	}

	st.emitPresenceRPC(s, noteID, "template:"+string(tpl), summary)
	st.bump(s)
}
