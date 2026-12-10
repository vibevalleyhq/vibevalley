package chart

import "fmt"

// ErrorKind classifies structured errors returned when parsing, validating, or rendering a chart.
type ErrorKind uint8

const (
	ErrInputTooLarge ErrorKind = iota + 1
	ErrJsoncSyntax
	ErrJsonParse
	ErrInvalidDimension
	ErrEmptyData
	ErrLengthMismatch
	ErrNonFiniteValue
	ErrOutOfRange
	ErrInvalidAxis
	ErrInvalidColor
	ErrLimitExceeded
	ErrRender
)

// ChartError is a structured error returned when parsing, validating, or rendering a chart.
type ChartError struct {
	Kind        ErrorKind
	Field       string
	Axis        string
	Value       string
	Message     string
	Offset      int
	ActualBytes int
	MaxBytes    int
	Expected    int
	Actual      int
	Max         int
	Cause       error
}

// Error implements the error interface with messages matching v/chart/src/error.rs.
func (e *ChartError) Error() string {
	if e == nil {
		return "<nil>"
	}
	switch e.Kind {
	case ErrInputTooLarge:
		return fmt.Sprintf("chart input exceeds maximum size of %d bytes (got %d bytes)", e.MaxBytes, e.ActualBytes)
	case ErrJsoncSyntax:
		return fmt.Sprintf("JSONC syntax error at byte %d: %s", e.Offset, e.Message)
	case ErrJsonParse:
		if e.Cause != nil {
			return fmt.Sprintf("failed to parse chart specification JSON: %v", e.Cause)
		}
		return fmt.Sprintf("failed to parse chart specification JSON: %s", e.Message)
	case ErrInvalidDimension:
		return fmt.Sprintf("invalid chart dimension `%s`: %s", e.Field, e.Message)
	case ErrEmptyData:
		return fmt.Sprintf("empty dataset in `%s`: %s", e.Field, e.Message)
	case ErrLengthMismatch:
		return fmt.Sprintf("mismatched length in `%s`: expected %d, got %d", e.Field, e.Expected, e.Actual)
	case ErrNonFiniteValue:
		return fmt.Sprintf("non-finite number (NaN or Infinity) in `%s`", e.Field)
	case ErrOutOfRange:
		return fmt.Sprintf("out-of-range value in `%s`: %s", e.Field, e.Message)
	case ErrInvalidAxis:
		return fmt.Sprintf("invalid axis `%s`: %s", e.Axis, e.Message)
	case ErrInvalidColor:
		return fmt.Sprintf("invalid color `%s` in `%s`: %s", e.Value, e.Field, e.Message)
	case ErrLimitExceeded:
		return fmt.Sprintf("guardrail limit exceeded for `%s`: maximum is %d, got %d", e.Field, e.Max, e.Actual)
	case ErrRender:
		if e.Cause != nil {
			return fmt.Sprintf("chart render failed: %s: %v", e.Message, e.Cause)
		}
		return fmt.Sprintf("chart render failed: %s", e.Message)
	default:
		if e.Message != "" {
			return e.Message
		}
		return "chart error"
	}
}

// Unwrap returns the underlying error cause, if any.
func (e *ChartError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func errInputTooLarge(actualBytes, maxBytes int) error {
	return &ChartError{Kind: ErrInputTooLarge, ActualBytes: actualBytes, MaxBytes: maxBytes}
}

func errJsoncSyntax(offset int, message string) error {
	return &ChartError{Kind: ErrJsoncSyntax, Offset: offset, Message: message}
}

func errJsonParse(cause error) error {
	return &ChartError{Kind: ErrJsonParse, Cause: cause}
}

func errInvalidDimension(field, message string) error {
	return &ChartError{Kind: ErrInvalidDimension, Field: field, Message: message}
}

func errEmptyData(field, message string) error {
	return &ChartError{Kind: ErrEmptyData, Field: field, Message: message}
}

func errLengthMismatch(field string, expected, actual int) error {
	return &ChartError{Kind: ErrLengthMismatch, Field: field, Expected: expected, Actual: actual}
}

func errNonFiniteValue(field string) error {
	return &ChartError{Kind: ErrNonFiniteValue, Field: field}
}

func errOutOfRange(field, message string) error {
	return &ChartError{Kind: ErrOutOfRange, Field: field, Message: message}
}

func errInvalidAxis(axis, message string) error {
	return &ChartError{Kind: ErrInvalidAxis, Axis: axis, Message: message}
}

func errInvalidColor(field, value, message string) error {
	return &ChartError{Kind: ErrInvalidColor, Field: field, Value: value, Message: message}
}

func errLimitExceeded(field string, maxVal, actual int) error {
	return &ChartError{Kind: ErrLimitExceeded, Field: field, Max: maxVal, Actual: actual}
}

func errRender(message string, cause error) error {
	return &ChartError{Kind: ErrRender, Message: message, Cause: cause}
}
