package views

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	mymd "github.com/egoist/mygo/ui/markdown"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/dolly"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

func renderNotesInlineBlockEditor(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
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
	bgCol := p.Side
	var borderAttr []style.Attr
	borderAttr = append(borderAttr, style.BorderWidth(1), style.BorderColor(p.Accent))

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
		placeholder = locales.NotesCodePlaceholder()
	case protocol.BlockKindTypeQuote:
		italic = true
		textColor = p.Muted
		borderAttr = []style.Attr{style.BorderWidth(0, 0, 0, 2), style.BorderColor(p.Accent)}
	case protocol.BlockKindTypeCallout:
		bgCol = p.Wheat.Alpha(0.08)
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
		style.Padding(8),
		style.Gap(6),
		style.Radius(components.DefaultRadii.MD),
		style.Background(bgCol),
	}
	cardAttrs = append(cardAttrs, borderAttr...)

	myui.Column().
		Label("notes-inline-editor-" + blockID).
		Style(cardAttrs...).
		Children(func() {
			// Floating inline formatting toolbar: KeepFocus() so clicking formatting does NOT blur the TextArea.
			myui.Row().
				Label("notes-inline-format-bar").
				KeepFocus().
				Style(style.Gap(4), style.Wrap(true), style.Align(style.Center)).
				Children(func() {
					for _, fmtOpt := range []struct {
						id   string
						text string
					}{
						{"bold", "B"},
						{"italic", "I"},
						{"code", "</>"},
						{"link", locales.NotesLink()},
						{"suggest", locales.NotesSuggest()},
					} {
						cur := fmtOpt
						components.ActionButton(cur.text, components.ButtonGhost, p).
							Label("notes-fmt-" + cur.id).
							OnClick(func() {
								st.applyInlineFormat(s, blockID, cur.id)
							})
					}
					components.ActionButton(locales.NotesMention(), components.ButtonGhost, p).
						Label("notes-mention-toggle").
						OnClick(func() {
							st.mu.Lock()
							st.MentionMenuOpen = !st.MentionMenuOpen
							st.mu.Unlock()
							st.bumpOverlay(s)
						})
				})

			// Dynamic overlay (@mention & /slash triggers) inside KeepFocus wrapper so active TextArea stays mounted & focused!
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
					st.mu.Unlock()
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
						slashItems := notesInlineSlashItems()
						myui.Row().Label("notes-inline-slash-bar").Style(style.Gap(4), style.Wrap(true), style.Align(style.Center), style.PaddingY(2)).Children(func() {
							for i, sit := range slashItems {
								cur := sit
								variant := components.ButtonSecondary
								if i == slashIdx {
									variant = components.ButtonPrimary
								}
								components.ActionButton(cur.label, variant, p).
									Label("notes-inline-slash-" + cur.id).
									OnClick(func() {
										st.insertSlashBlockRPC(s, noteID, cur.kind)
									})
							}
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
						_, slashHit := note.DetectSlashTrigger(val, nil)
						slashOpen := slashHit || strings.HasPrefix(strings.TrimSpace(val), "/")
						mentionOpenNext := strings.HasSuffix(val, "@")
						st.mu.Lock()
						changedOverlay := st.SlashMenuOpen != slashOpen || (mentionOpenNext && !st.MentionMenuOpen)
						st.SlashMenuOpen = slashOpen
						if slashOpen {
							st.SlashAfterBlockID = blockID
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
									items := notesInlineSlashItems()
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
									items := notesInlineSlashItems()
									if len(items) > 0 {
										idx := max(slashIdx%len(items), 0)
										st.insertSlashBlockRPC(s, noteID, items[idx].kind)
										return true
									}
								}
							}
						}
						switch tk.Key {
						case myui.KeyEscape:
							st.mu.Lock()
							overlayOpen := st.SlashMenuOpen || st.MentionMenuOpen
							if overlayOpen {
								st.SlashMenuOpen = false
								st.MentionMenuOpen = false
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
						style.Padding(4, 6),
						style.Radius(components.DefaultRadii.MD),
						style.Background(p.Page),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Font(fontFam),
						style.FontSize(fontSize),
						style.FontWeight(fontWeight),
						style.LineHeight(lineH),
						style.Italic(italic),
						style.TextColor(textColor),
					}
					ta.Key("notes-editor-input-" + noteID + "-" + blockID).
						Label("notes-inline-input-" + blockID).
						Style(editorAttrs...).
						AutoFocus(myui.FocusOptions{PreventScroll: true}).
						OnFocusLeave(func() {
							st.mu.Lock()
							stillEditing := st.EditingBlockID == blockID
							st.mu.Unlock()
							if stillEditing {
								st.commitEditDraftIfDirty(s, noteID, false)
							}
						})
				})
			})

			myui.Row().KeepFocus().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
					components.ActionButton(locales.CommonSave(), components.ButtonPrimary, p).Label("notes-block-save").OnClick(func() {
						st.commitInlineBlockEditRPC(s, noteID, blockID, st.EditDraft.Get())
					})
					components.ActionButton(locales.NotesInsert(), components.ButtonSecondary, p).
						Label("notes-block-slash").
						OnClick(func() {
							st.mu.Lock()
							st.SlashMenuOpen = !st.SlashMenuOpen
							st.SlashAfterBlockID = blockID
							st.mu.Unlock()
							st.bumpOverlay(s)
						})
					components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).
						Label("notes-block-cancel").
						OnClick(func() {
							st.cancelInlineBlockEdit(s, noteID)
						})
				})
				if allowDelete {
					myui.Row().Label("notes-block-selection-bar").Style(style.Gap(4), style.Wrap(true), style.Align(style.Center)).Children(func() {
						components.ActionButton("↑", components.ButtonGhost, p).
							Label("notes-block-up-" + blockID).
							OnClick(func() { st.moveDocBlockRPC(s, noteID, blockID, -1) })
						components.ActionButton("↓", components.ButtonGhost, p).
							Label("notes-block-down-" + blockID).
							OnClick(func() { st.moveDocBlockRPC(s, noteID, blockID, 1) })
						components.ActionButton(locales.NotesDuplicate(), components.ButtonGhost, p).
							Label("notes-block-dup-" + blockID).
							OnClick(func() { st.duplicateDocBlockRPC(s, noteID, blockID) })
						for _, conv := range []struct {
							id   string
							lbl  string
							kind protocol.BlockKindType
						}{
							{"h2", "H2", protocol.BlockKindTypeHeading},
							{"todo", "Todo", protocol.BlockKindTypeTodo},
							{"callout", "Callout", protocol.BlockKindTypeCallout},
							{"quote", "Quote", protocol.BlockKindTypeQuote},
							{"code", "Code", protocol.BlockKindTypeCode},
							{"base", "Base", protocol.BlockKindTypeBaseEmbed},
							{"dolly", "Dolly", protocol.BlockKindTypeMotionScene},
						} {
							cv := conv
							components.ActionButton(cv.lbl, components.ButtonGhost, p).
								Label("notes-convert-" + cv.id + "-" + blockID).
								OnClick(func() { st.convertDocBlockTypeRPC(s, noteID, blockID, cv.kind) })
						}
						components.ActionButton(locales.CommonDelete(), components.ButtonGhost, p).
							Label("notes-block-delete-" + blockID).
							OnClick(func() {
								st.deleteDocBlockRPC(s, noteID, blockID)
							})
					})
				}
			})

			myui.Text(locales.NotesEnterToNewBlockHint()).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(10),
				style.TextColor(p.Faint),
			)
		})
}

