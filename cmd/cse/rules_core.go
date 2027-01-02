package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"

	"vibevalley.dev/vibevalley/pkg/cse"
)

const puregoImportPath = "github.com/ebitengine/purego"

func registerVibeValleyCoreRules(reg *cse.Registry) {
	reg.Register(
		cse.RuleSpec{ID: "pkg-x-purity", Dimension: cse.DimSeams, Scope: "pkg/x/*", Description: "Enforces strict pure stateless global utility invariants on pkg/x/* (zero non-pkg/x local deps, zero package-level var, zero goroutines, zero os.* I/O, zero time.Now())."},
		cse.RuleSpec{ID: "core-purity", Dimension: cse.DimRuntime, Scope: "internal/protocol, internal/game, internal/core", AllowTag: "time-now", Description: "Forbids network/SQL/exec/file I/O, goroutines, and unannotated time.Now() in deterministic L0 packages."},
		cse.RuleSpec{ID: "no-unguarded-purego-register", Dimension: cse.DimRuntime, Scope: "all packages + build-tagged files (except pkg/nativeabi)", Description: "Forbids panicking purego.RegisterLibFunc calls outside pkg/nativeabi safe symbol probing."},
		cse.RuleSpec{ID: "no-map-any", Dimension: cse.DimRuntime, Scope: "pkg/*, internal/*", AllowTag: "map-any", Description: "Forbids map[string]any / map[string]interface{} after boundary decoding."},
		cse.RuleSpec{ID: "no-bare-go", Dimension: cse.DimRuntime, Scope: "pkg/*, internal/*, gui/* (non-L0)", AllowTag: "bare-go", Description: "Requires pkg/core.TaskGroup.Go instead of bare go statements."},
		cse.RuleSpec{ID: "no-bare-print", Dimension: cse.DimRuntime, Scope: "pkg/*, internal/* (non-CLI)", AllowTag: "fmt-print", Description: "Requires structured slog via pkg/telemetry instead of fmt.Print* or log.Print*."},
		cse.RuleSpec{ID: "unknown-allow-tag", Dimension: cse.DimRuntime, Scope: "all non-test Go files", Description: "Rejects unrecognized //cse:allow and //cse:allow-file directives."},
		cse.RuleSpec{ID: "no-svc-memory-shadow", Dimension: cse.DimRuntime, Scope: "internal/server/*", Description: "Forbids retired internal/server/svc/* packages and map[protocol.ProjectId]protocol.Project memory shadow caches."},
		cse.RuleSpec{ID: "no-raw-store-tx", Dimension: cse.DimRuntime, Scope: "internal/store/*, internal/server/*", Description: "Forbids raw RunTx/RunTxRetry/BeginTx calls that bypass WriteTx SliceMask + DomainStamps emission."},
		cse.RuleSpec{ID: "no-raw-vibevalley-env", Dimension: cse.DimRuntime, Scope: "internal/*, gui/*, cmd/* (except internal/env, pkg/*, gui/design)", AllowTag: "raw-vibevalley-env", Description: "Routes VIBEVALLEY_* and DEEPSEEK_* env reads exclusively through internal/env."},
		cse.RuleSpec{ID: "no-raw-settings-secret", Dimension: cse.DimRuntime, Scope: "all packages (except internal/setting, internal/protocol)", AllowTag: "raw-settings-secret", Description: "Forbids reading protocol Settings/Provider/MediaAccount API key fields outside internal/setting."},
		cse.RuleSpec{ID: "no-assigned-agent-ui", Dimension: cse.DimRuntime, Scope: "internal/server/*, domain engines, gui/*", AllowTag: "assigned-agent-ui", Description: "Forbids accessing retired protocol.Issue.AssignedAgent under the Owner-only issue model."},
		cse.RuleSpec{ID: "note-single-writer", Dimension: cse.DimRuntime, Scope: "internal/store", Description: "Forbids retired Issue*BodyNote queries and direct note writes from internal/store/issue*.go."},
		cse.RuleSpec{ID: "no-ignored-repo-put", Dimension: cse.DimRuntime, Scope: "internal/server", AllowTag: "ignored-repo-put", Description: "Forbids silently discarding error returns from Put/PutInTx/PutBatch/PutChecked/SetBodyNote calls in internal/server."},
	)
}

