package trajectory

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var (
	exitCodeRe     = regexp.MustCompile(`^\s*Exit code:?\s*(-?\d+)\s*$`)
	backgroundIDRe = regexp.MustCompile(`(?i)running in (?:the )?background with ID:\s*([A-Za-z0-9_-]+)`)
)

func splitExitCode(output string) (*int64, string) {
	var code *int64
	lines := splitLines(output)
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		if code == nil {
			if m := exitCodeRe.FindStringSubmatch(line); len(m) == 2 {
				if parsed, err := strconv.ParseInt(m[1], 10, 64); err == nil {
					code = &parsed
					continue
				}
			}
		}
		kept = append(kept, line)
	}
	return code, strings.Join(kept, "\n")
}

func commandPreview(obj jsonObject, output *string, ok *bool) *ToolPreview {
	var rawCmd json.RawMessage
	for _, k := range []string{"command", "CommandLine", "cmd"} {
		if v, exists := obj[k]; exists {
			rawCmd = v
			break
		}
	}
	if len(rawCmd) == 0 {
		return nil
	}
	var command string
	if s, isStr := jsonStringValue(rawCmd); isStr {
		command = s
	} else if arr, isArr := jsonArrayValue(rawCmd); isArr {
		parts := make([]string, 0, len(arr))
		for _, item := range arr {
			if s, isStr := jsonStringValue(item); isStr {
				parts = append(parts, s)
			}
		}
		command = strings.Join(parts, " ")
	} else {
		return nil
	}

	background := obj.bool("run_in_background")
	rawOut := ""
	if output != nil {
		rawOut = *output
	}
	var shell *string
	if background {
		if m := backgroundIDRe.FindStringSubmatch(rawOut); len(m) == 2 {
			shell = new(m[1])
		}
	}
	cwd := obj.nonEmptyPtr("cwd", "workdir", "Cwd", "WorkDir")
	desc := obj.nonEmptyPtr("description", "toolSummary")
	return finishCommand(command, cwd, desc, background, shell, rawOut, ok)
}

func shellPreview(obj jsonObject, output *string, ok *bool) *ToolPreview {
	shell := obj.nonEmptyPtr("bash_id", "shell_id", "id")
	if shell == nil {
		return nil
	}
	rawOut := ""
	if output != nil {
		rawOut = *output
	}
	return finishCommand("", nil, nil, false, shell, rawOut, ok)
}

func finishCommand(command string, cwd, description *string, background bool, shell *string, raw string, ok *bool) *ToolPreview {
	exitCode, body := splitExitCode(raw)
	if exitCode == nil && ok != nil && *ok && !background {
		exitCode = new(int64(0))
	}
	lines, hidden := TerminalLines(body, CommandOutputLines)
	return &ToolPreview{
		Kind: ToolPreviewKindCommand,
		Command: &ToolPreviewCommand{
			Command:     command,
			Cwd:         cwd,
			Description: description,
			Background:  background,
			Shell:       shell,
			ExitCode:    exitCode,
			Output:      lines,
			HiddenLines: hidden,
		},
	}
}

type termStyle struct {
	hasColor bool
	color    TerminalColor
	bold     bool
	dim      bool
}

var baseTermColors = [8]TerminalColor{
	TerminalColorBlack,
	TerminalColorRed,
	TerminalColorGreen,
	TerminalColorYellow,
	TerminalColorBlue,
	TerminalColorMagenta,
	TerminalColorCyan,
	TerminalColorWhite,
}

var brightTermColors = [8]TerminalColor{
	TerminalColorBrightBlack,
	TerminalColorBrightRed,
	TerminalColorBrightGreen,
	TerminalColorBrightYellow,
	TerminalColorBrightBlue,
	TerminalColorBrightMagenta,
	TerminalColorBrightCyan,
	TerminalColorBrightWhite,
}

func termPalette(n uint16) (TerminalColor, bool) {
	if n <= 7 {
		return baseTermColors[n], true
	}
	if n <= 15 {
		return brightTermColors[n-8], true
	}
	return "", false
}

func applySGR(style *termStyle, params string) {
	var codes []uint16
	if params == "" {
		codes = []uint16{0}
	} else {
		start := 0
		for i := 0; i <= len(params); i++ {
			if i == len(params) || params[i] == ';' || params[i] == ':' {
				if v, err := strconv.ParseUint(params[start:i], 10, 16); err == nil {
					codes = append(codes, uint16(v))
				} else {
					codes = append(codes, 0)
				}
				start = i + 1
			}
		}
	}
	for i := 0; i < len(codes); i++ {
		c := codes[i]
		switch {
		case c == 0:
			*style = termStyle{}
		case c == 1:
			style.bold = true
		case c == 2:
			style.dim = true
		case c == 22:
			style.bold = false
			style.dim = false
		case c >= 30 && c <= 37:
			style.hasColor = true
			style.color = baseTermColors[c-30]
		case c >= 90 && c <= 97:
			style.hasColor = true
			style.color = brightTermColors[c-90]
		case c == 39:
			style.hasColor = false
			style.color = ""
		case c == 38:
			i += applySGRForegroundExt(style, codes, i)
		case c == 48:
			if i+1 < len(codes) && codes[i+1] == 5 {
				i += 2
			} else if i+1 < len(codes) && codes[i+1] == 2 {
				i += 4
			}
		}
	}
}

func applySGRForegroundExt(style *termStyle, codes []uint16, i int) int {
	if i+1 >= len(codes) {
		return 0
	}
	switch codes[i+1] {
	case 5:
		if i+2 < len(codes) {
			if col, ok := termPalette(codes[i+2]); ok {
				style.hasColor = true
				style.color = col
				return 2
			}
		}
		style.hasColor = false
		style.color = ""
		return 2
	case 2:
		style.hasColor = false
		style.color = ""
		return 4
	}
	return 0
}

