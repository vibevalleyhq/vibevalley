package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

// Violation represents a single static governance failure.
type Violation struct {
	Rule    string `json:"rule"`
	Package string `json:"package,omitempty"`
	File    string `json:"file,omitempty"`
	Line    int    `json:"line,omitempty"`
	Message string `json:"message"`
	Fix     string `json:"fix,omitempty"`
}

func (v Violation) String() string {
	loc := v.Package
	if v.File != "" {
		if v.Line > 0 {
			loc = fmt.Sprintf("%s:%d", v.File, v.Line)
		} else {
			loc = v.File
		}
	}
	if v.Fix != "" {
		return fmt.Sprintf("[%s] %s: %s (fix: %s)", v.Rule, loc, v.Message, v.Fix)
	}
	return fmt.Sprintf("[%s] %s: %s", v.Rule, loc, v.Message)
}

// GuardReport summarizes a ward guard run.
type GuardReport struct {
	PackagesScanned int         `json:"packagesScanned"`
	FilesScanned    int         `json:"filesScanned"`
	Violations      []Violation `json:"violations"`
}

// RunGuard executes all Go static governance rules against patterns under root.
func RunGuard(root string, patterns []string, cfg GuardConfig) (GuardReport, error) {
	absRoot, resolvedPatterns, pkgs, err := LoadWardPackages(root, patterns)
	if err != nil {
		return GuardReport{}, err
	}
	return RunGuardWithPackages(absRoot, resolvedPatterns, pkgs, cfg)
}

// RunGuardWithPackages executes all Go static governance rules against a preloaded package graph.
func RunGuardWithPackages(absRoot string, resolvedPatterns []string, pkgs []*packages.Package, cfg GuardConfig) (GuardReport, error) {
	var report GuardReport
	loadedFiles := make(map[string]bool, len(pkgs)*4)

	for _, pkg := range pkgs {
		if pkg.Module != nil && pkg.Module.Path != "" && cfg.ModulePrefix == "" {
			cfg.ModulePrefix = pkg.Module.Path
		}
		// Detect module path automatically if running in synthetic test modules.
		modPrefix := cfg.ModulePrefix
		if pkg.Module != nil && pkg.Module.Path != "" {
			modPrefix = pkg.Module.Path
		}
		for _, f := range pkg.CompiledGoFiles {
			loadedFiles[f] = true
		}

		report.PackagesScanned++
		for _, perr := range pkg.Errors {
			report.Violations = append(report.Violations, Violation{
				Rule:    "compile-error",
				Package: pkg.PkgPath,
				Message: perr.Msg,
			})
		}

		checkZeroCGO(pkg, absRoot, &report)
		checkPackageImports(pkg, modPrefix, cfg, &report)
		checkPackageAST(pkg, absRoot, modPrefix, &report)
		checkDesktopUIAST(pkg, absRoot, modPrefix, &report)
	}

	// Always run disk scan for build-tagged files so zero-CGO and purego bulkhead rules hold even on files excluded by default build tags.
	if err := scanDiskBuildTaggedFiles(absRoot, resolvedPatterns, &report); err != nil {
		return report, err
	}
	if err := scanDiskBuildTaggedPurego(absRoot, resolvedPatterns, loadedFiles, &report); err != nil {
		return report, err
	}
	if err := scanLeakedMyGoTesters(absRoot, resolvedPatterns, &report); err != nil {
		return report, err
	}
	scanLocaleGlyphViolations(absRoot, &report)

	slices.SortFunc(report.Violations, func(a, b Violation) int {
		if a.Rule != b.Rule {
			return strings.Compare(a.Rule, b.Rule)
		}
		if a.File != b.File {
			return strings.Compare(a.File, b.File)
		}
		if a.Line != b.Line {
			return a.Line - b.Line
		}
		return strings.Compare(a.Message, b.Message)
	})

	return report, nil
}

func filterExistingPatterns(root string, patterns []string) []string {
	var out []string
	for _, p := range patterns {
		if p == "./..." || p == "." {
			out = append(out, p)
			continue
		}
		clean := strings.TrimPrefix(p, "./")
		clean = strings.TrimSuffix(clean, "/...")
		clean = strings.TrimSuffix(clean, "...")
		if clean == "" {
			out = append(out, p)
			continue
		}
		if info, err := os.Stat(filepath.Join(root, clean)); err == nil && info.IsDir() {
			out = append(out, p)
		}
	}
	return out
}

func relPath(root, file string) string {
	rel, err := filepath.Rel(root, file)
	if err != nil {
		return filepath.ToSlash(file)
	}
	return filepath.ToSlash(rel)
}

func relPkg(pkgPath, modPrefix string) string {
	if modPrefix == "" {
		return pkgPath
	}
	if pkgPath == modPrefix {
		return ""
	}
	return strings.TrimPrefix(pkgPath, modPrefix+"/")
}

func checkZeroCGO(pkg *packages.Package, root string, report *GuardReport) {
	for _, f := range pkg.GoFiles {
		if strings.HasSuffix(f, "_cgo_gotypes.go") {
			report.Violations = append(report.Violations, Violation{
				Rule:    "zero-cgo",
				Package: pkg.PkgPath,
				File:    relPath(root, f),
				Message: "CGO generated file detected",
				Fix:     "Use pure-Go implementations or github.com/ebitengine/purego with CGO_ENABLED=0.",
			})
		}
	}
	if _, hasC := pkg.Imports["C"]; hasC {
		report.Violations = append(report.Violations, Violation{
			Rule:    "zero-cgo",
			Package: pkg.PkgPath,
			Message: `package imports "C" (CGO is forbidden)`,
			Fix:     "Replace CGo bindings with pure Go or github.com/ebitengine/purego.",
		})
	}
	// Check transitive dependencies for CGO (import "C" or _cgo_gotypes.go) in non-stdlib deps.
	visited := make(map[string]bool)
	var walkDeps func(p *packages.Package)
	walkDeps = func(p *packages.Package) {
		if p == nil || visited[p.PkgPath] {
			return
		}
		visited[p.PkgPath] = true
		for impPath, dep := range p.Imports {
			if impPath == "C" && isThirdPartyPkg(p.PkgPath) {
				report.Violations = append(report.Violations, Violation{
					Rule:    "zero-cgo",
					Package: pkg.PkgPath,
					Message: fmt.Sprintf("transitively depends on CGO package %q", p.PkgPath),
					Fix:     "Replace the CGO third-party dependency with a pure-Go alternative.",
				})
				return
			}
			walkDeps(dep)
		}
	}
	walkDeps(pkg)
}

