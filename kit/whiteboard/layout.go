package whiteboard

import (
	"math"
	"strings"
	"unicode"
)

// HighlightSpan describes the split and background pill box for a highlighted substring.
type HighlightSpan struct {
	Before      string
	Highlighted string
	After       string
	BoxOffsetX  float64
	BoxWidth    float64
}

// CardTextLayout holds wrapped title/body lines and vertical anchor positions inside a card.
type CardTextLayout struct {
	TitleLines      []string
	BodyLines       []string
	TitleY          float64
	BodyY           float64
	LineHeightTitle float64
	LineHeightBody  float64
}

// TableLayout holds computed column and row metrics for a TableElement.
type TableLayout struct {
	ColCount     int
	ColWidth     float64
	HeaderHeight float64
	RowHeight    float64
}

// MeasureTextSpan estimates advance width of mixed CJK + Latin text for consistent SVG and canvas alignment.
func MeasureTextSpan(text string, fontSize float64, bold bool) float64 {
	boldScale := 1.0
	if bold {
		boldScale = 1.04
	}
	width := 0.0
	for _, ch := range text {
		switch {
		case ch > 0xff:
			width += fontSize * 1.0
		case ch == ' ' || ch == '.' || ch == ',' || ch == ':' || ch == ';' || ch == '!' ||
			ch == '|' || ch == '/' || ch == '\\' || ch == 'i' || ch == 'l' || ch == 'j' ||
			ch == 't' || ch == '\'' || ch == '"' || ch == '(' || ch == ')' || ch == '[' || ch == ']':
			width += fontSize * 0.34
		case ch >= 'A' && ch <= 'Z':
			width += fontSize * 0.65
		default:
			width += fontSize * 0.56
		}
	}
	return width * boldScale
}

// WrapText wraps text into at most maxLines lines within maxWidth, avoiding CJK orphans and adding ellipsis when truncated.
func WrapText(text string, maxWidth, fontSize float64, bold bool, maxLines int) []string {
	if strings.TrimSpace(text) == "" || maxWidth <= fontSize {
		return nil
	}
	var lines []string
	for _, para := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(para)
		if trimmed == "" {
			continue
		}
		var current strings.Builder
		currentW := 0.0
		var token strings.Builder

		flushToken := func() {
			if token.Len() == 0 {
				return
			}
			tok := token.String()
			tw := MeasureTextSpan(tok, fontSize, bold)
			if current.Len() > 0 && currentW+tw > maxWidth {
				lines = append(lines, strings.TrimRightFunc(current.String(), unicode.IsSpace))
				current.Reset()
				currentW = 0
			}
			if current.Len() == 0 {
				s := strings.TrimLeftFunc(tok, unicode.IsSpace)
				current.WriteString(s)
				currentW = MeasureTextSpan(s, fontSize, bold)
			} else {
				current.WriteString(tok)
				currentW += tw
			}
			token.Reset()
		}

		for _, ch := range trimmed {
			if ch > 0xff {
				flushToken()
				cw := MeasureTextSpan(string(ch), fontSize, bold)
				if current.Len() > 0 && currentW+cw > maxWidth {
					lines = append(lines, strings.TrimRightFunc(current.String(), unicode.IsSpace))
					current.Reset()
					currentW = 0
				}
				current.WriteRune(ch)
				currentW += cw
			} else if unicode.IsSpace(ch) {
				token.WriteRune(ch)
				flushToken()
			} else {
				token.WriteRune(ch)
			}
		}
		flushToken()
		if strings.TrimSpace(current.String()) != "" {
			lines = append(lines, strings.TrimRightFunc(current.String(), unicode.IsSpace))
		}
	}

	capLines := maxLines
	if capLines < 1 {
		capLines = 1
	}
	truncated := len(lines) > capLines
	if truncated {
		lines = lines[:capLines]
		lastIdx := len(lines) - 1
		runes := []rune(lines[lastIdx])
		if len(runes) >= 2 {
			runes = runes[:len(runes)-1]
		}
		lines[lastIdx] = strings.TrimRightFunc(string(runes), unicode.IsSpace) + "…"
	}

	// Avoid leaving 1-2 orphan CJK characters on the last line when the previous line can lend characters.
	if len(lines) >= 2 && !truncated {
		lastIdx := len(lines) - 1
		lastRunes := []rune(lines[lastIdx])
		prevRunes := []rune(lines[lastIdx-1])
		allCJKLast := len(lastRunes) > 0
		for _, r := range lastRunes {
			if r <= 0xff {
				allCJKLast = false
				break
			}
		}
		if allCJKLast && len(lastRunes) <= 2 && len(prevRunes) >= 5 {
			borrow := 1
			if len(lastRunes) == 1 {
				borrow = 2
			}
			split := len(prevRunes) - borrow
			allCJKPrevTail := true
			for _, r := range prevRunes[split:] {
				if r <= 0xff {
					allCJKPrevTail = false
					break
				}
			}
			if allCJKPrevTail {
				lines[lastIdx-1] = strings.TrimRightFunc(string(prevRunes[:split]), unicode.IsSpace)
				lines[lastIdx] = string(prevRunes[split:]) + lines[lastIdx]
			}
		}
	}

	return lines
}

