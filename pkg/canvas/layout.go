package canvas

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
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
	for para := range strings.SplitSeq(text, "\n") {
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

	capLines := max(maxLines, 1)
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
	before0, after0, ok := strings.Cut(text, hl)
	if !ok {
		return HighlightSpan{}, false
	}
	before := before0
	after := after0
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
	colCount := max(max(rowMax, len(headers)), 1)
	colWidth := math.Max(rect.W, 60.0) / float64(colCount)
	headerHeight := 0.0
	if len(headers) > 0 {
		headerHeight = 30.0
	}
	availRows := max(len(rows), 1)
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

// Default spatial layout constants used by headless auto-placement on BoardDoc.
const (
	AutoOriginX       = 80.0
	AutoOriginY       = 120.0
	AutoFrameGap      = 60.0
	AutoItemGap       = 24.0
	AutoFramePad      = 28.0
	AutoFrameHeaderH  = 52.0
	AutoMaxRowWidth   = 2600.0
	AutoDefaultFrameW = 640.0
	AutoDefaultFrameH = 420.0
	AutoStickyW       = 220.0
	AutoStickyH       = 148.0
	AutoNodeW         = 200.0
	AutoNodeH         = 84.0
	AutoFlowColGap    = 72.0
	AutoFlowRowGap    = 48.0
	AutoImageW        = 320.0
	AutoImageH        = 240.0
)

// Round1 rounds v to one decimal place for deterministic layout coordinates.
func Round1(v float64) float64 { return math.Round(v*10.0) / 10.0 }

// ScanNonOverlapping scans row-by-row starting at cur until a non-overlapping Rect2 is found.
func ScanNonOverlapping(cur Rect2, obstacles []Rect2, margin, startX, maxRowRight float64) (Rect2, bool) {
	for range 200 {
		var hit *Rect2
		for i := range obstacles {
			if cur.IntersectsWithMargin(obstacles[i], margin) {
				hit = &obstacles[i]
				break
			}
		}
		if hit == nil {
			return cur, true
		}
		nextX := Round1(hit.Right() + margin)
		if nextX+cur.W <= maxRowRight {
			cur.X = nextX
		} else {
			cur.X = startX
			cur.Y = Round1(hit.Bottom() + margin)
		}
	}
	return cur, false
}

// ResolveNonOverlapping shifts candidate until it does not intersect any obstacle within margin.
func ResolveNonOverlapping(candidate Rect2, obstacles []Rect2, margin, maxRowRight float64) Rect2 {
	if placed, ok := ScanNonOverlapping(candidate, obstacles, margin, AutoOriginX, maxRowRight); ok {
		return placed
	}
	maxBottom := AutoOriginY
	for _, r := range obstacles {
		if r.Bottom() > maxBottom {
			maxBottom = r.Bottom()
		}
	}
	return Rect2{X: AutoOriginX, Y: Round1(maxBottom + margin), W: candidate.W, H: candidate.H}
}

// FindFrameRect chooses a non-overlapping Rect2 for a new container frame on doc.
// placement may be "below", "rightOf", or "" / "auto".
func FindFrameRect(doc *BoardDoc, w, h float64, placement string, nearElementID *string) Rect2 {
	top := doc.TopLevelRects()
	obstacles := make([]Rect2, len(top))
	for i, t := range top {
		obstacles[i] = t.Rect
	}
	if len(obstacles) == 0 {
		return Rect2{X: AutoOriginX, Y: AutoOriginY, W: w, H: h}
	}
	var anchor *Rect2
	if nearElementID != nil && strings.TrimSpace(*nearElementID) != "" {
		if r, ok := doc.ElementRect(strings.TrimSpace(*nearElementID)); ok {
			anchor = &r
		}
	}

	var candidate Rect2
	switch placement {
	case "below":
		candidate = frameCandidateBelow(obstacles, w, h, anchor)
	case "rightOf":
		candidate = frameCandidateRightOf(obstacles, w, h, anchor)
	default:
		candidate = frameCandidateAuto(top, obstacles, w, h, anchor)
	}
	return ResolveNonOverlapping(candidate, obstacles, AutoFrameGap, AutoMaxRowWidth)
}

func maxBottomOf(rects []Rect2, fallback float64) float64 {
	maxBottom := fallback
	for _, r := range rects {
		maxBottom = math.Max(maxBottom, r.Bottom())
	}
	return maxBottom
}

func frameCandidateBelow(obstacles []Rect2, w, h float64, anchor *Rect2) Rect2 {
	if anchor != nil {
		return Rect2{X: anchor.X, Y: Round1(anchor.Bottom() + AutoFrameGap), W: w, H: h}
	}
	minX := math.Inf(1)
	for _, r := range obstacles {
		minX = math.Min(minX, r.X)
	}
	if minX < AutoOriginX || math.IsInf(minX, 1) {
		minX = AutoOriginX
	}
	maxBottom := maxBottomOf(obstacles, AutoOriginY)
	return Rect2{X: minX, Y: Round1(maxBottom + AutoFrameGap), W: w, H: h}
}

func frameCandidateRightOf(obstacles []Rect2, w, h float64, anchor *Rect2) Rect2 {
	if anchor != nil {
		return Rect2{X: Round1(anchor.Right() + AutoFrameGap), Y: anchor.Y, W: w, H: h}
	}
	rightmost := obstacles[0]
	for _, r := range obstacles[1:] {
		if r.Right() > rightmost.Right() {
			rightmost = r
		}
	}
	return Rect2{X: Round1(rightmost.Right() + AutoFrameGap), Y: rightmost.Y, W: w, H: h}
}

func frameCandidateAuto(top []TopLevelRectEntry, obstacles []Rect2, w, h float64, anchor *Rect2) Rect2 {
	if anchor != nil {
		return frameCandidateRightOf(obstacles, w, h, anchor)
	}
	var frames []Rect2
	for _, t := range top {
		if t.IsContainer {
			frames = append(frames, t.Rect)
		}
	}
	if len(frames) == 0 {
		maxBottom := maxBottomOf(obstacles, AutoOriginY)
		return Rect2{X: AutoOriginX, Y: Round1(maxBottom + 36.0), W: w, H: h}
	}
	lastRowY := frames[0].Y
	for _, r := range frames[1:] {
		lastRowY = math.Max(lastRowY, r.Y)
	}
	rowRight := AutoOriginX
	rowBottom := AutoOriginY
	for _, r := range frames {
		if math.Abs(r.Y-lastRowY) <= 120.0 {
			rowRight = math.Max(rowRight, r.Right())
			rowBottom = math.Max(rowBottom, r.Bottom())
		}
	}
	nextX := Round1(rowRight + AutoFrameGap)
	if nextX+w <= AutoMaxRowWidth {
		return Rect2{X: nextX, Y: math.Max(lastRowY, AutoOriginY), W: w, H: h}
	}
	return Rect2{X: AutoOriginX, Y: Round1(rowBottom + AutoFrameGap), W: w, H: h}
}

var (
	// ErrEmptyExtensionKey is returned when inserting an empty extension key.
	ErrEmptyExtensionKey = errors.New("extension key cannot be empty")
	// ErrNonFiniteFloat is returned when a non-finite float is passed as an extension value.
	ErrNonFiniteFloat = errors.New("non-finite floating point number in JSON extension")
)

// ExtensionFields holds opaque non-standard JSON Canvas fields so third-party
// metadata survives load/save round-trips without exposing untyped maps.
type ExtensionFields struct {
	entries map[string]json.RawMessage
}

// NewExtensionFields creates an empty ExtensionFields container.
func NewExtensionFields() ExtensionFields {
	return ExtensionFields{}
}

// IsEmpty reports whether there are no extension fields.
func (e *ExtensionFields) IsEmpty() bool {
	return e == nil || len(e.entries) == 0
}

// Len returns the number of extension fields.
func (e *ExtensionFields) Len() int {
	if e == nil {
		return 0
	}
	return len(e.entries)
}

// ContainsKey reports whether key exists in the extension fields.
func (e *ExtensionFields) ContainsKey(key string) bool {
	if e == nil {
		return false
	}
	_, ok := e.entries[key]
	return ok
}

// Keys returns all extension keys in sorted deterministic order.
func (e *ExtensionFields) Keys() []string {
	if e == nil || len(e.entries) == 0 {
		return nil
	}
	keys := make([]string, 0, len(e.entries))
	for k := range e.entries {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// GetAs decodes the extension value at key into dst. Returns (false, nil) if key is absent.
func (e *ExtensionFields) GetAs(key string, dst any) (bool, error) {
	if e == nil {
		return false, nil
	}
	raw, ok := e.entries[key]
	if !ok {
		return false, nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return false, fmt.Errorf("extension value codec error: %w", err)
	}
	return true, nil
}

// InsertAs encodes value as JSON and stores it under key.
func (e *ExtensionFields) InsertAs(key string, value any) error {
	if key == "" {
		return ErrEmptyExtensionKey
	}
	if f, ok := value.(float64); ok {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return ErrNonFiniteFloat
		}
		if f == 0 {
			value = 0.0
		}
	}
	if f, ok := value.(float32); ok {
		if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
			return ErrNonFiniteFloat
		}
		if f == 0 {
			value = float32(0)
		}
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("extension value codec error: %w", err)
	}
	if e.entries == nil {
		e.entries = make(map[string]json.RawMessage)
	}
	e.entries[key] = normalizeJSON(encoded)
	return nil
}

// SetRaw stores an already-encoded JSON value under key.
func (e *ExtensionFields) SetRaw(key string, raw json.RawMessage) error {
	if key == "" {
		return ErrEmptyExtensionKey
	}
	if !json.Valid(raw) {
		return fmt.Errorf("extension value codec error: invalid json for key %q", key)
	}
	if e.entries == nil {
		e.entries = make(map[string]json.RawMessage)
	}
	e.entries[key] = normalizeJSON(raw)
	return nil
}

// Raw returns a copy of the raw JSON bytes for key.
func (e *ExtensionFields) Raw(key string) (json.RawMessage, bool) {
	if e == nil {
		return nil, false
	}
	raw, ok := e.entries[key]
	if !ok {
		return nil, false
	}
	return slices.Clone(raw), true
}

// Remove deletes key and reports whether it was present.
func (e *ExtensionFields) Remove(key string) bool {
	if e == nil || e.entries == nil {
		return false
	}
	_, ok := e.entries[key]
	if ok {
		delete(e.entries, key)
	}
	return ok
}

// Clear removes all extension fields.
func (e *ExtensionFields) Clear() {
	if e != nil {
		clear(e.entries)
	}
}

// Clone returns a deep copy of the extension fields.
func (e ExtensionFields) Clone() ExtensionFields {
	if len(e.entries) == 0 {
		return ExtensionFields{}
	}
	out := make(map[string]json.RawMessage, len(e.entries))
	for k, v := range e.entries {
		out[k] = slices.Clone(v)
	}
	return ExtensionFields{entries: out}
}

// Equal reports whether two ExtensionFields contain identical keys and JSON values.
func (e ExtensionFields) Equal(other ExtensionFields) bool {
	if len(e.entries) != len(other.entries) {
		return false
	}
	for k, v := range e.entries {
		ov, ok := other.entries[k]
		if !ok {
			return false
		}
		if !bytes.Equal(normalizeJSON(v), normalizeJSON(ov)) {
			return false
		}
	}
	return true
}

// MarshalJSON encodes extension fields as a sorted JSON object.
func (e ExtensionFields) MarshalJSON() ([]byte, error) {
	if len(e.entries) == 0 {
		return []byte("{}"), nil
	}
	keys := e.Keys()
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		kb, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		buf.Write(kb)
		buf.WriteByte(':')
		buf.Write(e.entries[k])
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// UnmarshalJSON decodes a JSON object into ExtensionFields.
func (e *ExtensionFields) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	e.entries = make(map[string]json.RawMessage, len(raw))
	for k, v := range raw {
		e.entries[k] = normalizeJSON(v)
	}
	return nil
}

func normalizeJSON(raw json.RawMessage) json.RawMessage {
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return slices.Clone(raw)
	}
	b := buf.Bytes()
	if bytes.Equal(b, []byte("-0")) || bytes.Equal(b, []byte("-0.0")) {
		return json.RawMessage("0")
	}
	return slices.Clone(b)
}

