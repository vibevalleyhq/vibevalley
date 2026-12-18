package main

import (
	"bufio"
	"cmp"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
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

var externalLinkSchemes = []string{
	"http://",
	"https://",
	"mailto:",
	"file://",
	"conversation://",
}

type mdLink struct {
	target string
	line   int
}

func checkMarkdownLinks(absRoot, mdPath string, headingCache map[string]map[string]struct{}) (int, []Violation, error) {
	raw, err := os.ReadFile(mdPath)
	if err != nil {
		return 0, nil, err
	}

	links := extractMarkdownLinks(string(raw))
	relFile := relPath(absRoot, mdPath)
	checked := 0
	var findings []Violation

	for _, lk := range links {
		if isExternalLink(lk.target) {
			continue
		}
		checked++

		pathPart, anchorPart, hasAnchor := strings.Cut(lk.target, "#")
		pathPart, _, _ = strings.Cut(pathPart, "?")
		if unescaped, uErr := url.PathUnescape(pathPart); uErr == nil {
			pathPart = unescaped
		}

		// Same-file anchor link.
		if pathPart == "" {
			if !hasAnchor || anchorPart == "" {
				continue
			}
			ok, err := hasMarkdownAnchor(mdPath, anchorPart, headingCache)
			if err != nil {
				return checked, findings, err
			}
			if !ok {
				findings = append(findings, Violation{
					Rule:    "docs-broken-anchor",
					File:    relFile,
					Line:    lk.line,
					Message: fmt.Sprintf("broken local anchor %q in %s", "#"+anchorPart, relFile),
				})
			}
			continue
		}

		var resolved string
		if trimmed, ok := strings.CutPrefix(pathPart, "/"); ok {
			resolved = filepath.Join(absRoot, filepath.FromSlash(trimmed))
		} else {
			resolved = filepath.Join(filepath.Dir(mdPath), filepath.FromSlash(pathPart))
		}

		info, statErr := os.Stat(resolved)
		if statErr != nil {
			findings = append(findings, Violation{
				Rule:    "docs-broken-link",
				File:    relFile,
				Line:    lk.line,
				Message: fmt.Sprintf("broken local link %q (target %s does not exist)", lk.target, relPath(absRoot, resolved)),
			})
			continue
		}

		if hasAnchor && anchorPart != "" && !info.IsDir() && strings.EqualFold(filepath.Ext(resolved), ".md") {
			ok, err := hasMarkdownAnchor(resolved, anchorPart, headingCache)
			if err != nil {
				return checked, findings, err
			}
			if !ok {
				findings = append(findings, Violation{
					Rule:    "docs-broken-anchor",
					File:    relFile,
					Line:    lk.line,
					Message: fmt.Sprintf("broken anchor %q in target %s", "#"+anchorPart, relPath(absRoot, resolved)),
				})
			}
		}
	}

	return checked, findings, nil
}

func isExternalLink(target string) bool {
	lower := strings.ToLower(strings.TrimSpace(target))
	for _, scheme := range externalLinkSchemes {
		if strings.HasPrefix(lower, scheme) {
			return true
		}
	}
	return false
}

// extractMarkdownLinks scans markdown text for [text](target) links while ignoring
// fenced code blocks (``` or ~~~) and inline code spans (`...`).
func extractMarkdownLinks(content string) []mdLink {
	var links []mdLink
	var fenceChar byte
	fenceLen := 0

	scanner := bufio.NewScanner(strings.NewReader(content))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := scanner.Text()
		if nextChar, nextLen, isFence := updateFenceState(line, fenceChar, fenceLen); isFence {
			fenceChar, fenceLen = nextChar, nextLen
			continue
		}
		if fenceLen > 0 {
			continue
		}
		for _, target := range extractLinksFromLine(line) {
			links = append(links, mdLink{target: target, line: lineNo})
		}
	}
	return links
}

func updateFenceState(line string, curChar byte, curLen int) (byte, int, bool) {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) < 3 {
		return curChar, curLen, false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return curChar, curLen, false
	}
	runLen := 0
	for runLen < len(trimmed) && trimmed[runLen] == ch {
		runLen++
	}
	if runLen < 3 {
		return curChar, curLen, false
	}
	rest := trimmed[runLen:]
	if curLen == 0 {
		// Opening backtick fence info strings cannot contain backticks (otherwise it is inline code).
		if ch == '`' && strings.ContainsRune(rest, '`') {
			return curChar, curLen, false
		}
		return ch, runLen, true
	}
	// Closing fence: same char, at least opening length, nothing else on the line.
	if ch == curChar && runLen >= curLen && rest == "" {
		return 0, 0, true
	}
	return curChar, curLen, false
}

func extractLinksFromLine(line string) []string {
	var targets []string
	n := len(line)
	i := 0
	for i < n {
		switch line[i] {
		case '\\':
			i += 2
			continue
		case '`':
			// Skip inline code span of matching backtick run length.
			runLen := 0
			for i+runLen < n && line[i+runLen] == '`' {
				runLen++
			}
			end := findClosingBackticks(line, i+runLen, runLen)
			if end >= 0 {
				i = end
			} else {
				i += runLen
			}
			continue
		case '[':
			closeIdx := findMatchingBracket(line, i)
			if closeIdx < 0 || closeIdx+1 >= n || line[closeIdx+1] != '(' {
				i++
				continue
			}
			dest, afterParen, ok := parseLinkDestination(line, closeIdx+1)
			if !ok {
				i++
				continue
			}
			// Also extract any nested links inside the label (e.g. [![alt](img.png)](target.md)).
			label := line[i+1 : closeIdx]
			if strings.Contains(label, "](") {
				targets = append(targets, extractLinksFromLine(label)...)
			}
			if dest != "" {
				targets = append(targets, dest)
			}
			i = afterParen
			continue
		}
		i++
	}
	return targets
}

