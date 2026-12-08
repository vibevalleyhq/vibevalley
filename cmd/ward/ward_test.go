package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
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

func hasRule(violations []Violation, rule string) bool {
	return slices.ContainsFunc(violations, func(v Violation) bool { return v.Rule == rule })
}

func TestWardDetectsAllForbiddenPatternsAndDAGViolations(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/testmod\n\ngo 1.25\n")

	// 1. Clean internal/protocol package.
	writeTestFile(t, dir, "internal/protocol/types.go", `package protocol
type Item struct { ID string }
`)

	// 2. kit/bad imports internal/protocol (layer-dag violation) + bare go + fmt.Println.
	writeTestFile(t, dir, "kit/bad/bad.go", `package bad

import (
	"fmt"
	"example.com/testmod/internal/protocol"
)

func Run(it protocol.Item) {
	fmt.Println(it.ID)
	go func() {}()
}
`)

	// 3. internal/note uses map[string]any and imports sibling internal/media.
	writeTestFile(t, dir, "internal/media/media.go", `package media
type Clip struct{}
`)
	writeTestFile(t, dir, "internal/note/note.go", `package note

import "example.com/testmod/internal/media"

func Handle(_ media.Clip) map[string]any {
	return map[string]any{}
}
`)

	// 4. internal/core spawns goroutine (core-purity violation).
	writeTestFile(t, dir, "internal/core/pure.go", `package core

func BadPure() {
	go func() {}()
}
`)

	// 5. Build-tagged team file importing pgx in disallowed dir + untagged pgx import.
	writeTestFile(t, dir, "internal/desktop/pg_leak.go", `//go:build ignore

package desktop

import _ "github.com/jackc/pgx/v5"
`)

	// 6. CGo import in build-tagged file (zero-cgo violation).
	writeTestFile(t, dir, "kit/cgo_bad/cgo.go", `//go:build ignore

package cgo_bad

import "C"
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/testmod"
	report, err := RunGuard(dir, []string{"./kit/bad", "./internal/..."}, cfg)
	if err != nil {
		t.Fatalf("RunGuard failed: %v", err)
	}

	for _, rule := range []string{"layer-dag", "no-bare-go", "no-bare-print", "no-map-any", "core-purity", "team-isolation"} {
		if !hasRule(report.Violations, rule) {
			t.Errorf("expected violation for rule %q; got: %+v", rule, report.Violations)
		}
	}

	// Verify disk scanner catches zero-cgo even under build-ignored files.
	cgoReport, err := RunGuard(dir, []string{"./kit/cgo_bad"}, cfg)
	if err != nil {
		t.Fatalf("RunGuard cgo_bad failed: %v", err)
	}
	if !hasRule(cgoReport.Violations, "zero-cgo") {
		t.Errorf("expected zero-cgo violation; got: %+v", cgoReport.Violations)
	}
}

func TestWardAllowsAnnotatedExemptionsAndCleanRing0(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/cleanmod\n\ngo 1.25\n")
	writeTestFile(t, dir, "kit/db/sqlite.go", `package db

type Pool struct{}
`)
	writeTestFile(t, dir, "kit/db/pg_team.go", `//go:build team

package db

import _ "github.com/jackc/pgx/v5"
`)
	writeTestFile(t, dir, "internal/server/decoder.go", `package server

func DecodeBoundary() map[string]any { //ward:allow map-any
	return nil
}
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/cleanmod"
	report, err := RunGuard(dir, []string{"./internal/server", "./kit/db"}, cfg)
	if err != nil {
		t.Fatalf("RunGuard failed: %v", err)
	}
	if len(report.Violations) != 0 {
		t.Fatalf("expected 0 violations on annotated/team-isolated code, got: %+v", report.Violations)
	}

	// Self-check against real repository Ring 0 packages + cmd/ward!
	repoRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	realCfg := LoadGuardConfig(repoRoot)
	realReport, err := RunGuard(repoRoot, []string{
		"./kit/geom",
		"./kit/cache",
		"./kit/core",
		"./kit/telemetry",
		"./kit/net",
		"./cmd/ward",
	}, realCfg)
	if err != nil {
		t.Fatalf("RunGuard on Ring 0 failed: %v", err)
	}
	if len(realReport.Violations) != 0 {
		t.Fatalf("Ring 0 packages have ward violations:\n%+v", realReport.Violations)
	}

	doc, err := RunDoctor(repoRoot, []string{"./kit/geom", "./kit/cache", "./kit/core", "./kit/telemetry", "./kit/net", "./cmd/ward"}, realCfg)
	if err != nil {
		t.Fatalf("RunDoctor failed: %v", err)
	}
	if doc.TotalFiles == 0 || doc.TotalLines == 0 {
		t.Fatalf("unexpected empty doctor report: %+v", doc)
	}
}

func TestWardModernizeCatchesLegacyAndDeprecatedAPIs(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/modtest\n\ngo 1.27\n")
	writeTestFile(t, dir, "kit/legacy/legacy.go", `package legacy

// OldHelper is obsolete.
//
// Deprecated: Use NewHelper instead.
func OldHelper() int { return 1 }

func NewHelper() int { return 2 }
`)
	writeTestFile(t, dir, "kit/caller/caller.go", `package caller

import "example.com/modtest/kit/legacy"

func Use(x interface{}) int {
	total := 0
	for i := 0; i < 3; i++ {
		total += legacy.OldHelper()
	}
	_ = x
	return total
}
`)

	report, err := RunModernize(dir, []string{"./kit/..."})
	if err != nil {
		t.Fatalf("RunModernize failed: %v", err)
	}
	rules := map[string]int{}
	for _, f := range report.Findings {
		rules[f.Rule]++
	}
	if rules["modernize/any"] == 0 {
		t.Fatalf("expected modernize/any finding, got %+v", report.Findings)
	}
	if rules["modernize/rangeint"] == 0 {
		t.Fatalf("expected modernize/rangeint finding, got %+v", report.Findings)
	}
	if rules["modernize/deprecated"] == 0 {
		t.Fatalf("expected modernize/deprecated finding, got %+v", report.Findings)
	}
}

func TestWardDesktopUIRules(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/uitest\n\ngo 1.25\n")

	// Minimal stub packages matching real type signatures.
	writeTestFile(t, dir, "kit/core/tasks.go", `package core
import "context"
type TaskGroup struct{}
func (t *TaskGroup) Go(_ string, fn func(context.Context)) { fn(context.Background()) }
`)
	writeTestFile(t, dir, "kit/style/style.go", `package style
type Attr struct{}
func Font(_ string) Attr { return Attr{} }
func FontWeight(_ int) Attr { return Attr{} }
`)
	writeTestFile(t, dir, "kit/ui/ui.go", `package ui
type Signal[T any] struct{ v T }
func (s *Signal[T]) Set(v T) { s.v = v }
func (s *Signal[T]) Update(fn func(T) T) { s.v = fn(s.v) }
type Elem struct{}
func (e Elem) OnClick(fn func()) Elem { return e }
func (e Elem) Children(fn func()) Elem { return e }
`)
	writeTestFile(t, dir, "internal/desktop/bridge/bridge.go", `package bridge
type Bridge struct{}
func (b *Bridge) Call(_ string) {}
`)
	writeTestFile(t, dir, "internal/desktop/platform/host.go", `package platform
type Host struct{}
func (h *Host) Update(fn func()) { fn() }
`)
	writeTestFile(t, dir, "internal/desktop/shell/shell.go", `package shell
import (
	"example.com/uitest/internal/desktop/bridge"
	"example.com/uitest/internal/desktop/platform"
)
type Shell struct {
	Bridge *bridge.Bridge
	Host   *platform.Host
}
func (s *Shell) Bump() {}
func (s *Shell) L(zh, en string) string { return en }
`)
	// Bad tokens.go placing PingFang SC after system-ui.
	writeTestFile(t, dir, "kit/ui/components/tokens.go", `package components
type TypographyTokens struct{ Sans string }
var DefaultTypography = TypographyTokens{
	Sans: "system-ui, PingFang SC, sans-serif",
}
`)
	// Bad view triggering all 4 rules, plus clean event-handler & Host.Update usages that must NOT trigger.
	writeTestFile(t, dir, "internal/desktop/views/bad_view.go", `package views
import (
	"context"
	"os"
	"example.com/uitest/internal/desktop/shell"
	"example.com/uitest/kit/core"
	"example.com/uitest/kit/style"
	"example.com/uitest/kit/ui"
)
func renderBad(s *shell.Shell, sig *ui.Signal[string], tg *core.TaskGroup) {
	_ = style.Font("Helvetica")
	_ = style.FontWeight(700)
	_, _ = os.Stat(".")
	s.Bridge.Call("repo.list")
	sig.Set("bad-in-render")
	s.Bump()
	_ = s.L("中文", "English")

	// Clean: event handler callback is allowed to call Bridge/Set/Bump.
	var el ui.Elem
	el.OnClick(func() {
		s.Bridge.Call("ok-in-click")
		sig.Set("ok-in-click")
		s.Bump()
	})

	// Bad: off-thread signal write in TaskGroup.Go; clean: inside Host.Update.
	tg.Go("bg", func(_ context.Context) {
		s.Bump()
		s.Host.Update(func() {
			sig.Set("ok-on-ui-thread")
			s.Bump()
		})
	})
}
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/uitest"
	report, err := RunGuard(dir, []string{"./kit/ui/components", "./internal/desktop/views"}, cfg)
	if err != nil {
		t.Fatalf("RunGuard failed: %v", err)
	}

	for _, rule := range []string{
		"no-sync-io-in-render",
		"no-signal-write-in-render",
		"no-ui-signal-in-goroutine",
		"ui-typography-ssot",
		"no-inline-bilingual",
	} {
		if !hasRule(report.Violations, rule) {
			t.Errorf("expected violation for rule %q; got: %+v", rule, report.Violations)
		}
	}

	// Ensure clean OnClick and Host.Update lines were NOT flagged.
	for _, v := range report.Violations {
		if v.File == "internal/desktop/views/bad_view.go" && (v.Line >= 21 && v.Line <= 25 || v.Line >= 30 && v.Line <= 33) {
			t.Errorf("unexpected false positive on clean callback line: %s", v.String())
		}
	}
}
