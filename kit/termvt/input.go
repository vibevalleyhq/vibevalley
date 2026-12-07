package termvt

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Input encodes keyboard and mouse events into VT/xterm/Kitty ANSI byte streams.
type Input struct {
	pressed     []MouseButton
	lastCell    *Point
	OptionAsAlt bool
}

// NewInput creates an Input encoder with OptionAsAlt enabled (default).
func NewInput() *Input {
	return &Input{OptionAsAlt: true}
}

// EncodeKey encodes a keyboard event according to the active TermMode.
func (in *Input) EncodeKey(mode TermMode, input KeyInput) []byte {
	if mode.Any(ModeDisambiguateEscCodes | ModeReportAllKeysAsEsc) {
		if b := encodeKittyKey(mode, input, in.OptionAsAlt); len(b) > 0 {
			return b
		}
	}
	return encodeLegacyKey(mode, input, in.OptionAsAlt)
}

// EncodeMouse encodes a mouse event according to active mouse reporting modes.
// Returns nil when the program did not request mouse tracking.
func (in *Input) EncodeMouse(mode TermMode, size TermSize, input MouseInput) []byte {
	anyTracking := mode.Any(ModeMouseMask)

	var btnCode byte
	var isRelease, isMotion bool
	repeat := uint32(1)

	switch input.Kind {
	case MousePress:
		if !slices.Contains(in.pressed, input.Button) {
			in.pressed = append(in.pressed, input.Button)
		}
		pt := input.At
		in.lastCell = &pt
		btnCode = mouseButtonCode(input.Button)
	case MouseRelease:
		in.pressed = slices.DeleteFunc(in.pressed, func(b MouseButton) bool { return b == input.Button })
		pt := input.At
		in.lastCell = &pt
		btnCode = mouseButtonCode(input.Button)
		isRelease = true
	case MouseMove:
		reportMotion := mode.Has(ModeMouseMotion) || (mode.Has(ModeMouseDrag) && len(in.pressed) > 0)
		if !anyTracking || !reportMotion {
			return nil
		}
		if in.lastCell != nil && *in.lastCell == input.At {
			return nil
		}
		pt := input.At
		in.lastCell = &pt
		btnCode = 3
		if len(in.pressed) > 0 {
			btnCode = mouseButtonCode(in.pressed[0])
		}
		isMotion = true
	case MouseWheel:
		if input.WheelLines == 0 {
			return nil
		}
		if input.WheelLines > 0 {
			btnCode = 64
			repeat = min(uint32(input.WheelLines), 64)
		} else {
			btnCode = 65
			repeat = min(uint32(-input.WheelLines), 64)
		}
	default:
		return nil
	}

	if !anyTracking {
		return nil
	}

	maxCol := uint16(0)
	if size.Cols > 0 {
		maxCol = size.Cols - 1
	}
	maxRow := uint16(0)
	if size.Rows > 0 {
		maxRow = size.Rows - 1
	}
	col := min(input.At.Col, maxCol)
	row := min(input.At.Row, maxRow)

	var modBits byte
	if input.Mods.Shift {
		modBits |= 1 << 2
	}
	if input.Mods.Alt {
		modBits |= 1 << 3
	}
	if input.Mods.Ctrl {
		modBits |= 1 << 4
	}
	var motionBit byte
	if isMotion {
		motionBit = 32
	}

	var out []byte
	if mode.Has(ModeSGRMouse) {
		cb := btnCode | modBits | motionBit
		suffix := byte('M')
		if isRelease {
			suffix = 'm'
		}
		seq := fmt.Sprintf("\x1b[<%d;%d;%d%c", cb, uint32(col)+1, uint32(row)+1, suffix)
		for range repeat {
			out = append(out, seq...)
		}
		return out
	}

	base := btnCode
	if isRelease {
		base = 3
	}
	cb := base | modBits | motionBit
	x := uint32(col) + 1
	y := uint32(row) + 1
	if mode.Has(ModeUTF8Mouse) {
		var b strings.Builder
		b.WriteString("\x1b[M")
		b.WriteRune(rune(uint32(cb) + 32))
		b.WriteRune(rune(min(x, 2015) + 32))
		b.WriteRune(rune(min(y, 2015) + 32))
		seq := b.String()
		for range repeat {
			out = append(out, seq...)
		}
	} else if x <= 223 && y <= 223 {
		seq := []byte{
			0x1b, '[', 'M',
			satAddByte(cb, 32),
			satAddByte(byte(x), 32),
			satAddByte(byte(y), 32),
		}
		for range repeat {
			out = append(out, seq...)
		}
	}
	return out
}

