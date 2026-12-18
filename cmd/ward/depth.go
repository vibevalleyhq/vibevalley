package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"math"
	"os"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// DepthPolarity indicates which side of the healthy Goldilocks band an anomaly violates.
type DepthPolarity string

const (
	PolarityShallow       DepthPolarity = "too_shallow"
	PolarityOverConverged DepthPolarity = "over_converged"
)

// DepthThresholds defines the two-sided Goldilocks bands [min, max] for deep-module health.
// Values below min indicate over-fragmentation / shallow pass-throughs; values above max
// indicate over-convergence / God-modules / coupling hubs.
type DepthThresholds struct {
	MinDepthRatio       float64 `json:"minDepthRatio"`
	MaxDepthRatio       float64 `json:"maxDepthRatio"`
	MinDepthCheckLOC    int     `json:"minDepthCheckLoc"`
	MaxOpaqueCheckLOC   int     `json:"maxOpaqueCheckLoc"`
	MaxEfferentCoupling int     `json:"maxEfferentCoupling"`
	MaxPassThroughRatio float64 `json:"maxPassThroughRatio"`
	MinPassThroughCount int     `json:"minPassThroughCount"`
	MaxLCOM4Components  int     `json:"maxLcom4Components"`
	MaxStructMethods    int     `json:"maxStructMethods"`
	MaxStructFields     int     `json:"maxStructFields"`
	MaxInterfaceMethods int     `json:"maxInterfaceMethods"`
	MaxFuncCC           int     `json:"maxFuncCc"`
	MaxFuncCogC         int     `json:"maxFuncCogC"`
	MaxMainSeqDistance  float64 `json:"maxMainSeqDistance"`
	MinAvgFileLOC       int     `json:"minAvgFileLoc"`
	MaxAvgFileLOC       int     `json:"maxAvgFileLoc"`
}

// DefaultDepthThresholds returns balanced Go deep-module thresholds calibrated for VibeValley.
func DefaultDepthThresholds() DepthThresholds {
	return DepthThresholds{
		MinDepthRatio:       10.0,
		MaxDepthRatio:       220.0,
		MinDepthCheckLOC:    250,
		MaxOpaqueCheckLOC:   2500,
		MaxEfferentCoupling: 18,
		MaxPassThroughRatio: 0.12,
		MinPassThroughCount: 6,
		MaxLCOM4Components:  2,
		MaxStructMethods:    80,
		MaxStructFields:     60,
		MaxInterfaceMethods: 15,
		MaxFuncCC:           35,
		MaxFuncCogC:         40,
		MaxMainSeqDistance:  0.65,
		MinAvgFileLOC:       150,
		MaxAvgFileLOC:       1300,
	}
}

// DepthFinding records a single quantified anomaly outside the healthy [min, max] band.
type DepthFinding struct {
	Code     string        `json:"code"`
	Polarity DepthPolarity `json:"polarity"`
	Package  string        `json:"package"`
	Symbol   string        `json:"symbol,omitempty"`
	File     string        `json:"file,omitempty"`
	Line     int           `json:"line,omitempty"`
	Value    float64       `json:"value"`
	Band     string        `json:"band"`
	Message  string        `json:"message"`
}

// PackageDepthMetrics holds semantic, call-graph, and coupling metrics for one Go package.
type PackageDepthMetrics struct {
	Package          string  `json:"package"`
	Layer            string  `json:"layer"`
	Role             string  `json:"role"` // "impl", "contract", "main"
	Files            int     `json:"files"`
	ImplLOC          int     `json:"implLoc"`
	AvgFileLOC       int     `json:"avgFileLoc"`
	MaxFileLOC       int     `json:"maxFileLoc"`
	ExportedAPI      int     `json:"exportedApi"`
	ExportedTypes    int     `json:"exportedTypes"`
	ExportedIfaces   int     `json:"exportedIfaces"`
	TotalFuncs       int     `json:"totalFuncs"`
	PassThroughFuncs int     `json:"passThroughFuncs"`
	PassThroughRatio float64 `json:"passThroughRatio"`
	DepthRatio       float64 `json:"depthRatio"`
	Ca               int     `json:"ca"`
	Ce               int     `json:"ce"`
	HubScore         int     `json:"hubScore"`
	Instability      float64 `json:"instability"`
	Abstractness     float64 `json:"abstractness"`
	Distance         float64 `json:"distance"` // Uncle Bob D = |A + I - 1|
	Zone             string  `json:"zone"`     // "main_sequence", "zone_of_pain", "zone_of_uselessness", "foundation", "contract"
	MaxFuncCC        int     `json:"maxFuncCc"`
	MaxFuncCogC      int     `json:"maxFuncCogC"`
	MaxFuncName      string  `json:"maxFuncName,omitempty"`
	MaxStructLCOM4   int     `json:"maxStructLcom4"`
	MaxStructMethods int     `json:"maxStructMethods"`
	Healthy          bool    `json:"healthy"`
}

// StructCohesionMetric captures LCOM4 graph cohesion for a struct with >= 8 methods.
type StructCohesionMetric struct {
	Package              string `json:"package"`
	Struct               string `json:"struct"`
	File                 string `json:"file"`
	Line                 int    `json:"line"`
	Fields               int    `json:"fields"`
	Methods              int    `json:"methods"`
	LCOM4                int    `json:"lcom4"`
	NontrivialComponents int    `json:"nontrivialComponents"`
}

// InterfaceSeamMetric captures whole-program implementation density for an interface.
type InterfaceSeamMetric struct {
	Package      string   `json:"package"`
	Layer        string   `json:"layer"`
	Name         string   `json:"name"`
	File         string   `json:"file"`
	Line         int      `json:"line"`
	Methods      int      `json:"methods"`
	ProdImpls    int      `json:"prodImpls"`
	ImplTypes    []string `json:"implTypes,omitempty"`
	CrossesLayer bool     `json:"crossesLayer"`
}

