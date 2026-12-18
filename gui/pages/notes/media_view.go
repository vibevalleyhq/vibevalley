package notes

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/components/syntax"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/chart"
	"vibevalley.dev/vibevalley/pkg/motion"
)

func renderNotesMarkdownPane(p design.Palette, s *shell.Shell, st *Page, source string) {
	myui.Column().
		Label("notes-markdown-pane").
		Style(style.Grow(1), style.Align(style.Center), style.PaddingX(44), style.PaddingY(28), style.Background(p.Page)).
		Children(func() {
			myui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(680)).Children(func() {
				var cache any
				_ = cache
				var props rich.VvMarkdownProps
				props.Source = source
				props.Size = rich.MarkdownSizeDoc
				props.Highlight = syntax.ShikiHighlight
				if s != nil {
					props.Cache = s.Env.LayoutCache
				}
				if st != nil && st.OnOpenMarkdownLink != nil {
					cb := st.OnOpenMarkdownLink
					props.OnLinkPress = func(ev rich.VvLinkPressEvent) { cb(s, ev.URL) }
				}
				if st != nil {
					props.OnNotePress = func(ev rich.VvNotePressEvent) {
						if ev.ID == "" {
							return
						}
						st.mu.Lock()
						var target *noteEntry
						for i := range st.Entries {
							if st.Entries[i].ID == ev.ID {
								cp := st.Entries[i]
								target = &cp
								break
							}
						}
						st.mu.Unlock()
						if target != nil {
							st.selectAndLoadNote(s, *target)
						}
					}
					props.OnIssuePress = func(ev rich.VvIssuePressEvent) { s.OpenIssueNumber(ev.Number) }
				}
				rich.RenderMarkdown(p, props)
			})
		})
}

func renderNotesChartPane(p design.Palette, _ *shell.Shell, spec chart.ChartSpec) {
	specCopy := spec
	myui.Column().
		Label("notes-chart-pane").
		Style(style.Grow(1), style.Padding(20), style.Gap(12), style.Background(p.Page)).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				design.Tag("kit/chart", design.TagToneInfo, p)
				design.Text(locales.NotesInlineGpuChartPreview(), design.RoleHeading, p)
			})
			myui.Column().
				Style(
					style.Grow(1),
					style.Radius(design.DefaultRadii.LG),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					widgets.ChartHost(p, func(painter *myui.Painter, viewport myui.Rect, _ widgets.CameraState) {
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

func renderNotesMotionPane(
	p design.Palette,
	s *shell.Shell,
	st *Page,
	proj *motion.Project,
	tSecs float64,
	playing bool,
) {
	duration := 2.0
	if proj != nil && proj.Stage.Duration > 0 {
		duration = proj.Stage.Duration
	}
	clock := myui.Current()
	start := clock.Now()
	pos := myui.NewSignal(tSecs)
	var host myui.Element
	advance := func() float64 { return math.Mod(tSecs+clock.Now().Sub(start).Seconds(), duration) }
	if playing {
		var cancel func()
		var tick func()
		tick = func() {
			current := advance()
			st.mu.Lock()
			st.MotionTimeSecs = current
			st.mu.Unlock()
			pos.Set(current)
			host.Repaint()
			cancel = clock.After(time.Second/30, tick)
		}
		cancel = clock.After(time.Second/30, tick)
		myui.OnCleanup(func() { cancel() })
	}
	myui.Column().
		Label("notes-motion-pane").
		Style(style.Grow(1), style.Padding(20), style.Gap(12), style.Background(p.Page)).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					design.Tag("pkg/motion", design.TagToneInfo, p)
					myui.Dynamic(func() {
						myui.Textf("%s · t=%.2fs", locales.NotesMotionStage(), pos.Get()).Style(
							design.FontSans(),
							style.FontSize(13),
							style.FontWeight(design.FontWeightMedium),
							style.TextColor(p.Ink),
						)
					})
				})
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					playLabel := locales.CommonPlay()
					if playing {
						playLabel = locales.CommonPause()
					}
					design.ActionButton(playLabel, design.ButtonSecondary, p).
						Label("notes-motion-toggle").
						OnClick(func() {
							st.mu.Lock()
							if playing {
								st.MotionTimeSecs = advance()
							}
							st.MotionPlaying = !playing
							st.mu.Unlock()
							st.markViewDirty(s)
						})
					design.ActionButton(locales.NotesStep025s(), design.ButtonSecondary, p).
						Label("notes-motion-step").
						OnClick(func() {
							st.mu.Lock()
							st.MotionPlaying = false
							st.MotionTimeSecs = math.Mod(st.MotionTimeSecs+0.25, duration)
							st.mu.Unlock()
							st.markViewDirty(s)
						})
				})
			})
			myui.Column().
				Style(
					style.Grow(1),
					style.Radius(design.DefaultRadii.LG),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					host = widgets.MotionHost(p, false, func(painter *myui.Painter, viewport myui.Rect, _ widgets.CameraState) {
						if proj != nil {
							proj.Paint(painter, viewport, pos.Peek())
						}
					})
				})
		})
}

