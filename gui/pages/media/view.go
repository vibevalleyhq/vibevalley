package media

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// Render mounts the Media Library route view inside the desktop Shell.
func (pg *Page) Render(s *state.App) {
	p := s.Env.Palette
	myui.Watch(func() bool { return !s.Disconnected() }, func(online, _ bool) {
		if online {
			pg.loadLibrary(s)
		}
	})
	if s != nil && s.Store != nil && s.Store.Stamps != nil {
		mediaStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Media })
		myui.Watch(mediaStamp.Get, func(cur, prev int64) {
			if cur > 0 && cur != prev && !s.Disconnected() {
				pg.loadLibrary(s)
			}
		})
	}
	myui.Column().
		Label("media-library-view").
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Dynamic(func() {
				s.TrackSlices(protocol.SliceMaskOps)
				_ = pg.rev.Get()
				pg.renderHeaderAndBanners(p, s)
			})
			myui.Row().Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100))).Children(func() {
				myui.Column().
					Label("media-items-pane").
					Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Height(style.Percent(100)), style.Padding(16), style.Background(p.Page)).
					Children(func() {
						s.PersistentScroll(p, "media:main", func() {
							pg.renderScrollBody(p, s)
						})
					})
				myui.Dynamic(func() {
					s.TrackSlices(protocol.SliceMaskOps)
					_ = pg.rev.Get()
					_, _, selectedRow := pg.snapshotRows(s)
					if selectedRow != nil && !pg.studioVisible() {
						pg.renderInspector(p, s, selectedRow)
					}
				})
			})
		})
}

type mediaBodySnap struct {
	mode         ViewMode
	filtered     []jobViewRow
	selectedID   string
	unavailable  bool
	studio       bool
	disconnected bool
	hasFilter    bool
}

type mediaRowEntry struct {
	row      jobViewRow
	selected bool
}

func (pg *Page) renderScrollBody(p design.Palette, s *state.App) {
	snapMemo := myui.NewMemoFunc(func() mediaBodySnap {
		s.TrackSlices(protocol.SliceMaskOps)
		_ = pg.rev.Get()
		mode, filtered, selectedRow := pg.snapshotRows(s)
		selID := ""
		if selectedRow != nil {
			selID = selectedRow.ID
		}
		return mediaBodySnap{
			mode:         mode,
			filtered:     filtered,
			selectedID:   selID,
			unavailable:  pg.libraryFailed,
			studio:       pg.StudioOpen,
			disconnected: s.Disconnected(),
			hasFilter:    pg.Filter != FilterAll || strings.TrimSpace(pg.Search.Peek()) != "",
		}
	}, nil)

	rowsMemo := myui.NewMemoFunc(func() []mediaRowEntry {
		snap := snapMemo.Get()
		out := make([]mediaRowEntry, 0, len(snap.filtered))
		for _, r := range snap.filtered {
			out = append(out, mediaRowEntry{
				row:      r,
				selected: r.ID == snap.selectedID,
			})
		}
		return out
	}, nil)

	myui.Column().Style(style.Width(style.Percent(100))).Children(func() {
		myui.Show(func() bool {
			snap := snapMemo.Get()
			return snap.unavailable && !snap.disconnected
		}, func() {
			design.NoticeStrip("warn", locales.MediaLibraryUnavailable(), locales.ChatRetry(), design.TagToneWait, func() { pg.loadLibrary(s) }, p)
		})

		myui.Show(func() bool {
			snap := snapMemo.Get()
			return snap.studio && !snap.disconnected
		}, func() {
			pg.renderCreateStudio(p, s)
		})

		myui.Show(func() bool {
			snap := snapMemo.Get()
			return len(snap.filtered) == 0 && !(snap.studio && !snap.disconnected)
		}, func() {
			myui.Dynamic(func() {
				snap := snapMemo.Get()
				if snap.disconnected {
					design.Text(locales.ContentMediaOffline(), design.RoleMuted, p)
					return
				}
				myui.Column().
					Label("media-empty-state").
					Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(8), style.PaddingY(40)).
					Children(func() {
						design.Icon("media", 26, p.Faint)
						if snap.hasFilter {
							design.Text(locales.MediaNoMediaJobsMatch(), design.RoleBody, p, style.TextColor(p.Muted))
							design.ActionButton(locales.ContentClear(), design.ButtonSecondary, p).OnClick(func() { pg.Filter = FilterAll; pg.Search.Set(""); pg.bump(s) })
						} else {
							design.Text(locales.ContentMediaEmpty(), design.RoleBody, p, style.TextColor(p.Muted))
							myui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
								design.ActionButton(locales.MediaGenerateImage(), design.ButtonPrimary, p).Label("media-empty-image").OnClick(func() { pg.openStudio(s, "image") })
								design.ActionButton(locales.MediaImportExisting(), design.ButtonSecondary, p).Label("media-empty-import").OnClick(func() { pg.openStudio(s, "import") })
							})
						}
					})
			})
		})

		myui.Show(func() bool {
			snap := snapMemo.Get()
			return len(snap.filtered) > 0 && snap.disconnected
		}, func() {
			design.NoticeStrip("warn", locales.ContentMediaOffline(), "", design.TagToneWait, nil, p)
		})

		myui.Show(func() bool { return len(snapMemo.Get().filtered) > 0 }, func() {
			myui.DynamicOn(func() ViewMode { return snapMemo.Get().mode }, func(mode ViewMode) {
				if mode == ViewGrid {
					pg.renderGridStore(p, s, rowsMemo)
				} else {
					pg.renderListStore(p, s, rowsMemo)
				}
			})
		})
	})
}

