package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"
	"github.com/alecthomas/kong"
	"golang.org/x/tools/go/packages"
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

type wardDepthCmd struct {
	wardCommonFlags
	Top   int    `name:"top" default:"20" help:"Maximum findings or spine roots to show."`
	Spine string `name:"spine" help:"Print narrative spine call tree for packages matching this path/substring (use '*' for all)."`
}

type wardTrunkCmd struct {
	wardCommonFlags
	Domain string `name:"domain" help:"Print cross-package business trunk trees for matching domain (e.g. channel, session, agent, ui_channels, '*' for all)."`
	Entry  string `name:"entry" help:"Print cross-package business trunk trees for entrypoints matching this substring (e.g. ChannelMessageSend, SessionSend)."`
	Top    int    `name:"top" default:"20" help:"Maximum offenders or matching entrypoints to show."`
	Depth  int    `name:"depth" default:"4" help:"Maximum cross-package call depth per trunk tree."`
}

type wardCLI struct {
	Guard     wardGuardCmd     `cmd:"" aliases:"check" help:"Run architecture and lint guard rules (default when no subcommand is given)."`
	All       wardAllCmd       `cmd:"" help:"Run guard, modernize, docs, and doctor in one pass."`
	Doctor    wardDoctorCmd    `cmd:"" help:"Report Go file hotspots and enforce ward.lock ratchet."`
	Depth     wardDepthCmd     `cmd:"" help:"Run Go semantic + graph-theory deep-module health analysis (two-sided Goldilocks bands)."`
	Trunk     wardTrunkCmd     `cmd:"" help:"Build business entrypoint Trunk Analysis Graph (cross-package main line, branches, callbacks, naming audit)."`
	Modernize wardModernizeCmd `cmd:"" help:"Run Go modernizer and deprecated API analyzers."`
	Docs      wardDocsCmd      `cmd:"" help:"Validate markdown links, anchors, AGENTS.md dirs, skill budgets, and legacy tokens."`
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
	"top":        true,
	"spine":      true,
	"domain":     true,
	"entry":      true,
	"depth":      true,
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
	case "rules":
		common = cli.Rules.wardCommonFlags
	case "graph":
		common = cli.Graph.wardCommonFlags
	case "depth":
		common = cli.Depth.wardCommonFlags
	case "trunk":
		common = cli.Trunk.wardCommonFlags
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
	case "rules":
		return runRulesCommand(cfg, common.JSON)
	case "graph":
		return runGraphCommand(common.Root, patterns, cfg, common.JSON)
	case "depth":
		return runDepthCommand(common.Root, patterns, cfg, common.JSON, cli.Depth.Top, cli.Depth.Spine)
	case "trunk":
		return runTrunkCommand(common.Root, patterns, cfg, common.JSON, cli.Trunk.Domain, cli.Trunk.Entry, cli.Trunk.Top, cli.Trunk.Depth)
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

// runAllCLI runs guard, modernize, docs, and doctor in a single ward process
// concurrently (eliminating 4x `go run ./cmd/ward` compilation + sequential latency).
func runAllCLI(root string, patterns []string, cfg GuardConfig, strict bool) int {
	var (
		wg            sync.WaitGroup
		guardReport   GuardReport
		guardErr      error
		modReport     *ModernizeReport
		modErr        error
		docsReport    DocsReport
		docsErr       error
		docReport     DoctorReport
		docErr        error
		docViolations []DoctorViolation
		docLockErr    error
	)

	// Run docs and doctor immediately while loading the shared go/packages graph once for guard + modernize.
	var outerWG sync.WaitGroup
	outerWG.Add(2)
	go func() { //ward:allow bare-go
		defer outerWG.Done()
		docsReport, docsErr = RunDocs(root)
	}()
	go func() { //ward:allow bare-go
		defer outerWG.Done()
		docReport, docErr = RunDoctor(root, patterns, cfg)
		if docErr == nil && strict {
			lock, err := LoadWardLock(root)
			if err != nil {
				docLockErr = err
				return
			}
			docViolations = CheckDoctorStrict(&docReport, cfg, lock)
		}
	}()

	absRoot, resolvedPatterns, pkgs, loadErr := LoadWardPackages(root, patterns)
	if loadErr != nil {
		guardErr = loadErr
		modErr = loadErr
	} else {
		wg.Add(2)
		go func() { //ward:allow bare-go
			defer wg.Done()
			guardReport, guardErr = RunGuardWithPackages(absRoot, resolvedPatterns, pkgs, cfg)
		}()
		go func() { //ward:allow bare-go
			defer wg.Done()
			modReport, modErr = RunModernizeWithPackages(absRoot, pkgs)
		}()
		wg.Wait()
	}
	outerWG.Wait()

	code := 0
	if guardErr != nil {
		fmt.Fprintf(os.Stderr, "ward guard error: %v\n", guardErr)
		code = 2
	} else {
		for _, v := range guardReport.Violations {
			fmt.Fprintln(os.Stderr, v.String())
		}
		fmt.Printf("ward guard: scanned %d packages, %d files, %d violations\n",
			guardReport.PackagesScanned, guardReport.FilesScanned, len(guardReport.Violations),
		)
		if len(guardReport.Violations) > 0 && code == 0 {
			code = 1
		}
	}

	if modErr != nil {
		fmt.Fprintf(os.Stderr, "ward modernize error: %v\n", modErr)
		code = 2
	} else if modReport != nil {
		for _, f := range modReport.Findings {
			fmt.Fprintln(os.Stderr, f.String())
		}
		fmt.Printf("ward modernize: scanned %d packages, %d files, %d analyzers, %d findings\n",
			modReport.PackagesScanned, modReport.FilesScanned, modReport.AnalyzersRun, len(modReport.Findings),
		)
		if len(modReport.Findings) > 0 && code == 0 {
			code = 1
		}
	}

	if docsErr != nil {
		fmt.Fprintf(os.Stderr, "ward docs error: %v\n", docsErr)
		code = 2
	} else {
		for _, f := range docsReport.Findings {
			fmt.Fprintln(os.Stderr, f.String())
		}
		fmt.Printf("ward docs: scanned %d markdown files, %d links, %d findings\n",
			docsReport.FilesScanned, docsReport.LinksChecked, len(docsReport.Findings),
		)
		if len(docsReport.Findings) > 0 && code == 0 {
			code = 1
		}
	}

	if docErr != nil {
		fmt.Fprintf(os.Stderr, "ward doctor error: %v\n", docErr)
		code = 2
	} else if docLockErr != nil {
		fmt.Fprintf(os.Stderr, "ward doctor --strict error: %v\n", docLockErr)
		code = 2
	} else {
		for _, v := range docViolations {
			fmt.Fprintf(os.Stderr, "[doctor-ratchet] %s: %s (lines=%d, allowed=%d)\n", v.Path, v.Message, v.Lines, v.Allowed)
		}
		fmt.Printf("ward doctor: %d Go files, %d total lines, %d hotspots (>%d lines), %d ratchet violations\n",
			docReport.TotalFiles, docReport.TotalLines, len(docReport.Hotspots), cfg.MaxFileLines, len(docViolations),
		)
		if len(docViolations) > 0 && code == 0 {
			code = 1
		}
	}
	return code
}

// GuardConfig holds configurable governance rules loaded from ward.toml (optional) merged with defaults.
type GuardConfig struct {
	ModulePrefix  string            `json:"modulePrefix"`
	BannedImports []string          `json:"bannedImports"`
	MaxFileLines  int               `json:"maxFileLines"`
	Budgets       BudgetConfig      `json:"budgets"`
	Layers        LayerConfig       `json:"layers"`
	PackageDocs   map[string]string `json:"packageDocs,omitempty"`
}

// BudgetConfig defines context-size budgets enforced by ward docs.
type BudgetConfig struct {
	AgentsMDMaxBytes    int `toml:"agents_md_max_bytes" json:"agentsMdMaxBytes"`
	SkillMDMaxBytes     int `toml:"skill_md_max_bytes" json:"skillMdMaxBytes"`
	SkillsTotalMaxBytes int `toml:"skills_total_max_bytes" json:"skillsTotalMaxBytes"`
}

// LayerConfig declares the repository's layer topology for introspection.
type LayerConfig struct {
	Ring0Kit  []string `toml:"ring0_kit" json:"ring0Kit,omitempty"`
	L0Pure    []string `toml:"l0_pure" json:"l0Pure,omitempty"`
	L1Domains []string `toml:"l1_domains" json:"l1Domains,omitempty"`
	L1Support []string `toml:"l1_support" json:"l1Support,omitempty"`
	L2Storage []string `toml:"l2_storage" json:"l2Storage,omitempty"`
	L3Server  []string `toml:"l3_server" json:"l3Server,omitempty"`
	L3Clients []string `toml:"l3_clients" json:"l3Clients,omitempty"`
}

type wardTomlFile struct {
	GoGuard *struct {
		ModulePrefix  string   `toml:"module_prefix"`
		BannedImports []string `toml:"banned_imports"`
		MaxFileLines  int      `toml:"max_file_lines"`
	} `toml:"go_guard"`
	Budgets     *BudgetConfig     `toml:"budgets"`
	Layers      *LayerConfig      `toml:"layers"`
	PackageDocs map[string]string `toml:"package_docs"`
}

// DefaultGuardConfig returns the VibeValley Go static governance defaults.
func DefaultGuardConfig() GuardConfig {
	return GuardConfig{
		ModulePrefix: "vibevalley.dev/vibevalley",
		BannedImports: []string{
			"gorm.io/gorm",
			"entgo.io/ent",
			"github.com/mattn/go-sqlite3",
			"github.com/gin-gonic/gin",
			"github.com/gofiber/fiber",
			"github.com/spf13/cobra",
			"github.com/spf13/viper",
			"go.uber.org/zap",
			"github.com/rs/zerolog",
			"github.com/aws/aws-sdk-go-v2",
			"github.com/jackc/pgx",
		},
		MaxFileLines: 1600,
		Budgets: BudgetConfig{
			AgentsMDMaxBytes:    5120,
			SkillMDMaxBytes:     5120,
			SkillsTotalMaxBytes: 25600,
		},
	}
}

// LoadGuardConfigStrict loads and validates <root>/ward.toml when present, returning an error if malformed.
func LoadGuardConfigStrict(root string) (GuardConfig, error) {
	cfg := DefaultGuardConfig()
	path := filepath.Join(root, "ward.toml")
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, fmt.Errorf("read %s: %w", path, err)
	}
	var parsed wardTomlFile
	if _, err := toml.Decode(string(raw), &parsed); err != nil {
		return cfg, fmt.Errorf("parse %s: %w", path, err)
	}
	if parsed.GoGuard != nil {
		g := parsed.GoGuard
		if g.ModulePrefix != "" {
			cfg.ModulePrefix = g.ModulePrefix
		}
		if len(g.BannedImports) > 0 {
			cfg.BannedImports = g.BannedImports
		}
		if g.MaxFileLines > 0 {
			cfg.MaxFileLines = g.MaxFileLines
		}
	}
	if parsed.Budgets != nil {
		if parsed.Budgets.AgentsMDMaxBytes > 0 {
			cfg.Budgets.AgentsMDMaxBytes = parsed.Budgets.AgentsMDMaxBytes
		}
		if parsed.Budgets.SkillMDMaxBytes > 0 {
			cfg.Budgets.SkillMDMaxBytes = parsed.Budgets.SkillMDMaxBytes
		}
		if parsed.Budgets.SkillsTotalMaxBytes > 0 {
			cfg.Budgets.SkillsTotalMaxBytes = parsed.Budgets.SkillsTotalMaxBytes
		}
	}
	if parsed.Layers != nil {
		cfg.Layers = *parsed.Layers
	}
	if len(parsed.PackageDocs) > 0 {
		cfg.PackageDocs = parsed.PackageDocs
	}
	return cfg, nil
}

