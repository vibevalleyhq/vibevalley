package pele

import "strings"

// StreamingMermaidPrefix is a repaired Mermaid prefix ready for progressive streaming layout.
type StreamingMermaidPrefix struct {
	Source            string
	CompleteLines     int
	SyntheticClosures int
}

type openBlock uint8

const (
	openBlockEnd openBlock = iota
	openBlockBrace
)

type headerFamily uint8

const (
	headerFlowchart headerFamily = iota
	headerSequence
	headerState
	headerClass
	headerEr
	headerOther
)

// RepairStreamingPrefix repairs a streaming Mermaid source prefix up to the last complete `\n`-terminated line.
func RepairStreamingPrefix(source string) (StreamingMermaidPrefix, bool) {
	lastNL := strings.LastIndexByte(source, '\n')
	if lastNL < 0 {
		return StreamingMermaidPrefix{}, false
	}
	complete := source[:lastNL]
	rawLines := strings.Split(strings.ReplaceAll(complete, "\r\n", "\n"), "\n")

	for len(rawLines) > 0 && isStreamBlankOrComment(rawLines[len(rawLines)-1]) {
		rawLines = rawLines[:len(rawLines)-1]
	}
	if len(rawLines) == 0 {
		return StreamingMermaidPrefix{}, false
	}

	bodyStart := 0
	for bodyStart < len(rawLines) && isStreamBlankOrComment(rawLines[bodyStart]) {
		bodyStart++
	}
	if bodyStart < len(rawLines) && strings.TrimSpace(rawLines[bodyStart]) == "---" {
		closed := -1
		for i := bodyStart + 1; i < len(rawLines); i++ {
			if strings.TrimSpace(rawLines[i]) == "---" {
				closed = i
				break
			}
		}
		if closed < 0 {
			return StreamingMermaidPrefix{}, false
		}
		bodyStart = closed + 1
		for bodyStart < len(rawLines) && isStreamBlankOrComment(rawLines[bodyStart]) {
			bodyStart++
		}
	}

	if bodyStart >= len(rawLines) {
		return StreamingMermaidPrefix{}, false
	}
	family, ok := classifyStreamHeader(strings.TrimSpace(rawLines[bodyStart]))
	if !ok {
		return StreamingMermaidPrefix{}, false
	}

	keptEnd := len(rawLines)
	for round := 0; round < 3; round++ {
		for keptEnd > bodyStart+1 && isStreamBlankOrComment(rawLines[keptEnd-1]) {
			keptEnd--
		}
		if keptEnd <= bodyStart+1 {
			break
		}
		tail := strings.TrimSpace(rawLines[keptEnd-1])
		if isStreamDanglingTail(tail, family) {
			keptEnd--
		} else {
			break
		}
	}

	bodyCount := 0
	for _, l := range rawLines[bodyStart+1 : keptEnd] {
		if !isStreamBlankOrComment(l) {
			bodyCount++
		}
	}
	if bodyCount == 0 {
		return StreamingMermaidPrefix{}, false
	}

	kept := rawLines[:keptEnd]
	var stack []openBlock
	for _, rawLine := range kept[bodyStart+1:] {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "%%") {
			continue
		}
		stack = updateStreamBlockStack(stack, trimmed, family)
	}

	var out strings.Builder
	out.Grow(len(complete) + len(stack)*6 + 2)
	for idx, line := range kept {
		if idx > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(line)
	}
	syntheticClosures := len(stack)
	for i := len(stack) - 1; i >= 0; i-- {
		out.WriteByte('\n')
		if stack[i] == openBlockEnd {
			out.WriteString("end")
		} else {
			out.WriteByte('}')
		}
	}
	return StreamingMermaidPrefix{
		Source:            out.String(),
		CompleteLines:     len(kept),
		SyntheticClosures: syntheticClosures,
	}, true
}

func isStreamBlankOrComment(line string) bool {
	t := strings.TrimSpace(line)
	return t == "" || strings.HasPrefix(t, "%%")
}

