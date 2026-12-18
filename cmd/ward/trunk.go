package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// TrunkEdgeKind distinguishes the main business storyline from side branches, callbacks, and async work.
type TrunkEdgeKind string

const (
	EdgeTrunk    TrunkEdgeKind = "TRUNK"
	EdgeBranch   TrunkEdgeKind = "BRANCH"
	EdgeCallback TrunkEdgeKind = "CALLBACK"
	EdgeAsync    TrunkEdgeKind = "ASYNC"
	EdgeIface    TrunkEdgeKind = "IFACE"
)

// TrunkNameGrade evaluates how business-readable a main-trunk function name is.
type TrunkNameGrade string

const (
	NameGradeClear    TrunkNameGrade = "CLEAR"
	NameGradeTechLeak TrunkNameGrade = "TECH_LEAK"
	NameGradeVague    TrunkNameGrade = "VAGUE"
	NameGradeAlias    TrunkNameGrade = "ALIAS"
)

// TrunkNode is one node in a cross-package business entrypoint call tree.
type TrunkNode struct {
	Name      string         `json:"name"`
	Package   string         `json:"package"`
	File      string         `json:"file"`
	Line      int            `json:"line"`
	Edge      TrunkEdgeKind  `json:"edge"`
	CogC      int            `json:"cogC"`
	Params    int            `json:"params"`
	NameGrade TrunkNameGrade `json:"nameGrade"`
	NameNote  string         `json:"nameNote,omitempty"`
	Truncated bool           `json:"truncated,omitempty"`
	Children  []TrunkNode    `json:"children,omitempty"`
}

// TrunkEntry represents one real business entrypoint (API endpoint, GUI page, CLI command, or boot main).
type TrunkEntry struct {
	ID            string      `json:"id"`
	Kind          string      `json:"kind"`   // "api", "page", "cli", "boot"
	Domain        string      `json:"domain"` // business domain: "agent", "channel", "session", "issue", "note", ...
	File          string      `json:"file"`
	Line          int         `json:"line"`
	TrunkSteps    int         `json:"trunkSteps"`
	BranchSteps   int         `json:"branchSteps"`
	CallbackSteps int         `json:"callbackSteps"`
	AsyncSteps    int         `json:"asyncSteps"`
	PackagesCross int         `json:"packagesCrossed"`
	MaxDepth      int         `json:"maxDepth"`
	ClearNames    int         `json:"clearNames"`
	UnclearNames  int         `json:"unclearNames"`
	Nodes         []TrunkNode `json:"nodes,omitempty"`
}

// TrunkDomainStats summarizes business trunk health per domain.
type TrunkDomainStats struct {
	Domain        string  `json:"domain"`
	Entries       int     `json:"entries"`
	TrunkNodes    int     `json:"trunkNodes"`
	CallbackNodes int     `json:"callbackNodes"`
	AsyncNodes    int     `json:"asyncNodes"`
	BranchNodes   int     `json:"branchNodes"`
	ClearPercent  float64 `json:"clearNamePercent"`
	TechLeakNames int     `json:"techLeakNames"`
	VagueNames    int     `json:"vagueNames"`
	AliasNames    int     `json:"aliasNames"`
}

// TrunkNameOffender records a function with an unclear/tech-leaking name on business trunks.
type TrunkNameOffender struct {
	Package    string         `json:"package"`
	Name       string         `json:"name"`
	File       string         `json:"file"`
	Line       int            `json:"line"`
	Grade      TrunkNameGrade `json:"grade"`
	Reason     string         `json:"reason"`
	TrunkCount int            `json:"trunkCount"`
	Domains    []string       `json:"domains"`
}

// TrunkSummary aggregates global business trunk statistics.
type TrunkSummary struct {
	TotalEntries       int     `json:"totalEntries"`
	APIEntries         int     `json:"apiEntries"`
	PageEntries        int     `json:"pageEntries"`
	CLIEntries         int     `json:"cliEntries"`
	BootEntries        int     `json:"bootEntries"`
	UniqueTrunkFuncs   int     `json:"uniqueTrunkFuncs"`
	ClearTrunkFuncs    int     `json:"clearTrunkFuncs"`
	TechLeakTrunkFuncs int     `json:"techLeakTrunkFuncs"`
	VagueTrunkFuncs    int     `json:"vagueTrunkFuncs"`
	AliasTrunkFuncs    int     `json:"aliasTrunkFuncs"`
	ClearNamePercent   float64 `json:"clearNamePercent"`
	TotalCallbacks     int     `json:"totalCallbacks"`
	TotalAsyncEdges    int     `json:"totalAsyncEdges"`
}

// TrunkReport is the complete cross-package Business Trunk Analysis Graph report.
type TrunkReport struct {
	Summary   TrunkSummary        `json:"summary"`
	Domains   []TrunkDomainStats  `json:"domains"`
	Offenders []TrunkNameOffender `json:"offenders"`
	Entries   []TrunkEntry        `json:"entries"`
}

type trunkFuncInfo struct {
	obj         *types.Func
	decl        *ast.FuncDecl
	pkgRel      string
	name        string
	file        string
	line        int
	cogC        int
	params      int
	passThrough bool
	edges       []trunkRawEdge
}

type trunkRawEdge struct {
	target *trunkFuncInfo
	kind   TrunkEdgeKind
}

