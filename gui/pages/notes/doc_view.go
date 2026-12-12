package notes

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizblock "vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func renderNotesDocWithOutline(
	p design.Palette,
	s *shell.Shell,
	st *Page,
) {
	resolveOutline := func(activeEntry noteEntry, loadedCustomDoc, serverSynced bool, docBlocks []protocol.DocBlock) []noteOutlineItem {
		if loadedCustomDoc || serverSynced {
			var outline []noteOutlineItem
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
			return outline
		}
		return []noteOutlineItem{
			{ID: "sec-overview", Title: "研发与人事协同总纲：网关高可用改造与 Q4 入职规范", Level: 0},
			{ID: "sec-sla", Title: "工程指标基线与人事服务 SLA", Level: 1},
			{ID: "sec-eng", Title: "研发侧 · 网关与控制台", Level: 2},
			{ID: "sec-hr", Title: "人事行政 · 招聘与后勤", Level: 2},
			{ID: "sec-metrics", Title: "实时效能指标、图表、内嵌协同台账与关联工单", Level: 1},
		}
	}

	makeBeginEdit := func(activeEntry noteEntry) func(blockID, initialText string) {
		return func(blockID, initialText string) {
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
			st.docSave.ResetClean(false)
			st.mu.Unlock()
			st.emitPresenceAsync(s, activeEntry.ID, blockID, "editing")
			st.bumpBlock(s, prevEdit, blockID)
		}
	}

	makeFocusOrAppendTail := func(activeEntry noteEntry, beginEditBlock func(blockID, initialText string)) func() {
		return func() {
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
				st.docSave.ResetClean(false)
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
			st.docSave.ResetClean(false)
			st.mu.Unlock()
			st.EditDraft.Set("")
			_ = afterPtr
			st.commitDocBlocksMutationRPC(s, activeEntry.ID, prev, next, "append prose block", platform.IsAppRunning())
			st.bumpDoc(s)
		}
	}

	type docBodyModeKey struct {
		noteID      string
		custom      bool
		hasBlocks   bool
		presentMode bool
	}

	// Keep the scroll container permanently mounted outside myui.Dynamic so
	// toggling a checkbox or editing a block never resets scroll or flickers the page.
	myui.Box().
		Label("notes-editor-pane").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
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
						// Cover banner subscribes ONLY to coverRev (never rebuilt on block edits or checkbox clicks).
						myui.Dynamic(func() {
							if st.coverRev != nil {
								_ = st.coverRev.Get()
							}
							st.mu.Lock()
							coverPreset := st.CoverPreset
							coverCleared := st.CoverCleared
							coverCustom := st.CoverCustom
							st.mu.Unlock()
							renderNotesDocCoverBanner(p, s, st, coverPreset, coverCleared, coverCustom)
						})

						// Document body switches structurally only when note/mode/empty/present changes.
						myui.DynamicOn(func() docBodyModeKey {
							if st.docRev != nil {
								_ = st.docRev.Get()
							}
							snap := st.snapshotNotesDoc()
							st.mu.Lock()
							custom := st.LoadedCustomDoc || st.ServerSynced
							hasBlocks := len(st.DocBlocks) > 0
							present := st.uxLocked().PresentMode
							st.mu.Unlock()
							return docBodyModeKey{
								noteID:      snap.activeEntry.ID,
								custom:      custom,
								hasBlocks:   hasBlocks,
								presentMode: present,
							}
						}, func(mode docBodyModeKey) {
							if !mode.custom {
								myui.Dynamic(func() {
									if st.docRev != nil {
										_ = st.docRev.Get()
									}
									snap := st.snapshotNotesDoc()
									st.mu.Lock()
									editingBlockID := st.EditingBlockID
									docBlocks := append([]protocol.DocBlock(nil), st.DocBlocks...)
									st.mu.Unlock()
									outline := resolveOutline(snap.activeEntry, false, false, docBlocks)
									beginEditBlock := makeBeginEdit(snap.activeEntry)
									focusOrAppendTailBlock := makeFocusOrAppendTail(snap.activeEntry, beginEditBlock)
									renderNotesSeededDocBody(p, s, st, snap.activeEntry, snap.b0Text, snap.b1Text, snap.b2Text, snap.tasks, outline, snap.tocExpanded, snap.toggleExpanded, docBlocks, editingBlockID, beginEditBlock, focusOrAppendTailBlock)
								})
								return
							}
							if mode.presentMode {
								myui.Dynamic(func() {
									if st.docRev != nil {
										_ = st.docRev.Get()
									}
									snap := st.snapshotNotesDoc()
									st.mu.Lock()
									docBlocks := append([]protocol.DocBlock(nil), st.DocBlocks...)
									st.mu.Unlock()
									renderNotesPresentView(p, s, st, snap.activeEntry, docBlocks)
								})
								return
							}
							if !mode.hasBlocks {
								myui.Dynamic(func() {
									if st.docRev != nil {
										_ = st.docRev.Get()
									}
									snap := st.snapshotNotesDoc()
									beginEditBlock := makeBeginEdit(snap.activeEntry)
									focusOrAppendTailBlock := makeFocusOrAppendTail(snap.activeEntry, beginEditBlock)
									renderNotesCustomDocBody(p, s, st, snap.activeEntry, nil, "", beginEditBlock, focusOrAppendTailBlock)
								})
								return
							}

							// Keyed per-block mounting: toggling a checkbox or editing one block
							// refreshes ONLY that block's Dynamic slot without touching siblings.
							st.syncBlockOrder()
							renderNotesKeyedDocBlocks(p, s, st, makeBeginEdit, makeFocusOrAppendTail)
						})
					})
			})

			// Floating overlays & suggestion cards subscribe only to overlayRev.
			myui.Dynamic(func() {
				if st.overlayRev != nil {
					_ = st.overlayRev.Get()
				}
				snap := st.snapshotNotesDoc()
				st.mu.Lock()
				editingBlockID := st.EditingBlockID
				docBlocks := append([]protocol.DocBlock(nil), st.DocBlocks...)
				st.mu.Unlock()

				beginEditBlock := makeBeginEdit(snap.activeEntry)
				overlayEntry := snap.activeEntry
				overlayEntry.ID = "__overlay__"
				overlayCtx := st.buildDocContext(p, s, overlayEntry, docBlocks, editingBlockID, beginEditBlock)
				overlayCtx.NoteID = snap.activeEntry.ID
				renderNotesDocOverlays(p, s, st, snap.activeEntry, overlayCtx)

				if len(snap.pendingSugs) > 0 {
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
								renderNotesSuggestionCard(p, s, st, snap.pendingSugs[0])
							})
						})
				}
			})

			// Column 3: Right floating 192px 大纲 outline rail subscribes only to outlineRev.
			myui.Dynamic(func() {
				if st.outlineRev != nil {
					_ = st.outlineRev.Get()
				}
				snap := st.snapshotNotesDoc()
				st.mu.Lock()
				loadedCustomDoc := st.LoadedCustomDoc
				serverSynced := st.ServerSynced
				docBlocks := append([]protocol.DocBlock(nil), st.DocBlocks...)
				st.mu.Unlock()
				outline := resolveOutline(snap.activeEntry, loadedCustomDoc, serverSynced, docBlocks)
				renderNotesOutlineRail(p, s, st, snap.activeEntry, outline, snap.activeOutline)
			})
		})
}

