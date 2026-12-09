package notes

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizblock "vibevalley.dev/vibevalley/gui/components/biz/blockeditor"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

type inlineBlockVisual struct {
	fontFam            string
	fontSize, lineH    float32
	fontWeight         int
	italic             bool
	textColor, bgCol   style.Color
	minLines, maxLines int
	padV, padH         float32
	borderAttr         []style.Attr
	placeholder        string
}

func resolveInlineBlockVisual(p components.Palette, kind protocol.BlockKindType, blockID string, activeBlk *protocol.DocBlock, fallbackPlaceholder string) inlineBlockVisual {
	v := inlineBlockVisual{
		fontFam:     components.DefaultTypography.Sans,
		fontSize:    13.5,
		lineH:       1.55,
		fontWeight:  400,
		textColor:   p.Ink,
		bgCol:       style.Transparent,
		minLines:    1,
		maxLines:    14,
		padV:        3,
		padH:        6,
		placeholder: fallbackPlaceholder,
	}
	switch kind {
	case protocol.BlockKindTypeHeading:
		lvl := uint8(2)
		if blockID == "b0" {
			lvl = 1
		} else if activeBlk != nil && activeBlk.Kind.Heading != nil {
			lvl = activeBlk.Kind.Heading.Level
		}
		switch {
		case lvl == 1:
			v.fontSize, v.fontWeight, v.lineH = 28, 600, 1.25
		case lvl >= 3:
			v.fontSize, v.fontWeight, v.lineH = 16, 500, 1.4
		default:
			v.fontSize, v.fontWeight, v.lineH = 20, 600, 1.35
		}
		v.placeholder = locales.NotesDocumentTitle()
	case protocol.BlockKindTypeCode, protocol.BlockKindTypeMath, protocol.BlockKindTypeDiagram:
		v.fontFam, v.fontSize, v.lineH = components.DefaultTypography.Mono, 12.5, 1.5
		v.minLines, v.maxLines, v.bgCol, v.padV, v.padH = 3, 24, p.CodeBg, 8, 10
		v.placeholder = locales.NotesCodePlaceholder()
	case protocol.BlockKindTypeQuote:
		v.italic, v.textColor, v.padH = true, p.Muted, 10
		v.borderAttr = []style.Attr{style.BorderWidth(0, 0, 0, 2), style.BorderColor(p.Accent)}
	case protocol.BlockKindTypeCallout:
		v.bgCol, v.padV, v.padH = p.Wheat.Alpha(0.08), 8, 10
		v.borderAttr = []style.Attr{style.BorderWidth(0, 0, 0, 3), style.BorderColor(p.Wheat)}
	case protocol.BlockKindTypeBulleted:
		v.placeholder = locales.NotesBulletedItemPlaceholder()
	case protocol.BlockKindTypeNumbered:
		v.placeholder = locales.NotesNumberedItemPlaceholder()
	case protocol.BlockKindTypeTodo:
		v.placeholder = locales.NotesTodoItemPlaceholder()
	}
	return v
}

