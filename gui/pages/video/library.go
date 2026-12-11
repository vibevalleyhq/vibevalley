package video

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"

	"vibevalley.dev/vibevalley/locales"
)

// Render mounts the Video Gallery or Motion Studio route inside the desktop Shell.
func (st *Page) Render(s *shell.Shell) {
	st.EnsureDiscoveredAsync(s)
	p := s.Env.Palette
	winCtx := myui.Current()
	track := func() {
		_ = st.rev.Get()
		if s != nil && s.Rev != nil {
			_ = s.Rev.Get()
		}
	}
	myui.DynamicOn(func() string {
		track()
		st.mu.Lock()
		id := ""
		if proj := st.activeProjectLocked(); proj != nil {
			id = proj.ID
		}
		st.mu.Unlock()
		return id
	}, func(activeID string) {
		myui.Column().
			Label("video-view").
			Focusable().
			OnKey(func(k myui.KeyEvent) bool {
				return st.HandleStudioKey(s, winCtx, k)
			}).
			Style(
				style.Grow(1),
				style.Width(style.Percent(100)),
				style.Height(style.Percent(100)),
				style.Background(p.Page),
				style.Overflow(style.Clip),
			).
			Children(func() {
				if activeID == "" {
					renderVideoGalleryTopBar(p, s, st)
					myui.Show(func() bool {
						track()
						st.mu.Lock()
						v := st.NewDialogOpen
						st.mu.Unlock()
						return v
					}, func() {
						renderVideoNewProjectBar(p, s, st)
					})
					myui.Show(func() bool {
						track()
						st.mu.Lock()
						v := st.OpenFolderOpen
						st.mu.Unlock()
						return v
					}, func() {
						renderVideoOpenFolderBar(p, s, st)
					})
					myui.Show(func() bool {
						track()
						st.mu.Lock()
						v := st.StatusMessage != ""
						st.mu.Unlock()
						return v
					}, func() {
						myui.Dynamic(func() {
							track()
							st.mu.Lock()
							statusMsg := st.StatusMessage
							st.mu.Unlock()
							if statusMsg != "" {
								design.NoticeStrip("info", statusMsg, locales.CommonDismiss(), design.TagToneOk, func() {
									st.mu.Lock()
									st.StatusMessage = ""
									st.mu.Unlock()
									st.bump(s)
								}, p)
							}
						})
					})
					renderMotionGalleryGrid(p, s, st)
				} else {
					st.mu.Lock()
					activeProj := st.activeProjectLocked()
					st.mu.Unlock()
					if activeProj != nil {
						renderMotionStudioView(p, s, st, activeProj, winCtx)
					}
				}
			})
	})
}

