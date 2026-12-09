package views

import (
	"fmt"
	"strings"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/pixel"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

// renderNotesView renders the 3-column Papertrails /notes workbench matching docs/images/native-notes.png.
func renderNotesView(w *Workbench, s *shell.Shell) {
	p := s.Env.Palette
	st := notesStateFor(w)
	st.ensureSignalsInitialized()

	st.scheduleNotesBootstrap(s)

	myui.Row().
		Label("notes-workbench").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			// Column 1: Left 240px warm Papertrails sidebar (tracks chromeRev + shell.Rev; never remounts active block editor!)
			myui.Dynamic(func() {
				if st.chromeRev != nil {
					_ = st.chromeRev.Get()
				}
				if s != nil && s.Rev != nil {
					_ = s.Rev.Get()
				}
				st.scheduleNotesBootstrap(s)
				snap := st.snapshotNotesChrome()
				renderNotesSidebar(p, s, st, snap.entries, snap.activeEntry.ID, snap.activeTab, snap.favOnly, snap.searchOpen, snap.newMenuOpen, snap.collapsed)
			})

			// Columns 2 + 3: Top 44px document bar + content canvas & optional drawers/popovers
			myui.Column().
				Label("notes-main-pane").
				Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
				Children(func() {
					// Top bar + popovers subscribe to chromeRev only.
					myui.Dynamic(func() {
						if st.chromeRev != nil {
							_ = st.chromeRev.Get()
						}
						if s != nil && s.Rev != nil {
							_ = s.Rev.Get()
						}
						snap := st.snapshotNotesChrome()
						switch snap.activeTab {
						case notesTabLibrary:
							renderNotesLibraryTopBar(p, s, st)
						case notesTabMedia:
							renderNotesMediaTopBar(p, s, st, snap.activeEntry, snap.activeVersion)
						default:
							renderNotesTopBar(p, s, st, snap.activeEntry, snap.activeTab, snap.activeVersion, len(snap.pendingSugs))
						}
						if snap.moreMenuOpen {
							renderNotesMorePopover(p, s, st, snap.activeEntry)
						}
						st.mu.Lock()
						backlinksOpen := st.uxLocked().BacklinksOpen
						st.mu.Unlock()
						if backlinksOpen {
							renderNotesBacklinksPopover(p, s, st, snap.activeEntry)
						}
						if snap.coverPickerOpen {
							renderNotesCoverPicker(p, s, st, snap.activeEntry)
						}
						if snap.slashMenuOpen {
							renderNotesSlashMenu(p, s, st, snap.activeEntry)
						}
						if snap.unfurlOpen {
							renderNotesUnfurlBar(p, s, st, snap.activeEntry)
						}
						if snap.assetPanelOpen {
							renderNotesAssetDrawer(p, s, st, snap.activeEntry)
						}
					})

					// Main body + optional right drawer (Revisions History / Directory Files)
					myui.Row().Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100))).Children(func() {
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Height(style.Percent(100))).Children(func() {
							renderNotesTabBody(p, s, st)
						})

						myui.Dynamic(func() {
							if st.chromeRev != nil {
								_ = st.chromeRev.Get()
							}
							snap := st.snapshotNotesChrome()
							if snap.historyOpen {
								renderNotesHistoryDrawer(p, s, st, snap.activeEntry)
							}
							if snap.filesDrawerOpen {
								renderNotesFilesDrawer(p, s, st, snap.activeEntry)
							}
						})
					})
				})
		})
}

func renderNotesSidebar(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
	entries []noteEntry,
	selectedID string,
	activeTab notesTab,
	favOnly bool,
	searchOpen bool,
	newMenuOpen bool,
	collapsed map[string]bool,
) {
	myui.Dynamic(func() {
		q := strings.ToLower(strings.TrimSpace(st.SearchQuery.Get()))

		// Build parent -> children map for hierarchical tree rendering
		childrenByParent := make(map[string][]noteEntry)
		var roots []noteEntry
		for _, e := range entries {
			if favOnly && !e.Favorite && e.ID != selectedID {
				continue
			}
			if q != "" && !strings.Contains(strings.ToLower(e.Title), q) {
				continue
			}
			if e.ParentID == "" {
				roots = append(roots, e)
			} else {
				childrenByParent[e.ParentID] = append(childrenByParent[e.ParentID], e)
			}
		}

		myui.Column().
			Label("notes-pagetree-sidebar").
			Style(
				style.Width(240),
				style.NoShrink(true),
				style.Height(style.Percent(100)),
				style.Background(p.Side),
				style.BorderWidth(0, 1, 0, 0),
				style.BorderColor(p.Line),
			).
			Children(func() {
				// Top header row (44px, windowDrag, TSX ContentSidebar.tsx:123: h-11 px-2.5)
				myui.Row().
					DragWindow().
					Style(
						style.Height(44),
						style.PaddingX(10),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
						style.NoShrink(true),
					).
					Children(func() {
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							components.IconButton("sidebar", locales.NotesToggleSidebar(), false, p)
							myui.Text(locales.NotesNotes()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13),
								style.FontWeight(600),
								style.TextColor(p.Ink),
								style.SingleLine(true),
							)
						})
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							components.IconButton("search", locales.NotesSearchNotes(), searchOpen, p).
								OnClick(func() {
									st.mu.Lock()
									st.SearchOpen = !st.SearchOpen
									st.mu.Unlock()
									st.bump(s)
								})
							components.ActionButtonWithIcon("add", locales.NotesNew(), components.ButtonPrimary, p).Label("notes-new-note").OnClick(func() {
								st.mu.Lock()
								st.NewMenuOpen = !st.NewMenuOpen
								st.mu.Unlock()
								st.bump(s)
							})
						})
					})

				// Real + 新建 menu dropdown (Doc / Base / Whiteboard / Sub-page -> note.create)
				if newMenuOpen {
					myui.Column().
						Label("notes-new-menu").
						Style(
							style.Padding(6),
							style.Gap(2),
							style.Background(p.Page),
							style.BorderWidth(0, 0, 1, 0),
							style.BorderColor(p.Line),
							style.NoShrink(true),
						).
						Children(func() {
							items := []struct {
								label  string
								text   string
								icon   string
								ty     protocol.NoteType
								parent string
							}{
								{"notes-new-doc", locales.NotesNewDoc(), "notes", protocol.NoteTypeDoc, ""},
								{"notes-new-base", locales.NotesNewBase(), "catalog", protocol.NoteTypeBase, ""},
								{"notes-new-canvas", locales.NotesNewWhiteboard(), "idea", protocol.NoteTypeCanvas, ""},
								{"notes-new-subpage", locales.NotesNewSubPage(), "add", protocol.NoteTypeDoc, selectedID},
							}
							for _, it := range items {
								cur := it
								myui.ButtonBase().
									Label(cur.label).
									Style(
										style.Direction(style.Horizontal),
										style.Width(style.Percent(100)),
										style.Height(28),
										style.PaddingX(8),
										style.Gap(7),
										style.Align(style.Center),
										style.Justify(style.Start),
										style.Radius(components.DefaultRadii.MD),
										style.Hover(style.Background(p.Hover)),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										st.createNoteRPC(s, "", cur.ty, cur.parent)
									}).
									Children(func() {
										components.Icon(cur.icon, 13, p.Muted)
										myui.Text(cur.text).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12),
											style.FontWeight(500),
											style.TextColor(p.Ink),
											style.SingleLine(true),
										)
									})
							}
						})
				}

				// "全部最近" row + divider matching ContentSidebar.tsx:201-256 (p-2 gap-2 + my-0.5 divider)
				myui.Column().
					Style(
						style.Padding(8, 8, 4, 8),
						style.Gap(8),
						style.NoShrink(true),
					).
					Children(func() {
						rowBg := style.Transparent
						if favOnly || activeTab == notesTabLibrary {
							rowBg = p.Selected
						}
						myui.ButtonBase().
							Label("notes-filter-favorites").
							Style(
								style.Direction(style.Horizontal),
								style.Width(style.Percent(100)),
								style.Height(32),
								style.PaddingX(8),
								style.Gap(8),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
								style.Radius(components.DefaultRadii.MD),
								style.Background(rowBg),
								style.Hover(style.Background(p.Hover)),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								st.mu.Lock()
								st.FavoritesOnly = !st.FavoritesOnly
								if st.ActiveTab == notesTabLibrary {
									st.ActiveTab = notesTabEditor
								} else {
									st.ActiveTab = notesTabLibrary
								}
								st.mu.Unlock()
								st.bump(s)
							}).
							Children(func() {
								myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
									components.Icon("catalog", 14, p.Muted)
									lbl := locales.NotesAllRecent()
									if favOnly && activeTab != notesTabLibrary {
										lbl = locales.NotesStarred()
									}
									myui.Text(lbl).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(13),
										style.FontWeight(500),
										style.TextColor(p.Muted),
										style.SingleLine(true),
									)
								})
							})
						myui.Box().Style(style.Width(style.Percent(100)), style.Height(1), style.Background(p.Line))
					})

				// Inline search bar when opened
				if searchOpen || q != "" {
					myui.Box().Style(style.PaddingX(10), style.PaddingTop(6), style.NoShrink(true)).Children(func() {
						components.SearchFieldWithHint(st.SearchQuery, locales.NotesFilterNotes(), "", p).Style(style.Width(style.Percent(100)))
					})
				}

				// Collapsible 页面树 section header (aligned vertically with ContentSidebar.tsx / PageTree.tsx)
				myui.Row().
					Style(
						style.Height(36),
						style.Padding(6, 12, 2, 15),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.NoShrink(true),
					).
					Children(func() {
						myui.Text(locales.NotesPageTree()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(500),
							style.TextColor(p.Faint),
							style.SingleLine(true),
						)
						components.IconButton("add", locales.NotesNewPage(), false, p).
							Label("notes-tree-quick-add").
							OnClick(func() {
								st.createNoteRPC(s, "", protocol.NoteTypeDoc, "")
							})
					})

				// Scrollable tree rows (ContentSidebar.tsx:266 — no bottom 模板中心 footer bar)
				myui.Column().
					Style(style.Grow(1), style.Overflow(style.Scroll), style.Padding(0, 8, 16, 8), style.Gap(2)).
					Children(func() {
						for _, root := range roots {
							r := root
							kids := childrenByParent[r.ID]
							renderNoteTreeRow(p, s, st, r, 0, len(kids) > 0, !collapsed[r.ID], r.ID == selectedID)
							if len(kids) > 0 && !collapsed[r.ID] {
								for _, kid := range kids {
									k := kid
									renderNoteTreeRow(p, s, st, k, 1, false, false, k.ID == selectedID)
								}
							}
						}
					})
			})
	})
}

