package cse

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"strings"
	"unicode"

	"golang.org/x/tools/go/packages"
)

// RegisterNamingRules registers Uber Go Style naming rules into reg.
func registerNamingRulesCore(reg *Registry) {
	reg.Register(
		RuleSpec{ID: "uber-naming", Dimension: DimLexicon, Scope: "all packages (*Impl/I-prefix zero-tolerance) + strict deep module api.go", Description: "Enforces Uber Go Style naming: zero *Impl / IFoo names globally, plus zero package stutter, consistent initialisms, Error/Err* errors, no *Manager, and no Get* memory getters on strict deep modules."},
		RuleSpec{ID: "ratchet/uber-naming", Dimension: DimLexicon, Scope: "cse doctor --strict (legacy packages)", Description: "Ratchets legacy package stutter, mixed-case initialisms, *Manager names, error naming, and Get* getters downward."},
	)
}

var (
	errorIfaceType    = types.Universe.Lookup("error").Type().Underlying().(*types.Interface)
	badInitialismList = []string{
		"Api", "Url", "Uri", "Http", "Json", "Sql", "Html", "Mcp", "Rpc", "Ui", "Ai", "Sse", "Ws", "Uuid", "Id",
	}
)

// CheckUberNaming enforces zero-tolerance Uber Go Style rules and collects legacy naming counts for ratcheting.
func checkUberNamingCore(snap *Snapshot, cfg Config) ([]Finding, UberNamingSummary) {
	var hardFindings []Finding
	byPkg := make(map[string]int)
	seenPkg := make(map[string]bool)

	for _, pkg := range snap.Packages {
		rp := RelPkg(pkg.PkgPath, snap.ModulePrefix)
		if rp == "" || seenPkg[rp] || strings.HasSuffix(rp, ".test") {
			continue
		}
		seenPkg[rp] = true
		dm, isDeep := cfg.FindDeepModule(rp)
		strictAPI := isDeep && dm.StrictFacade
		skipInitialism := IsPkgOrSub(rp, "internal/protocol")

		pkgHard, legacyCnt := inspectPackageUberNaming(snap.AbsRoot, pkg, rp, strictAPI, skipInitialism)
		hardFindings = append(hardFindings, pkgHard...)
		if legacyCnt > 0 {
			byPkg[rp] = legacyCnt
		}
	}
	return hardFindings, UberNamingSummary{TotalByPkg: byPkg}
}

func inspectPackageUberNaming(absRoot string, pkg *packages.Package, rp string, strictAPI, skipInitialism bool) ([]Finding, int) {
	var hard []Finding
	legacy := 0
	pkgBase := filepath.Base(rp)

	for _, f := range pkg.Syntax {
		fn := pkg.Fset.Position(f.Package).Filename
		if strings.HasSuffix(fn, "_test.go") || ast.IsGenerated(f) {
			continue
		}
		rel := RelPath(absRoot, fn)
		isStrictFile := strictAPI && filepath.Base(fn) == "api.go"
		for _, decl := range f.Decls {
			fh, fl := checkDeclUberNaming(pkg, decl, pkgBase, rel, isStrictFile, skipInitialism)
			hard = append(hard, fh...)
			legacy += fl
		}
	}
	return hard, legacy
}

func checkDeclUberNaming(pkg *packages.Package, decl ast.Decl, pkgBase, rel string, strict, skipInitialism bool) ([]Finding, int) {
	switch d := decl.(type) {
	case *ast.GenDecl:
		return checkGenDeclUberNaming(pkg, d, pkgBase, rel, strict, skipInitialism)
	case *ast.FuncDecl:
		return checkFuncDeclUberNaming(pkg, d, pkgBase, rel, strict, skipInitialism)
	}
	return nil, 0
}

func checkGenDeclUberNaming(pkg *packages.Package, gd *ast.GenDecl, pkgBase, rel string, strict, skipInitialism bool) ([]Finding, int) {
	var hard []Finding
	legacy := 0
	for _, sp := range gd.Specs {
		switch s := sp.(type) {
		case *ast.TypeSpec:
			fh, fl := checkTypeSpecUberNaming(pkg, s, pkgBase, rel, strict, skipInitialism)
			hard = append(hard, fh...)
			legacy += fl
		case *ast.ValueSpec:
			if gd.Tok == token.VAR {
				fh, fl := checkErrorVarNaming(pkg, s, rel, strict)
				hard = append(hard, fh...)
				legacy += fl
			}
		}
	}
	return hard, legacy
}