func renderNotesMediaTopBar(p design.Palette, s *shell.Shell, st *Page, activeEntry noteEntry, activeVersion int64) {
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
				design.Icon("video", 14, p.Muted)
				design.Text(activeEntry.Title, design.RoleBody, p, style.SingleLine(true))
			})
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				myui.Textf(locales.NotesVD(), activeVersion).Style(
					design.FontSans(),
					style.FontSize(11),
					style.TextColor(p.Faint),
					style.SingleLine(true),
				)
				design.IconButton("clock", locales.NotesHistory(), false, p).OnClick(func() {
					st.loadHistory(s, activeEntry.ID)
				})
				design.IconButton("thread", locales.NotesComments(), false, p).OnClick(func() {
					st.mu.Lock()
					st.ActiveTab = notesTabMarkdown
					st.mu.Unlock()
					st.markViewDirty(s)
				})
				moreBtn := design.IconButton("more", locales.NotesMore(), false, p).OnClick(func() {
					st.moreMenuSig.Set(!st.moreMenuSig.Peek())
				})
				endPlace := myui.Placement{Side: myui.SideBottom, Align: style.End}
				design.Popover(moreBtn, st.moreMenuSig, design.PopoverOptions{Width: 320, Placement: &endPlace}, func() {
					renderNotesMorePopover(p, s, st, activeEntry)
				}, p)
			})
		})
}

