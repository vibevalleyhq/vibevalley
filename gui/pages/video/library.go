package video

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/kit/dolly"

	"vibevalley.dev/vibevalley/locales"
)

// Render mounts the Video Gallery or Dolly Studio route inside the desktop Shell.
func (st *Page) Render(s *shell.Shell) {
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
					renderDollyGalleryGrid(p, s, st)
				} else {
					st.mu.Lock()
					activeProj := st.activeProjectLocked()
					st.mu.Unlock()
					if activeProj != nil {
						renderDollyStudioView(p, s, st, activeProj, winCtx)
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
		myui.Text(locales.VideoDollyProjects()).Style(
			style.Font(design.DefaultTypography.Sans),
			style.FontSize(14),
			style.FontWeight(500),
			style.TextColor(p.Ink),
			style.SingleLine(true),
		)
		myui.Dynamic(func() {
			_ = st.rev.Get()
			if s != nil && s.Rev != nil {
				_ = s.Rev.Get()
			}
			st.mu.Lock()
			totalCount := max(st.CatalogTotalCount, len(st.Catalog))
			st.mu.Unlock()
			if totalCount > 0 {
				design.CountBadge(totalCount, p)
			}
		})
	}, func() {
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
					style.FontSize(12.5),
					style.FontWeight(400),
					style.TextColor(p.Ink),
					style.Background(style.Transparent),
				)
			})

		design.IconButton("refresh", locales.VideoRefreshCatalog(), false, p).
			Label("video-gallery-refresh").
			OnClick(func() {
				st.mu.Lock()
				st.StatusMessage = fmt.Sprintf("%s (%d)", locales.VideoRefreshedDollyCatalog(), len(st.Catalog))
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
						if picked, err := platform.PickFolder(locales.VideoSelectDollyProjectFolder()); err == nil && picked != "" {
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

			design.IconButton("add", locales.VideoNewDollyProject(), newDialogOpen, p).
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
			myui.Text(locales.VideoNewDollyProject()).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(12.5),
				style.FontWeight(500),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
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
			myui.Text(locales.VideoOpenLocalDollyFolder()).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(12.5),
				style.FontWeight(500),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
			design.TextField(st.OpenFolderInput, locales.VideoPathToDollyProject(), p).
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

func renderDollyGalleryGrid(
	p design.Palette,
	s *shell.Shell,
	st *Page,
) {
	filterCatalog := func() ([]*dollyCatalogEntry, int) {
		_ = st.rev.Get()
		if s != nil && s.Rev != nil {
			_ = s.Rev.Get()
		}
		query := strings.TrimSpace(strings.ToLower(st.GallerySearch.Get()))
		st.mu.Lock()
		catalog := make([]*dollyCatalogEntry, len(st.Catalog))
		copy(catalog, st.Catalog)
		visibleLimit := st.VisibleLimit
		st.mu.Unlock()

		filtered := make([]*dollyCatalogEntry, 0, len(catalog))
		for _, item := range catalog {
			if query != "" {
				hay := strings.ToLower(item.Name + " " + item.Blurb + " " + item.ID)
				if !strings.Contains(hay, query) {
					continue
				}
			}
			filtered = append(filtered, item)
		}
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
										renderDollyProjectCard(p, s, st, visible[i])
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
						locales.VideoNoMatchingDollyProjects(),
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

func renderDollyProjectCard(p design.Palette, s *shell.Shell, st *Page, entry *dollyCatalogEntry) {
	item := entry
	cardAttrs := []style.Attr{
		style.Width(288),
		style.NoShrink(true),
		style.Radius(12),
		style.Background(p.Elevated),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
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
		OnClick(func() {
			st.openProject(s, item)
		}).
		Children(func() {
			myui.Box().
				Label("video-poster-"+item.Name).
				Style(
					style.Width(style.Percent(100)),
					style.Height(160),
					style.Background(p.Side),
					style.Overflow(style.Clip),
				).
				Draw(func(painter *myui.Painter, r myui.Rect) {
					dolly.PaintFrame(painter, r, item.Spec, item.PosterTime, p.Dark)
				}).
				Children(func() {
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
							myui.Text(formatDollyDuration(item.DurationSecs)).Style(
								style.Font(design.DefaultTypography.Mono),
								style.FontSize(11),
								style.FontWeight(500),
								style.TextColor(p.OnAccent),
								style.SingleLine(true),
							)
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
					myui.Text(item.Name).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(13.5),
						style.FontWeight(500),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
					myui.Box().Style(style.Height(34), style.Overflow(style.Clip)).Children(func() {
						myui.Text(item.Blurb).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(400),
							style.TextColor(p.Muted),
						)
					})
					myui.Textf("%d×%d · %dfps", item.Width, item.Height, item.FPS).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(400),
						style.TextColor(p.Faint),
						style.PaddingTop(2),
						style.SingleLine(true),
					)
				})
		})
}
