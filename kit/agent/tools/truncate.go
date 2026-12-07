package tools

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	DefaultMaxBytes = 30_000
	DefaultMaxLines = 2_000
)

// TruncatedText captures text truncation metadata for tool outputs.
type TruncatedText struct {
	Text       string
	Truncated  bool
	ShownLines int
	TotalLines int
	ShownBytes int
	TotalBytes int
}

// SplitLines splits text into lines matching Rust's str::lines() semantics.
func SplitLines(text string) []string {
	if text == "" {
		return nil
	}
	if strings.HasSuffix(text, "\n") {
		text = strings.TrimSuffix(text, "\n")
		text = strings.TrimSuffix(text, "\r")
	}
	raw := strings.Split(text, "\n")
	for i := range raw {
		raw[i] = strings.TrimSuffix(raw[i], "\r")
	}
	return raw
}

// CountLines counts lines matching Rust's str::lines().count().
func CountLines(text string) int {
	return len(SplitLines(text))
}

// FloorCharBoundary returns the largest UTF-8 rune boundary <= maxBytes.
func FloorCharBoundary(text string, maxBytes int) int {
	if maxBytes >= len(text) {
		return len(text)
	}
	if maxBytes <= 0 {
		return 0
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return cut
}

// TruncateBytes truncates text at maxBytes on a UTF-8 and line boundary when possible.
func TruncateBytes(text string, maxBytes int) TruncatedText {
	totalBytes := len(text)
	totalLines := CountLines(text)
	if totalBytes <= maxBytes {
		return TruncatedText{
			Text:       text,
			Truncated:  false,
			ShownLines: totalLines,
			TotalLines: totalLines,
			ShownBytes: totalBytes,
			TotalBytes: totalBytes,
		}
	}

	cut := FloorCharBoundary(text, maxBytes)
	if nl := strings.LastIndexByte(text[:cut], '\n'); nl > 0 {
		cut = nl
	}
	kept := text[:cut]
	shownBytes := len(kept)
	shownLines := CountLines(kept)
	var hint string
	if shownLines < totalLines && shownLines > 0 {
		hint = fmt.Sprintf(
			"\n... (showing lines 1..%d of %d, %d of %d bytes; pass offset=%d to continue)",
			shownLines, totalLines, shownBytes, totalBytes, shownLines+1,
		)
	} else {
		hint = fmt.Sprintf(
			"\n... (showing %d of %d bytes across %d lines; truncated at %d bytes)",
			shownBytes, totalBytes, totalLines, maxBytes,
		)
	}
	return TruncatedText{
		Text:       kept + hint,
		Truncated:  true,
		ShownLines: shownLines,
		TotalLines: totalLines,
		ShownBytes: shownBytes,
		TotalBytes: totalBytes,
	}
}

// TruncateLines truncates text to at most maxLines lines.
func TruncateLines(text string, maxLines int) TruncatedText {
	totalBytes := len(text)
	lines := SplitLines(text)
	totalLines := len(lines)
	if totalLines <= maxLines {
		return TruncatedText{
			Text:       text,
			Truncated:  false,
			ShownLines: totalLines,
			TotalLines: totalLines,
			ShownBytes: totalBytes,
			TotalBytes: totalBytes,
		}
	}
	if maxLines <= 0 {
		return TruncatedText{
			Text:       fmt.Sprintf("... (showing 0 of %d lines, 0 of %d bytes; pass offset=1 to continue)", totalLines, totalBytes),
			Truncated:  true,
			ShownLines: 0,
			TotalLines: totalLines,
			ShownBytes: 0,
			TotalBytes: totalBytes,
		}
	}
	kept := strings.Join(lines[:maxLines], "\n")
	shownBytes := len(kept)
	hint := fmt.Sprintf(
		"\n... (showing lines 1..%d of %d, %d of %d bytes; pass offset=%d to continue)",
		maxLines, totalLines, shownBytes, totalBytes, maxLines+1,
	)
	return TruncatedText{
		Text:       kept + hint,
		Truncated:  true,
		ShownLines: maxLines,
		TotalLines: totalLines,
		ShownBytes: shownBytes,
		TotalBytes: totalBytes,
	}
}
