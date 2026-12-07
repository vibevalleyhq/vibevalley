package markdown

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// ImageRef represents one extracted inline prefix-matched image.
type ImageRef struct {
	// ID is the decoded image identifier following the matched prefix.
	ID string `json:"id"`
	// Alt is the trimmed, unescaped alt text.
	Alt string `json:"alt"`
	// RawURL is the original URL token from the Markdown or HTML image tag.
	RawURL string `json:"rawUrl"`
}

// ImageSegmentKind identifies whether an ImageSegment holds Markdown text or extracted images.
type ImageSegmentKind uint8

const (
	// SegmentMarkdown holds plain Markdown text between extracted image runs.
	SegmentMarkdown ImageSegmentKind = iota
	// SegmentImages holds consecutive prefix-matched images.
	SegmentImages
)

// ImageSegment is one segment produced by SplitPrefixImages.
type ImageSegment struct {
	Kind     ImageSegmentKind
	Markdown string
	Images   []ImageRef
}

func containsPrefixASCIICI(haystack, prefix string) bool {
	if prefix == "" || len(haystack) < len(prefix) {
		return false
	}
	n := len(prefix)
	for i := 0; i <= len(haystack)-n; i++ {
		if strings.EqualFold(haystack[i:i+n], prefix) {
			return true
		}
	}
	return false
}

func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca == cb {
			continue
		}
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

func percentDecode(raw string) (string, bool) {
	if strings.IndexByte(raw, '%') < 0 {
		return raw, true
	}
	out := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); {
		if raw[i] == '%' {
			if i+2 >= len(raw) {
				return "", false
			}
			hi, ok1 := hexVal(raw[i+1])
			lo, ok2 := hexVal(raw[i+2])
			if !ok1 || !ok2 {
				return "", false
			}
			out = append(out, (hi<<4)|lo)
			i += 3
		} else {
			out = append(out, raw[i])
			i++
		}
	}
	if !utf8.Valid(out) {
		return "", false
	}
	return string(out), true
}

func hexVal(b byte) (byte, bool) {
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

func stripHTTPScheme(s string) (string, bool) {
	if len(s) >= 8 && equalFoldASCII(s[:8], "https://") {
		return s[8:], true
	}
	if len(s) >= 7 && equalFoldASCII(s[:7], "http://") {
		return s[7:], true
	}
	return "", false
}

// ExtractImageIDWithPrefix extracts an image ID from `<prefix><id>` or
// `http(s)://<host><prefix><id>`, handling optional `<...>` angle brackets,
// query/fragment suffixes, and percent-encoding.
func ExtractImageIDWithPrefix(rawURL, prefix string) (string, bool) {
	if prefix == "" {
		return "", false
	}
	trimmed := strings.TrimSpace(rawURL)
	if len(trimmed) >= 2 && trimmed[0] == '<' && trimmed[len(trimmed)-1] == '>' {
		trimmed = strings.TrimSpace(trimmed[1 : len(trimmed)-1])
	}
	rest := trimmed
	if afterScheme, ok := stripHTTPScheme(trimmed); ok {
		slash := strings.IndexByte(afterScheme, '/')
		if slash < 0 {
			return "", false
		}
		authority := afterScheme[:slash]
		if authority == "" || strings.ContainsAny(authority, "?# \t") {
			return "", false
		}
		rest = afterScheme[slash:]
	}
	if len(rest) <= len(prefix) || !equalFoldASCII(rest[:len(prefix)], prefix) {
		return "", false
	}
	after := rest[len(prefix):]
	idEnd := strings.IndexFunc(after, func(r rune) bool {
		return r == '/' || r == '?' || r == '#' || unicode.IsSpace(r)
	})
	if idEnd < 0 {
		idEnd = len(after)
	}
	rawID := after[:idEnd]
	if rawID == "" {
		return "", false
	}
	trailing := after[idEnd:]
	if trailing != "" {
		first := trailing[0]
		if (first != '?' && first != '#') || strings.IndexFunc(trailing, unicode.IsSpace) >= 0 {
			return "", false
		}
	}
	if decoded, ok := percentDecode(rawID); ok {
		t := strings.TrimSpace(decoded)
		if t == "" {
			return "", false
		}
		return t, true
	}
	return rawID, true
}

func attachFenceOpen(line string) (byte, int, bool) {
	i := 0
	for i < len(line) && i < 3 && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	if i >= len(line) {
		return 0, 0, false
	}
	ch := line[i]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	start := i
	for i < len(line) && line[i] == ch {
		i++
	}
	length := i - start
	if length >= 3 {
		return ch, length, true
	}
	return 0, 0, false
}

func attachIsClosingFence(line string, markerChar byte, minLen int) bool {
	i := 0
	for i < len(line) && i < 3 && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	end := len(line)
	for end > i && (line[end-1] == ' ' || line[end-1] == '\t') {
		end--
	}
	if end-i < minLen {
		return false
	}
	for k := i; k < end; k++ {
		if line[k] != markerChar {
			return false
		}
	}
	return true
}

func isEscapedByte(s string, index int) bool {
	backslashes := 0
	for i := index; i > 0 && s[i-1] == '\\'; i-- {
		backslashes++
	}
	return backslashes%2 == 1
}

func findInlineCodeEnd(s string, start int) (int, bool) {
	tickLen := 0
	for start+tickLen < len(s) && s[start+tickLen] == '`' {
		tickLen++
	}
	if tickLen == 0 {
		return 0, false
	}
	pos := start + tickLen
	for pos < len(s) {
		if s[pos] == '`' {
			run := 0
			for pos+run < len(s) && s[pos+run] == '`' {
				run++
			}
			if run == tickLen {
				return pos + run, true
			}
			pos += run
			continue
		}
		pos++
	}
	return 0, false
}

func extractImageDest(inner string) (string, bool) {
	trimmed := strings.TrimSpace(inner)
	if trimmed == "" {
		return "", false
	}
	if rest, ok := strings.CutPrefix(trimmed, "<"); ok {
		closeIdx := strings.IndexByte(rest, '>')
		if closeIdx < 0 {
			return "", false
		}
		dest := strings.TrimSpace(rest[:closeIdx])
		if dest == "" {
			return "", false
		}
		return dest, true
	}
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return "", false
	}
	return fields[0], true
}

