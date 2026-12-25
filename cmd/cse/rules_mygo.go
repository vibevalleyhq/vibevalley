package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"strings"

	"golang.org/x/tools/go/packages"

	"vibevalley.dev/vibevalley/pkg/cse"
)

const mygoUIImportPath = "github.com/egoist/mygo/ui"

func registerVibeValleyMyGoRules(reg *cse.Registry) {
	reg.Register(
		cse.RuleSpec{ID: "no-raw-myui-control", Dimension: cse.DimRuntime, Scope: "gui/pages/*, gui/mobile/*, gui/components/*", AllowTag: "raw-myui-control", Description: "Routes form and text input widgets through gui/design controls."},
		cse.RuleSpec{ID: "no-dynamic-in-design", Dimension: cse.DimRuntime, Scope: "gui/design", AllowTag: "dynamic-in-design", Description: "Forbids myui.Dynamic inside Ring-0 gui/design primitives (except PersistentScroll)."},
		cse.RuleSpec{ID: "no-textinput-in-dynamic", Dimension: cse.DimRuntime, Scope: "gui/*", AllowTag: "textinput-in-dynamic", Description: "Forbids mounting text inputs inside myui.Dynamic where updates destroy focus, caret, and IME state."},
		cse.RuleSpec{ID: "no-scroll-in-dynamic", Dimension: cse.DimRuntime, Scope: "gui/*", AllowTag: "scroll-in-dynamic", Description: "Forbids mounting scroll views inside myui.Dynamic without a persistent TrackScroll state."},
		cse.RuleSpec{ID: "no-local-const-style-of", Dimension: cse.DimRuntime, Scope: "gui/*", AllowTag: "dynamic-style-of", Description: "Requires hoisting static style.Of(...) bundles to package-level vars."},
		cse.RuleSpec{ID: "no-hover-signal-write", Dimension: cse.DimTopology, Scope: "gui/*", AllowTag: "hover-signal", Description: "Forbids mutating UI Signals inside OnHover callbacks in favor of declarative style.Hover/GroupHover."},
		cse.RuleSpec{ID: "no-menu-trigger-scope-mismatch", Dimension: cse.DimRuntime, Scope: "gui/*", AllowTag: "menu-trigger-scope", Description: "Requires configuring Menu/Select/Disclosure Trigger in the same container closure where constructed."},
		cse.RuleSpec{ID: "row-base-style-direction", Dimension: cse.DimRuntime, Scope: "gui/*", AllowTag: "row-base-style-direction", Description: "Requires myui.Row().BaseStyle(...) to include style.Direction(style.Horizontal)."},
		cse.RuleSpec{ID: "no-leaked-tester", Dimension: cse.DimRuntime, Scope: "gui/**/*_test.go, tests/**/*_test.go", AllowTag: "leaked-tester", Description: "Requires closing myui.NewTester / NewTesterWith within the enclosing test scope."},
	)
}

type mygoFileCtx struct {
	pkg       *packages.Package
	rel       string
	rp        string
	isDesign  bool
	isControl bool
	aliases   map[string]string
	allows    cse.AllowSet
}

func (c mygoFileCtx) isMyUI(id *ast.Ident) bool { return id != nil && isMyUIImport(c.aliases[id.Name]) }
func (c mygoFileCtx) isStyle(id *ast.Ident) bool {
	return id != nil && isStyleImport(c.aliases[id.Name])
}
func (c mygoFileCtx) isDesignPkg(id *ast.Ident) bool {
	return id != nil && isDesignImport(c.aliases[id.Name])
}

