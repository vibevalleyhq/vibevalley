package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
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

func unmarshalWireEnum[T ~string](data []byte, typeName string, parse func(string) (T, bool), dst *T) error {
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
func Ptr[T any](v T) *T { return &v }

// isNullJSON reports whether raw is empty or JSON null.
func isNullJSON(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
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
	switch Caller(s) {
	case CallerUser, CallerRemote, CallerOrchestrator, CallerSession:
		return Caller(s), true
	default:
		return "", false
	}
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
	Op     string
	Doc    string
	Module string
	About  []string
	Can    []Caller
	DryRun string // empty when none
	Input  string // empty when void
	Result string // empty when void
}

// Allows reports whether caller is permitted to invoke this endpoint.
func (e Endpoint) Allows(caller Caller) bool {
	for _, c := range e.Can {
		if c == caller {
			return true
		}
	}
	return false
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
	for _, c := range s.Can {
		if c == caller {
			return true
		}
	}
	return false
}
