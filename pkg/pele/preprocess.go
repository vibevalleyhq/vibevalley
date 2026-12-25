package pele

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

type preprocessed struct {
	Text         string
	Title        *string
	Config       DiagramConfig
	RawConfig    *YamlMap
	WithComments string
	LineOffset   int
}

func normalizeLineBreaks(text string) string {
	if !strings.ContainsRune(text, '\r') {
		return text
	}
	var out strings.Builder
	out.Grow(len(text))
	for i := 0; i < len(text); i++ {
		if text[i] == '\r' {
			if i+1 < len(text) && text[i+1] == '\n' {
				i++
			}
			out.WriteByte('\n')
		} else {
			out.WriteByte(text[i])
		}
	}
	return out.String()
}

func cleanupComments(text string, steps *[][]intEdit) string {
	without := text
	if strings.Contains(text, "%%") {
		without = removeCommentLines(text, steps)
	}
	trimmed := strings.TrimLeftFunc(without, unicode.IsSpace)
	dropped := len(without) - len(trimmed)
	if steps != nil {
		*steps = append(*steps, []intEdit{{From: 0, To: dropped, Length: 0}})
	}
	return trimmed
}

func removeCommentLines(text string, steps *[][]intEdit) string {
	var out strings.Builder
	out.Grow(len(text))
	var edits []intEdit
	i := 0
	last := 0
	for i < len(text) {
		lineStart := i
		lineEnd := len(text)
		if rel := strings.IndexByte(text[i:], '\n'); rel >= 0 {
			lineEnd = i + rel
		}
		next := lineEnd
		if lineEnd < len(text) {
			next = lineEnd + 1
		}
		line := text[lineStart:lineEnd]
		trimmed := strings.TrimLeftFunc(line, unicode.IsSpace)
		if after, ok := strings.CutPrefix(trimmed, "%%"); ok && !strings.HasPrefix(after, "{") && after != "" {
			out.WriteString(text[last:lineStart])
			edits = append(edits, intEdit{From: lineStart, To: next, Length: 0})
			last = next
		}
		i = next
	}
	if steps != nil {
		*steps = append(*steps, edits)
	}
	if last == 0 {
		return text
	}
	out.WriteString(text[last:])
	return out.String()
}

type frontMatter struct {
	indent string
	body   string
	length int
}

func matchFrontMatter(text string) (*frontMatter, bool) {
	cursor := 0
	for cursor < len(text) {
		r, sz := utf8.DecodeRuneInString(text[cursor:])
		if unicode.IsSpace(r) && r != '\n' && r != '\r' {
			cursor += sz
		} else {
			break
		}
	}
	indent := text[:cursor]
	if !strings.HasPrefix(text[cursor:], "---") {
		return nil, false
	}
	var openingEnds []int
	i := cursor + 3
	for i < len(text) {
		r, sz := utf8.DecodeRuneInString(text[i:])
		if !unicode.IsSpace(r) {
			break
		}
		if r == '\n' || r == '\r' {
			openingEnds = append(openingEnds, i)
		}
		i += sz
	}
	if len(openingEnds) == 0 {
		return nil, false
	}
	fence := indent + "---"
	closingEnd := func(at int) (int, bool) {
		if at >= len(text) {
			return 0, false
		}
		r, _ := utf8.DecodeRuneInString(text[at:])
		if r != '\n' && r != '\r' {
			return 0, false
		}
		afterNL := at + 1
		if afterNL > len(text) || !strings.HasPrefix(text[afterNL:], fence) {
			return 0, false
		}
		last := -1
		j := afterNL + len(fence)
		for j < len(text) {
			c, sz := utf8.DecodeRuneInString(text[j:])
			if !unicode.IsSpace(c) {
				break
			}
			if c == '\n' || c == '\r' {
				last = j
			}
			j += sz
		}
		if last < 0 {
			return 0, false
		}
		return last, true
	}
	needle := "\n" + fence
	lastFence := -1
	searchEnd := len(text)
	for {
		idx := strings.LastIndex(text[:searchEnd], needle)
		if idx < 0 || idx <= openingEnds[0] {
			break
		}
		if _, ok := closingEnd(idx); ok {
			lastFence = idx
			break
		}
		searchEnd = idx
	}
	if lastFence < 0 {
		return nil, false
	}
	openingEnd := openingEnds[0]
	for _, cand := range openingEnds {
		if cand < lastFence {
			openingEnd = cand
		}
	}
	bodyStart := openingEnd + 1
	searchFrom := max(bodyStart-1, 0)
	for searchFrom <= lastFence {
		rel := strings.Index(text[searchFrom:], needle)
		if rel < 0 {
			break
		}
		idx := searchFrom + rel
		if idx > lastFence {
			break
		}
		if idx >= bodyStart {
			if end, ok := closingEnd(idx); ok {
				return &frontMatter{
					indent: indent,
					body:   text[bodyStart:idx],
					length: end + 1,
				}, true
			}
		}
		searchFrom = idx + 1
	}
	return nil, false
}

