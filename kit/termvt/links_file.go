package termvt

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxQuotedPathBytes = 512

var extensionlessFilenames = []string{
	"AUTHORS",
	"BUILD",
	"Brewfile",
	"CHANGELOG",
	"CODEOWNERS",
	"COPYING",
	"Containerfile",
	"Dockerfile",
	"Gemfile",
	"Jenkinsfile",
	"Justfile",
	"LICENSE",
	"Makefile",
	"NOTICE",
	"Procfile",
	"README",
	"Rakefile",
	"Vagrantfile",
	"WORKSPACE",
}

func fileMatchAt(logical *logicalLine, targetByte int, at Point, resolver *linkResolver) *LinkMatch {
	text := logical.text

	if tokStart, tokEnd, ok := tokenBoundsAround(text, targetByte); ok {
		if ms, me, target, ok := resolveWithinToken(text, tokStart, tokEnd, targetByte, resolver); ok {
			spans := logical.spansForBytes(ms, me)
			for _, span := range spans {
				if span.Contains(at) {
					return &LinkMatch{Target: target, Spans: spans}
				}
			}
		}
	}

	if ms, me, target, ok := resolveQuotedPathAt(text, targetByte, resolver); ok {
		spans := logical.spansForBytes(ms, me)
		for _, span := range spans {
			if span.Contains(at) {
				return &LinkMatch{Target: target, Spans: spans}
			}
		}
	}

	return nil
}

func tokenBoundsAround(text string, targetByte int) (int, int, bool) {
	if targetByte < 0 || targetByte >= len(text) {
		return 0, 0, false
	}
	cur, _ := utf8.DecodeRuneInString(text[targetByte:])
	if unicode.IsSpace(cur) {
		if cur == ' ' {
			if s, e, ok := parenSpaceBridge(text, targetByte); ok {
				return s, e, true
			}
		}
		return 0, 0, false
	}

	start := 0
	if idx := strings.LastIndexFunc(text[:targetByte], unicode.IsSpace); idx >= 0 {
		_, size := utf8.DecodeRuneInString(text[idx:])
		start = idx + size
	}
	end := len(text)
	if off := strings.IndexFunc(text[targetByte:], unicode.IsSpace); off >= 0 {
		end = targetByte + off
	}

	if end < len(text) && text[end] == ' ' {
		if s, e, ok := parenSpaceBridge(text, end); ok && s == start {
			end = e
		}
	}
	if start >= 1 && text[start-1] == ' ' {
		if s, e, ok := parenSpaceBridge(text, start-1); ok && e == end {
			start = s
		}
	}
	return start, end, true
}

func parenSpaceBridge(text string, spaceIdx int) (int, int, bool) {
	leftStart := 0
	if idx := strings.LastIndexFunc(text[:spaceIdx], unicode.IsSpace); idx >= 0 {
		_, size := utf8.DecodeRuneInString(text[idx:])
		leftStart = idx + size
	}
	left := text[leftStart:spaceIdx]
	beforeComma, ok := strings.CutSuffix(left, ",")
	if !ok {
		return 0, 0, false
	}
	openIdx := strings.LastIndexByte(beforeComma, '(')
	if openIdx <= 0 {
		return 0, 0, false
	}
	linePart := beforeComma[openIdx+1:]
	if linePart == "" || !isAllASCIIDigits(linePart) {
		return 0, 0, false
	}

	rightStart := spaceIdx + 1
	rightEnd := len(text)
	if off := strings.IndexFunc(text[rightStart:], unicode.IsSpace); off >= 0 {
		rightEnd = rightStart + off
	}
	right := text[rightStart:rightEnd]
	closeIdx := strings.IndexByte(right, ')')
	if closeIdx < 0 {
		return 0, 0, false
	}
	colPart := right[:closeIdx]
	if colPart == "" || !isAllASCIIDigits(colPart) {
		return 0, 0, false
	}
	return leftStart, rightEnd, true
}

func isHardPathDelim(c rune) bool {
	if isCJKOrFullwidthPunct(c) {
		return true
	}
	switch c {
	case '"', '\'', '`', '<', '>', '{', '}', '[', ']', '|', ';', '=':
		return true
	default:
		return false
	}
}

