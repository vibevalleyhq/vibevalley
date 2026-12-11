package video

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/pkg/dolly"

	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

func renderDollyStudioView(p design.Palette, s *shell.Shell, st *Page, proj *dollyCatalogEntry, winCtx *myui.Context) {
	exportSig := st.ensureExportMenuSig()
	myui.Watch(exportSig.Get, func(open, _ bool) {
		st.mu.Lock()
		st.ExportMenuOpen = open
		st.mu.Unlock()
	})
	track := func() {
		_ = st.rev.Get()
		if s != nil && s.Rev != nil {
			_ = s.Rev.Get()
		}
	}

	myui.Dynamic(func() {
		track()
		st.mu.Lock()
		activeFile := st.ActiveFile
		if activeFile == "" {
			activeFile = "scenes/main.js"
		}
		leftPaneOpen := st.LeftPaneOpen
		zoomMode := st.ZoomMode
		showBoxes := st.ShowBoxes
		showSafe := st.ShowSafe
		exportRunning := st.ExportRunning
		exportKind := st.ExportKind
		exportProgress := st.ExportProgress
		inspectorOpen := st.InspectorOpen
		statusMsg := st.StatusMessage
		st.mu.Unlock()

		// Top 44px Studio Toolbar matching VideoTopBar.tsx
		design.Toolbar(p, func() {
			design.ActionButtonWithIcon("back", locales.VideoProjects(), design.ButtonGhost, p).
				Label("video-back-gallery").
				Style(style.Height(28), style.PaddingX(8)).
				OnClick(func() {
					st.mu.Lock()
					st.ActiveProjectID = ""
					st.Playing = false
					st.ExportMenuOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
			design.IconToggleButton("sidebar", 14, locales.VideoProjectFiles(), leftPaneOpen, p).
				Label("video-toggle-left-pane").
				OnClick(func() {
					st.mu.Lock()
					st.LeftPaneOpen = !st.LeftPaneOpen
					st.mu.Unlock()
					st.bump(s)
				})
			myui.Box().Style(style.Width(1), style.Height(14), style.Background(p.Line), style.NoShrink(true))
			design.Text(proj.Name, design.RoleBody, p, style.SingleLine(true))
			design.Tag(activeFile, design.TagToneNeutral, p)
			renderVideoResolutionButton(p, s, st, proj)
		}, func() {
			design.ActionButtonWithIcon("wbFit", strings.ToUpper(zoomMode), design.ButtonSecondary, p).
				Label("video-zoom-cycle").
				Style(style.Height(26), style.PaddingX(8)).
				OnClick(func() {
					modes := []string{"fit", "fill", "50%", "100%", "200%"}
					next := "fit"
					for i, m := range modes {
						if m == zoomMode {
							next = modes[(i+1)%len(modes)]
							break
						}
					}
					st.mu.Lock()
					st.ZoomMode = next
					st.mu.Unlock()
					st.bump(s)
				})

			design.IconToggleButton("wbRect", 14, locales.VideoShowBoxes(), showBoxes, p).
				Label("video-toggle-boxes").
				OnClick(func() {
					st.mu.Lock()
					st.ShowBoxes = !st.ShowBoxes
					st.mu.Unlock()
					st.bump(s)
				})

			design.IconToggleButton("wbFrame", 14, locales.VideoSafeArea(), showSafe, p).
				Label("video-toggle-safe").
				OnClick(func() {
					st.mu.Lock()
					st.ShowSafe = !st.ShowSafe
					st.mu.Unlock()
					st.bump(s)
				})

			myui.Box().Style(style.Width(1), style.Height(14), style.Background(p.Line), style.NoShrink(true))

			exportBtn := design.ActionButtonWithIcon("download", locales.VideoExport(), design.ButtonPrimary, p).
				Label("video-export-menu-btn").
				Style(style.Height(28)).
				OnClick(func() {
					next := !exportSig.Peek()
					st.mu.Lock()
					st.ExportMenuOpen = next
					st.mu.Unlock()
					exportSig.Set(next)
				})
			exportPlace := myui.Placement{Side: myui.SideBottom, Align: style.End}
			design.Popover(exportBtn, exportSig, design.PopoverOptions{Width: 420, Placement: &exportPlace}, func() {
				renderVideoExportMenu(p, s, st, proj)
			}, p)

			design.IconToggleButton("sidebarRight", 14, locales.VideoToggleInspector(), inspectorOpen, p).
				Label("video-toggle-inspector").
				OnClick(func() {
					st.mu.Lock()
					st.InspectorOpen = !st.InspectorOpen
					st.mu.Unlock()
					st.bump(s)
				})
		})

		if exportRunning {
			pct := int(math.Round(exportProgress * 100))
			progressLabel := fmt.Sprintf("%s (%s %d%%)", locales.VideoExportTarget(), strings.ToUpper(exportKind), pct)
			design.NoticeStrip("video", progressLabel, locales.CommonCancel(), design.TagToneOk, func() {
				st.mu.Lock()
				st.cancelExportLocked()
				st.mu.Unlock()
				st.bump(s)
			}, p)
		}
		if statusMsg != "" {
			design.NoticeStrip("check", statusMsg, locales.CommonDismiss(), design.TagToneOk, func() {
				st.mu.Lock()
				st.StatusMessage = ""
				st.mu.Unlock()
				st.bump(s)
			}, p)
		}
	})

	// 3-Pane Studio Body: Collapsible Left Asset/File Tree | Stage + Multi-Track Timeline | Collapsible Right Inspector/Script/Activity
	// Auto-collapse secondary inspector pane on compact windows (<1100px) so the stage never clips (VV-075).
	myui.Row().
		Label("video-studio-body").
		Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)), style.Overflow(style.Clip)).
		Children(func() {
			myui.Show(func() bool {
				track()
				st.mu.Lock()
				open := st.LeftPaneOpen
				st.mu.Unlock()
				return open
			}, func() {
				renderVideoLeftPane(p, s, st, proj)
			})

			// Center: Live DollyHost Stage + Multi-Track Timeline
			myui.Column().
				Label("video-stage-column").
				Style(style.Grow(1), style.MinWidth(0), style.Height(style.Percent(100)), style.Background(p.Side)).
				Children(func() {
					myui.Dynamic(func() {
						track()
						st.mu.Lock()
						playing := st.Playing
						looping := st.Looping
						rate := st.PlaybackRate
						currentTime := st.CurrentTime
						tlZoom := st.TimelineZoom
						selectedKFID := st.SelectedKFID
						zoomMode := st.ZoomMode
						showBoxes := st.ShowBoxes
						showSafe := st.ShowSafe
						st.mu.Unlock()

						myui.Column().
							Style(
								style.Grow(1),
								style.MinHeight(0),
								style.Width(style.Percent(100)),
								style.Padding(16),
								style.Align(style.Center),
								style.Justify(style.Center),
							).
							Children(func() {
								stageW := float32(640)
								stageH := float32(360)
								switch zoomMode {
								case "50%":
									stageW, stageH = 440, 248
								case "100%":
									stageW, stageH = 720, 405
								case "200%":
									stageW, stageH = 780, 438
								}
								myui.Box().
									Label("video-dolly-stage-frame").
									Style(
										style.Width(stageW),
										style.Height(stageH),
										style.Radius(10),
										style.BorderWidth(1),
										style.BorderColor(p.LineStrong),
										style.Overflow(style.Clip),
										style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 16, Color: p.Float}),
									).
									Children(func() {
										widgets.DollyHost(p, playing, func(painter *myui.Painter, viewport myui.Rect, _ widgets.CameraState) {
											tEval := currentTime
											if playing {
												now := time.Now()
												st.mu.Lock()
												dt := 1.0 / 60.0
												if !st.lastPlayTick.IsZero() {
													dt = now.Sub(st.lastPlayTick).Seconds()
													if dt < 0 {
														dt = 0
													} else if dt > 0.1 {
														dt = 0.1
													}
												}
												st.lastPlayTick = now
												step := dt * st.PlaybackRate
												next := st.CurrentTime + step
												if next >= proj.DurationSecs {
													if st.Looping {
														next = math.Mod(next, math.Max(proj.DurationSecs, 0.001))
													} else {
														next = proj.DurationSecs
														st.Playing = false
														st.lastPlayTick = time.Time{}
													}
												}
												st.CurrentTime = next
												tEval = next
												st.mu.Unlock()
											}
											dolly.PaintFrame(painter, viewport, proj.Spec, tEval, p.Dark)

											if showBoxes {
												inset := myui.Rect{X: viewport.X + 12, Y: viewport.Y + 12, W: viewport.W - 24, H: viewport.H - 24}
												painter.Border(inset, p.Accent.Alpha(0.65), 1.0, 4)
											}
											if showSafe {
												ax := viewport.W * 0.05
												ay := viewport.H * 0.05
												actionRect := myui.Rect{X: viewport.X + ax, Y: viewport.Y + ay, W: viewport.W - 2*ax, H: viewport.H - 2*ay}
												painter.Border(actionRect, p.Wheat.Alpha(0.7), 1.0, 0)
												tx := viewport.W * 0.10
												ty := viewport.H * 0.10
												titleRect := myui.Rect{X: viewport.X + tx, Y: viewport.Y + ty, W: viewport.W - 2*tx, H: viewport.H - 2*ty}
												painter.Border(titleRect, p.Water.Alpha(0.65), 1.0, 0)
											}
										})
									})
							})

						renderDollyTimelineBar(p, s, st, proj, currentTime, playing, looping, rate, tlZoom, selectedKFID)
					})
				})

			myui.Show(func() bool {
				track()
				st.mu.Lock()
				open := st.InspectorOpen
				st.mu.Unlock()
				if winW := design.WindowWidthOf(winCtx); winW > 0 && winW < 1100 {
					return false
				}
				return open
			}, func() {
				myui.DynamicOn(func() string {
					track()
					st.mu.Lock()
					tab := st.InspectorTab
					if tab == "" {
						tab = "inspector"
					}
					if tab != "inspector" {
						tab = fmt.Sprintf("%s|%s|%d|%s|%d", tab, st.ActiveFile, len(st.ActiveScript), st.ExportDigest, len(st.ActivityLogs))
					}
					st.mu.Unlock()
					return tab
				}, func(_ string) {
					st.mu.Lock()
					activeFile := st.ActiveFile
					if activeFile == "" {
						activeFile = "scenes/main.js"
					}
					activeScript := st.ActiveScript
					if activeScript == "" {
						activeScript = proj.Script
					}
					inspectorTab := st.InspectorTab
					selectedNodeID := st.SelectedNodeID
					exportDigest := st.ExportDigest
					exportBytes := st.ExportBytes
					logs := make([]dollyActivityEntry, len(st.ActivityLogs))
					copy(logs, st.ActivityLogs)
					st.mu.Unlock()
					renderDollyInspectorPanel(p, s, st, proj, inspectorTab, selectedNodeID, activeFile, activeScript, exportDigest, exportBytes, logs)
				})
			})
		})
}

