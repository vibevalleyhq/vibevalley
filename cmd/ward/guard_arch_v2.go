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
)

var forbiddenUntypedBridgeCalls = map[string]bool{
	"CallRaw":      true,
	"CallRPC":      true,
	"CallRPCAsync": true,
	"RunRPCAsync":  true,
}

var forbiddenShellMirrorFields = map[string]bool{
	"BoardSeq":    true,
	"SessionsSeq": true,
	"SessionSeq":  true,
	"CollabSeq":   true,
	"InboxSeq":    true,
	"OpsSeq":      true,
	"FarmSeq":     true,
	"ConnSig":     true,
}

var forbiddenLegacySliceSeqNames = map[string]bool{
	"BoardSeq":    true,
	"SessionSeq":  true,
	"SessionsSeq": true,
	"CollabSeq":   true,
	"InboxSeq":    true,
	"OpsSeq":      true,
	"FarmSeq":     true,
	"TrackSeqSig": true,
}

var forbiddenBridgeSliceGetters = map[string]bool{
	"Board":    true,
	"Sessions": true,
	"Collab":   true,
	"Inbox":    true,
	"Ops":      true,
	"Farm":     true,
}

var forbiddenLegacyRouterNames = map[string]bool{
	"ReactiveMainView": true,
	"RouteSig":         true,
	"RenderRoute":      true,
}

// checkArchV2Guards enforces Design-It-Twice V3 static governance invariants:
//  1. [no-page-mutex]: forbids sync.Mutex / sync.RWMutex fields or vars in non-test gui/pages/... and gui/mobile/...
//  2. [no-untyped-bridge-call]: forbids CallRaw / CallRPC / CallRPCAsync / RunRPCAsync calls in non-test gui/...
//  3. [no-shell-signal-mirror]: forbids gui/desktop.Shell from re-declaring mirrored Store slice/connection signals.
//  4. [no-svc-memory-shadow]: forbids internal/server/svc/... packages and package/struct map[protocol.ProjectId]protocol.Project caches in internal/server/...
//  5. [no-legacy-slice-seq]: forbids re-introducing legacy per-slice *Seq signals or TrackSeqSig anywhere under non-test gui/...
//  6. [no-direct-bridge-slice-read]: forbids calling Bridge.{Board,Sessions,Collab,Inbox,Ops,Farm}() in gui/... outside gui/state/store.go.
//  7. [no-legacy-router-branch]: forbids re-introducing ReactiveMainView, RouteSig, or RenderRoute under non-test gui/...
func checkArchV2Guards(pkg *packages.Package, root, modPrefix string, report *GuardReport) {
	rp := relPkg(pkg.PkgPath, modPrefix)

	if isPkgOrSub(rp, "internal/server/svc") {
		report.Violations = append(report.Violations, Violation{
			Rule:    "no-svc-memory-shadow",
			Package: pkg.PkgPath,
			Message: fmt.Sprintf("retired sandwich package %q is forbidden", rp),
			Fix:     "Put stateful engines in internal/{agent,note/engine,media,connector,setting} or flat CRUD directly in internal/server.",
		})
	}

	checkMutex := isPkgOrSub(rp, "gui/pages") || isPkgOrSub(rp, "gui/mobile")
	checkBridge := isPkgOrSub(rp, "gui")
	checkShell := isPkgOrSub(rp, "gui/desktop")
	checkServerShadow := isPkgOrSub(rp, "internal/server")

	if !checkMutex && !checkBridge && !checkShell && !checkServerShadow {
		return
	}

	for _, file := range pkg.Syntax {
		filePath := pkg.Fset.Position(file.Package).Filename
		if strings.HasSuffix(filePath, "_test.go") {
			continue
		}
		rel := filepath.ToSlash(relPath(root, filePath))
		importAliases := collectImportAliases(file)

		if checkMutex {
			checkNoPageMutex(pkg, file, rel, importAliases, report)
		}
		if checkBridge {
			checkNoUntypedBridgeCall(pkg, file, rel, report)
			checkNoLegacySliceSeq(pkg, file, rel, report)
			checkNoDirectBridgeSliceRead(pkg, file, rel, report)
			checkNoLegacyRouterBranch(pkg, file, rel, report)
		}
		if checkShell {
			checkNoShellSignalMirror(pkg, file, rel, report)
		}
		if checkServerShadow {
			checkNoProjectMemoryShadow(pkg, file, rel, importAliases, report)
		}
	}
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

func checkNoPageMutex(pkg *packages.Package, file *ast.File, rel string, importAliases map[string]string, report *GuardReport) {
	emit := func(pos token.Pos, kind, contextDesc string) {
		report.Violations = append(report.Violations, Violation{
			Rule:    "no-page-mutex",
			Package: pkg.PkgPath,
			File:    rel,
			Line:    pkg.Fset.Position(pos).Line,
			Message: fmt.Sprintf("%s %s is forbidden in UI page/mobile packages (UI thread owns reactive state)", kind, contextDesc),
			Fix:     "Use MyGo Signals/Stores/Draft[T] updated on the UI thread via s.RunAsync/DispatchUI (sync.Once and sync.Map remain allowed).",
		})
	}

	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.StructType:
			if node.Fields == nil {
				return true
			}
			for _, field := range node.Fields.List {
				if kind, ok := syncMutexTypeKind(pkg, field.Type, importAliases); ok {
					emit(field.Pos(), kind, "struct field")
				}
			}
		case *ast.ValueSpec:
			if node.Type != nil {
				if kind, ok := syncMutexTypeKind(pkg, node.Type, importAliases); ok {
					emit(node.Pos(), kind, "var declaration")
				}
				return true
			}
			for _, val := range node.Values {
				if kind, ok := syncMutexValueKind(pkg, val, importAliases); ok {
					emit(val.Pos(), kind, "var declaration")
				}
			}
		case *ast.AssignStmt:
			if node.Tok != token.DEFINE {
				return true
			}
			for _, rhs := range node.Rhs {
				if kind, ok := syncMutexValueKind(pkg, rhs, importAliases); ok {
					emit(rhs.Pos(), kind, "var declaration")
				}
			}
		}
		return true
	})
}

