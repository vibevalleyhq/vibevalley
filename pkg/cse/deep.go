package cse

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// RegisterDeepModuleRules registers doc.go purity, api.go facade, and anti-penetration rules.
func registerDeepModuleRulesCore(reg *Registry) {
	reg.Register(
		RuleSpec{ID: "doc-go-purity", Dimension: DimContext, Scope: "all doc.go files", Description: "Enforces pure Go doc.go convention: zero imports, zero code declarations, and a // Package <name> header comment."},
		RuleSpec{ID: "deep-subpackage-penetration", Dimension: DimTopology, Scope: "[[deep_modules]] in cse.toml", Description: "Forbids external packages from bypassing a deep module root facade to import unexported internal subpackages."},
		RuleSpec{ID: "deep-facade-strict", Dimension: DimSeams, Scope: "strict_facade = true deep modules", Description: "Requires both doc.go and api.go and forbids top-level exported declarations outside api.go."},
		RuleSpec{ID: "deep-opaque-handle", Dimension: DimSeams, Scope: "strict_facade = true api.go", Description: "Forbids exporting mutable sync/atomic/chan/map state fields on stateful handle structs in api.go."},
		RuleSpec{ID: "deep-signature-leak", Dimension: DimSeams, Scope: "strict_facade = true api.go", Description: "Forbids leaking types from encapsulated underlying packages in a deep module's exported signatures."},
		RuleSpec{ID: "ratchet/deep-non-facade-exports", Dimension: DimSeams, Scope: "cse doctor --strict (transitional deep modules)", Description: "Ratchets non-api.go top-level exported declarations in transitional deep modules downward."},
		RuleSpec{ID: "ratchet/deep-signature-leaks", Dimension: DimSeams, Scope: "cse doctor --strict (transitional deep modules)", Description: "Ratchets leaked encapsulated dependency types in transitional deep module public signatures downward."},
	)
}

// CheckDeepModules verifies global doc.go purity and declared deep-module anti-penetration invariants.
func checkDeepModulesCore(snap *Snapshot, graph DepGraph, cfg Config) ([]Finding, DeepModuleSummary) {
	var findings []Finding
	findings = append(findings, checkAllDocGoPurity(snap)...)
	findings = append(findings, checkDeepSubpackagePenetration(graph, cfg)...)

	if len(cfg.DeepModules) == 0 {
		return findings, DeepModuleSummary{}
	}

	pkgByRel := indexProdPackages(snap)
	extUsed := collectExternalPackageUses(snap)
	summary := DeepModuleSummary{
		TotalDeclared:    len(cfg.DeepModules),
		NonFacadeExports: make(map[string]int),
		SignatureLeaks:   make(map[string]int),
	}

	for _, dm := range cfg.DeepModules {
		pkg := pkgByRel[dm.Path]
		if pkg == nil {
			continue
		}
		dmFindings, metric := inspectOneDeepModule(snap.AbsRoot, pkg, dm, cfg, extUsed[dm.Path])
		findings = append(findings, dmFindings...)
		summary.Modules = append(summary.Modules, metric)
		if dm.StrictFacade {
			summary.CertifiedCount++
		} else {
			if metric.NonFacadeExports > 0 {
				summary.NonFacadeExports[dm.Path] = metric.NonFacadeExports
			}
			if metric.SignatureLeaks > 0 {
				summary.SignatureLeaks[dm.Path] = metric.SignatureLeaks
			}
		}
	}

	slices.SortFunc(summary.Modules, func(a, b DeepModuleMetric) int {
		return cmp.Compare(a.Package, b.Package)
	})
	return findings, summary
}

func indexProdPackages(snap *Snapshot) map[string]*packages.Package {
	out := make(map[string]*packages.Package, len(snap.Packages))
	for _, pkg := range snap.Packages {
		rp := RelPkg(pkg.PkgPath, snap.ModulePrefix)
		if rp == "" || strings.HasSuffix(rp, ".test") {
			continue
		}
		if _, exists := out[rp]; !exists {
			out[rp] = pkg
		}
	}
	return out
}

func checkAllDocGoPurity(snap *Snapshot) []Finding {
	var out []Finding
	seen := make(map[string]bool)
	for _, pkg := range snap.Packages {
		for _, f := range pkg.Syntax {
			fn := pkg.Fset.Position(f.Package).Filename
			if filepath.Base(fn) != "doc.go" {
				continue
			}
			rel := RelPath(snap.AbsRoot, fn)
			if seen[rel] {
				continue
			}
			seen[rel] = true
			out = append(out, validateDocGoFile(pkg.PkgPath, rel, f)...)
		}
	}
	return out
}