// CheckVibeValleyCoreRules runs single-pass backend, SSOT, purity, and purego bulkhead checks.
func CheckVibeValleyCoreRules(snap *cse.Snapshot, reg *cse.Registry) []cse.Finding {
	var out []cse.Finding
	for _, pkg := range snap.Packages {
		rp := cse.RelPkg(pkg.PkgPath, snap.ModulePrefix)
		if cse.IsPkgOrSub(rp, "internal/server/svc") {
			out = append(out, cse.Finding{
				Rule: "no-svc-memory-shadow", Dimension: cse.DimRuntime, Package: pkg.PkgPath,
				Message: fmt.Sprintf("retired sandwich package %q is forbidden", rp),
				Fix:     "Put stateful engines in internal/{agent,note/engine,media,connector,setting} or flat CRUD in internal/server.",
			})
		}
		out = append(out, checkCorePackageFiles(pkg, snap.AbsRoot, rp, reg)...)
	}
	for _, uf := range snap.UnloadedGoFiles {
		if !strings.HasPrefix(uf.RelPath, "pkg/nativeabi/") && !strings.HasPrefix(uf.RelPath, "pkg/cse/") && !strings.HasPrefix(uf.RelPath, "cmd/cse/") {
			out = append(out, checkPuregoRegisterCalls(uf.Fset, uf.File, uf.PkgDir, uf.RelPath, collectImportAliases(uf.File))...)
		}
	}
	return out
}

type coreFileScope struct {
	rp             string
	isPkgX         bool
	isDomainOrKit  bool
	isL0Pure       bool
	isCLI          bool
	isSelfTool     bool
	checkEnv       bool
	checkSecret    bool
	checkAssigned  bool
	checkServerMap bool
	checkStoreTx   bool
	checkPurego    bool
	checkNoteOwner bool
}

func buildCoreFileScope(rp string) coreFileScope {
	isSelf := cse.IsPkgOrSub(rp, "pkg/cse") || cse.IsPkgOrSub(rp, "cmd/cse")
	return coreFileScope{
		rp:            rp,
		isPkgX:        cse.IsPkgOrSub(rp, "pkg/x"),
		isDomainOrKit: strings.HasPrefix(rp, "internal/") || strings.HasPrefix(rp, "pkg/"),
		isL0Pure:      cse.IsPkgOrSub(rp, "internal/protocol") || cse.IsPkgOrSub(rp, "internal/game") || cse.IsPkgOrSub(rp, "internal/core"),
		isCLI:         cse.IsPkgOrSub(rp, "cmd") || cse.IsPkgOrSub(rp, "internal/cli"),
		isSelfTool:    isSelf,
		checkEnv:      !isSelf && !cse.IsPkgOrSub(rp, "internal/env") && !cse.IsPkgOrSub(rp, "pkg") && !cse.IsPkgOrSub(rp, "gui/design"),
		checkSecret:   !isSelf && !cse.IsPkgOrSub(rp, "internal/setting") && !cse.IsPkgOrSub(rp, "internal/protocol"),
		checkAssigned: !isSelf && (cse.IsPkgOrSub(rp, "gui") || cse.IsPkgOrSub(rp, "internal/server") ||
			cse.IsPkgOrSub(rp, "internal/agent") || cse.IsPkgOrSub(rp, "internal/note/engine") ||
			cse.IsPkgOrSub(rp, "internal/media") || cse.IsPkgOrSub(rp, "internal/connector") ||
			cse.IsPkgOrSub(rp, "internal/setting")),
		checkServerMap: cse.IsPkgOrSub(rp, "internal/server"),
		checkStoreTx:   cse.IsPkgOrSub(rp, "internal/store") || cse.IsPkgOrSub(rp, "internal/server"),
		checkPurego:    !isSelf && !cse.IsPkgOrSub(rp, "pkg/nativeabi"),
		checkNoteOwner: rp == "internal/store",
	}
}

