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

	myui.Watch(st.newMenuSig.Get, func(open, _ bool) {
		st.mu.Lock()
		st.NewMenuOpen = open
		st.mu.Unlock()
	})
	myui.Watch(st.moreMenuSig.Get, func(open, _ bool) {
		st.mu.Lock()
		st.MoreMenuOpen = open
		st.mu.Unlock()
	})
	myui.Watch(st.backlinksSig.Get, func(open, _ bool) {
		st.mu.Lock()
		st.uxLocked().BacklinksOpen = open
		st.mu.Unlock()
	})
	myui.Watch(st.coverPickerSig.Get, func(open, _ bool) {
		st.mu.Lock()
		st.CoverPickerOpen = open
		st.mu.Unlock()
	})
	myui.Watch(st.rowPickerSig.Get, func(open, _ bool) {
		st.mu.Lock()
		st.BaseRowPickerOpen = open
		st.mu.Unlock()
	})
	myui.Watch(st.baseAddColSig.Get, func(open, _ bool) {
		st.mu.Lock()
		st.BaseAddColOpen = open
		st.mu.Unlock()
	})
	myui.Watch(st.wbTemplateSig.Get, func(open, _ bool) {
		st.mu.Lock()
		st.WBTemplateOpen = open
		st.mu.Unlock()
	})

	myui.Row().
		Label("notes-workbench").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			// Column 1: Left 240px warm Papertrails sidebar (mounted once so SearchField survives chromeRev refreshes!)
			renderNotesSidebar(p, s, st)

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
						st.mu.Lock()
						inlineSlash := st.EditingBlockID != "" && snap.activeTab == notesTabEditor
						st.mu.Unlock()
						if snap.slashMenuOpen && !inlineSlash {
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

func renderNotesBasePersistent(p design.Palette, s *shell.Shell, st *Page) {
	myui.DynamicOn(func() string {
		if st.docRev != nil {
			_ = st.docRev.Get()
		}
		snap := st.snapshotNotesDoc()
		st.mu.Lock()
		vk := st.BaseViewKind
		st.mu.Unlock()
		return snap.activeEntry.ID + "|" + string(vk)
	}, func(key string) {
		noteID, _, _ := strings.Cut(key, "|")
		renderNotesBaseView(p, s, st, noteID)
	})
}

func renderNotesTabBody(p design.Palette, s *shell.Shell, st *Page) {
	myui.DynamicOn(func() notesTab {
		if st.docRev != nil {
			_ = st.docRev.Get()
		}
		return st.snapshotNotesDoc().activeTab
	}, func(tab notesTab) {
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
			myui.Column().Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Padding(16), style.Background(p.Page)).Children(func() {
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
			renderNotesDocWithOutline(p, s, st)
		}
	})
}

func renderNotesSidebar(p design.Palette, s *shell.Shell, st *Page) {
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
			style.Width(240),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// Top header row (44px, windowDrag) + new menu + "全部最近" row
			myui.Dynamic(func() {
				trackChrome()
				st.scheduleNotesBootstrap(s)
				snap := st.snapshotNotesChrome()
				selectedID := snap.activeEntry.ID
				activeTab := snap.activeTab
				favOnly := snap.favOnly
				searchOpen := snap.searchOpen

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
							design.IconButton("sidebar", locales.NotesToggleSidebar(), false, p)
							design.Text(locales.NotesNotes(), design.RoleHeading, p, style.SingleLine(true))
						})
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							design.IconButton("search", locales.NotesSearchNotes(), searchOpen, p).
								OnClick(func() {
									st.mu.Lock()
									st.SearchOpen = !st.SearchOpen
									st.mu.Unlock()
									st.bump(s)
								})
							newBtn := design.ActionButtonWithIcon("add", locales.NotesNew(), design.ButtonPrimary, p).
								Label("notes-new-note").
								OnClick(func() {
									next := !st.newMenuSig.Peek()
									st.mu.Lock()
									st.NewMenuOpen = next
									st.mu.Unlock()
									st.newMenuSig.Set(next)
								})
							newPlace := myui.Placement{Side: myui.SideBottom, Align: style.End}
							design.Popover(newBtn, st.newMenuSig, design.PopoverOptions{Width: 196, Placement: &newPlace}, func() {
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
													style.Radius(design.DefaultRadii.MD),
													style.Hover(style.Background(p.Hover)),
													style.Cursor(style.CursorPointer),
												).
												OnClick(func() {
													st.newMenuSig.Set(false)
													st.createNoteRPC(s, "", cur.ty, cur.parent)
												}).
												Children(func() {
													design.Icon(cur.icon, 13, p.Muted)
													design.Text(cur.text, design.RoleMuted, p, style.TextColor(p.Ink), style.SingleLine(true))
												})
										}
									})
							}, p)
						})
					})

				// "全部最近" row + divider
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
								style.Radius(design.DefaultRadii.MD),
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
									design.Icon("catalog", 14, p.Muted)
									lbl := locales.NotesAllRecent()
									if favOnly && activeTab != notesTabLibrary {
										lbl = locales.NotesStarred()
									}
									design.Text(lbl, design.RoleBody, p, style.TextColor(p.Muted), style.SingleLine(true))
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
				myui.Box().Style(style.PaddingX(10), style.PaddingTop(6), style.NoShrink(true)).Children(func() {
					design.SearchFieldWithHint(st.SearchQuery, locales.NotesFilterNotes(), "", p).Style(style.Width(style.Percent(100)))
				})
			})

			// Collapsible 页面树 section header
			myui.Row().
				Style(
					style.Height(36),
					style.Padding(6, 12, 2, 15),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.NoShrink(true),
				).
				Children(func() {
					design.Text(locales.NotesPageTree(), design.RoleCaption, p, style.SingleLine(true))
					design.IconButton("add", locales.NotesNewPage(), false, p).
						Label("notes-tree-quick-add").
						OnClick(func() {
							st.createNoteRPC(s, "", protocol.NoteTypeDoc, "")
						})
				})

			// Scrollable tree rows
			myui.Column().
				Style(style.Grow(1), style.Overflow(style.Scroll), style.Padding(0, 8, 16, 8), style.Gap(2)).
				Children(func() {
					myui.Dynamic(func() {
						trackChrome()
						snap := st.snapshotNotesChrome()
						entries := snap.entries
						selectedID := snap.activeEntry.ID
						favOnly := snap.favOnly
						collapsed := snap.collapsed
						q := strings.ToLower(strings.TrimSpace(st.SearchQuery.Get()))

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

						visited := make(map[string]bool, len(entries))
						var renderBranch func(node noteEntry, depth int)
						renderBranch = func(node noteEntry, depth int) {
							if visited[node.ID] || depth > 6 {
								return
							}
							visited[node.ID] = true
							kids := childrenByParent[node.ID]
							isExpanded := !collapsed[node.ID]
							renderNoteTreeRow(p, s, st, node, depth, len(kids) > 0, isExpanded, node.ID == selectedID)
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

func renderNoteTreeRow(p design.Palette, s *shell.Shell, st *Page, entry noteEntry, depth int, hasKids, expanded, active bool) {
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
			inp.Style(style.Grow(1), style.Height(24), style.PaddingX(6), style.Radius(design.DefaultRadii.SM), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Accent), style.FontSize(12), style.TextColor(p.Ink)).AutoFocus(myui.FocusOptions{PreventScroll: true})
			inp.OnSubmit(func() { st.optimisticRenameNoteRPC(s, entry.ID, renameDraft.Get()) })
			design.CompactIconButton("check", locales.CommonSave(), design.CompactToneDefault, p).Label("note-tree-rename-confirm-" + entry.ID).OnClick(func() { st.optimisticRenameNoteRPC(s, entry.ID, renameDraft.Get()) })
			design.CompactIconButton("close", locales.CommonCancel(), design.CompactToneDefault, p).Label("note-tree-rename-cancel-" + entry.ID).OnClick(func() {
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
	rowEl := myui.ButtonBase().Label("note-tree-"+entry.ID).
		Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(28), style.PaddingLeft(padLeft), style.PaddingRight(6), style.Gap(4), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(design.DefaultRadii.MD), style.Background(bg), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
		OnClick(func() { st.selectAndLoadNoteRPC(s, entry) }).
		Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
				design.Icon(noteEntryIconName(entry), 13, fg)
				design.Ellipsis(entry.Title, design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.TextColor(fg))
			})
			if active {
				myui.Row().Style(style.Gap(2), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					design.CompactIconButton("edit", "重命名", design.CompactToneDefault, p).Label("note-tree-rename-" + entry.ID).OnClick(func() { st.beginRenameNote(s, entry) })
					design.CompactIconButton("folder", "移动目录", design.CompactToneDefault, p).Label("note-tree-move-" + entry.ID).OnClick(func() {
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
					design.CompactIconButton("delete", locales.CommonDelete(), design.CompactToneDanger, p).Label("note-tree-delete-" + entry.ID).OnClick(func() { st.softDeleteNoteRPC(s, entry) })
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
					Children(func() { design.Icon(chevIcon, 11, p.Faint) })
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
		myui.Column().Label("note-tree-move-picker-"+entry.ID).Style(style.Padding(6), style.Gap(3), style.MarginLeft(padLeft), style.Radius(design.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
			rootLbl := "移至根目录"
			if notesIsEn(s) {
				rootLbl = "Move to root"
			}
			design.ActionButton(rootLbl, design.ButtonGhost, p).Label("note-tree-move-target-root").OnClick(func() { st.optimisticMoveNoteRPC(s, entry.ID, "") })
			for _, cand := range entriesCopy {
				c := cand
				if c.ID == entry.ID || c.ParentID != "" {
					continue
				}
				design.ActionButton(nfTruncateRunes(c.Title, 14), design.ButtonGhost, p).Label("note-tree-move-target-" + c.ID).OnClick(func() { st.optimisticMoveNoteRPC(s, entry.ID, c.ID) })
			}
		})
	}
}

func renderNotesTopBar(p design.Palette, s *shell.Shell, st *Page, activeEntry noteEntry, activeTab notesTab, activeVersion int64, pendingCount int) {
	st.mu.Lock()
	ux := st.uxLocked()
	outlineHidden := ux.OutlineHidden
	railTab := ux.RailTab
	openComments := st.openCommentCountLocked(activeEntry.ID)
	peers := st.mergedBlockPresencesLocked(s, activeEntry.ID, st.DocBlocks)
	saveErr, savedSeq, isDirty, saving := st.docSave.LastErr, st.docSave.SavedSeq, st.docSave.Dirty(), st.docSave.Saving()
	st.mu.Unlock()
	backlinks := st.resolveNoteBacklinks(s, activeEntry.ID, activeEntry.Title)

	myui.Row().Label("notes-doc-topbar").DragWindow().Style(style.Width(style.Percent(100)), style.Height(44), style.PaddingX(16), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Background(p.Page), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line), style.NoShrink(true)).Children(func() {
		// #018 High-frequency items 1 & 2: Title + Save Status (with version history trigger)
		myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
			topIcon := noteEntryIconName(activeEntry)
			if activeTab == notesTabWhiteboard {
				topIcon = "idea"
			}
			design.Icon(topIcon, 15, p.Muted)
			if activeEntry.Example {
				design.Tag(locales.NotesDemo(), design.TagToneNeutral, p)
			}
			design.Text(nfTruncateRunes(activeEntry.Title, 32), design.RoleBody, p, style.SingleLine(true))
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
			myui.ButtonBase().Label("notes-history-trigger").Style(style.Direction(style.Horizontal), style.Height(22), style.PaddingX(6), style.Align(style.Center), style.Radius(design.DefaultRadii.SM), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)), style.NoShrink(true)).
				OnClick(func() { st.loadHistoryRPC(s, activeEntry.ID) }).
				Children(func() {
					design.Text(statusTxt, design.RoleCaption, p, style.TextColor(statusColor), style.SingleLine(true))
				})
		})

		// #018 High-frequency items 3 & 4: Outline toggle + Share Card + More menu (+ #095 backlinks pill)
		myui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			if activeTab != notesTabEditor && activeTab != notesTabWhiteboard {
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
					st.bump(s)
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
					OnClick(func() {
						st.mu.Lock()
						st.uxLocked().OutlineHidden = false
						st.uxLocked().RailTab = bizblock.CommentRailTabSuggestions
						st.mu.Unlock()
						bumpSignal(st.outlineRev)
						bumpSignal(st.overlayRev)
						st.bumpChrome(s)
					}).
					Children(func() {
						design.Icon("edit", 11.5, p.WarnInk)
						myui.Textf("%s (%d)", locales.NotesSuggestions(), pendingCount).Style(design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightRegular), style.TextColor(p.WarnInk), style.SingleLine(true), style.FontFeatures("tnum"))
					})
			}
			if activeTab == notesTabEditor {
				commentActive := !outlineHidden && railTab == bizblock.CommentRailTabComments
				if openComments > 0 {
					myui.ButtonBase().Label("notes-comments-toggle").
						Tooltip(locales.NotesComments()).
						Style(style.Direction(style.Horizontal), style.Height(24), style.PaddingX(7), style.Gap(4), style.Align(style.Center), style.Radius(design.DefaultRadii.MD), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer), style.NoShrink(true)).
						OnClick(func() {
							st.mu.Lock()
							u := st.uxLocked()
							if !u.OutlineHidden && u.RailTab == bizblock.CommentRailTabComments {
								u.OutlineHidden = true
							} else {
								u.OutlineHidden = false
								u.RailTab = bizblock.CommentRailTabComments
							}
							st.mu.Unlock()
							st.bump(s)
						}).
						Children(func() {
							design.Icon("chat", 12, p.Ink)
							design.Text(fmt.Sprintf("%d", openComments), design.RoleCaption, p, style.TextColor(p.Ink), style.FontFeatures("tnum"))
						})
				} else {
					design.IconButton("chat", locales.NotesComments(), commentActive, p).Label("notes-comments-toggle").OnClick(func() {
						st.mu.Lock()
						u := st.uxLocked()
						if !u.OutlineHidden && u.RailTab == bizblock.CommentRailTabComments {
							u.OutlineHidden = true
						} else {
							u.OutlineHidden = false
							u.RailTab = bizblock.CommentRailTabComments
						}
						st.mu.Unlock()
						st.bump(s)
					})
				}
				design.IconButton("indent", locales.NotesOutline(), !outlineHidden, p).Label("notes-outline-toggle").OnClick(func() {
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
			design.IconButton("open", shareTip, false, p).Label("notes-share-card-btn").OnClick(func() {
				st.openNotesShareCardStudio(s, activeEntry.Title, st.activeNoteExcerpt())
			})
			moreBtn := design.IconButton("more", locales.CommonMoreActions(), false, p).Label("notes-more-menu").OnClick(func() {
				next := !st.moreMenuSig.Peek()
				st.mu.Lock()
				st.MoreMenuOpen = next
				st.uxLocked().BacklinksOpen = false
				st.mu.Unlock()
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
	// Quiet floating suggestion review card at bottom of doc.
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
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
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
							st.resolveSuggestionRPC(s, st.SelectedNoteID.Get(), sug.ID, false)
						}).
						Children(func() {
							design.Text(locales.NotesWithdraw(), design.RoleMuted, p, style.SingleLine(true))
						})
					design.ActionButton(locales.NotesAccept(), design.ButtonPrimary, p).Label("suggestion-accept-" + sug.ID).OnClick(func() {
						st.resolveSuggestionRPC(s, st.SelectedNoteID.Get(), sug.ID, true)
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
