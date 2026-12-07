package termvt

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// IsDefaultTitle reports whether title is a noisy shell-generated default title
// such as user@host, bare paths, or shell binary names.
func IsDefaultTitle(title string) bool {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return true
	}
	if strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, "/") || trimmed == "~" {
		return true
	}
	bare := strings.TrimLeft(trimmed, "-")
	if idx := strings.LastIndexByte(bare, '/'); idx >= 0 {
		bare = bare[idx+1:]
	}
	switch bare {
	case "zsh", "bash", "sh", "fish", "nu", "pwsh", "login":
		return true
	}
	for _, tok := range strings.Fields(trimmed) {
		tok = strings.Trim(tok, "()[]:,")
		if strings.Contains(tok, "@") && !strings.HasPrefix(tok, "@") {
			u, h, ok := strings.Cut(tok, "@")
			if ok && u != "" && h != "" && !strings.Contains(u, "/") {
				return true
			}
		}
	}
	return false
}

// ResolveTerminalName selects the display title for a terminal tab:
// linkTitle wins, then cleaned OSC title, then canonical agent name, else fallbackShell.
func ResolveTerminalName(linkTitle, oscTitle, runningCommand string, status TerminalStatus, fallbackShell string) string {
	if trimmed := strings.TrimSpace(linkTitle); trimmed != "" && !IsDefaultTitle(trimmed) {
		return trimmed
	}
	if oscTitle != "" {
		if cleaned, ok := cleanOscSessionTitle(oscTitle, status.Agent, runningCommand); ok {
			return cleaned
		}
	}
	if status.IsCodingAgent() && status.Agent != "" {
		lbl := status.Label
		if lbl == "" {
			lbl = status.Agent
		}
		return AgentDisplayName(status.Agent, lbl)
	}
	return fallbackShell
}

func isSpinnerOrStatusGlyph(c rune) bool {
	if c >= 0x2800 && c <= 0x28FF {
		return true
	}
	switch c {
	case '\uFE0F',
		'✳', '✱', '✽', '✻', '✶', '✦', '✧',
		'●', '○', '◉', '◌', '◐', '◑', '◒', '◓',
		'▪', '▫', '▸', '▹', '›',
		'⏳', '⌛', '⚡', '✨', '🤖',
		'🟢', '🟡', '🔴', '🔵', '🟠', '⚪', '🟣',
		'✓', '✔', '✗', '✘':
		return true
	default:
		return false
	}
}

func stripLeadingGlyphs(s string) string {
	for {
		trimmed := strings.TrimLeftFunc(s, unicode.IsSpace)
		if trimmed == "" {
			return ""
		}
		r, size := utf8.DecodeRuneInString(trimmed)
		if isSpinnerOrStatusGlyph(r) {
			s = trimmed[size:]
		} else {
			return strings.TrimRightFunc(trimmed, unicode.IsSpace)
		}
	}
}

func startsWithCI(haystack, needle string) (string, bool) {
	if len(haystack) < len(needle) {
		return "", false
	}
	if strings.EqualFold(haystack[:len(needle)], needle) {
		return haystack[len(needle):], true
	}
	return "", false
}

func isCommandEcho(cleaned, runningCommand string) bool {
	cmd := strings.TrimSpace(runningCommand)
	if cmd == "" {
		return false
	}
	if strings.EqualFold(cleaned, cmd) {
		return true
	}
	firstTok := FirstCommandToken(cmd)
	if firstTok == "" {
		return false
	}
	if strings.EqualFold(cleaned, firstTok) {
		return true
	}
	rest, ok := startsWithCI(cleaned, firstTok)
	if !ok {
		return false
	}
	if rest != "" {
		r, _ := utf8.DecodeRuneInString(rest)
		if !unicode.IsSpace(r) {
			return false
		}
	}
	if _, ok := startsWithCI(cmd, cleaned); ok {
		return true
	}
	if idx := strings.Index(cmd, firstTok); idx >= 0 {
		if _, ok := startsWithCI(cmd[idx:], cleaned); ok {
			return true
		}
	}
	return false
}

var agentTitlePrefixes = []string{
	"antigravity cli", "antigravity", "claude code", "claude", "codex", "opencode", "cursor", "kimi",
}

func stripAgentPrefix(text string) string {
	for _, prefix := range agentTitlePrefixes {
		rest, ok := startsWithCI(text, prefix)
		if !ok {
			continue
		}
		rest = strings.TrimLeftFunc(rest, unicode.IsSpace)
		for _, sep := range []string{"—", "–", "-", ":", "·", "|", "/"} {
			if after, ok := strings.CutPrefix(rest, sep); ok {
				if after = strings.TrimSpace(after); after != "" {
					return after
				}
			}
		}
	}
	return text
}

// IsBareAgentName reports whether text is merely a bare coding-agent name.
func IsBareAgentName(text string) bool {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "antigravity", "antigravity cli", "agy", "claude", "claude code", "codex", "opencode", "cursor", "kimi", "pi", "grok":
		return true
	default:
		return false
	}
}

func cleanOscSessionTitle(raw, agent, runningCommand string) (string, bool) {
	cleaned := stripLeadingGlyphs(raw)
	if cleaned == "" || IsDefaultTitle(cleaned) || isCommandEcho(cleaned, runningCommand) {
		return "", false
	}
	isCodingAgent := agent != "" && agent != "cmd"
	if isCodingAgent {
		stripped := stripAgentPrefix(cleaned)
		if stripped == "" || IsDefaultTitle(stripped) || IsBareAgentName(stripped) {
			return "", false
		}
		return stripped, true
	}
	return cleaned, true
}
