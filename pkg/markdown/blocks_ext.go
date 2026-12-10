package markdown

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
)

const maxContainerDepth = 16

// AlertKind identifies a GitHub-style blockquote alert (`> [!NOTE]`, etc.).
type AlertKind string

const (
	AlertNote      AlertKind = "note"
	AlertTip       AlertKind = "tip"
	AlertImportant AlertKind = "important"
	AlertWarning   AlertKind = "warning"
	AlertCaution   AlertKind = "caution"
)

// KpiItem is one metric entry parsed from a ```kpi fenced block.
type KpiItem struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Delta string `json:"delta,omitempty"`
	Tone  string `json:"tone,omitempty"`
}

// CalloutFence is a decoded ```callout fenced block.
type CalloutFence struct {
	Tone  string `json:"tone,omitempty"`
	Title string `json:"title,omitempty"`
	Text  string `json:"text,omitempty"`
	Body  string `json:"body,omitempty"`
	Msg   string `json:"message,omitempty"`
}

// EffectiveText returns the first non-empty body field on CalloutFence.
func (c CalloutFence) EffectiveText() string {
	if strings.TrimSpace(c.Text) != "" {
		return c.Text
	}
	if strings.TrimSpace(c.Body) != "" {
		return c.Body
	}
	return c.Msg
}

// ParseKpiFence decodes a ```kpi fenced block (JSON object `{items:[...]}`, JSON array,
// or concise `Label: Value` lines).
func ParseKpiFence(raw string) ([]KpiItem, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, false
	}
	var env struct {
		Items []KpiItem `json:"items"`
	}
	if err := json.Unmarshal([]byte(trimmed), &env); err == nil && len(env.Items) > 0 {
		return env.Items, true
	}
	var items []KpiItem
	if err := json.Unmarshal([]byte(trimmed), &items); err == nil && len(items) > 0 {
		return items, true
	}
	for line := range strings.SplitSeq(trimmed, "\n") {
		l := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "-*•"))
		if l == "" {
			continue
		}
		label, rest, ok := strings.Cut(l, ":")
		if !ok {
			label, rest, ok = strings.Cut(l, "：")
		}
		if ok {
			label = strings.TrimSpace(label)
			rest = strings.TrimSpace(rest)
			if label != "" && rest != "" {
				items = append(items, KpiItem{Label: label, Value: rest})
			}
		}
	}
	if len(items) == 0 {
		return nil, false
	}
	return items, true
}

// ParseCalloutFence decodes a ```callout fenced block (JSON object or plain prose).
func ParseCalloutFence(raw string) (CalloutFence, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return CalloutFence{}, false
	}
	var parsed CalloutFence
	if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
		if strings.TrimSpace(parsed.EffectiveText()) != "" || strings.TrimSpace(parsed.Title) != "" {
			return parsed, true
		}
	}
	return CalloutFence{Text: trimmed}, true
}

// ExtractAlert detects a GitHub-style blockquote alert (`[!NOTE]`, `[!TIP]`, `[!IMPORTANT]`,
// `[!WARNING]`, `[!CAUTION]`) at the start of a blockquote's children and returns the alert kind
// along with the remaining body blocks.
func ExtractAlert(children []Block) (AlertKind, []Block, bool) {
	if len(children) == 0 || children[0].Kind != BlockParagraph || len(children[0].Inlines) == 0 {
		return "", nil, false
	}
	firstPlain := InlinesPlainText(children[0].Inlines)
	trimmed := strings.TrimSpace(firstPlain)
	for _, tag := range []struct {
		prefix string
		kind   AlertKind
	}{
		{"[!NOTE]", AlertNote},
		{"[!TIP]", AlertTip},
		{"[!IMPORTANT]", AlertImportant},
		{"[!WARNING]", AlertWarning},
		{"[!CAUTION]", AlertCaution},
	} {
		if strings.HasPrefix(strings.ToUpper(trimmed), tag.prefix) {
			var rest []Block
			firstInlines := stripAlertPrefixFromInlines(children[0].Inlines, tag.prefix)
			if len(firstInlines) > 0 {
				rest = append(rest, Block{
					Kind:    BlockParagraph,
					Inlines: firstInlines,
				})
			}
			rest = append(rest, children[1:]...)
			return tag.kind, rest, true
		}
	}
	return "", nil, false
}