// RunTrunk builds the cross-package business Trunk Analysis Graph for the workspace.
func RunTrunk(root string, patterns []string, cfg GuardConfig, maxDepth int) (*TrunkReport, error) {
	absRoot, _, pkgs, err := LoadWardPackages(root, patterns)
	if err != nil {
		return nil, err
	}
	return AnalyzeTrunkWithPackages(absRoot, pkgs, cfg, maxDepth), nil
}

// AnalyzeTrunkWithPackages discovers business entrypoints and traces their cross-package
// main trunk, branches, callbacks, async spawns, and interface dispatches.
func AnalyzeTrunkWithPackages(absRoot string, pkgs []*packages.Package, cfg GuardConfig, maxDepth int) *TrunkReport {
	if maxDepth <= 0 {
		maxDepth = 4
	}
	modPrefix := cfg.ModulePrefix
	if modPrefix == "" {
		modPrefix = "vibevalley.dev/vibevalley"
	}

	localPkgs := filterLocalPackages(pkgs, modPrefix)
	fnByObj, allFuncs, concreteNamed := indexLocalTrunkFuncs(absRoot, modPrefix, localPkgs)
	ifaceMethodToImpl := mapSingleImplInterfaces(localPkgs, concreteNamed, fnByObj)
	buildTrunkCallEdges(localPkgs, modPrefix, allFuncs, fnByObj, ifaceMethodToImpl)
	entries := discoverAllTrunkEntries(absRoot, modPrefix, localPkgs, fnByObj, ifaceMethodToImpl)

	report := &TrunkReport{}
	domainAcc := make(map[string]*domainAccumulator)
	ex := &trunkExpander{
		maxDepth:    maxDepth,
		fnByObj:     fnByObj,
		uniqueTrunk: make(map[*trunkFuncInfo]TrunkNameGrade),
		offenderMap: make(map[*trunkFuncInfo]*offenderAccumulator),
	}

	for i := range entries {
		e := &entries[i]
		ex.expandEntry(e)
		accumulateEntrySummary(report, domainAcc, e, fnByObj)
	}

	finalizeTrunkSummary(report, ex.uniqueTrunk)
	report.Domains = buildTrunkDomainStats(domainAcc)
	report.Offenders = buildTrunkOffenders(ex.offenderMap)
	sortTrunkEntries(entries)
	report.Entries = entries
	return report
}

func filterLocalPackages(pkgs []*packages.Package, modPrefix string) []*packages.Package {
	var localPkgs []*packages.Package
	for _, pkg := range pkgs {
		if pkg != nil && strings.HasPrefix(pkg.PkgPath, modPrefix) {
			localPkgs = append(localPkgs, pkg)
		}
	}
	return localPkgs
}

func indexLocalTrunkFuncs(absRoot, modPrefix string, localPkgs []*packages.Package) (map[*types.Func]*trunkFuncInfo, []*trunkFuncInfo, []*types.Named) {
	fnByObj := make(map[*types.Func]*trunkFuncInfo)
	var allFuncs []*trunkFuncInfo
	var concreteNamed []*types.Named
	for _, pkg := range localPkgs {
		if pkg.Types == nil || pkg.TypesInfo == nil {
			continue
		}
		concreteNamed = appendConcreteNamedTypes(concreteNamed, pkg.Types.Scope())
		rp := relPkg(pkg.PkgPath, modPrefix)
		indexPackageTrunkFuncs(absRoot, modPrefix, rp, pkg, fnByObj, &allFuncs)
	}
	return fnByObj, allFuncs, concreteNamed
}

func appendConcreteNamedTypes(dst []*types.Named, scope *types.Scope) []*types.Named {
	for _, name := range scope.Names() {
		tn, ok := scope.Lookup(name).(*types.TypeName)
		if !ok || tn.IsAlias() {
			continue
		}
		named, ok := tn.Type().(*types.Named)
		if !ok {
			continue
		}
		if _, isIf := named.Underlying().(*types.Interface); !isIf {
			dst = append(dst, named)
		}
	}
	return dst
}

func indexPackageTrunkFuncs(absRoot, modPrefix, rp string, pkg *packages.Package, fnByObj map[*types.Func]*trunkFuncInfo, allFuncs *[]*trunkFuncInfo) {
	for _, f := range pkg.Syntax {
		if f == nil {
			continue
		}
		fullName := pkg.Fset.File(f.Pos()).Name()
		if strings.HasSuffix(fullName, "_test.go") || isGeneratedGoFile(fullName) {
			continue
		}
		rf := relPath(absRoot, fullName)
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			obj, ok := pkg.TypesInfo.Defs[fn.Name].(*types.Func)
			if !ok || obj == nil {
				continue
			}
			params, _ := countFuncParams(fn, pkg.TypesInfo)
			info := &trunkFuncInfo{
				obj:         obj,
				decl:        fn,
				pkgRel:      rp,
				name:        funcDisplayName(fn),
				file:        rf,
				line:        pkg.Fset.Position(fn.Pos()).Line,
				cogC:        computeCognitiveComplexity(fn.Body),
				params:      params,
				passThrough: isPassThroughFunc(fn, pkg.TypesInfo, modPrefix),
			}
			fnByObj[obj] = info
			*allFuncs = append(*allFuncs, info)
		}
	}
}

