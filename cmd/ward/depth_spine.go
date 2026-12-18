package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// SpineNodeRole classifies a function's role in the package narrative structure.
// Main spines are held to strict narrative clarity; branches allow contained pragmatic
// workarounds while flagging leaky mechanical cuts and overgrown dark corners.
type SpineNodeRole string

const (
	RoleSpineClear        SpineNodeRole = "SPINE:CLEAR"
	RoleSpineOK           SpineNodeRole = "SPINE:OK"
	RoleSpineMuddy        SpineNodeRole = "SPINE:MUDDY"
	RoleBranchClean       SpineNodeRole = "BRANCH:CLEAN"
	RoleBranchWorkaround  SpineNodeRole = "BRANCH:WORKAROUND"
	RoleBranchLeakyCut    SpineNodeRole = "BRANCH:LEAKY_CUT"
	RoleBranchDarkCorner  SpineNodeRole = "BRANCH:DARK_CORNER"
	RoleBranchPassThrough SpineNodeRole = "BRANCH:PASSTHROUGH"
	RoleBranchShared      SpineNodeRole = "SHARED"
)

// SpineTreeNode is a rendered node in a package's narrative call skeleton.
type SpineTreeNode struct {
	Name            string          `json:"name"`
	File            string          `json:"file"`
	Line            int             `json:"line"`
	LOC             int             `json:"loc"`
	Exported        bool            `json:"exported"`
	Params          int             `json:"params"`
	BoolParams      int             `json:"boolParams"`
	CC              int             `json:"cc"`
	CogC            int             `json:"cogC"`
	InDeg           int             `json:"inDeg"`
	OutDeg          int             `json:"outDeg"`
	ExternalCallers int             `json:"externalCallers"`
	SubtreeNodes    int             `json:"subtreeNodes"`
	SubtreeCogC     int             `json:"subtreeCogC"`
	MaxDepth        int             `json:"maxDepth"`
	Role            SpineNodeRole   `json:"role"`
	NameHint        string          `json:"nameHint,omitempty"`
	Truncated       bool            `json:"truncated,omitempty"`
	Children        []SpineTreeNode `json:"children,omitempty"`
}

// PackageSpine summarizes the extracted narrative mainlines and branch health for one package.
type PackageSpine struct {
	Package             string          `json:"package"`
	TotalFuncs          int             `json:"totalFuncs"`
	TrivialOmitted      int             `json:"trivialOmitted"`
	SpineRoots          int             `json:"spineRoots"`
	ClearSpines         int             `json:"clearSpines"`
	MuddySpines         int             `json:"muddySpines"`
	VagueSpineNames     int             `json:"vagueSpineNames"`
	ContainedWorkaround int             `json:"containedWorkarounds"`
	LeakyCuts           int             `json:"leakyCuts"`
	DarkCorners         int             `json:"darkCorners"`
	Roots               []SpineTreeNode `json:"roots,omitempty"`
}

// SpineSummary aggregates narrative spine metrics across all analyzed packages.
type SpineSummary struct {
	TotalRoots          int `json:"totalRoots"`
	ClearSpines         int `json:"clearSpines"`
	MuddySpines         int `json:"muddySpines"`
	VagueSpineNames     int `json:"vagueSpineNames"`
	ContainedWorkaround int `json:"containedWorkarounds"`
	LeakyCuts           int `json:"leakyCuts"`
	DarkCorners         int `json:"darkCorners"`
}

type spineFuncNode struct {
	obj             *types.Func
	decl            *ast.FuncDecl
	name            string
	file            string
	line            int
	loc             int
	exported        bool
	params          int
	boolParams      int
	cc              int
	cogC            int
	passThrough     bool
	externalCallers int
	inDeg           int
	callees         []*spineFuncNode
	subtreeNodes    int
	subtreeCogC     int
	maxDepth        int
}