func isThirdPartyPkg(pkgPath string) bool {
	if pkgPath == "" || pkgPath == "C" {
		return false
	}
	first, _, _ := strings.Cut(pkgPath, "/")
	return strings.Contains(first, ".")
}

func checkPackageImports(pkg *packages.Package, modPrefix string, cfg GuardConfig, report *GuardReport) {
	rp := relPkg(pkg.PkgPath, modPrefix)
	for imp := range pkg.Imports {
		checkBannedImport(pkg.PkgPath, imp, cfg.BannedImports, report)
		impRel := relPkg(imp, modPrefix)
		isLocal := modPrefix != "" && strings.HasPrefix(imp, modPrefix+"/")

		checkRing0PkgImports(pkg.PkgPath, rp, imp, impRel, isLocal, report)
		checkStoreEncapsulationImport(pkg.PkgPath, rp, impRel, isLocal, report)
		checkL0PureImports(pkg.PkgPath, rp, imp, impRel, isLocal, report)
		checkGUIPackageImports(pkg, rp, imp, impRel, isLocal, report)
		checkL1DomainImports(pkg.PkgPath, rp, impRel, isLocal, report)
		checkStoreAndClientImports(pkg.PkgPath, rp, imp, impRel, isLocal, report)
		checkServerSvcIsolation(pkg.PkgPath, rp, impRel, isLocal, report)
		checkL1EnvImports(pkg.PkgPath, rp, impRel, isLocal, report)
	}
}

func checkBannedImport(pkgPath, imp string, bannedList []string, report *GuardReport) {
	for _, banned := range bannedList {
		if imp == banned || strings.HasPrefix(imp, banned+"/") {
			report.Violations = append(report.Violations, Violation{
				Rule:    "banned-dep",
				Package: pkgPath,
				Message: fmt.Sprintf("imports banned dependency %q", imp),
				Fix:     "Use VibeValley's approved stdlib or kit/* abstraction instead.",
			})
		}
	}
}

func checkRing0PkgImports(pkgPath, rp, imp, impRel string, isLocal bool, report *GuardReport) {
	if isPkgOrSub(rp, "pkg") && isLocal && !isPkgOrSub(impRel, "pkg") {
		report.Violations = append(report.Violations, Violation{
			Rule:    "layer-dag",
			Package: pkgPath,
			Message: fmt.Sprintf("Ring 0 pkg package %q must not import product package %q", rp, impRel),
			Fix:     "Keep pkg/* domain-agnostic with zero dependencies on internal/*, gui/*, or cmd/*.",
		})
	}
	if (isPkgOrSub(rp, "pkg/cache") || isPkgOrSub(rp, "pkg/audio")) && isForbiddenPureLeafImport(imp, impRel, isLocal) {
		report.Violations = append(report.Violations, Violation{
			Rule:    "layer-dag",
			Package: pkgPath,
			Message: fmt.Sprintf("pure leaf package %q must not import %q", rp, imp),
			Fix:     "Keep leaf pkg packages pure sync with zero runtime/HTTP/DB dependencies.",
		})
	}
	if isPkgOrSub(rp, "pkg/core") && isForbiddenPkgCoreImport(imp, impRel, isLocal) {
		report.Violations = append(report.Violations, Violation{
			Rule:    "layer-dag",
			Package: pkgPath,
			Message: fmt.Sprintf("pkg/core must not import %q", imp),
			Fix:     "Keep pkg/core below telemetry, net, and db layers.",
		})
	}
}

func isForbiddenPureLeafImport(imp, impRel string, isLocal bool) bool {
	if imp == "net/http" || imp == "database/sql" {
		return true
	}
	return isLocal && isAnyPkgOrSub(impRel, "pkg/core", "pkg/db", "pkg/net")
}

func isForbiddenPkgCoreImport(imp, impRel string, isLocal bool) bool {
	if imp == "net/http" || imp == "database/sql" {
		return true
	}
	return isLocal && isAnyPkgOrSub(impRel, "pkg/telemetry", "pkg/db", "pkg/net")
}

func checkStoreEncapsulationImport(pkgPath, rp, impRel string, isLocal bool, report *GuardReport) {
	if !isLocal || !isAnyPkgOrSub(impRel, "internal/store/sqlite", "internal/store/postgres") {
		return
	}
	if isAnyPkgOrSub(rp, "internal/store/sqlite", "internal/store/postgres") {
		return
	}
	if rp == "internal/store" || (isPkgOrSub(rp, "internal/store/client") && isPkgOrSub(impRel, "internal/store/sqlite/client")) {
		return
	}
	report.Violations = append(report.Violations, Violation{
		Rule:    "pkg-db-encapsulation",
		Package: pkgPath,
		Message: fmt.Sprintf("package %q must not import %q directly", rp, impRel),
		Fix:     "Access SQL persistence through internal/store (server) or internal/store/client (desktop state.db).",
	})
}

