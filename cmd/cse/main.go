package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/alecthomas/kong"

	"vibevalley.dev/vibevalley/pkg/cse"
)

type cseCommonFlags struct {
	Root     string   `name:"root" default:"." help:"Repository root directory."`
	JSON     bool     `name:"json" help:"Output JSON report."`
	Pkg      string   `name:"pkg" help:"Comma-separated Go package patterns (default: ./pkg/...,./gui/...,./internal/...,./cmd/...)."`
	Patterns []string `arg:"" optional:"" help:"Additional Go package patterns."`
}

func (f cseCommonFlags) resolvedPatterns() []string {
	var patterns []string
	if f.Pkg != "" {
		for p := range strings.SplitSeq(f.Pkg, ",") {
			if trimmed := strings.TrimSpace(p); trimmed != "" {
				patterns = append(patterns, trimmed)
			}
		}
	}
	return append(patterns, f.Patterns...)
}

type cseGuardCmd struct{ cseCommonFlags }

type cseAllCmd struct {
	cseCommonFlags
	Strict bool `name:"strict" help:"Enforce cse.lock multi-dimensional anti-entropy ratchets."`
}

type cseDoctorCmd struct {
	cseCommonFlags
	Strict    bool `name:"strict" help:"Enforce cse.lock high-water-mark ratchets."`
	WriteLock bool `name:"write-lock" help:"Write current 7-dimension high-water marks to cse.lock."`
}

type cseMetricsCmd struct {
	cseCommonFlags
	Top int `name:"top" default:"10" help:"Number of top hotspots per dimension to display."`
}

type cseModernizeCmd struct{ cseCommonFlags }
type cseDocsCmd struct{ cseCommonFlags }
type cseRulesCmd struct{ cseCommonFlags }
type cseGraphCmd struct{ cseCommonFlags }

type cseCLI struct {
	Guard     cseGuardCmd     `cmd:"" help:"Run topology, lexicon, runtime, and MyGo guard rules (default subcommand)."`
	All       cseAllCmd       `cmd:"" help:"Run guard, modernize, docs, and 7-dimension doctor ratchets concurrently."`
	Doctor    cseDoctorCmd    `cmd:"" help:"Evaluate 7-dimension metrics and enforce or write cse.lock ratchets."`
	Metrics   cseMetricsCmd   `cmd:"" help:"Print the 7-dimension anti-entropy health dashboard."`
	Modernize cseModernizeCmd `cmd:"" help:"Run Go 1.27 modernizer, build-tagged syntax, and deprecated API analyzers."`
	Docs      cseDocsCmd      `cmd:"" help:"Validate Markdown links, anchors, AGENTS.md dirs, budgets, orphans, and [package_docs]."`
	Rules     cseRulesCmd     `cmd:"" help:"List all self-examination rules and valid //cse:allow tags."`
	Graph     cseGraphCmd     `cmd:"" help:"Print local package dependency graph, coupling, blast radius, and subsystem cycles."`
	Pkg       csePkgCmd       `cmd:"" help:"Release packaging and .app archive validation subcommands."`
}

func defaultArgs(args []string) []string {
	if len(args) == 0 {
		return []string{"guard"}
	}
	if strings.HasPrefix(args[0], "-") && args[0] != "-h" && args[0] != "--help" {
		return append([]string{"guard"}, args...)
	}
	return args
}

func main() {
	os.Exit(runCLI(os.Args[1:]))
}

func runCLI(args []string) int {
	var cli cseCLI
	exited := false
	exitCode := 0

	parser, err := kong.New(&cli,
		kong.Name("cse"),
		kong.Description("VibeValley Code Self-Examination (CSE): 7-dimension anti-entropy static governance and metric ratchet."),
		kong.Writers(os.Stdout, os.Stderr),
		kong.Exit(func(code int) {
			exited = true
			exitCode = code
		}),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cse cli error: %v\n", err)
		return 2
	}

	kctx, parseErr := parser.Parse(defaultArgs(args))
	if exited {
		return exitCode
	}
	if parseErr != nil {
		fmt.Fprintf(os.Stderr, "cse: %v\n", parseErr)
		return 2
	}

	cmdPath := normalizeCommandName(kctx.Command())
	if code, handled := dispatchPkgSubcommand(cmdPath, &cli.Pkg); handled {
		return code
	}

	common, ok := extractCommonFlags(cmdPath, &cli)
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown cse subcommand %q\n", cmdPath)
		return 2
	}

	if cmdPath != "docs" && cmdPath != "rules" {
		cse.NormalizeGoToolchainEnv(common.Root)
	}
	cfg, cfgErr := cse.LoadConfigStrict(common.Root, VibeValleyDefaultConfig())
	if cfgErr != nil {
		fmt.Fprintf(os.Stderr, "cse %s config error: %v\n", cmdPath, cfgErr)
		return 2
	}
	reg := BuildVibeValleyRegistry()
	patterns := common.resolvedPatterns()

	return dispatchGovernanceCommand(cmdPath, &cli, common, patterns, cfg, reg)
}