func checkCorePackageFiles(pkg *packages.Package, absRoot, rp string, reg *cse.Registry) []cse.Finding {
	var out []cse.Finding
	sc := buildCoreFileScope(rp)

	for _, file := range pkg.Syntax {
		filePath := pkg.Fset.Position(file.Package).Filename
		if strings.HasSuffix(filePath, "_test.go") {
			continue
		}
		rel := cse.RelPath(absRoot, filePath)
		allows := cse.ParseAllowComments(pkg.Fset, file)
		out = append(out, allows.CheckUnknownTags(reg, pkg.PkgPath, rel)...)

		aliases := collectImportAliases(file)
		if sc.checkPurego {
			out = append(out, checkPuregoRegisterCalls(pkg.Fset, file, pkg.PkgPath, rel, aliases)...)
		}
		if sc.checkServerMap {
			out = append(out, checkNoProjectMemoryShadow(pkg, file, rel, aliases)...)
		}
		if sc.isPkgX {
			out = append(out, checkPkgXPurityFile(pkg, file, rel, aliases)...)
		}
		out = append(out, inspectCoreASTNodes(pkg, file, rel, sc, aliases, allows)...)
	}
	return out
}

func inspectCoreASTNodes(
	pkg *packages.Package,
	file *ast.File,
	rel string,
	sc coreFileScope,
	aliases map[string]string,
	allows cse.AllowSet,
) []cse.Finding {
	var out []cse.Finding
	isStoreCoreFile := rel == "internal/store/database.go" || rel == "internal/store/migrations.go"

	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		switch node := n.(type) {
		case *ast.MapType:
			if sc.isDomainOrKit && isMapStringAny(node) {
				line := pkg.Fset.Position(node.Pos()).Line
				if !allows.Allows(line, "map-any") {
					out = append(out, cse.Finding{
						Rule: "no-map-any", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: line,
						Message: "map[string]any / map[string]interface{} is forbidden inside internal/ and pkg/",
						Fix:     "Decode once at the boundary into a strongly typed struct.",
					})
				}
			}
		case *ast.GoStmt:
			out = append(out, checkGoStmtNode(pkg, node, rel, sc, allows)...)
		case *ast.CallExpr:
			out = append(out, checkCoreCallNode(pkg, node, rel, sc, isStoreCoreFile, aliases, allows)...)
		case *ast.AssignStmt:
			if sc.checkServerMap {
				out = append(out, checkIgnoredRepoPutAssign(pkg, node, rel, allows)...)
			}
		case *ast.SelectorExpr:
			if sc.checkSecret || sc.checkAssigned {
				out = append(out, checkSSOTSelectorNode(pkg, node, rel, sc, allows)...)
			}
		}
		return true
	})
	return out
}

func checkPkgXPurityFile(pkg *packages.Package, file *ast.File, rel string, aliases map[string]string) []cse.Finding {
	var out []cse.Finding
	for _, decl := range file.Decls {
		if gd, ok := decl.(*ast.GenDecl); ok && gd.Tok == token.VAR {
			out = append(out, cse.Finding{
				Rule: "pkg-x-purity", Dimension: cse.DimSeams, Package: pkg.PkgPath, File: rel,
				Line:    pkg.Fset.Position(gd.Pos()).Line,
				Message: "package-level var is forbidden in globally importable pkg/x/* utility packages",
				Fix:     "Keep pkg/x/* 100% stateless: use const declarations or explicit function parameters.",
			})
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.GoStmt:
			out = append(out, cse.Finding{
				Rule: "pkg-x-purity", Dimension: cse.DimSeams, Package: pkg.PkgPath, File: rel,
				Line:    pkg.Fset.Position(node.Pos()).Line,
				Message: "goroutine spawn is forbidden in pure global utility package pkg/x/*",
				Fix:     "Keep pkg/x/* synchronous and stateless.",
			})
		case *ast.CallExpr:
			sel, ok := node.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			imp := aliases[id.Name]
			if imp == "os" || (imp == "time" && sel.Sel.Name == "Now") {
				out = append(out, cse.Finding{
					Rule: "pkg-x-purity", Dimension: cse.DimSeams, Package: pkg.PkgPath, File: rel,
					Line:    pkg.Fset.Position(node.Pos()).Line,
					Message: fmt.Sprintf("%s.%s is forbidden in pure global utility package pkg/x/*", imp, sel.Sel.Name),
					Fix:     "Accept explicit inputs (e.g. nowMs int64) instead of reading OS state or wall clock inside pkg/x/*.",
				})
			}
		}
		return true
	})
	return out
}

