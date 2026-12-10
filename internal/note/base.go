package note

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	// BaseSchemaVersion is the current structure/base.json schema version.
	BaseSchemaVersion uint32 = 1
	// BaseFilePath is the canonical entry path for NoteTypeBase.
	BaseFilePath = "structure/base.json"

	// BaseTimelineDayMs is the number of milliseconds in one UTC day.
	BaseTimelineDayMs int64 = 86_400_000

	baseTimelineFallbackStartMs int64 = 1_767_225_600_000 // 2026-01-01T00:00:00Z
)

// BaseDocument is the on-disk JSON shape of structure/base.json.
type BaseDocument struct {
	Version uint32               `json:"version"`
	Sheets  []protocol.BaseSheet `json:"sheets"`
}

// DefaultBaseDocument constructs an empty BaseDocument with BaseSchemaVersion.
func DefaultBaseDocument() BaseDocument {
	return BaseDocument{
		Version: BaseSchemaVersion,
		Sheets:  []protocol.BaseSheet{},
	}
}

func (d BaseDocument) MarshalJSON() ([]byte, error) {
	type alias BaseDocument
	cp := alias(d)
	cp.Sheets = protocol.NonNilSlice(cp.Sheets)
	return json.Marshal(cp)
}

// BaseTimelineScale is the scale granularity for canonical Base timeline span projection.
type BaseTimelineScale string

const (
	BaseTimelineScaleWeek  BaseTimelineScale = "week"
	BaseTimelineScaleMonth BaseTimelineScale = "month"
)

// ParseBaseDocument parses structure/base.json into a BaseDocument.
func ParseBaseDocument(raw string) (BaseDocument, error) {
	var doc BaseDocument
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return BaseDocument{}, invalidInputErr("invalid base.json", err)
	}
	if doc.Version == 0 {
		doc.Version = BaseSchemaVersion
	}
	if doc.Sheets == nil {
		doc.Sheets = []protocol.BaseSheet{}
	}
	return doc, nil
}

// SerializeBaseDocument serializes a BaseDocument to pretty-printed JSON with a trailing newline.
func SerializeBaseDocument(doc *BaseDocument) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return "", internalErr("serialize base.json failed", err)
	}
	return buf.String(), nil
}

// NormalizeBaseDocument normalizes version, non-nil slices/maps, and ensures every sheet
// has a single primary column.
func NormalizeBaseDocument(doc *BaseDocument) {
	if doc == nil {
		return
	}
	if doc.Version == 0 {
		doc.Version = BaseSchemaVersion
	}
	if doc.Sheets == nil {
		doc.Sheets = []protocol.BaseSheet{}
	}
	for i := range doc.Sheets {
		sheet := &doc.Sheets[i]
		if sheet.Columns == nil {
			sheet.Columns = []protocol.BaseColumn{}
		}
		if sheet.Rows == nil {
			sheet.Rows = []protocol.BaseRow{}
		}
		if sheet.Views == nil {
			sheet.Views = []protocol.BaseViewConfig{}
		}
		EnsurePrimaryColumn(sheet)
		for j := range sheet.Rows {
			if sheet.Rows[j].Cells == nil {
				sheet.Rows[j].Cells = map[string]protocol.BaseCellValue{}
			}
		}
	}
}

// PrimaryColumn returns the primary display column of sheet, falling back to the first text column or first column.
func PrimaryColumn(sheet *protocol.BaseSheet) *protocol.BaseColumn {
	if sheet == nil || len(sheet.Columns) == 0 {
		return nil
	}
	for i := range sheet.Columns {
		if sheet.Columns[i].IsPrimary != nil && *sheet.Columns[i].IsPrimary {
			return &sheet.Columns[i]
		}
	}
	for i := range sheet.Columns {
		if sheet.Columns[i].Kind == protocol.BaseColumnKindText {
			return &sheet.Columns[i]
		}
	}
	return &sheet.Columns[0]
}

