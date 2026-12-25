package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"golang.org/x/tools/go/packages"
	"strconv"
	"strings"
	"vibevalley.dev/vibevalley/pkg/cse"
)

var (
	forbiddenUntypedBridgeCalls = map[string]bool{"CallRaw": true, "CallRPC": true, "CallRPCAsync": true, "RunRPCAsync": true}
	forbiddenShellMirrorFields  = map[string]bool{"BoardSeq": true, "SessionsSeq": true, "SessionSeq": true, "CollabSeq": true, "InboxSeq": true, "OpsSeq": true, "FarmSeq": true, "ConnSig": true}
	forbiddenLegacySliceSeq     = map[string]bool{"BoardSeq": true, "SessionSeq": true, "SessionsSeq": true, "CollabSeq": true, "InboxSeq": true, "OpsSeq": true, "FarmSeq": true, "TrackSeqSig": true}
	forbiddenBridgeSliceGetters = map[string]bool{"Board": true, "Sessions": true, "Collab": true, "Inbox": true, "Ops": true, "Farm": true}
	forbiddenLegacyRouterNames  = map[string]bool{"ReactiveMainView": true, "RouteSig": true, "RenderRoute": true}
	forbiddenPageCalls          = map[string]bool{"Bump": true, "TrackRev": true, "IsAppRunning": true, "HasLiveWindow": true, "callRPC": true, "callAsync": true, "callConnectorRPC": true, "ensureTasks": true, "ensureTasksLocked": true}
	forbiddenPageCallbacks      = map[string]bool{"OnOpenShareCard": true, "OnOpenImageLightbox": true, "OnOpenMarkdownLink": true, "OnOpenImageShare": true, "OnOpenProject": true}
)

func registerVibeValleyUIRules(reg *cse.Registry) {
	reg.Register(
		cse.RuleSpec{ID: "no-page-mutex", Dimension: cse.DimRuntime, Scope: "gui/pages/*, gui/mobile/*", Description: "Forbids sync.Mutex / sync.RWMutex in UI page and mobile packages (sync.Once and sync.Map allowed)."},
		cse.RuleSpec{ID: "no-untyped-bridge-call", Dimension: cse.DimRuntime, Scope: "gui/*", Description: "Forbids CallRaw, CallRPC, CallRPCAsync, and RunRPCAsync in favor of typed Bridge.Call[Req, Resp]."},
		cse.RuleSpec{ID: "no-direct-bridge-slice-read", Dimension: cse.DimRuntime, Scope: "gui/* (except gui/state/store.go)", Description: "Forbids direct Bridge.{Board,Sessions,Collab,Inbox,Ops,Farm}() reads outside gui/state/store.go."},
		cse.RuleSpec{ID: "no-shell-signal-mirror", Dimension: cse.DimRuntime, Scope: "gui/desktop", Description: "Forbids gui/desktop.Shell from re-declaring mirrored Store slice or connection signals."},
		cse.RuleSpec{ID: "no-legacy-slice-seq", Dimension: cse.DimRuntime, Scope: "gui/*", Description: "Forbids re-introducing legacy per-slice *Seq signals or TrackSeqSig anywhere under gui/*."},
		cse.RuleSpec{ID: "no-legacy-router-branch", Dimension: cse.DimRuntime, Scope: "gui/*", Description: "Forbids re-introducing ReactiveMainView, RouteSig, or RenderRoute dual-track router branches."},
		cse.RuleSpec{ID: "no-page-global-bump", Dimension: cse.DimRuntime, Scope: "gui/pages/*", Description: "Forbids global Store.Rev/Bump/TrackRev, direct Router.Push, per-page callRPC wrappers, and cross-page callback fields."},
		cse.RuleSpec{ID: "ui-typography-ssot", Dimension: cse.DimRuntime, Scope: "gui/*, internal/client/*", AllowTag: "raw-font, font-weight", Description: "Enforces DefaultTypography tokens, <=600 font-weight cap, CoreText PingFang cascade, and Darwin font-smoothing init."},
		cse.RuleSpec{ID: "no-sync-io-in-render", Dimension: cse.DimRuntime, Scope: "gui/{desktop,mobile,pages,components}", AllowTag: "sync-io-in-render", Description: "Forbids synchronous exec/file/vfs/PTY/Bridge.Call I/O inside render* and View functions."},
		cse.RuleSpec{ID: "no-signal-write-in-render", Dimension: cse.DimTopology, Scope: "gui/{desktop,mobile,pages,components}", AllowTag: "signal-write-in-render", Description: "Forbids mutating UI Signals or calling Bump synchronously inside render* and View functions."},
		cse.RuleSpec{ID: "no-effect-signal-loop", Dimension: cse.DimTopology, Scope: "gui/*", AllowTag: "effect-signal-loop", Description: "Forbids myui.Effect closures from unconditionally writing to the same Signal they read (reactive feedback loop)."},
		cse.RuleSpec{ID: "no-ui-signal-in-goroutine", Dimension: cse.DimRuntime, Scope: "gui/*, internal/client/*", AllowTag: "off-thread-signal", Description: "Forbids mutating UI Signals inside TaskGroup.Go unless marshaled onto the UI thread."},
		cse.RuleSpec{ID: "no-sync-ui-rpc", Dimension: cse.DimRuntime, Scope: "gui/pages/{agents,runtimes}, gui/components/*", AllowTag: "sync-ui-rpc", Description: "Forbids synchronous Bridge.Call or unbounded CallRPC(context.Background()) on the UI thread."},
		cse.RuleSpec{ID: "no-inline-bilingual", Dimension: cse.DimLexicon, Scope: "gui/*, internal/client/*", AllowTag: "inline-bilingual", Description: "Forbids inline bilingual helpers (.L, .Tr, nfTr) in favor of generated locales catalog accessors."},
		cse.RuleSpec{ID: "no-swallowed-typing-shortcut", Dimension: cse.DimRuntime, Scope: "gui/*, internal/client/*", Description: "Forbids Element.OnShortcut with bare or Shift modifiers on printable typing keys."},
	)
}