func normalizeHTMLAttrQuotes(text string) string {
	lastClose := strings.LastIndexByte(text, '>')
	if lastClose < 0 || !strings.ContainsRune(text[:lastClose], '<') {
		return text
	}
	prefix := text[:lastClose+1]
	var out strings.Builder
	out.Grow(len(text))
	for i := 0; i < len(prefix); {
		if prefix[i] == '<' {
			if closeIdx, ok := writeNormalizedHTMLTag(&out, prefix, i); ok {
				i = closeIdx + 1
				continue
			}
		}
		r, sz := utf8.DecodeRuneInString(prefix[i:])
		out.WriteRune(r)
		i += sz
	}
	out.WriteString(text[lastClose+1:])
	return out.String()
}

func writeNormalizedHTMLTag(out *strings.Builder, prefix string, i int) (int, bool) {
	j := i + 1
	for j < len(prefix) && isWord(rune(prefix[j])) {
		j++
	}
	if j <= i+1 {
		return 0, false
	}
	rel := strings.IndexByte(prefix[j:], '>')
	if rel < 0 {
		return 0, false
	}
	closeIdx := j + rel
	out.WriteString(prefix[i:j])
	attrs := prefix[j:closeIdx]
	for k := 0; k < len(attrs); {
		if attrs[k] == '=' && k+1 < len(attrs) && attrs[k+1] == '"' {
			if qrel := strings.IndexByte(attrs[k+2:], '"'); qrel >= 0 {
				out.WriteString("='")
				out.WriteString(attrs[k+2 : k+2+qrel])
				out.WriteByte('\'')
				k = k + 2 + qrel + 1
				continue
			}
		}
		r, sz := utf8.DecodeRuneInString(attrs[k:])
		out.WriteRune(r)
		k += sz
	}
	out.WriteByte('>')
	return closeIdx, true
}

func extractDirectives(text string, rawConfig *YamlMap, steps *[][]intEdit) string {
	if !strings.Contains(text, "%%{") {
		return text
	}
	var out strings.Builder
	out.Grow(len(text))
	var edits []intEdit
	cursor := 0
	for {
		rel := strings.Index(text[cursor:], "%%{")
		if rel < 0 {
			break
		}
		start := cursor + rel
		innerStart := start + 3
		innerEnd := len(text)
		end := len(text)
		if r := strings.Index(text[innerStart:], "}%%"); r >= 0 {
			innerEnd = innerStart + r
			end = innerEnd + 3
		}
		body := strings.TrimSpace(text[innerStart:innerEnd])
		parseDirectiveBody(body, rawConfig)
		out.WriteString(text[cursor:start])
		edits = append(edits, intEdit{From: start, To: end, Length: 0})
		cursor = end
	}
	out.WriteString(text[cursor:])
	if steps != nil {
		*steps = append(*steps, edits)
	}
	return out.String()
}

func parseDirectiveBody(body string, rawConfig *YamlMap) {
	normalized := strings.ReplaceAll(body, "'", "\"")
	i := 0
	for i < len(normalized) && isWord(rune(normalized[i])) {
		i++
	}
	if i == 0 {
		return
	}
	kind := normalized[:i]
	if strings.EqualFold(kind, "wrap") {
		rawConfig.Set("wrap", yamlBoolVal(true))
		return
	}
	if strings.EqualFold(kind, "init") || strings.EqualFold(kind, "initialize") {
		rest := strings.TrimSpace(normalized[i:])
		rest = strings.TrimSpace(strings.TrimPrefix(rest, ":"))
		if rest != "" {
			if val, err := parseJSONToYAML(rest); err == nil {
				if m, ok := val.AsMap(); ok {
					mergeYAMLMaps(rawConfig, m)
				}
			}
		}
	}
}

func preprocess(source string) (preprocessed, *Error) {
	return preprocessWithSteps(source, nil)
}

