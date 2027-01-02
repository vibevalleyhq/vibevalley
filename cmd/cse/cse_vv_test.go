package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/pkg/cse"
)

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func hasRule(fs []cse.Finding, rule string) bool {
	return slices.ContainsFunc(fs, func(f cse.Finding) bool { return f.Rule == rule })
}

func TestCSEDogfoodsZeroDebtAndRegistrySync(t *testing.T) {
	repoRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := cse.LoadConfigStrict(repoRoot, VibeValleyDefaultConfig())
	if err != nil {
		t.Fatalf("LoadConfigStrict: %v", err)
	}
	reg := BuildVibeValleyRegistry()

	// 1. Every Rule literal and .Allows(..., "<tag>") literal in pkg/cse and cmd/cse must exist in Registry.
	catalog := reg.BuildReport(cfg)
	ruleSet := make(map[string]bool, len(catalog.Rules))
	for _, r := range catalog.Rules {
		ruleSet[r.ID] = true
	}
	tagSet := make(map[string]bool, len(catalog.AllowTags))
	for _, tag := range catalog.AllowTags {
		tagSet[tag] = true
	}
	for _, relDir := range []string{"pkg/cse", "cmd/cse"} {
		dir := filepath.Join(repoRoot, relDir)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			src := string(raw)
			verifySourceRuleLiterals(t, relDir+"/"+e.Name(), src, ruleSet)
			verifySourceAllowLiterals(t, relDir+"/"+e.Name(), src, tagSet)
		}
	}

	// 2. pkg/cse and cmd/cse themselves must pass guard, modernize, and strict complexity thresholds with 0 debt and 0 //cse:allow directives.
	patterns := []string{"./pkg/cse/...", "./cmd/cse/..."}
	snap, err := cse.LoadSnapshot(repoRoot, patterns, cfg, cse.LoadOptions{
		NeedPackages: true,
		NeedDiskGo:   true,
	})
	if err != nil {
		t.Fatalf("LoadSnapshot: %v", err)
	}
	for _, pkg := range snap.Packages {
		for _, f := range pkg.Syntax {
			fn := pkg.Fset.Position(f.Package).Filename
			if strings.HasSuffix(fn, "_test.go") {
				continue
			}
			allows := cse.ParseAllowComments(pkg.Fset, f)
			if len(allows.ByLine) > 0 || len(allows.FileAll) > 0 {
				t.Errorf("%s must dogfood zero //cse:allow directives", cse.RelPath(repoRoot, fn))
			}
		}
	}
	graph := cse.BuildDepGraphFromPackages(snap, cfg)
	guardRep := RunGuardOnSnapshot(snap, graph, cfg, reg)
	if len(guardRep.Violations) != 0 {
		t.Fatalf("pkg/cse + cmd/cse guard violations: %+v", guardRep.Violations)
	}
	modRep, err := cse.RunModernize(snap)
	if err != nil {
		t.Fatalf("RunModernize: %v", err)
	}
	if len(modRep.Findings) != 0 {
		t.Fatalf("pkg/cse + cmd/cse modernize findings: %+v", modRep.Findings)
	}
	comp := cse.AnalyzeComplexity(snap, cfg)
	if len(comp.OversizedFiles) != 0 {
		t.Fatalf("pkg/cse + cmd/cse oversized files (>%dL): %+v", cfg.Thresholds.MaxFileLines, comp.OversizedFiles)
	}
	if len(comp.ComplexFuncs) != 0 {
		t.Fatalf("pkg/cse + cmd/cse functions exceeding CC %d: %+v", cfg.Thresholds.MaxFuncCC, comp.ComplexFuncs)
	}
	if len(comp.DeepFuncs) != 0 {
		t.Fatalf("pkg/cse + cmd/cse functions exceeding nesting %d: %+v", cfg.Thresholds.MaxFuncNesting, comp.DeepFuncs)
	}
	if len(comp.OversizedPkgFiles) != 0 {
		t.Fatalf("pkg/cse + cmd/cse packages exceeding file cap %d: %+v", cfg.Thresholds.MaxPkgFiles, comp.OversizedPkgFiles)
	}
	if len(comp.ScatteredReceivers) != 0 {
		t.Fatalf("pkg/cse + cmd/cse receivers exceeding scatter cap %d: %+v", cfg.Thresholds.MaxReceiverFiles, comp.ScatteredReceivers)
	}
	if len(comp.MutableGlobals) != 0 {
		t.Fatalf("pkg/cse + cmd/cse mutable package-level globals: %+v", comp.MutableGlobals)
	}
}