// CheckVibeValleyUIRules evaluates UI single-track store, thread-safety, reactive loop, and typography invariants.
func CheckVibeValleyUIRules(snap *cse.Snapshot) []cse.Finding {
	var out []cse.Finding
	for _, pkg := range snap.Packages {
		rp := cse.RelPkg(pkg.PkgPath, snap.ModulePrefix)
		isGui := cse.IsPkgOrSub(rp, "gui")
		isClient := cse.IsPkgOrSub(rp, "internal/client")
		if !isGui && !isClient {
			continue
		}
		out = append(out, checkUIPackageFiles(pkg, snap.AbsRoot, rp, isGui)...)
	}
	return out
}

func checkUIPackageFiles(pkg *packages.Package, absRoot, rp string, isGui bool) []cse.Finding {
	var out []cse.Finding
	isRenderSurface := cse.IsPkgOrSub(rp, "gui/desktop") || cse.IsPkgOrSub(rp, "gui/mobile") ||
		cse.IsPkgOrSub(rp, "gui/pages") || cse.IsPkgOrSub(rp, "gui/components")
	isPage := cse.IsPkgOrSub(rp, "gui/pages")
	isMutexScope := isPage || cse.IsPkgOrSub(rp, "gui/mobile")
	isShell := cse.IsPkgOrSub(rp, "gui/desktop")
	isSyncRPC := cse.IsPkgOrSub(rp, "gui/pages/agents") || cse.IsPkgOrSub(rp, "gui/pages/runtimes") || cse.IsPkgOrSub(rp, "gui/components")

	for _, file := range pkg.Syntax {
		filePath := pkg.Fset.Position(file.Package).Filename
		if strings.HasSuffix(filePath, "_test.go") {
			continue
		}
		rel := cse.RelPath(absRoot, filePath)
		allows := cse.ParseAllowComments(pkg.Fset, file)
		aliases := collectImportAliases(file)

		out = append(out, checkTypographySSOT(pkg, file, rel, aliases, allows)...)
		out = append(out, checkTaskGroupSignalSafety(pkg, file, rel, allows)...)
		out = append(out, checkNoInlineBilingual(pkg, file, rel, allows)...)
		out = append(out, checkNoUIGlyphChars(pkg, file, rel, allows)...)
		out = append(out, checkNoSwallowedTypingShortcut(pkg, file, rel, aliases)...)

		if rel == "gui/host/platform/appicon_darwin.go" {
			out = append(out, checkDarwinFontSmoothingInit(pkg, file, rel)...)
		}
		if isRenderSurface {
			out = append(out, checkRenderFunctions(pkg, file, rel, aliases, allows)...)
		}
		if isGui {
			out = append(out, checkGUISingleTrackAST(pkg, file, rel, isPage, isShell, isSyncRPC, aliases, allows)...)
			out = append(out, checkMyGoIdiomsFile(pkg, file, rp, rel, aliases, allows)...)
		}
		if isMutexScope {
			out = append(out, checkNoPageMutex(pkg, file, rel, aliases)...)
		}
	}
	return out
}

func checkGUISingleTrackAST(
	pkg *packages.Package,
	file *ast.File,
	rel string,
	isPage, isShell, isSyncRPC bool,
	aliases map[string]string,
	allows cse.AllowSet,
) []cse.Finding {
	var out []cse.Finding
	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		switch node := n.(type) {
		case *ast.Ident:
			if forbiddenLegacySliceSeq[node.Name] {
				out = append(out, cse.Finding{
					Rule: "no-legacy-slice-seq", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel,
					Line:    pkg.Fset.Position(node.Pos()).Line,
					Message: fmt.Sprintf("legacy slice sequence signal/helper %q is forbidden under gui/...", node.Name),
					Fix:     "Read reactive slice state directly from the 6 native stores on s.Store.",
				})
			}
		case *ast.TypeSpec:
			if isShell && node.Name != nil && node.Name.Name == "Shell" {
				out = append(out, checkShellStructMirror(pkg, node, rel)...)
			}
		case *ast.Field:
			out = append(out, checkGUIFieldNode(pkg, node, rel, isPage)...)
		case *ast.FuncDecl:
			out = append(out, checkGUIFuncDeclNode(pkg, node, rel, isPage)...)
		case *ast.SelectorExpr:
			if isPage && node.Sel.Name == "Rev" {
				if selX, ok := node.X.(*ast.SelectorExpr); ok && selX.Sel.Name == "Store" {
					out = append(out, cse.Finding{
						Rule: "no-page-global-bump", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel,
						Line:    pkg.Fset.Position(node.Pos()).Line,
						Message: "direct Store.Rev access is forbidden in gui/pages/...",
						Fix:     "Track specific s.Store slice stores via s.TrackSlices(...) and page-local signals via state.TrackLocal(...).",
					})
				}
			}
		case *ast.CallExpr:
			out = append(out, checkGUICallNode(pkg, node, rel, isPage, isSyncRPC, aliases, allows)...)
		}
		return true
	})
	return out
}

