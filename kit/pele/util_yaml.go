package pele

import (
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// YamlKind identifies the variant of a YamlValue.
type YamlKind uint8

const (
	YamlNull YamlKind = iota
	YamlBool
	YamlNumber
	YamlString
	YamlSeq
	YamlMapKind
)

// YamlEntry is one ordered key/value pair in a YamlMap.
type YamlEntry struct {
	Key   string
	Value YamlValue
}

// YamlMap preserves insertion order like Rust's IndexMap<String, YamlValue>.
type YamlMap struct {
	Entries []YamlEntry
	index   map[string]int
}

func NewYamlMap() *YamlMap {
	return &YamlMap{index: make(map[string]int)}
}

func (m *YamlMap) Len() int {
	if m == nil {
		return 0
	}
	return len(m.Entries)
}

func (m *YamlMap) Get(key string) (YamlValue, bool) {
	if m == nil || m.index == nil {
		return YamlValue{}, false
	}
	idx, ok := m.index[key]
	if !ok {
		return YamlValue{}, false
	}
	return m.Entries[idx].Value, true
}

func (m *YamlMap) GetPtr(key string) *YamlValue {
	if m == nil || m.index == nil {
		return nil
	}
	idx, ok := m.index[key]
	if !ok {
		return nil
	}
	return &m.Entries[idx].Value
}

func (m *YamlMap) Set(key string, val YamlValue) {
	if m.index == nil {
		m.index = make(map[string]int)
	}
	if idx, ok := m.index[key]; ok {
		m.Entries[idx].Value = val
		return
	}
	m.index[key] = len(m.Entries)
	m.Entries = append(m.Entries, YamlEntry{Key: key, Value: val})
}

func (m *YamlMap) Clone() *YamlMap {
	if m == nil {
		return nil
	}
	out := NewYamlMap()
	for _, e := range m.Entries {
		out.Set(e.Key, e.Value.Clone())
	}
	return out
}

// YamlValue is the boundary representation for YAML front matter and `@{ ... }` metadata.
type YamlValue struct {
	Kind   YamlKind
	Bool   bool
	Number float64
	Str    string
	Seq    []YamlValue
	Map    *YamlMap
}

func YamlNullVal() YamlValue             { return YamlValue{Kind: YamlNull} }
func YamlBoolVal(b bool) YamlValue       { return YamlValue{Kind: YamlBool, Bool: b} }
func YamlNumVal(n float64) YamlValue     { return YamlValue{Kind: YamlNumber, Number: n} }
func YamlStrVal(s string) YamlValue      { return YamlValue{Kind: YamlString, Str: s} }
func YamlSeqVal(s []YamlValue) YamlValue { return YamlValue{Kind: YamlSeq, Seq: s} }
func YamlMapVal(m *YamlMap) YamlValue    { return YamlValue{Kind: YamlMapKind, Map: m} }

func (v YamlValue) Clone() YamlValue {
	switch v.Kind {
	case YamlSeq:
		cp := make([]YamlValue, len(v.Seq))
		for i, item := range v.Seq {
			cp[i] = item.Clone()
		}
		return YamlSeqVal(cp)
	case YamlMapKind:
		return YamlMapVal(v.Map.Clone())
	default:
		return v
	}
}

func (v YamlValue) AsMap() (*YamlMap, bool) {
	if v.Kind == YamlMapKind && v.Map != nil {
		return v.Map, true
	}
	return nil, false
}

func (v YamlValue) AsStr() (string, bool) {
	if v.Kind == YamlString {
		return v.Str, true
	}
	return "", false
}

func (v YamlValue) AsBool() (bool, bool) {
	if v.Kind == YamlBool {
		return v.Bool, true
	}
	return false, false
}

func (v YamlValue) AsFloat() (float64, bool) {
	if v.Kind == YamlNumber {
		return v.Number, true
	}
	return 0, false
}

func (v YamlValue) ToDisplayString() string {
	switch v.Kind {
	case YamlNull:
		return "null"
	case YamlBool:
		if v.Bool {
			return "true"
		}
		return "false"
	case YamlNumber:
		if !math.IsNaN(v.Number) && !math.IsInf(v.Number, 0) && math.Trunc(v.Number) == v.Number && math.Abs(v.Number) < 1e16 {
			return strconv.FormatInt(int64(v.Number), 10)
		}
		return strconv.FormatFloat(v.Number, 'g', -1, 64)
	case YamlString:
		return v.Str
	default:
		return ""
	}
}

func (v YamlValue) IsTruthy() bool {
	switch v.Kind {
	case YamlNull:
		return false
	case YamlBool:
		return v.Bool
	case YamlNumber:
		return v.Number != 0 && !math.IsNaN(v.Number)
	case YamlString:
		return v.Str != ""
	case YamlSeq, YamlMapKind:
		return true
	default:
		return false
	}
}

// ParseJSONToYAML decodes strict JSON into a typed YamlValue without map[string]any.
func ParseJSONToYAML(src string) (YamlValue, error) {
	dec := json.NewDecoder(strings.NewReader(src))
	dec.UseNumber()
	return decodeJSONToken(dec)
}

func decodeJSONToken(dec *json.Decoder) (YamlValue, error) {
	tok, err := dec.Token()
	if err != nil {
		return YamlNullVal(), err
	}
	switch t := tok.(type) {
	case nil:
		return YamlNullVal(), nil
	case bool:
		return YamlBoolVal(t), nil
	case json.Number:
		f, err := t.Float64()
		if err != nil {
			return YamlNullVal(), err
		}
		return YamlNumVal(f), nil
	case string:
		return YamlStrVal(t), nil
	case json.Delim:
		if t == '[' {
			var seq []YamlValue
			for dec.More() {
				item, err := decodeJSONToken(dec)
				if err != nil {
					return YamlNullVal(), err
				}
				seq = append(seq, item)
			}
			_, err := dec.Token() // ']'
			return YamlSeqVal(seq), err
		}
		if t == '{' {
			m := NewYamlMap()
			for dec.More() {
				ktok, err := dec.Token()
				if err != nil {
					return YamlNullVal(), err
				}
				key, ok := ktok.(string)
				if !ok {
					return YamlNullVal(), errors.New("JSON object key must be string")
				}
				val, err := decodeJSONToken(dec)
				if err != nil {
					return YamlNullVal(), err
				}
				m.Set(key, val)
			}
			_, err := dec.Token() // '}'
			return YamlMapVal(m), err
		}
	}
	return YamlNullVal(), errors.New("unexpected JSON token")
}

const yamlMaxDepth = 64

type yamlReader struct {
	lines []string
	i     int
}

func newYAMLReader(src string) *yamlReader {
	norm := NormalizeLineBreaks(src)
	return &yamlReader{lines: strings.Split(norm, "\n")}
}

func (r *yamlReader) skipBlank() {
	for r.i < len(r.lines) {
		t := strings.TrimSpace(r.lines[r.i])
		if t != "" && !strings.HasPrefix(t, "#") && t != "---" {
			break
		}
		r.i++
	}
}

func (r *yamlReader) indent() (int, error) {
	line := r.lines[r.i]
	k := 0
	for k < len(line) && line[k] == ' ' {
		k++
	}
	if k < len(line) && line[k] == '\t' {
		return 0, errors.New("YAML: tabs are not allowed for indentation")
	}
	return k, nil
}

func isYAMLBlankByte(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func isYAMLKeyStartForbidden(c rune) bool {
	if unicode.IsSpace(c) {
		return true
	}
	switch c {
	case '#', ':', ',', '[', ']', '{', '}', '&', '*', '!', '|', '>', '\'', '"', '%', '@', '`':
		return true
	}
	return false
}

func splitYAMLKey(line string) (string, int, bool) {
	if len(line) == 0 {
		return "", 0, false
	}
	first := line[0]
	var end, colon int
	if first == '"' || first == '\'' {
		i := 1
		for {
			if i >= len(line) {
				return "", 0, false
			}
			c := line[i]
			if first == '"' && c == '\\' {
				i += 2
			} else if c == first {
				if first == '"' || i+1 >= len(line) || line[i+1] != '\'' {
					break
				}
				i += 2
			} else {
				i++
			}
		}
		end = i + 1
		colon = end
		for colon < len(line) && isYAMLBlankByte(line[colon]) {
			colon++
		}
		if colon >= len(line) || line[colon] != ':' {
			return "", 0, false
		}
	} else {
		firstRune, _ := utf8.DecodeRuneInString(line)
		if isYAMLKeyStartForbidden(firstRune) {
			return "", 0, false
		}
		if first == '-' && (len(line) < 2 || isYAMLBlankByte(line[1]) || line[1] == ':' || line[1] == '#') {
			return "", 0, false
		}
		colon = 1
		for colon < len(line) && line[colon] != ':' && line[colon] != '#' {
			colon++
		}
		if colon >= len(line) || line[colon] != ':' {
			return "", 0, false
		}
		e := colon
		for e > 0 && isYAMLBlankByte(line[e-1]) {
			e--
		}
		end = e
	}
	length := colon + 1
	if length < len(line) && !isYAMLBlankByte(line[length]) {
		return "", 0, false
	}
	for length < len(line) && isYAMLBlankByte(line[length]) {
		length++
	}
	return line[:end], length, true
}

func isPlainInt(s string) bool {
	rest := s
	if len(rest) > 0 && (rest[0] == '+' || rest[0] == '-') {
		rest = rest[1:]
	}
	if rest == "0" {
		return true
	}
	if len(rest) == 0 || rest[0] < '1' || rest[0] > '9' {
		return false
	}
	for i := 1; i < len(rest); i++ {
		if rest[i] < '0' || rest[i] > '9' {
			return false
		}
	}
	return true
}

func isPlainFloat(s string) bool {
	rest := s
	if len(rest) > 0 && (rest[0] == '+' || rest[0] == '-') {
		rest = rest[1:]
	}
	if len(rest) == 0 {
		return false
	}
	i := 0
	hasDigits := false
	for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
		hasDigits = true
		i++
	}
	if i < len(rest) && rest[i] == '.' {
		i++
		fracDigits := false
		for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
			fracDigits = true
			i++
		}
		if !hasDigits && !fracDigits {
			return false
		}
	} else if !hasDigits {
		return false
	}
	if i < len(rest) && (rest[i] == 'e' || rest[i] == 'E') {
		i++
		if i < len(rest) && (rest[i] == '+' || rest[i] == '-') {
			i++
		}
		expStart := i
		for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
			i++
		}
		if i == expStart {
			return false
		}
	}
	return i == len(rest)
}

