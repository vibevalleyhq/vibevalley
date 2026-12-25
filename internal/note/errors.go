package note

import (
	"errors"
	"fmt"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// ErrorClass mirrors the Rust Reportable error taxonomy for note domain errors.
type errorClass string

const (
	errorClassInvalidInput errorClass = "InvalidInput"
	errorClassNotFound     errorClass = "NotFound"
	errorClassRefused      errorClass = "Refused"
	errorClassInternal     errorClass = "Internal"
)

// DomainError is a typed domain error that maps cleanly to protocol.BizCode / protocol.ApiError.
type domainError struct {
	Class   errorClass
	BizCode protocol.BizCode
	Message string
	Cause   error
}

func (e *domainError) Error() string {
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

func (e *domainError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// ToApiError converts a DomainError to a protocol.ApiError.
func (e *domainError) ToApiError() *protocol.ApiError {
	if e == nil {
		return nil
	}
	code := e.BizCode
	if code == protocol.BizCodeOk {
		switch e.Class {
		case errorClassNotFound:
			code = protocol.BizCodeNoteNotFound
		case errorClassRefused:
			code = protocol.BizCodeNoteRefused
		case errorClassInternal:
			code = protocol.BizCodeInternalError
		default:
			code = protocol.BizCodeInvalidInput
		}
	}
	return protocol.NewApiError(code, e.Error())
}

// AsAPIError converts any error from internal/note into a *protocol.ApiError.
func asApiErrorImpl(err error) *protocol.ApiError {
	if err == nil {
		return nil
	}
	if apiErr, ok := errors.AsType[*protocol.ApiError](err); ok {
		return apiErr
	}
	if domErr, ok := errors.AsType[*domainError](err); ok {
		return domErr.ToApiError()
	}
	return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
}

func invalidInputErr(msg string, cause error) *domainError {
	return &domainError{
		Class:   errorClassInvalidInput,
		BizCode: protocol.BizCodeInvalidInput,
		Message: msg,
		Cause:   cause,
	}
}

func noteNotFoundErr(msg string) *domainError {
	return &domainError{
		Class:   errorClassNotFound,
		BizCode: protocol.BizCodeNoteNotFound,
		Message: msg,
	}
}

func noteRefusedErr(msg string) *domainError {
	return &domainError{
		Class:   errorClassRefused,
		BizCode: protocol.BizCodeNoteRefused,
		Message: msg,
	}
}

func internalErr(msg string, cause error) *domainError {
	return &domainError{
		Class:   errorClassInternal,
		BizCode: protocol.BizCodeInternalError,
		Message: msg,
		Cause:   cause,
	}
}
