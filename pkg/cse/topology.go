package cse

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

// GraphEdge represents a directed local package dependency From -> To.
type GraphEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// GraphNodeMetrics summarizes coupling and blast-radius metrics for one package node.
type GraphNodeMetrics struct {
	Package    string  `json:"package"`
	Subsystem  string  `json:"subsystem,omitempty"`
	FanIn      int     `json:"fanIn"`
	FanOut     int     `json:"fanOut"`
	BlastCount int     `json:"blastCount"`
	BlastRatio float64 `json:"blastRatio"`
	Reachable  bool    `json:"reachable"`
}

// SubsystemCycle describes a strongly connected component or bidirectional pair among subsystems.
type SubsystemCycle struct {
	Key        string      `json:"key"`
	Subsystems []string    `json:"subsystems"`
	SampleEdge []GraphEdge `json:"sampleEdges"`
	EdgeCount  int         `json:"edgeCount"`
}

// DepGraph holds the repository's directed package dependency graph and derived coupling metrics.
type DepGraph struct {
	Module          string                      `json:"module"`
	Nodes           []string                    `json:"nodes"`
	Edges           []GraphEdge                 `json:"edges"`
	NodeMetrics     map[string]GraphNodeMetrics `json:"nodeMetrics"`
	Unreachable     []string                    `json:"unreachable,omitempty"`
	SubsystemCycles []SubsystemCycle            `json:"subsystemCycles,omitempty"`
}

// RegisterTopologyRules registers the built-in topology and cycle rules into reg.
func RegisterTopologyRules(reg *Registry) {
	reg.Register(
		RuleSpec{ID: "zero-cgo", Dimension: DimTopology, Scope: "all packages + build-tagged files + transitive deps", Description: `Forbids import "C" and CgoFiles across direct, build-tagged, and transitive dependencies.`},
		RuleSpec{ID: "banned-dep", Dimension: DimTopology, Scope: "all packages", Description: "Forbids banned third-party dependencies listed in cse.toml."},
		RuleSpec{ID: "layer-dag", Dimension: DimTopology, Scope: "pkg/*, internal/*, gui/*, cmd/*", Description: "Enforces acyclic Ring 0 -> L4 boundaries, headless internal/* purity,双端 isolation, and peer domain/page isolation."},
		RuleSpec{ID: "pkg-db-encapsulation", Dimension: DimTopology, Scope: "all packages (except internal/store, internal/store/client)", Description: "Forbids importing sqlc-generated internal/store/sqlite or postgres packages directly."},
		RuleSpec{ID: "gui-components-zero-wire", Dimension: DimTopology, Scope: "pure gui/components/*", Description: "Forbids pure UI component packages from importing internal/* wire packages."},
		RuleSpec{ID: "dead-package", Dimension: DimTopology, Scope: "full workspace scan", Description: "Flags production packages unreachable from entrypoint_prefixes (cmd/*) and not listed in test_support_packages."},
		RuleSpec{ID: "subsystem-cycle", Dimension: DimTopology, Scope: "cse doctor --strict", Description: "Ratchets cross-subsystem dependency cycles derived from [package_docs] so no new subsystem cycles can form."},
	)
}

// BuildDepGraphFromPackages computes DepGraph directly from preloaded go/packages.
func BuildDepGraphFromPackages(snap *Snapshot, cfg Config) DepGraph {
	adj := make(map[string][]string)
	for _, pkg := range snap.Packages {
		from := RelPkg(pkg.PkgPath, snap.ModulePrefix)
		if from == "" || strings.HasSuffix(from, ".test") {
			continue
		}
		if _, ok := adj[from]; !ok {
			adj[from] = nil
		}
		for imp := range pkg.Imports {
			if snap.ModulePrefix != "" && strings.HasPrefix(imp, snap.ModulePrefix+"/") {
				to := RelPkg(imp, snap.ModulePrefix)
				adj[from] = append(adj[from], to)
				if _, ok := adj[to]; !ok {
					adj[to] = nil
				}
			}
		}
	}
	return finalizeDepGraph(snap.ModulePrefix, adj, cfg, isFullSnapshotScan(snap))
}