func checkMyGoIdiomsFile(
	pkg *packages.Package,
	file *ast.File,
	rp, rel string,
	aliases map[string]string,
	allows cse.AllowSet,
) []cse.Finding {
	mctx := mygoFileCtx{
		pkg:       pkg,
		rel:       rel,
		rp:        rp,
		isDesign:  cse.IsPkgOrSub(rp, "gui/design"),
		isControl: cse.IsPkgOrSub(rp, "gui/pages") || cse.IsPkgOrSub(rp, "gui/mobile") || cse.IsPkgOrSub(rp, "gui/components"),
		aliases:   aliases,
		allows:    allows,
	}
	var out []cse.Finding
	for _, decl := range file.Decls {
		fnDecl, ok := decl.(*ast.FuncDecl)
		if !ok || fnDecl.Body == nil {
			continue
		}
		out = append(out, checkMyGoFuncBody(mctx, fnDecl)...)
		out = append(out, checkMenuTriggerScopes(mctx, fnDecl)...)
	}
	out = append(out, checkRowBaseStyleDirection(mctx, file)...)
	return out
}

func checkMyGoFuncBody(mctx mygoFileCtx, fnDecl *ast.FuncDecl) []cse.Finding {
	localClosures := collectAssignedFuncLits(fnDecl.Body)
	var out []cse.Finding

	ast.Inspect(fnDecl.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		line := mctx.pkg.Fset.Position(call.Pos()).Line
		if dynFn, ok := mctx.matchDynamicCall(call, localClosures); ok {
			if mctx.isDesign && fnDecl.Name.Name != "PersistentScroll" && !mctx.allows.Allows(line, "dynamic-in-design") {
				out = append(out, cse.Finding{
					Rule: "no-dynamic-in-design", Dimension: cse.DimRuntime, Package: mctx.pkg.PkgPath, File: mctx.rel, Line: line,
					Message: fmt.Sprintf("myui.Dynamic inside Ring-0 gui/design (%s) causes subtree teardown on state changes", fnDecl.Name.Name),
					Fix:     "Use myui.Show, myui.NewSelector, style.Checked/Hover, or IconReactive.",
				})
			}
			out = append(out, walkMyGoDynamicBody(mctx, dynFn.Body, line, collectTrackedScrollNodes(mctx, dynFn.Body))...)
		}
		out = append(out, checkLocalConstStyleOf(mctx, call, line)...)
		if mctx.isControl {
			out = append(out, checkRawMyUIControl(mctx, call, line)...)
		}
		out = append(out, checkHoverSignalWrite(mctx, call)...)
		return true
	})
	return out
}

func collectAssignedFuncLits(body *ast.BlockStmt) map[string]*ast.FuncLit {
	closures := make(map[string]*ast.FuncLit)
	ast.Inspect(body, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for i, lhs := range as.Lhs {
			if id, ok := lhs.(*ast.Ident); ok && i < len(as.Rhs) {
				if fl, ok := as.Rhs[i].(*ast.FuncLit); ok {
					closures[id.Name] = fl
				}
			}
		}
		return true
	})
	return closures
}

func (c mygoFileCtx) matchDynamicCall(call *ast.CallExpr, closures map[string]*ast.FuncLit) (*ast.FuncLit, bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Dynamic" || len(call.Args) != 1 {
		return nil, false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || !c.isMyUI(id) {
		return nil, false
	}
	switch arg := call.Args[0].(type) {
	case *ast.FuncLit:
		return arg, arg.Body != nil
	case *ast.Ident:
		fn := closures[arg.Name]
		return fn, fn != nil && fn.Body != nil
	default:
		return nil, false
	}
}

func (c mygoFileCtx) matchTextInputCall(call *ast.CallExpr) (string, bool) {
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		id, ok := fun.X.(*ast.Ident)
		if !ok {
			return "", false
		}
		if c.isMyUI(id) && isMyUITextInputName(fun.Sel.Name) {
			return id.Name + "." + fun.Sel.Name, true
		}
		if c.isDesignPkg(id) && isDesignTextInputName(fun.Sel.Name) {
			return id.Name + "." + fun.Sel.Name, true
		}
	case *ast.Ident:
		if c.isDesign && isDesignTextInputName(fun.Name) {
			return fun.Name, true
		}
	}
	return "", false
}

func isMyUITextInputName(name string) bool {
	return name == "TextInput" || name == "TextInputBase" || name == "TextArea" || name == "TextAreaBase"
}

