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

func findSheetIdx(doc *BaseDocument, sheetID *string) (int, error) {
	if doc == nil || len(doc.Sheets) == 0 {
		if sheetID != nil {
			return -1, noteNotFoundErr(fmt.Sprintf("sheet %s not found", *sheetID))
		}
		return -1, invalidInputErr("base has no sheets", nil)
	}
	if sheetID != nil {
		for i := range doc.Sheets {
			if doc.Sheets[i].ID == *sheetID {
				return i, nil
			}
		}
		return -1, noteNotFoundErr(fmt.Sprintf("sheet %s not found", *sheetID))
	}
	return 0, nil
}

func defaultCellsForColumns(columns []protocol.BaseColumn) map[string]protocol.BaseCellValue {
	cells := make(map[string]protocol.BaseCellValue)
	for _, col := range columns {
		if col.DefaultValue != nil {
			cells[col.ID] = cloneBaseCellValue(*col.DefaultValue)
		}
	}
	return cells
}

// UpsertRow inserts or updates a row in doc and returns (sheetID, rowID, err).
func UpsertRow(
	doc *BaseDocument,
	req protocol.BaseUpsertRowRequest,
	now int64,
	generatedRowID string,
) (string, string, error) {
	sheetIdx, err := findSheetIdx(doc, req.SheetId)
	if err != nil {
		return "", "", err
	}
	sheet := &doc.Sheets[sheetIdx]
	sheetID := sheet.ID

	rowID := generatedRowID
	if req.RowId != nil && strings.TrimSpace(*req.RowId) != "" {
		rowID = *req.RowId
	}

	var target map[string]protocol.BaseCellValue
	for i := range sheet.Rows {
		if sheet.Rows[i].ID == rowID {
			sheet.Rows[i].UpdatedAt = now
			if sheet.Rows[i].Cells == nil {
				sheet.Rows[i].Cells = map[string]protocol.BaseCellValue{}
			}
			target = sheet.Rows[i].Cells
			break
		}
	}
	if target == nil {
		cells := defaultCellsForColumns(sheet.Columns)
		sheet.Rows = append(sheet.Rows, protocol.BaseRow{
			ID:        rowID,
			Cells:     cells,
			NoteId:    "",
			CreatedAt: now,
			UpdatedAt: now,
		})
		target = sheet.Rows[len(sheet.Rows)-1].Cells
	}

	for colID, val := range req.Cells {
		target[colID] = cloneBaseCellValue(val)
	}
	for _, colID := range req.ClearCells {
		delete(target, colID)
	}
	return sheetID, rowID, nil
}

func reorderByID[T any](items *[]T, orderedIDs []string, idOf func(T) string) {
	orig := *items
	byID := make(map[string]T, len(orig))
	origOrder := make([]string, 0, len(orig))
	for _, item := range orig {
		id := idOf(item)
		byID[id] = item
		origOrder = append(origOrder, id)
	}
	next := make([]T, 0, len(orig))
	for _, id := range orderedIDs {
		if item, ok := byID[id]; ok {
			next = append(next, item)
			delete(byID, id)
		}
	}
	for _, id := range origOrder {
		if item, ok := byID[id]; ok {
			next = append(next, item)
			delete(byID, id)
		}
	}
	*items = next
}

// ApplyBaseColumnMutation applies an add/update/upsert/delete/reorder column mutation purely in-memory.
func ApplyBaseColumnMutation(
	doc *BaseDocument,
	req protocol.BaseColumnMutateRequest,
	newID func(prefix string) string,
) (string, error) {
	sheetIdx, err := findSheetIdx(doc, req.SheetId)
	if err != nil {
		return "", err
	}
	sheet := &doc.Sheets[sheetIdx]

	switch req.Op {
	case protocol.BaseMutateOpAdd:
		err = addBaseColumn(sheet, req, newID)
	case protocol.BaseMutateOpUpdate, protocol.BaseMutateOpUpsert:
		err = upsertBaseColumn(sheet, req, newID)
	case protocol.BaseMutateOpDelete:
		err = deleteBaseColumn(sheet, req)
	case protocol.BaseMutateOpReorder:
		err = reorderBaseColumns(sheet, req)
	default:
		err = invalidInputErr(fmt.Sprintf("unknown base mutate op '%s'", req.Op), nil)
	}
	if err != nil {
		return "", err
	}
	return sheet.ID, nil
}