// LoadGuardConfig merges optional [go_guard] overrides from <root>/ward.toml with DefaultGuardConfig.
func LoadGuardConfig(root string) GuardConfig {
	cfg, err := LoadGuardConfigStrict(root)
	if err != nil {
		return DefaultGuardConfig()
	}
	return cfg
}

// LoadWardPackages loads the Go package graph once using the superset packages.LoadMode
// required by both guard and modernize analyzers, eliminating duplicate type-checking
// when running `ward all`.
func LoadWardPackages(root string, patterns []string) (absRoot string, resolvedPatterns []string, pkgs []*packages.Package, err error) {
	if len(patterns) == 0 {
		patterns = []string{"./pkg/...", "./gui/...", "./internal/...", "./cmd/..."}
	}
	absRoot, err = filepath.Abs(root)
	if err != nil {
		return "", nil, nil, err
	}
	resolvedPatterns = filterExistingPatterns(absRoot, patterns)
	if len(resolvedPatterns) == 0 {
		return absRoot, resolvedPatterns, nil, nil
	}

	loadCfg := &packages.Config{
		Mode: packages.NeedName |
			packages.NeedFiles |
			packages.NeedCompiledGoFiles |
			packages.NeedImports |
			packages.NeedDeps |
			packages.NeedTypes |
			packages.NeedSyntax |
			packages.NeedTypesInfo |
			packages.NeedTypesSizes |
			packages.NeedModule,
		Dir: absRoot,
		Env: goPackagesEnv(absRoot),
	}
	pkgs, err = packages.Load(loadCfg, resolvedPatterns...)
	if err != nil {
		return absRoot, resolvedPatterns, nil, fmt.Errorf("packages.Load failed: %w", err)
	}
	return absRoot, resolvedPatterns, pkgs, nil
}