func mapSingleImplInterfaces(localPkgs []*packages.Package, concreteNamed []*types.Named, fnByObj map[*types.Func]*trunkFuncInfo) map[*types.Func]*trunkFuncInfo {
	ifaceMethodToImpl := make(map[*types.Func]*trunkFuncInfo)
	for _, pkg := range localPkgs {
		if pkg.Types == nil {
			continue
		}
		scope := pkg.Types.Scope()
		for _, name := range scope.Names() {
			iface := lookupNonEmptyInterface(scope, name)
			if iface == nil {
				continue
			}
			matched := findUniqueInterfaceImpl(iface, concreteNamed)
			if matched == nil {
				continue
			}
			bindInterfaceMethods(iface, matched, fnByObj, ifaceMethodToImpl)
		}
	}
	return ifaceMethodToImpl
}

func lookupNonEmptyInterface(scope *types.Scope, name string) *types.Interface {
	tn, ok := scope.Lookup(name).(*types.TypeName)
	if !ok || tn.IsAlias() {
		return nil
	}
	named, ok := tn.Type().(*types.Named)
	if !ok {
		return nil
	}
	iface, ok := named.Underlying().(*types.Interface)
	if !ok || iface.NumMethods() == 0 {
		return nil
	}
	return iface
}

func findUniqueInterfaceImpl(iface *types.Interface, concreteNamed []*types.Named) types.Type {
	var matched types.Type
	implCount := 0
	for _, cn := range concreteNamed {
		if types.Implements(cn, iface) {
			matched = cn
			implCount++
		} else if types.Implements(types.NewPointer(cn), iface) {
			matched = types.NewPointer(cn)
			implCount++
		}
		if implCount > 1 {
			return nil
		}
	}
	if implCount != 1 {
		return nil
	}
	return matched
}

func bindInterfaceMethods(iface *types.Interface, matched types.Type, fnByObj, ifaceMethodToImpl map[*types.Func]*trunkFuncInfo) {
	for m := range iface.Methods() {
		obj, _, _ := types.LookupFieldOrMethod(matched, true, m.Pkg(), m.Name())
		if implFn, ok := obj.(*types.Func); ok {
			if target, exists := fnByObj[implFn]; exists {
				ifaceMethodToImpl[m] = target
			}
		}
	}
}

func buildTrunkCallEdges(localPkgs []*packages.Package, modPrefix string, allFuncs []*trunkFuncInfo, fnByObj, ifaceMethodToImpl map[*types.Func]*trunkFuncInfo) {
	pkgByRel := make(map[string]*packages.Package, len(localPkgs))
	for _, pkg := range localPkgs {
		pkgByRel[relPkg(pkg.PkgPath, modPrefix)] = pkg
	}
	for _, fn := range allFuncs {
		pkg := pkgByRel[fn.pkgRel]
		if pkg == nil || pkg.TypesInfo == nil {
			continue
		}
		fn.edges = extractTrunkEdges(fn.decl.Body, fn, pkg.TypesInfo, fnByObj, ifaceMethodToImpl)
	}
}

func discoverAllTrunkEntries(absRoot, modPrefix string, localPkgs []*packages.Package, fnByObj, ifaceMethodToImpl map[*types.Func]*trunkFuncInfo) []TrunkEntry {
	var entries []TrunkEntry
	for _, pkg := range localPkgs {
		rp := relPkg(pkg.PkgPath, modPrefix)
		switch {
		case rp == "internal/server":
			entries = append(entries, discoverServerAPIEntries(absRoot, pkg, fnByObj, ifaceMethodToImpl)...)
		case strings.HasPrefix(rp, "gui/pages/"):
			entries = append(entries, discoverPageEntries(rp, pkg, fnByObj)...)
		case rp == "internal/cli":
			entries = append(entries, discoverCLIEntries(absRoot, pkg, fnByObj)...)
		case strings.HasPrefix(rp, "cmd/vibevalley"):
			entries = append(entries, discoverBootEntries(rp, pkg, fnByObj)...)
		}
	}
	return entries
}

type trunkExpander struct {
	maxDepth    int
	fnByObj     map[*types.Func]*trunkFuncInfo
	uniqueTrunk map[*trunkFuncInfo]TrunkNameGrade
	offenderMap map[*trunkFuncInfo]*offenderAccumulator
}

func (ex *trunkExpander) expandEntry(e *TrunkEntry) {
	pkgsSeen := map[string]bool{}
	expanded := make([]TrunkNode, 0, len(e.Nodes))
	for _, seed := range e.Nodes {
		fn := findTrunkFunc(ex.fnByObj, seed.Package, seed.Name, seed.Line)
		if fn == nil {
			expanded = append(expanded, seed)
			continue
		}
		expanded = append(expanded, ex.expandNode(e, pkgsSeen, fn, seed.Edge, 0, map[*trunkFuncInfo]bool{}))
	}
	e.Nodes = expanded
	e.PackagesCross = len(pkgsSeen)
}

func (ex *trunkExpander) expandNode(e *TrunkEntry, pkgsSeen map[string]bool, fn *trunkFuncInfo, edge TrunkEdgeKind, depth int, path map[*trunkFuncInfo]bool) TrunkNode {
	grade, reason := gradeTrunkBusinessName(fn.name, fn.passThrough)
	node := TrunkNode{
		Name:      fn.name,
		Package:   fn.pkgRel,
		File:      fn.file,
		Line:      fn.line,
		Edge:      edge,
		CogC:      fn.cogC,
		Params:    fn.params,
		NameGrade: grade,
		NameNote:  reason,
	}
	pkgsSeen[fn.pkgRel] = true
	if depth+1 > e.MaxDepth {
		e.MaxDepth = depth + 1
	}
	ex.recordEdgeStats(e, fn, edge, grade, reason)

	if len(fn.edges) == 0 {
		return node
	}
	if depth >= ex.maxDepth || path[fn] {
		node.Truncated = true
		return node
	}
	path[fn] = true
	for _, ce := range fn.edges {
		if isTrunkNoiseFunc(ce.target) {
			continue
		}
		node.Children = append(node.Children, ex.expandNode(e, pkgsSeen, ce.target, ce.kind, depth+1, path))
	}
	delete(path, fn)
	return node
}

