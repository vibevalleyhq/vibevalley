package termvt

import "strings"

// ColorKind classifies an unresolved terminal cell color.
type ColorKind uint8

const (
	ColorDefault ColorKind = iota
	ColorIndexed
	ColorRGB
)

// CellColor represents an unresolved foreground or background color stored in a grid cell.
type CellColor struct {
	Kind  ColorKind
	Index uint8
	RGB   Rgb
}

// CellFlags is a bitset of per-cell SGR and grid layout flags.
type CellFlags uint16

const (
	FlagNone CellFlags = 0

	FlagBold CellFlags = 1 << iota
	FlagItalic
	FlagDim
	FlagUnderline
	FlagStrikethrough
	FlagInverse
	FlagHidden
	FlagWideChar
	FlagWideCharSpacer
	FlagWrapLine
)

// Has reports whether all flags in mask are set.
func (f CellFlags) Has(mask CellFlags) bool {
	return f&mask == mask
}

// Cell represents a single terminal grid cell.
type Cell struct {
	Rune      rune
	Combining []rune
	Fg        CellColor
	Bg        CellColor
	Flags     CellFlags
	Hyperlink string
}

func blankCell() Cell {
	return Cell{Rune: ' '}
}

func blankCellWithBg(bg CellColor) Cell {
	return Cell{Rune: ' ', Bg: bg}
}

// IsEmpty reports whether the cell carries no visible glyph, combining mark,
// background override, or decoration.
func (c Cell) IsEmpty() bool {
	return (c.Rune == 0 || c.Rune == ' ') &&
		len(c.Combining) == 0 &&
		c.Bg.Kind == ColorDefault &&
		c.Flags&(FlagInverse|FlagUnderline|FlagStrikethrough|FlagWideChar|FlagWideCharSpacer) == 0 &&
		c.Hyperlink == ""
}

// GridPoint addresses a cell in grid coordinates where Line 0 is the top of
// the active screen and negative lines address scrollback history.
type GridPoint struct {
	Line int
	Col  int
}

// Less reports whether p precedes other in reading order.
func (p GridPoint) Less(other GridPoint) bool {
	if p.Line != other.Line {
		return p.Line < other.Line
	}
	return p.Col < other.Col
}

// GridLine is one row of terminal cells.
type GridLine struct {
	Cells []Cell
}

func newGridLine(cols int, template Cell) GridLine {
	cells := make([]Cell, cols)
	for i := range cells {
		cells[i] = template
	}
	return GridLine{Cells: cells}
}

func (l *GridLine) reset(template Cell) {
	for i := range l.Cells {
		l.Cells[i] = template
	}
}

func (l *GridLine) isEmpty() bool {
	for i := range l.Cells {
		if !l.Cells[i].IsEmpty() {
			return false
		}
	}
	return true
}

func (l *GridLine) wrapped() bool {
	n := len(l.Cells)
	return n > 0 && l.Cells[n-1].Flags.Has(FlagWrapLine)
}

func (l *GridLine) lastNonEmptyCol() int {
	for i := len(l.Cells) - 1; i >= 0; i-- {
		if !l.Cells[i].IsEmpty() {
			return i
		}
	}
	return -1
}

// Grid stores the visible terminal screen and a bounded scrollback ring buffer.
//
// Logical lines are indexed from -historyLen (oldest scrollback) through
// 0..rows-1 (active screen). Storage is a ring slice of capacity
// maxScrollback + rows where index (head + (historyLen + line)) % cap maps
// logical line to its physical slot.
type Grid struct {
	cols          int
	rows          int
	maxScrollback int
	historyLen    int
	displayOffset int
	lines         []GridLine
	head          int
}

func newGrid(cols, rows, maxScrollback int) *Grid {
	cols = max(cols, 2)
	rows = max(rows, 1)
	maxScrollback = max(maxScrollback, 0)
	capacity := rows + maxScrollback
	lines := make([]GridLine, capacity)
	for i := range rows {
		lines[i] = newGridLine(cols, blankCell())
	}
	return &Grid{
		cols:          cols,
		rows:          rows,
		maxScrollback: maxScrollback,
		lines:         lines,
	}
}

func (g *Grid) totalLines() int {
	return g.historyLen + g.rows
}

func (g *Grid) topmostLine() int {
	return -g.historyLen
}

func (g *Grid) bottommostLine() int {
	return g.rows - 1
}

func (g *Grid) slot(line int) int {
	idx := g.historyLen + line
	capN := len(g.lines)
	return (g.head + idx) % capN
}

func (g *Grid) lineAt(line int) *GridLine {
	if line < -g.historyLen {
		line = -g.historyLen
	}
	if line >= g.rows {
		line = g.rows - 1
	}
	return &g.lines[g.slot(line)]
}