func stripAlertPrefixFromInlines(inlines []Inline, prefix string) []Inline {
	if len(inlines) == 0 {
		return nil
	}
	out := append([]Inline(nil), inlines...)
	if out[0].Kind == InlineText {
		lead := strings.TrimLeft(out[0].Text, " \t")
		if len(lead) >= len(prefix) && strings.EqualFold(lead[:len(prefix)], prefix) {
			rem := strings.TrimLeft(lead[len(prefix):], " \t\r\n")
			if rem == "" {
				out = out[1:]
				if len(out) > 0 && (out[0].Kind == InlineSoftBreak || out[0].Kind == InlineHardBreak) {
					out = out[1:]
				}
			} else {
				out[0].Text = rem
			}
			return out
		}
	}
	plain := strings.TrimSpace(InlinesPlainText(inlines))
	if len(plain) > len(prefix) {
		after := strings.TrimSpace(plain[len(prefix):])
		if after != "" {
			return []Inline{{Kind: InlineText, Text: after}}
		}
	}
	return nil
}

// SplitStandaloneImages splits standalone `![alt](src)` lines out of BlockParagraph nodes
// (even when not separated by blank lines), while keeping `![[note:...]]` wikilink embeds in prose.
func SplitStandaloneImages(blocks []Block) []Block {
	if len(blocks) == 0 {
		return blocks
	}
	out := make([]Block, 0, len(blocks))
	for _, b := range blocks {
		switch b.Kind {
		case BlockParagraph:
			out = append(out, splitParagraphStandaloneImages(b)...)
		case BlockBlockquote:
			cp := b
			cp.Children = SplitStandaloneImages(b.Children)
			out = append(out, cp)
		case BlockDetails:
			cp := b
			cp.Children = SplitStandaloneImages(b.Children)
			out = append(out, cp)
		case BlockColumns:
			cp := b
			cols := make([]ColumnDef, len(b.Columns))
			for i, c := range b.Columns {
				cols[i] = ColumnDef{
					Width:    c.Width,
					Children: SplitStandaloneImages(c.Children),
				}
			}
			cp.Columns = cols
			out = append(out, cp)
		case BlockList:
			cp := b
			items := make([]ListItem, len(b.Items))
			for i, it := range b.Items {
				items[i] = ListItem{
					Task:    it.Task,
					Checked: it.Checked,
					Blocks:  SplitStandaloneImages(it.Blocks),
				}
			}
			cp.Items = items
			out = append(out, cp)
		default:
			out = append(out, b)
		}
	}
	return out
}

