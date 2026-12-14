package durable

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"vibevalley.dev/vibevalley/pkg/db"
)

type sequencedSignal struct {
	insertSeq uint64
	signal    Signal
}

func conversationField(c Conversation, col string) FilterValue {
	switch col {
	case "id":
		return TextFilter(c.ID)
	case "owner_task_id":
		return TextFilter(c.OwnerTaskID)
	case "parent_id":
		return TextFilter(c.ParentID)
	case "fork_entry_seq":
		return IntFilter(c.ForkEntrySeq)
	case "head_seq":
		return IntFilter(c.HeadSeq)
	case "next_seq":
		return IntFilter(c.NextSeq)
	case "provider_affinity":
		return TextFilter(c.ProviderAffinity)
	case "created_at_ms":
		return IntFilter(c.CreatedAtMS)
	case "updated_at_ms":
		return IntFilter(c.UpdatedAtMS)
	default:
		return NullFilter()
	}
}

func taskField(t Task, col string) FilterValue {
	switch col {
	case "id":
		return TextFilter(t.ID)
	case "conversation_id":
		return TextFilter(t.ConversationID)
	case "owner_task_id":
		return TextFilter(t.OwnerTaskID)
	case "dedup_key":
		return TextFilter(t.DedupKey)
	case "kind":
		return TextFilter(t.Kind)
	case "is_model_task":
		return BoolFilter(t.IsModelTask)
	case "status":
		return TextFilter(string(t.Status))
	case "terminal_reason":
		return TextFilter(t.TerminalReason)
	case "restart_count":
		return IntFilter(int64(t.RestartCount))
	case "restart_limit":
		return IntFilter(int64(t.RestartLimit))
	case "phase_name":
		return TextFilter(t.PhaseName)
	case "wake_until_ms":
		return IntFilter(t.WakeUntilMS)
	case "wait_mode":
		if t.WaitMode == nil {
			return TextFilter("")
		}
		return TextFilter(string(*t.WaitMode))
	case "wait_signal_name":
		return TextFilter(t.WaitSignalName)
	case "created_at_ms":
		return IntFilter(t.CreatedAtMS)
	case "updated_at_ms":
		return IntFilter(t.UpdatedAtMS)
	default:
		return NullFilter()
	}
}

func submissionField(s Submission, col string) FilterValue {
	switch col {
	case "id":
		return TextFilter(s.ID)
	case "conversation_id":
		return TextFilter(s.ConversationID)
	case "request_id":
		return TextFilter(s.RequestID)
	case "kind":
		return TextFilter(s.Kind)
	case "status":
		return TextFilter(string(s.Status))
	case "notify_task_id":
		return TextFilter(s.NotifyTaskID)
	case "created_at_ms":
		return IntFilter(s.CreatedAtMS)
	case "updated_at_ms":
		return IntFilter(s.UpdatedAtMS)
	default:
		return NullFilter()
	}
}

func entryField(e Entry, col string) FilterValue {
	switch col {
	case "conversation_id":
		return TextFilter(e.ConversationID)
	case "seq":
		return IntFilter(e.Seq)
	case "kind":
		return TextFilter(e.Kind)
	case "created_at_ms":
		return IntFilter(e.CreatedAtMS)
	default:
		return NullFilter()
	}
}

func documentField(d Document, col string) FilterValue {
	switch col {
	case "scope_kind":
		return TextFilter(d.ScopeKind)
	case "scope_id":
		return TextFilter(d.ScopeID)
	case "doc_kind":
		return TextFilter(d.DocKind)
	case "rev":
		return IntFilter(d.Rev)
	case "updated_at_ms":
		return IntFilter(d.UpdatedAtMS)
	default:
		return NullFilter()
	}
}

func signalField(row sequencedSignal, col string) FilterValue {
	switch col {
	case "id":
		return TextFilter(row.signal.ID)
	case "insert_seq":
		return IntFilter(int64(row.insertSeq))
	case "task_id":
		return TextFilter(row.signal.TaskID)
	case "signal_name":
		return TextFilter(row.signal.SignalName)
	case "signal_key":
		return TextFilter(row.signal.SignalKey)
	case "consumed":
		return BoolFilter(row.signal.Consumed)
	case "consumed_at_ms":
		return IntFilter(row.signal.ConsumedAtMS)
	case "created_at_ms":
		return IntFilter(row.signal.CreatedAtMS)
	default:
		return NullFilter()
	}
}