// resolveGoToolchainRoot runs `go env GOROOT` in absRoot with stale inherited
// GOROOT/GOTOOLDIR/go-env entries cleared so go.mod's toolchain is resolved cleanly.
func resolveGoToolchainRoot(absRoot string, cleanEnv []string) string {
	probeEnv := append(slices.Clone(cleanEnv), "GOENV=off")
	cmd := exec.Command("go", "env", "GOROOT")
	cmd.Dir = absRoot
	cmd.Env = probeEnv
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	goroot := strings.TrimSpace(string(out))
	if goroot == "" {
		return ""
	}
	binDir := filepath.Join(goroot, "bin")
	if st, serr := os.Stat(binDir); serr != nil || !st.IsDir() {
		return ""
	}
	return goroot
}

// normalizeGoToolchainEnv updates the CLI process environment so x/tools/go/packages
// invokes the exact toolchain resolved for root's go.mod.
func normalizeGoToolchainEnv(root string) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return
	}
	cleanEnv := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GOROOT=") ||
			strings.HasPrefix(kv, "GOTOOLDIR=") ||
			strings.HasPrefix(kv, "CGO_ENABLED=") {
			continue
		}
		cleanEnv = append(cleanEnv, kv)
	}
	cleanEnv = append(cleanEnv, "CGO_ENABLED=0")

	goroot := resolveGoToolchainRoot(absRoot, cleanEnv)
	if goroot == "" {
		return
	}
	binDir := filepath.Join(goroot, "bin")
	curPath := os.Getenv("PATH")
	prefix := binDir + string(os.PathListSeparator)
	if !strings.HasPrefix(curPath, prefix) && curPath != binDir {
		_ = os.Setenv("PATH", prefix+curPath)
	}
	_ = os.Setenv("GOROOT", goroot)
	_ = os.Unsetenv("GOTOOLDIR")
}