// pushLine scrolls the entire grid up by 1, saving line 0 into scrollback when
// maxScrollback > 0, and initializes the new bottom line with template.
func (g *Grid) pushLine(template Cell) {
	capN := len(g.lines)
	if g.maxScrollback == 0 {
		// Rotate visible rows in place.
		first := g.lines[g.head]
		first.reset(template)
		g.head = (g.head + 1) % capN
		g.lines[g.slot(g.rows-1)] = first
		return
	}
	if g.historyLen < g.maxScrollback {
		g.historyLen++
		newSlot := g.slot(g.rows - 1)
		if len(g.lines[newSlot].Cells) == g.cols {
			g.lines[newSlot].reset(template)
		} else {
			g.lines[newSlot] = newGridLine(g.cols, template)
		}
	} else {
		// Ring is full: reuse oldest scrollback slot as the new bottom line.
		oldest := g.lines[g.head]
		if len(oldest.Cells) == g.cols {
			oldest.reset(template)
		} else {
			oldest = newGridLine(g.cols, template)
		}
		g.head = (g.head + 1) % capN
		g.lines[g.slot(g.rows-1)] = oldest
	}
	if g.displayOffset > 0 {
		g.displayOffset = min(g.displayOffset+1, g.historyLen)
	}
}

// scrollUp scrolls lines in [top, bottom) up by count rows.
// When top == 0 && bottom == g.rows && saveScrollback, scrolled-off lines enter scrollback.
func (g *Grid) scrollUp(top, bottom, count int, template Cell, saveScrollback bool) {
	if top < 0 {
		top = 0
	}
	if bottom > g.rows {
		bottom = g.rows
	}
	if count <= 0 || top >= bottom {
		return
	}
	regionLen := bottom - top
	if count > regionLen {
		count = regionLen
	}
	if top == 0 && bottom == g.rows && saveScrollback {
		for range count {
			g.pushLine(template)
		}
		return
	}
	for y := top; y < bottom-count; y++ {
		dst := g.lineAt(y)
		src := g.lineAt(y + count)
		copy(dst.Cells, src.Cells)
	}
	for y := bottom - count; y < bottom; y++ {
		g.lineAt(y).reset(template)
	}
}

// scrollDown scrolls lines in [top, bottom) down by count rows.
func (g *Grid) scrollDown(top, bottom, count int, template Cell) {
	if top < 0 {
		top = 0
	}
	if bottom > g.rows {
		bottom = g.rows
	}
	if count <= 0 || top >= bottom {
		return
	}
	regionLen := bottom - top
	if count > regionLen {
		count = regionLen
	}
	for y := bottom - 1; y >= top+count; y-- {
		dst := g.lineAt(y)
		src := g.lineAt(y - count)
		copy(dst.Cells, src.Cells)
	}
	for y := top; y < top+count; y++ {
		g.lineAt(y).reset(template)
	}
}

func (g *Grid) scrollDisplay(delta int) {
	next := g.displayOffset + delta
	if next < 0 {
		next = 0
	}
	if next > g.historyLen {
		next = g.historyLen
	}
	g.displayOffset = next
}

func (g *Grid) scrollToBottom() bool {
	if g.displayOffset == 0 {
		return false
	}
	g.displayOffset = 0
	return true
}

// resize resizes the grid to (newCols, newRows), reflowing wrapped lines when
// reflow is true (primary screen) and returning the updated cursor position.
func (g *Grid) resize(newCols, newRows int, cursor GridPoint, reflow bool) GridPoint {
	newCols = max(newCols, 2)
	newRows = max(newRows, 1)

	if newCols == g.cols && newRows == g.rows {
		return cursor
	}

	// Vertical-only resize.
	if newCols == g.cols {
		return g.resizeRows(newRows, cursor, reflow)
	}

	// Width change (possibly combined with height change).
	if !reflow {
		return g.resizeNoReflow(newCols, newRows, cursor)
	}

	return g.resizeWithReflow(newCols, newRows, cursor)
}

