package cse

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// BuildMetricsReport assembles the unified 7-dimension metrics report.
func buildMetricsReportCore(
	cfg Config,
	graph DepGraph,
	comp ComplexitySummary,
	seams SeamSummary,
	deep DeepModuleSummary,
	naming UberNamingSummary,
	mod *ModernizeReport,
	docs DocsReport,
) MetricsReport {
	var sortByPkg map[string]int
	sortTotal := 0
	if mod != nil && len(mod.LegacySortSlice) > 0 {
		sortByPkg = mod.LegacySortSlice
		for _, n := range sortByPkg {
			sortTotal += n
		}
	}
	mutTotal := 0
	for _, n := range comp.MutableGlobals {
		mutTotal += n
	}
	namingTotal := 0
	for _, n := range naming.TotalByPkg {
		namingTotal += n
	}
	return MetricsReport{
		TotalPackages:      len(graph.Nodes),
		TotalFiles:         comp.TotalFiles,
		TotalLines:         comp.TotalLines,
		UIRawFontCalls:     comp.UIRawFontCalls,
		Thresholds:         cfg.Thresholds,
		SubsystemCycles:    graph.SubsystemCycles,
		OversizedFiles:     comp.OversizedFiles,
		OversizedPkgs:      comp.OversizedPkgs,
		OversizedPkgFiles:  comp.OversizedPkgFiles,
		ScatteredReceivers: comp.ScatteredReceivers,
		MutableGlobalCount: mutTotal,
		MutableGlobals:     comp.MutableGlobals,
		ComplexFuncs:       comp.ComplexFuncs,
		DeepFuncs:          comp.DeepFuncs,
		HighFanOut:         seams.HighFanOut,
		HighBlast:          seams.HighBlast,
		AdvocatedHighFanIn: seams.AdvocatedHighFanIn,
		DeepModules:        deep,
		UberNamingCount:    namingTotal,
		UberNamingByPkg:    naming.TotalByPkg,
		SingleImplCount:    len(seams.SingleImplIfaces),
		SingleImpls:        seams.SingleImplIfaces,
		OversizedDocs:      docs.OversizedDocs,
		LegacySortCalls:    sortTotal,
		LegacySortByPkg:    sortByPkg,
	}
}

// BuildLockFromMetrics extracts current high-water marks from m into a deterministic LockFile.
func buildLockFromMetricsCore(cfg Config, m MetricsReport) LockFile {
	r := make(map[string]map[string]int)
	put := func(ns, key string, val int) {
		if val <= 0 {
			return
		}
		if r[ns] == nil {
			r[ns] = make(map[string]int)
		}
		r[ns][key] = val
	}

	for _, f := range m.OversizedFiles {
		put(RatchetFileLines, f.RelPath, f.Lines)
	}
	for _, p := range m.OversizedPkgs {
		put(RatchetPkgLines, p.Package, p.Lines)
	}
	for _, p := range m.OversizedPkgFiles {
		put(RatchetPkgFiles, p.Package, p.Files)
	}
	for _, r := range m.ScatteredReceivers {
		put(RatchetReceiverScatter, r.Key, r.Files)
	}
	for pkg, cnt := range m.MutableGlobals {
		put(RatchetMutableGlobals, pkg, cnt)
	}
	for _, fn := range m.ComplexFuncs {
		put(RatchetFuncCC, fn.Key, fn.Cyclomatic)
	}
	for _, fn := range m.DeepFuncs {
		put(RatchetFuncNesting, fn.Key, fn.MaxNesting)
	}
	for _, p := range m.HighFanOut {
		put(RatchetPkgFanOut, p.Package, p.FanOut)
	}
	for _, p := range m.HighBlast {
		put(RatchetBlastExports, p.Package, p.ExportedDecls)
	}
	for _, iface := range m.SingleImpls {
		if r[RatchetSingleImpl] == nil {
			r[RatchetSingleImpl] = make(map[string]int)
		}
		r[RatchetSingleImpl][iface.Package]++
	}
	for _, cyc := range m.SubsystemCycles {
		put(RatchetSubsysCycles, cyc.Key, cyc.EdgeCount)
	}
	for pkg, cnt := range m.DeepModules.NonFacadeExports {
		put(RatchetDeepNonFacade, pkg, cnt)
	}
	for pkg, cnt := range m.DeepModules.SignatureLeaks {
		put(RatchetDeepSigLeaks, pkg, cnt)
	}
	for pkg, cnt := range m.UberNamingByPkg {
		put(RatchetUberNaming, pkg, cnt)
	}
	for doc, size := range m.OversizedDocs {
		put(RatchetDocBytes, doc, size)
	}
	for pkg, cnt := range m.LegacySortByPkg {
		put(RatchetLegacySort, pkg, cnt)
	}
	if m.UIRawFontCalls > 0 {
		put(RatchetUIRawFont, "gui/pages+components", m.UIRawFontCalls)
	}

	return LockFile{
		Thresholds: cfg.Thresholds,
		Ratchets:   r,
	}
}

// LoadLock reads <root>/cse.lock.
func loadLockCore(root string) (LockFile, error) {
	path := filepath.Join(root, "cse.lock")
	raw, err := os.ReadFile(path)
	if err != nil {
		return LockFile{}, fmt.Errorf("read %s: %w", path, err)
	}
	var lock LockFile
	if err := json.Unmarshal(raw, &lock); err != nil {
		return LockFile{}, fmt.Errorf("parse %s: %w", path, err)
	}
	if lock.Ratchets == nil {
		lock.Ratchets = make(map[string]map[string]int)
	}
	return lock, nil
}

