package storesql

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"vibevalley.dev/vibevalley/kit/db"
)

const (
	// DefaultCASAttempts is the default retry budget for optimistic-locking CAS transactions.
	DefaultCASAttempts = 8
	// MaxSQLBindParams is the conservative SQL bind parameter ceiling shared across SQLite and PostgreSQL.
	MaxSQLBindParams = db.MaxSQLBindParams
	// defaultInChunkSize leaves generous headroom for fixed predicates alongside IN lists.
	defaultInChunkSize = MaxSQLBindParams - 16
)

func newUUIDv7() string {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.NewString()
	}
	return id.String()
}

func optStringPtr(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	v := ns.String
	return &v
}

func optInt64Ptr(ni sql.NullInt64) *int64 {
	if !ni.Valid {
		return nil
	}
	v := ni.Int64
	return &v
}

func nonemptyPtr(s string) *string {
	if s == "" {
		return nil
	}
	v := s
	return &v
}

func strPtr(s string) *string {
	v := s
	return &v
}

func int64Ptr(v int64) *int64 {
	x := v
	return &x
}

func boolFromDB(v any) (bool, error) {
	switch x := v.(type) {
	case bool:
		return x, nil
	case int64:
		return x != 0, nil
	case int:
		return x != 0, nil
	case []byte:
		s := string(x)
		return s == "1" || strings.EqualFold(s, "true") || strings.EqualFold(s, "t"), nil
	case string:
		return x == "1" || strings.EqualFold(x, "true") || strings.EqualFold(x, "t"), nil
	default:
		return false, errCustom(fmt.Sprintf("unexpected boolean SQL value type %T", v))
	}
}

// sqlBool scans SQLite 0/1 integers or PostgreSQL booleans cleanly.
type sqlBool bool

func (b *sqlBool) Scan(src any) error {
	if src == nil {
		*b = false
		return nil
	}
	v, err := boolFromDB(src)
	if err != nil {
		return err
	}
	*b = sqlBool(v)
	return nil
}

// parseEnum fails loudly on any corrupt enum string read from SQLite or PostgreSQL.
func parseEnum[T any](kind, raw string, parse func(string) (T, bool)) (T, error) {
	v, ok := parse(raw)
	if !ok {
		var zero T
		return zero, errCustom(fmt.Sprintf("corrupt %s value %q in database", kind, raw))
	}
	return v, nil
}

// fts5TrigramPhrase converts raw search text into a SQLite FTS5 trigram exact phrase query.
// Returns ("", false) when the query has fewer than 3 Unicode code points (falling back to LIKE).
func fts5TrigramPhrase(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if utf8.RuneCountInString(trimmed) < 3 {
		return "", false
	}
	return `"` + strings.ReplaceAll(trimmed, `"`, `""`) + `"`, true
}

func deleteByID(ctx context.Context, exec db.Executor, def db.TableDef, pkCol, id string) error {
	_, err := db.From(def).WhereEq(pkCol, db.TextVal(id)).Delete(ctx, exec)
	return wrapErr("delete "+def.Name, err)
}

func deleteByIDsChunked(ctx context.Context, exec db.Executor, def db.TableDef, pkCol string, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	var total int64
	for start := 0; start < len(ids); start += defaultInChunkSize {
		end := start + defaultInChunkSize
		if end > len(ids) {
			end = len(ids)
		}
		n, err := db.From(def).WhereInStrings(pkCol, ids[start:end]).Delete(ctx, exec)
		if err != nil {
			return total, wrapErr("delete chunked "+def.Name, err)
		}
		total += n
	}
	return total, nil
}

func deleteByParentAndIDsChunked(ctx context.Context, exec db.Executor, def db.TableDef, parentCol, parentID, pkCol string, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	var total int64
	for start := 0; start < len(ids); start += defaultInChunkSize {
		end := start + defaultInChunkSize
		if end > len(ids) {
			end = len(ids)
		}
		n, err := db.From(def).
			WhereEq(parentCol, db.TextVal(parentID)).
			WhereInStrings(pkCol, ids[start:end]).
			Delete(ctx, exec)
		if err != nil {
			return total, wrapErr("delete scoped chunked "+def.Name, err)
		}
		total += n
	}
	return total, nil
}

func updateColByID(ctx context.Context, exec db.Executor, def db.TableDef, pkCol, id, col string, val db.Val) error {
	setter := db.NewSetter().Set(col, val)
	_, err := db.ExecUpdate(ctx, exec, db.From(def).WhereEq(pkCol, db.TextVal(id)), setter)
	return wrapErr("update "+def.Name+"."+col, err)
}

func execCASUpdate(ctx context.Context, exec db.Executor, entity string, def db.TableDef, pkCol, revCol, id string, expectedRev int64, setter *db.RowSetter) (int64, error) {
	nextRev, err := db.ExecUpdateCAS(ctx, exec, db.From(def).WhereEq(pkCol, db.TextVal(id)), revCol, expectedRev, id, setter)
	if err != nil {
		return 0, wrapErr(entity+" cas update", err)
	}
	return nextRev, nil
}

// pruneExcessPerParentBatch deletes up to limit rows exceeding the newest keepPerParent rows per parent
// (ordered by seqCol DESC) in one portable window-function SQL statement.
func pruneExcessPerParentBatch(ctx context.Context, exec db.Executor, tableName, pkCol, parentCol, seqCol string, keepPerParent, limit int64) (int64, error) {
	if keepPerParent < 0 || limit <= 0 {
		return 0, nil
	}
	if err := db.ValidateIdent(tableName); err != nil {
		return 0, wrapErr("prune validate table", err)
	}
	if err := db.ValidateIdent(pkCol); err != nil {
		return 0, wrapErr("prune validate pk", err)
	}
	if err := db.ValidateIdent(parentCol); err != nil {
		return 0, wrapErr("prune validate parent", err)
	}
	if err := db.ValidateIdent(seqCol); err != nil {
		return 0, wrapErr("prune validate seq", err)
	}
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(fmt.Sprintf(
		`DELETE FROM "%s" WHERE "%s" IN (SELECT "%s" FROM (SELECT "%s", ROW_NUMBER() OVER (PARTITION BY "%s" ORDER BY "%s" DESC) AS rn FROM "%s") AS ranked WHERE rn > `,
		tableName, pkCol, pkCol, pkCol, parentCol, seqCol, tableName,
	)).Bind(db.IntVal(keepPerParent)).SQL(` LIMIT `).Bind(db.IntVal(limit)).SQL(`)`)
	n, err := rq.Exec(ctx, exec)
	return n, wrapErr("prune excess "+tableName, err)
}

func queryChunked[T any](ids []string, fn func(chunk []string) ([]T, error)) ([]T, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var out []T
	for start := 0; start < len(ids); start += defaultInChunkSize {
		end := start + defaultInChunkSize
		if end > len(ids) {
			end = len(ids)
		}
		part, err := fn(ids[start:end])
		if err != nil {
			return nil, err
		}
		out = append(out, part...)
	}
	return out, nil
}
