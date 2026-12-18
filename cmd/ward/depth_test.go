package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"
)

func parseFuncBody(t *testing.T, src string) *ast.BlockStmt {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "sample.go", "package sample\n"+src, 0)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	for _, decl := range f.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
			return fn.Body
		}
	}
	t.Fatal("no function found in sample")
	return nil
}

func TestCognitiveVsCyclomaticComplexity(t *testing.T) {
	flatSwitch := parseFuncBody(t, `
func flat(x int) int {
	switch x {
	case 1: return 1
	case 2: return 2
	case 3: return 3
	case 4: return 4
	case 5: return 5
	case 6: return 6
	case 7: return 7
	case 8: return 8
	case 9: return 9
	case 10: return 10
	default: return 0
	}
}`)
	if cc := computeCyclomaticComplexity(flatSwitch); cc != 11 {
		t.Fatalf("flat switch CC = %d, want 11", cc)
	}
	if cog := computeCognitiveComplexity(flatSwitch); cog != 1 {
		t.Fatalf("flat switch CogC = %d, want 1", cog)
	}

	deepNested := parseFuncBody(t, `
func deep(a, b, c bool, n int) int {
	if a {
		for i := 0; i < n; i++ {
			if b {
				if c {
					return i
				}
			}
		}
	}
	return 0
}`)
	if cc := computeCyclomaticComplexity(deepNested); cc != 5 {
		t.Fatalf("deep nested CC = %d, want 5", cc)
	}
	// if(+1) + for(+2) + if(+3) + if(+4) = 10
	if cog := computeCognitiveComplexity(deepNested); cog != 10 {
		t.Fatalf("deep nested CogC = %d, want 10", cog)
	}

	elseIfAndBool := parseFuncBody(t, `
func chain(a, b, c, d bool) int {
	if a && b && c {
		return 1
	} else if a && b || c && d {
		return 2
	} else {
		return 3
	}
}`)
	// if(+1) + (&&,+1) + else-if(+1) + (&&,||,&& -> +3) + else(+1) = 7
	if cog := computeCognitiveComplexity(elseIfAndBool); cog != 7 {
		t.Fatalf("else-if + bool CogC = %d, want 7", cog)
	}

	closureAndLabel := parseFuncBody(t, `
func nestedClosure(items []int) {
outer:
	for _, x := range items {
		fn := func() {
			if x > 0 {
				_ = x
			}
		}
		fn()
		break outer
	}
}`)
	// range(+1, nest 0->1) + closure(nest 1->2) + if(+1+2=3) + labeled break(+1) = 5
	if cog := computeCognitiveComplexity(closureAndLabel); cog != 5 {
		t.Fatalf("closure + label CogC = %d, want 5", cog)
	}
}

func TestMainSequenceZoneClassification(t *testing.T) {
	th := DefaultDepthThresholds()
	pain := PackageDepthMetrics{
		Role: "impl", Layer: "l1_domains", Ca: 10, Ce: 4,
		Abstractness: 0.05, Instability: 0.29, Distance: 0.66,
	}
	if got := classifyMainSequenceZone(pain, th); got != "zone_of_pain" {
		t.Fatalf("expected zone_of_pain, got %s", got)
	}

	foundation := PackageDepthMetrics{
		Role: "impl", Layer: "ring0_kit", Ca: 20, Ce: 1,
		Abstractness: 0.0, Instability: 0.05, Distance: 0.95,
	}
	if got := classifyMainSequenceZone(foundation, th); got != "foundation" {
		t.Fatalf("expected foundation for ring0_kit, got %s", got)
	}

	useless := PackageDepthMetrics{
		Role: "impl", Layer: "l1_domains", Ca: 1, Ce: 5,
		Abstractness: 0.9, Instability: 0.83, Distance: 0.73,
	}
	if got := classifyMainSequenceZone(useless, th); got != "zone_of_uselessness" {
		t.Fatalf("expected zone_of_uselessness, got %s", got)
	}
}

