package crdt

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"math"
	"sort"
	"strconv"
)

// ValueKind discriminates the concrete payload stored in a crdt.Value.
type ValueKind uint8

const (
	KindNull ValueKind = iota
	KindBool
	KindInt64
	KindFloat64
	KindString
	KindBytes
	KindList
	KindMap
)

// Value is a strongly typed, deterministic JSON-compatible value stored inside
// LWWMap containers and DocSnapshot projections (avoiding weak map[string]any).
type Value struct {
	Kind    ValueKind
	Bool    bool
	Int64   int64
	Float64 float64
	Str     string
	Bytes   []byte
	List    []Value
	Map     map[string]Value
}

func NullValue() Value           { return Value{Kind: KindNull} }
func BoolValue(b bool) Value     { return Value{Kind: KindBool, Bool: b} }
func IntValue(v int64) Value     { return Value{Kind: KindInt64, Int64: v} }
func FloatValue(v float64) Value { return Value{Kind: KindFloat64, Float64: v} }
func StringValue(s string) Value { return Value{Kind: KindString, Str: s} }
func BytesValue(b []byte) Value {
	cp := append([]byte(nil), b...)
	return Value{Kind: KindBytes, Bytes: cp}
}
func ListValue(items ...Value) Value {
	cp := make([]Value, len(items))
	for i := range items {
		cp[i] = items[i].Clone()
	}
	return Value{Kind: KindList, List: cp}
}
func MapValue(m map[string]Value) Value {
	cp := make(map[string]Value, len(m))
	for k, v := range m {
		cp[k] = v.Clone()
	}
	return Value{Kind: KindMap, Map: cp}
}

// Clone returns a deep copy of v.
func (v Value) Clone() Value {
	switch v.Kind {
	case KindBytes:
		return BytesValue(v.Bytes)
	case KindList:
		cp := make([]Value, len(v.List))
		for i := range v.List {
			cp[i] = v.List[i].Clone()
		}
		return Value{Kind: KindList, List: cp}
	case KindMap:
		cp := make(map[string]Value, len(v.Map))
		for k, val := range v.Map {
			cp[k] = val.Clone()
		}
		return Value{Kind: KindMap, Map: cp}
	default:
		return v
	}
}

// Equal reports deep structural equality between two Values.
func (v Value) Equal(other Value) bool {
	if v.Kind != other.Kind {
		return false
	}
	switch v.Kind {
	case KindNull:
		return true
	case KindBool:
		return v.Bool == other.Bool
	case KindInt64:
		return v.Int64 == other.Int64
	case KindFloat64:
		if math.IsNaN(v.Float64) && math.IsNaN(other.Float64) {
			return true
		}
		return v.Float64 == other.Float64
	case KindString:
		return v.Str == other.Str
	case KindBytes:
		return bytes.Equal(v.Bytes, other.Bytes)
	case KindList:
		if len(v.List) != len(other.List) {
			return false
		}
		for i := range v.List {
			if !v.List[i].Equal(other.List[i]) {
				return false
			}
		}
		return true
	case KindMap:
		if len(v.Map) != len(other.Map) {
			return false
		}
		for k, val := range v.Map {
			ov, ok := other.Map[k]
			if !ok || !val.Equal(ov) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// AsString returns the string payload if v is KindString.
func (v Value) AsString() (string, bool) {
	if v.Kind == KindString {
		return v.Str, true
	}
	return "", false
}

// MarshalJSON encodes v deterministically (with sorted map keys).
func (v Value) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	if err := v.writeJSON(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (v Value) writeJSON(buf *bytes.Buffer) error {
	switch v.Kind {
	case KindNull:
		buf.WriteString("null")
		return nil
	case KindBool:
		if v.Bool {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
		return nil
	case KindInt64:
		buf.WriteString(strconv.FormatInt(v.Int64, 10))
		return nil
	case KindFloat64:
		if math.IsNaN(v.Float64) || math.IsInf(v.Float64, 0) {
			buf.WriteString("null")
			return nil
		}
		b, err := json.Marshal(v.Float64)
		if err != nil {
			return err
		}
		buf.Write(b)
		return nil
	case KindString:
		b, err := json.Marshal(v.Str)
		if err != nil {
			return err
		}
		buf.Write(b)
		return nil
	case KindBytes:
		encoded := base64.StdEncoding.EncodeToString(v.Bytes)
		b, err := json.Marshal(encoded)
		if err != nil {
			return err
		}
		buf.Write(b)
		return nil
	case KindList:
		buf.WriteByte('[')
		for i, item := range v.List {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := item.writeJSON(buf); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
		return nil
	case KindMap:
		keys := make([]string, 0, len(v.Map))
		for k := range v.Map {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			kb, err := json.Marshal(k)
			if err != nil {
				return err
			}
			buf.Write(kb)
			buf.WriteByte(':')
			if err := v.Map[k].writeJSON(buf); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
		return nil
	default:
		buf.WriteString("null")
		return nil
	}
}

// UnmarshalJSON decodes arbitrary JSON into a strongly typed crdt.Value.
func (v *Value) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	val, err := decodeJSONValue(dec)
	if err != nil {
		return err
	}
	*v = val
	return nil
}

// DecodeJSON parses raw JSON bytes into a crdt.Value.
func DecodeJSON(data []byte) (Value, error) {
	var v Value
	if err := v.UnmarshalJSON(data); err != nil {
		return NullValue(), newErr(ErrEncoding, "decode json value: %v", err)
	}
	return v, nil
}

func decodeJSONValue(dec *json.Decoder) (Value, error) {
	tok, err := dec.Token()
	if err != nil {
		return NullValue(), err
	}
	return decodeJSONToken(dec, tok)
}

func decodeJSONToken(dec *json.Decoder, tok json.Token) (Value, error) {
	switch t := tok.(type) {
	case nil:
		return NullValue(), nil
	case bool:
		return BoolValue(t), nil
	case string:
		return StringValue(t), nil
	case json.Number:
		s := t.String()
		if !bytes.ContainsAny([]byte(s), ".eE") {
			if iv, err := strconv.ParseInt(s, 10, 64); err == nil {
				return IntValue(iv), nil
			}
		}
		fv, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return NullValue(), err
		}
		return FloatValue(fv), nil
	case json.Delim:
		switch t {
		case '[':
			list := make([]Value, 0)
			for dec.More() {
				item, err := decodeJSONValue(dec)
				if err != nil {
					return NullValue(), err
				}
				list = append(list, item)
			}
			// consume closing ']'
			if _, err := dec.Token(); err != nil {
				return NullValue(), err
			}
			return Value{Kind: KindList, List: list}, nil
		case '{':
			m := make(map[string]Value)
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return NullValue(), err
				}
				key, ok := keyTok.(string)
				if !ok {
					return NullValue(), newErr(ErrEncoding, "expected string object key")
				}
				val, err := decodeJSONValue(dec)
				if err != nil {
					return NullValue(), err
				}
				m[key] = val
			}
			// consume closing '}'
			if _, err := dec.Token(); err != nil {
				return NullValue(), err
			}
			return Value{Kind: KindMap, Map: m}, nil
		default:
			return NullValue(), newErr(ErrEncoding, "unexpected delimiter %q", t)
		}
	default:
		return NullValue(), newErr(ErrEncoding, "unexpected JSON token")
	}
}