type segOption struct {
	ID    string
	Label string
	Text  string
}

func renderSegmented(p design.Palette, activeID string, opts []segOption, onPick func(string)) {
	segOpts := make([]design.SegmentedOption, len(opts))
	for i, o := range opts {
		segOpts[i] = design.SegmentedOption{
			ID:        o.ID,
			Label:     o.Text,
			TestLabel: o.Label,
		}
	}
	sel := myui.NewSignal(max(0, slices.IndexFunc(segOpts, func(o design.SegmentedOption) bool { return o.ID == activeID })))
	design.Segmented(sel, segOpts, false, p).OnChange(func() {
		if onPick != nil {
			onPick(segOpts[sel.Peek()].ID)
		}
	})
}

func (pg *Page) renderHeaderAndBanners(p design.Palette, s *state.App) {
	ops := pg.currentOps(s)
	summary := ops.MediaSummary
	if s.Disconnected() {
		design.Text(locales.MediaMediaLibrary(), design.RoleHeading, p, style.Padding(14))
		return
	}
	hasJobs := ops.Media != nil && len(*ops.Media) > 0
	mode := pg.Mode
	filter := pg.Filter
	studioOpen := pg.StudioOpen
	hasJobs = hasJobs || len(pg.library) > 0
	lastStatus, failed, removed := pg.LastStatus, pg.failed, pg.removed

	myui.Row().
		Label("media-filter-bar").
		DragWindow().
		Style(
			style.MinHeight(44), style.Wrap(true), style.PaddingY(6),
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
			myui.Row().Style(style.Gap(8), style.Wrap(true), style.MinWidth(0), style.Align(style.Center)).Children(func() {
				design.Icon("media", 14, p.Accent)
				design.Text(locales.MediaMediaLibrary(), design.RoleHeading, p, style.SingleLine(true))
				if !hasJobs {
					return
				}
				renderSegmented(p, string(filter), []segOption{
					{ID: string(FilterAll), Label: "media-filter-all", Text: locales.CommonAll()},
					{ID: string(FilterImage), Label: "media-filter-image", Text: locales.MediaImage()},
					{ID: string(FilterAudio), Label: "media-filter-audio", Text: locales.MediaAudio()},
					{ID: string(FilterSpeech), Label: "media-filter-speech", Text: locales.MediaSpeechTasks()},
					{ID: string(FilterUnderstanding), Label: "media-filter-understanding", Text: locales.MediaAnalysisTasks()},
				}, func(id string) {
					pg.Filter = FilterKind(id)
					pg.bump(s)
				})
				myui.Box().Style(style.Width(190), style.NoShrink(true)).Children(func() {
					design.SearchFieldWithHint(pg.Search, locales.MediaSearchMediaJobs(), "", p)
				})
			})

			myui.Row().Style(style.Gap(8), style.Wrap(true), style.MaxWidth(style.Fill), style.Align(style.Center)).Children(func() {
				if hasJobs && !studioOpen {
					design.ActionButtonWithIcon("upload", locales.MediaImportExisting(), design.ButtonSecondary, p).Label("media-import").OnClick(func() { pg.openStudio(s, "import") })
				}
				createIcon, createLabel := "add", locales.MediaCreateMedia()
				if studioOpen {
					createIcon, createLabel = "close", locales.CommonClose()
				}
				design.ActionButtonWithIcon(createIcon, createLabel, design.ButtonPrimary, p).OnClick(func() {
					pg.StudioOpen = !studioOpen
					pg.bump(s)
				})
				if !hasJobs {
					return
				}
				if summary.ActiveCount > 0 {
					design.Tag(fmt.Sprintf("%d %s", summary.ActiveCount, locales.MediaActive()), design.TagToneWait, p)
				}
				renderSegmented(p, string(mode), []segOption{
					{ID: string(ViewGrid), Label: "media-mode-grid", Text: locales.MediaGrid()},
					{ID: string(ViewList), Label: "media-mode-list", Text: locales.CommonList()},
				}, func(id string) {
					pg.Mode = ViewMode(id)
					pg.bump(s)
				})
			})
		})

	if removed != nil {
		design.NoticeStrip("info", removed.Name+" · "+locales.MediaDeletedFromLibrary(), locales.NotesUndo(), design.TagToneInfo, func() { pg.restoreItem(s, *removed) }, p)
	}
	if lastStatus != "" {
		tone := design.TagToneInfo
		if failed {
			tone = design.TagToneBad
		}
		design.NoticeStrip("info", lastStatus, locales.CommonDismiss(), tone, func() {
			pg.LastStatus = ""
			pg.bump(s)
		}, p)
	}
}

