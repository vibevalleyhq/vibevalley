package video

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/locales"
)

func renderMotionStudioView(p design.Palette, s *shell.Shell, st *Page, proj *motionCatalogEntry, winCtx *myui.Context) {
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
		leftPaneOpen := st.LeftPaneOpen
		exportRunning := st.ExportRunning
		exportKind := st.ExportKind
		exportProgress := st.ExportProgress
		inspectorOpen := st.InspectorOpen
		theaterMode := st.TheaterMode
		statusMsg := st.StatusMessage
		st.mu.Unlock()
		catPos, catTotal := st.ActiveCatalogPosition()

		// Quiet 44px Studio Top Bar (matching Motion Studio / VideoTopBar.tsx)
		design.Toolbar(p, func() {
			design.ActionButtonWithIcon("back", locales.VideoProjects(), design.ButtonGhost, p).
				Label("video-back-gallery").
				Style(style.Height(28), style.PaddingX(8)).
				OnClick(func() {
					st.mu.Lock()
					st.closeAudioLocked()
					st.ActiveProjectID = ""
					st.Playing = false
					st.ExportMenuOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
			myui.Box().Style(style.Width(1), style.Height(14), style.Background(p.Line), style.NoShrink(true))
			design.Text(proj.Name, design.RoleHeading, p, style.SingleLine(true))
			if catTotal > 1 {
				myui.Row().Style(style.Align(style.Center), style.Gap(2), style.NoShrink(true)).Children(func() {
					design.CompactIconButton("back", "Previous Film ([)", design.CompactToneDefault, p).
						Label("video-prev-project").
						OnClick(func() { st.OpenAdjacentProject(s, -1) })
					design.Text(fmt.Sprintf("%d/%d", catPos, catTotal), design.RoleCaption, p, style.TextColor(p.Faint), style.SingleLine(true))
					design.CompactIconButton("next", "Next Film (])", design.CompactToneDefault, p).
						Label("video-next-project").
						OnClick(func() { st.OpenAdjacentProject(s, 1) })
				})
			}
			renderVideoResolutionButton(p, s, st, proj)
			design.IconToggleButton("folder", 14, locales.VideoProjectFiles(), leftPaneOpen, p).
				Label("video-toggle-left-pane").
				OnClick(func() {
					st.mu.Lock()
					st.LeftPaneOpen = !st.LeftPaneOpen
					st.mu.Unlock()
					st.bump(s)
				})
		}, func() {
			if exportRunning {
				pct := int(math.Round(exportProgress * 100))
				myui.Row().
					Style(
						style.Height(26),
						style.PaddingX(8),
						style.Gap(6),
						style.Align(style.Center),
						style.Radius(6),
						style.Background(p.Accent.Alpha(0.12)),
						style.BorderWidth(1),
						style.BorderColor(p.Accent.Alpha(0.35)),
						style.NoShrink(true),
					).
					Children(func() {
						myui.Box().
							Style(style.Width(64), style.Height(4), style.Radius(2), style.Background(p.Side), style.Overflow(style.Clip)).
							Children(func() {
								myui.Box().Style(
									style.Width(float32(max(4, int(math.Round(exportProgress*64))))),
									style.Height(4),
									style.Radius(2),
									style.Background(p.Accent),
								)
							})
						design.Text(fmt.Sprintf("%s %d%%", strings.ToUpper(exportKind), pct), design.RoleCode, p, style.TextColor(p.Accent), style.SingleLine(true))
						design.CompactIconButton("close", locales.CommonCancel(), design.CompactToneDefault, p).
							OnClick(func() {
								st.mu.Lock()
								st.cancelExportLocked()
								st.mu.Unlock()
								st.bump(s)
							})
					})
			}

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

			design.IconToggleButton("wbFit", 14, "Theater Mode (F)", theaterMode, p).
				Label("video-toggle-theater").
				OnClick(func() {
					st.ToggleTheaterMode(s)
				})
			design.IconToggleButton("sidebarRight", 14, locales.VideoToggleInspector()+" (I)", inspectorOpen, p).
				Label("video-toggle-inspector").
				OnClick(func() {
					st.mu.Lock()
					st.InspectorOpen = !st.InspectorOpen
					if st.InspectorOpen {
						st.TheaterMode = false
					}
					st.mu.Unlock()
					st.bump(s)
				})
		})

		if statusMsg != "" {
			design.NoticeStrip("check", statusMsg, locales.CommonDismiss(), design.TagToneOk, func() {
				st.mu.Lock()
				st.StatusMessage = ""
				st.mu.Unlock()
				st.bump(s)
			}, p)
		}
	})

	// Middle Studio Row: Optional Left File Drawer | Spacious Responsive Stage | Collapsible Right Inspector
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

			myui.Column().
				Label("video-stage-column").
				Style(
					style.Grow(1),
					style.MinWidth(0),
					style.Height(style.Percent(100)),
					style.Padding(10, 12, 8, 12),
					style.Background(p.Page),
				).
				Children(func() {
					myui.Dynamic(func() {
						track()
						st.mu.Lock()
						playing := st.Playing
						currentTime := st.CurrentTime
						zoomMode := st.ZoomMode
						showBoxes := st.ShowBoxes
						showIDs := st.ShowIDs
						showSafe := st.ShowSafe
						selectedNodeID := st.SelectedNodeID
						st.mu.Unlock()

						renderStudioViewport(p, s, st, proj, playing, currentTime, zoomMode, showBoxes, showIDs, showSafe, selectedNodeID)
					})
				})

			myui.Show(func() bool {
				track()
				st.mu.Lock()
				open := st.InspectorOpen
				st.mu.Unlock()
				if winW := design.WindowWidthOf(winCtx); winW > 0 && winW < 1080 {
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
						activeFile = "project.tsx"
					}
					activeScript := st.ActiveScript
					if activeScript == "" {
						activeScript = proj.Script
					}
					inspectorTab := st.InspectorTab
					selectedNodeID := st.SelectedNodeID
					exportDigest := st.ExportDigest
					exportBytes := st.ExportBytes
					logs := make([]motionActivityEntry, len(st.ActivityLogs))
					copy(logs, st.ActivityLogs)
					st.mu.Unlock()
					renderMotionInspectorPanel(p, s, st, proj, inspectorTab, selectedNodeID, activeFile, activeScript, exportDigest, exportBytes, logs)
				})
			})
		})

	// Full-Width Bottom Transport Bar + Proportional Multi-Lane Canvas Timeline
	myui.Dynamic(func() {
		track()
		st.mu.Lock()
		playing := st.Playing
		looping := st.Looping
		muted := st.Muted
		rate := st.PlaybackRate
		currentTime := st.CurrentTime
		tlZoom := st.TimelineZoom
		tlScroll := st.TimelineScroll
		zoomMode := st.ZoomMode
		showBoxes := st.ShowBoxes
		showIDs := st.ShowIDs
		showSafe := st.ShowSafe
		selectedKFID := st.SelectedKFID
		st.mu.Unlock()

		renderMotionTimelineBar(p, s, st, proj, currentTime, playing, looping, muted, rate, tlZoom, tlScroll, zoomMode, showBoxes, showIDs, showSafe, selectedKFID)
	})
}

