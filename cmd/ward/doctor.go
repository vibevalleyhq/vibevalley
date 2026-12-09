package main

import (
	"bufio"
	"encoding/json"
	"fmt"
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

// DoctorViolation records a high-water mark ratchet breach under ward doctor --strict.
type DoctorViolation struct {
	Path    string `json:"path"`
	Lines   int    `json:"lines"`
	Allowed int    `json:"allowed"`
	Message string `json:"message"`
}

func (v DoctorViolation) String() string {
	return fmt.Sprintf("[doctor-ratchet] %s: %s (lines=%d, allowed=%d)", v.Path, v.Message, v.Lines, v.Allowed)
}

// DoctorReport summarizes Go codebase size metrics and file hotspots.
type DoctorReport struct {
	TotalFiles int               `json:"totalFiles"`
	TotalLines int               `json:"totalLines"`
	Hotspots   []FileLedger      `json:"hotspots,omitempty"`
	Violations []DoctorViolation `json:"violations,omitempty"`
}

// WardLock stores the per-file hotspot high-water mark ratchet in ward.lock.
type WardLock struct {
	MaxFileLines int            `json:"maxFileLines"`
	Hotspots     map[string]int `json:"hotspots"`
}

// RunDoctor scans Go files under root and reports line counts and oversized hotspots.
func RunDoctor(root string, patterns []string, cfg GuardConfig) (DoctorReport, error) {
	if len(patterns) == 0 {
		patterns = []string{"./pkg/...", "./kit/...", "./gui/...", "./internal/...", "./cmd/..."}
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
			if isGeneratedGoFile(path) {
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

// LoadWardLock reads <root>/ward.lock.
func LoadWardLock(root string) (WardLock, error) {
	path := filepath.Join(root, "ward.lock")
	raw, err := os.ReadFile(path)
	if err != nil {
		return WardLock{}, fmt.Errorf("read %s: %w", path, err)
	}
	var lock WardLock
	if err := json.Unmarshal(raw, &lock); err != nil {
		return WardLock{}, fmt.Errorf("parse %s: %w", path, err)
	}
	if lock.Hotspots == nil {
		lock.Hotspots = make(map[string]int)
	}
	return lock, nil
}

// WriteWardLock writes <root>/ward.lock atomically from the current DoctorReport.
func WriteWardLock(root string, cfg GuardConfig, report DoctorReport) error {
	lock := WardLock{
		MaxFileLines: cfg.MaxFileLines,
		Hotspots:     make(map[string]int, len(report.Hotspots)),
	}
	for _, h := range report.Hotspots {
		lock.Hotspots[h.Path] = h.Lines
	}
	data, err := json.MarshalIndent(lock, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dst := filepath.Join(root, "ward.lock")
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

// CheckDoctorStrict evaluates report.Hotspots against lock's high-water marks.
func CheckDoctorStrict(report *DoctorReport, cfg GuardConfig, lock WardLock) []DoctorViolation {
	limit := cfg.MaxFileLines
	if limit <= 0 {
		limit = 800
	}
	var violations []DoctorViolation
	for _, h := range report.Hotspots {
		allowed, locked := lock.Hotspots[h.Path]
		if !locked {
			violations = append(violations, DoctorViolation{
				Path:    h.Path,
				Lines:   h.Lines,
				Allowed: limit,
				Message: fmt.Sprintf("new file exceeds %d-line cap (not in ward.lock)", limit),
			})
			continue
		}
		if h.Lines > allowed {
			violations = append(violations, DoctorViolation{
				Path:    h.Path,
				Lines:   h.Lines,
				Allowed: allowed,
				Message: fmt.Sprintf("hotspot grew beyond ward.lock high-water mark (%d -> %d)", allowed, h.Lines),
			})
		}
	}
	report.Violations = violations
	return violations
}

func isGeneratedGoFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for range 5 {
		if !sc.Scan() {
			break
		}
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "// Code generated") && strings.Contains(line, "DO NOT EDIT.") {
			return true
		}
	}
	return false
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