func findBaseColumnIndex(columns []protocol.BaseColumn, id string) int {
	for i := range columns {
		if columns[i].ID == id {
			return i
		}
	}
	return -1
}

func clearPrimaryColumnFlags(columns []protocol.BaseColumn) {
	for i := range columns {
		columns[i].IsPrimary = nil
	}
}

func addBaseColumn(sheet *protocol.BaseSheet, req protocol.BaseColumnMutateRequest, newID func(string) string) error {
	if req.Column == nil {
		return noteRefusedErr("column is required for add")
	}
	col := cloneBaseColumn(*req.Column)
	if strings.TrimSpace(col.ID) == "" {
		col.ID = newID("col")
	}
	if strings.TrimSpace(col.Name) == "" {
		return noteRefusedErr("column name cannot be empty")
	}
	if findBaseColumnIndex(sheet.Columns, col.ID) >= 0 {
		return noteRefusedErr(fmt.Sprintf("column '%s' already exists", col.ID))
	}
	if col.IsPrimary != nil && *col.IsPrimary {
		clearPrimaryColumnFlags(sheet.Columns)
	}
	sheet.Columns = append(sheet.Columns, col)
	EnsurePrimaryColumn(sheet)
	return nil
}

func upsertBaseColumn(sheet *protocol.BaseSheet, req protocol.BaseColumnMutateRequest, newID func(string) string) error {
	if req.Column == nil {
		return noteRefusedErr("column is required for update")
	}
	col := cloneBaseColumn(*req.Column)
	targetID := col.ID
	if req.ColumnId != nil && strings.TrimSpace(*req.ColumnId) != "" {
		targetID = strings.TrimSpace(*req.ColumnId)
	}
	if targetID == "" {
		if req.Op != protocol.BaseMutateOpUpsert {
			return noteRefusedErr("columnId is required for update")
		}
		col.ID = newID("col")
		sheet.Columns = append(sheet.Columns, col)
		EnsurePrimaryColumn(sheet)
		return nil
	}
	col.ID = targetID
	if strings.TrimSpace(col.Name) == "" {
		return noteRefusedErr("column name cannot be empty")
	}
	if col.IsPrimary != nil && *col.IsPrimary {
		clearPrimaryColumnFlags(sheet.Columns)
	}
	if idx := findBaseColumnIndex(sheet.Columns, targetID); idx >= 0 {
		sheet.Columns[idx] = col
	} else if req.Op == protocol.BaseMutateOpUpsert {
		sheet.Columns = append(sheet.Columns, col)
	} else {
		return noteRefusedErr(fmt.Sprintf("column '%s' not found", targetID))
	}
	EnsurePrimaryColumn(sheet)
	return nil
}

func deleteBaseColumn(sheet *protocol.BaseSheet, req protocol.BaseColumnMutateRequest) error {
	targetID := resolveDeleteColumnID(req)
	if targetID == "" {
		return noteRefusedErr("columnId is required for delete")
	}
	EnsurePrimaryColumn(sheet)
	idx := findBaseColumnIndex(sheet.Columns, targetID)
	if idx < 0 {
		return noteRefusedErr(fmt.Sprintf("column '%s' not found", targetID))
	}
	if sheet.Columns[idx].IsPrimary != nil && *sheet.Columns[idx].IsPrimary {
		return noteRefusedErr("cannot delete primary column")
	}
	sheet.Columns = append(sheet.Columns[:idx], sheet.Columns[idx+1:]...)
	for i := range sheet.Rows {
		delete(sheet.Rows[i].Cells, targetID)
	}
	pruneDeletedColumnFromViews(sheet.Views, targetID)
	return nil
}

func resolveDeleteColumnID(req protocol.BaseColumnMutateRequest) string {
	if req.ColumnId != nil && strings.TrimSpace(*req.ColumnId) != "" {
		return strings.TrimSpace(*req.ColumnId)
	}
	if req.Column != nil && strings.TrimSpace(req.Column.ID) != "" {
		return strings.TrimSpace(req.Column.ID)
	}
	return ""
}

