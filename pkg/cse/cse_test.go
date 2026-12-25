package cse_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/pkg/cse"
)

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func hasFinding(fs []cse.Finding, rule string) bool {
	return slices.ContainsFunc(fs, func(f cse.Finding) bool { return f.Rule == rule })
}

func TestTopologyCyclesBlastRadiusDeadPackageAndSeams(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "go.mod", "module example.com/csetest\n\ngo 1.27\n")

	// Core leaf imported by alpha, beta, and cmd/app -> high blast radius (3/4 = 75%).
	writeFile(t, dir, "pkg/base/base.go", "package base\ntype ID string\nfunc Helper() {}\n")

	// Bidirectional subsystem cycle between subA (internal/alpha) and subB (internal/beta/leaf <- internal/alpha, internal/beta -> internal/alpha/types).
	writeFile(t, dir, "internal/alpha/types/types.go", "package types\nimport \"example.com/csetest/pkg/base\"\ntype Alpha struct{ ID base.ID }\n")
	writeFile(t, dir, "internal/beta/leaf/leaf.go", "package leaf\ntype BetaLeaf struct{}\n")
	writeFile(t, dir, "internal/alpha/alpha.go", `package alpha
import (
	"example.com/csetest/internal/beta/leaf"
	"example.com/csetest/pkg/base"
)
// FakePort is a 1-implementation fake interface inside internal/.
type FakePort interface { Run() error }
type realPort struct{ _ leaf.BetaLeaf; _ base.ID }
func (realPort) Run() error { return nil }
func New() FakePort { return realPort{} }
`)
	writeFile(t, dir, "internal/beta/beta.go", `package beta
import "example.com/csetest/internal/alpha/types"
func Use(a types.Alpha) string { return string(a.ID) }
`)
	// Unreachable dead package (never imported by cmd/app).
	writeFile(t, dir, "internal/orphan/dead.go", "package orphan\nfunc Unused() int { return 42 }\n")

	// Entrypoint importing alpha and beta, leaving internal/orphan unreachable.
	writeFile(t, dir, "cmd/app/main.go", `package main
import (
	"example.com/csetest/internal/alpha"
	"example.com/csetest/internal/alpha/types"
	"example.com/csetest/internal/beta"
)
func main() {
	_ = alpha.New()
	_ = beta.Use(types.Alpha{})
}
`)

	cfg := cse.DefaultConfig()
	cfg.ModulePrefix = "example.com/csetest"
	cfg.Thresholds.MaxPkgFanOut = 2
	cfg.Thresholds.HighBlastRatio = 0.30
	cfg.Topology.EntrypointPrefixes = []string{"cmd"}
	cfg.Topology.CompositionRoots = []string{"cmd"}
	cfg.Topology.AllowedSeamPrefixes = []string{"pkg"}
	cfg.PackageDocs = map[string]string{
		"pkg/base":        "docs/subsystems/foundation.md",
		"internal/alpha":  "docs/subsystems/alpha.md",
		"internal/beta":   "docs/subsystems/beta.md",
		"internal/orphan": "docs/subsystems/alpha.md",
		"cmd/app":         "docs/subsystems/app.md",
	}

	snap, err := cse.LoadSnapshot(dir, cse.DefaultPatterns, cfg, cse.LoadOptions{
		NeedPackages: true,
		NeedDiskGo:   true,
	})
	if err != nil {
		t.Fatalf("LoadSnapshot: %v", err)
	}
	graph := cse.BuildDepGraphFromPackages(snap, cfg)

	// 1. Subsystem cycle alpha <-> beta detected by Tarjan SCC.
	if len(graph.SubsystemCycles) != 1 || graph.SubsystemCycles[0].Key != "alpha<->beta" {
		t.Fatalf("expected subsystem cycle alpha<->beta, got %+v", graph.SubsystemCycles)
	}

	// 2. Dead package internal/orphan flagged by CheckTopology.
	topoFindings := cse.CheckTopology(snap, graph, cfg)
	if !hasFinding(topoFindings, "dead-package") {
		t.Fatalf("expected dead-package finding for internal/orphan, got %+v", topoFindings)
	}

	// 3. Blast radius and single-impl fake interface detected by AnalyzeSeams.
	comp := cse.AnalyzeComplexity(snap, cfg)
	seams := cse.AnalyzeSeams(snap, graph, comp, cfg)
	if len(seams.SingleImplIfaces) != 1 || seams.SingleImplIfaces[0].Name != "FakePort" {
		t.Fatalf("expected 1 single-impl fake interface FakePort, got %+v", seams.SingleImplIfaces)
	}
	if len(seams.HighBlast) == 0 || seams.HighBlast[0].Package != "pkg/base" {
		t.Fatalf("expected pkg/base as top high-blast package, got %+v", seams.HighBlast)
	}
}