func checkGoStmtNode(pkg *packages.Package, node *ast.GoStmt, rel string, sc coreFileScope, allows cse.AllowSet) []cse.Finding {
	line := pkg.Fset.Position(node.Pos()).Line
	if sc.isL0Pure {
		return []cse.Finding{{
			Rule: "core-purity", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: line,
			Message: "goroutine spawn (`go ...`) is forbidden in pure L0 packages",
			Fix:     "Keep internal/protocol, internal/game, and internal/core synchronous and deterministic.",
		}}
	}
	if !allows.Allows(line, "bare-go") {
		return []cse.Finding{{
			Rule: "no-bare-go", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: line,
			Message: "bare `go` statement bypasses TaskGroup cancellation and panic recovery",
			Fix:     "Use pkg/core.TaskGroup.Go(name, fn) instead.",
		}}
	}
	return nil
}

func checkCoreCallNode(
	pkg *packages.Package,
	call *ast.CallExpr,
	rel string,
	sc coreFileScope,
	isStoreCoreFile bool,
	aliases map[string]string,
	allows cse.AllowSet,
) []cse.Finding {
	var out []cse.Finding
	if sc.checkNoteOwner {
		out = append(out, checkNoteSingleWriterCall(pkg, call, rel)...)
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return out
	}
	if sc.checkStoreTx && !isStoreCoreFile && isRawTxMethod(sel.Sel.Name) {
		out = append(out, cse.Finding{
			Rule: "no-raw-store-tx", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel,
			Line:    pkg.Fset.Position(call.Pos()).Line,
			Message: fmt.Sprintf("raw transaction call %s(...) bypasses store WriteTx dirty-mask emission", sel.Sel.Name),
			Fix:     "Use Database.WriteTx / WriteTxRetry or repo-level WriteTx so SliceMask + DomainStamps fire atomically.",
		})
	}
	ident, ok := sel.X.(*ast.Ident)
	if !ok {
		return out
	}
	impPath := aliases[ident.Name]
	line := pkg.Fset.Position(call.Pos()).Line
	out = append(out, checkRawEnvCall(pkg, call, sel.Sel.Name, impPath, rel, line, sc.checkEnv, allows)...)
	if !sc.isCLI {
		out = append(out, checkLibraryPurityAndPrintCalls(pkg, sel.Sel.Name, impPath, rel, line, sc.isL0Pure, allows)...)
	}
	return out
}

func isRawTxMethod(name string) bool {
	return name == "RunTx" || name == "RunTxRetry" || name == "BeginTx"
}

