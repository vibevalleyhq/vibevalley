package note

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	DefaultTableColWidth  int32  = 180
	MinTableColWidth      int32  = 96
	DefaultTableRowHeight uint32 = 34
	MinTableRowHeight     uint32 = 28
)

var (
	reMdFence   = regexp.MustCompile("(?s)```[^\\n]*\\n([\\s\\S]*?)```")
	reMdCode    = regexp.MustCompile("`([^`]+)`")
	reMdImage   = regexp.MustCompile(`!\[([^\]]*)\]\(([^)]+)\)`)
	reMdLink    = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)
	reMdHeading = regexp.MustCompile(`(?m)^#{1,6}\s+`)
	reMdBold    = regexp.MustCompile(`\*\*(.+?)\*\*|__(.+?)__`)
	reMdItalic  = regexp.MustCompile(`(^|[^*])\*([^*\s][^*\n]*?)\*`)
	reMdBullet  = regexp.MustCompile(`(?m)^\s*[-*+]\s+`)
	reMdGaps    = regexp.MustCompile(`\n{3,}`)
)

func plainTextMarkdown(md string) string {
	s := reMdFence.ReplaceAllStringFunc(md, func(m string) string {
		sub := reMdFence.FindStringSubmatch(m)
		if len(sub) > 1 {
			return strings.TrimRightFunc(sub[1], unicode.IsSpace)
		}
		return m
	})
	s = reMdCode.ReplaceAllString(s, "$1")
	s = reMdImage.ReplaceAllString(s, "[$1] $2")
	s = reMdLink.ReplaceAllString(s, "$1 ($2)")
	s = reMdHeading.ReplaceAllString(s, "")
	s = reMdBold.ReplaceAllStringFunc(s, func(m string) string {
		sub := reMdBold.FindStringSubmatch(m)
		if len(sub) > 2 {
			if sub[1] != "" {
				return sub[1]
			}
			return sub[2]
		}
		return m
	})
	s = reMdItalic.ReplaceAllString(s, "$1$2")
	s = reMdBullet.ReplaceAllString(s, "· ")
	return strings.TrimSpace(reMdGaps.ReplaceAllString(s, "\n\n"))
}

func isCJKWide(ch rune) bool {
	return (ch >= 0x2E80 && ch <= 0x9FFF) ||
		(ch >= 0xAC00 && ch <= 0xD7AF) ||
		(ch >= 0xF900 && ch <= 0xFAFF) ||
		(ch >= 0xFF00 && ch <= 0xFFEF)
}

func tableCellReadLength(raw string) uint32 {
	text := plainTextMarkdown(raw)
	var total uint32
	for _, ch := range text {
		if isCJKWide(ch) {
			total += 2
		} else {
			total++
		}
	}
	return total
}

// TableContentWeights computes proportional content weights per table column, clamped to [4, 40].
func TableContentWeights(headers []string, rows [][]string) []uint32 {
	out := make([]uint32, len(headers))
	for col, header := range headers {
		longest := tableCellReadLength(header)
		for _, row := range rows {
			if col < len(row) {
				if l := tableCellReadLength(row[col]); l > longest {
					longest = l
				}
			}
		}
		if longest < 4 {
			longest = 4
		} else if longest > 40 {
			longest = 40
		}
		out[col] = longest
	}
	return out
}

// ParseSortableNumber parses a formatted table cell number (optional sign, currency symbol,
// thousands commas, or unit suffix).
func ParseSortableNumber(raw string) (float64, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "-" || trimmed == "—" {
		return 0, false
	}
	s := trimmed
	if rest, ok := strings.CutPrefix(s, "−"); ok {
		s = "-" + rest
	}
	sign := ""
	if rest, ok := strings.CutPrefix(s, "+"); ok {
		s = rest
		sign = "+"
	} else if rest, ok := strings.CutPrefix(s, "-"); ok {
		s = rest
		sign = "-"
	}
	for _, sym := range []string{"$", "€", "¥", "£"} {
		if rest, ok := strings.CutPrefix(s, sym); ok {
			s = rest
			break
		}
	}
	cleaned := strings.ReplaceAll(s, ",", "")
	trimmedBody := strings.TrimSpace(cleaned)
	numEnd := len(trimmedBody)
	for i := 0; i < len(trimmedBody); i++ {
		c := trimmedBody[i]
		if (c < '0' || c > '9') && c != '.' {
			numEnd = i
			break
		}
	}
	numPart := trimmedBody[:numEnd]
	if numPart == "" || numPart[0] < '0' || numPart[0] > '9' {
		return 0, false
	}
	suffix := strings.TrimSpace(trimmedBody[numEnd:])
	var scale float64
	switch suffix {
	case "", "%", "ms", "s", "h", "x", "×":
		scale = 1.0
	case "k", "K":
		scale = 1_000.0
	case "m", "M":
		scale = 1_000_000.0
	case "b", "B":
		scale = 1_000_000_000.0
	default:
		return 0, false
	}
	val, err := strconv.ParseFloat(sign+numPart, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, false
	}
	res := val * scale
	if math.IsNaN(res) || math.IsInf(res, 0) {
		return 0, false
	}
	return res, true
}