func renderNotesInlineBlockEditor(
	p components.Palette,
	s *shell.Shell,
	st *Page,
	noteID, blockID, placeholder string,
	allowDelete bool,
) {
	st.mu.Lock()
	activeBlk := note.FindBlock(st.DocBlocks, blockID)
	ordinal := 1
	for i := range st.DocBlocks {
		if st.DocBlocks[i].Kind.Type == protocol.BlockKindTypeNumbered {
			if st.DocBlocks[i].ID == blockID {
				break
			}
			ordinal++
		} else {
			ordinal = 1
		}
	}
	caretPending := st.pendingCaret
	st.pendingCaret = -1
	st.mu.Unlock()

	curText := st.EditDraft.Peek()
	runeTotal := utf8.RuneCountInString(curText)
	caretPos := runeTotal
	if caretPending >= 0 && caretPending <= runeTotal {
		caretPos = caretPending
	}

	kind := protocol.BlockKindTypeProse
	if activeBlk != nil {
		kind = activeBlk.Kind.Type
	} else if blockID == "b0" {
		kind = protocol.BlockKindTypeHeading
	} else if blockID == "b2" {
		kind = protocol.BlockKindTypeCallout
	}

	vis := resolveInlineBlockVisual(p, kind, blockID, activeBlk, placeholder)
	cardAttrs := append([]style.Attr{
		style.Width(style.Percent(100)),
		style.Padding(vis.padV, vis.padH),
		style.Gap(4),
		style.Radius(components.DefaultRadii.SM),
		style.Background(vis.bgCol),
	}, vis.borderAttr...)

	myui.Column().
		Label("notes-inline-editor-" + blockID).
		Style(cardAttrs...).
		Children(func() {
			renderNotesInlineOverlayBar(p, s, st, noteID, blockID, allowDelete)

			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Start)).Children(func() {
				renderInlineBlockPrefix(p, s, st, noteID, blockID, kind, ordinal, activeBlk)

				myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
					renderInlineBlockHeader(p, kind, blockID, activeBlk)
					ta := myui.TextAreaBase(st.EditDraft)
					ta.Placeholder(vis.placeholder)
					ta.Lines(vis.minLines, vis.maxLines)
					ta.SetTextSelection(caretPos, caretPos)
					ta.OnChange(func() {
						st.handleInlineEditorChange(s, noteID, blockID, ta)
					})
					ta.OnTextKey(func(tk myui.TextKey) bool {
						return st.handleInlineEditorKey(s, noteID, blockID, kind, ta, tk)
					})
					attachNotesBlockContextMenu(ta.Element, s, st, curText)
					ta.Key("notes-editor-input-"+noteID+"-"+blockID).
						Label("notes-inline-input-"+blockID).
						Style(
							style.Width(style.Percent(100)),
							style.Padding(0),
							style.Background(style.Transparent),
							style.BorderWidth(0),
							style.Font(vis.fontFam),
							style.FontSize(vis.fontSize),
							style.FontWeight(vis.fontWeight),
							style.LineHeight(vis.lineH),
							style.Italic(vis.italic),
							style.TextColor(vis.textColor),
						).
						AutoFocus(myui.FocusOptions{PreventScroll: true}).
						OnFocusLeave(func() {
							st.mu.Lock()
							stillEditing := st.EditingBlockID == blockID
							st.BlockActionsOpen = false
							st.mu.Unlock()
							if stillEditing {
								st.commitEditDraftIfDirty(s, noteID, false)
							}
						})
				})

				if allowDelete {
					myui.Box().KeepFocus().Style(style.PaddingTop(2), style.NoShrink(true)).Children(func() {
						components.CompactIconButton("more", locales.CommonMoreActions(), components.CompactToneDefault, p).
							Label("notes-block-actions-" + blockID).
							OnClick(func() {
								st.mu.Lock()
								st.BlockActionsOpen = !st.BlockActionsOpen
								st.mu.Unlock()
								st.bumpOverlay(s)
							})
					})
				}
			})
		})
}

func renderNotesInlineOverlayBar(p components.Palette, s *shell.Shell, st *Page, noteID, blockID string, allowDelete bool) {
	myui.Box().KeepFocus().Children(func() {
		myui.Dynamic(func() {
			if st.overlayRev != nil {
				_ = st.overlayRev.Get()
			}
			st.mu.Lock()
			mentionOpen, mentionIdx := st.MentionMenuOpen, st.MentionMenuIdx
			slashOpen, slashIdx := st.SlashMenuOpen && st.SlashAfterBlockID == blockID, st.SlashMenuIdx
			actionsOpen := st.BlockActionsOpen && allowDelete
			st.mu.Unlock()
			if !mentionOpen && !slashOpen && !actionsOpen {
				return
			}
			if mentionOpen {
				myui.Row().Label("notes-mention-menu").Style(style.Gap(4), style.Wrap(true), style.Align(style.Center), style.PaddingY(2)).Children(func() {
					for i, ref := range notesMentionItems {
						cur := ref
						variant := components.ButtonSecondary
						if i == mentionIdx {
							variant = components.ButtonPrimary
						}
						components.ActionButton(cur.token, variant, p).
							Label("notes-mention-" + cur.id).
							OnClick(func() { st.insertInlineMention(s, cur.token) })
					}
				})
			}
			if slashOpen {
				renderNotesInlineSlashMenu(p, s, st, noteID, blockID, slashIdx)
			}
			if actionsOpen {
				myui.Row().Label("notes-block-selection-bar").Style(
					style.Gap(4), style.Wrap(true), style.Align(style.Center),
					style.Padding(4, 6), style.Radius(components.DefaultRadii.MD),
					style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line),
				).Children(func() {
					components.CompactIconButton("moveUp", "Move up", components.CompactToneDefault, p).
						Label("notes-block-up-" + blockID).
						OnClick(func() { st.moveDocBlockRPC(s, noteID, blockID, -1) })
					components.CompactIconButton("moveDown", "Move down", components.CompactToneDefault, p).
						Label("notes-block-down-" + blockID).
						OnClick(func() { st.moveDocBlockRPC(s, noteID, blockID, 1) })
					components.CompactIconButton("copy", locales.NotesDuplicate(), components.CompactToneDefault, p).
						Label("notes-block-dup-" + blockID).
						OnClick(func() { st.duplicateDocBlockRPC(s, noteID, blockID) })
					for _, conv := range []struct {
						id, lbl string
						kind    protocol.BlockKindType
					}{
						{"h2", "H2", protocol.BlockKindTypeHeading},
						{"todo", "Todo", protocol.BlockKindTypeTodo},
						{"quote", "Quote", protocol.BlockKindTypeQuote},
						{"code", "Code", protocol.BlockKindTypeCode},
					} {
						cv := conv
						components.ActionButton(cv.lbl, components.ButtonGhost, p).
							Label("notes-convert-" + cv.id + "-" + blockID).
							OnClick(func() { st.convertDocBlockTypeRPC(s, noteID, blockID, cv.kind) })
					}
					renderNotesBlockIntentButtons(p, s, st, blockID)
					components.CompactIconButton("delete", locales.CommonDelete(), components.CompactToneDanger, p).
						Label("notes-block-delete-" + blockID).
						OnClick(func() {
							st.mu.Lock()
							st.BlockActionsOpen = false
							st.mu.Unlock()
							st.deleteDocBlockRPC(s, noteID, blockID)
						})
				})
			}
		})
	})
}