// EnsurePrimaryColumn ensures sheet has exactly one primary column (IsPrimary = true),
// defaulting to the first text column or first column.
func EnsurePrimaryColumn(sheet *protocol.BaseSheet) {
	if sheet == nil || len(sheet.Columns) == 0 {
		return
	}
	primaryIdx := -1
	for i := range sheet.Columns {
		if sheet.Columns[i].IsPrimary != nil && *sheet.Columns[i].IsPrimary {
			primaryIdx = i
			break
		}
	}
	if primaryIdx < 0 {
		for i := range sheet.Columns {
			if sheet.Columns[i].Kind == protocol.BaseColumnKindText {
				primaryIdx = i
				break
			}
		}
	}
	if primaryIdx < 0 {
		primaryIdx = 0
	}
	for i := range sheet.Columns {
		if i == primaryIdx {
			sheet.Columns[i].IsPrimary = new(true)
		} else {
			sheet.Columns[i].IsPrimary = nil
		}
	}
}

func cellTitle(row *protocol.BaseRow, columnID string) (string, bool) {
	if row == nil || row.Cells == nil {
		return "", false
	}
	cell, ok := row.Cells[columnID]
	if !ok {
		return "", false
	}
	text := strings.TrimSpace(CellAsText(cell))
	if text == "" {
		return "", false
	}
	return text, true
}

// RowPrimaryTitle extracts the non-empty primary column title of row, if present.
func RowPrimaryTitle(sheet *protocol.BaseSheet, row *protocol.BaseRow) (string, bool) {
	col := PrimaryColumn(sheet)
	if col == nil {
		return "", false
	}
	return cellTitle(row, col.ID)
}

// RowTitle returns a row's name in a view: its cell in the title column (BaseViewSnapshot.PrimaryColumnId), else its id.
func RowTitle(row *protocol.BaseRow, titleColumnID *string) string {
	if row == nil {
		return ""
	}
	if titleColumnID != nil {
		if title, ok := cellTitle(row, *titleColumnID); ok {
			return title
		}
	}
	return row.ID
}

func isFinite(n float64) bool {
	return !math.IsNaN(n) && !math.IsInf(n, 0)
}

func formatJsNumber(n float64) string {
	if isFinite(n) && math.Abs(n-math.Round(n)) < 1e-9 && math.Abs(n) < 1e15 {
		return strconv.FormatInt(int64(math.Round(n)), 10)
	}
	s := strconv.FormatFloat(n, 'f', 4, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	return s
}

func asciiLower(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			if b.Len() == 0 {
				b.Grow(len(s))
				b.WriteString(s[:i])
			}
			b.WriteByte(c + ('a' - 'A'))
		} else if b.Len() > 0 {
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return s
	}
	return b.String()
}

