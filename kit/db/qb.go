package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

// ValKind discriminates a typed SQL bind parameter value.
type ValKind uint8

const (
	ValNull ValKind = iota
	ValText
	ValInt
	ValBool
	ValBytes
	ValFloat
)

// Val is a strongly-typed SQL bind value avoiding untyped `any` leakage across domain code.
type Val struct {
	Kind  ValKind
	Text  string
	Int   int64
	Bool  bool
	Bytes []byte
	Float float64
}

func TextVal(s string) Val   { return Val{Kind: ValText, Text: s} }
func IntVal(n int64) Val     { return Val{Kind: ValInt, Int: n} }
func BoolVal(b bool) Val     { return Val{Kind: ValBool, Bool: b} }
func BytesVal(b []byte) Val  { return Val{Kind: ValBytes, Bytes: b} }
func FloatVal(f float64) Val { return Val{Kind: ValFloat, Float: f} }
func NullVal() Val           { return Val{Kind: ValNull} }

func OptTextVal(s *string) Val {
	if s == nil {
		return NullVal()
	}
	return TextVal(*s)
}

func OptIntVal(n *int64) Val {
	if n == nil {
		return NullVal()
	}
	return IntVal(*n)
}

func OptBoolVal(b *bool) Val {
	if b == nil {
		return NullVal()
	}
	return BoolVal(*b)
}

func OptBytesVal(b []byte) Val {
	if b == nil {
		return NullVal()
	}
	return BytesVal(b)
}

// JSONVal marshals v as compact JSON into a ValText parameter.
func JSONVal[T any](v T) (Val, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return Val{}, &CodecError{Msg: "marshal json column", Cause: err}
	}
	return TextVal(string(b)), nil
}

// OptJSONVal marshals v when non-nil or returns NullVal when nil.
func OptJSONVal[T any](v *T) (Val, error) {
	if v == nil {
		return NullVal(), nil
	}
	return JSONVal(*v)
}

func (v Val) toDriverArg() any {
	switch v.Kind {
	case ValNull:
		return nil
	case ValText:
		return v.Text
	case ValInt:
		return v.Int
	case ValBool:
		return v.Bool
	case ValBytes:
		return v.Bytes
	case ValFloat:
		return v.Float
	default:
		return nil
	}
}

func valsToDriverArgs(vals []Val) []any {
	if len(vals) == 0 {
		return nil
	}
	args := make([]any, len(vals))
	for i, v := range vals {
		args[i] = v.toDriverArg()
	}
	return args
}

// ValidateIdent ensures a table or column identifier contains only [A-Za-z0-9_]+.
func ValidateIdent(ident string) error {
	if ident == "" {
		return &BuildError{Msg: "empty SQL identifier"}
	}
	for i := 0; i < len(ident); i++ {
		b := ident[i]
		if !((b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_') {
			return &BuildError{Msg: fmt.Sprintf("invalid SQL identifier %q", ident)}
		}
	}
	return nil
}

// EscapeLike escapes SQL LIKE wildcard characters (\, %, _) using \ as escape char.
func EscapeLike(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\\', '%', '_':
			b.WriteByte('\\')
			b.WriteByte(value[i])
		default:
			b.WriteByte(value[i])
		}
	}
	return b.String()
}

// SortDir specifies ascending or descending sort order.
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

// OrderSpec pairs a column identifier with a sort direction.
type OrderSpec struct {
	Column string
	Dir    SortDir
}

// Col is a compile-time typed column marker.
type Col[T any] struct {
	name string
}

// NewCol creates a typed column handle for the given SQL column name.
func NewCol[T any](name string) Col[T] {
	return Col[T]{name: name}
}

func (c Col[T]) Name() string    { return c.name }
func (c Col[T]) Asc() OrderSpec  { return OrderSpec{Column: c.name, Dir: SortAsc} }
func (c Col[T]) Desc() OrderSpec { return OrderSpec{Column: c.name, Dir: SortDesc} }

// TableDef declares a SQL table name and its exact ordered column list.
type TableDef struct {
	Name    string
	Columns []string
}

// Expected converts TableDef into an ExpectedTable for startup VerifySchema checks.
func (t TableDef) Expected() ExpectedTable {
	cols := make([]string, len(t.Columns))
	copy(cols, t.Columns)
	return ExpectedTable{Name: t.Name, Columns: cols}
}

type whereKind uint8

const (
	whereCompare whereKind = iota
	whereIn
	whereIsNull
	whereIsNotNull
	whereLike
	whereAnd
	whereOr
	whereNot
)

type whereClause struct {
	kind    whereKind
	col     string
	op      string
	val     Val
	vals    []Val
	pattern string
	escape  bool
	sub     []whereClause
}

