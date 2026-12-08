package main

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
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
	if len(patterns) == 0 {
		patterns = []string{"./kit/...", "./internal/...", "./cmd/..."}
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return GuardReport{}, err
	}

	// Only pass patterns whose base directory exists so partial migrations don't error out.
	resolvedPatterns := filterExistingPatterns(absRoot, patterns)
	var report GuardReport

	if len(resolvedPatterns) > 0 {
		loadCfg := &packages.Config{
			Mode: packages.NeedName |
				packages.NeedFiles |
				packages.NeedCompiledGoFiles |
				packages.NeedImports |
				packages.NeedSyntax |
				packages.NeedTypes |
				packages.NeedTypesInfo |
				packages.NeedModule,
			Dir: absRoot,
			Env: goPackagesEnv(absRoot),
		}
		pkgs, err := packages.Load(loadCfg, resolvedPatterns...)
		if err != nil {
			return report, fmt.Errorf("packages.Load failed: %w", err)
		}

		for _, pkg := range pkgs {
			if pkg.Module != nil && pkg.Module.Path != "" && cfg.ModulePrefix == "" {
				cfg.ModulePrefix = pkg.Module.Path
			}
			// Detect module path automatically if running in synthetic test modules.
			modPrefix := cfg.ModulePrefix
			if pkg.Module != nil && pkg.Module.Path != "" {
				modPrefix = pkg.Module.Path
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
	}

	// Always run disk scan for build-tagged files (e.g. //go:build team) and raw CGO files
	// so rules hold even when building without -tags team.
	if err := scanDiskBuildTaggedFiles(absRoot, resolvedPatterns, cfg, &report); err != nil {
		return report, err
	}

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
		// 1. Banned third-party anti-dependencies.
		for _, banned := range cfg.BannedImports {
			if imp == banned || strings.HasPrefix(imp, banned+"/") {
				report.Violations = append(report.Violations, Violation{
					Rule:    "banned-dep",
					Package: pkg.PkgPath,
					Message: fmt.Sprintf("imports banned dependency %q", imp),
					Fix:     "Use VibeValley's approved stdlib or kit/* abstraction instead.",
				})
			}
		}

		// 2. Kit / Internal DAG rules.
		impRel := relPkg(imp, modPrefix)
		isLocal := modPrefix != "" && strings.HasPrefix(imp, modPrefix+"/")

		if strings.HasPrefix(rp, "kit/") {
			if isLocal && (strings.HasPrefix(impRel, "internal/") || strings.HasPrefix(impRel, "cmd/")) {
				report.Violations = append(report.Violations, Violation{
					Rule:    "layer-dag",
					Package: pkg.PkgPath,
					Message: fmt.Sprintf("Ring 0 kit package %q must not import product package %q", rp, impRel),
					Fix:     "Keep kit/* domain-agnostic with zero dependencies on internal/* or cmd/*.",
				})
			}
		}

		// Pure leaf kits: kit/geom, kit/cache, kit/audio.
		if isPkgOrSub(rp, "kit/geom") || isPkgOrSub(rp, "kit/cache") || isPkgOrSub(rp, "kit/audio") {
			if imp == "net/http" || imp == "database/sql" ||
				(isLocal && (isPkgOrSub(impRel, "kit/core") || isPkgOrSub(impRel, "kit/db") || isPkgOrSub(impRel, "kit/net"))) {
				report.Violations = append(report.Violations, Violation{
					Rule:    "layer-dag",
					Package: pkg.PkgPath,
					Message: fmt.Sprintf("pure leaf kit %q must not import %q", rp, imp),
					Fix:     "Keep leaf kit packages pure sync with zero runtime/HTTP/DB dependencies.",
				})
			}
		}

		// kit/core must stay below telemetry, db, net, http, sql.
		if isPkgOrSub(rp, "kit/core") {
			if imp == "net/http" || imp == "database/sql" ||
				(isLocal && (isPkgOrSub(impRel, "kit/telemetry") || isPkgOrSub(impRel, "kit/db") || isPkgOrSub(impRel, "kit/net"))) {
				report.Violations = append(report.Violations, Violation{
					Rule:    "layer-dag",
					Package: pkg.PkgPath,
					Message: fmt.Sprintf("kit/core must not import %q", imp),
					Fix:     "Keep kit/core below telemetry, net, and db layers.",
				})
			}
		}

		// L0 pure packages: internal/protocol & internal/core.
		if isPkgOrSub(rp, "internal/protocol") || isPkgOrSub(rp, "internal/core") {
			if imp == "net/http" || imp == "database/sql" || imp == "os/exec" ||
				(isLocal && (isPkgOrSub(impRel, "kit/db") || isPkgOrSub(impRel, "kit/net") ||
					isPkgOrSub(impRel, "internal/storesql") || isPkgOrSub(impRel, "internal/server") ||
					isPkgOrSub(impRel, "internal/note") || isPkgOrSub(impRel, "internal/media") ||
					isPkgOrSub(impRel, "internal/agent") || isPkgOrSub(impRel, "internal/desktop") ||
					isPkgOrSub(impRel, "internal/cli"))) {
				report.Violations = append(report.Violations, Violation{
					Rule:    "core-purity",
					Package: pkg.PkgPath,
					Message: fmt.Sprintf("L0 pure package %q must not import %q", rp, imp),
					Fix:     "Keep internal/protocol and internal/core pure deterministic with zero IO/SQL/HTTP/higher layers.",
				})
			}
			if isPkgOrSub(rp, "internal/protocol") && isLocal && isPkgOrSub(impRel, "internal/core") {
				report.Violations = append(report.Violations, Violation{
					Rule:    "layer-dag",
					Package: pkg.PkgPath,
					Message: fmt.Sprintf("internal/protocol must not import internal/core (%q)", impRel),
					Fix:     "Keep internal/protocol as a pure data leaf below internal/core.",
				})
			}
		}

		// L1 domain isolation: internal/{note,media,agent} must not cross-import or import storesql/server.
		for _, l1 := range []string{"internal/note", "internal/media", "internal/agent"} {
			if !isPkgOrSub(rp, l1) || !isLocal {
				continue
			}
			if isPkgOrSub(impRel, "internal/storesql") || isPkgOrSub(impRel, "internal/server") {
				report.Violations = append(report.Violations, Violation{
					Rule:    "layer-dag",
					Package: pkg.PkgPath,
					Message: fmt.Sprintf("L1 domain %q must not import %q", rp, impRel),
					Fix:     "Keep L1 domain packages isolated from storesql and server.",
				})
			}
			for _, sibling := range []string{"internal/note", "internal/media", "internal/agent"} {
				if sibling != l1 && isPkgOrSub(impRel, sibling) {
					report.Violations = append(report.Violations, Violation{
						Rule:    "layer-dag",
						Package: pkg.PkgPath,
						Message: fmt.Sprintf("L1 domain %q must not import sibling domain %q", rp, impRel),
						Fix:     "Coordinate sibling L1 domains from L3/L4 server orchestration instead.",
					})
				}
			}
		}

		// L2 storesql isolation.
		if isPkgOrSub(rp, "internal/storesql") && isLocal {
			if isPkgOrSub(impRel, "internal/server") || isPkgOrSub(impRel, "internal/agent") || isPkgOrSub(impRel, "internal/media") {
				report.Violations = append(report.Violations, Violation{
					Rule:    "layer-dag",
					Package: pkg.PkgPath,
					Message: fmt.Sprintf("L2 internal/storesql must not import %q", impRel),
					Fix:     "Keep internal/storesql strictly below internal/server and isolated from internal/{agent,media}.",
				})
			}
		}

		// Solo desktop & cli must not import server storesql.
		if (isPkgOrSub(rp, "internal/cli") || isPkgOrSub(rp, "internal/desktop")) && isLocal && isPkgOrSub(impRel, "internal/storesql") {
			report.Violations = append(report.Violations, Violation{
				Rule:    "layer-dag",
				Package: pkg.PkgPath,
				Message: fmt.Sprintf("%q must not import internal/storesql", rp),
				Fix:     "Desktop and CLI talk to server via protocol/transport, never directly to storesql.",
			})
		}

		// L1 support packages: internal/{env,rich,workspace} must not import higher server/client/storage layers.
		if isPkgOrSub(rp, "internal/env") && isLocal {
			if isPkgOrSub(impRel, "internal/storesql") || isPkgOrSub(impRel, "internal/server") ||
				isPkgOrSub(impRel, "internal/desktop") || isPkgOrSub(impRel, "internal/cli") ||
				isPkgOrSub(impRel, "internal/note") || isPkgOrSub(impRel, "internal/media") ||
				isPkgOrSub(impRel, "internal/agent") || isPkgOrSub(impRel, "internal/rich") ||
				isPkgOrSub(impRel, "internal/workspace") {
				report.Violations = append(report.Violations, Violation{
					Rule:    "layer-dag",
					Package: pkg.PkgPath,
					Message: fmt.Sprintf("L1 support package %q must not import %q", rp, impRel),
					Fix:     "Keep internal/env as a low-level home/channel leaf below domains, storesql, server, and clients.",
				})
			}
		}
		if (isPkgOrSub(rp, "internal/rich") || isPkgOrSub(rp, "internal/workspace")) && isLocal {
			if isPkgOrSub(impRel, "internal/storesql") || isPkgOrSub(impRel, "internal/server") ||
				isPkgOrSub(impRel, "internal/desktop") || isPkgOrSub(impRel, "internal/cli") {
				report.Violations = append(report.Violations, Violation{
					Rule:    "layer-dag",
					Package: pkg.PkgPath,
					Message: fmt.Sprintf("L1 support package %q must not import %q", rp, impRel),
					Fix:     "Keep internal/rich and internal/workspace isolated from storesql, server, desktop, and cli.",
				})
			}
		}
	}
}

