package pele

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	yaml "github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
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

// ParseYAML parses a YAML 1.2 document into an ordered YamlValue tree using goccy/go-yaml.
func ParseYAML(src string) (YamlValue, error) {
	norm := NormalizeLineBreaks(src)
	if strings.TrimSpace(norm) == "" {
		return YamlNullVal(), nil
	}
	file, err := parser.ParseBytes([]byte(norm), 0)
	if err != nil {
		return YamlNullVal(), err
	}
	var root ast.Node
	for _, doc := range file.Docs {
		if doc == nil || doc.Body == nil {
			continue
		}
		if root != nil {
			return YamlNullVal(), errors.New("YAML: end of the stream or a document separator is expected")
		}
		root = doc.Body
	}
	if root == nil {
		return YamlNullVal(), nil
	}
	return astNodeToYamlValue(root, 0)
}

func astNodeToYamlValue(node ast.Node, depth int) (YamlValue, error) {
	if depth > yamlMaxDepth {
		return YamlNullVal(), errors.New("YAML: nesting is too deep")
	}
	if node == nil {
		return YamlNullVal(), nil
	}
	switch n := node.(type) {
	case *ast.NullNode:
		return YamlNullVal(), nil
	case *ast.BoolNode:
		return YamlBoolVal(n.Value), nil
	case *ast.IntegerNode:
		switch v := n.Value.(type) {
		case int64:
			return YamlNumVal(float64(v)), nil
		case uint64:
			return YamlNumVal(float64(v)), nil
		default:
			return YamlStrVal(n.String()), nil
		}
	case *ast.FloatNode:
		return YamlNumVal(n.Value), nil
	case *ast.InfinityNode:
		return YamlNumVal(n.Value), nil
	case *ast.NanNode:
		return YamlNumVal(math.NaN()), nil
	case *ast.StringNode:
		return YamlStrVal(n.Value), nil
	case *ast.LiteralNode:
		if n.Value == nil {
			return YamlStrVal(""), nil
		}
		return YamlStrVal(n.Value.Value), nil
	case *ast.AnchorNode:
		return astNodeToYamlValue(n.Value, depth+1)
	case *ast.AliasNode:
		return astNodeToYamlValue(n.Value, depth+1)
	case *ast.TagNode:
		return astNodeToYamlValue(n.Value, depth+1)
	case *ast.SequenceNode:
		seq := make([]YamlValue, 0, len(n.Values))
		for _, item := range n.Values {
			v, err := astNodeToYamlValue(item, depth+1)
			if err != nil {
				return YamlNullVal(), err
			}
			seq = append(seq, v)
		}
		return YamlSeqVal(seq), nil
	case *ast.MappingNode:
		m := NewYamlMap()
		for _, entry := range n.Values {
			if err := applyMappingEntry(m, entry, depth+1); err != nil {
				return YamlNullVal(), err
			}
		}
		return YamlMapVal(m), nil
	case *ast.MappingValueNode:
		m := NewYamlMap()
		if err := applyMappingEntry(m, n, depth+1); err != nil {
			return YamlNullVal(), err
		}
		return YamlMapVal(m), nil
	default:
		// Fallback: decode any exotic node via yaml.UnmarshalWithOptions into ordered MapSlice/any.
		var raw any
		if err := yaml.NodeToValue(node, &raw, yaml.UseOrderedMap(), yaml.AllowDuplicateMapKey()); err != nil {
			return YamlNullVal(), err
		}
		return decodedAnyToYamlValue(raw, depth+1)
	}
}

func applyMappingEntry(m *YamlMap, entry *ast.MappingValueNode, depth int) error {
	if entry == nil {
		return nil
	}
	keyVal, err := astNodeToYamlValue(entry.Key, depth)
	if err != nil {
		return err
	}
	val, err := astNodeToYamlValue(entry.Value, depth)
	if err != nil {
		return err
	}
	m.Set(keyVal.ToDisplayString(), val)
	return nil
}