// Canonical QuerySpecs for standard list operations.

func specDocumentsByKind(scope, kind string) QuerySpec {
	return NewQuerySpec().WhereEq("scope_kind", TextFilter(scope)).WhereEq("doc_kind", TextFilter(kind)).Oldest("scope_id")
}
func specDocumentsByScope(scope, id string) QuerySpec {
	return NewQuerySpec().WhereEq("scope_kind", TextFilter(scope)).WhereEq("scope_id", TextFilter(id)).Oldest("doc_kind")
}
func specConversations() QuerySpec {
	return NewQuerySpec().Oldest("created_at_ms").WithIDTiebreaker("id", SortAsc)
}
func specConversationsByOwnerTask(ownerTaskID string) QuerySpec {
	return NewQuerySpec().WhereEq("owner_task_id", TextFilter(ownerTaskID)).Oldest("created_at_ms").WithIDTiebreaker("id", SortAsc)
}
func specEntriesFrom(conv string, fromSeq int64) QuerySpec {
	return NewQuerySpec().WhereEq("conversation_id", TextFilter(conv)).WhereGte("seq", IntFilter(fromSeq)).Oldest("seq")
}
func specEntriesWithin(conv string, firstSeq, lastSeq int64) QuerySpec {
	return NewQuerySpec().WhereEq("conversation_id", TextFilter(conv)).WhereGte("seq", IntFilter(firstSeq)).WhereLte("seq", IntFilter(lastSeq)).Oldest("seq")
}
func specSubmissions(conv string) QuerySpec {
	return NewQuerySpec().WhereEq("conversation_id", TextFilter(conv)).Oldest("created_at_ms").WithIDTiebreaker("id", SortAsc)
}
func specTasksByConversation(conv string) QuerySpec {
	return NewQuerySpec().WhereEq("conversation_id", TextFilter(conv)).Oldest("created_at_ms").WithIDTiebreaker("id", SortAsc)
}
func specChildren(owner string) QuerySpec {
	return NewQuerySpec().WhereEq("owner_task_id", TextFilter(owner)).Oldest("created_at_ms").WithIDTiebreaker("id", SortAsc)
}
func specTasksByStatus(status TaskStatus) QuerySpec {
	return NewQuerySpec().WhereEq("status", TextFilter(string(status))).Oldest("created_at_ms").WithIDTiebreaker("id", SortAsc)
}
func specActiveTasks() QuerySpec {
	return NewQuerySpec().WhereNe("status", TextFilter(string(TaskTerminal))).Oldest("created_at_ms").WithIDTiebreaker("id", SortAsc)
}
func specSignals(taskID string, includeConsumed bool) QuerySpec {
	return NewQuerySpec().WhereEq("task_id", TextFilter(taskID)).
		When(!includeConsumed, func(q QuerySpec) QuerySpec { return q.WhereEq("consumed", BoolFilter(false)) }).
		Oldest("insert_seq")
}

type preparedQuery struct {
	spec         QuerySpec
	cursorValues []FilterValue
}

func validateColumn(schema *entityQuerySchema, col string) error {
	if slices.Contains(schema.queryableColumns, col) {
		return nil
	}
	return NewError(ErrInvalid, fmt.Sprintf("unknown query column %q for table %q", col, schema.table))
}

func prepareQuery(schema *entityQuerySchema, raw QuerySpec) (preparedQuery, error) {
	for _, pred := range raw.Predicates {
		if err := pred.visitLeaves(func(expr FilterExpr) error {
			if err := validateColumn(schema, expr.Column); err != nil {
				return err
			}
			return expr.Validate()
		}); err != nil {
			return preparedQuery{}, err
		}
	}
	for _, o := range raw.OrderBy {
		if err := validateColumn(schema, o.Column); err != nil {
			return preparedQuery{}, err
		}
	}
	normalized := raw.clone()
	if len(normalized.OrderBy) == 0 {
		normalized.OrderBy = append([]OrderSpec(nil), schema.defaultOrder...)
	} else {
		tieDir := normalized.OrderBy[len(normalized.OrderBy)-1].Dir
		for _, tieCol := range schema.tiebreakers {
			normalized.OrderBy = WithIDTiebreaker(normalized.OrderBy, tieCol, tieDir)
		}
	}
	var cursorVals []FilterValue
	if raw.Cursor != nil {
		decoded, err := decodeCursor(*raw.Cursor, len(normalized.OrderBy))
		if err != nil {
			return preparedQuery{}, err
		}
		cursorVals = decoded
	}
	return preparedQuery{spec: normalized, cursorValues: cursorVals}, nil
}