func renderVideoLeftPane(p design.Palette, s *shell.Shell, st *Page, proj *dollyCatalogEntry) {
	myui.Column().
		Label("video-left-pane").
		Style(
			style.Width(232),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// Filter + New Scene + Reload Project
			myui.Row().
				Style(
					style.NoShrink(true),
					style.Padding(8),
					style.Gap(4),
					style.Align(style.Center),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					inp := myui.TextInputBase(st.FileFilter)
					inp.Placeholder(locales.VideoFilterFiles())
					inp.Label("video-file-filter").Style(
						style.Grow(1),
						style.MinWidth(0),
						style.Height(26),
						style.PaddingX(8),
						style.Radius(6),
						style.Background(p.Page),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						design.FontSans(),
						style.FontSize(12),
						style.TextColor(p.Ink),
					)
					design.IconToggleButton("add", 13.5, locales.VideoNewScene(), false, p).
						Label("video-new-scene-btn").
						OnClick(func() {
							st.addNewSceneFile(s, proj)
						})
					design.IconToggleButton("refresh", 13, locales.VideoReloadProject(), false, p).
						Label("video-reload-project").
						OnClick(func() {
							st.reloadProjectFiles(s, proj)
						})
				})

			design.ScrollContainer(p, func() {
				myui.Dynamic(func() {
					_ = st.rev.Get()
					if s != nil && s.Rev != nil {
						_ = s.Rev.Get()
					}
					query := strings.TrimSpace(strings.ToLower(st.FileFilter.Get()))
					st.mu.Lock()
					files := append([]dollyProjectAssetFile(nil), proj.Files...)
					activeFile := st.ActiveFile
					if activeFile == "" {
						activeFile = "scenes/main.js"
					}
					st.mu.Unlock()

					var scenes, manifests, audios, assets []dollyProjectAssetFile
					for _, f := range files {
						if query != "" && !strings.Contains(strings.ToLower(f.Path+" "+f.Name), query) {
							continue
						}
						switch f.Kind {
						case "Script", "Spec":
							scenes = append(scenes, f)
						case "Manifest":
							manifests = append(manifests, f)
						case "Audio":
							audios = append(audios, f)
						default:
							assets = append(assets, f)
						}
					}

					myui.Column().Style(style.Padding(6, 0, 10, 0), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
						total := len(scenes) + len(manifests) + len(audios) + len(assets)
						if total == 0 {
							design.Text(locales.VideoNoMatchingProjectFiles(), design.RoleMuted, p, style.TextColor(p.Faint), style.Padding(12))
							return
						}
						renderVideoFileSection(p, s, st, proj, locales.VideoScenes(), scenes, activeFile)
						renderVideoFileSection(p, s, st, proj, locales.VideoManifest(), manifests, activeFile)
						renderVideoFileSection(p, s, st, proj, locales.VideoAudio2(), audios, activeFile)
						renderVideoFileSection(p, s, st, proj, locales.VideoAssets(), assets, activeFile)
					})
				})
			}).Style(style.Grow(1), style.MinHeight(0))
		})
}

