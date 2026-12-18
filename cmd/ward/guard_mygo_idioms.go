package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"strings"

	"golang.org/x/tools/go/packages"
)

var retiredUIPathTokens = []string{
	"kit/ui",
	"gui/components/biz",
	"gui/components/ui",
	"gui/layouts",
	"gui/desktop/views",
	"internal/desktop",
	"internal/mobile",
}

// checkMyGoIdioms enforces MyGo 1.0 Run-Once component invariants across gui/...:
//  1. no-dynamic-in-design: Ring-0 gui/design primitives must not use myui.Dynamic (except PersistentScroll).
//  2. no-textinput-in-dynamic: TextInput/TextArea/TextField/SearchField must not mount inside myui.Dynamic.
//  3. no-scroll-in-dynamic: ScrollView/ScrollContainer/PersistentScroll must not mount inside myui.Dynamic.
//  4. no-local-const-style-of: style.Of(...) inside functions must not bundle static/single attrs (hoist to pkg var).
//  5. no-hover-signal-write: .OnHover callbacks must not mutate signals or call Bump (use style.Hover/GroupHover).
//  6. no-menu-trigger-scope-mismatch: Menu/MenuBase/SelectBase/DisclosureBase Trigger must be configured in the same closure where mounted.
//  7. row-base-style-direction: myui.Row()...BaseStyle(...) must include style.Direction(style.Horizontal) because BaseStyle replaces Row's default direction.
type mygoIdiomChecker struct {
	pkg           *packages.Package
	rp            string
	rel           string
	isDesign      bool
	importAliases map[string]string
	allowLines    allowSet
	report        *GuardReport
}

func (c *mygoIdiomChecker) isMyUI(ident *ast.Ident) bool {
	if ident == nil {
		return false
	}
	imp := c.importAliases[ident.Name]
	return imp == "github.com/egoist/mygo/ui" || strings.HasSuffix(imp, "/ui")
}

func (c *mygoIdiomChecker) isStylePkg(ident *ast.Ident) bool {
	if ident == nil {
		return false
	}
	imp := c.importAliases[ident.Name]
	return imp == "github.com/egoist/mygo/style" || strings.HasSuffix(imp, "/style")
}

func (c *mygoIdiomChecker) isDesignPkg(ident *ast.Ident) bool {
	if ident == nil {
		return false
	}
	return strings.HasSuffix(c.importAliases[ident.Name], "/gui/design")
}

func (c *mygoIdiomChecker) isDynamicCall(call *ast.CallExpr, localClosures map[string]*ast.FuncLit) (*ast.FuncLit, bool) {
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
		if arg.Body != nil {
			return arg, true
		}
	case *ast.Ident:
		if fn := localClosures[arg.Name]; fn != nil && fn.Body != nil {
			return fn, true
		}
	}
	return nil, false
}

func (c *mygoIdiomChecker) isTextInputCall(call *ast.CallExpr) (string, bool) {
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		id, ok := fun.X.(*ast.Ident)
		if !ok {
			return "", false
		}
		name := fun.Sel.Name
		if c.isMyUI(id) {
			switch name {
			case "TextInput", "TextInputBase", "TextArea", "TextAreaBase":
				return id.Name + "." + name, true
			}
		}
		if c.isDesignPkg(id) && isDesignTextInputName(name) {
			return id.Name + "." + name, true
		}
	case *ast.Ident:
		if c.isDesign && isDesignTextInputName(fun.Name) {
			return fun.Name, true
		}
	}
	return "", false
}

func isDesignTextInputName(name string) bool {
	switch name {
	case "TextField", "Input", "Textarea", "BareInput", "BareTextArea", "HeadlessInput", "HeadlessTextArea", "SearchField", "SearchFieldWithHint", "SearchFieldWithOptions":
		return true
	}
	return false
}