func checkL0PureImports(pkgPath, rp, imp, impRel string, isLocal bool, report *GuardReport) {
	if !isAnyPkgOrSub(rp, "internal/protocol", "internal/game", "internal/core") {
		return
	}
	if isForbiddenL0PureImport(imp, impRel, isLocal) {
		report.Violations = append(report.Violations, Violation{
			Rule:    "core-purity",
			Package: pkgPath,
			Message: fmt.Sprintf("L0 pure package %q must not import %q", rp, imp),
			Fix:     "Keep internal/protocol, internal/game, and internal/core pure deterministic with zero IO/SQL/HTTP/higher layers.",
		})
	}
	if isPkgOrSub(rp, "internal/protocol") && isLocal && isAnyPkgOrSub(impRel, "internal/core", "internal/game") {
		report.Violations = append(report.Violations, Violation{
			Rule:    "layer-dag",
			Package: pkgPath,
			Message: fmt.Sprintf("internal/protocol must not import %q", impRel),
			Fix:     "Keep internal/protocol as a pure data leaf below internal/game and internal/core.",
		})
	}
	if isPkgOrSub(rp, "internal/game") && isLocal && isPkgOrSub(impRel, "internal/core") {
		report.Violations = append(report.Violations, Violation{
			Rule:    "layer-dag",
			Package: pkgPath,
			Message: fmt.Sprintf("internal/game must not import internal/core (%q)", impRel),
			Fix:     "Keep internal/game as a pure deterministic leaf below internal/core.",
		})
	}
}

func isForbiddenL0PureImport(imp, impRel string, isLocal bool) bool {
	if imp == "net/http" || imp == "database/sql" || imp == "os/exec" {
		return true
	}
	return isLocal && isAnyPkgOrSub(impRel,
		"pkg/db", "pkg/net", "internal/store", "internal/server",
		"internal/note", "internal/media", "internal/agent", "internal/client", "internal/cli",
	)
}

func checkL1DomainImports(pkgPath, rp, impRel string, isLocal bool, report *GuardReport) {
	if !isLocal {
		return
	}
	l1Domains := []string{"internal/note", "internal/media", "internal/agent"}
	for _, l1 := range l1Domains {
		if !isPkgOrSub(rp, l1) {
			continue
		}
		if isAnyPkgOrSub(impRel, "internal/store", "internal/server") {
			report.Violations = append(report.Violations, Violation{
				Rule:    "layer-dag",
				Package: pkgPath,
				Message: fmt.Sprintf("L1 domain %q must not import %q", rp, impRel),
				Fix:     "Keep L1 domain packages isolated from store and server.",
			})
		}
		for _, sibling := range l1Domains {
			if sibling != l1 && isPkgOrSub(impRel, sibling) {
				report.Violations = append(report.Violations, Violation{
					Rule:    "layer-dag",
					Package: pkgPath,
					Message: fmt.Sprintf("L1 domain %q must not import sibling domain %q", rp, impRel),
					Fix:     "Coordinate sibling L1 domains from L3/L4 server orchestration instead.",
				})
			}
		}
	}
}

func checkStoreAndClientImports(pkgPath, rp, imp, impRel string, isLocal bool, report *GuardReport) {
	if !isLocal {
		return
	}
	if isPkgOrSub(rp, "internal/store") && isAnyPkgOrSub(impRel, "internal/server", "internal/agent", "internal/media") {
		report.Violations = append(report.Violations, Violation{
			Rule:    "layer-dag",
			Package: pkgPath,
			Message: fmt.Sprintf("L2 internal/store must not import %q", impRel),
			Fix:     "Keep internal/store strictly below internal/server and isolated from internal/{agent,media}.",
		})
	}
	if isAnyPkgOrSub(rp, "internal/cli", "internal/client") && isPkgOrSub(impRel, "internal/store") {
		report.Violations = append(report.Violations, Violation{
			Rule:    "layer-dag",
			Package: pkgPath,
			Message: fmt.Sprintf("%q must not import internal/store", rp),
			Fix:     "Clients talk to server via protocol/transport, never directly to internal/store.",
		})
	}
	if isPkgOrSub(rp, "internal/client") && isAnyPkgOrSub(impRel, "internal/server", "internal/store", "internal/cli", "pkg/oar", "pkg/db") {
		report.Violations = append(report.Violations, Violation{
			Rule:    "layer-dag",
			Package: pkgPath,
			Message: fmt.Sprintf("cross-platform client package %q must not import desktop/server-only package %q", rp, imp),
			Fix:     "Keep internal/client free of desktop/server/PTY/DB dependencies.",
		})
	}
}

func checkL1EnvImports(pkgPath, rp, impRel string, isLocal bool, report *GuardReport) {
	if !isLocal || !isPkgOrSub(rp, "internal/env") {
		return
	}
	if isAnyPkgOrSub(impRel,
		"internal/store", "internal/server", "internal/client", "internal/cli",
		"internal/note", "internal/media", "internal/agent", "internal/game",
	) {
		report.Violations = append(report.Violations, Violation{
			Rule:    "layer-dag",
			Package: pkgPath,
			Message: fmt.Sprintf("L1 support package %q must not import %q", rp, impRel),
			Fix:     "Keep internal/env as a low-level home/channel leaf below domains, store, server, and clients.",
		})
	}
}

func isAnyPkgOrSub(pkg string, prefixes ...string) bool {
	for _, prefix := range prefixes {
		if isPkgOrSub(pkg, prefix) {
			return true
		}
	}
	return false
}

func isPkgOrSub(pkg, prefix string) bool {
	return pkg == prefix || strings.HasPrefix(pkg, prefix+"/")
}

func checkPackageAST(pkg *packages.Package, root, modPrefix string, report *GuardReport) {
	rp := relPkg(pkg.PkgPath, modPrefix)
	isDomainOrKit := strings.HasPrefix(rp, "internal/") || strings.HasPrefix(rp, "pkg/")
	isL0Pure := isAnyPkgOrSub(rp, "internal/protocol", "internal/game", "internal/core")
	isCLI := isAnyPkgOrSub(rp, "cmd", "internal/cli")

	for _, file := range pkg.Syntax {
		filePath := pkg.Fset.Position(file.Package).Filename
		if strings.HasSuffix(filePath, "_test.go") {
			continue
		}
		report.FilesScanned++
		rel := relPath(root, filePath)
		allowLines := parseAllowComments(pkg.Fset, file)
		checkUnknownAllowTags(pkg.PkgPath, rel, allowLines, report)
		checkRetiredUIPathComments(pkg, file, rp, rel, report)
		importAliases := collectFileImportAliases(pkg, file, rel, report)
		checkSSOTInvariants(pkg, file, rp, rel, importAliases, allowLines, report)
		checkPuregoBulkhead(pkg, file, rp, rel, importAliases, report)

		ast.Inspect(file, func(n ast.Node) bool {
			if n == nil {
				return false
			}
			checkPackageASTNode(pkg, n, rel, isDomainOrKit, isL0Pure, isCLI, importAliases, allowLines, report)
			return true
		})
	}
}