func checkTypeSpecUberNaming(pkg *packages.Package, ts *ast.TypeSpec, pkgBase, rel string, strict, skipInitialism bool) ([]Finding, int) {
	name := ts.Name.Name
	line := pkg.Fset.Position(ts.Name.Pos()).Line
	var hard []Finding
	legacy := 0

	// Global zero-tolerance: *Impl suffix and IFoo interface prefix.
	if strings.HasSuffix(name, "Impl") && len(name) > 4 {
		hard = append(hard, uberFinding(pkg.PkgPath, rel, line,
			fmt.Sprintf("type %q uses forbidden Java-style *Impl suffix", name),
			"Name the concrete type by its role or keep it unexported without Impl suffix."))
	}
	if _, isIface := ts.Type.(*ast.InterfaceType); isIface && isHungarianIfacePrefix(name) {
		hard = append(hard, uberFinding(pkg.PkgPath, rel, line,
			fmt.Sprintf("interface %q uses forbidden Hungarian I-prefix", name),
			"Drop the leading 'I' and name interfaces by capability (e.g. Store, Reader, Port)."))
	}
	if !ts.Name.IsExported() {
		return hard, legacy
	}

	record := func(msg, fix string) {
		if strict {
			hard = append(hard, uberFinding(pkg.PkgPath, rel, line, msg, fix))
		} else {
			legacy++
		}
	}

	if hasPackageStutter(pkgBase, name) {
		record(
			fmt.Sprintf("exported type %s.%s stutters package name %q", pkgBase, name, pkgBase),
			fmt.Sprintf("Drop the redundant %q prefix (e.g. %s.%s).", pkgBase, pkgBase, trimPackageStutter(pkgBase, name)),
		)
	}
	if strings.HasSuffix(name, "Manager") {
		record(
			fmt.Sprintf("exported type %q uses vague *Manager suffix", name),
			"Use a concrete architectural noun (Service, Engine, Store, Pool, Gate, Tracker, History).",
		)
	}
	if !skipInitialism {
		if bad, ok := findBadInitialism(name); ok {
			record(
				fmt.Sprintf("exported type %q has inconsistent initialism %q", name, bad),
				fmt.Sprintf("Use all-caps initialism %q per Uber Go Style Guide.", strings.ToUpper(bad)),
			)
		}
	}
	if implementsErrorType(pkg, ts.Name) && name != "Error" && !strings.HasSuffix(name, "Error") {
		record(
			fmt.Sprintf("exported error type %q must end with Error", name),
			"Name custom error types `Error` or `<Kind>Error` per Uber Go Style Guide.",
		)
	}
	return hard, legacy
}

func checkErrorVarNaming(pkg *packages.Package, vs *ast.ValueSpec, rel string, strict bool) ([]Finding, int) {
	if pkg.TypesInfo == nil {
		return nil, 0
	}
	var hard []Finding
	legacy := 0
	for _, id := range vs.Names {
		if !id.IsExported() {
			continue
		}
		obj := pkg.TypesInfo.Defs[id]
		if obj == nil || !types.Identical(obj.Type(), types.Universe.Lookup("error").Type()) {
			continue
		}
		if !strings.HasPrefix(id.Name, "Err") {
			if strict {
				hard = append(hard, uberFinding(pkg.PkgPath, rel, pkg.Fset.Position(id.Pos()).Line,
					fmt.Sprintf("exported error sentinel var %q must start with Err", id.Name),
					"Prefix exported sentinel errors with Err (e.g. ErrNotFound)."))
			} else {
				legacy++
			}
		}
	}
	return hard, legacy
}

