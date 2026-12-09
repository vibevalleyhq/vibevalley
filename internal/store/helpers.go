package store

import (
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

func queryChunked[T any](ids []string, fn func(chunk []string) ([]T, error)) ([]T, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var out []T
	for start := 0; start < len(ids); start += defaultInChunkSize {
		end := min(start+defaultInChunkSize, len(ids))
		part, err := fn(ids[start:end])
		if err != nil {
			return nil, err
		}
		out = append(out, part...)
	}
	return out, nil
}