func (ex *trunkExpander) recordEdgeStats(e *TrunkEntry, fn *trunkFuncInfo, edge TrunkEdgeKind, grade TrunkNameGrade, reason string) {
	switch edge {
	case EdgeTrunk, EdgeIface:
		e.TrunkSteps++
		if grade == NameGradeClear {
			e.ClearNames++
		} else {
			e.UnclearNames++
		}
		ex.uniqueTrunk[fn] = grade
		if grade != NameGradeClear {
			oa := ex.offenderMap[fn]
			if oa == nil {
				oa = &offenderAccumulator{fn: fn, grade: grade, reason: reason, domains: map[string]bool{}}
				ex.offenderMap[fn] = oa
			}
			oa.trunkCount++
			oa.domains[e.Domain] = true
		}
	case EdgeCallback:
		e.CallbackSteps++
	case EdgeAsync:
		e.AsyncSteps++
	case EdgeBranch:
		e.BranchSteps++
	}
}

func accumulateEntrySummary(report *TrunkReport, domainAcc map[string]*domainAccumulator, e *TrunkEntry, fnByObj map[*types.Func]*trunkFuncInfo) {
	report.Summary.TotalEntries++
	switch e.Kind {
	case "api":
		report.Summary.APIEntries++
	case "page":
		report.Summary.PageEntries++
	case "cli":
		report.Summary.CLIEntries++
	case "boot":
		report.Summary.BootEntries++
	}
	report.Summary.TotalCallbacks += e.CallbackSteps
	report.Summary.TotalAsyncEdges += e.AsyncSteps

	da := domainAcc[e.Domain]
	if da == nil {
		da = &domainAccumulator{domain: e.Domain, uniqueNames: map[*trunkFuncInfo]TrunkNameGrade{}}
		domainAcc[e.Domain] = da
	}
	da.entries++
	da.trunkNodes += e.TrunkSteps
	da.callbackNodes += e.CallbackSteps
	da.asyncNodes += e.AsyncSteps
	da.branchNodes += e.BranchSteps
	collectDomainNames(e.Nodes, fnByObj, da.uniqueNames)
}

func countNameGrades(grades map[*trunkFuncInfo]TrunkNameGrade) (clearN, techN, vagueN, aliasN int) {
	for _, g := range grades {
		switch g {
		case NameGradeClear:
			clearN++
		case NameGradeTechLeak:
			techN++
		case NameGradeVague:
			vagueN++
		case NameGradeAlias:
			aliasN++
		}
	}
	return clearN, techN, vagueN, aliasN
}

func finalizeTrunkSummary(report *TrunkReport, uniqueTrunk map[*trunkFuncInfo]TrunkNameGrade) {
	report.Summary.UniqueTrunkFuncs = len(uniqueTrunk)
	clearN, techN, vagueN, aliasN := countNameGrades(uniqueTrunk)
	report.Summary.ClearTrunkFuncs = clearN
	report.Summary.TechLeakTrunkFuncs = techN
	report.Summary.VagueTrunkFuncs = vagueN
	report.Summary.AliasTrunkFuncs = aliasN
	if report.Summary.UniqueTrunkFuncs > 0 {
		report.Summary.ClearNamePercent = round2(100.0 * float64(clearN) / float64(report.Summary.UniqueTrunkFuncs))
	}
}

func buildTrunkDomainStats(domainAcc map[string]*domainAccumulator) []TrunkDomainStats {
	domains := make([]TrunkDomainStats, 0, len(domainAcc))
	for _, da := range domainAcc {
		clearN, techN, vagueN, aliasN := countNameGrades(da.uniqueNames)
		pct := 100.0
		if total := len(da.uniqueNames); total > 0 {
			pct = round2(100.0 * float64(clearN) / float64(total))
		}
		domains = append(domains, TrunkDomainStats{
			Domain:        da.domain,
			Entries:       da.entries,
			TrunkNodes:    da.trunkNodes,
			CallbackNodes: da.callbackNodes,
			AsyncNodes:    da.asyncNodes,
			BranchNodes:   da.branchNodes,
			ClearPercent:  pct,
			TechLeakNames: techN,
			VagueNames:    vagueN,
			AliasNames:    aliasN,
		})
	}
	slices.SortFunc(domains, func(a, b TrunkDomainStats) int {
		if a.Entries != b.Entries {
			return b.Entries - a.Entries
		}
		return strings.Compare(a.Domain, b.Domain)
	})
	return domains
}

func buildTrunkOffenders(offenderMap map[*trunkFuncInfo]*offenderAccumulator) []TrunkNameOffender {
	offenders := make([]TrunkNameOffender, 0, len(offenderMap))
	for _, oa := range offenderMap {
		doms := make([]string, 0, len(oa.domains))
		for d := range oa.domains {
			doms = append(doms, d)
		}
		slices.Sort(doms)
		offenders = append(offenders, TrunkNameOffender{
			Package:    oa.fn.pkgRel,
			Name:       oa.fn.name,
			File:       oa.fn.file,
			Line:       oa.fn.line,
			Grade:      oa.grade,
			Reason:     oa.reason,
			TrunkCount: oa.trunkCount,
			Domains:    doms,
		})
	}
	slices.SortFunc(offenders, func(a, b TrunkNameOffender) int {
		if a.TrunkCount != b.TrunkCount {
			return b.TrunkCount - a.TrunkCount
		}
		return strings.Compare(a.Package+"."+a.Name, b.Package+"."+b.Name)
	})
	return offenders
}

