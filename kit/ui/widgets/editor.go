package widgets

import (
	"strings"
	"unicode/utf16"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/ui/components"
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
	Font        components.TextFont
	Cache       *components.LayoutCache

	// Optional clipboard hooks; when nil, BlockEditorState uses myui.Current().Clipboard() if available.
	ClipboardRead  func() string
	ClipboardWrite func(string)

	undoStack    []editorSnapshot
	redoStack    []editorSnapshot
	lastShaped   components.ShapedEntry
	lastWidth    float32
	themeEpoch   uint64
	blockMetrics []blockLayoutMetric
	dragging     bool
	dragAnchor   int
	clipboard    string
}

// NewBlockEditorState creates a BlockEditorState initialized with blocks (or one empty paragraph).
func NewBlockEditorState(blocks []EditorBlock, cache *components.LayoutCache) *BlockEditorState {
	if len(blocks) == 0 {
		blocks = []EditorBlock{{ID: "b0", Kind: BlockParagraph}}
	}
	copied := make([]EditorBlock, len(blocks))
	copy(copied, blocks)
	if cache == nil {
		cache = components.NewLayoutCache(256, 4*1024*1024)
	}
	return &BlockEditorState{
		Blocks: copied,
		Font: components.TextFont{
			Family:     components.DefaultTypography.Sans,
			Size:       components.DefaultTypography.SizeBase.Size,
			LineHeight: components.DefaultTypography.SizeBase.LineHeight,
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

func (s *BlockEditorState) fontForBlock(kind EditorBlockKind) components.TextFont {
	f := s.Font
	switch kind {
	case BlockHeading1:
		f.Size = components.DefaultTypography.Size2XL.Size
		f.Weight = 700
	case BlockHeading2:
		f.Size = components.DefaultTypography.SizeXL.Size
		f.Weight = 600
	case BlockHeading3:
		f.Size = components.DefaultTypography.SizeLG.Size
		f.Weight = 600
	case BlockCode:
		f.Family = components.DefaultTypography.Mono
		f.Size = components.DefaultTypography.SizeSM.Size
	}
	return f
}

func (s *BlockEditorState) layoutForBlock(b *EditorBlock, width float32) components.ShapedEntry {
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
	prevBoundary := components.PrevGraphemeUTF16(b.Text, s.SelStart)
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
	nextBoundary := components.NextGraphemeUTF16(b.Text, s.SelStart)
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
	s.setCaret(components.PrevGraphemeUTF16(s.Active().Text, cur), extend)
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
	s.setCaret(components.NextGraphemeUTF16(b.Text, cur), extend)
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

// HandleKey processes keyboard navigation, selection, editing, undo/redo, and clipboard shortcuts.
func (s *BlockEditorState) HandleKey(ev myui.KeyEvent) bool {
	cmd := ev.Mods&(myui.Cmd|myui.Ctrl) != 0
	shift := ev.Mods&myui.Shift != 0
	if cmd {
		switch ev.Key {
		case myui.KeyZ:
			if shift {
				return s.Redo()
			}
			return s.Undo()
		case myui.KeyA:
			s.SelectAll()
			return true
		case myui.KeyC:
			return s.Copy() != ""
		case myui.KeyX:
			return s.Cut() != ""
		case myui.KeyV:
			return s.Paste(s.readClipboard())
		}
	}
	switch ev.Key {
	case myui.KeyEnter:
		s.SplitBlock()
		return true
	case myui.KeyBackspace:
		s.Backspace()
		return true
	case myui.KeyDelete:
		s.DeleteForward()
		return true
	case myui.KeyLeft:
		s.MoveLeft(shift)
		return true
	case myui.KeyRight:
		s.MoveRight(shift)
		return true
	case myui.KeyUp:
		s.MoveUp(shift)
		return true
	case myui.KeyDown:
		s.MoveDown(shift)
		return true
	case myui.KeyHome:
		s.MoveHome(shift)
		return true
	case myui.KeyEnd:
		s.MoveEnd(shift)
		return true
	}
	return false
}

// HandleBlockPointer handles pointer press/drag/release inside blockIdx to position the caret
// and select text via IndexForPoint.
func (s *BlockEditorState) HandleBlockPointer(blockIdx int, localPt myui.Point, ev myui.PointerEvent) {
	if blockIdx < 0 || blockIdx >= len(s.Blocks) {
		return
	}
	switch ev.Kind {
	case myui.PointerPress:
		if ev.Button != 0 {
			return
		}
		sameBlock := s.ActiveBlock == blockIdx
		s.ActiveBlock = blockIdx
		s.refreshActiveLayout()
		idx, _ := s.IndexForPoint(localPt)
		extend := ev.Mods&myui.Shift != 0 && sameBlock
		if !extend {
			s.dragAnchor = idx
		} else {
			s.dragAnchor = s.anchorPos()
		}
		s.setCaret(idx, extend)
		s.dragging = true
	case myui.PointerMove:
		if !s.dragging || s.ActiveBlock != blockIdx {
			return
		}
		idx, _ := s.IndexForPoint(localPt)
		n := len(utf16Units(s.Active().Text))
		idx = max(0, min(idx, n))
		anchor := max(0, min(s.dragAnchor, n))
		if idx < anchor {
			s.SelStart, s.SelEnd = idx, anchor
			s.SelReversed = true
		} else {
			s.SelStart, s.SelEnd = anchor, idx
			s.SelReversed = false
		}
	case myui.PointerRelease:
		s.dragging = false
	}
}

// --- myui.TextInputClient implementation ---

func (s *BlockEditorState) TextForRange(r myui.TextInputRange) (string, myui.TextInputRange) {
	clamped := s.clampRange(r)
	u16 := utf16Units(s.Active().Text)
	return string(utf16.Decode(u16[clamped.Start:clamped.End])), clamped
}

func (s *BlockEditorState) Selection() myui.TextInputSelection {
	return myui.TextInputSelection{
		Range:    myui.TextInputRange{Start: s.SelStart, End: s.SelEnd},
		Reversed: s.SelReversed,
	}
}

func (s *BlockEditorState) MarkedRange() (myui.TextInputRange, bool) {
	if !s.HasMark {
		return myui.TextInputRange{}, false
	}
	return myui.TextInputRange{Start: s.MarkStart, End: s.MarkEnd}, true
}

func (s *BlockEditorState) ReplaceText(r *myui.TextInputRange, text string) {
	s.pushUndo()
	_, end := s.applyReplace(r, text)
	s.HasMark = false
	s.MarkStart, s.MarkEnd = 0, 0
	s.SelStart, s.SelEnd = end, end
}

func (s *BlockEditorState) SetMarkedText(r *myui.TextInputRange, text string, sel myui.TextInputRange) {
	start, end := s.applyReplace(r, text)
	if text == "" {
		s.HasMark = false
		s.MarkStart, s.MarkEnd = 0, 0
		s.SelStart, s.SelEnd = start, start
		return
	}
	s.HasMark = true
	s.MarkStart, s.MarkEnd = start, end
	s.SelStart = min(end, start+max(0, sel.Start))
	s.SelEnd = min(end, start+max(0, sel.End))
}

func (s *BlockEditorState) UnmarkText() {
	s.HasMark = false
	s.MarkStart, s.MarkEnd = 0, 0
}

func (s *BlockEditorState) BoundsForRange(r myui.TextInputRange) (myui.Rect, myui.TextInputRange, bool) {
	clamped := s.clampRange(r)
	if s.lastShaped.Caret == nil {
		s.refreshActiveLayout()
	}
	return s.lastShaped.Caret(clamped.Start), clamped, true
}

func (s *BlockEditorState) IndexForPoint(pt myui.Point) (int, bool) {
	if s.lastShaped.IndexAt == nil {
		s.refreshActiveLayout()
	}
	n := len(utf16Units(s.Active().Text))
	if pt.Y >= s.lastShaped.Height || (s.lastShaped.LineCount <= 1 && pt.X >= s.lastShaped.Width) {
		return n, true
	}
	return max(0, min(s.lastShaped.IndexAt(pt), n)), true
}

// BlockEditor renders a multi-block native GPU text editor backed by BlockEditorState,
// retained LayoutCache, and full native IME support.
func BlockEditor(p components.Palette, state *BlockEditorState, width float32) myui.Element {
	if state == nil {
		return myui.Element{}
	}
	if width <= 0 {
		width = 600
	}
	state.lastWidth = width
	state.themeEpoch = p.Epoch

	innerWidth := max(float32(80), width-24)
	const (
		outerPad  float32 = 12
		blockGap  float32 = 8
		innerPadY float32 = 4
	)
	state.blockMetrics = state.blockMetrics[:0]
	shapedBlocks := make([]components.ShapedEntry, len(state.Blocks))
	curY := outerPad
	for idx := range state.Blocks {
		b := &state.Blocks[idx]
		shaped := state.layoutForBlock(b, innerWidth)
		shapedBlocks[idx] = shaped
		if idx == state.ActiveBlock {
			state.lastShaped = shaped
		}
		blockH := max(shaped.Height, state.fontForBlock(b.Kind).Size*1.5) + innerPadY*2
		textPadX := float32(4)
		if b.Kind == BlockQuote {
			textPadX += 8
		}
		state.blockMetrics = append(state.blockMetrics, blockLayoutMetric{
			top:      curY,
			height:   blockH,
			textPadX: textPadX,
		})
		curY += blockH + blockGap
	}

	return myui.Column().
		Label("block-editor").
		Focusable().
		Style(
			style.Padding(outerPad),
			style.Gap(blockGap),
			style.Width(width),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Radius(components.DefaultRadii.MD),
			style.Cursor(style.CursorText),
		).
		TextInputClient(state).
		OnPointer(func(ev myui.PointerEvent) {
			if len(state.blockMetrics) == 0 {
				return
			}
			targetIdx := len(state.blockMetrics) - 1
			for idx, m := range state.blockMetrics {
				if ev.Y < m.top+m.height+blockGap*0.5 {
					targetIdx = idx
					break
				}
			}
			m := state.blockMetrics[targetIdx]
			state.lastWidth = innerWidth
			state.HandleBlockPointer(targetIdx, myui.Point{
				X: max(float32(0), ev.X-outerPad-m.textPadX),
				Y: max(float32(0), ev.Y-m.top-innerPadY),
			}, ev)
		}).
		OnKey(state.HandleKey).
		Children(func() {
			for idx := range state.Blocks {
				i := idx
				b := &state.Blocks[i]
				shaped := shapedBlocks[i]
				m := state.blockMetrics[i]
				isActive := i == state.ActiveBlock
				myui.Box().
					Style(
						style.Width(innerWidth),
						style.Height(m.height),
						style.Radius(components.DefaultRadii.SM),
					).
					Draw(func(painter *myui.Painter, r myui.Rect) {
						if b.Kind == BlockCode {
							painter.Fill(r, p.CodeBg, components.DefaultRadii.SM)
						} else if b.Kind == BlockQuote {
							painter.Fill(myui.Rect{X: r.X, Y: r.Y + 2, W: 3, H: r.H - 4}, p.Accent, 1.5)
						}
						textX := r.X + m.textPadX
						if isActive && state.SelStart != state.SelEnd {
							for _, sr := range shaped.SelectionRects(state.SelStart, state.SelEnd) {
								painter.Fill(myui.Rect{
									X: textX + sr.X,
									Y: r.Y + innerPadY + sr.Y,
									W: sr.W,
									H: sr.H,
								}, p.Terminal.Selection, 2)
							}
						}
						if isActive && state.HasMark {
							for _, mr := range shaped.SelectionRects(state.MarkStart, state.MarkEnd) {
								painter.Line(
									textX+mr.X, r.Y+innerPadY+mr.Y+mr.H,
									textX+mr.X+mr.W, r.Y+innerPadY+mr.Y+mr.H,
									1.5, p.Accent,
								)
							}
						}
						shaped.Draw(painter, textX, r.Y+innerPadY, p.Ink)
						if isActive {
							caret := shaped.Caret(state.caretPos())
							painter.Fill(myui.Rect{
								X: textX + caret.X,
								Y: r.Y + innerPadY + caret.Y,
								W: 1.5,
								H: max(caret.H, 14),
							}, p.Accent, 0.75)
						}
					})
			}
		})
}
