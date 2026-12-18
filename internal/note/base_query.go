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

func rowCell(row *protocol.BaseRow, colID string) *protocol.BaseCellValue {
	if row.Cells == nil {
		return nil
	}
	if c, ok := row.Cells[colID]; ok {
		return &c
	}
	return nil
}

func matchesFilter(row *protocol.BaseRow, rule *protocol.BaseFilterRule) bool {
	cellPtr := rowCell(row, rule.ColumnId)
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
		eq := eqIgnoreASCIICase(text, needle)
		if !eq && cellPtr != nil && cellPtr.Tag == protocol.BaseCellValueTagStrings {
			trimmedNeedle := strings.TrimSpace(needle)
			for _, item := range cellPtr.Strings {
				if eqIgnoreASCIICase(strings.TrimSpace(item), trimmedNeedle) {
					eq = true
					break
				}
			}
		}
		return (rule.Op == protocol.BaseFilterOpEq) == eq
	case protocol.BaseFilterOpContains, protocol.BaseFilterOpNotContains:
		return (rule.Op == protocol.BaseFilterOpContains) == strings.Contains(asciiLower(text), asciiLower(needle))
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
		}
		return false
	case protocol.BaseFilterOpIsAnyOf, protocol.BaseFilterOpIsNoneOf:
		var candidates []string
		if rule.Values != nil {
			candidates = *rule.Values
		}
		matchesAny := func(val string) bool {
			for _, cand := range candidates {
				if eqIgnoreASCIICase(strings.TrimSpace(cand), val) {
					return true
				}
			}
			return false
		}
		hit := false
		if cellPtr != nil && cellPtr.Tag == protocol.BaseCellValueTagStrings {
			for _, item := range cellPtr.Strings {
				if matchesAny(strings.TrimSpace(item)) {
					hit = true
					break
				}
			}
		} else if trimmed := strings.TrimSpace(text); trimmed != "" {
			hit = matchesAny(trimmed)
		}
		return (rule.Op == protocol.BaseFilterOpIsAnyOf) == hit
	case protocol.BaseFilterOpBefore, protocol.BaseFilterOpAfter:
		lhs := dateLHS()
		if lhs == "" {
			return false
		}
		if rule.Op == protocol.BaseFilterOpBefore {
			return lhs < strings.TrimSpace(needle)
		}
		return lhs > strings.TrimSpace(needle)
	case protocol.BaseFilterOpIsBetween:
		if rule.Values == nil || len(*rule.Values) < 2 {
			return false
		}
		lo, hi := (*rule.Values)[0], (*rule.Values)[1]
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
		for _, key := range laneKeys(kind, rowCell(&rows[i], colID)) {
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
				if !CellIsEmpty(rowCell(&rows[i], cfg.ColumnId)) {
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
				if c := rowCell(&rows[i], cfg.ColumnId); c != nil {
					if s := CellAsText(*c); strings.TrimSpace(s) != "" {
						uniq[s] = struct{}{}
					}
				}
			}
			value = strconv.Itoa(len(uniq))
		case protocol.BaseSummaryOpSum, protocol.BaseSummaryOpAvg, protocol.BaseSummaryOpMin, protocol.BaseSummaryOpMax:
			var nums []float64
			for i := range rows {
				if c := rowCell(&rows[i], cfg.ColumnId); c != nil {
					if n, ok := CellAsNumber(*c); ok {
						nums = append(nums, n)
					}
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
						agg = min(agg, n)
					}
				case protocol.BaseSummaryOpMax:
					agg = math.Inf(-1)
					for _, n := range nums {
						agg = max(agg, n)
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

func defaultBoardGroupColumn(columns []protocol.BaseColumn) *string {
	for i := range columns {
		if columns[i].Kind == protocol.BaseColumnKindSelect {
			return new(columns[i].ID)
		}
	}
	for i := range columns {
		if columns[i].Kind == protocol.BaseColumnKindAgentRef {
			return new(columns[i].ID)
		}
	}
	return nil
}

func matchesQuery(row *protocol.BaseRow, shown []protocol.BaseColumn, query *string) bool {
	if query == nil {
		return true
	}
	words := strings.Fields(strings.ToLower(*query))
	if len(words) == 0 {
		return true
	}
	texts := make([]string, 0, len(shown))
	for _, col := range shown {
		if c := rowCell(row, col.ID); c != nil {
			texts = append(texts, strings.ToLower(CellAsText(*c)))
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
	sheetsMeta := buildBaseSheetsMeta(doc.Sheets)
	sheet, err := selectBaseSheet(doc, req.SheetId)
	if err != nil {
		return protocol.BaseViewSnapshot{}, err
	}
	view, err := resolveBaseViewConfig(sheet, req.ViewId)
	if err != nil {
		return protocol.BaseViewSnapshot{}, err
	}

	columns := projectVisibleBaseColumns(sheet, view)
	rows := projectFilteredSortedBaseRows(sheet, view, columns, req.Query)
	groupColID := resolveBaseGroupColumnID(sheet, view)
	hideEmpty := view.HideEmptyGroups != nil && *view.HideEmptyGroups
	groups := BuildBaseGroups(sheet.Columns, rows, groupColID, hideEmpty)

	var summaryCfgs []protocol.BaseSummaryConfig
	if view.Summaries != nil {
		summaryCfgs = *view.Summaries
	}
	summaries := ComputeBaseSummaries(rows, summaryCfgs)
	timeline := projectBaseViewTimeline(view, rows, columns)

	var primaryColID *string
	if pcol := PrimaryColumn(sheet); pcol != nil {
		primaryColID = new(pcol.ID)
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

func buildBaseSheetsMeta(sheets []protocol.BaseSheet) []protocol.BaseSheetMeta {
	meta := make([]protocol.BaseSheetMeta, len(sheets))
	for i, s := range sheets {
		meta[i] = protocol.BaseSheetMeta{
			ID:       s.ID,
			Name:     s.Name,
			RowCount: uint32(len(s.Rows)),
		}
	}
	return meta
}

func selectBaseSheet(doc *BaseDocument, sheetID *string) (*protocol.BaseSheet, error) {
	if sheetID == nil {
		return &doc.Sheets[0], nil
	}
	sid := *sheetID
	for i := range doc.Sheets {
		if doc.Sheets[i].ID == sid {
			return &doc.Sheets[i], nil
		}
	}
	return nil, noteNotFoundErr(fmt.Sprintf("sheet %s not found", sid))
}

func resolveBaseViewConfig(sheet *protocol.BaseSheet, reqViewIDPtr *string) (protocol.BaseViewConfig, error) {
	fallbackView := protocol.BaseViewConfig{
		ID:   "default",
		Name: "Table",
		Kind: protocol.BaseViewKindTable,
	}
	reqViewID := ""
	if reqViewIDPtr != nil {
		reqViewID = strings.TrimSpace(*reqViewIDPtr)
	}
	if reqViewID == "" {
		if len(sheet.Views) > 0 {
			return sheet.Views[0], nil
		}
		return fallbackView, nil
	}
	for i := range sheet.Views {
		if sheet.Views[i].ID == reqViewID {
			return sheet.Views[i], nil
		}
	}
	requestedKind, isKind := protocol.ParseBaseViewKind(reqViewID)
	if !isKind {
		return protocol.BaseViewConfig{}, noteNotFoundErr(fmt.Sprintf("view %s not found", reqViewID))
	}
	for i := range sheet.Views {
		if sheet.Views[i].Kind == requestedKind {
			return sheet.Views[i], nil
		}
	}
	return synthesizeBaseViewConfig(sheet, reqViewID, requestedKind, fallbackView), nil
}

func synthesizeBaseViewConfig(
	sheet *protocol.BaseSheet,
	reqViewID string,
	requestedKind protocol.BaseViewKind,
	fallback protocol.BaseViewConfig,
) protocol.BaseViewConfig {
	baseCfg := fallback
	if len(sheet.Views) > 0 {
		baseCfg = sheet.Views[0]
	}
	defaultGroupBy := baseCfg.GroupBy
	if requestedKind == protocol.BaseViewKindBoard {
		defaultGroupBy = firstConfiguredViewGroupBy(sheet.Views)
		if defaultGroupBy == nil {
			defaultGroupBy = defaultBoardGroupColumn(sheet.Columns)
		}
	}
	view := baseCfg
	view.ID = reqViewID
	view.Kind = requestedKind
	view.GroupBy = defaultGroupBy
	return view
}

func firstConfiguredViewGroupBy(views []protocol.BaseViewConfig) *string {
	for i := range views {
		if views[i].GroupBy != nil {
			return views[i].GroupBy
		}
	}
	return nil
}

func projectVisibleBaseColumns(sheet *protocol.BaseSheet, view protocol.BaseViewConfig) []protocol.BaseColumn {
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
			return columnOrderPos(posMap, columns[i].ID) < columnOrderPos(posMap, columns[j].ID)
		})
	}
	normalizeRatingColumns(columns)
	return columns
}

func columnOrderPos(posMap map[string]int, id string) int {
	if p, ok := posMap[id]; ok {
		return p
	}
	return math.MaxInt
}

func normalizeRatingColumns(columns []protocol.BaseColumn) {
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
}

func projectFilteredSortedBaseRows(
	sheet *protocol.BaseSheet,
	view protocol.BaseViewConfig,
	columns []protocol.BaseColumn,
	query *string,
) []protocol.BaseRow {
	lookup := newColumnLookup(sheet.Columns)
	compiled := compileSheetFormulas(sheet.Columns)
	var filters []protocol.BaseFilterRule
	if view.Filters != nil {
		filters = *view.Filters
	}
	rows := make([]protocol.BaseRow, 0, len(sheet.Rows))
	for _, rawRow := range sheet.Rows {
		evaluated := evaluateRowFormulasCompiled(&compiled, &lookup, rawRow)
		if !matchesAllBaseFilters(&evaluated, filters) {
			continue
		}
		if view.FilterGroup != nil && !matchesFilterGroup(&evaluated, view.FilterGroup) {
			continue
		}
		if !matchesQuery(&evaluated, columns, query) {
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
	return rows
}

func matchesAllBaseFilters(row *protocol.BaseRow, filters []protocol.BaseFilterRule) bool {
	for i := range filters {
		if !matchesFilter(row, &filters[i]) {
			return false
		}
	}
	return true
}

func resolveBaseGroupColumnID(sheet *protocol.BaseSheet, view protocol.BaseViewConfig) *string {
	if view.GroupBy != nil {
		if findBaseColumnIndex(sheet.Columns, *view.GroupBy) >= 0 {
			return new(*view.GroupBy)
		}
	}
	if view.Kind == protocol.BaseViewKindBoard {
		return defaultBoardGroupColumn(sheet.Columns)
	}
	return nil
}

func projectBaseViewTimeline(
	view protocol.BaseViewConfig,
	rows []protocol.BaseRow,
	columns []protocol.BaseColumn,
) *protocol.BaseTimeline {
	if view.Kind != protocol.BaseViewKindTimeline {
		return nil
	}
	return &protocol.BaseTimeline{
		Week:  ProjectBaseTimeline(rows, columns, BaseTimelineScaleWeek),
		Month: ProjectBaseTimeline(rows, columns, BaseTimelineScaleMonth),
	}
}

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
	validateUnknownColumns(cells, colsByID, &errs)

	for i := range sheet.Columns {
		col := &sheet.Columns[i]
		if col.Kind == protocol.BaseColumnKindFormula {
			continue
		}
		v := colValidator{col: col, errors: &errs}
		v.validateCell(cells, rowID, existingRows)
	}
	if len(errs) == 0 {
		return nil
	}
	return errs
}

func validateUnknownColumns(cells map[string]protocol.BaseCellValue, colsByID map[string]*protocol.BaseColumn, errs *[]BaseValidationError) {
	cellKeys := make([]string, 0, len(cells))
	for k := range cells {
		cellKeys = append(cellKeys, k)
	}
	sort.Strings(cellKeys)
	for _, colID := range cellKeys {
		if _, ok := colsByID[colID]; !ok {
			*errs = append(*errs, BaseValidationError{
				ColumnID:   colID,
				ColumnName: colID,
				Message:    fmt.Sprintf("unknown column '%s'", colID),
			})
		}
	}
}

func (v *colValidator) validateCell(cells map[string]protocol.BaseCellValue, rowID *string, existingRows []protocol.BaseRow) {
	val, hasCell := cells[v.col.ID]
	var cellPtr *protocol.BaseCellValue
	if hasCell {
		cellPtr = &val
	}
	constraints := v.col.Constraints
	if constraints != nil && constraints.Required != nil && *constraints.Required && CellIsEmpty(cellPtr) {
		v.err("field is required")
		return
	}
	if !hasCell {
		return
	}
	if !isCompatibleCell(v.col.Kind, val) {
		v.err(fmt.Sprintf("cell tag '%s' is incompatible with column kind '%s'", cellTagName(val), v.col.Kind))
		return
	}
	if constraints != nil && constraints.Unique != nil && *constraints.Unique && !CellIsEmpty(cellPtr) {
		v.validateUnique(val, rowID, existingRows)
	}
	switch v.col.Kind {
	case protocol.BaseColumnKindSelect:
		v.validateSelect(val)
	case protocol.BaseColumnKindMultiSelect:
		v.validateMultiSelect(val)
	case protocol.BaseColumnKindNumber:
		v.validateNumber(val)
	case protocol.BaseColumnKindRating:
		v.validateRating(val)
	case protocol.BaseColumnKindProgress:
		v.validateProgress(val)
	case protocol.BaseColumnKindText, protocol.BaseColumnKindUrl:
		v.validateTextOrURL(val)
	case protocol.BaseColumnKindDate:
		v.validateDate(val)
	}
}

func (v *colValidator) validateUnique(val protocol.BaseCellValue, rowID *string, existingRows []protocol.BaseRow) {
	needle := asciiLower(strings.TrimSpace(CellAsText(val)))
	for _, other := range existingRows {
		if rowID != nil && other.ID == *rowID {
			continue
		}
		if otherCell, ok := other.Cells[v.col.ID]; ok {
			if asciiLower(strings.TrimSpace(CellAsText(otherCell))) == needle {
				v.err(fmt.Sprintf("value '%s' must be unique", strings.TrimSpace(CellAsText(val))))
				return
			}
		}
	}
}

func (v *colValidator) validateSelect(val protocol.BaseCellValue) {
	if val.Tag != protocol.BaseCellValueTagText {
		return
	}
	trimmed := strings.TrimSpace(val.Text)
	if trimmed == "" {
		return
	}
	if opts, strict := v.strictOptions(); strict && !hasOptionValue(opts, trimmed) {
		v.errAllowed(fmt.Sprintf("option '%s' is not in allowed options", trimmed), optionValues(opts))
	}
}

func (v *colValidator) validateMultiSelect(val protocol.BaseCellValue) {
	if val.Tag != protocol.BaseCellValueTagStrings {
		return
	}
	if c := v.col.Constraints; c != nil && c.MaxSelected != nil && len(val.Strings) > int(*c.MaxSelected) {
		v.err(fmt.Sprintf("selected %d options, max allowed is %d", len(val.Strings), *c.MaxSelected))
	}
	opts, strict := v.strictOptions()
	if !strict {
		return
	}
	var bad []string
	for _, item := range val.Strings {
		if trimmed := strings.TrimSpace(item); trimmed != "" && !hasOptionValue(opts, trimmed) {
			bad = append(bad, item)
		}
	}
	if len(bad) > 0 {
		v.errAllowed(fmt.Sprintf("invalid multiSelect option(s): %s", strings.Join(bad, ", ")), optionValues(opts))
	}
}

func (v *colValidator) validateNumber(val protocol.BaseCellValue) {
	if val.Tag != protocol.BaseCellValueTagNumber {
		return
	}
	n := float64(val.Number)
	if !isFinite(n) {
		v.err("number must be finite")
		return
	}
	c := v.col.Constraints
	if c == nil {
		return
	}
	if c.Min != nil && n < float64(*c.Min) {
		v.err(fmt.Sprintf("value %v is below minimum %v", n, float64(*c.Min)))
	}
	if c.Max != nil && n > float64(*c.Max) {
		v.err(fmt.Sprintf("value %v exceeds maximum %v", n, float64(*c.Max)))
	}
	if c.Precision != nil {
		prec := *c.Precision
		scaled := n * math.Pow10(int(min(prec, 10)))
		if math.Abs(scaled-math.Round(scaled)) > 1e-6 {
			v.err(fmt.Sprintf("value %v exceeds %d decimal places", n, prec))
		}
	}
}

func (v *colValidator) validateRating(val protocol.BaseCellValue) {
	if val.Tag != protocol.BaseCellValueTagNumber {
		return
	}
	n := float64(val.Number)
	rr := RatingRange(v.col.Constraints)
	minStars, maxStars := float64(rr.Min), float64(rr.Max)
	if !isFinite(n) || n < minStars || n > maxStars {
		v.err(fmt.Sprintf("rating %v must be between %v and %v", n, minStars, maxStars))
	}
}

func (v *colValidator) validateProgress(val protocol.BaseCellValue) {
	switch val.Tag {
	case protocol.BaseCellValueTagProgress:
		if val.Progress == nil {
			return
		}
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
	case protocol.BaseCellValueTagNumber:
		n := float64(val.Number)
		if !isFinite(n) || n < 0.0 || n > 100.0 {
			v.err(fmt.Sprintf("progress %v must be between 0 and 100", n))
		}
	}
}

func (v *colValidator) validateTextOrURL(val protocol.BaseCellValue) {
	if val.Tag != protocol.BaseCellValueTagText {
		return
	}
	charLen := utf8.RuneCountInString(val.Text)
	if c := v.col.Constraints; c != nil {
		if c.MinLen != nil && val.Text != "" && charLen < int(*c.MinLen) {
			v.err(fmt.Sprintf("length %d is shorter than minimum %d", charLen, *c.MinLen))
		}
		if c.MaxLen != nil && charLen > int(*c.MaxLen) {
			v.err(fmt.Sprintf("length %d exceeds maximum %d", charLen, *c.MaxLen))
		}
		if c.Pattern != nil && strings.TrimSpace(*c.Pattern) != "" && val.Text != "" {
			pat := *c.Pattern
			re, err := regexp.Compile(pat)
			if err != nil {
				v.err(fmt.Sprintf("invalid column regex pattern '%s': %v", pat, err))
			} else if !re.MatchString(val.Text) {
				v.err(fmt.Sprintf("value does not match pattern '%s'", pat))
			}
		}
	}
	if v.col.Kind != protocol.BaseColumnKindUrl {
		return
	}
	trimmed := strings.TrimSpace(val.Text)
	if trimmed == "" {
		return
	}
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

func (v *colValidator) validateDate(val protocol.BaseCellValue) {
	start, end, err := parseDateBounds(val)
	if err != nil {
		v.err(err.Error())
		return
	}
	c := v.col.Constraints
	if c == nil {
		return
	}
	if c.MinDate != nil {
		if minD, ok := datePrefix(*c.MinDate); ok && start != nil {
			if s, ok := datePrefix(*start); ok && s < minD {
				v.err(fmt.Sprintf("date %s is before minimum %s", s, minD))
			}
		}
	}
	if c.MaxDate != nil {
		if maxD, ok := datePrefix(*c.MaxDate); ok {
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