func isPkgOrSub(pkg, prefix string) bool {
	return pkg == prefix || strings.HasPrefix(pkg, prefix+"/")
}

func checkPackageAST(pkg *packages.Package, root, modPrefix string, report *GuardReport) {
	rp := relPkg(pkg.PkgPath, modPrefix)
	isDomainOrKit := strings.HasPrefix(rp, "internal/") || strings.HasPrefix(rp, "kit/")
	isL0Pure := isPkgOrSub(rp, "internal/protocol") || isPkgOrSub(rp, "internal/core")
	isCLI := isPkgOrSub(rp, "cmd") || isPkgOrSub(rp, "internal/cli")

	for _, file := range pkg.Syntax {
		fpos := pkg.Fset.Position(file.Package)
		filePath := fpos.Filename
		if strings.HasSuffix(filePath, "_test.go") {
			continue
		}
		report.FilesScanned++
		rel := relPath(root, filePath)
		allowLines := parseAllowComments(pkg.Fset, file)
		for line, tags := range allowLines.byLine {
			for tag := range tags {
				if !isKnownAllowTag(tag) {
					report.Violations = append(report.Violations, Violation{
						Rule:    "unknown-allow-tag",
						Package: pkg.PkgPath,
						File:    rel,
						Line:    line,
						Message: fmt.Sprintf("unrecognized //ward:allow tag %q", tag),
						Fix:     "Use a valid ward allow tag (map-any, bare-go, fmt-print, time-now, font-weight, sync-io, off-thread-signal) or remove the stale comment.",
					})
				}
			}
		}

		// Map local import aliases to full import paths for fmt/log detection.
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

		ast.Inspect(file, func(n ast.Node) bool {
			if n == nil {
				return false
			}
			switch node := n.(type) {
			case *ast.MapType:
				if isDomainOrKit && isMapStringAny(node) {
					line := pkg.Fset.Position(node.Pos()).Line
					if !allowLines.allows(line, "map-any") {
						report.Violations = append(report.Violations, Violation{
							Rule:    "no-map-any",
							Package: pkg.PkgPath,
							File:    rel,
							Line:    line,
							Message: "map[string]any / map[string]interface{} is forbidden inside internal/ and kit/ packages",
							Fix:     "Decode once at the boundary into a strongly typed struct.",
						})
					}
				}

			case *ast.GoStmt:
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
				} else if !allowLines.allows(line, "bare-go") {
					report.Violations = append(report.Violations, Violation{
						Rule:    "no-bare-go",
						Package: pkg.PkgPath,
						File:    rel,
						Line:    line,
						Message: "bare `go` statement bypasses TaskGroup cancellation and panic recovery",
						Fix:     "Use kit/core.TaskGroup.Go(name, fn) instead.",
					})
				}

			case *ast.CallExpr:
				if isCLI {
					break
				}
				sel, ok := node.Fun.(*ast.SelectorExpr)
				if !ok {
					break
				}
				ident, ok := sel.X.(*ast.Ident)
				if !ok {
					break
				}
				impPath := importAliases[ident.Name]
				if isL0Pure {
					line := pkg.Fset.Position(node.Pos()).Line
					if impPath == "time" && sel.Sel.Name == "Now" && !allowLines.allows(line, "time-now") {
						report.Violations = append(report.Violations, Violation{
							Rule:    "core-purity",
							Package: pkg.PkgPath,
							File:    rel,
							Line:    line,
							Message: "time.Now() is forbidden in pure L0 packages (pass explicit clock/timestamp)",
							Fix:     "Accept now int64 or time.Time as an explicit parameter.",
						})
					}
					if impPath == "os" && isOSFileIO(sel.Sel.Name) {
						report.Violations = append(report.Violations, Violation{
							Rule:    "core-purity",
							Package: pkg.PkgPath,
							File:    rel,
							Line:    line,
							Message: fmt.Sprintf("os.%s is forbidden in pure L0 packages", sel.Sel.Name),
							Fix:     "Keep internal/protocol and internal/core free of filesystem I/O.",
						})
					}
				}
				if (impPath == "fmt" && isFmtPrint(sel.Sel.Name)) || (impPath == "log" && isLogPrint(sel.Sel.Name)) {
					line := pkg.Fset.Position(node.Pos()).Line
					if !allowLines.allows(line, "fmt-print") {
						report.Violations = append(report.Violations, Violation{
							Rule:    "no-bare-print",
							Package: pkg.PkgPath,
							File:    rel,
							Line:    line,
							Message: fmt.Sprintf("bare %s.%s call in library package", impPath, sel.Sel.Name),
							Fix:     "Use structured log/slog via kit/telemetry instead.",
						})
					}
				}
			}
			return true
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

func isKnownAllowTag(tag string) bool {
	switch tag {
	case "map-any", "bare-go", "fmt-print", "time-now", "font-weight", "sync-io", "off-thread-signal", "ui-io", "raw-font-size":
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

// checkDesktopUIAST enforces desktop UI render-thread purity, off-thread signal safety,
// and typography SSOT across internal/desktop/... and kit/ui/... using type-checked ASTs.
func checkDesktopUIAST(pkg *packages.Package, root, modPrefix string, report *GuardReport) {
	rp := relPkg(pkg.PkgPath, modPrefix)
	isDesktop := isPkgOrSub(rp, "internal/desktop")
	isDesktopUI := isPkgOrSub(rp, "internal/desktop/views") || isPkgOrSub(rp, "internal/desktop/shell")
	isKitUI := isPkgOrSub(rp, "kit/ui")
	if !isDesktop && !isKitUI {
		return
	}

	for _, file := range pkg.Syntax {
		filePath := pkg.Fset.Position(file.Package).Filename
		if strings.HasSuffix(filePath, "_test.go") {
			continue
		}
		rel := filepath.ToSlash(relPath(root, filePath))
		allowLines := parseAllowComments(pkg.Fset, file)
		for line, tags := range allowLines.byLine {
			for tag := range tags {
				if !isKnownAllowTag(tag) {
					report.Violations = append(report.Violations, Violation{
						Rule:    "unknown-allow-tag",
						Package: pkg.PkgPath,
						File:    rel,
						Line:    line,
						Message: fmt.Sprintf("unrecognized //ward:allow tag %q", tag),
						Fix:     "Use a valid ward allow tag (map-any, bare-go, fmt-print, time-now, font-weight, sync-io, off-thread-signal) or remove the stale comment.",
					})
				}
			}
		}
		importAliases := make(map[string]string, len(file.Imports))
		for _, impSpec := range file.Imports {
			impPath, err := strconv.Unquote(impSpec.Path.Value)
			if err != nil {
				continue
			}
			alias := filepath.Base(impPath)
			if impSpec.Name != nil {
				alias = impSpec.Name.Name
			}
			importAliases[alias] = impPath
		}

		// 1. Typography SSOT across internal/desktop/... and kit/ui/...
		checkTypographySSOT(pkg, file, rel, importAliases, allowLines, report)

		// 2. Render-body purity in internal/desktop/{views,shell}.
		if isDesktopUI {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				name := fn.Name.Name
				if !strings.HasPrefix(name, "render") && name != "View" {
					continue
				}
				checkRenderBody(pkg, fn.Body, rel, importAliases, allowLines, report)
			}
		}

		// 3. Off-thread UI signal safety in internal/desktop/...
		if isDesktop {
			checkTaskGroupSignalSafety(pkg, file, rel, allowLines, report)
		}

		// 4. Darwin font-smoothing boot invariant.
		if rel == "internal/desktop/platform/appicon_darwin.go" {
			checkDarwinFontSmoothingInit(pkg, file, rel, report)
		}

		// 5. No inline bilingual helpers (.L, .Tr, nfTr) in internal/desktop/...
		if isDesktop {
			checkNoInlineBilingual(pkg, file, rel, allowLines, report)
		}
	}
}

func checkNoInlineBilingual(pkg *packages.Package, file *ast.File, rel string, allowLines allowSet, report *GuardReport) {
	ast.Inspect(file, func(n ast.Node) bool {
		ce, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		line := pkg.Fset.Position(ce.Pos()).Line
		if allowLines.allows(line, "inline-bilingual") {
			return true
		}
		switch fn := ce.Fun.(type) {
		case *ast.Ident:
			if fn.Name == "nfTr" {
				report.Violations = append(report.Violations, Violation{
					Rule:    "no-inline-bilingual",
					Package: pkg.PkgPath,
					File:    rel,
					Line:    line,
					Message: "inline bilingual helper nfTr(...) is forbidden",
					Fix:     "Use generated vibevalley.dev/vibevalley/locales accessors and run 'just i18n-gen'.",
				})
			}
		case *ast.SelectorExpr:
			if (fn.Sel.Name == "L" && len(ce.Args) == 2) || fn.Sel.Name == "Tr" {
				report.Violations = append(report.Violations, Violation{
					Rule:    "no-inline-bilingual",
					Package: pkg.PkgPath,
					File:    rel,
					Line:    line,
					Message: fmt.Sprintf("inline bilingual helper .%s(...) is forbidden", fn.Sel.Name),
					Fix:     "Use generated vibevalley.dev/vibevalley/locales accessors and run 'just i18n-gen'.",
				})
			}
		}
		return true
	})
}

func checkTypographySSOT(pkg *packages.Package, file *ast.File, rel string, importAliases map[string]string, allowLines allowSet, report *GuardReport) {
	isTokensFile := rel == "kit/ui/components/tokens.go"
	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		switch node := n.(type) {
		case *ast.CallExpr:
			sel, ok := node.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			ident, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			impPath := importAliases[ident.Name]
			if !strings.HasSuffix(impPath, "/style") {
				return true
			}
			line := pkg.Fset.Position(node.Pos()).Line
			switch sel.Sel.Name {
			case "Font":
				if !isTokensFile && len(node.Args) > 0 {
					if lit, ok := node.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
						if !allowLines.allows(line, "raw-font") {
							report.Violations = append(report.Violations, Violation{
								Rule:    "ui-typography-ssot",
								Package: pkg.PkgPath,
								File:    rel,
								Line:    line,
								Message: fmt.Sprintf("raw font family literal %s bypasses DefaultTypography", lit.Value),
								Fix:     "Use components.DefaultTypography.Sans / Mono / TerminalMono.",
							})
						}
					}
				}
			case "FontWeight":
				if len(node.Args) > 0 {
					if lit, ok := node.Args[0].(*ast.BasicLit); ok && lit.Kind == token.INT {
						if w, err := strconv.Atoi(lit.Value); err == nil && w >= 700 {
							if !allowLines.allows(line, "font-weight") {
								report.Violations = append(report.Violations, Violation{
									Rule:    "ui-typography-ssot",
									Package: pkg.PkgPath,
									File:    rel,
									Line:    line,
									Message: fmt.Sprintf("style.FontWeight(%d) exceeds desktop chrome cap (600)", w),
									Fix:     "Use 400/500/600 (or annotate //ward:allow font-weight for ANSI terminal bold).",
								})
							}
						}
					}
				}
			}
		case *ast.KeyValueExpr:
			if !isTokensFile {
				return true
			}
			kIdent, ok := node.Key.(*ast.Ident)
			if !ok || kIdent.Name != "Sans" {
				return true
			}
			lit, ok := node.Value.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			val, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			sysIdx := strings.Index(val, "system-ui")
			pfIdx := strings.Index(val, "PingFang SC")
			if sysIdx >= 0 && pfIdx > sysIdx {
				report.Violations = append(report.Violations, Violation{
					Rule:    "ui-typography-ssot",
					Package: pkg.PkgPath,
					File:    rel,
					Line:    pkg.Fset.Position(node.Pos()).Line,
					Message: `DefaultTypography.Sans must not place "PingFang SC" after "system-ui" (overrides macOS .PingFangUITextSC optical UI weights)`,
					Fix:     `Drop explicit "PingFang SC" so CoreText cascades natively from system-ui to .PingFangUITextSC.`,
				})
			}
		}
		return true
	})
}

func checkDarwinFontSmoothingInit(pkg *packages.Package, file *ast.File, rel string, report *GuardReport) {
	found := false
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name.Name != "init" || fn.Body == nil {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "DisableDefaultFontSmoothing" {
				found = true
				return false
			}
			return true
		})
	}
	if !found {
		report.Violations = append(report.Violations, Violation{
			Rule:    "ui-typography-ssot",
			Package: pkg.PkgPath,
			File:    rel,
			Line:    1,
			Message: "appicon_darwin.go must call DisableDefaultFontSmoothing() from init()",
			Fix:     "Invoke DisableDefaultFontSmoothing() inside func init() so AppleFontSmoothing=0 is registered before text.Shared().",
		})
	}
}