// IsNumericTableColumn returns true when at least one cell is non-empty and every non-empty
// body cell in col parses as a sortable number.
func IsNumericTableColumn(rows [][]string, col int) bool {
	filled := 0
	for _, row := range rows {
		cell := ""
		if col >= 0 && col < len(row) {
			cell = strings.TrimSpace(row[col])
		}
		if cell == "" {
			continue
		}
		if _, ok := ParseSortableNumber(cell); !ok {
			return false
		}
		filled++
	}
	return filled > 0
}

// EffectiveTableAlignment resolves column alignment, right-aligning numeric columns by default.
func EffectiveTableAlignment(align *protocol.ColumnAlign, numeric bool) protocol.ColumnAlign {
	if align != nil {
		if *align == protocol.ColumnAlignCenter {
			return protocol.ColumnAlignCenter
		}
		if *align == protocol.ColumnAlignRight {
			return protocol.ColumnAlignRight
		}
	}
	if numeric {
		return protocol.ColumnAlignRight
	}
	return protocol.ColumnAlignLeft
}

func distributeProportionalWidths(weights []float64, targetTotal, minColWidth int32) []int32 {
	count := len(weights)
	if count == 0 {
		return nil
	}
	effectiveMin := minColWidth
	if targetTotal < int32(count)*minColWidth {
		effectiveMin = max(targetTotal/int32(count), 1)
	}
	rawSum := 0.0
	for _, w := range weights {
		rawSum += w
	}
	if rawSum <= 0 {
		base := targetTotal / int32(count)
		rem := targetTotal - base*int32(count)
		out := make([]int32, count)
		for i := 0; i < count; i++ {
			out[i] = base
			if int32(i) < rem {
				out[i]++
			}
		}
		return out
	}

	locked := make([]*int32, count)
	remainingBudget := float64(targetTotal)
	unlockedSum := rawSum
	for {
		newlyLocked := false
		for i := 0; i < count; i++ {
			if locked[i] != nil {
				continue
			}
			w := weights[i]
			share := (w / unlockedSum) * remainingBudget
			if share < float64(effectiveMin) {
				v := effectiveMin
				locked[i] = &v
				remainingBudget -= float64(effectiveMin)
				unlockedSum -= w
				newlyLocked = true
			}
		}
		if !newlyLocked || unlockedSum <= 0 {
			break
		}
	}

	out := make([]int32, count)
	type remEntry struct {
		idx  int
		frac float64
	}
	var remainders []remEntry
	var allocated int32
	for i := 0; i < count; i++ {
		if locked[i] != nil {
			out[i] = *locked[i]
			allocated += *locked[i]
		} else {
			exact := float64(effectiveMin)
			if unlockedSum > 0 {
				exact = (weights[i] / unlockedSum) * remainingBudget
			}
			floored := int32(math.Floor(exact))
			if floored < effectiveMin {
				floored = effectiveMin
			}
			out[i] = floored
			allocated += floored
			remainders = append(remainders, remEntry{idx: i, frac: exact - float64(floored)})
		}
	}

	leftover := targetTotal - allocated
	sort.Slice(remainders, func(i, j int) bool {
		return remainders[i].frac > remainders[j].frac
	})
	if leftover > 0 && len(remainders) > 0 {
		for k := 0; k < int(leftover); k++ {
			targetIdx := remainders[k%len(remainders)].idx
			out[targetIdx]++
		}
	} else if leftover < 0 {
		for i := count - 1; i >= 0 && leftover < 0; i-- {
			canDrop := out[i] - effectiveMin
			if canDrop < 0 {
				canDrop = 0
			}
			drop := min(canDrop, -leftover)
			out[i] -= drop
			leftover += drop
		}
	}
	return out
}