func (c *mygoIdiomChecker) isScrollCall(call *ast.CallExpr) (name string, isPersistentHelper bool, ok bool) {
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		id, isID := fun.X.(*ast.Ident)
		if !isID {
			return "", false, false
		}
		fnName := fun.Sel.Name
		if c.isMyUI(id) {
			switch fnName {
			case "ScrollView", "List", "Tree", "Table", "GridView":
				return id.Name + "." + fnName, false, true
			}
		}
		if c.isDesignPkg(id) && (fnName == "ScrollContainer" || fnName == "PersistentScroll") {
			return id.Name + "." + fnName, fnName == "PersistentScroll", true
		}
		if fnName == "PersistentScroll" {
			return id.Name + "." + fnName, true, true
		}
	case *ast.Ident:
		if c.isDesign && (fun.Name == "ScrollContainer" || fun.Name == "PersistentScroll") {
			return fun.Name, fun.Name == "PersistentScroll", true
		}
	}
	return "", false, false
}

func (c *mygoIdiomChecker) findScrollInChain(expr ast.Expr) *ast.CallExpr {
	call, isCall := expr.(*ast.CallExpr)
	if !isCall {
		return nil
	}
	if _, _, ok := c.isScrollCall(call); ok {
		return call
	}
	if sel, isSel := call.Fun.(*ast.SelectorExpr); isSel {
		return c.findScrollInChain(sel.X)
	}
	return nil
}

func rootVarOfExpr(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return rootVarOfExpr(e.X)
	case *ast.CallExpr:
		if sel, isSel := e.Fun.(*ast.SelectorExpr); isSel {
			return rootVarOfExpr(sel.X)
		}
	}
	return ""
}

