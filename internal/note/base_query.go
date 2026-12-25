package note

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"cmp"
	"slices"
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
		return cellIsEmpty(cellPtr)
	case protocol.BaseFilterOpNotEmpty:
		return !cellIsEmpty(cellPtr)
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
		a, okA := cellAsNumber(*cellPtr)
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
			a, okA := cellAsNumber(*cellPtr)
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
			na, okA = cellAsNumber(ca)
		}
		if hasB {
			nb, okB = cellAsNumber(cb)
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
func buildBaseGroups(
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
func computeBaseSummaries(rows []protocol.BaseRow, summaries []protocol.BaseSummaryConfig) []protocol.BaseSummaryResult {
	out := make([]protocol.BaseSummaryResult, 0, len(summaries))
	for _, cfg := range summaries {
		filled := func() int {
			cnt := 0
			for i := range rows {
				if !cellIsEmpty(rowCell(&rows[i], cfg.ColumnId)) {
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
					if n, ok := cellAsNumber(*c); ok {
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
func projectBaseView(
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
func projectBaseViewDocImpl(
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
		posOf := func(id string) int {
			if p, ok := posMap[id]; ok {
				return p
			}
			return math.MaxInt
		}
		slices.SortStableFunc(columns, func(a, b protocol.BaseColumn) int {
			return cmp.Compare(posOf(a.ID), posOf(b.ID))
		})
	}

	// Rating columns go out with their range resolved, so the page draws the stars the server accepts.
	for i := range columns {
		if columns[i].Kind != protocol.BaseColumnKindRating {
			continue
		}
		rr := ratingRange(columns[i].Constraints)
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
		slices.SortStableFunc(rows, func(a, b protocol.BaseRow) int {
			return compareRows(&a, &b, sorts)
		})
	}

	var groupColID *string
	if view.GroupBy != nil {
		for i := range sheet.Columns {
			if sheet.Columns[i].ID == *view.GroupBy {
				groupColID = new(*view.GroupBy)
				break
			}
		}
	}
	if groupColID == nil && view.Kind == protocol.BaseViewKindBoard {
		groupColID = defaultBoardGroupColumn(sheet.Columns)
	}

	hideEmpty := view.HideEmptyGroups != nil && *view.HideEmptyGroups
	groups := buildBaseGroups(sheet.Columns, rows, groupColID, hideEmpty)

	var summaryCfgs []protocol.BaseSummaryConfig
	if view.Summaries != nil {
		summaryCfgs = *view.Summaries
	}
	summaries := computeBaseSummaries(rows, summaryCfgs)

	var timeline *protocol.BaseTimeline
	if view.Kind == protocol.BaseViewKindTimeline {
		tl := protocol.BaseTimeline{
			Week:  projectBaseTimeline(rows, columns, baseTimelineScaleWeek),
			Month: projectBaseTimeline(rows, columns, baseTimelineScaleMonth),
		}
		timeline = &tl
	}

	var primaryColID *string
	if pcol := primaryColumn(sheet); pcol != nil {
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
