package notes

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizblock "vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// Render renders the 3-column Papertrails /notes workbench.
func (st *Page) Render(s *shell.Shell) {
	if st == nil || s == nil {
		return
	}
	p := s.Env.Palette
	st.ensureSignalsInitialized()
	st.scheduleNotesBootstrap(s)

	myui.DynamicOn(func() bool { _ = st.docRev.Get(); st.mu.Lock(); defer st.mu.Unlock(); return st.uxLocked().PresentMode }, func(present bool) {
		if present {
			myui.Dynamic(func() {
				_ = st.docRev.Get()
				snap := st.snapshotNotesDoc()
				st.mu.Lock()
				blocks := cloneDocBlocksSlice(st.DocBlocks)
				st.mu.Unlock()
				renderNotesPresentView(p, s, st, snap.activeEntry, blocks)
			})
			return
		}
		renderNotesWorkbench(p, s, st)
	})
}
func renderNotesWorkbench(p design.Palette, s *shell.Shell, st *Page) {
	workbench := myui.Row()
	panels := st.notesPanels(workbench.Size())
	workbench.
		Label("notes-workbench").
		Style(style.Grow(1), style.MinWidth(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			renderNotesNavigation(p, s, st, panels)

			// Columns 2 + 3: Top 44px document bar + content canvas & optional drawers/popovers
			myui.Column().
				Label("notes-main-pane").
				Style(style.Grow(1), style.MinWidth(0), style.Height(style.Percent(100)), style.Background(p.Page)).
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
						if snap.activeEntry.ID == "" && snap.activeTab == notesTabEditor {
							return
						}
						switch snap.activeTab {
						case notesTabLibrary:
							renderNotesLibraryTopBar(p, s, st)
						case notesTabMedia:
							renderNotesMediaTopBar(p, s, st, snap.activeEntry, snap.activeVersion)
						default:
							renderNotesTopBar(p, s, st, snap.activeEntry, snap.activeTab, snap.activeVersion, len(snap.pendingSugs), panels.Get().drawerReplacesRail)
						}
						if snap.slashMenuOpen && snap.activeTab != notesTabEditor {
							renderNotesSlashMenu(p, s, st, snap.activeEntry)
						}
						if snap.unfurlOpen {
							renderNotesUnfurlBar(p, s, st, snap.activeEntry)
						}
						if snap.assetPanelOpen {
							renderNotesAssetDrawer(p, s, st, snap.activeEntry)
						}
						st.renderNotice(p, s, snap.activeEntry.ID)
					})

					// Main body + optional right drawer (Revisions History / Directory Files)
					myui.Row().Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100))).Children(func() {
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Height(style.Percent(100))).Children(func() {
							renderNotesTabBody(p, s, st, panels)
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

func renderNotesBasePersistent(p design.Palette, s *shell.Shell, st *Page) {
	myui.DynamicOn(func() string {
		if st.docRev != nil {
			_ = st.docRev.Get()
		}
		snap := st.snapshotNotesDoc()
		st.mu.Lock()
		vk := st.BaseViewKind
		loaded := st.activeBaseDocLocked(snap.activeEntry.ID) != nil
		st.mu.Unlock()
		return fmt.Sprintf("%s|%s|%t", snap.activeEntry.ID, vk, loaded)
	}, func(key string) {
		noteID, _, _ := strings.Cut(key, "|")
		renderNotesBaseView(p, s, st, noteID)
	})
}

func renderNotesTabBody(p design.Palette, s *shell.Shell, st *Page, panels myui.Reader[notesPanelLayout]) {
	myui.DynamicOn(func() notesTab {
		if st.docRev != nil {
			_ = st.docRev.Get()
		}
		snap := st.snapshotNotesDoc()
		if snap.activeEntry.ID == "" && snap.activeTab == notesTabEditor {
			return notesTab("empty")
		}
		return snap.activeTab
	}, func(tab notesTab) {
		if tab == notesTab("empty") {
			myui.Column().Label("notes-empty").Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(12)).Children(func() {
				design.Text(locales.NotesNoPages(), design.RoleHeading, p)
				design.ActionButtonWithIcon("add", locales.NotesNewDoc(), design.ButtonPrimary, p).OnClick(func() { st.NewDocument(s) })
			})
			return
		}
		if tab == notesTabMarkdown {
			s.PersistentScroll(p, "notes:markdown", func() {
				if st.docRev != nil {
					_ = st.docRev.Get()
				}
				renderNotesMarkdownPane(p, s, st, st.snapshotNotesDoc().mdSource)
			})
			return
		}
		if tab == notesTabBase {
			myui.Column().Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Padding(12), style.Background(p.Page)).Children(func() {
				renderNotesBasePersistent(p, s, st)
			})
			return
		}
		switch tab {
		case notesTabWhiteboard, notesTabChart, notesTabMotion, notesTabLibrary, notesTabMedia:
			myui.Dynamic(func() {
				if st.docRev != nil {
					_ = st.docRev.Get()
				}
				snap := st.snapshotNotesDoc()
				switch tab {
				case notesTabWhiteboard:
					myui.Column().Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).Children(func() { renderNotesWhiteboardView(p, s, st) })
				case notesTabChart:
					renderNotesChartPane(p, s, snap.chartSpec)
				case notesTabMotion:
					renderNotesMotionPane(p, s, st, snap.motionProject, snap.motionTime, snap.motionPlaying)
				case notesTabLibrary:
					renderNotesLibraryGallery(p, s, st, snap.entries)
				case notesTabMedia:
					renderNotesMediaView(p, s, st, snap.activeEntry)
				}
			})
		default:
			renderNotesDocWithOutline(p, s, st, panels)
		}
	})
}

