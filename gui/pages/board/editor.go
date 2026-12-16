package board

import (
	"crypto/rand"
	"time"
	"unicode/utf8"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type bodyCommand struct {
	note          protocol.NoteId
	anchor, query string
	replace       bool
}

func newBodyBlock(kind protocol.BlockKindType, level uint8) protocol.DocBlock {
	b := blockeditor.DefaultBlockForKind(kind)
	b.ID = "blk_" + rand.Text()
	if b.Kind.Heading != nil && level > 0 {
		b.Kind.Heading.Level = level
	}
	return b
}

func (pg *Page) bodyBlocks(ex *boardExtraState, id protocol.NoteId) []protocol.DocBlock {
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return ensureBoardExtLocked(ex).bodyDocBlocks[id]
}

func (ext *boardExtState) stopSave() {
	if ext.bodyCancelSave != nil {
		ext.bodyCancelSave()
		ext.bodyCancelSave = nil
	}
}

func (pg *Page) focusBody(ex *boardExtraState, id protocol.NoteId, bid, text string, caret int) {
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	ext.stopSave()
	ext.bodyEditNoteID, ext.bodyEditBlockID, ext.bodyPendingCaret = id, bid, caret
	ext.bodySlash = nil
	pg.extraMu.Unlock()
	ext.bodyEditDraft.Set(text)
}

func (pg *Page) editBodyResult(s *shell.Shell, ex *boardExtraState, id protocol.NoteId, blocks []protocol.DocBlock, bid string, caret int) {
	var text string
	if b := note.FindBlock(blocks, bid); b != nil {
		var ok bool
		if text, ok = b.Kind.PrimaryText(); !ok {
			bid = ""
		}
	} else {
		bid = ""
	}
	pg.focusBody(ex, id, bid, text, caret)
	_ = pg.SaveIssueBodyBlocks(s, id, blocks)
}

func bodyWithText(blocks []protocol.DocBlock, bid, text string) []protocol.DocBlock {
	return note.ReplaceBlockByID(blocks, bid, func(b *protocol.DocBlock) protocol.DocBlock { return note.WithPrimaryText(*b, text) })
}

// Read the latest tree when committing. A split, property change or autosave may
// have advanced the revision since this editor was mounted.
func (pg *Page) flushBody(s *shell.Shell, ex *boardExtraState, done bool) {
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	ext.stopSave()
	id, bid := ext.bodyEditNoteID, ext.bodyEditBlockID
	blocks := ext.bodyDocBlocks[id]
	text := ext.bodyEditDraft.Peek()
	if done {
		ext.bodyEditBlockID = ""
		ext.bodyEditNoteID = ""
	}
	pg.extraMu.Unlock()
	if bid == "" || s == nil || s.Bridge == nil {
		return
	}
	if b := note.FindBlock(blocks, bid); b != nil {
		if old, ok := b.Kind.PrimaryText(); ok && old != text {
			_ = pg.writeIssueBody(s, id, bodyWithText(blocks, bid, text), done)
			return
		}
	}
	if done {
		ex.bumpModalMeta(s)
	}
}

func (pg *Page) leaveBody(s *shell.Shell) {
	ex := pg.ensureExtra()
	pg.flushBody(s, ex, true)
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	if id := ext.bodyVisibleNote; id != "" && !ext.bodyFailed[id] {
		delete(ext.bodyDocLoaded, id)
		delete(ext.bodyDocBlocks, id)
		delete(ext.bodyDocHash, id)
	}
	ext.bodyVisibleNote = ""
	ext.bodyPendingCaret = -1
	ext.bodySlash = nil
	ext.bodyCommentRailOpen = false
	ext.bodyActiveCommentID = ""
	ext.bodyCommentDraft = nil
	ext.bodyCommentDraftSig = myui.NewSignal("")
	ext.bodyCommentReplySig = myui.NewSignal("")
	ext.bodyEditDraft = myui.NewSignal("")
	clear(ext.bodySelectedIDs)
	ext.acceptanceFilter = ""
	ps := ensureBoardParityLocked(ex)
	ps.refineOpen = false
	ps.refineText = myui.NewSignal("")
	ps.activityFilter = "all"
	if id := ex.editIssueID; id != "" {
		if draft := ex.commentDrafts[id]; draft != nil && draft.Text.Peek() == "" {
			delete(ex.commentDrafts, id)
		}
	}
	pg.extraMu.Unlock()
}

func (pg *Page) bindBodyEditor(s *shell.Shell, ex *boardExtraState, id protocol.NoteId, ctx *blockeditor.DocContext) {
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	pg.extraMu.Unlock()
	active := func(bid string) bool {
		return ext.bodyEditNoteID == id && ext.bodyEditBlockID == bid && ext.bodyEditDraft == ctx.EditDraft
	}
	ctx.IsActiveEditing = active
	ctx.OnStartEditAt = func(bid, text string, caret int) {
		if !active(bid) {
			pg.flushBody(s, ex, false)
		}
		pg.focusBody(ex, id, bid, text, caret)
		ex.bumpModalMeta(s)
	}
	ctx.OnStartEdit = func(bid, text string) { ctx.OnStartEditAt(bid, text, -1) }
	ctx.OnDraftChange = func(bid, text string) {
		if !active(bid) {
			return
		}
		ext.stopSave()
		ext.bodyCancelSave = myui.Current().After(550*time.Millisecond, func() {
			if active(bid) {
				pg.flushBody(s, ex, false)
			}
		})
	}
	ctx.OnCancelEdit = func(bid string) {
		if active(bid) {
			pg.focusBody(ex, "", "", "", -1)
			ex.bumpModalMeta(s)
		}
	}
	ctx.OnCommitEdit = func(bid, text string) {
		if active(bid) {
			ctx.EditDraft.Set(text)
			pg.flushBody(s, ex, true)
		}
	}
	current := func() []protocol.DocBlock { return pg.bodyBlocks(ex, id) }
	save := func(blocks []protocol.DocBlock) { _ = pg.SaveIssueBodyBlocks(s, id, blocks) }
	edit := func(blocks []protocol.DocBlock, bid string, caret int) {
		pg.editBodyResult(s, ex, id, blocks, bid, caret)
	}
	ctx.OnUpdateBlock = func(b protocol.DocBlock) {
		next := note.ReplaceBlockByID(current(), b.ID, func(old *protocol.DocBlock) protocol.DocBlock {
			if b.Children == nil {
				b.Children = old.Children
			}
			return b
		})
		if active(b.ID) {
			edit(next, b.ID, -1)
		} else {
			save(next)
		}
	}
	ctx.OnSplitBlock = func(bid, before, after string) {
		if !active(bid) {
			return
		}
		blocks := bodyWithText(current(), bid, before+after)
		pos := note.ByteToUTF16(before, len(before))
		b := newBodyBlock(protocol.BlockKindTypeProse, 0)
		if res, ok := note.SplitBlockAtSelection(blocks, bid, pos, pos, &b.ID); ok {
			edit(res.Blocks, res.Focus.BlockID, 0)
		} else {
			edit(note.InsertBlockAfter(bodyWithText(blocks, bid, before), &bid, note.WithPrimaryText(b, after)), b.ID, 0)
		}
	}
	ctx.OnMergeBackward = func(bid, text string) bool {
		if !active(bid) {
			return false
		}
		res, ok := note.MergeBlockBackward(bodyWithText(current(), bid, text), bid)
		if !ok {
			return false
		}
		caret := -1
		if c := res.Focus.Caret; c != nil && c.Kind == note.FocusCaretOffset {
			if b := note.FindBlock(res.Blocks, res.Focus.BlockID); b != nil {
				md, _ := b.Kind.PrimaryText()
				caret = utf8.RuneCountInString(md[:note.UTF16ToByte(md, int(c.Offset))])
			}
		}
		edit(res.Blocks, res.Focus.BlockID, caret)
		return true
	}
	ctx.OnInsertBlockAfter = func(bid string, b protocol.DocBlock) {
		b.ID = "blk_" + rand.Text()
		edit(note.InsertBlockAfter(current(), &bid, b), b.ID, 0)
	}
	ctx.OnInsertBlockBefore = func(bid string, b protocol.DocBlock) {
		b.ID = "blk_" + rand.Text()
		edit(note.InsertBlockBefore(current(), &bid, b), b.ID, 0)
	}
	ctx.OnDeleteBlocks = func(ids []string) {
		blocks := current()
		for _, bid := range ids {
			blocks = note.DeleteBlockByID(blocks, bid)
			delete(ext.bodySelectedIDs, bid)
		}
		edit(blocks, "", -1)
	}
	ctx.OnDeleteBlock = func(bid string) { ctx.OnDeleteBlocks([]string{bid}) }
	ctx.OnMoveBlock = func(bid string, up bool) { save(note.MoveBlockByID(current(), bid, up)) }
	ctx.OnDuplicateBlock = func(bid string) {
		if b := note.FindBlock(current(), bid); b != nil {
			clone := note.CloneBlockWithFreshIDs(*b)
			if clone.Children != nil {
				freshIDs(*clone.Children)
			}
			ctx.OnInsertBlockAfter(bid, clone)
		}
	}
	ctx.OnTurnInto = func(bid string, kind protocol.BlockKindType, level uint8) {
		if b, ok := note.TurnBlockInto(note.FindBlock(current(), bid), string(kind), &level); ok {
			ctx.OnUpdateBlock(b)
		}
	}
	ctx.OnIndentBlock = func(bid string) {
		if next, ok := blockeditor.IndentBlock(current(), bid); ok {
			save(next)
		}
	}
	ctx.OnOutdentBlock = func(bid string) {
		if next, ok := blockeditor.OutdentBlock(current(), bid); ok {
			save(next)
		}
	}
	ctx.OnDropBlock = func(a, b string, edge blockeditor.DropEdge) { save(blockeditor.ApplyDropEdge(current(), a, b, edge)) }
	ctx.OnTableMutate = func(bid, op string, a, b int32, text *string) {
		save(mutateTableInTree(current(), bid, op, a, b, text))
	}
	ctx.OnToggleSelectBlock = func(bid string) {
		if ext.bodySelectedIDs[bid] {
			delete(ext.bodySelectedIDs, bid)
		} else {
			ext.bodySelectedIDs[bid] = true
		}
		ex.bumpModalMeta(s)
	}
	ctx.OnClearSelection = func() { clear(ext.bodySelectedIDs); ex.bumpModalMeta(s) }
	ctx.OnSelectAll = func() {
		for _, b := range current() {
			ext.bodySelectedIDs[b.ID] = true
		}
		ex.bumpModalMeta(s)
	}
	ctx.OnCopyText = func(text string) { myui.Current().WriteClipboard(text) }
	ctx.OnCopyMarkdown = ctx.OnCopyText
	ctx.OnInsertMenu = func(bid string) {
		pg.flushBody(s, ex, true)
		ext.bodySlash = &bodyCommand{note: id, anchor: bid}
		ex.bumpModalMeta(s)
	}
	ctx.OnOpenSlashMenu = func(bid, q string) {
		// Keep paths and replacements literal when editing an existing paragraph.
		b := note.FindBlock(current(), bid)
		if b == nil {
			return
		}
		if text, _ := b.Kind.PrimaryText(); text != "" {
			return
		}
		if !active(bid) || ctx.EditDraft.Peek() != "/"+q {
			return
		}
		pg.focusBody(ex, id, "", "", -1)
		ext.bodySlash = &bodyCommand{note: id, anchor: bid, query: q, replace: true}
		ex.bumpModalMeta(s)
	}
}

func freshIDs(blocks []protocol.DocBlock) {
	for i := range blocks {
		blocks[i].ID = "blk_" + rand.Text()
		if blocks[i].Children != nil {
			freshIDs(*blocks[i].Children)
		}
	}
}

func (pg *Page) renderBodyCommands(s *shell.Shell, p design.Palette, ex *boardExtraState, c *bodyCommand) {
	var items []blockeditor.SlashCommand
	for _, cmd := range blockeditor.DefaultSlashCommands() {
		if cmd.IsAI {
			continue
		}
		switch cmd.Kind {
		case protocol.BlockKindTypeProse, protocol.BlockKindTypeHeading, protocol.BlockKindTypeBulleted, protocol.BlockKindTypeTodo, protocol.BlockKindTypeNumbered, protocol.BlockKindTypeQuote, protocol.BlockKindTypeCallout, protocol.BlockKindTypeCode, protocol.BlockKindTypeTable, protocol.BlockKindTypeDivider, protocol.BlockKindTypeToggle:
			items = append(items, cmd)
		}
	}
	blockeditor.SlashMenu(p, blockeditor.SlashMenuProps{AutoFocus: true, Items: items, Query: c.query,
		OnClose: func() {
			text := ""
			if b := note.FindBlock(pg.bodyBlocks(ex, c.note), c.anchor); b != nil {
				text, _ = b.Kind.PrimaryText()
			}
			pg.focusBody(ex, c.note, c.anchor, text, -1)
			ex.bumpModalMeta(s)
		},
		OnSelectCommand: func(cmd blockeditor.SlashCommand) {
			blocks := pg.bodyBlocks(ex, c.note)
			old := note.FindBlock(blocks, c.anchor)
			if old == nil {
				return
			}
			b := newBodyBlock(cmd.Kind, cmd.HeadingLevel)
			if c.replace {
				b.ID, b.Children = c.anchor, old.Children
				blocks = note.ReplaceBlockByID(blocks, c.anchor, func(*protocol.DocBlock) protocol.DocBlock { return b })
			} else {
				blocks = note.InsertBlockAfter(blocks, &c.anchor, b)
			}
			pg.editBodyResult(s, ex, c.note, blocks, b.ID, 0)
		}})
}
