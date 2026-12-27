package notes

import (
	"fmt"
	"strings"

	bizblock "vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type notesMentionItem struct {
	id    string
	token string
}

var notesMentionItems = []notesMentionItem{
	{"issue-5", "@issue #5"},
	{"issue-14", "@issue #14"},
	{"agent-shenkuo", "@agent 沈括"},
	{"agent-linhui", "@agent 林徽"},
}

func (st *Page) insertSlashBlockRPC(s *state.App, noteID string, kind protocol.BlockKindType) protocol.DocBlock {
	st.NextBlockSeq++
	blockID := fmt.Sprintf("blk_%d", st.NextBlockSeq)
	afterID := st.SlashAfterBlockID
	activeEditID := st.EditingBlockID
	replaceSlashTrigger := false
	if activeEditID != "" && afterID == activeEditID && note.FindBlock(st.DocBlocks, activeEditID) != nil {
		if strings.HasPrefix(strings.TrimSpace(st.EditDraft.Get()), "/") && len(strings.TrimSpace(st.EditDraft.Get())) <= 24 {
			replaceSlashTrigger = true
		}
	}
	var blk protocol.DocBlock
	switch kind {
	case protocol.BlockKindTypeHeading:
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 2, Text: ""}},
		}
		if !replaceSlashTrigger {
			blk.Kind.Heading.Text = locales.NotesNewSectionTitle()
		}
	case protocol.BlockKindTypeBulleted:
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: ""}},
		}
	case protocol.BlockKindTypeNumbered:
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeNumbered, Numbered: &protocol.BlockText{Text: ""}},
		}
	case protocol.BlockKindTypeTodo:
		txt := locales.NotesNewTodoItem()
		if replaceSlashTrigger {
			txt = ""
		}
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: false, Text: txt}},
		}
	case protocol.BlockKindTypeCallout:
		title := locales.NotesCalloutTitle()
		txt := locales.NotesCalloutBody()
		if replaceSlashTrigger {
			txt = ""
		}
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeCallout, Callout: &protocol.BlockCallout{Tone: protocol.CalloutToneTip, Title: &title, Text: txt}},
		}
	case protocol.BlockKindTypeQuote:
		attr := locales.NotesQuoteAttribution()
		txt := locales.NotesQuoteBody()
		if replaceSlashTrigger {
			txt = ""
		}
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeQuote, Quote: &protocol.BlockQuote{Text: txt, Attribution: &attr}},
		}
	case protocol.BlockKindTypeCode:
		lang := "go"
		codeTxt := ""
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeCode, Code: &protocol.BlockCode{Language: &lang, Code: codeTxt}},
		}
	case protocol.BlockKindTypeDivider:
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeDivider},
		}
	case protocol.BlockKindTypeTable:
		blk = protocol.DocBlock{
			ID: blockID,
			Kind: protocol.BlockKind{
				Type: protocol.BlockKindTypeTable,
				Table: &protocol.BlockTable{
					Headers: []string{locales.NotesTableColItem(), locales.NotesTableColStatus(), locales.NotesTableColNotes()},
					Rows:    [][]string{{"", "", ""}},
				},
			},
		}
	case protocol.BlockKindTypeToggle:
		blk = protocol.DocBlock{
			ID:        blockID,
			Collapsed: new(false),
			Kind:      protocol.BlockKind{Type: protocol.BlockKindTypeToggle, Toggle: &protocol.BlockToggle{Title: locales.NotesToggleDefaultTitle()}},
		}
	case protocol.BlockKindTypeBaseEmbed:
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeBaseEmbed, BaseEmbed: &protocol.BlockBaseEmbed{}},
		}
	case protocol.BlockKindTypeMotionScene:
		title := locales.NotesMotionDemoTitle()
		dur := protocol.JsNumber(3.0)
		h := uint32(180)
		blk = protocol.DocBlock{
			ID: blockID,
			Kind: protocol.BlockKind{
				Type: protocol.BlockKindTypeMotionScene,
				MotionScene: &protocol.BlockMotionScene{
					Title:        &title,
					Source:       "scene('motion-embed', { duration: 3 })",
					DurationSecs: &dur,
					Height:       &h,
				},
			},
		}
	case protocol.BlockKindTypeProse:
		txt := locales.NotesNewParagraphText()
		if replaceSlashTrigger {
			txt = ""
		}
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: txt}},
		}
	default:
		blk = bizblock.DefaultBlockForKind(kind)
		blk.ID = blockID
	}

	var ops []protocol.DocMutationOp
	var focusID string
	var focusDraft string
	if replaceSlashTrigger {
		// Replace the trigger block's kind in place while keeping its block ID.
		blk.ID = activeEditID
		st.DocBlocks = note.ReplaceBlockByID(st.DocBlocks, activeEditID, func(_ *protocol.DocBlock) protocol.DocBlock {
			return blk
		})
		ops = []protocol.DocMutationOp{{
			Op:          protocol.DocMutationOpUpdateBlock,
			UpdateBlock: &protocol.DocMutationUpdateBlock{Block: blk},
		}}
		if isDocBlockEditableKind(kind) {
			focusID = blk.ID
			focusDraft = docBlockPlainText(blk)
			st.EditingBlockID = focusID
			st.pendingCaret = -1
			st.docSave.ResetClean(false)
		} else {
			st.EditingBlockID = ""
		}
	} else {
		var afterPtr *string
		if afterID != "" && note.FindBlock(st.DocBlocks, afterID) != nil {
			afterPtr = &afterID
		}
		st.DocBlocks = note.InsertBlockAfter(st.DocBlocks, afterPtr, blk)
		ops = []protocol.DocMutationOp{{
			Op: protocol.DocMutationOpInsertBlock,
			InsertBlock: &protocol.DocMutationInsertBlock{
				Block:        blk,
				AfterBlockId: afterPtr,
			},
		}}
		if isDocBlockEditableKind(kind) {
			focusID = blk.ID
			focusDraft = docBlockPlainText(blk)
			st.EditingBlockID = focusID
			st.pendingCaret = -1
			st.docSave.ResetClean(false)
		}
	}
	st.SlashMenuOpen = false
	st.MentionMenuOpen = false
	st.SlashAfterBlockID = ""
	st.LastStatusMsg = locales.NotesInsertedBlock(string(kind))

	if focusID != "" {
		st.EditDraft.Set(focusDraft)
	}
	_ = st.applyDocOpsRPC(s, noteID, ops, "insert "+string(kind))
	st.emitPresenceAsync(s, noteID, blk.ID, "inserting")
	st.bump(s)
	return blk
}