func renderNotesExtraDocBlock(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
	noteID string,
	blk protocol.DocBlock,
	editingBlockID string,
	beginEdit func(blockID, initialText string),
) {
	renderNotesExtraDocBlockWithOrd(p, s, st, noteID, blk, editingBlockID, 1, beginEdit)
}

func renderNotesExtraDocBlockWithOrd(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
	noteID string,
	blk protocol.DocBlock,
	editingBlockID string,
	numberedOrdinal int,
	beginEdit func(blockID, initialText string),
) {
	if editingBlockID == blk.ID {
		renderNotesInlineBlockEditor(p, s, st, noteID, blk.ID, locales.NotesEditBlock(), true)
		return
	}
	cur := blk
	hoverBlockStyle := []style.Attr{
		style.Width(style.Percent(100)),
		style.MinHeight(26),
		style.Padding(3, 6),
		style.Radius(components.DefaultRadii.SM),
		style.Hover(style.Background(p.Hover)),
		style.Cursor(style.CursorText),
	}
	switch cur.Kind.Type {
	case protocol.BlockKindTypeHeading:
		txt := ""
		lvl := uint8(2)
		if cur.Kind.Heading != nil {
			txt = cur.Kind.Heading.Text
			lvl = cur.Kind.Heading.Level
		}
		fsize := float32(20)
		fw := 600
		if lvl == 1 {
			fsize = 28
			fw = 600
		} else if lvl >= 3 {
			fsize = 16
			fw = 500
		}
		display := txt
		fg := p.Ink
		if strings.TrimSpace(display) == "" {
			display = locales.NotesEmptyTitlePlaceholder()
			fg = p.Faint
		}
		myui.Box().Label("notes-block-" + cur.ID).Style(hoverBlockStyle...).
			OnClick(func() { beginEdit(cur.ID, txt) }).
			Children(func() {
				myui.Text(display).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(fsize), style.FontWeight(fw), style.TextColor(fg))
			})
	case protocol.BlockKindTypeTodo:
		checked := cur.Kind.Todo != nil && cur.Kind.Todo.Checked
		txt := ""
		if cur.Kind.Todo != nil {
			txt = cur.Kind.Todo.Text
		}
		myui.Row().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.MinHeight(26), style.Padding(3, 6), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Gap(8), style.Align(style.Center)).Children(func() {
			myui.ButtonBase().
				Label("notes-todo-toggle-"+cur.ID).
				Style(style.Width(16), style.Height(16), style.Radius(components.DefaultRadii.SM), style.Background(p.Page), style.BorderWidth(1.2), style.BorderColor(p.LineStrong), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).
				OnClick(func() {
					next := !checked
					st.mu.Lock()
					for i := range st.DocBlocks {
						if st.DocBlocks[i].ID == cur.ID && st.DocBlocks[i].Kind.Todo != nil {
							st.DocBlocks[i].Kind.Todo.Checked = next
							break
						}
					}
					st.mu.Unlock()
					_ = st.applyDocOpsRPC(s, noteID, []protocol.DocMutationOp{{
						Op: protocol.DocMutationOpUpdateBlock,
						UpdateBlock: &protocol.DocMutationUpdateBlock{
							Block: protocol.DocBlock{
								ID:   cur.ID,
								Kind: protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: next, Text: txt}},
							},
						},
					}}, "toggle todo "+cur.ID)
					st.bumpDoc(s)
				}).
				Children(func() {
					if checked {
						components.Icon("check", 11, p.Accent)
					}
				})
			myui.Box().Style(style.Grow(1), style.MinHeight(20), style.Cursor(style.CursorText)).OnClick(func() { beginEdit(cur.ID, txt) }).Children(func() {
				disp := txt
				fg := p.Ink
				if strings.TrimSpace(disp) == "" {
					disp = locales.NotesTodoItemPlaceholder()
					fg = p.Faint
				} else if checked {
					fg = p.Faint
				}
				myui.Text(disp).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.TextColor(fg))
			})
		})
	case protocol.BlockKindTypeCallout:
		txt := ""
		title := locales.NotesCallout()
		if cur.Kind.Callout != nil {
			txt = cur.Kind.Callout.Text
			if cur.Kind.Callout.Title != nil && *cur.Kind.Callout.Title != "" {
				title = *cur.Kind.Callout.Title
			}
		}
		myui.Column().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.Padding(8, 12, 8, 9), style.Gap(4), style.Radius(components.DefaultRadii.SM), style.Background(p.Wheat.Alpha(0.08)), style.BorderWidth(0, 0, 0, 3), style.BorderColor(p.Wheat), style.Cursor(style.CursorText)).
			OnClick(func() { beginEdit(cur.ID, txt) }).
			Children(func() {
				myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
				disp := txt
				fg := p.Ink
				if strings.TrimSpace(disp) == "" {
					disp = locales.NotesEditCallout()
					fg = p.Faint
				}
				myui.Text(disp).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.TextColor(fg))
			})
	case protocol.BlockKindTypeQuote:
		txt := ""
		if cur.Kind.Quote != nil {
			txt = cur.Kind.Quote.Text
		}
		myui.Column().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.PaddingLeft(12), style.PaddingY(4), style.BorderWidth(0, 0, 0, 2), style.BorderColor(p.Accent), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorText)).
			OnClick(func() { beginEdit(cur.ID, txt) }).
			Children(func() {
				disp := txt
				fg := p.Muted
				if strings.TrimSpace(disp) == "" {
					disp = locales.NotesQuote()
					fg = p.Faint
				}
				myui.Text(disp).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.Italic(true), style.TextColor(fg))
			})
	case protocol.BlockKindTypeCode:
		code := ""
		lang := "text"
		if cur.Kind.Code != nil {
			code = cur.Kind.Code.Code
			if cur.Kind.Code.Language != nil && *cur.Kind.Code.Language != "" {
				lang = *cur.Kind.Code.Language
			}
		}
		myui.Box().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.Radius(components.DefaultRadii.SM), style.Cursor(style.CursorText)).
			OnClick(func() { beginEdit(cur.ID, code) }).
			Children(func() {
				myui.Box().IgnoreInput(true).Style(style.Width(style.Percent(100))).Children(func() {
					widgets.CodeBlock(p, widgets.CodeBlockOptions{
						Language:        lang,
						Code:            code,
						ShowLineNumbers: true,
					})
				})
			})
	case protocol.BlockKindTypeBulleted:
		txt := ""
		if cur.Kind.Bulleted != nil {
			txt = cur.Kind.Bulleted.Text
		}
		myui.Row().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.MinHeight(26), style.Gap(8), style.Padding(3, 6, 3, 10), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Align(style.Start), style.Cursor(style.CursorText)).
			OnClick(func() { beginEdit(cur.ID, txt) }).
			Children(func() {
				myui.Text("•").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.TextColor(p.Muted), style.NoShrink(true))
				myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					renderNotesRichInlineTextPlaceholder(p, txt, locales.NotesBulletedItemPlaceholder())
				})
			})
	case protocol.BlockKindTypeNumbered:
		txt := ""
		if cur.Kind.Numbered != nil {
			txt = cur.Kind.Numbered.Text
		}
		ord := max(numberedOrdinal, 1)
		myui.Row().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.MinHeight(26), style.Gap(8), style.Padding(3, 6, 3, 10), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Align(style.Start), style.Cursor(style.CursorText)).
			OnClick(func() { beginEdit(cur.ID, txt) }).
			Children(func() {
				myui.Text(fmt.Sprintf("%d.", ord)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Muted), style.NoShrink(true))
				myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					renderNotesRichInlineTextPlaceholder(p, txt, locales.NotesNumberedItemPlaceholder())
				})
			})
	case protocol.BlockKindTypeDivider:
		myui.Row().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center), style.PaddingY(6)).Children(func() {
			myui.Box().Style(style.Grow(1)).Children(func() {
				components.Divider(p)
			})
			components.ActionButton("×", components.ButtonGhost, p).
				Label("notes-block-delete-" + cur.ID).
				OnClick(func() { st.deleteDocBlockRPC(s, noteID, cur.ID) })
		})
	case protocol.BlockKindTypeTable:
		if cur.Kind.Table != nil {
			tbl := cur.Kind.Table
			st.mu.Lock()
			activeCell := st.editingTableCell
			st.mu.Unlock()
			commitTableCell := func(rowIdx, colIdx int, val string) {
				st.mu.Lock()
				prev := cloneDocBlocksSlice(st.DocBlocks)
				nextTbl := *tbl
				nextTbl.Headers = append([]string(nil), tbl.Headers...)
				nextTbl.Rows = make([][]string, len(tbl.Rows))
				for ri, rr := range tbl.Rows {
					nextTbl.Rows[ri] = append([]string(nil), rr...)
				}
				if rowIdx < 0 && colIdx >= 0 && colIdx < len(nextTbl.Headers) {
					nextTbl.Headers[colIdx] = val
				} else if rowIdx >= 0 && rowIdx < len(nextTbl.Rows) && colIdx >= 0 && colIdx < len(nextTbl.Rows[rowIdx]) {
					nextTbl.Rows[rowIdx][colIdx] = val
				}
				nextBlocks := note.ReplaceBlockByID(st.DocBlocks, cur.ID, func(b *protocol.DocBlock) protocol.DocBlock {
					cp := *b
					cp.Kind = protocol.BlockKind{Type: protocol.BlockKindTypeTable, Table: &nextTbl}
					return cp
				})
				st.editingTableCell = ""
				st.mu.Unlock()
				st.commitDocBlocksMutationRPC(s, noteID, prev, nextBlocks, "edit table cell", platform.IsAppRunning())
				st.bumpDoc(s)
			}
			myui.Column().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
				myui.Column().Style(
					style.Width(style.Percent(100)),
					style.Radius(components.DefaultRadii.LG),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).Children(func() {
					if len(tbl.Headers) > 0 {
						myui.Row().Style(style.Width(style.Percent(100)), style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).Children(func() {
							for ci, h := range tbl.Headers {
								colIdx := ci
								hdr := h
								cellKey := fmt.Sprintf("%s:h:%d", cur.ID, colIdx)
								if activeCell == cellKey {
									in := myui.TextInput(st.tableCellDraft)
									in.OnSubmit(func() { commitTableCell(-1, colIdx, st.tableCellDraft.Get()) })
									in.Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.PaddingX(8), style.FontSize(12), style.TextColor(p.Ink)).
										AutoFocus(myui.FocusOptions{PreventScroll: true})
								} else {
									myui.Box().Style(style.Grow(1), style.MinWidth(0), style.Padding(6, 10), style.Cursor(style.CursorText)).
										OnClick(func() {
											st.tableCellDraft.Set(hdr)
											st.mu.Lock()
											st.editingTableCell = cellKey
											st.mu.Unlock()
											st.bumpDoc(s)
										}).
										Children(func() {
											myui.Text(hdr).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
										})
								}
							}
						})
					}
					for ri, row := range tbl.Rows {
						rowIdx := ri
						myui.Row().Style(style.Width(style.Percent(100)), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).Children(func() {
							for ci, cell := range row {
								colIdx := ci
								val := cell
								cellKey := fmt.Sprintf("%s:%d:%d", cur.ID, rowIdx, colIdx)
								if activeCell == cellKey {
									in := myui.TextInput(st.tableCellDraft)
									in.OnSubmit(func() { commitTableCell(rowIdx, colIdx, st.tableCellDraft.Get()) })
									in.Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.PaddingX(8), style.FontSize(12), style.TextColor(p.Ink)).
										AutoFocus(myui.FocusOptions{PreventScroll: true})
								} else {
									myui.Box().Style(style.Grow(1), style.MinWidth(0), style.Padding(6, 10), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorText)).
										OnClick(func() {
											st.tableCellDraft.Set(val)
											st.mu.Lock()
											st.editingTableCell = cellKey
											st.mu.Unlock()
											st.bumpDoc(s)
										}).
										Children(func() {
											disp := val
											if disp == "" {
												disp = " "
											}
											myui.Text(disp).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
										})
								}
							}
						})
					}
				})
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					components.ActionButton(locales.NotesRow(), components.ButtonGhost, p).
						Label("notes-table-add-row-" + cur.ID).
						OnClick(func() {
							st.mu.Lock()
							prev := cloneDocBlocksSlice(st.DocBlocks)
							nextTbl := *tbl
							cols := max(len(nextTbl.Headers), 1)
							nextTbl.Rows = append(append([][]string(nil), tbl.Rows...), make([]string, cols))
							nextBlocks := note.ReplaceBlockByID(st.DocBlocks, cur.ID, func(b *protocol.DocBlock) protocol.DocBlock {
								cp := *b
								cp.Kind = protocol.BlockKind{Type: protocol.BlockKindTypeTable, Table: &nextTbl}
								return cp
							})
							st.mu.Unlock()
							st.commitDocBlocksMutationRPC(s, noteID, prev, nextBlocks, "add table row", platform.IsAppRunning())
							st.bumpDoc(s)
						})
					components.ActionButton(locales.NotesAddTableColumn(), components.ButtonGhost, p).
						Label("notes-table-add-col-" + cur.ID).
						OnClick(func() {
							st.mu.Lock()
							prev := cloneDocBlocksSlice(st.DocBlocks)
							nextTbl := *tbl
							nextTbl.Headers = append(append([]string(nil), tbl.Headers...), fmt.Sprintf("Col %d", len(tbl.Headers)+1))
							nextTbl.Rows = make([][]string, len(tbl.Rows))
							for ri, rr := range tbl.Rows {
								nextTbl.Rows[ri] = append(append([]string(nil), rr...), "")
							}
							nextBlocks := note.ReplaceBlockByID(st.DocBlocks, cur.ID, func(b *protocol.DocBlock) protocol.DocBlock {
								cp := *b
								cp.Kind = protocol.BlockKind{Type: protocol.BlockKindTypeTable, Table: &nextTbl}
								return cp
							})
							st.mu.Unlock()
							st.commitDocBlocksMutationRPC(s, noteID, prev, nextBlocks, "add table col", platform.IsAppRunning())
							st.bumpDoc(s)
						})
					components.ActionButton(locales.CommonDelete(), components.ButtonGhost, p).
						Label("notes-block-delete-" + cur.ID).
						OnClick(func() { st.deleteDocBlockRPC(s, noteID, cur.ID) })
				})
			})
		}
	case protocol.BlockKindTypeToggle:
		title := ""
		if cur.Kind.Toggle != nil {
			title = cur.Kind.Toggle.Title
		}
		collapsed := cur.Collapsed != nil && *cur.Collapsed
		chev := "⌄"
		if collapsed {
			chev = "›"
		}
		myui.Row().Label("notes-block-" + cur.ID).Style(hoverBlockStyle...).
			OnClick(func() { beginEdit(cur.ID, title) }).
			Children(func() {
				myui.Text(chev+" "+title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
			})
	case protocol.BlockKindTypeBaseEmbed:
		targetID := "note-tracker"
		if cur.Kind.BaseEmbed != nil && cur.Kind.BaseEmbed.NoteId != "" {
			targetID = string(cur.Kind.BaseEmbed.NoteId)
		}
		st.mu.Lock()
		baseDoc := st.activeBaseDocLocked(targetID)
		st.mu.Unlock()

		myui.Column().Label("notes-block-"+cur.ID).Style(style.Padding(10), style.Gap(8), style.Radius(components.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Gap(8)).Children(func() {
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					components.Icon("catalog", 13, p.Accent)
					myui.Text(locales.NotesEmbeddedBase()+targetID).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
				})
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					fIn := myui.TextInput(st.BaseEmbedFilter)
					fIn.Placeholder(locales.NotesFilterRows2())
					fIn.Style(style.Width(130), style.Height(24), style.PaddingX(6), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(11), style.TextColor(p.Ink))
					fIn.Label("notes-base-embed-filter-" + cur.ID)
					components.ActionButton(locales.NotesOpenBase(), components.ButtonSecondary, p).
						Label("notes-open-base-embed-" + cur.ID).
						OnClick(func() {
							st.SelectedNoteID.Set(targetID)
							st.mu.Lock()
							st.ActiveTab = notesTabBase
							st.mu.Unlock()
							st.bump(s)
						})
				})
			})
			// Live filterable mini-table of rows from the embedded Base document
			if baseDoc != nil && len(baseDoc.Sheets) > 0 {
				sheet := baseDoc.Sheets[0]
				titleCol := firstTitleColumn(sheet.Columns)
				statusCol := firstColumnOfKind(sheet.Columns, protocol.BaseColumnKindSelect)
				myui.Column().Label("notes-base-embed-rows-"+cur.ID).Style(style.Gap(4), style.Width(style.Percent(100))).Children(func() {
					myui.Dynamic(func() {
						filterQ := strings.ToLower(strings.TrimSpace(st.BaseEmbedFilter.Get()))
						for _, rawRow := range sheet.Rows {
							evalRow := note.EvaluateRowFormulas(sheet.Columns, rawRow)
							title := evalRow.ID
							if titleCol != nil {
								if t := note.CellAsText(evalRow.Cells[titleCol.ID]); t != "" {
									title = t
								}
							}
							statusVal := ""
							if statusCol != nil {
								statusVal = note.CellAsText(evalRow.Cells[statusCol.ID])
							}
							if filterQ != "" && !strings.Contains(strings.ToLower(title+" "+statusVal), filterQ) {
								continue
							}
							rowID := evalRow.ID
							myui.ButtonBase().
								Label("base-embed-row-"+cur.ID+"-"+rowID).
								Style(
									style.Direction(style.Horizontal),
									style.Width(style.Percent(100)),
									style.Padding(6, 8, 6, 8),
									style.Justify(style.SpaceBetween),
									style.Align(style.Center),
									style.Radius(components.DefaultRadii.MD),
									style.Background(p.Page),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
									style.Cursor(style.CursorPointer),
								).
								OnClick(func() {
									st.BaseSelectedID.Set(rowID)
									st.SelectedNoteID.Set(targetID)
									st.mu.Lock()
									st.ActiveTab = notesTabBase
									st.mu.Unlock()
									st.bump(s)
								}).
								Children(func() {
									myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
									if statusVal != "" {
										components.Tag(baseStatusDisplay(statusVal), baseSelectTone(statusVal), p)
									}
								})
						}
					})
				})
			}
		})
	case protocol.BlockKindTypeMotionScene:
		title := locales.NotesDollyMotionBlock()
		if cur.Kind.MotionScene != nil && cur.Kind.MotionScene.Title != nil && *cur.Kind.MotionScene.Title != "" {
			title = *cur.Kind.MotionScene.Title
		}
		st.mu.Lock()
		playing := st.MotionBlockPlaying[cur.ID]
		spec := st.DollySpec
		tSecs := st.DollyTimeSecs
		st.mu.Unlock()
		myui.Column().Label("notes-block-"+cur.ID).Style(style.Padding(10), style.Gap(8), style.Radius(components.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					components.Icon("video", 13, p.Accent)
					myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
				})
				playLbl := locales.CommonPlay()
				if playing {
					playLbl = locales.CommonPause()
				}
				components.ActionButton(playLbl, components.ButtonSecondary, p).
					Label("notes-dolly-block-toggle-" + cur.ID).
					OnClick(func() {
						st.mu.Lock()
						next := !st.MotionBlockPlaying[cur.ID]
						st.MotionBlockPlaying[cur.ID] = next
						if next {
							st.DollyTimeSecs += 0.25
						}
						st.mu.Unlock()
						st.bump(s)
					})
			})
			specCopy := spec
			myui.Box().Style(style.Width(style.Percent(100)), style.Height(160), style.Radius(components.DefaultRadii.LG), style.Overflow(style.Clip)).Children(func() {
				surfaces.DollyHost(p, playing, func(painter *myui.Painter, viewport myui.Rect, _ surfaces.CameraState) {
					dolly.PaintFrame(painter, viewport, &specCopy, tSecs, p.Dark)
				})
			})
		})
	case protocol.BlockKindTypeEmbed:
		urlStr := ""
		title := ""
		desc := ""
		if cur.Kind.Embed != nil {
			urlStr = cur.Kind.Embed.Url
			if cur.Kind.Embed.Meta != nil {
				if cur.Kind.Embed.Meta.Title != nil {
					title = *cur.Kind.Embed.Meta.Title
				}
				if cur.Kind.Embed.Meta.Description != nil {
					desc = *cur.Kind.Embed.Meta.Description
				}
			}
		}
		if title == "" {
			title = urlStr
		}
		myui.Column().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.Padding(10), style.Gap(4), style.Radius(components.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer)).
			OnClick(func() { beginEdit(cur.ID, urlStr) }).
			Children(func() {
				myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
				if desc != "" {
					myui.Text(desc).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
				}
				myui.Text(urlStr).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Accent))
			})
	case protocol.BlockKindTypeMedia:
		src := ""
		capTxt := ""
		if cur.Kind.Media != nil {
			src = cur.Kind.Media.Src
			if cur.Kind.Media.Caption != nil {
				capTxt = *cur.Kind.Media.Caption
			}
		}
		myui.Row().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.Padding(10), style.Gap(8), style.Align(style.Center), style.Radius(components.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer)).
			OnClick(func() { beginEdit(cur.ID, capTxt) }).
			Children(func() {
				components.Icon("media", 14, p.Accent)
				myui.Text(src+" "+capTxt).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
			})
	default:
		txt, _ := cur.Kind.PrimaryText()
		myui.Box().Label("notes-block-" + cur.ID).Style(hoverBlockStyle...).
			OnClick(func() { beginEdit(cur.ID, txt) }).
			Children(func() {
				renderNotesRichInlineTextPlaceholder(p, txt, locales.NotesClickToWritePrompt())
			})
	}
}

