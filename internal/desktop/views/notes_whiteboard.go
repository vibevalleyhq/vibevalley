package views

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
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

// renderNotesWhiteboardView mounts the embedded kit/whiteboard engine on a light Papertrails canvas
// with a floating pure-white tool pill, zoom/reset pill, and CanvasGuidance camera follow/focus/highlight.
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

			surfaces.WhiteboardHost(p, &st.WBCamera, func(painter *myui.Painter, viewport myui.Rect, cam surfaces.CameraState) {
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
			}, func() {
				renderWhiteboardHUD(p, c, s, st, activeTool, followActive, zoomPct, elemCount)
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
			// Top floating guidance & zoom pills
			myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
				nfWhitePill(c, func() {
					components.PillBadge(fmt.Sprintf("%d %s", elemCount, nfTr(s, "个节点", "nodes")), p)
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

			// Bottom centered floating white tool pill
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
