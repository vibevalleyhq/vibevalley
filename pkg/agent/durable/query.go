package durable

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"vibevalley.dev/vibevalley/pkg/db"
)

// SortDir specifies ascending or descending sort direction.
type SortDir uint8

const (
	SortAsc SortDir = iota
	SortDesc
)

func (d SortDir) sql() string {
	if d == SortDesc {
		return "DESC"
	}
	return "ASC"
}

// OrderSpec pairs a queryable column name with a sort direction.
type OrderSpec struct {
	Column string
	Dir    SortDir
}

// Asc returns an ascending OrderSpec for col.
func Asc(col string) OrderSpec { return OrderSpec{Column: col, Dir: SortAsc} }

// Desc returns a descending OrderSpec for col.
func Desc(col string) OrderSpec { return OrderSpec{Column: col, Dir: SortDesc} }

// WithIDTiebreaker appends idCol to orderBy if not already present.
func WithIDTiebreaker(orderBy []OrderSpec, idCol string, dir SortDir) []OrderSpec {
	for _, spec := range orderBy {
		if spec.Column == idCol {
			return orderBy
		}
	}
	return append(orderBy, OrderSpec{Column: idCol, Dir: dir})
}

// FilterOp is a backend-agnostic filter operator.
type FilterOp uint8

const (
	FilterEq FilterOp = iota
	FilterNe
	FilterGt
	FilterGte
	FilterLt
	FilterLte
	FilterIn
	FilterStartsWith
	FilterIsNull
	FilterIsNotNull
)

func (op FilterOp) compareSQL() (string, bool) {
	switch op {
	case FilterEq:
		return "=", true
	case FilterNe:
		return "<>", true
	case FilterGt:
		return ">", true
	case FilterGte:
		return ">=", true
	case FilterLt:
		return "<", true
	case FilterLte:
		return "<=", true
	default:
		return "", false
	}
}

// FilterValueKind discriminates a typed FilterValue.
type FilterValueKind uint8

const (
	FilterValNull FilterValueKind = iota
	FilterValText
	FilterValInt
	FilterValBool
	FilterValTextList
	FilterValIntList
)

// FilterValue is a strongly-typed scalar or list value for FilterExpr predicates and cursors.
type FilterValue struct {
	Kind     FilterValueKind
	Text     string
	Int      int64
	Bool     bool
	TextList []string
	IntList  []int64
}

func TextFilter(s string) FilterValue { return FilterValue{Kind: FilterValText, Text: s} }
func IntFilter(n int64) FilterValue   { return FilterValue{Kind: FilterValInt, Int: n} }
func BoolFilter(b bool) FilterValue   { return FilterValue{Kind: FilterValBool, Bool: b} }
func NullFilter() FilterValue         { return FilterValue{Kind: FilterValNull} }
func TextListFilter(xs []string) FilterValue {
	return FilterValue{Kind: FilterValTextList, TextList: xs}
}
func IntListFilter(xs []int64) FilterValue { return FilterValue{Kind: FilterValIntList, IntList: xs} }

// IsScalar reports whether v is a single scalar value (Text, Int, Bool, or Null).
func (v FilterValue) IsScalar() bool {
	return v.Kind == FilterValText || v.Kind == FilterValInt || v.Kind == FilterValBool || v.Kind == FilterValNull
}

func (v FilterValue) toDBVal() db.Val {
	switch v.Kind {
	case FilterValText:
		return db.TextVal(v.Text)
	case FilterValInt:
		return db.IntVal(v.Int)
	case FilterValBool:
		return db.BoolVal(v.Bool)
	default:
		return db.NullVal()
	}
}

// CompareScalar compares two non-null scalars of matching type.
// Returns (cmp, true) where cmp is -1, 0, +1, or (0, false) if incomparable.
func (v FilterValue) CompareScalar(other FilterValue) (int, bool) {
	if v.Kind != other.Kind {
		return 0, false
	}
	switch v.Kind {
	case FilterValText:
		return strings.Compare(v.Text, other.Text), true
	case FilterValInt:
		if v.Int < other.Int {
			return -1, true
		}
		if v.Int > other.Int {
			return 1, true
		}
		return 0, true
	case FilterValBool:
		if v.Bool == other.Bool {
			return 0, true
		}
		if !v.Bool && other.Bool {
			return -1, true
		}
		return 1, true
	default:
		return 0, false
	}
}