func renderInlineBlockPrefix(p components.Palette, s *shell.Shell, st *Page, noteID, blockID string, kind protocol.BlockKindType, ordinal int, activeBlk *protocol.DocBlock) {
	switch kind {
	case protocol.BlockKindTypeBulleted:
		myui.Text("•").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(14), style.TextColor(p.Muted), style.PaddingTop(4), style.NoShrink(true))
	case protocol.BlockKindTypeNumbered:
		myui.Text(fmt.Sprintf("%d.", ordinal)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Muted), style.PaddingTop(5), style.NoShrink(true))
	case protocol.BlockKindTypeTodo:
		checked := activeBlk != nil && activeBlk.Kind.Todo != nil && activeBlk.Kind.Todo.Checked
		myui.Box().KeepFocus().Style(style.PaddingTop(4)).Children(func() {
			myui.ButtonBase().
				Style(style.Width(16), style.Height(16), style.Radius(components.DefaultRadii.SM), style.Background(p.Page), style.BorderWidth(1.2), style.BorderColor(p.LineStrong), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
				OnClick(func() {
					curTxt := st.EditDraft.Get()
					st.updateDocBlockRPC(s, noteID, protocol.DocBlock{
						ID:   blockID,
						Kind: protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: !checked, Text: curTxt}},
					})
				}).
				Children(func() {
					if checked {
						components.Icon("check", 11, p.Accent)
					}
				})
		})
	}
}

func renderInlineBlockHeader(p components.Palette, kind protocol.BlockKindType, blockID string, activeBlk *protocol.DocBlock) {
	if kind == protocol.BlockKindTypeCode {
		lang := "text"
		if activeBlk != nil && activeBlk.Kind.Code != nil && activeBlk.Kind.Code.Language != nil && *activeBlk.Kind.Code.Language != "" {
			lang = *activeBlk.Kind.Code.Language
		}
		myui.Text(lang).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
	} else if kind == protocol.BlockKindTypeCallout {
		cTitle := locales.NotesCallout()
		if blockID == "b2" {
			cTitle = "本周封板与财务截单提醒"
		} else if activeBlk != nil && activeBlk.Kind.Callout != nil && activeBlk.Kind.Callout.Title != nil && *activeBlk.Kind.Callout.Title != "" {
			cTitle = *activeBlk.Kind.Callout.Title
		}
		myui.Text(cTitle).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(600), style.TextColor(p.Ink))
	}
}