func TestComplexityAndMultiDimensionalRatchet(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "go.mod", "module example.com/comp\n\ngo 1.27\n")
	writeFile(t, dir, "pkg/heavy/heavy.go", `package heavy

import "sort"

func Pyramid(xs []int, a, b, c bool) int {
	sort.Slice(xs, func(i, j int) bool { return xs[i] < xs[j] })
	if a {
		for _, x := range xs {
			if b {
				switch {
				case x > 10 && c:
					if x > 20 || !c {
						return x
					}
				}
			}
		}
	}
	return 0
}
`)

	cfg := cse.DefaultConfig()
	cfg.ModulePrefix = "example.com/comp"
	cfg.Thresholds.MaxFuncCC = 3
	cfg.Thresholds.MaxFuncNesting = 3

	snap, err := cse.LoadSnapshot(dir, []string{"./pkg/..."}, cfg, cse.LoadOptions{
		NeedPackages: true,
		NeedDiskGo:   true,
	})
	if err != nil {
		t.Fatalf("LoadSnapshot: %v", err)
	}
	graph := cse.BuildDepGraphFromPackages(snap, cfg)
	comp := cse.AnalyzeComplexity(snap, cfg)
	seams := cse.AnalyzeSeams(snap, graph, comp, cfg)
	mod, err := cse.RunModernize(snap)
	if err != nil {
		t.Fatalf("RunModernize: %v", err)
	}

	if len(comp.ComplexFuncs) != 1 || comp.ComplexFuncs[0].Cyclomatic <= 3 {
		t.Fatalf("expected Pyramid to exceed CC=3, got %+v", comp.ComplexFuncs)
	}
	if len(comp.DeepFuncs) != 1 || comp.DeepFuncs[0].MaxNesting < 5 {
		t.Fatalf("expected Pyramid to exceed nesting=3, got %+v", comp.DeepFuncs)
	}
	if mod.LegacySortSlice["pkg/heavy"] != 1 {
		t.Fatalf("expected 1 legacy sort.Slice in pkg/heavy, got %+v", mod.LegacySortSlice)
	}

	// Empty lock -> strict ratchet catches func-cc, func-nesting, and legacy-sort-slice.
	metrics := cse.BuildMetricsReport(cfg, graph, comp, seams, cse.DeepModuleSummary{}, cse.UberNamingSummary{}, mod, cse.DocsReport{})
	violations := cse.CheckRatchet(cfg, &metrics, cse.LockFile{})
	for _, want := range []string{"ratchet/func-cc", "ratchet/func-nesting", "ratchet/legacy-sort-slice"} {
		if !hasFinding(violations, want) {
			t.Errorf("expected ratchet violation %q, got %+v", want, violations)
		}
	}

	// Writing lock grandfathers existing debt at exact high-water mark (0 violations).
	lock := cse.BuildLockFromMetrics(cfg, metrics)
	if err := cse.WriteLock(dir, lock); err != nil {
		t.Fatalf("WriteLock: %v", err)
	}
	loaded, err := cse.LoadLock(dir)
	if err != nil {
		t.Fatalf("LoadLock: %v", err)
	}
	if vs := cse.CheckRatchet(cfg, &metrics, loaded); len(vs) != 0 {
		t.Fatalf("expected 0 violations against saved lock, got %+v", vs)
	}
}

