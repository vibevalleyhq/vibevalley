package cse

import (
	"fmt"
	"go/ast"
	"go/doc/comment"
	"go/types"
	"strconv"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/checker"
	"golang.org/x/tools/go/analysis/passes/modernize"
	"golang.org/x/tools/go/packages"
)

// ModernizeReport summarizes Go 1.27 modernize, deprecated API, and legacy stdlib findings.
type ModernizeReport struct {
	PackagesScanned int            `json:"packagesScanned"`
	FilesScanned    int            `json:"filesScanned"`
	AnalyzersRun    int            `json:"analyzersRun"`
	Findings        []Finding      `json:"findings"`
	LegacySortSlice map[string]int `json:"legacySortSlice,omitempty"`
}

// RegisterSyntaxRules registers modernization and stdlib syntax rules into reg.
func RegisterSyntaxRules(reg *Registry) {
	reg.Register(
		RuleSpec{ID: "modernize/*", Dimension: DimSyntax, Scope: "cse modernize", AllowTag: "modernize, any", Description: "Runs Go 1.27 modernize.Suite (excluding behavior-changing omitzero), build-tagged interface{} checks, and cross-package modernize/deprecated analysis."},
		RuleSpec{ID: "ratchet/legacy-sort-slice", Dimension: DimSyntax, Scope: "cse doctor --strict", Description: "Ratchets reflection-based sort.Slice / sort.SliceStable calls downward in favor of generic slices.SortFunc."},
	)
}

// RunModernize executes the modernize suite, deprecated analyzer, build-tagged syntax scan,
// and legacy sort.Slice census over snap.
func RunModernize(snap *Snapshot) (*ModernizeReport, error) {
	report := &ModernizeReport{
		Findings:        make([]Finding, 0),
		LegacySortSlice: make(map[string]int),
	}

	analyzers := buildModernizeAnalyzers()
	report.AnalyzersRun = len(analyzers)

	validPkgs := collectValidModernizePackages(snap, report)
	if len(validPkgs) > 0 {
		if err := runCheckerAnalyzers(snap.AbsRoot, analyzers, validPkgs, report); err != nil {
			return nil, err
		}
	}

	for _, uf := range snap.UnloadedGoFiles {
		report.Findings = append(report.Findings, checkUnloadedEmptyInterface(uf)...)
	}
	report.LegacySortSlice = countLegacySortSlice(snap)
	SortFindings(report.Findings)
	return report, nil
}

func buildModernizeAnalyzers() []*analysis.Analyzer {
	analyzers := make([]*analysis.Analyzer, 0, len(modernize.Suite)+1)
	for _, a := range modernize.Suite {
		if a.Name == "omitzero" {
			continue
		}
		analyzers = append(analyzers, a)
	}
	return append(analyzers, deprecatedAnalyzer)
}

func collectValidModernizePackages(snap *Snapshot, report *ModernizeReport) []*packages.Package {
	seen := make(map[string]bool, len(snap.Packages))
	valid := make([]*packages.Package, 0, len(snap.Packages))
	for _, pkg := range snap.Packages {
		if pkg.PkgPath == "" || seen[pkg.PkgPath] {
			continue
		}
		seen[pkg.PkgPath] = true
		if len(pkg.Errors) > 0 {
			for _, pe := range pkg.Errors {
				report.Findings = append(report.Findings, Finding{
					Rule: "compile", Dimension: DimSyntax, Package: pkg.PkgPath, Message: pe.Msg,
				})
			}
			continue
		}
		report.PackagesScanned++
		report.FilesScanned += len(pkg.Syntax)
		valid = append(valid, pkg)
	}
	return valid
}

