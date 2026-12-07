package termvt

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

func startsWithIgnoreASCIICase(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

func isCJKOrFullwidthPunct(c rune) bool {
	return (c >= 0x3000 && c <= 0x303F) ||
		(c >= 0xFF01 && c <= 0xFF0F) ||
		(c >= 0xFF1A && c <= 0xFF20) ||
		(c >= 0xFF3B && c <= 0xFF40) ||
		(c >= 0xFF5B && c <= 0xFF65) ||
		(c >= 0x2018 && c <= 0x201F) ||
		c == 0x2026 ||
		c == 0x2014
}

func isURLStop(c rune) bool {
	if unicode.IsSpace(c) || unicode.IsControl(c) || isCJKOrFullwidthPunct(c) {
		return true
	}
	switch c {
	case '<', '>', '"', '`', '\\', '{', '}', '|', '^':
		return true
	default:
		return false
	}
}

func trimURLEnd(raw string) string {
	s := raw
	for len(s) > 0 {
		last, size := utf8.DecodeLastRuneInString(s)
		shouldTrim := false
		switch last {
		case '.', ',', ';', ':', '!', '?', '\'', '"', '`':
			shouldTrim = true
		case ')':
			shouldTrim = strings.Count(s, ")") > strings.Count(s, "(")
		case ']':
			shouldTrim = strings.Count(s, "]") > strings.Count(s, "[")
		}
		if shouldTrim {
			s = s[:len(s)-size]
		} else {
			break
		}
	}
	return s
}

func isValidHTTPURL(u string) bool {
	var rest string
	switch {
	case startsWithIgnoreASCIICase(u, "https://"):
		rest = u[len("https://"):]
	case startsWithIgnoreASCIICase(u, "http://"):
		rest = u[len("http://"):]
	default:
		return false
	}
	authEnd := strings.IndexAny(rest, "/?#")
	authority := rest
	if authEnd >= 0 {
		authority = rest[:authEnd]
	}
	if authority == "" {
		return false
	}
	hostPort := authority
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		hostPort = authority[at+1:]
	}
	if hostPort == "" {
		return false
	}
	if afterOpen, ok := strings.CutPrefix(hostPort, "["); ok {
		ipv6, tail, found := strings.Cut(afterOpen, "]")
		if !found || ipv6 == "" {
			return false
		}
		for i := 0; i < len(ipv6); i++ {
			b := ipv6[i]
			if !isASCIIHexDigit(b) && b != ':' && b != '.' {
				return false
			}
		}
		if tail == "" {
			return true
		}
		port, ok := strings.CutPrefix(tail, ":")
		return ok && port != "" && isAllASCIIDigits(port)
	}
	host := hostPort
	if colon := strings.LastIndexByte(hostPort, ':'); colon >= 0 {
		port := hostPort[colon+1:]
		if port == "" || !isAllASCIIDigits(port) {
			return false
		}
		host = hostPort[:colon]
	}
	if host == "" || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") || strings.Contains(host, "..") {
		return false
	}
	hasAlphaNum := false
	for _, r := range host {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			hasAlphaNum = true
		} else if r != '.' && r != '-' && r != '_' {
			return false
		}
	}
	return hasAlphaNum
}

func isASCIIHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func isAllASCIIDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func findNextScheme(text string, from int) (int, int, bool) {
	i := from
	for i+7 <= len(text) {
		schemeLen := 0
		switch {
		case startsWithIgnoreASCIICase(text[i:], "https://"):
			schemeLen = len("https://")
		case startsWithIgnoreASCIICase(text[i:], "http://"):
			schemeLen = len("http://")
		case startsWithIgnoreASCIICase(text[i:], "file://"):
			schemeLen = len("file://")
		}
		if schemeLen > 0 {
			validLeft := true
			if i > 0 {
				prev, _ := utf8.DecodeLastRuneInString(text[:i])
				if (prev >= 'a' && prev <= 'z') || (prev >= 'A' && prev <= 'Z') || (prev >= '0' && prev <= '9') {
					validLeft = false
				}
			}
			if validLeft {
				return i, schemeLen, true
			}
		}
		_, step := utf8.DecodeRuneInString(text[i:])
		if step <= 0 {
			step = 1
		}
		i += step
	}
	return 0, 0, false
}

func urlMatchAt(logical *logicalLine, targetByte int, at Point) *LinkMatch {
	text := logical.text
	cursor := 0
	for {
		start, schemeLen, ok := findNextScheme(text, cursor)
		if !ok || start > targetByte {
			break
		}
		rawEnd := len(text)
		if off := strings.IndexFunc(text[start+schemeLen:], isURLStop); off >= 0 {
			rawEnd = start + schemeLen + off
		}
		trimmed := trimURLEnd(text[start:rawEnd])
		end := start + len(trimmed)
		cursor = max(end, start+schemeLen)
		if targetByte < start || targetByte >= end {
			continue
		}
		var target LinkTarget
		if startsWithIgnoreASCIICase(trimmed, "file://") {
			t, ok := resolveFileURL(trimmed, true)
			if !ok {
				return nil
			}
			target = t
		} else if isValidHTTPURL(trimmed) {
			target = LinkTarget{Kind: LinkTargetURL, URL: trimmed}
		} else {
			continue
		}
		spans := logical.spansForBytes(start, end)
		for _, span := range spans {
			if span.Contains(at) {
				return &LinkMatch{Target: target, Spans: spans}
			}
		}
	}
	return nil
}

func resolveFileURL(rawURL string, allowDir bool) (LinkTarget, bool) {
	if !startsWithIgnoreASCIICase(rawURL, "file://") {
		return LinkTarget{}, false
	}
	rest := rawURL[len("file://"):]
	slash := strings.IndexByte(rest, '/')
	if slash < 0 {
		return LinkTarget{}, false
	}
	host := rest[:slash]
	if strings.IndexFunc(host, unicode.IsSpace) >= 0 {
		return LinkTarget{}, false
	}
	pathPart := rest[slash:]
	withoutFrag := pathPart
	frag := ""
	hasFrag := false
	if idx := strings.IndexByte(pathPart, '#'); idx >= 0 {
		withoutFrag = pathPart[:idx]
		frag = pathPart[idx+1:]
		hasFrag = true
	}
	withoutQuery := withoutFrag
	if idx := strings.IndexByte(withoutFrag, '?'); idx >= 0 {
		withoutQuery = withoutFrag[:idx]
	}
	decoded := string(percentDecodeBytes([]byte(withoutQuery)))
	if len(decoded) <= 1 {
		return LinkTarget{}, false
	}
	var fragLine, fragCol *uint32
	if hasFrag {
		fragLine, fragCol, _ = parseHashLocation(frag)
	}

	if pathMatchesKind(decoded, allowDir) {
		return LinkTarget{
			Kind: LinkTargetFile,
			Path: canonicalOrKeep(decoded),
			Line: fragLine,
			Col:  fragCol,
		}, true
	}

	if fragLine == nil {
		base, line, col := ParsePathAndLocation(decoded)
		if len(base) < len(decoded) && pathMatchesKind(base, allowDir) {
			return LinkTarget{
				Kind: LinkTargetFile,
				Path: canonicalOrKeep(base),
				Line: line,
				Col:  col,
			}, true
		}
	}
	return LinkTarget{}, false
}

func pathMatchesKind(path string, allowDir bool) bool {
	st, err := os.Stat(path)
	if err != nil {
		return false
	}
	return !st.IsDir() || allowDir
}

func canonicalOrKeep(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		if resolved, err := filepath.EvalSymlinks(abs); err == nil {
			return resolved
		}
		return abs
	}
	return path
}