func (pg *Page) renderGridStore(p design.Palette, s *state.App, rowsMemo *myui.Memo[[]mediaRowEntry]) {
	myui.Row().Label("media-grid").Style(style.Gap(12), style.Wrap(true)).Children(func() {
		myui.ForStore(rowsMemo, func(e mediaRowEntry) string { return e.row.ID }, func(row *myui.Store[mediaRowEntry]) {
			myui.Dynamic(func() {
				entry := row.Get()
				cur := entry.row
				isSel := entry.selected
				border := p.Line
				if isSel {
					border = p.Accent
				}
				badgeText, badgeTone := statusBadge(cur.Phase)
				previewBg := cardAccent(p, cur.Category)

				myui.Column().
					Label("media-card-"+cur.ID).
					Style(
						style.Width(232),
						style.Background(p.Card),
						style.BorderWidth(1),
						style.BorderColor(border),
						style.Radius(design.DefaultRadii.LG),
						style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 3, Color: p.Float}),
						style.Overflow(style.Clip),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						pg.SelectedJobID = cur.ID
						pg.bump(s)
					}).
					Children(func() {
						myui.Row().
							Style(
								style.Height(148),
								style.PaddingX(12),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
								style.Background(previewBg),
							).
							Children(func() {
								if pg.preview(s, cur, p, 206, 144) {
									return
								}
								design.Icon(cur.KindIcon, 22, p.Muted)
								design.Tag(statusDisplay(badgeText), badgeTone, p)
							})

						myui.Column().Style(style.Padding(12), style.Gap(6)).Children(func() {
							prompt := cur.Prompt
							if prompt == "" {
								prompt = cur.ID
							}
							design.Text(prompt, design.RoleBody, p, style.Width(style.Percent(100)), style.MinWidth(0), style.MaxLines(2))
							myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
								design.Text(cur.metadata(), design.RoleMuted, p, style.TextColor(p.Muted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
								if isSel {
									design.Icon("check", 14, p.Accent)
								}
								design.Tag(cur.KindLabel, design.TagToneNeutral, p)
							})
						})
					})
			})
		})
	})
}