func renderNoteTreeRow(p components.Palette, s *shell.Shell, st *notesViewState, entry noteEntry, depth int, hasKids, expanded, active bool) {
	st.mu.Lock()
	ux := st.uxLocked()
	isRenaming, isMoving, renameDraft := ux.RenamingNoteID == entry.ID, ux.MovingNoteID == entry.ID, ux.RenameDraft
	entriesCopy := append([]noteEntry(nil), st.Entries...)
	st.mu.Unlock()

	padLeft := float32(11 + depth*12)
	if isRenaming {
		myui.Row().Label("note-tree-rename-row-"+entry.ID).Style(style.Width(style.Percent(100)), style.Height(28), style.PaddingLeft(padLeft), style.PaddingRight(6), style.Gap(4), style.Align(style.Center)).Children(func() {
			inp := myui.TextInput(renameDraft)
			inp.Label("note-tree-rename-input-" + entry.ID)
			inp.Style(style.Grow(1), style.Height(24), style.PaddingX(6), style.Radius(components.DefaultRadii.SM), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Accent), style.FontSize(12), style.TextColor(p.Ink)).AutoFocus(myui.FocusOptions{PreventScroll: true})
			inp.OnSubmit(func() { st.optimisticRenameNoteRPC(s, entry.ID, renameDraft.Get()) })
			components.CompactIconButton("check", locales.CommonSave(), components.CompactToneDefault, p).Label("note-tree-rename-confirm-" + entry.ID).OnClick(func() { st.optimisticRenameNoteRPC(s, entry.ID, renameDraft.Get()) })
			components.CompactIconButton("close", locales.CommonCancel(), components.CompactToneDefault, p).Label("note-tree-rename-cancel-" + entry.ID).OnClick(func() {
				st.mu.Lock()
				st.uxLocked().RenamingNoteID = ""
				st.mu.Unlock()
				st.bumpChrome(s)
			})
		})
		return
	}

	bg, fg := style.Transparent, p.Muted
	if active {
		bg, fg = p.Selected, p.Ink
	}
	maxRunes := 16
	if active {
		maxRunes = 10
	} else if depth == 0 && !hasKids {
		maxRunes = 17
	}
	rowEl := myui.ButtonBase().Label("note-tree-"+entry.ID).
		Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(28), style.PaddingLeft(padLeft), style.PaddingRight(6), style.Gap(4), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(components.DefaultRadii.MD), style.Background(bg), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
		OnClick(func() { st.selectAndLoadNoteRPC(s, entry) }).
		Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
				components.Icon(noteEntryIconName(entry), 13, fg)
				myui.Text(nfTruncateRunes(entry.Title, maxRunes)).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
			})
			if active {
				myui.Row().Style(style.Gap(2), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					components.CompactIconButton("edit", "重命名", components.CompactToneDefault, p).Label("note-tree-rename-" + entry.ID).OnClick(func() { st.beginRenameNote(s, entry) })
					components.CompactIconButton("folder", "移动目录", components.CompactToneDefault, p).Label("note-tree-move-" + entry.ID).OnClick(func() {
						st.mu.Lock()
						ux := st.uxLocked()
						if ux.MovingNoteID == entry.ID {
							ux.MovingNoteID = ""
						} else {
							ux.MovingNoteID = entry.ID
						}
						st.mu.Unlock()
						st.bumpChrome(s)
					})
					components.CompactIconButton("delete", locales.CommonDelete(), components.CompactToneDanger, p).Label("note-tree-delete-" + entry.ID).OnClick(func() { st.softDeleteNoteRPC(s, entry) })
				})
			}
			if hasKids {
				chevIcon := "next"
				if expanded {
					chevIcon = "choose"
				}
				myui.ButtonBase().Label("note-tree-toggle-"+entry.ID).Style(style.Width(16), style.Height(16), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).
					OnClick(func() {
						st.mu.Lock()
						st.TreeCollapsed[entry.ID] = !st.TreeCollapsed[entry.ID]
						st.mu.Unlock()
						st.bump(s)
					}).
					Children(func() { components.Icon(chevIcon, 11, p.Faint) })
			}
		})
	rowEl.ContextMenu(func(m *myui.Menu) {
		renLbl, movLbl, delLbl := "重命名", "移动到目录...", "移至回收站"
		if notesIsEn(s) {
			renLbl, movLbl, delLbl = "Rename", "Move to folder...", "Move to Trash"
		}
		m.Item(renLbl).OnClick(func() { st.beginRenameNote(s, entry) })
		m.Item(movLbl).OnClick(func() {
			st.mu.Lock()
			st.uxLocked().MovingNoteID = entry.ID
			st.mu.Unlock()
			st.bumpChrome(s)
		})
		m.Separator()
		m.Item(delLbl).OnClick(func() { st.softDeleteNoteRPC(s, entry) })
	})
	if isMoving {
		myui.Column().Label("note-tree-move-picker-"+entry.ID).Style(style.Padding(6), style.Gap(3), style.MarginLeft(padLeft), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
			rootLbl := "移至根目录"
			if notesIsEn(s) {
				rootLbl = "Move to root"
			}
			components.ActionButton(rootLbl, components.ButtonGhost, p).Label("note-tree-move-target-root").OnClick(func() { st.optimisticMoveNoteRPC(s, entry.ID, "") })
			for _, cand := range entriesCopy {
				c := cand
				if c.ID == entry.ID || c.ParentID != "" {
					continue
				}
				components.ActionButton(nfTruncateRunes(c.Title, 14), components.ButtonGhost, p).Label("note-tree-move-target-" + c.ID).OnClick(func() { st.optimisticMoveNoteRPC(s, entry.ID, c.ID) })
			}
		})
	}
}

