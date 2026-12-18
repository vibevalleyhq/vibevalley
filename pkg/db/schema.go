package db

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// MaxSQLBindParams is the conservative per-statement bind-parameter budget so
// chunked INSERT and IN (...) queries stay safely below SQLite's 999-parameter
// default ceiling as well as PostgreSQL's 65,535 limit.
const MaxSQLBindParams = 900

// BatchChunkRows returns the maximum rows per batch statement given colsPerRow parameters.
func BatchChunkRows(colsPerRow int) int {
	if colsPerRow <= 0 {
		return MaxSQLBindParams
	}
	rows := MaxSQLBindParams / colsPerRow
	if rows < 1 {
		return 1
	}
	return rows
}

// EncodeJSON marshals value as compact JSON text for a TEXT/JSON column.
func EncodeJSON[T any](value T) (string, error) {
	b, err := json.Marshal(value)
	if err != nil {
		return "", &CodecError{Msg: "encode json", Cause: err}
	}
	return string(b), nil
}

// DecodeJSON unmarshals a stored JSON column string into T, failing loudly on corrupt JSON.
func DecodeJSON[T any](raw string) (T, error) {
	var out T
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return out, &CodecError{Msg: "decode json", Cause: err}
	}
	return out, nil
}

// ExpectedTable describes a required SQL table and its expected column set.
type ExpectedTable struct {
	Name    string
	Columns []string
}

// ActualColumn represents live column metadata read from SQLite PRAGMA table_info
// or PostgreSQL information_schema.columns.
type ActualColumn struct {
	Name                   string
	RequiredWithoutDefault bool
}

// TableDrift describes schema drift detected for a single table.
type TableDrift struct {
	Table                string
	MissingTable         bool
	MissingColumns       []string
	ExtraRequiredColumns []string
}

// SchemaMismatchReport is the startup schema mismatch diagnostic report on SQLite.
type SchemaMismatchReport struct {
	Backend           Backend
	DBPath            string
	MigrationsTable   string
	AppliedMigrations []string
	UnknownMigrations []string
	Drifts            []TableDrift
}

func (r *SchemaMismatchReport) Error() string {
	if len(r.UnknownMigrations) > 0 {
		return fmt.Sprintf("database schema is ahead of this binary (unknown migrations: %s)", strings.Join(r.UnknownMigrations, ", "))
	}
	limit := min(len(r.Drifts), 5)
	preview := make([]string, limit)
	for i := range limit {
		preview[i] = r.Drifts[i].Table
	}
	suffix := ""
	if len(r.Drifts) > 5 {
		suffix = fmt.Sprintf(", +%d more", len(r.Drifts)-5)
	}
	return fmt.Sprintf("database schema mismatch (%d drifted tables: %s%s)", len(r.Drifts), strings.Join(preview, ", "), suffix)
}

// FormatDetail produces a multi-line diagnostic report suitable for logs and startup recovery UI.
func (r *SchemaMismatchReport) FormatDetail() string {
	var lines []string
	lines = append(lines, "Database backend: SQLite")
	if r.DBPath != "" {
		lines = append(lines, "Database path: "+r.DBPath)
	}
	if len(r.AppliedMigrations) == 0 {
		lines = append(lines, fmt.Sprintf("Applied migrations (%s): (none)", r.MigrationsTable))
	} else {
		lines = append(lines, fmt.Sprintf("Applied migrations (%s): %s", r.MigrationsTable, strings.Join(r.AppliedMigrations, ", ")))
	}
	if len(r.UnknownMigrations) > 0 {
		lines = append(lines, "")
		lines = append(lines, fmt.Sprintf("Unknown migrations applied by a newer build: %s", strings.Join(r.UnknownMigrations, ", ")))
		lines = append(lines, "")
		lines = append(lines, "Recovery: upgrade VibeValley to a build that includes these migrations, or restore a pre-migration backup from backups/migrations/.")
		return strings.Join(lines, "\n")
	}
	lines = append(lines, "")
	lines = append(lines, fmt.Sprintf("Detected schema drift (%d table(s)):", len(r.Drifts)))
	for _, d := range r.Drifts {
		if d.MissingTable {
			lines = append(lines, fmt.Sprintf("  - %s: missing table", d.Table))
			continue
		}
		var parts []string
		if len(d.MissingColumns) > 0 {
			parts = append(parts, "missing columns: "+strings.Join(d.MissingColumns, ", "))
		}
		if len(d.ExtraRequiredColumns) > 0 {
			parts = append(parts, "extra NOT NULL columns without default: "+strings.Join(d.ExtraRequiredColumns, ", "))
		}
		lines = append(lines, fmt.Sprintf("  - %s: %s", d.Table, strings.Join(parts, "; ")))
	}
	lines = append(lines, "")
	lines = append(lines, "Recovery: back up or move the SQLite database file (and any -wal/-shm files), then restart the application to recreate a clean schema.")
	return strings.Join(lines, "\n")
}