func checkShellStructMirror(pkg *packages.Package, ts *ast.TypeSpec, rel string) []cse.Finding {
	st, ok := ts.Type.(*ast.StructType)
	if !ok || st.Fields == nil {
		return nil
	}
	var out []cse.Finding
	for _, field := range st.Fields.List {
		for _, name := range field.Names {
			if forbiddenShellMirrorFields[name.Name] {
				out = append(out, cse.Finding{
					Rule: "no-shell-signal-mirror", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel,
					Line:    pkg.Fset.Position(name.Pos()).Line,
					Message: fmt.Sprintf("gui/desktop.Shell must not re-declare mirrored Store signal field %q", name.Name),
					Fix:     "Read reactive slice/connection state directly from s.Store via embedded *state.App.",
				})
			}
		}
	}
	return out
}

func checkGUIFieldNode(pkg *packages.Package, node *ast.Field, rel string, isPage bool) []cse.Finding {
	var out []cse.Finding
	for _, name := range node.Names {
		if forbiddenLegacyRouterNames[name.Name] {
			out = append(out, cse.Finding{
				Rule: "no-legacy-router-branch", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel,
				Line:    pkg.Fset.Position(name.Pos()).Line,
				Message: fmt.Sprintf("legacy dual-track router field %q is forbidden", name.Name),
				Fix:     "Route exclusively through s.Store.Router (myui.Router).",
			})
		}
		if isPage && forbiddenPageCallbacks[name.Name] {
			out = append(out, cse.Finding{
				Rule: "no-page-global-bump", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel,
				Line:    pkg.Fset.Position(name.Pos()).Line,
				Message: fmt.Sprintf("cross-page callback field %q is forbidden in gui/pages/...", name.Name),
				Fix:     "Invoke canonical host commands on gui/state.App.",
			})
		}
	}
	return out
}

func checkGUIFuncDeclNode(pkg *packages.Package, node *ast.FuncDecl, rel string, isPage bool) []cse.Finding {
	if node.Name == nil {
		return nil
	}
	name := node.Name.Name
	var out []cse.Finding
	if forbiddenLegacyRouterNames[name] {
		out = append(out, cse.Finding{
			Rule: "no-legacy-router-branch", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel,
			Line:    pkg.Fset.Position(node.Pos()).Line,
			Message: fmt.Sprintf("legacy dual-track router function %q is forbidden", name),
			Fix:     "Render routes exclusively through myui.Router.View.",
		})
	}
	if isPage && (name == "callRPC" || name == "callAsync" || name == "callConnectorRPC") {
		out = append(out, cse.Finding{
			Rule: "no-page-global-bump", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel,
			Line:    pkg.Fset.Position(node.Pos()).Line,
			Message: fmt.Sprintf("per-page RPC wrapper %q is forbidden in gui/pages/...", name),
			Fix:     "Use canonical s.CallOp / s.CallOpVoid on gui/state.App.",
		})
	}
	return out
}

func checkGUICallNode(
	pkg *packages.Package,
	call *ast.CallExpr,
	rel string,
	isPage, isSyncRPC bool,
	aliases map[string]string,
	allows cse.AllowSet,
) []cse.Finding {
	var out []cse.Finding
	if fnName := extractCalledBaseName(call); forbiddenUntypedBridgeCalls[fnName] {
		out = append(out, cse.Finding{
			Rule: "no-untyped-bridge-call", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel,
			Line:    pkg.Fset.Position(call.Pos()).Line,
			Message: fmt.Sprintf("untyped bridge/RPC helper call %s(...) is forbidden under gui/...", fnName),
			Fix:     "Call typed s.Bridge.Call(ctx, protocol.OpXxx, req) / CallVoid directly.",
		})
	}
	if rel != "gui/state/store.go" {
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && len(call.Args) == 0 && forbiddenBridgeSliceGetters[sel.Sel.Name] {
			if isBridgeSliceReceiver(pkg.TypesInfo, sel.X) {
				out = append(out, cse.Finding{
					Rule: "no-direct-bridge-slice-read", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel,
					Line:    pkg.Fset.Position(call.Pos()).Line,
					Message: fmt.Sprintf("direct Bridge.%s() slice read bypasses reactive gui/state.Store", sel.Sel.Name),
					Fix:     fmt.Sprintf("Read s.Store.%s.Get() in reactive scopes or s.Store.%s.Peek() in handlers.", sel.Sel.Name, sel.Sel.Name),
				})
			}
		}
	}
	if isPage {
		out = append(out, checkPageCallExpr(pkg, call, rel)...)
	}
	if isSyncRPC {
		out = append(out, checkNoSyncUIRPCCall(pkg, call, rel, allows)...)
	}
	out = append(out, checkEffectSignalLoop(pkg, call, rel, aliases, allows)...)
	return out
}

