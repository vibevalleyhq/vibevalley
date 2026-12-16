package notes

import (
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
	zoomPct := int(st.WBCamera.Zoom * 100)
	st.mu.Unlock()
	templateOpen := st.wbTemplateSig != nil && st.wbTemplateSig.Peek()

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
							design.Tag(locales.NotesGuidance(), design.TagToneWait, p)
							design.Text(bannerText, design.RoleMuted, p, style.TextColor(p.Ink))
						})
						design.ActionButton(locales.NotesClear2(), design.ButtonGhost, p).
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

			widgets.CanvasHost(p, widgets.CanvasHostOptions{
				Label:         "whiteboard-host",
				Kind:          widgets.HostWhiteboard,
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
		})
}

func nfWhitePill(p design.Palette, fn func()) myui.Element {
	return myui.Row().
		Style(
			style.Gap(4),
			style.PaddingX(7),
			style.PaddingY(4),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.XL),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}),
		).
		Children(fn)
}

func wbDockIconBtn(p design.Palette, label, tooltip, iconName string, active bool, onClick func()) myui.Element {
	bg := style.Transparent
	fg := p.Muted
	if active {
		bg = p.Selected
		fg = p.Ink
	}
	return myui.ButtonBase().
		Label(label).
		Tooltip(tooltip).
		Style(
			style.Width(28),
			style.Height(28),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Radius(design.DefaultRadii.MD),
			style.Background(bg),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
			style.NoShrink(true),
		).
		OnClick(onClick).
		Children(func() {
			design.Icon(iconName, 14, fg)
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
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Justify(style.SpaceBetween)).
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
						Label("wb-undo").
						Tooltip(locales.NotesUndo()).
						Style(style.Width(26), style.Height(24), style.Align(style.Center), style.Justify(style.Center), style.Radius(design.DefaultRadii.MD), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
						OnClick(func() { st.undoRedoWhiteboardRPC(s, false) }).
						Children(func() { design.Icon("undo", 13.5, undoColor) })
					myui.ButtonBase().
						Label("wb-redo").
						Tooltip(locales.NotesRedo()).
						Style(style.Width(26), style.Height(24), style.Align(style.Center), style.Justify(style.Center), style.Radius(design.DefaultRadii.MD), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
						OnClick(func() { st.undoRedoWhiteboardRPC(s, true) }).
						Children(func() { design.Icon("retry", 13.5, redoColor) })
				})
			})

			// Bottom section: Minimap floating above bottom-right zoom pill + centered icon tool dock
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
				// Bottom-right live Minimap
				myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End)).Children(func() {
					myui.Box().
						Label("wb-minimap").
						Style(
							style.Width(172),
							style.Height(112),
							style.Padding(6),
							style.Radius(design.DefaultRadii.XL),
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
								canvaspaint.PaintMinimap(painter, rect, &docCopy, lookupCopy, camCopy, vpW, vpH, dark)
							})
						})
				})

				// Bottom floating tool dock (centered) + right Zoom/Grid/Minimap pill
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
					myui.Box().Style(style.Width(172), style.NoShrink(true))

					// Centered compact icon-only dock + 问助手 + 实时语音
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
						tplBtn := wbDockIconBtn(p, "wb-template-menu", locales.NotesFrameTemplates(), "wbFrame", templateOpen, func() {
							st.wbTemplateSig.Set(!st.wbTemplateSig.Peek())
						})
						tplPlace := myui.Placement{Side: myui.SideTop, Align: style.Center}
						design.Popover(tplBtn, st.wbTemplateSig, design.PopoverOptions{Width: 180, Placement: &tplPlace}, func() {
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
								style.Radius(design.DefaultRadii.Full),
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
								design.Text(locales.NotesAsk(), design.RoleCaption, p, style.TextColor(p.OnAccent), style.SingleLine(true))
							})

						// Subtle ● 实时语音 pill (starts/stops real MOSS Live voice call with whiteboard context + toggles CanvasGuidance follow)
						voiceActive := s != nil && s.Voice != nil && s.Voice.Snapshot().Active
						voiceBg := p.Side
						voiceDot := p.Leaf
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
								style.PaddingX(10),
								style.Gap(5),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(design.DefaultRadii.Full),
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
									if len(st.WBCtrl.Doc.Presences) == 0 {
										status := "实时语音协作就绪"
										st.WBCtrl.Doc.Presences = []wb.Presence{{
											ID: "agent-codex", Name: "小谷", Kind: wb.PresenceKindCursor,
											Color: wb.PresenceCoral, X: 455, Y: 190, Status: &status,
										}}
									}
									st.WBGuidance.Follow("agent-codex")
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
								st.bump(s)
							}).
							Children(func() {
								design.StatusDot(5, voiceDot)
								design.Text(locales.NotesLiveVoice(), design.RoleCaption, p, style.TextColor(p.Ink), style.SingleLine(true))
							})
					})

					// Bottom-right Zoom + Fit + Grid + Minimap pill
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
								design.FontMono(),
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

func nfWhitePillBtn(p design.Palette, text, label, iconName string, active bool, onClick func()) {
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
			style.Radius(design.DefaultRadii.MD),
			style.Background(bg),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
			style.NoShrink(true),
		).
		OnClick(onClick).
		Children(func() {
			if iconName != "" {
				design.Icon(iconName, 13, fg)
			}
			if text != "" {
				design.Text(text, design.RoleCaption, p, style.TextColor(fg), style.FontWeight(weight), style.SingleLine(true))
			}
		})
}