// buildExternalCallerCounts counts how many distinct cross-package call sites reference each
// local package function or method, identifying true external entrypoints.
func buildExternalCallerCounts(localPkgs []*packages.Package) map[*types.Func]int {
	counts := make(map[*types.Func]int)
	for _, pkg := range localPkgs {
		if pkg.Types == nil || pkg.TypesInfo == nil {
			continue
		}
		for _, f := range pkg.Syntax {
			if f == nil {
				continue
			}
			fname := pkg.Fset.File(f.Pos()).Name()
			if strings.HasSuffix(fname, "_test.go") || isGeneratedGoFile(fname) {
				continue
			}
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				callee := resolveCallTargetFunc(call, pkg.TypesInfo)
				if callee != nil && callee.Pkg() != nil && callee.Pkg() != pkg.Types {
					counts[callee]++
				}
				return true
			})
		}
	}
	return counts
}

func resolveCallTargetFunc(call *ast.CallExpr, info *types.Info) *types.Func {
	if call == nil || info == nil {
		return nil
	}
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		if fn, ok := info.Uses[fun].(*types.Func); ok {
			return fn
		}
	case *ast.SelectorExpr:
		if fn, ok := info.Uses[fun.Sel].(*types.Func); ok {
			return fn
		}
		if sel, ok := info.Selections[fun]; ok {
			if fn, ok := sel.Obj().(*types.Func); ok {
				return fn
			}
		}
	}
	return nil
}

func countFuncParams(fn *ast.FuncDecl, info *types.Info) (total, bools int) {
	if fn == nil || fn.Type == nil || fn.Type.Params == nil {
		return 0, 0
	}
	for _, field := range fn.Type.Params.List {
		n := max(1, len(field.Names))
		total += n
		if info != nil && field.Type != nil {
			if tv := info.TypeOf(field.Type); tv != nil {
				if basic, ok := tv.Underlying().(*types.Basic); ok && basic.Kind() == types.Bool {
					bools += n
				}
			}
		}
	}
	return total, bools
}

func isNarrativeExported(fn *ast.FuncDecl, pkgName string) bool {
	if fn == nil || fn.Name == nil {
		return false
	}
	name := fn.Name.Name
	if name == "init" {
		return false
	}
	if pkgName == "main" && name == "main" {
		return true
	}
	if !ast.IsExported(name) {
		return false
	}
	if fn.Recv != nil {
		recv := receiverTypeName(fn.Recv)
		if recv != "" && !ast.IsExported(recv) {
			return false
		}
	}
	return true
}

func isNoiseMethodName(name string) bool {
	switch name {
	case "init", "String", "Error", "GoString", "MarshalJSON", "UnmarshalJSON", "Close":
		return true
	}
	return false
}