func checkPageCallExpr(pkg *packages.Package, call *ast.CallExpr, rel string) []cse.Finding {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	name := sel.Sel.Name
	if name == "Bump" && len(call.Args) != 0 {
		return nil
	}
	if forbiddenPageCalls[name] {
		return []cse.Finding{{
			Rule: "no-page-global-bump", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel,
			Line:    pkg.Fset.Position(call.Pos()).Line,
			Message: fmt.Sprintf("legacy dual-track/global page call %s(...) is forbidden in gui/pages/...", name),
			Fix:     "Use s.BumpLocal, state.TrackLocal, s.TrackSlices, s.IsLiveUI(), and s.CallOp/s.CallOpVoid.",
		}}
	}
	if name == "Push" {
		if inner, ok := sel.X.(*ast.SelectorExpr); ok && inner.Sel.Name == "Router" {
			return []cse.Finding{{
				Rule: "no-page-global-bump", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel,
				Line:    pkg.Fset.Position(call.Pos()).Line,
				Message: "direct Router.Push(...) bypasses App navigation state in gui/pages/...",
				Fix:     "Use s.Navigate(...) or s.NavigateFrom(...).",
			}}
		}
	}
	return nil
}

func checkEffectSignalLoop(
	pkg *packages.Package,
	call *ast.CallExpr,
	rel string,
	aliases map[string]string,
	allows cse.AllowSet,
) []cse.Finding {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Effect" || len(call.Args) != 1 {
		return nil
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || !isMyUIImport(aliases[id.Name]) {
		return nil
	}
	fn, ok := call.Args[0].(*ast.FuncLit)
	if !ok || fn.Body == nil {
		return nil
	}
	reads := make(map[string]bool)
	var out []cse.Finding
	for _, stmt := range fn.Body.List {
		if isConditionalControlStmt(stmt) {
			continue
		}
		out = append(out, scanEffectStmtForSelfWrite(pkg, stmt, rel, reads, allows)...)
	}
	return out
}

func isConditionalControlStmt(stmt ast.Stmt) bool {
	_, isIf := stmt.(*ast.IfStmt)
	_, isSw := stmt.(*ast.SwitchStmt)
	return isIf || isSw
}

func scanEffectStmtForSelfWrite(
	pkg *packages.Package,
	stmt ast.Stmt,
	rel string,
	reads map[string]bool,
	allows cse.AllowSet,
) []cse.Finding {
	var out []cse.Finding
	ast.Inspect(stmt, func(n ast.Node) bool {
		if _, isNested := n.(*ast.FuncLit); isNested {
			return false
		}
		ce, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		csel, ok := ce.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		key := exprSignalPath(csel.X)
		if key == "" {
			return true
		}
		if csel.Sel.Name == "Get" && len(ce.Args) == 0 {
			reads[key] = true
			return true
		}
		if (csel.Sel.Name == "Set" || csel.Sel.Name == "Update") && reads[key] && isSignalWriteCall(typeStringOf(pkg, csel.X), csel.Sel.Name) {
			line := pkg.Fset.Position(ce.Pos()).Line
			if !allows.Allows(line, "effect-signal-loop") {
				out = append(out, cse.Finding{
					Rule: "no-effect-signal-loop", Dimension: cse.DimTopology, Package: pkg.PkgPath, File: rel, Line: line,
					Message: fmt.Sprintf("myui.Effect unconditionally reads and writes %s (.%s), creating a reactive loop", key, csel.Sel.Name),
					Fix:     "Use myui.Memo for derived state, Peek() the target signal, or guard the write behind a change check.",
				})
			}
		}
		return true
	})
	return out
}

func exprSignalPath(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		base := exprSignalPath(e.X)
		if base == "" {
			return ""
		}
		return base + "." + e.Sel.Name
	default:
		return ""
	}
}

func extractCalledBaseName(call *ast.CallExpr) string {
	base := call.Fun
	switch idx := base.(type) {
	case *ast.IndexExpr:
		base = idx.X
	case *ast.IndexListExpr:
		base = idx.X
	}
	switch fn := base.(type) {
	case *ast.SelectorExpr:
		return fn.Sel.Name
	case *ast.Ident:
		return fn.Name
	default:
		return ""
	}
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
	sel, ok := expr.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Bridge"
}

func checkNoPageMutex(pkg *packages.Package, file *ast.File, rel string, aliases map[string]string) []cse.Finding {
	var out []cse.Finding
	emit := func(pos token.Pos, kind, desc string) {
		out = append(out, cse.Finding{
			Rule: "no-page-mutex", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel,
			Line:    pkg.Fset.Position(pos).Line,
			Message: fmt.Sprintf("%s %s is forbidden in UI page/mobile packages (UI thread owns reactive state)", kind, desc),
			Fix:     "Use MyGo Signals/Stores/Draft[T] updated on the UI thread via s.RunAsync/DispatchUI.",
		})
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.StructType:
			if node.Fields != nil {
				for _, f := range node.Fields.List {
					if kind, ok := syncMutexTypeKind(pkg, f.Type, aliases); ok {
						emit(f.Pos(), kind, "struct field")
					}
				}
			}
		case *ast.ValueSpec:
			if node.Type != nil {
				if kind, ok := syncMutexTypeKind(pkg, node.Type, aliases); ok {
					emit(node.Pos(), kind, "var declaration")
				}
			} else {
				for _, val := range node.Values {
					if kind, ok := syncMutexValueKind(pkg, val, aliases); ok {
						emit(val.Pos(), kind, "var declaration")
					}
				}
			}
		case *ast.AssignStmt:
			if node.Tok == token.DEFINE {
				for _, rhs := range node.Rhs {
					if kind, ok := syncMutexValueKind(pkg, rhs, aliases); ok {
						emit(rhs.Pos(), kind, "var declaration")
					}
				}
			}
		}
		return true
	})
	return out
}