func runCheckerAnalyzers(absRoot string, analyzers []*analysis.Analyzer, pkgs []*packages.Package, report *ModernizeReport) error {
	graph, err := checker.Analyze(analyzers, pkgs, nil)
	if err != nil {
		return fmt.Errorf("analyze modernize: %w", err)
	}
	for _, act := range graph.Roots {
		if act.Err != nil {
			report.Findings = append(report.Findings, Finding{
				Rule: "modernize/" + act.Analyzer.Name, Dimension: DimSyntax, Package: act.Package.PkgPath,
				Message: act.Err.Error(),
			})
			continue
		}
		for _, diag := range act.Diagnostics {
			pos := act.Package.Fset.Position(diag.Pos)
			if isGeneratedFileInPkg(act.Package, pos.Filename) {
				continue
			}
			if hasModernizeExemption(act.Package, pos.Filename, pos.Line, act.Analyzer.Name) {
				continue
			}
			report.Findings = append(report.Findings, Finding{
				Rule:      "modernize/" + act.Analyzer.Name,
				Dimension: DimSyntax,
				Package:   act.Package.PkgPath,
				File:      RelPath(absRoot, pos.Filename),
				Line:      pos.Line,
				Message:   diag.Message,
			})
		}
	}
	return nil
}

func hasModernizeExemption(pkg *packages.Package, filename string, line int, analyzerName string) bool {
	for _, f := range pkg.Syntax {
		if pkg.Fset.Position(f.Package).Filename != filename {
			continue
		}
		allows := ParseAllowComments(pkg.Fset, f)
		return allows.Allows(line, "modernize") || allows.Allows(line, analyzerName)
	}
	return false
}

func checkUnloadedEmptyInterface(uf ParsedDiskFile) []Finding {
	if ast.IsGenerated(uf.File) {
		return nil
	}
	allows := ParseAllowComments(uf.Fset, uf.File)
	var out []Finding
	ast.Inspect(uf.File, func(n ast.Node) bool {
		iface, ok := n.(*ast.InterfaceType)
		if !ok || (iface.Methods != nil && len(iface.Methods.List) > 0) {
			return true
		}
		line := uf.Fset.Position(iface.Pos()).Line
		if allows.Allows(line, "modernize") || allows.Allows(line, "any") {
			return true
		}
		out = append(out, Finding{
			Rule:      "modernize/any",
			Dimension: DimSyntax,
			File:      uf.RelPath,
			Line:      line,
			Message:   "interface{} can be replaced by any (build-tagged file)",
			Fix:       "Replace interface{} with any.",
		})
		return true
	})
	return out
}

func countLegacySortSlice(snap *Snapshot) map[string]int {
	counts := make(map[string]int)
	seen := make(map[string]bool)
	for _, pkg := range snap.Packages {
		rp := RelPkg(pkg.PkgPath, snap.ModulePrefix)
		if rp == "" || seen[rp] || strings.HasSuffix(rp, ".test") {
			continue
		}
		seen[rp] = true
		n := 0
		for _, file := range pkg.Syntax {
			filePath := pkg.Fset.Position(file.Package).Filename
			if strings.HasSuffix(filePath, "_test.go") || ast.IsGenerated(file) {
				continue
			}
			n += countFileSortSliceCalls(file)
		}
		if n > 0 {
			counts[rp] = n
		}
	}
	return counts
}

func countFileSortSliceCalls(file *ast.File) int {
	sortAliases := make(map[string]bool)
	for _, imp := range file.Imports {
		val, err := strconv.Unquote(imp.Path.Value)
		if err != nil || val != "sort" {
			continue
		}
		alias := "sort"
		if imp.Name != nil {
			alias = imp.Name.Name
		}
		sortAliases[alias] = true
	}
	if len(sortAliases) == 0 {
		return 0
	}
	count := 0
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || (sel.Sel.Name != "Slice" && sel.Sel.Name != "SliceStable") {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); ok && sortAliases[id.Name] {
			count++
		}
		return true
	})
	return count
}

type deprecatedFact struct {
	Reason string
}

func (*deprecatedFact) AFact() {}

