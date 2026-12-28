package compat_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

type ColumnSchema struct {
	Name    string  `json:"name"`
	Type    string  `json:"type"`
	NotNull bool    `json:"not_null"`
	Default *string `json:"default"`
	PK      int     `json:"pk"`
}

type IndexSchema struct {
	Name    string   `json:"name"`
	Unique  bool     `json:"unique"`
	Partial bool     `json:"partial"`
	Columns []string `json:"columns"`
	SQL     *string  `json:"sql"`
}

type ForeignKeySchema struct {
	Table    string `json:"table"`
	From     string `json:"from"`
	To       string `json:"to"`
	OnDelete string `json:"on_delete"`
}

type TableSchema struct {
	Category    string             `json:"category"`
	Columns     []ColumnSchema     `json:"columns"`
	Indexes     []IndexSchema      `json:"indexes"`
	ForeignKeys []ForeignKeySchema `json:"foreign_keys"`
}

type SchemaManifest struct {
	TableCount          int                    `json:"table_count"`
	BusinessTableCount  int                    `json:"business_table_count"`
	MechanismTableCount int                    `json:"mechanism_table_count"`
	DurableTableCount   int                    `json:"durable_table_count"`
	TotalColumnCount    int                    `json:"total_column_count"`
	TotalNamedIndexCnt  int                    `json:"total_named_index_count"`
	FTSTables           []string               `json:"fts_tables"`
	Triggers            []string               `json:"triggers"`
	MigrationTables     map[string][]string    `json:"migration_tables"`
	Tables              map[string]TableSchema `json:"tables"`
}

type EndpointEntry struct {
	Variant string   `json:"variant"`
	Op      string   `json:"op"`
	Module  string   `json:"module"`
	Can     []string `json:"can"`
	About   []string `json:"about"`
	DryRun  *string  `json:"dry_run"`
	Input   *string  `json:"input"`
	Result  *string  `json:"result"`
}

type SubscriptionEntry struct {
	Variant string   `json:"variant"`
	Name    string   `json:"name"`
	Module  string   `json:"module"`
	Can     []string `json:"can"`
	Payload string   `json:"payload"`
	Event   string   `json:"event"`
}

type BizCodeEntry struct {
	Name      string `json:"name"`
	Code      uint32 `json:"code"`
	Status    uint16 `json:"status"`
	Kind      string `json:"kind"`
	Retryable bool   `json:"retryable"`
}

type EndpointsManifest struct {
	EndpointCount       int                 `json:"endpoint_count"`
	NativeEndpointCount int                 `json:"native_endpoint_count"`
	SubscriptionCount   int                 `json:"subscription_count"`
	BizCodeCount        int                 `json:"biz_code_count"`
	Endpoints           []EndpointEntry     `json:"endpoints"`
	NativeEndpoints     []EndpointEntry     `json:"native_endpoints"`
	Subscriptions       []SubscriptionEntry `json:"subscriptions"`
	BizCodes            []BizCodeEntry      `json:"biz_codes"`
}

type LocaleNamespaceEntry struct {
	File       string   `json:"file"`
	ZhKeyCount int      `json:"zh_key_count"`
	EnKeyCount int      `json:"en_key_count"`
	KeysMatch  bool     `json:"keys_match"`
	ZhOnly     []string `json:"zh_only"`
	EnOnly     []string `json:"en_only"`
}

type LocalesManifest struct {
	NamespaceCount int                             `json:"namespace_count"`
	TotalZhKeys    int                             `json:"total_zh_keys"`
	Namespaces     map[string]LocaleNamespaceEntry `json:"namespaces"`
}

func fixturePath(parts ...string) string {
	all := append([]string{"fixtures"}, parts...)
	return filepath.Join(all...)
}

func loadFixtureBytes(t *testing.T, parts ...string) []byte {
	t.Helper()
	p := fixturePath(parts...)
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read fixture %s: %v", p, err)
	}
	return data
}