func renderNotesKeyedDocBlocks(
	p design.Palette,
	s *shell.Shell,
	st *Page,
	makeBeginEdit func(noteEntry) func(blockID, initialText string),
	makeFocusOrAppendTail func(noteEntry, func(blockID, initialText string)) func(),
) {
	hitReg := bizblock.NewReadBlockHitRegistry()
	treeRoot := myui.Column().
		Label("blockeditor-tree").
		Style(style.Width(style.Percent(100)), style.Gap(2))
	treeRoot = bizblock.AttachSelectableTree(treeRoot, hitReg, false).
		OnKey(func(k myui.KeyEvent) bool {
			if k.Mods&(myui.Cmd|myui.Ctrl) != 0 && k.Key == myui.KeyA {
				if c := myui.Current(); c != nil && c.FocusTakesText() {
					return false
				}
				st.mu.Lock()
				ux := st.uxLocked()
				if ux.SelectedBlockIDs == nil {
					ux.SelectedBlockIDs = make(map[string]bool, len(st.DocBlocks))
				}
				for _, b := range st.DocBlocks {
					ux.SelectedBlockIDs[b.ID] = true
				}
				st.mu.Unlock()
				st.bumpDoc(s)
				return true
			}
			if k.Key == myui.KeyEscape {
				st.mu.Lock()
				ux := st.uxLocked()
				had := len(ux.SelectedBlockIDs) > 0
				clear(ux.SelectedBlockIDs)
				st.mu.Unlock()
				if had {
					st.bumpDoc(s)
					return true
				}
			}
			return false
		}).
		Children(func() {
			myui.For(func() []string {
				if st.blockOrderRev != nil {
					_ = st.blockOrderRev.Get()
				}
				st.mu.Lock()
				ids := make([]string, len(st.DocBlocks))
				for i := range st.DocBlocks {
					ids[i] = st.DocBlocks[i].ID
				}
				st.mu.Unlock()
				return ids
			}, func(id string) string { return id }, func(blockID string) {
				revSig := st.blockRevSignal(blockID)
				myui.Dynamic(func() {
					_ = revSig.Get()
					snap := st.snapshotNotesDoc()
					st.mu.Lock()
					editingBlockID := st.EditingBlockID
					docBlocks := append([]protocol.DocBlock(nil), st.DocBlocks...)
					st.mu.Unlock()
					ordinals := note.BlockListOrdinals(docBlocks)
					var blk protocol.DocBlock
					var ord uint32
					found := false
					for i := range docBlocks {
						if docBlocks[i].ID == blockID {
							blk = docBlocks[i]
							if i < len(ordinals) {
								ord = ordinals[i]
							}
							found = true
							break
						}
					}
					if !found {
						return
					}
					beginEdit := makeBeginEdit(snap.activeEntry)
					ctxEditID := ""
					if editingBlockID == blockID {
						ctxEditID = editingBlockID
					}
					ctx := st.buildDocContext(p, s, snap.activeEntry, docBlocks, ctxEditID, beginEdit)
					ctx.ReadHitTargets = hitReg
					bizblock.RenderSingleBlock(p, ctx, blk, ord)
				})
			})
		})

	myui.Box().
		Label("notes-doc-append-tail").
		Style(
			style.Width(style.Percent(100)),
			style.MinHeight(120),
			style.Padding(8, 6),
			style.Cursor(style.CursorText),
		).
		OnClick(func() {
			snap := st.snapshotNotesDoc()
			beginEdit := makeBeginEdit(snap.activeEntry)
			makeFocusOrAppendTail(snap.activeEntry, beginEdit)()
		})
}

