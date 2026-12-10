package db

import (
	"context"
	"fmt"
	"math"
)

// DefaultSeqTable matches existing server.db migrations.
const DefaultSeqTable = "seq_counter"

func validateSeqTable(table string) error {
	if err := ValidateIdent(table); err != nil {
		return &SeqError{InvalidTable: true, Msg: fmt.Sprintf("invalid sequence table %q", table), Cause: err}
	}
	return nil
}

// EnsureSeqTableSQL returns dialect-compatible CREATE TABLE IF NOT EXISTS DDL for the sequence table.
func EnsureSeqTableSQL(table string) (string, error) {
	if err := validateSeqTable(table); err != nil {
		return "", err
	}
	return fmt.Sprintf(`CREATE TABLE IF NOT EXISTS "%s" (name TEXT PRIMARY KEY NOT NULL, last_number BIGINT NOT NULL)`, table), nil
}

// NextSeqSQL returns the parameterized UPSERT SQL allocating the next monotonic sequence
// strictly above atLeast (bind 1 = name, bind 2 = atLeast+1, bind 3 = atLeast).
func NextSeqSQL(backend Backend, table string) (string, error) {
	if err := validateSeqTable(table); err != nil {
		return "", err
	}
	p1 := backend.IndexedPlaceholder(1)
	p2 := backend.IndexedPlaceholder(2)
	p3 := backend.IndexedPlaceholder(3)
	return fmt.Sprintf(
		`INSERT INTO "%s" (name, last_number) VALUES (%s, %s) `+
			`ON CONFLICT (name) DO UPDATE `+
			`SET last_number = (CASE WHEN "%s".last_number > %s THEN "%s".last_number ELSE %s END) + 1 `+
			`RETURNING last_number`,
		table, p1, p2, table, p3, table, p3,
	), nil
}

// SeqAllocator is a domain-agnostic atomic monotonic sequence generator backed by SqlPool.
type SeqAllocator struct {
	pool  *SqlPool
	table string
	sql   string
}

// NewSeqAllocator creates an allocator targeting DefaultSeqTable ("seq_counter").
func NewSeqAllocator(pool *SqlPool) *SeqAllocator {
	sqlStr, _ := NextSeqSQL(pool.Backend(), DefaultSeqTable)
	return &SeqAllocator{pool: pool, table: DefaultSeqTable, sql: sqlStr}
}

// NewSeqAllocatorTable creates an allocator targeting a validated custom table name.
func NewSeqAllocatorTable(pool *SqlPool, table string) (*SeqAllocator, error) {
	sqlStr, err := NextSeqSQL(pool.Backend(), table)
	if err != nil {
		return nil, err
	}
	return &SeqAllocator{pool: pool, table: table, sql: sqlStr}, nil
}

func (s *SeqAllocator) Table() string { return s.table }
func (s *SeqAllocator) SQL() string   { return s.sql }

// EnsureSchema creates the sequence table if it does not exist.
func (s *SeqAllocator) EnsureSchema(ctx context.Context) error {
	ddl, err := EnsureSeqTableSQL(s.table)
	if err != nil {
		return err
	}
	if _, err := s.pool.Writer().ExecVal(ctx, ddl); err != nil {
		return &SeqError{Msg: "ensure seq table", Cause: err}
	}
	return nil
}

// NextSeq atomically allocates the next monotonic counter value strictly above atLeast.
func (s *SeqAllocator) NextSeq(ctx context.Context, name string, atLeast int64) (int64, error) {
	return s.NextSeqInTx(ctx, s.pool.Writer(), name, atLeast)
}

// NextSeqInTx atomically allocates the next monotonic counter value inside an open transaction/executor.
func (s *SeqAllocator) NextSeqInTx(ctx context.Context, exec Executor, name string, atLeast int64) (int64, error) {
	initial := int64(math.MaxInt64)
	if atLeast < math.MaxInt64 {
		initial = atLeast + 1
	}
	sqlStr, err := NextSeqSQL(exec.Backend(), s.table)
	if err != nil {
		return 0, err
	}
	var next int64
	if err := exec.QueryRowVal(ctx, sqlStr, TextVal(name), IntVal(initial), IntVal(atLeast)).Scan(&next); err != nil {
		return 0, &SeqError{Msg: "allocate next seq", Cause: err}
	}
	return next, nil
}