func sortTrunkEntries(entries []TrunkEntry) {
	slices.SortFunc(entries, func(a, b TrunkEntry) int {
		if a.Domain != b.Domain {
			return strings.Compare(a.Domain, b.Domain)
		}
		if a.Kind != b.Kind {
			return strings.Compare(a.Kind, b.Kind)
		}
		return strings.Compare(a.ID, b.ID)
	})
}

type domainAccumulator struct {
	domain        string
	entries       int
	trunkNodes    int
	callbackNodes int
	asyncNodes    int
	branchNodes   int
	uniqueNames   map[*trunkFuncInfo]TrunkNameGrade
}

type offenderAccumulator struct {
	fn         *trunkFuncInfo
	grade      TrunkNameGrade
	reason     string
	trunkCount int
	domains    map[string]bool
}

func collectDomainNames(nodes []TrunkNode, fnByObj map[*types.Func]*trunkFuncInfo, dst map[*trunkFuncInfo]TrunkNameGrade) {
	for _, n := range nodes {
		if n.Edge == EdgeTrunk || n.Edge == EdgeIface {
			if fn := findTrunkFunc(fnByObj, n.Package, n.Name, n.Line); fn != nil {
				dst[fn] = n.NameGrade
			}
		}
		if len(n.Children) > 0 {
			collectDomainNames(n.Children, fnByObj, dst)
		}
	}
}

func findTrunkFunc(fnByObj map[*types.Func]*trunkFuncInfo, pkgRel, name string, line int) *trunkFuncInfo {
	for _, fn := range fnByObj {
		if fn.pkgRel == pkgRel && fn.name == name && fn.line == line {
			return fn
		}
	}
	return nil
}

// extractTrunkEdges walks a function body in source order, classifying each local call edge
// into TRUNK, BRANCH (error/defer/fallback), CALLBACK (closure/method-arg), ASYNC (go), or IFACE.
func extractTrunkEdges(body *ast.BlockStmt, self *trunkFuncInfo, info *types.Info, fnByObj map[*types.Func]*trunkFuncInfo, ifaceMap map[*types.Func]*trunkFuncInfo) []trunkRawEdge {
	if body == nil || info == nil {
		return nil
	}
	var edges []trunkRawEdge
	seen := make(map[*trunkFuncInfo]TrunkEdgeKind)

	record := func(target *trunkFuncInfo, kind TrunkEdgeKind) {
		if target == nil || target == self {
			return
		}
		if prev, exists := seen[target]; exists {
			// Upgrade BRANCH to TRUNK if the same target is also on the main line.
			if prev == EdgeBranch && (kind == EdgeTrunk || kind == EdgeIface) {
				seen[target] = kind
				for i := range edges {
					if edges[i].target == target {
						edges[i].kind = kind
						break
					}
				}
			}
			return
		}
		seen[target] = kind
		edges = append(edges, trunkRawEdge{target: target, kind: kind})
	}

	resolveTarget := func(obj *types.Func) (*trunkFuncInfo, bool) {
		if obj == nil {
			return nil, false
		}
		if fn, ok := fnByObj[obj]; ok {
			return fn, false
		}
		if fn, ok := ifaceMap[obj]; ok {
			return fn, true
		}
		return nil, false
	}

	var walkNode func(n ast.Node, ctxKind TrunkEdgeKind)
	walkNode = func(n ast.Node, ctxKind TrunkEdgeKind) {
		if n == nil {
			return
		}
		switch node := n.(type) {
		case *ast.BlockStmt:
			for _, st := range node.List {
				walkNode(st, ctxKind)
			}
		case *ast.GoStmt:
			walkNode(node.Call, EdgeAsync)
		case *ast.DeferStmt:
			walkNode(node.Call, EdgeBranch)
		case *ast.FuncLit:
			nextKind := EdgeCallback
			if ctxKind == EdgeAsync {
				nextKind = EdgeAsync
			}
			walkNode(node.Body, nextKind)
		case *ast.IfStmt:
			walkNode(node.Init, ctxKind)
			walkNode(node.Cond, ctxKind)
			bodyKind := ctxKind
			if isErrorGuardCond(node.Cond) && ctxKind == EdgeTrunk {
				bodyKind = EdgeBranch
			}
			walkNode(node.Body, bodyKind)
			walkNode(node.Else, ctxKind)
		case *ast.CallExpr:
			if lit, ok := node.Fun.(*ast.FuncLit); ok {
				walkNode(lit, ctxKind)
			} else if obj := resolveCallTargetFunc(node, info); obj != nil {
				if target, viaIface := resolveTarget(obj); target != nil {
					kind := ctxKind
					if viaIface && kind == EdgeTrunk {
						kind = EdgeIface
					}
					record(target, kind)
				}
			}
			// Walk arguments: detect method values passed as callbacks AND closures.
			for _, arg := range node.Args {
				if cbObj := resolveFuncValueExpr(arg, info); cbObj != nil {
					if target, _ := resolveTarget(cbObj); target != nil {
						record(target, EdgeCallback)
						continue
					}
				}
				walkNode(arg, ctxKind)
			}
			// Walk chained receiver calls (e.g. a().b()).
			if sel, ok := node.Fun.(*ast.SelectorExpr); ok {
				walkNode(sel.X, ctxKind)
			}
		default:
			ast.Inspect(node, func(child ast.Node) bool {
				if child == nil || child == node {
					return true
				}
				switch child.(type) {
				case *ast.GoStmt, *ast.DeferStmt, *ast.FuncLit, *ast.IfStmt, *ast.CallExpr, *ast.BlockStmt:
					walkNode(child, ctxKind)
					return false
				}
				return true
			})
		}
	}

	walkNode(body, EdgeTrunk)
	return edges
}