func (c *mygoIdiomChecker) collectTrackedScrollNodes(root ast.Node) map[*ast.CallExpr]bool {
	tracked := map[*ast.CallExpr]bool{}
	if root == nil {
		return tracked
	}
	varCalls := map[string][]*ast.CallExpr{}
	ast.Inspect(root, func(cur ast.Node) bool {
		switch st := cur.(type) {
		case *ast.AssignStmt:
			for i, lhs := range st.Lhs {
				if id, isID := lhs.(*ast.Ident); isID && i < len(st.Rhs) {
					if sc := c.findScrollInChain(st.Rhs[i]); sc != nil {
						varCalls[id.Name] = append(varCalls[id.Name], sc)
					}
				}
			}
		case *ast.CallExpr:
			if sel, isSel := st.Fun.(*ast.SelectorExpr); isSel && sel.Sel.Name == "TrackScroll" {
				if sc := c.findScrollInChain(sel.X); sc != nil {
					tracked[sc] = true
				}
				if vn := rootVarOfExpr(sel.X); vn != "" {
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

func (c *mygoIdiomChecker) isMountedTriggerCtor(call *ast.CallExpr) (string, bool) {
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		id, ok := fun.X.(*ast.Ident)
		if !ok {
			return "", false
		}
		name := fun.Sel.Name
		if c.isMyUI(id) && (name == "MenuBase" || name == "SelectBase" || name == "DisclosureBase") {
			return id.Name + "." + name, true
		}
		if c.isDesignPkg(id) && (name == "Menu" || name == "Disclosure") {
			return id.Name + "." + name, true
		}
	case *ast.Ident:
		if c.isDesign && (fun.Name == "Menu" || fun.Name == "Disclosure") {
			return fun.Name, true
		}
	}
	return "", false
}

// walkDynamicBody inspects synchronous render statements inside a myui.Dynamic closure,
// skipping deferred event callbacks.
func (c *mygoIdiomChecker) walkDynamicBody(n ast.Node, dynLine int, tracked map[*ast.CallExpr]bool) {
	if n == nil {
		return
	}
	ast.Inspect(n, func(cur ast.Node) bool {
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
			return c.checkDynamicCallExpr(node, dynLine, tracked)
		}
		return true
	})
}

func (c *mygoIdiomChecker) checkDynamicCallExpr(node *ast.CallExpr, dynLine int, tracked map[*ast.CallExpr]bool) bool {
	line := c.pkg.Fset.Position(node.Pos()).Line
	if name, ok := c.isTextInputCall(node); ok {
		if !c.allowLines.allows(line, "textinput-in-dynamic") && !c.allowLines.allows(dynLine, "textinput-in-dynamic") {
			c.report.Violations = append(c.report.Violations, Violation{
				Rule:    "no-textinput-in-dynamic",
				Package: c.pkg.PkgPath,
				File:    c.rel,
				Line:    line,
				Message: fmt.Sprintf("%s mounted inside myui.Dynamic (line %d) destroys focus, caret, and IME state on updates", name, dynLine),
				Fix:     "Mount text inputs outside myui.Dynamic, or use myui.Show / myui.DynamicOn keyed strictly on a structural mode.",
			})
		}
	}
	if name, isPersistentHelper, ok := c.isScrollCall(node); ok && (isPersistentHelper || !tracked[node]) {
		if !c.allowLines.allows(line, "scroll-in-dynamic") && !c.allowLines.allows(dynLine, "scroll-in-dynamic") {
			c.report.Violations = append(c.report.Violations, Violation{
				Rule:    "no-scroll-in-dynamic",
				Package: c.pkg.PkgPath,
				File:    c.rel,
				Line:    line,
				Message: fmt.Sprintf("%s mounted inside myui.Dynamic (line %d) without TrackScroll resets scroll position on updates", name, dynLine),
				Fix:     "Mount ScrollView/ScrollContainer/List outside myui.Dynamic, or bind a persistent *myui.ScrollState via .TrackScroll(state).",
			})
		}
	}

	callName := ""
	switch fun := node.Fun.(type) {
	case *ast.SelectorExpr:
		callName = fun.Sel.Name
	case *ast.Ident:
		callName = fun.Name
	case *ast.FuncLit:
		return true
	}
	if isDeferredEventCall(callName) {
		if sel, ok := node.Fun.(*ast.SelectorExpr); ok {
			c.walkDynamicBody(sel.X, dynLine, tracked)
		}
		for _, arg := range node.Args {
			if _, isFn := arg.(*ast.FuncLit); isFn {
				continue
			}
			c.walkDynamicBody(arg, dynLine, tracked)
		}
		return false
	}
	return true
}

func (c *mygoIdiomChecker) checkCallInFunc(call *ast.CallExpr, enclosingName string, localClosures map[string]*ast.FuncLit) {
	line := c.pkg.Fset.Position(call.Pos()).Line
	if dynFn, ok := c.isDynamicCall(call, localClosures); ok {
		if c.isDesign && enclosingName != "PersistentScroll" && !c.allowLines.allows(line, "dynamic-in-design") {
			c.report.Violations = append(c.report.Violations, Violation{
				Rule:    "no-dynamic-in-design",
				Package: c.pkg.PkgPath,
				File:    c.rel,
				Line:    line,
				Message: fmt.Sprintf("myui.Dynamic inside Ring-0 gui/design (%s) causes subtree teardown on state changes", enclosingName),
				Fix:     "Use myui.Show, myui.NewSelector, style.Checked/Hover, or IconReactive (Element.Draw + myui.Effect Repaint).",
			})
		}
		c.walkDynamicBody(dynFn.Body, line, c.collectTrackedScrollNodes(dynFn.Body))
	}
	c.checkLocalStyleOf(call, line)
	c.checkRawMyUIControl(call, line)
	c.checkHoverSignalWrite(call)
}

func (c *mygoIdiomChecker) checkLocalStyleOf(call *ast.CallExpr, line int) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Of" || call.Ellipsis.IsValid() {
		return
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || !c.isStylePkg(id) || c.allowLines.allows(line, "dynamic-style-of") {
		return
	}
	msg := "style.Of(...) allocated inside function body instead of package-level var"
	if len(call.Args) == 1 {
		msg = "redundant style.Of(singleAttr) inside function body; return the style.Attr directly or hoist to package-level var"
	}
	c.report.Violations = append(c.report.Violations, Violation{
		Rule:    "no-local-const-style-of",
		Package: c.pkg.PkgPath,
		File:    c.rel,
		Line:    line,
		Message: msg,
		Fix:     "Hoist static style.Of(...) bundles to package-level vars (interned 4-byte ID), return single style.Attr directly, or use style.Of(attrs...) for runtime token runs.",
	})
}

func (c *mygoIdiomChecker) checkRawMyUIControl(call *ast.CallExpr, line int) {
	if !isPkgOrSub(c.rp, "gui/pages") && !isPkgOrSub(c.rp, "gui/components") {
		return
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || !c.isMyUI(id) {
		return
	}
	switch sel.Sel.Name {
	case "TextInput", "TextInputBase", "TextArea", "TextAreaBase", "Switch", "Checkbox", "Slider", "Select":
		if !c.allowLines.allows(line, "raw-myui-control") {
			c.report.Violations = append(c.report.Violations, Violation{
				Rule:    "no-raw-myui-control",
				Package: c.pkg.PkgPath,
				File:    c.rel,
				Line:    line,
				Message: fmt.Sprintf("raw %s.%s call bypasses gui/design framework buffer", id.Name, sel.Sel.Name),
				Fix:     "Use gui/design controls (TextField, BareInput, Textarea, BareTextArea, ToggleSwitch, SwitchControl) so future mygo widget changes stay isolated to gui/design.",
			})
		}
	}
}

func (c *mygoIdiomChecker) checkHoverSignalWrite(call *ast.CallExpr) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "OnHover" || len(call.Args) != 1 {
		return
	}
	fnLit, ok := call.Args[0].(*ast.FuncLit)
	if !ok || fnLit.Body == nil {
		return
	}
	ast.Inspect(fnLit.Body, func(inner ast.Node) bool {
		icall, ok := inner.(*ast.CallExpr)
		if !ok {
			return true
		}
		isel, ok := icall.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if isSignalWriteCall(typeStringOf(c.pkg, isel.X), isel.Sel.Name) {
			iline := c.pkg.Fset.Position(icall.Pos()).Line
			if !c.allowLines.allows(iline, "hover-signal") {
				c.report.Violations = append(c.report.Violations, Violation{
					Rule:    "no-hover-signal-write",
					Package: c.pkg.PkgPath,
					File:    c.rel,
					Line:    iline,
					Message: fmt.Sprintf("OnHover callback mutates UI signal/bump (.%s) instead of using zero-binding style.Hover/GroupHover", isel.Sel.Name),
					Fix:     "Use declarative style.Hover(...) or Row().Group() + style.GroupHover(...) for hover appearance changes.",
				})
			}
		}
		return true
	})
}

type triggerScopeBinding struct {
	scope ast.Node
	line  int
	ctor  string
}

func (c *mygoIdiomChecker) walkTriggerScopes(node ast.Node, scope ast.Node, bindings map[string]triggerScopeBinding) {
	if node == nil {
		return
	}
	ast.Inspect(node, func(cur ast.Node) bool {
		if cur == nil {
			return false
		}
		if fl, ok := cur.(*ast.FuncLit); ok && cur != node {
			c.walkTriggerScopes(fl.Body, fl, bindings)
			return false
		}
		switch st := cur.(type) {
		case *ast.AssignStmt:
			if len(st.Lhs) == 1 && len(st.Rhs) == 1 {
				if lhs, ok := st.Lhs[0].(*ast.Ident); ok {
					if ce, ok := st.Rhs[0].(*ast.CallExpr); ok {
						if ctor, ok := c.isMountedTriggerCtor(ce); ok {
							bindings[lhs.Name] = triggerScopeBinding{
								scope: scope,
								line:  c.pkg.Fset.Position(ce.Pos()).Line,
								ctor:  ctor,
							}
							return true
						}
					}
					delete(bindings, lhs.Name)
				}
			}
		case *ast.SelectorExpr:
			if st.Sel.Name != "Trigger" {
				return true
			}
			id, ok := st.X.(*ast.Ident)
			if !ok {
				return true
			}
			if b, exists := bindings[id.Name]; exists && b.scope != scope {
				tline := c.pkg.Fset.Position(st.Pos()).Line
				if !c.allowLines.allows(tline, "menu-trigger-scope") && !c.allowLines.allows(b.line, "menu-trigger-scope") {
					c.report.Violations = append(c.report.Violations, Violation{
						Rule:    "no-menu-trigger-scope-mismatch",
						Package: c.pkg.PkgPath,
						File:    c.rel,
						Line:    tline,
						Message: fmt.Sprintf("%s.Trigger configured in a different closure than %s (line %d); Trigger stays mounted in the outer container", id.Name, b.ctor, b.line),
						Fix:     "Call " + b.ctor + "(...) inside the same container closure right before configuring Trigger.",
					})
				}
			}
		}
		return true
	})
}

func collectLocalClosures(body *ast.BlockStmt) map[string]*ast.FuncLit {
	closures := map[string]*ast.FuncLit{}
	ast.Inspect(body, func(n ast.Node) bool {
		as, isAssign := n.(*ast.AssignStmt)
		if !isAssign {
			return true
		}
		for i, lhs := range as.Lhs {
			if id, isID := lhs.(*ast.Ident); isID && i < len(as.Rhs) {
				if fl, isFL := as.Rhs[i].(*ast.FuncLit); isFL {
					closures[id.Name] = fl
				}
			}
		}
		return true
	})
	return closures
}

func checkMyGoIdioms(pkg *packages.Package, file *ast.File, rp, rel string, importAliases map[string]string, allowLines allowSet, report *GuardReport) {
	if !isPkgOrSub(rp, "gui") {
		return
	}
	c := &mygoIdiomChecker{
		pkg:           pkg,
		rp:            rp,
		rel:           rel,
		isDesign:      isPkgOrSub(rp, "gui/design"),
		importAliases: importAliases,
		allowLines:    allowLines,
		report:        report,
	}
	for _, decl := range file.Decls {
		fnDecl, ok := decl.(*ast.FuncDecl)
		if !ok || fnDecl.Body == nil {
			continue
		}
		localClosures := collectLocalClosures(fnDecl.Body)
		ast.Inspect(fnDecl.Body, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				c.checkCallInFunc(call, fnDecl.Name.Name, localClosures)
			}
			return true
		})
		c.walkTriggerScopes(fnDecl.Body, fnDecl, make(map[string]triggerScopeBinding))
	}
	checkRowBaseStyleDirection(pkg, file, rel, c.isMyUI, c.isStylePkg, allowLines, report)
}

func checkRowBaseStyleDirection(
	pkg *packages.Package,
	file *ast.File,
	rel string,
	isMyUI func(*ast.Ident) bool,
	isStylePkg func(*ast.Ident) bool,
	allowLines allowSet,
	report *GuardReport,
) {
	varDecls := collectPkgVarInitExprs(pkg)
	ast.Inspect(file, func(n ast.Node) bool {
		if ce, ok := n.(*ast.CallExpr); ok {
			checkRowBaseStyleCall(pkg, ce, rel, varDecls, isMyUI, isStylePkg, allowLines, report)
		}
		return true
	})
}

func collectPkgVarInitExprs(pkg *packages.Package) map[string]ast.Expr {
	varDecls := make(map[string]ast.Expr)
	for _, f := range pkg.Syntax {
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			collectGenDeclVarInits(gd, varDecls)
		}
	}
	return varDecls
}