func checkUnknownAllowTags(pkgPath, rel string, allowLines allowSet, report *GuardReport) {
	for line, tags := range allowLines.byLine {
		for tag := range tags {
			if !isKnownAllowTag(tag) {
				report.Violations = append(report.Violations, Violation{
					Rule:    "unknown-allow-tag",
					Package: pkgPath,
					File:    rel,
					Line:    line,
					Message: fmt.Sprintf("unrecognized //ward:allow tag %q", tag),
					Fix:     "Use a valid ward allow tag (map-any, bare-go, fmt-print, time-now, font-weight, sync-io, off-thread-signal) or remove the stale comment.",
				})
			}
		}
	}
}

func collectFileImportAliases(pkg *packages.Package, file *ast.File, rel string, report *GuardReport) map[string]string {
	importAliases := make(map[string]string, len(file.Imports))
	for _, impSpec := range file.Imports {
		impPath, err := strconv.Unquote(impSpec.Path.Value)
		if err != nil {
			continue
		}
		if impPath == "C" {
			report.Violations = append(report.Violations, Violation{
				Rule:    "zero-cgo",
				Package: pkg.PkgPath,
				File:    rel,
				Line:    pkg.Fset.Position(impSpec.Pos()).Line,
				Message: `import "C" is forbidden`,
				Fix:     "Use pure Go or github.com/ebitengine/purego.",
			})
		}
		alias := filepath.Base(impPath)
		if impSpec.Name != nil {
			alias = impSpec.Name.Name
		}
		importAliases[alias] = impPath
	}
	return importAliases
}

func checkPackageASTNode(
	pkg *packages.Package,
	n ast.Node,
	rel string,
	isDomainOrKit, isL0Pure, isCLI bool,
	importAliases map[string]string,
	allowLines allowSet,
	report *GuardReport,
) {
	switch node := n.(type) {
	case *ast.MapType:
		checkMapStringAnyNode(pkg, node, rel, isDomainOrKit, allowLines, report)
	case *ast.GoStmt:
		checkGoStmtNode(pkg, node, rel, isL0Pure, allowLines, report)
	case *ast.CallExpr:
		if !isCLI {
			checkPackageCallExpr(pkg, node, rel, isL0Pure, importAliases, allowLines, report)
		}
	}
}

func checkMapStringAnyNode(pkg *packages.Package, node *ast.MapType, rel string, isDomainOrKit bool, allowLines allowSet, report *GuardReport) {
	if !isDomainOrKit || !isMapStringAny(node) {
		return
	}
	line := pkg.Fset.Position(node.Pos()).Line
	if allowLines.allows(line, "map-any") {
		return
	}
	report.Violations = append(report.Violations, Violation{
		Rule:    "no-map-any",
		Package: pkg.PkgPath,
		File:    rel,
		Line:    line,
		Message: "map[string]any / map[string]interface{} is forbidden inside internal/ and pkg/ packages",
		Fix:     "Decode once at the boundary into a strongly typed struct.",
	})
}

func checkGoStmtNode(pkg *packages.Package, node *ast.GoStmt, rel string, isL0Pure bool, allowLines allowSet, report *GuardReport) {
	line := pkg.Fset.Position(node.Pos()).Line
	if isL0Pure {
		report.Violations = append(report.Violations, Violation{
			Rule:    "core-purity",
			Package: pkg.PkgPath,
			File:    rel,
			Line:    line,
			Message: "goroutine spawn (`go ...`) is forbidden in pure L0 packages",
			Fix:     "Keep internal/protocol and internal/core synchronous and deterministic.",
		})
		return
	}
	if !allowLines.allows(line, "bare-go") {
		report.Violations = append(report.Violations, Violation{
			Rule:    "no-bare-go",
			Package: pkg.PkgPath,
			File:    rel,
			Line:    line,
			Message: "bare `go` statement bypasses TaskGroup cancellation and panic recovery",
			Fix:     "Use pkg/core.TaskGroup.Go(name, fn) instead.",
		})
	}
}

func checkPackageCallExpr(pkg *packages.Package, node *ast.CallExpr, rel string, isL0Pure bool, importAliases map[string]string, allowLines allowSet, report *GuardReport) {
	sel, ok := node.Fun.(*ast.SelectorExpr)
	if !ok {
		return
	}
	ident, ok := sel.X.(*ast.Ident)
	if !ok {
		return
	}
	impPath := importAliases[ident.Name]
	line := pkg.Fset.Position(node.Pos()).Line
	if isL0Pure {
		checkL0PureCall(pkg, impPath, sel.Sel.Name, rel, line, allowLines, report)
	}
	if (impPath == "fmt" && isFmtPrint(sel.Sel.Name)) || (impPath == "log" && isLogPrint(sel.Sel.Name)) {
		if !allowLines.allows(line, "fmt-print") {
			report.Violations = append(report.Violations, Violation{
				Rule:    "no-bare-print",
				Package: pkg.PkgPath,
				File:    rel,
				Line:    line,
				Message: fmt.Sprintf("bare %s.%s call in library package", impPath, sel.Sel.Name),
				Fix:     "Use structured log/slog via pkg/telemetry instead.",
			})
		}
	}
}

func checkL0PureCall(pkg *packages.Package, impPath, method, rel string, line int, allowLines allowSet, report *GuardReport) {
	if impPath == "time" && method == "Now" && !allowLines.allows(line, "time-now") {
		report.Violations = append(report.Violations, Violation{
			Rule:    "core-purity",
			Package: pkg.PkgPath,
			File:    rel,
			Line:    line,
			Message: "time.Now() is forbidden in pure L0 packages (pass explicit clock/timestamp)",
			Fix:     "Accept now int64 or time.Time as an explicit parameter.",
		})
	}
	if impPath == "os" && isOSFileIO(method) {
		report.Violations = append(report.Violations, Violation{
			Rule:    "core-purity",
			Package: pkg.PkgPath,
			File:    rel,
			Line:    line,
			Message: fmt.Sprintf("os.%s is forbidden in pure L0 packages", method),
			Fix:     "Keep internal/protocol and internal/core free of filesystem I/O.",
		})
	}
}