func parseRadix(s, prefix string, base int) (float64, bool) {
	neg := false
	rest := s
	if strings.HasPrefix(rest, "-") {
		neg = true
		rest = rest[1:]
	} else if strings.HasPrefix(rest, "+") {
		rest = rest[1:]
	}
	digits, ok := strings.CutPrefix(rest, prefix)
	if !ok || digits == "" {
		return 0, false
	}
	val, err := strconv.ParseUint(digits, base, 64)
	if err != nil {
		return 0, false
	}
	f := float64(val)
	if neg {
		f = -f
	}
	return f, true
}

func yamlScalar(raw string) YamlValue {
	s := strings.TrimSpace(raw)
	switch s {
	case "", "~", "null", "Null", "NULL":
		return YamlNullVal()
	case "true", "True", "TRUE":
		return YamlBoolVal(true)
	case "false", "False", "FALSE":
		return YamlBoolVal(false)
	}
	first := s[0]
	if first != '-' && first != '+' && first != '.' && (first < '0' || first > '9') {
		return YamlStrVal(s)
	}
	if isPlainInt(s) || isPlainFloat(s) {
		if n, err := strconv.ParseFloat(s, 64); err == nil {
			return YamlNumVal(n)
		}
	}
	if v, ok := parseRadix(s, "0x", 16); ok {
		return YamlNumVal(v)
	}
	if v, ok := parseRadix(s, "0o", 8); ok {
		return YamlNumVal(v)
	}
	if v, ok := parseRadix(s, "0b", 2); ok {
		return YamlNumVal(v)
	}
	unsigned := strings.TrimLeft(s, "+-")
	if unsigned == ".inf" || unsigned == ".Inf" || unsigned == ".INF" {
		if strings.HasPrefix(s, "-") {
			return YamlNumVal(math.Inf(-1))
		}
		return YamlNumVal(math.Inf(1))
	}
	if s == ".nan" || s == ".NaN" || s == ".NAN" {
		return YamlNumVal(math.NaN())
	}
	return YamlStrVal(s)
}