func trimPathWrappers(s string, baseOffset int) (int, int) {
	start := 0
	end := len(s)

	for start < end {
		ch, size := utf8.DecodeRuneInString(s[start:end])
		switch {
		case ch == '(' || ch == '[' || ch == '{' || ch == '<' || ch == '\'' || ch == '"' || ch == '`' || ch == ',' || ch == ';' || isCJKOrFullwidthPunct(ch):
			start += size
		default:
			goto trimRight
		}
	}

trimRight:
	for start < end {
		slice := s[start:end]
		ch, size := utf8.DecodeLastRuneInString(slice)
		shouldTrim := false
		switch {
		case ch == '.' || ch == ',' || ch == ';' || ch == ':' || ch == '!' || ch == '?' || ch == '\'' || ch == '"' || ch == '`' || ch == '>' || ch == '}':
			shouldTrim = true
		case ch == ')':
			shouldTrim = strings.Count(slice, ")") > strings.Count(slice, "(")
		case ch == ']':
			shouldTrim = strings.Count(slice, "]") > strings.Count(slice, "[")
		case isCJKOrFullwidthPunct(ch):
			shouldTrim = true
		}
		if shouldTrim {
			end -= size
		} else {
			break
		}
	}
	return baseOffset + start, baseOffset + end
}

func splitSubsegment(text string, tokStart, tokEnd, targetByte int) (int, int) {
	tok := text[tokStart:tokEnd]
	rel := targetByte - tokStart

	segStart := 0
	for i := rel; i > 0; {
		ch, size := utf8.DecodeLastRuneInString(tok[:i])
		idx := i - size
		if isHardPathDelim(ch) || (ch == ',' && !commaInsideLocationParens(tok, idx)) {
			segStart = idx + size
			break
		}
		i = idx
	}

	segEnd := len(tok)
	for off := 0; off < len(tok)-rel; {
		idx := rel + off
		ch, size := utf8.DecodeRuneInString(tok[idx:])
		if isHardPathDelim(ch) || (ch == ',' && !commaInsideLocationParens(tok, idx)) {
			segEnd = idx
			break
		}
		off += size
	}
	return tokStart + segStart, tokStart + segEnd
}

func commaInsideLocationParens(tok string, commaIdx int) bool {
	openIdx := strings.LastIndexByte(tok[:commaIdx], '(')
	if openIdx < 0 {
		return false
	}
	before := strings.TrimSpace(tok[openIdx+1 : commaIdx])
	if before == "" || !isAllASCIIDigits(before) {
		return false
	}
	after := tok[commaIdx+1:]
	closeIdx := strings.IndexByte(after, ')')
	if closeIdx < 0 {
		return false
	}
	colPart := strings.TrimSpace(after[:closeIdx])
	return colPart != "" && isAllASCIIDigits(colPart)
}

func resolveWithinToken(text string, tokStart, tokEnd, targetByte int, resolver *linkResolver) (int, int, LinkTarget, bool) {
	segStart, segEnd := splitSubsegment(text, tokStart, tokEnd, targetByte)
	s, e := trimPathWrappers(text[segStart:segEnd], segStart)
	if ms, me, target, ok := trySpan(text, s, e, targetByte, resolver); ok {
		return ms, me, target, true
	}

	if s < e && targetByte >= s && targetByte < e {
		segment := text[s:e]
		relTarget := targetByte - s
		if openIdx := strings.LastIndexByte(segment[:relTarget], '('); openIdx >= 0 {
			ns, ne := trimPathWrappers(segment[openIdx+1:], s+openIdx+1)
			if ms, me, target, ok := trySpan(text, ns, ne, targetByte, resolver); ok {
				return ms, me, target, true
			}
		}

		if (strings.HasPrefix(segment, "a/") || strings.HasPrefix(segment, "b/")) && len(segment) > 2 {
			if ms, me, target, ok := trySpan(text, s+2, e, targetByte, resolver); ok {
				return ms, me, target, true
			}
		}

		for i := relTarget; i > 0; {
			ch, size := utf8.DecodeLastRuneInString(segment[:i])
			colonOff := i - size
			i = colonOff
			if ch == ':' {
				after := s + colonOff + 1
				ns, ne := trimPathWrappers(text[after:e], after)
				if ms, me, target, ok := trySpan(text, ns, ne, targetByte, resolver); ok {
					return ms, me, target, true
				}
				if targetByte < ne {
					if nextColon := strings.IndexByte(text[targetByte:ne], ':'); nextColon >= 0 {
						beforeNext := targetByte + nextColon
						if ms, me, target, ok := trySpan(text, ns, beforeNext, targetByte, resolver); ok {
							return ms, me, target, true
						}
					}
				}
			}
		}

		if nextColon := strings.IndexByte(text[targetByte:e], ':'); nextColon >= 0 {
			beforeNext := targetByte + nextColon
			if ms, me, target, ok := trySpan(text, s, beforeNext, targetByte, resolver); ok {
				return ms, me, target, true
			}
		}
	}

	return 0, 0, LinkTarget{}, false
}