func syncMutexTypeKind(pkg *packages.Package, expr ast.Expr, aliases map[string]string) (string, bool) {
	for {
		star, ok := expr.(*ast.StarExpr)
		if !ok {
			break
		}
		expr = star.X
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		if id, ok := sel.X.(*ast.Ident); ok && aliases[id.Name] == "sync" && (sel.Sel.Name == "Mutex" || sel.Sel.Name == "RWMutex") {
			return "sync." + sel.Sel.Name, true
		}
	}
	if pkg != nil && pkg.TypesInfo != nil {
		return syncMutexGoTypeKind(pkg.TypesInfo.TypeOf(expr))
	}
	return "", false
}

func syncMutexValueKind(pkg *packages.Package, expr ast.Expr, aliases map[string]string) (string, bool) {
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.AND {
		expr = unary.X
	}
	switch e := expr.(type) {
	case *ast.CompositeLit:
		if kind, ok := syncMutexTypeKind(pkg, e.Type, aliases); ok {
			return kind, true
		}
	case *ast.CallExpr:
		if id, ok := e.Fun.(*ast.Ident); ok && id.Name == "new" && len(e.Args) == 1 {
			if kind, ok := syncMutexTypeKind(pkg, e.Args[0], aliases); ok {
				return kind, true
			}
		}
	}
	if pkg != nil && pkg.TypesInfo != nil {
		return syncMutexGoTypeKind(pkg.TypesInfo.TypeOf(expr))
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
	if !ok || named.Obj() == nil || named.Obj().Pkg() == nil || named.Obj().Pkg().Path() != "sync" {
		return "", false
	}
	if name := named.Obj().Name(); name == "Mutex" || name == "RWMutex" {
		return "sync." + name, true
	}
	return "", false
}

func checkNoSyncUIRPCCall(pkg *packages.Package, call *ast.CallExpr, rel string, allows cse.AllowSet) []cse.Finding {
	line := pkg.Fset.Position(call.Pos()).Line
	if allows.Allows(line, "sync-ui-rpc") {
		return nil
	}
	base := call.Fun
	switch idx := base.(type) {
	case *ast.IndexExpr:
		base = idx.X
	case *ast.IndexListExpr:
		base = idx.X
	}
	sel, ok := base.(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	if (sel.Sel.Name == "Call" || sel.Sel.Name == "CallVoid" || sel.Sel.Name == "CallRaw") && isBridgeType(typeStringOf(pkg, sel.X)) {
		return []cse.Finding{{
			Rule: "no-sync-ui-rpc", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: line,
			Message: "synchronous Bridge.Call blocks the MyGo UI thread",
			Fix:     "Run typed s.Bridge.Call inside s.RunAsync with a timeout context.",
		}}
	}
	if sel.Sel.Name == "CallRPC" && len(call.Args) > 0 {
		if argCall, ok := call.Args[0].(*ast.CallExpr); ok {
			if argSel, ok := argCall.Fun.(*ast.SelectorExpr); ok && (argSel.Sel.Name == "Background" || argSel.Sel.Name == "TODO") {
				return []cse.Finding{{
					Rule: "no-sync-ui-rpc", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: line,
					Message: fmt.Sprintf("unbounded synchronous CallRPC(context.%s(), ...) risks freezing the UI thread", argSel.Sel.Name),
					Fix:     "Run typed s.Bridge.Call inside s.RunAsync with a timeout-bounded context.",
				}}
			}
		}
	}
	return nil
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
func isClientStoreType(t string) bool {
	return strings.HasSuffix(t, "/state.Store") || strings.HasSuffix(t, ".Store")
}

func isClientAppType(t string) bool {
	return strings.HasSuffix(t, "/state.App") || strings.HasSuffix(t, ".App") ||
		strings.HasSuffix(t, "/desktop.Shell") || strings.HasSuffix(t, ".Shell")
}

func isSignalWriteCall(recvType, method string) bool {
	if (method == "Set" || method == "Update") && strings.Contains(recvType, ".Signal[") {
		return true
	}
	if method == "Bump" && (strings.HasSuffix(recvType, "/desktop.Shell") || strings.HasSuffix(recvType, ".Shell") || strings.HasSuffix(recvType, "/state.App")) {
		return true
	}
	return method == "bump" && strings.Contains(recvType, "ViewState")
}

func isMyUIImport(imp string) bool {
	return imp == "github.com/egoist/mygo/ui" || strings.HasSuffix(imp, "/ui")
}
func isStyleImport(imp string) bool {
	return imp == "github.com/egoist/mygo/style" || strings.HasSuffix(imp, "/style")
}
func isDesignImport(imp string) bool { return strings.HasSuffix(imp, "/gui/design") }

func checkTypographySSOT(pkg *packages.Package, file *ast.File, rel string, aliases map[string]string, allows cse.AllowSet) []cse.Finding {
	isTokens := rel == "gui/design/tokens.go"
	var out []cse.Finding
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.CallExpr:
			out = append(out, checkTypographyCall(pkg, node, rel, isTokens, aliases, allows)...)
		case *ast.KeyValueExpr:
			if isTokens {
				out = append(out, checkTokensPingFangOrder(pkg, node, rel)...)
			}
		}
		return true
	})
	return out
}