type cursorEntry struct {
	Type string `json:"t"`
	S    string `json:"s,omitempty"`
	I    int64  `json:"i,omitempty"`
	B    bool   `json:"b,omitempty"`
}

func encodeCursor[T any](row T, orderBy []OrderSpec, lookup func(T, string) FilterValue) string {
	entries := make([]cursorEntry, len(orderBy))
	for i, spec := range orderBy {
		v := lookup(row, spec.Column)
		switch v.Kind {
		case FilterValText:
			entries[i] = cursorEntry{Type: "s", S: v.Text}
		case FilterValInt:
			entries[i] = cursorEntry{Type: "i", I: v.Int}
		case FilterValBool:
			entries[i] = cursorEntry{Type: "b", B: v.Bool}
		default:
			entries[i] = cursorEntry{Type: "n"}
		}
	}
	b, _ := json.Marshal(entries)
	return string(b)
}

func decodeCursor(cursor string, expectedLen int) ([]FilterValue, error) {
	raw := bytes.TrimSpace([]byte(cursor))
	if len(raw) == 0 || raw[0] != '[' {
		return nil, NewError(ErrInvalid, "invalid query cursor: expected JSON array")
	}
	var elems []json.RawMessage
	if err := json.Unmarshal(raw, &elems); err != nil {
		return nil, WrapError(ErrInvalid, "invalid query cursor", err)
	}
	if len(elems) != expectedLen {
		return nil, NewError(ErrInvalid, fmt.Sprintf("query cursor arity mismatch: expected %d, got %d", expectedLen, len(elems)))
	}
	values := make([]FilterValue, len(elems))
	for i, elem := range elems {
		trimmed := bytes.TrimSpace(elem)
		if len(trimmed) == 0 {
			return nil, NewError(ErrInvalid, "query cursor must contain only scalar values")
		}
		switch trimmed[0] {
		case '{':
			var ce cursorEntry
			if err := json.Unmarshal(trimmed, &ce); err != nil {
				return nil, WrapError(ErrInvalid, "invalid query cursor element", err)
			}
			switch ce.Type {
			case "s":
				values[i] = TextFilter(ce.S)
			case "i":
				values[i] = IntFilter(ce.I)
			case "b":
				values[i] = BoolFilter(ce.B)
			default:
				return nil, NewError(ErrInvalid, "query cursor must contain only scalar values")
			}
		case '"':
			var s string
			if err := json.Unmarshal(trimmed, &s); err != nil {
				return nil, WrapError(ErrInvalid, "invalid query cursor string", err)
			}
			values[i] = TextFilter(s)
		case 't', 'f':
			var b bool
			if err := json.Unmarshal(trimmed, &b); err != nil {
				return nil, WrapError(ErrInvalid, "invalid query cursor bool", err)
			}
			values[i] = BoolFilter(b)
		case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
			var n int64
			if err := json.Unmarshal(trimmed, &n); err != nil {
				return nil, WrapError(ErrInvalid, "invalid query cursor int", err)
			}
			values[i] = IntFilter(n)
		default:
			return nil, NewError(ErrInvalid, "query cursor must contain only scalar values")
		}
	}
	return values, nil
}

func isAfterCursor[T any](row T, orderBy []OrderSpec, cursor []FilterValue, lookup func(T, string) FilterValue) bool {
	for i, spec := range orderBy {
		rval, cval := lookup(row, spec.Column), cursor[i]
		var cmp int
		var ok bool
		if spec.Dir == SortAsc {
			cmp, ok = rval.CompareScalar(cval)
		} else {
			cmp, ok = cval.CompareScalar(rval)
		}
		if !ok {
			return false
		}
		if cmp != 0 {
			return cmp > 0
		}
	}
	return false
}

type builtSQL struct {
	sql    string
	params []db.Val
}