func yamlFold(text string) string {
	if !strings.ContainsRune(text, '\n') {
		return text
	}
	parts := strings.Split(text, "\n")
	last := len(parts) - 1
	trimmed := make([]string, len(parts))
	for i, line := range parts {
		from := 0
		to := len(line)
		if i > 0 {
			for from < to && (line[from] == ' ' || line[from] == '\t') {
				from++
			}
		}
		if i < last {
			for to > from && (line[to-1] == ' ' || line[to-1] == '\t') {
				to--
			}
		}
		trimmed[i] = line[from:to]
	}
	joined := strings.Join(trimmed, "\n")
	var out strings.Builder
	out.Grow(len(joined))
	for i := 0; i < len(joined); {
		if joined[i] == '\n' {
			count := 0
			for i < len(joined) && joined[i] == '\n' {
				count++
				i++
			}
			if count == 1 {
				out.WriteByte(' ')
			} else {
				for k := 0; k < count-1; k++ {
					out.WriteByte('\n')
				}
			}
		} else {
			r, sz := utf8.DecodeRuneInString(joined[i:])
			out.WriteRune(r)
			i += sz
		}
	}
	return out.String()
}

func stripYAMLEscapedNewlines(body string) string {
	var out strings.Builder
	out.Grow(len(body))
	for i := 0; i < len(body); {
		if body[i] == '\\' && i+1 < len(body) && body[i+1] == '\n' {
			i += 2
			for i < len(body) && (body[i] == ' ' || body[i] == '\t') {
				i++
			}
		} else {
			r, sz := utf8.DecodeRuneInString(body[i:])
			out.WriteRune(r)
			i += sz
		}
	}
	return out.String()
}

