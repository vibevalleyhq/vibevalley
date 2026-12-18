package notes

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizblock "vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/components/rich"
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
	panels myui.Reader[notesPanelLayout],
) {
	// Keep the scroll container permanently mounted outside myui.Dynamic so
	// toggling a checkbox or editing a block never resets scroll or flickers the page.
	// Use a horizontal Row so the right collaborative Comment / Suggestion / Outline rail
	// docks cleanly beside the reading column without ever overlapping prose.
	myui.Row().
		Label("notes-editor-pane").
		Style(style.Grow(1), style.MinWidth(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			renderNotesDocReadingColumn(p, s, st, panels)
			renderNotesDocCollabRailSlot(p, s, st, panels)
		})
}

func resolveNotesDocOutline(activeEntry noteEntry, loadedCustomDoc, serverSynced bool, docBlocks []protocol.DocBlock) []noteOutlineItem {
	if loadedCustomDoc || serverSynced {
		outline := collectDocOutline(docBlocks)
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

func makeNotesBeginEdit(s *shell.Shell, st *Page, activeEntry noteEntry) func(blockID, initialText string) {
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

func makeNotesFocusOrAppendTail(s *shell.Shell, st *Page, activeEntry noteEntry, beginEditBlock func(blockID, initialText string)) func() {
	return func() {
		focusOrAppendNotesTailBlock(s, st, activeEntry, beginEditBlock)
	}
}

func focusOrAppendNotesTailBlock(s *shell.Shell, st *Page, activeEntry noteEntry, beginEditBlock func(blockID, initialText string)) {
	st.mu.Lock()
	inCustom := st.LoadedCustomDoc || st.ServerSynced
	blocksCopy := cloneDocBlocksSlice(st.DocBlocks)
	st.mu.Unlock()

	if len(blocksCopy) == 0 && inCustom {
		initStarterNotesDocBlocks(s, st, activeEntry)
		return
	}
	if len(blocksCopy) > 0 {
		last := blocksCopy[len(blocksCopy)-1]
		if last.Kind.Type == protocol.BlockKindTypeProse && strings.TrimSpace(docBlockPlainText(last)) == "" {
			beginEditBlock(last.ID, "")
			return
		}
	}
	appendEmptyNotesProseBlock(s, st, activeEntry)
}

func initStarterNotesDocBlocks(s *shell.Shell, st *Page, activeEntry noteEntry) {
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
		_ = st.applyDocOps(s, activeEntry.ID, ops, "initialize starter blocks")
	}
	st.bumpDoc(s)
}

func appendEmptyNotesProseBlock(s *shell.Shell, st *Page, activeEntry noteEntry) {
	st.mu.Lock()
	st.NextBlockSeq++
	newID := fmt.Sprintf("blk_%d", st.NextBlockSeq)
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
	st.commitDocBlocksMutation(s, activeEntry.ID, prev, next, "append prose block", platform.IsAppRunning())
	st.bumpDoc(s)
}

func renderNotesDocReadingColumn(p design.Palette, s *shell.Shell, st *Page, panels myui.Reader[notesPanelLayout]) {
	myui.Column().
		Style(style.Grow(1), style.MinWidth(0), style.Height(style.Percent(100)), style.Position(style.Relative)).
		Children(func() {
			scrollCol := myui.Column().Label("notes-reading-viewport")
			size := scrollCol.Size()
			inset := func() float32 {
				return max(16, min(44, (size.Get().Width-400)/2))
			}
			scrollCol.Style(
				style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)),
				style.Overflow(style.Scroll), style.Align(style.Center),
				style.PaddingTop(28), style.PaddingBottom(24), style.PaddingX(inset),
			)
			if st.docScroll != nil {
				scrollCol = scrollCol.TrackScroll(st.docScroll)
			}
			scrollCol.Children(func() {
				myui.Column().Label("notes-doc-body").
					Style(style.Width(style.Percent(100)), style.MaxWidth(720), style.Gap(12)).
					Children(func() {
						renderNotesDocCoverSlot(p, s, st)
						renderNotesDocBodyModeSlot(p, s, st)
					})
			})
			renderNotesDocOverlaySlot(p, s, st, panels, inset)
		})
}