// isRenderClosureCall reports whether a call's FuncLit arguments run synchronously during render
// (e.g. Children, Toolbar, Card) rather than as deferred event handlers (OnClick, SegmentedTabs, EmptyState, etc.).
func isRenderClosureCall(name string) bool {
	switch name {
	case "Children", "Toolbar", "Card", "ColumnWell", "PopoverSurface", "Draw":
		return true
	}
	return false
}

func checkRenderBody(pkg *packages.Package, body *ast.BlockStmt, rel string, importAliases map[string]string, allowLines allowSet, report *GuardReport) {
	var walk func(n ast.Node)
	walk = func(n ast.Node) {
		if n == nil {
			return
		}
		ast.Inspect(n, func(cur ast.Node) bool {
			if cur == nil {
				return false
			}
			switch node := cur.(type) {
			case *ast.KeyValueExpr:
				// Any FuncLit stored in a struct field (e.g. Action: func() { ... }) is a deferred callback.
				if _, isFn := node.Value.(*ast.FuncLit); isFn {
					return false
				}
			case *ast.AssignStmt:
				// Local helper closures (e.g. submit := func() { ... }) are only invoked from event handlers;
				// skip descending into assigned FuncLits.
				for _, rhs := range node.Rhs {
					if _, isFn := rhs.(*ast.FuncLit); isFn {
						return false
					}
				}
			case *ast.CallExpr:
				// Inspect direct call for sync I/O or signal writes in render.
				line := pkg.Fset.Position(node.Pos()).Line
				switch fun := node.Fun.(type) {
				case *ast.Ident:
					if fun.Name == "SpawnProjectTerminal" && !allowLines.allows(line, "sync-io-in-render") {
						report.Violations = append(report.Violations, Violation{
							Rule:    "no-sync-io-in-render",
							Package: pkg.PkgPath,
							File:    rel,
							Line:    line,
							Message: "synchronous SpawnProjectTerminal inside UI render function",
							Fix:     "Spawn PTY asynchronously via TaskGroup.Go and wake UI with WakeFromBackground.",
						})
					}
				case *ast.SelectorExpr:
					if id, ok := fun.X.(*ast.Ident); ok {
						impPath := importAliases[id.Name]
						switch {
						case impPath == "os/exec" && (fun.Sel.Name == "Command" || fun.Sel.Name == "CommandContext"):
							if !allowLines.allows(line, "sync-io-in-render") {
								report.Violations = append(report.Violations, Violation{
									Rule:    "no-sync-io-in-render",
									Package: pkg.PkgPath,
									File:    rel,
									Line:    line,
									Message: fmt.Sprintf("synchronous %s.%s inside UI render function", id.Name, fun.Sel.Name),
									Fix:     "Run subprocesses in a background TaskGroup and wake the UI via WakeFromBackground.",
								})
							}
						case impPath == "os" && (fun.Sel.Name == "ReadFile" || fun.Sel.Name == "ReadDir" || fun.Sel.Name == "Stat"):
							if !allowLines.allows(line, "sync-io-in-render") {
								report.Violations = append(report.Violations, Violation{
									Rule:    "no-sync-io-in-render",
									Package: pkg.PkgPath,
									File:    rel,
									Line:    line,
									Message: fmt.Sprintf("synchronous os.%s inside UI render function", fun.Sel.Name),
									Fix:     "Read filesystem state asynchronously off the UI thread.",
								})
							}
						case strings.HasSuffix(impPath, "/kit/vfs") && fun.Sel.Name == "Walk":
							if !allowLines.allows(line, "sync-io-in-render") {
								report.Violations = append(report.Violations, Violation{
									Rule:    "no-sync-io-in-render",
									Package: pkg.PkgPath,
									File:    rel,
									Line:    line,
									Message: "synchronous vfs.Walk inside UI render function",
									Fix:     "Walk directories asynchronously off the UI thread.",
								})
							}
						}
					}

					recvType := typeStringOf(pkg, fun.X)
					if fun.Sel.Name == "Call" && isBridgeType(recvType) {
						if !allowLines.allows(line, "sync-io-in-render") {
							report.Violations = append(report.Violations, Violation{
								Rule:    "no-sync-io-in-render",
								Package: pkg.PkgPath,
								File:    rel,
								Line:    line,
								Message: "synchronous Bridge.Call inside UI render function",
								Fix:     "Trigger RPCs from a TaskGroup or event handler and wake the UI with WakeFromBackground.",
							})
						}
					}
					if isSignalWriteCall(recvType, fun.Sel.Name) {
						if !allowLines.allows(line, "signal-write-in-render") {
							report.Violations = append(report.Violations, Violation{
								Rule:    "no-signal-write-in-render",
								Package: pkg.PkgPath,
								File:    rel,
								Line:    line,
								Message: fmt.Sprintf("UI signal/bump mutation (.%s) inside render function", fun.Sel.Name),
								Fix:     "Move signal writes into event handlers (OnClick/OnChange) or Host.Update.",
							})
						}
					}
				}

				// For calls taking FuncLit arguments, only descend into synchronous render-slot closures
				// (Children, Toolbar, Card, etc.) and immediately-invoked FuncLits; skip deferred event callbacks.
				callName := ""
				switch fun := node.Fun.(type) {
				case *ast.SelectorExpr:
					callName = fun.Sel.Name
				case *ast.Ident:
					callName = fun.Name
				case *ast.FuncLit:
					return true // immediately invoked func(){}() runs synchronously
				}
				if !isRenderClosureCall(callName) {
					hasFnArg := false
					for _, arg := range node.Args {
						if _, isFn := arg.(*ast.FuncLit); isFn {
							hasFnArg = true
							break
						}
					}
					if hasFnArg {
						if sel, ok := node.Fun.(*ast.SelectorExpr); ok {
							walk(sel.X)
						}
						for _, arg := range node.Args {
							if _, isFn := arg.(*ast.FuncLit); isFn {
								continue
							}
							walk(arg)
						}
						return false
					}
				}
			}
			return true
		})
	}
	walk(body)
}