func renderVideoFileSection(
	p design.Palette,
	s *shell.Shell,
	st *Page,
	proj *dollyCatalogEntry,
	title string,
	items []dollyProjectAssetFile,
	activeFile string,
) {
	if len(items) == 0 {
		return
	}
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
		myui.Row().Style(style.Padding(2, 10, 2, 10), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			design.Text(title, design.RoleCaption, p)
			myui.Textf("%d", len(items)).Style(
				design.FontMono(),
				style.FontSize(10),
				style.TextColor(p.Faint),
			)
		})
		for _, f := range items {
			file := f
			active := file.Path == activeFile
			bg := style.Transparent
			iconCol := p.Muted
			weight := style.Weight(400)
			if active {
				bg = p.Selected
				iconCol = p.Accent
				weight = style.Weight(500)
			}
			iconName := "file"
			switch file.Kind {
			case "Manifest":
				iconName = "settings"
			case "Script":
				iconName = "terminal"
			case "Spec":
				iconName = "play"
			case "Audio":
				iconName = "audio"
			case "Asset":
				iconName = "media"
			}
			myui.ButtonBase().
				Label("video-file-"+file.Path).
				Style(
					style.Direction(style.Horizontal),
					style.Margin(0, 6, 0, 6),
					style.Padding(5, 8, 5, 8),
					style.Gap(6),
					style.Align(style.Center),
					style.Radius(6),
					style.Background(bg),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					st.selectProjectFile(s, proj, file)
				}).
				Children(func() {
					design.Icon(iconName, 12.5, iconCol)
					myui.Box().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip)).Children(func() {
						design.Text(design.TruncateRunes(file.Path, 20), design.RoleCode, p, style.FontWeight(weight), style.SingleLine(true))
					})
					myui.Text(formatVideoBytes(file.Bytes)).Style(
						style.NoShrink(true),
						design.FontMono(),
						style.FontSize(10),
						style.TextColor(p.Faint),
						style.SingleLine(true),
					)
				})
		}
	})
}