// IsSQLiteFTSAuxiliaryTable reports whether name is an FTS5 shadow/auxiliary table matching prefixes.
func IsSQLiteFTSAuxiliaryTable(name string, prefixes []string) bool {
	for _, p := range prefixes {
		if name == p || strings.HasPrefix(name, p+"_") {
			return true
		}
	}
	return false
}

// ListTablesSQL returns the introspection SQL listing user tables on SQLite.
func ListTablesSQL(_ Backend) string {
	return "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'"
}

// SQLiteTableInfoSQL returns an escaped SQLite PRAGMA table_info(...) query for table.
func SQLiteTableInfoSQL(table string) string {
	escaped := strings.ReplaceAll(table, `"`, `""`)
	return fmt.Sprintf(`PRAGMA table_info("%s")`, escaped)
}

// CollectDrifts compares expected tables (exact column sets) and presence-only requiredTables
// against live database tables and columns, returning all detected drifts.
func CollectDrifts(
	expected []ExpectedTable,
	requiredTables []string,
	existingTables map[string]struct{},
	actualColumns map[string][]ActualColumn,
) []TableDrift {
	var drifts []TableDrift
	for _, tbl := range expected {
		if _, ok := existingTables[tbl.Name]; !ok {
			drifts = append(drifts, TableDrift{Table: tbl.Name, MissingTable: true})
			continue
		}
		actual := actualColumns[tbl.Name]
		actualNames := make(map[string]struct{}, len(actual))
		for _, c := range actual {
			actualNames[c.Name] = struct{}{}
		}
		expectedNames := make(map[string]struct{}, len(tbl.Columns))
		for _, c := range tbl.Columns {
			expectedNames[c] = struct{}{}
		}

		var missingCols []string
		for _, col := range tbl.Columns {
			if _, ok := actualNames[col]; !ok {
				missingCols = append(missingCols, col)
			}
		}
		var extraReq []string
		for _, col := range actual {
			if col.RequiredWithoutDefault {
				if _, ok := expectedNames[col.Name]; !ok {
					extraReq = append(extraReq, col.Name)
				}
			}
		}
		if len(missingCols) > 0 || len(extraReq) > 0 {
			drifts = append(drifts, TableDrift{
				Table:                tbl.Name,
				MissingTable:         false,
				MissingColumns:       missingCols,
				ExtraRequiredColumns: extraReq,
			})
		}
	}

	for _, req := range requiredTables {
		if _, ok := existingTables[req]; !ok {
			drifts = append(drifts, TableDrift{Table: req, MissingTable: true})
		}
	}
	return drifts
}

// ListExistingTables returns the set of user table names on pool, optionally filtering FTS auxiliary tables on SQLite.
func ListExistingTables(ctx context.Context, pool *SqlPool, ftsPrefixes []string) (map[string]struct{}, error) {
	rows, err := pool.Reader().QueryVal(ctx, ListTablesSQL(pool.Backend()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tables := make(map[string]struct{})
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		if pool.Backend() == BackendSQLite && IsSQLiteFTSAuxiliaryTable(name, ftsPrefixes) {
			continue
		}
		tables[name] = struct{}{}
	}
	return tables, rows.Err()
}

// LoadActualColumns introspects all columns for existingTables on SQLite.
func LoadActualColumns(ctx context.Context, pool *SqlPool, existingTables map[string]struct{}) (map[string][]ActualColumn, error) {
	out := make(map[string][]ActualColumn, len(existingTables))

	// Single-query SQLite column load via pragma_table_info table-valued function instead of N sequential PRAGMAs.
	sqlAll := `SELECT m.name, p.cid, p.name, p.type, p."notnull", p.dflt_value, p.pk
FROM sqlite_master AS m
JOIN pragma_table_info(m.name) AS p
WHERE m.type = 'table'
ORDER BY m.name, p.cid`
	if rows, err := pool.Reader().QueryVal(ctx, sqlAll); err == nil {
		for rows.Next() {
			var tbl string
			var cid int64
			var name, colType string
			var notNull int64
			var dflt *string
			var pk int64
			if err := rows.Scan(&tbl, &cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
				_ = rows.Close()
				return nil, err
			}
			if _, want := existingTables[tbl]; !want {
				continue
			}
			out[tbl] = append(out[tbl], ActualColumn{
				Name:                   name,
				RequiredWithoutDefault: notNull != 0 && dflt == nil && pk == 0,
			})
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
		return out, nil
	}

	for tbl := range existingTables {
		rows, err := pool.Reader().QueryVal(ctx, SQLiteTableInfoSQL(tbl))
		if err != nil {
			return nil, err
		}
		var cols []ActualColumn
		for rows.Next() {
			var cid int64
			var name, colType string
			var notNull int64
			var dflt *string
			var pk int64
			if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
				_ = rows.Close()
				return nil, err
			}
			cols = append(cols, ActualColumn{
				Name:                   name,
				RequiredWithoutDefault: notNull != 0 && dflt == nil && pk == 0,
			})
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
		out[tbl] = cols
	}
	return out, nil
}
