// Package termvt implements a pure synchronous VT/ANSI terminal state machine,
// screen grid with scrollback and reflow, immutable viewport snapshots, ANSI
// key/mouse/paste encoders, cell/word/line selection, OSC 7/8/133 scanning,
// URL & file:line:col link detection, and status/title heuristics.
//
// Zero OS PTY, process spawning, or internal/* dependencies.
package termvt

// TermSize describes terminal dimensions in grid cells and optional cell pixel metrics.
type TermSize struct {
	Cols         uint16
	Rows         uint16
	CellWidthPx  uint16
	CellHeightPx uint16
}

// Rgb is an 8-bit sRGB color triplet.
type Rgb struct {
	R uint8 `json:"r"`
	G uint8 `json:"g"`
	B uint8 `json:"b"`
}

// Theme defines palette colors used to resolve ANSI and default terminal colors.
type Theme struct {
	Foreground Rgb     `json:"foreground"`
	Background Rgb     `json:"background"`
	Cursor     Rgb     `json:"cursor"`
	Selection  Rgb     `json:"selection"`
	Ansi       [16]Rgb `json:"ansi"`
}

// CellStyle holds resolved RGB foreground/background and text attributes for a Run.
// Inverse and Hidden flags are already applied.
type CellStyle struct {
	Fg            Rgb
	Bg            Rgb
	HasBg         bool // false = theme background (lets the renderer skip painting it)
	Bold          bool
	Italic        bool
	Dim           bool
	Underline     bool
	Strikethrough bool
}

// Run is a sequence of consecutive grid cells sharing a single CellStyle and Hyperlink.
// Text holds the UTF-8 graphemes; Cols is the grid column span (wide chars count as 2).
type Run struct {
	StartCol  uint16
	Cols      uint16
	Text      string
	Style     CellStyle
	Hyperlink string
}

// Row is an immutable rendered viewport row.
type Row struct {
	Runs    []Run
	Wrapped bool // true when this row soft-wraps into the next row
}

// Equal reports whether two rows have identical runs and wrap flag.
func (r *Row) Equal(other *Row) bool {
	if r == other {
		return true
	}
	if r == nil || other == nil || r.Wrapped != other.Wrapped || len(r.Runs) != len(other.Runs) {
		return false
	}
	for i := range r.Runs {
		if r.Runs[i] != other.Runs[i] {
			return false
		}
	}
	return true
}

// CursorShape identifies the rendered shape of the terminal cursor.
type CursorShape uint8

const (
	CursorBlock CursorShape = iota
	CursorBar
	CursorUnderline
)

// Cursor describes the viewport-relative cursor state.
type Cursor struct {
	Col      uint16
	Row      uint16
	Visible  bool
	Shape    CursorShape
	Blinking bool
}

// Point is a 0-based (Row, Col) coordinate in the visible viewport.
type Point struct {
	Row uint16
	Col uint16
}

// Less reports whether p precedes other in reading order.
func (p Point) Less(other Point) bool {
	if p.Row != other.Row {
		return p.Row < other.Row
	}
	return p.Col < other.Col
}

// LessEq reports whether p precedes or equals other in reading order.
func (p Point) LessEq(other Point) bool {
	return p == other || p.Less(other)
}

// SelectionRange is a normalized viewport selection range where Start <= End.
type SelectionRange struct {
	Start Point
	End   Point
}

// Snapshot is an immutable picture of the visible terminal viewport.
// Unchanged *Row pointers are shared across consecutive snapshots.
type Snapshot struct {
	Seq             uint64
	Size            TermSize
	Rows            []*Row
	Cursor          Cursor
	Title           string
	HasTitle        bool
	ScrollOffset    int
	ScrollbackLen   int
	Selection       *SelectionRange
	AltScreen       bool
	MouseReporting  bool
	AlternateScroll bool
}

// CommandBlock represents one shell command delimited by OSC 133 marks.
type CommandBlock struct {
	ID         uint64
	Command    string
	ExitCode   *int
	DurationMS *uint64
}

