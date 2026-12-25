package cse

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// DocsReport summarizes documentation governance findings, soft warnings, and L3 byte metrics.
type DocsReport struct {
	FilesScanned  int            `json:"filesScanned"`
	LinksChecked  int            `json:"linksChecked"`
	DirsChecked   int            `json:"dirsChecked"`
	SkillsBytes   int64          `json:"skillsBytes"`
	Findings      []Finding      `json:"findings"`
	Warnings      []Finding      `json:"warnings,omitempty"`
	OversizedDocs map[string]int `json:"oversizedDocs,omitempty"`
}

// RegisterContextRules registers documentation, budget, orphan, and package-map rules into reg.
func RegisterContextRules(reg *Registry) {
	reg.Register(
		RuleSpec{ID: "docs-broken-link", Dimension: DimContext, Scope: "cse docs", Description: "Validates local relative Markdown file links outside fenced and inline code."},
		RuleSpec{ID: "docs-broken-anchor", Dimension: DimContext, Scope: "cse docs", Description: "Validates same-file and cross-file #heading anchors against GitHub-style heading slugs."},
		RuleSpec{ID: "docs-agents-ghost-dir", Dimension: DimContext, Scope: "cse docs (AGENTS.md)", Description: "Verifies every directory listed in root AGENTS.md exists on disk."},
		RuleSpec{ID: "docs-agents-budget", Dimension: DimContext, Scope: "cse docs (AGENTS.md, docs/AGENTS.md)", Description: "Enforces hard byte budgets on root AGENTS.md (L1) and docs/AGENTS.md (L1.5)."},
		RuleSpec{ID: "docs-skill-budget", Dimension: DimContext, Scope: "cse docs (.agents/skills/*/SKILL.md)", Description: "Enforces hard per-file byte budget on each SKILL.md."},
		RuleSpec{ID: "docs-skills-total-budget", Dimension: DimContext, Scope: "cse docs (.agents/skills/)", Description: "Enforces hard total byte budget across .agents/skills/."},
		RuleSpec{ID: "docs-soft-budget", Dimension: DimContext, Scope: "cse docs (L3 docs/)", Description: "Tracks L3 reference docs exceeding target byte caps and ratchets them in cse.lock."},
		RuleSpec{ID: "docs-orphan-file", Dimension: DimContext, Scope: "cse docs (docs/**/*.md)", Description: "Ensures every active Markdown file under docs/ is reachable from docs/README.md."},
		RuleSpec{ID: "docs-legacy-token", Dimension: DimContext, Scope: "cse docs (docs/**/*.md)", Description: "Forbids retired stack tokens in active documentation."},
		RuleSpec{ID: "docs-package-map", Dimension: DimContext, Scope: "cse docs (cse.toml [package_docs])", Description: "Verifies [package_docs] maps existing directories to existing docs and covers every workspace Go package."},
		RuleSpec{ID: "ratchet/doc-bytes", Dimension: DimContext, Scope: "cse doctor --strict", Description: "Ratchets byte sizes of L3 docs exceeding subsystem_doc_max_bytes or doc_max_bytes so reference context never balloons."},
	)
}

