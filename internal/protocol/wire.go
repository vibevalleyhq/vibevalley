package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
)

// JsNumber is a JavaScript number: written as an integer when it is one (1200, not 1200.0),
// matching JSON.stringify and Rust's JsNumber.
type JsNumber float64

func (n JsNumber) Get() float64 { return float64(n) }

func (n JsNumber) MarshalJSON() ([]byte, error) {
	v := float64(n)
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil, fmt.Errorf("JsNumber: cannot marshal non-finite float %v", v)
	}
	if math.Trunc(v) == v && math.Abs(v) < 9_007_199_254_740_992.0 {
		return strconv.AppendInt(nil, int64(v), 10), nil
	}
	return json.Marshal(v)
}

func (n *JsNumber) UnmarshalJSON(data []byte) error {
	var v float64
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*n = JsNumber(v)
	return nil
}

// LitTrue is the literal boolean tag `true`.
type LitTrue struct{}

func (LitTrue) MarshalJSON() ([]byte, error) {
	return []byte("true"), nil
}

func (*LitTrue) UnmarshalJSON(data []byte) error {
	var v bool
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	if !v {
		return fmt.Errorf("expected true")
	}
	return nil
}

// LitFalse is the literal boolean tag `false`.
type LitFalse struct{}

func (LitFalse) MarshalJSON() ([]byte, error) {
	return []byte("false"), nil
}

func (*LitFalse) UnmarshalJSON(data []byte) error {
	var v bool
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	if v {
		return fmt.Errorf("expected false")
	}
	return nil
}

// WireEnumParseError is returned when parsing a wire string into a wire enum fails.
type WireEnumParseError struct {
	Type  string
	Value string
}

func (e *WireEnumParseError) Error() string {
	return fmt.Sprintf("invalid %s value: %q", e.Type, e.Value)
}

// ParseWireEnum validates s against a closed set of allowed wire enum values.
func ParseWireEnum[E ~string](s string, allowed []E) (E, bool) {
	if slices.Contains(allowed, E(s)) {
		return E(s), true
	}
	return "", false
}

func parseEnum[E ~string](s string, allowed ...E) (E, bool) {
	return ParseWireEnum(s, allowed)
}

// UnmarshalWireEnum decodes a JSON string and validates it through parse.
func UnmarshalWireEnum[T ~string](data []byte, typeName string, parse func(string) (T, bool), dst *T) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	v, ok := parse(raw)
	if !ok {
		return &WireEnumParseError{Type: typeName, Value: raw}
	}
	*dst = v
	return nil
}

func unmarshalWireEnum[T ~string](data []byte, typeName string, parse func(string) (T, bool), dst *T) error {
	return UnmarshalWireEnum(data, typeName, parse, dst)
}

// NonNilSlice returns s if non-nil, otherwise an initialized empty slice so JSON marshals `[]` instead of `null`.
func NonNilSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// NonNilMap returns m if non-nil, otherwise an initialized empty map so JSON marshals `{}` instead of `null`.
func NonNilMap[K comparable, V any](m map[K]V) map[K]V {
	if m == nil {
		return map[K]V{}
	}
	return m
}

// Ptr returns a pointer to a copy of v.
//
//go:fix inline
func Ptr[T any](v T) *T { return new(v) }

// IsNullJSON reports whether raw is empty or JSON null.
func IsNullJSON(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

func isNullJSON(raw []byte) bool {
	return IsNullJSON(raw)
}

// Caller represents who may call an endpoint.
type Caller string

const (
	CallerUser         Caller = "user"
	CallerRemote       Caller = "remote"
	CallerOrchestrator Caller = "orchestrator"
	CallerSession      Caller = "session"
)

var AllCallers = []Caller{
	CallerUser,
	CallerRemote,
	CallerOrchestrator,
	CallerSession,
}

func ParseCaller(s string) (Caller, bool) {
	return ParseWireEnum(s, AllCallers)
}

func (c Caller) Valid() bool {
	_, ok := ParseCaller(string(c))
	return ok
}

func (c *Caller) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "Caller", ParseCaller, c)
}

// Endpoint describes one row of the endpoint table.
type Endpoint struct {
	Op        string
	Doc       string
	Module    string
	About     []string
	Can       []Caller
	DryRun    string // empty when none
	Input     string // empty when void
	Result    string // empty when void
	LocalOnly bool   // true for native-only endpoints (blocked over HTTP, excluded from HTTP/MCP schemas)
	NoInput   bool   // derived from Define[NoInput, _] / BindExternal[NoInput, _]
	NoOutput  bool   // derived from Define[_, NoOutput] / BindExternal[_, NoOutput]
}

// Allows reports whether caller is permitted to invoke this endpoint.
func (e Endpoint) Allows(caller Caller) bool {
	return slices.Contains(e.Can, caller)
}

// SubscriptionSpec describes one row of the subscription table.
type SubscriptionSpec struct {
	Name    string
	Doc     string
	Module  string
	Can     []Caller
	Payload string
	Event   string
}