func isMapStringAny(m *ast.MapType) bool {
	kIdent, ok := m.Key.(*ast.Ident)
	if !ok || kIdent.Name != "string" {
		return false
	}
	switch v := m.Value.(type) {
	case *ast.Ident:
		return v.Name == "any"
	case *ast.InterfaceType:
		return v.Methods == nil || len(v.Methods.List) == 0
	default:
		return false
	}
}

func isFmtPrint(name string) bool {
	return name == "Print" || name == "Println" || name == "Printf"
}

func isOSFileIO(name string) bool {
	switch name {
	case "ReadFile", "WriteFile", "Open", "Create", "OpenFile", "Remove", "RemoveAll", "Mkdir", "MkdirAll":
		return true
	default:
		return false
	}
}

func isLogPrint(name string) bool {
	return name == "Print" || name == "Println" || name == "Printf" ||
		name == "Fatal" || name == "Fatalln" || name == "Fatalf" ||
		name == "Panic" || name == "Panicln" || name == "Panicf"
}

type allowSet struct {
	fileAll map[string]bool
	byLine  map[int]map[string]bool
}

func (a allowSet) allows(line int, tag string) bool {
	if a.fileAll[tag] {
		return true
	}
	if m := a.byLine[line]; m != nil && m[tag] {
		return true
	}
	if m := a.byLine[line-1]; m != nil && m[tag] {
		return true
	}
	return false
}

func parseAllowComments(fset *token.FileSet, file *ast.File) allowSet {
	out := allowSet{
		fileAll: make(map[string]bool),
		byLine:  make(map[int]map[string]bool),
	}
	for _, cg := range file.Comments {
		for _, c := range cg.List {
			text := strings.TrimSpace(strings.TrimPrefix(c.Text, "//"))
			if after, ok := strings.CutPrefix(text, "ward:allow-file "); ok {
				for tag := range strings.FieldsSeq(after) {
					out.fileAll[tag] = true
				}
				continue
			}
			if after, ok := strings.CutPrefix(text, "ward:allow "); ok {
				line := fset.Position(c.Pos()).Line
				if out.byLine[line] == nil {
					out.byLine[line] = make(map[string]bool)
				}
				// Only the first whitespace-delimited token after the directive is the rule tag;
				// any trailing words are human-readable justification prose.
				if fields := strings.Fields(after); len(fields) > 0 {
					out.byLine[line][fields[0]] = true
				}
			}
		}
	}
	return out
}

// scanDiskBuildTaggedFiles walks Go source files under the targeted directories to enforce
// zero-CGO even on files excluded by default build tags.
func scanDiskBuildTaggedFiles(root string, patterns []string, report *GuardReport) error {
	dirs := collectScanDirs(root, patterns)
	seen := make(map[string]struct{})
	fset := token.NewFileSet()

	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				name := d.Name()
				if name == ".git" || name == "target" || name == "node_modules" || name == "vendor" || name == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			if _, ok := seen[path]; ok {
				return nil
			}
			seen[path] = struct{}{}

			f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly|parser.ParseComments)
			if err != nil {
				return nil
			}
			rel := relPath(root, path)

			for _, impSpec := range f.Imports {
				impPath, err := strconv.Unquote(impSpec.Path.Value)
				if err != nil {
					continue
				}
				line := fset.Position(impSpec.Pos()).Line
				if impPath == "C" {
					report.Violations = append(report.Violations, Violation{
						Rule:    "zero-cgo",
						File:    rel,
						Line:    line,
						Message: `import "C" is forbidden (including build-tagged files)`,
						Fix:     "Remove CGo and use pure Go or github.com/ebitengine/purego.",
					})
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func collectScanDirs(root string, patterns []string) []string {
	var dirs []string
	for _, p := range patterns {
		clean := strings.TrimPrefix(p, "./")
		clean = strings.TrimSuffix(clean, "/...")
		clean = strings.TrimSuffix(clean, "...")
		target := root
		if clean != "" && clean != "." {
			target = filepath.Join(root, clean)
		}
		if info, err := os.Stat(target); err == nil && info.IsDir() {
			dirs = append(dirs, target)
		}
	}
	return dirs
}

const puregoImportPath = "github.com/ebitengine/purego"

// checkPuregoBulkhead enforces `no-unguarded-purego-register` across loaded AST files and
// OS-build-tagged disk files: direct purego.RegisterLibFunc calls panic on missing symbols,
// so all symbol binding must go through pkg/nativeabi.Library.{Bind,BindOptional}.
func checkPuregoBulkhead(pkg *packages.Package, file *ast.File, rp, rel string, importAliases map[string]string, report *GuardReport) {
	if isPkgOrSub(rp, "pkg/nativeabi") || isPkgOrSub(rp, "cmd/ward") {
		return
	}
	checkFilePuregoRegisterCalls(pkg.Fset, file, pkg.PkgPath, rel, importAliases, report)
}

func checkFilePuregoRegisterCalls(fset *token.FileSet, file *ast.File, pkgPath, rel string, importAliases map[string]string, report *GuardReport) {
	hasPurego := false
	for _, imp := range importAliases {
		if imp == puregoImportPath {
			hasPurego = true
			break
		}
	}
	if !hasPurego {
		return
	}
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "RegisterLibFunc" {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || importAliases[id.Name] != puregoImportPath {
			return true
		}
		report.Violations = append(report.Violations, Violation{
			Rule:    "no-unguarded-purego-register",
			Package: pkgPath,
			File:    rel,
			Line:    fset.Position(call.Pos()).Line,
			Message: "direct purego.RegisterLibFunc panics when an OS symbol is missing or renamed",
			Fix:     "Use pkg/nativeabi.Open + (*Library).Bind / BindOptional so missing OS symbols degrade gracefully.",
		})
		return true
	})
}

// scanDiskBuildTaggedPurego ensures `no-unguarded-purego-register` holds even on OS-specific files
// (e.g. *_darwin.go on Linux CI or *_linux.go on macOS dev machines) not loaded by default build tags.
func scanDiskBuildTaggedPurego(absRoot string, patterns []string, loadedFiles map[string]bool, report *GuardReport) error {
	dirs := collectScanDirs(absRoot, filterExistingPatterns(absRoot, patterns))
	seen := make(map[string]bool)
	fset := token.NewFileSet()

	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				name := d.Name()
				if name == ".git" || name == "target" || name == "node_modules" || name == "vendor" || name == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			if loadedFiles[path] || seen[path] {
				return nil
			}
			seen[path] = true
			rel := relPath(absRoot, path)
			if strings.HasPrefix(rel, "pkg/nativeabi/") || strings.HasPrefix(rel, "cmd/ward/") {
				return nil
			}
			file, parseErr := parser.ParseFile(fset, path, nil, 0)
			if parseErr != nil {
				return nil
			}
			aliases := make(map[string]string, len(file.Imports))
			for _, impSpec := range file.Imports {
				impPath, uErr := strconv.Unquote(impSpec.Path.Value)
				if uErr != nil {
					continue
				}
				alias := filepath.Base(impPath)
				if impSpec.Name != nil {
					alias = impSpec.Name.Name
				}
				aliases[alias] = impPath
			}
			checkFilePuregoRegisterCalls(fset, file, filepath.ToSlash(filepath.Dir(rel)), rel, aliases, report)
			return nil
		})
		if err != nil {
			return fmt.Errorf("scan build-tagged purego files: %w", err)
		}
	}
	return nil
}

