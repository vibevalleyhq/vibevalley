package canvas

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
)

var (
	// ErrEmptyExtensionKey is returned when inserting an empty extension key.
	ErrEmptyExtensionKey = errors.New("extension key cannot be empty")
	// ErrNonFiniteFloat is returned when a non-finite float is passed as an extension value.
	ErrNonFiniteFloat = errors.New("non-finite floating point number in JSON extension")
)

// ExtensionFields holds opaque non-standard JSON Canvas fields so third-party
// metadata survives load/save round-trips without exposing untyped maps.
type ExtensionFields struct {
	entries map[string]json.RawMessage
}

// NewExtensionFields creates an empty ExtensionFields container.
func NewExtensionFields() ExtensionFields {
	return ExtensionFields{}
}

// IsEmpty reports whether there are no extension fields.
func (e *ExtensionFields) IsEmpty() bool {
	return e == nil || len(e.entries) == 0
}

// Len returns the number of extension fields.
func (e *ExtensionFields) Len() int {
	if e == nil {
		return 0
	}
	return len(e.entries)
}

// ContainsKey reports whether key exists in the extension fields.
func (e *ExtensionFields) ContainsKey(key string) bool {
	if e == nil {
		return false
	}
	_, ok := e.entries[key]
	return ok
}

// Keys returns all extension keys in sorted deterministic order.
func (e *ExtensionFields) Keys() []string {
	if e == nil || len(e.entries) == 0 {
		return nil
	}
	keys := make([]string, 0, len(e.entries))
	for k := range e.entries {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// GetAs decodes the extension value at key into dst. Returns (false, nil) if key is absent.
func (e *ExtensionFields) GetAs(key string, dst any) (bool, error) {
	if e == nil {
		return false, nil
	}
	raw, ok := e.entries[key]
	if !ok {
		return false, nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return false, fmt.Errorf("extension value codec error: %w", err)
	}
	return true, nil
}

// InsertAs encodes value as JSON and stores it under key.
func (e *ExtensionFields) InsertAs(key string, value any) error {
	if key == "" {
		return ErrEmptyExtensionKey
	}
	if f, ok := value.(float64); ok {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return ErrNonFiniteFloat
		}
		if f == 0 {
			value = 0.0
		}
	}
	if f, ok := value.(float32); ok {
		if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
			return ErrNonFiniteFloat
		}
		if f == 0 {
			value = float32(0)
		}
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("extension value codec error: %w", err)
	}
	if e.entries == nil {
		e.entries = make(map[string]json.RawMessage)
	}
	e.entries[key] = normalizeJSON(encoded)
	return nil
}

// SetRaw stores an already-encoded JSON value under key.
func (e *ExtensionFields) SetRaw(key string, raw json.RawMessage) error {
	if key == "" {
		return ErrEmptyExtensionKey
	}
	if !json.Valid(raw) {
		return fmt.Errorf("extension value codec error: invalid json for key %q", key)
	}
	if e.entries == nil {
		e.entries = make(map[string]json.RawMessage)
	}
	e.entries[key] = normalizeJSON(raw)
	return nil
}

// Raw returns a copy of the raw JSON bytes for key.
func (e *ExtensionFields) Raw(key string) (json.RawMessage, bool) {
	if e == nil {
		return nil, false
	}
	raw, ok := e.entries[key]
	if !ok {
		return nil, false
	}
	return slices.Clone(raw), true
}

// Remove deletes key and reports whether it was present.
func (e *ExtensionFields) Remove(key string) bool {
	if e == nil || e.entries == nil {
		return false
	}
	_, ok := e.entries[key]
	if ok {
		delete(e.entries, key)
	}
	return ok
}

// Clear removes all extension fields.
func (e *ExtensionFields) Clear() {
	if e != nil {
		clear(e.entries)
	}
}

// Clone returns a deep copy of the extension fields.
func (e ExtensionFields) Clone() ExtensionFields {
	if len(e.entries) == 0 {
		return ExtensionFields{}
	}
	out := make(map[string]json.RawMessage, len(e.entries))
	for k, v := range e.entries {
		out[k] = slices.Clone(v)
	}
	return ExtensionFields{entries: out}
}

// Equal reports whether two ExtensionFields contain identical keys and JSON values.
func (e ExtensionFields) Equal(other ExtensionFields) bool {
	if len(e.entries) != len(other.entries) {
		return false
	}
	for k, v := range e.entries {
		ov, ok := other.entries[k]
		if !ok {
			return false
		}
		if !bytes.Equal(normalizeJSON(v), normalizeJSON(ov)) {
			return false
		}
	}
	return true
}

// MarshalJSON encodes extension fields as a sorted JSON object.
func (e ExtensionFields) MarshalJSON() ([]byte, error) {
	if len(e.entries) == 0 {
		return []byte("{}"), nil
	}
	keys := e.Keys()
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		kb, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		buf.Write(kb)
		buf.WriteByte(':')
		buf.Write(e.entries[k])
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// UnmarshalJSON decodes a JSON object into ExtensionFields.
func (e *ExtensionFields) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	e.entries = make(map[string]json.RawMessage, len(raw))
	for k, v := range raw {
		e.entries[k] = normalizeJSON(v)
	}
	return nil
}

func normalizeJSON(raw json.RawMessage) json.RawMessage {
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return slices.Clone(raw)
	}
	b := buf.Bytes()
	if bytes.Equal(b, []byte("-0")) || bytes.Equal(b, []byte("-0.0")) {
		return json.RawMessage("0")
	}
	return slices.Clone(b)
}

func mergeExtensionsIntoObject(baseJSON []byte, ext ExtensionFields) ([]byte, error) {
	if ext.IsEmpty() {
		return baseJSON, nil
	}
	trimmed := bytes.TrimSpace(baseJSON)
	if len(trimmed) < 2 || trimmed[0] != '{' || trimmed[len(trimmed)-1] != '}' {
		return nil, fmt.Errorf("expected JSON object when merging extensions")
	}
	keys := ext.Keys()
	var buf bytes.Buffer
	buf.Write(trimmed[:len(trimmed)-1])
	needComma := len(bytes.TrimSpace(trimmed[1:len(trimmed)-1])) > 0
	for _, k := range keys {
		if needComma {
			buf.WriteByte(',')
		}
		needComma = true
		kb, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		buf.Write(kb)
		buf.WriteByte(':')
		buf.Write(ext.entries[k])
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func extractExtensions(data []byte, knownKeys map[string]struct{}) (ExtensionFields, error) {
	var all map[string]json.RawMessage
	if err := json.Unmarshal(data, &all); err != nil {
		return ExtensionFields{}, err
	}
	ext := ExtensionFields{}
	for k, v := range all {
		if _, ok := knownKeys[k]; ok {
			continue
		}
		if ext.entries == nil {
			ext.entries = make(map[string]json.RawMessage)
		}
		ext.entries[k] = normalizeJSON(v)
	}
	return ext, nil
}