func pruneDeletedColumnFromViews(views []protocol.BaseViewConfig, targetID string) {
	for i := range views {
		v := &views[i]
		filterOutStringSlice(v.HiddenColumns, targetID)
		filterOutStringSlice(v.ColumnOrder, targetID)
		filterOutByColumnID(v.Filters, targetID, func(f protocol.BaseFilterRule) string { return f.ColumnId })
		filterOutByColumnID(v.Sorts, targetID, func(s protocol.BaseSortRule) string { return s.ColumnId })
		filterOutByColumnID(v.Summaries, targetID, func(s protocol.BaseSummaryConfig) string { return s.ColumnId })
		if v.GroupBy != nil && *v.GroupBy == targetID {
			v.GroupBy = nil
		}
	}
}

func filterOutStringSlice(ptr *[]string, target string) {
	if ptr == nil {
		return
	}
	kept := make([]string, 0, len(*ptr))
	for _, id := range *ptr {
		if id != target {
			kept = append(kept, id)
		}
	}
	*ptr = kept
}

func filterOutByColumnID[T any](ptr *[]T, targetID string, getColID func(T) string) {
	if ptr == nil {
		return
	}
	kept := make([]T, 0, len(*ptr))
	for _, item := range *ptr {
		if getColID(item) != targetID {
			kept = append(kept, item)
		}
	}
	*ptr = kept
}

func reorderBaseColumns(sheet *protocol.BaseSheet, req protocol.BaseColumnMutateRequest) error {
	if req.ColumnIds == nil {
		return noteRefusedErr("columnIds is required for reorder")
	}
	orderedIDs := *req.ColumnIds
	reorderByID(&sheet.Columns, orderedIDs, func(c protocol.BaseColumn) string { return c.ID })
	for i := range sheet.Views {
		if sheet.Views[i].ColumnOrder != nil {
			cp := append([]string(nil), orderedIDs...)
			sheet.Views[i].ColumnOrder = &cp
		}
	}
	return nil
}

// ApplyBaseViewMutation applies an add/update/upsert/delete/reorder view and decoration mutation purely in-memory.
func ApplyBaseViewMutation(
	doc *BaseDocument,
	req protocol.BaseViewMutateRequest,
	newID func(prefix string) string,
) (string, *string, error) {
	sheetIdx, err := findSheetIdx(doc, req.SheetId)
	if err != nil {
		return "", nil, err
	}
	sheet := &doc.Sheets[sheetIdx]
	sheetID := sheet.ID

	if req.SheetDecoration != nil {
		dec := *req.SheetDecoration
		sheet.Decoration = &dec
	}

	var targetViewID *string
	switch req.Op {
	case protocol.BaseMutateOpAdd:
		if req.View == nil {
			return "", nil, noteRefusedErr("view is required for add")
		}
		view := *req.View
		if strings.TrimSpace(view.ID) == "" {
			view.ID = newID("view")
		}
		if strings.TrimSpace(view.Name) == "" {
			view.Name = string(view.Kind)
		}
		for _, v := range sheet.Views {
			if v.ID == view.ID {
				return "", nil, noteRefusedErr(fmt.Sprintf("view '%s' already exists", view.ID))
			}
		}
		targetViewID = new(view.ID)
		sheet.Views = append(sheet.Views, view)

	case protocol.BaseMutateOpUpdate, protocol.BaseMutateOpUpsert:
		if req.View != nil {
			view := *req.View
			vid := view.ID
			if req.ViewId != nil && strings.TrimSpace(*req.ViewId) != "" {
				vid = strings.TrimSpace(*req.ViewId)
			}
			if vid == "" {
				vid = newID("view")
			}
			view.ID = vid
			updated := false
			for i := range sheet.Views {
				if sheet.Views[i].ID == vid {
					sheet.Views[i] = view
					updated = true
					break
				}
			}
			if !updated {
				if req.Op == protocol.BaseMutateOpUpsert {
					sheet.Views = append(sheet.Views, view)
				} else {
					return "", nil, noteRefusedErr(fmt.Sprintf("view '%s' not found", vid))
				}
			}
			targetViewID = new(vid)
		} else if req.SheetDecoration == nil {
			return "", nil, noteRefusedErr("view or sheetDecoration is required for update")
		}

	case protocol.BaseMutateOpDelete:
		vid := ""
		if req.ViewId != nil && strings.TrimSpace(*req.ViewId) != "" {
			vid = strings.TrimSpace(*req.ViewId)
		} else if req.View != nil && strings.TrimSpace(req.View.ID) != "" {
			vid = strings.TrimSpace(req.View.ID)
		}
		if vid == "" {
			return "", nil, noteRefusedErr("viewId is required for delete")
		}
		if len(sheet.Views) <= 1 {
			return "", nil, noteRefusedErr("cannot delete the last remaining view")
		}
		beforeLen := len(sheet.Views)
		kept := make([]protocol.BaseViewConfig, 0, len(sheet.Views))
		for _, v := range sheet.Views {
			if v.ID != vid {
				kept = append(kept, v)
			}
		}
		if len(kept) == beforeLen {
			return "", nil, noteRefusedErr(fmt.Sprintf("view '%s' not found", vid))
		}
		sheet.Views = kept
		if len(sheet.Views) > 0 {
			targetViewID = new(sheet.Views[0].ID)
		}

	case protocol.BaseMutateOpReorder:
		if req.View != nil {
			for idx := range sheet.Views {
				if sheet.Views[idx].ID == req.View.ID {
					item := sheet.Views[idx]
					sheet.Views = append(sheet.Views[:idx], sheet.Views[idx+1:]...)
					sheet.Views = append([]protocol.BaseViewConfig{item}, sheet.Views...)
					targetViewID = new(req.View.ID)
					break
				}
			}
		}

	default:
		return "", nil, invalidInputErr(fmt.Sprintf("unknown base mutate op '%s'", req.Op), nil)
	}
	return sheetID, targetViewID, nil
}

