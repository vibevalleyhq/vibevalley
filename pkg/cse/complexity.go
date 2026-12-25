package cse

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"slices"
	"strings"
)

// FuncMetric records cyclomatic complexity, max control-flow nesting depth,
// and line span for one Go function or method.
type FuncMetric struct {
	Key        string `json:"key"`
	Package    string `json:"package"`
	File       string `json:"file"`
	Line       int    `json:"line"`
	Name       string `json:"name"`
	Lines      int    `json:"lines"`
	Cyclomatic int    `json:"cyclomatic"`
	MaxNesting int    `json:"maxNesting"`
}

// PkgSizeMetric summarizes total non-test lines and file count for a Go package directory.
type PkgSizeMetric struct {
	Package string `json:"package"`
	Files   int    `json:"files"`
	Lines   int    `json:"lines"`
}

// ReceiverScatterMetric records how many files in one package define methods on a single struct receiver.
type ReceiverScatterMetric struct {
	Key      string `json:"key"`
	Package  string `json:"package"`
	Receiver string `json:"receiver"`
	Files    int    `json:"files"`
	Methods  int    `json:"methods"`
}

// ComplexitySummary aggregates file, package, receiver-scatter, global-state, and function complexity metrics.
type ComplexitySummary struct {
	TotalFiles         int                     `json:"totalFiles"`
	TotalLines         int                     `json:"totalLines"`
	UIRawFontCalls     int                     `json:"uiRawFontCalls,omitempty"`
	OversizedFiles     []FileMetric            `json:"oversizedFiles,omitempty"`
	OversizedPkgs      []PkgSizeMetric         `json:"oversizedPackages,omitempty"`
	OversizedPkgFiles  []PkgSizeMetric         `json:"oversizedPackageFiles,omitempty"`
	ScatteredReceivers []ReceiverScatterMetric `json:"scatteredReceivers,omitempty"`
	MutableGlobals     map[string]int          `json:"mutableGlobals,omitempty"`
	ComplexFuncs       []FuncMetric            `json:"complexFuncs,omitempty"`
	DeepFuncs          []FuncMetric            `json:"deepFuncs,omitempty"`
	AllPkgSizes        []PkgSizeMetric         `json:"-"`
	AllFuncs           []FuncMetric            `json:"-"`
}

// RegisterComplexityRules registers complexity, sprawl, receiver-scatter, and global-state rules into reg.
func RegisterComplexityRules(reg *Registry) {
	reg.Register(
		RuleSpec{ID: "ratchet/file-lines", Dimension: DimComplexity, Scope: "cse doctor --strict", Description: "Enforces max_file_lines (1500) physical ceiling on Go files."},
		RuleSpec{ID: "ratchet/pkg-lines", Dimension: DimComplexity, Scope: "cse doctor --strict", Description: "Enforces max_pkg_lines on total non-test package lines."},
		RuleSpec{ID: "ratchet/pkg-files", Dimension: DimComplexity, Scope: "cse doctor --strict", Description: "Enforces max_pkg_files on non-test Go file counts per package to stop flat 50-file package drawers."},
		RuleSpec{ID: "ratchet/receiver-scatter", Dimension: DimComplexity, Scope: "cse doctor --strict", Description: "Enforces max_receiver_files on single-struct method scatter so God structs split into closed sub-types or child packages."},
		RuleSpec{ID: "ratchet/mutable-globals", Dimension: DimRuntime, Scope: "cse doctor --strict", AllowTag: "mutable-global", Description: "Ratchets package-level mutable state (sync.Mutex/Map, atomic.*, mutable map/chan globals) downward across all non-pkg/x packages."},
		RuleSpec{ID: "ratchet/func-cc", Dimension: DimComplexity, Scope: "cse doctor --strict", Description: "Enforces max_func_cc cyclomatic complexity on new functions and ratchets existing complex functions downward."},
		RuleSpec{ID: "ratchet/func-nesting", Dimension: DimComplexity, Scope: "cse doctor --strict", Description: "Enforces max_func_nesting control-flow nesting depth on new functions and ratchets deep functions downward."},
	)
}

