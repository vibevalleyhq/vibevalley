package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

// checkSSOTInvariants enforces repository-wide SSOT boundaries across non-test Go files:
//  1. no-raw-vibevalley-env: forbid os.Getenv/os.LookupEnv("VIBEVALLEY_*"|"DEEPSEEK_*") outside internal/env, pkg/*, and gui/design.
//  2. no-raw-settings-secret: forbid reading protocol.Settings.DeepseekApiKey or Provider/MediaAccount.ApiKey outside internal/setting and internal/protocol.
//  3. no-assigned-agent-ui: forbid reading or writing protocol.Issue.AssignedAgent inside gui/*, internal/server/*, and the 5 domain engines (Owner-only model).
//  4. no-sync-ui-rpc: forbid synchronous Bridge.Call(...) and unbounded CallRPC(context.Background(), ...) in migrated UI packages (agents/runtimes) and OnClick closures in gui/components.
func checkSSOTInvariants(pkg *packages.Package, file *ast.File, rp, rel string, importAliases map[string]string, allowLines allowSet, report *GuardReport) {
	if isPkgOrSub(rp, "cmd/ward") {
		return
	}
	checkEnv := !isPkgOrSub(rp, "internal/env") && !isPkgOrSub(rp, "pkg") && !isPkgOrSub(rp, "gui/design")
	checkSecret := !isPkgOrSub(rp, "internal/setting") && !isPkgOrSub(rp, "internal/protocol")
	checkAssignedAgent := isPkgOrSub(rp, "gui") || isPkgOrSub(rp, "internal/server") ||
		isPkgOrSub(rp, "internal/agent") || isPkgOrSub(rp, "internal/note/engine") ||
		isPkgOrSub(rp, "internal/media") || isPkgOrSub(rp, "internal/connector") ||
		isPkgOrSub(rp, "internal/setting")
	checkSyncRPC := isPkgOrSub(rp, "gui/pages/agents") || isPkgOrSub(rp, "gui/pages/runtimes") || isPkgOrSub(rp, "gui/components")

	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.CallExpr:
			if checkSyncRPC {
				checkNoSyncUIRPCCall(pkg, node, rel, allowLines, report)
			}
			if !checkEnv || len(node.Args) != 1 {
				return true
			}
			sel, ok := node.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "Getenv" && sel.Sel.Name != "LookupEnv") {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok || importAliases[id.Name] != "os" {
				return true
			}
			lit, ok := node.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			envName, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			if strings.HasPrefix(envName, "VIBEVALLEY_") || strings.HasPrefix(envName, "DEEPSEEK_") {
				line := pkg.Fset.Position(node.Pos()).Line
				if !allowLines.allows(line, "raw-vibevalley-env") {
					report.Violations = append(report.Violations, Violation{
						Rule:    "no-raw-vibevalley-env",
						Package: pkg.PkgPath,
						File:    rel,
						Line:    line,
						Message: fmt.Sprintf("raw os.%s(%q) bypasses internal/env single source of truth", sel.Sel.Name, envName),
						Fix:     "Read VibeValley/DeepSeek env vars via internal/env (env.VarTrimmed, env.VarFlag, env.Var, env.Home, env.DefaultPort).",
					})
				}
			}

		case *ast.SelectorExpr:
			if (!checkSecret && !checkAssignedAgent) || pkg.TypesInfo == nil {
				return true
			}
			field := node.Sel.Name
			if field != "DeepseekApiKey" && field != "ApiKey" && field != "AssignedAgent" {
				return true
			}
			typ := pkg.TypesInfo.TypeOf(node.X)
			if typ == nil {
				return true
			}
			if ptr, ok := typ.(*types.Pointer); ok {
				typ = ptr.Elem()
			}
			named, ok := typ.(*types.Named)
			if !ok || named.Obj() == nil || named.Obj().Pkg() == nil {
				return true
			}
			if !strings.HasSuffix(named.Obj().Pkg().Path(), "/internal/protocol") {
				return true
			}
			typeName := named.Obj().Name()
			if checkSecret {
				isSecretField := (typeName == "Settings" && field == "DeepseekApiKey") ||
					((typeName == "Provider" || typeName == "MediaAccount") && field == "ApiKey")
				if isSecretField {
					line := pkg.Fset.Position(node.Pos()).Line
					if !allowLines.allows(line, "raw-settings-secret") {
						report.Violations = append(report.Violations, Violation{
							Rule:    "no-raw-settings-secret",
							Package: pkg.PkgPath,
							File:    rel,
							Line:    line,
							Message: fmt.Sprintf("direct access to protocol.%s.%s bypasses internal/setting capability resolver", typeName, field),
							Fix:     "Resolve credentials and vendor routing through internal/setting instead of reading raw Settings secrets.",
						})
					}
				}
			}
			if checkAssignedAgent && typeName == "Issue" && field == "AssignedAgent" {
				line := pkg.Fset.Position(node.Pos()).Line
				if !allowLines.allows(line, "assigned-agent-ui") {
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
		}
		return true
	})
}

func checkNoSyncUIRPCCall(pkg *packages.Package, call *ast.CallExpr, rel string, allowLines allowSet, report *GuardReport) {
	line := pkg.Fset.Position(call.Pos()).Line
	if allowLines.allows(line, "sync-ui-rpc") {
		return
	}
	var baseFun ast.Expr = call.Fun
	switch idx := call.Fun.(type) {
	case *ast.IndexExpr:
		baseFun = idx.X
	case *ast.IndexListExpr:
		baseFun = idx.X
	}
	if sel, ok := baseFun.(*ast.SelectorExpr); ok && (sel.Sel.Name == "Call" || sel.Sel.Name == "CallVoid" || sel.Sel.Name == "CallRaw") && isBridgeType(typeStringOf(pkg, sel.X)) {
		report.Violations = append(report.Violations, Violation{
			Rule:    "no-sync-ui-rpc",
			Package: pkg.PkgPath,
			File:    rel,
			Line:    line,
			Message: "synchronous Bridge.Call blocks the MyGo UI thread",
			Fix:     "Run typed s.Bridge.Call inside s.RunAsync with a timeout context and react to s.Store.Stamps invalidation.",
		})
		return
	}
	sel, ok := baseFun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "CallRPC" || len(call.Args) == 0 {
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
		Message: fmt.Sprintf("unbounded synchronous shell.CallRPC(context.%s(), ...) risks freezing the UI thread", argSel.Sel.Name),
		Fix:     "Run typed s.Bridge.Call inside s.RunAsync with a timeout-bounded context and react to s.Store.Stamps.",
	})
}
