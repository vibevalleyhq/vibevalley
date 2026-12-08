package surfaces

import (
	"fmt"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/termvt"
)

const (
	termPadX       float32 = 8
	termPadY       float32 = 6
	termMinFont    float32 = 10
	termMaxFont    float32 = 24
	termDefaultFnt float32 = 13
)

func toTermVTMods(m myui.Modifiers) termvt.Mods {
	return termvt.Mods{
		Shift: m&myui.Shift != 0,
		Ctrl:  m&myui.Ctrl != 0,
		Alt:   m&myui.Alt != 0,
		Cmd:   m&myui.Cmd != 0,
	}
}

// TranslateTerminalKey maps a mygo/ui Key + Modifiers into a termvt.KeyInput.
// Returns (input, true) for non-character control/navigation/function/Ctrl/Alt keys.
func TranslateTerminalKey(key myui.Key, mods myui.Modifiers) (termvt.KeyInput, bool) {
	vtMods := toTermVTMods(mods)
	switch key {
	case myui.KeyEnter:
		return termvt.KeyInput{Key: termvt.NamedKey(termvt.KeyEnter), Mods: vtMods}, true
	case myui.KeyBackspace:
		return termvt.KeyInput{Key: termvt.NamedKey(termvt.KeyBackspace), Mods: vtMods}, true
	case myui.KeyTab:
		return termvt.KeyInput{Key: termvt.NamedKey(termvt.KeyTab), Mods: vtMods}, true
	case myui.KeyEscape:
		return termvt.KeyInput{Key: termvt.NamedKey(termvt.KeyEscape), Mods: vtMods}, true
	case myui.KeyDelete:
		return termvt.KeyInput{Key: termvt.NamedKey(termvt.KeyDelete), Mods: vtMods}, true
	case myui.KeyUp:
		return termvt.KeyInput{Key: termvt.NamedKey(termvt.KeyUp), Mods: vtMods}, true
	case myui.KeyDown:
		return termvt.KeyInput{Key: termvt.NamedKey(termvt.KeyDown), Mods: vtMods}, true
	case myui.KeyLeft:
		return termvt.KeyInput{Key: termvt.NamedKey(termvt.KeyLeft), Mods: vtMods}, true
	case myui.KeyRight:
		return termvt.KeyInput{Key: termvt.NamedKey(termvt.KeyRight), Mods: vtMods}, true
	case myui.KeyHome:
		return termvt.KeyInput{Key: termvt.NamedKey(termvt.KeyHome), Mods: vtMods}, true
	case myui.KeyEnd:
		return termvt.KeyInput{Key: termvt.NamedKey(termvt.KeyEnd), Mods: vtMods}, true
	case myui.KeyPageUp:
		return termvt.KeyInput{Key: termvt.NamedKey(termvt.KeyPageUp), Mods: vtMods}, true
	case myui.KeyPageDown:
		return termvt.KeyInput{Key: termvt.NamedKey(termvt.KeyPageDown), Mods: vtMods}, true
	}
	if key >= myui.KeyF1 && key <= myui.KeyF12 {
		n := uint8(key - myui.KeyF1 + 1)
		return termvt.KeyInput{Key: termvt.FuncKey(n), Mods: vtMods}, true
	}
	if (mods&(myui.Ctrl|myui.Alt) != 0) && mods&myui.Cmd == 0 {
		if key >= myui.KeyA && key <= myui.KeyZ {
			ch := string(rune('a' + (key - myui.KeyA)))
			return termvt.KeyInput{Key: termvt.CharKey(ch), Mods: vtMods}, true
		}
		if key >= myui.Key0 && key <= myui.Key9 {
			ch := string(rune('0' + (key - myui.Key0)))
			return termvt.KeyInput{Key: termvt.CharKey(ch), Mods: vtMods}, true
		}
	}
	return termvt.KeyInput{}, false
}

func pointToTerminalCell(state *TerminalSurfaceState, snap TerminalSnapshot, x, y float32) termvt.Point {
	cw := state.CellWidth
	ch := state.CellHeight
	if cw <= 0 {
		cw = 7.8
	}
	if ch <= 0 {
		ch = 18
	}
	col := max(0, int((x-termPadX)/cw))
	row := max(0, int((y-termPadY)/ch))
	if snap.Cols > 0 && col >= snap.Cols {
		col = snap.Cols - 1
	}
	if snap.Rows > 0 && row >= snap.Rows {
		row = snap.Rows - 1
	}
	return termvt.Point{Row: uint16(row), Col: uint16(col)}
}

