package shiki

import (
	"strings"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v2"
)

const maxTokenizeLineLen = 16 * 1024

// Token is a single syntax-highlighted slice inside a HighlightedLine.
type Token struct {
	// Text is the token substring within the line.
	Text string `json:"text"`
	// Start and End are UTF-8 byte offsets within HighlightedLine.Text.
	Start int `json:"start"`
	End   int `json:"end"`
	// Color is the resolved foreground color (valid when HasColor is true).
	Color    RGBA `json:"color"`
	HasColor bool `json:"hasColor,omitempty"`
	// BgColor is an optional token-specific background color (valid when HasBgColor is true).
	BgColor    RGBA `json:"bgColor"`
	HasBgColor bool `json:"hasBgColor,omitempty"`
	// FontStyle holds Bold / Italic / Underline / Strikethrough flags.
	FontStyle FontStyle `json:"fontStyle,omitempty"`
	// TokenType holds the semantic token category.
	TokenType TokenType `json:"tokenType"`
}

// HighlightedLine holds one source line (without trailing line break) and its styled tokens.
type HighlightedLine struct {
	Text   string  `json:"text"`
	Tokens []Token `json:"tokens,omitempty"`
}

// HighlightedCode is the highlighted representation of a code block ready for GPU UI rendering.
type HighlightedCode struct {
	Lines       []HighlightedLine `json:"lines"`
	ThemeName   string            `json:"themeName"`
	Language    string            `json:"language"`
	Foreground  RGBA              `json:"foreground"`
	Background  RGBA              `json:"background"`
	Highlighted bool              `json:"highlighted"`
}

func plainHighlightedCode(code, lang string, theme *Theme) *HighlightedCode {
	rawLines := SplitLines(code)
	lines := make([]HighlightedLine, len(rawLines))
	for i, rl := range rawLines {
		var toks []Token
		if rl.Text != "" {
			toks = []Token{{
				Text:      rl.Text,
				Start:     0,
				End:       len(rl.Text),
				Color:     theme.Foreground,
				HasColor:  !theme.Foreground.IsZero(),
				FontStyle: FontNone,
				TokenType: TokenPlain,
			}}
		}
		lines[i] = HighlightedLine{
			Text:   rl.Text,
			Tokens: toks,
		}
	}
	if lang == "" {
		lang = "plaintext"
	}
	return &HighlightedCode{
		Lines:       lines,
		ThemeName:   theme.Name,
		Language:    lang,
		Foreground:  theme.Foreground,
		Background:  theme.Background,
		Highlighted: false,
	}
}

// tokenizeToLines runs a chroma.Lexer over code and maps tokens onto exact input lines.
// Also returns per-line ground-state markers when used by StreamHighlighter.
func tokenizeToLines(code string, lexer chroma.Lexer, theme *Theme) ([]HighlightedLine, bool) {
	lines, _, ok := tokenizeToLinesWithState(code, lexer, theme)
	return lines, ok
}

func tokenizeToLinesWithState(code string, lexer chroma.Lexer, theme *Theme) (out []HighlightedLine, ground []bool, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			out = nil
			ground = nil
			ok = false
		}
	}()
	rawLines := SplitLines(code)
	if len(rawLines) == 0 {
		return nil, nil, true
	}

	// Normalize CRLF/CR to LF for Chroma tokenization while keeping exact line texts.
	norm := code
	if strings.IndexByte(code, '\r') >= 0 {
		norm = strings.ReplaceAll(strings.ReplaceAll(code, "\r\n", "\n"), "\r", "\n")
	}

	// Guard against single pathological ultra-long lines stalling regexes.
	for _, rl := range rawLines {
		if len(rl.Text) > maxTokenizeLineLen {
			return plainLinesWithGround(rawLines, theme), makeTrueSlice(len(rawLines)), true
		}
	}

	iter, err := lexer.Tokenise(&chroma.TokeniseOptions{State: "root", EnsureLF: true}, norm)
	if err != nil {
		return nil, nil, false
	}

	out = make([]HighlightedLine, len(rawLines))
	ground = make([]bool, len(rawLines))
	for i, rl := range rawLines {
		out[i] = HighlightedLine{Text: rl.Text}
		ground[i] = true
	}

	lineIdx := 0
	lineCol := 0
	var lastNonWSType chroma.TokenType

	for tok := iter(); tok != chroma.EOF; tok = iter() {
		if tok.Value == "" {
			continue
		}
		fg, hasFg, bg, hasBg, fs := theme.ResolveTokenStyle(tok.Type)
		tt := mapChromaTokenType(tok.Type)

		val := tok.Value
		for len(val) > 0 && lineIdx < len(out) {
			nl := strings.IndexByte(val, '\n')
			var seg string
			hasNewline := nl >= 0
			if hasNewline {
				seg = val[:nl]
				val = val[nl+1:]
			} else {
				seg = val
				val = ""
			}

			if seg != "" {
				lineText := out[lineIdx].Text
				if lineCol < len(lineText) {
					end := min(lineCol+len(seg), len(lineText))
					if end > lineCol && validUTF8Slice(lineText, lineCol, end) {
						appendStyledToken(&out[lineIdx].Tokens, Token{
							Text:       lineText[lineCol:end],
							Start:      lineCol,
							End:        end,
							Color:      fg,
							HasColor:   hasFg,
							BgColor:    bg,
							HasBgColor: hasBg,
							FontStyle:  fs,
							TokenType:  tt,
						})
					}
					lineCol = end
				}
				if strings.TrimSpace(seg) != "" {
					lastNonWSType = tok.Type
				}
			}

			if hasNewline {
				// Record whether the token spanning the newline is an open multiline construct.
				if isMultilineContinuationToken(tok.Type, seg, val) || isMultilineContinuationType(lastNonWSType) && isOpenMultilineDelimiter(out[lineIdx].Text) {
					ground[lineIdx] = false
				}
				lineIdx++
				lineCol = 0
				lastNonWSType = chroma.EOFType
			}
		}
	}

	// Check final line for open multiline construct.
	if lineIdx < len(out) && isOpenMultilineDelimiter(out[lineIdx].Text) {
		ground[lineIdx] = false
	}

	return out, ground, true
}

