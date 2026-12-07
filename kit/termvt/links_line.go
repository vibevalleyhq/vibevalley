package termvt

import (
	"sort"
	"strings"

	"github.com/rivo/uniseg"
)

const maxWrapRows = 32

func graphemeCols(g string) uint16 {
	w := uniseg.StringWidth(g)
	if w < 1 {
		return 1
	}
	if w > 2 {
		return 2
	}
	return uint16(w)
}

func osc8LinkAt(rows []*Row, cols uint16, at Point) *LinkMatch {
	if int(at.Row) >= len(rows) {
		return nil
	}
	row := rows[at.Row]
	hitIdx := -1
	for i, run := range row.Runs {
		if at.Col >= run.StartCol && at.Col < run.StartCol+run.Cols && run.Hyperlink != "" {
			hitIdx = i
			break
		}
	}
	if hitIdx < 0 {
		return nil
	}
	uri := row.Runs[hitIdx].Hyperlink
	target, ok := resolveOsc8URI(uri)
	if !ok {
		return nil
	}

	rowStart, rowEnd := contiguousHyperlinkSpan(row, hitIdx, uri)
	spans := []LinkSpan{{Row: at.Row, StartCol: rowStart, EndCol: rowEnd}}

	wrapEdge := uint16(0)
	if cols > 0 {
		wrapEdge = cols - 1
	}

	minRow := max(int(at.Row)-maxWrapRows, 0)
	curRow := int(at.Row)
	curStart := rowStart
	for curStart == 0 && curRow > minRow && rows[curRow-1].Wrapped {
		prev := rows[curRow-1]
		if len(prev.Runs) == 0 {
			break
		}
		lastIdx := len(prev.Runs) - 1
		last := prev.Runs[lastIdx]
		if last.Hyperlink != uri || last.StartCol+last.Cols < wrapEdge {
			break
		}
		s, e := contiguousHyperlinkSpan(prev, lastIdx, uri)
		spans = append([]LinkSpan{{Row: uint16(curRow - 1), StartCol: s, EndCol: e}}, spans...)
		curRow--
		curStart = s
	}

	maxRow := min(int(at.Row)+maxWrapRows, len(rows)-1)
	curRow = int(at.Row)
	curEnd := rowEnd
	for curRow < maxRow && rows[curRow].Wrapped && curEnd >= wrapEdge {
		next := rows[curRow+1]
		if len(next.Runs) == 0 {
			break
		}
		first := next.Runs[0]
		if first.StartCol != 0 || first.Hyperlink != uri {
			break
		}
		s, e := contiguousHyperlinkSpan(next, 0, uri)
		spans = append(spans, LinkSpan{Row: uint16(curRow + 1), StartCol: s, EndCol: e})
		curRow++
		curEnd = e
	}

	return &LinkMatch{Target: target, Spans: spans}
}

func contiguousHyperlinkSpan(row *Row, seedIdx int, uri string) (uint16, uint16) {
	start := row.Runs[seedIdx].StartCol
	end := start + row.Runs[seedIdx].Cols

	for i := seedIdx; i > 0; i-- {
		prev := row.Runs[i-1]
		if prev.Hyperlink == uri && prev.StartCol+prev.Cols == start {
			start = prev.StartCol
		} else {
			break
		}
	}
	for j := seedIdx + 1; j < len(row.Runs); j++ {
		next := row.Runs[j]
		if next.Hyperlink == uri && next.StartCol == end {
			end = next.StartCol + next.Cols
		} else {
			break
		}
	}
	return start, end
}

func resolveOsc8URI(raw string) (LinkTarget, bool) {
	uri := strings.TrimSpace(raw)
	if startsWithIgnoreASCIICase(uri, "http://") || startsWithIgnoreASCIICase(uri, "https://") {
		if isValidHTTPURL(uri) {
			return LinkTarget{Kind: LinkTargetURL, URL: uri}, true
		}
		return LinkTarget{}, false
	}
	if startsWithIgnoreASCIICase(uri, "file://") {
		return resolveFileURL(uri, true)
	}
	return LinkTarget{}, false
}

type cellMap struct {
	byteStart int
	byteEnd   int
	row       uint16
	startCol  uint16
	endCol    uint16
}

type logicalLine struct {
	text  string
	cells []cellMap
}

func newLogicalLine(rows []*Row, cols uint16, targetRow uint16) logicalLine {
	target := int(targetRow)
	minRow := max(target-maxWrapRows, 0)
	maxRow := min(target+maxWrapRows, len(rows)-1)

	firstRow := target
	for firstRow > minRow && rows[firstRow-1].Wrapped {
		firstRow--
	}
	lastRow := target
	for lastRow < maxRow && rows[lastRow].Wrapped {
		lastRow++
	}

	var b strings.Builder
	var cells []cellMap
	for idx := firstRow; idx <= lastRow; idx++ {
		row := rows[idx]
		rowU16 := uint16(idx)
		curCol := uint16(0)
		for _, run := range row.Runs {
			if run.StartCol > curCol {
				for c := curCol; c < run.StartCol; c++ {
					bs := b.Len()
					b.WriteByte(' ')
					cells = append(cells, cellMap{
						byteStart: bs,
						byteEnd:   b.Len(),
						row:       rowU16,
						startCol:  c,
						endCol:    c + 1,
					})
				}
				curCol = run.StartCol
			}
			gr := uniseg.NewGraphemes(run.Text)
			for gr.Next() {
				g := gr.Str()
				w := graphemeCols(g)
				bs := b.Len()
				b.WriteString(g)
				cells = append(cells, cellMap{
					byteStart: bs,
					byteEnd:   b.Len(),
					row:       rowU16,
					startCol:  curCol,
					endCol:    curCol + w,
				})
				curCol += w
			}
		}
		// Restore trimmed trailing blanks on wrapped rows so adjacent tokens don't fuse.
		if idx < lastRow && curCol < cols {
			for c := curCol; c < cols; c++ {
				bs := b.Len()
				b.WriteByte(' ')
				cells = append(cells, cellMap{
					byteStart: bs,
					byteEnd:   b.Len(),
					row:       rowU16,
					startCol:  c,
					endCol:    c + 1,
				})
			}
		}
	}
	return logicalLine{text: b.String(), cells: cells}
}

func (l *logicalLine) byteAt(at Point) (int, bool) {
	for _, c := range l.cells {
		if c.row == at.Row && at.Col >= c.startCol && at.Col < c.endCol {
			return c.byteStart, true
		}
	}
	return 0, false
}

func (l *logicalLine) spansForBytes(start, end int) []LinkSpan {
	if start >= end {
		return nil
	}
	firstIdx := sort.Search(len(l.cells), func(i int) bool {
		return l.cells[i].byteEnd > start
	})
	var spans []LinkSpan
	for _, cell := range l.cells[firstIdx:] {
		if cell.byteStart >= end {
			break
		}
		if n := len(spans); n > 0 && spans[n-1].Row == cell.row && spans[n-1].EndCol == cell.startCol {
			spans[n-1].EndCol = cell.endCol
		} else {
			spans = append(spans, LinkSpan{
				Row:      cell.row,
				StartCol: cell.startCol,
				EndCol:   cell.endCol,
			})
		}
	}
	return spans
}