func (g *Grid) resizeRows(newRows int, cursor GridPoint, allowHistory bool) GridPoint {
	if newRows == g.rows {
		return cursor
	}
	// Snapshot all lines in chronological order.
	total := g.totalLines()
	all := make([]GridLine, total)
	for i := range total {
		all[i] = g.lines[(g.head+i)%len(g.lines)]
	}
	cursorAbs := g.historyLen + cursor.Line

	if newRows > g.rows {
		grow := newRows - g.rows
		if allowHistory && g.historyLen > 0 {
			pull := min(grow, g.historyLen)
			g.historyLen -= pull
			cursor.Line += pull
			grow -= pull
		}
		for range grow {
			all = append(all, newGridLine(g.cols, blankCell()))
		}
	} else {
		shrink := g.rows - newRows
		// First trim empty trailing rows below the cursor.
		trimmedBottom := 0
		for trimmedBottom < shrink && len(all)-1 > cursorAbs && all[len(all)-1].isEmpty() {
			all = all[:len(all)-1]
			trimmedBottom++
		}
		remaining := shrink - trimmedBottom
		if remaining > 0 {
			if allowHistory && g.maxScrollback > 0 {
				g.historyLen += remaining
				if g.historyLen > g.maxScrollback {
					drop := g.historyLen - g.maxScrollback
					all = all[drop:]
					g.historyLen = g.maxScrollback
				}
				cursor.Line = max(cursor.Line-remaining, 0)
			} else {
				// Alt screen: drop bottom rows.
				if remaining < len(all) {
					all = all[:len(all)-remaining]
				}
			}
		}
	}

	g.rows = newRows
	if cursor.Line >= newRows {
		cursor.Line = newRows - 1
	}
	if cursor.Line < 0 {
		cursor.Line = 0
	}
	g.rebuildFromLines(all)
	return cursor
}

func (g *Grid) resizeNoReflow(newCols, newRows int, cursor GridPoint) GridPoint {
	resized := make([]GridLine, newRows)
	for y := range newRows {
		nl := newGridLine(newCols, blankCell())
		if y < g.rows {
			old := g.lineAt(y)
			copyN := min(len(old.Cells), newCols)
			copy(nl.Cells[:copyN], old.Cells[:copyN])
			nl.Cells[newCols-1].Flags &^= FlagWrapLine
			if copyN > 0 && nl.Cells[copyN-1].Flags.Has(FlagWideChar) && copyN == newCols {
				nl.Cells[copyN-1] = blankCell()
			}
		}
		resized[y] = nl
	}
	g.cols = newCols
	g.rows = newRows
	g.historyLen = 0
	g.displayOffset = 0
	g.rebuildFromLines(resized)
	if cursor.Line >= newRows {
		cursor.Line = newRows - 1
	}
	if cursor.Col >= newCols {
		cursor.Col = newCols - 1
	}
	return cursor
}

func (g *Grid) resizeWithReflow(newCols, newRows int, cursor GridPoint) GridPoint {
	total := g.totalLines()
	oldLines := make([]GridLine, total)
	for i := range total {
		oldLines[i] = g.lines[(g.head+i)%len(g.lines)]
	}
	cursorAbs := g.historyLen + cursor.Line

	// Trim trailing empty rows below cursor so reflow doesn't push real lines off screen needlessly.
	lastUsed := cursorAbs
	for i := total - 1; i > lastUsed; i-- {
		if !oldLines[i].isEmpty() {
			lastUsed = i
			break
		}
	}
	trimmedLines := oldLines[:lastUsed+1]

	var out []GridLine
	newCursorAbs := 0
	newCursorCol := cursor.Col
	cursorMapped := false

	i := 0
	for i < len(trimmedLines) {
		// Gather one logical paragraph of soft-wrapped lines.
		startIdx := i
		for i+1 < len(trimmedLines) && trimmedLines[i].wrapped() {
			i++
		}
		endIdx := i
		i++

		// Flatten cells of this logical paragraph.
		var para []Cell
		cursorOffset := -1
		for idx := startIdx; idx <= endIdx; idx++ {
			row := trimmedLines[idx]
			isLast := idx == endIdx
			rowLen := len(row.Cells)
			if isLast {
				lastNonEmpty := row.lastNonEmptyCol()
				if idx == cursorAbs {
					lastNonEmpty = max(lastNonEmpty, cursor.Col)
				}
				if lastNonEmpty < 0 {
					rowLen = 0
				} else {
					rowLen = min(lastNonEmpty+1, len(row.Cells))
				}
			}
			if idx == cursorAbs {
				cursorOffset = len(para) + min(cursor.Col, max(rowLen, 0))
			}
			for col := range rowLen {
				c := row.Cells[col]
				c.Flags &^= FlagWrapLine
				para = append(para, c)
			}
		}

		// Re-wrap paragraph into rows of width newCols.
		if len(para) == 0 {
			if cursorOffset >= 0 {
				newCursorAbs = len(out)
				newCursorCol = 0
				cursorMapped = true
			}
			out = append(out, newGridLine(newCols, blankCell()))
			continue
		}

		cur := newGridLine(newCols, blankCell())
		col := 0
		for off := 0; off < len(para); off++ {
			c := para[off]
			if c.Flags.Has(FlagWideCharSpacer) {
				continue
			}
			w := 1
			if c.Flags.Has(FlagWideChar) {
				w = 2
			}
			if col+w > newCols {
				cur.Cells[newCols-1].Flags |= FlagWrapLine
				out = append(out, cur)
				cur = newGridLine(newCols, blankCell())
				col = 0
			}
			if cursorOffset == off {
				newCursorAbs = len(out)
				newCursorCol = col
				cursorMapped = true
			}
			cur.Cells[col] = c
			if w == 2 && col+1 < newCols {
				spacer := blankCellWithBg(c.Bg)
				spacer.Flags = FlagWideCharSpacer
				spacer.Hyperlink = c.Hyperlink
				cur.Cells[col+1] = spacer
			}
			col += w
		}
		if cursorOffset >= len(para) && !cursorMapped {
			if col >= newCols {
				newCursorAbs = len(out)
				newCursorCol = newCols - 1
			} else {
				newCursorAbs = len(out)
				newCursorCol = col
			}
			cursorMapped = true
		}
		out = append(out, cur)
	}

	// Ensure at least newRows lines exist.
	for len(out) < newRows {
		out = append(out, newGridLine(newCols, blankCell()))
	}

	// Cap scrollback history.
	maxTotal := newRows + g.maxScrollback
	if len(out) > maxTotal {
		drop := len(out) - maxTotal
		out = out[drop:]
		newCursorAbs = max(newCursorAbs-drop, 0)
	}

	g.cols = newCols
	g.rows = newRows
	g.historyLen = max(len(out)-newRows, 0)
	g.displayOffset = min(g.displayOffset, g.historyLen)
	g.rebuildFromLines(out)

	newLine := newCursorAbs - g.historyLen
	if newLine < 0 {
		newLine = 0
	}
	if newLine >= newRows {
		newLine = newRows - 1
	}
	if newCursorCol >= newCols {
		newCursorCol = newCols - 1
	}
	return GridPoint{Line: newLine, Col: newCursorCol}
}