func renderClause(sqlBuf *strings.Builder, params *[]Val, backend Backend, c whereClause) error {
	switch c.kind {
	case whereCompare:
		if err := ValidateIdent(c.col); err != nil {
			return err
		}
		*params = append(*params, c.val)
		fmt.Fprintf(sqlBuf, `"%s" %s %s`, c.col, c.op, backend.Placeholder(len(*params)))
	case whereIn:
		if err := ValidateIdent(c.col); err != nil {
			return err
		}
		if len(c.vals) == 0 {
			sqlBuf.WriteString("1 = 0")
			return nil
		}
		fmt.Fprintf(sqlBuf, `"%s" IN (`, c.col)
		for i, v := range c.vals {
			if i > 0 {
				sqlBuf.WriteString(", ")
			}
			*params = append(*params, v)
			sqlBuf.WriteString(backend.Placeholder(len(*params)))
		}
		sqlBuf.WriteByte(')')
	case whereIsNull:
		if err := ValidateIdent(c.col); err != nil {
			return err
		}
		fmt.Fprintf(sqlBuf, `"%s" IS NULL`, c.col)
	case whereIsNotNull:
		if err := ValidateIdent(c.col); err != nil {
			return err
		}
		fmt.Fprintf(sqlBuf, `"%s" IS NOT NULL`, c.col)
	case whereLike:
		if err := ValidateIdent(c.col); err != nil {
			return err
		}
		*params = append(*params, TextVal(c.pattern))
		fmt.Fprintf(sqlBuf, `"%s" LIKE %s`, c.col, backend.Placeholder(len(*params)))
		if c.escape {
			sqlBuf.WriteString(` ESCAPE '\'`)
		}
	case whereAnd:
		if len(c.sub) == 0 {
			sqlBuf.WriteString("1 = 1")
		} else if len(c.sub) == 1 {
			return renderClause(sqlBuf, params, backend, c.sub[0])
		} else {
			sqlBuf.WriteByte('(')
			for i, item := range c.sub {
				if i > 0 {
					sqlBuf.WriteString(" AND ")
				}
				if err := renderClause(sqlBuf, params, backend, item); err != nil {
					return err
				}
			}
			sqlBuf.WriteByte(')')
		}
	case whereOr:
		if len(c.sub) == 0 {
			sqlBuf.WriteString("1 = 0")
		} else if len(c.sub) == 1 {
			return renderClause(sqlBuf, params, backend, c.sub[0])
		} else {
			sqlBuf.WriteByte('(')
			for i, item := range c.sub {
				if i > 0 {
					sqlBuf.WriteString(" OR ")
				}
				if err := renderClause(sqlBuf, params, backend, item); err != nil {
					return err
				}
			}
			sqlBuf.WriteByte(')')
		}
	case whereNot:
		sqlBuf.WriteString("NOT (")
		if len(c.sub) > 0 {
			if err := renderClause(sqlBuf, params, backend, c.sub[0]); err != nil {
				return err
			}
		} else {
			sqlBuf.WriteString("1 = 1")
		}
		sqlBuf.WriteByte(')')
	}
	return nil
}

func renderWhere(sqlBuf *strings.Builder, params *[]Val, backend Backend, clauses []whereClause) error {
	if len(clauses) == 0 {
		return nil
	}
	sqlBuf.WriteString(" WHERE ")
	for i, c := range clauses {
		if i > 0 {
			sqlBuf.WriteString(" AND ")
		}
		if err := renderClause(sqlBuf, params, backend, c); err != nil {
			return err
		}
	}
	if len(*params) > MaxSQLBindParams {
		return &BuildError{Msg: fmt.Sprintf("query has %d bind parameters, exceeding MaxSQLBindParams (%d)", len(*params), MaxSQLBindParams)}
	}
	return nil
}

func appendReturningCols(sqlBuf *strings.Builder, cols []string) error {
	sqlBuf.WriteString(" RETURNING ")
	for i, col := range cols {
		if err := ValidateIdent(col); err != nil {
			return err
		}
		if i > 0 {
			sqlBuf.WriteString(", ")
		}
		fmt.Fprintf(sqlBuf, `"%s"`, col)
	}
	return nil
}

// Query is a thin typed SQL query builder bound to a TableDef (no ORM, no reflection).
type Query struct {
	def      TableDef
	distinct bool
	wheres   []whereClause
	orders   []OrderSpec
	limit    *int
	offset   *int
	err      error
}

// From starts a fluent Query targeting def.
func From(def TableDef) *Query {
	return &Query{def: def}
}

func (q *Query) Distinct() *Query {
	q.distinct = true
	return q
}

func (q *Query) WhereEq(col string, val Val) *Query {
	q.wheres = append(q.wheres, whereClause{kind: whereCompare, col: col, op: "=", val: val})
	return q
}

func (q *Query) WhereNe(col string, val Val) *Query {
	q.wheres = append(q.wheres, whereClause{kind: whereCompare, col: col, op: "<>", val: val})
	return q
}

func (q *Query) WhereGt(col string, val Val) *Query {
	q.wheres = append(q.wheres, whereClause{kind: whereCompare, col: col, op: ">", val: val})
	return q
}