func checkNoteSingleWriterCall(pkg *packages.Package, call *ast.CallExpr, rel string) []cse.Finding {
	name := ""
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		name = fn.Sel.Name
	case *ast.Ident:
		name = fn.Name
	default:
		return nil
	}
	line := pkg.Fset.Position(call.Pos()).Line
	if name == "IssueInsertBodyNote" || name == "IssueUpdateUntouchedBodyNote" {
		return []cse.Finding{{
			Rule: "note-single-writer", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: line,
			Message: fmt.Sprintf("retired fake-note query %s bypasses internal/note single-writer invariant", name),
			Fix:     "Create real directory-backed notes via internal/note before inserting issues.",
		}}
	}
	base := filepath.Base(rel)
	if !strings.HasPrefix(base, "issue") {
		return nil
	}
	forbidden := strings.HasPrefix(name, "NoteInsert") ||
		strings.HasPrefix(name, "NoteUpdate") ||
		strings.HasPrefix(name, "NoteUpsert") ||
		strings.HasPrefix(name, "NoteDelete") ||
		name == "addNoteImpl" ||
		strings.HasPrefix(name, "setNote")
	if !forbidden {
		return nil
	}
	return []cse.Finding{{
		Rule: "note-single-writer", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: line,
		Message: fmt.Sprintf("direct note write %s inside %s violates internal/note single-writer invariant", name, base),
		Fix:     "Write note rows exclusively through internal/note and store.CreateNoteCommit.",
	}}
}