func syncMutexTypeKind(pkg *packages.Package, expr ast.Expr, importAliases map[string]string) (string, bool) {
	for {
		star, ok := expr.(*ast.StarExpr)
		if !ok {
			break
		}
		expr = star.X
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		if id, ok := sel.X.(*ast.Ident); ok && importAliases[id.Name] == "sync" {
			if sel.Sel.Name == "Mutex" || sel.Sel.Name == "RWMutex" {
				return "sync." + sel.Sel.Name, true
			}
		}
	}
	if pkg != nil && pkg.TypesInfo != nil {
		if kind, ok := syncMutexGoTypeKind(pkg.TypesInfo.TypeOf(expr)); ok {
			return kind, true
		}
	}
	return "", false
}

func syncMutexValueKind(pkg *packages.Package, expr ast.Expr, importAliases map[string]string) (string, bool) {
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.AND {
		expr = unary.X
	}
	switch e := expr.(type) {
	case *ast.CompositeLit:
		if kind, ok := syncMutexTypeKind(pkg, e.Type, importAliases); ok {
			return kind, true
		}
	case *ast.CallExpr:
		if id, ok := e.Fun.(*ast.Ident); ok && id.Name == "new" && len(e.Args) == 1 {
			if kind, ok := syncMutexTypeKind(pkg, e.Args[0], importAliases); ok {
				return kind, true
			}
		}
	}
	if pkg != nil && pkg.TypesInfo != nil {
		if kind, ok := syncMutexGoTypeKind(pkg.TypesInfo.TypeOf(expr)); ok {
			return kind, true
		}
	}
	return "", false
}

func syncMutexGoTypeKind(t types.Type) (string, bool) {
	for {
		ptr, ok := t.(*types.Pointer)
		if !ok {
			break
		}
		t = ptr.Elem()
	}
	named, ok := t.(*types.Named)
	if !ok || named.Obj() == nil || named.Obj().Pkg() == nil {
		return "", false
	}
	if named.Obj().Pkg().Path() != "sync" {
		return "", false
	}
	if name := named.Obj().Name(); name == "Mutex" || name == "RWMutex" {
		return "sync." + name, true
	}
	return "", false
}

func checkNoUntypedBridgeCall(pkg *packages.Package, file *ast.File, rel string, report *GuardReport) {
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		baseFun := call.Fun
		switch idx := baseFun.(type) {
		case *ast.IndexExpr:
			baseFun = idx.X
		case *ast.IndexListExpr:
			baseFun = idx.X
		}
		var name string
		switch fn := baseFun.(type) {
		case *ast.SelectorExpr:
			name = fn.Sel.Name
		case *ast.Ident:
			name = fn.Name
		default:
			return true
		}
		if !forbiddenUntypedBridgeCalls[name] {
			return true
		}
		report.Violations = append(report.Violations, Violation{
			Rule:    "no-untyped-bridge-call",
			Package: pkg.PkgPath,
			File:    rel,
			Line:    pkg.Fset.Position(call.Pos()).Line,
			Message: fmt.Sprintf("untyped bridge/RPC helper call %s(...) is forbidden under gui/...", name),
			Fix:     "Call typed s.Bridge.Call(ctx, protocol.OpXxx, req) / CallVoid directly (inside s.RunAsync for async UI handlers).",
		})
		return true
	})
}

