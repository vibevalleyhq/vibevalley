package note

import (
	"errors"
	"fmt"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// ErrorClass mirrors the Rust Reportable error taxonomy for note domain errors.
type ErrorClass string

const (
	ErrorClassInvalidInput ErrorClass = "InvalidInput"
	ErrorClassNotFound     ErrorClass = "NotFound"
	ErrorClassRefused      ErrorClass = "Refused"
	ErrorClassInternal     ErrorClass = "Internal"
)

// DomainError is a typed domain error that maps cleanly to protocol.BizCode / protocol.ApiError.
type DomainError struct {
	Class   ErrorClass
	BizCode protocol.BizCode
	Message string
	Cause   error
}

func (e *DomainError) Error() string {
	if e == nil {
		return ""
	}
	if e.Cause != nil && e.Message != "" {
		return fmt.Sprintf("%s: %v", e.Message, e.Cause)
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return string(e.Class)
}

func (e *DomainError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// ToApiError converts a DomainError to a protocol.ApiError.
func (e *DomainError) ToApiError() *protocol.ApiError {
	if e == nil {
		return nil
	}
	code := e.BizCode
	if code == protocol.BizCodeOk {
		switch e.Class {
		case ErrorClassNotFound:
			code = protocol.BizCodeNoteNotFound
		case ErrorClassRefused:
			code = protocol.BizCodeNoteRefused
		case ErrorClassInternal:
			code = protocol.BizCodeInternalError
		default:
			code = protocol.BizCodeInvalidInput
		}
	}
	return protocol.NewApiError(code, e.Error())
}

// AsApiError converts any error from internal/note into a *protocol.ApiError.
func AsApiError(err error) *protocol.ApiError {
	if err == nil {
		return nil
	}
	if apiErr, ok := errors.AsType[*protocol.ApiError](err); ok {
		return apiErr
	}
	if domErr, ok := errors.AsType[*DomainError](err); ok {
		return domErr.ToApiError()
	}
	return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
}

func invalidInputErr(msg string, cause error) *DomainError {
	return &DomainError{
		Class:   ErrorClassInvalidInput,
		BizCode: protocol.BizCodeInvalidInput,
		Message: msg,
		Cause:   cause,
	}
}

func noteNotFoundErr(msg string) *DomainError {
	return &DomainError{
		Class:   ErrorClassNotFound,
		BizCode: protocol.BizCodeNoteNotFound,
		Message: msg,
	}
}

func noteRefusedErr(msg string) *DomainError {
	return &DomainError{
		Class:   ErrorClassRefused,
		BizCode: protocol.BizCodeNoteRefused,
		Message: msg,
	}
}

func internalErr(msg string, cause error) *DomainError {
	return &DomainError{
		Class:   ErrorClassInternal,
		BizCode: protocol.BizCodeInternalError,
		Message: msg,
		Cause:   cause,
	}
}

// ptrStr returns a pointer to s if non-empty after trim, else nil.
func ptrTrimmed(s string) *string {
	if len(s) == 0 {
		return nil
	}
	v := s
	return &v
}

// strPtr returns a pointer to s.
//
//go:fix inline
func strPtr(s string) *string {
	return new(s)
}

// boolPtr returns a pointer to b.
//
//go:fix inline
func boolPtr(b bool) *bool {
	return new(b)
}

// int64Ptr returns a pointer to v.
//
//go:fix inline
func int64Ptr(v int64) *int64 {
	return new(v)
}

// uint32Ptr returns a pointer to v.
//
//go:fix inline
func uint32Ptr(v uint32) *uint32 {
	return new(v)
}