// Allows reports whether caller is permitted to subscribe.
func (s SubscriptionSpec) Allows(caller Caller) bool {
	return slices.Contains(s.Can, caller)
}

// UnmarshalStrictObject decodes data into dst disallowing unknown JSON fields and trailing data.
func UnmarshalStrictObject(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return fmt.Errorf("unexpected trailing JSON data")
	}
	return nil
}

// IsEmptyOrNullJSONObject reports whether raw is empty, null, or `{}`.
func IsEmptyOrNullJSONObject(raw []byte) bool {
	if IsNullJSON(raw) {
		return true
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return false
	}
	tok, err = dec.Token()
	if err != nil || tok != json.Delim('}') {
		return false
	}
	_, err = dec.Token()
	return err == io.EOF
}

// MergeJSONObjects concatenates the top-level fields of two JSON object byte slices.
func MergeJSONObjects(a, b []byte) ([]byte, error) {
	at := bytes.TrimSpace(a)
	bt := bytes.TrimSpace(b)
	if len(at) < 2 || at[0] != '{' || at[len(at)-1] != '}' {
		return nil, fmt.Errorf("MergeJSONObjects: left value is not a JSON object")
	}
	if len(bt) < 2 || bt[0] != '{' || bt[len(bt)-1] != '}' {
		return nil, fmt.Errorf("MergeJSONObjects: right value is not a JSON object")
	}
	aInner := bytes.TrimSpace(at[1 : len(at)-1])
	bInner := bytes.TrimSpace(bt[1 : len(bt)-1])
	if len(aInner) == 0 {
		return bt, nil
	}
	if len(bInner) == 0 {
		return at, nil
	}
	out := make([]byte, 0, len(aInner)+len(bInner)+3)
	out = append(out, '{')
	out = append(out, aInner...)
	out = append(out, ',')
	out = append(out, bInner...)
	out = append(out, '}')
	return out, nil
}

func unmarshalStrictObject(data []byte, dst any) error { return UnmarshalStrictObject(data, dst) }
func isEmptyOrNullJSONObject(raw []byte) bool          { return IsEmptyOrNullJSONObject(raw) }
func mergeJSONObjects(a, b []byte) ([]byte, error)     { return MergeJSONObjects(a, b) }

// Generic tagged-union JSON helpers (replaces per-variant anonymous struct switches).

func MarshalTagOnly[Tag ~string](tagKey string, tag Tag) ([]byte, error) {
	k, err := json.Marshal(tagKey)
	if err != nil {
		return nil, err
	}
	v, err := json.Marshal(tag)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(k)+len(v)+3)
	out = append(out, '{')
	out = append(out, k...)
	out = append(out, ':')
	out = append(out, v...)
	out = append(out, '}')
	return out, nil
}

func MarshalTaggedValue[Tag ~string](tagKey string, tag Tag, payload any) ([]byte, error) {
	head, err := MarshalTagOnly(tagKey, tag)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return MergeJSONObjects(head, body)
}

func MarshalTagged[Tag ~string, P any](owner, tagKey string, tag Tag, payload *P) ([]byte, error) {
	if payload == nil {
		return nil, fmt.Errorf("%s(%s): nil payload", owner, tag)
	}
	return MarshalTaggedValue(tagKey, tag, payload)
}

func MarshalTaggedOpt[Tag ~string, P any](tagKey string, tag Tag, payload *P) ([]byte, error) {
	if payload == nil {
		return MarshalTagOnly(tagKey, tag)
	}
	return MarshalTaggedValue(tagKey, tag, payload)
}

func UnmarshalTagged[P any](data []byte, dst **P) error {
	var v P
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*dst = &v
	return nil
}

func UnmarshalTypeTag[T ~string](data []byte) (T, error) {
	var h struct {
		Type T `json:"type"`
	}
	return h.Type, json.Unmarshal(data, &h)
}

func UnmarshalKindTag[T ~string](data []byte) (T, error) {
	var h struct {
		Kind T `json:"kind"`
	}
	return h.Kind, json.Unmarshal(data, &h)
}

func UnmarshalStatusTag[T ~string](data []byte) (T, error) {
	var h struct {
		Status T `json:"status"`
	}
	return h.Status, json.Unmarshal(data, &h)
}

func UnmarshalOpTag[T ~string](data []byte) (T, error) {
	var h struct {
		Op T `json:"op"`
	}
	return h.Op, json.Unmarshal(data, &h)
}

func UnmarshalTagKey[T ~string](data []byte) (T, error) {
	var h struct {
		Tag T `json:"tag"`
	}
	return h.Tag, json.Unmarshal(data, &h)
}

func UnmarshalUnderscoreTag[T ~string](data []byte) (T, error) {
	var h struct {
		Tag T `json:"_tag"`
	}
	return h.Tag, json.Unmarshal(data, &h)
}
