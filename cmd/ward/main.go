package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
)

func main() {
	os.Exit(runCLI(os.Args[1:]))
}

func runCLI(args []string) int {
	if len(args) > 0 && args[0] == "pkg" {
		return runPkgCLI(args[1:])
	}

	cmd := "guard"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd = args[0]
		args = args[1:]
	}

	fs := flag.NewFlagSet("ward "+cmd, flag.ContinueOnError)
	root := fs.String("root", ".", "repository root directory")
	asJSON := fs.Bool("json", false, "output JSON report")
	pkgFlag := fs.String("pkg", "", "comma-separated Go package patterns (default: ./pkg/...,./kit/...,./gui/...,./internal/...,./cmd/...)")
	strictFlag := fs.Bool("strict", false, "doctor: enforce ward.lock high-water mark ratchet")
	writeLockFlag := fs.Bool("write-lock", false, "doctor: write current hotspot high-water marks to ward.lock")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	var patterns []string
	if *pkgFlag != "" {
		for p := range strings.SplitSeq(*pkgFlag, ",") {
			if trimmed := strings.TrimSpace(p); trimmed != "" {
				patterns = append(patterns, trimmed)
			}
		}
	}
	patterns = append(patterns, fs.Args()...)

	if cmd != "docs" && cmd != "doctor" {
		normalizeGoToolchainEnv(*root)
	}
	cfg, cfgErr := LoadGuardConfigStrict(*root)
	if cfgErr != nil {
		fmt.Fprintf(os.Stderr, "ward %s config error: %v\n", cmd, cfgErr)
		return 2
	}

	switch cmd {
	case "all":
		return runAllCLI(*root, patterns, cfg, *strictFlag)

	case "guard", "check":
		report, err := RunGuard(*root, patterns, cfg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ward %s error: %v\n", cmd, err)
			return 2
		}
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(report)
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

	case "doctor":
		report, err := RunDoctor(*root, patterns, cfg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ward doctor error: %v\n", err)
			return 2
		}
		if *writeLockFlag {
			if err := WriteWardLock(*root, cfg, report); err != nil {
				fmt.Fprintf(os.Stderr, "ward doctor --write-lock error: %v\n", err)
				return 2
			}
			fmt.Printf("ward doctor: wrote ward.lock (%d hotspots, max %d lines)\n", len(report.Hotspots), cfg.MaxFileLines)
			return 0
		}
		var violations []DoctorViolation
		if *strictFlag {
			lock, err := LoadWardLock(*root)
			if err != nil {
				fmt.Fprintf(os.Stderr, "ward doctor --strict error: %v\n", err)
				return 2
			}
			violations = CheckDoctorStrict(&report, cfg, lock)
		}
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(report)
		} else {
			for _, v := range violations {
				fmt.Fprintln(os.Stderr, v.String())
			}
			fmt.Printf("ward doctor: %d Go files, %d total lines, %d hotspots (>%d lines), %d ratchet violations\n",
				report.TotalFiles, report.TotalLines, len(report.Hotspots), cfg.MaxFileLines, len(violations),
			)
			if !*strictFlag {
				for _, h := range report.Hotspots {
					fmt.Printf("  hotspot: %s (%d lines)\n", h.Path, h.Lines)
				}
			}
		}
		if *strictFlag && len(violations) > 0 {
			return 1
		}
		return 0

	case "modernize":
		report, err := RunModernize(*root, patterns)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ward modernize error: %v\n", err)
			return 2
		}
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(report)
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

	case "docs":
		report, err := RunDocs(*root)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ward docs error: %v\n", err)
			return 2
		}
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(report)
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

	case "rules":
		report := BuildRulesReport(cfg)
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(report)
		} else {
			for _, r := range report.Rules {
				fmt.Printf("%-18s %-30s %s\n", r.ID, r.Scope, r.Description)
			}
		}
		return 0

	case "graph":
		report, err := BuildGraphReport(*root, patterns, cfg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ward graph error: %v\n", err)
			return 2
		}
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(report)
		} else {
			fmt.Printf("ward graph: %d packages, %d local edges\n", len(report.Nodes), len(report.Edges))
			for _, e := range report.Edges {
				fmt.Printf("  %s -> %s\n", e.From, e.To)
			}
		}
		return 0

	default:
		fmt.Fprintf(os.Stderr, "unknown ward subcommand %q (expected guard, check, doctor, modernize, docs, rules, graph, or pkg)\n", cmd)
		return 2
	}
}