func dispatchPkgSubcommand(cmdPath string, pkgCmd *csePkgCmd) (int, bool) {
	switch cmdPath {
	case "pkg terminal-lib":
		return pkgCmd.TerminalLib.run(), true
	case "pkg channel-meta":
		return pkgCmd.ChannelMeta.run(), true
	case "pkg next-alpha":
		return pkgCmd.NextAlpha.run(), true
	case "pkg release-manifest":
		return pkgCmd.ReleaseManifest.run(), true
	default:
		return 0, false
	}
}

func extractCommonFlags(cmdPath string, cli *cseCLI) (cseCommonFlags, bool) {
	switch cmdPath {
	case "guard":
		return cli.Guard.cseCommonFlags, true
	case "all":
		return cli.All.cseCommonFlags, true
	case "doctor":
		return cli.Doctor.cseCommonFlags, true
	case "metrics":
		return cli.Metrics.cseCommonFlags, true
	case "modernize":
		return cli.Modernize.cseCommonFlags, true
	case "docs":
		return cli.Docs.cseCommonFlags, true
	case "rules":
		return cli.Rules.cseCommonFlags, true
	case "graph":
		return cli.Graph.cseCommonFlags, true
	default:
		return cseCommonFlags{}, false
	}
}

func dispatchGovernanceCommand(
	cmdPath string,
	cli *cseCLI,
	common cseCommonFlags,
	patterns []string,
	cfg cse.Config,
	reg *cse.Registry,
) int {
	switch cmdPath {
	case "all":
		return RunAllCLI(common.Root, patterns, cfg, reg, cli.All.Strict)
	case "guard":
		return runGuardCmd(common.Root, patterns, cfg, reg, common.JSON)
	case "doctor":
		return runDoctorCmd(common.Root, patterns, cfg, common.JSON, cli.Doctor.Strict, cli.Doctor.WriteLock)
	case "metrics":
		return runMetricsCmd(common.Root, patterns, cfg, common.JSON, cli.Metrics.Top)
	case "modernize":
		return runModernizeCmd(common.Root, patterns, cfg, common.JSON)
	case "docs":
		return runDocsCmd(common.Root, cfg, common.JSON)
	case "rules":
		return runRulesCmd(cfg, reg, common.JSON)
	case "graph":
		return runGraphCmd(common.Root, patterns, cfg, common.JSON)
	default:
		fmt.Fprintf(os.Stderr, "unknown cse subcommand %q\n", cmdPath)
		return 2
	}
}

func normalizeCommandName(sig string) string {
	var out []string
	for f := range strings.FieldsSeq(sig) {
		if strings.HasPrefix(f, "<") {
			break
		}
		out = append(out, f)
	}
	return strings.Join(out, " ")
}