// analyzePackageSpine constructs the source-ordered intra-package call graph, extracts
// primary narrative entrypoints (spines), and classifies branches asymmetrically.
func analyzePackageSpine(absRoot, modPrefix, pkgRel string, pkg *packages.Package, files []*ast.File, extCallers map[*types.Func]int) PackageSpine {
	ps := PackageSpine{Package: pkgRel}
	if pkg.Types == nil || pkg.TypesInfo == nil || len(files) == 0 {
		return ps
	}

	nodesByObj := make(map[*types.Func]*spineFuncNode)
	var nodes []*spineFuncNode

	for _, f := range files {
		fname := relPath(absRoot, pkg.Fset.File(f.Pos()).Name())
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			obj, ok := pkg.TypesInfo.Defs[fn.Name].(*types.Func)
			if !ok || obj == nil {
				continue
			}
			startLine := pkg.Fset.Position(fn.Pos()).Line
			endLine := pkg.Fset.Position(fn.End()).Line
			params, boolParams := countFuncParams(fn, pkg.TypesInfo)
			node := &spineFuncNode{
				obj:             obj,
				decl:            fn,
				name:            funcDisplayName(fn),
				file:            fname,
				line:            startLine,
				loc:             max(1, endLine-startLine+1),
				exported:        isNarrativeExported(fn, pkg.Name),
				params:          params,
				boolParams:      boolParams,
				cc:              computeCyclomaticComplexity(fn.Body),
				cogC:            computeCognitiveComplexity(fn.Body),
				passThrough:     isPassThroughFunc(fn, pkg.TypesInfo, modPrefix),
				externalCallers: extCallers[obj],
			}
			nodesByObj[obj] = node
			nodes = append(nodes, node)
		}
	}
	ps.TotalFuncs = len(nodes)
	if len(nodes) == 0 {
		return ps
	}

	// Build source-ordered intra-package call edges (deduplicated per caller).
	for _, caller := range nodes {
		seen := make(map[*spineFuncNode]bool)
		ast.Inspect(caller.decl.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			targetObj := resolveCallTargetFunc(call, pkg.TypesInfo)
			if targetObj == nil {
				return true
			}
			callee, ok := nodesByObj[targetObj]
			if !ok || callee == caller || seen[callee] {
				return true
			}
			seen[callee] = true
			caller.callees = append(caller.callees, callee)
			callee.inDeg++
			return true
		})
	}

	// Compute subtree reachability and max call-chain depth per node.
	for _, node := range nodes {
		visited := make(map[*spineFuncNode]bool)
		var walk func(cur *spineFuncNode, depth int)
		walk = func(cur *spineFuncNode, depth int) {
			if visited[cur] {
				return
			}
			visited[cur] = true
			node.subtreeNodes++
			node.subtreeCogC += cur.cogC
			if depth > node.maxDepth {
				node.maxDepth = depth
			}
			for _, child := range cur.callees {
				walk(child, depth+1)
			}
		}
		walk(node, 1)
	}

	// Classify branch-level metrics across private functions.
	for _, node := range nodes {
		if node.exported {
			continue
		}
		switch classifyBranchRole(node) {
		case RoleBranchWorkaround:
			ps.ContainedWorkaround++
		case RoleBranchLeakyCut:
			ps.LeakyCuts++
		case RoleBranchDarkCorner:
			ps.DarkCorners++
		}
	}

	// Identify non-trivial spine roots.
	var roots []*spineFuncNode
	for _, node := range nodes {
		if isNoiseMethodName(node.decl.Name.Name) {
			continue
		}
		isTrivial := node.subtreeNodes == 1 && node.cogC <= 2 && node.loc <= 12 && len(node.callees) == 0
		if node.exported {
			if isTrivial {
				ps.TrivialOmitted++
				continue
			}
			if node.inDeg == 0 || node.externalCallers > 0 {
				roots = append(roots, node)
			}
			continue
		}
		if node.inDeg == 0 && (node.subtreeNodes >= 2 || node.cogC >= 20) {
			roots = append(roots, node)
		}
	}

	// Sort roots by narrative weight: external usage + exportedness + subtree complexity + fan-out.
	narrativeWeight := func(n *spineFuncNode) int {
		w := n.externalCallers*25 + n.subtreeCogC + n.subtreeNodes*8
		if n.exported {
			w += 30
		}
		if n.inDeg == 0 {
			w += 20
		}
		return w
	}
	slices.SortFunc(roots, func(a, b *spineFuncNode) int {
		wa, wb := narrativeWeight(a), narrativeWeight(b)
		if wa != wb {
			return wb - wa
		}
		return strings.Compare(a.name, b.name)
	})

	ps.SpineRoots = len(roots)
	seenVague := make(map[string]bool)
	for _, r := range roots {
		role := classifySpineRole(r)
		switch role {
		case RoleSpineClear:
			ps.ClearSpines++
		case RoleSpineMuddy:
			ps.MuddySpines++
		}
		tree := buildSpineTreeNode(r, 0, 3, map[*spineFuncNode]bool{})
		if tree.NameHint != "" && !seenVague[tree.Name] {
			seenVague[tree.Name] = true
			ps.VagueSpineNames++
		}
		for _, ch := range tree.Children {
			if ch.NameHint != "" && !seenVague[ch.Name] {
				seenVague[ch.Name] = true
				ps.VagueSpineNames++
			}
		}
		ps.Roots = append(ps.Roots, tree)
	}
	return ps
}

func classifySpineRole(n *spineFuncNode) SpineNodeRole {
	switch {
	case n.cogC > 30:
		return RoleSpineMuddy
	case n.cogC <= 20:
		return RoleSpineClear
	default:
		return RoleSpineOK
	}
}

