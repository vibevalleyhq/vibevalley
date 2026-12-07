package note

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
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

// BaseValidationError is a structured field-level validation diagnostic returned when
// row cells violate column schema or constraints.
type BaseValidationError struct {
	ColumnID      string   `json:"columnId"`
	ColumnName    string   `json:"columnName"`
	Message       string   `json:"message"`
	AllowedValues []string `json:"allowedValues,omitempty"`
}

func (e BaseValidationError) Error() string {
	base := fmt.Sprintf("[%s (%s)]: %s", e.ColumnID, e.ColumnName, e.Message)
	if len(e.AllowedValues) > 0 {
		return fmt.Sprintf("%s (allowed: %s)", base, strings.Join(e.AllowedValues, ", "))
	}
	return base
}

func (e BaseValidationError) Unwrap() error {
	return invalidInputErr(e.Error(), nil)
}

// ToApiError converts a BaseValidationError into a protocol.ApiError with BizCodeInvalidInput.
func (e BaseValidationError) ToApiError() *protocol.ApiError {
	return protocol.NewApiError(protocol.BizCodeInvalidInput, e.Error())
}

// FormatValidationErrors formats a slice of BaseValidationError into a single semicolon-delimited string.
func FormatValidationErrors(errs []BaseValidationError) string {
	parts := make([]string, len(errs))
	for i, e := range errs {
		parts[i] = e.Error()
	}
	return strings.Join(parts, "; ")
}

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
			sheet.Columns[i].IsPrimary = boolPtr(true)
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

func cellTagName(cell protocol.BaseCellValue) string {
	return string(cell.Tag)
}

func isCompatibleCell(kind protocol.BaseColumnKind, cell protocol.BaseCellValue) bool {
	switch kind {
	case protocol.BaseColumnKindText, protocol.BaseColumnKindSelect, protocol.BaseColumnKindUrl:
		return cell.Tag == protocol.BaseCellValueTagText
	case protocol.BaseColumnKindNumber, protocol.BaseColumnKindRating:
		return cell.Tag == protocol.BaseCellValueTagNumber
	case protocol.BaseColumnKindMultiSelect:
		return cell.Tag == protocol.BaseCellValueTagStrings
	case protocol.BaseColumnKindDate:
		return cell.Tag == protocol.BaseCellValueTagText || cell.Tag == protocol.BaseCellValueTagDateRange
	case protocol.BaseColumnKindCheckbox:
		return cell.Tag == protocol.BaseCellValueTagBool
	case protocol.BaseColumnKindMedia:
		return cell.Tag == protocol.BaseCellValueTagText || cell.Tag == protocol.BaseCellValueTagStrings
	case protocol.BaseColumnKindIssueRef:
		return cell.Tag == protocol.BaseCellValueTagIssueRef
	case protocol.BaseColumnKindAgentRef:
		return cell.Tag == protocol.BaseCellValueTagAgentRef
	case protocol.BaseColumnKindAgentAction:
		return cell.Tag == protocol.BaseCellValueTagAgentRun
	case protocol.BaseColumnKindNoteRef:
		return cell.Tag == protocol.BaseCellValueTagNoteRef
	case protocol.BaseColumnKindProgress:
		return cell.Tag == protocol.BaseCellValueTagProgress || cell.Tag == protocol.BaseCellValueTagNumber
	case protocol.BaseColumnKindCompare:
		return cell.Tag == protocol.BaseCellValueTagCompare
	case protocol.BaseColumnKindFormula:
		return true
	default:
		return false
	}
}

func parseIsoYMD(raw string) (string, int64, int64, int64, bool) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < 10 {
		return "", 0, 0, 0, false
	}
	day := trimmed[:10]
	if !(isASCIIDigit(day[0]) && isASCIIDigit(day[1]) && isASCIIDigit(day[2]) && isASCIIDigit(day[3]) &&
		day[4] == '-' &&
		isASCIIDigit(day[5]) && isASCIIDigit(day[6]) &&
		day[7] == '-' &&
		isASCIIDigit(day[8]) && isASCIIDigit(day[9])) {
		return "", 0, 0, 0, false
	}
	y, err1 := strconv.ParseInt(day[0:4], 10, 64)
	m, err2 := strconv.ParseInt(day[5:7], 10, 64)
	d, err3 := strconv.ParseInt(day[8:10], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return "", 0, 0, 0, false
	}
	if m < 1 || m > 12 || d < 1 || d > 31 {
		return "", 0, 0, 0, false
	}
	return day, y, m, d, true
}

func datePrefix(raw string) (string, bool) {
	day, _, _, _, ok := parseIsoYMD(raw)
	return day, ok
}

func splitDateRange(text string) (string, string, bool) {
	for _, sep := range protocol.BaseDateRangeSeparators {
		if a, b, ok := strings.Cut(text, sep); ok {
			return a, b, true
		}
	}
	return "", "", false
}

func validateDateRange(start string, end *string) (*string, *string, error) {
	s := strings.TrimSpace(start)
	if s != "" {
		if _, ok := datePrefix(s); !ok {
			return nil, nil, invalidInputErr(fmt.Sprintf("invalid ISO date '%s'", s), nil)
		}
	}
	if end != nil {
		e := strings.TrimSpace(*end)
		if e != "" {
			if _, ok := datePrefix(e); !ok {
				return nil, nil, invalidInputErr(fmt.Sprintf("invalid ISO end date '%s'", e), nil)
			}
			if s != "" && e < s {
				return nil, nil, invalidInputErr(fmt.Sprintf("date range end '%s' is before start '%s'", e, s), nil)
			}
			var sPtr *string
			if s != "" {
				sPtr = strPtr(s)
			}
			return sPtr, strPtr(e), nil
		}
	}
	var sPtr *string
	if s != "" {
		sPtr = strPtr(s)
	}
	return sPtr, nil, nil
}

func parseDateBounds(cell protocol.BaseCellValue) (*string, *string, error) {
	switch cell.Tag {
	case protocol.BaseCellValueTagDateRange:
		if cell.DateRange == nil {
			return nil, nil, nil
		}
		return validateDateRange(cell.DateRange.Start, cell.DateRange.End)
	case protocol.BaseCellValueTagText:
		t := strings.TrimSpace(cell.Text)
		if t == "" {
			return nil, nil, nil
		}
		if a, b, ok := splitDateRange(t); ok {
			return validateDateRange(a, strPtr(b))
		}
		if _, ok := datePrefix(t); !ok {
			return nil, nil, invalidInputErr(fmt.Sprintf("invalid ISO date '%s' (expected YYYY-MM-DD)", t), nil)
		}
		return strPtr(t), nil, nil
	default:
		return nil, nil, invalidInputErr("expected date text or dateRange", nil)
	}
}