func renderVideoLeftPane(p design.Palette, s *shell.Shell, st *Page, proj *motionCatalogEntry) {
	myui.Column().
		Label("video-left-pane").
		Style(
			style.Width(228),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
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
					myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
						inp := myui.TextInput(st.FileFilter).Placeholder(locales.VideoFilterFiles())
						inp.Label("video-file-filter").Style(
							style.Width(style.Percent(100)),
							style.Height(26),
							style.PaddingX(8),
							style.Radius(6),
							style.Background(p.Page),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Font(design.DefaultTypography.Sans),
							style.TextColor(p.Ink),
						)
					})
					design.IconToggleButton("add", 13, locales.VideoNewScene(), false, p).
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
					q := strings.TrimSpace(strings.ToLower(st.FileFilter.Get()))
					st.mu.Lock()
					activeFile := st.ActiveFile
					files := append([]motionProjectAssetFile(nil), proj.Files...)
					st.mu.Unlock()

					var scenes, manifest, audio, assets []motionProjectAssetFile
					for _, f := range files {
						if q != "" && !strings.Contains(strings.ToLower(f.Path), q) {
							continue
						}
						switch f.Kind {
						case "Script", "Spec":
							scenes = append(scenes, f)
						case "Manifest":
							manifest = append(manifest, f)
						case "Audio":
							audio = append(audio, f)
						default:
							assets = append(assets, f)
						}
					}

					myui.Column().Style(style.Padding(6, 0, 10, 0), style.Gap(8), style.Width(style.Percent(100))).Children(func() {
						if len(scenes)+len(manifest)+len(audio)+len(assets) == 0 {
							myui.Box().Style(style.Padding(16), style.Align(style.Center)).Children(func() {
								design.Text(locales.VideoNoMatchingProjectFiles(), design.RoleMuted, p)
							})
							return
						}
						renderVideoFileSection(p, s, st, proj, locales.VideoScenes(), scenes, activeFile)
						renderVideoFileSection(p, s, st, proj, locales.VideoManifest(), manifest, activeFile)
						renderVideoFileSection(p, s, st, proj, locales.VideoAudio(), audio, activeFile)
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
	proj *motionCatalogEntry,
	title string,
	items []motionProjectAssetFile,
	activeFile string,
) {
	if len(items) == 0 {
		return
	}
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Padding(2, 10, 2, 10), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			design.Text(title, design.RoleCaption, p, style.TextColor(p.Faint), style.SingleLine(true))
			design.Text(fmt.Sprintf("%d", len(items)), design.RoleCaption, p, style.TextColor(p.Faint), style.SingleLine(true))
		})
		for _, f := range items {
			file := f
			active := file.Path == activeFile
			bg := style.Transparent
			iconCol := p.Muted
			weight := design.FontWeightRegular
			if active {
				bg = p.Selected
				iconCol = p.Accent
				weight = design.FontWeightMedium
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
				iconName = "image"
			}
			myui.ButtonBase().
				Label("video-file-"+file.Path).
				Style(
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.Padding(5, 10, 5, 10),
					style.Gap(7),
					style.Align(style.Center),
					style.Radius(5),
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
					design.Text(formatVideoBytes(file.Bytes), design.RoleCaption, p, style.TextColor(p.Faint), style.SingleLine(true), style.NoShrink(true))
				})
		}
	})
}