func checkTypographyCall(
	pkg *packages.Package,
	call *ast.CallExpr,
	rel string,
	isTokens bool,
	aliases map[string]string,
	allows cse.AllowSet,
) []cse.Finding {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || len(call.Args) == 0 {
		return nil
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || !strings.HasSuffix(aliases[id.Name], "/style") {
		return nil
	}
	line := pkg.Fset.Position(call.Pos()).Line
	switch sel.Sel.Name {
	case "Font":
		if !isTokens {
			if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING && !allows.Allows(line, "raw-font") {
				return []cse.Finding{{
					Rule: "ui-typography-ssot", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: line,
					Message: fmt.Sprintf("raw font family literal %s bypasses DefaultTypography", lit.Value),
					Fix:     "Use design.DefaultTypography.Sans / Mono / TerminalMono.",
				}}
			}
		}
	case "FontWeight":
		if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.INT {
			if w, err := strconv.Atoi(lit.Value); err == nil && !allows.Allows(line, "font-weight") {
				msg := fmt.Sprintf("raw style.FontWeight(%d) bypasses design typography tokens", w)
				if w >= 700 {
					msg = fmt.Sprintf("style.FontWeight(%d) exceeds desktop chrome cap (600)", w)
				}
				return []cse.Finding{{
					Rule: "ui-typography-ssot", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: line,
					Message: msg,
					Fix:     "Use design.Text/Ellipsis or design.FontWeightRegular/Medium/Semibold (or //cse:allow font-weight).",
				}}
			}
		}
	}
	return nil
}

func checkTokensPingFangOrder(pkg *packages.Package, kv *ast.KeyValueExpr, rel string) []cse.Finding {
	kIdent, ok := kv.Key.(*ast.Ident)
	if !ok || kIdent.Name != "Sans" {
		return nil
	}
	val, ok := stringLiteralArg(kv.Value)
	if !ok {
		return nil
	}
	sysIdx := strings.Index(val, "system-ui")
	pfIdx := strings.Index(val, "PingFang SC")
	if sysIdx >= 0 && pfIdx > sysIdx {
		return []cse.Finding{{
			Rule: "ui-typography-ssot", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel,
			Line:    pkg.Fset.Position(kv.Pos()).Line,
			Message: `DefaultTypography.Sans must not place "PingFang SC" after "system-ui"`,
			Fix:     `Drop explicit "PingFang SC" so CoreText cascades natively from system-ui to .PingFangUITextSC.`,
		}}
	}
	return nil
}

func checkDarwinFontSmoothingInit(pkg *packages.Package, file *ast.File, rel string) []cse.Finding {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name.Name != "init" || fn.Body == nil {
			continue
		}
		found := false
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "DisableDefaultFontSmoothing" {
					found = true
					return false
				}
			}
			return true
		})
		if found {
			return nil
		}
	}
	return []cse.Finding{{
		Rule: "ui-typography-ssot", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: 1,
		Message: "appicon_darwin.go must call DisableDefaultFontSmoothing() from init()",
		Fix:     "Invoke DisableDefaultFontSmoothing() inside func init() before text.Shared().",
	}}
}

func checkRenderFunctions(pkg *packages.Package, file *ast.File, rel string, aliases map[string]string, allows cse.AllowSet) []cse.Finding {
	var out []cse.Finding
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		if strings.HasPrefix(fn.Name.Name, "render") || fn.Name.Name == "View" {
			out = append(out, walkRenderNode(pkg, fn.Body, rel, aliases, allows)...)
		}
	}
	return out
}

func walkRenderNode(pkg *packages.Package, root ast.Node, rel string, aliases map[string]string, allows cse.AllowSet) []cse.Finding {
	if root == nil {
		return nil
	}
	var out []cse.Finding
	ast.Inspect(root, func(cur ast.Node) bool {
		if cur == nil {
			return false
		}
		switch node := cur.(type) {
		case *ast.KeyValueExpr:
			if _, isFn := node.Value.(*ast.FuncLit); isFn {
				return false
			}
		case *ast.AssignStmt:
			for _, rhs := range node.Rhs {
				if _, isFn := rhs.(*ast.FuncLit); isFn {
					return false
				}
			}
		case *ast.CallExpr:
			out = append(out, inspectRenderCall(pkg, node, rel, aliases, allows)...)
			if shouldSkipRenderFuncLitArgs(node) {
				if sel, ok := node.Fun.(*ast.SelectorExpr); ok {
					out = append(out, walkRenderNode(pkg, sel.X, rel, aliases, allows)...)
				}
				for _, arg := range node.Args {
					if _, isFn := arg.(*ast.FuncLit); !isFn {
						out = append(out, walkRenderNode(pkg, arg, rel, aliases, allows)...)
					}
				}
				return false
			}
		}
		return true
	})
	return out
}