// BuildDepGraphFast computes DepGraph via `go list -json` for standalone `cse graph`.
func BuildDepGraphFast(root string, patterns []string, cfg Config) (DepGraph, error) {
	if len(patterns) == 0 {
		patterns = DefaultPatterns
	}
	args := append([]string{"list", "-json"}, patterns...)
	cmd := exec.Command("go", args...)
	cmd.Dir = root
	cmd.Env = GoPackagesEnv(root)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return DepGraph{}, fmt.Errorf("go list -json: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	adj, err := decodeGoListAdj(&stdout, cfg.ModulePrefix)
	if err != nil {
		return DepGraph{}, err
	}
	return finalizeDepGraph(cfg.ModulePrefix, adj, cfg, isFullWorkspaceScan(patterns)), nil
}

func decodeGoListAdj(r io.Reader, prefix string) (map[string][]string, error) {
	type item struct {
		ImportPath string   `json:"ImportPath"`
		Imports    []string `json:"Imports"`
	}
	adj := make(map[string][]string)
	dec := json.NewDecoder(r)
	for {
		var p item
		if err := dec.Decode(&p); err != nil {
			if err == io.EOF {
				return adj, nil
			}
			return nil, fmt.Errorf("decode go list: %w", err)
		}
		from := RelPkg(p.ImportPath, prefix)
		if from == "" {
			continue
		}
		if _, ok := adj[from]; !ok {
			adj[from] = nil
		}
		for _, imp := range p.Imports {
			if prefix != "" && strings.HasPrefix(imp, prefix+"/") {
				to := RelPkg(imp, prefix)
				adj[from] = append(adj[from], to)
				if _, ok := adj[to]; !ok {
					adj[to] = nil
				}
			}
		}
	}
}

func finalizeDepGraph(mod string, adj map[string][]string, cfg Config, checkReachability bool) DepGraph {
	nodes := make([]string, 0, len(adj))
	rev := make(map[string][]string, len(adj))
	var edges []GraphEdge

	for from, targets := range adj {
		nodes = append(nodes, from)
		slices.Sort(targets)
		targets = slices.Compact(targets)
		adj[from] = targets
		for _, to := range targets {
			edges = append(edges, GraphEdge{From: from, To: to})
			rev[to] = append(rev[to], from)
		}
	}
	slices.Sort(nodes)
	slices.SortFunc(edges, func(a, b GraphEdge) int {
		if c := cmp.Compare(a.From, b.From); c != 0 {
			return c
		}
		return cmp.Compare(a.To, b.To)
	})

	reachable := computeReachableSet(nodes, adj, cfg.Topology, checkReachability)
	metrics := make(map[string]GraphNodeMetrics, len(nodes))
	var unreachable []string
	total := max(1, len(nodes))
	for _, n := range nodes {
		bc := reverseBlastCount(n, rev)
		isReach := reachable[n]
		if checkReachability && !isReach {
			unreachable = append(unreachable, n)
		}
		metrics[n] = GraphNodeMetrics{
			Package:    n,
			Subsystem:  SubsystemOfPackage(n, cfg.PackageDocs),
			FanIn:      len(rev[n]),
			FanOut:     len(adj[n]),
			BlastCount: bc,
			BlastRatio: float64(bc) / float64(total),
			Reachable:  isReach,
		}
	}

	return DepGraph{
		Module:          mod,
		Nodes:           nodes,
		Edges:           edges,
		NodeMetrics:     metrics,
		Unreachable:     unreachable,
		SubsystemCycles: detectSubsystemCycles(edges, cfg.PackageDocs, cfg.Topology.CompositionRoots),
	}
}

func isFullSnapshotScan(snap *Snapshot) bool {
	expected := FilterExistingPatterns(snap.AbsRoot, DefaultPatterns)
	return len(expected) > 0 && slices.Equal(snap.ResolvedPatterns, expected)
}

func isFullWorkspaceScan(patterns []string) bool {
	if len(patterns) == 0 {
		return true
	}
	if slices.Contains(patterns, "./...") || slices.Contains(patterns, ".") {
		return true
	}
	for _, def := range DefaultPatterns {
		if !slices.Contains(patterns, def) {
			return false
		}
	}
	return true
}

func computeReachableSet(nodes []string, adj map[string][]string, topo TopologyConfig, enabled bool) map[string]bool {
	reach := make(map[string]bool, len(nodes))
	if !enabled || len(topo.EntrypointPrefixes) == 0 {
		for _, n := range nodes {
			reach[n] = true
		}
		return reach
	}
	var stack []string
	for _, n := range nodes {
		if matchesAnyPrefix(n, topo.EntrypointPrefixes) || matchesAnyPrefix(n, topo.TestSupportPackages) {
			reach[n] = true
			stack = append(stack, n)
		}
	}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, nxt := range adj[cur] {
			if !reach[nxt] {
				reach[nxt] = true
				stack = append(stack, nxt)
			}
		}
	}
	return reach
}