func TestLexiconGlossaryAndSkinFence(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "go.mod", "module example.com/lex\n\ngo 1.27\n")
	writeFile(t, dir, "internal/game/farm.go", `package game
type SeedBag struct{}
const Label = "种子袋"
`)
	writeFile(t, dir, "internal/core/leak.go", `package core
type SeedBagLeak struct{}
const BadMsg = "正在除草"
`)
	writeFile(t, dir, "locales/zh-Hans.json", `{
  "mediaTitle": "素材库",
  "channelDry": "任务缺肥",
  "farmDry": "地块缺肥"
}
`)

	cfg := cse.DefaultConfig()
	cfg.ModulePrefix = "example.com/lex"
	cfg.Lexicon.ForbiddenLocaleZH = []string{"素材库"}
	cfg.Lexicon.SkinFences = []cse.SkinFenceRule{{
		Name:              "farm",
		AllowedPrefixes:   []string{"internal/game"},
		AllowedLocaleKeys: []string{"farm"},
		GoTokens:          []string{"SeedBag"},
		ZHTokens:          []string{"缺肥", "除草", "种子袋"},
		Fix:               "Keep farm metaphors inside internal/game.",
	}}

	snap, err := cse.LoadSnapshot(dir, []string{"./internal/..."}, cfg, cse.LoadOptions{NeedPackages: true})
	if err != nil {
		t.Fatalf("LoadSnapshot: %v", err)
	}
	findings := cse.CheckLexicon(snap, cfg)

	counts := make(map[string]int)
	for _, f := range findings {
		counts[f.Rule]++
		if strings.HasPrefix(f.File, "internal/game/") {
			t.Errorf("allowed skin package internal/game must not trigger lexicon-skin-leak: %s", f.String())
		}
	}
	if counts["lexicon-forbidden-term"] != 1 {
		t.Errorf("expected 1 lexicon-forbidden-term finding, got %d: %+v", counts["lexicon-forbidden-term"], findings)
	}
	// internal/core/leak.go: SeedBagLeak + "正在除草" (2), locales: channelDry "任务缺肥" (1) -> 3 total; farmDry allowed.
	if counts["lexicon-skin-leak"] != 3 {
		t.Errorf("expected 3 lexicon-skin-leak findings, got %d: %+v", counts["lexicon-skin-leak"], findings)
	}
}

func TestDocsOrphanBudgetsAndPackageOwnership(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "AGENTS.md", "# Root\n\n"+strings.Repeat("a", 80))
	writeFile(t, dir, "docs/AGENTS.md", "# Docs\n\n"+strings.Repeat("b", 60))
	writeFile(t, dir, "docs/README.md", "# Docs\n\n- [Indexed](subsystems/core.md)\n")
	writeFile(t, dir, "docs/subsystems/core.md", "# Core\n\n"+strings.Repeat("c", 90))
	writeFile(t, dir, "docs/orphan.md", "# Orphan Doc\n")
	writeFile(t, dir, "pkg/mapped/m.go", "package mapped\n")
	writeFile(t, dir, "pkg/unmapped/u.go", "package unmapped\n")

	cfg := cse.DefaultConfig()
	cfg.Budgets.AgentsMDMaxBytes = 50
	cfg.Budgets.DocsAgentsMDMaxBytes = 40
	cfg.Budgets.SubsystemDocMaxBytes = 60
	cfg.Docs.CheckOrphans = true
	cfg.Docs.CheckPackageMapping = true
	cfg.PackageDocs = map[string]string{
		"pkg/mapped": "docs/subsystems/core.md",
	}

	rep, err := cse.RunDocs(dir, cfg)
	if err != nil {
		t.Fatalf("RunDocs: %v", err)
	}
	for _, want := range []string{"docs-agents-budget", "docs-orphan-file", "docs-package-map"} {
		if !hasFinding(rep.Findings, want) {
			t.Errorf("expected finding %q, got %+v", want, rep.Findings)
		}
	}
	if rep.OversizedDocs["docs/subsystems/core.md"] == 0 {
		t.Errorf("expected docs/subsystems/core.md in OversizedDocs ratchet map, got %+v", rep.OversizedDocs)
	}
}