func renderNotesDocCoverBanner(p design.Palette, s *shell.Shell, st *Page, coverPreset string, coverCleared bool, coverCustom string) {
	st.mu.Lock()
	focalY := st.uxLocked().CoverFocalY
	if focalY == 0 {
		focalY = 0.5
	}
	st.mu.Unlock()
	if coverCleared || st.CoverWorld == nil || st.CoverSurface == nil {
		return
	}
	offsetShift := (focalY - 0.5) * 40
	coverBox := myui.Box().
		Label("notes-doc-cover").
		Tooltip(fmt.Sprintf("Cover focal Y: %.0f%%", focalY*100)).
		Style(
			style.Width(style.Percent(100)),
			style.Height(160),
			style.MarginBottom(10),
			style.Radius(design.DefaultRadii.XL),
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
				design.Text(locales.NotesPaperCoverClickTo(), design.RoleMuted, p)
			})
	} else if coverCustom != "" {
		coverBox.Style(style.Background(p.WarnSoft), style.BorderWidth(1), style.BorderColor(p.Line), style.Align(style.Center), style.Justify(style.Center)).
			Children(func() {
				design.Text(locales.NotesCustomCover()+coverCustom, design.RoleMuted, p, style.TextColor(p.Ink))
			})
	} else {
		coverBox.Draw(func(painter *myui.Painter, bounds myui.Rect) {
			shifted := bounds
			shifted.Y -= offsetShift
			st.mu.Lock()
			if st.CoverSurface != nil {
				st.CoverSurface.Draw(painter, shifted, st.CoverWorld)
			}
			st.mu.Unlock()
		})
	}
}

