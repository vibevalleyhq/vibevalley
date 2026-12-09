package widgets

import (
	"strings"
	"unicode/utf16"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// EditorBlockKind identifies the structural role of one block inside BlockEditor.
type EditorBlockKind uint8

const (
	BlockParagraph EditorBlockKind = iota
	BlockHeading1
	BlockHeading2
	BlockHeading3
	BlockCode
	BlockQuote
	BlockListItem
)

// EditorBlock is a single editable text block in BlockEditorState.
type EditorBlock struct {
	ID       string
	Kind     EditorBlockKind
	Text     string
	Revision uint64
}

type editorSnapshot struct {
	blocks      []EditorBlock
	activeBlock int
	selStart    int
	selEnd      int
}

type blockLayoutMetric struct {
	top      float32
	height   float32
	textPadX float32
}

// BlockEditorState owns multi-block document state, UTF-16 IME composition state,
// undo/redo history, and retained layout caching. It implements myui.TextInputClient.
type BlockEditorState struct {
	Blocks      []EditorBlock
	ActiveBlock int
	SelStart    int // UTF-16 code units within ActiveBlock
	SelEnd      int // UTF-16 code units within ActiveBlock
	SelReversed bool
	MarkStart   int
	MarkEnd     int
	HasMark     bool
	Font        design.TextFont
	Cache       *design.LayoutCache

	// Optional clipboard hooks; when nil, BlockEditorState uses myui.Current().Clipboard() if available.
	ClipboardRead  func() string
	ClipboardWrite func(string)

	undoStack    []editorSnapshot
	redoStack    []editorSnapshot
	lastShaped   design.ShapedEntry
	lastWidth    float32
	themeEpoch   uint64
	blockMetrics []blockLayoutMetric
	dragging     bool
	dragAnchor   int
	clipboard    string
}

// NewBlockEditorState creates a BlockEditorState initialized with blocks (or one empty paragraph).
func NewBlockEditorState(blocks []EditorBlock, cache *design.LayoutCache) *BlockEditorState {
	if len(blocks) == 0 {
		blocks = []EditorBlock{{ID: "b0", Kind: BlockParagraph}}
	}
	copied := make([]EditorBlock, len(blocks))
	copy(copied, blocks)
	if cache == nil {
		cache = design.NewLayoutCache(256, 4*1024*1024)
	}
	return &BlockEditorState{
		Blocks: copied,
		Font: design.TextFont{
			Family:     design.DefaultTypography.Sans,
			Size:       design.DefaultTypography.SizeBase.Size,
			LineHeight: design.DefaultTypography.SizeBase.LineHeight,
		},
		Cache:      cache,
		lastWidth:  600,
		themeEpoch: 1,
	}
}

// PlainText joins all blocks with newlines.
func (s *BlockEditorState) PlainText() string {
	parts := make([]string, len(s.Blocks))
	for i, b := range s.Blocks {
		parts[i] = b.Text
	}
	return strings.Join(parts, "\n")
}

// Active returns a pointer to the currently focused block.
func (s *BlockEditorState) Active() *EditorBlock {
	if len(s.Blocks) == 0 {
		s.Blocks = []EditorBlock{{ID: "b0", Kind: BlockParagraph}}
		s.ActiveBlock = 0
	}
	if s.ActiveBlock < 0 {
		s.ActiveBlock = 0
	}
	if s.ActiveBlock >= len(s.Blocks) {
		s.ActiveBlock = len(s.Blocks) - 1
	}
	return &s.Blocks[s.ActiveBlock]
}

func (s *BlockEditorState) pushUndo() {
	snap := editorSnapshot{
		blocks:      make([]EditorBlock, len(s.Blocks)),
		activeBlock: s.ActiveBlock,
		selStart:    s.SelStart,
		selEnd:      s.SelEnd,
	}
	copy(snap.blocks, s.Blocks)
	s.undoStack = append(s.undoStack, snap)
	if len(s.undoStack) > 128 {
		s.undoStack = s.undoStack[len(s.undoStack)-128:]
	}
	s.redoStack = s.redoStack[:0]
}

// Undo reverts the last committed edit.
func (s *BlockEditorState) Undo() bool {
	if len(s.undoStack) == 0 {
		return false
	}
	cur := editorSnapshot{
		blocks:      make([]EditorBlock, len(s.Blocks)),
		activeBlock: s.ActiveBlock,
		selStart:    s.SelStart,
		selEnd:      s.SelEnd,
	}
	copy(cur.blocks, s.Blocks)
	s.redoStack = append(s.redoStack, cur)

	prev := s.undoStack[len(s.undoStack)-1]
	s.undoStack = s.undoStack[:len(s.undoStack)-1]
	s.Blocks = prev.blocks
	s.ActiveBlock = prev.activeBlock
	s.SelStart = prev.selStart
	s.SelEnd = prev.selEnd
	s.HasMark = false
	s.MarkStart, s.MarkEnd = 0, 0
	s.refreshActiveLayout()
	return true
}

// Redo reapplies the last undone edit.
func (s *BlockEditorState) Redo() bool {
	if len(s.redoStack) == 0 {
		return false
	}
	cur := editorSnapshot{
		blocks:      make([]EditorBlock, len(s.Blocks)),
		activeBlock: s.ActiveBlock,
		selStart:    s.SelStart,
		selEnd:      s.SelEnd,
	}
	copy(cur.blocks, s.Blocks)
	s.undoStack = append(s.undoStack, cur)

	next := s.redoStack[len(s.redoStack)-1]
	s.redoStack = s.redoStack[:len(s.redoStack)-1]
	s.Blocks = next.blocks
	s.ActiveBlock = next.activeBlock
	s.SelStart = next.selStart
	s.SelEnd = next.selEnd
	s.HasMark = false
	s.MarkStart, s.MarkEnd = 0, 0
	s.refreshActiveLayout()
	return true
}

func (s *BlockEditorState) fontForBlock(kind EditorBlockKind) design.TextFont {
	f := s.Font
	switch kind {
	case BlockHeading1:
		f.Size = design.DefaultTypography.Size2XL.Size
		f.Weight = 700
	case BlockHeading2:
		f.Size = design.DefaultTypography.SizeXL.Size
		f.Weight = 600
	case BlockHeading3:
		f.Size = design.DefaultTypography.SizeLG.Size
		f.Weight = 600
	case BlockCode:
		f.Family = design.DefaultTypography.Mono
		f.Size = design.DefaultTypography.SizeSM.Size
	}
	return f
}

func (s *BlockEditorState) layoutForBlock(b *EditorBlock, width float32) design.ShapedEntry {
	if width <= 0 {
		width = 600
	}
	return s.Cache.ShapeText(b.ID, b.Revision, b.Text, s.fontForBlock(b.Kind), width, s.themeEpoch)
}

func (s *BlockEditorState) refreshActiveLayout() {
	b := s.Active()
	s.lastShaped = s.layoutForBlock(b, s.lastWidth)
}

func utf16Units(str string) []uint16 {
	return utf16.Encode([]rune(str))
}

func (s *BlockEditorState) clampRange(r myui.TextInputRange) myui.TextInputRange {
	n := len(utf16Units(s.Active().Text))
	start := max(0, min(r.Start, n))
	end := max(start, min(r.End, n))
	return myui.TextInputRange{Start: start, End: end}
}

func (s *BlockEditorState) applyReplace(r *myui.TextInputRange, insert string) (int, int) {
	b := s.Active()
	u16 := utf16Units(b.Text)
	var target myui.TextInputRange
	if r != nil {
		target = s.clampRange(*r)
	} else if s.HasMark {
		target = s.clampRange(myui.TextInputRange{Start: s.MarkStart, End: s.MarkEnd})
	} else {
		target = s.clampRange(myui.TextInputRange{Start: s.SelStart, End: s.SelEnd})
	}
	ins := utf16Units(insert)
	next := make([]uint16, 0, len(u16)-(target.End-target.Start)+len(ins))
	next = append(next, u16[:target.Start]...)
	next = append(next, ins...)
	next = append(next, u16[target.End:]...)
	b.Text = string(utf16.Decode(next))
	b.Revision++
	s.refreshActiveLayout()
	return target.Start, target.Start + len(ins)
}

// SplitBlock splits the active block at the current caret into two blocks.
func (s *BlockEditorState) SplitBlock() {
	s.pushUndo()
	b := s.Active()
	u16 := utf16Units(b.Text)
	pos := max(0, min(s.SelStart, len(u16)))
	left := string(utf16.Decode(u16[:pos]))
	right := string(utf16.Decode(u16[pos:]))
	b.Text = left
	b.Revision++
	newBlock := EditorBlock{
		ID:   "b" + itoa(uint64(len(s.Blocks)+1)),
		Kind: BlockParagraph,
		Text: right,
	}
	idx := s.ActiveBlock + 1
	s.Blocks = append(s.Blocks[:idx], append([]EditorBlock{newBlock}, s.Blocks[idx:]...)...)
	s.ActiveBlock = idx
	s.SelStart, s.SelEnd = 0, 0
	s.HasMark = false
	s.refreshActiveLayout()
}

// Backspace deletes the selected range or one grapheme cluster before the caret,
// merging with the previous block when at offset 0.
func (s *BlockEditorState) Backspace() {
	b := s.Active()
	if s.SelStart != s.SelEnd {
		s.pushUndo()
		r := myui.TextInputRange{Start: s.SelStart, End: s.SelEnd}
		start, _ := s.applyReplace(&r, "")
		s.SelStart, s.SelEnd = start, start
		return
	}
	if s.SelStart == 0 {
		if s.ActiveBlock == 0 {
			return
		}
		s.pushUndo()
		prev := &s.Blocks[s.ActiveBlock-1]
		joinPos := len(utf16Units(prev.Text))
		prev.Text += b.Text
		prev.Revision++
		s.Blocks = append(s.Blocks[:s.ActiveBlock], s.Blocks[s.ActiveBlock+1:]...)
		s.ActiveBlock--
		s.SelStart, s.SelEnd = joinPos, joinPos
		s.refreshActiveLayout()
		return
	}
	s.pushUndo()
	prevBoundary := design.PrevGraphemeUTF16(b.Text, s.SelStart)
	r := myui.TextInputRange{Start: prevBoundary, End: s.SelStart}
	start, _ := s.applyReplace(&r, "")
	s.SelStart, s.SelEnd = start, start
	s.SelReversed = false
}

// DeleteForward deletes the selected range or one grapheme cluster after the caret,
// merging with the next block when at the end of the active block.
func (s *BlockEditorState) DeleteForward() {
	b := s.Active()
	if s.SelStart != s.SelEnd {
		s.pushUndo()
		r := myui.TextInputRange{Start: s.SelStart, End: s.SelEnd}
		start, _ := s.applyReplace(&r, "")
		s.SelStart, s.SelEnd = start, start
		s.SelReversed = false
		return
	}
	n := len(utf16Units(b.Text))
	if s.SelStart >= n {
		if s.ActiveBlock >= len(s.Blocks)-1 {
			return
		}
		s.pushUndo()
		next := s.Blocks[s.ActiveBlock+1]
		b.Text += next.Text
		b.Revision++
		s.Blocks = append(s.Blocks[:s.ActiveBlock+1], s.Blocks[s.ActiveBlock+2:]...)
		s.refreshActiveLayout()
		return
	}
	s.pushUndo()
	nextBoundary := design.NextGraphemeUTF16(b.Text, s.SelStart)
	r := myui.TextInputRange{Start: s.SelStart, End: nextBoundary}
	start, _ := s.applyReplace(&r, "")
	s.SelStart, s.SelEnd = start, start
	s.SelReversed = false
}

func (s *BlockEditorState) caretPos() int {
	if s.SelReversed {
		return s.SelStart
	}
	return s.SelEnd
}

func (s *BlockEditorState) anchorPos() int {
	if s.SelReversed {
		return s.SelEnd
	}
	return s.SelStart
}

func (s *BlockEditorState) setCaret(pos int, extend bool) {
	n := len(utf16Units(s.Active().Text))
	pos = max(0, min(pos, n))
	if !extend {
		s.SelStart, s.SelEnd = pos, pos
		s.SelReversed = false
		return
	}
	anchor := max(0, min(s.anchorPos(), n))
	if pos < anchor {
		s.SelStart, s.SelEnd = pos, anchor
		s.SelReversed = true
	} else {
		s.SelStart, s.SelEnd = anchor, pos
		s.SelReversed = false
	}
}

// SelectedText returns the currently selected substring in the active block.
func (s *BlockEditorState) SelectedText() string {
	if s.SelStart == s.SelEnd {
		return ""
	}
	txt, _ := s.TextForRange(myui.TextInputRange{Start: s.SelStart, End: s.SelEnd})
	return txt
}

// SelectAll selects the entire active block.
func (s *BlockEditorState) SelectAll() {
	n := len(utf16Units(s.Active().Text))
	s.SelStart = 0
	s.SelEnd = n
	s.SelReversed = false
}

// MoveLeft moves the caret one grapheme left (or extends selection when extend is true).
func (s *BlockEditorState) MoveLeft(extend bool) {
	if !extend && s.SelStart != s.SelEnd {
		s.setCaret(s.SelStart, false)
		return
	}
	cur := s.caretPos()
	if cur == 0 {
		if !extend && s.ActiveBlock > 0 {
			s.ActiveBlock--
			s.refreshActiveLayout()
			s.setCaret(len(utf16Units(s.Active().Text)), false)
		}
		return
	}
	s.setCaret(design.PrevGraphemeUTF16(s.Active().Text, cur), extend)
}

// MoveRight moves the caret one grapheme right (or extends selection when extend is true).
func (s *BlockEditorState) MoveRight(extend bool) {
	if !extend && s.SelStart != s.SelEnd {
		s.setCaret(s.SelEnd, false)
		return
	}
	b := s.Active()
	n := len(utf16Units(b.Text))
	cur := s.caretPos()
	if cur >= n {
		if !extend && s.ActiveBlock < len(s.Blocks)-1 {
			s.ActiveBlock++
			s.refreshActiveLayout()
			s.setCaret(0, false)
		}
		return
	}
	s.setCaret(design.NextGraphemeUTF16(b.Text, cur), extend)
}

// MoveHome moves the caret to the start of the active block (extending selection when extend is true).
func (s *BlockEditorState) MoveHome(extend bool) {
	s.setCaret(0, extend)
}

// MoveEnd moves the caret to the end of the active block (extending selection when extend is true).
func (s *BlockEditorState) MoveEnd(extend bool) {
	s.setCaret(len(utf16Units(s.Active().Text)), extend)
}

// MoveUp moves the caret up one visual line or to the previous block.
func (s *BlockEditorState) MoveUp(extend bool) {
	if s.lastShaped.Caret == nil || s.lastShaped.IndexAt == nil {
		s.refreshActiveLayout()
	}
	cur := s.caretPos()
	caretRect := s.lastShaped.Caret(cur)
	lineH := max(caretRect.H, s.fontForBlock(s.Active().Kind).Size*1.2)
	if caretRect.Y > lineH*0.5 {
		targetY := max(float32(0), caretRect.Y-lineH*0.5)
		idx, _ := s.IndexForPoint(myui.Point{X: caretRect.X, Y: targetY})
		if idx < cur {
			s.setCaret(idx, extend)
			return
		}
	}
	if extend {
		s.setCaret(0, true)
		return
	}
	if s.ActiveBlock > 0 {
		s.ActiveBlock--
		s.refreshActiveLayout()
		targetY := max(float32(0), s.lastShaped.Height-lineH*0.5)
		idx, _ := s.IndexForPoint(myui.Point{X: caretRect.X, Y: targetY})
		s.setCaret(idx, false)
	} else {
		s.setCaret(0, false)
	}
}

// MoveDown moves the caret down one visual line or to the next block.
func (s *BlockEditorState) MoveDown(extend bool) {
	if s.lastShaped.Caret == nil || s.lastShaped.IndexAt == nil {
		s.refreshActiveLayout()
	}
	b := s.Active()
	n := len(utf16Units(b.Text))
	cur := s.caretPos()
	caretRect := s.lastShaped.Caret(cur)
	lineH := max(caretRect.H, s.fontForBlock(b.Kind).Size*1.2)
	if caretRect.Y+lineH*1.5 < s.lastShaped.Height {
		targetY := caretRect.Y + lineH*1.5
		idx, _ := s.IndexForPoint(myui.Point{X: caretRect.X, Y: targetY})
		if idx > cur {
			s.setCaret(idx, extend)
			return
		}
	}
	if extend {
		s.setCaret(n, true)
		return
	}
	if s.ActiveBlock < len(s.Blocks)-1 {
		s.ActiveBlock++
		s.refreshActiveLayout()
		idx, _ := s.IndexForPoint(myui.Point{X: caretRect.X, Y: 0})
		s.setCaret(idx, false)
	} else {
		s.setCaret(n, false)
	}
}

func (s *BlockEditorState) writeClipboard(text string) {
	s.clipboard = text
	if s.ClipboardWrite != nil {
		s.ClipboardWrite(text)
		return
	}
	if ctx := myui.Current(); ctx != nil {
		ctx.Clipboard().SetText(text)
	}
}

func (s *BlockEditorState) readClipboard() string {
	if s.ClipboardRead != nil {
		return s.ClipboardRead()
	}
	if ctx := myui.Current(); ctx != nil {
		if text := ctx.Clipboard().Text(); text != "" {
			return text
		}
	}
	return s.clipboard
}

// Copy copies the active selection to the clipboard and returns it.
func (s *BlockEditorState) Copy() string {
	sel := s.SelectedText()
	if sel != "" {
		s.writeClipboard(sel)
	}
	return sel
}

// Cut copies the active selection to the clipboard, removes it, and returns it.
func (s *BlockEditorState) Cut() string {
	sel := s.SelectedText()
	if sel == "" {
		return ""
	}
	s.writeClipboard(sel)
	s.pushUndo()
	r := myui.TextInputRange{Start: s.SelStart, End: s.SelEnd}
	start, _ := s.applyReplace(&r, "")
	s.SelStart, s.SelEnd = start, start
	s.SelReversed = false
	return sel
}

// Paste inserts text at the current caret or replaces the active selection.
// Multi-line pasted text splits into sibling blocks cleanly.
func (s *BlockEditorState) Paste(text string) bool {
	if text == "" {
		return false
	}
	normalized := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	if !strings.Contains(normalized, "\n") {
		s.ReplaceText(nil, normalized)
		return true
	}
	lines := strings.Split(normalized, "\n")
	s.pushUndo()
	b := s.Active()
	u16 := utf16Units(b.Text)
	target := s.clampRange(myui.TextInputRange{Start: s.SelStart, End: s.SelEnd})
	prefix := string(utf16.Decode(u16[:target.Start]))
	suffix := string(utf16.Decode(u16[target.End:]))

	b.Text = prefix + lines[0]
	b.Revision++

	inserted := make([]EditorBlock, 0, len(lines)-1)
	for i := 1; i < len(lines); i++ {
		lineText := lines[i]
		if i == len(lines)-1 {
			lineText += suffix
		}
		inserted = append(inserted, EditorBlock{
			ID:   "b" + itoa(uint64(len(s.Blocks)+i)),
			Kind: BlockParagraph,
			Text: lineText,
		})
	}
	insertAt := s.ActiveBlock + 1
	s.Blocks = append(s.Blocks[:insertAt], append(inserted, s.Blocks[insertAt:]...)...)
	s.ActiveBlock += len(inserted)
	endOffset := len(utf16Units(lines[len(lines)-1]))
	s.SelStart, s.SelEnd = endOffset, endOffset
	s.SelReversed = false
	s.HasMark = false
	s.MarkStart, s.MarkEnd = 0, 0
	s.refreshActiveLayout()
	return true
}