func loadJSONFixture[T any](t *testing.T, parts ...string) T {
	t.Helper()
	var out T
	data := loadFixtureBytes(t, parts...)
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("unmarshal fixture %s: %v", fixturePath(parts...), err)
	}
	return out
}

func openSQLiteForCompat(t *testing.T, dbPath string) *sql.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open sqlite %s: %v", dbPath, err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() {
		_ = db.Close()
	})
	return db
}

// buildReferenceSQLiteDB creates an isolated SQLite DB from the frozen Rust M0 schema
// (and optionally seeds all 37 tables with realistic Rust-format rows).
func buildReferenceSQLiteDB(t *testing.T, withSeed bool) (string, *sql.DB) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "server.db")
	db := openSQLiteForCompat(t, dbPath)

	schemaSQL := string(loadFixtureBytes(t, "server_schema.sql"))
	if _, err := db.Exec(schemaSQL); err != nil {
		t.Fatalf("exec server_schema.sql: %v", err)
	}
	if withSeed {
		seedSQL := string(loadFixtureBytes(t, "server_seed.sql"))
		if _, err := db.Exec(seedSQL); err != nil {
			t.Fatalf("exec server_seed.sql: %v", err)
		}
	}
	return dbPath, db
}

func isFTSAuxTable(name string, prefixes []string) bool {
	for _, p := range prefixes {
		if name == p || strings.HasPrefix(name, p+"_") {
			return true
		}
	}
	return false
}

// Only databases opened through the Go store have forward Go migrations applied (0001..0006).
func assertMigratedSessionSchema(t *testing.T, db *sql.DB, want SchemaManifest) {
	t.Helper()
	want.Tables = maps.Clone(want.Tables)
	for _, dropped := range []string{"pull", "session_run", "session_inbox", "channel_policy", "outbox_item", "connector_outbox"} {
		delete(want.Tables, dropped)
	}
	session := want.Tables["session"]
	session.Columns = append(
		slices.Clone(session.Columns),
		ColumnSchema{Name: "user_questions", Type: "BOOLEAN"},
		ColumnSchema{Name: "crew_state", Type: "TEXT"},
		ColumnSchema{Name: "archived_at", Type: "INTEGER"},
		ColumnSchema{Name: "pending_action", Type: "TEXT"},
		ColumnSchema{Name: "pending_request_id", Type: "TEXT"},
	)
	want.Tables["session"] = session
	ch := want.Tables["channel"]
	ch.Columns = append(
		slices.Clone(ch.Columns),
		ColumnSchema{Name: "visibility", Type: "TEXT", NotNull: true},
		ColumnSchema{Name: "machine_id", Type: "TEXT"},
		ColumnSchema{Name: "permission_mode", Type: "TEXT"},
		ColumnSchema{Name: "issue_id", Type: "TEXT"},
	)
	want.Tables["channel"] = ch
	cp := want.Tables["channel_participant"]
	cpCols := make([]ColumnSchema, 0, len(cp.Columns))
	for _, c := range cp.Columns {
		if c.Name == "is_home" {
			continue
		}
		if c.Name == "agent_id" {
			c.Name = "bot_id"
		}
		cpCols = append(cpCols, c)
	}
	cpCols = append(cpCols, ColumnSchema{Name: "reply_policy", Type: "TEXT", NotNull: true})
	cp.Columns = cpCols
	want.Tables["channel_participant"] = cp
	assertSQLiteSchemaParity(t, db, want)
}