func checkFuncDeclUberNaming(pkg *packages.Package, fn *ast.FuncDecl, pkgBase, rel string, strict, skipInitialism bool) ([]Finding, int) {
	if !fn.Name.IsExported() {
		return nil, 0
	}
	name := fn.Name.Name
	line := pkg.Fset.Position(fn.Name.Pos()).Line
	var hard []Finding
	legacy := 0

	record := func(msg, fix string) {
		if strict {
			hard = append(hard, uberFinding(pkg.PkgPath, rel, line, msg, fix))
		} else {
			legacy++
		}
	}

	if fn.Recv == nil && hasPackageStutter(pkgBase, name) {
		record(
			fmt.Sprintf("exported func %s.%s stutters package name %q", pkgBase, name, pkgBase),
			fmt.Sprintf("Rename to %s.%s.", pkgBase, trimPackageStutter(pkgBase, name)),
		)
	}
	if !skipInitialism {
		if bad, ok := findBadInitialism(name); ok {
			record(
				fmt.Sprintf("exported func %q has inconsistent initialism %q", name, bad),
				fmt.Sprintf("Use all-caps initialism %q per Uber Go Style Guide.", strings.ToUpper(bad)),
			)
		}
	}
	if fn.Recv != nil && isRedundantMemoryGetter(fn) {
		record(
			fmt.Sprintf("getter method %q uses redundant Get prefix", name),
			fmt.Sprintf("Rename to %q per Effective Go / Uber Go Style Guide.", strings.TrimPrefix(name, "Get")),
		)
	}
	return hard, legacy
}

func uberFinding(pkgPath, rel string, line int, msg, fix string) Finding {
	return Finding{
		Rule:      "uber-naming",
		Dimension: DimLexicon,
		Package:   pkgPath,
		File:      rel,
		Line:      line,
		Message:   msg,
		Fix:       fix,
	}
}

func isHungarianIfacePrefix(name string) bool {
	if len(name) < 3 || name[0] != 'I' {
		return false
	}
	return unicode.IsUpper(rune(name[1])) && unicode.IsLower(rune(name[2]))
}

func hasPackageStutter(pkgBase, sym string) bool {
	if len(sym) <= len(pkgBase) || len(pkgBase) < 3 {
		return false
	}
	if !strings.EqualFold(sym[:len(pkgBase)], pkgBase) {
		return false
	}
	return unicode.IsUpper(rune(sym[len(pkgBase)]))
}

func trimPackageStutter(pkgBase, sym string) string {
	if len(sym) <= len(pkgBase) {
		return sym
	}
	return sym[len(pkgBase):]
}

func findBadInitialism(ident string) (string, bool) {
	for _, bad := range badInitialismList {
		idx := 0
		for {
			pos := strings.Index(ident[idx:], bad)
			if pos < 0 {
				break
			}
			start := idx + pos
			end := start + len(bad)
			atBoundaryBefore := start == 0 || !unicode.IsLower(rune(ident[start-1])) || unicode.IsUpper(rune(ident[start]))
			atBoundaryAfter := end == len(ident) || unicode.IsUpper(rune(ident[end])) || ident[end] == '_'
			if atBoundaryBefore && atBoundaryAfter {
				// Avoid false positives on real words ending in "Id" like "Valid", "Grid", "Solid", "Fluid", "Paid", "Said", "Mid", "Lid", "Rid", "Kid", "Hid", "Bid", "Did", "Acid", "Void", "Rapid", "Rigid", "Vivid".
				if bad == "Id" && start > 0 && unicode.IsLower(rune(ident[start-1])) {
					// "Id" must start a CamelCase word (preceding char cannot be part of same word if it's lowercase unless start==0 -> actually CamelCase boundary has lowercase before uppercase 'I', e.g. userId / DailyTaskId! That IS a real CamelCase word "Id"!).
					// In "Valid", 'I' is lowercase ('i'), so strings.Index("Valid", "Id") == -1 already!
					return bad, true
				}
				return bad, true
			}
			idx = start + 1
		}
	}
	return "", false
}

func implementsErrorType(pkg *packages.Package, id *ast.Ident) bool {
	if pkg.TypesInfo == nil {
		return false
	}
	obj := pkg.TypesInfo.Defs[id]
	if obj == nil {
		return false
	}
	t := obj.Type()
	if _, isIface := t.Underlying().(*types.Interface); isIface {
		return false
	}
	return types.Implements(t, errorIfaceType) || types.Implements(types.NewPointer(t), errorIfaceType)
}

func isRedundantMemoryGetter(fn *ast.FuncDecl) bool {
	name := fn.Name.Name
	if len(name) <= 3 || !strings.HasPrefix(name, "Get") || !unicode.IsUpper(rune(name[3])) {
		return false
	}
	if fn.Type.Params != nil && len(fn.Type.Params.List) > 0 {
		return false
	}
	if fn.Type.Results == nil || len(fn.Type.Results.List) != 1 {
		return false
	}
	res := fn.Type.Results.List[0]
	if len(res.Names) > 1 {
		return false
	}
	if id, ok := res.Type.(*ast.Ident); ok && id.Name == "error" {
		return false
	}
	return true
}
