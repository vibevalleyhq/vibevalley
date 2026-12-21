package pele

import (
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"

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