func renderMotionTimelineBar(
	p design.Palette,
	s *shell.Shell,
	st *Page,
	proj *motionCatalogEntry,
	currentTime float64,
	playing bool,
	looping bool,
	muted bool,
	rate float64,
	tlZoom float64,
	tlScroll float32,
	zoomMode string,
	showBoxes, showIDs, showSafe bool,
	selectedKFID string,
) {
	st.mu.Lock()
	keyframes := append([]motionKeyframeItem(nil), proj.Keyframes...)
	showRemaining := st.ShowRemainingTime
	inSecs, outSecs, hasWorkRange := st.workRangeLocked(math.Max(0.1, proj.DurationSecs))
	st.mu.Unlock()

	TimelineBar(p, TimelineBarProps{
		CurrentTime:   currentTime,
		DurationSecs:  proj.DurationSecs,
		FPS:           proj.FPS,
		Playing:       playing,
		Looping:       looping,
		Muted:         muted,
		ShowRemaining: showRemaining,
		PlaybackRate:  rate,
		TimelineZoom:  tlZoom,
		ScrollOffset:  tlScroll,
		ZoomMode:      zoomMode,
		ShowBoxes:     showBoxes,
		ShowIDs:       showIDs,
		ShowSafe:      showSafe,
		SelectedKFID:  selectedKFID,
		Scenes:        proj.Scenes,
		AudioTracks:   proj.AudioTracks,
		Keyframes:     keyframes,
		AspectW:       proj.Width,
		AspectH:       proj.Height,
		Filmstrip:     st.FilmstripTiles(proj),
		HasWorkRange:  hasWorkRange,
		WorkInSecs:    inSecs,
		WorkOutSecs:   outSecs,
		TimelineRef:   &st.timelineEl,
		TimecodeRef:   &st.timecodeEl,
		LivePlayhead:  st.LivePlayhead,
		AutoFollowScroll: st.AutoFollowTimelineScroll,
		HoverPreview: func(tSecs float64, el myui.Element) *myui.Bitmap {
			return st.HoverPreviewBitmap(s, proj, tSecs, el)
		},
		OnSetIn: func() {
			tNow, _, _ := st.LivePlayhead()
			st.SetInPoint(s, tNow)
		},
		OnSetOut: func() {
			tNow, _, _ := st.LivePlayhead()
			st.SetOutPoint(s, tNow)
		},
		OnClearWorkRange: func() {
			st.ClearWorkRange(s)
		},
		OnDragWorkIn: func(secs float64) {
			st.SetInPoint(s, secs)
		},
		OnDragWorkOut: func(secs float64) {
			st.SetOutPoint(s, secs)
		},
		OnSeekDrag: func(secs float64) {
			st.seekLive(s, proj, secs, true)
		},
		OnSeekEnd: func(secs float64) {
			st.seekLive(s, proj, secs, false)
		},
		OnScrollTimeline: st.AutoFollowTimelineScroll,
		OnToggleRemaining: func() {
			st.mu.Lock()
			st.ShowRemainingTime = !st.ShowRemainingTime
			st.mu.Unlock()
			st.bump(s)
		},
		OnWheelZoom: func(factor, anchorSecs float64, trackWidthPx float32) {
			st.ZoomTimelineAnchored(s, proj, factor, anchorSecs, trackWidthPx)
		},
		OnTogglePlay: func() {
			st.TogglePlay(s)
		},
		OnReplay: func() {
			st.mu.Lock()
			st.CurrentTime = 0
			st.Playing = true
			st.syncAudioLocked(proj)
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
			st.ZoomTimelineAnchored(s, proj, 1.0/1.5, st.CurrentTime, 900)
		},
		OnZoomFit: func() {
			st.mu.Lock()
			st.TimelineZoom = 1.0
			st.TimelineScroll = 0
			st.mu.Unlock()
			st.bump(s)
		},
		OnZoomIn: func() {
			st.ZoomTimelineAnchored(s, proj, 1.5, st.CurrentTime, 900)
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
			st.applyAudioPlayerSettingsLocked()
			st.mu.Unlock()
			st.bump(s)
		},
		OnToggleLoop: func() {
			st.mu.Lock()
			st.Looping = !st.Looping
			st.mu.Unlock()
			st.bump(s)
		},
		OnToggleMute: func() {
			st.mu.Lock()
			st.Muted = !st.Muted
			if st.audioPlayer != nil {
				if st.Muted {
					st.audioPlayer.SetVolume(0)
				} else {
					st.audioPlayer.SetVolume(1)
				}
			}
			st.mu.Unlock()
			st.bump(s)
		},
		OnCycleZoomMode: func() {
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
			if next == "fit" || next == "fill" {
				st.PanX = 0
				st.PanY = 0
			}
			st.mu.Unlock()
			st.bump(s)
		},
		OnToggleBoxes: func() {
			st.mu.Lock()
			st.ShowBoxes = !st.ShowBoxes
			st.mu.Unlock()
			st.bump(s)
		},
		OnToggleIDs: func() {
			st.mu.Lock()
			st.ShowIDs = !st.ShowIDs
			st.mu.Unlock()
			st.bump(s)
		},
		OnToggleSafe: func() {
			st.mu.Lock()
			st.ShowSafe = !st.ShowSafe
			st.mu.Unlock()
			st.bump(s)
		},
		OnSelectScene: func(sc SceneTrack) {
			st.seekTo(s, proj, sc.StartSecs)
		},
		OnSelectKeyframe: func(kf KeyframeItem) {
			st.mu.Lock()
			st.SelectedKFID = kf.ID
			st.mu.Unlock()
			st.seekTo(s, proj, kf.TimeSecs)
		},
		OnAddKeyframe: func() {
			st.addKeyframeAtCurrentTime(s, proj)
		},
		OnNudgeSelectedKF: func(delta float64) {
			st.nudgeSelectedKeyframe(s, proj, delta)
		},
	})
}
