package main

import (
	"fmt"
	"go/ast"
	"path/filepath"
	"strings"

	"golang.org/x/tools/go/packages"
)

var forbiddenPageCalls = map[string]bool{
	"Bump":            true,
	"TrackRev":        true,
	"IsAppRunning":    true,
	"HasLiveWindow":   true,
	"callRPC":          true,
	"callAsync":        true,
	"callConnectorRPC": true,
	"ensureTasks":      true,
	"ensureTasksLocked": true,
}

var forbiddenDualTrackIdents = map[string]bool{
	"SpaceState":             true,
	"BoardSliceOf":           true,
	"SessionViewOf":          true,
	"MediaSummaryOf":         true,
	"ProjectLiveFarm":        true,
	"ProjectLiveSessionView": true,
	"NativeEndpoints":        true,
	"InvokeTyped":            true,
	"CallOptimistic":         true,
	"OptimisticTracker":      true,
	"FakeRuntimePort":        true,
	"LiveRuntimePort":        true,
	"domainCoordinator":      true,
	"defaultVoiceRuntime":    true,
	"AdvanceSlice":           true,
	"ProtocolLegacy":         true,
	"PillTabs":               true,
	"CardBox":                true,
	"SegmentedControl":       true,
	"SegmentedControlBlock":  true,
	"ToggleSwitch":           true,
	"SwitchControl":          true,
	"PopoverSurface":         true,
	"TooltipBox":             true,
	"ModalDialog":            true,
	"ProgressDial":           true,
	"RunTxWithEvents":        true,
	"OpenAiClient":           true,
	"SyncSlices":             true,
	"HasConfiguredProvider":  true,
	"RenderNoProviderBanner": true,
}

var forbiddenPageCallbackFields = map[string]bool{
	"OnOpenShareCard":     true,
	"OnOpenImageLightbox": true,
	"OnOpenMarkdownLink":  true,
	"OnOpenImageShare":    true,
	"OnOpenProject":       true,
}

// checkArchV3Guards enforces single-track architectural invariants eliminated in Waves 8-10:
//  1. [no-page-global-bump]: forbids s.Bump(), s.TrackRev(), Store.Rev, IsAppRunning, HasLiveWindow,
//     direct Router.Push(...), and copy-pasted per-page callRPC/callAsync helpers in non-test gui/pages/...
//  2. [no-raw-store-tx]: forbids db.RunTx / db.RunTxRetry / BeginTx in non-test internal/store/...
//     (outside database.go and migrations.go) and internal/server/...
//  3. [no-legacy-dual-track]: forbids re-introducing retired dual-track identifiers anywhere in non-test
//     internal/... or gui/...
func checkArchV3Guards(pkg *packages.Package, root, modPrefix string, report *GuardReport) {
	rp := relPkg(pkg.PkgPath, modPrefix)

	checkPage := isPkgOrSub(rp, "gui/pages")
	checkStoreTx := isPkgOrSub(rp, "internal/store") || isPkgOrSub(rp, "internal/server")
	checkDualTrack := isPkgOrSub(rp, "internal") || isPkgOrSub(rp, "gui") || isPkgOrSub(rp, "pkg")

	if !checkPage && !checkStoreTx && !checkDualTrack {
		return
	}

	for _, file := range pkg.Syntax {
		filePath := pkg.Fset.Position(file.Package).Filename
		if strings.HasSuffix(filePath, "_test.go") {
			continue
		}
		rel := filepath.ToSlash(relPath(root, filePath))

		if checkPage {
			checkNoPageGlobalBumpOrDualTrack(pkg, file, rel, report)
		}
		if checkStoreTx {
			checkNoRawStoreTx(pkg, file, rel, report)
		}
		if checkDualTrack {
			checkNoLegacyDualTrackIdent(pkg, file, rel, report)
		}
	}
}