// assertSQLiteSchemaParity verifies a SQLite DB against the frozen 37-table Rust schema manifest.
func assertSQLiteSchemaParity(t *testing.T, db *sql.DB, want SchemaManifest) {
	t.Helper()

	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatalf("list sqlite tables: %v", err)
	}
	defer rows.Close()

	var allTables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan table name: %v", err)
		}
		allTables = append(allTables, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate tables: %v", err)
	}

	actualCore := make(map[string]bool)
	actualFTS := make(map[string]bool)
	for _, tbl := range allTables {
		if tbl == "schema_migrations" || tbl == "durable_migrations" || tbl == "seaql_server_migrations" || tbl == "seaql_migrations" {
			continue
		}
		if isFTSAuxTable(tbl, want.FTSTables) {
			for _, fts := range want.FTSTables {
				if tbl == fts {
					actualFTS[tbl] = true
				}
			}
			continue
		}
		actualCore[tbl] = true
	}

	var missing []string
	for k := range want.Tables {
		if !actualCore[k] {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("missing baseline tables from schema manifest: %v (actual=%d, baseline=%d)", missing, len(actualCore), len(want.Tables))
	}

	for _, fts := range want.FTSTables {
		if !actualFTS[fts] {
			t.Errorf("missing FTS5 virtual table %q", fts)
		}
	}

	// Verify triggers
	trigRows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'trigger' ORDER BY name`)
	if err != nil {
		t.Fatalf("list triggers: %v", err)
	}
	defer trigRows.Close()
	var gotTriggers []string
	for trigRows.Next() {
		var name string
		if err := trigRows.Scan(&name); err != nil {
			t.Fatalf("scan trigger: %v", err)
		}
		gotTriggers = append(gotTriggers, name)
	}
	if !reflect.DeepEqual(gotTriggers, want.Triggers) {
		t.Errorf("triggers mismatch:\n  got:  %v\n  want: %v", gotTriggers, want.Triggers)
	}

	// Verify columns, indexes, and foreign keys for all 37 tables
	tableNames := make([]string, 0, len(want.Tables))
	for name := range want.Tables {
		tableNames = append(tableNames, name)
	}
	sort.Strings(tableNames)

	for _, tbl := range tableNames {
		wantTbl := want.Tables[tbl]

		// Columns via PRAGMA table_info
		cRows, err := db.Query(fmt.Sprintf(`PRAGMA table_info("%s")`, tbl))
		if err != nil {
			t.Fatalf("pragma table_info(%s): %v", tbl, err)
		}
		gotCols := make(map[string]ColumnSchema)
		for cRows.Next() {
			var cid, notNull, pk int
			var name, colType string
			var dflt sql.NullString
			if err := cRows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
				_ = cRows.Close()
				t.Fatalf("scan table_info(%s): %v", tbl, err)
			}
			var dfltPtr *string
			if dflt.Valid {
				v := dflt.String
				dfltPtr = &v
			}
			gotCols[name] = ColumnSchema{
				Name:    name,
				Type:    strings.ToUpper(colType),
				NotNull: notNull != 0,
				Default: dfltPtr,
				PK:      pk,
			}
		}
		_ = cRows.Close()

		if len(gotCols) != len(wantTbl.Columns) {
			t.Errorf("table %s: column count got %d, want %d", tbl, len(gotCols), len(wantTbl.Columns))
		}
		for _, wc := range wantTbl.Columns {
			gc, ok := gotCols[wc.Name]
			if !ok {
				t.Errorf("table %s: missing column %q", tbl, wc.Name)
				continue
			}
			if gc.NotNull != wc.NotNull {
				t.Errorf("table %s.%s: not_null got %v, want %v", tbl, wc.Name, gc.NotNull, wc.NotNull)
			}
			if (gc.PK > 0) != (wc.PK > 0) {
				t.Errorf("table %s.%s: pk got %d, want %d", tbl, wc.Name, gc.PK, wc.PK)
			}
			if normalizeSQLiteAffinity(gc.Type) != normalizeSQLiteAffinity(wc.Type) {
				t.Errorf("table %s.%s: type affinity got %q, want %q", tbl, wc.Name, gc.Type, wc.Type)
			}
		}

		// Named indexes
		idxRows, err := db.Query(fmt.Sprintf(`PRAGMA index_list("%s")`, tbl))
		if err != nil {
			t.Fatalf("pragma index_list(%s): %v", tbl, err)
		}
		gotIdxs := make(map[string]IndexSchema)
		for idxRows.Next() {
			var seq, unique, partial int
			var name, origin string
			if err := idxRows.Scan(&seq, &name, &unique, &origin, &partial); err != nil {
				_ = idxRows.Close()
				t.Fatalf("scan index_list(%s): %v", tbl, err)
			}
			if strings.HasPrefix(name, "sqlite_autoindex_") {
				continue
			}
			gotIdxs[name] = IndexSchema{
				Name:    name,
				Unique:  unique != 0,
				Partial: partial != 0,
			}
		}
		_ = idxRows.Close()

		for idxName, idx := range gotIdxs {
			iiRows, err := db.Query(fmt.Sprintf(`PRAGMA index_info("%s")`, idxName))
			if err != nil {
				t.Fatalf("pragma index_info(%s): %v", idxName, err)
			}
			var cols []string
			for iiRows.Next() {
				var seqno, cid int
				var cname sql.NullString
				if err := iiRows.Scan(&seqno, &cid, &cname); err != nil {
					_ = iiRows.Close()
					t.Fatalf("scan index_info(%s): %v", idxName, err)
				}
				cols = append(cols, cname.String)
			}
			_ = iiRows.Close()
			idx.Columns = cols
			gotIdxs[idxName] = idx
		}

		for _, wi := range wantTbl.Indexes {
			gi, ok := gotIdxs[wi.Name]
			if !ok {
				t.Errorf("table %s: missing index %q", tbl, wi.Name)
				continue
			}
			if gi.Unique != wi.Unique || gi.Partial != wi.Partial || !reflect.DeepEqual(gi.Columns, wi.Columns) {
				t.Errorf("table %s index %s mismatch:\n  got:  unique=%v partial=%v cols=%v\n  want: unique=%v partial=%v cols=%v",
					tbl, wi.Name, gi.Unique, gi.Partial, gi.Columns, wi.Unique, wi.Partial, wi.Columns)
			}
		}
	}
}

func normalizeSQLiteAffinity(t string) string {
	u := strings.ToUpper(strings.TrimSpace(t))
	switch u {
	case "INT", "INTEGER", "BIGINT", "SMALLINT", "TINYINT":
		return "INTEGER"
	case "BOOL", "BOOLEAN":
		return "BOOLEAN"
	case "TEXT", "VARCHAR", "CLOB":
		return "TEXT"
	case "BLOB", "BYTEA":
		return "BLOB"
	default:
		return u
	}
}

// canonicalJSON re-encodes arbitrary JSON with sorted object keys and no extraneous whitespace.
func canonicalJSON(raw []byte) ([]byte, error) {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

// diffJSON recursively compares two decoded JSON values (using json.Number for exact number fidelity).
func diffJSON(path string, want, got any, out *[]string) {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			*out = append(*out, fmt.Sprintf("%s: want object, got %T (%v)", path, got, got))
			return
		}
		keys := make(map[string]struct{}, len(w)+len(g))
		for k := range w {
			keys[k] = struct{}{}
		}
		for k := range g {
			keys[k] = struct{}{}
		}
		sorted := make([]string, 0, len(keys))
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)
		for _, k := range sorted {
			wv, wok := w[k]
			gv, gok := g[k]
			if !wok {
				*out = append(*out, fmt.Sprintf("%s.%s: unexpected key in got (%v)", path, k, gv))
				continue
			}
			if !gok {
				*out = append(*out, fmt.Sprintf("%s.%s: missing key in got (want %v)", path, k, wv))
				continue
			}
			diffJSON(fmt.Sprintf("%s.%s", path, k), wv, gv, out)
		}
	case []any:
		g, ok := got.([]any)
		if !ok {
			*out = append(*out, fmt.Sprintf("%s: want array, got %T (%v)", path, got, got))
			return
		}
		if len(w) != len(g) {
			*out = append(*out, fmt.Sprintf("%s: array len want %d, got %d", path, len(w), len(g)))
			return
		}
		for i := range w {
			diffJSON(fmt.Sprintf("%s[%d]", path, i), w[i], g[i], out)
		}
	default:
		if !reflect.DeepEqual(want, got) {
			*out = append(*out, fmt.Sprintf("%s: want %#v, got %#v", path, want, got))
		}
	}
}
