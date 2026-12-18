package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

// checkDesktopUIAST enforces client UI render-thread purity, off-thread signal safety,
// and typography SSOT across gui/... and internal/client/... using type-checked ASTs.
func checkDesktopUIAST(pkg *packages.Package, root, modPrefix string, report *GuardReport) {
	rp := relPkg(pkg.PkgPath, modPrefix)
	isClient := isPkgOrSub(rp, "internal/client")
	isGui := isPkgOrSub(rp, "gui")
	isClientApp := isGui || isClient
	isRenderSurface := isPkgOrSub(rp, "gui/desktop") || isPkgOrSub(rp, "gui/shell/desktop") ||
		isPkgOrSub(rp, "gui/shell/mobile") || isPkgOrSub(rp, "gui/pages") ||
		isPkgOrSub(rp, "gui/components")
	if !isClientApp {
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

		// 1. Typography SSOT across internal/{desktop,client,mobile}/... and kit/ui/...
		checkTypographySSOT(pkg, file, rel, importAliases, allowLines, report)

		// 2. Render-body purity in desktop/mobile/client views & shells.
		if isRenderSurface {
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

		// 3. Off-thread UI signal safety in internal/{desktop,client,mobile}/...
		if isClientApp {
			checkTaskGroupSignalSafety(pkg, file, rel, allowLines, report)
		}

		// 4. Darwin font-smoothing boot invariant.
		if rel == "gui/host/platform/appicon_darwin.go" {
			checkDarwinFontSmoothingInit(pkg, file, rel, report)
		}

		// 5. No inline bilingual helpers (.L, .Tr, nfTr) in internal/{desktop,client,mobile}/...
		if isClientApp {
			checkNoInlineBilingual(pkg, file, rel, allowLines, report)
		}

		// 6. No Unicode/ASCII pseudo-icon glyph characters in desktop/kit/gui UI strings.
		checkNoUIGlyphChars(pkg, file, rel, allowLines, report)

		// 7. No unconditional Element.OnShortcut on bare/Shift printable typing keys.
		checkNoSwallowedTypingShortcut(pkg, file, rel, importAliases, report)

		// 8. MyGo 1.0 Run-Once component idioms (no Dynamic in design, no TextInput/Scroll in Dynamic, no local const style.Of, no OnHover signal writes).
		checkMyGoIdioms(pkg, file, rp, rel, importAliases, allowLines, report)
	}
}

func checkNoSwallowedTypingShortcut(pkg *packages.Package, file *ast.File, rel string, importAliases map[string]string, report *GuardReport) {
	isBareOrShiftMod := func(expr ast.Expr) bool {
		switch e := expr.(type) {
		case *ast.BasicLit:
			return e.Kind == token.INT && e.Value == "0"
		case *ast.SelectorExpr:
			if ident, ok := e.X.(*ast.Ident); ok && strings.HasSuffix(importAliases[ident.Name], "/ui") {
				return e.Sel.Name == "Shift"
			}
		}
		return false
	}
	isPrintableKey := func(expr ast.Expr) (string, bool) {
		sel, ok := expr.(*ast.SelectorExpr)
		if !ok {
			return "", false
		}
		ident, ok := sel.X.(*ast.Ident)
		if !ok || !strings.HasSuffix(importAliases[ident.Name], "/ui") {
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
		case "KeySlash", "KeySpace", "KeyMinus", "KeyEqual",
			"KeyBracketLeft", "KeyBracketRight", "KeyBackslash",
			"KeySemicolon", "KeyApostrophe", "KeyGrave", "KeyComma", "KeyPeriod":
			return name, true
		}
		return "", false
	}
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "OnShortcut" {
			return true
		}
		if !isBareOrShiftMod(call.Args[0]) {
			return true
		}
		if keyName, ok := isPrintableKey(call.Args[1]); ok {
			line := pkg.Fset.Position(call.Pos()).Line
			report.Violations = append(report.Violations, Violation{
				Rule:    "no-swallowed-typing-shortcut",
				Package: pkg.PkgPath,
				File:    rel,
				Line:    line,
				Message: fmt.Sprintf("OnShortcut with bare/Shift modifier on printable key %s swallows text input while editing", keyName),
				Fix:     "Use gui/design.OnKeyOutsideText(...) or OnKey returning false when FocusTakesText() is true.",
			})
		}
		return true
	})
}

