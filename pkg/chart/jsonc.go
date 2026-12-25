package chart

import (
	"encoding/json"
	"unicode/utf8"
)

// StripJSONC strips `//` line comments, `/* ... */` block comments, and trailing commas
// before `}` or `]` in a single linear pass while preserving string contents.
func stripJSONC(input string) (string, error) {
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
			next, err := skipJSONCComment(input, i, &out)
			if err != nil {
				return "", err
			}
			if next > i {
				i = next
				continue
			}
		}

		if b == ',' {
			trailing, err := isTrailingJSONCComma(input, i)
			if err != nil {
				return "", err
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

func skipJSONCComment(input string, i int, out *[]byte) (int, error) {
	n := len(input)
	if i+1 >= n || input[i] != '/' {
		return i, nil
	}
	switch input[i+1] {
	case '/':
		i += 2
		for i < n && input[i] != '\n' {
			i++
		}
		return i, nil
	case '*':
		start := i
		i += 2
		for i+1 < n {
			if input[i] == '*' && input[i+1] == '/' {
				return i + 2, nil
			}
			if out != nil && input[i] == '\n' {
				*out = append(*out, '\n')
			}
			i++
		}
		return 0, errJsoncSyntax(start, "unterminated block comment")
	}
	return i, nil
}

func isTrailingJSONCComma(input string, commaIdx int) (bool, error) {
	look := commaIdx + 1
	for look < len(input) {
		lb := input[look]
		if isASCIIWhitespace(lb) {
			look++
			continue
		}
		next, err := skipJSONCComment(input, look, nil)
		if err != nil {
			return false, err
		}
		if next > look {
			look = next
			continue
		}
		return lb == '}' || lb == ']', nil
	}
	return false, nil
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v'
}

// ParseSpec parses a JSON or JSONC chart specification string and validates all domain invariants.
func parseSpecImpl(input string) (*Spec, error) {
	if len(input) > maxInputBytes {
		return nil, errInputTooLarge(len(input), maxInputBytes)
	}
	cleanJSON, err := stripJSONC(input)
	if err != nil {
		return nil, err
	}
	var spec Spec
	if err := json.Unmarshal([]byte(cleanJSON), &spec); err != nil {
		return nil, errJsonParse(err)
	}
	if err := validateSpec(&spec); err != nil {
		return nil, err
	}
	return &spec, nil
}