const (
	notesTreeWidth      = 240
	notesTreeStripWidth = 40
	notesCommentWidth   = 300
	notesHistoryWidth   = 300
	notesFilesWidth     = 320
)

type notesPanelLayout struct {
	collapseTree, drawerReplacesRail bool
}

// Preserve the reader before showing a second or third side panel. Derive
// visibility from the workbench, so resizing never rewrites the user's rail tab.
func (st *Page) notesPanels(size myui.Reader[myui.Size]) myui.Reader[notesPanelLayout] {
	window := myui.Current().Size()
	return myui.NewMemo(func() notesPanelLayout {
		w := size.Get().Width
		if w == 0 {
			w = window.Get().Width
		}
		_ = st.chromeRev.Get()
		_ = st.outlineRev.Get()
		_ = st.docRev.Get()
		st.mu.Lock()
		defer st.mu.Unlock()
		var drawer float32
		if st.FilesDrawerOpen {
			drawer = notesFilesWidth
		} else if st.HistoryOpen {
			drawer = notesHistoryWidth
		}
		const reader = 440
		right := drawer
		replace := drawer > 0
		if !replace && st.ActiveTab == notesTabEditor && !st.uxLocked().OutlineHidden {
			right += notesCommentWidth
		}
		return notesPanelLayout{collapseTree: right > 0 && w < notesTreeWidth+reader+right, drawerReplacesRail: replace}
	})
}

func renderNotesNavigation(p design.Palette, s *shell.Shell, st *Page, panels myui.Reader[notesPanelLayout]) {
	collapsed := myui.NewSignal(false)
	myui.Show(func() bool { return collapsed.Get() || panels.Get().collapseTree }, func() {
		myui.Column().Style(
			style.Width(notesTreeStripWidth), style.Height(style.Percent(100)), style.NoShrink(true),
			style.PaddingY(8), style.Align(style.Center), style.Background(p.Side),
			style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.Line),
		).Children(func() {
			design.IconButton("sidebar", locales.NotesPageTree(), false, p).Label("notes-expand-sidebar").OnClick(func() {
				if panels.Peek().collapseTree {
					st.mu.Lock()
					st.dismissNoteDrawersLocked()
					st.uxLocked().OutlineHidden = true
					st.mu.Unlock()
					st.markViewDirty(s)
				}
				collapsed.Set(false)
			})
		})
	}, func() {
		renderNotesSidebar(p, s, st, func() { collapsed.Set(true) })
	})
}