func collectGenDeclVarInits(gd *ast.GenDecl, varDecls map[string]ast.Expr) {
	for _, spec := range gd.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		for i, name := range vs.Names {
			if i < len(vs.Values) {
				varDecls[name.Name] = vs.Values[i]
			}
		}
	}
}

func checkRowBaseStyleCall(
	pkg *packages.Package,
	ce *ast.CallExpr,
	rel string,
	varDecls map[string]ast.Expr,
	isMyUI func(*ast.Ident) bool,
	isStylePkg func(*ast.Ident) bool,
	allowLines allowSet,
	report *GuardReport,
) {
	sel, ok := ce.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "BaseStyle" || !isMyUIRowRoot(sel.X, isMyUI) {
		return
	}
	for _, arg := range ce.Args {
		if exprSetsStyleDirection(arg, varDecls, isStylePkg, map[string]bool{}) {
			return
		}
	}
	line := pkg.Fset.Position(ce.Pos()).Line
	if allowLines.allows(line, "row-base-style-direction") {
		return
	}
	report.Violations = append(report.Violations, Violation{
		Rule:    "row-base-style-direction",
		Package: pkg.PkgPath,
		File:    rel,
		Line:    line,
		Message: "myui.Row().BaseStyle(...) omits style.Direction(style.Horizontal) and will silently lay out vertically",
		Fix:     "Include style.Direction(style.Horizontal) in the BaseStyle definition (or use .Style(...) instead of .BaseStyle(...)).",
	})
}