func checkNoPageGlobalBumpOrDualTrack(pkg *packages.Package, file *ast.File, rel string, report *GuardReport) {
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.Field:
			for _, name := range node.Names {
				if forbiddenPageCallbackFields[name.Name] {
					report.Violations = append(report.Violations, Violation{
						Rule:    "no-page-global-bump",
						Package: pkg.PkgPath,
						File:    rel,
						Line:    pkg.Fset.Position(name.Pos()).Line,
						Message: fmt.Sprintf("cross-page callback field %q is forbidden in gui/pages/...", name.Name),
						Fix:     "Invoke canonical host commands on gui/state.App (OpenMarkdownLink, OpenShareCard, OpenImageLightbox, OpenImageShare, OpenLocalProject).",
					})
				}
			}
		case *ast.FuncDecl:
			if node.Name != nil && (node.Name.Name == "callRPC" || node.Name.Name == "callAsync" || node.Name.Name == "callConnectorRPC") {
				report.Violations = append(report.Violations, Violation{
					Rule:    "no-page-global-bump",
					Package: pkg.PkgPath,
					File:    rel,
					Line:    pkg.Fset.Position(node.Pos()).Line,
					Message: fmt.Sprintf("per-page RPC wrapper %q is forbidden in gui/pages/...", node.Name.Name),
					Fix:     "Use canonical s.CallOp / s.CallOpVoid on gui/state.App.",
				})
			}
		case *ast.SelectorExpr:
			if node.Sel.Name == "Rev" {
				if selX, ok := node.X.(*ast.SelectorExpr); ok && selX.Sel.Name == "Store" {
					report.Violations = append(report.Violations, Violation{
						Rule:    "no-page-global-bump",
						Package: pkg.PkgPath,
						File:    rel,
						Line:    pkg.Fset.Position(node.Pos()).Line,
						Message: "direct Store.Rev access is forbidden in gui/pages/...",
						Fix:     "Track specific s.Store slice stores via s.TrackSlices(...) and page-local signals via state.TrackLocal(...).",
					})
				}
			}
		case *ast.CallExpr:
			sel, ok := node.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			name := sel.Sel.Name
			if name == "Bump" && len(node.Args) != 0 {
				return true
			}
			if forbiddenPageCalls[name] {
				report.Violations = append(report.Violations, Violation{
					Rule:    "no-page-global-bump",
					Package: pkg.PkgPath,
					File:    rel,
					Line:    pkg.Fset.Position(node.Pos()).Line,
					Message: fmt.Sprintf("legacy dual-track/global page call %s(...) is forbidden in gui/pages/...", name),
					Fix:     "Use s.BumpLocal, state.TrackLocal, s.TrackSlices, s.IsLiveUI(), and s.CallOp/s.CallOpVoid.",
				})
				return true
			}
			if name == "Push" {
				if inner, ok := sel.X.(*ast.SelectorExpr); ok && inner.Sel.Name == "Router" {
					report.Violations = append(report.Violations, Violation{
						Rule:    "no-page-global-bump",
						Package: pkg.PkgPath,
						File:    rel,
						Line:    pkg.Fset.Position(node.Pos()).Line,
						Message: "direct Router.Push(...) bypasses App navigation state in gui/pages/...",
						Fix:     "Use s.Navigate(...) or s.NavigateFrom(...).",
					})
				}
			}
		}
		return true
	})
}

func checkNoRawStoreTx(pkg *packages.Package, file *ast.File, rel string, report *GuardReport) {
	if rel == "internal/store/database.go" || rel == "internal/store/migrations.go" {
		return
	}
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if sel.Sel.Name == "RunTx" || sel.Sel.Name == "RunTxRetry" || sel.Sel.Name == "BeginTx" {
			report.Violations = append(report.Violations, Violation{
				Rule:    "no-raw-store-tx",
				Package: pkg.PkgPath,
				File:    rel,
				Line:    pkg.Fset.Position(call.Pos()).Line,
				Message: fmt.Sprintf("raw transaction call %s(...) bypasses store WriteTx dirty-mask emission", sel.Sel.Name),
				Fix:     "Use Database.WriteTx / WriteTxRetry or repo-level WriteTx so SliceMask + DomainStamps fire atomically on commit.",
			})
		}
		return true
	})
}

func checkNoLegacyDualTrackIdent(pkg *packages.Package, file *ast.File, rel string, report *GuardReport) {
	isStorePkg := strings.HasPrefix(rel, "internal/store/")
	ast.Inspect(file, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		if !forbiddenDualTrackIdents[id.Name] && !(isStorePkg && id.Name == "DurableStore") {
			return true
		}
		report.Violations = append(report.Violations, Violation{
			Rule:    "no-legacy-dual-track",
			Package: pkg.PkgPath,
			File:    rel,
			Line:    pkg.Fset.Position(id.Pos()).Line,
			Message: fmt.Sprintf("retired dual-track identifier %q is forbidden", id.Name),
			Fix:     "Use the single canonical architecture (6-slice projectors, unified Endpoints, RuntimePort, Orchestration, VoiceRuntime, Bridge.Call).",
		})
		return true
	})
}