func renderNotesDocCoverSlot(p design.Palette, s *shell.Shell, st *Page) {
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
}

type docBodyModeKey struct {
	noteID      string
	custom      bool
	hasBlocks   bool
	presentMode bool
}

func renderNotesDocBodyModeSlot(p design.Palette, s *shell.Shell, st *Page) {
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
		renderNotesDocBodyForMode(p, s, st, mode)
	})
}

func renderNotesDocBodyForMode(p design.Palette, s *shell.Shell, st *Page, mode docBodyModeKey) {
	switch {
	case !mode.custom:
		renderNotesSeededDocSlot(p, s, st)
	case mode.presentMode:
		renderNotesPresentDocSlot(p, s, st)
	case !mode.hasBlocks:
		renderNotesEmptyCustomDocSlot(p, s, st)
	default:
		// Keyed per-block mounting: toggling a checkbox or editing one block
		// refreshes ONLY that block's Dynamic slot without touching siblings.
		st.syncBlockOrder()
		renderNotesKeyedDocBlocks(
			p, s, st,
			func(entry noteEntry) func(string, string) { return makeNotesBeginEdit(s, st, entry) },
			func(entry noteEntry, beginEdit func(string, string)) func() {
				return makeNotesFocusOrAppendTail(s, st, entry, beginEdit)
			},
		)
	}
}

func renderNotesSeededDocSlot(p design.Palette, s *shell.Shell, st *Page) {
	myui.Dynamic(func() {
		if st.docRev != nil {
			_ = st.docRev.Get()
		}
		// The demo renders its three editable blocks together, outside the keyed tree.
		for _, id := range st.BlockKeys {
			_ = st.blockRevSignal(id).Get()
		}
		snap := st.snapshotNotesDoc()
		st.mu.Lock()
		editingBlockID := st.EditingBlockID
		docBlocks := append([]protocol.DocBlock(nil), st.DocBlocks...)
		st.mu.Unlock()
		outline := resolveNotesDocOutline(snap.activeEntry, false, false, docBlocks)
		beginEditBlock := makeNotesBeginEdit(s, st, snap.activeEntry)
		focusOrAppendTailBlock := makeNotesFocusOrAppendTail(s, st, snap.activeEntry, beginEditBlock)
		renderNotesSeededDocBody(p, s, st, snap.activeEntry, snap.b0Text, snap.b1Text, snap.b2Text, snap.tasks, outline, snap.tocExpanded, snap.toggleExpanded, docBlocks, editingBlockID, beginEditBlock, focusOrAppendTailBlock)
	})
}

func renderNotesPresentDocSlot(p design.Palette, s *shell.Shell, st *Page) {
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
}

func renderNotesEmptyCustomDocSlot(p design.Palette, s *shell.Shell, st *Page) {
	myui.Dynamic(func() {
		if st.docRev != nil {
			_ = st.docRev.Get()
		}
		snap := st.snapshotNotesDoc()
		beginEditBlock := makeNotesBeginEdit(s, st, snap.activeEntry)
		focusOrAppendTailBlock := makeNotesFocusOrAppendTail(s, st, snap.activeEntry, beginEditBlock)
		renderNotesCustomDocBody(p, s, st, snap.activeEntry, nil, "", beginEditBlock, focusOrAppendTailBlock)
	})
}

