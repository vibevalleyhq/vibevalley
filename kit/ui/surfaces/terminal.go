// Package surfaces provides VibeValley's Tier 3 full-pane GPU surfaces built on kit/ui/components,
// kit/ui/widgets, and github.com/egoist/mygo/ui (v1.0.0-beta.6): GPU terminal surface, file/diff/markdown
// viewer surface, and pan/zoom GPU host surfaces for whiteboard, chart, dolly, and pixel farm renderers.
package surfaces

import (
	"strings"
	"unicode/utf16"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// TerminalCellAttrs packs cell text styling flags for glyph-run batching.
type TerminalCellAttrs uint16

const (
	TermAttrBold TerminalCellAttrs = 1 << iota
	TermAttrItalic
	TermAttrUnderline
	TermAttrDim
	TermAttrInverse
	TermAttrStrikethrough
	TermAttrWideSpacer
)

// TerminalCell represents one grid cell in a terminal viewport snapshot.
type TerminalCell struct {
	Text      string
	FG        style.Color
	BG        style.Color
	HasFG     bool
	HasBG     bool
	Attrs     TerminalCellAttrs
	Hyperlink string
	Selected  bool
}

// TerminalCursorStyle selects the visual shape of the terminal cursor.
type TerminalCursorStyle uint8

const (
	CursorBlock TerminalCursorStyle = iota
	CursorBar
	CursorUnderline
)

// TerminalSnapshot is an immutable viewport frame rendered by TerminalSurface.
type TerminalSnapshot struct {
	Cols           int
	Rows           int
	Cells          []TerminalCell
	CursorRow      int
	CursorCol      int
	CursorShow     bool
	CursorStyle    TerminalCursorStyle
	Title          string
	CWD            string
	ScrollOffset   int
	ScrollbackLen  int
	MouseReporting bool
}

// TerminalRun is one batched horizontal glyph run sharing identical attributes and colors.
type TerminalRun struct {
	Row    int
	Col    int
	Span   int
	Text   string
	FG     style.Color
	BG     style.Color
	HasBG  bool
	Attrs  TerminalCellAttrs
	IsLink bool
}

// BatchRowRuns groups contiguous cells on a single row that share foreground, background,
// attributes, and hyperlink state into minimal GPU draw runs.
func BatchRowRuns(snap TerminalSnapshot, row int, pal components.TerminalPalette) []TerminalRun {
	if row < 0 || row >= snap.Rows || snap.Cols <= 0 {
		return nil
	}
	base := row * snap.Cols
	if base+snap.Cols > len(snap.Cells) {
		return nil
	}
	runs := make([]TerminalRun, 0, 8)
	var buf strings.Builder
	var cur TerminalRun
	active := false

	flush := func() {
		if !active {
			return
		}
		cur.Text = buf.String()
		runs = append(runs, cur)
		buf.Reset()
		active = false
	}

	for col := 0; col < snap.Cols; col++ {
		cell := snap.Cells[base+col]
		if cell.Attrs&TermAttrWideSpacer != 0 {
			if active {
				cur.Span++
			}
			continue
		}
		fg := pal.Foreground
		if cell.HasFG {
			fg = cell.FG
		}
		bg := pal.Background
		hasBG := cell.HasBG
		if hasBG {
			bg = cell.BG
		}
		if cell.Attrs&TermAttrInverse != 0 {
			fg, bg = bg, fg
			hasBG = true
		}
		if cell.Selected {
			bg = pal.Selection
			hasBG = true
		}
		if cell.Attrs&TermAttrDim != 0 {
			fg = fg.Alpha(0.6)
		}
		isLink := cell.Hyperlink != ""
		ch := cell.Text
		if ch == "" {
			ch = " "
		}

		sameStyle := active &&
			cur.FG == fg &&
			cur.HasBG == hasBG &&
			(!hasBG || cur.BG == bg) &&
			cur.Attrs == cell.Attrs &&
			cur.IsLink == isLink

		if !sameStyle {
			flush()
			cur = TerminalRun{
				Row:    row,
				Col:    col,
				Span:   1,
				FG:     fg,
				BG:     bg,
				HasBG:  hasBG,
				Attrs:  cell.Attrs,
				IsLink: isLink,
			}
			active = true
		} else {
			cur.Span++
		}
		buf.WriteString(ch)
	}
	flush()
	return runs
}

// TerminalBackend connects TerminalSurface to a live or headless terminal session.
type TerminalBackend interface {
	Snapshot() TerminalSnapshot
	WriteInput(data []byte) error
	Resize(cols, rows int) error
}

// TerminalSurfaceState holds GPU rendering configuration, IME preedit state, and scratch arena.
type TerminalSurfaceState struct {
	FontFamily  string
	FontSize    float32
	CellWidth   float32
	CellHeight  float32
	Arena       *components.FrameArena
	LastCols    int
	LastRows    int
	HoverLink   string
	ProjectRoot string
	OnOpenFile  func(path string, line, col int)

	cursorOrigin myui.Point
	measuredSize float32
	scrollAccum  float32
	selecting    bool
	preedit      string
	selStart     int
	selEnd       int
	onCommit     func(text string)
}

// NewTerminalSurfaceState allocates a TerminalSurfaceState with default monospace metrics.
func NewTerminalSurfaceState() *TerminalSurfaceState {
	return &TerminalSurfaceState{
		FontFamily: components.DefaultTypography.TerminalMono,
		FontSize:   13,
		CellWidth:  7.8,
		CellHeight: 18,
		Arena:      components.NewFrameArena(),
	}
}

// Preedit returns the active IME composition string, if any.
func (s *TerminalSurfaceState) Preedit() string {
	return s.preedit
}

// --- myui.TextInputClient for native CJK IME inside GPU terminal ---

func (s *TerminalSurfaceState) TextForRange(r myui.TextInputRange) (string, myui.TextInputRange) {
	u16 := utf16.Encode([]rune(s.preedit))
	start := max(0, min(r.Start, len(u16)))
	end := max(start, min(r.End, len(u16)))
	return string(utf16.Decode(u16[start:end])), myui.TextInputRange{Start: start, End: end}
}

func (s *TerminalSurfaceState) Selection() myui.TextInputSelection {
	return myui.TextInputSelection{
		Range: myui.TextInputRange{Start: s.selStart, End: s.selEnd},
	}
}

func (s *TerminalSurfaceState) MarkedRange() (myui.TextInputRange, bool) {
	if s.preedit == "" {
		return myui.TextInputRange{}, false
	}
	n := len(utf16.Encode([]rune(s.preedit)))
	return myui.TextInputRange{Start: 0, End: n}, true
}

func (s *TerminalSurfaceState) ReplaceText(_ *myui.TextInputRange, text string) {
	s.preedit = ""
	s.selStart, s.selEnd = 0, 0
	if text != "" && s.onCommit != nil {
		s.onCommit(text)
	}
}

func (s *TerminalSurfaceState) SetMarkedText(_ *myui.TextInputRange, text string, sel myui.TextInputRange) {
	s.preedit = text
	n := len(utf16.Encode([]rune(text)))
	s.selStart = max(0, min(sel.Start, n))
	s.selEnd = max(s.selStart, min(sel.End, n))
}

func (s *TerminalSurfaceState) UnmarkText() {
	committed := s.preedit
	s.preedit = ""
	s.selStart, s.selEnd = 0, 0
	if committed != "" && s.onCommit != nil {
		s.onCommit(committed)
	}
}

func (s *TerminalSurfaceState) BoundsForRange(r myui.TextInputRange) (myui.Rect, myui.TextInputRange, bool) {
	span := max(1, r.End-r.Start)
	return myui.Rect{
		X: s.cursorOrigin.X + float32(r.Start)*s.CellWidth,
		Y: s.cursorOrigin.Y,
		W: float32(span) * s.CellWidth,
		H: s.CellHeight,
	}, r, true
}

func (s *TerminalSurfaceState) IndexForPoint(pt myui.Point) (int, bool) {
	if s.CellWidth <= 0 {
		return 0, true
	}
	return max(0, int(pt.X/s.CellWidth)), true
}

// EncodeTerminalKey translates a mygo/ui Key + Modifiers into ANSI/VT input bytes.
func EncodeTerminalKey(key myui.Key, mods myui.Modifiers) []byte {
	if mods&myui.Ctrl != 0 && key >= myui.KeyA && key <= myui.KeyZ {
		return []byte{byte(key - myui.KeyA + 1)}
	}
	switch key {
	case myui.KeyEnter:
		return []byte{'\r'}
	case myui.KeyBackspace:
		return []byte{0x7f}
	case myui.KeyTab:
		if mods&myui.Shift != 0 {
			return []byte("\x1b[Z")
		}
		return []byte{'\t'}
	case myui.KeyEscape:
		return []byte{0x1b}
	case myui.KeyUp:
		return []byte("\x1b[A")
	case myui.KeyDown:
		return []byte("\x1b[B")
	case myui.KeyRight:
		return []byte("\x1b[C")
	case myui.KeyLeft:
		return []byte("\x1b[D")
	case myui.KeyHome:
		return []byte("\x1b[H")
	case myui.KeyEnd:
		return []byte("\x1b[F")
	case myui.KeyPageUp:
		return []byte("\x1b[5~")
	case myui.KeyPageDown:
		return []byte("\x1b[6~")
	case myui.KeyDelete:
		return []byte("\x1b[3~")
	default:
		return nil
	}
}

// TerminalSurface renders a glyph-run batched GPU terminal pane with native IME and VT key encoding.
func TerminalSurface(p components.Palette, state *TerminalSurfaceState, backend TerminalBackend) myui.Element {
	if state == nil {
		state = NewTerminalSurfaceState()
	}
	if state.Arena == nil {
		state.Arena = components.NewFrameArena()
	}
	if backend != nil {
		state.onCommit = func(text string) {
			if ib, ok := backend.(InteractiveTerminalBackend); ok {
				ib.SelectionClear()
				ib.ScrollToBottom()
			}
			_ = backend.WriteInput([]byte(text))
		}
	}

	return myui.Box().
		Label("terminal-surface").
		Focusable().
		Style(
			style.Grow(1),
			style.Overflow(style.Clip),
			style.Cursor(style.CursorText),
			style.Background(p.Terminal.Background),
		).
		TextInputClient(state).
		OnKey(func(ev myui.KeyEvent) bool {
			return handleTerminalKey(state, backend, ev)
		}).
		OnScroll(func(ev myui.ScrollEvent) bool {
			return handleTerminalScroll(state, backend, ev)
		}).
		OnPointer(func(ev myui.PointerEvent) {
			handleTerminalPointer(state, backend, ev)
		}).
		Draw(func(painter *myui.Painter, r myui.Rect) {
			state.Arena.Reset()
			painter.Fill(r, p.Terminal.Background, 0)
			if backend == nil {
				return
			}
			if state.measuredSize != state.FontSize && state.FontSize > 0 {
				if layout := painter.ShapeText("M", style.Of(style.Font(state.FontFamily), style.FontSize(state.FontSize)), 200); layout != nil {
					if w := layout.Width; w >= 4 && w <= 32 {
						state.CellWidth = w
					}
					if h := layout.Height; h >= 10 && h <= 40 {
						state.CellHeight = h + 2
					}
				}
				state.measuredSize = state.FontSize
			}
			if state.CellWidth > 0 && state.CellHeight > 0 {
				cols := max(1, int((r.W-termPadX*2)/state.CellWidth))
				rows := max(1, int((r.H-termPadY*2)/state.CellHeight))
				if cols != state.LastCols || rows != state.LastRows {
					state.LastCols = cols
					state.LastRows = rows
					_ = backend.Resize(cols, rows)
				}
			}

			snap := backend.Snapshot()
			padX := r.X + termPadX
			padY := r.Y + termPadY
			for row := 0; row < snap.Rows; row++ {
				y := padY + float32(row)*state.CellHeight
				if y > r.Y+r.H {
					break
				}
				runs := BatchRowRuns(snap, row, p.Terminal)
				for _, run := range runs {
					x := padX + float32(run.Col)*state.CellWidth
					runW := float32(run.Span) * state.CellWidth
					if run.HasBG {
						painter.Fill(myui.Rect{X: x, Y: y, W: runW, H: state.CellHeight}, run.BG, 0)
					}
					if strings.TrimSpace(run.Text) != "" {
						attrs := []style.Attr{
							style.Font(state.FontFamily),
							style.FontSize(state.FontSize),
							style.TextColor(run.FG),
						}
						if run.Attrs&TermAttrBold != 0 {
							attrs = append(attrs, style.FontWeight(700)) //ward:allow font-weight
						}
						if run.Attrs&TermAttrItalic != 0 {
							attrs = append(attrs, style.Italic(true))
						}
						if run.Attrs&TermAttrUnderline != 0 || run.IsLink {
							attrs = append(attrs, style.Underline(true))
						}
						if run.Attrs&TermAttrStrikethrough != 0 {
							attrs = append(attrs, style.Strikethrough(true))
						}
						painter.RichText(x, y+1, runW+state.CellWidth, myui.Span{
							Text:  run.Text,
							Style: style.Of(attrs...),
						})
					}
				}
			}

			if snap.CursorRow >= 0 && snap.CursorRow < snap.Rows && snap.CursorCol >= 0 && snap.CursorCol < snap.Cols {
				cx := padX + float32(snap.CursorCol)*state.CellWidth
				cy := padY + float32(snap.CursorRow)*state.CellHeight
				state.cursorOrigin = myui.Point{X: cx, Y: cy}
				if snap.CursorShow {
					switch snap.CursorStyle {
					case CursorBar:
						painter.Fill(myui.Rect{X: cx, Y: cy, W: 2, H: state.CellHeight}, p.Terminal.Cursor, 0)
					case CursorUnderline:
						painter.Fill(myui.Rect{X: cx, Y: cy + state.CellHeight - 2, W: state.CellWidth, H: 2}, p.Terminal.Cursor, 0)
					default:
						painter.Fill(myui.Rect{X: cx, Y: cy, W: state.CellWidth, H: state.CellHeight}, p.Terminal.Cursor.Alpha(0.75), 1)
					}
				}
				if state.preedit != "" {
					pw := float32(max(1, components.StringDisplayWidth(state.preedit))) * state.CellWidth
					painter.Fill(myui.Rect{X: cx, Y: cy, W: pw + 4, H: state.CellHeight}, p.Elevated, 2)
					painter.Line(cx, cy+state.CellHeight-1, cx+pw+4, cy+state.CellHeight-1, 1.5, p.Accent)
					l := painter.ShapeText(state.preedit, style.Of(style.Font(state.FontFamily), style.FontSize(state.FontSize)), pw+state.CellWidth)
					painter.Text(l, cx+2, cy+1, p.Ink)
				}
			}

			if snap.ScrollOffset > 0 {
				badge := formatScrollbackBadge(snap.ScrollOffset)
				bw := float32(len(badge)*7 + 14)
				bx := r.X + r.W - bw - 10
				by := r.Y + 8
				painter.Fill(myui.Rect{X: bx, Y: by, W: bw, H: 20}, p.Elevated.Alpha(0.92), 6)
				l := painter.ShapeText(badge, style.Of(style.Font(components.DefaultTypography.Mono), style.FontSize(11)), bw)
				painter.Text(l, bx+7, by+3, p.Accent)
			}
		})
}