func TestWardDepthDetectsBothShallowAndOverConvergedAnomalies(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("go.mod", "module example.com/testmod\n\ngo 1.26\n")
	mustWrite("pkg/demo/demo.go", `package demo

// FakeSeam has only 1 same-layer production impl (C1_FAKE_SEAM).
type FakeSeam interface {
	Alpha() int
	Beta() int
	Gamma() int
}

// DeadSeam has 0 production impls (UNUSED_INTERFACE).
type DeadSeam interface {
	One() int
	Two() int
}

// SplitHub has 3 disconnected clusters of 3 methods each (SPLIT_COHESION, LCOM4=3).
type SplitHub struct {
	a int
	b int
	c int
}

func (s *SplitHub) Alpha() int { return s.a }
func (s *SplitHub) Beta() int  { return s.a + 1 }
func (s *SplitHub) Gamma() int { return s.a + 2 }

func (s *SplitHub) B1() int { return s.b }
func (s *SplitHub) B2() int { return s.b + 1 }
func (s *SplitHub) B3() int { return s.b + 2 }

func (s *SplitHub) C1() int { return s.c }
func (s *SplitHub) C2() int { return s.c + 1 }
func (s *SplitHub) C3() int { return s.c + 2 }

func targetWork(x int) int {
	if x > 0 {
		return x * 2
	}
	return -x
}

func wrap1(x int) int { return targetWork(x) }
func wrap2(x int) int { return wrap1(x) }
func wrap3(x int) int { return wrap2(x) }
func wrap4(x int) int { return wrap3(x) }
func wrap5(x int) int { return wrap4(x) }
func wrap6(x int) int { return wrap5(x) }
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/testmod"
	th := DefaultDepthThresholds()
	th.MinPassThroughCount = 5

	report, err := RunDepth(dir, []string{"./pkg/..."}, cfg, th)
	if err != nil {
		t.Fatalf("RunDepth: %v", err)
	}

	hasCode := func(code string) bool {
		for _, f := range report.Findings {
			if f.Code == code {
				return true
			}
		}
		return false
	}
	for _, want := range []string{"C1_FAKE_SEAM", "UNUSED_INTERFACE", "SPLIT_COHESION", "PASSTHROUGH_TAX"} {
		if !hasCode(want) {
			t.Fatalf("expected finding %s, got findings: %+v", want, report.Findings)
		}
	}
	if report.Summary.ShallowFindings == 0 || report.Summary.OverConvergedCount == 0 {
		t.Fatalf("expected both shallow and over-converged findings, got summary: %+v", report.Summary)
	}
	if report.Summary.HealthScore <= 0 || report.Summary.HealthScore >= 100 {
		t.Fatalf("expected HealthScore in (0, 100) for mixed-anomaly fixture, got %.2f", report.Summary.HealthScore)
	}
	if report.Summary.TotalFuncs == 0 || report.Summary.Histograms.CogClean == 0 {
		t.Fatalf("expected function count and cognitive histogram populated, got %+v", report.Summary)
	}
}

func TestNarrativeSpineExtractsClearSpineContainedWorkaroundAndLeakyCut(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("go.mod", "module example.com/spinemod\n\ngo 1.26\n")
	mustWrite("pkg/flow/flow.go", `package flow

// HandleOrder is a clear narrative spine calling three sub-steps in source order.
func HandleOrder(id string, amount int) int {
	if !validateInput(id, amount) {
		return 0
	}
	adj := applyVendorWorkaround(id, amount)
	return leakyMechanicalCut(id, amount, adj, 1, true, false)
}

func validateInput(id string, amount int) bool {
	if id == "" {
		return false
	}
	if amount < 0 {
		return false
	}
	return amount < 100000
}

// applyVendorWorkaround has high internal complexity (CogC > 35) but narrow boundary (2 params, 0 bools).
func applyVendorWorkaround(id string, n int) int {
	total := 0
	for i := 0; i < n; i++ {
		if i%2 == 0 {
			for j := 0; j < 3; j++ {
				if j > 0 {
					if id != "" {
						if i+j > 2 {
							total += i + j
						}
					}
				}
			}
		}
		if i%3 == 0 {
			for k := 0; k < 2; k++ {
				if k == 1 {
					if n > 5 {
						if total > 0 {
							total++
						}
					}
				}
			}
		}
	}
	return total
}

// leakyMechanicalCut is single-use with 6 params + 2 bool flags.
func leakyMechanicalCut(id string, a, b, c int, strict, dryRun bool) int {
	if strict && !dryRun {
		return a + b + c
	}
	if id != "" {
		return a
	}
	return b
}
`)
	mustWrite("pkg/caller/caller.go", `package caller

import "example.com/spinemod/pkg/flow"

func Run() int {
	return flow.HandleOrder("ord-1", 10)
}
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/spinemod"
	report, err := RunDepth(dir, []string{"./pkg/..."}, cfg, DefaultDepthThresholds())
	if err != nil {
		t.Fatalf("RunDepth: %v", err)
	}

	var flowSpine *PackageSpine
	for i := range report.Spines {
		if report.Spines[i].Package == "pkg/flow" {
			flowSpine = &report.Spines[i]
			break
		}
	}
	if flowSpine == nil || len(flowSpine.Roots) == 0 {
		t.Fatalf("expected spine for pkg/flow, got %+v", report.Spines)
	}
	root := flowSpine.Roots[0]
	if root.Name != "HandleOrder" || root.Role != RoleSpineClear {
		t.Fatalf("expected clear spine root HandleOrder, got %+v", root)
	}
	if root.ExternalCallers != 1 {
		t.Fatalf("expected 1 external caller for HandleOrder, got %d", root.ExternalCallers)
	}
	if len(root.Children) != 3 {
		t.Fatalf("expected 3 ordered children under HandleOrder, got %+v", root.Children)
	}
	if root.Children[0].Name != "validateInput" || root.Children[0].Role != RoleBranchClean {
		t.Fatalf("child 0 = %+v, want validateInput (BRANCH:CLEAN)", root.Children[0])
	}
	if root.Children[1].Name != "applyVendorWorkaround" || root.Children[1].Role != RoleBranchWorkaround {
		t.Fatalf("child 1 = %+v, want applyVendorWorkaround (BRANCH:WORKAROUND)", root.Children[1])
	}
	if root.Children[2].Name != "leakyMechanicalCut" || root.Children[2].Role != RoleBranchLeakyCut {
		t.Fatalf("child 2 = %+v, want leakyMechanicalCut (BRANCH:LEAKY_CUT)", root.Children[2])
	}
}

func TestDetectVagueSpineName(t *testing.T) {
	bad := []struct {
		name   string
		isRoot bool
	}{
		{"Page.getExtra", false},
		{"renderBody2", false},
		{"ProjectBoardSharedOwned", true},
		{"syncHelper", false},
		{"runLegacySync", true},
		{"Service.ProcessData", true},
		{"handleStep1", false},
		{"Page.bump", false},
	}
	for _, tc := range bad {
		if got := detectVagueSpineName(tc.name, tc.isRoot); got == "" {
			t.Errorf("detectVagueSpineName(%q, %v) = empty, want vague hint", tc.name, tc.isRoot)
		}
	}

	good := []struct {
		name   string
		isRoot bool
	}{
		{"Core.Apply", true},
		{"Page.Render", true},
		{"Service.ResolveChannelAgent", true},
		{"EncodeBase64", true},
		{"Render3DScene", true},
		{"ConvertUTF8", true},
		{"applyDarwinMetalWorkaround", false},
	}
	for _, tc := range good {
		if got := detectVagueSpineName(tc.name, tc.isRoot); got != "" {
			t.Errorf("detectVagueSpineName(%q, %v) = %q, want clean", tc.name, tc.isRoot, got)
		}
	}
}

func TestPlatformBuildTagSeamDetection(t *testing.T) {
	dir := t.TempDir()
	darwinFile := filepath.Join(dir, "driver_darwin.go")
	otherFile := filepath.Join(dir, "driver_other.go")
	plainFile := filepath.Join(dir, "plain.go")
	if err := os.WriteFile(darwinFile, []byte("//go:build darwin\npackage p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plainFile, []byte("package p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if isPlatformBuildTagSeam(plainFile) {
		t.Fatal("plain file must not be detected as platform build-tag seam")
	}
	if isPlatformBuildTagSeam(darwinFile) {
		t.Fatal("single build-tagged file without sibling OS impl must not be detected as platform seam")
	}
	if err := os.WriteFile(otherFile, []byte("//go:build !darwin\npackage p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !isPlatformBuildTagSeam(darwinFile) {
		t.Fatal("expected darwin + !darwin sibling pair to be detected as platform build-tag seam")
	}
}

func TestHealthScoreDensityTailPenaltyIsScaleInvariantAndLive(t *testing.T) {
	makeReport := func(total, extreme, high int) *DepthReport {
		return &DepthReport{
			Summary: DepthSummary{
				PackagesAnalyzed: 100,
				HealthyPackages:  100,
				MeanDistanceD:    0.10,
				TotalFuncs:       total,
				Histograms: DepthHistograms{
					CogClean:   total - extreme - high,
					CogHigh:    high,
					CogExtreme: extreme,
				},
			},
		}
	}
	// Equal density (1% extreme, 2% high) across 10x repo sizes produces identical score.
	small := computeHealthScore(makeReport(1000, 10, 20))
	large := computeHealthScore(makeReport(10000, 100, 200))
	if small != large {
		t.Fatalf("expected scale-invariant density score, got small=%.2f large=%.2f", small, large)
	}
	// Reducing extreme functions on a large repo must immediately raise score (no dead zone).
	improved := computeHealthScore(makeReport(10000, 80, 200))
	if improved <= large {
		t.Fatalf("expected reducing extreme funcs to raise score, got before=%.2f after=%.2f", large, improved)
	}
}