func (v FilterValue) compareForSort(other FilterValue) int {
	if v.Kind == FilterValNull && other.Kind == FilterValNull {
		return 0
	}
	if v.Kind == FilterValNull {
		return -1
	}
	if other.Kind == FilterValNull {
		return 1
	}
	cmp, ok := v.CompareScalar(other)
	if !ok {
		return 0
	}
	return cmp
}

// Matches evaluates `v <op> target` with SQL-aligned NULL semantics.
func (v FilterValue) Matches(op FilterOp, target FilterValue) bool {
	switch op {
	case FilterIsNull:
		return v.Kind == FilterValNull
	case FilterIsNotNull:
		return v.Kind != FilterValNull
	case FilterEq:
		if v.Kind == FilterValNull || target.Kind == FilterValNull {
			return false
		}
		cmp, ok := v.CompareScalar(target)
		return ok && cmp == 0
	case FilterNe:
		if v.Kind == FilterValNull || target.Kind == FilterValNull {
			return false
		}
		cmp, ok := v.CompareScalar(target)
		return ok && cmp != 0
	case FilterGt:
		cmp, ok := v.CompareScalar(target)
		return ok && cmp > 0
	case FilterGte:
		cmp, ok := v.CompareScalar(target)
		return ok && cmp >= 0
	case FilterLt:
		cmp, ok := v.CompareScalar(target)
		return ok && cmp < 0
	case FilterLte:
		cmp, ok := v.CompareScalar(target)
		return ok && cmp <= 0
	case FilterIn:
		if v.Kind == FilterValText && target.Kind == FilterValTextList {
			return slices.Contains(target.TextList, v.Text)
		}
		if v.Kind == FilterValInt && target.Kind == FilterValIntList {
			return slices.Contains(target.IntList, v.Int)
		}
		return false
	case FilterStartsWith:
		if v.Kind == FilterValText && target.Kind == FilterValText {
			return strings.HasPrefix(v.Text, target.Text)
		}
		return false
	default:
		return false
	}
}

// FilterExpr is a single typed filter predicate on a column.
type FilterExpr struct {
	Column string
	Op     FilterOp
	Value  FilterValue
}

// Matches evaluates expr against an actual row field value.
func (e FilterExpr) Matches(actual FilterValue) bool {
	return actual.Matches(e.Op, e.Value)
}

// Validate checks that e.Value matches the arity/type requirements of e.Op.
func (e FilterExpr) Validate() error {
	switch e.Op {
	case FilterIsNull, FilterIsNotNull:
		return nil
	case FilterIn:
		if e.Value.Kind == FilterValTextList || e.Value.Kind == FilterValIntList {
			return nil
		}
		return NewError(ErrInvalid, fmt.Sprintf("invalid filter value for IN on column %q", e.Column))
	case FilterStartsWith:
		if e.Value.Kind == FilterValText {
			return nil
		}
		return NewError(ErrInvalid, fmt.Sprintf("invalid filter value for STARTS_WITH on column %q", e.Column))
	case FilterEq, FilterNe, FilterGt, FilterGte, FilterLt, FilterLte:
		if e.Value.IsScalar() {
			return nil
		}
		return NewError(ErrInvalid, fmt.Sprintf("invalid scalar filter value on column %q", e.Column))
	default:
		return NewError(ErrInvalid, fmt.Sprintf("unknown filter op %d on column %q", e.Op, e.Column))
	}
}

// PredicateKind discriminates nodes in a boolean Predicate tree.
type PredicateKind uint8

const (
	PredicateLeaf PredicateKind = iota
	PredicateAnd
	PredicateOr
	PredicateNot
)

// Predicate is a composable boolean predicate tree (Leaf / And / Or / Not).
type Predicate struct {
	Kind     PredicateKind
	Leaf     FilterExpr
	Children []Predicate
}

func PredLeaf(expr FilterExpr) Predicate   { return Predicate{Kind: PredicateLeaf, Leaf: expr} }
func PredAnd(preds ...Predicate) Predicate { return Predicate{Kind: PredicateAnd, Children: preds} }
func PredOr(preds ...Predicate) Predicate  { return Predicate{Kind: PredicateOr, Children: preds} }
func PredNot(inner Predicate) Predicate {
	return Predicate{Kind: PredicateNot, Children: []Predicate{inner}}
}