func splitParagraphStandaloneImages(b Block) []Block {
	hasImg := false
	for _, in := range b.Inlines {
		if in.Kind == InlineImage {
			hasImg = true
			break
		}
	}
	if !hasImg {
		return []Block{b}
	}
	// Group inlines into logical lines separated by SoftBreak/HardBreak.
	type lineGroup struct {
		inlines []Inline
		sep     *Inline
	}
	var lines []lineGroup
	var cur []Inline
	for _, in := range b.Inlines {
		if in.Kind == InlineSoftBreak || in.Kind == InlineHardBreak {
			sep := in
			lines = append(lines, lineGroup{inlines: cur, sep: &sep})
			cur = nil
		} else {
			cur = append(cur, in)
		}
	}
	lines = append(lines, lineGroup{inlines: cur})

	var out []Block
	var acc []Inline
	flushAcc := func() {
		if len(acc) == 0 {
			return
		}
		// Trim trailing break if any.
		for len(acc) > 0 && (acc[len(acc)-1].Kind == InlineSoftBreak || acc[len(acc)-1].Kind == InlineHardBreak) {
			acc = acc[:len(acc)-1]
		}
		if len(acc) > 0 {
			out = append(out, Block{Kind: BlockParagraph, Inlines: acc})
		}
		acc = nil
	}

	for _, lg := range lines {
		if img, ok := singleStandaloneImageLine(lg.inlines); ok {
			flushAcc()
			out = append(out, Block{Kind: BlockParagraph, Inlines: []Inline{img}})
			continue
		}
		if len(acc) > 0 {
			acc = append(acc, Inline{Kind: InlineSoftBreak})
		}
		acc = append(acc, lg.inlines...)
	}
	flushAcc()
	if len(out) == 0 {
		return []Block{b}
	}
	return out
}

func singleStandaloneImageLine(inlines []Inline) (Inline, bool) {
	var img Inline
	found := false
	for _, in := range inlines {
		switch in.Kind {
		case InlineImage:
			if found {
				return Inline{}, false
			}
			img = in
			found = true
		case InlineText:
			if strings.TrimSpace(in.Text) != "" {
				return Inline{}, false
			}
		default:
			return Inline{}, false
		}
	}
	return img, found
}

// --- Pre-segmentation for <details> and ::: columns ---

