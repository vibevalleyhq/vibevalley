package main

import (
	"fmt"
	"go/ast"
	"go/doc/comment"
	"go/types"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/checker"
	"golang.org/x/tools/go/analysis/passes/modernize"
	"golang.org/x/tools/go/packages"
)

// ModernizeReport summarizes modernize + deprecated API findings.
type ModernizeReport struct {
	PackagesScanned int         `json:"packagesScanned"`
	FilesScanned    int         `json:"filesScanned"`
	AnalyzersRun    int         `json:"analyzersRun"`
	Findings        []Violation `json:"findings"`
}

// RunModernize runs the Go 1.27 modernize analyzer suite plus a Deprecated-API detector
// across all packages matched by patterns.
func RunModernize(rootDir string, patterns []string) (*ModernizeReport, error) {
	absRoot, _, pkgs, err := LoadWardPackages(rootDir, patterns)
	if err != nil {
		return nil, err
	}
	return RunModernizeWithPackages(absRoot, pkgs)
}

// RunModernizeWithPackages runs the modernize + Deprecated-API suite over a preloaded package graph.
func RunModernizeWithPackages(absRoot string, pkgs []*packages.Package) (*ModernizeReport, error) {
	report := &ModernizeReport{
		Findings: make([]Violation, 0),
	}

	// Build analyzer list: modernize.Suite (excluding behavior-changing omitzero
	// warnings already skipped by `go fix`) + our custom Deprecated-API analyzer.
	analyzers := make([]*analysis.Analyzer, 0, len(modernize.Suite)+1)
	for _, a := range modernize.Suite {
		if a.Name == "omitzero" {
			continue
		}
		analyzers = append(analyzers, a)
	}
	analyzers = append(analyzers, deprecatedAnalyzer)
	report.AnalyzersRun = len(analyzers)

	seenPkg := make(map[string]bool, len(pkgs))
	validPkgs := make([]*packages.Package, 0, len(pkgs))
	for _, pkg := range pkgs {
		if pkg.PkgPath == "" || seenPkg[pkg.PkgPath] {
			continue
		}
		seenPkg[pkg.PkgPath] = true
		if len(pkg.Errors) > 0 {
			for _, pe := range pkg.Errors {
				report.Findings = append(report.Findings, Violation{
					Rule:    "compile",
					Package: pkg.PkgPath,
					Message: pe.Msg,
				})
			}
			continue
		}
		report.PackagesScanned++
		report.FilesScanned += len(pkg.Syntax)
		validPkgs = append(validPkgs, pkg)
	}

	if len(validPkgs) > 0 {
		graph, err := checker.Analyze(analyzers, validPkgs, nil)
		if err != nil {
			return nil, fmt.Errorf("analyze modernize: %w", err)
		}
		for _, act := range graph.Roots {
			if act.Err != nil {
				report.Findings = append(report.Findings, Violation{
					Rule:    "modernize/" + act.Analyzer.Name,
					Package: act.Package.PkgPath,
					Message: act.Err.Error(),
				})
				continue
			}
			for _, diag := range act.Diagnostics {
				pos := act.Package.Fset.Position(diag.Pos)
				relFile := pos.Filename
				if r, rerr := filepath.Rel(absRoot, pos.Filename); rerr == nil {
					relFile = filepath.ToSlash(r)
				}
				if isGeneratedASTFile(act.Package, pos.Filename) {
					continue
				}
				if hasLineExemption(act.Package, pos.Filename, pos.Line, "modernize") ||
					hasLineExemption(act.Package, pos.Filename, pos.Line, act.Analyzer.Name) {
					continue
				}
				report.Findings = append(report.Findings, Violation{
					Rule:    "modernize/" + act.Analyzer.Name,
					Package: act.Package.PkgPath,
					File:    relFile,
					Line:    pos.Line,
					Message: diag.Message,
				})
			}
		}
	}

	slices.SortFunc(report.Findings, func(a, b Violation) int {
		if c := strings.Compare(a.File, b.File); c != 0 {
			return c
		}
		if a.Line != b.Line {
			if a.Line < b.Line {
				return -1
			}
			return 1
		}
		if c := strings.Compare(a.Rule, b.Rule); c != 0 {
			return c
		}
		return strings.Compare(a.Message, b.Message)
	})

	return report, nil
}