func classifyBranchRole(n *spineFuncNode) SpineNodeRole {
	switch {
	case n.cogC > 80:
		return RoleBranchDarkCorner
	case n.inDeg == 1 && (n.params >= 6 || n.boolParams >= 2):
		return RoleBranchLeakyCut
	case n.cogC > 35 && n.params <= 5 && n.boolParams <= 1:
		return RoleBranchWorkaround
	case n.passThrough:
		return RoleBranchPassThrough
	case n.inDeg >= 3:
		return RoleBranchShared
	default:
		return RoleBranchClean
	}
}

func buildSpineTreeNode(n *spineFuncNode, depth, maxExpand int, path map[*spineFuncNode]bool) SpineTreeNode {
	role := classifyBranchRole(n)
	if depth == 0 {
		role = classifySpineRole(n)
	}
	nameHint := ""
	if depth <= 1 {
		nameHint = detectVagueSpineName(n.name, depth == 0)
	}
	out := SpineTreeNode{
		Name:            n.name,
		File:            n.file,
		Line:            n.line,
		LOC:             n.loc,
		Exported:        n.exported,
		Params:          n.params,
		BoolParams:      n.boolParams,
		CC:              n.cc,
		CogC:            n.cogC,
		InDeg:           n.inDeg,
		OutDeg:          len(n.callees),
		ExternalCallers: n.externalCallers,
		SubtreeNodes:    n.subtreeNodes,
		SubtreeCogC:     n.subtreeCogC,
		MaxDepth:        n.maxDepth,
		Role:            role,
		NameHint:        nameHint,
	}
	if len(n.callees) == 0 {
		return out
	}
	if depth >= maxExpand || path[n] {
		out.Truncated = true
		return out
	}
	path[n] = true
	for _, child := range n.callees {
		// Keep direct spine steps intact; at deeper levels omit tiny 0-complexity utility leaves.
		if depth >= 1 && len(child.callees) == 0 && child.cogC == 0 && child.loc <= 8 && child.params < 6 && child.boolParams < 2 {
			continue
		}
		out.Children = append(out.Children, buildSpineTreeNode(child, depth+1, maxExpand, path))
	}
	delete(path, n)
	return out
}

func printSpineReport(r *DepthReport, filter string, topRoots int) {
	if topRoots <= 0 {
		topRoots = 12
	}
	matched := 0
	for _, sp := range r.Spines {
		if filter != "" && filter != "*" && sp.Package != filter && !strings.Contains(sp.Package, filter) {
			continue
		}
		matched++
		fmt.Printf("\n=== NARRATIVE SPINE: %s ===\n", sp.Package)
		fmt.Printf("  funcs=%d (trivial_omitted=%d) | spines=%d (clear=%d muddy=%d vague_names=%d) | branches: workarounds=%d leaky_cuts=%d dark_corners=%d\n",
			sp.TotalFuncs, sp.TrivialOmitted, sp.SpineRoots, sp.ClearSpines, sp.MuddySpines, sp.VagueSpineNames,
			sp.ContainedWorkaround, sp.LeakyCuts, sp.DarkCorners)
		if len(sp.Roots) == 0 {
			fmt.Printf("  (no non-trivial spine entrypoints)\n")
			continue
		}
		limit := min(len(sp.Roots), topRoots)
		for _, root := range sp.Roots[:limit] {
			printSpineTreeNode(root, "", true, true)
		}
		if len(sp.Roots) > limit {
			fmt.Printf("  ... +%d more spine entrypoints (pass --top to expand)\n", len(sp.Roots)-limit)
		}
	}
	if matched == 0 {
		fmt.Printf("ward depth --spine: no packages matched %q\n", filter)
	}
}