func (g *Grid) rebuildFromLines(all []GridLine) {
	capacity := g.rows + g.maxScrollback
	if capacity < len(all) {
		all = all[len(all)-capacity:]
	}
	g.lines = make([]GridLine, capacity)
	copy(g.lines, all)
	g.head = 0
	g.historyLen = max(len(all)-g.rows, 0)
	if g.displayOffset > g.historyLen {
		g.displayOffset = g.historyLen
	}
}

// boundsToString extracts plain UTF-8 text between start and end (inclusive),
// joining soft-wrapped lines without newlines and trimming trailing spaces per
// unwrapped line, matching alacritty_terminal::Term::bounds_to_string.
func (g *Grid) boundsToString(start, end GridPoint) string {
	if end.Less(start) || g.totalLines() == 0 {
		return ""
	}
	top := g.topmostLine()
	bot := g.bottommostLine()
	if start.Line < top {
		start = GridPoint{Line: top, Col: 0}
	}
	if end.Line > bot {
		end = GridPoint{Line: bot, Col: g.cols - 1}
	}
	if end.Less(start) {
		return ""
	}

	var out strings.Builder
	for lineIdx := start.Line; lineIdx <= end.Line; lineIdx++ {
		row := g.lineAt(lineIdx)
		colStart := 0
		if lineIdx == start.Line {
			colStart = max(start.Col, 0)
		}
		colEnd := g.cols - 1
		if lineIdx == end.Line {
			colEnd = min(end.Col, g.cols-1)
		}
		// Include wide char if start landed on its spacer.
		if colStart > 0 && colStart < g.cols && row.Cells[colStart].Flags.Has(FlagWideCharSpacer) {
			colStart--
		}
		// Include wide char spacer if end landed on a wide char.
		if colEnd+1 < g.cols && row.Cells[colEnd].Flags.Has(FlagWideChar) {
			colEnd++
		}

		wrapped := row.wrapped()
		// Trim trailing blanks on non-wrapped lines unless selecting strictly within the line up to a non-EOL col.
		effectiveEnd := colEnd
		if !wrapped && colEnd == g.cols-1 {
			for effectiveEnd >= colStart && row.Cells[effectiveEnd].IsEmpty() {
				effectiveEnd--
			}
		}

		for col := colStart; col <= effectiveEnd; col++ {
			c := row.Cells[col]
			if c.Flags.Has(FlagWideCharSpacer) {
				continue
			}
			if c.Rune == 0 {
				out.WriteByte(' ')
			} else {
				out.WriteRune(c.Rune)
			}
			for _, zw := range c.Combining {
				out.WriteRune(zw)
			}
		}

		if lineIdx < end.Line && !wrapped {
			out.WriteByte('\n')
		}
	}
	return out.String()
}