func (st *Page) deleteDocBlockRPC(s *state.App, noteID, blockID string) {
	st.DocBlocks = note.DeleteBlockByID(st.DocBlocks, blockID)
	if st.EditingBlockID == blockID {
		st.EditingBlockID = ""
		st.pendingCaret = -1
		st.docSave.ResetClean(false)
	}
	if strings.HasPrefix(st.editingTableCell, blockID+":") {
		st.editingTableCell = ""
	}
	st.LastStatusMsg = locales.NotesBlockDeleted(blockID)

	op := protocol.DocMutationOp{
		Op:          protocol.DocMutationOpDeleteBlock,
		DeleteBlock: &protocol.DocMutationDeleteBlock{BlockId: blockID},
	}
	_ = st.applyDocOpsRPC(s, noteID, []protocol.DocMutationOp{op}, "delete block "+blockID)
	st.emitPresenceAsync(s, noteID, blockID, "deleted")
	st.bumpDoc(s)
}

func (st *Page) moveDocBlockRPC(s *state.App, noteID, blockID string, delta int) bool {
	idx := -1
	for i := range st.DocBlocks {
		if st.DocBlocks[i].ID == blockID {
			idx = i
			break
		}
	}
	target := idx + delta
	if idx < 0 || target < 0 || target >= len(st.DocBlocks) {
		return false
	}
	st.DocBlocks[idx], st.DocBlocks[target] = st.DocBlocks[target], st.DocBlocks[idx]
	var afterID *string
	if target > 0 {
		prev := st.DocBlocks[target-1].ID
		afterID = &prev
	}
	st.LastStatusMsg = locales.NotesBlockMoved(blockID)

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

func (st *Page) duplicateDocBlockRPC(s *state.App, noteID, blockID string) protocol.DocBlock {
	idx := -1
	for i := range st.DocBlocks {
		if st.DocBlocks[i].ID == blockID {
			idx = i
			break
		}
	}
	if idx < 0 {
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
	st.LastStatusMsg = locales.NotesBlockDuplicated(clone.ID)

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

func (st *Page) convertDocBlockTypeRPC(s *state.App, noteID, blockID string, target protocol.BlockKindType) bool {
	idx := -1
	for i := range st.DocBlocks {
		if st.DocBlocks[i].ID == blockID {
			idx = i
			break
		}
	}
	if idx < 0 {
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
		txt = locales.NotesNewBlockText()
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
		title := locales.NotesTipTitle()
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeCallout, Callout: &protocol.BlockCallout{Tone: protocol.CalloutToneTip, Title: &title, Text: txt}}
	case protocol.BlockKindTypeQuote:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeQuote, Quote: &protocol.BlockQuote{Text: txt}}
	case protocol.BlockKindTypeCode:
		lang := "go"
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeCode, Code: &protocol.BlockCode{Language: &lang, Code: txt}}
	case protocol.BlockKindTypeToggle:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeToggle, Toggle: &protocol.BlockToggle{Title: txt}}
	case protocol.BlockKindTypeBaseEmbed:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeBaseEmbed, BaseEmbed: &protocol.BlockBaseEmbed{}}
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
	st.LastStatusMsg = locales.NotesConvertedTo(string(target))

	_ = st.applyDocOpsRPC(s, noteID, []protocol.DocMutationOp{{
		Op:          protocol.DocMutationOpUpdateBlock,
		UpdateBlock: &protocol.DocMutationUpdateBlock{Block: updatedBlk},
	}}, "convert block "+blockID)
	st.bumpDoc(s)
	return true
}

