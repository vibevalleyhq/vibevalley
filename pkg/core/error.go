package core

import (
	"errors"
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