func checkTaskGroupSignalSafety(pkg *packages.Package, file *ast.File, rel string, allowLines allowSet, report *GuardReport) {
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Go" || len(call.Args) < 2 {
			return true
		}
		if !isTaskGroupType(typeStringOf(pkg, sel.X)) {
			return true
		}
		fnLit, ok := call.Args[1].(*ast.FuncLit)
		if !ok || fnLit.Body == nil {
			return true
		}
		// Walk the goroutine body, skipping UI-thread trampolines (Host.Update(func() { ... })).
		ast.Inspect(fnLit.Body, func(inner ast.Node) bool {
			icall, ok := inner.(*ast.CallExpr)
			if !ok {
				return true
			}
			isel, ok := icall.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			recvType := typeStringOf(pkg, isel.X)
			if isel.Sel.Name == "Update" && isHostType(recvType) {
				return false
			}
			if isSignalWriteCall(recvType, isel.Sel.Name) {
				line := pkg.Fset.Position(icall.Pos()).Line
				if !allowLines.allows(line, "signal-in-goroutine") {
					report.Violations = append(report.Violations, Violation{
						Rule:    "no-ui-signal-in-goroutine",
						Package: pkg.PkgPath,
						File:    rel,
						Line:    line,
						Message: fmt.Sprintf("off-thread UI signal/bump mutation (.%s) inside TaskGroup.Go", isel.Sel.Name),
						Fix:     "Use s.WakeFromBackground() or s.Host.Update(func() { ... }) to marshal onto the UI thread.",
					})
				}
			}
			return true
		})
		return true
	})
}