func renderNotesCustomDocBody(
	p design.Palette,
	s *shell.Shell,
	st *Page,
	activeEntry noteEntry,
	docBlocks []protocol.DocBlock,
	editingBlockID string,
	beginEditBlock func(blockID, initialText string),
	focusOrAppendTailBlock func(),
) {
	if len(docBlocks) > 0 {
		renderNotesDocBlockTree(p, s, st, activeEntry, docBlocks, editingBlockID, beginEditBlock)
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
		return
	}

	titleText := strings.TrimSpace(activeEntry.Title)
	if titleText == "" {
		titleText = locales.NotesEmptyTitlePlaceholder()
	}
	myui.Box().
		Label("notes-empty-doc-title").
		Style(style.Width(style.Percent(100)), style.Padding(4, 6), style.Radius(design.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorText)).
		OnClick(focusOrAppendTailBlock).
		Children(func() {
			design.Text(titleText, design.RolePageTitle, p, style.LineHeight(1.2))
		})
	myui.Box().
		Label("notes-empty-doc-start").
		Style(style.Width(style.Percent(100)), style.MinHeight(120), style.Padding(8, 6), style.Radius(design.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorText)).
		OnClick(focusOrAppendTailBlock).
		Children(func() {
			design.Text(locales.NotesClickToWritePrompt(), design.RoleBody, p, style.TextColor(p.Faint))
		})
}

func renderNotesOutlineRail(p design.Palette, s *shell.Shell, st *Page, activeEntry noteEntry, outline []noteOutlineItem, activeOutline string) {
	st.mu.Lock()
	outlineHidden := st.uxLocked().OutlineHidden
	hasAgentOrig := st.LastAgentOrig != ""
	st.mu.Unlock()
	if outlineHidden {
		return
	}
	myui.Column().
		Label("notes-outline-panel").
		Style(style.Position(style.Absolute), style.Top(0), style.Right(0), style.Width(192), style.Padding(40, 16, 16, 0)).
		Children(func() {
			myui.Column().Style(style.Width(style.Percent(100)), style.PaddingLeft(12), style.Gap(4), style.BorderWidth(0, 0, 0, 1), style.BorderColor(p.Line)).Children(func() {
				design.Text(locales.NotesOutline(), design.RoleCaption, p, style.PaddingBottom(4))
				for _, item := range outline {
					cur := item
					fg := p.Faint
					if cur.ID == activeOutline {
						fg = p.Accent
					}
					myui.ButtonBase().Label("outline-"+cur.ID).
						Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Justify(style.Start), style.PaddingLeft(float32(cur.Level*10)), style.PaddingY(2), style.Radius(design.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
						OnClick(func() {
							st.mu.Lock()
							st.ActiveOutline = cur.ID
							st.mu.Unlock()
							st.emitPresenceRPC(s, activeEntry.ID, cur.ID, "reading")
							st.bump(s)
						}).
						Children(func() {
							design.Text(nfTruncateRunes(cur.Title, 14), design.RoleCaption, p, style.TextColor(fg), style.SingleLine(true))
						})
				}
				myui.Column().Style(style.PaddingTop(8), style.Gap(4), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).Children(func() {
					if hasAgentOrig {
						undoLbl := "回退 AI 改动"
						if notesIsEn(s) {
							undoLbl = "Undo AI origin"
						}
						myui.ButtonBase().Label("notes-undo-origin").Style(style.Direction(style.Horizontal), style.Gap(5), style.PaddingY(3), style.Align(style.Center), style.Radius(design.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
							OnClick(func() { st.undoOriginRPC(s, activeEntry.ID) }).
							Children(func() {
								design.Icon("undo", 11, p.Faint)
								design.Text(undoLbl, design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
							})
					}
					mdLbl := "Markdown 视图"
					if notesIsEn(s) {
						mdLbl = "Markdown view"
					}
					myui.ButtonBase().Label("notes-tab-markdown").Style(style.Direction(style.Horizontal), style.Gap(5), style.PaddingY(3), style.Align(style.Center), style.Radius(design.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
						OnClick(func() {
							st.mu.Lock()
							st.ActiveTab = notesTabMarkdown
							st.mu.Unlock()
							st.bump(s)
						}).
						Children(func() {
							design.Icon("thread", 11, p.Faint)
							design.Text(mdLbl, design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
						})
				})
			})
		})
}