func renderVideoGalleryTopBar(
	p design.Palette,
	s *shell.Shell,
	st *Page,
) {
	design.Toolbar(p, func() {
		design.Icon("video", 15, p.Accent)
		design.Text(locales.VideoMotionProjects(), design.RoleBody, p, style.SingleLine(true))
		myui.Dynamic(func() {
			_ = st.rev.Get()
			if s != nil && s.Rev != nil {
				_ = s.Rev.Get()
			}
			st.mu.Lock()
			totalCount := max(st.CatalogTotalCount, len(st.Catalog))
			st.mu.Unlock()
			if totalCount > 0 {
				design.CountPill(fmt.Sprintf("%d", totalCount), false, p)
			}
		})
	}, func() {
		myui.Dynamic(func() {
			_ = st.rev.Get()
			st.mu.Lock()
			activeAspect := st.LibraryAspect
			if activeAspect == "" {
				activeAspect = "All"
			}
			activeSort := st.LibrarySort
			if activeSort == "" {
				activeSort = "recent"
			}
			st.mu.Unlock()

			// Segmented aspect ratio filter pills (All, 16:9, 9:16, 4:5)
			myui.Row().
				Style(
					style.Align(style.Center),
					style.Gap(2),
					style.Padding(2),
					style.Radius(6),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.NoShrink(true),
				).
				Children(func() {
					for _, af := range []string{"All", "16:9", "9:16", "4:5"} {
						aspect := af
						sel := activeAspect == aspect
						bg := style.Transparent
						txtCol := p.Muted
						if sel {
							bg = p.Elevated
							txtCol = p.Ink
						}
						myui.ButtonBase().
							Label("video-aspect-"+strings.ReplaceAll(aspect, ":", "x")).
							Style(
								style.Padding(3, 7),
								style.Radius(4),
								style.Background(bg),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								st.mu.Lock()
								st.LibraryAspect = aspect
								st.mu.Unlock()
								st.bump(s)
							}).
							Children(func() {
								design.Text(aspect, design.RoleCaption, p, style.TextColor(txtCol), style.SingleLine(true))
							})
					}
				})

			sortLabel := "Recent"
			if activeSort == "name" {
				sortLabel = "Name"
			}
			design.ActionButton(sortLabel, design.ButtonGhost, p).
				Label("video-gallery-sort").
				Style(style.Height(26), style.PaddingX(8)).
				OnClick(func() {
					st.mu.Lock()
					if st.LibrarySort == "name" {
						st.LibrarySort = "recent"
					} else {
						st.LibrarySort = "name"
					}
					st.mu.Unlock()
					st.bump(s)
				})
		})

		// Quiet search field matching video-light.png (w-48 = 192px)
		myui.Row().
			Style(
				style.Width(196),
				style.Height(28),
				style.PaddingX(8),
				style.Gap(6),
				style.Align(style.Center),
				style.Radius(6),
				style.Background(style.Transparent),
				style.Hover(style.Background(p.Hover)),
			).
			Children(func() {
				design.Icon("search", 13.5, p.Faint)
				inp := myui.TextInputBase(st.GallerySearch)
				inp.Placeholder(locales.VideoSearchProjects())
				inp.Label("video-gallery-search").Style(
					style.Grow(1),
					style.MinWidth(0),
					style.Height(24),
					style.Font(design.DefaultTypography.Sans),
					style.FontWeight(design.FontWeightRegular),
					style.TextColor(p.Ink),
					style.Background(style.Transparent),
				)
			})

		design.IconButton("refresh", locales.VideoRefreshCatalog(), false, p).
			Label("video-gallery-refresh").
			OnClick(func() {
				st.mu.Lock()
				dirs := append([]string(nil), st.LibraryDirs...)
				st.mu.Unlock()
				n := st.LoadLibraryDirs(dirs...)
				st.mu.Lock()
				st.StatusMessage = fmt.Sprintf("%s (%d)", locales.VideoRefreshedMotionCatalog(), n)
				st.mu.Unlock()
				st.bump(s)
			})

		myui.Dynamic(func() {
			_ = st.rev.Get()
			if s != nil && s.Rev != nil {
				_ = s.Rev.Get()
			}
			st.mu.Lock()
			openFolderOpen := st.OpenFolderOpen
			newDialogOpen := st.NewDialogOpen
			st.mu.Unlock()

			design.IconButton("folder", locales.VideoOpenFolder(), openFolderOpen, p).
				Label("video-gallery-open-folder").
				OnClick(func() {
					if s.Host != nil && s.Host.MainWindow() != nil {
						if picked, err := platform.PickFolder(locales.VideoSelectMotionProjectFolder()); err == nil && picked != "" {
							st.openFolderProject(s, picked)
							return
						}
					}
					st.mu.Lock()
					st.OpenFolderOpen = !st.OpenFolderOpen
					st.NewDialogOpen = false
					st.mu.Unlock()
					st.bump(s)
				})

			design.IconButton("add", locales.VideoNewMotionProject(), newDialogOpen, p).
				Label("video-gallery-new-project").
				OnClick(func() {
					st.mu.Lock()
					st.NewDialogOpen = !st.NewDialogOpen
					st.OpenFolderOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
		})
	})
}

func renderVideoNewProjectBar(p design.Palette, s *shell.Shell, st *Page) {
	myui.Row().
		Label("video-new-project-bar").
		Style(
			style.NoShrink(true),
			style.Padding(10, 24, 10, 24),
			style.Gap(8),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			design.Icon("video", 14, p.Accent)
			design.Text(locales.VideoNewMotionProject(), design.RoleBody, p, style.SingleLine(true))
			design.TextField(st.NewProjectInput, locales.VideoProjectNameEG(), p).
				Label("video-new-project-input").
				Style(style.Width(280))
			design.ActionButton(locales.VideoCreateOpen(), design.ButtonPrimary, p).
				Label("video-create-confirm").
				OnClick(func() {
					name := strings.TrimSpace(st.NewProjectInput.Get())
					if name == "" {
						name = fmt.Sprintf("P%03d-custom-reel", len(st.Catalog)+12)
					}
					st.createAndOpenProject(s, name)
				})
			design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).
				OnClick(func() {
					st.mu.Lock()
					st.NewDialogOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
		})
}

func renderVideoOpenFolderBar(p design.Palette, s *shell.Shell, st *Page) {
	myui.Row().
		Label("video-open-folder-bar").
		Style(
			style.NoShrink(true),
			style.Padding(10, 24, 10, 24),
			style.Gap(8),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			design.Icon("folder", 14, p.Muted)
			design.Text(locales.VideoOpenLocalMotionFolder(), design.RoleBody, p, style.SingleLine(true))
			design.TextField(st.OpenFolderInput, locales.VideoPathToMotionProject(), p).
				Label("video-open-folder-input").
				Style(style.Width(300))
			design.ActionButton(locales.VideoScanOpen(), design.ButtonPrimary, p).
				Label("video-open-folder-confirm").
				OnClick(func() {
					dir := strings.TrimSpace(st.OpenFolderInput.Get())
					if dir == "" {
						return
					}
					st.openFolderProject(s, dir)
				})
			design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).
				OnClick(func() {
					st.mu.Lock()
					st.OpenFolderOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
		})
}

func renderMotionGalleryGrid(
	p design.Palette,
	s *shell.Shell,
	st *Page,
) {
	filterCatalog := func() ([]*motionCatalogEntry, int) {
		_ = st.rev.Get()
		if s != nil && s.Rev != nil {
			_ = s.Rev.Get()
		}
		query := strings.TrimSpace(strings.ToLower(st.GallerySearch.Get()))
		st.mu.Lock()
		catalog := make([]*motionCatalogEntry, len(st.Catalog))
		copy(catalog, st.Catalog)
		visibleLimit := st.VisibleLimit
		aspectFilter := st.LibraryAspect
		sortMode := st.LibrarySort
		st.mu.Unlock()

		filtered := make([]*motionCatalogEntry, 0, len(catalog))
		for _, item := range catalog {
			if aspectFilter != "" && aspectFilter != "All" {
				asp := item.Aspect
				if asp == "" {
					asp = AspectLabel(item.Width, item.Height)
				}
				if asp != aspectFilter {
					continue
				}
			}
			if query != "" {
				hay := strings.ToLower(item.Name + " " + item.Blurb + " " + item.ID)
				if !strings.Contains(hay, query) {
					continue
				}
			}
			filtered = append(filtered, item)
		}
		slices.SortFunc(filtered, func(a, b *motionCatalogEntry) int {
			if sortMode == "recent" && a.ModifiedUnix != b.ModifiedUnix {
				if a.ModifiedUnix > b.ModifiedUnix {
					return -1
				}
				return 1
			}
			return strings.Compare(a.Name, b.Name)
		})
		return filtered, visibleLimit
	}

	myui.Show(func() bool {
		filtered, _ := filterCatalog()
		return len(filtered) > 0
	}, func() {
		design.ScrollContainer(p, func() {
			myui.Dynamic(func() {
				filtered, visibleLimit := filterCatalog()
				if visibleLimit <= 0 {
					visibleLimit = 12
				}
				visible := filtered
				remaining := 0
				if len(filtered) > visibleLimit {
					visible = filtered[:visibleLimit]
					remaining = len(filtered) - visibleLimit
				}

				myui.Column().
					Label("video-gallery-grid").
					Style(
						style.Width(style.Percent(100)),
						style.Padding(24),
						style.Gap(16),
					).
					Children(func() {
						const cols = 4
						for rowStart := 0; rowStart < len(visible); rowStart += cols {
							rowEnd := min(rowStart+cols, len(visible))
							myui.Row().
								Style(style.Width(style.Percent(100)), style.Gap(16), style.Align(style.Start)).
								Children(func() {
									for i := rowStart; i < rowEnd; i++ {
										renderMotionProjectCard(p, s, st, visible[i])
									}
								})
						}

						if remaining > 0 {
							myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.Center), style.PaddingTop(4)).Children(func() {
								design.ActionButton(
									fmt.Sprintf("%s (%d)", locales.VideoLoadMoreProjects(), remaining),
									design.ButtonSecondary,
									p,
								).Label("video-gallery-load-more").OnClick(func() {
									st.mu.Lock()
									st.VisibleLimit += 12
									st.mu.Unlock()
									st.bump(s)
								})
							})
						}
					})
			})
		}).Style(style.Grow(1), style.MinHeight(0))
	}, func() {
		myui.Column().
			Label("video-empty-state").
			Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(32)).
			Children(func() {
				myui.Box().Style(style.Width(420)).Children(func() {
					design.EmptyCard(
						locales.VideoNoMatchingMotionProjects(),
						locales.VideoClearYourSearchFilter(),
						locales.VideoNewProject(),
						"",
						func() {
							st.mu.Lock()
							st.NewDialogOpen = true
							st.mu.Unlock()
							st.bump(s)
						},
						p,
					)
				})
			})
	})
}