// checkSSOTInvariants enforces repository-wide SSOT boundaries across non-test Go files:
//  1. no-raw-vibevalley-env: forbid os.Getenv/os.LookupEnv("VIBEVALLEY_*"|"DEEPSEEK_*") outside internal/env, pkg/*, and gui/design.
//  2. no-raw-settings-secret: forbid reading protocol.Settings.DeepseekApiKey or ProviderConnection/MediaAccount.ApiKey outside svc/setting and protocol.
//  3. no-assigned-agent-ui: forbid reading or writing protocol.Issue.AssignedAgent inside gui/* and internal/server/svc/* (Owner-only model).
//  4. no-sync-ui-rpc: forbid synchronous Bridge.Call(...) and unbounded CallServer(context.Background(), ...) in migrated UI packages (agents/runtimes) and OnClick closures in gui/components.
func checkSSOTInvariants(pkg *packages.Package, file *ast.File, rp, rel string, importAliases map[string]string, allowLines allowSet, report *GuardReport) {
	if isPkgOrSub(rp, "cmd/ward") {
		return
	}
	checkEnv := !isAnyPkgOrSub(rp, "internal/env", "pkg", "gui/design")
	checkSecret := !isAnyPkgOrSub(rp, "internal/server/svc/setting", "internal/protocol")
	checkAssignedAgent := isAnyPkgOrSub(rp, "gui", "internal/server/svc")
	checkSyncRPC := isAnyPkgOrSub(rp, "gui/pages/agents", "gui/pages/runtimes", "gui/components")

	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.CallExpr:
			if checkSyncRPC {
				checkNoSyncUIRPCCall(pkg, node, rel, allowLines, report)
			}
			if checkEnv {
				checkRawVibeValleyEnvCall(pkg, node, rel, importAliases, allowLines, report)
			}
		case *ast.SelectorExpr:
			if (checkSecret || checkAssignedAgent) && pkg.TypesInfo != nil {
				checkProtocolFieldSSOT(pkg, node, rel, checkSecret, checkAssignedAgent, allowLines, report)
			}
		}
		return true
	})
}

func checkRawVibeValleyEnvCall(pkg *packages.Package, node *ast.CallExpr, rel string, importAliases map[string]string, allowLines allowSet, report *GuardReport) {
	if len(node.Args) != 1 {
		return
	}
	sel, ok := node.Fun.(*ast.SelectorExpr)
	if !ok || (sel.Sel.Name != "Getenv" && sel.Sel.Name != "LookupEnv") {
		return
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || importAliases[id.Name] != "os" {
		return
	}
	lit, ok := node.Args[0].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return
	}
	envName, err := strconv.Unquote(lit.Value)
	if err != nil {
		return
	}
	if !strings.HasPrefix(envName, "VIBEVALLEY_") && !strings.HasPrefix(envName, "DEEPSEEK_") {
		return
	}
	line := pkg.Fset.Position(node.Pos()).Line
	if allowLines.allows(line, "raw-vibevalley-env") {
		return
	}
	report.Violations = append(report.Violations, Violation{
		Rule:    "no-raw-vibevalley-env",
		Package: pkg.PkgPath,
		File:    rel,
		Line:    line,
		Message: fmt.Sprintf("raw os.%s(%q) bypasses internal/env single source of truth", sel.Sel.Name, envName),
		Fix:     "Read VibeValley/DeepSeek env vars via internal/env (env.VarTrimmed, env.VarFlag, env.Var, env.Home, env.DefaultPort).",
	})
}