// ComputeTableColumnWidths computes integer pixel column widths for a table within containerWidth.
func ComputeTableColumnWidths(
	colCount int,
	explicitWidths []float64,
	containerWidth float64,
	minColWidth, defaultColWidth int32,
	contentWeights []float64,
) []int32 {
	if colCount <= 0 {
		return nil
	}
	baseWidths := make([]int32, colCount)
	var rawTotal int32
	for idx := 0; idx < colCount; idx++ {
		if idx < len(explicitWidths) && !math.IsNaN(explicitWidths[idx]) && !math.IsInf(explicitWidths[idx], 0) && explicitWidths[idx] >= float64(minColWidth) {
			baseWidths[idx] = int32(math.Round(explicitWidths[idx]))
		} else {
			baseWidths[idx] = defaultColWidth
		}
		rawTotal += baseWidths[idx]
	}
	avail := int32(math.Round(containerWidth))
	if avail <= 0 {
		return baseWidths
	}
	hasExplicit := len(explicitWidths) > 0
	if hasExplicit && rawTotal > avail {
		return baseWidths
	}
	minTotal := int32(colCount) * minColWidth
	if avail < minTotal {
		out := make([]int32, colCount)
		if hasExplicit {
			for i, w := range baseWidths {
				out[i] = max(w, minColWidth)
			}
		} else {
			for i := range out {
				out[i] = minColWidth
			}
		}
		return out
	}
	weights := make([]float64, colCount)
	if hasExplicit {
		for i, w := range baseWidths {
			weights[i] = float64(w)
		}
	} else {
		for i := 0; i < colCount; i++ {
			if i < len(contentWeights) {
				weights[i] = contentWeights[i]
			} else {
				weights[i] = 1.0
			}
		}
	}
	return distributeProportionalWidths(weights, avail, minColWidth)
}

// ComputeTableDraggedColumnWidths computes updated column widths after dragging column colIdx by deltaX.
func ComputeTableDraggedColumnWidths(displayedWidths []float64, colIdx int, deltaX, containerWidth float64, minColWidth int32) []int32 {
	count := len(displayedWidths)
	if colIdx < 0 || colIdx >= count {
		out := make([]int32, count)
		for i, w := range displayedWidths {
			out[i] = int32(math.Round(w))
		}
		return out
	}
	rounded := make([]int32, count)
	var currentTotal int32
	for i, w := range displayedWidths {
		r := max(int32(math.Round(w)), minColWidth)
		rounded[i] = r
		currentTotal += r
	}
	avail := int32(math.Round(containerWidth))
	leftBase := rounded[colIdx]
	nextLeft := max(int32(math.Round(float64(leftBase)+deltaX)), minColWidth)

	if avail > 0 && currentTotal <= avail+1 && colIdx+1 < count {
		rightBase := rounded[colIdx+1]
		actualDelta := nextLeft - leftBase
		nextRight := max(rightBase-actualDelta, minColWidth)
		rounded[colIdx] = nextLeft
		rounded[colIdx+1] = nextRight
		return rounded
	}
	rounded[colIdx] = nextLeft
	return rounded
}

func naturalCmpCI(a, b string) int {
	ar := []rune(a)
	br := []rune(b)
	ai, bi := 0, 0
	for {
		if ai >= len(ar) && bi >= len(br) {
			return 0
		}
		if ai >= len(ar) {
			return -1
		}
		if bi >= len(br) {
			return 1
		}
		ac, bc := ar[ai], br[bi]
		if ac >= '0' && ac <= '9' && bc >= '0' && bc <= '9' {
			var an, bn uint64
			for ai < len(ar) && ar[ai] >= '0' && ar[ai] <= '9' {
				d := uint64(ar[ai] - '0')
				if an <= (math.MaxUint64-d)/10 {
					an = an*10 + d
				} else {
					an = math.MaxUint64
				}
				ai++
			}
			for bi < len(br) && br[bi] >= '0' && br[bi] <= '9' {
				d := uint64(br[bi] - '0')
				if bn <= (math.MaxUint64-d)/10 {
					bn = bn*10 + d
				} else {
					bn = math.MaxUint64
				}
				bi++
			}
			if an != bn {
				if an < bn {
					return -1
				}
				return 1
			}
			continue
		}
		ai++
		bi++
		al := unicode.ToLower(ac)
		bl := unicode.ToLower(bc)
		if al != bl {
			if al < bl {
				return -1
			}
			return 1
		}
	}
}

