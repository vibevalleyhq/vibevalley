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
	doc := wb.NewBoardDoc("System Architecture Whiteboard")
	doc.Meta.Grid = wb.GridDots

	n1 := wb.NewElementRecord("wb-node-crdt", &wb.ShapeElement{
		X:     60,
		Y:     60,
		W:     220,
		H:     110,
		Shape: wb.ShapeRounded,
		Title: "kit/crdt",
		Body:  "FugueMax + Kleppmann MoveTree",
		Fill:  wb.FillLeaf,
	})
	n2 := wb.NewElementRecord("wb-node-note", &wb.ShapeElement{
		X:     340,
		Y:     60,
		W:     220,
		H:     110,
		Shape: wb.ShapeRounded,
		Title: "internal/note",
		Body:  "Doc / Base / Canvas / Media",
		Fill:  wb.FillSun,
	})
	n3 := wb.NewElementRecord("wb-node-ui", &wb.ShapeElement{
		X:     200,
		Y:     230,
		W:     240,
		H:     110,
		Shape: wb.ShapeCard,
		Title: "Desktop Views",
		Body:  "mygo/ui GPU WhiteboardHost",
		Fill:  wb.FillWater,
	})
	doc.Elements = []wb.ElementRecord{n1, n2, n3}

	status := "Reviewing CRDT layout"
	doc.Presences = []wb.Presence{
		{
			ID:     "agent-codex",
			Name:   "Codex",
			Kind:   wb.PresenceKindCursor,
			Color:  wb.PresenceCoral,
			X:      440,
			Y:      115,
			Status: &status,
		},
	}

	ctrl := wb.NewWhiteboardController(doc)
	return ctrl
}

// renderNotesWhiteboardView mounts the embedded kit/whiteboard engine inside surfaces.WhiteboardHost
// with floating tool selection pill, zoom/reset HUD, and CanvasGuidance camera follow/focus/highlight.
func renderNotesWhiteboardView(p components.Palette, s *shell.Shell, st *notesViewState) {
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
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Gap(8)).
		Children(func() {
			// Guidance status banner when active
			if guidance.Banner != "" || followActive {
				myui.Row().
					Label("whiteboard-guidance-banner").
					Style(
						style.PaddingX(10),
						style.PaddingY(6),
						style.Gap(8),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.Background(p.Selected),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Radius(components.DefaultRadii.MD),
					).
					Children(func() {
						bannerText := guidance.Banner
						if bannerText == "" && followActive {
							bannerText = "Following Codex viewport"
						}
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							components.Tag("CanvasGuidance", components.TagToneInfo, p)
							myui.Text(bannerText).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.TextColor(p.Ink),
							)
						})
						components.ActionButton("Clear Guidance", components.ButtonGhost, p).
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

			// Interactive GPU WhiteboardHost with floating tool & zoom HUD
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
				renderWhiteboardHUD(p, s, st, activeTool, followActive, zoomPct, elemCount)
			})
		})
}

func renderWhiteboardHUD(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
	activeTool wb.Tool,
	followActive bool,
	zoomPct int,
	elemCount int,
) {
	tools := []struct {
		id    string
		label string
		tool  wb.Tool
	}{
		{"select", "Select", wb.SelectTool()},
		{"hand", "Hand", wb.HandTool()},
		{"rect", "Rect", wb.ShapeTool(wb.ShapeRect)},
		{"sticky", "Sticky", wb.StickyTool()},
		{"arrow", "Arrow", wb.ArrowTool()},
		{"pen", "Pen", wb.PenTool()},
	}

	myui.Column().
		Label("whiteboard-hud").
		Style(style.Grow(1), style.Padding(12), style.Justify(style.SpaceBetween)).
		Children(func() {
			// Top floating guidance & metadata row
			myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
				components.FloatingPill(p, func() {
					components.PillBadge(fmt.Sprintf("%d elements", elemCount), p)
					components.PillDivider(p)
					components.ActionButton("Focus CRDT", components.ButtonGhost, p).
						Label("wb-guidance-focus").
						OnClick(func() {
							st.mu.Lock()
							st.WBGuidance.FocusElement("wb-node-crdt", "Focused kit/crdt node")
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
					followVar := components.ButtonGhost
					if followActive {
						followVar = components.ButtonPrimary
					}
					components.ActionButton("Follow Agent", followVar, p).
						Label("wb-guidance-follow").
						OnClick(func() {
							st.mu.Lock()
							st.WBFollowActive = !st.WBFollowActive
							if st.WBFollowActive {
								st.WBGuidance.Follow("agent-codex")
								st.WBGuidance.Banner = "Following Codex cursor"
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

				// Zoom HUD pill
				components.FloatingPill(p, func() {
					components.ActionButton("-", components.ButtonGhost, p).
						Label("wb-zoom-out").
						OnClick(func() {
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
							style.FontSize(12),
							style.TextColor(p.Ink),
						)
					components.ActionButton("+", components.ButtonGhost, p).
						Label("wb-zoom-in").
						OnClick(func() {
							st.mu.Lock()
							st.WBCamera.Zoom *= 1.15
							st.WBCamera.ClampZoom()
							st.mu.Unlock()
							st.bump(s)
						})
					components.PillDivider(p)
					components.ActionButton("Reset", components.ButtonGhost, p).
						Label("wb-zoom-reset").
						OnClick(func() {
							st.mu.Lock()
							st.WBCamera.Reset()
							st.mu.Unlock()
							st.bump(s)
						})
				})
			})

			// Bottom centered floating tool pill
			myui.Row().Style(style.Justify(style.Center)).Children(func() {
				components.FloatingPill(p, func() {
					for _, t := range tools {
						cur := t
						variant := components.ButtonGhost
						if activeTool.Kind == cur.tool.Kind && activeTool.Shape == cur.tool.Shape {
							variant = components.ButtonPrimary
						}
						components.ActionButton(cur.label, variant, p).
							Label("wb-tool-" + cur.id).
							OnClick(func() {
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
