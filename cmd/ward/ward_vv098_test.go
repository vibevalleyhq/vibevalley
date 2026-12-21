package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadGuardConfigStrictFailsOnMalformedTOML(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ward.toml"), []byte("[go_guard\nmax_file_lines = nope\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadGuardConfigStrict(dir); err == nil {
		t.Fatalf("expected error on malformed ward.toml")
	}
	if code := runCLI([]string{"rules", "-root", dir}); code != 2 {
		t.Fatalf("expected exit 2 on malformed ward.toml, got %d", code)
	}
}

func TestDoctorStrictRatchet(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfg := DefaultGuardConfig()
	cfg.MaxFileLines = 10

	hotPath := filepath.Join(dir, "internal", "foo", "big.go")
	if err := os.MkdirAll(filepath.Dir(hotPath), 0o755); err != nil {
		t.Fatal(err)
	}
	writeLines := func(path string, n int) {
		var b strings.Builder
		b.WriteString("package foo\n")
		for i := 1; i < n; i++ {
			b.WriteString("// line\n")
		}
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeLines(hotPath, 15)
	rep, err := RunDoctor(dir, []string{"./internal/..."}, cfg)
	if err != nil {
		t.Fatalf("RunDoctor: %v", err)
	}
	if err := WriteWardLock(dir, cfg, rep); err != nil {
		t.Fatalf("WriteWardLock: %v", err)
	}

	// Unchanged hotspot passes strict check.
	lock, err := LoadWardLock(dir)
	if err != nil {
		t.Fatalf("LoadWardLock: %v", err)
	}
	if vs := CheckDoctorStrict(&rep, cfg, lock); len(vs) != 0 {
		t.Fatalf("expected 0 violations on unchanged hotspot, got %+v", vs)
	}

	// Growing existing hotspot fails strict check.
	writeLines(hotPath, 17)
	rep2, err := RunDoctor(dir, []string{"./internal/..."}, cfg)
	if err != nil {
		t.Fatalf("RunDoctor 2: %v", err)
	}
	if vs := CheckDoctorStrict(&rep2, cfg, lock); len(vs) != 1 || !strings.Contains(vs[0].Message, "grew") {
		t.Fatalf("expected hotspot growth violation, got %+v", vs)
	}

	// Adding a brand new file > max_file_lines fails strict check.
	writeLines(hotPath, 15)
	newHot := filepath.Join(dir, "internal", "foo", "new_big.go")
	writeLines(newHot, 12)
	rep3, err := RunDoctor(dir, []string{"./internal/..."}, cfg)
	if err != nil {
		t.Fatalf("RunDoctor 3: %v", err)
	}
	if vs := CheckDoctorStrict(&rep3, cfg, lock); len(vs) != 1 || !strings.Contains(vs[0].Message, "new file") {
		t.Fatalf("expected new file violation, got %+v", vs)
	}
}

func TestWardGuardClosedBlindSpots(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	mustWrite := func(rel, content string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("go.mod", "module example.com/testmod\n\ngo 1.24\n")
	mustWrite("internal/server/srv.go", "package server\nfunc Srv() {}\n")
	// 1. L1 support internal/env importing internal/server (layer-dag)
	mustWrite("internal/env/env.go", "package env\nimport \"example.com/testmod/internal/server\"\nfunc E() { server.Srv() }\n")
	// 2. kit/ using unannotated map[string]any (no-map-any) + unknown allow tag
	mustWrite("pkg/sample/sample.go", "package sample\nvar M map[string]any //ward:allow bogus-tag\n")
	// 3. internal/core using time.Now() and os.ReadFile (core-purity)
	mustWrite("internal/core/pure.go", "package core\nimport (\n\t\"os\"\n\t\"time\"\n)\nfunc Bad() (int64, []byte) {\n\tb, _ := os.ReadFile(\"x\")\n\treturn time.Now().Unix(), b\n}\n")
	// 4. Domain engine horizontal isolation: internal/connector importing sibling internal/setting, internal/server, and legacy domains
	mustWrite("internal/server/domains/dom.go", "package domains\nfunc D() {}\n")
	mustWrite("internal/setting/set.go", "package setting\nfunc S() {}\n")
	mustWrite("internal/connector/conn.go", "package connector\nimport (\n\t\"example.com/testmod/internal/server/domains\"\n\t\"example.com/testmod/internal/setting\"\n\t\"example.com/testmod/internal/server\"\n)\nfunc C() { domains.D(); setting.S(); server.Srv() }\n")

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/testmod"
	report, err := RunGuard(dir, []string{"./pkg/...", "./internal/..."}, cfg)
	if err != nil {
		t.Fatalf("RunGuard: %v", err)
	}

	hasRule := func(rule, substr string) bool {
		for _, v := range report.Violations {
			if v.Rule == rule && strings.Contains(v.Message, substr) {
				return true
			}
		}
		return false
	}
	if !hasRule("layer-dag", "internal/env") {
		t.Fatalf("expected layer-dag violation for internal/env, got %+v", report.Violations)
	}
	if !hasRule("no-map-any", "map[string]any") {
		t.Fatalf("expected no-map-any violation in pkg/, got %+v", report.Violations)
	}
	if !hasRule("unknown-allow-tag", "bogus-tag") {
		t.Fatalf("expected unknown-allow-tag violation, got %+v", report.Violations)
	}
	if !hasRule("core-purity", "time.Now()") {
		t.Fatalf("expected core-purity violation for time.Now() in internal/core, got %+v", report.Violations)
	}
	if !hasRule("core-purity", "os.ReadFile") {
		t.Fatalf("expected core-purity violation for os.ReadFile in internal/core, got %+v", report.Violations)
	}
	if !hasRule("layer-dag", "must not import sibling domain") {
		t.Fatalf("expected layer-dag violation for sibling domain engine import, got %+v", report.Violations)
	}
	if !hasRule("layer-dag", "must not import server package") {
		t.Fatalf("expected layer-dag violation for domain->server import, got %+v", report.Violations)
	}
	if !hasRule("layer-dag", "must not import retired legacy") {
		t.Fatalf("expected layer-dag violation for legacy domains import, got %+v", report.Violations)
	}
}

func TestRulesAndGraphReports(t *testing.T) {
	t.Parallel()
	cfg := DefaultGuardConfig()
	rules := BuildRulesReport(cfg)
	if len(rules.Rules) < 8 {
		t.Fatalf("expected at least 8 rules, got %d", len(rules.Rules))
	}
}