var deprecatedAnalyzer = &analysis.Analyzer{
	Name:      "deprecated",
	Doc:       "reports references to Go symbols marked with a // Deprecated: doc comment",
	FactTypes: []analysis.Fact{new(deprecatedFact)},
	Run:       runDeprecatedAnalyzer,
}

func runDeprecatedAnalyzer(pass *analysis.Pass) (any, error) {
	exportPackageDeprecations(pass)
	reportDeprecatedUses(pass)
	return nil, nil
}

func exportPackageDeprecations(pass *analysis.Pass) {
	for _, file := range pass.Files {
		for _, decl := range file.Decls {
			exportDeclDeprecation(pass, decl)
		}
	}
}

func exportDeclDeprecation(pass *analysis.Pass, decl ast.Decl) {
	switch d := decl.(type) {
	case *ast.FuncDecl:
		if reason := extractDeprecatedReason(d.Doc); reason != "" {
			if obj := pass.TypesInfo.Defs[d.Name]; obj != nil {
				pass.ExportObjectFact(obj, &deprecatedFact{Reason: reason})
			}
		}
	case *ast.GenDecl:
		groupReason := extractDeprecatedReason(d.Doc)
		for _, spec := range d.Specs {
			exportSpecDeprecation(pass, spec, groupReason)
		}
	}
}

func exportSpecDeprecation(pass *analysis.Pass, spec ast.Spec, groupReason string) {
	switch s := spec.(type) {
	case *ast.TypeSpec:
		reason := extractDeprecatedReason(s.Doc)
		if reason == "" {
			reason = groupReason
		}
		if reason != "" {
			if obj := pass.TypesInfo.Defs[s.Name]; obj != nil {
				pass.ExportObjectFact(obj, &deprecatedFact{Reason: reason})
			}
		}
	case *ast.ValueSpec:
		reason := extractDeprecatedReason(s.Doc)
		if reason == "" {
			reason = groupReason
		}
		if reason == "" {
			return
		}
		for _, name := range s.Names {
			if obj := pass.TypesInfo.Defs[name]; obj != nil {
				pass.ExportObjectFact(obj, &deprecatedFact{Reason: reason})
			}
		}
	}
}

func reportDeprecatedUses(pass *analysis.Pass) {
	for ident, obj := range pass.TypesInfo.Uses {
		if obj == nil || obj.Pkg() == nil {
			continue
		}
		var fact deprecatedFact
		if !pass.ImportObjectFact(obj, &fact) {
			continue
		}
		if obj.Pkg() == pass.Pkg && !obj.Exported() {
			continue
		}
		pass.Reportf(ident.Pos(), "deprecated symbol %s.%s: %s", obj.Pkg().Path(), obj.Name(), fact.Reason)
	}
}

func extractDeprecatedReason(cg *ast.CommentGroup) string {
	if cg == nil {
		return ""
	}
	var parser comment.Parser
	doc := parser.Parse(cg.Text())
	for _, blk := range doc.Content {
		p, ok := blk.(*comment.Paragraph)
		if !ok {
			continue
		}
		text := strings.TrimSpace(flattenDocText(p.Text))
		rest, found := strings.CutPrefix(text, "Deprecated:")
		if !found {
			continue
		}
		reason := strings.Join(strings.Fields(strings.TrimSpace(rest)), " ")
		if reason == "" {
			return "marked deprecated"
		}
		if len(reason) > 120 {
			return reason[:117] + "..."
		}
		return reason
	}
	return ""
}

func flattenDocText(items []comment.Text) string {
	var b strings.Builder
	for _, t := range items {
		switch v := t.(type) {
		case comment.Plain:
			b.WriteString(string(v))
		case comment.Italic:
			b.WriteString(string(v))
		case *comment.Link:
			b.WriteString(flattenDocText(v.Text))
		case *comment.DocLink:
			b.WriteString(flattenDocText(v.Text))
		}
	}
	return b.String()
}

var _ types.Object