func validateDocGoFile(pkgPath, rel string, f *ast.File) []Finding {
	var out []Finding
	if len(f.Imports) > 0 || len(f.Decls) > 0 {
		out = append(out, Finding{
			Rule: "doc-go-purity", Dimension: DimContext, Package: pkgPath, File: rel, Line: 1,
			Message: "doc.go must contain only a package comment and `package` clause (0 imports, 0 declarations)",
			Fix:     "Move code declarations to a domain-named file (e.g. block_doc.go / api.go) and keep doc.go pure documentation.",
		})
	}
	wantPrefix := "Package " + f.Name.Name + " "
	if f.Doc == nil || !strings.HasPrefix(strings.TrimSpace(f.Doc.Text()), wantPrefix) {
		out = append(out, Finding{
			Rule: "doc-go-purity", Dimension: DimContext, Package: pkgPath, File: rel, Line: 1,
			Message: fmt.Sprintf("doc.go must begin with a %q package doc comment", "// "+wantPrefix+"..."),
			Fix:     "Add a concise package doc comment stating responsibility, hidden invariants, concurrency contract, and lifecycle.",
		})
	}
	return out
}

func checkDeepSubpackagePenetration(graph DepGraph, cfg Config) []Finding {
	if len(cfg.DeepModules) == 0 {
		return nil
	}
	var out []Finding
	for _, edge := range graph.Edges {
		for _, dm := range cfg.DeepModules {
			if !strings.HasPrefix(edge.To, dm.Path+"/") {
				continue
			}
			if edge.From == dm.Path || strings.HasPrefix(edge.From, dm.Path+"/") {
				continue
			}
			if matchesAnyPrefix(edge.To, dm.PublicSubpackages) {
				continue
			}
			out = append(out, Finding{
				Rule: "deep-subpackage-penetration", Dimension: DimTopology, Package: edge.From, File: edge.From,
				Message: fmt.Sprintf("external package %q penetrates deep module %q internal subpackage %q", edge.From, dm.Path, edge.To),
				Fix:     fmt.Sprintf("Import %q via its root facade api.go instead of reaching into internal subpackage %q.", dm.Path, edge.To),
			})
		}
	}
	return out
}

func inspectOneDeepModule(
	absRoot string,
	pkg *packages.Package,
	dm DeepModuleSpec,
	cfg Config,
	extUsed map[string]bool,
) ([]Finding, DeepModuleMetric) {
	metric := DeepModuleMetric{
		Package:      dm.Path,
		StrictFacade: dm.StrictFacade,
	}
	var out []Finding

	var apiFile *ast.File
	apiRel := ""
	for _, f := range pkg.Syntax {
		fn := pkg.Fset.Position(f.Package).Filename
		if strings.HasSuffix(fn, "_test.go") || ast.IsGenerated(f) {
			continue
		}
		base := filepath.Base(fn)
		rel := RelPath(absRoot, fn)
		if base == "doc.go" {
			metric.HasDocGo = true
			continue
		}
		if base == "api.go" {
			metric.HasAPIGo = true
			apiFile = f
			apiRel = rel
			metric.FacadeExports += len(collectTopLevelExportedDecls(pkg.Fset, f))
			continue
		}
		leaked := collectTopLevelExportedDecls(pkg.Fset, f)
		metric.NonFacadeExports += len(leaked)
		if dm.StrictFacade {
			for _, sym := range leaked {
				out = append(out, Finding{
					Rule: "deep-facade-strict", Dimension: DimSeams, Package: pkg.PkgPath, File: rel, Line: sym.line,
					Message: fmt.Sprintf("exported declaration %q outside api.go in strict deep module %q", sym.name, dm.Path),
					Fix:     "Move genuine public contracts into api.go or unexport internal declarations to lowercase.",
				})
			}
		}
	}

	if dm.StrictFacade {
		out = append(out, checkStrictFacadeRequirements(pkg, dm, cfg, metric, apiFile, apiRel)...)
	}

	// Count unused top-level exported symbols via workspace-wide TypesInfo.Uses.
	if pkg.Types != nil && pkg.Types.Scope() != nil {
		for _, name := range pkg.Types.Scope().Names() {
			obj := pkg.Types.Scope().Lookup(name)
			if obj != nil && obj.Exported() && !extUsed[name] {
				metric.UnusedExports++
			}
		}
	}

	// Check type firewall against dm.Encapsulates.
	if len(dm.Encapsulates) > 0 {
		leaks := checkEncapsulatedTypeLeaks(absRoot, pkg, dm, cfg.ModulePrefix)
		metric.SignatureLeaks = len(leaks)
		if dm.StrictFacade {
			out = append(out, leaks...)
		}
	}
	return out, metric
}