func renderNotesTopBar(p components.Palette, s *shell.Shell, st *notesViewState, activeEntry noteEntry, activeTab notesTab, activeVersion int64, pendingCount int) {
	st.mu.Lock()
	outlineHidden := st.uxLocked().OutlineHidden
	saveErr, savedSeq, isDirty, saving := st.lastEditError, st.lastSavedSeq, st.editDirty, st.savingInFlight
	st.mu.Unlock()
	backlinks := st.resolveNoteBacklinks(s, activeEntry.ID, activeEntry.Title)

	myui.Row().Label("notes-doc-topbar").DragWindow().Style(style.Width(style.Percent(100)), style.Height(44), style.PaddingX(16), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Background(p.Page), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line), style.NoShrink(true)).Children(func() {
		// #018 High-frequency items 1 & 2: Title + Save Status (with version history trigger)
		myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
			topIcon := noteEntryIconName(activeEntry)
			if activeTab == notesTabWhiteboard {
				topIcon = "idea"
			}
			components.Icon(topIcon, 15, p.Muted)
			myui.Text(nfTruncateRunes(activeEntry.Title, 32)).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(500), style.TextColor(p.Ink), style.SingleLine(true))
			verLabel := locales.NotesVersionLabel(int(activeVersion))
			statusTxt, statusColor := verLabel, p.Faint
			if saveErr != "" {
				statusTxt, statusColor = nfTruncateRunes(saveErr, 28), p.Berry
			} else if saving {
				statusTxt = "保存中..."
				if notesIsEn(s) {
					statusTxt = "Saving..."
				}
			} else if isDirty {
				statusTxt = "未保存 · " + verLabel
				if notesIsEn(s) {
					statusTxt = "Unsaved · " + verLabel
				}
			} else if savedSeq > 0 && activeTab == notesTabEditor {
				statusTxt = locales.NotesSaved() + " · " + verLabel
			}
			myui.ButtonBase().Label("notes-history-trigger").Style(style.Direction(style.Horizontal), style.Height(22), style.PaddingX(6), style.Align(style.Center), style.Radius(components.DefaultRadii.SM), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)), style.NoShrink(true)).
				OnClick(func() { st.loadHistoryRPC(s, activeEntry.ID) }).
				Children(func() {
					myui.Text(statusTxt).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(400), style.TextColor(statusColor), style.SingleLine(true))
				})
		})

		// #018 High-frequency items 3 & 4: Outline toggle + Share Card + More menu (+ #095 backlinks pill)
		myui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			if activeTab != notesTabEditor && activeTab != notesTabWhiteboard {
				components.SegmentedControl([]components.SegmentedOption{
					{ID: string(notesTabEditor), TestLabel: "notes-tab-editor", Label: locales.NotesDoc()},
					{ID: string(notesTabBase), TestLabel: "notes-tab-base", Label: "Base"},
					{ID: string(notesTabWhiteboard), TestLabel: "notes-tab-whiteboard", Label: locales.NotesCanvas()},
					{ID: string(notesTabChart), TestLabel: "notes-tab-chart", Label: locales.NotesChart()},
					{ID: string(notesTabMarkdown), TestLabel: "notes-tab-markdown", Label: "MD"},
					{ID: string(notesTabDolly), TestLabel: "notes-tab-dolly", Label: "Dolly"},
				}, string(activeTab), func(id string) {
					st.mu.Lock()
					st.ActiveTab = notesTab(id)
					st.mu.Unlock()
					st.bump(s)
				}, p)
			}
			if len(backlinks) > 0 {
				renderNotesBacklinksPill(p, s, st, backlinks)
			}
			if pendingCount > 0 && activeTab != notesTabWhiteboard {
				myui.Row().Label("notes-suggestion-pill").Style(style.Height(24), style.PaddingX(8), style.Gap(5), style.Align(style.Center), style.Radius(components.DefaultRadii.MD), style.Background(p.WarnSoft), style.BorderWidth(1), style.BorderColor(p.Wheat.Alpha(0.45)), style.NoShrink(true)).Children(func() {
					components.Icon("edit", 11.5, p.WarnInk)
					myui.Textf("%s (%d)", locales.NotesSuggestions(), pendingCount).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.WarnInk), style.SingleLine(true))
				})
			}
			if activeTab == notesTabEditor {
				components.IconButton("indent", locales.NotesOutline(), !outlineHidden, p).Label("notes-outline-toggle").OnClick(func() {
					st.mu.Lock()
					st.uxLocked().OutlineHidden = !st.uxLocked().OutlineHidden
					st.mu.Unlock()
					st.bump(s)
				})
			}
			shareTip := "生成分享卡片"
			if notesIsEn(s) {
				shareTip = "Share Card"
			}
			components.IconButton("open", shareTip, false, p).Label("notes-share-card-btn").OnClick(func() {
				openNotesShareCardStudio(s, activeEntry.Title, st.activeNoteExcerpt())
			})
			components.IconButton("more", locales.CommonMoreActions(), false, p).Label("notes-more-menu").OnClick(func() {
				st.mu.Lock()
				st.MoreMenuOpen = !st.MoreMenuOpen
				st.uxLocked().BacklinksOpen = false
				st.mu.Unlock()
				st.bump(s)
			})
		})
	})
}

func newNotesCoverWorld() *pixel.DioramaWorld {
	w := pixel.NewDemoWorld()
	w.TimeOfDay = pixel.TimeDawn
	w.SimTime = 12.0
	return w
}