func satAddByte(a, b byte) byte {
	s := uint16(a) + uint16(b)
	if s > 255 {
		return 255
	}
	return byte(s)
}

func mouseButtonCode(b MouseButton) byte {
	switch b {
	case MouseLeft:
		return 0
	case MouseMiddle:
		return 1
	case MouseRight:
		return 2
	default:
		return 0
	}
}

func isPrintableText(text string) bool {
	if text == "" {
		return false
	}
	for _, r := range text {
		if unicode.IsControl(r) || (r >= 0xF700 && r <= 0xF8FF) {
			return false
		}
	}
	return true
}

func xtermModParam(m Mods, optionAsAlt bool) byte {
	alt := m.Alt && optionAsAlt
	var bits byte
	if m.Shift {
		bits |= 1
	}
	if alt {
		bits |= 2
	}
	if m.Ctrl {
		bits |= 4
	}
	if bits == 0 {
		return 0
	}
	return bits + 1
}

func kittyModBits(m Mods, optionAsAlt bool) byte {
	alt := m.Alt && optionAsAlt
	var bits byte
	if m.Shift {
		bits |= 1
	}
	if alt {
		bits |= 2
	}
	if m.Ctrl {
		bits |= 4
	}
	if m.Cmd {
		bits |= 8
	}
	return bits
}

func unshiftedChar(c rune) rune {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	switch c {
	case ')':
		return '0'
	case '!':
		return '1'
	case '@':
		return '2'
	case '#':
		return '3'
	case '$':
		return '4'
	case '%':
		return '5'
	case '^':
		return '6'
	case '&':
		return '7'
	case '*':
		return '8'
	case '(':
		return '9'
	case '_':
		return '-'
	case '+':
		return '='
	case '{':
		return '['
	case '}':
		return ']'
	case '|':
		return '\\'
	case ':':
		return ';'
	case '"':
		return '\''
	case '<':
		return ','
	case '>':
		return '.'
	case '?':
		return '/'
	case '~':
		return '`'
	default:
		return c
	}
}

func formatCsiU(codepoint uint32, modBits byte) []byte {
	if modBits == 0 {
		return []byte(fmt.Sprintf("\x1b[%du", codepoint))
	}
	return []byte(fmt.Sprintf("\x1b[%d;%du", codepoint, modBits+1))
}

func encodeKittyKey(mode TermMode, input KeyInput, optionAsAlt bool) []byte {
	allAsEsc := mode.Has(ModeReportAllKeysAsEsc)
	modBits := kittyModBits(input.Mods, optionAsAlt)
	nonShiftMod := input.Mods.Ctrl || (input.Mods.Alt && optionAsAlt) || input.Mods.Cmd

	switch input.Key.Kind {
	case KeyEscape:
		return formatCsiU(27, modBits)
	case KeyEnter:
		if allAsEsc || modBits != 0 {
			return formatCsiU(13, modBits)
		}
	case KeyTab:
		if allAsEsc || modBits != 0 {
			return formatCsiU(9, modBits)
		}
	case KeyBackspace:
		if allAsEsc || modBits != 0 {
			return formatCsiU(127, modBits)
		}
	case KeyChar:
		if allAsEsc || nonShiftMod {
			r, size := utf8.DecodeRuneInString(input.Key.Char)
			if size > 0 {
				return formatCsiU(uint32(unshiftedChar(r)), modBits)
			}
		}
	}
	return nil
}

func encodeCsiCursor(letter byte, appCursor bool, modParam byte) []byte {
	if modParam != 0 {
		return []byte(fmt.Sprintf("\x1b[1;%d%c", modParam, letter))
	}
	if appCursor {
		return []byte{'\x1b', 'O', letter}
	}
	return []byte{'\x1b', '[', letter}
}

func encodeCsiTilde(code byte, modParam byte) []byte {
	if modParam != 0 {
		return []byte(fmt.Sprintf("\x1b[%d;%d~", code, modParam))
	}
	return []byte(fmt.Sprintf("\x1b[%d~", code))
}