func checkNoLegacySliceSeq(pkg *packages.Package, file *ast.File, rel string, report *GuardReport) {
	ast.Inspect(file, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok || !forbiddenLegacySliceSeqNames[id.Name] {
			return true
		}
		report.Violations = append(report.Violations, Violation{
			Rule:    "no-legacy-slice-seq",
			Package: pkg.PkgPath,
			File:    rel,
			Line:    pkg.Fset.Position(id.Pos()).Line,
			Message: fmt.Sprintf("legacy slice sequence signal/helper %q is forbidden under gui/...", id.Name),
			Fix:     "Read reactive slice state directly from the 6 native Solid-2 stores on s.Store (Board, Sessions, Collab, Inbox, Ops, Farm) via .Get(), .Select(...), .Field(...), or myui.ForStore.",
		})
		return true
	})
}

func checkNoShellSignalMirror(pkg *packages.Package, file *ast.File, rel string, report *GuardReport) {
	ast.Inspect(file, func(n ast.Node) bool {
		ts, ok := n.(*ast.TypeSpec)
		if !ok || ts.Name == nil || ts.Name.Name != "Shell" {
			return true
		}
		st, ok := ts.Type.(*ast.StructType)
		if !ok || st.Fields == nil {
			return true
		}
		for _, field := range st.Fields.List {
			for _, name := range field.Names {
				if forbiddenShellMirrorFields[name.Name] {
					report.Violations = append(report.Violations, Violation{
						Rule:    "no-shell-signal-mirror",
						Package: pkg.PkgPath,
						File:    rel,
						Line:    pkg.Fset.Position(name.Pos()).Line,
						Message: fmt.Sprintf("gui/desktop.Shell must not re-declare mirrored Store signal field %q", name.Name),
						Fix:     "Read reactive slice/connection state directly from s.Store (myui.Store[Slice], s.Store.Stamps, s.Store.ConnStatus) via embedded *state.App.",
					})
				}
			}
		}
		return true
	})
}

func checkNoProjectMemoryShadow(pkg *packages.Package, file *ast.File, rel string, importAliases map[string]string, report *GuardReport) {
	emit := func(pos token.Pos, desc string) {
		report.Violations = append(report.Violations, Violation{
			Rule:    "no-svc-memory-shadow",
			Package: pkg.PkgPath,
			File:    rel,
			Line:    pkg.Fset.Position(pos).Line,
			Message: fmt.Sprintf("%s map[protocol.ProjectId]protocol.Project memory shadow cache is forbidden in internal/server", desc),
			Fix:     "Read and write projects directly through store.Project (SQLite project table) as the single source of truth.",
		})
	}

	// 1. Package-level var declarations.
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
				if isProjectShadowMapType(pkg, vs.Type, importAliases) {
					emit(vs.Pos(), "package-level")
				}
				continue
			}
			for _, val := range vs.Values {
				if isProjectShadowMapExpr(pkg, val, importAliases) {
					emit(val.Pos(), "package-level")
				}
			}
		}
	}

	// 2. Service/struct fields.
	ast.Inspect(file, func(n ast.Node) bool {
		st, ok := n.(*ast.StructType)
		if !ok || st.Fields == nil {
			return true
		}
		for _, field := range st.Fields.List {
			if isProjectShadowMapType(pkg, field.Type, importAliases) {
				emit(field.Pos(), "struct field")
			}
		}
		return true
	})
}