func renderNotesSuggestionCard(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
	sug noteSuggestionItem,
) {
	// Quiet floating suggestion review card at bottom of doc.
	myui.Column().
		Label("note-suggestion-"+sug.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12, 16, 12, 16),
			style.Gap(6),
			style.Radius(components.DefaultRadii.XL),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 16, Color: p.Float}),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					components.Icon("diff", 13, p.Muted)
					myui.Text(locales.NotesYourSuggestion()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(500),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
				})
				myui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					myui.ButtonBase().
						Label("suggestion-reject-"+sug.ID).
						Style(
							style.Height(24),
							style.PaddingX(8),
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Radius(components.DefaultRadii.MD),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							st.resolveSuggestionRPC(s, st.SelectedNoteID.Get(), sug.ID, false)
						}).
						Children(func() {
							myui.Text(locales.NotesWithdraw()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.FontWeight(400),
								style.TextColor(p.Muted),
								style.SingleLine(true),
							)
						})
					components.ActionButton(locales.NotesAccept(), components.ButtonPrimary, p).Label("suggestion-accept-" + sug.ID).OnClick(func() {
						st.resolveSuggestionRPC(s, st.SelectedNoteID.Get(), sug.ID, true)
					})
				})
			})
			sugSummary := strings.TrimSpace(sug.Summary)
			if sugSummary == "" {
				sugSummary = locales.NotesFormatOrWhitespaceOnly()
			}
			myui.Text(sugSummary).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(400),
				style.TextColor(p.Muted),
			)
		})
}