// RunDocs executes all documentation and context-explosion governance checks under root.
func RunDocs(root string, cfg Config) (DocsReport, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return DocsReport{}, err
	}
	report := DocsReport{
		Findings:      make([]Finding, 0),
		OversizedDocs: make(map[string]int),
	}

	mdFiles, docsFiles, err := collectDocsMarkdownFiles(absRoot, cfg.Docs.SkipDirs)
	if err != nil {
		return report, err
	}
	report.FilesScanned = len(mdFiles)

	headingCache := make(map[string]map[string]struct{})
	for _, mdPath := range mdFiles {
		checked, findings, err := checkMarkdownLinks(absRoot, mdPath, headingCache)
		if err != nil {
			return report, err
		}
		report.LinksChecked += checked
		report.Findings = append(report.Findings, findings...)
	}

	dirsChecked, dirFindings, err := checkAgentsMDDirectories(absRoot)
	if err != nil {
		return report, err
	}
	report.DirsChecked = dirsChecked
	report.Findings = append(report.Findings, dirFindings...)

	agentsFindings, err := checkAgentsMDBudgets(absRoot, cfg.Budgets)
	if err != nil {
		return report, err
	}
	report.Findings = append(report.Findings, agentsFindings...)

	skillsBytes, skillFindings, err := checkSkillByteBudgets(absRoot, cfg.Budgets)
	if err != nil {
		return report, err
	}
	report.SkillsBytes = skillsBytes
	report.Findings = append(report.Findings, skillFindings...)

	softWarnings, oversized, err := checkDocSoftBudgets(absRoot, docsFiles, cfg.Budgets)
	if err != nil {
		return report, err
	}
	report.Warnings = append(report.Warnings, softWarnings...)
	report.OversizedDocs = oversized

	for _, docPath := range docsFiles {
		tokFindings, err := checkLegacyDocsTokens(absRoot, docPath, cfg.Lexicon.LegacyDocsTokens)
		if err != nil {
			return report, err
		}
		report.Findings = append(report.Findings, tokFindings...)
	}

	if cfg.Docs.CheckOrphans {
		orphanFindings, err := checkOrphanDocs(absRoot, docsFiles, cfg.Docs)
		if err != nil {
			return report, err
		}
		report.Findings = append(report.Findings, orphanFindings...)
	}

	report.Findings = append(report.Findings, checkPackageDocs(absRoot, cfg.PackageDocs, cfg.Docs.CheckPackageMapping)...)

	SortFindings(report.Findings)
	SortFindings(report.Warnings)
	return report, nil
}