func (st *Page) applyInlineFormat(s *state.App, blockID, format string) {
	cur := st.EditDraft.Get()
	if cur == "" {
		cur = locales.NotesSelectedText()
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
		st.NextBlockSeq++
		sugID := fmt.Sprintf("sug-inline-%d", st.NextBlockSeq)
		st.Suggestions = append([]noteSuggestionItem{{
			ID:         sugID,
			NoteID:     st.SelectedNoteID.Peek(),
			Origin:     "human:" + sugID,
			Author:     "user",
			Path:       "structure/doc.json",
			BlockKey:   blockID,
			Summary:    locales.NotesSuggestionSummary(design.TruncateRunes(cur, 24)),
			BeforeText: cur,
			AfterText:  cur,
			Status:     "pending",
		}}, st.Suggestions...)
		st.LastStatusMsg = locales.NotesInlineSuggestionSubmitted(sugID)
		st.bumpChrome(s)
		return
	}
	noteID := st.SelectedNoteID.Get()
	st.updateLocalBlockDraftAndScheduleSave(s, noteID, blockID, st.EditDraft.Get())
	if s != nil && !s.IsLiveUI() {
		st.bumpDoc(s)
	}
}

func (st *Page) insertInlineMention(s *state.App, token string) {
	cur := st.EditDraft.Get()
	if stripped, ok := strings.CutSuffix(cur, "@"); ok {
		cur = stripped
	}
	if cur != "" && !strings.HasSuffix(cur, " ") {
		cur += " "
	}
	nextVal := cur + token + " "
	st.EditDraft.Set(nextVal)
	st.MentionMenuOpen = false
	blockID := st.EditingBlockID
	st.LastStatusMsg = locales.NotesQuoteInserted(token)
	if blockID != "" {
		st.updateLocalBlockDraftAndScheduleSave(s, st.SelectedNoteID.Get(), blockID, nextVal)
	}
	st.bumpOverlay(s)
}