func (p Predicate) matchesRow(lookup func(col string) FilterValue) bool {
	switch p.Kind {
	case PredicateLeaf:
		return p.Leaf.Matches(lookup(p.Leaf.Column))
	case PredicateAnd:
		for _, child := range p.Children {
			if !child.matchesRow(lookup) {
				return false
			}
		}
		return true
	case PredicateOr:
		for _, child := range p.Children {
			if child.matchesRow(lookup) {
				return true
			}
		}
		return false
	case PredicateNot:
		if len(p.Children) == 0 {
			return false
		}
		return !p.Children[0].matchesRow(lookup)
	default:
		return false
	}
}

func (p Predicate) visitLeaves(fn func(FilterExpr) error) error {
	switch p.Kind {
	case PredicateLeaf:
		return fn(p.Leaf)
	case PredicateAnd, PredicateOr, PredicateNot:
		for _, child := range p.Children {
			if err := child.visitLeaves(fn); err != nil {
				return err
			}
		}
		return nil
	default:
		return nil
	}
}

// QuerySpec is a backend-agnostic query specification evaluated identically
// across MemoryStorage, JSONLStorage, and SqlStorage.
type QuerySpec struct {
	Predicates []Predicate
	OrderBy    []OrderSpec
	Limit      *int
	Offset     *int
	Cursor     *string
}

// NewQuerySpec returns an empty QuerySpec.
func NewQuerySpec() QuerySpec {
	return QuerySpec{}
}

func (q QuerySpec) clone() QuerySpec {
	cp := QuerySpec{
		Predicates: append([]Predicate(nil), q.Predicates...),
		OrderBy:    append([]OrderSpec(nil), q.OrderBy...),
	}
	if q.Limit != nil {
		v := *q.Limit
		cp.Limit = &v
	}
	if q.Offset != nil {
		v := *q.Offset
		cp.Offset = &v
	}
	if q.Cursor != nil {
		v := *q.Cursor
		cp.Cursor = &v
	}
	return cp
}

func (q QuerySpec) WherePred(pred Predicate) QuerySpec {
	q.Predicates = append(append([]Predicate(nil), q.Predicates...), pred)
	return q
}

func (q QuerySpec) Filter(expr FilterExpr) QuerySpec {
	return q.WherePred(PredLeaf(expr))
}

func (q QuerySpec) WhereEq(col string, val FilterValue) QuerySpec {
	return q.Filter(FilterExpr{Column: col, Op: FilterEq, Value: val})
}

func (q QuerySpec) WhereNe(col string, val FilterValue) QuerySpec {
	return q.Filter(FilterExpr{Column: col, Op: FilterNe, Value: val})
}

func (q QuerySpec) WhereGt(col string, val FilterValue) QuerySpec {
	return q.Filter(FilterExpr{Column: col, Op: FilterGt, Value: val})
}

func (q QuerySpec) WhereGte(col string, val FilterValue) QuerySpec {
	return q.Filter(FilterExpr{Column: col, Op: FilterGte, Value: val})
}

func (q QuerySpec) WhereLt(col string, val FilterValue) QuerySpec {
	return q.Filter(FilterExpr{Column: col, Op: FilterLt, Value: val})
}

func (q QuerySpec) WhereLte(col string, val FilterValue) QuerySpec {
	return q.Filter(FilterExpr{Column: col, Op: FilterLte, Value: val})
}

func (q QuerySpec) WhereIn(col string, val FilterValue) QuerySpec {
	return q.Filter(FilterExpr{Column: col, Op: FilterIn, Value: val})
}

func (q QuerySpec) WhereInStrings(col string, vals []string) QuerySpec {
	return q.Filter(FilterExpr{Column: col, Op: FilterIn, Value: TextListFilter(vals)})
}

func (q QuerySpec) WhereInInts(col string, vals []int64) QuerySpec {
	return q.Filter(FilterExpr{Column: col, Op: FilterIn, Value: IntListFilter(vals)})
}

func (q QuerySpec) WhereStartsWith(col string, prefix string) QuerySpec {
	return q.Filter(FilterExpr{Column: col, Op: FilterStartsWith, Value: TextFilter(prefix)})
}

func (q QuerySpec) WhereIsNull(col string) QuerySpec {
	return q.Filter(FilterExpr{Column: col, Op: FilterIsNull, Value: NullFilter()})
}

func (q QuerySpec) WhereIsNotNull(col string) QuerySpec {
	return q.Filter(FilterExpr{Column: col, Op: FilterIsNotNull, Value: NullFilter()})
}

