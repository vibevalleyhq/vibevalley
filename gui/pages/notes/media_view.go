package notes

import (
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	mymd "github.com/egoist/mygo/ui/markdown"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/kit/chart"
	"vibevalley.dev/vibevalley/kit/dolly"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
	"vibevalley.dev/vibevalley/locales"
)

func renderNotesMarkdownPane(p components.Palette, s *shell.Shell, st *Page, source string) {
	opts := surfaces.PapertrailsMarkdownOptions(p)
	if st != nil && st.OnOpenMarkdownLink != nil {
		cb := st.OnOpenMarkdownLink
		opts.OnLink = func(url string) { cb(s, url) }
	}
	myui.Column().
		Label("notes-markdown-pane").
		Style(style.Grow(1), style.Align(style.Center), style.PaddingX(44), style.PaddingY(28), style.Background(p.Page)).
		Children(func() {
			myui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(760)).Children(func() {
				mymd.View(source, opts).Style(
					style.Width(style.Percent(100)),
					style.MaxWidth(720),
				)
			})
		})
}

func renderNotesChartPane(p components.Palette, _ *shell.Shell, spec chart.ChartSpec) {
	specCopy := spec
	myui.Column().
		Label("notes-chart-pane").
		Style(style.Grow(1), style.Padding(20), style.Gap(12), style.Background(p.Page)).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Tag("kit/chart", components.TagToneInfo, p)
				myui.Text(locales.NotesInlineGpuChartPreview()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)
			})
			myui.Column().
				Style(
					style.Grow(1),
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					surfaces.ChartHost(p, func(painter *myui.Painter, viewport myui.Rect, _ surfaces.CameraState) {
						_, _ = chart.PaintSpec(painter, &specCopy, &chart.PainterOptions{
							Viewport:       viewport,
							Fit:            true,
							Clip:           true,
							FillBackground: true,
						})
					}, nil)
				})
		})
}

func renderNotesDollyPane(
	p components.Palette,
	s *shell.Shell,
	st *Page,
	spec dolly.DollySceneSpec,
	tSecs float64,
	playing bool,
) {
	specCopy := spec
	dark := p.Dark
	myui.Column().
		Label("notes-dolly-pane").
		Style(style.Grow(1), style.Padding(20), style.Gap(12), style.Background(p.Page)).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					components.Tag("kit/dolly", components.TagToneInfo, p)
					myui.Textf("%s · t=%.2fs", locales.NotesDolly2dStage(), tSecs).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(600),
						style.TextColor(p.Ink),
					)
				})
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					playLabel := locales.CommonPlay()
					if playing {
						playLabel = locales.CommonPause()
					}
					components.ActionButton(playLabel, components.ButtonSecondary, p).
						Label("notes-dolly-toggle").
						OnClick(func() {
							st.mu.Lock()
							st.DollyPlaying = !st.DollyPlaying
							st.mu.Unlock()
							st.bump(s)
						})
					components.ActionButton(locales.NotesStep025s(), components.ButtonSecondary, p).
						Label("notes-dolly-step").
						OnClick(func() {
							st.mu.Lock()
							st.DollyTimeSecs += 0.25
							if st.DollyTimeSecs > 2.0 {
								st.DollyTimeSecs = 0
							}
							st.mu.Unlock()
							st.bump(s)
						})
				})
			})
			myui.Column().
				Style(
					style.Grow(1),
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					surfaces.DollyHost(p, playing, func(painter *myui.Painter, viewport myui.Rect, _ surfaces.CameraState) {
						dolly.PaintFrame(painter, viewport, &specCopy, tSecs, dark)
					})
				})
		})
}