func mergeExtensionsIntoObject(baseJSON []byte, ext ExtensionFields) ([]byte, error) {
	if ext.IsEmpty() {
		return baseJSON, nil
	}
	trimmed := bytes.TrimSpace(baseJSON)
	if len(trimmed) < 2 || trimmed[0] != '{' || trimmed[len(trimmed)-1] != '}' {
		return nil, errors.New("expected JSON object when merging extensions")
	}
	keys := ext.Keys()
	var buf bytes.Buffer
	buf.Write(trimmed[:len(trimmed)-1])
	needComma := len(bytes.TrimSpace(trimmed[1:len(trimmed)-1])) > 0
	for _, k := range keys {
		if needComma {
			buf.WriteByte(',')
		}
		needComma = true
		kb, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		buf.Write(kb)
		buf.WriteByte(':')
		buf.Write(ext.entries[k])
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func extractExtensions(data []byte, knownKeys map[string]struct{}) (ExtensionFields, error) {
	var all map[string]json.RawMessage
	if err := json.Unmarshal(data, &all); err != nil {
		return ExtensionFields{}, err
	}
	ext := ExtensionFields{}
	for k, v := range all {
		if _, ok := knownKeys[k]; ok {
			continue
		}
		if ext.entries == nil {
			ext.entries = make(map[string]json.RawMessage)
		}
		ext.entries[k] = normalizeJSON(v)
	}
	return ext, nil
}
