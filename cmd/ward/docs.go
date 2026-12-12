package main

import (
	"bufio"
	"cmp"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const (
	maxSingleSkillBytes = 5 * 1024  // 5 KiB per .agents/skills/<name>/SKILL.md
	maxTotalSkillsBytes = 25 * 1024 // 25 KiB total under .agents/skills/
)

var legacyDocsTokens = []string{
	"crates/",
	"v-ward",
	"vp install",
	"cargo run",
	"router.rs",
	"Cargo.toml",
	"packages/protocol",
	"apps/mac",
	"apps/mobile",
}

// DocsReport summarizes documentation governance findings under a repository root.
type DocsReport struct {
	FilesScanned int         `json:"filesScanned"`
	LinksChecked int         `json:"linksChecked"`
	DirsChecked  int         `json:"dirsChecked"`
	SkillsBytes  int64       `json:"skillsBytes"`
	Findings     []Violation `json:"findings"`
}

// RunDocs validates markdown links and heading anchors, AGENTS.md directory entries,
// .agents/skills byte budgets, and forbidden legacy tokens in docs/.
func RunDocs(root string) (DocsReport, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return DocsReport{}, err
	}

	report := DocsReport{
		Findings: make([]Violation, 0),
	}

	mdFiles, docsFiles, err := collectDocsMarkdownFiles(absRoot)
	if err != nil {
		return report, err
	}
	report.FilesScanned = len(mdFiles)

	// Check 1: Local Markdown links & #anchor headings.
	headingCache := make(map[string]map[string]struct{})
	for _, mdPath := range mdFiles {
		checked, findings, err := checkMarkdownLinks(absRoot, mdPath, headingCache)
		if err != nil {
			return report, err
		}
		report.LinksChecked += checked
		report.Findings = append(report.Findings, findings...)
	}

	// Check 2: AGENTS.md directory accuracy.
	dirsChecked, dirFindings, err := checkAgentsMDDirectories(absRoot)
	if err != nil {
		return report, err
	}
	report.DirsChecked = dirsChecked
	report.Findings = append(report.Findings, dirFindings...)

	// Check 3: Skill byte budgets.
	skillsBytes, skillFindings, err := checkSkillByteBudgets(absRoot)
	if err != nil {
		return report, err
	}
	report.SkillsBytes = skillsBytes
	report.Findings = append(report.Findings, skillFindings...)

	// Check 4: Legacy stack tokens forbidden in docs/**/*.md (skipping docs/reports/).
	for _, docPath := range docsFiles {
		tokenFindings, err := checkLegacyDocsTokens(absRoot, docPath)
		if err != nil {
			return report, err
		}
		report.Findings = append(report.Findings, tokenFindings...)
	}

	// Check 5: ward.toml [package_docs] entries map existing directories to existing docs.
	pkgDocFindings, err := checkPackageDocs(absRoot)
	if err != nil {
		return report, err
	}
	report.Findings = append(report.Findings, pkgDocFindings...)

	slices.SortFunc(report.Findings, func(a, b Violation) int {
		if c := cmp.Compare(a.File, b.File); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Line, b.Line); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Rule, b.Rule); c != 0 {
			return c
		}
		return cmp.Compare(a.Message, b.Message)
	})

	return report, nil
}

// collectDocsMarkdownFiles returns all markdown files to check for links
// (root *.md, docs/**/*.md skipping docs/reports/, and .agents/skills/**/*.md),
// plus the subset under docs/**/*.md (skipping docs/reports/) for legacy token checks.
func collectDocsMarkdownFiles(absRoot string) (allMD []string, docsMD []string, err error) {
	seen := make(map[string]struct{})
	addFile := func(p string) {
		if _, ok := seen[p]; !ok {
			seen[p] = struct{}{}
			allMD = append(allMD, p)
		}
	}

	// 1. Root *.md files.
	entries, err := os.ReadDir(absRoot)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			addFile(filepath.Join(absRoot, e.Name()))
		}
	}

	// 2. docs/**/*.md (skipping docs/reports/).
	docsDir := filepath.Join(absRoot, "docs")
	if info, statErr := os.Stat(docsDir); statErr == nil && info.IsDir() {
		reportsDir := filepath.Join(docsDir, "reports")
		err = filepath.WalkDir(docsDir, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				if p == reportsDir {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
				addFile(p)
				docsMD = append(docsMD, p)
			}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}

	// 3. .agents/skills/**/*.md.
	skillsDir := filepath.Join(absRoot, ".agents", "skills")
	if info, statErr := os.Stat(skillsDir); statErr == nil && info.IsDir() {
		err = filepath.WalkDir(skillsDir, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			if strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
				addFile(p)
			}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}

	slices.Sort(allMD)
	slices.Sort(docsMD)
	return allMD, docsMD, nil
}