// goPackagesEnv constructs a clean environment for x/tools/go/packages.Load.
func goPackagesEnv(absRoot string) []string {
	base := make([]string, 0, len(os.Environ())+3)
	pathIdx := -1
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GOROOT=") ||
			strings.HasPrefix(kv, "GOTOOLDIR=") ||
			strings.HasPrefix(kv, "CGO_ENABLED=") {
			continue
		}
		if strings.HasPrefix(kv, "PATH=") {
			pathIdx = len(base)
		}
		base = append(base, kv)
	}
	base = append(base, "CGO_ENABLED=0")

	if goroot := resolveGoToolchainRoot(absRoot, base); goroot != "" {
		binDir := filepath.Join(goroot, "bin")
		if pathIdx >= 0 {
			oldPath := strings.TrimPrefix(base[pathIdx], "PATH=")
			base[pathIdx] = "PATH=" + binDir + string(os.PathListSeparator) + oldPath
		} else {
			base = append(base, "PATH="+binDir)
		}
		base = append(base, "GOROOT="+goroot)
	}
	return base
}

// RuleSpec describes one enforced ward rule for agent introspection (`ward rules --json`).
type RuleSpec struct {
	ID          string `json:"id"`
	Scope       string `json:"scope"`
	Description string `json:"description"`
}

// RulesReport is emitted by `ward rules --json`.
type RulesReport struct {
	Config GuardConfig `json:"config"`
	Rules  []RuleSpec  `json:"rules"`
}