func inspectRenderCall(pkg *packages.Package, call *ast.CallExpr, rel string, aliases map[string]string, allows cse.AllowSet) []cse.Finding {
	line := pkg.Fset.Position(call.Pos()).Line
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		if fun.Name == "SpawnProjectTerminal" && !allows.Allows(line, "sync-io-in-render") {
			return []cse.Finding{{
				Rule: "no-sync-io-in-render", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: line,
				Message: "synchronous SpawnProjectTerminal inside UI render function",
				Fix:     "Spawn PTY asynchronously via TaskGroup.Go and wake UI.",
			}}
		}
	case *ast.SelectorExpr:
		return inspectRenderSelectorCall(pkg, fun, line, rel, aliases, allows)
	}
	return nil
}

func inspectRenderSelectorCall(
	pkg *packages.Package,
	fun *ast.SelectorExpr,
	line int,
	rel string,
	aliases map[string]string,
	allows cse.AllowSet,
) []cse.Finding {
	var out []cse.Finding
	if id, ok := fun.X.(*ast.Ident); ok && !allows.Allows(line, "sync-io-in-render") {
		if isSyncRenderPkgCall(aliases[id.Name], fun.Sel.Name) {
			out = append(out, cse.Finding{
				Rule: "no-sync-io-in-render", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: line,
				Message: fmt.Sprintf("synchronous %s.%s inside UI render function", id.Name, fun.Sel.Name),
				Fix:     "Run I/O asynchronously off the UI thread.",
			})
		}
	}
	recvType := typeStringOf(pkg, fun.X)
	if (fun.Sel.Name == "Call" || fun.Sel.Name == "CallVoid" || fun.Sel.Name == "CallRaw") && isBridgeType(recvType) && !allows.Allows(line, "sync-io-in-render") {
		out = append(out, cse.Finding{
			Rule: "no-sync-io-in-render", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: line,
			Message: "synchronous Bridge.Call inside UI render function",
			Fix:     "Trigger RPCs from an event handler or background TaskGroup.",
		})
	}
	if isSignalWriteCall(recvType, fun.Sel.Name) && !allows.Allows(line, "signal-write-in-render") {
		out = append(out, cse.Finding{
			Rule: "no-signal-write-in-render", Dimension: cse.DimTopology, Package: pkg.PkgPath, File: rel, Line: line,
			Message: fmt.Sprintf("UI signal/bump mutation (.%s) inside render function", fun.Sel.Name),
			Fix:     "Move signal writes into event handlers or Host.Update.",
		})
	}
	return out
}

func isSyncRenderPkgCall(impPath, method string) bool {
	if impPath == "os/exec" {
		return method == "Command" || method == "CommandContext"
	}
	if impPath == "os" {
		return method == "ReadFile" || method == "ReadDir" || method == "Stat"
	}
	return strings.HasSuffix(impPath, "/pkg/vfs") && method == "Walk"
}

func shouldSkipRenderFuncLitArgs(call *ast.CallExpr) bool {
	if _, isIIFE := call.Fun.(*ast.FuncLit); isIIFE {
		return false
	}
	switch extractCalledBaseName(call) {
	case "Children", "Toolbar", "Card", "TapCard", "ColumnWell", "PopoverSurface", "Draw":
		return false
	}
	for _, arg := range call.Args {
		if _, isFn := arg.(*ast.FuncLit); isFn {
			return true
		}
	}
	return false
}

func checkTaskGroupSignalSafety(pkg *packages.Package, file *ast.File, rel string, allows cse.AllowSet) []cse.Finding {
	var out []cse.Finding
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Go" || !isTaskGroupType(typeStringOf(pkg, sel.X)) {
			return true
		}
		fnLit, ok := call.Args[1].(*ast.FuncLit)
		if !ok || fnLit.Body == nil {
			return true
		}
		out = append(out, scanGoroutineBodySignalWrites(pkg, fnLit.Body, rel, allows)...)
		return true
	})
	return out
}

func scanGoroutineBodySignalWrites(pkg *packages.Package, body *ast.BlockStmt, rel string, allows cse.AllowSet) []cse.Finding {
	var out []cse.Finding
	ast.Inspect(body, func(inner ast.Node) bool {
		icall, ok := inner.(*ast.CallExpr)
		if !ok {
			return true
		}
		isel, ok := icall.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		recv := typeStringOf(pkg, isel.X)
		if (isel.Sel.Name == "Update" && isHostType(recv)) ||
			(isel.Sel.Name == "DispatchUI" && isClientStoreType(recv)) ||
			(isel.Sel.Name == "UpdateOnMain" && isClientAppType(recv)) {
			return false
		}
		if isSignalWriteCall(recv, isel.Sel.Name) {
			line := pkg.Fset.Position(icall.Pos()).Line
			if !allows.Allows(line, "off-thread-signal") {
				out = append(out, cse.Finding{
					Rule: "no-ui-signal-in-goroutine", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel, Line: line,
					Message: fmt.Sprintf("off-thread UI signal/bump mutation (.%s) inside TaskGroup.Go", isel.Sel.Name),
					Fix:     "Use s.Host.Update, s.Store.DispatchUI, or s.UpdateOnMain to marshal onto the UI thread.",
				})
			}
		}
		return true
	})
	return out
}

