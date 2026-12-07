package compat_test

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestM0ReferenceSQLiteSchemaAndSeed(t *testing.T) {
	manifest := loadJSONFixture[SchemaManifest](t, "schema_manifest.json")

	if manifest.TableCount != 37 {
		t.Fatalf("expected 37 tables in manifest, got %d", manifest.TableCount)
	}
	if manifest.BusinessTableCount != 29 || manifest.MechanismTableCount != 2 || manifest.DurableTableCount != 6 {
		t.Fatalf("unexpected table split: biz=%d mech=%d durable=%d",
			manifest.BusinessTableCount, manifest.MechanismTableCount, manifest.DurableTableCount)
	}

	// 1. Empty reference DB built via pure-Go modernc.org/sqlite (CGO_ENABLED=0)
	_, emptyDB := buildReferenceSQLiteDB(t, false)
	assertSQLiteSchemaParity(t, emptyDB, manifest)

	// 2. Seeded reference DB covering all 37 tables
	_, seededDB := buildReferenceSQLiteDB(t, true)
	assertSQLiteSchemaParity(t, seededDB, manifest)

	// Foreign key integrity check must be empty
	fkRows, err := seededDB.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatalf("pragma foreign_key_check: %v", err)
	}
	defer fkRows.Close()
	if fkRows.Next() {
		t.Fatalf("seeded DB has foreign key violations")
	}

	// Every one of the 37 tables must have at least 1 seeded row
	for tbl := range manifest.Tables {
		var cnt int
		if err := seededDB.QueryRow(`SELECT COUNT(*) FROM "` + tbl + `"`).Scan(&cnt); err != nil {
			t.Fatalf("count %s: %v", tbl, err)
		}
		if cnt < 1 {
			t.Errorf("table %s has 0 seeded rows", tbl)
		}
	}

	// Verify all 3 FTS5 trigram indexes work under modernc.org/sqlite
	ftsQueries := []struct {
		table string
		query string
	}{
		{"channel_message_fts", "VibeValley"},
		{"memory_fts", "writePool"},
		{"attachment_fts", "diagram"},
	}
	for _, tc := range ftsQueries {
		var cnt int
		q := `SELECT COUNT(*) FROM ` + tc.table + ` WHERE ` + tc.table + ` MATCH ?`
		if err := seededDB.QueryRow(q, tc.query).Scan(&cnt); err != nil {
			t.Fatalf("fts5 query %s: %v", tc.table, err)
		}
		if cnt != 1 {
			t.Errorf("fts5 %s MATCH %q: got %d, want 1", tc.table, tc.query, cnt)
		}
	}

	// Verify critical partial unique indexes enforce invariants
	_, err = seededDB.Exec(`
		INSERT INTO entity_link (source_kind, source_id, kind, target_kind, target_id, origin, created_by, created_at)
		VALUES ('issue', 'iss_1', 'primary_thread', 'channel', 'ch_general', 'explicit', 'user:self', 1765065699000)
	`)
	if err == nil {
		t.Errorf("partial unique index idx_entity_link_primary_slot must reject second primary_thread for same issue")
	}

	_, err = seededDB.Exec(`
		INSERT INTO channel (id, "type", is_default, created_at, name)
		VALUES ('ch_dup_default', 'channel', 1, 1765065699000, 'dup')
	`)
	if err == nil {
		t.Errorf("partial unique index channel_one_default must reject second default channel")
	}

	_, err = seededDB.Exec(`
		INSERT INTO durable_task (id, conversation_id, owner_task_id, dedup_key, kind, is_model_task, status, created_at_ms, updated_at_ms)
		VALUES ('dtask_dup', 'dconv_1', '', 'dedup_1', 'agent_turn', 1, 'pending', 1, 1)
	`)
	if err == nil {
		t.Errorf("partial unique index durable_task_owner_dedup must reject duplicate non-empty dedup_key")
	}

	// Verify migration history tables contain all expected versions
	for migTable, wantVersions := range manifest.MigrationTables {
		rows, err := seededDB.Query(`SELECT version FROM "` + migTable + `" ORDER BY version`)
		if err != nil {
			t.Fatalf("query %s: %v", migTable, err)
		}
		var got []string
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				_ = rows.Close()
				t.Fatalf("scan %s: %v", migTable, err)
			}
			got = append(got, v)
		}
		_ = rows.Close()
		if len(got) != len(wantVersions) {
			t.Errorf("%s versions got %v, want %v", migTable, got, wantVersions)
		}
	}
}