// LocateHighlightSpan splits text around highlight and computes the pill offset and width.
func LocateHighlightSpan(text, highlight string, fontSize, totalBoxW float64, align TextAlign) (HighlightSpan, bool) {
	hl := strings.TrimSpace(highlight)
	if hl == "" {
		return HighlightSpan{}, false
	}
	idx := strings.Index(text, hl)
	if idx < 0 {
		return HighlightSpan{}, false
	}
	before := text[:idx]
	after := text[idx+len(hl):]
	beforeW := MeasureTextSpan(before, fontSize, false)
	hlW := math.Max(MeasureTextSpan(hl, fontSize, true), 20.0)
	fullW := MeasureTextSpan(text, fontSize, false)
	baseX := 0.0
	switch align {
	case TextAlignCenter:
		baseX = math.Max((totalBoxW-fullW)*0.5, 0.0)
	case TextAlignRight:
		baseX = math.Max(totalBoxW-fullW, 0.0)
	}
	return HighlightSpan{
		Before:      before,
		Highlighted: hl,
		After:       after,
		BoxOffsetX:  baseX + beforeW - 5.0,
		BoxWidth:    hlW + 10.0,
	}, true
}

// LayoutCard lays out title and body text inside rect, accounting for optional perched top stickers.
func LayoutCard(rect Rect2, title, body string, hasTopSticker bool) CardTextLayout {
	noBody := strings.TrimSpace(body) == ""
	isCompact := rect.H <= 44.0
	innerW := math.Max(rect.W-24.0, 48.0)
	if isCompact || rect.W < 130.0 {
		innerW = math.Max(rect.W-14.0, 32.0)
	}
	fontSizeTitle := 13.0
	if isCompact {
		fontSizeTitle = 12.5
	}
	maxTitleLines := 3
	if noBody {
		maxTitleLines = 4
	}
	titleLines := WrapText(title, innerW, fontSizeTitle, !isCompact, maxTitleLines)
	bodyLines := WrapText(body, innerW, 12.0, false, 4)
	lineHeightTitle := 17.0
	if isCompact {
		lineHeightTitle = 15.0
	}
	lineHeightBody := 16.0
	gap := 0.0
	if len(titleLines) > 0 && len(bodyLines) > 0 {
		gap = 4.0
	}
	contentH := float64(len(titleLines))*lineHeightTitle + gap + float64(len(bodyLines))*lineHeightBody

	var titleY float64
	if hasTopSticker {
		topPad := 36.0
		availH := math.Max(rect.H-topPad-10.0, lineHeightTitle)
		titleY = rect.Y + topPad + math.Max((availH-contentH)*0.42, 0.0)
	} else {
		titleY = rect.Y + math.Max((rect.H-contentH)*0.5, 4.0)
	}
	bodyGap := 0.0
	if len(titleLines) > 0 {
		bodyGap = 4.0
	}
	bodyY := titleY + float64(len(titleLines))*lineHeightTitle + bodyGap

	return CardTextLayout{
		TitleLines:      titleLines,
		BodyLines:       bodyLines,
		TitleY:          titleY,
		BodyY:           bodyY,
		LineHeightTitle: lineHeightTitle,
		LineHeightBody:  lineHeightBody,
	}
}

