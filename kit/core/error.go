package core

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
)

// ErrorClass is the eight orthogonal domain-agnostic error categories matching v/core.
type ErrorClass string

const (
	ErrorInvalidInput ErrorClass = "invalid_input"
	ErrorNotFound     ErrorClass = "not_found"
	ErrorUnauthorized ErrorClass = "unauthorized"
	ErrorForbidden    ErrorClass = "forbidden"
	ErrorConflict     ErrorClass = "conflict"
	ErrorRateLimited  ErrorClass = "rate_limited"
	ErrorUnavailable  ErrorClass = "unavailable"
	ErrorInternal     ErrorClass = "internal"
)

// IsRetryable reports whether transient retries are appropriate for c.
func (c ErrorClass) IsRetryable() bool {
	return c == ErrorRateLimited || c == ErrorUnavailable
}

// IsServerFault reports whether c represents an operational fault worth reporting.
func (c ErrorClass) IsServerFault() bool {
	return c == ErrorUnavailable || c == ErrorInternal
}

// HTTPStatus maps ErrorClass to its canonical HTTP status code.
func (c ErrorClass) HTTPStatus() int {
	switch c {
	case ErrorInvalidInput:
		return 400
	case ErrorUnauthorized:
		return 401
	case ErrorForbidden:
		return 403
	case ErrorNotFound:
		return 404
	case ErrorConflict:
		return 409
	case ErrorRateLimited:
		return 429
	case ErrorUnavailable:
		return 503
	default:
		return 500
	}
}

// ErrorClassFromHTTPStatus classifies an HTTP status code into an ErrorClass.
func ErrorClassFromHTTPStatus(status int) ErrorClass {
	switch status {
	case 400, 413, 422:
		return ErrorInvalidInput
	case 401:
		return ErrorUnauthorized
	case 403:
		return ErrorForbidden
	case 404:
		return ErrorNotFound
	case 409:
		return ErrorConflict
	case 429:
		return ErrorRateLimited
	case 502, 503, 504:
		return ErrorUnavailable
	default:
		return ErrorInternal
	}
}

// ErrorClassFromOS classifies standard os/io errors into an ErrorClass.
func ErrorClassFromOS(err error) ErrorClass {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return ErrorNotFound
	case errors.Is(err, os.ErrPermission):
		return ErrorForbidden
	case errors.Is(err, os.ErrInvalid):
		return ErrorInvalidInput
	default:
		return ErrorInternal
	}
}

// BizCode is a typed protocol error code string (e.g. "NOTE_REFUSED", "UNAUTHORIZED").
type BizCode string

// Reportable is the uniform error classification contract across kit and domain packages.
type Reportable interface {
	error
	ErrorClass() ErrorClass
	ShouldReport() bool
	RetryAfterMS() uint64
	ClientMessage() string
}

// WireError is a lightweight serializable error envelope carrying ErrorClass and message.
type WireError struct {
	Code         BizCode    `json:"code,omitempty"`
	Class        ErrorClass `json:"class"`
	Message      string     `json:"message"`
	RetryAfterMS uint64     `json:"retryAfterMs,omitempty"`
}

func (w WireError) Error() string {
	if w.Code != "" {
		return fmt.Sprintf("%s (%s): %s", w.Code, w.Class, w.Message)
	}
	return fmt.Sprintf("%s: %s", w.Class, w.Message)
}

func (w WireError) ErrorClass() ErrorClass { return w.Class }
func (w WireError) ShouldReport() bool     { return w.Class.IsServerFault() }
func (w WireError) RetryAfterMSVal() uint64 {
	return w.RetryAfterMS
}

// BizError is the structured error carrier for VibeValley domain and kit boundaries.
type BizError struct {
	Code       BizCode
	Class      ErrorClass
	Msg        string
	Cause      error
	RetryAfter uint64 // milliseconds
	Attrs      []slog.Attr
}

// NewBizError constructs a BizError with code, class, and message.
func NewBizError(code BizCode, class ErrorClass, msg string) *BizError {
	return &BizError{
		Code:  code,
		Class: class,
		Msg:   msg,
	}
}

// WrapBizError wraps an underlying cause into a typed BizError.
func WrapBizError(code BizCode, class ErrorClass, msg string, cause error) *BizError {
	return &BizError{
		Code:  code,
		Class: class,
		Msg:   msg,
		Cause: cause,
	}
}

func (e *BizError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Cause != nil {
		if e.Code != "" {
			return fmt.Sprintf("%s (%s): %s: %v", e.Code, e.Class, e.Msg, e.Cause)
		}
		return fmt.Sprintf("%s: %s: %v", e.Class, e.Msg, e.Cause)
	}
	if e.Code != "" {
		return fmt.Sprintf("%s (%s): %s", e.Code, e.Class, e.Msg)
	}
	return fmt.Sprintf("%s: %s", e.Class, e.Msg)
}

func (e *BizError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func (e *BizError) ErrorClass() ErrorClass {
	if e == nil || e.Class == "" {
		return ErrorInternal
	}
	return e.Class
}

func (e *BizError) ShouldReport() bool {
	return e.ErrorClass().IsServerFault()
}

func (e *BizError) RetryAfterMS() uint64 {
	if e == nil {
		return 0
	}
	return e.RetryAfter
}

func (e *BizError) ClientMessage() string {
	if e == nil {
		return ""
	}
	return e.Msg
}

// WithRetryAfter sets the retry-after hint in milliseconds and returns e.
func (e *BizError) WithRetryAfter(ms uint64) *BizError {
	e.RetryAfter = ms
	return e
}

// WithAttr attaches a structured slog.Attr and returns e.
func (e *BizError) WithAttr(attr slog.Attr) *BizError {
	e.Attrs = append(e.Attrs, attr)
	return e
}

// ToWire converts e into a serializable WireError.
func (e *BizError) ToWire() WireError {
	return WireError{
		Code:         e.Code,
		Class:        e.ErrorClass(),
		Message:      e.ClientMessage(),
		RetryAfterMS: e.RetryAfter,
	}
}

// ClassifyError extracts the ErrorClass from any error (checking Reportable / BizError first).
func ClassifyError(err error) ErrorClass {
	if err == nil {
		return ErrorInternal
	}
	if rep, ok := errors.AsType[Reportable](err); ok {
		return rep.ErrorClass()
	}
	return ErrorClassFromOS(err)
}