func checkStrictFacadeRequirements(
	pkg *packages.Package,
	dm DeepModuleSpec,
	cfg Config,
	metric DeepModuleMetric,
	apiFile *ast.File,
	apiRel string,
) []Finding {
	var out []Finding
	if !metric.HasDocGo {
		out = append(out, Finding{
			Rule: "deep-facade-strict", Dimension: DimSeams, Package: pkg.PkgPath, File: dm.Path,
			Message: fmt.Sprintf("strict deep module %q is missing doc.go", dm.Path),
			Fix:     "Add a pure package-comment doc.go documenting responsibility, invariants, concurrency, and lifecycle.",
		})
	}
	if !metric.HasAPIGo {
		out = append(out, Finding{
			Rule: "deep-facade-strict", Dimension: DimSeams, Package: pkg.PkgPath, File: dm.Path,
			Message: fmt.Sprintf("strict deep module %q is missing api.go", dm.Path),
			Fix:     "Consolidate all public types, constants, sentinel errors, and entry functions into api.go.",
		})
		return out
	}
	if dm.MaxFacadeLines > 0 && apiFile != nil {
		endLine := pkg.Fset.Position(apiFile.End()).Line
		if endLine > dm.MaxFacadeLines {
			out = append(out, Finding{
				Rule: "deep-facade-strict", Dimension: DimSeams, Package: pkg.PkgPath, File: apiRel, Line: 1,
				Message: fmt.Sprintf("api.go has %d lines, exceeding max_facade_lines (%d)", endLine, dm.MaxFacadeLines),
				Fix:     "Narrow the deep module public surface or keep implementation bodies in unexported internal files.",
			})
		}
	}
	if apiFile != nil {
		out = append(out, checkOpaqueHandlesInAPI(pkg, apiFile, apiRel, cfg.ModulePrefix)...)
	}
	return out
}

func checkOpaqueHandlesInAPI(pkg *packages.Package, apiFile *ast.File, apiRel, _ string) []Finding {
	var out []Finding
	for _, decl := range apiFile.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || !ts.Name.IsExported() {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok || st.Fields == nil || !structHasSyncState(st) {
				continue
			}
			out = append(out, findMutableExportedFields(pkg, st, ts.Name.Name, apiRel)...)
		}
	}
	return out
}

func structHasSyncState(st *ast.StructType) bool {
	for _, f := range st.Fields.List {
		if isSyncOrAtomicExpr(f.Type) {
			return true
		}
	}
	return false
}

func findMutableExportedFields(pkg *packages.Package, st *ast.StructType, structName, rel string) []Finding {
	var out []Finding
	for _, f := range st.Fields.List {
		if !isMutableHandleFieldExpr(f.Type) {
			continue
		}
		for _, name := range f.Names {
			if name.IsExported() {
				out = append(out, Finding{
					Rule: "deep-opaque-handle", Dimension: DimSeams, Package: pkg.PkgPath, File: rel,
					Line:    pkg.Fset.Position(name.Pos()).Line,
					Message: fmt.Sprintf("stateful handle %s exports mutable field %q", structName, name.Name),
					Fix:     "Keep sync/atomic/chan/map state unexported on handle structs and expose narrow methods instead.",
				})
			}
		}
	}
	return out
}

func isSyncOrAtomicExpr(expr ast.Expr) bool {
	for {
		star, ok := expr.(*ast.StarExpr)
		if !ok {
			break
		}
		expr = star.X
	}
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	return id.Name == "sync" || id.Name == "atomic"
}

func isMutableHandleFieldExpr(expr ast.Expr) bool {
	if isSyncOrAtomicExpr(expr) {
		return true
	}
	switch expr.(type) {
	case *ast.MapType, *ast.ChanType:
		return true
	default:
		return false
	}
}

func checkEncapsulatedTypeLeaks(absRoot string, pkg *packages.Package, dm DeepModuleSpec, modPrefix string) []Finding {
	if pkg.Types == nil || pkg.Types.Scope() == nil {
		return nil
	}
	var out []Finding
	scope := pkg.Types.Scope()
	for _, name := range scope.Names() {
		obj := scope.Lookup(name)
		if obj == nil || !obj.Exported() {
			continue
		}
		pos := pkg.Fset.Position(obj.Pos())
		if strings.HasSuffix(pos.Filename, "_test.go") || isGeneratedFileInPkg(pkg, pos.Filename) {
			continue
		}
		if leakedPkg, ok := findEncapsulatedTypeLeak(obj.Type(), dm.Encapsulates, modPrefix); ok {
			out = append(out, Finding{
				Rule: "deep-signature-leak", Dimension: DimSeams, Package: pkg.PkgPath,
				File:    RelPath(absRoot, pos.Filename),
				Line:    pos.Line,
				Message: fmt.Sprintf("exported %s leaks encapsulated package %q in its public signature", name, leakedPkg),
				Fix:     fmt.Sprintf("Wrap or alias %s behind a %s-owned opaque type so callers never import %q.", leakedPkg, dm.Path, leakedPkg),
			})
		}
	}
	return out
}

