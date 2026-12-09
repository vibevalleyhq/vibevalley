package trajectory

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	// SummaryPreviewMaxLines caps a Summary-tab block.
	SummaryPreviewMaxLines = 14
	// SummaryPreviewMaxChars caps a Summary-tab block regardless of line count.
	SummaryPreviewMaxChars = 2400
	// FullTabMaxChars caps the Payload/Result full views.
	FullTabMaxChars = 32000
)

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")

// StripANSI removes ANSI SGR/CSI escape sequences from tool output.
func StripANSI(raw string) string { return ansiRe.ReplaceAllString(raw, "") }

// Preview is a clamped text block and whether it was cut.
type Preview struct {
	Text      string
	Truncated bool
}

func cutRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// ClampPreview strips ANSI and keeps at most maxLines lines / SummaryPreviewMaxChars characters.
func ClampPreview(raw string, maxLines int) Preview {
	clean := StripANSI(raw)
	lines := strings.Split(strings.ReplaceAll(clean, "\r\n", "\n"), "\n")
	chars := len([]rune(clean))
	if len(lines) <= maxLines && chars <= SummaryPreviewMaxChars {
		return Preview{Text: clean}
	}
	if len(lines) > maxLines {
		sliced := strings.Join(lines[:maxLines], "\n")
		if len([]rune(sliced)) > SummaryPreviewMaxChars {
			sliced = cutRunes(sliced, SummaryPreviewMaxChars) + "…"
		}
		return Preview{Text: fmt.Sprintf("%s\n… (+%d lines)", sliced, len(lines)-maxLines), Truncated: true}
	}
	return Preview{
		Text:      fmt.Sprintf("%s… (+%d chars)", cutRunes(clean, SummaryPreviewMaxChars), chars-SummaryPreviewMaxChars),
		Truncated: true,
	}
}

// ClampFullText strips ANSI and caps the text at FullTabMaxChars.
func ClampFullText(raw string) string {
	clean := StripANSI(raw)
	n := len([]rune(clean))
	if n <= FullTabMaxChars {
		return clean
	}
	return fmt.Sprintf("%s\n… (+%d chars)", cutRunes(clean, FullTabMaxChars), n-FullTabMaxChars)
}

var winAbsRe = regexp.MustCompile(`^[A-Za-z]:[/\\]`)

// ResolveTargetPath resolves a tool target path against the session cwd. Absolute paths pass through.
func ResolveTargetPath(path, sessionCwd string) string {
	if sessionCwd == "" || strings.HasPrefix(path, "/") || winAbsRe.MatchString(path) {
		return path
	}
	base := strings.TrimRight(sessionCwd, "/")
	rel := strings.TrimPrefix(path, "./")
	if base == "" {
		return path
	}
	return base + "/" + rel
}

func itoa(n int) string { return fmt.Sprintf("%d", n) }

// firstLine returns the first non-empty line of s, cut to max runes with an ellipsis.
func firstLine(s string, max int) string {
	for line := range strings.SplitSeq(StripANSI(s), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			if r := []rune(line); len(r) > max {
				return string(r[:max]) + "…"
			}
			return line
		}
	}
	return ""
}