// ApplyBaseRowMutation applies an add/update/upsert/delete/reorder row batch mutation purely in-memory,
// validating cell constraints and returning (sheetID, touchedRowIDs, deletedDocNoteIDs, err).
func ApplyBaseRowMutation(
	doc *BaseDocument,
	req protocol.BaseRowMutateRequest,
	now int64,
	newID func(prefix string) string,
) (string, []string, []protocol.NoteId, error) {
	sheetIdx, err := findSheetIdx(doc, req.SheetId)
	if err != nil {
		return "", nil, nil, err
	}
	sheet := &doc.Sheets[sheetIdx]
	sheetID := sheet.ID
	EnsurePrimaryColumn(sheet)

	switch req.Op {
	case protocol.BaseMutateOpAdd, protocol.BaseMutateOpUpdate, protocol.BaseMutateOpUpsert:
		touched, err := upsertBaseRows(sheet, req.Op, req.Rows, now, newID)
		if err != nil {
			return "", nil, nil, err
		}
		return sheetID, touched, nil, nil
	case protocol.BaseMutateOpDelete:
		deleted, err := deleteBaseRows(sheet, req.RowIds)
		if err != nil {
			return "", nil, nil, err
		}
		return sheetID, nil, deleted, nil
	case protocol.BaseMutateOpReorder:
		if req.RowIds == nil {
			return "", nil, nil, noteRefusedErr("rowIds is required for reorder")
		}
		reorderByID(&sheet.Rows, *req.RowIds, func(r protocol.BaseRow) string { return r.ID })
		return sheetID, nil, nil, nil
	default:
		return "", nil, nil, invalidInputErr(fmt.Sprintf("unknown base mutate op '%s'", req.Op), nil)
	}
}

func upsertBaseRows(
	sheet *protocol.BaseSheet,
	op protocol.BaseMutateOp,
	rows *[]protocol.BaseRowMutateItem,
	now int64,
	newID func(string) string,
) ([]string, error) {
	if rows == nil {
		return nil, noteRefusedErr("rows is required for add/update/upsert")
	}
	touched := make([]string, 0, len(*rows))
	for _, item := range *rows {
		id, err := upsertSingleBaseRow(sheet, op, item, now, newID)
		if err != nil {
			return nil, err
		}
		touched = append(touched, id)
	}
	return touched, nil
}