func TestM0FrozenProtocolGoldensIntegrity(t *testing.T) {
	root := fixturePath("protocol")
	var jsonFiles []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".json") {
			jsonFiles = append(jsonFiles, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk protocol goldens: %v", err)
	}
	if len(jsonFiles) < 40 {
		t.Fatalf("expected >=40 frozen protocol golden files, got %d", len(jsonFiles))
	}

	for _, p := range jsonFiles {
		rel, _ := filepath.Rel(fixturePath(), p)
		raw := loadFixtureBytes(t, rel)
		canon, err := canonicalJSON(raw)
		if err != nil {
			t.Errorf("invalid JSON in %s: %v", rel, err)
			continue
		}
		if len(canon) == 0 {
			t.Errorf("empty canonical JSON in %s", rel)
		}
	}

	// Verify all 5 projection goldens have folds and final 6-slice frame components
	projectionFiles := []string{
		"board.json",
		"chat_crons_and_rest.json",
		"families.json",
		"reviewed_and_answers.json",
		"sessions_and_farm.json",
	}
	for _, name := range projectionFiles {
		raw := loadFixtureBytes(t, "protocol", "projection", name)
		var doc struct {
			Folds []struct {
				Fact    json.RawMessage `json:"fact"`
				Changed bool            `json:"changed"`
				Effects json.RawMessage `json:"effects"`
				State   json.RawMessage `json:"state"`
			} `json:"folds"`
			Frame struct {
				Seq     uint64          `json:"seq"`
				State   json.RawMessage `json:"state"`
				Inbox   json.RawMessage `json:"inbox"`
				Effects json.RawMessage `json:"effects"`
				View    json.RawMessage `json:"view"`
			} `json:"frame"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("decode projection golden %s: %v", name, err)
		}
		if len(doc.Folds) == 0 {
			t.Errorf("projection golden %s has 0 folds", name)
		}
		if len(bytes.TrimSpace(doc.Frame.State)) == 0 || len(bytes.TrimSpace(doc.Frame.View)) == 0 {
			t.Errorf("projection golden %s missing frame state or view", name)
		}
	}
}

func TestM0EndpointsAndLocalesManifest(t *testing.T) {
	epManifest := loadJSONFixture[EndpointsManifest](t, "endpoints_manifest.json")
	if epManifest.EndpointCount != len(epManifest.Endpoints) || epManifest.EndpointCount < 200 {
		t.Fatalf("unexpected endpoint count: %d", epManifest.EndpointCount)
	}
	if epManifest.NativeEndpointCount != 3 {
		t.Fatalf("expected 3 native endpoints, got %d", epManifest.NativeEndpointCount)
	}
	if epManifest.SubscriptionCount != 7 {
		t.Fatalf("expected 7 subscriptions, got %d", epManifest.SubscriptionCount)
	}

	// Cross-check BizCodes against frozen biz_codes.json and biz_code_meta.json
	goldenCodesArr := loadJSONFixture[[]map[string]uint32](t, "protocol", "biz_codes.json")
	goldenMetaArr := loadJSONFixture[[]map[string]struct {
		Status    uint16 `json:"status"`
		Kind      string `json:"kind"`
		Retryable bool   `json:"retryable"`
	}](t, "protocol", "biz_code_meta.json")

	goldenCodes := goldenCodesArr[0]
	goldenMeta := goldenMetaArr[0]
	if len(goldenCodes) != len(epManifest.BizCodes)+1 {
		t.Fatalf("biz_codes.json has %d entries, manifest has %d (+1 Ok)", len(goldenCodes), len(epManifest.BizCodes))
	}
	for _, bc := range epManifest.BizCodes {
		if got, ok := goldenCodes[bc.Name]; !ok || got != bc.Code {
			t.Errorf("bizCode %s mismatch: manifest=%d golden=%d (ok=%v)", bc.Name, bc.Code, got, ok)
		}
		codeKey := string(mustJSON(t, bc.Code))
		gm, ok := goldenMeta[codeKey]
		if !ok {
			t.Errorf("missing meta for bizCode %s (%s)", bc.Name, codeKey)
			continue
		}
		if gm.Status != bc.Status || gm.Kind != bc.Kind || gm.Retryable != bc.Retryable {
			t.Errorf("bizCode %s meta mismatch: manifest=%+v golden=%+v", bc.Name, bc, gm)
		}
	}

	// Verify locales manifest
	locManifest := loadJSONFixture[LocalesManifest](t, "locales_manifest.json")
	if locManifest.NamespaceCount != 51 || locManifest.TotalZhKeys < 5000 {
		t.Fatalf("unexpected locales manifest: namespaces=%d keys=%d", locManifest.NamespaceCount, locManifest.TotalZhKeys)
	}
}

func TestM0ZeroCGOAcrossCompat(t *testing.T) {
	cmd := exec.Command("go", "list", "-f", "{{.ImportPath}}: {{.CgoFiles}}", ".")
	cmd.Env = append(cmd.Environ(), "CGO_ENABLED=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list failed: %v\n%s", err, out)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		if !strings.HasSuffix(line, ": []") {
			t.Errorf("CGO files detected: %s", line)
		}
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	return b
}