func reverseBlastCount(start string, rev map[string][]string) int {
	seen := make(map[string]bool)
	stack := []string{start}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, caller := range rev[cur] {
			if caller != start && !seen[caller] {
				seen[caller] = true
				stack = append(stack, caller)
			}
		}
	}
	return len(seen)
}

// SubsystemOfPackage maps relPkg to its owning subsystem basename via longest prefix in packageDocs.
func SubsystemOfPackage(relPkg string, packageDocs map[string]string) string {
	bestKey := ""
	bestDoc := ""
	for k, doc := range packageDocs {
		if IsPkgOrSub(relPkg, k) && len(k) > len(bestKey) {
			bestKey = k
			bestDoc = doc
		}
	}
	if bestDoc == "" {
		return ""
	}
	return strings.TrimSuffix(filepath.Base(bestDoc), ".md")
}

// detectSubsystemCycles runs Tarjan SCC over the non-composition-root subsystem dependency graph.
func detectSubsystemCycles(edges []GraphEdge, packageDocs map[string]string, compRoots []string) []SubsystemCycle {
	if len(packageDocs) == 0 {
		return nil
	}
	type pair struct{ a, b string }
	pairEdges := make(map[pair][]GraphEdge)
	subAdj := make(map[string][]string)
	subSet := make(map[string]bool)

	for _, e := range edges {
		if matchesAnyPrefix(e.From, compRoots) {
			continue
		}
		sa := SubsystemOfPackage(e.From, packageDocs)
		sb := SubsystemOfPackage(e.To, packageDocs)
		if sa == "" || sb == "" || sa == sb {
			continue
		}
		subSet[sa] = true
		subSet[sb] = true
		p := pair{sa, sb}
		if len(pairEdges[p]) == 0 {
			subAdj[sa] = append(subAdj[sa], sb)
		}
		pairEdges[p] = append(pairEdges[p], e)
	}

	sccs := tarjanSCC(subSet, subAdj)
	var cycles []SubsystemCycle
	for _, comp := range sccs {
		if len(comp) < 2 {
			continue
		}
		slices.Sort(comp)
		inComp := make(map[string]bool, len(comp))
		for _, s := range comp {
			inComp[s] = true
		}
		var samples []GraphEdge
		edgeCount := 0
		for _, a := range comp {
			for _, b := range subAdj[a] {
				if !inComp[b] {
					continue
				}
				es := pairEdges[pair{a, b}]
				edgeCount += len(es)
				if len(samples) < 4 && len(es) > 0 {
					samples = append(samples, es[0])
				}
			}
		}
		cycles = append(cycles, SubsystemCycle{
			Key:        strings.Join(comp, "<->"),
			Subsystems: comp,
			SampleEdge: samples,
			EdgeCount:  edgeCount,
		})
	}
	slices.SortFunc(cycles, func(a, b SubsystemCycle) int { return cmp.Compare(a.Key, b.Key) })
	return cycles
}