// WriteLock atomically writes lock to <root>/cse.lock.
func writeLockCore(root string, lock LockFile) error {
	data, err := json.MarshalIndent(lock, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dst := filepath.Join(root, "cse.lock")
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

type ratchetSpec struct {
	ns        string
	rule      string
	dim       Dimension
	threshold int
	unit      string
	fix       string
}

// CheckRatchet compares current metrics m against lock high-water marks across all 7 dimensions.
func checkRatchetCore(cfg Config, m *MetricsReport, lock LockFile) []Finding {
	current := BuildLockFromMetrics(cfg, *m)
	specs := []ratchetSpec{
		{RatchetFileLines, "ratchet/file-lines", DimComplexity, cfg.Thresholds.MaxFileLines, "lines", "Split distinct orthogonal responsibilities into sub-modules rather than growing past 1500 lines."},
		{RatchetPkgLines, "ratchet/pkg-lines", DimComplexity, cfg.Thresholds.MaxPkgLines, "lines", "Extract a cohesive child package with a narrow interface instead of piling code into one package."},
		{RatchetPkgFiles, "ratchet/pkg-files", DimComplexity, cfg.Thresholds.MaxPkgFiles, "files", "Extract a cohesive sub-package or merge micro-fragments instead of growing a 30+ file flat package drawer."},
		{RatchetReceiverScatter, "ratchet/receiver-scatter", DimComplexity, cfg.Thresholds.MaxReceiverFiles, "files", "Extract a self-contained child state struct or sub-component package instead of hanging more files onto one God struct."},
		{RatchetMutableGlobals, "ratchet/mutable-globals", DimRuntime, 0, "mutable globals", "Hold mutable state/locks on an explicit lifecycle struct (App/Service/Store) instead of package-level global vars."},
		{RatchetFuncCC, "ratchet/func-cc", DimComplexity, cfg.Thresholds.MaxFuncCC, "CC", "Decompose branching logic into focused table-driven or stage-specific helpers (CC <= max_func_cc)."},
		{RatchetFuncNesting, "ratchet/func-nesting", DimComplexity, cfg.Thresholds.MaxFuncNesting, "nesting", "Use early-return guard clauses or helper functions to flatten deep control-flow pyramids."},
		{RatchetPkgFanOut, "ratchet/pkg-fanout", DimSeams, cfg.Thresholds.MaxPkgFanOut, "imports", "Move cross-domain orchestration to L4 composition roots or depend on a narrower lower-level package."},
		{RatchetBlastExports, "ratchet/high-blast-exports", DimSeams, 0, "exports", "Keep high-blast-radius core packages narrow; unexport internal helpers or move domain-specific types closer to their owners."},
		{RatchetSingleImpl, "ratchet/single-impl-interfaces", DimSeams, 0, "1-impl interfaces", "Delete C1/C2 single-implementation fake interfaces and depend on the concrete deep module directly."},
		{RatchetSubsysCycles, "subsystem-cycle", DimTopology, 0, "cross-subsystem cycle edges", "Break bidirectional dependencies between subsystems so the subsystem graph converges to a strict DAG."},
		{RatchetDeepNonFacade, "ratchet/deep-non-facade-exports", DimSeams, 0, "non-api.go exports", "Move public symbols into api.go or unexport internal declarations inside deep modules."},
		{RatchetDeepSigLeaks, "ratchet/deep-signature-leaks", DimSeams, 0, "encapsulated type leaks", "Wrap encapsulated underlying dependency types behind opaque deep-module types in api.go."},
		{RatchetUberNaming, "ratchet/uber-naming", DimLexicon, 0, "naming issues", "Follow Uber Go Style naming: drop package stutter, fix initialisms, avoid *Manager, name errors Error/Err*, and drop Get on memory getters."},
		{RatchetDocBytes, "ratchet/doc-bytes", DimContext, 0, "bytes", "Trim redundant prose/tables so reference documents shrink toward the L3 context budget."},
		{RatchetLegacySort, "ratchet/legacy-sort-slice", DimSyntax, 0, "sort.Slice calls", "Use generic slices.SortFunc / slices.SortStableFunc with cmp.Compare instead of reflection-based sort.Slice."},
		{RatchetUIRawFont, "ui-typography-ssot", DimRuntime, 0, "style.Font calls", "Use design.Text / Ellipsis / TextAttrs instead of raw style.Font(...) calls."},
	}

	var violations []Finding
	for _, sp := range specs {
		violations = append(violations, evaluateNamespaceRatchet(sp, current.Ratchets[sp.ns], lock.Ratchets[sp.ns])...)
	}
	SortFindings(violations)
	m.Violations = violations
	return violations
}

func evaluateNamespaceRatchet(sp ratchetSpec, curMap, lockMap map[string]int) []Finding {
	if len(curMap) == 0 {
		return nil
	}
	keys := make([]string, 0, len(curMap))
	for k := range curMap {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, cmp.Compare)

	var out []Finding
	for _, key := range keys {
		val := curMap[key]
		allowed, locked := lockMap[key]
		if !locked {
			limitMsg := fmt.Sprintf("exceeds threshold (%d %s; not grandfathered in cse.lock)", val, sp.unit)
			if sp.threshold > 0 {
				limitMsg = fmt.Sprintf("exceeds %d-%s cap (%d %s; not in cse.lock)", sp.threshold, sp.unit, val, sp.unit)
			}
			out = append(out, Finding{
				Rule:      sp.rule,
				Dimension: sp.dim,
				File:      key,
				Message:   limitMsg,
				Fix:       sp.fix,
			})
			continue
		}
		if val > allowed {
			out = append(out, Finding{
				Rule:      sp.rule,
				Dimension: sp.dim,
				File:      key,
				Message:   fmt.Sprintf("grew beyond cse.lock high-water mark (%d -> %d %s)", allowed, val, sp.unit),
				Fix:       sp.fix,
			})
		}
	}
	return out
}