func renderNotesDocWithOutline(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
	activeEntry noteEntry,
	b0Text, b1Text, b2Text string,
	tasks []noteTaskItem,
	activeOutline string,
	tocExpanded bool,
	toggleExpanded bool,
	pendingSugs []noteSuggestionItem,
) {
	outline := []noteOutlineItem{
		{ID: "sec-overview", Title: "研发与人事协同总纲：网关高可用改造与 Q4 入职规范", Level: 0},
		{ID: "sec-sla", Title: "工程指标基线与人事服务 SLA", Level: 1},
		{ID: "sec-eng", Title: "研发侧 · 网关与控制台", Level: 2},
		{ID: "sec-hr", Title: "人事行政 · 招聘与后勤", Level: 2},
		{ID: "sec-metrics", Title: "实时效能指标、图表、内嵌协同台账与关联工单", Level: 1},
	}

	docTitle := b0Text
	if strings.TrimSpace(docTitle) == "" {
		docTitle = activeEntry.Title
	}
	leadPara := b1Text
	if strings.TrimSpace(leadPara) == "" {
		leadPara = "本文汇总 core-gateway 双周高可用改造与 12 月首批新员工集中入职的跨团队排期。"
	}
	calloutBody := b2Text
	if strings.TrimSpace(calloutBody) == "" {
		calloutBody = "请研发同事在周四 20:00 前合并网关防重放 PR；全员 11 月差旅报销与异常考勤单据于 25 日 18:00 截单。"
	}

	st.mu.Lock()
	editingBlockID := st.EditingBlockID
	loadedCustomDoc := st.LoadedCustomDoc
	serverSynced := st.ServerSynced
	docBlocks := append([]protocol.DocBlock(nil), st.DocBlocks...)
	coverPreset := st.CoverPreset
	coverCleared := st.CoverCleared
	coverCustom := st.CoverCustom
	st.mu.Unlock()

	if loadedCustomDoc || serverSynced {
		outline = nil
		for _, blk := range docBlocks {
			if blk.Kind.Type == protocol.BlockKindTypeHeading && blk.Kind.Heading != nil && strings.TrimSpace(blk.Kind.Heading.Text) != "" {
				lvl := max(int(blk.Kind.Heading.Level)-1, 0)
				outline = append(outline, noteOutlineItem{
					ID:    blk.ID,
					Title: blk.Kind.Heading.Text,
					Level: lvl,
				})
			}
		}
		if len(outline) == 0 && strings.TrimSpace(activeEntry.Title) != "" {
			outline = []noteOutlineItem{{ID: "top", Title: activeEntry.Title, Level: 0}}
		}
	}

	beginEditBlock := func(blockID, initialText string) {
		st.mu.Lock()
		prevEdit := st.EditingBlockID
		st.mu.Unlock()
		if prevEdit != "" && prevEdit != blockID {
			st.commitEditDraftIfDirty(s, activeEntry.ID, false)
		}
		st.EditDraft.Set(initialText)
		st.mu.Lock()
		st.EditingBlockID = blockID
		st.editingTableCell = ""
		st.pendingCaret = -1
		st.editDirty = false
		st.mu.Unlock()
		st.emitPresenceAsync(s, activeEntry.ID, blockID, "editing")
		st.bumpDoc(s)
	}

	focusOrAppendTailBlock := func() {
		st.mu.Lock()
		inCustom := st.LoadedCustomDoc || st.ServerSynced
		blocksCopy := cloneDocBlocksSlice(st.DocBlocks)
		st.mu.Unlock()

		if len(blocksCopy) == 0 && inCustom {
			starter := starterDocBlocksForCreatedNote(activeEntry.Title)
			ops := make([]protocol.DocMutationOp, 0, len(starter))
			for _, b := range starter {
				curB := b
				ops = append(ops, protocol.DocMutationOp{
					Op:          protocol.DocMutationOpInsertBlock,
					InsertBlock: &protocol.DocMutationInsertBlock{Block: curB},
				})
			}
			st.mu.Lock()
			st.DocBlocks = starter
			st.lastPersistedBlocks = cloneDocBlocksSlice(starter)
			st.EditingBlockID = starter[1].ID
			st.pendingCaret = 0
			st.editDirty = false
			st.mu.Unlock()
			st.EditDraft.Set("")
			if activeEntry.ID != "" {
				_ = st.applyDocOpsRPC(s, activeEntry.ID, ops, "initialize starter blocks")
			}
			st.bumpDoc(s)
			return
		}
		if len(blocksCopy) > 0 {
			last := blocksCopy[len(blocksCopy)-1]
			if last.Kind.Type == protocol.BlockKindTypeProse && strings.TrimSpace(docBlockPlainText(last)) == "" {
				beginEditBlock(last.ID, "")
				return
			}
		}
		st.mu.Lock()
		st.NextBlockSeq++
		newID := fmt.Sprintf("blk_%d", st.NextBlockSeq)
		var afterPtr *string
		if len(blocksCopy) > 0 {
			lastID := blocksCopy[len(blocksCopy)-1].ID
			afterPtr = &lastID
		}
		newBlk := protocol.DocBlock{
			ID:   newID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: ""}},
		}
		prev := cloneDocBlocksSlice(st.DocBlocks)
		next := append(cloneDocBlocksSlice(st.DocBlocks), newBlk)
		st.EditingBlockID = newID
		st.pendingCaret = 0
		st.editDirty = false
		st.mu.Unlock()
		st.EditDraft.Set("")
		_ = afterPtr
		st.commitDocBlocksMutationRPC(s, activeEntry.ID, prev, next, "append prose block", platform.IsAppRunning())
		st.bumpDoc(s)
	}

	myui.Box().
		Label("notes-editor-pane").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			// Center scrollable document body symmetrically centered inside workspace (x=542..1210, w=668, y=84 cover)
			scrollCol := myui.Column().
				Style(
					style.Width(style.Percent(100)),
					style.Height(style.Percent(100)),
					style.Overflow(style.Scroll),
					style.Align(style.Center),
					style.Padding(40, 44, 110, 44),
				)
			if st.docScroll != nil {
				scrollCol = scrollCol.TrackScroll(st.docScroll)
			}
			scrollCol.Children(func() {
				myui.Column().
					Style(style.Width(style.Percent(100)), style.MaxWidth(668), style.Gap(15)).
					Children(func() {
						// Rounded panoramic document cover banner (668x160) matching note-doc-light.png 1:1
						if !coverCleared && st.CoverWorld != nil && st.CoverSurface != nil {
							coverBox := myui.Box().
								Label("notes-doc-cover").
								Style(
									style.Width(style.Percent(100)),
									style.Height(160),
									style.MarginBottom(10),
									style.Radius(components.DefaultRadii.XL),
									style.Overflow(style.Clip),
									style.Cursor(style.CursorPointer),
									style.NoShrink(true),
								).
								OnClick(func() {
									st.mu.Lock()
									st.CoverPickerOpen = !st.CoverPickerOpen
									st.mu.Unlock()
									st.bump(s)
								})
							if coverPreset == "preset:paper" && coverCustom == "" {
								coverBox.Style(style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Align(style.Center), style.Justify(style.Center)).
									Children(func() {
										myui.Text(locales.NotesPaperCoverClickTo()).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12),
											style.TextColor(p.Muted),
										)
									})
							} else if coverCustom != "" {
								coverBox.Style(style.Background(p.WarnSoft), style.BorderWidth(1), style.BorderColor(p.Line), style.Align(style.Center), style.Justify(style.Center)).
									Children(func() {
										myui.Text(locales.NotesCustomCover()+coverCustom).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12),
											style.FontWeight(500),
											style.TextColor(p.Ink),
										)
									})
							} else {
								coverBox.Draw(func(painter *myui.Painter, bounds myui.Rect) {
									st.mu.Lock()
									st.CoverSurface.Draw(painter, bounds, st.CoverWorld)
									st.mu.Unlock()
								})
							}
						}

						if loadedCustomDoc || serverSynced {
							if len(docBlocks) > 0 {
								blkWin := widgets.ComputeViewportWindow(len(docBlocks), 0, 720, 44, 6, false)
								if editingBlockID != "" {
									for idx, blk := range docBlocks {
										if blk.ID == editingBlockID {
											if idx < blkWin.Start || idx >= blkWin.End {
												span := max(1, blkWin.End-blkWin.Start)
												start := max(0, idx-span/2)
												end := min(len(docBlocks), start+span)
												start = max(0, end-span)
												blkWin = widgets.ViewportWindow{
													Start:          start,
													End:            end,
													TopSpacerPx:    float32(start) * 44,
													BottomSpacerPx: float32(len(docBlocks)-end) * 44,
												}
											}
											break
										}
									}
								}
								numOrd := 0
								for i := 0; i < blkWin.Start; i++ {
									if docBlocks[i].Kind.Type == protocol.BlockKindTypeNumbered {
										numOrd++
									} else {
										numOrd = 0
									}
								}
								widgets.RenderViewportSpacer(blkWin.TopSpacerPx)
								for i := blkWin.Start; i < blkWin.End; i++ {
									blk := docBlocks[i]
									if blk.Kind.Type == protocol.BlockKindTypeNumbered {
										numOrd++
									} else {
										numOrd = 0
									}
									renderNotesExtraDocBlockWithOrd(p, s, st, activeEntry.ID, blk, editingBlockID, numOrd, beginEditBlock)
								}
								widgets.RenderViewportSpacer(blkWin.BottomSpacerPx)
								// Trailing click-to-type area below the last block so the document always feels alive & editable.
								myui.Box().
									Label("notes-doc-append-tail").
									Style(
										style.Width(style.Percent(100)),
										style.MinHeight(120),
										style.Padding(8, 6),
										style.Cursor(style.CursorText),
									).
									OnClick(focusOrAppendTailBlock)
							} else {
								titleText := strings.TrimSpace(activeEntry.Title)
								if titleText == "" {
									titleText = locales.NotesEmptyTitlePlaceholder()
								}
								myui.Box().
									Label("notes-empty-doc-title").
									Style(style.Width(style.Percent(100)), style.Padding(4, 6), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorText)).
									OnClick(func() {
										focusOrAppendTailBlock()
									}).
									Children(func() {
										myui.Text(titleText).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(28),
											style.FontWeight(600),
											style.LineHeight(1.2),
											style.TextColor(p.Ink),
										)
									})
								myui.Box().
									Label("notes-empty-doc-start").
									Style(style.Width(style.Percent(100)), style.MinHeight(120), style.Padding(8, 6), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorText)).
									OnClick(focusOrAppendTailBlock).
									Children(func() {
										myui.Text(locales.NotesClickToWritePrompt()).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(13),
											style.TextColor(p.Faint),
										)
									})
							}
						} else {
							// Document Title (TSX BlockDocHeader.tsx:72: text-3xl = 30px font-bold leading-tight)
							if editingBlockID == "b0" {
								renderNotesInlineBlockEditor(p, s, st, activeEntry.ID, "b0", locales.NotesDocumentTitle(), false)
							} else {
								b0El := myui.Box().
									Label("notes-block-b0").
									Style(style.Width(style.Percent(100)), style.Cursor(style.CursorPointer)).
									OnClick(func() { beginEditBlock("b0", docTitle) }).
									Children(func() {
										myui.Text(docTitle).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(30),
											style.FontWeight(600),
											style.LineHeight(1.2),
											style.TextColor(p.Ink),
										)
									})
								attachNotesBlockContextMenu(b0El, s, st, docTitle)
							}

							// Quiet subtitle matching note-doc-light.png (13px regular muted)
							myui.Text("研发与人事协同总纲：网关高可用改造与 Q4 入职规范").Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13),
								style.FontWeight(400),
								style.TextColor(p.Muted),
							)

							// Collapsible TOC (collapsed left-aligned `› 目录` by default matching note-doc-light.png)
							tocAttrs := []style.Attr{
								style.Align(style.Start),
								style.PaddingY(4),
								style.Gap(4),
							}
							if tocExpanded {
								tocAttrs = append(tocAttrs, style.PaddingLeft(12), style.BorderWidth(0, 0, 0, 2), style.BorderColor(p.Line))
							}
							myui.Column().
								Label("notes-toc-card").
								Style(tocAttrs...).
								Children(func() {
									tocIcon := "next"
									if tocExpanded {
										tocIcon = "choose"
									}
									myui.ButtonBase().
										Label("notes-toc-toggle").
										Style(
											style.Direction(style.Horizontal),
											style.Align(style.Center),
											style.Justify(style.Start),
											style.Gap(5),
											style.Cursor(style.CursorPointer),
										).
										OnClick(func() {
											st.mu.Lock()
											st.TocExpanded = !st.TocExpanded
											st.mu.Unlock()
											st.bump(s)
										}).
										Children(func() {
											components.Icon(tocIcon, 11, p.Faint)
											myui.Text(locales.NotesTableOfContents()).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(12),
												style.FontWeight(400),
												style.TextColor(p.Faint),
											)
										})
									if tocExpanded {
										for _, item := range outline {
											cur := item
											wgt := 400
											col := p.Muted
											if cur.Level == 0 {
												wgt = 500
												col = p.Ink
											}
											myui.Box().
												Style(style.PaddingLeft(float32(cur.Level * 12))).
												Children(func() {
													myui.Text(cur.Title).Style(
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(12),
														style.FontWeight(wgt),
														style.TextColor(col),
													)
												})
										}
									}
								})

							// Rich body paragraph + inline rounded colored entity chips (13px 400 leading-5)
							myui.Column().Style(style.Gap(8)).Children(func() {
								if editingBlockID == "b1" {
									renderNotesInlineBlockEditor(p, s, st, activeEntry.ID, "b1", locales.NotesEditParagraphOrType(), false)
								} else {
									b1El := myui.Box().
										Label("notes-block-b1").
										Style(style.Width(style.Percent(100)), style.Cursor(style.CursorPointer)).
										OnClick(func() { beginEditBlock("b1", leadPara) }).
										Children(func() {
											myui.Text(leadPara).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(13),
												style.FontWeight(400),
												style.LineHeight(1.54),
												style.TextColor(p.Ink),
											)
										})
									attachNotesBlockContextMenu(b1El, s, st, leadPara)
								}
								myui.Row().
									Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).
									Children(func() {
										myui.Text("核心鉴权方案见").Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(13),
											style.FontWeight(400),
											style.TextColor(p.Ink),
										)
										renderInlineDocChip(p, "notes", "OAuth2 令牌轮换与接口限流设计规范")
										myui.Text("，重点研发追踪见").Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(13),
											style.FontWeight(400),
											style.TextColor(p.Ink),
										)
										renderInlineIssueChip(p, p.Wheat, "#5")
										myui.Text("，入职协同单见").Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(13),
											style.FontWeight(400),
											style.TextColor(p.Ink),
										)
										renderInlineIssueChip(p, p.Water, "#14")
									})
							})

							// Callout (TSX StructuredBlocks.tsx:132-196: rounded-sm, 3px left bar, faint wheat@8% tint, NO full border!)
							myui.Column().
								Label("notes-callout-card").
								Style(
									style.Padding(8, 12, 8, 9),
									style.Gap(5),
									style.Radius(components.DefaultRadii.SM),
									style.Background(p.Wheat.Alpha(0.08)),
									style.BorderWidth(0, 0, 0, 3),
									style.BorderColor(p.Wheat),
								).
								Children(func() {
									myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
										components.Icon("warn", 14, p.WarnInk)
										myui.Text("本周封板与财务截单提醒").Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(13),
											style.FontWeight(600),
											style.TextColor(p.Ink),
										)
									})
									if editingBlockID == "b2" {
										renderNotesInlineBlockEditor(p, s, st, activeEntry.ID, "b2", locales.NotesEditCallout(), false)
									} else {
										b2El := myui.Box().
											Label("notes-block-b2").
											Style(style.Width(style.Percent(100)), style.Cursor(style.CursorPointer)).
											OnClick(func() { beginEditBlock("b2", calloutBody) }).
											Children(func() {
												myui.Text(calloutBody).Style(
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(13),
													style.FontWeight(400),
													style.LineHeight(1.54),
													style.TextColor(p.Ink),
												)
											})
										attachNotesBlockContextMenu(b2El, s, st, calloutBody)
									}
								})

							// Section H2 heading (TSX blockEditorShared.ts: text-xl = 20px font-semibold 600, NOT 700!)
							myui.Text("工程指标基线与人事服务 SLA").Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(20),
								style.FontWeight(600),
								style.LineHeight(1.4),
								style.TextColor(p.Ink),
							)

							// Blockquote (TSX ListQuoteBlocks.tsx:73-108: 2px left accent bar, 13px italic muted)
							myui.Column().
								Style(
									style.PaddingLeft(12),
									style.PaddingY(4),
									style.Gap(4),
									style.BorderWidth(0, 0, 0, 2),
									style.BorderColor(p.Accent),
								).
								Children(func() {
									myui.Text("让系统可观测、让流程少卡点——研发网关稳在毫秒级，新人第一天下午就能把代码跑起来。").Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(13),
										style.FontWeight(400),
										style.Italic(true),
										style.LineHeight(1.6),
										style.TextColor(p.Muted),
									)
									myui.Text("Q4 工程效率与 People Ops 联合复盘").Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12),
										style.FontWeight(400),
										style.TextColor(p.Muted),
									)
								})

							// Olive-green task checkboxes (persisted via note.doc.applyOps)
							myui.Column().Style(style.Gap(8)).Children(func() {
								for _, task := range tasks {
									cur := task
									myui.ButtonBase().
										Label("note-task-"+cur.ID).
										Style(
											style.Direction(style.Horizontal),
											style.Width(style.Percent(100)),
											style.Gap(9),
											style.Align(style.Center),
											style.Justify(style.Start),
											style.Cursor(style.CursorPointer),
										).
										OnClick(func() {
											nextChecked := !cur.Checked
											st.mu.Lock()
											for idx := range st.Tasks {
												if st.Tasks[idx].ID == cur.ID {
													st.Tasks[idx].Checked = nextChecked
													break
												}
											}
											st.mu.Unlock()
											_ = st.applyDocOpsRPC(s, activeEntry.ID, []protocol.DocMutationOp{{
												Op: protocol.DocMutationOpUpdateBlock,
												UpdateBlock: &protocol.DocMutationUpdateBlock{
													Block: protocol.DocBlock{
														ID:   cur.ID,
														Kind: protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: nextChecked, Text: cur.Text}},
													},
												},
											}}, "toggle todo "+cur.ID)
											st.emitPresenceRPC(s, activeEntry.ID, cur.ID, "toggled todo")
											st.bump(s)
										}).
										Children(func() {
											if cur.Checked {
												myui.Box().
													Style(
														style.Width(16),
														style.Height(16),
														style.Radius(components.DefaultRadii.SM),
														style.Background(p.Accent),
														style.Align(style.Center),
														style.Justify(style.Center),
														style.NoShrink(true),
													).
													Children(func() {
														components.Icon("check", 11, p.OnAccent)
													})
												myui.Text(cur.Text).Style(
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(13),
													style.TextColor(p.Faint),
												)
											} else {
												myui.Box().
													Style(
														style.Width(16),
														style.Height(16),
														style.Radius(components.DefaultRadii.SM),
														style.Background(p.Page),
														style.BorderWidth(1.2),
														style.BorderColor(p.LineStrong),
														style.NoShrink(true),
													)
												myui.Text(cur.Text).Style(
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(13),
													style.TextColor(p.Ink),
												)
											}
										})
								}
							})

							// Collapsible toggle block
							myui.Column().Style(style.Gap(6)).Children(func() {
								chevIcon := "next"
								if toggleExpanded {
									chevIcon = "choose"
								}
								myui.ButtonBase().
									Label("note-toggle-block").
									Style(
										style.Direction(style.Horizontal),
										style.Width(style.Percent(100)),
										style.Gap(7),
										style.Align(style.Center),
										style.Justify(style.Start),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										st.mu.Lock()
										st.ToggleExpanded = !st.ToggleExpanded
										st.mu.Unlock()
										st.bump(s)
									}).
									Children(func() {
										components.Icon(chevIcon, 11, p.Muted)
										myui.Text("为什么把研发交付台账与入职筹备放在同一套多维 Base 协同？").Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(13),
											style.FontWeight(600),
											style.TextColor(p.Ink),
										)
									})
								if toggleExpanded {
									myui.Box().Style(style.PaddingLeft(18)).Children(func() {
										myui.Text("新员工账号开通、门禁与开发机镜像直接依赖架构组、前端组与行政 IT 并行验收；单套台账与关联工单能直观暴露跨部门阻塞点。").Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(13),
											style.TextColor(p.Muted),
										)
									})
								} else {
									myui.Box().Style(style.PaddingLeft(18)).Children(func() {
										myui.Text(locales.NotesCollapsedContent()).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12),
											style.FontWeight(400),
											style.TextColor(p.Faint),
										)
									})
								}
							})

							// User-inserted slash/embed/media blocks appear seamlessly below
							numOrd := 0
							for _, blk := range docBlocks {
								if blk.Kind.Type == protocol.BlockKindTypeNumbered {
									numOrd++
								} else {
									numOrd = 0
								}
								renderNotesExtraDocBlockWithOrd(p, s, st, activeEntry.ID, blk, editingBlockID, numOrd, beginEditBlock)
							}
							myui.Box().
								Label("notes-doc-append-tail").
								Style(
									style.Width(style.Percent(100)),
									style.MinHeight(96),
									style.Padding(6, 6),
									style.Cursor(style.CursorText),
								).
								OnClick(focusOrAppendTailBlock)
						}
					})
			})

			// Bottom-pinned floating suggestion review card matching BlockDocView.tsx & note-doc-light.png 1:1
			if len(pendingSugs) > 0 {
				myui.Column().
					Style(
						style.Position(style.Absolute),
						style.Left(0),
						style.Right(0),
						style.Bottom(24),
						style.PaddingX(44),
						style.Align(style.Center),
					).
					Children(func() {
						myui.Box().Style(style.Width(style.Percent(100)), style.MaxWidth(668)).Children(func() {
							renderNotesSuggestionCard(p, s, st, pendingSugs[0])
						})
					})
			}

			// Column 3: Right floating 192px 大纲 outline rail inside right gutter (toggleable via #018)
			st.mu.Lock()
			outlineHidden := st.uxLocked().OutlineHidden
			hasAgentOrig := st.LastAgentOrig != ""
			st.mu.Unlock()
			if !outlineHidden {
				myui.Column().
					Label("notes-outline-panel").
					Style(style.Position(style.Absolute), style.Top(0), style.Right(0), style.Width(192), style.Padding(40, 16, 16, 0)).
					Children(func() {
						myui.Column().Style(style.Width(style.Percent(100)), style.PaddingLeft(12), style.Gap(4), style.BorderWidth(0, 0, 0, 1), style.BorderColor(p.Line)).Children(func() {
							myui.Text(locales.NotesOutline()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Faint), style.PaddingBottom(4))
							for _, item := range outline {
								cur := item
								fg := p.Faint
								if cur.ID == activeOutline {
									fg = p.Accent
								}
								myui.ButtonBase().Label("outline-"+cur.ID).
									Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Justify(style.Start), style.PaddingLeft(float32(cur.Level*10)), style.PaddingY(2), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
									OnClick(func() {
										st.mu.Lock()
										st.ActiveOutline = cur.ID
										st.mu.Unlock()
										st.emitPresenceRPC(s, activeEntry.ID, cur.ID, "reading")
										st.bump(s)
									}).
									Children(func() {
										myui.Text(nfTruncateRunes(cur.Title, 14)).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
									})
							}
							myui.Column().Style(style.PaddingTop(8), style.Gap(4), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).Children(func() {
								if hasAgentOrig {
									undoLbl := "回退 AI 改动"
									if notesIsEn(s) {
										undoLbl = "Undo AI origin"
									}
									myui.ButtonBase().Label("notes-undo-origin").Style(style.Direction(style.Horizontal), style.Gap(5), style.PaddingY(3), style.Align(style.Center), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
										OnClick(func() { st.undoOriginRPC(s, activeEntry.ID) }).
										Children(func() {
											components.Icon("undo", 11, p.Faint)
											myui.Text(undoLbl).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted), style.SingleLine(true))
										})
								}
								mdLbl := "Markdown 视图"
								if notesIsEn(s) {
									mdLbl = "Markdown view"
								}
								myui.ButtonBase().Label("notes-tab-markdown").Style(style.Direction(style.Horizontal), style.Gap(5), style.PaddingY(3), style.Align(style.Center), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
									OnClick(func() {
										st.mu.Lock()
										st.ActiveTab = notesTabMarkdown
										st.mu.Unlock()
										st.bump(s)
									}).
									Children(func() {
										components.Icon("thread", 11, p.Faint)
										myui.Text(mdLbl).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted), style.SingleLine(true))
									})
							})
						})
					})
			}
		})
}