func checkProtocolFieldSSOT(pkg *packages.Package, node *ast.SelectorExpr, rel string, checkSecret, checkAssignedAgent bool, allowLines allowSet, report *GuardReport) {
	field := node.Sel.Name
	if field != "DeepseekApiKey" && field != "ApiKey" && field != "AssignedAgent" {
		return
	}
	typeName, ok := protocolStructName(pkg.TypesInfo.TypeOf(node.X))
	if !ok {
		return
	}
	line := pkg.Fset.Position(node.Pos()).Line
	if checkSecret && isProtocolSecretField(typeName, field) && !allowLines.allows(line, "raw-settings-secret") {
		report.Violations = append(report.Violations, Violation{
			Rule:    "no-raw-settings-secret",
			Package: pkg.PkgPath,
			File:    rel,
			Line:    line,
			Message: fmt.Sprintf("direct access to protocol.%s.%s bypasses svc/setting capability resolver", typeName, field),
			Fix:     "Resolve credentials and vendor routing through internal/server/svc/setting instead of reading raw Settings secrets.",
		})
	}
	if checkAssignedAgent && typeName == "Issue" && field == "AssignedAgent" && !allowLines.allows(line, "assigned-agent-ui") {
		report.Violations = append(report.Violations, Violation{
			Rule:    "no-assigned-agent-ui",
			Package: pkg.PkgPath,
			File:    rel,
			Line:    line,
			Message: "direct access to protocol.Issue.AssignedAgent violates Owner-only issue ownership",
			Fix:     "Use Issue.Owner for ownership and live Session state for active agent execution.",
		})
	}
}

func protocolStructName(typ types.Type) (string, bool) {
	if typ == nil {
		return "", false
	}
	if ptr, ok := typ.(*types.Pointer); ok {
		typ = ptr.Elem()
	}
	named, ok := typ.(*types.Named)
	if !ok || named.Obj() == nil || named.Obj().Pkg() == nil {
		return "", false
	}
	if !strings.HasSuffix(named.Obj().Pkg().Path(), "/internal/protocol") {
		return "", false
	}
	return named.Obj().Name(), true
}

func isProtocolSecretField(typeName, field string) bool {
	if typeName == "Settings" && field == "DeepseekApiKey" {
		return true
	}
	return (typeName == "ProviderConnection" || typeName == "MediaAccount") && field == "ApiKey"
}

func checkNoSyncUIRPCCall(pkg *packages.Package, call *ast.CallExpr, rel string, allowLines allowSet, report *GuardReport) {
	line := pkg.Fset.Position(call.Pos()).Line
	if allowLines.allows(line, "sync-ui-rpc") {
		return
	}
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Call" && isBridgeType(typeStringOf(pkg, sel.X)) {
		report.Violations = append(report.Violations, Violation{
			Rule:    "no-sync-ui-rpc",
			Package: pkg.PkgPath,
			File:    rel,
			Line:    line,
			Message: "synchronous Bridge.Call blocks the MyGo UI thread",
			Fix:     "Use shell.RequestServer, s.RunServerAction, s.RunBackground with a timeout context, or gui/state.CatalogStore SWR queries.",
		})
		return
	}
	var baseFun ast.Expr = call.Fun
	switch idx := call.Fun.(type) {
	case *ast.IndexExpr:
		baseFun = idx.X
	case *ast.IndexListExpr:
		baseFun = idx.X
	}
	sel, ok := baseFun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "CallServer" || len(call.Args) == 0 {
		return
	}
	argCall, ok := call.Args[0].(*ast.CallExpr)
	if !ok {
		return
	}
	argSel, ok := argCall.Fun.(*ast.SelectorExpr)
	if !ok || (argSel.Sel.Name != "Background" && argSel.Sel.Name != "TODO") {
		return
	}
	report.Violations = append(report.Violations, Violation{
		Rule:    "no-sync-ui-rpc",
		Package: pkg.PkgPath,
		File:    rel,
		Line:    line,
		Message: fmt.Sprintf("unbounded synchronous shell.CallServer(context.%s(), ...) risks freezing the UI thread", argSel.Sel.Name),
		Fix:     "Use shell.RequestServer on UI handlers, or pass a timeout-bounded context inside s.RunBackground.",
	})
}

// checkServerSvcIsolation enforces Design A horizontal isolation:
// L3 single-domain packages under internal/server/svc/<A> must not import
// sibling internal/server/svc/<B> or the legacy internal/server/domains bag.
func checkServerSvcIsolation(pkgPath, rp, impRel string, isLocal bool, report *GuardReport) {
	if !isLocal {
		return
	}
	rest, ok := strings.CutPrefix(rp, "internal/server/svc/")
	if !ok {
		return
	}
	selfSvc, _, _ := strings.Cut(rest, "/")
	if isPkgOrSub(impRel, "internal/server/domains") {
		report.Violations = append(report.Violations, Violation{
			Rule:    "layer-dag",
			Package: pkgPath,
			Message: fmt.Sprintf("L3 service %q must not import legacy %q", rp, impRel),
			Fix:     "Inject narrow store/clock/callback dependencies directly into the service Deps struct.",
		})
		return
	}
	otherRest, ok := strings.CutPrefix(impRel, "internal/server/svc/")
	if !ok {
		return
	}
	otherSvc, _, _ := strings.Cut(otherRest, "/")
	if otherSvc != selfSvc {
		report.Violations = append(report.Violations, Violation{
			Rule:    "layer-dag",
			Package: pkgPath,
			Message: fmt.Sprintf("L3 service %q must not import sibling service %q", rp, impRel),
			Fix:     "Coordinate multiple L3 services from L4 internal/server (projector/orchestration/router).",
		})
	}
}

const mygoUIImportPath = "github.com/egoist/mygo/ui"

