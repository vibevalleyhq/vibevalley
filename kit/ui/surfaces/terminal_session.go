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

// TermSessionAdapter adapts a live *term.Session to TerminalBackend for GPU rendering in TerminalSurface.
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

	style := CursorBlock
	switch vt.Cursor.Shape {
	case termvt.CursorBar:
		style = CursorBar
	case termvt.CursorUnderline:
		style = CursorUnderline
	}
	return TerminalSnapshot{
		Cols:        cols,
		Rows:        rows,
		Cells:       cells,
		CursorRow:   int(vt.Cursor.Row),
		CursorCol:   int(vt.Cursor.Col),
		CursorShow:  vt.Cursor.Visible,
		CursorStyle: style,
		Title:       vt.Title,
		CWD:         cwd,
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