func decodedAnyToYamlValue(raw any, depth int) (YamlValue, error) {
	if depth > yamlMaxDepth {
		return YamlNullVal(), errors.New("YAML: nesting is too deep")
	}
	switch v := raw.(type) {
	case nil:
		return YamlNullVal(), nil
	case bool:
		return YamlBoolVal(v), nil
	case int:
		return YamlNumVal(float64(v)), nil
	case int64:
		return YamlNumVal(float64(v)), nil
	case uint64:
		return YamlNumVal(float64(v)), nil
	case float64:
		return YamlNumVal(v), nil
	case string:
		return YamlStrVal(v), nil
	case []any:
		seq := make([]YamlValue, 0, len(v))
		for _, item := range v {
			el, err := decodedAnyToYamlValue(item, depth+1)
			if err != nil {
				return YamlNullVal(), err
			}
			seq = append(seq, el)
		}
		return YamlSeqVal(seq), nil
	case yaml.MapSlice:
		m := NewYamlMap()
		for _, item := range v {
			k, err := decodedAnyToYamlValue(item.Key, depth+1)
			if err != nil {
				return YamlNullVal(), err
			}
			val, err := decodedAnyToYamlValue(item.Value, depth+1)
			if err != nil {
				return YamlNullVal(), err
			}
			m.Set(k.ToDisplayString(), val)
		}
		return YamlMapVal(m), nil
	default:
		return YamlStrVal(""), nil
	}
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

const blankURL = "about:blank"

var (
	defaultLinkSchemes  = []string{"http", "https", "mailto", "tel"}
	defaultImageSchemes = []string{"http", "https"}
)

func isCtrlChar(c rune) bool {
	return c <= 0x1f || (c >= 0x7f && c <= 0x9f) || (c >= 0x2000 && c <= 0x200d) || c == 0xfeff || c == 0xfffe || c == 0xffff
}

func hexValByte(b byte) (byte, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	default:
		return 0, false
	}
}

func decodeURIComponent(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		if s[i] == '%' && i+2 < len(s) {
			if h, ok1 := hexValByte(s[i+1]); ok1 {
				if l, ok2 := hexValByte(s[i+2]); ok2 {
					out = append(out, (h<<4)|l)
					i += 3
					continue
				}
			}
		}
		out = append(out, s[i])
		i++
	}
	if !utf8.Valid(out) {
		return s
	}
	return string(out)
}

func stripCtrl(s string) (string, bool) {
	changed := false
	var out strings.Builder
	out.Grow(len(s))
	for _, c := range s {
		if isCtrlChar(c) {
			changed = true
		} else {
			out.WriteRune(c)
		}
	}
	return out.String(), changed
}