func (q QuerySpec) When(cond bool, fn func(QuerySpec) QuerySpec) QuerySpec {
	if cond {
		return fn(q)
	}
	return q
}

func (q QuerySpec) OrderByCol(col string, dir SortDir) QuerySpec {
	q.OrderBy = append(append([]OrderSpec(nil), q.OrderBy...), OrderSpec{Column: col, Dir: dir})
	return q
}

func (q QuerySpec) Order(spec OrderSpec) QuerySpec {
	q.OrderBy = append(append([]OrderSpec(nil), q.OrderBy...), spec)
	return q
}

func (q QuerySpec) Latest(col string) QuerySpec {
	return q.OrderByCol(col, SortDesc)
}

func (q QuerySpec) Oldest(col string) QuerySpec {
	return q.OrderByCol(col, SortAsc)
}

func (q QuerySpec) WithIDTiebreaker(idCol string, dir SortDir) QuerySpec {
	q.OrderBy = WithIDTiebreaker(append([]OrderSpec(nil), q.OrderBy...), idCol, dir)
	return q
}

func (q QuerySpec) WithLimit(n int) QuerySpec {
	q.Limit = &n
	return q
}

func (q QuerySpec) WithOffset(n int) QuerySpec {
	q.Offset = &n
	return q
}

func (q QuerySpec) WithCursor(cursor string) QuerySpec {
	q.Cursor = &cursor
	return q
}

func (q QuerySpec) matchesRow(lookup func(col string) FilterValue) bool {
	for _, pred := range q.Predicates {
		if !pred.matchesRow(lookup) {
			return false
		}
	}
	return true
}

func (q QuerySpec) compareRows(lhsLookup, rhsLookup func(col string) FilterValue) int {
	for _, spec := range q.OrderBy {
		lv := lhsLookup(spec.Column)
		rv := rhsLookup(spec.Column)
		var cmp int
		if spec.Dir == SortAsc {
			cmp = lv.compareForSort(rv)
		} else {
			cmp = rv.compareForSort(lv)
		}
		if cmp != 0 {
			return cmp
		}
	}
	return 0
}

