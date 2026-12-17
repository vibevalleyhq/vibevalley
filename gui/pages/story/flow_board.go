package story

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

func (pg *Page) renderFlowBoard(
	hostP design.Palette,
	spec StorySpec,
	theme ThemeMode,
	vw int,
	ds Dataset,
	surf SurfaceKind,
) {
	states := spec.Flow
	if len(states) == 0 {
		return
	}

	titleByID := make(map[string]string, len(states))
	indexByID := make(map[string]int, len(states))
	for i, st := range states {
		titleByID[st.ID] = st.Title
		indexByID[st.ID] = i + 1
	}

	myui.Column().
		Label("story-flow-board-" + spec.ID).
		Style(style.Width(style.Percent(100)), style.Gap(16)).
		Children(func() {
			// 1. Top Interactive Flow Map: scannable horizontal strip of all states + transitions.
			myui.Column().
				Label("story-flow-map").
				Style(
					style.Width(style.Percent(100)),
					style.Padding(12, 14, 12, 14),
					style.Gap(8),
					style.Radius(design.DefaultRadii.LG),
					style.Background(hostP.Side),
					style.BorderWidth(1),
					style.BorderColor(hostP.Line),
				).
				Children(func() {
					myui.Dynamic(func() {
						activeID := pg.ActiveFlowState.Get()
						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
								design.Icon("branch", 13, hostP.Accent)
								design.Text("状态流转总览", design.RoleCaption, hostP, style.TextColor(hostP.Ink), style.FontWeight(design.FontWeightMedium))
								design.CountPill(fmt.Sprintf("%d 个状态", len(states)), false, hostP)
							})
							if activeID != "" {
								design.ActionButton("显示全部状态", design.ButtonGhost, hostP).
									Label("story-flow-clear-focus").
									OnClick(func() { pg.ActiveFlowState.Set("") })
							} else {
								design.Text("点选任意状态节点可高亮上下游流转关系", design.RoleCaption, hostP, style.TextColor(hostP.Faint))
							}
						})

						myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Align(style.Center), style.Gap(6)).Children(func() {
							for i, st := range states {
								cur := st
								idx := i + 1
								isSel := activeID == cur.ID
								bg := hostP.Elevated
								border := hostP.Line
								fg := hostP.Muted
								if isSel {
									bg = hostP.Selected
									border = hostP.Accent
									fg = hostP.Ink
								}
								myui.ButtonBase().
									Label("story-flow-node-"+cur.ID).
									Style(
										style.Direction(style.Horizontal),
										style.Height(28),
										style.Padding(0, 10, 0, 8),
										style.Gap(6),
										style.Align(style.Center),
										style.Radius(design.DefaultRadii.MD),
										style.Background(bg),
										style.BorderWidth(1),
										style.BorderColor(border),
										style.Hover(style.Background(hostP.Hover)),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										if pg.ActiveFlowState.Peek() == cur.ID {
											pg.ActiveFlowState.Set("")
										} else {
											pg.ActiveFlowState.Set(cur.ID)
										}
									}).
									Children(func() {
										myui.Textf("%02d", idx).Style(
											design.FontMono(),
											style.FontSize(10.5),
											style.FontWeight(design.FontWeightMedium),
											style.TextColor(hostP.Accent),
										)
										design.Text(cur.Title, design.RoleCaption, hostP, style.TextColor(fg), style.SingleLine(true))
									})
								if i < len(states)-1 {
									design.Icon("next", 11, hostP.Faint)
								}
							}
						})
					})
				})

			// 2. Multi-Artboard Grid: every state rendered statically side-by-side with zero backend.
			renderArtboardsForPalette := func(modeLabel string, stageP design.Palette) {
				myui.Dynamic(func() {
					activeID := pg.ActiveFlowState.Get()
					connected := make(map[string]bool, 4)
					if activeID != "" {
						connected[activeID] = true
						for _, st := range states {
							if st.ID == activeID {
								for _, tr := range st.Transitions {
									connected[tr.Target] = true
								}
							}
							for _, tr := range st.Transitions {
								if tr.Target == activeID {
									connected[st.ID] = true
								}
							}
						}
					}

					myui.Row().
						Label("story-flow-grid-"+modeLabel).
						Style(
							style.Width(style.Percent(100)),
							style.Wrap(true),
							style.Gap(16),
							style.Align(style.Start),
						).
						Children(func() {
							for i, st := range states {
								cur := st
								idx := i + 1
								isSel := activeID == cur.ID
								isRelated := activeID != "" && !isSel && connected[cur.ID]
								isDimmed := activeID != "" && !connected[cur.ID]

								cardW := cur.Width
								if cardW <= 0 {
									cardW = float32(min(vw, 640))
									if cardW < 340 {
										cardW = 340
									}
								}
								if vw > 0 && float32(vw) < cardW {
									cardW = float32(vw)
								}

								borderCol := stageP.Line
								if isSel {
									borderCol = stageP.Accent
								} else if isRelated {
									borderCol = stageP.Water.Alpha(0.6)
								}

								cardAttrs := []style.Attr{
									style.Width(style.Percent(100)),
									style.MaxWidth(cardW),
									style.Radius(design.DefaultRadii.LG),
									style.Background(stageP.Elevated),
									style.BorderWidth(1),
									style.BorderColor(borderCol),
									style.Overflow(style.Clip),
								}
								if isDimmed {
									cardAttrs = append(cardAttrs, style.Opacity(0.55))
								}

								myui.Column().
									Label("story-flow-state-"+cur.ID).
									Style(cardAttrs...).
									Children(func() {
										// Artboard Header.
										myui.ButtonBase().
											Label("story-flow-header-"+cur.ID).
											Style(
												style.Direction(style.Horizontal),
												style.Width(style.Percent(100)),
												style.Padding(10, 14, 10, 14),
												style.Gap(8),
												style.Align(style.Start),
												style.Justify(style.SpaceBetween),
												style.Background(stageP.Side),
												style.BorderWidth(0, 0, 1, 0),
												style.BorderColor(stageP.Line),
												style.Cursor(style.CursorPointer),
											).
											OnClick(func() {
												if pg.ActiveFlowState.Peek() == cur.ID {
													pg.ActiveFlowState.Set("")
												} else {
													pg.ActiveFlowState.Set(cur.ID)
												}
											}).
											Children(func() {
												myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
													myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Wrap(true)).Children(func() {
														myui.Textf("%02d", idx).Style(
															design.FontMono(),
															style.FontSize(11),
															style.FontWeight(design.FontWeightSemibold),
															style.TextColor(stageP.Accent),
														)
														design.Text(cur.Title, design.RoleBody, stageP, style.FontSize(13), style.FontWeight(design.FontWeightMedium), style.SingleLine(true))
													})
													if cur.Subtitle != "" {
														design.Text(cur.Subtitle, design.RoleCaption, stageP, style.TextColor(stageP.Muted))
													}
												})
												myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(6)).Children(func() {
													if cur.Badge != "" {
														design.Tag(cur.Badge, cur.Tone, stageP)
													}
												})
											})

										// Pure-Mock Live Artboard Canvas.
										myui.Column().
											Style(
												style.Width(style.Percent(100)),
												style.Padding(14),
												style.Gap(10),
												style.Background(backdropColor(stageP, surf)),
											).
											Children(func() {
												if cur.Render != nil {
													cur.Render(stageP, ds)
												}
											})

										// Outgoing Transitions Footer.
										if len(cur.Transitions) > 0 {
											myui.Row().
												Style(
													style.Width(style.Percent(100)),
													style.Wrap(true),
													style.Padding(8, 12, 8, 12),
													style.Gap(6),
													style.Align(style.Center),
													style.Background(stageP.Side.Alpha(0.65)),
													style.BorderWidth(1, 0, 0, 0),
													style.BorderColor(stageP.Line),
												).
												Children(func() {
													design.Text("流转", design.RoleCaption, stageP, style.TextColor(stageP.Faint))
													for _, tr := range cur.Transitions {
														curTr := tr
														targetLbl := titleByID[curTr.Target]
														if targetLbl == "" {
															targetLbl = curTr.Target
														}
														targetIdx := indexByID[curTr.Target]
														pillBorder := stageP.Line
														pillFg := stageP.Ink
														iconCol := stageP.Accent
														switch curTr.Kind {
														case "error":
															pillBorder = stageP.Berry.Alpha(0.4)
															pillFg = stageP.Berry
															iconCol = stageP.Berry
														case "system":
															pillBorder = stageP.Water.Alpha(0.45)
															iconCol = stageP.Water
														}
														myui.ButtonBase().
															Label(fmt.Sprintf("story-flow-edge-%s-to-%s", cur.ID, curTr.Target)).
															Style(
																style.Direction(style.Horizontal),
																style.Height(24),
																style.Padding(0, 8, 0, 8),
																style.Gap(5),
																style.Align(style.Center),
																style.Radius(999),
																style.Background(stageP.Elevated),
																style.BorderWidth(1),
																style.BorderColor(pillBorder),
																style.Hover(style.Background(stageP.Hover)),
																style.Cursor(style.CursorPointer),
															).
															OnClick(func() {
																pg.ActiveFlowState.Set(curTr.Target)
															}).
															Children(func() {
																design.Text(curTr.Trigger, design.RoleCaption, stageP, style.TextColor(pillFg), style.SingleLine(true))
																design.Icon("next", 10, iconCol)
																myui.Textf("%02d %s", targetIdx, targetLbl).Style(
																	design.FontSans(),
																	style.FontSize(10.5),
																	style.TextColor(stageP.Muted),
																	style.SingleLine(true),
																)
															})
													}
												})
										}
									})
							}
						})
				})
			}

			switch theme {
			case ThemeDual:
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(20)).Children(func() {
					design.SectionTitle(hostP, "Light Mode", fmt.Sprintf("%d states", len(states)))
					renderArtboardsForPalette("light", design.LightPalette)
					design.SectionTitle(hostP, "Dark Mode", fmt.Sprintf("%d states", len(states)))
					renderArtboardsForPalette("dark", design.DarkPalette)
				})
			case ThemeDark:
				renderArtboardsForPalette("dark", design.DarkPalette)
			default:
				renderArtboardsForPalette("light", design.LightPalette)
			}
		})
}