func renderNotesMediaTopBar(p components.Palette, s *shell.Shell, st *Page, activeEntry noteEntry, activeVersion int64) {
	myui.Row().
		Label("notes-media-topbar").
		DragWindow().
		Style(
			style.Height(44),
			style.PaddingX(16),
			style.Gap(8),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Page),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Icon("video", 14, p.Muted)
				myui.Text(activeEntry.Title).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(500),
					style.TextColor(p.Ink),
					style.SingleLine(true),
				)
			})
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				myui.Textf(locales.NotesVD(), activeVersion).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11),
					style.TextColor(p.Faint),
					style.SingleLine(true),
				)
				components.IconButton("clock", locales.NotesHistory(), false, p).OnClick(func() {
					st.loadHistoryRPC(s, activeEntry.ID)
				})
				components.IconButton("thread", locales.NotesComments(), false, p).OnClick(func() {
					st.mu.Lock()
					st.ActiveTab = notesTabMarkdown
					st.mu.Unlock()
					st.bump(s)
				})
				components.IconButton("more", locales.NotesMore(), false, p).OnClick(func() {
					st.mu.Lock()
					st.MoreMenuOpen = !st.MoreMenuOpen
					st.mu.Unlock()
					st.bump(s)
				})
			})
		})
}

func renderNotesMediaView(p components.Palette, s *shell.Shell, st *Page, _ noteEntry) {
	st.mu.Lock()
	subTab := st.MediaSubTab
	if subTab == "" {
		subTab = "records"
	}
	vidPlaying := st.MediaVideoPlaying
	audPlaying := st.MediaAudioPlaying
	hideAnn := st.MediaHideAnnotations
	unresolvedOnly := st.MediaUnresolvedOnly
	boxSelect := st.MediaBoxSelectMode
	selPin := st.MediaSelectedPin
	st.mu.Unlock()

	type transcriptLine struct {
		ts      string
		speaker string
		text    string
	}
	videoLines := []transcriptLine{
		{"00:00", "沈括 · 后端架构", "网关在 1,500 QPS 压测下 P99 稳定到 6.4ms，Refresh Token 并发防重放锁已进入评审。"},
		{"00:24", "苏晴 · 招聘与入职", "秋招 9 份正式 Offer 已全部签发，下周一报到的 6 位同学将统一安排研发 Buddy 带教。"},
		{"00:58", "顾言 · 行政与薪酬", "6 台 MacBook Pro 已贴码入库，11 月差旅报销单据请提醒部门同事在 25 日 18:00 前提交。"},
	}
	audioLines := []transcriptLine{
		{"00:00", "林徽 · 前端研发", "跨自然月请假现在按先扣调休后扣年假顺序实时计算，不会再丢失草稿。"},
		{"00:22", "周密 · 质量与发版", "周五下午预发环境会再跑一轮主从切换演练，确认只读降级横幅提示准确。"},
	}

	myui.Column().
		Label("notes-media-record-view").
		Style(
			style.Grow(1),
			style.Height(style.Percent(100)),
			style.Padding(12, 24, 24, 24),
			style.Gap(14),
			style.Background(p.Page),
			style.Overflow(style.Scroll),
		).
		Children(func() {
			// Sub-tabs row: "媒体记录 3 | 文件 0" on left, "02:22" on right
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				components.SegmentedControl([]components.SegmentedOption{
					{ID: "records", TestLabel: "media-subtab-records", Label: locales.NotesMedia3()},
					{ID: "files", TestLabel: "media-subtab-files", Label: locales.NotesFiles0()},
				}, subTab, func(id string) {
					st.mu.Lock()
					st.MediaSubTab = id
					st.mu.Unlock()
					st.bump(s)
				}, p)
				myui.Text("02:22").Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(11),
					style.TextColor(p.Muted),
				)
			})

			if subTab == "files" {
				renderNotesMediaFilesTabUX(p, s, st, st.SelectedNoteID.Peek())
				return
			}

			myui.Text("后端网关压测数据复盘、控制台请假流改版与 12 月集中入职行政筹备").Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.TextColor(p.Muted),
			)

			// Card 1: Video recording + timestamped transcript rows
			myui.Column().
				Label("media-record-video-card").
				Style(
					style.Width(style.Percent(100)),
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					myui.Row().Style(
						style.Width(style.Percent(100)),
						style.Padding(12, 14, 12, 14),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
					).Children(func() {
						myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
							myui.Box().Style(
								style.Width(28), style.Height(28), style.Radius(components.DefaultRadii.MD),
								style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
								style.Align(style.Center), style.Justify(style.Center),
							).Children(func() {
								components.Icon("video", 13.5, p.Accent)
							})
							myui.Column().Style(style.Gap(2)).Children(func() {
								myui.Text("Q4 第八周研发与人事联合例会").Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
								myui.Text("视频 · weekly-sync.mp4").Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
							})
						})
						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							myui.Text("01:34").Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
							playIcon := "play"
							playLbl := locales.NotesPreview()
							if vidPlaying {
								playIcon = "stop"
								playLbl = locales.NotesPause2()
							}
							components.ActionButtonWithIcon(playIcon, playLbl, components.ButtonSecondary, p).Label("media-video-play").OnClick(func() {
								st.mu.Lock()
								st.MediaVideoPlaying = !st.MediaVideoPlaying
								st.mu.Unlock()
								st.bump(s)
							})
						})
					})
					myui.Column().Style(style.Padding(12, 14, 12, 14), style.Gap(9), style.Background(p.Page)).Children(func() {
						for _, ln := range videoLines {
							myui.Row().Style(style.Gap(12), style.Align(style.Start)).Children(func() {
								myui.Text(ln.ts).Style(style.Width(42), style.NoShrink(true), style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Faint))
								myui.Text(ln.speaker).Style(style.NoShrink(true), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Accent))
								myui.Text(ln.text).Style(style.Grow(1), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.LineHeight(1.45), style.TextColor(p.Ink))
							})
						}
					})
				})

			// Card 2: Audio clip + timestamped transcript rows
			myui.Column().
				Label("media-record-audio-card").
				Style(
					style.Width(style.Percent(100)),
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					myui.Row().Style(
						style.Width(style.Percent(100)),
						style.Padding(12, 14, 12, 14),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
					).Children(func() {
						myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
							myui.Box().Style(
								style.Width(28), style.Height(28), style.Radius(components.DefaultRadii.MD),
								style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
								style.Align(style.Center), style.Justify(style.Center),
							).Children(func() {
								components.Icon("call", 13.5, p.Accent)
							})
							myui.Column().Style(style.Gap(2)).Children(func() {
								myui.Text("控制台审批体验走查语音片段").Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
								myui.Text("音频 · console-review.m4a").Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
							})
						})
						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							myui.Text("00:48").Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
							playIcon := "play"
							playLbl := locales.NotesPlay()
							if audPlaying {
								playIcon = "stop"
								playLbl = locales.NotesPause()
							}
							components.ActionButtonWithIcon(playIcon, playLbl, components.ButtonSecondary, p).Label("media-audio-play").OnClick(func() {
								st.mu.Lock()
								st.MediaAudioPlaying = !st.MediaAudioPlaying
								playingNow := st.MediaAudioPlaying
								st.mu.Unlock()
								if s != nil && s.Toasts != nil && playingNow {
									s.Toasts.Push(time.Now(), locales.NotesAudioPreview(), "console-review.m4a (00:48)", components.TagToneInfo, 2*time.Second)
								}
								st.bump(s)
							})
						})
					})
					myui.Column().Style(style.Padding(12, 14, 12, 14), style.Gap(9), style.Background(p.Page)).Children(func() {
						for _, ln := range audioLines {
							myui.Row().Style(style.Gap(12), style.Align(style.Start)).Children(func() {
								myui.Text(ln.ts).Style(style.Width(42), style.NoShrink(true), style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Faint))
								myui.Text(ln.speaker).Style(style.NoShrink(true), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Accent))
								myui.Text(ln.text).Style(style.Grow(1), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.LineHeight(1.45), style.TextColor(p.Ink))
							})
						}
					})
				})

			// Card 3: Annotated image card with interactive numbered pins (1, 2) & toolbar toggles
			myui.Column().
				Label("media-record-image-card").
				Style(
					style.Width(style.Percent(100)),
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					myui.Column().Style(style.Padding(12, 14, 10, 14), style.Gap(8)).Children(func() {
						myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
							myui.Box().Style(
								style.Width(28), style.Height(28), style.Radius(components.DefaultRadii.MD),
								style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
								style.Align(style.Center), style.Justify(style.Center),
							).Children(func() {
								components.Icon("media", 13.5, p.Accent)
							})
							myui.Column().Style(style.Gap(2)).Children(func() {
								myui.Text("控制台审批台走查采样截图").Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
								myui.Text("图片").Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
							})
						})
						myui.Text("归一化坐标批注层 (与控制台整改清单实时双向关联)").Style(
							style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))

						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
							myui.Text("未解决 1/2").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
							myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								hideLbl := locales.NotesHidePins()
								if hideAnn {
									hideLbl = locales.NotesShowPins()
								}
								components.ActionButton(hideLbl, components.ButtonGhost, p).Label("media-ann-hide").OnClick(func() {
									st.mu.Lock()
									st.MediaHideAnnotations = !st.MediaHideAnnotations
									st.mu.Unlock()
									st.bump(s)
								})
								components.ActionButton(locales.NotesUnresolved(), components.ButtonGhost, p).Label("media-ann-unresolved").OnClick(func() {
									st.mu.Lock()
									st.MediaUnresolvedOnly = !st.MediaUnresolvedOnly
									st.mu.Unlock()
									st.bump(s)
								})
								boxBtnKind := components.ButtonGhost
								if boxSelect {
									boxBtnKind = components.ButtonSecondary
								}
								components.ActionButton(locales.NotesBoxAnnotate(), boxBtnKind, p).Label("media-ann-box").OnClick(func() {
									st.mu.Lock()
									st.MediaBoxSelectMode = !st.MediaBoxSelectMode
									st.mu.Unlock()
									st.bump(s)
								})
							})
						})
					})

					// Annotated wireframe image canvas
					myui.Box().
						Label("media-annotated-canvas").
						Style(
							style.Width(style.Percent(100)),
							style.Height(248),
							style.Background(p.Page),
							style.BorderWidth(1, 0, 1, 0),
							style.BorderColor(p.Line),
						).
						Draw(func(painter *myui.Painter, bounds myui.Rect) {
							frameW := min(bounds.W*0.58, 520)
							frameH := bounds.H - 2
							fx := bounds.X + (bounds.W-frameW)*0.5
							fy := bounds.Y + 1
							painter.Fill(myui.Rect{X: fx, Y: fy, W: frameW, H: frameH}, p.Page, 2)
							sbW := frameW * 0.22
							painter.Fill(myui.Rect{X: fx + 1, Y: fy + 1, W: sbW, H: frameH - 2}, p.Side, 0)
							painter.Fill(myui.Rect{X: fx + 14, Y: fy + 16, W: sbW - 28, H: 8}, p.Accent, 2)
							for i := range 3 {
								painter.Fill(myui.Rect{X: fx + 14, Y: fy + 40 + float32(i)*18, W: sbW - 34, H: 6}, p.LineStrong, 2)
							}
							mx := fx + sbW + 18
							mw := frameW - sbW - 36
							painter.Fill(myui.Rect{X: mx, Y: fy + 12, W: 70, H: 8}, p.Ink, 2)
							painter.Fill(myui.Rect{X: mx + mw - 74, Y: fy + 10, W: 74, H: 14}, p.Accent, 3)
							cardW := (mw - 16) * 0.5
							painter.Fill(myui.Rect{X: mx, Y: fy + 40, W: cardW, H: 68}, p.Elevated, 4)
							painter.Fill(myui.Rect{X: mx + 12, Y: fy + 56, W: cardW * 0.55, H: 8}, p.Faint, 2)
							painter.Fill(myui.Rect{X: mx + 12, Y: fy + 74, W: cardW * 0.72, H: 12}, p.Ink, 2)
							painter.Fill(myui.Rect{X: mx + cardW + 16, Y: fy + 40, W: cardW, H: 68}, p.Elevated, 4)
							painter.Fill(myui.Rect{X: mx + cardW + 28, Y: fy + 56, W: cardW * 0.55, H: 8}, p.Faint, 2)
							painter.Fill(myui.Rect{X: mx + cardW + 28, Y: fy + 74, W: cardW * 0.62, H: 12}, p.Water, 2)
							painter.Fill(myui.Rect{X: mx, Y: fy + 122, W: mw, H: frameH - 134}, p.Elevated, 4)
							for i := range 3 {
								ry := fy + 140 + float32(i)*28
								painter.Fill(myui.Rect{X: mx + 14, Y: ry, W: mw * 0.36, H: 8}, p.Ink, 2)
								painter.Fill(myui.Rect{X: mx + mw*0.42, Y: ry, W: 44, H: 8}, p.WarnSoft, 2)
							}
							drawOutline := func(r myui.Rect, w float32, col style.Color) {
								painter.Fill(myui.Rect{X: r.X, Y: r.Y, W: r.W, H: w}, col, 0)
								painter.Fill(myui.Rect{X: r.X, Y: r.Y + r.H - w, W: r.W, H: w}, col, 0)
								painter.Fill(myui.Rect{X: r.X, Y: r.Y, W: w, H: r.H}, col, 0)
								painter.Fill(myui.Rect{X: r.X + r.W - w, Y: r.Y, W: w, H: r.H}, col, 0)
							}
							if !hideAnn {
								p1 := myui.Rect{X: fx + 8, Y: fy + 32, W: sbW - 14, H: 82}
								painter.Fill(p1, p.Berry.Alpha(0.10), 4)
								drawOutline(p1, 1.5, p.Berry)
								if !unresolvedOnly {
									p2 := myui.Rect{X: mx + mw - 84, Y: fy + 4, W: 90, H: 26}
									painter.Fill(p2, p.Accent.Alpha(0.10), 4)
									drawOutline(p2, 1.5, p.Accent)
								}
							}
						}).
						Children(func() {
							if !hideAnn {
								myui.Row().Style(style.Padding(10, 14, 0, 14), style.Gap(8)).Children(func() {
									p1Bg := p.Berry
									if selPin == 1 {
										p1Bg = p.Berry
									}
									myui.ButtonBase().Label("media-pin-1").Style(
										style.Width(20), style.Height(20), style.Radius(components.DefaultRadii.LG),
										style.Background(p1Bg), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer),
									).OnClick(func() {
										st.mu.Lock()
										st.MediaSelectedPin = 1
										st.mu.Unlock()
										st.bump(s)
									}).Children(func() {
										myui.Text("1").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.OnAccent))
									})
									if !unresolvedOnly {
										myui.ButtonBase().Label("media-pin-2").Style(
											style.Width(20), style.Height(20), style.Radius(components.DefaultRadii.LG),
											style.Background(p.Accent), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer),
										).OnClick(func() {
											st.mu.Lock()
											st.MediaSelectedPin = 2
											st.mu.Unlock()
											st.bump(s)
										}).Children(func() {
											myui.Text("2").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.OnAccent))
										})
									}
								})
							}
						})

					// Bottom pin summary pills
					myui.Row().Style(style.Padding(10, 14, 10, 14), style.Gap(10), style.Align(style.Center)).Children(func() {
						components.ActionButton("1 侧栏部门切换高亮偏弱", components.ButtonGhost, p).Label("media-pin-legend-1").OnClick(func() {
							st.mu.Lock()
							st.MediaSelectedPin = 1
							st.mu.Unlock()
							st.bump(s)
						})
						if !unresolvedOnly {
							components.ActionButton("2 顶部操作按钮尺寸协调", components.ButtonGhost, p).Label("media-pin-legend-2").OnClick(func() {
								st.mu.Lock()
								st.MediaSelectedPin = 2
								st.mu.Unlock()
								st.bump(s)
							})
						}
					})
				})
		})
}
