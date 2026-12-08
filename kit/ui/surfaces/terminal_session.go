package surfaces

import (
	"github.com/egoist/mygo/style"
	"github.com/rivo/uniseg"
	"vibevalley.dev/vibevalley/kit/term"
	"vibevalley.dev/vibevalley/kit/termvt"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// TermVTTheme converts VibeValley's TerminalPalette into a kit/termvt.Theme.
func TermVTTheme(tp components.TerminalPalette) termvt.Theme {
	toRGB := func(c style.Color) termvt.Rgb { return termvt.Rgb{R: c.R, G: c.G, B: c.B} }
	var ansi [16]termvt.Rgb
	for i := range ansi {
		ansi[i] = toRGB(tp.ANSI[i])
	}
	return termvt.Theme{
		Foreground: toRGB(tp.Foreground),
		Background: toRGB(tp.Background),
		Cursor:     toRGB(tp.Cursor),
		Selection:  toRGB(tp.Selection),
		Ansi:       ansi,
	}
}

// InteractiveTerminalBackend extends TerminalBackend with full VT key/mouse/paste encoding,
// scrollback viewport navigation, cell/word/line text selection, and URL/file link hit-testing.
type InteractiveTerminalBackend interface {
	TerminalBackend
	SendKey(key termvt.KeyInput)
	Paste(text string)
	SendMouse(mouse termvt.MouseInput)
	ScrollLines(delta int)
	ScrollToBottom()
	SelectionStart(at termvt.Point, mode termvt.SelectionMode)
	SelectionExtend(at termvt.Point)
	SelectionClear()
	SelectionText() (string, bool)
	LinkAt(at termvt.Point, projectRoot string) *termvt.LinkMatch
}

// TermSessionAdapter adapts a live *term.Session to InteractiveTerminalBackend for GPU rendering in TerminalSurface.
type TermSessionAdapter struct {
	Session *term.Session
}

// NewTermSessionAdapter wraps a *term.Session as a TerminalBackend.
func NewTermSessionAdapter(session *term.Session) *TermSessionAdapter {
	return &TermSessionAdapter{Session: session}
}

// Snapshot reads the lock-free *termvt.Snapshot from Session and converts it to TerminalSnapshot.
func (a *TermSessionAdapter) Snapshot() TerminalSnapshot {
	if a == nil || a.Session == nil {
		return TerminalSnapshot{}
	}
	cwd, _ := a.Session.Cwd()
	return SnapshotFromTermVT(a.Session.Snapshot(), cwd)
}

// WriteInput forwards raw VT input bytes to the terminal PTY.
func (a *TermSessionAdapter) WriteInput(data []byte) error {
	if a == nil || a.Session == nil || len(data) == 0 {
		return nil
	}
	a.Session.Write(data)
	return nil
}

// Resize posts a non-blocking resize command to the terminal session.
func (a *TermSessionAdapter) Resize(cols, rows int) error {
	if a == nil || a.Session == nil || cols <= 0 || rows <= 0 {
		return nil
	}
	a.Session.Resize(termvt.TermSize{
		Cols: uint16(min(cols, 0xffff)),
		Rows: uint16(min(rows, 0xffff)),
	})
	return nil
}

func (a *TermSessionAdapter) SendKey(key termvt.KeyInput) {
	if a != nil && a.Session != nil {
		a.Session.SendKey(key)
	}
}

func (a *TermSessionAdapter) Paste(text string) {
	if a != nil && a.Session != nil && text != "" {
		a.Session.Paste(text)
	}
}

func (a *TermSessionAdapter) SendMouse(mouse termvt.MouseInput) {
	if a != nil && a.Session != nil {
		a.Session.SendMouse(mouse)
	}
}

func (a *TermSessionAdapter) ScrollLines(delta int) {
	if a != nil && a.Session != nil && delta != 0 {
		a.Session.ScrollLines(delta)
	}
}

func (a *TermSessionAdapter) ScrollToBottom() {
	if a != nil && a.Session != nil {
		a.Session.ScrollToBottom()
	}
}

func (a *TermSessionAdapter) SelectionStart(at termvt.Point, mode termvt.SelectionMode) {
	if a != nil && a.Session != nil {
		a.Session.SelectionStart(at, mode)
	}
}

func (a *TermSessionAdapter) SelectionExtend(at termvt.Point) {
	if a != nil && a.Session != nil {
		a.Session.SelectionExtend(at)
	}
}

func (a *TermSessionAdapter) SelectionClear() {
	if a != nil && a.Session != nil {
		a.Session.SelectionClear()
	}
}

func (a *TermSessionAdapter) SelectionText() (string, bool) {
	if a == nil || a.Session == nil {
		return "", false
	}
	return a.Session.SelectionText()
}

func (a *TermSessionAdapter) LinkAt(at termvt.Point, projectRoot string) *termvt.LinkMatch {
	if a == nil || a.Session == nil {
		return nil
	}
	cwd, _ := a.Session.Cwd()
	return termvt.LinkAt(a.Session.Snapshot(), at, termvt.NewLinkResolveContext(cwd, projectRoot))
}

// SnapshotFromTermVT converts an immutable *termvt.Snapshot into a TerminalSnapshot
// suitable for glyph-run batched rendering in TerminalSurface.
func SnapshotFromTermVT(vt *termvt.Snapshot, cwd string) TerminalSnapshot {
	if vt == nil || vt.Size.Cols == 0 || vt.Size.Rows == 0 {
		return TerminalSnapshot{CWD: cwd}
	}
	cols := int(vt.Size.Cols)
	rows := int(vt.Size.Rows)
	cells := make([]TerminalCell, cols*rows)

	for r := 0; r < rows && r < len(vt.Rows); r++ {
		vtRow := vt.Rows[r]
		if vtRow == nil {
			continue
		}
		base := r * cols
		for _, run := range vtRow.Runs {
			col := int(run.StartCol)
			if col >= cols {
				continue
			}
			attrs := packTermVTStyle(run.Style)
			fg := style.RGB(run.Style.Fg.R, run.Style.Fg.G, run.Style.Fg.B)
			bg := style.RGB(run.Style.Bg.R, run.Style.Bg.G, run.Style.Bg.B)
			gr := uniseg.NewGraphemes(run.Text)
			for gr.Next() && col < cols {
				g := gr.Str()
				w := gr.Width()
				if w <= 0 {
					w = 1
				}
				cells[base+col] = TerminalCell{
					Text:      g,
					FG:        fg,
					BG:        bg,
					HasFG:     true,
					HasBG:     run.Style.HasBg,
					Attrs:     attrs,
					Hyperlink: run.Hyperlink,
				}
				col++
				if w > 1 && col < cols {
					cells[base+col] = TerminalCell{
						FG:        fg,
						BG:        bg,
						HasFG:     true,
						HasBG:     run.Style.HasBg,
						Attrs:     attrs | TermAttrWideSpacer,
						Hyperlink: run.Hyperlink,
					}
					col++
				}
			}
		}
	}

	if vt.Selection != nil {
		sel := vt.Selection
		for r := range rows {
			base := r * cols
			for c := range cols {
				pt := termvt.Point{Row: uint16(r), Col: uint16(c)}
				if sel.Start.LessEq(pt) && pt.LessEq(sel.End) {
					cells[base+c].Selected = true
				}
			}
		}
	}

	style := CursorBlock
	switch vt.Cursor.Shape {
	case termvt.CursorBar:
		style = CursorBar
	case termvt.CursorUnderline:
		style = CursorUnderline
	}
	return TerminalSnapshot{
		Cols:           cols,
		Rows:           rows,
		Cells:          cells,
		CursorRow:      int(vt.Cursor.Row),
		CursorCol:      int(vt.Cursor.Col),
		CursorShow:     vt.Cursor.Visible,
		CursorStyle:    style,
		Title:          vt.Title,
		CWD:            cwd,
		ScrollOffset:   vt.ScrollOffset,
		ScrollbackLen:  vt.ScrollbackLen,
		MouseReporting: vt.MouseReporting,
	}
}

func packTermVTStyle(st termvt.CellStyle) TerminalCellAttrs {
	var a TerminalCellAttrs
	if st.Bold {
		a |= TermAttrBold
	}
	if st.Italic {
		a |= TermAttrItalic
	}
	if st.Underline {
		a |= TermAttrUnderline
	}
	if st.Dim {
		a |= TermAttrDim
	}
	if st.Strikethrough {
		a |= TermAttrStrikethrough
	}
	return a
}