// AnalyzeComplexity computes file, package, and function complexity metrics from snap.
func AnalyzeComplexity(snap *Snapshot, cfg Config) ComplexitySummary {
	var sum ComplexitySummary
	pkgLines := make(map[string]int)
	pkgFiles := make(map[string]int)

	for _, fm := range snap.FileMetrics {
		sum.TotalFiles++
		sum.TotalLines += fm.Lines
		sum.UIRawFontCalls += fm.RawFonts
		pkgLines[fm.PkgDir] += fm.Lines
		pkgFiles[fm.PkgDir]++
		if fm.Lines > cfg.Thresholds.MaxFileLines {
			sum.OversizedFiles = append(sum.OversizedFiles, fm)
		}
	}

	for pkg, lines := range pkgLines {
		pm := PkgSizeMetric{Package: pkg, Files: pkgFiles[pkg], Lines: lines}
		sum.AllPkgSizes = append(sum.AllPkgSizes, pm)
		if lines > cfg.Thresholds.MaxPkgLines {
			sum.OversizedPkgs = append(sum.OversizedPkgs, pm)
		}
		if pm.Files > cfg.Thresholds.MaxPkgFiles {
			sum.OversizedPkgFiles = append(sum.OversizedPkgFiles, pm)
		}
	}

	funcs, scatter, mutGlobals := collectAllFuncScatterAndGlobals(snap, cfg.Thresholds.MaxReceiverFiles)
	sum.AllFuncs = funcs
	sum.ScatteredReceivers = scatter
	sum.MutableGlobals = mutGlobals
	for _, fn := range sum.AllFuncs {
		if fn.Cyclomatic > cfg.Thresholds.MaxFuncCC {
			sum.ComplexFuncs = append(sum.ComplexFuncs, fn)
		}
		if fn.MaxNesting > cfg.Thresholds.MaxFuncNesting {
			sum.DeepFuncs = append(sum.DeepFuncs, fn)
		}
	}

	sortComplexitySummary(&sum)
	return sum
}

func sortComplexitySummary(sum *ComplexitySummary) {
	slices.SortFunc(sum.OversizedFiles, func(a, b FileMetric) int {
		if c := cmp.Compare(b.Lines, a.Lines); c != 0 {
			return c
		}
		return cmp.Compare(a.RelPath, b.RelPath)
	})
	sortPkgs := func(a, b PkgSizeMetric) int {
		if c := cmp.Compare(b.Lines, a.Lines); c != 0 {
			return c
		}
		return cmp.Compare(a.Package, b.Package)
	}
	slices.SortFunc(sum.OversizedPkgs, sortPkgs)
	slices.SortFunc(sum.AllPkgSizes, sortPkgs)
	slices.SortFunc(sum.OversizedPkgFiles, func(a, b PkgSizeMetric) int {
		if c := cmp.Compare(b.Files, a.Files); c != 0 {
			return c
		}
		return cmp.Compare(a.Package, b.Package)
	})
	slices.SortFunc(sum.ScatteredReceivers, func(a, b ReceiverScatterMetric) int {
		if c := cmp.Compare(b.Files, a.Files); c != 0 {
			return c
		}
		return cmp.Compare(a.Key, b.Key)
	})

	slices.SortFunc(sum.ComplexFuncs, func(a, b FuncMetric) int {
		if c := cmp.Compare(b.Cyclomatic, a.Cyclomatic); c != 0 {
			return c
		}
		return cmp.Compare(a.Key, b.Key)
	})
	slices.SortFunc(sum.DeepFuncs, func(a, b FuncMetric) int {
		if c := cmp.Compare(b.MaxNesting, a.MaxNesting); c != 0 {
			return c
		}
		return cmp.Compare(a.Key, b.Key)
	})
}

type recvTally struct {
	files   map[string]bool
	methods int
}

