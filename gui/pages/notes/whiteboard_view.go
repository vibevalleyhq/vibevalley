package notes

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	wb "vibevalley.dev/vibevalley/pkg/canvas"
	canvaspaint "vibevalley.dev/vibevalley/pkg/canvas/paint"
)

// renderNotesWhiteboardView mounts the embedded kit/whiteboard engine on a light Papertrails canvas
// with a floating pure-white tool pill, template picker, undo/redo, zoom/reset pill, and CanvasGuidance.
func renderNotesWhiteboardView(p design.Palette, s *shell.Shell, st *Page) {
	st.mu.Lock()
	if st.WBCtrl == nil {
		st.WBCtrl = newDefaultWhiteboardController()
	}
	ctrl := st.WBCtrl
	activeTool := ctrl.Tool
	guidance := st.WBGuidance
	if len(ctrl.Doc.Elements) == 0 && guidance.Banner == "" {
		guidance.Banner = locales.NotesCanvasStart()
	}
	followActive := st.WBFollowActive
	canUndo := ctrl.History.CanUndo()
	canRedo := ctrl.History.CanRedo()
	st.WBCamera.MaxZoom = wb.MaxZoom
	zoomPct := int(math.Round(float64(st.WBCamera.Zoom) * 100))
	edit, focus := st.wbEdit, st.wbFocus
	st.wbFocus = false
	st.mu.Unlock()
	templateOpen := st.wbTemplateSig != nil && st.wbTemplateSig.Peek()

	dark := p.Dark

	myui.Column().
		Label("notes-whiteboard-view").
		Style(style.Position(style.Relative), style.Grow(1), style.MinWidth(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			if guidance.Banner != "" || followActive {
				myui.Row().
					Label("whiteboard-guidance-banner").
					Style(
						style.Position(style.Absolute), style.ZIndex(10), style.Top(12), style.Left(104), style.Right(12), style.PaddingX(12),
						style.PaddingY(4),
						style.Gap(8),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.Background(p.Elevated), style.Radius(design.DefaultRadii.LG),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).
					Children(func() {
						bannerText := guidance.Banner
						if bannerText == "" && followActive {
							bannerText = locales.NotesFollowingAgentViewport()
						}
						myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(4), style.Align(style.Center)).Children(func() {

							design.Ellipsis(bannerText, design.RoleMuted, p, style.Grow(1), style.MinWidth(0))
						})
						design.ActionButton(locales.NotesClear2(), design.ButtonGhost, p).
							Label("wb-clear-guidance").
							OnClick(func() {
								st.mu.Lock()
								st.WBGuidance.Clear()
								st.WBFollowActive = false
								st.mu.Unlock()
								st.bumpDoc(s)
							})
					})
			}

			var host myui.Element
			host = widgets.CanvasHost(p, widgets.CanvasHostOptions{
				Label:          "whiteboard-host",
				Kind:           widgets.HostWhiteboard,
				Camera:         &st.WBCamera,
				EnablePanZoom:  false,
				OnCameraChange: func() { st.bumpDoc(s) },
				OnPointer: func(ev myui.PointerEvent, _, _ float32) {
					if ev.Button == 1 || edit != nil {
						return
					}
					input := wb.PointerInput{
						ScreenPos: wb.Point2{X: float64(ev.X), Y: float64(ev.Y)},
						Clicks:    uint32(max(1, ev.Clicks)), Pressure: ev.Pressure, Modifiers: boardModifiers(ev.Mods),
						Button: wb.PointerPrimary,
					}
					if ev.Button == 2 {
						input.Button = wb.PointerMiddle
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
						case myui.PointerCancel:
							st.WBInteracting = false
							st.WBCtrl.HandleKeyDown("escape", wb.Modifiers{})
						case myui.PointerRelease:
							st.WBInteracting = false
							effects = st.WBCtrl.HandlePointerUp(input)
						}
					}
					st.syncBoardCameraLocked()
					st.mu.Unlock()
					if ev.Kind == myui.PointerMove || ev.Kind == myui.PointerPress {
						host.Repaint()
					}
					st.applyBoardEffects(s, effects, ev.Kind == myui.PointerRelease || ev.Kind == myui.PointerCancel)
				},
				Draw: func(painter *myui.Painter, viewport myui.Rect, cam widgets.CameraState) {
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

					canvaspaint.PaintBoardFrame(painter, &canvaspaint.FramePaintInput{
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
			if focus && edit == nil {
				host.AutoFocus(myui.FocusOptions{PreventScroll: true})
			}
			host.OnKey(func(k myui.KeyEvent) bool { return st.boardKey(s, k) })
			if edit != nil {
				st.boardEditor(s, p, ctrl, edit)
			}
		})
}

func nfWhitePill(p design.Palette, fn func()) myui.Element {
	return myui.Row().
		Style(
			style.Gap(2),
			style.PaddingX(4), style.MaxWidth(style.Percent(100)), style.Wrap(true),
			style.PaddingY(4),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}),
		).
		Children(fn)
}

func wbDockIconBtn(p design.Palette, label, tooltip, iconName string, active bool, onClick func()) myui.Element {
	bg := style.Transparent
	hover := p.Hover
	fg := p.Muted
	if active {
		bg, hover = p.Selected, p.Selected
		fg = p.Accent
	}
	return myui.ButtonBase().
		Label(label).Checked(active).
		Tooltip(tooltip).
		Style(
			style.Width(28),
			style.Height(28),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Radius(design.DefaultRadii.MD),
			style.Background(bg),
			style.Hover(style.Background(hover)), style.FocusVisible(style.Background(p.Selected)), style.Pressed(style.Background(p.Line)),
			style.Cursor(style.CursorPointer),
			style.NoShrink(true),
		).
		OnClick(onClick).
		Children(func() {
			design.Icon(iconName, 16, fg)
		})
}

func renderWhiteboardHUD(
	p design.Palette,
	s *shell.Shell,
	st *Page,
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
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Padding(12), style.Justify(style.SpaceBetween)).
		Children(func() {
			// Top-left compact floating undo/redo pill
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
						Label("wb-undo").Disabled(!canUndo).
						Tooltip(locales.NotesUndo()).
						Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(design.DefaultRadii.MD), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
						OnClick(func() { st.undoRedoWhiteboard(s, false) }).
						Children(func() { design.Icon("undo", 16, undoColor) })
					myui.ButtonBase().
						Label("wb-redo").Disabled(!canRedo).
						Tooltip(locales.NotesRedo()).
						Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(design.DefaultRadii.MD), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
						OnClick(func() { st.undoRedoWhiteboard(s, true) }).
						Children(func() { design.Icon("redo", 16, redoColor) })
				})
			})

			// Bottom section: Minimap floating above bottom-right zoom pill + centered icon tool dock
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
				if !st.wbHideMap {
					myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End)).Children(func() {
						myui.Box().
							Label("wb-minimap").
							Style(
								style.Width(160),
								style.Height(104),
								style.Padding(4),
								style.Radius(design.DefaultRadii.LG),
								style.Background(p.Elevated),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}),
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
									canvaspaint.PaintMinimap(painter, rect, &docCopy, lookupCopy, camCopy, vpW, vpH, dark)
								})
							})
					})

				}
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Wrap(true), style.Gap(8)).Children(func() {

					// Centered compact icon-only dock + 问助手 + 实时语音
					nfWhitePill(p, func() {
						wbDockIconBtn(p, "wb-tool-select", locales.NotesSelect2()+" · V", "wbCursor", activeTool.Kind == wb.ToolSelect, func() {
							st.mu.Lock()
							st.wbFocus = true
							st.WBCtrl.SetTool(wb.SelectTool())
							st.mu.Unlock()
							st.bumpDoc(s)
						})
						wbDockIconBtn(p, "wb-move-selected", locales.NotesHandMove()+" · H", "wbHand", activeTool.Kind == wb.ToolHand, func() {
							st.mu.Lock()
							st.wbFocus = true
							st.WBCtrl.SetTool(wb.HandTool())
							st.mu.Unlock()
							st.bumpDoc(s)
						})
						wbDockIconBtn(p, "wb-tool-text", locales.NotesText()+" · T", "wbText", activeTool.Kind == wb.ToolText, func() {
							st.mu.Lock()
							st.wbFocus = true
							st.WBCtrl.SetTool(wb.TextTool())
							st.mu.Unlock()
							st.bumpDoc(s)
						})
						tplBtn := wbDockIconBtn(p, "wb-template-menu", locales.NotesFrameTemplates(), "wbFrame", templateOpen, func() {
							st.wbTemplateSig.Set(!st.wbTemplateSig.Peek())
						})
						tplPlace := myui.Placement{Side: myui.SideTop, Align: style.Center}
						design.Popover(tplBtn, st.wbTemplateSig, design.PopoverOptions{Width: 216, Placement: &tplPlace}, func() {
							myui.Column().Label("wb-template-picker").Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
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
									design.ActionButton(cur.text, design.ButtonGhost, p).
										Label("wb-template-"+string(cur.id)).
										Style(style.Width(style.Percent(100)), style.Justify(style.Start)).
										OnClick(func() {
											st.wbTemplateSig.Set(false)
											st.applyCanvasTemplate(s, cur.id)
										})
								}
							})
						}, p)
						wbDockIconBtn(p, "wb-add-sticky", locales.NotesCardAddSticky()+" · C", "wbCard", activeTool.Kind == wb.ToolCard, func() {
							st.mu.Lock()
							st.wbFocus = true
							st.WBCtrl.SetTool(wb.CardTool())
							st.mu.Unlock()
							st.bumpDoc(s)
						})
						wbDockIconBtn(p, "wb-tool-sticky", locales.NotesSticky()+" · S", "wbSticky", activeTool.Kind == wb.ToolSticky, func() {
							st.mu.Lock()
							st.wbFocus = true
							st.WBCtrl.SetTool(wb.StickyTool())
							st.mu.Unlock()
							st.bumpDoc(s)
						})
						wbDockIconBtn(p, "wb-add-shape", locales.NotesRectAddShape()+" · R", "wbRect", activeTool.Kind == wb.ToolShape, func() {
							st.mu.Lock()
							st.wbFocus = true
							st.WBCtrl.SetTool(wb.ShapeTool(wb.ShapeRect))
							st.mu.Unlock()
							st.bumpDoc(s)
						})
						wbDockIconBtn(p, "wb-connect-nodes", locales.NotesArrow()+" · A", "wbArrow", activeTool.Kind == wb.ToolArrow, func() {
							st.mu.Lock()
							st.wbFocus = true
							st.WBCtrl.SetTool(wb.ArrowTool())
							st.mu.Unlock()
							st.bumpDoc(s)
						})
						wbDockIconBtn(p, "wb-tool-timeline", locales.NotesTimeline()+" · L", "wbTimeline", activeTool.Kind == wb.ToolTimeline, func() {
							st.mu.Lock()
							st.wbFocus = true
							st.WBCtrl.SetTool(wb.TimelineTool())
							st.mu.Unlock()
							st.bumpDoc(s)
						})
						wbDockIconBtn(p, "wb-tool-table", locales.NotesTable(), "wbTable", activeTool.Kind == wb.ToolTable, func() {
							st.mu.Lock()
							st.wbFocus = true
							st.WBCtrl.SetTool(wb.TableTool())
							st.mu.Unlock()
							st.bumpDoc(s)
						})
						wbDockIconBtn(p, "wb-tool-pen", locales.NotesPen()+" · P", "wbPen", activeTool.Kind == wb.ToolPen, func() {
							st.mu.Lock()
							st.wbFocus = true
							st.WBCtrl.SetTool(wb.PenTool())
							st.mu.Unlock()
							st.bumpDoc(s)
						})
						wbDockIconBtn(p, "wb-tool-highlighter", locales.NotesHighlighter()+" · B", "wbHighlighter", activeTool.Kind == wb.ToolHighlighter, func() {
							st.mu.Lock()
							st.wbFocus = true
							st.WBCtrl.SetTool(wb.HighlighterTool())
							st.mu.Unlock()
							st.bumpDoc(s)
						})
						wbDockIconBtn(p, "wb-tool-eraser", locales.NotesEraser()+" · E", "wbEraser", activeTool.Kind == wb.ToolEraser, func() {
							st.mu.Lock()
							st.wbFocus = true
							st.WBCtrl.SetTool(wb.EraserTool())
							st.mu.Unlock()
							st.bumpDoc(s)
						})
						wbDockIconBtn(p, "wb-tool-sticker", locales.NotesSticker(), "wbSticker", activeTool.Kind == wb.ToolSticker, func() {
							st.mu.Lock()
							st.wbFocus = true
							st.WBCtrl.SetTool(wb.StickerTool("star"))
							st.mu.Unlock()
							st.bumpDoc(s)
						})

						// Focus the current selection.
						myui.ButtonBase().
							Label("wb-guidance-focus").Tooltip(design.PickLocale(!notesIsEn(s), "聚焦所选对象", "Focus selection")).Disabled(st.ServerSynced && len(ctrl.Selection) == 0).
							Style(
								style.Direction(style.Horizontal),
								style.Height(28),
								style.PaddingX(8),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(design.DefaultRadii.MD),
								style.Background(p.Accent),
								style.Hover(style.Background(p.AccentHover)),
								style.Cursor(style.CursorPointer),
								style.NoShrink(true),
							).
							OnClick(func() {
								st.mu.Lock()
								if st.ServerSynced {
									ids := st.WBCtrl.Selection
									if len(ids) > 0 {
										st.WBGuidance.FocusElement(ids[0], "")
										st.WBGuidance.SetHighlights(ids...)
									}
								} else {
									st.WBGuidance.FocusElement("wb-node-crdt", "已聚焦 core-gateway 鉴权层")
									st.WBGuidance.SetHighlights("wb-node-crdt", "wb-node-note")
								}
								if target, ok := st.WBGuidance.ResolveCamera(st.WBCtrl); ok {
									st.WBCamera.PanX = float32(target.PanX)
									st.WBCamera.PanY = float32(target.PanY)
									st.WBCamera.Zoom = float32(target.Zoom)
									st.WBCamera.ClampZoom()
								}
								st.mu.Unlock()
								st.bumpDoc(s)
							}).
							Children(func() {
								design.Icon("enlarge", 16, p.OnAccent)
							})

						// Subtle ● 实时语音 pill (starts/stops real MOSS Live voice call with whiteboard context + toggles CanvasGuidance follow)
						voiceActive := s != nil && s.Voice != nil && s.Voice.Snapshot().Active
						voiceBg := p.Side
						voiceDot := p.Faint
						if voiceActive {
							voiceDot = p.Leaf
						}
						if followActive || voiceActive {
							voiceBg = p.Selected
						}
						if voiceActive && s.Voice.Snapshot().Muted {
							voiceDot = p.Wheat
						}
						myui.ButtonBase().
							Label("wb-guidance-follow").
							Style(
								style.Direction(style.Horizontal),
								style.Height(28),
								style.PaddingX(8),
								style.Gap(4),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(design.DefaultRadii.MD),
								style.Background(voiceBg),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Hover(style.Background(p.Hover)),
								style.Cursor(style.CursorPointer),
								style.NoShrink(true),
							).
							OnClick(func() {
								var wbContext string
								var startLive bool
								st.mu.Lock()
								st.WBFollowActive = !st.WBFollowActive
								startLive = st.WBFollowActive
								selID := ""
								if st.SelectedNoteID != nil {
									selID = st.SelectedNoteID.Peek()
								}
								for _, e := range st.Entries {
									if e.ID == selID && e.Title != "" {
										wbContext = "白板：" + e.Title
										break
									}
								}
								if wbContext == "" {
									wbContext = "白板画布"
								}
								if st.WBFollowActive {
									if !st.ServerSynced && len(st.WBCtrl.Doc.Presences) == 0 {
										status := "实时语音协作就绪"
										st.WBCtrl.Doc.Presences = []wb.Presence{{
											ID: "agent-codex", Name: "小谷", Kind: wb.PresenceKindCursor,
											Color: wb.PresenceCoral, X: 455, Y: 190, Status: &status,
										}}
									}
									if !st.ServerSynced {
										st.WBGuidance.Follow("agent-codex")
									}
									st.WBGuidance.Banner = "实时语音已开启 · " + wbContext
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
								if s != nil {
									if startLive {
										s.StartVoiceCall(wbContext)
									} else if s.Voice != nil && s.Voice.Snapshot().Active {
										s.StopVoiceCall("whiteboard toggle")
									}
								}
								st.bumpDoc(s)
							}).
							Children(func() {
								design.StatusDot(6, voiceDot)
								design.Text(locales.NotesLiveVoice(), design.RoleCaption, p, style.TextColor(p.Ink), style.SingleLine(true))
							})
					})

					// Bottom-right Zoom + Fit + Grid + Minimap pill
					nfWhitePill(p, func() {
						wbDockIconBtn(p, "wb-zoom-out", "Zoom out", "minus", false, func() {
							st.mu.Lock()
							st.WBCamera.ZoomAt(float32(ctrl.ViewportW/2), float32(ctrl.ViewportH/2), 1/1.2)
							st.mu.Unlock()
							st.bumpDoc(s)
						})
						myui.ButtonBase().Label("wb-zoom-reset").Tooltip("100% · 0").Style(style.Width(48), style.Height(28), style.Radius(design.DefaultRadii.MD), style.Align(style.Center), style.Justify(style.Center), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).OnClick(func() { st.mu.Lock(); st.WBCamera.Reset(); st.mu.Unlock(); st.bumpDoc(s) }).Children(func() { design.Text(fmt.Sprintf("%d%%", zoomPct), design.RoleBody, p, style.FontFeatures("tnum")) })
						wbDockIconBtn(p, "wb-zoom-in", "Zoom in", "add", false, func() {
							st.mu.Lock()
							st.WBCamera.ZoomAt(float32(ctrl.ViewportW/2), float32(ctrl.ViewportH/2), 1.2)
							st.mu.Unlock()
							st.bumpDoc(s)
						})
						wbDockIconBtn(p, "wb-fit", locales.NotesFitView()+" · 1", "wbFit", false, func() {
							st.mu.Lock()
							if bounds, ok := ctrl.Doc.ContentBounds(); ok {
								ctrl.Camera.FitBounds(bounds, ctrl.ViewportW, ctrl.ViewportH, 72, 1)
								st.syncBoardCameraLocked()
							} else {
								st.WBCamera.Reset()
							}
							st.mu.Unlock()
							st.bumpDoc(s)
						})
						wbDockIconBtn(p, "wb-grid-toggle", locales.NotesToggleGrid(), "catalog", ctrl.Doc.Meta.Grid == wb.GridDots, func() {
							st.mu.Lock()
							if st.WBCtrl.Doc.Meta.Grid == wb.GridArchitectural {
								st.WBCtrl.Doc.Meta.Grid = wb.GridDots
							} else {
								st.WBCtrl.Doc.Meta.Grid = wb.GridArchitectural
							}
							st.mu.Unlock()
							st.persistWhiteboard(s, "grid")
							st.bumpDoc(s)
						})
						wbDockIconBtn(p, "wb-minimap-toggle", locales.NotesMinimap(), "wbMinimap", !st.wbHideMap, func() {
							st.mu.Lock()
							st.wbHideMap = !st.wbHideMap
							st.mu.Unlock()
							st.bumpDoc(s)
						})
					})
				})
			})
		})
}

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