func TestShardFilenamesReceiverScatterMutableGlobalsAndPkgXExemption(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "go.mod", "module example.com/shards\n\ngo 1.27\n")

	// Pure global utility under pkg/x/date imported everywhere -> exempt from HighBlast.
	writeFile(t, dir, "pkg/x/date/date.go", "package date\nfunc Format(ms int64) string { return \"\" }\n")
	// Non-pkg/x shared package imported everywhere -> tracked in HighBlast.
	writeFile(t, dir, "pkg/core/core.go", `package core
import "sync"
var globalMu sync.Mutex
var registry = make(map[string]string)
func Touch() { globalMu.Lock(); _ = registry["k"]; globalMu.Unlock() }
`)

	// Package with forbidden shard filenames, legitimate numeric/allowlisted filenames, and scattered receiver methods.
	writeFile(t, dir, "gui/page/page.go", "package page\nimport (\n\t\"example.com/shards/pkg/core\"\n\t\"example.com/shards/pkg/x/date\"\n)\ntype Page struct{}\nfunc (p *Page) A() string { core.Touch(); return date.Format(1) }\n")
	writeFile(t, dir, "gui/page/page2.go", "package page\nfunc (p *Page) B() {}\n")
	writeFile(t, dir, "gui/page/actions_extra.go", "package page\nfunc (p *Page) C() {}\n")
	writeFile(t, dir, "gui/page/helpers.go", "package page\nfunc noop() {}\n")
	writeFile(t, dir, "gui/page/ux_polish.go", "package page\nfunc polish() {}\n")
	writeFile(t, dir, "gui/page/s07_agentic.go", "package page\nfunc story7() {}\n")
	writeFile(t, dir, "gui/page/diag_c4.go", "package page\nfunc c4() {}\n")
	writeFile(t, dir, "gui/mesh/helper.go", "package mesh\nimport (\n\t\"example.com/shards/pkg/core\"\n\t\"example.com/shards/pkg/x/date\"\n)\nfunc HelperMesh() string { core.Touch(); return date.Format(2) }\n")
	writeFile(t, dir, "cmd/app/main.go", "package main\nimport (\n\t\"example.com/shards/gui/mesh\"\n\t\"example.com/shards/gui/page\"\n)\nfunc main() { var p page.Page; _ = p.A(); _ = mesh.HelperMesh() }\n")

	cfg := cse.DefaultConfig()
	cfg.ModulePrefix = "example.com/shards"
	cfg.Thresholds.MaxPkgFiles = 4
	cfg.Thresholds.MaxReceiverFiles = 2
	cfg.Thresholds.HighBlastRatio = 0.30
	cfg.Topology.GlobalUtilityPrefixes = []string{"pkg/x"}
	cfg.Lexicon.AllowedShardFilenames = []string{"gui/mesh/helper.go"}

	snap, err := cse.LoadSnapshot(dir, cse.DefaultPatterns, cfg, cse.LoadOptions{
		NeedPackages: true,
		NeedDiskGo:   true,
	})
	if err != nil {
		t.Fatalf("LoadSnapshot: %v", err)
	}

	// 1. no-shard-filename flags page2.go, actions_extra.go, helpers.go, ux_polish.go; allows s07_agentic.go, diag_c4.go, gui/mesh/helper.go.
	lexFindings := cse.CheckLexicon(snap, cfg)
	var flaggedFiles []string
	for _, f := range lexFindings {
		if f.Rule == "no-shard-filename" {
			flaggedFiles = append(flaggedFiles, f.File)
		}
	}
	slices.Sort(flaggedFiles)
	wantFlagged := []string{
		"gui/page/actions_extra.go",
		"gui/page/helpers.go",
		"gui/page/page2.go",
		"gui/page/ux_polish.go",
	}
	if !slices.Equal(flaggedFiles, wantFlagged) {
		t.Fatalf("no-shard-filename mismatch:\n got: %v\nwant: %v", flaggedFiles, wantFlagged)
	}

	// 2. AnalyzeComplexity tracks pkg-files (>4), receiver-scatter (gui/page.Page across 3 files > 2), and mutable-globals (2 in pkg/core).
	graph := cse.BuildDepGraphFromPackages(snap, cfg)
	comp := cse.AnalyzeComplexity(snap, cfg)
	if len(comp.OversizedPkgFiles) != 1 || comp.OversizedPkgFiles[0].Package != "gui/page" || comp.OversizedPkgFiles[0].Files != 7 {
		t.Fatalf("expected gui/page OversizedPkgFiles=7, got %+v", comp.OversizedPkgFiles)
	}
	if len(comp.ScatteredReceivers) != 1 || comp.ScatteredReceivers[0].Key != "gui/page.Page" || comp.ScatteredReceivers[0].Files != 3 {
		t.Fatalf("expected gui/page.Page scattered across 3 files, got %+v", comp.ScatteredReceivers)
	}
	if comp.MutableGlobals["pkg/core"] != 2 {
		t.Fatalf("expected 2 mutable globals in pkg/core, got %+v", comp.MutableGlobals)
	}

	// 3. GlobalUtilityPrefixes exempts pkg/x/date from HighBlast and HighFanOut coupling counts while retaining pkg/core.
	cfg.Topology.CompositionRoots = []string{"cmd/app"}
	cfg.Thresholds.MaxPkgFanOut = 1
	seams := cse.AnalyzeSeams(snap, graph, comp, cfg)
	for _, hb := range seams.HighBlast {
		if hb.Package == "pkg/x/date" {
			t.Fatalf("pkg/x/date must be exempt from HighBlast via GlobalUtilityPrefixes: %+v", seams.HighBlast)
		}
	}
	if !slices.ContainsFunc(seams.HighBlast, func(m cse.PackageSeamMetric) bool { return m.Package == "pkg/core" }) {
		t.Fatalf("expected non-pkg/x pkg/core in HighBlast, got %+v", seams.HighBlast)
	}
	if len(seams.HighFanOut) != 0 {
		t.Fatalf("pkg/x/date must not count toward HighFanOut coupling alarm, got %+v", seams.HighFanOut)
	}

	// 4. Ratchet catches pkg-files, receiver-scatter, mutable-globals, and high-blast-exports against an empty lock.
	metrics := cse.BuildMetricsReport(cfg, graph, comp, seams, cse.DeepModuleSummary{}, cse.UberNamingSummary{}, &cse.ModernizeReport{}, cse.DocsReport{})
	violations := cse.CheckRatchet(cfg, &metrics, cse.LockFile{})
	for _, want := range []string{
		"ratchet/pkg-files",
		"ratchet/receiver-scatter",
		"ratchet/mutable-globals",
		"ratchet/high-blast-exports",
	} {
		if !hasFinding(violations, want) {
			t.Errorf("expected ratchet violation %q, got %+v", want, violations)
		}
	}
}