func (st *notesViewState) moveDocBlockRPC(s *shell.Shell, noteID, blockID string, delta int) bool {
	st.mu.Lock()
	idx := -1
	for i := range st.DocBlocks {
		if st.DocBlocks[i].ID == blockID {
			idx = i
			break
		}
	}
	target := idx + delta
	if idx < 0 || target < 0 || target >= len(st.DocBlocks) {
		st.mu.Unlock()
		return false
	}
	st.DocBlocks[idx], st.DocBlocks[target] = st.DocBlocks[target], st.DocBlocks[idx]
	var afterID *string
	if target > 0 {
		prev := st.DocBlocks[target-1].ID
		afterID = &prev
	}
	st.LastStatusMsg = fmt.Sprintf("已移动块 %s", blockID)
	st.mu.Unlock()

	_ = st.applyDocOpsRPC(s, noteID, []protocol.DocMutationOp{{
		Op: protocol.DocMutationOpMoveBlock,
		MoveBlock: &protocol.DocMutationMoveBlock{
			BlockId:      blockID,
			AfterBlockId: afterID,
		},
	}}, "move block "+blockID)
	st.bump(s)
	return true
}

func (st *notesViewState) duplicateDocBlockRPC(s *shell.Shell, noteID, blockID string) protocol.DocBlock {
	st.mu.Lock()
	idx := -1
	for i := range st.DocBlocks {
		if st.DocBlocks[i].ID == blockID {
			idx = i
			break
		}
	}
	if idx < 0 {
		st.mu.Unlock()
		return protocol.DocBlock{}
	}
	st.NextBlockSeq++
	clone := st.DocBlocks[idx]
	clone.ID = fmt.Sprintf("blk_%d", st.NextBlockSeq)
	updated := make([]protocol.DocBlock, 0, len(st.DocBlocks)+1)
	updated = append(updated, st.DocBlocks[:idx+1]...)
	updated = append(updated, clone)
	updated = append(updated, st.DocBlocks[idx+1:]...)
	st.DocBlocks = updated
	st.LastStatusMsg = "已复制块 " + clone.ID
	st.mu.Unlock()

	after := blockID
	_ = st.applyDocOpsRPC(s, noteID, []protocol.DocMutationOp{{
		Op: protocol.DocMutationOpInsertBlock,
		InsertBlock: &protocol.DocMutationInsertBlock{
			AfterBlockId: &after,
			Block:        clone,
		},
	}}, "duplicate block "+blockID)
	st.bump(s)
	return clone
}

