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
	pkgFlag := fs.String("pkg", "", "comma-separated Go package patterns (default: ./kit/...,./internal/...,./cmd/...)")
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

	normalizeGoToolchainEnv(*root)
	cfg := LoadGuardConfig(*root)

	switch cmd {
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
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(report)
		} else {
			fmt.Printf("ward doctor: %d Go files, %d total lines, %d hotspots (>%d lines)\n",
				report.TotalFiles, report.TotalLines, len(report.Hotspots), cfg.MaxFileLines,
			)
			for _, h := range report.Hotspots {
				fmt.Printf("  hotspot: %s (%d lines)\n", h.Path, h.Lines)
			}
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

	default:
		fmt.Fprintf(os.Stderr, "unknown ward subcommand %q (expected guard, check, doctor, modernize, docs, or pkg)\n", cmd)
		return 2
	}
}