func renderNotesSidebar(p design.Palette, s *shell.Shell, st *Page, collapse func()) {
	trackChrome := func() {
		if st.chromeRev != nil {
			_ = st.chromeRev.Get()
		}
		if s != nil && s.Rev != nil {
			_ = s.Rev.Get()
		}
	}

	myui.Column().
		Label("notes-pagetree-sidebar").
		Style(
			style.Width(notesTreeWidth),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// Top header row (44px, windowDrag) + new menu
			myui.Dynamic(func() {
				trackChrome()
				st.scheduleNotesBootstrap(s)
				snap := st.snapshotNotesChrome()
				selectedID := snap.activeEntry.ID
				searchOpen := snap.searchOpen

				myui.Row().
					DragWindow().
					Style(
						style.Height(44),
						style.PaddingX(8),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
						style.NoShrink(true),
					).
					Children(func() {
						myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
							design.IconButton("sidebar", locales.NotesToggleSidebar(), false, p).OnClick(collapse)
							design.Text(locales.NotesNotes(), design.RoleHeading, p, style.SingleLine(true))
						})
						myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
							design.IconButton("search", locales.NotesSearchNotes(), searchOpen, p).
								OnClick(func() {
									if !searchOpen {
										st.commitEditDraftIfDirty(s, st.SelectedNoteID.Peek(), true)
									} else {
										st.SearchQuery.Set("")
									}
									st.mu.Lock()
									st.SearchOpen = !searchOpen
									st.mu.Unlock()
									st.markViewDirty(s)
								})
							newBtn := design.ActionButtonWithIcon("add", locales.NotesNew(), design.ButtonPrimary, p).
								Label("notes-new-note").
								OnClick(func() {
									st.newMenuSig.Set(!st.newMenuSig.Peek())
								})
							newPlace := myui.Placement{Side: myui.SideBottom, Align: style.End}
							design.Popover(newBtn, st.newMenuSig, design.PopoverOptions{Width: 236, Placement: &newPlace}, func() {
								myui.Column().
									Label("notes-new-menu").
									Style(style.Width(style.Percent(100)), style.Gap(2)).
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
											if cur.label == "notes-new-subpage" {
												if snap.activeEntry.ID == "" {
													continue
												}
												design.Divider(p)
												cur.text += " · " + snap.activeEntry.Title
											}
											myui.ButtonBase().
												Label(cur.label).
												Style(
													style.Direction(style.Horizontal),
													style.Width(style.Percent(100)),
													style.Height(28),
													style.PaddingX(8),
													style.Gap(8),
													style.Align(style.Center),
													style.Justify(style.Start),
													style.Radius(design.DefaultRadii.MD),
													style.Hover(style.Background(p.Hover)),
													style.Cursor(style.CursorPointer),
												).
												OnClick(func() {
													st.newMenuSig.Set(false)
													st.createNote(s, "", cur.ty, cur.parent)
												}).
												Children(func() {
													design.Icon(cur.icon, 14, p.Muted)
													design.Ellipsis(cur.text, design.RoleBody, p, style.MinWidth(0), style.Grow(1))
												})
										}
									})
							}, p)
						})
					})

			})
			// Saving a draft on blur refreshes chrome between pointer down and up.
			// Preserve these targets unless the filter or active view actually changed.
			type filters struct{ library, favorites bool }
			myui.DynamicOn(func() filters {
				trackChrome()
				st.mu.Lock()
				defer st.mu.Unlock()
				return filters{st.ActiveTab == notesTabLibrary, st.FavoritesOnly}
			}, func(selected filters) {
				myui.Column().
					Style(
						style.Padding(8, 8, 0, 8),
						style.Gap(6),
						style.NoShrink(true),
					).
					Children(func() {
						myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
							rowBg := style.Transparent
							if selected.library {
								rowBg = p.Selected
							}
							myui.ButtonBase().Label("notes-all-recent").
								Style(style.Direction(style.Horizontal), style.Grow(1), style.Height(28), style.Justify(style.Start), style.PaddingX(8), style.Gap(6), style.Align(style.Center), style.Radius(design.DefaultRadii.MD), style.Background(rowBg), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
								OnClick(func() { st.OpenLibrary(s) }).
								Children(func() {
									design.Icon("catalog", 14, p.Muted)
									design.Text(locales.NotesAllRecent(), design.RoleBody, p, style.SingleLine(true))
								})
							design.IconButton("star", locales.NotesStarred(), selected.favorites, p).Label("notes-filter-favorites").OnClick(func() {
								st.mu.Lock()
								st.FavoritesOnly = !st.FavoritesOnly
								st.mu.Unlock()
								st.markViewDirty(s)
							})
						})
						myui.Box().Style(style.Width(style.Percent(100)), style.Height(1), style.Background(p.Line))
					})
			})

			// Inline search bar when opened (mounted in myui.Show so SearchField survives updates)
			myui.Show(func() bool {
				trackChrome()
				q := strings.ToLower(strings.TrimSpace(st.SearchQuery.Get()))
				st.mu.Lock()
				open := st.SearchOpen
				st.mu.Unlock()
				return open || q != ""
			}, func() {
				myui.Box().Style(style.PaddingX(8), style.PaddingTop(8), style.NoShrink(true)).Children(func() {
					design.SearchFieldWithOptions(st.SearchQuery, design.SearchFieldOptions{Placeholder: locales.NotesFilterNotes(), AutoFocus: true, OnTextKey: func(k myui.TextKey) bool {
						if k.Key != myui.KeyEscape {
							return false
						}
						st.SearchQuery.Set("")
						st.mu.Lock()
						st.SearchOpen = false
						st.mu.Unlock()
						st.bumpChrome(s)
						return true
					}}, p).Style(style.Width(style.Percent(100)))
				})
			})

			// Collapsible 页面树 section header
			myui.Row().
				Style(
					style.Height(32),
					style.Padding(4, 8, 0, 16),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.NoShrink(true),
				).
				Children(func() {
					design.Text(locales.NotesPageTree(), design.RoleCaption, p, style.SingleLine(true))
					design.IconButton("add", locales.NotesNewPage(), false, p).
						Label("notes-tree-quick-add").
						OnClick(func() {
							st.createNote(s, "", protocol.NoteTypeDoc, "")
						})
				})

			// Scrollable tree rows
			myui.Column().
				TrackScroll(s.ScrollState("notes:sidebar")).
				Style(style.Grow(1), style.Overflow(style.Scroll), style.Padding(0, 8, 16, 8), style.Gap(2)).
				Children(func() {
					var snap notesChromeSnap
					myui.DynamicOn(func() string {
						trackChrome()
						snap = st.snapshotNotesChrome()
						st.mu.Lock()
						defer st.mu.Unlock()
						var key strings.Builder
						ux := st.uxLocked()
						q := st.SearchQuery.Get()
						fmt.Fprintf(&key, "%q/%q/%q/%t/%t/%q", st.SelectedNoteID.Peek(), ux.RenamingNoteID, ux.MovingNoteID, st.ActiveTab == notesTabLibrary, st.FavoritesOnly, q)
						for _, e := range st.Entries {
							fmt.Fprintf(&key, "/%q/%q/%q/%q/%t/%t", e.ID, e.ParentID, e.Title, noteEntryIconName(e), e.Favorite, st.TreeCollapsed[e.ID])
						}
						if q != "" {
							fmt.Fprintf(&key, "/%d", st.chromeRev.Peek())
						}
						return key.String()
					}, func(_ string) {

						entries := snap.entries
						selectedID := snap.activeEntry.ID
						favOnly := snap.favOnly
						collapsed := snap.collapsed
						q := strings.ToLower(strings.TrimSpace(st.SearchQuery.Peek()))

						childrenByParent := make(map[string][]noteEntry)
						var roots []noteEntry
						for _, e := range entries {
							if favOnly && !e.Favorite {
								continue
							}
							text := e.Title
							if e.Preview != nil && e.Preview.Doc != nil {
								text += " " + e.Preview.Doc.Excerpt
							}
							if q != "" && e.ID == selectedID {
								st.mu.Lock()
								var body strings.Builder
								for _, blk := range st.DocBlocks {
									body.WriteByte(' ')
									body.WriteString(docBlockPlainText(blk))
								}
								text += body.String()
								st.mu.Unlock()
							}
							if q != "" && !strings.Contains(strings.ToLower(text), q) {
								continue
							}
							if q != "" || favOnly || e.ParentID == "" {
								roots = append(roots, e)
							} else {
								childrenByParent[e.ParentID] = append(childrenByParent[e.ParentID], e)
							}
						}

						if (q != "" || favOnly) && len(roots) == 0 {
							design.Text(locales.NotesNoPagesFound(), design.RoleMuted, p, style.Padding(8))
						}
						visited := make(map[string]bool, len(entries))
						var renderBranch func(node noteEntry, depth int)
						renderBranch = func(node noteEntry, depth int) {
							if visited[node.ID] {
								return
							}
							visited[node.ID] = true
							kids := childrenByParent[node.ID]
							isExpanded := !collapsed[node.ID]
							renderNoteTreeRow(p, s, st, node, depth, len(kids) > 0, isExpanded, node.ID == selectedID && snap.activeTab != notesTabLibrary)
							if len(kids) > 0 && isExpanded {
								for _, kid := range kids {
									renderBranch(kid, depth+1)
								}
							}
						}
						for _, root := range roots {
							renderBranch(root, 0)
						}
					})
				})
		})
}

