package termvt

import "strings"

// Frame is the viewport projection produced by Builder.Build.
type Frame struct {
	Rows      []*Row
	Cursor    Cursor
	Selection *SelectionRange
}

// Builder projects TermEngine state into immutable *Row slices, reusing
// unchanged *Row pointers across consecutive frames via damage tracking.
type Builder struct {
	prev      []*Row
	forceFull bool
	links     map[string]string
	textBuf   strings.Builder
}

// NewBuilder constructs a screen snapshot Builder.
func NewBuilder() *Builder {
	return &Builder{
		forceFull: true,
		links:     make(map[string]string),
	}
}

// Invalidate forces all rows to rebuild on the next frame (e.g. after theme change).
func (b *Builder) Invalidate() {
	b.forceFull = true
}

var cubeSteps = [6]uint8{0, 95, 135, 175, 215, 255}

// ResolveColorIndex resolves an xterm 256-color index (0..255) or dynamic
// foreground/background/cursor index (256/257/258) against overrides and theme.
func ResolveColorIndex(idx int, overrides []*Rgb, theme Theme) Rgb {
	if idx >= 0 && idx < len(overrides) && overrides[idx] != nil {
		return *overrides[idx]
	}
	switch {
	case idx >= 0 && idx <= 15:
		return theme.Ansi[idx]
	case idx >= 16 && idx <= 231:
		n := idx - 16
		return Rgb{
			R: cubeSteps[n/36],
			G: cubeSteps[(n/6)%6],
			B: cubeSteps[n%6],
		}
	case idx >= 232 && idx <= 255:
		v := uint8(8 + (idx-232)*10)
		return Rgb{R: v, G: v, B: v}
	case idx == 256:
		return theme.Foreground
	case idx == 257:
		return theme.Background
	case idx == 258:
		return theme.Cursor
	default:
		return theme.Foreground
	}
}

func resolveFg(c CellColor, overrides []*Rgb, theme Theme) Rgb {
	switch c.Kind {
	case ColorRGB:
		return c.RGB
	case ColorIndexed:
		return ResolveColorIndex(int(c.Index), overrides, theme)
	default:
		return ResolveColorIndex(256, overrides, theme)
	}
}

func resolveBg(c CellColor, overrides []*Rgb, theme Theme) (Rgb, bool) {
	switch c.Kind {
	case ColorDefault:
		if len(overrides) > 257 && overrides[257] != nil {
			return *overrides[257], true
		}
		return Rgb{}, false
	case ColorRGB:
		return c.RGB, true
	case ColorIndexed:
		return ResolveColorIndex(int(c.Index), overrides, theme), true
	default:
		return Rgb{}, false
	}
}

func paintsNothing(style CellStyle) bool {
	return !style.HasBg && !style.Underline && !style.Strikethrough
}

// Build constructs a Frame from engine and theme, resetting engine damage flags.
func (b *Builder) Build(engine *TermEngine, theme Theme) Frame {
	rowCount := engine.active.rows
	cols := engine.active.cols
	displayOffset := engine.active.displayOffset
	overrides := engine.colorOverrides[:]
	defaultFg := ResolveColorIndex(256, overrides, theme)
	defaultBg := ResolveColorIndex(257, overrides, theme)

	full := b.forceFull || engine.damage.Full || len(b.prev) != rowCount
	out := make([]*Row, rowCount)

	for y := range rowCount {
		var old *Row
		if y < len(b.prev) {
			old = b.prev[y]
		}
		if !full && y < len(engine.damage.Rows) && !engine.damage.Rows[y] && old != nil {
			out[y] = old
			continue
		}

		gridLine := y - displayOffset
		gridRow := engine.active.lineAt(gridLine)
		wrapped := cols > 0 && gridRow.Cells[cols-1].Flags.Has(FlagWrapLine)
		var runs []Run

		for x := range cols {
			cell := gridRow.Cells[x]
			if cell.Flags.Has(FlagWideCharSpacer) {
				continue
			}
			col := uint16(x)
			width := uint16(1)
			if cell.Flags.Has(FlagWideChar) {
				width = 2
			}

			blank := (cell.Rune == 0 || cell.Rune == ' ' || cell.Rune == '\t') && len(cell.Combining) == 0

			fg := resolveFg(cell.Fg, overrides, theme)
			bg, hasBg := resolveBg(cell.Bg, overrides, theme)
			if cell.Flags.Has(FlagInverse) {
				oldFg := fg
				if hasBg {
					fg = bg
				} else {
					fg = defaultBg
				}
				bg = oldFg
				hasBg = true
			}
			if cell.Flags.Has(FlagHidden) {
				if hasBg {
					fg = bg
				} else {
					fg = defaultBg
				}
			}

			style := CellStyle{
				Fg:            fg,
				Bg:            bg,
				HasBg:         hasBg,
				Bold:          cell.Flags.Has(FlagBold),
				Italic:        cell.Flags.Has(FlagItalic),
				Dim:           cell.Flags.Has(FlagDim),
				Underline:     cell.Flags.Has(FlagUnderline),
				Strikethrough: cell.Flags.Has(FlagStrikethrough),
			}
			if blank {
				// Blank cells carry no glyph; normalizing fg allows run merging.
				style.Fg = defaultFg
			}

			link := ""
			if cell.Hyperlink != "" {
				link = b.internLink(cell.Hyperlink)
			}

			var text string
			if blank {
				text = " "
			} else {
				b.textBuf.Reset()
				b.textBuf.WriteRune(cell.Rune)
				for _, ch := range cell.Combining {
					b.textBuf.WriteRune(ch)
				}
				text = b.textBuf.String()
			}

			if n := len(runs); n > 0 {
				last := &runs[n-1]
				if last.StartCol+last.Cols == col && last.Style == style && last.Hyperlink == link {
					last.Text += text
					last.Cols += width
					continue
				}
			}
			runs = append(runs, Run{
				StartCol:  col,
				Cols:      width,
				Text:      text,
				Style:     style,
				Hyperlink: link,
			})
		}

		// Trim trailing blank cells that paint nothing.
		for len(runs) > 0 {
			last := &runs[len(runs)-1]
			if !paintsNothing(last.Style) || last.Hyperlink != "" {
				break
			}
			trimmed := strings.TrimRight(last.Text, " ")
			dropped := uint16(len(last.Text) - len(trimmed))
			last.Text = trimmed
			last.Cols -= dropped
			if last.Cols > 0 {
				break
			}
			runs = runs[:len(runs)-1]
		}

		built := &Row{Runs: runs, Wrapped: wrapped}
		if old != nil && old.Equal(built) {
			out[y] = old
		} else {
			out[y] = built
		}
	}

	cursorRowVP := engine.cursorLine + displayOffset
	cursorInView := cursorRowVP >= 0 && cursorRowVP < rowCount
	cursor := Cursor{
		Visible:  engine.mode.Has(ModeShowCursor) && cursorInView,
		Shape:    engine.cursorShape,
		Blinking: engine.cursorBlinking,
	}
	if cursorInView {
		cursor.Row = uint16(cursorRowVP)
		cursor.Col = uint16(clampInt(engine.cursorCol, 0, cols-1))
	}

	selection := viewportSelection(engine)

	engine.ResetDamage()
	b.forceFull = false
	b.prev = append(b.prev[:0], out...)
	if len(b.links) > 4096 {
		clear(b.links)
	}

	return Frame{
		Rows:      out,
		Cursor:    cursor,
		Selection: selection,
	}
}

func (b *Builder) internLink(uri string) string {
	if existing, ok := b.links[uri]; ok {
		return existing
	}
	b.links[uri] = uri
	return uri
}
