package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/pkg/cse"
)

// GuardReport summarizes a `cse guard` run.
type GuardReport struct {
	PackagesScanned int           `json:"packagesScanned"`
	FilesScanned    int           `json:"filesScanned"`
	Violations      []cse.Finding `json:"violations"`
}

// RunGuard loads a workspace snapshot and executes all topology, lexicon, runtime, and MyGo guard rules.
func RunGuard(root string, patterns []string, cfg cse.Config, reg *cse.Registry) (GuardReport, error) {
	snap, err := cse.LoadSnapshot(root, patterns, cfg, cse.LoadOptions{
		NeedPackages: true,
		NeedDiskGo:   true,
		NeedTests:    true,
	})
	if err != nil {
		return GuardReport{}, err
	}
	graph := cse.BuildDepGraphFromPackages(snap, cfg)
	return RunGuardOnSnapshot(snap, graph, cfg, reg), nil
}

// RunGuardOnSnapshot executes all static guard rules against a preloaded Snapshot.
func RunGuardOnSnapshot(snap *cse.Snapshot, graph cse.DepGraph, cfg cse.Config, reg *cse.Registry) GuardReport {
	report := GuardReport{
		Violations: make([]cse.Finding, 0),
	}
	for _, pkg := range snap.Packages {
		report.PackagesScanned++
		for _, perr := range pkg.Errors {
			report.Violations = append(report.Violations, cse.Finding{
				Rule: "compile-error", Dimension: cse.DimTopology, Package: pkg.PkgPath, Message: perr.Msg,
			})
		}
		for _, file := range pkg.Syntax {
			if !strings.HasSuffix(pkg.Fset.Position(file.Package).Filename, "_test.go") {
				report.FilesScanned++
			}
		}
	}

	report.Violations = append(report.Violations, cse.CheckTopology(snap, graph, cfg)...)
	deepFindings, _ := cse.CheckDeepModules(snap, graph, cfg)
	report.Violations = append(report.Violations, deepFindings...)
	report.Violations = append(report.Violations, cse.CheckLexicon(snap, cfg)...)
	namingFindings, _ := cse.CheckUberNaming(snap, cfg)
	report.Violations = append(report.Violations, namingFindings...)
	report.Violations = append(report.Violations, CheckVibeValleyCoreRules(snap, reg)...)
	report.Violations = append(report.Violations, CheckVibeValleyUIRules(snap)...)
	report.Violations = append(report.Violations, CheckLeakedMyGoTesters(snap)...)
	cse.SortFindings(report.Violations)
	return report
}

// ComputeFullMetrics computes the unified 7-dimension MetricsReport across root and patterns.
func ComputeFullMetrics(root string, patterns []string, cfg cse.Config) (cse.MetricsReport, error) {
	var (
		wg      sync.WaitGroup
		docsRep cse.DocsReport
		docsErr error
	)
	wg.Go(func() {
		docsRep, docsErr = cse.RunDocs(root, cfg)
	})

	snap, err := cse.LoadSnapshot(root, patterns, cfg, cse.LoadOptions{
		NeedPackages: true,
		NeedDiskGo:   true,
	})
	wg.Wait()
	if err != nil {
		return cse.MetricsReport{}, err
	}
	if docsErr != nil {
		return cse.MetricsReport{}, docsErr
	}

	graph := cse.BuildDepGraphFromPackages(snap, cfg)
	var (
		innerWG sync.WaitGroup
		comp    cse.ComplexitySummary
		seams   cse.SeamSummary
		deep    cse.DeepModuleSummary
		naming  cse.UberNamingSummary
		modRep  *cse.ModernizeReport
		modErr  error
	)
	innerWG.Go(func() {
		comp = cse.AnalyzeComplexity(snap, cfg)
		seams = cse.AnalyzeSeams(snap, graph, comp, cfg)
		_, deep = cse.CheckDeepModules(snap, graph, cfg)
		_, naming = cse.CheckUberNaming(snap, cfg)
	})
	innerWG.Go(func() {
		modRep, modErr = cse.RunModernize(snap)
	})
	innerWG.Wait()
	if modErr != nil {
		return cse.MetricsReport{}, modErr
	}
	return cse.BuildMetricsReport(cfg, graph, comp, seams, deep, naming, modRep, docsRep), nil
}