func (st *Page) persistWhiteboard(s *shell.Shell, summary string) {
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
		st.writeNoteFile(s, noteID, entryPath, encoded, summary)
	}
	st.emitPresence(s, noteID, "canvas:"+noteID, summary)
}

func (st *Page) undoRedoWhiteboard(s *shell.Shell, redo bool) {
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
	if len(st.WBCtrl.RunAction(action)) == 0 {
		st.mu.Unlock()
		return
	}
	st.WBCtrl.RebuildIndex()
	st.LastStatusMsg = summary
	st.mu.Unlock()

	st.persistWhiteboard(s, summary)
	st.markViewDirty(s)
}

func (st *Page) applyCanvasTemplate(s *shell.Shell, tpl protocol.WhiteboardMeetingTemplateId) {
	noteID := st.SelectedNoteID.Get()
	mode := protocol.WhiteboardTemplateModeApply
	origin := "human:desktop"
	summary := "apply template " + string(tpl)
	_, _ = st.callNote(s, protocol.EndpointNoteCanvasApplyTemplate.Op(), protocol.NoteCanvasApplyTemplateRequest{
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

	st.emitPresence(s, noteID, "template:"+string(tpl), summary)
	st.markViewDirty(s)
}

func boardModifiers(m myui.Modifiers) wb.Modifiers {
	return wb.Modifiers{Shift: m&myui.Shift != 0, Alt: m&myui.Alt != 0, Accel: m&(myui.Cmd|myui.Ctrl) != 0}
}

func (st *Page) syncBoardCameraLocked() {
	cam := st.WBCtrl.Camera
	st.WBCamera.PanX, st.WBCamera.PanY, st.WBCamera.Zoom = float32(cam.PanX), float32(cam.PanY), float32(cam.Zoom)
	st.WBCamera.ClampZoom()
}

func (st *Page) boardKey(s *shell.Shell, k myui.KeyEvent) bool {
	if myui.Current().FocusTakesText() || k.Mods&myui.Alt != 0 {
		return false
	}
	mods := boardModifiers(k.Mods)
	key := map[myui.Key]string{myui.KeyEnter: "enter", myui.KeyEscape: "escape", myui.KeyBackspace: "backspace", myui.KeyDelete: "delete", myui.KeyUp: "up", myui.KeyDown: "down", myui.KeyLeft: "left", myui.KeyRight: "right", myui.KeyBracketLeft: "[", myui.KeyBracketRight: "]", myui.Key0: "0", myui.Key1: "1", myui.Key2: "2"}[k.Key]
	if k.Key >= myui.KeyA && k.Key <= myui.KeyZ {
		letter := rune('a') + rune(k.Key-myui.KeyA)
		keys := "vhtfcsrodpbeal"
		if mods.Accel {
			keys = "zydaglcxv"
		}
		if !strings.ContainsRune(keys, letter) {
			return false
		}
		key = string(letter)
	} else if mods.Accel && k.Key != myui.Key0 && k.Key != myui.Key1 && k.Key != myui.Key2 {
		return false
	}
	if key == "" {
		return false
	}
	st.mu.Lock()
	if st.wbEdit != nil || st.WBCtrl == nil {
		st.mu.Unlock()
		return false
	}
	effects := st.WBCtrl.HandleKeyDown(key, mods)
	st.syncBoardCameraLocked()
	st.mu.Unlock()
	st.applyBoardEffects(s, effects, true)
	return true
}

func (st *Page) applyBoardEffects(s *shell.Shell, effects []wb.ControllerEffect, settled bool) {
	save := false
	for _, e := range effects {
		switch e.Kind {
		case wb.EffectFlushBatch:
			save = true
		case wb.EffectOpenInlineEditor:
			st.mu.Lock()
			st.wbEdit = e.Inline
			if e.Inline != nil {
				st.wbTitle = myui.NewSignal(e.Inline.Title)
				st.wbBody = myui.NewSignal(e.Inline.Body)
			}
			st.mu.Unlock()
		}
	}
	if save {
		st.persistWhiteboard(s, "canvas edit")
	}
	if settled {
		st.mu.Lock()
		st.wbFocus = true
		st.mu.Unlock()
		st.bumpDoc(s)
	}
}

// Place the editor over the target, outside the canvas pointer handler.
func (st *Page) boardEditor(s *shell.Shell, p design.Palette, ctrl *wb.WhiteboardController, target *wb.InlineEditTarget) {
	title, body := st.wbTitle, st.wbBody
	finish := func(save bool) {
		st.mu.Lock()
		if st.WBCtrl != ctrl || st.wbEdit != target {
			st.mu.Unlock()
			return
		}
		st.wbEdit = nil
		var effects []wb.ControllerEffect
		if save {
			effects = ctrl.CommitInlineEdit(target.ID, title.Peek(), body.Peek(), target.MilestoneIndex)
		}
		st.mu.Unlock()
		st.applyBoardEffects(s, effects, true)
	}
	x := max(8, min(target.ScreenRect.X, ctrl.ViewportW-288))
	y := max(8, min(target.ScreenRect.Y, ctrl.ViewportH-164))
	myui.Column().Label("wb-editor").Style(style.Position(style.Absolute), style.Left(float32(x)), style.Top(float32(y)), style.ZIndex(20), style.Width(280), style.MaxWidth(style.Percent(100)), style.Padding(8), style.Gap(8), style.Background(p.Elevated), style.Radius(design.DefaultRadii.LG), style.BorderWidth(1), style.BorderColor(p.Line), style.Shadow(style.BoxShadow{Y: 4, Blur: 14, Color: p.Float})).Children(func() {
		field := design.BareInput(title, p)
		field.Label("wb-title").AutoFocus(myui.FocusOptions{}).Style(style.Width(style.Fill), style.Height(28), style.PaddingX(8), style.FontSize(14), style.TextColor(p.Ink), style.Background(p.Page), style.Radius(design.DefaultRadii.SM), style.BorderWidth(1), style.BorderColor(p.Focus))
		field.OnSubmit(func() {
			if !field.Composing() {
				finish(true)
			}
		})
		field.OnTextKey(func(k myui.TextKey) bool {
			if k.Key == myui.KeyEscape && !field.Composing() {
				finish(false)
				return true
			}
			return false
		})
		if el := ctrl.Doc.Element(target.ID); el != nil {
			if _, ok := el.Kind.(*wb.ShapeElement); ok {
				area := design.HeadlessTextArea(body)
				area.Label("wb-body").Style(style.Width(style.Fill), style.Height(56), style.Padding(6), style.FontSize(13), style.TextColor(p.Ink), style.Background(p.Side), style.Radius(design.DefaultRadii.SM))
				area.OnTextKey(func(k myui.TextKey) bool {
					if k.Key == myui.KeyEscape && !area.Composing() {
						finish(false)
						return true
					}
					return false
				})
			}
		}
		myui.Row().Style(style.Justify(style.End), style.Gap(4)).Children(func() {
			design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).Label("wb-cancel").OnClick(func() { finish(false) })
			design.ActionButton(locales.CommonSave(), design.ButtonPrimary, p).Label("wb-save").OnClick(func() { finish(true) })
		})
	})
}
