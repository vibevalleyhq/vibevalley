package cse

import (
	"cmp"
	"go/ast"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// RegisterSeamRules registers fan-out, blast-radius, and fake-interface rules into reg.
func registerSeamRulesCore(reg *Registry) {
	reg.Register(
		RuleSpec{ID: "ratchet/pkg-fanout", Dimension: DimSeams, Scope: "cse doctor --strict (non-composition-roots)", Description: "Enforces max_pkg_fanout local package dependencies on non-composition-root packages and ratchets legacy hubs downward."},
		RuleSpec{ID: "ratchet/high-blast-exports", Dimension: DimSeams, Scope: "cse doctor --strict (blast_ratio >= high_blast_ratio)", Description: "Ratchets exported declaration counts on high-blast-radius core packages so shared foundations stay narrow."},
		RuleSpec{ID: "ratchet/single-impl-interfaces", Dimension: DimSeams, Scope: "cse doctor --strict (internal packages)", Description: "Ratchets internal interfaces with <=1 concrete implementation (C1/C2 fake seams) so new pass-through interfaces cannot accumulate."},
	)
}

// AnalyzeSeams computes package fan-in/out, blast radius, module depth, and 1-impl fake interfaces.
func analyzeSeamsCore(snap *Snapshot, graph DepGraph, comp ComplexitySummary, cfg Config) SeamSummary {
	pkgLines := make(map[string]int, len(comp.AllPkgSizes))
	for _, ps := range comp.AllPkgSizes {
		pkgLines[ps.Package] = ps.Lines
	}
	exportsByPkg := countExportedDeclsByPkg(snap)
	couplingOut := make(map[string]int, len(graph.Nodes))
	for _, e := range graph.Edges {
		if !matchesAnyPrefix(e.To, cfg.Topology.GlobalUtilityPrefixes) {
			couplingOut[e.From]++
		}
	}

	var out SeamSummary
	for _, node := range graph.Nodes {
		gm := graph.NodeMetrics[node]
		lines := pkgLines[node]
		exports := exportsByPkg[node]
		isComp := matchesAnyPrefix(node, cfg.Topology.CompositionRoots)
		fanOut := couplingOut[node]
		instab := 0.0
		if gm.FanIn+fanOut > 0 {
			instab = float64(fanOut) / float64(gm.FanIn+fanOut)
		}
		depth := float64(lines) / float64(max(1, exports))
		pm := PackageSeamMetric{
			Package:       node,
			Subsystem:     gm.Subsystem,
			Lines:         lines,
			ExportedDecls: exports,
			DepthRatio:    depth,
			FanIn:         gm.FanIn,
			FanOut:        fanOut,
			Instability:   instab,
			BlastCount:    gm.BlastCount,
			BlastRatio:    gm.BlastRatio,
			IsCompRoot:    isComp,
		}
		out.Packages = append(out.Packages, pm)
		if !isComp && pm.FanOut > cfg.Thresholds.MaxPkgFanOut {
			out.HighFanOut = append(out.HighFanOut, pm)
		}
		isGlobalUtil := matchesAnyPrefix(node, cfg.Topology.GlobalUtilityPrefixes)
		isContractVocab := matchesAnyPrefix(node, cfg.Topology.ContractVocabPrefixes)
		if (isGlobalUtil || isContractVocab) && pm.FanIn > 0 {
			out.AdvocatedHighFanIn = append(out.AdvocatedHighFanIn, pm)
		}
		if !isGlobalUtil && pm.BlastRatio >= cfg.Thresholds.HighBlastRatio && pm.ExportedDecls > 0 {
			out.HighBlast = append(out.HighBlast, pm)
		}
	}

	out.SingleImplIfaces = detectSingleImplInterfaces(snap, cfg)
	sortSeamSummary(&out)
	return out
}

func sortSeamSummary(out *SeamSummary) {
	slices.SortFunc(out.Packages, func(a, b PackageSeamMetric) int {
		return cmp.Compare(a.Package, b.Package)
	})
	slices.SortFunc(out.AdvocatedHighFanIn, func(a, b PackageSeamMetric) int {
		if c := cmp.Compare(b.FanIn, a.FanIn); c != 0 {
			return c
		}
		return cmp.Compare(a.Package, b.Package)
	})
	slices.SortFunc(out.HighFanOut, func(a, b PackageSeamMetric) int {
		if c := cmp.Compare(b.FanOut, a.FanOut); c != 0 {
			return c
		}
		return cmp.Compare(a.Package, b.Package)
	})
	slices.SortFunc(out.HighBlast, func(a, b PackageSeamMetric) int {
		if c := cmp.Compare(b.BlastCount, a.BlastCount); c != 0 {
			return c
		}
		return cmp.Compare(a.Package, b.Package)
	})
	slices.SortFunc(out.SingleImplIfaces, func(a, b FakeInterfaceMetric) int {
		return cmp.Compare(a.Key, b.Key)
	})
}

func countExportedDeclsByPkg(snap *Snapshot) map[string]int {
	counts := make(map[string]int, len(snap.Packages))
	seenPkg := make(map[string]bool, len(snap.Packages))
	for _, pkg := range snap.Packages {
		rp := RelPkg(pkg.PkgPath, snap.ModulePrefix)
		if rp == "" || seenPkg[rp] || strings.HasSuffix(rp, ".test") {
			continue
		}
		seenPkg[rp] = true
		counts[rp] = countPackageExports(pkg)
	}
	return counts
}

func countPackageExports(pkg *packages.Package) int {
	total := 0
	for _, file := range pkg.Syntax {
		filePath := pkg.Fset.Position(file.Package).Filename
		if strings.HasSuffix(filePath, "_test.go") || ast.IsGenerated(file) {
			continue
		}
		for _, decl := range file.Decls {
			total += countExportedInDecl(decl)
		}
	}
	return total
}

func countExportedInDecl(decl ast.Decl) int {
	switch d := decl.(type) {
	case *ast.FuncDecl:
		if d.Name.IsExported() {
			return 1
		}
	case *ast.GenDecl:
		n := 0
		for _, spec := range d.Specs {
			switch s := spec.(type) {
			case *ast.TypeSpec:
				if s.Name.IsExported() {
					n++
				}
			case *ast.ValueSpec:
				for _, id := range s.Names {
					if id.IsExported() {
						n++
					}
				}
			}
		}
		return n
	}
	return 0
}

type declaredIface struct {
	pkgRel string
	file   string
	line   int
	name   string
	iface  *types.Interface
}

type concreteNamedType struct {
	label string
	typ   types.Type
	ptr   types.Type
}

func detectSingleImplInterfaces(snap *Snapshot, cfg Config) []FakeInterfaceMetric {
	ifaces, concretes := collectWorkspaceTypes(snap, cfg.Topology.AllowedSeamPrefixes, cfg.Topology.AdvocatedC4SeamPrefixes)
	if len(ifaces) == 0 {
		return nil
	}
	var out []FakeInterfaceMetric
	for _, candidate := range ifaces {
		implCount := 0
		singleLabel := ""
		for _, ct := range concretes {
			if types.Implements(ct.typ, candidate.iface) || types.Implements(ct.ptr, candidate.iface) {
				implCount++
				singleLabel = ct.label
				if implCount > 1 {
					break
				}
			}
		}
		if implCount <= 1 {
			out = append(out, FakeInterfaceMetric{
				Key:        candidate.pkgRel + "." + candidate.name,
				Package:    candidate.pkgRel,
				File:       candidate.file,
				Line:       candidate.line,
				Name:       candidate.name,
				Methods:    candidate.iface.NumMethods(),
				ImplCount:  implCount,
				SingleImpl: singleLabel,
			})
		}
	}
	return out
}

func collectWorkspaceTypes(snap *Snapshot, allowedSeams, advocatedC4 []string) ([]declaredIface, []concreteNamedType) {
	var ifaces []declaredIface
	var concretes []concreteNamedType
	seenPkg := make(map[string]bool, len(snap.Packages))

	for _, pkg := range snap.Packages {
		if pkg.Types == nil || pkg.Types.Scope() == nil {
			continue
		}
		rp := RelPkg(pkg.PkgPath, snap.ModulePrefix)
		if rp == "" || seenPkg[rp] || strings.HasSuffix(rp, ".test") {
			continue
		}
		seenPkg[rp] = true
		exemptSeam := matchesAnyPrefix(rp, allowedSeams)
		isAdvocatedC4 := matchesAnyPrefix(rp, advocatedC4)
		scope := pkg.Types.Scope()
		for _, name := range scope.Names() {
			tn, ok := scope.Lookup(name).(*types.TypeName)
			if !ok || tn.IsAlias() {
				continue
			}
			pos := pkg.Fset.Position(tn.Pos())
			if strings.HasSuffix(pos.Filename, "_test.go") || isGeneratedFileInPkg(pkg, pos.Filename) {
				continue
			}
			named, ok := tn.Type().(*types.Named)
			if !ok || named.TypeParams() != nil {
				continue
			}
			if iface, isIface := named.Underlying().(*types.Interface); isIface {
				narrowC4 := isAdvocatedC4 && iface.NumMethods() <= 4
				if !exemptSeam && !narrowC4 && iface.NumMethods() > 0 && iface.IsMethodSet() {
					ifaces = append(ifaces, declaredIface{
						pkgRel: rp,
						file:   RelPath(snap.AbsRoot, pos.Filename),
						line:   pos.Line,
						name:   name,
						iface:  iface,
					})
				}
				continue
			}
			concretes = append(concretes, concreteNamedType{
				label: rp + "." + name,
				typ:   named,
				ptr:   types.NewPointer(named),
			})
		}
	}
	return ifaces, concretes
}

func isGeneratedFileInPkg(pkg *packages.Package, filename string) bool {
	for _, f := range pkg.Syntax {
		if pkg.Fset.Position(f.Package).Filename == filename {
			return ast.IsGenerated(f)
		}
	}
	return false
}