// BuildRulesReport constructs the declarative rules catalog from cfg.
func BuildRulesReport(cfg GuardConfig) RulesReport {
	return RulesReport{
		Config: cfg,
		Rules: []RuleSpec{
			{ID: "zero-cgo", Scope: "all packages + transitive deps", Description: `Forbids import "C" and CgoFiles across direct and transitive dependencies.`},
			{ID: "banned-dep", Scope: "all packages", Description: "Forbids banned third-party dependencies listed in ward.toml."},
			{ID: "layer-dag", Scope: "pkg/, internal/", Description: "Enforces acyclic layer boundaries across pkg, L0 pure, L1 domains/support (env/rich/workspace), L2 store/store/client, and L3 server/clients."},
			{ID: "core-purity", Scope: "internal/protocol, internal/core", Description: "Forbids network/SQL/exec/file I/O, goroutines, and time.Now() in pure deterministic L0 packages."},
			{ID: "no-map-any", Scope: "internal/, pkg/", Description: "Forbids map[string]any / map[string]interface{} unless explicitly justified with //ward:allow map-any."},
			{ID: "no-bare-go", Scope: "internal/, pkg/", Description: "Requires pkg/core.TaskGroup.Go instead of bare go statements."},
			{ID: "no-bare-print", Scope: "internal/, pkg/ (non-CLI)", Description: "Requires structured slog via pkg/telemetry instead of fmt.Print*/log.Print*."},
			{ID: "no-unguarded-purego-register", Scope: "all packages (except pkg/nativeabi)", Description: "Forbids panicking purego.RegisterLibFunc calls outside pkg/nativeabi safe symbol probing."},
			{ID: "no-raw-myui-control", Scope: "gui/pages/*, gui/components/*", Description: "Routes form/input controls through gui/design to buffer UI code from mygo widget API changes."},
			{ID: "unknown-allow-tag", Scope: "all packages", Description: "Rejects unrecognized //ward:allow <tag> directives."},
			{ID: "doctor-ratchet", Scope: "ward doctor --strict", Description: "Enforces ward.lock high-water marks: existing hotspots cannot grow and new files cannot exceed max_file_lines."},
			{ID: "docs", Scope: "ward docs", Description: "Checks local Markdown links, #anchors, AGENTS.md directory accuracy, skill byte budgets, and legacy stack tokens."},
		},
	}
}

// GraphEdge represents a directed local package dependency.
type GraphEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// GraphReport is emitted by `ward graph --json`.
type GraphReport struct {
	Module string      `json:"module"`
	Nodes  []string    `json:"nodes"`
	Edges  []GraphEdge `json:"edges"`
}

// BuildGraphReport builds the local Go package import graph under root using `go list -json`.
func BuildGraphReport(root string, patterns []string, cfg GuardConfig) (GraphReport, error) {
	if len(patterns) == 0 {
		patterns = []string{"./pkg/...", "./gui/...", "./internal/...", "./cmd/..."}
	}
	args := append([]string{"list", "-json"}, patterns...)
	cmd := exec.Command("go", args...)
	cmd.Dir = root
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return GraphReport{}, fmt.Errorf("go list -json: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}

	type goListPkg struct {
		ImportPath string   `json:"ImportPath"`
		Imports    []string `json:"Imports"`
	}
	prefix := cfg.ModulePrefix
	nodeSet := make(map[string]struct{})
	var edges []GraphEdge

	dec := json.NewDecoder(&stdout)
	for {
		var p goListPkg
		if err := dec.Decode(&p); err != nil {
			if err == io.EOF {
				break
			}
			return GraphReport{}, fmt.Errorf("decode go list output: %w", err)
		}
		from := relPkg(p.ImportPath, prefix)
		if from == "" {
			continue
		}
		nodeSet[from] = struct{}{}
		for _, imp := range p.Imports {
			if prefix != "" && strings.HasPrefix(imp, prefix+"/") {
				to := relPkg(imp, prefix)
				nodeSet[to] = struct{}{}
				edges = append(edges, GraphEdge{From: from, To: to})
			}
		}
	}

	nodes := make([]string, 0, len(nodeSet))
	for n := range nodeSet {
		nodes = append(nodes, n)
	}
	slices.Sort(nodes)
	slices.SortFunc(edges, func(a, b GraphEdge) int {
		if a.From != b.From {
			return strings.Compare(a.From, b.From)
		}
		return strings.Compare(a.To, b.To)
	})
	return GraphReport{
		Module: prefix,
		Nodes:  nodes,
		Edges:  edges,
	}, nil
}

type wardPkgCmd struct {
	TerminalLib     pkgTerminalLibCmd     `cmd:"" name:"terminal-lib" help:"Resolve terminal native library metadata from mygo-plugin.json."`
	ChannelMeta     pkgChannelMetaCmd     `cmd:"" name:"channel-meta" help:"Resolve bundle name, bundle ID, and default version for a release channel."`
	NextAlpha       pkgNextAlphaCmd       `cmd:"" name:"next-alpha" help:"Compute the next alpha version from an existing release.json feed."`
	ReleaseManifest pkgReleaseManifestCmd `cmd:"" name:"release-manifest" help:"Validate a release zip and write release.json."`
}

type pkgTerminalLibCmd struct {
	Manifest string `name:"manifest" help:"Path to mygo-plugin.json."`
	Target   string `name:"target" help:"Target platform key (e.g. darwin-arm64)."`
}

func (c *pkgTerminalLibCmd) run() int {
	name, sha, dlURL, err := resolveTerminalLib(c.Manifest, c.Target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ward pkg terminal-lib: %v\n", err)
		return 1
	}
	fmt.Printf("%s %s %s\n", name, sha, dlURL)
	return 0
}

type pkgChannelMetaCmd struct {
	MygoJSON string `name:"mygo-json" default:"mygo.json" help:"Path to mygo.json."`
	Channel  string `name:"channel" default:"release" help:"Release channel (release|beta|alpha|dev)."`
}

func (c *pkgChannelMetaCmd) run() int {
	meta, err := resolveChannelMeta(c.MygoJSON, c.Channel)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ward pkg channel-meta: %v\n", err)
		return 1
	}
	fmt.Printf("%s %s %s\n", meta.BundleName, meta.BundleID, meta.DefaultVersion)
	return 0
}