func verifySourceRuleLiterals(t *testing.T, file, src string, ruleSet map[string]bool) {
	t.Helper()
	rem := src
	for {
		_, after, ok := strings.Cut(rem, "Rule:")
		if !ok {
			return
		}
		rem = after
		trimmed := strings.TrimLeft(rem, " \t")
		if !strings.HasPrefix(trimmed, `"`) {
			continue
		}
		end := strings.IndexByte(trimmed[1:], '"')
		if end < 0 {
			continue
		}
		id := trimmed[1 : 1+end]
		if id == "compile" || id == "compile-error" {
			continue
		}
		if strings.HasPrefix(id, "modernize/") {
			id = "modernize/*"
		}
		if !ruleSet[id] {
			t.Errorf("%s emits unregistered Rule %q", file, id)
		}
	}
}

func verifySourceAllowLiterals(t *testing.T, file, src string, tagSet map[string]bool) {
	t.Helper()
	rem := src
	for {
		_, after, ok := strings.Cut(rem, ".Allows(")
		if !ok {
			return
		}
		rem = after
		end := strings.IndexByte(rem, ')')
		if end < 0 {
			continue
		}
		args := rem[:end]
		comma := strings.IndexByte(args, ',')
		if comma < 0 {
			continue
		}
		arg2 := strings.TrimSpace(args[comma+1:])
		if len(arg2) >= 2 && arg2[0] == '"' && arg2[len(arg2)-1] == '"' {
			tag := arg2[1 : len(arg2)-1]
			if !tagSet[tag] {
				t.Errorf("%s checks unregistered allow tag %q", file, tag)
			}
		}
	}
}

func TestVibeValleyCoreSSOTAndMyGoGuards(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/vvguard\n\ngo 1.27\n")
	writeTestFile(t, dir, "internal/protocol/types.go", `package protocol
type ProjectId string
type Project struct{ Name string }
type Settings struct{ DeepseekApiKey *string }
type Issue struct{ AssignedAgent *string }
`)
	writeTestFile(t, dir, "pkg/bad/bad.go", `package bad
import (
	"fmt"
	"example.com/vvguard/internal/protocol"
)
func Run(p protocol.Project) map[string]any {
	fmt.Println(p.Name)
	go func() {}()
	return nil
}
`)
	writeTestFile(t, dir, "internal/core/impure.go", `package core
import (
	"os"
	"time"
)
func Bad() int64 {
	_, _ = os.ReadFile("x")
	return time.Now().Unix()
}
`)
	writeTestFile(t, dir, "internal/server/shadow.go", `package server
import (
	"os"
	"example.com/vvguard/internal/protocol"
)
var shadow map[protocol.ProjectId]protocol.Project
func Leak(s protocol.Settings, iss protocol.Issue) {
	_ = os.Getenv("VIBEVALLEY_PORT")
	_ = s.DeepseekApiKey
	_ = iss.AssignedAgent
}
`)
	writeTestFile(t, dir, "fake/ui/ui.go", `package ui
type Signal[T any] struct{ v T }
func (s *Signal[T]) Get() T { return s.v }
func (s *Signal[T]) Set(v T) { s.v = v }
func Effect(fn func()) { fn() }
`)
	writeTestFile(t, dir, "gui/pages/board/bad_ui.go", `package board
import (
	"sync"
	myui "example.com/vvguard/fake/ui"
)
type BadPage struct { mu sync.Mutex }
func Loop(sig *myui.Signal[int]) {
	myui.Effect(func() {
		v := sig.Get()
		sig.Set(v + 1)
	})
}
`)

	cfg := VibeValleyDefaultConfig()
	cfg.ModulePrefix = "example.com/vvguard"
	cfg.Topology.EntrypointPrefixes = nil // synthetic subset test
	reg := BuildVibeValleyRegistry()

	rep, err := RunGuard(dir, []string{"./pkg/...", "./internal/...", "./gui/..."}, cfg, reg)
	if err != nil {
		t.Fatalf("RunGuard: %v", err)
	}
	for _, want := range []string{
		"layer-dag",
		"no-map-any",
		"no-bare-go",
		"no-bare-print",
		"core-purity",
		"no-svc-memory-shadow",
		"no-raw-vibevalley-env",
		"no-raw-settings-secret",
		"no-assigned-agent-ui",
		"no-page-mutex",
		"no-effect-signal-loop",
	} {
		if !hasRule(rep.Violations, want) {
			t.Errorf("expected violation %q, got %+v", want, rep.Violations)
		}
	}
}

