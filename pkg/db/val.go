package db

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ValKind discriminates a typed SQL bind parameter value.
type ValKind uint8

const (
	ValNull ValKind = iota
	ValText
	ValInt
	ValBool
	ValBytes
	ValFloat
)

// Val is a strongly-typed SQL bind value avoiding untyped `any` leakage across domain code.
type Val struct {
	Kind  ValKind
	Text  string
	Int   int64
	Bool  bool
	Bytes []byte
	Float float64
}

func TextVal(s string) Val   { return Val{Kind: ValText, Text: s} }
func IntVal(n int64) Val     { return Val{Kind: ValInt, Int: n} }
func BoolVal(b bool) Val     { return Val{Kind: ValBool, Bool: b} }
func BytesVal(b []byte) Val  { return Val{Kind: ValBytes, Bytes: b} }
func FloatVal(f float64) Val { return Val{Kind: ValFloat, Float: f} }
func NullVal() Val           { return Val{Kind: ValNull} }

func OptTextVal(s *string) Val {
	if s == nil {
		return NullVal()
	}
	return TextVal(*s)
}

func OptIntVal(n *int64) Val {
	if n == nil {
		return NullVal()
	}
	return IntVal(*n)
}

func OptBoolVal(b *bool) Val {
	if b == nil {
		return NullVal()
	}
	return BoolVal(*b)
}

func OptBytesVal(b []byte) Val {
	if b == nil {
		return NullVal()
	}
	return BytesVal(b)
}

// JSONVal marshals v as compact JSON into a ValText parameter.
func JSONVal[T any](v T) (Val, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return Val{}, &CodecError{Msg: "marshal json column", Cause: err}
	}
	return TextVal(string(b)), nil
}

// OptJSONVal marshals v when non-nil or returns NullVal when nil.
func OptJSONVal[T any](v *T) (Val, error) {
	if v == nil {
		return NullVal(), nil
	}
	return JSONVal(*v)
}

func (v Val) toDriverArg() any {
	switch v.Kind {
	case ValNull:
		return nil
	case ValText:
		return v.Text
	case ValInt:
		return v.Int
	case ValBool:
		return v.Bool
	case ValBytes:
		return v.Bytes
	case ValFloat:
		return v.Float
	default:
		return nil
	}
}

func valsToDriverArgs(vals []Val) []any {
	if len(vals) == 0 {
		return nil
	}
	args := make([]any, len(vals))
	for i, v := range vals {
		args[i] = v.toDriverArg()
	}
	return args
}

// ValidateIdent ensures a table or column identifier contains only [A-Za-z0-9_]+.
func ValidateIdent(ident string) error {
	if ident == "" {
		return &BuildError{Msg: "empty SQL identifier"}
	}
	for i := 0; i < len(ident); i++ {
		b := ident[i]
		if !((b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_') {
			return &BuildError{Msg: fmt.Sprintf("invalid SQL identifier %q", ident)}
		}
	}
	return nil
}

// EscapeLike escapes SQL LIKE wildcard characters (\, %, _) using \ as escape char.
func EscapeLike(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\\', '%', '_':
			b.WriteByte('\\')
			b.WriteByte(value[i])
		default:
			b.WriteByte(value[i])
		}
	}
	return b.String()
}