func unquoteYAMLDouble(body string) (string, error) {
	if !strings.ContainsRune(body, '\\') {
		return yamlFold(body), nil
	}
	s := yamlFold(stripYAMLEscapedNewlines(body))
	var out strings.Builder
	out.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != '\\' {
			r, sz := utf8.DecodeRuneInString(s[i:])
			out.WriteRune(r)
			i += sz
			continue
		}
		i++
		if i >= len(s) {
			return "", errors.New("YAML: unknown escape sequence")
		}
		e, sz := utf8.DecodeRuneInString(s[i:])
		i += sz
		switch e {
		case 'x', 'u', 'U':
			hexLen := 2
			if e == 'u' {
				hexLen = 4
			} else if e == 'U' {
				hexLen = 8
			}
			if i+hexLen > len(s) {
				return "", errors.New("YAML: invalid unicode escape")
			}
			code, err := strconv.ParseUint(s[i:i+hexLen], 16, 32)
			if err != nil {
				return "", errors.New("YAML: invalid unicode escape")
			}
			r, ok := decodeCodepoint(code)
			if !ok && code != 0 {
				return "", errors.New("YAML: invalid unicode scalar")
			}
			if code == 0 {
				out.WriteByte(0)
			} else {
				out.WriteRune(r)
			}
			i += hexLen
		case '0':
			out.WriteByte(0)
		case 'a':
			out.WriteByte('\a')
		case 'b':
			out.WriteByte('\b')
		case 't':
			out.WriteByte('\t')
		case 'n':
			out.WriteByte('\n')
		case 'v':
			out.WriteByte('\v')
		case 'f':
			out.WriteByte('\f')
		case 'r':
			out.WriteByte('\r')
		case 'e':
			out.WriteByte(0x1b)
		case ' ':
			out.WriteByte(' ')
		case '"':
			out.WriteByte('"')
		case '/':
			out.WriteByte('/')
		case '\\':
			out.WriteByte('\\')
		case 'N':
			out.WriteRune('\u0085')
		case '_':
			out.WriteRune('\u00a0')
		case 'L':
			out.WriteRune('\u2028')
		case 'P':
			out.WriteRune('\u2029')
		default:
			return "", errors.New("YAML: unknown escape sequence")
		}
	}
	return out.String(), nil
}

