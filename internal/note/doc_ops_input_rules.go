package note

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// MatchMarkdownInputRule matches Notion-style Markdown prefix shortcuts in a prose block.
// Returns (InputRuleResult, true) when matched. Either Block is set or SpecialDefaultType
// ("svgArtifact", "motionScene", "embed") is set when the caller should construct a rich block.
func MatchMarkdownInputRule(text, blockID string, onEnter bool) (InputRuleResult, bool) {
	makeBlock := func(kind protocol.BlockKind) (InputRuleResult, bool) {
		b := protocol.DocBlock{ID: blockID, Kind: kind}
		return InputRuleResult{Block: &b}, true
	}

	if rest, ok := stripPrefixSpace(text, "###"); ok {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 3, Text: rest}})
	}
	if rest, ok := stripPrefixSpace(text, "##"); ok {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 2, Text: rest}})
	}
	if rest, ok := stripPrefixSpace(text, "#"); ok {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 1, Text: rest}})
	}
	if rest, ok := stripTodoChecked(text); ok {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: true, Text: rest}})
	}
	if rest, ok := stripTodoUnchecked(text); ok {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: false, Text: rest}})
	}
	if rest, ok := stripPrefixSpace(text, "-"); ok {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: rest}})
	}
	if rest, ok := stripPrefixSpace(text, "*"); ok {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: rest}})
	}
	if rest, ok := stripPrefixSpace(text, "1."); ok {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeNumbered, Numbered: &protocol.BlockText{Text: rest}})
	}
	if rest, ok := stripPrefixSpace(text, ">"); ok {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeQuote, Quote: &protocol.BlockQuote{Text: rest}})
	}
	if text == "---" || text == "***" {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeDivider})
	}
	if text == "$$" || text == "$$ " {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeMath, Math: &protocol.BlockMath{Expression: "", Display: boolPtr(true)}})
	}

	var fenceLang string
	hasFence := false
	if text == "```" {
		fenceLang = ""
		hasFence = true
	} else if onEnter {
		trimmed := strings.TrimSpace(text)
		if lang, ok := strings.CutPrefix(trimmed, "```"); ok && isFenceLang(lang) {
			fenceLang = lang
			hasFence = true
		}
	} else if rest, ok := strings.CutPrefix(text, "```"); ok {
		wsIdx := strings.IndexFunc(rest, unicode.IsSpace)
		if wsIdx >= 0 {
			lang := rest[:wsIdx]
			_, size := utf8.DecodeRuneInString(rest[wsIdx:])
			tail := rest[wsIdx+size:]
			if tail == "" && isFenceLang(lang) {
				fenceLang = lang
				hasFence = true
			}
		}
	}

	if hasFence {
		trimmedLang := strings.TrimSpace(fenceLang)
		lower := strings.ToLower(trimmedLang)
		switch lower {
		case "mermaid":
			return makeBlock(protocol.BlockKind{
				Type:    protocol.BlockKindTypeDiagram,
				Diagram: &protocol.BlockDiagram{Source: "flowchart LR\n  A --> B"},
			})
		case "svg-artifact", "svgartifact":
			return InputRuleResult{SpecialDefaultType: "svgArtifact"}, true
		case "dolly":
			return InputRuleResult{SpecialDefaultType: "motionScene"}, true
		case "embed":
			return InputRuleResult{SpecialDefaultType: "embed"}, true
		default:
			lang := trimmedLang
			if lang == "" {
				lang = "plaintext"
			}
			return makeBlock(protocol.BlockKind{
				Type: protocol.BlockKindTypeCode,
				Code: &protocol.BlockCode{Language: &lang, Code: ""},
			})
		}
	}
	return InputRuleResult{}, false
}

func isInlineSpace(r rune) bool {
	return unicode.IsSpace(r) && r != '\n' && r != '\r'
}

func stripPrefixSpace(text, prefix string) (string, bool) {
	after, ok := strings.CutPrefix(text, prefix)
	if !ok || after == "" {
		return "", false
	}
	first, size := utf8.DecodeRuneInString(after)
	if !isInlineSpace(first) {
		return "", false
	}
	rest := after[size:]
	if strings.ContainsAny(rest, "\n\r") {
		return "", false
	}
	return rest, true
}