func (q *Query) WhereGte(col string, val Val) *Query {
	q.wheres = append(q.wheres, whereClause{kind: whereCompare, col: col, op: ">=", val: val})
	return q
}

func (q *Query) WhereLt(col string, val Val) *Query {
	q.wheres = append(q.wheres, whereClause{kind: whereCompare, col: col, op: "<", val: val})
	return q
}

func (q *Query) WhereLte(col string, val Val) *Query {
	q.wheres = append(q.wheres, whereClause{kind: whereCompare, col: col, op: "<=", val: val})
	return q
}

func (q *Query) WhereIn(col string, vals []Val) *Query {
	q.wheres = append(q.wheres, whereClause{kind: whereIn, col: col, vals: vals})
	return q
}

func (q *Query) WhereInStrings(col string, vals []string) *Query {
	bound := make([]Val, len(vals))
	for i, s := range vals {
		bound[i] = TextVal(s)
	}
	return q.WhereIn(col, bound)
}

func (q *Query) WhereInInts(col string, vals []int64) *Query {
	bound := make([]Val, len(vals))
	for i, n := range vals {
		bound[i] = IntVal(n)
	}
	return q.WhereIn(col, bound)
}

func (q *Query) WhereNull(col string) *Query {
	q.wheres = append(q.wheres, whereClause{kind: whereIsNull, col: col})
	return q
}

func (q *Query) WhereNotNull(col string) *Query {
	q.wheres = append(q.wheres, whereClause{kind: whereIsNotNull, col: col})
	return q
}

func (q *Query) WhereLike(col string, pattern string) *Query {
	q.wheres = append(q.wheres, whereClause{kind: whereLike, col: col, pattern: pattern, escape: false})
	return q
}

func (q *Query) WhereStartsWith(col string, prefix string) *Query {
	q.wheres = append(q.wheres, whereClause{kind: whereLike, col: col, pattern: EscapeLike(prefix) + "%", escape: true})
	return q
}

// WhereAny groups sub-clauses with logical OR: (a OR b OR ...).
func (q *Query) WhereAny(fn func(*Query)) *Query {
	sub := From(q.def)
	fn(sub)
	if q.err == nil && sub.err != nil {
		q.err = sub.err
	}
	if len(sub.wheres) > 0 {
		q.wheres = append(q.wheres, whereClause{kind: whereOr, sub: sub.wheres})
	}
	return q
}

// WhereAll groups sub-clauses with logical AND: (a AND b AND ...).
func (q *Query) WhereAll(fn func(*Query)) *Query {
	sub := From(q.def)
	fn(sub)
	if q.err == nil && sub.err != nil {
		q.err = sub.err
	}
	if len(sub.wheres) > 0 {
		q.wheres = append(q.wheres, whereClause{kind: whereAnd, sub: sub.wheres})
	}
	return q
}

// WhereNot negates a group of sub-clauses: NOT (...).
func (q *Query) WhereNot(fn func(*Query)) *Query {
	sub := From(q.def)
	fn(sub)
	if q.err == nil && sub.err != nil {
		q.err = sub.err
	}
	if len(sub.wheres) == 1 {
		q.wheres = append(q.wheres, whereClause{kind: whereNot, sub: sub.wheres})
	} else if len(sub.wheres) > 1 {
		q.wheres = append(q.wheres, whereClause{kind: whereNot, sub: []whereClause{{kind: whereAnd, sub: sub.wheres}}})
	}
	return q
}

// When conditionally applies fn when cond is true.
func (q *Query) When(cond bool, fn func(*Query)) *Query {
	if cond {
		fn(q)
	}
	return q
}

func (q *Query) OrderAsc(col string) *Query {
	q.orders = append(q.orders, OrderSpec{Column: col, Dir: SortAsc})
	return q
}

func (q *Query) OrderDesc(col string) *Query {
	q.orders = append(q.orders, OrderSpec{Column: col, Dir: SortDesc})
	return q
}

func (q *Query) Limit(n int) *Query {
	q.limit = &n
	return q
}

func (q *Query) Offset(n int) *Query {
	q.offset = &n
	return q
}