func replaceURLHTMLEntities(s string) (string, bool) {
	var out strings.Builder
	out.Grow(len(s))
	changed := false
	for i := 0; i < len(s); {
		if s[i] == '&' && i+1 < len(s) && s[i+1] == '#' {
			j := i + 2
			for j < len(s) && (IsWord(rune(s[j]))) {
				j++
			}
			if j > i+2 {
				inner := s[i+2 : j]
				end := j
				if j < len(s) && s[j] == ';' {
					end = j + 1
				}
				var code uint32
				if n, err := strconv.ParseUint(inner, 10, 32); err == nil {
					code = uint32(n) & 0xffff
				}
				out.WriteRune(rune(code))
				changed = true
				i = end
				continue
			}
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		out.WriteRune(r)
		i += sz
	}
	return out.String(), changed
}

func stripHTMLCtrlEntities(s string) (string, bool) {
	var out strings.Builder
	out.Grow(len(s))
	changed := false
	for i := 0; i < len(s); {
		if i+9 <= len(s) && strings.EqualFold(s[i:i+9], "&newline;") {
			changed = true
			i += 9
		} else if i+5 <= len(s) && strings.EqualFold(s[i:i+5], "&tab;") {
			changed = true
			i += 5
		} else {
			r, sz := utf8.DecodeRuneInString(s[i:])
			out.WriteRune(r)
			i += sz
		}
	}
	return out.String(), changed
}

func stripWSEscapes(s string) (string, bool) {
	var out strings.Builder
	out.Grow(len(s))
	changed := false
	for i := 0; i < len(s); {
		slen := 0
		if s[i] == '\\' {
			slen = 1
		} else if i+3 <= len(s) && strings.EqualFold(s[i:i+3], "%5c") {
			slen = 3
		}
		if slen > 0 {
			after := i + slen
			if after+3 <= len(s) && (strings.EqualFold(s[after:after+3], "%6e") ||
				strings.EqualFold(s[after:after+3], "%72") ||
				strings.EqualFold(s[after:after+3], "%74")) {
				changed = true
				i = after + 3
				continue
			}
			if after < len(s) && (s[after] == 'n' || s[after] == 'r' || s[after] == 't') {
				changed = true
				i = after + 1
				continue
			}
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		out.WriteRune(r)
		i += sz
	}
	return out.String(), changed
}

func hasUnwrapArtifacts(s string) bool {
	if _, c := stripCtrl(s); c {
		return true
	}
	if _, c := replaceURLHTMLEntities(s); c {
		return true
	}
	if _, c := stripHTMLCtrlEntities(s); c {
		return true
	}
	_, c := stripWSEscapes(s)
	return c
}

func unwrapURL(url string, percent bool) (string, bool) {
	out := strings.TrimSpace(url)
	if percent {
		out = decodeURIComponent(out)
	}
	for rounds := 1; rounds <= 32; rounds++ {
		s, _ := stripCtrl(out)
		s, _ = replaceURLHTMLEntities(s)
		s, _ = stripHTMLCtrlEntities(s)
		s, _ = stripCtrl(s)
		s, _ = stripWSEscapes(s)
		out = strings.TrimSpace(s)
		if percent {
			out = decodeURIComponent(out)
		}
		if !hasUnwrapArtifacts(out) {
			return out, true
		}
	}
	return "", false
}

func extractSchemePrefix(s string) (string, bool) {
	firstLine := s
	if before, _, ok := strings.Cut(s, "\n"); ok {
		firstLine = before
	}
	best := -1
	for i := 1; i < len(firstLine); i++ {
		if firstLine[i] == ':' {
			best = i + 1
		}
	}
	lower := strings.ToLower(firstLine)
	for pos := 1; pos < len(lower); {
		rel := strings.Index(lower[pos:], "&colon;")
		if rel < 0 {
			break
		}
		end := pos + rel + 7
		if end > best {
			best = end
		}
		pos = end
	}
	if best < 0 {
		return "", false
	}
	return firstLine[:best], true
}

func isInvalidProtocol(protocol string) bool {
	for line := range strings.SplitSeq(protocol, "\n") {
		rest := strings.TrimLeftFunc(line, func(c rune) bool {
			return !IsWord(c)
		})
		lower := strings.ToLower(rest)
		if strings.HasPrefix(lower, "javascript") || strings.HasPrefix(lower, "data") || strings.HasPrefix(lower, "vbscript") {
			return true
		}
	}
	return false
}

func normalizeHTTPURL(raw string) (string, bool) {
	lower := strings.ToLower(raw)
	var scheme, rest string
	if strings.HasPrefix(lower, "http:") {
		scheme = "http"
		rest = raw[5:]
	} else if strings.HasPrefix(lower, "https:") {
		scheme = "https"
		rest = raw[6:]
	} else {
		return "", false
	}
	afterSlashes := strings.TrimLeft(rest, "/")
	if afterSlashes == "" {
		return "", false
	}
	authEnd := strings.IndexAny(afterSlashes, "/?#")
	if authEnd < 0 {
		authEnd = len(afterSlashes)
	}
	authority := afterSlashes[:authEnd]
	if authority == "" || strings.IndexFunc(authority, unicode.IsSpace) >= 0 {
		return "", false
	}
	tail := afterSlashes[authEnd:]
	hostPart := authority
	portPart := ""
	if before, after, ok := strings.CutLast(authority, ":"); ok {
		p := after
		allDigits := len(p) > 0
		for i := 0; i < len(p); i++ {
			if p[i] < '0' || p[i] > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			hostPart = before
			portPart = p
		} else if p == "" {
			hostPart = before
		}
	}
	if hostPart == "" {
		return "", false
	}
	defaultPort := "80"
	if scheme == "https" {
		defaultPort = "443"
	}
	var out strings.Builder
	out.WriteString(scheme)
	out.WriteString("://")
	out.WriteString(strings.ToLower(hostPart))
	if portPart != "" && portPart != defaultPort {
		out.WriteByte(':')
		out.WriteString(portPart)
	}
	pathAndRest := tail
	if tail == "" || strings.HasPrefix(tail, "?") || strings.HasPrefix(tail, "#") {
		pathAndRest = "/" + tail
	}
	for _, c := range pathAndRest {
		if c == ' ' {
			out.WriteString("%20")
		} else {
			out.WriteRune(c)
		}
	}
	return out.String(), true
}

// SanitizeURL refuses javascript:/data:/vbscript: URLs while preserving percent escapes.
func SanitizeURL(url string) string {
	if url == "" {
		return blankURL
	}
	decoded, ok1 := unwrapURL(url, true)
	kept, ok2 := unwrapURL(url, false)
	if !ok1 || !ok2 || decoded == "" || kept == "" {
		return blankURL
	}
	if strings.HasPrefix(decoded, ".") || strings.HasPrefix(decoded, "/") {
		return kept
	}
	schemeRaw, ok := extractSchemePrefix(strings.TrimLeftFunc(decoded, unicode.IsSpace))
	if !ok {
		return kept
	}
	protocol := strings.TrimSpace(strings.ToLower(schemeRaw))
	if isInvalidProtocol(protocol) {
		return blankURL
	}
	normalized := strings.ReplaceAll(strings.TrimLeftFunc(kept, unicode.IsSpace), "\\", "/")
	if protocol == "mailto:" || strings.Contains(protocol, "://") {
		return normalized
	}
	if protocol == "http:" || protocol == "https:" {
		if norm, ok := normalizeHTTPURL(normalized); ok {
			return norm
		}
		return blankURL
	}
	return normalized
}

func SafeURL(url string) string {
	return SanitizeURL(DecodeEntities(url))
}

func schemeName(url string) (string, bool) {
	if len(url) == 0 || !IsLetter(rune(url[0])) {
		return "", false
	}
	i := 1
	for i < len(url) && (IsLetter(rune(url[i])) || IsDigit(rune(url[i])) || url[i] == '+' || url[i] == '.' || url[i] == '-') {
		i++
	}
	if i < len(url) && url[i] == ':' {
		return url[:i], true
	}
	return "", false
}

func isSchemeAllowed(url string, schemes []string) bool {
	if len(url) >= 2 && (url[0] == '/' || url[0] == '\\') && (url[1] == '/' || url[1] == '\\') {
		return false
	}
	s, ok := schemeName(url)
	if !ok {
		return true
	}
	for _, allowed := range schemes {
		if strings.EqualFold(allowed, s) {
			return true
		}
	}
	return false
}

func allowURL(url string, schemes []string) (string, bool) {
	decoded, ok := unwrapURL(url, true)
	if !ok {
		return "", false
	}
	if isSchemeAllowed(url, schemes) && isSchemeAllowed(decoded, schemes) {
		return url, true
	}
	return "", false
}

func LinkURL(url string, options *RenderOptions) (string, bool) {
	if !options.LinksEnabled() {
		return "", false
	}
	schemes := options.LinkSchemes
	if schemes == nil {
		schemes = defaultLinkSchemes
	}
	return allowURL(url, schemes)
}

func ImageURL(url string, options *RenderOptions) (string, bool) {
	if !options.ImagesEnabled() {
		return "", false
	}
	schemes := options.ImageSchemes
	if schemes == nil {
		schemes = defaultImageSchemes
	}
	return allowURL(url, schemes)
}

func InternalLink(name string, options *RenderOptions) bool {
	url := SanitizeURL(name)
	if url == blankURL {
		return false
	}
	if _, ok := LinkURL(url, options); !ok {
		return false
	}
	var b strings.Builder
	for _, c := range name {
		if !IsInvalidXMLChar(c) && c != '\t' && c != '\n' && c != '\r' {
			b.WriteRune(c)
		}
	}
	seen := strings.TrimLeftFunc(b.String(), func(c rune) bool { return c <= 0x20 })
	_, ok := LinkURL(seen, options)
	return ok
}

func RelAttr(options *RenderOptions) string {
	rel := "noopener"
	if options.LinkRel != nil {
		rel = *options.LinkRel
	}
	if rel == "" {
		return ""
	}
	return fmt.Sprintf(` rel="%s"`, Esc(rel))
}

func Linked(body, url, id string, links *[]LinkInfo, options *RenderOptions, attrs string) string {
	href, ok := LinkURL(url, options)
	if !ok {
		return body
	}
	*links = append(*links, LinkInfo{ID: id, Href: href, Internal: false})
	return fmt.Sprintf(`<a href="%s"%s%s>%s</a>`, Esc(href), attrs, RelAttr(options), body)
}

func LinkedInternal(body, name, id string, links *[]LinkInfo, options *RenderOptions) string {
	safe := InternalLink(name, options)
	target := Esc(name)
	hrefAttr := ""
	if safe {
		hrefAttr = fmt.Sprintf(` href="%s"%s`, target, RelAttr(options))
	}
	*links = append(*links, LinkInfo{ID: id, Href: name, Internal: true})
	return fmt.Sprintf(`<a class="internal-link"%s data-href="%s">%s</a>`, hrefAttr, target, body)
}

// IsSpace matches JS `\s`.
func IsSpace(c rune) bool {
	if c < 128 {
		return c == 32 || (c >= 9 && c <= 13)
	}
	return c == 0xa0 || c == 0x1680 || (c >= 0x2000 && c <= 0x200a) ||
		c == 0x2028 || c == 0x2029 || c == 0x202f || c == 0x205f ||
		c == 0x3000 || c == 0xfeff
}

func IsBlank(c rune) bool {
	return c == 32 || c == 9
}

func IsLineEnd(c rune) bool {
	return c == 10 || c == 13 || c == 0x2028 || c == 0x2029
}

func IsDigit(c rune) bool {
	return c >= '0' && c <= '9'
}

func IsLetter(c rune) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

func IsHex(c rune) bool {
	return (c >= '0' && c <= '9') || (c >= 'A' && c <= 'F') || (c >= 'a' && c <= 'f')
}

// IsWord matches ASCII `\w`.
func IsWord(c rune) bool {
	return (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '_'
}

const unicodePacked = "4q 0 b 0 5 0 6 m 2 u 2 cp 5 b f 4 8 0 2 0 3m 4 2 1 3 3 9 0 2 2 2 0 2 j 2 2a 2 3u 9 4d a 11 3 0 8 12 21 q 6 2 1a 16 10 1 2 2q 2 0 g 1 8 1 b 2 3 0 h 0 2 t u 2g c 0 p w a 1 5 0 6 l 5 0 a 0 4 0 o o 20 0 2 a 2g 1h 4 0 j 0 8 9 g 6 2 6 6 7 3 1 3 l 2 6 2 0 4 3 4 0 h 0 e 1 2 2 f 1 k 5 5 1 3 l 2 6 2 1 2 1 2 1 w 3 2 0 k 2 h 8 2 2 2 l 2 6 2 1 2 4 4 0 j 0 g 1 10 7 3 1 3 l 2 6 2 1 2 4 4 0 v 1 2 2 g 0 i 0 2 5 4 2 2 3 4 1 2 0 2 1 4 1 4 2 4 b n 0 1h 7 2 2 2 m 2 9 2 4 4 0 r 1 7 1 10 7 2 2 2 m 2 9 2 4 4 0 x 0 2 1 g 1 j 7 2 2 2 14 3 0 h 0 i 1 p 5 6 h 4 n 2 8 2 0 3 6 1n 1b 2 1 d 6 1n 1 2 0 3 1 2 0 3 0 7 3 2 6 2 2 2 0 2 0 3 1 2 3 2 1 a 0 3 4 2 0 m 3 x 0 1s 7 2 z s 4 38 16 l 0 h 5 5 3 4 0 4 1 8 2 5 c d 0 i 11 2 0 6 0 3 16 2 98 2 3 3 6 2 0 2 3 3 14 2 3 3 w 2 3 3 6 2 0 2 3 3 e 2 1k 2 3 3 1u 12 f h 2c d h7 3 g 2 p 6 22 m c 2 3 f h f h f c 2 2 g 1f 10 0 5 0 1w 2f 9 14 2 0 6 1x b s 1g t 3 4 c 17 m 6 1l m a 1g 2b 0 2m 1a i 6 1k t e 1 b 17 r z 16 2 b z 30 3 2 3 4 1 a 5b 1t 7p 3 5 3 11 3 5 3 7 2 0 2 0 2 0 2 u 3 1g 2 6 2 0 4 2 2 6 4 3 3 5 5 c 6 2 2 6 39 0 e 0 h c 2u 0 5 0 3 9 2 0 4 4 7 0 2 0 2 0 2 3 2 a 3 3 6 4 5 0 1h 1 22k 1a 2 1a 2 3o 7 3 4 1 d 11 2 0 6 0 3 1j 8 0 h m a 6 2 6 2 6 2 6 2 6 2 6 2 6 2 6 29 0 d2 1 17 4 6 1 5 2d 7 2 2 2h 2 3 6 14 4 2l i q 1i f e9 52t 23 g5o 1g wc 1w 19 3 7g 4 f b 1 l 1a h o 9 1x 1e 8 3 2u 3 3 2 3 d a 26 9 2 2 2 3 2 m u 1f f 1d 1r 5 4 0 f r b m q s 8 1a t 0 1d 14 o 2 2 7 l m 4 0 6 1b 2 0 4 1 3 4 3 0 2 0 p 2 3 a 8 2 d 5 3 5 3 5 a 6 2 6 42 y u 8mb d m 5 1c 6it a5 3 2x 13 6 d 4 6 0 2 9 2 c 2 4 2 0 2 1 2 1 2 2z y a2 j 1r 3 1h 15 b 39 4 2 3q 11 p 7 p c 2g 4 5 3 5 3 5 3 2"

type u16Range struct {
	lo uint16
	hi uint16
}

var (
	unicodeOnce  sync.Once
	unicodeTable []u16Range
)

func initUnicodeTable() {
	parts := strings.Split(unicodePacked, " ")
	out := make([]u16Range, 0, len(parts)/2)
	var prev uint64
	for i := 0; i+1 < len(parts); i += 2 {
		d1, _ := strconv.ParseUint(parts[i], 36, 32)
		d2, _ := strconv.ParseUint(parts[i+1], 36, 32)
		start := prev + d1
		prev = start + d2
		out = append(out, u16Range{lo: uint16(start), hi: uint16(prev)})
	}
	unicodeTable = out
}

func IsUnicodeLetter(code rune) bool {
	if code < 0xaa || code > 0xffdc {
		return false
	}
	unicodeOnce.Do(initUnicodeTable)
	c := uint16(code)
	_, ok := slices.BinarySearchFunc(unicodeTable, c, func(r u16Range, target uint16) int {
		if r.hi < target {
			return -1
		}
		if r.lo > target {
			return 1
		}
		return 0
	})
	return ok
}
