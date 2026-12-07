package mcp

import (
	"slices"
	"strings"
)

// RedactedMarker is emitted whenever a known secret is scrubbed from output.
const RedactedMarker = "[REDACTED]"

// ScrubSecrets replaces every non-empty secret in secrets with RedactedMarker.
//
// Longer secrets are scrubbed before shorter ones so a prefix secret cannot
// partially mangle a longer token before the full match is redacted.
func ScrubSecrets(text string, secrets []string) string {
	if text == "" || len(secrets) == 0 {
		return text
	}
	needles := prepareSecretNeedles(secrets)
	return scrubWithNeedles(text, needles)
}

// ScrubToolResult scrubs all text blocks and embedded text resources inside result in place.
// Image blocks are left untouched.
func ScrubToolResult(result *ToolCallResult, secrets []string) {
	if result == nil || len(secrets) == 0 {
		return
	}
	needles := prepareSecretNeedles(secrets)
	if len(needles) == 0 {
		return
	}
	for i := range result.Content {
		switch result.Content[i].Type {
		case ContentTypeText:
			result.Content[i].Text = scrubWithNeedles(result.Content[i].Text, needles)
		case ContentTypeResource:
			scrubResourceContentWith(result.Content[i].Resource, needles)
		case ContentTypeImage:
			// Binary/base64 image payloads are untouched.
		}
	}
}

// ScrubResourceContent scrubs text inside content in place.
func ScrubResourceContent(content *ResourceContent, secrets []string) {
	if content == nil || len(secrets) == 0 {
		return
	}
	needles := prepareSecretNeedles(secrets)
	if len(needles) == 0 {
		return
	}
	scrubResourceContentWith(content, needles)
}

func prepareSecretNeedles(raw []string) []string {
	needles := make([]string, 0, len(raw))
	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" || slices.Contains(needles, trimmed) {
			continue
		}
		needles = append(needles, trimmed)
	}
	slices.SortFunc(needles, func(a, b string) int {
		if len(a) != len(b) {
			if len(a) > len(b) {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
	return needles
}

func scrubWithNeedles(text string, needles []string) string {
	if text == "" || len(needles) == 0 {
		return text
	}
	out := text
	for _, needle := range needles {
		if strings.Contains(out, needle) {
			out = strings.ReplaceAll(out, needle, RedactedMarker)
		}
	}
	return out
}

func scrubResourceContentWith(content *ResourceContent, needles []string) {
	if content == nil || content.Text == nil {
		return
	}
	scrubbed := scrubWithNeedles(*content.Text, needles)
	*content.Text = scrubbed
}