func stripTodoChecked(text string) (string, bool) {
	after, ok := strings.CutPrefix(text, "-")
	if !ok || after == "" {
		return "", false
	}
	first, size := utf8.DecodeRuneInString(after)
	if !isInlineSpace(first) {
		return "", false
	}
	rem := after[size:]
	var afterBox string
	if r, ok := strings.CutPrefix(rem, "[x]"); ok {
		afterBox = r
	} else if r, ok := strings.CutPrefix(rem, "[X]"); ok {
		afterBox = r
	} else {
		return "", false
	}
	if afterBox == "" {
		return "", false
	}
	sp, spSize := utf8.DecodeRuneInString(afterBox)
	if !isInlineSpace(sp) {
		return "", false
	}
	rest := afterBox[spSize:]
	if strings.ContainsAny(rest, "\n\r") {
		return "", false
	}
	return rest, true
}

func stripTodoUnchecked(text string) (string, bool) {
	rem := text
	if after, ok := strings.CutPrefix(text, "-"); ok {
		if after == "" {
			return "", false
		}
		first, size := utf8.DecodeRuneInString(after)
		if !isInlineSpace(first) {
			return "", false
		}
		rem = after[size:]
	}
	var afterBox string
	if r, ok := strings.CutPrefix(rem, "[]"); ok {
		afterBox = r
	} else if r, ok := strings.CutPrefix(rem, "["); ok {
		if r == "" {
			return "", false
		}
		sp, spSize := utf8.DecodeRuneInString(r)
		if !isInlineSpace(sp) {
			return "", false
		}
		tail, ok := strings.CutPrefix(r[spSize:], "]")
		if !ok {
			return "", false
		}
		afterBox = tail
	} else {
		return "", false
	}
	if afterBox == "" {
		return "", false
	}
	sp, spSize := utf8.DecodeRuneInString(afterBox)
	if !isInlineSpace(sp) {
		return "", false
	}
	rest := afterBox[spSize:]
	if strings.ContainsAny(rest, "\n\r") {
		return "", false
	}
	return rest, true
}

func isFenceLang(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !isASCIIAlnum(c) && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

// DetectSlashTrigger detects an active `/query` slash trigger before UTF-16 caretOffset (or end of text when nil).
func DetectSlashTrigger(text string, caretOffset *int) (SlashTrigger, bool) {
	head := text
	if caretOffset != nil {
		head = text[:UTF16ToByte(text, *caretOffset)]
	}
	slashByte := strings.LastIndexByte(head, '/')
	if slashByte < 0 {
		return SlashTrigger{}, false
	}
	afterSlash := head[slashByte+1:]
	for _, r := range afterSlash {
		if unicode.IsSpace(r) || r == '/' {
			return SlashTrigger{}, false
		}
	}
	if slashByte > 0 {
		prevRune, _ := utf8.DecodeLastRuneInString(head[:slashByte])
		if !unicode.IsSpace(prevRune) {
			return SlashTrigger{}, false
		}
	}
	return SlashTrigger{
		Query:        afterSlash,
		TriggerIndex: uint32(ByteToUTF16(text, slashByte)),
	}, true
}

// StripSlashTrigger removes the `/query` trigger spanning UTF-16 [triggerIndex, endIndex) from text.
func StripSlashTrigger(text string, triggerIndex int, endIndex *int) string {
	startByte := UTF16ToByte(text, triggerIndex)
	before := text[:startByte]
	u16Len := utf16Len(text)
	if endIndex == nil || *endIndex >= u16Len {
		return strings.TrimRightFunc(before, unicode.IsSpace)
	}
	endU16 := *endIndex
	if endU16 < triggerIndex {
		endU16 = triggerIndex
	}
	endByte := UTF16ToByte(text, endU16)
	after := text[endByte:]
	if after == "" {
		return strings.TrimRightFunc(before, unicode.IsSpace)
	}
	if strings.HasSuffix(before, " ") && strings.HasPrefix(after, " ") {
		return before[:len(before)-1] + after
	}
	return strings.TrimSpace(before + after)
}
