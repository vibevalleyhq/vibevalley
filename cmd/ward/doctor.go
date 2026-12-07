package main

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// FileLedger records line counts for a single Go file.
type FileLedger struct {
	Path  string `json:"path"`
	Lines int    `json:"lines"`
}

// DoctorReport summarizes Go codebase size metrics and file hotspots.
type DoctorReport struct {
	TotalFiles int          `json:"totalFiles"`
	TotalLines int          `json:"totalLines"`
	Hotspots   []FileLedger `json:"hotspots,omitempty"`
}

// RunDoctor scans Go files under root and reports line counts and oversized hotspots.
func RunDoctor(root string, patterns []string, cfg GuardConfig) (DoctorReport, error) {
	if len(patterns) == 0 {
		patterns = []string{"./kit/...", "./internal/...", "./cmd/..."}
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return DoctorReport{}, err
	}
	dirs := collectScanDirs(absRoot, filterExistingPatterns(absRoot, patterns))
	var report DoctorReport
	seen := make(map[string]struct{})

	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				name := d.Name()
				if name == ".git" || name == "target" || name == "node_modules" || name == "vendor" || name == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			if _, ok := seen[path]; ok {
				return nil
			}
			seen[path] = struct{}{}

			lines, err := countLines(path)
			if err != nil {
				return err
			}
			report.TotalFiles++
			report.TotalLines += lines
			if cfg.MaxFileLines > 0 && lines > cfg.MaxFileLines {
				report.Hotspots = append(report.Hotspots, FileLedger{
					Path:  relPath(absRoot, path),
					Lines: lines,
				})
			}
			return nil
		})
		if err != nil {
			return report, err
		}
	}

	slices.SortFunc(report.Hotspots, func(a, b FileLedger) int {
		if a.Lines != b.Lines {
			return b.Lines - a.Lines
		}
		return strings.Compare(a.Path, b.Path)
	})
	return report, nil
}

func countLines(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	n := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		n++
	}
	return n, sc.Err()
}