func findEncapsulatedTypeLeak(t types.Type, encapsulates []string, modPrefix string) (string, bool) {
	seen := make(map[types.Type]bool)
	var walk func(cur types.Type) (string, bool)
	walk = func(cur types.Type) (string, bool) {
		if cur == nil || seen[cur] {
			return "", false
		}
		seen[cur] = true
		switch tt := cur.(type) {
		case *types.Named:
			if leak, ok := checkNamedPkgEncapsulated(tt.Obj(), encapsulates, modPrefix); ok {
				return leak, true
			}
			for m := range tt.Methods() {
				if m.Exported() {
					if leak, ok := walk(m.Type()); ok {
						return leak, true
					}
				}
			}
			if st, ok := tt.Underlying().(*types.Struct); ok {
				for f := range st.Fields() {
					if f.Exported() {
						if leak, ok := walk(f.Type()); ok {
							return leak, true
						}
					}
				}
			}
		case *types.Pointer:
			return walk(tt.Elem())
		case *types.Slice:
			return walk(tt.Elem())
		case *types.Array:
			return walk(tt.Elem())
		case *types.Map:
			if leak, ok := walk(tt.Key()); ok {
				return leak, true
			}
			return walk(tt.Elem())
		case *types.Chan:
			return walk(tt.Elem())
		case *types.Signature:
			return walkSignatureEncapsulated(tt, walk)
		case *types.Interface:
			for m := range tt.Methods() {
				if m.Exported() {
					if leak, ok := walk(m.Type()); ok {
						return leak, true
					}
				}
			}
		}
		return "", false
	}
	return walk(t)
}

func checkNamedPkgEncapsulated(obj *types.TypeName, encapsulates []string, modPrefix string) (string, bool) {
	if obj == nil || obj.Pkg() == nil {
		return "", false
	}
	full := obj.Pkg().Path()
	rel := RelPkg(full, modPrefix)
	for _, enc := range encapsulates {
		if full == enc || strings.HasPrefix(full, enc+"/") || (rel != "" && IsPkgOrSub(rel, enc)) {
			return enc, true
		}
	}
	return "", false
}

func walkSignatureEncapsulated(sig *types.Signature, walk func(types.Type) (string, bool)) (string, bool) {
	for v := range sig.Params().Variables() {
		if leak, ok := walk(v.Type()); ok {
			return leak, true
		}
	}
	for v := range sig.Results().Variables() {
		if leak, ok := walk(v.Type()); ok {
			return leak, true
		}
	}
	return "", false
}

func collectExternalPackageUses(snap *Snapshot) map[string]map[string]bool {
	used := make(map[string]map[string]bool)
	for _, pkg := range snap.Packages {
		if pkg.TypesInfo == nil {
			continue
		}
		fromRel := RelPkg(pkg.PkgPath, snap.ModulePrefix)
		for _, obj := range pkg.TypesInfo.Uses {
			if obj == nil || obj.Pkg() == nil || !obj.Exported() || obj.Parent() != obj.Pkg().Scope() {
				continue
			}
			toRel := RelPkg(obj.Pkg().Path(), snap.ModulePrefix)
			if toRel == "" || toRel == fromRel {
				continue
			}
			if used[toRel] == nil {
				used[toRel] = make(map[string]bool)
			}
			used[toRel][obj.Name()] = true
		}
	}
	return used
}

type exportedDeclPos struct {
	name string
	line int
}

func collectTopLevelExportedDecls(fset *token.FileSet, f *ast.File) []exportedDeclPos {
	var out []exportedDeclPos
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil && d.Name.IsExported() {
				out = append(out, exportedDeclPos{name: d.Name.Name, line: fset.Position(d.Name.Pos()).Line})
			}
		case *ast.GenDecl:
			if d.Tok != token.IMPORT {
				out = appendGenDeclExported(out, fset, d)
			}
		}
	}
	return out
}

func appendGenDeclExported(out []exportedDeclPos, fset *token.FileSet, gd *ast.GenDecl) []exportedDeclPos {
	for _, sp := range gd.Specs {
		switch s := sp.(type) {
		case *ast.TypeSpec:
			if s.Name.IsExported() {
				out = append(out, exportedDeclPos{name: s.Name.Name, line: fset.Position(s.Name.Pos()).Line})
			}
		case *ast.ValueSpec:
			for _, id := range s.Names {
				if id.IsExported() {
					out = append(out, exportedDeclPos{name: id.Name, line: fset.Position(id.Pos()).Line})
				}
			}
		}
	}
	return out
}