func collectDocsMarkdownFiles(absRoot string, skipRelDirs []string) (allMD []string, docsMD []string, err error) {
	seen := make(map[string]bool)
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			allMD = append(allMD, p)
		}
	}

	entries, err := os.ReadDir(absRoot)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			add(filepath.Join(absRoot, e.Name()))
		}
	}

	skipFull := make(map[string]bool, len(skipRelDirs))
	for _, s := range skipRelDirs {
		skipFull[filepath.Join(absRoot, filepath.FromSlash(s))] = true
	}

	docsDir := filepath.Join(absRoot, "docs")
	if info, statErr := os.Stat(docsDir); statErr == nil && info.IsDir() {
		err = filepath.WalkDir(docsDir, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				if skipFull[p] {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
				add(p)
				docsMD = append(docsMD, p)
			}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}

	skillsDir := filepath.Join(absRoot, ".agents", "skills")
	if info, statErr := os.Stat(skillsDir); statErr == nil && info.IsDir() {
		err = filepath.WalkDir(skillsDir, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if !d.IsDir() && strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
				add(p)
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

func checkAgentsMDBudgets(absRoot string, b BudgetConfig) ([]Finding, error) {
	targets := []struct {
		rel   string
		limit int
	}{
		{rel: "AGENTS.md", limit: b.AgentsMDMaxBytes},
		{rel: "docs/AGENTS.md", limit: b.DocsAgentsMDMaxBytes},
	}
	var findings []Finding
	for _, t := range targets {
		full := filepath.Join(absRoot, filepath.FromSlash(t.rel))
		info, err := os.Stat(full)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		if !info.IsDir() && info.Size() > int64(t.limit) {
			findings = append(findings, Finding{
				Rule:      "docs-agents-budget",
				Dimension: DimContext,
				File:      t.rel,
				Message:   fmt.Sprintf("%s is %d bytes, exceeding the %d-byte hard budget", t.rel, info.Size(), t.limit),
				Fix:       "Trim prose or move reference details into docs/subsystems/*.md so always-loaded instructions stay compact.",
			})
		}
	}
	return findings, nil
}

func checkSkillByteBudgets(absRoot string, b BudgetConfig) (int64, []Finding, error) {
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
	var findings []Finding
	err = filepath.WalkDir(skillsDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || d.Name() == ".DS_Store" {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		size := fi.Size()
		totalBytes += size
		if rel, relErr := filepath.Rel(skillsDir, p); relErr == nil {
			parts := strings.Split(filepath.ToSlash(rel), "/")
			if len(parts) == 2 && parts[1] == "SKILL.md" && size > int64(b.SkillMDMaxBytes) {
				findings = append(findings, Finding{
					Rule:      "docs-skill-budget",
					Dimension: DimContext,
					File:      RelPath(absRoot, p),
					Message:   fmt.Sprintf("SKILL.md is %d bytes, exceeding the %d-byte budget", size, b.SkillMDMaxBytes),
				})
			}
		}
		return nil
	})
	if err != nil {
		return totalBytes, findings, err
	}
	if totalBytes > int64(b.SkillsTotalMaxBytes) {
		findings = append(findings, Finding{
			Rule:      "docs-skills-total-budget",
			Dimension: DimContext,
			File:      ".agents/skills",
			Message:   fmt.Sprintf("total .agents/skills/ size is %d bytes, exceeding the %d-byte budget", totalBytes, b.SkillsTotalMaxBytes),
		})
	}
	return totalBytes, findings, nil
}

func checkDocSoftBudgets(absRoot string, docsFiles []string, b BudgetConfig) ([]Finding, map[string]int, error) {
	var warnings []Finding
	oversized := make(map[string]int)
	for _, docPath := range docsFiles {
		rel := RelPath(absRoot, docPath)
		if rel == "docs/AGENTS.md" {
			continue
		}
		info, err := os.Stat(docPath)
		if err != nil {
			return nil, nil, err
		}
		limit := b.DocMaxBytes
		if strings.HasPrefix(rel, "docs/subsystems/") {
			limit = b.SubsystemDocMaxBytes
		}
		if info.Size() > int64(limit) {
			oversized[rel] = int(info.Size())
			warnings = append(warnings, Finding{
				Rule:      "docs-soft-budget",
				Dimension: DimContext,
				File:      rel,
				Message:   fmt.Sprintf("%s is %d bytes, above the %d-byte L3 target budget (ratcheted in cse.lock)", rel, info.Size(), limit),
			})
		}
	}
	return warnings, oversized, nil
}

func checkLegacyDocsTokens(absRoot, docPath string, tokens []string) ([]Finding, error) {
	if len(tokens) == 0 {
		return nil, nil
	}
	raw, err := os.ReadFile(docPath)
	if err != nil {
		return nil, err
	}
	relFile := RelPath(absRoot, docPath)
	var findings []Finding
	sc := bufio.NewScanner(strings.NewReader(string(raw)))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := sc.Text()
		for _, tok := range tokens {
			if strings.Contains(line, tok) {
				findings = append(findings, Finding{
					Rule:      "docs-legacy-token",
					Dimension: DimContext,
					File:      relFile,
					Line:      lineNo,
					Message:   fmt.Sprintf("forbidden legacy stack token %q in docs", tok),
				})
			}
		}
	}
	return findings, sc.Err()
}

func checkOrphanDocs(absRoot string, docsFiles []string, docsCfg DocsConfig) ([]Finding, error) {
	indexPath := filepath.Join(absRoot, filepath.FromSlash(docsCfg.IndexFile))
	raw, err := os.ReadFile(indexPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	linked := make(map[string]bool)
	for _, lk := range extractMarkdownLinks(string(raw)) {
		if isExternalLink(lk.target) {
			continue
		}
		pathPart, _, _ := strings.Cut(lk.target, "#")
		if pathPart == "" {
			continue
		}
		resolved := filepath.Join(filepath.Dir(indexPath), filepath.FromSlash(pathPart))
		linked[RelPath(absRoot, resolved)] = true
	}
	exempt := toStringSet(docsCfg.ExemptOrphans)
	var findings []Finding
	for _, docPath := range docsFiles {
		rel := RelPath(absRoot, docPath)
		if exempt[rel] || linked[rel] {
			continue
		}
		findings = append(findings, Finding{
			Rule:      "docs-orphan-file",
			Dimension: DimContext,
			File:      rel,
			Message:   fmt.Sprintf("documentation file %q is not indexed in %s", rel, docsCfg.IndexFile),
			Fix:       fmt.Sprintf("Add %q to %s (single documentation map) or delete the orphan doc.", rel, docsCfg.IndexFile),
		})
	}
	return findings, nil
}

func checkPackageDocs(absRoot string, packageDocs map[string]string, checkFullCoverage bool) []Finding {
	if len(packageDocs) == 0 {
		return nil
	}
	var findings []Finding
	for pkgRel, docRel := range packageDocs {
		pkgFull := filepath.Join(absRoot, filepath.FromSlash(pkgRel))
		if info, err := os.Stat(pkgFull); err != nil || !info.IsDir() {
			findings = append(findings, Finding{
				Rule: "docs-package-map", Dimension: DimContext, File: "cse.toml",
				Message: fmt.Sprintf("[package_docs] directory %q does not exist", pkgRel),
			})
		}
		docFull := filepath.Join(absRoot, filepath.FromSlash(docRel))
		if info, err := os.Stat(docFull); err != nil || info.IsDir() {
			findings = append(findings, Finding{
				Rule: "docs-package-map", Dimension: DimContext, File: "cse.toml",
				Message: fmt.Sprintf("[package_docs] target doc %q for %q does not exist", docRel, pkgRel),
			})
		}
	}
	if checkFullCoverage {
		findings = append(findings, checkUnmappedGoPackages(absRoot, packageDocs)...)
	}
	return findings
}

func checkUnmappedGoPackages(absRoot string, packageDocs map[string]string) []Finding {
	var findings []Finding
	for _, dir := range CollectScanDirs(absRoot, DefaultPatterns) {
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if d.IsDir() {
				if shouldSkipWalkDir(d.Name()) {
					return filepath.SkipDir
				}
				rel := RelPath(absRoot, p)
				if dirContainsNonTestGo(p) && SubsystemOfPackage(rel, packageDocs) == "" {
					findings = append(findings, Finding{
						Rule: "docs-package-map", Dimension: DimContext, File: "cse.toml",
						Message: fmt.Sprintf("Go package %q is not mapped to any subsystem in [package_docs]", rel),
						Fix:     "Assign the package (or its parent prefix) to its owning docs/subsystems/*.md in cse.toml [package_docs].",
					})
				}
			}
			return nil
		})
	}
	return findings
}

func dirContainsNonTestGo(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go") {
			return true
		}
	}
	return false
}