func typeStringOf(pkg *packages.Package, expr ast.Expr) string {
	if pkg == nil || pkg.TypesInfo == nil || expr == nil {
		return ""
	}
	t := pkg.TypesInfo.TypeOf(expr)
	if t == nil {
		return ""
	}
	return t.String()
}

func isBridgeType(t string) bool {
	return strings.HasSuffix(t, "/bridge.Bridge") || strings.HasSuffix(t, ".Bridge")
}

func isTaskGroupType(t string) bool {
	return strings.HasSuffix(t, "/core.TaskGroup") || strings.HasSuffix(t, ".TaskGroup")
}

func isHostType(t string) bool {
	return strings.HasSuffix(t, "/platform.Host") || strings.HasSuffix(t, ".Host")
}

func isSignalWriteCall(recvType, method string) bool {
	if (method == "Set" || method == "Update") && strings.Contains(recvType, ".Signal[") {
		return true
	}
	if method == "Bump" && (strings.HasSuffix(recvType, "/shell.Shell") || strings.HasSuffix(recvType, ".Shell")) {
		return true
	}
	if method == "bump" && strings.Contains(recvType, "ViewState") {
		return true
	}
	return false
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
// team build-tag isolation and zero-CGO even on files excluded by default build tags.
func scanDiskBuildTaggedFiles(root string, patterns []string, cfg GuardConfig, report *GuardReport) error {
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
			hasTeamTag := fileHasTeamBuildTag(path)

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
				if impPath == "github.com/jackc/pgx" || strings.HasPrefix(impPath, "github.com/jackc/pgx/") {
					if !hasTeamTag {
						report.Violations = append(report.Violations, Violation{
							Rule:    "team-isolation",
							File:    rel,
							Line:    line,
							Message: fmt.Sprintf("PostgreSQL driver %q imported without //go:build team constraint", impPath),
							Fix:     "Add `//go:build team` to isolate PostgreSQL from solo builds.",
						})
					}
					if !isUnderAnyDir(rel, cfg.TeamAllowedDirs) {
						report.Violations = append(report.Violations, Violation{
							Rule:    "team-isolation",
							File:    rel,
							Line:    line,
							Message: fmt.Sprintf("PostgreSQL driver %q imported outside allowed team server directories", impPath),
							Fix:     fmt.Sprintf("Restrict pgx imports to %v.", cfg.TeamAllowedDirs),
						})
					}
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

func isUnderAnyDir(rel string, allowed []string) bool {
	for _, dir := range allowed {
		d := strings.TrimSuffix(filepath.ToSlash(dir), "/")
		if rel == d || strings.HasPrefix(rel, d+"/") {
			return true
		}
	}
	return false
}

func fileHasTeamBuildTag(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "package ") {
			break
		}
		if expr, err := constraint.Parse(line); err == nil {
			// Check whether the constraint requires "team": it must evaluate false when "team" is absent
			// and true when "team" is present (with other common tags allowed).
			withoutTeam := expr.Eval(func(tag string) bool { return tag != "team" })
			withTeam := expr.Eval(func(tag string) bool { return true })
			if withTeam && !withoutTeam {
				return true
			}
		}
	}
	return false
}

// resolveGoToolchainRoot runs `go env GOROOT` in absRoot with stale inherited
// GOROOT/GOTOOLDIR/go-env entries cleared so go.mod's toolchain is resolved cleanly.
func resolveGoToolchainRoot(absRoot string, cleanEnv []string) string {
	probeEnv := append(slices.Clone(cleanEnv), "GOENV=off")
	cmd := exec.Command("go", "env", "GOROOT")
	cmd.Dir = absRoot
	cmd.Env = probeEnv
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	goroot := strings.TrimSpace(string(out))
	if goroot == "" {
		return ""
	}
	binDir := filepath.Join(goroot, "bin")
	if st, serr := os.Stat(binDir); serr != nil || !st.IsDir() {
		return ""
	}
	return goroot
}

// normalizeGoToolchainEnv updates the CLI process environment so x/tools/go/packages
// (which calls exec.LookPath("go") against the process PATH) invokes the exact
// toolchain resolved for root's go.mod rather than a stale goenv shim or GOROOT.
func normalizeGoToolchainEnv(root string) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return
	}
	cleanEnv := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GOROOT=") ||
			strings.HasPrefix(kv, "GOTOOLDIR=") ||
			strings.HasPrefix(kv, "CGO_ENABLED=") {
			continue
		}
		cleanEnv = append(cleanEnv, kv)
	}
	cleanEnv = append(cleanEnv, "CGO_ENABLED=0")

	goroot := resolveGoToolchainRoot(absRoot, cleanEnv)
	if goroot == "" {
		return
	}
	binDir := filepath.Join(goroot, "bin")
	curPath := os.Getenv("PATH")
	prefix := binDir + string(os.PathListSeparator)
	if !strings.HasPrefix(curPath, prefix) && curPath != binDir {
		_ = os.Setenv("PATH", prefix+curPath)
	}
	_ = os.Setenv("GOROOT", goroot)
	_ = os.Unsetenv("GOTOOLDIR")
}

