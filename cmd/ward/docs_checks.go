package main

import (
	"bufio"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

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