// LayoutTable computes column count, width, header height, and row height for a TableElement.
func LayoutTable(rect Rect2, headers []string, rows [][]string) TableLayout {
	rowMax := 0
	for _, r := range rows {
		if len(r) > rowMax {
			rowMax = len(r)
		}
	}
	colCount := len(headers)
	if rowMax > colCount {
		colCount = rowMax
	}
	if colCount < 1 {
		colCount = 1
	}
	colWidth := math.Max(rect.W, 60.0) / float64(colCount)
	headerHeight := 0.0
	if len(headers) > 0 {
		headerHeight = 30.0
	}
	availRows := len(rows)
	if availRows < 1 {
		availRows = 1
	}
	rowHeight := clampF64((rect.H-headerHeight)/float64(availRows), 24.0, 38.0)
	return TableLayout{
		ColCount:     colCount,
		ColWidth:     colWidth,
		HeaderHeight: headerHeight,
		RowHeight:    rowHeight,
	}
}

func labelPillRect(center Point2, width, padding float64) Rect2 {
	const h = 22.0
	return Rect2{
		X: center.X - width*0.5 - padding,
		Y: center.Y - h*0.5 - padding,
		W: width + padding*2.0,
		H: h + padding*2.0,
	}
}

func rectOverlapArea(a, b Rect2) float64 {
	x1 := math.Max(a.X, b.X)
	y1 := math.Max(a.Y, b.Y)
	x2 := math.Min(a.Right(), b.Right())
	y2 := math.Min(a.Bottom(), b.Bottom())
	return math.Max(x2-x1, 0.0) * math.Max(y2-y1, 0.0)
}

func arrowLabelCandidates(geom *ArrowGeometry) []Point2 {
	out := make([]Point2, 0, 46)
	out = append(out, geom.LabelPos)
	tSteps := [9]float64{0.5, 0.36, 0.64, 0.28, 0.72, 0.43, 0.57, 0.22, 0.78}
	normalOffsets := [5]float64{0.0, -16.0, 16.0, -30.0, 30.0}
	for _, t := range tSteps {
		pt, dir := geom.SampleAtWithTangent(t)
		perp := Vec2{X: -dir.Y, Y: dir.X}
		if perp.Y > 0 || (math.Abs(perp.Y) < 1e-6 && perp.X > 0) {
			perp = Vec2{X: -perp.X, Y: -perp.Y}
		}
		for _, off := range normalOffsets {
			if off == 0 {
				out = append(out, Point2{X: pt.X, Y: pt.Y - 10.0})
			} else {
				out = append(out, Point2{X: pt.X + perp.X*off, Y: pt.Y + perp.Y*off})
			}
		}
	}
	return out
}

// ResolveArrowLabelPositions resolves non-overlapping world positions for all labeled arrows in doc.
func ResolveArrowLabelPositions(doc *BoardDoc, lookup map[ElementID]Rect2) map[ElementID]Point2 {
	resolved := make(map[ElementID]Point2)
	var placed []Rect2
	const pad = 4.0

	for i := range doc.Elements {
		el := &doc.Elements[i]
		arr, ok := el.Kind.(*ArrowElement)
		if !ok || arr.Label == nil || strings.TrimSpace(*arr.Label) == "" {
			continue
		}
		geom, ok := RouteArrow(arr.From, arr.To, arr.Bends, arr.Curve, lookup)
		if !ok {
			continue
		}
		lw := MeasureTextSpan(*arr.Label, 11.5, true) + 16.0
		candidates := arrowLabelCandidates(&geom)

		bestPt := geom.LabelPos
		bestOverlap := math.Inf(1)
		for _, cand := range candidates {
			padded := labelPillRect(cand, lw, pad)
			overlap := 0.0
			for _, p := range placed {
				overlap += rectOverlapArea(padded, p)
			}
			if overlap <= 1e-6 {
				bestPt = cand
				break
			}
			if overlap < bestOverlap {
				bestOverlap = overlap
				bestPt = cand
			}
		}
		placed = append(placed, labelPillRect(bestPt, lw, 0.0))
		resolved[el.ID] = bestPt
	}
	return resolved
}