func exprSetsStyleDirection(expr ast.Expr, varDecls map[string]ast.Expr, isStylePkg func(*ast.Ident) bool, seen map[string]bool) bool {
	switch e := expr.(type) {
	case *ast.CallExpr:
		return callExprSetsStyleDirection(e, varDecls, isStylePkg, seen)
	case *ast.Ident:
		if seen[e.Name] {
			return false
		}
		val, ok := varDecls[e.Name]
		if !ok {
			// Local variable or parameter — cannot prove missing without flow analysis; skip to avoid false positives.
			return true
		}
		seen[e.Name] = true
		return exprSetsStyleDirection(val, varDecls, isStylePkg, seen)
	}
	return false
}

func callExprSetsStyleDirection(e *ast.CallExpr, varDecls map[string]ast.Expr, isStylePkg func(*ast.Ident) bool, seen map[string]bool) bool {
	// Function call returning a style (e.g., design.RowStyle(...)): assume safe unless known local var.
	if _, ok := e.Fun.(*ast.Ident); ok {
		return true
	}
	sel, ok := e.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	if !isStylePkg(id) {
		return true
	}
	if sel.Sel.Name == "Direction" {
		return true
	}
	if sel.Sel.Name == "Of" {
		for _, a := range e.Args {
			if exprSetsStyleDirection(a, varDecls, isStylePkg, seen) {
				return true
			}
		}
	}
	return false
}