// FuncComplexityMetric captures McCabe CC, SonarSource Cognitive Complexity, and LOC for a function/method.
type FuncComplexityMetric struct {
	Package string `json:"package"`
	Name    string `json:"name"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	CC      int    `json:"cc"`
	CogC    int    `json:"cogC"`
	LOC     int    `json:"loc"`
}

// DepthHistograms captures bucketed distributions across packages and functions.
type DepthHistograms struct {
	// DepthRatio (impl pkgs >= MinDepthCheckLOC): <10, 10-40, 40-120, 120-220, >220
	DepthShallow   int `json:"depthLt10"`
	DepthSweetLow  int `json:"depth10To40"`
	DepthSweetMid  int `json:"depth40To120"`
	DepthSweetHigh int `json:"depth120To220"`
	DepthOpaque    int `json:"depthGt220"`

	// Uncle Bob Main Sequence Distance D (impl pkgs): <=0.30, 0.30-0.65, >0.65
	DistIdeal int `json:"distIdeal"`
	DistMid   int `json:"distMid"`
	DistFar   int `json:"distFar"`

	// Function Cognitive Complexity: <=15, 16-40, 41-80, >80
	CogClean    int `json:"cogLe15"`
	CogModerate int `json:"cog16To40"`
	CogHigh     int `json:"cog41To80"`
	CogExtreme  int `json:"cogGt80"`
}

// DepthSummary aggregates global health balance across the whole codebase.
type DepthSummary struct {
	HealthScore         float64         `json:"healthScore"` // 0..100 composite architectural balance score
	PackagesAnalyzed    int             `json:"packagesAnalyzed"`
	HealthyPackages     int             `json:"healthyPackages"`
	HealthyPercent      float64         `json:"healthyPercent"`
	TotalFiles          int             `json:"totalFiles"`
	TotalImplLOC        int             `json:"totalImplLoc"`
	TotalFuncs          int             `json:"totalFuncs"`
	MedianDepthRatio    float64         `json:"medianDepthRatio"`
	MeanDistanceD       float64         `json:"meanDistanceD"`
	ZoneOfPainPkgs      int             `json:"zoneOfPainPkgs"`
	ZoneOfUselessPkgs   int             `json:"zoneOfUselessPkgs"`
	TotalPassThroughs   int             `json:"totalPassThroughs"`
	ShallowFindings     int             `json:"shallowFindings"`
	OverConvergedCount  int             `json:"overConvergedFindings"`
	C1FakeSeams         int             `json:"c1FakeSeams"`
	UnusedInterfaces    int             `json:"unusedInterfaces"`
	FatInterfaces       int             `json:"fatInterfaces"`
	GodStructs          int             `json:"godStructs"`
	SplitCohesionTypes  int             `json:"splitCohesionTypes"`
	HighComplexityFuncs int             `json:"highComplexityFuncs"`
	HighCognitiveFuncs  int             `json:"highCognitiveFuncs"`
	Spine               SpineSummary    `json:"spine"`
	Histograms          DepthHistograms `json:"histograms"`
}

// DepthReport is the full semantic + graph-theory module-depth report.
type DepthReport struct {
	Thresholds      DepthThresholds        `json:"thresholds"`
	Summary         DepthSummary           `json:"summary"`
	Findings        []DepthFinding         `json:"findings"`
	Packages        []PackageDepthMetrics  `json:"packages"`
	Spines          []PackageSpine         `json:"spines,omitempty"`
	InterfaceSeams  []InterfaceSeamMetric  `json:"interfaceSeams,omitempty"`
	StructCohesions []StructCohesionMetric `json:"structCohesions,omitempty"`
	TopComplexFuncs []FuncComplexityMetric `json:"topComplexFuncs,omitempty"`
}

// RunDepth loads Go packages with full type info and computes deep-module semantic + graph metrics.
func RunDepth(root string, patterns []string, cfg GuardConfig, th DepthThresholds) (*DepthReport, error) {
	absRoot, _, pkgs, err := LoadWardPackages(root, patterns)
	if err != nil {
		return nil, err
	}
	return AnalyzeDepthWithPackages(absRoot, pkgs, cfg, th), nil
}

// AnalyzeDepthWithPackages computes the full DepthReport from pre-loaded go/packages data.
func AnalyzeDepthWithPackages(absRoot string, pkgs []*packages.Package, cfg GuardConfig, th DepthThresholds) *DepthReport {
	modPrefix := cfg.ModulePrefix
	if modPrefix == "" {
		modPrefix = DefaultGuardConfig().ModulePrefix
	}

	// Filter to unique non-test, non-generated local packages.
	seenPkg := make(map[string]bool)
	localPkgs := make([]*packages.Package, 0, len(pkgs))
	for _, pkg := range pkgs {
		if pkg == nil || pkg.PkgPath == "" || seenPkg[pkg.PkgPath] {
			continue
		}
		if strings.HasSuffix(pkg.PkgPath, ".test") || strings.Contains(pkg.PkgPath, "/generated") {
			continue
		}
		if !strings.HasPrefix(pkg.PkgPath, modPrefix) {
			continue
		}
		seenPkg[pkg.PkgPath] = true
		localPkgs = append(localPkgs, pkg)
	}

	// 1. Build local import DAG (Ca / Ce).
	caCount := make(map[string]int, len(localPkgs))
	ceCount := make(map[string]int, len(localPkgs))
	for _, pkg := range localPkgs {
		fromRel := relPkg(pkg.PkgPath, modPrefix)
		seenImp := make(map[string]bool)
		for impPath := range pkg.Imports {
			if !strings.HasPrefix(impPath, modPrefix) || impPath == pkg.PkgPath || seenImp[impPath] {
				continue
			}
			seenImp[impPath] = true
			toRel := relPkg(impPath, modPrefix)
			ceCount[fromRel]++
			caCount[toRel]++
		}
	}

	// 2. Collect all concrete named types across the entire module for types.Implements seam audit.
	type concreteCandidate struct {
		pkgRel string
		layer  string
		name   string
		typ    types.Type
		ptrTyp types.Type
	}
	var concretes []concreteCandidate
	type ifaceCandidate struct {
		pkgRel  string
		layer   string
		name    string
		file    string
		line    int
		iface   *types.Interface
		methods int
	}
	var ifaces []ifaceCandidate

	for _, pkg := range localPkgs {
		if pkg.Types == nil {
			continue
		}
		rp := relPkg(pkg.PkgPath, modPrefix)
		layer := resolveLayer(rp, cfg.Layers)
		scope := pkg.Types.Scope()
		for _, name := range scope.Names() {
			obj := scope.Lookup(name)
			tn, ok := obj.(*types.TypeName)
			if !ok || tn.IsAlias() {
				continue
			}
			named, ok := tn.Type().(*types.Named)
			if !ok {
				continue
			}
			// Skip generated files.
			pos := pkg.Fset.Position(tn.Pos())
			if pos.Filename != "" && isGeneratedGoFile(pos.Filename) {
				continue
			}
			if it, isIface := named.Underlying().(*types.Interface); isIface {
				if it.NumMethods() >= 2 {
					ifaces = append(ifaces, ifaceCandidate{
						pkgRel:  rp,
						layer:   layer,
						name:    name,
						file:    relPath(absRoot, pos.Filename),
						line:    pos.Line,
						iface:   it,
						methods: it.NumMethods(),
					})
				}
				continue
			}
			concretes = append(concretes, concreteCandidate{
				pkgRel: rp,
				layer:  layer,
				name:   rp + "." + name,
				typ:    named,
				ptrTyp: types.NewPointer(named),
			})
		}
	}

	// 3. Whole-program interface implementation density (types.Implements).
	report := &DepthReport{Thresholds: th}
	for _, ic := range ifaces {
		var impls []string
		crosses := false
		for _, cc := range concretes {
			if types.Implements(cc.typ, ic.iface) || types.Implements(cc.ptrTyp, ic.iface) {
				impls = append(impls, cc.name)
				if cc.layer != ic.layer {
					crosses = true
				}
			}
		}
		slices.Sort(impls)
		seam := InterfaceSeamMetric{
			Package:      ic.pkgRel,
			Layer:        ic.layer,
			Name:         ic.name,
			File:         ic.file,
			Line:         ic.line,
			Methods:      ic.methods,
			ProdImpls:    len(impls),
			ImplTypes:    impls,
			CrossesLayer: crosses,
		}
		report.InterfaceSeams = append(report.InterfaceSeams, seam)

		switch {
		case len(impls) == 0:
			report.Findings = append(report.Findings, DepthFinding{
				Code:     "UNUSED_INTERFACE",
				Polarity: PolarityShallow,
				Package:  ic.pkgRel,
				Symbol:   ic.name,
				File:     ic.file,
				Line:     ic.line,
				Value:    0,
				Band:     ">= 1 prod impl",
				Message:  fmt.Sprintf("interface %s (%d methods) has 0 production implementations", ic.name, ic.methods),
			})
			report.Summary.UnusedInterfaces++
		case len(impls) == 1 && !crosses && ic.methods >= 3:
			report.Findings = append(report.Findings, DepthFinding{
				Code:     "C1_FAKE_SEAM",
				Polarity: PolarityShallow,
				Package:  ic.pkgRel,
				Symbol:   ic.name,
				File:     ic.file,
				Line:     ic.line,
				Value:    1,
				Band:     ">= 2 impls or cross-layer",
				Message:  fmt.Sprintf("same-layer interface %s (%d methods) has only 1 prod impl (%s)", ic.name, ic.methods, impls[0]),
			})
			report.Summary.C1FakeSeams++
		}
		if ic.methods > th.MaxInterfaceMethods {
			report.Findings = append(report.Findings, DepthFinding{
				Code:     "FAT_INTERFACE",
				Polarity: PolarityOverConverged,
				Package:  ic.pkgRel,
				Symbol:   ic.name,
				File:     ic.file,
				Line:     ic.line,
				Value:    float64(ic.methods),
				Band:     fmt.Sprintf("<= %d methods", th.MaxInterfaceMethods),
				Message:  fmt.Sprintf("fat interface %s declares %d methods (consider narrower seams)", ic.name, ic.methods),
			})
			report.Summary.FatInterfaces++
		}
	}

	// 4. Per-package AST + TypesInfo + LCOM4 + Cyclomatic/Cognitive Complexity + Uncle Bob D + Narrative Spine.
	extCallers := buildExternalCallerCounts(localPkgs)
	var depthRatios []float64
	var implDistances []float64
	var allComplex []FuncComplexityMetric

	for _, pkg := range localPkgs {
		rp := relPkg(pkg.PkgPath, modPrefix)
		layer := resolveLayer(rp, cfg.Layers)

		pm := PackageDepthMetrics{
			Package:  rp,
			Layer:    layer,
			Ca:       caCount[rp],
			Ce:       ceCount[rp],
			HubScore: caCount[rp] * ceCount[rp],
		}
		if pm.Ca+pm.Ce > 0 {
			pm.Instability = round2(float64(pm.Ce) / float64(pm.Ca+pm.Ce))
		}

		// Collect non-generated AST files.
		var files []*ast.File
		for _, f := range pkg.Syntax {
			if f == nil {
				continue
			}
			fname := pkg.Fset.File(f.Pos()).Name()
			if strings.HasSuffix(fname, "_test.go") || isGeneratedGoFile(fname) {
				continue
			}
			files = append(files, f)
			loc := countFileCodeLOC(fname)
			pm.Files++
			pm.ImplLOC += loc
			if loc > pm.MaxFileLOC {
				pm.MaxFileLOC = loc
			}
		}
		if pm.Files == 0 {
			continue
		}
		pm.AvgFileLOC = pm.ImplLOC / pm.Files

		// Exported API surface + role classification.
		expFuncs, expMethods := 0, 0
		if pkg.Types != nil {
			scope := pkg.Types.Scope()
			for _, name := range scope.Names() {
				if !ast.IsExported(name) {
					continue
				}
				obj := scope.Lookup(name)
				switch o := obj.(type) {
				case *types.Func:
					expFuncs++
				case *types.TypeName:
					pm.ExportedTypes++
					if !o.IsAlias() {
						if named, ok := o.Type().(*types.Named); ok {
							if _, isIf := named.Underlying().(*types.Interface); isIf {
								pm.ExportedIfaces++
							} else {
								for m := range named.Methods() {
									if m.Exported() {
										expMethods++
									}
								}
							}
						}
					}
				}
			}
		}
		pm.ExportedAPI = pm.ExportedTypes + expFuncs + expMethods
		if pm.ExportedTypes > 0 {
			pm.Abstractness = round2(float64(pm.ExportedIfaces) / float64(pm.ExportedTypes))
		}
		switch {
		case pkg.Name == "main":
			pm.Role = "main"
		case rp == "internal/protocol" || strings.HasPrefix(rp, "internal/protocol/"):
			pm.Role = "contract"
		case pm.ExportedTypes >= 8 && (expFuncs+expMethods)*2 <= pm.ExportedTypes:
			pm.Role = "contract"
		default:
			pm.Role = "impl"
		}
		if pm.Role == "impl" && pm.ExportedAPI > 0 {
			pm.DepthRatio = round2(float64(pm.ImplLOC) / float64(pm.ExportedAPI))
			if pm.ImplLOC >= th.MinDepthCheckLOC {
				depthRatios = append(depthRatios, pm.DepthRatio)
				recordDepthRatioBucket(&report.Summary.Histograms, pm.DepthRatio, th)
			}
		}
		pm.Distance = round2(math.Abs(pm.Abstractness + pm.Instability - 1.0))
		pm.Zone = classifyMainSequenceZone(pm, th)
		if pm.Role == "impl" && pm.Zone != "foundation" && pm.Ca+pm.Ce > 0 {
			implDistances = append(implDistances, pm.Distance)
			recordDistanceBucket(&report.Summary.Histograms, pm.Distance, th)
		}

		// Inspect functions: pass-through detection, McCabe CC, Cognitive Complexity, and struct cohesion.
		structMethods := make(map[string][]*ast.FuncDecl)
		for _, f := range files {
			fname := relPath(absRoot, pkg.Fset.File(f.Pos()).Name())
			for _, decl := range f.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				pm.TotalFuncs++
				report.Summary.TotalFuncs++
				fullName := funcDisplayName(fn)
				if fn.Recv != nil {
					if recvName := receiverTypeName(fn.Recv); recvName != "" {
						structMethods[recvName] = append(structMethods[recvName], fn)
					}
				}
				if isPassThroughFunc(fn, pkg.TypesInfo, modPrefix) {
					pm.PassThroughFuncs++
				}
				cc := computeCyclomaticComplexity(fn.Body)
				cogC := computeCognitiveComplexity(fn.Body)
				recordCognitiveBucket(&report.Summary.Histograms, cogC)
				startLine := pkg.Fset.Position(fn.Pos()).Line
				endLine := pkg.Fset.Position(fn.End()).Line
				loc := max(1, endLine-startLine+1)
				if cc > pm.MaxFuncCC {
					pm.MaxFuncCC = cc
					pm.MaxFuncName = fullName
				}
				if cogC > pm.MaxFuncCogC {
					pm.MaxFuncCogC = cogC
				}
				if cc >= th.MaxFuncCC || cogC > th.MaxFuncCogC {
					allComplex = append(allComplex, FuncComplexityMetric{
						Package: rp,
						Name:    fullName,
						File:    fname,
						Line:    startLine,
						CC:      cc,
						CogC:    cogC,
						LOC:     loc,
					})
				}
				if cc >= th.MaxFuncCC {
					report.Findings = append(report.Findings, DepthFinding{
						Code:     "HIGH_COMPLEXITY_FN",
						Polarity: PolarityOverConverged,
						Package:  rp,
						Symbol:   fullName,
						File:     fname,
						Line:     startLine,
						Value:    float64(cc),
						Band:     fmt.Sprintf("CC <= %d", th.MaxFuncCC),
						Message:  fmt.Sprintf("function %s has cyclomatic complexity %d (CogC=%d, %d LOC)", fullName, cc, cogC, loc),
					})
					report.Summary.HighComplexityFuncs++
				}
				if cogC > th.MaxFuncCogC {
					report.Findings = append(report.Findings, DepthFinding{
						Code:     "HIGH_COGNITIVE_FN",
						Polarity: PolarityOverConverged,
						Package:  rp,
						Symbol:   fullName,
						File:     fname,
						Line:     startLine,
						Value:    float64(cogC),
						Band:     fmt.Sprintf("CogC <= %d", th.MaxFuncCogC),
						Message:  fmt.Sprintf("function %s has cognitive complexity %d (CC=%d, %d LOC)", fullName, cogC, cc, loc),
					})
					report.Summary.HighCognitiveFuncs++
				}
			}
		}
		if pm.TotalFuncs > 0 {
			pm.PassThroughRatio = round2(float64(pm.PassThroughFuncs) / float64(pm.TotalFuncs))
		}
		report.Summary.TotalPassThroughs += pm.PassThroughFuncs

		// LCOM4 cohesion graph per struct with >= 8 methods.
		for stName, methods := range structMethods {
			if len(methods) < 8 {
				continue
			}
			stMetric, ok := computeStructCohesion(absRoot, rp, stName, methods, pkg)
			if !ok {
				continue
			}
			report.StructCohesions = append(report.StructCohesions, stMetric)
			if stMetric.NontrivialComponents > pm.MaxStructLCOM4 {
				pm.MaxStructLCOM4 = stMetric.NontrivialComponents
			}
			if stMetric.Methods > pm.MaxStructMethods {
				pm.MaxStructMethods = stMetric.Methods
			}
			if stMetric.NontrivialComponents > th.MaxLCOM4Components {
				report.Findings = append(report.Findings, DepthFinding{
					Code:     "SPLIT_COHESION",
					Polarity: PolarityOverConverged,
					Package:  rp,
					Symbol:   stName,
					File:     stMetric.File,
					Line:     stMetric.Line,
					Value:    float64(stMetric.NontrivialComponents),
					Band:     fmt.Sprintf("<= %d components", th.MaxLCOM4Components),
					Message:  fmt.Sprintf("struct %s has %d disconnected method clusters (LCOM4=%d across %d methods)", stName, stMetric.NontrivialComponents, stMetric.LCOM4, stMetric.Methods),
				})
				report.Summary.SplitCohesionTypes++
			}
			if stMetric.Methods >= th.MaxStructMethods || stMetric.Fields >= th.MaxStructFields {
				report.Findings = append(report.Findings, DepthFinding{
					Code:     "GOD_STRUCT",
					Polarity: PolarityOverConverged,
					Package:  rp,
					Symbol:   stName,
					File:     stMetric.File,
					Line:     stMetric.Line,
					Value:    float64(max(stMetric.Methods, stMetric.Fields)),
					Band:     fmt.Sprintf("methods < %d, fields < %d", th.MaxStructMethods, th.MaxStructFields),
					Message:  fmt.Sprintf("struct %s carries %d fields and %d methods (over-converged God-struct)", stName, stMetric.Fields, stMetric.Methods),
				})
				report.Summary.GodStructs++
			}
		}

		// Evaluate two-sided package-level Goldilocks bands.
		pkgHealthy := true
		if pm.Role == "impl" && pm.ImplLOC >= th.MinDepthCheckLOC && pm.ExportedAPI > 0 {
			if pm.DepthRatio < th.MinDepthRatio {
				pkgHealthy = false
				report.Findings = append(report.Findings, DepthFinding{
					Code:     "SHALLOW_API",
					Polarity: PolarityShallow,
					Package:  rp,
					Value:    pm.DepthRatio,
					Band:     fmt.Sprintf("[%.0f, %.0f] LOC/API", th.MinDepthRatio, th.MaxDepthRatio),
					Message:  fmt.Sprintf("shallow module: depth=%.1f LOC/API (%d LOC / %d exported symbols)", pm.DepthRatio, pm.ImplLOC, pm.ExportedAPI),
				})
			} else if pm.DepthRatio > th.MaxDepthRatio && pm.ImplLOC >= th.MaxOpaqueCheckLOC {
				pkgHealthy = false
				report.Findings = append(report.Findings, DepthFinding{
					Code:     "OPAQUE_BLOB",
					Polarity: PolarityOverConverged,
					Package:  rp,
					Value:    pm.DepthRatio,
					Band:     fmt.Sprintf("[%.0f, %.0f] LOC/API", th.MinDepthRatio, th.MaxDepthRatio),
					Message:  fmt.Sprintf("opaque mega-module: depth=%.1f LOC/API (%d LOC behind only %d exported symbols)", pm.DepthRatio, pm.ImplLOC, pm.ExportedAPI),
				})
			}
		}
		if pm.Ce > th.MaxEfferentCoupling {
			pkgHealthy = false
			report.Findings = append(report.Findings, DepthFinding{
				Code:     "COUPLING_HUB",
				Polarity: PolarityOverConverged,
				Package:  rp,
				Value:    float64(pm.Ce),
				Band:     fmt.Sprintf("Ce <= %d local imports", th.MaxEfferentCoupling),
				Message:  fmt.Sprintf("coupling hub: imports %d local packages (Ca=%d, I=%.2f)", pm.Ce, pm.Ca, pm.Instability),
			})
		}
		if pm.Role == "impl" && pm.PassThroughFuncs >= th.MinPassThroughCount && pm.PassThroughRatio > th.MaxPassThroughRatio {
			pkgHealthy = false
			report.Findings = append(report.Findings, DepthFinding{
				Code:     "PASSTHROUGH_TAX",
				Polarity: PolarityShallow,
				Package:  rp,
				Value:    pm.PassThroughRatio * 100,
				Band:     fmt.Sprintf("<= %.0f%% pass-through funcs", th.MaxPassThroughRatio*100),
				Message:  fmt.Sprintf("pass-through tax: %d/%d funcs (%.1f%%) are trivial 1-stmt forwarders", pm.PassThroughFuncs, pm.TotalFuncs, pm.PassThroughRatio*100),
			})
		}
		if pm.Files >= 5 && pm.AvgFileLOC < th.MinAvgFileLOC {
			pkgHealthy = false
			report.Findings = append(report.Findings, DepthFinding{
				Code:     "OVER_FRAGMENTED_PKG",
				Polarity: PolarityShallow,
				Package:  rp,
				Value:    float64(pm.AvgFileLOC),
				Band:     fmt.Sprintf("[%d, %d] avg LOC/file", th.MinAvgFileLOC, th.MaxAvgFileLOC),
				Message:  fmt.Sprintf("fragmented package: %d files averaging only %d code LOC/file", pm.Files, pm.AvgFileLOC),
			})
		} else if pm.AvgFileLOC > th.MaxAvgFileLOC {
			pkgHealthy = false
			report.Findings = append(report.Findings, DepthFinding{
				Code:     "OVER_CONVERGED_PKG",
				Polarity: PolarityOverConverged,
				Package:  rp,
				Value:    float64(pm.AvgFileLOC),
				Band:     fmt.Sprintf("[%d, %d] avg LOC/file", th.MinAvgFileLOC, th.MaxAvgFileLOC),
				Message:  fmt.Sprintf("dense package: %d files averaging %d code LOC/file", pm.Files, pm.AvgFileLOC),
			})
		}

		switch pm.Zone {
		case "zone_of_pain":
			pkgHealthy = false
			report.Summary.ZoneOfPainPkgs++
			report.Findings = append(report.Findings, DepthFinding{
				Code:     "ZONE_OF_PAIN",
				Polarity: PolarityOverConverged,
				Package:  rp,
				Value:    pm.Distance,
				Band:     fmt.Sprintf("D <= %.2f (main sequence)", th.MaxMainSeqDistance),
				Message:  fmt.Sprintf("Uncle Bob Zone of Pain: D=%.2f (A=%.2f, I=%.2f, Ca=%d, Ce=%d, hub=%d) — rigid concrete hub", pm.Distance, pm.Abstractness, pm.Instability, pm.Ca, pm.Ce, pm.HubScore),
			})
		case "zone_of_uselessness":
			pkgHealthy = false
			report.Summary.ZoneOfUselessPkgs++
			report.Findings = append(report.Findings, DepthFinding{
				Code:     "ZONE_OF_USELESSNESS",
				Polarity: PolarityShallow,
				Package:  rp,
				Value:    pm.Distance,
				Band:     fmt.Sprintf("D <= %.2f (main sequence)", th.MaxMainSeqDistance),
				Message:  fmt.Sprintf("Uncle Bob Zone of Uselessness: D=%.2f (A=%.2f, I=%.2f, Ca=%d, Ce=%d) — abstract with few dependents", pm.Distance, pm.Abstractness, pm.Instability, pm.Ca, pm.Ce),
			})
		}

		pm.Healthy = pkgHealthy
		report.Packages = append(report.Packages, pm)
		sp := analyzePackageSpine(absRoot, modPrefix, rp, pkg, files, extCallers)
		report.Spines = append(report.Spines, sp)
		report.Summary.Spine.TotalRoots += sp.SpineRoots
		report.Summary.Spine.ClearSpines += sp.ClearSpines
		report.Summary.Spine.MuddySpines += sp.MuddySpines
		report.Summary.Spine.VagueSpineNames += sp.VagueSpineNames
		report.Summary.Spine.ContainedWorkaround += sp.ContainedWorkaround
		report.Summary.Spine.LeakyCuts += sp.LeakyCuts
		report.Summary.Spine.DarkCorners += sp.DarkCorners
		report.Summary.PackagesAnalyzed++
		report.Summary.TotalFiles += pm.Files
		report.Summary.TotalImplLOC += pm.ImplLOC
		if pkgHealthy {
			report.Summary.HealthyPackages++
		}
	}

	// Sort and finalize summaries.
	for _, f := range report.Findings {
		if f.Polarity == PolarityShallow {
			report.Summary.ShallowFindings++
		} else {
			report.Summary.OverConvergedCount++
		}
	}
	if report.Summary.PackagesAnalyzed > 0 {
		report.Summary.HealthyPercent = round2(100.0 * float64(report.Summary.HealthyPackages) / float64(report.Summary.PackagesAnalyzed))
	}
	if len(depthRatios) > 0 {
		slices.Sort(depthRatios)
		report.Summary.MedianDepthRatio = depthRatios[len(depthRatios)/2]
	}
	if len(implDistances) > 0 {
		sumD := 0.0
		for _, d := range implDistances {
			sumD += d
		}
		report.Summary.MeanDistanceD = round2(sumD / float64(len(implDistances)))
	}
	report.Summary.HealthScore = computeHealthScore(report)
	slices.SortFunc(report.Packages, func(a, b PackageDepthMetrics) int {
		return strings.Compare(a.Package, b.Package)
	})
	slices.SortFunc(report.Spines, func(a, b PackageSpine) int {
		return strings.Compare(a.Package, b.Package)
	})
	slices.SortFunc(allComplex, func(a, b FuncComplexityMetric) int {
		if a.CogC != b.CogC {
			return b.CogC - a.CogC
		}
		if a.CC != b.CC {
			return b.CC - a.CC
		}
		return b.LOC - a.LOC
	})
	if len(allComplex) > 25 {
		allComplex = allComplex[:25]
	}
	report.TopComplexFuncs = allComplex
	slices.SortFunc(report.StructCohesions, func(a, b StructCohesionMetric) int {
		if a.NontrivialComponents != b.NontrivialComponents {
			return b.NontrivialComponents - a.NontrivialComponents
		}
		return b.Methods - a.Methods
	})
	slices.SortFunc(report.Findings, func(a, b DepthFinding) int {
		if a.Polarity != b.Polarity {
			return strings.Compare(string(a.Polarity), string(b.Polarity))
		}
		if a.Code != b.Code {
			return strings.Compare(a.Code, b.Code)
		}
		if a.Value != b.Value {
			if a.Value > b.Value {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Package+"/"+a.Symbol, b.Package+"/"+b.Symbol)
	})
	return report
}

func resolveLayer(relPkgPath string, layers LayerConfig) string {
	matchAny := func(prefixes []string) bool {
		for _, p := range prefixes {
			clean := strings.TrimSuffix(p, "/")
			if relPkgPath == clean || strings.HasPrefix(relPkgPath, clean+"/") {
				return true
			}
		}
		return false
	}
	switch {
	case matchAny(layers.Ring0Kit):
		return "ring0_kit"
	case matchAny(layers.L0Pure):
		return "l0_pure"
	case matchAny(layers.L1Domains):
		return "l1_domains"
	case matchAny(layers.L1Support):
		return "l1_support"
	case matchAny(layers.L2Storage):
		return "l2_storage"
	case matchAny(layers.L3Server):
		return "l3_server"
	case matchAny(layers.L3Clients):
		return "l3_clients"
	default:
		return "other"
	}
}

func countFileCodeLOC(path string) int {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	loc := 0
	inBlockComment := false
	for line := range strings.SplitSeq(string(raw), "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if inBlockComment {
			if strings.Contains(t, "*/") {
				inBlockComment = false
			}
			continue
		}
		if strings.HasPrefix(t, "//") {
			continue
		}
		if strings.HasPrefix(t, "/*") {
			if !strings.Contains(t, "*/") {
				inBlockComment = true
			}
			continue
		}
		loc++
	}
	return loc
}

func funcDisplayName(fn *ast.FuncDecl) string {
	if fn.Recv == nil {
		return fn.Name.Name
	}
	if r := receiverTypeName(fn.Recv); r != "" {
		return r + "." + fn.Name.Name
	}
	return fn.Name.Name
}

func receiverTypeName(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return ""
	}
	expr := recv.List[0].Type
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	if idx, ok := expr.(*ast.IndexExpr); ok {
		expr = idx.X
	}
	if idxs, ok := expr.(*ast.IndexListExpr); ok {
		expr = idxs.X
	}
	if id, ok := expr.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// isPassThroughFunc detects trivial 1-statement forwarding wrappers whose body delegates
// directly to another function/method in the same module without logic or state mutation.
func isPassThroughFunc(fn *ast.FuncDecl, info *types.Info, modPrefix string) bool {
	if fn == nil || fn.Body == nil || len(fn.Body.List) != 1 {
		return false
	}
	// Skip standard interface / lifecycle hooks & exported methods (which may satisfy external interfaces).
	name := fn.Name.Name
	switch name {
	case "init", "String", "Error", "Close", "Unwrap", "MarshalJSON", "UnmarshalJSON", "ServeHTTP":
		return false
	}
	if fn.Recv != nil && ast.IsExported(name) {
		return false
	}
	var call *ast.CallExpr
	switch st := fn.Body.List[0].(type) {
	case *ast.ReturnStmt:
		if len(st.Results) != 1 {
			return false
		}
		c, ok := st.Results[0].(*ast.CallExpr)
		if !ok {
			return false
		}
		call = c
	case *ast.ExprStmt:
		c, ok := st.X.(*ast.CallExpr)
		if !ok {
			return false
		}
		call = c
	default:
		return false
	}
	// Exclude wrappers that construct composite literals or function literals (real adaptation).
	for _, arg := range call.Args {
		hasComplex := false
		ast.Inspect(arg, func(n ast.Node) bool {
			switch n.(type) {
			case *ast.FuncLit, *ast.CompositeLit:
				hasComplex = true
				return false
			}
			return true
		})
		if hasComplex {
			return false
		}
	}
	// Verify via go/types that the target is a local-module function or method (not stdlib/type conversion).
	if info == nil {
		return false
	}
	var obj types.Object
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		obj = info.Uses[fun]
	case *ast.SelectorExpr:
		obj = info.Uses[fun.Sel]
	}
	callee, ok := obj.(*types.Func)
	if !ok || callee.Pkg() == nil {
		return false
	}
	return strings.HasPrefix(callee.Pkg().Path(), modPrefix)
}

func computeCyclomaticComplexity(body *ast.BlockStmt) int {
	cc := 1
	ast.Inspect(body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
			cc++
		case *ast.CaseClause:
			if len(node.List) > 0 {
				cc++
			}
		case *ast.CommClause:
			if node.Comm != nil {
				cc++
			}
		case *ast.BinaryExpr:
			if node.Op == token.LAND || node.Op == token.LOR {
				cc++
			}
		}
		return true
	})
	return cc
}

// computeCognitiveComplexity implements SonarSource's nesting-weighted Cognitive Complexity
// metric on Go ASTs: flat switches cost +1 once, else-if chains do not stack nesting,
// nested control flow and closures accumulate nesting depth, and boolean sequences count
// only per operator transition (&& <-> ||).
func computeCognitiveComplexity(body *ast.BlockStmt) int {
	if body == nil {
		return 0
	}
	w := &cognitiveWalker{}
	w.walkBlock(body, 0)
	return w.score
}

type cognitiveWalker struct {
	score int
}

func (w *cognitiveWalker) walkBlock(b *ast.BlockStmt, nesting int) {
	if b == nil {
		return
	}
	for _, st := range b.List {
		w.walkStmt(st, nesting)
	}
}

func (w *cognitiveWalker) walkIf(s *ast.IfStmt, nesting int, isElseIf bool) {
	if isElseIf {
		w.score++
	} else {
		w.score += 1 + nesting
	}
	w.walkStmt(s.Init, nesting)
	w.walkExpr(s.Cond, nesting)
	w.walkBlock(s.Body, nesting+1)
	if s.Else != nil {
		if nextIf, ok := s.Else.(*ast.IfStmt); ok {
			w.walkIf(nextIf, nesting, true)
		} else {
			w.score++
			w.walkStmt(s.Else, nesting+1)
		}
	}
}

func (w *cognitiveWalker) walkStmt(stmt ast.Stmt, nesting int) {
	if stmt == nil {
		return
	}
	switch s := stmt.(type) {
	case *ast.BlockStmt:
		w.walkBlock(s, nesting)
	case *ast.IfStmt:
		w.walkIf(s, nesting, false)
	case *ast.ForStmt:
		w.score += 1 + nesting
		w.walkStmt(s.Init, nesting)
		w.walkExpr(s.Cond, nesting)
		w.walkStmt(s.Post, nesting)
		w.walkBlock(s.Body, nesting+1)
	case *ast.RangeStmt:
		w.score += 1 + nesting
		w.walkExpr(s.Key, nesting)
		w.walkExpr(s.Value, nesting)
		w.walkExpr(s.X, nesting)
		w.walkBlock(s.Body, nesting+1)
	case *ast.SwitchStmt:
		w.score += 1 + nesting
		w.walkStmt(s.Init, nesting)
		w.walkExpr(s.Tag, nesting)
		w.walkSwitchCases(s.Body, nesting+1)
	case *ast.TypeSwitchStmt:
		w.score += 1 + nesting
		w.walkStmt(s.Init, nesting)
		w.walkStmt(s.Assign, nesting)
		w.walkSwitchCases(s.Body, nesting+1)
	case *ast.SelectStmt:
		w.score += 1 + nesting
		if s.Body != nil {
			for _, st := range s.Body.List {
				if cc, ok := st.(*ast.CommClause); ok {
					w.walkStmt(cc.Comm, nesting)
					for _, bs := range cc.Body {
						w.walkStmt(bs, nesting+1)
					}
				}
			}
		}
	case *ast.BranchStmt:
		if s.Label != nil {
			w.score++
		}
	case *ast.LabeledStmt:
		w.walkStmt(s.Stmt, nesting)
	case *ast.ReturnStmt:
		w.walkExprs(s.Results, nesting)
	case *ast.AssignStmt:
		w.walkExprs(s.Lhs, nesting)
		w.walkExprs(s.Rhs, nesting)
	case *ast.ExprStmt:
		w.walkExpr(s.X, nesting)
	case *ast.DeferStmt:
		w.walkExpr(s.Call, nesting)
	case *ast.GoStmt:
		w.walkExpr(s.Call, nesting)
	case *ast.SendStmt:
		w.walkExpr(s.Chan, nesting)
		w.walkExpr(s.Value, nesting)
	case *ast.DeclStmt:
		if gd, ok := s.Decl.(*ast.GenDecl); ok {
			for _, sp := range gd.Specs {
				if vs, ok := sp.(*ast.ValueSpec); ok {
					w.walkExprs(vs.Values, nesting)
				}
			}
		}
	}
}

func (w *cognitiveWalker) walkSwitchCases(body *ast.BlockStmt, bodyNesting int) {
	if body == nil {
		return
	}
	for _, st := range body.List {
		cc, ok := st.(*ast.CaseClause)
		if !ok {
			continue
		}
		w.walkExprs(cc.List, bodyNesting-1)
		for _, bs := range cc.Body {
			w.walkStmt(bs, bodyNesting)
		}
	}
}

func (w *cognitiveWalker) walkExprs(exprs []ast.Expr, nesting int) {
	for _, e := range exprs {
		w.walkExpr(e, nesting)
	}
}

func (w *cognitiveWalker) walkExpr(expr ast.Expr, nesting int) {
	if expr == nil {
		return
	}
	switch e := expr.(type) {
	case *ast.BinaryExpr:
		if e.Op == token.LAND || e.Op == token.LOR {
			var ops []token.Token
			var leaves []ast.Expr
			collectBoolSequence(e, &ops, &leaves)
			var prev token.Token
			for _, op := range ops {
				if op != prev {
					w.score++
					prev = op
				}
			}
			w.walkExprs(leaves, nesting)
			return
		}
		w.walkExpr(e.X, nesting)
		w.walkExpr(e.Y, nesting)
	case *ast.FuncLit:
		w.walkBlock(e.Body, nesting+1)
	case *ast.CallExpr:
		w.walkExpr(e.Fun, nesting)
		w.walkExprs(e.Args, nesting)
	case *ast.CompositeLit:
		w.walkExprs(e.Elts, nesting)
	case *ast.KeyValueExpr:
		w.walkExpr(e.Key, nesting)
		w.walkExpr(e.Value, nesting)
	case *ast.ParenExpr:
		w.walkExpr(e.X, nesting)
	case *ast.UnaryExpr:
		w.walkExpr(e.X, nesting)
	case *ast.StarExpr:
		w.walkExpr(e.X, nesting)
	case *ast.SelectorExpr:
		w.walkExpr(e.X, nesting)
	case *ast.IndexExpr:
		w.walkExpr(e.X, nesting)
		w.walkExpr(e.Index, nesting)
	case *ast.IndexListExpr:
		w.walkExpr(e.X, nesting)
		w.walkExprs(e.Indices, nesting)
	case *ast.SliceExpr:
		w.walkExpr(e.X, nesting)
		w.walkExpr(e.Low, nesting)
		w.walkExpr(e.High, nesting)
		w.walkExpr(e.Max, nesting)
	case *ast.TypeAssertExpr:
		w.walkExpr(e.X, nesting)
	}
}

func collectBoolSequence(expr ast.Expr, ops *[]token.Token, leaves *[]ast.Expr) {
	for {
		p, ok := expr.(*ast.ParenExpr)
		if !ok {
			break
		}
		expr = p.X
	}
	if bin, ok := expr.(*ast.BinaryExpr); ok && (bin.Op == token.LAND || bin.Op == token.LOR) {
		collectBoolSequence(bin.X, ops, leaves)
		*ops = append(*ops, bin.Op)
		collectBoolSequence(bin.Y, ops, leaves)
		return
	}
	*leaves = append(*leaves, expr)
}

func classifyMainSequenceZone(pm PackageDepthMetrics, th DepthThresholds) string {
	switch pm.Role {
	case "main":
		return "main"
	case "contract":
		return "contract"
	}
	if pm.Layer == "ring0_kit" || pm.Ce < 3 {
		return "foundation"
	}
	if pm.Distance > th.MaxMainSeqDistance {
		if pm.Instability < 0.35 && pm.Abstractness < 0.35 && pm.Ca >= 6 {
			return "zone_of_pain"
		}
		if pm.Instability > 0.65 && pm.Abstractness > 0.65 {
			return "zone_of_uselessness"
		}
	}
	return "main_sequence"
}

func recordDepthRatioBucket(h *DepthHistograms, ratio float64, th DepthThresholds) {
	switch {
	case ratio < th.MinDepthRatio:
		h.DepthShallow++
	case ratio < 40:
		h.DepthSweetLow++
	case ratio < 120:
		h.DepthSweetMid++
	case ratio <= th.MaxDepthRatio:
		h.DepthSweetHigh++
	default:
		h.DepthOpaque++
	}
}

func recordDistanceBucket(h *DepthHistograms, dist float64, th DepthThresholds) {
	switch {
	case dist <= 0.30:
		h.DistIdeal++
	case dist <= th.MaxMainSeqDistance:
		h.DistMid++
	default:
		h.DistFar++
	}
}

func recordCognitiveBucket(h *DepthHistograms, cogC int) {
	switch {
	case cogC <= 15:
		h.CogClean++
	case cogC <= 40:
		h.CogModerate++
	case cogC <= 80:
		h.CogHigh++
	default:
		h.CogExtreme++
	}
}

// computeHealthScore synthesizes a 0..100 architectural balance score across 5 dimensions:
// Package Goldilocks Band (30) + Main Sequence Balance (20) + Seam Hygiene (15) +
// Struct Cohesion (15) + Cognitive Readability (20).
func computeHealthScore(r *DepthReport) float64 {
	s := r.Summary
	pkgScore := 30.0
	if s.PackagesAnalyzed > 0 {
		pkgScore = 30.0 * float64(s.HealthyPackages) / float64(s.PackagesAnalyzed)
	}

	mainSeqScore := 20.0 * max(0.0, 1.0-s.MeanDistanceD)
	mainSeqScore = max(0.0, mainSeqScore-float64(s.ZoneOfPainPkgs+s.ZoneOfUselessPkgs)*2.0)

	seamDenom := max(15.0, float64(len(r.InterfaceSeams)))
	seamBad := float64(s.C1FakeSeams + s.UnusedInterfaces + s.FatInterfaces)
	seamScore := 15.0 * max(0.0, 1.0-seamBad/seamDenom)

	cohesionDenom := max(15.0, float64(len(r.StructCohesions)))
	cohesionBad := float64(s.GodStructs*2 + s.SplitCohesionTypes)
	cohesionScore := 15.0 * max(0.0, 1.0-cohesionBad/cohesionDenom)

	cogScore := 20.0
	if s.TotalFuncs > 0 {
		h := s.Histograms
		weighted := float64(h.CogClean) + 0.85*float64(h.CogModerate) + 0.25*float64(h.CogHigh)
		base := 20.0 * weighted / float64(s.TotalFuncs)
		tailPenalty := min(8.0, float64(h.CogExtreme)*0.25+float64(h.CogHigh)*0.04)
		cogScore = max(0.0, base-tailPenalty)
	}

	return round2(min(100.0, max(0.0, pkgScore+mainSeqScore+seamScore+cohesionScore+cogScore)))
}

// computeStructCohesion builds the undirected method graph for struct stName where an edge
// connects two methods if they share a receiver struct field or one directly calls the other,
// then computes connected components (LCOM4) via BFS.
func computeStructCohesion(absRoot, pkgRel, stName string, methods []*ast.FuncDecl, pkg *packages.Package) (StructCohesionMetric, bool) {
	if pkg.Types == nil || pkg.TypesInfo == nil {
		return StructCohesionMetric{}, false
	}
	obj := pkg.Types.Scope().Lookup(stName)
	tn, ok := obj.(*types.TypeName)
	if !ok {
		return StructCohesionMetric{}, false
	}
	named, ok := tn.Type().(*types.Named)
	if !ok {
		return StructCohesionMetric{}, false
	}
	st, ok := named.Underlying().(*types.Struct)
	if !ok {
		return StructCohesionMetric{}, false
	}

	pos := pkg.Fset.Position(tn.Pos())
	n := len(methods)
	idxByName := make(map[string]int, n)
	for i, m := range methods {
		idxByName[m.Name.Name] = i
	}

	fieldUsers := make(map[string][]int)
	adj := make([][]int, n)
	addEdge := func(u, v int) {
		if u == v {
			return
		}
		adj[u] = append(adj[u], v)
		adj[v] = append(adj[v], u)
	}

	for i, m := range methods {
		seenField := make(map[string]bool)
		ast.Inspect(m.Body, func(node ast.Node) bool {
			selExpr, ok := node.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			sel, ok := pkg.TypesInfo.Selections[selExpr]
			if !ok {
				return true
			}
			recv := sel.Recv()
			if ptr, ok := recv.(*types.Pointer); ok {
				recv = ptr.Elem()
			}
			if !types.Identical(recv, named) {
				return true
			}
			switch sel.Kind() {
			case types.FieldVal:
				fname := sel.Obj().Name()
				if !seenField[fname] {
					seenField[fname] = true
					fieldUsers[fname] = append(fieldUsers[fname], i)
				}
			case types.MethodVal:
				if targetIdx, exists := idxByName[sel.Obj().Name()]; exists {
					addEdge(i, targetIdx)
				}
			}
			return true
		})
	}
	for _, users := range fieldUsers {
		for k := 1; k < len(users); k++ {
			addEdge(users[0], users[k])
		}
	}

	visited := make([]bool, n)
	components := 0
	nontrivial := 0
	queue := make([]int, 0, n)
	for i := range n {
		if visited[i] {
			continue
		}
		components++
		visited[i] = true
		queue = append(queue[:0], i)
		size := 0
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			size++
			for _, nb := range adj[cur] {
				if !visited[nb] {
					visited[nb] = true
					queue = append(queue, nb)
				}
			}
		}
		if size >= 3 {
			nontrivial++
		}
	}

	return StructCohesionMetric{
		Package:              pkgRel,
		Struct:               stName,
		File:                 relPath(absRoot, pos.Filename),
		Line:                 pos.Line,
		Fields:               st.NumFields(),
		Methods:              n,
		LCOM4:                components,
		NontrivialComponents: nontrivial,
	}, true
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func printDepthReport(r *DepthReport, topN int) {
	if topN <= 0 {
		topN = 15
	}
	s := r.Summary
	h := s.Histograms
	fmt.Printf("ward depth: Health Score %.1f/100 | %d packages (%d/%d = %.1f%% in Goldilocks band), %d files, %d code LOC, %d funcs\n",
		s.HealthScore, s.PackagesAnalyzed, s.HealthyPackages, s.PackagesAnalyzed, s.HealthyPercent, s.TotalFiles, s.TotalImplLOC, s.TotalFuncs)
	fmt.Printf("  Ousterhout depth: median=%.1f LOC/API | pass-through wrappers=%d | shallow=%d | over-converged=%d\n",
		s.MedianDepthRatio, s.TotalPassThroughs, s.ShallowFindings, s.OverConvergedCount)
	fmt.Printf("  Uncle Bob Main Seq: mean D=%.2f (non-foundation impl) | ZoneOfPain=%d | ZoneOfUselessness=%d\n",
		s.MeanDistanceD, s.ZoneOfPainPkgs, s.ZoneOfUselessPkgs)
	fmt.Printf("  Seams & Cohesion: c1_fake=%d unused_iface=%d fat_iface=%d | god_struct=%d split_lcom4=%d | high_cc=%d high_cog=%d\n",
		s.C1FakeSeams, s.UnusedInterfaces, s.FatInterfaces, s.GodStructs, s.SplitCohesionTypes, s.HighComplexityFuncs, s.HighCognitiveFuncs)
	fmt.Printf("  Narrative Spine: roots=%d (clear=%d muddy=%d vague_names=%d) | branches: workarounds=%d leaky_cuts=%d dark_corners=%d\n",
		s.Spine.TotalRoots, s.Spine.ClearSpines, s.Spine.MuddySpines, s.Spine.VagueSpineNames, s.Spine.ContainedWorkaround, s.Spine.LeakyCuts, s.Spine.DarkCorners)
	fmt.Printf("  Histograms:\n")
	fmt.Printf("    DepthRatio (LOC/API): <10(shallow)=%d | 10-40=%d | 40-120=%d | 120-220=%d | >220(opaque)=%d\n",
		h.DepthShallow, h.DepthSweetLow, h.DepthSweetMid, h.DepthSweetHigh, h.DepthOpaque)
	fmt.Printf("    Uncle Bob D=|A+I-1|:  <=0.30(ideal)=%d | 0.30-0.65(ok)=%d | >0.65(far)=%d\n",
		h.DistIdeal, h.DistMid, h.DistFar)
	fmt.Printf("    Cognitive Complexity: <=15(clean)=%d | 16-40(mod)=%d | 41-80(high)=%d | >80(extreme)=%d\n",
		h.CogClean, h.CogModerate, h.CogHigh, h.CogExtreme)

	if len(r.TopComplexFuncs) > 0 {
		limit := min(len(r.TopComplexFuncs), min(topN, 15))
		fmt.Printf("\n=== TOP FUNCTIONS BY COGNITIVE COMPLEXITY (showing top %d) ===\n", limit)
		for _, fn := range r.TopComplexFuncs[:limit] {
			fmt.Printf("  CogC=%-3d CC=%-3d LOC=%-4d %s.%s (%s:%d)\n",
				fn.CogC, fn.CC, fn.LOC, fn.Package, fn.Name, fn.File, fn.Line)
		}
	}

	printGroup := func(title string, pol DepthPolarity) {
		var items []DepthFinding
		for _, f := range r.Findings {
			if f.Polarity == pol {
				items = append(items, f)
			}
		}
		if len(items) == 0 {
			return
		}
		fmt.Printf("\n=== %s (%d total, showing top %d) ===\n", title, len(items), min(len(items), topN))
		for i, f := range items {
			if i >= topN {
				break
			}
			loc := f.Package
			if f.Symbol != "" {
				loc += "." + f.Symbol
			}
			if f.File != "" && f.Line > 0 {
				loc += fmt.Sprintf(" (%s:%d)", f.File, f.Line)
			}
			fmt.Printf("  [%-19s] %s — %s (band: %s)\n", f.Code, loc, f.Message, f.Band)
		}
	}
	printGroup("TOO SHALLOW / FRAGMENTED / FAKE SEAMS", PolarityShallow)
	printGroup("OVER-CONVERGED / BLOATED / SPLIT COHESION", PolarityOverConverged)
}

func runDepthCommand(root string, patterns []string, cfg GuardConfig, asJSON bool, topN int, spineFilter string) int {
	report, err := RunDepth(root, patterns, cfg, DefaultDepthThresholds())
	if err != nil {
		fmt.Fprintf(os.Stderr, "ward depth error: %v\n", err)
		return 2
	}
	if asJSON {
		writeJSONStdout(report)
	} else if spineFilter != "" {
		printSpineReport(report, spineFilter, topN)
	} else {
		printDepthReport(report, topN)
	}
	return 0
}