func renderDollyTimelineBar(
	p design.Palette,
	s *shell.Shell,
	st *Page,
	proj *dollyCatalogEntry,
	currentTime float64,
	playing bool,
	looping bool,
	rate float64,
	tlZoom float64,
	selectedKFID string,
) {
	st.mu.Lock()
	keyframes := append([]dollyKeyframeItem(nil), proj.Keyframes...)
	st.mu.Unlock()

	TimelineBar(p, TimelineBarProps{
		CurrentTime:  currentTime,
		DurationSecs: proj.DurationSecs,
		FPS:          proj.FPS,
		Playing:      playing,
		Looping:      looping,
		PlaybackRate: rate,
		TimelineZoom: tlZoom,
		SelectedKFID: selectedKFID,
		Scenes:       proj.Scenes,
		AudioTracks:  proj.AudioTracks,
		Keyframes:    keyframes,
		OnTogglePlay: func() {
			st.mu.Lock()
			st.Playing = !st.Playing
			if st.Playing {
				st.lastPlayTick = time.Now()
			} else {
				st.lastPlayTick = time.Time{}
			}
			if st.Clock != nil {
				if st.Playing {
					st.Clock.Play()
				} else {
					st.Clock.Pause()
				}
			}
			st.mu.Unlock()
			st.bump(s)
		},
		OnReplay: func() {
			st.mu.Lock()
			st.CurrentTime = 0
			st.Playing = true
			st.lastPlayTick = time.Now()
			if st.Clock != nil {
				st.Clock.SeekFrame(0)
				st.Clock.Play()
			}
			st.mu.Unlock()
			st.bump(s)
		},
		OnStepFrame: func(delta int) {
			st.seekRelativeFrames(s, proj, delta)
		},
		OnSeek: func(secs float64) {
			st.seekTo(s, proj, secs)
		},
		OnZoomOut: func() {
			st.mu.Lock()
			st.TimelineZoom = math.Max(0.5, st.TimelineZoom/1.5)
			st.mu.Unlock()
			st.bump(s)
		},
		OnZoomFit: func() {
			st.mu.Lock()
			st.TimelineZoom = 1.0
			st.mu.Unlock()
			st.bump(s)
		},
		OnZoomIn: func() {
			st.mu.Lock()
			st.TimelineZoom = math.Min(4.0, st.TimelineZoom*1.5)
			st.mu.Unlock()
			st.bump(s)
		},
		OnCycleRate: func() {
			st.mu.Lock()
			switch st.PlaybackRate {
			case 1.0:
				st.PlaybackRate = 2.0
			case 2.0:
				st.PlaybackRate = 0.5
			default:
				st.PlaybackRate = 1.0
			}
			if st.Clock != nil {
				st.Clock.SetRate(st.PlaybackRate, time.Now())
			}
			st.mu.Unlock()
			st.bump(s)
		},
		OnToggleLoop: func() {
			st.mu.Lock()
			st.Looping = !st.Looping
			if st.Clock != nil {
				st.Clock.SetLoop(st.Looping, nil)
			}
			st.mu.Unlock()
			st.bump(s)
		},
		OnSelectScene: func(sc SceneTrack) {
			st.seekTo(s, proj, sc.StartSecs)
		},
		OnSelectKeyframe: func(kf KeyframeItem) {
			st.mu.Lock()
			st.SelectedKFID = kf.ID
			st.CurrentTime = kf.TimeSecs
			st.mu.Unlock()
			st.bump(s)
		},
		OnAddKeyframe: func() {
			st.addKeyframeAtCurrentTime(s, proj)
		},
		OnNudgeSelectedKF: func(delta float64) {
			st.nudgeSelectedKeyframe(s, proj, delta)
		},
	})
}