func renderNotesMediaView(p design.Palette, s *shell.Shell, st *Page, entry noteEntry) {
	st.mu.Lock()
	subTab := st.MediaSubTab
	if subTab == "" {
		subTab = "records"
	}
	rec := st.recording
	if rec.noteID != entry.ID {
		rec = meetingRecording{}
	}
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
	audioLines := []transcriptLine{
		{"00:00", "林徽 · 前端研发", "跨自然月请假现在按先扣调休后扣年假顺序实时计算，不会再丢失草稿。"},
		{"00:22", "周密 · 质量与发版", "周五下午预发环境会再跑一轮主从切换演练，确认只读降级横幅提示准确。"},
	}

	myui.Column().
		Label("notes-media-record-view").
		TrackScroll(s.ScrollState("notes:media")).
		Style(
			style.Grow(1),
			style.Height(style.Percent(100)),
			style.Padding(12, 24, 24, 24),
			style.Gap(14),
			style.Background(p.Page),
			style.Overflow(style.Scroll),
		).
		Children(func() {
			// The transcript is a sample, even when the user pairs it with a local recording.
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				design.SegmentedControl([]design.SegmentedOption{
					{ID: "records", TestLabel: "media-subtab-records", Label: locales.NotesMedia3()},
					{ID: "files", TestLabel: "media-subtab-files", Label: locales.NotesFiles0()},
				}, subTab, func(id string) {
					st.mu.Lock()
					st.MediaSubTab = id
					st.mu.Unlock()
					st.markViewDirty(s)
				}, p)
				design.Tag(locales.NotesDemo(), design.TagToneNeutral, p)
			})

			if subTab == "files" {
				renderNotesMediaFilesTabUX(p, s, st, st.SelectedNoteID.Peek())
				return
			}

			design.Text("后端网关压测数据复盘、控制台请假流改版与 12 月集中入职行政筹备", design.RoleMuted, p)

			// Card 1: Video recording + timestamped transcript rows
			myui.Column().
				Label("media-record-video-card").
				Style(
					style.Width(style.Percent(100)),
					style.Radius(design.DefaultRadii.LG),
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
								style.Width(28), style.Height(28), style.Radius(design.DefaultRadii.MD),
								style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
								style.Align(style.Center), style.Justify(style.Center),
							).Children(func() {
								design.Icon("video", 13.5, p.Accent)
							})
							myui.Column().Style(style.Gap(2)).Children(func() {
								design.Text("Q4 第八周研发与人事联合例会", design.RoleHeading, p)
								myui.Dynamic(func() {
									label := locales.NotesVideoMissing()
									if rec.name != "" {
										label = rec.name
									}
									if rec.failed || rec.player != nil && rec.player.Err() != nil {
										label = locales.NotesVideoInvalid()
									}
									design.Text(nfTruncateRunes(label, 30), design.RoleCaption, p, style.TextColor(p.Muted))
								})
							})
						})
						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							design.ActionButton(locales.NotesVideoPick(), design.ButtonSecondary, p).Label("media-video-pick").OnClick(func() {
								if path, ok := s.PickFile(locales.NotesVideoPick()); ok {
									st.openMeetingVideo(s, entry.ID, path)
								}
							})
							renderMeetingControls(p, rec.player)
						})
					})
					renderMeetingTranscript(p, rec.player)
				})

			// Card 2: Audio clip + timestamped transcript rows
			myui.Column().
				Label("media-record-audio-card").
				Style(
					style.Width(style.Percent(100)),
					style.Radius(design.DefaultRadii.LG),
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
								style.Width(28), style.Height(28), style.Radius(design.DefaultRadii.MD),
								style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
								style.Align(style.Center), style.Justify(style.Center),
							).Children(func() {
								design.Icon("call", 13.5, p.Accent)
							})
							myui.Column().Style(style.Gap(2)).Children(func() {
								design.Text("控制台审批体验走查语音片段", design.RoleHeading, p)
								design.Text(locales.NotesAudioMissing(), design.RoleCaption, p, style.TextColor(p.Muted))
							})
						})
						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							design.ActionButtonWithIcon("play", locales.CommonPlay(), design.ButtonSecondary, p).Label("media-audio-play").Disabled(true)
						})
					})
					myui.Column().Style(style.Padding(12, 14, 12, 14), style.Gap(9), style.Background(p.Page)).Children(func() {
						for _, ln := range audioLines {
							myui.Row().Style(style.Gap(12), style.Align(style.Start)).Children(func() {
								design.Text(ln.ts, design.RoleCode, p, style.TextColor(p.Faint), style.Width(42), style.NoShrink(true))
								design.Text(ln.speaker, design.RoleMuted, p, style.TextColor(p.Accent), style.NoShrink(true))
								design.Text(ln.text, design.RoleMuted, p, style.TextColor(p.Ink), style.Grow(1), style.LineHeight(1.45))
							})
						}
					})
				})

			// Card 3: Annotated image card with interactive numbered pins (1, 2) & toolbar toggles
			myui.Column().
				Label("media-record-image-card").
				Style(
					style.Width(style.Percent(100)),
					style.Radius(design.DefaultRadii.LG),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					myui.Column().Style(style.Padding(12, 14, 10, 14), style.Gap(8)).Children(func() {
						myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
							myui.Box().Style(
								style.Width(28), style.Height(28), style.Radius(design.DefaultRadii.MD),
								style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
								style.Align(style.Center), style.Justify(style.Center),
							).Children(func() {
								design.Icon("media", 13.5, p.Accent)
							})
							myui.Column().Style(style.Gap(2)).Children(func() {
								design.Text("控制台审批台走查采样截图", design.RoleHeading, p)
								design.Text("图片", design.RoleCaption, p, style.TextColor(p.Muted))
							})
						})
						design.Text("归一化坐标批注层 (与控制台整改清单实时双向关联)", design.RoleMuted, p)

						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
							design.Text("未解决 1/2", design.RoleCaption, p, style.TextColor(p.Muted))
							myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								hideLbl := locales.NotesHidePins()
								if hideAnn {
									hideLbl = locales.NotesShowPins()
								}
								design.ActionButton(hideLbl, design.ButtonGhost, p).Label("media-ann-hide").OnClick(func() {
									st.mu.Lock()
									st.MediaHideAnnotations = !st.MediaHideAnnotations
									st.mu.Unlock()
									st.markViewDirty(s)
								})
								design.ActionButton(locales.NotesUnresolved(), design.ButtonGhost, p).Label("media-ann-unresolved").OnClick(func() {
									st.mu.Lock()
									st.MediaUnresolvedOnly = !st.MediaUnresolvedOnly
									st.mu.Unlock()
									st.markViewDirty(s)
								})
								boxBtnKind := design.ButtonGhost
								if boxSelect {
									boxBtnKind = design.ButtonSecondary
								}
								design.ActionButton(locales.NotesBoxAnnotate(), boxBtnKind, p).Label("media-ann-box").OnClick(func() {
									st.mu.Lock()
									st.MediaBoxSelectMode = !st.MediaBoxSelectMode
									st.mu.Unlock()
									st.markViewDirty(s)
								})
							})
						})
					})

					selectPin := func(id int) {
						st.mu.Lock()
						st.MediaSelectedPin = id
						st.mu.Unlock()
						st.markViewDirty(s)
					}
					myui.Column().Label("media-annotated-canvas").
						Style(style.Width(style.Percent(100)), style.Height(248), style.Align(style.Center), style.Background(p.Page), style.BorderWidth(1, 0, 1, 0), style.BorderColor(p.Line)).
						Children(func() {
							renderMediaAnnotationFrame(p, hideAnn, unresolvedOnly, selPin, selectPin)
						})

					// Bottom pin summary pills
					myui.Row().Style(style.Padding(10, 14, 10, 14), style.Gap(10), style.Align(style.Center)).Children(func() {
						design.ActionButton("1 侧栏部门切换高亮偏弱", design.ButtonGhost, p).Label("media-pin-legend-1").OnClick(func() { selectPin(1) })
						if !unresolvedOnly {
							design.ActionButton("2 顶部操作按钮尺寸协调", design.ButtonGhost, p).Label("media-pin-legend-2").OnClick(func() { selectPin(2) })
						}
					})
				})
		})
}