func collectAllFuncScatterAndGlobals(
	snap *Snapshot,
	maxRecvFiles int,
) ([]FuncMetric, []ReceiverScatterMetric, map[string]int) {
	var funcs []FuncMetric
	seenFiles := make(map[string]bool)
	recvs := make(map[string]*recvTally)
	mutGlobals := make(map[string]int)

	processFile := func(fset *token.FileSet, file *ast.File, pkgRel, rel string) {
		if pkgRel == "" || seenFiles[rel] || ast.IsGenerated(file) {
			return
		}
		seenFiles[rel] = true
		funcs = append(funcs, extractFileFuncMetricsAndRecvs(fset, file, pkgRel, rel, recvs)...)
		if n := countFileMutableGlobals(fset, file); n > 0 {
			mutGlobals[pkgRel] += n
		}
	}

	for _, pkg := range snap.Packages {
		rp := RelPkg(pkg.PkgPath, snap.ModulePrefix)
		if strings.HasSuffix(rp, ".test") {
			continue
		}
		for _, file := range pkg.Syntax {
			fp := pkg.Fset.Position(file.Package).Filename
			if !strings.HasSuffix(fp, "_test.go") {
				processFile(pkg.Fset, file, rp, RelPath(snap.AbsRoot, fp))
			}
		}
	}
	for _, uf := range snap.UnloadedGoFiles {
		processFile(uf.Fset, uf.File, uf.PkgDir, uf.RelPath)
	}

	var scattered []ReceiverScatterMetric
	for key, t := range recvs {
		if len(t.files) > maxRecvFiles {
			pkg, recv, _ := strings.Cut(key, ".")
			scattered = append(scattered, ReceiverScatterMetric{
				Key:      key,
				Package:  pkg,
				Receiver: recv,
				Files:    len(t.files),
				Methods:  t.methods,
			})
		}
	}
	return funcs, scattered, mutGlobals
}

func extractFileFuncMetricsAndRecvs(
	fset *token.FileSet,
	file *ast.File,
	pkgRel, relFile string,
	recvs map[string]*recvTally,
) []FuncMetric {
	var out []FuncMetric
	nameCounts := make(map[string]int)
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		if fn.Recv != nil && len(fn.Recv.List) > 0 {
			if recvName := recvBaseTypeName(fn.Recv.List[0].Type); recvName != "" {
				rkey := pkgRel + "." + recvName
				if recvs[rkey] == nil {
					recvs[rkey] = &recvTally{files: make(map[string]bool)}
				}
				recvs[rkey].files[relFile] = true
				recvs[rkey].methods++
			}
		}
		name := formatFuncDeclName(fn)
		nameCounts[name]++
		keyName := name
		if n := nameCounts[name]; n > 1 {
			keyName = fmt.Sprintf("%s#%d", name, n)
		}
		startLine := fset.Position(fn.Pos()).Line
		endLine := fset.Position(fn.End()).Line
		cc, maxNest := measureBlockComplexity(fn.Body)
		out = append(out, FuncMetric{
			Key:        relFile + ":" + keyName,
			Package:    pkgRel,
			File:       relFile,
			Line:       startLine,
			Name:       name,
			Lines:      max(1, endLine-startLine+1),
			Cyclomatic: cc,
			MaxNesting: maxNest,
		})
	}
	return out
}

func countFileMutableGlobals(fset *token.FileSet, file *ast.File) int {
	allows := ParseAllowComments(fset, file)
	count := 0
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
			line := fset.Position(vs.Pos()).Line
			if allows.Allows(line, "mutable-global") {
				continue
			}
			if isMutableGlobalValueSpec(vs) {
				count++
			}
		}
	}
	return count
}

func isMutableGlobalValueSpec(vs *ast.ValueSpec) bool {
	return isMutableStateTypeExpr(vs.Type) || slices.ContainsFunc(vs.Values, isMutableStateInitExpr)
}

func isMutableStateTypeExpr(expr ast.Expr) bool {
	for {
		star, ok := expr.(*ast.StarExpr)
		if !ok {
			break
		}
		expr = star.X
	}
	switch t := expr.(type) {
	case *ast.ChanType:
		return true
	case *ast.SelectorExpr:
		id, ok := t.X.(*ast.Ident)
		if !ok {
			return false
		}
		if id.Name == "sync" && (t.Sel.Name == "Mutex" || t.Sel.Name == "RWMutex" || t.Sel.Name == "Map") {
			return true
		}
		return id.Name == "atomic"
	default:
		return false
	}
}

