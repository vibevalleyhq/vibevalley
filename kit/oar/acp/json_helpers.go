// Package acp implements the Agent Client Protocol (ACP) v1 and v2 runtime adapter
// for VibeValley OAR, including generic ACP agents and Antigravity CLI extensions.
package acp

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
)

type jsonObj = map[string]json.RawMessage

func decodeJSONObj(raw json.RawMessage) jsonObj {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil
	}
	var obj jsonObj
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return nil
	}
	return obj
}

func decodeJSONArray(raw json.RawMessage) []json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(trimmed, &arr); err != nil {
		return nil
	}
	return arr
}

func decodeJSONString(raw json.RawMessage) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return "", false
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err != nil {
		return "", false
	}
	return s, true
}

func decodeJSONBool(raw json.RawMessage) (bool, bool) {
	trimmed := bytes.TrimSpace(raw)
	if bytes.Equal(trimmed, []byte("true")) {
		return true, true
	}
	if bytes.Equal(trimmed, []byte("false")) {
		return false, true
	}
	return false, false
}

func decodeJSONUint64(raw json.RawMessage) (uint64, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return 0, false
	}
	var v uint64
	if err := json.Unmarshal(trimmed, &v); err != nil {
		return 0, false
	}
	return v, true
}

func isJSONNull(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

func isJSONObject(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '{'
}

func isJSONArray(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '['
}

func isJSONString(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '"'
}

func getObjString(obj jsonObj, key string) (string, bool) {
	if obj == nil {
		return "", false
	}
	raw, ok := obj[key]
	if !ok {
		return "", false
	}
	return decodeJSONString(raw)
}

func strOf(raw json.RawMessage, key string) (string, bool) {
	return getObjString(decodeJSONObj(raw), key)
}

// jsonPointer resolves an RFC 6901 JSON pointer (e.g. "/models/availableModels"
// or "/_meta/opencode~1child-session") against raw.
func jsonPointer(raw json.RawMessage, ptr string) (json.RawMessage, bool) {
	if ptr == "" {
		return raw, len(bytes.TrimSpace(raw)) > 0
	}
	if ptr[0] != '/' {
		return nil, false
	}
	cur := raw
	parts := strings.Split(ptr[1:], "/")
	for _, part := range parts {
		unescaped := strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		obj := decodeJSONObj(cur)
		if obj == nil {
			return nil, false
		}
		next, ok := obj[unescaped]
		if !ok {
			return nil, false
		}
		cur = next
	}
	return cur, true
}

func mustMarshalJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage("null")
	}
	return b
}

func cloneRaw(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	cp := make(json.RawMessage, len(raw))
	copy(cp, raw)
	return cp
}

// orderedKV represents a single key-value pair decoded in wire order from a JSON object.
type orderedKV struct {
	Key string
	Val json.RawMessage
}

// decodeOrderedJSONObj decodes a JSON object while preserving original field order.
func decodeOrderedJSONObj(raw json.RawMessage) ([]orderedKV, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	tok, err := dec.Token()
	if err != nil {
		return nil, false
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, false
	}
	var out []orderedKV
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return nil, false
		}
		key, ok := kTok.(string)
		if !ok {
			return nil, false
		}
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return nil, false
		}
		out = append(out, orderedKV{Key: key, Val: val})
	}
	if _, err := dec.Token(); err != nil && err != io.EOF {
		return nil, false
	}
	return out, true
}

// encodeOrderedJSONObj encodes ordered key-value pairs into a valid JSON object.
func encodeOrderedJSONObj(pairs []orderedKV) json.RawMessage {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, kv := range pairs {
		if i > 0 {
			buf.WriteByte(',')
		}
		kb, _ := json.Marshal(kv.Key)
		buf.Write(kb)
		buf.WriteByte(':')
		val := bytes.TrimSpace(kv.Val)
		if len(val) == 0 {
			buf.WriteString("null")
		} else {
			buf.Write(val)
		}
	}
	buf.WriteByte('}')
	return buf.Bytes()
}

// jsonCanonicalEqual compares two raw JSON values for semantic equality.
func jsonCanonicalEqual(a, b json.RawMessage) bool {
	ta := bytes.TrimSpace(a)
	tb := bytes.TrimSpace(b)
	if bytes.Equal(ta, tb) {
		return true
	}
	if len(ta) == 0 || len(tb) == 0 {
		return false
	}
	if ta[0] != tb[0] {
		return false
	}
	switch ta[0] {
	case '"':
		sa, oka := decodeJSONString(ta)
		sb, okb := decodeJSONString(tb)
		return oka && okb && sa == sb
	case '{':
		oa := decodeJSONObj(ta)
		ob := decodeJSONObj(tb)
		if oa == nil || ob == nil || len(oa) != len(ob) {
			return false
		}
		for k, va := range oa {
			vb, ok := ob[k]
			if !ok || !jsonCanonicalEqual(va, vb) {
				return false
			}
		}
		return true
	case '[':
		aa := decodeJSONArray(ta)
		ab := decodeJSONArray(tb)
		if len(aa) != len(ab) {
			return false
		}
		for i := range aa {
			if !jsonCanonicalEqual(aa[i], ab[i]) {
				return false
			}
		}
		return true
	default:
		return bytes.Equal(ta, tb)
	}
}
