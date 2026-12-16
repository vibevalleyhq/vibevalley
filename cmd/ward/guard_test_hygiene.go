package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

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
