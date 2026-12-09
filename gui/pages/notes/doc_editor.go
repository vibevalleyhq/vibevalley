package notes

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func renderNotesInlineBlockEditor(
	p components.Palette,
	s *shell.Shell,
	st *Page,
	noteID, blockID, placeholder string,
	allowDelete bool,
) {
	st.mu.Lock()
	var activeBlk *protocol.DocBlock
	ordinal := 1
	for i := range st.DocBlocks {
		if st.DocBlocks[i].Kind.Type == protocol.BlockKindTypeNumbered {
			if st.DocBlocks[i].ID == blockID {
				cp := st.DocBlocks[i]
				activeBlk = &cp
				break
			}
			ordinal++
		} else {
			ordinal = 1
		}
		if st.DocBlocks[i].ID == blockID {
			cp := st.DocBlocks[i]
			activeBlk = &cp
			break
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

	// Match block typography faithfully inside the live in-place editor.
	fontFam := components.DefaultTypography.Sans
	fontSize := float32(13.5)
	fontWeight := 400
	italic := false
	textColor := p.Ink
	lineH := float32(1.55)
	minLines, maxLines := 1, 14
	bgCol := style.Transparent
	var borderAttr []style.Attr
	padV, padH := float32(3), float32(6)

	kind := protocol.BlockKindTypeProse
	if activeBlk != nil {
		kind = activeBlk.Kind.Type
	} else if blockID == "b0" {
		kind = protocol.BlockKindTypeHeading
	} else if blockID == "b2" {
		kind = protocol.BlockKindTypeCallout
	}

	switch kind {
	case protocol.BlockKindTypeHeading:
		lvl := uint8(2)
		if blockID == "b0" {
			lvl = 1
		} else if activeBlk != nil && activeBlk.Kind.Heading != nil {
			lvl = activeBlk.Kind.Heading.Level
		}
		if lvl == 1 {
			fontSize = 28
			fontWeight = 600
			lineH = 1.25
		} else if lvl >= 3 {
			fontSize = 16
			fontWeight = 500
			lineH = 1.4
		} else {
			fontSize = 20
			fontWeight = 600
			lineH = 1.35
		}
		placeholder = locales.NotesDocumentTitle()
	case protocol.BlockKindTypeCode, protocol.BlockKindTypeMath, protocol.BlockKindTypeDiagram:
		fontFam = components.DefaultTypography.Mono
		fontSize = 12.5
		lineH = 1.5
		minLines, maxLines = 3, 24
		bgCol = p.CodeBg
		padV, padH = 8, 10
		placeholder = locales.NotesCodePlaceholder()
	case protocol.BlockKindTypeQuote:
		italic = true
		textColor = p.Muted
		padH = 10
		borderAttr = []style.Attr{style.BorderWidth(0, 0, 0, 2), style.BorderColor(p.Accent)}
	case protocol.BlockKindTypeCallout:
		bgCol = p.Wheat.Alpha(0.08)
		padV, padH = 8, 10
		borderAttr = []style.Attr{style.BorderWidth(0, 0, 0, 3), style.BorderColor(p.Wheat)}
	case protocol.BlockKindTypeBulleted:
		placeholder = locales.NotesBulletedItemPlaceholder()
	case protocol.BlockKindTypeNumbered:
		placeholder = locales.NotesNumberedItemPlaceholder()
	case protocol.BlockKindTypeTodo:
		placeholder = locales.NotesTodoItemPlaceholder()
	}

	cardAttrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.Padding(padV, padH),
		style.Gap(4),
		style.Radius(components.DefaultRadii.SM),
		style.Background(bgCol),
	}
	cardAttrs = append(cardAttrs, borderAttr...)

	myui.Column().
		Label("notes-inline-editor-" + blockID).
		Style(cardAttrs...).
		Children(func() {
			// Dynamic overlay (@mention, /slash, and on-demand block actions) inside KeepFocus wrapper so active TextArea stays mounted & focused.
			myui.Box().KeepFocus().Children(func() {
				myui.Dynamic(func() {
					if st.overlayRev != nil {
						_ = st.overlayRev.Get()
					}
					st.mu.Lock()
					mentionOpen := st.MentionMenuOpen
					mentionIdx := st.MentionMenuIdx
					slashOpen := st.SlashMenuOpen && st.SlashAfterBlockID == blockID
					slashIdx := st.SlashMenuIdx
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
									OnClick(func() {
										st.insertInlineMention(s, cur.token)
									})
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
								id   string
								lbl  string
								kind protocol.BlockKindType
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

			// Live block gutter + TextAreaBase input (supports multiline wrapping, IME, Enter split, Backspace merge, Arrow nav).
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Start)).Children(func() {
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
								next := !checked
								curTxt := st.EditDraft.Get()
								st.mu.Lock()
								st.DocBlocks = note.ReplaceBlockByID(st.DocBlocks, blockID, func(b *protocol.DocBlock) protocol.DocBlock {
									cp := *b
									cp.Kind = protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: next, Text: curTxt}}
									return cp
								})
								curr := cloneDocBlocksSlice(st.DocBlocks)
								prev := cloneDocBlocksSlice(st.lastPersistedBlocks)
								if prev == nil {
									prev = curr
								}
								st.mu.Unlock()
								st.commitDocBlocksMutationRPC(s, noteID, prev, curr, "toggle todo "+blockID, platform.IsAppRunning())
								st.bumpDoc(s)
							}).
							Children(func() {
								if checked {
									components.Icon("check", 11, p.Accent)
								}
							})
					})
				}

				myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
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

					ta := myui.TextAreaBase(st.EditDraft)
					ta.Placeholder(placeholder)
					ta.Lines(minLines, maxLines)
					ta.SetTextSelection(caretPos, caretPos)
					ta.OnChange(func() {
						val := st.EditDraft.Get()
						// Live Markdown input rule when editing a Prose block (guard against CJK IME composition!).
						if !ta.Composing() {
							st.mu.Lock()
							curBlk := note.FindBlock(st.DocBlocks, blockID)
							isProse := curBlk != nil && curBlk.Kind.Type == protocol.BlockKindTypeProse
							st.mu.Unlock()
							if isProse {
								if ruleRes, ok := note.MatchMarkdownInputRule(val, blockID, false); ok && ruleRes.Block != nil {
									newBlk := *ruleRes.Block
									newTxt := docBlockPlainText(newBlk)
									st.mu.Lock()
									prev := cloneDocBlocksSlice(st.lastPersistedBlocks)
									if prev == nil {
										prev = cloneDocBlocksSlice(st.DocBlocks)
									}
									next := note.ReplaceBlockByID(st.DocBlocks, blockID, func(_ *protocol.DocBlock) protocol.DocBlock {
										return newBlk
									})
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

						// Slash & @mention trigger updates ONLY overlayRev -> active TextArea NEVER blurs!
						slashQ, _, slashOpen := filterNotesSlashCommands(s, val)
						mentionOpenNext := strings.HasSuffix(val, "@")
						st.mu.Lock()
						ux := st.uxLocked()
						queryChanged := slashOpen && ux.SlashQuery != slashQ
						changedOverlay := st.SlashMenuOpen != slashOpen || queryChanged || (mentionOpenNext && !st.MentionMenuOpen)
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
						if mentionOpenNext {
							st.MentionMenuOpen = true
						}
						st.mu.Unlock()
						if changedOverlay {
							st.bumpOverlay(s)
						}
					})
					ta.OnTextKey(func(tk myui.TextKey) bool {
						if ta.Composing() {
							return false
						}
						// Block-document Undo/Redo: Cmd+Z / Ctrl+Z and Cmd+Shift+Z / Ctrl+Shift+Z.
						if (tk.Mods&(myui.Super|myui.Ctrl)) != 0 && tk.Key == myui.KeyZ {
							if (tk.Mods & myui.Shift) != 0 {
								return st.redoDocBlocks(s, noteID)
							}
							return st.undoDocBlocks(s, noteID)
						}
						// Keyboard navigation when Slash or Mention menu is open.
						st.mu.Lock()
						slashOpen := st.SlashMenuOpen && st.SlashAfterBlockID == blockID
						mentionOpen := st.MentionMenuOpen
						slashIdx := st.SlashMenuIdx
						mentionIdx := st.MentionMenuIdx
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
									_, items, _ := filterNotesSlashCommands(s, st.EditDraft.Peek())
									if len(items) > 0 {
										st.SlashMenuIdx = (st.SlashMenuIdx + delta + len(items)) % len(items)
									}
								}
								st.mu.Unlock()
								st.bumpOverlay(s)
								return true
							case myui.KeyEnter, myui.KeyTab:
								if mentionOpen && len(notesMentionItems) > 0 {
									idx := max(mentionIdx%len(notesMentionItems), 0)
									st.insertInlineMention(s, notesMentionItems[idx].token)
									return true
								}
								if slashOpen {
									_, items, _ := filterNotesSlashCommands(s, st.EditDraft.Peek())
									if len(items) > 0 {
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
							overlayOpen := st.SlashMenuOpen || st.MentionMenuOpen || st.BlockActionsOpen
							if overlayOpen {
								st.SlashMenuOpen = false
								st.MentionMenuOpen = false
								st.BlockActionsOpen = false
							}
							st.mu.Unlock()
							if overlayOpen {
								st.bumpOverlay(s)
								return true
							}
							st.commitInlineBlockEditRPC(s, noteID, blockID, tk.Text())
							return true

						case myui.KeyTab:
							if kind == protocol.BlockKindTypeBulleted || kind == protocol.BlockKindTypeNumbered || kind == protocol.BlockKindTypeTodo {
								st.mu.Lock()
								prev := cloneDocBlocksSlice(st.DocBlocks)
								st.mu.Unlock()
								var next []protocol.DocBlock
								var ok bool
								if (tk.Mods & myui.Shift) != 0 {
									next, ok = note.OutdentBlock(prev, blockID)
								} else {
									next, ok = note.IndentBlock(prev, blockID)
								}
								if ok {
									st.commitDocBlocksMutationRPC(s, noteID, prev, next, "indent block "+blockID, platform.IsAppRunning())
									st.bumpDoc(s)
									return true
								}
							}

						case myui.KeyEnter:
							if (tk.Mods & myui.Shift) != 0 {
								return false // Shift+Enter inserts newline inside block
							}
							multilineCode := kind == protocol.BlockKindTypeCode || kind == protocol.BlockKindTypeMath || kind == protocol.BlockKindTypeDiagram
							cmdOrCtrl := (tk.Mods & (myui.Super | myui.Ctrl)) != 0
							if multilineCode && !cmdOrCtrl {
								return false // Enter inserts newline inside Code/Math/Diagram
							}
							curVal := tk.Text()
							selStart, selEnd := ta.TextSelection()
							st.mu.Lock()
							inDoc := note.FindBlock(st.DocBlocks, blockID) != nil
							prev := cloneDocBlocksSlice(st.lastPersistedBlocks)
							if prev == nil {
								prev = cloneDocBlocksSlice(st.DocBlocks)
							}
							// Ensure latest text is captured in working slice before split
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

							u16Start := runesToUTF16Offset(curVal, selStart)
							u16End := runesToUTF16Offset(curVal, selEnd)
							splitRes, ok := note.SplitBlockAtSelection(working, blockID, u16Start, u16End, nil)
							if !ok {
								// Non-splittable container (Quote/Callout/Toggle/Code+Cmd): keep current block & insert a Prose block below
								st.mu.Lock()
								st.NextBlockSeq++
								nextID := fmt.Sprintf("blk_%d", st.NextBlockSeq)
								st.mu.Unlock()
								newBlk := protocol.DocBlock{
									ID:   nextID,
									Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: ""}},
								}
								afterPtr := blockID
								nextBlocks := note.InsertBlockAfter(working, &afterPtr, newBlk)
								st.commitDocBlocksMutationRPC(s, noteID, prev, nextBlocks, "insert block after "+blockID, platform.IsAppRunning())
								st.mu.Lock()
								st.EditingBlockID = nextID
								st.pendingCaret = 0
								st.SlashMenuOpen = false
								st.MentionMenuOpen = false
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
							st.EditingBlockID = splitRes.Focus.BlockID
							st.pendingCaret = caretRune
							st.SlashMenuOpen = false
							st.MentionMenuOpen = false
							st.mu.Unlock()
							st.EditDraft.Set(focusTxt)
							st.bumpDoc(s)
							return true

						case myui.KeyBackspace:
							if tk.Mods != 0 {
								return false
							}
							selStart, selEnd := ta.TextSelection()
							if selStart != 0 || selEnd != 0 {
								return false
							}
							curVal := tk.Text()
							st.mu.Lock()
							inDoc := note.FindBlock(st.DocBlocks, blockID) != nil
							if !inDoc {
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
							st.EditingBlockID = mergeRes.Focus.BlockID
							st.pendingCaret = caretRune
							st.SlashMenuOpen = false
							st.MentionMenuOpen = false
							st.mu.Unlock()
							st.EditDraft.Set(focusTxt)
							st.bumpDoc(s)
							return true

						case myui.KeyUp, myui.KeyDown:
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
							if strings.Contains(curVal, "\n") && !atBoundary {
								return false
							}
							if !atBoundary && len([]rune(curVal)) > 0 {
								// Let cursor move within the single line unless already at start (Up) / end (Down)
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
							st.EditingBlockID = nextID
							if prev {
								st.pendingCaret = -1
							} else {
								st.pendingCaret = 0
							}
							st.editDirty = false
							st.mu.Unlock()
							st.EditDraft.Set(nextTxt)
							st.bumpDoc(s)
							return true
						}
						return false
					})

					editorAttrs := []style.Attr{
						style.Width(style.Percent(100)),
						style.Padding(0),
						style.Background(style.Transparent),
						style.BorderWidth(0),
						style.Font(fontFam),
						style.FontSize(fontSize),
						style.FontWeight(fontWeight),
						style.LineHeight(lineH),
						style.Italic(italic),
						style.TextColor(textColor),
					}
					attachNotesBlockContextMenu(ta.Element, s, st, curText)
					ta.Key("notes-editor-input-" + noteID + "-" + blockID).
						Label("notes-inline-input-" + blockID).
						Style(editorAttrs...).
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