func (st *Page) handleInlineEditorChange(s *shell.Shell, noteID, blockID string, ta *myui.TextAreaElement) {
	val := st.EditDraft.Get()
	if !ta.Composing() {
		st.mu.Lock()
		curBlk := note.FindBlock(st.DocBlocks, blockID)
		isProse := curBlk != nil && curBlk.Kind.Type == protocol.BlockKindTypeProse
		st.mu.Unlock()
		if isProse {
			if ruleRes, ok := bizblock.TryApplyInputRule(val, blockID, false); ok && ruleRes.Block != nil {
				newBlk := *ruleRes.Block
				newTxt := docBlockPlainText(newBlk)
				st.mu.Lock()
				prev := cloneDocBlocksSlice(st.lastPersistedBlocks)
				if prev == nil {
					prev = cloneDocBlocksSlice(st.DocBlocks)
				}
				next := note.ReplaceBlockByID(st.DocBlocks, blockID, func(_ *protocol.DocBlock) protocol.DocBlock { return newBlk })
				st.pendingCaret = utf8.RuneCountInString(newTxt)
				st.mu.Unlock()
				st.EditDraft.Set(newTxt)
				st.commitDocBlocksMutationRPC(s, noteID, prev, next, "input rule convert "+string(newBlk.Kind.Type), platform.IsAppRunning())
				st.bumpDoc(s)
				return
			}
		}
	}

	st.updateLocalBlockDraftAndScheduleSave(s, noteID, blockID, val)

	slashQ, _, slashOpen := filterNotesSlashCommands(s, val)
	wikiQ, _, wikiOpen := bizblock.DetectWikilinkTrigger(val)
	mentionOpenNext := strings.HasSuffix(val, "@")

	st.mu.Lock()
	ux := st.uxLocked()
	queryChanged := slashOpen && ux.SlashQuery != slashQ
	wikiChanged := ux.WikilinkMenuOpen != wikiOpen || (wikiOpen && ux.WikilinkQuery != wikiQ)
	changedOverlay := st.SlashMenuOpen != slashOpen || queryChanged || wikiChanged || (mentionOpenNext && !st.MentionMenuOpen)
	st.SlashMenuOpen = slashOpen
	if slashOpen {
		st.SlashAfterBlockID = blockID
		if queryChanged {
			ux.SlashQuery = slashQ
			st.SlashMenuIdx = 0
		}
	} else {
		ux.SlashQuery = ""
	}
	ux.WikilinkMenuOpen = wikiOpen
	if wikiOpen {
		ux.WikilinkBlockID = blockID
		ux.WikilinkQuery = wikiQ
	}
	if mentionOpenNext {
		st.MentionMenuOpen = true
	}
	st.mu.Unlock()
	if changedOverlay {
		st.bumpOverlay(s)
		if wikiChanged {
			st.bumpDoc(s)
		}
	}
}

