package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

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