func isDesignTextInputName(name string) bool {
	switch name {
	case "TextField", "Input", "Textarea", "BareInput", "BareTextArea", "HeadlessInput", "HeadlessTextArea", "SearchField", "SearchFieldWithHint", "SearchFieldWithOptions":
		return true
	default:
		return false
	}
}

func (c mygoFileCtx) matchScrollCall(call *ast.CallExpr) (name string, isPersistentHelper bool, ok bool) {
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		id, isID := fun.X.(*ast.Ident)
		if !isID {
			return "", false, false
		}
		fn := fun.Sel.Name
		if c.isMyUI(id) && (fn == "ScrollView" || fn == "List" || fn == "Tree" || fn == "Table" || fn == "GridView") {
			return id.Name + "." + fn, false, true
		}
		if c.isDesignPkg(id) && (fn == "ScrollContainer" || fn == "PersistentScroll") {
			return id.Name + "." + fn, fn == "PersistentScroll", true
		}
		if fn == "PersistentScroll" {
			return id.Name + "." + fn, true, true
		}
	case *ast.Ident:
		if c.isDesign && (fun.Name == "ScrollContainer" || fun.Name == "PersistentScroll") {
			return fun.Name, fun.Name == "PersistentScroll", true
		}
	}
	return "", false, false
}

func collectTrackedScrollNodes(mctx mygoFileCtx, root ast.Node) map[*ast.CallExpr]bool {
	tracked := make(map[*ast.CallExpr]bool)
	if root == nil {
		return tracked
	}
	varCalls := make(map[string][]*ast.CallExpr)

	var findScrollInChain func(expr ast.Expr) *ast.CallExpr
	findScrollInChain = func(expr ast.Expr) *ast.CallExpr {
		ce, ok := expr.(*ast.CallExpr)
		if !ok {
			return nil
		}
		if _, _, isScroll := mctx.matchScrollCall(ce); isScroll {
			return ce
		}
		if sel, ok := ce.Fun.(*ast.SelectorExpr); ok {
			return findScrollInChain(sel.X)
		}
		return nil
	}

	ast.Inspect(root, func(cur ast.Node) bool {
		switch st := cur.(type) {
		case *ast.AssignStmt:
			for i, lhs := range st.Lhs {
				if id, ok := lhs.(*ast.Ident); ok && i < len(st.Rhs) {
					if sc := findScrollInChain(st.Rhs[i]); sc != nil {
						varCalls[id.Name] = append(varCalls[id.Name], sc)
					}
				}
			}
		case *ast.CallExpr:
			if sel, ok := st.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "TrackScroll" {
				if sc := findScrollInChain(sel.X); sc != nil {
					tracked[sc] = true
				}
				if vn := chainRootIdent(sel.X); vn != "" {
					for _, sc := range varCalls[vn] {
						tracked[sc] = true
					}
				}
			}
		}
		return true
	})
	return tracked
}

func chainRootIdent(expr ast.Expr) string {
	for {
		switch e := expr.(type) {
		case *ast.Ident:
			return e.Name
		case *ast.SelectorExpr:
			expr = e.X
		case *ast.CallExpr:
			sel, ok := e.Fun.(*ast.SelectorExpr)
			if !ok {
				return ""
			}
			expr = sel.X
		default:
			return ""
		}
	}
}

