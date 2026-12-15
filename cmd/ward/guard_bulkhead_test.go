package main

import "testing"

func TestPuregoBulkheadRule(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", `module example.com/bulkheadtest

go 1.26

require github.com/ebitengine/purego v0.0.0
replace github.com/ebitengine/purego => ./fake_purego
`)
	writeTestFile(t, dir, "fake_purego/go.mod", "module github.com/ebitengine/purego\n\ngo 1.26\n")
	writeTestFile(t, dir, "fake_purego/purego.go", `package purego
func RegisterLibFunc(fptr any, handle uintptr, name string) {}
`)

	// Allowed inside pkg/nativeabi
	writeTestFile(t, dir, "pkg/nativeabi/abi.go", `package nativeabi
import "github.com/ebitengine/purego"
func bind(fn any, h uintptr) { purego.RegisterLibFunc(fn, h, "ok") }
`)
	// Forbidden outside pkg/nativeabi
	writeTestFile(t, dir, "pkg/audio/bad_abi.go", `package audio
import "github.com/ebitengine/purego"
var fn func()
func Init(h uintptr) { purego.RegisterLibFunc(&fn, h, "boom") }
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/bulkheadtest"

	rep, err := RunGuard(dir, []string{"./pkg/..."}, cfg)
	if err != nil {
		t.Fatalf("RunGuard: %v", err)
	}
	if !hasRule(rep.Violations, "no-unguarded-purego-register") {
		t.Fatalf("expected no-unguarded-purego-register violation, got %+v", rep.Violations)
	}
}