// RunAllCLI runs guard, modernize, docs, and the 7-dimension doctor ratchet concurrently in one pass.
func RunAllCLI(root string, patterns []string, cfg cse.Config, reg *cse.Registry, strict bool) int {
	var (
		docsWG  sync.WaitGroup
		docsRep cse.DocsReport
		docsErr error
	)
	docsWG.Go(func() {
		docsRep, docsErr = cse.RunDocs(root, cfg)
	})

	snap, loadErr := cse.LoadSnapshot(root, patterns, cfg, cse.LoadOptions{
		NeedPackages: true,
		NeedDiskGo:   true,
		NeedTests:    true,
	})

	var (
		guardRep GuardReport
		modRep   *cse.ModernizeReport
		modErr   error
		graph    cse.DepGraph
		comp     cse.ComplexitySummary
		seams    cse.SeamSummary
		deep     cse.DeepModuleSummary
		naming   cse.UberNamingSummary
	)
	if loadErr == nil {
		graph = cse.BuildDepGraphFromPackages(snap, cfg)
		var wg sync.WaitGroup
		wg.Go(func() {
			guardRep = RunGuardOnSnapshot(snap, graph, cfg, reg)
		})
		wg.Go(func() {
			modRep, modErr = cse.RunModernize(snap)
		})
		wg.Go(func() {
			comp = cse.AnalyzeComplexity(snap, cfg)
			seams = cse.AnalyzeSeams(snap, graph, comp, cfg)
			_, deep = cse.CheckDeepModules(snap, graph, cfg)
			_, naming = cse.CheckUberNaming(snap, cfg)
		})
		wg.Wait()
	}
	docsWG.Wait()

	return reportAllResults(root, cfg, loadErr, guardRep, modRep, modErr, docsRep, docsErr, graph, comp, seams, deep, naming, strict)
}

func reportAllResults(
	root string,
	cfg cse.Config,
	loadErr error,
	guardRep GuardReport,
	modRep *cse.ModernizeReport,
	modErr error,
	docsRep cse.DocsReport,
	docsErr error,
	graph cse.DepGraph,
	comp cse.ComplexitySummary,
	seams cse.SeamSummary,
	deep cse.DeepModuleSummary,
	naming cse.UberNamingSummary,
	strict bool,
) int {
	code := 0
	if loadErr != nil {
		fmt.Fprintf(os.Stderr, "cse load error: %v\n", loadErr)
		code = 2
	} else {
		for _, v := range guardRep.Violations {
			fmt.Fprintln(os.Stderr, v.String())
		}
		fmt.Printf("cse guard: scanned %d packages, %d files, %d violations\n",
			guardRep.PackagesScanned, guardRep.FilesScanned, len(guardRep.Violations))
		if len(guardRep.Violations) > 0 && code == 0 {
			code = 1
		}
	}

	if modErr != nil {
		fmt.Fprintf(os.Stderr, "cse modernize error: %v\n", modErr)
		code = 2
	} else if modRep != nil {
		for _, f := range modRep.Findings {
			fmt.Fprintln(os.Stderr, f.String())
		}
		fmt.Printf("cse modernize: scanned %d packages, %d files, %d analyzers, %d findings\n",
			modRep.PackagesScanned, modRep.FilesScanned, modRep.AnalyzersRun, len(modRep.Findings))
		if len(modRep.Findings) > 0 && code == 0 {
			code = 1
		}
	}

	if docsErr != nil {
		fmt.Fprintf(os.Stderr, "cse docs error: %v\n", docsErr)
		code = 2
	} else {
		for _, f := range docsRep.Findings {
			fmt.Fprintln(os.Stderr, f.String())
		}
		fmt.Printf("cse docs: scanned %d markdown files, %d links, %d findings (%d L3 budget ratchets)\n",
			docsRep.FilesScanned, docsRep.LinksChecked, len(docsRep.Findings), len(docsRep.OversizedDocs))
		if len(docsRep.Findings) > 0 && code == 0 {
			code = 1
		}
	}

	if loadErr == nil && docsErr == nil {
		metrics := cse.BuildMetricsReport(cfg, graph, comp, seams, deep, naming, modRep, docsRep)
		docCode := evaluateAndPrintDoctor(root, cfg, &metrics, strict)
		if docCode > code {
			code = docCode
		}
	}
	return code
}

func evaluateAndPrintDoctor(root string, cfg cse.Config, metrics *cse.MetricsReport, strict bool) int {
	var violations []cse.Finding
	if strict {
		lock, err := cse.LoadLock(root)
		if err != nil {
			fmt.Fprintf(os.Stderr, "cse doctor --strict error: %v\n", err)
			return 2
		}
		violations = cse.CheckRatchet(cfg, metrics, lock)
		for _, v := range violations {
			fmt.Fprintln(os.Stderr, v.String())
		}
	}
	fmt.Printf("cse doctor: %d Go files (%d lines), %d files >%dL, %d funcs >CC%d, %d pkgs >Ce%d, %d ratchet violations\n",
		metrics.TotalFiles, metrics.TotalLines,
		len(metrics.OversizedFiles), cfg.Thresholds.MaxFileLines,
		len(metrics.ComplexFuncs), cfg.Thresholds.MaxFuncCC,
		len(metrics.HighFanOut), cfg.Thresholds.MaxPkgFanOut,
		len(violations),
	)
	if strict && len(violations) > 0 {
		return 1
	}
	return 0
}