// RatingRange returns a rating column's range of stars: ratingMax, else max, else 5; from min, else 0.
func RatingRange(constraints *protocol.BaseColumnConstraints) protocol.BaseRatingRange {
	maxVal := 5.0
	minVal := 0.0
	if constraints != nil {
		if constraints.RatingMax != nil {
			maxVal = float64(*constraints.RatingMax)
		} else if constraints.Max != nil {
			maxVal = float64(*constraints.Max)
		}
		if constraints.Min != nil {
			minVal = float64(*constraints.Min)
		}
	}
	return protocol.BaseRatingRange{
		Min: protocol.JsNumber(minVal),
		Max: protocol.JsNumber(maxVal),
	}
}

type colValidator struct {
	col    *protocol.BaseColumn
	errors *[]BaseValidationError
}

func (v *colValidator) err(msg string) {
	v.errAllowed(msg, nil)
}

func (v *colValidator) errAllowed(msg string, allowed []string) {
	*v.errors = append(*v.errors, BaseValidationError{
		ColumnID:      v.col.ID,
		ColumnName:    v.col.Name,
		Message:       msg,
		AllowedValues: allowed,
	})
}

func (v *colValidator) strictOptions() ([]protocol.BaseSelectOption, bool) {
	if v.col.Options == nil || len(*v.col.Options) == 0 {
		return nil, false
	}
	allowCreate := v.col.Constraints != nil && v.col.Constraints.AllowCreateOption != nil && *v.col.Constraints.AllowCreateOption
	strict := !allowCreate
	if v.col.Constraints != nil && v.col.Constraints.StrictOptions != nil {
		strict = *v.col.Constraints.StrictOptions
	}
	if !strict {
		return nil, false
	}
	return *v.col.Options, true
}

func optionValues(opts []protocol.BaseSelectOption) []string {
	allowed := make([]string, len(opts))
	for i, o := range opts {
		allowed[i] = o.Value
	}
	return allowed
}

func hasOptionValue(opts []protocol.BaseSelectOption, val string) bool {
	for _, o := range opts {
		if o.Value == val {
			return true
		}
	}
	return false
}

