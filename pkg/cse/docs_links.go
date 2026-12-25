package cse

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

func checkMarkdownLinks(absRoot, mdPath string, headingCache map[string]map[string]struct{}) (int, []Finding, error) {
	raw, err := os.ReadFile(mdPath)
	if err != nil {
		return 0, nil, err
	}
	links := extractMarkdownLinks(string(raw))
	relFile := RelPath(absRoot, mdPath)
	checked := 0
	var findings []Finding

	for _, lk := range links {
		if isExternalLink(lk.target) {
			continue
		}
		checked++
		f, err := validateSingleLocalLink(absRoot, mdPath, relFile, lk, headingCache)
		if err != nil {
			return checked, findings, err
		}
		if f != nil {
			findings = append(findings, *f)
		}
	}
	return checked, findings, nil
}

func validateSingleLocalLink(
	absRoot, mdPath, relFile string,
	lk mdLink,
	headingCache map[string]map[string]struct{},
) (*Finding, error) {
	pathPart, anchorPart, hasAnchor := strings.Cut(lk.target, "#")
	pathPart, _, _ = strings.Cut(pathPart, "?")
	if unescaped, err := url.PathUnescape(pathPart); err == nil {
		pathPart = unescaped
	}

	if pathPart == "" {
		if !hasAnchor || anchorPart == "" {
			return nil, nil
		}
		ok, err := hasMarkdownAnchor(mdPath, anchorPart, headingCache)
		if err != nil || ok {
			return nil, err
		}
		return &Finding{
			Rule: "docs-broken-anchor", Dimension: DimContext, File: relFile, Line: lk.line,
			Message: fmt.Sprintf("broken local anchor %q in %s", "#"+anchorPart, relFile),
		}, nil
	}

	resolved := filepath.Join(filepath.Dir(mdPath), filepath.FromSlash(pathPart))
	if trimmed, ok := strings.CutPrefix(pathPart, "/"); ok {
		resolved = filepath.Join(absRoot, filepath.FromSlash(trimmed))
	}

	info, statErr := os.Stat(resolved)
	if statErr != nil {
		return &Finding{
			Rule: "docs-broken-link", Dimension: DimContext, File: relFile, Line: lk.line,
			Message: fmt.Sprintf("broken local link %q (target %s does not exist)", lk.target, RelPath(absRoot, resolved)),
		}, nil
	}

	if hasAnchor && anchorPart != "" && !info.IsDir() && strings.EqualFold(filepath.Ext(resolved), ".md") {
		ok, err := hasMarkdownAnchor(resolved, anchorPart, headingCache)
		if err != nil || ok {
			return nil, err
		}
		return &Finding{
			Rule: "docs-broken-anchor", Dimension: DimContext, File: relFile, Line: lk.line,
			Message: fmt.Sprintf("broken anchor %q in target %s", "#"+anchorPart, RelPath(absRoot, resolved)),
		}, nil
	}
	return nil, nil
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

func extractMarkdownLinks(content string) []mdLink {
	var links []mdLink
	var fenceChar byte
	fenceLen := 0

	sc := bufio.NewScanner(strings.NewReader(content))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := sc.Text()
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
	runLen := countLeadingByte(trimmed, ch)
	if runLen < 3 {
		return curChar, curLen, false
	}
	rest := trimmed[runLen:]
	if curLen == 0 {
		if ch == '`' && strings.ContainsRune(rest, '`') {
			return curChar, curLen, false
		}
		return ch, runLen, true
	}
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
		case '`':
			i = skipInlineCodeSpan(line, i)
		case '[':
			dests, next := tryParseBracketLink(line, i)
			targets = append(targets, dests...)
			i = next
		default:
			i++
		}
	}
	return targets
}

func skipInlineCodeSpan(s string, i int) int {
	runLen := countLeadingByte(s[i:], '`')
	end := findClosingBackticks(s, i+runLen, runLen)
	if end >= 0 {
		return end
	}
	return i + runLen
}

func tryParseBracketLink(line string, i int) ([]string, int) {
	closeIdx := findMatchingBracket(line, i)
	if closeIdx < 0 || closeIdx+1 >= len(line) || line[closeIdx+1] != '(' {
		return nil, i + 1
	}
	dest, afterParen, ok := parseLinkDestination(line, closeIdx+1)
	if !ok {
		return nil, i + 1
	}
	var out []string
	label := line[i+1 : closeIdx]
	if strings.Contains(label, "](") {
		out = append(out, extractLinksFromLine(label)...)
	}
	if dest != "" {
		out = append(out, dest)
	}
	return out, afterParen
}

func findClosingBackticks(s string, start, runLen int) int {
	i := start
	for i < len(s) {
		if s[i] != '`' {
			i++
			continue
		}
		j := i + countLeadingByte(s[i:], '`')
		if j-i == runLen {
			return j
		}
		i = j
	}
	return -1
}

func findMatchingBracket(s string, openIdx int) int {
	depth := 0
	i := openIdx
	for i < len(s) {
		switch s[i] {
		case '\\':
			i += 2
		case '`':
			i = skipInlineCodeSpan(s, i)
		case '[':
			depth++
			i++
		case ']':
			depth--
			if depth == 0 {
				return i
			}
			i++
		default:
			i++
		}
	}
	return -1
}

func parseLinkDestination(s string, openParen int) (dest string, afterParen int, ok bool) {
	i := openParen + 1
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	if i >= len(s) {
		return "", 0, false
	}
	if s[i] == '<' {
		return parseAngleDestination(s, i)
	}
	return parseBalancedDestination(s, i)
}

func parseAngleDestination(s string, i int) (string, int, bool) {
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

func parseBalancedDestination(s string, start int) (string, int, bool) {
	depth := 1
	i := start
	for i < len(s) {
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

func extractHeadingSlugs(content string) map[string]struct{} {
	slugs := make(map[string]struct{})
	counts := make(map[string]int)
	var fenceChar byte
	fenceLen := 0

	sc := bufio.NewScanner(strings.NewReader(content))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Text()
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
		registerHeadingSlug(slugifyHeading(heading), slugs, counts)
	}
	return slugs
}

func registerHeadingSlug(base string, slugs map[string]struct{}, counts map[string]int) {
	if base == "" {
		return
	}
	n := counts[base]
	if n == 0 {
		counts[base] = 1
		slugs[base] = struct{}{}
		return
	}
	for {
		candidate := fmt.Sprintf("%s-%d", base, n)
		n++
		if _, exists := slugs[candidate]; !exists {
			counts[base] = n
			slugs[candidate] = struct{}{}
			return
		}
	}
}

func parseATXHeading(line string) (string, bool) {
	spaces := 0
	for spaces < len(line) && spaces < 3 && line[spaces] == ' ' {
		spaces++
	}
	s := line[spaces:]
	hashes := countLeadingByte(s, '#')
	if hashes == 0 || hashes > 6 {
		return "", false
	}
	rest := s[hashes:]
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return "", false
	}
	rest = strings.TrimSpace(rest)
	trimmed := strings.TrimRight(rest, "#")
	if len(trimmed) < len(rest) && (trimmed == "" || trimmed[len(trimmed)-1] == ' ' || trimmed[len(trimmed)-1] == '\t') {
		rest = strings.TrimSpace(trimmed)
	}
	return rest, true
}

func slugifyHeading(heading string) string {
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
	i := 0
	for i < len(s) {
		if s[i] == '[' {
			closeIdx := findMatchingBracket(s, i)
			if closeIdx > i && closeIdx+1 < len(s) && s[closeIdx+1] == '(' {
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
