package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/alecthomas/kong"
)

type wardCommonFlags struct {
	Root     string   `name:"root" default:"." help:"Repository root directory."`
	JSON     bool     `name:"json" help:"Output JSON report."`
	Pkg      string   `name:"pkg" help:"Comma-separated Go package patterns (default: ./pkg/...,./gui/...,./internal/...,./cmd/...)."`
	Patterns []string `arg:"" optional:"" help:"Additional Go package patterns."`
}

func (f wardCommonFlags) resolvedPatterns() []string {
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

type wardGuardCmd struct {
	wardCommonFlags
}

type wardAllCmd struct {
	wardCommonFlags
	Strict bool `name:"strict" help:"Doctor: enforce ward.lock high-water mark ratchet."`
}

type wardDoctorCmd struct {
	wardCommonFlags
	Strict    bool `name:"strict" help:"Enforce ward.lock high-water mark ratchet."`
	WriteLock bool `name:"write-lock" help:"Write current hotspot high-water marks to ward.lock."`
}

type wardModernizeCmd struct {
	wardCommonFlags
}

type wardDocsCmd struct {
	wardCommonFlags
}

type wardRulesCmd struct {
	wardCommonFlags
}

type wardGraphCmd struct {
	wardCommonFlags
}

type wardWireCmd struct {
	wardCommonFlags
	WriteLock bool `name:"write-lock" help:"Write current /api/v1 wire schema snapshot to internal/protocol/v1_wire.lock."`
}

type wardCLI struct {
	Guard     wardGuardCmd     `cmd:"" aliases:"check" help:"Run architecture and lint guard rules (default when no subcommand is given)."`
	All       wardAllCmd       `cmd:"" help:"Run guard, modernize, docs, and doctor in one pass."`
	Doctor    wardDoctorCmd    `cmd:"" help:"Report Go file hotspots and enforce ward.lock ratchet."`
	Modernize wardModernizeCmd `cmd:"" help:"Run Go modernizer and deprecated API analyzers."`
	Docs      wardDocsCmd      `cmd:"" help:"Validate markdown links, anchors, AGENTS.md dirs, skill budgets, and legacy tokens."`
	Wire      wardWireCmd      `cmd:"" help:"Check or snapshot external /api/v1 wire schema compatibility."`
	Rules     wardRulesCmd     `cmd:"" help:"List all guard rules."`
	Graph     wardGraphCmd     `cmd:"" help:"Print local package dependency graph."`
	Pkg       wardPkgCmd       `cmd:"" help:"Packaging and release helper subcommands."`
}

var wardLegacyFlags = map[string]bool{
	"root":       true,
	"json":       true,
	"pkg":        true,
	"strict":     true,
	"write-lock": true,
	"manifest":   true,
	"target":     true,
	"mygo-json":  true,
	"channel":    true,
	"feed":       true,
	"out":        true,
	"version":    true,
	"arch":       true,
	"zip":        true,
	"page":       true,
	"help":       true,
}

func normalizeWardArgs(args []string) []string {
	norm := make([]string, 0, len(args)+1)
	stopFlags := false
	for _, arg := range args {
		if stopFlags {
			norm = append(norm, arg)
			continue
		}
		if arg == "--" {
			stopFlags = true
			norm = append(norm, arg)
			continue
		}
		if strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && len(arg) > 2 {
			name, rest, hasEq := strings.Cut(arg[1:], "=")
			if wardLegacyFlags[name] {
				if hasEq {
					norm = append(norm, "--"+name+"="+rest)
				} else {
					norm = append(norm, "--"+name)
				}
				continue
			}
		}
		norm = append(norm, arg)
	}
	if len(norm) == 0 {
		return []string{"guard"}
	}
	if strings.HasPrefix(norm[0], "-") && norm[0] != "-h" && norm[0] != "--help" {
		return append([]string{"guard"}, norm...)
	}
	return norm
}

func main() {
	os.Exit(runCLI(os.Args[1:]))
}

func runCLI(args []string) int {
	var cli wardCLI
	exited := false
	exitCode := 0

	parser, err := kong.New(&cli,
		kong.Name("ward"),
		kong.Description("VibeValley architecture guard, doctor, modernizer, docs validator, and packaging helper."),
		kong.Writers(os.Stdout, os.Stderr),
		kong.Exit(func(code int) {
			exited = true
			exitCode = code
		}),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ward cli error: %v\n", err)
		return 2
	}

	norm := normalizeWardArgs(args)
	kctx, parseErr := parser.Parse(norm)
	if exited {
		return exitCode
	}
	if parseErr != nil {
		fmt.Fprintf(os.Stderr, "ward: %v\n", parseErr)
		return 2
	}

	cmdPath := normalizeWardCommand(kctx.Command())
	switch cmdPath {
	case "pkg terminal-lib":
		return cli.Pkg.TerminalLib.run()
	case "pkg channel-meta":
		return cli.Pkg.ChannelMeta.run()
	case "pkg next-alpha":
		return cli.Pkg.NextAlpha.run()
	case "pkg release-manifest":
		return cli.Pkg.ReleaseManifest.run()
	}

	invoked := cmdPath
	if cmdPath == "guard" && len(norm) > 0 && norm[0] == "check" {
		invoked = "check"
	}

	var common wardCommonFlags
	switch cmdPath {
	case "guard":
		common = cli.Guard.wardCommonFlags
	case "all":
		common = cli.All.wardCommonFlags
	case "doctor":
		common = cli.Doctor.wardCommonFlags
	case "modernize":
		common = cli.Modernize.wardCommonFlags
	case "docs":
		common = cli.Docs.wardCommonFlags
	case "wire":
		common = cli.Wire.wardCommonFlags
	case "rules":
		common = cli.Rules.wardCommonFlags
	case "graph":
		common = cli.Graph.wardCommonFlags
	default:
		fmt.Fprintf(os.Stderr, "unknown ward subcommand %q\n", cmdPath)
		return 2
	}

	patterns := common.resolvedPatterns()
	if cmdPath != "docs" && cmdPath != "doctor" {
		normalizeGoToolchainEnv(common.Root)
	}
	cfg, cfgErr := LoadGuardConfigStrict(common.Root)
	if cfgErr != nil {
		fmt.Fprintf(os.Stderr, "ward %s config error: %v\n", invoked, cfgErr)
		return 2
	}

	switch cmdPath {
	case "all":
		return runAllCLI(common.Root, patterns, cfg, cli.All.Strict)
	case "guard":
		return runGuardCommand(invoked, common.Root, patterns, cfg, common.JSON)
	case "doctor":
		return runDoctorCommand(common.Root, patterns, cfg, common.JSON, cli.Doctor.Strict, cli.Doctor.WriteLock)
	case "modernize":
		return runModernizeCommand(common.Root, patterns, common.JSON)
	case "docs":
		return runDocsCommand(common.Root, common.JSON)
	case "wire":
		return runWireCommand(common.Root, patterns, cfg, common.JSON, cli.Wire.WriteLock)
	case "rules":
		return runRulesCommand(cfg, common.JSON)
	case "graph":
		return runGraphCommand(common.Root, patterns, cfg, common.JSON)
	default:
		fmt.Fprintf(os.Stderr, "unknown ward subcommand %q\n", cmdPath)
		return 2
	}
}

func normalizeWardCommand(sig string) string {
	fields := strings.Fields(sig)
	out := make([]string, 0, len(fields))
	for _, f := range fields {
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

func runGuardCommand(cmd, root string, patterns []string, cfg GuardConfig, asJSON bool) int {
	report, err := RunGuard(root, patterns, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ward %s error: %v\n", cmd, err)
		return 2
	}
	if asJSON {
		writeJSONStdout(report)
	} else {
		for _, v := range report.Violations {
			fmt.Fprintln(os.Stderr, v.String())
		}
		fmt.Printf("ward %s: scanned %d packages, %d files, %d violations\n",
			cmd, report.PackagesScanned, report.FilesScanned, len(report.Violations),
		)
	}
	if len(report.Violations) > 0 {
		return 1
	}
	return 0
}

func runDoctorCommand(root string, patterns []string, cfg GuardConfig, asJSON, strict, writeLock bool) int {
	report, err := RunDoctor(root, patterns, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ward doctor error: %v\n", err)
		return 2
	}
	if writeLock {
		if err := WriteWardLock(root, cfg, report); err != nil {
			fmt.Fprintf(os.Stderr, "ward doctor --write-lock error: %v\n", err)
			return 2
		}
		fmt.Printf("ward doctor: wrote ward.lock (%d hotspots, max %d lines)\n", len(report.Hotspots), cfg.MaxFileLines)
		return 0
	}
	var violations []DoctorViolation
	if strict {
		lock, err := LoadWardLock(root)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ward doctor --strict error: %v\n", err)
			return 2
		}
		violations = CheckDoctorStrict(&report, cfg, lock)
	}
	if asJSON {
		writeJSONStdout(report)
	} else {
		for _, v := range violations {
			fmt.Fprintln(os.Stderr, v.String())
		}
		fmt.Printf("ward doctor: %d Go files, %d total lines, %d hotspots (>%d lines), %d ratchet violations\n",
			report.TotalFiles, report.TotalLines, len(report.Hotspots), cfg.MaxFileLines, len(violations),
		)
		if !strict {
			for _, h := range report.Hotspots {
				fmt.Printf("  hotspot: %s (%d lines)\n", h.Path, h.Lines)
			}
		}
	}
	if strict && len(violations) > 0 {
		return 1
	}
	return 0
}

func runModernizeCommand(root string, patterns []string, asJSON bool) int {
	report, err := RunModernize(root, patterns)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ward modernize error: %v\n", err)
		return 2
	}
	if asJSON {
		writeJSONStdout(report)
	} else {
		for _, f := range report.Findings {
			fmt.Fprintln(os.Stderr, f.String())
		}
		fmt.Printf("ward modernize: scanned %d packages, %d files, %d analyzers, %d findings\n",
			report.PackagesScanned, report.FilesScanned, report.AnalyzersRun, len(report.Findings),
		)
	}
	if len(report.Findings) > 0 {
		return 1
	}
	return 0
}

func runDocsCommand(root string, asJSON bool) int {
	report, err := RunDocs(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ward docs error: %v\n", err)
		return 2
	}
	if asJSON {
		writeJSONStdout(report)
	} else {
		for _, f := range report.Findings {
			fmt.Fprintln(os.Stderr, f.String())
		}
		fmt.Printf("ward docs: scanned %d markdown files, %d links, %d findings\n",
			report.FilesScanned, report.LinksChecked, len(report.Findings),
		)
	}
	if len(report.Findings) > 0 {
		return 1
	}
	return 0
}

func runRulesCommand(cfg GuardConfig, asJSON bool) int {
	report := BuildRulesReport(cfg)
	if asJSON {
		writeJSONStdout(report)
	} else {
		for _, r := range report.Rules {
			fmt.Printf("%-18s %-30s %s\n", r.ID, r.Scope, r.Description)
		}
	}
	return 0
}

func runGraphCommand(root string, patterns []string, cfg GuardConfig, asJSON bool) int {
	report, err := BuildGraphReport(root, patterns, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ward graph error: %v\n", err)
		return 2
	}
	if asJSON {
		writeJSONStdout(report)
	} else {
		fmt.Printf("ward graph: %d packages, %d local edges\n", len(report.Nodes), len(report.Edges))
		for _, e := range report.Edges {
			fmt.Printf("  %s -> %s\n", e.From, e.To)
		}
	}
	return 0
}