type flowErr struct {
	incomplete bool
	msg        string
}

func (e *flowErr) Error() string { return e.msg }

func skipYAMLFlow(s string, pos int) int {
	for pos < len(s) {
		c := s[pos]
		if c == ' ' || c == '\n' || c == '\t' || c == '\r' {
			pos++
		} else if c == '#' && (pos == 0 || isPrevRuneSpace(s, pos)) {
			if rel := strings.IndexByte(s[pos:], '\n'); rel >= 0 {
				pos += rel
			} else {
				pos = len(s)
			}
		} else {
			break
		}
	}
	return pos
}

func isPrevRuneSpace(s string, pos int) bool {
	if pos <= 0 {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(s[:pos])
	return unicode.IsSpace(r)
}

func yamlEntryStart(ch byte, separated bool) *flowErr {
	if !separated {
		return &flowErr{msg: "YAML: missed comma between flow collection entries"}
	}
	if ch == ',' {
		return &flowErr{msg: "YAML: expected the node content, but found ','"}
	}
	return nil
}

func parseYAMLFlow(s string, pos int, stops string, depth int) (YamlValue, int, *flowErr) {
	if depth > yamlMaxDepth {
		return YamlNullVal(), pos, &flowErr{msg: "YAML: nesting is too deep"}
	}
	pos = skipYAMLFlow(s, pos)
	if pos >= len(s) {
		return YamlNullVal(), pos, nil
	}
	ch := s[pos]
	if ch == '{' {
		out := NewYamlMap()
		pos++
		separated := true
		for {
			pos = skipYAMLFlow(s, pos)
			if pos >= len(s) {
				return YamlNullVal(), pos, &flowErr{incomplete: true, msg: "YAML: unexpected end of the stream within a flow collection"}
			}
			if s[pos] == '}' {
				return YamlMapVal(out), pos + 1, nil
			}
			if err := yamlEntryStart(s[pos], separated); err != nil {
				return YamlNullVal(), pos, err
			}
			key, nextPos, err := parseYAMLFlow(s, pos, ":,}", depth+1)
			if err != nil {
				return YamlNullVal(), pos, err
			}
			pos = skipYAMLFlow(s, nextPos)
			val := YamlNullVal()
			if pos < len(s) && s[pos] == ':' {
				v, after, err := parseYAMLFlow(s, pos+1, ",}", depth+1)
				if err != nil {
					return YamlNullVal(), pos, err
				}
				pos = after
				val = v
			}
			out.Set(key.ToDisplayString(), val)
			pos = skipYAMLFlow(s, pos)
			separated = pos < len(s) && s[pos] == ','
			if separated {
				pos++
			}
		}
	}
	if ch == '[' {
		var out []YamlValue
		pos++
		separated := true
		for {
			pos = skipYAMLFlow(s, pos)
			if pos >= len(s) {
				return YamlNullVal(), pos, &flowErr{incomplete: true, msg: "YAML: unexpected end of the stream within a flow collection"}
			}
			if s[pos] == ']' {
				return YamlSeqVal(out), pos + 1, nil
			}
			if err := yamlEntryStart(s[pos], separated); err != nil {
				return YamlNullVal(), pos, err
			}
			val, nextPos, err := parseYAMLFlow(s, pos, ",]", depth+1)
			if err != nil {
				return YamlNullVal(), pos, err
			}
			out = append(out, val)
			pos = skipYAMLFlow(s, nextPos)
			separated = pos < len(s) && s[pos] == ','
			if separated {
				pos++
			}
		}
	}
	if ch == '"' {
		end := pos + 1
		for end < len(s) && s[end] != '"' {
			if s[end] == '\\' {
				end += 2
			} else {
				end++
			}
		}
		if end >= len(s) {
			return YamlNullVal(), pos, &flowErr{incomplete: true, msg: "YAML: unexpected end of the stream within a double quoted scalar"}
		}
		text, err := unquoteYAMLDouble(s[pos+1 : end])
		if err != nil {
			return YamlNullVal(), pos, &flowErr{msg: err.Error()}
		}
		return YamlStrVal(text), end + 1, nil
	}
	if ch == '\'' {
		end := pos + 1
		for end < len(s) {
			if s[end] == '\'' {
				if end+1 >= len(s) || s[end+1] != '\'' {
					break
				}
				end++
			}
			end++
		}
		if end >= len(s) {
			return YamlNullVal(), pos, &flowErr{incomplete: true, msg: "YAML: unexpected end of the stream within a single quoted scalar"}
		}
		text := strings.ReplaceAll(yamlFold(s[pos+1:end]), "''", "'")
		return YamlStrVal(text), end + 1, nil
	}
	end := pos
	for end < len(s) {
		r, sz := utf8.DecodeRuneInString(s[end:])
		if strings.ContainsRune(stops, r) {
			if r != ':' || end+1 >= len(s) {
				break
			}
			nr, _ := utf8.DecodeRuneInString(s[end+1:])
			if unicode.IsSpace(nr) || nr == ',' || nr == '[' || nr == ']' || nr == '{' || nr == '}' {
				break
			}
		}
		if r == '#' && end > pos && isPrevRuneSpace(s, end) {
			nl := len(s)
			if rel := strings.IndexByte(s[end:], '\n'); rel >= 0 {
				nl = end + rel
			}
			return yamlScalar(yamlFold(strings.TrimSpace(s[pos:end]))), nl, nil
		}
		end += sz
	}
	return yamlScalar(yamlFold(strings.TrimSpace(s[pos:end]))), end, nil
}

func stripYAMLComment(s string) string {
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && quote == '"' {
				i++
				continue
			} else if c == quote {
				quote = 0
			}
		} else if c == '"' || c == '\'' {
			quote = c
		} else if c == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
			return s[:i]
		}
	}
	return s
}