func walkMyGoDynamicBody(mctx mygoFileCtx, root ast.Node, dynLine int, tracked map[*ast.CallExpr]bool) []cse.Finding {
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
			line := mctx.pkg.Fset.Position(node.Pos()).Line
			if name, ok := mctx.matchTextInputCall(node); ok && !mctx.allows.Allows(line, "textinput-in-dynamic") && !mctx.allows.Allows(dynLine, "textinput-in-dynamic") {
				out = append(out, cse.Finding{
					Rule: "no-textinput-in-dynamic", Dimension: cse.DimRuntime, Package: mctx.pkg.PkgPath, File: mctx.rel, Line: line,
					Message: fmt.Sprintf("%s mounted inside myui.Dynamic (line %d) destroys focus, caret, and IME state on updates", name, dynLine),
					Fix:     "Mount text inputs outside myui.Dynamic, or use myui.Show / myui.DynamicOn.",
				})
			}
			if name, isHelper, ok := mctx.matchScrollCall(node); ok && (isHelper || !tracked[node]) && !mctx.allows.Allows(line, "scroll-in-dynamic") && !mctx.allows.Allows(dynLine, "scroll-in-dynamic") {
				out = append(out, cse.Finding{
					Rule: "no-scroll-in-dynamic", Dimension: cse.DimRuntime, Package: mctx.pkg.PkgPath, File: mctx.rel, Line: line,
					Message: fmt.Sprintf("%s mounted inside myui.Dynamic (line %d) without TrackScroll resets scroll position", name, dynLine),
					Fix:     "Mount ScrollView outside myui.Dynamic, or bind a persistent *myui.ScrollState via .TrackScroll(state).",
				})
			}
			if _, isIIFE := node.Fun.(*ast.FuncLit); !isIIFE && isDeferredEventCall(extractCalledBaseName(node)) {
				if sel, ok := node.Fun.(*ast.SelectorExpr); ok {
					out = append(out, walkMyGoDynamicBody(mctx, sel.X, dynLine, tracked)...)
				}
				for _, arg := range node.Args {
					if _, isFn := arg.(*ast.FuncLit); !isFn {
						out = append(out, walkMyGoDynamicBody(mctx, arg, dynLine, tracked)...)
					}
				}
				return false
			}
		}
		return true
	})
	return out
}

func checkLocalConstStyleOf(mctx mygoFileCtx, call *ast.CallExpr, line int) []cse.Finding {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Of" || call.Ellipsis.IsValid() {
		return nil
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || !mctx.isStyle(id) || mctx.allows.Allows(line, "dynamic-style-of") {
		return nil
	}
	msg := "style.Of(...) allocated inside function body instead of package-level var"
	if len(call.Args) == 1 {
		msg = "redundant style.Of(singleAttr) inside function body; return the style.Attr directly or hoist to package-level var"
	}
	return []cse.Finding{{
		Rule: "no-local-const-style-of", Dimension: cse.DimRuntime, Package: mctx.pkg.PkgPath, File: mctx.rel, Line: line,
		Message: msg,
		Fix:     "Hoist static style.Of(...) bundles to package-level vars or use style.Of(attrs...) for runtime slices.",
	}}
}

func checkRawMyUIControl(mctx mygoFileCtx, call *ast.CallExpr, line int) []cse.Finding {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || !mctx.isMyUI(id) || mctx.allows.Allows(line, "raw-myui-control") {
		return nil
	}
	switch sel.Sel.Name {
	case "TextInput", "TextInputBase", "TextArea", "TextAreaBase", "Switch", "Checkbox", "Slider", "Select":
		return []cse.Finding{{
			Rule: "no-raw-myui-control", Dimension: cse.DimRuntime, Package: mctx.pkg.PkgPath, File: mctx.rel, Line: line,
			Message: fmt.Sprintf("raw %s.%s call bypasses gui/design framework buffer", id.Name, sel.Sel.Name),
			Fix:     "Use gui/design controls (TextField, BareInput, Textarea, BareTextArea, Switch).",
		}}
	}
	return nil
}

func checkHoverSignalWrite(mctx mygoFileCtx, call *ast.CallExpr) []cse.Finding {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "OnHover" || len(call.Args) != 1 {
		return nil
	}
	fnLit, ok := call.Args[0].(*ast.FuncLit)
	if !ok || fnLit.Body == nil {
		return nil
	}
	var out []cse.Finding
	ast.Inspect(fnLit.Body, func(inner ast.Node) bool {
		icall, ok := inner.(*ast.CallExpr)
		if !ok {
			return true
		}
		isel, ok := icall.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if isSignalWriteCall(typeStringOf(mctx.pkg, isel.X), isel.Sel.Name) {
			iline := mctx.pkg.Fset.Position(icall.Pos()).Line
			if !mctx.allows.Allows(iline, "hover-signal") {
				out = append(out, cse.Finding{
					Rule: "no-hover-signal-write", Dimension: cse.DimTopology, Package: mctx.pkg.PkgPath, File: mctx.rel, Line: iline,
					Message: fmt.Sprintf("OnHover callback mutates UI signal/bump (.%s) instead of declarative style.Hover/GroupHover", isel.Sel.Name),
					Fix:     "Use declarative style.Hover(...) or Row().Group() + style.GroupHover(...).",
				})
			}
		}
		return true
	})
	return out
}

