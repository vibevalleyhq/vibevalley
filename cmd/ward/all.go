package main

import (
	"fmt"
	"os"
	"sync"
)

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