func renderNotesTopBar(p design.Palette, s *shell.Shell, st *Page, activeEntry noteEntry, activeTab notesTab, activeVersion int64, pendingCount int, drawerReplacesRail bool) {
	st.mu.Lock()
	ux := st.uxLocked()
	outlineHidden := ux.OutlineHidden || drawerReplacesRail
	railTab := ux.RailTab
	var source noteEntry
	if st.embedTarget == activeEntry.ID {
		for _, e := range st.Entries {
			if e.ID == st.embedSource {
				source = e
				break
			}
		}
	}
	openComments := st.openCommentCountLocked(activeEntry.ID)
	peers := st.documentPresencesLocked(activeEntry.ID, st.DocBlocks)
	saveErr, savedSeq, isDirty, saving := st.docSave.LastErr, st.docSave.SavedSeq, st.docSave.Dirty(), st.docSave.Saving()
	st.mu.Unlock()
	backlinks := st.resolveNoteBacklinks(s, activeEntry.ID, activeEntry.Title)

	setRail := func(tab bizblock.CommentRailTab, hide bool) {
		st.mu.Lock()
		if drawerReplacesRail {
			st.dismissNoteDrawersLocked()
		}
		ux := st.uxLocked()
		ux.OutlineHidden, ux.RailTab = hide, tab
		st.mu.Unlock()
		bumpSignal(st.outlineRev)
		bumpSignal(st.overlayRev)
		st.bumpChrome(s)
	}

	myui.Row().Label("notes-doc-topbar").DragWindow().Style(style.Width(style.Percent(100)), style.Height(44), style.PaddingX(12), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Background(p.Page), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line), style.NoShrink(true)).Children(func() {
		// #018 High-frequency items 1 & 2: Title + Save Status (with version history trigger)
		myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
			if source.ID != "" {
				design.ActionButton(locales.NotesReturnDoc(), design.ButtonSecondary, p).Label("notes-return-doc").OnClick(func() { st.selectAndLoadNote(s, source) })
			}
			topIcon := noteEntryIconName(activeEntry)
			if activeTab == notesTabWhiteboard {
				topIcon = "idea"
			}
			if activeEntry.ParentID != "" {
				st.mu.Lock()
				var parent noteEntry
				for _, entry := range st.Entries {
					if entry.ID == activeEntry.ParentID {
						parent = entry
						break
					}
				}
				st.mu.Unlock()
				if parent.ID != "" {
					design.ActionButton(nfTruncateRunes(parent.Title, 16)+" /", design.ButtonGhost, p).Label("notes-parent").OnClick(func() { st.selectAndLoadNote(s, parent) })
				}
			}
			design.Icon(topIcon, 14, p.Muted)
			if activeEntry.Example {
				design.Tag(locales.NotesDemo(), design.TagToneNeutral, p)
			}
			design.Ellipsis(activeEntry.Title, design.RoleBody, p, style.MinWidth(0))
			verLabel := locales.NotesVersionLabel(int(activeVersion))
			statusTxt, statusColor := verLabel, p.Muted
			if activeTab != notesTabEditor {
				saveErr, isDirty, saving = "", false, false
			}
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
			myui.ButtonBase().Label("notes-history-trigger").Tooltip(statusTxt).Style(style.Direction(style.Horizontal), style.Height(28), style.PaddingX(6), style.Align(style.Center), style.Radius(design.DefaultRadii.SM), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)), style.NoShrink(true)).
				OnClick(func() { st.loadHistory(s, activeEntry.ID) }).
				Children(func() {
					design.Text(statusTxt, design.RoleCaption, p, style.TextColor(statusColor), style.SingleLine(true))
				})
		})

		// #018 High-frequency items 3 & 4: Outline toggle + Share Card + More menu (+ #095 backlinks pill)
		myui.Row().Style(style.Gap(4), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			st.mu.Lock()
			live := st.ServerSynced
			st.mu.Unlock()
			if live && activeTab == notesTabMarkdown {
				design.ActionButton(locales.NotesDoc(), design.ButtonSecondary, p).Label("notes-tab-editor").OnClick(func() { st.mu.Lock(); st.ActiveTab = notesTabEditor; st.mu.Unlock(); st.markViewDirty(s) })
			}
			if !live && activeTab != notesTabEditor && activeTab != notesTabWhiteboard {
				design.SegmentedControl([]design.SegmentedOption{
					{ID: string(notesTabEditor), TestLabel: "notes-tab-editor", Label: locales.NotesDoc()},
					{ID: string(notesTabBase), TestLabel: "notes-tab-base", Label: "Base"},
					{ID: string(notesTabWhiteboard), TestLabel: "notes-tab-whiteboard", Label: locales.NotesCanvas()},
					{ID: string(notesTabChart), TestLabel: "notes-tab-chart", Label: locales.NotesChart()},
					{ID: string(notesTabMarkdown), TestLabel: "notes-tab-markdown", Label: "MD"},
					{ID: string(notesTabMotion), TestLabel: "notes-tab-motion", Label: "Motion"},
				}, string(activeTab), func(id string) {
					st.mu.Lock()
					st.ActiveTab = notesTab(id)
					st.mu.Unlock()
					st.markViewDirty(s)
				}, p)
			}
			if len(peers) > 0 && activeTab == notesTabEditor {
				bizblock.PresenceStrip(p, peers, func(peer bizblock.BlockPresence) {
					if peer.BlockID != "" {
						st.scrollToDocBlock(peer.BlockID)
					}
				})
			}
			if len(backlinks) > 0 {
				renderNotesBacklinksPill(p, s, st, backlinks)
			}
			if pendingCount > 0 && activeTab != notesTabWhiteboard {
				myui.ButtonBase().Label("notes-suggestion-pill").
					Style(style.Direction(style.Horizontal), style.Height(24), style.PaddingX(8), style.Gap(5), style.Align(style.Center), style.Radius(design.DefaultRadii.MD), style.Background(p.WarnSoft), style.BorderWidth(1), style.BorderColor(p.Wheat.Alpha(0.45)), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer), style.NoShrink(true)).
					OnClick(func() { setRail(bizblock.CommentRailTabSuggestions, false) }).
					Children(func() {
						design.Icon("edit", 11.5, p.WarnInk)
						myui.Textf("%s (%d)", locales.NotesSuggestions(), pendingCount).Style(design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightRegular), style.TextColor(p.WarnInk), style.SingleLine(true), style.FontFeatures("tnum"))
					})
			}
			if activeTab == notesTabEditor {
				commentActive := !outlineHidden && railTab == bizblock.CommentRailTabComments
				toggleComments := func() { setRail(bizblock.CommentRailTabComments, commentActive) }
				if openComments > 0 {
					myui.ButtonBase().Label("notes-comments-toggle").
						Tooltip(locales.NotesComments()).
						Style(style.Direction(style.Horizontal), style.Height(24), style.PaddingX(7), style.Gap(4), style.Align(style.Center), style.Radius(design.DefaultRadii.MD), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer), style.NoShrink(true)).
						OnClick(toggleComments).
						Children(func() {
							design.Icon("chat", 12, p.Ink)
							design.Text(fmt.Sprintf("%d", openComments), design.RoleCaption, p, style.TextColor(p.Ink), style.FontFeatures("tnum"))
						})
				} else {
					design.IconButton("chat", locales.NotesComments(), commentActive, p).Label("notes-comments-toggle").OnClick(toggleComments)
				}
				design.IconButton("toc", locales.NotesOutline(), !outlineHidden && (railTab == "" || railTab == bizblock.CommentRailTabOutline), p).Label("notes-outline-toggle").OnClick(func() {
					setRail(bizblock.CommentRailTabOutline, !outlineHidden && (railTab == bizblock.CommentRailTabOutline || railTab == ""))
				})
			}
			shareTip := "生成分享卡片"
			if notesIsEn(s) {
				shareTip = "Share Card"
			}
			design.IconButton("share", shareTip, false, p).Label("notes-share-card-btn").OnClick(func() {
				st.openNotesShareCardStudio(s, activeEntry.Title, st.activeNoteExcerpt())
			})
			moreBtn := design.IconButton("more", locales.CommonMoreActions(), false, p).Label("notes-more-menu").OnClick(func() {
				next := !st.moreMenuSig.Peek()
				st.backlinksSig.Set(false)
				st.moreMenuSig.Set(next)
			})
			endPlace := myui.Placement{Side: myui.SideBottom, Align: style.End}
			design.Popover(moreBtn, st.moreMenuSig, design.PopoverOptions{Width: 320, Placement: &endPlace}, func() {
				renderNotesMorePopover(p, s, st, activeEntry)
			}, p)
			design.Popover(moreBtn, st.coverPickerSig, design.PopoverOptions{Width: 360, Placement: &endPlace}, func() {
				renderNotesCoverPicker(p, s, st, activeEntry)
			}, p)
		})
	})
}