func renderNotesDocOverlaySlot(p design.Palette, s *shell.Shell, st *Page, panels myui.Reader[notesPanelLayout], inset func() float32) {
	// Floating overlays & suggestion cards subscribe only to overlayRev.
	myui.Dynamic(func() {
		if st.overlayRev != nil {
			_ = st.overlayRev.Get()
		}
		snap := st.snapshotNotesDoc()
		drawerReplacesRail := panels.Get().drawerReplacesRail
		st.mu.Lock()
		editingBlockID := st.EditingBlockID
		docBlocks := append([]protocol.DocBlock(nil), st.DocBlocks...)
		railShowsSugs := !drawerReplacesRail && !st.uxLocked().OutlineHidden && st.uxLocked().RailTab == bizblock.CommentRailTabSuggestions
		st.mu.Unlock()

		beginEditBlock := makeNotesBeginEdit(s, st, snap.activeEntry)
		overlayEntry := snap.activeEntry
		overlayEntry.ID = "__overlay__"
		overlayCtx := st.buildDocContext(p, s, overlayEntry, docBlocks, editingBlockID, beginEditBlock)
		overlayCtx.NoteID = snap.activeEntry.ID
		renderNotesDocOverlays(p, s, st, snap.activeEntry, overlayCtx)

		if len(snap.pendingSugs) > 0 && !railShowsSugs {
			renderNotesFloatingSuggestion(p, s, st, snap.pendingSugs[0], inset)
		}
	})
}

func renderNotesFloatingSuggestion(p design.Palette, s *shell.Shell, st *Page, sug noteSuggestionItem, inset func() float32) {
	myui.Column().
		Style(
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingTop(8),
			style.PaddingBottom(12),
			style.PaddingX(inset),
			style.Align(style.Center),
		).
		Children(func() {
			myui.Box().Style(style.Width(style.Percent(100)), style.MaxWidth(720)).Children(func() {
				renderNotesSuggestionCard(p, s, st, sug)
			})
		})
}

func renderNotesDocCollabRailSlot(p design.Palette, s *shell.Shell, st *Page, panels myui.Reader[notesPanelLayout]) {
	// Column 3: Non-overlapping right collaborative Comment / Suggestion / Outline rail.
	myui.Dynamic(func() {
		if panels.Get().drawerReplacesRail {
			return
		}
		if st.outlineRev != nil {
			_ = st.outlineRev.Get()
		}
		snap := st.snapshotNotesDoc()
		st.mu.Lock()
		loadedCustomDoc := st.LoadedCustomDoc
		serverSynced := st.ServerSynced
		docBlocks := append([]protocol.DocBlock(nil), st.DocBlocks...)
		st.mu.Unlock()
		outline := resolveNotesDocOutline(snap.activeEntry, loadedCustomDoc, serverSynced, docBlocks)
		st.renderNotesCollabRail(p, s, snap.activeEntry, docBlocks, outline, snap.activeOutline)
	})
}

// The mounted blocks share one read-only projection per invalidation.
// syncBlockOrder invalidates it even when IDs stay put (e.g. a type change).
type docBlockLayout struct {
	blocks    []protocol.DocBlock
	positions map[string]int
	ordinals  []uint32
	widths    []float32
}

