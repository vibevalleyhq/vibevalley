package store

import (
	"database/sql"
	"encoding/json"

	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func sqliteQ(exec db.Executor) *sqlitegen.Queries {
	return sqlitegen.New(exec)
}

func isPostgres(exec db.Executor) bool {
	return exec.Backend() == db.BackendPostgres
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

func mustJSONInt64Slice(items []int64) string {
	if len(items) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(items)
	return string(b)
}