func classifyStreamHeader(trimmed string) (headerFamily, bool) {
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return 0, false
	}
	lower := strings.ToLower(fields[0])
	switch {
	case lower == "flowchart" || lower == "flowchart-v2" || lower == "flowchart-elk" || lower == "graph":
		return headerFlowchart, true
	case lower == "sequencediagram":
		return headerSequence, true
	case strings.HasPrefix(lower, "statediagram"):
		return headerState, true
	case strings.HasPrefix(lower, "classdiagram"):
		return headerClass, true
	case lower == "erdiagram":
		return headerEr, true
	default:
		switch lower {
		case "gantt", "timeline", "kanban", "gitgraph", "mindmap", "pie", "quadrantchart",
			"xychart-beta", "xychart", "journey", "sankey-beta", "sankey", "block-beta", "block",
			"architecture-beta", "architecture", "c4context", "c4container", "c4component",
			"c4dynamic", "c4deployment", "requirementdiagram", "radar-beta", "packet-beta",
			"treemap-beta", "treemap", "venn", "venn-beta", "swimlane", "swimlane-beta",
			"agentflow", "agentflow-beta", "cynefin-beta", "wardley-beta", "usecase-beta",
			"ishikawa-beta", "ishikawa", "treeview-beta", "eventmodeling", "info",
			"railroad-beta", "railroad-ebnf-beta", "railroad-abnf-beta", "railroad-peg-beta":
			return headerOther, true
		}
	}
	return 0, false
}

func firstKeyword(trimmed string) string {
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return ""
	}
	return strings.ToLower(fields[0])
}

func opensEndBlock(trimmed string, family headerFamily) bool {
	kw := firstKeyword(trimmed)
	switch family {
	case headerSequence:
		switch kw {
		case "loop", "alt", "opt", "par", "critical", "break", "rect", "box":
			return true
		}
		return false
	default:
		return kw == "subgraph"
	}
}

func isBranchDivider(trimmed string, family headerFamily) bool {
	if family != headerSequence {
		return false
	}
	switch firstKeyword(trimmed) {
	case "else", "and", "option":
		return true
	}
	return false
}

func lineBraceDelta(trimmed string) (int, int) {
	opens, closes := 0, 0
	inQuotes := false
	prevEscape := false
	for _, ch := range trimmed {
		if prevEscape {
			prevEscape = false
			continue
		}
		if ch == '\\' && inQuotes {
			prevEscape = true
			continue
		}
		if ch == '"' {
			inQuotes = !inQuotes
			continue
		}
		if !inQuotes {
			if ch == '{' {
				opens++
			} else if ch == '}' {
				closes++
			}
		}
	}
	return opens, closes
}

func updateStreamBlockStack(stack []openBlock, trimmed string, family headerFamily) []openBlock {
	if strings.EqualFold(trimmed, "end") {
		for i := len(stack) - 1; i >= 0; i-- {
			if stack[i] == openBlockEnd {
				return append(stack[:i], stack[i+1:]...)
			}
		}
		return stack
	}
	if opensEndBlock(trimmed, family) {
		return append(stack, openBlockEnd)
	}
	if family == headerClass || family == headerEr || family == headerState {
		opens, closes := lineBraceDelta(trimmed)
		if opens > closes {
			for k := 0; k < opens-closes; k++ {
				stack = append(stack, openBlockBrace)
			}
		} else if closes > opens {
			for k := 0; k < closes-opens; k++ {
				for i := len(stack) - 1; i >= 0; i-- {
					if stack[i] == openBlockBrace {
						stack = append(stack[:i], stack[i+1:]...)
						break
					}
				}
			}
		}
	}
	return stack
}

func hasUnbalancedQuotes(trimmed string) bool {
	inQuotes := false
	prevEscape := false
	for _, ch := range trimmed {
		if prevEscape {
			prevEscape = false
			continue
		}
		if ch == '\\' && inQuotes {
			prevEscape = true
			continue
		}
		if ch == '"' {
			inQuotes = !inQuotes
		}
	}
	return inQuotes
}

func isStreamDanglingTail(trimmed string, family headerFamily) bool {
	if opensEndBlock(trimmed, family) || isBranchDivider(trimmed, family) {
		return true
	}
	if (family == headerClass || family == headerEr || family == headerState) && strings.HasSuffix(trimmed, "{") {
		return true
	}
	if hasUnbalancedQuotes(trimmed) {
		return true
	}
	if family == headerFlowchart || family == headerState || family == headerClass {
		for _, suffix := range []string{"-->", "---", "-.->", "==>", "-->|", "--->", "--x", "--o", "<-->", ":::", "direction"} {
			if strings.HasSuffix(trimmed, suffix) {
				return true
			}
		}
	}
	if family == headerSequence && strings.HasSuffix(trimmed, ":") && !strings.Contains(trimmed, "->>") && !strings.Contains(trimmed, "-->") {
		return true
	}
	return false
}