func isYAMLBlockScalarHeader(rest string) bool {
	if len(rest) == 0 || (rest[0] != '|' && rest[0] != '>') {
		return false
	}
	i := 1
	for i < len(rest) && (rest[i] == '-' || rest[i] == '+' || (rest[i] >= '0' && rest[i] <= '9')) {
		i++
	}
	for i < len(rest) && (rest[i] == ' ' || rest[i] == '\t' || rest[i] == '\r') {
		i++
	}
	return i == len(rest) || rest[i] == '#'
}

func parseYAMLBlockScalar(r *yamlReader, header string, parentIndent int) string {
	folded := strings.HasPrefix(header, ">")
	chomp := byte(' ')
	if strings.ContainsRune(header, '-') {
		chomp = '-'
	} else if strings.ContainsRune(header, '+') {
		chomp = '+'
	}
	indent := -1
	for i := 0; i < len(header); i++ {
		if header[i] >= '1' && header[i] <= '9' {
			indent = parentIndent + int(header[i]-'0')
			break
		}
	}
	var out []string
	for r.i < len(r.lines) {
		line := r.lines[r.i]
		if strings.TrimSpace(line) == "" {
			out = append(out, "")
			r.i++
			continue
		}
		k := len(line) - len(strings.TrimLeft(line, " \t"))
		if indent == -1 {
			if k <= parentIndent {
				break
			}
			indent = k
		}
		if k < indent {
			break
		}
		out = append(out, line[indent:])
		r.i++
	}
	trailing := 0
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
		trailing++
	}
	var text string
	if folded {
		var b strings.Builder
		for i, cur := range out {
			if i > 0 {
				prev := out[i-1]
				if cur == "" {
					b.WriteByte('\n')
				} else if prev != "" {
					prevInd := strings.HasPrefix(prev, " ") || strings.HasPrefix(prev, "\t")
					curInd := strings.HasPrefix(cur, " ") || strings.HasPrefix(cur, "\t")
					if prevInd || curInd {
						b.WriteByte('\n')
					} else {
						b.WriteByte(' ')
					}
				}
			}
			b.WriteString(cur)
		}
		text = b.String()
	} else {
		text = strings.Join(out, "\n")
	}
	if len(out) == 0 {
		if chomp == '+' {
			return strings.Repeat("\n", trailing)
		}
		return ""
	}
	if chomp == '-' {
		return text
	}
	if chomp == '+' {
		return text + strings.Repeat("\n", trailing+1)
	}
	return text + "\n"
}