func TestLeakedMyGoTesterAndPuregoBulkhead(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", `module example.com/hygiene

go 1.27

require github.com/ebitengine/purego v0.0.0
replace github.com/ebitengine/purego => ./fake_purego
`)
	writeTestFile(t, dir, "fake_purego/go.mod", "module github.com/ebitengine/purego\n\ngo 1.27\n")
	writeTestFile(t, dir, "fake_purego/purego.go", "package purego\nfunc RegisterLibFunc(fptr any, handle uintptr, name string) {}\n")
	writeTestFile(t, dir, "pkg/nativeabi/ok.go", `package nativeabi
import "github.com/ebitengine/purego"
func Bind(fn any, h uintptr) { purego.RegisterLibFunc(fn, h, "ok") }
`)
	writeTestFile(t, dir, "pkg/audio/bad.go", `package audio
import "github.com/ebitengine/purego"
var f func()
func Bad(h uintptr) { purego.RegisterLibFunc(&f, h, "bad") }
`)
	writeTestFile(t, dir, "gui/demo/demo_test.go", `package demo
import (
	"testing"
	myui "github.com/egoist/mygo/ui"
)
func TestLeak(t *testing.T) {
	tt := myui.NewTester(func() {}, 320, 240)
	tt.Frame()
}
`)

	cfg := VibeValleyDefaultConfig()
	cfg.ModulePrefix = "example.com/hygiene"
	cfg.Topology.EntrypointPrefixes = nil
	reg := BuildVibeValleyRegistry()

	rep, err := RunGuard(dir, []string{"./pkg/...", "./gui/..."}, cfg, reg)
	if err != nil {
		t.Fatalf("RunGuard: %v", err)
	}
	for _, want := range []string{"no-unguarded-purego-register", "no-leaked-tester"} {
		if !hasRule(rep.Violations, want) {
			t.Errorf("expected violation %q, got %+v", want, rep.Violations)
		}
	}
}

func TestPkgXPurityGuard(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/pkgx\n\ngo 1.27\n")
	writeTestFile(t, dir, "pkg/core/core.go", "package core\nconst Tag = \"v1\"\n")
	writeTestFile(t, dir, "pkg/x/clean/clean.go", "package clean\nconst Prefix = \"ok:\"\nfunc Format(s string) string { return Prefix + s }\n")
	writeTestFile(t, dir, "pkg/x/impure/impure.go", `package impure
import (
	"os"
	"time"
	"example.com/pkgx/pkg/core"
)
var leakedState = 1
func Bad() string {
	go func() {}()
	_, _ = os.ReadFile("a")
	_ = time.Now()
	return core.Tag
}
`)

	cfg := VibeValleyDefaultConfig()
	cfg.ModulePrefix = "example.com/pkgx"
	cfg.Topology.EntrypointPrefixes = nil
	reg := BuildVibeValleyRegistry()

	rep, err := RunGuard(dir, []string{"./pkg/..."}, cfg, reg)
	if err != nil {
		t.Fatalf("RunGuard: %v", err)
	}
	var pkgXCount int
	for _, f := range rep.Violations {
		if strings.HasPrefix(f.File, "pkg/x/clean/") {
			t.Fatalf("pure pkg/x/clean must have 0 violations, got %s", f.String())
		}
		if f.Rule == "pkg-x-purity" {
			pkgXCount++
		}
	}
	// Expect 5 pkg-x-purity findings: forbidden import pkg/core (1) + package-level var (1) + go stmt (1) + os.ReadFile (1) + time.Now() (1).
	if pkgXCount != 5 {
		t.Fatalf("expected 5 pkg-x-purity violations on pkg/x/impure, got %d: %+v", pkgXCount, rep.Violations)
	}
}

func TestGUICapabilityBypassBlocked(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/guibypass\n\ngo 1.27\n")
	writeTestFile(t, dir, "gui/pages/demo/bad.go", `package demo
import "os/exec"
func Run() error { return exec.Command("git", "status").Run() }
`)
	writeTestFile(t, dir, "gui/host/workspace/ok.go", `package workspace
import "os/exec"
func Run() error { return exec.Command("git", "status").Run() }
`)

	cfg := VibeValleyDefaultConfig()
	cfg.ModulePrefix = "example.com/guibypass"
	cfg.Topology.EntrypointPrefixes = nil
	reg := BuildVibeValleyRegistry()

	rep, err := RunGuard(dir, []string{"./gui/..."}, cfg, reg)
	if err != nil {
		t.Fatalf("RunGuard: %v", err)
	}
	if !hasRule(rep.Violations, "deep-capability-bypass") {
		t.Fatalf("expected deep-capability-bypass on gui/pages/demo, got %+v", rep.Violations)
	}
	for _, f := range rep.Violations {
		if strings.HasPrefix(f.File, "gui/host/workspace/") {
			t.Fatalf("gui/host/workspace must be allowed to use os/exec, got %s", f.String())
		}
	}
}

func TestNoteSingleWriterAndNoIgnoredRepoPut(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/noteguard\n\ngo 1.27\n")
	writeTestFile(t, dir, "internal/store/issue_bad.go", `package store
type q struct{}
func (q) IssueInsertBodyNote() {}
func (q) NoteInsertRow() {}
func bad(x q) { x.IssueInsertBodyNote(); x.NoteInsertRow() }
`)
	writeTestFile(t, dir, "internal/store/note_ok.go", `package store
type nq struct{}
func (nq) NoteInsertOk() {}
func ok(x nq) { x.NoteInsertOk() }
`)
	writeTestFile(t, dir, "internal/server/put_check.go", `package server
type repo struct{}
func (repo) Put() error { return nil }
func (repo) SetBodyNote() (int, error) { return 0, nil }
func bad(r repo) error {
	_ = r.Put()
	_, _ = r.SetBodyNote()
	return r.Put()
}
`)

	cfg := VibeValleyDefaultConfig()
	cfg.ModulePrefix = "example.com/noteguard"
	cfg.Topology.EntrypointPrefixes = nil
	reg := BuildVibeValleyRegistry()

	rep, err := RunGuard(dir, []string{"./internal/..."}, cfg, reg)
	if err != nil {
		t.Fatalf("RunGuard: %v", err)
	}
	var noteWriterHits, ignoredPutHits int
	for _, f := range rep.Violations {
		if strings.HasPrefix(f.File, "internal/store/note_ok.go") {
			t.Fatalf("internal/store/note_ok.go must have 0 violations, got %s", f.String())
		}
		switch f.Rule {
		case "note-single-writer":
			noteWriterHits++
		case "no-ignored-repo-put":
			ignoredPutHits++
		}
	}
	if noteWriterHits != 2 {
		t.Fatalf("expected 2 note-single-writer violations, got %d: %+v", noteWriterHits, rep.Violations)
	}
	if ignoredPutHits != 2 {
		t.Fatalf("expected 2 no-ignored-repo-put violations, got %d: %+v", ignoredPutHits, rep.Violations)
	}
}