type triggerBinding struct {
	scope ast.Node
	line  int
	ctor  string
}

func checkMenuTriggerScopes(mctx mygoFileCtx, fnDecl *ast.FuncDecl) []cse.Finding {
	bindings := make(map[string]triggerBinding)
	var out []cse.Finding

	var walkScope func(node, scope ast.Node)
	walkScope = func(node, scope ast.Node) {
		if node == nil {
			return
		}
		ast.Inspect(node, func(cur ast.Node) bool {
			if cur == nil {
				return false
			}
			if fl, ok := cur.(*ast.FuncLit); ok && cur != node {
				walkScope(fl.Body, fl)
				return false
			}
			switch st := cur.(type) {
			case *ast.AssignStmt:
				recordMenuTriggerAssign(mctx, st, scope, bindings)
			case *ast.SelectorExpr:
				if f := checkMenuTriggerUse(mctx, st, scope, bindings); f != nil {
					out = append(out, *f)
				}
			}
			return true
		})
	}
	walkScope(fnDecl.Body, fnDecl)
	return out
}

func recordMenuTriggerAssign(mctx mygoFileCtx, st *ast.AssignStmt, scope ast.Node, bindings map[string]triggerBinding) {
	if len(st.Lhs) != 1 || len(st.Rhs) != 1 {
		return
	}
	lhs, ok := st.Lhs[0].(*ast.Ident)
	if !ok {
		return
	}
	if ce, ok := st.Rhs[0].(*ast.CallExpr); ok {
		if ctor, ok := mctx.matchTriggerCtor(ce); ok {
			bindings[lhs.Name] = triggerBinding{
				scope: scope,
				line:  mctx.pkg.Fset.Position(ce.Pos()).Line,
				ctor:  ctor,
			}
			return
		}
	}
	delete(bindings, lhs.Name)
}

func checkMenuTriggerUse(mctx mygoFileCtx, sel *ast.SelectorExpr, scope ast.Node, bindings map[string]triggerBinding) *cse.Finding {
	if sel.Sel.Name != "Trigger" {
		return nil
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return nil
	}
	b, exists := bindings[id.Name]
	if !exists || b.scope == scope {
		return nil
	}
	tline := mctx.pkg.Fset.Position(sel.Pos()).Line
	if mctx.allows.Allows(tline, "menu-trigger-scope") || mctx.allows.Allows(b.line, "menu-trigger-scope") {
		return nil
	}
	return &cse.Finding{
		Rule: "no-menu-trigger-scope-mismatch", Dimension: cse.DimRuntime, Package: mctx.pkg.PkgPath, File: mctx.rel, Line: tline,
		Message: fmt.Sprintf("%s.Trigger configured in a different closure than %s (line %d)", id.Name, b.ctor, b.line),
		Fix:     "Call " + b.ctor + "(...) inside the same container closure right before configuring Trigger.",
	}
}

func (c mygoFileCtx) matchTriggerCtor(call *ast.CallExpr) (string, bool) {
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		id, ok := fun.X.(*ast.Ident)
		if !ok {
			return "", false
		}
		if c.isMyUI(id) && (fun.Sel.Name == "MenuBase" || fun.Sel.Name == "SelectBase" || fun.Sel.Name == "DisclosureBase") {
			return id.Name + "." + fun.Sel.Name, true
		}
		if c.isDesignPkg(id) && (fun.Sel.Name == "Menu" || fun.Sel.Name == "Disclosure") {
			return id.Name + "." + fun.Sel.Name, true
		}
	case *ast.Ident:
		if c.isDesign && (fun.Name == "Menu" || fun.Name == "Disclosure") {
			return fun.Name, true
		}
	}
	return "", false
}