func handleTerminalKey(state *TerminalSurfaceState, backend TerminalBackend, ev myui.KeyEvent) bool {
	if backend == nil {
		return false
	}
	ib, hasInteractive := backend.(InteractiveTerminalBackend)

	// Font zoom shortcuts: Cmd+=, Cmd+-, Cmd+0
	if ev.Mods&myui.Cmd != 0 {
		switch ev.Key {
		case myui.KeyEqual:
			if state.FontSize < termMaxFont {
				state.FontSize++
				state.measuredSize = 0
			}
			return true
		case myui.KeyMinus:
			if state.FontSize > termMinFont {
				state.FontSize--
				state.measuredSize = 0
			}
			return true
		case myui.Key0:
			state.FontSize = termDefaultFnt
			state.measuredSize = 0
			return true
		case myui.KeyC:
			if hasInteractive {
				if sel, ok := ib.SelectionText(); ok && sel != "" {
					if c := myui.Current(); c != nil {
						c.Clipboard().SetText(sel)
					}
					return true
				}
			}
			return false
		case myui.KeyV:
			if c := myui.Current(); c != nil {
				if txt := c.Clipboard().Text(); txt != "" {
					if hasInteractive {
						ib.ScrollToBottom()
						ib.Paste(txt)
					} else {
						_ = backend.WriteInput([]byte(txt))
					}
					return true
				}
			}
			return false
		case myui.KeyK:
			if hasInteractive {
				ib.SelectionClear()
				ib.ScrollToBottom()
			}
			_ = backend.WriteInput([]byte{0x0c})
			return true
		}
		return false
	}

	// Shift+PageUp / Shift+PageDown local scrollback navigation
	if hasInteractive && ev.Mods&myui.Shift != 0 {
		snap := backend.Snapshot()
		page := max(1, snap.Rows-2)
		switch ev.Key {
		case myui.KeyPageUp:
			ib.ScrollLines(page)
			return true
		case myui.KeyPageDown:
			ib.ScrollLines(-page)
			return true
		}
	}

	if hasInteractive {
		if ki, ok := TranslateTerminalKey(ev.Key, ev.Mods); ok {
			ib.SelectionClear()
			ib.ScrollToBottom()
			ib.SendKey(ki)
			return true
		}
		return false
	}

	if seq := EncodeTerminalKey(ev.Key, ev.Mods); len(seq) > 0 {
		_ = backend.WriteInput(seq)
		return true
	}
	return false
}

func handleTerminalScroll(state *TerminalSurfaceState, backend TerminalBackend, ev myui.ScrollEvent) bool {
	ib, ok := backend.(InteractiveTerminalBackend)
	if !ok {
		return false
	}
	ch := state.CellHeight
	if ch <= 0 {
		ch = 18
	}
	state.scrollAccum += ev.DY
	lines := int(state.scrollAccum / ch)
	if lines == 0 {
		return true
	}
	state.scrollAccum -= float32(lines) * ch

	snap := backend.Snapshot()
	if snap.MouseReporting && ev.Mods&myui.Shift == 0 {
		cell := pointToTerminalCell(state, snap, ev.X, ev.Y)
		ib.SendMouse(termvt.MouseInput{
			Kind:       termvt.MouseWheel,
			WheelLines: int32(lines),
			At:         cell,
			Mods:       toTermVTMods(ev.Mods),
		})
		return true
	}
	ib.ScrollLines(lines)
	return true
}

func handleTerminalPointer(state *TerminalSurfaceState, backend TerminalBackend, ev myui.PointerEvent) {
	ib, ok := backend.(InteractiveTerminalBackend)
	if !ok {
		return
	}
	snap := backend.Snapshot()
	cell := pointToTerminalCell(state, snap, ev.X, ev.Y)

	// Cmd+hover / Cmd+click URL or file:line links
	if ev.Mods&myui.Cmd != 0 {
		match := ib.LinkAt(cell, state.ProjectRoot)
		if match != nil {
			if match.Target.Kind == termvt.LinkTargetURL {
				state.HoverLink = match.Target.URL
			} else {
				state.HoverLink = match.Target.Path
			}
			if ev.Kind == myui.PointerPress && ev.Button == 0 {
				if match.Target.Kind == termvt.LinkTargetURL {
					if c := myui.Current(); c != nil {
						c.OpenURL(match.Target.URL)
					}
				} else if match.Target.Kind == termvt.LinkTargetFile && state.OnOpenFile != nil {
					line, col := 0, 0
					if match.Target.Line != nil {
						line = int(*match.Target.Line)
					}
					if match.Target.Col != nil {
						col = int(*match.Target.Col)
					}
					state.OnOpenFile(match.Target.Path, line, col)
				}
			}
		} else {
			state.HoverLink = ""
		}
		return
	}
	state.HoverLink = ""

	// Forward mouse events to PTY apps (vim, tmux, htop) when MouseReporting is enabled and Shift is not held
	if snap.MouseReporting && ev.Mods&myui.Shift == 0 {
		btn := termvt.MouseLeft
		switch ev.Button {
		case 1:
			btn = termvt.MouseRight
		case 2:
			btn = termvt.MouseMiddle
		}
		var kind termvt.MouseKind
		switch ev.Kind {
		case myui.PointerPress:
			kind = termvt.MousePress
		case myui.PointerRelease:
			kind = termvt.MouseRelease
		default:
			kind = termvt.MouseMove
		}
		ib.SendMouse(termvt.MouseInput{
			Kind:   kind,
			Button: btn,
			At:     cell,
			Mods:   toTermVTMods(ev.Mods),
		})
		return
	}

	// Local text selection (single click = cell drag, double = word, triple = line)
	switch ev.Kind {
	case myui.PointerPress:
		if ev.Button != 0 {
			return
		}
		mode := termvt.SelectionCell
		if ev.Clicks == 2 {
			mode = termvt.SelectionWord
		} else if ev.Clicks >= 3 {
			mode = termvt.SelectionLine
		}
		state.selecting = true
		ib.SelectionStart(cell, mode)
	case myui.PointerMove:
		if state.selecting {
			ib.SelectionExtend(cell)
		}
	case myui.PointerRelease:
		state.selecting = false
	}
}

func formatScrollbackBadge(offset int) string {
	return fmt.Sprintf("↑ %d", offset)
}