func unescapeAlt(raw string) string {
	var out strings.Builder
	out.Grow(len(raw))
	for i := 0; i < len(raw); {
		if raw[i] == '\\' && i+1 < len(raw) {
			next := raw[i+1]
			switch next {
			case '\\', '[', ']', '(', ')', '!', '*', '_', '`':
				out.WriteByte(next)
				i += 2
				continue
			}
		}
		out.WriteByte(raw[i])
		i++
	}
	return strings.TrimSpace(out.String())
}

type parsedAttachImage struct {
	end     int
	alt     string
	rawURL  string
	imageID string
}

func parseMarkdownAttachImageAt(line string, start int, prefix string) (parsedAttachImage, bool) {
	if start+1 >= len(line) || line[start] != '!' || line[start+1] != '[' || isEscapedByte(line, start) {
		return parsedAttachImage{}, false
	}
	altEnd := -1
	i := start + 2
	for i < len(line) {
		if line[i] == '\\' && i+1 < len(line) {
			i += 2
			continue
		}
		if line[i] == '[' {
			return parsedAttachImage{}, false
		}
		if line[i] == ']' {
			altEnd = i
			break
		}
		i++
	}
	if altEnd < 0 || altEnd+1 >= len(line) || line[altEnd+1] != '(' {
		return parsedAttachImage{}, false
	}

	depth := 1
	var quote byte
	closeParen := -1
	j := altEnd + 2
	for j < len(line) {
		b := line[j]
		if b == '\\' && j+1 < len(line) {
			j += 2
			continue
		}
		if quote != 0 {
			if b == quote {
				quote = 0
			}
			j++
			continue
		}
		if b == '"' || b == '\'' {
			quote = b
			j++
			continue
		}
		if b == '(' {
			depth++
		} else if b == ')' {
			depth--
			if depth == 0 {
				closeParen = j
				break
			}
		}
		j++
	}
	if closeParen < 0 {
		return parsedAttachImage{}, false
	}

	rawURL, ok := extractImageDest(line[altEnd+2 : closeParen])
	if !ok {
		return parsedAttachImage{}, false
	}
	imageID, ok := ExtractImageIDWithPrefix(rawURL, prefix)
	if !ok {
		return parsedAttachImage{}, false
	}
	alt := unescapeAlt(line[start+2 : altEnd])
	return parsedAttachImage{
		end:     closeParen + 1,
		alt:     alt,
		rawURL:  rawURL,
		imageID: imageID,
	}, true
}