func trySpan(text string, start, end, targetByte int, resolver *linkResolver) (int, int, LinkTarget, bool) {
	if start >= end || targetByte < start || targetByte >= end {
		return 0, 0, LinkTarget{}, false
	}
	target, ok := resolveFileCandidate(text[start:end], resolver)
	if !ok {
		return 0, 0, LinkTarget{}, false
	}
	return start, end, target, true
}

func floorCharBoundary(s string, idx int) int {
	if idx >= len(s) {
		return len(s)
	}
	if idx <= 0 {
		return 0
	}
	for idx > 0 && !utf8.RuneStart(s[idx]) {
		idx--
	}
	return idx
}

func resolveQuotedPathAt(text string, targetByte int, resolver *linkResolver) (int, int, LinkTarget, bool) {
	minLeft := max(targetByte-maxQuotedPathBytes, 0)
	maxRight := floorCharBoundary(text, min(targetByte+maxQuotedPathBytes, len(text)))
	for _, quote := range []byte{'"', '\''} {
		openRel := strings.LastIndexByte(text[:targetByte], quote)
		if openRel < 0 || openRel < minLeft {
			continue
		}
		innerStart := openRel + 1
		closeOff := strings.IndexByte(text[targetByte:maxRight], quote)
		if closeOff < 0 {
			continue
		}
		innerEnd := targetByte + closeOff
		if innerStart >= innerEnd || innerEnd-innerStart > maxQuotedPathBytes {
			continue
		}
		inner := text[innerStart:innerEnd]
		if !strings.Contains(inner, " ") {
			continue
		}
		if target, ok := resolveFileCandidate(inner, resolver); ok {
			return innerStart, innerEnd, target, true
		}
	}
	return 0, 0, LinkTarget{}, false
}

func resolveFileCandidate(raw string, resolver *linkResolver) (LinkTarget, bool) {
	if raw == "" || strings.IndexByte(raw, 0) >= 0 || strings.Contains(raw, "://") {
		return LinkTarget{}, false
	}
	base, line, col := ParsePathAndLocation(raw)
	if looksLikePathCandidate(base) {
		if path, ok := resolveExistingFile(base, resolver); ok {
			return LinkTarget{Kind: LinkTargetFile, Path: path, Line: line, Col: col}, true
		}
	}
	if len(base) < len(raw) && looksLikePathCandidate(raw) {
		if path, ok := resolveExistingFile(raw, resolver); ok {
			return LinkTarget{Kind: LinkTargetFile, Path: path}, true
		}
	}
	return LinkTarget{}, false
}

func looksLikePathCandidate(p string) bool {
	if p == "" || p == "." || p == ".." || p == "/" || p == "~" || p == "~/" || p == "./" || p == "../" ||
		strings.HasPrefix(p, "//") || strings.HasSuffix(p, "/") {
		return false
	}
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, "./") || strings.HasPrefix(p, "../") || strings.Contains(p, "/") {
		return hasAlphaNum(p)
	}
	if slices.Contains(extensionlessFilenames, p) {
		return true
	}
	if dot := strings.LastIndexByte(p, '.'); dot >= 0 {
		stem := p[:dot]
		ext := p[dot+1:]
		if (stem != "" || ext != "") && hasAlpha(p) {
			return true
		}
	}
	return false
}