func encodeFunctionKey(n uint8, modParam byte) []byte {
	switch n {
	case 1, 2, 3, 4:
		letters := [4]byte{'P', 'Q', 'R', 'S'}
		letter := letters[n-1]
		if modParam != 0 {
			return []byte(fmt.Sprintf("\x1b[1;%d%c", modParam, letter))
		}
		return []byte{'\x1b', 'O', letter}
	case 5:
		return encodeCsiTilde(15, modParam)
	case 6:
		return encodeCsiTilde(17, modParam)
	case 7:
		return encodeCsiTilde(18, modParam)
	case 8:
		return encodeCsiTilde(19, modParam)
	case 9:
		return encodeCsiTilde(20, modParam)
	case 10:
		return encodeCsiTilde(21, modParam)
	case 11:
		return encodeCsiTilde(23, modParam)
	case 12:
		return encodeCsiTilde(24, modParam)
	case 13:
		return encodeCsiTilde(25, modParam)
	case 14:
		return encodeCsiTilde(26, modParam)
	case 15:
		return encodeCsiTilde(28, modParam)
	case 16:
		return encodeCsiTilde(29, modParam)
	case 17:
		return encodeCsiTilde(31, modParam)
	case 18:
		return encodeCsiTilde(32, modParam)
	case 19:
		return encodeCsiTilde(33, modParam)
	case 20:
		return encodeCsiTilde(34, modParam)
	default:
		return nil
	}
}

func ctrlByte(c rune) (byte, bool) {
	if c >= 'A' && c <= 'Z' {
		c = c + ('a' - 'A')
	}
	if c >= 'a' && c <= 'z' {
		return byte(c-'a') + 1, true
	}
	switch c {
	case ' ', '@', '2':
		return 0x00, true
	case '[', '3':
		return 0x1b, true
	case '\\', '4':
		return 0x1c, true
	case ']', '5':
		return 0x1d, true
	case '^', '6', '~':
		return 0x1e, true
	case '_', '7', '/', '-':
		return 0x1f, true
	case '?', '8':
		return 0x7f, true
	default:
		return 0, false
	}
}

func encodeLegacyKey(mode TermMode, input KeyInput, optionAsAlt bool) []byte {
	m := input.Mods
	appCursor := mode.Has(ModeAppCursor)
	// Named keys always honor Alt regardless of optionAsAlt (e.g. Alt+Left).
	namedMod := xtermModParam(m, true)

	switch input.Key.Kind {
	case KeyEnter:
		if m.Alt && optionAsAlt {
			return []byte{'\x1b', '\r'}
		}
		return []byte{'\r'}
	case KeyTab:
		if m.Shift {
			return []byte("\x1b[Z")
		}
		if m.Alt && optionAsAlt {
			return []byte{'\x1b', '\t'}
		}
		return []byte{'\t'}
	case KeyBackspace:
		base := byte(0x7f)
		if m.Ctrl {
			base = 0x08
		}
		if m.Alt && optionAsAlt {
			return []byte{'\x1b', base}
		}
		return []byte{base}
	case KeyEscape:
		if m.Alt && optionAsAlt {
			return []byte{'\x1b', '\x1b'}
		}
		return []byte{'\x1b'}
	case KeyInsert:
		return encodeCsiTilde(2, namedMod)
	case KeyDelete:
		return encodeCsiTilde(3, namedMod)
	case KeyPageUp:
		return encodeCsiTilde(5, namedMod)
	case KeyPageDown:
		return encodeCsiTilde(6, namedMod)
	case KeyUp:
		return encodeCsiCursor('A', appCursor, namedMod)
	case KeyDown:
		return encodeCsiCursor('B', appCursor, namedMod)
	case KeyRight:
		return encodeCsiCursor('C', appCursor, namedMod)
	case KeyLeft:
		return encodeCsiCursor('D', appCursor, namedMod)
	case KeyHome:
		return encodeCsiCursor('H', appCursor, namedMod)
	case KeyEnd:
		return encodeCsiCursor('F', appCursor, namedMod)
	case KeyF:
		return encodeFunctionKey(input.Key.F, namedMod)
	case KeyChar:
		return encodeCharKey(input.Key.Char, input.Text, m, optionAsAlt)
	default:
		return nil
	}
}

func encodeCharKey(s, platformText string, m Mods, optionAsAlt bool) []byte {
	first, firstSize := utf8.DecodeRuneInString(s)
	if m.Ctrl {
		if firstSize > 0 {
			if b, ok := ctrlByte(first); ok {
				if m.Alt && optionAsAlt {
					return []byte{0x1b, b}
				}
				return []byte{b}
			}
		}
		return nil
	}
	if m.Cmd {
		return nil
	}

	typed := s
	if m.Shift && firstSize == len(s) && first >= 'a' && first <= 'z' {
		typed = string(first - ('a' - 'A'))
	}

	if m.Alt && optionAsAlt {
		out := make([]byte, 0, 1+len(typed))
		out = append(out, 0x1b)
		out = append(out, typed...)
		return out
	}

	text := typed
	if isPrintableText(platformText) {
		text = platformText
	}
	if isPrintableText(text) {
		return []byte(text)
	}
	return nil
}