func upsertSingleBaseRow(
	sheet *protocol.BaseSheet,
	op protocol.BaseMutateOp,
	item protocol.BaseRowMutateItem,
	now int64,
	newID func(string) string,
) (string, error) {
	trimmedID := ""
	if item.RowId != nil {
		trimmedID = strings.TrimSpace(*item.RowId)
	}
	existingIdx := -1
	if trimmedID != "" {
		existingIdx = findBaseRowIndex(sheet.Rows, trimmedID)
	}
	if op == protocol.BaseMutateOpUpdate && existingIdx < 0 {
		return "", noteRefusedErr(fmt.Sprintf("row '%s' not found", trimmedID))
	}

	merged := mergeBaseRowCells(sheet, existingIdx, item)
	effRowID := trimmedID
	if effRowID == "" {
		effRowID = newID("row")
	}
	var checkRowID *string
	if existingIdx >= 0 {
		checkRowID = new(effRowID)
	}
	if errs := ValidateRowCells(sheet, checkRowID, merged, sheet.Rows); len(errs) > 0 {
		return "", noteRefusedErr(fmt.Sprintf("Base schema validation failed: %s", FormatValidationErrors(errs)))
	}

	if existingIdx >= 0 {
		sheet.Rows[existingIdx].Cells = merged
		sheet.Rows[existingIdx].UpdatedAt = now
		return sheet.Rows[existingIdx].ID, nil
	}
	sheet.Rows = append(sheet.Rows, protocol.BaseRow{
		ID:        effRowID,
		Cells:     merged,
		NoteId:    "",
		CreatedAt: now,
		UpdatedAt: now,
	})
	return effRowID, nil
}

func findBaseRowIndex(rows []protocol.BaseRow, rowID string) int {
	for i := range rows {
		if rows[i].ID == rowID {
			return i
		}
	}
	return -1
}

func mergeBaseRowCells(sheet *protocol.BaseSheet, existingIdx int, item protocol.BaseRowMutateItem) map[string]protocol.BaseCellValue {
	var merged map[string]protocol.BaseCellValue
	if existingIdx >= 0 {
		existing := sheet.Rows[existingIdx].Cells
		merged = make(map[string]protocol.BaseCellValue, len(existing)+len(item.Cells))
		for k, v := range existing {
			merged[k] = cloneBaseCellValue(v)
		}
	} else {
		merged = defaultCellsForColumns(sheet.Columns)
	}
	for k, v := range item.Cells {
		merged[k] = cloneBaseCellValue(v)
	}
	if item.CoverAssetPath != nil {
		if coverPath := strings.TrimSpace(*item.CoverAssetPath); coverPath != "" {
			if coverCol := resolveBaseCoverColumnID(sheet.Columns, item.CoverColumnId); coverCol != "" {
				merged[coverCol] = TextCell(coverPath)
			}
		}
	}
	return merged
}

func resolveBaseCoverColumnID(columns []protocol.BaseColumn, preferred *string) string {
	if preferred != nil && findBaseColumnIndex(columns, *preferred) >= 0 {
		return *preferred
	}
	for _, c := range columns {
		if c.Kind == protocol.BaseColumnKindMedia {
			return c.ID
		}
	}
	return ""
}

func deleteBaseRows(sheet *protocol.BaseSheet, rowIDs *[]string) ([]protocol.NoteId, error) {
	if rowIDs == nil {
		return nil, noteRefusedErr("rowIds is required for delete")
	}
	delSet := make(map[string]struct{}, len(*rowIDs))
	for _, id := range *rowIDs {
		delSet[id] = struct{}{}
	}
	var deletedDocIDs []protocol.NoteId
	kept := make([]protocol.BaseRow, 0, len(sheet.Rows))
	for _, row := range sheet.Rows {
		if _, del := delSet[row.ID]; del {
			if strings.TrimSpace(string(row.NoteId)) != "" {
				deletedDocIDs = append(deletedDocIDs, row.NoteId)
			}
		} else {
			kept = append(kept, row)
		}
	}
	sheet.Rows = kept
	return deletedDocIDs, nil
}