func isGeneratedASTFile(pkg *packages.Package, filename string) bool {
	if pkg == nil {
		return false
	}
	for _, f := range pkg.Syntax {
		if pkg.Fset.Position(f.Pos()).Filename == filename {
			return ast.IsGenerated(f)
		}
	}
	return false
}

func hasLineExemption(pkg *packages.Package, filename string, line int, rule string) bool {
	if pkg == nil {
		return false
	}
	for _, f := range pkg.Syntax {
		pos := pkg.Fset.Position(f.Pos())
		if pos.Filename != filename {
			continue
		}
		for _, cg := range f.Comments {
			for _, c := range cg.List {
				text := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(c.Text, "//"), "/*"))
				text = strings.TrimSuffix(text, "*/")
				if after, ok := strings.CutPrefix(text, "ward:allow-file "); ok {
					for tok := range strings.FieldsSeq(after) {
						if tok == rule {
							return true
						}
					}
				}
				cl := pkg.Fset.Position(c.Pos()).Line
				if cl == line || cl == line-1 {
					if _, after, ok := strings.Cut(text, "ward:allow "); ok {
						for tok := range strings.FieldsSeq(after) {
							if tok == rule {
								return true
							}
						}
					}
				}
			}
		}
	}
	return false
}

// deprecatedFact marks exported declarations whose doc comment contains a
// standard Go "Deprecated:" paragraph.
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
	// 1. Export deprecation facts for declarations in this package.
	for _, file := range pass.Files {
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if reason := extractDeprecated(d.Doc); reason != "" {
					if obj := pass.TypesInfo.Defs[d.Name]; obj != nil {
						pass.ExportObjectFact(obj, &deprecatedFact{Reason: reason})
					}
				}
			case *ast.GenDecl:
				groupReason := extractDeprecated(d.Doc)
				for _, spec := range d.Specs {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						reason := extractDeprecated(s.Doc)
						if reason == "" {
							reason = groupReason
						}
						if reason != "" {
							if obj := pass.TypesInfo.Defs[s.Name]; obj != nil {
								pass.ExportObjectFact(obj, &deprecatedFact{Reason: reason})
							}
						}
					case *ast.ValueSpec:
						reason := extractDeprecated(s.Doc)
						if reason == "" {
							reason = groupReason
						}
						if reason != "" {
							for _, name := range s.Names {
								if obj := pass.TypesInfo.Defs[name]; obj != nil {
									pass.ExportObjectFact(obj, &deprecatedFact{Reason: reason})
								}
							}
						}
					}
				}
			}
		}
	}

	// 2. Report references to any deprecated symbol (same package or imported).
	for ident, obj := range pass.TypesInfo.Uses {
		if obj == nil || obj.Pkg() == nil {
			continue
		}
		var fact deprecatedFact
		if !pass.ImportObjectFact(obj, &fact) {
			continue
		}
		// Skip references inside a file that itself declares a deprecated wrapper
		// or refers to an unexported symbol within the same package.
		if obj.Pkg() == pass.Pkg && !obj.Exported() {
			continue
		}
		pass.Reportf(ident.Pos(), "deprecated symbol %s.%s: %s", obj.Pkg().Path(), obj.Name(), fact.Reason)
	}
	return nil, nil
}

func extractDeprecated(cg *ast.CommentGroup) string {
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
		var b strings.Builder
		for _, t := range p.Text {
			switch v := t.(type) {
			case comment.Plain:
				b.WriteString(string(v))
			case comment.Italic:
				b.WriteString(string(v))
			case *comment.Link:
				for _, lt := range v.Text {
					if pt, ok := lt.(comment.Plain); ok {
						b.WriteString(string(pt))
					}
				}
			case *comment.DocLink:
				for _, lt := range v.Text {
					if pt, ok := lt.(comment.Plain); ok {
						b.WriteString(string(pt))
					}
				}
			}
		}
		text := strings.TrimSpace(b.String())
		if rest, ok := strings.CutPrefix(text, "Deprecated:"); ok {
			reason := strings.TrimSpace(rest)
			if reason == "" {
				return "marked deprecated"
			}
			// Keep diagnostic single-line and concise.
			reason = strings.Join(strings.Fields(reason), " ")
			if len(reason) > 120 {
				reason = reason[:117] + "..."
			}
			return reason
		}
	}
	return ""
}

// Keep explicit use of types.Object for clarity.
var _ types.Object