func isErrorGuardCond(cond ast.Expr) bool {
	bin, ok := cond.(*ast.BinaryExpr)
	if !ok {
		return false
	}
	hasErr := func(e ast.Expr) bool {
		id, ok := e.(*ast.Ident)
		return ok && (id.Name == "err" || strings.HasSuffix(id.Name, "Err"))
	}
	hasNil := func(e ast.Expr) bool {
		id, ok := e.(*ast.Ident)
		return ok && id.Name == "nil"
	}
	return bin.Op.String() == "!=" && ((hasErr(bin.X) && hasNil(bin.Y)) || (hasNil(bin.X) && hasErr(bin.Y)))
}

func resolveFuncValueExpr(expr ast.Expr, info *types.Info) *types.Func {
	if expr == nil || info == nil {
		return nil
	}
	switch e := expr.(type) {
	case *ast.Ident:
		if fn, ok := info.Uses[e].(*types.Func); ok {
			return fn
		}
	case *ast.SelectorExpr:
		if fn, ok := info.Uses[e.Sel].(*types.Func); ok {
			return fn
		}
		if sel, ok := info.Selections[e]; ok {
			if fn, ok := sel.Obj().(*types.Func); ok {
				return fn
			}
		}
	}
	return nil
}

// isTrunkNoiseFunc filters low-level plumbing helpers (cloners, timestamp getters, trivial UI text checks)
// so business trunk trees highlight meaningful domain steps.
func isTrunkNoiseFunc(fn *trunkFuncInfo) bool {
	if fn == nil {
		return true
	}
	base := fn.name
	if idx := strings.LastIndex(base, "."); idx >= 0 {
		base = base[idx+1:]
	}
	if strings.HasPrefix(base, "clone") && fn.cogC <= 15 {
		return true
	}
	switch base {
	case "nowMS", "ptrEqual", "isZh", "isChannelZh", "tr", "t", "NewApiError", "ErrBadRequest", "ErrNotFound", "ErrInternal":
		return true
	}
	return false
}

// discoverServerAPIEntries extracts every endpoint registered via bind*(r, protocol.Endpoint*, handler)
// inside internal/server/router.go:registerEndpoints.
func discoverServerAPIEntries(absRoot string, pkg *packages.Package, fnByObj map[*types.Func]*trunkFuncInfo, ifaceMap map[*types.Func]*trunkFuncInfo) []TrunkEntry {
	if pkg.TypesInfo == nil {
		return nil
	}
	var out []TrunkEntry
	for _, f := range pkg.Syntax {
		if f == nil {
			continue
		}
		full := pkg.Fset.File(f.Pos()).Name()
		if !strings.HasSuffix(full, "router.go") {
			continue
		}
		rf := relPath(absRoot, full)
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name == nil || fn.Name.Name != "registerEndpoints" || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) < 3 {
					return true
				}
				calleeIdent, ok := call.Fun.(*ast.Ident)
				if !ok || !strings.HasPrefix(calleeIdent.Name, "bind") {
					return true
				}
				epSel, ok := call.Args[1].(*ast.SelectorExpr)
				if !ok || !strings.HasPrefix(epSel.Sel.Name, "Endpoint") {
					return true
				}
				epName := strings.TrimPrefix(epSel.Sel.Name, "Endpoint")
				entry := TrunkEntry{
					ID:     "API:" + epName,
					Kind:   "api",
					Domain: inferDomainFromEndpointName(epName),
					File:   rf,
					Line:   pkg.Fset.Position(call.Pos()).Line,
				}
				handlerExpr := call.Args[2]
				if targetObj := resolveFuncValueExpr(handlerExpr, pkg.TypesInfo); targetObj != nil {
					if target := resolveSeed(targetObj, fnByObj, ifaceMap); target != nil {
						entry.Nodes = append(entry.Nodes, TrunkNode{
							Name: target.name, Package: target.pkgRel, Line: target.line, Edge: EdgeTrunk,
						})
					}
				} else if lit, ok := handlerExpr.(*ast.FuncLit); ok {
					edges := extractTrunkEdges(lit.Body, nil, pkg.TypesInfo, fnByObj, ifaceMap)
					for _, e := range edges {
						if isTrunkNoiseFunc(e.target) {
							continue
						}
						entry.Nodes = append(entry.Nodes, TrunkNode{
							Name: e.target.name, Package: e.target.pkgRel, Line: e.target.line, Edge: e.kind,
						})
					}
				}
				out = append(out, entry)
				return false
			})
		}
	}
	return out
}

func resolveSeed(obj *types.Func, fnByObj map[*types.Func]*trunkFuncInfo, ifaceMap map[*types.Func]*trunkFuncInfo) *trunkFuncInfo {
	if fn, ok := fnByObj[obj]; ok {
		return fn
	}
	if fn, ok := ifaceMap[obj]; ok {
		return fn
	}
	return nil
}

