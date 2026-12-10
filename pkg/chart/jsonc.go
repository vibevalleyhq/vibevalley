package chart

import (
	"encoding/json"
	"unicode/utf8"
)

// StripJSONC strips `//` line comments, `/* ... */` block comments, and trailing commas
// before `}` or `]` in a single linear pass while preserving string contents.
func StripJSONC(input string) (string, error) {
	n := len(input)
	out := make([]byte, 0, n)
	i := 0

	// Strip UTF-8 BOM if present.
	if n >= 3 && input[0] == 0xEF && input[1] == 0xBB && input[2] == 0xBF {
		i = 3
	}

	inString := false
	escaped := false

	for i < n {
		b := input[i]

		if inString {
			out = append(out, b)
			if escaped {
				escaped = false
			} else if b == '\\' {
				escaped = true
			} else if b == '"' {
				inString = false
			}
			i++
			continue
		}

		if b == '"' {
			inString = true
			out = append(out, b)
			i++
			continue
		}

		if b == '/' && i+1 < n {
			next := input[i+1]
			if next == '/' {
				i += 2
				for i < n && input[i] != '\n' {
					i++
				}
				continue
			}
			if next == '*' {
				start := i
				i += 2
				closed := false
				for i+1 < n {
					if input[i] == '*' && input[i+1] == '/' {
						i += 2
						closed = true
						break
					}
					if input[i] == '\n' {
						out = append(out, '\n')
					}
					i++
				}
				if !closed {
					return "", errJsoncSyntax(start, "unterminated block comment")
				}
				continue
			}
		}

		if b == ',' {
			// Look ahead past whitespace and comments to see if the next token closes an array/object.
			look := i + 1
			trailing := false
			for {
				if look >= n {
					trailing = false
					break
				}
				lb := input[look]
				if isASCIIWhitespace(lb) {
					look++
					continue
				}
				if lb == '/' && look+1 < n && input[look+1] == '/' {
					look += 2
					for look < n && input[look] != '\n' {
						look++
					}
					continue
				}
				if lb == '/' && look+1 < n && input[look+1] == '*' {
					start := look
					look += 2
					closed := false
					for look+1 < n {
						if input[look] == '*' && input[look+1] == '/' {
							look += 2
							closed = true
							break
						}
						look++
					}
					if !closed {
						return "", errJsoncSyntax(start, "unterminated block comment")
					}
					continue
				}
				trailing = lb == '}' || lb == ']'
				break
			}
			if trailing {
				i++
				continue
			}
		}

		out = append(out, b)
		i++
	}

	if !utf8.Valid(out) {
		validUpTo := 0
		for validUpTo < len(out) {
			r, size := utf8.DecodeRune(out[validUpTo:])
			if r == utf8.RuneError && size == 1 {
				break
			}
			validUpTo += size
		}
		return "", errJsoncSyntax(validUpTo, "invalid UTF-8 after stripping comments")
	}

	return string(out), nil
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v'
}

// ParseSpec parses a JSON or JSONC chart specification string and validates all domain invariants.
func ParseSpec(input string) (*ChartSpec, error) {
	if len(input) > MaxInputBytes {
		return nil, errInputTooLarge(len(input), MaxInputBytes)
	}
	cleanJSON, err := StripJSONC(input)
	if err != nil {
		return nil, err
	}
	var spec ChartSpec
	if err := json.Unmarshal([]byte(cleanJSON), &spec); err != nil {
		return nil, errJsonParse(err)
	}
	if err := ValidateSpec(&spec); err != nil {
		return nil, err
	}
	return &spec, nil
}