func tarjanSCC(nodes map[string]bool, adj map[string][]string) [][]string {
	index := 0
	indices := make(map[string]int, len(nodes))
	lowlink := make(map[string]int, len(nodes))
	onStack := make(map[string]bool, len(nodes))
	var stack []string
	var sccs [][]string

	sorted := make([]string, 0, len(nodes))
	for n := range nodes {
		sorted = append(sorted, n)
	}
	slices.Sort(sorted)

	var strongConnect func(v string)
	strongConnect = func(v string) {
		indices[v] = index
		lowlink[v] = index
		index++
		stack = append(stack, v)
		onStack[v] = true

		targets := slices.Clone(adj[v])
		slices.Sort(targets)
		for _, w := range targets {
			if _, seen := indices[w]; !seen {
				strongConnect(w)
				lowlink[v] = min(lowlink[v], lowlink[w])
			} else if onStack[w] {
				lowlink[v] = min(lowlink[v], indices[w])
			}
		}

		if lowlink[v] == indices[v] {
			var comp []string
			for {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[w] = false
				comp = append(comp, w)
				if w == v {
					break
				}
			}
			sccs = append(sccs, comp)
		}
	}

	for _, n := range sorted {
		if _, seen := indices[n]; !seen {
			strongConnect(n)
		}
	}
	return sccs
}

// CheckTopology evaluates zero-CGO, banned deps, declarative DAG/isolation rules, and dead packages.
func CheckTopology(snap *Snapshot, graph DepGraph, cfg Config) []Finding {
	var findings []Finding
	for _, pkg := range snap.Packages {
		findings = append(findings, checkPackageZeroCGO(pkg, snap.AbsRoot)...)
		findings = append(findings, checkPackageTopologyImports(pkg, snap.ModulePrefix, cfg.Topology)...)
	}
	for _, uf := range snap.UnloadedGoFiles {
		findings = append(findings, checkDiskFileZeroCGO(uf)...)
	}
	for _, dead := range graph.Unreachable {
		findings = append(findings, Finding{
			Rule:      "dead-package",
			Dimension: DimTopology,
			Package:   snap.ModulePrefix + "/" + dead,
			Message:   fmt.Sprintf("package %q is unreachable from %v", dead, cfg.Topology.EntrypointPrefixes),
			Fix:       "Delete the dead package, wire it into an active command/service, or list it under [topology].test_support_packages if test-only.",
		})
	}
	return findings
}

func checkPackageZeroCGO(pkg *packages.Package, absRoot string) []Finding {
	var out []Finding
	for _, f := range pkg.GoFiles {
		if strings.HasSuffix(f, "_cgo_gotypes.go") {
			out = append(out, Finding{
				Rule: "zero-cgo", Dimension: DimTopology, Package: pkg.PkgPath, File: RelPath(absRoot, f),
				Message: "CGO generated file detected",
				Fix:     "Use pure Go or github.com/ebitengine/purego with CGO_ENABLED=0.",
			})
		}
	}
	if _, hasC := pkg.Imports["C"]; hasC {
		out = append(out, Finding{
			Rule: "zero-cgo", Dimension: DimTopology, Package: pkg.PkgPath,
			Message: `package imports "C" (CGO is forbidden)`,
			Fix:     "Replace CGO bindings with pure Go or github.com/ebitengine/purego.",
		})
	}
	for _, f := range pkg.Syntax {
		filePath := pkg.Fset.Position(f.Package).Filename
		if strings.HasSuffix(filePath, "_test.go") {
			continue
		}
		rel := RelPath(absRoot, filePath)
		for _, impSpec := range f.Imports {
			if pathVal, err := strconv.Unquote(impSpec.Path.Value); err == nil && pathVal == "C" {
				out = append(out, Finding{
					Rule: "zero-cgo", Dimension: DimTopology, Package: pkg.PkgPath, File: rel,
					Line:    pkg.Fset.Position(impSpec.Pos()).Line,
					Message: `import "C" is forbidden`,
					Fix:     "Use pure Go or github.com/ebitengine/purego.",
				})
			}
		}
	}
	if cgoDep := findTransitiveCGODep(pkg); cgoDep != "" {
		out = append(out, Finding{
			Rule: "zero-cgo", Dimension: DimTopology, Package: pkg.PkgPath,
			Message: fmt.Sprintf("transitively depends on CGO package %q", cgoDep),
			Fix:     "Replace the CGO third-party dependency with a pure-Go alternative.",
		})
	}
	return out
}

