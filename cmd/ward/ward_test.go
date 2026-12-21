package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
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

	// 2. pkg/bad imports internal/protocol (layer-dag violation) + bare go + fmt.Println.
	writeTestFile(t, dir, "pkg/bad/bad.go", `package bad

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

	// 5. CGo import in build-tagged file (zero-cgo violation).
	writeTestFile(t, dir, "pkg/cgo_bad/cgo.go", `//go:build ignore

package cgo_bad

import "C"
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/testmod"
	report, err := RunGuard(dir, []string{"./pkg/bad", "./internal/..."}, cfg)
	if err != nil {
		t.Fatalf("RunGuard failed: %v", err)
	}

	for _, rule := range []string{"layer-dag", "no-bare-go", "no-bare-print", "no-map-any", "core-purity"} {
		if !hasRule(report.Violations, rule) {
			t.Errorf("expected violation for rule %q; got: %+v", rule, report.Violations)
		}
	}

	// Verify disk scanner catches zero-cgo even under build-ignored files.
	cgoReport, err := RunGuard(dir, []string{"./pkg/cgo_bad"}, cfg)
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
	writeTestFile(t, dir, "pkg/db/sqlite.go", `package db

type Pool struct{}
`)
	writeTestFile(t, dir, "internal/server/decoder.go", `package server

func DecodeBoundary() map[string]any { //ward:allow map-any
	return nil
}
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/cleanmod"
	report, err := RunGuard(dir, []string{"./internal/server", "./pkg/db"}, cfg)
	if err != nil {
		t.Fatalf("RunGuard failed: %v", err)
	}
	if len(report.Violations) != 0 {
		t.Fatalf("expected 0 violations on annotated code, got: %+v", report.Violations)
	}

	// Self-check against real repository Ring 0 packages + cmd/ward!
	repoRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	realCfg := LoadGuardConfig(repoRoot)
	realReport, err := RunGuard(repoRoot, []string{
		"./pkg/audio",
		"./pkg/cache",
		"./pkg/core",
		"./pkg/telemetry",
		"./pkg/net",
		"./cmd/ward",
	}, realCfg)
	if err != nil {
		t.Fatalf("RunGuard on Ring 0 failed: %v", err)
	}
	if len(realReport.Violations) != 0 {
		t.Fatalf("Ring 0 packages have ward violations:\n%+v", realReport.Violations)
	}

	doc, err := RunDoctor(repoRoot, []string{"./pkg/audio", "./pkg/cache", "./pkg/core", "./pkg/telemetry", "./pkg/net", "./cmd/ward"}, realCfg)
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
	writeTestFile(t, dir, "pkg/legacy/legacy.go", `package legacy

// OldHelper is obsolete.
//
// Deprecated: Use NewHelper instead.
func OldHelper() int { return 1 }

func NewHelper() int { return 2 }
`)
	writeTestFile(t, dir, "pkg/caller/caller.go", `package caller

import "example.com/modtest/pkg/legacy"

func Use(x interface{}) int {
	total := 0
	for i := 0; i < 3; i++ {
		total += legacy.OldHelper()
	}
	_ = x
	return total
}
`)

	report, err := RunModernize(dir, []string{"./pkg/..."})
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
	writeTestFile(t, dir, "pkg/core/tasks.go", `package core
import "context"
type TaskGroup struct{}
func (t *TaskGroup) Go(_ string, fn func(context.Context)) { fn(context.Background()) }
`)
	writeTestFile(t, dir, "pkg/style/style.go", `package style
type Attr struct{}
func Font(_ string) Attr { return Attr{} }
func FontWeight(_ int) Attr { return Attr{} }
`)
	writeTestFile(t, dir, "fake/ui/ui.go", `package ui
type Signal[T any] struct{ v T }
func (s *Signal[T]) Set(v T) { s.v = v }
func (s *Signal[T]) Update(fn func(T) T) { s.v = fn(s.v) }
type Elem struct{}
func (e Elem) OnClick(fn func()) Elem { return e }
func (e Elem) Children(fn func()) Elem { return e }
`)
	writeTestFile(t, dir, "internal/client/bridge/bridge.go", `package bridge
type Bridge struct{}
func (b *Bridge) Call(_ string) {}
`)
	writeTestFile(t, dir, "gui/host/platform/host.go", `package platform
type Host struct{}
func (h *Host) Update(fn func()) { fn() }
`)
	writeTestFile(t, dir, "gui/shell/desktop/shell.go", `package shell
import (
	"example.com/uitest/internal/client/bridge"
	"example.com/uitest/gui/host/platform"
)
type Shell struct {
	Bridge *bridge.Bridge
	Host   *platform.Host
}
func (s *Shell) Bump() {}
func (s *Shell) L(zh, en string) string { return en }
`)
	// Bad tokens.go placing PingFang SC after system-ui.
	writeTestFile(t, dir, "gui/design/tokens.go", `package design
type TypographyTokens struct{ Sans string }
var DefaultTypography = TypographyTokens{
	Sans: "system-ui, PingFang SC, sans-serif",
}
`)
	// Bad view triggering all 4 rules, plus clean event-handler & Host.Update usages that must NOT trigger.
	writeTestFile(t, dir, "gui/desktop/bad_view.go", `package desktop
import (
	"context"
	"os"
	"example.com/uitest/gui/shell/desktop"
	"example.com/uitest/pkg/core"
	"example.com/uitest/pkg/style"
	"example.com/uitest/fake/ui"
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
	report, err := RunGuard(dir, []string{"./gui/design", "./gui/desktop"}, cfg)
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
		if v.File == "gui/desktop/bad_view.go" && (v.Line >= 21 && v.Line <= 25 || v.Line >= 30 && v.Line <= 33) {
			t.Errorf("unexpected false positive on clean callback line: %s", v.String())
		}
	}
}

func TestWardDocsCleanFixture(t *testing.T) {
	dir := t.TempDir()

	// Create real directories listed in AGENTS.md.
	for _, d := range []string{
		"kit/agent",
		"kit/core",
		"internal/server",
		"cmd/ward",
		"apps/island",
		"docs",
		".agents/skills/demo",
	} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	writeTestFile(t, dir, "AGENTS.md", "# AGENTS.md\n\n"+
		"See [Guide](docs/guide.md#用语--示例), [Dup](docs/guide.md#section-1), [Same](#目录).\n\n"+
		"External links: [web](https://example.com/404), [http](http://example.com), [mail](mailto:a@b.com), [file](file:///tmp/x), [conv](conversation://123).\n\n"+
		"Inline code ignored: `[broken](nope.md)` and ``[also-broken](missing.md)``.\n\n"+
		"## 目录\n\n"+
		"```\n"+
		"kit/agent/ · core/\n"+
		"internal/server/\n"+
		"cmd/ward/\n"+
		"apps/island/\n"+
		"docs/ · .agents/skills/\n"+
		"```\n\n"+
		"```markdown\n"+
		"[fenced-backtick](does-not-exist.md)\n"+
		"```\n\n"+
		"~~~markdown\n"+
		"[fenced-tilde](also-missing.md)\n"+
		"~~~\n")

	writeTestFile(t, dir, "docs/guide.md", "# Guide\n\n"+
		"## 用语 & 示例!\n\n"+
		"## Section\n\n"+
		"## Section\n\n"+
		"Back to [AGENTS](../AGENTS.md#目录).\n")

	// Legacy tokens and broken links inside docs/reports/ must be skipped.
	writeTestFile(t, dir, "docs/reports/audit.md", "# Audit Report\n\n"+
		"Historical mention of crates/ and cargo run and [old](nonexistent.md).\n")

	// Valid skill within budget, plus a large .DS_Store that must be ignored.
	writeTestFile(t, dir, ".agents/skills/demo/SKILL.md", "# Demo Skill\n\nSee [Guide](../../../docs/guide.md#section).\n")
	writeTestFile(t, dir, ".agents/skills/.DS_Store", strings.Repeat("x", 30*1024))

	report, err := RunDocs(dir)
	if err != nil {
		t.Fatalf("RunDocs failed: %v", err)
	}
	if len(report.Findings) != 0 {
		t.Fatalf("expected 0 findings on clean fixture, got: %+v", report.Findings)
	}
	if report.DirsChecked != 7 {
		t.Errorf("expected 7 dirs checked, got %d", report.DirsChecked)
	}
	if report.LinksChecked < 4 {
		t.Errorf("expected at least 4 local links checked, got %d", report.LinksChecked)
	}
	if code := runCLI([]string{"docs", "-root", dir}); code != 0 {
		t.Errorf("expected exit code 0 on clean fixture, got %d", code)
	}
}

func TestWardDocsDetectsBrokenLinksAnchorsGhostDirsBudgetsAndLegacyTokens(t *testing.T) {
	dir := t.TempDir()

	// Create only kit/agent (leaving kit/pty, kit/term, kit/termvt as ghost dirs).
	if err := os.MkdirAll(filepath.Join(dir, "kit/agent"), 0o755); err != nil {
		t.Fatal(err)
	}

	writeTestFile(t, dir, "AGENTS.md", "# AGENTS.md\n\n"+
		"Broken file: [missing](docs/missing.md)\n"+
		"Broken cross-file anchor: [bad-anchor](docs/guide.md#no-such-heading)\n"+
		"Broken same-file anchor: [self-bad](#missing-self)\n\n"+
		"## 目录\n\n"+
		"```\n"+
		"kit/agent/ · pty/ · term/ · termvt/\n"+
		"```\n")

	writeTestFile(t, dir, "docs/guide.md", "# Guide\n\n"+
		"## Real Heading\n\n"+
		"Legacy mentions:\n"+
		"- crates/server\n"+
		"- v-ward\n"+
		"- vp install\n"+
		"- cargo run\n"+
		"- router.rs\n"+
		"- Cargo.toml\n"+
		"- packages/protocol\n"+
		"- apps/mac\n"+
		"- apps/mobile\n")

	// Must be skipped even though it contains legacy tokens and broken links.
	writeTestFile(t, dir, "docs/reports/legacy.md", "# Legacy Report\n\n"+
		"crates/ v-ward cargo run [dead](dead.md)\n")

	// Single SKILL.md > 5 KiB (5120 bytes).
	writeTestFile(t, dir, ".agents/skills/oversized/SKILL.md", strings.Repeat("a", 5200))
	// Additional skill files pushing total > 25 KiB (25600 bytes).
	for _, name := range []string{"s1", "s2", "s3", "s4", "s5"} {
		writeTestFile(t, dir, ".agents/skills/"+name+"/SKILL.md", strings.Repeat("b", 4500))
	}

	report, err := RunDocs(dir)
	if err != nil {
		t.Fatalf("RunDocs failed: %v", err)
	}

	expectedRules := []string{
		"docs-broken-link",
		"docs-broken-anchor",
		"docs-agents-ghost-dir",
		"docs-skill-budget",
		"docs-skills-total-budget",
		"docs-legacy-token",
	}
	for _, rule := range expectedRules {
		if !hasRule(report.Findings, rule) {
			t.Errorf("expected finding for rule %q; got: %+v", rule, report.Findings)
		}
	}

	// Count ghost dirs (pty, term, termvt = 3), broken anchors (cross-file + same-file = 2), legacy tokens (9).
	counts := make(map[string]int)
	for _, f := range report.Findings {
		counts[f.Rule]++
		if strings.HasPrefix(f.File, "docs/reports/") {
			t.Errorf("docs/reports/ should be skipped, but got finding: %s", f.String())
		}
	}
	if counts["docs-agents-ghost-dir"] != 3 {
		t.Errorf("expected 3 ghost dir findings, got %d (%+v)", counts["docs-agents-ghost-dir"], report.Findings)
	}
	if counts["docs-broken-anchor"] != 2 {
		t.Errorf("expected 2 broken anchor findings, got %d (%+v)", counts["docs-broken-anchor"], report.Findings)
	}
	if counts["docs-legacy-token"] != 9 {
		t.Errorf("expected 9 legacy token findings, got %d (%+v)", counts["docs-legacy-token"], report.Findings)
	}
	if counts["docs-skill-budget"] != 1 {
		t.Errorf("expected 1 single-skill budget finding, got %d", counts["docs-skill-budget"])
	}
	if counts["docs-skills-total-budget"] != 1 {
		t.Errorf("expected 1 total-skills budget finding, got %d", counts["docs-skills-total-budget"])
	}

	if code := runCLI([]string{"docs", "-root", dir, "-json"}); code != 1 {
		t.Errorf("expected exit code 1 when findings exist, got %d", code)
	}
}

func TestWardDetectsUIGlyphCharsInGoAndLocales(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/glyphtest\n\ngo 1.25\n")
	writeTestFile(t, dir, "gui/desktop/views/bad_glyph.go", `package views

func ActionButton(_ string) {}
func Text(_ string) {}

func renderBadGlyphs() {
	_ = "✓"
	ActionButton("+")
	Text("[x]")
	_ = []string{"✅"} //ward:allow ui-glyph emoji reaction picker
	_ = "1920×1080 · clean"
}
`)
	writeTestFile(t, dir, "locales/en.json", `{
  "badArrow": "All ▾",
  "badPlus": "+ New",
  "clean": "Save"
}
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/glyphtest"
	report, err := RunGuard(dir, []string{"./gui/..."}, cfg)
	if err != nil {
		t.Fatalf("RunGuard failed: %v", err)
	}

	var glyphViolations []Violation
	for _, v := range report.Violations {
		if v.Rule == "no-ui-glyph-chars" {
			glyphViolations = append(glyphViolations, v)
		}
	}
	if len(glyphViolations) != 5 {
		t.Fatalf("expected 5 no-ui-glyph-chars violations (✓, +, [x], All ▾, + New), got %d: %+v", len(glyphViolations), glyphViolations)
	}
}

func TestWardMobileClientAndHostIsolation(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/mobtest\n\ngo 1.25\n")
	writeTestFile(t, dir, "internal/protocol/host/host.go", "package host\ntype Op struct{}\n")
	writeTestFile(t, dir, "gui/shell/desktop/shell.go", "package shell\ntype Desktop struct{}\n")
	writeTestFile(t, dir, "gui/desktop/desktop.go", "package desktop\ntype App struct{}\n")
	writeTestFile(t, dir, "gui/host/platform/host.go", "package platform\ntype Host struct{}\n")
	writeTestFile(t, dir, "internal/server/app.go", "package server\ntype App struct{}\n")
	writeTestFile(t, dir, "internal/store/store.go", "package store\ntype DB struct{}\n")
	writeTestFile(t, dir, "pkg/oar/oar.go", "package oar\ntype Runner struct{}\n")
	writeTestFile(t, dir, "internal/core/core.go", "package core\ntype State struct{}\n")

	// 1. internal/game importing internal/core -> forbidden
	writeTestFile(t, dir, "internal/game/bad_game.go", `package game
import "example.com/mobtest/internal/core"
var _ core.State
`)
	// 2. gui/mobile importing desktop/server/store/oar/host -> forbidden
	writeTestFile(t, dir, "gui/mobile/bad_mobile.go", `package mobile
import (
	"example.com/mobtest/gui/desktop"
	"example.com/mobtest/gui/host/platform"
	"example.com/mobtest/gui/shell/desktop"
	"example.com/mobtest/internal/protocol/host"
	"example.com/mobtest/internal/server"
	"example.com/mobtest/internal/store"
	"example.com/mobtest/pkg/oar"
)
var (
	_ desktop.App
	_ platform.Host
	_ shell.Desktop
	_ host.Op
	_ server.App
	_ store.DB
	_ oar.Runner
)
`)
	// 3. internal/client importing gui/shell/desktop -> forbidden (headless internal/* invariant)
	writeTestFile(t, dir, "internal/client/bad_gui_leak.go", `package client
import "example.com/mobtest/gui/shell/desktop"
var _ shell.Desktop
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/mobtest"
	report, err := RunGuard(dir, []string{"./internal/...", "./gui/..."}, cfg)
	if err != nil {
		t.Fatalf("RunGuard failed: %v", err)
	}
	if len(report.Violations) < 9 {
		t.Fatalf("expected >=9 layer-dag violations for game->core, mobile->desktop/host/server/store/oar, and internal->gui, got %d: %+v",
			len(report.Violations), report.Violations)
	}
}

func TestGuardGUILayerDAGAndNoSwallowedTypingShortcut(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/guitest\n\ngo 1.25\n")
	writeTestFile(t, dir, "fake/ui/ui.go", `package ui
type Modifiers int
type Key int
const (
	Shift Modifiers = 1
	KeySlash Key = 47
)
type Element struct{}
func (e Element) OnShortcut(mods Modifiers, key Key, fn func()) Element { return e }
`)
	writeTestFile(t, dir, "gui/shell/desktop/shell.go", "package shell\ntype Shell struct{}\n")
	writeTestFile(t, dir, "internal/protocol/p.go", "package protocol\ntype ID string\n")
	// 0. gui/design importing gui/components/chat and internal/protocol -> both forbidden
	writeTestFile(t, dir, "gui/design/bad_design.go", `package design
import "example.com/guitest/gui/components/chat"
var _ = chat.Bad
`)
	writeTestFile(t, dir, "gui/design/bad_proto.go", `package design
import "example.com/guitest/internal/protocol"
var _ protocol.ID
`)
	// 1. pure component gui/components/ide importing internal/protocol -> forbidden (gui-components-zero-wire)
	writeTestFile(t, dir, "gui/components/ide/bad_ide.go", `package ide
import "example.com/guitest/internal/protocol"
var _ protocol.ID
`)
	// 2. gui/components/chat importing gui/shell/desktop + OnShortcut(0, KeySlash) -> both forbidden
	writeTestFile(t, dir, "gui/components/chat/bad_biz.go", `package chat
import (
	myui "example.com/guitest/fake/ui"
	"example.com/guitest/gui/shell/desktop"
)
var _ shell.Shell
func Bad() {
	var el myui.Element
	el.OnShortcut(0, myui.KeySlash, func() {})
}
`)
	// 3. gui/pages/projects importing sibling gui/pages/board -> forbidden
	writeTestFile(t, dir, "gui/pages/board/board.go", "package board\ntype Board struct{}\n")
	writeTestFile(t, dir, "gui/pages/projects/bad_page.go", `package projects
import "example.com/guitest/gui/pages/board"
var _ board.Board
`)
	// 4. gui/engine importing internal/protocol -> forbidden
	writeTestFile(t, dir, "gui/engine/bad_engine.go", `package engine
import "example.com/guitest/internal/protocol"
var _ protocol.ID
`)
	// 5. retired kit/ui import -> forbidden
	writeTestFile(t, dir, "kit/ui/retired.go", "package ui\nvar X = 1\n")
	writeTestFile(t, dir, "gui/design/bad_kitui.go", `package design
import "example.com/guitest/kit/ui"
var _ = ui.X
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/guitest"
	report, err := RunGuard(dir, []string{"./gui/..."}, cfg)
	if err != nil {
		t.Fatalf("RunGuard failed: %v", err)
	}
	var dagHits, shortcutHits, zeroWireHits int
	for _, v := range report.Violations {
		switch v.Rule {
		case "layer-dag":
			dagHits++
		case "no-swallowed-typing-shortcut":
			shortcutHits++
		case "gui-components-zero-wire":
			zeroWireHits++
		}
	}
	if dagHits < 6 {
		t.Fatalf("expected >=6 gui layer-dag violations, got %d: %+v", dagHits, report.Violations)
	}
	if shortcutHits != 1 {
		t.Fatalf("expected 1 no-swallowed-typing-shortcut violation, got %d: %+v", shortcutHits, report.Violations)
	}
	if zeroWireHits != 1 {
		t.Fatalf("expected 1 gui-components-zero-wire violation, got %d: %+v", zeroWireHits, report.Violations)
	}
}