// ResolveTableRowOrder computes displayed-to-source row index mapping for a sorted table column.
func ResolveTableRowOrder(rows [][]string, colCount int, sortCol *int, descending bool) []uint32 {
	indices := make([]uint32, len(rows))
	for i := range rows {
		indices[i] = uint32(i)
	}
	if sortCol == nil || *sortCol < 0 || *sortCol >= colCount {
		return indices
	}
	colIdx := *sortCol
	numeric := IsNumericTableColumn(rows, colIdx)
	const eps = 2.220446049250313e-16

	sort.Slice(indices, func(i, j int) bool {
		aIdx := indices[i]
		bIdx := indices[j]
		aRaw := ""
		if colIdx < len(rows[aIdx]) {
			aRaw = strings.TrimSpace(rows[aIdx][colIdx])
		}
		bRaw := ""
		if colIdx < len(rows[bIdx]) {
			bRaw = strings.TrimSpace(rows[bIdx][colIdx])
		}
		if aRaw == "" && bRaw == "" {
			return aIdx < bIdx
		}
		if aRaw == "" {
			return false
		}
		if bRaw == "" {
			return true
		}
		if numeric {
			an, aOK := ParseSortableNumber(aRaw)
			bn, bOK := ParseSortableNumber(bRaw)
			if aOK && bOK && math.Abs(an-bn) > eps {
				if descending {
					return an > bn
				}
				return an < bn
			}
		}
		ord := naturalCmpCI(aRaw, bRaw)
		if ord != 0 {
			if descending {
				return ord > 0
			}
			return ord < 0
		}
		return aIdx < bIdx
	})
	return indices
}

// NextTableCellTarget computes keyboard navigation target ("next", "prev", "down", "up") in a table.
func NextTableCellTarget(rowCount, colCount, row, col int32, dir string) (TableCellNavTarget, bool) {
	if colCount <= 0 || rowCount <= 0 {
		return TableCellNavTarget{}, false
	}
	switch dir {
	case "next":
		if col+1 < colCount {
			return TableCellNavTarget{Row: row, Col: col + 1}, true
		}
		if row+1 < rowCount {
			return TableCellNavTarget{Row: row + 1, Col: 0}, true
		}
		return TableCellNavTarget{Row: rowCount, Col: 0, AddRow: true}, true
	case "prev":
		if col > 0 {
			return TableCellNavTarget{Row: row, Col: col - 1}, true
		}
		if row > 0 {
			return TableCellNavTarget{Row: row - 1, Col: colCount - 1}, true
		}
		return TableCellNavTarget{}, false
	case "down":
		if row+1 < rowCount {
			return TableCellNavTarget{Row: row + 1, Col: col}, true
		}
		return TableCellNavTarget{Row: rowCount, Col: col, AddRow: true}, true
	case "up":
		if row > 0 {
			return TableCellNavTarget{Row: row - 1, Col: col}, true
		}
		return TableCellNavTarget{}, false
	default:
		return TableCellNavTarget{}, false
	}
}

func normalizedRowHeights(rowsLen int, rowHeights *[]uint32) *[]uint32 {
	if rowHeights == nil {
		return nil
	}
	rh := *rowHeights
	headerH := DefaultTableRowHeight
	if len(rh) > 0 && rh[0] >= MinTableRowHeight {
		headerH = rh[0]
	}
	out := make([]uint32, 0, rowsLen+1)
	out = append(out, headerH)
	for idx := 0; idx < rowsLen; idx++ {
		h := DefaultTableRowHeight
		if idx+1 < len(rh) && rh[idx+1] >= MinTableRowHeight {
			h = rh[idx+1]
		}
		out = append(out, h)
	}
	return &out
}

func reorderSlice[T any](items []T, from, to int) []T {
	next := make([]T, len(items))
	copy(next, items)
	if from >= 0 && to >= 0 && from < len(next) && to < len(next) && from != to {
		moved := next[from]
		next = append(next[:from], next[from+1:]...)
		rebuilt := make([]T, 0, len(items))
		rebuilt = append(rebuilt, next[:to]...)
		rebuilt = append(rebuilt, moved)
		rebuilt = append(rebuilt, next[to:]...)
		return rebuilt
	}
	return next
}