func renderMotionProjectCard(p design.Palette, s *shell.Shell, st *Page, entry *motionCatalogEntry) {
	item := entry
	var (
		posterW   float32 = 288
		hovering  bool
		hoverFrac float64
		hoverTime = item.PosterTime
		posterEl  myui.Element
	)

	st.mu.Lock()
	lastOpenedID := st.LastOpenedID
	st.mu.Unlock()
	borderCol := p.Line
	if lastOpenedID != "" && item.ID == lastOpenedID {
		borderCol = p.Accent.Alpha(0.65)
	}
	cardAttrs := []style.Attr{
		style.Width(288),
		style.NoShrink(true),
		style.Radius(12),
		style.Background(p.Elevated),
		style.BorderWidth(1),
		style.BorderColor(borderCol),
		style.Overflow(style.Clip),
		style.Cursor(style.CursorPointer),
		style.Hover(style.BorderColor(p.LineStrong)),
	}
	if !p.Dark {
		cardAttrs = append(cardAttrs, style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 3, Color: p.Raise}))
	}

	myui.Column().
		Label("video-card-" + item.Name).
		Style(cardAttrs...).
		OnPointer(func(ev myui.PointerEvent) {
			if ev.Kind == myui.PointerMove && ev.Y <= 162 {
				w := max(float32(1), posterW)
				frac := math.Max(0, math.Min(1, float64(ev.X)/float64(w)))
				if hovering && math.Abs(frac-hoverFrac) < 0.004 {
					return
				}
				hovering = true
				hoverFrac = frac
				hoverTime = frac * math.Max(0.1, item.DurationSecs)
				if posterEl.Valid() {
					posterEl.Repaint()
				}
			}
		}).
		OnHover(func(h bool) {
			if !h && hovering {
				hovering = false
				hoverTime = item.PosterTime
				if posterEl.Valid() {
					posterEl.Repaint()
				}
			}
		}).
		OnClick(func() {
			if hovering {
				st.openProjectAt(s, item, hoverTime)
				return
			}
			st.openProject(s, item)
		}).
		Children(func() {
			myui.Box().
				Ref(&posterEl).
				Label("video-poster-"+item.Name).
				Style(
					style.Width(style.Percent(100)),
					style.Height(162),
					style.Background(p.Side),
					style.Overflow(style.Clip),
				).
				Draw(func(painter *myui.Painter, r myui.Rect) {
					posterW = r.W
					tDraw := item.PosterTime
					if hovering {
						tDraw = hoverTime
					}
					if item.Motion != nil {
						if !hovering && s != nil && s.Host != nil && s.Host.MainWindow() != nil {
							painter.Fill(r, style.RGB(14, 16, 21), 0)
							if bm := st.PosterBitmapOrQueue(s, item, posterEl); bm != nil {
								painter.Image(bm, r, myui.Contain)
							}
						} else {
							item.Motion.Paint(painter, r, tDraw)
						}
					}
					if hovering {
						barY := r.Y + r.H - 3
						painter.Fill(myui.Rect{X: r.X, Y: barY, W: r.W, H: 3}, p.Ink.Alpha(0.28), 0)
						painter.Fill(myui.Rect{X: r.X, Y: barY, W: r.W * float32(hoverFrac), H: 3}, p.Accent, 0)
						paintViewportTag(painter, formatMotionDuration(hoverTime)+" / "+formatMotionDuration(item.DurationSecs), r.X+8, r.Y+r.H-24, p.Ink.Alpha(0.78), p.OnAccent)
					}
				}).
				Children(func() {
					effFPS := EffectiveProjectFPS(item)
					if isNative4K(item.RenderWidth, item.RenderHeight) && effFPS >= 20 {
						myui.Box().
							Style(
								style.Position(style.Absolute),
								style.Left(8),
								style.Top(8),
								style.PaddingX(6),
								style.PaddingY(2),
								style.Radius(5),
								style.Background(p.Accent.Alpha(0.88)),
							).
							Children(func() {
								badgeText := fmt.Sprintf("4K · %dfps", effFPS)
								if item.Motion != nil {
									badgeText = fmt.Sprintf("TSX · 4K · %dfps", effFPS)
								}
								design.Text(badgeText, design.RoleCode, p, style.TextColor(p.OnAccent), style.SingleLine(true))
							})
					}
					myui.Box().
						Style(
							style.Position(style.Absolute),
							style.Right(8),
							style.Bottom(8),
							style.PaddingX(6),
							style.PaddingY(2),
							style.Radius(5),
							style.Background(p.Ink.Alpha(0.76)),
						).
						Children(func() {
							design.Text(formatMotionDuration(item.DurationSecs), design.RoleCode, p, style.TextColor(p.OnAccent), style.SingleLine(true))
						})
				})

			myui.Column().
				Style(
					style.Width(style.Percent(100)),
					style.Padding(12),
					style.Gap(4),
					style.Background(p.Elevated),
				).
				Children(func() {
					design.Text(item.Name, design.RoleHeading, p, style.SingleLine(true))
					myui.Box().Style(style.Height(34), style.Overflow(style.Clip)).Children(func() {
						design.Text(item.Blurb, design.RoleMuted, p)
					})
					asp := item.Aspect
					if asp == "" {
						asp = AspectLabel(item.Width, item.Height)
					}
					design.Text(fmt.Sprintf("%s · 1080p (%d×%d) · %dfps", asp, item.Width, item.Height, EffectiveProjectFPS(item)), design.RoleCaption, p, style.TextColor(p.Faint), style.PaddingTop(2), style.SingleLine(true))
				})
		})
}