func checkIgnoredRepoPutAssign(pkg *packages.Package, stmt *ast.AssignStmt, rel string, allows cse.AllowSet) []cse.Finding {
	if len(stmt.Rhs) != 1 || len(stmt.Lhs) == 0 {
		return nil
	}
	lastLHS, ok := stmt.Lhs[len(stmt.Lhs)-1].(*ast.Ident)
	if !ok || lastLHS.Name != "_" {
		return nil
	}
	call, ok := stmt.Rhs[0].(*ast.CallExpr)
	if !ok {
		return nil
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	switch sel.Sel.Name {
	case "Put", "PutInTx", "PutBatch", "PutChecked", "SetBodyNote":
	default:
		return nil
	}
	line := pkg.Fset.Position(stmt.Pos()).Line
	if allows.Allows(line, "ignored-repo-put") {
		return nil
	}
	return []cse.Finding{{
		Rule: "no-ignored-repo-put", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: line,
		Message: fmt.Sprintf("silently discarding error from %s(...) hides persistence failures", sel.Sel.Name),
		Fix:     "Handle and return the error, or add //cse:allow ignored-repo-put with rationale.",
	}}
}

func checkRawEnvCall(
	pkg *packages.Package,
	call *ast.CallExpr,
	method, impPath, rel string,
	line int,
	enabled bool,
	allows cse.AllowSet,
) []cse.Finding {
	if !enabled || impPath != "os" || (method != "Getenv" && method != "LookupEnv") || len(call.Args) != 1 {
		return nil
	}
	envName, ok := stringLiteralArg(call.Args[0])
	if !ok || (!strings.HasPrefix(envName, "VIBEVALLEY_") && !strings.HasPrefix(envName, "DEEPSEEK_")) {
		return nil
	}
	if allows.Allows(line, "raw-vibevalley-env") {
		return nil
	}
	return []cse.Finding{{
		Rule: "no-raw-vibevalley-env", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: line,
		Message: fmt.Sprintf("raw os.%s(%q) bypasses internal/env single source of truth", method, envName),
		Fix:     "Read VibeValley/DeepSeek env vars via internal/env helpers.",
	}}
}

func checkLibraryPurityAndPrintCalls(
	pkg *packages.Package,
	method, impPath, rel string,
	line int,
	isL0Pure bool,
	allows cse.AllowSet,
) []cse.Finding {
	var out []cse.Finding
	if isL0Pure {
		if impPath == "time" && method == "Now" && !allows.Allows(line, "time-now") {
			out = append(out, cse.Finding{
				Rule: "core-purity", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: line,
				Message: "time.Now() is forbidden in pure L0 packages (pass explicit clock/timestamp)",
				Fix:     "Accept now int64 or time.Time as an explicit parameter.",
			})
		}
		if impPath == "os" && isOSFileIO(method) {
			out = append(out, cse.Finding{
				Rule: "core-purity", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: line,
				Message: fmt.Sprintf("os.%s is forbidden in pure L0 packages", method),
				Fix:     "Keep L0 packages free of filesystem I/O.",
			})
		}
	}
	if ((impPath == "fmt" && isFmtPrint(method)) || (impPath == "log" && isLogPrint(method))) && !allows.Allows(line, "fmt-print") {
		out = append(out, cse.Finding{
			Rule: "no-bare-print", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: line,
			Message: fmt.Sprintf("bare %s.%s call in library package", impPath, method),
			Fix:     "Use structured log/slog via pkg/telemetry instead.",
		})
	}
	return out
}

func checkSSOTSelectorNode(pkg *packages.Package, sel *ast.SelectorExpr, rel string, sc coreFileScope, allows cse.AllowSet) []cse.Finding {
	if pkg.TypesInfo == nil {
		return nil
	}
	field := sel.Sel.Name
	if field != "DeepseekApiKey" && field != "ApiKey" && field != "AssignedAgent" {
		return nil
	}
	typeName, ok := protocolReceiverTypeName(pkg.TypesInfo.TypeOf(sel.X))
	if !ok {
		return nil
	}
	line := pkg.Fset.Position(sel.Pos()).Line
	if sc.checkSecret {
		isSecret := (typeName == "Settings" && field == "DeepseekApiKey") || ((typeName == "Provider" || typeName == "MediaAccount") && field == "ApiKey")
		if isSecret && !allows.Allows(line, "raw-settings-secret") {
			return []cse.Finding{{
				Rule: "no-raw-settings-secret", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: line,
				Message: fmt.Sprintf("direct access to protocol.%s.%s bypasses internal/setting capability resolver", typeName, field),
				Fix:     "Resolve credentials and vendor routing through internal/setting.",
			}}
		}
	}
	if sc.checkAssigned && typeName == "Issue" && field == "AssignedAgent" && !allows.Allows(line, "assigned-agent-ui") {
		return []cse.Finding{{
			Rule: "no-assigned-agent-ui", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: line,
			Message: "direct access to protocol.Issue.AssignedAgent violates Owner-only issue ownership",
			Fix:     "Use Issue.Owner for ownership and live Session state for active execution.",
		}}
	}
	return nil
}

func protocolReceiverTypeName(t types.Type) (string, bool) {
	for {
		ptr, ok := t.(*types.Pointer)
		if !ok {
			break
		}
		t = ptr.Elem()
	}
	if t == nil {
		return "", false
	}
	named, ok := t.(*types.Named)
	if !ok || named.Obj() == nil || named.Obj().Pkg() == nil {
		return "", false
	}
	pkgPath := named.Obj().Pkg().Path()
	if pkgPath != "internal/protocol" && !strings.HasSuffix(pkgPath, "/internal/protocol") {
		return "", false
	}
	return named.Obj().Name(), true
}

func checkPuregoRegisterCalls(fset *token.FileSet, file *ast.File, pkgPath, rel string, aliases map[string]string) []cse.Finding {
	hasPurego := false
	for _, imp := range aliases {
		if imp == puregoImportPath {
			hasPurego = true
			break
		}
	}
	if !hasPurego {
		return nil
	}
	var out []cse.Finding
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "RegisterLibFunc" {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); ok && aliases[id.Name] == puregoImportPath {
			out = append(out, cse.Finding{
				Rule: "no-unguarded-purego-register", Dimension: cse.DimRuntime, Package: pkgPath, File: rel,
				Line:    fset.Position(call.Pos()).Line,
				Message: "direct purego.RegisterLibFunc panics when an OS symbol is missing or renamed",
				Fix:     "Use pkg/nativeabi.Open + (*Library).Bind / BindOptional so missing OS symbols degrade gracefully.",
			})
		}
		return true
	})
	return out
}