// The image, outlines and interactive pins share the same centered frame.
// Attach each pin to an outside edge so it does not cover the marked control.
func renderMediaAnnotationFrame(p design.Palette, hideAnn, unresolvedOnly bool, selected int, selectPin func(int)) {
	const (
		sidebarLeft, sidebarTop = 8, 32
		actionRight, actionTop  = 12, 4
		pinSize                 = 20
	)
	outlineWidth := func(id int) float32 {
		if selected == id {
			return 2.5
		}
		return 1.5
	}
	myui.Box().Label("media-annotation-frame").
		Style(style.Width(style.Percent(58)), style.MaxWidth(520), style.Height(style.Percent(100)), style.Position(style.Relative)).
		Draw(func(painter *myui.Painter, bounds myui.Rect) {
			frameW, frameH := bounds.W, bounds.H
			fx, fy := bounds.X, bounds.Y
			painter.Fill(bounds, p.Page, 2)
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
				p1 := myui.Rect{X: fx + sidebarLeft, Y: fy + sidebarTop, W: sbW - 14, H: 82}
				painter.Fill(p1, p.Berry.Alpha(0.10), 4)
				drawOutline(p1, outlineWidth(1), p.Berry)
				if !unresolvedOnly {
					p2 := myui.Rect{X: fx + frameW - actionRight - 90, Y: fy + actionTop, W: 90, H: 26}
					painter.Fill(p2, p.Accent.Alpha(0.10), 4)
					drawOutline(p2, outlineWidth(2), p.Accent)
				}
			}
		}).
		Children(func() {
			if hideAnn {
				return
			}
			pin := func(id int, color style.Color, edge style.Attr, top float32) {
				num := strconv.Itoa(id)
				myui.ButtonBase().Label("media-pin-"+num).
					Style(
						style.Position(style.Absolute), edge, style.Top(top),
						style.Width(pinSize), style.Height(pinSize), style.Radius(pinSize/2),
						style.Background(color), style.BorderWidth(1), style.BorderColor(p.Page),
						style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer),
					).
					OnClick(func() { selectPin(id) }).
					Children(func() { design.Text(num, design.RoleCaption, p, style.TextColor(p.OnAccent)) })
			}
			pin(1, p.Berry, style.Left(sidebarLeft-pinSize/2), sidebarTop-pinSize/2)
			if !unresolvedOnly {
				pin(2, p.Accent, style.Right(actionRight-pinSize+2), actionTop+13-pinSize/2)
			}
		})
}