func buildSQLQuery(schema *entityQuerySchema, prepared preparedQuery, backend db.Backend) (builtSQL, bool, error) {
	sqlSpec := QuerySpec{
		Predicates: append([]Predicate(nil), prepared.spec.Predicates...),
		OrderBy:    append([]OrderSpec(nil), prepared.spec.OrderBy...),
	}
	applyLimitOffset := func() bool {
		if prepared.spec.Offset != nil && prepared.spec.Limit == nil {
			return true
		}
		sqlSpec.Offset = prepared.spec.Offset
		if prepared.spec.Limit != nil {
			over := *prepared.spec.Limit + 1
			sqlSpec.Limit = &over
		}
		return false
	}

	var needsPostCursorFilter bool
	switch {
	case prepared.cursorValues == nil:
		needsPostCursorFilter = applyLimitOffset()
	case len(prepared.spec.OrderBy) == 1:
		only := prepared.spec.OrderBy[0]
		op := FilterGt
		if only.Dir == SortDesc {
			op = FilterLt
		}
		sqlSpec.Predicates = append(sqlSpec.Predicates, PredLeaf(FilterExpr{only.Column, op, prepared.cursorValues[0]}))
		needsPostCursorFilter = applyLimitOffset()
	default:
		first := prepared.spec.OrderBy[0]
		op := FilterGte
		if first.Dir == SortDesc {
			op = FilterLte
		}
		sqlSpec.Predicates = append(sqlSpec.Predicates, PredLeaf(FilterExpr{first.Column, op, prepared.cursorValues[0]}))
		needsPostCursorFilter = true
	}

	built, err := renderSelectSQL(schema, sqlSpec, backend)
	if err != nil {
		return builtSQL{}, false, err
	}
	return built, needsPostCursorFilter, nil
}

func renderSelectSQL(schema *entityQuerySchema, spec QuerySpec, backend db.Backend) (builtSQL, error) {
	var buf strings.Builder
	buf.WriteString("SELECT ")
	for i, col := range schema.selectColumns {
		if err := db.ValidateIdent(col); err != nil {
			return builtSQL{}, WrapError(ErrInvalid, "invalid select column", err)
		}
		if i > 0 {
			buf.WriteString(", ")
		}
		fmt.Fprintf(&buf, `"%s"`, col)
	}
	fmt.Fprintf(&buf, ` FROM "%s"`, schema.table)

	var params []db.Val
	if len(spec.Predicates) > 0 {
		buf.WriteString(" WHERE ")
		for i, pred := range spec.Predicates {
			if i > 0 {
				buf.WriteString(" AND ")
			}
			if err := renderPredicateSQL(&buf, &params, backend, pred); err != nil {
				return builtSQL{}, err
			}
		}
	}
	if len(params) > db.MaxSQLBindParams {
		return builtSQL{}, NewError(ErrInvalid, fmt.Sprintf("query has %d bind parameters, exceeding %d", len(params), db.MaxSQLBindParams))
	}
	if len(spec.OrderBy) > 0 {
		buf.WriteString(" ORDER BY ")
		for i, o := range spec.OrderBy {
			if err := db.ValidateIdent(o.Column); err != nil {
				return builtSQL{}, WrapError(ErrInvalid, "invalid order column", err)
			}
			if i > 0 {
				buf.WriteString(", ")
			}
			fmt.Fprintf(&buf, `"%s" %s`, o.Column, o.Dir.sql())
		}
	}
	if spec.Limit != nil {
		fmt.Fprintf(&buf, " LIMIT %d", *spec.Limit)
	}
	if spec.Offset != nil {
		fmt.Fprintf(&buf, " OFFSET %d", *spec.Offset)
	}
	return builtSQL{sql: buf.String(), params: params}, nil
}