func printSpineTreeNode(node SpineTreeNode, prefix string, isLast, isRoot bool) {
	branch := ""
	if !isRoot {
		if isLast {
			branch = "└─ "
		} else {
			branch = "├─ "
		}
	}
	meta := fmt.Sprintf("CogC=%d params=%d", node.CogC, node.Params)
	if node.BoolParams > 0 {
		meta += fmt.Sprintf(" bools=%d", node.BoolParams)
	}
	if isRoot {
		meta += fmt.Sprintf(" ext=%d tree=%dfns/%dcog depth=%d", node.ExternalCallers, node.SubtreeNodes, node.SubtreeCogC, node.MaxDepth)
	} else {
		meta += fmt.Sprintf(" in=%d", node.InDeg)
	}
	suffix := ""
	if node.NameHint != "" {
		suffix += " !name:" + node.NameHint
	}
	if node.Truncated {
		suffix += " ..."
	}
	fmt.Printf("  %s%s[%-18s] %s (%s:%d) [%s]%s\n",
		prefix, branch, node.Role, node.Name, node.File, node.Line, meta, suffix)

	childPrefix := prefix
	if !isRoot {
		if isLast {
			childPrefix += "   "
		} else {
			childPrefix += "│  "
		}
	}
	for i, ch := range node.Children {
		printSpineTreeNode(ch, childPrefix, i == len(node.Children)-1, false)
	}
}

// detectVagueSpineName flags low-signal, mechanical, or implementation-leaking names
// on main spine entrypoints and their direct first-level narrative steps.
func detectVagueSpineName(displayName string, isRoot bool) string {
	base := displayName
	if idx := strings.LastIndex(base, "."); idx >= 0 {
		base = base[idx+1:]
	}
	if base == "" {
		return ""
	}
	words := splitCamelWords(base)
	if len(words) == 0 {
		return ""
	}
	joined := strings.ToLower(base)

	// 1. Junk-drawer / filler tokens that obscure domain intent on a spine.
	for _, w := range words {
		switch w {
		case "helper", "helpers", "misc", "stuff", "extra", "extras", "util", "utils", "dummy", "tmp", "temp", "legacy":
			return "junk-token(" + w + ")"
		}
	}

	// 2. Mechanical split suffixes (Step1, Part2, Helper2, Body2, V2) excluding domain standards.
	if len(words) >= 2 {
		last := words[len(words)-1]
		prev := words[len(words)-2]
		if isDigitsOnly(last) && isMechanicalSplitPrefix(prev) {
			return "mechanical-split(" + prev + last + ")"
		}
	}

	// 3. Implementation-detail suffix leaked onto a public spine root.
	if isRoot && len(words) >= 2 {
		last := words[len(words)-1]
		switch last {
		case "impl", "internal":
			return "impl-leak(" + last + ")"
		}
		if len(words) >= 3 && words[len(words)-2] == "shared" && last == "owned" {
			return "impl-leak(SharedOwned)"
		}
	}

	// 4. Generic verb+placeholder pairs without a real domain object.
	switch joined {
	case "process", "processdata", "handledata", "dowork", "doit", "runhelper", "handleitem", "getinfo", "getdata", "setdata", "bump":
		return "vague-verb(" + base + ")"
	}
	return ""
}

func splitCamelWords(s string) []string {
	var words []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			words = append(words, strings.ToLower(cur.String()))
			cur.Reset()
		}
	}
	runes := []rune(s)
	for i, r := range runes {
		if r == '_' {
			flush()
			continue
		}
		isUpper := r >= 'A' && r <= 'Z'
		isDigit := r >= '0' && r <= '9'
		if i > 0 {
			prev := runes[i-1]
			prevUpper := prev >= 'A' && prev <= 'Z'
			prevDigit := prev >= '0' && prev <= '9'
			nextLower := i+1 < len(runes) && runes[i+1] >= 'a' && runes[i+1] <= 'z'
			switch {
			case isDigit != prevDigit:
				flush()
			case isUpper && !prevUpper:
				flush()
			case isUpper && prevUpper && nextLower:
				flush()
			}
		}
		cur.WriteRune(r)
	}
	flush()
	return words
}

func isDigitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func isMechanicalSplitPrefix(word string) bool {
	switch word {
	case "step", "part", "phase", "pass", "chunk", "stage", "helper", "body", "sub", "v", "fn", "func", "do":
		return true
	}
	return false
}