func isMyUIRowRoot(expr ast.Expr, isMyUI func(*ast.Ident) bool) bool {
	cur := expr
	for {
		ce, ok := cur.(*ast.CallExpr)
		if !ok {
			return false
		}
		sel, ok := ce.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		if id, ok := sel.X.(*ast.Ident); ok && isMyUI(id) && sel.Sel.Name == "Row" {
			return true
		}
		cur = sel.X
	}
}

func isDeferredEventCall(name string) bool {
	if strings.HasPrefix(name, "On") && len(name) > 2 && name[2] >= 'A' && name[2] <= 'Z' {
		return true
	}
	switch name {
	case "PullToRefresh", "ContextMenu", "Shortcut", "Transition", "Go", "After", "Post", "Update", "DispatchUI":
		return true
	}
	return false
}

// checkRetiredUIPathComments scans non-test Go file comments (excluding cmd/ward)
// for stale references to retired UI layers so docstrings never drift back.
func checkRetiredUIPathComments(pkg *packages.Package, file *ast.File, rp, rel string, report *GuardReport) {
	if isPkgOrSub(rp, "cmd/ward") {
		return
	}
	for _, cg := range file.Comments {
		for _, c := range cg.List {
			text := c.Text
			for _, tok := range retiredUIPathTokens {
				if strings.Contains(text, tok) {
					line := pkg.Fset.Position(c.Pos()).Line
					report.Violations = append(report.Violations, Violation{
						Rule:    "no-retired-ui-path",
						Package: pkg.PkgPath,
						File:    rel,
						Line:    line,
						Message: fmt.Sprintf("stale comment references retired UI path %q", tok),
						Fix:     "Update comment to the converged gui/{design,widgets,components,state,host,shell,pages,desktop,mobile} paths.",
					})
					break
				}
			}
		}
	}
}

func isKnownAllowTag(tag string) bool {
	switch tag {
	case "map-any", "bare-go", "fmt-print", "time-now", "font-weight", "sync-io", "off-thread-signal", "ui-io", "raw-font-size", "ui-glyph",
		"dynamic-in-design", "textinput-in-dynamic", "scroll-in-dynamic", "dynamic-style-of", "hover-signal", "menu-trigger-scope",
		"row-base-style-direction", "raw-vibevalley-env", "raw-settings-secret", "assigned-agent-ui", "sync-ui-rpc", "raw-myui-control":
		return true
	default:
		return false
	}
}

// checkRetiredUIPathTokenPos is a tiny helper kept for token import usage clarity.
var _ = token.NoPos