func renderPredicateSQL(buf *strings.Builder, params *[]db.Val, backend db.Backend, pred Predicate) error {
	switch pred.Kind {
	case PredicateLeaf:
		return renderFilterExprSQL(buf, params, backend, pred.Leaf)
	case PredicateAnd, PredicateOr:
		sep, empty := " AND ", "1 = 1"
		if pred.Kind == PredicateOr {
			sep, empty = " OR ", "1 = 0"
		}
		if len(pred.Children) == 0 {
			buf.WriteString(empty)
			return nil
		}
		if len(pred.Children) == 1 {
			return renderPredicateSQL(buf, params, backend, pred.Children[0])
		}
		buf.WriteByte('(')
		for i, child := range pred.Children {
			if i > 0 {
				buf.WriteString(sep)
			}
			if err := renderPredicateSQL(buf, params, backend, child); err != nil {
				return err
			}
		}
		buf.WriteByte(')')
		return nil
	case PredicateNot:
		buf.WriteString("NOT (")
		if len(pred.Children) > 0 {
			if err := renderPredicateSQL(buf, params, backend, pred.Children[0]); err != nil {
				return err
			}
		} else {
			buf.WriteString("1 = 1")
		}
		buf.WriteByte(')')
		return nil
	default:
		return NewError(ErrInvalid, "unknown predicate kind")
	}
}

func renderInListSQL[T any](buf *strings.Builder, params *[]db.Val, backend db.Backend, col string, vals []T, toVal func(T) db.Val) {
	if len(vals) == 0 {
		buf.WriteString("1 = 0")
		return
	}
	fmt.Fprintf(buf, `"%s" IN (`, col)
	for i, v := range vals {
		if i > 0 {
			buf.WriteString(", ")
		}
		*params = append(*params, toVal(v))
		buf.WriteString(backend.Placeholder(len(*params)))
	}
	buf.WriteByte(')')
}

func renderFilterExprSQL(buf *strings.Builder, params *[]db.Val, backend db.Backend, expr FilterExpr) error {
	if err := db.ValidateIdent(expr.Column); err != nil {
		return WrapError(ErrInvalid, "invalid filter column", err)
	}
	if int(expr.Op) < len(compareOpSQL) && compareOpSQL[expr.Op] != "" {
		*params = append(*params, expr.Value.toDBVal())
		fmt.Fprintf(buf, `"%s" %s %s`, expr.Column, compareOpSQL[expr.Op], backend.Placeholder(len(*params)))
		return nil
	}
	switch expr.Op {
	case FilterIsNull:
		fmt.Fprintf(buf, `"%s" IS NULL`, expr.Column)
	case FilterIsNotNull:
		fmt.Fprintf(buf, `"%s" IS NOT NULL`, expr.Column)
	case FilterStartsWith:
		*params = append(*params, db.TextVal(db.EscapeLike(expr.Value.Text)+"%"))
		fmt.Fprintf(buf, `"%s" LIKE %s ESCAPE '\'`, expr.Column, backend.Placeholder(len(*params)))
	case FilterIn:
		switch expr.Value.Kind {
		case FilterValTextList:
			renderInListSQL(buf, params, backend, expr.Column, expr.Value.TextList, db.TextVal)
		case FilterValIntList:
			renderInListSQL(buf, params, backend, expr.Column, expr.Value.IntList, db.IntVal)
		default:
			return NewError(ErrInvalid, fmt.Sprintf("invalid IN list for column %q", expr.Column))
		}
	default:
		return NewError(ErrInvalid, fmt.Sprintf("unsupported filter op %d", expr.Op))
	}
	return nil
}

func paginateRows[T any](rows []T, prepared preparedQuery, lookup func(T, string) FilterValue, applyCursorAndOffset bool) CursorPage[T] {
	if applyCursorAndOffset {
		if prepared.cursorValues != nil {
			filtered := make([]T, 0, len(rows))
			for _, row := range rows {
				if isAfterCursor(row, prepared.spec.OrderBy, prepared.cursorValues, lookup) {
					filtered = append(filtered, row)
				}
			}
			rows = filtered
		}
		if prepared.spec.Offset != nil {
			off := *prepared.spec.Offset
			if off >= len(rows) {
				rows = []T{}
			} else if off > 0 {
				rows = rows[off:]
			}
		}
	}
	if prepared.spec.Limit != nil {
		limit := *prepared.spec.Limit
		if limit <= 0 {
			return CursorPage[T]{Items: []T{}, HasMore: len(rows) > 0}
		}
		if len(rows) > limit {
			trimmed := rows[:limit]
			cur := encodeCursor(trimmed[len(trimmed)-1], prepared.spec.OrderBy, lookup)
			return CursorPage[T]{Items: trimmed, NextCursor: &cur, HasMore: true}
		}
	}
	if rows == nil {
		rows = []T{}
	}
	return CursorPage[T]{Items: rows}
}