func renderNotesRichInlineText(p components.Palette, txt string) {
	renderNotesRichInlineTextPlaceholder(p, txt, "")
}

func renderNotesRichInlineTextPlaceholder(p components.Palette, txt, placeholder string) {
	if strings.TrimSpace(txt) == "" && placeholder != "" {
		myui.Text(placeholder).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.LineHeight(1.6), style.TextColor(p.Faint))
		return
	}
	if strings.ContainsAny(txt, "*`[") || strings.Contains(txt, "\n") {
		mymd.View(txt, surfaces.PapertrailsMarkdownOptions(p)).
			IgnoreInput(true).
			Style(style.Width(style.Percent(100)))
		return
	}
	myui.Text(txt).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.LineHeight(1.6), style.TextColor(p.Ink))
}

func renderNotesMorePopover(p components.Palette, s *shell.Shell, st *notesViewState, activeEntry noteEntry) {
	myui.Row().
		Label("notes-more-popover").
		Style(
			style.PaddingX(16),
			style.PaddingY(8),
			style.Gap(6),
			style.Wrap(true),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			components.ActionButton(locales.NotesCover(), components.ButtonSecondary, p).
				Label("notes-menu-cover").
				OnClick(func() {
					st.mu.Lock()
					st.CoverPickerOpen = !st.CoverPickerOpen
					st.MoreMenuOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
			components.ActionButton(locales.NotesSlashBlock(), components.ButtonSecondary, p).
				Label("notes-menu-slash").
				OnClick(func() {
					st.mu.Lock()
					st.SlashMenuOpen = !st.SlashMenuOpen
					st.MoreMenuOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
			components.ActionButton(locales.NotesUnfurlUrl(), components.ButtonSecondary, p).
				Label("notes-menu-unfurl").
				OnClick(func() {
					st.mu.Lock()
					st.UnfurlOpen = !st.UnfurlOpen
					st.MoreMenuOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
			components.ActionButton(locales.NotesImportAsset(), components.ButtonSecondary, p).
				Label("notes-menu-asset").
				OnClick(func() {
					st.mu.Lock()
					st.AssetPanelOpen = !st.AssetPanelOpen
					st.MoreMenuOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
			components.ActionButton(locales.NotesExportHtml(), components.ButtonSecondary, p).
				Label("notes-menu-export-html").
				OnClick(func() {
					st.exportHTMLRPC(s, activeEntry.ID)
				})
			components.ActionButton(locales.NotesDirectoryFiles(), components.ButtonSecondary, p).
				Label("notes-menu-files").
				OnClick(func() {
					st.listNoteFilesRPC(s, activeEntry.ID)
				})
			components.ActionButton(locales.NotesChart(), components.ButtonGhost, p).
				Label("notes-tab-chart").
				OnClick(func() {
					st.mu.Lock()
					st.ActiveTab = notesTabChart
					st.MoreMenuOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
			components.ActionButton("Dolly", components.ButtonGhost, p).
				Label("notes-tab-dolly").
				OnClick(func() {
					st.mu.Lock()
					st.ActiveTab = notesTabDolly
					st.MoreMenuOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
		})
}

func renderNotesCoverPicker(p components.Palette, s *shell.Shell, st *notesViewState, activeEntry noteEntry) {
	st.mu.Lock()
	curPreset := st.CoverPreset
	st.mu.Unlock()

	myui.Row().
		Label("notes-cover-picker").
		Style(
			style.PaddingX(16),
			style.PaddingY(8),
			style.Gap(8),
			style.Wrap(true),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Text(locales.NotesCover2()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
			presets := []struct {
				key   string
				id    string
				label string
			}{
				{"preset:morning", "morning", locales.NotesMorning()},
				{"preset:day", "day", locales.NotesDay()},
				{"preset:evening", "evening", locales.NotesEvening()},
				{"preset:night", "night", locales.NotesNight()},
				{"preset:paper", "paper", locales.NotesPaper()},
			}
			for _, pr := range presets {
				cur := pr
				kind := components.ButtonSecondary
				if curPreset == cur.key {
					kind = components.ButtonPrimary
				}
				components.ActionButton(cur.label, kind, p).
					Label("notes-cover-preset-" + cur.id).
					OnClick(func() {
						st.setCoverRPC(s, activeEntry.ID, cur.key, false)
					})
			}
			inp := myui.TextInput(st.CoverCustomInput)
			inp.Placeholder(locales.NotesAssetCustomPng())
			inp.Style(style.Width(150), style.Height(26), style.PaddingX(8), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(11), style.TextColor(p.Ink))
			inp.Label("notes-cover-custom-input")
			components.ActionButton(locales.NotesApplyAsset(), components.ButtonSecondary, p).
				Label("notes-cover-apply-custom").
				OnClick(func() {
					val := strings.TrimSpace(st.CoverCustomInput.Get())
					if val == "" {
						val = "asset/cover.png"
					}
					st.setCoverRPC(s, activeEntry.ID, val, false)
				})
			components.ActionButton(locales.NotesClear(), components.ButtonGhost, p).
				Label("notes-cover-clear").
				OnClick(func() {
					st.setCoverRPC(s, activeEntry.ID, "", true)
				})
		})
}

func renderNotesSlashMenu(p components.Palette, s *shell.Shell, st *notesViewState, activeEntry noteEntry) {
	myui.Row().
		Label("notes-slash-menu").
		KeepFocus().
		Style(
			style.PaddingX(16),
			style.PaddingY(8),
			style.Gap(6),
			style.Wrap(true),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Text(locales.NotesInsertBlock()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
			items := []struct {
				id    string
				label string
				kind  protocol.BlockKindType
			}{
				{"h2", "H2 " + locales.NotesHeading(), protocol.BlockKindTypeHeading},
				{"bulleted", "• " + locales.NotesBulletedItemPlaceholder(), protocol.BlockKindTypeBulleted},
				{"numbered", "1. " + locales.NotesNumberedItemPlaceholder(), protocol.BlockKindTypeNumbered},
				{"todo", locales.NotesTodo(), protocol.BlockKindTypeTodo},
				{"callout", locales.NotesCallout2(), protocol.BlockKindTypeCallout},
				{"quote", locales.NotesQuote(), protocol.BlockKindTypeQuote},
				{"code", locales.NotesCode(), protocol.BlockKindTypeCode},
				{"table", locales.NotesTable(), protocol.BlockKindTypeTable},
				{"toggle", locales.NotesToggle(), protocol.BlockKindTypeToggle},
				{"divider", "---", protocol.BlockKindTypeDivider},
				{"base", locales.NotesBaseembed(), protocol.BlockKindTypeBaseEmbed},
				{"dolly", locales.NotesDollymotion(), protocol.BlockKindTypeMotionScene},
				{"prose", locales.NotesParagraph(), protocol.BlockKindTypeProse},
			}
			for _, it := range items {
				cur := it
				components.ActionButton(cur.label, components.ButtonSecondary, p).
					Label("notes-slash-" + cur.id).
					OnClick(func() {
						st.insertSlashBlockRPC(s, activeEntry.ID, cur.kind)
					})
			}
			components.ActionButton(locales.CommonClose(), components.ButtonGhost, p).
				Label("notes-slash-close").
				OnClick(func() {
					st.mu.Lock()
					st.SlashMenuOpen = false
					st.mu.Unlock()
					st.bumpChrome(s)
				})
		})
}

func renderNotesUnfurlBar(p components.Palette, s *shell.Shell, st *notesViewState, activeEntry noteEntry) {
	myui.Row().
		Label("notes-unfurl-bar").
		Style(
			style.PaddingX(16),
			style.PaddingY(8),
			style.Gap(8),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Text(locales.NotesUnfurlUrl2()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
			inp := myui.TextInput(st.UnfurlURL)
			inp.Placeholder("https://github.com/...")
			inp.Style(style.Grow(1), style.Height(28), style.PaddingX(8), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(12), style.TextColor(p.Ink))
			inp.Label("notes-unfurl-input")
			components.ActionButton(locales.NotesUnfurl(), components.ButtonPrimary, p).Label("notes-unfurl-submit").OnClick(func() {
				u := strings.TrimSpace(st.UnfurlURL.Get())
				if u == "" {
					u = "https://vibevalley.dev/docs"
				}
				st.unfurlURLRPC(s, activeEntry.ID, u)
			})
			components.ActionButton(locales.CommonClose(), components.ButtonGhost, p).
				Label("notes-unfurl-close").
				OnClick(func() {
					st.mu.Lock()
					st.UnfurlOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
		})
}

func renderNotesAssetDrawer(p components.Palette, s *shell.Shell, st *notesViewState, activeEntry noteEntry) {
	st.mu.Lock()
	atts := append([]noteAttachmentItem(nil), st.Attachments...)
	setAsCover := st.AssetSetAsCover
	st.mu.Unlock()

	myui.Column().
		Label("notes-asset-panel").
		Style(
			style.PaddingX(16),
			style.PaddingY(10),
			style.Gap(8),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				myui.Text(locales.NotesImportImageAttachment()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
				inp := myui.TextInput(st.AssetPathInput)
				inp.Placeholder(locales.NotesLocalFilePathOptional())
				inp.Style(style.Grow(1), style.Height(28), style.PaddingX(8), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(12), style.TextColor(p.Ink))
				inp.Label("notes-asset-path-input")
				components.ActionButton(locales.NotesPickFile(), components.ButtonSecondary, p).
					Label("notes-asset-pick").
					OnClick(func() {
						if s != nil {
							if res, err := s.DispatchHostOp(context.Background(), protocol.HostOp{Op: protocol.HostOpPickFile}); err == nil && len(res.Payload) > 0 {
								var paths []string
								if json.Unmarshal(res.Payload, &paths) == nil && len(paths) > 0 {
									st.AssetPathInput.Set(paths[0])
									st.bump(s)
								}
							}
						}
					})
				components.ActionButton(locales.NotesUploadImport(), components.ButtonPrimary, p).Label("notes-asset-import-submit").OnClick(func() {
					st.uploadAndImportAttachmentRPC(s, activeEntry.ID, st.AssetPathInput.Get(), setAsCover)
				})
				components.ActionButton(locales.CommonClose(), components.ButtonGhost, p).
					Label("notes-asset-close").
					OnClick(func() {
						st.mu.Lock()
						st.AssetPanelOpen = false
						st.mu.Unlock()
						st.bump(s)
					})
			})
			if len(atts) > 0 {
				myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
					for i, att := range atts {
						cur := att
						myui.Row().Style(style.PaddingX(8), style.PaddingY(4), style.Gap(6), style.Align(style.Center), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
							myui.Text(cur.Name+" -> "+cur.AssetPath).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Ink))
							components.ActionButton(locales.NotesSetCover(), components.ButtonGhost, p).
								Label(fmt.Sprintf("notes-asset-cover-%d", i)).
								OnClick(func() {
									st.setCoverRPC(s, activeEntry.ID, cur.AssetPath, false)
								})
							if cur.LocalPath != "" {
								components.ActionButton(locales.NotesOpen(), components.ButtonGhost, p).
									Label(fmt.Sprintf("notes-asset-open-%d", i)).
									OnClick(func() {
										if s != nil {
											_, _ = s.DispatchHostOp(context.Background(), protocol.HostOp{
												Op:       protocol.HostOpOpenFile,
												OpenFile: &protocol.HostOpenFilePayload{Path: cur.LocalPath},
											})
										}
									})
							}
						})
					}
				})
			}
		})
}

func renderNotesHistoryDrawer(p components.Palette, s *shell.Shell, st *notesViewState, activeEntry noteEntry) {
	st.mu.Lock()
	entries := append([]protocol.NoteHistoryEntry(nil), st.HistoryEntries...)
	selected := st.HistorySelected
	preview := st.HistoryPreview
	st.mu.Unlock()

	myui.Column().
		Label("notes-history-drawer").
		Style(
			style.Width(300),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Padding(12),
			style.Gap(10),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
				myui.Text(locales.NotesRevisionsHistory()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
				components.ActionButton(locales.CommonClose(), components.ButtonGhost, p).
					Label("notes-history-close").
					OnClick(func() {
						st.mu.Lock()
						st.HistoryOpen = false
						st.mu.Unlock()
						st.bump(s)
					})
			})
			myui.Column().Style(style.Grow(1), style.Overflow(style.Scroll), style.Gap(6)).Children(func() {
				for i, entry := range entries {
					cur := entry
					bg := p.Page
					if cur.Frontiers == selected {
						bg = p.Selected
					}
					summary := cur.Origin
					if cur.Summary != nil && *cur.Summary != "" {
						summary = *cur.Summary
					}
					myui.ButtonBase().
						Label(fmt.Sprintf("notes-history-item-%d", i)).
						Style(
							style.Direction(style.Vertical),
							style.Width(style.Percent(100)),
							style.Padding(8),
							style.Gap(3),
							style.Align(style.Start),
							style.Radius(components.DefaultRadii.LG),
							style.Background(bg),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							st.previewHistoryRPC(s, activeEntry.ID, cur.Frontiers)
						}).
						Children(func() {
							myui.Text(cur.Author+" · "+nfTruncateRunes(cur.Frontiers, 18)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Ink))
							myui.Text(summary).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
						})
				}
			})
			if preview != nil {
				myui.Column().
					Label("notes-history-preview").
					Style(style.Padding(8), style.Gap(6), style.Radius(components.DefaultRadii.LG), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).
					Children(func() {
						myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
							myui.Text(locales.NotesSnapshotPreview()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
							components.ActionButton(locales.NotesRestore(), components.ButtonPrimary, p).Label("notes-history-restore").OnClick(func() {
								st.restoreHistoryRPC(s, activeEntry.ID, preview.Frontiers)
							})
						})
						if len(preview.Files) > 0 {
							myui.Text(preview.Files[0].Path).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Accent))
							myui.Text(nfTruncateRunes(preview.Files[0].Content, 160)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
						}
					})
			}
		})
}
