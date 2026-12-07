package termvt

import "strings"

const semanticEscapeChars = ",│`|:\"' ()[]{}<>\t"

type gridSelection struct {
	mode   SelectionMode
	anchor GridPoint
	end    GridPoint
}

// SelectionState manages cell, word (semantic), and line selections on TermEngine.
type SelectionState struct {
	anchor    *GridPoint
	mode      *SelectionMode
	anchorAlt bool
}

func clampViewportToGrid(engine *TermEngine, at Point) GridPoint {
	cols := max(engine.active.cols-1, 0)
	rows := max(engine.active.rows-1, 0)
	vpRow := min(int(at.Row), rows)
	vpCol := min(int(at.Col), cols)
	return GridPoint{
		Line: vpRow - engine.active.displayOffset,
		Col:  vpCol,
	}
}

// Start begins a selection at viewport cell at with the given SelectionMode.
func (s *SelectionState) Start(engine *TermEngine, at Point, mode SelectionMode) {
	pt := clampViewportToGrid(engine, at)
	s.anchor = &pt
	m := mode
	s.mode = &m
	s.anchorAlt = engine.IsAltScreen()

	switch mode {
	case SelectionCell:
		// Cell selection starts visually only once extended.
		engine.selection = nil
	case SelectionWord, SelectionLine:
		engine.selection = &gridSelection{
			mode:   mode,
			anchor: pt,
			end:    pt,
		}
	}
	engine.damage.MarkFull()
}

// Extend drags the active selection to viewport cell at.
func (s *SelectionState) Extend(engine *TermEngine, at Point) {
	if engine.IsAltScreen() != s.anchorAlt {
		s.Clear(engine)
		return
	}
	if s.mode == nil || s.anchor == nil {
		return
	}
	target := clampViewportToGrid(engine, at)
	engine.selection = &gridSelection{
		mode:   *s.mode,
		anchor: *s.anchor,
		end:    target,
	}
	engine.damage.MarkFull()
}

// Clear removes any active selection.
func (s *SelectionState) Clear(engine *TermEngine) {
	s.anchor = nil
	s.mode = nil
	engine.selection = nil
	engine.damage.MarkFull()
}

// Text extracts the selected UTF-8 text from engine, if any.
func (s *SelectionState) Text(engine *TermEngine) (string, bool) {
	start, end, ok := resolveSelectionRange(engine)
	if !ok {
		return "", false
	}
	text := engine.active.boundsToString(start, end)
	if text == "" {
		return "", false
	}
	return text, true
}

func resolveSelectionRange(engine *TermEngine) (GridPoint, GridPoint, bool) {
	sel := engine.selection
	if sel == nil {
		return GridPoint{}, GridPoint{}, false
	}
	top := engine.active.topmostLine()
	bot := engine.active.bottommostLine()
	lastCol := engine.active.cols - 1

	start := sel.anchor
	end := sel.end
	if end.Less(start) {
		start, end = end, start
	}
	if start.Line < top {
		start = GridPoint{Line: top, Col: 0}
	}
	if end.Line > bot {
		end = GridPoint{Line: bot, Col: lastCol}
	}
	if end.Less(start) {
		return GridPoint{}, GridPoint{}, false
	}

	switch sel.mode {
	case SelectionCell:
		return start, end, true
	case SelectionWord:
		start = expandWordLeft(engine.active, start)
		end = expandWordRight(engine.active, end)
		return start, end, true
	case SelectionLine:
		// Expand across soft-wrapped logical line boundaries.
		for start.Line > top && engine.active.lineAt(start.Line-1).wrapped() {
			start.Line--
		}
		start.Col = 0
		for end.Line < bot && engine.active.lineAt(end.Line).wrapped() {
			end.Line++
		}
		end.Col = lastCol
		return start, end, true
	default:
		return start, end, true
	}
}

func isSemanticBoundary(c Cell) bool {
	if c.Flags.Has(FlagWideCharSpacer) {
		return false
	}
	r := c.Rune
	if r == 0 || r == ' ' {
		return true
	}
	return strings.ContainsRune(semanticEscapeChars, r)
}

func expandWordLeft(g *Grid, pt GridPoint) GridPoint {
	row := g.lineAt(pt.Line)
	col := clampInt(pt.Col, 0, g.cols-1)
	if isSemanticBoundary(row.Cells[col]) {
		return GridPoint{Line: pt.Line, Col: col}
	}
	for col > 0 {
		if isSemanticBoundary(row.Cells[col-1]) {
			break
		}
		col--
	}
	return GridPoint{Line: pt.Line, Col: col}
}

func expandWordRight(g *Grid, pt GridPoint) GridPoint {
	row := g.lineAt(pt.Line)
	col := clampInt(pt.Col, 0, g.cols-1)
	if isSemanticBoundary(row.Cells[col]) {
		return GridPoint{Line: pt.Line, Col: col}
	}
	for col+1 < g.cols {
		if isSemanticBoundary(row.Cells[col+1]) {
			break
		}
		col++
	}
	return GridPoint{Line: pt.Line, Col: col}
}

func viewportSelection(engine *TermEngine) *SelectionRange {
	start, end, ok := resolveSelectionRange(engine)
	if !ok {
		return nil
	}
	displayOffset := engine.active.displayOffset
	screenLines := engine.active.rows
	lastCol := uint16(max(engine.active.cols-1, 0))
	topLine := -displayOffset
	bottomLine := screenLines - 1 - displayOffset

	if end.Line < topLine || start.Line > bottomLine {
		return nil
	}

	var vpStart Point
	if start.Line < topLine {
		vpStart = Point{Row: 0, Col: 0}
	} else {
		vpStart = Point{
			Row: uint16(start.Line + displayOffset),
			Col: min(uint16(max(start.Col, 0)), lastCol),
		}
	}
	var vpEnd Point
	if end.Line > bottomLine {
		vpEnd = Point{Row: uint16(screenLines - 1), Col: lastCol}
	} else {
		vpEnd = Point{
			Row: uint16(end.Line + displayOffset),
			Col: min(uint16(max(end.Col, 0)), lastCol),
		}
	}
	return &SelectionRange{Start: vpStart, End: vpEnd}
}