type meetingRecording struct {
	noteID, name string
	player       *myui.VideoPlayer
	failed       bool
}

// The sample transcript has no bundled recording. Only open a file explicitly
// chosen on this device, never a path taken from shared document text.
func (st *Page) openMeetingVideo(s *shell.Shell, noteID, path string) {
	player, err := video.Open(path)
	if player != nil {
		player.Pause()
	}
	st.mu.Lock()
	old := st.recording.player
	st.recording = meetingRecording{noteID: noteID, name: filepath.Base(path), player: player, failed: err != nil}
	st.mu.Unlock()
	if old != nil {
		old.Close()
	}
	st.markViewDirty(s)
}

func meetingTime(d time.Duration) string {
	return fmt.Sprintf("%02d:%02d", int(d/time.Minute), int(d/time.Second)%60)
}

func renderMeetingControls(p design.Palette, player *myui.VideoPlayer) {
	if player != nil {
		myui.OnCleanup(player.Pause)
	}
	myui.Dynamic(func() {
		ready := player != nil && player.Ready() && player.Err() == nil
		icon, label := "play", locales.CommonPlay()
		if ready && player.IsPlaying() {
			icon, label = "pause", locales.CommonPause()
		}
		btn := design.ActionButtonWithIcon(icon, label, design.ButtonSecondary, p).Label("media-video-play").Disabled(!ready)
		if ready {
			btn.OnClick(func() {
				if player.Playing() {
					player.Pause()
				} else {
					player.Play()
				}
			})
		}
	})
}

func renderMeetingTranscript(p design.Palette, player *myui.VideoPlayer) {
	lines := []struct {
		at            time.Duration
		speaker, text string
	}{
		{0, "沈括 · 后端架构", "网关在 1,500 QPS 压测下 P99 稳定到 6.4ms，Refresh Token 并发防重放锁已进入评审。"},
		{24 * time.Second, "苏晴 · 招聘与入职", "秋招 9 份正式 Offer 已全部签发，下周一报到的 6 位同学将统一安排研发 Buddy 带教。"},
		{58 * time.Second, "顾言 · 行政与薪酬", "6 台 MacBook Pro 已贴码入库，11 月差旅报销单据请提醒部门同事在 25 日 18:00 前提交。"},
	}
	if player != nil {
		myui.Show(func() bool { return player.Err() == nil }, func() {
			myui.Video(player).Fit(myui.Contain).Label("media-video-frame").Style(style.Width(style.Percent(100)), style.Height(208), style.Background(p.Page))
			myui.Dynamic(func() {
				design.Text(meetingTime(player.Position())+" / "+meetingTime(player.Duration()), design.RoleCode, p, style.TextColor(p.Muted), style.PaddingX(14))
			})
		})
	}
	myui.Column().Style(style.Padding(12, 14), style.Gap(6), style.Background(p.Page)).Children(func() {
		active := myui.NewMemo(func() int {
			if player == nil || !player.Ready() || player.Err() != nil {
				return -1
			}
			pos := player.Position()
			for i, line := range slices.Backward(lines) {
				if pos >= line.at {
					return i
				}
			}
			return -1
		})
		for i, ln := range lines {
			row := myui.Row().Label("media-video-line-"+meetingTime(ln.at)).Style(style.Gap(12), style.Align(style.Start), style.PaddingY(3))
			if player != nil {
				row.Style(style.Background(func() style.Color {
					if active.Get() == i {
						return p.Selected
					}
					return style.Transparent
				}))
			}
			row.Children(func() {
				design.Text(meetingTime(ln.at), design.RoleCode, p, style.TextColor(p.Faint), style.Width(42), style.NoShrink(true))
				design.Text(ln.speaker, design.RoleMuted, p, style.TextColor(p.Accent), style.NoShrink(true))
				design.Text(ln.text, design.RoleMuted, p, style.TextColor(p.Ink), style.Grow(1), style.LineHeight(1.45))
			})
		}
	})
}