// WriteMetricsDashboard prints a concise 7-dimension anti-entropy summary table to w.
func WriteMetricsDashboard(w io.Writer, m cse.MetricsReport, topN int) {
	if topN <= 0 {
		topN = 10
	}
	fmt.Fprintf(w, "CSE 7-Dimension Summary: %d packages · %d Go files · %d lines\n",
		m.TotalPackages, m.TotalFiles, m.TotalLines)
	fmt.Fprintf(w, "  1. Cycles:      %d same-layer subsystem cycle SCCs\n", len(m.SubsystemCycles))
	fmt.Fprintf(w, "  2. Complexity:  %d funcs > scoped CC · %d funcs > nesting %d · %d files > %dL · %d pkgs > scoped lines · %d pkgs > scoped files · %d God structs > %d files\n",
		len(m.ComplexFuncs),
		len(m.DeepFuncs), m.Thresholds.MaxFuncNesting,
		len(m.OversizedFiles), m.Thresholds.MaxFileLines,
		len(m.OversizedPkgs),
		len(m.OversizedPkgFiles),
		len(m.ScatteredReceivers), m.Thresholds.MaxReceiverFiles)
	fmt.Fprintf(w, "  3. Deep/Seams:  %d/%d strict doc.go+api.go deep modules · %d non-root pkgs > Ce %d · %d high-blast core pkgs (excl. pkg/x) · %d C1 single-impl interfaces · %d mutable globals\n",
		m.DeepModules.CertifiedCount, m.DeepModules.TotalDeclared,
		len(m.HighFanOut), m.Thresholds.MaxPkgFanOut, len(m.HighBlast), m.SingleImplCount, m.MutableGlobalCount)
	fmt.Fprintf(w, "  4. Advocated:   %d high-Ca SSOT/utility hubs (pkg/x, protocol, design, state)\n", len(m.AdvocatedHighFanIn))
	fmt.Fprintf(w, "  5. Naming/UI:   %d legacy Uber naming issues · %d legacy sort.Slice calls · %d raw UI style.Font calls\n",
		m.UberNamingCount, m.LegacySortCalls, m.UIRawFontCalls)
	fmt.Fprintf(w, "  6. Context:     %d L3 docs above target byte budget\n", len(m.OversizedDocs))

	printTopComplexFuncs(w, m.ComplexFuncs, topN)
	printTopScatteredReceivers(w, m.ScatteredReceivers, topN)
	printTopFanOutPkgs(w, m.HighFanOut, topN)
	printTopBlastPkgs(w, m.HighBlast, topN)
}

func printTopScatteredReceivers(w io.Writer, recvs []cse.ReceiverScatterMetric, topN int) {
	if len(recvs) == 0 {
		return
	}
	limit := min(topN, len(recvs))
	fmt.Fprintf(w, "\nTop %d Scattered God Structs (Methods Across Files):\n", limit)
	for _, r := range recvs[:limit] {
		fmt.Fprintf(w, "  files=%-2d methods=%-3d %s\n", r.Files, r.Methods, r.Key)
	}
}

func printTopComplexFuncs(w io.Writer, funcs []cse.FuncMetric, topN int) {
	if len(funcs) == 0 {
		return
	}
	limit := min(topN, len(funcs))
	fmt.Fprintf(w, "\nTop %d Functions by Cyclomatic Complexity:\n", limit)
	for _, fn := range funcs[:limit] {
		fmt.Fprintf(w, "  CC=%-3d nest=%-2d (%3dL) %s:%d %s\n",
			fn.Cyclomatic, fn.MaxNesting, fn.Lines, fn.File, fn.Line, fn.Name)
	}
}

func printTopFanOutPkgs(w io.Writer, pkgs []cse.PackageSeamMetric, topN int) {
	if len(pkgs) == 0 {
		return
	}
	limit := min(topN, len(pkgs))
	fmt.Fprintf(w, "\nTop %d Non-Root Packages by Efferent Fan-Out (Ce):\n", limit)
	for _, p := range pkgs[:limit] {
		fmt.Fprintf(w, "  Ce=%-2d Ca=%-2d exports=%-3d lines=%-5d %s\n",
			p.FanOut, p.FanIn, p.ExportedDecls, p.Lines, p.Package)
	}
}

func printTopBlastPkgs(w io.Writer, pkgs []cse.PackageSeamMetric, topN int) {
	if len(pkgs) == 0 {
		return
	}
	limit := min(topN, len(pkgs))
	fmt.Fprintf(w, "\nTop %d Core Packages by Blast Radius:\n", limit)
	for _, p := range pkgs[:limit] {
		fmt.Fprintf(w, "  blast=%2d/%3.0f%% Ca=%-2d exports=%-3d lines=%-5d %s\n",
			p.BlastCount, p.BlastRatio*100, p.FanIn, p.ExportedDecls, p.Lines, p.Package)
	}
}