// goPackagesEnv constructs a clean environment for x/tools/go/packages.Load:
// it forces CGO_ENABLED=0 and resolves the matching GOROOT for absRoot's go.mod
// with stale inherited GOROOT/GOTOOLDIR/go-env entries ignored, so standalone
// compiled `ward` binaries work seamlessly under goenv or multi-toolchain hosts.
func goPackagesEnv(absRoot string) []string {
	base := make([]string, 0, len(os.Environ())+3)
	pathIdx := -1
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GOROOT=") ||
			strings.HasPrefix(kv, "GOTOOLDIR=") ||
			strings.HasPrefix(kv, "CGO_ENABLED=") {
			continue
		}
		if strings.HasPrefix(kv, "PATH=") {
			pathIdx = len(base)
		}
		base = append(base, kv)
	}
	base = append(base, "CGO_ENABLED=0")

	if goroot := resolveGoToolchainRoot(absRoot, base); goroot != "" {
		binDir := filepath.Join(goroot, "bin")
		if pathIdx >= 0 {
			oldPath := strings.TrimPrefix(base[pathIdx], "PATH=")
			base[pathIdx] = "PATH=" + binDir + string(os.PathListSeparator) + oldPath
		} else {
			base = append(base, "PATH="+binDir)
		}
		base = append(base, "GOROOT="+goroot)
	}
	return base
}