// scanLeakedMyGoTesters parses gui/ and tests/ *_test.go files and flags
// myui.NewTester / myui.NewTesterWith calls whose tester is never closed in the
// enclosing test scope. Unclosed testers remain attached to MyGo's process-wide
// signal graph for the rest of the test binary.
func scanLeakedMyGoTesters(absRoot string, patterns []string, report *GuardReport) error {
	roots := leakedTesterScanRoots(absRoot, patterns)
	for _, scanRoot := range roots {
		err := filepath.WalkDir(scanRoot, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				name := d.Name()
				if strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules" || name == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, "_test.go") {
				return nil
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
			if err != nil {
				return nil
			}
			myuiAliases := collectMyGoUIAliases(file)
			if len(myuiAliases) == 0 {
				return nil
			}
			rel := relPath(absRoot, path)
			allowLines := parseAllowComments(fset, file)
			checkFileLeakedTesters(fset, file, rel, myuiAliases, allowLines, report)
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func leakedTesterScanRoots(absRoot string, patterns []string) []string {
	candidates := []string{"gui", "tests"}
	if len(patterns) == 0 {
		return existingDirs(absRoot, candidates)
	}
	seen := make(map[string]bool)
	var out []string
	add := func(dir string) {
		if !seen[dir] {
			if st, err := os.Stat(dir); err == nil && st.IsDir() {
				seen[dir] = true
				out = append(out, dir)
			}
		}
	}
	for _, p := range patterns {
		clean := strings.TrimPrefix(p, "./")
		clean = strings.TrimSuffix(clean, "/...")
		clean = strings.TrimSuffix(clean, "...")
		clean = strings.TrimSuffix(clean, "/")
		if clean == "" || clean == "." {
			for _, c := range candidates {
				add(filepath.Join(absRoot, c))
			}
			continue
		}
		if clean == "gui" || strings.HasPrefix(clean, "gui/") || clean == "tests" || strings.HasPrefix(clean, "tests/") {
			add(filepath.Join(absRoot, filepath.FromSlash(clean)))
		}
	}
	return out
}

func existingDirs(absRoot string, relDirs []string) []string {
	var out []string
	for _, d := range relDirs {
		full := filepath.Join(absRoot, d)
		if st, err := os.Stat(full); err == nil && st.IsDir() {
			out = append(out, full)
		}
	}
	return out
}

func collectMyGoUIAliases(file *ast.File) map[string]bool {
	aliases := make(map[string]bool)
	for _, imp := range file.Imports {
		val, err := strconv.Unquote(imp.Path.Value)
		if err != nil || val != mygoUIImportPath {
			continue
		}
		if imp.Name != nil {
			if imp.Name.Name != "_" && imp.Name.Name != "." {
				aliases[imp.Name.Name] = true
			}
		} else {
			aliases["ui"] = true
		}
	}
	return aliases
}

func checkFileLeakedTesters(fset *token.FileSet, file *ast.File, rel string, myuiAliases map[string]bool, allowLines allowSet, report *GuardReport) {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		// Helper functions that return a tester (or struct wrapping a tester) delegate
		// ownership to their caller; only check functions with no return values
		// (Test*, Benchmark*, Fuzz*, and void helpers).
		if fn.Type.Results != nil && len(fn.Type.Results.List) > 0 {
			continue
		}
		checkScopeLeakedTesters(fset, fn.Body, rel, myuiAliases, allowLines, report)
	}
}

func checkScopeLeakedTesters(fset *token.FileSet, body *ast.BlockStmt, rel string, myuiAliases map[string]bool, allowLines allowSet, report *GuardReport) {
	type createdTester struct {
		name string
		line int
	}
	var created []createdTester
	closedNames := make(map[string]bool)

	// Walk statements in this function body; recurse separately into nested FuncLits
	// so subtests (t.Run(..., func(t *testing.T) { ... })) are checked independently,
	// while still counting x.Close() inside closures (e.g. defer func() { x.Close() }()).
	var walk func(node ast.Node) bool
	walk = func(node ast.Node) bool {
		if node == nil {
			return false
		}
		switch n := node.(type) {
		case *ast.FuncLit:
			if n.Body != nil {
				// Record any outer variable .Close() references inside closures.
				collectCloseCalls(n.Body, closedNames)
				// Also independently check testers created inside this FuncLit if void.
				if n.Type.Results == nil || len(n.Type.Results.List) == 0 {
					checkScopeLeakedTesters(fset, n.Body, rel, myuiAliases, allowLines, report)
				}
			}
			return false
		case *ast.AssignStmt:
			for i, rhs := range n.Rhs {
				if isMyGoNewTesterCall(rhs, myuiAliases) {
					name := ""
					if i < len(n.Lhs) {
						if id, ok := n.Lhs[i].(*ast.Ident); ok {
							name = id.Name
						}
					}
					created = append(created, createdTester{
						name: name,
						line: fset.Position(rhs.Pos()).Line,
					})
				}
			}
		case *ast.ValueSpec:
			for i, val := range n.Values {
				if isMyGoNewTesterCall(val, myuiAliases) {
					name := ""
					if i < len(n.Names) {
						name = n.Names[i].Name
					}
					created = append(created, createdTester{
						name: name,
						line: fset.Position(val.Pos()).Line,
					})
				}
			}
		case *ast.ExprStmt:
			if isMyGoNewTesterCall(n.X, myuiAliases) {
				created = append(created, createdTester{
					name: "",
					line: fset.Position(n.X.Pos()).Line,
				})
			}
		case *ast.SelectorExpr:
			if n.Sel.Name == "Close" {
				if id, ok := n.X.(*ast.Ident); ok {
					closedNames[id.Name] = true
				}
			}
		}
		return true
	}
	ast.Inspect(body, walk)

	for _, ct := range created {
		if ct.name != "" && ct.name != "_" && closedNames[ct.name] {
			continue
		}
		if allowLines.allows(ct.line, "no-leaked-tester") {
			continue
		}
		varName := ct.name
		if varName == "" || varName == "_" {
			varName = "<tester>"
		}
		report.Violations = append(report.Violations, Violation{
			Rule:    "no-leaked-tester",
			File:    rel,
			Line:    ct.line,
			Message: fmt.Sprintf("myui.NewTester assigned to %s is never closed in this test scope", varName),
			Fix:     fmt.Sprintf("add defer %s.Close() or use gui/testkit.NewTester", varName),
		})
	}
}

func collectCloseCalls(body *ast.BlockStmt, closedNames map[string]bool) {
	ast.Inspect(body, func(node ast.Node) bool {
		sel, ok := node.(*ast.SelectorExpr)
		if ok && sel.Sel.Name == "Close" {
			if id, ok := sel.X.(*ast.Ident); ok {
				closedNames[id.Name] = true
			}
		}
		return true
	})
}

func isMyGoNewTesterCall(expr ast.Expr, myuiAliases map[string]bool) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || (sel.Sel.Name != "NewTester" && sel.Sel.Name != "NewTesterWith") {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && myuiAliases[id.Name]
}