func inferDomainFromEndpointName(epName string) string {
	words := splitCamelWords(epName)
	if len(words) == 0 {
		return "other"
	}
	switch words[0] {
	case "agent", "skill", "runtime", "memory", "mcp", "provider", "preset", "teammate":
		return "agent"
	case "session", "turn", "trajectory":
		return "session"
	case "channel", "dm", "chat", "message":
		return "channel"
	case "issue", "board", "kanban", "sprint", "project", "workspace", "repo", "git":
		return "project_board"
	case "note", "doc", "base", "folder", "block":
		return "note"
	case "media", "voice", "audio", "tts", "asr", "call":
		return "media"
	case "user", "team", "auth", "invite", "member":
		return "user"
	case "cron", "schedule", "machine", "settings", "system", "health", "debug", "daemon", "update":
		return "system"
	default:
		return words[0]
	}
}

func discoverPageEntries(pkgRel string, pkg *packages.Package, fnByObj map[*types.Func]*trunkFuncInfo) []TrunkEntry {
	pageName := strings.TrimPrefix(pkgRel, "gui/pages/")
	var out []TrunkEntry
	for _, fn := range fnByObj {
		if fn.pkgRel != pkgRel {
			continue
		}
		if fn.name == "Page.Render" {
			out = append(out, TrunkEntry{
				ID:     "PAGE:" + pageName,
				Kind:   "page",
				Domain: "ui_" + pageName,
				File:   fn.file,
				Line:   fn.line,
				Nodes: []TrunkNode{{
					Name: fn.name, Package: fn.pkgRel, Line: fn.line, Edge: EdgeTrunk,
				}},
			})
		}
	}
	return out
}

func discoverCLIEntries(absRoot string, pkg *packages.Package, fnByObj map[*types.Func]*trunkFuncInfo) []TrunkEntry {
	if pkg.TypesInfo == nil {
		return nil
	}
	var out []TrunkEntry
	for _, f := range pkg.Syntax {
		if f == nil {
			continue
		}
		full := pkg.Fset.File(f.Pos()).Name()
		if strings.HasSuffix(full, "_test.go") {
			continue
		}
		rf := relPath(absRoot, full)
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name == nil || fn.Name.Name != "dispatchCommand" || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				cc, ok := n.(*ast.CaseClause)
				if !ok || len(cc.List) == 0 {
					return true
				}
				var cmdLabel string
				if bl, ok := cc.List[0].(*ast.BasicLit); ok {
					cmdLabel = strings.Trim(bl.Value, `"`)
				}
				if cmdLabel == "" {
					return true
				}
				var seeds []TrunkNode
				for _, st := range cc.Body {
					ast.Inspect(st, func(cn ast.Node) bool {
						call, ok := cn.(*ast.CallExpr)
						if !ok {
							return true
						}
						if obj := resolveCallTargetFunc(call, pkg.TypesInfo); obj != nil {
							if target, ok := fnByObj[obj]; ok {
								seeds = append(seeds, TrunkNode{
									Name: target.name, Package: target.pkgRel, Line: target.line, Edge: EdgeTrunk,
								})
							}
						}
						return true
					})
				}
				if len(seeds) > 0 {
					out = append(out, TrunkEntry{
						ID:     "CLI:" + cmdLabel,
						Kind:   "cli",
						Domain: "cli",
						File:   rf,
						Line:   pkg.Fset.Position(cc.Pos()).Line,
						Nodes:  seeds,
					})
				}
				return true
			})
		}
	}
	return out
}

func discoverBootEntries(pkgRel string, pkg *packages.Package, fnByObj map[*types.Func]*trunkFuncInfo) []TrunkEntry {
	binName := strings.TrimPrefix(pkgRel, "cmd/")
	var out []TrunkEntry
	for _, fn := range fnByObj {
		if fn.pkgRel == pkgRel && fn.name == "main" {
			out = append(out, TrunkEntry{
				ID:     "BOOT:" + binName,
				Kind:   "boot",
				Domain: "boot",
				File:   fn.file,
				Line:   fn.line,
				Nodes: []TrunkNode{{
					Name: fn.name, Package: fn.pkgRel, Line: fn.line, Edge: EdgeTrunk,
				}},
			})
		}
	}
	return out
}

// gradeTrunkBusinessName assesses whether a function on a business trunk reads like clear
// domain language versus technical plumbing, vague filler, or pass-through alias noise.
func gradeTrunkBusinessName(displayName string, isPassThrough bool) (TrunkNameGrade, string) {
	if hint := detectVagueSpineName(displayName, true); hint != "" {
		if strings.HasPrefix(hint, "impl-leak(") {
			return NameGradeTechLeak, hint
		}
		return NameGradeVague, hint
	}
	base := displayName
	if idx := strings.LastIndex(base, "."); idx >= 0 {
		base = base[idx+1:]
	}
	words := splitCamelWords(base)
	for _, w := range words {
		switch w {
		case "locked", "rpc", "sync", "async", "raw", "wire", "shim", "wrapper", "adapter", "plumbing":
			// Exclude standard domain phrases like "syncSessions" / "syncWorkspace" where sync is a leading business verb.
			if w == "sync" && len(words) > 0 && words[0] == "sync" {
				continue
			}
			return NameGradeTechLeak, "tech-jargon(" + w + ")"
		}
	}
	if isPassThrough {
		return NameGradeAlias, "pass-through-alias"
	}
	return NameGradeClear, ""
}