func checkRowBaseStyleDirection(mctx mygoFileCtx, file *ast.File) []cse.Finding {
	varDecls := collectPackageVarExprs(mctx.pkg)
	var out []cse.Finding

	ast.Inspect(file, func(n ast.Node) bool {
		ce, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := ce.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "BaseStyle" || !mctx.isRowChainRoot(sel.X) {
			return true
		}
		for _, arg := range ce.Args {
			if mctx.exprSetsDirection(arg, varDecls, make(map[string]bool)) {
				return true
			}
		}
		line := mctx.pkg.Fset.Position(ce.Pos()).Line
		if !mctx.allows.Allows(line, "row-base-style-direction") {
			out = append(out, cse.Finding{
				Rule: "row-base-style-direction", Dimension: cse.DimRuntime, Package: mctx.pkg.PkgPath, File: mctx.rel, Line: line,
				Message: "myui.Row().BaseStyle(...) omits style.Direction(style.Horizontal) and will lay out vertically",
				Fix:     "Include style.Direction(style.Horizontal) in BaseStyle (or use .Style(...)).",
			})
		}
		return true
	})
	return out
}

func collectPackageVarExprs(pkg *packages.Package) map[string]ast.Expr {
	vars := make(map[string]ast.Expr)
	for _, f := range pkg.Syntax {
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, spec := range gd.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, name := range vs.Names {
					if i < len(vs.Values) {
						vars[name.Name] = vs.Values[i]
					}
				}
			}
		}
	}
	return vars
}

func (c mygoFileCtx) isRowChainRoot(expr ast.Expr) bool {
	for {
		ce, ok := expr.(*ast.CallExpr)
		if !ok {
			return false
		}
		sel, ok := ce.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		if id, ok := sel.X.(*ast.Ident); ok && c.isMyUI(id) && sel.Sel.Name == "Row" {
			return true
		}
		expr = sel.X
	}
}

func (c mygoFileCtx) exprSetsDirection(expr ast.Expr, vars map[string]ast.Expr, seen map[string]bool) bool {
	switch e := expr.(type) {
	case *ast.CallExpr:
		return c.callExprSetsDirection(e, vars, seen)
	case *ast.Ident:
		if seen[e.Name] {
			return false
		}
		val, ok := vars[e.Name]
		if !ok {
			return true
		}
		seen[e.Name] = true
		return c.exprSetsDirection(val, vars, seen)
	default:
		return false
	}
}

func (c mygoFileCtx) callExprSetsDirection(e *ast.CallExpr, vars map[string]ast.Expr, seen map[string]bool) bool {
	sel, ok := e.Fun.(*ast.SelectorExpr)
	if !ok {
		_, isIdent := e.Fun.(*ast.Ident)
		return isIdent
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || !c.isStyle(id) {
		return true
	}
	if sel.Sel.Name == "Direction" {
		return true
	}
	if sel.Sel.Name != "Of" {
		return false
	}
	for _, a := range e.Args {
		if c.exprSetsDirection(a, vars, seen) {
			return true
		}
	}
	return false
}

func isDeferredEventCall(name string) bool {
	if strings.HasPrefix(name, "On") && len(name) > 2 && name[2] >= 'A' && name[2] <= 'Z' {
		return true
	}
	switch name {
	case "PullToRefresh", "ContextMenu", "Shortcut", "Transition", "Go", "After", "Post", "Update", "DispatchUI":
		return true
	default:
		return false
	}
}

// CheckLeakedMyGoTesters flags unclosed myui.NewTester / NewTesterWith calls across gui/ and tests/ *_test.go files.
func CheckLeakedMyGoTesters(snap *cse.Snapshot) []cse.Finding {
	var out []cse.Finding
	for _, tf := range snap.TestGoFiles {
		if !strings.HasPrefix(tf.RelPath, "gui/") && !strings.HasPrefix(tf.RelPath, "tests/") {
			continue
		}
		uiAliases := make(map[string]bool)
		for alias, imp := range collectImportAliases(tf.File) {
			if imp == mygoUIImportPath && alias != "_" && alias != "." {
				uiAliases[alias] = true
			}
		}
		if len(uiAliases) == 0 {
			continue
		}
		allows := cse.ParseAllowComments(tf.Fset, tf.File)
		for _, decl := range tf.File.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || (fn.Type.Results != nil && len(fn.Type.Results.List) > 0) {
				continue
			}
			out = append(out, checkScopeLeakedTesters(tf.Fset, fn.Body, tf.RelPath, uiAliases, allows)...)
		}
	}
	return out
}

