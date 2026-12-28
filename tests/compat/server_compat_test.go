package compat_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server"
	"vibevalley.dev/vibevalley/internal/store"
	sqlitedb "vibevalley.dev/vibevalley/internal/store/sqlite"
	"vibevalley.dev/vibevalley/pkg/db"
)

func TestCompatServerBootsOnRustSeededDBAndServesWireProtocol(t *testing.T) {
	ctx := context.Background()
	manifest := loadJSONFixture[SchemaManifest](t, "schema_manifest.json")

	// 1. Materialize a pre-0006 seeded server.db inside a temp home dir.
	home := t.TempDir()
	dbPath := filepath.Join(home, "server.db")
	rawPool, err := db.OpenSQLiteSplit(ctx, dbPath, db.WriterSQLiteConfig(dbPath).WithServerPragmas(), db.ReaderSQLiteConfig(dbPath, 1).WithServerPragmas())
	if err != nil {
		t.Fatalf("OpenSQLiteSplit: %v", err)
	}
	if _, err := db.RunMigrations(ctx, rawPool, store.MigrationsTable, sqlitedb.Migrations()[:5], 1700000000); err != nil {
		_ = rawPool.Close()
		t.Fatalf("run pre-0006 migrations: %v", err)
	}
	if err := rawPool.ExecScript(ctx, string(loadFixtureBytes(t, "server_seed.sql"))); err != nil {
		_ = rawPool.Close()
		t.Fatalf("exec server_seed.sql: %v", err)
	}
	if err := rawPool.Close(); err != nil {
		t.Fatalf("close seeded pool: %v", err)
	}

	// 2. Boot the real Go server on top of the Rust-seeded server.db!
	cfg := server.ConfigForTest(home)
	cfg.FakeMode = true
	app, err := server.CreateApp(ctx, cfg)
	if err != nil {
		t.Fatalf("server.CreateApp on Rust-seeded server.db: %v", err)
	}
	defer func() {
		if err := app.Close(ctx); err != nil {
			t.Errorf("app.Close: %v", err)
		}
	}()

	const token = "vv_loc_compat_test_token"
	ts := httptest.NewServer(app.Handler(token))
	defer ts.Close()

	doReq := func(method, path string, body []byte, auth bool) (int, []byte) {
		t.Helper()
		var r io.Reader
		if body != nil {
			r = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, ts.URL+path, r)
		if err != nil {
			t.Fatalf("new request %s %s: %v", method, path, err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if auth {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatalf("do %s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read %s %s: %v", method, path, err)
		}
		return resp.StatusCode, b
	}

	// 3. GET /api/v1/health (unauthenticated local anonymous allowed)
	status, body := doReq(http.MethodGet, "/api/v1/health", nil, false)
	if status != http.StatusOK {
		t.Fatalf("GET /api/v1/health status=%d body=%s", status, body)
	}
	var env protocol.Envelope
	if err := json.Unmarshal(body, &env); err != nil || env.BizCode != 0 {
		t.Fatalf("health envelope invalid: err=%v env=%+v", err, env)
	}

	// 4. Verify Go server reads back Rust-seeded rows across core domains via /api/v1 RPC!
	readChecks := []struct {
		path    string
		payload string
		needle  string
	}{
		{"/api/v1/issue/list", `{}`, "Migrate storage layer to Go"},
		{"/api/v1/channel/list", `{}`, "ch_general"},
		{"/api/v1/note/list", `{}`, "note_body_1"},
		{"/api/v1/session/list", `{}`, "sess_1"},
		{"/api/v1/cron/list", `{}`, "cron_1"},
		{"/api/v1/memory/list", `{"agent":"arch"}`, "mem_1"},
	}
	for _, tc := range readChecks {
		st, b := doReq(http.MethodPost, tc.path, []byte(tc.payload), true)
		if st != http.StatusOK {
			t.Errorf("POST %s status=%d body=%s", tc.path, st, b)
			continue
		}
		var e protocol.Envelope
		if err := json.Unmarshal(b, &e); err != nil || e.BizCode != 0 {
			t.Errorf("POST %s envelope error: err=%v bizCode=%d body=%s", tc.path, err, e.BizCode, b)
			continue
		}
		if !strings.Contains(string(b), tc.needle) {
			t.Errorf("POST %s did not return Rust-seeded record containing %q; body=%s", tc.path, tc.needle, b)
		}
	}

	// 5. Verify all 6 slices via GET /api/v1/slice/{name}?once=1
	for _, sliceName := range []string{"board", "sessions", "collab", "inbox", "ops", "farm"} {
		st, b := doReq(http.MethodGet, "/api/v1/slice/"+sliceName+"?once=1", nil, true)
		if st != http.StatusOK {
			t.Errorf("GET /api/v1/slice/%s?once=1 status=%d body=%s", sliceName, st, b)
			continue
		}
		if _, err := canonicalJSON(b); err != nil {
			t.Errorf("GET /api/v1/slice/%s?once=1 invalid JSON: %v", sliceName, err)
		}
	}

	// 6. Verify native endpoint refused over HTTP with BizCodeRouteNotFound (100005)
	st, b := doReq(http.MethodPost, "/api/v1/attachment/file", []byte(`{"id":"att_1"}`), true)
	if st != http.StatusNotFound {
		t.Errorf("POST /api/v1/attachment/file status=%d, want 404 (body=%s)", st, b)
	}
	var natEnv protocol.Envelope
	if err := json.Unmarshal(b, &natEnv); err != nil || natEnv.BizCode != uint32(protocol.BizCodeRouteNotFound) {
		t.Errorf("POST /api/v1/attachment/file bizCode=%d, want %d", natEnv.BizCode, protocol.BizCodeRouteNotFound)
	}

	// 7. Verify local /mcp JSON-RPC 2.0 2-tool progressive gateway endpoint
	st, b = doReq(http.MethodPost, "/mcp", []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`), true)
	if st != http.StatusOK || !strings.Contains(string(b), "vv_list_tools") || !strings.Contains(string(b), "vv_call_tool") {
		t.Errorf("POST /mcp tools/list status=%d body=%s", st, b)
	}

	// 8. Verify live mutation writes cleanly into real 37 tables (ZERO extra/shadow tables!)
	st, b = doReq(http.MethodPost, "/api/v1/issue/create", []byte(`{"title":"Compat round-trip issue"}`), true)
	if st != http.StatusOK {
		t.Fatalf("POST /api/v1/issue/create status=%d body=%s", st, b)
	}

	// Close server and re-verify DB schema has ZERO drift and ZERO custom/shadow tables!
	if err := app.Close(ctx); err != nil {
		t.Fatalf("app.Close before schema check: %v", err)
	}
	checkDB := openSQLiteForCompat(t, dbPath)
	assertMigratedSessionSchema(t, checkDB, manifest)
}