func parseYAMLInlineValue(r *yamlReader, rest string, indent int) (YamlValue, error) {
	if len(rest) > 0 && (rest[0] == '|' || rest[0] == '>') && isYAMLBlockScalarHeader(rest) {
		return YamlStrVal(parseYAMLBlockScalar(r, rest, indent)), nil
	}
	if len(rest) > 0 && (rest[0] == '{' || rest[0] == '[' || rest[0] == '"' || rest[0] == '\'') {
		start := r.i
		text := rest
		taken := 0
		batch := 1
		for {
			val, end, ferr := parseYAMLFlow(text, 0, "", 0)
			if ferr == nil {
				used := strings.Count(text[:end], "\n")
				lineEnd := len(text)
				if rel := strings.IndexByte(text[end:], '\n'); rel >= 0 {
					lineEnd = end + rel
				}
				if strings.TrimSpace(stripYAMLComment(text[end:lineEnd])) != "" {
					return YamlNullVal(), errors.New("YAML: unexpected content after a value")
				}
				r.i = start + used
				return val, nil
			}
			if !ferr.incomplete {
				return YamlNullVal(), errors.New(ferr.msg)
			}
			if start+taken >= len(r.lines) {
				return YamlNullVal(), errors.New(ferr.msg)
			}
			sliceEnd := start + taken + batch
			if sliceEnd > len(r.lines) {
				sliceEnd = len(r.lines)
			}
			for _, line := range r.lines[start+taken : sliceEnd] {
				text += "\n" + line
			}
			taken = sliceEnd - start
			batch *= 2
		}
	}
	text := strings.TrimSpace(stripYAMLComment(rest))
	for r.i < len(r.lines) {
		line := r.lines[r.i]
		if strings.TrimSpace(line) == "" {
			j := r.i
			for j < len(r.lines) && strings.TrimSpace(r.lines[j]) == "" {
				j++
			}
			if j >= len(r.lines) || len(r.lines[j])-len(strings.TrimLeft(r.lines[j], " \t")) <= indent {
				break
			}
			text += strings.Repeat("\n", j-r.i)
			r.i = j
			continue
		}
		if len(line)-len(strings.TrimLeft(line, " \t")) <= indent {
			break
		}
		more := strings.TrimSpace(stripYAMLComment(line))
		if !strings.HasSuffix(text, "\n") {
			text += " "
		}
		text += more
		r.i++
	}
	return yamlScalar(text), nil
}