func docBlockPlainText(blk protocol.DocBlock) string {
	switch blk.Kind.Type {
	case protocol.BlockKindTypeHeading:
		if blk.Kind.Heading != nil {
			return blk.Kind.Heading.Text
		}
	case protocol.BlockKindTypeBulleted:
		if blk.Kind.Bulleted != nil {
			return blk.Kind.Bulleted.Text
		}
	case protocol.BlockKindTypeNumbered:
		if blk.Kind.Numbered != nil {
			return blk.Kind.Numbered.Text
		}
	case protocol.BlockKindTypeTodo:
		if blk.Kind.Todo != nil {
			return blk.Kind.Todo.Text
		}
	case protocol.BlockKindTypeCallout:
		if blk.Kind.Callout != nil {
			return blk.Kind.Callout.Text
		}
	case protocol.BlockKindTypeQuote:
		if blk.Kind.Quote != nil {
			return blk.Kind.Quote.Text
		}
	case protocol.BlockKindTypeCode:
		if blk.Kind.Code != nil {
			return blk.Kind.Code.Code
		}
	case protocol.BlockKindTypeToggle:
		if blk.Kind.Toggle != nil {
			return blk.Kind.Toggle.Title
		}
	case protocol.BlockKindTypeMath:
		if blk.Kind.Math != nil {
			return blk.Kind.Math.Expression
		}
	case protocol.BlockKindTypeDiagram:
		if blk.Kind.Diagram != nil {
			return blk.Kind.Diagram.Source
		}
	case protocol.BlockKindTypeEmbed:
		if blk.Kind.Embed != nil {
			return blk.Kind.Embed.Url
		}
	case protocol.BlockKindTypeMedia:
		if blk.Kind.Media != nil && blk.Kind.Media.Caption != nil {
			return *blk.Kind.Media.Caption
		}
	case protocol.BlockKindTypeProse:
		if blk.Kind.Prose != nil {
			return blk.Kind.Prose.Text
		}
	}
	return ""
}