func checkNoInlineBilingual(pkg *packages.Package, file *ast.File, rel string, allows cse.AllowSet) []cse.Finding {
	var out []cse.Finding
	ast.Inspect(file, func(n ast.Node) bool {
		ce, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		line := pkg.Fset.Position(ce.Pos()).Line
		if allows.Allows(line, "inline-bilingual") {
			return true
		}
		switch fn := ce.Fun.(type) {
		case *ast.Ident:
			if fn.Name == "nfTr" {
				out = append(out, cse.Finding{
					Rule: "no-inline-bilingual", Dimension: cse.DimLexicon, Package: pkg.PkgPath, File: rel, Line: line,
					Message: "inline bilingual helper nfTr(...) is forbidden",
					Fix:     "Use generated vibevalley.dev/vibevalley/locales accessors and run `make i18n-gen`.",
				})
			}
		case *ast.SelectorExpr:
			if (fn.Sel.Name == "L" && len(ce.Args) == 2) || fn.Sel.Name == "Tr" {
				out = append(out, cse.Finding{
					Rule: "no-inline-bilingual", Dimension: cse.DimLexicon, Package: pkg.PkgPath, File: rel, Line: line,
					Message: fmt.Sprintf("inline bilingual helper .%s(...) is forbidden", fn.Sel.Name),
					Fix:     "Use generated vibevalley.dev/vibevalley/locales accessors and run `make i18n-gen`.",
				})
			}
		}
		return true
	})
	return out
}

func checkNoUIGlyphChars(pkg *packages.Package, file *ast.File, rel string, allows cse.AllowSet) []cse.Finding {
	var out []cse.Finding
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.BasicLit:
			val, ok := stringLiteralArg(node)
			if !ok || val == "" {
				return true
			}
			line := pkg.Fset.Position(node.Pos()).Line
			if !allows.Allows(line, "ui-glyph") {
				if r, bad := cse.FindForbiddenUIGlyph(val); bad {
					out = append(out, cse.Finding{
						Rule: "no-ui-glyph-chars", Dimension: cse.DimLexicon, Package: pkg.PkgPath, File: rel, Line: line,
						Message: fmt.Sprintf("UI string literal contains Unicode glyph %q (U+%04X)", string(r), r),
						Fix:     "Use design.Icon(...) or ActionButtonWithIcon(...) instead of Unicode glyph characters.",
					})
				}
			}
		case *ast.CallExpr:
			callName := extractCalledBaseName(node)
			if (callName != "ActionButton" && callName != "Text") || len(node.Args) == 0 {
				return true
			}
			val, ok := stringLiteralArg(node.Args[0])
			if !ok || !isStandaloneSymbolText(val) {
				return true
			}
			line := pkg.Fset.Position(node.Args[0].Pos()).Line
			if !allows.Allows(line, "ui-glyph") {
				out = append(out, cse.Finding{
					Rule: "no-ui-glyph-chars", Dimension: cse.DimLexicon, Package: pkg.PkgPath, File: rel, Line: line,
					Message: fmt.Sprintf("%s(%q) uses a standalone symbol character instead of a vector icon", callName, val),
					Fix:     "Use design.Icon / IconButton / Checkbox instead of text symbol controls.",
				})
			}
		}
		return true
	})
	return out
}

func isStandaloneSymbolText(s string) bool {
	switch s {
	case "×", "+", "−", "[ ]", "[x]":
		return true
	default:
		return false
	}
}

func checkNoSwallowedTypingShortcut(pkg *packages.Package, file *ast.File, rel string, aliases map[string]string) []cse.Finding {
	var out []cse.Finding
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "OnShortcut" || !isBareOrShiftMod(call.Args[0], aliases) {
			return true
		}
		if keyName, bad := printableUIKey(call.Args[1], aliases); bad {
			out = append(out, cse.Finding{
				Rule: "no-swallowed-typing-shortcut", Dimension: cse.DimRuntime, Package: pkg.PkgPath, File: rel,
				Line:    pkg.Fset.Position(call.Pos()).Line,
				Message: fmt.Sprintf("OnShortcut with bare/Shift modifier on printable key %s swallows text input while editing", keyName),
				Fix:     "Use gui/design.OnKeyOutsideText(...) or check FocusTakesText().",
			})
		}
		return true
	})
	return out
}

func isBareOrShiftMod(expr ast.Expr, aliases map[string]string) bool {
	switch e := expr.(type) {
	case *ast.BasicLit:
		return e.Kind == token.INT && e.Value == "0"
	case *ast.SelectorExpr:
		if id, ok := e.X.(*ast.Ident); ok && isMyUIImport(aliases[id.Name]) {
			return e.Sel.Name == "Shift"
		}
	}
	return false
}

func printableUIKey(expr ast.Expr, aliases map[string]string) (string, bool) {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || !isMyUIImport(aliases[id.Name]) {
		return "", false
	}
	name := sel.Sel.Name
	if len(name) == 4 && strings.HasPrefix(name, "Key") {
		ch := name[3]
		if (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') {
			return name, true
		}
	}
	switch name {
	case "KeySlash", "KeySpace", "KeyMinus", "KeyEqual", "KeyBracketLeft", "KeyBracketRight",
		"KeyBackslash", "KeySemicolon", "KeyApostrophe", "KeyGrave", "KeyComma", "KeyPeriod":
		return name, true
	default:
		return "", false
	}
}
