package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
	"uuid"
	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

// sqlActorKind maps wire ActorKindBot ("bot") to physical SQLite CHECK value "agent"
// until Wave 2 migration 0006 updates column CHECK constraints.
func sqlActorKind(k protocol.ActorKind) string {
	if k == protocol.ActorKindBot {
		return "agent"
	}
	return string(k)
}

func wireActorKind(field, raw string) (protocol.ActorKind, error) {
	if raw == "agent" {
		return protocol.ActorKindBot, nil
	}
	return parseEnum(field, raw, protocol.ParseActorKind)
}

func sqlActorRefKind(k protocol.ActorRefKind) string {
	if k == protocol.ActorRefKindBot {
		return "agent"
	}
	return string(k)
}

func wireActorRefKind(raw string) protocol.ActorRefKind {
	if raw == "agent" || raw == "bot" {
		return protocol.ActorRefKindBot
	}
	return protocol.ActorRefKindUser
}

func sqliteQ(exec db.Executor) *sqlitegen.Queries {
	return sqlitegen.New(exec)
}

func nullString(p *string) sql.NullString {
	if p == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *p, Valid: true}
}

func nullInt64(p *int64) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *p, Valid: true}
}

func nullBool(p *bool) sql.NullBool {
	if p == nil {
		return sql.NullBool{}
	}
	return sql.NullBool{Bool: *p, Valid: true}
}

func mustJSONStringSlice(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(items)
	return string(b)
}

const (
	// DefaultCASAttempts is the default retry budget for optimistic-locking CAS transactions.
	defaultCASAttempts = 8
	// MaxSQLBindParams is the conservative SQLite SQL bind parameter ceiling.
	maxSQLBindParams = db.MaxSQLBindParams
	// defaultInChunkSize leaves generous headroom for fixed predicates alongside IN lists.
	defaultInChunkSize = maxSQLBindParams - 16
)

func newUUIDv7() string {
	return uuid.NewV7().String()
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

// parseEnum fails loudly on any corrupt enum string read from SQLite.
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