type agentsDirEntry struct {
	dir  string
	line int
}

func checkAgentsMDDirectories(absRoot string) (int, []Finding, error) {
	agentsPath := filepath.Join(absRoot, "AGENTS.md")
	raw, err := os.ReadFile(agentsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil, nil
		}
		return 0, nil, err
	}
	entries := parseAgentsMDDirectoryBlock(string(raw))
	var findings []Finding
	for _, e := range entries {
		full := filepath.Join(absRoot, filepath.FromSlash(e.dir))
		if info, statErr := os.Stat(full); statErr != nil || !info.IsDir() {
			findings = append(findings, Finding{
				Rule: "docs-agents-ghost-dir", Dimension: DimContext, File: "AGENTS.md", Line: e.line,
				Message: fmt.Sprintf("directory %q listed in AGENTS.md does not exist", e.dir+"/"),
			})
		}
	}
	return len(entries), findings, nil
}

func parseAgentsMDDirectoryBlock(content string) []agentsDirEntry {
	lines := strings.Split(content, "\n")
	startLine, endLine := findAgentsDirFenceRange(lines)
	if startLine < 0 {
		return nil
	}
	var entries []agentsDirEntry
	for i := startLine; i < endLine; i++ {
		tokens := splitAgentsDirLine(lines[i])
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
			entries = append(entries, agentsDirEntry{dir: dir, line: i + 1})
		}
	}
	return entries
}

func splitAgentsDirLine(rawLine string) []string {
	var tokens []string
	for p := range strings.SplitSeq(strings.TrimSpace(rawLine), "·") {
		tok := strings.TrimSuffix(strings.TrimSpace(p), "/")
		if tok != "" {
			tokens = append(tokens, tok)
		}
	}
	return tokens
}

func findAgentsDirFenceRange(lines []string) (int, int) {
	inDirSection := false
	for i := range len(lines) {
		if heading, ok := parseATXHeading(lines[i]); ok {
			lower := strings.ToLower(heading)
			inDirSection = strings.Contains(heading, "目录") || strings.Contains(lower, "director")
			continue
		}
		if !inDirSection {
			continue
		}
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenceCh := trimmed[0]
			fenceLen := countLeadingByte(trimmed, fenceCh)
			for j := i + 1; j < len(lines); j++ {
				if _, nextLen, isFence := updateFenceState(lines[j], fenceCh, fenceLen); isFence && nextLen == 0 {
					return i + 1, j
				}
			}
			return -1, -1
		}
	}
	return -1, -1
}

func countLeadingByte(s string, ch byte) int {
	n := 0
	for n < len(s) && s[n] == ch {
		n++
	}
	return n
}