func printTrunkSummary(r *TrunkReport, topN int) {
	if topN <= 0 {
		topN = 20
	}
	s := r.Summary
	fmt.Printf("ward trunk (主干分析图): %d business entrypoints (api=%d page=%d cli=%d boot=%d)\n",
		s.TotalEntries, s.APIEntries, s.PageEntries, s.CLIEntries, s.BootEntries)
	fmt.Printf("  Main Trunk Naming: %d unique trunk funcs | clear=%d (%.1f%%) | tech_leak=%d | vague=%d | alias=%d\n",
		s.UniqueTrunkFuncs, s.ClearTrunkFuncs, s.ClearNamePercent, s.TechLeakTrunkFuncs, s.VagueTrunkFuncs, s.AliasTrunkFuncs)
	fmt.Printf("  Non-Linear Edges:  callbacks=%d | async_goroutines=%d\n", s.TotalCallbacks, s.TotalAsyncEdges)

	fmt.Printf("\n=== BUSINESS DOMAINS ===\n")
	fmt.Printf("  %-18s %7s %7s %9s %6s %7s %8s  (tech / vague / alias)\n",
		"DOMAIN", "ENTRIES", "TRUNK", "CALLBACK", "ASYNC", "BRANCH", "CLEAR%")
	for _, d := range r.Domains {
		fmt.Printf("  %-18s %7d %7d %9d %6d %7d %7.1f%%  (%d / %d / %d)\n",
			d.Domain, d.Entries, d.TrunkNodes, d.CallbackNodes, d.AsyncNodes, d.BranchNodes,
			d.ClearPercent, d.TechLeakNames, d.VagueNames, d.AliasNames)
	}

	if len(r.Offenders) > 0 {
		limit := min(len(r.Offenders), topN)
		fmt.Printf("\n=== TOP TRUNK NAMING TARGETS (ranked by business-trunk impact, showing %d/%d) ===\n", limit, len(r.Offenders))
		for _, o := range r.Offenders[:limit] {
			fmt.Printf("  [%-9s] x%-3d %s.%s (%s:%d) — %s [domains: %s]\n",
				o.Grade, o.TrunkCount, o.Package, o.Name, o.File, o.Line, o.Reason, strings.Join(o.Domains, ","))
		}
	}
}

func printTrunkTrees(r *TrunkReport, domainFilter, entryFilter string, topN int) {
	if topN <= 0 {
		topN = 15
	}
	matched := 0
	for _, e := range r.Entries {
		if domainFilter != "" && domainFilter != "*" && e.Domain != domainFilter && !strings.Contains(e.Domain, domainFilter) {
			continue
		}
		if entryFilter != "" && !strings.Contains(strings.ToLower(e.ID), strings.ToLower(entryFilter)) {
			continue
		}
		matched++
		if matched > topN {
			continue
		}
		fmt.Printf("\n=== %s [%s | domain=%s] (%s:%d) ===\n", e.ID, e.Kind, e.Domain, e.File, e.Line)
		fmt.Printf("  trunk=%d branch=%d callback=%d async=%d | pkgs=%d depth=%d | names: clear=%d unclear=%d\n",
			e.TrunkSteps, e.BranchSteps, e.CallbackSteps, e.AsyncSteps, e.PackagesCross, e.MaxDepth, e.ClearNames, e.UnclearNames)
		for i, node := range e.Nodes {
			printTrunkNode(node, "", i == len(e.Nodes)-1)
		}
	}
	if matched == 0 {
		fmt.Printf("ward trunk: no entrypoints matched domain=%q entry=%q\n", domainFilter, entryFilter)
	} else if matched > topN {
		fmt.Printf("\n... +%d more matching entrypoints (pass --top to show more)\n", matched-topN)
	}
}

func printTrunkNode(n TrunkNode, prefix string, isLast bool) {
	conn := "├─"
	if isLast {
		conn = "└─"
	}
	arrow := "▶"
	switch n.Edge {
	case EdgeCallback:
		arrow = "↩"
	case EdgeAsync:
		arrow = "⚡"
	case EdgeIface:
		arrow = "◇"
	case EdgeBranch:
		arrow = "·"
	}
	note := ""
	if n.NameGrade != NameGradeClear {
		note = fmt.Sprintf(" !%s:%s", n.NameGrade, n.NameNote)
	}
	if n.Truncated {
		note += " ..."
	}
	fmt.Printf("  %s%s%s [%-8s] %s.%s (%s:%d) [CogC=%d]%s\n",
		prefix, conn, arrow, n.Edge, n.Package, n.Name, n.File, n.Line, n.CogC, note)

	nextPrefix := prefix + "│  "
	if isLast {
		nextPrefix = prefix + "   "
	}
	for i, ch := range n.Children {
		printTrunkNode(ch, nextPrefix, i == len(n.Children)-1)
	}
}

func runTrunkCommand(root string, patterns []string, cfg GuardConfig, asJSON bool, domainFilter, entryFilter string, topN, maxDepth int) int {
	report, err := RunTrunk(root, patterns, cfg, maxDepth)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ward trunk error: %v\n", err)
		return 2
	}
	if asJSON {
		writeJSONStdout(report)
		return 0
	}
	if domainFilter != "" || entryFilter != "" {
		printTrunkTrees(report, domainFilter, entryFilter, topN)
	} else {
		printTrunkSummary(report, topN)
	}
	return 0
}