type agentsDirEntry struct {
	dir  string
	line int
}

// checkAgentsMDDirectories parses the fenced directory block in root AGENTS.md
// and verifies that every listed directory exists on disk.
func checkAgentsMDDirectories(absRoot string) (int, []Violation, error) {
	agentsPath := filepath.Join(absRoot, "AGENTS.md")
	raw, err := os.ReadFile(agentsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil, nil
		}
		return 0, nil, err
	}

	entries := parseAgentsMDDirectoryBlock(string(raw))
	var findings []Violation
	for _, e := range entries {
		full := filepath.Join(absRoot, filepath.FromSlash(e.dir))
		info, statErr := os.Stat(full)
		if statErr != nil || !info.IsDir() {
			findings = append(findings, Violation{
				Rule:    "docs-agents-ghost-dir",
				File:    "AGENTS.md",
				Line:    e.line,
				Message: fmt.Sprintf("directory %q listed in AGENTS.md does not exist", e.dir+"/"),
			})
		}
	}
	return len(entries), findings, nil
}

func parseAgentsMDDirectoryBlock(content string) []agentsDirEntry {
	lines := strings.Split(content, "\n")
	// Prefer the fenced block immediately under a heading containing 目录/Directory.
	startLine, endLine := findAgentsDirFenceRange(lines)
	if startLine < 0 {
		return nil
	}

	var entries []agentsDirEntry
	for i := startLine; i < endLine; i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		parts := strings.Split(line, "·")
		var tokens []string
		for _, p := range parts {
			tok := strings.TrimSpace(p)
			tok = strings.TrimSuffix(tok, "/")
			if tok != "" {
				tokens = append(tokens, tok)
			}
		}
		if len(tokens) == 0 {
			continue
		}

		prefix := ""
		if strings.Contains(tokens[0], "/") {
			prefix = path.Dir(tokens[0])
		}
		for idx, tok := range tokens {
			dir := tok
			if idx > 0 && prefix != "" && !strings.Contains(tok, "/") {
				dir = prefix + "/" + tok
			}
			entries = append(entries, agentsDirEntry{
				dir:  dir,
				line: i + 1,
			})
		}
	}
	return entries
}

func findAgentsDirFenceRange(lines []string) (int, int) {
	// Pass 1: look for a heading mentioning 目录 or Directory, then the next fenced block.
	inDirSection := false
	for i := range len(lines) {
		if heading, ok := parseATXHeading(lines[i]); ok {
			lower := strings.ToLower(heading)
			if strings.Contains(heading, "目录") || strings.Contains(lower, "director") {
				inDirSection = true
				continue
			}
			if inDirSection {
				inDirSection = false
			}
		}
		if !inDirSection {
			continue
		}
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenceCh := trimmed[0]
			fenceLen := 0
			for fenceLen < len(trimmed) && trimmed[fenceLen] == fenceCh {
				fenceLen++
			}
			for j := i + 1; j < len(lines); j++ {
				if _, nextLen, isFence := updateFenceState(lines[j], fenceCh, fenceLen); isFence && nextLen == 0 {
					return i + 1, j
				}
			}
			return -1, -1
		}
	}

	// Pass 2 fallback: first untagged ``` block whose non-empty lines end with '/'.
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "```" {
			for j := i + 1; j < len(lines); j++ {
				if strings.TrimSpace(lines[j]) == "```" {
					hasDirLine := false
					for k := i + 1; k < j; k++ {
						if strings.HasSuffix(strings.TrimSpace(lines[k]), "/") {
							hasDirLine = true
							break
						}
					}
					if hasDirLine {
						return i + 1, j
					}
					i = j
					break
				}
			}
		}
	}
	return -1, -1
}