func eqIgnoreASCIICase(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca == cb {
			continue
		}
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

func compareFloat(a, b float64) int {
	if math.IsNaN(a) || math.IsNaN(b) {
		return 0
	}
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

// CellAsText formats any BaseCellValue into a compact display string for previews, sorting, and prompt substitution.
func CellAsText(cell protocol.BaseCellValue) string {
	switch cell.Tag {
	case protocol.BaseCellValueTagText:
		return cell.Text
	case protocol.BaseCellValueTagNumber:
		return formatJsNumber(float64(cell.Number))
	case protocol.BaseCellValueTagBool:
		if cell.Bool {
			return "true"
		}
		return "false"
	case protocol.BaseCellValueTagStrings:
		return strings.Join(cell.Strings, ", ")
	case protocol.BaseCellValueTagProgress:
		if cell.Progress == nil {
			return "0%"
		}
		cur := float64(cell.Progress.Current)
		if cell.Progress.Total != nil && float64(*cell.Progress.Total) > 0.0 {
			return fmt.Sprintf("%s / %s", formatJsNumber(cur), formatJsNumber(float64(*cell.Progress.Total)))
		}
		return fmt.Sprintf("%s%%", formatJsNumber(cur))
	case protocol.BaseCellValueTagDateRange:
		if cell.DateRange == nil {
			return ""
		}
		if cell.DateRange.End != nil && *cell.DateRange.End != "" && *cell.DateRange.End != cell.DateRange.Start {
			return fmt.Sprintf("%s -> %s", cell.DateRange.Start, *cell.DateRange.End)
		}
		return cell.DateRange.Start
	case protocol.BaseCellValueTagIssueRef:
		return string(cell.IssueId)
	case protocol.BaseCellValueTagNoteRef:
		return string(cell.NoteId)
	case protocol.BaseCellValueTagAgentRef:
		return cell.AgentId
	case protocol.BaseCellValueTagAgentRun:
		if cell.AgentRun == nil {
			return ""
		}
		if cell.AgentRun.Summary != nil {
			return *cell.AgentRun.Summary
		}
		return cell.AgentRun.Status
	case protocol.BaseCellValueTagCompare:
		labels := make([]string, len(cell.Shots))
		for i, p := range cell.Shots {
			labels[i] = p.Label
		}
		return strings.Join(labels, ", ")
	default:
		return ""
	}
}

// CellAsNumber extracts a numeric value from a cell: progress as percent, text parsed, bool as 1/0.
func CellAsNumber(cell protocol.BaseCellValue) (float64, bool) {
	switch cell.Tag {
	case protocol.BaseCellValueTagNumber:
		return float64(cell.Number), true
	case protocol.BaseCellValueTagProgress:
		if cell.Progress == nil {
			return 0, false
		}
		cur := float64(cell.Progress.Current)
		if cell.Progress.Total != nil && float64(*cell.Progress.Total) > 0.0 {
			return (cur / float64(*cell.Progress.Total)) * 100.0, true
		}
		return cur, true
	case protocol.BaseCellValueTagText:
		n, err := strconv.ParseFloat(strings.TrimSpace(cell.Text), 64)
		if err != nil {
			return 0, false
		}
		return n, true
	case protocol.BaseCellValueTagBool:
		if cell.Bool {
			return 1.0, true
		}
		return 0.0, true
	default:
		return 0, false
	}
}

// CellItems returns the non-empty items a multi-value cell holds: a strings cell's items,
// or a text cell split at commas except that a data: URI stays one value.
func CellItems(cell protocol.BaseCellValue) []string {
	switch cell.Tag {
	case protocol.BaseCellValueTagStrings:
		out := make([]string, 0, len(cell.Strings))
		for _, s := range cell.Strings {
			if t := strings.TrimSpace(s); t != "" {
				out = append(out, t)
			}
		}
		return out
	case protocol.BaseCellValueTagText:
		trimmed := strings.TrimSpace(cell.Text)
		if trimmed == "" {
			return []string{}
		}
		if len(trimmed) >= 5 && eqIgnoreASCIICase(trimmed[:5], "data:") {
			return []string{trimmed}
		}
		parts := strings.Split(trimmed, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if t := strings.TrimSpace(p); t != "" {
				out = append(out, t)
			}
		}
		return out
	case protocol.BaseCellValueTagCompare:
		out := make([]string, 0, len(cell.Shots)*2)
		for _, shot := range cell.Shots {
			if shot.Before != nil {
				if t := strings.TrimSpace(*shot.Before); t != "" {
					out = append(out, t)
				}
			}
			if t := strings.TrimSpace(shot.After); t != "" {
				out = append(out, t)
			}
		}
		return out
	default:
		return []string{}
	}
}

// DateBounds parses the days a date cell's text names.
func DateBounds(text string) BaseDateBounds {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return BaseDateBounds{}
	}
	day := func(raw string) *string {
		if d, ok := datePrefix(raw); ok {
			return new(d)
		}
		return nil
	}
	if start, end, ok := splitDateRange(trimmed); ok {
		return BaseDateBounds{
			IsRange: true,
			Start:   day(start),
			End:     day(end),
		}
	}
	return BaseDateBounds{
		IsRange: false,
		Start:   day(trimmed),
		End:     nil,
	}
}

// CardShowsCell returns whether a board or gallery card has anything to draw for the cell:
// not empty, and not an unticked checkbox or an unrated rating.
func CardShowsCell(kind protocol.BaseColumnKind, cell *protocol.BaseCellValue) bool {
	if CellIsEmpty(cell) {
		return false
	}
	switch kind {
	case protocol.BaseColumnKindCheckbox:
		if cell.Tag == protocol.BaseCellValueTagBool {
			return cell.Bool
		}
	case protocol.BaseColumnKindRating:
		if cell.Tag == protocol.BaseCellValueTagNumber {
			return float64(cell.Number) > 0.0
		}
	}
	return true
}

// CellIsEmpty reports whether cell is nil or holds an empty value.
func CellIsEmpty(cell *protocol.BaseCellValue) bool {
	if cell == nil {
		return true
	}
	switch cell.Tag {
	case protocol.BaseCellValueTagText:
		return strings.TrimSpace(cell.Text) == ""
	case protocol.BaseCellValueTagStrings:
		return len(cell.Strings) == 0
	case protocol.BaseCellValueTagDateRange:
		if cell.DateRange == nil {
			return true
		}
		return strings.TrimSpace(cell.DateRange.Start) == "" &&
			(cell.DateRange.End == nil || strings.TrimSpace(*cell.DateRange.End) == "")
	case protocol.BaseCellValueTagIssueRef:
		return strings.TrimSpace(string(cell.IssueId)) == ""
	case protocol.BaseCellValueTagNoteRef:
		return strings.TrimSpace(string(cell.NoteId)) == ""
	case protocol.BaseCellValueTagAgentRef:
		return strings.TrimSpace(cell.AgentId) == ""
	case protocol.BaseCellValueTagCompare:
		return len(cell.Shots) == 0
	case protocol.BaseCellValueTagNumber, protocol.BaseCellValueTagBool,
		protocol.BaseCellValueTagProgress, protocol.BaseCellValueTagAgentRun:
		return false
	default:
		return true
	}
}

// ProjectBaseTimeline projects rows into canonical timeline span ticks and percentage bar positions.
func ProjectBaseTimeline(
	rows []protocol.BaseRow,
	columns []protocol.BaseColumn,
	scale BaseTimelineScale,
) protocol.BaseTimelineSpan {
	var dateCol *protocol.BaseColumn
	for i := range columns {
		if columns[i].Kind == protocol.BaseColumnKindDate {
			dateCol = &columns[i]
			break
		}
	}
	var dateColID *string
	if dateCol != nil {
		dateColID = new(dateCol.ID)
	}

	if len(rows) == 0 {
		return protocol.BaseTimelineSpan{
			DateColumnId: dateColID,
			MinMs:        0,
			MaxMs:        BaseTimelineDayMs * 7,
			Ticks:        []protocol.BaseTimelineTick{},
			Bars:         []protocol.BaseTimelineBar{},
		}
	}

	type rawSpan struct {
		rowID   string
		startMs int64
		endMs   int64
	}
	rawSpans := make([]rawSpan, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		rawDate := ""
		if dateCol != nil && row.Cells != nil {
			if c, ok := row.Cells[dateCol.ID]; ok {
				rawDate = strings.TrimSpace(CellAsText(c))
			}
		}
		var startMs, endMs int64
		var hasStart, hasEnd bool
		if rawDate != "" {
			first, second := rawDate, ""
			if a, b, ok := splitDateRange(rawDate); ok {
				first, second = strings.TrimSpace(a), strings.TrimSpace(b)
			}
			startMs, hasStart = ParseIsoDayMs(first)
			if second == "" {
				endMs, hasEnd = startMs, hasStart
			} else {
				endMs, hasEnd = ParseIsoDayMs(second)
			}
		}
		fallbackStart := baseTimelineFallbackStartMs
		if row.CreatedAt > 0 {
			fallbackStart = row.CreatedAt
		}
		s := fallbackStart
		if hasStart {
			s = startMs
		}
		eBase := s
		if hasEnd {
			eBase = endMs
		}
		e := max(eBase+BaseTimelineDayMs, s+BaseTimelineDayMs)
		rawSpans = append(rawSpans, rawSpan{rowID: row.ID, startMs: s, endMs: e})
	}

	minMs := rawSpans[0].startMs
	rawMax := rawSpans[0].endMs
	for _, sp := range rawSpans[1:] {
		if sp.startMs < minMs {
			minMs = sp.startMs
		}
		if sp.endMs > rawMax {
			rawMax = sp.endMs
		}
	}
	minWindow := BaseTimelineDayMs * 7
	tickCount := 7
	if scale == BaseTimelineScaleMonth {
		minWindow = BaseTimelineDayMs * 28
		tickCount = 4
	}
	spanMs := max(minWindow, rawMax-minMs)
	maxMs := minMs + spanMs

	ticks := make([]protocol.BaseTimelineTick, 0, tickCount)
	for i := 0; i < tickCount; i++ {
		tMs := minMs + int64((float64(spanMs)*float64(i))/float64(tickCount))
		ticks = append(ticks, protocol.BaseTimelineTick{
			Key:     fmt.Sprintf("tick-%d", i),
			Label:   formatShortUTCDate(tMs),
			LeftPct: (float64(i) / float64(tickCount)) * 100.0,
		})
	}

	bars := make([]protocol.BaseTimelineBar, 0, len(rawSpans))
	for _, sp := range rawSpans {
		leftPct := clampFloat((float64(sp.startMs-minMs)/float64(spanMs))*100.0, 0.0, 96.0)
		widthPct := clampFloat((float64(sp.endMs-sp.startMs)/float64(spanMs))*100.0, 4.0, 100.0-leftPct)
		bars = append(bars, protocol.BaseTimelineBar{
			RowId:    sp.rowID,
			StartMs:  sp.startMs,
			EndMs:    sp.endMs,
			LeftPct:  leftPct,
			WidthPct: widthPct,
		})
	}

	return protocol.BaseTimelineSpan{
		DateColumnId: dateColID,
		MinMs:        minMs,
		MaxMs:        maxMs,
		Ticks:        ticks,
		Bars:         bars,
	}
}

// ExtractBaseLinks extracts outgoing note and issue links from structure/base.json:
// row noteId pages, NoteRef / IssueRef / AgentRun.spawnedIssueId cells,
// annotationRef noteIds, and markdown wikilinks inside text/strings cells.
func ExtractBaseLinks(files map[string][]byte) []protocol.NoteLinkRef {
	rawBytes, ok := files[BaseFilePath]
	if !ok || !utf8.Valid(rawBytes) {
		return []protocol.NoteLinkRef{}
	}
	doc, err := ParseBaseDocument(string(rawBytes))
	if err != nil {
		return []protocol.NoteLinkRef{}
	}
	var out []protocol.NoteLinkRef
	pushLink := func(kind protocol.EntityKind, raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed != "" {
			out = append(out, protocol.NoteLinkRef{
				Kind:     kind,
				ID:       trimmed,
				Relation: protocol.RelationKindLink,
			})
		}
	}
	for _, sheet := range doc.Sheets {
		for _, row := range sheet.Rows {
			pushLink(protocol.EntityKindNote, string(row.NoteId))
			if row.AnnotationRef != nil {
				pushLink(protocol.EntityKindNote, string(row.AnnotationRef.NoteId))
			}
			keys := make([]string, 0, len(row.Cells))
			for k := range row.Cells {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				cell := row.Cells[k]
				switch cell.Tag {
				case protocol.BaseCellValueTagNoteRef:
					pushLink(protocol.EntityKindNote, string(cell.NoteId))
				case protocol.BaseCellValueTagIssueRef:
					pushLink(protocol.EntityKindIssue, string(cell.IssueId))
				case protocol.BaseCellValueTagAgentRun:
					if cell.AgentRun != nil && cell.AgentRun.SpawnedIssueId != nil {
						pushLink(protocol.EntityKindIssue, string(*cell.AgentRun.SpawnedIssueId))
					}
				case protocol.BaseCellValueTagText:
					out = append(out, ExtractMarkdownLinks(cell.Text)...)
				case protocol.BaseCellValueTagStrings:
					for _, item := range cell.Strings {
						out = append(out, ExtractMarkdownLinks(item)...)
					}
				}
			}
		}
	}
	return DedupLinks(out)
}

// FormatAgentPrompt renders an Agent Action column's prompt_template against a BaseRow,
// substituting {{column_id}}, {{Column Name}}, and {{row_id}}.
func FormatAgentPrompt(template string, sheet *protocol.BaseSheet, row *protocol.BaseRow) string {
	if row == nil {
		return template
	}
	rendered := strings.ReplaceAll(template, "{{row_id}}", row.ID)
	if sheet == nil {
		return rendered
	}
	for _, col := range sheet.Columns {
		text := ""
		if row.Cells != nil {
			if c, ok := row.Cells[col.ID]; ok {
				text = CellAsText(c)
			}
		}
		rendered = strings.ReplaceAll(rendered, "{{"+col.ID+"}}", text)
		rendered = strings.ReplaceAll(rendered, "{{"+col.Name+"}}", text)
	}
	return rendered
}

// TextCell constructs a BaseCellValue with tag "text".
func TextCell(v string) protocol.BaseCellValue {
	return protocol.BaseCellValue{
		Tag:  protocol.BaseCellValueTagText,
		Text: v,
	}
}

// NumberCell constructs a BaseCellValue with tag "number".
func NumberCell(v float64) protocol.BaseCellValue {
	return protocol.BaseCellValue{
		Tag:    protocol.BaseCellValueTagNumber,
		Number: protocol.JsNumber(v),
	}
}
