package markdown

import (
	"encoding/json"
	"slices"
	"strings"
)

// HealPartialJSON closes open string quotes, strips incomplete trailing keys/commas/colons/escapes,
// and balances open '{' / '[' delimiters so encoding/json can progressively decode valid partial
// JSON prefixes during streaming GenUI, tool-call previews, charts, and rich blocks.
//
// Returns (repairedJSON, true) when raw can be healed into a syntactically valid JSON object or array,
// or ("", false) otherwise.
func healPartialJSON(raw string) (string, bool) {
	trimmed := strings.TrimLeft(raw, " \t\r\n")
	if len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[') {
		return "", false
	}

	// Fast path: already valid JSON.
	if json.Valid([]byte(trimmed)) {
		return trimmed, true
	}

	out := make([]byte, 0, len(trimmed)+16)
	stack := make([]byte, 0, 16)
	inString := false
	escaped := false

	for i := 0; i < len(trimmed); i++ {
		b := trimmed[i]
		out = append(out, b)
		if inString {
			if escaped {
				escaped = false
			} else if b == '\\' {
				escaped = true
			} else if b == '"' {
				inString = false
			}
		} else {
			switch b {
			case '"':
				inString = true
			case '{':
				stack = append(stack, '}')
			case '[':
				stack = append(stack, ']')
			case '}', ']':
				if len(stack) > 0 && stack[len(stack)-1] == b {
					stack = stack[:len(stack)-1]
				}
			}
		}
	}

	if inString {
		if escaped && len(out) > 0 {
			out = out[:len(out)-1]
		} else {
			out = trimIncompleteUnicodeEscape(out)
		}
		out = append(out, '"')
	}

	// Repeatedly trim dangling tokens at the tail (':', ',', trailing partial literal/key without value).
	for range 8 {
		candidate := closeJSONStack(out, stack)
		if json.Valid(candidate) {
			return string(candidate), true
		}
		var trimmedTail bool
		out, stack, trimmedTail = trimIncompleteJSONTail(out, stack)
		if !trimmedTail {
			break
		}
	}

	finalCandidate := closeJSONStack(out, stack)
	if json.Valid(finalCandidate) {
		return string(finalCandidate), true
	}
	return "", false
}

// ClosePartialJSON is an alias for HealPartialJSON.
func closePartialJSON(raw string) (string, bool) {
	return healPartialJSON(raw)
}

// RepairPartialJSON is an alias for HealPartialJSON matching v/markdown::repair_partial_json.
func repairPartialJSONImpl(raw string) (string, bool) {
	return healPartialJSON(raw)
}

// trimIncompleteUnicodeEscape strips a truncated \u, \uX, \uXX, or \uXXX escape at the end
// of an unclosed JSON string so closing the quote produces valid JSON.
func trimIncompleteUnicodeEscape(buf []byte) []byte {
	// Look back at most 5 bytes for an unescaped "\u" followed by 0..3 hex digits.
	maxBack := min(len(buf), 5)
	for back := 2; back <= maxBack; back++ {
		idx := len(buf) - back
		if buf[idx] == '\\' && buf[idx+1] == 'u' {
			// Ensure the backslash itself is not escaped by counting preceding backslashes.
			bs := 0
			for j := idx; j > 0 && buf[j-1] == '\\'; j-- {
				bs++
			}
			if bs%2 == 1 {
				continue
			}
			// Check that all bytes after \u are hex digits (and fewer than 4 of them).
			rem := buf[idx+2:]
			if len(rem) < 4 && allASCIIHex(rem) {
				return buf[:idx]
			}
		}
	}
	return buf
}

func allASCIIHex(b []byte) bool {
	for _, c := range b {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func trimRightASCIIWS(b []byte) []byte {
	end := len(b)
	for end > 0 && isASCIIWhitespace(b[end-1]) {
		end--
	}
	return b[:end]
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func closeJSONStack(prefix []byte, stack []byte) []byte {
	trimmed := trimRightASCIIWS(prefix)
	for len(trimmed) > 0 && trimmed[len(trimmed)-1] == ',' {
		trimmed = trimRightASCIIWS(trimmed[:len(trimmed)-1])
	}
	res := make([]byte, 0, len(trimmed)+len(stack))
	res = append(res, trimmed...)
	for _, s := range slices.Backward(stack) {
		res = append(res, s)
	}
	return res
}

func trimIncompleteJSONTail(buf []byte, stack []byte) ([]byte, []byte, bool) {
	buf = trimRightASCIIWS(buf)
	if len(buf) == 0 {
		return buf, stack, false
	}

	last := buf[len(buf)-1]
	// Drop trailing comma or colon.
	if last == ',' || last == ':' {
		return buf[:len(buf)-1], stack, true
	}

	// Drop a dangling `"key"` directly inside an object (after '{' or ',') that has no `: value`.
	if len(stack) > 0 && stack[len(stack)-1] == '}' && last == '"' {
		if openQ, ok := findMatchingQuoteBackwards(buf); ok {
			before := trimRightASCIIWS(buf[:openQ])
			if len(before) > 0 && (before[len(before)-1] == '{' || before[len(before)-1] == ',') {
				buf = before
				if len(buf) > 0 && buf[len(buf)-1] == ',' {
					buf = buf[:len(buf)-1]
				}
				return buf, stack, true
			}
		}
	}

	// Drop a lone opener '{' / '['.
	if last == '{' && len(stack) > 0 && stack[len(stack)-1] == '}' {
		return buf[:len(buf)-1], stack[:len(stack)-1], true
	}
	if last == '[' && len(stack) > 0 && stack[len(stack)-1] == ']' {
		return buf[:len(buf)-1], stack[:len(stack)-1], true
	}

	// Drop a partial bare token (`tr`, `fal`, `nu`, `12.`, `-`, `1e+`).
	if isPartialBareByte(last) {
		for len(buf) > 0 && isPartialBareByte(buf[len(buf)-1]) {
			buf = buf[:len(buf)-1]
		}
		return buf, stack, true
	}

	return buf, stack, false
}

func isPartialBareByte(b byte) bool {
	return (b >= 'a' && b <= 'z') ||
		(b >= 'A' && b <= 'Z') ||
		(b >= '0' && b <= '9') ||
		b == '-' || b == '+' || b == '.'
}

func findMatchingQuoteBackwards(b []byte) (int, bool) {
	if len(b) < 2 || b[len(b)-1] != '"' {
		return 0, false
	}
	for i := len(b) - 2; i >= 0; i-- {
		if b[i] == '"' {
			backslashes := 0
			for j := i; j > 0 && b[j-1] == '\\'; j-- {
				backslashes++
			}
			if backslashes%2 == 0 {
				return i, true
			}
		}
	}
	return 0, false
}