// TermEventKind classifies events emitted by a terminal session.
type TermEventKind uint8

const (
	EventDirty TermEventKind = iota
	EventTitleChanged
	EventCwdChanged
	EventBell
	EventCommandStarted
	EventCommandFinished
	EventExited
)

// TermEvent is a semantic or rendering notification emitted by a terminal session.
type TermEvent struct {
	Kind     TermEventKind
	Title    string
	Cwd      string
	Command  *CommandBlock
	ExitCode *int
}

// Mods represents keyboard/mouse modifier keys.
type Mods struct {
	Shift bool
	Ctrl  bool
	Alt   bool
	Cmd   bool
}

// KeyKind enumerates logical key types.
type KeyKind uint8

const (
	KeyChar KeyKind = iota
	KeyEnter
	KeyTab
	KeyBackspace
	KeyEscape
	KeyDelete
	KeyInsert
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyHome
	KeyEnd
	KeyPageUp
	KeyPageDown
	KeyF
)

// Key identifies a pressed key.
type Key struct {
	Kind KeyKind
	Char string // populated when Kind == KeyChar
	F    uint8  // function key number 1..20 when Kind == KeyF
}

// CharKey builds a printable character Key.
func CharKey(s string) Key { return Key{Kind: KeyChar, Char: s} }

// FuncKey builds a function key F1..F20.
func FuncKey(n uint8) Key { return Key{Kind: KeyF, F: n} }

// NamedKey builds a non-character named Key.
func NamedKey(kind KeyKind) Key { return Key{Kind: kind} }

// KeyInput describes a keyboard event to encode for the terminal.
type KeyInput struct {
	Key  Key
	Mods Mods
	// Text is optional platform-composed text produced for this key press.
	Text string
}

// MouseButton identifies a mouse button.
type MouseButton uint8

const (
	MouseLeft MouseButton = iota
	MouseMiddle
	MouseRight
)

// MouseKind identifies a mouse action.
type MouseKind uint8

const (
	MousePress MouseKind = iota
	MouseRelease
	MouseMove
	MouseWheel
)

// MouseInput describes a mouse event at a viewport cell.
type MouseInput struct {
	Kind       MouseKind
	Button     MouseButton
	WheelLines int32 // positive = scroll up
	At         Point
	Mods       Mods
}

// SelectionMode controls how terminal text selection expands.
type SelectionMode uint8

const (
	SelectionCell SelectionMode = iota
	SelectionWord
	SelectionLine
)

// TermMode is a bitset of active DEC/xterm/Kitty terminal modes.
type TermMode uint32

const (
	ModeNone TermMode = 0

	ModeShowCursor           TermMode = 1 << iota
	ModeAppCursor                     // DECCKM (?1)
	ModeAppKeypad                     // DECKPAM
	ModeLineWrap                      // DECAWM (?7)
	ModeInsert                        // IRM (4)
	ModeOrigin                        // DECOM (?6)
	ModeLNM                           // LNM (20)
	ModeAltScreen                     // ?47 / ?1047 / ?1049
	ModeBracketedPaste                // ?2004
	ModeFocusInOut                    // ?1004
	ModeMouseReportClick              // ?1000
	ModeMouseDrag                     // ?1002
	ModeMouseMotion                   // ?1003
	ModeSGRMouse                      // ?1006
	ModeUTF8Mouse                     // ?1005
	ModeAlternateScroll               // ?1007
	ModeDisambiguateEscCodes          // Kitty keyboard flag 1
	ModeReportAllKeysAsEsc            // Kitty keyboard flag 8
	ModeSyncUpdate                    // ?2026

	ModeMouseMask = ModeMouseReportClick | ModeMouseDrag | ModeMouseMotion
	ModeDefault   = ModeShowCursor | ModeLineWrap | ModeAlternateScroll
)

// Has reports whether all flags in mask are set.
func (m TermMode) Has(mask TermMode) bool {
	return m&mask == mask
}

// Any reports whether any flag in mask is set.
func (m TermMode) Any(mask TermMode) bool {
	return m&mask != 0
}