func checkNoProjectMemoryShadow(pkg *packages.Package, file *ast.File, rel string, aliases map[string]string) []cse.Finding {
	var out []cse.Finding
	emit := func(pos token.Pos, desc string) {
		out = append(out, cse.Finding{
			Rule: "no-svc-memory-shadow", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel,
			Line:    pkg.Fset.Position(pos).Line,
			Message: fmt.Sprintf("%s map[protocol.ProjectId]protocol.Project memory shadow cache is forbidden in internal/server", desc),
			Fix:     "Read and write projects directly through store.Project (SQLite project table).",
		})
	}

	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			if vs.Type != nil {
				if isProjectShadowMapType(pkg, vs.Type, aliases) {
					emit(vs.Pos(), "package-level")
				}
				continue
			}
			for _, val := range vs.Values {
				if isProjectShadowMapExpr(pkg, val, aliases) {
					emit(val.Pos(), "package-level")
				}
			}
		}
	}

	ast.Inspect(file, func(n ast.Node) bool {
		st, ok := n.(*ast.StructType)
		if !ok || st.Fields == nil {
			return true
		}
		for _, field := range st.Fields.List {
			if isProjectShadowMapType(pkg, field.Type, aliases) {
				emit(field.Pos(), "struct field")
			}
		}
		return true
	})
	return out
}

func isProjectShadowMapType(pkg *packages.Package, expr ast.Expr, aliases map[string]string) bool {
	if pkg != nil && pkg.TypesInfo != nil && isProjectShadowGoType(pkg.TypesInfo.TypeOf(expr)) {
		return true
	}
	for {
		star, ok := expr.(*ast.StarExpr)
		if !ok {
			break
		}
		expr = star.X
	}
	m, ok := expr.(*ast.MapType)
	if !ok {
		return false
	}
	return isProtocolASTType(m.Key, "ProjectId", aliases) && isProtocolASTType(m.Value, "Project", aliases)
}

func isProjectShadowMapExpr(pkg *packages.Package, expr ast.Expr, aliases map[string]string) bool {
	if pkg != nil && pkg.TypesInfo != nil && isProjectShadowGoType(pkg.TypesInfo.TypeOf(expr)) {
		return true
	}
	switch e := expr.(type) {
	case *ast.CompositeLit:
		return isProjectShadowMapType(pkg, e.Type, aliases)
	case *ast.CallExpr:
		if id, ok := e.Fun.(*ast.Ident); ok && id.Name == "make" && len(e.Args) >= 1 {
			return isProjectShadowMapType(pkg, e.Args[0], aliases)
		}
	}
	return false
}

func isProjectShadowGoType(t types.Type) bool {
	for {
		ptr, ok := t.(*types.Pointer)
		if !ok {
			break
		}
		t = ptr.Elem()
	}
	if t == nil {
		return false
	}
	m, ok := t.Underlying().(*types.Map)
	if !ok {
		return false
	}
	kName, kOk := protocolReceiverTypeName(m.Key())
	vName, vOk := protocolReceiverTypeName(m.Elem())
	return kOk && vOk && kName == "ProjectId" && vName == "Project"
}

func isProtocolASTType(expr ast.Expr, wantName string, aliases map[string]string) bool {
	for {
		star, ok := expr.(*ast.StarExpr)
		if !ok {
			break
		}
		expr = star.X
	}
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != wantName {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	imp := aliases[id.Name]
	return imp == "internal/protocol" || strings.HasSuffix(imp, "/internal/protocol")
}

func collectImportAliases(file *ast.File) map[string]string {
	aliases := make(map[string]string, len(file.Imports))
	for _, impSpec := range file.Imports {
		impPath, err := strconv.Unquote(impSpec.Path.Value)
		if err != nil {
			continue
		}
		alias := filepath.Base(impPath)
		if impSpec.Name != nil {
			alias = impSpec.Name.Name
		}
		aliases[alias] = impPath
	}
	return aliases
}

func stringLiteralArg(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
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
	switch name {
	case "Print", "Println", "Printf", "Fatal", "Fatalln", "Fatalf", "Panic", "Panicln", "Panicf":
		return true
	default:
		return false
	}
}