func (pg *Page) renderListStore(p design.Palette, s *state.App, rowsMemo *myui.Memo[[]mediaRowEntry]) {
	myui.Column().Label("media-list").Style(style.Grow(1), style.Gap(8)).Children(func() {
		myui.ForStore(rowsMemo, func(e mediaRowEntry) string { return e.row.ID }, func(row *myui.Store[mediaRowEntry]) {
			myui.Dynamic(func() {
				entry := row.Get()
				cur := entry.row
				isSel := entry.selected
				bg := p.Card
				border := p.Line
				if isSel {
					bg = p.Selected
					border = p.Accent
				}
				badgeText, badgeTone := statusBadge(cur.Phase)

				myui.Row().
					Label("media-row-"+cur.ID).
					Style(
						style.PaddingX(12),
						style.PaddingY(10),
						style.Gap(10),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.Background(bg),
						style.BorderWidth(1),
						style.BorderColor(border),
						style.Radius(design.DefaultRadii.MD),
						style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 3, Color: p.Float}),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						pg.SelectedJobID = cur.ID
						pg.bump(s)
					}).
					Children(func() {
						myui.Row().Style(style.Gap(8), style.MinWidth(0), style.Grow(1), style.Align(style.Center)).Children(func() {
							if !pg.preview(s, cur, p, 48, 42) {
								design.Icon(cur.KindIcon, 14, p.Muted)
							}
							if isSel {
								design.Icon("check", 14, p.Accent)
							}
							design.Tag(cur.KindLabel, design.TagToneNeutral, p)
							design.Text(cur.Prompt, design.RoleBody, p, style.SingleLine(true), style.MinWidth(0), style.Grow(1))
						})
						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							design.Text(cur.metadata(), design.RoleMuted, p)
							if cur.CreatedAt > 0 {
								design.Text(time.UnixMilli(cur.CreatedAt).Format("2006-01-02"), design.RoleMuted, p)
							}
							if !cur.isLibraryFile() {
								design.Tag(statusDisplay(badgeText), badgeTone, p)
							}
						})
					})
			})
		})
	})
}

func (pg *Page) renderInspector(p design.Palette, s *state.App, selected *jobViewRow) {
	myui.Column().
		Label("media-inspector").
		TrackScroll(s.ScrollState("media:inspector")).
		Style(
			style.Width(284),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Padding(16),
			style.Gap(12),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(p.Line),
			style.Overflow(style.Scroll),
		).
		Children(func() {
			design.Text(locales.MediaInspector(), design.RoleHeading, p)
			design.Divider(p)

			if selected == nil {
				design.Text(locales.MediaSelectAMediaJob(), design.RoleMuted, p, style.TextColor(p.Faint))
				return
			}

			pg.preview(s, *selected, p, 248, 224)
			if selected.Attachment != nil {
				design.Text(selected.Attachment.Name, design.RoleBody, p, style.MaxLines(3))
				design.Text(selected.metadata(), design.RoleMuted, p)
			}
			if selected.isLibraryFile() {
				if selected.CreatedAt > 0 {
					design.Text(time.UnixMilli(selected.CreatedAt).Format("2006-01-02 15:04"), design.RoleMuted, p)
				}
				if !s.Disconnected() {
					pg.renderJobActions(s, p, *selected)
				}
				return
			}
			badgeText, badgeTone := statusBadge(selected.Phase)
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				design.Tag(statusDisplay(badgeText), badgeTone, p)
				design.Tag(selected.KindLabel, design.TagToneNeutral, p)
			})

			myui.Column().
				Style(
					style.Padding(12),
					style.Gap(10),
					style.Radius(design.DefaultRadii.MD),
					style.Background(p.Card),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).
				Children(func() {

					inspectorField(p, locales.MediaPrompt(), selected.Prompt)
					inspectorField(p, locales.CommonModel(), selected.Model)
					inspectorField(p, locales.MediaConnection(), selected.Connection)
					inspectorField(p, locales.MediaSource(), selected.Source)
					inspectorField(p, locales.MediaOutput(), selected.DetailSummary)
					if selected.PhaseText != "" {
						inspectorField(p, locales.MediaPhaseDetail(), selected.PhaseText)
					}
				})

			if s.Disconnected() {
				return
			}
			pg.renderJobActions(s, p, *selected)
			inspectorField(p, locales.MediaJobId(), selected.ID)
		})
}

func inspectorField(p design.Palette, label, value string) {
	if value == "" {
		value = "—"
	}
	myui.Column().Style(style.Gap(2)).Children(func() {
		design.Text(label, design.RoleCaption, p)
		design.Text(value, design.RoleMuted, p, style.TextColor(p.Ink))
	})
}
