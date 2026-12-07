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

	undoStack  []editorSnapshot
	redoStack  []editorSnapshot
	lastShaped components.ShapedEntry
	lastWidth  float32
	themeEpoch uint64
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
	return s.lastShaped.IndexAt(pt), true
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

	return myui.Column().
		Label("block-editor").
		Focusable().
		Style(
			style.Padding(12),
			style.Gap(8),
			style.Width(width),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Radius(components.DefaultRadii.MD),
			style.Cursor(style.CursorText),
		).
		TextInputClient(state).
		OnKey(func(ev myui.KeyEvent) bool {
			if ev.Mods&myui.Cmd != 0 && ev.Key == myui.KeyZ {
				if ev.Mods&myui.Shift != 0 {
					return state.Redo()
				}
				return state.Undo()
			}
			switch ev.Key {
			case myui.KeyEnter:
				state.SplitBlock()
				return true
			case myui.KeyBackspace:
				state.Backspace()
				return true
			case myui.KeyLeft:
				state.SelStart = components.PrevGraphemeUTF16(state.Active().Text, state.SelStart)
				state.SelEnd = state.SelStart
				return true
			case myui.KeyRight:
				state.SelStart = components.NextGraphemeUTF16(state.Active().Text, state.SelStart)
				state.SelEnd = state.SelStart
				return true
			}
			return false
		}).
		Children(func() {
			innerWidth := max(float32(80), width-24)
			for idx := range state.Blocks {
				i := idx
				b := &state.Blocks[i]
				shaped := state.layoutForBlock(b, innerWidth)
				isActive := i == state.ActiveBlock
				if isActive {
					state.lastShaped = shaped
				}
				blockH := max(shaped.Height, state.fontForBlock(b.Kind).Size*1.5)
				myui.Box().
					IgnoreInput(true).
					Style(
						style.Width(innerWidth),
						style.Height(blockH+8),
						style.Radius(components.DefaultRadii.SM),
					).
					Draw(func(painter *myui.Painter, r myui.Rect) {
						if b.Kind == BlockCode {
							painter.Fill(r, p.CodeBg, components.DefaultRadii.SM)
						} else if b.Kind == BlockQuote {
							painter.Fill(myui.Rect{X: r.X, Y: r.Y + 2, W: 3, H: r.H - 4}, p.Accent, 1.5)
						}
						textX := r.X + 4
						if b.Kind == BlockQuote {
							textX += 8
						}
						if isActive && state.SelStart != state.SelEnd {
							for _, sr := range shaped.SelectionRects(state.SelStart, state.SelEnd) {
								painter.Fill(myui.Rect{
									X: textX + sr.X,
									Y: r.Y + 4 + sr.Y,
									W: sr.W,
									H: sr.H,
								}, p.Terminal.Selection, 2)
							}
						}
						if isActive && state.HasMark {
							for _, mr := range shaped.SelectionRects(state.MarkStart, state.MarkEnd) {
								painter.Line(
									textX+mr.X, r.Y+4+mr.Y+mr.H,
									textX+mr.X+mr.W, r.Y+4+mr.Y+mr.H,
									1.5, p.Accent,
								)
							}
						}
						shaped.Draw(painter, textX, r.Y+4, p.Ink)
						if isActive {
							caret := shaped.Caret(state.SelEnd)
							painter.Fill(myui.Rect{
								X: textX + caret.X,
								Y: r.Y + 4 + caret.Y,
								W: 1.5,
								H: max(caret.H, 14),
							}, p.Accent, 0.75)
						}
					})
			}
		})
}