func checkTypographySSOT(pkg *packages.Package, file *ast.File, rel string, importAliases map[string]string, allowLines allowSet, report *GuardReport) {
	isTokensFile := rel == "gui/design/tokens.go"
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
								Fix:     "Use design.DefaultTypography.Sans / Mono / TerminalMono.",
							})
						}
					}
				}
			case "FontWeight":
				if len(node.Args) > 0 {
					if lit, ok := node.Args[0].(*ast.BasicLit); ok && lit.Kind == token.INT {
						if w, err := strconv.Atoi(lit.Value); err == nil {
							if !allowLines.allows(line, "font-weight") {
								msg := fmt.Sprintf("raw style.FontWeight(%d) bypasses design typography tokens", w)
								if w >= 700 {
									msg = fmt.Sprintf("style.FontWeight(%d) exceeds desktop chrome cap (600)", w)
								}
								report.Violations = append(report.Violations, Violation{
									Rule:    "ui-typography-ssot",
									Package: pkg.PkgPath,
									File:    rel,
									Line:    line,
									Message: msg,
									Fix:     "Use design.Text/Ellipsis or design.FontWeightRegular/Medium/Semibold (or //ward:allow font-weight).",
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
	case "Children", "Toolbar", "Card", "TapCard", "ColumnWell", "PopoverSurface", "Draw":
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
						case strings.HasSuffix(impPath, "/pkg/vfs") && fun.Sel.Name == "Walk":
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
		// Walk the goroutine body, skipping UI-thread trampolines (Host.Update / Store.DispatchUI).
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
			if (isel.Sel.Name == "Update" && isHostType(recvType)) ||
				(isel.Sel.Name == "DispatchUI" && isClientStoreType(recvType)) {
				return false
			}
			if isSignalWriteCall(recvType, isel.Sel.Name) {
				line := pkg.Fset.Position(icall.Pos()).Line
				if !allowLines.allows(line, "signal-in-goroutine") && !allowLines.allows(line, "off-thread-signal") {
					report.Violations = append(report.Violations, Violation{
						Rule:    "no-ui-signal-in-goroutine",
						Package: pkg.PkgPath,
						File:    rel,
						Line:    line,
						Message: fmt.Sprintf("off-thread UI signal/bump mutation (.%s) inside TaskGroup.Go", isel.Sel.Name),
						Fix:     "Use s.WakeFromBackground(), s.Host.Update(func() { ... }), or s.Store.DispatchUI(func() { ... }) to marshal onto the UI thread.",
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

func isClientStoreType(t string) bool {
	return strings.HasSuffix(t, "/state.Store") || strings.HasSuffix(t, ".Store")
}

func isSignalWriteCall(recvType, method string) bool {
	if (method == "Set" || method == "Update") && strings.Contains(recvType, ".Signal[") {
		return true
	}
	if (method == "MarkDirty" || method == "Bump") && (strings.HasSuffix(recvType, "/shell.Shell") || strings.HasSuffix(recvType, ".Shell")) {
		return true
	}
	if (method == "markViewDirty" || method == "bump") && strings.Contains(recvType, "ViewState") {
		return true
	}
	return false
}

func isMobileGUIPkg(rp string) bool {
	return isPkgOrSub(rp, "gui/mobile") || isPkgOrSub(rp, "gui/shell/mobile") ||
		isPkgOrSub(rp, "gui/pages/mobile") || isPkgOrSub(rp, "gui/host/device")
}

func isDesktopGUIPkg(rp string) bool {
	return isPkgOrSub(rp, "gui/desktop") || isPkgOrSub(rp, "gui/shell/desktop") ||
		isPkgOrSub(rp, "gui/host/platform") || isPkgOrSub(rp, "gui/host/island") ||
		isPkgOrSub(rp, "gui/host/updater") || isPkgOrSub(rp, "gui/host/workspace")
}

func checkGUIPackageImports(pkg *packages.Package, rp, imp, impRel string, isLocal bool, report *GuardReport) {
	// kit/ui is permanently retired: all MyGo UI packages live exclusively under gui/*.
	if isPkgOrSub(rp, "kit/ui") || (isLocal && isPkgOrSub(impRel, "kit/ui")) {
		report.Violations = append(report.Violations, Violation{
			Rule:    "layer-dag",
			Package: pkg.PkgPath,
			Message: fmt.Sprintf("retired kit/ui package or import detected (%q -> %q)", rp, impRel),
			Fix:     "Converge all UI tokens, controls, layouts, and widgets under gui/design and gui/widgets; kit/* must not contain kit/ui.",
		})
	}

	// Headless internal/* invariant: zero github.com/egoist/mygo or gui/* imports anywhere under internal/.
	if strings.HasPrefix(rp, "internal/") {
		if imp == "github.com/egoist/mygo" || strings.HasPrefix(imp, "github.com/egoist/mygo/") {
			report.Violations = append(report.Violations, Violation{
				Rule:    "layer-dag",
				Package: pkg.PkgPath,
				Message: fmt.Sprintf("headless package %q must not import MyGo package %q", rp, imp),
				Fix:     "Keep internal/* 100% headless with zero github.com/egoist/mygo dependencies; converge all UI and native host bridges under gui/ (and gui/host/*).",
			})
		}
		if isLocal && strings.HasPrefix(impRel, "gui/") {
			report.Violations = append(report.Violations, Violation{
				Rule:    "layer-dag",
				Package: pkg.PkgPath,
				Message: fmt.Sprintf("headless package %q must not import GUI package %q", rp, impRel),
				Fix:     "Keep internal/* strictly below gui/* with zero reverse dependencies.",
			})
		}
	}

	// Desktop-only host protocol restriction.
	if isLocal && isPkgOrSub(impRel, "internal/protocol/host") &&
		!isPkgOrSub(rp, "internal/protocol/host") && !isDesktopGUIPkg(rp) &&
		!(isPkgOrSub(rp, "gui/pages") && !isPkgOrSub(rp, "gui/pages/mobile")) &&
		!isPkgOrSub(rp, "cmd/vibevalley") && !isPkgOrSub(rp, "tests") {
		report.Violations = append(report.Violations, Violation{
			Rule:    "layer-dag",
			Package: pkg.PkgPath,
			Message: fmt.Sprintf("%q must not import desktop-only host protocol %q", rp, impRel),
			Fix:     "Restrict internal/protocol/host to desktop gui/host/*, gui/shell/desktop, gui/desktop, desktop gui/pages, and cmd/vibevalley.",
		})
	}

	// Mobile isolation: zero desktop/server/PTY/DB/updater dependencies.
	if isMobileGUIPkg(rp) || isPkgOrSub(rp, "cmd/vibevalley-mobile") {
		if imp == "github.com/egoist/mygo/plugins/terminal" || strings.HasPrefix(imp, "github.com/egoist/mygo/plugins/terminal/") ||
			imp == "github.com/egoist/mygo/plugins/updater" || strings.HasPrefix(imp, "github.com/egoist/mygo/plugins/updater/") ||
			(isLocal && (isDesktopGUIPkg(impRel) || isPkgOrSub(impRel, "internal/server") ||
				isPkgOrSub(impRel, "internal/store") || isPkgOrSub(impRel, "internal/cli") ||
				isPkgOrSub(impRel, "pkg/oar") || isPkgOrSub(impRel, "pkg/db"))) {
			report.Violations = append(report.Violations, Violation{
				Rule:    "layer-dag",
				Package: pkg.PkgPath,
				Message: fmt.Sprintf("mobile package %q must not import desktop/server-only package %q", rp, imp),
				Fix:     "Keep gui/mobile, gui/shell/mobile, gui/pages/mobile, gui/host/device, and cmd/vibevalley-mobile free of desktop/server/PTY/DB/updater dependencies.",
			})
		}
	}

	if !isLocal {
		return
	}

	// Desktop & CLI must not import mobile packages.
	if (isDesktopGUIPkg(rp) || isPkgOrSub(rp, "internal/cli")) && isMobileGUIPkg(impRel) {
		report.Violations = append(report.Violations, Violation{
			Rule:    "layer-dag",
			Package: pkg.PkgPath,
			Message: fmt.Sprintf("%q must not import mobile package %q", rp, impRel),
			Fix:     "Share cross-platform UI/state via gui/state, gui/components/*, or internal/client instead.",
		})
	}

	// All gui/* packages talk to server via bridge/protocol, never server store/server/cli directly.
	// Desktop gui/host/workspace is the sole gui package allowed to import client SQLite internal/store/client.
	if isPkgOrSub(rp, "gui") {
		disallowedStore := isPkgOrSub(impRel, "internal/store") && !(rp == "gui/host/workspace" && isPkgOrSub(impRel, "internal/store/client"))
		if disallowedStore || isPkgOrSub(impRel, "internal/server") || isPkgOrSub(impRel, "internal/cli") {
			report.Violations = append(report.Violations, Violation{
				Rule:    "layer-dag",
				Package: pkg.PkgPath,
				Message: fmt.Sprintf("gui package %q must not import %q", rp, impRel),
				Fix:     "Access backend state via bridge/protocol (or internal/store/client strictly from gui/host/workspace).",
			})
		}
	}

	if isPkgOrSub(rp, "gui/design") {
		if isPkgOrSub(impRel, "gui/widgets") || isPkgOrSub(impRel, "gui/components") ||
			isPkgOrSub(impRel, "gui/pages") || isPkgOrSub(impRel, "gui/engine") ||
			isPkgOrSub(impRel, "gui/state") || isPkgOrSub(impRel, "gui/host") ||
			isPkgOrSub(impRel, "gui/shell") || isPkgOrSub(impRel, "gui/desktop") || isPkgOrSub(impRel, "gui/mobile") ||
			strings.HasPrefix(impRel, "internal/") || strings.HasPrefix(impRel, "cmd/") {
			report.Violations = append(report.Violations, Violation{
				Rule:    "layer-dag",
				Package: pkg.PkgPath,
				Message: fmt.Sprintf("gui/design package %q must not import %q", rp, impRel),
				Fix:     "Keep gui/design as the Ring-0 design system with zero dependencies on widgets, engine, components, state, host, shell, pages, internal/*, or cmd/*.",
			})
		}
		return
	}
	if isPkgOrSub(rp, "gui/engine") {
		if isPkgOrSub(impRel, "gui/widgets") || isPkgOrSub(impRel, "gui/components") ||
			isPkgOrSub(impRel, "gui/pages") || isPkgOrSub(impRel, "gui/state") ||
			isPkgOrSub(impRel, "gui/host") || isPkgOrSub(impRel, "gui/shell") ||
			isPkgOrSub(impRel, "gui/desktop") || isPkgOrSub(impRel, "gui/mobile") ||
			strings.HasPrefix(impRel, "internal/") || strings.HasPrefix(impRel, "cmd/") {
			report.Violations = append(report.Violations, Violation{
				Rule:    "layer-dag",
				Package: pkg.PkgPath,
				Message: fmt.Sprintf("gui/engine package %q must not import %q", rp, impRel),
				Fix:     "Keep gui/engine as a self-contained 3D Low-Poly rendering/simulation engine with zero dependencies on widgets, components, state, host, shell, pages, internal/*, or cmd/*.",
			})
		}
		return
	}
	if isPkgOrSub(rp, "gui/widgets") {
		if isPkgOrSub(impRel, "gui/components") || isPkgOrSub(impRel, "gui/pages") ||
			isPkgOrSub(impRel, "gui/state") || isPkgOrSub(impRel, "gui/host") ||
			isPkgOrSub(impRel, "gui/shell") || isPkgOrSub(impRel, "gui/desktop") || isPkgOrSub(impRel, "gui/mobile") ||
			strings.HasPrefix(impRel, "internal/") || strings.HasPrefix(impRel, "cmd/") {
			report.Violations = append(report.Violations, Violation{
				Rule:    "layer-dag",
				Package: pkg.PkgPath,
				Message: fmt.Sprintf("gui/widgets package %q must not import %q", rp, impRel),
				Fix:     "Keep gui/widgets domain-agnostic (depends only on gui/design and kit/*) with zero dependencies on components, state, host, shell, pages, internal/*, or cmd/*.",
			})
		}
		return
	}
	if isPkgOrSub(rp, "gui/components") {
		if isPkgOrSub(impRel, "gui/pages") || isPkgOrSub(impRel, "gui/shell") ||
			isPkgOrSub(impRel, "gui/desktop") || isPkgOrSub(impRel, "gui/mobile") ||
			isPkgOrSub(impRel, "gui/host") || isPkgOrSub(impRel, "gui/state") ||
			strings.HasPrefix(impRel, "cmd/") ||
			isPkgOrSub(impRel, "internal/client/bridge") || isPkgOrSub(impRel, "internal/client/vdp") {
			report.Violations = append(report.Violations, Violation{
				Rule:    "layer-dag",
				Package: pkg.PkgPath,
				Message: fmt.Sprintf("gui/components package %q must not import %q", rp, impRel),
				Fix:     "Keep gui/components/* Run-Once & reactive (Signals/Memos/Callbacks) with no dependency on pages, shell, state, host, bridge, or vdp.",
			})
		}
		for _, pureComp := range []string{
			"gui/components/charts",
			"gui/components/chat",
			"gui/components/genui",
			"gui/components/git",
			"gui/components/rich",
			"gui/components/sharecard",
			"gui/components/widget",
			"gui/components/workspace",
		} {
			if isPkgOrSub(rp, pureComp) && strings.HasPrefix(impRel, "internal/") {
				report.Violations = append(report.Violations, Violation{
					Rule:    "gui-components-zero-wire",
					Package: pkg.PkgPath,
					Message: fmt.Sprintf("pure UI component package %q must not import %q", rp, impRel),
					Fix:     "Pass plain primitive Props/Callbacks into gui/components/* instead of coupling UI components to internal/* or wire packages.",
				})
			}
		}
		return
	}
	if isPkgOrSub(rp, "gui/state") {
		if isPkgOrSub(impRel, "gui/components") || isPkgOrSub(impRel, "gui/pages") || isPkgOrSub(impRel, "gui/shell") ||
			isPkgOrSub(impRel, "gui/desktop") || isPkgOrSub(impRel, "gui/mobile") ||
			isPkgOrSub(impRel, "gui/host") || strings.HasPrefix(impRel, "cmd/") {
			report.Violations = append(report.Violations, Violation{
				Rule:    "layer-dag",
				Package: pkg.PkgPath,
				Message: fmt.Sprintf("gui/state package %q must not import %q", rp, impRel),
				Fix:     "Keep gui/state as a shared cross-platform signal store below gui/host, gui/shell, and gui/pages.",
			})
		}
		return
	}
	if isPkgOrSub(rp, "gui/pages") && isPkgOrSub(impRel, "gui/pages") {
		pageOf := func(p string) string {
			rest := strings.TrimPrefix(p, "gui/pages/")
			if rest == p || rest == "" {
				return ""
			}
			if sub, ok := strings.CutPrefix(rest, "mobile/"); ok {
				screen, _, _ := strings.Cut(sub, "/")
				if screen == "" {
					return "mobile"
				}
				return "mobile/" + screen
			}
			page, _, _ := strings.Cut(rest, "/")
			return page
		}
		srcPage := pageOf(rp)
		dstPage := pageOf(impRel)
		if srcPage != "" && dstPage != "" && srcPage != dstPage {
			report.Violations = append(report.Violations, Violation{
				Rule:    "layer-dag",
				Package: pkg.PkgPath,
				Message: fmt.Sprintf("gui/pages/%s must not import sibling page gui/pages/%s", srcPage, dstPage),
				Fix:     "Extract shared UI into gui/components/* or coordinate navigation via shell.",
			})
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
					Fix:     "Use generated vibevalley.dev/vibevalley/locales accessors and run 'make i18n-gen'.",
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
					Fix:     "Use generated vibevalley.dev/vibevalley/locales accessors and run 'make i18n-gen'.",
				})
			}
		}
		return true
	})
}

func isForbiddenUIGlyphRune(r rune) bool {
	switch r {
	case '✓', '✔', '✕', '✖', '✗', '✘', '☐', '☑', '☒',
		'○', '●', '◉', '◎', '◯', '◐', '◑',
		'■', '□', '▪', '▫', '◆', '◇', '★', '☆',
		'▸', '▹', '►', '▶', '▾', '▿', '▼', '◀', '◁', '▲', '△',
		'›', '‹', '⌄', '▷', '⏸', '⏹', '⏭', '⏮',
		'↑', '↓', '↗', '↩', '⟳', '↻', '↺',
		'✅', '❌', '⭕', '⚠', '⚡', '⏳', '⌛',
		'🔴', '🟢', '🟡', '🔵', '⚪', '⚫', '🟣', '🟠', '🟤':
		return true
	default:
		return false
	}
}

func findForbiddenUIGlyph(s string) (rune, bool) {
	for _, r := range s {
		if isForbiddenUIGlyphRune(r) {
			return r, true
		}
	}
	return 0, false
}

func isStandaloneSymbolControlText(s string) bool {
	switch s {
	case "×", "+", "−", "[ ]", "[x]":
		return true
	default:
		return false
	}
}

func checkNoUIGlyphChars(pkg *packages.Package, file *ast.File, rel string, allowLines allowSet, report *GuardReport) {
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.BasicLit:
			if node.Kind != token.STRING {
				return true
			}
			val, err := strconv.Unquote(node.Value)
			if err != nil || val == "" {
				return true
			}
			line := pkg.Fset.Position(node.Pos()).Line
			if allowLines.allows(line, "ui-glyph") {
				return true
			}
			if r, ok := findForbiddenUIGlyph(val); ok {
				report.Violations = append(report.Violations, Violation{
					Rule:    "no-ui-glyph-chars",
					Package: pkg.PkgPath,
					File:    rel,
					Line:    line,
					Message: fmt.Sprintf("UI string literal contains Unicode glyph %q (U+%04X)", string(r), r),
					Fix:     "Use components.Icon(...) or components.ActionButtonWithIcon(...) instead of Unicode glyph characters (or //ward:allow ui-glyph for emoji pickers).",
				})
			}
		case *ast.CallExpr:
			if len(node.Args) == 0 {
				return true
			}
			callName := ""
			switch fn := node.Fun.(type) {
			case *ast.SelectorExpr:
				callName = fn.Sel.Name
			case *ast.Ident:
				callName = fn.Name
			}
			if callName != "ActionButton" && callName != "Text" {
				return true
			}
			lit, ok := node.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			val, err := strconv.Unquote(lit.Value)
			if err != nil || !isStandaloneSymbolControlText(val) {
				return true
			}
			line := pkg.Fset.Position(lit.Pos()).Line
			if allowLines.allows(line, "ui-glyph") {
				return true
			}
			report.Violations = append(report.Violations, Violation{
				Rule:    "no-ui-glyph-chars",
				Package: pkg.PkgPath,
				File:    rel,
				Line:    line,
				Message: fmt.Sprintf("%s(%q) uses a standalone symbol character instead of a vector icon", callName, val),
				Fix:     "Use components.Icon / CompactIconButton / IconButton / Checkbox instead of text symbol controls.",
			})
		}
		return true
	})
}

func scanLocaleGlyphViolations(root string, report *GuardReport) {
	localesDir := filepath.Join(root, "locales")
	entries, err := os.ReadDir(localesDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		fullPath := filepath.Join(localesDir, entry.Name())
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			continue
		}
		rel := relPath(root, fullPath)
		lines := strings.Split(string(raw), "\n")
		for idx, line := range lines {
			trimmed := strings.TrimSpace(line)
			if !strings.HasPrefix(trimmed, "\"") {
				continue
			}
			colonIdx := strings.Index(trimmed, ":")
			if colonIdx <= 0 {
				continue
			}
			var key, val string
			if err := json.Unmarshal([]byte(strings.TrimSpace(trimmed[:colonIdx])), &key); err != nil {
				continue
			}
			rawVal := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(trimmed[colonIdx+1:]), ","))
			if err := json.Unmarshal([]byte(rawVal), &val); err != nil {
				continue
			}
			lineNo := idx + 1
			if r, ok := findForbiddenUIGlyph(val); ok {
				report.Violations = append(report.Violations, Violation{
					Rule:    "no-ui-glyph-chars",
					File:    rel,
					Line:    lineNo,
					Message: fmt.Sprintf("locale key %q contains Unicode glyph %q (U+%04X)", key, string(r), r),
					Fix:     "Keep locale strings glyph-free and render vector icons with components.Icon / ActionButtonWithIcon.",
				})
			} else if strings.HasPrefix(val, "+ ") {
				report.Violations = append(report.Violations, Violation{
					Rule:    "no-ui-glyph-chars",
					File:    rel,
					Line:    lineNo,
					Message: fmt.Sprintf("locale key %q uses ASCII \"+ \" prefix instead of an icon", key),
					Fix:     "Remove the \"+ \" prefix and render with components.ActionButtonWithIcon(\"add\", ...).",
				})
			}
		}
	}
}
