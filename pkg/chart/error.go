package chart

import "fmt"

// ErrorKind classifies structured errors returned when parsing, validating, or rendering a chart.
type errorKind uint8

const (
	intErrInputTooLarge errorKind = iota + 1
	intErrJsoncSyntax
	intErrJsonParse
	intErrInvalidDimension
	intErrEmptyData
	intErrLengthMismatch
	intErrNonFiniteValue
	intErrOutOfRange
	intErrInvalidAxis
	intErrInvalidColor
	intErrLimitExceeded
	intErrRender
)

// ChartError is a structured error returned when parsing, validating, or rendering a chart.
type chartError struct {
	Kind        errorKind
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
func (e *chartError) Error() string {
	if e == nil {
		return "<nil>"
	}
	switch e.Kind {
	case intErrInputTooLarge:
		return fmt.Sprintf("chart input exceeds maximum size of %d bytes (got %d bytes)", e.MaxBytes, e.ActualBytes)
	case intErrJsoncSyntax:
		return fmt.Sprintf("JSONC syntax error at byte %d: %s", e.Offset, e.Message)
	case intErrJsonParse:
		if e.Cause != nil {
			return fmt.Sprintf("failed to parse chart specification JSON: %v", e.Cause)
		}
		return fmt.Sprintf("failed to parse chart specification JSON: %s", e.Message)
	case intErrInvalidDimension:
		return fmt.Sprintf("invalid chart dimension `%s`: %s", e.Field, e.Message)
	case intErrEmptyData:
		return fmt.Sprintf("empty dataset in `%s`: %s", e.Field, e.Message)
	case intErrLengthMismatch:
		return fmt.Sprintf("mismatched length in `%s`: expected %d, got %d", e.Field, e.Expected, e.Actual)
	case intErrNonFiniteValue:
		return fmt.Sprintf("non-finite number (NaN or Infinity) in `%s`", e.Field)
	case intErrOutOfRange:
		return fmt.Sprintf("out-of-range value in `%s`: %s", e.Field, e.Message)
	case intErrInvalidAxis:
		return fmt.Sprintf("invalid axis `%s`: %s", e.Axis, e.Message)
	case intErrInvalidColor:
		return fmt.Sprintf("invalid color `%s` in `%s`: %s", e.Value, e.Field, e.Message)
	case intErrLimitExceeded:
		return fmt.Sprintf("guardrail limit exceeded for `%s`: maximum is %d, got %d", e.Field, e.Max, e.Actual)
	case intErrRender:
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
func (e *chartError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func errInputTooLarge(actualBytes, maxBytes int) error {
	return &chartError{Kind: intErrInputTooLarge, ActualBytes: actualBytes, MaxBytes: maxBytes}
}

func errJsoncSyntax(offset int, message string) error {
	return &chartError{Kind: intErrJsoncSyntax, Offset: offset, Message: message}
}

func errJsonParse(cause error) error {
	return &chartError{Kind: intErrJsonParse, Cause: cause}
}

func errInvalidDimension(field, message string) error {
	return &chartError{Kind: intErrInvalidDimension, Field: field, Message: message}
}

func errEmptyData(field, message string) error {
	return &chartError{Kind: intErrEmptyData, Field: field, Message: message}
}

func errLengthMismatch(field string, expected, actual int) error {
	return &chartError{Kind: intErrLengthMismatch, Field: field, Expected: expected, Actual: actual}
}

func errNonFiniteValue(field string) error {
	return &chartError{Kind: intErrNonFiniteValue, Field: field}
}

func errOutOfRange(field, message string) error {
	return &chartError{Kind: intErrOutOfRange, Field: field, Message: message}
}

func errInvalidAxis(axis, message string) error {
	return &chartError{Kind: intErrInvalidAxis, Axis: axis, Message: message}
}

func errInvalidColor(field, value, message string) error {
	return &chartError{Kind: intErrInvalidColor, Field: field, Value: value, Message: message}
}

func errLimitExceeded(field string, maxVal, actual int) error {
	return &chartError{Kind: intErrLimitExceeded, Field: field, Max: maxVal, Actual: actual}
}

func errRender(message string, cause error) error {
	return &chartError{Kind: intErrRender, Message: message, Cause: cause}
}