func writeJSONStdout(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func runGuardCmd(root string, patterns []string, cfg cse.Config, reg *cse.Registry, asJSON bool) int {
	report, err := RunGuard(root, patterns, cfg, reg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cse guard error: %v\n", err)
		return 2
	}
	if asJSON {
		writeJSONStdout(report)
	} else {
		for _, v := range report.Violations {
			fmt.Fprintln(os.Stderr, v.String())
		}
		fmt.Printf("cse guard: scanned %d packages, %d files, %d violations\n",
			report.PackagesScanned, report.FilesScanned, len(report.Violations))
	}
	if len(report.Violations) > 0 {
		return 1
	}
	return 0
}

func runDoctorCmd(root string, patterns []string, cfg cse.Config, asJSON, strict, writeLock bool) int {
	metrics, err := ComputeFullMetrics(root, patterns, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cse doctor error: %v\n", err)
		return 2
	}
	if writeLock {
		lock := cse.BuildLockFromMetrics(cfg, metrics)
		if err := cse.WriteLock(root, lock); err != nil {
			fmt.Fprintf(os.Stderr, "cse doctor --write-lock error: %v\n", err)
			return 2
		}
		fmt.Printf("cse doctor: wrote cse.lock (%d ratchet namespaces)\n", len(lock.Ratchets))
		return 0
	}
	if strict {
		lock, err := cse.LoadLock(root)
		if err != nil {
			fmt.Fprintf(os.Stderr, "cse doctor --strict error: %v\n", err)
			return 2
		}
		cse.CheckRatchet(cfg, &metrics, lock)
	}
	if asJSON {
		writeJSONStdout(metrics)
	} else {
		for _, v := range metrics.Violations {
			fmt.Fprintln(os.Stderr, v.String())
		}
		fmt.Printf("cse doctor: %d Go files (%d lines), %d files >%dL, %d funcs >CC%d, %d pkgs >Ce%d, %d ratchet violations\n",
			metrics.TotalFiles, metrics.TotalLines,
			len(metrics.OversizedFiles), cfg.Thresholds.MaxFileLines,
			len(metrics.ComplexFuncs), cfg.Thresholds.MaxFuncCC,
			len(metrics.HighFanOut), cfg.Thresholds.MaxPkgFanOut,
			len(metrics.Violations),
		)
	}
	if strict && len(metrics.Violations) > 0 {
		return 1
	}
	return 0
}

func runMetricsCmd(root string, patterns []string, cfg cse.Config, asJSON bool, topN int) int {
	metrics, err := ComputeFullMetrics(root, patterns, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cse metrics error: %v\n", err)
		return 2
	}
	if asJSON {
		writeJSONStdout(metrics)
	} else {
		WriteMetricsDashboard(os.Stdout, metrics, topN)
	}
	return 0
}

func runModernizeCmd(root string, patterns []string, cfg cse.Config, asJSON bool) int {
	snap, err := cse.LoadSnapshot(root, patterns, cfg, cse.LoadOptions{
		NeedPackages: true,
		NeedDiskGo:   true,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "cse modernize error: %v\n", err)
		return 2
	}
	report, err := cse.RunModernize(snap)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cse modernize error: %v\n", err)
		return 2
	}
	if asJSON {
		writeJSONStdout(report)
	} else {
		for _, f := range report.Findings {
			fmt.Fprintln(os.Stderr, f.String())
		}
		fmt.Printf("cse modernize: scanned %d packages, %d files, %d analyzers, %d findings\n",
			report.PackagesScanned, report.FilesScanned, report.AnalyzersRun, len(report.Findings))
	}
	if len(report.Findings) > 0 {
		return 1
	}
	return 0
}

func runDocsCmd(root string, cfg cse.Config, asJSON bool) int {
	report, err := cse.RunDocs(root, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cse docs error: %v\n", err)
		return 2
	}
	if asJSON {
		writeJSONStdout(report)
	} else {
		for _, f := range report.Findings {
			fmt.Fprintln(os.Stderr, f.String())
		}
		for _, w := range report.Warnings {
			fmt.Fprintf(os.Stderr, "warn: %s\n", w.String())
		}
		fmt.Printf("cse docs: scanned %d markdown files, %d links, %d findings (%d L3 budget ratchets)\n",
			report.FilesScanned, report.LinksChecked, len(report.Findings), len(report.OversizedDocs))
	}
	if len(report.Findings) > 0 {
		return 1
	}
	return 0
}

func runRulesCmd(cfg cse.Config, reg *cse.Registry, asJSON bool) int {
	report := reg.BuildReport(cfg)
	if asJSON {
		writeJSONStdout(report)
		return 0
	}
	for _, r := range report.Rules {
		fmt.Printf("%-30s %-11s %-32s %s\n", r.ID, "["+string(r.Dimension)+"]", r.Scope, r.Description)
	}
	return 0
}

func runGraphCmd(root string, patterns []string, cfg cse.Config, asJSON bool) int {
	graph, err := cse.BuildDepGraphFast(root, patterns, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cse graph error: %v\n", err)
		return 2
	}
	if asJSON {
		writeJSONStdout(graph)
		return 0
	}
	fmt.Printf("cse graph: %d packages, %d local edges, %d subsystem cycles\n",
		len(graph.Nodes), len(graph.Edges), len(graph.SubsystemCycles))
	for _, e := range graph.Edges {
		fmt.Printf("  %s -> %s\n", e.From, e.To)
	}
	return 0
}