func (st *Page) docBlockLayoutLocked() *docBlockLayout {
	if st.blockLayout == nil {
		blocks := append([]protocol.DocBlock(nil), st.DocBlocks...)
		positions := make(map[string]int, len(blocks))
		for i := range blocks {
			positions[blocks[i].ID] = i
		}
		ordinals := note.BlockListOrdinals(blocks)
		st.blockLayout = &docBlockLayout{blocks, positions, ordinals, bizblock.ListMarkerWidths(blocks, ordinals, 0)}
	}
	return st.blockLayout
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
		Style(style.Width(style.Percent(100)), style.Gap(0))
	treeRoot = bizblock.AttachSelectableTree(treeRoot, hitReg, false).
		OnKey(func(k myui.KeyEvent) bool {
			if k.Mods&(myui.Cmd|myui.Ctrl) != 0 && k.Key == myui.KeyA {
				if c := myui.Current(); c != nil && c.FocusTakesText() {
					return false
				}
				st.mu.Lock()
				ux := st.uxLocked()
				if ux.ActiveCommentID != "" && len(ux.SelectedBlockIDs) == 0 {
					st.mu.Unlock()
					return false
				}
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
					st.mu.Lock()
					entry := st.selectedEntryLocked()
					editingBlockID := st.EditingBlockID
					layout := st.docBlockLayoutLocked()
					st.mu.Unlock()
					i, found := layout.positions[blockID]
					if !found {
						return
					}
					blk := layout.blocks[i]
					var previous *protocol.DocBlock
					if i > 0 {
						previous = &layout.blocks[i-1]
					}
					if editingBlockID != blockID {
						editingBlockID = ""
					}
					ctx := st.buildDocContext(p, s, entry, layout.blocks, editingBlockID, makeBeginEdit(entry))
					ctx.ReadHitTargets = hitReg
					gap := bizblock.ComputeContextualBlockGap(previous, blk, ctx.Compact)
					if gap > 0 {
						myui.Box().Style(style.Width(style.Percent(100)), style.Height(gap), style.NoShrink(true))
					}
					bizblock.RenderSingleBlock(p, ctx, blk, layout.ordinals[i], layout.widths[i])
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

	myui.Dynamic(func() {
		if st.docRev != nil {
			_ = st.docRev.Get()
		}
		snap := st.snapshotNotesDoc()
		st.renderNotesDocBacklinksFooter(p, s, snap.activeEntry)
	})
}

func renderNotesDocCoverBanner(p design.Palette, s *shell.Shell, st *Page, coverPreset string, coverCleared bool, coverCustom string) {
	st.mu.Lock()
	focalY := st.uxLocked().CoverFocalY
	var coverPath string
	if coverCustom != "" {
		for _, a := range st.Attachments {
			if a.AssetPath == coverCustom && strings.HasPrefix(a.Mime, "image/") {
				coverPath = a.LocalPath
				break
			}
		}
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
			style.Radius(design.DefaultRadii.LG),
			style.Overflow(style.Clip),
			style.Cursor(style.CursorPointer),
			style.NoShrink(true),
		).
		OnClick(func() {
			st.ensureSignalsInitialized()
			st.coverPickerSig.Set(!st.coverPickerSig.Peek())
		})
	if coverPreset == "preset:paper" && coverCustom == "" {
		coverBox.Style(style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Align(style.Center), style.Justify(style.Center)).
			Children(func() {
				design.Text(locales.NotesPaperCoverClickTo(), design.RoleMuted, p)
			})
	} else if coverCustom != "" {
		coverBox.Style(style.Background(p.WarnSoft), style.BorderWidth(1), style.BorderColor(p.Line), style.Align(style.Center), style.Justify(style.Center)).
			Children(func() {
				fallback := func() {
					design.Text(locales.NotesCustomCover()+coverCustom, design.RoleMuted, p, style.TextColor(p.Ink))
				}
				if coverPath == "" {
					fallback()
					return
				}
				rich.LocalCover(coverPath, focalY, fallback)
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
		st.renderNotesDocBacklinksFooter(p, s, activeEntry)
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

func (st *Page) addMediaPin(s *shell.Shell, noteID, blockID string, x, y float64, comment string) {
	st.mu.Lock()
	ux := st.uxLocked()
	if ux.MediaPinsByBlock == nil {
		ux.MediaPinsByBlock = map[string][]bizblock.MediaPin{}
	}
	existing := ux.MediaPinsByBlock[blockID]
	num := uint32(len(existing) + 1)
	pinID := fmt.Sprintf("pin_%s_%d", blockID, num)
	pin := bizblock.MediaPin{
		ID:      pinID,
		Number:  num,
		X:       x,
		Y:       y,
		Title:   fmt.Sprintf("Pin #%d", num),
		Comment: comment,
		Author:  "user",
	}
	ux.MediaPinsByBlock[blockID] = append(existing, pin)
	bodyPtr := &comment
	ann := protocol.MediaAnnotation{
		ID:     pinID,
		Number: num,
		Title:  pin.Title,
		Body:   bodyPtr,
		Status: protocol.MediaAnnotationStatusOpen,
		Rect: protocol.MediaAnnotationRect{
			X: protocol.JsNumber(x),
			Y: protocol.JsNumber(y),
			W: 0.05,
			H: 0.05,
		},
	}
	st.DocBlocks = note.ReplaceBlockByID(st.DocBlocks, blockID, func(b *protocol.DocBlock) protocol.DocBlock {
		cp := *b
		if cp.Kind.Media != nil {
			m := *cp.Kind.Media
			var list []protocol.MediaAnnotation
			if m.Annotations != nil {
				list = append(list, *m.Annotations...)
			}
			list = append(list, ann)
			m.Annotations = &list
			cp.Kind.Media = &m
		}
		return cp
	})
	st.mu.Unlock()

	if noteID != "" && s != nil && s.Bridge != nil {
		bid := blockID
		_, _ = st.callNote(s, protocol.EndpointNoteAnnotationUpsert.Op(), protocol.NoteAnnotationUpsertRequest{
			ID:         protocol.NoteId(noteID),
			BlockId:    &bid,
			Annotation: ann,
		})
	}
	st.bumpDoc(s)
}

func (st *Page) generateAIImage(s *shell.Shell, noteID, blockID, prompt string) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return
	}
	reqID := fmt.Sprintf("note-img-%s", blockID)
	applyGenerated := func(src string) {
		st.mu.Lock()
		prev := cloneDocBlocksSlice(st.DocBlocks)
		capCopy := prompt
		next := note.ReplaceBlockByID(st.DocBlocks, blockID, func(b *protocol.DocBlock) protocol.DocBlock {
			cp := *b
			cp.Kind = protocol.BlockKind{
				Type: protocol.BlockKindTypeMedia,
				Media: &protocol.BlockMedia{
					MediaKind: protocol.MediaKindImage,
					Src:       src,
					Caption:   &capCopy,
				},
			}
			return cp
		})
		st.LastStatusMsg = "已生成图片: " + nfTruncateRunes(prompt, 24)
		st.mu.Unlock()
		st.commitDocBlocksMutation(s, noteID, prev, next, "generate ai image", false)
		st.bumpDoc(s)
	}

	run := func() {
		src := fmt.Sprintf("asset/generated/%s.png", reqID)
		if s != nil && s.Bridge != nil {
			if job, err := shell.CallServer[protocol.MediaImageJob](context.Background(), s, protocol.EndpointMediaImageCreate, protocol.MediaImageRequest{
				Id:     reqID,
				Prompt: prompt,
				Format: protocol.MediaImageFormatText,
				Width:  1024,
				Height: 1024,
			}); err == nil {
				if job.Attachment != nil && strings.TrimSpace(job.Attachment.Id) != "" {
					src = fmt.Sprintf("attachment://%s/%s", strings.TrimSpace(job.Attachment.Id), strings.TrimSpace(job.Attachment.Name))
				} else if strings.TrimSpace(job.Id) != "" {
					src = fmt.Sprintf("asset/generated/%s.png", strings.TrimSpace(job.Id))
				}
			}
		}
		if platform.IsAppRunning() && s != nil && s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() { applyGenerated(src) })
			return
		}
		applyGenerated(src)
	}

	if platform.IsAppRunning() {
		st.mu.Lock()
		tg := st.ensureTasksLocked()
		st.mu.Unlock()
		tg.Go("notes-ai-image-"+blockID, func(_ context.Context) { run() })
		return
	}
	run()
}

func (st *Page) insertWikilinkSelection(s *shell.Shell, noteID, wikilinkText string) {
	cur := st.EditDraft.Peek()
	st.mu.Lock()
	ux := st.uxLocked()
	blockID := ux.WikilinkBlockID
	if blockID == "" {
		blockID = st.EditingBlockID
	}
	caretPos := ux.CaretOffsetByBlock[blockID]
	ux.WikilinkMenuOpen = false
	ux.WikilinkQuery = ""
	st.mu.Unlock()

	totalRunes := utf8.RuneCountInString(cur)
	if caretPos <= 0 || caretPos > totalRunes {
		caretPos = totalRunes
	}
	if _, startByte, endByte, ok := bizblock.DetectWikilinkTriggerAtCaret(cur, caretPos); ok {
		suffix := cur[endByte:]
		sep := " "
		if strings.HasPrefix(suffix, " ") {
			sep = ""
		}
		cur = cur[:startByte] + wikilinkText + sep + suffix
	} else if _, idx, ok := bizblock.DetectWikilinkTrigger(cur); ok {
		cur = cur[:idx] + wikilinkText + " "
	} else {
		cur = cur + wikilinkText + " "
	}
	st.EditDraft.Set(cur)
	if blockID != "" {
		st.updateLocalBlockDraftAndScheduleSave(s, noteID, blockID, cur)
	}
	st.bumpOverlay(s)
}

func splitDocBlocksIntoSlides(blocks []protocol.DocBlock) [][]protocol.DocBlock {
	var slides [][]protocol.DocBlock
	var cur []protocol.DocBlock
	for _, blk := range blocks {
		if blk.Kind.Type == protocol.BlockKindTypePageBreak {
			slides = append(slides, cur)
			cur = nil
			continue
		}
		cur = append(cur, blk)
	}
	if len(cur) > 0 || len(slides) == 0 {
		slides = append(slides, cur)
	}
	return slides
}

type notesOverlaySnap struct {
	selCount      int
	selMap        map[string]bool
	wikiOpen      bool
	wikiQuery     string
	slashOpen     bool
	mentionOpen   bool
	mentionIdx    int
	lbOpen        bool
	lbBlockID     string
	lbSrc         string
	lbCaption     string
	lbPins        []bizblock.MediaPin
	anchorBlockID string
	boundsReg     *bizblock.BlockBoundsRegistry
}

func snapshotNotesDocOverlays(st *Page) (notesOverlaySnap, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	ux := st.uxLocked()
	if ux.PresentMode {
		return notesOverlaySnap{}, false
	}
	slashBlockID := st.SlashAfterBlockID
	if slashBlockID == "" {
		slashBlockID = st.EditingBlockID
	}
	anchorBlockID := st.EditingBlockID
	if ux.WikilinkMenuOpen && ux.WikilinkBlockID != "" {
		anchorBlockID = ux.WikilinkBlockID
	} else if st.SlashMenuOpen && slashBlockID != "" {
		anchorBlockID = slashBlockID
	}
	snap := notesOverlaySnap{
		selCount:      len(ux.SelectedBlockIDs),
		selMap:        maps.Clone(ux.SelectedBlockIDs),
		wikiOpen:      ux.WikilinkMenuOpen,
		wikiQuery:     ux.WikilinkQuery,
		slashOpen:     st.SlashMenuOpen,
		mentionOpen:   st.MentionMenuOpen,
		mentionIdx:    st.MentionMenuIdx,
		lbOpen:        ux.LightboxOpen,
		lbBlockID:     ux.LightboxBlockID,
		lbSrc:         ux.LightboxSrc,
		lbCaption:     ux.LightboxCaption,
		lbPins:        append([]bizblock.MediaPin(nil), ux.MediaPinsByBlock[ux.LightboxBlockID]...),
		anchorBlockID: anchorBlockID,
		boundsReg:     ux.BlockBounds,
	}
	hasAny := snap.selCount > 0 || snap.slashOpen || snap.mentionOpen || snap.wikiOpen || snap.lbOpen
	return snap, hasAny
}

func resolveNotesOverlayLayout(snap notesOverlaySnap) (style.Attr, float32, style.Alignment) {
	if snap.selCount > 0 {
		return style.Bottom(12), 720, style.Center
	}
	overlayTop := float32(12)
	if (snap.slashOpen || snap.wikiOpen || snap.mentionOpen) && !snap.lbOpen && snap.boundsReg != nil && snap.anchorBlockID != "" {
		if rect, ok := snap.boundsReg.Bounds(snap.anchorBlockID); ok && rect.H > 0 {
			overlayTop = max(rect.Y-44+rect.H+6, 12)
			if snap.slashOpen && overlayTop+320 > myui.Current().Size().Peek().Height-44 {
				overlayTop = max(12, rect.Y-364)
			}
		}
	}
	maxWidth := float32(720)
	align := style.Center
	if snap.slashOpen {
		maxWidth = 288
		align = style.Start
	}
	return style.Top(overlayTop), maxWidth, align
}

func renderNotesDocOverlays(p design.Palette, s *shell.Shell, st *Page, activeEntry noteEntry, ctx *bizblock.DocContext) {
	myui.Dynamic(func() {
		if st.overlayRev != nil {
			_ = st.overlayRev.Get()
		}
		snap, ok := snapshotNotesDocOverlays(st)
		if !ok {
			return
		}
		offset, maxWidth, overlayAlign := resolveNotesOverlayLayout(snap)
		myui.Column().
			KeepFocus().
			Style(
				style.Position(style.Absolute),
				offset,
				style.Left(44),
				style.Right(44),
				style.Align(overlayAlign),
				style.ZIndex(20),
			).
			Children(func() {
				myui.Column().
					Style(style.Width(style.Percent(100)), style.MaxWidth(maxWidth), style.Gap(6)).
					Children(func() {
						if snap.selCount > 0 {
							renderNotesBatchOverlay(p, s, st, activeEntry.ID, snap.selCount, snap.selMap, ctx)
						}
						if snap.mentionOpen {
							renderNotesMentionMenu(p, s, st, snap.mentionIdx)
						}
						if snap.slashOpen {
							renderNotesSlashMenu(p, s, st, activeEntry)
						}
						if snap.wikiOpen {
							renderNotesWikilinkOverlay(p, s, st, activeEntry.ID, snap.wikiQuery, ctx)
						}
						if snap.lbOpen {
							renderNotesLightboxOverlay(p, s, st, activeEntry.ID, snap)
						}
					})
			})
	})
}

func renderNotesBatchOverlay(p design.Palette, s *shell.Shell, st *Page, noteID string, selCount int, selMap map[string]bool, ctx *bizblock.DocContext) {
	bizblock.BatchBar(p, bizblock.BatchBarProps{
		SelectedCount: selCount,
		OnTurnInto: func(kind protocol.BlockKindType) {
			for id := range selMap {
				st.turnIntoDocBlock(s, noteID, id, kind, 0)
			}
		},
		OnCopyMarkdown: func() {
			st.mu.Lock()
			selected := bizblock.CollectSelectedBlocks(st.DocBlocks, selMap)
			st.mu.Unlock()
			if ctx.OnCopyMarkdown != nil {
				ctx.OnCopyMarkdown(bizblock.BlocksToMarkdown(selected))
			}
		},
		OnIndent: func() {
			for id := range selMap {
				st.indentDocBlock(s, noteID, id)
			}
		},
		OnOutdent: func() {
			for id := range selMap {
				st.outdentDocBlock(s, noteID, id)
			}
		},
		OnDelete: func() {
			ids := make([]string, 0, len(selMap))
			for id := range selMap {
				ids = append(ids, id)
			}
			st.deleteDocBlocksBatch(s, noteID, ids)
		},
		OnClear: ctx.OnClearSelection,
	})
}

func renderNotesMentionMenu(p design.Palette, s *shell.Shell, st *Page, mentionIdx int) {
	myui.Row().Label("notes-mention-menu").Style(
		style.Gap(4), style.Wrap(true), style.Align(style.Center),
		style.Padding(6, 8), style.Radius(design.DefaultRadii.MD),
		style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line),
	).Children(func() {
		for i, ref := range notesMentionItems {
			cur := ref
			variant := design.ButtonSecondary
			if i == mentionIdx {
				variant = design.ButtonPrimary
			}
			design.ActionButton(cur.token, variant, p).
				Label("notes-mention-" + cur.id).
				OnClick(func() { st.insertInlineMention(s, cur.token) })
		}
	})
}

func renderNotesWikilinkOverlay(p design.Palette, s *shell.Shell, st *Page, noteID, wikiQuery string, ctx *bizblock.DocContext) {
	bizblock.WikilinkMenu(p, bizblock.WikilinkMenuProps{
		Query:  wikiQuery,
		Notes:  ctx.Notes,
		Issues: ctx.Issues,
		OnSelect: func(_ bizblock.LinkCandidate, wikilinkText string) {
			st.insertWikilinkSelection(s, noteID, wikilinkText)
		},
		OnClose: func() {
			st.mu.Lock()
			st.uxLocked().WikilinkMenuOpen = false
			st.mu.Unlock()
			st.bumpOverlay(s)
		},
	})
}

func renderNotesLightboxOverlay(p design.Palette, s *shell.Shell, st *Page, noteID string, snap notesOverlaySnap) {
	bizblock.VisualReviewLightbox(p, bizblock.LightboxProps{
		BlockID: snap.lbBlockID,
		Src:     snap.lbSrc,
		Caption: snap.lbCaption,
		Pins:    snap.lbPins,
		OnAddPin: func(x, y float64, comment string) {
			st.addMediaPin(s, noteID, snap.lbBlockID, x, y, comment)
		},
		OnClose: func() {
			st.mu.Lock()
			st.uxLocked().LightboxOpen = false
			st.mu.Unlock()
			st.bumpDoc(s)
		},
	})
}

func renderNotesPresentView(p design.Palette, s *shell.Shell, st *Page, activeEntry noteEntry, blocks []protocol.DocBlock) bool {
	st.mu.Lock()
	ux := st.uxLocked()
	present := ux.PresentMode
	slideIdx := ux.PresentSlideIdx
	st.mu.Unlock()
	if !present {
		return false
	}

	slides := splitDocBlocksIntoSlides(blocks)
	if slideIdx < 0 {
		slideIdx = 0
	}
	if slideIdx >= len(slides) {
		slideIdx = len(slides) - 1
	}

	myui.Column().
		Label("notes-present-mode").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(16),
			style.Gap(12),
			style.Radius(design.DefaultRadii.XL),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				design.Tag(fmt.Sprintf("%d / %d", slideIdx+1, len(slides)), design.TagToneInfo, p)
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					design.ActionButton(locales.NotesSlidePrev(), design.ButtonSecondary, p).
						Label("notes-present-prev").
						Disabled(slideIdx <= 0).
						OnClick(func() {
							st.mu.Lock()
							if st.uxLocked().PresentSlideIdx > 0 {
								st.uxLocked().PresentSlideIdx--
							}
							st.mu.Unlock()
							st.bumpDoc(s)
						})
					design.ActionButton(locales.NotesSlideNext(), design.ButtonSecondary, p).
						Label("notes-present-next").
						Disabled(slideIdx >= len(slides)-1).
						OnClick(func() {
							st.mu.Lock()
							if st.uxLocked().PresentSlideIdx < len(slides)-1 {
								st.uxLocked().PresentSlideIdx++
							}
							st.mu.Unlock()
							st.bumpDoc(s)
						})
					design.ActionButton(locales.NotesSlideExit(), design.ButtonGhost, p).
						Label("notes-present-exit").
						OnClick(func() {
							st.mu.Lock()
							st.uxLocked().PresentMode = false
							st.mu.Unlock()
							st.markViewDirty(s)
						})
				})
			})
			slideCtx := &bizblock.DocContext{
				NoteID:   activeEntry.ID,
				DocTitle: activeEntry.Title,
				Blocks:   slides[slideIdx],
				ReadOnly: true,
			}
			bizblock.RenderBlockTree(p, slideCtx)
		})
	return true
}