func hasAlphaNum(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func hasAlpha(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func isRegularFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func resolveExistingFile(pathStr string, resolver *linkResolver) (string, bool) {
	if afterTilde, ok := strings.CutPrefix(pathStr, "~/"); ok {
		ctx := resolver.get()
		if ctx == nil || ctx.Home == "" {
			return "", false
		}
		candidate := filepath.Join(ctx.Home, afterTilde)
		if isRegularFile(candidate) {
			return canonicalOrKeep(candidate), true
		}
		return "", false
	}

	if filepath.IsAbs(pathStr) {
		if isRegularFile(pathStr) {
			return canonicalOrKeep(pathStr), true
		}
		return "", false
	}

	ctx := resolver.get()
	if ctx == nil {
		return "", false
	}
	if ctx.Cwd != "" {
		candidate := filepath.Join(ctx.Cwd, pathStr)
		if isRegularFile(candidate) {
			return canonicalOrKeep(candidate), true
		}
	}
	if ctx.ProjectRoot != "" && ctx.ProjectRoot != ctx.Cwd {
		candidate := filepath.Join(ctx.ProjectRoot, pathStr)
		if isRegularFile(candidate) {
			return canonicalOrKeep(candidate), true
		}
	}
	return "", false
}

// ParsePathAndLocation splits an optional (line,col), (line), #Lline[Ccol],
// :line:col, or :line suffix from a file path string.
func ParsePathAndLocation(raw string) (string, *uint32, *uint32) {
	if withoutClose, ok := strings.CutSuffix(raw, ")"); ok {
		if openIdx := strings.LastIndexByte(withoutClose, '('); openIdx > 0 {
			base := withoutClose[:openIdx]
			inside := withoutClose[openIdx+1:]
			if lStr, cStr, hasComma := strings.Cut(inside, ","); hasComma {
				l, ok1 := parseASCIIUint32(strings.TrimSpace(lStr))
				c, ok2 := parseASCIIUint32(strings.TrimSpace(cStr))
				if ok1 && ok2 {
					return base, positiveUint32(l), positiveUint32(c)
				}
			} else if l, ok := parseASCIIUint32(strings.TrimSpace(inside)); ok {
				return base, positiveUint32(l), nil
			}
		}
	}

	if hash := strings.LastIndexByte(raw, '#'); hash > 0 {
		base := raw[:hash]
		frag := raw[hash+1:]
		if line, col, ok := parseHashLocation(frag); ok {
			return base, line, col
		}
	}

	if colon := strings.LastIndexByte(raw, ':'); colon > 0 {
		left := raw[:colon]
		last := raw[colon+1:]
		if n1, ok := parseASCIIUint32(last); ok {
			if colon2 := strings.LastIndexByte(left, ':'); colon2 > 0 {
				pathPart := left[:colon2]
				lineStr := left[colon2+1:]
				if line, ok := parseASCIIUint32(lineStr); ok {
					return pathPart, positiveUint32(line), positiveUint32(n1)
				}
			}
			return left, positiveUint32(n1), nil
		}
	}

	return raw, nil, nil
}

func parseHashLocation(frag string) (*uint32, *uint32, bool) {
	body := frag
	if stripped, ok := strings.CutPrefix(body, "L"); ok {
		body = stripped
	} else if stripped, ok := strings.CutPrefix(body, "l"); ok {
		body = stripped
	}
	if idx := strings.IndexAny(body, "Cc"); idx >= 0 {
		line, ok1 := parseASCIIUint32(body[:idx])
		col, ok2 := parseASCIIUint32(body[idx+1:])
		if !ok1 || !ok2 {
			return nil, nil, false
		}
		return positiveUint32(line), positiveUint32(col), true
	}
	if startPart, endPart, ok := strings.Cut(body, "-"); ok {
		line, ok1 := parseASCIIUint32(startPart)
		if !ok1 {
			return nil, nil, false
		}
		endDigits := endPart
		if stripped, ok := strings.CutPrefix(endDigits, "L"); ok {
			endDigits = stripped
		} else if stripped, ok := strings.CutPrefix(endDigits, "l"); ok {
			endDigits = stripped
		}
		if _, ok2 := parseASCIIUint32(endDigits); !ok2 {
			return nil, nil, false
		}
		return positiveUint32(line), nil, true
	}
	line, ok := parseASCIIUint32(body)
	if !ok {
		return nil, nil, false
	}
	return positiveUint32(line), nil, true
}

func parseASCIIUint32(s string) (uint32, bool) {
	if s == "" || !isAllASCIIDigits(s) {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 10, 32)
	if err != nil {
		return 0, false
	}
	return uint32(v), true
}

func positiveUint32(n uint32) *uint32 {
	if n == 0 {
		return nil
	}
	return &n
}