// BuildSelect renders SELECT <cols> FROM <table> ... for backend.
func (q *Query) BuildSelect(backend Backend, cols []string) (string, []Val, error) {
	if q.err != nil {
		return "", nil, q.err
	}
	if len(cols) == 0 {
		cols = q.def.Columns
	}
	if len(cols) == 0 {
		return "", nil, &BuildError{Msg: "SELECT query requires at least one column"}
	}
	if err := ValidateIdent(q.def.Name); err != nil {
		return "", nil, err
	}
	var sqlBuf strings.Builder
	if q.distinct {
		sqlBuf.WriteString("SELECT DISTINCT ")
	} else {
		sqlBuf.WriteString("SELECT ")
	}
	for i, col := range cols {
		if err := ValidateIdent(col); err != nil {
			return "", nil, err
		}
		if i > 0 {
			sqlBuf.WriteString(", ")
		}
		fmt.Fprintf(&sqlBuf, `"%s"`, col)
	}
	fmt.Fprintf(&sqlBuf, ` FROM "%s"`, q.def.Name)
	var params []Val
	if err := renderWhere(&sqlBuf, &params, backend, q.wheres); err != nil {
		return "", nil, err
	}
	if len(q.orders) > 0 {
		sqlBuf.WriteString(" ORDER BY ")
		for i, o := range q.orders {
			if err := ValidateIdent(o.Column); err != nil {
				return "", nil, err
			}
			if i > 0 {
				sqlBuf.WriteString(", ")
			}
			fmt.Fprintf(&sqlBuf, `"%s" %s`, o.Column, o.Dir.sql())
		}
	}
	if q.limit != nil {
		fmt.Fprintf(&sqlBuf, " LIMIT %d", *q.limit)
	}
	if q.offset != nil {
		fmt.Fprintf(&sqlBuf, " OFFSET %d", *q.offset)
	}
	return sqlBuf.String(), params, nil
}

// QueryRows executes the SELECT query and returns *sql.Rows.
func (q *Query) QueryRows(ctx context.Context, exec Executor, cols ...string) (*sql.Rows, error) {
	sqlStr, params, err := q.BuildSelect(exec.Backend(), cols)
	if err != nil {
		return nil, err
	}
	return exec.QueryVal(ctx, sqlStr, params...)
}