type createdTester struct {
	name string
	line int
}

func checkScopeLeakedTesters(
	fset *token.FileSet,
	body *ast.BlockStmt,
	rel string,
	uiAliases map[string]bool,
	allows cse.AllowSet,
) []cse.Finding {
	var testers []createdTester
	closed := make(map[string]bool)
	var out []cse.Finding

	ast.Inspect(body, func(node ast.Node) bool {
		if node == nil {
			return false
		}
		if fl, ok := node.(*ast.FuncLit); ok {
			if fl.Body != nil {
				collectCloseCalls(fl.Body, closed)
				if fl.Type.Results == nil || len(fl.Type.Results.List) == 0 {
					out = append(out, checkScopeLeakedTesters(fset, fl.Body, rel, uiAliases, allows)...)
				}
			}
			return false
		}
		recordTesterStmt(fset, node, uiAliases, &testers, closed)
		return true
	})

	for _, ct := range testers {
		if (ct.name != "" && ct.name != "_" && closed[ct.name]) || allows.Allows(ct.line, "leaked-tester") {
			continue
		}
		varName := ct.name
		if varName == "" || varName == "_" {
			varName = "<tester>"
		}
		out = append(out, cse.Finding{
			Rule: "no-leaked-tester", Dimension: cse.DimRuntime, File: rel, Line: ct.line,
			Message: fmt.Sprintf("myui.NewTester assigned to %s is never closed in this test scope", varName),
			Fix:     fmt.Sprintf("add defer %s.Close() or use gui/testkit.NewTester", varName),
		})
	}
	return out
}

func recordTesterStmt(
	fset *token.FileSet,
	node ast.Node,
	uiAliases map[string]bool,
	testers *[]createdTester,
	closed map[string]bool,
) {
	switch n := node.(type) {
	case *ast.AssignStmt:
		for i, rhs := range n.Rhs {
			if isMyGoNewTesterCall(rhs, uiAliases) {
				name := ""
				if i < len(n.Lhs) {
					if id, ok := n.Lhs[i].(*ast.Ident); ok {
						name = id.Name
					}
				}
				*testers = append(*testers, createdTester{name: name, line: fset.Position(rhs.Pos()).Line})
			}
		}
	case *ast.ValueSpec:
		for i, val := range n.Values {
			if isMyGoNewTesterCall(val, uiAliases) {
				name := ""
				if i < len(n.Names) {
					name = n.Names[i].Name
				}
				*testers = append(*testers, createdTester{name: name, line: fset.Position(val.Pos()).Line})
			}
		}
	case *ast.ExprStmt:
		if isMyGoNewTesterCall(n.X, uiAliases) {
			*testers = append(*testers, createdTester{line: fset.Position(n.X.Pos()).Line})
		}
	case *ast.SelectorExpr:
		if n.Sel.Name == "Close" {
			if id, ok := n.X.(*ast.Ident); ok {
				closed[id.Name] = true
			}
		}
	}
}

func collectCloseCalls(body *ast.BlockStmt, closed map[string]bool) {
	ast.Inspect(body, func(node ast.Node) bool {
		if sel, ok := node.(*ast.SelectorExpr); ok && sel.Sel.Name == "Close" {
			if id, ok := sel.X.(*ast.Ident); ok {
				closed[id.Name] = true
			}
		}
		return true
	})
}

func isMyGoNewTesterCall(expr ast.Expr, uiAliases map[string]bool) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || (sel.Sel.Name != "NewTester" && sel.Sel.Name != "NewTesterWith") {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && uiAliases[id.Name]
}