func isMultilineContinuationToken(ct chroma.TokenType, segBeforeNL, remainingInToken string) bool {
	if !isMultilineContinuationType(ct) {
		return false
	}
	// If the same multiline token continues across the newline (remainingInToken != ""),
	// or if it's a multiline comment/string/doc/heredoc token crossing a newline without closing.
	if remainingInToken != "" {
		return true
	}
	trimmed := strings.TrimSpace(segBeforeNL)
	if ct == chroma.CommentMultiline && !strings.HasSuffix(trimmed, "*/") && !strings.HasSuffix(trimmed, "-->") {
		return true
	}
	return false
}

func isMultilineContinuationType(ct chroma.TokenType) bool {
	switch ct {
	case chroma.CommentMultiline,
		chroma.LiteralStringDoc,
		chroma.LiteralStringHeredoc,
		chroma.LiteralStringBacktick,
		chroma.LiteralStringDouble,
		chroma.LiteralStringSingle,
		chroma.LiteralStringOther:
		return true
	default:
		return false
	}
}

// isOpenMultilineDelimiter conservatively detects common unclosed multiline delimiters
// on a single line so incremental checkpointing never splits inside them.
func isOpenMultilineDelimiter(line string) bool {
	if strings.Contains(line, "/*") && !strings.Contains(line[strings.LastIndex(line, "/*")+2:], "*/") {
		return true
	}
	if strings.Contains(line, "<!--") && !strings.Contains(line[strings.LastIndex(line, "<!--")+4:], "-->") {
		return true
	}
	if strings.Count(line, `"""`)%2 == 1 || strings.Count(line, `'''`)%2 == 1 {
		return true
	}
	if strings.Count(line, "`")%2 == 1 {
		return true
	}
	return false
}

func appendStyledToken(dst *[]Token, tok Token) {
	if tok.Text == "" {
		return
	}
	if n := len(*dst); n > 0 {
		prev := &(*dst)[n-1]
		if prev.End == tok.Start &&
			prev.Color == tok.Color &&
			prev.HasColor == tok.HasColor &&
			prev.BgColor == tok.BgColor &&
			prev.HasBgColor == tok.HasBgColor &&
			prev.FontStyle == tok.FontStyle &&
			prev.TokenType == tok.TokenType {
			prev.Text += tok.Text
			prev.End = tok.End
			return
		}
	}
	*dst = append(*dst, tok)
}

func validUTF8Slice(s string, start, end int) bool {
	if start < 0 || end > len(s) || start > end {
		return false
	}
	startOK := start == len(s) || utf8.RuneStart(s[start])
	endOK := end == len(s) || utf8.RuneStart(s[end])
	return startOK && endOK
}

func plainLinesWithGround(rawLines []LineSlice, theme *Theme) []HighlightedLine {
	lines := make([]HighlightedLine, len(rawLines))
	for i, rl := range rawLines {
		var toks []Token
		if rl.Text != "" {
			toks = []Token{{
				Text:      rl.Text,
				Start:     0,
				End:       len(rl.Text),
				Color:     theme.Foreground,
				HasColor:  !theme.Foreground.IsZero(),
				FontStyle: FontNone,
				TokenType: TokenPlain,
			}}
		}
		lines[i] = HighlightedLine{Text: rl.Text, Tokens: toks}
	}
	return lines
}

func makeTrueSlice(n int) []bool {
	s := make([]bool, n)
	for i := range s {
		s[i] = true
	}
	return s
}

func highlightedCodeBytes(code *HighlightedCode) int {
	if code == nil {
		return 64
	}
	total := 128 + len(code.ThemeName) + len(code.Language)
	for _, l := range code.Lines {
		total += len(l.Text) + 32 + len(l.Tokens)*64
	}
	return total
}

func plainSingleLine(text string, theme *Theme) HighlightedLine {
	if text == "" {
		return HighlightedLine{}
	}
	return HighlightedLine{
		Text: text,
		Tokens: []Token{{
			Text:      text,
			Start:     0,
			End:       len(text),
			Color:     theme.Foreground,
			HasColor:  !theme.Foreground.IsZero(),
			FontStyle: FontNone,
			TokenType: TokenPlain,
		}},
	}
}