func findTransitiveCGODep(root *packages.Package) string {
	visited := make(map[string]bool)
	var found string
	var walk func(p *packages.Package)
	walk = func(p *packages.Package) {
		if p == nil || found != "" || visited[p.PkgPath] {
			return
		}
		visited[p.PkgPath] = true
		for impPath, dep := range p.Imports {
			if impPath == "C" && isThirdPartyImport(p.PkgPath) {
				found = p.PkgPath
				return
			}
			walk(dep)
		}
	}
	walk(root)
	return found
}

func checkDiskFileZeroCGO(pf ParsedDiskFile) []Finding {
	var out []Finding
	for _, impSpec := range pf.File.Imports {
		pathVal, err := strconv.Unquote(impSpec.Path.Value)
		if err == nil && pathVal == "C" {
			out = append(out, Finding{
				Rule: "zero-cgo", Dimension: DimTopology, File: pf.RelPath,
				Line:    pf.Fset.Position(impSpec.Pos()).Line,
				Message: `import "C" is forbidden (including build-tagged files)`,
				Fix:     "Remove CGO and use pure Go or github.com/ebitengine/purego.",
			})
		}
	}
	return out
}

func checkPackageTopologyImports(pkg *packages.Package, modPrefix string, topo TopologyConfig) []Finding {
	var out []Finding
	rp := RelPkg(pkg.PkgPath, modPrefix)
	for imp := range pkg.Imports {
		for _, banned := range topo.BannedImports {
			if imp == banned || strings.HasPrefix(imp, banned+"/") {
				out = append(out, Finding{
					Rule: "banned-dep", Dimension: DimTopology, Package: pkg.PkgPath,
					Message: fmt.Sprintf("imports banned dependency %q", imp),
					Fix:     "Use VibeValley's approved stdlib or pkg/* abstraction instead.",
				})
			}
		}
		isLocal := modPrefix != "" && strings.HasPrefix(imp, modPrefix+"/")
		impRel := RelPkg(imp, modPrefix)
		if isLocal {
			out = append(out, checkEncapsulationRules(pkg.PkgPath, rp, impRel, topo.Encapsulated)...)
			out = append(out, checkPeerIsolationRules(pkg.PkgPath, rp, impRel, topo.PeerGroups)...)
		}
		out = append(out, checkForbiddenEdgeRules(pkg.PkgPath, rp, imp, impRel, isLocal, topo.ForbiddenEdges)...)
	}
	return out
}

func checkEncapsulationRules(pkgPath, rp, impRel string, rules []EncapsulationRule) []Finding {
	var out []Finding
	for _, r := range rules {
		if !matchesAnyPrefix(impRel, r.TargetPrefixes) || matchesAnyPrefix(rp, r.TargetPrefixes) {
			continue
		}
		if slices.Contains(r.ExactImporters, rp) || matchesAnyPrefix(rp, r.AllowedImporters) {
			continue
		}
		ruleID := cmp.Or(r.Rule, "pkg-db-encapsulation")
		out = append(out, Finding{
			Rule: ruleID, Dimension: DimTopology, Package: pkgPath,
			Message: fmt.Sprintf("package %q must not import encapsulated package %q directly", rp, impRel),
			Fix:     r.Fix,
		})
	}
	return out
}

