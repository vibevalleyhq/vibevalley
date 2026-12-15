package main

import (
	"testing"
)

func TestWireCompatAndPuregoBulkheadRules(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/wiretest\n\ngo 1.26\n")
	writeTestFile(t, dir, "github.com/ebitengine/purego/purego.go", `package purego
func RegisterLibFunc(fptr any, handle uintptr, name string) {}
`)
	// Update go.mod with replace for local fake purego
	writeTestFile(t, dir, "go.mod", `module example.com/wiretest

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

	// Protocol package with endpoint + slice
	writeTestFile(t, dir, "internal/protocol/proto.go", `package protocol

type Endpoint struct {
	Op     string
	Module string
	Input  string
	Result string
}

type Status string
const (
	StatusOpen   Status = "open"
	StatusClosed Status = "closed"
)

type Issue struct {
	Id     string `+"`json:\"id\"`"+`
	Title  string `+"`json:\"title\"`"+`
	Status Status `+"`json:\"status\"`"+`
}

type BoardSlice struct {
	Seq    int64   `+"`json:\"seq\"`"+`
	Issues []Issue `+"`json:\"issues\"`"+`
}

var Endpoints = []Endpoint{
	{Op: "issue.get", Module: "issue", Input: "String", Result: "Issue"},
	{Op: "issue.list", Module: "issue", Result: "Vec<Issue>"},
}
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/wiretest"

	// 1. Write initial v1_wire.lock baseline.
	_, _, pkgs, err := LoadWardPackages(dir, []string{"./pkg/...", "./internal/..."})
	if err != nil {
		t.Fatalf("LoadWardPackages: %v", err)
	}
	snap, ok, err := ExtractProtocolWireSchema(pkgs, cfg.ModulePrefix)
	if err != nil || !ok {
		t.Fatalf("ExtractProtocolWireSchema: ok=%v err=%v", ok, err)
	}
	if err := WriteWireLock(dir, snap); err != nil {
		t.Fatalf("WriteWireLock: %v", err)
	}

	// Verify purego violation triggers and wire compat has 0 violations against fresh baseline.
	rep1, err := RunGuard(dir, []string{"./pkg/...", "./internal/..."}, cfg)
	if err != nil {
		t.Fatalf("RunGuard 1: %v", err)
	}
	if !hasRule(rep1.Violations, "no-unguarded-purego-register") {
		t.Fatalf("expected no-unguarded-purego-register violation, got %+v", rep1.Violations)
	}
	if hasRule(rep1.Violations, "v1-wire-compat") {
		t.Fatalf("unexpected v1-wire-compat violation on fresh lock: %+v", rep1.Violations)
	}

	// 2. Additive field + enum constant must pass with 0 v1-wire-compat violations.
	writeTestFile(t, dir, "internal/protocol/proto.go", `package protocol

type Endpoint struct {
	Op     string
	Module string
	Input  string
	Result string
}

type Status string
const (
	StatusOpen     Status = "open"
	StatusClosed   Status = "closed"
	StatusArchived Status = "archived"
)

type Issue struct {
	Id       string  `+"`json:\"id\"`"+`
	Title    string  `+"`json:\"title\"`"+`
	Status   Status  `+"`json:\"status\"`"+`
	Priority *string `+"`json:\"priority,omitempty\"`"+`
}

type BoardSlice struct {
	Seq    int64   `+"`json:\"seq\"`"+`
	Issues []Issue `+"`json:\"issues\"`"+`
}

var Endpoints = []Endpoint{
	{Op: "issue.get", Module: "issue", Input: "String", Result: "Issue"},
	{Op: "issue.list", Module: "issue", Result: "Vec<Issue>"},
	{Op: "issue.archive", Module: "issue", Input: "String"},
}
`)
	repAdd, err := RunGuard(dir, []string{"./internal/..."}, cfg)
	if err != nil {
		t.Fatalf("RunGuard additive: %v", err)
	}
	if hasRule(repAdd.Violations, "v1-wire-compat") {
		t.Fatalf("additive wire change should not fail v1-wire-compat, got %+v", repAdd.Violations)
	}

	// 3. Breaking changes (renaming `title` -> `headline`, removing `issue.list`, deleting `StatusClosed`) must trigger v1-wire-compat!
	writeTestFile(t, dir, "internal/protocol/proto.go", `package protocol

type Endpoint struct {
	Op     string
	Module string
	Input  string
	Result string
}

type Status string
const (
	StatusOpen Status = "open"
)

type Issue struct {
	Id       string `+"`json:\"id\"`"+`
	Headline string `+"`json:\"headline\"`"+`
	Status   Status `+"`json:\"status\"`"+`
}

type BoardSlice struct {
	Seq    int64   `+"`json:\"seq\"`"+`
	Issues []Issue `+"`json:\"issues\"`"+`
}

var Endpoints = []Endpoint{
	{Op: "issue.get", Module: "issue", Input: "String", Result: "Issue"},
}
`)
	repBreak, err := RunGuard(dir, []string{"./internal/..."}, cfg)
	if err != nil {
		t.Fatalf("RunGuard breaking: %v", err)
	}
	wireViolations := 0
	for _, v := range repBreak.Violations {
		if v.Rule == "v1-wire-compat" {
			wireViolations++
		}
	}
	if wireViolations < 3 {
		t.Fatalf("expected at least 3 v1-wire-compat violations (endpoint removal, field rename, enum removal), got %d: %+v",
			wireViolations, repBreak.Violations)
	}
}
