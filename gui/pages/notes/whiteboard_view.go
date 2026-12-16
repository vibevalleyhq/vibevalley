package notes

import (
	"fmt"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"math"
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
						OnClick(func() { st.undoRedoWhiteboardRPC(s, false) }).
						Children(func() { design.Icon("undo", 16, undoColor) })
					myui.ButtonBase().
						Label("wb-redo").Disabled(!canRedo).
						Tooltip(locales.NotesRedo()).
						Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(design.DefaultRadii.MD), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
						OnClick(func() { st.undoRedoWhiteboardRPC(s, true) }).
						Children(func() { design.Icon("retry", 16, redoColor) })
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
											st.applyCanvasTemplateRPC(s, cur.id)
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
							st.persistWhiteboardRPC(s, "grid")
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
