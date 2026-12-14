package durable

import (
	"fmt"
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

func Asc(col string) OrderSpec  { return OrderSpec{Column: col, Dir: SortAsc} }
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

// FilterOp is a typed SQL filter operator.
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

var compareOpSQL = [...]string{
	FilterEq:  "=",
	FilterNe:  "<>",
	FilterGt:  ">",
	FilterGte: ">=",
	FilterLt:  "<",
	FilterLte: "<=",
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

func (v FilterValue) CompareScalar(other FilterValue) (int, bool) {
	if v.Kind != other.Kind {
		return 0, false
	}
	switch v.Kind {
	case FilterValText:
		return strings.Compare(v.Text, other.Text), true
	case FilterValInt:
		switch {
		case v.Int < other.Int:
			return -1, true
		case v.Int > other.Int:
			return 1, true
		default:
			return 0, true
		}
	case FilterValBool:
		switch {
		case v.Bool == other.Bool:
			return 0, true
		case !v.Bool && other.Bool:
			return -1, true
		default:
			return 1, true
		}
	default:
		return 0, false
	}
}

// FilterExpr is a single typed filter predicate on a column.
type FilterExpr struct {
	Column string
	Op     FilterOp
	Value  FilterValue
}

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

func (p Predicate) visitLeaves(fn func(FilterExpr) error) error {
	if p.Kind == PredicateLeaf {
		return fn(p.Leaf)
	}
	for _, child := range p.Children {
		if err := child.visitLeaves(fn); err != nil {
			return err
		}
	}
	return nil
}

// QuerySpec is a SQL query specification with cursor pagination.
type QuerySpec struct {
	Predicates []Predicate
	OrderBy    []OrderSpec
	Limit      *int
	Offset     *int
	Cursor     *string
}

func NewQuerySpec() QuerySpec { return QuerySpec{} }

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
func (q QuerySpec) Filter(expr FilterExpr) QuerySpec { return q.WherePred(PredLeaf(expr)) }
func (q QuerySpec) WhereEq(col string, val FilterValue) QuerySpec {
	return q.Filter(FilterExpr{col, FilterEq, val})
}
func (q QuerySpec) WhereNe(col string, val FilterValue) QuerySpec {
	return q.Filter(FilterExpr{col, FilterNe, val})
}
func (q QuerySpec) WhereGt(col string, val FilterValue) QuerySpec {
	return q.Filter(FilterExpr{col, FilterGt, val})
}
func (q QuerySpec) WhereGte(col string, val FilterValue) QuerySpec {
	return q.Filter(FilterExpr{col, FilterGte, val})
}
func (q QuerySpec) WhereLt(col string, val FilterValue) QuerySpec {
	return q.Filter(FilterExpr{col, FilterLt, val})
}
func (q QuerySpec) WhereLte(col string, val FilterValue) QuerySpec {
	return q.Filter(FilterExpr{col, FilterLte, val})
}
func (q QuerySpec) WhereIn(col string, val FilterValue) QuerySpec {
	return q.Filter(FilterExpr{col, FilterIn, val})
}
func (q QuerySpec) WhereInStrings(col string, vals []string) QuerySpec {
	return q.WhereIn(col, TextListFilter(vals))
}
func (q QuerySpec) WhereInInts(col string, vals []int64) QuerySpec {
	return q.WhereIn(col, IntListFilter(vals))
}
func (q QuerySpec) WhereStartsWith(col, prefix string) QuerySpec {
	return q.Filter(FilterExpr{col, FilterStartsWith, TextFilter(prefix)})
}
func (q QuerySpec) WhereIsNull(col string) QuerySpec {
	return q.Filter(FilterExpr{col, FilterIsNull, NullFilter()})
}
func (q QuerySpec) WhereIsNotNull(col string) QuerySpec {
	return q.Filter(FilterExpr{col, FilterIsNotNull, NullFilter()})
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
func (q QuerySpec) Order(spec OrderSpec) QuerySpec { return q.OrderByCol(spec.Column, spec.Dir) }
func (q QuerySpec) Latest(col string) QuerySpec    { return q.OrderByCol(col, SortDesc) }
func (q QuerySpec) Oldest(col string) QuerySpec    { return q.OrderByCol(col, SortAsc) }
func (q QuerySpec) WithIDTiebreaker(idCol string, dir SortDir) QuerySpec {
	q.OrderBy = WithIDTiebreaker(append([]OrderSpec(nil), q.OrderBy...), idCol, dir)
	return q
}
func (q QuerySpec) WithLimit(n int) QuerySpec     { q.Limit = &n; return q }
func (q QuerySpec) WithOffset(n int) QuerySpec    { q.Offset = &n; return q }
func (q QuerySpec) WithCursor(c string) QuerySpec { q.Cursor = &c; return q }

// CursorPage is a keyset/cursor-paginated query result page.
type CursorPage[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"nextCursor"`
	HasMore    bool    `json:"hasMore"`
}

func mapCursorPage[T, U any](p CursorPage[T], fn func(T) U) CursorPage[U] {
	items := make([]U, len(p.Items))
	for i, it := range p.Items {
		items[i] = fn(it)
	}
	return CursorPage[U]{Items: items, NextCursor: p.NextCursor, HasMore: p.HasMore}
}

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