func renderDollyInspectorPanel(
	p design.Palette,
	s *shell.Shell,
	st *Page,
	proj *dollyCatalogEntry,
	activeTab string,
	selectedNodeID string,
	activeFile string,
	activeScript string,
	exportDigest string,
	exportBytes int,
	logs []dollyActivityEntry,
) {
	actLogs := make([]InspectorActivityEntry, 0, len(logs))
	for _, entry := range logs {
		actLogs = append(actLogs, InspectorActivityEntry{
			Message: entry.Message,
			AtSecs:  entry.AtSecs,
		})
	}

	nodeMap := map[string]*dolly.DollyNode{}
	readRows := func() []InspectorOutlineRow {
		rows := flattenDollyOutline(&proj.Spec.Root, 0)
		clear(nodeMap)
		out := make([]InspectorOutlineRow, 0, len(rows))
		for _, r := range rows {
			nodeMap[r.ID] = r.NodePtr
			txt := ""
			if r.NodePtr != nil {
				txt = r.NodePtr.Text
				if txt == "" {
					txt = r.NodePtr.Label
				}
			}
			out = append(out, InspectorOutlineRow{
				ID:          r.ID,
				Kind:        r.Kind,
				Summary:     r.Summary,
				Depth:       r.Depth,
				X:           r.X,
				Y:           r.Y,
				W:           r.W,
				H:           r.H,
				Opacity:     r.Opacity,
				Rotation:    r.Rotation,
				FillHex:     r.FillHex,
				TextOrLabel: txt,
			})
		}
		return out
	}

	applyProp := func(row InspectorOutlineRow, fn func(node *dolly.DollyNode)) {
		node := nodeMap[row.ID]
		if node == nil {
			return
		}
		st.mu.Lock()
		fn(node)
		st.mu.Unlock()
		st.bump(s)
	}

	InspectorPanel(p, InspectorProps{
		ActiveTab: activeTab,
		OnSelectTab: func(next string) {
			st.mu.Lock()
			st.InspectorTab = next
			st.mu.Unlock()
			st.bump(s)
		},
		OutlineSearch:  st.OutlineSearch,
		PropFillInput:  st.PropFillInput,
		PropTextInput:  st.PropTextInput,
		Rev:            st.rev,
		ReadRows:       readRows,
		SelectedNodeID: selectedNodeID,
		ReadSelectedNodeID: func() string {
			st.mu.Lock()
			id := st.SelectedNodeID
			st.mu.Unlock()
			return id
		},
		OnSelectNode: func(row InspectorOutlineRow) {
			st.mu.Lock()
			st.SelectedNodeID = row.ID
			st.SyncedPropNodeID = row.ID
			st.PropFillInput.Set(row.FillHex)
			st.PropTextInput.Set(row.TextOrLabel)
			st.mu.Unlock()
			st.bump(s)
		},
		OnStepX: func(row InspectorOutlineRow, delta float64) {
			applyProp(row, func(node *dolly.DollyNode) {
				next := row.X + delta*10
				if err := dolly.ApplyPropertyOverride(proj.Spec, row.ID+".x", next); err != nil {
					node.X = dolly.StaticNum(next)
				}
			})
		},
		OnStepY: func(row InspectorOutlineRow, delta float64) {
			applyProp(row, func(node *dolly.DollyNode) {
				next := row.Y + delta*10
				if err := dolly.ApplyPropertyOverride(proj.Spec, row.ID+".y", next); err != nil {
					node.Y = dolly.StaticNum(next)
				}
			})
		},
		OnStepWH: func(row InspectorOutlineRow, delta float64) {
			applyProp(row, func(node *dolly.DollyNode) {
				nw := math.Max(10, row.W+delta*10)
				nh := math.Max(10, row.H+delta*10)
				if err := dolly.ApplyPropertyOverride(proj.Spec, row.ID+".width", nw); err != nil {
					node.Width = new(nw)
				}
				if err := dolly.ApplyPropertyOverride(proj.Spec, row.ID+".height", nh); err != nil {
					node.Height = new(nh)
				}
			})
		},
		OnStepOpacity: func(row InspectorOutlineRow, delta float64) {
			applyProp(row, func(node *dolly.DollyNode) {
				next := math.Max(0.05, math.Min(1.0, row.Opacity+delta*0.1))
				if err := dolly.ApplyPropertyOverride(proj.Spec, row.ID+".opacity", next); err != nil {
					node.Opacity = dolly.StaticNum(next)
				}
			})
		},
		OnStepRotation: func(row InspectorOutlineRow, delta float64) {
			applyProp(row, func(node *dolly.DollyNode) {
				next := row.Rotation + delta*15
				if err := dolly.ApplyPropertyOverride(proj.Spec, row.ID+".rotation", next); err != nil {
					node.Rotation = dolly.StaticNum(next)
				}
			})
		},
		OnApplyFill: func(row InspectorOutlineRow, hex string) {
			applyProp(row, func(node *dolly.DollyNode) {
				node.Fill = &dolly.DollyPaint{Color: hex}
			})
		},
		OnApplyText: func(row InspectorOutlineRow, text string) {
			applyProp(row, func(node *dolly.DollyNode) {
				if node.Kind == "txt" {
					node.Text = text
				} else {
					node.Label = text
				}
			})
		},
		ActiveFile:   activeFile,
		ScriptLang:   widgets.DetectCodeLanguage(activeFile),
		ActiveScript: activeScript,
		OnEvaluateScript: func() {
			st.evaluateProjectScript(s, proj, p.Dark)
		},
		OnCopyScript: func(code string) {
			platform.ClipboardWrite(code)
		},
		ExportDigest: exportDigest,
		ExportBytes:  exportBytes,
		ActivityLogs: actLogs,
		OnSeekActivity: func(atSecs float64) {
			st.seekTo(s, proj, atSecs)
		},
	})
}