// MutateTableBlock performs pure structural mutations on a Table DocBlock dispatched by op tag
// ("addRow", "insertRowAt", "moveRow", "removeRow", "addColumn", "insertColumnAt", "moveColumn",
// "removeColumn", "updateHeader", "updateCell", "cycleAlignment").
func MutateTableBlock(block *protocol.DocBlock, op string, a, b int32, text *string) protocol.DocBlock {
	if block == nil {
		return protocol.DocBlock{}
	}
	next := deepCloneDocBlock(*block)
	if next.Kind.Type != protocol.BlockKindTypeTable || next.Kind.Table == nil {
		return next
	}
	tbl := next.Kind.Table
	colCount := len(tbl.Headers)
	textVal := ""
	if text != nil {
		textVal = *text
	}

	switch op {
	case "addRow":
		heights := normalizedRowHeights(len(tbl.Rows), tbl.RowHeights)
		tbl.Rows = append(tbl.Rows, make([]string, colCount))
		if heights != nil {
			*heights = append(*heights, DefaultTableRowHeight)
		}
		tbl.RowHeights = heights

	case "insertRowAt":
		clamped := int(max(a, 0))
		if clamped > len(tbl.Rows) {
			clamped = len(tbl.Rows)
		}
		heights := normalizedRowHeights(len(tbl.Rows), tbl.RowHeights)
		rebuilt := make([][]string, 0, len(tbl.Rows)+1)
		rebuilt = append(rebuilt, tbl.Rows[:clamped]...)
		rebuilt = append(rebuilt, make([]string, colCount))
		rebuilt = append(rebuilt, tbl.Rows[clamped:]...)
		tbl.Rows = rebuilt
		if heights != nil {
			h := *heights
			insPos := clamped + 1
			nh := make([]uint32, 0, len(h)+1)
			nh = append(nh, h[:insPos]...)
			nh = append(nh, DefaultTableRowHeight)
			nh = append(nh, h[insPos:]...)
			*heights = nh
		}
		tbl.RowHeights = heights

	case "moveRow":
		if a != b && a >= 0 && b >= 0 && int(a) < len(tbl.Rows) && int(b) < len(tbl.Rows) {
			f, t := int(a), int(b)
			heights := normalizedRowHeights(len(tbl.Rows), tbl.RowHeights)
			tbl.Rows = reorderSlice(tbl.Rows, f, t)
			if heights != nil && len(*heights) > 1 {
				h := *heights
				body := reorderSlice(h[1:], f, t)
				nh := make([]uint32, 0, len(body)+1)
				nh = append(nh, h[0])
				nh = append(nh, body...)
				*heights = nh
			}
			tbl.RowHeights = heights
		}

	case "removeRow":
		if len(tbl.Rows) > 1 && a >= 0 && int(a) < len(tbl.Rows) {
			idx := int(a)
			heights := normalizedRowHeights(len(tbl.Rows), tbl.RowHeights)
			tbl.Rows = append(tbl.Rows[:idx], tbl.Rows[idx+1:]...)
			if heights != nil && idx+1 < len(*heights) {
				h := *heights
				*heights = append(h[:idx+1], h[idx+2:]...)
			}
			tbl.RowHeights = heights
		}

	case "addColumn":
		colNum := colCount + 1
		tbl.Headers = append(tbl.Headers, fmt.Sprintf("Column %d", colNum))
		for i := range tbl.Rows {
			tbl.Rows[i] = append(tbl.Rows[i], "")
		}
		var aligns []protocol.ColumnAlign
		if tbl.Alignments != nil {
			aligns = append(aligns, *tbl.Alignments...)
		} else {
			aligns = make([]protocol.ColumnAlign, colCount)
			for i := range aligns {
				aligns[i] = protocol.ColumnAlignLeft
			}
		}
		aligns = append(aligns, protocol.ColumnAlignLeft)
		tbl.Alignments = &aligns
		if tbl.ColumnWidths != nil {
			*tbl.ColumnWidths = append(*tbl.ColumnWidths, uint32(DefaultTableColWidth))
		}

	case "insertColumnAt":
		clamped := int(max(a, 0))
		if clamped > colCount {
			clamped = colCount
		}
		colNum := colCount + 1
		nh := make([]string, 0, colCount+1)
		nh = append(nh, tbl.Headers[:clamped]...)
		nh = append(nh, fmt.Sprintf("Column %d", colNum))
		nh = append(nh, tbl.Headers[clamped:]...)
		tbl.Headers = nh
		for i := range tbl.Rows {
			row := tbl.Rows[i]
			if clamped <= len(row) {
				nr := make([]string, 0, len(row)+1)
				nr = append(nr, row[:clamped]...)
				nr = append(nr, "")
				nr = append(nr, row[clamped:]...)
				tbl.Rows[i] = nr
			} else {
				tbl.Rows[i] = append(row, "")
			}
		}
		aligns := make([]protocol.ColumnAlign, 0, colCount+1)
		for i := 0; i < colCount; i++ {
			al := protocol.ColumnAlignLeft
			if tbl.Alignments != nil && i < len(*tbl.Alignments) {
				al = (*tbl.Alignments)[i]
			}
			aligns = append(aligns, al)
		}
		rebuiltAligns := make([]protocol.ColumnAlign, 0, colCount+1)
		rebuiltAligns = append(rebuiltAligns, aligns[:clamped]...)
		rebuiltAligns = append(rebuiltAligns, protocol.ColumnAlignLeft)
		rebuiltAligns = append(rebuiltAligns, aligns[clamped:]...)
		tbl.Alignments = &rebuiltAligns
		if tbl.ColumnWidths != nil {
			w := *tbl.ColumnWidths
			insPos := min(clamped, len(w))
			nw := make([]uint32, 0, len(w)+1)
			nw = append(nw, w[:insPos]...)
			nw = append(nw, uint32(DefaultTableColWidth))
			nw = append(nw, w[insPos:]...)
			*tbl.ColumnWidths = nw
		}

	case "moveColumn":
		if a != b && a >= 0 && b >= 0 && int(a) < colCount && int(b) < colCount {
			f, t := int(a), int(b)
			tbl.Headers = reorderSlice(tbl.Headers, f, t)
			for i := range tbl.Rows {
				tbl.Rows[i] = reorderSlice(tbl.Rows[i], f, t)
			}
			baseAligns := make([]protocol.ColumnAlign, colCount)
			for i := 0; i < colCount; i++ {
				if tbl.Alignments != nil && i < len(*tbl.Alignments) {
					baseAligns[i] = (*tbl.Alignments)[i]
				} else {
					baseAligns[i] = protocol.ColumnAlignLeft
				}
			}
			reorderedAligns := reorderSlice(baseAligns, f, t)
			tbl.Alignments = &reorderedAligns
			if tbl.ColumnWidths != nil {
				baseW := make([]uint32, colCount)
				for i := 0; i < colCount; i++ {
					if i < len(*tbl.ColumnWidths) {
						baseW[i] = (*tbl.ColumnWidths)[i]
					} else {
						baseW[i] = uint32(DefaultTableColWidth)
					}
				}
				reorderedW := reorderSlice(baseW, f, t)
				tbl.ColumnWidths = &reorderedW
			}
		}

	case "removeColumn":
		if colCount > 1 && a >= 0 && int(a) < colCount {
			idx := int(a)
			tbl.Headers = append(tbl.Headers[:idx], tbl.Headers[idx+1:]...)
			for i := range tbl.Rows {
				if idx < len(tbl.Rows[i]) {
					tbl.Rows[i] = append(tbl.Rows[i][:idx], tbl.Rows[i][idx+1:]...)
				}
			}
			if tbl.Alignments != nil && idx < len(*tbl.Alignments) {
				al := *tbl.Alignments
				*tbl.Alignments = append(al[:idx], al[idx+1:]...)
			}
			if tbl.ColumnWidths != nil && idx < len(*tbl.ColumnWidths) {
				w := *tbl.ColumnWidths
				*tbl.ColumnWidths = append(w[:idx], w[idx+1:]...)
			}
		}

	case "updateHeader":
		if a >= 0 && int(a) < len(tbl.Headers) {
			tbl.Headers[a] = textVal
		}

	case "updateCell":
		if a >= 0 && b >= 0 && int(a) < len(tbl.Rows) && int(b) < len(tbl.Rows[a]) {
			tbl.Rows[a][b] = textVal
		}

	case "cycleAlignment":
		if a >= 0 && int(a) < colCount {
			idx := int(a)
			base := make([]protocol.ColumnAlign, colCount)
			for i := 0; i < colCount; i++ {
				if tbl.Alignments != nil && i < len(*tbl.Alignments) {
					base[i] = (*tbl.Alignments)[i]
				} else {
					base[i] = protocol.ColumnAlignLeft
				}
			}
			switch base[idx] {
			case protocol.ColumnAlignLeft:
				base[idx] = protocol.ColumnAlignCenter
			case protocol.ColumnAlignCenter:
				base[idx] = protocol.ColumnAlignRight
			default:
				base[idx] = protocol.ColumnAlignLeft
			}
			tbl.Alignments = &base
		}
	}

	return next
}
