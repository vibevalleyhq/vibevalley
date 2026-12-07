package genui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

// ValueKind discriminates the six GenUI StateValue variants.
type ValueKind uint8

const (
	ValueNull ValueKind = iota
	ValueBool
	ValueNumber
	ValueText
	ValueList
	ValueRecord
)

// RecordEntry is an ordered key-value pair inside a StateValue record.
type RecordEntry struct {
	Key   string
	Value StateValue
}

// StateValue is the dynamically-typed runtime value used by GenUI state and expressions.
type StateValue struct {
	Kind   ValueKind
	Bool   bool
	Number float64
	Text   string
	List   []StateValue
	Record []RecordEntry
}

// NullValue constructs a null StateValue.
func NullValue() StateValue { return StateValue{Kind: ValueNull} }

// BoolValue constructs a boolean StateValue.
func BoolValue(v bool) StateValue { return StateValue{Kind: ValueBool, Bool: v} }

// NumberValue constructs a finite numeric StateValue, rejecting NaN and Inf.
func NumberValue(v float64) (StateValue, *GenUiError) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return StateValue{}, &GenUiError{Code: ErrCodeNonFiniteResult, Context: "state number"}
	}
	return StateValue{Kind: ValueNumber, Number: normalizeZero(v)}, nil
}

// MustNumberValue constructs a numeric StateValue normalizing -0 to 0.
func MustNumberValue(v float64) StateValue {
	return StateValue{Kind: ValueNumber, Number: normalizeZero(v)}
}

// TextValue constructs a text StateValue.
func TextValue(s string) StateValue { return StateValue{Kind: ValueText, Text: s} }

// ListValue constructs a list StateValue.
func ListValue(items []StateValue) StateValue {
	if items == nil {
		items = []StateValue{}
	}
	return StateValue{Kind: ValueList, List: items}
}

// RecordValue constructs an ordered record StateValue.
func RecordValue(entries []RecordEntry) StateValue {
	if entries == nil {
		entries = []RecordEntry{}
	}
	return StateValue{Kind: ValueRecord, Record: entries}
}

// Clone returns a deep copy of v.
func (v StateValue) Clone() StateValue {
	switch v.Kind {
	case ValueList:
		out := make([]StateValue, len(v.List))
		for i := range v.List {
			out[i] = v.List[i].Clone()
		}
		return StateValue{Kind: ValueList, List: out}
	case ValueRecord:
		out := make([]RecordEntry, len(v.Record))
		for i := range v.Record {
			out[i] = RecordEntry{Key: v.Record[i].Key, Value: v.Record[i].Value.Clone()}
		}
		return StateValue{Kind: ValueRecord, Record: out}
	default:
		return v
	}
}

// TypeName returns the canonical GenUI type name of v.
func (v StateValue) TypeName() string {
	switch v.Kind {
	case ValueNull:
		return "null"
	case ValueBool:
		return "bool"
	case ValueNumber:
		return "number"
	case ValueText:
		return "text"
	case ValueList:
		return "list"
	case ValueRecord:
		return "record"
	default:
		return "null"
	}
}

// IsTruthy evaluates GenUI truthiness semantics.
func (v StateValue) IsTruthy() bool {
	switch v.Kind {
	case ValueNull:
		return false
	case ValueBool:
		return v.Bool
	case ValueNumber:
		return v.Number != 0 && !math.IsNaN(v.Number)
	case ValueText:
		return len(v.Text) > 0
	case ValueList:
		return len(v.List) > 0
	case ValueRecord:
		return len(v.Record) > 0
	default:
		return false
	}
}

// AsBool extracts a bool value.
func (v StateValue) AsBool() (bool, bool) {
	if v.Kind == ValueBool {
		return v.Bool, true
	}
	return false, false
}

// AsFloat64 extracts a number value.
func (v StateValue) AsFloat64() (float64, bool) {
	if v.Kind == ValueNumber {
		return v.Number, true
	}
	return 0, false
}

// AsString extracts a text value.
func (v StateValue) AsString() (string, bool) {
	if v.Kind == ValueText {
		return v.Text, true
	}
	return "", false
}

// AsList extracts a list slice.
func (v StateValue) AsList() ([]StateValue, bool) {
	if v.Kind == ValueList {
		return v.List, true
	}
	return nil, false
}