// ValidateRowCells validates a complete or merged row cells map against sheet.Columns constraints
// and uniqueness across existingRows. Returns nil when valid.
func ValidateRowCells(
	sheet *protocol.BaseSheet,
	rowID *string,
	cells map[string]protocol.BaseCellValue,
	existingRows []protocol.BaseRow,
) []BaseValidationError {
	if sheet == nil {
		return nil
	}
	var errs []BaseValidationError
	colsByID := make(map[string]*protocol.BaseColumn, len(sheet.Columns))
	for i := range sheet.Columns {
		colsByID[sheet.Columns[i].ID] = &sheet.Columns[i]
	}

	cellKeys := make([]string, 0, len(cells))
	for k := range cells {
		cellKeys = append(cellKeys, k)
	}
	sort.Strings(cellKeys)
	for _, colID := range cellKeys {
		if _, ok := colsByID[colID]; !ok {
			errs = append(errs, BaseValidationError{
				ColumnID:   colID,
				ColumnName: colID,
				Message:    fmt.Sprintf("unknown column '%s'", colID),
			})
		}
	}

	for i := range sheet.Columns {
		col := &sheet.Columns[i]
		if col.Kind == protocol.BaseColumnKindFormula {
			continue
		}
		val, hasCell := cells[col.ID]
		var cellPtr *protocol.BaseCellValue
		if hasCell {
			cellPtr = &val
		}
		constraints := col.Constraints
		v := colValidator{col: col, errors: &errs}

		if constraints != nil && constraints.Required != nil && *constraints.Required && CellIsEmpty(cellPtr) {
			v.err("field is required")
			continue
		}
		if !hasCell {
			continue
		}
		if !isCompatibleCell(col.Kind, val) {
			v.err(fmt.Sprintf("cell tag '%s' is incompatible with column kind '%s'", cellTagName(val), col.Kind))
			continue
		}
		if constraints != nil && constraints.Unique != nil && *constraints.Unique && !CellIsEmpty(cellPtr) {
			needle := asciiLower(strings.TrimSpace(CellAsText(val)))
			dup := false
			for _, other := range existingRows {
				if rowID != nil && other.ID == *rowID {
					continue
				}
				if otherCell, ok := other.Cells[col.ID]; ok {
					if asciiLower(strings.TrimSpace(CellAsText(otherCell))) == needle {
						dup = true
						break
					}
				}
			}
			if dup {
				v.err(fmt.Sprintf("value '%s' must be unique", strings.TrimSpace(CellAsText(val))))
			}
		}

		switch col.Kind {
		case protocol.BaseColumnKindSelect:
			if val.Tag == protocol.BaseCellValueTagText {
				trimmed := strings.TrimSpace(val.Text)
				if trimmed != "" {
					if opts, strict := v.strictOptions(); strict && !hasOptionValue(opts, trimmed) {
						v.errAllowed(fmt.Sprintf("option '%s' is not in allowed options", trimmed), optionValues(opts))
					}
				}
			}
		case protocol.BaseColumnKindMultiSelect:
			if val.Tag == protocol.BaseCellValueTagStrings {
				if constraints != nil && constraints.MaxSelected != nil && len(val.Strings) > int(*constraints.MaxSelected) {
					v.err(fmt.Sprintf("selected %d options, max allowed is %d", len(val.Strings), *constraints.MaxSelected))
				}
				if opts, strict := v.strictOptions(); strict {
					var bad []string
					for _, item := range val.Strings {
						trimmed := strings.TrimSpace(item)
						if trimmed != "" && !hasOptionValue(opts, trimmed) {
							bad = append(bad, item)
						}
					}
					if len(bad) > 0 {
						v.errAllowed(fmt.Sprintf("invalid multiSelect option(s): %s", strings.Join(bad, ", ")), optionValues(opts))
					}
				}
			}
		case protocol.BaseColumnKindNumber:
			if val.Tag == protocol.BaseCellValueTagNumber {
				n := float64(val.Number)
				if !isFinite(n) {
					v.err("number must be finite")
				} else if constraints != nil {
					if constraints.Min != nil && n < float64(*constraints.Min) {
						v.err(fmt.Sprintf("value %v is below minimum %v", n, float64(*constraints.Min)))
					}
					if constraints.Max != nil && n > float64(*constraints.Max) {
						v.err(fmt.Sprintf("value %v exceeds maximum %v", n, float64(*constraints.Max)))
					}
					if constraints.Precision != nil {
						prec := *constraints.Precision
						exp := prec
						if exp > 10 {
							exp = 10
						}
						scaled := n * math.Pow10(int(exp))
						if math.Abs(scaled-math.Round(scaled)) > 1e-6 {
							v.err(fmt.Sprintf("value %v exceeds %d decimal places", n, prec))
						}
					}
				}
			}
		case protocol.BaseColumnKindRating:
			if val.Tag == protocol.BaseCellValueTagNumber {
				n := float64(val.Number)
				rr := RatingRange(constraints)
				minStars, maxStars := float64(rr.Min), float64(rr.Max)
				if !isFinite(n) || n < minStars || n > maxStars {
					v.err(fmt.Sprintf("rating %v must be between %v and %v", n, minStars, maxStars))
				}
			}
		case protocol.BaseColumnKindProgress:
			switch val.Tag {
			case protocol.BaseCellValueTagProgress:
				if val.Progress != nil {
					cur := float64(val.Progress.Current)
					if !isFinite(cur) || cur < 0.0 {
						v.err("progress current value must be >= 0")
					} else if val.Progress.Total != nil {
						tot := float64(*val.Progress.Total)
						if !isFinite(tot) || tot <= 0.0 || cur > tot {
							v.err(fmt.Sprintf("progress %v / %v is out of bounds", cur, tot))
						}
					} else if cur > 100.0 {
						v.err(fmt.Sprintf("percentage progress %v cannot exceed 100", cur))
					}
				}
			case protocol.BaseCellValueTagNumber:
				n := float64(val.Number)
				if !isFinite(n) || n < 0.0 || n > 100.0 {
					v.err(fmt.Sprintf("progress %v must be between 0 and 100", n))
				}
			}
		case protocol.BaseColumnKindText, protocol.BaseColumnKindUrl:
			if val.Tag == protocol.BaseCellValueTagText {
				charLen := utf8.RuneCountInString(val.Text)
				if constraints != nil {
					if constraints.MinLen != nil && val.Text != "" && charLen < int(*constraints.MinLen) {
						v.err(fmt.Sprintf("length %d is shorter than minimum %d", charLen, *constraints.MinLen))
					}
					if constraints.MaxLen != nil && charLen > int(*constraints.MaxLen) {
						v.err(fmt.Sprintf("length %d exceeds maximum %d", charLen, *constraints.MaxLen))
					}
					if constraints.Pattern != nil && strings.TrimSpace(*constraints.Pattern) != "" && val.Text != "" {
						pat := *constraints.Pattern
						re, err := regexp.Compile(pat)
						if err != nil {
							v.err(fmt.Sprintf("invalid column regex pattern '%s': %v", pat, err))
						} else if !re.MatchString(val.Text) {
							v.err(fmt.Sprintf("value does not match pattern '%s'", pat))
						}
					}
				}
				if col.Kind == protocol.BaseColumnKindUrl {
					trimmed := strings.TrimSpace(val.Text)
					if trimmed != "" {
						parsed, err := url.Parse(trimmed)
						if err != nil || parsed.Scheme == "" {
							msg := "relative URL without a base"
							if err != nil {
								msg = err.Error()
							}
							v.err(fmt.Sprintf("invalid URL: %s", msg))
						} else if parsed.Scheme != "http" && parsed.Scheme != "https" {
							v.err(fmt.Sprintf("URL scheme '%s' is not allowed (use http or https)", parsed.Scheme))
						} else if parsed.Host == "" {
							v.err("invalid URL: empty host")
						}
					}
				}
			}
		case protocol.BaseColumnKindDate:
			start, end, err := parseDateBounds(val)
			if err != nil {
				v.err(err.Error())
			} else if constraints != nil {
				if constraints.MinDate != nil {
					if minD, ok := datePrefix(*constraints.MinDate); ok && start != nil {
						if s, ok := datePrefix(*start); ok && s < minD {
							v.err(fmt.Sprintf("date %s is before minimum %s", s, minD))
						}
					}
				}
				if constraints.MaxDate != nil {
					if maxD, ok := datePrefix(*constraints.MaxDate); ok {
						bound := end
						if bound == nil {
							bound = start
						}
						if bound != nil {
							if d, ok := datePrefix(*bound); ok && d > maxD {
								v.err(fmt.Sprintf("date %s exceeds maximum %s", d, maxD))
							}
						}
					}
				}
			}
		}
	}

	if len(errs) == 0 {
		return nil
	}
	return errs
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
func DateBounds(text string) protocol.BaseDateBounds {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return protocol.BaseDateBounds{}
	}
	day := func(raw string) *string {
		if d, ok := datePrefix(raw); ok {
			return strPtr(d)
		}
		return nil
	}
	if start, end, ok := splitDateRange(trimmed); ok {
		return protocol.BaseDateBounds{
			IsRange: true,
			Start:   day(start),
			End:     day(end),
		}
	}
	return protocol.BaseDateBounds{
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

func matchesFilter(row *protocol.BaseRow, rule *protocol.BaseFilterRule) bool {
	var cellPtr *protocol.BaseCellValue
	if row.Cells != nil {
		if c, ok := row.Cells[rule.ColumnId]; ok {
			cellPtr = &c
		}
	}
	needle := ""
	if rule.Value != nil {
		needle = *rule.Value
	}
	text := ""
	if cellPtr != nil {
		text = CellAsText(*cellPtr)
	}
	dateLHS := func() string {
		if cellPtr != nil && cellPtr.Tag == protocol.BaseCellValueTagDateRange && cellPtr.DateRange != nil {
			return strings.TrimSpace(cellPtr.DateRange.Start)
		}
		return strings.TrimSpace(text)
	}

	switch rule.Op {
	case protocol.BaseFilterOpEmpty:
		return CellIsEmpty(cellPtr)
	case protocol.BaseFilterOpNotEmpty:
		return !CellIsEmpty(cellPtr)
	case protocol.BaseFilterOpEq, protocol.BaseFilterOpNeq:
		eq := false
		if cellPtr != nil && cellPtr.Tag == protocol.BaseCellValueTagStrings {
			if eqIgnoreASCIICase(text, needle) {
				eq = true
			} else {
				trimmedNeedle := strings.TrimSpace(needle)
				for _, item := range cellPtr.Strings {
					if eqIgnoreASCIICase(strings.TrimSpace(item), trimmedNeedle) {
						eq = true
						break
					}
				}
			}
		} else {
			eq = eqIgnoreASCIICase(text, needle)
		}
		return (rule.Op == protocol.BaseFilterOpEq) == eq
	case protocol.BaseFilterOpContains, protocol.BaseFilterOpNotContains:
		hit := strings.Contains(asciiLower(text), asciiLower(needle))
		return (rule.Op == protocol.BaseFilterOpContains) == hit
	case protocol.BaseFilterOpStartsWith:
		return strings.HasPrefix(asciiLower(text), asciiLower(needle))
	case protocol.BaseFilterOpGt, protocol.BaseFilterOpGte, protocol.BaseFilterOpLt, protocol.BaseFilterOpLte:
		if cellPtr == nil {
			return false
		}
		a, okA := CellAsNumber(*cellPtr)
		b, errB := strconv.ParseFloat(strings.TrimSpace(needle), 64)
		if !okA || errB != nil {
			return false
		}
		switch rule.Op {
		case protocol.BaseFilterOpGt:
			return a > b
		case protocol.BaseFilterOpGte:
			return a >= b
		case protocol.BaseFilterOpLt:
			return a < b
		case protocol.BaseFilterOpLte:
			return a <= b
		default:
			return false
		}
	case protocol.BaseFilterOpIsAnyOf, protocol.BaseFilterOpIsNoneOf:
		var candidates []string
		if rule.Values != nil {
			candidates = *rule.Values
		}
		hit := false
		if cellPtr != nil && cellPtr.Tag == protocol.BaseCellValueTagStrings {
			for _, item := range cellPtr.Strings {
				ti := strings.TrimSpace(item)
				for _, cand := range candidates {
					if eqIgnoreASCIICase(strings.TrimSpace(cand), ti) {
						hit = true
						break
					}
				}
				if hit {
					break
				}
			}
		} else {
			trimmed := strings.TrimSpace(text)
			if trimmed != "" {
				for _, cand := range candidates {
					if eqIgnoreASCIICase(strings.TrimSpace(cand), trimmed) {
						hit = true
						break
					}
				}
			}
		}
		return (rule.Op == protocol.BaseFilterOpIsAnyOf) == hit
	case protocol.BaseFilterOpBefore, protocol.BaseFilterOpAfter:
		lhs := dateLHS()
		if lhs == "" {
			return false
		}
		trimmedNeedle := strings.TrimSpace(needle)
		if rule.Op == protocol.BaseFilterOpBefore {
			return lhs < trimmedNeedle
		}
		return lhs > trimmedNeedle
	case protocol.BaseFilterOpIsBetween:
		if rule.Values == nil || len(*rule.Values) < 2 {
			return false
		}
		lo := (*rule.Values)[0]
		hi := (*rule.Values)[1]
		if cellPtr != nil {
			a, okA := CellAsNumber(*cellPtr)
			nLo, errLo := strconv.ParseFloat(strings.TrimSpace(lo), 64)
			nHi, errHi := strconv.ParseFloat(strings.TrimSpace(hi), 64)
			if okA && errLo == nil && errHi == nil {
				return a >= nLo && a <= nHi
			}
		}
		lhs := dateLHS()
		return lhs != "" && lhs >= strings.TrimSpace(lo) && lhs <= strings.TrimSpace(hi)
	default:
		return false
	}
}

func matchesFilterGroup(row *protocol.BaseRow, group *protocol.BaseFilterGroup) bool {
	var subGroups []protocol.BaseFilterGroup
	if group.Groups != nil {
		subGroups = *group.Groups
	}
	if len(group.Rules) == 0 && len(subGroups) == 0 {
		return true
	}
	switch group.Conjunction {
	case protocol.BaseFilterConjunctionAnd:
		for i := range group.Rules {
			if !matchesFilter(row, &group.Rules[i]) {
				return false
			}
		}
		for i := range subGroups {
			if !matchesFilterGroup(row, &subGroups[i]) {
				return false
			}
		}
		return true
	case protocol.BaseFilterConjunctionOr:
		for i := range group.Rules {
			if matchesFilter(row, &group.Rules[i]) {
				return true
			}
		}
		for i := range subGroups {
			if matchesFilterGroup(row, &subGroups[i]) {
				return true
			}
		}
		return false
	default:
		return true
	}
}

func compareRows(a, b *protocol.BaseRow, sorts []protocol.BaseSortRule) int {
	for _, s := range sorts {
		ca, hasA := a.Cells[s.ColumnId]
		cb, hasB := b.Cells[s.ColumnId]
		var ord int
		var na, nb float64
		var okA, okB bool
		if hasA {
			na, okA = CellAsNumber(ca)
		}
		if hasB {
			nb, okB = CellAsNumber(cb)
		}
		if okA && okB {
			ord = compareFloat(na, nb)
		} else {
			sa, sb := "", ""
			if hasA {
				sa = CellAsText(ca)
			}
			if hasB {
				sb = CellAsText(cb)
			}
			ord = strings.Compare(asciiLower(sa), asciiLower(sb))
		}
		if ord != 0 {
			if s.Desc {
				return -ord
			}
			return ord
		}
	}
	if a.CreatedAt != b.CreatedAt {
		if a.CreatedAt < b.CreatedAt {
			return -1
		}
		return 1
	}
	return strings.Compare(a.ID, b.ID)
}

func laneKeys(kind *protocol.BaseColumnKind, cell *protocol.BaseCellValue) []string {
	var keys []string
	if kind != nil && *kind == protocol.BaseColumnKindMultiSelect && cell != nil && cell.Tag == protocol.BaseCellValueTagStrings {
		seen := make(map[string]struct{}, len(cell.Strings))
		for _, raw := range cell.Strings {
			item := strings.TrimSpace(raw)
			if item == "" {
				continue
			}
			if _, ok := seen[item]; !ok {
				seen[item] = struct{}{}
				keys = append(keys, item)
			}
		}
	} else if cell != nil {
		if s := strings.TrimSpace(CellAsText(*cell)); s != "" {
			keys = append(keys, s)
		}
	}
	if len(keys) == 0 {
		keys = append(keys, "")
	}
	return keys
}

func laneCell(kind *protocol.BaseColumnKind, key string) *protocol.BaseCellValue {
	if kind == nil {
		return nil
	}
	switch *kind {
	case protocol.BaseColumnKindText, protocol.BaseColumnKindSelect, protocol.BaseColumnKindUrl:
		c := TextCell(key)
		return &c
	case protocol.BaseColumnKindMultiSelect:
		c := protocol.BaseCellValue{
			Tag:     protocol.BaseCellValueTagStrings,
			Strings: []string{key},
		}
		return &c
	case protocol.BaseColumnKindAgentRef:
		c := protocol.BaseCellValue{
			Tag:     protocol.BaseCellValueTagAgentRef,
			AgentId: key,
		}
		return &c
	default:
		return nil
	}
}

// BuildBaseGroups partitions rows into lanes grouped by groupColID: one per option in option order,
// then values encountered in rows, then rows without a value (uncategorized, kept only when non-empty).
func BuildBaseGroups(
	columns []protocol.BaseColumn,
	rows []protocol.BaseRow,
	groupColID *string,
	hideEmpty bool,
) []protocol.BaseGroupSnapshot {
	if groupColID == nil {
		return []protocol.BaseGroupSnapshot{}
	}
	colID := *groupColID
	var col *protocol.BaseColumn
	for i := range columns {
		if columns[i].ID == colID {
			col = &columns[i]
			break
		}
	}
	var kind *protocol.BaseColumnKind
	if col != nil {
		k := col.Kind
		kind = &k
	}

	buckets := make(map[string][]string)
	var order []string
	labelMap := make(map[string]string)

	if col != nil && col.Options != nil {
		for _, opt := range *col.Options {
			order = append(order, opt.Value)
			lbl := opt.Value
			if opt.Label != nil {
				lbl = *opt.Label
			}
			labelMap[opt.Value] = lbl
			if _, exists := buckets[opt.Value]; !exists {
				buckets[opt.Value] = []string{}
			}
		}
	}

	for i := range rows {
		var cellPtr *protocol.BaseCellValue
		if rows[i].Cells != nil {
			if c, ok := rows[i].Cells[colID]; ok {
				cellPtr = &c
			}
		}
		for _, key := range laneKeys(kind, cellPtr) {
			if _, exists := buckets[key]; !exists {
				order = append(order, key)
				buckets[key] = []string{}
			}
			buckets[key] = append(buckets[key], rows[i].ID)
		}
	}

	out := make([]protocol.BaseGroupSnapshot, 0, len(order))
	for _, key := range order {
		rowIDs, ok := buckets[key]
		if !ok {
			continue
		}
		delete(buckets, key)
		uncategorized := key == ""
		if len(rowIDs) == 0 && (uncategorized || hideEmpty) {
			continue
		}
		label := ""
		if !uncategorized {
			if l, ok := labelMap[key]; ok {
				label = l
			} else {
				label = key
			}
		}
		var cell *protocol.BaseCellValue
		if !uncategorized {
			cell = laneCell(kind, key)
		}
		out = append(out, protocol.BaseGroupSnapshot{
			Key:           key,
			Label:         label,
			RowIds:        protocol.NonNilSlice(rowIDs),
			Count:         uint32(len(rowIDs)),
			Cell:          cell,
			Uncategorized: uncategorized,
		})
	}
	return out
}

// ComputeBaseSummaries computes canonical column summary aggregations.
func ComputeBaseSummaries(rows []protocol.BaseRow, summaries []protocol.BaseSummaryConfig) []protocol.BaseSummaryResult {
	out := make([]protocol.BaseSummaryResult, 0, len(summaries))
	for _, cfg := range summaries {
		filled := func() int {
			cnt := 0
			for i := range rows {
				var cellPtr *protocol.BaseCellValue
				if rows[i].Cells != nil {
					if c, ok := rows[i].Cells[cfg.ColumnId]; ok {
						cellPtr = &c
					}
				}
				if !CellIsEmpty(cellPtr) {
					cnt++
				}
			}
			return cnt
		}

		var value string
		switch cfg.Op {
		case protocol.BaseSummaryOpCount, protocol.BaseSummaryOpCountFilled:
			value = strconv.Itoa(filled())
		case protocol.BaseSummaryOpCountEmpty:
			value = strconv.Itoa(len(rows) - filled())
		case protocol.BaseSummaryOpPercentFilled:
			if len(rows) == 0 {
				value = "0%"
			} else {
				value = fmt.Sprintf("%d%%", (filled()*100)/len(rows))
			}
		case protocol.BaseSummaryOpUnique:
			uniq := make(map[string]struct{})
			for i := range rows {
				if rows[i].Cells == nil {
					continue
				}
				c, ok := rows[i].Cells[cfg.ColumnId]
				if !ok {
					continue
				}
				s := CellAsText(c)
				if strings.TrimSpace(s) != "" {
					uniq[s] = struct{}{}
				}
			}
			value = strconv.Itoa(len(uniq))
		case protocol.BaseSummaryOpSum, protocol.BaseSummaryOpAvg, protocol.BaseSummaryOpMin, protocol.BaseSummaryOpMax:
			var nums []float64
			for i := range rows {
				if rows[i].Cells == nil {
					continue
				}
				c, ok := rows[i].Cells[cfg.ColumnId]
				if !ok {
					continue
				}
				if n, ok := CellAsNumber(c); ok {
					nums = append(nums, n)
				}
			}
			if len(nums) == 0 {
				value = "—"
			} else {
				var agg float64
				switch cfg.Op {
				case protocol.BaseSummaryOpSum:
					for _, n := range nums {
						agg += n
					}
				case protocol.BaseSummaryOpAvg:
					for _, n := range nums {
						agg += n
					}
					agg /= float64(len(nums))
				case protocol.BaseSummaryOpMin:
					agg = math.Inf(1)
					for _, n := range nums {
						if n < agg {
							agg = n
						}
					}
				case protocol.BaseSummaryOpMax:
					agg = math.Inf(-1)
					for _, n := range nums {
						if n > agg {
							agg = n
						}
					}
				}
				value = formatJsNumber(agg)
			}
		}

		out = append(out, protocol.BaseSummaryResult{
			ColumnId: cfg.ColumnId,
			Op:       cfg.Op,
			Value:    value,
		})
	}
	return out
}

func divEuclid(a, b int64) int64 {
	q := a / b
	r := a % b
	if r < 0 {
		if b > 0 {
			q--
		} else {
			q++
		}
	}
	return q
}

func remEuclid(a, b int64) int64 {
	r := a % b
	if r < 0 {
		if b > 0 {
			r += b
		} else {
			r -= b
		}
	}
	return r
}

func daysFromCivil(year, month, day int64) int64 {
	y := year
	if month <= 2 {
		y--
	}
	era := divEuclid(y, 400)
	yoe := remEuclid(y, 400)
	var mp int64
	if month > 2 {
		mp = month - 3
	} else {
		mp = month + 9
	}
	doy := (153*mp+2)/5 + day - 1
	doe := yoe*365 + yoe/4 - yoe/100 + doy
	return era*146_097 + doe - 719_468
}

func civilFromDays(days int64) (int64, uint32, uint32) {
	z := days + 719_468
	era := divEuclid(z, 146_097)
	doe := remEuclid(z, 146_097)
	yoe := (doe - doe/1460 + doe/36_524 - doe/146_096) / 365
	y := yoe + era*400
	doy := doe - (365*yoe + yoe/4 - yoe/100)
	mp := (5*doy + 2) / 153
	d := doy - (153*mp+2)/5 + 1
	var m int64
	if mp < 10 {
		m = mp + 3
	} else {
		m = mp - 9
	}
	if m <= 2 {
		y++
	}
	return y, uint32(m), uint32(d)
}

// ParseIsoDayMs parses a leading YYYY-MM-DD token into UTC midnight milliseconds (matching JS Date.UTC).
func ParseIsoDayMs(raw string) (int64, bool) {
	_, y, m, d, ok := parseIsoYMD(raw)
	if !ok {
		return 0, false
	}
	return daysFromCivil(y, m, d) * BaseTimelineDayMs, true
}

// IsoDay returns the UTC day of ms as YYYY-MM-DD, the form a date cell stores.
func IsoDay(ms int64) string {
	y, m, d := civilFromDays(divEuclid(ms, BaseTimelineDayMs))
	return fmt.Sprintf("%04d-%02d-%02d", y, m, d)
}

func formatShortUTCDate(ms int64) string {
	_, m, d := civilFromDays(divEuclid(ms, BaseTimelineDayMs))
	return fmt.Sprintf("%d/%d", m, d)
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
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
		dateColID = strPtr(dateCol.ID)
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
		e := s + BaseTimelineDayMs
		if eBase+BaseTimelineDayMs > e {
			e = eBase + BaseTimelineDayMs
		}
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
	spanMs := rawMax - minMs
	if minWindow > spanMs {
		spanMs = minWindow
	}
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

func defaultBoardGroupColumn(columns []protocol.BaseColumn) *string {
	for i := range columns {
		if columns[i].Kind == protocol.BaseColumnKindSelect {
			return strPtr(columns[i].ID)
		}
	}
	for i := range columns {
		if columns[i].Kind == protocol.BaseColumnKindAgentRef {
			return strPtr(columns[i].ID)
		}
	}
	return nil
}

func matchesQuery(row *protocol.BaseRow, shown []protocol.BaseColumn, query *string) bool {
	if query == nil {
		return true
	}
	rawWords := strings.Fields(*query)
	if len(rawWords) == 0 {
		return true
	}
	words := make([]string, len(rawWords))
	for i, w := range rawWords {
		words[i] = strings.ToLower(w)
	}
	texts := make([]string, 0, len(shown))
	for _, col := range shown {
		if row.Cells == nil {
			continue
		}
		if c, ok := row.Cells[col.ID]; ok {
			texts = append(texts, strings.ToLower(CellAsText(c)))
		}
	}
	for _, w := range words {
		found := false
		for _, t := range texts {
			if strings.Contains(t, w) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func cloneBaseColumn(col protocol.BaseColumn) protocol.BaseColumn {
	out := col
	if col.Constraints != nil {
		cp := *col.Constraints
		out.Constraints = &cp
	}
	return out
}

// ProjectBaseView projects structure/base.json from files into a BaseViewSnapshot.
func ProjectBaseView(
	noteID protocol.NoteId,
	files map[string][]byte,
	req protocol.BaseViewRequest,
) (protocol.BaseViewSnapshot, error) {
	rawBytes, ok := files[BaseFilePath]
	if !ok {
		return protocol.BaseViewSnapshot{}, noteNotFoundErr("missing structure/base.json")
	}
	if !utf8.Valid(rawBytes) {
		return protocol.BaseViewSnapshot{}, noteNotFoundErr("missing structure/base.json")
	}
	doc, err := ParseBaseDocument(string(rawBytes))
	if err != nil {
		return protocol.BaseViewSnapshot{}, err
	}
	return ProjectBaseViewDoc(noteID, &doc, req)
}

// ProjectBaseViewDoc projects an already-parsed BaseDocument into a BaseViewSnapshot.
func ProjectBaseViewDoc(
	noteID protocol.NoteId,
	doc *BaseDocument,
	req protocol.BaseViewRequest,
) (protocol.BaseViewSnapshot, error) {
	if doc == nil || len(doc.Sheets) == 0 {
		return protocol.BaseViewSnapshot{}, invalidInputErr("base has no sheets", nil)
	}
	sheetsMeta := make([]protocol.BaseSheetMeta, len(doc.Sheets))
	for i, s := range doc.Sheets {
		sheetsMeta[i] = protocol.BaseSheetMeta{
			ID:       s.ID,
			Name:     s.Name,
			RowCount: uint32(len(s.Rows)),
		}
	}

	var sheet *protocol.BaseSheet
	if req.SheetId != nil {
		sid := *req.SheetId
		for i := range doc.Sheets {
			if doc.Sheets[i].ID == sid {
				sheet = &doc.Sheets[i]
				break
			}
		}
		if sheet == nil {
			return protocol.BaseViewSnapshot{}, noteNotFoundErr(fmt.Sprintf("sheet %s not found", sid))
		}
	} else {
		sheet = &doc.Sheets[0]
	}

	fallbackView := protocol.BaseViewConfig{
		ID:   "default",
		Name: "Table",
		Kind: protocol.BaseViewKindTable,
	}

	var view protocol.BaseViewConfig
	reqViewID := ""
	if req.ViewId != nil {
		reqViewID = strings.TrimSpace(*req.ViewId)
	}
	if reqViewID != "" {
		foundExact := false
		for i := range sheet.Views {
			if sheet.Views[i].ID == reqViewID {
				view = sheet.Views[i]
				foundExact = true
				break
			}
		}
		if !foundExact {
			requestedKind, isKind := protocol.ParseBaseViewKind(reqViewID)
			if !isKind {
				return protocol.BaseViewSnapshot{}, noteNotFoundErr(fmt.Sprintf("view %s not found", reqViewID))
			}
			foundByKind := false
			for i := range sheet.Views {
				if sheet.Views[i].Kind == requestedKind {
					view = sheet.Views[i]
					foundByKind = true
					break
				}
			}
			if !foundByKind {
				baseCfg := fallbackView
				if len(sheet.Views) > 0 {
					baseCfg = sheet.Views[0]
				}
				defaultGroupBy := baseCfg.GroupBy
				if requestedKind == protocol.BaseViewKindBoard {
					var foundGB *string
					for i := range sheet.Views {
						if sheet.Views[i].GroupBy != nil {
							foundGB = sheet.Views[i].GroupBy
							break
						}
					}
					if foundGB != nil {
						defaultGroupBy = foundGB
					} else {
						defaultGroupBy = defaultBoardGroupColumn(sheet.Columns)
					}
				}
				view = baseCfg
				view.ID = reqViewID
				view.Kind = requestedKind
				view.GroupBy = defaultGroupBy
			}
		}
	} else if len(sheet.Views) > 0 {
		view = sheet.Views[0]
	} else {
		view = fallbackView
	}

	hiddenSet := make(map[string]struct{})
	if view.HiddenColumns != nil {
		for _, id := range *view.HiddenColumns {
			hiddenSet[id] = struct{}{}
		}
	}
	columns := make([]protocol.BaseColumn, 0, len(sheet.Columns))
	for _, col := range sheet.Columns {
		if _, hidden := hiddenSet[col.ID]; !hidden {
			columns = append(columns, cloneBaseColumn(col))
		}
	}
	if view.ColumnOrder != nil && len(*view.ColumnOrder) > 0 {
		posMap := make(map[string]int, len(*view.ColumnOrder))
		for i, id := range *view.ColumnOrder {
			posMap[id] = i
		}
		sort.SliceStable(columns, func(i, j int) bool {
			pi, okI := posMap[columns[i].ID]
			if !okI {
				pi = math.MaxInt
			}
			pj, okJ := posMap[columns[j].ID]
			if !okJ {
				pj = math.MaxInt
			}
			return pi < pj
		})
	}

	// Rating columns go out with their range resolved, so the page draws the stars the server accepts.
	for i := range columns {
		if columns[i].Kind != protocol.BaseColumnKindRating {
			continue
		}
		rr := RatingRange(columns[i].Constraints)
		if columns[i].Constraints == nil {
			columns[i].Constraints = &protocol.BaseColumnConstraints{}
		}
		rMax := uint8(clampFloat(math.Round(float64(rr.Max)), 0.0, float64(math.MaxUint8)))
		minNum := rr.Min
		columns[i].Constraints.RatingMax = &rMax
		columns[i].Constraints.Min = &minNum
	}

	lookup := newColumnLookup(sheet.Columns)
	compiled := compileSheetFormulas(sheet.Columns)
	var filters []protocol.BaseFilterRule
	if view.Filters != nil {
		filters = *view.Filters
	}
	filterGroup := view.FilterGroup

	rows := make([]protocol.BaseRow, 0, len(sheet.Rows))
	for _, rawRow := range sheet.Rows {
		evaluated := evaluateRowFormulasCompiled(&compiled, &lookup, rawRow)
		ok := true
		for i := range filters {
			if !matchesFilter(&evaluated, &filters[i]) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		if filterGroup != nil && !matchesFilterGroup(&evaluated, filterGroup) {
			continue
		}
		if !matchesQuery(&evaluated, columns, req.Query) {
			continue
		}
		rows = append(rows, evaluated)
	}

	if view.Sorts != nil && len(*view.Sorts) > 0 {
		sorts := *view.Sorts
		sort.SliceStable(rows, func(i, j int) bool {
			return compareRows(&rows[i], &rows[j], sorts) < 0
		})
	}

	var groupColID *string
	if view.GroupBy != nil {
		for i := range sheet.Columns {
			if sheet.Columns[i].ID == *view.GroupBy {
				groupColID = strPtr(*view.GroupBy)
				break
			}
		}
	}
	if groupColID == nil && view.Kind == protocol.BaseViewKindBoard {
		groupColID = defaultBoardGroupColumn(sheet.Columns)
	}

	hideEmpty := view.HideEmptyGroups != nil && *view.HideEmptyGroups
	groups := BuildBaseGroups(sheet.Columns, rows, groupColID, hideEmpty)

	var summaryCfgs []protocol.BaseSummaryConfig
	if view.Summaries != nil {
		summaryCfgs = *view.Summaries
	}
	summaries := ComputeBaseSummaries(rows, summaryCfgs)

	var timeline *protocol.BaseTimeline
	if view.Kind == protocol.BaseViewKindTimeline {
		tl := protocol.BaseTimeline{
			Week:  ProjectBaseTimeline(rows, columns, BaseTimelineScaleWeek),
			Month: ProjectBaseTimeline(rows, columns, BaseTimelineScaleMonth),
		}
		timeline = &tl
	}

	var primaryColID *string
	if pcol := PrimaryColumn(sheet); pcol != nil {
		primaryColID = strPtr(pcol.ID)
	}

	decoration := view.Decoration
	if decoration == nil {
		decoration = sheet.Decoration
	}

	viewsCopy := make([]protocol.BaseViewConfig, len(sheet.Views))
	copy(viewsCopy, sheet.Views)

	return protocol.BaseViewSnapshot{
		NoteId:          noteID,
		Sheets:          sheetsMeta,
		ActiveSheetId:   sheet.ID,
		ActiveViewId:    view.ID,
		ActiveViewKind:  view.Kind,
		ActiveView:      view,
		Views:           viewsCopy,
		Decoration:      decoration,
		Columns:         columns,
		PrimaryColumnId: primaryColID,
		Rows:            rows,
		GroupColumnId:   groupColID,
		Groups:          groups,
		Summaries:       summaries,
		TotalRows:       uint32(len(rows)),
		Timeline:        timeline,
	}, nil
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
	sheetID := sheet.ID

	switch req.Op {
	case protocol.BaseMutateOpAdd:
		if req.Column == nil {
			return "", noteRefusedErr("column is required for add")
		}
		col := cloneBaseColumn(*req.Column)
		if strings.TrimSpace(col.ID) == "" {
			col.ID = newID("col")
		}
		if strings.TrimSpace(col.Name) == "" {
			return "", noteRefusedErr("column name cannot be empty")
		}
		for _, c := range sheet.Columns {
			if c.ID == col.ID {
				return "", noteRefusedErr(fmt.Sprintf("column '%s' already exists", col.ID))
			}
		}
		if col.IsPrimary != nil && *col.IsPrimary {
			for i := range sheet.Columns {
				sheet.Columns[i].IsPrimary = nil
			}
		}
		sheet.Columns = append(sheet.Columns, col)
		EnsurePrimaryColumn(sheet)

	case protocol.BaseMutateOpUpdate, protocol.BaseMutateOpUpsert:
		if req.Column == nil {
			return "", noteRefusedErr("column is required for update")
		}
		col := cloneBaseColumn(*req.Column)
		targetID := col.ID
		if req.ColumnId != nil && strings.TrimSpace(*req.ColumnId) != "" {
			targetID = strings.TrimSpace(*req.ColumnId)
		}
		if targetID == "" {
			if req.Op == protocol.BaseMutateOpUpsert {
				col.ID = newID("col")
				sheet.Columns = append(sheet.Columns, col)
				EnsurePrimaryColumn(sheet)
			} else {
				return "", noteRefusedErr("columnId is required for update")
			}
		} else {
			col.ID = targetID
			if strings.TrimSpace(col.Name) == "" {
				return "", noteRefusedErr("column name cannot be empty")
			}
			if col.IsPrimary != nil && *col.IsPrimary {
				for i := range sheet.Columns {
					sheet.Columns[i].IsPrimary = nil
				}
			}
			updated := false
			for i := range sheet.Columns {
				if sheet.Columns[i].ID == targetID {
					sheet.Columns[i] = col
					updated = true
					break
				}
			}
			if !updated {
				if req.Op == protocol.BaseMutateOpUpsert {
					sheet.Columns = append(sheet.Columns, col)
				} else {
					return "", noteRefusedErr(fmt.Sprintf("column '%s' not found", targetID))
				}
			}
			EnsurePrimaryColumn(sheet)
		}

	case protocol.BaseMutateOpDelete:
		targetID := ""
		if req.ColumnId != nil && strings.TrimSpace(*req.ColumnId) != "" {
			targetID = strings.TrimSpace(*req.ColumnId)
		} else if req.Column != nil && strings.TrimSpace(req.Column.ID) != "" {
			targetID = strings.TrimSpace(req.Column.ID)
		}
		if targetID == "" {
			return "", noteRefusedErr("columnId is required for delete")
		}
		EnsurePrimaryColumn(sheet)
		idx := -1
		for i := range sheet.Columns {
			if sheet.Columns[i].ID == targetID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return "", noteRefusedErr(fmt.Sprintf("column '%s' not found", targetID))
		}
		if sheet.Columns[idx].IsPrimary != nil && *sheet.Columns[idx].IsPrimary {
			return "", noteRefusedErr("cannot delete primary column")
		}
		sheet.Columns = append(sheet.Columns[:idx], sheet.Columns[idx+1:]...)
		for i := range sheet.Rows {
			delete(sheet.Rows[i].Cells, targetID)
		}
		for i := range sheet.Views {
			v := &sheet.Views[i]
			if v.HiddenColumns != nil {
				kept := make([]string, 0, len(*v.HiddenColumns))
				for _, id := range *v.HiddenColumns {
					if id != targetID {
						kept = append(kept, id)
					}
				}
				*v.HiddenColumns = kept
			}
			if v.ColumnOrder != nil {
				kept := make([]string, 0, len(*v.ColumnOrder))
				for _, id := range *v.ColumnOrder {
					if id != targetID {
						kept = append(kept, id)
					}
				}
				*v.ColumnOrder = kept
			}
			if v.Filters != nil {
				kept := make([]protocol.BaseFilterRule, 0, len(*v.Filters))
				for _, f := range *v.Filters {
					if f.ColumnId != targetID {
						kept = append(kept, f)
					}
				}
				*v.Filters = kept
			}
			if v.Sorts != nil {
				kept := make([]protocol.BaseSortRule, 0, len(*v.Sorts))
				for _, s := range *v.Sorts {
					if s.ColumnId != targetID {
						kept = append(kept, s)
					}
				}
				*v.Sorts = kept
			}
			if v.Summaries != nil {
				kept := make([]protocol.BaseSummaryConfig, 0, len(*v.Summaries))
				for _, s := range *v.Summaries {
					if s.ColumnId != targetID {
						kept = append(kept, s)
					}
				}
				*v.Summaries = kept
			}
			if v.GroupBy != nil && *v.GroupBy == targetID {
				v.GroupBy = nil
			}
		}

	case protocol.BaseMutateOpReorder:
		if req.ColumnIds == nil {
			return "", noteRefusedErr("columnIds is required for reorder")
		}
		orderedIDs := *req.ColumnIds
		reorderByID(&sheet.Columns, orderedIDs, func(c protocol.BaseColumn) string { return c.ID })
		for i := range sheet.Views {
			if sheet.Views[i].ColumnOrder != nil {
				cp := append([]string(nil), orderedIDs...)
				sheet.Views[i].ColumnOrder = &cp
			}
		}

	default:
		return "", invalidInputErr(fmt.Sprintf("unknown base mutate op '%s'", req.Op), nil)
	}
	return sheetID, nil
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
		targetViewID = strPtr(view.ID)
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
			targetViewID = strPtr(vid)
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
			targetViewID = strPtr(sheet.Views[0].ID)
		}

	case protocol.BaseMutateOpReorder:
		if req.View != nil {
			for idx := range sheet.Views {
				if sheet.Views[idx].ID == req.View.ID {
					item := sheet.Views[idx]
					sheet.Views = append(sheet.Views[:idx], sheet.Views[idx+1:]...)
					sheet.Views = append([]protocol.BaseViewConfig{item}, sheet.Views...)
					targetViewID = strPtr(req.View.ID)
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

	var touchedRowIDs []string
	var deletedDocIDs []protocol.NoteId

	switch req.Op {
	case protocol.BaseMutateOpAdd, protocol.BaseMutateOpUpdate, protocol.BaseMutateOpUpsert:
		if req.Rows == nil {
			return "", nil, nil, noteRefusedErr("rows is required for add/update/upsert")
		}
		for _, item := range *req.Rows {
			var rowIDOpt *string
			if item.RowId != nil && strings.TrimSpace(*item.RowId) != "" {
				trimmed := strings.TrimSpace(*item.RowId)
				rowIDOpt = &trimmed
			}
			existingIdx := -1
			if rowIDOpt != nil {
				for i := range sheet.Rows {
					if sheet.Rows[i].ID == *rowIDOpt {
						existingIdx = i
						break
					}
				}
			}
			if req.Op == protocol.BaseMutateOpUpdate && existingIdx < 0 {
				missing := ""
				if rowIDOpt != nil {
					missing = *rowIDOpt
				}
				return "", nil, nil, noteRefusedErr(fmt.Sprintf("row '%s' not found", missing))
			}

			var merged map[string]protocol.BaseCellValue
			if existingIdx >= 0 {
				merged = make(map[string]protocol.BaseCellValue, len(sheet.Rows[existingIdx].Cells)+len(item.Cells))
				for k, v := range sheet.Rows[existingIdx].Cells {
					merged[k] = cloneBaseCellValue(v)
				}
			} else {
				merged = defaultCellsForColumns(sheet.Columns)
			}
			for k, v := range item.Cells {
				merged[k] = cloneBaseCellValue(v)
			}
			if item.CoverAssetPath != nil && strings.TrimSpace(*item.CoverAssetPath) != "" {
				coverPath := strings.TrimSpace(*item.CoverAssetPath)
				coverCol := ""
				if item.CoverColumnId != nil {
					for _, c := range sheet.Columns {
						if c.ID == *item.CoverColumnId {
							coverCol = c.ID
							break
						}
					}
				}
				if coverCol == "" {
					for _, c := range sheet.Columns {
						if c.Kind == protocol.BaseColumnKindMedia {
							coverCol = c.ID
							break
						}
					}
				}
				if coverCol != "" {
					merged[coverCol] = TextCell(coverPath)
				}
			}

			effRowID := ""
			if rowIDOpt != nil {
				effRowID = *rowIDOpt
			} else {
				effRowID = newID("row")
			}

			var checkRowID *string
			if existingIdx >= 0 {
				checkRowID = strPtr(effRowID)
			}
			if errs := ValidateRowCells(sheet, checkRowID, merged, sheet.Rows); len(errs) > 0 {
				return "", nil, nil, noteRefusedErr(fmt.Sprintf("Base schema validation failed: %s", FormatValidationErrors(errs)))
			}

			if existingIdx >= 0 {
				sheet.Rows[existingIdx].Cells = merged
				sheet.Rows[existingIdx].UpdatedAt = now
				touchedRowIDs = append(touchedRowIDs, sheet.Rows[existingIdx].ID)
			} else {
				sheet.Rows = append(sheet.Rows, protocol.BaseRow{
					ID:        effRowID,
					Cells:     merged,
					NoteId:    "",
					CreatedAt: now,
					UpdatedAt: now,
				})
				touchedRowIDs = append(touchedRowIDs, effRowID)
			}
		}

	case protocol.BaseMutateOpDelete:
		if req.RowIds == nil {
			return "", nil, nil, noteRefusedErr("rowIds is required for delete")
		}
		delSet := make(map[string]struct{}, len(*req.RowIds))
		for _, id := range *req.RowIds {
			delSet[id] = struct{}{}
		}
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

	case protocol.BaseMutateOpReorder:
		if req.RowIds == nil {
			return "", nil, nil, noteRefusedErr("rowIds is required for reorder")
		}
		reorderByID(&sheet.Rows, *req.RowIds, func(r protocol.BaseRow) string { return r.ID })

	default:
		return "", nil, nil, invalidInputErr(fmt.Sprintf("unknown base mutate op '%s'", req.Op), nil)
	}

	return sheetID, touchedRowIDs, deletedDocIDs, nil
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
