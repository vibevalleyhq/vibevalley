package widgets

import (
	"unicode/utf16"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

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
func BlockEditor(p design.Palette, state *BlockEditorState, width float32) myui.Element {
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
	shapedBlocks := make([]design.ShapedEntry, len(state.Blocks))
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
			style.Radius(design.DefaultRadii.MD),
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
						style.Radius(design.DefaultRadii.SM),
					).
					Draw(func(painter *myui.Painter, r myui.Rect) {
						if b.Kind == BlockCode {
							painter.Fill(r, p.CodeBg, design.DefaultRadii.SM)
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