func findClosingBackticks(s string, start, runLen int) int {
	n := len(s)
	i := start
	for i < n {
		if s[i] == '`' {
			j := i
			for j < n && s[j] == '`' {
				j++
			}
			if j-i == runLen {
				return j
			}
			i = j
			continue
		}
		i++
	}
	return -1
}

func findMatchingBracket(s string, openIdx int) int {
	n := len(s)
	depth := 0
	i := openIdx
	for i < n {
		switch s[i] {
		case '\\':
			i += 2
			continue
		case '`':
			runLen := 0
			for i+runLen < n && s[i+runLen] == '`' {
				runLen++
			}
			end := findClosingBackticks(s, i+runLen, runLen)
			if end >= 0 {
				i = end
			} else {
				i += runLen
			}
			continue
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i
			}
		}
		i++
	}
	return -1
}

// parseLinkDestination parses "(target)" or "(target \"title\")" starting at openParen.
func parseLinkDestination(s string, openParen int) (dest string, afterParen int, ok bool) {
	n := len(s)
	i := openParen + 1
	for i < n && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	if i >= n {
		return "", 0, false
	}

	// Angle-bracketed destination: (<path with spaces> "title")
	if s[i] == '<' {
		closeAngle := strings.IndexByte(s[i+1:], '>')
		if closeAngle < 0 {
			return "", 0, false
		}
		rawDest := strings.TrimSpace(s[i+1 : i+1+closeAngle])
		j := i + 1 + closeAngle + 1
		closeParen := strings.IndexByte(s[j:], ')')
		if closeParen < 0 {
			return "", 0, false
		}
		return rawDest, j + closeParen + 1, true
	}

	depth := 1
	start := i
	for i < n && depth > 0 {
		switch s[i] {
		case '\\':
			i += 2
			continue
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				raw := strings.TrimSpace(s[start:i])
				// Strip optional link title after whitespace.
				if sp := strings.IndexAny(raw, " \t"); sp >= 0 {
					raw = raw[:sp]
				}
				return raw, i + 1, true
			}
		}
		i++
	}
	return "", 0, false
}

func hasMarkdownAnchor(mdPath, anchor string, cache map[string]map[string]struct{}) (bool, error) {
	slugs, ok := cache[mdPath]
	if !ok {
		raw, err := os.ReadFile(mdPath)
		if err != nil {
			return false, err
		}
		slugs = extractHeadingSlugs(string(raw))
		cache[mdPath] = slugs
	}
	if unescaped, err := url.PathUnescape(anchor); err == nil {
		anchor = unescaped
	}
	_, exists := slugs[strings.ToLower(anchor)]
	return exists, nil
}

// extractHeadingSlugs extracts ATX headings from markdown content (ignoring fenced code blocks)
// and generates GitHub-style anchor slugs with -1, -2 deduplication.
func extractHeadingSlugs(content string) map[string]struct{} {
	slugs := make(map[string]struct{})
	counts := make(map[string]int)
	var fenceChar byte
	fenceLen := 0

	scanner := bufio.NewScanner(strings.NewReader(content))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if nextChar, nextLen, isFence := updateFenceState(line, fenceChar, fenceLen); isFence {
			fenceChar, fenceLen = nextChar, nextLen
			continue
		}
		if fenceLen > 0 {
			continue
		}
		heading, ok := parseATXHeading(line)
		if !ok {
			continue
		}
		base := slugifyHeading(heading)
		if base == "" {
			continue
		}
		slug := base
		if n := counts[base]; n > 0 {
			for {
				candidate := fmt.Sprintf("%s-%d", base, n)
				n++
				if _, exists := slugs[candidate]; !exists {
					slug = candidate
					break
				}
			}
			counts[base] = n
		} else {
			counts[base] = 1
		}
		slugs[slug] = struct{}{}
	}
	return slugs
}

func parseATXHeading(line string) (string, bool) {
	// Up to 3 leading spaces allowed before ATX heading.
	spaces := 0
	for spaces < len(line) && spaces < 3 && line[spaces] == ' ' {
		spaces++
	}
	s := line[spaces:]
	hashes := 0
	for hashes < len(s) && hashes < 6 && s[hashes] == '#' {
		hashes++
	}
	if hashes == 0 {
		return "", false
	}
	rest := s[hashes:]
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return "", false
	}
	rest = strings.TrimSpace(rest)
	// Strip optional closing sequence of # preceded by space/tab.
	trimmed := strings.TrimRight(rest, "#")
	if len(trimmed) < len(rest) {
		if trimmed == "" || trimmed[len(trimmed)-1] == ' ' || trimmed[len(trimmed)-1] == '\t' {
			rest = strings.TrimSpace(trimmed)
		}
	}
	return rest, true
}

func slugifyHeading(heading string) string {
	// Unwrap inline markdown links [label](url) -> label before slugifying.
	plain := unwrapInlineLinks(heading)
	var b strings.Builder
	b.Grow(len(plain))
	for _, r := range strings.ToLower(plain) {
		switch {
		case r == ' ':
			b.WriteByte('-')
		case r == '-' || r == '_':
			b.WriteRune(r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

func unwrapInlineLinks(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	n := len(s)
	i := 0
	for i < n {
		if s[i] == '[' {
			closeIdx := findMatchingBracket(s, i)
			if closeIdx > i && closeIdx+1 < n && s[closeIdx+1] == '(' {
				if _, afterParen, ok := parseLinkDestination(s, closeIdx+1); ok {
					b.WriteString(unwrapInlineLinks(s[i+1 : closeIdx]))
					i = afterParen
					continue
				}
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}