type pkgNextAlphaCmd struct {
	Feed string `name:"feed" help:"Path to existing release.json."`
}

func (c *pkgNextAlphaCmd) run() int {
	fmt.Println(computeNextAlphaVersion(c.Feed))
	return 0
}

type pkgReleaseManifestCmd struct {
	Out     string `name:"out" help:"Output directory containing the zip and destination release.json."`
	Version string `name:"version" help:"Release version."`
	Arch    string `name:"arch" help:"Target architecture (e.g. arm64)."`
	Zip     string `name:"zip" help:"Zip file basename inside --out."`
	Page    string `name:"page" help:"Optional release page URL."`
}

func (c *pkgReleaseManifestCmd) run() int {
	if err := writeReleaseManifest(c.Out, c.Version, c.Arch, c.Zip, c.Page); err != nil {
		fmt.Fprintf(os.Stderr, "ward pkg release-manifest: %v\n", err)
		return 1
	}
	return 0
}

type mygoPluginManifest struct {
	Libraries []struct {
		Files map[string]struct {
			Name   string `json:"name"`
			SHA256 string `json:"sha256"`
			URL    string `json:"url"`
		} `json:"files"`
	} `json:"libraries"`
}

func resolveTerminalLib(manifestPath, target string) (name, sha256Hex, dlURL string, err error) {
	if strings.TrimSpace(manifestPath) == "" || strings.TrimSpace(target) == "" {
		return "", "", "", errors.New("-manifest and -target are required")
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return "", "", "", err
	}
	var m mygoPluginManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", "", "", err
	}
	if len(m.Libraries) == 0 {
		return "", "", "", fmt.Errorf("no libraries in %s", manifestPath)
	}
	entry, ok := m.Libraries[0].Files[target]
	if !ok || entry.Name == "" || entry.SHA256 == "" || entry.URL == "" {
		return "", "", "", fmt.Errorf("target %q not found in %s", target, manifestPath)
	}
	return entry.Name, entry.SHA256, entry.URL, nil
}

type pkgChannelMeta struct {
	BundleName     string
	BundleID       string
	DefaultVersion string
}