func isProjectShadowMapType(pkg *packages.Package, expr ast.Expr, importAliases map[string]string) bool {
	if pkg != nil && pkg.TypesInfo != nil {
		if isProjectShadowMapGoType(pkg.TypesInfo.TypeOf(expr)) {
			return true
		}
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
	return isProtocolASTType(m.Key, "ProjectId", importAliases) && isProtocolASTType(m.Value, "Project", importAliases)
}

func isProjectShadowMapExpr(pkg *packages.Package, expr ast.Expr, importAliases map[string]string) bool {
	if pkg != nil && pkg.TypesInfo != nil {
		if isProjectShadowMapGoType(pkg.TypesInfo.TypeOf(expr)) {
			return true
		}
	}
	switch e := expr.(type) {
	case *ast.CompositeLit:
		return isProjectShadowMapType(pkg, e.Type, importAliases)
	case *ast.CallExpr:
		if id, ok := e.Fun.(*ast.Ident); ok && id.Name == "make" && len(e.Args) >= 1 {
			return isProjectShadowMapType(pkg, e.Args[0], importAliases)
		}
	}
	return false
}

func isProjectShadowMapGoType(t types.Type) bool {
	if t == nil {
		return false
	}
	for {
		ptr, ok := t.(*types.Pointer)
		if !ok {
			break
		}
		t = ptr.Elem()
	}
	m, ok := t.Underlying().(*types.Map)
	if !ok {
		return false
	}
	return isProtocolGoType(m.Key(), "ProjectId") && isProtocolGoType(m.Elem(), "Project")
}

func isProtocolGoType(t types.Type, wantName string) bool {
	if t == nil {
		return false
	}
	for {
		ptr, ok := t.(*types.Pointer)
		if !ok {
			break
		}
		t = ptr.Elem()
	}
	named, ok := t.(*types.Named)
	if !ok || named.Obj() == nil || named.Obj().Pkg() == nil {
		return false
	}
	pkgPath := named.Obj().Pkg().Path()
	return (pkgPath == "internal/protocol" || strings.HasSuffix(pkgPath, "/internal/protocol")) && named.Obj().Name() == wantName
}

func isProtocolASTType(expr ast.Expr, wantName string, importAliases map[string]string) bool {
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
	impPath := importAliases[id.Name]
	return impPath == "internal/protocol" || strings.HasSuffix(impPath, "/internal/protocol")
}

func checkNoDirectBridgeSliceRead(pkg *packages.Package, file *ast.File, rel string, report *GuardReport) {
	if rel == "gui/state/store.go" {
		return
	}
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 0 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || !forbiddenBridgeSliceGetters[sel.Sel.Name] {
			return true
		}
		if !isBridgeSliceReceiver(pkg.TypesInfo, sel.X) {
			return true
		}
		report.Violations = append(report.Violations, Violation{
			Rule:    "no-direct-bridge-slice-read",
			Package: pkg.PkgPath,
			File:    rel,
			Line:    pkg.Fset.Position(call.Pos()).Line,
			Message: fmt.Sprintf("direct Bridge.%s() slice read bypasses reactive gui/state.Store", sel.Sel.Name),
			Fix:     fmt.Sprintf("Read s.Store.%s.Get() in reactive scopes or s.Store.%s.Peek() in handlers.", sel.Sel.Name, sel.Sel.Name),
		})
		return true
	})
}

func isBridgeSliceReceiver(info *types.Info, expr ast.Expr) bool {
	if info != nil {
		if t := info.TypeOf(expr); t != nil {
			for {
				ptr, ok := t.(*types.Pointer)
				if !ok {
					break
				}
				t = ptr.Elem()
			}
			if named, ok := t.(*types.Named); ok && named.Obj() != nil && named.Obj().Pkg() != nil {
				p := named.Obj().Pkg().Path()
				if (p == "internal/client/bridge" || strings.HasSuffix(p, "/internal/client/bridge")) && named.Obj().Name() == "Bridge" {
					return true
				}
			}
		}
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok && sel.Sel.Name == "Bridge" {
		return true
	}
	return false
}

func checkNoLegacyRouterBranch(pkg *packages.Package, file *ast.File, rel string, report *GuardReport) {
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.Field:
			for _, name := range node.Names {
				if forbiddenLegacyRouterNames[name.Name] {
					report.Violations = append(report.Violations, Violation{
						Rule:    "no-legacy-router-branch",
						Package: pkg.PkgPath,
						File:    rel,
						Line:    pkg.Fset.Position(name.Pos()).Line,
						Message: fmt.Sprintf("legacy dual-track router field %q is forbidden", name.Name),
						Fix:     "Route exclusively through s.Store.Router (myui.Router) and App.CurrentRouteReactive().",
					})
				}
			}
		case *ast.FuncDecl:
			if forbiddenLegacyRouterNames[node.Name.Name] {
				report.Violations = append(report.Violations, Violation{
					Rule:    "no-legacy-router-branch",
					Package: pkg.PkgPath,
					File:    rel,
					Line:    pkg.Fset.Position(node.Pos()).Line,
					Message: fmt.Sprintf("legacy dual-track router function %q is forbidden", node.Name.Name),
					Fix:     "Render routes exclusively through myui.Router.View / RenderRouterPage.",
				})
			}
		}
		return true
	})
}