func (st *Page) handleInlineEditorKey(s *shell.Shell, noteID, blockID string, kind protocol.BlockKindType, ta *myui.TextAreaElement, tk myui.TextKey) bool {
	if ta.Composing() {
		return false
	}
	cmd := tk.Mods&(myui.Super|myui.Ctrl) != 0
	if cmd {
		switch tk.Key {
		case myui.KeyZ:
			if tk.Mods&myui.Shift != 0 {
				return st.redoDocBlocks(s, noteID)
			}
			return st.undoDocBlocks(s, noteID)
		case myui.KeyB:
			st.applyInlineFormat(s, blockID, "bold")
			return true
		case myui.KeyI:
			st.applyInlineFormat(s, blockID, "italic")
			return true
		case myui.KeyE:
			st.applyInlineFormat(s, blockID, "code")
			return true
		case myui.KeyK:
			st.applyInlineFormat(s, blockID, "link")
			return true
		}
	}

	st.mu.Lock()
	slashOpen := st.SlashMenuOpen && st.SlashAfterBlockID == blockID
	mentionOpen := st.MentionMenuOpen
	slashIdx, mentionIdx := st.SlashMenuIdx, st.MentionMenuIdx
	st.mu.Unlock()
	if slashOpen || mentionOpen {
		switch tk.Key {
		case myui.KeyUp, myui.KeyDown:
			delta := 1
			if tk.Key == myui.KeyUp {
				delta = -1
			}
			st.mu.Lock()
			if mentionOpen && len(notesMentionItems) > 0 {
				st.MentionMenuIdx = (st.MentionMenuIdx + delta + len(notesMentionItems)) % len(notesMentionItems)
			} else if slashOpen {
				if _, items, _ := filterNotesSlashCommands(s, st.EditDraft.Peek()); len(items) > 0 {
					st.SlashMenuIdx = (st.SlashMenuIdx + delta + len(items)) % len(items)
				}
			}
			st.mu.Unlock()
			st.bumpOverlay(s)
			return true
		case myui.KeyEnter, myui.KeyTab:
			if mentionOpen && len(notesMentionItems) > 0 {
				st.insertInlineMention(s, notesMentionItems[max(mentionIdx%len(notesMentionItems), 0)].token)
				return true
			}
			if slashOpen {
				if _, items, _ := filterNotesSlashCommands(s, st.EditDraft.Peek()); len(items) > 0 {
					idx := ((slashIdx % len(items)) + len(items)) % len(items)
					st.executeSlashCommand(s, noteID, blockID, items[idx])
					return true
				}
			}
		}
	}

	switch tk.Key {
	case myui.KeyEscape:
		st.mu.Lock()
		ux := st.uxLocked()
		overlayOpen := st.SlashMenuOpen || st.MentionMenuOpen || st.BlockActionsOpen || ux.WikilinkMenuOpen
		if overlayOpen {
			st.SlashMenuOpen, st.MentionMenuOpen, st.BlockActionsOpen, ux.WikilinkMenuOpen = false, false, false, false
		}
		st.mu.Unlock()
		if overlayOpen {
			st.bumpOverlay(s)
			return true
		}
		st.commitInlineBlockEditRPC(s, noteID, blockID, tk.Text())
		return true

	case myui.KeyTab:
		if tk.Mods&myui.Shift != 0 {
			return st.outdentDocBlockRPC(s, noteID, blockID)
		}
		return st.indentDocBlockRPC(s, noteID, blockID)

	case myui.KeyEnter:
		return st.handleInlineEnterKey(s, noteID, blockID, kind, ta, tk)

	case myui.KeyBackspace:
		return st.handleInlineBackspaceKey(s, noteID, blockID, ta, tk)

	case myui.KeyUp, myui.KeyDown:
		return st.handleInlineArrowKey(s, noteID, blockID, ta, tk)
	}
	return false
}

func (st *Page) handleInlineEnterKey(s *shell.Shell, noteID, blockID string, kind protocol.BlockKindType, ta *myui.TextAreaElement, tk myui.TextKey) bool {
	if tk.Mods&myui.Shift != 0 {
		return false
	}
	multilineCode := kind == protocol.BlockKindTypeCode || kind == protocol.BlockKindTypeMath || kind == protocol.BlockKindTypeDiagram
	if multilineCode && tk.Mods&(myui.Super|myui.Ctrl) == 0 {
		return false
	}
	curVal := tk.Text()
	selStart, selEnd := ta.TextSelection()
	st.mu.Lock()
	inDoc := note.FindBlock(st.DocBlocks, blockID) != nil
	prev := cloneDocBlocksSlice(st.lastPersistedBlocks)
	if prev == nil {
		prev = cloneDocBlocksSlice(st.DocBlocks)
	}
	working := note.ReplaceBlockByID(st.DocBlocks, blockID, func(b *protocol.DocBlock) protocol.DocBlock {
		cp := *b
		setDocBlockEditableText(&cp, curVal)
		return cp
	})
	st.mu.Unlock()
	if !inDoc {
		st.commitInlineBlockEditRPC(s, noteID, blockID, curVal)
		return true
	}

	u16Start, u16End := runesToUTF16Offset(curVal, selStart), runesToUTF16Offset(curVal, selEnd)
	splitRes, ok := note.SplitBlockAtSelection(working, blockID, u16Start, u16End, nil)
	if !ok {
		st.mu.Lock()
		st.NextBlockSeq++
		nextID := fmt.Sprintf("blk_%d", st.NextBlockSeq)
		st.mu.Unlock()
		afterPtr := blockID
		nextBlocks := note.InsertBlockAfter(working, &afterPtr, protocol.DocBlock{
			ID:   nextID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{}},
		})
		st.commitDocBlocksMutationRPC(s, noteID, prev, nextBlocks, "insert block after "+blockID, platform.IsAppRunning())
		st.mu.Lock()
		st.EditingBlockID, st.pendingCaret, st.SlashMenuOpen, st.MentionMenuOpen = nextID, 0, false, false
		st.mu.Unlock()
		st.EditDraft.Set("")
		st.bumpDoc(s)
		return true
	}

	var focusTxt string
	if fBlk := note.FindBlock(splitRes.Blocks, splitRes.Focus.BlockID); fBlk != nil {
		focusTxt = docBlockPlainText(*fBlk)
	}
	caretRune := 0
	if splitRes.Focus.Caret != nil && splitRes.Focus.Caret.Kind == note.FocusCaretOffset {
		caretRune = utf16ToRuneOffset(focusTxt, int(splitRes.Focus.Caret.Offset))
	}
	st.commitDocBlocksMutationRPC(s, noteID, prev, splitRes.Blocks, "split block "+blockID, platform.IsAppRunning())
	st.mu.Lock()
	st.EditingBlockID, st.pendingCaret, st.SlashMenuOpen, st.MentionMenuOpen = splitRes.Focus.BlockID, caretRune, false, false
	st.mu.Unlock()
	st.EditDraft.Set(focusTxt)
	st.bumpDoc(s)
	return true
}