// CursorPage is a keyset/cursor-paginated query result page.
type CursorPage[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"nextCursor"`
	HasMore    bool    `json:"hasMore"`
}

func mapCursorPage[T any, U any](p CursorPage[T], fn func(T) U) CursorPage[U] {
	items := make([]U, len(p.Items))
	for i, it := range p.Items {
		items[i] = fn(it)
	}
	return CursorPage[U]{
		Items:      items,
		NextCursor: p.NextCursor,
		HasMore:    p.HasMore,
	}
}

func cursorPageFromOverfetched[T any](items []T, limit int, cursorOf func(T) string) CursorPage[T] {
	if limit <= 0 {
		return CursorPage[T]{
			Items:      []T{},
			NextCursor: nil,
			HasMore:    len(items) > 0,
		}
	}
	if len(items) > limit {
		trimmed := items[:limit]
		cur := cursorOf(trimmed[len(trimmed)-1])
		return CursorPage[T]{
			Items:      trimmed,
			NextCursor: &cur,
			HasMore:    true,
		}
	}
	if items == nil {
		items = []T{}
	}
	return CursorPage[T]{
		Items:      items,
		NextCursor: nil,
		HasMore:    false,
	}
}

// Entity query schemas matching v/agent/src/durable/storage/query.rs verbatim.

type entityQuerySchema struct {
	table            string
	selectColumns    []string
	queryableColumns []string
	defaultOrder     []OrderSpec
	tiebreakers      []string
}

var (
	conversationSchema = entityQuerySchema{
		table:            ConversationTableDef.Name,
		selectColumns:    ConversationTableDef.Columns,
		queryableColumns: []string{"id", "owner_task_id", "parent_id", "fork_entry_seq", "head_seq", "next_seq", "provider_affinity", "created_at_ms", "updated_at_ms"},
		defaultOrder:     []OrderSpec{Asc("created_at_ms"), Asc("id")},
		tiebreakers:      []string{"id"},
	}
	taskSchema = entityQuerySchema{
		table:            TaskTableDef.Name,
		selectColumns:    TaskTableDef.Columns,
		queryableColumns: []string{"id", "conversation_id", "owner_task_id", "dedup_key", "kind", "is_model_task", "status", "terminal_reason", "restart_count", "restart_limit", "phase_name", "wake_until_ms", "wait_mode", "wait_signal_name", "created_at_ms", "updated_at_ms"},
		defaultOrder:     []OrderSpec{Asc("created_at_ms"), Asc("id")},
		tiebreakers:      []string{"id"},
	}
	submissionSchema = entityQuerySchema{
		table:            SubmissionTableDef.Name,
		selectColumns:    SubmissionTableDef.Columns,
		queryableColumns: []string{"id", "conversation_id", "request_id", "kind", "status", "notify_task_id", "created_at_ms", "updated_at_ms"},
		defaultOrder:     []OrderSpec{Asc("created_at_ms"), Asc("id")},
		tiebreakers:      []string{"id"},
	}
	entrySchema = entityQuerySchema{
		table:            EntryTableDef.Name,
		selectColumns:    EntryTableDef.Columns,
		queryableColumns: []string{"conversation_id", "seq", "kind", "created_at_ms"},
		defaultOrder:     []OrderSpec{Asc("conversation_id"), Asc("seq")},
		tiebreakers:      []string{"conversation_id", "seq"},
	}
	documentSchema = entityQuerySchema{
		table:            DocumentTableDef.Name,
		selectColumns:    DocumentTableDef.Columns,
		queryableColumns: []string{"scope_kind", "scope_id", "doc_kind", "rev", "updated_at_ms"},
		defaultOrder:     []OrderSpec{Asc("scope_kind"), Asc("scope_id"), Asc("doc_kind")},
		tiebreakers:      []string{"scope_kind", "scope_id", "doc_kind"},
	}
	signalSchema = entityQuerySchema{
		table:            SignalTableDef.Name,
		selectColumns:    SignalTableDef.Columns,
		queryableColumns: []string{"id", "insert_seq", "task_id", "signal_name", "signal_key", "consumed", "consumed_at_ms", "created_at_ms"},
		defaultOrder:     []OrderSpec{Asc("insert_seq"), Asc("id")},
		tiebreakers:      []string{"id"},
	}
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

// Canonical QuerySpecs for standard list operations shared across all backends.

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
	return NewQuerySpec().
		WhereEq("conversation_id", TextFilter(conv)).
		WhereGte("seq", IntFilter(firstSeq)).
		WhereLte("seq", IntFilter(lastSeq)).
		Oldest("seq")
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
	return NewQuerySpec().
		WhereEq("task_id", TextFilter(taskID)).
		When(!includeConsumed, func(q QuerySpec) QuerySpec {
			return q.WhereEq("consumed", BoolFilter(false))
		}).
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
	return preparedQuery{
		spec:         normalized,
		cursorValues: cursorVals,
	}, nil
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
		rval := lookup(row, spec.Column)
		cval := cursor[i]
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
		if cmp > 0 {
			return true
		}
		if cmp < 0 {
			return false
		}
	}
	return false
}

func evalMemoryQuery[T any](rows []T, schema *entityQuerySchema, spec QuerySpec, lookup func(T, string) FilterValue) (CursorPage[T], error) {
	prepared, err := prepareQuery(schema, spec)
	if err != nil {
		return CursorPage[T]{}, err
	}
	matched := make([]T, 0, len(rows))
	for _, row := range rows {
		if prepared.spec.matchesRow(func(col string) FilterValue { return lookup(row, col) }) {
			matched = append(matched, row)
		}
	}
	sort.SliceStable(matched, func(i, j int) bool {
		return prepared.spec.compareRows(
			func(col string) FilterValue { return lookup(matched[i], col) },
			func(col string) FilterValue { return lookup(matched[j], col) },
		) < 0
	})
	return paginateRows(matched, prepared, lookup, true), nil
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

	var needsPostCursorFilter bool
	switch {
	case prepared.cursorValues == nil:
		if prepared.spec.Offset != nil && prepared.spec.Limit == nil {
			needsPostCursorFilter = true
		} else {
			sqlSpec.Offset = prepared.spec.Offset
			if prepared.spec.Limit != nil {
				over := *prepared.spec.Limit + 1
				sqlSpec.Limit = &over
			}
			needsPostCursorFilter = false
		}
	case len(prepared.spec.OrderBy) == 1:
		only := prepared.spec.OrderBy[0]
		op := FilterGt
		if only.Dir == SortDesc {
			op = FilterLt
		}
		sqlSpec.Predicates = append(sqlSpec.Predicates, PredLeaf(FilterExpr{
			Column: only.Column,
			Op:     op,
			Value:  prepared.cursorValues[0],
		}))
		if prepared.spec.Offset != nil && prepared.spec.Limit == nil {
			needsPostCursorFilter = true
		} else {
			sqlSpec.Offset = prepared.spec.Offset
			if prepared.spec.Limit != nil {
				over := *prepared.spec.Limit + 1
				sqlSpec.Limit = &over
			}
			needsPostCursorFilter = false
		}
	default:
		first := prepared.spec.OrderBy[0]
		op := FilterGte
		if first.Dir == SortDesc {
			op = FilterLte
		}
		sqlSpec.Predicates = append(sqlSpec.Predicates, PredLeaf(FilterExpr{
			Column: first.Column,
			Op:     op,
			Value:  prepared.cursorValues[0],
		}))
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
	case PredicateAnd:
		if len(pred.Children) == 0 {
			buf.WriteString("1 = 1")
			return nil
		}
		if len(pred.Children) == 1 {
			return renderPredicateSQL(buf, params, backend, pred.Children[0])
		}
		buf.WriteByte('(')
		for i, child := range pred.Children {
			if i > 0 {
				buf.WriteString(" AND ")
			}
			if err := renderPredicateSQL(buf, params, backend, child); err != nil {
				return err
			}
		}
		buf.WriteByte(')')
		return nil
	case PredicateOr:
		if len(pred.Children) == 0 {
			buf.WriteString("1 = 0")
			return nil
		}
		if len(pred.Children) == 1 {
			return renderPredicateSQL(buf, params, backend, pred.Children[0])
		}
		buf.WriteByte('(')
		for i, child := range pred.Children {
			if i > 0 {
				buf.WriteString(" OR ")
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

func renderFilterExprSQL(buf *strings.Builder, params *[]db.Val, backend db.Backend, expr FilterExpr) error {
	if err := db.ValidateIdent(expr.Column); err != nil {
		return WrapError(ErrInvalid, "invalid filter column", err)
	}
	if cmpSQL, ok := expr.Op.compareSQL(); ok {
		*params = append(*params, expr.Value.toDBVal())
		fmt.Fprintf(buf, `"%s" %s %s`, expr.Column, cmpSQL, backend.Placeholder(len(*params)))
		return nil
	}
	switch expr.Op {
	case FilterIsNull:
		fmt.Fprintf(buf, `"%s" IS NULL`, expr.Column)
		return nil
	case FilterIsNotNull:
		fmt.Fprintf(buf, `"%s" IS NOT NULL`, expr.Column)
		return nil
	case FilterStartsWith:
		*params = append(*params, db.TextVal(db.EscapeLike(expr.Value.Text)+"%"))
		fmt.Fprintf(buf, `"%s" LIKE %s ESCAPE '\'`, expr.Column, backend.Placeholder(len(*params)))
		return nil
	case FilterIn:
		if expr.Value.Kind == FilterValTextList {
			if len(expr.Value.TextList) == 0 {
				buf.WriteString("1 = 0")
				return nil
			}
			fmt.Fprintf(buf, `"%s" IN (`, expr.Column)
			for i, s := range expr.Value.TextList {
				if i > 0 {
					buf.WriteString(", ")
				}
				*params = append(*params, db.TextVal(s))
				buf.WriteString(backend.Placeholder(len(*params)))
			}
			buf.WriteByte(')')
			return nil
		}
		if expr.Value.Kind == FilterValIntList {
			if len(expr.Value.IntList) == 0 {
				buf.WriteString("1 = 0")
				return nil
			}
			fmt.Fprintf(buf, `"%s" IN (`, expr.Column)
			for i, n := range expr.Value.IntList {
				if i > 0 {
					buf.WriteString(", ")
				}
				*params = append(*params, db.IntVal(n))
				buf.WriteString(backend.Placeholder(len(*params)))
			}
			buf.WriteByte(')')
			return nil
		}
		return NewError(ErrInvalid, fmt.Sprintf("invalid IN list for column %q", expr.Column))
	default:
		return NewError(ErrInvalid, fmt.Sprintf("unsupported filter op %d", expr.Op))
	}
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
		return cursorPageFromOverfetched(rows, *prepared.spec.Limit, func(last T) string {
			return encodeCursor(last, prepared.spec.OrderBy, lookup)
		})
	}
	if rows == nil {
		rows = []T{}
	}
	return CursorPage[T]{
		Items:      rows,
		NextCursor: nil,
		HasMore:    false,
	}
}