func parseYAMLBlock(r *yamlReader, minIndent, depth int) (YamlValue, error) {
	if depth > yamlMaxDepth {
		return YamlNullVal(), errors.New("YAML: nesting is too deep")
	}
	r.skipBlank()
	if r.i >= len(r.lines) {
		return YamlNullVal(), nil
	}
	indent, err := r.indent()
	if err != nil {
		return YamlNullVal(), err
	}
	if indent < minIndent {
		return YamlNullVal(), nil
	}
	line := r.lines[r.i][indent:]

	if line == "-" || strings.HasPrefix(line, "- ") {
		var out []YamlValue
		for r.i < len(r.lines) {
			r.skipBlank()
			if r.i >= len(r.lines) {
				break
			}
			k, err := r.indent()
			if err != nil {
				return YamlNullVal(), err
			}
			if k != indent {
				break
			}
			cur := r.lines[r.i][indent:]
			if cur != "-" && !strings.HasPrefix(cur, "- ") {
				break
			}
			rest := cur[1:]
			trimmedRest := strings.TrimLeft(rest, " \t")
			pad := len(rest) - len(trimmedRest) + 1
			body := strings.TrimSpace(stripYAMLComment(rest))
			if body == "" {
				r.i++
				v, err := parseYAMLBlock(r, indent+1, depth+1)
				if err != nil {
					return YamlNullVal(), err
				}
				out = append(out, v)
			} else if _, _, ok := splitYAMLKey(body); ok {
				r.lines[r.i] = strings.Repeat(" ", indent+pad) + trimmedRest
				v, err := parseYAMLBlock(r, indent+pad, depth+1)
				if err != nil {
					return YamlNullVal(), err
				}
				out = append(out, v)
			} else {
				r.i++
				v, err := parseYAMLInlineValue(r, strings.TrimSpace(rest), indent)
				if err != nil {
					return YamlNullVal(), err
				}
				out = append(out, v)
			}
		}
		return YamlSeqVal(out), nil
	}

	if _, _, ok := splitYAMLKey(line); !ok {
		r.i++
		return parseYAMLInlineValue(r, strings.TrimSpace(line), indent-1)
	}

	out := NewYamlMap()
	for r.i < len(r.lines) {
		r.skipBlank()
		if r.i >= len(r.lines) {
			break
		}
		k, err := r.indent()
		if err != nil {
			return YamlNullVal(), err
		}
		if k < indent {
			break
		}
		if k > indent {
			return YamlNullVal(), errors.New("YAML: bad indentation of a mapping entry")
		}
		cur := r.lines[r.i][indent:]
		rawKey, valOffset, ok := splitYAMLKey(cur)
		if !ok {
			return YamlNullVal(), errors.New("YAML: can not read a block mapping entry")
		}
		keyVal, _, ferr := parseYAMLFlow(rawKey, 0, "", 0)
		if ferr != nil {
			return YamlNullVal(), errors.New(ferr.msg)
		}
		key := keyVal.ToDisplayString()
		rest := cur[valOffset:]
		r.i++
		if strings.TrimSpace(stripYAMLComment(rest)) == "" {
			r.skipBlank()
			if r.i < len(r.lines) {
				next, err := r.indent()
				if err != nil {
					return YamlNullVal(), err
				}
				nextLine := r.lines[r.i][next:]
				seq := nextLine == "-" || strings.HasPrefix(nextLine, "- ")
				var val YamlValue
				if next > indent || (seq && next == indent) {
					targetIndent := indent + 1
					if seq {
						targetIndent = indent
					}
					val, err = parseYAMLBlock(r, targetIndent, depth+1)
					if err != nil {
						return YamlNullVal(), err
					}
				} else {
					val = YamlNullVal()
				}
				out.Set(key, val)
			} else {
				out.Set(key, YamlNullVal())
			}
		} else {
			val, err := parseYAMLInlineValue(r, strings.TrimSpace(rest), indent)
			if err != nil {
				return YamlNullVal(), err
			}
			out.Set(key, val)
		}
	}
	return YamlMapVal(out), nil
}

// ParseYAML parses Mermaid front-matter or embedded YAML into a typed YamlValue.
func ParseYAML(src string) (YamlValue, error) {
	trimmed := strings.TrimSpace(src)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		val, end, ferr := parseYAMLFlow(trimmed, 0, "", 0)
		if ferr == nil {
			if skipYAMLFlow(trimmed, end) == len(trimmed) {
				return val, nil
			}
		} else {
			return YamlNullVal(), errors.New(ferr.msg)
		}
	}
	r := newYAMLReader(src)
	val, err := parseYAMLBlock(r, 0, 0)
	if err != nil {
		return YamlNullVal(), err
	}
	r.skipBlank()
	if r.i < len(r.lines) && strings.TrimSpace(r.lines[r.i]) != "..." {
		return YamlNullVal(), errors.New("YAML: end of the stream or a document separator is expected")
	}
	return val, nil
}

// MergeYAMLMaps deeply merges source into target, skipping prototype-pollution keys.
func MergeYAMLMaps(target, source *YamlMap) {
	if target == nil || source == nil {
		return
	}
	for _, entry := range source.Entries {
		if entry.Key == "__proto__" || entry.Key == "constructor" || entry.Key == "prototype" {
			continue
		}
		if srcMap, ok := entry.Value.AsMap(); ok {
			if existing := target.GetPtr(entry.Key); existing != nil && existing.Kind == YamlMapKind && existing.Map != nil {
				MergeYAMLMaps(existing.Map, srcMap)
			} else {
				cloned := NewYamlMap()
				MergeYAMLMaps(cloned, srcMap)
				target.Set(entry.Key, YamlMapVal(cloned))
			}
		} else {
			target.Set(entry.Key, entry.Value.Clone())
		}
	}
}