func resolveChannelMeta(mygoJSONPath, channel string) (pkgChannelMeta, error) {
	base := "0.9.0"
	if raw, err := os.ReadFile(mygoJSONPath); err == nil {
		var cfg struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(raw, &cfg) == nil && strings.TrimSpace(cfg.Version) != "" {
			base = strings.TrimSpace(cfg.Version)
		}
	}
	switch channel {
	case "release":
		return pkgChannelMeta{BundleName: "VibeValley", BundleID: "dev.vibevalley.app", DefaultVersion: base}, nil
	case "beta":
		return pkgChannelMeta{BundleName: "VibeValley-Beta", BundleID: "dev.vibevalley.app.beta", DefaultVersion: base + "-beta.1"}, nil
	case "alpha":
		return pkgChannelMeta{BundleName: "VibeValley-Alpha", BundleID: "dev.vibevalley.app.alpha", DefaultVersion: "0.0.1-alpha.1"}, nil
	case "dev":
		return pkgChannelMeta{BundleName: "VibeValley-Dev", BundleID: "dev.vibevalley.app.dev", DefaultVersion: "0.0.0"}, nil
	default:
		return pkgChannelMeta{}, fmt.Errorf("unsupported channel %q (expected release, beta, alpha, or dev)", channel)
	}
}

var alphaVersionRe = regexp.MustCompile(`^(.+-alpha\.)(\d+)$`)

func computeNextAlphaVersion(feedPath string) string {
	const defaultAlpha = "0.0.1-alpha.1"
	if strings.TrimSpace(feedPath) == "" {
		return defaultAlpha
	}
	raw, err := os.ReadFile(feedPath)
	if err != nil {
		return defaultAlpha
	}
	var doc struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return defaultAlpha
	}
	m := alphaVersionRe.FindStringSubmatch(strings.TrimSpace(doc.Version))
	if len(m) != 3 {
		return defaultAlpha
	}
	n, err := strconv.Atoi(m[2])
	if err != nil {
		return defaultAlpha
	}
	return fmt.Sprintf("%s%d", m[1], n+1)
}

type pkgReleaseBuild struct {
	Arch   string `json:"arch"`
	File   string `json:"file"`
	Size   int64  `json:"size"`
	SHA512 string `json:"sha512"`
}

type pkgReleaseManifest struct {
	Version string            `json:"version"`
	Notes   []string          `json:"notes"`
	Page    string            `json:"page"`
	Builds  []pkgReleaseBuild `json:"builds"`
}

func validateReleaseZip(zipPath string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("open release zip: %w", err)
	}
	defer r.Close()

	var rootApp string
	for _, f := range r.File {
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("release archive contains symbolic link %q (rejected by self-updater)", f.Name)
		}
		name := f.Name
		if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, "\x00") {
			return fmt.Errorf("release archive contains unsafe path %q", name)
		}
		parts := strings.Split(name, "/")
		if slices.Contains(parts, "..") {
			return fmt.Errorf("release archive contains path traversal %q", name)
		}
		top := parts[0]
		if top == "__MACOSX" {
			continue
		}
		if !strings.HasSuffix(top, ".app") {
			return fmt.Errorf("release archive contains path %q outside its .app bundle", name)
		}
		if rootApp == "" {
			rootApp = top
		} else if rootApp != top {
			return fmt.Errorf("release archive contains multiple top-level bundles (%q, %q)", rootApp, top)
		}
	}
	if rootApp == "" {
		return errors.New("release archive contains no .app bundle")
	}
	return nil
}

func writeReleaseManifest(outDir, version, arch, zipName, page string) error {
	if strings.TrimSpace(outDir) == "" || strings.TrimSpace(version) == "" || strings.TrimSpace(arch) == "" || strings.TrimSpace(zipName) == "" {
		return errors.New("-out, -version, -arch, and -zip are required")
	}
	zipPath := filepath.Join(outDir, zipName)
	if err := validateReleaseZip(zipPath); err != nil {
		return err
	}
	f, err := os.Open(zipPath)
	if err != nil {
		return err
	}
	defer f.Close()

	h := sha512.New()
	size, err := io.Copy(h, f)
	if err != nil {
		return err
	}
	shaHex := hex.EncodeToString(h.Sum(nil))

	notes := []string{}
	if out, err := exec.Command("git", "log", "-20", "--format=%s").Output(); err == nil {
		for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				notes = append(notes, trimmed)
			}
		}
	}

	manifest := pkgReleaseManifest{
		Version: version,
		Notes:   notes,
		Page:    page,
		Builds: []pkgReleaseBuild{
			{
				Arch:   arch,
				File:   zipName,
				Size:   size,
				SHA512: shaHex,
			},
		},
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	tmpPath := filepath.Join(outDir, "release.json.tmp")
	finalPath := filepath.Join(outDir, "release.json")
	if err := os.WriteFile(tmpPath, encoded, 0o644); err != nil {
		return err
	}
	return os.Rename(tmpPath, finalPath)
}