func renderNotesSuggestionCard(
	p design.Palette,
	s *shell.Shell,
	st *Page,
	sug noteSuggestionItem,
) {
	// Keep review controls beside the label or wrap them together on narrow documents.
	myui.Column().
		Label("note-suggestion-"+sug.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12, 16, 12, 16),
			style.Gap(6),
			style.Radius(design.DefaultRadii.XL),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 16, Color: p.Float}),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Wrap(true), style.Gap(6)).Children(func() {
				myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					design.Icon("diff", 13, p.Muted)
					design.Text(locales.NotesYourSuggestion(), design.RoleMuted, p, style.TextColor(p.Ink), style.SingleLine(true))
				})
				myui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					myui.ButtonBase().
						Label("suggestion-reject-"+sug.ID).
						Style(
							style.Height(24),
							style.PaddingX(8),
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Radius(design.DefaultRadii.MD),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							st.resolveSuggestion(s, st.SelectedNoteID.Get(), sug.ID, false)
						}).
						Children(func() {
							design.Text(locales.NotesWithdraw(), design.RoleMuted, p, style.SingleLine(true))
						})
					design.ActionButton(locales.NotesAccept(), design.ButtonPrimary, p).Label("suggestion-accept-" + sug.ID).OnClick(func() {
						st.resolveSuggestion(s, st.SelectedNoteID.Get(), sug.ID, true)
					})
				})
			})
			sugSummary := strings.TrimSpace(sug.Summary)
			if sugSummary == "" {
				sugSummary = locales.NotesFormatOrWhitespaceOnly()
			}
			design.Text(sugSummary, design.RoleMuted, p)
		})
}