func checkPeerIsolationRules(pkgPath, rp, impRel string, groups []PeerIsolationRule) []Finding {
	var out []Finding
	for _, g := range groups {
		if matchesAnyPrefix(impRel, g.AllowedShared) {
			continue
		}
		if g.ParentPrefix != "" {
			src := directChildUnder(rp, g.ParentPrefix)
			dst := directChildUnder(impRel, g.ParentPrefix)
			if src != "" && dst != "" && src != dst {
				out = append(out, Finding{
					Rule: "layer-dag", Dimension: DimTopology, Package: pkgPath,
					Message: fmt.Sprintf("%s/%s must not import sibling %s/%s", strings.TrimSuffix(g.ParentPrefix, "/"), src, strings.TrimSuffix(g.ParentPrefix, "/"), dst),
					Fix:     g.Fix,
				})
			}
		}
		if len(g.Members) > 0 {
			selfMember := matchingMember(rp, g.Members)
			targetMember := matchingMember(impRel, g.Members)
			if selfMember != "" && targetMember != "" && selfMember != targetMember {
				out = append(out, Finding{
					Rule: "layer-dag", Dimension: DimTopology, Package: pkgPath,
					Message: fmt.Sprintf("isolated peer %q must not import sibling domain %q", rp, impRel),
					Fix:     g.Fix,
				})
			}
		}
	}
	return out
}

func checkForbiddenEdgeRules(pkgPath, rp, imp, impRel string, isLocal bool, rules []ForbiddenEdgeRule) []Finding {
	var out []Finding
	for _, r := range rules {
		if !matchesFromSource(rp, r) {
			continue
		}
		if !matchesForbiddenTarget(imp, impRel, isLocal, r) {
			continue
		}
		ruleID := cmp.Or(r.Rule, "layer-dag")
		targetLabel := imp
		if isLocal {
			targetLabel = impRel
		}
		msg := fmt.Sprintf("package %q must not import %q", rp, targetLabel)
		if r.Message != "" {
			msg = fmt.Sprintf("%s (%q -> %q)", r.Message, rp, targetLabel)
		}
		out = append(out, Finding{
			Rule: ruleID, Dimension: DimTopology, Package: pkgPath,
			Message: msg,
			Fix:     r.Fix,
		})
	}
	return out
}

func matchesFromSource(rp string, r ForbiddenEdgeRule) bool {
	if matchesAnyPrefix(rp, r.ExceptFrom) {
		return false
	}
	if slices.Contains(r.ExactFrom, rp) {
		return true
	}
	return matchesAnyPrefix(rp, r.FromPrefixes)
}

func matchesForbiddenTarget(imp, impRel string, isLocal bool, r ForbiddenEdgeRule) bool {
	if len(r.OnlyAllowLocal) > 0 && isLocal && !matchesAnyPrefix(impRel, r.OnlyAllowLocal) {
		return true
	}
	if isLocal && matchesAnyPrefix(impRel, r.ToPrefixes) {
		return true
	}
	for _, ext := range r.ExternalImports {
		if imp == ext || strings.HasPrefix(imp, ext+"/") {
			return true
		}
	}
	return false
}

func matchesAnyPrefix(pkg string, prefixes []string) bool {
	for _, p := range prefixes {
		if p == "*" || IsPkgOrSub(pkg, p) {
			return true
		}
	}
	return false
}

func directChildUnder(pkg, parent string) string {
	prefix := strings.TrimSuffix(parent, "/") + "/"
	rest, ok := strings.CutPrefix(pkg, prefix)
	if !ok || rest == "" {
		return ""
	}
	child, _, _ := strings.Cut(rest, "/")
	return child
}

func matchingMember(pkg string, members []string) string {
	for _, m := range members {
		if IsPkgOrSub(pkg, m) {
			return m
		}
	}
	return ""
}

func isThirdPartyImport(pkgPath string) bool {
	if pkgPath == "" || pkgPath == "C" {
		return false
	}
	first, _, _ := strings.Cut(pkgPath, "/")
	return strings.Contains(first, ".")
}