func parseHTMLAttr(attrs, targetName string) (string, bool) {
	i := 0
	for i < len(attrs) {
		for i < len(attrs) && (isASCIIWhitespace(attrs[i]) || attrs[i] == '/') {
			i++
		}
		nameStart := i
		for i < len(attrs) && !isASCIIWhitespace(attrs[i]) && attrs[i] != '=' && attrs[i] != '>' && attrs[i] != '/' {
			i++
		}
		name := attrs[nameStart:i]
		for i < len(attrs) && isASCIIWhitespace(attrs[i]) {
			i++
		}
		if i < len(attrs) && attrs[i] == '=' {
			i++
			for i < len(attrs) && isASCIIWhitespace(attrs[i]) {
				i++
			}
			var val string
			if i < len(attrs) && (attrs[i] == '"' || attrs[i] == '\'') {
				q := attrs[i]
				i++
				vstart := i
				for i < len(attrs) && attrs[i] != q {
					i++
				}
				val = attrs[vstart:i]
				if i < len(attrs) {
					i++
				}
			} else {
				vstart := i
				for i < len(attrs) && !isASCIIWhitespace(attrs[i]) && attrs[i] != '>' {
					i++
				}
				val = attrs[vstart:i]
			}
			if equalFoldASCII(name, targetName) {
				return val, true
			}
		}
	}
	return "", false
}

func parseHTMLAttachImageAt(line string, start int, prefix string) (parsedAttachImage, bool) {
	if start+4 >= len(line) || line[start] != '<' || !equalFoldASCII(line[start+1:start+4], "img") {
		return parsedAttachImage{}, false
	}
	afterName := line[start+4]
	if !isASCIIWhitespace(afterName) && afterName != '/' && afterName != '>' {
		return parsedAttachImage{}, false
	}
	var quote byte
	closeIdx := -1
	for i := start + 4; i < len(line); i++ {
		b := line[i]
		if quote != 0 {
			if b == quote {
				quote = 0
			}
		} else if b == '"' || b == '\'' {
			quote = b
		} else if b == '>' {
			closeIdx = i
			break
		}
	}
	if closeIdx < 0 {
		return parsedAttachImage{}, false
	}
	attrs := line[start+4 : closeIdx]
	rawURL, ok := parseHTMLAttr(attrs, "src")
	if !ok {
		return parsedAttachImage{}, false
	}
	imageID, ok := ExtractImageIDWithPrefix(rawURL, prefix)
	if !ok {
		return parsedAttachImage{}, false
	}
	altRaw, _ := parseHTMLAttr(attrs, "alt")
	return parsedAttachImage{
		end:     closeIdx + 1,
		alt:     strings.TrimSpace(altRaw),
		rawURL:  rawURL,
		imageID: imageID,
	}, true
}

type inlinePiece struct {
	isImage bool
	text    string
	image   ImageRef
}

func splitLinePrefixImages(line, prefix string) []inlinePiece {
	var pieces []inlinePiece
	cursor := 0
	chunkStart := 0

	for cursor < len(line) {
		b := line[cursor]
		if b == '`' && !isEscapedByte(line, cursor) {
			if end, ok := findInlineCodeEnd(line, cursor); ok {
				cursor = end
				continue
			}
			for cursor < len(line) && line[cursor] == '`' {
				cursor++
			}
			continue
		}
		if b == '!' && cursor+1 < len(line) && line[cursor+1] == '[' {
			if parsed, ok := parseMarkdownAttachImageAt(line, cursor, prefix); ok {
				if cursor > chunkStart {
					pieces = append(pieces, inlinePiece{text: line[chunkStart:cursor]})
				}
				pieces = append(pieces, inlinePiece{
					isImage: true,
					image: ImageRef{
						ID:     parsed.imageID,
						Alt:    parsed.alt,
						RawURL: parsed.rawURL,
					},
				})
				cursor = parsed.end
				chunkStart = cursor
				continue
			}
		}
		if b == '<' {
			if parsed, ok := parseHTMLAttachImageAt(line, cursor, prefix); ok {
				if cursor > chunkStart {
					pieces = append(pieces, inlinePiece{text: line[chunkStart:cursor]})
				}
				pieces = append(pieces, inlinePiece{
					isImage: true,
					image: ImageRef{
						ID:     parsed.imageID,
						Alt:    parsed.alt,
						RawURL: parsed.rawURL,
					},
				})
				cursor = parsed.end
				chunkStart = cursor
				continue
			}
		}
		cursor++
	}
	if len(line) > chunkStart {
		pieces = append(pieces, inlinePiece{text: line[chunkStart:]})
	}
	return pieces
}