func (st *notesViewState) convertDocBlockTypeRPC(s *shell.Shell, noteID, blockID string, target protocol.BlockKindType) bool {
	st.mu.Lock()
	idx := -1
	for i := range st.DocBlocks {
		if st.DocBlocks[i].ID == blockID {
			idx = i
			break
		}
	}
	if idx < 0 {
		st.mu.Unlock()
		return false
	}
	txt := docBlockPlainText(st.DocBlocks[idx])
	if st.EditingBlockID == blockID {
		draftTxt := st.EditDraft.Get()
		if draftTxt != "" {
			txt = draftTxt
		}
	}
	if strings.TrimSpace(txt) == "" {
		txt = "新建内容块"
	}
	var nextKind protocol.BlockKind
	switch target {
	case protocol.BlockKindTypeHeading:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 2, Text: txt}}
	case protocol.BlockKindTypeBulleted:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: txt}}
	case protocol.BlockKindTypeNumbered:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeNumbered, Numbered: &protocol.BlockText{Text: txt}}
	case protocol.BlockKindTypeTodo:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: false, Text: txt}}
	case protocol.BlockKindTypeCallout:
		title := "提示"
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeCallout, Callout: &protocol.BlockCallout{Tone: protocol.CalloutToneTip, Title: &title, Text: txt}}
	case protocol.BlockKindTypeQuote:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeQuote, Quote: &protocol.BlockQuote{Text: txt}}
	case protocol.BlockKindTypeCode:
		lang := "go"
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeCode, Code: &protocol.BlockCode{Language: &lang, Code: txt}}
	case protocol.BlockKindTypeToggle:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeToggle, Toggle: &protocol.BlockToggle{Title: txt}}
	case protocol.BlockKindTypeBaseEmbed:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeBaseEmbed, BaseEmbed: &protocol.BlockBaseEmbed{NoteId: protocol.NoteId("note-tracker")}}
	case protocol.BlockKindTypeMotionScene:
		title := txt
		dur := protocol.JsNumber(3.0)
		h := uint32(180)
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeMotionScene, MotionScene: &protocol.BlockMotionScene{Title: &title, Source: "scene('embed')", DurationSecs: &dur, Height: &h}}
	default:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: txt}}
	}
	st.DocBlocks[idx].Kind = nextKind
	updatedBlk := st.DocBlocks[idx]
	st.LastStatusMsg = fmt.Sprintf("已转换为 %s", target)
	st.mu.Unlock()

	_ = st.applyDocOpsRPC(s, noteID, []protocol.DocMutationOp{{
		Op:          protocol.DocMutationOpUpdateBlock,
		UpdateBlock: &protocol.DocMutationUpdateBlock{Block: updatedBlk},
	}}, "convert block "+blockID)
	st.bumpDoc(s)
	return true
}

func (st *notesViewState) applyInlineFormat(s *shell.Shell, blockID, format string) {
	cur := st.EditDraft.Get()
	if cur == "" {
		cur = "选中文本"
	}
	switch format {
	case "bold":
		st.EditDraft.Set("**" + cur + "**")
	case "italic":
		st.EditDraft.Set("*" + cur + "*")
	case "code":
		st.EditDraft.Set("`" + cur + "`")
	case "link":
		st.EditDraft.Set("[" + cur + "](https://vibevalley.dev)")
	case "suggest":
		st.mu.Lock()
		st.NextBlockSeq++
		sugID := fmt.Sprintf("sug-inline-%d", st.NextBlockSeq)
		st.Suggestions = append([]noteSuggestionItem{{
			ID:         sugID,
			Origin:     "human:" + sugID,
			Author:     "user",
			Path:       "structure/doc.json",
			BlockKey:   blockID,
			Summary:    "建议修订: " + nfTruncateRunes(cur, 24),
			BeforeText: cur,
			AfterText:  cur,
			Status:     "pending",
		}}, st.Suggestions...)
		st.LastStatusMsg = "已提交内联建议 " + sugID
		st.mu.Unlock()
		st.bumpChrome(s)
		return
	}
	noteID := st.SelectedNoteID.Get()
	st.updateLocalBlockDraftAndScheduleSave(s, noteID, blockID, st.EditDraft.Get())
	if !platform.IsAppRunning() && s != nil {
		s.Bump()
	}
}

func (st *notesViewState) insertInlineMention(s *shell.Shell, token string) {
	cur := st.EditDraft.Get()
	if stripped, ok := strings.CutSuffix(cur, "@"); ok {
		cur = stripped
	}
	if cur != "" && !strings.HasSuffix(cur, " ") {
		cur += " "
	}
	nextVal := cur + token + " "
	st.EditDraft.Set(nextVal)
	st.mu.Lock()
	st.MentionMenuOpen = false
	blockID := st.EditingBlockID
	st.LastStatusMsg = "已插入引用 " + token
	st.mu.Unlock()
	if blockID != "" {
		st.updateLocalBlockDraftAndScheduleSave(s, st.SelectedNoteID.Get(), blockID, nextVal)
	}
	st.bumpOverlay(s)
}
