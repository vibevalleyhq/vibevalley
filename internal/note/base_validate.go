package note

import (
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
				sPtr = new(s)
			}
			return sPtr, new(e), nil
		}
	}
	var sPtr *string
	if s != "" {
		sPtr = new(s)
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
			return validateDateRange(a, new(b))
		}
		if _, ok := datePrefix(t); !ok {
			return nil, nil, invalidInputErr(fmt.Sprintf("invalid ISO date '%s' (expected YYYY-MM-DD)", t), nil)
		}
		return new(t), nil, nil
	default:
		return nil, nil, invalidInputErr("expected date text or dateRange", nil)
	}
}

// RatingRange returns a rating column's range of stars: ratingMax, else max, else 5; from min, else 0.
func RatingRange(constraints *protocol.BaseColumnConstraints) BaseRatingRange {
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
	return BaseRatingRange{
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
						exp := min(prec, 10)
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