func preprocessWithSteps(source string, steps *[][]intEdit) (preprocessed, *Error) {
	text := normalizeLineBreaks(source)
	text = normalizeHTMLAttrQuotes(text)

	rawConfig := newYamlMap()
	var title *string
	lineOffset := 0

	if strings.Contains(text, "---") {
		if front, ok := matchFrontMatter(text); ok {
			body := front.body
			if front.indent != "" {
				lines := strings.Split(body, "\n")
				for i, l := range lines {
					lines[i] = strings.TrimPrefix(l, front.indent)
				}
				body = strings.Join(lines, "\n")
			}
			parsed, err := parseYAML(body)
			if err != nil {
				return preprocessed{}, newError(fmt.Sprintf("Front matter is not valid YAML. %s", err.Error()), ErrorSyntax)
			}
			if m, ok := parsed.AsMap(); ok {
				if t, ok := m.Get("title"); ok && t.IsTruthy() {
					s := t.ToDisplayString()
					title = &s
				}
				if cfgVal, ok := m.Get("config"); ok {
					if cfgMap, ok := cfgVal.AsMap(); ok {
						mergeYAMLMaps(rawConfig, cfgMap)
					}
				}
				if dm, ok := m.Get("displayMode"); ok && dm.IsTruthy() {
					var ganttMap *YamlMap
					if cur := rawConfig.GetPtr("gantt"); cur != nil && cur.Kind == YamlMapKind && cur.Map != nil {
						ganttMap = cur.Map
					} else {
						ganttMap = newYamlMap()
						rawConfig.Set("gantt", yamlMapVal(ganttMap))
					}
					ganttMap.Set("displayMode", yamlStrVal(dm.ToDisplayString()))
				}
			}
			lineOffset = strings.Count(text[:front.length], "\n")
			text = text[front.length:]
			if steps != nil {
				*steps = append(*steps, []intEdit{{From: 0, To: front.length, Length: 0}})
			}
		}
	}

	text = extractDirectives(text, rawConfig, steps)
	cleaned := cleanupComments(text, nil)
	cfg := diagramConfigFromYAMLMap(rawConfig)
	return preprocessed{
		Text:         cleaned,
		Title:        title,
		Config:       cfg,
		RawConfig:    rawConfig,
		WithComments: text,
		LineOffset:   lineOffset,
	}, nil
}

func findPreprocessLineEnd(text string, from int) int {
	for i := from; i < len(text); {
		r, sz := utf8.DecodeRuneInString(text[i:])
		if isLineEnd(r) {
			return i
		}
		i += sz
	}
	return len(text)
}

func dropColorSemicolons(text, keyword string, steps *[][]intEdit) string {
	var edits []intEdit
	from := strings.Index(text, keyword)
	if from < 0 {
		if steps != nil {
			*steps = append(*steps, edits)
		}
		return text
	}
	var out strings.Builder
	out.Grow(len(text))
	last := 0
	for {
		lineEnd := findPreprocessLineEnd(text, from)
		afterColon := false
		hash := -1
		for i := from + len(keyword); i < lineEnd; {
			r, sz := utf8.DecodeRuneInString(text[i:])
			if r == ':' {
				afterColon = true
			} else if r == '#' {
				if afterColon {
					hash = i
					break
				}
			} else if isSpace(r) {
				afterColon = false
			}
			i += sz
		}
		if hash >= 0 {
			if semi := strings.LastIndexByte(text[:lineEnd], ';'); semi > hash {
				edits = append(edits, intEdit{From: semi, To: semi + 1, Length: 0})
				out.WriteString(text[last:semi])
				last = semi + 1
			}
		}
		if lineEnd >= len(text) {
			break
		}
		_, sz := utf8.DecodeRuneInString(text[lineEnd:])
		nextStart := lineEnd + sz
		if nextStart >= len(text) {
			break
		}
		rel := strings.Index(text[nextStart:], keyword)
		if rel < 0 {
			break
		}
		from = nextStart + rel
	}
	if steps != nil {
		*steps = append(*steps, edits)
	}
	if last == 0 {
		return text
	}
	out.WriteString(text[last:])
	return out.String()
}

// EncodeEntities encodes Mermaid `#name;` / `#35;` codes behind placeholders so `#` and `;` survive lexing.
func encodeEntities(text string, steps *[][]intEdit) string {
	if !strings.ContainsRune(text, '#') {
		return text
	}
	t1 := dropColorSemicolons(text, "style", steps)
	t2 := dropColorSemicolons(t1, "classDef", steps)
	var edits []intEdit
	var out strings.Builder
	out.Grow(len(t2))
	i := 0
	last := 0
	for i < len(t2) {
		if t2[i] == '#' {
			j := i + 1
			for j < len(t2) && isWord(rune(t2[j])) {
				j++
			}
			if j > i+1 && j < len(t2) && t2[j] == ';' {
				inner := t2[i+1 : j]
				rest := strings.TrimPrefix(inner, "+")
				isInt := len(rest) > 0
				for k := 0; k < len(rest); k++ {
					if rest[k] < '0' || rest[k] > '9' {
						isInt = false
						break
					}
				}
				prefix := "ﬂ°"
				if isInt {
					prefix = "ﬂ°°"
				}
				code := prefix + inner + "¶ß"
				out.WriteString(t2[last:i])
				out.WriteString(code)
				edits = append(edits, intEdit{From: i, To: j + 1, Length: len(code)})
				i = j + 1
				last = i
				continue
			}
		}
		i++
	}
	if steps != nil {
		*steps = append(*steps, edits)
	}
	if last == 0 {
		return t2
	}
	out.WriteString(t2[last:])
	return out.String()
}