func (p *Parser) parseBlocksWithContainers(src []byte, depth int) []Block {
	if depth >= maxContainerDepth {
		return p.parseGoldmarkChunk(src)
	}
	normalized := strings.ReplaceAll(string(src), "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	var blocks []Block
	var chunk []string
	flushChunk := func() {
		if len(chunk) == 0 {
			return
		}
		joined := strings.Join(chunk, "\n")
		chunk = chunk[:0]
		if parsed := p.parseGoldmarkChunk([]byte(joined)); len(parsed) > 0 {
			blocks = append(blocks, parsed...)
		}
	}

	inFence := false
	fenceChar := byte(0)
	fenceLen := 0

	i := 0
	for i < len(lines) {
		line := lines[i]
		trimmed := strings.TrimSpace(line)

		if fc, fl, ok := matchFenceLine(trimmed); ok {
			if !inFence {
				inFence = true
				fenceChar = fc
				fenceLen = fl
			} else if fc == fenceChar && fl >= fenceLen && strings.TrimSpace(trimmed[fl:]) == "" {
				inFence = false
				fenceChar = 0
				fenceLen = 0
			}
			chunk = append(chunk, line)
			i++
			continue
		}

		if !inFence {
			if trimmed == "::: columns" || strings.HasPrefix(trimmed, "::: columns ") {
				flushChunk()
				colsBlock, nextIdx := p.parseColumnsContainer(lines, i, depth)
				if len(colsBlock.Columns) > 0 {
					blocks = append(blocks, colsBlock)
				}
				i = nextIdx
				continue
			}
			if afterDetails, ok := strings.CutPrefix(trimmed, "<details"); ok && isDetailsOpenTag(afterDetails) {
				flushChunk()
				detBlock, nextIdx := p.parseDetailsContainer(lines, i, afterDetails, depth)
				blocks = append(blocks, detBlock)
				i = nextIdx
				continue
			}
		}

		chunk = append(chunk, line)
		i++
	}
	flushChunk()
	return blocks
}

func isDetailsOpenTag(afterDetails string) bool {
	if afterDetails == "" {
		return false
	}
	c := afterDetails[0]
	return c == '>' || c == ' ' || c == '\t'
}

func (p *Parser) parseDetailsContainer(lines []string, start int, afterDetails string, depth int) (Block, int) {
	open := false
	restTag := strings.TrimLeftFunc(afterDetails, unicode.IsSpace)
	if strings.HasPrefix(restTag, "open") {
		afterOpen := restTag[4:]
		if afterOpen == "" || afterOpen[0] == '>' || afterOpen[0] == ' ' || afterOpen[0] == '\t' || afterOpen[0] == '=' {
			open = true
		}
	}

	summary := ""
	// Check if <summary>...</summary> is on the same opening line.
	if _, tail, ok := strings.Cut(afterDetails, ">"); ok {
		inlineTail := strings.TrimSpace(tail)
		if s, ok := extractInlineSummary(inlineTail); ok {
			summary = s
		}
	}

	i := start + 1
	var body []string
	nest := 0
	inFence := false
	fenceChar := byte(0)
	fenceLen := 0

	for i < len(lines) {
		cur := lines[i]
		t := strings.TrimSpace(cur)
		i++

		if fc, fl, ok := matchFenceLine(t); ok {
			if !inFence {
				inFence = true
				fenceChar = fc
				fenceLen = fl
			} else if fc == fenceChar && fl >= fenceLen && strings.TrimSpace(t[fl:]) == "" {
				inFence = false
			}
			body = append(body, cur)
			continue
		}

		if !inFence {
			if after, ok := strings.CutPrefix(t, "<details"); ok && isDetailsOpenTag(after) {
				nest++
			} else if t == "</details>" {
				if nest == 0 {
					break
				}
				nest--
			} else if nest == 0 && summary == "" && len(body) == 0 {
				if s, ok := extractInlineSummary(t); ok {
					summary = s
					continue
				}
			}
		}
		body = append(body, cur)
	}

	var children []Block
	if len(body) > 0 {
		children = p.parseBlocksWithContainers([]byte(strings.Join(body, "\n")), depth+1)
	}
	return Block{
		Kind:     BlockDetails,
		Open:     open,
		Summary:  summary,
		Children: children,
	}, i
}

func extractInlineSummary(t string) (string, bool) {
	rest, ok := strings.CutPrefix(t, "<summary>")
	if !ok {
		return "", false
	}
	inner, ok := strings.CutSuffix(rest, "</summary>")
	if !ok {
		return "", false
	}
	return strings.TrimSpace(inner), true
}

func (p *Parser) parseColumnsContainer(lines []string, start int, depth int) (Block, int) {
	i := start + 1
	var columns []ColumnDef
	for i < len(lines) {
		colLine := strings.TrimSpace(lines[i])
		if colLine == "" {
			i++
			continue
		}
		if colLine == ":::" {
			i++
			break
		}
		if colLine == "::: column" || strings.HasPrefix(colLine, "::: column ") || strings.HasPrefix(colLine, "::: column{") {
			width := parseColumnWidth(colLine)
			i++
			colLines, next := takeColonFencedBody(lines, i)
			i = next
			var colChildren []Block
			if len(colLines) > 0 {
				colChildren = p.parseBlocksWithContainers([]byte(strings.Join(colLines, "\n")), depth+1)
			}
			columns = append(columns, ColumnDef{
				Width:    width,
				Children: colChildren,
			})
			continue
		}
		i++
	}
	return Block{
		Kind:    BlockColumns,
		Columns: columns,
	}, i
}

func takeColonFencedBody(lines []string, start int) ([]string, int) {
	var body []string
	depth := 0
	inFence := false
	fenceChar := byte(0)
	fenceLen := 0
	i := start
	for i < len(lines) {
		t := strings.TrimSpace(lines[i])
		if fc, fl, ok := matchFenceLine(t); ok {
			if !inFence {
				inFence = true
				fenceChar = fc
				fenceLen = fl
			} else if fc == fenceChar && fl >= fenceLen && strings.TrimSpace(t[fl:]) == "" {
				inFence = false
			}
			body = append(body, lines[i])
			i++
			continue
		}
		if !inFence {
			if t == ":::" {
				if depth == 0 {
					return body, i + 1
				}
				depth--
			} else if strings.HasPrefix(t, "::: ") && len(t) > 4 {
				depth++
			}
		}
		body = append(body, lines[i])
		i++
	}
	return body, i
}

func parseColumnWidth(header string) float64 {
	_, rest, ok := strings.Cut(header, "width=")
	if !ok {
		return 0
	}
	end := 0
	for end < len(rest) && ((rest[end] >= '0' && rest[end] <= '9') || rest[end] == '.' || rest[end] == '-') {
		end++
	}
	if end == 0 {
		return 0
	}
	v, err := strconv.ParseFloat(rest[:end], 64)
	if err != nil || v <= 0 {
		return 0
	}
	return v
}

func matchFenceLine(trimmed string) (byte, int, bool) {
	if len(trimmed) < 3 {
		return 0, 0, false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	// Backtick info strings cannot contain backticks.
	if ch == '`' && strings.IndexByte(trimmed[n:], '`') >= 0 {
		return 0, 0, false
	}
	return ch, n, true
}

// --- Table Code Span Pipe Escaping ---

// escapePipesInTableCodeSpans escapes unescaped `|` as `\|` inside matched backtick spans
// on lines that contain `|` outside fenced code blocks, so Goldmark's GFM table parser keeps
// `` | `a | b` | `` in a single cell.
func escapePipesInTableCodeSpans(src []byte) []byte {
	if !bytes.ContainsRune(src, '|') || !bytes.ContainsRune(src, '`') {
		return src
	}
	lines := strings.Split(string(src), "\n")
	changed := false
	inFence := false
	fenceChar := byte(0)
	fenceLen := 0

	for idx, line := range lines {
		trimmed := strings.TrimSpace(line)
		if fc, fl, ok := matchFenceLine(trimmed); ok {
			if !inFence {
				inFence = true
				fenceChar = fc
				fenceLen = fl
			} else if fc == fenceChar && fl >= fenceLen && strings.TrimSpace(trimmed[fl:]) == "" {
				inFence = false
			}
			continue
		}
		if inFence || !strings.ContainsRune(line, '|') || !strings.ContainsRune(line, '`') {
			continue
		}
		if escaped, ok := escapePipesInLineCodeSpans(line); ok {
			lines[idx] = escaped
			changed = true
		}
	}
	if !changed {
		return src
	}
	return []byte(strings.Join(lines, "\n"))
}

func escapePipesInLineCodeSpans(line string) (string, bool) {
	var out strings.Builder
	changed := false
	i := 0
	for i < len(line) {
		if line[i] != '`' {
			out.WriteByte(line[i])
			i++
			continue
		}
		tickLen := countByteRun(line, i, '`')
		closeIdx := findMatchingBackticks(line, i+tickLen, tickLen)
		if closeIdx < 0 {
			out.WriteString(line[i : i+tickLen])
			i += tickLen
			continue
		}
		out.WriteString(line[i : i+tickLen])
		inner := line[i+tickLen : closeIdx]
		for j := 0; j < len(inner); j++ {
			if inner[j] == '|' && !isPrecededByOddBackslashes(inner, j) {
				out.WriteString(`\|`)
				changed = true
			} else {
				out.WriteByte(inner[j])
			}
		}
		out.WriteString(line[closeIdx : closeIdx+tickLen])
		i = closeIdx + tickLen
	}
	if !changed {
		return line, false
	}
	return out.String(), true
}

func findMatchingBackticks(s string, start, tickLen int) int {
	i := start
	for i < len(s) {
		if s[i] == '`' {
			run := countByteRun(s, i, '`')
			if run == tickLen {
				return i
			}
			i += run
			continue
		}
		i++
	}
	return -1
}

func isPrecededByOddBackslashes(s string, idx int) bool {
	count := 0
	for j := idx - 1; j >= 0 && s[j] == '\\'; j-- {
		count++
	}
	return count%2 == 1
}