func TestDeepModuleCustomsAntiPenetrationAndUberNaming(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "go.mod", "module example.com/deep\n\ngo 1.27\n")

	// Encapsulated low-level dependency.
	writeFile(t, dir, "pkg/rawdb/rawdb.go", "package rawdb\ntype Tx struct{}\n")

	// Impure doc.go with code declaration.
	writeFile(t, dir, "pkg/baddoc/doc.go", "package baddoc\ntype Leaked struct{}\n")

	// Strict deep module with internal subpackage, leaked non-api export, opaque handle breach,
	// encapsulated signature leak, and Uber naming violations in api.go.
	writeFile(t, dir, "pkg/engine/doc.go", "// Package engine owns core scheduling.\npackage engine\n")
	writeFile(t, dir, "pkg/engine/secret/secret.go", "package secret\nfunc Internal() {}\n")
	writeFile(t, dir, "pkg/engine/api.go", `package engine
import (
	"errors"
	"sync"
	"example.com/deep/pkg/rawdb"
)
var NotFound = errors.New("missing")
type EngineConfig struct{}
type BadApiManager struct{}
type ServiceImpl struct{}
type IRunner interface { Run() }
type Handle struct {
	mu sync.Mutex
	State map[string]int
}
func (h *Handle) GetCount() int { return len(h.State) }
func Open(tx *rawdb.Tx) *Handle { return &Handle{} }
`)
	writeFile(t, dir, "pkg/engine/impl.go", "package engine\nfunc LeakedOutsideAPI() {}\n")

	// External caller penetrating pkg/engine/secret.
	writeFile(t, dir, "cmd/app/main.go", `package main
import (
	"example.com/deep/pkg/engine"
	"example.com/deep/pkg/engine/secret"
)
func main() {
	_ = engine.Open(nil)
	secret.Internal()
}
`)

	cfg := cse.DefaultConfig()
	cfg.ModulePrefix = "example.com/deep"
	cfg.DeepModules = []cse.DeepModuleSpec{{
		Path:         "pkg/engine",
		StrictFacade: true,
		Encapsulates: []string{"pkg/rawdb"},
	}}

	snap, err := cse.LoadSnapshot(dir, cse.DefaultPatterns, cfg, cse.LoadOptions{
		NeedPackages: true,
		NeedDiskGo:   true,
	})
	if err != nil {
		t.Fatalf("LoadSnapshot: %v", err)
	}
	graph := cse.BuildDepGraphFromPackages(snap, cfg)

	deepFindings, _ := cse.CheckDeepModules(snap, graph, cfg)
	for _, want := range []string{
		"doc-go-purity",
		"deep-subpackage-penetration",
		"deep-facade-strict",
		"deep-opaque-handle",
		"deep-signature-leak",
	} {
		if !hasFinding(deepFindings, want) {
			t.Errorf("expected deep-module finding %q, got %+v", want, deepFindings)
		}
	}

	namingFindings, _ := cse.CheckUberNaming(snap, cfg)
	// Expect at least: *Impl, IRunner, EngineConfig stutter, BadApiManager (Manager + Api), NotFound error var, GetCount getter.
	if len(namingFindings) < 6 {
		t.Fatalf("expected >=6 uber-naming findings, got %d: %+v", len(namingFindings), namingFindings)
	}
	for _, f := range namingFindings {
		if f.Rule != "uber-naming" {
			t.Errorf("unexpected rule %q in naming findings", f.Rule)
		}
	}
}