func (st *Page) handleInlineBackspaceKey(s *shell.Shell, noteID, blockID string, ta *myui.TextAreaElement, tk myui.TextKey) bool {
	if tk.Mods != 0 {
		return false
	}
	selStart, selEnd := ta.TextSelection()
	if selStart != 0 || selEnd != 0 {
		return false
	}
	curVal := tk.Text()
	st.mu.Lock()
	if note.FindBlock(st.DocBlocks, blockID) == nil {
		st.mu.Unlock()
		return false
	}
	prev := cloneDocBlocksSlice(st.lastPersistedBlocks)
	if prev == nil {
		prev = cloneDocBlocksSlice(st.DocBlocks)
	}
	working := note.ReplaceBlockByID(st.DocBlocks, blockID, func(b *protocol.DocBlock) protocol.DocBlock {
		cp := *b
		setDocBlockEditableText(&cp, curVal)
		return cp
	})
	st.mu.Unlock()

	mergeRes, ok := note.MergeBlockBackward(working, blockID)
	if !ok || len(mergeRes.Blocks) == 0 {
		return false
	}
	var focusTxt string
	if fBlk := note.FindBlock(mergeRes.Blocks, mergeRes.Focus.BlockID); fBlk != nil {
		focusTxt = docBlockPlainText(*fBlk)
	}
	caretRune := utf8.RuneCountInString(focusTxt)
	if mergeRes.Focus.Caret != nil {
		switch mergeRes.Focus.Caret.Kind {
		case note.FocusCaretStart:
			caretRune = 0
		case note.FocusCaretOffset:
			caretRune = utf16ToRuneOffset(focusTxt, int(mergeRes.Focus.Caret.Offset))
		}
	}
	st.commitDocBlocksMutationRPC(s, noteID, prev, mergeRes.Blocks, "merge block "+blockID, platform.IsAppRunning())
	st.mu.Lock()
	st.EditingBlockID, st.pendingCaret, st.SlashMenuOpen, st.MentionMenuOpen = mergeRes.Focus.BlockID, caretRune, false, false
	st.mu.Unlock()
	st.EditDraft.Set(focusTxt)
	st.bumpDoc(s)
	return true
}

func (st *Page) handleInlineArrowKey(s *shell.Shell, noteID, blockID string, ta *myui.TextAreaElement, tk myui.TextKey) bool {
	if tk.Mods != 0 {
		return false
	}
	curVal := tk.Text()
	selStart, selEnd := ta.TextSelection()
	if selStart != selEnd {
		return false
	}
	prev := tk.Key == myui.KeyUp
	runeTotal := utf8.RuneCountInString(curVal)
	atBoundary := (prev && selStart == 0) || (!prev && selStart == runeTotal)
	if (strings.Contains(curVal, "\n") || runeTotal > 0) && !atBoundary {
		return false
	}
	st.mu.Lock()
	blocksCopy := cloneDocBlocksSlice(st.DocBlocks)
	st.mu.Unlock()
	nextID, nextTxt, ok := findEditableNeighborBlock(blocksCopy, blockID, prev)
	if !ok {
		return false
	}
	st.commitInlineBlockEditWithExitRPC(s, noteID, blockID, curVal, false)
	st.mu.Lock()
	st.EditingBlockID, st.editDirty = nextID, false
	if prev {
		st.pendingCaret = -1
	} else {
		st.pendingCaret = 0
	}
	st.mu.Unlock()
	st.EditDraft.Set(nextTxt)
	st.bumpDoc(s)
	return true
}
