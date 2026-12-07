package pele

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const blankURL = "about:blank"

var (
	defaultLinkSchemes  = []string{"http", "https", "mailto", "tel"}
	defaultImageSchemes = []string{"http", "https"}
)

func isCtrlChar(c rune) bool {
	return c <= 0x1f || (c >= 0x7f && c <= 0x9f) || (c >= 0x2000 && c <= 0x200d) || c == 0xfeff || c == 0xfffe || c == 0xffff
}

func hexValByte(b byte) (byte, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	default:
		return 0, false
	}
}

func decodeURIComponent(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		if s[i] == '%' && i+2 < len(s) {
			if h, ok1 := hexValByte(s[i+1]); ok1 {
				if l, ok2 := hexValByte(s[i+2]); ok2 {
					out = append(out, (h<<4)|l)
					i += 3
					continue
				}
			}
		}
		out = append(out, s[i])
		i++
	}
	if !utf8.Valid(out) {
		return s
	}
	return string(out)
}

func stripCtrl(s string) (string, bool) {
	changed := false
	var out strings.Builder
	out.Grow(len(s))
	for _, c := range s {
		if isCtrlChar(c) {
			changed = true
		} else {
			out.WriteRune(c)
		}
	}
	return out.String(), changed
}

func replaceURLHTMLEntities(s string) (string, bool) {
	var out strings.Builder
	out.Grow(len(s))
	changed := false
	for i := 0; i < len(s); {
		if s[i] == '&' && i+1 < len(s) && s[i+1] == '#' {
			j := i + 2
			for j < len(s) && (IsWord(rune(s[j]))) {
				j++
			}
			if j > i+2 {
				inner := s[i+2 : j]
				end := j
				if j < len(s) && s[j] == ';' {
					end = j + 1
				}
				var code uint32
				if n, err := strconv.ParseUint(inner, 10, 32); err == nil {
					code = uint32(n) & 0xffff
				}
				out.WriteRune(rune(code))
				changed = true
				i = end
				continue
			}
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		out.WriteRune(r)
		i += sz
	}
	return out.String(), changed
}

func stripHTMLCtrlEntities(s string) (string, bool) {
	var out strings.Builder
	out.Grow(len(s))
	changed := false
	for i := 0; i < len(s); {
		if i+9 <= len(s) && strings.EqualFold(s[i:i+9], "&newline;") {
			changed = true
			i += 9
		} else if i+5 <= len(s) && strings.EqualFold(s[i:i+5], "&tab;") {
			changed = true
			i += 5
		} else {
			r, sz := utf8.DecodeRuneInString(s[i:])
			out.WriteRune(r)
			i += sz
		}
	}
	return out.String(), changed
}

func stripWSEscapes(s string) (string, bool) {
	var out strings.Builder
	out.Grow(len(s))
	changed := false
	for i := 0; i < len(s); {
		slen := 0
		if s[i] == '\\' {
			slen = 1
		} else if i+3 <= len(s) && strings.EqualFold(s[i:i+3], "%5c") {
			slen = 3
		}
		if slen > 0 {
			after := i + slen
			if after+3 <= len(s) && (strings.EqualFold(s[after:after+3], "%6e") ||
				strings.EqualFold(s[after:after+3], "%72") ||
				strings.EqualFold(s[after:after+3], "%74")) {
				changed = true
				i = after + 3
				continue
			}
			if after < len(s) && (s[after] == 'n' || s[after] == 'r' || s[after] == 't') {
				changed = true
				i = after + 1
				continue
			}
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		out.WriteRune(r)
		i += sz
	}
	return out.String(), changed
}

func hasUnwrapArtifacts(s string) bool {
	if _, c := stripCtrl(s); c {
		return true
	}
	if _, c := replaceURLHTMLEntities(s); c {
		return true
	}
	if _, c := stripHTMLCtrlEntities(s); c {
		return true
	}
	_, c := stripWSEscapes(s)
	return c
}

func unwrapURL(url string, percent bool) (string, bool) {
	out := strings.TrimSpace(url)
	if percent {
		out = decodeURIComponent(out)
	}
	for rounds := 1; rounds <= 32; rounds++ {
		s, _ := stripCtrl(out)
		s, _ = replaceURLHTMLEntities(s)
		s, _ = stripHTMLCtrlEntities(s)
		s, _ = stripCtrl(s)
		s, _ = stripWSEscapes(s)
		out = strings.TrimSpace(s)
		if percent {
			out = decodeURIComponent(out)
		}
		if !hasUnwrapArtifacts(out) {
			return out, true
		}
	}
	return "", false
}

func extractSchemePrefix(s string) (string, bool) {
	firstLine := s
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		firstLine = s[:idx]
	}
	best := -1
	for i := 1; i < len(firstLine); i++ {
		if firstLine[i] == ':' {
			best = i + 1
		}
	}
	lower := strings.ToLower(firstLine)
	for pos := 1; pos < len(lower); {
		rel := strings.Index(lower[pos:], "&colon;")
		if rel < 0 {
			break
		}
		end := pos + rel + 7
		if end > best {
			best = end
		}
		pos = end
	}
	if best < 0 {
		return "", false
	}
	return firstLine[:best], true
}

func isInvalidProtocol(protocol string) bool {
	for _, line := range strings.Split(protocol, "\n") {
		rest := strings.TrimLeftFunc(line, func(c rune) bool {
			return !IsWord(c)
		})
		lower := strings.ToLower(rest)
		if strings.HasPrefix(lower, "javascript") || strings.HasPrefix(lower, "data") || strings.HasPrefix(lower, "vbscript") {
			return true
		}
	}
	return false
}

func normalizeHTTPURL(raw string) (string, bool) {
	lower := strings.ToLower(raw)
	var scheme, rest string
	if strings.HasPrefix(lower, "http:") {
		scheme = "http"
		rest = raw[5:]
	} else if strings.HasPrefix(lower, "https:") {
		scheme = "https"
		rest = raw[6:]
	} else {
		return "", false
	}
	afterSlashes := strings.TrimLeft(rest, "/")
	if afterSlashes == "" {
		return "", false
	}
	authEnd := strings.IndexAny(afterSlashes, "/?#")
	if authEnd < 0 {
		authEnd = len(afterSlashes)
	}
	authority := afterSlashes[:authEnd]
	if authority == "" || strings.IndexFunc(authority, unicode.IsSpace) >= 0 {
		return "", false
	}
	tail := afterSlashes[authEnd:]
	hostPart := authority
	portPart := ""
	if idx := strings.LastIndexByte(authority, ':'); idx >= 0 {
		p := authority[idx+1:]
		allDigits := len(p) > 0
		for i := 0; i < len(p); i++ {
			if p[i] < '0' || p[i] > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			hostPart = authority[:idx]
			portPart = p
		} else if p == "" {
			hostPart = authority[:idx]
		}
	}
	if hostPart == "" {
		return "", false
	}
	defaultPort := "80"
	if scheme == "https" {
		defaultPort = "443"
	}
	var out strings.Builder
	out.WriteString(scheme)
	out.WriteString("://")
	out.WriteString(strings.ToLower(hostPart))
	if portPart != "" && portPart != defaultPort {
		out.WriteByte(':')
		out.WriteString(portPart)
	}
	pathAndRest := tail
	if tail == "" || strings.HasPrefix(tail, "?") || strings.HasPrefix(tail, "#") {
		pathAndRest = "/" + tail
	}
	for _, c := range pathAndRest {
		if c == ' ' {
			out.WriteString("%20")
		} else {
			out.WriteRune(c)
		}
	}
	return out.String(), true
}

// SanitizeURL refuses javascript:/data:/vbscript: URLs while preserving percent escapes.
func SanitizeURL(url string) string {
	if url == "" {
		return blankURL
	}
	decoded, ok1 := unwrapURL(url, true)
	kept, ok2 := unwrapURL(url, false)
	if !ok1 || !ok2 || decoded == "" || kept == "" {
		return blankURL
	}
	if strings.HasPrefix(decoded, ".") || strings.HasPrefix(decoded, "/") {
		return kept
	}
	schemeRaw, ok := extractSchemePrefix(strings.TrimLeftFunc(decoded, unicode.IsSpace))
	if !ok {
		return kept
	}
	protocol := strings.TrimSpace(strings.ToLower(schemeRaw))
	if isInvalidProtocol(protocol) {
		return blankURL
	}
	normalized := strings.ReplaceAll(strings.TrimLeftFunc(kept, unicode.IsSpace), "\\", "/")
	if protocol == "mailto:" || strings.Contains(protocol, "://") {
		return normalized
	}
	if protocol == "http:" || protocol == "https:" {
		if norm, ok := normalizeHTTPURL(normalized); ok {
			return norm
		}
		return blankURL
	}
	return normalized
}

func SafeURL(url string) string {
	return SanitizeURL(DecodeEntities(url))
}

func schemeName(url string) (string, bool) {
	if len(url) == 0 || !IsLetter(rune(url[0])) {
		return "", false
	}
	i := 1
	for i < len(url) && (IsLetter(rune(url[i])) || IsDigit(rune(url[i])) || url[i] == '+' || url[i] == '.' || url[i] == '-') {
		i++
	}
	if i < len(url) && url[i] == ':' {
		return url[:i], true
	}
	return "", false
}

func isSchemeAllowed(url string, schemes []string) bool {
	if len(url) >= 2 && (url[0] == '/' || url[0] == '\\') && (url[1] == '/' || url[1] == '\\') {
		return false
	}
	s, ok := schemeName(url)
	if !ok {
		return true
	}
	for _, allowed := range schemes {
		if strings.EqualFold(allowed, s) {
			return true
		}
	}
	return false
}

func allowURL(url string, schemes []string) (string, bool) {
	decoded, ok := unwrapURL(url, true)
	if !ok {
		return "", false
	}
	if isSchemeAllowed(url, schemes) && isSchemeAllowed(decoded, schemes) {
		return url, true
	}
	return "", false
}

func LinkURL(url string, options *RenderOptions) (string, bool) {
	if !options.LinksEnabled() {
		return "", false
	}
	schemes := options.LinkSchemes
	if schemes == nil {
		schemes = defaultLinkSchemes
	}
	return allowURL(url, schemes)
}

func ImageURL(url string, options *RenderOptions) (string, bool) {
	if !options.ImagesEnabled() {
		return "", false
	}
	schemes := options.ImageSchemes
	if schemes == nil {
		schemes = defaultImageSchemes
	}
	return allowURL(url, schemes)
}

func InternalLink(name string, options *RenderOptions) bool {
	url := SanitizeURL(name)
	if url == blankURL {
		return false
	}
	if _, ok := LinkURL(url, options); !ok {
		return false
	}
	var b strings.Builder
	for _, c := range name {
		if !IsInvalidXMLChar(c) && c != '\t' && c != '\n' && c != '\r' {
			b.WriteRune(c)
		}
	}
	seen := strings.TrimLeftFunc(b.String(), func(c rune) bool { return c <= 0x20 })
	_, ok := LinkURL(seen, options)
	return ok
}

func RelAttr(options *RenderOptions) string {
	rel := "noopener"
	if options.LinkRel != nil {
		rel = *options.LinkRel
	}
	if rel == "" {
		return ""
	}
	return fmt.Sprintf(` rel="%s"`, Esc(rel))
}

func Linked(body, url, id string, links *[]LinkInfo, options *RenderOptions, attrs string) string {
	href, ok := LinkURL(url, options)
	if !ok {
		return body
	}
	*links = append(*links, LinkInfo{ID: id, Href: href, Internal: false})
	return fmt.Sprintf(`<a href="%s"%s%s>%s</a>`, Esc(href), attrs, RelAttr(options), body)
}

func LinkedInternal(body, name, id string, links *[]LinkInfo, options *RenderOptions) string {
	safe := InternalLink(name, options)
	target := Esc(name)
	hrefAttr := ""
	if safe {
		hrefAttr = fmt.Sprintf(` href="%s"%s`, target, RelAttr(options))
	}
	*links = append(*links, LinkInfo{ID: id, Href: name, Internal: true})
	return fmt.Sprintf(`<a class="internal-link"%s data-href="%s">%s</a>`, hrefAttr, target, body)
}