// checkSkillByteBudgets verifies each .agents/skills/<name>/SKILL.md <= 5 KiB
// and total bytes under .agents/skills/ (excluding .DS_Store) <= 25 KiB.
func checkSkillByteBudgets(absRoot string) (int64, []Violation, error) {
	skillsDir := filepath.Join(absRoot, ".agents", "skills")
	info, err := os.Stat(skillsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil, nil
		}
		return 0, nil, err
	}
	if !info.IsDir() {
		return 0, nil, nil
	}

	var totalBytes int64
	var findings []Violation

	err = filepath.WalkDir(skillsDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if d.Name() == ".DS_Store" {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		size := fi.Size()
		totalBytes += size

		relFromSkills, err := filepath.Rel(skillsDir, p)
		if err == nil {
			parts := strings.Split(filepath.ToSlash(relFromSkills), "/")
			if len(parts) == 2 && parts[1] == "SKILL.md" && size > maxSingleSkillBytes {
				findings = append(findings, Violation{
					Rule:    "docs-skill-budget",
					File:    relPath(absRoot, p),
					Message: fmt.Sprintf("SKILL.md is %d bytes, exceeding the %d-byte (5 KiB) budget", size, maxSingleSkillBytes),
				})
			}
		}
		return nil
	})
	if err != nil {
		return totalBytes, findings, err
	}

	if totalBytes > maxTotalSkillsBytes {
		findings = append(findings, Violation{
			Rule:    "docs-skills-total-budget",
			File:    ".agents/skills",
			Message: fmt.Sprintf("total .agents/skills/ size is %d bytes, exceeding the %d-byte (25 KiB) budget", totalBytes, maxTotalSkillsBytes),
		})
	}

	return totalBytes, findings, nil
}

// checkLegacyDocsTokens scans a markdown file under docs/ for forbidden legacy stack tokens.
func checkLegacyDocsTokens(absRoot, docPath string) ([]Violation, error) {
	raw, err := os.ReadFile(docPath)
	if err != nil {
		return nil, err
	}

	relFile := relPath(absRoot, docPath)
	var findings []Violation

	scanner := bufio.NewScanner(strings.NewReader(string(raw)))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := scanner.Text()
		for _, tok := range legacyDocsTokens {
			if strings.Contains(line, tok) {
				findings = append(findings, Violation{
					Rule:    "docs-legacy-token",
					File:    relFile,
					Line:    lineNo,
					Message: fmt.Sprintf("forbidden legacy stack token %q in docs", tok),
				})
			}
		}
	}
	return findings, scanner.Err()
}

// checkPackageDocs verifies every [package_docs] entry in ward.toml points from an
// existing package directory to an existing markdown document.
func checkPackageDocs(absRoot string) ([]Violation, error) {
	cfg, err := LoadGuardConfigStrict(absRoot)
	if err != nil {
		return nil, err
	}
	if len(cfg.PackageDocs) == 0 {
		return nil, nil
	}
	var findings []Violation
	for pkgRel, docRel := range cfg.PackageDocs {
		pkgFull := filepath.Join(absRoot, filepath.FromSlash(pkgRel))
		if info, statErr := os.Stat(pkgFull); statErr != nil || !info.IsDir() {
			findings = append(findings, Violation{
				Rule:    "docs-package-map",
				File:    "ward.toml",
				Message: fmt.Sprintf("[package_docs] directory %q does not exist", pkgRel),
			})
		}
		docFull := filepath.Join(absRoot, filepath.FromSlash(docRel))
		if info, statErr := os.Stat(docFull); statErr != nil || info.IsDir() {
			findings = append(findings, Violation{
				Rule:    "docs-package-map",
				File:    "ward.toml",
				Message: fmt.Sprintf("[package_docs] target doc %q for %q does not exist", docRel, pkgRel),
			})
		}
	}
	return findings, nil
}