func isMutableStateInitExpr(expr ast.Expr) bool {
	if u, ok := expr.(*ast.UnaryExpr); ok && u.Op == token.AND {
		expr = u.X
	}
	switch e := expr.(type) {
	case *ast.CompositeLit:
		return isMutableStateTypeExpr(e.Type)
	case *ast.CallExpr:
		if id, ok := e.Fun.(*ast.Ident); ok && id.Name == "make" && len(e.Args) > 0 {
			_, isMap := e.Args[0].(*ast.MapType)
			_, isChan := e.Args[0].(*ast.ChanType)
			return isMap || isChan
		}
	}
	return false
}

func formatFuncDeclName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	recv := recvBaseTypeName(fn.Recv.List[0].Type)
	if recv == "" {
		return fn.Name.Name
	}
	return recv + "." + fn.Name.Name
}

func recvBaseTypeName(expr ast.Expr) string {
	for {
		switch t := expr.(type) {
		case *ast.StarExpr:
			expr = t.X
		case *ast.IndexExpr:
			expr = t.X
		case *ast.IndexListExpr:
			expr = t.X
		case *ast.Ident:
			return t.Name
		default:
			return ""
		}
	}
}

// measureBlockComplexity computes McCabe cyclomatic complexity and max control-flow
// nesting depth (keeping `else if` chains flat at the parent `if` depth).
func measureBlockComplexity(body *ast.BlockStmt) (cc int, maxNest int) {
	cc = 1
	elseIfSet := make(map[*ast.IfStmt]bool)

	var walk func(n ast.Node, depth int)
	walk = func(n ast.Node, depth int) {
		if n == nil {
			return
		}
		maxNest = max(maxNest, depth)
		switch stmt := n.(type) {
		case *ast.IfStmt:
			cc++
			nextDepth := depth + 1
			if elseIfSet[stmt] {
				nextDepth = depth
			}
			if childIf, ok := stmt.Else.(*ast.IfStmt); ok {
				elseIfSet[childIf] = true
			}
			walkIfChildren(stmt, nextDepth, depth, walk)
		case *ast.ForStmt:
			cc++
			walkChildren(stmt, depth+1, walk)
		case *ast.RangeStmt:
			cc++
			walkChildren(stmt, depth+1, walk)
		case *ast.SwitchStmt:
			walkChildren(stmt, depth+1, walk)
		case *ast.TypeSwitchStmt:
			walkChildren(stmt, depth+1, walk)
		case *ast.SelectStmt:
			walkChildren(stmt, depth+1, walk)
		case *ast.CaseClause:
			if stmt.List != nil {
				cc++
			}
			walkChildren(stmt, depth, walk)
		case *ast.CommClause:
			if stmt.Comm != nil {
				cc++
			}
			walkChildren(stmt, depth, walk)
		case *ast.BinaryExpr:
			if stmt.Op == token.LAND || stmt.Op == token.LOR {
				cc++
			}
			walkChildren(stmt, depth, walk)
		default:
			walkChildren(n, depth, walk)
		}
	}

	walk(body, 0)
	return cc, maxNest
}

func walkIfChildren(stmt *ast.IfStmt, bodyDepth, elseIfDepth int, walk func(ast.Node, int)) {
	if stmt.Init != nil {
		walk(stmt.Init, bodyDepth)
	}
	walk(stmt.Cond, bodyDepth)
	walk(stmt.Body, bodyDepth)
	if stmt.Else != nil {
		if _, isElseIf := stmt.Else.(*ast.IfStmt); isElseIf {
			walk(stmt.Else, elseIfDepth)
		} else {
			walk(stmt.Else, bodyDepth)
		}
	}
}

func walkChildren(parent ast.Node, depth int, walk func(ast.Node, int)) {
	ast.Inspect(parent, func(child ast.Node) bool {
		if child == nil || child == parent {
			return child == parent
		}
		walk(child, depth)
		return false
	})
}