type termLineBuilder struct {
	spans []TerminalSpan
}

func (lb *termLineBuilder) push(text string, style termStyle) {
	if text == "" {
		return
	}
	if n := len(lb.spans); n > 0 {
		last := &lb.spans[n-1]
		sameColor := (!style.hasColor && last.Color == nil) || (style.hasColor && last.Color != nil && *last.Color == style.color)
		if sameColor && last.Bold == style.bold && last.Dim == style.dim {
			last.Text += text
			return
		}
	}
	var col *TerminalColor
	if style.hasColor {
		col = new(style.color)
	}
	lb.spans = append(lb.spans, TerminalSpan{
		Text:  text,
		Color: col,
		Bold:  style.bold,
		Dim:   style.dim,
	})
}

// TerminalLines parses raw command output into styled lines: SGR colours and weights are read,
// other escape sequences dropped, and a bare \r starts its line over (progress bars).
// Keeps the last keep lines and returns how many earlier ones were hidden.
func TerminalLines(raw string, keep int) ([]TerminalLine, int64) {
	lines := make([]TerminalLine, 0)
	var line termLineBuilder
	var style termStyle
	var text strings.Builder
	runes := []rune(raw)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		switch {
		case c == '\x1b':
			line.push(text.String(), style)
			text.Reset()
			i = consumeEscapeSeq(runes, i, &style)
		case c == '\n':
			line.push(text.String(), style)
			text.Reset()
			spans := line.spans
			if spans == nil {
				spans = []TerminalSpan{}
			}
			lines = append(lines, TerminalLine{Spans: spans})
			line.spans = nil
		case c == '\r':
			if !(i+1 < len(runes) && runes[i+1] == '\n') {
				text.Reset()
				line.spans = nil
			}
		case c == '\t':
			text.WriteString("    ")
		case unicode.IsControl(c):
			// drop other control characters
		default:
			text.WriteRune(c)
		}
	}
	line.push(text.String(), style)
	if len(line.spans) > 0 {
		lines = append(lines, TerminalLine{Spans: line.spans})
	}
	for len(lines) > 0 {
		last := lines[len(lines)-1]
		allBlank := true
		for _, sp := range last.Spans {
			if strings.TrimSpace(sp.Text) != "" {
				allBlank = false
				break
			}
		}
		if !allBlank {
			break
		}
		lines = lines[:len(lines)-1]
	}
	paintPlainDiff(lines)
	hidden := 0
	if len(lines) > keep {
		hidden = len(lines) - keep
	}
	kept := make([]TerminalLine, len(lines)-hidden)
	copy(kept, lines[hidden:])
	return kept, int64(hidden)
}

func consumeEscapeSeq(runes []rune, i int, style *termStyle) int {
	if i+1 >= len(runes) {
		return i
	}
	i++
	switch runes[i] {
	case '[':
		var params strings.Builder
		var fin rune
		for i+1 < len(runes) {
			i++
			p := runes[i]
			if p >= 0x40 && p <= 0x7e {
				fin = p
				break
			}
			params.WriteRune(p)
		}
		if fin == 'm' {
			applySGR(style, params.String())
		}
	case ']':
		for i+1 < len(runes) {
			i++
			p := runes[i]
			if p == '\x07' {
				break
			}
			if p == '\x1b' && i+1 < len(runes) && runes[i+1] == '\\' {
				i++
				break
			}
		}
	}
	return i
}

func termLinePlainText(l TerminalLine) string {
	var b strings.Builder
	for _, s := range l.Spans {
		b.WriteString(s.Text)
	}
	return b.String()
}

func paintPlainDiff(lines []TerminalLine) {
	for _, l := range lines {
		for _, s := range l.Spans {
			if s.Color != nil {
				return
			}
		}
	}
	start := -1
	for i, l := range lines {
		t := termLinePlainText(l)
		if strings.HasPrefix(t, "diff --git ") || strings.HasPrefix(t, "@@ ") {
			start = i
			break
		}
	}
	if start < 0 {
		return
	}
	for i := start; i < len(lines); i++ {
		t := termLinePlainText(lines[i])
		var col *TerminalColor
		bold := false
		switch {
		case strings.HasPrefix(t, "diff --git ") || strings.HasPrefix(t, "index ") || strings.HasPrefix(t, "--- ") || strings.HasPrefix(t, "+++ "):
			bold = true
		case strings.HasPrefix(t, "@@"):
			col = new(TerminalColorCyan)
		case strings.HasPrefix(t, "+"):
			col = new(TerminalColorGreen)
		case strings.HasPrefix(t, "-"):
			col = new(TerminalColorRed)
		default:
			continue
		}
		lines[i].Spans = []TerminalSpan{{
			Text:  t,
			Color: col,
			Bold:  bold,
		}}
	}
}

func stripAnsiSGR(raw string) string {
	if !strings.ContainsRune(raw, '\x1b') {
		return raw
	}
	var out strings.Builder
	out.Grow(len(raw))
	runes := []rune(raw)
	for i := 0; i < len(runes); i++ {
		if runes[i] == '\x1b' && i+1 < len(runes) && runes[i+1] == '[' {
			i++
			for i+1 < len(runes) {
				i++
				if runes[i] >= '@' && runes[i] <= '~' {
					break
				}
			}
			continue
		}
		out.WriteRune(runes[i])
	}
	return out.String()
}