// Count returns SELECT COUNT(*) matching this query's WHERE clauses.
func (q *Query) Count(ctx context.Context, exec Executor) (int64, error) {
	if q.err != nil {
		return 0, q.err
	}
	if err := ValidateIdent(q.def.Name); err != nil {
		return 0, err
	}
	var sqlBuf strings.Builder
	fmt.Fprintf(&sqlBuf, `SELECT COUNT(*) FROM "%s"`, q.def.Name)
	var params []Val
	if err := renderWhere(&sqlBuf, &params, exec.Backend(), q.wheres); err != nil {
		return 0, err
	}
	var n int64
	if err := exec.QueryRowVal(ctx, sqlBuf.String(), params...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// Exists reports whether at least one row matches this query's WHERE clauses.
func (q *Query) Exists(ctx context.Context, exec Executor) (bool, error) {
	if q.err != nil {
		return false, q.err
	}
	if err := ValidateIdent(q.def.Name); err != nil {
		return false, err
	}
	var sqlBuf strings.Builder
	fmt.Fprintf(&sqlBuf, `SELECT 1 FROM "%s"`, q.def.Name)
	var params []Val
	if err := renderWhere(&sqlBuf, &params, exec.Backend(), q.wheres); err != nil {
		return false, err
	}
	sqlBuf.WriteString(" LIMIT 1")
	var one int
	err := exec.QueryRowVal(ctx, sqlBuf.String(), params...).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// MaxInt64 returns SELECT MAX("<col>") over matching rows (nil if no non-null rows).
func (q *Query) MaxInt64(ctx context.Context, exec Executor, col string) (*int64, error) {
	if q.err != nil {
		return nil, q.err
	}
	if err := ValidateIdent(q.def.Name); err != nil {
		return nil, err
	}
	if err := ValidateIdent(col); err != nil {
		return nil, err
	}
	var sqlBuf strings.Builder
	fmt.Fprintf(&sqlBuf, `SELECT MAX("%s") FROM "%s"`, col, q.def.Name)
	var params []Val
	if err := renderWhere(&sqlBuf, &params, exec.Backend(), q.wheres); err != nil {
		return nil, err
	}
	var v sql.NullInt64
	if err := exec.QueryRowVal(ctx, sqlBuf.String(), params...).Scan(&v); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	if !v.Valid {
		return nil, nil
	}
	n := v.Int64
	return &n, nil
}

// Delete deletes matching rows and returns rows affected.
func (q *Query) Delete(ctx context.Context, exec Executor) (int64, error) {
	if q.err != nil {
		return 0, q.err
	}
	if len(q.orders) > 0 || q.limit != nil || q.offset != nil {
		return 0, &BuildError{Msg: "DELETE does not support ORDER BY, LIMIT, or OFFSET"}
	}
	if err := ValidateIdent(q.def.Name); err != nil {
		return 0, err
	}
	var sqlBuf strings.Builder
	fmt.Fprintf(&sqlBuf, `DELETE FROM "%s"`, q.def.Name)
	var params []Val
	if err := renderWhere(&sqlBuf, &params, exec.Backend(), q.wheres); err != nil {
		return 0, err
	}
	res, err := exec.ExecVal(ctx, sqlBuf.String(), params...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

type setOpKind uint8

const (
	setValue setOpKind = iota
	setIncrement
	setCol
)

type setOp struct {
	kind  setOpKind
	col   string
	val   Val
	delta int64
	src   string
}

// RowSetter collects column assignments for INSERT, UPSERT, UPDATE, and UPDATE CAS.
type RowSetter struct {
	ops []setOp
	err error
}

// NewSetter creates an empty RowSetter.
func NewSetter() *RowSetter { return &RowSetter{} }

func (s *RowSetter) Set(col string, val Val) *RowSetter {
	if s.err == nil {
		s.ops = append(s.ops, setOp{kind: setValue, col: col, val: val})
	}
	return s
}

func (s *RowSetter) SetErr(col string, val Val, err error) *RowSetter {
	if s.err == nil {
		if err != nil {
			s.err = err
		} else {
			s.ops = append(s.ops, setOp{kind: setValue, col: col, val: val})
		}
	}
	return s
}

func (s *RowSetter) Increment(col string, delta int64) *RowSetter {
	if s.err == nil {
		s.ops = append(s.ops, setOp{kind: setIncrement, col: col, delta: delta})
	}
	return s
}

func (s *RowSetter) SetCol(dst, src string) *RowSetter {
	if s.err == nil {
		s.ops = append(s.ops, setOp{kind: setCol, col: dst, src: src})
	}
	return s
}

func (s *RowSetter) When(cond bool, fn func(*RowSetter)) *RowSetter {
	if cond {
		fn(s)
	}
	return s
}

// BuildInsert renders INSERT INTO <table> (...) VALUES (...) [RETURNING ...].
func BuildInsert(backend Backend, def TableDef, setter *RowSetter, returning bool) (string, []Val, error) {
	if setter == nil || setter.err != nil {
		if setter != nil {
			return "", nil, setter.err
		}
		return "", nil, &BuildError{Msg: "INSERT requires a non-nil RowSetter"}
	}
	if err := ValidateIdent(def.Name); err != nil {
		return "", nil, err
	}
	if len(setter.ops) == 0 {
		return "", nil, &BuildError{Msg: "INSERT requires at least one column"}
	}
	var sqlBuf strings.Builder
	fmt.Fprintf(&sqlBuf, `INSERT INTO "%s" (`, def.Name)
	params := make([]Val, 0, len(setter.ops))
	for i, op := range setter.ops {
		if op.kind != setValue {
			return "", nil, &BuildError{Msg: "only Set() is valid inside INSERT"}
		}
		if err := ValidateIdent(op.col); err != nil {
			return "", nil, err
		}
		if i > 0 {
			sqlBuf.WriteString(", ")
		}
		fmt.Fprintf(&sqlBuf, `"%s"`, op.col)
		params = append(params, op.val)
	}
	sqlBuf.WriteString(") VALUES (")
	for i := range params {
		if i > 0 {
			sqlBuf.WriteString(", ")
		}
		sqlBuf.WriteString(backend.Placeholder(i + 1))
	}
	sqlBuf.WriteByte(')')
	if returning {
		if err := appendReturningCols(&sqlBuf, def.Columns); err != nil {
			return "", nil, err
		}
	}
	return sqlBuf.String(), params, nil
}

// ExecInsert executes an INSERT statement and returns rows affected.
func ExecInsert(ctx context.Context, exec Executor, def TableDef, setter *RowSetter) (int64, error) {
	sqlStr, params, err := BuildInsert(exec.Backend(), def, setter, false)
	if err != nil {
		return 0, err
	}
	res, err := exec.ExecVal(ctx, sqlStr, params...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

type conflictOpKind uint8

const (
	conflictExcluded conflictOpKind = iota
	conflictIncrement
	conflictValue
	conflictRaw
)

type conflictOp struct {
	kind  conflictOpKind
	col   string
	delta int64
	val   Val
	expr  string
}

// UpsertSpec configures ON CONFLICT (...) [WHERE ...] DO NOTHING | DO UPDATE SET ...
type UpsertSpec struct {
	targetWhere string
	ops         []conflictOp
	err         error
}

func NewUpsertSpec() *UpsertSpec { return &UpsertSpec{} }

func (u *UpsertSpec) TargetWhere(predicate string) *UpsertSpec {
	u.targetWhere = predicate
	return u
}

func (u *UpsertSpec) UpdateCols(cols ...string) *UpsertSpec {
	for _, c := range cols {
		u.ops = append(u.ops, conflictOp{kind: conflictExcluded, col: c})
	}
	return u
}

func (u *UpsertSpec) Increment(col string, delta int64) *UpsertSpec {
	u.ops = append(u.ops, conflictOp{kind: conflictIncrement, col: col, delta: delta})
	return u
}

func (u *UpsertSpec) SetVal(col string, val Val) *UpsertSpec {
	u.ops = append(u.ops, conflictOp{kind: conflictValue, col: col, val: val})
	return u
}

func (u *UpsertSpec) SetRaw(col string, sqlExpr string) *UpsertSpec {
	u.ops = append(u.ops, conflictOp{kind: conflictRaw, col: col, expr: sqlExpr})
	return u
}

func (u *UpsertSpec) bindCount() int {
	n := 0
	for _, op := range u.ops {
		if op.kind == conflictIncrement || op.kind == conflictValue {
			n++
		}
	}
	return n
}

func renderOnConflict(sqlBuf *strings.Builder, params *[]Val, backend Backend, tableName string, conflictCols []string, spec *UpsertSpec) error {
	if len(conflictCols) == 0 {
		sqlBuf.WriteString(" ON CONFLICT")
	} else {
		sqlBuf.WriteString(" ON CONFLICT (")
		for i, c := range conflictCols {
			if err := ValidateIdent(c); err != nil {
				return err
			}
			if i > 0 {
				sqlBuf.WriteString(", ")
			}
			fmt.Fprintf(sqlBuf, `"%s"`, c)
		}
		sqlBuf.WriteByte(')')
	}
	if spec != nil && spec.targetWhere != "" {
		fmt.Fprintf(sqlBuf, " WHERE %s", spec.targetWhere)
	}
	if spec == nil || len(spec.ops) == 0 {
		sqlBuf.WriteString(" DO NOTHING")
	} else {
		sqlBuf.WriteString(" DO UPDATE SET ")
		for i, op := range spec.ops {
			if i > 0 {
				sqlBuf.WriteString(", ")
			}
			if err := ValidateIdent(op.col); err != nil {
				return err
			}
			switch op.kind {
			case conflictExcluded:
				fmt.Fprintf(sqlBuf, `"%s" = EXCLUDED."%s"`, op.col, op.col)
			case conflictIncrement:
				*params = append(*params, IntVal(op.delta))
				fmt.Fprintf(sqlBuf, `"%s" = "%s"."%s" + %s`, op.col, tableName, op.col, backend.Placeholder(len(*params)))
			case conflictValue:
				*params = append(*params, op.val)
				fmt.Fprintf(sqlBuf, `"%s" = %s`, op.col, backend.Placeholder(len(*params)))
			case conflictRaw:
				fmt.Fprintf(sqlBuf, `"%s" = %s`, op.col, op.expr)
			}
		}
	}
	if len(*params) > MaxSQLBindParams {
		return &BuildError{Msg: fmt.Sprintf("upsert has %d bind parameters, exceeding MaxSQLBindParams (%d)", len(*params), MaxSQLBindParams)}
	}
	return nil
}

// BuildUpsert renders INSERT ... ON CONFLICT ... [RETURNING ...].
func BuildUpsert(backend Backend, def TableDef, conflictCols []string, setter *RowSetter, spec *UpsertSpec, returning bool) (string, []Val, error) {
	if spec != nil && spec.err != nil {
		return "", nil, spec.err
	}
	baseSQL, params, err := BuildInsert(backend, def, setter, false)
	if err != nil {
		return "", nil, err
	}
	var sqlBuf strings.Builder
	sqlBuf.WriteString(baseSQL)
	if err := renderOnConflict(&sqlBuf, &params, backend, def.Name, conflictCols, spec); err != nil {
		return "", nil, err
	}
	if returning {
		if err := appendReturningCols(&sqlBuf, def.Columns); err != nil {
			return "", nil, err
		}
	}
	return sqlBuf.String(), params, nil
}

// ExecUpsert executes an INSERT ... ON CONFLICT statement and returns rows affected.
func ExecUpsert(ctx context.Context, exec Executor, def TableDef, conflictCols []string, setter *RowSetter, spec *UpsertSpec) (int64, error) {
	sqlStr, params, err := BuildUpsert(exec.Backend(), def, conflictCols, setter, spec, false)
	if err != nil {
		return 0, err
	}
	res, err := exec.ExecVal(ctx, sqlStr, params...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ExecInsertAll batch-inserts items in chunks strictly obeying MaxSQLBindParams (900).
func ExecInsertAll[T any](ctx context.Context, exec Executor, def TableDef, items []T, build func(*RowSetter, T)) (int64, error) {
	return ExecInsertAllOnConflict(ctx, exec, def, nil, items, build, nil, false)
}

// ExecInsertAllOnConflict batch-upserts items in chunks strictly obeying MaxSQLBindParams (900).
// When useOnConflict is false, executes plain multi-row INSERT.
func ExecInsertAllOnConflict[T any](
	ctx context.Context,
	exec Executor,
	def TableDef,
	conflictCols []string,
	items []T,
	build func(*RowSetter, T),
	spec *UpsertSpec,
	useOnConflict bool,
) (int64, error) {
	if len(items) == 0 {
		return 0, nil
	}
	if err := ValidateIdent(def.Name); err != nil {
		return 0, err
	}
	if spec != nil && spec.err != nil {
		return 0, spec.err
	}

	type rowPair struct {
		col string
		val Val
	}
	rows := make([][]rowPair, 0, len(items))
	var cols []string

	for idx, item := range items {
		setter := NewSetter()
		build(setter, item)
		if setter.err != nil {
			return 0, setter.err
		}
		if len(setter.ops) == 0 {
			return 0, &BuildError{Msg: "batch insert requires at least one column"}
		}
		pairs := make([]rowPair, len(setter.ops))
		for i, op := range setter.ops {
			if op.kind != setValue {
				return 0, &BuildError{Msg: "only Set() is valid inside batch insert"}
			}
			if err := ValidateIdent(op.col); err != nil {
				return 0, err
			}
			pairs[i] = rowPair{col: op.col, val: op.val}
		}
		if idx == 0 {
			cols = make([]string, len(pairs))
			for i, p := range pairs {
				cols[i] = p.col
			}
		} else {
			if len(pairs) != len(cols) {
				return 0, &BuildError{Msg: "batch insert rows must set identical columns in the same order"}
			}
			for i, p := range pairs {
				if p.col != cols[i] {
					return 0, &BuildError{Msg: "batch insert rows must set identical columns in the same order"}
				}
			}
		}
		rows = append(rows, pairs)
	}

	extraBinds := 0
	if useOnConflict && spec != nil {
		extraBinds = spec.bindCount()
	}
	avail := MaxSQLBindParams - extraBinds
	if avail < len(cols) {
		avail = len(cols)
	}
	chunkSize := avail / len(cols)
	if chunkSize < 1 {
		chunkSize = 1
	}

	backend := exec.Backend()
	var total int64
	for start := 0; start < len(rows); start += chunkSize {
		end := start + chunkSize
		if end > len(rows) {
			end = len(rows)
		}
		chunk := rows[start:end]

		var sqlBuf strings.Builder
		fmt.Fprintf(&sqlBuf, `INSERT INTO "%s" (`, def.Name)
		for i, c := range cols {
			if i > 0 {
				sqlBuf.WriteString(", ")
			}
			fmt.Fprintf(&sqlBuf, `"%s"`, c)
		}
		sqlBuf.WriteString(") VALUES ")
		params := make([]Val, 0, len(chunk)*len(cols)+extraBinds)
		for ri, r := range chunk {
			if ri > 0 {
				sqlBuf.WriteString(", ")
			}
			sqlBuf.WriteByte('(')
			for ci, p := range r {
				if ci > 0 {
					sqlBuf.WriteString(", ")
				}
				params = append(params, p.val)
				sqlBuf.WriteString(backend.Placeholder(len(params)))
			}
			sqlBuf.WriteByte(')')
		}
		if useOnConflict {
			if err := renderOnConflict(&sqlBuf, &params, backend, def.Name, conflictCols, spec); err != nil {
				return total, err
			}
		}
		res, err := exec.ExecVal(ctx, sqlBuf.String(), params...)
		if err != nil {
			return total, err
		}
		aff, err := res.RowsAffected()
		if err != nil {
			return total, err
		}
		total += aff
	}
	return total, nil
}

// BuildUpdate renders UPDATE <table> SET ... WHERE ... [RETURNING ...].
func BuildUpdate(backend Backend, q *Query, setter *RowSetter, returning bool) (string, []Val, error) {
	if q.err != nil {
		return "", nil, q.err
	}
	if setter == nil || setter.err != nil {
		if setter != nil {
			return "", nil, setter.err
		}
		return "", nil, &BuildError{Msg: "UPDATE requires a non-nil RowSetter"}
	}
	if err := ValidateIdent(q.def.Name); err != nil {
		return "", nil, err
	}
	if len(setter.ops) == 0 {
		return "", nil, &BuildError{Msg: "UPDATE requires at least one assignment"}
	}
	var sqlBuf strings.Builder
	fmt.Fprintf(&sqlBuf, `UPDATE "%s" SET `, q.def.Name)
	var params []Val
	for i, op := range setter.ops {
		if i > 0 {
			sqlBuf.WriteString(", ")
		}
		if err := ValidateIdent(op.col); err != nil {
			return "", nil, err
		}
		switch op.kind {
		case setValue:
			params = append(params, op.val)
			fmt.Fprintf(&sqlBuf, `"%s" = %s`, op.col, backend.Placeholder(len(params)))
		case setIncrement:
			params = append(params, IntVal(op.delta))
			fmt.Fprintf(&sqlBuf, `"%s" = "%s" + %s`, op.col, op.col, backend.Placeholder(len(params)))
		case setCol:
			if err := ValidateIdent(op.src); err != nil {
				return "", nil, err
			}
			fmt.Fprintf(&sqlBuf, `"%s" = "%s"`, op.col, op.src)
		}
	}
	if err := renderWhere(&sqlBuf, &params, backend, q.wheres); err != nil {
		return "", nil, err
	}
	if len(params) > MaxSQLBindParams {
		return "", nil, &BuildError{Msg: fmt.Sprintf("UPDATE has %d bind parameters, exceeding MaxSQLBindParams (%d)", len(params), MaxSQLBindParams)}
	}
	if returning {
		if err := appendReturningCols(&sqlBuf, q.def.Columns); err != nil {
			return "", nil, err
		}
	}
	return sqlBuf.String(), params, nil
}

// ExecUpdate executes an UPDATE statement and returns rows affected.
func ExecUpdate(ctx context.Context, exec Executor, q *Query, setter *RowSetter) (int64, error) {
	sqlStr, params, err := BuildUpdate(exec.Backend(), q, setter, false)
	if err != nil {
		return 0, err
	}
	res, err := exec.ExecVal(ctx, sqlStr, params...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ExecUpdateCAS executes an optimistic-locking CAS update (`WHERE <revCol> = expected`,
// `SET <revCol> = expected + 1`), returning expected+1 on success or *RevisionConflictError on mismatch.
func ExecUpdateCAS(ctx context.Context, exec Executor, q *Query, revCol string, expected int64, entityID string, setter *RowSetter) (int64, error) {
	if err := ValidateIdent(revCol); err != nil {
		return 0, err
	}
	nextRev := expected + 1
	baseWheres := make([]whereClause, len(q.wheres))
	copy(baseWheres, q.wheres)

	qWithRev := *q
	qWithRev.wheres = append(append([]whereClause(nil), baseWheres...), whereClause{
		kind: whereCompare,
		col:  revCol,
		op:   "=",
		val:  IntVal(expected),
	})
	setter.Set(revCol, IntVal(nextRev))

	affected, err := ExecUpdate(ctx, exec, &qWithRev, setter)
	if err != nil {
		return 0, err
	}
	if affected > 0 {
		return nextRev, nil
	}

	// Probe actual revision for diagnostics.
	var probeSQL strings.Builder
	fmt.Fprintf(&probeSQL, `SELECT "%s" FROM "%s"`, revCol, q.def.Name)
	var probeParams []Val
	if err := renderWhere(&probeSQL, &probeParams, exec.Backend(), baseWheres); err != nil {
		return 0, err
	}
	probeSQL.WriteString(" LIMIT 1")
	var actual sql.NullInt64
	err = exec.QueryRowVal(ctx, probeSQL.String(), probeParams...).Scan(&actual)
	var actualPtr *int64
	if err == nil && actual.Valid {
		v := actual.Int64
		actualPtr = &v
	} else if err != nil && err != sql.ErrNoRows {
		return 0, err
	}
	return 0, &RevisionConflictError{
		Table:    q.def.Name,
		ID:       entityID,
		Expected: expected,
		Actual:   actualPtr,
	}
}

// RawQuery is a fluent dialect-aware parameterized raw SQL builder (? on SQLite, $1..$N on Postgres).
type RawQuery struct {
	backend Backend
	sql     strings.Builder
	params  []Val
}

// NewRawQuery starts a dialect-aware raw query for backend.
func NewRawQuery(backend Backend) *RawQuery {
	return &RawQuery{backend: backend}
}

func (r *RawQuery) SQL(fragment string) *RawQuery {
	r.sql.WriteString(fragment)
	return r
}

func (r *RawQuery) Bind(val Val) *RawQuery {
	r.params = append(r.params, val)
	r.sql.WriteString(r.backend.Placeholder(len(r.params)))
	return r
}

func (r *RawQuery) BindList(vals []Val) *RawQuery {
	for i, v := range vals {
		if i > 0 {
			r.sql.WriteString(", ")
		}
		r.Bind(v)
	}
	return r
}

func (r *RawQuery) Build() (string, []Val) {
	return r.sql.String(), r.params
}

func (r *RawQuery) Exec(ctx context.Context, exec Executor) (int64, error) {
	res, err := exec.ExecVal(ctx, r.sql.String(), r.params...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *RawQuery) QueryRows(ctx context.Context, exec Executor) (*sql.Rows, error) {
	return exec.QueryVal(ctx, r.sql.String(), r.params...)
}

func (r *RawQuery) QueryRow(ctx context.Context, exec Executor) *sql.Row {
	return exec.QueryRowVal(ctx, r.sql.String(), r.params...)
}

// CursorPage is a keyset/cursor-paginated result page.
type CursorPage[T any] struct {
	Items      []T
	NextCursor *string
	HasMore    bool
}

// FromOverfetched builds a CursorPage from a query that fetched limit+1 rows.
func FromOverfetched[T any](items []T, limit int, cursorOf func(T) string) CursorPage[T] {
	if limit <= 0 {
		return CursorPage[T]{Items: nil, NextCursor: nil, HasMore: len(items) > 0}
	}
	if len(items) > limit {
		trimmed := items[:limit]
		cur := cursorOf(trimmed[len(trimmed)-1])
		return CursorPage[T]{Items: trimmed, NextCursor: &cur, HasMore: true}
	}
	return CursorPage[T]{Items: items, NextCursor: nil, HasMore: false}
}