// AsRecord extracts a record entry slice.
func (v StateValue) AsRecord() ([]RecordEntry, bool) {
	if v.Kind == ValueRecord {
		return v.Record, true
	}
	return nil, false
}

// GetField looks up key in a record (last matching entry wins, matching v-genui).
func (v StateValue) GetField(key string) (StateValue, bool) {
	if v.Kind != ValueRecord {
		return StateValue{}, false
	}
	for i := len(v.Record) - 1; i >= 0; i-- {
		if v.Record[i].Key == key {
			return v.Record[i].Value, true
		}
	}
	return StateValue{}, false
}

// StructuralEq compares two StateValues for deep structural equality (order-insensitive for record keys).
func (v StateValue) StructuralEq(other StateValue) bool {
	if v.Kind != other.Kind {
		return false
	}
	switch v.Kind {
	case ValueNull:
		return true
	case ValueBool:
		return v.Bool == other.Bool
	case ValueNumber:
		return v.Number == other.Number
	case ValueText:
		return v.Text == other.Text
	case ValueList:
		if len(v.List) != len(other.List) {
			return false
		}
		for i := range v.List {
			if !v.List[i].StructuralEq(other.List[i]) {
				return false
			}
		}
		return true
	case ValueRecord:
		if len(v.Record) != len(other.Record) {
			return false
		}
		matched := make([]bool, len(other.Record))
		for _, a := range v.Record {
			found := false
			for j, b := range other.Record {
				if !matched[j] && b.Key == a.Key && a.Value.StructuralEq(b.Value) {
					matched[j] = true
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// ToDisplayString renders v as a human-readable display string for templates and UI fields.
func (v StateValue) ToDisplayString() string {
	switch v.Kind {
	case ValueNull:
		return ""
	case ValueBool:
		if v.Bool {
			return "true"
		}
		return "false"
	case ValueNumber:
		return formatPlainNumber(v.Number)
	case ValueText:
		return v.Text
	case ValueList:
		parts := make([]string, len(v.List))
		for i := range v.List {
			parts[i] = v.List[i].ToDisplayString()
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case ValueRecord:
		parts := make([]string, len(v.Record))
		for i := range v.Record {
			parts[i] = v.Record[i].Key + ": " + v.Record[i].Value.ToDisplayString()
		}
		return "{" + strings.Join(parts, ", ") + "}"
	default:
		return ""
	}
}

// MarshalJSON encodes StateValue matching Rust serde_json representation.
func (v StateValue) MarshalJSON() ([]byte, error) {
	switch v.Kind {
	case ValueNull:
		return []byte("null"), nil
	case ValueBool:
		if v.Bool {
			return []byte("true"), nil
		}
		return []byte("false"), nil
	case ValueNumber:
		if math.IsNaN(v.Number) || math.IsInf(v.Number, 0) {
			return nil, fmt.Errorf("cannot serialize non-finite number in StateValue")
		}
		n := normalizeZero(v.Number)
		if math.Trunc(n) == n && n >= -9007199254740992.0 && n <= 9007199254740992.0 {
			return []byte(strconv.FormatInt(int64(n), 10)), nil
		}
		return []byte(strconv.FormatFloat(n, 'g', -1, 64)), nil
	case ValueText:
		return json.Marshal(v.Text)
	case ValueList:
		var buf bytes.Buffer
		buf.WriteByte('[')
		for i, item := range v.List {
			if i > 0 {
				buf.WriteByte(',')
			}
			b, err := item.MarshalJSON()
			if err != nil {
				return nil, err
			}
			buf.Write(b)
		}
		buf.WriteByte(']')
		return buf.Bytes(), nil
	case ValueRecord:
		var buf bytes.Buffer
		buf.WriteByte('{')
		for i, entry := range v.Record {
			if i > 0 {
				buf.WriteByte(',')
			}
			kb, err := json.Marshal(entry.Key)
			if err != nil {
				return nil, err
			}
			vb, err := entry.Value.MarshalJSON()
			if err != nil {
				return nil, err
			}
			buf.Write(kb)
			buf.WriteByte(':')
			buf.Write(vb)
		}
		buf.WriteByte('}')
		return buf.Bytes(), nil
	default:
		return []byte("null"), nil
	}
}

// UnmarshalJSON decodes any JSON value into StateValue preserving record key order.
func (v *StateValue) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	val, err := decodeStateValue(dec)
	if err != nil {
		return err
	}
	*v = val
	return nil
}

func decodeStateValue(dec *json.Decoder) (StateValue, error) {
	tok, err := dec.Token()
	if err != nil {
		return StateValue{}, err
	}
	return decodeStateValueFromToken(dec, tok)
}

func decodeStateValueFromToken(dec *json.Decoder, tok json.Token) (StateValue, error) {
	switch t := tok.(type) {
	case nil:
		return NullValue(), nil
	case bool:
		return BoolValue(t), nil
	case json.Number:
		f, err := t.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return StateValue{}, fmt.Errorf("non-finite floating point value %q", string(t))
		}
		return MustNumberValue(f), nil
	case string:
		return TextValue(t), nil
	case json.Delim:
		switch t {
		case '[':
			items := make([]StateValue, 0)
			for dec.More() {
				elem, err := decodeStateValue(dec)
				if err != nil {
					return StateValue{}, err
				}
				items = append(items, elem)
			}
			end, err := dec.Token()
			if err != nil {
				return StateValue{}, err
			}
			if end != json.Delim(']') {
				return StateValue{}, fmt.Errorf("expected closing ']'")
			}
			return ListValue(items), nil
		case '{':
			entries := make([]RecordEntry, 0)
			for dec.More() {
				kTok, err := dec.Token()
				if err != nil {
					return StateValue{}, err
				}
				key, ok := kTok.(string)
				if !ok {
					return StateValue{}, fmt.Errorf("expected string key in object")
				}
				val, err := decodeStateValue(dec)
				if err != nil {
					return StateValue{}, err
				}
				entries = append(entries, RecordEntry{Key: key, Value: val})
			}
			end, err := dec.Token()
			if err != nil {
				return StateValue{}, err
			}
			if end != json.Delim('}') {
				return StateValue{}, fmt.Errorf("expected closing '}'")
			}
			return RecordValue(entries), nil
		default:
			return StateValue{}, fmt.Errorf("unexpected delimiter %q", t)
		}
	default:
		return StateValue{}, fmt.Errorf("unexpected JSON token %T", tok)
	}
}

// StateStore holds the reactive key-value state table of a GenUI document.
type StateStore struct {
	values map[string]StateValue
}

// NewStateStore creates an empty StateStore.
func NewStateStore() *StateStore {
	return &StateStore{values: make(map[string]StateValue)}
}

// StateStoreFromMap initializes a StateStore from an existing map.
func StateStoreFromMap(m map[string]StateValue) *StateStore {
	cp := make(map[string]StateValue, len(m))
	for k, v := range m {
		cp[k] = v.Clone()
	}
	return &StateStore{values: cp}
}

// Get retrieves the value stored under key.
func (s *StateStore) Get(key string) (StateValue, bool) {
	if s == nil || s.values == nil {
		return StateValue{}, false
	}
	v, ok := s.values[key]
	return v, ok
}

// ContainsKey reports whether key exists in the store.
func (s *StateStore) ContainsKey(key string) bool {
	if s == nil || s.values == nil {
		return false
	}
	_, ok := s.values[key]
	return ok
}

// Set updates key to value and reports whether the value structurally changed.
func (s *StateStore) Set(key string, value StateValue) bool {
	if s.values == nil {
		s.values = make(map[string]StateValue)
	}
	if existing, ok := s.values[key]; ok && existing.StructuralEq(value) {
		return false
	}
	s.values[key] = value
	return true
}

// Remove deletes key and returns its previous value if present.
func (s *StateStore) Remove(key string) (StateValue, bool) {
	if s == nil || s.values == nil {
		return StateValue{}, false
	}
	prev, ok := s.values[key]
	if ok {
		delete(s.values, key)
	}
	return prev, ok
}

// Entries returns a shallow copy of the state map.
func (s *StateStore) Entries() map[string]StateValue {
	if s == nil || len(s.values) == 0 {
		return map[string]StateValue{}
	}
	out := make(map[string]StateValue, len(s.values))
	maps.Copy(out, s.values)
	return out
}

// Keys returns all state keys in sorted order.
func (s *StateStore) Keys() []string {
	if s == nil || len(s.values) == 0 {
		return nil
	}
	keys := make([]string, 0, len(s.values))
	for k := range s.values {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// Len returns the number of entries in the store.
func (s *StateStore) Len() int {
	if s == nil {
		return 0
	}
	return len(s.values)
}

// IsEmpty reports whether the store has zero entries.
func (s *StateStore) IsEmpty() bool {
	return s.Len() == 0
}

// Clone returns a deep copy of the StateStore.
func (s *StateStore) Clone() *StateStore {
	if s == nil {
		return NewStateStore()
	}
	return StateStoreFromMap(s.values)
}

// FormatKind enumerates supported GenUI display formatting modes.
type FormatKind string

const (
	FormatKindNumber        FormatKind = "number"
	FormatKindInteger       FormatKind = "integer"
	FormatKindCurrency      FormatKind = "currency"
	FormatKindPercent       FormatKind = "percent"
	FormatKindPercentPoints FormatKind = "percent_points"
	FormatKindCompact       FormatKind = "compact"
	FormatKindDecimal       FormatKind = "decimal"
	FormatKindDuration      FormatKind = "duration"
)

// ParseFormatKind parses a format kind string including short aliases.
func ParseFormatKind(name string) (FormatKind, *GenUiError) {
	switch name {
	case "number":
		return FormatKindNumber, nil
	case "integer", "int":
		return FormatKindInteger, nil
	case "currency", "usd":
		return FormatKindCurrency, nil
	case "percent", "pct":
		return FormatKindPercent, nil
	case "percent_points", "percent_raw":
		return FormatKindPercentPoints, nil
	case "compact":
		return FormatKindCompact, nil
	case "decimal", "fixed":
		return FormatKindDecimal, nil
	case "duration":
		return FormatKindDuration, nil
	default:
		return "", &GenUiError{Code: ErrCodeUnknownFormat, Kind: name}
	}
}

// AsChartFormat maps FormatKind to a kit/chart axis format name.
func (f FormatKind) AsChartFormat() string {
	switch f {
	case FormatKindNumber, FormatKindInteger, FormatKindDecimal:
		return "number"
	case FormatKindCurrency:
		return "currency"
	case FormatKindPercent, FormatKindPercentPoints:
		return "percent"
	case FormatKindCompact:
		return "compact"
	case FormatKindDuration:
		return "duration"
	default:
		return "number"
	}
}

// FormatValue formats a StateValue according to kind and optional decimal precision (0..8).
func FormatValue(value StateValue, kind FormatKind, precision *uint8) (string, *GenUiError) {
	switch value.Kind {
	case ValueNumber:
		if math.IsNaN(value.Number) || math.IsInf(value.Number, 0) {
			return "", &GenUiError{Code: ErrCodeNonFiniteResult, Context: "format"}
		}
		return FormatNumber(normalizeZero(value.Number), kind, precision), nil
	case ValueNull:
		return "—", nil
	case ValueText:
		return value.Text, nil
	default:
		return "", &GenUiError{
			Code:     ErrCodeTypeMismatch,
			Context:  "format",
			Expected: "number",
			Actual:   value.TypeName(),
		}
	}
}

// FormatNumber formats a finite float64 according to kind and optional decimal precision.
func FormatNumber(value float64, kind FormatKind, precision *uint8) string {
	var clamped *int
	if precision != nil {
		p := min(int(*precision), 8)
		clamped = &p
	}
	switch kind {
	case FormatKindNumber:
		digits := 2
		if clamped != nil {
			digits = *clamped
		}
		return formatGroupedTrimmed(value, digits, clamped != nil)
	case FormatKindInteger:
		return formatGroupedTrimmed(math.Round(value), 0, true)
	case FormatKindDecimal:
		digits := 2
		if clamped != nil {
			digits = *clamped
		}
		return formatGroupedTrimmed(value, digits, true)
	case FormatKindCurrency:
		digits := 2
		if clamped != nil {
			digits = *clamped
		}
		rounded := roundTo(value, digits)
		negative := rounded < 0
		body := formatGroupedTrimmed(math.Abs(rounded), digits, true)
		if negative {
			return "-$" + body
		}
		return "$" + body
	case FormatKindPercent:
		digits := 1
		if clamped != nil {
			digits = *clamped
		}
		return formatGroupedTrimmed(value*100.0, digits, clamped != nil) + "%"
	case FormatKindPercentPoints:
		digits := 1
		if clamped != nil {
			digits = *clamped
		}
		return formatGroupedTrimmed(value, digits, clamped != nil) + "%"
	case FormatKindCompact:
		return formatCompact(value, clamped)
	case FormatKindDuration:
		return formatDuration(value)
	default:
		return formatPlainNumber(value)
	}
}

func normalizeZero(value float64) float64 {
	if value == 0 {
		return 0
	}
	return value
}

func roundTo(value float64, digits int) float64 {
	if digits == 0 {
		return normalizeZero(math.Round(value))
	}
	factor := math.Pow10(digits)
	scaled := value * factor
	if !math.IsNaN(scaled) && !math.IsInf(scaled, 0) {
		return normalizeZero(math.Round(scaled) / factor)
	}
	return normalizeZero(value)
}

func formatPlainNumber(value float64) string {
	v := normalizeZero(value)
	if math.Trunc(v) == v && v >= -9007199254740992.0 && v <= 9007199254740992.0 {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

func formatGroupedTrimmed(value float64, digits int, keepTrailingZeros bool) string {
	rounded := roundTo(value, digits)
	negative := rounded < 0
	absVal := math.Abs(rounded)
	formatted := strconv.FormatFloat(absVal, 'f', digits, 64)
	intPart, fracPart, hasDot := strings.Cut(formatted, ".")
	grouped := insertThousandsSep(intPart)
	sign := ""
	if negative {
		sign = "-"
	}
	if !hasDot {
		return sign + grouped
	}
	trimmed := fracPart
	if !keepTrailingZeros {
		trimmed = strings.TrimRight(fracPart, "0")
	}
	if trimmed == "" {
		return sign + grouped
	}
	return sign + grouped + "." + trimmed
}

func insertThousandsSep(digits string) string {
	n := len(digits)
	if n <= 3 {
		return digits
	}
	var out strings.Builder
	out.Grow(n + n/3)
	for i := 0; i < n; i++ {
		if i > 0 && (n-i)%3 == 0 {
			out.WriteByte(',')
		}
		out.WriteByte(digits[i])
	}
	return out.String()
}

func formatCompact(value float64, precision *int) string {
	absVal := math.Abs(value)
	var divisor float64
	var suffix string
	switch {
	case absVal >= 1_000_000_000_000.0:
		divisor, suffix = 1_000_000_000_000.0, "T"
	case absVal >= 1_000_000_000.0:
		divisor, suffix = 1_000_000_000.0, "B"
	case absVal >= 1_000_000.0:
		divisor, suffix = 1_000_000.0, "M"
	case absVal >= 1_000.0:
		divisor, suffix = 1_000.0, "K"
	default:
		digits := 1
		if precision != nil {
			digits = *precision
		}
		return formatGroupedTrimmed(value, digits, precision != nil)
	}
	digits := 1
	if precision != nil {
		digits = *precision
	}
	return formatGroupedTrimmed(value/divisor, digits, precision != nil) + suffix
}

func formatDuration(seconds float64) string {
	v := normalizeZero(seconds)
	sign := ""
	if v < 0 {
		sign = "-"
	}
	absVal := math.Abs(v)
	if absVal < 1.0 {
		ms := uint64(math.Round(absVal * 1000.0))
		return fmt.Sprintf("%s%dms", sign, ms)
	}
	if absVal < 60.0 {
		return fmt.Sprintf("%s%ss", sign, formatGroupedTrimmed(absVal, 1, false))
	}
	totalSecs := uint64(math.Round(absVal))
	hours := totalSecs / 3600
	minutes := (totalSecs % 3600) / 60
	secs := totalSecs % 60
	if hours > 0 {
		if minutes > 0 {
			return fmt.Sprintf("%s%dh %dm", sign, hours, minutes)
		}
		return fmt.Sprintf("%s%dh", sign, hours)
	}
	if secs > 0 {
		return fmt.Sprintf("%s%dm %ds", sign, minutes, secs)
	}
	return fmt.Sprintf("%s%dm", sign, minutes)
}

func ensureEOF(dec *json.Decoder) error {
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			return fmt.Errorf("unexpected trailing JSON token")
		}
		return err
	}
	return nil
}