func trimBlankOuterLines(text string) string {
	start := 0
	for {
		nl := strings.IndexByte(text[start:], '\n')
		if nl < 0 {
			break
		}
		if allSpaceOrTab(text[start : start+nl]) {
			start += nl + 1
		} else {
			break
		}
	}
	end := len(text)
	for {
		nl := strings.LastIndexByte(text[start:end], '\n')
		if nl < 0 {
			break
		}
		after := start + nl + 1
		if allSpaceOrTab(text[after:end]) {
			end = start + nl
		} else {
			break
		}
	}
	return text[start:end]
}

func allSpaceOrTab(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != ' ' && s[i] != '\t' {
			return false
		}
	}
	return true
}

func appendMarkdownSegment(out *[]ImageSegment, text string) {
	normalized := trimBlankOuterLines(text)
	if strings.TrimSpace(normalized) == "" {
		return
	}
	if n := len(*out); n > 0 && (*out)[n-1].Kind == SegmentMarkdown {
		(*out)[n-1].Markdown += "\n" + normalized
		return
	}
	*out = append(*out, ImageSegment{Kind: SegmentMarkdown, Markdown: normalized})
}

// SplitPrefixImages splits Markdown text into alternating SegmentMarkdown and SegmentImages
// segments for inline `<prefix><id>` images (both Markdown `![alt](...)` and HTML `<img src="...">`)
// outside fenced and inline code blocks.
func SplitPrefixImages(text, prefix string) []ImageSegment {
	if text == "" {
		return nil
	}
	if !containsPrefixASCIICI(text, prefix) {
		return []ImageSegment{{Kind: SegmentMarkdown, Markdown: text}}
	}

	var out []ImageSegment
	var mdLines []string
	var inFence bool
	var fenceChar byte
	var fenceLen int

	flushMD := func() {
		if len(mdLines) == 0 {
			return
		}
		appendMarkdownSegment(&out, strings.Join(mdLines, "\n"))
		mdLines = mdLines[:0]
	}

	pushImage := func(img ImageRef) {
		if n := len(out); n > 0 && out[n-1].Kind == SegmentImages {
			out[n-1].Images = append(out[n-1].Images, img)
			return
		}
		out = append(out, ImageSegment{Kind: SegmentImages, Images: []ImageRef{img}})
	}

	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		if inFence {
			mdLines = append(mdLines, line)
			if attachIsClosingFence(line, fenceChar, fenceLen) {
				inFence = false
			}
			continue
		}
		if ch, length, ok := attachFenceOpen(line); ok {
			inFence = true
			fenceChar = ch
			fenceLen = length
			mdLines = append(mdLines, line)
			continue
		}

		if !containsPrefixASCIICI(line, prefix) {
			mdLines = append(mdLines, line)
			continue
		}

		pieces := splitLinePrefixImages(line, prefix)
		hasImage := false
		for _, p := range pieces {
			if p.isImage {
				hasImage = true
				break
			}
		}
		if !hasImage {
			mdLines = append(mdLines, line)
			continue
		}

		var lineBuf strings.Builder
		for _, piece := range pieces {
			if !piece.isImage {
				lineBuf.WriteString(piece.text)
				continue
			}
			if s := lineBuf.String(); strings.TrimSpace(s) != "" {
				mdLines = append(mdLines, strings.TrimRightFunc(s, unicode.IsSpace))
			}
			flushMD()
			lineBuf.Reset()
			pushImage(piece.image)
		}
		if s := lineBuf.String(); strings.TrimSpace(s) != "" {
			mdLines = append(mdLines, strings.TrimLeftFunc(s, unicode.IsSpace))
		}
	}

	flushMD()
	return out
}
